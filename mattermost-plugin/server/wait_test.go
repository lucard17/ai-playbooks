package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// A require that does not hold yet leaves the step waiting, not stopped (docs/decisions.md, D49): the actor marks wait, the run
// stays alive and start is repeated when the condition holds.

const waitPlan = `# Playbook: wait for the condition
Goal: the work runs when its condition holds
Approvers: alice

## Proposal
**Why.** The condition is not met at once.
**What changes.** The work is done.
**What does not change.** Nothing else.
**Risks.** None.
**Rollback.** Nothing changed yet.

` + "```playbook" + `
step 0100-first
  who:     alice-builder
  say:     Do the first thing
  require  host-b is up
  do       first
  ensure   first exits 0
  else     stop

step 0200-listed
  who:     alice-builder, alice-ops
  after:   0100-first
  say:     Do the listed thing
  require  the first step is done
  do       listed
  ensure   listed exits 0
  else     stop

step 0300-plain
  who:     alice-builder
  after:   0200-listed
  say:     Do the plain thing
  do       plain
  ensure   plain exits 0
  else     stop

if 0400-ok: ` + "`true`" + ` exits 0
  who:     alice-builder
  after:   0300-plain
  say:     Does the condition hold
  then
    step 0500-y
      who:     alice-builder
      say:     Do the then branch
      ensure   y exits 0
      else     stop
  otherwise
    step 0500-n
      who:     alice-builder
      say:     Do the otherwise branch
      ensure   n exits 0
      else     stop
` + "```" + `
`

func newWaitEnv(t *testing.T) *authEnv {
	a := newAuthEnv(t)
	a.share(waitPlan)
	a.agreePress()
	a.run = "run-wait-1"
	if err := a.p.store.NewPluginRun(a.name, a.run, a.n, "bot-alice", 1000); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestWaitAMarkLeavesTheStepWaitingAndStartResumes(t *testing.T) {
	a := newWaitEnv(t)
	a.must(a.mark("bot-alice", map[string]any{"ev": "start", "step": "0100-first", "sid": "s1"}), 200, "")
	a.must(a.mark("bot-alice", map[string]any{"ev": "wait", "step": "0100-first", "sid": "s2"}), http.StatusBadRequest, "why is required")
	a.must(a.mark("bot-alice", map[string]any{"ev": "wait", "step": "0100-first", "sid": "s2", "why": "require: host-b is not up"}), 200, "")
	evs := a.events()
	last := evs[len(evs)-1]
	if last.Ev != "wait" || last.Step != "0100-first" || last.Why != "require: host-b is not up" || last.By != "alice-builder" {
		t.Fatalf("the wait line: %+v", last)
	}
	d := a.runView()
	steps, _ := d["steps"].([]any)
	s1 := steps[0].(map[string]any)
	if s1["mark"] != "wait" || s1["why"] != "require: host-b is not up" || s1["by"] != "alice-builder" || s1["at"] != last.TS || s1["require"] != "host-b is up" {
		t.Fatalf("the step shows the wait, its reason, who and when, and its require: %v", s1)
	}
	if d["current_step"] != "0100-first" || d["waiting_since"] != last.TS {
		t.Fatalf("the run still waits for the step since its wait mark: %v", d)
	}
	if strip, _ := d["strip"].([]any); len(strip) == 0 || strip[0].(map[string]any)["state"] != "waiting" {
		t.Fatalf("the strip of the waited step stays waiting: %v", d["strip"])
	}
	if tl, _ := d["timeline"].([]any); len(tl) == 0 {
		t.Fatalf("no timeline: %v", d)
	} else if e := tl[len(tl)-1].(map[string]any); e["ev"] != "wait" || e["label"] != "step 0100-first waiting for its condition by alice-builder" ||
		e["text"] != "require: host-b is not up" {
		t.Fatalf("the timeline names the wait and holds its reason: %v", e)
	}
	// the same run goes on with no new agreement: start again and the old reason goes
	a.must(a.mark("bot-alice", map[string]any{"ev": "start", "step": "0100-first", "sid": "s3"}), 200, "")
	d = a.runView()
	s1 = d["steps"].([]any)[0].(map[string]any)
	if s1["mark"] != "run" || asString(s1["why"]) != "" {
		t.Fatalf("a start after wait runs the step and clears the wait reason: %v", s1)
	}
	a.must(a.mark("bot-alice", map[string]any{"ev": "done", "step": "0100-first", "sid": "s3", "proof": "host-b answers"}), 200, "")
	s1 = a.runView()["steps"].([]any)[0].(map[string]any)
	if s1["mark"] != "done" || s1["why"] != "host-b answers" {
		t.Fatalf("done after the wait: %v", s1)
	}
}

func TestWaitRefusalsAndTheListedHolder(t *testing.T) {
	a := newWaitEnv(t)
	m := a.must(a.mark("bot-alice", map[string]any{"ev": "wait", "step": "0300-plain", "sid": "s1", "why": "not yet"}), http.StatusConflict, "nothing to wait for")
	if m["reason"] != "state" {
		t.Fatalf("reason %v", m)
	}
	a.must(a.mark("bot-alice", map[string]any{"ev": "wait", "step": "0400-ok", "sid": "s1", "why": "not yet"}), http.StatusConflict, "condition")
	m = a.must(a.mark("bot-alice", map[string]any{"ev": "wait", "step": "0200-listed", "sid": "s1", "why": "not yet"}), http.StatusConflict, "waits for step 0100-first")
	if m["reason"] != "waits" {
		t.Fatalf("reason %v", m)
	}
	a.must(a.mark("bot-alice", map[string]any{"ev": "wait", "step": "0100-first", "sid": "s1", "why": "not yet", "late": true}), http.StatusBadRequest, "needs the plugin now")
	a.must(a.mark("bot-alice", map[string]any{"ev": "start", "step": "0100-first", "sid": "s1"}), 200, "")
	a.must(a.mark("bot-alice", map[string]any{"ev": "done", "step": "0100-first", "sid": "s1", "proof": "built"}), 200, "")
	a.must(a.mark("bot-alice", map[string]any{"ev": "wait", "step": "0100-first", "sid": "s2", "why": "not yet"}), http.StatusConflict, "is done")
	v := a.mark("bot-alice", map[string]any{"ev": "start", "step": "0200-listed", "sid": "s2"})
	if v.Code != http.StatusOK {
		t.Fatalf("start of the listed step: %d %s", v.Code, v.Body.String())
	}
	m = a.must(a.mark("bot-alice2", map[string]any{"ev": "wait", "step": "0200-listed", "sid": "s3", "why": "not yet"}), http.StatusConflict, "now alice-builder's")
	if m["reason"] != "taken" {
		t.Fatalf("reason %v", m)
	}
	a.must(a.mark("bot-alice", map[string]any{"ev": "wait", "step": "0200-listed", "sid": "s4", "why": "not yet"}), 200, "")
	a.must(a.mark("bot-alice2", map[string]any{"ev": "start", "step": "0200-listed", "sid": "s5"}), 200, "")
	// a person never marks wait
	b := newAuthEnv(t)
	w := b.mark("bot-alice", map[string]any{"ev": "wait", "step": "3", "sid": "s1", "why": "not yet"})
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "a person's") {
		t.Fatalf("a person's step takes no wait: %d %s", w.Code, w.Body.String())
	}
}

func TestWaitFoldClearsTheHolderAndTheReason(t *testing.T) {
	plan, errs := ParsePlan(waitPlan)
	if plan == nil {
		t.Fatalf("%v", errs)
	}
	const sha, sfp = "d", "f"
	approve := RunEvent{Ev: "approve", SHA: sha}
	mk := func(ev, step string, ts float64, why, proof string) RunEvent {
		return RunEvent{Ev: ev, Step: step, By: "alice-builder", SID: "s" + ev, SHA: sha, SFP: sfp, TS: ts, Why: why, Proof: proof}
	}
	f := FoldRun(plan.Steps, []RunEvent{approve, mk("start", "0100-first", 10, "", ""), mk("wait", "0100-first", 20, "require: host-b is up", "")}, sha)
	if f.Marks["0100-first"] != "wait" || f.Why["0100-first"] != "require: host-b is up" || f.Started["0100-first"] != 0 {
		t.Fatalf("wait sets the mark, its reason and clears the start: %+v", f)
	}
	if _, held := f.Holder["0100-first"]; held {
		t.Fatalf("wait clears the holder: %v", f.Holder)
	}
	if m := f.Marked["0100-first"]; m.Ev != "wait" || m.By != "alice-builder" || m.TS != 20 {
		t.Fatalf("the wait is the line that set the mark: %+v", m)
	}
	f = FoldRun(plan.Steps, []RunEvent{approve, mk("start", "0100-first", 10, "", ""), mk("wait", "0100-first", 20, "require: host-b is up", ""),
		mk("start", "0100-first", 30, "", "")}, sha)
	if f.Marks["0100-first"] != "run" || f.Why["0100-first"] != "" || f.Started["0100-first"] != 30 {
		t.Fatalf("a start after wait runs the step and clears its reason: %+v", f)
	}
	if h := f.Holder["0100-first"]; h.By != "alice-builder" {
		t.Fatalf("a start sets the holder again: %+v", h)
	}
	f = FoldRun(plan.Steps, []RunEvent{approve, mk("start", "0100-first", 10, "", ""), mk("done", "0100-first", 40, "", "built")}, sha)
	if f.Marks["0100-first"] != "done" || f.Why["0100-first"] != "built" {
		t.Fatalf("done: %+v", f)
	}
}

func TestTimelineNamesTheWait(t *testing.T) {
	list := timelineOf([]RunEvent{{Seq: 0, Ev: "wait", Step: "0100-first", By: "alice-builder", Why: "require: host-b is up", Origin: OriginPlugin}},
		func(s string) string { return s })
	if len(list) != 1 || list[0].Label != "step 0100-first waiting for its condition by alice-builder" || list[0].Text != "require: host-b is up" {
		t.Fatalf("%+v", list)
	}
}

const waitRollTwo = `# Playbook: wait roll
Goal: the release runs on both tiers
Approvers: alice, carol
%s
## Proposal
**Why.** w
**What changes.** c
**What does not change.** n
**Risks.** r
**Rollback.** b

` + "```playbook" + `
step 0100-pre
  who:     alice-builder
  say:     Roll staging
  require  staging is ready
  within:  1h
%s  do       roll staging
  ensure   ` + "`check`" + ` exits 0
  else     stop

step 0200-prod
  who:     alice-builder
  after:   0100-pre
  say:     Roll prod
  require  staging is rolled
%s  do       roll prod
  ensure   ` + "`check`" + ` exits 0
  else     stop
` + "```" + `
`

func TestWaitAfterStartDropsItsClocksAndWindowEndStandsTheRun(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwoOf(fmt.Sprintf(waitRollTwo, "", window3to5, ""))
	c.at("2026-12-20T04:00:00Z")
	id := c.running()
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0100-pre", "sid": "s1"}); w.code != http.StatusOK {
		t.Fatalf("%d %s", w.code, w.body)
	}
	if !strings.Contains(c.rows(id), "within/0100-pre/0") {
		t.Fatalf("a started step has its within: %s", c.rows(id))
	}
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "wait", "step": "0100-pre", "sid": "s2", "why": "require: staging is not ready"}); w.code != http.StatusOK {
		t.Fatalf("%d %s", w.code, w.body)
	}
	rows := c.rows(id)
	if strings.Contains(rows, "within/0100-pre/0") || strings.Contains(rows, "holder-wait/0100-pre/0") {
		t.Fatalf("the clocks of a started step drop when the start is taken back: %s", rows)
	}
	if !strings.Contains(rows, "ready-wait/0100-pre/1") || !strings.Contains(rows, "window-close/0100-pre/0") {
		t.Fatalf("a waiting step keeps its ready-wait and its window-close: %s", rows)
	}
	if r := c.run(id); r.Phase != PhaseRunning {
		t.Fatalf("waiting keeps the run running: %s", r.Phase)
	}
	c.at("2026-12-20T05:00:00Z")
	c.tick()
	if r := c.run(id); r.Phase != PhaseStood || r.StandCard == "" {
		t.Fatalf("the close of the window stands the run: %+v", r)
	}
}

func TestWaitKeepsTheRunsLockAndTheQueue(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwoOf(fmt.Sprintf(waitRollTwo, "Lock: prod\n", "", ""))
	a := c.asked()
	c.pressGo(a, "carol", "yes")
	b := c.asked()
	c.pressGo(b, "alice", "yes")
	if c.run(a).Phase != PhaseRunning || c.run(b).Phase != PhaseQueued {
		t.Fatalf("a runs and b queues: %s %s", c.run(a).Phase, c.run(b).Phase)
	}
	if w := c.mark(a, "bot-alice", map[string]any{"ev": "start", "step": "0100-pre", "sid": "s1"}); w.code != http.StatusOK {
		t.Fatalf("%d %s", w.code, w.body)
	}
	if w := c.mark(a, "bot-alice", map[string]any{"ev": "wait", "step": "0100-pre", "sid": "s2", "why": "require: staging is not ready"}); w.code != http.StatusOK {
		t.Fatalf("%d %s", w.code, w.body)
	}
	c.tick()
	if c.run(a).Phase != PhaseRunning || c.run(b).Phase != PhaseQueued {
		t.Fatalf("a waiting step keeps the lock and b waits: %s %s", c.run(a).Phase, c.run(b).Phase)
	}
	for _, m := range []map[string]any{
		{"ev": "start", "step": "0100-pre", "sid": "s3"},
		{"ev": "done", "step": "0100-pre", "sid": "s3", "proof": "`check` exits 0"},
		{"ev": "start", "step": "0200-prod", "sid": "s4"},
		{"ev": "done", "step": "0200-prod", "sid": "s4", "proof": "`check` exits 0"},
	} {
		if w := c.mark(a, "bot-alice", m); w.code != http.StatusOK {
			t.Fatalf("%v: %d %s", m["ev"], w.code, w.body)
		}
	}
	if c.run(a).Phase != "finished" {
		t.Fatalf("a is finished: %s", c.run(a).Phase)
	}
	if c.run(b).Phase != PhaseRunning {
		t.Fatalf("the run behind starts when the waiting run ends: %s", c.run(b).Phase)
	}
}
