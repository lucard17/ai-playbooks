"""The concept file is `playbook.md`; `plan.md` stays accepted as the old name with the same rules (the folder beside it is agreed
too); both in one folder are refused. `--run <dir>` is the spelling of `--case <dir>` that the help names; the old one still works."""

import json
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

    def test_the_same_bytes_under_either_name_in_a_fresh_folder_agree_to_the_same_text_digest(self):
        """What is promised: the digest of the text a person agrees to has no file name in it; the paths of the concept and of the
        files are in the digest, as for any file, so a commit that RENAMES the file is a new version (see the next test)."""
        texts = {}
        for name in NAMES:
            run_dir = self.make(name)
            src = plan_source.with_concept_folder(plan_source.case_source(run_dir)[0])
            self.assertEqual(sorted(k for k in plan_source.keys(src) if k.startswith("concept-file:")), ["concept-file:scripts/move.sh"])
            texts[name], _, _ = plan_source.build(src, "move")[:3]
        self.assertEqual(texts["playbook.md"], texts["plan.md"])

    def test_renaming_the_concept_file_is_a_new_version_and_relocate_carries_a_local_registration(self):
        """The path of a file is part of the digest: the same bytes after `git mv plan.md playbook.md` are another agreement."""
        run_dir = self.make("plan.md")
        src = plan_source.with_concept_folder(plan_source.case_source(run_dir)[0])
        before = plan_source.digest(src, plan_source.files(src))
        os.rename(os.path.join(self.dir, "plan.md"), os.path.join(self.dir, "playbook.md"))
        with open(os.path.join(run_dir, "values.env"), encoding="utf-8") as f:
            v = f.read()
        self.write(os.path.join(run_dir, "values.env"), v.replace("move/plan.md", "move/playbook.md"))
        src = plan_source.with_concept_folder(plan_source.case_source(run_dir)[0])
        self.assertNotEqual(before, plan_source.digest(src, plan_source.files(src)))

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
        raw = "# Playbook: t\nautorun:\n  by: ops\n"
        for name in NAMES:
            out = plan_autorun.concept_problems({}, raw, raw, "/r/move/" + name)
            self.assertFalse(any("own folder" in p for p in out), (name, out))
        out = plan_autorun.concept_problems({}, raw, raw, "/r/move/other.md")
        (msg,) = [p for p in out if "own folder" in p]
        self.assertIn("<dir>/playbook.md", msg)

    def test_the_concepts_of_a_folder_are_found_under_either_name_and_a_clash_is_listed_with_a_problem_line(self):
        root = os.path.join(self.tmp, "found")
        for folder, names in (("a", ("playbook.md",)), ("b", ("plan.md",)), ("c", ("playbook.md", "plan.md"))):
            for n in names:
                self.write(os.path.join(root, folder, n), "# Playbook: t\nautorun:\n  by: ops\n")
        self.config({"playbook": {"concept_dirs": [root]}}, user=True)
        found = plan_autorun.find_concepts(config.load(), root)
        self.assertEqual(sorted(found), ["a", "b"])
        rc, out, err = pb("concepts")
        self.assertEqual(rc, 0, err)
        lines = [l for l in out.splitlines() if "holds both playbook.md and plan.md" in l]
        self.assertEqual(len(lines), 1, out)
        self.assertIn("c", lines[0])

    def test_a_clash_alone_is_listed_not_hidden_behind_no_concept_found(self):
        root = os.path.join(self.tmp, "found")
        for n in NAMES:
            self.write(os.path.join(root, "c", n), "# Playbook: t\nautorun:\n  by: ops\n")
        self.config({"playbook": {"concept_dirs": [root]}}, user=True)
        rc, out, err = pb("concepts")
        self.assertEqual(rc, 0, err)
        self.assertIn("holds both playbook.md and plan.md", out)
        self.assertNotIn("no concept", out)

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
        shutil.rmtree(ps.path("app-to-b"))
        rc, out, err = pb("new", "--run=" + self.run_dir)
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


def _vectors():
    with open(os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "tests", "vectors", "concept-names.json"),
              encoding="utf-8") as f:
        return json.load(f)["cases"]


class Vectors(PlanWorld):
    """tests/vectors/concept-names.json: which file of a folder is the concept and when two names are a clash. The plugin's Go code
    runs the same cases (mattermost-plugin/server/gitimport_test.go), so the tool and the plugin never disagree."""

    def test_vectors(self):
        cases = _vectors()
        self.assertGreaterEqual(len(cases), 12)
        self.assertTrue(any(c["clash"] for c in cases) and any(c["concept"] == "plan.md" for c in cases))
        for i, c in enumerate(cases):
            folder = os.path.join(self.tmp, "v%d" % i)
            os.makedirs(folder)
            for n, text in c["files"].items():
                self.write(os.path.join(folder, n), text)
            for n in c.get("symlinks", []):
                os.symlink("/nonexistent", os.path.join(folder, n))
            for n in c.get("dirs", []):
                os.makedirs(os.path.join(folder, n))
            got = plan_source.concept_in(folder)
            self.assertEqual(os.path.basename(got), c["concept"], c["name"])
            self.assertEqual(bool(plan_source.name_clash(folder)), c["clash"], c["name"])


class OrdinaryPlaybookMd(PlanWorld):
    """A `playbook.md` that is no playbook is an ordinary document: no noise, no clash, and a concept `plan.md` beside it stays as it was."""

    def setUp(self):
        super().setUp()
        self.repo = os.path.join(self.tmp, "repo")
        subprocess.run(["git", "init", "-q", self.repo], check=True)
        self.dir = os.path.join(self.repo, "work-plans", "move")
        self.write(os.path.join(self.dir, "plan.md"), CONCEPT)
        self.write(os.path.join(self.dir, "playbook.md"), "Notes for the people who run it.\n")
        self.run_dir = os.path.join(self.dir, "runs", "20261130-1900_app-to-b")
        self.write(os.path.join(self.run_dir, "values.env"), "# concept: work-plans/move/plan.md\n" + VALUES)
        self.write(os.path.join(self.run_dir, "README.md"), README)

    def test_it_is_agreed_as_a_file_beside_the_concept_exactly_as_before(self):
        src = plan_source.with_concept_folder(plan_source.case_source(self.run_dir)[0])
        self.assertIn("concept-file:playbook.md", plan_source.keys(src))
        self.assertEqual(plan_source.folder_problems(src, plan_source.CONCEPT_FILE), [])

    def test_new_and_check_say_nothing_about_it(self):
        rc, out, err = pb("new", "--run", self.run_dir)
        self.assertEqual(rc, 0, err)
        rc, out, err = pb("check", "app-to-b")
        self.assertNotIn("holds both", out + err)
        self.assertNotIn("playbook.md", err)

    def test_concepts_lists_the_real_concept_and_no_problem(self):
        self.write(os.path.join(self.dir, "plan.md"), CONCEPT.replace("# Playbook: t", "# Playbook: t") + "\nautorun:\n  by: ops\n")
        self.config({"playbook": {"concept_dirs": [os.path.join(self.repo, "work-plans")]}}, user=True)
        found = plan_autorun.find_concepts(config.load(), self.repo)
        self.assertEqual(sorted(found), ["move"])
        rc, out, err = pb("concepts")
        self.assertNotIn("holds both", out)


class RegisteredNames(PlanWorld):
    """A registration keeps the name it was made with: the name is never re-derived from the path of a concept that is registered."""

    def test_a_concept_registered_before_the_rename_rule_keeps_its_name(self):
        import shutil
        from aipb import plan_request
        repo = os.path.join(self.tmp, "repo")
        concept = os.path.join(repo, "x", "playbook.md")
        self.write(concept, CONCEPT)
        # an old source.json: the playbook `playbook` was made from `x/playbook.md` (then a concept of another name owned no folder),
        # and shared; the folder name `x` was never its name
        os.makedirs(ps.path("playbook"))
        with open(ps.path("playbook", "source.json"), "w", encoding="utf-8") as f:
            json.dump({"concept": concept, "values": os.path.join(repo, "x", "values.env")}, f)
        with open(ps.path("playbook", "shared.json"), "w", encoding="utf-8") as f:
            json.dump({"plugin": "ai-playbooks", "version": 1, "page": "/plug/ai-playbooks/playbook"}, f)
        self.assertEqual(plan_autorun.concept_name(concept), "x")  # the rule of a path is for a path that is not registered
        self.assertEqual(plan_request.shared_name(concept), "playbook")
        self.assertEqual(plan_autorun.name_of(concept), "playbook")
        shutil.rmtree(ps.path("playbook"))
        self.assertEqual(plan_autorun.name_of(concept), "x")
        plan_autorun.write_standing(concept, {"path": concept, "name": "kept", "active": True})  # the record of a standing agreement keeps its name too
        self.assertEqual(plan_autorun.name_of(concept), "kept")


class RunFlagUsage(PlanWorld):
    def test_run_and_case_together_are_a_usage_error(self):
        for cmd in (("new", "foo"), ("relocate", "foo")):
            rc, out, err = pb(*cmd, "--run", "/a", "--case", "/b")
            self.assertEqual(rc, 2, (cmd, out, err))
            self.assertIn("--run", err)

    def test_run_without_a_value_is_a_usage_error_and_a_flag_is_no_value(self):
        for argv, flag in ((("new", "foo", "--run"), "--run"), (("new", "foo", "--case"), "--case"),
                           (("new", "--run", "--json"), "--run"), (("relocate", "foo", "--run"), "--run"),
                           (("new", "foo", "--run="), "--run"), (("new", "foo", "--case="), "--case"),
                           (("relocate", "foo", "--run="), "--run"), (("new", "foo", "--concept="), "--concept"),
                           (("new", "foo", "--from="), "--from"), (("new", "foo", "--values="), "--values"),
                           (("new", "foo", "--thread="), "--thread"), (("new", "foo", "--local="), "--local")):
            rc, out, err = pb(*argv)
            self.assertEqual(rc, 2, (argv, out, err))
            self.assertIn(flag, err, argv)
        self.assertFalse(os.path.exists(ps.path("foo")))


class TheClashMessage(PlanWorld):
    """A folder with both names is refused by `check`, `new` and `share`, once each."""

    MSG = "holds both playbook.md and plan.md"

    def setUp(self):
        super().setUp()
        subprocess.run(["git", "init", "-q", os.path.join(self.tmp, "repo")], check=True)
        self.dir = os.path.join(self.tmp, "repo", "work-plans", "move")
        for n in NAMES:
            self.write(os.path.join(self.dir, n), CONCEPT)
        self.write(os.path.join(self.dir, "values.env"), VALUES)

    def test_new_of_a_run_folder_names_it_once_and_makes_nothing(self):
        run_dir = os.path.join(self.dir, "runs", "20261130-1900_app-to-b")
        self.write(os.path.join(run_dir, "values.env"), "# concept: work-plans/move/playbook.md\n" + VALUES)
        self.write(os.path.join(run_dir, "README.md"), README)
        rc, out, err = pb("new", "--run", run_dir)
        self.assertEqual(rc, 1, out)
        self.assertEqual((out + err).count(self.MSG), 1, out + err)
        self.assertFalse(os.path.exists(ps.path("app-to-b")))

    def test_new_names_it_once_and_makes_nothing(self):
        rc, out, err = pb("new", "app-to-b", "--concept", os.path.join(self.dir, "playbook.md"), "--values", os.path.join(self.dir, "values.env"))
        self.assertNotEqual(rc, 0, out)
        self.assertEqual((out + err).count(self.MSG), 1, out + err)

    def test_check_and_share_name_it_once(self):
        from aipb import plan_share
        plan_source.write_source(ps.path("app-to-b"), os.path.join(self.dir, "playbook.md"), os.path.join(self.dir, "values.env"))  # made before the second file came
        rc, out, err = pb("check", "app-to-b")
        self.assertEqual(rc, 1, out + err)
        self.assertEqual((out + err).count(self.MSG), 1, out + err)
        body, why = plan_share.payload("app-to-b")
        self.assertIsNone(body)
        self.assertEqual(why.count(self.MSG), 1, why)
