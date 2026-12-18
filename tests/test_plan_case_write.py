"""playbook spec (change case-from-values) — `aipb playbook case`: a case folder written from a concept and values.

What it writes is read back through the real reader (`plan_source.case_source`, `parse_values`, `build`), so a value
that the reader would read differently is a failing test, not a guess."""

import io
import json
import os
import subprocess
import sys
from unittest import mock

from helpers import Isolated  # noqa: F401

from aipb import plan_source
from test_plan import pb

CONCEPT = """# Playbook: move ${APP}
Goal: ${APP} runs on ${HOST}
Curator: ai-most

## Proposal
**Why.** a
**What changes.** b
**What does not change.** c
**Risks.** d
**Rollback.** e

```playbook
step 0100-move
  who:     builder
  say:     does the work
  ensure   `mover verify ${APP}` exits 0
  else     stop
```
"""

FRAGMENT = """step 0200-note
  who:     builder
  say:     does the work
  ensure   `mover note ${NOTE}` exits 0
  else     stop
"""


def stdin(text):
    return mock.patch.object(sys, "stdin", io.StringIO(text))


class CaseWrite(Isolated):
    def setUp(self):
        super().setUp()
        self.concept = os.path.join(self.tmp, "concepts", "move", "plan.md")
        self.write(self.concept, CONCEPT)
        self.case = os.path.join(self.tmp, "cases", "20261215-1000_move-app")

    def read(self, name):
        with open(os.path.join(self.case, name), encoding="utf-8") as f:
            return f.read()

    def values_back(self):
        return plan_source.parse_values(self.read("values.env"))

    def write_case(self, *args):
        return pb("case", self.case, "--concept", self.concept, *args)

    # --- the values
    def test_values_from_args_are_written_and_read_back(self):
        rc, out, err = self.write_case("APP=alice-api", "HOST=host-a")
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.values_back(), ({"APP": "alice-api", "HOST": "host-a"}, []))
        self.assertEqual(plan_source.concept_of(os.path.join(self.case, "values.env")), self.concept)
        self.assertIn(self.case, out)
        self.assertIn("aipb playbook new --run %s" % self.case, out)

    def test_values_from_a_json_file_then_args_override(self):
        js = os.path.join(self.tmp, "v.json")
        self.write(js, json.dumps({"APP": "alice-api", "HOST": "host-a"}))
        rc, _, err = self.write_case("--values-json", js, "HOST=host-b")
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.values_back()[0], {"APP": "alice-api", "HOST": "host-b"})

    def test_values_from_stdin(self):
        with stdin(json.dumps({"APP": "alice-api", "HOST": "host-a"})):
            rc, _, err = self.write_case("--values-json", "-")
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.values_back()[0], {"APP": "alice-api", "HOST": "host-a"})

    def test_the_folder_written_is_a_case_the_reader_accepts(self):
        self.write_case("APP=alice-api", "HOST=host-a")
        src, err = plan_source.case_source(self.case)
        self.assertEqual(err, "")
        text, hard, problems = plan_source.build(src, plan_source.case_name(self.case))
        self.assertEqual((hard, problems), ([], []))
        self.assertIn("Goal: alice-api runs on host-a", text)
        rc, _, err = pb("render", "--case", self.case)
        self.assertEqual(rc, 0, err)

    def test_awkward_values_read_back_exactly(self):
        awkward = ["two words", "  padded  ", 'say "hi"', "it's", "'both' and \"both\"", "$HOME ${HOST} $${X}", "a=b=c",
                   "#not a comment", "", "\"", "'", "\"quoted\"", "'q'", "tab\there", "ünï©ode ✓", "back\\slash", "x" * 5000]
        for i, v in enumerate(awkward):
            with self.subTest(v=v[:30]):
                case = os.path.join(self.tmp, "cases", "c%d" % i)
                rc, _, err = pb("case", case, "--concept", self.concept, "APP=a", "HOST=" + v)
                self.assertEqual(rc, 0, err)
                with open(os.path.join(case, "values.env"), encoding="utf-8") as f:
                    got, errors = plan_source.parse_values(f.read())
                self.assertEqual((got["HOST"], errors), (v, []))

    def test_a_value_the_format_cannot_carry_is_refused_and_nothing_is_written(self):
        for bad in ("a\nb", "a\rb", "a\r\nb", "\nlead", "trail\n"):
            with self.subTest(bad=bad):
                rc, _, err = self.write_case("APP=a", "HOST=" + bad)
                self.assertEqual(rc, 1)
                self.assertIn("HOST", err)
                self.assertIn("line break", err)
                self.assertFalse(os.path.exists(self.case))

    def test_a_json_value_that_is_not_a_string_is_refused(self):
        for bad in (5, True, None, ["a"], {"a": 1}, 1.5):
            with self.subTest(bad=bad):
                with stdin(json.dumps({"APP": "a", "HOST": bad})):
                    rc, _, err = self.write_case("--values-json", "-")
                self.assertEqual(rc, 1)
                self.assertIn("HOST", err)
                self.assertIn("not a string", err)
                self.assertFalse(os.path.exists(self.case))

    def test_json_that_is_not_an_object_or_not_json_is_a_usage_error(self):
        for bad in ("[1]", '"x"', "{", ""):
            with self.subTest(bad=bad):
                with stdin(bad):
                    rc, _, err = self.write_case("--values-json", "-")
                self.assertEqual(rc, 2)
                self.assertIn("--values-json", err)
                self.assertFalse(os.path.exists(self.case))

    def test_a_missing_json_file_is_a_usage_error(self):
        rc, _, err = self.write_case("--values-json", os.path.join(self.tmp, "nope.json"))
        self.assertEqual(rc, 2)
        self.assertIn("cannot read", err)

    def test_a_duplicate_key_in_the_json_is_refused(self):
        with stdin('{"APP": "a", "APP": "b", "HOST": "h"}'):
            rc, _, err = self.write_case("--values-json", "-")
        self.assertEqual(rc, 1)
        self.assertIn("APP given twice", err)

    def test_a_name_given_twice_in_the_args_is_refused(self):
        rc, _, err = self.write_case("APP=a", "HOST=h", "APP=b")
        self.assertEqual(rc, 1)
        self.assertIn("APP given twice", err)
        self.assertFalse(os.path.exists(self.case))

    def test_a_bad_name_is_refused(self):
        for bad in ("app=a", "1APP=a", "A-B=a", "=a"):
            with self.subTest(bad=bad):
                rc, _, err = self.write_case(bad, "APP=a", "HOST=h")
                self.assertEqual(rc, 2)
                self.assertFalse(os.path.exists(self.case))
        with stdin(json.dumps({"APP": "a", "HOST": "h", "bad-name": "x"})):
            rc, _, err = self.write_case("--values-json", "-")
        self.assertEqual(rc, 1)
        self.assertIn("bad-name", err)
        self.assertIn("not a value name", err)

    def test_plan_is_built_in_and_refused(self):
        rc, _, err = self.write_case("APP=a", "HOST=h", "PLAN=x")
        self.assertEqual(rc, 1)
        self.assertIn("PLAN is built in", err)

    # --- the concept
    def test_a_placeholder_without_a_value_is_refused(self):
        rc, _, err = self.write_case("APP=a")
        self.assertEqual(rc, 1)
        self.assertIn("${HOST}", err)
        self.assertFalse(os.path.exists(self.case))

    def test_a_value_the_concept_does_not_use_is_refused(self):
        rc, _, err = self.write_case("APP=a", "HOST=h", "EXTRA=x")
        self.assertEqual(rc, 1)
        self.assertIn("value EXTRA is not used by the concept", err)
        self.assertFalse(os.path.exists(self.case))

    def test_the_placeholders_of_an_include_count(self):
        self.write(os.path.join(self.tmp, "concepts", "move", "part.md"), FRAGMENT)
        self.write(self.concept, CONCEPT.replace("  else     stop\n```", "  else     stop\n\n# include: part.md\n```"))
        rc, _, err = self.write_case("APP=a", "HOST=h")
        self.assertEqual(rc, 1)
        self.assertIn("${NOTE}", err)
        rc, _, err = self.write_case("APP=a", "HOST=h", "NOTE=n")
        self.assertEqual(rc, 0, err)

    def test_a_missing_concept_is_refused(self):
        rc, _, err = pb("case", self.case, "--concept", os.path.join(self.tmp, "none.md"), "APP=a")
        self.assertEqual(rc, 1)
        self.assertIn("no concept", err)
        self.assertFalse(os.path.exists(self.case))

    def test_a_missing_include_is_refused(self):
        self.write(self.concept, CONCEPT.replace("  else     stop\n```", "  else     stop\n\n# include: gone.md\n```"))
        rc, _, err = self.write_case("APP=a", "HOST=h")
        self.assertEqual(rc, 1)
        self.assertIn("gone.md", err)

    def test_a_value_outside_the_concepts_bounds_is_refused(self):
        self.write(self.concept, CONCEPT.replace("Curator:", "Bounds: HOST in (host-a, host-b)\nCurator:"))
        rc, _, err = self.write_case("APP=a", "HOST=host-z")
        self.assertEqual(rc, 1)
        self.assertIn("HOST", err)
        self.assertFalse(os.path.exists(self.case))
        rc, _, err = self.write_case("APP=a", "HOST=host-b")
        self.assertEqual(rc, 0, err)

    def test_a_concept_path_with_white_space_is_refused(self):
        spaced = os.path.join(self.tmp, "my concepts", "plan.md")
        self.write(spaced, CONCEPT)
        rc, _, err = pb("case", self.case, "--concept", spaced, "APP=a", "HOST=h")
        self.assertEqual(rc, 1)
        self.assertIn("white space", err)
        self.assertFalse(os.path.exists(self.case))

    def test_usage_without_a_concept_or_a_dir(self):
        self.assertEqual(pb("case", self.case, "APP=a")[0], 2)
        self.assertEqual(pb("case", "--concept", self.concept)[0], 2)

    # --- the concept line
    def test_inside_a_git_repository_the_concept_is_named_from_its_root(self):
        repo = os.path.join(self.tmp, "repo")
        os.makedirs(repo)
        subprocess.run(["git", "init", "-q", repo], check=True)
        concept = os.path.join(repo, "work-plans", "move", "plan.md")
        self.write(concept, CONCEPT)
        case = os.path.join(repo, "work-plans", "move", "runs", "20261215-1000_move-app")
        rc, _, err = pb("case", case, "--concept", concept, "APP=a", "HOST=h")
        self.assertEqual(rc, 0, err)
        with open(os.path.join(case, "values.env"), encoding="utf-8") as f:
            self.assertIn("# concept: work-plans/move/plan.md\n", f.read())
        self.assertEqual(plan_source.concept_of(os.path.join(case, "values.env")), concept)

    def test_a_case_outside_the_concepts_repository_names_it_so_the_reader_finds_it(self):
        repo = os.path.join(self.tmp, "repo")
        os.makedirs(repo)
        subprocess.run(["git", "init", "-q", repo], check=True)
        concept = os.path.join(repo, "work-plans", "move", "plan.md")
        self.write(concept, CONCEPT)
        rc, _, err = pb("case", self.case, "--concept", concept, "APP=a", "HOST=h")
        self.assertEqual(rc, 0, err)
        self.assertEqual(os.path.realpath(plan_source.concept_of(os.path.join(self.case, "values.env"))),
                         os.path.realpath(concept))

    def test_outside_a_repository_the_line_still_resolves_to_the_concept(self):
        self.write_case("APP=a", "HOST=h")
        self.assertEqual(os.path.realpath(plan_source.concept_of(os.path.join(self.case, "values.env"))),
                         os.path.realpath(self.concept))

    def test_a_relative_concept_argument_is_written_as_the_file_it_names(self):
        old = os.getcwd()
        os.chdir(self.tmp)
        try:
            rc, _, err = pb("case", self.case, "--concept", "concepts/move/plan.md", "APP=a", "HOST=h")
        finally:
            os.chdir(old)
        self.assertEqual(rc, 0, err)
        self.assertEqual(os.path.realpath(plan_source.concept_of(os.path.join(self.case, "values.env"))),
                         os.path.realpath(self.concept))

    # --- the folder
    def test_a_readme_is_written_when_there_is_none(self):
        self.write_case("APP=a", "HOST=h")
        readme = self.read("README.md")
        self.assertIn("aipb playbook case", readme)
        self.assertIn(plan_source.CONCEPT_LINE.search(self.read("values.env")).group(1), readme)

    def test_an_existing_readme_is_never_overwritten(self):
        self.write(os.path.join(self.case, "README.md"), "mine\n")
        rc, _, err = self.write_case("APP=a", "HOST=h")
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.read("README.md"), "mine\n")
        rc, _, err = self.write_case("APP=a", "HOST=h", "--force")
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.read("README.md"), "mine\n")

    def test_an_existing_values_file_is_refused_unless_forced(self):
        self.write_case("APP=a", "HOST=h")
        before = self.read("values.env")
        rc, _, err = self.write_case("APP=b", "HOST=h")
        self.assertEqual(rc, 1)
        self.assertIn("--force", err)
        self.assertEqual(self.read("values.env"), before)
        rc, _, err = self.write_case("APP=b", "HOST=h", "--force")
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.values_back()[0]["APP"], "b")

    def test_a_refused_force_leaves_the_old_values_alone(self):
        self.write_case("APP=a", "HOST=h")
        before = self.read("values.env")
        rc, _, _ = self.write_case("APP=b", "--force")
        self.assertEqual(rc, 1)
        self.assertEqual(self.read("values.env"), before)

    def test_the_case_path_being_a_file_is_refused(self):
        self.write(self.case, "x")
        rc, _, err = self.write_case("APP=a", "HOST=h")
        self.assertEqual(rc, 1)
        self.assertIn("not a folder", err)

    def test_it_writes_no_local_state_and_needs_no_chat(self):
        self.write_case("APP=a", "HOST=h")
        self.assertEqual(os.listdir(os.path.join(self.tmp, "state")), [])
        self.assertFalse(os.path.exists(os.path.join(self.tmp, "data")))
        self.assertEqual(sorted(os.listdir(self.case)), ["README.md", "values.env"])
