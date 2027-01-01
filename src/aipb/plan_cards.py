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
import shutil
import signal
import subprocess
import sys
import time
import types
import uuid
from typing import List, Optional, Tuple

from . import bridge, plan_links, plan_store, state
from .ascii_re import WHITE
from .lang import say as tr

DAY = 86400
HOUR = 3600


def remind_after(cfg: dict) -> float:
    """Seconds an unanswered card waits before a reminder, and between reminders (`playbook.remind_after`)."""
    return float((cfg.get("playbook") or {}).get("remind_after") or HOUR)


WEEK = 7 * DAY  # the longest life ai-most gives a card (`aimost confirm --help`)


CARD_LIFE_MIN = 60  # a setting gives a card at least a minute to live


def clamp_life(seconds: float) -> int:
    """A card's life in whole seconds, as sent: at least a second (what is left of a card that went up again after another person's
    press), at most a week (ai-most refuses a `ttl` outside that)."""
    return int(min(WEEK, max(1, seconds)))


def setting_life(value: object, default: float) -> float:
    """A life a setting names, in seconds: a number from a minute up, else `default` (a slip such as 30 or "soon" is no wish for a card
    that dies at once)."""
    if not isinstance(value, (int, float)) or not value >= CARD_LIFE_MIN:
        return default
    return float(value)


def life(cfg: dict, plan: dict, kind: str, step: Optional[dict] = None, fallback: Optional[float] = None) -> int:
    """How long a card can be pressed, in seconds: what the plan says, else the configuration (`fallback`, else `card_timeout`).
    `agree` — `Agree within:`; `go` — `Go within:`; `step` — the step's own `within:`, else `Go within:`."""
    from . import plan_format
    keys = {"agree": [("agree_within", plan)], "go": [("go_within", plan)],
            "step": [("within", step or {}), ("go_within", plan)]}[kind]
    for key, src in keys:
        n = plan_format.seconds(src.get(key) or "")
        if n:
            return clamp_life(n)
    return clamp_life(card_timeout(cfg) if fallback is None else fallback)  # both already hold a setting of a minute or more


def with_ttl(spec: dict, seconds: float) -> dict:
    """The spec as it is sent: a copy that holds the card's `ttl` (without one ai-most closes the card after its own 15 minutes)."""
    return dict(spec, ttl=clamp_life(seconds))


def card_timeout(cfg: dict) -> float:
    """The press window of a card when the plan says none (`playbook.card_timeout`, else `playbook.ask_timeout`, else two hours).
    A reminder comes inside it: at `remind_after`, or at half the window when that is shorter."""
    pb = cfg.get("playbook") or {}
    wish = pb.get("card_timeout") if pb.get("card_timeout") is not None else pb.get("ask_timeout")
    return setting_life(wish, 2 * HOUR)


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


def open_card(name: str, key: str, sha: str, until: float, to: List[str], pid: int = 0) -> str:
    """Record a card; returns the record's key (`<key>#<id>`) for `close_card` — two asks of one plan keep two records.
    `pid` — the process that waits for the press when it is not this one (the timer pass orders the card from a child)."""
    rec_key = "%s#%s" % (key, uuid.uuid4().hex[:8])
    pid = pid or os.getpid()
    with _locked(name):
        data = _read(name)
        data[rec_key] = {"sha": sha, "asked": state.now(), "until": until, "reminded": 0, "to": list(to),
                         "pid": pid, "pstart": _pstart(pid), "pns": _pns()}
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


def _user_manager() -> bool:
    """`systemd-run` exists and a systemd user manager can be reached (its bus socket is there)."""
    if not shutil.which("systemd-run"):
        return False
    rt = os.environ.get("XDG_RUNTIME_DIR") or ""
    return bool(os.environ.get("DBUS_SESSION_BUS_ADDRESS")) or (bool(rt) and os.path.exists(os.path.join(rt, "bus")))


SYSTEMD_RUN_WAIT = 10.0  # seconds `systemd-run` is given to queue the job
MAINPID_WAIT = 3.0       # seconds the started service is given to show its main process
ENV_KEEP = ("PATH", "HOME", "LANG", "XDG_RUNTIME_DIR", "XDG_STATE_HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "AIMOST_ROLE")


def unit_name(name: str, n: str, rec_key: str) -> str:
    """The transient unit of an ask (without `.service`): the plan part is cut, systemd limits a unit name to 255 characters."""
    clean = lambda x, k: re.sub(r"[^A-Za-z0-9_.-]", "_", str(x))[:k]
    return "aipb-ask-%s-%s-%s" % (clean(name, 60), clean(n, 30), rec_key.rsplit("#", 1)[-1])


def _ask_env(rec_key: str) -> dict:
    """What the ask needs and a service does not inherit: the record, the package, and the environment that finds its
    state, config, ai-most and its role."""
    src = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
    env = {k: v for k, v in os.environ.items() if k in ENV_KEEP or k.startswith("AIPB_")}
    env["AIPB_CARD"] = rec_key
    env["PYTHONPATH"] = os.pathsep.join([src] + ([os.environ["PYTHONPATH"]] if os.environ.get("PYTHONPATH") else []))
    return env


def _ask_cmd(name: str, n: str) -> List[str]:
    return [sys.executable, "-m", "aipb", "playbook", "ask", name, str(n)]


def _systemd_ask(name: str, n: str, rec_key: str, env: dict, log) -> int:
    """Start the ask as a transient user SERVICE and return its main pid, 0 when that did not work (the caller then starts a
    plain process). The timer's oneshot service has the default `KillMode=control-group`: whatever stays in its cgroup dies
    when the pass ends, and `start_new_session` does not leave the cgroup, so the ask is queued with the user manager and
    lives in a unit of its own. `systemd-run` without `--scope` returns its own code (the job is queued or not) — the ask's
    exit code never mixes into it. A service's main process is made a session leader by systemd, so `stop_ask`'s group check
    holds for it."""
    unit = unit_name(name, n, rec_key)
    argv = ["systemd-run", "--user", "--collect", "--no-block", "--quiet", "--unit", unit,
            "-p", "StandardOutput=append:" + log, "-p", "StandardError=append:" + log]
    for k, v in sorted(env.items()):
        argv += ["-E", "%s=%s" % (k, v)]
    argv += ["--"] + _ask_cmd(name, n)

    def stop():
        try:
            subprocess.run(["systemctl", "--user", "stop", unit + ".service"], stdin=subprocess.DEVNULL,
                           stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=5)
        except (OSError, subprocess.SubprocessError):
            pass
    try:
        r = subprocess.run(argv, stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
                           timeout=SYSTEMD_RUN_WAIT)
    except subprocess.TimeoutExpired:
        stop()  # the job may have been queued after all: one ask must run
        state.log("playbook", "%s step %s: systemd-run did not answer — the ask is started as a plain process" % (name, n))
        return 0
    except OSError:
        return 0
    if r.returncode != 0:
        state.log("playbook", "%s step %s: systemd-run failed (code %s) — the ask is started as a plain process"
                  % (name, n, r.returncode))
        return 0
    deadline = time.monotonic() + MAINPID_WAIT
    while True:
        try:
            out = subprocess.run(["systemctl", "--user", "show", "-p", "MainPID", "--value", unit + ".service"],
                                 stdin=subprocess.DEVNULL, capture_output=True, text=True, timeout=5).stdout.strip()
        except (OSError, subprocess.SubprocessError):
            out = ""
        if out.isdigit() and int(out) > 0:
            return int(out)
        if time.monotonic() >= deadline:
            break
        time.sleep(0.2)
    stop()  # queued but showing no process: end it, so that exactly one ask runs
    state.log("playbook", "%s step %s: the ask service shows no main process — started as a plain process" % (name, n))
    return 0


def spawn_ask(name: str, n: str, rec_key: str):
    """Start `aipb playbook ask <name> <n>` detached: it posts the card and waits for the press (a transient service where a
    user manager is reachable, else — or when that fails — a plain process in a session of its own). Returns an object with
    `pid`. `AIPB_CARD` hands the ask the record made for it, so it opens no second one."""
    env = _ask_env(rec_key)
    log = os.path.join(state.state_dir(), "playbook-ask.log")
    if _user_manager():
        pid = _systemd_ask(name, n, rec_key, env, log)
        if pid:
            return types.SimpleNamespace(pid=pid, unit=unit_name(name, n, rec_key) + ".service")
    with open(log, "ab") as f:
        return subprocess.Popen(_ask_cmd(name, n), env=dict(os.environ, **env), stdin=subprocess.DEVNULL, stdout=f, stderr=f,
                                start_new_session=True, close_fds=True)


_UNIT = re.compile(r"aipb-ask-[A-Za-z0-9_.-]+\.service")


def _our_unit(unit: object) -> bool:
    """A unit name this module could have made: a record is a file, and `systemctl stop` takes patterns (`*`) and options
    (`--system`) — a name that is not exactly of our shape is never passed on."""
    return isinstance(unit, str) and len(unit) <= 255 and _UNIT.fullmatch(unit) is not None


def _systemctl(*args: str) -> str:
    """`systemctl --user <args>` best effort: its output, "" on any failure."""
    try:
        r = subprocess.run(["systemctl", "--user"] + list(args), stdin=subprocess.DEVNULL, capture_output=True, text=True,
                           timeout=5)
        return (r.stdout or "").strip()
    except (OSError, subprocess.SubprocessError):
        return ""


def reconcile(data: dict) -> None:
    """A record that names its unit (written before the child was started) but whose process is gone: the pass that wrote it
    may have been killed after `systemd-run` queued the service. Ask the user manager for that exact unit: a live main process
    is adopted (the record gets its pid, no second card), none — the unit is stopped and the record stays dead, to be dropped."""
    for c in data.values():
        unit = c.get("unit") if isinstance(c, dict) else ""
        if not unit or _asking(c):
            continue
        if not _our_unit(unit):  # not a name of ours (a damaged or altered file): nothing is asked or stopped by it
            c["unit"] = ""
            continue
        out = _systemctl("show", "-p", "MainPID", "--value", "--", unit)
        pid = int(out) if out.isdigit() else 0
        if pid > 1 and _pstart(pid):
            c.update(pid=pid, pstart=_pstart(pid), pns=_pns(), unit=unit)
        else:
            _systemctl("stop", "--", unit)
            c["unit"] = ""


def stop_ask(c: dict) -> bool:
    """End the process behind a card record that is dead letter now (its content is gone): the record's pid is a session
    leader, so its whole group goes — the `aimost confirm` it waits on too. Only a process that is still the recorded one
    (pid + start time, this pid namespace), never this one, never by a name."""
    if _our_unit(c.get("unit")):
        _systemctl("stop", "--", c["unit"])  # the unit by its exact recorded name, whatever the group kill finds
    pid = c.get("pid")
    if not isinstance(pid, int) or pid <= 1 or pid == os.getpid() or not _asking(c) or not c.get("pstart") or \
            (c.get("pns") and c["pns"] != _pns()):
        return False
    try:
        if os.getpgid(pid) != pid:
            return False
        os.killpg(pid, signal.SIGTERM)
    except OSError:
        return False
    return True


def order_step_card(cfg: dict, name: str, n: str, sha: str, who: str, life: Optional[float] = None) -> str:
    """Order the card of a person's step from the timer pass without waiting for the press: a detached `ask` waits and records
    the press; its record is made here with its pid (so nothing is a second card while it lives). "" — not ordered because an
    open card of this step and sha exists; else the record's key. Raises OSError when the child cannot be started."""
    key = "step:%s" % n
    t = card_timeout(cfg) if life is None else life  # the life the card will be sent with (the step's `within:`, the plan's, the config's)
    rec_key = "%s#%s" % (key, uuid.uuid4().hex[:8])
    with _locked(name):  # short: a record that holds this process's pid reserves the card while the child is started
        data = _read(name)
        reconcile(data)
        if any(base(k) == key and c.get("sha") == sha and float(c.get("until") or 0) > state.now() and _asking(c)
               for k, c in data.items() if isinstance(c, dict)):
            _write(name, data)
            return ""
        # the unit's name is known in advance: a pass killed after systemd-run queued the service leaves a record that finds it
        data[rec_key] = {"sha": sha, "asked": state.now(), "until": state.now() + t, "reminded": 0, "to": [who],
                         "pid": os.getpid(), "pstart": _pstart(os.getpid()), "pns": _pns(),
                         "unit": unit_name(name, n, rec_key) + ".service" if _user_manager() else ""}
        _write(name, data)
    try:
        proc = spawn_ask(name, n, rec_key)
    except BaseException:
        close_card(name, rec_key)
        raise
    with _locked(name):
        data = _read(name)
        if rec_key in data:
            data[rec_key].update(pid=proc.pid, pstart=_pstart(proc.pid), unit=getattr(proc, "unit", ""))
            _write(name, data)
    return rec_key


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
    who = ", ".join(at_name(cfg, x) for x in c.get("to") or [])
    hours = max(1, int((now - float(c.get("asked") or now)) // HOUR))
    if key == "agree":
        return tr(cfg, "remind.agree", name, who or tr(cfg, "remind.approvers"), hours)
    s = next(x for x in plan["steps"] if str(x["num"]) == key.split(":", 1)[1])
    return tr(cfg, "remind.step", name, name_of(s), spoken(s), who or who_shown(cfg, s["who"]), hours)


def remind(cfg: dict, name: str, plan: dict, st: dict, sha: str, root: str) -> List[Tuple[str, str, str]]:
    """One pass over the open cards of a playbook: drop the dead ones, post a reminder into the thread for each card
    unanswered for the interval. Returns [("reminder", key, "aimost")]."""
    out: List[Tuple[str, str, str]] = []
    now, interval = state.now(), remind_after(cfg)
    link = plan_links.about(cfg, name)
    with _locked(name):
        data = _read(name)
        reconcile(data)
        before = json.dumps(data, sort_keys=True)
        for key, c in list(data.items()):
            if not isinstance(c, dict) or not _valid(c, key, plan, st, sha):
                if isinstance(c, dict) and c.get("sha") != sha:  # a card of earlier content: its press must not count
                    stop_ask(c)
                del data[key]
                continue
            span = float(c.get("until") or 0) - float(c.get("asked") or 0)  # a card shorter than the interval is reminded at half its life
            if now - max(float(c.get("asked") or 0), float(c.get("reminded") or 0)) < (min(interval, span / 2) if span > 0 else interval) or not root:
                continue
            if span > 0 and now >= float(c.get("asked") or 0) + 0.9 * span:  # none in the last tenth of the card's life: nobody can answer it
                continue
            p = bridge.post(cfg, plan_links.add(_text(cfg, name, key, c, plan, now), link), thread=root,
                          why="playbook %s: a reminder of the unanswered card %s" % (name, base(key)))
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
_FLAG = re.compile(r"(?<![\w/.-])(--(?=[a-z][\w-]+(?:[\s`=]|$))|-(?=[a-zA-Z](?:[\s`=]|$)))")  # what ai-most calls a flag, no more
_EXE = (r"glab|gh|git|ssh|scp|rsync|docker|podman|ansible-playbook|ansible|systemctl|journalctl|psql|mysql|curl|wget|bash|"
        r"sh|zsh|python3?|npm|npx|make|sudo|rm|mv|cp|cd|kill|pkill|terraform|tofu|kubectl|helm|jq|sed|awk|aimost|mmctl")
_LEADS = re.compile(r"(?:" + _EXE + r"|(?:[\w./~-]*/)?bin/[\w.-]+)(?=[ \t]+[^\s`])")  # a field that starts like a command


_URL = re.compile(r"https?://\S+")
STEP_ID = r"[0-9]{4}(?:\.[0-9]{4})*-[a-z][a-z0-9-]*(?:\[[^\]\s`]*\])?"
_ID_CODE = re.compile(r"`(%s)`" % STEP_ID)  # a numbered step's name in code: the one back-tick ai-most leaves alone
_CHAIN = re.compile(r"&&")
_ANY_FLAG = re.compile(r"(?<![\w/.-])(--[a-z][\w-]+|-[a-zA-Z])(?=[\s`=]|$)")
_CMD = re.compile(r"(?:^|[;`]\s*|&&\s*|\|\|?\s*|\$\(\s*)((?:" + _EXE + r")|(?:[\w./~-]*/)?bin/[\w.-]+)(?=[ \t]+[^\s`])")


def words(s: dict) -> str:
    """What a step says, without the id a block plan repeats at the start of it (`0100-x: do this` -> `do this`, an if's
    `if 0100-x: cond` -> `cond`, a step without a `do`: the id alone -> nothing)."""
    return re.sub(r"^\s*(?:if\s+)?%s\s*(?:[:.\-—](?:\s+|$)|$)" % re.escape(str(s["num"])), "", str(s["what"]))


def say_of(s: dict) -> str:
    """The line for the person that a card says of a step: the step's `say:` of a block plan, as it is written (a block step
    without one has none — the check and the card's check refuse it); in a table plan the Step cell, its whitespace made
    one space. Never cut, never cleared: the card is a function of the name and this line."""
    if s.get("say"):
        return str(s["say"])
    return "" if s.get("line") else " ".join(words(s).split())  # a block step has a line number, a table step has not


def spoken(s: dict) -> str:
    """What a notice or a reminder says of a step: its `say`, and for a step of an older plan without one — its first words."""
    return say_of(s) or words(s)


def name_of(s: dict) -> str:
    return name(s)


_PLAIN = [False]


@contextlib.contextmanager
def plain_actors():
    """While inside, `who_shown` shows the names as written (the registry is not asked): the hash of a posted plan is taken so, and
    does not depend on the machine's bots."""
    _PLAIN[0] = True
    try:
        yield
    finally:
        _PLAIN[0] = False


def defuse(text: str) -> str:
    """`text` with no live mention: a zero-width space after every at-sign."""
    return text.replace("@", "@\u200b")


def _bot_login(cfg: dict, n: str, logins=None):
    """The login of the bot `n` names (a bot's own login or the role of a bot), when the chat knows it as a bot (Decision 34);
    `logins` is the registry map already read (None: read it here unless plain actors are on); returns None when `n` is no bot or
    the chat cannot be asked. Shared by `who_shown` and `at_name`."""
    if logins is None and not _PLAIN[0]:
        logins = bridge.bot_logins(cfg)
    if logins is None:
        return None
    bare = n[1:] if n.startswith("@") else n  # `@login` is the login (once: `@@x` is not)
    if not ((bare in logins.values() and bare) or bare in logins):
        return None
    # a candidate counts only when the chat knows it as a bot: the login guessed from the registry may not exist
    # (a bot of a role can be named without the owner's prefix), and a mention of an unknown login refuses the post
    cands = [bare] if bare in logins.values() else [bare, logins[bare]]  # the plugin's order: the exact login first
    found = [bridge.login_exists(cfg, c) for c in cands]
    return next((c for c, f in zip(cands, found) if f), None), (None in found)


def who_shown(cfg: dict, who: str, esc=None, note: bool = True) -> str:
    """The performers of a step as a person reads them in the chat (Decisions 34 and 103), for DISPLAY only — the plan, its digest
    and the agreed text keep the names as written. The order is the plugin's: a name that is exactly a bot's login (`@login` too),
    else a role with a bot (`bridge.bot_logins`), else a person of `playbook.people` as written, else — with `note` — the name and
    "(no bot)"; with no `note` a name that is neither a login nor a role stays as written. A bot is shown by the PLAIN login of its
    bot, never as a mention (Decision 103: a mention of a bot's login by a foreign bot makes ai-most route the turn as a peer and the
    handler's guard marks that turn read-only, blocking the very session that must do the step); every name has its at-signs defused
    here, whatever the caller does with the text (`esc`, the markdown escape, goes on top of it in the markdown post only, and
    replaces it there). Where the registry cannot be read the names are as written, defused, with no note."""
    logins = None if _PLAIN[0] else bridge.bot_logins(cfg)
    people = set((cfg.get("playbook") or {}).get("people") or [])
    dull = esc or defuse
    names = [x.strip(WHITE) for x in who.split(",")] if "," in who else [who.strip(WHITE)]
    out = []
    for n in names:
        found = _bot_login(cfg, n, logins) if logins is not None else None
        if logins is None:
            out.append(dull(n))
        elif found is not None:
            hit, unknown = found
            if hit:
                out.append(dull(hit))
            elif unknown:
                out.append(dull(n))
            elif n in people:
                out.append(dull(n))
            elif note and n:
                out.append("%s %s" % (dull(n), tr(cfg, "who.no_bot")))
            else:
                out.append(dull(n))
        elif n in people:
            out.append(dull(n))
        elif note and n:
            out.append("%s %s" % (dull(n), tr(cfg, "who.no_bot")))
        else:
            out.append(dull(n))
    return ", ".join(out)


def at_name(cfg: dict, name: str) -> str:
    """A name in a reminder or notice addressed to someone (Decision 103): a bot is named by the plain login of its bot, never
    as a mention; a name the tool cannot prove is not a bot (no registry, a chat that did not answer, no such account) stays a
    plain harmless name with no at-sign; only a name the chat answered is no bot becomes `@name` (one leading at-sign alive,
    every at-sign inside the name defused)."""
    n = name.strip(WHITE)
    if not n:
        return ""
    bare = n[1:] if n.startswith("@") else n
    found = _bot_login(cfg, n)
    if found is None:
        return defuse(bare)
    hit, unknown = found
    if hit:
        return defuse(hit)
    if unknown:
        return defuse(bare)
    return "@" + defuse(bare)


def name(s: dict) -> str:
    """The step's name on a card: a numbered id in code (`0100-x`), anything else as it is."""
    n = str(s["num"])
    return "`%s`" % n if re.fullmatch(STEP_ID, n) else n


def label(s: dict) -> str:
    """The step's name at the head of a card line, said once: a numbered id in code with a colon, a table number with a dot."""
    return name(s) + (":" if re.fullmatch(STEP_ID, str(s["num"])) else ".")


def lead(s: dict) -> str:
    """What follows the name in a card's title: the step's `say:` after a dash for a numbered step — `0100-roll` — Roll the
    release — and the words of a table step after a colon (nothing in back of a step with no words)."""
    if re.fullmatch(STEP_ID, str(s["num"])):
        line = say_of(s)
        return " — " + line if line else ""
    return ": " + say_of(s)


TITLE_MAX = 160  # ai-most's limit of a card's `do` (`aimost confirm`)


def titled(do: str, suffix: str) -> str:
    """A card's `do` with the act's suffix at its end (the plugin's protocol, `plan_runs.act_suffix`): at most TITLE_MAX
    characters, the cut between words and never inside the step's name in back-ticks, so the name at the front and the start
    of its `say:` stay; a `do` that fits is untouched."""
    room = TITLE_MAX - len(suffix)
    return do + suffix if len(do) <= room else _cut(do, room) + suffix


SHORT = 120
STEP_LINE = 200  # ai-most's limit of a line of a step (STEP_MAX)


def fenced(text: str) -> str:
    """`text` in a code block whose fence is longer than any run of back-ticks in it, so that nothing inside closes it."""
    run = max([len(m) for m in re.findall(r"`+", text)] or [0])
    fence = "`" * max(3, run + 1)
    return "%s\n%s\n%s" % (fence, text, fence)


def full(s: dict) -> str:
    """The whole text of a step as written, for a post: its name, who, and require / do / ensure / else."""
    head = "%s — %s" % (s["num"], s["who"])
    if s.get("kind") in ("if", "while"):
        if s.get("kind") == "while":
            cfg = s.get("loop") or {}
            return "%s\n%s\nloop: max %d, body: %s" % (head, s.get("what") or s.get("done") or "", cfg.get("max", 0),
                                                          ", ".join(str(x) for x in cfg.get("body") or []))
        return "%s\nif: %s" % (head, s.get("done") or "")
    out = [head]
    for k, v in (("require", s.get("require")), ("do", s.get("do")), ("ensure", s.get("done"))):
        if v:
            out.append("%s: %s" % (k, str(v).replace("\n", "\n    ")))
    for nm, v in (s.get("variants") or {}).items():
        out.append("variant %s:" % nm)
        if isinstance(v, dict):
            for k, val in (("do", v.get("do")), ("ensure", v.get("ensure"))):
                if val:
                    out.append("    %s: %s" % (k, str(val).replace("\n", "\n      ")))
    n = s["if_not"]
    out.append("else: %s" % (n.get("kind", "") + (" %d" % n["n"] if n.get("n") else "") + (" " + str(n["run"]) if n.get("run") else "")
                             + (" (%s)" % n["text"] if n.get("text") else "")))
    return "\n".join(out)


def _numbered_names(plan: dict) -> List[str]:
    return list(dict.fromkeys(str(s["num"]).split("[", 1)[0] for s in plan["steps"]
                              if re.fullmatch(STEP_ID, str(s["num"]).split("[", 1)[0])))


def _ellipsis_ok(text: str, at: int) -> bool:
    """A `…` the tool put in a line stands only at the very end of it, or right before the last ` — who` of a step line."""
    return at == len(text) - 1 or (at > 0 and re.fullmatch(r" — [^—]+", text[at + 1:]) is not None)


def lint(plan: dict, spec: dict, steps: Optional[list] = None, author: tuple = ()) -> List[str]:
    """What is wrong with a card before it is sent — each problem names the step or the field and the rule. What the tool
    builds (the lines of the steps, the titles of a step's card) is checked whole: a step's name stands once in a field and
    in back-ticks and never inside a path; a `…` stands only at the end of a line (or before its last ` — who`); a line of a
    step is at most ai-most's 200 characters. What an author wrote (the fields named in `author`: the goal, the title) is
    checked for what the tool must never do to it: a typographic hyphen where `--` was, the raw first line of a `do`."""
    out: List[str] = [("step %s: no say — the card says a step by its name and its `say:` line; add one under `who:`, for example "
                       "`say:     Roll the release to both hosts`" % s["num"]) for s in (steps or []) if not say_of(s)]
    fields = [("do", spec.get("do", "")), ("why", spec.get("why", ""))] + [
        ("steps[%d]" % i, x) for i, x in enumerate(spec.get("steps") or [], 1)]
    for k in ("keeps", "rollback"):
        fields.append((k, spec.get(k, "")))
    for field, text in fields:
        if "\u2010" in text:
            out.append("%s: a typographic hyphen (U+2010) stands where `--` was — a card never rewrites a command" % field)
        if field in author or re.fullmatch(r"… (?:and \d+ more steps|и ещё шагов: \d+)", text):  # the tool's own "more" line
            continue
        for m in re.finditer("…", text):
            if not _ellipsis_ok(text, m.start()):
                out.append("%s: `…` inside the line — a line is cut only at its end, the whole text is in the thread" % field)
                break
    names = _numbered_names(plan)
    for field, text in fields[:2] + [f for f in fields if f[0].startswith("steps[")]:
        if field in author:
            continue
        for n in names:
            coded = text.count("`%s`" % n) + len(re.findall(r"`%s\[[^\]\s`]*\]`" % re.escape(n), text))
            plain = re.sub(r"`[^`]*`", " ", text)
            # a name inside a path or a `file:` token is part of it, not the name of a step
            bare = len(re.findall(r"(?<![A-Za-z0-9_./:-])%s(?![A-Za-z0-9_/-]|\.[A-Za-z0-9])" % re.escape(n), plain))
            if bare:
                out.append("step %s, %s: the name stands bare — write `%s`" % (n, field, n))
            if coded > 1:
                out.append("step %s, %s: the name stands %d times — once" % (n, field, coded))
    for i, x in enumerate(spec.get("steps") or [], 1):
        out += line_problems(x, "steps[%d]" % i)
    every = "\n".join(t for _, t in fields)
    for s in plan["steps"]:
        raw = next((l.strip() for l in str(s.get("do") or "").splitlines() if l.strip()), "")
        if len(raw) > SHORT and raw in every:
            out.append("step %s: its raw `do` is on the card — the card says a short line, the text is in the thread" % s["num"])
    return out


_EXE_ANYWHERE = re.compile(r"(?<![\w/.-])(?:" + _EXE + r")(?=[ \t]+[^\s`])")  # an executable and an argument, case as ai-most has it


def commandish_anywhere(text: str) -> bool:
    """`commandish` for a line that is only words: an executable followed by an argument counts anywhere in the line, not only
    where a command may start ("Run sudo rm now")."""
    return commandish(text) or bool(_EXE_ANYWHERE.search(text))


def line_problems(line: str, where: str) -> List[str]:
    """What keeps a line of a card from being sent as it is — one rule for a line of a step on a card and for the Step cell
    of a table plan, which becomes such a line: it does not read as a command and is at most ai-most's STEP_LINE."""
    out = []
    if commandish(line):
        out.append("%s: a line of the card reads as a command (%r) — the card says a step in words, the commands are in the "
                   "thread" % (where, line[:40]))
    if len(line) > STEP_LINE:
        out.append("%s: %d characters, a line of a step is at most %d — the rest is in the thread" % (where, len(line), STEP_LINE))
    return out


def cell_problems(s: dict) -> List[str]:
    """The Step cell of a table plan as the line the agreement card will carry (`line_problems` of it)."""
    line = " ".join((label(s), say_of(s), "—", str(s["who"])))
    return [x.replace("steps[?]", "step %s" % s["num"]) for x in line_problems(line, "steps[?]")]


def commandish(text: str) -> bool:
    """Would `aimost confirm` take the text for a command (an executable, a flag, `&&`) and refuse the card?"""
    return bool(_CMD.search(text) or _ANY_FLAG.search(text) or _CHAIN.search(text))


def split_commands(lines: List[str], pointer: str) -> Tuple[List[str], List[str]]:
    """(the lines for a card, the lines that were commands). A card takes no commands; a line that holds one is replaced by
    `pointer` and goes into the thread as it is, in a code block — never altered, never cut."""
    card, raw = [], []
    for x in lines:
        if commandish(x):
            raw.append(x)
            card.append(pointer)
        else:
            card.append(x)
    return card, raw


def _clear(text: str) -> str:
    """The text of a card field cleared of what ai-most reads as a command, on one line, not cut."""
    t = " ".join(str(text).split())
    ids = []
    t = _ID_CODE.sub(lambda m: ids.append(m.group(1)) or "\x00%d\x00" % (len(ids) - 1), t)
    for a, b in (("&&", "and then"), ("`", "'"), (";", ","), ("|", "/"), ("$(", "$ (")):
        t = t.replace(a, b)
    t = _FLAG.sub(lambda m: NEUTRAL_HYPHEN * len(m.group(1)), t)  # last: the words put in above may start a flag too
    if _LEADS.match(t):  # "make the disk bigger" reads as a command at the start of a field
        t = "Task: " + t
    return re.sub(r"\x00(\d+)\x00", lambda m: "`%s`" % ids[int(m.group(1))], t)


def _cut(t: str, limit: int) -> str:
    """`t` cut to `limit` characters at a word, never inside a link (a half link does not open) and never inside a pair of
    back-ticks (an odd one is an unclosed code span in the post)."""
    if len(t) <= limit:
        return t
    end = limit - 1
    for m in _URL.finditer(t):
        if m.start() < end < m.end():
            if m.start() > 0:  # a link that starts the text and is longer than the limit is cut: nothing at all would be worse
                end = m.start()
            break
    if t.count("`", 0, end) % 2:  # the cut falls inside a code span: it ends before the span's opening back-tick
        opening = t.rfind("`", 0, end)
        if opening > 0:
            end = opening
    return t[:end].rstrip() + "…"


def say(text: str, limit: int) -> str:
    """A card field as ai-most 0.2.1 accepts it (`aimost confirm`): one line, at most `limit` characters, and nothing that
    reads as a command — a flag such as `-a` or `--why` gets a typographic hyphen, `&&` is spelled out, and the marks that
    start a command (a back-tick, `;`, `|`, `$(`) become plain ones. Applied to every field a plan's own words reach. A field
    too long is cut at a word and never inside a link; the words of a step are not lost — `fit` carries them on in `steps`."""
    return _cut(_clear(text), limit)


def _pieces(text: str, limit: int) -> List[str]:
    """`text` (cleared) as pieces of at most `limit` characters broken at spaces — a link is one word and stays whole."""
    out: List[str] = []
    cur = ""
    for w in text.split(" "):
        if cur and len(cur) + 1 + len(w) > limit:
            out.append(cur)
            cur = w
        else:
            cur = (cur + " " + w) if cur else w
    if cur:
        out.append(cur)
    # a piece that starts like a command is refused by ai-most whatever its place in the text: it is marked like the start of a field
    res = []
    for x in out:
        if _LEADS.match(x):
            x = "Task: " + x
        res.append(_cut(x, limit))
    return res  # one word longer than the limit is all that is ever cut


def fit(spec: dict, cfg: Optional[dict] = None) -> dict:
    """The card's description made acceptable to `aimost confirm`: the title and the goal cut to their limits and cleared of
    command-like text (they are an author's words); the lines of the steps are kept exactly as they were built — a name and a
    `say:` line, which `check` already keeps free of commands and of every mark that would need clearing; more than 7 lines
    are folded into a count line."""
    limits = {"do": 160, "why": 300, "keeps": 300, "rollback": 300}
    out = {k: say(v, limits[k]) if k in limits else v for k, v in spec.items()}
    steps = list(spec.get("steps") or [])
    if len(steps) > 7:
        steps = steps[:6] + [tr(cfg, "fit.more", len(steps) - 6)]
    out["steps"] = steps
    return out
