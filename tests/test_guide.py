"""The guide: `docs/guide.md` is the one manual for the author of a template, the curator and the actor.

It is linked from the README and the skill, it has a section for each reader and a cheat sheet, and it names every
`aipb playbook` subcommand the CLI docstring lists in its Command reference, so a command added later fails here until
the guide names it.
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


def headings(text):
    return [l[3:].strip() for l in text.splitlines() if l.startswith("## ")]


def section(text, word):
    """The body of the first `## ` section whose heading contains `word` (lower case), up to the next `## ` heading."""
    lines = text.splitlines()
    start = next((i for i, l in enumerate(lines) if l.startswith("## ") and word in l[3:].lower()), None)
    if start is None:
        return None
    end = next((i for i in range(start + 1, len(lines)) if lines[i].startswith("## ")), len(lines))
    return "\n".join(lines[start:end])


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

    def test_the_command_reference_names_every_playbook_subcommand(self):
        subs = subcommands()
        self.assertGreaterEqual(len(subs), 3, "no `aipb playbook <a|b|…>` line found in the CLI docstring")
        body = section(read(GUIDE), "command reference")
        self.assertIsNotNone(body, "no `## ` Command reference section in docs/guide.md")
        missing = [s for s in subs if not re.search(r"aipb playbook %s\b" % re.escape(s), body)]
        self.assertEqual(missing, [], "the command reference does not name these `aipb playbook` subcommands: %s" % ", ".join(missing))

    def test_the_guide_has_a_part_for_each_reader_and_a_cheat_sheet(self):
        text = read(GUIDE)
        heads = [h.lower() for h in headings(text)]
        for who in ("the author", "the curator", "the actor"):
            self.assertTrue(any(h.startswith(who) for h in heads),
                            "no `## ` heading starting %r in docs/guide.md" % who)
        cheat = next((h for h in headings(text) if "cheat sheet" in h.lower()), "")
        self.assertTrue(cheat, "no `## ` cheat-sheet heading in docs/guide.md")
        before = text[:text.index("## " + cheat)].lower()
        self.assertIn("compaction", before, "the cheat sheet should come after a compaction / losing context")

    def test_the_cheat_sheet_follows_the_recovery_part_and_precedes_the_command_reference(self):
        heads = [h.lower() for h in headings(read(GUIDE))]

        def first(word):
            return next((i for i, h in enumerate(heads) if word in h), -1)

        recover, cheat, command = first("recover"), first("cheat sheet"), first("command reference")
        self.assertGreaterEqual(recover, 0, "no `## ` recovery heading in docs/guide.md")
        self.assertGreater(cheat, recover, "the cheat sheet should follow the recovery section")
        self.assertGreater(command, cheat, "the Command reference should follow the cheat sheet")


if __name__ == "__main__":
    unittest.main()
