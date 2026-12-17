"""`aipb playbook relocate` — a playbook's files moved: re-point the registration (playbook spec: "A moved plan is found again").

source.json holds references to the concept and values (or the case folder); when the folder that holds them moves, the
references are stale and the playbook cannot be read. `relocate` writes the new references and nothing else: the journal, the
marks, the agreement and the shared flag stay as they are. It does so only when the files at the new place are what the
agreement holds — the same digest, so the same plan text and the same files — and otherwise says what differs and changes nothing.
"""

from __future__ import annotations

import os
import sys
from typing import List, Optional

from . import plan_runs, plan_source, plan_store

USAGE = "usage: aipb playbook relocate <name> (--case <dir> | --concept <file> --values <file>) [--dry-run]"


def _fail(msg: str, code: int = 1) -> int:
    print("aipb playbook: " + msg, file=sys.stderr)
    return code


def _agreement(cfg: dict, name: str):
    """(the last approve record or None, the records, shared?) — as `plan.load` reads them, without reading the files."""
    from . import plan_share
    recs = plan_runs.visible(name, plan_store.journal(name))
    shared = plan_share.is_shared(name)
    if shared:
        recs, _ = plan_share.overlay(cfg, name, recs)
    agreed = None
    for r in recs:
        if r.get("ev") == "approve":
            agreed = r
    return agreed, recs, shared


def _differs(cfg: dict, name: str, new: dict) -> List[str]:
    """What keeps the files at the new place from being the ones the playbook holds ([] — they are)."""
    agreed, recs, shared = _agreement(cfg, name)
    if agreed:
        shas = plan_source.files(new)
        entries = plan_source.entries_of(new, shas)
        digest = plan_source.digest_of_entries(entries)
        if agreed.get("sha") == digest:
            return []
        if not shared and not plan_store.agreements(recs, plan_source.part_digests(entries))[2]:
            return []
        return plan_source.changed(new, agreed) or ["the digest of the files is not the agreed one"]
    old = plan_source.read_source(plan_store.path(name))  # a draft agrees nothing: the plan text it reads now is what is held
    if old is None:
        return []
    was = plan_source.build(old, name)[0]
    now = plan_source.build(new, name)[0]
    if was is None or was == now:
        return []
    return ["the expanded plan at the new place is not the plan the playbook reads now"]


def relocate(cfg: dict, name: str, case: str = "", concept: str = "", values: str = "", dry_run: bool = False) -> int:
    if not plan_store.valid(name):
        return _fail("bad playbook name %r — [a-z0-9][a-z0-9-]*" % name, 2)
    plans_dir = plan_store.path(name)
    raw = plan_source.raw_source(plans_dir)
    if raw is None:
        if os.path.isfile(os.path.join(plans_dir, "plan.md")):
            return _fail("playbook %s is not file-sourced: its plan is the plan.md the tool keeps, there is no file to re-point" % name)
        return _fail("no playbook %r with a source to re-point" % name)
    is_case = bool(raw.get("case"))
    if is_case and (concept or values) or not is_case and case or not (case or concept or values):
        return _fail("playbook %s is %s — %s" % (name, "a case folder: give --case <dir>" if is_case
                                                 else "a concept + values pair: give --concept <file> --values <file>", USAGE), 2)
    if is_case:
        new, err = plan_source.case_source(case, bool(raw.get("autorun")))
        if not new:
            return _fail(err, 2)
        if not new.get("concept"):
            return _fail("case %s names no concept (values.env needs a '# concept: <path>' line)" % case, 2)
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
    problems = _differs(cfg, name, new)
    if problems:
        print("aipb playbook: refused — the files at the new place are not what playbook %s holds; nothing changed:" % name,
              file=sys.stderr)
        for p in problems:
            print("  " + p, file=sys.stderr)
        return 1
    root = plan_source.root_setting(cfg)
    changes = [(k, raw.get(k), plan_source._ref(data[k], root)) for k in ("case", "concept", "values") if data.get(k)]
    changes = [c for c in changes if c[1] != c[2]]
    if not changes:
        print("aipb playbook: %s already points there — nothing to change" % name)
        return 0
    lines = ["  %s: %s → %s" % c for c in changes]
    if dry_run:
        print("aipb playbook: dry run — relocate %s would change source.json (nothing written):\n%s" % (name, "\n".join(lines)))
        return 0
    with plan_store.locked(name):
        plan_source.write_source(plans_dir, data if is_case else data["concept"], "" if is_case else data["values"], cfg)
    print("aipb playbook: %s re-pointed (the journal, the marks and the agreement are as they were):\n%s" % (name, "\n".join(lines)))
    return 0
