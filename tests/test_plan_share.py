"""`aipb playbook share` (playbook-mattermost, stage 1): the plan and its files go to the plugin through `aimost api`,
the shared marker is written only after the server said yes, a failed call changes nothing."""

import base64
import hashlib
import json
import os
import subprocess

from aipb import plan_share, plan_source
from aipb import plan_store as ps
from test_plan import PlanWorld, pb
from test_plan_blocks_run import CONCEPT, README, VALUES

CREATED = {"stdout": json.dumps({"playbook": "app-to-b", "version": 1, "created": True, "page": "/plug/ai-playbooks/app-to-b"})}
SCRIPT = "#!/bin/sh\necho move\n"


class Share(PlanWorld):
    def setUp(self):
        super().setUp()
        self.repo = os.path.join(self.tmp, "repo")
        subprocess.run(["git", "init", "-q", self.repo], check=True)
        self.dir = os.path.join(self.repo, "work-plans", "move")
        self.script = os.path.join(self.dir, "scripts", "move.sh")
        self.write(os.path.join(self.dir, "plan.md"), CONCEPT)
        self.write(self.script, SCRIPT)
        self.case = os.path.join(self.dir, "runs", "20261130-1900_app-to-b")
        self.write(os.path.join(self.case, "values.env"), "# concept: work-plans/move/plan.md\n" + VALUES)
        self.write(os.path.join(self.case, "README.md"), README)
        self.assertEqual(pb("new", "--case", self.case)[0], 0)
        self.marker = ps.path("app-to-b", "shared.json")

    def folder(self):
        d = ps.path("app-to-b")
        return sorted((n, self.read(os.path.join(d, n))) for n in os.listdir(d) if n != ".lock")

    def test_the_text_the_structure_and_every_file_go_by_content(self):
        self.aimost(api=CREATED)
        rc, out, err = pb("share", "app-to-b")
        self.assertEqual(rc, 0, err)
        (call,) = self.api_calls()
        self.assertEqual(call["args"][:3], ["api", "POST", "/plugins/ai-playbooks/api/v1/playbooks/app-to-b/versions"])
        body = json.loads(call["body"])
        self.assertEqual(body["text"], ps.read("app-to-b")[0])
        self.assertTrue(json.loads(body["structure"])["steps"])
        files = {f["key"]: f for f in body["files"]}
        self.assertEqual(sorted(files), sorted(plan_source.keys(ps.source("app-to-b"))))
        s = files["concept-file:scripts/move.sh"]
        self.assertEqual(base64.b64decode(s["data"]).decode(), SCRIPT)
        self.assertEqual(s["sha256"], hashlib.sha256(SCRIPT.encode()).hexdigest())
        self.assertEqual(s["path"], "scripts/move.sh")
        self.assertFalse(s["exec"])
        # a file outside the case folder goes by its path from the repository root, never an absolute one
        self.assertEqual(files["concept"]["path"], "work-plans/move/plan.md")
        self.assertEqual(files["values"]["path"], "work-plans/move/runs/20261130-1900_app-to-b/values.env")
        self.assertFalse(any(os.path.isabs(f["path"]) for f in body["files"]))

    def test_the_text_sent_is_the_one_the_server_builds_from_the_files_sent(self):
        body, why = plan_share.payload("app-to-b")
        self.assertIsNotNone(body, why)
        by_key = {f["key"]: base64.b64decode(f["data"]).decode() for f in body["files"]}
        incl = {f["path"]: by_key[f["key"]] for f in body["files"] if f["key"].startswith("include:")}
        text, problems = plan_source.assemble(by_key["concept"], by_key["values"], incl, "app-to-b")
        self.assertEqual((body["text"], problems), (text, []))

    def test_a_crlf_checkout_sends_the_text_of_the_bytes_it_sends(self):
        for p in (os.path.join(self.dir, "plan.md"), self.case + "/values.env"):
            self.write(p, self.read(p).replace("\n", "\r\n"))
        body, why = plan_share.payload("app-to-b")
        self.assertIsNotNone(body, why)
        self.assertNotIn("\r", body["text"])
        files = {f["key"]: base64.b64decode(f["data"]).decode() for f in body["files"]}
        self.assertNotIn("\r", files["concept"])
        self.assertEqual(body["text"], plan_source.assemble(files["concept"], files["values"], {}, "app-to-b")[0])

    def test_a_playbook_of_only_plan_md_shares_the_plan_as_its_own_key(self):
        self.aimost(api=CREATED)
        rc, _, err = pb("share", "delivery")
        self.assertEqual(rc, 0, err)
        body = json.loads(self.api_calls()[0]["body"])
        (f,) = body["files"]
        self.assertEqual((f["key"], f["path"], f["exec"]), ("plan", "plan.md", False))
        self.assertEqual(base64.b64decode(f["data"]).decode(), body["text"])
        self.assertEqual(f["sha256"], hashlib.sha256(body["text"].encode()).hexdigest())
        self.assertEqual(plan_source.digest_of_entries([{k: f[k] for k in ("key", "path", "exec", "sha256")}]), ps.digest("delivery", body["text"]))

    def test_a_plain_plan_with_crlf_sends_the_text_of_the_bytes_it_digests(self):
        ps.write("crlf-plan", ps.read("delivery")[0].replace("\n", "\r\n"))
        body, why = plan_share.payload("crlf-plan")
        self.assertIsNotNone(body, why)
        (f,) = body["files"]
        self.assertNotIn("\r", body["text"])
        self.assertEqual(base64.b64decode(f["data"]).decode(), body["text"])
        self.assertEqual(plan_source.digest_of_entries([{k: f[k] for k in ("key", "path", "exec", "sha256")}]),
                         ps.digest("crlf-plan", ps.read("crlf-plan")[0]))

    def test_an_include_the_server_could_not_find_is_refused_before_any_call(self):
        # named by an absolute path, the include is found here but the server looks it up by its path from the repository root
        frag = os.path.join(self.repo, "shared", "frag.md")
        self.write(frag, "# the fragment\n")
        self.write(os.path.join(self.dir, "plan.md"), CONCEPT + "# include: " + frag + "\n")
        self.aimost(api=CREATED)
        rc, _, err = pb("share", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("the server would build another text", err)
        self.assertEqual(self.api_calls(), [])

    def test_the_executable_bit_travels(self):
        os.chmod(self.script, 0o755)
        self.aimost(api=CREATED)
        pb("share", "app-to-b")
        files = {f["key"]: f for f in json.loads(self.api_calls()[0]["body"])["files"]}
        self.assertTrue(files["concept-file:scripts/move.sh"]["exec"])

    def test_the_marker_and_the_page_link_after_the_server_said_yes(self):
        self.aimost(api=CREATED)
        rc, out, err = pb("share", "app-to-b")
        self.assertEqual(rc, 0, err)
        m = json.loads(self.read(self.marker))
        self.assertEqual((m["plugin"], m["version"], m["page"]), ("ai-playbooks", 1, "/plug/ai-playbooks/app-to-b"))
        self.assertEqual(m["text_sha"], hashlib.sha256(ps.read("app-to-b")[0].encode()).hexdigest())
        self.assertIn("/plug/ai-playbooks/app-to-b", out)
        self.assertIn("version 1 (new)", out)

    def test_the_same_content_again_says_there_is_no_change(self):
        self.aimost(api={"stdout": json.dumps({"version": 3, "created": False, "page": "/plug/ai-playbooks/app-to-b"})})
        rc, out, _ = pb("share", "app-to-b")
        self.assertEqual(rc, 0)
        self.assertIn("version 3 (no change since the last share)", out)
        self.assertEqual(json.loads(self.read(self.marker))["version"], 3)

    def test_a_refused_share_marks_nothing(self):
        before = self.folder()
        self.aimost(api={"rc": 1, "stdout": '{"error": "unknown account"}', "stderr": "HTTP 403"})
        rc, out, err = pb("share", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("was not shared", err)
        self.assertIn("the server refused (HTTP 403): unknown account", err)
        self.assertFalse(os.path.exists(self.marker))
        self.assertEqual(self.folder(), before)

    def test_an_unreachable_server_is_an_error_and_marks_nothing(self):
        self.aimost(api={"rc": 2, "stderr": "no answer within 20 s"})
        rc, _, err = pb("share", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("unreachable", err)
        self.assertFalse(os.path.exists(self.marker))

    def test_a_plugin_ai_most_does_not_allow_is_said_plainly(self):
        self.aimost(api={"rc": 3, "stderr": "plugin ai-playbooks is not in api-plugins"})
        rc, _, err = pb("share", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("api-plugins", err)
        self.assertFalse(os.path.exists(self.marker))

    def test_an_ai_most_without_the_call_exits_non_zero_in_one_line_and_changes_no_file(self):
        subprocess.run(["git", "-C", self.repo, "add", "."], check=True)  # nothing untracked: no note
        before = self.folder()
        self.aimost()
        rc, out, err = pb("share", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("the shared mode needs a newer ai-most", err)
        self.assertEqual(len(err.strip().splitlines()), 1)
        self.assertEqual(self.folder(), before)
        self.assertFalse(os.path.exists(self.marker))

    def test_no_ai_most_at_all_is_an_error(self):
        os.environ["AIPB_AIMOST"] = "-"
        rc, _, err = pb("share", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("needs ai-most", err)
        self.assertFalse(os.path.exists(self.marker))

    def test_an_answer_that_is_not_a_version_marks_nothing(self):
        for out in ("", "not json", '{"created": true}', '{"version": "1"}'):
            self.aimost(api={"stdout": out})
            rc, _, err = pb("share", "app-to-b")
            self.assertEqual(rc, 1, out)
            self.assertFalse(os.path.exists(self.marker), out)

    def test_a_file_outside_any_repository_is_refused_before_any_call(self):
        out = os.path.join(self.tmp, "outside")
        self.write(os.path.join(out, "c.md"), CONCEPT)
        self.write(os.path.join(out, "v.env"), VALUES)
        self.assertEqual(pb("new", "loose", "--concept", os.path.join(out, "c.md"), "--values", os.path.join(out, "v.env"))[0], 0)
        self.aimost(api=CREATED)
        rc, _, err = pb("share", "loose")
        self.assertEqual(rc, 1)
        self.assertIn("outside any git repository", err)
        self.assertEqual(self.api_calls(), [])

    def test_a_missing_file_is_refused_before_any_call(self):
        self.aimost(api=CREATED)
        os.remove(os.path.join(self.case, "README.md"))
        rc, _, err = pb("share", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("README", err)
        self.assertEqual(self.api_calls(), [])

    def test_more_files_than_the_limit_are_refused_before_any_call(self):
        self.aimost(api=CREATED)
        old = plan_source.MAX_FILES
        plan_source.MAX_FILES = 2
        try:
            rc, _, err = pb("share", "app-to-b")
        finally:
            plan_source.MAX_FILES = old
        self.assertEqual(rc, 1)
        self.assertIn("at most 2", err)
        self.assertEqual(self.api_calls(), [])

    def test_more_bytes_than_the_limit_are_refused_before_any_call(self):
        os.remove(self.script)  # no folder file: the concept and the values alone are over the limit
        self.aimost(api=CREATED)
        old = plan_source.MAX_BYTES
        plan_source.MAX_BYTES = 10
        try:
            rc, _, err = pb("share", "app-to-b")
        finally:
            plan_source.MAX_BYTES = old
        self.assertEqual(rc, 1)
        self.assertIn("at most 10", err)
        self.assertEqual(self.api_calls(), [])

    def test_a_playbook_that_does_not_exist_or_has_a_bad_name(self):
        self.aimost(api=CREATED)
        self.assertEqual(pb("share", "nope")[0], 1)
        self.assertEqual(pb("share", "../evil")[0], 2)
        self.assertEqual(pb("share")[0], 2)
        self.assertEqual(pb("share", "delivery", "extra")[0], 2)
        self.assertEqual(self.api_calls(), [])

    def test_a_local_playbook_never_contacts_the_server(self):
        self.aimost(api=CREATED)
        for cmd in (("show", "delivery"), ("check", "delivery"), ("verify", "delivery"), ("ls",)):
            pb(*cmd)
        self.assertEqual(self.api_calls(), [])

    def test_a_playbook_that_does_not_parse_is_refused_before_any_call(self):
        ps.write("broken", "no plan here\n")
        self.aimost(api=CREATED)
        rc, _, err = pb("share", "broken")
        self.assertEqual(rc, 1)
        self.assertIn("does not parse", err)
        self.assertEqual(self.api_calls(), [])

    def test_a_file_that_vanishes_after_the_plan_was_read_is_refused(self):
        self.aimost(api=CREATED)
        real = plan_source.snapshot

        def vanishing(src):
            blobs, xbits = real(src)
            blobs["concept"] = None
            return blobs, xbits
        plan_source.snapshot = vanishing
        try:
            rc, _, err = pb("share", "app-to-b")
        finally:
            plan_source.snapshot = real
        self.assertEqual(rc, 1)
        self.assertIn("missing or unreadable", err)
        self.assertEqual(self.api_calls(), [])

    def test_a_symlink_to_a_file_outside_the_repository_is_never_sent(self):
        secret = os.path.join(self.tmp, "outside-secret")
        self.write(secret, "TOKEN=abc\n")
        os.symlink(secret, os.path.join(self.dir, "scripts", "link.sh"))
        self.aimost(api=CREATED)
        rc, _, err = pb("share", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("symlink", err)
        self.assertEqual(self.api_calls(), [])
        self.assertFalse(os.path.exists(self.marker))

    def test_a_symlinked_concept_is_never_followed(self):
        real = os.path.join(self.tmp, "real-concept.md")
        os.rename(os.path.join(self.dir, "plan.md"), real)
        os.symlink(real, os.path.join(self.dir, "plan.md"))
        self.aimost(api=CREATED)
        rc, _, err = pb("share", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("symlink", err)
        self.assertEqual(self.api_calls(), [])

    def test_a_file_that_git_ignores_is_not_sent(self):
        self.write(os.path.join(self.repo, ".gitignore"), "*.secret\n")
        self.write(os.path.join(self.dir, "scripts", "db.secret"), "password\n")
        self.aimost(api=CREATED)
        rc, _, err = pb("share", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("git ignores", err)
        self.assertIn("db.secret", err)
        self.assertEqual(self.api_calls(), [])
        self.assertFalse(os.path.exists(self.marker))

    def test_the_untracked_files_are_named_before_the_upload(self):
        self.aimost(api={"rc": 2, "stderr": "no answer"})  # the call fails: the note must already be out
        rc, _, err = pb("share", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertLess(err.index("not tracked by git go to the server"), err.index("was not shared"))

    def test_the_old_title_line_is_named_as_a_warning_and_the_share_goes_on(self):
        self.aimost(api=CREATED)
        rc, _, err = pb("share", "app-to-b")
        self.assertEqual(rc, 0)
        self.assertNotIn("the old `# Plan:`", err)
        self.write(os.path.join(self.dir, "plan.md"), CONCEPT.replace("# Playbook: ", "# Plan: ", 1))
        rc, _, err = pb("share", "app-to-b")
        self.assertEqual(rc, 0)
        self.assertIn("WARNING: the title line is the old `# Plan:`", err)

    def test_a_file_not_tracked_yet_is_sent_and_named(self):
        self.aimost(api=CREATED)
        rc, _, err = pb("share", "app-to-b")
        self.assertEqual(rc, 0)
        self.assertIn("not tracked by git go to the server", err)
        self.assertIn("concept-file:scripts/move.sh", err)
        subprocess.run(["git", "-C", self.repo, "add", "."], check=True)
        rc, _, err = pb("share", "app-to-b")
        self.assertEqual(rc, 0)
        self.assertNotIn("not tracked", err)

    def test_a_playbook_that_check_would_refuse_is_not_shared(self):
        self.write(os.path.join(self.case, "values.env"), "# concept: work-plans/move/plan.md\n" + VALUES.replace("OLD=host-a", ""))
        self.aimost(api=CREATED)
        rc, _, err = pb("share", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertEqual(self.api_calls(), [])

    def test_a_path_through_a_symlinked_directory_is_still_in_its_repository(self):
        link = os.path.join(self.tmp, "repo-link")
        os.symlink(self.repo, link)
        self.assertEqual(plan_source.repo_path(os.path.join(link, "work-plans", "move", "plan.md")), "work-plans/move/plan.md")
