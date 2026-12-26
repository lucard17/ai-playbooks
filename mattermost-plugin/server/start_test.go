package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The `start:` block of a concept (Decision 54): the conditions a run may start on its own, and the checks of a role's request.

type startVectors struct {
	Blocks []struct {
		Name  string `json:"name"`
		Text  string `json:"text"`
		Block *struct {
			On     []string `json:"on"`
			For    []any    `json:"for"`
			Within []any    `json:"within"`
			Repeat []any    `json:"repeat"`
		} `json:"block"`
		Errors []string `json:"errors"`
	} `json:"blocks"`
}

func TestStartBlockVectors(t *testing.T) {
	raw, err := os.ReadFile("../../tests/vectors/start-conditions.json")
	if err != nil {
		t.Fatal(err)
	}
	var v startVectors
	if err := json.Unmarshal(raw, &v); err != nil || len(v.Blocks) < 14 {
		t.Fatalf("vectors: %v (%d)", err, len(v.Blocks))
	}
	for _, c := range v.Blocks {
		b, errs := ParseStart(c.Text)
		if c.Block == nil {
			if b != nil || !reflect.DeepEqual(append([]string{}, errs...), append([]string{}, c.Errors...)) {
				t.Errorf("%s: want errors %q, got %v %q", c.Name, c.Errors, b != nil, errs)
			}
			continue
		}
		if b == nil || len(errs) != 0 {
			t.Errorf("%s: no block: %q", c.Name, errs)
			continue
		}
		if !reflect.DeepEqual(b.On, c.Block.On) {
			t.Errorf("%s: on %q want %q", c.Name, b.On, c.Block.On)
		}
		if float64(b.ForSecs) != c.Block.For[0].(float64) || b.ForLabel != c.Block.For[1].(string) {
			t.Errorf("%s: for %d %q want %v", c.Name, b.ForSecs, b.ForLabel, c.Block.For)
		}
		if float64(b.WithinSecs) != c.Block.Within[0].(float64) || b.WithinLabel != c.Block.Within[1].(string) {
			t.Errorf("%s: within %d %q want %v", c.Name, b.WithinSecs, b.WithinLabel, c.Block.Within)
		}
		if float64(b.RepeatSecs) != c.Block.Repeat[0].(float64) || b.RepeatLabel != c.Block.Repeat[1].(string) {
			t.Errorf("%s: repeat %d %q want %v", c.Name, b.RepeatSecs, b.RepeatLabel, c.Block.Repeat)
		}
	}
}

func TestDurText(t *testing.T) {
	for secs, want := range map[int64]string{0: "0s", 60: "1m", 90: "90s", 600: "10m", 3600: "1h", 7200: "2h", 86400: "1d", 172800: "2d"} {
		if got := durText(secs); got != want {
			t.Errorf("durText(%d) = %q, want %q", secs, got, want)
		}
	}
}

func startBlock(repeat string) string {
	return "start:\n  on:     check `db-health` exits non-zero\n  on:     an alert in the database thread\n  for:    5m\n  within: 10m\n  repeat: " + repeat + "\n"
}

// shareStart shares the rollout concept with a valid start: block (repeat as given) and gives the standing agreement.
func (e *trigEnv) shareStart(limit, repeat string) {
	e.t.Helper()
	concept := strings.Replace(fmt.Sprintf(rollConcept, "", ""), "limit:  3 per 1d", "limit:  "+limit, 1)
	concept = strings.Replace(concept, "  limit:  "+limit+"\n", "  limit:  "+limit+"\n"+startBlock(repeat), 1)
	e.shareConceptText(concept, "HOST=host-a\nTAG=v1\n")
	if w := e.giveStanding("alice"); w.Code != http.StatusCreated {
		e.t.Fatalf("standing: %d %s", w.Code, w.Body.String())
	}
}

// startRequest asks for a run with the fields of a start condition (on, since, seen) beside the values.
func (e *trigEnv) startRequest(user string, fields map[string]any, values map[string]string) *httptest.ResponseRecorder {
	body := map[string]any{"thread": e.newThread()}
	if values != nil {
		body["values"] = values
	}
	for k, v := range fields {
		body[k] = v
	}
	return e.do("POST", "/api/v1/playbooks/"+e.name+"/runs", user, body)
}

var okStart = map[string]any{"on": 1, "since": 360, "seen": 60}

func TestStartAValidRequestNamesTheConditionAndIsRecorded(t *testing.T) {
	e := newTrigEnv(t)
	e.shareStart("3 per 1d", "2h")
	w := e.startRequest("bot-alice", okStart, okValues)
	if w.Code != http.StatusCreated {
		t.Fatalf("request: %d %s", w.Code, w.Body.String())
	}
	id := decode(t, w)["run"].(string)
	if r := e.run(id); r.On != 1 || r.Trigger != "autorun" {
		t.Fatalf("the run does not keep the condition and trigger: %+v", r)
	}
	evs, err := e.p.store.RunEvents(id)
	if err != nil || len(evs) == 0 {
		t.Fatalf("events: %v %v", evs, err)
	}
	if why := evs[0].Why; why != "start condition 1: check `db-health` exits non-zero (held 6m, seen 1m ago)" {
		t.Fatalf("the run-requested line says %q", why)
	}
	got := decode(t, e.do("GET", "/api/v1/runs/"+id, "alice", nil))
	if got["on"] != float64(1) {
		t.Fatalf("the run's answer does not name the condition: %v", got["on"])
	}
	tr, _ := got["timeline"].([]any)
	found := false
	for _, x := range tr {
		m, _ := x.(map[string]any)
		label, _ := m["label"].(string)
		if strings.HasPrefix(label, "requested by alice-builder") && m["text"] == evs[0].Why {
			found = true
		}
	}
	if !found {
		t.Fatalf("the timeline does not show the condition as the text of the request: %v", tr)
	}
}

func TestStartAMissingConditionIsRefused400(t *testing.T) {
	e := newTrigEnv(t)
	e.shareStart("3 per 1d", "2h")
	cases := []struct {
		name   string
		fields map[string]any
		want   string
	}{
		{"no on", map[string]any{"since": 360, "seen": 60}, "this playbook starts on its own only on a start: condition — name it with --on <n> (1..2)"},
		{"on zero", map[string]any{"on": 0, "since": 360, "seen": 60}, "start condition 0 is not in the concept's start: block (1..2)"},
		{"on too high", map[string]any{"on": 3, "since": 360, "seen": 60}, "start condition 3 is not in the concept's start: block (1..2)"},
		{"no since", map[string]any{"on": 1, "seen": 60}, "the observation says how long the condition has held: --since <duration>, like 6m"},
		{"no seen", map[string]any{"on": 1, "since": 360}, "the observation says how long ago the condition was seen: --seen <duration>, like 1m"},
		{"since negative", map[string]any{"on": 1, "since": -1, "seen": 60}, "--since must not be negative"},
		{"seen negative", map[string]any{"on": 1, "since": 360, "seen": -1}, "--seen must not be negative"},
	}
	for _, c := range cases {
		w := e.startRequest("bot-alice", c.fields, okValues)
		msg, _ := decode(t, w)["error"].(string)
		if w.Code != http.StatusBadRequest || !strings.Contains(msg, c.want) {
			t.Errorf("%s: %d %s", c.name, w.Code, msg)
		}
	}
	if runs, _ := e.p.store.Runs("roll", 0); len(runs) != 0 {
		t.Fatalf("a refused request made a run: %d", len(runs))
	}
}

func TestStartTooYoungOrTooStaleIsRefused409(t *testing.T) {
	e := newTrigEnv(t)
	e.shareStart("none", "2h")
	w := e.startRequest("bot-alice", map[string]any{"on": 1, "since": 240, "seen": 60}, okValues)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "condition 1 has held 4m: for is 5m — a run starts on it only when it has held that long") {
		t.Fatalf("too young: %d %s", w.Code, w.Body.String())
	}
	w = e.startRequest("bot-alice", map[string]any{"on": 2, "since": 360, "seen": 660}, okValues)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "the condition was observed 11m ago: within is 10m — check it again") {
		t.Fatalf("too stale: %d %s", w.Code, w.Body.String())
	}
	if runs, _ := e.p.store.Runs("roll", 0); len(runs) != 0 {
		t.Fatalf("a refused request made a run: %d", len(runs))
	}
	if w := e.startRequest("bot-alice", map[string]any{"on": 2, "since": 300, "seen": 600}, okValues); w.Code != http.StatusCreated {
		t.Fatalf("at the edge of both: %d %s", w.Code, w.Body.String())
	}
}

func TestStartRepeatHoldsEveryOtherStartOnItsOwn(t *testing.T) {
	e := newTrigEnv(t)
	cur := time.Unix(1_000_000, 0)
	e.p.clock = func() time.Time { return cur }
	e.shareStart("none", "2h")
	first := e.startRequest("bot-alice", okStart, okValues)
	if first.Code != http.StatusCreated {
		t.Fatalf("first: %d %s", first.Code, first.Body.String())
	}
	firstID := decode(t, first)["run"].(string)
	// another condition, another request: no new start on its own inside the repeat window
	w := e.startRequest("bot-alice", map[string]any{"on": 2, "since": 360, "seen": 60}, okValues)
	if w.Code != http.StatusConflict {
		t.Fatalf("second inside the window: %d %s", w.Code, w.Body.String())
	}
	for _, want := range []string{"a run of roll started on its own 0s ago (" + firstID + "): repeat is 2h — the playbook starts no other run on its own until then"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Fatalf("second: want %q in %s", want, w.Body.String())
		}
	}
	if runs, _ := e.p.store.Runs("roll", 0); len(runs) != 1 {
		t.Fatalf("the refused repeat made a run: %d", len(runs))
	}
	// a person's Start is not a start on its own
	if p := e.startRequest("alice", nil, okValues); p.Code != http.StatusCreated {
		t.Fatalf("a person's Start inside the window: %d %s", p.Code, p.Body.String())
	}
	cur = cur.Add(2*time.Hour - time.Second)
	if w := e.startRequest("bot-alice", okStart, okValues); w.Code != http.StatusConflict {
		t.Fatalf("one second before the end: %d %s", w.Code, w.Body.String())
	}
	cur = cur.Add(time.Second)
	if w := e.startRequest("bot-alice", okStart, okValues); w.Code != http.StatusCreated {
		t.Fatalf("after the window: %d %s", w.Code, w.Body.String())
	}
}

func TestStartAPersonsStartNamesNoCondition(t *testing.T) {
	e := newTrigEnv(t)
	e.shareStart("3 per 1d", "2h")
	for _, fields := range []map[string]any{{"on": 1, "since": 360, "seen": 60}, {"on": 1}} {
		w := e.startRequest("alice", fields, okValues)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "a person's Start names no start condition (the start: block is for a run a role starts on its own)") {
			t.Fatalf("person with %v: %d %s", fields, w.Code, w.Body.String())
		}
	}
	if runs, _ := e.p.store.Runs("roll", 0); len(runs) != 0 {
		t.Fatalf("a refused person's Start made a run: %d", len(runs))
	}
	w := e.startRequest("alice", nil, okValues)
	if w.Code != http.StatusCreated || e.run(decode(t, w)["run"].(string)).On != 0 {
		t.Fatalf("a person's Start without a condition: %d %s", w.Code, w.Body.String())
	}
}

func TestStartAConceptWithNoStartBlockTakesNoCondition(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	w := e.startRequest("bot-alice", map[string]any{"on": 1}, okValues)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "this playbook has no start: block: a request names no start condition") {
		t.Fatalf("condition for a concept without start: %d %s", w.Code, w.Body.String())
	}
	if runs, _ := e.p.store.Runs("roll", 0); len(runs) != 0 {
		t.Fatalf("a refused request made a run: %d", len(runs))
	}
	if w := e.startRequest("bot-alice", nil, okValues); w.Code != http.StatusCreated {
		t.Fatalf("a plain autorun request: %d %s", w.Code, w.Body.String())
	}
}

func TestStartNeedsAnAutorunBlock(t *testing.T) {
	e := newTrigEnv(t)
	concept := "# Playbook: roll a release\nGoal: the release runs on the host\nApprovers: alice, carol\n\n" +
		"start:\n  on:     check x exits non-zero\n  for:    5m\n  within: 10m\n  repeat: 2h\n\n" +
		"## Proposal\n**Why.** w\n**What changes.** c\n**What does not change.** n\n**Risks.** r\n**Rollback.** b\n\n" +
		"```playbook\nstep 0100-roll\n  who:     alice-builder\n  say:     Roll the release\n  do       roll the release\n" +
		"  ensure   `check` exits 0\n  else     stop\n```\n"
	e.shareConceptText(concept, "")
	w := e.startRequest("alice", nil, nil)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "start: needs an autorun: block — a run starts on its own only under a standing agreement") {
		t.Fatalf("a person's Start: %d %s", w.Code, w.Body.String())
	}
	if runs, _ := e.p.store.Runs("roll", 0); len(runs) != 0 {
		t.Fatalf("a refused request made a run: %d", len(runs))
	}
	w = e.do("POST", "/api/v1/playbooks/roll/standing/card", "bot-alice", map[string]any{"state": "on", "thread": starterThread})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "start: needs an autorun: block — a run starts on its own only under a standing agreement") {
		t.Fatalf("standing: %d %s", w.Code, w.Body.String())
	}
}

func TestStartTheConceptStartBlockUnreadableIsRefused409(t *testing.T) {
	e := newTrigEnv(t)
	concept := strings.Replace(fmt.Sprintf(rollConcept, "", ""), "limit:  3 per 1d", "limit:  3 per 1d\nstart:\n  on:     check `db-health` exits non-zero\n  within: 10m\n  repeat: 2h", 1)
	e.shareConceptText(concept, "HOST=host-a\nTAG=v1\n")
	w := e.startRequest("alice", nil, okValues)
	want := "the concept's start: block cannot be read here: start: for: is required — how long a condition must hold before a run starts (like 5m)"
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), want) {
		t.Fatalf("request: %d %s", w.Code, w.Body.String())
	}
	w = e.do("POST", "/api/v1/playbooks/roll/standing/card", "bot-alice", map[string]any{"state": "on", "thread": starterThread})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), want) {
		t.Fatalf("standing: %d %s", w.Code, w.Body.String())
	}
}

func TestStandingViewNamesTheStartConditions(t *testing.T) {
	e := newTrigEnv(t)
	e.shareStart("3 per 1d", "2h")
	v := decode(t, e.do("GET", "/api/v1/playbooks/roll/standing", "bob", nil))
	on, _ := v["on"].([]any)
	if len(on) != 2 || on[0] != "check `db-health` exits non-zero" || on[1] != "an alert in the database thread" {
		t.Fatalf("on: %v", v["on"])
	}
	if v["for"] != "5m" || v["within"] != "10m" || v["repeat"] != "2h" {
		t.Fatalf("durations: %v %v %v", v["for"], v["within"], v["repeat"])
	}
	e2 := newTrigEnv(t)
	e2.shareConcept("", "")
	v2 := decode(t, e2.do("GET", "/api/v1/playbooks/roll/standing", "bob", nil))
	if v2["on"] != nil || v2["for"] != nil || v2["within"] != nil || v2["repeat"] != nil {
		t.Fatalf("a concept without start: names no conditions: %v", v2)
	}
}
