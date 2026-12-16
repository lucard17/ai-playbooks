"""Prose formatting: one sentence per line, enforced by the formatter itself.

The rule lives in `bin/reformat-prose` (why: a hard wrap chosen at writing time goes
stale with every edit and stores a reader's formatting as the author's data). This test
runs the formatter in check mode over every prose file of the repo — a file edited into
mid-clause wraps goes red here, and `bin/reformat-prose <file>` fixes it.
"""
import importlib.util
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent

_spec = importlib.util.spec_from_loader(
    "reformat_prose",
    importlib.machinery.SourceFileLoader("reformat_prose", str(ROOT / "bin" / "reformat-prose")))
reformat_prose = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(reformat_prose)


class ProseLines(unittest.TestCase):
    def test_prose_files_are_reflowed(self):
        files = reformat_prose.targets([str(ROOT / "docs"), str(ROOT / "openspec"),
                                        str(ROOT / "README.md"), str(ROOT / "CONTRIBUTING.md")])
        self.assertTrue(files, "no prose files found — paths moved with the formatter")
        not_reflowed = []
        for f in files:
            text = f.read_text(encoding="utf-8")
            new = reformat_prose.reflow(text)
            if not text.endswith("\n") and new.endswith("\n"):
                new = new[:-1]
            if new != text:
                not_reflowed.append(str(f.relative_to(ROOT)))
        self.assertFalse(not_reflowed,
                         f"prose is not reflowed (run bin/reformat-prose on them): {sorted(not_reflowed)}")

    def test_an_examples_folder_is_not_prose(self):
        """The plans of docs/examples are read line by line (headers, an `autorun:` block): reflowing one would break it."""
        files = [str(f.relative_to(ROOT)) for f in reformat_prose.targets([str(ROOT / "docs")])]
        self.assertTrue(files)
        self.assertFalse([f for f in files if "examples" in f.split("/")], files)

    def test_splitter_keeps_annotations_and_versions(self):
        s = reformat_prose.split_sentences
        self.assertEqual(s("NEW. Test: `tests/x.py`"), ["NEW. Test: `tests/x.py`"])
        self.assertEqual(s("Release v0.1.24 shipped. It works."),
                         ["Release v0.1.24 shipped.", "It works."])
        self.assertEqual(s("Pin it (e.g. `-C <dir>`) — then run."),
                         ["Pin it (e.g. `-C <dir>`) — then run."])


if __name__ == "__main__":
    unittest.main()
