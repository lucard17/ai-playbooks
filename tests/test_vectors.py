"""The vectors of tests/vectors/ are run by Python (here) and by the plugin's Go tests (mattermost-plugin/server): the
expanded text the tool sends is stored byte for byte, and its sha256 is the same in both languages."""
import json
import os
import unittest

from aipb import plan_format, plan_source

ROOT = os.path.dirname(os.path.dirname(os.path.realpath(__file__)))


class ExpandedText(unittest.TestCase):
    def test_vectors(self):
        with open(os.path.join(ROOT, "tests", "vectors", "expanded-text.json"), encoding="utf-8") as f:
            vectors = json.load(f)
        self.assertGreaterEqual(len(vectors), 6)
        for v in vectors:
            text, problems = plan_source.expand(v["concept"], v["values"])
            self.assertEqual(problems, [], v["name"])
            self.assertEqual(text, v["text"], v["name"])
            self.assertEqual(plan_format.sha(text), v["sha256"], v["name"])


if __name__ == "__main__":
    unittest.main()
