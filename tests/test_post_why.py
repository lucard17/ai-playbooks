"""bridge spec (change post-why) — a chat post names why: the thread-opening and thread posts of ai-most 0.2.35 are refused without it."""

import ast
import os
import subprocess
import unittest
from unittest import mock

from helpers import Isolated, ROOT

from aipb import bridge
from aipb import plan_handover
from aipb import plan_store as ps
from test_plan import PlanWorld


class Reason(Isolated):
    def test_a_post_into_a_thread_and_a_new_thread_name_why(self):
        self.aimost(0)
        bridge.post({}, "a", thread="t1", why="run r1 of playbook p: step 2 is ready")
        bridge.post({}, "b", new_thread=True, why="playbook p: its work thread")
        self.assertEqual(self.sent().splitlines(), ["post --thread t1 a", "post --new-thread b"])
        self.assertEqual(self.whys(), ["run r1 of playbook p: step 2 is ready", "playbook p: its work thread"])

    def test_the_fake_refuses_a_post_without_why_as_0_2_35_does(self):
        self.aimost(0)
        p = bridge.run(["post", "--new-thread", "x"], env=dict(os.environ))
        self.assertEqual(p.returncode, 2)
        os.remove(os.path.join(self.tmp, "refused"))  # the refusal was meant

    def test_a_post_without_a_reason_is_never_sent(self):
        self.aimost(0)
        with self.assertRaises(TypeError):
            bridge.post({}, "a", thread="t1")
        for blank in ("", "  ", "\n\x00 "):
            with self.assertRaises(ValueError):
                bridge.post({}, "a", thread="t1", why=blank)
        self.assertEqual(self.sent(), "")

    def test_the_reason_is_one_line_of_at_most_300_characters_without_control_characters(self):
        self.assertEqual(bridge.reason("a\nb\r\n\tc\x00d​e"), "a b c de")
        got = bridge.reason("word " * 100)
        self.assertEqual(len(got), 299)  # cut at 300, the trailing space dropped
        self.assertEqual(len(bridge.reason("x" * 400)), 300)
        self.aimost(0)
        bridge.post({}, "a", thread="t1", why="first\nsecond " + "x" * 400)
        (why,) = self.whys()
        self.assertEqual(len(why), 300)
        self.assertNotIn("\n", why)

    def test_an_ai_most_whose_help_does_not_name_why_gets_the_post_once_without_it(self):
        self.aimost(0, old_why=True)  # the real old one dies with exit 2 on `--why`: only the help tells
        for _ in range(2):
            out = bridge.post({}, "a", thread="t1", why="because")
            self.assertEqual(out.returncode, 0)
        self.assertEqual(self.sent().splitlines(), ["post --thread t1 a"] * 2)
        self.assertEqual(self.whys(), [])
        self.assertFalse(os.path.exists(os.path.join(self.tmp, "rejected")))

    def test_an_ai_most_whose_help_names_why_gets_it(self):
        self.aimost(0)
        bridge.post({}, "a", thread="t1", why="because")
        self.assertEqual(self.whys(), ["because"])

    def test_a_help_that_cannot_be_read_gets_why_as_the_current_ai_most_needs_it(self):
        self.aimost(0, help_unreadable=True)
        bridge.post({}, "a", thread="t1", why="because")
        self.assertEqual(self.whys(), ["because"])

    def test_a_help_that_failed_is_not_read_as_an_answer_even_with_words_in_it(self):
        calls = []

        def run(args, **kw):
            calls.append(args)
            if args[:2] == ["post", "--help"]:
                return subprocess.CompletedProcess(args, 2, stdout="usage: aimost post [--thread ID] text", stderr="")
            return subprocess.CompletedProcess(args, 0, stdout="", stderr="")

        self.aimost(0)
        with mock.patch.object(bridge, "run", run):
            bridge.post({}, "a", thread="t1", why="because")
        self.assertIn("--why", calls[-1])

    def test_the_help_is_asked_once_per_process(self):
        self.aimost(0)
        calls = []
        real = bridge.run

        def run(args, **kw):
            calls.append(args[:2])
            return real(args, **kw)

        with mock.patch.object(bridge, "run", run):
            for _ in range(3):
                bridge.post({}, "a", thread="t1", why="because")
        self.assertEqual(calls.count(["post", "--help"]), 1)

    def test_a_failure_is_never_retried_whatever_it_says(self):
        for said, code in (("one text argument (quote it); see --help", 2), ("unrecognized arguments: --why", 2), ("no such thread --why", 64)):
            calls = []

            def run(args, **kw):
                calls.append(args)
                if args[:2] == ["post", "--help"]:
                    return subprocess.CompletedProcess(args, 0, stdout='[--why "<reason>"]', stderr="")
                return subprocess.CompletedProcess(args, code, stdout="", stderr=said)

            self.aimost(0)
            bridge.reset_notes()
            with mock.patch.object(bridge, "run", run):
                out = bridge.post({}, "a", thread="t1", why="because")
            self.assertEqual(out.returncode, code)
            self.assertEqual(len([c for c in calls if c[:2] != ["post", "--help"]]), 1, said)

    def test_the_fallback_post_after_a_channel_that_refused_names_why_too(self):
        calls = []

        def run(args, **kw):
            if args[:2] == ["post", "--help"]:
                return subprocess.CompletedProcess(args, 0, stdout='[--why "<reason>"]', stderr="")
            calls.append(args)
            return subprocess.CompletedProcess(args, 3 if "--channel" in args else 0, stdout="posted", stderr="")

        self.aimost(0)
        with mock.patch.object(bridge, "run", run):
            bridge.post({"playbook": {"channel": "playbooks"}}, "c", new_thread=True, why="playbook p: its work thread")
        self.assertEqual(len(calls), 2)
        for c in calls:
            self.assertEqual(c[c.index("--why") + 1], "playbook p: its work thread")


class Callers(unittest.TestCase):
    def test_every_call_of_bridge_post_builds_its_reason_from_its_context(self):
        seen = 0
        src = os.path.join(ROOT, "src", "aipb")
        for fn in sorted(os.listdir(src)):
            if not fn.endswith(".py"):
                continue
            with open(os.path.join(src, fn)) as fh:
                tree = ast.parse(fh.read())
            for n in ast.walk(tree):
                if isinstance(n, ast.Call) and isinstance(n.func, ast.Attribute) and n.func.attr == "post" \
                        and isinstance(n.func.value, ast.Name) and n.func.value.id == "bridge":
                    seen += 1
                    why = [k.value for k in n.keywords if k.arg == "why"]
                    self.assertEqual(len(why), 1, "%s:%d names no reason" % (fn, n.lineno))
                    self.assertNotIsInstance(why[0], ast.Constant, "%s:%d: the reason is a constant" % (fn, n.lineno))
        self.assertGreaterEqual(seen, 13)


class Thread(PlanWorld):
    def setUp(self):
        super().setUp()
        self.aimost(0)

    def open_thread(self):
        return plan_handover.ensure_thread(self.cfg(), "delivery")

    def cfg(self):
        from aipb import config
        return config.load()

    def test_the_plans_thread_opens_with_its_reason_and_names_the_playbook(self):
        self.config({"playbook": {"channel": "playbooks"}}, user=True)
        self.agree()
        self.assertTrue(self.open_thread())
        self.assertEqual(self.whys(), ["playbook delivery: its work thread"])

    def test_no_channel_says_the_fix_and_the_thread_still_opens(self):
        import io
        from contextlib import redirect_stderr
        self.agree()
        err = io.StringIO()
        with redirect_stderr(err):
            root = self.open_thread()
        self.assertTrue(root)  # the direct message is a documented place: the thread is opened, the line says what to set
        line = err.getvalue()
        self.assertIn("playbook.channel", line)
        self.assertIn(os.path.join(self.tmp, "config", "config.json"), line)
        self.assertIn("plugin's bot is a member", line)

    def test_a_channel_that_refused_the_thread_says_the_fix_too(self):
        import io
        from contextlib import redirect_stderr
        self.config({"playbook": {"channel": "playbooks"}}, user=True)
        self.agree()
        real = bridge.run

        def run(args, **kw):
            if args[:1] == ["post"] and "--channel" in args:
                return subprocess.CompletedProcess(args, 8, stdout="", stderr="the bot is not in the channel")
            return real(args, **kw)

        err = io.StringIO()
        with mock.patch.object(bridge, "run", run), redirect_stderr(err):
            root = self.open_thread()
        self.assertEqual(root, "")
        self.assertEqual([r for r in ps.journal("delivery") if r.get("ev") == "thread"], [])
        self.assertNotIn("inbox follow", self.sent())
        lines = [l for l in err.getvalue().splitlines() if "the playbook has no chat thread" in l]
        self.assertEqual(len(lines), 1, err.getvalue())
        self.assertIn("playbooks", lines[0])
        self.assertIn("the bot is not in the channel", lines[0])
        self.assertIn("Channel:", lines[0])
        self.assertIn("playbook.channel", lines[0])
        self.assertIn(os.path.join(self.tmp, "config", "config.json"), lines[0])
        self.assertNotIn("NOT created", err.getvalue())

    def test_a_refused_channel_and_a_retry_with_no_answer_leave_no_thread_and_say_so(self):
        import io
        from contextlib import redirect_stderr
        self.config({"playbook": {"channel": "playbooks"}}, user=True)
        self.agree()
        real = bridge.run

        def run(args, **kw):
            if args[:2] == ["post", "--help"]:
                return subprocess.CompletedProcess(args, 0, stdout='[--why "<reason>"]', stderr="")
            if args[:1] == ["post"] and "--channel" in args:
                return subprocess.CompletedProcess(args, 8, stdout="", stderr="the bot is not in the channel")
            if args[:1] == ["post"]:
                return None  # the retry without a channel timed out: bridge.run gives None
            return real(args, **kw)

        err = io.StringIO()
        with mock.patch.object(bridge, "run", run), redirect_stderr(err):
            root = self.open_thread()
        self.assertEqual(root, "")
        self.assertEqual([r for r in ps.journal("delivery") if r.get("ev") == "thread"], [])
        self.assertNotIn("inbox follow", self.sent())
        lines = [l for l in err.getvalue().splitlines() if "the playbook has no chat thread" in l]
        self.assertEqual(len(lines), 1, err.getvalue())
        self.assertIn("playbooks", lines[0])
        self.assertIn("the bot is not in the channel", lines[0])
        self.assertIn("the retry without a channel got no answer", lines[0])
        self.assertIn("Channel:", lines[0])
        self.assertIn("playbook.channel", lines[0])
        self.assertIn(os.path.join(self.tmp, "config", "config.json"), lines[0])
        logged = self.log()
        self.assertIn("thread delivery: not bound:", logged)
        self.assertIn("the bot is not in the channel", logged)

    def test_the_thread_command_prints_the_refusal_and_exits_non_zero(self):
        from test_plan import pb
        self.config({"playbook": {"channel": "playbooks"}}, user=True)
        self.agree()
        real = bridge.run

        def run(args, **kw):
            if args[:1] == ["post"] and "--channel" in args:
                return subprocess.CompletedProcess(args, 8, stdout="", stderr="the bot is not in the channel")
            return real(args, **kw)

        with mock.patch.object(bridge, "run", run):
            rc, out, err = pb("thread", "delivery")
        self.assertNotEqual(rc, 0)
        lines = [l for l in err.splitlines() if "the playbook has no chat thread" in l]
        self.assertEqual(len(lines), 1, err)
        self.assertIn("the bot is not in the channel", lines[0])
        self.assertIn("no thread: the ai-most bridge did not answer, or the channel refused the thread — see the line above", err)
        self.assertEqual([r for r in ps.journal("delivery") if r.get("ev") == "thread"], [])

    def test_a_thread_that_was_not_posted_says_nothing_of_the_channel(self):
        import io
        from contextlib import redirect_stderr
        self.aimost(0, post_rc=1)
        self.agree()
        err = io.StringIO()
        with redirect_stderr(err):
            self.assertFalse(self.open_thread())
        self.assertNotIn("no channel for the thread", err.getvalue())
        self.assertIn("NOT created", err.getvalue())

    def test_a_channel_set_says_nothing(self):
        import io
        from contextlib import redirect_stderr
        self.config({"playbook": {"channel": "playbooks"}}, user=True)
        self.agree()
        err = io.StringIO()
        with redirect_stderr(err):
            self.open_thread()
        self.assertNotIn("no channel for the thread", err.getvalue())


if __name__ == "__main__":
    unittest.main()
