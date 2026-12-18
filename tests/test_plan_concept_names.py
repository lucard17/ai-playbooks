"""The concept file is `playbook.md`; `plan.md` stays accepted as the old name with the same rules (the folder beside it is agreed
too); both in one folder are refused. `--run <dir>` is the spelling of `--case <dir>` that the help names; the old one still works."""

import os
import subprocess

from aipb import config, plan_autorun, plan_share, plan_source
from aipb import plan_store as ps
from test_plan import PlanWorld, pb
from test_plan_blocks_run import CONCEPT, README, VALUES

NAMES = ("playbook.md", "plan.md")


class ConceptNames(PlanWorld):
    def make(self, name, other=None):
        """A repository with a concept called `name` in its own folder, a script beside it and one run folder."""
        self.repo = os.path.join(self.tmp, "repo-" + name.replace(".", "-"))
        subprocess.run(["git", "init", "-q", self.repo], check=True)
        self.dir = os.path.join(self.repo, "work-plans", "move")
        self.write(os.path.join(self.dir, name), CONCEPT)
        self.write(os.path.join(self.dir, "scripts", "move.sh"), "#!/bin/sh\necho move\n")
        if other:
            self.write(os.path.join(self.dir, other), CONCEPT)
        self.run_dir = os.path.join(self.dir, "runs", "20261130-1900_app-to-b")
        self.write(os.path.join(self.run_dir, "values.env"), "# concept: work-plans/move/%s\n" % name + VALUES)
        self.write(os.path.join(self.run_dir, "README.md"), README)
        return self.run_dir

    def test_both_names_own_their_folder_and_the_files_beside_them_are_agreed(self):
        for name in NAMES:
            run_dir = self.make(name)
            src = plan_source.case_source(run_dir)[0]
            self.assertIn("concept-file:scripts/move.sh", plan_source.keys(plan_source.with_concept_folder(dict(src))), name)

    def test_the_agreement_of_a_folder_is_the_same_under_either_name(self):
        digests = {}
        for name in NAMES:
            run_dir = self.make(name)
            src = plan_source.with_concept_folder(plan_source.case_source(run_dir)[0])
            digests[name] = sorted(k for k in plan_source.keys(src) if k.startswith("concept-file:"))
        self.assertEqual(digests["playbook.md"], digests["plan.md"])
        self.assertEqual(digests["plan.md"], ["concept-file:scripts/move.sh"])

    def test_a_concept_with_another_name_owns_no_folder_and_check_says_how_to_name_it(self):
        self.assertFalse(plan_source.is_concept_name("/x/move/other.md"))
        for name in NAMES:
            self.assertTrue(plan_source.is_concept_name("/x/move/" + name), name)
        self.assertIn("playbook.md", plan_source.warnings({"concept": "/x/move/other.md"})[0])
        self.assertEqual(plan_source.warnings({"concept": "/x/move/playbook.md"}), [])
        self.assertEqual(plan_source.warnings({"concept": "/x/move/plan.md"}), [])

    def test_a_folder_that_holds_both_names_is_refused_with_a_clear_message(self):
        run_dir = self.make("playbook.md", other="plan.md")
        src = plan_source.with_concept_folder(plan_source.case_source(run_dir)[0])
        problems = plan_source.folder_problems(src, plan_source.CONCEPT_FILE)
        self.assertEqual(len(problems), 1, problems)
        self.assertIn("holds both playbook.md and plan.md", problems[0])
        self.assertEqual(plan_source.name_clash(os.path.join(self.dir, "scripts")), "")

    def test_the_name_of_a_shared_concept_is_its_folder_under_either_name(self):
        self.assertEqual(plan_autorun.concept_name("/r/work-plans/move/playbook.md"), "move")
        self.assertEqual(plan_autorun.concept_name("/r/work-plans/move/plan.md"), "move")
        self.assertEqual(plan_autorun.concept_name("/r/work-plans/move/other.md"), "other")

    def test_an_autorun_concept_must_be_one_of_the_two_names_in_its_own_folder(self):
        raw = "# Plan: t\nautorun:\n  by: ops\n"
        for name in NAMES:
            out = plan_autorun.concept_problems({}, raw, raw, "/r/move/" + name)
            self.assertFalse(any("own folder" in p for p in out), (name, out))
        out = plan_autorun.concept_problems({}, raw, raw, "/r/move/other.md")
        (msg,) = [p for p in out if "own folder" in p]
        self.assertIn("<dir>/playbook.md", msg)

    def test_the_concepts_of_a_folder_are_found_under_either_name_and_a_clash_hides_both(self):
        root = os.path.join(self.tmp, "found")
        for folder, names in (("a", ("playbook.md",)), ("b", ("plan.md",)), ("c", ("playbook.md", "plan.md"))):
            for n in names:
                self.write(os.path.join(root, folder, n), "# Plan: t\nautorun:\n  by: ops\n")
        self.config({"playbook": {"concept_dirs": [root]}}, user=True)
        found = plan_autorun.find_concepts(config.load(), root)
        self.assertEqual(sorted(found), ["a", "b"])

    def test_a_shared_playbook_sends_the_folder_files_under_either_name(self):
        for name in NAMES:
            run_dir = self.make(name)
            self.assertEqual(pb("new", "--run", run_dir)[0], 0, name)
            body, why = plan_share.payload("app-to-b")
            self.assertIsNotNone(body, why)
            self.assertIn("concept-file:scripts/move.sh", {f["key"] for f in body["files"]}, name)
            self.assertEqual({f["key"]: f["path"] for f in body["files"]}["concept"], "work-plans/move/" + name)
            self.assertTrue(os.path.isdir(ps.path("app-to-b")))
            import shutil
            shutil.rmtree(ps.path("app-to-b"))


class RunFlag(PlanWorld):
    def setUp(self):
        super().setUp()
        self.repo = os.path.join(self.tmp, "repo")
        subprocess.run(["git", "init", "-q", self.repo], check=True)
        self.dir = os.path.join(self.repo, "work-plans", "move")
        self.write(os.path.join(self.dir, "playbook.md"), CONCEPT)
        self.run_dir = os.path.join(self.dir, "runs", "20261130-1900_app-to-b")
        self.write(os.path.join(self.run_dir, "values.env"), "# concept: work-plans/move/playbook.md\n" + VALUES)
        self.write(os.path.join(self.run_dir, "README.md"), README)

    def test_run_and_the_old_case_flag_make_the_same_playbook(self):
        rc, out, err = pb("new", "--run", self.run_dir)
        self.assertEqual(rc, 0, err)
        first = ps.read("app-to-b")
        import shutil
        shutil.rmtree(ps.path("app-to-b"))
        rc, out, err = pb("new", "--case", self.run_dir)
        self.assertEqual(rc, 0, err)
        self.assertEqual(ps.read("app-to-b"), first)

    def test_the_words_a_person_reads_say_run(self):
        rc, out, err = pb("new", "--run", self.run_dir)
        self.assertEqual(rc, 0, err)
        self.assertNotIn("--case", out + err)
        self.assertIn("run ", out)
        rc, out, err = pb("render", "--run", self.run_dir)
        self.assertEqual(rc, 0, err)
        rc, out, err = pb("relocate", "app-to-b", "--concept", "x")
        self.assertNotIn("--case", out + err)
        self.assertIn("--run", out + err)

    def test_a_name_that_is_not_one_says_run_in_its_usage(self):
        rc, out, err = pb("new", "Bad Name", "--run", self.run_dir)
        self.assertNotEqual(rc, 0)
        self.assertIn("--run <dir>", out + err)
        self.assertNotIn("--case", out + err)
