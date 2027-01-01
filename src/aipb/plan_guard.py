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


def _draft_rev(recs: List[dict], step: str) -> dict:
    """The current revision of step `step` from the journal's revision records."""
    cur = None
    for r in recs:
        if not isinstance(r, dict) or r.get("ev") != "revision" or str(r.get("step")) != str(step):
            continue
        rev = r.get("rev")
        if not isinstance(rev, int) or isinstance(rev, bool):
            continue
        if cur is None or rev >= cur["rev"]:
            cur = {"rev": rev, "fp": r.get("fp") or ""}
    return cur or {}


def go_given(plan: dict, recs: List[dict], digest: str, s: dict) -> bool:
    """The person's go for the step (or its loop's group) given after its last start or take — one go, one start. In a
    draft playbook a go counts only for the step's current revision (its rev and fp), like every other mark."""
    group = s.get("group") or ""
    members = {s["num"]} | ({x["num"] for x in plan["steps"] if x.get("group") == group} if group else set())
    draft = (plan or {}).get("mode") == "draft"
    revs = {str(m): _draft_rev(recs, str(m)) for m in members} if draft else {}
    given = False
    for r in recs:
        if r.get("step") not in members or r.get("sha") != digest:
            continue
        if draft:
            cur = revs.get(str(r.get("step"))) or {}
            if not cur or r.get("rev") != cur.get("rev") or (r.get("fp") or "") != cur.get("fp"):
                continue
        if r.get("ev") == "go":
            given = True
        elif r.get("ev") == "take" or (not group and r.get("ev") == "start"):
            given = False
    return given


def state_refusal(st: dict, s: dict, ev: str, as_: str = "", person: bool = False, plan: dict = None) -> str:
    """The part of the table that reads the step's own mark and holder: "state", "taken" or "" — the one the local commands use
    (`plan._guard`) and `refusal` builds on."""
    num, mark = s["num"], st["marks"][s["num"]]
    kind = s.get("kind")
    if mark in ("off", "skip"):
        return "state"
    listed = len(plan_format.performers(s["who"])) > 1
    held = st["holder"].get(num)

    def allowed(*marks: str) -> str:
        if mark in marks:
            return ""
        return "taken" if held and listed and mark in ("run", "rollback") and "wait" in marks else "state"

    def holder() -> str:
        return "taken" if listed and held and mark in ("run", "rollback") and held.get("as") != as_ else ""

    is_cond = kind in ("if", "while")
    if ev == "start":
        return ("state" if is_cond else "") or allowed("wait")
    if ev in ("done", "fail"):
        if person:
            return allowed("wait")
        if mark == "wait":
            if is_cond or s.get("confirm") == "yes":
                return "state"
            return ""
        return allowed("run") or holder()
    if ev == "skip":
        if person or is_cond:
            return "state"
        return allowed("wait", "run", "rollback") or holder()
    if ev == "rolled-back":
        return allowed("rollback") or holder()
    if ev == "stop":
        return allowed("wait", "run", "rollback") or holder()
    if ev == "wait":
        frame_require = bool(((plan or {}).get("frame") or {}).get("require"))
        if is_cond or not ((s.get("require") or "").strip() or frame_require):
            return "state"
        return allowed("wait", "run") or holder()
    if ev == "take":
        return allowed("run", "rollback")
    if ev == "decide":
        if kind not in ("if", "while"):
            return "state"
        if kind == "while":
            info = (st.get("loops") or {}).get(s["num"])
            if not info or info.get("phase") != "check":
                return "state"
        if mark != "wait":
            return "state"
        return ""
    if ev == "go":
        return ("state" if s.get("confirm") != "yes" else "") or allowed("wait")
    return "state"


def refusal(plan: dict, st: dict, recs: List[dict], s: dict, ev: str, as_: str = "", person: bool = False, proof: str = "",
            why: str = "", value: str = "", digest: str = "") -> str:
    num, mark = s["num"], st["marks"][s["num"]]
    if mark in ("off", "skip"):
        return "state"
    listed = len(plan_format.performers(s["who"])) > 1
    held = st["holder"].get(num)

    def waits() -> str:
        if any(st["marks"].get(a) not in ("done", "skip") for a in s["after"]):
            return "waits"
        if plan is not None:
            from . import plan_store
            return "waits" if plan_store.loop_wait(plan, st, s) else ""
        return ""

    def needs(text: str) -> str:
        return "missing" if not (text or "").strip() and not person else ""

    def reason(text: str) -> str:
        return "missing" if not (text or "").strip() else ""

    confirm = s.get("confirm") == "yes"
    if ev == "start":
        return state_refusal(st, s, ev, as_, person, plan) or waits() or ("go" if confirm and not go_given(plan, recs, digest, s) else "")
    if ev == "done":
        return needs(proof) or state_refusal(st, s, ev, as_, person, plan) or (waits() if person or mark == "wait" else "")
    if ev == "fail":
        return reason(why) or state_refusal(st, s, ev, as_, person, plan) or (waits() if person or mark == "wait" else "")
    if ev in ("rolled-back", "stop"):
        return reason(why) or state_refusal(st, s, ev, as_, person, plan)
    if ev == "wait":
        return reason(why) or state_refusal(st, s, ev, as_, person, plan) or waits()
    if ev == "skip":
        return reason(why) or state_refusal(st, s, ev, as_, person, plan) or waits()
    if ev == "take":
        if not (why or "").strip():
            return "missing"
        if not listed:
            return "state"
        return state_refusal(st, s, ev, as_, person, plan) or ("state" if (held or {}).get("as") == as_ else "") or (
            "go" if confirm and mark == "run" and not go_given(plan, recs, digest, s) else "")
    if ev == "decide":
        if s.get("kind") not in ("if", "while"):
            return "state"
        if value not in ("yes", "no"):
            return "missing"
        return needs(proof) or state_refusal(st, s, ev, as_, person, plan) or waits()
    if ev == "go":
        return state_refusal(st, s, ev, as_, person, plan) or ("state" if go_given(plan, recs, digest, s) else "") or waits()
    return "state"
