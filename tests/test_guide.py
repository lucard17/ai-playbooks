"""The guide: `docs/guide.md` is the one manual for the author of a template, the curator and the actor.

It is linked from the README and the skill, and it names every `aipb playbook` subcommand the CLI docstring lists, so a
command added later fails here until the guide names it.
"""
import ast
import os
import re
import unittest

ROOT = os.path.dirname(os.path.dirname(os.path.realpath(__file__)))
GUIDE = os.path.join(ROOT, "docs", "guide.md")
CLI = os.path.join(ROOT, "src", "aipb", "cli.py")


def read(path):
    with open(path, encoding="utf-8") as f:
        return f.read()


def subcommands():
    """The `aipb playbook` subcommands of the CLI docstring's surface line (`new|case|run|…`)."""
    doc = ast.get_docstring(ast.parse(read(CLI))) or ""
    m = re.search(r"aipb playbook ([a-z0-9-]+(?:\|[a-z0-9-]+)+)", doc)
    return m.group(1).split("|") if m else []


def links_to(path, target):
    """True when markdown file `path` has a relative link that resolves to `target`."""
    text = read(path)
    want = os.path.realpath(target)
    for m in re.finditer(r"\]\(([^)\s]+)\)", text):
        href = m.group(1).split("#")[0]
        if not href or href.startswith(("http://", "https://", "mailto:")):
            continue
        if os.path.realpath(os.path.normpath(os.path.join(os.path.dirname(path), href))) == want:
            return True
    return False


class Guide(unittest.TestCase):
    def test_the_guide_exists_and_opens_with_a_title(self):
        self.assertTrue(os.path.isfile(GUIDE), "docs/guide.md is missing")
        text = read(GUIDE)
        self.assertTrue(text.strip(), "docs/guide.md is empty")
        self.assertTrue(text.startswith("# "), "docs/guide.md must open with a `# ` title")

    def test_the_readme_and_the_skill_link_the_guide(self):
        self.assertTrue(links_to(os.path.join(ROOT, "README.md"), GUIDE),
                        "README.md does not link docs/guide.md with a relative link")
        self.assertTrue(links_to(os.path.join(ROOT, "skills", "playbook", "SKILL.md"), GUIDE),
                        "skills/playbook/SKILL.md does not link docs/guide.md with a relative link")

    def test_the_guide_names_every_playbook_subcommand(self):
        subs = subcommands()
        self.assertGreaterEqual(len(subs), 3, "no `aipb playbook <a|b|…>` line found in the CLI docstring")
        text = read(GUIDE)
        missing = [s for s in subs if not re.search(r"aipb playbook %s\b" % re.escape(s), text)]
        self.assertEqual(missing, [], "the guide does not name these `aipb playbook` subcommands: %s" % ", ".join(missing))

    def test_the_guide_has_a_part_for_each_reader_and_a_cheat_sheet(self):
        heads = [l.lstrip("# ").strip().lower() for l in read(GUIDE).splitlines() if l.startswith("## ")]
        for who in ("author", "curator", "actor"):
            self.assertTrue(any(who in h for h in heads), "no `## ` heading for the %s in docs/guide.md" % who)
        self.assertTrue(any("cheat sheet" in h and "compaction" in h for h in heads),
                        "no `## ` cheat-sheet heading after a compaction in docs/guide.md")

    def test_the_cheat_sheet_comes_after_the_recovery_part_and_before_the_command_reference(self):
        heads = [l.lstrip("# ").strip().lower() for l in read(GUIDE).splitlines() if l.startswith("## ")]
        cheat = next((i for i, h in enumerate(heads) if "cheat sheet" in h), -1)
        self.assertGreaterEqual(cheat, 0)
        self.assertTrue(any("recover" in h for h in heads[:cheat]), "the cheat sheet should follow the recovery part")
        self.assertTrue(any("command reference" in h for h in heads[cheat + 1:]),
                        "the command reference should follow the cheat sheet")


if __name__ == "__main__":
    unittest.main()
