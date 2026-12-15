"""playbook-plugin-run, slice 1 (authority): a run of the plugin is written through the plugin, a started step that cannot report
waits in a local outbox and is sent late, once, and a local run is adopted when the two folds agree."""

import hashlib
import json
import os
from unittest import mock

from aipb import bridge, plan_handover, plan_runs
from aipb import plan_store as ps
from test_plan import EXAMPLE, PlanWorld, pb
from test_plan_runs import Plugin

NAME = "delivery"
RUN = "ab12cd34ef56ab12"
FP = "f" * 64


class Server(Plugin):
    """The plugin as `aipb` meets it: the agreement of the shared playbook, the mirror route (the base class), the marks route and
    the adopt route, with the rules of mattermost-plugin/server/authority.go that the client depends on."""

    def __init__(self, digest):
        super().__init__()
        self.digest = digest
        self.log = []          # (kind, run, body) of every call that is not the mirror's
        self.authority = {}    # run -> "plugin" once adopted or created by the plugin
        self.stored = {}       # run -> the marks it holds, in order
        self.answer = None     # a fixed (kind, body) answer for the next marks call; nothing stored
        self.lost = 0          # the next calls store the mark but the answer never arrives
        self.adopt_answer = None
        self.answer_authority = True
        self.agreed = True
        self.clock = 1796000100.0

    def agreement(self):
        if not self.agreed:
            return {"playbook": NAME, "latest": 1, "digest": self.digest, "line": "", "agreed": False, "approvers": ["alice"], "edge_set": True}
        entry = {"key": "plan", "path": "plan.md", "sha256": "0" * 64, "exec": False}
        return {"playbook": NAME, "latest": 1, "digest": self.digest, "line": "", "agreed": True, "approvers": ["alice"], "edge_set": True,
                "agreement": {"playbook": NAME, "version": 1, "digest": self.digest, "entries": [entry], "agreed_by_name": "alice",
                              "agreed_at": 1796000000, "via": "edge-card", "record": "rec1", "card": "card1"}}

    def __call__(self, cfg, method, route, body=None, timeout=20, grace=10):
        parts = route.split("/")
        data = json.loads(body) if body else None
        if method == "GET" and route.endswith("/agreement"):
            return bridge.ApiResult("ok", json.dumps(self.agreement()))
        if method == "POST" and route.endswith("/marks"):
            self.log.append(("marks", parts[4], data))
            return self.marks(parts[4], data)
        if method == "POST" and route.endswith("/adopt"):
            self.log.append(("adopt", parts[4], data))
            if self.adopt_answer:
                kind, ans = self.adopt_answer
                return bridge.ApiResult(kind, json.dumps(ans))
            self.authority[parts[4]] = "plugin"
            return bridge.ApiResult("ok", json.dumps({"run": parts[4], "authority": "plugin"}))
        if parts[-1] == "events" and self.authority.get(parts[6]) == "plugin":
            self.log.append(("mirror", parts[6], data))
            return bridge.ApiResult("client", json.dumps({"error": "this run is the plugin's", "reason": "plugin"}))
        res = super().__call__(cfg, method, route, body, timeout, grace)
        if res.ok and parts[-1] == "events" and self.answer_authority:  # the plugin of this slice names the authority of the run in its answer
            res = bridge.ApiResult("ok", json.dumps(dict(json.loads(res.out), authority="mirror")))
        return res

    def marks(self, run, data):
        if self.down:
            return bridge.ApiResult("server", err="no answer")
        if self.answer:
            kind, ans = self.answer
            return bridge.ApiResult(kind, json.dumps(ans))
        held = self.stored.setdefault(run, [])
        key = (data["step"], data["ev"], data["sid"])
        dup = [m for m in held if (m["step"], m["ev"], m["sid"]) == key]
        if dup:
            event = dup[0]
        else:
            self.clock += 1
            event = dict(data, seq=len(held), by="builder", sha=self.digest, sfp=FP, ts=self.clock, origin="plugin", **{"as": ""})
            held.append(event)
        if self.lost:
            self.lost -= 1
            return bridge.ApiResult("server", err="no answer")
        return bridge.ApiResult("ok", json.dumps({"run": run, "seq": event["seq"], "event": event, "fold": {}, "dup": bool(dup)}))


class World(PlanWorld):
    def setUp(self):
        super().setUp()
        text = ps.read(NAME)[0]
        self.server = Server(ps.digest(NAME, text))
        patch = mock.patch.object(bridge, "api", self.server)
        patch.start()
        self.addCleanup(patch.stop)
        os.environ["AIPB_NOW"] = "1796000000"
        with open(ps.path(NAME, "shared.json"), "w") as f:
            json.dump({"plugin": "ai-playbooks", "version": 1, "page": "/plug/ai-playbooks/" + NAME}, f)

    def run_json(self):
        with open(ps.path(NAME, "run.json")) as f:
            return json.load(f)

    def plugin_run(self):
        """A run that is the plugin's: the tool knows it from its first line."""
        with open(ps.path(NAME, "run.json"), "w") as f:
            json.dump({"run": RUN, "base": 0, "acked": 0, "failed_at": 0, "authority": "plugin"}, f)
        self.server.authority[RUN] = "plugin"

    def outbox(self):
        try:
            with open(ps.path(NAME, "outbox.jsonl")) as f:
                return [json.loads(x) for x in f if x.strip()]
        except OSError:
            return []

    def marks_sent(self):
        return [c for c in self.server.log if c[0] == "marks"]

    def mirror_calls(self):
        """Every try to send a journal line to the mirror route, taken or refused."""
        return [c for c in self.server.calls if c[1].endswith("/events")] + [c for c in self.server.log if c[0] == "mirror"]

    def local(self, ev=None):
        return [r for r in ps.journal(NAME) if ev is None or r.get("ev") == ev]


class WriteThrough(World):
    def test_a_mark_of_a_plugin_run_goes_to_the_marks_route_and_the_journal_is_a_cache(self):
        self.plugin_run()
        self.as_("builder")
        rc, out, err = pb("start", NAME, "1")
        self.assertEqual(rc, 0, err)
        (kind, run, body), = self.marks_sent()
        self.assertEqual((run, body["ev"], body["step"]), (RUN, "start", "1"))
        self.assertEqual(body["sid"], "a0000000-0000-0000-0000-000000000001")
        # the digests are the server's: a body carries none
        for k in ("sha", "sfp", "by", "as", "origin"):
            self.assertNotIn(k, body)
        (line,) = self.local("start")
        self.assertEqual((line["sha"], line["sfp"]), (self.server.digest, FP))  # the cache holds what the plugin wrote
        self.assertEqual(self.marks()[1], "run")
        self.assertEqual(self.mirror_calls(), [])  # nothing goes to the mirror route

    def test_done_fail_and_stop_carry_their_proof_and_reason(self):
        self.plugin_run()
        self.as_("builder")
        self.assertEqual(pb("start", NAME, "1")[0], 0)
        self.assertEqual(pb("done", NAME, "1", "--proof", "ci/1")[0], 0)
        sent = [c[2] for c in self.marks_sent()]
        self.assertEqual([(m["ev"], m.get("proof"), m.get("why")) for m in sent], [("start", None, None), ("done", "ci/1", None)])
        self.as_("ai-most")
        pb("start", NAME, "2")
        rc, _, _ = pb("stop", NAME, "2", "--why", "enough")
        self.assertEqual(rc, 0)
        self.assertEqual(self.marks_sent()[-1][2]["why"], "enough")

    def test_a_refusal_of_the_plugin_is_the_answer_and_nothing_is_written_locally(self):
        self.plugin_run()
        self.as_("builder")
        self.server.answer = ("client", {"error": "step 1 is run", "reason": "state", "step": "1"})
        rc, _, err = pb("start", NAME, "1")
        self.assertEqual(rc, 1)
        self.assertIn("step 1 is run", err)
        self.assertEqual(self.local("start"), [])
        self.assertEqual(self.outbox(), [])

    def test_the_marks_of_a_mirror_run_are_written_locally_and_mirrored_as_before(self):
        self.as_("builder")
        rc, _, err = pb("start", NAME, "1")
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.marks_sent(), [])
        self.assertTrue(self.mirror_calls())  # the line went to the mirror route
        self.assertEqual(len(self.local("start")), 1)

    def test_a_plugin_run_is_not_mirrored_and_the_mirror_says_nothing(self):
        self.plugin_run()
        self.as_("builder")
        pb("start", NAME, "1")
        ps.append(NAME, {"ev": "thread", "root": "abcdefghijklmnopqrstuvwxyz", "sha": "x"})
        self.assertEqual(self.mirror_calls(), [])
        self.assertEqual(plan_runs.mirror(plan_runs.remembered() or {}, NAME, force=True), 0)
        self.assertEqual(self.mirror_calls(), [])

    def marks(self):
        from aipb import plan
        return plan.load(NAME)[3]["marks"]


class Offline(World):
    def test_a_step_of_a_plugin_run_does_not_start_while_the_plugin_is_unreachable(self):
        self.plugin_run()
        self.as_("builder")
        self.server.down = True
        rc, _, err = pb("start", NAME, "1")
        self.assertEqual(rc, 1)
        self.assertIn("not reachable", err)
        self.assertEqual(self.local("start"), [])  # nothing is written locally as a start
        self.assertEqual(self.outbox(), [])
        self.server.down = False
        self.assertEqual(pb("start", NAME, "1")[0], 0)  # and it starts once the plugin answers

    def test_a_done_written_offline_waits_in_the_outbox_with_its_key_and_its_time(self):
        self.plugin_run()
        self.as_("builder")
        pb("start", NAME, "1")
        self.server.down = True
        os.environ["AIPB_NOW"] = "1796000555"
        rc, out, err = pb("done", NAME, "1", "--proof", "ci/1")
        self.assertEqual(rc, 0, err)
        self.assertIn("outbox", err + out)
        (line,) = self.outbox()
        self.assertEqual((line["run"], line["step"], line["ev"], line["sid"]), (RUN, "1", "done", "a0000000-0000-0000-0000-000000000001"))
        self.assertEqual((line["proof"], line["client_at"], line["late"]), ("ci/1", 1796000555.0, True))
        self.assertEqual(len(self.local("done")), 1)  # the cache knows it

    def test_the_outbox_is_sent_when_the_plugin_is_back_once_even_when_the_answer_is_lost(self):
        self.plugin_run()
        self.as_("builder")
        pb("start", NAME, "1")
        self.server.down = True
        pb("done", NAME, "1", "--proof", "ci/1")
        self.server.down = False
        self.server.lost = 1  # the plugin stores the mark and the answer never arrives
        self.assertEqual(plan_runs.flush(plan_runs.remembered() or {}, NAME), 0)
        self.assertEqual(len(self.outbox()), 1)  # not known to be taken: kept
        self.assertEqual(plan_runs.flush(plan_runs.remembered() or {}, NAME), 1)  # sent again
        self.assertEqual(self.outbox(), [])
        held = self.server.stored[RUN]
        self.assertEqual([m["ev"] for m in held], ["start", "done"])  # once, by the key
        self.assertTrue(held[1]["late"])
        self.assertEqual(held[1]["client_at"], 1796000000.0)
        # and again: nothing is left to send
        calls = len(self.marks_sent())
        self.assertEqual(plan_runs.flush(plan_runs.remembered() or {}, NAME), 0)
        self.assertEqual(len(self.marks_sent()), calls)

    def test_the_next_write_sends_the_outbox_first(self):
        self.plugin_run()
        self.as_("builder")
        pb("start", NAME, "1")
        self.server.down = True
        pb("done", NAME, "1", "--proof", "ci/1")
        self.server.down = False
        self.as_("ai-most")
        rc, _, err = pb("start", NAME, "2")
        self.assertEqual(rc, 0, err)
        self.assertEqual([(m["ev"], m["step"]) for m in self.server.stored[RUN]], [("start", "1"), ("done", "1"), ("start", "2")])
        self.assertEqual(self.outbox(), [])

    def test_the_timer_pass_sends_the_outbox_too(self):
        self.plugin_run()
        self.as_("builder")
        pb("start", NAME, "1")
        self.server.down = True
        pb("done", NAME, "1", "--proof", "ci/1")
        self.server.down = False
        rc, _, err = pb("watch")
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.outbox(), [])
        self.assertEqual([m["ev"] for m in self.server.stored[RUN]], ["start", "done"])

    def test_a_late_mark_the_plugin_refuses_is_dropped_said_and_told_to_the_curator(self):
        self.plugin_run()
        self.as_("builder")
        pb("start", NAME, "1")
        self.server.down = True
        pb("done", NAME, "1", "--proof", "ci/1")
        self.server.down = False
        self.server.answer = ("client", {"error": "step 1 is now ops's", "reason": "taken", "step": "1"})
        told = []
        with mock.patch.object(plan_handover, "to_actor", lambda cfg, who, text: told.append((who, text)) or "aimost"):
            import io
            from contextlib import redirect_stderr
            err = io.StringIO()
            with redirect_stderr(err):
                self.assertEqual(plan_runs.flush(plan_runs.remembered() or {}, NAME, curator="ops"), 0)
        self.assertEqual(self.outbox(), [])  # the plugin answered: it is not asked again
        self.assertIn("step 1 is now ops's", err.getvalue())
        self.assertEqual(len(told), 1)
        self.assertEqual(told[0][0], "ops")
        self.assertIn("done", told[0][1])
        self.assertIn("step 1 is now ops's", told[0][1])

    def test_a_mark_that_is_not_a_report_never_waits_in_the_outbox(self):
        self.plugin_run()
        self.as_("builder")
        pb("start", NAME, "1")
        self.server.down = True
        for ev in ("take", "decide", "go"):
            with self.assertRaises(plan_runs.MarkError):
                plan_runs.write_through({}, NAME, {"ev": ev, "step": 1, "sid": "s", "ts": 5})
        self.assertEqual(self.outbox(), [])


class Adoption(World):
    def started(self):
        """A local run: step 1 started by the builder session, mirrored."""
        self.as_("builder")
        self.assertEqual(pb("start", NAME, "1")[0], 0)
        return self.run_json()["run"]

    def test_equal_folds_flip_the_run_and_the_next_mark_goes_through_the_plugin(self):
        run = self.started()
        rc, out, err = pb("adopt", NAME)
        self.assertEqual(rc, 0, err)
        self.assertIn("plugin's", out)
        (kind, adopted, body), = [c for c in self.server.log if c[0] == "adopt"]
        self.assertEqual(adopted, run)
        fold = body["fold"]
        self.assertEqual(fold["agreed_sha"], self.server.digest)
        self.assertEqual(fold["marks"], {"1": "run", "2": "wait", "3": "wait", "4": "wait"})
        self.assertEqual(fold["holder"]["1"]["by"], "builder")
        self.assertEqual(fold["started"]["1"], 1796000000.0)  # the real start time: `within:` counts from it
        self.assertEqual(self.run_json()["authority"], "plugin")
        self.assertEqual(pb("done", NAME, "1", "--proof", "ci/1")[0], 0)
        self.assertEqual([(c[2]["ev"], c[2]["step"]) for c in self.marks_sent()], [("done", "1")])
        before = len(self.mirror_calls())
        pb("done", NAME, "1", "--proof", "again")
        self.assertEqual(len(self.mirror_calls()), before)

    def test_different_folds_name_the_step_and_the_run_stays_the_local_journals(self):
        self.started()
        self.server.adopt_answer = ("client", {"error": "the folds differ at step 1: the plugin holds \"wait\" for it, the local journal \"run\"",
                                               "reason": "mismatch", "step": "1"})
        rc, out, err = pb("adopt", NAME)
        self.assertEqual(rc, 1)
        self.assertIn("step 1", err)
        self.assertNotEqual(self.run_json().get("authority"), "plugin")
        self.server.adopt_answer = None
        # the local journal still decides; a refused adoption is not asked again at the next write
        rc, _, _ = pb("done", NAME, "1", "--proof", "ci/1")
        self.assertEqual(rc, 0)
        self.assertEqual(self.marks_sent(), [])

    def test_lines_the_plugin_has_not_taken_keep_the_run_local(self):
        self.started()
        self.server.down = True
        ps.append(NAME, {"ev": "notified", "what": "x", "step": 1, "sha": "s"})  # a line the plugin could not take
        rc, _, err = pb("adopt", NAME)
        self.assertEqual(rc, 1)
        self.assertIn("not taken", err + "")
        self.assertEqual([c for c in self.server.log if c[0] == "adopt"], [])

    def test_a_run_that_is_not_agreed_now_is_not_adopted(self):
        self.started()
        self.server.agreed = False  # the agreement ended since
        rc, _, err = pb("adopt", NAME)
        self.assertEqual(rc, 1)
        self.assertIn("not agreed", err)
        self.assertEqual([c for c in self.server.log if c[0] == "adopt"], [])

    def test_a_playbook_that_is_not_shared_is_not_adopted(self):
        os.remove(ps.path(NAME, "shared.json"))
        rc, _, err = pb("adopt", NAME)
        self.assertEqual(rc, 1)
        self.assertIn("not shared", err)

    def test_adopting_a_plugin_run_again_says_so(self):
        self.plugin_run()
        rc, out, err = pb("adopt", NAME)
        self.assertEqual(rc, 0, err)
        self.assertIn("already", out)
        self.assertEqual([c for c in self.server.log if c[0] == "adopt"], [])

    def test_the_next_write_adopts_by_itself_and_goes_through(self):
        self.started()
        self.as_("builder")
        rc, _, err = pb("done", NAME, "1", "--proof", "ci/1")
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.run_json()["authority"], "plugin")
        self.assertEqual([(c[2]["ev"], c[2]["step"]) for c in self.marks_sent()], [("done", "1")])

    def test_a_next_write_that_cannot_adopt_stays_local_and_says_nothing(self):
        self.started()
        self.server.adopt_answer = ("client", {"error": "no", "reason": "mismatch", "step": "1"})
        rc, out, err = pb("done", NAME, "1", "--proof", "ci/1")
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.marks_sent(), [])
        self.assertNotEqual(self.run_json().get("authority"), "plugin")
        self.assertNotIn("adopt", err)
        # it is not asked again at once
        n = len([c for c in self.server.log if c[0] == "adopt"])
        self.as_("ai-most")
        pb("start", NAME, "2")
        self.assertEqual(len([c for c in self.server.log if c[0] == "adopt"]), n)


class OldPlugin(World):
    def test_a_plugin_that_does_not_name_the_authority_is_never_asked_to_adopt(self):
        self.server.answer_authority = False
        self.as_("builder")
        self.assertEqual(pb("start", NAME, "1")[0], 0)
        self.assertEqual(pb("done", NAME, "1", "--proof", "ci/1")[0], 0)
        self.assertEqual([c for c in self.server.log if c[0] == "adopt"], [])
