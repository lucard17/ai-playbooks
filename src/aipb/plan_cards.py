"""The cards a playbook has open in its chat thread (the agreement, a person's step), their reminders, and the summary of
what changed in a plan after it was agreed (playbook spec: "An unanswered card is reminded once an hour").

  {data}/playbooks/<name>/cards.json   {"agree#<id>" | "step:<n>#<id>": {"sha", "asked", "until", "reminded", "to": [logins],
                                         "pid", "pstart", "pns"}}

The `ask` call that posts a card waits for the press; it records the card when it posts (with its own process id, start
time and pid namespace) and closes only its own record when it ends. A card whose process is gone (a killed `ask` never closes it) is dropped.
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
import re
import uuid
from typing import List, Optional, Tuple

from . import bridge, plan_store, state
from .lang import say as tr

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


def _pns() -> str:
    """The pid namespace of this process ("" when the system does not say): a pid means something only inside it."""
    try:
        return os.readlink("/proc/self/ns/pid")
    except OSError:
        return ""


def _pstart(pid: int) -> str:
    """The start time (clock ticks since boot) of a process from /proc/<pid>/stat, "" when it does not exist (or there is no
    /proc): a pid alone is reused, the pid with its start time is not."""
    try:
        with open("/proc/%d/stat" % pid, "rb") as f:
            # the command name may hold any bytes: decode loosely; field 22 follows the command's closing bracket
            return f.read().decode("utf-8", "replace").rsplit(")", 1)[1].split()[19]
    except (OSError, IndexError, ValueError):
        return ""


def _asking(c: dict) -> bool:
    """The process that posted the card still exists (this machine). A card without a pid (an older record) counts as alive;
    so does a card of another pid namespace (a container): its pid says nothing here, the card's end decides."""
    pid = c.get("pid")
    if not isinstance(pid, int):
        return True
    if c.get("pns") and _pns() and c["pns"] != _pns():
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
                         "pid": os.getpid(), "pstart": _pstart(os.getpid()), "pns": _pns()}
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


def _text(cfg: dict, name: str, key: str, c: dict, plan: dict, now: float) -> str:
    key = base(key)
    who = ", ".join("@" + x for x in c.get("to") or [])
    hours = max(1, int((now - float(c.get("asked") or now)) // HOUR))
    if key == "agree":
        return tr(cfg, "remind.agree", name, who or tr(cfg, "remind.approvers"), hours)
    s = next(x for x in plan["steps"] if str(x["num"]) == key.split(":", 1)[1])
    return tr(cfg, "remind.step", name, s["num"], s["what"], who or s["who"], hours)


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
            p = bridge.post(cfg, _text(cfg, name, key, c, plan, now), thread=root)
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


def _pairs(name: str, text: str, st: dict) -> List[Tuple[str, str, object, object]]:
    """[(file key, what, agreed text | None, text now | None)] of what differs from the agreed plan; None — the text was not
    kept. Keys and words only: no path of the machine reaches a chat."""
    agreed = st.get("agreed")
    if not agreed or st["current"]:
        return []
    copy = plan_store.agreed_copy(name, agreed.get("sha"), agreed.get("files"))
    src = plan_store.source(name)
    if not src:
        return [("plan.md", "changed", copy.get("plan.md"), text)]
    from . import plan_source
    now = plan_source.texts(src)
    return [(k, w, copy.get(k), now.get(k)) if k in copy and k in now else (k, w, None, None)
            for k, w in plan_source.changed_keys(src, agreed)]


def changes(name: str, text: str, st: dict, cfg: Optional[dict] = None) -> str:
    """What differs from the agreed plan, one `file: N changed lines (+A -R)` per file ("; "-joined); only the file
    names where the agreed text was not kept. "" — nothing changed (or never agreed)."""
    out = []
    for k, _, old, new in _pairs(name, text, st):
        a, r = _counts(old, new) if old is not None and new is not None else (0, 0)
        out.append(tr(cfg, "changes.file", k, a + r, a, r) if old is not None and new is not None else k)
    return "; ".join(out)


def summary(name: str, text: str, st: dict, cfg: Optional[dict] = None) -> str:
    """The one line of a card for a changed plan: `plan changed: N files (a, b), +A -R`; the counts are of the files whose
    agreed text was kept. "" — nothing changed."""
    pairs = _pairs(name, text, st)
    if not pairs:
        return ""
    plus = minus = 0
    kept = False
    for _, _, old, new in pairs:
        if old is not None and new is not None:
            a, r = _counts(old, new)
            plus, minus, kept = plus + a, minus + r, True
    return tr(cfg, "summary.one" if len(pairs) == 1 else "summary.many", len(pairs), ", ".join(k for k, *_ in pairs),
              ", +%d -%d" % (plus, minus) if kept else "")


DIFF_MAX = 20
LINE_MAX = 120
SECRET = re.compile(r"\b([A-Za-z0-9_]*(?:TOKEN|KEY|SECRET|PASS)[A-Za-z0-9_]*)\s*[=:]", re.I)


def _shown(line: str, cfg: Optional[dict] = None) -> str:
    """One diff line for a chat: the name of a variable that holds a secret is told as changed, its value never; the rest is
    cut to LINE_MAX characters."""
    m = SECRET.search(line[1:])
    if m:
        return tr(cfg, "diff.secret", m.group(1))
    return line if len(line) <= LINE_MAX else line[:LINE_MAX - 1] + "…"


def diff(name: str, text: str, st: dict, cfg: Optional[dict] = None) -> List[str]:
    """The changed lines of the plan (`-old`, `+new`; a file other than plan.md is led by its `<key>:` line), masked and cut
    by `_shown`; at most DIFF_MAX of them, then only how many more there are."""
    out: List[str] = []
    for k, _, old, new in _pairs(name, text, st):
        if old is None or new is None:
            continue
        lines = [l for l in list(difflib.unified_diff(old.splitlines(), new.splitlines(), lineterm="", n=0))[2:]
                 if l[:1] in ("+", "-")]
        out += ([k + ":"] if k != "plan.md" else []) + [_shown(l, cfg) for l in lines]
    tail = tr(cfg, "diff.secret", "").lstrip()  # one "NAME changed" for a run of lines of one secret
    shown = [l for i, l in enumerate(out) if not i or l != out[i - 1] or not l.endswith(" " + tail)]
    if len(shown) > DIFF_MAX:
        return shown[:DIFF_MAX] + [tr(cfg, "diff.more", len(shown) - DIFF_MAX)]
    return shown


NEUTRAL_HYPHEN = "\u2010"
_FLAG = re.compile(r"(?<![\w/.-])(-{1,2})(?=[a-zA-Z])")
_EXE = (r"glab|gh|git|ssh|scp|rsync|docker|podman|ansible-playbook|ansible|systemctl|journalctl|psql|mysql|curl|wget|bash|"
        r"sh|zsh|python3?|npm|npx|make|sudo|rm|mv|cp|cd|kill|pkill|terraform|tofu|kubectl|helm|jq|sed|awk|aimost|mmctl")
_LEADS = re.compile(r"(?:" + _EXE + r"|(?:[\w./~-]*/)?bin/[\w.-]+)(?=[ \t]+[^\s`])")  # a field that starts like a command


def say(text: str, limit: int) -> str:
    """A card field as ai-most 0.2.1 accepts it (`aimost confirm`): one line, at most `limit` characters, and nothing that
    reads as a command — a flag such as `-a` or `--why` gets a typographic hyphen, `&&` is spelled out, and the marks that
    start a command (a back-tick, `;`, `|`, `$(`) become plain ones. Applied to every field a plan's own words reach."""
    t = " ".join(str(text).split())
    for a, b in (("&&", "and then"), ("`", "'"), (";", ","), ("|", "/"), ("$(", "$ (")):
        t = t.replace(a, b)
    t = _FLAG.sub(lambda m: NEUTRAL_HYPHEN * len(m.group(1)), t)  # last: the words put in above may start a flag too
    if _LEADS.match(t):  # "make the disk bigger" reads as a command at the start of a field
        t = "Task: " + t
    return t if len(t) <= limit else t[:limit - 1].rstrip() + "…"


def fit(spec: dict, cfg: Optional[dict] = None) -> dict:
    """The card's description made acceptable to `aimost confirm`: each field cut to its limit and cleared of command-like
    text; more than 7 steps are folded into a count line."""
    limits = {"do": 160, "why": 300, "keeps": 300, "rollback": 300}
    out = {k: say(v, limits[k]) if k in limits else v for k, v in spec.items()}
    steps = [say(x, 200) for x in spec.get("steps") or []]
    if len(steps) > 7:
        steps = steps[:6] + [tr(cfg, "fit.more", len(steps) - 6)]
    out["steps"] = steps
    return out
