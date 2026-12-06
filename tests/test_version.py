"""One version: the plugin manifest, the Python package and `aipb --version` say the same (a release bumps all four)."""

import json
import os
import re
import unittest

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))


class Version(unittest.TestCase):
    def test_one_version_everywhere(self):
        from aipb import __version__
        with open(os.path.join(ROOT, ".claude-plugin", "plugin.json")) as f:
            plugin = json.load(f)["version"]
        with open(os.path.join(ROOT, "pyproject.toml")) as f:
            py = re.search(r'^version = "([^"]+)"', f.read(), re.M).group(1)
        with open(os.path.join(ROOT, "README.md"), encoding="utf-8") as f:
            readme = re.search(r"^Status: (\d+\.\d+\.\d+)", f.read(), re.M).group(1)
        self.assertEqual((plugin, py, readme), (__version__, __version__, __version__))


if __name__ == "__main__":
    unittest.main()
