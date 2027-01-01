"""Marks of a run the plugin made and this machine has no playbook of (`aipb playbook start|done|fail|decide|take|stop|wait|skip <run-id> <step>`,
`show <run-id>`): a request of `new --run` makes the run on the plugin (plan_request), so there is no local journal to mark.

The plugin is the only authority. Here the run is read (GET /api/v1/runs/<id>), what a local command checks is checked on that
reading (the run is running, the step is the caller's, its mark takes this act — `plan_guard.state_refusal`, the table the plugin
applies too — and a proof or a reason is given), and the mark goes to the marks route as `plan_runs` sends one; the plugin judges it
again under its own rules, a refusal is printed as it said it, and nothing is written to this machine."""

from __future__ import annotations

import json
import os
import re
import sys
import time
import urllib.parse
from typing import List, Optional, Tuple

from . import bridge, plan_cards, plan_format, plan_guard, plan_links, plan_runs, state

RUN_ID = re.compile(r"run-[0-9a-f]{12}")  # the plugin's ids: `run-` and six random bytes in hex (server/request.go newRunID)
ROUTE = "/api/v1/runs/%s"
REVISION = "/api/v1/runs/%s/revision"
FINISH = "/api/v1/runs/%s/finish"
PAUSE = "/api/v1/runs/%s/pause"
PAUSE_FOR = re.compile(r"([0-9]+)([mh])")
PAUSE_MIN, PAUSE_MAX = 60, 14400  # 1m to 4h
PAUSE_USAGE = 'usage: aipb playbook pause <run-id> <step> --why "<…>" --for <30m|1h> (from 1m to 4h)'
WHY_MAX = 200  # characters of the reason: one line, as every other reason of a run
READY = ("run", "rollback")


def is_run(arg: str) -> bool:
    """A plugin run id: `run-` and exactly twelve hex digits. A local playbook of that exact shape cannot be made (`new` refuses it);
    any other name (`run-2026`, `run-cafe`) is a local playbook and its commands are the local ones."""
    return bool(RUN_ID.fullmatch(arg or ""))


def _fail(msg: str, code: int = 1) -> int:
    print("aipb playbook: " + msg, file=sys.stderr)
    return code


def fetch(cfg: dict, run: str) -> Tuple[Optional[dict], str]:
    """(the run as the plugin shows it, "") or (None, why not)."""
    res = bridge.api(cfg, "GET", ROUTE % run, timeout=20)
    if not res.ok:
        return None, "run %s: %s" % (run, res.reason())
    d = res.json()
    if not isinstance(d, dict) or not isinstance(d.get("steps"), list):
        return None, "run %s: the server's answer is not understood: %.200s" % (run, res.out.strip())
    return d, ""


def _identity(cfg: dict) -> Tuple[List[str], str, str]:
    """(every name the caller goes by, the one it is called, the login of its bot or ""): the role it runs under, its session name and
    role, and the login of its bot (`<owner>-<role>`, unless the chat says it is no bot) — a step may name the role or the login; the
    plugin judges the mark again."""
    from . import plan
    name, role, _ = plan.caller()
    names = [x for x in (bridge.sender(cfg), name, role) if x]
    logins = bridge.bot_logins(cfg) or {}
    bot = ""
    for r in list(names):
        login = logins.get(r)
        if login and login not in names and bridge.login_exists(cfg, login) is not False:
            names.append(login)
            bot = bot or login
    return names, names[0] if names else "", bot


def _check(cfg: dict, d: dict, step: str, ev: str) -> Tuple[Optional[dict], str, str]:
    """(the step, the performer the caller is, "") or (None, "", why the caller may not mark it now)."""
    state = d.get("state") or d.get("phase") or ""
    if state not in ("running", "stood"):  # a run that stood takes any mark and goes back to its state (the plugin, Decision 25)
        return None, "", "run %s is %s, not running: no step of it takes a mark now" % (d.get("id"), state or "not begun")
    s = next((x for x in d["steps"] if str(x.get("num")) == str(step)), None)
    if s is None:
        return None, "", "no step %s in run %s" % (step, d.get("id"))
    listed = [x for x in plan_format.performers(s.get("who") or "") if x]
    names, called, bot = _identity(cfg)
    me = next((x for x in listed if x in names), "")
    if not me:
        return None, "", "step %s belongs to %s; you are %s%s: not the actor" % (
            s["num"], s.get("who") or "nobody", called or "unknown", " (bot %s)" % bot if bot else "")
    if ev == "decide" and (s.get("mark") or "wait") != "wait":
        return None, "", "step %s is %s: it takes no decide now" % (s["num"], s.get("mark"))
    if ev == "variant":
        mark = s.get("mark") or "wait"
        if mark == "run":
            return None, "", "the step is started: close it first — fail or wait — then choose in the next attempt"
        if mark == "rollback":
            return None, "", "the step is rolling back: close the rollback with fail --rolled-back, then choose in the next attempt"
        if mark != "wait":
            return None, "", "step %s is %s: it takes no variant now" % (s["num"], mark)
        return s, me, ""
    if ev != "decide":
        mark = s.get("mark") or "wait"
        st = {"marks": {s["num"]: mark}, "holder": {s["num"]: {"as": s.get("by")}} if s.get("by") and mark in READY else {}}
        frame_req = "\n".join(d.get("frame", {}).get("require") or []) if isinstance(d.get("frame"), dict) else ""
        why = plan_guard.state_refusal(st, {"num": s["num"], "who": s.get("who") or "", "kind": "step",
                                            "require": s.get("require") or frame_req, "confirm": s.get("confirm") or ""}, ev, me,
                                       plan={"frame": d.get("frame") or {}} if isinstance(d.get("frame"), dict) else None)
        if why == "taken":
            if ev == "wait":
                return None, "", "step %s is held by %s: only its holder may mark it wait" % (s["num"], s.get("by"))
            return None, "", "step %s is held by %s: take it first" % (s["num"], s.get("by"))
        if why:
            if ev == "wait" and not (s.get("require") or "").strip():
                return None, "", "step %s has no require: nothing to wait for" % s["num"]
            if ev in ("done", "fail") and mark == "wait" and s.get("confirm") == "yes":
                return None, "", "step %s is a Confirm step: it starts first — the person's go is asked at its start" % s["num"]
            return None, "", "step %s is %s: it takes no %s now" % (s["num"], mark, ev)
    return s, me, ""


def require_hint(target: str, step: str, require: str) -> str:
    """The line a start prints for its first check: the condition, and the wait an actor marks while it does not hold."""
    return ("aipb playbook: first check (require): %s \u2014 the tool does not check it; if it does not hold: aipb playbook wait %s %s --why \"require: \u2026\" "
            "(the step stays waiting; repeat aipb playbook start %s %s when the condition holds)." %
            (require.replace("\n", "; "), target, step, target, step))


def _next(d: dict, fold: dict) -> str:
    marks = fold.get("marks") if isinstance(fold.get("marks"), dict) else {}
    steps = d["steps"]
    cur = next((s for s in steps if marks.get(str(s["num"])) in READY), None) or next((s for s in steps if marks.get(str(s["num"])) == "wait"), None)
    status = fold.get("status") or ""
    if cur and status not in ("done", "stopped"):
        return "next: step %s «%s» — %s" % (plan_cards.name(cur), plan_cards.spoken(cur), cur.get("who") or "?")
    return "the run is %s" % (status or "over")


def go_given(d: dict, s: dict) -> bool:
    """The person's go for the step (or its loop group) given after its last start or take — one go, one start (the
    plugin's goGiven; the plugin judges the mark again)."""
    group = s.get("group") or ""
    members = {str(s["num"])}
    if group:
        members |= {str(x.get("num")) for x in d.get("steps") or [] if (x.get("group") or "") == group}
    digest = d.get("digest") or ""
    draft = d.get("mode") == "draft" or isinstance(d.get("frame"), dict)
    revs = {}
    if draft:
        for e in d.get("events") or []:
            if isinstance(e, dict) and e.get("ev") == "revision":
                rv = e.get("rev")
                if isinstance(rv, int) and rv >= 1:
                    revs[str(e.get("step"))] = (rv, e.get("fp") or "")
    given = False
    for e in d.get("events") or []:
        if not isinstance(e, dict) or str(e.get("step")) not in members or e.get("sha") != digest:
            continue
        if draft:
            cur = revs.get(str(e.get("step")))
            if not cur or e.get("rev") != cur[0] or (e.get("fp") or "") != cur[1]:
                continue
        if e.get("ev") == "go":
            given = True
        elif e.get("ev") == "take" or (not group and e.get("ev") == "start"):
            given = False
    return given


def _approvers(cfg: dict, playbook: str, version: object) -> List[str]:
    """Who may press the go card: the playbook's `Approvers:` line from the version, else the plugin's answer for the
    playbook's agreement (the plugin's own fallback to the owner)."""
    def got(route: str) -> List[str]:
        if not route:
            return []
        res = bridge.api(cfg, "GET", route)
        if not res.ok:
            return []
        data = res.json()
        names = data.get("approvers") if isinstance(data, dict) else None
        return [x for x in names if isinstance(x, str) and x] if isinstance(names, list) else []
    cand = got("/api/v1/playbooks/%s/versions/%s" % (playbook, version)) if playbook and version else []
    if not cand and playbook:
        cand = got("/api/v1/playbooks/%s/agreement" % playbook)
    return cand


def ask_go(cfg: dict, run: str, d: dict, s: dict) -> Tuple[Optional[dict], str]:
    """Ask the person for the go of a Confirm step of a run the plugin keeps: the whole text of the step in the run's
    thread, then an edge card addressed to the approvers; ({"record", "by"}, "") when given, (None, why) otherwise."""
    import json
    from . import plan, plan_cards, plan_md
    from .lang import say as tr
    if not plan.chat_bridge(cfg):
        return None, "step %s needs the person's go at its start — the chat card cannot be asked here (no ai-most bridge)" % s["num"]
    root = d.get("thread") or ""
    if not root:
        return None, ("cannot ask the go of step %s: run %s has no thread — the card is not sent, because the person "
                      "must read what is agreed" % (s["num"], run))
    playbook = d.get("playbook") or ""
    version = d.get("version")
    cand = _approvers(cfg, playbook, version)
    if not cand:
        return None, "nobody may press the go card of %s: the playbook names no approvers" % playbook
    if_not = s.get("else") if isinstance(s.get("else"), dict) else {"kind": "stop", "n": 0, "text": "", "run": ""}
    st = {"num": s["num"], "what": s.get("what", ""), "who": s.get("who", ""), "say": s.get("say", ""), "kind": "step",
          "require": s.get("require", ""), "do": s.get("do", ""), "done": s.get("ensure", ""), "if_not": if_not,
          "confirm": "yes", "group": s.get("group", "")}
    spec = {"do": tr(cfg, "go.do", plan_cards.name(st), plan_cards.lead(st), playbook),
            "why": tr(cfg, "go.why", (d.get("digest") or "")[:8]),
            "steps": [plan_cards.say_of(st)],
            "keeps": tr(cfg, "go.keeps"),
            "rollback": {"fix": lambda: tr(cfg, "go.rb_fix", if_not.get("n") or 0),
                         "rollback": lambda: tr(cfg, "go.rb_rollback"), "stop": lambda: tr(cfg, "go.rb_stop"),
                         "run": lambda: tr(cfg, "go.rb_run", plan_cards.name({"num": if_not.get("run")}))}.get(
                             if_not.get("kind"), lambda: tr(cfg, "go.rb_default"))()}
    spec["steps"] = [plan_cards.say(x, plan_cards.STEP_LINE) for x in spec["steps"]]  # the run's `say` comes from the server: not checked here
    spec = plan_cards.fit(spec, cfg)
    spec = plan_links.card_why(spec, plan_links.run_link(plan_links.site(cfg), run))
    suffix = plan_runs.act_suffix(run, s["num"])
    spec["do"] = plan_cards.titled(spec["do"], suffix)
    spec["commands"] = [plan_runs.mark_line(run, s["num"], "go")]
    text = plan_cards.full(st).replace("@", "@" + plan_md.ZWSP)
    post = bridge.post(cfg, tr(cfg, "card.full", playbook, 1, 1, plan_cards.fenced(text)), thread=root, plain=True,
                       why="run %s of playbook %s: the text of step %s, read before its go card" % (run, playbook, s["num"]))
    if post is None or post.returncode != 0:
        return None, "the step did not reach the thread: no card is sent, because the person must read what is agreed"
    t = plan.ask_timeout(cfg)
    deadline, wrong = state.now() + t, 0
    while True:
        left = t if not wrong else max(1.0, deadline - state.now())
        p, by = bridge.confirm_person(cfg, json.dumps(plan_cards.with_ttl(spec, left), ensure_ascii=False), ",".join(cand),
                                      root, timeout=left, wait=left + 60)
        if p is None or p.returncode != 0:
            if p is not None and p.returncode == 2:
                return None, ("the go of step %s was not given in time — nothing is marked; run aipb playbook start %s %s "
                              "to ask again" % (s["num"], run, s["num"]))
            if p is not None and p.returncode == 1:
                return None, "the person said no to the go of step %s — nothing is marked" % s["num"]
            if p is None:
                why = "the bridge did not answer"
            else:
                tail = [x for x in ((p.stderr or "").strip().splitlines() + (p.stdout or "").strip().splitlines()) if x]
                why = tail[-1] if tail else "the bridge refused (code %d)" % p.returncode
            return None, "ai-most could not ask the go of step %s: %s" % (s["num"], why)
        record = bridge.confirm_record(p)
        if not record:
            return None, "ai-most gave no press record for the go of step %s — nothing is marked" % s["num"]
        presser = bridge.confirm_by(p)
        if presser and presser.lower() not in {c.lower() for c in cand}:
            if wrong < plan.WRONG_PRESSES and deadline - state.now() > 5:
                wrong += 1
                bridge.post(cfg, tr(cfg, "ask.wrong_press_post", playbook, s["num"], plan_cards.spoken(s), presser,
                                    ", ".join(cand), ", ".join(cand)), thread=root, plain=True,
                            why="run %s of playbook %s: %s pressed the go of step %s but may not give it; a new card follows" % (run, playbook, presser, s["num"]))
                continue
            return None, ("step %s needs the person's go: %s may not give it — the approvers: %s; nothing is marked"
                          % (s["num"], presser, ", ".join(cand)))
        return {"record": record, "by": presser}, ""


def _post_revision(cfg: dict, run: str, local_step: dict) -> Tuple[Optional[dict], str]:
    """(the plugin's answer to the revision of the author's step, "") or (None, why)."""
    body = {"step": str(local_step.get("num")), "text": local_step, "sid": os.environ.get("CLAUDE_CODE_SESSION_ID", "")}
    res = bridge.api(cfg, "POST", REVISION % run, json.dumps(body), timeout=plan_runs.TIMEOUT * 5, grace=plan_runs.GRACE)
    if not res.ok:
        return None, ("the plugin refuses: " + plan_runs._reason(res)) if res.kind == "client" else (
            "the plugin did not answer (%s): nothing was recorded" % res.reason())
    answer = res.json()
    if not isinstance(answer, dict) or not isinstance(answer.get("rev"), int):
        return None, "the plugin's answer is not understood: %.200s" % res.out.strip()
    return answer, ""


def _local_draft_step(cfg: dict, d: dict, step: str):
    """(the parsed step, the step's playbook) of the caller's local draft file of the run's playbook, or (None, why)."""
    from . import plan_store
    playbook = d.get("playbook") or ""
    if not playbook:
        return None, "the run names no playbook to read the author's step text from"
    _text, fplan, ferrs = plan_store.read(playbook)
    if fplan is None:
        return None, "the local draft playbook %s cannot be read: %s" % (playbook, "; ".join(ferrs) or "missing")
    if fplan.get("mode") != "draft":
        return None, "the local playbook %s is not a draft playbook" % playbook
    st = next((x for x in fplan.get("steps") or [] if str(x.get("num")) == str(step)), None)
    if st is None:
        return None, "no step %s in the local draft playbook %s" % (step, playbook)
    return st, ""


def mark(cfg: dict, ev: str, run: str, step: str, proof: str = "", why: str = "", value: str = "", attempt: int = 0,
         rev: int = 0) -> int:
    """One mark of a plugin run by the caller; exit 0 when the plugin took it, 1 when it (or the check before it) refused."""
    d, err = fetch(cfg, run)
    if d is None:
        return _fail(err)
    draft = d.get("mode") == "draft" or isinstance(d.get("frame"), dict)
    local_step = None
    author_start = False
    if draft and ev == "start" and not rev:
        frame = d.get("frame") or {}
        names, _called, _bot = _identity(cfg)
        if frame.get("author") and frame.get("author") in names:
            author_start = True
            local_step, err = _local_draft_step(cfg, d, step)
            if local_step is None:
                return _fail(err)
    if author_start:
        state = d.get("state") or d.get("phase") or ""
        if state not in ("running", "stood"):
            return _fail("run %s is %s, not running: no step of it takes a mark now" % (d.get("id"), state or "not begun"))
        s = {"num": str(local_step.get("num")), "what": local_step.get("what", ""), "who": local_step.get("who", ""),
             "mark": "wait", "require": local_step.get("require", "") or "", "confirm": local_step.get("confirm", "") or ""}
    else:
        s, me, err = _check(cfg, d, step, ev)
        if s is None:
            return _fail(err)
    if ev in ("start", "done", "fail", "rolled-back", "wait") and attempt and not s.get("variants"):
        return _fail("step %s has no variants: --attempt and --variant are for a step with variants" % s["num"])
    if ev in ("start", "done", "fail", "rolled-back", "wait") and value and not s.get("variants"):
        return _fail("step %s has no variants: --attempt and --variant are for a step with variants" % s["num"])
    if author_start and ev == "start" and s.get("confirm") == "yes":
        answer, err = _post_revision(cfg, run, local_step)
        if answer is None:
            return _fail(err)
        if answer.get("recorded"):
            d, err = fetch(cfg, run)
            if d is None:
                return _fail(err)
    if ev == "start" and s.get("confirm") == "yes" and not go_given(d, s):
        go, err = ask_go(cfg, run, d, s)
        if go is None:
            return _fail(err)
        rec_go = {"ev": "go", "step": s["num"], "sid": "edge:%s" % go["record"], "ts": time.time(), "record": go["record"],
                  "value": "", "proof": "", "why": ""}
        res = bridge.api(cfg, "POST", plan_runs.MARKS % run, json.dumps(plan_runs._mark_body(rec_go)), timeout=plan_runs.TIMEOUT * 5,
                         grace=plan_runs.GRACE)
        if not res.ok:
            return _fail("the plugin refuses: " + plan_runs._reason(res)) if res.kind == "client" else _fail(
                "the plugin did not answer (%s): nothing was marked" % res.reason())
        print("aipb playbook: the go of step %s «%s» given by @%s." % (plan_cards.name(s), plan_cards.spoken(s), go["by"] or "?"))
    rec = {"ev": ev, "step": s["num"], "sid": os.environ.get("CLAUDE_CODE_SESSION_ID", ""), "ts": time.time(), "value": value,
           "proof": proof.strip(), "why": why.strip()}
    if attempt:
        rec["attempt"] = attempt
    if rev:
        rec["rev"] = rev
    if author_start and local_step is not None:
        rec["text"] = local_step
    res = bridge.api(cfg, "POST", plan_runs.MARKS % run, json.dumps(plan_runs._mark_body(rec)), timeout=plan_runs.TIMEOUT * 5, grace=plan_runs.GRACE)
    if not res.ok:
        return _fail("the plugin refuses: " + plan_runs._reason(res)) if res.kind == "client" else _fail("the plugin did not answer (%s): nothing was marked" % res.reason())
    answer = res.json()
    if not isinstance(answer, dict) or not isinstance(answer.get("fold"), dict):
        return _fail("the plugin's answer is not understood: %.200s" % res.out.strip())
    say = {"start": "started", "done": "done", "fail": "failed", "rolled-back": "rolled back", "stop": "stopped the run at", "take": "taken over",
           "decide": "answered %s" % value, "wait": "waits for its condition", "skip": "skipped", "variant": "chose variant %s" % value}.get(ev, ev)
    att = answer.get("attempt")
    ev_ans = answer.get("event") if isinstance(answer.get("event"), dict) else {}
    rv = ev_ans.get("rev") if isinstance(ev_ans, dict) else None
    print("aipb playbook: step %s «%s» %s%s. %s" % (
        plan_cards.name(s), plan_cards.spoken(s), say, " (already marked)" if answer.get("dup") else "",
        ("attempt %d. " % att if isinstance(att, int) and att > 0 else "")
        + ("revision %d. " % rv if isinstance(rv, int) and rv > 0 else "") + _next(d, answer["fold"])))
    if ev == "start":
        if s.get("require"):
            print(require_hint(run, s["num"], s["require"]))
        for rq in answer.get("require") or [] if isinstance(answer.get("require"), list) else []:
            print(require_hint(run, s["num"], rq))
        if s.get("variants"):
            print("done when it is done: aipb playbook done %s %s --attempt %s --variant %s --proof \"…\"" % (
                run, s["num"], att if isinstance(att, int) and att > 0 else "<n>",
                (value or (s.get("variant") or "")) or "<name>"))
        else:
            print("done when it is done: aipb playbook done %s %s --proof \"…\"" % (run, s["num"]))
    elif ev == "wait":
        fr = d.get("frame") if isinstance(d.get("frame"), dict) else {}
        cond = "; ".join([x for x in [s.get("require") or ""] + list(fr.get("require") or []) if x])
        print("waits for: %s — repeat aipb playbook start %s %s when it holds." % (
            cond.replace("\n", "; "), run, s["num"]))
    link = plan_links.run_link(plan_links.site(cfg), run)
    if link:
        print("link: " + link)
    return 0


def register_step(cfg: dict, run: str, step: str) -> int:
    """`aipb playbook step <run-id> <step>`: the author registers or changes a step revision of a plugin draft run from
    the local draft file, without starting it (D13, D14)."""
    d, err = fetch(cfg, run)
    if d is None:
        return _fail(err)
    if d.get("mode") != "draft" and not isinstance(d.get("frame"), dict):
        return _fail("run %s is not a draft run: a step revision is for a draft playbook" % run)
    local_step, err = _local_draft_step(cfg, d, step)
    if local_step is None:
        return _fail(err)
    answer, err = _post_revision(cfg, run, local_step)
    if answer is None:
        return _fail(err)
    print("aipb playbook: step %s is at revision %d%s" % (answer.get("step") or step, answer["rev"],
                                                         "" if answer.get("recorded") else " (unchanged)"))
    return 0


def finish(cfg: dict, run: str, specs: List[str]) -> int:
    """`aipb playbook draft finish <run-id> --must <n>=<evidence> …`: the completion record of a plugin draft run through the
    plugin's finish route (D16, D102). The plugin judges the evidence and the state again; a refusal is printed as it said it."""
    from . import plan_draft
    d, err = fetch(cfg, run)
    if d is None:
        return _fail(err)
    if d.get("mode") != "draft" and not isinstance(d.get("frame"), dict):
        return _fail("run %s is not a draft run: a draft finish is for Mode: draft" % run)
    frame = d.get("frame") if isinstance(d.get("frame"), dict) else {}
    crit = [str(c) for c in (frame.get("must") or [])]
    evs, err = plan_draft.must_evidence(crit, specs)
    if err:
        return _fail(err)
    body = {"evidence": [{"must": c, "evidence": e} for c, e in evs],
            "sid": os.environ.get("CLAUDE_CODE_SESSION_ID", "")}
    res = bridge.api(cfg, "POST", FINISH % run, json.dumps(body), timeout=plan_runs.TIMEOUT * 5, grace=plan_runs.GRACE)
    if not res.ok:
        return _fail("the plugin refuses: " + plan_runs._reason(res)) if res.kind == "client" else _fail(
            "the plugin did not answer (%s): nothing was marked" % res.reason())
    answer = res.json()
    if not isinstance(answer, dict) or answer.get("finished") is not True:
        return _fail("the plugin's answer is not understood: %.200s" % res.out.strip())
    print("aipb playbook: draft %s finished with evidence for %d Must: criteria%s." % (
        run, len(crit), " (already finished)" if answer.get("dup") else ""))
    link = plan_links.run_link(plan_links.site(cfg), run)
    if link:
        print("link: " + link)
    return 0


def pause_seconds(for_: str) -> int:
    """The seconds of a pause's `--for`, or 0 when it is not a number and m or h from 1m to 4h."""
    m = PAUSE_FOR.fullmatch(for_ or "")
    if not m:
        return 0
    n = int(m.group(1))
    secs = n * (60 if m.group(2) == "m" else 3600)
    return secs if PAUSE_MIN <= secs <= PAUSE_MAX else 0


def pause(cfg: dict, run: str, step: str, why: str, for_: str) -> int:
    """Hold the reminders (the nudges of a ready step or of an overdue holder and the stand that ends the chain) of one step of a
    running run of the plugin for 1m to 4h, through the pause route; only the actor of the step, through its bot, and a mark of the
    step lifts the pause. A local playbook has no reminders: refused before any HTTP call."""
    if not is_run(run):
        return _fail("pause is for a run the plugin keeps: a local playbook has no reminders", 2)
    step = (step or "").strip()
    why = (why or "").strip()
    if not step:
        return _fail(PAUSE_USAGE, 2)
    if not why or len(why) > WHY_MAX or any(ord(c) < 32 or ord(c) == 127 for c in why):
        return _fail("--why is one line of 1 to %d characters" % WHY_MAX, 2)
    if not pause_seconds(for_):
        return _fail(PAUSE_USAGE, 2)
    res = bridge.api(cfg, "POST", PAUSE % run, json.dumps({"step": step, "why": why, "for": for_}), timeout=30)
    if not res.ok:
        return _fail("not paused — %s" % res.reason())
    print("aipb playbook: reminders of step %s of run %s are paused for %s — on the server" % (step, run, for_))
    return 0


def _version(cfg: dict, playbook: str, n: int) -> Tuple[Optional[dict], str]:
    """(the version view of the plugin, "") or (None, why not)."""
    res = bridge.api(cfg, "GET", "/api/v1/playbooks/%s/versions/%s" % (playbook, n))
    if not res.ok:
        return None, "version %s of %s: %s" % (n, playbook, res.reason())
    data = res.json()
    if not isinstance(data, dict):
        return None, "version %s of %s: the server's answer is not understood" % (n, playbook)
    return data, ""


def _version_text(cfg: dict, playbook: str, n: int) -> Tuple[Optional[str], str]:
    data, err = _version(cfg, playbook, n)
    if data is None:
        return None, err
    if not isinstance(data.get("text"), str):
        return None, "version %s of %s: the server's answer is not understood" % (n, playbook)
    return data["text"], ""


def _version_file(cfg: dict, playbook: str, n: int, key: str) -> Tuple[Optional[str], str]:
    """(the text of one file of the version, "") or (None, why not)."""
    res = bridge.api(cfg, "GET", "/api/v1/playbooks/%s/versions/%s/file?key=%s" % (
        playbook, n, urllib.parse.quote(key, safe="")))
    if not res.ok:
        return None, "file %s of version %s of %s: %s" % (key, n, playbook, res.reason())
    if not isinstance(res.out, str):
        return None, "file %s of version %s of %s: the server's answer is not understood" % (key, n, playbook)
    return res.out, ""


def _explanation_diff(old_text: str, new_text: str) -> List[str]:
    """The diff of the explanatory fields (say, note) between the run's version and the newer one, step by step."""
    old_plan, oe = plan_format.parse(old_text)
    new_plan, ne = plan_format.parse(new_text)
    if old_plan is None or new_plan is None:
        return []
    old = {str(s["num"]): s for s in old_plan["steps"]}
    new = {str(s["num"]): s for s in new_plan["steps"]}
    out = []
    for num, os_ in old.items():
        ns = new.get(num)
        if ns is None:
            continue
        lines = []
        for field in ("say", "note"):
            a, b = os_.get(field) or "", ns.get(field) or ""
            if a == b:
                continue
            if a:
                lines += ["- %s: %s" % (field, x) for x in a.splitlines()] if field == "note" else ["- %s: %s" % (field, a)]
            if b:
                lines += ["+ %s: %s" % (field, x) for x in b.splitlines()] if field == "note" else ["+ %s: %s" % (field, b)]
        if lines:
            out.append("step %s:" % num)
            out.extend("  " + l for l in lines)
    return out


def show(cfg: dict, run: str, explanations: bool = False) -> int:
    """Read-only: the steps with their marks, who, the phase and the link; when the newest version has the same contract but
    other explanations, one line points to them (and --explanations prints their diff)."""
    d, err = fetch(cfg, run)
    if d is None:
        return _fail(err)
    print("run %s of %s (version %s): %s" % (run, d.get("playbook"), d.get("version"), d.get("state") or d.get("phase")))
    if d.get("mode") == "flexible":
        n = sum(len(s.get("variants") or []) for s in d["steps"] if isinstance(s, dict))
        m = sum(1 for s in d["steps"] if isinstance(s, dict) and s.get("variants"))
        print("Mode: flexible — %d variants in %d steps" % (n, m))
    elif d.get("mode") == "draft":
        print("Mode: draft")
        fin = next((e for e in reversed(d.get("events") or [])
                    if isinstance(e, dict) and e.get("ev") == "finish" and e.get("sha") == (d.get("digest") or "")), None)
        if fin:
            print("draft finished by %s: %s" % (fin.get("by") or "?", fin.get("proof") or ""))
    for s in d["steps"]:
        vs = [str(x) for x in (s.get("variants") or []) if isinstance(x, str)]
        print("  step %s «%s» — %s — %s%s%s%s%s" % (plan_cards.name(s), plan_cards.spoken(s), s.get("who") or "?", s.get("mark") or "wait",
              (" by " + s["by"]) if s.get("by") else "", (" — iteration %d" % s["iter"]) if s.get("iter") else "",
              (" — variants: " + ", ".join(vs)) if vs else "",
              (" — " + s["why"]) if s.get("why") else ""))
    if d.get("current_variant") and d.get("current_attempt"):
        print("  chosen: %s · attempt %d" % (d["current_variant"], d["current_attempt"]))
    elif d.get("current_choice"):
        print("  choice: %s (not started)" % d["current_choice"])
    ev = d.get("explanations_version")
    if isinstance(ev, int) and ev > 0:
        if not explanations:
            line = "explanations: version %d has the same %s; say and note differ — aipb playbook show %s --explanations" % (
                ev, "frame" if d.get("mode") == "draft" else "contract", run)
            if d.get("playbook_link"):
                line += " — " + str(d["playbook_link"])
            print(line)
        else:
            old_text, err = _version_text(cfg, str(d.get("playbook") or ""), int(d.get("version") or 0))
            if old_text is None:
                return _fail(err)
            new_text, err = _version_text(cfg, str(d.get("playbook") or ""), ev)
            if new_text is None:
                return _fail(err)
            print("explanations: version %d has the same %s; say and note differ (%s)" % (
                ev, "frame" if d.get("mode") == "draft" else "contract",
                "the frame is unchanged, the steps are revisions inside it" if d.get("mode") == "draft"
                else "the object, operations and criteria are unchanged"))
            for line in _explanation_diff(old_text, new_text):
                print(line)
    elif explanations:
        print("explanations: no newer version of this %s with other explanations" % ("frame" if d.get("mode") == "draft" else "contract"))
    link = plan_links.run_link(plan_links.site(cfg), run)
    if link:
        print("link: " + link)
    return 0
