"""D58: an actor skips a step it does not need (`aipb playbook skip <name> <n> --why "…"`), and a short ordinary step is done or
failed as its first mark without a start."""

import os
from datetime import datetime

from aipb import plan as cli
from aipb import plan_store as ps
from test_plan import PlanWorld, pb

SKIP_BLOCK = """# Playbook: skip a step
Goal: the work that is not needed is skipped

## Proposal
**Why.** The host may already be on the pin.
**What changes.** The work is done or skipped.
**What does not change.** Nothing else.
**Risks.** None.
**Rollback.** Nothing changed yet.

```playbook
step 0100-first
  who:     builder
  say:     Do the first thing
  do       first
  ensure   `true` exits 0
  else     stop

step 0200-listed
  who:     builder, ai-most
  after:   0100-first
  say:     Do the listed thing
  do       listed
  ensure   `true` exits 0
  else     stop

step 0300-plain
  who:     builder
  after:   0200-listed
  say:     Do the plain thing
  do       plain
  ensure   `true` exits 0
  else     run 0900-back

if 0400-ok: `true` exits 0
  who:     builder
  after:   0300-plain
  say:     Does the condition hold
  then
    step 0500-y
      who:     builder
      say:     Then branch
      do       y
      ensure   `true` exits 0
      else     stop
  otherwise
    step 0500-n
      who:     builder
      say:     Otherwise branch
      do       n
      ensure   `true` exits 0
      else     stop

recovery 0900-back
  who:     builder
  say:     Go back
  do       back
  ensure   `true` exits 0
  else     stop
```
"""

SKIP_TWO = """# Playbook: skip two
Goal: the work is done or skipped

## Proposal
**Why.** The work may not be needed.
**What changes.** The work is done or skipped.
**What does not change.** Nothing else.
**Risks.** None.
**Rollback.** Nothing changed yet.

```playbook
step 0100-first
  who:     builder
  say:     Do the first thing
  do       first
  ensure   `true` exits 0
  else     run 0900-back

step 0200-second
  who:     builder
  after:   0100-first
  say:     Do the second thing
  do       second
  ensure   `true` exits 0
  else     stop

recovery 0900-back
  who:     builder
  say:     Go back
  do       back
  ensure   `true` exits 0
  else     stop
```
"""

CONFIRM_STEP = """# Playbook: confirm
Goal: the switch happens on a go

## Proposal
**Why.** The person picks the minute.
**What changes.** The switch is made.
**What does not change.** Nothing else.
**Risks.** None.
**Rollback.** Nothing changed yet.

```playbook
step 0100-switch confirm
  who:     builder
  say:     Switch
  do       switch
  ensure   `true` exits 0
  else     stop
```
"""

WINDOW_STEP = """# Playbook: window
Goal: the roll happens in its window

## Proposal
**Why.** The roll has a window.
**What changes.** The roll is made.
**What does not change.** Nothing else.
**Risks.** None.
**Rollback.** Nothing changed yet.

```playbook
step 0100-roll
  who:     builder
  say:     Roll it
  not-before: 03:00 UTC
  not-after: 05:00 UTC
  do       roll
  ensure   `true` exits 0
  else     stop
```
"""


def epoch(iso):
    return datetime.fromisoformat(iso.replace("Z", "+00:00")).timestamp()


class Skip(PlanWorld):
    def plan(self, name, text):
        ps.write(name, text)
        ps.append(name, {"ev": "approve", "by": "alice", "via": "terminal", "sha": ps.digest(name, text)})

    def test_skip_a_waiting_step_and_the_next_goes_on(self):
        self.agree()
        self.as_("builder")
        rc, out, err = pb("skip", "delivery", "1", "--why", "the host is already on the pin")
        self.assertEqual((rc, err), (0, ""))
        self.assertIn("step 1 «Mattermost plugin for builder: code and regression» skipped: the host is already on the pin", out)
        st = cli.load("delivery")[3]
        self.assertEqual((st["marks"][1], st["why"][1]), ("skip", "the host is already on the pin"))
        _, out, _ = pb("show", "delivery")
        self.assertIn("the host is already on the pin", out)
        _, plan, _, st = cli.load("delivery")
        self.assertIn(2, [s["num"] for s in cli.ready(plan, st)])
        self.assertEqual([r["ev"] for r in ps.journal("delivery") if r.get("step") == 1], ["skip"])

    def test_skip_from_run_takes_it_back(self):
        self.agree()
        self.as_("builder")
        self.assertEqual(pb("start", "delivery", "1")[0], 0)
        self.assertIn(1, cli.load("delivery")[3]["holder"])
        self.assertEqual(pb("skip", "delivery", "1", "--why", "already on the pin")[0], 0)
        st = cli.load("delivery")[3]
        self.assertEqual(st["marks"][1], "skip")
        self.assertNotIn(1, st["holder"])

    def test_skip_does_not_trigger_the_recovery_and_finishes_the_run(self):
        self.plan("skips", SKIP_TWO)
        self.as_("builder")
        self.assertEqual(pb("skip", "skips", "0100-first", "--why", "the host is already on the pin")[0], 0)
        st = cli.load("skips")[3]
        self.assertEqual((st["marks"]["0100-first"], st["marks"]["0900-back"], st["marks"]["0200-second"]), ("skip", "off", "wait"))
        self.assertEqual(pb("skip", "skips", "0200-second", "--why", "no prod change")[0], 0)
        st = cli.load("skips")[3]
        self.assertEqual((st["status"], st["marks"]["0900-back"]), ("done", "off"))

    def test_skip_refusals(self):
        self.agree()
        self.as_("builder")
        rc, _, err = pb("skip", "delivery", "1")
        self.assertEqual(rc, 2)
        self.assertIn("say why", err)
        self.assertEqual([r for r in ps.journal("delivery") if r.get("ev") == "skip"], [])
        self.as_("ai-most")
        rc, _, err = pb("skip", "delivery", "4", "--why", "not needed")
        self.assertEqual(rc, 1)
        self.assertIn("a person's step", err)
        self.assertEqual(cli.load("delivery")[3]["marks"][4], "wait")
        self.plan("skips", SKIP_BLOCK)
        self.as_("builder")
        rc, _, err = pb("skip", "skips", "0200-listed", "--why", "not needed")
        self.assertEqual(rc, 1)
        self.assertIn("waits for step 0100-first", err)
        rc, _, err = pb("skip", "skips", "0400-ok", "--why", "not needed")
        self.assertEqual(rc, 1)
        self.assertIn("is a condition", err)
        rc, _, err = pb("skip", "skips", "0900-back", "--why", "not needed")
        self.assertEqual(rc, 1)
        self.assertIn("is a recovery", err)
        self.assertEqual(pb("skip", "skips", "0100-first", "--why", "not needed")[0], 0)
        rc, _, err = pb("skip", "skips", "0100-first", "--why", "not needed")
        self.assertEqual(rc, 1)
        self.assertIn("is skipped", err)

    def test_done_and_fail_as_the_first_mark_of_a_short_step(self):
        self.agree()
        self.as_("builder")
        rc, _, err = pb("done", "delivery", "1", "--proof", "CI green on the PR, PR merged")
        self.assertEqual((rc, err), (0, ""))
        st = cli.load("delivery")[3]
        self.assertEqual((st["marks"][1], st["why"][1], st["started"][1]), ("done", "CI green on the PR, PR merged", 0.0))
        self.assertEqual([r["ev"] for r in ps.journal("delivery") if r.get("step") == 1], ["done"])
        _, plan, _, st = cli.load("delivery")
        self.assertIn(2, [s["num"] for s in cli.ready(plan, st)])
        self.as_("ai-most")
        rc, _, err = pb("fail", "delivery", "2", "--why", "red")
        self.assertEqual((rc, err), (0, ""))
        st = cli.load("delivery")[3]
        self.assertEqual((st["marks"][2], st["rounds"][2], st["why"][2]), ("wait", 1, "red"))
        self.assertEqual([r["ev"] for r in ps.journal("delivery") if r.get("step") == 2], ["fail"])

    def test_fail_as_the_first_mark_follows_the_else_run(self):
        self.plan("skips", SKIP_TWO)
        self.as_("builder")
        rc, _, err = pb("fail", "skips", "0100-first", "--why", "check red")
        self.assertEqual((rc, err), (0, ""))
        st = cli.load("skips")[3]
        self.assertEqual((st["marks"]["0100-first"], st["marks"]["0900-back"]), ("stop", "wait"))
        self.assertEqual(st["why"]["0100-first"], "failed → recovery 0900-back: check red")

    def test_first_mark_respects_waits_and_window(self):
        self.plan("skips", SKIP_BLOCK)
        self.as_("builder")
        rc, _, err = pb("done", "skips", "0200-listed", "--proof", "ok")
        self.assertEqual(rc, 1)
        self.assertIn("waits for step 0100-first", err)
        rc, _, err = pb("fail", "skips", "0200-listed", "--why", "red")
        self.assertEqual(rc, 1)
        self.assertIn("waits for step 0100-first", err)
        os.environ["AIPB_NOW"] = str(epoch("2026-12-20T00:00:00Z"))  # the agreement's day: the window is read on that day
        self.plan("clock", WINDOW_STEP)
        os.environ["AIPB_NOW"] = str(epoch("2026-12-20T02:00:00Z"))
        rc, _, err = pb("done", "clock", "0100-roll", "--proof", "rolled")
        self.assertEqual(rc, 1)
        self.assertIn("cannot be marked before its window", err)
        self.assertIn("not-before 03:00 UTC", err)
        os.environ["AIPB_NOW"] = str(epoch("2026-12-20T08:10:00Z"))
        rc, _, err = pb("fail", "clock", "0100-roll", "--why", "red")
        self.assertEqual(rc, 1)
        self.assertIn("cannot be marked after its window", err)
        self.assertIn("not-after 05:00 UTC", err)
        os.environ["AIPB_NOW"] = str(epoch("2026-12-20T04:00:00Z"))
        self.assertEqual(pb("start", "clock", "0100-roll")[0], 0)
        os.environ["AIPB_NOW"] = str(epoch("2026-12-20T08:10:00Z"))
        self.assertEqual(pb("done", "clock", "0100-roll", "--proof", "rolled")[0], 0)
        self.assertEqual(cli.load("clock")[3]["marks"]["0100-roll"], "done")

    def test_first_mark_of_a_confirm_step_is_refused_and_skip_needs_no_go(self):
        self.plan("conf", CONFIRM_STEP)
        self.as_("builder")
        for argv in (["done", "conf", "0100-switch", "--proof", "x"], ["fail", "conf", "0100-switch", "--why", "x"]):
            rc, _, err = pb(*argv)
            self.assertEqual(rc, 1)
            self.assertIn("is a Confirm step", err)
            self.assertIn("go is asked at its start", err)
        self.assertEqual(cli.load("conf")[3]["marks"]["0100-switch"], "wait")
        rc, _, err = pb("skip", "conf", "0100-switch", "--why", "not needed")
        self.assertEqual((rc, err), (0, ""))
        st = cli.load("conf")[3]
        self.assertEqual(st["marks"]["0100-switch"], "skip")
        self.assertEqual([r["ev"] for r in ps.journal("conf") if r.get("step") == "0100-switch"], ["skip"])

    def test_first_mark_of_a_condition_is_refused(self):
        self.plan("skips", SKIP_BLOCK)
        self.as_("builder")
        for argv in (["done", "skips", "0400-ok", "--proof", "true"], ["fail", "skips", "0400-ok", "--why", "no"]):
            rc, _, err = pb(*argv)
            self.assertEqual(rc, 1)
            self.assertIn("is a condition", err)
        self.assertEqual([r for r in ps.journal("skips") if r.get("ev") in ("done", "fail")], [])
