"""playbook spec: "A moved plan is found again" — `relocate` re-points a registration to files that are what the agreement
holds; `playbook.root` makes a registration relative so that moving the folder is one change of the setting."""

import json
import os
import shutil
import subprocess
from unittest import mock

from helpers import Isolated  # noqa: F401

from aipb import config
from aipb import plan as cli
from aipb import plan_source
from aipb import plan_store as ps
from test_plan import PlanWorld, pb

CONCEPT = """# Playbook: move ${APP}
Goal: ${APP} runs on ${HOST}

| # | Step | Who | After | Done when | If not |
|---|------|-----|-------|-----------|--------|
| 1 | prepare the host | builder | | `check-host` exits 0 | stop |
| 2 | move ${APP} to ${HOST} | builder | 1 | `curl ${HOST}` answers 200 | stop |
"""
VALUES = "# concept: plans/move.md\nAPP=shop\nHOST=host-b\n"
README = "# Case: move the shop\n\nWhy: host-a goes to maintenance.\n"
NAME = "move-a"
CASE = "plans/runs/20261130-1900_" + NAME


class World(PlanWorld):
    def setUp(self):
        super().setUp()
        os.environ["AIPB_AIMOST"] = "-"
        self.config({"playbook": {"people": ["alice"], "owner": "alice"}}, user=True)
        self.a = self.tree("a")

    def tree(self, where, concept=CONCEPT, values=VALUES):
        """A git repository `<tmp>/<where>/work` holding a concept and a case folder."""
        repo = os.path.join(self.tmp, where, "work")
        os.makedirs(repo, exist_ok=True)
        subprocess.run(["git", "init", "-q", repo], check=True)
        self.write(os.path.join(repo, "plans", "move.md"), concept)
        self.write(os.path.join(repo, CASE, "values.env"), values)
        self.write(os.path.join(repo, CASE, "README.md"), README)
        return repo

    def case(self, repo):
        return os.path.join(repo, CASE)

    def source(self):
        with open(os.path.join(ps.path(NAME), "source.json"), encoding="utf-8") as f:
            return json.load(f)

    def raw(self, rel):
        with open(os.path.join(ps.path(NAME), rel), "rb") as f:
            return f.read()

    def agree(self):
        return self.agree_prompt({"session_id": "h", "prompt": "/playbook agree " + NAME, "cwd": self.project})

    def root(self, path):
        self.config({"playbook": {"root": path}}, user=True)


class Pair(World):
    def setUp(self):
        super().setUp()
        self.concept, self.values = (os.path.join(self.a, "plans", "move.md"), os.path.join(self.case(self.a), "values.env"))
        self.assertEqual(pb("new", NAME, "--concept", self.concept, "--values", self.values)[0], 0)
        self.agree()
        self.b = self.tree("b")
        self.nconcept, self.nvalues = (os.path.join(self.b, "plans", "move.md"), os.path.join(self.case(self.b), "values.env"))

    def move(self, *extra):
        return pb("relocate", NAME, "--concept", self.nconcept, "--values", self.nvalues, *extra)

    def test_same_bytes_re_point_and_nothing_else_changes(self):
        journal, shared = self.raw("journal.jsonl"), os.path.exists(os.path.join(ps.path(NAME), "shared.json"))
        shutil.rmtree(self.a)  # the old place is gone: the playbook cannot be read until it is re-pointed
        rc, out, err = self.move()
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.source(), {"concept": self.nconcept, "values": self.nvalues})
        self.assertEqual(self.raw("journal.jsonl"), journal)
        self.assertEqual(shared, os.path.exists(os.path.join(ps.path(NAME), "shared.json")))
        st = cli.load(NAME)[3]
        self.assertTrue(st["current"], st)
        self.assertEqual(st["status"], "agreed")
        self.assertFalse(os.path.exists(os.path.join(ps.path(NAME), "source.json.tmp")))

    def test_a_value_changed_between_the_two_reads_is_not_carried(self):
        # the file is hashed once and read as text once: a swap between the two must not carry the agreement to the hashed bytes
        self.write(self.nvalues, VALUES.replace("host-b", "host-c").replace("plans/move.md", "playbooks/move.md"))
        os.makedirs(os.path.join(self.b, "playbooks"))
        shutil.move(self.nconcept, os.path.join(self.b, "playbooks", "move.md"))
        self.nconcept = os.path.join(self.b, "playbooks", "move.md")
        agreed = VALUES.replace("plans/move.md", "playbooks/move.md")
        before = self.raw("journal.jsonl")
        with mock.patch("aipb.plan_relocate._new_text", return_value=agreed):
            rc, out, err = self.move()
        self.assertEqual(rc, 1, out + err)
        self.assertEqual(self.raw("journal.jsonl"), before)

    def test_dry_run_writes_nothing(self):
        before = self.raw("source.json")
        rc, out, err = self.move("--dry-run")
        self.assertEqual(rc, 0, err)
        self.assertIn("would change", out)
        self.assertIn(self.nconcept, out)
        self.assertEqual(self.raw("source.json"), before)

    def test_an_edited_file_is_refused_and_named(self):
        self.write(self.nvalues, VALUES.replace("host-b", "host-c"))
        before = self.raw("source.json")
        rc, out, err = self.move()
        self.assertEqual(rc, 1)
        self.assertIn("nothing changed", err)
        self.assertIn("values", err)
        self.assertIn("changed", err)
        self.assertEqual(self.raw("source.json"), before)

    def moved_tree(self, values=VALUES, concept=CONCEPT):
        """The concept and the case moved inside one repository (`plans/` -> `playbooks/`), the concept line edited."""
        os.makedirs(os.path.join(self.b, "playbooks"))
        shutil.move(self.nconcept, os.path.join(self.b, "playbooks", "move.md"))
        self.write(os.path.join(self.b, "playbooks", "move.md"), concept)
        self.write(self.nvalues, values.replace("plans/move.md", "playbooks/move.md"))
        self.nconcept = os.path.join(self.b, "playbooks", "move.md")

    def approvals(self):
        return [r for r in ps.journal(NAME) if r.get("ev") == "approve"]

    def test_the_kept_copy_of_the_agreed_text_is_the_text_that_was_hashed(self):
        # a third read after the verdict (the copy kept beside the journal) must not store a text that is not the carried digest
        self.moved_tree()
        before = self.raw("journal.jsonl")
        changed = {k: (t + "\nHOST=host-z\n" if k == "values" else t) for k, t in plan_source.texts(
            plan_source.with_includes({"concept": self.nconcept, "values": self.nvalues})).items()}
        with mock.patch("aipb.plan_relocate.plan_source.texts", return_value=changed):
            rc, out, err = self.move()
        self.assertEqual(rc, 1, out + err)
        self.assertIn("changed while", err)
        self.assertEqual(self.raw("journal.jsonl"), before)
        self.assertEqual(self.source(), {"concept": self.concept, "values": self.values})

    def test_a_shared_playbook_is_not_re_pointed_while_the_server_cannot_be_asked(self):
        self.moved_tree()
        from aipb import plan_share
        before = self.raw("journal.jsonl")
        with mock.patch.object(plan_share, "is_shared", lambda n: True), \
                mock.patch.object(plan_share, "overlay", lambda cfg, n, recs: ([r for r in recs if r.get("ev") != "approve"], {"note": "no answer"})):
            rc, out, err = self.move()
        self.assertEqual(rc, 1, out + err)
        self.assertIn("server", err)
        self.assertEqual(self.source(), {"concept": self.concept, "values": self.values})
        self.assertEqual(self.raw("journal.jsonl"), before)

    def test_a_move_inside_the_repository_carries_the_agreement(self):
        text, plan, sha, st = cli.load(NAME)
        ps.append(NAME, {"ev": "start", "step": 1, "sha": sha, "sfp": ps.step_fp(plan["steps"][0]), "by": "builder"})
        old = self.approvals()[-1]
        self.moved_tree()
        rc, out, err = self.move()
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.source(), {"concept": self.nconcept, "values": self.nvalues})
        st = cli.load(NAME)[3]
        self.assertTrue(st["current"], st)
        self.assertEqual(st["marks"][1], "run")  # the marks follow: the plan text is the same
        new = self.approvals()[-1]
        self.assertEqual(len(self.approvals()), 2)
        self.assertEqual((new["by"], new["via"]), (old["by"], old["via"]))
        self.assertEqual(new["carried"]["from"], old["sha"])
        self.assertEqual(new["carried"]["to"], new["sha"])
        self.assertNotEqual(new["sha"], old["sha"])
        self.assertEqual(new["carried"]["paths"]["concept"], ["plans/move.md", "playbooks/move.md"])
        self.assertTrue(new["carried"]["concept_line"])
        self.assertIn("by", new["carried"])
        self.assertIn("carry-over", out)

    def test_a_shared_playbook_carries_nothing_and_says_the_server_holds_the_agreement(self):
        self.moved_tree()
        journal = self.raw("journal.jsonl")
        from aipb import plan_share
        # the server holds an agreement at the old digest (its answer stands in for the local record)
        with mock.patch.object(plan_share, "is_shared", lambda n: True), \
                mock.patch.object(plan_share, "overlay", lambda cfg, n, recs: (recs, {})):
            rc, out, err = self.move()
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.source(), {"concept": self.nconcept, "values": self.nvalues})
        self.assertEqual(self.raw("journal.jsonl"), journal)  # no carry-over line that nothing would read
        self.assertNotIn("carry-over", out)
        self.assertNotIn("agreement carried", out)
        self.assertIn("nothing was carried", out)
        self.assertIn("a person must agree the new version again", out)
        self.assertIn("aipb playbook share %s" % NAME, out)

    def test_a_draft_whose_old_files_are_gone_is_re_pointed_and_told_it_was_not_compared(self):
        pb("new", "draft-b", "--concept", self.concept, "--values", self.values)
        shutil.rmtree(self.a)
        rc, out, err = pb("relocate", "draft-b", "--concept", self.nconcept, "--values", self.nvalues)
        self.assertEqual(rc, 0, err)
        self.assertIn("could not be compared", out)
        self.assertIn("nothing was agreed", out)

    def test_a_move_changes_nothing_when_the_dry_run_says_so(self):
        self.moved_tree()
        before, journal = self.raw("source.json"), self.raw("journal.jsonl")
        rc, out, err = self.move("--dry-run")
        self.assertEqual(rc, 0, err)
        self.assertIn("agreement carried", out)
        self.assertIn("verdict %s: carry the agreement" % NAME, out)
        self.assertEqual((self.raw("source.json"), self.raw("journal.jsonl")), (before, journal))

    def test_a_moved_file_with_one_changed_value_byte_is_refused(self):
        self.moved_tree(values=VALUES.replace("host-b", "host-c"))
        before, journal = self.raw("source.json"), self.raw("journal.jsonl")
        rc, out, err = self.move()
        self.assertEqual(rc, 1)
        self.assertIn("values changed beyond", err)
        self.assertIn("the playbook text or its files changed: agree again", err)
        self.assertIn("verdict %s: refused" % NAME, self.move("--dry-run")[2])
        self.assertEqual((self.raw("source.json"), self.raw("journal.jsonl")), (before, journal))

    def test_a_moved_concept_with_changed_content_is_refused(self):
        self.moved_tree(concept=CONCEPT.replace("answers 200", "answers 204"))
        before, journal = self.raw("source.json"), self.raw("journal.jsonl")
        rc, out, err = self.move()
        self.assertEqual(rc, 1)
        self.assertIn("concept changed", err)
        self.assertEqual((self.raw("source.json"), self.raw("journal.jsonl")), (before, journal))

    def test_a_moved_values_file_with_another_edit_next_to_the_concept_line_is_refused(self):
        self.moved_tree(values=VALUES.replace("APP=shop", "APP=shop\n# note: edited"))
        rc, out, err = self.move()
        self.assertEqual(rc, 1)
        self.assertIn("values changed", err)

    def test_a_blank_line_after_the_concept_line_is_not_the_concept_line(self):
        self.moved_tree(values=VALUES.replace("# concept: plans/move.md\n", "# concept: plans/move.md\n\n\n"))
        rc, out, err = self.move()
        self.assertEqual(rc, 1)
        self.assertIn("values changed", err)

    def test_a_playbook_without_a_source_is_refused(self):
        ps.write("plain", "# Playbook: t\nGoal: g\n")
        rc, out, err = pb("relocate", "plain", "--concept", self.nconcept, "--values", self.nvalues)
        self.assertEqual(rc, 1)
        self.assertIn("not file-sourced", err)

    def test_a_draft_needs_the_same_plan_text(self):
        pb("new", "draft-b", "--concept", self.concept, "--values", self.values)
        self.write(self.nvalues, VALUES.replace("host-b", "host-c"))
        rc, out, err = pb("relocate", "draft-b", "--concept", self.nconcept, "--values", self.nvalues)
        self.assertEqual(rc, 1)
        self.assertIn("not the one", err)
        self.write(self.nvalues, VALUES)
        rc, out, err = pb("relocate", "draft-b", "--concept", self.nconcept, "--values", self.nvalues)
        self.assertEqual(rc, 0, err)

    def test_the_wrong_kind_of_flags_is_a_usage_error(self):
        rc, out, err = pb("relocate", NAME, "--case", self.case(self.b))
        self.assertEqual(rc, 2)
        self.assertIn("concept + values pair", err)
        self.assertEqual(pb("relocate", NAME)[0], 2)

    def test_a_concept_line_in_values_is_resolved_as_new_does(self):
        rc, out, err = pb("relocate", NAME, "--values", self.nvalues)
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.source()["concept"], self.nconcept)

    def test_a_failed_write_keeps_the_old_registration(self):
        before = self.raw("source.json")
        with mock.patch("aipb.plan_source.json.dump", side_effect=OSError("disk full")):
            with self.assertRaises(OSError):
                self.move()
        self.assertEqual(self.raw("source.json"), before)


class Case(World):
    def test_a_case_folder_is_re_pointed(self):
        self.assertEqual(pb("new", "--case", self.case(self.a))[0], 0)
        self.agree()
        b = self.tree("b")
        journal = self.raw("journal.jsonl")
        rc, out, err = pb("relocate", NAME, "--case", self.case(b))
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.source(), {"case": self.case(b)})
        self.assertEqual(self.raw("journal.jsonl"), journal)
        self.assertTrue(cli.load(NAME)[3]["current"])

    def test_the_wrong_kind_of_flags_is_a_usage_error(self):
        self.assertEqual(pb("new", "--case", self.case(self.a))[0], 0)
        rc, out, err = pb("relocate", NAME, "--concept", os.path.join(self.a, "plans", "move.md"), "--values", "x")
        self.assertEqual(rc, 2)
        self.assertIn("a run folder", err)

    def test_the_autorun_flag_is_kept(self):
        b = self.tree("b")
        os.remove(os.path.join(self.case(b), "README.md"))  # an autorun case needs none
        self.write(os.path.join(ps.path(NAME), "source.json"), json.dumps({"case": self.case(self.a), "autorun": True}))
        rc, out, err = pb("relocate", NAME, "--case", self.case(b))
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.source(), {"case": self.case(b), "autorun": True})

    def test_a_case_moved_inside_its_repository_carries_the_agreement(self):
        self.assertEqual(pb("new", "--case", self.case(self.a))[0], 0)
        self.agree()
        old = [r for r in ps.journal(NAME) if r.get("ev") == "approve"][-1]
        b = self.tree("b")
        new_case = os.path.join(b, "playbooks", "runs", os.path.basename(CASE))
        os.makedirs(os.path.dirname(new_case))
        shutil.move(self.case(b), new_case)
        shutil.move(os.path.join(b, "plans", "move.md"), os.path.join(b, "move.md"))
        self.write(os.path.join(new_case, "values.env"), VALUES.replace("plans/move.md", "move.md"))
        rc, out, err = pb("relocate", NAME, "--case", new_case)
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.source(), {"case": new_case})
        self.assertTrue(cli.load(NAME)[3]["current"])
        carried = [r for r in ps.journal(NAME) if r.get("ev") == "approve"][-1]["carried"]
        self.assertEqual(carried["from"], old["sha"])
        self.assertIn("readme", carried["paths"])

    def test_a_file_of_the_case_that_is_gone_is_refused(self):
        self.write(os.path.join(self.case(self.a), "extra.sh"), "echo hi\n")
        self.assertEqual(pb("new", "--case", self.case(self.a))[0], 0)
        self.agree()
        b = self.tree("b")
        rc, out, err = pb("relocate", NAME, "--case", self.case(b))
        self.assertEqual(rc, 1)
        self.assertIn("file:extra.sh is no longer part of the playbook", err)

    def test_a_case_with_another_file_is_refused(self):
        self.assertEqual(pb("new", "--case", self.case(self.a))[0], 0)
        self.agree()
        b = self.tree("b")
        self.write(os.path.join(self.case(b), "extra.sh"), "echo hi\n")
        rc, out, err = pb("relocate", NAME, "--case", self.case(b))
        self.assertEqual(rc, 1)
        self.assertIn("extra.sh", err)
        self.assertEqual(self.source(), {"case": self.case(self.a)})


class Root(World):
    def setUp(self):
        super().setUp()
        self.ra = os.path.dirname(self.a)  # <tmp>/a — the folder of plans and cases
        self.root(self.ra)

    def test_a_path_under_the_root_is_stored_relative(self):
        self.assertEqual(pb("new", "--case", self.case(self.a))[0], 0)
        self.assertEqual(self.source(), {"case": os.path.join("work", CASE)})
        self.assertEqual(cli.load(NAME)[3]["status"], "draft")

    def test_a_pair_is_stored_relative_and_a_path_outside_stays_absolute(self):
        outside = os.path.join(self.tmp, "elsewhere", "values.env")
        self.write(outside, VALUES)
        concept = os.path.join(self.a, "plans", "move.md")
        self.assertEqual(pb("new", NAME, "--concept", concept, "--values", outside)[0], 0)
        self.assertEqual(self.source(), {"concept": os.path.join("work", "plans", "move.md"), "values": outside})

    def test_changing_the_setting_moves_every_playbook(self):
        self.assertEqual(pb("new", "--case", self.case(self.a))[0], 0)
        self.agree()
        shutil.move(self.ra, os.path.join(self.tmp, "moved"))  # the folder moves ...
        self.assertIsNone(plan_source.read_source(ps.path(NAME)))
        self.root(os.path.join(self.tmp, "moved"))  # ... and one setting follows it
        st = cli.load(NAME)[3]
        self.assertTrue(st["current"], st)
        self.assertEqual(self.source(), {"case": os.path.join("work", CASE)})

    def test_an_absolute_registration_still_works(self):
        self.root("")
        self.assertEqual(pb("new", "--case", self.case(self.a))[0], 0)
        self.assertEqual(self.source(), {"case": self.case(self.a)})
        self.root(self.ra)  # a root set later does not break it
        self.assertEqual(cli.load(NAME)[3]["status"], "draft")

    def test_a_relative_registration_without_a_root_says_so(self):
        self.assertEqual(pb("new", "--case", self.case(self.a))[0], 0)
        self.root("")
        rc, out, err = pb("check", NAME)
        self.assertEqual(rc, 1)
        self.assertIn("playbook.root", err)
        self.assertNotIn("no playbook", err)
        with self.assertRaises(ValueError) as cm:
            cli.load(NAME)
        self.assertIn("playbook.root", str(cm.exception))

    def test_relocate_converts_an_absolute_registration_to_relative(self):
        self.root("")
        self.assertEqual(pb("new", "--case", self.case(self.a))[0], 0)
        self.agree()
        journal = self.raw("journal.jsonl")
        self.root(self.ra)
        rc, out, err = pb("relocate", NAME, "--case", self.case(self.a))
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.source(), {"case": os.path.join("work", CASE)})
        self.assertEqual(self.raw("journal.jsonl"), journal)
        self.assertTrue(cli.load(NAME)[3]["current"])
        rc, out, err = pb("relocate", NAME, "--case", self.case(self.a))
        self.assertEqual((rc, "nothing to change" in out), (0, True))

    def test_the_root_of_a_project_file_is_not_a_root(self):
        self.root("")
        self.config({"playbook": {"root": self.ra}})  # the project file: registrations are per user, the timer has no project
        self.assertEqual(plan_source.root_setting(), "")
        self.assertEqual(plan_source.root_setting(config.load(self.tmp)), "")

    def test_a_project_relative_or_unexpandable_root_is_not_a_root(self):
        for bad in ("{project}/work-plans", "work", "plans/x", "{project}", "/srv/{project}/plans"):
            self.root(bad)
            self.assertEqual(plan_source.root_setting(), "", bad)

    def test_the_refusal_says_where_the_root_is_set_and_what_it_must_be(self):
        self.assertEqual(pb("new", "--case", self.case(self.a))[0], 0)
        self.root("{project}/x")
        rc, out, err = pb("check", NAME)
        self.assertEqual(rc, 1)
        self.assertIn("absolute", err)
        self.assertIn("{project}", err)
        self.assertIn(os.path.join(self.tmp, "config", "config.json"), err)

    def test_the_timer_pass_reads_the_registration_wherever_it_runs(self):
        from aipb import plan_handover
        self.assertEqual(pb("new", "--case", self.case(self.a))[0], 0)
        elsewhere = os.path.join(self.tmp, "no-project")
        os.makedirs(elsewhere)
        cfg = config.load(elsewhere)  # the watch unit has no project: its root is not the project of the session that registered
        self.assertEqual(plan_source.source_problem(ps.path(NAME)), "")
        self.assertEqual(plan_source.root_setting(cfg), self.ra)
        plan_handover.watch(cfg)
        self.assertEqual(cli.load(NAME)[3]["status"], "draft")

    def test_a_dot_dot_path_is_not_under_the_root(self):
        self.assertIsNone(plan_source._under(os.path.join(self.ra, "..", "x"), self.ra))
        self.assertIsNone(plan_source._under(self.ra, self.ra))
        self.assertEqual(plan_source._under(os.path.join(self.ra, "work", "x"), self.ra), os.path.join("work", "x"))
