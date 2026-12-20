"""playbook-plugin-run, slice 1 (authority): a run of the plugin is written through the plugin, a started step that cannot report
waits in a local outbox and is sent late, once, and a local run is adopted when the two folds agree."""

import json
import os
import threading
from unittest import mock

from aipb import bridge, plan_format, plan_handover, plan_runs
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
        self.unknown = set()   # roles ai-most knows no identity for on this machine: it refuses the call before the network
        self.clock = 1796000100.0
        self.playbook = {}     # run -> the playbook it belongs to (the stub knows the plans by name)
        self.card = lambda: {}  # the card the person was last asked, as the edge would hold it: {"do", "commands", ...}
        self.cards = {}        # press record id -> {"answer", "by"} the edge holds
        self.used = set()

    def agreement(self, name=NAME):
        digest = self.digest if name == NAME else ps.digest(name, ps.read(name)[0])
        if not self.agreed:
            return {"playbook": name, "latest": 1, "digest": digest, "line": "", "agreed": False, "approvers": ["alice"], "edge_set": True}
        entry = {"key": "plan", "path": "plan.md", "sha256": "0" * 64, "exec": False}
        return {"playbook": name, "latest": 1, "digest": digest, "line": "", "agreed": True, "approvers": ["alice"], "edge_set": True,
                "agreement": {"playbook": name, "version": 1, "digest": digest, "entries": [entry], "agreed_by_name": "alice",
                              "agreed_at": 1796000000, "via": "edge-card", "record": "rec1", "card": "card1"}}

    def __call__(self, cfg, method, route, body=None, timeout=20, grace=10):
        parts = route.split("/")
        data = json.loads(body) if body else None
        if method == "GET" and route.endswith("/agreement"):
            return bridge.ApiResult("ok", json.dumps(self.agreement(parts[4])))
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

    def deny(self, code_reason, why, recorded=False):
        return bridge.ApiResult("client", json.dumps(dict({"error": why, "reason": code_reason}, **({"recorded": True} if recorded else {}))))

    @staticmethod
    def invalid(data):
        """What the route refuses with 400 before it looks at the run (mattermost-plugin/server/authority.go badMarkRequest; the two are
        held equal by tests/vectors/mark-body.json)."""
        control = lambda v: any((ord(c) < 32 and c not in "\n\t") or ord(c) == 127 for c in v)
        if data.get("ev") not in ("start", "done", "fail", "rolled-back", "stop", "wait", "skip", "take", "decide", "go"):
            return "the ev is not a mark"
        if not data.get("step") or not data.get("sid"):
            return "a mark names its step and its session (sid)"
        for k in ("ev", "step", "sid", "value", "record"):
            if len(data.get(k) or "") > 200 or control(data.get(k) or ""):
                return "%s is too long or has a control character" % k
        for k in ("proof", "why"):
            if len(data.get(k) or "") > 4000 or control(data.get(k) or ""):
                return "%s is too long or has a control character" % k
        ct = data.get("client_at", 0)
        if not (0 <= ct < 1e11):
            return "bad client_at or record"
        if data.get("late") and data["ev"] not in ("done", "fail", "stop", "rolled-back"):
            return "only a done, fail, stop or rolled-back can be reported late"
        return ""

    def marks(self, run, data):
        """The rules of the marks route that the client depends on: who sends it, the press record of a person's act, the key."""
        if self.down:
            return bridge.ApiResult("server", err="no answer")
        if self.invalid(data):
            return bridge.ApiResult("client", json.dumps({"error": self.invalid(data)}))
        if os.environ.get("AIMOST_ROLE", "") in self.unknown:
            return bridge.ApiResult("refused", err="aimost: no identity for this role")
        if self.answer:
            kind, ans = self.answer
            return bridge.ApiResult(kind, json.dumps(ans))
        name = self.playbook.get(run, NAME)
        plan = plan_format.parse(ps.read(name)[0])[0]
        step = next(x for x in plan["steps"] if str(x["num"]) == data["step"])
        sender = os.environ.get("AIMOST_ROLE", "")
        people = ("alice",)
        person = all(x in people for x in plan_format.performers(step["who"]))
        held = self.stored.setdefault(run, [])
        if data["ev"] == "go" or person:  # a person's act: the edge's press record stands for it
            card_ev, answer = {"fail": ("done", "no"), "decide": ("decide", data.get("value"))}.get(data["ev"], (data["ev"], "yes"))
            rec = self.cards.get(data.get("record") or "")
            spec = self.card()
            line = "mark run %s step %s %s" % (run, data["step"], card_ev)
            if not rec or rec["answer"] != answer or spec.get("commands") != [line] or not spec.get("do", "").endswith(
                    " — run %s, step %s" % (run, data["step"])) or rec["by"] != "alice" or data["record"] in self.used:
                return self.deny("record", "a person's act needs the edge's press record of this act (%r)" % (spec.get("commands"),))
            self.used.add(data["record"])
        elif sender not in plan_format.performers(step["who"]):
            return self.deny("not-actor", "step %s is %s's, not %s's" % (data["step"], step["who"], sender or "nobody's"))
        last = [m for m in held if m["step"] == data["step"]][-1:]  # the key (step, ev, sid) of the step's latest mark
        dup = [m for m in last if (m["ev"], m["sid"]) == (data["ev"], data["sid"])]
        if dup:
            event = dup[0]
        else:
            self.clock += 1
            event = dict(data, seq=len(held), by=sender or "alice", sha=self.agreement(name)["digest"], sfp=FP, ts=self.clock, origin="plugin", **{"as": ""})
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

    def as_(self, name):
        super().as_(name)
        os.environ["AIMOST_ROLE"] = {"worker-7": "devops"}.get(name, name)  # the account the plugin sees: ai-most's role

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

    def test_any_next_write_sends_the_outbox_first_each_line_as_the_account_that_wrote_it(self):
        self.plugin_run()
        self.as_("builder")
        pb("start", NAME, "1")
        self.server.down = True
        pb("done", NAME, "1", "--proof", "ci/1")
        self.server.down = False
        self.as_("ai-most")  # another account writes: it sends the builder's line as the builder, then its own
        rc, _, err = pb("start", NAME, "2")
        self.assertEqual(rc, 0, err)
        self.assertEqual([(m["ev"], m["step"], m["by"]) for m in self.server.stored[RUN]],
                         [("start", "1", "builder"), ("done", "1", "builder"), ("start", "2", "ai-most")])
        self.assertEqual(self.outbox(), [])
        self.assertEqual(os.environ["AIMOST_ROLE"], "ai-most")  # the account of this process is back

    def test_a_session_that_wrote_a_done_and_never_wrote_again_has_it_delivered_by_the_timer_as_that_session(self):
        self.plugin_run()
        self.as_("builder")
        pb("start", NAME, "1")
        self.server.down = True
        pb("done", NAME, "1", "--proof", "ci/1")
        self.server.down = False
        (line,) = self.outbox()
        self.assertEqual(line["sender"], "builder")
        os.environ["AIMOST_ROLE"] = "ai-playbooks"  # the session is gone; the timer runs as its own account, `playbook.bot`
        rc, _, err = pb("watch")
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.outbox(), [])
        held = self.server.stored[RUN]
        self.assertEqual([(m["ev"], m["by"], m.get("late")) for m in held], [("start", "builder", None), ("done", "builder", True)])
        self.assertEqual(os.environ["AIMOST_ROLE"], "ai-playbooks")

    def test_a_line_whose_sender_has_no_identity_here_stays_and_is_said_once(self):
        self.plugin_run()
        self.as_("builder")
        pb("start", NAME, "1")
        self.server.down = True
        pb("done", NAME, "1", "--proof", "ci/1")
        self.server.down = False
        self.server.unknown = {"builder"}
        cfg = plan_runs.remembered() or {}
        import io
        from contextlib import redirect_stderr
        said = []
        for _ in range(3):
            err = io.StringIO()
            with redirect_stderr(err):
                self.assertEqual(plan_runs.flush(cfg, NAME), 0)
            said.append(err.getvalue())
        self.assertEqual(len(self.outbox()), 1)
        self.assertIn("builder", said[0])
        self.assertEqual(said[1:], ["", ""])  # said once, not at every pass
        self.server.unknown = set()
        self.assertEqual(plan_runs.flush(cfg, NAME), 1)  # and it goes when the identity is there
        self.assertEqual(self.outbox(), [])

    def test_a_line_that_cannot_be_sent_does_not_hold_back_the_others(self):
        self.plugin_run()
        cfg = plan_runs.remembered() or {}
        a = {"run": RUN, "step": "1", "ev": "stop", "sid": "s1", "why": "x", "client_at": 1.0, "late": True, "sender": "ghost"}
        b = {"run": RUN, "step": "2", "ev": "stop", "sid": "s2", "why": "x", "client_at": 1.0, "late": True, "sender": "ai-most"}
        plan_runs._outbox_write(NAME, [a, b])
        self.server.unknown = {"ghost"}
        self.assertEqual(plan_runs.flush(cfg, NAME), 1)
        self.assertEqual([x["step"] for x in self.outbox()], ["1"])

    def test_a_line_is_dropped_only_when_the_plugin_says_it_wrote_the_refusal_down(self):
        self.plugin_run()
        self.as_("builder")
        pb("start", NAME, "1")
        self.server.down = True
        pb("done", NAME, "1", "--proof", "ci/1")
        self.server.down = False
        cfg = plan_runs.remembered() or {}
        for reason in ("not-actor", "unknown", "record", "full", "busy", "waits", "missing", "taken"):  # a 401, 403, 404, 413 or a 409 it did not record
            self.server.answer = ("client", {"error": "no", "reason": reason})
            self.assertEqual(plan_runs.flush(cfg, NAME), 0)
            self.assertEqual(len(self.outbox()), 1, reason)
        held = self.outbox()
        for reason in ("taken", "final", "agreement-ended", "not-agreed", "waits", "record", "missing", "anything"):  # whatever it recorded
            plan_runs._outbox_write(NAME, held)
            self.server.answer = ("client", {"error": "no", "reason": reason, "recorded": True})
            self.assertEqual(plan_runs.flush(cfg, NAME), 0)
            self.assertEqual(self.outbox(), [], reason)

    def test_a_late_mark_the_plugin_refused_and_wrote_down_is_dropped_said_and_told_to_the_curator(self):
        self.plugin_run()
        self.as_("builder")
        pb("start", NAME, "1")
        self.server.down = True
        pb("done", NAME, "1", "--proof", "ci/1")
        self.server.down = False
        self.server.answer = ("client", {"error": "step 1 is now ops's", "reason": "taken", "step": "1", "recorded": True})
        told = []
        import io
        from contextlib import redirect_stderr
        err = io.StringIO()
        with mock.patch.object(plan_handover, "to_actor", lambda cfg, who, text: told.append((who, text)) or "aimost"), redirect_stderr(err):
            self.assertEqual(plan_runs.flush(plan_runs.remembered() or {}, NAME, curator="ops"), 0)
        self.assertEqual(self.outbox(), [])
        self.assertIn("step 1 is now ops's", err.getvalue())
        self.assertEqual([t[0] for t in told], ["ops"])
        self.assertIn("done", told[0][1])
        self.assertIn("step 1 is now ops's", told[0][1])

    def test_a_line_with_no_sender_is_kept_and_said_once(self):
        self.plugin_run()
        cfg = plan_runs.remembered() or {}
        os.environ["AIMOST_ROLE"] = "ai-most"
        plan_runs._outbox_write(NAME, [{"run": RUN, "step": "2", "ev": "stop", "sid": "s2", "why": "x", "client_at": 1.0, "late": True}])
        import io
        from contextlib import redirect_stderr
        said = []
        for _ in range(2):
            err = io.StringIO()
            with redirect_stderr(err):
                self.assertEqual(plan_runs.flush(cfg, NAME), 0)
            said.append(err.getvalue())
        self.assertEqual(len(self.outbox()), 1)
        self.assertEqual(self.marks_sent(), [])  # not sent as whoever happens to run the pass
        self.assertIn("no sender", said[0])
        self.assertEqual(said[1], "")

    def test_a_kept_line_holds_back_the_later_lines_of_its_step(self):
        self.plugin_run()
        cfg = plan_runs.remembered() or {}
        mk = lambda step, sid, who: {"run": RUN, "step": step, "ev": "stop", "sid": sid, "why": "x", "client_at": 1.0, "late": True, "sender": who}
        plan_runs._outbox_write(NAME, [mk("1", "a", "ghost"), mk("1", "b", "builder"), mk("2", "c", "ai-most")])
        self.server.unknown = {"ghost"}
        self.assertEqual(plan_runs.flush(cfg, NAME), 1)
        self.assertEqual([(x["step"], x["sid"]) for x in self.outbox()], [("1", "a"), ("1", "b")])  # b waits behind a; step 2 went
        self.assertEqual([(m["step"], m["sid"]) for m in self.server.stored[RUN]], [("2", "c")])


class StubIsAsStrictAsTheRoute(World):
    def test_the_stub_refuses_the_bodies_the_route_refuses_with_400(self):
        with open(os.path.join(os.path.dirname(os.path.abspath(__file__)), "vectors", "mark-body.json"), encoding="utf-8") as f:
            vectors = json.load(f)
        self.assertGreaterEqual(len(vectors), 15)
        for v in vectors:
            self.assertEqual(self.server.invalid(v["body"]) == "", v["ok"], v["name"])


class Cache(World):
    """The local journal of a plugin run holds no mark the plugin does not (S3) and the outbox is one writer at a time (S1)."""

    def marks(self):
        from aipb import plan
        return plan.load(NAME)[3]["marks"]

    def test_a_report_in_the_outbox_is_not_followed_locally_until_the_plugin_has_it(self):
        self.plugin_run()
        self.as_("builder")
        pb("start", NAME, "1")
        self.server.down = True
        pb("done", NAME, "1", "--proof", "ci/1")
        self.assertEqual(self.marks()[1], "run")  # `next` and the hand-over do not see a done the plugin does not hold
        self.server.down = False
        self.assertEqual(plan_runs.flush(plan_runs.remembered() or {}, NAME), 1)
        self.assertEqual(self.marks()[1], "done")

    def test_a_late_report_the_plugin_refused_never_becomes_a_done_here(self):
        self.plugin_run()
        self.as_("builder")
        pb("start", NAME, "1")
        self.server.down = True
        pb("done", NAME, "1", "--proof", "ci/1")
        self.server.down = False
        self.server.answer = ("client", {"error": "step 1 is now ops's", "reason": "taken", "step": "1", "recorded": True})
        plan_runs.flush(plan_runs.remembered() or {}, NAME)
        self.assertEqual(self.marks()[1], "run")
        (refused,) = self.local("late-refused")
        self.assertEqual((refused["step"], refused["value"], refused["sid"]), (1, "done", "a0000000-0000-0000-0000-000000000001"))

    def test_the_outbox_is_one_writer_at_a_time(self):
        self.plugin_run()
        cfg = plan_runs.remembered() or {}
        a = {"run": RUN, "step": "1", "ev": "done", "sid": "s1", "proof": "x", "client_at": 1.0, "late": True, "sender": "builder"}
        b = dict(a, step="2", sid="s2")
        plan_runs._outbox_write(NAME, [a])
        os.environ["AIMOST_ROLE"] = "builder"
        other = []

        def late_line():
            plan_runs._outbox_add(NAME, b)

        inner = self.server.__call__

        def api(cfg_, method, route, body=None, timeout=20, grace=10):
            if not other:  # while the first line is on its way another writer adds its own
                t = threading.Thread(target=late_line)
                t.start()
                other.append(t)
                t.join(0.3)
            return inner(cfg_, method, route, body, timeout, grace)
        with mock.patch.object(bridge, "api", api):
            plan_runs.flush(cfg, NAME)
        other[0].join(5)
        self.assertEqual([x["step"] for x in self.outbox()], ["2"])  # the new line is not lost under the rewrite


class Adoption(World):
    def started(self):
        """A local run: step 1 started by the builder session, mirrored."""
        self.as_("builder")
        self.assertEqual(pb("start", NAME, "1")[0], 0)
        return self.run_json()["run"]

    def test_adopt_holds_the_runs_lock_and_sends_the_rounds_and_the_answers(self):
        self.started()
        held = []
        real = plan_runs.adopt

        def adopt(cfg, name, flush_mirror=True):
            import fcntl
            with open(os.path.join(ps.path(name), ".lock"), "a") as f:
                try:
                    fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)
                    held.append(False)
                except OSError:
                    held.append(True)
            return real(cfg, name, flush_mirror)
        with mock.patch.object(plan_runs, "adopt", adopt):
            self.assertEqual(pb("adopt", NAME)[0], 0)
        self.assertEqual(held, [True])
        (kind, adopted, body), = [c for c in self.server.log if c[0] == "adopt"]
        self.assertEqual(body["fold"]["rounds"], {"1": 0, "2": 0, "3": 0, "4": 0})
        self.assertEqual(body["fold"]["decided"], {})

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


def last_spec(world):
    """The card description ai-most was last given by `confirm`: one JSON line after its command line in the fake's log."""
    lines = world.sent().splitlines()
    idx = [i for i, l in enumerate(lines) if l.startswith("confirm")]
    return json.loads(lines[idx[-1] + 1]) if idx else {}


class PersonActs(World):
    """M1: the card of a person's act in a plugin run carries the act's own command block and title, and the press record
    that ai-most hands back goes with the mark — the stub checks the record the way the plugin does."""

    def setUp(self):
        super().setUp()
        self.plugin_run()
        self.server.card = lambda: last_spec(self)
        for who, n in (("builder", "1"), ("ai-most", "2"), ("worker-7", "3")):
            self.as_(who)
            self.assertEqual(pb("start", NAME, n)[0], 0)
            self.assertEqual(pb("done", NAME, n, "--proof", "ok")[0], 0)
        ps.append(NAME, {"ev": "thread", "root": "t" * 26, "sha": ps.digest(NAME, ps.read(NAME)[0])})
        self.as_("builder")

    def press(self, record, answer, rc=0):
        self.server.cards[record] = {"answer": answer, "by": "alice"}
        self.aimost(rc, confirm_json={"id": "c1", "answer": answer, "by": "alice", "user_id": "u1", "record": record})

    def test_the_ok_of_a_person_step_names_the_act_and_its_record_goes_with_the_mark(self):
        self.press("recA", "yes")
        rc, out, err = pb("ask", NAME, "4")
        self.assertEqual(rc, 0, err)
        spec = last_spec(self)
        self.assertEqual(spec["commands"], ["mark run %s step 4 done" % RUN])
        self.assertTrue(spec["do"].endswith(" — run %s, step 4" % RUN), spec["do"])
        self.assertLessEqual(len(spec["do"]), 160)
        sent = [c[2] for c in self.marks_sent() if c[2]["step"] == "4"]
        self.assertEqual([(m["ev"], m["record"]) for m in sent], [("done", "recA")])
        self.assertEqual([(m["ev"], m["sid"]) for m in self.server.stored[RUN] if m["step"] == "4"], [("done", "edge:recA")])  # a sid of its own: the press
        self.assertEqual(self.local("done")[-1]["record"], "recA")

    def test_the_cannot_of_a_person_step_is_her_no_to_the_card_that_asks_for_the_done(self):
        self.press("recB", "no", rc=1)
        rc, out, err = pb("ask", NAME, "4")
        self.assertEqual(last_spec(self)["commands"], ["mark run %s step 4 done" % RUN])
        sent = [c[2] for c in self.marks_sent() if c[2]["step"] == "4"]
        self.assertEqual([(m["ev"], m["record"]) for m in sent], [("fail", "recB")])
        held = [m for m in self.server.stored[RUN] if m["step"] == "4"]  # the plugin took it: sid and record both
        self.assertEqual([(m["ev"], m["sid"]) for m in held], [("fail", "edge:recB")])

    def test_a_press_the_plugin_cannot_verify_marks_nothing_and_says_why(self):
        self.aimost(0, confirm_json={"id": "c1", "answer": "yes", "by": "alice", "user_id": "u1", "record": "unknown"})
        rc, out, err = pb("ask", NAME, "4")
        self.assertEqual(rc, 1)
        self.assertIn("press record", err)
        self.assertEqual(self.local("done")[-1]["step"], 3)

    def test_a_press_with_no_record_sends_none_and_the_plugin_refuses(self):
        self.aimost(0, confirm_json={"id": "c1", "answer": "yes", "by": "alice", "user_id": "u1"})  # an ai-most that gives no record
        rc, _, err = pb("ask", NAME, "4")
        self.assertEqual(rc, 1)
        self.assertNotIn("record", [c[2] for c in self.marks_sent()][-1])

    def test_the_card_of_a_mirror_run_is_what_it_was(self):
        os.remove(ps.path(NAME, "run.json"))
        self.server.authority.clear()
        self.aimost(0, confirm_json={"id": "c1", "answer": "yes", "by": "alice"})
        pb("ask", NAME, "4")
        self.assertNotIn("commands", last_spec(self))
        self.assertNotIn("— run", last_spec(self)["do"])


class ConditionAnswer(World):
    def test_a_persons_answer_to_a_condition_is_a_mark_with_the_record_and_a_sid_of_its_own(self):
        from test_plan import PERSON_IF
        ps.write("ifs", PERSON_IF)
        ps.append("ifs", {"ev": "thread", "root": "t" * 26, "sha": "x"})
        with open(ps.path("ifs", "shared.json"), "w") as f:
            json.dump({"plugin": "ai-playbooks", "version": 1}, f)
        run = "ef56ab12cd34ef56"
        with open(ps.path("ifs", "run.json"), "w") as f:
            json.dump({"run": run, "base": 0, "acked": 0, "failed_at": 0, "authority": "plugin"}, f)
        self.server.authority[run] = "plugin"
        self.server.playbook[run] = "ifs"
        self.server.card = lambda: last_spec(self)
        self.server.cards["recD"] = {"answer": "yes", "by": "alice"}
        self.as_("builder")
        self.assertEqual(pb("start", "ifs", "0100-pre")[0], 0)
        self.assertEqual(pb("done", "ifs", "0100-pre", "--proof", "ls 0")[0], 0)
        self.aimost(0, confirm_json={"id": "c1", "answer": "yes", "by": "alice", "user_id": "u1", "record": "recD"})
        rc, out, err = pb("ask", "ifs", "0200-carried")
        self.assertEqual(rc, 0, err)
        self.assertEqual(last_spec(self)["commands"], ["mark run %s step 0200-carried decide" % run])
        held = [m for m in self.server.stored[run] if m["step"] == "0200-carried"]
        self.assertEqual([(m["ev"], m["value"], m["sid"], m["record"]) for m in held], [("decide", "yes", "edge:recD", "recD")])


class ConfirmGo(World):
    GATED = PERSON_GATED = None

    def test_the_go_card_of_a_confirm_step_names_the_go_and_its_record_goes_with_the_mark(self):
        text = EXAMPLE.replace("| # | Step | Who | After | Done when | If not |\n|---|------|-----|-------|-----------|--------|\n",
                               "| # | Step | Who | After | Done when | If not | Confirm |\n|---|------|-----|-------|-----------|--------|---------|\n")
        text = text.replace("| fix 2 |\n", "| fix 2 | yes |\n", 1)
        for row in ("| fix 2: then ask |", "| rollback |", "| stop |"):
            text = text.replace(row + "\n", row + " |\n")
        ps.write("gated", text)
        ps.append("gated", {"ev": "thread", "root": "t" * 26, "sha": "x"})
        with open(ps.path("gated", "shared.json"), "w") as f:
            json.dump({"plugin": "ai-playbooks", "version": 1}, f)
        run = "cd34ef56ab12cd34"
        with open(ps.path("gated", "run.json"), "w") as f:
            json.dump({"run": run, "base": 0, "acked": 0, "failed_at": 0, "authority": "plugin"}, f)
        self.server.authority[run] = "plugin"
        self.server.playbook[run] = "gated"
        self.server.card = lambda: last_spec(self)
        self.server.cards["recG"] = {"answer": "yes", "by": "alice"}
        self.server.digest = ps.digest("gated", text)
        self.aimost(0, confirm_json={"id": "c1", "answer": "yes", "by": "alice", "user_id": "u1", "record": "recG"})
        self.as_("builder")
        rc, out, err = pb("start", "gated", "1")
        self.assertEqual(rc, 0, err)
        self.assertEqual(last_spec(self)["commands"], ["mark run %s step 1 go" % run])
        self.assertEqual([(c[2]["ev"], c[2].get("record")) for c in self.marks_sent()], [("go", "recG"), ("start", None)])
        self.assertEqual([(m["ev"], m["sid"]) for m in self.server.stored[run]][:1], [("go", "edge:recG")])


class Locks(World):
    """Every command that writes a mark of a shared playbook holds the playbook's lock while the write may adopt the run."""

    def probed(self, setup, command):
        import fcntl
        held = []
        self.server.answer_authority = False  # no adoption in the setup: the run stays a mirror run, so every write asks maybe_adopt

        def probe(cfg, name):
            with open(os.path.join(ps.path(name), ".lock"), "a") as f:
                try:
                    fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)
                    held.append(False)
                except OSError:
                    held.append(True)
        setup()
        with mock.patch.object(plan_runs, "maybe_adopt", probe):
            command()
        return held

    def fresh(self):
        """A playbook with no run and no journal, as before its first mark."""
        for x in ("journal.jsonl", "run.json", "outbox.jsonl"):
            try:
                os.remove(ps.path(NAME, x))
            except OSError:
                pass

    def upto(self, n):
        def go():
            for who, step in (("builder", "1"), ("ai-most", "2"), ("worker-7", "3"))[:n]:
                self.as_(who)
                pb("start", NAME, step)
                pb("done", NAME, step, "--proof", "ok")
        return go

    def test_done_fail_stop_hold_the_lock(self):
        self.as_("builder")
        self.assertEqual(self.probed(lambda: pb("start", NAME, "1"), lambda: pb("done", NAME, "1", "--proof", "ci")), [True])
        for ev, argv in (("fail", ["fail", NAME, "1", "--why", "red"]), ("stop", ["stop", NAME, "1", "--why", "enough"])):
            self.fresh()
            self.as_("builder")
            self.assertEqual(self.probed(lambda: pb("start", NAME, "1"), lambda: pb(*argv)), [True], ev)

    def test_the_persons_ok_and_cannot_hold_the_lock(self):
        from aipb import plan
        cfg = {"playbook": {"people": ["alice"]}}
        self.assertEqual(self.probed(self.upto(3), lambda: plan.person_ok(cfg, NAME, "4", "chat", "alice")), [True])
        self.fresh()
        self.assertEqual(self.probed(self.upto(3), lambda: plan.person_cannot(cfg, NAME, "4", "chat", "alice")), [True])


class MirrorTurnedPlugin(World):
    def test_a_mirror_line_the_plugin_refuses_as_its_runs_makes_the_run_the_plugins_and_says_the_marks_it_did_not_take(self):
        self.as_("builder")
        self.assertEqual(pb("start", NAME, "1")[0], 0)  # a local run, mirrored
        self.server.authority[self.run_json()["run"]] = "plugin"  # adopted from another machine
        self.server.adopt_answer = ("client", {"error": "no", "reason": "mismatch", "step": "1"})  # and not by this one
        rc, out, err = pb("done", NAME, "1", "--proof", "ci/1")
        self.assertEqual(self.run_json()["authority"], "plugin")
        self.assertIn("the plugin's", err)
        self.assertIn("step 1 done", err)  # the mark that was written here only, and where it stands
        from aipb import plan
        self.assertEqual(plan.load(NAME)[3]["marks"][1], "run")  # and the local reading does not follow a done the plugin lacks
