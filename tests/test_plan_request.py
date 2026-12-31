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
        rc, out, err = self.new(self.case(), "--on=2", "--since", "6m", "--seen=1m")
        self.assertEqual((rc, err), (0, ""))
        (method, route, body), = [c for c in self.server.calls if c[1] != "/api/v1/health"]
        self.assertEqual((method, route), ("POST", "/api/v1/playbooks/%s/runs" % NAME))
        self.assertEqual((body["on"], body["since"], body["seen"]), (2, 360, 60))
        self.assertEqual(body["values"], {"HOST": "host-a", "SERVICE": "api", "REASON": "health-check-red"})

    def test_bad_start_flags_are_usage_errors_before_any_call(self):
        self.share()
        for argv, want in ((("--on", "0"), "--on is the number of a start: condition: 1, 2, …"),
                           (("--on",), "--on needs a value (use --on=<value> when the value starts with --)"),
                           (("--on", "--since", "6m"), "--on needs a value (use --on=<value> when the value starts with --)"),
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
        self.assertEqual((rc, [c for c in self.server.calls if c[0] != "GET"]), (0, []), err)  # the plugin is only asked whether it holds the playbook (D80)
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
        self.assertEqual((rc, [c for c in self.server.calls if c[0] != "GET"]), (0, []), err)  # the plugin is only asked whether it holds the playbook (D80)
        self.assertEqual(len(self.approvals(plan_request.plan_source.case_name(case))), 1)

    def test_a_person_or_a_role_that_is_not_listed_is_not_asked_for_here(self):
        self.share()
        rc, out, err = self.new(self.case(), who=None)  # no named session: no run is asked for; the plugin is only asked whether it takes the run (D80)
        self.assertEqual([c for c in self.server.calls if c[0] == "POST"], [])
        self.as_("builder")
        rc, out, err = pb_new(self, self.case(label="b"))
        self.assertEqual([c for c in self.server.calls if c[0] == "POST"], [])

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


# ── the standing agreement of a shared concept (Decision 30, D63): the plugin orders the card in the playbook's thread ────────────

from test_plan import pb  # noqa: E402
from test_plan_shared_agree import Shared  # noqa: E402  (the shared playbook `app-to-b` with its thread)

HEALTH = "GET /plugins/ai-playbooks/api/v1/health"
STANDING = "GET /plugins/ai-playbooks/api/v1/playbooks/app-to-b/standing"
STANDING_CARD = "POST /plugins/ai-playbooks/api/v1/playbooks/app-to-b/standing/card"
DIGEST = "c" * 64


class AskStanding(Shared):
    def view(self, status="none", has_block=True, go="", limit="3 per 1d", term_secs=0, term=""):
        out = {"playbook": "app-to-b", "has_block": has_block, "digest": DIGEST, "status": status, "by": ["devops", "builder"]}
        if go:
            out["go"] = go
        if limit:
            out["limit"] = limit
        if term_secs:
            out["term_secs"], out["term"] = term_secs, term
        return out

    def routes_for(self, view, card=None, **over):
        r = {STANDING: {"stdout": json.dumps(view)}, HEALTH: {"stdout": json.dumps({"status": "ok", "site_url": "https://chat.example.test"})}}
        if card is not None:
            r[STANDING_CARD] = card
        return dict(api={"routes": r}, **over)

    def card_posts(self):
        return [json.loads(c["body"]) for c in self.posts() if c["args"][2].endswith("/standing/card")]

    def test_the_card_is_ordered_by_the_plugin_and_nothing_is_written_here(self):
        ok = {"stdout": json.dumps({"playbook": "app-to-b", "state": "on", "card": "card1", "digest": DIGEST})}
        self.aimost(**self.routes_for(self.view(), ok))
        rc, out, err = pb("autorun-ask", "app-to-b")
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.card_posts(), [{"state": "on", "thread": "abcdefghijklmnopqrstuvwxyz"}])
        self.assertNotIn("confirm", self.sent(), "the plugin orders the card: ai-most's confirm is not called")
        self.assertIn("the card is ordered in the thread of app-to-b", out)
        self.assertIn("the person presses it", out)
        self.assertIn("aipb playbook concepts / aipb playbook show app-to-b", out)
        self.assertIn("/plug/ai-playbooks/app-to-b", out)
        self.assertEqual([r for r in ps.journal("app-to-b") if r.get("ev") == "approve"], [], "nothing is written here: the plugin holds the row")

    def test_off_orders_the_withdraw_card_and_a_given_or_withdrawn_agreement_is_not_asked_again(self):
        ok = {"stdout": json.dumps({"playbook": "app-to-b", "state": "off", "card": "card2"})}
        self.aimost(**self.routes_for(self.view("active"), ok))
        self.assertEqual(pb("autorun-ask", "app-to-b", "off")[0], 0)
        self.assertEqual(self.card_posts(), [{"state": "off", "thread": "abcdefghijklmnopqrstuvwxyz"}])
        before = len(self.api_calls())
        self.aimost(**self.routes_for(self.view("active")))
        rc, out, err = pb("autorun-ask", "app-to-b")
        self.assertEqual((rc, len(self.api_calls())), (0, before + 1))  # only the read of the standing view
        self.assertIn("given already", out)
        before = len(self.card_posts())
        self.aimost(**self.routes_for(self.view("withdrawn")))
        rc, out, err = pb("autorun-ask", "app-to-b", "off")
        self.assertEqual((rc, len(self.card_posts())), (0, before))
        self.assertIn("not given", out)

    def test_on_with_a_term_prints_the_term_and_the_ladder_of_the_card(self):
        ok = {"stdout": json.dumps({"playbook": "app-to-b", "state": "on", "card": "card3"})}
        self.aimost(**self.routes_for(self.view(term_secs=43200, term="12h"), ok))
        rc, out, err = pb("autorun-ask", "app-to-b")
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.card_posts(), [{"state": "on", "thread": "abcdefghijklmnopqrstuvwxyz"}])
        self.assertIn("the card asks for how long: the term in the text is up to 12h", out)
        self.assertIn("30m, 1h, 2h, 4h, 8h, 12h", out)

    def test_a_term_shorter_than_every_step_is_named_in_the_text_of_a_confirm_card(self):
        ok = {"stdout": json.dumps({"playbook": "app-to-b", "state": "on", "card": "card4"})}
        self.aimost(**self.routes_for(self.view(term_secs=300, term="5m"), ok))
        rc, out, err = pb("autorun-ask", "app-to-b")
        self.assertEqual(rc, 0, err)
        self.assertIn("the card names the term in its text: up to 5m", out)
        self.assertNotIn("the card asks for how long", out)

    def test_the_servers_refusal_is_printed_and_returns_one(self):
        refused = {"rc": 1, "stdout": json.dumps({"error": "no standing agreement to withdraw"})}
        self.aimost(**self.routes_for(self.view("active"), refused))
        rc, out, err = pb("autorun-ask", "app-to-b", "off")
        self.assertEqual(rc, 1)
        self.assertIn("no standing agreement to withdraw", err)

    def test_an_open_card_of_the_same_digest_is_got_back_and_the_cli_links_it(self):
        link = "https://chat.example.test/_redirect/pl/card1"
        ok = {"stdout": json.dumps({"playbook": "app-to-b", "state": "on", "card": "card1", "link": link,
                                    "digest": DIGEST, "term_secs": 0, "term": "", "existing": True})}
        self.aimost(**self.routes_for(self.view("withdrawn"), ok))
        rc, out, err = pb("autorun-ask", "app-to-b")
        self.assertEqual(rc, 0, err)
        self.assertIn("open already", out)
        self.assertIn("no second card", out)
        self.assertIn(link, out)
        self.assertNotIn("the card is ordered in the thread", out)
        self.assertEqual(len(self.card_posts()), 1)

    def test_a_plan_with_no_block_a_playbook_never_shared_and_a_silent_server_order_nothing(self):
        self.aimost(**self.routes_for(self.view(has_block=False)))
        rc, out, err = pb("autorun-ask", "app-to-b")
        self.assertEqual((rc, self.card_posts()), (1, []))
        self.assertIn("no readable autorun block", err)
        self.assertIn("aipb playbook new app-to-b --concept <playbook.md> --values <values.env>", err)  # how to share the concept
        self.assertIn("aipb playbook share app-to-b", err)
        os.remove(self.marker)
        rc, out, err = pb("autorun-ask", "app-to-b")
        self.assertEqual((rc, self.card_posts()), (1, []))
        self.assertIn("never shared", err)


# ── grants of a set of playbooks (D64): the role's own bot orders the card in a thread by `aipb playbook grant-ask` ─────────────

from helpers import Isolated  # noqa: E402

GRANTS = "GET /plugins/ai-playbooks/api/v1/grants"
GRANT_CARD = "POST /plugins/ai-playbooks/api/v1/grants/card"
TID = "abcdefghijklmnopqrstuvwxyz"


class GrantAsk(Isolated):
    def routes(self, card=None, grants=None, **extra):
        r = {}
        if card is not None:
            r[GRANT_CARD] = card
        if grants is not None:
            r[GRANTS] = grants
        return dict(api={"routes": r}, **extra)

    def card_bodies(self):
        return [json.loads(c["body"]) for c in self.api_calls() if c["args"][1] == "POST"]

    def test_on_orders_the_card_for_the_roles_set_and_prints_the_set_ladder_and_link(self):
        items = [{"playbook": "a", "digest": "a" * 64, "title": "roll"},
                 {"playbook": "b", "digest": "b" * 64, "title": "deploy"}]
        ok = {"stdout": json.dumps({"card": "c1", "link": "https://chat.example.test/plug/ai-playbooks/grant/1", "role": "dev",
                                    "kind": "tag", "value": "release", "term": "12h", "term_secs": 43200,
                                    "set_digest": "abcdef1234567890", "items": items})}
        self.aimost(**self.routes(card=ok))
        rc, out, err = pb("grant-ask", "--role", "dev", "--tag", "release", "--term", "12h", "--thread", TID)
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.card_bodies(), [{"state": "on", "role": "dev", "kind": "tag", "value": "release",
                                               "term": "12h", "thread": TID}])
        self.assertNotIn("confirm", self.sent(), "the plugin orders the card: ai-most's confirm is not called")
        self.assertIn("the card is ordered in the thread", out)
        self.assertIn("aipb playbook grants --role dev", out)
        self.assertIn("the card asks for how long: up to 12h", out)
        self.assertIn("30m, 1h, 2h, 4h, 8h, 12h", out)
        self.assertIn("the set: 2 playbooks set abcdef123456: a (aaaaaaaa) roll; b (bbbbbbbb) deploy", out)
        self.assertIn("https://chat.example.test/plug/ai-playbooks/grant/1", out)

    def test_the_role_defaults_to_this_sessions_role_and_names_are_sorted_and_trimmed(self):
        ok = {"stdout": json.dumps({"card": "c1", "link": "", "role": "ops", "kind": "names", "value": "a,b",
                                    "term": "5m", "term_secs": 300, "set_digest": "x", "items": []})}
        os.environ["AIMOST_ROLE"] = "ops:tab"
        self.addCleanup(os.environ.pop, "AIMOST_ROLE", None)
        self.aimost(**self.routes(card=ok))
        rc, out, err = pb("grant-ask", "--name", " b , a ", "--term", "5m", "--thread", "https://chat.example.test/team/pl/" + TID)
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.card_bodies(), [{"state": "on", "role": "ops", "kind": "names", "value": "a,b",
                                               "term": "5m", "thread": TID}])
        self.assertIn("the card names the term 5m in its text: up to 5m", out)
        self.assertNotIn("the card asks for how long", out)

    def test_a_folder_selector_goes_as_given(self):
        ok = {"stdout": json.dumps({"card": "c1", "role": "dev", "kind": "folder", "value": "playbooks/*", "term": "2d",
                                    "term_secs": 172800, "set_digest": "x", "items": []})}
        self.aimost(**self.routes(card=ok))
        rc, out, err = pb("grant-ask", "--role", "dev", "--folder", "playbooks/*", "--term", "2d", "--thread", TID)
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.card_bodies()[0]["kind"], "folder")
        self.assertEqual(self.card_bodies()[0]["value"], "playbooks/*")

    def test_off_orders_the_withdraw_card_of_the_grant(self):
        ok = {"stdout": json.dumps({"card": "c2", "link": "https://chat.example.test/plug/ai-playbooks/grant/7", "grant": 7,
                                    "role": "dev", "kind": "tag", "value": "release", "state": "off"})}
        self.aimost(**self.routes(card=ok))
        rc, out, err = pb("grant-ask", "--off", "7", "--thread", TID)
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.card_bodies(), [{"state": "off", "grant": 7, "thread": TID}])
        self.assertIn("withdraws the right #7", out)
        self.assertIn("https://chat.example.test/plug/ai-playbooks/grant/7", out)

    def test_usage_errors_order_nothing_and_return_two(self):
        self.aimost(**self.routes(card={"stdout": "{}"}))
        cases = [
            (["--role", "dev", "--tag", "release", "--folder", "x", "--term", "12h", "--thread", TID], "needs one selector"),
            (["--role", "dev", "--term", "12h", "--thread", TID], "needs one selector"),
            (["--role", "dev", "--tag", "release", "--term", "8d", "--thread", TID], "at most 7d"),
            (["--role", "dev", "--tag", "release", "--term", "0h", "--thread", TID], "at most 7d"),
            (["--role", "dev", "--tag", "release", "--term", "soon", "--thread", TID], "at most 7d"),
            (["--role", "dev", "--tag", "release", "--term", "12h"], "needs a thread"),
            (["--role", "dev", "--tag", "release", "--term", "12h", "--thread", "not a post"], "not the id of a post"),
            (["--tag", "release", "--term", "12h", "--thread", TID], "needs --role"),
            (["--role", "dev", "--name", "a,,b", "--term", "12h", "--thread", TID], "playbook names separated by commas"),
            (["--role", "dev", "--name", "Bad_Name", "--term", "12h", "--thread", TID], "playbook names separated by commas"),
            (["--role", "dev", "--tag", "Bad Tag", "--term", "12h", "--thread", TID], "tag: a tag name"),
            (["--role", "dev", "--folder", "/etc/*", "--term", "12h", "--thread", TID], "folder:"),
            (["--role", "dev", "--folder", "a/../b", "--term", "12h", "--thread", TID], "folder:"),
            (["--off", "0", "--thread", TID], "a number"),
            (["--off", "x", "--thread", TID], "a number"),
            (["--off", "3", "--role", "dev", "--thread", TID], "only --off <id> and --thread <post>"),
        ]
        for args, want in cases:
            rc, out, err = pb("grant-ask", *args)
            self.assertEqual(rc, 2, (args, err))
            self.assertIn(want, err, args)
        self.assertEqual(self.api_calls(), [], "nothing was sent to the server")

    def test_the_servers_refusal_is_printed_and_returns_one(self):
        refused = {"rc": 1, "stdout": json.dumps({"error": "no playbooks match tag:release for role dev"})}
        self.aimost(**self.routes(card=refused))
        rc, out, err = pb("grant-ask", "--role", "dev", "--tag", "release", "--term", "12h", "--thread", TID)
        self.assertEqual(rc, 1)
        self.assertIn("no playbooks match tag:release for role dev", err)

    def test_a_term_over_seven_days_is_refused_and_seven_days_passes(self):
        ok = {"stdout": json.dumps({"card": "c1", "role": "r", "kind": "tag", "value": "t", "term": "7d",
                                    "term_secs": 604800, "set_digest": "x", "items": []})}
        self.aimost(**self.routes(card=ok))
        rc, out, err = pb("grant-ask", "--role", "r", "--tag", "t", "--term", "8d", "--thread", TID)
        self.assertEqual((rc, self.card_bodies()), (2, []))
        self.assertIn("term: a duration like 12h, 2d (m, h, d); at most 7d", err)
        rc, out, err = pb("grant-ask", "--role", "r", "--tag", "t", "--term", "7d", "--thread", TID)
        self.assertEqual((rc, err), (0, ""))
        self.assertEqual(self.card_bodies(), [{"state": "on", "role": "r", "kind": "tag", "value": "t",
                                               "term": "7d", "thread": TID}])

    def test_grants_lists_the_grants_and_filters_by_role(self):
        row = {"id": 3, "role": "dev", "kind": "tag", "value": "release", "state": "active", "given_by": "alice",
               "term": "12h", "until": 1796000000, "items": []}
        self.aimost(**self.routes(grants={"stdout": json.dumps([row])}))
        self.aimost(api={"routes": {GRANTS: {"stdout": json.dumps([row])}, GRANTS + "?role=dev": {"stdout": json.dumps([row])}}})
        rc, out, err = pb("grants")
        self.assertEqual(rc, 0, err)
        self.assertIn("#3 dev tag:release active given by @alice term 12h until 1796000000", out)
        self.assertEqual(self.api_calls()[0]["args"][2], "/plugins/ai-playbooks/api/v1/grants")
        rc, out, err = pb("grants", "--role", "dev")
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.api_calls()[1]["args"][2], "/plugins/ai-playbooks/api/v1/grants?role=dev")
        self.aimost(api={"routes": {GRANTS + "?role=dev": {"stdout": "[]"}}})
        rc, out, err = pb("grants", "--role", "dev")
        self.assertEqual(rc, 0, err)
        self.assertIn("no grants of playbooks for role dev", out)
        rc, out, err = pb("grants", "--what")
        self.assertEqual(rc, 2)

    def test_grants_prints_the_servers_refusal_and_returns_one(self):
        self.aimost(api={"routes": {GRANTS + "?role=dev": {"rc": 1, "stdout": json.dumps({"error": "bad role"})}}})
        rc, out, err = pb("grants", "--role", "dev")
        self.assertEqual(rc, 1)
        self.assertIn("bad role", err)

    def test_equals_values_and_empty_equals_are_handled(self):
        ok = {"stdout": json.dumps({"card": "c1", "link": "", "role": "dev", "kind": "tag", "value": "release",
                                    "term": "12h", "term_secs": 43200, "set_digest": "x", "items": []})}
        self.aimost(**self.routes(card=ok))
        rc, out, err = pb("grant-ask", "--role=dev", "--tag=release", "--term=12h", "--thread=" + TID)
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.card_bodies(), [{"state": "on", "role": "dev", "kind": "tag", "value": "release",
                                               "term": "12h", "thread": TID}])
        self.aimost(api={"routes": {GRANTS + "?role=dev": {"stdout": json.dumps([{"id": 1, "role": "dev", "kind": "tag",
                                                                                 "value": "release", "state": "active", "given_by": "alice"}])}}})
        rc, out, err = pb("grants", "--role=dev")
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.api_calls()[-1]["args"][2], "/plugins/ai-playbooks/api/v1/grants?role=dev")
        for args in (("grant-ask", "--role="), ("grant-ask", "--role", "--tag=x"), ("grants", "--role="), ("grants", "--role", "--tag=x")):
            rc, out, err = pb(*args)
            self.assertEqual(rc, 2, (args, err))
            self.assertIn("--role needs a value", err)
