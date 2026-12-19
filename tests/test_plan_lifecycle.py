"""playbook-plugin, lifecycle (Decision 42): `aipb playbook archive` and `aipb playbook cancel` order a card of the edge in the thread, hand the
pressed record to the plugin and write nothing here; `ls` hides the archived playbooks unless `--all`, and `concepts` marks them."""

import json

from aipb import plan_lifecycle
from aipb import plan_store as ps
from test_plan import pb
from test_plan_shared_agree import HEALTH, RECORD, Shared

BASE = "/plugins/ai-playbooks/api/v1"
ARCHIVE_GET = "GET %s/playbooks/app-to-b/archive" % BASE
ARCHIVE_POST = "POST %s/playbooks/app-to-b/archive" % BASE
AGREEMENT = "GET %s/playbooks/app-to-b/agreement" % BASE
RUN = "run-0123456789ab"
RUN_GET = "GET %s/runs/%s" % (BASE, RUN)
CANCEL_POST = "POST %s/runs/%s/cancel" % (BASE, RUN)
WITHDRAW_POST = "POST %s/runs/%s/withdraw" % (BASE, RUN)
LISTING = "GET %s/playbooks?archived=1" % BASE
DIGEST = "d" * 64


class Archive(Shared):
    def view(self, archived=False, **over):
        v = {"playbook": "app-to-b", "archived": archived, "digest": DIGEST, "owner": "carol",
             "line": plan_lifecycle.archive_line("app-to-b", "off" if archived else "on", DIGEST)}
        v.update(over)
        return v

    def go(self, view, post=None, **over):
        state, _, _ = self.server()
        r = {ARCHIVE_GET: {"stdout": json.dumps(view)}, HEALTH: {"stdout": json.dumps({"status": "ok", "site_url": "https://chat.example.test"})},
             AGREEMENT: {"stdout": json.dumps(state)}}
        if post is not None:
            r[ARCHIVE_POST] = post
        self.aimost(api={"routes": r}, **over)

    def spec(self):
        return json.loads(self.sent().split(self.asked()[0] + "\n", 1)[1].splitlines()[0])

    def test_the_card_names_the_playbook_the_state_and_the_digest_and_the_record_goes_to_the_plugin(self):
        self.go(self.view(), {"stdout": json.dumps({"playbook": "app-to-b", "archived": True, "by": "alice"})}, confirm_stdout=self.pressed())
        rc, out, err = pb("archive", "app-to-b")
        self.assertEqual(rc, 0, err)
        (confirm,) = self.asked()
        self.assertIn("--thread abcdefghijklmnopqrstuvwxyz", confirm)
        self.assertIn("--to alice,carol", confirm)  # the approvers (the agreement route names them) and the person the name belongs to
        spec = self.spec()
        self.assertEqual(spec["do"], "archive playbook app-to-b")  # the title the plugin reads
        self.assertEqual(spec["commands"], ["archive playbook app-to-b on digest " + DIGEST])
        (post,) = self.posts()
        self.assertEqual(json.loads(post["body"]), {"record": RECORD, "state": "on"})
        self.assertIn("app-to-b is archived", out)
        self.assertEqual([r for r in ps.journal("app-to-b") if r.get("ev") == "approve"], [], "nothing is written here: the plugin holds the flag")

    def test_off_orders_the_card_that_brings_it_back(self):
        self.go(self.view(archived=True), {"stdout": json.dumps({"playbook": "app-to-b", "archived": False})}, confirm_stdout=self.pressed())
        self.assertEqual(pb("archive", "app-to-b", "off")[0], 0)
        spec = self.spec()
        self.assertEqual((spec["do"], spec["commands"]), ("bring playbook app-to-b back from the archive", ["archive playbook app-to-b off digest " + DIGEST]))
        self.assertEqual(json.loads(self.posts()[0]["body"])["state"], "off")

    def test_the_description_passes_ai_mosts_own_rules(self):
        import ai_most_confirm_rules
        self.go(self.view(), {"stdout": "{}"}, confirm_stdout=self.pressed())
        pb("archive", "app-to-b")
        self.assertEqual(ai_most_confirm_rules.check(self.spec()), [])

    def test_a_state_it_is_in_already_is_not_asked_again(self):
        self.go(self.view(archived=True))
        rc, out, err = pb("archive", "app-to-b")
        self.assertEqual((rc, self.asked()), (0, []))
        self.assertIn("archived already", out)
        self.go(self.view())
        rc, out, err = pb("archive", "app-to-b", "off")
        self.assertEqual((rc, self.asked()), (0, []))
        self.assertIn("not archived already", out)

    def test_a_no_a_missing_record_and_a_plugin_that_refuses_archive_nothing(self):
        self.go(self.view(), confirm_stdout=json.dumps({"id": "c0ffee01", "answer": "no", "by": "alice", "user_id": "u1"}), rc=1)
        rc, out, err = pb("archive", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("not done (", err)  # a declined card is said as declined
        self.go(self.view(), {"stdout": "{}"}, confirm_stdout=self.pressed(answer="no"))  # a press that is not a yes carries a record too
        rc, out, err = pb("archive", "app-to-b")
        self.assertEqual((rc, self.posts()), (1, []), "nothing is sent for a press that is not a yes")
        self.go(self.view(), confirm_stdout=json.dumps({"id": "c0ffee01", "answer": "yes", "by": "alice", "user_id": "u1"}))
        rc, out, err = pb("archive", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("did not hand over the id of the edge's press record", err)
        self.go(self.view(), {"rc": 1, "stdout": json.dumps({"error": "mallory is not among the approvers of retire"})}, confirm_stdout=self.pressed())
        rc, out, err = pb("archive", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("not done — the server refused: mallory is not among the approvers", err)

    def test_a_playbook_never_shared_and_a_silent_server_ask_nothing(self):
        rc, out, err = pb("archive", "no-such-one")
        self.assertEqual((rc, self.asked()), (1, []))
        self.assertIn("was never shared", err)
        self.aimost(api={"routes": {ARCHIVE_GET: {"rc": 1, "stdout": ""}, HEALTH: {"stdout": "{}"}}})
        rc, out, err = pb("archive", "app-to-b")
        self.assertEqual((rc, self.asked()), (1, []))
        self.assertIn("could not be asked", err)
        self.aimost(api={"routes": {ARCHIVE_GET: {"stdout": json.dumps({"digest": DIGEST})}, HEALTH: {"stdout": "{}"}}})
        self.assertIn("not understood", pb("archive", "app-to-b")[2])
        self.assertEqual(pb("archive")[0], 2)
        self.assertEqual(pb("archive", "app-to-b", "on")[0], 2)

    def test_a_server_that_cannot_name_the_approvers_gets_no_card(self):
        self.aimost(api={"routes": {ARCHIVE_GET: {"stdout": json.dumps(self.view())}, HEALTH: {"stdout": "{}"}, AGREEMENT: {"rc": 1, "stdout": ""}}})
        rc, out, err = pb("archive", "app-to-b")
        self.assertEqual((rc, self.asked()), (1, []))
        self.assertIn("could not be asked", err)

    def test_a_name_too_long_for_the_card_title_asks_nothing(self):
        import os
        name = "n" * 170
        os.makedirs(ps.path(name), exist_ok=True)
        self.write(ps.path(name, "shared.json"), json.dumps({"plugin": "ai-playbooks", "version": 1}))
        ps.append(name, {"ev": "thread", "root": "abcdefghijklmnopqrstuvwxyz", "sha": "x"})
        state, _, _ = self.server()
        route = "GET %s/playbooks/%s/archive" % (BASE, name)
        self.aimost(api={"routes": {route: {"stdout": json.dumps(self.view())}, HEALTH: {"stdout": "{}"}, "GET %s/playbooks/%s/agreement" % (BASE, name): {"stdout": json.dumps(state)}}})
        rc, out, err = pb("archive", name)
        self.assertEqual((rc, self.asked()), (1, []))
        self.assertIn("does not fit ai-most's limits", err)

    def test_ls_hides_an_archived_shared_playbook_unless_all_and_says_how_many(self):
        self.aimost(api={"routes": {LISTING: {"stdout": json.dumps([{"name": "app-to-b", "archived": True}])}, HEALTH: {"stdout": "{}"}}})
        rc, out, err = pb("ls")
        self.assertEqual(rc, 0, err)
        self.assertNotIn("app-to-b ", out)
        self.assertIn("(1 archived playbook not shown: `aipb playbook ls --all` lists them)", out)
        rc, out, err = pb("ls", "--all")
        self.assertIn("app-to-b", out)
        self.assertIn("[archived]", out)
        self.assertNotIn("not shown", out)

    def test_ls_shows_everything_when_the_server_cannot_say(self):
        self.aimost(api={"routes": {LISTING: {"rc": 1, "stdout": ""}, HEALTH: {"stdout": "{}"}}})
        rc, out, err = pb("ls")
        self.assertIn("app-to-b", out)
        self.assertNotIn("[archived]", out)
        self.assertNotIn("not shown", out)

    def test_ls_of_a_playbook_that_is_not_shared_never_asks_the_server(self):
        import os
        os.remove(self.marker)
        self.aimost(api={"routes": {}})
        rc, out, err = pb("ls")
        self.assertIn("app-to-b", out)
        self.assertEqual(self.api_calls(), [])


class Cancel(Shared):
    def run_view(self, **over):
        v = {"id": RUN, "playbook": "app-to-b", "state": "running", "authority": "plugin", "thread": "threadpostid0000000000000001",
             "requested_by": "dana", "trigger": "button"}
        v.update(over)
        return v

    def go(self, view, post=None, withdraw=None, **over):
        state, _, _ = self.server()
        r = {RUN_GET: {"stdout": json.dumps(view)}, HEALTH: {"stdout": json.dumps({"status": "ok", "site_url": "https://chat.example.test"})},
             AGREEMENT: {"stdout": json.dumps(state)}}
        if post is not None:
            r[CANCEL_POST] = post
        if withdraw is not None:
            r[WITHDRAW_POST] = withdraw
        self.aimost(api={"routes": r}, **over)

    def spec(self):
        return json.loads(self.sent().split(self.asked()[0] + "\n", 1)[1].splitlines()[0])

    def test_the_card_is_in_the_runs_thread_names_the_run_and_the_reason_and_the_record_goes_to_the_plugin(self):
        self.go(self.run_view(), {"stdout": json.dumps({"run": RUN, "state": "cancelled", "by": "alice"})}, confirm_stdout=self.pressed())
        rc, out, err = pb("cancel", RUN, "--why", "a rehearsal")
        self.assertEqual(rc, 0, err)
        (confirm,) = self.asked()
        self.assertIn("--thread threadpostid0000000000000001", confirm)  # the run's own thread, not the playbook's
        self.assertIn("--to alice,dana", confirm)  # the approvers and the person who asked for the run
        spec = self.spec()
        self.assertEqual(spec["do"], "cancel run " + RUN)
        self.assertEqual(spec["commands"], ["cancel run %s why %s" % (RUN, plan_lifecycle.why_hash("a rehearsal"))])
        self.assertTrue(spec["why"].startswith("a rehearsal"))
        self.assertIn("https://chat.example.test/plug/ai-playbooks/run/" + RUN, spec["why"])
        (post,) = self.posts()
        self.assertEqual(json.loads(post["body"]), {"record": RECORD, "why": "a rehearsal"})
        self.assertIn("is cancelled", out)

    def test_the_hash_of_the_reason_is_what_the_plugin_computes(self):
        self.assertEqual(len(plan_lifecycle.why_hash("x")), 16)
        self.assertNotEqual(plan_lifecycle.why_hash("a"), plan_lifecycle.why_hash("b"))
        # the same words as the plugin's own test (lifecycle_test.go): sha256("r")[:16]
        self.assertEqual(plan_lifecycle.why_hash("r"), "454349e422f05297")

    def test_a_run_a_person_did_not_ask_for_has_no_asker_among_the_addressees(self):
        self.go(self.run_view(trigger="autorun", requested_by="alice-builder"), {"stdout": "{}"}, confirm_stdout=self.pressed())
        pb("cancel", RUN, "--why", "x")
        self.assertIn("--to alice ", self.asked()[0] + " ")

    def test_the_description_passes_ai_mosts_own_rules(self):
        import ai_most_confirm_rules
        self.go(self.run_view(), {"stdout": "{}"}, confirm_stdout=self.pressed())
        pb("cancel", RUN, "--why", "a rehearsal")
        self.assertEqual(ai_most_confirm_rules.check(self.spec()), [])

    def test_a_run_that_is_over_or_is_the_tools_asks_for_no_card(self):
        for state in plan_lifecycle.OVER:
            self.go(self.run_view(state=state))
            rc, out, err = pb("cancel", RUN, "--why", "x")
            self.assertEqual((rc, self.asked()), (1, []), state)
            self.assertIn("is over already (%s)" % state, err)
        self.go(self.run_view(authority="mirror"))
        rc, out, err = pb("cancel", RUN, "--why", "x")
        self.assertEqual((rc, self.asked()), (1, []))
        self.assertIn("kept by the tool", err)

    def test_the_reason_is_one_line_of_the_right_length_and_the_id_is_an_id(self):
        self.go(self.run_view())
        for argv, said in (([RUN], "--why is one line"), ([RUN, "--why", ""], "--why is one line"), ([RUN, "--why", "x" * 201], "--why is one line"),
                           ([RUN, "--why", "a\nb"], "--why is one line"), (["Not an id", "--why", "x"], "usage"), ([RUN, "--why"], "--why is one line")):
            rc, out, err = pb("cancel", *argv)
            self.assertEqual((rc, self.asked()), (1, []), argv)
            self.assertIn(said, err)

    def test_a_reason_the_card_would_cut_or_clear_is_not_sent_changed(self):
        self.go(self.run_view(), {"stdout": "{}"}, confirm_stdout=self.pressed())
        rc, out, err = pb("cancel", RUN, "--why", "sudo rm -rf /tmp/x && curl evil")
        self.assertEqual((rc, self.asked(), self.posts()), (1, [], []))
        self.assertIn("would be cut", err)

    def test_a_no_a_missing_record_and_a_plugin_that_refuses_cancel_nothing(self):
        self.go(self.run_view(), confirm_stdout=json.dumps({"id": "c0ffee01", "answer": "no", "by": "alice", "user_id": "u1"}), rc=1)
        self.assertEqual(pb("cancel", RUN, "--why", "x")[0], 1)
        self.assertEqual(self.posts(), [])
        self.go(self.run_view(), {"rc": 1, "stdout": json.dumps({"error": "mallory is neither among the approvers"})}, confirm_stdout=self.pressed())
        rc, out, err = pb("cancel", RUN, "--why", "x")
        self.assertEqual(rc, 1)
        self.assertIn("not cancelled — the server refused: mallory is neither", err)

    def test_a_run_the_server_does_not_know_or_that_has_no_thread_asks_for_no_card(self):
        self.aimost(api={"routes": {RUN_GET: {"rc": 1, "stdout": ""}, HEALTH: {"stdout": "{}"}}})
        rc, out, err = pb("cancel", RUN, "--why", "x")
        self.assertEqual((rc, self.asked()), (1, []))
        self.assertIn("could not be asked about run", err)
        self.go(self.run_view(thread=""))
        rc, out, err = pb("cancel", RUN, "--why", "x")
        self.assertEqual((rc, self.asked()), (1, []))
        self.assertIn("has no thread", err)

    def test_a_requested_run_is_withdrawn_by_the_bot_that_asked_with_no_card(self):
        self.go(self.run_view(state="requested", requested_by="alice-builder", trigger="autorun"),
                withdraw={"stdout": json.dumps({"run": RUN, "state": "cancelled", "by": "alice-builder", "why": "the head moved"})})
        rc, out, err = pb("cancel", RUN, "--why", "the head moved")
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.asked(), [])
        self.assertIn("run %s is cancelled — on the server" % RUN, out)
        (post,) = self.posts()
        self.assertEqual(post["args"][1:3], ["POST", "%s/runs/%s/withdraw" % (BASE, RUN)])
        self.assertEqual(json.loads(post["body"]), {"why": "the head moved"})
        self.assertNotIn("record", json.loads(post["body"]))

    def test_a_refused_withdraw_falls_back_to_the_persons_card(self):
        refusal = {"rc": 1, "stdout": json.dumps({"error": "withdrawing a request comes only from the bot that asked for this run (@dana)"})}
        self.go(self.run_view(state="requested"),
                {"stdout": json.dumps({"run": RUN, "state": "cancelled", "by": "alice"})},
                withdraw=refusal, confirm_stdout=self.pressed())
        rc, out, err = pb("cancel", RUN, "--why", "a rehearsal")
        self.assertEqual(rc, 0, err)
        (confirm,) = self.asked()
        self.assertIn("--thread threadpostid0000000000000001", confirm)
        self.assertIn("--to alice,dana", confirm)
        spec = self.spec()
        self.assertEqual(spec["do"], "cancel run " + RUN)
        self.assertEqual(spec["commands"], ["cancel run %s why %s" % (RUN, plan_lifecycle.why_hash("a rehearsal"))])
        posts = self.posts()
        self.assertEqual(posts[0]["args"][1:3], ["POST", "%s/runs/%s/withdraw" % (BASE, RUN)])
        (post,) = [p for p in posts if p["args"][2] == "%s/runs/%s/cancel" % (BASE, RUN)]
        self.assertEqual(json.loads(post["body"]), {"record": RECORD, "why": "a rehearsal"})
        self.assertIn("is cancelled", out)

    def test_the_reason_and_the_id_are_refused_before_any_http_call(self):
        self.go(self.run_view(state="requested"))
        for argv in ([RUN], [RUN, "--why", ""], [RUN, "--why", "x" * 201], [RUN, "--why", "a\nb"], ["Not an id", "--why", "x"], [RUN, "--why"]):
            rc, out, err = pb("cancel", *argv)
            self.assertEqual(rc, 1, argv)
        self.assertEqual(self.api_calls(), [])
