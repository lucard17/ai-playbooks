"""playbook-plugin-run, slice 2 (the trigger): `aipb playbook new --case` of a concept the plugin holds asks the plugin for a run — it
does not make a local one — and prints that the run waits for its go; a refusal of the plugin is the reason and exit 1."""

import json
import os
from unittest import mock

from aipb import bridge, plan_request
from aipb import plan_store as ps
from test_plan_autorun import NAME, Autorun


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


class Request(Autorun):
    def setUp(self):
        super().setUp()
        self.server = Server()
        patch = mock.patch.object(bridge, "api", self.server)
        patch.start()
        self.addCleanup(patch.stop)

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
        (method, route, body), = self.server.calls
        self.assertEqual((method, route), ("POST", "/api/v1/playbooks/%s/runs" % NAME))
        self.assertEqual(body, {"values": {"HOST": "host-a", "SERVICE": "api", "REASON": "health-check-red"}})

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

    def test_a_plugin_that_does_not_answer_is_no_fallback_to_a_local_run(self):
        self.share()
        self.server.answer = ("server", {})
        case = self.case()
        rc, out, err = self.new(case)
        self.assertEqual(rc, 1)
        self.assertIn("refused", err)
        self.assertIsNone(ps.read(plan_request.plan_source.case_name(case))[0])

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
