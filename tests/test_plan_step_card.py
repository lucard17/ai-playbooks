"""playbook-person-step-card: the timer pass orders the card of a person's ready step once, never waits for the press, and a
press of another person does not burn the step."""

import contextlib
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

    @unittest.skipUnless(os.path.exists("/proc/self/stat"), "the start time of a process is read from /proc")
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
            f.write('#!/bin/sh\n[ "$1" = confirm ] || exit 0\ncat > /dev/null\n'
                    'printf "\\nA new line.\\n" >> "%s"\nPYTHONPATH="%s" "%s" -c "import os,sys;from aipb import plan_store as s;'
                    's.append(\'delivery\',{\'ev\':\'approve\',\'by\':\'alice\',\'via\':\'terminal\',\'sha\':s.digest(\'delivery\',s.read(\'delivery\')[0])})"\n'
                    'echo \'{"id":"c1","by":"alice"}\'\nexit 0\n' % (plan_file, os.path.join(os.path.dirname(__file__), "..", "src"), sys.executable))
        os.chmod(path, 0o755)
        os.environ["AIPB_AIMOST"] = path
        rc, _, err = self.ask()
        self.assertEqual(rc, 1, err)
        self.assertIn("the playbook changed while the person was asked — nothing is marked", err)
        self.assertEqual(self.oks(), [])
        self.assertEqual(cards(), {})

    def _systemd(self, run_rc=0, timeout=False, mainpid="1234"):
        """Mock `systemd-run` / `systemctl` (subprocess.run) and the plain Popen of the ask; the rest of the world is real."""
        calls, real_run, real_popen = {"run": [], "systemctl": [], "popen": []}, subprocess.run, subprocess.Popen

        def run(argv, **kw):
            if argv[0] == "systemd-run":
                calls["run"].append(argv)
                if timeout:
                    raise subprocess.TimeoutExpired(argv, 10)
                return types.SimpleNamespace(returncode=run_rc, stdout="")
            if argv[0] == "systemctl":
                calls["systemctl"].append(argv)
                return types.SimpleNamespace(returncode=0, stdout=mainpid + "\n" if "show" in argv else "")
            return real_run(argv, **kw)

        def popen(argv, **kw):
            if "aipb" not in argv:
                return real_popen(argv, **kw)
            calls["popen"].append(argv)
            return types.SimpleNamespace(pid=4002, poll=lambda: None)
        stack = contextlib.ExitStack()
        for target, fn in (("subprocess.run", run), ("subprocess.Popen", popen)):
            stack.enter_context(mock.patch(target, side_effect=fn))
        stack.enter_context(mock.patch.object(plan_cards, "_user_manager", return_value=True))
        stack.enter_context(mock.patch.object(plan_cards, "MAINPID_WAIT", 0.3))
        stack.enter_context(mock.patch("time.sleep"))
        return calls, stack

    def _watch_with(self, **kw):
        self.aimost(0)
        plan_cards.spawn_ask = self._spawn
        calls, stack = self._systemd(**kw)
        try:
            with stack:
                self.watch()
        finally:
            plan_cards.spawn_ask = self._fake_spawn
        return calls

    def test_the_ask_is_a_transient_service_with_its_environment(self):
        calls = self._watch_with()
        argv = calls["run"][0]
        self.assertNotIn("--scope", argv)
        self.assertEqual(argv[:6], ["systemd-run", "--user", "--collect", "--no-block", "--quiet", "--unit"])
        self.assertTrue(argv[6].startswith("aipb-ask-delivery-4-"))
        envs = [argv[i + 1] for i, a in enumerate(argv) if a == "-E"]
        self.assertTrue(any(e.startswith("AIPB_CARD=step:4#") for e in envs))
        self.assertTrue(any(e.startswith("PYTHONPATH=") for e in envs))
        self.assertTrue(any(e.startswith("AIPB_STATE_DIR=") for e in envs))
        self.assertEqual(argv[-6:], ["-m", "aipb", "playbook", "ask", "delivery", "4"])

    def test_a_queued_service_records_its_main_pid_and_starts_no_plain_process(self):
        calls = self._watch_with()
        self.assertEqual(calls["popen"], [])
        self.assertEqual([r["pid"] for r in cards().values()], [1234])
        self.assertEqual(len(self.ordered()), 1)

    def test_a_systemd_run_that_fails_falls_back_to_one_plain_process(self):
        calls = self._watch_with(run_rc=1)
        self.assertEqual((len(calls["run"]), len(calls["popen"])), (1, 1))
        self.assertEqual([r["pid"] for r in cards().values()], [4002])
        self.assertEqual(len(self.ordered()), 1)

    def test_a_systemd_run_that_does_not_answer_falls_back_and_counts_one_order(self):
        calls = self._watch_with(timeout=True)
        self.assertEqual(len(calls["popen"]), 1)
        self.assertTrue(any("stop" in c for c in calls["systemctl"]))  # a job queued late is ended: one ask runs
        self.assertEqual(len(self.ordered()), 1)

    def test_a_service_with_no_main_process_is_stopped_and_replaced(self):
        calls = self._watch_with(mainpid="0")
        self.assertTrue(any("stop" in c for c in calls["systemctl"]))
        self.assertEqual(len(calls["popen"]), 1)
        self.assertEqual([r["pid"] for r in cards().values()], [4002])

    def test_an_ask_that_fails_early_is_started_once(self):
        # the ask is a service now: its own exit code never reaches the code of systemd-run, so nothing is started twice
        early = subprocess.Popen([sys.executable, "-c", "raise SystemExit(1)"])
        early.wait()
        calls = self._watch_with(mainpid=str(early.pid))
        self.assertEqual((len(calls["run"]), calls["popen"]), (1, []))

    def _placeholder(self, unit="aipb-ask-delivery-4-ab12cd34.service"):
        """A record a killed pass left: the dead pid of that pass and the unit named before the child was started."""
        dead = self.dead_pid()
        key = plan_cards.open_card("delivery", "step:4", cli.load("delivery")[2], 4e9, ["alice"], pid=dead)
        data = plan_cards._read("delivery")
        data[key]["unit"] = unit
        plan_cards._write("delivery", data)
        return key

    @unittest.skipUnless(os.path.exists("/proc/self/stat"), "the start time of a process is read from /proc")
    def test_a_record_of_a_killed_pass_adopts_the_service_that_was_queued(self):
        child = subprocess.Popen(["sleep", "60"], start_new_session=True)
        try:
            key = self._placeholder()
            calls = self._watch_with(mainpid=str(child.pid))
            self.assertEqual(calls["popen"] + calls["run"], [])  # no second card
            self.assertEqual(cards()[key]["pid"], child.pid)
            self.assertEqual(len(cards()), 1)
            self.assertFalse(any("stop" in c for c in calls["systemctl"]))
            self.assertIn("show", calls["systemctl"][0])
            self.assertEqual(calls["systemctl"][0][-2:], ["--", "aipb-ask-delivery-4-ab12cd34.service"])
        finally:
            child.kill()
            child.wait()

    def test_a_record_of_a_killed_pass_without_a_service_is_stopped_and_ordered_afresh(self):
        key = self._placeholder()
        calls = self._watch_with(mainpid="0")
        self.assertIn(["systemctl", "--user", "stop", "--", "aipb-ask-delivery-4-ab12cd34.service"], calls["systemctl"])
        self.assertNotIn(key, cards())
        self.assertEqual(len(self.ordered()), 1)

    @unittest.skipUnless(os.path.exists("/proc/self/stat"), "the start time of a process is read from /proc")
    def test_an_old_card_is_stopped_by_its_unit_name(self):
        child = subprocess.Popen(["sleep", "60"], start_new_session=True)
        try:
            calls, stack = self._systemd()
            c = {"pid": child.pid, "pstart": plan_cards._pstart(child.pid), "pns": plan_cards._pns(),
                 "unit": "aipb-ask-delivery-4-ab12cd34.service"}
            with stack:
                plan_cards.stop_ask(c)
            self.assertEqual(calls["systemctl"], [["systemctl", "--user", "stop", "--", "aipb-ask-delivery-4-ab12cd34.service"]])
            self.assertEqual(child.wait(timeout=5), -signal.SIGTERM)
        finally:
            if child.poll() is None:
                child.kill()
                child.wait()

    def test_a_unit_name_that_is_not_of_our_shape_is_never_passed_to_systemctl(self):
        for bad in ("dbus.service", "*", "aipb-ask-*", "--system", "aipb-ask-x.service; rm", "aipb-ask-a b.service", "", None, 7):
            self.assertFalse(plan_cards._our_unit(bad), repr(bad))
        self.assertTrue(plan_cards._our_unit("aipb-ask-delivery-4-ab12cd34.service"))
        calls, stack = self._systemd()
        with stack:
            c = {"pid": 999999, "pstart": "1", "unit": "dbus.service"}
            plan_cards.reconcile({"k": c})
            plan_cards.stop_ask({"pid": 999999, "pstart": "1", "unit": "*"})
        self.assertEqual(calls["systemctl"], [])  # nothing was asked of systemd
        self.assertEqual(c["unit"], "")

    def test_a_long_plan_name_gives_a_valid_short_unit_name(self):
        unit = plan_cards.unit_name("a" * 240, "12", "step:12#ab12cd34")
        self.assertLessEqual(len(unit + ".service"), 255)
        self.assertRegex(unit, r"^[A-Za-z0-9_.-]+$")
        self.assertTrue(unit.endswith("-12-ab12cd34"))

    def test_the_lock_is_not_held_while_the_child_is_started(self):
        self.aimost(0)

        def spawn(name, n, key):
            self.assertIn(key, cards())  # readable: the lock is free, and the card is already reserved
            return types.SimpleNamespace(pid=os.getpid())
        plan_cards.spawn_ask = spawn
        try:
            self.watch()
        finally:
            plan_cards.spawn_ask = self._fake_spawn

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


class AtHandover(PlanWorld):
    """The card is ordered when the step before it is marked, not at the next timer pass."""

    def test_the_card_is_ordered_by_the_mark_that_makes_the_step_ready(self):
        self.agree()
        for who, n in (("builder", "1"), ("ai-most", "2")):
            self.as_(who); pb("start", "delivery", n); pb("done", "delivery", n, "--proof", "ok")
        ps.append("delivery", {"ev": "thread", "root": ROOT, "sha": ps.digest("delivery", ps.read("delivery")[0])})
        self.aimost(0)
        self.as_("worker-7")
        pb("start", "delivery", "3")
        self.assertEqual(self.spawned, [])
        pb("done", "delivery", "3", "--proof", "200")
        self.assertEqual([(a, b) for a, b, _ in self.spawned], [("delivery", "4")])
        rc, _, err = pb("watch")  # the timer pass finds the card open and orders no second one
        self.assertEqual(rc, 0, err)
        self.assertEqual(len(self.spawned), 1)


class BindThread(PlanWorld):
    """An existing thread becomes the plan's thread; nothing is created."""

    def test_an_existing_thread_is_bound_and_used(self):
        from aipb import plan_handover
        self.agree()
        self.aimost(0)
        rc, out, err = pb("thread", "delivery", ROOT)
        self.assertEqual(rc, 0, err)
        self.assertEqual(plan_handover.thread_of("delivery"), ROOT)
        before = self.sent()
        self.assertEqual(plan_handover.ensure_thread(__import__("aipb.config", fromlist=["load"]).load(), "delivery"), ROOT)
        self.assertEqual(self.sent(), before)  # no new thread was posted

    def test_another_thread_is_refused_when_one_is_bound_and_the_same_one_is_fine(self):
        from aipb import plan_handover
        self.agree()
        self.assertEqual(pb("thread", "delivery", ROOT)[0], 0)
        self.assertEqual(pb("thread", "delivery", ROOT)[0], 0)
        rc, _, err = pb("thread", "delivery", "b" * 26)
        self.assertEqual(rc, 1)
        self.assertIn(ROOT, err)
        self.assertEqual(plan_handover.thread_of("delivery"), ROOT)

    def test_the_actors_follow_the_bound_thread(self):
        self.agree()
        self.aimost(0)
        pb("thread", "delivery", ROOT)
        sent = self.sent()
        for who in ("builder", "ai-most", "devops"):
            self.assertIn("inbox follow %s %s" % (who, ROOT), sent)
        self.assertNotIn("inbox follow alice", sent)

    def test_a_bind_before_the_agreement_works(self):
        from aipb import plan_handover
        self.assertEqual(pb("thread", "delivery", ROOT)[0], 0)
        self.assertEqual(plan_handover.thread_of("delivery"), ROOT)

    def test_a_malformed_id_is_refused_and_nothing_is_written(self):
        from aipb import plan_handover
        self.agree()
        for bad in ("short", "A" * 26, "x" * 27, "../etc/passwd"):
            rc, _, err = pb("thread", "delivery", bad)
            self.assertEqual(rc, 1, bad)
        self.assertEqual(plan_handover.thread_of("delivery"), "")

    def test_an_unknown_playbook_is_refused(self):
        rc, _, err = pb("thread", "nope", ROOT)
        self.assertEqual(rc, 1)

    def threads(self):
        return [r for r in ps.journal("delivery") if r.get("ev") == "thread"]

    def test_move_moves_the_plan_to_a_new_thread_and_names_both_roots(self):
        from aipb import plan_handover
        self.agree()
        self.aimost(0)
        self.assertEqual(pb("thread", "delivery", ROOT)[0], 0)
        new = "n" * 26
        rc, out, err = pb("thread", "delivery", new, "--move")
        self.assertEqual(rc, 0, err)
        self.assertEqual(plan_handover.thread_of("delivery"), new)
        self.assertEqual([r["root"] for r in self.threads()], [ROOT, new])
        self.assertIn(ROOT, out)
        self.assertIn(new, out)

    def test_after_a_move_the_new_thread_is_used_and_nothing_is_posted(self):
        from aipb import config, plan_handover
        self.agree()
        self.aimost(0)
        self.assertEqual(pb("thread", "delivery", ROOT)[0], 0)
        new = "n" * 26
        self.assertEqual(pb("thread", "delivery", new, "--move")[0], 0)
        before = self.sent()
        self.assertEqual(plan_handover.ensure_thread(config.load(), "delivery"), new)
        self.assertEqual(self.sent(), before)  # no new thread was posted

    def test_move_to_the_same_root_appends_nothing(self):
        from aipb import plan_handover
        self.agree()
        self.assertEqual(pb("thread", "delivery", ROOT)[0], 0)
        rc, out, err = pb("thread", "delivery", ROOT, "--move")
        self.assertEqual(rc, 0, err)
        self.assertEqual(len(self.threads()), 1)
        self.assertEqual(plan_handover.thread_of("delivery"), ROOT)
        self.assertIn(ROOT, out)
        self.assertNotIn("moved from", out)

    def test_move_with_no_bound_thread_binds_once(self):
        from aipb import plan_handover
        self.agree()
        rc, out, err = pb("thread", "delivery", ROOT, "--move")
        self.assertEqual(rc, 0, err)
        self.assertEqual(len(self.threads()), 1)
        self.assertEqual(plan_handover.thread_of("delivery"), ROOT)
        self.assertNotIn("moved from", out)

    def test_move_with_a_bad_id_is_refused_and_nothing_is_written(self):
        from aipb import plan_handover
        self.agree()
        self.assertEqual(pb("thread", "delivery", ROOT)[0], 0)
        for bad in ("short", "A" * 26, "x" * 27, "../etc/passwd"):
            rc, _, _ = pb("thread", "delivery", bad, "--move")
            self.assertEqual(rc, 1, bad)
        self.assertEqual(plan_handover.thread_of("delivery"), ROOT)
        self.assertEqual(len(self.threads()), 1)

    def test_move_with_a_bad_id_on_an_unbound_playbook_writes_nothing(self):
        from aipb import plan_handover
        self.agree()
        rc, _, _ = pb("thread", "delivery", "short", "--move")
        self.assertEqual(rc, 1)
        self.assertEqual(plan_handover.thread_of("delivery"), "")
        self.assertEqual(len(self.threads()), 0)

    def test_move_may_stand_before_between_or_after_the_two_positionals(self):
        from aipb import plan_handover
        self.agree()
        self.assertEqual(pb("thread", "delivery", ROOT)[0], 0)
        for args, target in (
            (("--move", "delivery", "n" * 26), "n" * 26),
            (("delivery", "--move", "m" * 26), "m" * 26),
            (("delivery", "k" * 26, "--move"), "k" * 26),
        ):
            rc, _, err = pb("thread", *args)
            self.assertEqual(rc, 0, (args, err))
            self.assertEqual(plan_handover.thread_of("delivery"), target, args)
        self.assertEqual([r["root"] for r in self.threads()], [ROOT, "n" * 26, "m" * 26, "k" * 26])

    def test_an_unknown_flag_is_a_usage_error(self):
        from aipb import plan_handover
        self.agree()
        self.assertEqual(pb("thread", "delivery", ROOT)[0], 0)
        before = len(self.threads())
        for args in (("delivery", ROOT, "--bogus"), ("--bogus", "delivery", ROOT), ("delivery", "--bogus")):
            rc, _, _ = pb("thread", *args)
            self.assertEqual(rc, 2, args)
        self.assertEqual(plan_handover.thread_of("delivery"), ROOT)
        self.assertEqual(len(self.threads()), before)

    def test_a_single_dash_token_is_a_malformed_id_not_a_flag(self):
        from aipb import plan_handover
        self.agree()
        self.assertEqual(pb("thread", "delivery", ROOT)[0], 0)
        before = len(self.threads())
        for args in (("delivery", "-short"), ("delivery", "-short", "--move"), ("delivery", "--move", "-short")):
            rc, _, err = pb("thread", *args)
            self.assertEqual(rc, 1, args)
            self.assertIn("not a thread id", err)
        self.assertEqual(plan_handover.thread_of("delivery"), ROOT)
        self.assertEqual(len(self.threads()), before)

    def test_move_without_a_root_is_a_usage_error(self):
        from aipb import plan_handover
        self.agree()
        self.assertEqual(pb("thread", "delivery", ROOT)[0], 0)
        rc, _, _ = pb("thread", "delivery", "--move")
        self.assertEqual(rc, 2)
        self.assertEqual(plan_handover.thread_of("delivery"), ROOT)

    def test_the_actors_follow_the_new_root_after_a_move(self):
        self.agree()
        self.aimost(0)
        self.assertEqual(pb("thread", "delivery", ROOT)[0], 0)
        new = "n" * 26
        rc, _, err = pb("thread", "delivery", new, "--move")
        self.assertEqual(rc, 0, err)
        sent = self.sent()
        for who in ("builder", "ai-most", "devops"):
            self.assertIn("inbox follow %s %s" % (who, new), sent)
        self.assertNotIn("inbox follow alice", sent)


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
