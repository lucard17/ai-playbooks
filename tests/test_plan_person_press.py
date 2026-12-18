"""playbook-person-press: a person's step is asked of that person and marked only by their own press."""

import json
import os
import unittest

from aipb import bridge
from aipb import plan as cli
from aipb import plan_format as pf
from aipb import plan_store as ps
from test_plan import PERSON_IF, PlanWorld, pb

ROOT = "t" * 26


class PersonPress(PlanWorld):
    def setUp(self):
        super().setUp()
        self.agree()
        for who, n in (("builder", "1"), ("ai-most", "2")):
            self.as_(who); pb("start", "delivery", n); pb("done", "delivery", n, "--proof", "ok")
        self.as_("worker-7")
        pb("start", "delivery", "3"); pb("done", "delivery", "3", "--proof", "200")
        self.seed_thread()

    def seed_thread(self):
        ps.append("delivery", {"ev": "thread", "root": ROOT, "sha": ps.digest("delivery", ps.read("delivery")[0])})

    def two_people(self):
        self.config({"playbook": {"people": ["alice", "bob"]}}, user=True)

    def oks(self, n=4):
        return [r for r in ps.journal("delivery") if r.get("ev") == "done" and r.get("step") == n]

    def ask(self):
        return pb("ask", "delivery", "4")

    def test_the_card_is_addressed_to_the_steps_person_and_asks_who_pressed(self):
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        self.assertEqual(self.ask()[0], 0)
        self.assertIn("confirm --spec - --timeout 7200 --to alice --thread %s --json" % ROOT, self.sent())

    def test_the_card_goes_into_the_plans_thread_even_on_a_retry(self):
        self.aimost(0, no_json_flag=True, confirm_id="c1")
        self.assertEqual(self.ask()[0], 0)
        self.assertIn("--to alice --thread %s\n" % ROOT, self.sent())

    def test_a_thread_is_created_when_there_is_none(self):
        ps.write("lone", PERSON_IF)
        ps.append("lone", {"ev": "approve", "by": "alice", "via": "terminal", "sha": ps.digest("lone", PERSON_IF)})
        self.as_("builder")
        pb("start", "lone", "0100-pre"); pb("done", "lone", "0100-pre", "--proof", "ls 0")
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        rc, _, err = pb("ask", "lone", "0200-carried")
        self.assertEqual(rc, 0, err)
        self.assertIn("post --new-thread", self.sent())
        self.assertIn("--thread abcdefghijklmnopqrstuvwxyz --json", self.sent())

    def test_no_thread_is_a_refusal_and_no_card(self):
        ps.write("lone", PERSON_IF)
        ps.append("lone", {"ev": "approve", "by": "alice", "via": "terminal", "sha": ps.digest("lone", PERSON_IF)})
        self.as_("builder")
        pb("start", "lone", "0100-pre"); pb("done", "lone", "0100-pre", "--proof", "ls 0")
        self.aimost(1, post_rc=1)  # the thread cannot be posted
        rc, _, err = pb("ask", "lone", "0200-carried")
        self.assertEqual(rc, 1)
        self.assertIn("cannot ask: no chat thread for the playbook", err)
        self.assertNotIn("confirm", self.sent())
        self.assertEqual([r for r in ps.journal("lone") if r.get("ev") == "decide"], [])

    def test_the_right_presser_is_recorded(self):
        self.two_people()
        self.aimost(0, confirm_json={"id": "c1", "by": "Alice", "user_id": "u1", "record": "r"})
        rc, _, err = self.ask()
        self.assertEqual(rc, 0, err)
        rec = self.oks()
        self.assertEqual((len(rec), rec[0]["by"], rec[0]["via"]), (1, "Alice", "chat"))
        self.assertIn("chat: ok from Alice", rec[0]["proof"])

    def test_the_wrong_presser_marks_nothing_and_names_both(self):
        self.two_people()
        self.aimost(0, confirm_json={"id": "c1", "by": "bob"})
        rc, _, err = self.ask()
        self.assertEqual(rc, 1)
        self.assertIn("alice", err)
        self.assertIn("bob", err)
        self.assertEqual(self.oks(), [])
        self.assertEqual(cli.load("delivery")[3]["marks"][4], "wait")

    def test_the_owner_pressing_a_persons_card_is_not_the_person(self):
        self.aimost(0, confirm_json={"id": "c1", "by": "owner-login"})  # one person in the config: still refused
        rc, _, err = self.ask()
        self.assertEqual(rc, 1)
        self.assertIn("owner-login", err)
        self.assertEqual(self.oks(), [])

    def test_an_unknown_presser_is_accepted_for_the_one_person_of_the_install(self):
        self.aimost(0, no_json_flag=True, confirm_id="c1")
        rc, _, err = self.ask()
        self.assertEqual(rc, 0, err)
        rec = self.oks()
        self.assertEqual((len(rec), rec[0]["by"], rec[0]["via"]), (1, "alice", "chat"))
        # the old ai-most refused the flag before posting; the call was repeated once without it
        self.assertEqual(self.read(os.path.join(self.tmp, "rejected")).count("--json"), 1)
        sent = self.sent()
        self.assertEqual(sent.count("confirm --spec -"), 1)
        self.assertNotIn("--json", sent)
        self.assertIn("--to alice", sent)

    def test_an_unknown_presser_with_two_people_is_refused(self):
        self.two_people()
        self.aimost(0, no_json_flag=True, confirm_id="c1")
        rc, _, err = self.ask()
        self.assertEqual(rc, 1)
        self.assertIn("this ai-most does not say who pressed; update ai-most", err)
        self.assertEqual(self.oks(), [])

    def test_a_malformed_answer_is_an_unknown_presser(self):
        self.two_people()
        self.aimost(0, confirm_json="{not json")
        rc, _, err = self.ask()
        self.assertEqual(rc, 1)
        self.assertIn("update ai-most", err)
        self.assertEqual(self.oks(), [])

    def test_a_malformed_answer_with_one_person_is_accepted_as_before(self):
        self.aimost(0, confirm_json="{not json")
        self.assertEqual(self.ask()[0], 0)
        self.assertEqual(self.oks()[0]["by"], "alice")

    def test_a_refused_to_is_a_clear_failure(self):
        self.aimost(2, stderr="aimost confirm: --to alice: not an allowed confirmer")
        rc, _, err = self.ask()
        self.assertEqual(rc, 1)
        self.assertIn("cannot ask: aimost confirm: --to alice: not an allowed confirmer", err)
        self.assertEqual(self.sent().count("confirm --spec -"), 1)  # no retry: only "unrecognized arguments" retries
        self.assertEqual(self.oks(), [])

    def test_no_answer_marks_nothing(self):
        self.aimost(2)
        rc, _, err = self.ask()
        self.assertEqual(rc, 1)
        self.assertIn("no answer in time", err)
        self.assertEqual(self.oks(), [])
        self.assertEqual(self.sent().count("confirm --spec -"), 1)

    def test_a_press_of_no_does_not_mark_the_step_done(self):  # it fails the step: tests/test_plan_approvers.py (Cannot)
        self.aimost(1, confirm_json={"id": "c1", "by": "alice"})
        rc, _, err = self.ask()
        self.assertEqual(rc, 1)
        self.assertIn("declined", err)
        self.assertEqual(self.oks(), [])

    def test_a_no_with_an_unknown_presser_is_just_declined(self):
        self.two_people()
        self.aimost(1, no_json_flag=True)
        rc, _, err = self.ask()
        self.assertEqual(rc, 1)
        self.assertIn("declined", err)
        self.assertNotIn("update ai-most", err)

    def test_whitespace_around_by_is_not_part_of_the_login(self):
        self.two_people()
        self.aimost(0, confirm_json={"id": "c1", "by": " alice\n"})
        self.assertEqual(self.ask()[0], 0)
        self.assertEqual(self.oks()[0]["by"], "alice")

    def test_a_looser_complaint_is_not_a_missing_flag(self):
        self.aimost(2, stderr="aimost confirm: error: unrecognised option --thread")
        rc, _, err = self.ask()
        self.assertEqual(rc, 1)
        self.assertEqual(self.sent().count("confirm --spec -"), 1)

    def test_no_by_a_wrong_presser_marks_nothing(self):
        self.aimost(1, confirm_json={"id": "c1", "by": "bob"})
        self.two_people()
        rc, _, err = self.ask()
        self.assertEqual(rc, 1)
        self.assertIn("bob", err)


class PersonPressCondition(PlanWorld):
    def setUp(self):
        super().setUp()
        self.config({"playbook": {"people": ["alice", "bob"]}}, user=True)
        ps.write("ifs", PERSON_IF)
        ps.append("ifs", {"ev": "approve", "by": "alice", "via": "terminal", "sha": ps.digest("ifs", PERSON_IF)})
        self.as_("builder")
        pb("start", "ifs", "0100-pre"); pb("done", "ifs", "0100-pre", "--proof", "ls 0")
        ps.append("ifs", {"ev": "thread", "root": ROOT, "sha": ps.digest("ifs", PERSON_IF)})

    def decided(self):
        return [r for r in ps.journal("ifs") if r.get("ev") == "decide"]

    def test_the_right_presser_decides(self):
        self.aimost(1, confirm_json={"id": "c1", "by": "alice"})
        rc, _, err = pb("ask", "ifs", "0200-carried")
        self.assertEqual(rc, 0, err)
        rec = self.decided()
        self.assertEqual((len(rec), rec[0]["value"], rec[0]["by"], rec[0]["via"]), (1, "no", "alice", "chat"))
        self.assertIn("--to alice", self.sent())

    def test_the_wrong_presser_decides_nothing(self):
        self.aimost(0, confirm_json={"id": "c1", "by": "bob"})
        rc, _, err = pb("ask", "ifs", "0200-carried")
        self.assertEqual(rc, 1)
        self.assertIn("bob", err)
        self.assertEqual(self.decided(), [])

    def test_an_unknown_presser_with_two_people_decides_nothing(self):
        self.aimost(0, no_json_flag=True)
        rc, _, err = pb("ask", "ifs", "0200-carried")
        self.assertEqual(rc, 1)
        self.assertIn("update ai-most", err)
        self.assertEqual(self.decided(), [])

    def test_a_no_of_an_unknown_presser_decides_nothing_either(self):
        self.aimost(1, no_json_flag=True)
        rc, _, err = pb("ask", "ifs", "0200-carried")
        self.assertEqual(rc, 1)
        self.assertIn("update ai-most", err)
        self.assertEqual(self.decided(), [])


class ConfirmBy(unittest.TestCase):
    """The adapter: the one place that reads who pressed."""

    class P:
        def __init__(self, out):
            self.stdout = out

    def test_reads_by(self):
        self.assertEqual(bridge.confirm_by(self.P('{"id": "c", "by": "alice"}')), "alice")

    def test_unknown_when_not_said(self):
        for out in ("", "c1\n", "{not json", "[]", '{"id": "c"}', '{"by": ""}', '{"by": 3}'):
            self.assertIsNone(bridge.confirm_by(self.P(out)), out)
        self.assertIsNone(bridge.confirm_by(None))


if __name__ == "__main__":
    unittest.main()

GO_PLAN = """# Playbook: gated
Goal: a step that waits for the person's go.
Curator: builder

## Proposal
**Why.** A test of the go card.
**What changes.** Nothing.
**What does not change.** Everything.
**Risks.** None.
**Rollback.** None.

```playbook
step 0100-first confirm
  who:     builder
  say:     does the work
  do       make ship
  ensure   `make check` exits 0
  else     stop
```
"""


class GoCardInTheThread(PlanWorld):
    """The go card of a Confirm step is asked in the plan's thread, of the approvers — not as a post of its own."""

    def setUp(self):
        super().setUp()
        ps.write("gated", GO_PLAN)
        ps.append("gated", {"ev": "approve", "by": "alice", "via": "terminal", "sha": ps.digest("gated", GO_PLAN)})
        ps.append("gated", {"ev": "thread", "root": ROOT, "sha": ps.digest("gated", GO_PLAN)})
        self.config({"playbook": {"people": ["alice", "bob"]}}, user=True)
        self.as_("builder")

    def goes(self):
        return [r for r in ps.journal("gated") if r.get("ev") == "go"]

    def test_the_go_card_goes_into_the_plans_thread_to_the_approvers(self):
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        rc, out, err = pb("start", "gated", "0100-first")
        self.assertEqual(rc, 0, out + err)
        self.assertIn("--to alice,bob --thread %s --json" % ROOT, self.sent())
        self.assertEqual([r["by"] for r in self.goes()], ["alice"])

    def test_a_go_card_with_no_thread_is_refused_with_its_reason_and_no_card_is_sent(self):
        ps.write("lone-go", GO_PLAN)
        ps.append("lone-go", {"ev": "approve", "by": "alice", "via": "terminal", "sha": ps.digest("lone-go", GO_PLAN)})
        self.aimost(1, post_rc=1)  # the thread cannot be posted
        rc, out, err = pb("start", "lone-go", "0100-first")
        self.assertEqual(rc, 1)
        self.assertIn("no chat thread for the playbook", out + err)
        self.assertNotIn("confirm --spec", self.sent())

    def test_a_press_of_someone_who_may_not_approve_is_not_the_go(self):
        self.aimost(0, confirm_json={"id": "c1", "by": "mallory"})
        self.assertEqual(pb("start", "gated", "0100-first")[0], 1)
        self.assertEqual(self.goes(), [])

    def test_a_wrong_press_burns_the_card_and_a_fresh_one_goes_up_for_the_approvers(self):
        self.aimost(0, confirm_seq=[{"id": "c1", "by": "mallory"}, {"id": "c2", "by": "bob"}])
        rc, out, err = pb("start", "gated", "0100-first")
        self.assertEqual(rc, 0, out + err)
        self.assertEqual(self.sent().count("confirm --spec -"), 2)
        self.assertEqual([r["by"] for r in self.goes()], ["bob"])
