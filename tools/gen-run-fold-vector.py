#!/usr/bin/env python3
"""Writes tests/vectors/run-fold.json: runs of a playbook as events and the state the tool's own `plan_store.fold` makes of
them, so that the plugin's Go fold (mattermost-plugin/server/runs.go) is checked against the real one.

Run once, by hand, when the fold changes; the JSON is committed. Both sides run it: tests/test_vectors.py (Python) and
mattermost-plugin/server/runs_test.go (Go).
  python3 tools/gen-run-fold-vector.py
"""
import json
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, os.path.join(HERE, "..", "tests"))
from aipb import plan_format, plan_store  # noqa: E402
from test_vectors import fold_of  # noqa: E402

VEC = os.path.join(HERE, "..", "tests", "vectors")
PLANS = {x["name"]: x["text"] for x in json.load(open(os.path.join(VEC, "plan-parse.json"), encoding="utf-8")) if "text" in x}
TABLE, BLOCKS, BRANCH = PLANS["table"], PLANS["blocks"], PLANS["blocks-if-else-branches"]
A1, A2 = "a1" * 32, "a2" * 32
LOOP = PLANS["blocks-loop-confirm"]
NESTED = """# Playbook: t
Goal: g

```playbook
if outer: `a` exits 0
  who: ops
  then
    if inner: `b` exits 0
      who: ops
      then
        step deep
          who: ops
          ensure 1
          else stop
      otherwise
        step mid
          who: ops
          ensure 2
          else stop
  otherwise
    step shallow
      who: ops
      ensure 3
      else stop

step last
  who: ops
  after: outer
  ensure 4
  else stop
```
"""
FIX2 = """# Playbook: t
Goal: g

| # | Step | Who | After | Done when | If not |
|---|------|-----|-------|-----------|--------|
| 1 | try | ops | | ok | fix 2: again |
"""


H = """# Playbook: t
Goal: g

## Proposal
**Why.** w
**What changes.** c
**What does not change.** n
**Risks.** r
**Rollback.** b

```playbook
"""


def loop_plan(mode="while", max_n=2, else_line="", prepare=False):
    cond = "%s 0100-more: jobs remain\n  who: ops\n  say: Check for jobs\n" % mode
    if prepare:
        cond += "  after: 0050-prepare\n"
    cond += "  max: %d\n" % max_n
    if else_line:
        cond += "  else %s\n" % else_line
    cond += """  body
    step 0200-move
      who: ops
      say: Move a job
      ensure 1
      else stop
"""
    prep = """step 0050-prepare
  who: ops
  say: Prepare
  ensure 0
  else stop

""" if prepare else ""
    rec = """
recovery 0900-back
  who: ops
  say: Undo the loop
  ensure 9
  else stop
""" if else_line == "run 0900-back" else ""
    return H + prep + cond + """
step 0300-after
  who: ops
  say: Finish
  after: 0100-more
  ensure 2
  else stop
""" + rec + "```\n"


LOOP_WHILE = loop_plan("while", 2)
LOOP_DO = loop_plan("do", 2, prepare=True)
LOOP_DO_MAX1 = loop_plan("do", 1, "stop")
LOOP_ROLLBACK = loop_plan("while", 1, "rollback (undo it)")
LOOP_STOP = loop_plan("while", 1, "stop")
LOOP_RUN = loop_plan("while", 1, "run 0900-back")
LOOP_IF = """# Playbook: t
Goal: g

## Proposal
**Why.** w
**What changes.** c
**What does not change.** n
**Risks.** r
**Rollback.** b

```playbook
if 0050-go: ready
  who: ops
  say: Check ready
  then
    while 0100-more: jobs remain
      who: ops
      say: Check for jobs
      max: 2
      body
        step 0200-move
          who: ops
          say: Move a job
          ensure 1
          else stop
  otherwise
    step 0250-nope
      who: ops
      say: Nope
      ensure 3
      else stop

step 0300-after
  who: ops
  say: Finish
  after: 0100-more
  ensure 2
  else stop
```
"""

def ev(kind, step="", **kw):
    """An event as the wire carries it: every field a string, ts a number; "@<step>" in sfp stands for that step's fingerprint."""
    e = {"ev": kind, "step": str(step), "by": "alice", "sha": A1, "ts": 1000.0}
    e.update(kw)
    return e


def case(name, text, events, approve=A1, current=A1, approve_by="alice"):
    return {"name": name, "text": text, "current_sha": current, "approve": approve, "events": events}


def seq(evs):
    out = []
    for i, e in enumerate(evs):
        e = dict(e, seq=i, ts=1000.0 + 10 * i)
        out.append(e)
    return out


CASES = [
    case("nothing-agreed", TABLE, [], approve=None),
    case("agreed-nothing-started", TABLE, []),
    case("marks-without-an-agreement-count-for-nothing", TABLE, seq([ev("start", 1), ev("done", 1, proof="ok")]), approve=None),
    case("running", TABLE, seq([ev("start", 1), ev("done", 1, proof="0 requests"), ev("start", 2, by="bot")])),
    case("first-start-holds-the-step", TABLE, seq([ev("start", 1, by="alice"), ev("start", 1, by="bob")])),
    case("fix-round-then-done", TABLE, seq([ev("start", 1), ev("done", 1, proof="p"), ev("start", 2), ev("fail", 2, why="diff"),
                                           ev("start", 2), ev("done", 2, proof="clean")])),
    case("one-failure-within-the-limit-waits-again", TABLE, seq([ev("start", 1), ev("done", 1, proof="p"), ev("start", 2), ev("fail", 2, why="diff")])),
    case("fix-rounds-over-the-limit-stop", TABLE, seq([ev("start", 1), ev("done", 1, proof="p"), ev("start", 2), ev("fail", 2, why="a"),
                                                        ev("start", 2), ev("fail", 2, why="b")])),
    case("rollback-then-rolled-back-with-no-reason", TABLE, seq([ev("start", 1), ev("done", 1, proof="p"), ev("start", 2), ev("done", 2, proof="p"),
                                                                  ev("start", 3), ev("fail", 3, why="bad"), ev("rolled-back", 3)])),
    case("stop-by-a-person", TABLE, seq([ev("start", 1), ev("stop", 1, why="not now", by="carol")])),
    case("all-done", TABLE, seq([ev("start", 1), ev("done", 1, proof="a"), ev("start", 2), ev("done", 2, proof="b"),
                                 ev("start", 3), ev("done", 3, proof="c")])),
    case("listed-performers-only-the-holder-marks", TABLE, seq([ev("start", 1), ev("done", 1, proof="a"), ev("start", 2), ev("done", 2, proof="b"),
                                                              ev("start", 3, by="x", **{"as": "ops"}), ev("done", 3, proof="by other", by="y", **{"as": "builder"})])),
    case("listed-performers-the-holder-marks", TABLE, seq([ev("start", 1), ev("done", 1, proof="a"), ev("start", 2), ev("done", 2, proof="b"),
                                                          ev("start", 3, by="x", **{"as": "ops"}), ev("done", 3, proof="by holder", by="x", **{"as": "ops"})])),
    case("take-of-a-listed-step-nobody-holds-changes-nothing", TABLE, seq([ev("start", 1), ev("done", 1, proof="a"), ev("start", 2), ev("done", 2, proof="b"),
                                                                       ev("take", 3, by="y", **{"as": "builder"})])),
    case("listed-performers-take-moves-the-holder", TABLE, seq([ev("start", 1), ev("done", 1, proof="a"), ev("start", 2), ev("done", 2, proof="b"),
                                                              ev("start", 3, by="x", **{"as": "ops"}), ev("take", 3, by="y", **{"as": "builder"}),
                                                              ev("done", 3, proof="mine", by="y", **{"as": "builder"})])),
    case("an-edited-plan-keeps-the-marks-of-an-untouched-step", TABLE, seq([
        ev("start", 1, sha=A1, sfp="@1"), ev("done", 1, sha=A1, sfp="@1", proof="kept"),
        ev("start", 2, sha=A1, sfp="stale"), ev("done", 2, sha=A1, sfp="stale", proof="lost")]), approve=A2, current=A2),
    case("the-plan-changed-after-the-agreement", TABLE, seq([ev("start", 1)]), current=A2),
    case("stopped-before-changed", TABLE, seq([ev("start", 1), ev("stop", 1, why="not now", by="carol")]), current=A2),
    case("a-step-the-plan-does-not-have-is-ignored", TABLE, seq([ev("start", 9), ev("done", 9, proof="x"), ev("notified", "2:1000", what="overdue")])),
    case("other-lines-do-not-mark", TABLE, seq([ev("thread", "", root="r"), ev("go", 1), ev("autorun-draft", ""), ev("notified", 1, what="x", how="y")])),
    case("blocks-decide-yes-opens-the-then-branch", BLOCKS, seq([ev("start", "preflight"), ev("done", "preflight", proof="ok"),
                                                                 ev("decide", "carried", value="yes", proof="file exists")])),
    case("blocks-decide-no-skips-the-then-branch", BLOCKS, seq([ev("start", "preflight"), ev("done", "preflight", proof="ok"),
                                                                ev("decide", "carried", value="no", proof="no file"),
                                                                ev("decide", "carried", value="yes", proof="second decision is ignored")])),
    case("blocks-failure-sends-to-the-recovery-step", BLOCKS, seq([ev("start", "preflight"), ev("done", "preflight", proof="ok"),
                                                                    ev("decide", "carried", value="no", proof="n"), ev("start", "switch"),
                                                                    ev("fail", "switch", why="check failed")])),
    case("blocks-recovery-step-is-off-until-sent-to", BLOCKS, seq([ev("start", "preflight")])),
    case("blocks-otherwise-branch", BRANCH, seq([ev("decide", "ok", value="no", proof="red"), ev("start", "n"), ev("fail", "n", why="x")])),
    case("blocks-then-branch-skips-otherwise", BRANCH, seq([ev("decide", "ok", value="yes", proof="green"), ev("start", "y"), ev("done", "y", proof="done")])),
    case("loop-steps-run-one-by-one", LOOP, seq([ev("start", "restart[1]"), ev("done", "restart[1]", proof="r1"), ev("start", "verify[1]"),
                                                  ev("done", "verify[1]", proof="v1"), ev("start", "restart[2]"), ev("fail", "restart[2]", why="x")])),
    case("loop-fix-round-on-one-iteration", LOOP, seq([ev("start", "restart[3]"), ev("done", "restart[3]", proof="r"), ev("start", "verify[3]"),
                                                       ev("fail", "verify[3]", why="a"), ev("fail", "verify[3]", why="b")])),
    case("nested-if-no-skips-the-inner-and-its-bodies", NESTED, seq([ev("decide", "outer", value="no", proof="red")])),
    case("nested-if-yes-then-no", NESTED, seq([ev("decide", "outer", value="yes", proof="green"), ev("decide", "inner", value="no", proof="red")])),
    case("nested-if-yes-then-yes", NESTED, seq([ev("decide", "outer", value="yes", proof="g"), ev("decide", "inner", value="yes", proof="g"),
                                                ev("start", "deep"), ev("done", "deep", proof="d")])),
    case("fix-limit-two-waits-twice-then-stops", FIX2, seq([ev("start", 1), ev("fail", 1, why="a"), ev("start", 1), ev("fail", 1, why="b")])),
    case("fix-limit-two-stops-on-the-third-failure", FIX2, seq([ev("start", 1), ev("fail", 1, why="a"), ev("start", 1), ev("fail", 1, why="b"),
                                                                ev("start", 1), ev("fail", 1, why="c")])),
    case("stop-by-a-non-holder-of-a-listed-step-is-passed-by", TABLE, seq([ev("start", 1), ev("done", 1, proof="a"), ev("start", 2), ev("done", 2, proof="b"),
                                                                          ev("start", 3, by="x", **{"as": "ops"}), ev("stop", 3, by="y", why="no", **{"as": "builder"})])),
    case("stop-by-the-holder-of-a-listed-step", TABLE, seq([ev("start", 1), ev("done", 1, proof="a"), ev("start", 2), ev("done", 2, proof="b"),
                                                           ev("start", 3, by="x", **{"as": "ops"}), ev("stop", 3, by="x", why="no", **{"as": "ops"})])),
    case("a-late-done-counts-like-a-done", TABLE, seq([ev("start", 1), ev("done", 1, proof="built", late=True, client_at=1700000000.5, origin="plugin")])),
    case("adopt-and-late-refused-lines-mark-nothing", TABLE, seq([ev("start", 1, origin="plugin"), ev("adopt", "", origin="plugin"),
                                                                   ev("late-refused", 1, value="done", why="taken", late=True, origin="plugin")])),
    case("wait-takes-a-start-back-and-clears-the-holder", TABLE, seq([
        ev("start", 1), ev("wait", 1, why="host-b is up")])),
    case("start-after-wait-clears-the-wait-reason", TABLE, seq([
        ev("start", 1), ev("wait", 1, why="host-b is up"), ev("start", 1)])),
    case("wait-from-wait-sets-the-new-reason", TABLE, seq([
        ev("wait", 1, why="first"), ev("wait", 1, why="second")])),
    case("listed-performers-wait-of-the-holder-clears-holder", TABLE, seq([
        ev("start", 1), ev("done", 1, proof="a"), ev("start", 2), ev("done", 2, proof="b"),
        ev("start", 3, by="x", **{"as": "ops"}), ev("wait", 3, by="x", why="not yet", **{"as": "ops"}),
        ev("start", 3, by="y", **{"as": "builder"})])),
    case("listed-performers-wait-by-another-is-passed-by", TABLE, seq([
        ev("start", 1), ev("done", 1, proof="a"), ev("start", 2), ev("done", 2, proof="b"),
        ev("start", 3, by="x", **{"as": "ops"}), ev("wait", 3, by="y", why="no", **{"as": "builder"})])),
    case("wait-then-stop", TABLE, seq([ev("wait", 1, why="not yet"), ev("stop", 1, why="gone")])),
    case("take-during-rollback-moves-the-holder", TABLE, seq([ev("start", 1), ev("done", 1, proof="a"), ev("start", 2), ev("done", 2, proof="b"),
                                                              ev("start", 3, by="x", **{"as": "ops"}), ev("fail", 3, by="x", why="bad", **{"as": "ops"}),
                                                              ev("take", 3, by="y", **{"as": "builder"}), ev("rolled-back", 3, by="x", why="x says", **{"as": "ops"}),
                                                              ev("rolled-back", 3, by="y", why="y says", **{"as": "builder"})])),
    case("loop-while-at-its-check", LOOP_WHILE, []),
    case("loop-while-first-pass-then-check", LOOP_WHILE, seq([ev("decide", "0100-more", value="yes", proof="one job"),
                                                              ev("start", "0200-move"), ev("done", "0200-move", proof="moved")])),
    case("loop-while-two-passes-then-no", LOOP_WHILE, seq([
        ev("decide", "0100-more", value="yes", proof="jobs"), ev("start", "0200-move"), ev("done", "0200-move", proof="m1"),
        ev("decide", "0100-more", value="yes", proof="more"), ev("start", "0200-move"), ev("done", "0200-move", proof="m2"),
        ev("decide", "0100-more", value="no", proof="empty")])),
    case("loop-while-exit-on-first-no", LOOP_WHILE, seq([ev("decide", "0100-more", value="no", proof="empty"),
                                                         ev("start", "0300-after"), ev("done", "0300-after", proof="done")])),
    case("loop-while-max-no-else-fuses", LOOP_WHILE, seq([
        ev("decide", "0100-more", value="yes", proof="a"), ev("start", "0200-move"), ev("done", "0200-move", proof="m1"),
        ev("decide", "0100-more", value="yes", proof="b"), ev("start", "0200-move"), ev("done", "0200-move", proof="m2")])),
    case("loop-while-stand-wait-gives-more-passes", LOOP_WHILE, seq([
        ev("decide", "0100-more", value="yes", proof="a"), ev("start", "0200-move"), ev("done", "0200-move", proof="m1"),
        ev("decide", "0100-more", value="yes", proof="b"), ev("start", "0200-move"), ev("done", "0200-move", proof="m2"),
        ev("stand-wait", "0100-more")])),
    case("loop-while-else-rollback", LOOP_ROLLBACK, seq([ev("decide", "0100-more", value="yes", proof="jobs"),
                                                          ev("start", "0200-move"), ev("done", "0200-move", proof="m")])),
    case("loop-while-else-stop", LOOP_STOP, seq([ev("decide", "0100-more", value="yes", proof="jobs"),
                                                  ev("start", "0200-move"), ev("done", "0200-move", proof="m")])),
    case("loop-while-else-run-opens-recovery", LOOP_RUN, seq([ev("decide", "0100-more", value="yes", proof="jobs"),
                                                               ev("start", "0200-move"), ev("done", "0200-move", proof="m")])),
    case("loop-do-body-runs-before-any-yes", LOOP_DO, seq([ev("start", "0050-prepare"), ev("done", "0050-prepare", proof="p"),
                                                            ev("start", "0200-move"), ev("done", "0200-move", proof="m")])),
    case("loop-do-body-then-no-finishes", LOOP_DO, seq([
        ev("start", "0050-prepare"), ev("done", "0050-prepare", proof="p"),
        ev("start", "0200-move"), ev("done", "0200-move", proof="m"), ev("decide", "0100-more", value="no", proof="empty"),
        ev("start", "0300-after"), ev("done", "0300-after", proof="done")])),
    case("loop-do-max-one-fuses", LOOP_DO_MAX1, seq([ev("start", "0050-prepare"), ev("done", "0050-prepare", proof="p"),
                                                      ev("start", "0200-move"), ev("done", "0200-move", proof="m")])),
    case("loop-in-if-branch-skipped", LOOP_IF, seq([ev("decide", "0050-go", value="no", proof="not ready")])),
    case("loop-in-if-branch-then-yes", LOOP_IF, seq([ev("decide", "0050-go", value="yes", proof="ready"),
                                                      ev("decide", "0100-more", value="yes", proof="jobs")])),
    case("loop-reagreed-same-body-continues", LOOP_WHILE, seq([
        ev("decide", "0100-more", value="yes", proof="jobs", sha=A1), ev("start", "0200-move", sha=A1),
        ev("done", "0200-move", proof="m1", sha=A1), ev("decide", "0100-more", value="yes", proof="more", sha=A1)]),
        approve=A2, current=A2),
    case("loop-reagreed-changed-body-waits-again", LOOP_WHILE, seq([
        ev("decide", "0100-more", value="yes", proof="jobs", sha=A2, sfp="@0100-more"),
        ev("start", "0200-move", sha=A1, sfp="stale"), ev("done", "0200-move", proof="old", sha=A1, sfp="stale")]),
        approve=A2, current=A2),
    case("loop-reagreed-changed-body-starts-the-next-pass", LOOP_WHILE, seq([
        ev("decide", "0100-more", value="yes", proof="jobs", sha=A1, sfp="@0100-more"),
        ev("start", "0200-move", sha=A1, sfp="stale"), ev("done", "0200-move", proof="old", sha=A1, sfp="stale"),
        ev("decide", "0100-more", value="yes", proof="more", sha=A1, sfp="@0100-more")]),
        approve=A2, current=A2),
]


def main() -> None:
    out = []
    for c in CASES:
        plan, errors = plan_format.parse(c["text"])
        assert plan is not None, (c["name"], errors)
        fps = {str(s["num"]): plan_store.step_fp(s) for s in plan["steps"]}
        events = []
        for e in c["events"]:
            e = dict(e)
            if e.get("sfp", "").startswith("@"):
                e["sfp"] = fps[e["sfp"][1:]]
            if "sfp" not in e and str(e["step"]) in fps:
                e["sfp"] = fps[str(e["step"])]
            events.append(e)
        c = dict(c, events=events)
        if c["approve"]:
            c["events"] = [dict(ev("approve"), sha=c["approve"], ts=900.0)] + c["events"]  # the agreement stands first
        got = fold_of(plan, c["events"], c["current_sha"])
        out.append({"name": c["name"], "text": c["text"], "current_sha": c["current_sha"], "events": c["events"], "fold": got})
    with open(os.path.join(VEC, "run-fold.json"), "w", encoding="utf-8") as f:
        json.dump(out, f, indent=1, ensure_ascii=False, sort_keys=True)
        f.write("\n")


if __name__ == "__main__":
    main()
