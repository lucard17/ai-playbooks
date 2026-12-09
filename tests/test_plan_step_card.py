"""playbook-person-step-card: the timer pass orders the card of a person's ready step once, never waits for the press, and a
press of another person does not burn the step."""

import json
import os
import signal
import subprocess
import sys
import time
import types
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

    def dead_pid(self):
        p = subprocess.Popen([sys.executable, "-c", "pass"])
        p.wait()
        return p.pid

    def test_a_card_whose_process_is_gone_is_ordered_again_up_to_three_times(self):
        self.aimost(0)
        self.spawn_pid = self.dead_pid()
        for _ in range(5):
            self.watch()
        self.assertEqual(len(self.spawned), 3)
        self.assertEqual(len(self.ordered()), 3)
        self.assertIn("type /playbook agree delivery 4", self.sent())  # the plain notice is what is left

    def test_a_live_card_is_not_ordered_again(self):
        self.aimost(0)
        for _ in range(3):
            self.watch()
        self.assertEqual(len(self.spawned), 1)

    def test_the_ask_runs_as_a_scope_where_a_user_manager_is_reachable(self):
        with mock.patch("shutil.which", return_value="/usr/bin/systemd-run"), \
                mock.patch.dict(os.environ, {"DBUS_SESSION_BUS_ADDRESS": "unix:path=/x"}):
            argv = plan_cards.ask_argv("delivery", "4", "step:4#ab12")
        self.assertEqual(argv[:6], ["systemd-run", "--user", "--scope", "--collect", "--quiet", "--unit"])
        self.assertEqual(argv[6], "aipb-ask-delivery-4-ab12")
        self.assertEqual(argv[-6:], ["-m", "aipb", "playbook", "ask", "delivery", "4"])

    def test_the_ask_is_a_plain_process_without_systemd_run_or_a_user_manager(self):
        with mock.patch("shutil.which", return_value=None):
            self.assertEqual(plan_cards.ask_argv("delivery", "4", "k#1")[1:], ["-m", "aipb", "playbook", "ask", "delivery", "4"])
        with mock.patch("shutil.which", return_value="/usr/bin/systemd-run"), \
                mock.patch.dict(os.environ, {"XDG_RUNTIME_DIR": self.tmp}, clear=False):
            os.environ.pop("DBUS_SESSION_BUS_ADDRESS", None)
            self.assertNotIn("systemd-run", plan_cards.ask_argv("delivery", "4", "k#1")[0])

    @unittest.skipUnless(os.path.exists("/proc/self/stat"), "the start time of a process is read from /proc; without it nothing is signalled")
    def test_a_card_of_an_old_content_has_its_process_group_signalled(self):
        self.aimost(0)
        child = subprocess.Popen(["sleep", "60"], start_new_session=True)
        try:
            old = plan_cards.open_card("delivery", "step:4", "0" * 64, 4e9, ["alice"], pid=child.pid)
            self.watch()
            self.assertNotIn(old, cards())
            self.assertEqual(child.wait(timeout=5), -signal.SIGTERM)
        finally:
            if child.poll() is None:
                child.kill()
                child.wait()

    def test_a_card_of_the_current_content_is_not_signalled(self):
        self.aimost(0)
        child = subprocess.Popen(["sleep", "60"], start_new_session=True)
        try:
            plan_cards.open_card("delivery", "step:4", cli.load("delivery")[2], 4e9, ["alice"], pid=child.pid)
            self.watch()
            time.sleep(0.2)
            self.assertIsNone(child.poll())
        finally:
            child.kill()
            child.wait()

    def test_a_press_on_a_card_of_earlier_content_marks_nothing_after_a_re_agreement(self):
        path, plan_file = os.path.join(self.tmp, "aimost-edit"), ps.path("delivery", "plan.md")
        agree = ('{"ev": "approve", "by": "alice", "via": "terminal", "sha": "@SHA@"}')
        with open(path, "w") as f:  # while the person is asked the plan is edited and agreed again; then the press comes
            f.write('#!/bin/sh\n[ "$1" = confirm ] || exit 2\ncat > /dev/null\n'
                    'printf "\\nA new line.\\n" >> "%s"\nPYTHONPATH="%s" "%s" -c "import os,sys;from aipb import plan_store as s;'
                    's.append(\'delivery\',{\'ev\':\'approve\',\'by\':\'alice\',\'via\':\'terminal\',\'sha\':s.digest(\'delivery\',s.read(\'delivery\')[0])})"\n'
                    'echo \'{"id":"c1","by":"alice"}\'\nexit 0\n' % (plan_file, os.path.join(os.path.dirname(__file__), "..", "src"), sys.executable))
        os.chmod(path, 0o755)
        os.environ["AIPB_AIMOST"] = path
        rc, _, err = self.ask()
        self.assertEqual(rc, 1, err)
        self.assertIn("the plan changed while the person was asked — nothing is marked", err)
        self.assertEqual(self.oks(), [])
        self.assertEqual(cards(), {})

    def _popen(self, scoped_rc):
        """A Popen whose systemd-run child ends with scoped_rc (None: stays alive) and whose plain child stays alive."""
        calls, real = [], subprocess.Popen

        def popen(argv, **kw):
            if "aipb" not in argv:  # the bridge's own calls are real
                return real(argv, **kw)
            calls.append(argv)
            rc = scoped_rc if argv[0] == "systemd-run" else None
            return types.SimpleNamespace(pid=4000 + len(calls), returncode=rc, poll=lambda: rc)
        return calls, popen

    def _real_spawn(self, popen):
        plan_cards.spawn_ask = self._spawn
        try:
            with mock.patch("subprocess.Popen", side_effect=popen), mock.patch.object(plan_cards, "_user_manager", return_value=True), \
                    mock.patch("shutil.which", return_value="/usr/bin/systemd-run"):
                return plan_cards.spawn_ask("delivery", "4", "step:4#ab12")
        finally:
            plan_cards.spawn_ask = self._fake_spawn

    def test_a_systemd_run_that_fails_at_once_falls_back_to_a_plain_process(self):
        calls, popen = self._popen(1)
        proc = self._real_spawn(popen)
        self.assertEqual([c[0] == "systemd-run" for c in calls], [True, False])
        self.assertEqual(proc.pid, 4002)

    def test_a_systemd_run_that_stays_alive_is_the_ask(self):
        calls, popen = self._popen(None)
        with mock.patch.object(plan_cards, "SCOPE_WAIT", 0.1):
            proc = self._real_spawn(popen)
        self.assertEqual(len(calls), 1)
        self.assertEqual(proc.pid, 4001)

    def test_the_fallback_pid_is_recorded_and_one_order_counted(self):
        self.aimost(0)
        calls, popen = self._popen(1)
        plan_cards.spawn_ask = self._spawn
        try:
            with mock.patch("subprocess.Popen", side_effect=popen), mock.patch.object(plan_cards, "_user_manager", return_value=True), \
                    mock.patch("shutil.which", return_value="/usr/bin/systemd-run"):
                self.watch()
        finally:
            plan_cards.spawn_ask = self._fake_spawn
        self.assertEqual([r["pid"] for r in cards().values()], [4002])
        self.assertEqual(len(self.ordered()), 1)

    def test_a_long_plan_name_gives_a_valid_short_unit_name(self):
        with mock.patch("shutil.which", return_value="/usr/bin/systemd-run"), mock.patch.dict(os.environ, {"DBUS_SESSION_BUS_ADDRESS": "x"}):
            argv = plan_cards.ask_argv("a" * 240, "12", "step:12#ab12cd34")
        unit = argv[argv.index("--unit") + 1]
        self.assertLessEqual(len(unit + ".scope"), 255)
        self.assertRegex(unit, r"^[A-Za-z0-9_.-]+$")
        self.assertTrue(unit.endswith("-12-ab12cd34"))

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
            with mock.patch("subprocess.Popen") as popen, mock.patch.object(plan_cards, "_user_manager", return_value=False):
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
