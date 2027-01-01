"""playbook-mattermost, stage 3a: the runs of a shared playbook are mirrored to the plugin, and only reported — the local journal
stays the authority, and a plugin that is not there never changes what a local command does."""

import json
import re
import os
import time
from unittest import mock

from aipb import bridge, plan, plan_runs
from aipb import plan_store as ps
from test_plan import EXAMPLE, PlanWorld, pb
from test_plan_shared_agree import Shared

NAME = "delivery"


class Plugin:
    """The plugin's rule for a run's events (mattermost-plugin/server/store.go, planRunAppend), as a stand-in for `bridge.api`."""

    def __init__(self):
        self.runs, self.calls, self.down, self.refuse, self.proxy = {}, [], False, None, False
        self.cap, self.max_body, self.max_runs = None, 2 << 20, None  # events a run holds, bytes of a body, runs a playbook holds

    def __call__(self, cfg, method, route, body=None, timeout=20, grace=10):
        if route.endswith("/adopt") or route.endswith("/marks"):  # the plugin of the mirror: no route of the slice "authority" yet
            return bridge.ApiResult("client", json.dumps({"error": "not found"}), "aimost api: HTTP 404")
        self.calls.append((method, route, json.loads(body) if body else None))
        if "/runs/" not in route:  # the agreement of a shared playbook: not this stand-in's business
            return bridge.ApiResult("server", err="no answer")
        if self.down:
            return bridge.ApiResult("server", err="no answer")
        if self.refuse:
            return bridge.ApiResult("client", json.dumps({"error": self.refuse}))
        run = route.split("/")[6]
        if len(body.encode("utf-8")) > self.max_body:
            if self.proxy:  # a proxy in front of the plugin: the status and a page, no reason in JSON
                return bridge.ApiResult("client", "<html>Request Entity Too Large</html>", "aimost api: HTTP 413")
            return bridge.ApiResult("client", json.dumps({"error": "too big", "reason": "too-big"}))
        if run not in self.runs and self.max_runs is not None and len(self.runs) >= self.max_runs:
            return bridge.ApiResult("client", json.dumps({"error": "too many runs", "reason": "too-many-runs"}))
        stored = self.runs.setdefault(run, [])
        fresh = []
        for e in json.loads(body)["events"]:
            nxt = len(stored) + len(fresh)
            if e["seq"] == nxt and self.cap is not None and nxt >= self.cap:  # the place after the last one it may hold
                return bridge.ApiResult("client", json.dumps({"error": "full", "reason": "full", "next": len(stored)}))
            if e["seq"] < nxt and e["seq"] < len(stored):
                if stored[e["seq"]] != e:
                    return bridge.ApiResult("client", json.dumps({"error": "x", "reason": "conflict", "seq": e["seq"], "next": len(stored)}))
            elif e["seq"] == nxt:
                fresh.append(e)
            else:
                return bridge.ApiResult("client", json.dumps({"error": "x", "reason": "gap", "next": nxt if not fresh else len(stored)}))
        stored.extend(fresh)
        return bridge.ApiResult("ok", json.dumps({"run": run, "next": len(stored)}))

    def sent_events(self):
        return [e for runs in self.runs.values() for e in runs]


class Mirror(PlanWorld):
    def setUp(self):
        super().setUp()
        self.plugin = Plugin()
        self.api_patch = mock.patch.object(bridge, "api", self.plugin)
        self.api_patch.start()
        self.addCleanup(self.api_patch.stop)
        os.environ["AIPB_NOW"] = "1000000"

    def share(self, name=NAME, version=1):
        with open(ps.path(name, "shared.json"), "w") as f:
            json.dump({"plugin": "ai-playbooks", "version": version, "page": "/plug/ai-playbooks/" + name}, f)

    def run_json(self):
        with open(ps.path(NAME, "run.json")) as f:
            return json.load(f)

    def mark(self, **kw):
        return ps.append(NAME, dict({"ev": "start", "step": 1, "by": "builder", "sha": "s1"}, **kw))

    def stderr(self, fn):
        import io
        from contextlib import redirect_stderr
        err = io.StringIO()
        with redirect_stderr(err):
            fn()
        return err.getvalue()


class Sending(Mirror):
    def test_a_playbook_that_is_not_shared_sends_nothing_says_nothing_and_makes_no_run(self):
        self.assertEqual(self.stderr(self.mark), "")
        self.assertEqual(plan_runs.mirror({}, NAME, force=True), 0)
        self.assertEqual(self.plugin.calls, [])
        self.assertIsNone(plan_runs.run_id(NAME))
        self.assertFalse(os.path.exists(ps.path(NAME, "run.json")))
        # a marker that names no version is not a share the server took
        with open(ps.path(NAME, "shared.json"), "w") as f:
            json.dump({"plugin": "ai-playbooks", "page": "/p"}, f)
        self.assertEqual(self.stderr(self.mark), "")
        self.assertEqual(self.plugin.calls, [])

    def test_every_line_of_a_shared_journal_goes_with_its_place(self):
        self.share()
        self.mark()
        self.mark(ev="done", proof="built", step=1)
        (run,) = self.plugin.runs
        events = self.plugin.runs[run]
        self.assertEqual([e["seq"] for e in events], [0, 1])
        self.assertEqual((events[0]["ev"], events[0]["by"], events[0]["step"]), ("start", "builder", "1"))
        self.assertEqual((events[1]["ev"], events[1]["proof"]), ("done", "built"))
        self.assertTrue(events[1]["ts"] > 0 and events[1]["t"])
        method, route, body = self.plugin.calls[0]
        self.assertEqual((method, route), ("POST", "/api/v1/playbooks/%s/runs/%s/events" % (NAME, run)))
        self.assertEqual(body["version"], 1)
        self.assertEqual(plan_runs.run_id(NAME), run)  # the id is kept beside the journal
        self.assertEqual(self.run_json()["acked"], 2)

    def test_a_wait_mark_is_mirrored_like_any_mark(self):
        self.share()
        self.assertIn("wait", ps.MARK_EVS)
        self.assertEqual(plan_runs.MARK_EVS, ps.MARK_EVS)
        self.mark(ev="wait", why="require: host-b is up")
        (event,) = self.plugin.sent_events()
        self.assertEqual((event["ev"], event["step"], event["why"]), ("wait", "1", "require: host-b is up"))

    def test_a_mirrored_variant_mark_keeps_its_attempt_and_round(self):
        self.share()
        self.mark(ev="start", value="fresh", attempt=2, round=3, why="second try")
        (event,) = self.plugin.sent_events()
        self.assertEqual((event["attempt"], event["round"], event["value"]), (2, 3, "fresh"))

    def test_one_run_id_per_journal(self):
        self.share()
        for _ in range(3):
            self.mark()
        self.assertEqual(len(self.plugin.runs), 1)
        self.assertEqual(len(self.plugin.calls), 3)  # one line each, none sent twice
        self.assertEqual([len(c[2]["events"]) for c in self.plugin.calls], [1, 1, 1])

    def test_the_lines_the_journal_had_before_it_was_shared_go_with_the_share(self):
        self.mark()
        self.mark(ev="done", proof="p")
        self.assertEqual(self.plugin.calls, [])
        self.share()
        self.assertEqual(plan_runs.mirror({}, NAME, force=True), 2)
        self.assertEqual(len(self.plugin.sent_events()), 2)

    def test_the_share_command_sends_the_journal_it_finds(self):
        from aipb import plan_share
        self.mark()
        self.mark(ev="done", proof="p")
        body = {"playbook": NAME, "version": 3, "created": True, "page": "/plug/ai-playbooks/" + NAME}
        shared = bridge.ApiResult("ok", json.dumps(body))
        runs = self.plugin
        with mock.patch.object(bridge, "api", lambda cfg, m, route, *a, **k: shared if route.endswith("/versions") else runs(cfg, m, route, *a, **k)):
            rc, out, err = pb("share", NAME)
        self.assertEqual(rc, 0, err)
        self.assertEqual(len(self.plugin.sent_events()), 2)
        self.assertEqual(self.plugin.calls[0][2]["version"], 3)  # the version the share has just made
        self.assertIn("2 journal line(s)", out)

    def test_a_share_does_not_wait_out_the_back_off_of_an_earlier_failure(self):
        self.share()
        self.plugin.down = True
        self.stderr(self.mark)  # a failure a moment ago
        self.plugin.down = False
        shared = bridge.ApiResult("ok", json.dumps({"playbook": NAME, "version": 1, "created": False, "page": "/p"}))
        runs = self.plugin
        with mock.patch.object(bridge, "api", lambda cfg, m, route, *a, **k: shared if route.endswith("/versions") else runs(cfg, m, route, *a, **k)):
            rc, out, err = pb("share", NAME)
        self.assertEqual(rc, 0, err)
        self.assertEqual(len(self.plugin.sent_events()), 1)

    def test_a_share_that_finds_no_journal_prints_nothing_about_runs(self):
        from aipb import plan_share
        self.assertEqual(plan_runs.mirror({}, NAME, force=True), 0)
        self.share()
        self.assertEqual(plan_runs.mirror({}, NAME, force=True), 0)
        self.assertEqual(self.plugin.calls, [])

    def test_the_wire_form_cuts_long_fields_the_same_way_each_time(self):
        rec = {"ev": "done", "step": 2, "proof": "x" * 5000, "by": "b" * 300, "ts": 12.5, "files": {"a": 1}, "t": "T"}
        w = plan_runs.wire(7, rec)
        self.assertEqual((w["seq"], w["step"], w["ts"], len(w["proof"]), len(w["by"])), (7, "2", 12.5, 4000, 200))
        self.assertNotIn("files", w)
        self.assertEqual(w, plan_runs.wire(7, rec))
        self.assertEqual(plan_runs.wire(0, {"ev": "go"})["step"], "")
        self.assertEqual(plan_runs.wire(0, {"ev": "go", "ts": "x"})["ts"], 0.0)

    def test_batches_are_cut_at_the_limit(self):
        self.share()
        for _ in range(plan_runs.BATCH + 5):
            with open(ps.path(NAME, "journal.jsonl"), "a") as f:  # written without the mirror: a journal that grew while it was away
                f.write(json.dumps({"ev": "notified", "t": "t", "ts": 1.0}) + "\n")
        self.assertEqual(plan_runs.mirror({}, NAME, force=True), plan_runs.BATCH + 5)
        self.assertEqual([len(c[2]["events"]) for c in self.plugin.calls], [plan_runs.BATCH, 5])


class Wire(Mirror):
    def test_lengths_are_counted_in_characters_as_the_plugin_counts_them(self):
        w = plan_runs.wire(0, {"ev": "done", "proof": "ж" * 5000, "why": "ж" * 4001, "by": "ж" * 300, "step": "ж" * 201})
        self.assertEqual((len(w["proof"]), len(w["why"]), len(w["by"]), len(w["step"])), (4000, 4000, 200, 200))
        self.assertEqual(len(w["proof"].encode()), 8000)  # more bytes than the limit: the plugin counts characters
        short = plan_runs.wire(0, {"ev": "done", "proof": "ж" * 4000, "by": "ж" * 200})
        self.assertEqual((len(short["proof"]), len(short["by"])), (4000, 200))  # at the limit nothing is cut

    def test_control_characters_are_taken_out_and_line_feeds_and_tabs_stay(self):
        w = plan_runs.wire(0, {"ev": "done", "proof": "a\x00b\x1bc\rd\ne\tf\x7fg\x1fh", "by": "x\x00"})
        self.assertEqual((w["proof"], w["by"]), ("abcd\ne\tfgh", "x"))
        self.assertEqual(plan_runs.wire(0, {"ev": "go", "step": "1\x00"})["step"], "1")

    def test_attempt_and_round_are_numbers_on_the_wire(self):
        w = plan_runs.wire(0, {"ev": "start", "step": "0100-install", "attempt": 2, "round": 3, "value": "fresh"})
        self.assertEqual((w["attempt"], w["round"], w["value"]), (2, 3, "fresh"))
        self.assertIsInstance(w["attempt"], int)
        plain = plan_runs.wire(0, {"ev": "done", "step": "1"})
        self.assertNotIn("attempt", plain)
        self.assertNotIn("round", plain)


class Budget(Mirror):
    def test_an_append_sends_one_request_and_watch_the_rest(self):
        self.share()
        with open(ps.path(NAME, "journal.jsonl"), "w") as f:  # a journal that grew while the mirror was away
            for _ in range(2 * plan_runs.BATCH + 50):
                f.write(json.dumps({"ev": "notified", "t": "t", "ts": 1.0}) + "\n")
        self.mark()  # one more line, and an append
        self.assertEqual(len(self.plugin.calls), 1)
        self.assertEqual(len(self.plugin.calls[0][2]["events"]), plan_runs.BATCH)
        self.assertEqual(plan_runs.mirror({}, NAME, force=True), 2 * plan_runs.BATCH + 51 - plan_runs.BATCH)
        self.assertEqual(len(self.plugin.sent_events()), 2 * plan_runs.BATCH + 51)

    def test_an_append_that_must_recover_makes_two_requests_at_most(self):
        self.share()
        for _ in range(3):
            self.mark()
        gaps = [bridge.ApiResult("client", json.dumps({"error": "x", "reason": "gap", "next": n})) for n in (0, 1, 0)]
        calls = []

        def api(cfg, method, route, body=None, timeout=20, grace=10):
            calls.append(route)
            return gaps.pop(0)
        os.environ["AIPB_NOW"] = str(float(os.environ["AIPB_NOW"]) + 1000)
        with mock.patch.object(bridge, "api", api):
            self.stderr(self.mark)
        self.assertEqual(len(calls), 2)  # the third answer is left for the next append or for watch

    def test_a_request_is_told_a_short_time_and_killed_soon_after(self):
        self.share()
        seen = {}

        def api(cfg, method, route, body=None, timeout=20, grace=10):
            seen.update(timeout=timeout, grace=grace)
            return self.plugin(cfg, method, route, body, timeout, grace)
        with mock.patch.object(bridge, "api", api):
            self.mark()
        self.assertEqual((seen["timeout"], seen["grace"]), (plan_runs.TIMEOUT, plan_runs.GRACE))

    def test_the_real_call_gives_the_process_the_grace_it_is_told(self):
        self.api_patch.stop()
        calls = []
        with mock.patch.object(bridge, "run", lambda *a, **k: calls.append({"timeout": k.get("timeout")}) or None), mock.patch.object(bridge, "path", lambda cfg: "/x"):
            bridge.api({}, "GET", "/api/v1/health", timeout=3, grace=2)
            bridge.api({}, "GET", "/api/v1/health")
        self.assertEqual([c["timeout"] for c in calls], [5, 30])


class Sizes(Mirror):
    def journal(self, n, **kw):
        with open(ps.path(NAME, "journal.jsonl"), "w") as f:
            for i in range(n):
                f.write(json.dumps(dict({"ev": "notified", "what": str(i), "t": "t", "ts": 1.0}, **kw), ensure_ascii=False) + "\n")

    def test_a_journal_of_long_cyrillic_proofs_goes_in_requests_of_a_bounded_size(self):
        self.share()
        self.journal(200, proof="ж" * 4000)  # six bytes a character as JSON escapes: 4.8 MB in all
        self.assertEqual(plan_runs.mirror({}, NAME, force=True), 200)
        self.assertEqual([e["seq"] for e in self.plugin.sent_events()], list(range(200)))
        sizes = [len(json.dumps(c[2])) for c in self.plugin.calls]
        self.assertGreater(len(sizes), 3)
        self.assertLessEqual(max(sizes), plan_runs.BUDGET + 200)
        self.assertLess(max(sizes), 2 << 20)  # what the plugin takes

    def test_a_line_is_always_sent_though_it_is_over_the_budget_alone(self):
        self.share()
        self.journal(3, proof="ж" * 4000)
        with mock.patch.object(plan_runs, "BUDGET", 10):
            self.assertEqual(plan_runs.mirror({}, NAME, force=True), 3)
        self.assertEqual([len(c[2]["events"]) for c in self.plugin.calls], [1, 1, 1])

    def test_a_body_the_plugin_calls_too_big_is_halved_not_sent_again(self):
        self.share()
        self.journal(40, proof="x" * 1000)
        self.plugin.max_body = 12000  # about ten lines
        with mock.patch.object(plan_runs, "BUDGET", 10 ** 8):
            self.assertEqual(plan_runs.mirror({}, NAME, force=True), 40)
        sizes = [len(c[2]["events"]) for c in self.plugin.calls]
        self.assertEqual(sizes[:3], [40, 20, 10])  # a request that did not fit is not repeated
        self.assertEqual(len(self.plugin.sent_events()), 40)

    def test_the_envelope_of_a_request_is_part_of_its_budget(self):
        self.share()
        self.journal(8, proof="x" * 100)
        line = len(json.dumps(plan_runs.wire(0, {"ev": "notified", "what": "0", "t": "t", "ts": 1.0, "proof": "x" * 100}))) + 2
        with mock.patch.object(plan_runs, "BUDGET", 8 * line + 5):  # the lines alone fit, with the envelope they do not
            self.assertEqual(plan_runs.mirror({}, NAME, force=True), 8)
        bodies = [len(json.dumps(c[2])) for c in self.plugin.calls]
        self.assertLessEqual(max(bodies), 8 * line + 5)
        self.assertGreater(len(bodies), 1)

    def test_a_413_without_a_reason_halves_the_request_too(self):
        self.share()
        self.journal(40, proof="x" * 1000)
        self.plugin.max_body, self.plugin.proxy = 12000, True
        with mock.patch.object(plan_runs, "BUDGET", 10 ** 8):
            self.assertEqual(plan_runs.mirror({}, NAME, force=True), 40)
        self.assertEqual([len(c[2]["events"]) for c in self.plugin.calls][:3], [40, 20, 10])
        self.assertEqual(len(self.plugin.sent_events()), 40)

    def test_one_line_a_proxy_will_not_take_is_a_failure_not_a_loop(self):
        self.share()
        self.journal(1, proof="x" * 1000)
        self.plugin.max_body, self.plugin.proxy = 100, True
        err = self.stderr(lambda: plan_runs.mirror({}, NAME, force=True))
        self.assertEqual(len(self.plugin.calls), 1)
        self.assertIn("will be sent again", err)

    def test_one_line_the_plugin_will_not_take_is_a_failure_not_a_loop(self):
        self.share()
        self.journal(1, proof="x" * 1000)
        self.plugin.max_body = 100
        err = self.stderr(lambda: plan_runs.mirror({}, NAME, force=True))
        self.assertEqual(len(self.plugin.calls), 1)
        self.assertIn("will be sent again", err)


class Rotation(Mirror):
    def test_a_full_run_is_followed_by_a_new_run_that_counts_from_zero(self):
        self.share()
        self.plugin.cap = 10
        with open(ps.path(NAME, "journal.jsonl"), "w") as f:
            for i in range(25):
                f.write(json.dumps({"ev": "notified", "what": str(i), "t": "t", "ts": 1.0}) + "\n")
        with mock.patch.object(plan_runs, "BATCH", 4):
            self.assertEqual(plan_runs.mirror({}, NAME, force=True), 25)
        runs = list(self.plugin.runs.values())
        self.assertEqual([len(r) for r in runs], [8, 8, 9])  # a batch that would pass the limit is not cut: it goes to the next run
        for r in runs:
            self.assertEqual([e["seq"] for e in r], list(range(len(r))))  # every run counts from 0
        self.assertEqual([e["what"] for r in runs for e in r], [str(i) for i in range(25)])  # no line lost, none twice
        self.assertEqual(plan_runs.run_id(NAME), list(self.plugin.runs)[-1])
        with open(ps.path(NAME, "run.json")) as f:
            self.assertEqual(json.load(f)["base"], 16)
        # a line that comes later goes on in the last run, at its place there
        ps.append(NAME, {"ev": "notified", "what": "25"})
        self.assertEqual([e["seq"] for e in runs[-1]][-1], 9)
        self.assertEqual(runs[-1][-1]["what"], "25")

    def test_a_full_run_says_how_many_lines_it_holds_so_that_a_lost_answer_does_not_double_a_line(self):
        self.share()
        self.plugin.cap = 10
        with open(ps.path(NAME, "journal.jsonl"), "w") as f:
            for i in range(14):
                f.write(json.dumps({"ev": "notified", "what": str(i), "t": "t", "ts": 1.0}) + "\n")
        recs = ps.journal(NAME)
        # the run took lines 8 and 9, and the answer was lost: the tool still counts 8 as sent
        self.plugin.runs["runa"] = [plan_runs.wire(i, recs[i]) for i in range(10)]
        with open(ps.path(NAME, "run.json"), "w") as f:
            json.dump({"run": "runa", "base": 0, "acked": 8, "failed_at": 0}, f)
        plan_runs.mirror({}, NAME, force=True)
        self.assertEqual([len(r) for r in self.plugin.runs.values()], [10, 4])
        self.assertEqual([e["what"] for r in self.plugin.runs.values() for e in r], [str(i) for i in range(14)])  # none twice
        self.assertEqual(self.run_json()["base"], 10)
        self.assertEqual(self.run_json()["acked"], 14)

    def test_a_new_run_is_on_disk_before_the_lines_go_to_it_so_an_interrupt_does_not_send_them_twice(self):
        self.share()
        self.plugin.cap = 10
        with open(ps.path(NAME, "journal.jsonl"), "w") as f:
            for i in range(14):
                f.write(json.dumps({"ev": "notified", "what": str(i), "t": "t", "ts": 1.0}) + "\n")
        recs = ps.journal(NAME)
        self.plugin.runs["runa"] = [plan_runs.wire(i, recs[i]) for i in range(10)]  # run A is full
        with open(ps.path(NAME, "run.json"), "w") as f:
            json.dump({"run": "runa", "base": 0, "acked": 10, "failed_at": 0}, f)
        real, n = self.plugin, [0]

        def interrupted(*a, **k):
            n[0] += 1
            if n[0] == 3:  # A said full, B took two lines, then the process is interrupted before it writes run.json
                raise KeyboardInterrupt()
            return real(*a, **k)
        with mock.patch.object(bridge, "api", interrupted), mock.patch.object(plan_runs, "BATCH", 2):
            with self.assertRaises(KeyboardInterrupt):
                plan_runs.mirror({}, NAME, force=True)
        with mock.patch.object(plan_runs, "BATCH", 2):
            plan_runs.mirror({}, NAME, force=True)
        runs = self.plugin.runs
        self.assertEqual(len(runs), 2)  # no run C
        self.assertEqual([e["what"] for e in runs["runa"]], [str(i) for i in range(10)])
        self.assertEqual([e["what"] for r in runs.values() if r is not runs["runa"] for e in r], ["10", "11", "12", "13"])

    def test_a_new_run_after_a_conflict_is_on_disk_before_the_lines_go_to_it(self):
        self.share()
        with open(ps.path(NAME, "journal.jsonl"), "w") as f:
            for i in range(6):
                f.write(json.dumps({"ev": "notified", "what": str(i), "t": "t", "ts": 1.0}) + "\n")
        self.plugin.runs["runa"] = [{"seq": 0, "ev": "other"}]  # the plugin holds other lines under this run
        with open(ps.path(NAME, "run.json"), "w") as f:
            json.dump({"run": "runa", "base": 0, "acked": 0, "failed_at": 0}, f)
        real, n = self.plugin, [0]

        def interrupted(*a, **k):
            n[0] += 1
            if n[0] == 3:  # A conflicted, B took two lines, then the process is interrupted before it writes run.json
                raise KeyboardInterrupt()
            return real(*a, **k)
        with mock.patch.object(bridge, "api", interrupted), mock.patch.object(plan_runs, "BATCH", 2):
            with self.assertRaises(KeyboardInterrupt):
                plan_runs.mirror({}, NAME, force=True)
        with mock.patch.object(plan_runs, "BATCH", 2):
            plan_runs.mirror({}, NAME, force=True)
        runs = self.plugin.runs
        self.assertEqual(len(runs), 2)  # no third run
        self.assertEqual([e["what"] for r in runs.values() for e in r if "what" in e], [str(i) for i in range(6)])

    def test_a_place_beyond_the_journal_in_the_answer_of_a_full_run_is_not_believed(self):
        self.share()
        with open(ps.path(NAME, "journal.jsonl"), "w") as f:
            for i in range(14):
                f.write(json.dumps({"ev": "notified", "what": str(i), "t": "t", "ts": 1.0}) + "\n")
        with mock.patch.object(bridge, "api", lambda *a, **k: bridge.ApiResult("client", json.dumps({"reason": "full", "next": 99}))):
            plan_runs.mirror({}, NAME, force=True)
        self.assertEqual((self.run_json()["base"], self.run_json()["acked"]), (14, 14))

    def test_a_gap_in_a_later_run_is_answered_in_that_runs_places(self):
        self.share()
        self.plugin.cap = 4
        with open(ps.path(NAME, "journal.jsonl"), "w") as f:
            for i in range(9):
                f.write(json.dumps({"ev": "notified", "what": str(i), "t": "t", "ts": 1.0}) + "\n")
        with mock.patch.object(plan_runs, "BATCH", 2):
            plan_runs.mirror({}, NAME, force=True)
        last = self.plugin.runs[plan_runs.run_id(NAME)]
        last.pop()  # the plugin lost the last line of its newest run
        with mock.patch.object(plan_runs, "BATCH", 2):
            ps.append(NAME, {"ev": "notified", "what": "9"})
        self.assertEqual([e["what"] for r in self.plugin.runs.values() for e in r], [str(i) for i in range(10)])


class Runs(Mirror):
    def test_a_playbook_that_holds_all_the_runs_it_may_is_said_once_and_asked_again_after_the_back_off(self):
        self.share()
        self.plugin.max_runs = 1
        self.plugin.runs["other-run-0001"] = [{}]
        said = []
        for i in range(3):
            os.environ["AIPB_NOW"] = str(1000000 + 1000 * i)
            said.append(self.stderr(self.mark))
        self.assertEqual([bool(x) for x in said], [True, False, False])
        self.assertEqual(len(self.plugin.calls), 3)  # asked after each back-off, a request at a time
        self.assertEqual(len(self.plugin.runs), 1)  # and no run was made
        os.environ["AIPB_NOW"] = str(1000000 + 1000 * 3 + 1)
        self.stderr(self.mark)
        self.assertEqual(len(self.plugin.calls), 4)
        # inside the back-off it does not ask at all
        self.stderr(self.mark)
        self.assertEqual(len(self.plugin.calls), 4)


class Deadline(Mirror):
    def test_an_append_has_one_deadline_for_all_its_requests(self):
        self.share()
        for _ in range(3):
            self.mark()
        os.environ["AIPB_NOW"] = str(float(os.environ["AIPB_NOW"]) + 1000)
        clock = [100.0]
        starts, limits = [], []
        gaps = [bridge.ApiResult("client", json.dumps({"error": "x", "reason": "gap", "next": n})) for n in (0, 1)]

        def api(cfg, method, route, body=None, timeout=20, grace=10):
            starts.append(clock[0])
            limits.append(timeout + grace)
            clock[0] += 1.0  # a request that took a second
            return gaps.pop(0)
        with mock.patch.object(bridge, "api", api), mock.patch.object(plan_runs, "_mono", lambda: clock[0]):
            self.stderr(self.mark)
        self.assertEqual(len(starts), 2)
        for start, limit in zip(starts, limits):
            self.assertLessEqual(start - 100.0 + limit, plan_runs.TIMEOUT + plan_runs.GRACE)  # none may end after the deadline

    def test_no_second_request_when_the_first_used_the_time(self):
        self.share()
        self.mark()
        os.environ["AIPB_NOW"] = str(float(os.environ["AIPB_NOW"]) + 1000)
        clock = [100.0]
        calls = []

        def api(cfg, method, route, body=None, timeout=20, grace=10):
            calls.append(1)
            clock[0] += 3.5
            return bridge.ApiResult("client", json.dumps({"error": "x", "reason": "gap", "next": 0}))
        with mock.patch.object(bridge, "api", api), mock.patch.object(plan_runs, "_mono", lambda: clock[0]):
            self.stderr(self.mark)
        self.assertEqual(len(calls), 1)


class Quiet(Mirror):
    def test_no_ai_most_is_said_once_not_at_every_attempt(self):
        self.share()
        none = bridge.ApiResult("none")
        said = []
        with mock.patch.object(bridge, "api", lambda *a, **k: none):
            for i in range(3):
                os.environ["AIPB_NOW"] = str(1000000 + 1000 * i)
                said.append(self.stderr(self.mark))
        self.assertEqual([bool(x) for x in said], [True, False, False])
        # it was there for a moment and went again: said again
        os.environ["AIPB_NOW"] = "1010000"
        self.assertEqual(self.stderr(self.mark), "")
        os.environ["AIPB_NOW"] = "1011000"
        with mock.patch.object(bridge, "api", lambda *a, **k: none):
            self.assertTrue(self.stderr(self.mark))

    def test_other_failures_are_still_said_each_time(self):
        self.share()
        down = bridge.ApiResult("server", err="no answer")
        said = []
        with mock.patch.object(bridge, "api", lambda *a, **k: down):
            for i in range(3):
                os.environ["AIPB_NOW"] = str(1000000 + 1000 * i)
                said.append(bool(self.stderr(self.mark)))
        self.assertEqual(said, [True, True, True])


class Config(Mirror):
    def test_an_append_uses_the_configuration_the_command_read(self):
        self.share()
        seen = []
        with mock.patch("aipb.plan_runs.mirror", lambda cfg, name, force=False: seen.append(cfg) or 0):
            plan_runs.remember({"mine": 1})
            try:
                with mock.patch("aipb.config.load", side_effect=AssertionError("read again")):
                    self.mark()
            finally:
                plan_runs.remember(None)
        self.assertEqual(seen, [{"mine": 1}])

    def test_the_command_hands_its_configuration_over_and_takes_it_back(self):
        seen = []
        with mock.patch.object(plan, "ls", lambda *a: seen.append(plan_runs.remembered()) or 0):
            self.assertEqual(pb("ls")[0], 0)
        self.assertEqual(len(seen), 1)
        self.assertIsInstance(seen[0], dict)  # the command's own configuration
        self.assertIsNone(plan_runs.remembered())  # and outside a command nothing is remembered
        with mock.patch.object(plan, "ls", side_effect=RuntimeError("boom")):
            with self.assertRaises(RuntimeError):
                pb("ls")
        self.assertIsNone(plan_runs.remembered())


class Failing(Mirror):
    def test_a_plugin_that_is_down_costs_one_line_and_loses_nothing(self):
        self.share()
        self.plugin.down = True
        err = self.stderr(self.mark)
        self.assertEqual(len([l for l in err.splitlines() if l]), 1, err)
        self.assertIn("will be sent again", err)
        self.assertEqual(len(ps.journal(NAME)), 1)  # the local journal has it
        # an append within the back-off does not try again, and says nothing
        self.assertEqual(self.stderr(self.mark), "")
        self.assertEqual(len(self.plugin.calls), 1)
        # later, the plugin is back: the next append sends everything not taken, in order
        self.plugin.down = False
        os.environ["AIPB_NOW"] = str(1000000 + plan_runs.BACKOFF + 1)
        self.assertEqual(self.stderr(lambda: self.mark(ev="done", proof="p")), "")
        self.assertEqual([e["seq"] for e in self.plugin.sent_events()], [0, 1, 2])

    def test_watch_and_share_try_at_once_without_waiting_out_the_back_off(self):
        self.share()
        self.plugin.down = True
        self.stderr(self.mark)
        self.plugin.down = False
        self.assertEqual(plan_runs.mirror({}, NAME), 0)  # an append waits
        self.assertEqual(plan_runs.mirror({}, NAME, force=True), 1)  # watch does not
        self.assertEqual(len(self.plugin.sent_events()), 1)

    def test_watch_sends_what_was_not_taken(self):
        self.share()
        self.plugin.down = True
        self.stderr(self.mark)
        self.plugin.down = False
        rc, out, err = pb("watch")
        self.assertEqual(rc, 0, err)
        self.assertEqual(len(self.plugin.sent_events()), 1)

    def test_every_kind_of_failure_is_a_line_and_never_an_exception(self):
        self.share()
        for result in (bridge.ApiResult("none"), bridge.ApiResult("old"), bridge.ApiResult("refused", err="no"),
                       bridge.ApiResult("usage", err="u"), bridge.ApiResult("server"), bridge.ApiResult("ok", "not json"),
                       bridge.ApiResult("client", json.dumps({"error": "forbidden"})), bridge.ApiResult("ok", json.dumps({"next": "x"}))):
            os.environ["AIPB_NOW"] = str(float(os.environ["AIPB_NOW"]) + 1000)
            with mock.patch.object(bridge, "api", lambda *a, **k: result):
                err = self.stderr(self.mark)
            self.assertEqual(len([l for l in err.splitlines() if l]), 1, (result.kind, err))
        self.assertEqual(len(ps.journal(NAME)), 8)

    def test_an_error_inside_the_mirror_is_a_line_and_the_mark_stands(self):
        self.share()
        with mock.patch.object(bridge, "api", side_effect=RuntimeError("boom")):
            err = self.stderr(self.mark)
        self.assertEqual(len(ps.journal(NAME)), 1)
        self.assertIn("boom", err)
        # and inside the store's own hook: nothing reaches the caller
        with mock.patch("aipb.plan_runs.mirror", side_effect=RuntimeError("boom")):
            self.mark()
        self.assertEqual(len(ps.journal(NAME)), 2)

    def test_a_refusal_is_remembered_not_retried_in_a_loop(self):
        self.share()
        self.plugin.refuse = "the playbook name belongs to another account"
        self.stderr(self.mark)
        self.assertEqual(len(self.plugin.calls), 1)
        self.assertEqual(self.stderr(self.mark), "")
        self.assertEqual(len(self.plugin.calls), 1)

    def test_a_gap_sends_from_the_next_seq_the_plugin_expects(self):
        self.share()
        self.mark()
        self.mark()
        (run,) = self.plugin.runs
        self.plugin.runs[run].pop()  # the plugin lost the last line
        with open(ps.path(NAME, "run.json")) as f:
            self.assertEqual(json.load(f)["acked"], 2)
        self.mark()  # sends line 2; the plugin expects 1
        self.assertEqual([e["seq"] for e in self.plugin.runs[run]], [0, 1, 2])

    def test_a_conflict_starts_a_new_run(self):
        self.share()
        self.mark()
        (run,) = self.plugin.runs
        self.plugin.runs[run][0]["by"] = "someone-else"  # the plugin holds another line under seq 0
        with open(ps.path(NAME, "run.json"), "w") as f:
            json.dump({"run": run, "acked": 0, "failed_at": 0}, f)
        err = self.stderr(lambda: self.mark(ev="done", proof="p"))
        self.assertEqual(len([l for l in err.splitlines() if l]), 1, err)
        self.assertEqual(len(self.plugin.runs), 2)
        new = plan_runs.run_id(NAME)
        self.assertNotEqual(new, run)
        self.assertEqual([e["seq"] for e in self.plugin.runs[new]], [0, 1])
        self.assertEqual([c for c in self.plugin.calls if new in c[1]][0][2]["events"][0]["seq"], 0)  # the new run takes the journal from its first line

    def test_a_run_id_the_plugin_has_for_another_playbook_is_replaced(self):
        self.share()
        self.mark()
        old = plan_runs.run_id(NAME)
        taken = bridge.ApiResult("client", json.dumps({"error": "the run belongs to another playbook", "reason": "other-playbook"}))
        answers = [taken]
        real = self.plugin

        def api(cfg, method, route, body=None, timeout=20, grace=10):
            return answers.pop(0) if answers else real(cfg, method, route, body, timeout)
        os.environ["AIPB_NOW"] = str(float(os.environ["AIPB_NOW"]) + 1000)
        with mock.patch.object(bridge, "api", api):
            err = self.stderr(lambda: self.mark(ev="done", proof="p"))
        self.assertEqual(len([l for l in err.splitlines() if l]), 1, err)
        new = plan_runs.run_id(NAME)
        self.assertNotEqual(new, old)
        self.assertEqual([e["seq"] for e in self.plugin.runs[new]], [0, 1])  # all of the journal goes to the new run, from its first line
        self.assertEqual([c for c in self.plugin.calls if new in c[1]][0][2]["events"][0]["seq"], 0)

    def test_a_journal_shorter_than_what_was_sent_is_another_run(self):
        self.share()
        self.mark()
        self.mark()
        old = plan_runs.run_id(NAME)
        os.remove(ps.path(NAME, "journal.jsonl"))
        self.mark()
        self.assertNotEqual(plan_runs.run_id(NAME), old)
        self.assertEqual(len(self.plugin.runs[plan_runs.run_id(NAME)]), 1)

    def test_a_base_that_does_not_fit_the_journal_is_another_run(self):
        for base in (3, -1):  # after the first unsent line, or before the journal
            self.share()
            self.mark()
            self.mark()
            old = plan_runs.run_id(NAME)
            with open(ps.path(NAME, "run.json"), "w") as f:
                json.dump({"run": old, "base": base, "acked": 1, "failed_at": 0}, f)
            self.mark()
            new = plan_runs.run_id(NAME)
            self.assertNotEqual(new, old, base)
            self.assertEqual([e["seq"] for e in self.plugin.runs[new]], [0, 1, 2])
            os.remove(ps.path(NAME, "journal.jsonl"))
            os.remove(ps.path(NAME, "run.json"))

    def test_a_lock_held_by_another_sender_skips_without_waiting(self):
        import fcntl
        self.share()
        os.makedirs(ps.path(NAME), exist_ok=True)
        with open(ps.path(NAME, ".mirror.lock"), "a") as held:
            fcntl.flock(held, fcntl.LOCK_EX)
            self.mark()
        self.assertEqual(self.plugin.calls, [])
        self.assertEqual(plan_runs.mirror({}, NAME, force=True), 1)


class LocalCommandsAreUnchanged(Shared):
    """A shared playbook's local commands decide on the local journal and the server's agreement, never on the mirror."""

    def as_ops(self):
        sid = "a0000000-0000-0000-0000-0000000000f1"
        self.config({"playbook": {"actors": ["builder", "ai-most", "devops", "ops", "ops-curator"]}}, user=True)
        self.named(sid, "ops")
        os.environ["CLAUDE_CODE_SESSION_ID"] = sid
        self.claude_above(["claude", "-n", "ops"])
        os.environ["AIPB_NOW"] = str(time.time() + 100)  # past the back-off of the setup's own failed line

    def runs_to(self, handler):
        """Everything goes to the fake `aimost` as before, except the run routes, which `handler` answers."""
        real = bridge.api

        def api(cfg, method, route, body=None, timeout=20, grace=10):
            return handler(cfg, method, route, body, timeout) if "/runs/" in route else real(cfg, method, route, body, timeout)
        patch = mock.patch.object(bridge, "api", api)
        patch.start()
        self.addCleanup(patch.stop)

    def attempt(self, handler):
        """A start tried on a playbook whose journal and run were cleared, with the run routes answered by `handler`:
        (code, output, errors, the journal without times)."""
        for f in ("journal.jsonl", "run.json", ".mirror.lock"):
            if os.path.exists(ps.path("app-to-b", f)):
                os.remove(ps.path("app-to-b", f))
        with open(ps.path("app-to-b", "journal.jsonl"), "w") as f:  # the plan's thread exists (written without the mirror's hook)
            f.write(json.dumps({"ev": "thread", "root": "abcdefghijklmnopqrstuvwxyz", "sha": "x", "t": "t", "ts": 1.0}) + "\n")
        state, _, _ = self.server(agreed=True)
        self.aimost(**self.routes(state))
        self.runs_to(handler)
        self.as_("builder")
        os.environ["AIPB_NOW"] = str(time.time() + 100)  # past the back-off of the setup's own failed line
        rc, out, err = pb("start", "app-to-b", "0100-preflight")
        out = re.sub(r"\nlink: \S+", "", out)  # the link of the start names the run (made anew each attempt) only when the plugin has it
        journal = [{k: v for k, v in r.items() if k not in ("t", "ts")} for r in ps.journal("app-to-b")]
        return rc, out, err, journal

    def test_a_mark_has_the_same_code_output_and_journal_whatever_the_plugin_does_with_the_runs(self):
        good = Plugin()
        refusing = Plugin()
        refusing.refuse = "no"
        down = Plugin()
        down.down = True
        garbage = lambda *a: bridge.ApiResult("ok", "<html>")
        results = [self.attempt(h) for h in (good, refusing, down, garbage)]
        base = results[0]
        self.assertEqual(base[0], 0, base[2])  # the start was done
        for other in results[1:]:
            self.assertEqual((other[0], other[1], other[3]), (base[0], base[1], base[3]))
        self.assertNotIn("runs:", base[2])
        for other in results[1:]:
            self.assertIn("runs:", other[2])

    def test_the_mirror_never_reads_the_agreement_from_the_server(self):
        from aipb import plan_share
        state, _, _ = self.server(agreed=True)
        self.aimost(**self.routes(state))
        plugin = Plugin()
        self.runs_to(plugin)
        self.as_ops()
        with mock.patch.object(plan_share, "server_state", side_effect=AssertionError("asked")), \
                mock.patch.object(plan_share, "overlay", side_effect=AssertionError("asked")):
            ps.append("app-to-b", {"ev": "start", "step": "0100-preflight", "by": "ops", "sha": "s"})
        self.assertEqual(len(plugin.sent_events()), 2)  # the thread line of the setup and this one

    def test_mirroring_a_journal_that_already_exists_reads_and_writes_nothing_else(self):
        # a playbook shared in the middle of a run: the mirror sends its lines and touches neither the journal nor the agreement
        text, _, sha, _ = plan.load("app-to-b")
        ps.append("app-to-b", {"ev": "approve", "by": "alice", "via": "terminal", "sha": sha})
        ps.append("app-to-b", {"ev": "start", "step": "0100-preflight", "by": "ops", "sha": sha})
        journal = self.read(ps.path("app-to-b", "journal.jsonl"))
        plugin = Plugin()
        self.runs_to(plugin)
        self.assertEqual(plan_runs.mirror({}, "app-to-b", force=True), 3)
        self.assertEqual(self.read(ps.path("app-to-b", "journal.jsonl")), journal)
        self.assertEqual({m for m, r, b in plugin.calls}, {"POST"})  # no question to the server about the agreement
        self.assertEqual([e["ev"] for e in plugin.sent_events()], ["thread", "approve", "start"])  # the local approve is mirrored as it is


class WithTheRealCommandLine(Mirror):
    """The route and the body as `aimost api` receives them."""

    def test_the_call_that_reaches_aimost(self):
        self.api_patch.stop()  # this one goes to the real fake `aimost`
        self.share()
        self.aimost(api={"stdout": json.dumps({"run": "x", "next": 1})})
        self.mark()
        (call,) = self.api_calls()
        run = plan_runs.run_id(NAME)
        self.assertEqual(call["args"][:3], ["api", "POST", "/plugins/ai-playbooks/api/v1/playbooks/%s/runs/%s/events" % (NAME, run)])
        body = json.loads(call["body"])
        self.assertEqual((body["version"], body["events"][0]["seq"], body["events"][0]["ev"]), (1, 0, "start"))
        self.assertIn("--timeout", call["args"])
        self.assertEqual(call["args"][call["args"].index("--timeout") + 1], "3")  # a mark never waits long for the mirror
