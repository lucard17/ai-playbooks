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

    def test_an_ai_most_without_why_gets_the_post_once_more_without_it(self):
        for code in (2, 64):
            self.aimost(0, old_why=code)
            out = bridge.post({}, "a", thread="t1", why="because")
            self.assertEqual(out.returncode, 0, code)
            self.assertEqual(self.sent().splitlines()[-1], "post --thread t1 a")
            self.assertEqual(self.whys(), [])
        self.assertEqual(len(self.read(os.path.join(self.tmp, "rejected")).splitlines()), 2)

    def test_the_retry_is_made_for_the_flag_alone_and_only_once(self):
        calls = []

        def run(args, **kw):
            calls.append(args)
            return subprocess.CompletedProcess(args, 64, stdout="", stderr="usage error: --why")

        self.aimost(0)
        with mock.patch.object(bridge, "run", run):
            out = bridge.post({}, "a", thread="t1", why="because")
        self.assertEqual(out.returncode, 64)
        self.assertEqual(["--why" in c for c in calls], [True, False])
        for said, code in (("the thread is closed", 2), ("no such thread --why", 3), ("", 64), ("unrecognized arguments: --plain", 2)):
            calls.clear()

            def run(args, **kw):
                calls.append(args)
                return subprocess.CompletedProcess(args, code, stdout="", stderr=said)

            with mock.patch.object(bridge, "run", run):
                bridge.post({}, "a", thread="t1", why="because")
            self.assertEqual(len(calls), 1, (said, code))

    def test_the_fallback_post_after_a_channel_that_refused_names_why_too(self):
        calls = []

        def run(args, **kw):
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
