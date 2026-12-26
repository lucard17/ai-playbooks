"""The title line and the block name of a playbook (decision D45): `# Playbook: <title>` and a `playbook` block are the form;
`# Plan: <title>` and a `plan` block stay valid. The plugin reads the same texts (tests/vectors/plan-parse.json,
tests/vectors/concept-names.json)."""

import os
import re
import unittest

from aipb import plan, plan_autorun, plan_blocks, plan_format, plan_source

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))

BLOCK = """{title}: move the app
Goal: the app runs on host-b
Curator: ops-curator

## Proposal
**Why.** host-a goes away.
**What changes.** The app moves.
**What does not change.** The data.
**Risks.** A minute of downtime.
**Rollback.** Move it back.

```{fence}
step 0100-move
  who:     builder
  say:     moves the app
  do       move it
  ensure   `true` exits 0
  else     stop
```
"""


def text(title="# Playbook", fence="playbook"):
    return BLOCK.format(title=title, fence=fence)


class Forms(unittest.TestCase):
    def test_every_title_and_fence_form_parses_to_the_same_playbook(self):
        want, errors = plan_format.parse(text("# Plan", "plan"))
        self.assertEqual(errors, [])
        for title in ("# Playbook", "# Plan"):
            for fence in ("playbook", "plan"):
                got, errors = plan_format.parse(text(title, fence))
                self.assertEqual(errors, [], (title, fence))
                self.assertEqual(got, want, (title, fence))

    def test_a_table_playbook_takes_the_new_title(self):
        table = ("# Playbook: t\nGoal: g\n\n| # | Step | Who | After | Done when | If not |\n|---|---|---|---|---|---|\n"
                 "| 1 | a | builder | | `true` exits 0 | stop |\n")
        got, errors = plan_format.parse(table)
        self.assertEqual((errors, got["title"]), ([], "t"))

    def test_two_title_lines_of_two_forms_are_refused_in_either_order(self):
        for a, b in (("# Playbook", "# Plan"), ("# Plan", "# Playbook")):
            got, errors = plan_format.parse(text("%s: first\n%s" % (a, b), "playbook"))
            self.assertIsNone(got)
            self.assertIn("two title lines — the old `# Plan:` and `# Playbook:`: keep `# Playbook:`", errors)

    def test_two_title_lines_of_one_form_stay_first_wins_as_before(self):
        got, errors = plan_format.parse(text("# Plan: first\n# Plan", "plan"))
        self.assertEqual((errors, got["title"]), ([], "first"))

    def test_a_text_with_both_block_names_is_refused(self):
        both = text() + "\n```plan\nstep 0200-x\n  who: a\n  say: x\n  ensure `x`\n  else stop\n```\n"
        got, errors = plan_format.parse(both)
        self.assertIsNone(got)
        self.assertIn("a ```playbook block and an old ```plan block in one text — keep one", errors)
        self.assertEqual(plan_blocks.fence_names(both), {"playbook", "plan"})
        self.assertEqual(plan_blocks.fence_names(text(fence="plan")), {"plan"})

    def test_a_human_runbook_with_a_playbook_title_beside_plan_md_is_a_conflict(self):
        entries = {"plan.md": text("# Plan", "plan"), "playbook.md": "# Playbook: incident response\n\nA human runbook.\n"}
        self.assertEqual(plan_source.pick_concept(entries), ("", True))

    def test_no_title_says_the_new_form(self):
        for t in ("# Playbook:", "# Playbook notes", "Playbook: x"):
            _, errors = plan_format.parse(text("# Playbook", "playbook").replace("# Playbook: move the app", t))
            self.assertIn("no title: the first heading must be '# Playbook: <title>'", errors, t)

    def test_the_fence_is_read_by_has_block_and_the_block_parser(self):
        self.assertTrue(plan_blocks.has_block(text()))
        self.assertTrue(plan_blocks.has_block(text(fence="plan")))
        self.assertFalse(plan_blocks.has_block("```playbooks\nx\n```\n"))
        steps, errors = plan_blocks.parse_steps(text())
        self.assertEqual((errors, len(steps["steps"])), ([], 1))

    def test_is_playbook_text(self):
        self.assertTrue(plan_source.is_playbook_text("# Playbook: t\nGoal: g\n"))
        self.assertTrue(plan_source.is_playbook_text("# Plan: t\nGoal: g\n"))
        self.assertTrue(plan_source.is_playbook_text("Notes.\n```playbook\nstep 0100-a\n```\n"))
        self.assertFalse(plan_source.is_playbook_text("# Playbook notes\n"))
        self.assertFalse(plan_source.is_playbook_text("#  Playbookx: t\n"))

    def test_the_template_is_the_new_form(self):
        self.assertTrue(plan.TEMPLATE.startswith("# Playbook: <title>\n"))
        self.assertIn("\n```playbook\n", plan.TEMPLATE)
        self.assertNotIn("# Plan:", plan.TEMPLATE)
        self.assertNotIn("```plan", plan.TEMPLATE)
        self.assertTrue(plan_source.is_playbook_text(plan.TEMPLATE))

    def test_a_value_in_the_title_is_refused_in_both_forms(self):
        for title in ("# Playbook", "# Plan"):
            t = text(title).replace(title + ": move the app", title + ": move $" + "{APP}")
            out = plan_autorun.position_problems(t)
            self.assertTrue(any("in the title" in p for p in out), (title, out))


class Assembly(unittest.TestCase):
    def test_a_when_of_a_step_in_a_playbook_block_is_evaluated_as_in_a_plan_block(self):
        for fence in ("playbook", "plan"):
            concept = text("# Playbook", fence).replace("  who:     builder\n", "  who:     builder\n  when:    TIER=main\n", 1)
            kept, problems = plan_source.expand(concept, {"TIER": "main"})
            self.assertEqual(problems, [], fence)
            self.assertNotIn("when:", kept, fence)
            self.assertIn("step 0100-move", kept, fence)
            dropped, problems = plan_source.expand(concept, {"TIER": "other"})
            self.assertEqual(problems, ["every step is skipped by the values"], fence)  # the only step is false
            self.assertNotIn("step 0100-move", dropped, fence)


class OldTitleWarning(unittest.TestCase):
    """The old title line is read and `check` and `share` warn about it, as a warning and not as an error (D45)."""

    def test_the_warning_names_the_new_form(self):
        w = plan_source.title_warnings(text("# Plan", "plan"))
        self.assertEqual(len(w), 1)
        self.assertIn("# Playbook:", w[0])
        self.assertTrue(w[0].startswith("WARNING"))

    def test_the_new_title_has_no_warning_and_the_first_title_decides(self):
        self.assertEqual(plan_source.title_warnings(text("# Playbook", "plan")), [])
        self.assertEqual(plan_source.title_warnings(text("# Playbook: a\n# Plan", "playbook")), [])
        self.assertEqual(len(plan_source.title_warnings(text("# Plan: a\n# Plan", "playbook"))), 1)
        self.assertEqual(plan_source.title_warnings("Notes.\n"), [])

    def test_warnings_of_a_source_read_its_concept_file(self):
        import tempfile
        with tempfile.TemporaryDirectory() as d:
            old, new = os.path.join(d, "playbook.md"), os.path.join(d, "other", "playbook.md")
            os.makedirs(os.path.dirname(new))
            for path, t in ((old, text("# Plan", "plan")), (new, text())):
                with open(path, "w", encoding="utf-8") as f:
                    f.write(t)
            self.assertEqual(plan_source.warnings({"concept": old}), [plan_source.OLD_TITLE])
            self.assertEqual(plan_source.warnings({"concept": new}), [])
            self.assertEqual(plan_source.warnings({"concept": os.path.join(d, "none", "playbook.md")}), [])


class Docs(unittest.TestCase):
    def test_the_examples_and_the_readme_use_the_new_form(self):
        for rel in ("docs/examples/backend-rollout/playbook.md", "README.md"):
            if not os.path.isfile(os.path.join(ROOT, rel)):
                continue  # a mutation run copies only some texts (tools/mutate.py)
            with open(os.path.join(ROOT, rel), encoding="utf-8") as f:
                body = f.read()
            self.assertFalse(re.search(r"^# Plan: ", body, re.M), rel)
            self.assertFalse(re.search(r"^```plan\s*$", body, re.M), rel)


if __name__ == "__main__":
    unittest.main()
