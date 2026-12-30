"""playbook-mattermost, stage 2 (tasks 2.2-2.4): the agreement of a shared playbook is the server's — `aipb playbook ask` orders
the edge card in the plan's thread and hands the record id to the plugin; the terminal paths refuse; every shared command reads
the agreement from the server and a start checks the checkout against the server's entries."""

import json
import os
import subprocess

from unittest import mock

from aipb import bridge, plan, plan_cards, plan_share, plan_source
from aipb import plan_store as ps
from test_plan import PlanWorld, pb
from test_plan_blocks_run import CONCEPT, README, VALUES

SCRIPT = "#!/bin/sh\necho move\n"
HEALTH = "GET /plugins/ai-playbooks/api/v1/health"
SITE = "https://chat.example.test"
AGREEMENT = "GET /plugins/ai-playbooks/api/v1/playbooks/app-to-b/agreement"
AGREE = "POST /plugins/ai-playbooks/api/v1/playbooks/app-to-b/versions/1/agreement"
RECORD = "rec00000000000000000000001"


class Shared(PlanWorld):
    def setUp(self):
        super().setUp()
        self.repo = os.path.join(self.tmp, "repo")
        subprocess.run(["git", "init", "-q", self.repo], check=True)
        self.dir = os.path.join(self.repo, "work-plans", "move")
        self.script = os.path.join(self.dir, "scripts", "move.sh")
        self.write(os.path.join(self.dir, "plan.md"), CONCEPT)
        self.write(self.script, SCRIPT)
        self.case = os.path.join(self.dir, "runs", "20261130-1900_app-to-b")
        self.write(os.path.join(self.case, "values.env"), "# concept: work-plans/move/plan.md\n" + VALUES)
        self.write(os.path.join(self.case, "README.md"), README)
        self.assertEqual(pb("new", "--case", self.case)[0], 0)
        self.marker = ps.path("app-to-b", "shared.json")
        self.write(self.marker, json.dumps({"plugin": "ai-playbooks", "version": 1, "page": "/plug/ai-playbooks/app-to-b"}))
        ps.append("app-to-b", {"ev": "thread", "root": "abcdefghijklmnopqrstuvwxyz", "sha": "x"})  # the plan's thread exists

    # what the server would say, built from the checkout as the plugin builds it from its copies
    def server(self, agreed=False, **over):
        src = ps.source("app-to-b")
        payload, why = plan_share.payload("app-to-b")
        self.assertIsNotNone(payload, why)
        entries = [{"key": f["key"], "path": f["path"], "exec": f["exec"], "sha256": f["sha256"]} for f in payload["files"]]
        digest = plan_source.digest_of_entries(entries)
        line = "agree playbook app-to-b version 1 digest " + digest
        body = {"playbook": "app-to-b", "latest": 1, "digest": digest, "line": line, "agreed": agreed, "approvers": ["alice"], "edge_set": True}
        if agreed:
            body["agreement"] = {"playbook": "app-to-b", "version": 1, "digest": digest, "entries": entries, "agreed_by_name": "alice",
                                 "agreed_at": 1796000000, "via": "edge-card", "record": RECORD, "card": "card1"}
        body.update(over)
        return body, digest, line

    def routes(self, state, agree=None, **extra):
        r = {AGREEMENT: {"stdout": json.dumps(state)}, HEALTH: {"stdout": json.dumps({"status": "ok", "site_url": SITE})}}
        if agree is not None:
            r[AGREE] = agree
        return dict(api={"routes": r}, **extra)

    def posts(self):
        return [c for c in self.api_calls() if c["args"][1] == "POST"]

    def asked(self):
        return [l for l in self.sent().splitlines() if l.startswith("confirm")]

    def pressed(self, record=RECORD, **over):
        return json.dumps(dict({"id": "c0ffee01", "answer": "yes", "by": "alice", "user_id": "u1", "record": record}, **over))


class FlexCard(PlanWorld):
    def test_a_flexible_playbook_card_states_the_mode_and_allowance(self):
        from aipb import plan_format
        text = """# Playbook: flex card
Goal: the app moves
Mode: flexible

## Proposal
**Why.** a
**What changes.** b
**What does not change.** c
**Risks.** d
**Rollback.** e

```playbook
step 0100-a
  who:     builder
  say:     Does the work
  note    a note
  do      work
  ensure  `x` exits 0
  else    stop
```
"""
        strict = text.replace("Mode: flexible\n", "").replace("  note    a note\n", "")
        state = {"latest": 1, "line": "agree playbook x version 1 digest " + "a" * 64}
        pf, _ = plan_format.parse(text)
        ps_, _ = plan_format.parse(strict)
        card, why = plan_share.spec("x", state, pf, "/plug/ai-playbooks/x")
        self.assertEqual(why, "")
        self.assertIn("Mode: flexible — explanations (say, note)", card["steps"][-1])
        card2, why2 = plan_share.spec("x", state, ps_, "/plug/ai-playbooks/x")
        self.assertEqual(why2, "")
        self.assertEqual(card2["steps"], plan_share.CARD_STEPS)


class Ask(Shared):
    def test_the_card_goes_to_the_plan_thread_and_the_record_goes_to_the_plugin(self):
        state, digest, line = self.server()
        ok = {"stdout": json.dumps({"playbook": "app-to-b", "version": 1, "digest": digest, "agreed_by": "alice", "agreed_at": 1})}
        self.aimost(**self.routes(state, ok, confirm_stdout=self.pressed()))
        rc, out, err = pb("ask", "app-to-b")
        self.assertEqual(rc, 0, err)
        (confirm,) = self.asked()
        self.assertIn("--thread abcdefghijklmnopqrstuvwxyz", confirm)  # the plan's thread
        self.assertIn("--json", confirm)
        self.assertIn("--to alice", confirm)  # the playbook's approvers, as the server names them
        spec = json.loads(self.sent().split(confirm + "\n", 1)[1].splitlines()[0])
        self.assertEqual(spec["commands"], [line])  # what is agreed: the playbook, the version and the digest, one line
        self.assertIn("/plug/ai-playbooks/app-to-b", spec["why"])  # the card links to the page
        # the card's own title, which ai-most draws as `Confirm: <do>`, names the playbook and the version: the plugin reads it too
        self.assertEqual(spec["do"], "agree to playbook app-to-b, version 1")
        (post,) = self.posts()
        self.assertEqual(json.loads(post["body"]), {"record": RECORD})
        self.assertIn("agreed by alice", out)
        # nothing is written to the local journal as an agreement: the server holds it
        self.assertEqual([r for r in ps.journal("app-to-b") if r.get("ev") == "approve"], [])

    def test_the_card_is_for_every_approver_the_server_names_else_for_the_owner(self):
        for over, want in (({"approvers": ["alice", "bob"]}, "--to alice,bob"), ({"approvers": [], "owner": "carol"}, "--to carol"),
                           ({"approvers": None, "owner": "carol"}, "--to carol"), ({"approvers": [], "owner": ""}, None)):
            state, _, _ = self.server(**over)
            self.aimost(rc=1, **self.routes(state, confirm_stdout=json.dumps({"id": "c0ffee01", "answer": "no", "by": "alice", "user_id": "u1"})))
            pb("ask", "app-to-b")
            confirm = self.asked()[-1]  # the log of the fake ai-most keeps every round
            if want:
                self.assertIn(want + " ", confirm + " ")
            else:
                self.assertNotIn("--to", confirm)

    def goal_card(self, goal):
        """The card of a plan whose goal is `goal` (the strict fake applies ai-most's rules and refuses with code 4)."""
        self.write(os.path.join(self.case, "values.env"), "# concept: work-plans/move/plan.md\n" + VALUES.replace("NEW=host-b", "NEW=" + goal))
        state, digest, _ = self.server()
        ok = {"stdout": json.dumps({"playbook": "app-to-b", "version": 1, "digest": digest, "agreed_by": "alice", "agreed_at": 1})}
        self.aimost(**self.routes(state, ok, confirm_stdout=self.pressed()))
        rc, _, err = pb("ask", "app-to-b")
        refused = os.path.join(self.tmp, "refused")
        return rc, err, self.sent(), open(refused).read() if os.path.exists(refused) else ""

    def test_a_goal_that_looks_like_a_command_is_still_a_card_ai_most_accepts(self):
        for goal in ("-d", "--dry-run", "x && y", "`id`", "a; b", "x | y", "$(id)"):
            before = len(self.posts())
            rc, err, sent, refused = self.goal_card(goal)
            self.assertEqual((rc, refused), (0, ""), "%s: %s" % (goal, err))
            self.assertEqual(len(self.posts()), before + 1, goal)

    def test_the_description_of_every_command_like_goal_passes_ai_mosts_own_rules(self):
        import ai_most_confirm_rules
        for goal in ("-d", "--dry-run", "x && y", "`id`", "a; b", "x | y", "$(id)", "rm -rf x", "-a " * 200):
            card, why = plan_share.spec("app-to-b", {"latest": 1, "line": "agree playbook app-to-b version 1 digest " + "a" * 64},
                                        {"goal": "the app runs on " + goal}, "/plug/ai-playbooks/app-to-b")
            self.assertEqual((ai_most_confirm_rules.check(card), why), ([], ""), goal)
            self.assertIn("/plug/ai-playbooks/app-to-b", card["why"], goal)

    def test_a_long_goal_never_cuts_off_the_page_or_the_title(self):
        rc, err, sent, refused = self.goal_card("x" * 2000)
        self.assertEqual((rc, refused), (0, ""), err)
        spec = json.loads(sent.split("confirm --spec -", 1)[1].split("\n", 2)[1])
        self.assertEqual(spec["do"], "agree to playbook app-to-b, version 1")
        self.assertIn("/plug/ai-playbooks/app-to-b", spec["why"])
        self.assertLessEqual(len(spec["why"]), 300)

    def test_a_name_too_long_for_the_card_title_is_said_and_asks_nothing(self):
        spec, why = plan_share.spec("n" * 150, {"latest": 1, "line": "l"}, {"goal": "g"}, "/p")
        self.assertIsNone(spec)
        self.assertIn("name", why)

    def test_the_configured_ask_timeout_is_the_cards_press_window(self):
        self.config({"playbook": {"people": ["alice"], "ask_timeout": 777}}, user=True)
        state, _, _ = self.server()
        self.aimost(rc=1, **self.routes(state, confirm_stdout=json.dumps({"id": "c0ffee01", "answer": "no", "by": "alice"})))
        pb("ask", "app-to-b")
        self.assertIn("--timeout 777 ", self.asked()[-1] + " ")

    def test_the_card_carries_its_life_as_the_ttl_of_its_description(self):
        for conf, want in (({}, 7200), ({"card_timeout": 600}, 600), ({"card_timeout": 10 ** 9}, 7 * 86400)):
            state, _, _ = self.server()
            self.config({"playbook": conf}, user=True)
            self.aimost(rc=1, **self.routes(state, confirm_stdout=json.dumps({"id": "c0ffee01", "answer": "no", "by": "alice"})))
            pb("ask", "app-to-b")
            lines = self.sent().splitlines()
            body = [lines[i + 1] for i, l in enumerate(lines) if l.startswith("confirm")][-1]
            self.assertEqual(json.loads(body)["ttl"], want, conf)

    def test_the_press_window_is_the_card_timeout_a_day_by_default_as_for_a_local_card(self):
        state, _, _ = self.server()
        for conf, want in (({}, "7200"), ({"ask_timeout": 120}, "120"), ({"ask_timeout": 120, "card_timeout": 600}, "600")):
            self.config({"playbook": conf}, user=True)
            self.aimost(rc=1, **self.routes(state, confirm_stdout=json.dumps({"id": "c0ffee01", "answer": "no", "by": "alice"})))
            pb("ask", "app-to-b")
            self.assertIn("--timeout %s " % want, self.asked()[-1] + " ", conf)

    def test_the_card_is_registered_for_the_reminders_while_it_waits_and_closed_after(self):
        state, _, _ = self.server()
        seen = {}
        real = bridge.confirm_card

        def spy(*a, **kw):
            seen.update(plan_cards.cards("app-to-b"))
            return real(*a, **kw)
        for out in ({"rc": 1, "confirm_stdout": json.dumps({"id": "c0ffee01", "answer": "no", "by": "alice"})},
                    {"rc": 0, "confirm_stdout": self.pressed()}):
            seen.clear()
            self.aimost(**self.routes(state, **out))
            with mock.patch.object(bridge, "confirm_card", spy):
                pb("ask", "app-to-b")
            (key, card), = seen.items()
            self.assertEqual(plan_cards.base(key), "agree")
            self.assertEqual((card["to"], card["sha"]), (["alice"], plan.load("app-to-b")[2]))
            self.assertAlmostEqual(card["until"] - card["asked"], 7200, delta=1)
            self.assertEqual(plan_cards.cards("app-to-b"), {})  # closed whatever the press said
        with mock.patch.object(bridge, "confirm_card", side_effect=RuntimeError("boom")):
            with self.assertRaises(RuntimeError):
                pb("ask", "app-to-b")
        self.assertEqual(plan_cards.cards("app-to-b"), {})

    def test_a_press_of_someone_who_is_not_an_approver_agrees_nothing_and_the_thread_is_told(self):
        state, _, _ = self.server()
        for rc, answer in ((0, "yes"), (1, "no")):
            before, notes = len(self.posts()), self.sent().count("not an approver")
            self.aimost(rc=rc, **self.routes(state, confirm_stdout=self.pressed(by="mallory", answer=answer)))
            code, _, err = pb("ask", "app-to-b")
            self.assertEqual(code, 1)
            self.assertIn("mallory", err)
            self.assertEqual(len(self.posts()), before, "nothing goes to the plugin")
            note = [l for l in self.sent().splitlines() if "mallory" in l and "not an approver" in l and "nothing" in l]
            self.assertEqual(self.sent().count("not an approver"), notes + 1, self.sent())
            self.assertIn("aipb playbook ask app-to-b", note[-1])
            self.assertIn("alice", note[-1])

    def test_an_approver_in_other_case_is_an_approver(self):
        state, digest, _ = self.server()
        ok = {"stdout": json.dumps({"playbook": "app-to-b", "version": 1, "digest": digest, "agreed_by": "Alice", "agreed_at": 1})}
        self.aimost(**self.routes(state, ok, confirm_stdout=self.pressed(by="Alice")))
        self.assertEqual(pb("ask", "app-to-b")[0], 0)

    def test_random_goals_never_make_a_card_ai_most_refuses(self):
        import ai_most_confirm_rules
        import random
        rnd = random.Random(20261208)
        bits = ["-a", "--x", "--a", "-d", "--why", "&&", "||", "|", ";", "`", "$(", "rm", "git", "sh", "bin/x", "/bin/tool", "x", " ",
                "  ", "-", "--", "=", "foo", "ssh host", "-1", "\t", "a-b", "--a=b", "(-q)", "\"-z\"", "`-k`"]
        for _ in range(2000):
            goal = "".join(rnd.choice(bits) + rnd.choice(["", " ", "  "]) for _ in range(rnd.randint(1, 30))) or "g"
            card, why = plan_share.spec("app-to-b", {"latest": 1, "line": "agree playbook app-to-b version 1 digest " + "a" * 64},
                                        {"goal": goal}, "/plug/ai-playbooks/app-to-b")
            self.assertEqual((ai_most_confirm_rules.check(card), why), ([], ""), repr(goal))

    def test_one_letter_long_flags_are_neutralised(self):
        import ai_most_confirm_rules
        for goal in ("--a", "--x", "run --a now", "(--q)", "--a --b -c"):
            card = plan_cards.fit({"do": goal, "why": "w", "keeps": "k", "rollback": "r", "steps": ["a step"]})
            self.assertEqual(ai_most_confirm_rules.check(card), [], goal)

    def test_both_hyphens_of_a_long_flag_are_neutralised(self):
        import ai_most_confirm_rules
        card = plan_cards.fit({"do": "restart with --force now", "why": "w", "keeps": "k", "rollback": "r", "steps": ["s " + "x"]})
        self.assertIn("\u2010\u2010force", card["do"])  # not "\u2010-force": the second dash would still read as a flag
        self.assertEqual(ai_most_confirm_rules.check(card), [])

    def test_a_page_link_that_cannot_fit_the_card_is_said_and_asks_nothing(self):
        state = {"latest": 1, "line": "l"}
        card, why = plan_share.spec("app-to-b", state, {"goal": "g"}, "/plug/ai-playbooks/" + "p" * 400)
        self.assertIsNone(card)
        self.assertIn("link", why)
        card, why = plan_share.spec("app-to-b", state, {"goal": "g"}, "/plug/" + "p" * 250)  # fits with the words around it
        self.assertEqual(why, "")
        self.assertIn("p" * 250, card["why"])

    def test_a_decline_is_not_an_agreement_and_sends_nothing(self):
        state, _, _ = self.server()
        self.aimost(rc=1, **self.routes(state, confirm_stdout=json.dumps({"id": "c0ffee01", "answer": "no", "by": "alice", "user_id": "u1"})))
        rc, _, err = pb("ask", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("not agreed", err)
        self.assertEqual(self.posts(), [])

    def test_the_server_refusing_the_record_is_said_with_its_reason(self):
        state, _, _ = self.server()
        refuse = {"rc": 1, "stdout": json.dumps({"error": "bob is not among the approvers of app-to-b"}), "stderr": "HTTP 403"}
        self.aimost(**self.routes(state, refuse, confirm_stdout=self.pressed()))
        rc, _, err = pb("ask", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("not among the approvers", err)

    def test_an_answer_with_no_record_is_not_sent(self):
        state, _, _ = self.server()
        self.aimost(**self.routes(state, confirm_stdout=json.dumps({"id": "c0ffee01", "answer": "yes", "by": "alice"})))
        rc, _, err = pb("ask", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("record", err)
        self.assertEqual(self.posts(), [])

    def test_a_press_that_is_not_a_yes_or_names_no_record_is_not_sent(self):
        state, _, _ = self.server()
        for rc, out in ((0, self.pressed(answer="no")), (0, self.pressed(record="")), (1, self.pressed()), (2, self.pressed())):
            self.aimost(rc=rc, **self.routes(state, confirm_stdout=out))
            self.assertEqual(pb("ask", "app-to-b")[0], 1, out)
            self.assertEqual(self.posts(), [], out)

    def test_other_copies_on_the_server_than_in_the_checkout_ask_nothing(self):
        state, _, _ = self.server(digest="0" * 64)
        self.aimost(**self.routes(state))
        rc, _, err = pb("ask", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("share", err)
        self.assertEqual(self.asked(), [])

    def test_an_agreed_playbook_is_not_asked_again(self):
        state, _, _ = self.server(agreed=True)
        self.aimost(**self.routes(state))
        rc, out, _ = pb("ask", "app-to-b")
        self.assertEqual((rc, self.asked()), (0, []))
        self.assertIn("already agreed", out)

    def test_an_unreachable_server_asks_nothing(self):
        self.aimost(api={"rc": 2, "stderr": "no answer within 20 s"})
        rc, _, err = pb("ask", "app-to-b")
        self.assertEqual((rc, self.asked()), (1, []))
        self.assertIn("unreachable", err)

    def test_a_plan_that_does_not_pass_check_asks_nothing(self):
        state, _, _ = self.server()
        self.aimost(known={}, **self.routes(state))
        rc, _, err = pb("ask", "app-to-b")
        self.assertEqual((rc, self.asked()), (1, []))
        self.assertIn("cannot be agreed yet", err)


class Approvers(Shared):
    """Who may agree to a shared playbook is the server's answer (the Approvers line, else the owner of the name), not this
    machine's `playbook.people`; a local playbook keeps its own list."""

    def with_line(self, line):
        self.write(os.path.join(self.dir, "plan.md"), CONCEPT.replace("\nCurator:", "\n%s\nCurator:" % line, 1))

    def approver_problems(self):
        return [p for p in plan.problems(plan.config.load(), "app-to-b") if p.startswith("Approvers:")]

    def test_a_shared_playbook_may_name_an_approver_this_machine_does_not_list(self):
        self.with_line("Approvers: carol")
        self.config({"playbook": {"people": ["alice"]}}, user=True)
        self.aimost()
        os.remove(self.marker)  # local: only this machine's people can be approvers
        self.assertEqual(len(self.approver_problems()), 1)
        self.write(self.marker, json.dumps({"plugin": "ai-playbooks", "version": 1, "page": "/plug/ai-playbooks/app-to-b"}))
        state, _, _ = self.server()
        self.aimost(**self.routes(state))
        self.assertEqual(self.approver_problems(), [])  # shared: the server checks who may press

    def test_the_card_of_a_shared_playbook_without_a_line_is_for_the_owner_the_server_names(self):
        self.config({"playbook": {"people": ["alice", "bob"]}}, user=True)
        state, _, _ = self.server(approvers=[], owner="carol")
        self.aimost(rc=1, **self.routes(state, confirm_stdout=json.dumps({"id": "c0ffee01", "answer": "no", "by": "carol"})))
        pb("ask", "app-to-b")
        self.assertIn("--to carol ", self.asked()[-1] + " ")  # not alice,bob: the local default is for local playbooks


class Terminal(Shared):
    def test_the_terminal_agreement_of_a_shared_playbook_is_refused_and_points_to_the_card(self):
        state, _, _ = self.server()
        self.aimost(**self.routes(state))
        out = plan.handle_prompt({"session_id": "s", "prompt": "/playbook agree app-to-b", "cwd": self.project})
        self.assertIn("shared", out)
        self.assertIn("card", out)
        self.assertIn("aipb playbook ask app-to-b", out)
        self.assertEqual([r for r in ps.journal("app-to-b") if r.get("ev") == "approve"], [])
        # and the library path of the same agreement
        ok, text = plan.approve(plan.config.load(), "app-to-b", "terminal", "s", "alice")
        self.assertFalse(ok)
        self.assertIn("card", text)

    def test_a_local_playbook_is_agreed_in_the_terminal_as_before(self):
        os.unlink(self.marker)
        self.aimost()
        ok, text = plan.approve(plan.config.load(), "app-to-b", "terminal", "s", "alice")
        self.assertTrue(ok, text)


class Reads(Shared):
    """Every command that reads a shared playbook reads its agreement from the server."""

    def load(self):
        return plan.load("app-to-b")[3]

    def test_the_servers_agreement_makes_the_playbook_agreed_here(self):
        state, digest, _ = self.server(agreed=True)
        self.aimost(**self.routes(state))
        st = self.load()
        self.assertTrue(st["current"])
        self.assertEqual((st["agreed"]["by"], st["agreed"]["via"], st["agreed"]["sha"]), ("alice", "edge-card", digest))
        self.assertIn("agreed by alice", plan._agreement_line(st))

    def test_a_local_approve_record_does_not_agree_a_shared_playbook(self):
        state, _, _ = self.server()
        self.aimost(**self.routes(state))
        text, _, sha, _ = plan.load("app-to-b")
        ps.append("app-to-b", {"ev": "approve", "by": "alice", "via": "terminal", "sha": sha})
        st = self.load()
        self.assertFalse(st["current"])
        self.assertIn("card", plan._agreement_line(st))

    def test_a_start_is_refused_naming_the_file_that_differs_from_the_servers_entries(self):
        state, _, _ = self.server(agreed=True)
        self.aimost(**self.routes(state))
        self.write(self.script, SCRIPT + "echo more\n")
        st = self.load()
        self.assertFalse(st["current"])
        self.assertTrue(any("concept-file:scripts/move.sh" in c for c in st["changed_files"]), st["changed_files"])
        rc, _, err = pb("start", "app-to-b", "1")
        self.assertEqual(rc, 1)
        self.assertIn("concept-file:scripts/move.sh", err)

    def test_a_start_is_refused_while_the_server_cannot_be_asked(self):
        self.aimost(api={"rc": 2, "stderr": "no answer within 20 s"})
        rc, _, err = pb("start", "app-to-b", "1")
        self.assertEqual(rc, 1)
        self.assertIn("server", err)

    def test_verify_reads_the_server_and_names_a_file(self):
        state, _, _ = self.server(agreed=True)
        self.aimost(**self.routes(state))
        rc, out, err = pb("verify", "app-to-b")
        self.assertEqual(rc, 0, err)
        self.assertIn("matches the agreement", out)
        self.write(self.script, SCRIPT + "echo more\n")
        rc, out, err = pb("verify", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("DIFFERS", out)
        self.assertIn("concept-file:scripts/move.sh", out + err)

    def test_the_executable_bit_is_compared_with_the_servers(self):
        state, _, _ = self.server(agreed=True)
        self.aimost(**self.routes(state))
        os.chmod(self.script, 0o755)
        self.assertFalse(self.load()["current"])
        # the server holds the script executable and so does the checkout
        state, _, _ = self.server(agreed=True)
        self.aimost(**self.routes(state))
        self.assertTrue(self.load()["current"])
        os.chmod(self.script, 0o644)  # the bit went away here: the file that differs is named
        st = self.load()
        self.assertFalse(st["current"])
        self.assertTrue(any("concept-file:scripts/move.sh" in c for c in st["changed_files"]), st["changed_files"])

    def test_a_playbook_that_was_never_shared_never_asks_the_server(self):
        os.unlink(self.marker)
        self.aimost()
        self.load()
        self.assertEqual(self.api_calls(), [])

    def test_an_agreement_that_ended_with_a_new_version_says_what_was_carried(self):
        state, digest, _ = self.server(agreed=False, ended={"version": 1, "ended_why": "version 2 was shared"}, carried=["1"], changed=["2"])
        self.aimost(**self.routes(state))
        line = plan._agreement_line(self.load())
        self.assertIn("version 2 was shared", line)
        self.assertIn("card", line)
