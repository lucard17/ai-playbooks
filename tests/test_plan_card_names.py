"""plan spec (changes numbered-step-ids, card-lint) — the cards: a step named once in backticks, commands in the thread as written, the card checked before it is sent."""

import glob
import json
import os
import re
import sys
import unittest
from unittest import mock

import ai_most_confirm_rules as rules
import ai_most_post_rules as post_rules
from aipb import plan as cli
from aipb import plan_cards, plan_md
from aipb.lang import say as tr
from aipb import plan_store as ps
from test_plan import PlanWorld, pb

ROOT = "t" * 26
LONG = ("on host-a: pass the data over with the command `rsync -a --delete /srv/app/ host-b:/srv/app/` and then check the "
        "result by hand; the second line explains what to look at, and it is long enough to pass the old limit of the field "
        "of a card by a wide margin so that the old code would cut it with an ellipsis")
PLAN = """# Playbook: numbered cards
Ids: numbered
Goal: a card test.
Curator: builder

## Proposal
**Why.** A test of the cards.
**What changes.** Nothing.
**What does not change.** Everything.
**Risks.** None.
**Rollback.** None.

```playbook
step 0100-preflight
  who:     builder
  say:     Check the host
  do       mover verify
  ensure   `mover verify` exits 0
  else     stop

step 0200-signoff
  who:     alice
  say:     Pass the data over and check it by hand
  after:   0100-preflight
  do       %s
  ensure   alice confirms in the chat that `rsync -a --delete` ended well
  else     stop

step 0300-ship confirm
  who:     builder
  say:     Switch the app over
  after:   0200-signoff
  do       mover go --now
  ensure   `mover check` exits 0
  else     stop
```
""" % LONG


class Cards(PlanWorld):
    def setUp(self):
        super().setUp()
        ps.write("cards", PLAN)
        sha = ps.digest("cards", PLAN)
        ps.append("cards", {"ev": "approve", "by": "alice", "via": "terminal", "sha": sha})
        ps.append("cards", {"ev": "thread", "root": ROOT, "sha": sha})
        self.config({"playbook": {"people": ["alice"]}}, user=True)
        self.as_("builder")

    def bodies(self):
        """The card descriptions sent to `aimost confirm`, and the posts, in order."""
        out, lines = [], self.sent().splitlines()
        for i, l in enumerate(lines):
            if l.startswith("confirm --spec"):
                out.append(("confirm", json.loads(lines[i + 1])))
            elif l.startswith("post "):
                out.append(("post", l))
        return out

    def card(self, *args):
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        pb(*args)
        cards = [b for k, b in self.bodies() if k == "confirm"]
        self.assertTrue(cards, self.sent())
        return cards[-1]

    def start_ready(self):
        self.as_("builder")
        pb("start", "cards", "0100-preflight"); pb("done", "cards", "0100-preflight", "--proof", "ok")

    def test_the_step_card_says_the_name_once_in_backticks(self):
        self.start_ready()
        card = self.card("ask", "cards", "0200-signoff")
        self.assertEqual(rules.check(card), [])
        self.assertIn("`0200-signoff` — Pass the data over and check it by hand", card["do"])
        self.assertIn("`0200-signoff` — Pass the data over and check it by hand", card["why"])
        self.assertNotIn("0200-signoff:", card["do"])
        self.assertEqual(sum(x.count("0200-signoff") for x in [card["do"], card["why"]] + card["steps"]), 2)  # do and why, once each
        self.assertFalse(any(x.startswith("0200-signoff") for x in card["steps"]))

    def test_the_card_never_cuts_with_an_ellipsis_and_never_swaps_a_hyphen(self):
        self.start_ready()
        card = self.card("ask", "cards", "0200-signoff")
        text = json.dumps(card, ensure_ascii=False)
        self.assertNotIn("…", text)
        self.assertNotIn("\u2010", text)

    def test_the_commands_go_into_the_thread_as_written(self):
        self.start_ready()
        card = self.card("ask", "cards", "0200-signoff")
        sent = self.sent()
        self.assertIn("rsync -a --delete /srv/app/ host-b:/srv/app/", sent.split("confirm --spec")[0])  # posted before the card
        self.assertIn("post --plain --thread " + ROOT, sent)
        self.assertEqual(card["steps"][0], "Pass the data over and check it by hand")  # the card says the `say:` line, the commands are in the thread
        text = tr(None, "card.commands", "cards", "line `x` --a")
        self.assertIsNone(post_rules.problem(text))

    def test_the_agreement_card_names_each_step_once(self):
        ps.write("cards", PLAN + "\n")  # other content: not agreed any more
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        pb("ask", "cards")
        card = [b for k, b in self.bodies() if k == "confirm"][-1]
        self.assertEqual(rules.check(card), [])
        self.assertEqual(card["steps"][-1], tr(None, "ask.card_steps"), card["steps"])  # the steps are in the post, not on the card
        self.assertNotRegex(json.dumps(card), r"0\d00-[a-z]+")
        sent = self.sent().split("confirm --spec")[0]
        for n in ("0100-preflight", "0200-signoff", "0300-ship"):
            self.assertEqual(sent.count("**Step `%s`" % n), 1, n)  # each step is named once, in its own heading, in backticks
        self.assertNotIn("\u2010", json.dumps(card, ensure_ascii=False))

    def test_the_go_card_says_the_name_once_in_backticks(self):
        self.start_ready()
        self.card("ask", "cards", "0200-signoff")  # alice presses yes: the step is done
        card = self.card("start", "cards", "0300-ship")
        self.assertEqual(rules.check(card), [])
        self.assertEqual(card["do"], "step `0300-ship` — Switch the app over of playbook cards")
        self.assertEqual(card["do"].count("`0300-ship`"), 1)
        self.assertEqual(card["do"].count("0300-ship"), 1)
        self.assertNotIn("\u2010", json.dumps(card, ensure_ascii=False))
        self.assertIn("mover go --now", self.sent().rsplit("confirm --spec", 1)[0])

    def test_a_step_card_and_a_go_card_are_not_sent_when_their_post_did_not_reach_the_thread(self):
        self.start_ready()
        self.aimost(post_rc=1, confirm_json={"id": "c1", "by": "alice"})
        rc, out, err = pb("ask", "cards", "0200-signoff")  # the card of a person's step
        self.assertEqual(rc, 1, out + err)
        self.assertIn("did not reach the thread", err)
        self.assertNotIn("confirm --spec", self.sent())
        self.card("ask", "cards", "0200-signoff")  # the post reaches the thread now: alice presses yes, the step is done
        sent_before = self.sent().count("confirm --spec")
        self.aimost(post_rc=1, confirm_json={"id": "c1", "by": "alice"})
        rc, out, err = pb("start", "cards", "0300-ship")  # the go card of a Confirm step
        self.assertEqual(rc, 1)
        self.assertEqual(self.sent().count("confirm --spec"), sent_before)
        self.assertIn("did not reach the thread", err)

    def test_the_posts_of_a_step_card_and_a_go_card_carry_no_secret_of_the_plan(self):
        with mock.patch("aipb.plan_md.secrets_of", return_value=["mover go"]):  # the secret value of this plan is "mover go"
            plan_ = cli.load("cards")[1]
            s = next(x for x in plan_["steps"] if x["num"] == "0300-ship")
            posts, spec, bad = cli.card_go(None, "cards", plan_, s, "0" * 40)
        self.assertNotIn("mover go", "".join(t for t, _ in posts) + json.dumps(spec))
        self.assertIn("(secret)", "".join(t for t, _ in posts))

    def test_a_table_plan_card_keeps_its_number_and_words(self):
        s = {"num": 4, "what": "ship it", "who": "alice", "done": "ok", "if_not": {}}
        self.assertEqual((plan_cards.label(s), plan_cards.lead(s), plan_cards.name(s)), ("4.", ": ship it", "4"))
        s = {"num": "0100-x", "what": "0100-x: do this", "who": "a", "done": "ok", "if_not": {}}
        self.assertEqual((plan_cards.label(s), plan_cards.lead(s), plan_cards.words(s)), ("`0100-x`:", " — do this", "do this"))

    def test_a_flag_in_a_field_other_than_the_steps_is_still_made_harmless(self):
        out = plan_cards.fit({"do": "restart with --force now", "why": "w -x", "steps": ["a"], "keeps": "k", "rollback": "r"}, None)
        self.assertEqual(rules.check(out), [])
        self.assertIn("\u2010\u2010force", out["do"])

    def test_the_agreement_card_is_one_short_line_and_the_whole_text_is_in_the_thread(self):
        ps.write("cards", PLAN + "\n")
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        pb("ask", "cards")
        card = [b for k, b in self.bodies() if k == "confirm"][-1]
        self.assertEqual(rules.check(card), [])
        self.assertEqual(card["steps"][1:], [tr(None, "ask.card_steps")])  # after the one line of what changed: where the steps are
        self.assertEqual(len(card["steps"]), 2)
        for x in card["steps"]:
            self.assertLessEqual(len(x), 200)
            self.assertNotIn("\u2010", x)
        sent = self.sent().split("confirm --spec")[0]
        self.assertIn("rsync -a --delete /srv/app/ host-b:/srv/app/", sent)  # the whole text, before the card
        self.assertIn("**If not:** stop", sent)

    def test_the_wake_warning_on_the_agreement_card_is_short_and_the_command_is_in_the_thread(self):
        ps.write("cards", PLAN + "\n")
        known = {"builder": {"inbox": True, "in_registry": True, "relaunch": "warn", "adapter": "claude",
                             "has_resume_session": True, "wakes_closed": False}}
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"}, known=known)
        pb("ask", "cards")
        card = [b for k, b in self.bodies() if k == "confirm"][-1]
        self.assertEqual(rules.check(card), [])
        self.assertIn("builder will not be woken when closed: relaunch=warn", card["why"])
        self.assertIn("aimost wake add builder --relaunch on", self.sent().split("confirm --spec")[0])

    def test_the_relaunch_command_is_offered_only_where_it_can_help(self):
        from aipb import plan as cli_plan
        ps.write("cards", PLAN + "\n")
        def role(**kw):
            return dict({"inbox": True, "in_registry": True, "relaunch": "warn", "adapter": "claude", "has_resume_session": True,
                         "wakes_closed": False}, **kw)
        for kw, offered, word in ((dict(), True, "relaunch=warn"), (dict(in_registry=False, relaunch=None), False, "not in the registry"),
                                  (dict(has_resume_session=False), False, "no session to resume")):
            self.aimost(0, confirm_json={"id": "c1", "by": "alice"}, known={"builder": role(**kw)})
            rc, out, err = pb("show", "cards", "--card")
            self.assertEqual(rc, 0, err)
            self.assertIn(word, out.split("--- card ---")[1], word)
            self.assertEqual("aimost wake add builder --relaunch on" in out.split("--- card ---")[0], offered, word)

    def test_without_a_thread_no_card_is_built_and_nothing_is_sent(self):
        """The card's `commands` field is what the person's yes lets run: aipb never fills it. A card whose commands cannot be
        shown (no thread) is not asked at all — so nothing reaches ai-most to be refused by its deny rules."""
        from aipb import plan_handover
        self.start_ready()
        self.card("ask", "cards", "0200-signoff")  # alice presses yes
        keep = plan_handover.ensure_thread
        plan_handover.ensure_thread = lambda cfg, name: ""  # the thread cannot be made
        asked = self.sent().count("confirm --spec")
        try:
            self.aimost(0, confirm_json={"id": "c9", "by": "alice"})
            go = pb("start", "cards", "0300-ship")
            ps.write("cards", PLAN + "\n")
            agree = pb("ask", "cards")
        finally:
            plan_handover.ensure_thread = keep
        self.assertEqual(go[0], 1)
        self.assertIn("no chat thread", go[2])
        self.assertEqual(agree[0], 1)
        self.assertIn("no chat thread", agree[2])
        self.assertEqual(self.sent().count("confirm --spec"), asked)  # no card was asked

    def test_the_commands_field_is_never_filled_by_aipb(self):
        self.start_ready()
        cards = [self.card("ask", "cards", "0200-signoff")]
        ps.write("cards", PLAN + "\n")
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"}, known={"builder": {
            "inbox": True, "in_registry": True, "relaunch": "warn", "adapter": "claude", "has_resume_session": True,
            "wakes_closed": False}})
        pb("ask", "cards")
        cards += [b for k, b in self.bodies() if k == "confirm"]
        self.assertTrue(len(cards) >= 2)
        for c in cards:
            self.assertNotIn("commands", c)

    def test_words_of_an_if_and_of_a_step_without_do_have_no_id(self):
        cond = {"num": "0200-x", "what": "if 0200-x: `test -f /a` exits 0", "who": "a", "done": "d", "if_not": {}}
        self.assertEqual(plan_cards.words(cond), "`test -f /a` exits 0")
        bare = {"num": "0100-x", "what": "0100-x", "who": "bob", "done": "d", "if_not": {}}
        self.assertEqual(plan_cards.words(bare), "")

    def test_the_text_of_a_step_with_fences_and_a_long_command_arrives_as_written(self):
        from aipb import config, plan
        do = "Run it:\n```\nrm -rf /tmp/x && echo " + "done " * 120 + "\n```\nand ````nested```` too"
        s = {"num": "0100-x", "what": "0100-x: Run it", "who": "bob", "done": "ok", "if_not": {"kind": "stop"}, "do": do,
             "require": "", "kind": "step"}
        self.aimost(0)
        plan._send(config.load(), "cards", plan._steps_posts(config.load(), "cards", [s]), ROOT)
        sent = self.sent()
        self.assertIn("post --plain --thread " + ROOT, sent)  # a plain post: the text is not re-broken
        body = plan_cards.fenced(plan_cards.full(s))
        self.assertTrue(body.startswith("`````\n"))  # a fence longer than the longest run inside
        self.assertIn(tr(None, "card.full", "cards", 1, 1, body), sent)  # byte for byte
        self.assertIn(do.replace("\n", "\n    "), sent)  # a continuation line keeps its indent: it is not a field of the step

    def test_a_mention_in_the_text_of_a_step_has_no_bare_at_sign_in_the_thread(self):
        from aipb import config, plan
        s = {"num": "0100-x", "what": "0100-x: Ask", "who": "bob", "done": "ok", "if_not": {"kind": "stop"}, "do": "ask @deployer",
             "require": "", "kind": "step"}
        posts = plan._steps_posts(config.load(), "cards", [s])
        text = "\n".join(t for t, _ in posts)
        self.assertIn("ask @\u200bdeployer", text)
        self.assertNotRegex(text, "@(?!\u200b)deployer")

    def test_a_nested_id_is_a_name_in_backticks_on_a_card(self):
        s = {"num": "0300.0100-roll", "what": "0300.0100-roll: x", "who": "bob", "done": "ok", "if_not": {"kind": "stop"}, "do": "x",
             "require": "", "kind": "step", "say": "Roll it"}
        self.assertEqual(plan_cards.name(s), "`0300.0100-roll`")

    def test_a_repeated_ask_does_not_post_the_same_steps_again(self):
        from aipb import config, plan
        s = {"num": "0100-x", "what": "0100-x: Run it", "who": "bob", "done": "ok", "if_not": {"kind": "stop"}, "do": "Run it",
             "require": "", "kind": "step"}
        t = {**s, "do": "Run it twice"}
        self.aimost(0)
        cfg = config.load()
        plan._send(cfg, "cards", plan._steps_posts(cfg, "cards", [s]), ROOT)
        plan._send(cfg, "cards", plan._steps_posts(cfg, "cards", [s]), ROOT)
        self.assertEqual(self.sent().count("post --plain --thread " + ROOT), 1)  # the same text: not posted again
        plan._send(cfg, "cards", plan._steps_posts(cfg, "cards", [t]), ROOT)
        self.assertEqual(self.sent().count("post --plain --thread " + ROOT), 2)  # the text changed: posted
        plan._send(cfg, "cards", plan._steps_posts(cfg, "cards", [t]), ROOT)
        self.assertEqual(self.sent().count("post --plain --thread " + ROOT), 2)

    def test_the_same_posts_into_another_thread_are_sent(self):
        from aipb import config, plan
        s = {"num": "0100-x", "what": "0100-x: Run it", "who": "bob", "done": "ok", "if_not": {"kind": "stop"}, "do": "Run it",
             "require": "", "kind": "step"}
        self.aimost(0)
        cfg = config.load()
        plan._send(cfg, "cards", plan._steps_posts(cfg, "cards", [s]), ROOT)
        plan._send(cfg, "cards", plan._steps_posts(cfg, "cards", [s]), "u" * 26)
        self.assertEqual(self.sent().count("post --plain --thread"), 2)

    def test_a_refused_post_is_sent_again_by_the_next_ask(self):
        from aipb import config, plan
        s = {"num": "0100-x", "what": "0100-x: Run it", "who": "bob", "done": "ok", "if_not": {"kind": "stop"}, "do": "Run it",
             "require": "", "kind": "step"}
        self.aimost(1, post_rc=1)
        cfg = config.load()
        plan._send(cfg, "cards", plan._steps_posts(cfg, "cards", [s]), ROOT)
        plan._send(cfg, "cards", plan._steps_posts(cfg, "cards", [s]), ROOT)
        self.assertEqual(self.sent().count("post --plain --thread " + ROOT), 2)

    def test_a_cut_never_halves_a_pair_of_back_ticks(self):
        t = "word " * 5 + "`some-long-id-0100-x` tail"
        for limit in range(10, len(t)):
            out = plan_cards._cut(t, limit)
            self.assertEqual(out.count("`") % 2, 0, (limit, out))
            self.assertLessEqual(len(out), limit)
        self.assertEqual(plan_cards._cut("`" + "a" * 30 + "` b", 10).count("`") % 2, 1)  # a text that starts in a span has nowhere else to cut

    def test_a_line_longer_than_a_post_is_cut_at_its_words(self):
        from aipb import plan
        line = " ".join("word%05d" % i for i in range(1500))  # 12000 characters
        parts = plan._chunks([line])
        self.assertGreater(len(parts), 1)
        self.assertTrue(all(len(x) <= plan.POST_CHUNK for x in parts))
        self.assertEqual(" ".join(x.replace("\n", " ") for x in parts), line)

    def test_a_long_step_is_cut_at_its_lines_and_no_line_is_lost(self):
        from aipb import plan
        lines = ["line %03d " % i + "x" * 90 for i in range(400)]
        parts = plan._chunks(["\n".join(lines)])
        self.assertGreater(len(parts), 1)
        self.assertTrue(all(len(x) <= plan.POST_CHUNK for x in parts))
        self.assertEqual("\n".join("\n".join(x.split("\n\n")) for x in parts).split("\n"), lines)

    def test_the_title_of_an_act_card_fits_with_its_suffix_and_keeps_the_code_and_the_start_of_the_say(self):
        do = "the ok of step `0100-roll` — " + "Roll the release to every host of the stage and check the smoke test " * 3 + "of playbook cards (@deadbeef)"
        suffix = " — run run-0123456789ab, step 0100-roll"
        out = plan_cards.titled(do, suffix)
        self.assertLessEqual(len(out), 160)
        self.assertTrue(out.startswith("the ok of step `0100-roll` — Roll the release"), out)
        self.assertTrue(out.endswith(suffix), out)
        self.assertEqual(out.count("…"), 1)
        self.assertEqual(plan_cards.titled("short", suffix), "short" + suffix)

    def test_a_reminder_names_the_step_once_in_backticks(self):
        from aipb import config, plan as cli
        plan_ = cli.load("cards")[1]
        text = plan_cards._text(config.load(), "cards", "step:0200-signoff", {"to": ["alice"], "asked": 0}, plan_, 7200)
        self.assertIn("step `0200-signoff` «", text)
        self.assertEqual(text.count("0200-signoff"), 1)

    def test_the_notice_to_the_actor_names_the_step_once_in_backticks(self):
        self.aimost(0)
        pb("watch")
        self.assertIn("step `0100-preflight` «Check the host»", self.sent())

    def test_a_reminder_and_a_notice_name_the_step_once_in_backticks(self):
        s = {"num": "0100-x", "what": "0100-x: do this", "who": "a", "done": "ok", "if_not": {}}
        text = tr(None, "remind.step", "p", plan_cards.name_of(s), plan_cards.words(s), "alice", 3)
        self.assertEqual(text.count("0100-x"), 1)
        self.assertIn("`0100-x`", text)
        text = tr(None, "n.step_actor", "p", plan_cards.name(s), plan_cards.words(s), "p", "0100-x", "ok")
        self.assertIn("step `0100-x` «do this»", text)

    def test_clear_keeps_a_step_name_in_backticks_and_nothing_else(self):
        out = plan_cards.say("after `0100-x` run `git push` now", 200)
        self.assertEqual(out, "after `0100-x` run 'git push' now")

    def test_commandish_follows_the_rules_of_ai_most(self):
        for yes in ("run --why now", "x && y", "ssh host-a ls", "do `git push origin`", "-f is it"):
            self.assertTrue(plan_cards.commandish(yes), yes)
            self.assertIsNotNone(rules.commandish(yes), yes)
        for no in ("mover verify", "after `0100-x`", "make sure", "a plain line"):
            self.assertEqual(plan_cards.commandish(no), rules.commandish(no) is not None, no)



HERE = os.path.dirname(os.path.abspath(__file__))
SAMPLES = os.path.join(HERE, "samples")
ROLE = {"inbox": True, "in_registry": True, "relaunch": "on", "adapter": "claude", "has_resume_session": True,
        "wakes_closed": True}


def sample(name):
    with open(os.path.join(SAMPLES, name + ".md"), encoding="utf-8") as f:
        return f.read()


def golden(name):
    return os.path.join(SAMPLES, name + ".card.txt")


class LintBase(PlanWorld):
    def setUp(self):
        super().setUp()
        self.config({"playbook": {"people": ["alice"]}}, user=True)
        self.as_("builder")
        self.names = {}

    def put(self, name):
        ps.write(name, sample(name))
        ps.append(name, {"ev": "thread", "root": ROOT, "sha": ps.digest(name, sample(name))})

    def card(self, name, *args):
        self.aimost(0, known={"builder": ROLE})
        rc, out, err = pb("show", name, "--card", *args)
        return rc, out, err

    def bodies(self):
        lines, out = self.sent().splitlines(), []
        for i, l in enumerate(lines):
            if l.startswith("confirm --spec"):
                out.append(json.loads(lines[i + 1]))
        return out


class ReferenceCards(LintBase):
    """The cards of the reference plans, byte for byte (rewrite them with AIPB_REWRITE_GOLDEN=1 after a change you mean)."""

    CASES = (("rollout", ()), ("rollout", ("0200-roll",)), ("rollout", ("0300-signoff",)), ("cli-probe", ()))

    def check(self, name, args):
        self.put(name)
        rc, out, err = self.card(name, *args)
        self.assertEqual(rc, 0, out + err)
        path = golden("%s%s" % (name, "." + args[0] if args else ""))
        if os.environ.get("AIPB_REWRITE_GOLDEN"):
            with open(path, "w", encoding="utf-8") as f:
                f.write(out)
        with open(path, encoding="utf-8") as f:
            self.assertEqual(out, f.read(), path)

    def test_the_agreement_card_of_the_rollout(self):
        self.check("rollout", ())

    def test_the_go_card_of_the_rollout_step(self):
        self.check("rollout", ("0200-roll",))

    def test_the_card_of_the_persons_step(self):
        self.check("rollout", ("0300-signoff",))

    def test_the_agreement_card_of_the_probe(self):
        self.check("cli-probe", ())

    def test_every_reference_card_passes_the_rules_of_ai_most_and_has_no_cut_command(self):
        for name in ("rollout", "cli-probe"):
            self.put(name)
            self.card(name)
            _, spec = None, json.loads(self.card(name)[1].split("--- card ---\n")[1].split("\n--- check")[0])
            self.assertEqual(rules.check(spec), [], name)
            text = json.dumps(spec, ensure_ascii=False)
            self.assertNotIn("‐", text)
            self.assertNotRegex(text, "…(?!\\s—\\s)")  # no command of a reference is cut: only a meaning may end with it

    def test_a_card_is_a_pure_function_of_the_plan(self):
        """The same plan gives the same card, byte for byte: whatever the order of the keys, the locale or the time."""
        from aipb import config, plan as cli_plan
        self.put("rollout")
        text, plan_, sha, st = cli_plan.load("rollout")
        cfg = config.load()
        cand = ["alice"]
        a = cli_plan.card_agree(cfg, "rollout", plan_, text, sha, st, cand)
        flipped = {k: plan_[k] for k in reversed(list(plan_))}
        flipped["steps"] = [{k: s[k] for k in reversed(list(s))} for s in reversed(plan_["steps"])][::-1]
        old = {k: os.environ.get(k) for k in ("LC_ALL", "LANG", "TZ", "PYTHONHASHSEED")}
        try:
            os.environ.update(LC_ALL="tr_TR.UTF-8", LANG="tr_TR.UTF-8", TZ="Pacific/Auckland")
            b = cli_plan.card_agree(cfg, "rollout", flipped, text, sha, st, cand)
        finally:
            for k, v in old.items():
                os.environ.pop(k, None) if v is None else os.environ.__setitem__(k, v)
        self.assertEqual(json.dumps(a, ensure_ascii=False), json.dumps(b, ensure_ascii=False))
        s = next(x for x in plan_["steps"] if x["num"] == "0300-signoff")
        one = cli_plan.card_step(cfg, "rollout", plan_, s, sha)
        two = cli_plan.card_step(cfg, "rollout", plan_, dict(reversed(list(s.items()))), sha)
        self.assertEqual(json.dumps(one), json.dumps(two))

    def test_a_card_line_is_the_name_and_the_say_line_as_written(self):
        self.put("rollout")
        plan_ = cli.load("rollout")[1]
        for s in plan_["steps"]:
            self.assertEqual(plan_cards.say_of(s), s["say"])  # never cut, never cleared
        rc, out, err = self.card("rollout")
        for s in plan_["steps"]:  # the post says the line as written, escaped for markdown only
            self.assertIn("- **What:** %s" % plan_md.escape(s["say"]), out)
            self.assertNotIn("%s %s — %s" % (plan_cards.label(s), s["say"], s["who"]), out.split("--- card ---")[1])  # none on the card

    def test_a_dash_that_is_not_a_flag_is_left_alone_in_the_fields_the_tool_clears(self):
        out = plan_cards.fit({"do": "reload with nginx -t, then check -- x", "why": "w", "keeps": "k", "rollback": "r", "steps": ["a"]})
        self.assertIn("nginx -t,", out["do"])  # `-t,` is not what ai-most calls a flag
        self.assertNotIn("\u2010", out["do"].split("nginx")[1].split("then")[0])

    def test_a_line_of_exactly_200_characters_passes_and_201_does_not(self):
        plan_ = {"steps": []}
        ok = {"do": "d", "why": "w", "keeps": "k", "rollback": "r", "steps": ["x" * 200]}
        self.assertEqual(plan_cards.lint(plan_, ok), [])
        self.assertTrue(plan_cards.lint(plan_, dict(ok, steps=["x" * 201])))

    def test_a_plan_whose_step_has_no_say_cannot_be_asked_or_shown(self):
        import re
        text = re.sub(r"^ *say: .*\n", "", sample("rollout"), count=1, flags=re.M)
        ps.write("rollout", text)
        ps.append("rollout", {"ev": "thread", "root": ROOT, "sha": ps.digest("rollout", text)})
        self.aimost(0, known={"builder": ROLE})
        rc, out, err = pb("show", "rollout", "--card")
        self.assertEqual(rc, 1)
        self.assertIn("step 0100-preflight: no say", out)
        plan_ = cli.load("rollout")[1]
        s = plan_["steps"][0]
        self.assertEqual(plan_cards.say_of(s), "")  # not the first words of its do
        self.assertTrue(plan_cards.spoken(s).startswith("Check that the control host"))  # a notice of an older plan still says something

    def test_a_card_line_that_reads_as_a_command_is_refused(self):
        spec = {"do": "d", "why": "w", "keeps": "k", "rollback": "r", "steps": ["make the disk bigger"]}
        out = plan_cards.lint({"steps": []}, spec)
        self.assertTrue(any("steps[1]: a line of the card reads as a command" in x for x in out), out)

    def test_two_runs_give_the_same_bytes(self):
        self.put("rollout")
        a = self.card("rollout")[1]
        b = self.card("rollout")[1]
        self.assertEqual(a, b)


class Lint(LintBase):
    def plan(self, name="rollout"):
        self.put(name)
        return cli.load(name)[1]

    def test_a_clean_card_has_no_problem(self):
        plan = self.plan()
        spec = {"do": "d", "why": "w", "steps": ["`0100-preflight`: check the hosts — builder"], "keeps": "k", "rollback": "r"}
        self.assertEqual(plan_cards.lint(plan, spec), [])

    def test_a_bare_name_a_repeated_name_a_hyphen_an_ellipsis_a_long_line_and_a_raw_do(self):
        plan = self.plan()
        raw = next(l for l in plan["steps"][0]["do"].splitlines() if l.strip())
        spec = {"do": "d", "why": "w", "keeps": "k", "rollback": "r", "steps": [
            "0100-preflight: bare",
            "`0100-preflight`: said `0100-preflight` twice",
            "`0200-roll`: run ‐‐limit now",
            "`0200-roll`: cut … in the middle",
            "`0300-signoff`: " + "x" * 200,
            "`0100-preflight`: " + raw + " " + "y" * 150]}
        out = plan_cards.lint(plan, spec)
        text = "\n".join(out)
        self.assertIn("step 0100-preflight, steps[1]: the name stands bare", text)
        self.assertIn("step 0100-preflight, steps[2]: the name stands 2 times", text)
        self.assertIn("steps[3]: a typographic hyphen (U+2010)", text)
        self.assertIn("steps[4]: `…` inside the line", text)
        self.assertIn("steps[5]: 216 characters", text)
        self.assertGreater(len(raw), plan_cards.SHORT)
        full_raw = dict(spec, steps=["`0100-preflight`: " + raw])
        self.assertIn("step 0100-preflight: its raw `do` is on the card", "\n".join(plan_cards.lint(plan, full_raw)))

    def test_the_ellipsis_rule_is_the_end_of_the_line_or_before_the_last_who(self):
        plan = self.plan()
        def lint(line):
            return plan_cards.lint(plan, {"do": "d", "why": "w", "steps": [line], "keeps": "k", "rollback": "r"})
        self.assertEqual(lint("`0100-preflight`: a cut line…"), [])
        self.assertEqual(lint("`0100-preflight`: a cut line… — builder"), [])
        for bad in ("`0100-preflight`: cut… — more — and more", "…`0100-preflight`: starts with one", "`0100-preflight`: a… b",
                    "`0100-preflight`: cut… — more — builder", "… — builder"):
            self.assertTrue(any("`…` inside" in x for x in lint(bad)), bad)

    def test_a_name_inside_a_path_or_a_file_token_is_not_a_bare_name(self):
        plan = self.plan()
        spec = {"do": "d", "why": "w", "keeps": "k", "rollback": "r", "steps": [
            "playbook changed: 1 file (file:scripts/0100-preflight.sh), +1 -1", "see scripts/0100-preflight.md and 0100-preflight.md",
            "`0100-preflight`: ok"]}
        self.assertEqual(plan_cards.lint(plan, spec), [])
        self.assertTrue(plan_cards.lint(plan, dict(spec, steps=["after 0100-preflight comes more"])))

    def test_the_text_of_an_author_is_not_checked_for_ellipsis_and_names_but_never_for_a_hyphen(self):
        plan = self.plan()
        spec = {"do": "agree to playbook x: a title… with 0100-preflight", "why": "A goal… that names 0100-preflight",
                "steps": ["`0100-preflight`: ok"], "keeps": "k", "rollback": "r"}
        self.assertEqual(plan_cards.lint(plan, spec, author=("do", "why")), [])
        self.assertTrue(plan_cards.lint(plan, dict(spec, why="goal ‐‐force"), author=("do", "why")))
        self.assertTrue(plan_cards.lint(plan, spec))  # a field the tool built is checked

    def test_a_long_name_and_a_long_actor_make_a_card_ai_most_takes_in_both_languages(self):
        long_id, who = "0100-preflight-of-the-control-host-and-both-hosts", "release-builder-of-stage"
        text = sample("rollout").replace("0100-preflight", long_id).replace("who:     builder\n  within", "who:     builder\n  within")
        text = text.replace("builder", who)
        for lang in ("en", "ru"):
            self.config({"playbook": {"lang": lang, "people": ["alice"]}}, user=True)
            ps.write("rollout", text)
            ps.append("rollout", {"ev": "thread", "root": ROOT, "sha": ps.digest("rollout", text)})
            self.aimost(0, known={who: ROLE})
            rc, out, err = pb("show", "rollout", "--card")
            self.assertEqual(rc, 0, (lang, out[-600:] + err))
            spec = json.loads(out.split("--- card ---\n")[1].split("\n--- check")[0])
            self.assertEqual(rules.check(spec), [], lang)
            self.assertTrue(all(len(x) <= 200 for x in spec["steps"]), lang)

    def test_the_recovery_of_a_table_plan_is_named_without_marks(self):
        from aipb import plan as cli_plan
        s = {"num": 3, "what": "x", "who": "alice", "done": "ok", "if_not": {"kind": "run", "n": 0, "text": "", "run": 3}}
        s = dict(s, kind="step")
        plan_ = {"steps": [s]}
        posts, spec, bad = cli_plan.card_go(None, "p", plan_, dict(s, who="builder"), "0" * 40)
        self.assertEqual(spec["rollback"], "recovery 3 takes over")

    def test_a_line_may_end_with_an_ellipsis_and_the_more_steps_line_may_start_with_one(self):
        plan = self.plan()
        spec = {"do": "d", "why": "w", "keeps": "k", "rollback": "r", "steps": ["`0100-preflight`: a cut line… — builder", "`0200-roll`: another cut line…", "… and 3 more steps"]}
        self.assertEqual(plan_cards.lint(plan, spec), [])

    def test_ask_does_not_send_a_card_that_fails_the_check_and_names_the_step_and_the_rule(self):
        self.put("rollout")
        ps.append("rollout", {"ev": "approve", "by": "alice", "via": "terminal", "sha": ps.digest("rollout", sample("rollout"))})
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"}, known={"builder": ROLE})
        keep = plan_cards.say_of
        plan_cards.say_of = lambda s: "run \u2010\u2010limit now"  # a card that rewrites a command
        try:
            rc, out, err = pb("ask", "rollout", "0300-signoff")  # the card of a person's step says the `say:` line of the step
        finally:
            plan_cards.say_of = keep
        self.assertEqual(rc, 1, out + err)
        self.assertIn("the card is not in form, nothing is sent", err)
        self.assertIn("steps[1]: a typographic hyphen", err)
        self.assertNotIn("confirm --spec", self.sent())
        self.assertEqual(self.bodies(), [])

    def test_ask_does_not_send_an_agreement_card_that_fails_the_check_and_posts_nothing(self):
        text = sample("rollout").replace("# Playbook: roll a release to the hosts one by one", "# Playbook: roll with --limit stage")
        self.assertNotEqual(text, sample("rollout"))
        ps.write("rollout", text)
        ps.append("rollout", {"ev": "thread", "root": ROOT, "sha": ps.digest("rollout", text)})
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"}, known={"builder": ROLE})
        rc, out, err = pb("ask", "rollout")
        self.assertEqual(rc, 1, out + err)
        self.assertIn("the card is not in form, nothing is sent", err)
        self.assertIn("a typographic hyphen", err)
        self.assertEqual(self.sent().count("post "), 0)
        self.assertNotIn("confirm --spec", self.sent())

    def test_show_card_says_the_same_problems_and_exits_1(self):
        self.put("rollout")
        keep = plan_cards.say_of
        plan_cards.say_of = lambda s: "run \u2010\u2010limit now"
        try:
            rc, out, err = self.card("rollout", "0300-signoff")
        finally:
            plan_cards.say_of = keep
        self.assertEqual(rc, 1)
        self.assertIn("--- check of the card:", out)
        self.assertIn("- steps[1]: a typographic hyphen", out)


class GoalWithACommand(LintBase):
    def test_a_goal_that_holds_a_command_goes_into_the_thread_as_written_and_the_card_points_to_it(self):
        text = sample("rollout").replace("Goal: every listed host runs the release; nothing else changed.",
                                         "Goal: run the roll with --limit stage and nothing else.")
        ps.write("rollout", text)
        ps.append("rollout", {"ev": "thread", "root": ROOT, "sha": ps.digest("rollout", text)})
        self.aimost(0, known={"builder": ROLE})
        rc, out, err = pb("show", "rollout", "--card")
        self.assertEqual(rc, 0, out + err)
        self.assertIn("run the roll with --limit stage and nothing else.", out.split("--- card ---")[0])
        spec = json.loads(out.split("--- card ---\n")[1].split("\n--- check")[0])
        self.assertTrue(spec["why"].startswith("(the goal holds commands"), spec["why"])
        self.assertNotIn("\u2010", spec["why"])


class ShowIsWhatIsSent(LintBase):
    def test_the_card_that_show_prints_is_the_card_ask_sends(self):
        self.put("rollout")
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"}, known={"builder": ROLE})
        rc, shown, _ = pb("show", "rollout", "--card")
        self.assertEqual(rc, 0)
        spec = json.loads(shown.split("--- card ---\n")[1].split("\n--- check")[0])
        part = shown.split("--- card ---")[0]
        posts = [x for x in part.split("--- post in the thread ---\n")[1:]]
        posts = [x[:-1] if x.endswith("\n") else x for x in posts]
        self.assertEqual(pb("ask", "rollout")[0], 0)
        self.assertEqual(self.bodies()[-1], spec)
        sent, at = self.sent(), 0
        self.assertTrue(posts)
        for x in posts:  # every post whole, in the order shown
            i = sent.find(x, at)
            self.assertGreaterEqual(i, 0, x[:80])
            at = i + len(x)
        self.assertLess(at, sent.index("confirm --spec"))  # all of them before the card

    def test_show_card_without_a_thread_and_without_a_bridge_says_so_and_exits_1(self):
        self.put("rollout")
        keep = os.environ.get("AIPB_AIMOST")
        os.environ["AIPB_AIMOST"] = "-"
        try:
            rc, out, err = pb("show", "rollout", "--card")
        finally:
            if keep is None:
                os.environ.pop("AIPB_AIMOST", None)
            else:
                os.environ["AIPB_AIMOST"] = keep
        # a thread exists in this fixture (put() records it), so the card is built; without one and without a bridge nothing is
        self.assertEqual(rc, 0)
        ps.write("probe", sample("cli-probe"))
        os.environ["AIPB_AIMOST"] = "-"
        try:
            rc, out, err = pb("show", "probe", "--card")
        finally:
            if keep is None:
                os.environ.pop("AIPB_AIMOST", None)
            else:
                os.environ["AIPB_AIMOST"] = keep
        self.assertEqual(rc, 1)
        self.assertIn("no thread: ask would send nothing", err)

    def test_show_card_takes_a_flag_for_a_flag_not_a_step(self):
        self.put("rollout")
        rc, out, err = self.card("rollout", "--full")
        self.assertEqual(rc, 0, err)
        self.assertIn("--- card ---", out)

    def test_show_card_of_a_step_that_has_no_card(self):
        self.put("rollout")
        rc, out, err = self.card("rollout", "0100-preflight")
        self.assertEqual(rc, 1)
        self.assertIn("needs no go", err)


def _real_confirm_spec():
    """The `confirm_spec` module of an ai-most on this machine (a checkout or the plugin's cache), or None."""
    def version(path):
        return tuple(int(x) if x.isdigit() else 0 for x in re.split(r"[.-]", os.path.basename(os.path.dirname(path))))

    cached = sorted(glob.glob(os.path.expanduser("~/.claude/plugins/cache/ai-most/ai-most/*/src")), key=version, reverse=True)
    for pat in (os.environ.get("AIPB_AIMOST_SRC", ""), *cached):  # the one you name, then the newest the plugin cache has
        if pat and os.path.exists(os.path.join(pat, "aimost", "confirm_spec.py")):
            sys.path.insert(0, pat)
            try:
                from aimost import confirm_spec
                return confirm_spec
            except Exception:
                return None
            finally:
                sys.path.remove(pat)
    return None


class RealAiMost(LintBase):
    def test_the_cards_of_the_reference_plans_pass_the_real_check_of_ai_most(self):
        spec_mod = _real_confirm_spec()
        if spec_mod is None:
            self.skipTest("no ai-most source on this machine (set AIPB_AIMOST_SRC) — the copied rules of the other tests stand in")
        for name, args in (("rollout", ()), ("rollout", ("0200-roll",)), ("rollout", ("0300-signoff",)), ("cli-probe", ())):
            self.put(name)
            out = self.card(name, *args)[1]
            spec = json.loads(out.split("--- card ---\n")[1].split("\n--- check")[0])
            _, errors = spec_mod.check(spec)
            self.assertEqual(errors, [], (name, args))


if __name__ == "__main__":
    unittest.main()
