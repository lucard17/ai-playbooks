"""`when:` — a step or recovery block that stands only for some values of a case (plan spec, "A step may be chosen by the
values of a case").

  when: ROLL_MAIN=yes
  when: TIER in (main, staging)
  when: ROLL_MAIN=yes and TIER in (main, staging)

One line; forms `NAME=value` and `NAME in (a, b, c)`; terms joined by `and` (lower case, ASCII). NAME is an upper case value
name of the case, written literally — values are not substituted into `when:`, and a placeholder `${…}` is refused. A literal
is a word of letters, digits and `._:/@+-` (no space, comma, parenthesis or `=`). No `!`, `not` or `or`.

The condition is evaluated when the case is expanded (plan_source.expand): a false step is removed whole from the text that is
agreed, posted, rendered and executed; a kept step carries no `when:` line; an `after:` reference to a skipped step is replaced,
transitively, by the skipped step's own `after:` (the skipped id stays reserved); a `noreturn` of a skipped step and an `else run` of a skipped recovery are refused; a case
where every step is skipped is refused.
"""

from __future__ import annotations

from typing import Dict, Iterable, List, Optional, Tuple

from . import ascii_re as re

NAME = re.compile(r"^[A-Z][A-Z0-9_]*$")
LITERAL = re.compile(r"^[A-Za-z0-9._:/@+-]+$")
KEYWORDS = re.compile(r"(?:^|[ \t])(not|or)(?:[ \t]|$)")
LINE_END_CHARS = "\n\v\f\x1c\x1d\x1e\x85  \r"


def parse_condition(text: str) -> Tuple[Optional[List[Tuple[str, Tuple[str, ...]]]], str]:
    """(terms, "") or (None, what is wrong with the condition). A term is (NAME, (literal, …))."""
    s = re.strip(text or "")
    if not s:
        return None, "empty condition — write NAME=value or NAME in (a, b)"
    if "${" in s:
        return None, "a placeholder ${…} is not allowed — name the value itself, values are not substituted into when"
    if "!" in s:
        return None, "`!` is not allowed — write NAME=value or NAME in (a, b), terms joined by and"
    m = KEYWORDS.search(s)
    if m:
        return None, "`%s` is not allowed — write NAME=value or NAME in (a, b), terms joined by and" % m.group(1)
    terms: List[Tuple[str, Tuple[str, ...]]] = []
    i, n = 0, len(s)

    def skip_ws() -> None:
        nonlocal i
        while i < n and s[i] in " \t":
            i += 1

    def is_name_char(c: str) -> bool:
        return "A" <= c <= "Z" or "0" <= c <= "9" or c == "_"

    while i < n:
        skip_ws()
        if i >= n:
            break
        j = i
        while j < n and is_name_char(s[j]):
            j += 1
        name = s[i:j]
        if not name or not NAME.match(name):
            return None, "expected NAME=value or NAME in (a, b) (NAME is capital letters, digits and _): %r" % s[i:]
        i = j
        skip_ws()
        if i < n and s[i] == "=":
            i += 1
            skip_ws()
            j = i
            while j < n and s[j] not in " \t":
                j += 1
            lit = s[i:j]
            if not lit:
                return None, "expected a value after %s=: %r" % (name, s[i:])
            if not LITERAL.match(lit):
                return None, "the value %r of %s is not a word of letters, digits and ._:/@+-" % (lit, name)
            terms.append((name, (lit,)))
            i = j
        else:
            j = i
            while j < n and s[j].isalpha() and s[j].isascii():
                j += 1
            word = s[i:j]
            if word != "in":
                return None, "expected = or in after %s: %r" % (name, s[i:])
            i = j
            skip_ws()
            if i >= n or s[i] != "(":
                return None, "expected ( after %s in: %r" % (name, s[i:])
            i += 1
            close = s.find(")", i)
            if close < 0:
                return None, "missing ) after %s in (…)" % name
            inner = s[i:close]
            if "(" in inner:
                return None, "a ( inside %s in (…)" % name
            items: List[str] = []
            for part in inner.split(","):
                item = re.strip(part)
                if not item:
                    return None, "an empty item in %s in (…)" % name
                if not LITERAL.match(item):
                    return None, "the item %r of %s in (…) is not a word of letters, digits and ._:/@+-" % (item, name)
                items.append(item)
            terms.append((name, tuple(items)))
            i = close + 1
        skip_ws()
        if i >= n:
            break
        and_at = i
        j = i
        while j < n and s[j].isalpha() and s[j].isascii():
            j += 1
        if s[and_at:j] != "and" or j >= n or s[j] not in " \t":
            return None, "expected and between terms: %r" % s[and_at:]
        i = j
        skip_ws()
        if i >= n:
            return None, "expected a term after and: %r" % s
    if not terms:
        return None, "empty condition — write NAME=value or NAME in (a, b)"
    return terms, ""


def holds(terms: List[Tuple[str, Tuple[str, ...]]], values: Dict[str, str]) -> bool:
    for name, lits in terms:
        if values.get(name) not in lits:
            return False
    return True


# ── the block structure of a text, for scanning and filtering ──────────────────────────────────────────────────────────

def split_lines(text: str) -> List[Tuple[str, str]]:
    """[(body, line ending)] as Python's str.splitlines(keepends=True) splits (the line ends the plan parser knows)."""
    out: List[Tuple[str, str]] = []
    start, i, n = 0, 0, len(text)
    while i < n:
        c = text[i]
        if c == "\r":
            if i + 1 < n and text[i + 1] == "\n":
                out.append((text[start:i], text[i:i + 2]))
                i += 2
            else:
                out.append((text[start:i], c))
                i += 1
            start = i
        elif c in LINE_END_CHARS:
            out.append((text[start:i], c))
            i += 1
            start = i
        else:
            i += 1
    if start < n:
        out.append((text[start:], ""))
    return out


class _Structure:
    """The lines and nodes of the first ```playbook block: enough of the block grammar to find a step's `when:` field and its
    lines. Malformed lines are left untouched for plan_blocks to report."""

    def __init__(self, text: str):
        from . import plan_blocks
        self.pb = plan_blocks
        self.lines = split_lines(text)
        self.entries: List[Tuple[int, int, str, str]] = []
        self.nodes: List[dict] = []
        self.closed = False
        inside, started = False, False
        for li, (body, _) in enumerate(self.lines):
            if not inside:
                if plan_blocks.FENCE.match(body):
                    inside, started = True, True
                continue
            if re.strip(body).startswith("```"):
                self.closed = True
                break
            if not re.strip(body):
                continue
            indent = len(body) - len(body.lstrip(" "))
            self.entries.append((li, indent, re.strip(body), body))
        if started and self.closed:
            p = _P(self.entries)
            self.nodes = p.body(self.entries[0][1] if self.entries else 0)


class _P:
    def __init__(self, entries):
        from . import plan_blocks
        self.pb = plan_blocks
        self.E = entries
        self.i = 0

    def body(self, indent: int) -> List[dict]:
        nodes: List[dict] = []
        while self.i < len(self.E):
            li, ind, text, body = self.E[self.i]
            if ind < indent:
                break
            if ind > indent:
                self.i += 1
                continue
            head = self.pb._head(text)
            self.i += 1
            m = self.pb.STEP.match(head)
            if m:
                node = {"t": m.group(1), "id": m.group(2), "line": li, "start": li, "end": li, "fields": {}}
                self.fields(ind, None, node)
                nodes.append(node)
                continue
            m = self.pb.IF.match(head)
            if m:
                node = {"t": "if", "id": m.group(1), "line": li, "start": li, "end": li, "fields": {}, "branches": []}
                self.fields(ind, node, node)
                nodes.append(node)
                continue
            m = self.pb.WHILE.match(head) or self.pb.DO.match(head)
            if m:
                mode = "while" if head.startswith("while") else "do"
                node = {"t": mode, "id": m.group(1), "line": li, "start": li, "end": li, "fields": {}, "body": [], "had_body": False}
                self.fields(ind, node, node)
                if node["body"]:
                    node["end"] = max(node["end"], node["body"][-1]["end"])
                nodes.append(node)
                continue
            m = self.pb.FOR.match(head)
            if m:
                node = {"t": "for", "line": li, "start": li, "end": li, "body": [], "had_body": False}
                nxt = self.E[self.i][1] if self.i < len(self.E) else ind
                if nxt > ind:
                    node["body"] = self.body(nxt)
                    node["had_body"] = bool(node["body"])
                if node["body"]:
                    node["end"] = max(node["end"], node["body"][-1]["end"])
                nodes.append(node)
                continue
            m = self.pb.NORETURN.match(head)
            if m:
                nodes.append({"t": "noreturn", "id": m.group(1), "line": li, "start": li, "end": li})
                continue
        return nodes

    def fields(self, indent: int, branches: Optional[dict], node: dict) -> None:
        pb = self.pb
        fi = None
        last = None
        while self.i < len(self.E):
            li, ind, text, body = self.E[self.i]
            if ind <= indent:
                break
            node["end"] = max(node["end"], li)
            if fi is None:
                fi = ind
            if ind > fi and last:
                self.i += 1
                continue
            if ind != fi:
                self.i += 1
                continue
            if branches is not None and branches["t"] == "if" and text in ("then", "otherwise"):
                self.i += 1
                nxt = self.E[self.i][1] if self.i < len(self.E) else ind
                b = self.body(nxt) if nxt > ind else []
                branch = {"name": text, "line": li, "body": b, "had_body": bool(b),
                          "end": b[-1]["end"] if b else li}
                node["branches"].append(branch)
                node["end"] = max(node["end"], branch["end"])
                last = None
                continue
            if branches is not None and branches["t"] in ("while", "do") and text == "body":
                self.i += 1
                nxt = self.E[self.i][1] if self.i < len(self.E) else ind
                b = self.body(nxt) if nxt > ind else []
                branches["body"] = b
                branches["had_body"] = bool(b)
                branches["end"] = max(branches["end"], b[-1]["end"] if b else li)
                last = None
                continue
            m = pb.FIELD.match(text)
            key = m.group(1) if m else ""
            if branches is not None and branches["t"] in ("while", "do"):
                if key in pb.LOOP_SINGLE and m and m.group(2):
                    node["fields"][key] = {"value": re.strip(m.group(3) or ""), "line": li, "body": body}
                    last = None
                elif key == "max" and m and m.group(2):
                    node["fields"][key] = {"value": re.strip(m.group(3) or ""), "line": li, "body": body}
                    last = None
                elif key == "else" and m is not None:
                    node["fields"][key] = {"value": re.strip(m.group(3) or ""), "line": li, "body": body}
                    last = key
                # other fields are refused by plan_blocks: leave the line for it
            elif key in pb.SINGLE and m and m.group(2):
                if key == "when" and branches is not None:
                    pass  # the parser refuses `when:` on an if; leave the line for it
                else:
                    node["fields"][key] = {"value": re.strip(m.group(3) or ""), "line": li, "body": body}
                last = None
            elif key in pb.SECTIONS and branches is None:
                node["fields"][key] = {"value": re.strip(m.group(3) or ""), "line": li, "body": body}
                last = key
            self.i += 1


def _walker(nodes: List[dict]):
    for n in nodes:
        yield n
        if n["t"] in ("for", "while", "do"):
            yield from _walker(n.get("body") or [])
        elif n["t"] == "if":
            for b in n.get("branches") or []:
                yield from _walker(b["body"])


def _structure(text: str) -> Optional[_Structure]:
    st = _Structure(text)
    if not st.closed:
        return None
    return st


def conditions(text: str) -> List[dict]:
    """[{"line", "step", "text", "index"}] of every `when:` field of a step or recovery block, in the text's order."""
    st = _structure(text)
    if st is None:
        return []
    out = []
    for n in _walker(st.nodes):
        if n["t"] in ("step", "recovery") and "when" in n["fields"]:
            f = n["fields"]["when"]
            out.append({"line": f["line"] + 1, "step": n["id"], "text": f["value"], "index": f["line"]})
    return out


def when_line_indexes(text: str) -> set:
    """The line indexes of `when:` fields of step and recovery blocks (placeholders are not substituted there)."""
    return {c["index"] for c in conditions(text)}


def used_names(text: str) -> set:
    """The value names mentioned by `when:` conditions that read (malformed ones name nothing)."""
    out = set()
    for c in conditions(text):
        terms, _ = parse_condition(c["text"])
        if terms:
            out.update(name for name, _ in terms)
    return out


def _after_refs(field) -> List[str]:
    if not field:
        return []
    return [re.strip(x) for x in field["value"].split(",") if re.strip(x)]


def _resolve_after(refs: List[str], gone: Dict[str, List[str]]) -> List[str]:
    """Replace every reference to a gone step with that step's own `after:` list, transitively (deduplicated, in order)."""
    out: List[str] = []
    seen = set()

    def add(ref: str, active: set) -> None:
        if ref in gone:
            if ref in active:
                return
            active.add(ref)
            for x in gone[ref]:
                add(x, active)
            active.discard(ref)
        elif ref not in seen:
            seen.add(ref)
            out.append(ref)

    for ref in refs:
        add(ref, set())
    return out


def filter_text(text: str, values: Dict[str, str], builtin: Iterable[str] = frozenset()) -> Tuple[str, List[str]]:
    """(the text with and only with the kept steps, problems): evaluate every `when:` from `values`. A skipped step's id
    in another step's `after:` is replaced by the skipped step's own `after:` list, transitively (the ordering through it
    holds); an `if` whose branches all became empty is dropped the same way."""
    from . import plan_blocks
    st = _structure(text)
    if st is None:
        return text, []
    builtin = set(builtin)
    problems: List[str] = []
    remove = set()
    rewrite: Dict[int, str] = {}
    skipped_ids = set()
    for n in _walker(st.nodes):
        if n["t"] not in ("step", "recovery") or "when" not in n["fields"]:
            continue
        f = n["fields"]["when"]
        raw = f["value"]
        line = f["line"] + 1
        prefix = "line %d: step %s: when: %s — " % (line, n["id"], raw)
        terms, err = parse_condition(raw)
        if err:
            problems.append(prefix + err)
            continue
        bad = [name for name, _ in terms if name in builtin]
        if bad:
            problems.append(prefix + "%s is built in (the name of the run), not a value of the run" % bad[0])
            continue
        missing = [name for name, _ in terms if name not in values and name not in builtin]
        if missing:
            for name in dict.fromkeys(missing):
                problems.append(prefix + "value %s is not in values.env (add it to the values of the run)" % name)
            continue
        if holds(terms, values):
            remove.add(f["line"])
        else:
            n["_skip"] = True
            skipped_ids.add(n["id"])
    if not skipped_ids and not problems and not remove:
        return text, []

    deps: Dict[str, List[str]] = {}

    def collect(nodes: List[dict], branch: str) -> None:
        for n in nodes:
            t = n["t"]
            if t in ("step", "recovery", "if", "while", "do"):
                refs = _after_refs(n["fields"].get("after"))
                if branch and branch not in refs:
                    refs.append(branch)
                deps.setdefault(n["id"], refs)
                if t == "if":
                    for b in n.get("branches") or []:
                        collect(b["body"], n["id"])
                elif t in ("while", "do"):
                    collect(n.get("body") or [], branch)
            elif t == "for":
                collect(n.get("body") or [], branch)

    collect(st.nodes, "")

    dropped_if: List[dict] = []

    def prune(nodes: List[dict]) -> List[dict]:
        kept = []
        for n in nodes:
            t = n["t"]
            if t in ("step", "recovery"):
                if n.get("_skip"):
                    for li in range(n["start"], n["end"] + 1):
                        remove.add(li)
                    continue
                kept.append(n)
            elif t == "for":
                body = prune(n.get("body") or [])
                n["body"] = body
                if n.get("had_body") and not body:
                    remove.add(n["line"])
                    continue
                kept.append(n)
            elif t in ("while", "do"):
                body = prune(n.get("body") or [])
                n["body"] = body
                if n.get("had_body") and not body:
                    for li in range(n["start"], n["end"] + 1):
                        remove.add(li)
                    dropped_if.append(n)
                    continue
                kept.append(n)
            elif t == "if":
                orig = n.get("branches") or []
                had_any = any(b.get("had_body") for b in orig)
                branches = []
                for b in orig:
                    body = prune(b["body"])
                    b["body"] = body
                    if b.get("had_body") and not body:
                        remove.add(b["line"])
                        continue
                    branches.append(b)
                n["branches"] = branches
                if had_any and not any(b.get("body") for b in branches):
                    for li in range(n["start"], n["end"] + 1):
                        remove.add(li)
                    dropped_if.append(n)
                    continue
                kept.append(n)
            else:
                kept.append(n)
        return kept

    kept_tree = prune(st.nodes)

    gone_deps: Dict[str, List[str]] = {}
    for i in skipped_ids:
        gone_deps[i] = deps.get(i, [])
    for n in dropped_if:
        gone_deps.setdefault(n["id"], deps.get(n["id"], []))
    gone_ids = set(gone_deps)

    # noreturn of a gone step, and else run of a skipped recovery
    for n in _walker(kept_tree):
        if n["t"] == "noreturn" and n["id"] in gone_ids:
            problems.append("line %d: noreturn %s — the step is skipped and cannot stand" % (n["line"] + 1, n["id"]))
            remove.add(n["line"])
    for n in _walker(kept_tree):
        if n["t"] not in ("step", "recovery", "while", "do"):
            continue
        f = n["fields"].get("else")
        if not f:
            continue
        target = plan_blocks._else(f["value"]).get("run") or ""
        if target and target in gone_ids:
            problems.append("line %d: step %s: else run %s — the recovery is skipped and cannot be run"
                            % (f["line"] + 1, n["id"], target))

    # after: references to skipped steps are replaced by the skipped step's own after: list, transitively
    for n in _walker(kept_tree):
        if n["t"] not in ("step", "recovery", "if", "while", "do"):
            continue
        f = n["fields"].get("after")
        if not f:
            continue
        refs = _after_refs(f)
        if not refs:
            continue
        left = _resolve_after(refs, gone_deps)
        if left == refs:
            continue
        if not left:
            remove.add(f["line"])
        else:
            m = re.match(r"^([ \t]*after:[ \t]*)(.*)$", f["body"])
            prefix = m.group(1) if m else "after: "
            rewrite[f["line"]] = prefix + ", ".join(left)

    if gone_ids:
        remaining = [n for n in _walker(kept_tree) if n["t"] in ("step", "recovery", "if", "while", "do")]
        if not remaining:
            problems = problems + ["every step is skipped by the values"]

    out = []
    for li, (body, end) in enumerate(st.lines):
        if li in remove:
            continue
        if li in rewrite:
            out.append(rewrite[li] + end)
        else:
            out.append(body + end)
    return "".join(out), problems



def concept_problems(text: str, bounds: Dict[str, tuple], label: str = "autorun values") -> List[str]:
    """What a concept's `when:` conditions get wrong against `bounds` (autorun `values:` or `Bounds:`): a malformed condition,
    a name that is not bounded, a literal outside its bound."""
    from . import plan_autorun
    out: List[str] = []
    for c in conditions(text):
        prefix = "line %d: step %s: when: %s — " % (c["line"], c["step"], c["text"])
        terms, err = parse_condition(c["text"])
        if err:
            out.append(prefix + err)
            continue
        for name, lits in terms:
            b = bounds.get(name)
            if b is None:
                out.append(prefix + "value %s is not bounded — name it in %s: (NAME in (a, b) | NAME matches /re/ | NAME any)"
                           % (name, label))
                continue
            for lit in lits:
                r = plan_autorun.check_value(name, lit, b)
                if r:
                    out.append(prefix + r)
    return out


def bound_problems(text: str, bounds: Dict[str, tuple]) -> List[str]:
    """Literals of the concept's `when:` conditions that lie outside the bounds of their value (the `Bounds:` line)."""
    from . import plan_autorun
    out: List[str] = []
    for c in conditions(text):
        terms, err = parse_condition(c["text"])
        if err:
            continue  # the expansion names a malformed condition
        for name, lits in terms:
            b = bounds.get(name)
            if b is None:
                continue
            for lit in lits:
                r = plan_autorun.check_value(name, lit, b)
                if r:
                    out.append("line %d: step %s: when: %s — %s" % (c["line"], c["step"], c["text"], r))
    return out
