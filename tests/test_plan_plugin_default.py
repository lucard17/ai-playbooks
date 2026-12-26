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
    {"agreed": False, "digest": "d" * 64, "latest": 1})}, "GET /plugins/ai-playbooks/api/v1/playbooks/move/standing": {"stdout": json.dumps(
    {"status": "none", "digest": "CONCEPT-DIGEST", "has_block": False})}}}


def server_of(concept):
    """The plugin's answers for a playbook `move` whose concept is the given file."""
    text = json.dumps(SERVER).replace("CONCEPT-DIGEST", plan_source.concept_digest(concept))
    return json.loads(text)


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
        self.aimost(api={"rc": 1, "stdout": json.dumps({"error": "not found"})})  # the plugin answers: it has no such playbook
        rc, out, err = pb("new", "--run", self.case)
        self.assertEqual(rc, 0, out + err)
        self.assertIn("runs live in the plugin by default", err)
        self.assertIn("never shared", err)

    def test_an_unreachable_plugin_works_locally_and_says_so(self):
        self.mark_shared()
        self.aimost(api={"rc": 4, "stderr": "no route to the server"})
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
        rc, out, err = pb("case", folder, "--concept", self.concept, "OLD=a", "NEW=b", "GATEWAYS=g1 g2", "--local", "offline for a test")
        self.assertEqual(rc, 0, out + err)
        self.assertIn("offline for a test", self.read(os.path.join(folder, "README.md")))


ACTORS = {n: {"inbox": True, "wakes_closed": True} for n in ("builder", "ai-most", "devops", "ops")}


class TemplateLocal(PluginDefault):
    def setUp(self):
        super().setUp()
        pb("new", "move", "--concept", self.concept)

    def test_every_local_act_by_name_of_a_template_is_refused(self):
        for args in (("start", "move", "0100-preflight"), ("done", "move", "0100-preflight", "--proof", "x"),
                     ("fail", "move", "0100-preflight", "--why", "x"), ("take", "move", "0100-preflight", "--why", "x"),
                     ("stop", "move", "0100-preflight", "--why", "x"), ("wait", "move", "0100-preflight", "--why", "x"),
                     ("skip", "move", "0100-preflight", "--why", "x"), ("decide", "move", "0200-carried", "yes", "--proof", "x"),
                     ("ask", "move", "0100-preflight")):
            for shared in (False, True):
                if shared:
                    self.mark_shared()
                rc, out, err = pb(*args)
                self.assertEqual(rc, 1, (args, shared, out, err))
                self.assertIn("playbook move is a template: its runs live in the plugin (`aipb playbook run move NAME=… --thread <post>` or Start on its page)", err)
        self.assertEqual([r for r in ps.journal("move") if r.get("ev") in ("start", "done")], [])

    def test_check_of_a_template_lists_its_placeholders_and_finds_no_unexpanded_value(self):
        self.aimost(known=ACTORS)
        rc, out, err = pb("check", "move")
        self.assertNotIn("unexpanded", err)
        self.assertIn("template: every run brings values for GATEWAYS, NEW, OLD", out)
        self.assertEqual(rc, 0, err)


class Gate(PluginDefault):
    def test_the_reason_of_a_local_run_has_at_least_ten_characters(self):
        rc, out, err = pb("new", "--run", self.case, "--local", "short")
        self.assertEqual(rc, 2, out + err)
        self.assertIn("at least 10 characters", err)

    def test_the_plugin_is_asked_by_name_when_no_marker_is_here(self):
        # nothing is shared from this machine, but the plugin holds a playbook of the concept's name and of this very concept
        self.aimost(api=server_of(self.concept))
        rc, out, err = pb("new", "--run", self.case)
        self.assertEqual(rc, 1, out + err)
        self.assertIn("playbook move is in the plugin", err)

    def test_a_separate_playbook_of_the_same_concept_is_not_a_run(self):
        other = os.path.join(self.repo, "copies", "elsewhere", "playbook.md")
        self.write(other, CONCEPT)
        pb("new", "move", "--concept", self.concept)
        self.mark_shared()
        self.assertEqual(pb("new", "twin", "--concept", other)[0], 0)

    def test_a_run_folder_of_a_twin_concept_is_refused_without_local(self):
        twin = os.path.join(self.repo, "copies", "elsewhere", "playbook.md")
        self.write(twin, CONCEPT)
        pb("new", "move", "--concept", self.concept)
        self.mark_shared()
        case = os.path.join(self.repo, "copies", "elsewhere", "runs", "20261201-1100_twin-run")
        self.write(os.path.join(case, "values.env"), "# concept: copies/elsewhere/playbook.md\n" + VALUES)
        self.write(os.path.join(case, "README.md"), README)
        rc, out, err = pb("new", "--run", case)
        self.assertEqual(rc, 1, out + err)
        self.assertIn("same concept as playbook move", err)

    def test_the_reason_of_a_local_run_is_told_in_the_playbooks_thread(self):
        self.mark_shared()
        ps.append("move", {"ev": "thread", "root": "r" * 26})
        self.aimost(api=SERVER)
        rc, out, err = pb("new", "--run", self.case, "--local", "the plugin is being upgraded")
        self.assertEqual(rc, 0, out + err)
        self.assertIn("the plugin is being upgraded", self.sent())

    def test_conditions_are_not_for_a_local_run(self):
        rc, out, err = pb("new", "--run", self.case, "--local", "an experiment on my laptop", "--on", "1")
        self.assertEqual(rc, 2, out + err)
        self.assertIn("--local runs are the person's agreement path; conditions are the plugin's", err)


class ByName(PluginDefault):
    def test_a_playbook_of_the_same_name_but_another_concept_is_not_this_one(self):
        other = os.path.join(self.repo, "other", "playbook.md")
        self.write(other, CONCEPT + "\n")
        self.aimost(api=server_of(other))  # the plugin's `move` is made of another concept
        rc, out, err = pb("new", "--run", self.case)
        self.assertEqual(rc, 0, out + err)
        self.assertIn("is another playbook (another concept)", err)

    def test_the_reason_goes_to_the_thread_of_a_playbook_found_by_name_and_a_missing_thread_is_said(self):
        self.aimost(api=server_of(self.concept))
        rc, out, err = pb("new", "--run", self.case, "--local", "the plugin is being upgraded")
        self.assertEqual(rc, 0, out + err)
        self.assertIn("not posted", err)
        folder = os.path.join(self.dir, "runs", "new-one")
        ps.append("move", {"ev": "thread", "root": "r" * 26})
        rc, out, err = pb("case", folder, "--concept", self.concept, "OLD=a", "NEW=b", "GATEWAYS=g1 g2", "--local", "the plugin is being upgraded")
        self.assertEqual(rc, 0, out + err)
        self.assertIn("the plugin is being upgraded", self.sent())

    def test_the_reason_is_one_line_of_at_most_300_characters_with_no_mention(self):
        self.mark_shared()
        ps.append("move", {"ev": "thread", "root": "r" * 26})
        self.aimost(api=server_of(self.concept))
        reason = "@channel and @all `x`\n" + "w" * 600
        rc, out, err = pb("new", "--run", self.case, "--local", reason)
        self.assertEqual(rc, 0, out + err)
        posted = [l for l in self.sent().splitlines() if "A local run" in l]
        self.assertEqual(len(posted), 1)
        self.assertNotIn("@channel", posted[0])
        self.assertNotIn("@all", posted[0])
        self.assertLess(len(posted[0]), 420)
        from aipb import plan_request
        self.assertEqual(len(plan_request.one_line("w" * 600)), 300)


class NoPlaceholders(PluginDefault):
    PLAIN = CONCEPT.replace("${OLD}", "host-a").replace("${NEW}", "host-b").replace("${GATEWAYS}", "gw-1 gw-2")

    def test_a_concept_with_no_placeholder_and_no_values_is_an_ordinary_playbook(self):
        plain = os.path.join(self.dir, "plain", "playbook.md")
        self.write(plain, self.PLAIN)
        self.assertEqual(pb("new", "flat", "--concept", plain)[0], 0)
        from aipb import plan
        self.assertFalse(plan.is_template("flat"))
        pb("new", "move", "--concept", self.concept)
        self.assertTrue(plan.is_template("move"))

    def test_a_template_with_when_steps_shares(self):
        when = os.path.join(self.dir, "when", "playbook.md")
        self.write(when, CONCEPT.replace("  say:     does the work\n  after:   0100-preflight, 0300-carry-opt", "  say:     does the work\n  after:   0100-preflight, 0300-carry-opt", 1).replace(
            "step 0400-switch confirm", "step 0400-switch confirm", 1))
        # the template of the review: a `when:` is evaluated by the plugin from the values of a Start, so share keeps it
        text = CONCEPT.replace("step 0100-preflight\n  who:     ops", "step 0100-preflight\n  when:    OLD=host-a\n  who:     ops", 1)
        self.write(when, text)
        pb("new", "whenpb", "--concept", when)
        body, why = plan_share.payload("whenpb")
        self.assertIsNotNone(body, why)


class NoLocalAgreement(PluginDefault):
    def setUp(self):
        super().setUp()
        pb("new", "move", "--concept", self.concept)

    def test_an_unshared_template_is_not_agreed_or_handed_out_here(self):
        from aipb import plan as cli
        out = cli.handle_prompt({"session_id": "human", "prompt": "/playbook agree move", "cwd": self.project})
        self.assertIn("its runs live in the plugin", out or "")
        ok, msg = cli.approve(__import__("aipb.config", fromlist=["x"]).load(), "move", "terminal", "human", "alice")
        self.assertFalse(ok)
        self.assertIn("its runs live in the plugin", msg)
        ok, msg = cli.person_ok(__import__("aipb.config", fromlist=["x"]).load(), "move", "0100-preflight", "terminal", "alice")
        self.assertFalse(ok)
        self.assertIn("its runs live in the plugin", msg)
        self.assertEqual([r for r in ps.journal("move") if r.get("ev") == "approve"], [])


class TemplateHandover(PluginDefault):
    def test_a_template_is_not_handed_out_even_with_an_agreement_record_in_its_journal(self):
        from aipb import config, plan_handover
        pb("new", "move", "--concept", self.concept)
        self.aimost(known=ACTORS)
        text = ps.read("move")[0]
        ps.append("move", {"ev": "approve", "by": "alice", "via": "terminal", "sha": ps.digest("move", text)})  # forged: a template is not agreed here
        cfg = config.load()
        plain = os.path.join(self.repo, "other-plans", "flat", "playbook.md")
        self.write(plain, CONCEPT.replace("${OLD}", "host-a").replace("${NEW}", "host-b").replace("${GATEWAYS}", "gw-1 gw-2"))
        pb("new", "flat", "--concept", plain)
        ps.append("flat", {"ev": "approve", "by": "alice", "via": "terminal", "sha": ps.digest("flat", ps.read("flat")[0])})
        self.assertNotEqual(plan_handover.notify(cfg, "flat"), [], "an ordinary playbook of the same shape is handed out: the test sees a hand-over")
        self.assertEqual(plan_handover.notify(cfg, "move"), [])
        from unittest import mock
        from aipb import plan
        with mock.patch.object(plan_handover, "order_cards", return_value=["card"]) as cards:
            self.assertEqual(plan_handover.order_ready_cards(cfg, "move"), [])
            self.assertEqual(cards.call_count, 0)
            self.assertEqual(plan_handover.order_ready_cards(cfg, "flat"), ["card"])
        loaded = []
        real = plan.load
        with mock.patch.object(plan, "load", lambda n, *a, **k: (loaded.append(n), real(n, *a, **k))[1]):
            plan_handover.watch(cfg)
        self.assertNotIn("move", loaded)
        self.assertIn("flat", loaded)
