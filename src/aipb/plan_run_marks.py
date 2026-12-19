"""Marks of a run the plugin made and this machine has no playbook of (`aipb playbook start|done|fail|decide|take|stop|wait <run-id> <step>`,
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
from typing import List, Optional, Tuple

from . import bridge, plan_format, plan_guard, plan_links, plan_runs

RUN_ID = re.compile(r"run-[0-9a-f]{12}")  # the plugin's ids: `run-` and six random bytes in hex (server/request.go newRunID)
ROUTE = "/api/v1/runs/%s"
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
    if ev != "decide":
        mark = s.get("mark") or "wait"
        st = {"marks": {s["num"]: mark}, "holder": {s["num"]: {"as": s.get("by")}} if s.get("by") and mark in READY else {}}
        why = plan_guard.state_refusal(st, {"num": s["num"], "who": s.get("who") or "", "kind": "step",
                                            "require": s.get("require") or ""}, ev, me)
        if why == "taken":
            if ev == "wait":
                return None, "", "step %s is held by %s: only its holder may mark it wait" % (s["num"], s.get("by"))
            return None, "", "step %s is held by %s: take it first" % (s["num"], s.get("by"))
        if why:
            if ev == "wait" and not (s.get("require") or "").strip():
                return None, "", "step %s has no require: nothing to wait for" % s["num"]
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
        return "next: step %s «%s» — %s" % (cur["num"], cur.get("what") or "", cur.get("who") or "?")
    return "the run is %s" % (status or "over")


def mark(cfg: dict, ev: str, run: str, step: str, proof: str = "", why: str = "", value: str = "") -> int:
    """One mark of a plugin run by the caller; exit 0 when the plugin took it, 1 when it (or the check before it) refused."""
    d, err = fetch(cfg, run)
    if d is None:
        return _fail(err)
    s, me, err = _check(cfg, d, step, ev)
    if s is None:
        return _fail(err)
    rec = {"ev": ev, "step": s["num"], "sid": os.environ.get("CLAUDE_CODE_SESSION_ID", ""), "ts": time.time(), "value": value,
           "proof": proof.strip(), "why": why.strip()}
    res = bridge.api(cfg, "POST", plan_runs.MARKS % run, json.dumps(plan_runs._mark_body(rec)), timeout=plan_runs.TIMEOUT * 5, grace=plan_runs.GRACE)
    if not res.ok:
        return _fail("the plugin refuses: " + plan_runs._reason(res)) if res.kind == "client" else _fail("the plugin did not answer (%s): nothing was marked" % res.reason())
    answer = res.json()
    if not isinstance(answer, dict) or not isinstance(answer.get("fold"), dict):
        return _fail("the plugin's answer is not understood: %.200s" % res.out.strip())
    say = {"start": "started", "done": "done", "fail": "failed", "rolled-back": "rolled back", "stop": "stopped the run at", "take": "taken over",
           "decide": "answered %s" % value, "wait": "waits for its condition"}.get(ev, ev)
    print("aipb playbook: step %s %s%s. %s" % (s["num"], say, " (already marked)" if answer.get("dup") else "", _next(d, answer["fold"])))
    if ev == "start":
        if s.get("require"):
            print(require_hint(run, s["num"], s["require"]))
        print("done when it is done: aipb playbook done %s %s --proof \"…\"" % (run, s["num"]))
    elif ev == "wait":
        print("waits for: %s — repeat aipb playbook start %s %s when it holds." % (
            (s.get("require") or "").replace("\n", "; "), run, s["num"]))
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


def show(cfg: dict, run: str) -> int:
    """Read-only: the steps with their marks, who, the phase and the link."""
    d, err = fetch(cfg, run)
    if d is None:
        return _fail(err)
    print("run %s of %s (version %s): %s" % (run, d.get("playbook"), d.get("version"), d.get("state") or d.get("phase")))
    for s in d["steps"]:
        print("  step %s «%s» — %s — %s%s%s" % (s["num"], s.get("what") or "", s.get("who") or "?", s.get("mark") or "wait",
              (" by " + s["by"]) if s.get("by") else "", (" — " + s["why"]) if s.get("why") else ""))
    link = plan_links.run_link(plan_links.site(cfg), run)
    if link:
        print("link: " + link)
    return 0
