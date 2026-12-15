"""The transition table of a mark: which mark a step may take now, as one pure function.

The plugin's marks route applies the same table (mattermost-plugin/server/authority.go, `guard`); the two are kept equal by
tests/vectors/mark-guard.json, which both run. The answer is a word: "" — the mark may be written, else why not:
  state    the step is not in a state that takes this mark (not started, done already, a recovery, skipped, a condition …)
  waits    a step it waits for is not done
  taken    another performer of a step with several performers holds it
  go       a Confirm step has no go of the person for this start
  missing  the proof, the reason or the answer the mark needs is empty
`person` — the mark is a person's act (her ok, her Cannot, her answer, the go): it rests on the edge's press record, which stands
for its proof."""

from __future__ import annotations

from typing import List

from . import plan_format


def go_given(plan: dict, recs: List[dict], digest: str, s: dict) -> bool:
    """The person's go for the step (or its loop's group) given after its last start or take — one go, one start."""
    group = s.get("group") or ""
    members = {s["num"]} | ({x["num"] for x in plan["steps"] if x.get("group") == group} if group else set())
    given = False
    for r in recs:
        if r.get("step") not in members or r.get("sha") != digest:
            continue
        if r.get("ev") == "go":
            given = True
        elif r.get("ev") == "take" or (not group and r.get("ev") == "start"):
            given = False
    return given


def refusal(plan: dict, st: dict, recs: List[dict], s: dict, ev: str, as_: str = "", person: bool = False, proof: str = "",
            why: str = "", value: str = "", digest: str = "") -> str:
    num, mark = s["num"], st["marks"][s["num"]]
    if mark in ("off", "skip"):
        return "state"
    listed = len(plan_format.performers(s["who"])) > 1
    held = st["holder"].get(num)

    def waits() -> str:
        return "waits" if any(st["marks"].get(a) not in ("done", "skip") for a in s["after"]) else ""

    def holder() -> str:
        return "taken" if listed and held and mark in ("run", "rollback") and held.get("as") != as_ else ""

    def allowed(*marks: str) -> str:
        if mark in marks:
            return ""
        return "taken" if held and listed and mark in ("run", "rollback") and "wait" in marks else "state"

    def needs(text: str) -> str:
        return "missing" if not (text or "").strip() and not person else ""

    confirm = s.get("confirm") == "yes"
    if ev == "start":
        return ("state" if s.get("kind") == "if" else "") or allowed("wait") or waits() or ("go" if confirm and not go_given(plan, recs, digest, s) else "")
    if ev == "done":
        return needs(proof) or ((allowed("wait") or waits()) if person else (allowed("run") or holder()))
    if ev == "fail":
        return ("missing" if not (why or "").strip() else "") or ((allowed("wait") or waits()) if person else (allowed("run") or holder()))
    if ev == "rolled-back":
        return ("missing" if not (why or "").strip() else "") or allowed("rollback") or holder()
    if ev == "stop":
        return ("missing" if not (why or "").strip() else "") or allowed("wait", "run", "rollback") or holder()
    if ev == "take":
        if not (why or "").strip():
            return "missing"
        if not listed:
            return "state"
        return allowed("run", "rollback") or ("state" if (held or {}).get("as") == as_ else "") or (
            "go" if confirm and mark == "run" and not go_given(plan, recs, digest, s) else "")
    if ev == "decide":
        if s.get("kind") != "if":
            return "state"
        if value not in ("yes", "no"):
            return "missing"
        return needs(proof) or ("state" if mark != "wait" else "") or waits()
    if ev == "go":
        return ("state" if not confirm else "") or allowed("wait") or ("state" if go_given(plan, recs, digest, s) else "") or waits()
    return "state"
