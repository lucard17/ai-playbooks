"""`aipb playbook relocate` — a playbook's files moved: re-point the registration (playbook spec: "A moved plan is found again").

source.json holds references to the concept and values (or the case folder); when the files move, the references are stale and
the playbook cannot be read. `relocate` writes the new references and, in the journal, nothing but a carry-over when the digest
had to change. Two cases, nothing else is accepted:

  same      the files at the new place give the digest the agreement holds: only source.json changes.
  moved     the digest differs ONLY by the path labels of the files (a file's path from its repository's root is in the digest)
            and by the `# concept:` line of values.env that names where the concept is: every byte of every agreed file, the
            line aside, is the agreed one. The agreement is then carried to the new digest by a journal record (the old
            record's person and way, the old and new digest, the old and new paths, who carried it); the marks follow because
            the plan text is the same. A shared playbook's server version is not touched: it needs `share` again.

Anything else that differs is refused with the file named, and nothing is changed.
"""

from __future__ import annotations

import os
import re
import sys
from typing import Dict, List, Optional, Tuple

from . import plan_runs, plan_source, plan_store

USAGE = "usage: aipb playbook relocate <name> (--run <dir> | --concept <file> --values <file>) [--dry-run]"


def _fail(msg: str, code: int = 1) -> int:
    print("aipb playbook: " + msg, file=sys.stderr)
    return code


def _agreement(cfg: dict, name: str):
    """(the last approve record or None, the records, shared?, the server unreachable?) — as `plan.load` reads them, without reading
    the files. A shared playbook's agreement is the server's: when it cannot be asked the playbook looks like a draft, which it is not."""
    from . import plan_share
    recs = plan_runs.visible(name, plan_store.journal(name))
    shared = plan_share.is_shared(name)
    unreachable = False
    if shared:
        recs, info = plan_share.overlay(cfg, name, recs)
        unreachable = set(info) == {"note"}  # the answer of an overlay that could not ask
    agreed = None
    for r in recs:
        if r.get("ev") == "approve":
            agreed = r
    return agreed, recs, shared, unreachable


def _stand(files: Dict[str, dict]) -> Dict[str, Tuple[str, str]]:
    return {k: (v.get("sha") or "", plan_source._was_path(v)) for k, v in files.items() if isinstance(v, dict)}


# the concept line and nothing after it on its line: unlike `plan_source.CONCEPT_LINE`, no blank line after it is swallowed (every other
# byte of the agreed file must be the same)
_LINE = re.compile(r"^#[ \t]*concept:[ \t]*\S+[ \t]*(?:\r(?=\n))?$", re.M)


def _line_free(text: str) -> str:
    """The text of a values file with the path of its `# concept:` line taken out."""
    return _LINE.sub("# concept: <the concept>", text)


def _new_text(new: dict, key: str) -> Optional[str]:
    try:
        with open(new[key], "rb") as f:
            return plan_source.text_of(plan_source.git_bytes(f.read()))
    except (OSError, ValueError):
        return None


def _carry(name: str, recs: List[dict], new: dict, entries: List[dict]):
    """([carry records], [problems]): the last record of each part of the agreement, carried to the new place when what it
    agreed is unchanged but for paths and the concept line."""
    last: Dict[str, dict] = {}
    for r in recs:
        if r.get("ev") == "approve":
            for p in plan_source.PARTS:
                if (r.get("scope") or "all") in ("all", p):
                    last[p] = r
    if not last:
        return [], ["there is no agreement to carry"]
    by_new = {e["key"]: e for e in entries}
    out, problems, seen = [], [], []
    for rec in [last.get(p) for p in plan_source.PARTS if last.get(p)]:
        if any(rec is s for s in seen):
            continue
        seen.append(rec)
        parts = [p for p in plan_source.PARTS if last.get(p) is rec]
        files = rec.get("files")
        recent = plan_source.record_entries(files)
        if recent is None or plan_source.digest_of_entries(recent) != rec.get("sha"):
            problems.append("the agreement of %s has no list of files that makes its digest — it cannot be carried; "
                            "the person agrees again" % (rec.get("t") or "an earlier time"))
            continue
        kept = plan_store.agreed_copy(name, rec["sha"], files)
        was = _stand(files)
        mine = {k for k in was if plan_source.part_of(k) in parts}
        paths, merged, line = {}, dict(files), False
        for k in sorted(mine):
            e = by_new.get(k)
            if e is None:
                problems.append("%s is no longer part of the playbook" % k)
                continue
            sha = e["sha256"] + ("\tx" if e["exec"] else "")
            if sha != was[k][0]:
                text = kept.get(k) if k == "values" else None
                now = _new_text(new, k) if k == "values" else None  # read once; what is carried is what was read
                ok = (k == "values" and text is not None and plan_format_sha(text) == was[k][0]
                      and now is not None and plan_format_sha(now) + ("\tx" if e["exec"] else "") == sha
                      and _line_free(text) == _line_free(now))
                line = ok
                if not ok:
                    problems.append("%s changed%s" % (k, "" if k != "values" else
                                    " beyond its `# concept:` line (or the agreed copy of it is not kept, so that cannot be shown)"))
                    continue
            if e["path"] != was[k][1] and not k.startswith(plan_source.BYTE_KEYS):
                paths[k] = [was[k][1], e["path"]]
            merged[k] = {"path": "" if k.startswith(plan_source.BYTE_KEYS) else e["path"], "sha": sha}
        problems += ["%s is new since the agreement" % k for k in sorted(by_new)
                     if plan_source.part_of(k) in parts and k not in was]
        if problems:
            continue
        digest = plan_source.digest_of_entries(plan_source.record_entries(merged))
        carry = dict((k, v) for k, v in rec.items() if k not in ("t", "ts"))
        carry.update(sha=digest, files=merged)
        if len(parts) < len(plan_source.PARTS):
            carry["scope"] = parts[0]
        carry["carried"] = {"from": rec["sha"], "to": digest, "paths": paths, "concept_line": line}
        out.append(carry)
    return out, problems


def plan_format_sha(text: str) -> str:
    from . import plan_format
    return plan_format.sha(text)


def _verdict(cfg: dict, name: str, new: dict):
    """(kind, carry records, problems): kind is "same" (the digest is the agreed one), "moved" (carry), "draft", "refused", or
    "unreachable" (a shared playbook whose agreement the server could not give)."""
    agreed, recs, shared, unreachable = _agreement(cfg, name)
    if unreachable:
        return "unreachable", [], []
    if not agreed:  # a draft agrees nothing: the plan text it reads now is what is held
        old = plan_source.read_source(plan_store.path(name))
        was = plan_source.build(old, name)[0] if old is not None else None
        if was is None:  # the old place is gone: there is no text to compare, and nothing is agreed — the person reads and agrees
            return "draft-gone", [], []
        if was == plan_source.build(new, name)[0]:
            return "draft", [], []
        return "refused", [], ["the expanded playbook at the new place is not the one the playbook reads now"]
    entries = plan_source.entries_of(new, plan_source.files(new))
    if agreed.get("sha") == plan_source.digest_of_entries(entries):
        return "same", [], []
    if not shared and not plan_store.agreements(recs, plan_source.part_digests(entries))[2]:
        return "same", [], []
    carries, problems = _carry(name, recs, new, entries)
    if not problems and plan_source.build(new, name)[1]:
        problems = list(plan_source.build(new, name)[1])
    return ("moved", carries, []) if not problems else ("refused", [], problems)


def relocate(cfg: dict, name: str, case: str = "", concept: str = "", values: str = "", dry_run: bool = False) -> int:
    if not plan_store.valid(name):
        return _fail("bad playbook name %r — [a-z0-9][a-z0-9-]*" % name, 2)
    plans_dir = plan_store.path(name)
    raw = plan_source.raw_source(plans_dir)
    if raw is None:
        if os.path.isfile(os.path.join(plans_dir, "plan.md")):
            return _fail("playbook %s is not file-sourced: its text is the plan.md the tool keeps, there is no file to re-point" % name)
        return _fail("no playbook %r with a source to re-point" % name)
    is_case = bool(raw.get("case"))
    if is_case and (concept or values) or not is_case and case or not (case or concept or values):
        return _fail("playbook %s is %s — %s" % (name, "a run folder: give --run <dir>" if is_case
                                                 else "a concept + values pair: give --concept <file> --values <file>", USAGE), 2)
    if is_case:
        new, err = plan_source.case_source(case, bool(raw.get("autorun")))
        if not new:
            return _fail(err, 2)
        if not new.get("concept"):
            return _fail("run %s names no concept (values.env needs a '# concept: <path>' line)" % case, 2)
        data = dict(raw, case=new["case"])
    else:
        if values and not concept:
            concept = plan_source.concept_of(values) or ""
        if not (concept and values):
            return _fail("a pair needs both: --concept <file> --values <file>", 2)
        for f in (concept, values):
            if not os.path.isfile(f):
                return _fail("no file %s" % f, 2)
        data = dict(raw, concept=os.path.abspath(concept), values=os.path.abspath(values))
        new = plan_source.with_includes({"concept": data["concept"], "values": data["values"]})
    kind, carries, problems = _verdict(cfg, name, new)
    if kind == "unreachable":
        return _fail("%s is shared: the server holds its agreement and cannot be asked now, so nothing is compared or changed — try again "
                     "when it answers" % name)
    if kind == "refused":
        print("aipb playbook: %sverdict %s: refused — the playbook text or its files changed: agree again (the files at the new "
              "place are not what playbook %s holds; nothing changed):" % ("dry run: " if dry_run else "", name, name),
              file=sys.stderr)
        for p in problems:
            print("  " + p, file=sys.stderr)
        return 1
    root = plan_source.root_setting(cfg)
    changes = [(k, raw.get(k), plan_source._ref(data[k], root)) for k in ("case", "concept", "values") if data.get(k)]
    changes = [c for c in changes if c[1] != c[2]]
    if not changes and kind != "moved":
        print("aipb playbook: %s already points there — nothing to change" % name)
        return 0
    lines = ["  %s: %s → %s" % c for c in changes]
    from . import plan_share
    shared = plan_share.is_shared(name)
    if shared and carries:  # the server holds the agreement of a shared playbook; a local carry would never be read (overlay)
        carries = []
    for c in carries:
        k = c["carried"]
        lines.append("  agreement carried: digest %s → %s%s" % (k["from"][:8], k["to"][:8], "".join(
            "\n    %s: %s → %s" % (key, a, b) for key, (a, b) in sorted(k["paths"].items()))))
    gone_note = ""
    if kind == "draft-gone":
        gone_note = ("\naipb playbook: %s is a draft and its files at the old place are gone, so the text at the new place could not be "
                     "compared with what it read before; nothing was agreed — read it (aipb playbook show %s) before you agree" % (name, name))
    shared_note = ""
    if kind == "moved" and shared:
        shared_note = ("\naipb playbook: %s is shared: the agreement is the server's and nothing was carried — the server still holds the old "
                       "version; run `aipb playbook share %s` and a person must agree the new version again" % (name, name))
    if dry_run:
        print("aipb playbook: dry run: verdict %s: %s — relocate would change (nothing written):\n%s%s" % (
            name, {"moved": "carry the agreement", "same": "same digest", "draft": "same playbook text",
                                                          "draft-gone": "the old files are gone, the text is not compared"}[kind], "\n".join(lines), shared_note))
        return 0
    with plan_store.locked(name):
        texts = plan_source.texts(new) if carries else {}
        moved = carries[-1]["files"] if carries else {}
        scope = carries[-1].get("scope") if carries else None
        changed = sorted(k for k, t in texts.items() if k in moved and (not scope or plan_source.part_of(k) == scope)
                         and moved[k].get("sha") != plan_format_sha(t))
        if changed:  # the files are read once more for the copy kept beside the journal: it must be the text the digest was taken of
            return _fail("%s changed while it was read: nothing was written, run relocate again" % ", ".join(changed))
        plan_source.write_source(plans_dir, data if is_case else data["concept"], "" if is_case else data["values"], cfg)
        if carries:
            from . import plan
            who = plan.caller()
            for c in carries:
                c["carried"]["by"] = who[0] or "terminal"
                plan_store.append(name, c)
            try:
                plan_store.keep_agreed(name, carries[-1]["sha"], texts)
            except OSError:
                pass
    print("aipb playbook: %s re-pointed (%s):\n%s%s%s" % (
        name, "the marks and the agreement are as they were; the journal got a carry-over line" if carries else
        "the journal is untouched", "\n".join(lines), shared_note, gone_note))
    return 0
