#!/usr/bin/env python3
"""Writes tests/vectors/mark-guard.json: a run's events, a mark someone asks for, and the word the transition table gives
(see src/aipb/plan_guard.py). The word of each case is written here by hand; the tool checks it against the Python table before
it writes, and both tests run the file — tests/test_vectors.py (Python) and mattermost-plugin/server/authority_test.go (Go).

Run once, by hand, when the table changes; the JSON is committed.
  python3 tools/gen-guard-vector.py
"""
import json
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, os.path.join(HERE, "..", "tests"))
from aipb import plan_format, plan_guard, plan_store  # noqa: E402
from test_vectors import records  # noqa: E402

VEC = os.path.join(HERE, "..", "tests", "vectors")
PLANS = {x["name"]: x["text"] for x in json.load(open(os.path.join(VEC, "plan-parse.json"), encoding="utf-8")) if "text" in x}
TABLE, BRANCH = PLANS["table"], PLANS["blocks-if-else-branches"]
CONFIRM = """# Playbook: t
Goal: g

| # | Step | Who | After | Done when | If not | Confirm |
|---|------|-----|-------|-----------|--------|---------|
| 1 | build | builder | | built | fix 2 | yes |
| 2 | ship | ops | 1 | shipped | stop | |
| 3 | look | alice | 2 | looked | stop | |
"""
PERSON_IF = """# Playbook: t
Goal: g

```playbook
if ok: `t` exits 0
  who: alice
  then
    step y
      who: builder
      ensure 1
      else stop
  otherwise
    step n
      who: builder
      ensure 2
      else stop
```
"""
WAIT = """# Playbook: t
Goal: g

```playbook
step 0100-first
  who: ops
  require host-b is up
  ensure 1
  else stop

step 0200-listed
  who: ops, builder
  after: 0100-first
  require the first step is done
  ensure 2
  else stop

step 0300-norequire
  who: ops
  after: 0200-listed
  ensure 3
  else stop

if 0400-ok: `t` exits 0
  who: ops
  after: 0300-norequire
  then
    step 0500-y
      who: ops
      ensure 5
      else stop
  otherwise
    step 0500-n
      who: ops
      ensure 6
      else stop

recovery 0900-back
  who: ops
  ensure 4
  else stop
```
"""

WHILE_G = """# Playbook: t
Goal: g

```playbook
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

step 0300-after
  who: ops
  say: Finish
  after: 0100-more
  ensure 2
  else stop
```
"""

DO_G = """# Playbook: t
Goal: g

```playbook
step 0050-prepare
  who: ops
  say: Prepare
  ensure 0
  else stop

do 0100-more: jobs remain
  who: ops
  say: Check for jobs
  after: 0050-prepare
  max: 2
  body
    step 0200-move
      who: ops
      say: Move a job
      ensure 1
      else stop

step 0300-after
  who: ops
  say: Finish
  after: 0100-more
  ensure 2
  else stop
```
"""

SHA = "a1" * 32


def e(kind, step="", **kw):
    return dict({"ev": kind, "step": str(step), "by": "alice", "sha": SHA}, **kw)


def seq(evs):
    return [dict(x, seq=i, ts=1000.0 + 10 * i) for i, x in enumerate(evs)]


def req(ev, step, **kw):
    return dict({"ev": ev, "step": str(step), "as": "", "person": False, "proof": "", "why": "", "value": ""}, **kw)


def case(name, text, events, request, reason, cli=None, note=""):
    """`cli`: the word the tool's own command gives when it deliberately differs from the table (and why, in `note`)."""
    c = {"name": name, "text": text, "sha": SHA, "events": [dict(e("approve"), seq=-1, ts=900.0)] + seq(events), "request": request, "reason": reason}
    if cli is not None:
        c.update(cli=cli, note=note)
    return c


ONE_DONE = [e("start", 1), e("done", 1, proof="p")]
HELD = ONE_DONE + [e("start", 2), e("done", 2, proof="p"), e("start", 3, by="x", **{"as": "ops"})]
CASES = [
    case("start-a-waiting-step", TABLE, [], req("start", 1), ""),
    case("start-twice", TABLE, [e("start", 1)], req("start", 1), "state"),
    case("start-before-its-predecessors", TABLE, [], req("start", 2), "waits"),
    case("start-after-its-predecessors", TABLE, ONE_DONE, req("start", 2), ""),
    case("start-a-done-step", TABLE, ONE_DONE, req("start", 1), "state"),
    case("start-a-condition", BRANCH, [], req("start", "ok"), "state"),
    case("start-a-recovery-step", BRANCH, [], req("start", "rec"), "state"),
    case("start-a-skipped-branch", BRANCH, [e("decide", "ok", value="yes", proof="g")], req("start", "n"), "state"),
    case("start-the-taken-branch", BRANCH, [e("decide", "ok", value="yes", proof="g")], req("start", "y"), ""),
    case("start-a-fix-round-again", TABLE, [e("start", 1), e("done", 1, proof="p"), e("start", 2), e("fail", 2, why="x")], req("start", 2), ""),
    case("start-a-confirm-step-without-the-go", CONFIRM, [], req("start", 1), "go"),
    case("start-a-confirm-step-with-the-go", CONFIRM, [e("go", 1)], req("start", 1), ""),
    case("start-a-confirm-step-the-go-was-spent", CONFIRM, [e("go", 1), e("start", 1), e("fail", 1, why="x")], req("start", 1), "go"),
    case("done-a-step-that-runs", TABLE, [e("start", 1)], req("done", 1, proof="ci"), ""),
    case("done-a-waiting-step-is-its-first-mark", TABLE, [], req("done", 1, proof="ci"), ""),
    case("done-the-first-mark-of-a-confirm-step", CONFIRM, [], req("done", 1, proof="ci"), "state"),
    case("done-the-first-mark-of-a-condition", WAIT, [], req("done", "0400-ok", proof="ci"), "state"),
    case("done-the-first-mark-before-its-predecessors", TABLE, [], req("done", 2, proof="ci"), "waits"),
    case("done-with-no-proof", TABLE, [e("start", 1)], req("done", 1), "missing"),
    case("done-with-a-blank-proof", TABLE, [e("start", 1)], req("done", 1, proof="  "), "missing"),
    case("done-by-another-performer-of-a-listed-step", TABLE, HELD, req("done", 3, proof="x", **{"as": "builder"}), "taken"),
    case("done-by-the-holder-of-a-listed-step", TABLE, HELD, req("done", 3, proof="x", **{"as": "ops"}), ""),
    case("done-a-person-step-from-wait", CONFIRM, ONE_DONE[:0] + [e("start", 1), e("done", 1, proof="p"), e("start", 2), e("done", 2, proof="p")],
         req("done", 3, person=True), ""),
    case("done-a-person-step-before-its-predecessors", CONFIRM, [], req("done", 3, person=True), "waits"),
    case("done-a-person-step-twice", CONFIRM, [e("go", 1), e("start", 1), e("done", 1, proof="p"), e("start", 2), e("done", 2, proof="p"), e("done", 3)],
         req("done", 3, person=True), "state",
         cli="", note="a second ok of a person is answered `already done` and writes nothing; at the plugin the same press is the resend of her "
                      "last mark (same key) and is a no-op too — the table is reached only by a press that is not a resend"),
    case("fail-a-step-that-runs", TABLE, [e("start", 1)], req("fail", 1, why="red"), ""),
    case("fail-with-no-reason", TABLE, [e("start", 1)], req("fail", 1), "missing"),
    case("fail-a-waiting-step-is-its-first-mark", TABLE, [], req("fail", 1, why="red"), ""),
    case("fail-the-first-mark-of-a-confirm-step", CONFIRM, [], req("fail", 1, why="red"), "state"),
    case("fail-the-first-mark-of-a-condition", WAIT, [], req("fail", "0400-ok", why="red"), "state"),
    case("fail-the-first-mark-before-its-predecessors", TABLE, [], req("fail", 2, why="red"), "waits"),
    case("fail-a-person-step-is-her-cannot", CONFIRM, [e("go", 1), e("start", 1), e("done", 1, proof="p"), e("start", 2), e("done", 2, proof="p")],
         req("fail", 3, person=True, why="cannot"), ""),
    case("rolled-back-after-a-rollback", TABLE, HELD + [e("fail", 3, by="x", why="bad", **{"as": "ops"})], req("rolled-back", 3, why="undone", **{"as": "ops"}), ""),
    case("rolled-back-a-step-that-runs", TABLE, HELD, req("rolled-back", 3, why="undone", **{"as": "ops"}), "state"),
    case("stop-a-step-that-waits", TABLE, [], req("stop", 1, why="no"), ""),
    case("stop-a-step-that-is-done", TABLE, ONE_DONE, req("stop", 1, why="no"), "state"),
    case("stop-by-a-non-holder-of-a-listed-step", TABLE, HELD, req("stop", 3, why="no", **{"as": "builder"}), "taken"),
    case("stop-with-no-reason", TABLE, [], req("stop", 1), "missing"),
    case("take-a-listed-step-from-its-holder", TABLE, HELD, req("take", 3, why="gone", **{"as": "builder"}), ""),
    case("take-a-step-that-is-yours", TABLE, HELD, req("take", 3, why="gone", **{"as": "ops"}), "state"),
    case("take-a-step-with-one-performer", TABLE, [e("start", 1)], req("take", 1, why="gone"), "state"),
    case("take-a-step-nobody-started", TABLE, ONE_DONE + [e("start", 2), e("done", 2, proof="p")], req("take", 3, why="gone", **{"as": "builder"}), "state"),
    case("take-with-no-reason", TABLE, HELD, req("take", 3, **{"as": "builder"}), "missing"),
    case("decide-a-condition", BRANCH, [], req("decide", "ok", value="yes", proof="green"), ""),
    case("decide-with-another-word", BRANCH, [], req("decide", "ok", value="maybe", proof="green"), "missing"),
    case("decide-with-no-proof", BRANCH, [], req("decide", "ok", value="yes"), "missing"),
    case("decide-a-person-condition-needs-no-proof", PERSON_IF, [], req("decide", "ok", value="no", person=True), ""),
    case("decide-twice", BRANCH, [e("decide", "ok", value="yes", proof="g")], req("decide", "ok", value="no", proof="r"), "state"),
    case("decide-a-step", TABLE, [], req("decide", 1, value="yes", proof="x"), "state"),
    case("go-for-a-confirm-step", CONFIRM, [], req("go", 1, person=True), ""),
    case("go-for-a-step-that-is-not-a-confirm-step", CONFIRM, ONE_DONE[:0] + [e("go", 1), e("start", 1), e("done", 1, proof="p")], req("go", 2, person=True), "state"),
    case("go-given-twice", CONFIRM, [e("go", 1)], req("go", 1, person=True), "state"),
    case("go-after-the-step-started", CONFIRM, [e("go", 1), e("start", 1)], req("go", 1, person=True), "state"),
    case("go-again-for-a-failed-round", CONFIRM, [e("go", 1), e("start", 1), e("fail", 1, why="x")], req("go", 1, person=True), ""),
    case("wait-a-waiting-step-with-a-require", WAIT, [], req("wait", "0100-first", why="host-b is not up yet"), ""),
    case("wait-from-wait-of-a-listed-step-is-any-performer", WAIT, [], req("wait", "0200-listed", why="not yet", **{"as": "builder"}), "waits"),
    case("wait-a-running-step-takes-the-start-back", WAIT, [e("start", "0100-first")], req("wait", "0100-first", why="not yet"), ""),
    case("wait-with-no-reason", WAIT, [], req("wait", "0100-first"), "missing"),
    case("wait-with-a-blank-reason", WAIT, [], req("wait", "0100-first", why="  "), "missing"),
    case("wait-a-step-without-require", WAIT, [], req("wait", "0300-norequire", why="not yet"), "state"),
    case("wait-a-condition", WAIT, [], req("wait", "0400-ok", why="not yet"), "state"),
    case("wait-a-recovery-step", WAIT, [], req("wait", "0900-back", why="not yet"), "state"),
    case("wait-a-step-before-its-predecessors", WAIT, [], req("wait", "0200-listed", why="not yet", **{"as": "builder"}), "waits"),
    case("wait-a-listed-step-from-wait-after-its-predecessor-is-done", WAIT,
         [e("start", "0100-first"), e("done", "0100-first", proof="p")], req("wait", "0200-listed", why="not yet", **{"as": "builder"}), ""),
    case("wait-a-started-listed-step-by-its-holder", WAIT,
         [e("start", "0100-first"), e("done", "0100-first", proof="p"), e("start", "0200-listed", by="x", **{"as": "ops"})],
         req("wait", "0200-listed", why="not yet", **{"as": "ops"}), ""),
    case("wait-a-started-listed-step-by-another-performer", WAIT,
         [e("start", "0100-first"), e("done", "0100-first", proof="p"), e("start", "0200-listed", by="x", **{"as": "ops"})],
         req("wait", "0200-listed", why="not yet", **{"as": "builder"}), "taken"),
    case("wait-a-done-step", WAIT, [e("start", "0100-first"), e("done", "0100-first", proof="p")], req("wait", "0100-first", why="not yet"), "state"),
    case("skip-a-waiting-step", WAIT, [], req("skip", "0100-first", why="the host is already on the pin"), ""),
    case("skip-with-no-reason", WAIT, [], req("skip", "0100-first"), "missing"),
    case("skip-with-a-blank-reason", WAIT, [], req("skip", "0100-first", why="  "), "missing"),
    case("skip-a-running-step-takes-it-back", WAIT, [e("start", "0100-first")], req("skip", "0100-first", why="already on the pin"), ""),
    case("skip-a-step-before-its-predecessors", WAIT, [], req("skip", "0200-listed", why="not needed", **{"as": "builder"}), "waits"),
    case("skip-a-condition", WAIT, [], req("skip", "0400-ok", why="not needed"), "state"),
    case("skip-a-recovery-step", WAIT, [], req("skip", "0900-back", why="not needed"), "state"),
    case("skip-a-done-step", WAIT, [e("start", "0100-first"), e("done", "0100-first", proof="p")], req("skip", "0100-first", why="not needed"), "state"),
    case("skip-by-a-non-holder-of-a-listed-step", WAIT,
         [e("start", "0100-first"), e("done", "0100-first", proof="p"), e("start", "0200-listed", by="x", **{"as": "ops"})],
         req("skip", "0200-listed", why="not needed", **{"as": "builder"}), "taken"),
    case("skip-a-confirm-step-needs-no-go", CONFIRM, [], req("skip", 1, why="not needed"), ""),
    case("skip-a-person-step", CONFIRM, [], req("skip", 3, person=True, why="her answer"), "state"),
    case("decide-a-while-condition-yes", WHILE_G, [], req("decide", "0100-more", value="yes", proof="one job"), ""),
    case("decide-a-while-condition-no", WHILE_G, [], req("decide", "0100-more", value="no", proof="empty"), ""),
    case("decide-a-while-condition-with-another-word", WHILE_G, [], req("decide", "0100-more", value="maybe", proof="x"), "missing"),
    case("decide-a-while-condition-with-no-proof", WHILE_G, [], req("decide", "0100-more", value="yes"), "missing"),
    case("decide-a-while-condition-while-the-body-goes", WHILE_G, [e("decide", "0100-more", value="yes", proof="jobs")],
         req("decide", "0100-more", value="no", proof="empty"), "state"),
    case("decide-a-while-condition-after-it-ended", WHILE_G, [e("decide", "0100-more", value="no", proof="empty")],
         req("decide", "0100-more", value="yes", proof="jobs"), "state"),
    case("start-a-while-condition", WHILE_G, [], req("start", "0100-more"), "state"),
    case("done-a-while-condition", WHILE_G, [], req("done", "0100-more", proof="x"), "state"),
    case("skip-a-while-condition", WHILE_G, [], req("skip", "0100-more", why="no"), "state"),
    case("wait-a-while-condition", WHILE_G, [], req("wait", "0100-more", why="no"), "state"),
    case("start-the-body-at-the-check", WHILE_G, [], req("start", "0200-move"), "waits"),
    case("start-the-body-in-its-pass", WHILE_G, [e("decide", "0100-more", value="yes", proof="jobs")], req("start", "0200-move"), ""),
    case("start-the-body-between-passes", WHILE_G, [e("decide", "0100-more", value="yes", proof="jobs"), e("start", "0200-move"),
                                                     e("done", "0200-move", proof="m")], req("start", "0200-move"), "waits"),
    case("done-the-body-before-a-yes", WHILE_G, [], req("done", "0200-move", proof="m"), "waits"),
    case("start-the-step-after-the-loop-during-a-pass", WHILE_G, [e("decide", "0100-more", value="yes", proof="jobs")],
         req("start", "0300-after"), "waits"),
    case("start-the-step-after-the-loop-when-it-ended", WHILE_G, [e("decide", "0100-more", value="no", proof="empty")],
         req("start", "0300-after"), ""),
    case("decide-a-do-condition-at-the-body", DO_G, [e("start", "0050-prepare"), e("done", "0050-prepare", proof="p")],
         req("decide", "0100-more", value="yes", proof="jobs"), "state"),
    case("start-the-do-body-before-the-condition-is-ready", DO_G, [], req("start", "0200-move"), "waits"),
    case("start-the-do-body-when-the-condition-is-ready", DO_G, [e("start", "0050-prepare"), e("done", "0050-prepare", proof="p")],
         req("start", "0200-move"), ""),
    case("decide-a-do-condition-between-passes", DO_G, [e("start", "0050-prepare"), e("done", "0050-prepare", proof="p"),
                                                         e("start", "0200-move"), e("done", "0200-move", proof="m")],
         req("decide", "0100-more", value="no", proof="empty"), ""),
    case("start-the-do-body-between-passes", DO_G, [e("start", "0050-prepare"), e("done", "0050-prepare", proof="p"),
                                                     e("start", "0200-move"), e("done", "0200-move", proof="m")],
         req("start", "0200-move"), "waits"),
]


def main():
    out = []
    for c in CASES:
        plan, errors = plan_format.parse(c["text"])
        assert plan is not None, (c["name"], errors)
        recs = records(plan, c["events"])
        st = plan_store.fold(plan, recs, c["sha"])
        s = next(x for x in plan["steps"] if str(x["num"]) == c["request"]["step"])
        r = c["request"]
        got = plan_guard.refusal(plan, st, recs, s, r["ev"], r["as"], r["person"], r["proof"], r["why"], r["value"], c["sha"])
        assert got == c["reason"], (c["name"], got, c["reason"])
        out.append(c)
    with open(os.path.join(VEC, "mark-guard.json"), "w", encoding="utf-8") as f:
        json.dump(out, f, indent=1, ensure_ascii=False, sort_keys=True)
        f.write("\n")


if __name__ == "__main__":
    main()
