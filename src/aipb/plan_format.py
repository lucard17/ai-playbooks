"""The format of an agreed plan (plan spec, "Format") — parse and check, pure functions.

  # Playbook: <title>   (the old `# Plan: <title>` is read too)
  Goal: <one sentence>
  Approvers: <login>, <login>        optional: who may agree to the playbook (default: playbook.people)
  Channel: <channel>                 optional: the chat channel where the plan's thread opens (default: playbook.channel)
  | # | Step | Who | After | Done when | If not |
  |---|------|-----|-------|-----------|--------|
  | 1 | …    | <actor> | <n, n> | <checkable> | fix <N> | rollback | stop [: text] |
"""

from __future__ import annotations

import calendar
import hashlib
from datetime import datetime, timedelta, timezone
from zoneinfo import ZoneInfo, ZoneInfoNotFoundError
from typing import Dict, Iterable, List, Optional, Tuple

from . import ascii_re as re

COLUMNS = ["#", "Step", "Who", "After", "Done when", "If not"]
# optional columns, after the six, in any order: Within — how long a step may run (30m, 2h, 1d; the curator is told when
# it is longer); Confirm — `yes`: the step needs the person's go at its start, the agreement of the plan is not enough
OPTIONAL = ["Within", "Confirm"]
MODES = ("cli", "chat", "auto")
DURATION = re.compile(r"([0-9]+)([mhd])")  # ASCII digits and a unit: no sign, no space, no other digits


def seconds(text: str) -> Optional[int]:
    m = DURATION.fullmatch(text or "")
    return int(m.group(1)) * {"m": 60, "h": 3600, "d": 86400}[m.group(2)] if m else None
# `Go:` and `Lock:` headers and the step keys `not-before:` / `not-after:` (change playbook-plugin-run): text of the plan, so agreed
# and in the digest. A local run ignores `Go:` and `Lock:`; the plugin reads them.
GO_VALUES = ("approvers", "none")
MODE_VALUES = ("strict", "flexible", "draft")
# `Night: go` — the plan allows its go to be asked at night (outside the quiet hours of the plugin); the one value `check` accepts
NIGHT_VALUES = ("go",)
LOCK_NAME = re.compile(r"^[a-z0-9][a-z0-9-]{0,63}$")
# `tags: incident, web` — tags of the concept as a lowercase line of its own text (part of what is agreed); at most 16
TAG_NAME = re.compile(r"^[a-z0-9][a-z0-9_-]*$")
MAX_TAGS = 16
# `Go within:` / `Agree within:` — how long the go card of a run / the agreement card of a version can be pressed (30m, 2h, 1d); a step's
# own `within:` is the life of its person's card. A card's life is at least a minute and at most a week (ai-most's limit).
CARD_LIFE_MIN, CARD_LIFE_MAX = 60, 7 * 86400
# a time: `[YYYY-MM-DD ]HH:MM[ <zone>]`, the zone `UTC`, `Z`, `+HH:MM`, `-HH:MM` or a name like `Europe/Moscow`
TIME = re.compile(r"^(?:([0-9]{4})-([0-9]{2})-([0-9]{2})[ ]+)?([0-9]{2}):([0-9]{2})(?:[ ]+(UTC|Z|[+-][0-9]{2}:[0-9]{2}|[A-Za-z_]+(?:/[A-Za-z0-9_+-]+)+))?$")


def time_of(text: str) -> Optional[Tuple[str, str, str]]:
    """(date, "HH:MM", zone) of a time as the plan writes it — the date and the zone may be empty — or None when it does not read as one."""
    m = TIME.match(re.strip(text or ""))
    if not m:
        return None
    y, mo, d, h, mi, zone = m.groups()
    if int(h) > 23 or int(mi) > 59:
        return None
    if y is not None and not (1 <= int(mo) <= 12 and 1 <= int(d) <= calendar.monthrange(int(y), int(mo))[1]):
        return None
    return ("%s-%s-%s" % (y, mo, d) if y is not None else "", "%s:%s" % (h, mi), zone or "")


def window_empty(not_before: str, not_after: str) -> bool:
    """True when the window is certainly empty: both read, are written in the same zone (or none) and both with a date or both without,
    and `not-after` is not later than `not-before`. Two times that cannot be put side by side here (another zone, a date on one only)
    are not judged: the plugin puts them side by side at the time of a run."""
    a, b = time_of(not_before), time_of(not_after)
    if a is None or b is None or a[2] != b[2] or bool(a[0]) != bool(b[0]):
        return False
    return (b[0], b[1]) <= (a[0], a[1])


def _instant(text: str, ref: float) -> Optional[float]:
    """The moment a time of a plan is, in epoch seconds: a time with a date is that moment; one without is that clock time on the day
    of `ref` in the time's own zone. A zone is `UTC`, `Z`, an offset or a name; none means UTC. None when the text is not a time or the
    zone is unknown."""
    t = time_of(text)
    if t is None:
        return None
    date, hhmm, zone = t
    try:
        if zone in ("", "UTC", "Z"):
            tz = timezone.utc
        elif zone[0] in "+-":
            sign = -1 if zone[0] == "-" else 1
            tz = timezone(sign * timedelta(hours=int(zone[1:3]), minutes=int(zone[4:6])))
        else:
            tz = ZoneInfo(zone)
        day = datetime.strptime(date, "%Y-%m-%d").date() if date else datetime.fromtimestamp(ref, tz).date()
        return datetime(day.year, day.month, day.day, int(hhmm[:2]), int(hhmm[3:]), tzinfo=tz).timestamp()
    except (ValueError, KeyError, OSError, OverflowError, ZoneInfoNotFoundError):
        return None


def window_state(not_before: str, not_after: str, now: float, ref: Optional[float] = None) -> str:
    """Where `now` is against the window of a step: `before` (not yet `not-before`), `after` (`not-after` is not later than now: the step
    is not started any more) or `open`. A time with no date is on the day of `ref` (the day of the go; now when none), read in the time's
    zone. A bound that does not read as a time is not judged. The Go side runs the same cases (tests/vectors/window.json "states")."""
    ref = now if ref is None else ref
    lo = _instant(not_before, ref) if not_before else None
    hi = _instant(not_after, ref) if not_after else None
    if lo is not None and now < lo:
        return "before"
    if hi is not None and now >= hi:
        return "after"
    return "open"


def go_of(plan: dict) -> str:
    """The `Go:` of a plan: `approvers` unless the header says `none`."""
    return plan.get("go") or "approvers"


def header_problems(plan: dict) -> List[str]:
    out: List[str] = []
    if "mode" in plan and plan["mode"] not in MODE_VALUES:
        out.append("Mode: %r — use strict, flexible or draft" % plan["mode"])
    if "go" in plan and plan["go"] not in GO_VALUES:
        out.append("Go: %r — use approvers or none" % plan["go"])
    if "night" in plan and plan["night"] not in NIGHT_VALUES:
        out.append("Night: %r — use go" % plan["night"])
    for key, head in (("go_within", "Go within"), ("agree_within", "Agree within")):
        if key in plan:
            n = seconds(plan[key])
            if n is None or not CARD_LIFE_MIN <= n <= CARD_LIFE_MAX:
                out.append("%s: %r — use 30m, 2h or 1d, from 1m to 7d" % (head, plan[key]))
    if "lock" in plan and not LOCK_NAME.match(plan["lock"]):
        out.append("Lock: %r — a name of a-z, 0-9 and dashes, at most 64 characters, not starting with a dash" % plan["lock"])
    tags = plan.get("tags") or []
    seen = set()
    for t in tags:
        if not TAG_NAME.match(t):
            out.append("tags: %r is not a tag name (lowercase letters, digits, _ and -)" % t)
            continue
        if t in seen:
            out.append("tags: %s given twice" % t)
        seen.add(t)
    if len(tags) > MAX_TAGS:
        out.append("tags: at most %d on one line" % MAX_TAGS)
    return out


def window_problems(plan: dict) -> List[str]:
    out: List[str] = []
    for s in plan["steps"]:
        line = "line %d: " % s["line"] if s.get("line") else ""
        for key in ("not_before", "not_after"):
            v = s.get(key)
            if v is not None and not v.startswith("${") and time_of(v) is None:
                out.append("%sstep %s: %s %r does not read as a time (HH:MM, a date YYYY-MM-DD before it, a zone after it, or a ${VALUE})"
                           % (line, s["num"], key.replace("_", "-"), v))
        nb, na = s.get("not_before"), s.get("not_after")
        if nb and na and time_of(nb) and time_of(na):
            a, b = time_of(nb), time_of(na)
            if a[2] == b[2] and bool(a[0]) == bool(b[0]) and (b[0], b[1]) < (a[0], a[1]):
                out.append("%sstep %s: not-after %r is earlier than not-before %r" % (line, s["num"], na, nb))
    return out


IF_NOT = re.compile(r"^(fix\s+(\d{1,18})|rollback|stop)\s*(?::\s*(.*))?$", re.I)
CHECKABLE = re.compile(r"\d|https?://|`[^`]+`")
UNCHECKABLE = "step %s: 'Done when' cannot be checked — give a number, a link, a command or a state"


def sha(text: str) -> str:
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


def _cells(line: str) -> List[str]:
    """Cells of a table row; `\\|` is a pipe inside a cell."""
    body = re.strip(line)
    if body.startswith("|"):
        body = body[1:]
    if body.endswith("|") and not body.endswith("\\|"):
        body = body[:-1]
    parts = re.split(r"(?<!\\)\|", body)
    return [re.strip(p).replace("\\|", "|") for p in parts]


def parse(text: str) -> Tuple[Optional[dict], List[str]]:
    """(plan, errors). The plan is {"title", "goal", "steps": [step]}; a step is {"num", "what", "who", "after",
    "done", "if_not": {"kind", "n", "text"}}."""
    errors: List[str] = []
    lines = (text or "").splitlines()
    title = goal = curator = channel = go = lock = night = go_within = agree_within = ""
    approvers: List[str] = []
    tags: List[str] = []
    tags_seen = False
    title_forms = set()
    modes: Dict[str, str] = {}
    mode_lines = [m.group(1) for l in lines for m in [re.match(r"^Mode:\s*(.*?)\s*$", l)] if m]
    from . import plan_draft
    frame, frame_errors, frame_first = plan_draft.parse_frame(lines)
    errors += frame_errors
    for l in lines:
        m = re.match(r"^Approvers:\s*(.+?)\s*$", l)
        if m and not approvers:
            approvers = list(dict.fromkeys(re.strip(x) for x in m.group(1).split(",") if re.strip(x)))
        m = re.match(r"^tags:[ \t]*(.*?)[ \t]*$", l)
        if m and not tags_seen:
            tags_seen = True
            tags = [re.strip(x) for x in m.group(1).split(",")] if re.strip(m.group(1)) else []
        m = re.match(r"^Actors:\s*(.+?)\s*$", l)
        if m and not modes:
            for part in m.group(1).split(","):
                k, _, v = re.strip(part).partition("=")
                if re.strip(k):
                    modes[re.strip(k)] = re.strip(v)
        m = re.match(r"^Go:\s*(.+?)\s*$", l)
        if m and not go:
            go = m.group(1)
        m = re.match(r"^Lock:\s*(.+?)\s*$", l)
        if m and not lock:
            lock = m.group(1)
        m = re.match(r"^Night:\s*(.+?)\s*$", l)
        if m and not night:
            night = m.group(1)
        m = re.match(r"^Go within:\s*(.+?)\s*$", l)
        if m and not go_within:
            go_within = m.group(1)
        m = re.match(r"^Agree within:\s*(.+?)\s*$", l)
        if m and not agree_within:
            agree_within = m.group(1)
        m = re.match(r"^Curator:\s*(\S+)\s*$", l)
        if m and not curator:
            curator = m.group(1)
        m = re.match(r"^Channel:[ \t]*(\S.*?)\s*$", l)
        if m and not channel:
            channel = m.group(1)
        m = re.match(r"^#\s+(Playbook|Plan):\s*(.+?)\s*$", l)
        if m:
            title_forms.add(m.group(1))
        if m and not title:
            title = m.group(2)
        m = re.match(r"^Goal:\s*(.+?)\s*$", l)
        if m and not goal:
            goal = m.group(1)
    if not title:
        errors.append("no title: the first heading must be '# Playbook: <title>'")
    if not goal:
        errors.append("no Goal: line")
    from . import plan_blocks
    if len(title_forms) > 1:  # an old text has one title line: a mixed text is not read (D45)
        errors.append("two title lines — the old `# Plan:` and `# Playbook:`: keep `# Playbook:`")
    if len(plan_blocks.fence_names(text or "")) > 1:  # a ```playbook line of an old text was a code block: the text is not re-read
        errors.append("a ```playbook block and an old ```plan block in one text — keep one")
    if len(title_forms) > 1 or len(plan_blocks.fence_names(text or "")) > 1:
        return None, errors
    if plan_blocks.has_block(text or ""):
        mode = ""
        if len(mode_lines) > 1:
            errors.append("Mode: given twice")
        elif len(mode_lines) == 1:
            if mode_lines[0] in ("flexible", "draft"):
                mode = mode_lines[0]
            elif mode_lines[0] != "strict":
                errors.append("Mode: %r — use strict, flexible or draft" % mode_lines[0])
        if frame_first and mode != "draft":
            errors.append("%s: is a frame header of a draft playbook — add Mode: draft" % frame_first)
        body, berr = plan_blocks.parse_steps(text)
        errors += berr
        if errors:
            return None, errors
        plan = {"title": title, "goal": goal, "curator": curator, "approvers": approvers, "tags": tags, "modes": modes,
                "format": "blocks", "steps": body["steps"], "noreturn": body["noreturn"],
                "proposal": plan_blocks.proposal_problems(text)}
        if mode:
            plan["mode"] = mode
        if mode == "draft":
            plan["frame"] = frame
        for k, v in (("go", go), ("lock", lock), ("night", night), ("go_within", go_within), ("agree_within", agree_within)):
            if v:
                plan[k] = v  # absent when the header is: the Go parser's vectors of older plans stay as they were
        bare = plan_blocks.bare_name_problems(text, plan)
        if bare:
            plan["bare"] = bare  # absent when there is none — the Go parser's vectors stay as they were
        if channel:
            plan["channel"] = channel  # absent when the plan names none, like "bare"
        return plan, []
    if mode_lines:
        errors.append("Mode: is for a playbook written as blocks")
    if frame_first:
        errors.append("%s: is a frame header of a draft playbook — add Mode: draft" % frame_first)
    head = None
    for i, l in enumerate(lines):
        cells = _cells(l) if re.strip(l).startswith("|") else []
        if cells[:len(COLUMNS)] == COLUMNS and all(x in OPTIONAL for x in cells[len(COLUMNS):]) and len(
                set(cells[len(COLUMNS):])) == len(cells) - len(COLUMNS):
            head = i
            width = len(cells)
            extra = cells[len(COLUMNS):]
            break
    if head is None:
        errors.append("no step table with the columns: " + " | ".join(COLUMNS))
        return None, errors
    steps = []
    for l in lines[head + 2:]:
        if not re.strip(l).startswith("|"):
            break
        c = _cells(l)
        if len(c) != width:
            errors.append("a row with %d cells instead of %d: %s" % (len(c), width, re.strip(l)))
            continue
        try:
            num = re.to_int(c[0])
        except ValueError:
            errors.append("step number is not a number: %r" % c[0])
            continue
        after, bad = [], False
        for a in [re.strip(x) for x in c[3].split(",") if re.strip(x)]:
            try:
                after.append(re.to_int(a))
            except ValueError:
                errors.append("step %d: After %r is not a step number" % (num, a))
                bad = True
        m = IF_NOT.match(c[5])
        if m:
            kind = "fix" if m.group(2) else re.lower(m.group(1))
            if_not = {"kind": kind, "n": int(m.group(2)) if m.group(2) else 0, "text": m.group(3) or ""}
        else:
            if_not = {"kind": "", "n": 0, "text": c[5]}
        if not bad:
            opt = dict(zip(extra, c[len(COLUMNS):]))
            steps.append({"num": num, "what": c[1], "who": c[2], "after": after, "done": c[4], "if_not": if_not,
                          "within": opt.get("Within", ""), "confirm": re.lower(opt.get("Confirm", "")),
                          "kind": "step", "branch": None, "group": ""})
    if not steps and head is not None:
        errors.append("the step table has no steps")
    if errors:
        return None, errors
    plan = {"title": title, "goal": goal, "curator": curator, "approvers": approvers, "tags": tags, "modes": modes, "steps": steps}
    for k, v in (("go", go), ("lock", lock), ("night", night), ("go_within", go_within), ("agree_within", agree_within)):
        if v:
            plan[k] = v
    if channel:
        plan["channel"] = channel
    return plan, []


def _cycle(steps: List[dict]) -> Optional[List[int]]:
    graph = {s["num"]: s["after"] for s in steps}
    state: Dict[int, int] = {}

    def visit(n, path):
        if state.get(n) == 1:
            return path[path.index(n):] + [n]
        if state.get(n) == 2 or n not in graph:
            return None
        state[n] = 1
        for a in graph[n]:
            found = visit(a, path + [n])
            if found:
                return found
        state[n] = 2
        return None

    for n in graph:
        found = visit(n, [])
        if found:
            return found
    return None


def checkable(done: str, words: Iterable[str]) -> bool:
    low = done.lower()
    return bool(CHECKABLE.search(done)) or any(w.lower() in low for w in words)


def performers(who: str) -> List[str]:
    """The names of a step's `who`: one name — as it is; `a, b` — the listed performers (any of them may do the step)."""
    return [re.strip(x) for x in (who or "").split(",")] if "," in (who or "") else [who or ""]


def allowed_channels(allowed: object) -> Optional[List[str]]:
    """The normalised names of `playbook.channels`; None — no list (absent or empty), [] — a list that names no channel."""
    if allowed is None or allowed == []:
        return None
    from . import bridge
    if not isinstance(allowed, list):
        return []
    return sorted(set(x for x in (bridge.channel_name(v) for v in allowed) if x))


def channel_problems(value: Optional[str], allowed: object = None) -> List[str]:
    """`Channel:` — the form of a chat channel name, and (when `playbook.channels` lists them) one of the allowed ones;
    a `playbook.channels` that is no list of channel names is a problem of its own."""
    from . import bridge
    names = allowed_channels(allowed)
    out: List[str] = []
    if names == []:
        out.append("playbook.channels is not a list of channel names (letters, digits, - and _) — fix the configuration")
    if value is None:
        return out
    name = bridge.channel_name(value)
    if not name:
        return out + ["Channel: %r is not a channel name — use letters, digits, - and _, optionally after ~ (for example ~ops)" % value]
    if names and name not in names:
        out.append("Channel: %s is not in playbook.channels — the allowed ones: %s" % (name, ", ".join(names)))
    return out


def within_warnings(plan: dict) -> List[str]:
    """Not refusals: a step with no `within:` is asked about by the plugin's watchdog only after StepStaleAfter (D83)."""
    return ["step %s has no within: — if it runs in the plugin, the watchdog will ask after StepStaleAfter (24h by default)" % s["num"]
            for s in (plan or {}).get("steps") or [] if s.get("kind") != "recovery" and not s.get("within")]


def check(plan: dict, known: Iterable[str], people: Iterable[str], words: Iterable[str],
          channels: object = None) -> List[str]:
    """Problems that keep the plan from being agreed (plan spec: "A plan is checked before it can be agreed")."""
    if isinstance(known, (list, tuple)) or not hasattr(known, "__contains__"):
        known = set(known)  # anything with `in` (the CLI's lazy `Known`) is used as it is
    people, words = set(people), list(words)
    out: List[str] = []
    nums = [s["num"] for s in plan["steps"]]
    for n in sorted(set(x for x in nums if nums.count(x) > 1)):
        out.append("step %s: the number repeats" % n)
    for s in plan["steps"]:
        n = s["num"]
        if not s["who"]:
            out.append("step %s: no actor (Who)" % n)
        else:
            names = performers(s["who"])
            if len(names) > 1:
                if any(not x for x in names):
                    out.append("step %s: Who %r has an empty element" % (n, s["who"]))
                if len(set(names)) != len(names):
                    out.append("step %s: Who %r names a performer twice" % (n, s["who"]))
                if any(x in people for x in names):
                    out.append("step %s: Who %r — a person cannot be one of several performers (a person's step is the "
                               "person's own)" % (n, s["who"]))
            for x in names:
                if x and x not in known and x not in people:
                    out.append("step %s: unknown actor %r — not a session, role or person of playbook.people" % (n, x))
        for a in s["after"]:
            if a not in nums:
                out.append("step %s: After %s — no such step" % (n, a))
        if not s["if_not"]["kind"] and s.get("kind") != "while":
            out.append("step %s: If not %r — use fix <N>, rollback, stop or run <recovery>" % (n, s["if_not"]["text"]))
        if s.get("kind") in ("if", "while"):
            if s["who"] not in people and not checkable(s["done"], words):
                out.append("%s %s%s: the condition cannot be checked — give a number, a link, a command or a state: %r"
                           % (s.get("kind"), n, " (line %d)" % s["line"] if s.get("line") else "", s["done"]))
        elif s.get("variants"):
            for vname, v in s["variants"].items():
                if isinstance(v, dict) and re.strip(v.get("ensure") or "") and not checkable(v["ensure"], words):
                    out.append(UNCHECKABLE.replace("'Done when'", "'ensure'") % ("%s (variant %s)" % (n, vname))
                               + " (line %d): %r" % (s.get("line") or 0, v["ensure"]) if plan.get("format") == "blocks" else UNCHECKABLE % n)
        elif not re.strip(s["done"]) and plan.get("format") == "blocks":
            pass  # "no ensure" is a parse error already
        elif not checkable(s["done"], words):
            out.append(UNCHECKABLE.replace("'Done when'", "'ensure'") % n + " (line %d): %r" % (s.get("line") or 0, s["done"])
                       if plan.get("format") == "blocks" else UNCHECKABLE % n)
        if s.get("within") and seconds(s["within"]) is None:
            out.append("step %s: Within %r — use 30m, 2h or 1d" % (n, s["within"]))
        if s.get("confirm") not in ("", "yes", "no"):
            out.append("step %s: Confirm %r — use yes or leave it empty" % (n, s["confirm"]))
    actors = {x for s in plan["steps"] for x in performers(s["who"])} | ({plan["curator"]} if plan.get("curator") else set())
    for k, v in (plan.get("modes") or {}).items():
        if v not in MODES:
            out.append("Actors: %s=%s — the mode is cli, chat or auto" % (k, v))
        if k not in actors:
            out.append("Actors: %s is neither an actor of a step nor the curator" % k)
    for a in plan.get("approvers") or []:
        if a.lower() not in {p.lower() for p in people}:
            out.append("Approvers: %s is not in playbook.people — only a listed person can be an approver" % a)
    if plan.get("curator") and plan["curator"] not in known:
        out.append("unknown curator %r — not a session or role" % plan["curator"])
    out += channel_problems(plan.get("channel"), channels)
    cyc = _cycle(plan["steps"])
    if cyc:
        out.append("After makes a cycle: " + " → ".join(str(x) for x in cyc))
    out += header_problems(plan)
    out += plan.get("source_problems") or []
    if plan.get("format") != "blocks":  # the Step cell is the line of the card: the rule of the card of a step, not a copy of it
        from . import plan_cards
        for s in plan["steps"]:
            if "note" in s:
                out.append("step %s: note is only for a block playbook — a table playbook has no note" % s["num"])
            out += plan_cards.cell_problems(s)
    if plan.get("format") == "blocks":
        from . import plan_blocks
        out += plan.get("proposal") or []
        out += plan.get("bare") or []
        out += plan_blocks.check(plan, people, words)
        out += window_problems(plan)
    return out
