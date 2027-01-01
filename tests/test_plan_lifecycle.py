"""playbook-plugin, lifecycle (Decision 42): `aipb playbook archive` and `aipb playbook cancel` order a card of the edge in the thread, hand the
pressed record to the plugin and write nothing here; `ls` hides the archived playbooks unless `--all`, and `concepts` marks them."""

import hashlib
import json
import os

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

    def test_archive_says_where_the_card_waits_who_presses_and_how_long(self):
        self.go(self.view(), {"stdout": "{}"}, confirm_stdout=self.pressed())
        rc, out, err = pb("archive", "app-to-b")
        self.assertEqual(rc, 0, err)
        self.assertIn("the card is in the thread https://chat.example.test/_redirect/pl/abcdefghijklmnopqrstuvwxyz — "
                      "@alice or @carol may press it, it lives 2h; waiting for the press", out)

    def test_the_line_names_the_thread_id_when_the_chat_tells_no_site_and_is_printed_before_the_wait(self):
        from unittest import mock
        from aipb import bridge
        state, _, _ = self.server()
        self.aimost(api={"routes": {ARCHIVE_GET: {"stdout": json.dumps(self.view())}, HEALTH: {"stdout": "{}"}, AGREEMENT: {"stdout": json.dumps(state)}}})
        seen = []

        def wait(cfg, spec_json, thread, **kw):
            import sys
            seen.append(sys.stdout.getvalue())
            return None
        with mock.patch.object(bridge, "confirm_card", wait):
            pb("archive", "app-to-b")
        self.assertIn("the card is in the thread abcdefghijklmnopqrstuvwxyz — @alice or @carol may press it", seen[0])

    def test_a_git_playbook_without_approvers_never_names_the_bot_and_says_no_approver_is_set(self):
        state, _, _ = self.server(approvers=[], owner="ai-playbooks")
        self.aimost(api={"routes": {ARCHIVE_GET: {"stdout": json.dumps(self.view(owner=""))},
                                     AGREEMENT: {"stdout": json.dumps(state)}, ARCHIVE_POST: {"stdout": "{}"},
                                     HEALTH: {"stdout": json.dumps({"status": "ok", "site_url": "https://chat.example.test"})}}},
                   confirm_stdout=self.pressed())
        rc, out, err = pb("archive", "app-to-b")
        self.assertEqual(rc, 0, err)
        self.assertIn("no approver is set: the card cannot be pressed until one is", out)
        self.assertNotIn("ai-playbooks", out)
        self.assertNotIn("--to", self.asked()[0])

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
        os.remove(self.marker)
        self.aimost(api={"routes": {}})
        rc, out, err = pb("ls")
        self.assertIn("app-to-b", out)
        self.assertEqual(self.api_calls(), [])


BATCH_POST = "POST %s/playbooks/archive-batch" % BASE


class ArchiveList(Shared):
    """`aipb playbook archive <n1> <n2> …`: one card, one press, every name or none."""

    def world(self, names, archived=(), approvers=None, owners=None, post=None, agreement_owners=None, **over):
        routes = {HEALTH: {"stdout": json.dumps({"status": "ok", "site_url": "https://chat.example.test"})}}
        for n in names:
            os.makedirs(ps.path(n), exist_ok=True)
            self.write(ps.path(n, "shared.json"), json.dumps({"plugin": "ai-playbooks", "version": 1}))
            ps.append(n, {"ev": "thread", "root": "abcdefghijklmnopqrstuvwxyz", "sha": "x"})
            done = n in archived
            routes["GET %s/playbooks/%s/archive" % (BASE, n)] = {"stdout": json.dumps(
                {"playbook": n, "archived": done, "digest": DIGEST, "owner": (owners or {}).get(n, "carol"),
                 "line": plan_lifecycle.archive_line(n, "off" if done else "on", DIGEST)})}
            agreement = {"playbook": n, "latest": 1, "digest": DIGEST, "agreed": False,
                         "approvers": (approvers or {}).get(n, ["alice"])}
            if agreement_owners and n in agreement_owners:
                agreement["owner"] = agreement_owners[n]
            routes["GET %s/playbooks/%s/agreement" % (BASE, n)] = {"stdout": json.dumps(agreement)}
        if post is not None:
            routes[BATCH_POST] = post
        self.aimost(api={"routes": routes}, **over)

    def spec(self):
        return json.loads(self.sent().split(self.asked()[0] + "\n", 1)[1].splitlines()[0])

    def test_one_card_lists_a_line_per_name_and_one_record_goes_to_the_plugin(self):
        import ai_most_confirm_rules
        names = ["old-one", "old-two", "old-three"]
        self.world(names, post={"stdout": json.dumps({"archived": True, "by": "alice", "done": names, "skipped": []})}, confirm_stdout=self.pressed())
        rc, out, err = pb("archive", *names)
        self.assertEqual(rc, 0, err)
        (confirm,) = self.asked()
        self.assertIn("--to alice,carol", confirm)
        spec = self.spec()
        lines = ["archive playbook %s on digest %s" % (n, DIGEST) for n in names]
        self.assertEqual(spec["commands"], lines)
        self.assertEqual(spec["do"], "archive 3 playbooks, batch %s" % plan_lifecycle.batch_digest(lines))
        self.assertEqual(ai_most_confirm_rules.check(spec), [])
        (post,) = self.posts()
        self.assertEqual(json.loads(post["body"]), {"record": RECORD, "state": "on", "names": names})
        self.assertIn("old-one, old-two, old-three are archived", out)
        self.assertIn("may press it", out)

    def test_the_digest_of_a_batch_is_what_the_plugin_computes(self):
        self.assertEqual(plan_lifecycle.batch_digest(["a", "b"]), hashlib.sha256(b"a\nb").hexdigest()[:12])

    def test_off_and_a_name_already_in_the_state_is_skipped_and_said(self):
        self.world(["old-one", "old-two"], archived=["old-one"], post={"stdout": json.dumps({"archived": False, "by": "alice", "done": ["old-one"], "skipped": []})},
                   confirm_stdout=self.pressed())
        rc, out, err = pb("archive", "old-one", "old-two", "off")
        self.assertEqual(rc, 0, err)
        self.assertIn("old-two is not archived already — skipped", out)
        self.assertEqual(self.spec()["commands"], ["archive playbook old-one off digest " + DIGEST])
        self.assertEqual(self.spec()["do"].split(",")[0], "bring 1 playbook back from the archive")
        self.assertEqual(json.loads(self.posts()[0]["body"]), {"record": RECORD, "state": "off", "names": ["old-one"]})

    def test_one_name_left_after_skipping_says_one_playbook(self):
        self.world(["old-one", "old-two"], archived=["old-one"],
                   post={"stdout": json.dumps({"archived": True, "by": "alice", "done": ["old-two"], "skipped": []})},
                   confirm_stdout=self.pressed())
        rc, out, err = pb("archive", "old-one", "old-two")
        self.assertEqual(rc, 0, err)
        line = plan_lifecycle.archive_line("old-two", "on", DIGEST)
        self.assertEqual(self.spec()["do"], "archive 1 playbook, batch %s" % plan_lifecycle.batch_digest([line]))

    def test_a_name_the_server_skipped_is_said(self):
        self.world(["old-one", "old-two"], post={"stdout": json.dumps({"archived": True, "by": "alice", "done": ["old-one"], "skipped": ["old-two"]})},
                   confirm_stdout=self.pressed())
        rc, out, err = pb("archive", "old-one", "old-two")
        self.assertIn("old-one is archived", out)
        self.assertIn("old-two is archived already — skipped", out)

    def test_a_playbook_named_on_is_a_name_of_a_list_not_a_state(self):
        self.world(["on", "old-two"], post={"stdout": json.dumps({"archived": True, "by": "alice", "done": ["on", "old-two"], "skipped": []})},
                   confirm_stdout=self.pressed())
        rc, out, err = pb("archive", "on", "old-two")
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.spec()["commands"], ["archive playbook %s on digest %s" % (n, DIGEST) for n in ("on", "old-two")])

    def test_a_trailing_state_word_is_the_state_and_a_playbook_named_on_is_archived_by_it(self):
        names = ["old-two", "on"]
        self.world(names, post={"stdout": json.dumps({"archived": True, "by": "alice", "done": names, "skipped": []})},
                   confirm_stdout=self.pressed())
        rc, out, err = pb("archive", "old-two", "on", "on")
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.spec()["commands"], ["archive playbook %s on digest %s" % (n, DIGEST) for n in names])
        self.assertEqual(json.loads(self.posts()[0]["body"]), {"record": RECORD, "state": "on", "names": names})

    def test_a_list_without_approvers_says_no_approver_is_set_and_never_names_the_bot(self):
        names = ["old-one", "old-two"]
        self.world(names, approvers={"old-one": [], "old-two": []}, owners={"old-one": "", "old-two": ""},
                   agreement_owners={"old-one": "ai-playbooks", "old-two": "ai-playbooks"},
                   post={"stdout": json.dumps({"archived": True, "by": "alice", "done": names, "skipped": []})},
                   confirm_stdout=self.pressed())
        rc, out, err = pb("archive", *names)
        self.assertEqual(rc, 0, err)
        self.assertIn("no approver is set: the card cannot be pressed until one is", out)
        self.assertNotIn("ai-playbooks", out)
        self.assertNotIn("--to", self.asked()[0])

    def test_every_name_in_the_state_asks_no_card(self):
        self.world(["old-one", "old-two"], archived=["old-one", "old-two"])
        rc, out, err = pb("archive", "old-one", "old-two")
        self.assertEqual((rc, self.asked(), self.posts()), (0, [], []))

    def test_the_card_goes_only_to_those_who_may_press_every_name(self):
        self.world(["old-one", "old-two"], approvers={"old-one": ["alice", "bea"], "old-two": ["Bea"]},
                   owners={"old-one": "carol", "old-two": "dana"}, post={"stdout": "{}"}, confirm_stdout=self.pressed())
        pb("archive", "old-one", "old-two")
        self.assertIn("--to bea ", self.asked()[0] + " ")

    def test_no_one_may_press_every_name_the_first_that_fails_is_named_and_no_card(self):
        self.world(["old-one", "old-two", "old-three"], approvers={"old-three": ["mallory"]}, owners={"old-three": "dana"})
        rc, out, err = pb("archive", "old-one", "old-two", "old-three")
        self.assertEqual((rc, self.asked()), (1, []))
        self.assertIn("old-three", err)

    def test_a_declined_or_missing_press_sends_nothing_to_the_plugin(self):
        self.world(["old-one", "old-two"], confirm_stdout=json.dumps({"id": "c0ffee01", "answer": "no", "by": "alice", "user_id": "u1"}), rc=1)
        rc, out, err = pb("archive", "old-one", "old-two")
        self.assertEqual((rc, self.posts()), (1, []))
        self.assertIn("not done (", err)

    def test_a_list_is_2_to_30_different_shared_names_and_a_refusal_archives_nothing(self):
        self.world(["old-one", "old-two"])
        for argv, said in ((["old-one", "old-one"], "twice"), (["n%d" % i for i in range(31)], "2 to 30"), (["old-one", "nothing-here"], "nothing-here was never shared")):
            rc, out, err = pb("archive", *argv)
            self.assertEqual((rc, self.asked()), (1, []), argv)
            self.assertIn(said, err)
        self.world(["old-one", "old-two"], post={"rc": 1, "stdout": json.dumps({"error": "bea is not among the approvers of old-two"})}, confirm_stdout=self.pressed())
        rc, out, err = pb("archive", "old-one", "old-two")
        self.assertEqual(rc, 1)
        self.assertIn("not done — the server refused: bea is not among the approvers of old-two", err)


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
        self.assertIn("the card is in the thread https://chat.example.test/_redirect/pl/threadpostid0000000000000001 — @alice or @dana may press it", out)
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
                           ([RUN, "--why", "a\nb"], "--why is one line"), (["Not an id", "--why", "x"], "usage")):
            rc, out, err = pb("cancel", *argv)
            self.assertEqual((rc, self.asked()), (1, []), argv)
            self.assertIn(said, err)
        for argv in ([RUN, "--why"], [RUN, "--why", "--attempt=1"], [RUN, "--why", "--role"], [RUN, "--why="]):
            rc, out, err = pb("cancel", *argv)
            self.assertEqual((rc, self.asked()), (2, []), argv)
            self.assertIn("--why needs a value (use --why=<value> when the value starts with --)", err)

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
        rc, out, err = pb("cancel", RUN, "--why=the head moved")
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
        for argv in ([RUN], [RUN, "--why", ""], [RUN, "--why", "x" * 201], [RUN, "--why", "a\nb"], ["Not an id", "--why", "x"]):
            rc, out, err = pb("cancel", *argv)
            self.assertEqual(rc, 1, argv)
        rc, out, err = pb("cancel", RUN, "--why")
        self.assertEqual((rc, self.api_calls()), (2, []))
        self.assertIn("--why needs a value", err)
