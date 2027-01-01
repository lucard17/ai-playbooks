"""Mode: draft — the frame, its check, its digest helpers and the bounds checked on a step revision (design.md D12–D15).

A draft block playbook agrees a **frame** (Author, Performers, Allow, Order, Once, Require, Must, Attempts and the ordinary
headers and files) and its steps are revisions in the run's journal (D13, D14). The two parsers (this tool and the plugin)
share the shape: the frame headers are parsed by plan_format.parse (Go: plan_parse.go), so every helper here works on the
parsed plan dict.
"""

from __future__ import annotations

import math
import re as _pyre
from typing import Dict, Iterable, List, Optional, Set, Tuple

from . import ascii_re as re

DRAFT_HEAD = "draft v1\n"
ALLOW_NAME = _pyre.compile(r"^[a-z][a-z0-9-]*$")
NAME_TOKEN = _pyre.compile(r"^\S+$")
PROGRAM_WORD = _pyre.compile(r"^[A-Za-z0-9_./-]+$")
BACKTICK = _pyre.compile(r"`([^`]+)`", _pyre.S)
FRAME_HEADERS = ("Author", "Performers", "Order", "Once", "Require", "Must", "Attempts")


def parse_frame(lines: Iterable[str]):
    """(frame, errors, order) from the concept's lines. `frame` holds only the headers that are present; `order` is the first
    header label seen (for the refusal of a frame header outside a draft)."""
    frame: Dict[str, object] = {}
    errors: List[str] = []
    seen_order: List[str] = []
    counts: Dict[str, int] = {}
    allow_seen: Set[str] = set()
    for raw in lines:
        l = raw.rstrip("\r\n")
        name = ""
        value = ""
        m = re.match(r"^Author:(.*)$", l)
        if m:
            name, value = "Author", re.strip(m.group(1))
        else:
            m = re.match(r"^Performers:(.*)$", l)
            if m:
                name, value = "Performers", re.strip(m.group(1))
            else:
                m = re.match(r"^Order:(.*)$", l)
                if m:
                    name, value = "Order", re.strip(m.group(1))
                else:
                    m = re.match(r"^Once:(.*)$", l)
                    if m:
                        name, value = "Once", re.strip(m.group(1))
                    else:
                        m = re.match(r"^Require:(.*)$", l)
                        if m:
                            name, value = "Require", re.strip(m.group(1))
                        else:
                            m = re.match(r"^Must:(.*)$", l)
                            if m:
                                name, value = "Must", re.strip(m.group(1))
                            else:
                                m = re.match(r"^Attempts:(.*)$", l)
                                if m:
                                    name, value = "Attempts", re.strip(m.group(1))
                                else:
                                    m = re.match(r"^Allow[ \t]+(\S+):(.*)$", l)
                                    if m:
                                        aname, rawpat = m.group(1), re.strip(m.group(2))
                                        if aname in allow_seen:
                                            errors.append("Allow %s: the name is given twice" % aname)
                                        allow_seen.add(aname)
                                        words = rawpat.split(" ") if rawpat else []
                                        if any(not (PROGRAM_WORD.match(w) or w == "*") for w in words):
                                            errors.append("Allow %s: a pattern is words separated by single spaces: %r" % (aname, rawpat))
                                            words = [w for w in words if PROGRAM_WORD.match(w) or w == "*"]
                                        frame.setdefault("allow", {})[aname] = words
                                        if not seen_order or "Allow" not in seen_order:
                                            seen_order.append("Allow")
                                        continue
        if not name:
            continue
        if not seen_order:
            seen_order.append(name)
        if name in ("Allow", "Must", "Require"):
            if name == "Must":
                frame.setdefault("must", []).append(value)
            elif name == "Require":
                frame.setdefault("require", []).append(value)
            continue
        counts[name] = counts.get(name, 0) + 1
        if counts[name] > 1:
            errors.append("%s: given twice" % name)
            continue
        if name == "Author":
            frame["author"] = value
        elif name == "Performers":
            frame["performers"] = [re.strip(x) for x in value.split(",")] if value else []
        elif name in ("Order", "Once"):
            key = name.lower()
            frame[key] = [re.strip(x) for x in value.split(",") if re.strip(x)] if value else []
        elif name == "Attempts":
            if _pyre.fullmatch(r"[0-9]+", value) and value:
                try:
                    frame["attempts"] = re.to_int(value)
                except ValueError:
                    frame["attempts"] = value
            else:
                frame["attempts"] = value
    return frame, errors, (seen_order[0] if seen_order else "")


def allow_text(words: List[str]) -> str:
    return " ".join(words)


def frame_lines(plan: dict) -> List[str]:
    """The frame headers as the tool prints them (`check`, `show`, `render`)."""
    fr = plan.get("frame") or {}
    out: List[str] = []
    if "author" in fr:
        out.append("Author: %s" % fr.get("author", ""))
    if "performers" in fr:
        out.append("Performers: %s" % ", ".join(fr.get("performers") or []))
    for name, words in (fr.get("allow") or {}).items():
        out.append("Allow %s: %s" % (name, allow_text(list(words))))
    if "order" in fr:
        out.append("Order: %s" % ", ".join(fr.get("order") or []))
    if "once" in fr:
        out.append("Once: %s" % ", ".join(fr.get("once") or []))
    for rq in fr.get("require") or []:
        out.append("Require: %s" % rq)
    for m in fr.get("must") or []:
        out.append("Must: %s" % m)
    if "attempts" in fr:
        out.append("Attempts: %s" % fr.get("attempts"))
    return out


def card_safe(text: str) -> str:
    """A value of the frame inside a card line: cleared as `plan_cards.say` clears a card field (no command-like mark, a
    step's code name keeps its back-ticks, a link and a code span are never halved), options and any word starting with a
    hyphen shown with a non-breaking hyphen (U+2011) so an option does not read as a command flag."""
    from . import plan_cards
    t = plan_cards.say(str(text), 200).replace("\u2010", "\u2011")
    return " ".join("\u2011" * (len(w) - len(w.lstrip("-"))) + w.lstrip("-") if w.startswith("-") else w
                    for w in t.split(" "))


def card_lines(plan: dict, say) -> List[str]:
    """The card's lines for a draft frame (D15): words that the card is a draft and the frame it agrees. `say` is
    `lang.say(cfg, key, *args)`. The lines are packed into at most 4 lines of at most 200 characters (the card's limit is
    seven lines with the three instruction lines); what does not fit ends with an ellipsis and the full frame is on the page."""
    fr = plan.get("frame") or {}
    safe = card_safe

    items = [say("draft.card_intro")]
    if fr.get("author") or fr.get("performers"):
        items.append(say("draft.card_frame", safe(fr.get("author") or "-"), safe(", ".join(fr.get("performers") or []) or "-")))
    if fr.get("allow"):
        items.append(say("draft.card_allow", safe("; ".join("%s: %s" % (k, allow_text(list(v))) for k, v in fr["allow"].items()))))
    if fr.get("once"):
        items.append(say("draft.card_once", safe(", ".join(fr["once"]))))
        items.append(say("draft.card_once_rule"))
    if fr.get("require"):
        items.append(say("draft.card_require", safe("; ".join(fr["require"]))))
    if fr.get("must"):
        items.append(say("draft.card_must", safe("; ".join(fr["must"]))))
    if fr.get("order"):
        items.append(say("draft.card_order", safe(", ".join(fr["order"]))))
    if "attempts" in fr:
        items.append(say("draft.card_attempts", fr.get("attempts")))
    lines: List[str] = []
    for item in items:
        if lines and len(lines[-1]) + 2 + len(item) <= 200:
            lines[-1] = lines[-1] + "; " + item
        else:
            lines.append(item)
    if len(lines) > 4:
        rest = "; ".join(lines[4:])
        lines = lines[:4]
        room = max(0, 199 - len(lines[-1]) - 2)
        lines[-1] = (lines[-1] + "; " + rest[:room]).rstrip() + "…"
    out = []
    for l in lines:
        if len(l) > 200:
            l = l[:199].rstrip() + "…"
        out.append(l)
    return out


def check_frame(plan: dict, words: Iterable[str]) -> List[str]:
    """The frame rules of `check` (D12, D14)."""
    from . import plan_format
    if plan.get("mode") != "draft":
        return []
    fr = plan.get("frame") or {}
    out: List[str] = []
    if "author" not in fr or not str(fr.get("author") or "").strip():
        out.append("draft frame: no Author: — the role or person who writes the step revisions")
    else:
        a = str(fr["author"])
        if not NAME_TOKEN.match(a) or "," in a:
            out.append("Author: %r is not one name" % a)
    if "performers" not in fr or not fr.get("performers"):
        out.append("draft frame: no Performers: — who may execute the steps")
    else:
        perfs = fr.get("performers") or []
        if any(not NAME_TOKEN.match(x) or "," in x for x in perfs):
            out.append("Performers: one name per element, separated by commas: %s" % ", ".join(perfs))
        seen = set()
        for x in perfs:
            if x in seen:
                out.append("Performers: %s given twice" % x)
            seen.add(x)
    allow = fr.get("allow") or {}
    if not allow:
        out.append("draft frame: no Allow: — one or more named operations")
    for name in sorted(allow):
        words_ = allow[name]
        if not ALLOW_NAME.match(name):
            out.append("Allow %s: the name must be a-z, 0-9 and -, starting with a letter" % name)
        ws = list(words_ or [])
        if not ws:
            out.append("Allow %s: the pattern is empty — write the operation words" % name)
            continue
        for i, w in enumerate(ws):
            if "*" in w and w != "*":
                out.append("Allow %s: word %d %r — a * is a word of its own, not part of a word" % (name, i + 1, w))
            if w != "*":
                continue
            if i < 3:
                out.append("Allow %s: word %d is literal (%s) — a * is only at word 4 or later, not at an option's value"
                           % (name, i + 1, "program" if i == 0 else "target" if i == 1 else "subcommand"))
            elif ws[i - 1].startswith("-"):
                out.append("Allow %s: word %d is the value of option %s — literal, not a *" % (name, i + 1, ws[i - 1]))
    for key, head in (("order", "Order"), ("once", "Once")):
        if key not in fr:
            continue
        names = list(fr.get(key) or [])
        if not names:
            out.append("%s: names at least one Allow name" % head)
        seen = set()
        for x in names:
            if x in seen:
                out.append("%s: %s given twice" % (head, x))
            seen.add(x)
            if x not in allow:
                out.append("%s: %s is not an Allow name of the frame" % (head, x))
    for req in fr.get("require") or []:
        req = str(req)
        if not re.strip(req):
            out.append("Require: is empty — give the condition or leave the line out")
        elif any(ord(c) < 32 and c not in "\t\n" or c == "\x7f" for c in req):
            out.append("Require: holds a control character — plain text only")
    musts = fr.get("must") or []
    if not musts:
        out.append("draft frame: no Must: — one or more acceptance criteria")
    for m in musts:
        if not plan_format.checkable(str(m), words):
            out.append("Must: %r cannot be checked — give a number, a link, a command or a state" % m)
    if "attempts" not in fr:
        out.append("draft frame: no Attempts: — a whole number 1 to 99")
    else:
        att = fr.get("attempts")
        if not isinstance(att, int) or isinstance(att, bool) or not 1 <= att <= 99:
            out.append("Attempts: %r — use a whole number 1 to 99" % (att,))
    perfs = set(fr.get("performers") or [])
    for s in plan.get("steps") or []:
        for who in plan_format.performers(s.get("who") or ""):
            if who not in perfs:
                out.append("step %s: who %s is not one of the frame's Performers: %s" % (s.get("num"), who, ", ".join(sorted(perfs))))
    return out


URL_SPAN = _pyre.compile(r"^[A-Za-z][A-Za-z0-9+.-]*://\S+$")
INT_SPAN = _pyre.compile(r"^[0-9]+$")


def ops_of_text(text: str) -> List[str]:
    """The operations of one field's text: every backticked span except a lone URL or a lone integer; the command is its
    whitespace-collapsed words. Everything else is an operation (fails closed; a shell assignment, quotes or a substitution
    still form a command and match no pattern unless one allows it word for word)."""
    out: List[str] = []
    for m in BACKTICK.finditer(str(text or "")):
        inner = re.strip(m.group(1))
        if not inner or URL_SPAN.match(inner) or INT_SPAN.match(inner):
            continue
        out.append(" ".join(inner.split()))
    return out


def operations(step: dict) -> List[str]:
    """The step's operations: every backticked span of `do`, `require`, `ensure` (done) and `else` text whose first word is a
    program (a path or a name). Each returns the words joined by one space."""
    if_not = step.get("if_not")
    texts = [step.get("do") or "", step.get("require") or "", step.get("done") or ""]
    if isinstance(if_not, dict):
        for k in ("text", "do", "require", "ensure"):
            if isinstance(if_not.get(k), str):
                texts.append(if_not[k])
    out: List[str] = []
    for text in texts:
        out.extend(ops_of_text(text))
    return out


def step_shape_problem(step: dict) -> str:
    """What is wrong with the shape of a step a client sent, "" when it has the parser's shape: the same known fields and
    types as the plugin's draftStepShapeProblem (never a list where text belongs, never text for a list or an object)."""
    if not isinstance(step, dict):
        return "the step text is not an object"
    for k in ("num", "who", "do", "ensure", "done", "require", "group", "not_before", "not_after",
              "within", "say", "note"):
        if k in step and not isinstance(step[k], str):
            return "the step field %s is not text" % k
    if "after" in step:
        v = step["after"]
        if not isinstance(v, list) or any(not isinstance(x, str) for x in v):
            return "the step field after is not a list of strings"
    if "confirm" in step and (not isinstance(step["confirm"], str) or step["confirm"] not in ("", "yes", "no")):
        return "the step field confirm is yes or no"
    if "kind" in step and not isinstance(step["kind"], str):
        return "the step field kind is step"
    if "if_not" in step:
        ifn = step["if_not"]
        if not isinstance(ifn, dict):
            return "the step field if_not is not an object"
        for k in ("kind", "text", "run", "do", "require", "ensure"):
            if k in ifn and not isinstance(ifn[k], str):
                return "the step field if_not %s is not text" % k
        if "n" in ifn:
            n = ifn["n"]
            if isinstance(n, bool) or not isinstance(n, (int, float)) or (isinstance(n, float) and (not math.isfinite(n) or n != int(n))):
                return "the step field if_not n is not a number"
    return ""


def declared_values(values: Dict[str, str]) -> Set[str]:
    """The concrete values of the concept's values file (and a run's values): what a `*` word may stand for."""
    return {str(v) for v in (values or {}).values()}


def match_allow(frame: dict, op_words: List[str], values: Set[str]) -> List[str]:
    """The Allow names a command matches (word count equal, literal words equal, `*` one word from the frame's values or the
    literals of the same pattern)."""
    hits: List[str] = []
    for name in sorted(frame.get("allow") or {}):
        pwords = (frame.get("allow") or {})[name]
        pwords = list(pwords or [])
        if len(pwords) != len(op_words):
            continue
        lits = {w for w in pwords if w != "*"}
        ok = True
        for pw, cw in zip(pwords, op_words):
            if pw == "*":
                if cw not in values and cw not in lits:
                    ok = False
                    break
            elif pw != cw:
                ok = False
                break
        if ok:
            hits.append(name)
    return hits


def revision_problems(plan: dict, step: dict, values: Dict[str, str], words: Iterable[str],
                      done_steps: Iterable[dict], starts: int, check_attempts: bool = True) -> List[str]:
    """The machine bounds of a revision (D14): who in Performers, no variants, checkable ensure, every operation matching
    exactly one Allow pattern (ambiguity refused), Order from the done steps' current `do` operations, Attempts over the run."""
    from . import plan_format
    shape = step_shape_problem(step)
    if shape:
        return [shape]
    fr = plan.get("frame") or {}
    out: List[str] = []
    num = step.get("num", "?")
    perfs = set(fr.get("performers") or [])
    who = step.get("who") or ""
    if not who:
        out.append("step %s: no who — a draft step names one of the frame's Performers" % num)
    for x in plan_format.performers(who):
        if x and x not in perfs:
            out.append("step %s: who %s is not one of the frame's Performers: %s" % (num, x, ", ".join(sorted(perfs))))
    if "variants" in step and step.get("variants") is not None:
        vs = step.get("variants")
        if not isinstance(vs, dict) or len(vs) > 0:
            out.append("step %s: variant is not allowed in a draft playbook — write one step per variant" % num)
    kind = step.get("kind") or "step"
    if kind != "step":
        out.append("step %s: a draft revision is a step — kind %r is not allowed" % (num, kind))
    elif not plan_format.checkable(step.get("done") or "", list(words)):
        out.append("step %s: 'ensure' cannot be checked — give a number, a link, a command or a state" % num)
    dvals = declared_values(values)
    order = list(fr.get("order") or [])
    done_ops = [ops_of_text(t.get("do") or "") for t in (done_steps or [])]
    for op in operations(step):
        ow = op.split(" ")
        hits = match_allow(fr, ow, dvals)
        if not hits:
            out.append("the operation «%s» is not an allowed operation of the frame" % op)
            continue
        if len(hits) > 1:
            out.append("the operation «%s» is ambiguous: it matches Allow %s and Allow %s" % (op, hits[0], hits[1]))
            continue
        name = hits[0]
        if name in order:
            idx = order.index(name)
            for earlier in order[:idx]:
                proved = False
                for dops in done_ops:
                    for dop in dops:
                        if earlier in match_allow(fr, dop.split(" "), dvals):
                            proved = True
                            break
                    if proved:
                        break
                if not proved:
                    out.append("the operation «%s» comes after Allow %s in the frame's Order: %s — no completed step has "
                               "proved %s done" % (op, name, ", ".join(order), earlier))
                    break
    once = set(fr.get("once") or [])
    if once:
        hit = set()
        for op in operations(step):
            for h in match_allow(fr, op.split(" "), dvals):
                if h in once:
                    hit.add(h)
        if len(hit) > 1:
            names = sorted(hit)
            out.append("the revision uses more than one one-time operation: %s — a revision uses at most one one-time "
                       "operation" % ", ".join("Allow %s" % h for h in names))
    if check_attempts:
        att = fr.get("attempts")
        if isinstance(att, int) and not isinstance(att, bool):
            if starts >= att:
                out.append("the draft has used all %s attempts (Attempts: %s) — a person agrees a new frame" % (att, att))
    return out


def must_evidence(criteria: List[str], specs: Iterable[str]):
    """(evidences, error) of `aipb playbook draft finish --must <n>=<evidence>` (D16, D102): the evidences of the frame's
    `Must:` lines in their order, 1-based over those lines; a criterion without evidence is refused by its name."""
    crit = [str(c) for c in (criteria or [])]
    given: Dict[int, str] = {}
    for spec in specs or []:
        num, eq, ev = str(spec).partition("=")
        num = num.strip()
        ev = ev.strip()
        if not eq or not _pyre.fullmatch(r"[0-9]+", num):
            return [], "an evidence is --must <n>=<evidence> with n a whole number over the Must: lines: %r" % spec
        i = int(num)
        if i < 1 or i > len(crit):
            return [], "the draft frame has %d Must: lines: --must %d is not one of them" % (len(crit), i)
        if i in given:
            return [], "the evidence of Must: %d is given twice" % i
        if not ev:
            return [], "the criterion «%s» has no evidence: give one evidence per Must: criterion" % crit[i - 1]
        given[i] = ev
    out = []
    for idx, c in enumerate(crit, 1):
        if idx not in given:
            return [], "the criterion «%s» has no evidence: give one evidence per Must: criterion" % c
        out.append((c, given[idx]))
    return out, ""
