package main

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// Slice while-loops: a loop by a condition in the plugin — passes restart the readiness clocks, the max without else puts the run
// to stand with CauseLoop, a press of the card gives more passes or stops the run, and notices name the pass.

const loopRoll = `# Playbook: drain the jobs
Goal: jobs move out in batches
Approvers: alice, carol
Curator: alice-ops

## Proposal
**Why.** jobs pile up.
**What changes.** batches move out.
**What does not change.** nothing.
**Risks.** none.
**Rollback.** stop the run.

` + "```playbook" + `
while 0100-more: ` + "`jobs`" + ` exits 0
  who:     alice-builder
  say:     Check for jobs
  within:  30m
  max:     2
  body
    step 0200-move
      who:     alice-builder
      say:     Move a batch
      do       move
      ensure   ` + "`check`" + ` exits 0
      else     stop

step 0300-done
  who:     alice-builder
  say:     Finish
  after:   0100-more
  ensure   ` + "`done`" + ` exits 0
  else     stop
` + "```" + `
`

func loopDecide(c *clkEnv, id, sid, proof string) *httpResult {
	return c.mark(id, "bot-alice", map[string]any{"ev": "decide", "step": "0100-more", "sid": sid, "value": "yes", "proof": proof})
}

func loopMove(c *clkEnv, id, sid, proof string) []*httpResult {
	return []*httpResult{
		c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0200-move", "sid": sid}),
		c.mark(id, "bot-alice", map[string]any{"ev": "done", "step": "0200-move", "sid": sid, "proof": proof}),
	}
}

func stoodEvents(t *testing.T, c *clkEnv, id string) []RunEvent {
	t.Helper()
	evs, err := c.p.store.RunEvents(id)
	if err != nil {
		t.Fatal(err)
	}
	var out []RunEvent
	for _, e := range evs {
		if e.Ev == "stood" {
			out = append(out, e)
		}
	}
	return out
}

func TestLoopPassesRestartTheActorNoticesAndMaxStandsForAPerson(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwoOf(loopRoll)
	id := c.running()
	c.tick()
	if !strings.Contains(c.lastPost(id), "step 0100-more — @alice-builder: Check for jobs") {
		t.Fatalf("the condition is ready first: %q", c.lastPost(id))
	}
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0200-move", "sid": "early"}); w.code != http.StatusConflict ||
		!strings.Contains(w.body, "waits for the loop 0100-more") {
		t.Fatalf("the body waits at the check: %d %s", w.code, w.body)
	}
	if w := loopDecide(c, id, "d1", "jobs=3"); w.code != http.StatusOK {
		t.Fatalf("decide yes: %d %s", w.code, w.body)
	}
	if !strings.Contains(c.lastPost(id), "step 0200-move — @alice-builder: Move a batch") {
		t.Fatalf("the body step is called at its pass: %q", c.lastPost(id))
	}
	if w := loopDecide(c, id, "d-early", "again"); w.code != http.StatusConflict || !strings.Contains(w.body, "body of the loop goes first") {
		t.Fatalf("a second decide waits for the body: %d %s", w.code, w.body)
	}
	for _, w := range loopMove(c, id, "p1", "moved 1") {
		if w.code != http.StatusOK {
			t.Fatalf("the body step: %d %s", w.code, w.body)
		}
	}
	if !strings.Contains(c.lastPost(id), "step 0100-more — @alice-builder: Check for jobs") {
		t.Fatalf("after a pass the condition is called afresh: %q", c.lastPost(id))
	}
	if w := loopDecide(c, id, "d2", "jobs=2"); w.code != http.StatusOK {
		t.Fatalf("second decide yes: %d %s", w.code, w.body)
	}
	if !strings.Contains(c.lastPost(id), "step 0200-move (iteration 2) — @alice-builder: Move a batch") {
		t.Fatalf("the notice of the second pass names the pass: %q", c.lastPost(id))
	}
	for _, w := range loopMove(c, id, "p2", "moved 2") {
		if w.code != http.StatusOK {
			t.Fatalf("the second pass: %d %s", w.code, w.body)
		}
	}
	r := c.run(id)
	if r.Phase != PhaseStood || r.StandCard == "" || r.StoodAt == 0 {
		t.Fatalf("max without else stands the run: %+v", r)
	}
	st := stoodEvents(t, c, id)
	if len(st) != 1 || st[0].Step != "0100-more" || st[0].Value != CauseLoop ||
		!strings.Contains(st[0].Why, "the loop of step 0100-more — Check for jobs reached max: 2 passes and waits for a person") {
		t.Fatalf("the stand names the loop: %+v", st)
	}
	o := c.cards.orders[r.StandCard]
	if o.TTL != 1800 || len(o.To) != 2 || !strings.Contains(o.Spec["do"].(string), "give loop 0100-more — Check for jobs of run "+id+" more passes") {
		t.Fatalf("the card asks to give the loop more passes: %+v", o)
	}
	if !strings.Contains(o.Spec["why"].(string), "the loop of step 0100-more — Check for jobs reached max: 2 passes") ||
		!strings.Contains(o.Spec["steps"].([]string)[0], "Press ✅ to give it more passes, ❌ to stop the run.") {
		t.Fatalf("the card carries the loop words: %v", o.Spec)
	}
	// ✅ gives max passes again
	c.advance(10 * time.Minute)
	c.pressStand(id, "alice", "yes")
	r = c.run(id)
	if r.Phase != PhaseRunning || r.StandCard != "" || r.StoodAt != 0 || r.StoodTotal != 600 {
		t.Fatalf("the press returns the run to running and counts the stand: %+v", r)
	}
	if !strings.Contains(c.lastPost(id), "step 0100-more — @alice-builder: Check for jobs") {
		t.Fatalf("the condition is ready again after the press: %q", c.lastPost(id))
	}
	evs, _ := c.p.store.RunEvents(id)
	sawWait := false
	for _, e := range evs {
		if e.Ev == "stand-wait" && e.Step == "0100-more" && e.SHA != "" && e.SFP != "" {
			sawWait = true
		}
	}
	if !sawWait {
		t.Fatalf("the press writes stand-wait with the key of the condition")
	}
	// two more passes reach the max again
	for i := 1; i <= 2; i++ {
		if w := loopDecide(c, id, "d-after-"+string(rune('0'+i)), "jobs"); w.code != http.StatusOK {
			t.Fatalf("decide after the press: %d %s", w.code, w.body)
		}
		for _, w := range loopMove(c, id, "p-after-"+string(rune('0'+i)), "moved") {
			if w.code != http.StatusOK {
				t.Fatalf("pass after the press: %d %s", w.code, w.body)
			}
		}
	}
	if r := c.run(id); r.Phase != PhaseStood || r.StandCard == "" {
		t.Fatalf("the loop reaches its max again: %+v", r)
	}
	if n := len(stoodEvents(t, c, id)); n != 2 {
		t.Fatalf("two stands of the loop: %d", n)
	}
	c.pressStand(id, "carol", "no")
	if r := c.run(id); r.Phase != "stopped" {
		t.Fatalf("❌ stops the run: %s", r.Phase)
	}
	evs, _ = c.p.store.RunEvents(id)
	last := evs[len(evs)-1]
	if last.Ev != "stop" || last.Step != "0100-more" || last.By != "carol" {
		t.Fatalf("the stop is written as a mark of the condition: %+v", last)
	}
}

func TestLoopTimelineMarksThePass(t *testing.T) {
	plan, errs := ParsePlan(loopRoll)
	if plan == nil || len(errs) > 0 {
		t.Fatalf("parse: %v %v", plan, errs)
	}

	evs := []RunEvent{
		{Seq: 0, Ev: "decide", Step: "0100-more", Value: "yes", Proof: "jobs"},
		{Seq: 1, Ev: "start", Step: "0200-move"},
		{Seq: 2, Ev: "done", Step: "0200-move", Proof: "m1"},
		{Seq: 3, Ev: "decide", Step: "0100-more", Value: "yes", Proof: "more"},
		{Seq: 4, Ev: "start", Step: "0200-move"},
		{Seq: 5, Ev: "done", Step: "0200-move", Proof: "m2"},
		{Seq: 6, Ev: "stand-wait", Step: "0100-more"},
		{Seq: 7, Ev: "decide", Step: "0100-more", Value: "no", Proof: "empty"},
	}
	got := timelineOf(evs, func(s string) string { return s }, plan.Steps)
	want := []int{1, 1, 1, 2, 2, 2, 0, 0}
	for i, e := range got {
		if e.Iter != want[i] {
			t.Fatalf("entry %d (%s %s): iter %d, want %d", i, e.Ev, e.Step, e.Iter, want[i])
		}
	}
	if len(got) != len(want) {
		t.Fatalf("entries: %d", len(got))
	}
	// a do loop starts in pass 1 before any decision
	doPlan, _ := ParsePlan(`# Playbook: t
Goal: g

` + "```playbook" + `
do 0100-more: ` + "`jobs`" + ` exits 0
  who:     ops
  say:     Check for jobs
  max:     2
  body
    step 0200-move
      who:     ops
      say:     Move a batch
      ensure   ` + "`check`" + ` exits 0
      else     stop
` + "```" + `
`)
	doTL := timelineOf([]RunEvent{{Seq: 0, Ev: "start", Step: "0200-move"}, {Seq: 1, Ev: "done", Step: "0200-move"}, {Seq: 2, Ev: "decide", Step: "0100-more", Value: "yes"}}, func(s string) string { return s }, doPlan.Steps)
	if doTL[0].Iter != 1 || doTL[2].Iter != 2 {
		t.Fatalf("do timeline: %+v", doTL)
	}
}

func TestLoopWithinCountsEachPassFromItsStart(t *testing.T) {
	c := newClkEnv(t)
	text := strings.Replace(loopRoll, "      say:     Move a batch\n", "      say:     Move a batch\n      within:  20m\n", 1)
	c.shareTwoOf(text)
	id := c.running()
	c.tick()
	if w := loopDecide(c, id, "d1", "jobs=3"); w.code != http.StatusOK {
		t.Fatalf("decide: %d %s", w.code, w.body)
	}
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0200-move", "sid": "p1"}); w.code != http.StatusOK {
		t.Fatalf("start first pass: %d %s", w.code, w.body)
	}
	if !strings.Contains(c.rows(id), "within/0200-move/0") {
		t.Fatalf("first pass within row: %s", c.rows(id))
	}
	c.advance(21 * time.Minute)
	c.tick()
	if !contains(c.evs(id), "overdue") {
		t.Fatalf("the first pass is overdue after 20m: %v", c.evs(id))
	}
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "done", "step": "0200-move", "sid": "p1", "proof": "m1"}); w.code != http.StatusOK {
		t.Fatalf("done first pass: %d %s", w.code, w.body)
	}
	if w := loopDecide(c, id, "d2", "jobs=2"); w.code != http.StatusOK {
		t.Fatalf("decide second pass: %d %s", w.code, w.body)
	}
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0200-move", "sid": "p2"}); w.code != http.StatusOK {
		t.Fatalf("start second pass: %d %s", w.code, w.body)
	}
	// 15 minutes after the start of the second pass: not overdue yet (a fresh 20 minutes, not the first pass's clock)
	overdues := func() int {
		n := 0
		for _, e := range c.evs(id) {
			if e == "overdue" {
				n++
			}
		}
		return n
	}
	before := overdues()
	c.advance(15 * time.Minute)
	c.tick()
	if overdues() != before {
		t.Fatalf("the second pass is overdue before its own 20 minutes: %v", c.evs(id))
	}
	c.advance(6 * time.Minute)
	c.tick()
	if overdues() != before+1 {
		t.Fatalf("the second pass is overdue after 20m: %v", c.evs(id))
	}
	named := false // the watchdog (D83) asks at the same tick, so the overdue notice is not the last post: look for it
	for _, p := range c.srv.sent {
		named = named || strings.Contains(p.Message, "past its within") && strings.Contains(p.Message, "(iteration 2)")
	}
	if !named {
		t.Fatalf("the overdue of the second pass names its pass: %q", c.lastPost(id))
	}
}
