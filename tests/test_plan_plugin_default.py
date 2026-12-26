"""D80 — a run lives in the plugin: a template (a concept with no values) is shared once; `new --from` and a local run say where the
plugin path is. The server side is `mattermost-plugin/server/template_test.go`."""

import base64
import json
import os
import subprocess

from aipb import plan_share, plan_source
from aipb import plan_store as ps
from test_plan import PlanWorld, pb
from test_plan_blocks_run import CONCEPT, README, VALUES

CREATED = {"stdout": json.dumps({"playbook": "move", "version": 1, "created": True, "page": "/plug/ai-playbooks/move"})}
SERVER = {"routes": {"GET /plugins/ai-playbooks/api/v1/playbooks/move/agreement": {"stdout": json.dumps(
    {"agreed": False, "digest": "d" * 64, "latest": 1})}}}


class PluginDefault(PlanWorld):
    def setUp(self):
        super().setUp()
        self.repo = os.path.join(self.tmp, "repo")
        subprocess.run(["git", "init", "-q", self.repo], check=True)
        self.dir = os.path.join(self.repo, "work-plans", "move")
        self.concept = os.path.join(self.dir, "playbook.md")
        self.write(self.concept, CONCEPT)
        self.case = os.path.join(self.dir, "runs", "20261201-1000_move-a")
        self.write(os.path.join(self.case, "values.env"), "# concept: work-plans/move/playbook.md\n" + VALUES)
        self.write(os.path.join(self.case, "README.md"), README)

    def mark_shared(self, name="move"):
        os.makedirs(ps.path(name), exist_ok=True)
        with open(ps.path(name, plan_share.MARKER), "w") as f:
            json.dump({"plugin": "ai-playbooks", "version": 1, "page": "/plug/ai-playbooks/" + name}, f)


class Template(PluginDefault):
    def test_a_concept_with_no_values_is_a_template_that_shares_the_concept_as_written(self):
        rc, _, err = pb("new", "move", "--concept", self.concept)
        self.assertEqual(rc, 0, err)
        body, why = plan_share.payload("move")
        self.assertIsNotNone(body, why)
        self.assertEqual([f["key"] for f in body["files"]], ["concept"])
        self.assertIn("${OLD}", body["text"])
        concept = base64.b64decode(body["files"][0]["data"]).decode()
        self.assertEqual(body["text"], plan_source.assemble_splice(concept, {})[0])
        self.assertNotIn("when:", "".join(f["key"] for f in body["files"]))

    def test_an_empty_values_file_makes_the_same_template(self):
        empty = os.path.join(self.repo, "runs", "values.env")
        self.write(empty, "# nothing yet\n")
        rc, _, err = pb("new", "move", "--concept", self.concept, "--values", empty)
        self.assertEqual(rc, 0, err)
        body, why = plan_share.payload("move")
        self.assertIsNotNone(body, why)
        self.assertEqual([f["key"] for f in body["files"]], ["concept"])

    def test_a_share_sends_no_values_and_the_marker_is_written(self):
        pb("new", "move", "--concept", self.concept)
        self.aimost(api=CREATED)
        rc, out, err = pb("share", "move")
        self.assertEqual(rc, 0, err)
        sent = json.loads(self.api_calls()[0]["body"])
        self.assertEqual([f["key"] for f in sent["files"]], ["concept"])
        self.assertIn("${NEW}", sent["text"])
        self.assertIsNotNone(plan_share.marker("move"))

    def test_check_and_show_read_a_template_without_a_traceback(self):
        pb("new", "move", "--concept", self.concept)
        rc, out, err = pb("show", "move")
        self.assertNotIn("Traceback", out + err)
        self.assertIn("${OLD}", out + err)
        rc, out, err = pb("check", "move")
        self.assertNotIn("Traceback", out + err)

    def test_a_concept_with_values_stays_a_pair(self):
        values = os.path.join(self.dir, "values.env")
        self.write(values, VALUES)
        pb("new", "move", "--concept", self.concept, "--values", values)
        body, why = plan_share.payload("move")
        self.assertEqual([f["key"] for f in body["files"]], ["concept", "values"])
        self.assertNotIn("${OLD}", body["text"])


class FromFile(PluginDefault):
    def test_new_from_a_file_with_includes_names_the_concept_way(self):
        frag = os.path.join(self.dir, "frag.md")
        self.write(frag, "# the fragment\n")
        src = os.path.join(self.dir, "with-include.md")
        self.write(src, CONCEPT + "\n# include: frag.md\n")
        rc, _, err = pb("new", "other", "--from", src)
        self.assertEqual(rc, 2)
        self.assertIn("has `# include:` lines", err)
        self.assertIn("aipb playbook new other --concept", err)
        self.assertIsNone(ps.read("other")[0])

    def test_new_from_a_plain_file_still_works(self):
        src = os.path.join(self.dir, "plain.md")
        self.write(src, ps.read("delivery")[0])
        self.assertEqual(pb("new", "plain", "--from", src)[0], 0)


class LocalRun(PluginDefault):
    def test_a_run_of_a_shared_playbook_is_not_made_locally_without_local(self):
        self.mark_shared()
        self.aimost(api=SERVER)
        rc, out, err = pb("new", "--run", self.case)
        self.assertEqual(rc, 1, out + err)
        self.assertIn("playbook move is in the plugin", err)
        self.assertIn("aipb playbook run move", err)
        self.assertIn('`--local "<why>"`', err)
        self.assertIsNone(ps.source("move-a"))

    def test_local_with_a_reason_makes_the_run_and_the_reason_is_the_first_journal_line(self):
        self.mark_shared()
        self.aimost(api=SERVER)
        rc, out, err = pb("new", "--run", self.case, "--local", "the plugin is being upgraded")
        self.assertEqual(rc, 0, out + err)
        first = ps.journal("move-a")[0]
        self.assertEqual((first["ev"], first["why"]), ("local", "the plugin is being upgraded"))

    def test_a_playbook_never_shared_works_locally_and_says_why_the_plugin_was_not_taken(self):
        rc, out, err = pb("new", "--run", self.case)
        self.assertEqual(rc, 0, out + err)
        self.assertIn("runs live in the plugin by default", err)
        self.assertIn("never shared", err)

    def test_an_unreachable_plugin_works_locally_and_says_so(self):
        self.mark_shared()
        self.aimost(api={"rc": 1, "stderr": "no route to the server"})
        rc, out, err = pb("new", "--run", self.case)
        self.assertEqual(rc, 0, out + err)
        self.assertIn("runs live in the plugin by default", err)
        self.assertIn("cannot be asked", err)

    def test_case_is_refused_for_a_shared_playbook_without_local(self):
        self.mark_shared()
        self.aimost(api=SERVER)
        folder = os.path.join(self.dir, "runs", "new-one")
        rc, out, err = pb("case", folder, "--concept", self.concept, "OLD=a", "NEW=b", "GATEWAYS=g1 g2")
        self.assertEqual(rc, 1, out + err)
        self.assertIn("playbook move is in the plugin", err)
        self.assertFalse(os.path.exists(folder))
        rc, out, err = pb("case", folder, "--concept", self.concept, "OLD=a", "NEW=b", "GATEWAYS=g1 g2", "--local", "offline")
        self.assertEqual(rc, 0, out + err)
        self.assertIn("offline", self.read(os.path.join(folder, "README.md")))
