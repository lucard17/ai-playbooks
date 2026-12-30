"""Playbooks on disk and their journal (playbook spec: "The journal is the record").

  {data}/playbooks/<name>/plan.md        the playbook (Markdown, see plan_format; the file name did not change)
  {data}/playbooks/<name>/journal.jsonl  append-only: {"t", "ev", "step", "by", "sid", "sha", "sfp", "via", "proof"|"why"}

ev: approve (the person) · start · done · fail · rolled-back · stop · wait · skip · take · decide · go · notified. `fold` turns the journal into the state.
On the first touch the playbooks of the old ai-most-agents location are copied in once (see `migrate`); the journals
are never rewritten.
"""

from __future__ import annotations

import hashlib
import json
import os
import posixpath
import re
import time
from typing import List, Optional, Tuple

from . import plan_format, state

NAME = re.compile(r"^[a-z0-9][a-z0-9-]*$")
MARKS = {"wait": "⏳", "run": "▶", "done": "✅", "stop": "⛔", "rollback": "↩", "skip": "⏭", "off": "·"}
MARK_EVS = ("start", "done", "fail", "rolled-back", "stop", "wait", "skip", "take", "decide", "go")  # the lines that move a step (plan_runs.MARK_EVS)
DONE = ("done", "skip")  # what counts as done for After and for the end of the plan


def valid(name: str) -> bool:
    return bool(NAME.match(name or ""))


def root() -> str:
    """`{data}/playbooks`; on the first touch the playbooks of the old ai-most-agents location are copied in once."""
    from . import migrate
    migrate.once()
    new = os.path.join(state.data_dir(), "playbooks")
    os.makedirs(new, mode=0o700, exist_ok=True)
    return new


def path(name: str, *parts: str) -> str:
    return os.path.join(root(), name, *parts)


def names() -> List[str]:
    base = root()
    return sorted(n for n in os.listdir(base) if valid(n) and (os.path.isfile(os.path.join(base, n, "plan.md")) or
                                                                os.path.isfile(os.path.join(base, n, "source.json"))))


def source(name: str) -> Optional[dict]:
    from . import plan_source
    return plan_source.read_source(path(name))


import contextlib


@contextlib.contextmanager
def locked(name: str):
    """One writer at a time for a playbook: read, check and append are one step (two performers start at once)."""
    import fcntl
    os.makedirs(path(name), mode=0o700, exist_ok=True)
    with open(os.path.join(path(name), ".lock"), "a") as f:
        fcntl.flock(f, fcntl.LOCK_EX)
        try:
            yield
        finally:
            fcntl.flock(f, fcntl.LOCK_UN)


def digest(name: str, text: str) -> str:
    """What the agreement is of: for a concept + values pair the digest of its files, else the digest of plan.md as the
    one file `plan` — the same digest a server computes from the copy it holds."""
    return digests(name, text)[0]


def digests(name: str, text: str) -> Tuple[str, Optional[dict]]:
    """(the digest, {part: digest} of the concept and of the values) — the files are read once. No parts for a playbook that
    is only a plan.md: its agreement is one."""
    from . import plan_source
    src = source(name)
    if src:
        entries = plan_source.entries_of(src, plan_source.files(src))
        return plan_source.digest_of_entries(entries), plan_source.part_digests(entries)
    return plan_digest(text), None


def plan_digest(text: str) -> str:
    """The digest of a playbook that is only a plan.md; a flexible one takes its contract sha."""
    from . import plan_source
    blob = plan_source.plan_blob(text)  # git's line ends: LF, as the server and the tool read the same file
    sha = hashlib.sha256(blob).hexdigest()
    normalized = plan_source.text_of(blob)
    if normalized is not None:
        res = plan_source.contract_shas(normalized, {}, plan_key="plan")
        if res is not None:
            sha = res[1]["plan"]
        elif plan_source._has_nonstrict_mode(normalized):
            raise ValueError("the flexible playbook has no contract sha: plan.md as written does not parse")
    return plan_source.digest_of_entries([{"key": plan_source.PLAN, "path": "plan.md", "sha256": sha}])


def v1_digest(name: str, text: str) -> str:
    """What an agreement made before digest v2 is of: the hash of the text, or for a concept + values pair the v1 digest of its files."""
    from . import plan_source
    src = source(name)
    return plan_source.v1_digest(src, plan_source.files(src)) if src else plan_format.sha(text)


def read(name: str) -> Tuple[Optional[str], Optional[dict], List[str]]:
    src = source(name)
    if src:
        from . import plan_source
        text, hard, problems = plan_source.build(src, name)
        if text is None:
            return None, None, hard
        plan, errors = plan_format.parse(text)
        if plan is not None:
            plan["source_problems"] = problems
        elif problems:
            errors = errors + problems  # keep what the expansion said even when the text does not parse
        return text, plan, errors
    from . import plan_source
    why = plan_source.source_problem(path(name))
    if why:
        return None, None, [why]
    try:
        with open(path(name, "plan.md"), encoding="utf-8", newline="") as f:
            text = f.read()
    except OSError:
        return None, None, ["no playbook %r" % name]
    plan, errors = plan_format.parse(text)
    return text, plan, errors


def write(name: str, text: str) -> str:
    d = path(name)
    os.makedirs(d, mode=0o700, exist_ok=True)
    p = os.path.join(d, "plan.md")
    with open(p + ".tmp", "w", encoding="utf-8", newline="") as f:
        f.write(text)
    os.replace(p + ".tmp", p)
    return p


def append(name: str, rec: dict) -> dict:
    """Append a line to the journal. For a shared playbook a mark goes through the plugin first when its run is the plugin's
    (plan_runs.route_mark: it raises plan_runs.MarkError and writes nothing when the plugin refuses it, or is out of reach for a
    start); the line written here is then a cache of what the plugin took."""
    rec = dict(rec, t=time.strftime("%Y-%m-%dT%H:%M:%S%z"), ts=state.now())
    if rec.get("ev") in MARK_EVS and os.path.isfile(os.path.join(path(name), "shared.json")):
        from . import plan_runs
        rec = plan_runs.route_mark(name, rec)
    os.makedirs(path(name), mode=0o700, exist_ok=True)
    with open(path(name, "journal.jsonl"), "a", encoding="utf-8") as f:
        f.write(json.dumps(rec, ensure_ascii=False) + "\n")
    _mirror(name)
    return rec


def _mirror(name: str) -> None:
    """A line of a shared playbook's journal is also sent to the plugin (plan_runs): it only reports, and never fails or changes
    what the caller does."""
    try:
        if not os.path.isfile(os.path.join(path(name), "shared.json")):
            return
        from . import config, plan_runs
        plan_runs.mirror(plan_runs.remembered() or config.load(), name)
    except Exception as e:
        state.log("playbook", "%s runs: %r" % (name, e))


def keep_agreed(name: str, sha: str, files: dict) -> None:
    """The text of what was agreed ({file key: text}), kept beside the journal so a later edit can be shown as a line diff."""
    p = path(name, "agreed.json")
    os.makedirs(path(name), mode=0o700, exist_ok=True)
    with open(p + ".tmp", "w", encoding="utf-8") as f:
        json.dump({"sha": sha, "files": files}, f, ensure_ascii=False)
    os.replace(p + ".tmp", p)


def agreed_copy(name: str, sha: str, files: Optional[dict] = None) -> dict:
    """{file key: text} kept at the agreement of `sha`, and only if it is that agreement's text: for a plan.md its digest is
    `sha`; for a case folder each text file's sha is the one the approve record (`files`) holds. {} — none kept, or a copy
    that does not match (the card then names the files only)."""
    try:
        with open(path(name, "agreed.json"), encoding="utf-8") as f:
            data = json.load(f)
        kept = data.get("files") if data.get("sha") == sha else None
    except (OSError, ValueError, AttributeError):
        return {}
    if not isinstance(kept, dict) or not all(isinstance(t, str) for t in kept.values()):
        return {}
    if files:
        text_shas = _text_shas(kept, source(name))
        rec = dict(files)
        if "plan.md" in kept and "plan" in files:
            rec["plan.md"] = files["plan"]
        ok = text_shas is not None and all(
            isinstance(rec.get(k), dict) and rec[k].get("sha") in (text_shas[0].get(k), text_shas[1].get(k))
            for k in kept)
    else:
        ok = set(kept) == {"plan.md"} and plan_digest(kept["plan.md"]) == sha
    return kept if ok else {}


def _text_shas(kept: dict, src: Optional[dict] = None):
    """(contract shas, raw shas) each kept text stands for in an agreement record; the contract shas are None when a
    flexible concept cannot be read with its includes. A flexible playbook's server record keeps the raw shas."""
    from . import plan_source
    if not all(isinstance(t, str) for t in kept.values()):
        return None
    raw = {k: plan_format.sha(t) for k, t in kept.items()}
    concept = kept.get("concept")
    if concept is None:
        if "plan.md" in kept:
            blob = plan_source.plan_blob(kept["plan.md"])
            normalized = plan_source.text_of(blob)
            res = plan_source.contract_shas(normalized or "", {}, plan_key="plan") if normalized is not None else None
            if res is not None:
                return {"plan.md": res[1]["plan"]}, {"plan.md": plan_format.sha(plan_source.text_of(blob) or "")}
        return raw, raw
    includes = {}
    for k, t in kept.items():
        if not k.startswith(plan_source.INCLUDE):
            continue
        includes[k[len(plan_source.INCLUDE):]] = t
    by_rel, key_norm = {}, {}
    for rel in plan_source.INCLUDE_LINE.findall(concept):
        norm = posixpath.normpath(rel)
        key = None
        if src and src.get("concept"):
            p = plan_source.resolve(src["concept"], rel)
            key = next((k for k in src if k.startswith(plan_source.INCLUDE) and src[k] == p), None)
        if key is None:
            key = next((k for k in kept if k.startswith(plan_source.INCLUDE) and
                        (k[len(plan_source.INCLUDE):] == norm or k.endswith("/" + norm))), None)
        if key and key.startswith(plan_source.INCLUDE) and key[len(plan_source.INCLUDE):] in includes:
            by_rel[norm] = includes[key[len(plan_source.INCLUDE):]]
            key_norm[key] = norm
    res = plan_source.contract_shas(concept, by_rel, plan_key="concept")
    if res is None:
        return None
    _, shas = res
    contract = {"concept": shas["concept"]}
    for k in kept:
        if k == "concept":
            continue
        if k.startswith(plan_source.INCLUDE):
            norm = key_norm.get(k) or posixpath.normpath(k[len(plan_source.INCLUDE):])
            if "include:" + norm in shas:
                contract[k] = shas["include:" + norm]
        else:
            contract[k] = raw[k]
    return contract, raw


def journal(name: str) -> List[dict]:
    out = []
    try:
        with open(path(name, "journal.jsonl"), encoding="utf-8") as f:
            for line in f:
                try:
                    out.append(json.loads(line))
                except ValueError:
                    continue
    except OSError:
        pass
    return out


def step_fp(step: dict, mode: str = "strict") -> str:
    """The fingerprint of one step's content — what a mark carries across an edit of the rest of the plan. The line `say` is for
    the person: fixing a typo in it does not reset the marks of a step. In a flexible playbook the `note` and the step's line
    number are left out too (design.md, D4)."""
    skip = ("say", "note", "line") if mode == "flexible" else ("say",)
    return plan_format.sha(json.dumps({k: v for k, v in step.items() if k not in skip}, sort_keys=True, ensure_ascii=False))


def agreements(recs: List[dict], parts: dict) -> Tuple[Optional[dict], Optional[dict], List[str]]:
    """(the last record that agreed the concept, the last that agreed the values, the parts not agreed now). A record counts
    for a part by its `scope` (none: both), the last one wins, as the last approve did; the digest of a part is read from the record's files."""
    last = {p: None for p in ("concept", "values")}
    for r in recs:
        if r.get("ev") == "approve":
            for p in last:
                if (r.get("scope") or "all") in ("all", p):
                    last[p] = r
    from . import plan_source
    pending = [p for p in last if not last[p] or plan_source.record_parts(last[p])[p] != parts[p]]
    return last["concept"], last["values"], pending


def loop_steps(plan: dict, c: str) -> List[str]:
    """The nums of the steps of the body of the loop whose condition is `c`."""
    s = next((x for x in plan["steps"] if str(x["num"]) == str(c)), None)
    cfg = (s or {}).get("loop")
    return list(cfg.get("body") or []) if isinstance(cfg, dict) else []


def step_waits(plan: dict, st: dict, s: dict) -> List:
    """What a step still waits for: its `after` not done or skipped, and the phase of its loop (a step of a body waits
    while the loop is not in its body; for do the condition's own after too; a condition waits unless it is its check)."""
    out = [a for a in s.get("after") or [] if st["marks"].get(a) not in DONE]
    reason = loop_wait(plan, st, s)
    if reason:
        out.append("loop")
    for a in s.get("after") or []:
        if reason and a not in out:
            out.append(a)
    return out


def loop_wait(plan: dict, st: dict, s: dict) -> str:
    """Why the phase of a loop keeps the step from being marked now ("" when it does not): the condition is decided at its
    check, the body runs in its pass; a step outside waits for the condition's mark (done at decide no) as any after."""
    loops = st.get("loops") or {}
    lp = s.get("loop")
    if s.get("kind") == "while" and isinstance(lp, dict):
        info = loops.get(str(s["num"]))
        phase = (info or {}).get("phase")
        if phase == "check":
            return ""
        if phase == "body":
            return "%s is a condition: the body of the loop goes first" % s["num"]
        return "%s is a condition: it is decided between passes" % s["num"]
    if isinstance(lp, str):
        info = loops.get(lp)
        phase = (info or {}).get("phase")
        if phase == "body":
            cond = next((x for x in plan["steps"] if str(x["num"]) == lp), None)
            if cond and isinstance(cond.get("loop"), dict) and cond["loop"].get("mode") == "do":
                for a in cond.get("after") or []:
                    if st["marks"].get(a) not in DONE:
                        return "step %s waits for the loop %s: its condition waits for step %s" % (s["num"], lp, a)
            return ""
        if phase == "check":
            return "step %s waits for the loop %s: between passes — the loop decides first" % (s["num"], lp)
        if phase == "fused":
            return "step %s waits for the loop %s: the loop reached its max and a person decides" % (s["num"], lp)
        return "step %s waits for the loop %s: the loop ended" % (s["num"], lp)
    for a in s.get("after") or []:
        cond = next((x for x in plan["steps"] if str(x["num"]) == a), None)
        if cond and cond.get("kind") == "while" and st["marks"].get(a) == "done":
            info = loops.get(a) or {}
            if info.get("phase") != "ended":
                return "step %s waits for the loop %s: the loop is still going" % (s["num"], a)
    return ""


def step_ready(plan: dict, st: dict, s: dict) -> bool:
    """The step is waiting and all it waits for is met (its own mark is the caller's check)."""
    return st["marks"].get(s["num"]) == "wait" and not step_waits(plan, st, s)


def fold(plan: dict, recs: List[dict], current_sha: str, parts: Optional[dict] = None) -> dict:
    """{"agreed": the last approve or None, "current": it is of the current content, "marks": {num: mark},
    "rounds": {num: failed fix rounds}, "why": {num: last reason/proof}, "status": draft|changed|agreed|running|stopped|done}.
    A record counts under the agreement of its sha; after the plan was edited and agreed again, a record of a step
    whose text the edit did not touch counts too — by the step's fingerprint (``sfp``). A plan with loops also holds
    "loops": {condition: {"iter", "phase"}}."""
    steps = {s["num"]: s for s in plan["steps"]}
    mode = plan.get("mode") or "strict"
    fps = {n: step_fp(s, mode) for n, s in steps.items()}
    # a recovery step is off until a failure sends there (`else run <id>`)
    marks = {n: "off" if s.get("kind") == "recovery" else "wait" for n, s in steps.items()}
    decided = {}
    rounds = {n: 0 for n in steps}
    why = {n: "" for n in steps}
    started = {n: 0.0 for n in steps}
    holder = {}  # step with several performers → {"by", "as"} of the session that started or took it
    loops = {}
    for n, s in steps.items():
        if s.get("kind") == "while" and isinstance(s.get("loop"), dict):
            mode = s["loop"].get("mode", "while")
            loops[n] = {"iter": 0 if mode == "while" else 1, "phase": "check" if mode == "while" else "body"}
    agreed = None
    for r in recs:
        if r.get("ev") == "approve":
            agreed = r
    progressed = False  # a loop event moved its own step: a pass ran while the marks may be back to wait
    dropped = set()  # a loop whose body completion belongs to an edited step (dropped by its fingerprint)


    def apply_branches():
        for s in plan["steps"]:  # the branch not taken (an outer one skipped — this one too; ifs precede their bodies)
            b = s.get("branch")
            if b and marks[s["num"]] == "wait":
                ifid, side = b
                if marks[ifid] == "skip" or (ifid in decided and decided[ifid] != ("yes" if side == "then" else "no")):
                    marks[s["num"]] = "skip"

    def reset_pass(c):
        for b in loop_steps(plan, c):
            marks[b] = "off" if steps[b].get("kind") == "recovery" else "wait"
            why[b], started[b], rounds[b] = "", 0.0, 0
            holder.pop(b, None)
            decided.pop(b, None)
        marks[c], why[c], started[c], rounds[c] = "wait", "", 0.0, 0
        holder.pop(c, None)
        decided.pop(c, None)

    def fuse(c):
        s = steps[c]
        info = loops[c]
        info["phase"] = "fused"
        ifn = s.get("if_not") or {}
        kind = ifn.get("kind") or ""
        n = s["loop"]["max"]
        tail = (": " + ifn["text"]) if ifn.get("text") else ""
        if kind == "rollback":
            marks[c], why[c] = "rollback", "max %d passes reached%s" % (n, tail)
        elif kind == "run":
            target = ifn.get("run") or ""
            marks[c], why[c] = "stop", "max %d passes reached → recovery %s" % (n, target)
            if marks.get(target) == "off":
                marks[target] = "wait"
        elif kind == "stop":
            marks[c], why[c] = "stop", "max %d passes reached%s" % (n, tail)
        else:
            marks[c], why[c] = "stop", "max %d passes reached: a person decides" % n
        holder.pop(c, None)

    def settle_loops():
        for c in list(loops):
            info = loops[c]
            if marks[c] == "skip":
                info["phase"] = "ended"
                continue
            if info["phase"] != "body":
                continue
            body = loop_steps(plan, c)
            if not body or any(marks[b] not in DONE for b in body):
                continue
            if info["iter"] < steps[c]["loop"]["max"]:
                reset_pass(c)
                info["phase"] = "check"
            else:
                fuse(c)

    current = bool(agreed and agreed.get("sha") == current_sha)
    pending = None
    held = None
    if parts is not None and agreed:  # a concept + values pair: two agreements, a run needs both
        rc, rv, pending = agreements(recs, parts)
        current = current or not pending  # a record without files holds while the digest of the whole does
        held = {"concept": rc, "values": rv}
    elif parts is not None:
        pending = ["concept", "values"]
    if agreed:
        for r in recs:
            n, ev = r.get("step"), r.get("ev")
            if n not in steps:
                continue
            if r.get("sha") != agreed.get("sha") and r.get("sfp") != fps.get(n):
                if ev in ("done", "skip") and isinstance(steps[n].get("loop"), str) and \
                        (loops.get(steps[n]["loop"]) or {}).get("phase") == "body":
                    dropped.add(steps[n]["loop"])
                continue  # edited and re-agreed: only a step of the same text keeps its marks
            listed = len(plan_format.performers(steps[n]["who"])) > 1
            if listed and ev in ("done", "fail", "stop", "rolled-back", "wait", "skip") and n in holder and marks[n] in ("run", "rollback") \
                    and r.get("as") != holder[n].get("as"):
                continue  # a step with several performers: only its holder marks it
            if ev == "start" and marks[n] == "run":
                continue  # the first start holds the step
            if ev == "take":
                if listed and marks[n] in ("run", "rollback"):
                    holder[n] = {"by": r.get("by"), "as": r.get("as")}
                    started[n] = float(r.get("ts") or 0)
                continue
            if ev == "decide" and n in decided:
                if steps[n].get("kind") != "while" or n not in dropped:
                    continue  # the first decision of a condition stands
            if ev == "stand-wait":
                info = loops.get(n)
                if steps[n].get("kind") == "while" and info and info["phase"] == "fused":
                    reset_pass(n)
                    info["iter"], info["phase"] = 0, "check"
                    progressed = True
                if loops:
                    apply_branches()
                    settle_loops()
                continue
            if ev == "start":
                if marks[n] == "wait":
                    why[n] = ""
                marks[n] = "run"
                started[n] = float(r.get("ts") or 0)
                holder[n] = {"by": r.get("by"), "as": r.get("as")}
            elif ev == "wait":
                marks[n], why[n], started[n] = "wait", r.get("why") or "", 0.0
                holder.pop(n, None)
            elif ev == "skip":
                marks[n], why[n] = "skip", r.get("why") or ""
                holder.pop(n, None)
            elif ev == "done":
                marks[n], why[n] = "done", r.get("proof") or ""
            elif ev == "stop":
                marks[n], why[n] = "stop", r.get("why") or ""
            elif ev == "rolled-back":
                marks[n], why[n] = "stop", "rolled back: " + (r.get("why") or why[n])
            elif ev == "decide":
                if steps[n].get("kind") == "while":
                    info = loops.get(n)
                    if not info or info["phase"] != "check":
                        # after a re-agreement an edited body step may have lost the done marks of its pass; a kept decision
                        # of the condition that follows then starts the next pass
                        if info and info["phase"] == "body" and marks[n] == "done" and decided.get(n) == "yes" and \
                                n in dropped and all(marks[b] in ("wait", "off") for b in loop_steps(plan, n)):
                            reset_pass(n)
                            info["iter"], info["phase"] = info["iter"] + 1, "body"
                            marks[n], why[n] = "done", "yes: %s" % (r.get("proof") or "")
                            decided[n] = "yes"
                            dropped.discard(n)
                        else:
                            if loops:
                                apply_branches()
                                settle_loops()
                            continue
                    elif r.get("value") == "yes":
                        info["iter"] += 1
                        info["phase"] = "body"
                        marks[n], why[n] = "done", "yes: %s" % (r.get("proof") or "")
                        decided[n] = "yes"
                    else:
                        info["phase"] = "ended"
                        marks[n], why[n] = "done", "no: %s" % (r.get("proof") or "")
                        decided[n] = "no"
                        for b in loop_steps(plan, n):
                            if marks[b] == "wait":
                                marks[b], why[b] = "skip", "the loop ended"
                else:
                    marks[n], why[n] = "done", "%s: %s" % (r.get("value"), r.get("proof") or "")
                    decided[n] = r.get("value")
            elif ev == "fail":
                kind, limit = steps[n]["if_not"]["kind"], steps[n]["if_not"]["n"]
                why[n] = r.get("why") or ""
                if kind == "run":
                    target = steps[n]["if_not"]["run"]
                    marks[n], why[n] = "stop", "failed → recovery %s: %s" % (target, why[n])
                    if marks.get(target) == "off":
                        marks[target] = "wait"
                    if loops:
                        apply_branches()
                        settle_loops()
                    continue
                if kind == "fix":
                    rounds[n] += 1
                    if rounds[n] > limit:
                        marks[n], why[n] = "stop", "%d rounds, limit %d: %s" % (rounds[n], limit, why[n])
                    else:
                        marks[n] = "wait"
                elif kind == "rollback":
                    marks[n] = "rollback"
                else:
                    marks[n] = "stop"
            if loops:
                if steps[n].get("kind") == "while" or isinstance(steps[n].get("loop"), str):
                    progressed = True
                apply_branches()
                settle_loops()
    apply_branches()
    if not agreed:
        status = "draft"
    elif any(m == "stop" for m in marks.values()):
        status = "stopped"
    elif not current:
        status = "changed"
    elif marks and all(m in DONE + ("off",) for m in marks.values()):
        status = "done"
    elif progressed or any(m in ("run", "done", "rollback", "skip") for m in marks.values()):
        status = "running"
    else:
        status = "agreed"
    out = {"agreed": agreed, "current": current, "marks": marks, "rounds": rounds, "why": why, "started": started,
           "status": status, "decided": decided, "holder": holder}
    if loops:
        out["loops"] = loops
    if pending is not None:
        out["pending"] = pending
        out["agreements"] = held
    return out
