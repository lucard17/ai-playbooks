"""A run the plugin made (a request of `new --case`) has no local playbook: its steps are marked by the run id, `aipb playbook start|done|
fail|decide|take|stop <run-id> <step>`, and the plugin alone decides — the client reads the run, checks what a local command checks,
sends the mark and prints the fold's answer."""

import json
import re
import subprocess
import urllib.parse
from unittest import mock

from aipb import bridge, plan_run_marks
from aipb import plan as plan_mod
from test_plan import PlanWorld, pb

RUN = "run-bfda6e0ae4ca"
OTHER = "run-0123456789ab"
DIGEST = "d1" * 32


def detail(phase="running", marks=("wait", "wait"), who=("builder", "ai-most"), by=("", ""), requires=(), whys=(),
           confirm=(), groups=(), says=(), dos=(), ensures=(), elses=(), thread="root1", digest=DIGEST, events=(),
           playbook="probe", version=1):
    steps = []
    for i in range(len(marks)):
        s = {"num": str(i + 1), "what": "step %d" % (i + 1), "who": who[i], "mark": marks[i], "by": by[i],
             "require": requires[i] if i < len(requires) else "", "why": whys[i] if i < len(whys) else ""}
        if i < len(confirm) and confirm[i]:
            s.update({"confirm": "yes", "group": groups[i] if i < len(groups) else "",
                      "say": says[i] if i < len(says) else "step %d" % (i + 1),
                      "do": dos[i] if i < len(dos) else "do step %d" % (i + 1),
                      "ensure": ensures[i] if i < len(ensures) else "step %d done" % (i + 1),
                      "else": elses[i] if i < len(elses) else {"kind": "stop", "n": 0, "text": "", "run": ""}})
        steps.append(s)
    cur = next((s for s in steps if s["mark"] in ("run", "rollback")), None) or next((s for s in steps if s["mark"] == "wait"), None)
    out = {"id": RUN, "playbook": playbook, "version": version, "authority": "plugin", "phase": phase, "state": phase,
           "status": "running", "digest": digest, "thread": thread, "events": list(events), "steps": steps}
    if cur and phase == "running":
        out.update(current_step=cur["num"], current_who=cur["who"])
    return out


class Server:
    def __init__(self):
        self.calls = []
        self.detail = detail()
        self.mark = None   # a fixed (kind, body) answer to a mark
        self.finish = None  # a fixed (kind, body) answer to the draft finish route
        self.version_text = ""
        self.version_files = {}  # key -> text of one file of the version
        self.version_file_fail = ""  # a key of version_files the file route refuses
        self.version_file_bad = ""  # a key of version_files the file route answers with non-text
        self.approvers = ["alice"]
        self.agreement_approvers = []

    def __call__(self, cfg, method, route, body=None, timeout=20, grace=10):
        self.calls.append((method, route, json.loads(body) if body else None))
        if route == "/api/v1/runs/%s" % RUN and method == "GET":
            return bridge.ApiResult("ok", json.dumps(self.detail))
        if route == "/api/v1/runs/%s/finish" % RUN:
            kind, answer = self.finish or ("ok", {"run": RUN, "finished": True, "dup": False, "event": {"ev": "finish"}})
            return bridge.ApiResult(kind, json.dumps(answer))
        if route == "/api/v1/runs/%s/marks" % RUN:
            if self.mark:
                return bridge.ApiResult(self.mark[0], json.dumps(self.mark[1]))
            marks = {s["num"]: s["mark"] for s in self.detail["steps"]}
            ev = json.loads(body)
            marks[ev["step"]] = {"start": "run", "done": "done", "fail": "wait", "stop": "stop", "take": "run", "skip": "skip"}.get(ev["ev"], "wait")
            return bridge.ApiResult("ok", json.dumps({"run": RUN, "seq": 3, "event": {"ev": ev["ev"], "step": ev["step"]}, "dup": False,
                                                      "fold": {"marks": marks, "status": "running"}}))
        parts = urllib.parse.urlsplit(route)
        m = re.fullmatch(r"/api/v1/playbooks/([^/]+)/versions/(\d+)/file", parts.path)
        if method == "GET" and m:
            key = (urllib.parse.parse_qs(parts.query).get("key") or [""])[0]
            if key == self.version_file_fail:
                return bridge.ApiResult("client", json.dumps({"error": "the file is missing"}))
            if key == self.version_file_bad:
                return bridge.ApiResult("ok", 123)
            if key in self.version_files:
                return bridge.ApiResult("ok", self.version_files[key])
            return bridge.ApiResult("client", json.dumps({"error": "not found"}))
        m = re.fullmatch(r"/api/v1/playbooks/([^/]+)/versions/(\d+)", route)
        if method == "GET" and m:
            return bridge.ApiResult("ok", json.dumps({"n": int(m.group(2)), "approvers": self.approvers, "playbook": m.group(1),
                                                      "text": self.version_text,
                                                      "files": [{"key": k} for k in sorted(self.version_files)]}))
        m = re.fullmatch(r"/api/v1/playbooks/([^/]+)/agreement", route)
        if method == "GET" and m:
            return bridge.ApiResult("ok", json.dumps({"playbook": m.group(1), "approvers": self.agreement_approvers}))
        return bridge.ApiResult("client", json.dumps({"error": "not found"}))

    def marks(self):
        return [c for c in self.calls if c[1].endswith("/marks")]


class RunMarks(PlanWorld):
    def setUp(self):
        super().setUp()
        self.server = Server()
        for p in (mock.patch.object(bridge, "api", self.server), mock.patch.object(bridge, "sender", lambda cfg: "builder")):
            p.start()
            self.addCleanup(p.stop)
        self.as_("builder")

    def test_an_actor_starts_the_current_step_of_a_run_it_did_not_make(self):
        rc, out, err = pb("start", RUN, "1")
        self.assertEqual((rc, err), (0, ""))
        (method, route, body), = self.server.marks()
        self.assertEqual((method, body["ev"], body["step"]), ("POST", "start", "1"))
        self.assertIn("step 1", out)
        self.assertNotIn("not agreed", out + err)

    def test_nothing_is_written_here(self):
        pb("start", RUN, "1")
        import os
        from aipb import plan_store as ps
        self.assertFalse(os.path.exists(ps.path(RUN)))

    def test_done_needs_a_proof(self):
        self.server.detail = detail(marks=("run", "wait"), by=("builder", ""))
        rc, _, err = pb("done", RUN, "1")
        self.assertEqual(rc, 2)
        self.assertEqual(self.server.marks(), [])
        rc, out, err = pb("done", RUN, "1", "--proof", "ok 3/3")
        self.assertEqual((rc, err), (0, ""))
        self.assertEqual(self.server.marks()[0][2]["proof"], "ok 3/3")
        self.assertIn("step 2", out)  # the next step and who is told

    def test_the_answer_names_the_next_step_and_who(self):
        self.server.detail = detail(marks=("run", "wait"), by=("builder", ""))
        _, out, _ = pb("done", RUN, "1", "--proof", "x")
        self.assertIn("ai-most", out)

    def test_another_actors_step_is_refused_before_the_plugin_is_asked(self):
        self.server.detail = detail(who=("devops", "ai-most"))
        rc, _, err = pb("start", RUN, "1")
        self.assertEqual(rc, 1)
        self.assertIn("belongs to devops", err)
        self.assertEqual(self.server.marks(), [])

    def _bots(self, logins, exists=True):
        for p in (mock.patch.object(bridge, "bot_logins", lambda cfg: logins),
                  mock.patch.object(bridge, "login_exists", lambda cfg, l: exists)):
            p.start()
            self.addCleanup(p.stop)

    def test_a_step_naming_the_role_is_the_callers_when_the_bot_has_a_prefix(self):
        self._bots({"builder": "alice-builder"})
        self.server.detail = detail(who=("builder", "ai-most"))
        self.assertEqual(pb("start", RUN, "1")[0], 0)

    def test_a_step_naming_the_callers_bot_login_is_the_callers(self):
        self._bots({"builder": "alice-builder"})
        self.server.detail = detail(who=("alice-builder", "ai-most"))
        self.assertEqual(pb("start", RUN, "1")[0], 0)

    def test_a_step_naming_the_bot_of_another_role_is_refused(self):
        self._bots({"builder": "alice-builder", "devops": "alice-devops"})
        self.server.detail = detail(who=("alice-devops", "ai-most"))
        rc, _, err = pb("start", RUN, "1")
        self.assertEqual(rc, 1)
        self.assertIn("step 1 belongs to alice-devops; you are builder (bot alice-builder): not the actor", err)  # the reason, not "not ready"
        self.assertEqual(self.server.marks(), [])

    def test_a_login_the_chat_says_is_no_bot_is_not_the_callers(self):
        self._bots({"builder": "alice-builder"}, exists=False)
        self.server.detail = detail(who=("alice-builder", "ai-most"))
        self.assertEqual(pb("start", RUN, "1")[0], 1)

    def test_the_refusal_names_the_step_who_and_the_caller(self):
        self._bots({"builder": "alice-builder"})
        self.server.detail = detail(who=("devops", "ai-most"))
        _, _, err = pb("start", RUN, "1")
        self.assertIn("step 1 belongs to devops; you are builder (bot alice-builder): not the actor", err)

    def test_a_run_that_is_not_running_is_refused(self):
        for phase in ("requested", "queued", "done", "stopped", "failed", "lapsed", "declined"):  # states the server sends (derive)
            self.server.detail = detail(phase=phase)
            rc, _, err = pb("start", RUN, "1")
            self.assertEqual(rc, 1, phase)
            self.assertIn(phase, err)
        self.assertEqual(self.server.marks(), [])

    def test_a_run_that_stood_takes_the_mark_that_brings_it_back(self):
        # the plugin returns a run that stood to its state on any mark (Decision 25): the client does not stand in the way
        self.server.detail = detail(phase="stood")
        rc, out, err = pb("start", RUN, "1")
        self.assertEqual((rc, err), (0, ""))
        self.assertEqual(len(self.server.marks()), 1)

    def test_a_step_that_is_not_ready_is_refused(self):
        self.server.detail = detail(marks=("done", "wait"), who=("builder", "builder"))
        rc, _, err = pb("start", RUN, "1")
        self.assertEqual(rc, 1)
        self.assertEqual(self.server.marks(), [])

    def test_no_such_step(self):
        rc, _, err = pb("start", RUN, "9")
        self.assertEqual(rc, 1)
        self.assertIn("no step 9", err)

    def test_the_plugins_refusal_is_printed_verbatim(self):
        self.server.mark = ("client", {"error": "step 1 is held by devops: take it first"})
        rc, _, err = pb("start", RUN, "1")
        self.assertEqual(rc, 1)
        self.assertIn("step 1 is held by devops: take it first", err)

    def test_a_missing_run_is_a_refusal(self):
        rc, _, err = pb("start", OTHER, "1")
        self.assertEqual(rc, 1)
        self.assertIn("not found", err)

    def test_fail_stop_take_and_rolled_back_go_through(self):
        self.server.detail = detail(marks=("run", "wait"), by=("builder", ""))
        self.assertEqual(pb("fail", RUN, "1", "--why", "red")[0], 0)
        self.assertEqual(pb("take", RUN, "1", "--why", "gone")[0], 0)
        self.assertEqual(pb("stop", RUN, "1", "--why", "halt")[0], 0)
        self.assertEqual(pb("fail", RUN, "1", "--why", "undone", "--rolled-back")[0], 1)  # not a rolling-back step
        self.assertEqual([c[2]["ev"] for c in self.server.marks()], ["fail", "take", "stop"])
        self.assertEqual(self.server.marks()[0][2]["why"], "red")

    def test_fail_and_stop_need_a_reason(self):
        self.server.detail = detail(marks=("run", "wait"), by=("builder", ""))
        self.assertEqual(pb("fail", RUN, "1")[0], 2)
        self.assertEqual(pb("stop", RUN, "1")[0], 2)
        self.assertEqual(self.server.marks(), [])

    def test_decide_needs_a_proof_before_the_plugin_is_asked(self):
        self.assertEqual(pb("decide", RUN, "1", "yes")[0], 2)
        self.assertEqual(self.server.marks(), [])

    def test_decide_of_a_step_that_is_not_waiting_is_refused_locally(self):
        self.server.detail = detail(marks=("done", "wait"), who=("builder", "builder"))
        rc, _, err = pb("decide", RUN, "1", "yes", "--proof", "seen")
        self.assertEqual(rc, 1)
        self.assertIn("takes no decide", err)
        self.assertEqual(self.server.marks(), [])

    def test_a_local_name_shaped_like_a_short_run_id_is_a_local_playbook(self):
        for name in ("run-2026", "run-cafe", "run-20261217"):
            rc, _, err = pb("new", name, "--concept", "x", "--values", "y")
            self.assertEqual((rc, err), (2, "aipb playbook: no file x\n"), name)  # the local `new` reads its files: no refusal for the shape of a run id
            self.assertFalse(plan_run_marks.is_run(name), name)

    def test_a_local_playbook_cannot_be_named_like_a_run_id(self):
        rc, _, err = pb("new", "run-0123456789ab", "--concept", "x", "--values", "y")
        self.assertEqual(rc, 2)
        self.assertIn("run id", err)

    def test_a_short_local_name_is_not_sent_to_the_plugin(self):
        rc, _, err = pb("show", "run-cafe")
        self.assertEqual(rc, 1)
        self.assertIn("no playbook 'run-cafe'", err)  # the local answer
        self.assertEqual(self.server.calls, [])

    def test_decide_sends_the_answer(self):
        rc, out, err = pb("decide", RUN, "1", "yes", "--proof", "seen")
        self.assertEqual((rc, err), (0, ""))
        body = self.server.marks()[0][2]
        self.assertEqual((body["ev"], body["value"], body["proof"]), ("decide", "yes", "seen"))

    def test_show_prints_the_iteration_of_a_loop_step(self):
        self.server.detail = detail(marks=("done", "run"), by=("builder", "builder"))
        self.server.detail["steps"][1]["iter"] = 2
        rc, out, err = pb("show", RUN)
        self.assertEqual((rc, err), (0, ""))
        self.assertIn("iteration 2", out)
        self.assertIn("iteration 2", [l for l in out.splitlines() if "step 2" in l][0])

    def test_show_reads_a_run(self):
        self.server.detail = detail(marks=("done", "run"), by=("builder", "ai-most"))
        rc, out, err = pb("show", RUN)
        self.assertEqual((rc, err), (0, ""))
        for word in ("probe", "running", "step 1", "done", "ai-most", RUN):
            self.assertIn(word, out)
        self.assertEqual(self.server.marks(), [])

    def test_a_local_name_is_still_local(self):
        rc, _, err = pb("start", "delivery", "1")
        self.assertEqual(self.server.calls, [])

    def test_the_request_prints_the_command_to_mark_with(self):
        from aipb import plan_request
        text = plan_request.next_line("run-0123456789ab")
        self.assertIn("aipb playbook start run-0123456789ab <step>", text)

    def test_only_a_whole_run_id_is_a_run(self):
        from aipb import plan_run_marks
        self.assertTrue(plan_run_marks.is_run(RUN))
        for bad in (RUN + "-x", "xrun-0123456789ab", "run-", "run-zz12", "delivery"):
            self.assertFalse(plan_run_marks.is_run(bad), bad)

    def test_a_step_another_performer_holds_is_refused_with_its_holder(self):
        self.server.detail = detail(marks=("run", "wait"), who=("builder, devops", "ai-most"), by=("devops", ""))
        rc, _, err = pb("done", RUN, "1", "--proof", "x")
        self.assertEqual(rc, 1)
        self.assertIn("held by devops", err)
        self.assertEqual(self.server.marks(), [])

    def test_an_answer_that_repeats_a_mark_says_so(self):
        self.server.mark = ("ok", {"run": RUN, "seq": 1, "event": {}, "dup": True, "fold": {"marks": {"1": "run", "2": "wait"}, "status": "running"}})
        rc, out, _ = pb("start", RUN, "1")
        self.assertEqual(rc, 0)
        self.assertIn("already marked", out)

    def test_an_answer_with_no_fold_is_not_trusted(self):
        self.server.mark = ("ok", {"run": RUN, "event": {}})
        rc, _, err = pb("start", RUN, "1")
        self.assertEqual(rc, 1)
        self.assertIn("not understood", err)

    def test_start_prints_the_first_check_of_a_step_that_has_a_require(self):
        self.server.detail = detail(marks=("wait", "wait"), requires=("host-b is up", ""))
        rc, out, err = pb("start", RUN, "1")
        self.assertEqual((rc, err), (0, ""))
        self.assertIn("first check (require): host-b is up", out)
        self.assertIn('the tool does not check it; if it does not hold: aipb playbook wait %s 1 --why "require: …"' % RUN, out)
        self.assertNotIn("— not met:", out)
        self.assertIn("the step stays waiting; repeat aipb playbook start %s 1 when the condition holds" % RUN, out)

    def test_wait_sends_the_mark_and_prints_the_condition(self):
        self.server.detail = detail(marks=("run", "wait"), by=("builder", ""), requires=("host-b is up", ""))
        rc, out, err = pb("wait", RUN, "1", "--why", "require: host-b is up — not yet")
        self.assertEqual((rc, err), (0, ""))
        (method, route, body), = self.server.marks()
        self.assertEqual((method, body["ev"], body["step"], body["why"]), ("POST", "wait", "1", "require: host-b is up — not yet"))
        self.assertIn("host-b is up", out)
        self.assertIn("repeat aipb playbook start %s 1 when it holds" % RUN, out)

    def test_wait_needs_a_reason_before_the_plugin_is_asked(self):
        self.server.detail = detail(marks=("run", "wait"), requires=("host-b is up", ""))
        rc, _, err = pb("wait", RUN, "1")
        self.assertEqual(rc, 2)
        self.assertIn("say why", err)
        self.assertEqual(self.server.marks(), [])

    def test_wait_without_a_require_is_refused_locally(self):
        self.server.detail = detail(marks=("wait", "wait"), requires=("", ""))
        rc, _, err = pb("wait", RUN, "1", "--why", "not yet")
        self.assertEqual(rc, 1)
        self.assertIn("nothing to wait for", err)
        self.assertEqual(self.server.marks(), [])

    def test_wait_of_a_step_held_by_another_is_refused_with_its_holder(self):
        self.server.detail = detail(marks=("run",), who=("builder, devops",), by=("devops",), requires=("host-b is up",))
        rc, _, err = pb("wait", RUN, "1", "--why", "not yet")
        self.assertEqual(rc, 1)
        self.assertIn("only its holder", err)
        self.assertIn("devops", err)
        self.assertEqual(self.server.marks(), [])

    def test_show_prints_the_wait_reason(self):
        self.server.detail = detail(marks=("wait", "wait"), requires=("host-b is up", ""), whys=("require: not yet", ""))
        rc, out, err = pb("show", RUN)
        self.assertEqual((rc, err), (0, ""))
        self.assertIn("wait", out)
        self.assertIn("require: not yet", out)



    def test_draft_finish_posts_the_evidence_and_prints_the_refusal(self):
        import os
        self.server.detail = detail(phase="running")
        self.server.detail.update({"mode": "draft", "frame": {"must": ["the output names host-a 200"]}, "digest": DIGEST})
        rc, out, err = pb("draft", "finish", RUN, "--must", "1=printed host-a 200")
        self.assertEqual(rc, 0, err)
        calls = [c for c in self.server.calls if c[1] == "/api/v1/runs/%s/finish" % RUN]
        self.assertEqual(len(calls), 1)
        self.assertEqual(calls[0][0], "POST")
        self.assertEqual(calls[0][2]["evidence"], [{"must": "the output names host-a 200", "evidence": "printed host-a 200"}])
        self.assertIn("sid", calls[0][2])
        self.assertIn("finished", out)
        # a repeated finish of the same session says it was already finished
        self.server.finish = ("ok", {"run": RUN, "finished": True, "dup": True, "event": {"ev": "finish"}})
        rc, out, err = pb("draft", "finish", RUN, "--must", "1=printed host-a 200")
        self.assertEqual(rc, 0, err)
        self.assertIn("(already finished)", out)
        # a missing criterion is refused here, before the finish route is asked
        n = len([c for c in self.server.calls if c[1].endswith("/finish")])
        rc, _out, err = pb("draft", "finish", RUN)
        self.assertEqual(rc, 1)
        self.assertIn("no evidence", err)
        self.assertEqual(len([c for c in self.server.calls if c[1].endswith("/finish")]), n)
        # the plugin's refusal is printed as it said it
        self.server.finish = ("client", {"error": "the criterion «the output names host-a 200» has no evidence"})
        rc, _out, err = pb("draft", "finish", RUN, "--must", "1=printed host-a 200")
        self.assertEqual(rc, 1)
        self.assertIn("the criterion «the output names host-a 200» has no evidence", err)
        # a run that is not a draft is refused before the route
        self.server.finish = None
        self.server.detail["mode"] = ""
        del self.server.detail["frame"]
        n = len(self.server.calls)
        rc, _out, err = pb("draft", "finish", RUN, "--must", "1=x")
        self.assertEqual(rc, 1)
        self.assertIn("not a draft", err)
        self.assertEqual([c for c in self.server.calls[n:] if c[1].endswith("/finish")], [])
        _ = os

    def test_draft_export_reads_the_version_and_revisions_and_show_reads_the_finish(self):
        import os
        import tempfile
        rev = {"num": "0100-check", "who": "builder", "say": "Check", "do": "do `probe -s`",
               "done": "`probe -s` returns 0", "if_not": {"kind": "stop", "n": 0, "text": "", "run": ""}}
        concept = ("# Playbook: probe\nGoal: check\nMode: draft\nAuthor: builder\nPerformers: builder\n"
                   "Allow probe: probe -s\nMust: the output names host-a 200\nAttempts: 5\n\n```playbook\n"
                   "step 0100-check\n  who:     builder\n  do      `probe -s`\n  ensure  `probe -s` returns 0\n"
                   "  else    stop\n```\n")
        self.server.detail = detail(phase="running", marks=("wait",), who=("builder",), events=[
            {"ev": "revision", "step": "0100-check", "rev": 1, "text": rev, "fp": "x"}])
        self.server.detail.update({"mode": "draft", "playbook": "probe", "version": 1, "frame": {
            "must": ["the output names host-a 200"], "allow": {"probe": ["probe", "-s"]},
            "author": "builder", "performers": ["builder"]}})
        self.server.version_text = concept
        with tempfile.TemporaryDirectory() as tmp:
            outdir = os.path.join(tmp, "plugin-export")
            rc, _out, err = pb("draft", "export", RUN, outdir)
            self.assertEqual(rc, 0, err)
            with open(os.path.join(outdir, "playbook.md"), encoding="utf-8") as f:
                md = f.read()
            self.assertIn("step 0100-check", md)
            self.assertIn("ensure `probe -s` returns 0; the output names host-a 200", md.replace("  ", " "))
            self.assertNotIn("Author:", md)
            self.assertEqual([c for c in self.server.calls if c[0] != "GET"], [])
            # a run that is not a draft is refused
            self.server.detail.pop("mode")
            self.server.detail.pop("frame")
            rc, _out, err = pb("draft", "export", RUN, os.path.join(tmp, "plugin-export-2"))
            self.assertEqual(rc, 1)
            self.assertIn("not a draft", err)
        # show reads the finish record of the current digest
        self.server.detail = detail(phase="finished", marks=("done",), who=("builder",), events=[
            {"ev": "finish", "by": "builder", "proof": "the output names host-a 200: printed host-a 200", "sha": DIGEST}])
        self.server.detail.update({"mode": "draft", "digest": DIGEST})
        rc, out, err = pb("show", RUN)
        self.assertEqual(rc, 0, err)
        self.assertIn("draft finished by builder: the output names host-a 200: printed host-a 200", out)

    def test_draft_export_uses_the_raw_concept_and_the_run_overrides(self):
        import os
        import tempfile
        rev = {"num": "0100-check", "who": "builder", "say": "Check", "do": "do `probe -s`",
               "done": "`probe -s` returns 0", "if_not": {"kind": "stop", "n": 0, "text": "", "run": ""}}
        concept = ("# Playbook: probe\nGoal: check ${HOST} of ${PLAN} ${TAG}\nMode: draft\nAuthor: builder\nPerformers: builder\n"
                   "Allow probe: probe -s\nMust: the output names host-a 200\nAttempts: 5\n\n```playbook\n"
                   "step 0100-check\n  who:     builder\n  do      `probe -s`\n  ensure  `probe -s` returns 0\n"
                   "  else    stop\n```\n")
        self.server.detail = detail(phase="running", marks=("wait",), who=("builder",), events=[
            {"ev": "revision", "step": "0100-check", "rev": 1, "text": rev, "fp": "x"}])
        self.server.detail.update({"mode": "draft", "playbook": "probe", "version": 1, "values": {"HOST": "host-b"},
                                   "frame": {"must": ["the output names host-a 200"], "allow": {"probe": ["probe", "-s"]},
                                             "author": "builder", "performers": ["builder"]}})
        self.server.version_text = concept.replace("${HOST}", "host-a").replace("${TAG}", "v1")
        self.server.version_files = {"concept": concept, "values": "HOST=host-a\nTAG=v1\n"}
        with tempfile.TemporaryDirectory() as tmp:
            outdir = os.path.join(tmp, "plugin-valued")
            rc, _out, err = pb("draft", "export", RUN, outdir)
            self.assertEqual(rc, 0, err)
            with open(os.path.join(outdir, "playbook.md"), encoding="utf-8") as f:
                md = f.read()
            with open(os.path.join(outdir, "values.env"), encoding="utf-8") as f:
                vals = f.read()
            self.assertIn("Goal: check ${HOST} of ${PLAN} ${TAG}", md)
            self.assertIn('HOST="host-b"', vals)
            self.assertIn('TAG="v1"', vals)
            self.assertNotIn('HOST="host-a"', vals)
            self.assertNotIn("PLAN", vals)
            self.assertEqual(pb("new", "plugin-valued-export", "--concept", os.path.join(outdir, "playbook.md"),
                                "--values", os.path.join(outdir, "values.env"))[0], 0)
            rc, _out, err = pb("check", "plugin-valued-export")
            self.assertEqual(rc, 0, err)
            inline = os.path.join(tmp, "plugin-valued-inline")
            rc, _out, err = pb("draft", "export", RUN, inline, "--inline-values")
            self.assertEqual(rc, 0, err)
            with open(os.path.join(inline, "playbook.md"), encoding="utf-8") as f:
                md2 = f.read()
            self.assertIn("Goal: check host-b of probe v1", md2)
            self.assertFalse(os.path.exists(os.path.join(inline, "values.env")))
            # a secret value the server masks is refused, naming it, and nothing is written
            self.server.detail["values"] = {"HOST": "host-b", "API_TOKEN": "(secret)"}
            self.server.version_files["concept"] = concept.replace("check ${HOST}", "check ${HOST} ${API_TOKEN}")
            secret_out = os.path.join(tmp, "plugin-secret")
            for args in ((), ("--inline-values",)):
                rc, _out, err = pb("draft", "export", RUN, secret_out, *args)
                self.assertEqual(rc, 1, args)
                self.assertIn("the value of secret API_TOKEN is masked by the server: a draft export cannot write it", err)
                self.assertFalse(os.path.exists(os.path.join(secret_out, "playbook.md")))
            # a secret default of the version's values with no run override is refused too, not written in clear
            self.server.detail["values"] = {"HOST": "host-b"}
            self.server.version_files["values"] = "HOST=host-a\nTAG=v1\nAPI_TOKEN=abc\n"
            secret_default = os.path.join(tmp, "plugin-secret-default")
            for args in ((), ("--inline-values",)):
                rc, _out, err = pb("draft", "export", RUN, secret_default, *args)
                self.assertEqual(rc, 1, args)
                self.assertIn("the value of secret API_TOKEN is not exported: a draft export cannot write a secret value", err)
                self.assertIn("keep the placeholder ${API_TOKEN}", err)
                self.assertFalse(os.path.exists(os.path.join(secret_default, "playbook.md")))
            self.assertEqual([c for c in self.server.calls if c[0] != "GET"], [])

    def test_draft_export_with_includes_uses_defaults_and_refuses_missing_or_secret(self):
        import os
        import tempfile
        rev = {"num": "0100-check", "who": "builder", "say": "Check", "do": "do `probe -s`",
               "done": "`probe -s` returns 0", "if_not": {"kind": "stop", "n": 0, "text": "", "run": ""}}
        concept = ("# Playbook: probe\nGoal: check ${HOST} of ${PLAN}\nMode: draft\nAuthor: builder\nPerformers: builder\n"
                   "Allow probe: probe -s\nMust: the output names host-a 200\nAttempts: 5\n\n# include: parts/x.md\n")
        include = ("```playbook\nstep 0100-check\n  who:     builder\n  say:     Check ${EXTRA}\n"
                   "  do      `probe -s`\n  ensure  `probe -s` returns 0\n  else    stop\n```\n")
        self.server.detail = detail(phase="running", marks=("wait",), who=("builder",), events=[
            {"ev": "revision", "step": "0100-check", "rev": 1, "text": rev, "fp": "x"}])
        self.server.detail.update({"mode": "draft", "playbook": "probe", "version": 1, "values": {"HOST": "host-b"},
                                   "frame": {"must": ["the output names host-a 200"], "allow": {"probe": ["probe", "-s"]},
                                             "author": "builder", "performers": ["builder"]}})
        self.server.version_files = {"concept": concept, "values": "HOST=host-a\nEXTRA=extra\n",
                                     "include:parts/x.md": include}
        with tempfile.TemporaryDirectory() as tmp:
            outdir = os.path.join(tmp, "plugin-includes")
            rc, _out, err = pb("draft", "export", RUN, outdir)
            self.assertEqual(rc, 0, err)
            with open(os.path.join(outdir, "playbook.md"), encoding="utf-8") as f:
                md = f.read()
            self.assertIn("Goal: check host-b of probe", md)
            self.assertNotIn("${", md)
            self.assertIn("step 0100-check", md)
            self.assertEqual(pb("new", "plugin-includes-export", "--concept", os.path.join(outdir, "playbook.md"),
                                "--values", os.path.join(outdir, "values.env"))[0], 0)
            rc, _out, err = pb("check", "plugin-includes-export")
            self.assertEqual(rc, 0, err)
            # a value missing for a placeholder in the include is refused naming the placeholder
            self.server.version_files["values"] = "HOST=host-a\n"
            rc, _out, err = pb("draft", "export", RUN, os.path.join(tmp, "plugin-includes-missing"))
            self.assertEqual(rc, 1)
            self.assertIn("the export does not pass check: unexpanded ${EXTRA} — no such value", err)
            self.assertFalse(os.path.exists(os.path.join(tmp, "plugin-includes-missing", "playbook.md")))
            # a secret default needed by the include is refused too, suggesting the placeholder
            self.server.version_files["values"] = "HOST=host-a\nEXTRA=extra\nAPI_TOKEN=abc\n"
            self.server.version_files["include:parts/x.md"] = include.replace("Check ${EXTRA}", "Check ${EXTRA} ${API_TOKEN}")
            rc, _out, err = pb("draft", "export", RUN, os.path.join(tmp, "plugin-includes-secret"))
            self.assertEqual(rc, 1)
            self.assertIn("the value of secret API_TOKEN is not exported: a draft export cannot write a secret value", err)
            self.assertIn("keep the placeholder ${API_TOKEN}", err)
            self.assertFalse(os.path.exists(os.path.join(tmp, "plugin-includes-secret", "playbook.md")))
            # a failed file read is reported naming the file key
            self.server.version_files["values"] = "HOST=host-a\nEXTRA=extra\n"
            self.server.version_files["include:parts/x.md"] = include
            for key in ("concept", "values", "include:parts/x.md"):
                self.server.version_file_fail = key
                rc, _out, err = pb("draft", "export", RUN, os.path.join(tmp, "plugin-file-fail"))
                self.assertEqual(rc, 1, key)
                self.assertIn("file %s of version 1 of probe:" % key, err)
                self.assertIn("the file is missing", err)
                self.assertFalse(os.path.exists(os.path.join(tmp, "plugin-file-fail", "playbook.md")))
            self.server.version_file_fail = ""
            self.server.version_file_bad = "concept"
            rc, _out, err = pb("draft", "export", RUN, os.path.join(tmp, "plugin-file-bad"))
            self.assertEqual(rc, 1)
            self.assertIn("file concept of version 1 of probe: the server's answer is not understood", err)
            self.server.version_file_bad = ""
            self.assertEqual([c for c in self.server.calls if c[0] != "GET"], [])

class Skip(PlanWorld):
    """`skip <run-id> <step> --why "…"` of a plugin run sends the mark; a short ordinary step may be done or failed as its first mark;
    a Confirm step or a condition takes no first mark (D58)."""

    def setUp(self):
        super().setUp()
        self.server = Server()
        for p in (mock.patch.object(bridge, "api", self.server), mock.patch.object(bridge, "sender", lambda cfg: "builder")):
            p.start()
            self.addCleanup(p.stop)
        self.as_("builder")

    def test_skip_sends_the_mark_and_prints_the_next_step(self):
        self.server.detail = detail(marks=("wait", "wait"), who=("builder", "ai-most"))
        rc, out, err = pb("skip", RUN, "1", "--why", "the host is already on the pin")
        self.assertEqual((rc, err), (0, ""))
        (method, route, body), = self.server.marks()
        self.assertEqual((method, body["ev"], body["step"], body["why"]), ("POST", "skip", "1", "the host is already on the pin"))
        self.assertIn("skipped", out)
        self.assertIn("step 2", out)

    def test_skip_needs_a_reason_before_the_plugin_is_asked(self):
        rc, _, err = pb("skip", RUN, "1")
        self.assertEqual(rc, 2)
        self.assertIn("say why", err)
        self.assertEqual(self.server.marks(), [])

    def test_done_as_the_first_mark_of_a_short_step_is_sent(self):
        self.server.detail = detail(marks=("wait", "wait"), who=("builder", "ai-most"))
        rc, out, err = pb("done", RUN, "1", "--proof", "ok")
        self.assertEqual((rc, err), (0, ""))
        (method, route, body), = self.server.marks()
        self.assertEqual((body["ev"], body["step"], body["proof"]), ("done", "1", "ok"))
        self.assertIn("done", out)

    def test_fail_as_the_first_mark_is_sent(self):
        self.server.detail = detail(marks=("wait", "wait"), who=("builder", "ai-most"))
        rc, _, err = pb("fail", RUN, "1", "--why", "red")
        self.assertEqual((rc, err), (0, ""))
        (method, route, body), = self.server.marks()
        self.assertEqual((body["ev"], body["step"], body["why"]), ("fail", "1", "red"))

    def test_first_mark_of_a_confirm_step_is_refused_locally(self):
        self.server.detail = detail(marks=("wait",), who=("builder",), confirm=("yes",))
        for argv in (["done", RUN, "1", "--proof", "x"], ["fail", RUN, "1", "--why", "x"]):
            rc, _, err = pb(*argv)
            self.assertEqual(rc, 1)
            self.assertIn("is a Confirm step", err)
        self.assertEqual(self.server.marks(), [])


class Pause(PlanWorld):
    """`aipb playbook pause <run-id> <step> --why "<…>" --for <30m|1h>`: the actor's bot holds the reminders of a step for a while,
    through `POST /api/v1/runs/{run}/pause`; the checks come before any HTTP call."""

    def setUp(self):
        super().setUp()
        self.calls = []
        self.answer = ("ok", {"run": RUN, "step": "1", "paused_until": 1700000000, "for": "30m", "by": "builder", "why": "a clean turn"})

        def api(cfg, method, route, body=None, timeout=20, grace=10):
            self.calls.append((method, route, json.loads(body) if body else None, timeout))
            return bridge.ApiResult(self.answer[0], json.dumps(self.answer[1]))

        for p in (mock.patch.object(bridge, "api", api),):
            p.start()
            self.addCleanup(p.stop)
        self.as_("builder")

    def test_pause_sends_the_step_the_reason_and_the_duration(self):
        rc, out, err = pb("pause", RUN, "1", "--why", "a clean turn", "--for", "30m")
        self.assertEqual((rc, err), (0, ""))
        self.assertEqual(self.calls, [("POST", "/api/v1/runs/%s/pause" % RUN, {"step": "1", "why": "a clean turn", "for": "30m"}, 30)])
        self.assertIn("reminders of step 1 of run %s are paused for 30m — on the server" % RUN, out)

    def test_the_servers_refusal_is_printed_as_not_paused(self):
        self.answer = ("client", {"error": "step 1 is alice-builder's: the account that is its actor marks it"})
        rc, out, err = pb("pause", RUN, "1", "--why", "a clean turn", "--for", "30m")
        self.assertEqual(rc, 1)
        self.assertIn("not paused — the server refused: step 1 is alice-builder's", err)
        self.assertNotIn("are paused", out)

    def test_pause_of_a_local_playbook_is_refused_with_no_http(self):
        for argv in (("pause", "delivery", "1", "--why", "x", "--for", "30m"), ("pause", "delivery")):
            rc, _, err = pb(*argv)
            self.assertEqual(rc, 2, argv)
            self.assertIn("pause is for a run the plugin keeps: a local playbook has no reminders", err)
        self.assertEqual(self.calls, [])

    def test_bad_for_why_and_arguments_are_refused_with_no_http(self):
        for bad in ("0m", "59s", "5h", "1d", "abc", "241m", "", " 30m"):
            rc, _, err = pb("pause", RUN, "1", "--why", "x", "--for", bad)
            self.assertEqual(rc, 2, bad)
            self.assertIn('usage: aipb playbook pause <run-id> <step> --why "<…>" --for <30m|1h> (from 1m to 4h)', err)
        for why in ("", "   ", "x" * 201, "a\nb", "a\tb"):
            rc, _, err = pb("pause", RUN, "1", "--why", why, "--for", "30m")
            self.assertEqual(rc, 2, why)
            self.assertIn("--why is one line of 1 to 200 characters", err)
        for argv in (("pause", RUN, "1"), ("pause", RUN), ("pause",), ("pause", RUN, "1", "--why", "x", "--for", "30m", "--more")):
            rc, _, err = pb(*argv)
            self.assertEqual(rc, 2, argv)
            self.assertTrue(err, argv)
        self.assertEqual(self.calls, [])

    def test_help_and_usage_name_the_command(self):
        rc, out, _ = pb("pause", "--help")
        self.assertEqual(rc, 0)
        self.assertIn("aipb playbook pause <run-id> <step>", out)
        rc, out, _ = pb()
        self.assertEqual(rc, 2)
        self.assertIn("aipb playbook pause <run-id> <step>", out)
        rc, _, err = pb("pause")
        self.assertEqual(rc, 2)
        self.assertIn('usage: aipb playbook pause <run-id> <step> --why "<…>" --for <30m|1h>', err)
        self.assertEqual(self.calls, [])


def proc(rc=0, record="", by="", stderr="", stdout=None):
    if stdout is None:
        data = {}
        if record:
            data["record"] = record
        if by:
            data["by"] = by
        stdout = json.dumps(data)
    return subprocess.CompletedProcess(["aimost", "confirm"], rc, stdout, stderr)


class ConfirmGoBase(PlanWorld):
    """The fake plugin, the mock chat bridge and the confirm replies shared by the Confirm go tests."""

    SERVER = Server

    def setUp(self):
        super().setUp()
        self.server = self.SERVER()
        self.post_calls = []
        self.confirm_calls = []
        self.log = []
        self.bridge_on = True
        self.post_rc = 0
        for p in (mock.patch.object(bridge, "api", self.server),
                  mock.patch.object(bridge, "sender", lambda cfg: "builder"),
                  mock.patch.object(bridge, "site_url", lambda cfg: ""),
                  mock.patch.object(bridge, "post", self.post),
                  mock.patch.object(plan_mod, "chat_bridge", lambda cfg: "/usr/bin/aimost" if self.bridge_on else "")):
            p.start()
            self.addCleanup(p.stop)
        self.as_("builder")

    def post(self, cfg, text, thread="", new_thread=False, timeout=30, plain=False, channel="", why=""):
        self.post_calls.append({"text": text, "thread": thread, "plain": plain})
        self.log.append(("post", text))
        return subprocess.CompletedProcess(["aimost", "post"], self.post_rc, "", "")

    def replies(self, *answers):
        todo = list(answers)

        def confirm(cfg, spec_json, to, thread, timeout=None, wait=3600):
            self.confirm_calls.append({"spec": json.loads(spec_json), "to": to, "thread": thread, "timeout": timeout,
                                       "wait": wait, "marks": len(self.server.marks()), "posts": len(self.post_calls)})
            self.log.append(("confirm", to))
            if not todo:
                raise AssertionError("confirm_person called when no card was expected")
            return todo.pop(0)
        p = mock.patch.object(bridge, "confirm_person", confirm)
        p.start()
        self.addCleanup(p.stop)
        return confirm

    def one(self, **kw):
        base = dict(confirm=(True,), who=("builder",), marks=("wait",), by=("",), thread="root1",
                    says=("Roll the release",), dos=("roll host-a",), ensures=("`check` exits 0",),
                    elses=({"kind": "fix", "n": 2, "text": "", "run": ""},))
        base.update(kw)
        return detail(**base)


class ConfirmGo(ConfirmGoBase):
    """`aipb playbook start <run-id> <step>` of a Confirm step asks the person's go as an edge card in the run's thread
    (after the whole text of the step) and sends the go mark with its press record before the start mark."""

    def test_start_asks_the_go_card_posts_the_step_and_marks_go_then_start(self):
        self.server.detail = self.one()
        self.replies((proc(record="rec1", by="alice"), "alice"))
        rc, out, err = pb("start", RUN, "1")
        self.assertEqual((rc, err), (0, ""))
        self.assertIn("aipb playbook: the go of step 1 «Roll the release» given by @alice.", out)
        self.assertIn("step 1 «Roll the release» started", out)
        self.assertEqual(len(self.post_calls), 1)
        post = self.post_calls[0]
        self.assertEqual((post["thread"], post["plain"]), ("root1", True))
        self.assertIn("playbook probe — the steps in full, as written (1 of 1):", post["text"])
        self.assertIn("1 — builder", post["text"])
        self.assertIn("do: roll host-a", post["text"])
        self.assertIn("else: fix 2", post["text"])
        self.assertEqual([x[0] for x in self.log], ["post", "confirm"])
        self.assertEqual(len(self.confirm_calls), 1)
        call = self.confirm_calls[0]
        self.assertEqual((call["to"], call["thread"]), ("alice", "root1"))
        self.assertEqual(call["marks"], 0)  # no mark is sent before the press
        spec = call["spec"]
        self.assertEqual(spec["do"], "step 1: Roll the release of playbook probe — run %s, step 1" % RUN)
        self.assertTrue(spec["do"].endswith(" — run %s, step 1" % RUN), spec["do"])
        self.assertEqual(spec["steps"], ["Roll the release"])
        self.assertEqual(spec["commands"], ["mark run %s step 1 go" % RUN])
        self.assertIn("ttl", spec)
        marks = self.server.marks()
        self.assertEqual([m[2]["ev"] for m in marks], ["go", "start"])
        go = marks[0][2]
        self.assertEqual((go["step"], go["sid"], go["record"]), ("1", "edge:rec1", "rec1"))
        self.assertEqual(marks[1][2]["step"], "1")

    def test_the_go_card_title_names_the_step_by_its_code_and_its_say(self):
        self.server.detail = self.one()
        step = self.server.detail["steps"][0]
        step.update({"num": "0200-install", "say": "Install the plugin", "what": "0200-install: install"})
        self.replies((proc(record="rec1", by="alice"), "alice"))
        rc, out, err = pb("start", RUN, "0200-install")
        self.assertEqual((rc, err), (0, ""))
        spec = self.confirm_calls[0]["spec"]
        self.assertEqual(spec["do"], "step `0200-install` — Install the plugin of playbook probe — run %s, step 0200-install" % RUN)
        self.assertEqual(spec["commands"], ["mark run %s step 0200-install go" % RUN])

    def test_a_command_in_the_words_of_a_step_does_not_stop_the_go_card(self):
        import ai_most_confirm_rules
        self.server.detail = self.one(says=("Run `git -C repo log` && read it",))
        self.replies((proc(record="rec1", by="alice"), "alice"))
        rc, out, err = pb("start", RUN, "1")
        self.assertEqual((rc, err), (0, ""))
        spec = self.confirm_calls[0]["spec"]
        self.assertEqual(ai_most_confirm_rules.check(spec), [])
        self.assertNotIn("`", json.dumps([spec["do"], spec["why"], spec["steps"]]))
        self.assertIn("repo log", spec["steps"][0])

    def test_a_go_already_given_asks_no_card(self):
        self.server.detail = self.one(events=[{"ev": "go", "step": "1", "sha": DIGEST}])
        self.replies()
        rc, out, err = pb("start", RUN, "1")
        self.assertEqual((rc, err), (0, ""))
        self.assertEqual(self.confirm_calls, [])
        self.assertEqual(self.post_calls, [])
        self.assertEqual([m[2]["ev"] for m in self.server.marks()], ["start"])

    def test_a_go_given_to_another_step_of_the_group_asks_no_card(self):
        self.server.detail = self.one(marks=("wait", "wait"), who=("builder", "ai-most"), by=("", ""),
                                      confirm=(True, True), groups=("g", "g"), events=[{"ev": "go", "step": "2", "sha": DIGEST}])
        self.replies()
        rc, out, err = pb("start", RUN, "1")
        self.assertEqual((rc, err), (0, ""))
        self.assertEqual(self.confirm_calls, [])
        self.assertEqual([m[2]["ev"] for m in self.server.marks()], ["start"])

    def test_a_wrong_press_puts_a_new_card_and_marks_nothing_until_the_approver_presses(self):
        self.server.detail = self.one()
        self.replies((proc(record="recw", by="bob"), "bob"), (proc(record="rec1", by="alice"), "alice"))
        rc, out, err = pb("start", RUN, "1")
        self.assertEqual((rc, err), (0, ""))
        self.assertEqual(len(self.confirm_calls), 2)
        self.assertEqual([c["marks"] for c in self.confirm_calls], [0, 0])
        self.assertEqual([c["to"] for c in self.confirm_calls], ["alice", "alice"])
        self.assertEqual([p["plain"] for p in self.post_calls], [True, True])
        self.assertEqual([x[0] for x in self.log], ["post", "confirm", "post", "confirm"])
        wrong = self.post_calls[1]
        self.assertEqual(wrong["thread"], "root1")
        self.assertIn("playbook probe, step 1 «Roll the release»: the card was pressed by bob, but it is alice's", wrong["text"])
        self.assertIn("a new card for alice follows", wrong["text"])
        marks = self.server.marks()
        self.assertEqual([m[2]["ev"] for m in marks], ["go", "start"])
        self.assertEqual((marks[0][2]["sid"], marks[0][2]["record"]), ("edge:rec1", "rec1"))
        self.assertIn("given by @alice", out)

    def test_wrong_presses_run_out_and_mark_nothing(self):
        self.server.detail = self.one()
        bob = proc(record="recw", by="bob")
        self.replies((bob, "bob"), (bob, "bob"), (bob, "bob"), (bob, "bob"))
        rc, out, err = pb("start", RUN, "1")
        self.assertEqual(rc, 1)
        self.assertIn("step 1 needs the person's go: bob may not give it — the approvers: alice; nothing is marked", err)
        self.assertEqual(len(self.confirm_calls), 4)
        self.assertEqual(len(self.post_calls), 4)  # the full step, then a new card after each of the first three wrong presses
        self.assertEqual(self.server.marks(), [])

    def test_no_press_in_time_marks_nothing(self):
        self.server.detail = self.one()
        self.replies((proc(rc=2), None))
        rc, _, err = pb("start", RUN, "1")
        self.assertEqual(rc, 1)
        self.assertIn("the go of step 1 was not given in time — nothing is marked; run aipb playbook start %s 1 to ask again" % RUN, err)
        self.assertEqual(self.server.marks(), [])

    def test_a_no_marks_nothing(self):
        self.server.detail = self.one()
        self.replies((proc(rc=1), None))
        rc, _, err = pb("start", RUN, "1")
        self.assertEqual(rc, 1)
        self.assertIn("the person said no to the go of step 1 — nothing is marked", err)
        self.assertEqual(self.server.marks(), [])

    def test_a_failed_ask_names_why(self):
        self.server.detail = self.one()
        self.replies((proc(rc=3, stdout="", stderr="ai-most: card could not be sent\nboom"), None))
        rc, _, err = pb("start", RUN, "1")
        self.assertEqual(rc, 1)
        self.assertIn("ai-most could not ask the go of step 1: boom", err)
        self.assertEqual(self.server.marks(), [])

    def test_a_run_with_no_thread_asks_no_card_and_marks_nothing(self):
        self.server.detail = self.one(thread="")
        self.replies()
        rc, _, err = pb("start", RUN, "1")
        self.assertEqual(rc, 1)
        self.assertIn("cannot ask the go of step 1: run %s has no thread — the card is not sent, because the person must read what is agreed" % RUN, err)
        self.assertEqual((self.post_calls, self.confirm_calls, self.server.marks()), ([], [], []))

    def test_a_press_with_no_record_marks_nothing(self):
        self.server.detail = self.one()
        self.replies((proc(by="alice"), "alice"))
        rc, _, err = pb("start", RUN, "1")
        self.assertEqual(rc, 1)
        self.assertIn("ai-most gave no press record for the go of step 1 — nothing is marked", err)
        self.assertEqual(self.server.marks(), [])

    def test_a_failed_post_sends_no_card(self):
        self.server.detail = self.one()
        self.post_rc = 1
        self.replies()
        rc, _, err = pb("start", RUN, "1")
        self.assertEqual(rc, 1)
        self.assertIn("the step did not reach the thread: no card is sent, because the person must read what is agreed", err)
        self.assertEqual((self.confirm_calls, self.server.marks()), ([], []))

    def test_done_and_wait_of_a_confirm_step_ask_no_card(self):
        self.server.detail = self.one(marks=("run",), by=("builder",))
        self.replies()
        rc, _, err = pb("done", RUN, "1", "--proof", "ok")
        self.assertEqual((rc, err), (0, ""))
        self.assertEqual(self.confirm_calls, [])
        self.assertEqual([m[2]["ev"] for m in self.server.marks()], ["done"])
        self.server.calls.clear()
        self.server.detail = self.one(marks=("wait",), requires=("host-b is up",))
        rc, _, err = pb("wait", RUN, "1", "--why", "require: not yet")
        self.assertEqual((rc, err), (0, ""))
        self.assertEqual(self.confirm_calls, [])
        self.assertEqual([m[2]["ev"] for m in self.server.marks()], ["wait"])

    def test_no_bridge_refuses_before_any_card(self):
        self.server.detail = self.one()
        self.bridge_on = False
        self.replies()
        rc, _, err = pb("start", RUN, "1")
        self.assertEqual(rc, 1)
        self.assertIn("step 1 needs the person's go at its start — the chat card cannot be asked here (no ai-most bridge)", err)
        self.assertEqual((self.post_calls, self.confirm_calls, self.server.marks()), ([], [], []))

    def test_no_approvers_refuses_before_any_card(self):
        self.server.detail = self.one()
        self.server.approvers = []
        self.server.agreement_approvers = []
        self.replies()
        rc, _, err = pb("start", RUN, "1")
        self.assertEqual(rc, 1)
        self.assertIn("nobody may press the go card of probe: the playbook names no approvers", err)
        self.assertEqual((self.post_calls, self.confirm_calls, self.server.marks()), ([], [], []))

    def test_approvers_fall_back_to_the_agreement(self):
        self.server.detail = self.one()
        self.server.approvers = []
        self.server.agreement_approvers = ["carol"]
        self.replies((proc(record="rec1", by="carol"), "carol"))
        rc, out, err = pb("start", RUN, "1")
        self.assertEqual((rc, err), (0, ""))
        self.assertEqual(self.confirm_calls[0]["to"], "carol")
        self.assertIn("given by @carol", out)

    def test_the_plugins_refusal_of_the_go_mark_stops_before_the_start(self):
        self.server.detail = self.one()
        self.server.mark = ("client", {"error": "the go was refused"})
        self.replies((proc(record="rec1", by="alice"), "alice"))
        rc, _, err = pb("start", RUN, "1")
        self.assertEqual(rc, 1)
        self.assertIn("the plugin refuses: the go was refused", err)
        self.assertEqual([m[2]["ev"] for m in self.server.marks()], ["go"])

    def test_go_given_mirrors_the_plugins_rule(self):
        step = {"num": "1", "group": ""}
        d = {"digest": "d", "steps": [step, {"num": "2", "group": ""}], "events": []}
        self.assertFalse(plan_run_marks.go_given(d, step))
        d["events"] = [{"ev": "go", "step": "1", "sha": "d"}]
        self.assertTrue(plan_run_marks.go_given(d, step))
        d["events"] = [{"ev": "go", "step": "1", "sha": "other"}]
        self.assertFalse(plan_run_marks.go_given(d, step))
        for ev in ("start", "take"):
            d["events"] = [{"ev": "go", "step": "1", "sha": "d"}, {"ev": ev, "step": "1", "sha": "d"}]
            self.assertFalse(plan_run_marks.go_given(d, step), ev)
        member = {"num": "1", "group": "g"}
        g = {"digest": "d", "steps": [member, {"num": "2", "group": "g"}], "events": [{"ev": "go", "step": "2", "sha": "d"}]}
        self.assertTrue(plan_run_marks.go_given(g, member))
        g["events"].append({"ev": "start", "step": "1", "sha": "d"})
        self.assertTrue(plan_run_marks.go_given(g, member))  # a start of a member does not take the group's go back
        g["events"].append({"ev": "take", "step": "2", "sha": "d"})
        self.assertFalse(plan_run_marks.go_given(g, member))  # a take does
        # a draft go counts only for the current revision (rev and fp)
        dr = {"digest": "d", "mode": "draft", "steps": [member],
              "events": [{"ev": "revision", "step": "1", "rev": 1, "fp": "f1"},
                         {"ev": "go", "step": "1", "sha": "d", "rev": 1, "fp": "f1"}]}
        self.assertTrue(plan_run_marks.go_given(dr, member))
        dr["events"].append({"ev": "revision", "step": "1", "rev": 2, "fp": "f2"})
        self.assertFalse(plan_run_marks.go_given(dr, member))


class DraftServer(Server):
    """The plugin's draft routes for the CLI test: a revision moves the current revision, a go binds to the current
    revision, and a start with changed text is checked against the candidate revision (never against an old go)."""

    def __init__(self):
        super().__init__()
        self.rev = 0
        self.fp = ""
        self.current = {}
        self.events = []
        self.mark_state = "wait"
        self.by = ""
        self.refuse_start_once = ""

    @staticmethod
    def canon(text):
        return json.dumps({k: v for k, v in text.items() if k != "line"}, sort_keys=True)

    def add_revision(self, step, text):
        self.rev += 1
        self.fp = "fp-%d" % self.rev
        self.current = dict(text)
        self.events.append({"ev": "revision", "step": step, "rev": self.rev, "fp": self.fp, "text": text, "sha": DIGEST})

    def _sync(self):
        d = detail(marks=(self.mark_state,), who=("builder",), by=(self.by,), thread="root1", digest=DIGEST, events=[])
        d.update({"mode": "draft", "frame": {"author": "builder", "performers": ["builder"]}, "events": list(self.events)})
        if self.current:
            st = dict(self.current)
            st.update({"mark": self.mark_state, "by": self.by})
            d["steps"] = [st]
        self.detail = d

    def __call__(self, cfg, method, route, body=None, timeout=20, grace=10):
        self.calls.append((method, route, json.loads(body) if body else None))
        if method == "GET" and route == "/api/v1/runs/%s" % RUN:
            self._sync()
            return bridge.ApiResult("ok", json.dumps(self.detail))
        if method == "POST" and route == "/api/v1/runs/%s/revision" % RUN:
            data = json.loads(body)
            text = data.get("text")
            step = str(data.get("step"))
            if not isinstance(text, dict):
                return bridge.ApiResult("client", json.dumps({"error": "a revision carries its step text"}))
            changed = not self.current or self.canon(text) != self.canon(self.current)
            if changed:
                self.rev += 1
                self.fp = "fp-%d" % self.rev
                self.current = dict(text)
                self.events.append({"ev": "revision", "step": step, "rev": self.rev, "fp": self.fp, "text": text, "sha": DIGEST})
            self._sync()
            return bridge.ApiResult("ok", json.dumps({"run": RUN, "step": step, "rev": self.rev, "fp": self.fp, "recorded": changed}))
        if method == "POST" and route == "/api/v1/runs/%s/marks" % RUN:
            ev = json.loads(body)
            step = str(ev.get("step"))
            if ev.get("ev") == "go":
                self.events.append({"ev": "go", "step": step, "sha": DIGEST, "rev": self.rev, "fp": self.fp,
                                    "record": ev.get("record", ""), "sid": ev.get("sid", "")})
                self._sync()
                return bridge.ApiResult("ok", json.dumps({"run": RUN, "seq": len(self.events), "event": {"ev": "go", "step": step},
                                                          "dup": False, "fold": {"marks": {step: self.mark_state}, "status": "running"}}))
            if ev.get("ev") == "start":
                text = ev.get("text")
                changed = isinstance(text, dict) and self.canon(text) != self.canon(self.current)
                cr = self.rev + 1 if changed else self.rev
                cfp = "fp-%d" % cr if changed else self.fp
                given = False
                for e in self.events:
                    if e.get("step") != step or e.get("sha") != DIGEST or e.get("ev") == "revision":
                        continue
                    if e.get("rev") != cr or (e.get("fp") or "") != cfp:
                        continue
                    if e.get("ev") == "go":
                        given = True
                    elif e.get("ev") in ("take", "start"):
                        given = False
                if not given:
                    return bridge.ApiResult("client", json.dumps({"error": "step %s needs the person's go at its start" % step}))
                if self.refuse_start_once:
                    msg = self.refuse_start_once
                    self.refuse_start_once = ""
                    return bridge.ApiResult("client", json.dumps({"error": msg}))
                if changed:
                    self.rev = cr
                    self.fp = cfp
                    self.current = dict(text)
                    self.events.append({"ev": "revision", "step": step, "rev": self.rev, "fp": self.fp, "text": text, "sha": DIGEST})
                self.events.append({"ev": "start", "step": step, "sha": DIGEST, "rev": self.rev, "fp": self.fp, "sid": ev.get("sid", "")})
                self.mark_state = "run"
                self.by = "builder"
                self._sync()
                return bridge.ApiResult("ok", json.dumps({"run": RUN, "seq": len(self.events),
                                                          "event": {"ev": "start", "step": step, "rev": self.rev, "fp": self.fp},
                                                          "dup": False, "fold": {"marks": {step: "run"}, "status": "running"}}))
            return bridge.ApiResult("client", json.dumps({"error": "unexpected mark"}))
        if method == "GET":
            m = re.fullmatch(r"/api/v1/playbooks/([^/]+)/versions/(\d+)", route)
            if m:
                return bridge.ApiResult("ok", json.dumps({"n": int(m.group(2)), "approvers": self.approvers, "playbook": m.group(1)}))
            m = re.fullmatch(r"/api/v1/playbooks/([^/]+)/agreement", route)
            if m:
                return bridge.ApiResult("ok", json.dumps({"playbook": m.group(1), "approvers": self.agreement_approvers}))
        return bridge.ApiResult("client", json.dumps({"error": "not found"}))


def draft_confirm_concept(step_text):
    return """# Playbook: probe
Goal: check the host
Mode: draft
Author: builder
Performers: builder
Allow probe: bin/dedic-ssh 19511041 hostname -s
Must: host answers 200
Attempts: 5

## Proposal
**Why.** a
**What changes.** b
**What does not change.** c
**Risks.** d
**Rollback.** e

```playbook
%s
```
""" % step_text


DRAFT_CONFIRM_STEP = """step 0100-check confirm
  who:     builder
  say:     Check the host
  do      `bin/dedic-ssh 19511041 hostname -s`
  ensure  `bin/dedic-ssh 19511041 hostname -s` returns host-a
  else    stop"""


class DraftConfirmGo(ConfirmGoBase):
    SERVER = DraftServer

    def prepare_draft(self, old_go=False):
        from aipb import plan_format, plan_store
        old_text = draft_confirm_concept(DRAFT_CONFIRM_STEP)
        new_text = draft_confirm_concept(DRAFT_CONFIRM_STEP.replace("returns host-a", "returns host-a 1"))
        old_plan, errs = plan_format.parse(old_text)
        self.assertEqual(errs, [])
        old_step = old_plan["steps"][0]
        plan_store.write("probe", new_text)
        self.server.add_revision("0100-check", old_step)
        if old_go:
            self.server.events.append({"ev": "go", "step": "0100-check", "sha": DIGEST,
                                       "rev": 1, "fp": self.server.fp})

    def test_a_fresh_go_of_the_changed_confirm_revision_starts_through_the_cli(self):
        self.prepare_draft()
        self.replies((proc(record="rec1", by="alice"), "alice"))
        rc, out, err = pb("start", RUN, "0100-check")
        self.assertEqual((rc, err), (0, ""))
        self.assertIn("started", out)
        self.assertIn("revision 2", out)
        self.assertEqual(len(self.confirm_calls), 1)
        revisions = [c for c in self.server.calls if c[1].endswith("/revision")]
        self.assertEqual(len(revisions), 1)
        self.assertTrue(revisions[0][2]["text"]["done"].endswith("returns host-a 1"))
        self.assertEqual([m[2]["ev"] for m in self.server.marks()], ["go", "start"])
        self.assertEqual(self.server.marks()[0][2]["record"], "rec1")
        gos = [e for e in self.server.events if e["ev"] == "go"]
        starts = [e for e in self.server.events if e["ev"] == "start"]
        self.assertEqual((gos[-1]["rev"], starts[-1]["rev"]), (2, 2))
        self.assertIn("text", self.server.marks()[1][2])

    def test_a_declined_go_keeps_the_candidate_revision_with_no_go_or_start(self):
        self.prepare_draft()
        self.replies((proc(rc=2), None))
        rc, out, err = pb("start", RUN, "0100-check")
        self.assertEqual(rc, 1)
        self.assertIn("not given in time", err)
        self.assertEqual(len(self.confirm_calls), 1)
        self.assertEqual(self.server.marks(), [])
        self.assertEqual(self.server.rev, 2)
        self.assertEqual([e["rev"] for e in self.server.events if e["ev"] == "revision"], [1, 2])
        self.assertTrue(self.server.current["done"].endswith("returns host-a 1"))
        self.assertFalse(any(e["ev"] in ("go", "start") for e in self.server.events))

    def test_a_start_refused_by_the_guard_keeps_the_go_for_a_later_start(self):
        self.prepare_draft()
        self.server.refuse_start_once = "step 0100-check is before its window"
        self.replies((proc(record="rec3", by="alice"), "alice"))
        rc, out, err = pb("start", RUN, "0100-check")
        self.assertEqual(rc, 1)
        self.assertIn("before its window", err)
        self.assertEqual(len(self.confirm_calls), 1)
        self.assertEqual([m[2]["ev"] for m in self.server.marks()], ["go", "start"])  # the start was refused
        self.assertEqual(self.server.rev, 2)
        self.assertFalse(any(e["ev"] == "start" for e in self.server.events))
        rc, out, err = pb("start", RUN, "0100-check")
        self.assertEqual((rc, err), (0, ""))
        self.assertIn("started", out)
        self.assertEqual(len(self.confirm_calls), 1)  # the go of the unchanged revision is used without a new card
        self.assertEqual([m[2]["ev"] for m in self.server.marks()], ["go", "start", "start"])
        gos = [e for e in self.server.events if e["ev"] == "go"]
        starts = [e for e in self.server.events if e["ev"] == "start"]
        self.assertEqual((len(gos), gos[0]["rev"], len(starts), starts[0]["rev"]), (1, 2, 1, 2))

    def test_an_old_go_does_not_start_the_changed_confirm_revision_and_asks_again(self):
        self.prepare_draft(old_go=True)
        self.replies((proc(rc=2), None), (proc(record="rec2", by="alice"), "alice"))
        rc, out, err = pb("start", RUN, "0100-check")
        self.assertEqual(rc, 1)
        self.assertIn("not given in time", err)
        self.assertEqual(len(self.confirm_calls), 1)  # the rev 1 go did not count: a new card was asked
        self.assertEqual(self.server.marks(), [])
        self.assertFalse(any(e["ev"] == "start" for e in self.server.events))
        # the declined go still leaves the candidate revision 2 recorded, and the rev 1 go stays only on rev 1
        self.assertEqual(self.server.rev, 2)
        self.assertEqual([e["rev"] for e in self.server.events if e["ev"] == "revision"], [1, 2])
        self.assertEqual([(e["ev"], e["rev"]) for e in self.server.events if e["ev"] in ("go", "start")], [("go", 1)])
        rc, out, err = pb("start", RUN, "0100-check")
        self.assertEqual((rc, err), (0, ""))
        self.assertIn("started", out)
        self.assertEqual(len(self.confirm_calls), 2)  # still the changed revision: the card is asked again
        self.assertEqual([m[2]["ev"] for m in self.server.marks()], ["go", "start"])
        gos = [e for e in self.server.events if e["ev"] == "go"]
        starts = [e for e in self.server.events if e["ev"] == "start"]
        self.assertEqual((gos[-1]["rev"], starts[-1]["rev"]), (2, 2))

class VariantRunMarks(RunMarks):
    def _variant_detail(self):
        d = detail(marks=("wait", "wait"))
        d["mode"] = "flexible"
        d["steps"][0].update({"variants": ["fresh", "repair"], "attempt": 1, "variant": "repair"})
        d["current_variant"] = "repair"
        d["current_attempt"] = 1
        return d

    def test_a_choose_mark_and_a_variant_start_name_their_variant_and_attempt(self):
        self.server.detail = self._variant_detail()
        self.server.mark = ("ok", {"run": RUN, "seq": 3, "event": {"ev": "variant", "step": "1", "value": "fresh"},
                                   "fold": {"marks": {"1": "wait", "2": "wait"}, "status": "running"}})
        rc, out, err = pb("choose", RUN, "1", "fresh", "--why", "first")
        self.assertEqual((rc, err), (0, ""))
        body = self.server.marks()[0][2]
        self.assertEqual((body["ev"], body["value"], body["why"]), ("variant", "fresh", "first"))
        self.assertIn("chose variant fresh", out)
        self.server.mark = ("ok", {"run": RUN, "seq": 4, "event": {"ev": "start", "step": "1", "value": "repair"},
                                   "attempt": 2, "fold": {"marks": {"1": "run", "2": "wait"}, "status": "running"}})
        rc, out, err = pb("start", RUN, "1", "--variant", "repair", "--why", "go")
        self.assertEqual((rc, err), (0, ""))
        body = self.server.marks()[1][2]
        self.assertEqual((body["ev"], body["value"], body["why"]), ("start", "repair", "go"))
        self.assertIn("attempt 2", out)
        self.server.mark = ("ok", {"run": RUN, "seq": 5, "event": {"ev": "done", "step": "1"},
                                   "fold": {"marks": {"1": "done", "2": "wait"}, "status": "running"}})
        rc, out, err = pb("done", RUN, "1", "--attempt", "2", "--variant", "repair", "--proof", "ok")
        self.assertEqual((rc, err), (0, ""))
        body = self.server.marks()[2][2]
        self.assertEqual((body["ev"], body["attempt"], body["value"], body["proof"]), ("done", 2, "repair", "ok"))

    def test_a_running_variant_step_refuses_a_choice_before_the_plugin_is_asked(self):
        d = self._variant_detail()
        d["steps"][0]["mark"] = "run"
        self.server.detail = d
        rc, _, err = pb("choose", RUN, "1", "fresh", "--why", "x")
        self.assertEqual(rc, 1)
        self.assertIn("the step is started: close it first", err)
        self.assertEqual(self.server.marks(), [])

    def test_show_names_the_mode_the_variants_and_the_chosen_variant(self):
        self.server.detail = self._variant_detail()
        rc, out, err = pb("show", RUN)
        self.assertEqual(rc, 0, err)
        self.assertIn("Mode: flexible — 2 variants in 1 steps", out)
        self.assertIn("variants: fresh, repair", out)
        self.assertIn("chosen: repair", out)
        self.assertIn("attempt 1", out)

    def test_show_names_a_pending_choice_without_an_attempt(self):
        d = self._variant_detail()
        d.pop("current_variant", None)
        d.pop("current_attempt", None)
        d["current_choice"] = "fresh"
        d["steps"][0].pop("variant", None)
        d["steps"][0].pop("attempt", None)
        d["steps"][0]["choice"] = "fresh"
        self.server.detail = d
        rc, out, err = pb("show", RUN)
        self.assertEqual(rc, 0, err)
        self.assertIn("choice: fresh (not started)", out)
        self.assertNotIn("chosen:", out)
        self.assertNotIn("attempt", out)

    def test_a_choose_in_rollback_names_the_rollback_and_choose_needs_a_why(self):
        d = self._variant_detail()
        d["steps"][0]["mark"] = "rollback"
        self.server.detail = d
        rc, _, err = pb("choose", RUN, "1", "fresh", "--why", "x")
        self.assertEqual(rc, 1)
        self.assertIn("rolling back", err)
        self.assertIn("--rolled-back", err)
        rc, _, err = pb("choose", RUN, "1", "fresh")
        self.assertEqual(rc, 2)
        self.assertIn("why is required", err)
        rc, _, err = pb("choose", RUN, "1", "fresh", "--why", "x", "--attempt", "1")
        self.assertEqual(rc, 2)
        rc, _, err = pb("choose", RUN, "1", "fresh", "--why", "x", "--variant", "other")
        self.assertEqual(rc, 2)
        self.assertIn("--variant", err)

    def test_a_plain_step_refuses_attempt_and_variant_flags(self):
        self.server.detail = detail(marks=("wait", "wait"))
        rc, _, err = pb("done", RUN, "1", "--attempt", "1", "--proof", "ok")
        self.assertEqual(rc, 1)
        self.assertIn("has no variants", err)
        rc, _, err = pb("start", RUN, "1", "--variant", "fresh", "--why", "x")
        self.assertEqual(rc, 1)
        self.assertIn("has no variants", err)
        rc, _, err = pb("start", RUN, "1", "--attempt", "1")
        self.assertEqual(rc, 2)
        self.assertIn("--attempt", err)

    def test_a_flag_without_a_value_at_the_end_is_a_usage_error(self):
        for args in (("start", RUN, "1", "--variant"),
                     ("start", RUN, "1", "--attempt"),
                     ("start", RUN, "1", "--why"),
                     ("choose", RUN, "1", "fresh", "--why"),
                     ("choose", RUN, "1", "fresh", "--attempt"),
                     ("choose", RUN, "1", "fresh", "--variant")):
            rc, _, err = pb(*args)
            self.assertEqual(rc, 2, (args, err))
            self.assertIn(args[-1], err)
            self.assertEqual(self.server.marks(), [])

    def test_a_value_equal_to_a_flag_name_is_a_value(self):
        self.server.detail = self._variant_detail()
        self.server.mark = ("ok", {"run": RUN, "seq": 3, "event": {"ev": "variant", "step": "1", "value": "fresh"},
                                   "fold": {"marks": {"1": "wait", "2": "wait"}, "status": "running"}})
        rc, _, err = pb("choose", RUN, "1", "fresh", "--why=--attempt")
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.server.marks()[0][2]["why"], "--attempt")
        rc, _, err = pb("start", RUN, "1", "--attempt")
        self.assertEqual(rc, 2, err)
        self.assertIn("--attempt needs a value", err)

    def test_two_flags_in_a_row_need_a_value(self):
        self.server.detail = self._variant_detail()
        for args, flag in ((("choose", RUN, "1", "fresh", "--why", "--proof"), "--why"),
                           (("start", RUN, "1", "--why", "--attempt"), "--why"),
                           (("done", RUN, "1", "--proof", "--why"), "--proof")):
            rc, _, err = pb(*args)
            self.assertEqual(rc, 2, (args, err))
            self.assertIn("%s needs a value" % flag, err)
            self.assertIn("use %s=<value> when the value starts with --" % flag, err)
        self.assertEqual(self.server.marks(), [])
