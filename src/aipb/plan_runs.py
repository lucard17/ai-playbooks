"""The mirror of a shared playbook's runs (playbook-mattermost, stage 3a): every line of the local journal goes to the plugin,
so that its page shows who did what, when, with which proof.

The local journal stays the authority. This module only reports: nothing a local command decides reads anything from here, and
nothing here changes an exit code, raises, or waits long — a plugin that is not there, a refusal, a network failure each cost one
line on standard error, and the lines not yet taken are sent again on the next append, on `aipb playbook watch`, or on `share`.

  {data}/playbooks/<name>/run.json   {"run": id, "base": b, "acked": n, "failed_at": t, "noted": kind}

The run id is made when the journal first has lines to send, and again when the plugin says the run is full (or holds other
lines under it). `acked` is how many lines of the journal the plugin has taken: a line is known by its index in the journal (the
lines that parse; a line that does not is never counted, and a journal is only appended to). The seq of a line in a run is its
index minus `base`, the index of the first line the run took, so every run counts from 0 whatever came before it: a full run
is followed by a new run that starts with the first line not taken, and no line is in two runs or in none. The plugin takes a
line again with the same seq and the same content as a no-op; a gap is answered with the next seq it expects.
A request is cut by size (BUDGET bytes) as well as by number of lines, and halved when the plugin says it is too big.

A run whose `run.json` says `"authority": "plugin"` is the plugin's (playbook-plugin-run, Decisions 16 and 17): its marks are not
mirrored but written through the plugin's marks route, the local journal is only a cache of what the plugin took, a step that has
started and cannot report waits in `{data}/playbooks/<name>/outbox.jsonl` and goes late, once (the key is run, step, ev, sid), and a
step does not start while the plugin does not answer. A local run becomes the plugin's by `adopt`.
"""

from __future__ import annotations

import contextlib
import json
import os
import re
import secrets
import sys
import time
from typing import List, Optional, Tuple

from . import bridge, plan_links, plan_store, state

ROUTE = "/api/v1/playbooks/%s/runs/%s/events"
MARKS = "/api/v1/runs/%s/marks"
ADOPT = "/api/v1/runs/%s/adopt"
FILE = "run.json"
OUTBOX = "outbox.jsonl"
MARK_EVS = plan_store.MARK_EVS  # the lines that move a step
REPORTS = ("done", "fail", "rolled-back", "stop")  # what a step that already started may keep in the outbox; the rest needs the plugin now
ADOPT_BACKOFF = 300       # seconds after a refused or failed adoption during which a write does not ask again
BATCH = 200               # lines in one request (the plugin takes 500)
TIMEOUT = 3               # seconds `aimost api` is told to wait; the process gets GRACE more. An append has one deadline of
GRACE = 2                 # TIMEOUT + GRACE for all its requests (the rest goes with `watch` and `share`)
TURNS = 100               # requests one `watch` or `share` may send
BUDGET = 1 << 20          # bytes of one request's body (the plugin takes 2 MiB)
BACKOFF = 30              # seconds after a failure during which an append does not try again (watch and share always try)
SHORT, LONG = 200, 4000   # the plugin's limits of a short field and of a proof or a reason
CONTROL = re.compile("[\x00-\x08\x0b-\x1f\x7f]")
FIELDS = ("ev", "step", "by", "sid", "sha", "sfp", "fp", "via", "as", "value", "proof", "why", "what", "how", "t")


_mono = time.monotonic  # the clock of the deadline of an append (a test moves it)
_CONFIG = None  # the configuration the running command loaded, so that an append does not read it again


def remember(cfg) -> None:
    """The command that is running tells the mirror its configuration (None: it is over)."""
    global _CONFIG
    _CONFIG = cfg


def remembered():
    return _CONFIG


def _say(msg: str) -> None:
    print("aipb playbook: runs: " + msg, file=sys.stderr)


def wire(seq: int, rec: dict) -> dict:
    """One journal line as the plugin takes it: every field text (a step number too), cut at the plugin's limits — the cut is
    the same each time, so a line sent again is the same line."""
    out = {"seq": seq, "ts": float(rec["ts"]) if isinstance(rec.get("ts"), (int, float)) else 0.0}
    for k in FIELDS:
        v = rec.get(k)
        v = "" if v is None else v if isinstance(v, str) else str(v)
        v = CONTROL.sub("", v)  # the plugin refuses a control character other than a line feed or a tab
        out[k] = v[:LONG] if k in ("proof", "why") else v[:SHORT]
    for k in ("attempt", "round", "rev"):
        n = rec.get(k)
        if isinstance(n, int) and not isinstance(n, bool) and n > 0:
            out[k] = n
    if isinstance(rec.get("text"), dict):
        out["text"] = rec["text"]
    return out


def _read(name: str) -> dict:
    try:
        with open(plan_store.path(name, FILE), encoding="utf-8") as f:
            data = json.load(f)
        return data if isinstance(data, dict) else {}
    except (OSError, ValueError):
        return {}


def _write(name: str, data: dict) -> None:
    p = plan_store.path(name, FILE)
    with open(p + ".tmp", "w", encoding="utf-8") as f:
        json.dump(data, f)
    os.replace(p + ".tmp", p)


def run_id(name: str) -> Optional[str]:
    """The run id of the playbook's journal, or None before one was made."""
    return _read(name).get("run")


def _new_run(base: int = 0) -> dict:
    return {"run": secrets.token_hex(8), "base": base, "acked": base, "failed_at": 0}


def mirror(cfg: dict, name: str, force: bool = False) -> int:
    """Send the journal lines the plugin has not taken to it; returns how many it took now. Never raises. A playbook that is
    not shared is not touched. Without `force` (an append) a recent failure is waited out, at most one batch is sent and the whole
    append has one deadline, TIMEOUT + GRACE; with it (`watch`, `share`) the back-off is ignored and the whole journal goes, a
    request at a time."""
    try:
        return _mirror(cfg, name, force)
    except Exception as e:  # the mirror never stops a local command
        state.log("playbook", "%s runs: %r" % (name, e))
        try:
            _say("%s was not mirrored: %r" % (name, e))
        except Exception:
            pass
        return 0


def _mirror(cfg: dict, name: str, force: bool) -> int:
    from . import plan_share
    mark = plan_share.marker(name)
    if not mark or not isinstance(mark.get("version"), int) or isinstance(mark.get("version"), bool):
        return 0
    if authority(name) == "plugin":
        return 0  # the plugin's journal decides this run: a mirror line would be refused with 409
    import fcntl
    os.makedirs(plan_store.path(name), mode=0o700, exist_ok=True)
    with open(plan_store.path(name, ".mirror.lock"), "a") as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except OSError:
            return 0  # another process is sending
        return _send(cfg, name, mark["version"], force)


def _int(v, default: int) -> int:
    return v if isinstance(v, int) and not isinstance(v, bool) else default


def _batch(recs: List[dict], st: dict, limit: int, version: int = 1) -> List[dict]:
    """The next lines as the plugin takes them: at most `limit` of them and BUDGET bytes of body (the envelope
    `{"version": n, "events": []}` counts), and at least one (a line is bounded by the field limits, so one always fits)."""
    out, size = [], len(json.dumps({"version": version, "events": []}))
    for i in range(st["acked"], min(len(recs), st["acked"] + limit)):
        w = wire(i - st["base"], recs[i])
        n = len(json.dumps(w)) + 2
        if out and size + n > BUDGET:
            break
        out.append(w)
        size += n
    return out


def _send(cfg: dict, name: str, version: int, force: bool) -> int:
    recs: List[dict] = plan_store.journal(name)
    st = _read(name)
    acked, base = _int(st.get("acked"), 0), _int(st.get("base"), 0)
    if not isinstance(st.get("run"), str) or acked > len(recs) or acked < 0 or base < 0 or base > acked:
        st, acked, base = _new_run(), 0, 0  # no run yet, or a journal that is shorter than what was sent (it was replaced)
    st["acked"], st["base"] = acked, base
    if acked >= len(recs):
        if _read(name) != st:
            _write(name, st)
        return 0
    failed = st.get("failed_at") if isinstance(st.get("failed_at"), (int, float)) else 0
    if not force and 0 <= state.now() - failed < BACKOFF:
        return 0
    taken, turns, limit = 0, 0, BATCH
    deadline = _mono() + TIMEOUT + GRACE
    while st["acked"] < len(recs) and turns < (TURNS if force else 2):
        timeout = TIMEOUT
        if not force:
            timeout = min(TIMEOUT, int(deadline - _mono() - GRACE + 0.05))  # a few ms of slack, so that the first request gets all of its TIMEOUT
            if timeout < 1:
                break  # an append has no time left for another request
        turns += 1
        batch = _batch(recs, st, limit, version)
        res = bridge.api(cfg, "POST", ROUTE % (name, st["run"]), json.dumps({"version": version, "events": batch}), timeout=timeout, grace=GRACE)
        answer = res.json()
        reason = answer.get("reason") if isinstance(answer, dict) else None
        nxt = answer.get("next") if isinstance(answer, dict) else None
        if res.ok and isinstance(nxt, int):
            if isinstance(answer, dict) and answer.get("authority") == "mirror":
                st["authority_known"] = True  # this plugin knows the authority of a run: it can adopt this one
            before, st["acked"] = st["acked"], max(0, min(st["base"] + nxt, len(recs)))
            taken += max(0, st["acked"] - before)
            st["failed_at"], st["noted"] = 0, ""
            if not force:
                break  # an append sends one batch; the rest goes with `watch` or the next append
            continue
        if res.kind == "client" and reason == "gap" and isinstance(nxt, int) and 0 <= st["base"] + nxt < len(recs) \
                and st["base"] + nxt != st["acked"]:
            st["acked"] = st["base"] + nxt  # the plugin expects an earlier line (or a later one): send from there
            continue
        if res.kind == "client" and reason == "plugin":
            # this run was adopted from another machine: it is the plugin's, and a line written here only is not in its journal
            st["authority"], st["adopted_at"], st["failed_at"] = "plugin", state.now(), 0
            unsent = [r for r in recs[st["acked"]:] if r.get("ev") in MARK_EVS]
            st["unsent"] = [i for i in range(st["acked"], len(recs)) if recs[i].get("ev") in MARK_EVS]  # the local reading no longer follows them
            msg = "%s: this run is the plugin's now (it was adopted elsewhere) — its journal decides, nothing more is mirrored" % name
            if unsent:
                msg += "; NOT in the plugin's journal: " + ", ".join("step %s %s" % (r.get("step"), r.get("ev")) for r in unsent) + \
                       " — look at `aipb playbook show %s` and repeat what is missing" % name
            _say(msg)
            state.log("playbook", msg)
            _write(name, st)
            return taken
        if res.kind == "client" and reason in ("conflict", "other-playbook"):
            # the plugin holds other lines under these places: the journal was replaced since — this is another execution
            state.log("playbook", "%s runs: %s under run %s; a new run is started" % (name, reason, st["run"]))
            _say("%s: the plugin holds other lines under this run (%s) — the rest goes to a new run" % (name, reason))
            st = dict(_new_run(), failed_at=0)
            _write(name, st)  # on disk before any line goes to it: an interrupt must not leave the old run to be asked again
            continue
        if res.kind == "client" and reason == "full":
            # the run holds as many lines as it may: the lines not taken go to a new run, which counts from 0. The plugin says
            # how many lines it holds: an answer that was lost after the lines were stored must not send them again.
            held = st["base"] + nxt if isinstance(nxt, int) and not isinstance(nxt, bool) and nxt >= 0 else st["acked"]
            held = max(0, min(held, len(recs)))
            state.log("playbook", "%s runs: run %s is full at line %d; the rest goes to a new run" % (name, st["run"], held))
            st = dict(_new_run(held), failed_at=0)
            _write(name, st)  # on disk before any line goes to it: an interrupt must not leave the full run to be asked again
            continue
        if res.kind == "client" and (reason == "too-big" or (reason is None and "HTTP 413" in (res.err or ""))) and len(batch) > 1:
            # a proxy in front of the plugin answers 413 without a reason: the same, fewer lines at a time
            limit = max(1, len(batch) // 2)  # the body was over the plugin's limit: fewer lines at a time
            continue
        state.log("playbook", "%s runs: %s: %s" % (name, res.kind, res.reason()))
        noted = res.kind if res.kind in ("none", "old") else "too-many-runs" if reason == "too-many-runs" else ""
        if noted and st.get("noted") == noted:
            pass  # a state that lasts is said once, not at every attempt
        else:
            _say("%s: the run was not mirrored — %s (it will be sent again)" % (name, res.reason()))
            st["noted"] = noted
        st["failed_at"] = state.now()
        break
    else:
        if st["acked"] < len(recs) and force:
            st["failed_at"] = state.now()
    _write(name, st)
    return taken


# ── playbook-plugin-run, slice 1: authority ───────────────────────────────────────────────────────────────────────────────

class MarkError(ValueError):
    """The plugin refused a mark, or a step may not start now because the plugin cannot be asked: the reason for the person."""


def known_to_plugin(name: str) -> bool:
    """The plugin has this run: it is the plugin's, or it took a line of its journal. A run it was never reached for has no page there."""
    st = _read(name)
    return st.get("authority") == "plugin" or _int(st.get("acked"), 0) > 0


def authority(name: str) -> str:
    """`plugin` once the run is the plugin's (adopted, or begun there), else `mirror`."""
    return "plugin" if _read(name).get("authority") == "plugin" else "mirror"


def mark_line(run: str, step: str, ev: str) -> str:
    """The command block of the edge card behind a person's act: it names the run, the step and the act (the plugin's `markLine`)."""
    return "mark run %s step %s %s" % (run, step, ev)


def act_suffix(run: str, step: str) -> str:
    """What ends the title of such a card, so that the person reads which run and step she answers (the plugin's `markTitleSuffix`)."""
    return " \u2014 run %s, step %s" % (run, step)


def act_card(ev: str, value: str = "") -> Tuple[str, str]:
    """(the act the card asks for, the answer its press must have): a step's Cannot is the no to the card that asks for its done,
    a condition's answer is the press itself."""
    if ev == "fail":
        return "done", "no"
    if ev == "decide":
        return "decide", value
    return ev, "yes"


def _reason(res) -> str:
    body = res.json()
    msg = body.get("error") if isinstance(body, dict) else ""
    return msg if isinstance(msg, str) and msg else res.reason()


def _mark_body(rec: dict, late: bool = False) -> dict:
    """What a mark says to the plugin: the step, the act and its words. The digests, the actor and the origin are the plugin's."""
    out = {"ev": rec["ev"], "step": str(rec["step"]), "sid": rec.get("sid") or "", "client_at": float(rec.get("ts") or 0)}
    for k in ("value", "proof", "why", "record"):
        if rec.get(k) not in (None, ""):
            out[k] = CONTROL.sub("", str(rec[k]))[:LONG if k in ("proof", "why") else SHORT]
    if rec.get("attempt") not in (None, ""):
        out["attempt"] = int(rec["attempt"])
    if rec.get("rev") not in (None, ""):
        out["rev"] = int(rec["rev"])
    if isinstance(rec.get("text"), dict):
        out["text"] = rec["text"]
    if late:
        out["late"] = True
    return out


def _outbox_path(name: str) -> str:
    return plan_store.path(name, OUTBOX)


@contextlib.contextmanager
def _outbox_locked(name: str):
    """One writer of the outbox at a time (a session, the timer): read, send and rewrite are one step. Not nested."""
    import fcntl
    os.makedirs(plan_store.path(name), mode=0o700, exist_ok=True)
    with open(plan_store.path(name, ".outbox.lock"), "a") as f:
        fcntl.flock(f, fcntl.LOCK_EX)
        try:
            yield
        finally:
            fcntl.flock(f, fcntl.LOCK_UN)


def _outbox(name: str) -> List[dict]:
    out = []
    try:
        with open(_outbox_path(name), encoding="utf-8") as f:
            for line in f:
                try:
                    out.append(json.loads(line))
                except ValueError:
                    continue
    except OSError:
        pass
    return out


def _outbox_write(name: str, lines: List[dict]) -> None:
    p = _outbox_path(name)
    if not lines:
        try:
            os.remove(p)
        except OSError:
            pass
        return
    with open(p + ".tmp", "w", encoding="utf-8") as f:
        for x in lines:
            f.write(json.dumps(x, ensure_ascii=False) + "\n")
    os.replace(p + ".tmp", p)


def _outbox_add(name: str, line: dict) -> None:
    with _outbox_locked(name):
        _outbox_write(name, _outbox(name) + [line])


def _step_of(name: str, step: str):
    """The step as the journal writes it (a table step is a number)."""
    try:
        for s in (plan_store.read(name)[1] or {}).get("steps") or []:
            if str(s["num"]) == str(step):
                return s["num"]
    except Exception:
        pass
    return step


@contextlib.contextmanager
def _acting_as(role: str):
    """Calls of `aimost api` made inside are made as `role`, the way `bridge.post_env` takes it from AIMOST_ROLE."""
    old = os.environ.get("AIMOST_ROLE")
    os.environ["AIMOST_ROLE"] = role
    try:
        yield
    finally:
        if old is None:
            os.environ.pop("AIMOST_ROLE", None)
        else:
            os.environ["AIMOST_ROLE"] = old


def flush(cfg: dict, name: str, curator: str = "") -> int:
    """Send what the outbox holds, in order, as late marks; returns how many the plugin took. The plugin judges a mark by the account
    that sends it, so each line goes as the account that wrote it (`sender`, as AIMOST_ROLE): the timer, or another session, delivers
    a report whose session is gone. A line with no sender is not sent as whoever happens to run the pass. A mark it took is dropped.
    A refusal the plugin says it WROTE DOWN (`recorded`: it is in the run's timeline, whatever the reason — another performer took the
    step, the run is final, the agreement ended, a step it waits for) drops the line too: said on standard error, written here as
    `late-refused` and told to the curator. Any other refusal (the wrong account, no such run, a full one, a press record it cannot
    take), a sender that ai-most knows no identity for on this machine (said once, the others go on) and a plugin that cannot be asked
    keep the line, and every later line of the same run and step waits behind it: the plugin judges a step's marks in order."""
    me = bridge.sender(cfg)
    taken = 0
    with _outbox_locked(name):
        held = _outbox(name)
        keep: List[dict] = []
        down, changed = False, False
        blocked = set()  # (run, step) of a line that stays
        for line in held:
            key = (line.get("run"), str(line.get("step")))
            if down or key in blocked:
                keep.append(line)
                continue
            who = line.get("sender")
            if not who:
                if not line.get("noted"):
                    _say("the report of step %s (%s) of %s has no sender recorded — it is not sent as whoever runs this pass, and stays in the "
                         "outbox" % (line.get("step"), line.get("ev"), name))
                    line, changed = dict(line, noted=True), True
                keep.append(line)
                blocked.add(key)
                continue
            with _acting_as(who):
                res = bridge.api(cfg, "POST", MARKS % line["run"], json.dumps(_mark_body(dict(line, ts=line.get("client_at")), late=True)), timeout=TIMEOUT, grace=GRACE)
            if res.ok:
                taken += 1
                continue
            body = res.json()
            if res.kind == "refused":  # ai-most knows no such identity here: this line waits for a machine that does
                if not line.get("noted"):
                    _say("the report of step %s (%s) of %s was written as %s, which ai-most knows no identity for on this machine — it stays in the outbox "
                         "until a pass runs where it does" % (line.get("step"), line.get("ev"), name, who))
                    line, changed = dict(line, noted=True), True
                keep.append(line)
                blocked.add(key)
            elif res.kind != "client":
                down = True  # the plugin did not answer: this line and the rest wait
                keep.append(line)
            elif isinstance(body, dict) and body.get("recorded") is True:
                why = _reason(res)
                msg = "playbook %s: the late report of step %s (%s) was refused: %s" % (name, line.get("step"), line.get("ev"), why)
                _say(msg.replace("playbook %s: " % name, "", 1))
                state.log("playbook", msg)
                try:  # the cache: the report is not a mark the plugin holds
                    plan_store.append(name, {"ev": "late-refused", "step": _step_of(name, line["step"]), "value": line.get("ev"),
                                             "sid": line.get("sid"), "why": why[:SHORT]})
                except Exception as e:
                    state.log("playbook", "%s late refusal line: %r" % (name, e))
                if curator:
                    try:
                        from . import plan_handover
                        plan_handover.to_actor(cfg, curator, plan_links.say(cfg, name, "[curator] " + msg))
                    except Exception as e:  # a notice never undoes the pass
                        state.log("playbook", "%s late refusal notice: %r" % (name, e))
            else:
                keep.append(line)
                blocked.add(key)
        if keep != held or changed:
            _outbox_write(name, keep)
    return taken


def visible(name: str, recs: List[dict]) -> List[dict]:
    """The journal lines a fold of a plugin run reads: a mark written while the plugin could not be asked, and still waiting in the
    outbox or refused by the plugin, is not one the plugin holds — the next step and the hand-over do not follow it."""
    if authority(name) != "plugin":
        return recs
    unsent = {i for i in _read(name).get("unsent") or [] if isinstance(i, int)}  # lines a mirror that turned out to be refused never delivered
    if unsent:
        recs = [r for i, r in enumerate(recs) if i not in unsent]
    waiting = {(str(x.get("step")), x.get("ev"), x.get("sid")) for x in _outbox(name)}
    refused = {(str(r.get("step")), r.get("value"), r.get("sid")) for r in recs if r.get("ev") == "late-refused"}
    return [r for r in recs if not (r.get("outbox") and (str(r.get("step")), r.get("ev"), r.get("sid")) in waiting | refused)]


def write_through(cfg: dict, name: str, rec: dict) -> Optional[dict]:
    """The mark of a plugin run goes to the plugin before anything is written here: its answer ({"event", "fold", "dup"}) or None
    when a report was kept in the outbox because the plugin could not be asked. A refusal, and a start (or any act that is not a
    report) with no plugin to ask, is a MarkError and nothing is written."""
    run = run_id(name)
    if not run:
        raise MarkError("%s has no run to write through" % name)
    curator = curator_of(name)
    flush(cfg, name, curator)  # an earlier report goes first: the plugin judges a mark against the marks before it
    res = bridge.api(cfg, "POST", MARKS % run, json.dumps(_mark_body(rec)), timeout=TIMEOUT, grace=GRACE)
    if res.ok:
        answer = res.json()
        if isinstance(answer, dict) and isinstance(answer.get("event"), dict):
            return answer
        raise MarkError("the plugin's answer is not understood: %.200s" % res.out.strip())
    if res.kind == "client":
        raise MarkError(_reason(res))
    if rec["ev"] in REPORTS:
        line = dict(_mark_body(rec, late=True), run=run, sender=bridge.sender(cfg))
        _outbox_add(name, line)
        _say("the plugin is not reachable (%s): the mark of step %s is kept in the outbox and is sent when it answers" % (res.reason(), rec["step"]))
        return None
    raise MarkError("the plugin is not reachable (%s): step %s is not %s — no step of a run of the plugin runs without its journal" % (
        res.reason(), rec["step"], {"start": "started", "take": "taken"}.get(rec["ev"], "marked")))


def curator_of(name: str) -> str:
    try:
        return (plan_store.read(name)[1] or {}).get("curator") or ""
    except Exception:  # a plan that cannot be read has no curator to tell
        return ""


def route_mark(name: str, rec: dict) -> dict:
    """What `plan_store.append` does with a mark of a shared playbook: for a run of the plugin the line goes through the plugin and
    the cache line carries what the plugin wrote (its digests, its time, the actor it recorded); for a local run the plugin is asked
    to adopt it first, quietly, and the line is the local one when it cannot. Raises MarkError."""
    from . import config
    cfg = remembered() or config.load()
    if authority(name) != "plugin":
        maybe_adopt(cfg, name)
        if authority(name) != "plugin":
            return rec
    answer = write_through(cfg, name, rec)
    if answer is None:
        return dict(rec, outbox=True)
    ev = answer["event"]
    out = dict(rec, sha=ev.get("sha") or rec.get("sha"), sfp=ev.get("sfp") or rec.get("sfp"), plugin_seq=answer.get("seq"))
    if isinstance(ev.get("ts"), (int, float)):
        out["ts"] = ev["ts"]
    if ev.get("by"):
        out["by"] = ev["by"]
    if ev.get("as"):
        out["as"] = ev["as"]
    for k in ("attempt", "round", "value", "why"):
        if ev.get(k) not in (None, "", 0):
            out[k] = ev[k]
    return out


def local_fold(name: str) -> Optional[dict]:
    """The local fold as the plugin compares it: the agreement digest, the mark per step, who holds a started step and since when."""
    from . import plan
    try:
        text, p, sha, st = plan.load(name)
    except ValueError:
        return None
    if not st.get("current"):
        return None
    return {"agreed_sha": (st["agreed"] or {}).get("sha") or "",
            "marks": {str(k): v for k, v in st["marks"].items()},
            "holder": {str(k): {"by": h.get("by") or "", "as": h.get("as") or ""} for k, h in st["holder"].items()},
            "started": {str(k): float(v) for k, v in st["started"].items() if st["marks"].get(k) in ("run", "rollback")},
            "rounds": {str(k): v for k, v in st["rounds"].items()}, "decided": {str(k): v for k, v in st["decided"].items()}}


def adopt(cfg: dict, name: str, flush_mirror: bool = True) -> Tuple[bool, str]:
    """Ask the plugin to make the local run its own: it folds the lines it holds, compares the marks per step and the agreement
    digest with the local fold sent here, and flips the run when they are equal. (True, the words) or (False, the reason)."""
    from . import plan_share
    if not plan_share.is_shared(name):
        return False, "%s is not shared: only a shared playbook has a plugin to adopt its run" % name
    if authority(name) == "plugin":
        return True, "%s: the run is the plugin's already" % name
    if flush_mirror:
        mirror(cfg, name, force=True)  # the plugin folds the lines it holds: it must hold every line of the journal
    recs, st = plan_store.journal(name), _read(name)
    if not recs or not isinstance(st.get("run"), str):
        return False, "%s has no run to adopt: nothing was mirrored yet" % name
    if _int(st.get("acked"), 0) < len(recs):
        return False, "the plugin has not taken all of the journal (%d of %d lines not taken): its fold would differ; try again when it answers" % (
            len(recs) - _int(st.get("acked"), 0), len(recs))
    fold = local_fold(name)
    if fold is None:
        return False, "%s is not agreed at its current content: only an agreed run is adopted" % name
    res = bridge.api(cfg, "POST", ADOPT % st["run"], json.dumps({"fold": fold}), timeout=30)
    if not res.ok:
        st["adopt_failed_at"] = state.now()
        _write(name, st)
        return False, _reason(res)
    st = _read(name)
    st["authority"], st["adopted_at"] = "plugin", state.now()
    st.pop("adopt_failed_at", None)
    _write(name, st)
    state.log("playbook", "%s: run %s adopted by the plugin" % (name, st["run"]))
    return True, "%s: run %s is the plugin's now — its marks are written through the plugin, the local journal is a cache" % (name, st["run"])


def maybe_adopt(cfg: dict, name: str) -> None:
    """The next write of a shared playbook asks the plugin to adopt its run first; a refusal or a plugin that does not answer is not
    said (the local journal goes on deciding) and is not asked again for ADOPT_BACKOFF seconds."""
    try:
        from . import plan_share
        st = _read(name)
        if not plan_share.is_shared(name) or not isinstance(st.get("run"), str) or not st.get("authority_known"):
            return  # a plugin whose answers do not name the authority of a run has no adoption to ask for
        failed = st.get("adopt_failed_at") if isinstance(st.get("adopt_failed_at"), (int, float)) else 0
        if 0 <= state.now() - failed < ADOPT_BACKOFF:
            return
        ok, why = adopt(cfg, name, flush_mirror=False)  # the append before this write mirrored what it could
        if not ok:
            state.log("playbook", "%s: not adopted: %s" % (name, why))
            st = _read(name)
            if isinstance(st.get("run"), str):
                st["adopt_failed_at"] = state.now()
                _write(name, st)
    except Exception as e:  # an adoption never stops a local write
        state.log("playbook", "%s adopt: %r" % (name, e))
