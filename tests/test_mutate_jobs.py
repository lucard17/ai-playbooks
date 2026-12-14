"""tools/mutate.py --jobs N: the same verdicts as one job, in the order of the list, copies gone with their processes.
Each test builds a tiny repository of its own and runs the real tool over it."""

from __future__ import annotations

import glob
import importlib.util
import io
import json
import os
import signal
import subprocess
import sys
import tempfile
import time
import unittest

repo = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
TOOL = os.path.join(repo, "tools", "mutate.py")
spec = importlib.util.spec_from_file_location("mutate_tool", TOOL)
mt = importlib.util.module_from_spec(spec)
spec.loader.exec_module(mt)

FILES = {
    "src/mod.py": "SLOW = False\n\n\ndef a():\n    return 1\n\n\ndef b():\n    return 2\n\n\ndef slow():\n    return 3\n",
    "tests/test_mod.py": (
        "import os, sys, time, unittest\nimport mod\n\n\nclass T(unittest.TestCase):\n"
        "    def test_a(self):\n        self.assertEqual(mod.a(), 1)\n\n"
        "    def test_slow(self):\n"
        "        mark = os.environ.get('FAKE_MARK')\n"
        "        if mod.SLOW:\n"
        "            if mark:\n                open(mark, 'w').write(str(os.getpid()))\n"
        "            time.sleep(20)\n"
        "        if mod.slow() != 3:\n            time.sleep(0.8)   # the first mutant ends last\n"
        "        self.assertEqual(mod.slow(), 3)\n\n\n"
        "if __name__ == '__main__':\n    unittest.main()\n"),
    "tools/keep.txt": "x\n",
    ".claude-plugin/plugin.json": "{}\n",
    "pyproject.toml": "[project]\nname = 'x'\n",
}
MUTS = [
    {"file": "src/mod.py", "old": "return 3", "new": "return 4", "why": "slow is wrong"},
    {"file": "src/mod.py", "old": "return 2", "new": "return 0", "why": "b is unguarded"},
    {"file": "src/mod.py", "old": "no such text", "new": "x", "why": "pattern is missing"},
    {"file": "src/mod.py", "old": "return 1", "new": "return 0", "why": "a is wrong"},
    {"file": "src/mod.py", "old": "def a():", "new": "def a():\n    return 5", "why": "a is cut"},
]


def build(dest, muts=MUTS):
    for rel, text in FILES.items():
        p = os.path.join(dest, rel)
        os.makedirs(os.path.dirname(p), exist_ok=True)
        with open(p, "w") as f:
            f.write(text)
    with open(os.path.join(dest, "muts.json"), "w") as f:
        json.dump(muts, f)


class Jobs(unittest.TestCase):
    def setUp(self):
        self.td = tempfile.TemporaryDirectory()
        self.addCleanup(self.td.cleanup)
        self.repo = os.path.join(self.td.name, "repo")
        self.tmp = os.path.join(self.td.name, "tmp")
        os.makedirs(self.tmp)
        build(self.repo)
        old = tempfile.tempdir
        tempfile.tempdir = self.tmp   # the copies land here — what stays behind is visible
        self.addCleanup(setattr, tempfile, "tempdir", old)

    def run_tool(self, *args):
        out = io.StringIO()
        code = mt.main([os.path.join(self.repo, "muts.json")] + list(args), repo=self.repo, out=out)
        return code, out.getvalue().splitlines()

    def test_one_job_is_the_old_behaviour(self):
        code, lines = self.run_tool()
        self.assertEqual(lines, ["KILL slow is wrong", "LIVE b is unguarded", "BAD  pattern is missing: pattern found 0 times",
                                 "KILL a is wrong", "KILL a is cut"])
        self.assertEqual(code, 1)   # a LIVE and a BAD

    def test_many_jobs_give_the_same_lines_in_the_same_order(self):
        one = self.run_tool("--jobs", "1")
        for n in ("2", "3", "9"):
            self.assertEqual(self.run_tool("--jobs", n), one, n)

    def test_the_exit_code_is_zero_only_when_everything_is_killed(self):
        build(self.repo, [MUTS[0], MUTS[3], MUTS[4]])
        for n in ("1", "3"):
            code, lines = self.run_tool("--jobs", n)
            self.assertEqual((code, [l[:4] for l in lines]), (0, ["KILL"] * 3), n)

    def test_a_live_mutant_alone_fails_the_run(self):
        build(self.repo, [MUTS[1], MUTS[0]])
        self.assertEqual(self.run_tool("--jobs", "2")[0], 1)

    def test_a_missing_pattern_alone_fails_the_run(self):
        build(self.repo, [MUTS[0], MUTS[2]])
        self.assertEqual(self.run_tool("--jobs", "2")[0], 1)

    def test_the_environment_sets_the_default_and_the_flag_wins(self):
        seen = []
        orig = mt.make_copy
        mt.make_copy = lambda r: (seen.append(1), orig(r))[1]
        self.addCleanup(setattr, mt, "make_copy", orig)
        os.environ["AIPB_MUTATE_JOBS"] = "3"
        self.addCleanup(os.environ.pop, "AIPB_MUTATE_JOBS", None)
        # the default is read when the parser is built, i.e. per call
        self.run_tool()
        self.assertEqual(len(seen), 3)
        del seen[:]
        self.run_tool("--jobs", "2")
        self.assertEqual(len(seen), 2)

    def test_a_job_per_mutant_at_most(self):
        seen = []
        orig = mt.make_copy
        mt.make_copy = lambda r: (seen.append(1), orig(r))[1]
        self.addCleanup(setattr, mt, "make_copy", orig)
        self.run_tool("--jobs", "40")
        self.assertEqual(len(seen), len(MUTS))

    def test_the_checkout_is_never_touched(self):
        before = open(os.path.join(self.repo, "src/mod.py")).read()
        self.run_tool("--jobs", "3")
        self.assertEqual(open(os.path.join(self.repo, "src/mod.py")).read(), before)

    def test_a_red_baseline_stops_everything_and_leaves_nothing(self):
        with open(os.path.join(self.repo, "src/mod.py"), "w") as f:
            f.write("SLOW = False\n\n\ndef a():\n    return 9\n\n\ndef slow():\n    return 3\n")
        code, lines = self.run_tool("--jobs", "3")
        self.assertEqual(code, 1)
        self.assertTrue(lines[0].startswith("baseline is red"))
        self.assertEqual(os.listdir(self.tmp), [])

    def test_no_copy_stays_after_a_run(self):
        self.run_tool("--jobs", "3")
        self.assertEqual(os.listdir(self.tmp), [])


class Interrupt(unittest.TestCase):
    def test_ctrl_c_stops_the_children_and_then_removes_the_copies(self):
        with tempfile.TemporaryDirectory() as td:
            r, tmp, mark = os.path.join(td, "repo"), os.path.join(td, "tmp"), os.path.join(td, "mark")
            os.makedirs(tmp)
            build(r, [{"file": "src/mod.py", "old": "SLOW = False", "new": "SLOW = True", "why": "hangs"}] * 1)
            env = dict(os.environ, TMPDIR=tmp, FAKE_MARK=mark)
            # run the tool of this checkout over the tiny repository: repo is taken from the tool's location, so copy the tool in
            os.makedirs(os.path.join(r, "tools"), exist_ok=True)
            tool = os.path.join(r, "tools", "mutate.py")
            with open(TOOL) as src, open(tool, "w") as dst:
                dst.write(src.read())
            p = subprocess.Popen([sys.executable, tool, "muts.json", "--jobs", "2"], cwd=r, env=env,
                                 stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True)
            try:
                for _ in range(300):
                    if os.path.exists(mark) and open(mark).read():
                        break
                    time.sleep(0.1)
                else:
                    self.fail("the hanging test never started")
                pid = int(open(mark).read())
                p.send_signal(signal.SIGINT)
                p.communicate(timeout=10)
            finally:
                if p.poll() is None:
                    p.kill()
                    p.communicate()
            self.assertNotEqual(p.returncode, 0)
            self.assertEqual(os.listdir(tmp), [])
            for _ in range(50):
                try:
                    os.kill(pid, 0)
                except OSError:
                    break
                time.sleep(0.1)
            else:
                os.kill(pid, signal.SIGKILL)
                self.fail("the unittest process outlived the tool")


if __name__ == "__main__":
    unittest.main()
