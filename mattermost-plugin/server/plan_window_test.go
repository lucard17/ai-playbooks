package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// The rule of a window that both sides judge: where `now` is against the not-before and not-after of a step (design.md, Decision 24).
// tests/vectors/window.json "states" are run by the Python tool too (tests/test_plan_clocks.py).

func isoEpoch(t *testing.T, s string) int64 {
	t.Helper()
	at, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return at.Unix()
}

func TestWindowStateVectors(t *testing.T) {
	raw, err := os.ReadFile("../../tests/vectors/window.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		States []struct {
			NotBefore string `json:"not_before"`
			NotAfter  string `json:"not_after"`
			Now       string `json:"now"`
			Ref       string `json:"ref"`
			State     string `json:"state"`
		} `json:"states"`
	}
	if err := json.Unmarshal(raw, &v); err != nil || len(v.States) < 20 {
		t.Fatalf("vectors: %v", err)
	}
	for _, c := range v.States {
		now, ref := isoEpoch(t, c.Now), int64(0)
		if c.Ref != "" {
			ref = isoEpoch(t, c.Ref)
		}
		if got := WindowState(c.NotBefore, c.NotAfter, now, ref); got != c.State {
			t.Errorf("%q .. %q at %s (ref %q): %s, want %s", c.NotBefore, c.NotAfter, c.Now, c.Ref, got, c.State)
		}
	}
}

func TestWindowInstantsOfAStepAreTheOnesTheStateJudges(t *testing.T) {
	now := isoEpoch(t, "2026-12-20T08:10:00Z")
	lo, hi := WindowInstants("03:00 +03:00", "05:00 +03:00", now)
	if lo != isoEpoch(t, "2026-12-20T00:00:00Z") || hi != isoEpoch(t, "2026-12-20T02:00:00Z") {
		t.Fatalf("instants: %d %d", lo, hi)
	}
	if lo, hi := WindowInstants("", "${X}", now); lo != 0 || hi != 0 {
		t.Fatalf("a bound that is not a time has no instant: %d %d", lo, hi)
	}
}

func TestNightHeader(t *testing.T) {
	p, errs := ParsePlan("# Playbook: t\nGoal: g\nNight: go\nNight: never\n| # | Step | Who | After | Done when | If not |\n|--|--|--|--|--|--|\n| 1 | a | alice | | 1 | stop |\n")
	if p == nil || len(errs) != 0 || p.Night != "go" || !p.NightGo() || len(p.HeaderProblems()) != 0 {
		t.Fatalf("night: %+v %v", p, errs)
	}
	plain, _ := ParsePlan("# Playbook: t\nGoal: g\n| # | Step | Who | After | Done when | If not |\n|--|--|--|--|--|--|\n| 1 | a | alice | | 1 | stop |\n")
	if plain.NightGo() {
		t.Fatal("a plan with no Night: header allows no night go")
	}
	bad := &Plan{Night: "sometimes"}
	if got := bad.HeaderProblems(); len(got) != 1 || !strings.HasPrefix(got[0], "Night: 'sometimes'") || !strings.Contains(got[0], "use go") || bad.NightGo() {
		t.Fatalf("problems: %q", got)
	}
}

func TestQuietHours(t *testing.T) {
	zone := "Europe/Moscow" // +03:00 all year
	q := Quiet{From: "22:00", To: "08:00", Zone: zone}
	cases := []struct {
		at     string
		inside bool
		end    string
	}{
		{"2026-12-20T18:59:59Z", false, ""},                    // 21:59 in Moscow
		{"2026-12-20T19:00:00Z", true, "2026-12-21T05:00:00Z"}, // 22:00: the night begins, it ends at 08:00 the next day
		{"2026-12-20T23:00:00Z", true, "2026-12-21T05:00:00Z"}, // 02:00 the next day in Moscow
		{"2026-12-21T04:59:59Z", true, "2026-12-21T05:00:00Z"}, // 07:59
		{"2026-12-21T05:00:00Z", false, ""},                    // 08:00: the morning
	}
	for _, c := range cases {
		inside, end := q.At(isoEpoch(t, c.at))
		if inside != c.inside || (inside && end != isoEpoch(t, c.end)) {
			t.Errorf("%s: inside %v end %d, want %v %s", c.at, inside, end, c.inside, c.end)
		}
	}
	day := Quiet{From: "13:00", To: "14:00", Zone: "UTC"} // a quiet period that does not cross midnight
	if in, end := day.At(isoEpoch(t, "2026-12-20T13:30:00Z")); !in || end != isoEpoch(t, "2026-12-20T14:00:00Z") {
		t.Errorf("same-day period: %v %d", in, end)
	}
	for _, edge := range []struct {
		at     string
		inside bool
	}{{"2026-12-20T12:59:59Z", false}, {"2026-12-20T13:00:00Z", true}, {"2026-12-20T13:59:59Z", true}, {"2026-12-20T14:00:00Z", false}} { // the edges of a same-day period
		if in, _ := day.At(isoEpoch(t, edge.at)); in != edge.inside {
			t.Errorf("same-day period at %s: inside %v, want %v", edge.at, in, edge.inside)
		}
	}
	for _, none := range []Quiet{{}, {From: "22:00"}, {From: "22:00", To: "22:00"}, {From: "x", To: "08:00"}, {From: "22:00", To: "08:00", Zone: "Nowhere/Land"}} {
		if in, _ := none.At(isoEpoch(t, "2026-12-20T23:00:00Z")); in {
			t.Errorf("%+v has no quiet hours", none)
		}
	}
}
