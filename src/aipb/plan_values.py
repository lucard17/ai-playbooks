"""The values of a case, apart from its concept (plan spec: "A value of a case is changed in place and agreed by the approver
that stood").

  Bounds: APPROVER in (alice, bob); HOST matches /host-[a-c]/        a header line of the concept: the values a case may take
  aipb playbook set-value <name> NAME=value [NAME=value …]            change a value of the case in place; the agreement follows

The concept is reviewed (a merge request), the values are not, so the set a value may come from is the concept's. An
`Approvers:` line that names a placeholder (`Approvers: ${APPROVER}`) must bound it with `in (…)`: whoever edits the values
can then choose the approver only from the set the reviewed concept permits, and the values are agreed by the approvers that
stood before the change, not by the ones it names.
"""

from __future__ import annotations

import os
import re
from typing import Dict, List, Optional, Tuple

from . import plan_autorun, plan_format, plan_source, plan_store

BOUNDS = re.compile(r"^Bounds:\s*(.*?)\s*$")
APPROVERS = re.compile(r"^Approvers:\s*(.*?)\s*$")
secret = plan_autorun.secret


def _lines(text: str, rx) -> List[str]:
    return [m.group(1) for _, l in plan_autorun._outside(text or "") for m in [rx.match(l)] if m]


def bounds_of(text: str) -> Tuple[Dict[str, tuple], List[str]]:
    """({NAME: bound}, errors) of the `Bounds:` line of a concept (its includes spliced in)."""
    lines = _lines(text, BOUNDS)
    out: Dict[str, tuple] = {}
    errors = ["Bounds: more than one line"] if len(lines) > 1 else []
    for l in lines[:1]:
        errors += [e.replace("autorun values:", "Bounds:", 1) for e in plan_autorun._values(l, out)]
    return out, errors


def approver_names(text: str) -> List[str]:
    """The placeholders of the concept's `Approvers:` line."""
    return sorted({n for l in _lines(text, APPROVERS)[:1] for n in plan_source.PLACEHOLDER.findall(l)})


def _spliced(src: dict) -> Optional[str]:
    try:
        with open(src["concept"], encoding="utf-8", newline="") as f:
            raw = f.read()
    except (OSError, ValueError, KeyError):
        return None
    return plan_source.splice(raw, src["concept"])[0]


def bound_problems(spliced: str, values: Dict[str, str], names=None) -> List[str]:
    """What keeps the values from the concept's bounds: a value outside its bound, an `Approvers:` placeholder the concept
    does not bound by `in (…)`, a bound of a name the concept does not use, a `when:` literal outside a bound. `names` —
    only these values are judged."""
    from . import plan_when
    bounds, out = bounds_of(spliced)
    approvers = approver_names(spliced)
    used = set(plan_source.PLACEHOLDER.findall(spliced)) | plan_when.used_names(spliced)
    out += ["Bounds: %s is not a value of the concept" % n for n in sorted(set(bounds) - used)]
    out += ["Approvers: ${%s} is not bounded — the concept names the set the approver is chosen from: a line "
            "`Bounds: %s in (a, b)`" % (n, n) for n in approvers if bounds.get(n, ("",))[0] != "in"]
    out += plan_when.bound_problems(spliced, bounds)
    return out + value_problems(spliced, values, names)


def value_problems(spliced: str, values: Dict[str, str], names=None) -> List[str]:
    """The values outside the bounds of this concept text (`names` — only these are judged)."""
    bounds, _ = bounds_of(spliced)
    approvers = approver_names(spliced)
    out: List[str] = []
    for n, bound in sorted(bounds.items()):
        if n not in values or (names is not None and n not in names):
            continue
        for item in ([x.strip() for x in values[n].split(",")] if n in approvers and bound[0] == "in" else [values[n]]):
            r = plan_autorun.check_value(n, item, bound)
            if r:
                out.append(r)
    return out


def problems(src: Optional[dict], name: str = "", st: Optional[dict] = None, plan: Optional[dict] = None) -> List[str]:
    """`check` of a case: its values against the concept's bounds; while the concept part is pending, a value that names an
    approver is also judged by the bounds of the concept that was agreed — a bound widened in the same edit is not yet the
    reviewed set."""
    spliced = _spliced(src or {})
    if spliced is None or not (src or {}).get("values"):
        return []
    try:
        with open(src["values"], encoding="utf-8", newline="") as f:
            values, _ = plan_source.parse_values(f.read())
    except (OSError, ValueError):
        return []
    return ([UNKNOWN_STANDING] if unknown_standing(name, st) and not (st or {}).get("current") else []) \
        + bound_problems(spliced, values) + agreed_bound_problems(name, st, values, None, plan, spliced)


def agreed_spliced(name: str, st: Optional[dict]) -> Optional[str]:
    """The concept as it was agreed (from the agreed copy), includes spliced in; None — no copy was kept."""
    a = (st or {}).get("agreed")
    kept = plan_store.agreed_copy(name, a.get("sha"), a.get("files")) if a else {}
    if "concept" not in kept:
        return None
    includes = {k[len(plan_source.INCLUDE):]: t for k, t in kept.items() if k.startswith(plan_source.INCLUDE)}
    return plan_source.splice_kept(kept["concept"], includes)


def concept_pending(st: Optional[dict]) -> bool:
    return bool((st or {}).get("agreed")) and "concept" in ((st or {}).get("pending") or [])


def agreed_bound_problems(name: str, st: Optional[dict], values: Dict[str, str], names=None, plan: Optional[dict] = None,
                          spliced: Optional[str] = None) -> List[str]:
    """While the concept part is pending, the approver values judged by the bounds of the agreed concept. Without the agreed
    copy nothing is taken from the edited concept: a name that does not already stand cannot be added at all."""
    if not concept_pending(st):
        return []
    sp = agreed_spliced(name, st)
    if sp is None:
        stood = {x.lower() for x in prior_approvers(name, st, plan) or []}
        new = sorted({x.strip() for n in approver_names(spliced or "") if names is None or n in names
                      for x in values.get(n, "").split(",") if x.strip() and x.strip().lower() not in stood})
        return ["%s %s not standing approver%s and the agreed copy of the concept is missing, so the bound of the agreed "
                "concept cannot be read — agree the concept again first"
                % (", ".join(new), "is" if len(new) == 1 else "are", "" if len(new) == 1 else "s")
                ] if new else []
    judged = set(approver_names(sp)) & (set(values) if names is None else set(names))
    return value_problems(sp, values, judged)


def approver_value_names(name: str, st: dict, src: dict) -> List[str]:
    """The names an approver placeholder of the agreed concept resolves to with the values now."""
    sp = agreed_spliced(name, st)
    if sp is None and not concept_pending(st):
        sp = _spliced(src)  # the concept on disk is the agreed one
    if sp is None:
        return []  # no agreed view: no name comes in from the edited concept
    try:
        with open(src["values"], encoding="utf-8", newline="") as f:
            values, _ = plan_source.parse_values(f.read())
    except (OSError, ValueError):
        return []
    return [x.strip() for n in approver_names(sp) for x in values.get(n, "").split(",") if x.strip()]


def value_changes(old: str, new: str) -> List[Tuple[str, str, str]]:
    """[(NAME, old value, new value)] between two values texts, by name; a value that is not there is ''."""
    a, _ = plan_source.parse_values(old or "")
    b, _ = plan_source.parse_values(new or "")
    return [(n, a.get(n, ""), b.get(n, "")) for n in sorted(set(a) | set(b)) if a.get(n) != b.get(n)]


def say(cfg: Optional[dict], changes: List[Tuple[str, str, str]]) -> str:
    """`NAME old→new; …` for a card or `show`; the value of a secret is never in it."""
    from .lang import say as tr
    return "; ".join(tr(cfg, "values.secret", n) if secret(n) else "%s %s→%s" % (n, o or "-", v or "-") for n, o, v in changes)


def since_agreed(name: str, st: dict) -> List[Tuple[str, str, str]]:
    """The values that differ from the ones agreed; [] — nothing differs, or the agreed text was not kept."""
    a = st.get("agreed")
    src = plan_store.source(name)
    if not a or not src:
        return []
    kept = plan_store.agreed_copy(name, a.get("sha"), a.get("files"))
    now = plan_source.texts(src).get("values")
    return value_changes(kept["values"], now) if "values" in kept and now is not None else []


def agreed_plan(name: str, st: dict) -> Optional[dict]:
    """The plan as the person agreed it, assembled from the agreed copy; None — no copy was kept."""
    a = st.get("agreed")
    kept = plan_store.agreed_copy(name, a.get("sha"), a.get("files")) if a else {}
    if "concept" not in kept or "values" not in kept:
        return None
    includes = {k[len(plan_source.INCLUDE):]: t for k, t in kept.items() if k.startswith(plan_source.INCLUDE)}
    text, _ = plan_source.assemble(kept["concept"], kept["values"], includes, name)
    plan, errors = plan_format.parse(text)
    return None if errors else plan


UNKNOWN_STANDING = ("the standing approvers cannot be told: the agreement has no recorded approvers, no agreed copy and no "
                    "known person who agreed it — restore the agreed files, or start the run again (aipb playbook new)")


def prior_approvers(name: str, st: dict, plan: dict = None) -> Optional[List[str]]:
    """Who stands: the approvers the last agreement recorded, else the `Approvers:` of the agreed copy, else the one known
    person who agreed it; None — nobody can be told. Never read from the plan or the values being edited."""
    a = st.get("agreed") or {}
    if isinstance(a.get("approvers"), list):
        return list(a["approvers"])
    old = agreed_plan(name, st)
    if old is not None:
        return list(old.get("approvers") or [])
    by = a.get("by") or ""
    return [by] if by and by != "the person" else None


def unknown_standing(name: str, st: Optional[dict]) -> bool:
    return bool((st or {}).get("agreed")) and prior_approvers(name, st) is None


def _after_closures(plans) -> dict:
    """{step: the steps it rests on through `after`, transitively} over the steps of the given plans."""
    after = {}
    for p in plans:
        for s in p.get("steps") or []:
            after[str(s["num"])] = {str(a) for a in (s.get("after") or [])}
    memo = {}

    def closure(n):
        if n in memo:
            return memo[n]
        out = set(after.get(n) or ())
        for a in list(out):
            out |= closure(a)
        memo[n] = out
        return out

    for n in after:
        closure(n)
    return memo


def started(name: str, st: dict, plan: dict, new: dict, recs: List[dict], new_texts: Optional[dict] = None) -> List[int]:
    """The started steps that a pending change would drop: the same D6 carry rule the fold applies after the agreement (a
    changed step text, a value read including `when:`, a file named, or a step they or their dependents rest on). In a
    strict playbook a changed step fingerprint. A step whose dependent would be dropped is named too, so no proof is lost
    silently."""
    a = st.get("agreed") or {}
    old_ctx = None
    if st.get("current"):
        old = plan
        marks = st["marks"]
        kept, shas = plan_store.kept_at(name, a.get("sha"))
        old_files = shas or a.get("files")
        if kept:
            old_ctx = plan_store.carry_context(kept, old_files, name, resolved_over=old)
            carry = {"texts": kept, "files": old_files}
        else:
            src = plan_store.current_carry_source(name)
            old_ctx = plan_store.carry_context(src["texts"], src["files"], name, resolved_over=old) if src else None
            carry = None
    else:
        kept, shas = plan_store.kept_at(name, a.get("sha"))
        if kept:
            old_ctx = plan_store.carry_context(kept, shas or a.get("files"), name)
        if old_ctx is not None:
            old = old_ctx["resolved"]
            carry = {"texts": kept, "files": shas or a.get("files")}
        else:
            old = agreed_plan(name, st)
            if old is None:
                return []
            carry = None
        marks = plan_store.fold(old, recs, a.get("sha"), name=name, carry_source=carry)["marks"]
    started_nums = [s["num"] for s in old["steps"] if marks.get(s["num"]) in ("run", "rollback")]
    if not started_nums:
        return []
    nmode, omode = new.get("mode") or "strict", old.get("mode") or "strict"
    if nmode == "strict" and omode == "strict":
        fps = {s["num"]: plan_store.step_fp(s, nmode) for s in new["steps"]}
        olds = {s["num"]: plan_store.step_fp(s, omode) for s in old["steps"]}
        return [n for n in started_nums if fps.get(n) != olds.get(n)]
    if new_texts is not None:
        src = plan_store.current_carry_source(name)
        new_files = src["files"] if src else {}
        new_block = new_texts
    else:
        src = plan_store.current_carry_source(name)
        new_block = src["texts"] if src else None
        new_files = src["files"] if src else {}
    new_ctx = plan_store.carry_context(new_block, new_files, name, resolved_over=new) if new_block is not None else None
    if old_ctx is None or new_ctx is None:
        return list(started_nums)
    drops = plan_store.carry_dropped(old_ctx, new_ctx)
    closures = _after_closures([old, new])
    affected = []
    for n in started_nums:
        for d in drops:
            if d == n or n in closures.get(d, set()):
                affected.append(n)
                break
    return affected

def changed_steps(old: dict, new: dict) -> List[int]:
    omode, nmode = old.get("mode") or "strict", new.get("mode") or "strict"
    fps = {s["num"]: plan_store.step_fp(s, omode) for s in old["steps"]}
    now = {s["num"]: plan_store.step_fp(s, nmode) for s in new["steps"]}
    order = [s["num"] for s in old["steps"]] + [n for n in now if n not in fps]
    return [n for n in order if fps.get(n) != now.get(n)]


def refuse_started(name: str, nums: List[int], what: str) -> str:
    n = ", ".join(str(x) for x in nums)
    return ("step %s is started and not done, and %s changes its text — stop it first: aipb playbook stop %s <step> --why "
            "\"…\"; its mark would be lost with the old value" % (n, what, name))


def _write_values(path: str, assigned: Dict[str, str]) -> Tuple[Optional[str], str]:
    """(the new text of the values file, "") with each assigned name set in place — comments, order and the other lines
    as they were — or (None, why not)."""
    with open(path, encoding="utf-8", newline="") as f:
        text = f.read()
    out = []
    for line in text.splitlines(keepends=True):
        body = line.rstrip("\r\n")
        k, eq, _ = body.strip(plan_source.WHITE).partition("=")
        k = k.strip(plan_source.WHITE)
        if eq and k in assigned:
            out.append("%s=%s%s" % (k, assigned[k], line[len(body):]))
        else:
            out.append(line)
    new = "".join(out)
    got, errors = plan_source.parse_values(new)
    bad = [k for k, v in assigned.items() if got.get(k) != v]
    if errors or bad:
        return None, "%s does not read back as written (quotes, spaces at the ends)" % ", ".join(bad or sorted(assigned))
    return new, ""


def set_value(cfg: dict, name: str, items: List[str]) -> int:
    """`aipb playbook set-value <name> NAME=value …` — all or nothing."""
    from . import plan as P
    from . import plan_share
    assigned: Dict[str, str] = {}
    for it in items:
        k, _, v = it.partition("=")
        assigned[k] = v
    if any(c in v for v in assigned.values() for c in "\r\n\0"):
        return P._fail("a value has a line break or a NUL — one line each")
    with plan_store.locked(name):
        try:
            text, plan, sha, st = P.load(name)
        except ValueError as e:
            return P._fail(str(e))
        src = plan_store.source(name)
        if plan_share.is_shared(name):
            return P._fail("%s is shared: the values of a version are the server's; change them in a new version" % name)
        if not src or not src.get("values") or not src.get("concept"):
            return P._fail("%s has no values: it is a plan.md, not a concept with the values of a run — edit the playbook" % name)
        if plan_source.is_autorun(plan_store.path(name)):
            return P._fail("%s was created by autorun: its values are bounded by the standing agreement of its concept — "
                           "start a new run instead" % name)
        spliced = _spliced(src)
        try:
            with open(src["values"], encoding="utf-8", newline="") as f:
                old_values, _ = plan_source.parse_values(f.read())
        except OSError as e:
            return P._fail("values %s cannot be read: %s" % (src["values"], e.strerror or e))
        missing = [k for k in assigned if k not in old_values]
        if missing:
            return P._fail("%s: the run has no such value — a new value is a change of the concept (a merge request); "
                           "set-value changes the values a run has" % ", ".join(missing))
        new_text, why = _write_values(src["values"], assigned)
        if new_text is None:
            return P._fail(why)
        new_values, _ = plan_source.parse_values(new_text)
        bad = bound_problems(spliced, new_values, names=set(assigned)) + agreed_bound_problems(
            name, st, new_values, set(assigned), plan, spliced)
        if bad:
            return P._fail("not set — " + "; ".join(bad))
        body, eproblems = plan_source.expand(spliced, dict(new_values, PLAN=name), builtin={"PLAN"})
        bad_when = [p for p in eproblems if "when:" in p or "every step is skipped by the values" in p]
        if bad_when:  # expansion problems unrelated to when: were tolerated here before; a broken when: is not
            return P._fail("not set — " + "; ".join(bad_when))
        new_plan, errors = plan_format.parse(body)
        if new_plan is None:
            return P._fail("not set — the playbook with this value does not parse: " + "; ".join(errors))
        outside = [a for a in new_plan.get("approvers") or [] if a.lower() not in {p.lower() for p in P.people(cfg)}]
        if outside:
            return P._fail("not set — Approvers: %s is not in playbook.people — only a listed person can be an approver"
                           % ", ".join(outside))
        by = P._person(cfg)
        agreed_sp = agreed_spliced(name, st)
        blind = concept_pending(st) and agreed_sp is None  # no agreed view: whoever does not stand changes nothing
        if unknown_standing(name, st):
            return P._fail("not set — " + UNKNOWN_STANDING)
        if st["agreed"] and (blind or set(assigned) & (set(approver_names(spliced)) | set(approver_names(agreed_sp or "")))):
            stood = prior_approvers(name, st, plan)
            cand = P.approvers(cfg, dict(plan, approvers=stood))
            if by == P.UNKNOWN or not by:
                return P._fail("the terminal's login is not known: %s — an approver is changed by the "
                               "approver that stands (%s)" % (P.config.owner_hint(), ", ".join(cand)))
            if by.lower() not in {c.lower() for c in cand}:
                return P._fail("%s may not change an approver of this playbook: only the approver that stands (%s) does"
                               % (by, ", ".join(cand)))
        new_texts = plan_source.texts(src)
        new_texts["values"] = new_text
        stale = started(name, st, plan, new_plan, plan_store.journal(name), new_texts=new_texts)
        if stale:
            return P._fail(refuse_started(name, stale, ", ".join(sorted(assigned))))
        changes = [(k, old_values.get(k, ""), v) for k, v in assigned.items() if old_values.get(k) != v]
        if not changes:
            print("aipb playbook: %s: unchanged — %s" % (name, ", ".join("%s=%s" % (k, "…" if secret(k) else v)
                                                                       for k, v in assigned.items())))
            return 0
        old_plan = plan if st["current"] else (agreed_plan(name, st) or plan)
        steps = changed_steps(old_plan, new_plan)
        tmp = src["values"] + ".tmp~"  # a suffix the digest of the folder ignores
        try:
            mode = os.stat(src["values"]).st_mode & 0o7777
            fd = os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_EXCL, mode)  # the mode of the target from the start
            try:
                handle = os.fdopen(fd, "w", encoding="utf-8", newline="")
            except BaseException:
                os.close(fd)
                raise
            with handle as f:
                os.fchmod(f.fileno(), mode)  # not cut by the umask
                f.write(new_text)
            os.replace(tmp, src["values"])
        except BaseException:
            if os.path.lexists(tmp):
                os.unlink(tmp)
            raise
        who, _, sid = P.caller()
        plan_store.append(name, {"ev": "set-value", "by": by if by != P.UNKNOWN else who, "sid": sid, "sha": sha,
                                 "changes": [{"name": n, "secret": True} if secret(n) else {"name": n, "old": o, "new": v}
                                             for n, o, v in changes], "steps": steps})
        P._log("%s set-value %s by %s" % (name, ", ".join(n for n, _, _ in changes), by))
    for n, o, v in changes:
        print("aipb playbook: %s: %s" % (name, "%s: changed (the value is not shown)" % n if secret(n)
                                         else "%s: %s → %s" % (n, o or "-", v or "-")))
    print("aipb playbook: %s: steps changed: %s" % (name, ", ".join(str(n) for n in steps) or "none"))
    now = P.load(name)[3]
    if "values" not in (now.get("pending") or []):
        if now.get("pending"):
            print("aipb playbook: %s: the values are as agreed again; the agreement of the %s still asks"
                  % (name, " and the ".join(now["pending"])))
        else:
            print("aipb playbook: %s: the values are as agreed again — nothing to agree" % name)
        return 0
    cand = P.approvers(cfg, dict(plan, approvers=prior_approvers(name, st, plan) or [])) if st["agreed"] else []
    print("aipb playbook: %s: the values are not agreed yet — %s: aipb playbook ask %s (chat unavailable: /playbook agree %s); marks of the "
          "steps that do not use them stay" % (name, ("the approver (%s) agrees" % ", ".join(cand)) if cand
                                                 else "the person agrees", name, name))
    return 0
