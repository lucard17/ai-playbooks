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
"""

from __future__ import annotations

import json
import os
import re
import secrets
import sys
import time
from typing import List, Optional

from . import bridge, plan_store, state

ROUTE = "/api/v1/playbooks/%s/runs/%s/events"
FILE = "run.json"
BATCH = 200               # lines in one request (the plugin takes 500)
TIMEOUT = 3               # seconds `aimost api` is told to wait; the process gets GRACE more. An append has one deadline of
GRACE = 2                 # TIMEOUT + GRACE for all its requests (the rest goes with `watch` and `share`)
TURNS = 100               # requests one `watch` or `share` may send
BUDGET = 1 << 20          # bytes of one request's body (the plugin takes 2 MiB)
BACKOFF = 30              # seconds after a failure during which an append does not try again (watch and share always try)
SHORT, LONG = 200, 4000   # the plugin's limits of a short field and of a proof or a reason
CONTROL = re.compile("[\x00-\x08\x0b-\x1f\x7f]")
FIELDS = ("ev", "step", "by", "sid", "sha", "sfp", "via", "as", "value", "proof", "why", "what", "how", "t")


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
