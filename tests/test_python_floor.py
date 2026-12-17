"""The oldest Python the project says it supports is the oldest its own imports allow, and every place that states it says the same."""

import ast
import os
import re
import unittest

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))

# standard-library modules that are younger than the project's possible floor: module -> first version that has it
SINCE = {"zoneinfo": (3, 9), "graphlib": (3, 9), "tomllib": (3, 11), "asyncio.taskgroups": (3, 11)}


def floor():
    with open(os.path.join(ROOT, "pyproject.toml"), encoding="utf-8") as f:
        m = re.search(r'^requires-python = ">=(\d+)\.(\d+)"', f.read(), re.M)
    return int(m.group(1)), int(m.group(2))


def imported():
    """{module: file} for every module the package imports, at any depth."""
    found = {}
    src = os.path.join(ROOT, "src")
    for base, _, names in os.walk(src):
        for n in names:
            if not n.endswith(".py"):
                continue
            path = os.path.join(base, n)
            with open(path, encoding="utf-8") as f:
                tree = ast.parse(f.read())
            for node in ast.walk(tree):
                if isinstance(node, ast.Import):
                    for a in node.names:
                        found.setdefault(a.name, path)
                elif isinstance(node, ast.ImportFrom) and node.module and not node.level:
                    found.setdefault(node.module, path)
    return found


class PythonFloor(unittest.TestCase):
    def test_no_import_is_younger_than_the_declared_minimum(self):
        low = floor()
        for mod, path in imported().items():
            if mod in SINCE:
                self.assertLessEqual(SINCE[mod], low, "%s imports %s (Python %d.%d) but pyproject.toml says >=%d.%d" % (path, mod, SINCE[mod][0], SINCE[mod][1], low[0], low[1]))

    def test_the_scan_sees_the_module_that_raised_the_floor(self):
        self.assertIn("zoneinfo", imported())   # a scan that finds nothing would pass the test above for nothing

    def test_every_statement_of_the_minimum_says_the_same(self):
        want = "%d.%d" % floor()
        with open(os.path.join(ROOT, "README.md"), encoding="utf-8") as f:
            self.assertIn("Python %s or later" % want, f.read())
        with open(os.path.join(ROOT, "CONTRIBUTING.md"), encoding="utf-8") as f:
            self.assertIn("version %s or later" % want, f.read())
        with open(os.path.join(ROOT, ".github", "workflows", "test.yml"), encoding="utf-8") as f:
            m = re.search(r'python: \["([\d.]+)", "[\d.]+"\]', f.read())
        self.assertEqual(m.group(1), want, "the oldest Python of the test matrix is the declared minimum")


if __name__ == "__main__":
    unittest.main()
