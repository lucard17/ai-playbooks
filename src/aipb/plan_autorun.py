"""A concept the person agreed to once runs on its own, inside bounds (playbook spec: "A concept may carry bounds for
running on its own"; change playbook-autorun, decision D24).

  autorun:                           a block of the concept's own text, outside the table / the ```playbook fence
    by:     <role>, <role>           bot roles (the `--agent` of the process — not a session title) that may start a run
    values: HOST in (host-a, host-b); SERVICE matches /[a-z]+/; REASON any       every value the concept uses
    limit:  3 per 1d                 at most N runs started by autorun per sliding window (m, h, d); `none` — no limit
    go:     none                     runs a role starts under the standing agreement begin without a go card
    term:   12h                      the standing agreement ends by itself after the term (m, h, d; at most 7d)

  {data}/concepts/<sha of realpath>.json            the standing agreement: the LATEST agreed digest, who, when, files
  {data}/concepts/<sha>.lock                        one writer per concept: count, check, record are one step
  {data}/concepts/<sha>.autoruns.jsonl              append-only: started / draft / draft-notice (deleting a run changes nothing)
  {data}/concepts/<sha>.history.jsonl               append-only: every give / off of the person

Only the person gives or withdraws it (the prompt hook: `/playbook autorun <concept> [off]`); no command does. A run is
agreed by it only inside `create` — the one place that writes an `approve` that is not the person's.
"""

from __future__ import annotations

import contextlib
import hashlib
import json
import os
import re
import sys
import time
import unicodedata
from typing import Dict, List, Optional, Tuple

from . import ascii_re, plan_blocks, plan_format, plan_source, plan_start, plan_store, procs, state

SAFE = re.compile(r"[A-Za-z0-9._:/@,=+ -]*")  # the alphabet of a value of an explicit `in (…)` list: no shell, markup or separator
SAFE_NOSPACE = re.compile(r"[A-Za-z0-9._:/@,=+-]*")  # `any` and `matches`: a space would split an argument (`x --force`)
ITEM = re.compile(r"[A-Za-z0-9._:/@=+ -]+")  # an item of `in (…)`: the same, without the comma that separates items
# the block is read as the plugin's Go code reads it: white space and digits are ASCII only (a `limit: ٣ per 1d` is no limit)
HEAD = re.compile(r"^autorun:\s*$", re.ASCII)
LINE = re.compile(r"^\s+(by|values|limit|go|term):\s*(.*?)\s*$", re.ASCII)
ROLE = re.compile(r"^[A-Za-z0-9][A-Za-z0-9._-]*$")
ENTRY = re.compile(r"\s*([A-Z][A-Z0-9_]*)\s+(?:in\s*\(([^)]*)\)|matches\s+/(.*?)/(?=\s*(?:;|$))|(any))\s*(?:;|$)", re.ASCII)
LIMIT = re.compile(r"^(\d+)\s+per\s+(\d+)\s*([mhd])$", re.ASCII)
TERM = re.compile(r"^(\d+)([mhd])$", re.ASCII)
MAX_TERM = 7 * 86400  # a card of ai-most lives a week at most
TERM_STEPS = (("30m", 1800), ("1h", 3600), ("2h", 7200), ("4h", 14400), ("8h", 28800), ("12h", 43200),
              ("1d", 86400), ("2d", 172800), ("3d", 259200), ("7d", 604800))
# forms that Python's re and the plugin's RE2 read differently: a bound written with one is refused on both sides
DIVERGENT = ("[[:", "{,", "\\p", "\\P", "\\z", "\\Z", "\\A", "\\Q", "\\E", "\\C")
MAX_REGEX = 200
PLACEHOLDER = plan_source.PLACEHOLDER


# the block ----------------------------------------------------------------------------------------------------------

def grant_line(role: str, kind: str, value: str, term: str, set_digest: str) -> str:
    """The one command line of a grant's consent card (D64), the same as the plugin's grantLine."""
    return "grant playbooks to %s %s:%s term %s set %s" % (role, kind, value, term, set_digest[:12])


def withdraw_grant_line(role: str, kind: str, value: str, grant_id: int) -> str:
    """The one command line of a grant's withdraw card, the same as the plugin's withdrawGrantLine."""
    return "withdraw the grant of playbooks to %s %s:%s grant #%d" % (role, kind, value, int(grant_id))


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


def parse_block(text: str) -> Tuple[Optional[dict], List[str]]:
    """(block, errors): {"by": [role], "values": {NAME: ("in", [items]) | ("matches", regex) | ("any", None)},
    "limit": (n, seconds, "n per period") | (0, 0, "none"), "go": "none" | "", "term": (seconds, label) | (0, "")}.
    (None, []) — the text has no `autorun:` block."""
    lines = list(_outside(text or ""))
    heads = [i for i, (_, l) in enumerate(lines) if HEAD.match(l)]
    if not heads:
        return None, []
    errors: List[str] = []
    if len(heads) > 1:
        errors.append("autorun: more than one autorun: block")
    got: Dict[str, str] = {}
    i = heads[0] + 1
    while i < len(lines) and ascii_re.strip(lines[i][1]) and lines[i][1][:1] in " \t":
        no, l = lines[i]
        m = LINE.match(l)
        if not m:
            errors.append("autorun: line %d is not by:, values:, limit:, go: or term: — %s" % (no, ascii_re.strip(l)))
        elif m.group(1) in got:
            errors.append("autorun: %s: given twice" % m.group(1))
        else:
            got[m.group(1)] = m.group(2)
        i += 1
    block = {"by": [], "values": {}, "limit": (0, 0, ""), "go": "", "term": (0, "")}
    if not got.get("by"):
        errors.append("autorun: by: is required — the roles that may start a run")
    else:
        for r in [ascii_re.strip(x) for x in got["by"].split(",")]:
            if not ROLE.match(r):
                errors.append("autorun by: %r is not a role name" % r)
            else:
                block["by"].append(r)
    errors += _values(got.get("values", ""), block["values"])
    if got.get("limit") == "none":
        block["limit"] = (0, 0, "none")
    else:
        m = LIMIT.match(got.get("limit", ""))
        if not m or int(m.group(1)) < 1 or int(m.group(2)) < 1:
            errors.append("autorun limit: is required, as '<N> per <period>' — 3 per 1d, 5 per 1h (m, h, d); got %r"
                          % got.get("limit", ""))
        else:
            block["limit"] = (int(m.group(1)), int(m.group(2)) * {"m": 60, "h": 3600, "d": 86400}[m.group(3)],
                              "%s per %s%s" % (m.group(1), m.group(2), m.group(3)))
    if "go" in got:
        if got["go"] == "none":
            block["go"] = "none"
        else:
            errors.append("autorun go: must be none — leave the line out for the go card")
    if "term" in got:
        m = TERM.match(got["term"])
        if not m or int(m.group(1)) < 1:
            errors.append("autorun term: a duration like 12h, 2d (m, h, d); got %r" % got["term"])
        else:
            secs = int(m.group(1)) * {"m": 60, "h": 3600, "d": 86400}[m.group(2)]
            if secs > MAX_TERM:
                errors.append("autorun term: at most 7d — a card lives a week at most")
            else:
                block["term"] = (secs, got["term"])
    return (None if errors else block), errors


def term_options(secs: int, label: str) -> List[dict]:
    """The options of the standing card's question for a term: the ladder below it, then the whole term as written."""
    if secs <= 0:
        return []
    out = [{"label": l, "secs": s, "meaning": "ends by itself in " + l} for l, s in TERM_STEPS if s < secs]
    out.append({"label": label, "secs": secs, "meaning": "the whole term in the playbook text"})
    return out


def _values(text: str, out: dict) -> List[str]:
    errors, pos = [], 0
    text = ascii_re.strip(text)
    while pos < len(text):
        m = ENTRY.match(text, pos)
        if not m:
            errors.append("autorun values: cannot read %r — NAME in (a, b) | NAME matches /regex/ | NAME any, separated by ;"
                          % text[pos:pos + 40])
            break
        name = m.group(1)
        if name in out:
            errors.append("autorun values: %s is bounded twice" % name)
        if m.group(4):
            out[name] = ("any", None)
        elif m.group(3) is not None:
            if len(m.group(3)) > MAX_REGEX:
                errors.append("autorun values: the regex of %s is longer than %d characters" % (name, MAX_REGEX))
            odd = next((x for x in DIVERGENT if x in m.group(3)), "")
            if odd:
                errors.append("autorun values: the regex of %s uses %s, which Python's re and the plugin's RE2 read differently — write it another way"
                              % (name, odd))
            else:
                try:
                    re.compile(m.group(3))
                except re.error as e:
                    errors.append("autorun values: the regex of %s does not compile: %s" % (name, e))
            out[name] = ("matches", m.group(3))
        else:
            items = [ascii_re.strip(x) for x in m.group(2).split(",")]
            if not all(items) or not all(ITEM.fullmatch(x) for x in items):
                errors.append("autorun values: the items of %s must be non-empty, of [A-Za-z0-9._:/@=+-] and spaces: %r"
                              % (name, m.group(2)))
            out[name] = ("in", items)
        pos = m.end()
    return errors


def describe(bound: tuple) -> str:
    kind, arg = bound
    return "in (%s)" % ", ".join(arg) if kind == "in" else "matches /%s/" % arg if kind == "matches" else "any"


SECRET = re.compile(r"[A-Za-z0-9_]*(?:TOKEN|KEY|SECRET|PASS)[A-Za-z0-9_]*", re.I)


def secret(name: str) -> bool:
    """A name that holds a secret: its value is told as changed, never shown or journaled."""
    return bool(SECRET.fullmatch(name))


def check_value(name: str, value: str, bound: tuple) -> str:
    """"" — within the bounds; else the reason (a secret's value is never in it). The alphabet is the first wall, whatever
    the bound says."""
    why = _check_value(name, value, bound)
    return "out of bounds: %s is outside its bound (the value is not shown)" % name if why and secret(name) else why


def _check_value(name: str, value: str, bound: tuple) -> str:
    kind, arg = bound
    if not (SAFE if kind == "in" else SAFE_NOSPACE).fullmatch(value):
        return ("out of bounds: %s has characters outside the safe alphabet [A-Za-z0-9._:/@,=+-]%s"
                % (name, " and spaces" if kind == "in" else " (a space only in an explicit in (…) list)"))
    if kind == "in" and value not in arg:
        return "out of bounds: %s=%s is not in (%s)" % (name, value, ", ".join(arg))
    if kind == "matches" and not re.fullmatch(arg, value):
        return "out of bounds: %s=%s does not match /%s/" % (name, value, arg)
    return ""


# the concept's own check -----------------------------------------------------------------------------------------------

def position_problems(text: str) -> List[str]:
    """Values change parameters, never the structure: in a concept with `autorun:` a placeholder may stand only in `do`,
    `ensure` and `require` (a table: the Done-when cell). A `when:` condition is the one exception that names a value
    literally — `when: NAME=value` without `${…}` — and that name is bounded by the same `autorun values:` (or `Bounds:`) as
    the value itself. `text` — the concept with its includes, placeholders in place."""
    out: List[str] = []
    head: List[str] = []
    for no, line in _outside(text):
        names = PLACEHOLDER.findall(line)
        if not names:
            if line.strip().startswith("|"):
                cells = plan_format._cells(line)
                if cells[:len(plan_format.COLUMNS)] == plan_format.COLUMNS:
                    head = cells
            continue
        if line.strip().startswith("|") and head:
            for i, c in enumerate(plan_format._cells(line)):
                if i != 4 and PLACEHOLDER.search(c):
                    out.append("line %d: ${%s} in the %s cell — a value may stand only in the Done when cell (autorun)"
                               % (no, PLACEHOLDER.search(c).group(1), head[i] if i < len(head) else "#%d" % (i + 1)))
        elif re.match(r"^#\s+(?:Playbook|Plan):", line):
            out.append("line %d: ${%s} in the title — a value may stand only in do, ensure and require (autorun)"
                       % (no, names[0]))
        else:
            out.append("line %d: ${%s} outside do / ensure / require (the goal, a note, the autorun: block …) — a value "
                       "may stand only there (autorun)" % (no, names[0]))
    plan, errors = plan_format.parse(text)
    if plan is None:
        return out + ["the concept does not parse with its placeholders in place: " + "; ".join(errors)]
    blocks = plan.get("format") == "blocks"
    for s in plan["steps"]:
        fields = [("the step id (a for header, the step line)", str(s["num"])),
                  ("who" if blocks else "the Who cell", s["who"]),
                  ("after" if blocks else "the After cell", ",".join(str(a) for a in s["after"])),
                  ("within" if blocks else "the Within cell", s["within"]),
                  ("else" if blocks else "the If not cell", " ".join(str(s["if_not"].get(k) or "") for k in ("text", "run"))),
                  ("when", s.get("when") or "")]
        if s.get("kind") in ("if", "while"):
            fields.append(("the if condition", s["done"]))
        if not blocks:
            fields += [("the Step cell", s["what"]), ("the Confirm cell", s.get("confirm") or "")]
        for label, v in fields:
            m = PLACEHOLDER.search(v or "")
            if m:
                out.append("step %s: ${%s} in %s — a value may stand only in do, ensure and require (autorun)"
                           % (s["num"], m.group(1), label))
    return out


def id_problems(spliced: str) -> List[str]:
    """The id rule for a concept: every run of it is checked as a new playbook, so a concept that breaks it is refused here."""
    plan, _ = plan_format.parse(spliced)
    if plan is None or plan.get("format") != "blocks":
        return []
    return plan_blocks.id_problems(plan) + (plan.get("bare") or [])


def _start_problems(raw: str, spliced: str) -> List[str]:
    """The problems of a concept's `start:` block: its own errors, a block without `autorun:`, a block in an include."""
    _sblock, serrors = plan_start.parse_block(raw)
    out: List[str] = list(serrors)
    if (plan_start.has_block(raw) or serrors) and not has_block(raw):
        out.append("start: needs an autorun: block — a run starts on its own only under a standing agreement")
    if plan_start.has_block(spliced) and spliced != raw and not plan_start.has_block(raw):
        out.append("start: an include carries the start: block — it belongs in the concept file itself")
    return out


def _by_problems(cfg: dict, block: dict, path: str, warnings: Optional[List[str]] = None) -> List[str]:
    """The problems of the roles of `by:` (D89): a person of `playbook.people` is always an error. When the playbook goes to a
    plugin (it is shared, or the connection the share would use is set) the plugin's authority check decides, and ai-most is not
    asked; when the plugin answers nothing (no route of an older plugin, no answer) the local check is as before, but an unknown
    role is a warning that the plugin could not be asked (it checks again at the request). With no connection: as before."""
    from . import bridge, plan as plan_cli, plan_share
    out: List[str] = []
    people = plan_cli.people(cfg)
    roles = list(block["by"])
    name = name_of(path) if path else ""
    goes = bool(name) and (plan_share.is_shared(name) or bool(bridge.connection(cfg)))
    others = []
    for b in roles:
        if b in people:
            out.append("autorun by: %s is a person — only a bot role may start a run on its own" % b)
        else:
            others.append(b)
    if goes and others:
        answer, why = bridge.role_check(cfg, name, others)
        if answer is not None:
            for b in others:
                row = answer[b]
                if row["known"]:
                    continue
                reason = row.get("reason") or "the plugin does not accept it"
                if reason == "a person":
                    out.append("autorun by: %s — a person: only a bot role may start a run on its own" % b)
                else:
                    out.append("autorun by: %s — %s" % (b, reason))
            return out
        known = plan_cli.known_actors(cfg)
        for b in others:
            if b not in known:
                msg = ("WARNING: autorun by: unknown role %r — the plugin could not be asked (%s); the plugin checks again at the "
                       "request" % (b, why or "no answer"))
                if warnings is not None:
                    warnings.append(msg)
                else:
                    print("aipb playbook: " + msg, file=sys.stderr)
        return out
    known = plan_cli.known_actors(cfg)
    for b in others:
        if b not in known:
            out.append("autorun by: unknown role %r — ai-most does not know it" % b)
    return out


def concept_problems(cfg: dict, raw: str, spliced: str, path: str = "", warnings: Optional[List[str]] = None) -> List[str]:
    """What keeps a concept with `autorun:` (or a `start:` block) from being agreed to run on its own. [] for a concept
    without either block."""
    block, errors = parse_block(raw)
    if block is None and not errors:
        out = []
        if has_block(spliced):
            out.append("autorun: an include carries the autorun: block — it belongs in the concept file itself")
        return out + _start_problems(raw, spliced)
    out = list(errors)
    if path and not plan_source.is_concept_name(path):
        out.append("autorun: the concept must be <dir>/playbook.md (or the old plan.md) in its own folder — the files beside any other concept are not "
                   "part of its digest, so an edit of a script next to %s would not withdraw the agreement"
                   % os.path.basename(path))
    if has_block(spliced) and spliced != raw and not has_block(raw):
        out.append("autorun: an include carries the autorun: block — it belongs in the concept file itself")
    if block:
        out += _by_problems(cfg, block, path, warnings)
        used = sorted(set(PLACEHOLDER.findall(spliced)) - set(plan_source.BUILTIN))
        for n in used:
            if n not in block["values"]:
                out.append("value ${%s} is not bounded — name it in autorun values: (NAME in (a, b) | NAME matches /re/ | "
                           "NAME any)" % n)
        from . import plan_when
        out += plan_when.concept_problems(spliced, block["values"])
    out += position_problems(spliced)
    out += id_problems(spliced)
    out += _start_problems(raw, spliced)
    return out


def _read(path: str) -> Optional[str]:
    try:
        with open(path, encoding="utf-8", newline="") as f:
            return f.read()
    except (OSError, UnicodeDecodeError):
        return None


def concept_check(cfg: dict, path: str, warnings: Optional[List[str]] = None) -> List[str]:
    """What keeps the concept at `path` from being agreed to autorun: the block, the bounds, the placement of
    placeholders, the files it stands on."""
    raw = _read(path)
    if raw is None:
        return ["the concept %s cannot be read" % path]
    src = plan_source.concept_src(path)
    spliced, out = plan_source.splice(raw, path)
    if not has_block(spliced):
        return ["the concept %s has no autorun: block" % path]
    try:
        shas = plan_source.files(src)
    except ValueError as e:
        out.append(str(e))
        shas = {}
    for k, sha in shas.items():
        if sha is None:
            out.append("%s %s is missing or unreadable" % (k, src[k]))
    out += plan_source.folder_problems(src, plan_source.CONCEPT_FILE)
    return out + concept_problems(cfg, raw, spliced, path, warnings)


def by_warnings(cfg: dict, path: str) -> List[str]:
    """The warning of the `by:` roles the plugin could not be asked about (D89), without printing it (a caller prints it once)."""
    raw = _read(path)
    if raw is None or not has_block(raw):
        return []
    block, _ = parse_block(raw)
    out: List[str] = []
    if block:
        _by_problems(cfg, block, path, out)
    return out


def concept_warnings(cfg: dict, path: str, include_by: bool = True) -> List[str]:
    """Not refusals: the steps that stop for a person (autonomy removes only the agreement of the run), and a role of `by:` the
    plugin could not be asked about (D89)."""
    from . import plan as plan_cli
    raw = _read(path)
    if raw is None or not has_block(raw):
        return []
    spliced, _ = plan_source.splice(raw, path)
    plan, _ = plan_format.parse(spliced)
    people = plan_cli.people(cfg)
    out = by_warnings(cfg, path) if include_by else []
    for s in (plan or {}).get("steps") or []:
        if s["who"] in people or s.get("confirm") == "yes":
            from . import plan_cards
            out.append("WARNING: this playbook stops for a person at step %s «%s» (%s) — a person's step and a Confirm go still wait"
                       % (plan_cards.name(s), plan_cards.spoken(s), s["who"]))
    return out


def run_problems(cfg: dict, src: Optional[dict], warnings: Optional[List[str]] = None) -> List[str]:
    """`check` of a run: the concept's autorun and start problems (the run's own files are checked as for any run)."""
    concept = (src or {}).get("concept") or ""
    raw = _read(concept) if concept else None
    if raw is None:
        return []
    spliced, _ = plan_source.splice(raw, concept)
    return (concept_problems(cfg, raw, spliced, concept, warnings)
            if has_block(spliced) or plan_start.has_block(spliced) else [])


def skeleton(plan: dict) -> list:
    """What a value must never change: the headers `Go:`, `Lock:`, `Night:`, `Go within:`, `Agree within:` and `Approvers:`, ids, kinds, who, after, within, confirm, else, the
    number of steps, the curator."""
    return [[plan.get("go"), plan.get("lock"), list(plan.get("approvers") or []), plan.get("night"), plan.get("go_within"), plan.get("agree_within")],
            [(s["num"], s.get("kind"), s["who"], list(s["after"]), s.get("within"), s.get("confirm"),
              json.dumps(s["if_not"], sort_keys=True), json.dumps(s.get("branch")), s.get("group"),
              json.dumps(s.get("loop"), sort_keys=True))
             for s in plan["steps"]], plan.get("curator"), sorted((plan.get("modes") or {}).items())]


def skeleton_problems(spliced: str, plan: dict) -> List[str]:
    """The parsed run against the concept parsed with its placeholders unexpanded: equal, or the run is out of bounds. A
    step of the concept that carries `when:` may be absent from the run whole; an `if` whose branches are all such steps
    may be absent with them; any other step must be there, in order, with the same skeleton. An `after:` reference to an
    absent step must equal the absent step's own `after:` list, transitively, as the expansion rewrites it."""
    from . import plan_when
    base, errors = plan_format.parse(spliced)
    if base is None:
        return ["the concept does not parse with its placeholders in place: " + "; ".join(errors)]
    message = ["out of bounds: the run's structure (steps, who, after, within, confirm, else) differs from the concept's"]
    bh, bs, bc, bm = skeleton(base)
    ph, ps, pc, pm = skeleton(plan)
    if (bh, bc, bm) != (ph, pc, pm):
        return message
    base_steps = base["steps"]
    run_nums = {s["num"] for s in plan["steps"]}
    allowed = {s["num"] for s in base_steps if "when" in s and s["num"] not in run_nums}
    changed = True
    while changed:
        changed = False
        for s in base_steps:
            if s["num"] in allowed or s["num"] in run_nums:
                continue
            if s.get("kind") == "if":
                children = [b["num"] for b in base_steps if b.get("branch") and b["branch"][0] == s["num"]]
            elif s.get("kind") == "while":
                children = list((s.get("loop") or {}).get("body") or [])
            else:
                continue
            if children and all(x in allowed for x in children):
                allowed.add(s["num"])
                changed = True
    gone_after = {}
    for s in base_steps:
        if s["num"] in allowed:
            gone_after.setdefault(s["num"], list(s["after"]))
    j = 0
    for row in ps:
        while j < len(bs) and bs[j][0] != row[0]:
            if bs[j][0] not in allowed:
                return message
            j += 1
        if j >= len(bs):
            return message
        expected = list(bs[j])
        expected[3] = plan_when._resolve_after(list(expected[3]), gone_after)
        if expected[9] != "null":
            loop = json.loads(expected[9])
            loop["body"] = [x for x in loop.get("body") or [] if x not in allowed]
            expected[9] = json.dumps(loop, sort_keys=True)
        if tuple(expected) != tuple(row):
            return message
        j += 1
    for k in range(j, len(bs)):
        if bs[k][0] not in allowed:
            return message
    return []


# the standing agreement -------------------------------------------------------------------------------------------------

def concept_name(path: str) -> str:
    """The folder name of `<dir>/playbook.md` (or the old `<dir>/plan.md`), else the file name without `.md`; "" — not addressable."""
    base = os.path.basename(path)
    name = os.path.basename(os.path.dirname(path)) if base in plan_source.CONCEPT_NAMES else (
        base[:-3] if base.endswith(".md") else base)
    return name if plan_store.valid(name) else ""


def registered_name(path: str) -> str:
    """The name a concept already has: the name of the standing record kept for it, else of a registered playbook (shared ones first)
    that is made of this very concept file (its `source.json`) — "" when it has none. A registration keeps the name it was made
    with: the folder-name rule of `concept_name` is for a concept that is not registered, never applied again to one that is."""
    rec = read_standing(path)
    if rec and rec.get("name"):
        return rec["name"]
    from . import plan_share
    want, found = os.path.realpath(path), []
    for n in plan_store.names():
        data = plan_source.raw_source(plan_store.path(n))
        try:
            data = plan_source.resolved(data) if data else None
        except (OSError, ValueError):
            data = None
        if data and not data.get("case") and data.get("concept") and os.path.realpath(data["concept"]) == want:
            found.append(n)
    return next((n for n in found if plan_share.is_shared(n)), found[0] if found else "")


def name_of(path: str) -> str:
    """The name of a concept: the one it was registered with, else the rule of `concept_name`."""
    return registered_name(path) or concept_name(path)


def cid(path: str) -> str:
    return hashlib.sha256(os.path.realpath(path).encode("utf-8")).hexdigest()[:32]


def _file(path: str, suffix: str) -> str:
    return os.path.join(state.data_dir("concepts"), cid(path) + suffix)


def standing_path(path: str) -> str:
    return _file(path, ".json")


def read_standing(path: str) -> Optional[dict]:
    try:
        with open(standing_path(path), encoding="utf-8") as f:
            data = json.load(f)
        return data if isinstance(data, dict) else None
    except (OSError, ValueError):
        return None


def write_standing(path: str, rec: dict) -> None:
    p = standing_path(path)
    with open(p + ".tmp", "w", encoding="utf-8") as f:
        json.dump(rec, f, ensure_ascii=False, indent=1)
        f.write("\n")
    os.replace(p + ".tmp", p)


def standing_valid(rec: Optional[dict], digest: str) -> bool:
    """Valid only for the digest of the LATEST agreed version, while it is not off and its term has not ended."""
    return bool(rec and rec.get("active") and rec.get("digest") == digest
                and (not rec.get("until") or state.now() < rec["until"]))


@contextlib.contextmanager
def concept_lock(path: str):
    import fcntl
    with open(_file(path, ".lock"), "a") as f:
        fcntl.flock(f, fcntl.LOCK_EX)
        try:
            yield
        finally:
            fcntl.flock(f, fcntl.LOCK_UN)


def _jappend(path: str, suffix: str, rec: dict) -> dict:
    rec = dict(rec, t=time.strftime("%Y-%m-%dT%H:%M:%S%z"), ts=state.now())
    with open(_file(path, suffix), "a", encoding="utf-8") as f:
        f.write(json.dumps(rec, ensure_ascii=False) + "\n")
    return rec


def journal(path: str) -> List[dict]:
    out = []
    try:
        with open(_file(path, ".autoruns.jsonl"), encoding="utf-8") as f:
            for line in f:
                try:
                    out.append(json.loads(line))
                except ValueError:
                    continue
    except OSError:
        pass
    return out


# finding concepts -----------------------------------------------------------------------------------------------------

def _linked(path: str) -> bool:
    return os.path.islink(path) or os.path.islink(os.path.dirname(path))


def find_concepts(cfg: dict, cwd: str = "", clashes: Optional[List[str]] = None) -> Dict[str, List[str]]:
    """{name: [paths]} of the concepts with an `autorun:` block: the folders in `playbook.concept_dirs` (default
    `work-plans`, relative to the repository of `cwd`), the concepts of existing runs, the concepts that have a record.
    A folder that holds both concept names is no concept; its refusal is appended to `clashes` (when given), for `concepts` to say."""
    found: Dict[str, List[str]] = {}

    def add(p: str) -> None:
        p = os.path.abspath(p)
        name = name_of(p)
        text = _read(p)
        if not name or text is None or not has_block(text):
            return
        for q in found.setdefault(name, []):
            if q == p or (os.path.realpath(q) == os.path.realpath(p) and not _linked(q) and not _linked(p)):
                return
        found[name].append(p)

    for d in (cfg.get("playbook") or {}).get("concept_dirs") or ["work-plans"]:
        root = d if os.path.isabs(d) else plan_source.resolve(os.path.join(cwd or os.getcwd(), "x"), d)
        try:
            children = sorted(os.listdir(root))
        except OSError:
            continue
        for c in children:
            p = os.path.join(root, c)
            if os.path.isdir(p):
                clash = plan_source.name_clash(p)
                if clash:
                    if clashes is not None:
                        clashes.append(clash)
                else:
                    add(plan_source.concept_in(p) or os.path.join(p, plan_source.CONCEPT_NAME))
            elif c.endswith(".md"):
                add(p)
    for rec in standing_records():  # the person's own records — never the concepts of runs (a bot writes those)
        add(rec["path"])
    return found


def standing_records() -> List[dict]:
    out = []
    try:
        for f in sorted(os.listdir(state.data_dir("concepts"))):
            if f.endswith(".json"):
                rec = read_json(os.path.join(state.data_dir("concepts"), f))
                if rec and rec.get("path"):
                    out.append(rec)
    except OSError:
        pass
    return out


def read_json(path: str) -> Optional[dict]:
    try:
        with open(path, encoding="utf-8") as f:
            data = json.load(f)
        return data if isinstance(data, dict) else None
    except (OSError, ValueError):
        return None


def is_path(ref: str) -> bool:
    return "/" in ref or ref.startswith("~") or ref.endswith(".md")


def _abs(ref: str, cwd: str = "") -> str:
    """A path given to the verb: `~` expanded, a relative one against the SESSION's directory (not the hook process's)."""
    ref = os.path.expanduser(ref)
    return os.path.abspath(ref if os.path.isabs(ref) else os.path.join(cwd or os.getcwd(), ref))


def resolve_concept(cfg: dict, name: str, cwd: str = "") -> Tuple[Optional[str], str]:
    """(path, error): the concept of that name (only the folders of `playbook.concept_dirs` and the person's own records
    are searched), or the file at that path; not reached through a symlink."""
    if is_path(name):
        p = _abs(name, cwd)
        text = _read(p)
        if text is None or not has_block(text):
            return None, "no concept with an autorun: block at %s" % p
        if _linked(p):
            return None, "the concept %s is reached through a symlink — refused; name the real file" % p
        return p, ""
    paths = find_concepts(cfg, cwd).get(name) or []
    if not paths:
        dirs = (cfg.get("playbook") or {}).get("concept_dirs") or ["work-plans"]
        return None, "no concept %r with an autorun: block (looked in %s and in the concepts of existing runs) — `aipb " \
                     "playbook concepts` lists them" % (name, ", ".join(dirs))
    if len(paths) > 1:
        return None, "two concepts are named %r: %s — rename one, then ask again" % (name, " and ".join(paths))
    if _linked(paths[0]):
        return None, "the concept %s is reached through a symlink — refused; name the real file" % paths[0]
    return paths[0], ""


def status(cfg: dict, path: str) -> Tuple[str, str]:
    """(code, text): none | agreed | expired | withdrawn | off | invalid."""
    std = read_standing(path)
    digest = plan_source.concept_digest(path)
    if not std:
        return "none", "not agreed"
    if standing_valid(std, digest):
        term = ", term %s" % std["term"] if std.get("term") else ""
        return "agreed", "agreed @%s by %s %s%s" % (digest[:8], std.get("by"), std.get("t"), term)
    if not std.get("active"):
        return "off", "off (by %s %s, was @%s)" % (std.get("off_by"), std.get("off_t"), (std.get("digest") or "")[:8])
    if std.get("until") and state.now() >= std["until"]:
        return "expired", "expired — the term ended %s" % time.strftime("%Y-%m-%dT%H:%M:%S%z", time.localtime(std["until"]))
    return "withdrawn", "withdrawn — the concept, an include or a file beside it changed since @%s (%s)" % (
        (std.get("digest") or "")[:8], std.get("t"))


def listing(cfg: dict, cwd: str = "") -> int:
    clashes: List[str] = []
    found = find_concepts(cfg, cwd, clashes)
    for c in clashes:
        print("aipb playbook: " + c)
    if not found:
        if not clashes:
            print("aipb playbook: no concept with an autorun: block found")
        return 0
    from . import plan_lifecycle, plan_request
    shared = {p: plan_request.shared_name(p) for name in found for p in found[name]}
    archived = plan_lifecycle.archived_names(cfg) if any(shared.values()) else None  # one question to the server, only for shared concepts
    for name in sorted(found):
        for p in found[name]:
            note = "  DUPLICATE name" if len(found[name]) > 1 else ("  SYMLINK" if _linked(p) else "")
            if archived and shared[p] in archived:
                note += "  ARCHIVED (no new runs)"
            print("%-28s %s  %s%s" % (name, status(cfg, p)[1], p, note))
    return 0


def show_concept(cfg: dict, name: str, cwd: str = "") -> int:
    import sys
    path, err = resolve_concept(cfg, name, cwd)
    if not path:
        print("aipb playbook: " + err, file=sys.stderr)
        return 1
    raw = _read(path) or ""
    src = plan_source.concept_src(path)
    spliced, _ = plan_source.splice(raw, path)
    try:
        shas = plan_source.files(src)
    except ValueError as e:
        print("aipb playbook: " + str(e), file=sys.stderr)
        return 1
    print("concept %s — %s" % (name, os.path.realpath(path)))
    print(spliced.rstrip("\n"))
    print("-" * 40)
    block, _ = parse_block(raw)
    if block:
        print("placeholders:")
        for n in sorted(set(PLACEHOLDER.findall(spliced))):
            print("  ${%s}  %s" % (n, describe(block["values"][n]) if n in block["values"] else
                                   "built in (the name of the run)" if n in plan_source.BUILTIN else "NOT BOUNDED"))
        if block["term"][0]:
            print("term     %s" % block["term"][1])
    for k in plan_source.keys(src):
        print("%-8s %s  sha256 %s" % (k, src[k], shas[k] or "MISSING"))
    print("digest   %s" % plan_source.digest(src, shas))
    print("standing %s" % status(cfg, path)[1])
    warns: List[str] = []
    out = concept_check(cfg, path, warns)
    for p in out:
        print("aipb playbook: " + p, file=sys.stderr)
    for w in warns + concept_warnings(cfg, path, include_by=False):
        print("aipb playbook: " + w, file=sys.stderr)
    return 1 if out else 0


def _off(ref: str, by: str, sid: str, cwd: str) -> Tuple[bool, str]:
    """`off` by name withdraws EVERY active record of that name (a decoy of the same name cannot keep one alive); by path —
    the record of that file."""
    want = os.path.realpath(_abs(ref, cwd)) if is_path(ref) else ""
    hit, done = [], []
    for rec in standing_records():
        if (os.path.realpath(rec["path"]) == want) if want else ((rec.get("name") or concept_name(rec["path"])) == ref):
            hit.append(rec)
    for rec in hit:
        with concept_lock(rec["path"]):
            cur = read_standing(rec["path"]) or rec
            if cur.get("active"):
                write_standing(rec["path"], dict(cur, active=False, off_by=by,
                                                 off_t=time.strftime("%Y-%m-%dT%H:%M:%S%z")))
                _jappend(rec["path"], ".history.jsonl", {"ev": "off", "by": by, "sid": sid, "digest": cur.get("digest")})
                done.append("%s @%s" % (rec["path"], (cur.get("digest") or "")[:8]))
    if not hit:
        gone = ["%s (%s)" % (r.get("name") or concept_name(r["path"]), r["path"]) for r in standing_records()
                if r.get("active") and not os.path.isfile(r["path"])]
        return True, ("autorun was never agreed for concept %s — nothing to withdraw%s" % (ref, (
            ". Active agreements whose concept file is no longer at its path (a move or a rename) — `off` them by name: %s"
            % "; ".join(gone)) if gone else ""))
    if not done:
        return True, "autorun is already off for concept %s" % ref
    return True, ("autorun is off for concept %s: %s. A bot can start no more runs of it; runs already started go on — stop "
                  "one with aipb playbook stop <run> <step> --why \"…\"" % (ref, "; ".join(done)))


def person_verb(cfg: dict, name: str, off: bool, sid: str, by: str, cwd: str = "") -> Tuple[bool, str]:
    """`/playbook autorun <concept> [off]` — the person's standing agreement (the prompt hook is its only door)."""
    from . import plan_share
    found, _ = resolve_concept(cfg, name, cwd)
    shared = (name_of(found) if found else "") or name
    if plan_share.is_shared(shared):  # the plugin holds the standing agreement of a shared concept (Decision 30); a local record is not read by it
        return False, ("not changed — %s is shared to the plugin, which keeps its standing agreement: the person gives or withdraws it on a card "
                       "(`aipb playbook autorun-ask %s%s`), and this verb would only write a local record the plugin never reads"
                       % (shared, shared, " off" if off else ""))
    if off:
        return _off(name, by, sid, cwd)
    path, err = resolve_concept(cfg, name, cwd)
    if not path:
        return False, err
    name = name_of(path) or name
    if plan_start.has_block(_read(path) or ""):
        return False, ("not agreed — the concept has a start: block: the plugin checks its start conditions under a standing "
                       "agreement; share it (aipb playbook share %s) and give it on the card: aipb playbook autorun-ask %s" % (name, name))
    real = os.path.realpath(path)
    with concept_lock(path):
        warns: List[str] = []
        problems = concept_check(cfg, path, warns)
        if problems:
            return False, "not agreed — concept %s cannot be agreed to autorun yet:\n- %s" % (name, "\n- ".join(problems))
        src = plan_source.concept_src(path)
        try:
            shas = plan_source.files(src)
        except ValueError as e:
            return False, str(e)
        digest = plan_source.digest(src, shas)
        block = parse_block(_read(path) or "")[0]
        until = int(state.now() + block["term"][0]) if block["term"][0] else 0
        rec = {"path": real, "digest": digest, "by": by, "sid": sid, "via": "terminal", "active": True,
               "t": time.strftime("%Y-%m-%dT%H:%M:%S%z"), "name": name, "until": until, "term": block["term"][1],
               "files": {k: {"path": src[k], "sha": shas[k]} for k in plan_source.keys(src)}}
        write_standing(path, rec)
        _jappend(path, ".history.jsonl", {"ev": "give", "by": by, "sid": sid, "digest": digest, "until": until})
    block = block or parse_block(_read(path) or "")[0]
    warns += concept_warnings(cfg, path, include_by=False)
    limit = "no limit" if block["limit"][2] == "none" else "limit " + block["limit"][2]
    go = ", runs start without a go card" if block["go"] == "none" else ""
    term = ", term %s (until %s)" % (block["term"][1], time.strftime("%Y-%m-%dT%H:%M:%S%z", time.localtime(rec["until"]))) \
        if block["term"][0] else ""
    return True, ("autorun agreed: concept %s (%s) @%s by %s. Bots of the role %s may now create runs of it that start on their "
                  "own, inside: %s; %s%s%s. An edit of the concept, an include or a file beside it withdraws this; "
                  "/playbook autorun %s off ends it.%s" % (
                      name, real, digest[:8], by, ", ".join(block["by"]),
                      "; ".join("%s %s" % (k, describe(v)) for k, v in sorted(block["values"].items())) or "no values",
                      limit, go, term, name, "".join(" " + w for w in warns)))


def not_a_person_session(sid: str = "") -> str:
    """"" when the prompting session may give or withdraw a standing agreement (an interactive session without a role);
    else why not: a bot could type the verb into its own prompt. `sid` is the prompting session's id (the nearest claude)."""
    from . import plan as plan_cli
    # the WHOLE chain: a bot in `claude --agent devops` can run `claude -p "/playbook autorun X"` — the nearest claude is plain
    nearest = True
    for p in procs.ancestors(os.getpid()):
        if not procs.is_claude(p):
            continue
        args = procs.cmdline(p)
        f = procs.flags(args)
        flag = "--agent" if f["agent"] else "--print" if f["print"] else "--bg" if f["bg"] else ""
        if flag:
            role = " (the role %s)" % f["agent"] if f["agent"] else ""
            return ("a Claude process above this one runs with %s%s (a role, a background or a print session) — only a "
                    "person's own interactive session may give or withdraw a standing agreement" % (flag, role))
        if not nearest and (f["resume"] is not None or f["cont"]) and not plan_cli.resumed_names(args):
            return ("a Claude process above this one was resumed (--resume or --continue) with no name to judge it by — a "
                    "claude nested in another claude is not a person typing; only a person's own interactive session may "
                    "give or withdraw a standing agreement")
        role, cannot = plan_cli.resumed_role(args, sid if nearest else "")
        if role or cannot:
            return ("a Claude process above this one was resumed (--resume, -r, --continue or -c) %s — only a person's own "
                    "interactive session may give or withdraw a standing agreement" % (
                        "as the role %s, which has no --agent flag now" % role if role else
                        "and ai-most could not say whether it is a role"))
        nearest = False
    if procs.in_background():
        return "this is a background session — only a person's own interactive session may give or withdraw a standing agreement"
    return ""


def eligible(cfg: dict, concept: str) -> bool:
    """The caller takes the autorun path only when its ROLE (verified against its own session id) is in `by:` of a valid
    block; anyone else — a person, a session without a role — gets the ordinary `new --run`."""
    from . import plan as plan_cli
    block, _ = parse_block(_read(concept) or "")
    who = plan_cli.caller()
    return bool(block and who[0] and who[1] in block["by"])


# a run started by autorun -------------------------------------------------------------------------------------------------

def _between() -> None:
    """Between the check and the record — a seam for the tests (a file swapped here must not be agreed)."""


def evaluate(cfg: dict, name: str, case: str, who: Tuple[str, str, str]) -> dict:
    """Everything `create` decides, from ONE read of the bytes: {"reason": "" when the run is inside the bounds,
    "block", "standing", "src", "digest", "files", "values"}. Never writes."""
    from . import plan as plan_cli
    cname, role, _ = who
    ev = {"reason": "", "block": None, "standing": None, "src": None, "digest": "", "files": {}, "values": {}, "concept": ""}

    def no(reason: str) -> dict:
        ev["reason"] = reason
        return ev

    src, err = plan_source.case_source(case, True)
    if not src or not src.get("concept"):
        return no(err or "values.env names no concept ('# concept: <path>')")
    ev["src"], ev["concept"] = src, src["concept"]
    blobs, xbits = plan_source.snapshot(src)
    try:
        shas = plan_source.files_of(src, blobs, xbits)
    except ValueError as e:
        return no(str(e))
    ev["files"] = {k: {"path": src[k], "sha": shas[k]} for k in plan_source.keys(src)}
    ev["digest"] = plan_source.digest(src, shas)
    texts = {}
    for k in plan_source.keys(src):
        if not k.startswith(plan_source.BYTE_KEYS):
            texts[k] = plan_source.text_of(blobs.get(k))
            if texts[k] is None:
                return no("%s %s is missing or not UTF-8" % (k, src[k]))
    raw = texts["concept"]
    if plan_start.has_block(raw):
        return no("the concept has a start: block: the plugin checks its start conditions — share the playbook (aipb playbook share) "
                  "and let the role ask on the server")
    block, errors = parse_block(raw)
    ev["block"] = block
    if block is None:
        return no("the concept has no valid autorun: block (%s)" % ("; ".join(errors) or "none"))
    cname_c = name_of(src["concept"])
    if not cname:
        return no("no named session — a bare script has no identity; a trigger wakes the bot's session and the bot creates "
                  "the run")
    if not role or role not in block["by"]:
        return no("%s (role %s) may not start it — by: %s" % (cname, role or "none", ", ".join(block["by"])))
    sub = {k: src[k] for k in plan_source.keys(src) if k == "concept" or k.startswith((plan_source.INCLUDE,
                                                                                        plan_source.CONCEPT_FILE))}
    std = read_standing(src["concept"])
    ev["standing"] = std
    if not std:
        return no("no standing agreement for the concept %s — the person: /playbook autorun %s" % (cname_c, cname_c))
    if not std.get("active"):
        return no("the standing agreement of concept %s was withdrawn (off by %s)" % (cname_c, std.get("off_by")))
    if std.get("until") and state.now() >= std["until"]:
        return no("the standing agreement of concept %s has expired (term %s) — the person agrees again: /playbook autorun %s"
                  % (cname_c, std.get("term") or "", cname_c))
    if std.get("digest") != plan_source.digest(sub, {k: shas[k] for k in sub}):
        return no("the concept %s changed after the standing agreement of %s — the person agrees again: /playbook autorun %s"
                  % (cname_c, std.get("t"), cname_c))
    if {k: shas[k] for k in sub} != {k: (v or {}).get("sha") for k, v in (std.get("files") or {}).items()}:
        return no("the files of the concept differ from the record of the standing agreement of %s" % std.get("t"))
    reader = plan_source.reader(src, texts)
    spliced, sprob = plan_source.splice(raw, src["concept"], reader)
    probs = concept_problems(cfg, raw, spliced, src["concept"])
    if probs:
        return no("the concept does not pass the autorun check: " + "; ".join(probs[:3]))
    entries = sorted(os.listdir(src["case"]))
    if entries != ["values.env"]:
        return no("the run's folder holds more than values.env (%s) — an autorun run has only values.env, so that nothing "
                  "the bot wrote goes unseen" % ", ".join(e for e in entries if e != "values.env"))
    values_text = texts["values"]
    for ch in values_text:
        if ch != "\n" and unicodedata.category(ch) in ("Cc", "Zl", "Zp"):
            return no("values.env has a control character or a line separator (U+%04X) — refused" % ord(ch))
    values, verr = plan_source.parse_values(values_text)
    if verr:
        return no("values.env: " + "; ".join(verr))
    ev["values"] = values
    bad = []
    for k, v in values.items():
        bound = block["values"].get(k)
        r = ("out of bounds: %s is not bounded by the concept's autorun values" % k) if bound is None else check_value(k, v, bound)
        if r:
            bad.append(r)
    if bad:
        return no("; ".join(bad))
    text, hard, bproblems = plan_source.build(src, name, texts)
    if text is None:
        return no("; ".join(hard))
    plan, perr = plan_format.parse(text)
    if plan is None:
        return no("the run does not parse: " + "; ".join(perr + bproblems))
    plan["source_problems"] = bproblems
    words = (cfg.get("playbook") or {}).get("check_words") or []
    cprob = plan_format.check(plan, plan_cli.known_actors(cfg), plan_cli.people(cfg), words, plan_cli.channels(cfg))
    if cprob:
        return no("the run does not pass check: " + "; ".join(cprob[:3]))
    sk = skeleton_problems(spliced, plan)
    if sk:
        return no(sk[0])
    n, period, text_l = block["limit"]
    if n:
        window = state.now() - period
        started = [r for r in journal(src["concept"]) if r.get("ev") == "started" and float(r.get("ts") or 0) > window]
        if len(started) >= n:
            return no("limit %s reached (%d started in the window)" % (text_l, len(started)))
    return ev


def create(cfg: dict, name: str, case: str, who: Optional[Tuple[str, str, str]] = None) -> dict:
    """`aipb playbook new --run <dir>` of a concept with an `autorun:` block: {"outcome": agreed | draft | refused,
    "name", "reason", "concept", …}. The decision, the run's `approve` and the concept's journal are written under the
    concept's lock — two triggers cannot both pass a limit of one."""
    from . import plan as plan_cli
    who = who or plan_cli.caller()
    out = {"outcome": "refused", "name": name, "reason": "", "caller": who[0], "concept": ""}
    src, err = plan_source.case_source(case, True)
    if not src or not src.get("concept"):
        out["reason"] = err or "values.env names no concept ('# concept: <path>')"
        return out
    concept = src["concept"]
    out["concept"] = name_of(concept)
    notify_draft = False
    with concept_lock(concept):
        if plan_store.read(name)[0] is not None or plan_store.source(name):
            out["reason"] = "playbook %r exists" % name
            return out
        ev = evaluate(cfg, name, case, who)
        block = ev["block"]
        n, period = (block["limit"][:2] if block else (10, 86400))
        if not ev["reason"]:
            _between()
        elif n and len([r for r in journal(concept) if r.get("ev") == "draft" and float(r.get("ts") or 0) > state.now() - period]) >= n:
            out["reason"] = ("too many autorun drafts of this concept (%d per %ds) — no more are created until the person "
                             "has looked at them: aipb playbook ls; last reason: %s" % (n, period, ev["reason"]))
            return out
        with plan_store.locked(name):
            plan_source.write_source(plan_store.path(name), {"case": src["case"], "autorun": True}, "")
            if ev["reason"]:
                plan_store.append(name, {"ev": "autorun-draft", "by": who[0], "sid": who[2], "reason": ev["reason"]})
                _jappend(concept, ".autoruns.jsonl", {"ev": "draft", "run": name, "caller": who[0], "reason": ev["reason"]})
                last = max([float(r.get("ts") or 0) for r in journal(concept) if r.get("ev") == "draft-notice"] or [0])
                notify_draft = n == 0 or state.now() - last >= period
            else:
                std = ev["standing"]
                plan_store.append(name, {"ev": "approve", "by": who[0], "via": "autorun", "sid": who[2], "sha": ev["digest"],
                                         "files": ev["files"], "standing_by": std.get("by"), "standing": std.get("digest"),
                                         "values": ev["values"]})
                _jappend(concept, ".autoruns.jsonl", {"ev": "started", "run": name, "caller": who[0], "role": who[1],
                                                      "values": ev["values"], "standing": std.get("digest")})
    out.update(outcome="draft" if ev["reason"] else "agreed", reason=ev["reason"])
    std = ev["standing"] or {}
    out.update(standing_by=std.get("by") or "", standing=(std.get("digest") or "")[:8])
    from . import plan_handover
    try:
        if ev["reason"]:
            if notify_draft and plan_handover.autorun_draft_notice(cfg, name, out["concept"], who[0], ev["reason"], std, period):
                with concept_lock(concept):  # the period's notice is given only when it was sent: else the next draft tries again
                    _jappend(concept, ".autoruns.jsonl", {"ev": "draft-notice", "run": name})
        else:
            plan_handover.autorun_started(cfg, name, who[0], ev["values"], std)
    except Exception as e:  # a notice never undoes a run
        state.log("playbook", "%s autorun notice: %r" % (name, e))
    return out
