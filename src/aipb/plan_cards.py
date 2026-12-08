"""The cards a playbook has open in its chat thread (the agreement, a person's step), their reminders, and the summary of
what changed in a plan after it was agreed (playbook spec: "An unanswered card is reminded once an hour").

  {data}/playbooks/<name>/cards.json   {"agree#<id>" | "step:<n>#<id>": {"sha", "asked", "until", "reminded", "to": [logins],
                                         "pid", "pstart"}}

The `ask` call that posts a card waits for the press; it records the card when it posts (with its own process id and start
time) and closes only its own record when it ends. A card whose process is gone (a killed `ask` never closes it) is dropped.
`aipb playbook watch` (the timer's pass) reads the file: one reminder post per card per interval, recorded only when the
post succeeded. A card past its end, or no longer valid (the plan is agreed, the step is not waiting, the digest differs),
is dropped. No daemon: the timer run is the only clock.
"""

from __future__ import annotations

import contextlib
import difflib
import fcntl
import json
import os
import uuid
from typing import List, Tuple

from . import bridge, plan_store, state

DAY = 86400
HOUR = 3600


def remind_after(cfg: dict) -> float:
    """Seconds an unanswered card waits before a reminder, and between reminders (`playbook.remind_after`)."""
    return float((cfg.get("playbook") or {}).get("remind_after") or HOUR)


def card_timeout(cfg: dict) -> float:
    """The press window of the agreement card and of a person's card (`playbook.card_timeout`, else `playbook.ask_timeout`,
    else a day — longer than a reminder interval, so that a reminder can come before the card ends)."""
    pb = cfg.get("playbook") or {}
    return float(pb.get("card_timeout") or pb.get("ask_timeout") or DAY)


@contextlib.contextmanager
def _locked(name: str):
    os.makedirs(plan_store.path(name), mode=0o700, exist_ok=True)
    with open(plan_store.path(name, ".cards.lock"), "a") as f:
        fcntl.flock(f, fcntl.LOCK_EX)
        try:
            yield
        finally:
            fcntl.flock(f, fcntl.LOCK_UN)


def _read(name: str) -> dict:
    try:
        with open(plan_store.path(name, "cards.json"), encoding="utf-8") as f:
            data = json.load(f)
    except (OSError, ValueError):
        return {}
    return data if isinstance(data, dict) else {}


def _write(name: str, data: dict) -> None:
    p = plan_store.path(name, "cards.json")
    with open(p + ".tmp", "w", encoding="utf-8") as f:
        json.dump(data, f, ensure_ascii=False)
    os.replace(p + ".tmp", p)


def cards(name: str) -> dict:
    with _locked(name):
        return _read(name)


def _pstart(pid: int) -> str:
    """The start time (clock ticks since boot) of a process from /proc/<pid>/stat, "" when it does not exist (or there is no
    /proc): a pid alone is reused, the pid with its start time is not."""
    try:
        with open("/proc/%d/stat" % pid, encoding="utf-8") as f:
            return f.read().rsplit(")", 1)[1].split()[19]  # field 22, after the command's closing bracket
    except (OSError, IndexError, ValueError):
        return ""


def _asking(c: dict) -> bool:
    """The process that posted the card still exists (this machine). A card without a pid (an older record) counts as alive."""
    pid = c.get("pid")
    if not isinstance(pid, int):
        return True
    started = _pstart(pid)
    if started or c.get("pstart"):
        return bool(started) and started == c.get("pstart")
    try:  # no /proc: only the pid can be asked
        os.kill(pid, 0)
    except ProcessLookupError:
        return False
    except OSError:
        pass
    return True


def base(key: str) -> str:
    """The kind of a card record's key: `agree` or `step:<n>` (the id after `#` tells two asks of one plan apart)."""
    return key.split("#", 1)[0]


def open_card(name: str, key: str, sha: str, until: float, to: List[str]) -> str:
    """Record a card; returns the record's key (`<key>#<id>`) for `close_card` — two asks of one plan keep two records."""
    rec_key = "%s#%s" % (key, uuid.uuid4().hex[:8])
    with _locked(name):
        data = _read(name)
        data[rec_key] = {"sha": sha, "asked": state.now(), "until": until, "reminded": 0, "to": list(to),
                         "pid": os.getpid(), "pstart": _pstart(os.getpid())}
        _write(name, data)
    return rec_key


def close_card(name: str, key: str) -> None:
    with _locked(name):
        data = _read(name)
        if data.pop(key, None) is not None:
            _write(name, data)


def is_open(name: str, key: str, sha: str) -> bool:
    return any(base(k) == key and c.get("sha") == sha and float(c.get("until") or 0) > state.now() and _asking(c)
               for k, c in cards(name).items() if isinstance(c, dict))


def _valid(c: dict, key: str, plan: dict, st: dict, sha: str) -> bool:
    if float(c.get("until") or 0) <= state.now() or c.get("sha") != sha or not _asking(c):
        return False
    key = base(key)
    if key == "agree":
        return not st["current"]
    s = next((x for x in plan["steps"] if str(x["num"]) == key.split(":", 1)[1]), None)
    return bool(s) and st["current"] and st["marks"][s["num"]] == "wait"


def _text(name: str, key: str, c: dict, plan: dict, now: float) -> str:
    key = base(key)
    who = ", ".join("@" + x for x in c.get("to") or [])
    hours = max(1, int((now - float(c.get("asked") or now)) // HOUR))
    if key == "agree":
        return ("reminder: playbook %s waits for the agreement of %s — press the card above (asked %dh ago)."
                % (name, who or "its approvers", hours))
    s = next(x for x in plan["steps"] if str(x["num"]) == key.split(":", 1)[1])
    return ("reminder: playbook %s, step %s «%s» waits for %s — press Done or Cannot on the card above (asked %dh ago)."
            % (name, s["num"], s["what"], who or s["who"], hours))


def remind(cfg: dict, name: str, plan: dict, st: dict, sha: str, root: str) -> List[Tuple[str, str, str]]:
    """One pass over the open cards of a playbook: drop the dead ones, post a reminder into the thread for each card
    unanswered for the interval. Returns [("reminder", key, "aimost")]."""
    out: List[Tuple[str, str, str]] = []
    now, interval = state.now(), remind_after(cfg)
    with _locked(name):
        data = _read(name)
        before = json.dumps(data, sort_keys=True)
        for key, c in list(data.items()):
            if not isinstance(c, dict) or not _valid(c, key, plan, st, sha):
                del data[key]
                continue
            if now - max(float(c.get("asked") or 0), float(c.get("reminded") or 0)) < interval or not root:
                continue
            p = bridge.post(cfg, _text(name, key, c, plan, now), thread=root)
            if p is not None and p.returncode == 0:  # a failed post is not recorded: the next pass tries again
                c["reminded"] = now
                out.append(("reminder", base(key), "aimost"))
            else:
                state.log("playbook", "%s reminder %s: the post did not succeed — will retry" % (name, key))
        if json.dumps(data, sort_keys=True) != before:
            _write(name, data)
    return out


def _counts(old: str, new: str) -> Tuple[int, int]:
    added = removed = 0
    for tag, i1, i2, j1, j2 in difflib.SequenceMatcher(None, old.splitlines(), new.splitlines(), autojunk=False).get_opcodes():
        if tag != "equal":
            removed += i2 - i1
            added += j2 - j1
    return added, removed


def _line(label: str, old, new) -> str:
    if old is None or new is None:
        return label
    a, r = _counts(old, new)
    return "%s: %d changed lines (+%d -%d)" % (label, a + r, a, r)


def _pairs(name: str, text: str, st: dict) -> List[Tuple[str, object, object]]:
    """[(label, agreed text | None, text now | None)] of what differs from the agreed plan; None — the text was not kept."""
    agreed = st.get("agreed")
    if not agreed or st["current"]:
        return []
    copy = plan_store.agreed_copy(name, agreed.get("sha"), agreed.get("files"))
    src = plan_store.source(name)
    if not src:
        return [("plan.md", copy.get("plan.md"), text)]
    from . import plan_source
    now = plan_source.texts(src)
    out = []
    for w in plan_source.changed(src, agreed):
        key = w.split(" ")[0]
        out.append((w, copy.get(key), now.get(key)) if key in copy and key in now else (w, None, None))
    return out


def changes(name: str, text: str, st: dict) -> str:
    """What differs from the agreed plan, one `file: N changed lines (+A -R)` per file ("; "-joined); only the file
    names where the agreed text was not kept. "" — nothing changed (or never agreed)."""
    return "; ".join(_line(*x) for x in _pairs(name, text, st))


DIFF_MAX = 20


def diff(name: str, text: str, st: dict) -> List[str]:
    """The changed lines (`-old`, `+new`; a case file's lines follow its `<file>:` line) when they are at most DIFF_MAX
    in all; more — [] (the count of `changes` says it)."""
    out: List[str] = []
    n = 0
    for label, old, new in _pairs(name, text, st):
        if old is None or new is None:
            continue
        lines = [l for l in list(difflib.unified_diff(old.splitlines(), new.splitlines(), lineterm="", n=0))[2:]
                 if l[:1] in ("+", "-")]
        n += len(lines)
        if n > DIFF_MAX:
            return []
        out += ([label.split(" ")[0] + ":"] if label != "plan.md" else []) + lines
    return out
