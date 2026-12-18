package main

import (
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// stripOf reads the strip of every run the list answers, by run id, as "id:state" words.
func stripOf(t *testing.T, e *env, q string) map[string][]string {
	t.Helper()
	w := e.do("GET", "/api/v1/runs?"+q, "bob", nil)
	if w.Code != 200 {
		t.Fatalf("%s: %d %s", q, w.Code, w.Body.String())
	}
	var rows []struct {
		ID    string              `json:"id"`
		Strip []map[string]string `json:"strip"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, r := range rows {
		words := []string{}
		for _, s := range r.Strip {
			if len(s) != 2 {
				t.Fatalf("a segment of the strip carries only an id and a state, no step text or proof: %v", s)
			}
			words = append(words, s["id"]+":"+s["state"])
		}
		out[r.ID] = words
	}
	return out
}

func TestTheListGivesEachRunAStripOfItsSteps(t *testing.T) {
	e := newEnv(t)
	sha := e.seedRunList(t)
	e.send("delivery", "run-strip-aa01", "alice", 1, ev(0, "thread", "", "sha", sha))
	e.send("delivery", "run-strip-bb02", "alice", 1, ev(0, "start", "1", "sha", sha))
	e.send("delivery", "run-strip-cc03", "alice", 1, ev(0, "start", "1", "sha", sha), ev(1, "done", "1", "sha", sha, "proof", "SECRET-PROOF-TEXT"))
	e.send("delivery", "run-strip-dd04", "alice", 1, ev(0, "start", "1", "sha", sha), ev(1, "fail", "1", "sha", sha, "why", "red"))
	e.send("delivery", "run-strip-ee05", "alice", 1, ev(0, "start", "1", "sha", sha), ev(1, "stop", "1", "sha", sha, "why", "not now"))
	e.send("delivery", "run-strip-ff06", "alice", 1, ev(0, "start", "1", "sha", sha), ev(1, "done", "1", "sha", sha, "proof", "a"), ev(2, "start", "2", "sha", sha), ev(3, "done", "2", "sha", sha, "proof", "b"))
	want := map[string][]string{
		"run-strip-aa01": {"1:waiting", "2:pending"},
		"run-strip-bb02": {"1:running", "2:pending"},
		"run-strip-cc03": {"1:done", "2:waiting"},
		"run-strip-dd04": {"1:failed", "2:pending"},
		"run-strip-ee05": {"1:stopped", "2:pending"},
		"run-strip-ff06": {"1:done", "2:done"},
	}
	for _, q := range []string{"", "limit=50", "limit=50&status=all&sort=status", "limit=50&status=active"} {
		got := stripOf(t, e, q)
		for id, w := range want {
			if g, ok := got[id]; ok && !reflect.DeepEqual(g, w) {
				t.Fatalf("list %q: the strip of %s is %v, want %v", q, id, g, w)
			}
		}
		if q == "" && len(got) != len(want) {
			t.Fatalf("the plain list holds %d runs, want %d", len(got), len(want))
		}
	}
	// the list payload has no step text and no proof
	w := e.do("GET", "/api/v1/runs?limit=50", "bob", nil)
	if strings.Contains(w.Body.String(), "SECRET-PROOF-TEXT") {
		t.Fatalf("a proof is in the list payload: %s", w.Body.String())
	}
}

func TestTheStripFollowsTheRunAfterTheListKeptItsFold(t *testing.T) {
	e := newEnv(t)
	sha := e.seedRunList(t)
	e.send("delivery", "run-strip-gg07", "alice", 1, ev(0, "start", "1", "sha", sha))
	if got := stripOf(t, e, "limit=50&status=active")["run-strip-gg07"]; !reflect.DeepEqual(got, []string{"1:running", "2:pending"}) {
		t.Fatalf("%v", got)
	}
	if folds, _ := e.p.store.RunFolds(""); len(folds) == 0 {
		t.Fatal("the list kept no fold, so this test proves nothing")
	}
	e.send("delivery", "run-strip-gg07", "alice", 1, ev(1, "done", "1", "sha", sha, "proof", "ok"))
	if got := stripOf(t, e, "limit=50&status=active")["run-strip-gg07"]; !reflect.DeepEqual(got, []string{"1:done", "2:waiting"}) {
		t.Fatalf("a stale fold gave a stale strip: %v", got)
	}
}

func TestTheStripOfARunThatHasNotBegunHasNothingWaitingNow(t *testing.T) {
	plan, _ := ParsePlan(runPlan)
	d := derive(Run{ID: "run-strip-hh08", Phase: PhaseRequested, Authority: AuthorityPlugin}, plan.Steps, nil, "d", "d")
	if got := stripWords(d.Strip); !reflect.DeepEqual(got, []string{"1:pending", "2:pending"}) {
		t.Fatalf("a run that waits for its go has no step in hand: %v", got)
	}
	d = derive(Run{ID: "run-strip-ii09", Phase: PhaseRunning}, nil, nil, "d", "d")
	if len(d.Strip) != 0 {
		t.Fatalf("a run whose plan cannot be read has no strip: %v", d.Strip)
	}
}

func stripWords(s []StripStep) []string {
	out := []string{}
	for _, x := range s {
		out = append(out, x.ID+":"+x.State)
	}
	return out
}

func TestAStepThatRollsBackIsRunningInTheStrip(t *testing.T) {
	steps := []Step{{"num": "1", "what": "x", "who": "alice", "if_not": map[string]any{"kind": "rollback"}}}
	evs := []RunEvent{{Ev: "start", Step: "1", SHA: "d"}, {Ev: "fail", Step: "1", SHA: "d"}}
	d := derive(Run{ID: "run-strip-jj10"}, steps, evs, "d", "d")
	if got := stripWords(d.Strip); !reflect.DeepEqual(got, []string{"1:running"}) {
		t.Fatalf("%v", got)
	}
}

func TestACancelledRunHasNoStepRunningOrInHand(t *testing.T) {
	plan, _ := ParsePlan(runPlan)
	evs := []RunEvent{{Ev: "start", Step: "1", SHA: "d"}}
	d := derive(Run{ID: "run-strip-kk11", Phase: PhaseCancelled, Authority: AuthorityPlugin}, plan.Steps, evs, "d", "d")
	if got := stripWords(d.Strip); !reflect.DeepEqual(got, []string{"1:stopped", "2:pending"}) {
		t.Fatalf("a cancelled run's strip: %v", got)
	}
	if d.Current != "" {
		t.Fatalf("a cancelled run has no step in hand: %q", d.Current)
	}
}

func TestTheListSaysHowManyRunsEachTabHoldsUnderTheSameFilters(t *testing.T) {
	e := newEnv(t)
	sha := e.seedRunList(t)
	osha := e.digest("other", 1)
	e.send("delivery", "run-cnt-aaaa01", "alice", 1, ev(0, "start", "1", "sha", sha))
	e.send("delivery", "run-cnt-bbbb02", "alice", 1, ev(0, "start", "1", "sha", sha), ev(1, "done", "1", "sha", sha, "proof", "a"), ev(2, "start", "2", "sha", sha), ev(3, "done", "2", "sha", sha, "proof", "b"))
	e.send("delivery", "run-cnt-cccc03", "alice", 1, ev(0, "start", "1", "sha", sha), ev(1, "fail", "1", "sha", sha, "why", "red"))
	e.send("other", "run-cnt-dddd04", "alice", 1, ev(0, "start", "1", "sha", osha))
	counts := func(q string) (map[string]int, int) {
		t.Helper()
		w := e.do("GET", "/api/v1/runs?"+q, "bob", nil)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", q, w.Code, w.Body.String())
		}
		total, _ := strconv.Atoi(w.Header().Get("X-Total-Count"))
		var c map[string]int
		if h := w.Header().Get("X-Run-Counts"); h != "" {
			if err := json.Unmarshal([]byte(h), &c); err != nil {
				t.Fatal(err)
			}
		}
		return c, total
	}
	for _, filter := range []string{"", "&playbook=delivery", "&playbook=other", "&started_by=nobody-here"} {
		c, _ := counts("limit=1&counts=1" + filter)
		if c == nil {
			t.Fatalf("no counts for %q", filter)
		}
		for _, status := range []string{"all", "active", "waiting", "finished"} {
			_, total := counts("limit=1&status=" + status + filter)
			if c[status] != total {
				t.Fatalf("%q: the tab %s says %d, the list of that status holds %d", filter, status, c[status], total)
			}
		}
	}
	// the counts do not depend on the status the page itself asks for
	a, _ := counts("limit=1&counts=1&status=finished&playbook=delivery")
	b, tot := counts("limit=1&counts=1&playbook=delivery")
	if !reflect.DeepEqual(a, b) || a["all"] != 3 || a["finished"] != 2 || tot != 3 {
		t.Fatalf("%v %v %d", a, b, tot)
	}
	// no counts asked, none given
	if c, _ := counts("limit=1"); c != nil {
		t.Fatalf("%v", c)
	}
}
