"""plan spec (change numbered-step-ids) — the cards: a step's name once and in backticks, commands in the thread as written."""

import json
import re
import unittest

import ai_most_confirm_rules as rules
import ai_most_post_rules as post_rules
from aipb import plan_cards
from aipb.lang import say as tr
from aipb import plan_store as ps
from test_plan import PlanWorld, pb

ROOT = "t" * 26
LONG = ("on host-a: pass the data over with the command `rsync -a --delete /srv/app/ host-b:/srv/app/` and then check the "
        "result by hand; the second line explains what to look at, and it is long enough to pass the old limit of the field "
        "of a card by a wide margin so that the old code would cut it with an ellipsis")
PLAN = """# Plan: numbered cards
Ids: numbered
Goal: a card test.
Curator: builder

## Proposal
**Why.** A test of the cards.
**What changes.** Nothing.
**What does not change.** Everything.
**Risks.** None.
**Rollback.** None.

```plan
step 0100-preflight
  who:     builder
  do       mover verify
  ensure   `mover verify` exits 0
  else     stop

step 0200-signoff
  who:     alice
  after:   0100-preflight
  do       %s
  ensure   alice confirms in the chat that `rsync -a --delete` ended well
  else     stop

step 0300-ship confirm
  who:     builder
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
        self.assertIn("`0200-signoff`", card["do"])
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
        self.assertEqual(card["steps"][0], tr(None, "fit.commands"))  # the sentence holds a command: the card points to the thread
        text = tr(None, "card.commands", "cards", "line `x` --a")
        self.assertIsNone(post_rules.problem(text))

    def test_the_agreement_card_names_each_step_once(self):
        ps.write("cards", PLAN + "\n")  # other content: not agreed any more
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        pb("ask", "cards")
        card = [b for k, b in self.bodies() if k == "confirm"][-1]
        self.assertEqual(rules.check(card), [])
        self.assertTrue(any(x.startswith("`0100-preflight`: ") for x in card["steps"]), card["steps"])
        for x in card["steps"]:
            self.assertNotRegex(x, r"^\d{4}-[a-z]+\. ")
            self.assertLessEqual(len(re.findall(r"0\d00-[a-z]+", x)), 1, x)
        self.assertNotIn("\u2010", json.dumps(card, ensure_ascii=False))

    def test_the_go_card_says_the_name_once_in_backticks(self):
        self.start_ready()
        self.card("ask", "cards", "0200-signoff")  # alice presses yes: the step is done
        card = self.card("start", "cards", "0300-ship")
        self.assertEqual(rules.check(card), [])
        self.assertEqual(card["do"].count("`0300-ship`"), 1)
        self.assertEqual(card["do"].count("0300-ship"), 1)
        self.assertNotIn("\u2010", json.dumps(card, ensure_ascii=False))
        self.assertIn("mover go --now", self.sent().rsplit("confirm --spec", 1)[0])

    def test_a_table_plan_card_keeps_its_number_and_words(self):
        s = {"num": 4, "what": "ship it", "who": "alice", "done": "ok", "if_not": {}}
        self.assertEqual((plan_cards.label(s), plan_cards.lead(s), plan_cards.name(s)), ("4.", ": ship it", "4"))
        s = {"num": "0100-x", "what": "0100-x: do this", "who": "a", "done": "ok", "if_not": {}}
        self.assertEqual((plan_cards.label(s), plan_cards.lead(s), plan_cards.words(s)), ("`0100-x`:", "", "do this"))

    def test_a_flag_in_a_field_other_than_the_steps_is_still_made_harmless(self):
        out = plan_cards.fit({"do": "restart with --force now", "why": "w -x", "steps": ["a"], "keeps": "k", "rollback": "r"}, None)
        self.assertEqual(rules.check(out), [])
        self.assertIn("\u2010\u2010force", out["do"])

    def test_an_overview_line_longer_than_a_step_may_be_is_cut(self):
        out = plan_cards.fit({"do": "d", "why": "w", "steps": ["word " * 80], "keeps": "k", "rollback": "r"}, None)
        self.assertLessEqual(len(out["steps"][0]), 200)
        self.assertEqual(rules.check(out), [])

    def test_short_is_one_clean_line_of_meaning(self):
        text = '"Roll" the `cli` hosts. Then check the logs, see `ssh h1 true` and more words ' + "w " * 80
        out = plan_cards.short(text, None)
        self.assertEqual(out, "Roll the cli hosts")
        long = plan_cards.short("one " * 60, None)
        self.assertLessEqual(len(long), 120)
        self.assertTrue(long.endswith("…") and not long.endswith(" …"))
        self.assertEqual(plan_cards.short("ssh h1 true now", None), tr(None, "fit.commands"))
        self.assertEqual(plan_cards.short("one run of ansible --limit x", None), tr(None, "fit.commands"))

    def test_the_agreement_card_has_a_name_and_one_short_line_per_step_and_the_whole_text_is_in_the_thread(self):
        ps.write("cards", PLAN + "\n")
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        pb("ask", "cards")
        card = [b for k, b in self.bodies() if k == "confirm"][-1]
        self.assertEqual(rules.check(card), [])
        lines = [x for x in card["steps"] if x.startswith("`0")]
        self.assertEqual(len(lines), 3)
        for x in lines:
            self.assertLessEqual(len(x), 200)
            self.assertNotIn("done when", x)
            self.assertNotIn("\u2010", x)
        sent = self.sent().split("confirm --spec")[0]
        self.assertIn("rsync -a --delete /srv/app/ host-b:/srv/app/", sent)  # the whole text, before the card
        self.assertIn("else: stop", sent)

    def test_the_wake_warning_is_short_and_its_command_is_in_the_thread(self):
        from aipb import plan as cli
        text = tr(None, "ask.unwoken", "deployer")
        self.assertIsNone(rules.commandish(text))
        self.assertIn("deployer", text)

    def test_the_wake_warning_on_the_agreement_card_is_short_and_the_command_is_in_the_thread(self):
        ps.write("cards", PLAN + "\n")
        known = {"builder": {"inbox": True, "in_registry": True, "relaunch": "warn", "adapter": "claude",
                             "has_resume_session": True, "wakes_closed": False}}
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"}, known=known)
        pb("ask", "cards")
        card = [b for k, b in self.bodies() if k == "confirm"][-1]
        self.assertEqual(rules.check(card), [])
        self.assertIn("builder will not be woken when closed (the command is in the post above)", card["why"])
        self.assertIn("aimost wake add builder --relaunch on", self.sent().split("confirm --spec")[0])

    def test_a_command_line_goes_aside_when_there_is_a_thread(self):
        from aipb import plan
        spec = {"do": "d", "why": "w", "steps": ["a plain line", "restart with --force now"], "keeps": "k", "rollback": "r"}
        self.aimost(0)
        from aipb import config
        out = plan._commands_aside(config.load(), "cards", ROOT, spec)
        self.assertEqual(out["steps"], ["a plain line", tr(None, "fit.commands")])
        self.assertIn("restart with --force now", self.sent())
        self.assertIn("post --plain --thread " + ROOT, self.sent())

    def test_a_start_of_a_command_alone_is_no_meaning(self):
        self.assertEqual(plan_cards.short("do abc --flag", None), tr(None, "fit.commands"))
        self.assertEqual(plan_cards.short("prepare the host --flag", None), tr(None, "fit.commands"))  # the sentence holds a command
        self.assertEqual(plan_cards.short("", None), "")  # nothing to say: no pointer to a post that holds nothing
        self.assertEqual(plan_cards.short("prepare the host. then --flag", None), "prepare the host")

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
        self.assertEqual(plan_cards.meaning("", None), "")

    def test_a_step_without_a_meaning_is_its_name_and_who_only(self):
        ps.write("cards", PLAN.replace("  do       mover verify\n", "") + "\n")
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        pb("ask", "cards")
        card = [b for k, b in self.bodies() if k == "confirm"][-1]
        self.assertIn("`0100-preflight` — за builder".replace("за ", ""), [x.replace("за ", "") for x in card["steps"]])

    def test_the_text_of_a_step_with_fences_and_a_long_command_arrives_as_written(self):
        from aipb import config, plan
        do = "Run it:\n```\nrm -rf /tmp/x && echo " + "done " * 120 + "\n```\nand ````nested```` too"
        s = {"num": "0100-x", "what": "0100-x: Run it", "who": "bob", "done": "ok", "if_not": {"kind": "stop"}, "do": do,
             "require": "", "kind": "step"}
        self.aimost(0)
        plan._post_steps(config.load(), "cards", ROOT, [s])
        sent = self.sent()
        self.assertIn("post --plain --thread " + ROOT, sent)  # a plain post: the text is not re-broken
        body = plan_cards.fenced(plan_cards.full(s))
        self.assertTrue(body.startswith("`````\n"))  # a fence longer than the longest run inside
        self.assertIn(tr(None, "card.full", "cards", 1, 1, body), sent)  # byte for byte
        self.assertIn(do.replace("\n", "\n    "), sent)  # a continuation line keeps its indent: it is not a field of the step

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

    def test_a_reminder_names_the_step_once_in_backticks(self):
        from aipb import config, plan as cli
        plan_ = cli.load("cards")[1]
        text = plan_cards._text(config.load(), "cards", "step:0200-signoff", {"to": ["alice"], "asked": 0}, plan_, 7200)
        self.assertIn("step `0200-signoff` «", text)
        self.assertEqual(text.count("0200-signoff"), 1)

    def test_the_notice_to_the_actor_names_the_step_once_in_backticks(self):
        self.aimost(0)
        pb("watch")
        self.assertIn("step `0100-preflight` «mover verify»", self.sent())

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


if __name__ == "__main__":
    unittest.main()
