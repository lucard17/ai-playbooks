"""playbook-person-step-card: the timer pass orders the card of a person's ready step once, never waits for the press, and a
press of another person does not burn the step."""

import json
import os
import subprocess
import unittest
from unittest import mock

import ai_most_confirm_rules as rules
from aipb import plan as cli
from aipb import plan_cards
from aipb import plan_store as ps
from test_plan import PlanWorld, pb

ROOT = "t" * 26


def cards():
    return plan_cards.cards("delivery")


class Base(PlanWorld):
    """A plan whose step 4 is alice's and ready (steps 1-3 done), with a thread."""

    def setUp(self):
        super().setUp()
        self.agree()
        for who, n in (("builder", "1"), ("ai-most", "2")):
            self.as_(who); pb("start", "delivery", n); pb("done", "delivery", n, "--proof", "ok")
        self.as_("worker-7")
        pb("start", "delivery", "3"); pb("done", "delivery", "3", "--proof", "200")
        ps.append("delivery", {"ev": "thread", "root": ROOT, "sha": ps.digest("delivery", ps.read("delivery")[0])})

    def two_people(self):
        self.config({"playbook": {"people": ["alice", "bob"]}}, user=True)

    def oks(self):
        return [r for r in ps.journal("delivery") if r.get("ev") == "done" and r.get("step") == 4]

    def ask(self):
        return pb("ask", "delivery", "4")


class StepCard(Base):
    def watch(self):
        rc, out, err = pb("watch")
        self.assertEqual(rc, 0, err)
        return out

    def ordered(self):
        return [r for r in ps.journal("delivery") if r.get("ev") == "notified" and r.get("what") == "card"]

    def test_the_timer_pass_orders_the_card_without_waiting(self):
        self.aimost(0)
        out = self.watch()
        self.assertEqual(len(self.spawned), 1)
        name, n, key = self.spawned[0]
        self.assertEqual((name, n), ("delivery", "4"))
        rec = cards()[key]
        self.assertEqual((rec["to"], rec["pid"]), (["alice"], os.getpid()))
        self.assertEqual(rec["sha"], cli.load("delivery")[2])
        self.assertIn("card", out)
        self.assertEqual(len(self.ordered()), 1)
        self.assertNotIn("confirm --spec", self.sent())  # the pass itself posts no card and waits for none

    def test_the_plain_notice_stays_beside_the_card(self):
        self.aimost(0)
        self.watch()
        self.assertIn("type /playbook agree delivery 4", self.sent())

    def test_a_second_pass_orders_nothing(self):
        self.aimost(0)
        self.watch(); self.watch()
        self.assertEqual(len(self.spawned), 1)

    def test_an_open_card_of_the_step_blocks_a_second_one(self):
        self.aimost(0)
        plan_cards.open_card("delivery", "step:4", cli.load("delivery")[2], 4e9, ["alice"])
        self.watch()
        self.assertEqual(self.spawned, [])
        self.assertEqual(self.ordered(), [])

    def test_a_card_of_an_old_content_is_closed_and_the_step_is_asked_afresh(self):
        self.aimost(0)
        old = plan_cards.open_card("delivery", "step:4", "0" * 64, 4e9, ["alice"])
        self.watch()
        self.assertNotIn(old, cards())
        self.assertEqual(len(self.spawned), 1)

    def test_no_bridge_no_card(self):
        os.environ["AIPB_AIMOST"] = "-"
        self.watch()
        self.assertEqual(self.spawned, [])

    def test_a_child_that_cannot_start_leaves_the_plain_notice_and_tries_again(self):
        self.aimost(0)
        with mock.patch.object(plan_cards, "spawn_ask", side_effect=OSError("no fork")):
            self.watch()
        self.assertIn("type /playbook agree delivery 4", self.sent())
        self.assertEqual((self.ordered(), cards()), ([], {}))
        self.watch()
        self.assertEqual(len(self.spawned), 1)

    def test_the_ordered_ask_uses_its_own_record_and_closes_it(self):
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        self.watch()
        key = self.spawned[0][2]
        os.environ["AIPB_CARD"] = key
        rc, _, err = pb("ask", "delivery", "4")
        self.assertEqual(rc, 0, err)
        self.assertEqual(cards(), {})  # no second record was made, the ordered one is closed
        self.assertEqual(len(self.oks()), 1)
        self.assertNotIn("AIPB_CARD", os.environ)

    def test_spawn_starts_a_detached_ask_with_the_record(self):
        plan_cards.spawn_ask = self._spawn  # the real one, setUp put a fake
        try:
            with mock.patch("subprocess.Popen") as popen:
                plan_cards.spawn_ask("delivery", "4", "step:4#ab")
        finally:
            plan_cards.spawn_ask = self._fake_spawn
        args, kw = popen.call_args
        self.assertEqual(args[0][1:], ["-m", "aipb", "playbook", "ask", "delivery", "4"])
        self.assertEqual(kw["env"]["AIPB_CARD"], "step:4#ab")
        self.assertTrue(kw["start_new_session"])
        self.assertIs(kw["stdin"], subprocess.DEVNULL)


class WrongPress(Base):
    def sent_cards(self):
        return self.sent().count("confirm --spec -")

    def test_another_persons_press_orders_a_fresh_card_and_the_right_press_marks(self):
        self.two_people()
        self.aimost(0, confirm_seq=[{"id": "c1", "by": "bob"}, {"id": "c2", "by": "alice"}])
        rc, _, err = self.ask()
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.sent_cards(), 2)
        self.assertIn("pressed by bob, but it is alice's", self.sent())
        rec = self.oks()
        self.assertEqual((len(rec), rec[0]["by"]), (1, "alice"))
        self.assertEqual(plan_cards.cards("delivery"), {})

    def test_cards_are_addressed_to_the_person_each_time(self):
        self.two_people()
        self.aimost(0, confirm_seq=[{"id": "c1", "by": "bob"}, {"id": "c2", "by": "alice"}])
        self.ask()
        self.assertEqual(self.sent().count("--to alice --thread %s" % ROOT), 2)

    def test_a_press_that_keeps_coming_from_the_wrong_person_ends_after_three_fresh_cards(self):
        self.two_people()
        self.aimost(0, confirm_seq=[{"id": "c1", "by": "bob"}])
        rc, _, err = self.ask()
        self.assertEqual(rc, 1)
        self.assertEqual(self.sent_cards(), 4)
        self.assertIn("bob", err)
        self.assertEqual(self.oks(), [])
        self.assertEqual(cli.load("delivery")[3]["marks"][4], "wait")

    def test_a_press_without_a_name_is_not_reordered(self):
        self.two_people()
        self.aimost(0, confirm_seq=[{"id": "c1"}])
        rc, _, err = self.ask()
        self.assertEqual((rc, self.sent_cards()), (1, 1))

    def test_every_card_is_one_ai_most_accepts(self):
        self.two_people()
        self.aimost(0, confirm_seq=[{"id": "c1", "by": "bob"}, {"id": "c2", "by": "alice"}])
        self.ask()
        lines = self.sent().splitlines()
        specs = [json.loads(lines[i + 1]) for i, l in enumerate(lines) if l.startswith("confirm --spec -")]
        self.assertEqual(len(specs), 2)
        for spec in specs:
            self.assertEqual(rules.check(spec), [])


if __name__ == "__main__":
    unittest.main()
