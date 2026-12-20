"""playbook-plugin-run, slice 2 (the trigger): `aipb playbook new --case` of a concept the plugin holds asks the plugin for a run — it
does not make a local one — and prints that the run waits for its go; a refusal of the plugin is the reason and exit 1."""

import json
import os
from unittest import mock

from aipb import bridge, plan_request
from aipb import plan_store as ps
from test_plan_autorun import BOT, NAME, Autorun


class Server:
    """The route of a request as the client depends on it. The account it is made as is the call's (bridge.api, tested there): the plugin
    knows the role from that account, never from the body."""

    def __init__(self):
        self.calls = []
        self.answer = None

    def __call__(self, cfg, method, route, body=None, timeout=20, grace=10):
        self.calls.append((method, route, json.loads(body) if body else None))
        if self.answer:
            kind, ans = self.answer
            return bridge.ApiResult(kind, json.dumps(ans))
        return bridge.ApiResult("ok", json.dumps({"run": "run-0123456789ab", "state": "requested", "waiting": "go", "go": "approvers",
                                                  "message": "waiting for go; the first actor is told at go", "page": "/plug/ai-playbooks/run/run-0123456789ab"}))


THREAD = "abcdefghijklmnopqrstuvwxyz"


class Request(Autorun):
    def setUp(self):
        super().setUp()
        self.server = Server()
        patch = mock.patch.object(bridge, "api", self.server)
        patch.start()
        self.addCleanup(patch.stop)

    def new(self, case, *extra, who=BOT):
        return super().new(case, "--thread", THREAD, *extra, who=who)

    def share(self, name=NAME):
        os.makedirs(ps.path(name), exist_ok=True)
        with open(ps.path(name, "shared.json"), "w", encoding="utf-8") as f:
            json.dump({"plugin": "ai-playbooks", "version": 1, "page": "/plug/ai-playbooks/" + name}, f)

    def test_a_role_asks_for_a_run_of_a_shared_concept_and_the_plugin_waits_for_the_go(self):
        self.share()
        case = self.case()
        rc, out, err = self.new(case)
        self.assertEqual((rc, err), (0, ""))
        self.assertIn("waiting for go", out)
        self.assertIn("run-0123456789ab", out)
        (method, route, body), = [c for c in self.server.calls if c[1] != "/api/v1/health"]  # the chat's site is asked for the link, once
        self.assertEqual((method, route), ("POST", "/api/v1/playbooks/%s/runs" % NAME))
        self.assertEqual(body, {"values": {"HOST": "host-a", "SERVICE": "api", "REASON": "health-check-red"}, "thread": THREAD})

    def test_a_shared_concept_needs_a_thread_and_the_plugin_is_not_asked(self):
        self.share()
        rc, out, err = super().new(self.case())
        self.assertEqual(rc, 2)
        self.assertIn("needs a thread", err)
        self.assertEqual(self.server.calls, [])

    def test_the_start_condition_flags_travel_in_the_body_of_new(self):
        self.share()
        rc, out, err = self.new(self.case(), "--on", "2", "--since", "6m", "--seen", "1m")
        self.assertEqual((rc, err), (0, ""))
        (method, route, body), = [c for c in self.server.calls if c[1] != "/api/v1/health"]
        self.assertEqual((method, route), ("POST", "/api/v1/playbooks/%s/runs" % NAME))
        self.assertEqual((body["on"], body["since"], body["seen"]), (2, 360, 60))
        self.assertEqual(body["values"], {"HOST": "host-a", "SERVICE": "api", "REASON": "health-check-red"})

    def test_bad_start_flags_are_usage_errors_before_any_call(self):
        self.share()
        for argv, want in ((("--on", "0"), "--on is the number of a start: condition: 1, 2, …"),
                           (("--on",), "--on is the number of a start: condition: 1, 2, …"),
                           (("--since", "1.5h"), "--since is a duration like 6m or 2h"),
                           (("--seen", "abc"), "--seen is a duration like 6m or 2h")):
            rc, out, err = self.new(self.case(), *argv)
            self.assertEqual(rc, 2, (argv, out, err))
            self.assertIn(want, err)
        self.assertEqual(self.server.calls, [])

    def test_start_flags_on_a_local_run_are_refused(self):
        rc, out, err = self.new(self.case(), "--on", "1", "--since", "6m", "--seen", "1m")
        self.assertEqual(rc, 2, (out, err))
        self.assertIn("--on, --since and --seen are for a run the plugin starts on its own: share the playbook (aipb playbook share)", err)
        self.assertEqual(self.server.calls, [])
        self.assertEqual(plan_request.plan_autorun.journal(self.concept), [])
        rc, out, err = pb("new", "fresh", "--on", "1")
        self.assertEqual(rc, 2, (out, err))
        self.assertIn("--on, --since and --seen are for a run the plugin starts on its own", err)

    def test_a_bad_thread_is_a_usage_error_and_the_plugin_is_not_asked(self):
        self.share()
        for bad in ("not a post id", "https://chat.example.test/deploy/channels/window"):
            rc, out, err = super().new(self.case(), "--thread", bad)
            self.assertEqual(rc, 2, (bad, out, err))
            self.assertIn("--thread", err)
        self.assertEqual(self.server.calls, [])

    def test_a_link_to_the_post_gives_the_thread_id(self):
        self.share()
        rc, out, err = super().new(self.case(), "--thread", "https://chat.example.test/deploy/pl/%s?focus=true#note" % THREAD)
        self.assertEqual((rc, err), (0, ""))
        calls = [c for c in self.server.calls if c[1] != "/api/v1/health"]
        self.assertEqual(len(calls), 1, calls)
        self.assertEqual(calls[0][2]["thread"], THREAD)

    def test_a_local_run_needs_no_thread(self):
        self.agree_concept()
        case = self.case()
        rc, out, err = super().new(case)
        self.assertEqual((rc, self.server.calls), (0, []), err)
        self.assertEqual(len(self.approvals(plan_request.plan_source.case_name(case))), 1)

    def test_nothing_is_made_on_this_machine(self):
        self.share()
        case = self.case()
        rc, out, err = self.new(case)
        self.assertEqual(rc, 0, err)
        self.assertFalse(os.path.exists(ps.path(os.path.basename(case).split("_", 1)[1])), "no local run, no journal, no agreement")
        self.assertEqual(self.approvals(plan_request.plan_source.case_name(case)), [])
        self.assertEqual(plan_request.shared_name(self.concept), NAME)

    def test_json_says_requested(self):
        self.share()
        rc, out, err = self.new(self.case(), "--json")
        self.assertEqual(rc, 0, err)
        got = json.loads(out)
        self.assertEqual((got["outcome"], got["run"], got["playbook"], got["waiting"]), ("requested", "run-0123456789ab", NAME, "go"))

    def test_a_run_that_waits_for_an_agreement_says_so_and_is_still_a_run(self):
        self.share()
        self.server.answer = ("ok", {"run": "run-0123456789ab", "state": "requested", "waiting": "agreement",
                                     "message": "waiting for agreement; the approvers are told which part to agree first"})
        rc, out, err = self.new(self.case())
        self.assertEqual(rc, 0, err)
        self.assertIn("waiting for agreement", out)

    def test_a_refusal_is_the_reason_and_exit_1(self):
        self.share()
        self.server.answer = ("client", {"error": "no current standing agreement for restart-service: the person gives it on its card"})
        rc, out, err = self.new(self.case())
        self.assertEqual(rc, 1)
        self.assertIn("refused — the server refused: no current standing agreement", err)
        rc, out, err = self.new(self.case(label="again"), "--json")
        self.assertEqual(rc, 1)
        self.assertEqual(json.loads(out)["outcome"], "refused")

    def test_an_answer_that_names_no_run_is_not_a_request(self):
        self.share()
        self.server.answer = ("ok", {"message": "fine"})
        rc, out, err = self.new(self.case())
        self.assertEqual(rc, 1)
        self.assertIn("answer is not understood", err)

    def test_a_plugin_that_does_not_answer_is_no_fallback_to_a_local_run(self):
        self.share()
        self.server.answer = ("server", {})
        case = self.case()
        rc, out, err = self.new(case)
        self.assertEqual(rc, 1)
        self.assertIn("refused", err)
        self.assertIsNone(ps.read(plan_request.plan_source.case_name(case))[0])

    def test_the_person_verb_of_a_shared_concept_points_to_the_card_and_writes_nothing(self):
        self.share()
        for text in ("/playbook autorun " + NAME, "/playbook autorun " + NAME + " off"):
            out = self.person(text)
            self.assertIn("aipb playbook autorun-ask " + NAME, out)
            self.assertNotIn("autorun agreed", out)
        self.assertIsNone(plan_request.plan_autorun.read_standing(self.concept), "no local record that the plugin would never read")

    def test_concepts_marks_the_one_that_is_archived_and_asks_only_for_shared_ones(self):
        from test_plan import pb
        rc, out, err = pb("concepts")
        self.assertEqual(self.server.calls, [], "no shared concept: the server is not asked")
        self.assertNotIn("ARCHIVED", out)
        self.share()
        self.server.answer = ("ok", [{"name": NAME, "archived": True}])
        rc, out, err = pb("concepts")
        self.assertIn("ARCHIVED (no new runs)", out)
        self.assertIn(("GET", "/api/v1/playbooks?archived=1", None), self.server.calls)
        self.server.answer = ("ok", [])
        self.assertNotIn("ARCHIVED", pb("concepts")[1])
        self.server.answer = ("server", {})
        self.assertNotIn("ARCHIVED", pb("concepts")[1], "a server that cannot say marks nothing")

    def test_a_concept_that_was_not_shared_is_a_local_run_as_before(self):
        self.agree_concept()
        case = self.case()
        rc, out, err = self.new(case)
        self.assertEqual((rc, self.server.calls), (0, []), err)
        self.assertEqual(len(self.approvals(plan_request.plan_source.case_name(case))), 1)

    def test_a_person_or_a_role_that_is_not_listed_is_not_asked_for_here(self):
        self.share()
        rc, out, err = self.new(self.case(), who=None)  # no named session: the ordinary case, nothing asked of the plugin
        self.assertEqual(self.server.calls, [])
        self.as_("builder")
        rc, out, err = pb_new(self, self.case(label="b"))
        self.assertEqual(self.server.calls, [])

    def test_values_that_cannot_be_read_are_not_sent(self):
        self.share()
        case = self.case(values="# concept: work-plans/restart-service/plan.md\nnot a value\n")
        rc, out, err = self.new(case)
        self.assertEqual(rc, 1)
        self.assertIn("values.env", err)
        self.assertEqual(self.server.calls, [])


def pb_new(world, case):
    from test_plan import pb
    return pb("new", "--case", case)


# ── the standing agreement of a shared concept (Decision 30): a card the person presses, its record to the plugin ──────────────────────

from test_plan import pb  # noqa: E402
from test_plan_shared_agree import RECORD, Shared  # noqa: E402  (the shared playbook `app-to-b` with its thread, and the fake ai-most)

HEALTH = "GET /plugins/ai-playbooks/api/v1/health"
STANDING = "GET /plugins/ai-playbooks/api/v1/playbooks/app-to-b/standing"
POST_STANDING = "POST /plugins/ai-playbooks/api/v1/playbooks/app-to-b/standing"
DIGEST = "c" * 64


class AskStanding(Shared):
    def view(self, status="none", has_block=True, go="", limit="3 per 1d"):
        out = {"playbook": "app-to-b", "has_block": has_block, "digest": DIGEST, "status": status, "by": ["devops", "builder"]}
        if go:
            out["go"] = go
        if limit:
            out["limit"] = limit
        return out

    def routes_for(self, view, post=None, **over):
        state, _, _ = self.server()
        r = {STANDING: {"stdout": json.dumps(view)}, HEALTH: {"stdout": json.dumps({"status": "ok", "site_url": "https://chat.example.test"})},
             "GET /plugins/ai-playbooks/api/v1/playbooks/app-to-b/agreement": {"stdout": json.dumps(state)}}
        if post is not None:
            r[POST_STANDING] = post
        return dict(api={"routes": r}, **over)

    def test_the_card_names_the_concept_the_state_and_the_digest_and_the_record_goes_to_the_plugin(self):
        ok = {"stdout": json.dumps({"playbook": "app-to-b", "standing": "active", "digest": DIGEST})}
        self.aimost(**self.routes_for(self.view(), ok, confirm_stdout=self.pressed()))
        rc, out, err = pb("autorun-ask", "app-to-b")
        self.assertEqual(rc, 0, err)
        (confirm,) = self.asked()
        self.assertIn("--thread abcdefghijklmnopqrstuvwxyz", confirm)
        self.assertIn("--to alice", confirm)
        spec = json.loads(self.sent().split(confirm + "\n", 1)[1].splitlines()[0])
        self.assertEqual(spec["do"], "give the standing agreement to playbook app-to-b")  # the title the plugin reads
        self.assertEqual(spec["commands"], ["standing playbook app-to-b on digest " + DIGEST])
        self.assertIn("devops, builder", spec["why"])
        (post,) = self.posts()
        self.assertEqual(json.loads(post["body"]), {"record": RECORD, "state": "on"})
        self.assertIn("given by alice", out)
        self.assertEqual([r for r in ps.journal("app-to-b") if r.get("ev") == "approve"], [], "nothing is written here: the plugin holds the row")

    def test_the_description_passes_ai_mosts_own_rules(self):
        import ai_most_confirm_rules
        ok = {"stdout": json.dumps({"playbook": "app-to-b", "standing": "active"})}
        self.aimost(**self.routes_for(self.view(), ok, confirm_stdout=self.pressed()))
        pb("autorun-ask", "app-to-b")
        spec = json.loads(self.sent().split(self.asked()[0] + "\n", 1)[1].splitlines()[0])
        self.assertEqual(ai_most_confirm_rules.check(spec), [])

    def test_the_card_names_the_limit_and_the_go_of_an_approver(self):
        ok = {"stdout": json.dumps({"playbook": "app-to-b", "standing": "active", "digest": DIGEST})}
        self.aimost(**self.routes_for(self.view(), ok, confirm_stdout=self.pressed()))
        self.assertEqual(pb("autorun-ask", "app-to-b")[0], 0)
        spec = json.loads(self.sent().split(self.asked()[0] + "\n", 1)[1].splitlines()[0])
        self.assertIn("Limit: 3 per 1d.", spec["why"])
        self.assertNotIn("no go card", spec["why"])
        self.assertEqual(spec["keeps"], "a run still waits for the go of an approver, and a person's step still waits for the person")
        self.assertIn("go of an approver", spec["steps"][1])

    def test_the_card_names_the_start_conditions(self):
        import ai_most_confirm_rules
        view = dict(self.view(), on=["a check exits non-zero", "an alert in the thread"], **{"for": "5m", "within": "10m", "repeat": "2h"})
        ok = {"stdout": json.dumps({"playbook": "app-to-b", "standing": "active", "digest": DIGEST})}
        self.aimost(**self.routes_for(view, ok, confirm_stdout=self.pressed()))
        self.assertEqual(pb("autorun-ask", "app-to-b")[0], 0)
        spec = json.loads(self.sent().split(self.asked()[0] + "\n", 1)[1].splitlines()[0])
        self.assertEqual(ai_most_confirm_rules.check(spec), [])
        self.assertIn("Starts on its own only when: a check exits non-zero, an alert in the thread — held for 5m, seen within 10m, "
                      "and no other start on its own for 2h.", spec["why"])

    def test_the_card_names_no_go_card_and_no_limit(self):
        import ai_most_confirm_rules
        ok = {"stdout": json.dumps({"playbook": "app-to-b", "standing": "active", "digest": DIGEST})}
        self.aimost(**self.routes_for(self.view(go="none", limit="none"), ok, confirm_stdout=self.pressed()))
        self.assertEqual(pb("autorun-ask", "app-to-b")[0], 0)
        spec = json.loads(self.sent().split(self.asked()[0] + "\n", 1)[1].splitlines()[0])
        self.assertEqual(ai_most_confirm_rules.check(spec), [])
        self.assertIn("Limit: none.", spec["why"])
        self.assertIn("no go card: the runs the standing agreement allows start on their own", spec["why"])
        self.assertEqual(spec["keeps"], "a run of an autorun role starts without a go card (go: none), and a person's step still waits for the person")
        self.assertNotIn("go of an approver", " ".join(spec["steps"]))

    def test_off_asks_for_the_withdrawal_and_a_given_agreement_is_not_asked_again(self):
        ok = {"stdout": json.dumps({"playbook": "app-to-b", "standing": "withdrawn", "withdrawn": 1})}
        self.aimost(**self.routes_for(self.view("active"), ok, confirm_stdout=self.pressed()))
        self.assertEqual(pb("autorun-ask", "app-to-b", "off")[0], 0)
        spec = json.loads(self.sent().split(self.asked()[0] + "\n", 1)[1].splitlines()[0])
        self.assertEqual((spec["do"], spec["commands"]), ("withdraw the standing agreement of playbook app-to-b", ["standing playbook app-to-b off digest " + DIGEST]))
        self.assertEqual(json.loads(self.posts()[0]["body"])["state"], "off")
        asked = len(self.asked())
        self.aimost(**self.routes_for(self.view("active")))
        rc, out, err = pb("autorun-ask", "app-to-b")
        self.assertEqual((rc, len(self.asked())), (0, asked))
        self.assertIn("given already", out)

    def test_a_no_a_missing_record_and_a_plugin_that_refuses_give_nothing(self):
        self.aimost(rc=1, **self.routes_for(self.view(), confirm_stdout=json.dumps({"id": "c0ffee01", "answer": "no", "by": "alice", "user_id": "u1"})))
        self.assertEqual(pb("autorun-ask", "app-to-b")[0], 1)
        self.aimost(**self.routes_for(self.view(), confirm_stdout=json.dumps({"id": "c0ffee01", "answer": "yes", "by": "alice", "user_id": "u1"})))
        rc, out, err = pb("autorun-ask", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("did not hand over the id of the edge's press record", err)
        refused = {"rc": 1, "stdout": json.dumps({"error": "mallory is not among the approvers of this playbook"})}
        self.aimost(**self.routes_for(self.view(), refused, confirm_stdout=self.pressed()))
        rc, out, err = pb("autorun-ask", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("not given — the server refused: mallory is not among the approvers", err)

    def test_an_answer_that_is_not_a_yes_and_a_declined_card_send_no_record(self):
        for rc, answer in ((0, "no"), (1, "no")):
            self.aimost(rc=rc, **self.routes_for(self.view(), {"stdout": "{}"}, confirm_stdout=self.pressed(answer=answer)))
            code, out, err = pb("autorun-ask", "app-to-b")
            self.assertEqual(code, 1, (rc, answer))
            self.assertIn("not given (" if rc else "not given:", err)  # a declined card is said as declined, a yes with no record as that
        self.assertEqual(self.posts(), [], "a press that is not a yes sends nothing to the plugin")

    def test_a_page_link_that_does_not_fit_the_card_is_dropped_and_the_card_goes_out(self):
        conf = self.routes_for(self.view(), {"stdout": json.dumps({"playbook": "app-to-b", "standing": "active"})}, confirm_stdout=self.pressed())
        conf["api"]["routes"][HEALTH] = {"stdout": json.dumps({"site_url": "https://" + "x" * 500})}  # a link of over 200 characters is no link
        self.aimost(**conf)
        self.assertEqual(pb("autorun-ask", "app-to-b")[0], 0)
        spec = json.loads(self.sent().split(self.asked()[0] + "\n", 1)[1].splitlines()[0])
        self.assertIn("Read the concept first: the plugin's page.", spec["why"])
        self.assertNotIn("/plug/", spec["why"])

    def test_a_plan_with_no_block_a_playbook_never_shared_and_a_silent_server_ask_nothing(self):
        self.aimost(**self.routes_for(self.view(has_block=False)))
        rc, out, err = pb("autorun-ask", "app-to-b")
        self.assertEqual((rc, self.asked()), (1, []))
        self.assertIn("no readable autorun block", err)
        self.assertIn("aipb playbook new app-to-b --concept <playbook.md> --values <values.env>", err)  # how to share the concept
        self.assertIn("aipb playbook share app-to-b", err)
        os.remove(self.marker)
        rc, out, err = pb("autorun-ask", "app-to-b")
        self.assertEqual((rc, self.asked()), (1, []))
        self.assertIn("never shared", err)
