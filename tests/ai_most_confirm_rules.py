"""The rules `aimost confirm` applies to a card description before it posts anything.

Copied (trimmed to the validation) from ai-most 0.2.1, `src/aimost/confirm_spec.py` (`LIMITS`, `STEP_MAX`, `STEPS_MAX`,
`REQUIRED`, `LIFE_MAX_S`, `parse_life`, `EXE`, `CMD`, `FLAG`, `CHAIN`, `commandish`, `check`). The fake `aimost` in helpers.py runs them, so any card text
that the real tool refuses (exit 4, "the description is not in form") fails this suite too. When ai-most changes the rules,
copy them again and bump the version here.
"""

import math
import re

LIMITS = {"do": 160, "why": 300, "keeps": 300, "rollback": 300}
STEP_MAX, STEPS_MAX = 200, 7
LIFE_MAX_S = 7 * 24 * 3600  # a card's `ttl` at most: a week
REQUIRED = ("do", "why", "keeps", "rollback")
EXE = (r"glab|gh|git|ssh|scp|rsync|docker|podman|ansible-playbook|ansible|systemctl|journalctl|psql|mysql|curl|wget|bash|"
       r"sh|zsh|python3?|npm|npx|make|sudo|rm|mv|cp|cd|kill|pkill|terraform|tofu|kubectl|helm|jq|sed|awk|aimost|mmctl")
CMD = re.compile(r"(?:^|[;`]\s*|&&\s*|\|\|?\s*|\$\(\s*)((?:" + EXE + r")|(?:[\w./~-]*/)?bin/[\w.-]+)(?=[ \t]+[^\s`])")
FLAG = re.compile(r"(?<![\w/.-])(--[a-z][\w-]+|-[a-zA-Z])(?=[\s`=]|$)")
CHAIN = re.compile(r"&&")


def parse_life(v):
    """A card's life in seconds — a JSON number above 0 up to a week; None — not one (a string is refused)."""
    if isinstance(v, bool) or isinstance(v, str):
        return None
    try:
        x = float(v)
    except (TypeError, ValueError):
        return None
    return x if math.isfinite(x) and 0 < x <= LIFE_MAX_S else None


def _as_list(v, name, err):
    if v is None:
        return []
    if isinstance(v, str):
        return [v]
    if isinstance(v, list):
        return v
    err.append("%s: a list of strings expected, not %s" % (name, type(v).__name__))
    return []


def commandish(text):
    t = text or ""
    m = CMD.search(t) or FLAG.search(t) or CHAIN.search(t)
    return t[m.start():m.start() + 40].strip() if m else None


def check(spec):
    """[errors] of a description, as ai-most 0.2.1 words them; [] — it would be posted."""
    if not isinstance(spec, dict):
        return ["the description is a JSON object with the fields do, why, steps, keeps, rollback"]
    err, out = [], {}
    for k in REQUIRED:
        v = spec.get(k)
        v = " ".join(v.split()) if isinstance(v, str) else ""
        if not v:
            err.append("no field " + k)
            continue
        if len(v) > LIMITS[k]:
            err.append("%s: %d characters, limit %d" % (k, len(v), LIMITS[k]))
        out[k] = v
    steps = [" ".join(s.split()) for s in _as_list(spec.get("steps"), "steps", err) if isinstance(s, str) and s.strip()]
    if not steps:
        err.append("no field steps")
    if len(steps) > STEPS_MAX:
        err.append("steps: %d steps, limit %d" % (len(steps), STEPS_MAX))
    for i, s in enumerate(steps, 1):
        if len(s) > STEP_MAX:
            err.append("steps[%d]: %d characters, limit %d" % (i, len(s), STEP_MAX))
    for k, v in [(k, out.get(k, "")) for k in REQUIRED] + [("steps[%d]" % i, s) for i, s in enumerate(steps, 1)]:
        c = commandish(v)
        if c:
            err.append("%s: a command «%s» — commands go into the field commands, here — what happens, in words" % (k, c))
    if "ttl" in spec and parse_life(spec["ttl"]) is None:
        err.append("ttl: the life of the confirmation in seconds — a positive number, at most %d" % LIFE_MAX_S)
    unknown = sorted(set(spec) - set(REQUIRED) - {"steps", "mrs", "merges", "commands", "ttl"})
    if unknown:
        err.append("unknown fields: " + ", ".join(unknown))
    return err
