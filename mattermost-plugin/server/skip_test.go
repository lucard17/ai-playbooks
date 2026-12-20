package main

import (
	"net/http"
	"strings"
	"testing"
)

// D58: an actor marks `skip --why` for a step it does not need, and a short ordinary step is done or failed as its first mark.

const skipPlan = `# Playbook: skip a step
Goal: the work that is not needed is skipped
Approvers: alice, carol

## Proposal
**Why.** The host may already be on the pin.
**What changes.** The work is done or skipped.
**What does not change.** Nothing else.
**Risks.** None.
**Rollback.** Nothing changed yet.

` + "```playbook" + `
step 0100-first
  who:     alice-builder
  say:     Do the first thing
  require  host-b is up
  within:  1h
  do       first
  ensure   first exits 0
  else     stop

step 0200-listed
  who:     alice-builder, alice-ops
  after:   0100-first
  say:     Do the listed thing
  do       listed
  ensure   listed exits 0
  else     stop

step 0300-plain
  who:     alice-builder
  after:   0200-listed
  say:     Do the plain thing
  do       plain
  ensure   plain exits 0
  else     run 0900-back

step 0600-person
  who:     alice
  after:   0300-plain
  say:     A person looks
  ensure   looked at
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

recovery 0900-back
  who:     alice-builder
  say:     Go back
  do       back
  ensure   back exits 0
  else     stop
` + "```" + `
`

const skipClockPlan = `# Playbook: skip roll
Goal: the release runs on both tiers
Approvers: alice, carol

## Proposal
**Why.** A tier may need nothing.
**What changes.** The work is done or skipped.
**What does not change.** Nothing else.
**Risks.** None.
**Rollback.** Nothing changed yet.

` + "```playbook" + `
step 0100-first
  who:     alice-builder
  say:     Roll staging
  within:  1h
  do       roll staging
  ensure   ` + "`check`" + ` exits 0
  else     run 0900-back

step 0200-second
  who:     alice-builder
  after:   0100-first
  say:     Roll prod
  do       roll prod
  ensure   ` + "`check`" + ` exits 0
  else     stop

recovery 0900-back
  who:     alice-builder
  say:     Roll back
  do       roll back
  ensure   ` + "`check`" + ` exits 0
  else     stop
` + "```" + `
`

const skipFoldPlan = `# Playbook: skip folds
Goal: the skipped step counts as done

` + "```playbook" + `
step 0100-first
  who:     alice-builder
  ensure   first exits 0
  else     stop

step 0200-second
  who:     alice-builder
  after:   0100-first
  ensure   second exits 0
  else     stop

recovery 0900-back
  who:     alice-builder
  ensure   back exits 0
  else     stop
` + "```" + `
`

const skipBranchPlan = `# Playbook: branch
Goal: the branch not taken is skipped

` + "```playbook" + `
if ok: ` + "`true`" + ` exits 0
  who:     alice-builder
  then
    step y
      who:     alice-builder
      ensure   y exits 0
      else     stop
  otherwise
    step n
      who:     alice-builder
      ensure   n exits 0
      else     stop
` + "```" + `
`

// newSkipEnv shares text as the playbook of alice, agrees it by a real press and makes a plugin run of it.
func newSkipEnv(t *testing.T, text string) *authEnv {
	t.Helper()
	a := &authEnv{agreeEnv: newAgreeEnv(t), run: "run-skip-1"}
	a.share(text)
	a.agreePress()
	if err := a.p.store.NewPluginRun(a.name, a.run, a.n, "bot-alice", 1000); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestSkipAMarkSkipsTheStepAndTheNextGoesOn(t *testing.T) {
	a := newSkipEnv(t, skipPlan)
	a.must(a.mark("bot-alice", map[string]any{"ev": "skip", "step": "0100-first", "sid": "s1"}), http.StatusBadRequest, "why is required")
	m := a.must(a.mark("bot-alice", map[string]any{"ev": "skip", "step": "0100-first", "sid": "s1", "why": "the host is already on the pin"}), http.StatusOK, "")
	evs := a.events()
	if len(evs) != 1 {
		t.Fatalf("%v", evs)
	}
	last := evs[0]
	if last.Ev != "skip" || last.Step != "0100-first" || last.Why != "the host is already on the pin" || last.By != "alice-builder" {
		t.Fatalf("the skip line: %+v", last)
	}
	fold, _ := m["fold"].(map[string]any)
	if marks, _ := fold["marks"].(map[string]any); marks["0100-first"] != "skip" {
		t.Fatalf("the answer fold holds the skip: %v", m)
	}
	d := a.runView()
	steps, _ := d["steps"].([]any)
	if len(steps) == 0 {
		t.Fatalf("no steps: %v", d)
	}
	s1 := steps[0].(map[string]any)
	if s1["mark"] != "skip" || s1["why"] != "the host is already on the pin" || s1["by"] != "alice-builder" || s1["at"] != last.TS {
		t.Fatalf("the step shows the skip, its reason, who and when: %v", s1)
	}
	if d["current_step"] != "0200-listed" {
		t.Fatalf("the next step is in hand after the skip: %v", d)
	}
	if strip, _ := d["strip"].([]any); len(strip) == 0 || strip[0].(map[string]any)["state"] != "skipped" {
		t.Fatalf("the strip of the skipped step says skipped: %v", d["strip"])
	}
	if tl, _ := d["timeline"].([]any); len(tl) == 0 {
		t.Fatalf("no timeline: %v", d)
	} else if e := tl[len(tl)-1].(map[string]any); e["ev"] != "skip" || e["label"] != "step 0100-first skipped by alice-builder" ||
		e["text"] != "the host is already on the pin" {
		t.Fatalf("the timeline names the skip and holds its reason: %v", e)
	}
}

func TestSkipRefusals(t *testing.T) {
	a := newSkipEnv(t, skipPlan)
	m := a.must(a.mark("bot-alice", map[string]any{"ev": "skip", "step": "0400-ok", "sid": "s1", "why": "not needed"}), http.StatusConflict, "condition")
	if m["reason"] != "state" {
		t.Fatalf("reason %v", m)
	}
	m = a.must(a.mark("bot-alice", map[string]any{"ev": "skip", "step": "0900-back", "sid": "s1", "why": "not needed"}), http.StatusConflict, "is a recovery")
	if m["reason"] != "state" {
		t.Fatalf("reason %v", m)
	}
	m = a.must(a.mark("bot-alice", map[string]any{"ev": "skip", "step": "0200-listed", "sid": "s1", "why": "not needed"}), http.StatusConflict, "waits for step 0100-first")
	if m["reason"] != "waits" {
		t.Fatalf("reason %v", m)
	}
	a.must(a.mark("bot-alice", map[string]any{"ev": "skip", "step": "0100-first", "sid": "s2", "why": "not needed"}), http.StatusOK, "")
	a.must(a.mark("bot-alice", map[string]any{"ev": "start", "step": "0200-listed", "sid": "s3"}), http.StatusOK, "")
	m = a.must(a.mark("bot-alice2", map[string]any{"ev": "skip", "step": "0200-listed", "sid": "s4", "why": "not needed"}), http.StatusConflict, "now alice-builder's")
	if m["reason"] != "taken" {
		t.Fatalf("reason %v", m)
	}
	a.must(a.mark("bot-alice", map[string]any{"ev": "skip", "step": "0200-listed", "sid": "s5", "why": "not needed", "late": true}), http.StatusBadRequest, "needs the plugin now")
	a.must(a.mark("bot-alice", map[string]any{"ev": "done", "step": "0200-listed", "sid": "s6", "proof": "listed"}), http.StatusOK, "")
	m = a.must(a.mark("bot-alice", map[string]any{"ev": "skip", "step": "0200-listed", "sid": "s7", "why": "not needed"}), http.StatusConflict, "is done")
	if m["reason"] != "state" {
		t.Fatalf("reason %v", m)
	}
	w := a.mark("bot-alice", map[string]any{"ev": "skip", "step": "0600-person", "sid": "s8", "why": "not needed"})
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "a person's") {
		t.Fatalf("a person's step takes no skip: %d %s", w.Code, w.Body.String())
	}
}

func TestSkipAConfirmStepNeedsNoGo(t *testing.T) {
	a := newSkipEnv(t, confirmPlan)
	m := a.must(a.mark("bot-alice", map[string]any{"ev": "done", "step": "1", "sid": "s1", "proof": "built"}), http.StatusConflict, "Confirm")
	if m["reason"] != "state" {
		t.Fatalf("reason %v", m)
	}
	m = a.must(a.mark("bot-alice", map[string]any{"ev": "fail", "step": "1", "sid": "s2", "why": "red"}), http.StatusConflict, "Confirm")
	if m["reason"] != "state" {
		t.Fatalf("reason %v", m)
	}
	a.must(a.mark("bot-alice", map[string]any{"ev": "skip", "step": "1", "sid": "s3", "why": "not needed"}), http.StatusOK, "")
	evs := a.events()
	if len(evs) != 1 || evs[0].Ev != "skip" || evs[0].Step != "1" || evs[0].Why != "not needed" {
		t.Fatalf("a Confirm step is skipped with no go: %v", evs)
	}
	if d := a.runView(); d["state"] != "done" {
		t.Fatalf("the run is done after its only step is skipped: %v", d)
	}
}

func TestSkipDoesNotTriggerTheElseRecovery(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwoOf(skipClockPlan)
	c.at("2026-12-20T10:00:00Z")
	id := c.running()
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0100-first", "sid": "s1"}); w.code != http.StatusOK {
		t.Fatalf("%d %s", w.code, w.body)
	}
	if rows := c.rows(id); !strings.Contains(rows, "within/0100-first/0") {
		t.Fatalf("a started step has its within: %s", rows)
	}
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "skip", "step": "0100-first", "sid": "s2", "why": "the host is already on the pin"}); w.code != http.StatusOK {
		t.Fatalf("%d %s", w.code, w.body)
	}
	if rows := c.rows(id); strings.Contains(rows, "0100-first") {
		t.Fatalf("the clocks of a skipped step drop: %s", rows)
	}
	get := func() map[string]any {
		t.Helper()
		w := c.do("GET", "/api/v1/runs/"+id, "alice", nil)
		if w.Code != http.StatusOK {
			t.Fatalf("run: %d %s", w.Code, w.Body.String())
		}
		return decode(c.t, w)
	}
	d := get()
	marks := map[string]string{}
	for _, x := range d["steps"].([]any) {
		st := x.(map[string]any)
		marks[st["num"].(string)] = st["mark"].(string)
	}
	if marks["0900-back"] != "off" || marks["0200-second"] != "wait" || d["current_step"] != "0200-second" {
		t.Fatalf("the recovery stays off and the next step goes on: %v %v", marks, d["current_step"])
	}
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "skip", "step": "0200-second", "sid": "s3", "why": "no prod change"}); w.code != http.StatusOK {
		t.Fatalf("%d %s", w.code, w.body)
	}
	if r := c.run(id); r.Phase != "finished" {
		t.Fatalf("the run is finished when every step is done, skipped or off: %s", r.Phase)
	}
	d = get()
	if d["state"] != "done" || d["status"] != "done" {
		t.Fatalf("the run reads done: %v %v", d["state"], d["status"])
	}
}

func TestSkipFoldSetsTheMarkAndItsReason(t *testing.T) {
	plan, errs := ParsePlan(skipFoldPlan)
	if plan == nil {
		t.Fatalf("%v", errs)
	}
	const sha, sfp = "d", "f"
	approve := RunEvent{Ev: "approve", SHA: sha}
	mk := func(ev, step string, ts float64, why, proof string) RunEvent {
		return RunEvent{Ev: ev, Step: step, By: "alice-builder", SID: "s" + ev, SHA: sha, SFP: sfp, TS: ts, Why: why, Proof: proof}
	}
	f := FoldRun(plan.Steps, []RunEvent{approve, mk("start", "0100-first", 10, "", ""), mk("skip", "0100-first", 20, "the host is already on the pin", "")}, sha)
	if f.Marks["0100-first"] != "skip" || f.Why["0100-first"] != "the host is already on the pin" || f.Started["0100-first"] != 10 {
		t.Fatalf("skip sets the mark and its reason: %+v", f)
	}
	if _, held := f.Holder["0100-first"]; held {
		t.Fatalf("skip clears the holder: %v", f.Holder)
	}
	if m := f.Marked["0100-first"]; m.Ev != "skip" || m.By != "alice-builder" || m.TS != 20 {
		t.Fatalf("the skip is the line that set the mark: %+v", m)
	}
	f = FoldRun(plan.Steps, []RunEvent{approve, mk("skip", "0100-first", 10, "not needed", ""), mk("skip", "0200-second", 20, "not needed", "")}, sha)
	if f.Status != "done" || f.Marks["0100-first"] != "skip" || f.Marks["0200-second"] != "skip" || f.Marks["0900-back"] != "off" {
		t.Fatalf("the run is done when every step is done, skipped or off: %+v", f)
	}
	branch, errs := ParsePlan(skipBranchPlan)
	if branch == nil {
		t.Fatalf("%v", errs)
	}
	decide := RunEvent{Ev: "decide", Step: "ok", By: "alice-builder", SID: "sd", SHA: sha, SFP: sfp, TS: 15, Value: "yes", Proof: "g"}
	f = FoldRun(branch.Steps, []RunEvent{approve, decide}, sha)
	if f.Marks["n"] != "skip" || f.Marks["y"] != "wait" {
		t.Fatalf("the branch not taken by decide is still skipped: %+v", f.Marks)
	}
}
