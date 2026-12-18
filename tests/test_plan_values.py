"""plan spec (change playbook-values-agreement) — the agreement of the concept and the agreement of the values are two;
a value is changed in place; the approver is chosen from the set the concept permits."""

import json
import os
import subprocess

from helpers import Isolated  # noqa: F401

from aipb import plan as cli
from aipb import plan_source
from aipb import plan_store as ps
from test_plan import PlanWorld, pb

CONCEPT = """# Playbook: move ${APP}
Approvers: ${APPROVER}
Bounds: APPROVER in (alice, bob)
Goal: ${APP} runs on ${HOST}

| # | Step | Who | After | Done when | If not |
|---|------|-----|-------|-----------|--------|
| 1 | prepare the host | builder | | `check-host` exits 0 | stop |
| 2 | move ${APP} to ${HOST} | builder | 1 | `curl ${HOST}` answers 200 | stop |
| 3 | tell the team | builder | 2 | link to the post https://chat.example/p/1 | stop |
"""
VALUES = "# concept: plans/move.md\nAPP=shop\nHOST=host-b\nAPPROVER=alice\n"
README = "# Case: move the shop\n\nWhy: host-a goes to maintenance.\n"
NAME = "move-a"


class World(PlanWorld):
    def setUp(self):
        super().setUp()
        os.environ["AIPB_AIMOST"] = "-"
        self.config({"playbook": {"people": ["alice", "bob"], "owner": "alice"}}, user=True)
        self.repo = os.path.join(self.tmp, "repo")
        subprocess.run(["git", "init", "-q", self.repo], check=True)
        self.concept = os.path.join(self.repo, "plans", "move.md")
        self.case = os.path.join(self.repo, "plans", "runs", "20261130-1900_" + NAME)
        self.values = os.path.join(self.case, "values.env")
        self.write(self.concept, CONCEPT)
        self.write(self.values, VALUES)
        self.write(os.path.join(self.case, "README.md"), README)
        self.assertEqual(pb("new", "--case", self.case)[0], 0)

    def owner(self, who):
        self.config({"playbook": {"owner": who}}, user=True)

    def agree(self, who="alice"):
        self.owner(who)
        return cli.handle_prompt({"session_id": "h", "prompt": "/playbook agree " + NAME, "cwd": self.project})

    def st(self):
        return cli.load(NAME)[3]

    def approvals(self):
        return [r for r in ps.journal(NAME) if r.get("ev") == "approve"]

    def edit_values(self, old, new):
        self.write(self.values, self.read(self.values).replace(old, new))

    def edit_concept(self, old, new):
        self.write(self.concept, self.read(self.concept).replace(old, new))

    def do(self, step, proof="ok"):
        self.as_("builder")
        self.assertEqual(pb("start", NAME, step)[0], 0)
        self.assertEqual(pb("done", NAME, step, "--proof", proof)[0], 0)

    def old_record(self, by="alice"):
        """An approve record as it was written before the split: the whole digest and the files, no scope, no approvers."""
        text = ps.read(NAME)[0]
        src = ps.source(NAME)
        shas = plan_source.files(src)
        return ps.append(NAME, {"ev": "approve", "by": by, "via": "terminal", "sid": "s", "sha": ps.digest(NAME, text),
                                "files": {k: {"path": plan_source.entry_path(src, k), "sha": shas[k]}
                                          for k in plan_source.keys(src)}})


class Split(World):
    def test_an_edit_of_the_values_withdraws_only_the_values(self):
        self.assertIn("agreed %s @" % NAME, self.agree())
        self.edit_values("HOST=host-b", "HOST=host-c")
        st = self.st()
        self.assertFalse(st["current"])
        self.assertEqual(st["pending"], ["values"])
        self.assertIn("(the agreement of the concept stands)", pb("show", NAME)[1])
        self.as_("builder")
        self.assertEqual(pb("start", NAME, "1")[0], 1)
        self.assertIn("agreed %s @" % NAME, self.agree())
        self.assertTrue(self.st()["current"])
        self.assertEqual([r.get("scope") for r in self.approvals()], [None, "values"])
        self.assertEqual(self.st()["agreements"]["concept"], self.approvals()[0])

    def test_an_edit_of_the_concept_withdraws_only_the_concept(self):
        self.agree()
        self.edit_concept("prepare the host", "prepare the host and its disks")
        self.assertEqual(self.st()["pending"], ["concept"])
        self.assertIn("(the agreement of the values stands)", pb("show", NAME)[1])
        self.agree()
        self.assertEqual([r.get("scope") for r in self.approvals()], [None, "concept"])
        self.assertTrue(self.st()["current"])

    def test_both_pending_is_one_whole_agreement(self):
        self.agree()
        self.edit_concept("prepare the host", "prepare the host and its disks")
        self.edit_values("HOST=host-b", "HOST=host-c")
        self.assertEqual(self.st()["pending"], ["concept", "values"])
        self.agree()
        self.assertEqual([r.get("scope") for r in self.approvals()], [None, None])

    def test_the_readme_and_the_files_of_the_folder_are_the_values_part(self):
        self.agree()
        self.write(os.path.join(self.case, "README.md"), README + "Window: 19:00.\n")
        self.assertEqual(self.st()["pending"], ["values"])
        self.agree()
        self.write(os.path.join(self.case, "scripts", "move.sh"), "echo moved\n")
        self.assertEqual(self.st()["pending"], ["values"])

    def test_a_file_beside_the_concept_is_the_concept_part(self):
        folder = os.path.join(self.repo, "plans2")
        self.write(os.path.join(folder, "plan.md"), CONCEPT)
        self.write(os.path.join(folder, "helper.sh"), "echo 1\n")
        self.write(self.values, VALUES.replace("plans/move.md", "plans2/plan.md"))
        self.agree()
        self.write(os.path.join(folder, "helper.sh"), "echo 2\n")
        self.assertEqual(self.st()["pending"], ["concept"])

    def test_the_agreed_view_names_the_changed_file_and_keeps_the_other_part(self):
        self.agree()
        self.edit_values("HOST=host-b", "HOST=host-c")
        self.agree()
        self.edit_concept("prepare the host", "prepare it")
        out = pb("show", NAME)[1]
        self.assertIn("concept %s changed after the agreement" % self.concept, out)
        self.assertNotIn("values %s changed" % self.values, out)

    def test_marks_stay_when_the_changed_value_is_not_in_their_text(self):
        self.agree()
        self.do("1")
        self.edit_values("APP=shop", "APP=shop2\n# n")
        self.agree()
        self.assertEqual(self.st()["marks"][1], "done")

    def test_a_step_that_uses_the_changed_value_starts_again(self):
        self.agree()
        self.do("1")
        self.do("2")
        self.edit_values("HOST=host-b", "HOST=host-c")
        self.agree()
        m = self.st()["marks"]
        self.assertEqual((m[1], m[2], m[3]), ("done", "wait", "wait"))

    def test_marks_stay_across_two_value_changes(self):
        self.agree()
        self.do("1")
        self.edit_values("HOST=host-b", "HOST=host-c")
        self.agree()
        self.edit_values("HOST=host-c", "HOST=host-d")
        self.agree()
        self.assertEqual(self.st()["marks"][1], "done")

    def test_values_edited_back_are_agreed_again_without_a_new_record(self):
        self.agree()
        self.edit_values("HOST=host-b", "HOST=host-c")
        self.edit_values("HOST=host-c", "HOST=host-b")
        self.assertTrue(self.st()["current"])


class Migration(World):
    def test_an_old_whole_record_counts_as_both(self):
        self.old_record()
        st = self.st()
        self.assertTrue(st["current"])
        self.assertEqual(st["pending"], [])

    def test_after_an_edit_of_the_values_the_old_record_still_agrees_the_concept(self):
        self.old_record()
        self.edit_values("HOST=host-b", "HOST=host-c")
        self.assertEqual(self.st()["pending"], ["values"])
        self.edit_values("HOST=host-c", "HOST=host-b")
        self.edit_concept("prepare the host", "prepare it")
        self.assertEqual(self.st()["pending"], ["concept"])

    def test_a_record_of_digest_v1_is_still_agree_again(self):
        text = ps.read(NAME)[0]
        src = ps.source(NAME)
        shas = plan_source.files(src)
        ps.append(NAME, {"ev": "approve", "by": "alice", "via": "terminal", "sid": "s",
                         "sha": plan_source.v1_digest(src, shas),
                         "files": {k: {"path": src[k], "sha": shas[k]} for k in plan_source.keys(src)}})
        st = self.st()
        self.assertFalse(st["current"])
        self.assertTrue(st["v1"])
        self.assertEqual(st["pending"], ["concept", "values"])

    def test_a_record_whose_files_are_not_its_digest_agrees_nothing(self):
        rec = self.old_record()
        with open(ps.path(NAME, "journal.jsonl"), "a") as f:
            f.write(json.dumps(dict(rec, sha="0" * 64, t="2026-12-11T12:00:00+0000")) + "\n")
        self.assertFalse(self.st()["current"])

    def test_a_draft_has_both_parts_pending(self):
        self.assertEqual(self.st()["pending"], ["concept", "values"])

    def test_a_record_of_one_part_alone_leaves_the_other_pending(self):
        rec = self.old_record()
        with open(ps.path(NAME, "journal.jsonl"), "w") as f:
            f.write(json.dumps(dict(rec, scope="values")) + "\n")
        self.assertEqual(self.st()["pending"], ["concept"])

    def test_a_damaged_files_entry_agrees_nothing(self):
        rec = self.old_record()
        with open(ps.path(NAME, "journal.jsonl"), "w") as f:
            f.write(json.dumps(dict(rec, files={"concept": {"path": "p", "sha": 5}})) + "\n")
        self.assertEqual(self.st()["pending"], ["concept", "values"])

    def test_a_files_entry_that_is_not_a_dict_does_not_crash_load(self):
        rec = self.old_record()
        with open(ps.path(NAME, "journal.jsonl"), "w") as f:
            f.write(json.dumps(dict(rec, files={"concept": "abc", "values": "abc"})) + "\n")
        self.edit_values("HOST=host-b", "HOST=host-c")
        st = self.st()
        self.assertEqual(st["pending"], ["concept", "values"])
        self.assertIn("is new since the agreement", " ".join(st["changed_files"]))

    def test_a_record_without_files_holds_while_the_whole_digest_does(self):
        text = ps.read(NAME)[0]
        ps.append(NAME, {"ev": "approve", "by": "alice", "via": "terminal", "sid": "s", "sha": ps.digest(NAME, text)})
        self.assertTrue(self.st()["current"])
        self.edit_values("HOST=host-b", "HOST=host-c")
        self.assertEqual(self.st()["pending"], ["concept", "values"])

    def test_the_executable_bit_of_a_file_of_the_folder_is_in_the_record(self):
        script = os.path.join(self.case, "scripts", "move.sh")
        self.write(script, "echo moved\n")
        os.chmod(script, 0o755)
        self.old_record()
        self.assertTrue(self.st()["current"])
        os.chmod(script, 0o644)
        self.assertEqual(self.st()["pending"], ["values"])

    def test_the_old_agreement_names_its_approvers_from_the_agreed_copy(self):
        self.old_record()
        ps.keep_agreed(NAME, ps.digest(NAME, ps.read(NAME)[0]), plan_source.texts(ps.source(NAME)))
        self.edit_values("APPROVER=alice", "APPROVER=bob")
        self.owner("bob")  # the one the change names may not agree it
        out = cli.handle_prompt({"session_id": "h", "prompt": "/playbook agree " + NAME, "cwd": self.project})
        self.assertIn("bob may not agree", out)
        self.assertIn("agreed %s @" % NAME, self.agree("alice"))

    def test_a_plan_that_is_only_a_plan_md_has_no_parts(self):
        ps.write("plain", "# Playbook: x\nGoal: y\n\n| # | Step | Who | After | Done when | If not |\n|---|---|---|---|---|---|\n"
                 "| 1 | s | builder | | `a` exits 0 | stop |\n")
        st = cli.load("plain")[3]
        self.assertNotIn("pending", st)
        self.assertEqual(st["status"], "draft")


class Bounds(World):
    def test_a_value_outside_the_set_is_refused_by_check(self):
        self.edit_values("APPROVER=alice", "APPROVER=carol")
        rc, _, err = pb("check", NAME)
        self.assertEqual(rc, 1)
        self.assertIn("APPROVER=carol is not in (alice, bob)", err)

    def test_an_approvers_placeholder_must_be_bounded_by_in(self):
        self.edit_concept("Bounds: APPROVER in (alice, bob)\n", "")
        self.assertIn("Approvers: ${APPROVER} is not bounded", pb("check", NAME)[2])
        self.edit_concept("Goal:", "Bounds: APPROVER any\nGoal:")
        self.assertIn("Approvers: ${APPROVER} is not bounded", pb("check", NAME)[2])

    def test_a_list_of_approvers_is_checked_item_by_item(self):
        self.edit_values("APPROVER=alice", "APPROVER=alice, bob")
        self.assertEqual(pb("check", NAME)[0], 0)
        self.edit_values("APPROVER=alice, bob", "APPROVER=alice, carol")
        self.assertIn("carol", pb("check", NAME)[2])

    def test_a_bound_of_a_value_the_concept_does_not_use_is_a_problem(self):
        self.edit_concept("Bounds: APPROVER in (alice, bob)", "Bounds: APPROVER in (alice, bob); HOSTT any")
        self.assertIn("HOSTT is not a value of the concept", pb("check", NAME)[2])

    def test_a_bad_bounds_line_is_a_problem(self):
        self.edit_concept("Bounds: APPROVER in (alice, bob)", "Bounds: APPROVER sort of (alice)")
        self.assertIn("Bounds:", pb("check", NAME)[2])

    def test_other_bounds_apply_to_any_value(self):
        self.edit_concept("Bounds: APPROVER in (alice, bob)", "Bounds: APPROVER in (alice, bob); HOST matches /host-[a-c]/")
        self.assertEqual(pb("check", NAME)[0], 0)
        self.edit_values("HOST=host-b", "HOST=host-z")
        self.assertIn("HOST=host-z does not match", pb("check", NAME)[2])

    def test_two_bounds_lines_are_a_problem(self):
        self.edit_concept("Goal:", "Bounds: HOST any\nGoal:")
        self.assertIn("Bounds: more than one line", pb("check", NAME)[2])

    def test_a_fixed_approver_needs_no_bound(self):
        self.edit_concept("Approvers: ${APPROVER}", "Approvers: alice")
        self.edit_concept("Bounds: APPROVER in (alice, bob)\n", "")
        self.edit_values("APPROVER=alice\n", "")
        self.assertEqual(pb("check", NAME)[0], 0)


class SetValue(World):
    def test_it_writes_in_place_and_shows_old_new_and_steps(self):
        self.agree()
        rc, out, err = pb("set-value", NAME, "HOST=host-c")
        self.assertEqual(rc, 0, err)
        self.assertIn("HOST: host-b → host-c", out)
        self.assertIn("steps changed: 2", out)
        self.assertIn("HOST=host-c", self.read(self.values))
        self.assertIn("# concept: plans/move.md", self.read(self.values))
        self.assertEqual(self.st()["pending"], ["values"])
        self.assertIn("/playbook agree " + NAME, out)

    def test_marks_stay_and_the_concept_agreement_is_not_withdrawn(self):
        self.agree()
        self.do("1")
        pb("set-value", NAME, "HOST=host-c")
        self.agree()
        st = self.st()
        self.assertEqual(st["marks"][1], "done")
        self.assertEqual(st["agreements"]["concept"], self.approvals()[0])
        self.assertEqual(self.approvals()[-1]["scope"], "values")

    def test_a_started_step_that_uses_the_value_is_refused_until_it_is_stopped(self):
        self.agree()
        self.do("1")
        self.as_("builder")
        pb("start", NAME, "2")
        rc, _, err = pb("set-value", NAME, "HOST=host-c")
        self.assertEqual(rc, 1)
        self.assertIn("step 2 is started", err)
        self.assertIn("stop", err)
        self.assertIn("HOST=host-b", self.read(self.values))
        self.assertEqual(pb("stop", NAME, "2", "--why", "the host changes")[0], 0)
        self.assertEqual(pb("set-value", NAME, "HOST=host-c")[0], 0, "stopped, so allowed")

    def test_a_step_being_rolled_back_counts_as_started(self):
        self.edit_concept("`curl ${HOST}` answers 200 | stop", "`curl ${HOST}` answers 200 | rollback")
        self.agree()
        self.do("1")
        self.as_("builder")
        pb("start", NAME, "2")
        self.assertEqual(pb("fail", NAME, "2", "--why", "red")[0], 0)
        self.assertEqual(self.st()["marks"][2], "rollback")
        rc, _, err = pb("set-value", NAME, "HOST=host-c")
        self.assertEqual(rc, 1)
        self.assertIn("step 2 is started", err)

    def test_a_started_step_that_does_not_use_the_value_does_not_block(self):
        self.agree()
        self.as_("builder")
        pb("start", NAME, "1")
        self.assertEqual(pb("set-value", NAME, "HOST=host-c")[0], 0)

    def test_the_agreement_of_a_hand_edit_is_refused_while_a_changed_step_is_started(self):
        self.agree()
        self.do("1")
        self.as_("builder")
        pb("start", NAME, "2")
        self.edit_values("HOST=host-b", "HOST=host-c")
        out = self.agree()
        self.assertIn("step 2 is started", out)
        self.assertEqual(len(self.approvals()), 1)
        self.edit_values("HOST=host-c", "HOST=host-b")
        self.assertTrue(self.st()["current"])

    def test_refusals(self):
        rc, _, err = pb("set-value", NAME, "NOPE=1")
        self.assertEqual(rc, 1)
        self.assertIn("NOPE", err)
        self.assertIn("change of the concept", err)
        self.assertEqual(pb("set-value", NAME, "HOST")[0], 2)
        self.assertEqual(pb("set-value", NAME)[0], 2)
        self.assertEqual(pb("set-value", NAME, "host=x")[0], 2)
        rc, _, err = pb("set-value", NAME, "HOST=a\nb")
        self.assertEqual(rc, 1)
        self.assertIn("line break", err)
        rc, _, err = pb("set-value", NAME, "HOST='x'")
        self.assertEqual(rc, 1)
        self.assertIn("does not read back", err)
        rc, _, err = pb("set-value", "no-such", "HOST=x")
        self.assertEqual(rc, 1)
        self.assertIn("HOST=host-b", self.read(self.values))

    def test_a_value_outside_the_bound_is_refused_before_it_is_written(self):
        rc, _, err = pb("set-value", NAME, "APPROVER=carol")
        self.assertEqual(rc, 1)
        self.assertIn("not in (alice, bob)", err)
        self.assertIn("APPROVER=alice", self.read(self.values))

    def test_two_values_in_one_call_are_all_or_nothing(self):
        rc, _, _ = pb("set-value", NAME, "HOST=host-c", "APPROVER=carol")
        self.assertEqual(rc, 1)
        self.assertIn("HOST=host-b", self.read(self.values))
        rc, out, _ = pb("set-value", NAME, "HOST=host-c", "APP=shop2")
        self.assertEqual(rc, 0)
        self.assertIn("APP: shop → shop2", out)
        self.assertIn("HOST: host-b → host-c", out)

    def test_nothing_changes_when_the_value_is_the_same(self):
        rc, out, _ = pb("set-value", NAME, "HOST=host-b")
        self.assertEqual(rc, 0)
        self.assertIn("unchanged", out)

    def test_a_secret_is_never_shown_or_journaled(self):
        self.edit_concept("| 1 | prepare the host |", "| 1 | prepare the host with ${API_TOKEN} |")
        self.edit_values("APP=shop", "APP=shop\nAPI_TOKEN=s3cret-old")
        rc, out, err = pb("set-value", NAME, "API_TOKEN=s3cret-new")
        self.assertEqual(rc, 0, err)
        self.assertNotIn("s3cret", out + err)
        self.assertIn("API_TOKEN", out)
        self.assertNotIn("s3cret", self.read(ps.path(NAME, "journal.jsonl")))
        self.assertIn("API_TOKEN=s3cret-new", self.read(self.values))

    def test_the_journal_records_who_changed_what(self):
        pb("set-value", NAME, "HOST=host-c")
        rec = [r for r in ps.journal(NAME) if r.get("ev") == "set-value"][0]
        self.assertEqual((rec["by"], rec["changes"]), ("alice", [{"name": "HOST", "old": "host-b", "new": "host-c"}]))
        self.assertEqual(rec["steps"], [2])

    def test_a_shared_playbook_is_refused(self):
        self.write(ps.path(NAME, "shared.json"), json.dumps({"plugin": "ai-playbooks", "version": 1, "page": "/p"}))
        rc, _, err = pb("set-value", NAME, "HOST=host-c")
        self.assertEqual(rc, 1)
        self.assertIn("shared", err)
        self.assertIn("HOST=host-b", self.read(self.values))

    def test_a_run_created_by_autorun_is_refused(self):
        src = ps.source(NAME)
        plan_source.write_source(ps.path(NAME), {"case": src["case"], "autorun": True}, "")
        rc, _, err = pb("set-value", NAME, "HOST=host-c")
        self.assertEqual(rc, 1)
        self.assertIn("autorun", err)

    def test_a_pair_of_two_files_works_too(self):
        pair = os.path.join(self.tmp, "repo", "environments", "pair.env")
        self.write(pair, VALUES.replace("# concept: plans/move.md\n", ""))
        self.assertEqual(pb("new", "pair", "--concept", self.concept, "--values", pair)[0], 0)
        rc, out, err = pb("set-value", "pair", "HOST=host-c")
        self.assertEqual(rc, 0, err)
        self.assertIn("HOST=host-c", self.read(pair))

    def test_a_plan_that_is_only_a_plan_md_is_refused(self):
        ps.write("plain", "# Playbook: x\nGoal: y\n\n| # | Step | Who | After | Done when | If not |\n|---|---|---|---|---|---|\n"
                 "| 1 | s | builder | | `a` exits 0 | stop |\n")
        rc, _, err = pb("set-value", "plain", "A=1")
        self.assertEqual(rc, 1)
        self.assertIn("no values", err)

    def test_the_steps_named_are_those_that_differ_from_the_agreed_plan(self):
        self.agree()
        self.edit_values("HOST=host-b", "HOST=host-c")  # pending by hand
        rc, out, _ = pb("set-value", NAME, "HOST=host-b")
        self.assertEqual(rc, 0)
        self.assertIn("steps changed: none", out)
        self.assertTrue(self.st()["current"])

    def test_only_the_values_that_change_are_judged_against_the_bounds(self):
        self.edit_concept("Bounds: APPROVER in (alice, bob)", "Bounds: APPROVER in (alice, bob); HOST matches /host-[a-c]/")
        self.edit_values("HOST=host-b", "HOST=host-z")
        self.assertEqual(pb("set-value", NAME, "APP=shop2")[0], 0)
        self.assertEqual(pb("set-value", NAME, "HOST=host-y")[0], 1)

    def test_the_line_ending_of_the_file_stays(self):
        self.write(self.values, "# concept: plans/move.md\r\nAPP=shop\r\nHOST=host-b\r\nAPPROVER=alice\r\n")
        self.assertEqual(pb("set-value", NAME, "HOST=host-c")[0], 0)
        with open(self.values, newline="") as f:
            self.assertEqual(f.read(), "# concept: plans/move.md\r\nAPP=shop\r\nHOST=host-c\r\nAPPROVER=alice\r\n")

    def test_a_comment_and_the_order_of_the_file_stay(self):
        self.write(self.values, "# concept: plans/move.md\n# decided by alice\nAPP=shop\n\nHOST=host-b # old\nAPPROVER=alice\n")
        pb("set-value", NAME, "APP=shop2")
        self.assertEqual(self.read(self.values),
                         "# concept: plans/move.md\n# decided by alice\nAPP=shop2\n\nHOST=host-b # old\nAPPROVER=alice\n")


class Approver(World):
    def test_the_current_approver_changes_the_choice_and_only_he_agrees_it(self):
        self.agree("alice")
        rc, out, err = pb("set-value", NAME, "APPROVER=bob")
        self.assertEqual(rc, 0, err)
        self.owner("bob")  # the one the change names
        out = cli.handle_prompt({"session_id": "h", "prompt": "/playbook agree " + NAME, "cwd": self.project})
        self.assertIn("bob may not agree", out)
        self.assertIn("alice", out)
        self.assertEqual(len(self.approvals()), 1)
        self.assertIn("agreed %s @" % NAME, self.agree("alice"))
        self.assertEqual(self.approvals()[-1]["approvers"], ["bob"])
        self.assertEqual(self.approvals()[-1]["scope"], "values")

    def test_after_that_the_old_approver_may_not_change_it_back(self):
        self.agree("alice")
        pb("set-value", NAME, "APPROVER=bob")
        self.agree("alice")
        rc, _, err = pb("set-value", NAME, "APPROVER=alice")  # the terminal is still alice
        self.assertEqual(rc, 1)
        self.assertIn("alice may not change", err)
        self.assertIn("APPROVER=bob", self.read(self.values))
        self.owner("bob")
        self.assertEqual(pb("set-value", NAME, "APPROVER=alice")[0], 0)
        self.assertIn("agreed %s @" % NAME, self.agree("bob"))

    def test_a_hand_edit_of_the_approver_is_not_agreed_by_the_one_it_names(self):
        self.agree("alice")
        self.edit_values("APPROVER=alice", "APPROVER=bob")
        self.assertIn("bob may not agree", self.agree("bob"))
        self.assertIn("agreed %s @" % NAME, self.agree("alice"))

    def test_before_the_first_agreement_the_first_approver_is_set_by_whoever_creates_the_case(self):
        self.owner("bob")
        self.assertEqual(pb("set-value", NAME, "APPROVER=bob")[0], 0)
        self.assertIn("agreed %s @" % NAME, self.agree("bob"))

    def test_a_concept_change_is_agreed_by_the_approvers_of_the_values_now(self):
        self.agree("alice")
        self.edit_concept("prepare the host", "prepare it")
        self.assertIn("bob may not agree", self.agree("bob"))
        self.assertIn("agreed %s @" % NAME, self.agree("alice"))
        self.assertEqual(self.approvals()[-1]["approvers"], ["alice"])

    def test_the_agreement_of_both_parts_follows_the_values_approver(self):
        self.agree("alice")
        self.edit_concept("prepare the host", "prepare it")
        self.edit_values("APPROVER=alice", "APPROVER=bob")
        self.assertIn("bob may not agree", self.agree("bob"))
        self.assertIn("agreed %s @" % NAME, self.agree("alice"))

    def test_a_concept_edit_does_not_make_anyone_a_standing_approver(self):
        self.agree("alice")
        self.edit_concept("Approvers: ${APPROVER}", "Approvers: ${APPROVER}, bob")
        self.assertEqual(self.st()["pending"], ["concept"])
        self.assertIn("bob may not agree", self.agree("bob"))
        self.assertIn("agreed %s @" % NAME, self.agree("alice"))
        self.assertEqual(self.approvals()[-1]["approvers"], ["alice"])
        self.edit_values("HOST=host-b", "HOST=host-c")  # bob is in the line now, but not a standing approver
        self.assertIn("bob may not agree", self.agree("bob"))
        self.assertIn("agreed %s @" % NAME, self.agree("alice"))

    def test_a_concept_edit_may_narrow_the_standing_approvers(self):
        self.edit_concept("Approvers: ${APPROVER}", "Approvers: ${APPROVER}, alice")
        self.edit_values("APPROVER=alice", "APPROVER=bob")
        self.assertIn("agreed %s @" % NAME, self.agree("alice"))
        self.edit_concept("Approvers: ${APPROVER}, alice", "Approvers: ${APPROVER}")
        self.assertIn("agreed %s @" % NAME, self.agree("alice"))
        self.assertEqual(self.approvals()[-1]["approvers"], ["bob"])
        self.edit_values("HOST=host-b", "HOST=host-c")
        self.assertIn("alice may not agree", self.agree("alice"))

    def test_a_concept_line_that_names_nobody_standing_does_not_replace_them(self):
        self.agree("alice")
        self.edit_concept("Goal: ${APP}", "Goal: ${APPROVER} moves ${APP}")
        self.edit_concept("Approvers: ${APPROVER}", "Approvers: bob")
        self.assertEqual(self.st()["pending"], ["concept"])
        self.assertIn("agreed %s @" % NAME, self.agree("alice"))
        self.assertEqual(self.approvals()[-1]["approvers"], ["alice"])

    def test_the_bound_still_applies_after_a_concept_edit(self):
        self.agree("alice")
        self.edit_concept("prepare the host", "prepare it")
        self.agree("alice")
        rc, _, err = pb("set-value", NAME, "APPROVER=carol")
        self.assertEqual(rc, 1)
        self.assertIn("not in (alice, bob)", err)

    def test_the_approvers_of_the_record_stand_without_the_agreed_copy(self):
        self.agree("alice")
        pb("set-value", NAME, "APPROVER=bob")
        self.agree("alice")
        os.unlink(ps.path(NAME, "agreed.json"))
        self.edit_values("APPROVER=bob", "APPROVER=alice")
        self.assertIn("agreed %s @" % NAME, self.agree("bob"))

    def test_the_login_of_the_terminal_compares_without_case(self):
        self.agree("alice")
        self.owner("ALICE")
        self.assertEqual(pb("set-value", NAME, "APPROVER=bob")[0], 0)

    def test_an_unknown_terminal_cannot_change_the_approver(self):
        self.agree("alice")
        self.owner("")
        rc, _, err = pb("set-value", NAME, "APPROVER=bob")
        self.assertEqual(rc, 1)
        self.assertIn('"owner" in the "playbook" section', err)
        self.assertIn("config.json", err)
        self.assertEqual(pb("set-value", NAME, "HOST=host-c")[0], 0)  # not an approver's value

    def test_an_approver_outside_the_people_is_refused_by_set_value(self):
        self.edit_concept("Bounds: APPROVER in (alice, bob)", "Bounds: APPROVER in (alice, bob, dave)")
        rc, _, err = pb("set-value", NAME, "APPROVER=dave")
        self.assertEqual(rc, 1)
        self.assertIn("not in playbook.people", err)


class Card(World):
    def setUp(self):
        super().setUp()
        self.agree("alice")
        self.config({"playbook": {"owner": "alice"}}, user=True)

    def thread(self):
        ps.append(NAME, {"ev": "thread", "root": "t" * 26, "sha": ps.digest(NAME, ps.read(NAME)[0])})

    def test_the_card_names_what_values_changed_and_goes_to_the_approver_that_stood(self):
        pb("set-value", NAME, "APPROVER=bob")
        pb("set-value", NAME, "HOST=host-c")
        self.thread()
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        rc, _, err = pb("ask", NAME)
        self.assertEqual(rc, 0, err)
        sent = self.sent()
        card = sent.split("confirm --spec -", 1)[1]
        self.assertIn("values changed: APPROVER alice→bob", card)
        self.assertIn("HOST host-b→host-c", card)
        self.assertIn("--to alice --thread", sent)
        self.assertEqual(self.approvals()[-1]["by"], "alice")
        self.assertEqual(self.approvals()[-1]["scope"], "values")

    def test_a_press_of_the_approver_the_change_names_agrees_nothing(self):
        pb("set-value", NAME, "APPROVER=bob")
        self.thread()
        self.aimost(0, confirm_json={"id": "c1", "by": "bob"})
        rc, _, err = pb("ask", NAME)
        self.assertEqual(rc, 1)
        self.assertEqual(len(self.approvals()), 1)

    def test_show_names_the_values_that_changed(self):
        pb("set-value", NAME, "HOST=host-c")
        out = pb("show", NAME)[1]
        self.assertIn("values changed: HOST host-b→host-c", out)

    def test_a_secret_value_is_not_in_the_card_or_in_show(self):
        self.edit_concept("| 1 | prepare the host |", "| 1 | prepare the host with ${API_TOKEN} |")
        self.edit_values("APP=shop", "APP=shop\nAPI_TOKEN=s3cret-old")
        self.agree("alice")
        pb("set-value", NAME, "API_TOKEN=s3cret-new")
        out = pb("show", NAME)[1]
        self.assertNotIn("s3cret-old", out)
        self.assertIn("values changed: API_TOKEN (the value is not shown)", out)
        self.thread()
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        pb("ask", NAME)
        self.assertNotIn("s3cret-old", self.sent())
        self.assertIn("values changed: API_TOKEN (the value is not shown)", self.sent())
        self.assertIn("API_TOKEN changed", self.sent())

    def test_no_card_is_posted_while_a_changed_step_is_started(self):
        self.do("1")
        self.as_("builder")
        pb("start", NAME, "2")
        self.edit_values("HOST=host-b", "HOST=host-c")
        self.thread()
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        rc, _, err = pb("ask", NAME)
        self.assertEqual(rc, 1)
        self.assertIn("step 2 is started", err)
        self.assertNotIn("confirm --spec -", self.sent())


class Blocks(PlanWorld):
    """A block plan: a value can add or remove steps (a loop over the gateways)."""

    def setUp(self):
        super().setUp()
        from test_plan_blocks_run import CONCEPT as BLOCKS_CONCEPT, README as BLOCKS_README, VALUES as BLOCKS_VALUES
        os.environ["AIPB_AIMOST"] = "-"
        repo = os.path.join(self.tmp, "repo")
        subprocess.run(["git", "init", "-q", repo], check=True)
        self.case = os.path.join(repo, "work-plans", "runs", "20261130-1900_app-to-b")
        self.values = os.path.join(self.case, "values.env")
        self.write(os.path.join(repo, "work-plans", "app-move.md"), BLOCKS_CONCEPT)
        self.write(self.values, "# concept: work-plans/app-move.md\n" + BLOCKS_VALUES)
        self.write(os.path.join(self.case, "README.md"), BLOCKS_README)
        self.assertEqual(pb("new", "--case", self.case)[0], 0)
        cli.handle_prompt({"session_id": "h", "prompt": "/playbook agree app-to-b", "cwd": self.project})

    def test_a_value_that_adds_or_removes_steps_names_them(self):
        self.as_("builder")
        pb("start", "app-to-b", "0100-preflight")
        pb("done", "app-to-b", "0100-preflight", "--proof", "ok")
        rc, out, err = pb("set-value", "app-to-b", "GATEWAYS=gw-1 gw-2 gw-3")
        self.assertEqual(rc, 0, err)
        self.assertEqual(out.split("steps changed: ")[1].split("\n")[0], "0600-accept, 0500-gateway[gw-3]")  # accept waits for all of them
        rc, out, err = pb("set-value", "app-to-b", "GATEWAYS=gw-1")
        self.assertIn("gateway[gw-2]", out.split("steps changed:")[1])
        cli.handle_prompt({"session_id": "h", "prompt": "/playbook agree app-to-b", "cwd": self.project})
        st = cli.load("app-to-b")[3]
        self.assertTrue(st["current"])
        self.assertEqual(st["marks"]["0100-preflight"], "done")


from test_plan_shared_agree import Shared  # noqa: E402


class SharedWhole(Shared):
    """A shared playbook is agreed as one version, by the server's digest: the two parts are for the local journal."""

    def test_the_servers_digest_alone_agrees_it(self):
        state, _, _ = self.server(agreed=True)
        state["agreement"]["entries"] = []
        self.aimost(**self.routes(state))
        st = cli.load("app-to-b")[3]
        self.assertTrue(st["current"])
        self.assertNotIn("pending", st)


class Review(World):
    """What the review of bfad1ee found."""

    def secret_case(self, bound="yes"):
        if bound:
            self.edit_concept("Bounds: APPROVER in (alice, bob)", "Bounds: APPROVER in (alice, bob); API_TOKEN matches /[a-z0-9]{8}/")
        self.edit_concept("| 1 | prepare the host |", "| 1 | prepare the host with ${API_TOKEN} |")
        self.edit_values("APP=shop", "APP=shop\nAPI_TOKEN=abcd1234")

    def test_check_does_not_print_a_secret_that_breaks_its_bound(self):
        self.secret_case()
        self.edit_values("API_TOKEN=abcd1234", "API_TOKEN=sup3rs3cret-live")
        rc, out, err = pb("check", NAME)
        self.assertEqual(rc, 1)
        self.assertIn("API_TOKEN", err)
        self.assertNotIn("sup3rs3cret", out + err)

    def test_set_value_does_not_print_a_secret_that_breaks_its_bound(self):
        self.secret_case()
        rc, out, err = pb("set-value", NAME, "API_TOKEN=sup3rs3cret-live")
        self.assertEqual(rc, 1)
        self.assertIn("API_TOKEN", err)
        self.assertNotIn("sup3rs3cret", out + err)

    def test_a_refused_agreement_does_not_tell_a_secret(self):
        self.secret_case()
        self.edit_values("API_TOKEN=abcd1234", "API_TOKEN=sup3rs3cret-live")
        out = self.agree()
        self.assertIn("API_TOKEN", out)
        self.assertNotIn("sup3rs3cret", out)

    def test_a_bound_of_a_plain_value_still_shows_it(self):
        self.edit_values("APPROVER=alice", "APPROVER=carol")
        self.assertIn("APPROVER=carol", pb("check", NAME)[2])

    def test_an_unchanged_secret_is_not_printed_either(self):
        self.secret_case(bound="")
        rc, out, err = pb("set-value", NAME, "API_TOKEN=abcd1234")
        self.assertEqual(rc, 0)
        self.assertNotIn("abcd1234", out + err)

    def test_the_temp_file_is_not_in_the_folder_digest_and_goes_on_an_error(self):
        from unittest import mock
        self.agree()
        before = sorted(os.listdir(self.case))
        seen = []

        def dies(*a):
            seen.append(self.st()["current"])  # the temp file is there, the new values are not yet
            raise OSError("disk")

        with mock.patch("os.replace", side_effect=dies):
            with self.assertRaises(OSError):
                pb("set-value", NAME, "HOST=host-c")
        self.assertEqual(seen, [True])
        self.assertEqual(sorted(os.listdir(self.case)), before)
        self.assertTrue(self.st()["current"])
        self.write(self.values + ".tmp~", "half\n")  # a leftover of a killed run is not part of the agreement
        self.assertTrue(self.st()["current"])

    def test_the_mode_of_the_values_file_stays(self):
        os.chmod(self.values, 0o600)
        self.assertEqual(pb("set-value", NAME, "HOST=host-c")[0], 0)
        self.assertEqual(os.stat(self.values).st_mode & 0o777, 0o600)

    def test_restoring_the_agreed_values_says_nothing_is_pending(self):
        self.agree()
        self.edit_values("HOST=host-b", "HOST=host-c")
        rc, out, _ = pb("set-value", NAME, "HOST=host-b")
        self.assertEqual(rc, 0)
        self.assertNotIn("not agreed yet", out)
        self.assertIn("as agreed", out)

    def test_the_success_text_says_which_part_an_edit_withdraws(self):
        self.agree()
        pb("set-value", NAME, "HOST=host-c")
        out = self.agree()
        self.assertNotIn("Any edit of the plan withdraws", out)
        self.assertIn("The agreement of the concept stands", out)
        self.edit_concept("prepare the host", "prepare it")
        self.assertIn("The agreement of the values stands", self.agree())

    def test_the_card_names_the_part_it_agrees(self):
        self.agree()
        pb("set-value", NAME, "HOST=host-c")
        ps.append(NAME, {"ev": "thread", "root": "t" * 26, "sha": ps.digest(NAME, ps.read(NAME)[0])})
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        pb("ask", NAME)
        self.assertIn("agreement of the values", self.sent().split("confirm --spec -", 1)[1])


class Third(World):
    """What the third review found."""

    def thread(self):
        ps.append(NAME, {"ev": "thread", "root": "t" * 26, "sha": ps.digest(NAME, ps.read(NAME)[0])})

    def test_a_concept_and_values_edit_together_keep_the_standing_approvers(self):
        self.agree("alice")
        self.edit_concept("Approvers: ${APPROVER}", "Approvers: ${APPROVER}, bob")
        self.edit_values("HOST=host-b", "HOST=host-c")
        self.assertEqual(self.st()["pending"], ["concept", "values"])
        self.assertIn("agreed %s @" % NAME, self.agree("alice"))
        self.assertEqual(self.approvals()[-1]["approvers"], ["alice"])
        self.edit_concept("Approvers: ${APPROVER}, bob", "Approvers: ${APPROVER}")
        self.edit_values("HOST=host-c", "HOST=host-d")
        self.assertIn("bob may not agree", self.agree("bob"))

    def test_a_concept_and_values_edit_together_may_still_change_the_approver_by_value(self):
        self.agree("alice")
        self.edit_concept("prepare the host", "prepare it")
        self.edit_values("APPROVER=alice", "APPROVER=bob")
        self.assertIn("agreed %s @" % NAME, self.agree("alice"))
        self.assertEqual(self.approvals()[-1]["approvers"], ["bob"])

    def test_the_temp_file_has_the_mode_of_the_values_file_from_its_creation(self):
        from unittest import mock
        os.chmod(self.values, 0o600)
        real, seen = os.open, []

        def spy(p, flags, mode=0o777, **kw):
            seen.append((str(p), mode))
            return real(p, flags, mode, **kw)

        with mock.patch("os.open", spy):
            self.assertEqual(pb("set-value", NAME, "HOST=host-c")[0], 0)
        self.assertIn(self.values + ".tmp~", [p for p, m in seen if m == 0o600])

    def test_the_umask_does_not_cut_the_mode_of_the_temp_file(self):
        os.chmod(self.values, 0o644)
        old = os.umask(0o077)
        try:
            self.assertEqual(pb("set-value", NAME, "HOST=host-c")[0], 0)
        finally:
            os.umask(old)
        self.assertEqual(os.stat(self.values).st_mode & 0o777, 0o644)

    def test_both_parts_at_once_without_the_agreed_copy_keep_the_standing_approvers(self):
        self.agree("alice")
        os.unlink(ps.path(NAME, "agreed.json"))
        self.edit_concept("Approvers: ${APPROVER}", "Approvers: ${APPROVER}, bob")
        self.edit_values("HOST=host-b", "HOST=host-c")
        self.assertIn("agreed %s @" % NAME, self.agree("alice"))
        self.assertEqual(self.approvals()[-1]["approvers"], ["alice"])

    def test_the_temp_file_goes_on_any_interruption(self):
        from unittest import mock
        before = sorted(os.listdir(self.case))
        with mock.patch("os.replace", side_effect=KeyboardInterrupt):
            with self.assertRaises(KeyboardInterrupt):
                pb("set-value", NAME, "HOST=host-c")
        self.assertEqual(sorted(os.listdir(self.case)), before)

    def test_restored_values_are_as_agreed_even_while_the_concept_is_pending(self):
        self.agree()
        self.edit_concept("prepare the host", "prepare it")
        self.edit_values("HOST=host-b", "HOST=host-c")
        rc, out, _ = pb("set-value", NAME, "HOST=host-b")
        self.assertEqual(rc, 0)
        self.assertNotIn("not agreed yet", out)
        self.assertIn("as agreed", out)

    def test_the_first_card_says_any_edit_withdraws_the_agreement(self):
        self.thread()
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        pb("ask", NAME)
        card = self.sent().split("confirm --spec -", 1)[1]
        self.assertIn("any edit of the playbook withdraws the agreement", card)
        self.assertNotIn("only the agreement", card)

    def test_a_card_of_both_parts_after_an_agreement_is_not_a_partial_one(self):
        self.agree()
        self.edit_concept("prepare the host", "prepare it")
        self.edit_values("HOST=host-b", "HOST=host-c")
        self.thread()
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        pb("ask", NAME)
        self.assertNotIn("only the agreement", self.sent().split("confirm --spec -", 1)[1])

    def test_the_russian_card_names_the_part_in_russian(self):
        self.config({"playbook": {"lang": "ru"}}, user=True)
        self.agree()
        pb("set-value", NAME, "HOST=host-c")
        self.thread()
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        pb("ask", NAME)
        card = self.sent().split("confirm --spec -", 1)[1]
        self.assertIn("значения", card)
        self.assertNotIn("agreement of the values", card)
        self.assertNotRegex(card.split('"keeps"')[1].split('"rollback"')[0], "values|concept")


from test_plan_autorun import Autorun, CONCEPT as AUTORUN_CONCEPT, VALUES as AUTORUN_VALUES  # noqa: E402


class AutorunSecret(Autorun):
    def test_a_refused_autorun_run_never_tells_a_secret_value(self):
        self.set_concept(AUTORUN_CONCEPT.replace("; REASON any", "; REASON any; API_TOKEN matches /[a-z0-9]{8}/")
                         .replace("because ${REASON}", "because ${REASON} with ${API_TOKEN}"))
        self.agree_concept()
        case = self.case(AUTORUN_VALUES + "API_TOKEN=sup3rs3cret-live\n")
        name, err = self.drafted(case)
        self.assertIn("API_TOKEN", err)
        everything = err + self.sent() + self.read(ps.path(name, "journal.jsonl"))
        self.assertNotIn("sup3rs3cret", everything)


class Widening(World):
    """Fourth review: the standing approvers only narrow, except by an explicit choice of the value inside the agreed bound."""

    EDITS = {
        "add bob to the line": [("concept", "Approvers: ${APPROVER}", "Approvers: ${APPROVER}, bob")],
        "prose": [("concept", "prepare the host", "prepare it")],
        "host": [("values", "HOST=host-b", "HOST=host-c")],
        "line and host": [("concept", "Approvers: ${APPROVER}", "Approvers: ${APPROVER}, bob"), ("values", "HOST=host-b", "HOST=host-c")],
        "prose and host": [("concept", "prepare the host", "prepare it"), ("values", "HOST=host-b", "HOST=host-c")],
        "line, prose and host": [("concept", "Approvers: ${APPROVER}", "Approvers: ${APPROVER}, bob"),
                                 ("concept", "prepare the host", "prepare it"), ("values", "HOST=host-b", "HOST=host-c")],
    }

    def apply(self, edits):
        for what, old, new in edits:
            path = self.concept if what == "concept" else self.values
            text = self.read(path)
            if new not in text and old in text:
                self.write(path, text.replace(old, new, 1))
            elif what == "concept" and old == "prepare the host":  # prose already edited once: edit it again
                self.write(path, text.replace("prepare the host!", "prepare the host!!").replace("prepare it", "prepare it!"))
            elif what == "values":
                import re
                self.write(path, re.sub(r"HOST=\S+", "HOST=host-%d" % len(text), text))

    def pressed(self, who="alice"):
        out = self.agree(who)
        self.assertIn("agreed %s @" % NAME, out)
        return self.approvals()[-1]["approvers"]

    def test_no_combination_of_edits_adds_a_name_to_the_standing_set(self):
        for history in ("agreed", "narrowed before", "old record with a copy"):
            for label, edits in self.EDITS.items():
                with self.subTest(history=history, edits=label):
                    self.tearDown()
                    self.setUp()
                    if history == "old record with a copy":
                        self.old_record()
                        ps.keep_agreed(NAME, ps.digest(NAME, ps.read(NAME)[0]), plan_source.texts(ps.source(NAME)))
                    else:
                        self.agree("alice")
                    if history == "narrowed before":
                        self.apply(self.EDITS["add bob to the line"])
                        self.assertEqual(self.pressed(), ["alice"])
                    self.apply(edits)
                    if not self.st()["current"]:
                        self.assertEqual(self.pressed(), ["alice"])
                    self.assertEqual(self.approvals()[-1]["approvers"], ["alice"])
                    self.apply(self.EDITS["host"])  # a later change of the values alone
                    self.assertIn("bob may not agree", self.agree("bob"))

    def test_a_never_agreed_case_takes_the_approvers_its_concept_and_values_name(self):
        self.edit_concept("Approvers: ${APPROVER}", "Approvers: ${APPROVER}, bob")
        self.assertEqual(self.pressed("alice"), ["alice", "bob"])

    def test_a_narrowed_name_does_not_come_back_with_the_concept_line(self):
        self.edit_concept("Approvers: ${APPROVER}", "Approvers: ${APPROVER}, alice")
        self.edit_values("APPROVER=alice", "APPROVER=bob")
        self.assertEqual(self.pressed("alice"), ["bob", "alice"])
        self.edit_concept("Approvers: ${APPROVER}, alice", "Approvers: alice")
        self.edit_concept("Goal: ${APP}", "Goal: ${APPROVER} moves ${APP}")  # the value is still used
        self.assertEqual(self.pressed("alice"), ["alice"])
        self.edit_concept("Approvers: alice", "Approvers: ${APPROVER}, alice")  # the value still says bob
        self.assertEqual(self.pressed("alice"), ["alice"])

    def test_widening_a_bound_and_using_it_are_two_acts(self):
        self.config({"playbook": {"people": ["alice", "bob", "carol"]}}, user=True)
        self.agree("alice")
        self.edit_concept("APPROVER in (alice, bob)", "APPROVER in (alice, bob, carol)")
        self.edit_values("APPROVER=alice", "APPROVER=carol")
        out = self.agree("alice")
        self.assertIn("not in (alice, bob)", out)
        self.assertEqual(len(self.approvals()), 1)
        rc, _, err = pb("check", NAME)
        self.assertEqual(rc, 1)
        self.assertIn("APPROVER=carol is not in (alice, bob)", err)
        self.edit_values("APPROVER=carol", "APPROVER=alice")
        self.assertEqual(self.pressed("alice"), ["alice"])  # the bound is agreed on its own
        self.assertEqual(pb("set-value", NAME, "APPROVER=carol")[0], 0)  # and now it may be used
        self.assertEqual(self.pressed("alice"), ["carol"])

    def test_set_value_judges_an_approver_by_the_agreed_bound_while_the_concept_is_pending(self):
        self.config({"playbook": {"people": ["alice", "bob", "carol"]}}, user=True)
        self.agree("alice")
        self.edit_concept("APPROVER in (alice, bob)", "APPROVER in (alice, bob, carol)")
        rc, _, err = pb("set-value", NAME, "APPROVER=carol")
        self.assertEqual(rc, 1)
        self.assertIn("not in (alice, bob)", err)

    def test_nothing_to_agree_is_not_said_while_the_concept_asks(self):
        self.agree()
        self.edit_concept("prepare the host", "prepare it")
        self.edit_values("HOST=host-b", "HOST=host-c")
        rc, out, _ = pb("set-value", NAME, "HOST=host-b")
        self.assertNotIn("nothing to agree", out)
        self.assertIn("concept still asks", out)

    def test_the_descriptor_is_closed_when_fdopen_fails(self):
        from unittest import mock
        closed, ours = [], []
        real_close, real_open = os.close, os.open

        def spy_open(p, *a, **kw):
            fd = real_open(p, *a, **kw)
            if str(p).endswith(".tmp~"):
                ours.append(fd)
            return fd

        with mock.patch("os.fdopen", side_effect=MemoryError), mock.patch("os.open", spy_open), \
                mock.patch("os.close", lambda fd: (closed.append(fd), real_close(fd))):
            with self.assertRaises(MemoryError):
                pb("set-value", NAME, "HOST=host-c")
        self.assertEqual(ours, [fd for fd in closed if fd in ours])
        self.assertEqual(len(ours), 1)


class Crlf(World):
    """A CRLF checkout: what is hashed and what is kept are the same text, so the agreed copy is usable."""

    def setUp(self):
        super().setUp()
        for p in (self.concept, self.values, os.path.join(self.case, "README.md")):
            with open(p, newline="") as f:
                t = f.read()
            with open(p, "w", newline="") as f:
                f.write(t.replace("\r\n", "\n").replace("\n", "\r\n"))

    def test_the_agreed_copy_matches_after_an_agreement(self):
        self.agree()
        st = self.st()
        self.assertTrue(st["current"])
        kept = ps.agreed_copy(NAME, st["agreed"]["sha"], st["agreed"]["files"])
        self.assertIn("concept", kept)
        self.assertIn("values", kept)

    def test_show_names_the_value_that_changed(self):
        self.agree()
        self.assertEqual(pb("set-value", NAME, "HOST=host-c")[0], 0)
        self.assertIn("values changed: HOST host-b→host-c", pb("show", NAME)[1])


MISSING = ("copy present", "old record without a copy", "copy lost")


class FailClosed(World):
    """No agreed view is no reason to take a bound or a name from the edited concept."""

    def setUp(self):
        super().setUp()
        self.config({"playbook": {"people": ["alice", "bob", "carol"]}}, user=True)

    def state(self, how):
        if how == "old record without a copy":
            self.old_record("alice")
        else:
            self.agree("alice")
            if how == "copy lost":
                os.unlink(ps.path(NAME, "agreed.json"))

    def refused_to_outsider(self, who):
        out = self.agree(who)
        self.assertNotIn("agreed %s @" % NAME, out)

    def test_a_bound_widened_and_used_in_one_edit(self):
        for how in MISSING:
            with self.subTest(how=how):
                self.tearDown()
                self.setUp()
                self.state(how)
                self.edit_concept("APPROVER in (alice, bob)", "APPROVER in (alice, bob, carol)")
                self.edit_values("APPROVER=alice", "APPROVER=carol")
                self.assertEqual(pb("check", NAME)[0], 1)
                self.agree("alice")
                for rec in self.approvals():
                    self.assertNotIn("carol", rec.get("approvers") or [])
                self.refused_to_outsider("carol")

    def test_set_value_of_an_approver_by_someone_who_does_not_stand(self):
        for how in MISSING:
            with self.subTest(how=how):
                self.tearDown()
                self.setUp()
                self.state(how)
                self.edit_concept("prepare the host", "prepare it")  # the concept is pending
                self.owner("bob")
                rc, _, err = pb("set-value", NAME, "APPROVER=bob")
                self.assertEqual(rc, 1, err)
                self.assertIn("APPROVER=alice", self.read(self.values))
                self.refused_to_outsider("bob")

    def test_the_approver_placeholder_removed_from_the_line(self):
        for how in MISSING:
            with self.subTest(how=how):
                self.tearDown()
                self.setUp()
                self.state(how)
                self.edit_concept("Approvers: ${APPROVER}", "Approvers: alice")
                self.edit_concept("Goal: ${APP}", "Goal: ${APPROVER} moves ${APP}")
                self.owner("bob")
                rc, _, err = pb("set-value", NAME, "APPROVER=bob")
                self.assertEqual(rc, 1, err)
                self.assertIn("APPROVER=alice", self.read(self.values))
                self.refused_to_outsider("bob")

    def test_a_missing_copy_says_so(self):
        self.state("copy lost")
        self.edit_concept("APPROVER in (alice, bob)", "APPROVER in (alice, bob, carol)")
        self.edit_values("APPROVER=alice", "APPROVER=carol")
        self.assertIn("agreed copy", pb("check", NAME)[2])

    def test_a_missing_copy_does_not_stop_a_values_change_inside_the_standing_set(self):
        self.state("copy lost")
        self.assertEqual(pb("set-value", NAME, "HOST=host-c")[0], 0)
        self.assertIn("agreed %s @" % NAME, self.agree("alice"))

    def test_no_name_comes_in_from_the_edited_concept_without_an_agreed_view(self):
        from aipb import plan_values
        self.state("copy lost")
        self.edit_concept("prepare the host", "prepare it")
        self.edit_values("APPROVER=alice", "APPROVER=carol")
        st = self.st()
        self.assertEqual(plan_values.approver_value_names(NAME, st, ps.source(NAME)), [])
        self.edit_concept("prepare it", "prepare the host")  # the concept is the agreed one again: its names count
        self.assertEqual(plan_values.approver_value_names(NAME, self.st(), ps.source(NAME)), ["carol"])


class CrlfAttacks(FailClosed):
    """The same table on a CRLF checkout."""

    def setUp(self):
        super().setUp()
        for p in (self.concept, self.values, os.path.join(self.case, "README.md")):
            with open(p, newline="") as f:
                t = f.read()
            with open(p, "w", newline="") as f:
                f.write(t.replace("\r\n", "\n").replace("\n", "\r\n"))


class Legacy(World):
    """An agreement recorded before approvers were kept, with no agreed copy: the standing set is the one known person who
    agreed it, else nobody can be told — never what the edited files say."""

    ATTACKS = {
        "bound widened and used": [("concept", "APPROVER in (alice, bob)", "APPROVER in (alice, bob, carol)"),
                                   ("values", "APPROVER=alice", "APPROVER=carol")],
        "values hand-edited to bob": [("values", "APPROVER=alice", "APPROVER=bob")],
        "line adds bob": [("concept", "Approvers: ${APPROVER}", "Approvers: ${APPROVER}, bob")],
        "placeholder removed": [("concept", "Approvers: ${APPROVER}", "Approvers: alice"),
                                ("concept", "Goal: ${APP}", "Goal: ${APPROVER} moves ${APP}"),
                                ("values", "APPROVER=alice", "APPROVER=bob")],
    }

    def setUp(self):
        super().setUp()
        self.config({"playbook": {"people": ["alice", "bob", "carol"]}}, user=True)

    def attack(self, edits):
        for what, old, new in edits:
            (self.edit_concept if what == "concept" else self.edit_values)(old, new)

    def test_the_known_agreer_stands_alone_and_an_outsider_never_approves(self):
        for label, edits in self.ATTACKS.items():
            with self.subTest(attack=label):
                self.tearDown()
                self.setUp()
                self.old_record("alice")
                self.attack(edits)
                for outsider in ("bob", "carol"):
                    self.assertNotIn("agreed %s @" % NAME, self.agree(outsider))
                self.agree("alice")
                for rec in self.approvals()[1:]:  # the standing agreer may choose bob inside the bound; nobody else comes in
                    self.assertEqual(rec.get("approvers"), ["bob"] if label == "values hand-edited to bob" else ["alice"])

    def test_an_unknown_agreer_leaves_nobody_standing_and_the_press_is_refused(self):
        for label, edits in self.ATTACKS.items():
            with self.subTest(attack=label):
                self.tearDown()
                self.setUp()
                self.old_record("the person")
                self.attack(edits)
                for who in ("alice", "bob", "carol"):
                    out = self.agree(who)
                    self.assertNotIn("agreed %s @" % NAME, out)
                self.assertEqual(len(self.approvals()), 1)
                self.assertIn("cannot be told", pb("check", NAME)[2])

    def test_set_value_is_refused_when_nobody_can_be_told_to_stand(self):
        self.old_record("the person")
        rc, _, err = pb("set-value", NAME, "HOST=host-c")
        self.assertEqual(rc, 1)
        self.assertIn("cannot be told", err)

    def test_the_legitimate_legacy_flow_still_works(self):
        self.old_record("alice")
        self.edit_values("HOST=host-b", "HOST=host-c")
        self.assertIn("agreed %s @" % NAME, self.agree("alice"))
        self.assertEqual(self.approvals()[-1]["approvers"], ["alice"])

    def test_the_agreed_copy_beats_the_known_agreer(self):
        self.old_record("alice")
        ps.keep_agreed(NAME, ps.digest(NAME, ps.read(NAME)[0]), plan_source.texts(ps.source(NAME)))
        self.edit_values("APPROVER=alice", "APPROVER=bob")
        self.assertIn("bob may not agree", self.agree("bob"))

    def test_several_newcomers_are_told_in_the_plural(self):
        from aipb import plan_values
        self.old_record("alice")
        self.edit_concept("APPROVER in (alice, bob)", "APPROVER in (alice, bob, carol)")
        self.edit_values("APPROVER=alice", "APPROVER=bob, carol")
        err = pb("check", NAME)[2]
        self.assertIn("are not standing approvers", err)

    def test_a_path_with_a_nul_does_not_crash_texts_or_files(self):
        src = {"concept": "a\0b", "values": "c\0d", "case": ""}
        self.assertEqual(plan_source.texts(src), {})
        self.assertEqual(set(plan_source.files(src).values()), {None})

    def test_a_login_outside_the_people_may_set_the_first_approver_before_any_agreement(self):
        self.owner("dave")
        self.assertEqual(pb("set-value", NAME, "APPROVER=bob")[0], 0)

    def test_the_agreed_copy_names_more_than_the_known_agreer(self):
        self.edit_values("APPROVER=alice", "APPROVER=alice, bob")
        self.old_record("alice")
        ps.keep_agreed(NAME, ps.digest(NAME, ps.read(NAME)[0]), plan_source.texts(ps.source(NAME)))
        self.edit_values("HOST=host-b", "HOST=host-c")
        self.assertIn("agreed %s @" % NAME, self.agree("bob"))

    def test_nobody_can_be_told_means_no_press_matches(self):
        self.old_record("the person")
        self.edit_values("HOST=host-b", "HOST=host-c")
        text, plan, sha, st = cli.load(NAME)
        view = cli.agree_view(NAME, plan, st)
        who, why = cli.agreer({"playbook": {"people": ["alice"]}}, view, "alice", "terminal")
        self.assertEqual(who, "")
        self.assertTrue(why)
