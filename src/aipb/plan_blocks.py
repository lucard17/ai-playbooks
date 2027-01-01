"""Block plans (plan spec: "A plan may be written as blocks") — a fenced ```playbook block of steps, conditions, loops and
recovery steps, parsed into the same step dicts as the table (plan_format), with string ids for `num`.

  step <id> [confirm]            who: · say: · after: · within: · require · do · ensure · else
  if <id>: <condition>           who: · say: · after: · then <body> · otherwise <body>
  for <var> in <list> [confirm]: <body>          unrolled here: <id>[<item>]
  recovery <id>                  a step that runs only from `else run <id>`
  noreturn <step id>             no `else rollback` downstream of it

Two spaces per level; a section's continuation lines are indented deeper than the section's keyword.
"""

from __future__ import annotations

from typing import Dict, List, Optional, Tuple

from . import ascii_re as re

FENCE = re.compile(r"^```(playbook|plan)\s*$")  # `plan` is the old name of the block
ID = r"(?:[0-9]{4}(?:\.[0-9]{4})*-)?[a-z][a-z0-9-]*"   # what is read: `0100-compose`, and a plain `compose` of an older plan (check refuses it)
NUMBERED = re.compile(r"^[0-9]{4}(?:\.[0-9]{4})*-[a-z][a-z0-9-]*$")  # `0300-roll`, or nested: `0300.0100-compose`
STEP = re.compile(r"^(step|recovery)\s+(%s)(\s+confirm)?$" % ID)
IF = re.compile(r"^if\s+(%s)\s*:\s*(.+)$" % ID)
WHILE = re.compile(r"^while\s+(%s)\s*:\s*(.+)$" % ID)
DO = re.compile(r"^do\s+(%s)\s*:\s*(.+)$" % ID)
FOR = re.compile(r"^for\s+([a-z][a-z0-9_]*)\s+in\s+(.+?)(\s+confirm)?\s*:$")
NORETURN = re.compile(r"^noreturn\s+(%s)$" % ID)
SINGLE = ("who", "after", "within", "say", "not-before", "not-after", "when")
LOOP_SINGLE = ("who", "after", "within", "say", "not-before", "not-after")
REFUSED_ON_LOOP = ("when", "confirm", "do", "require", "ensure")
FIELD = re.compile(r"^([a-z]+(?:-[a-z]+)?)(:?)(?:\s+(.*))?$")
VARIANT = re.compile(r"^variant\s+(\S+)\s*$")
VARIANT_NAME = re.compile(r"^[a-z][a-z0-9_-]{0,23}$")
SECTIONS = ("require", "do", "ensure", "else")
NOTE = "note"
LOOP_SECTIONS = ("else",)
ELSE = re.compile(r"^(?:fix\s+(\d{1,18})|rollback(?:\s*\((.*)\))?|stop|run\s+(%s))\s*$" % ID, re.S)
PROPOSAL = ("Why", "What changes", "What does not change", "Risks", "Rollback")
LOOPVAR = re.compile(r"\$\{([a-z][a-z0-9_]*)\}")


def fence_names(text: str) -> set:
    """The names (`playbook`, `plan`) of the block fences of the text: more than one name is a text that is not read."""
    return {m.group(1) for m in (FENCE.match(l) for l in (text or "").splitlines()) if m}


def has_block(text: str) -> bool:
    return any(FENCE.match(l) for l in (text or "").splitlines())


def _block(text: str) -> Tuple[List[Tuple[int, int, str]], List[str]]:
    """Lines of the ```playbook block: (line number, indent, text without a trailing `  # comment` on statement heads)."""
    out, inside, errors = [], False, []
    for no, raw in enumerate(text.splitlines(), 1):
        if not inside:
            inside = bool(FENCE.match(raw))
            continue
        if re.strip(raw).startswith("```"):
            return out, errors
        if not re.strip(raw):
            continue
        if "\t" in raw[:len(raw) - len(re.lstrip(raw))]:
            errors.append("line %d: a tab in the indent — use spaces" % no)
        out.append((no, len(raw) - len(raw.lstrip(" ")), re.strip(raw)))
    errors.append("the ```playbook block is not closed")
    return out, errors


def _head(text: str) -> str:
    return re.strip(re.sub(r"\s+#.*$", "", text))


class _P:
    def __init__(self, lines):
        self.L, self.i, self.errors = lines, 0, []
        self.spans = []

    def err(self, no, msg):
        self.errors.append("line %d: %s" % (no, msg))

    def body(self, indent: int, in_loop: bool = False) -> List[dict]:
        nodes = []
        while self.i < len(self.L):
            no, ind, text = self.L[self.i]
            if ind < indent:
                break
            if ind > indent:
                self.err(no, "unexpected indent: %s" % text)
                self.i += 1
                continue
            head = _head(text)
            self.i += 1
            is_loop = bool(re.match(r"^(?:while|do|for)\b", head))
            if is_loop and in_loop:
                self.err(no, "a loop inside a loop is not allowed")
                while self.i < len(self.L) and self.L[self.i][1] > ind:
                    self.i += 1
                continue
            if re.match(r"^for\b", head) and re.search(r"\bwhen\s*:", head):
                self.err(no, "when: is not allowed on a for — put when: on the steps inside the loop")
                while self.i < len(self.L) and self.L[self.i][1] > ind:
                    self.i += 1
                continue
            if re.match(r"^(?:while|do)\b", head) and re.search(r"\bwhen\s*:", head):
                self.err(no, "when: is not allowed on a %s — put when: on the steps inside the loop" % head.split()[0])
                while self.i < len(self.L) and self.L[self.i][1] > ind:
                    self.i += 1
                continue
            m = STEP.match(head)
            if m:
                node = {"t": m.group(1), "id": m.group(2), "confirm": bool(m.group(3)), "line": no}
                node.update(self.fields(ind, no))
                nodes.append(node)
                continue
            m = IF.match(head)
            if m:
                node = {"t": "if", "id": m.group(1), "cond": re.strip(m.group(2)), "line": no, "then": [],
                        "otherwise": []}
                node.update(self.fields(ind, no, branches=node, in_loop=in_loop))
                nodes.append(node)
                continue
            m = WHILE.match(head) or DO.match(head)
            if m:
                mode = "while" if head.startswith("while") else "do"
                node = {"t": mode, "id": m.group(1), "cond": re.strip(m.group(2)), "line": no, "body": []}
                node.update(self.fields(ind, no, loop=node, in_loop=True))
                if not node.get("_body_seen"):
                    self.err(no, "%s %s: no body (a body block is required)" % (mode, node["id"]))
                nodes.append(node)
                continue
            m = FOR.match(head)
            if m:
                node = {"t": "for", "var": m.group(1), "items": [x for x in re.split(r"[\s,]+", m.group(2)) if x],
                        "confirm": bool(m.group(3)), "line": no}
                nxt = self.L[self.i][1] if self.i < len(self.L) else ind
                node["body"] = self.body(nxt, True) if nxt > ind else []
                if not node["body"]:
                    self.err(no, "for without a body")
                nodes.append(node)
                continue
            m = NORETURN.match(head)
            if m:
                nodes.append({"t": "noreturn", "id": m.group(1), "line": no})
                continue
            if re.match(r"^when\s*:", head):
                self.err(no, "when: is a field of a step or recovery, not a statement of its own — a for takes no when:")
            else:
                self.err(no, "not a statement (step, recovery, if, for, while, do, noreturn): %s" % text)
        return nodes

    def fields(self, indent: int, head_no: int, branches: Optional[dict] = None, loop: Optional[dict] = None,
               in_loop: bool = False) -> dict:
        out: Dict[str, str] = {}
        last, fi = None, None
        while self.i < len(self.L):
            no, ind, text = self.L[self.i]
            if ind <= indent:
                break
            if fi is None:
                fi = ind
            if ind > fi and last:
                out[last] += "\n" + text
                if last == "note" and self.spans:
                    self.spans[-1]["end"] = no
                self.i += 1
                continue
            if ind != fi:
                self.err(no, "unexpected indent: %s" % text)
                self.i += 1
                continue
            if branches is not None and text in ("then", "otherwise"):
                self.i += 1
                nxt = self.L[self.i][1] if self.i < len(self.L) else ind
                branches[text] = self.body(nxt, in_loop) if nxt > ind else []
                if not branches[text]:
                    self.err(no, "%s without a body" % text)
                last = None
                continue
            if loop is not None and text == "body":
                self.i += 1
                nxt = self.L[self.i][1] if self.i < len(self.L) else ind
                loop["_body_seen"] = True
                loop["body"] = self.body(nxt, True) if nxt > ind else []
                if not loop["body"]:
                    self.err(no, "body without a body")
                last = None
                continue
            if branches is not None or loop is not None:
                hal = _head(text)
                if re.match(r"^variant\b", hal):
                    if branches is not None:
                        self.err(no, "variant is not allowed on an if — variants are for a step or a recovery")
                    else:
                        self.err(no, "variant is not allowed on a %s — variants are for a step or a recovery" % loop["t"])
                    self.i += 1
                    while self.i < len(self.L) and self.L[self.i][1] > ind:
                        self.i += 1
                    last = None
                    continue
            elif branches is None and loop is None:
                mv = VARIANT.match(_head(text))
                if mv:
                    self.i += 1
                    self.variant_block(ind, no, out, mv.group(1))
                    last = None
                    continue
            m = FIELD.match(text)
            key = m.group(1) if m else ""
            if loop is not None:
                if key in LOOP_SINGLE and m.group(2):
                    if key in ("say",) and key in out:
                        self.err(no, "%s given twice" % key)
                    else:
                        out[key] = re.strip(m.group(3) or "")
                        if key == "say":
                            self.spans.append({"kind": "say", "line": no, "end": no})
                    last = None
                elif key == "max" and m.group(2):
                    if key in out:
                        self.err(no, "max given twice")
                    out[key] = re.strip(m.group(3) or "")
                    last = None
                elif key == "when" and m.group(2):
                    self.err(no, "when: is not allowed on a %s — put when: on the steps inside the loop" % loop["t"])
                    last = None
                elif key in REFUSED_ON_LOOP:
                    self.err(no, "%s: is not allowed on a %s — put it on the steps inside the loop" % (key, loop["t"]))
                    last = None
                elif key in LOOP_SECTIONS and m is not None:
                    if key in out:
                        self.err(no, "%s given twice" % key)
                    out[key] = re.strip(m.group(3) or "")
                    last = key
                else:
                    self.err(no, "unknown field: %s" % text)
                    last = None
            elif key in SINGLE and m.group(2):
                if key in ("say", "when") and key in out:
                    self.err(no, "%s given twice" % key)
                if key == "when" and branches is not None:
                    self.err(no, "when: is not allowed on an if — an if is decided by its actor; write when: on a step or recovery")
                else:
                    out[key] = re.strip(m.group(3) or "")
                    if key == "say":
                        self.spans.append({"kind": "say", "line": no, "end": no})
                last = None
            elif key == NOTE or (key in SECTIONS and branches is None):
                if key in out:
                    self.err(no, "%s given twice" % key)
                out[key] = re.strip(m.group(3) or "")
                last = key
                if key == NOTE:
                    self.spans.append({"kind": "note", "start": no, "end": no, "line": no})
            else:
                self.err(no, "unknown field: %s" % text)
            self.i += 1
        return out

    def variant_block(self, indent: int, no: int, out: dict, name: str) -> None:
        """One `variant <name>` block of a step: its own `do` and `ensure` sections, each with continuation lines."""
        variants = out.setdefault("variants", {})
        dup = name in variants
        if dup:
            self.err(no, "variant %s given twice" % name)
        fields: Dict[str, str] = {}
        cur, vi = None, None
        while self.i < len(self.L):
            lno, lind, ltext = self.L[self.i]
            if lind <= indent:
                break
            self.i += 1
            if vi is None:
                vi = lind
            if lind < vi:
                self.err(lno, "unexpected indent: %s" % ltext)
                continue
            if lind > vi:
                if cur:
                    fields[cur] += "\n" + ltext
                else:
                    self.err(lno, "unexpected indent: %s" % ltext)
                continue
            m = FIELD.match(ltext)
            key = m.group(1) if m else ""
            if m and m.group(1) in ("do", "ensure"):
                if key in fields:
                    self.err(lno, "%s given twice in variant %s" % (key, name))
                fields[key] = re.strip(m.group(3) or "")
                cur = key
            else:
                self.err(lno, "unknown field in variant %s: %s" % (name, ltext))
                cur = None
        if not dup:
            variants[name] = {"do": fields.get("do", ""), "ensure": fields.get("ensure", "")}


def _else(text: str) -> dict:
    m = ELSE.match(re.strip((text or "")))
    if not m:
        return {"kind": "", "n": 0, "text": text or "", "run": ""}
    if m.group(1):
        return {"kind": "fix", "n": int(m.group(1)), "text": "", "run": ""}
    if m.group(3):
        return {"kind": "run", "n": 0, "text": "", "run": m.group(3)}
    if re.strip(text).startswith("rollback"):
        return {"kind": "rollback", "n": 0, "text": re.strip(m.group(2) or ""), "run": ""}
    return {"kind": "stop", "n": 0, "text": "", "run": ""}


def _subst(value: str, env: Dict[str, str]) -> str:
    return LOOPVAR.sub(lambda m: env.get(m.group(1), m.group(0)), value)


def _unroll(nodes: List[dict], suffix: str, env: Dict[str, str], branch, group: str, out: dict, loop: str = "") -> None:
    """Flatten the tree: steps (with their loop suffix), ifs, noreturn markers, loops by a condition; `loop` is the id of the
    condition of the loop whose body holds the node."""
    for n in nodes:
        t = n["t"]
        if t == "noreturn":
            out["_noreturn"].append((n["id"], suffix))
            continue
        if t == "for":
            for item in n["items"]:
                e = dict(env, **{n["var"]: _subst(item, env)})
                sfx = suffix + "[%s]" % _subst(item, env)
                grp = group or ("for:%d" % n["line"] if n["confirm"] else "")
                _unroll(n["body"], sfx, e, branch, grp, out, loop)
            continue
        sid = n["id"] + suffix
        out["base"].setdefault(n["id"], []).append(sid)
        out["suffix_of"][sid] = suffix
        common = {"num": sid, "who": _subst(n.get("who", ""), env), "_after": _subst(n.get("after", ""), env),
                  "within": _subst(n.get("within", ""), env), "branch": branch, "line": n["line"],
                  "group": group}
        if loop:
            common["loop"] = loop
        if n.get("say"):
            common["say"] = _subst(n["say"], env)  # the line for the person; a step without one is refused by check
        if "note" in n:
            common["note"] = n["note"]  # explanation of a flexible playbook: no value substitution
        if n.get("variants"):
            common["variants"] = {nm: {"do": _subst(v.get("do", ""), env), "ensure": _subst(v.get("ensure", ""), env)}
                                  for nm, v in n["variants"].items()}
        if "when" in n:
            common["when"] = _subst(n["when"], env)  # the condition on the values of a case; evaluated when the case is expanded
        for key in ("not-before", "not-after"):  # the window of a step: only when the step has one
            if n.get(key):
                common[key.replace("-", "_")] = _subst(n[key], env)
        if t == "if":
            cond = _subst(n["cond"], env)
            out["steps"].append(dict(common, what="if %s: %s" % (sid, cond), done=cond, kind="if",
                                     if_not={"kind": "stop", "n": 0, "text": "", "run": ""}, confirm="",
                                     require="", do="", group=""))
            _unroll(n["then"], suffix, env, (sid, "then"), group, out, loop)
            _unroll(n["otherwise"], suffix, env, (sid, "otherwise"), group, out, loop)
            continue
        if t in ("while", "do"):
            max_text = n.get("max")
            if max_text is None:
                out["errors"].append("line %d: %s %s: a %s takes max: <N> (a whole number, 1 or more)" % (n["line"], t, sid, t))
                max_n = 1
            elif not re.match(r"^[0-9]+$", max_text or ""):
                out["errors"].append("line %d: %s %s: max %r is no number of passes — a %s takes max: <N> (a whole number, 1 or more)"
                                     % (n["line"], t, sid, max_text, t))
                max_n = 1
            else:
                try:
                    max_n = re.to_int(max_text)
                except ValueError:
                    max_n = 0
                if max_n < 1:
                    out["errors"].append("line %d: %s %s: max %r is no number of passes — a %s takes max: <N> (a whole number, 1 or more)"
                                         % (n["line"], t, sid, max_text, t))
                    max_n = 1
            if "else" in n:
                raw_else = _subst(n["else"], env)
                if_not = _else(raw_else)
                if if_not["kind"] == "fix":
                    out["errors"].append("line %d: %s %s: else fix is not allowed — a loop ends by its condition (else rollback (…), stop or run <recovery>)"
                                         % (n["line"], t, sid))
                    if_not = {"kind": "", "n": 0, "text": "", "run": ""}
                elif if_not["kind"] == "":
                    out["errors"].append("line %d: %s %s: else %r — use rollback (…), stop or run <recovery>" % (n["line"], t, sid, raw_else))
                    if_not = {"kind": "", "n": 0, "text": "", "run": ""}
            else:
                if_not = {"kind": "", "n": 0, "text": "", "run": ""}
            cond = _subst(n["cond"], env)
            cfg = {"mode": t, "max": max_n, "body": []}
            out["steps"].append(dict(common, what="%s %s: %s" % (t, sid, cond), done=cond, kind="while",
                                     if_not=if_not, confirm="", require="", do="", group="", loop=cfg))
            start = len(out["steps"])
            _unroll(n["body"], suffix, env, branch, group, out, sid)
            cfg["body"] = [s["num"] for s in out["steps"][start:]]
            continue
        do = _subst(n.get("do", ""), env)
        first = do.splitlines()[0] if do else ""
        out["steps"].append(dict(common, what=sid + (": " + first if first else ""), done=_subst(n.get("ensure", ""), env),
                                 kind="recovery" if t == "recovery" else "step", if_not=_else(_subst(n.get("else", ""), env)),
                                 confirm="yes" if n.get("confirm") or group else "",
                                 require=_subst(n.get("require", ""), env), do=do))
        if t == "step" and "else" not in n:
            out["errors"].append("step %s: no else (fix <N> | rollback (…) | stop | run <recovery>)" % sid)
        if t == "step" and "ensure" not in n and not n.get("variants"):
            out["errors"].append("step %s: no ensure" % sid)


def _resolve_after(out: dict) -> None:
    for s in out["steps"]:
        refs = [re.strip(x) for x in s.pop("_after").split(",") if re.strip(x)]
        sfx = out["suffix_of"][s["num"]]
        after: List[str] = []
        for r in refs:
            if r + sfx in out["suffix_of"] and sfx:
                after.append(r + sfx)          # the same iteration
            elif r in out["base"]:
                after += out["base"][r]        # every iteration (or the plain step)
            else:
                after.append(r)                # unknown: check says so
        if s["branch"] and s["branch"][0] not in after:
            after.append(s["branch"][0])       # a branch waits for its decision
        s["after"] = after


def parse_steps(text: str) -> Tuple[Optional[dict], List[str]]:
    """{"steps": [...], "noreturn": [...]} from the ```playbook block, or (None, errors)."""
    lines, errors = _block(text)
    p = _P(lines)
    nodes = p.body(lines[0][1] if lines else 0)
    if p.i < len(p.L):  # a line less indented than the first statement: what follows would be dropped without a word
        p.err(p.L[p.i][0], "less indented than the first statement: %s" % p.L[p.i][2])
    errors += p.errors
    out = {"steps": [], "_noreturn": [], "base": {}, "suffix_of": {}, "errors": []}
    _unroll(nodes, "", {}, None, "", out)
    _resolve_after(out)
    noreturn = []
    for base, sfx in out["_noreturn"]:
        noreturn += [base + sfx] if sfx and base + sfx in out["suffix_of"] else out["base"].get(base, [base])
    ids = [s["num"] for s in out["steps"]]
    for x in sorted(set(i for i in ids if ids.count(i) > 1)):
        errors.append("%s: the id repeats" % x)
    errors += out["errors"]
    if not out["steps"]:
        errors.append("the ```playbook block has no steps")
    if errors:
        return None, errors
    return {"steps": out["steps"], "noreturn": noreturn}, []


def base_id(sid: str) -> str:
    """The id of a step without its loop suffix: `0400-gateway[gw-1]` -> `0400-gateway`."""
    return sid.split("[", 1)[0]


CODE_SPAN = re.compile(r"`(?:[^`\n]|\n(?!\s*\n))*`")   # a span may run over lines, but not over a blank one
HTML_COMMENT = re.compile(r"<!--.*?-->", re.S)


def _bare(text: str, name: str) -> bool:
    """Does `name` stand in the text as a whole word outside backticks (a code span)? A `/` before or after, a `.` before
    or a `.` and a letter after make it part of a path or a URL, not a name."""
    plain = CODE_SPAN.sub(" ", text)
    return bool(re.search(r"(?<![A-Za-z0-9_./-])%s(?![A-Za-z0-9_/-]|\.[A-Za-z0-9])" % re.escape(name), plain))


def _proposal_text(text: str) -> str:
    """The prose of the `## Proposal` section: its fenced code blocks (``` or ~~~) and HTML comments left out."""
    lines = text.splitlines()
    start = next((i for i, l in enumerate(lines) if re.match(r"^##\s+Proposal\s*$", l)), None)
    out, code = [], False
    for l in lines[start + 1:] if start is not None else []:
        if re.match(r"^##\s", l) or FENCE.match(l):
            break
        if re.strip(l).startswith(("```", "~~~")):
            code = not code
        elif not code:
            out.append(l)
    return HTML_COMMENT.sub(" ", "\n".join(out))


def bare_name_problems(text: str, plan: dict) -> List[str]:
    """A step's name in the text (Proposal, require, do, ensure, rollback text,
    an if's condition) is written in backticks: a bare one is an error."""
    names = list(dict.fromkeys(base_id(s["num"]) for s in plan["steps"] if NUMBERED.match(base_id(s["num"]))))
    out: List[str] = []
    seen = set()

    def scan(where: str, body: str) -> None:
        for n in names:
            if (where, n) not in seen and _bare(body, n):
                seen.add((where, n))
                out.append("%s: a bare step name %s in the text — write `%s`" % (where, n, n))

    scan("proposal", _proposal_text(text))
    for s in plan["steps"]:
        where = "step %s" % base_id(s["num"])
        for field, body in (("require", s.get("require")), ("do", s.get("do")),
                            ("if" if s.get("kind") in ("if", "while") else "ensure", s.get("done")),
                            ("else", s["if_not"].get("text") if s["if_not"].get("kind") == "rollback" else "")):
            if body:
                scan("%s (%s)" % (where, field), body)
        for vname, v in (s.get("variants") or {}).items():
            if isinstance(v, dict):
                for field in ("do", "ensure"):
                    if v.get(field):
                        scan("%s (variant %s %s)" % (where, vname, field), v[field])
    return out


def id_problems(plan: dict) -> List[str]:
    """The id rule: every step id is nnnn-name (an old plan is still read, but not agreed or run as new)."""
    return ["step %s: the id must be nnnn-name (four digits, a dash, a lowercase name: 0100-compose) — rename the steps "
            "and agree the playbook again" % x
            for x in dict.fromkeys(base_id(s["num"]) for s in plan["steps"]) if not NUMBERED.match(x)]


def proposal_problems(text: str) -> List[str]:
    """The `## Proposal` section with the five labels, each followed by text."""
    lines = text.splitlines()
    start = next((i for i, l in enumerate(lines) if re.match(r"^##\s+Proposal\s*$", l)), None)
    if start is None:
        return ["no '## Proposal' section (Why, What changes, What does not change, Risks, Rollback)"]
    body = []
    for l in lines[start + 1:]:
        if re.match(r"^##\s", l) or FENCE.match(l):
            break
        body.append(l)
    sec = "\n".join(body)
    out = []
    for label in PROPOSAL:
        if not re.search(r"\*\*%s[.:]?\*\*[.:]?\s*\S" % re.escape(label), sec):
            out.append("proposal: no %s" % label)
    return out


SAY_MAX = 100
# what a card, a shell or the chat would read or change in a line for the person, taken after NFKC: back-tick, quotes, `;`, `|`,
# `$`, `&`, `<`, `>`, a backslash, a mention or a link or markup (`@`, `[`, `]`, `*`, `~`, `#`), and every dash that can pass for the
# two hyphens of a flag or for the dash that parts a card line (hyphens of U+2010..U+2015, minus, `…`)
SAY_MARKS = set("`;|$&<>\\\"@[]*~#\u2010\u2011\u2012\u2013\u2014\u2015\u2212\u2026")
NAME_IN_SAY = re.compile(r"(?<![A-Za-z0-9_-])[0-9]{4}(?:\.[0-9]{4})*-[a-z]")


def say_problem(say: str) -> str:
    """What is wrong with a `say:` line, one sentence — or "". A line for the person: one line of plain words, at most SAY_MAX
    characters, with a letter or a digit in it, no command (an executable and an argument anywhere, a flag, `&&`), no step name,
    none of SAY_MARKS, no `--`, no invisible or control character. The check is of the line after NFKC, so a full-width `＄`
    or a non-breaking hyphen is what it looks like."""
    import unicodedata
    from .plan_cards import commandish_anywhere
    if not say.strip():
        return ("no say — add one under `who:`, one line for the person of what the step does, at most %d characters, no command, "
                "no step name, for example `say:     Roll the release to both hosts`" % SAY_MAX)
    for c in say:
        cat = unicodedata.category(c)
        if cat in ("Cc", "Cf", "Cs", "Co", "Zl", "Zp") or (cat == "Zs" and c != " "):
            return "say holds an invisible or control character (U+%04X) — plain words only" % ord(c)
    norm = unicodedata.normalize("NFKC", say)
    if not any(c.isalnum() for c in norm):
        return "say has no letter or digit: %r" % say
    if len(norm) > SAY_MAX:
        return "say is %d characters, at most %d" % (len(norm), SAY_MAX)
    bad = next((c for c in say + norm if c in SAY_MARKS), "")  # as written first, then as NFKC reads it
    if bad:
        return "say holds the mark %r (U+%04X) — plain words only: %r" % (bad, ord(bad), say)
    if "--" in norm:
        return "say holds `--` — plain words only: %r" % say
    if commandish_anywhere(norm):
        return "say reads as a command — say in words what the step does, the command is in `do`: %r" % say
    if NAME_IN_SAY.search(norm):
        return "say names a step — the card names it itself: %r" % say
    return ""


def block_body_lines(text: str) -> Optional[set]:
    """The 0-based line indexes of the lines inside the ```playbook fence of `text` (the block's statements, blank lines
    included), or None when a block is opened and never closed; an empty set when the text has no block."""
    from . import plan_when
    out, inside, opened = set(), False, False
    for i, (body, _) in enumerate(plan_when.split_lines(text or "")):
        if not inside:
            if FENCE.match(body):
                inside, opened = True, True
            continue
        if re.strip(body).startswith("```"):
            return out
        out.add(i)
    return None if opened else set()


def say_note_spans(text: str) -> Optional[List[dict]]:
    """The line spans of the `say:` lines and `note` blocks of the ```playbook block of `text` (1-based line numbers in
    `text`): [{"kind": "say", "line"}, {"kind": "note", "start", "end"}]. None when the block does not read."""
    lines, errors = _block(text)
    if errors:
        return None
    if not lines:
        return []
    p = _P(lines)
    p.body(lines[0][1])
    if p.i < len(p.L) or p.errors:
        return None
    return p.spans


def note_problem(where: str, note: str) -> str:
    """What is wrong with a `note` block: only an invisible or control character (a newline between continuation lines is fine)."""
    import unicodedata
    for c in note:
        if c == "\n":
            continue
        cat = unicodedata.category(c)
        if cat in ("Cc", "Cf", "Cs", "Co", "Zl", "Zp") or (cat == "Zs" and c != " "):
            return "%s: note holds an invisible or control character (U+%04X) — plain words only" % (where, ord(c))
    return ""


def note_problems(plan: dict) -> List[str]:
    """A `note` is only in a flexible playbook, and holds no invisible or control character."""
    out: List[str] = []
    ok_mode = plan.get("mode") in ("flexible", "draft")
    for s in plan["steps"]:
        if "note" not in s:
            continue
        note = s.get("note")
        line = "line %d: " % s["line"] if s.get("line") else ""
        if not ok_mode:
            out.append("%sstep %s: note is only for a flexible playbook — add Mode: flexible to the playbook" % (line, s["num"]))
            continue
        problem = note_problem("step %s" % s["num"], note or "")
        if problem:
            out.append("%s%s" % (line, problem))
    return out


def say_problems(plan: dict) -> List[str]:
    """Every step — every iteration of a loop, after its variables are put in — says in one line what it does (`say_problem`).
    The card is a pure function of the step's name and this line; the text of the step (`do`) goes into the thread as it is."""
    out, seen = [], set()
    for s in plan["steps"]:
        say = s.get("say") or ""
        if (base_id(s["num"]), say) in seen:
            continue
        seen.add((base_id(s["num"]), say))
        problem = say_problem(say)
        if problem:
            out.append("%sstep %s: %s" % ("line %d: " % s["line"] if s.get("line") else "", s["num"], problem))
    return out


def variant_stats(plan: dict) -> Tuple[int, int]:
    """(N variant blocks, M steps that have variants) of a parsed plan."""
    steps = plan.get("steps") or []
    n = sum(len(s.get("variants") or {}) for s in steps)
    m = sum(1 for s in steps if s.get("variants"))
    return n, m


def variant_problems(plan: dict, people=()) -> List[str]:
    """A `variant` block is only in a flexible playbook, on a step or recovery: two or more, each with do and ensure, a name
    `[a-z][a-z0-9_-]*` at most 24 characters, unique, and no step-level do/ensure beside them; a variant step names a role or
    bot only, not a person."""
    from . import plan_format
    people = set(people or ())
    out: List[str] = []
    flexible = plan.get("mode") == "flexible"
    for s in plan.get("steps") or []:
        vs = s.get("variants")
        if not isinstance(vs, dict) or not vs:
            continue
        line = "line %d: " % s["line"] if s.get("line") else ""
        if s.get("kind") in ("if", "while"):
            out.append("%s%s: variant is only for a step or a recovery — a condition takes no variant" % (line, s["num"]))
            continue
        if plan.get("mode") == "draft":
            out.append("%sstep %s: variant is not allowed in a draft playbook — write one step per variant" % (line, s["num"]))
            continue
        if not flexible:
            out.append("%sstep %s: variant is only for a flexible playbook — add Mode: flexible to the playbook" % (line, s["num"]))
            continue
        if s.get("do") or s.get("done"):
            out.append("%sstep %s: a step with variants takes no do or ensure of its own" % (line, s["num"]))
        for who in plan_format.performers(s.get("who") or ""):
            if "${" in who:
                out.append("%sstep %s: a variant step's who: names a role or bot, not a value (%s)" % (line, s["num"], who))
            elif who in people:
                out.append("%sstep %s: a variant step is done by a role or bot, not by a person (%s)" % (line, s["num"], who))
        for name in vs:
            if not VARIANT_NAME.match(name):
                out.append("%sstep %s: variant %r — a name is a-z, 0-9, _ and -, starting with a letter, at most 24 characters"
                           % (line, s["num"], name))
        if len(vs) < 2:
            out.append("%sstep %s: a step with variants names two or more (has %s)" % (line, s["num"], ", ".join(vs)))
        for name, v in vs.items():
            if not (isinstance(v, dict) and (v.get("do") or "").strip()):
                out.append("%sstep %s: variant %s has no do" % (line, s["num"], name))
            if not (isinstance(v, dict) and (v.get("ensure") or "").strip()):
                out.append("%sstep %s: variant %s has no ensure" % (line, s["num"], name))
    return out


def check(plan: dict, people, words=()) -> List[str]:
    """What the table check does not know: run targets, recovery use, noreturn, if conditions, leftover ${…}, a `when:` that
    was not evaluated from the values of a case."""
    from .plan_format import checkable  # noqa: F401 — the words come from the caller's check
    out = id_problems(plan) + say_problems(plan) + note_problems(plan) + variant_problems(plan, people)
    from . import plan_draft
    out += plan_draft.check_frame(plan, words)
    if not plan.get("source_problems"):  # an expanded case already named what is wrong with a `when:` left in it
        from . import plan_when
        for s in plan["steps"]:
            if "when" not in s:
                continue
            line = "line %d: " % s["line"] if s.get("line") else ""
            terms, err = plan_when.parse_condition(s.get("when") or "")
            if err:
                out.append("%sstep %s: when: %s — %s" % (line, s["num"], s.get("when") or "", err))
            else:
                out.append("%sstep %s: when: %s — a when: condition is evaluated from the values of a run (values.env); "
                           "a plain playbook has no values" % (line, s["num"], s.get("when") or ""))
    steps = {s["num"]: s for s in plan["steps"]}
    body_loop = {s["num"]: s["loop"] for s in plan["steps"] if isinstance(s.get("loop"), str)}
    for s in plan["steps"]:
        for a in s.get("after") or []:
            if a in body_loop and s.get("loop") != body_loop[a]:
                out.append("step %s: after %s — %s is a step inside the body of loop %s: a step outside the loop waits for the "
                           "condition %s (after: %s)" % (s["num"], a, a, body_loop[a], body_loop[a], body_loop[a]))
    used_rec = set()
    for s in plan["steps"]:
        r = s["if_not"].get("run")
        if r:
            if r not in steps or steps[r]["kind"] != "recovery":
                out.append("step %s: else run %s — no such recovery" % (s["num"], r))
            used_rec.add(r)
        texts = [s.get(field) or "" for field in ("who", "done", "do", "require", "within", "not_before", "not_after")]
        for v in (s.get("variants") or {}).values():
            if isinstance(v, dict):
                texts += [v.get("do") or "", v.get("ensure") or ""]
        for text in texts:
            for m in re.finditer(r"\$\{([A-Za-z_][A-Za-z0-9_]*)\}", text):
                out.append("step %s: unexpanded ${%s}" % (s["num"], m.group(1)))
    for s in plan["steps"]:
        if s["kind"] == "recovery" and s["num"] not in used_rec:
            out.append("recovery %s is never run (no step says else run %s) — if the step that used it is skipped by a when:, the recovery needs the same when:" % (s["num"], s["num"]))
    for nr in plan.get("noreturn") or []:
        if nr not in steps:
            out.append("noreturn %s — no such step" % nr)
            continue
        below, frontier = set(), [nr]
        while frontier:
            x = frontier.pop()
            for s in plan["steps"]:
                if x in s["after"] and s["num"] not in below:
                    below.add(s["num"])
                    frontier.append(s["num"])
        for x in sorted(below | {nr}):
            if x != nr and steps[x]["if_not"]["kind"] == "rollback":
                out.append("step %s: else rollback after noreturn %s — the way back is a recovery (else run …)"
                           % (x, nr))
    return out
