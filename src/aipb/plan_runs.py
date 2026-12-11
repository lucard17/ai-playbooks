"""The mirror of a shared playbook's runs (playbook-mattermost, stage 3a): every line of the local journal goes to the plugin,
so that its page shows who did what, when, with which proof.

The local journal stays the authority. This module only reports: nothing a local command decides reads anything from here, and
nothing here changes an exit code, raises, or waits long — a plugin that is not there, a refusal, a network failure each cost one
line on standard error, and the lines not yet taken are sent again on the next append, on `aipb playbook watch`, or on `share`.

  {data}/playbooks/<name>/run.json   {"run": id, "acked": n, "failed_at": t}

The run id is made once per journal. `acked` is how many lines of the journal the plugin has taken: the seq of a line is its
index in the journal (the lines that parse; a line that does not is never counted, and a journal is only appended to). The
plugin takes a line again with the same seq and the same content as a no-op; a gap is answered with the next seq it expects.
"""

from __future__ import annotations

import json
import os
import re
import secrets
import sys
from typing import List, Optional

from . import bridge, plan_store, state

ROUTE = "/api/v1/playbooks/%s/runs/%s/events"
FILE = "run.json"
BATCH = 200               # lines in one request (the plugin takes 500)
TIMEOUT = 3               # seconds `aimost api` is told to wait; the process gets GRACE more: a mark waits at most TIMEOUT + GRACE
GRACE = 2                 # for the mirror, and only for one request (the rest goes with `watch` and `share`)
TURNS = 100               # requests one `watch` or `share` may send
BACKOFF = 30              # seconds after a failure during which an append does not try again (watch and share always try)
SHORT, LONG = 200, 4000   # the plugin's limits of a short field and of a proof or a reason
CONTROL = re.compile("[\x00-\x08\x0b-\x1f\x7f]")
FIELDS = ("ev", "step", "by", "sid", "sha", "sfp", "via", "as", "value", "proof", "why", "what", "how", "t")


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


def _new_run() -> dict:
    return {"run": secrets.token_hex(8), "acked": 0, "failed_at": 0}


def mirror(cfg: dict, name: str, force: bool = False) -> int:
    """Send the journal lines the plugin has not taken to it; returns how many it took now. Never raises. A playbook that is
    not shared is not touched. Without `force` (an append) a recent failure is waited out and at most one request is made;
    with it (`watch`, `share`) the back-off is ignored and the whole journal goes, a request at a time."""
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


def _send(cfg: dict, name: str, version: int, force: bool) -> int:
    recs: List[dict] = plan_store.journal(name)
    st = _read(name)
    acked = st.get("acked") if isinstance(st.get("acked"), int) and not isinstance(st.get("acked"), bool) else 0
    if not isinstance(st.get("run"), str) or acked > len(recs) or acked < 0:
        st, acked = _new_run(), 0  # no run yet, or a journal that is shorter than what was sent (it was replaced)
    st["acked"] = acked
    if acked >= len(recs):
        if _read(name) != st:
            _write(name, st)
        return 0
    failed = st.get("failed_at") if isinstance(st.get("failed_at"), (int, float)) else 0
    if not force and 0 <= state.now() - failed < BACKOFF:
        return 0
    taken, turns = 0, 0
    while st["acked"] < len(recs) and turns < (TURNS if force else 2):
        turns += 1
        batch = [wire(i, recs[i]) for i in range(st["acked"], min(len(recs), st["acked"] + BATCH))]
        res = bridge.api(cfg, "POST", ROUTE % (name, st["run"]), json.dumps({"version": version, "events": batch}), timeout=TIMEOUT, grace=GRACE)
        answer = res.json()
        if res.ok and isinstance(answer, dict) and isinstance(answer.get("next"), int):
            before, st["acked"] = st["acked"], max(0, min(answer["next"], len(recs)))
            taken += max(0, st["acked"] - before)
            st["failed_at"], st["noted"] = 0, ""
            if not force:
                break  # an append sends one batch; the rest goes with `watch` or the next append
            continue
        reason = answer.get("reason") if isinstance(answer, dict) else None
        if res.kind == "client" and reason == "gap" and isinstance(answer.get("next"), int) and 0 <= answer["next"] < len(recs) \
                and answer["next"] != st["acked"]:
            st["acked"] = answer["next"]  # the plugin expects an earlier line (or a later one): send from there
            continue
        if res.kind == "client" and reason in ("conflict", "other-playbook"):
            # the plugin holds other lines under these places: the journal was replaced since — this is another execution
            state.log("playbook", "%s runs: %s under run %s; a new run is started" % (name, reason, st["run"]))
            _say("%s: the plugin holds other lines under this run (%s) — the rest goes to a new run" % (name, reason))
            st = dict(_new_run(), failed_at=0)
            continue
        state.log("playbook", "%s runs: %s: %s" % (name, res.kind, res.reason()))
        if res.kind in ("none", "old") and st.get("noted") == res.kind:
            pass  # no ai-most to send to: said once, not at every attempt
        else:
            _say("%s: the run was not mirrored — %s (it will be sent again)" % (name, res.reason()))
            st["noted"] = res.kind if res.kind in ("none", "old") else ""
        st["failed_at"] = state.now()
        break
    else:
        if st["acked"] < len(recs) and force:
            st["failed_at"] = state.now()
    _write(name, st)
    return taken
