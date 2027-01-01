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
MARK_EVS = ("start", "done", "fail", "rolled-back", "stop", "wait", "skip", "take", "decide", "go", "variant")  # the lines that move a step (plan_runs.MARK_EVS)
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
            raise ValueError("the playbook has no contract sha: plan.md as written does not parse")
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


AGREED_HISTORY = 10  # earlier agreed copies kept beside the current one (the carry rule of a re-agreement reads them)


def _read_agreed(name: str) -> Optional[dict]:
    try:
        with open(path(name, "agreed.json"), encoding="utf-8") as f:
            data = json.load(f)
    except (OSError, ValueError):
        return None
    return data if isinstance(data, dict) else None


def keep_agreed(name: str, sha: str, files: dict, shas: Optional[dict] = None) -> None:
    """The text of what was agreed ({file key: text}), kept beside the journal so a later edit can be shown as a line diff.
    The copy of the agreement before it is kept in `history` (bounded), so a re-agreement can apply the dependency carry of a
    flexible playbook between the old text and the new one (D6). `shas` is the approve record's {key: {path, sha}}."""
    p = path(name, "agreed.json")
    os.makedirs(path(name), mode=0o700, exist_ok=True)
    prev = _read_agreed(name)
    history = []
    if prev is not None:
        for entry in prev.get("history") or []:
            if isinstance(entry, dict) and isinstance(entry.get("files"), dict):
                history.append(entry)
        if prev.get("sha") != sha and isinstance(prev.get("files"), dict) and isinstance(prev.get("sha"), str):
            old = {"sha": prev["sha"], "files": prev["files"]}
            if isinstance(prev.get("shas"), dict):
                old["shas"] = prev["shas"]
            history.insert(0, old)
    history = [e for e in history if e.get("sha") != sha][:AGREED_HISTORY]
    data = {"sha": sha, "files": files}
    if shas is not None:
        data["shas"] = shas
    if history:
        data["history"] = history
    with open(p + ".tmp", "w", encoding="utf-8") as f:
        json.dump(data, f, ensure_ascii=False)
    os.replace(p + ".tmp", p)


def kept_at(name: str, sha: str) -> Tuple[dict, Optional[dict]]:
    """({file key: text}, the approve record's {key: {path, sha}} or None) kept at the agreement of `sha` — the current copy
    or one in `history`; ({}, None) when none is kept for that digest."""
    data = _read_agreed(name)
    if data is None:
        return {}, None
    entries = [data] + [e for e in data.get("history") or [] if isinstance(e, dict)]
    for e in entries:
        if e.get("sha") == sha and isinstance(e.get("files"), dict) and all(isinstance(t, str) for t in e["files"].values()):
            shas = e.get("shas")
            return dict(e["files"]), dict(shas) if isinstance(shas, dict) else None
    return {}, None


def agreed_copy(name: str, sha: str, files: Optional[dict] = None) -> dict:
    """{file key: text} kept at the agreement of `sha`, and only if it is that agreement's text: for a plan.md its digest is
    `sha`; for a case folder each text file's sha is the one the approve record (`files`) holds. {} — none kept, or a copy
    that does not match (the card then names the files only)."""
    kept, _ = kept_at(name, sha)
    if not kept:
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
    the person: fixing a typo in it does not reset the marks of a step. In a flexible or draft playbook the `note` and the step's line
    number are left out too (design.md, D4)."""
    skip = ("say", "note", "line") if mode in ("flexible", "draft") else ("say",)
    return plan_format.sha(json.dumps({k: v for k, v in step.items() if k not in skip}, sort_keys=True, ensure_ascii=False))


# ── the dependency carry of a flexible playbook across a re-agreement (design.md, D6) ────────────────────────────────────

_FILE_NAME_TOKENS = ("do", "done", "require")


def _name_char(c: str) -> bool:
    return ("a" <= c <= "z") or ("A" <= c <= "Z") or ("0" <= c <= "9") or c in "_.-"


def _has_token(text: str, token: str) -> bool:
    """`token` in `text` as a whole token: bounded by characters that are not a name character, where a trailing run of `.`
    or `-` not followed by a name character (a sentence's dot, a dash) is punctuation and not part of the name."""
    if not token:
        return False
    i = text.find(token)
    while i >= 0:
        ok = i == 0 or not _name_char(text[i - 1])
        if ok:
            j = i + len(token)
            if j < len(text) and _name_char(text[j]):
                k = j
                while k < len(text) and text[k] in ".-":
                    k += 1
                if k == j or (k < len(text) and _name_char(text[k])):
                    ok = False
        if ok:
            return True
        i = text.find(token, i + 1)
    return False


def _step_agreed_texts(step: dict, keys) -> List[str]:
    out = []
    for key in keys:
        v = step.get(key)
        if isinstance(v, str):
            out.append(v)
    if "after" in keys:
        for a in step.get("after") or []:
            if isinstance(a, str):
                out.append(a)
    if "if_not" in keys and isinstance(step.get("if_not"), dict):
        for k in ("kind", "text", "run"):
            v = step["if_not"].get(k)
            if isinstance(v, str):
                out.append(v)
    if "variants" in keys and isinstance(step.get("variants"), dict):
        for v in step["variants"].values():
            if isinstance(v, dict):
                for k in ("do", "ensure", "done"):
                    x = v.get(k)
                    if isinstance(x, str):
                        out.append(x)
    return out


def _value_names_of(step: dict) -> set:
    """The `${NAME}` names the step's agreed fields use and the value names its `when:` condition reads (`say` and `note`
    never substitute values)."""
    from . import plan_source, plan_when
    out = set()
    for text in _step_agreed_texts(step, ("who", "after", "within", "not_before", "not_after", "require", "do", "done",
                                          "if_not", "variants")):
        out.update(plan_source.PLACEHOLDER.findall(text))
    when = step.get("when")
    if isinstance(when, str) and when:
        terms, _ = plan_when.parse_condition(when)
        if terms:
            out.update(name for name, _ in terms)
    return out


def _named_files(step: dict, files: dict) -> set:
    """{(path, base name, sha)} of the file entries of the playbook named by the step's `do`, `ensure`, `require`, `else` or a
    variant's `do`/`ensure`."""
    text = "\n".join(_step_agreed_texts(step, _FILE_NAME_TOKENS) +
                     (_step_agreed_texts(step, ("if_not",)) if isinstance(step.get("if_not"), dict) else []) +
                     _step_agreed_texts(step, ("variants",)))
    out = set()
    for key, f in (files or {}).items():
        if not isinstance(f, dict):
            continue
        path = f.get("path") or (key.split(":", 1)[1] if ":" in key else "")
        base = posixpath.basename(path)
        if _has_token(text, path) or _has_token(text, base):
            out.add((path, base, f.get("sha")))
    return out


def _values_same(old_step: dict, new_step: dict, old_defs: dict, new_defs: dict) -> bool:
    for name in _value_names_of(old_step) | _value_names_of(new_step):
        if name not in old_defs or name not in new_defs or old_defs[name] != new_defs[name]:
            return False
    return True


def _files_same(old_step: dict, new_step: dict, old_files: dict, new_files: dict) -> bool:
    return _named_files(old_step, old_files) == _named_files(new_step, new_files)


def _norm_carry_files(files) -> dict:
    out = {}
    for k, v in (files or {}).items():
        if isinstance(v, dict):
            out[k] = {"path": v.get("path") or "", "sha": v.get("sha")}
    return out


def current_carry_source(name: str) -> Optional[dict]:
    """{"texts": {key: text}, "files": {key: {"path", "sha"}}} of the playbook's source now, or None for a plan.md-only
    playbook."""
    from . import plan_source
    src = source(name)
    if not src:
        return None
    shas = plan_source.files(src)
    files = {k: {"path": plan_source.entry_path(src, k), "sha": shas.get(k)} for k in plan_source.keys(src)}
    return {"texts": plan_source.texts(src), "files": files}


def carry_context(texts: dict, files, name: Optional[str], resolved_over: Optional[dict] = None):
    """One agreement's carry view: the template plan (placeholders in place), the resolved plan (values substituted), the
    values definitions and the file entries; None when they do not parse (the carry then drops every mark). When the
    resolved plan is already at hand (`resolved_over`), the texts are not assembled a second time."""
    from . import plan_source
    if not isinstance(texts, dict):
        return None
    norm = _norm_carry_files(files)
    if isinstance(texts.get("concept"), str):
        includes = {k[len(plan_source.INCLUDE):]: t for k, t in texts.items()
                    if k.startswith(plan_source.INCLUDE) and isinstance(t, str)}
        spliced = plan_source.splice_kept(texts["concept"], includes)
        vals, _ = plan_source.parse_values(texts.get("values") or "")
        if name:
            vals = dict(vals, PLAN=name)
        template, errors = plan_format.parse(spliced)
        if template is None or errors:
            return None
        if resolved_over is not None:
            resolved = resolved_over
        else:
            body, _ = plan_source.assemble(texts["concept"], texts.get("values") or "", includes, name or "")
            resolved, rerrors = plan_format.parse(body) if body else (None, [])
            if resolved is None or rerrors:
                return None
        return {"template": template, "resolved": resolved, "defs": vals, "files": norm}
    if isinstance(texts.get("plan.md"), str):
        template, errors = plan_format.parse(texts["plan.md"])
        if template is None or errors:
            return None
        return {"template": template, "resolved": resolved_over or template,
                "defs": dict({"PLAN": name} if name else {}), "files": norm}
    return None


def _current_carry_context(name: str, plan: dict, carry: Optional[dict] = None):
    from . import plan_source
    if carry is not None:
        return carry_context(carry.get("texts"), carry.get("files"), name, resolved_over=plan)
    if not source(name):
        return {"template": plan, "resolved": plan, "defs": dict({"PLAN": name} if name else {}), "files": {}}
    src = current_carry_source(name)
    if src is None:
        return None
    return carry_context(src["texts"], src["files"], name, resolved_over=plan)


def _old_carry_context(name: str, sha: str, recs: List[dict]):
    texts, shas = kept_at(name, sha)
    if shas is None:
        for r in reversed(recs):
            if r.get("ev") == "approve" and r.get("sha") == sha and isinstance(r.get("files"), dict):
                shas = r["files"]
                break
    return carry_context(texts, shas, name)


def carry_dropped(old: dict, cur: dict) -> set:
    """The steps (in either plan) whose marks are dropped going from the `old` carry context to `cur` (design.md, D6): a
    changed step (its resolved fingerprint, values read including `when:`, or named files) and every step that `after`-rests
    on a changed or dropped step, transitively; all steps when the mode switched."""
    old_res = {str(s["num"]): s for s in old["resolved"]["steps"]}
    cur_res = {str(s["num"]): s for s in cur["resolved"]["steps"]}
    old_tpl = {str(s["num"]): s for s in old["template"]["steps"]}
    cur_tpl = {str(s["num"]): s for s in cur["template"]["steps"]}
    old_mode = old["resolved"].get("mode") or "strict"
    cur_mode = cur["resolved"].get("mode") or "strict"
    changed = {}
    for n in set(old_res) | set(cur_res):
        if old_mode != cur_mode or n not in old_res or n not in cur_res:
            changed[n] = True
        elif step_fp(old_res[n], old_mode) != step_fp(cur_res[n], cur_mode):
            changed[n] = True
        elif n not in old_tpl or n not in cur_tpl:
            changed[n] = True
        elif not _values_same(old_tpl[n], cur_tpl[n], old["defs"], cur["defs"]):
            changed[n] = True
        elif not _files_same(old_res[n], cur_res[n], old["files"], cur["files"]):
            changed[n] = True
        else:
            changed[n] = False
    memo = {}

    def dropped(n):
        if n in memo:
            return memo[n]
        if changed.get(n, True):
            memo[n] = True
            return True
        deps = set()
        for src in (old_res, cur_res):
            s = src.get(n)
            if s and isinstance(s.get("after"), list):
                deps.update(str(a) for a in s["after"])
        memo[n] = any(a not in old_res or a not in cur_res or dropped(a) for a in deps)
        return memo[n]

    return {n for n in set(old_res) | set(cur_res) if dropped(n)}


def flex_carry(name: str, plan: dict, recs: List[dict], agreed: dict, carry: Optional[dict] = None) -> Optional[dict]:
    """{(old digest, step): kept} for a flexible or draft playbook: a mark of an earlier agreement is carried to the plan being folded
    only when its step, every step in its transitive `after` closure, the values it reads (including `when:`) and the files
    its resolved text names (values substituted) are unchanged between the two versions (design.md, D6). None when the plan
    is not flexible; {} (every old mark dropped) when the current texts or the plan's template cannot be compared —
    fail closed."""
    if plan.get("mode") != "flexible":
        return None
    if not name:
        return {}
    cur = _current_carry_context(name, plan, carry)
    if cur is None:
        return {}
    cur_steps = {str(s["num"]) for s in cur["resolved"]["steps"]}
    out = {}
    shas = sorted({r.get("sha") for r in recs if isinstance(r.get("sha"), str) and r.get("sha") != agreed.get("sha")})
    for sha in shas:
        old = _old_carry_context(name, sha, recs)
        if old is None:
            continue
        drops = carry_dropped(old, cur)
        for n in cur_steps:
            out[(sha, n)] = n not in drops
    return out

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


def variant_kept(r: dict, digest: str, fp: str, carry: Optional[dict] = None, dropped: Optional[set] = None,
                 num: str = "") -> bool:
    """Does a record stay for step `num` under the current agreement? A record of another digest stays only when the step's
    fingerprint is unchanged and the D6 carry keeps it (the same rule the fold and the round/attempt derivation use)."""
    if r.get("sha") == digest:
        return True
    if r.get("sfp") != fp:
        return False
    if dropped is not None:
        return str(num) not in dropped
    if carry is not None:
        return bool(carry.get((r.get("sha"), str(num)), False))
    return True


def draft_revisions(recs: List[dict]) -> dict:
    """{step: {"rev", "text", "fp"}} of the latest revision record of every step of a draft run (D13)."""
    out = {}
    for r in recs or []:
        if not isinstance(r, dict) or r.get("ev") != "revision":
            continue
        st = str(r.get("step"))
        rev = r.get("rev")
        text = r.get("text")
        if not isinstance(rev, int) or isinstance(rev, bool) or rev < 1 or not isinstance(text, dict):
            continue
        prev = out.get(st)
        if prev is not None and prev["rev"] > rev:
            continue
        text = dict(text)
        text["num"] = st
        out[st] = {"rev": rev, "text": text, "fp": r.get("fp") or step_fp(text, "draft")}
    return out


def draft_steps(revs: dict) -> List[dict]:
    """The steps of a draft run from its revisions, in the order of their ids (D13)."""
    return [dict(revs[k]["text"]) for k in sorted(revs)]


def draft_plan(plan: dict, recs: List[dict]) -> dict:
    """The plan of a draft run: the frame of the playbook with the steps its journal's revisions hold (D13)."""
    if (plan or {}).get("mode") != "draft":
        return plan
    out = dict(plan)
    out["steps"] = draft_steps(draft_revisions(recs))
    return out


def draft_filter(recs: List[dict]) -> List[dict]:
    """The records a draft run's fold reads (D13, D14): revision records are dropped; a mark counts only under its step's
    current revision, and only after the last revision change that drops its step (its own new revision, or an ancestor's
    change through the transitive `after` closure). The old records stay in the journal for the history."""
    finals, live, cuts = {}, {}, {}
    for i, r in enumerate(recs or []):
        if not isinstance(r, dict) or r.get("ev") != "revision":
            continue
        st = str(r.get("step"))
        rev, text = r.get("rev"), r.get("text")
        if not isinstance(rev, int) or isinstance(rev, bool) or not isinstance(text, dict):
            continue
        t = dict(text)
        t["num"] = st
        live[st] = t
        finals[st] = {"rev": rev, "fp": r.get("fp") or step_fp(t, "draft")}
        changed, frontier = {st}, [st]
        while frontier:
            x = frontier.pop()
            for s2, t2 in live.items():
                if x in (t2.get("after") or []) and s2 not in changed:
                    changed.add(s2)
                    frontier.append(s2)
        for d in changed:
            cuts[d] = max(cuts.get(d, -1), i)
    out = []
    for i, r in enumerate(recs or []):
        if not isinstance(r, dict):
            continue
        ev = r.get("ev")
        if ev == "revision":
            continue
        if ev in MARK_EVS:
            st = str(r.get("step"))
            fin = finals.get(st)
            if fin is None or i <= cuts.get(st, -1):
                continue
            if r.get("rev") != fin["rev"] or r.get("fp") != fin["fp"]:
                continue
        out.append(r)
    return out


def draft_starts(recs: List[dict], step: Optional[str] = None) -> int:
    """How many `start` records a draft run has (D14: the whole run's attempts, every step and every digest of it)."""
    return sum(1 for r in recs or [] if isinstance(r, dict) and r.get("ev") == "start"
               and (step is None or str(r.get("step")) == str(step)))


def _draft_defs(text: Optional[str], name: str) -> dict:
    from . import plan_source
    vals, _ = plan_source.parse_values(text or "")
    if name:
        vals = dict(vals, PLAN=name)
    return vals


def _draft_template_steps(texts: dict, src: Optional[dict] = None, files: Optional[dict] = None,
                          holder: Optional[str] = None) -> Optional[dict]:
    """{step num: step} of a draft frame's template (the spliced concept with its `${NAME}` placeholders in place), or None
    when the template cannot be read. The revision text in the journal is already expanded, so which values a step reads
    is read from its template, not from the revision. An include relative to the concept (`../shared/steps.md`) is found by
    the paths the agreement recorded, resolved as the normal build resolves it (from the repository root inside git, else
    from `holder`'s directory), not by its spelling alone."""
    from . import plan_source
    concept = texts.get("concept")
    if not isinstance(concept, str):
        return None

    def include_key(rel: str) -> Optional[str]:
        if rel.startswith("/"):
            return None
        norm = posixpath.normpath(rel)
        if src and src.get("concept"):
            p = plan_source.resolve(src["concept"], rel)
            key = next((k for k in texts if k.startswith(plan_source.INCLUDE) and src.get(k) == p), None)
            if key is not None:
                return key
        cpath = ""
        if isinstance(files, dict):
            c = files.get("concept")
            if isinstance(c, dict):
                cpath = c.get("path") or ""
            elif isinstance(c, str):
                cpath = c
        if cpath:
            targets = []
            if holder:
                targets.append(posixpath.normpath(plan_source.repo_path(plan_source.resolve(holder, rel))))
            targets.append(posixpath.normpath(posixpath.join(posixpath.dirname(cpath), rel)))
            for target in targets:
                key = next((k for k in texts if k.startswith(plan_source.INCLUDE) and
                            isinstance(files.get(k), dict) and files[k].get("path") and
                            posixpath.normpath(files[k]["path"]) == target), None)
                if key is not None:
                    return key
        return next((k for k in texts if k.startswith(plan_source.INCLUDE) and
                     (k[len(plan_source.INCLUDE):] == norm or k.endswith("/" + norm))), None)

    includes = {}
    for rel in plan_source.INCLUDE_LINE.findall(concept):
        norm = posixpath.normpath(rel)
        key = include_key(rel)
        if key is not None:
            includes[norm] = texts[key]
    spliced, _ = plan_source.assemble_splice(concept, includes)
    p, errs = plan_format.parse(spliced)
    if p is None or errs:
        return None
    return {str(s["num"]): s for s in p.get("steps") or [] if isinstance(s, dict) and "num" in s}


def draft_carry_drops(name: str, steps: List[dict], old_sha: str, new_sha: str) -> set:
    """The draft steps whose marks of the frame digest `old_sha` are not carried to `new_sha` (D12, D6): the installed
    revision text is unchanged (revisions live in the journal), and the values its template reads and the files its text
    names are compared between the two frames (the old agreed copy and the source now); a changed value or file drops the
    step and its transitive `after` dependents. A plan-only draft has no values or files to compare (no drop); a missing
    old copy of a concept, or a template that cannot be read, fails closed (every step drops)."""
    from . import plan_source
    ids = {str(s["num"]) for s in steps}
    if not name or not source(name):
        return set()
    cur = current_carry_source(name)
    if cur is None:
        return set(ids)
    kept, shas = kept_at(name, old_sha)
    if not kept or shas is None:
        return set(ids)
    now = source(name) or {}
    old_tpl = _draft_template_steps(kept, files=shas, holder=now.get("concept"))
    new_tpl = _draft_template_steps(cur.get("texts") or {}, now)
    if old_tpl is None or new_tpl is None:
        return set(ids)
    old_defs = _draft_defs(kept.get("values"), name)
    new_defs = _draft_defs((cur.get("texts") or {}).get("values"), name)
    old_files = _norm_carry_files(shas)
    new_files = _norm_carry_files(cur.get("files") or {})
    by = {str(s["num"]): s for s in steps}
    changed = {}
    for n, st in by.items():
        ots, nts = old_tpl.get(n), new_tpl.get(n)
        if ots is None or nts is None or not _values_same(ots, nts, old_defs, new_defs) or \
                not _files_same(st, st, old_files, new_files):
            changed[n] = True
    memo = {}

    def dropped(n):
        if n in memo:
            return memo[n]
        if changed.get(n, False) or n not in by:
            memo[n] = True
            return True
        deps = [str(a) for a in (by[n].get("after") or [])]
        memo[n] = any(a not in by or dropped(a) for a in deps)
        return memo[n]

    return {n for n in by if dropped(n)}


def _draft_drops_for_fold(name: Optional[str], recs: List[dict], current_sha: str) -> dict:
    """{old frame digest: set of dropped steps} for the marks of a draft fold."""
    if not name:
        return {}
    rev_steps = draft_steps(draft_revisions(recs))
    shas = sorted({r.get("sha") for r in recs or []
                   if isinstance(r, dict) and r.get("ev") in MARK_EVS and isinstance(r.get("sha"), str)
                   and r.get("sha") and r.get("sha") != current_sha})
    return {sh: draft_carry_drops(name, rev_steps, sh, current_sha) for sh in shas}


def round_attempt(plan: dict, recs: List[dict], digest: str, num: str, name: Optional[str] = None,
                  dropped: Optional[set] = None) -> dict:
    """The round, attempt, open attempt, its variant, the preliminary choice and a rollback's failed attempt of step `num`,
    derived from the run's records (design.md, D7). One rule for the tool and the plugin (tests/vectors/variants-rounds.json):
    an attempt is the ordinal of the step's `start` records in the run, never reused (old digests included); the records that
    make up the open attempt are the ones the fold keeps (carried by sfp/D6 or of the current digest). A round opens where the
    mandate cap counts its start — round 1 at first readiness, a new round on a failure of the step's own `else fix`/`else
    rollback` while it held, a pass of its loop (a `decide yes` of its condition), and for a recovery step each time the fold
    turns it on; every opening strictly increases the number."""
    steps = {str(s["num"]): s for s in plan.get("steps") or []}
    s = steps.get(str(num))
    empty = {"round": 1, "attempt": 0, "open": False, "variant": "", "choice": "",
             "rollback_attempt": 0, "rollback_variant": ""}
    if s is None:
        return empty
    mode = plan.get("mode") or "strict"
    fps = {n: step_fp(x, mode) for n, x in steps.items()}
    carry = None
    if dropped is None and plan.get("mode") == "flexible" and name and recs:
        agreed = None
        for r in recs:
            if isinstance(r, dict) and r.get("ev") == "approve":
                agreed = r
        if agreed is None:
            agreed = {"sha": digest}
        carry = flex_carry(name, plan, recs, agreed)
        if carry is None:
            carry = {}

    def kept(r):
        return variant_kept(r, digest, fps.get(str(r.get("step")), ""), carry=carry, dropped=dropped, num=str(r.get("step")))

    kept_recs, ordinals = [], {}
    start_ordinal = 0
    for r in recs or []:
        if not isinstance(r, dict) or r.get("ev") == "approve":
            continue
        step = str(r.get("step"))
        if r.get("ev") == "start" and step == str(num):
            start_ordinal += 1
            if not kept(r):
                continue
            ordinals[len(kept_recs)] = start_ordinal
        elif not kept(r):
            continue
        kept_recs.append(r)
    rnd, fallback_att, variant, choice = 1, 0, "", ""
    rollback_attempt, rollback_variant = 0, ""
    opened, held = False, False
    loop_cond, loop_mode = "", ""
    if isinstance(s.get("loop"), str):
        loop_cond = s["loop"]
        cond = steps.get(loop_cond)
        if cond and isinstance(cond.get("loop"), dict):
            loop_mode = cond["loop"].get("mode") or "while"
    while_seen, recovery_seen = False, False
    recovery = s.get("kind") == "recovery"
    prev_mark = "off"

    carry_map = None
    if plan.get("mode") == "flexible":
        carry_map = {(r.get("sha"), str(r.get("step"))): True for r in kept_recs
                     if r.get("sha") and digest and r.get("sha") != digest}

    def mark_after(upto: int) -> str:
        sim = [{"ev": "approve", "sha": digest or "x", "ts": 0}] + kept_recs[:upto]
        st = fold(plan, sim, digest or "x", name=name, carry_override=carry_map)
        return st["marks"].get(str(num), "off")

    for i, r in enumerate(kept_recs):
        ev, step = r.get("ev") or "", str(r.get("step"))
        val = r.get("value") or ""
        if recovery:
            now_mark = mark_after(i + 1)
            if prev_mark == "off" and now_mark != "off":
                if recovery_seen:
                    rnd += 1
                else:
                    recovery_seen = True
                opened, choice, held = False, "", False
            elif prev_mark != "off" and now_mark == "off":
                opened, choice, held = False, "", False
            prev_mark = now_mark
        if loop_cond and step == loop_cond and ev == "decide" and val == "yes":
            if loop_mode == "do":
                rnd += 1
            elif while_seen:
                rnd += 1
            else:
                while_seen = True
            opened, choice, held = False, "", False
        if step != str(num):
            continue
        if ev == "variant":
            rr = r.get("round")
            if not isinstance(rr, int) or rr == rnd:
                choice = val
        elif ev == "start":
            if opened:
                continue
            fallback_att = ordinals.get(i, 0)
            variant = val
            opened, choice, held = True, "", True
            rollback_attempt, rollback_variant = 0, ""
        elif ev == "take":
            choice = ""
        elif ev == "wait":
            opened, choice, held, variant = False, "", False, ""
        elif ev in ("done", "skip", "stop", "rolled-back"):
            opened, choice, held, variant = False, "", False, ""
            rollback_attempt, rollback_variant = 0, ""
        elif ev == "fail":
            kind = (s.get("if_not") or {}).get("kind")
            if held:
                if kind in ("fix", "rollback"):
                    rnd += 1
                if kind == "rollback":
                    rollback_attempt, rollback_variant = fallback_att, variant
            opened, choice, held, variant = False, "", False, ""
    return {"round": max(1, rnd), "attempt": start_ordinal, "open": opened, "variant": variant, "choice": choice,
            "rollback_attempt": rollback_attempt, "rollback_variant": rollback_variant}

def fold(plan: dict, recs: List[dict], current_sha: str, parts: Optional[dict] = None, name: Optional[str] = None,
         carry_source: Optional[dict] = None, carry_override: Optional[dict] = None) -> dict:
    """{"agreed": the last approve or None, "current": it is of the current content, "marks": {num: mark},
    "rounds": {num: failed fix rounds}, "why": {num: last reason/proof}, "status": draft|changed|agreed|running|stopped|done}.
    A record counts under the agreement of its sha; after the plan was edited and agreed again, a record of a step
    whose text the edit did not touch counts too — by the step's fingerprint (``sfp``), and in a flexible or draft playbook
    only when the step, its transitive `after` closure, the values it reads and the files it names are unchanged (``flex_carry``).
    A plan with loops also holds "loops": {condition: {"iter", "phase"}}."""
    mode = plan.get("mode") or "strict"
    draft_drops = _draft_drops_for_fold(name, recs, current_sha) if mode == "draft" else {}
    if mode == "draft":
        recs = draft_filter(recs)
    steps = {s["num"]: s for s in plan["steps"]}
    fps = {n: step_fp(s, mode) for n, s in steps.items()}
    var_steps = {n for n, s in steps.items() if s.get("variants")}
    attempts = {n: 0 for n in var_steps}
    attempt_variant = {n: "" for n in var_steps}
    attempt_open = {n: False for n in var_steps}
    all_starts = {n: 0 for n in var_steps}
    rollback_attempt = {n: 0 for n in var_steps}
    rollback_variant = {n: "" for n in var_steps}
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
    finished = False
    for r in recs:
        if r.get("ev") == "approve":
            agreed = r
        if r.get("ev") == "finish" and r.get("sha") == current_sha:
            finished = True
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
            if b in attempt_open:
                attempt_open[b] = False
                rollback_attempt[b], rollback_variant[b] = 0, ""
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
        if carry_override is not None:
            carry = carry_override
        else:
            carry = flex_carry(name, plan, recs, agreed, carry=carry_source) if plan.get("mode") == "flexible" else None
        for r in recs:
            n, ev = r.get("step"), r.get("ev")
            if n not in steps:
                continue
            if n in var_steps and ev == "start":
                all_starts[n] += 1
            if mode == "draft":
                other = bool(r.get("sha") != current_sha and str(n) in draft_drops.get(r.get("sha"), set()))
            else:
                other = not variant_kept(r, agreed.get("sha"), fps.get(n), carry=carry, num=n)
            if other:
                if n in var_steps and ev == "start" and not attempt_open[n]:
                    attempts[n] = all_starts[n]
                if ev in ("done", "skip") and isinstance(steps[n].get("loop"), str) and \
                        (loops.get(steps[n]["loop"]) or {}).get("phase") == "body":
                    dropped.add(steps[n]["loop"])
                continue  # edited and re-agreed: only a step whose text (and D6 carry) is unchanged keeps its marks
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
            if ev == "variant":
                continue  # a preliminary choice: no step mark changes
            if n in var_steps and ev in ("done", "fail", "wait", "rolled-back"):
                if ev == "rolled-back":
                    ok = marks[n] == "rollback" and r.get("attempt") == rollback_attempt[n] and \
                        (r.get("value") or "") == rollback_variant[n]
                else:
                    ok = attempt_open[n] and r.get("attempt") == attempts[n] and (r.get("value") or "") == attempt_variant[n]
                if not ok:
                    continue  # a mark of another attempt or variant, or a rollback of another attempt, is refused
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
                if n in var_steps:
                    attempts[n] = all_starts[n]
                    attempt_variant[n] = r.get("value") or ""
                    attempt_open[n] = True
                    rollback_attempt[n], rollback_variant[n] = 0, ""
            elif ev == "wait":
                marks[n], why[n], started[n] = "wait", r.get("why") or "", 0.0
                holder.pop(n, None)
                if n in var_steps:
                    attempt_open[n] = False
                    rollback_attempt[n], rollback_variant[n] = 0, ""
            elif ev == "skip":
                marks[n], why[n] = "skip", r.get("why") or ""
                holder.pop(n, None)
                if n in var_steps:
                    attempt_open[n] = False
            elif ev == "done":
                marks[n], why[n] = "done", r.get("proof") or ""
                if n in var_steps:
                    attempt_open[n] = False
            elif ev == "stop":
                marks[n], why[n] = "stop", r.get("why") or ""
                if n in var_steps:
                    attempt_open[n] = False
            elif ev == "rolled-back":
                marks[n], why[n] = "stop", "rolled back: " + (r.get("why") or why[n])
                if n in var_steps:
                    attempt_open[n] = False
                    rollback_attempt[n], rollback_variant[n] = 0, ""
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
                if n in var_steps:
                    if kind == "rollback":
                        rollback_attempt[n], rollback_variant[n] = attempts[n], attempt_variant[n]
                    attempt_open[n] = False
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
    elif finished:
        status = "done"
    elif marks and all(m in DONE + ("off",) for m in marks.values()):
        status = "done"
    elif progressed or any(m in ("run", "done", "rollback", "skip") for m in marks.values()):
        status = "running"
    else:
        status = "agreed"
    out = {"agreed": agreed, "current": current, "marks": marks, "rounds": rounds, "why": why, "started": started,
           "status": status, "decided": decided, "holder": holder}
    if var_steps:
        out["attempts"] = attempts
        out["variant"] = attempt_variant
        out["attempt_open"] = attempt_open
    if loops:
        out["loops"] = loops
    if finished:
        out["finished"] = True
    if pending is not None:
        out["pending"] = pending
        out["agreements"] = held
    return out
