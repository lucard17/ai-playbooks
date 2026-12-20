"""The `start:` block of a concept (playbook spec: "A playbook that starts itself names the conditions of its start";
decision D54). A block of the concept's own text, outside the table / the ```playbook fence:

  start:
    on:     check `ai-tools/bin/db-health` exits non-zero      one or more lines: the conditions a run may start on
    for:    5m                                                   how long the condition must hold before a run starts
    within: 10m                                                  how old an observation of the condition may be
    repeat: 2h                                                   no other run starts on its own for this long after one

Only under an `autorun:` block; the plugin checks the conditions when a role asks for a run on its own.
"""

from __future__ import annotations

import re
from typing import Dict, List, Optional, Tuple

from . import ascii_re, plan_blocks

HEAD = re.compile(r"^start:\s*$", re.ASCII)
LINE = re.compile(r"^\s+(on|for|within|repeat):\s*(.*?)\s*$", re.ASCII)
DURATION = re.compile(r"([0-9]+)([mhd])", re.ASCII)
MAX_ON = 200
MIN_SECS, MAX_SECS = 60, 7 * 24 * 3600
UNITS = {"m": 60, "h": 3600, "d": 86400}


def _outside(text: str):
    """(line number, line) of the lines outside a ```playbook fence."""
    fenced = False
    for no, line in enumerate(text.splitlines(), 1):
        if not fenced and plan_blocks.FENCE.match(line):
            fenced = True
            continue
        if fenced:
            if ascii_re.strip(line).startswith("```"):
                fenced = False
            continue
        yield no, line


def has_block(text: str) -> bool:
    return any(HEAD.match(l) for _, l in _outside(text or ""))


def _control(s: str) -> bool:
    return any(ord(c) < 0x20 or ord(c) == 0x7f for c in s)


def parse_duration(raw: str) -> Optional[int]:
    """Seconds of a duration `N<m|h|d>` (ASCII), or None when it does not read as one."""
    m = DURATION.fullmatch(raw or "")
    return int(m.group(1)) * UNITS[m.group(2)] if m else None


def parse_block(text: str) -> Tuple[Optional[dict], List[str]]:
    """(block, errors): {"on": [str], "for": (secs, label), "within": (secs, label), "repeat": (secs, label)}.
    (None, []) — the text has no `start:` block; (None, errors) — it has one that cannot be read."""
    lines = list(_outside(text or ""))
    heads = [i for i, (_, l) in enumerate(lines) if HEAD.match(l)]
    if not heads:
        return None, []
    errors: List[str] = []
    if len(heads) > 1:
        errors.append("start: more than one start: block")
    got: Dict[str, str] = {}
    ons: List[str] = []
    saw_on = False
    i = heads[0] + 1
    while i < len(lines) and ascii_re.strip(lines[i][1]) and lines[i][1][:1] in " \t":
        no, l = lines[i]
        m = LINE.match(l)
        if not m:
            errors.append("start: line %d is not on:, for:, within: or repeat: — %s" % (no, ascii_re.strip(l)))
        else:
            key, val = m.group(1), m.group(2)
            if key == "on":
                saw_on = True
                if not val:
                    errors.append("start: line %d: on: is empty — one line: a check or an event" % no)
                elif len(val) > MAX_ON:
                    errors.append("start: line %d: on: is longer than 200 characters" % no)
                elif _control(val):
                    errors.append("start: line %d: on: has a control character" % no)
                else:
                    ons.append(val)
            elif key in got:
                errors.append("start: %s: given twice" % key)
            else:
                got[key] = val
        i += 1
    block = {"on": ons, "for": (0, ""), "within": (0, ""), "repeat": (0, "")}
    if not saw_on:
        errors.append("start: on: is required — the conditions a run may start on (one line each: a check or an event)")
    required = {
        "for": "start: for: is required — how long a condition must hold before a run starts (like 5m)",
        "within": "start: within: is required — how old an observation of a condition may be when a run is asked (like 10m)",
        "repeat": "start: repeat: is required — how long the playbook starts no run on its own after one (like 2h)",
    }
    for key in ("for", "within", "repeat"):
        if not got.get(key):
            errors.append(required[key])
    for key in ("for", "within", "repeat"):
        raw = got.get(key) or ""
        if not raw:
            continue
        secs = parse_duration(raw)
        if secs is None or secs < MIN_SECS or secs > MAX_SECS:
            errors.append("start: %s: must be a duration from 1m to 7d, like 5m or 2h; got %r" % (key, raw))
        else:
            block[key] = (secs, raw)
    return (None if errors else block), errors
