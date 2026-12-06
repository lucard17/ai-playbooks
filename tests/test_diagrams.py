"""Every Mermaid diagram of the docs carries a title (CONTRIBUTING): a reader who lands on the picture first must know
what it shows without reading the text around it. The title is Mermaid's own front matter, so every renderer shows it.
Archived changes are history and are not checked."""
import re
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
BLOCK = re.compile(r"^```mermaid\n(.*?)^```", re.S | re.M)
TITLE = re.compile(r"\A---\ntitle: \S.*\n---\n")


def files():
    out = [ROOT / "README.md", ROOT / "CONTRIBUTING.md"]
    out += sorted((ROOT / "docs").rglob("*.md"))
    out += [p for p in sorted((ROOT / "openspec").rglob("*.md")) if "archive" not in p.relative_to(ROOT).parts]
    return out


class DiagramTitles(unittest.TestCase):
    def test_every_diagram_has_a_title(self):
        untitled = []
        for f in files():
            for m in BLOCK.finditer(f.read_text(encoding="utf-8")):
                if not TITLE.match(m.group(1)):
                    line = f.read_text(encoding="utf-8")[:m.start()].count("\n") + 1
                    untitled.append(f"{f.relative_to(ROOT)}:{line}")
        self.assertFalse(untitled, f"a diagram without `---` / `title: …` / `---` at its top: {untitled}")

    def test_the_check_sees_a_missing_title(self):
        text = "```mermaid\nflowchart LR\n  A --> B\n```\n"
        self.assertFalse(TITLE.match(BLOCK.search(text).group(1)))
        text = "```mermaid\n---\ntitle: A to B\n---\nflowchart LR\n  A --> B\n```\n"
        self.assertTrue(TITLE.match(BLOCK.search(text).group(1)))


if __name__ == "__main__":
    unittest.main()
