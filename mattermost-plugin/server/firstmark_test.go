package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// D58: done or fail may be the first mark of a short ordinary step, from wait, with the checks of a start; a Confirm step and a
// condition still start with a start (a go is asked at its start).

func TestDoneAsTheFirstMarkOfAShortStep(t *testing.T) {
	a := newSkipEnv(t, skipPlan)
	m := a.must(a.mark("bot-alice", map[string]any{"ev": "done", "step": "0100-first", "sid": "s1", "proof": "`first` exits 0"}), http.StatusOK, "")
	evs := a.events()
	if len(evs) != 1 || evs[0].Ev != "done" || evs[0].Proof != "`first` exits 0" || evs[0].By != "alice-builder" {
		t.Fatalf("the done line, with no start: %+v", evs)
	}
	for _, e := range evs {
		if e.Ev == "start" {
			t.Fatalf("a first mark writes no start line: %+v", evs)
		}
	}
	fold, _ := m["fold"].(map[string]any)
	if marks, _ := fold["marks"].(map[string]any); marks["0100-first"] != "done" {
		t.Fatalf("the answer fold holds the done: %v", m)
	}
	if started, _ := fold["started"].(map[string]any); started["0100-first"] != float64(0) {
		t.Fatalf("a first mark starts nothing: %v", started)
	}
	d := a.runView()
	s1 := d["steps"].([]any)[0].(map[string]any)
	if s1["mark"] != "done" || s1["why"] != "`first` exits 0" || s1["by"] != "alice-builder" || s1["at"] != evs[0].TS {
		t.Fatalf("the step shows the done, its proof, who and when: %v", s1)
	}
	if d["current_step"] != "0200-listed" {
		t.Fatalf("the next step is ready after the done: %v", d)
	}
}

func TestFailAsTheFirstMarkOfAShortStep(t *testing.T) {
	a := newSkipEnv(t, authPlan)
	a.must(a.mark("bot-alice", map[string]any{"ev": "fail", "step": "1", "sid": "s1", "why": "red"}), http.StatusOK, "")
	evs := a.events()
	if len(evs) != 1 || evs[0].Ev != "fail" || evs[0].Why != "red" || evs[0].By != "alice-builder" {
		t.Fatalf("the fail line, with no start: %+v", evs)
	}
	d := a.runView()
	if s1 := d["steps"].([]any)[0].(map[string]any); s1["mark"] != "wait" || s1["why"] != "red" || s1["round"] != float64(1) {
		t.Fatalf("a fix round goes back to wait with its reason: %v", s1)
	}
	if d["status"] != "agreed" {
		t.Fatalf("a fix round leaves the run agreed for its next start: %v", d["status"])
	}
	// an else stop: the first fail mark follows the ordinary path of if_not
	b := newSkipEnv(t, skipPlan)
	b.must(b.mark("bot-alice", map[string]any{"ev": "fail", "step": "0100-first", "sid": "s1", "why": "red"}), http.StatusOK, "")
	if d := b.runView(); d["status"] != "stopped" || d["steps"].([]any)[0].(map[string]any)["mark"] != "stop" {
		t.Fatalf("a fail whose else is stop stops the run: %v", d)
	}
}

func TestFirstMarkRespectsWaitsAndWindow(t *testing.T) {
	a := newSkipEnv(t, skipPlan)
	m := a.must(a.mark("bot-alice", map[string]any{"ev": "done", "step": "0200-listed", "sid": "s1", "proof": "x"}), http.StatusConflict, "waits for step 0100-first")
	if m["reason"] != "waits" {
		t.Fatalf("reason %v", m)
	}
	c := newClkEnv(t)
	c.shareTwoOf(fmt.Sprintf(waitRollTwo, "", window3to5, ""))
	c.at("2026-12-20T02:00:00Z")
	id := c.running()
	w := c.mark(id, "bot-alice", map[string]any{"ev": "done", "step": "0100-pre", "sid": "s1", "proof": "mine"})
	if w.code != http.StatusConflict || !strings.Contains(w.body, "cannot be marked before its window") || !strings.Contains(w.body, "not-before 03:00 UTC") ||
		!strings.Contains(w.body, `"reason":"window"`) {
		t.Fatalf("before its window a first mark is refused: %d %s", w.code, w.body)
	}
	c.at("2026-12-20T08:10:00Z")
	w = c.mark(id, "bot-alice", map[string]any{"ev": "done", "step": "0100-pre", "sid": "s2", "proof": "mine"})
	if w.code != http.StatusConflict || !strings.Contains(w.body, "cannot be marked after its window") || !strings.Contains(w.body, "not-after 05:00 UTC") {
		t.Fatalf("after its window a first mark is refused: %d %s", w.code, w.body)
	}
	c.at("2026-12-20T04:00:00Z")
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0100-pre", "sid": "s3"}); w.code != http.StatusOK {
		t.Fatalf("start in the window: %d %s", w.code, w.body)
	}
	c.at("2026-12-20T08:10:00Z")
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "done", "step": "0100-pre", "sid": "s3", "proof": "done"}); w.code != http.StatusOK {
		t.Fatalf("done after the window of a started step: %d %s", w.code, w.body)
	}
	w2 := c.do("GET", "/api/v1/runs/"+id, "alice", nil)
	d := decode(c.t, w2)
	if d["steps"].([]any)[0].(map[string]any)["mark"] != "done" {
		t.Fatalf("the step is done after its window: %v", d)
	}
}

func TestFirstMarkOfAConfirmStepIsRefused(t *testing.T) {
	a := newSkipEnv(t, confirmPlan)
	m := a.must(a.mark("bot-alice", map[string]any{"ev": "done", "step": "1", "sid": "s1", "proof": "x"}), http.StatusConflict, "Confirm")
	if m["reason"] != "state" {
		t.Fatalf("reason %v", m)
	}
	m = a.must(a.mark("bot-alice", map[string]any{"ev": "fail", "step": "1", "sid": "s2", "why": "x"}), http.StatusConflict, "Confirm")
	if m["reason"] != "state" {
		t.Fatalf("reason %v", m)
	}
}

func TestFirstMarkOfAConditionIsRefused(t *testing.T) {
	a := newSkipEnv(t, skipPlan)
	for _, body := range []map[string]any{
		{"ev": "done", "step": "0400-ok", "sid": "s1", "proof": "true"},
		{"ev": "fail", "step": "0400-ok", "sid": "s2", "why": "no"},
	} {
		m := a.must(a.mark("bot-alice", body), http.StatusConflict, "condition")
		if m["reason"] != "state" {
			t.Fatalf("reason %v", m)
		}
	}
}
