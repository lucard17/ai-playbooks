package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Stale runs are a view and a batch of them is cancelled on one card (Decision 75).

const secDay = int64(86400)

func idsOf(rows []Run) []string {
	out := []string{}
	for _, r := range rows {
		out = append(out, r.ID)
	}
	return out
}

func TestParseStaleAfterTakesWholeHoursOrDaysFromOneHourToNinetyDays(t *testing.T) {
	for in, want := range map[string]int64{"7d": 7 * secDay, "1h": 3600, "36h": 36 * 3600, "90d": 90 * secDay, " 3d ": 3 * secDay, "2160h": 90 * secDay} {
		if got, ok := parseStaleAfter(in); !ok || got != want {
			t.Errorf("%q: %d %v, want %d", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "0h", "0d", "91d", "2161h", "7", "7m", "d", "-1d", "1.5d", "7 d", "1d2h", "99999999d", "7D"} {
		if got, ok := parseStaleAfter(in); ok {
			t.Errorf("%q must not be taken: %d", in, got)
		}
	}
}

func TestStaleAfterSettingDefaultsToSevenDaysAndNamesABadValueOnceInTheLog(t *testing.T) {
	e := newTrigEnv(t)
	if got := e.p.staleAfter(); got != 7*secDay {
		t.Fatalf("no setting: %d", got)
	}
	e.srv.settings["StaleAfter"] = "12h"
	if got := e.p.staleAfter(); got != 12*3600 {
		t.Fatalf("12h: %d", got)
	}
	e.srv.settings["StaleAfter"] = "a week"
	n := len(e.srv.logs)
	for i := 0; i < 3; i++ {
		if got := e.p.staleAfter(); got != 7*secDay {
			t.Fatalf("a bad value gives the default: %d", got)
		}
	}
	if len(e.srv.logs) != n+1 || !strings.Contains(e.srv.logs[n], "StaleAfter") || !strings.Contains(e.srv.logs[n], "a week") {
		t.Fatalf("one line in the log for a bad value: %v", e.srv.logs[n:])
	}
}

func TestStaleIsAnAgeWithNoLineAndNeverOfARunThatIsOver(t *testing.T) {
	after := 7 * secDay
	run := Run{ID: "r", StartedAt: 1000, LastAt: 1000}
	if runStale(run, "running", 1000+after-1, after) {
		t.Fatal("one second short of the age")
	}
	if !runStale(run, "running", 1000+after, after) {
		t.Fatal("at the age it is stale")
	}
	if runStale(Run{ID: "r", StartedAt: 1000, LastAt: 1000 + 3*secDay}, "running", 1000+after, after) {
		t.Fatal("a line that arrived since keeps it alive")
	}
	if !runStale(Run{ID: "r", StartedAt: 1000}, "requested", 1000+after, after) {
		t.Fatal("a run with no line counts from its start")
	}
	for _, st := range []string{"done", "failed", "stopped", PhaseDeclined, PhaseLapsed, PhaseCancelled} {
		if runStale(run, st, 1000+10*after, after) {
			t.Errorf("a run that is over (%s) is never stale", st)
		}
	}
	if runStale(run, "running", 1000+10*after, 0) {
		t.Fatal("with no age set nothing is stale")
	}
}

func TestStaleRunsAreInTheirOwnTabAndInNeitherActiveNorWaiting(t *testing.T) {
	now := 100 * secDay
	after := 7 * secDay
	runs := []Run{
		{ID: "r-old-run", StartedAt: now - 20*secDay, LastAt: now - 10*secDay},                  // going on, silent for 10 days
		{ID: "r-old-wait", StartedAt: now - 20*secDay, LastAt: now - 8*secDay},                  // waits for a role, silent for 8 days
		{ID: "r-new-run", StartedAt: now - 20*secDay, LastAt: now - 1*secDay},                   // a line yesterday
		{ID: "r-old-done", StartedAt: now - 30*secDay, LastAt: now - 25*secDay},                 // over: never stale
		{ID: "r-new-wait", StartedAt: now - 1*secDay, LastAt: now - 1*secDay},                   // waits, young
		{ID: "r-edge", StartedAt: now - 20*secDay, LastAt: now - 7*secDay},                      // exactly the age
		{ID: "r-nolast", StartedAt: now - 9*secDay},                                             // no line ever, old
		{ID: "r-old-wait2", StartedAt: now - 20*secDay, LastAt: now - 9*secDay, Phase: "stood"}, // stands, silent
	}
	folds := map[string]RunFold{
		"r-old-run":   {State: "running"},
		"r-old-wait":  {State: "running", Waiting: true, Awaits: "builder"},
		"r-new-run":   {State: "running"},
		"r-old-done":  {State: "done"},
		"r-new-wait":  {State: "running", Waiting: true, Awaits: "builder"},
		"r-edge":      {State: "running"},
		"r-nolast":    {State: PhaseRequested, Waiting: true, Awaits: "approver"},
		"r-old-wait2": {State: PhaseStood, Waiting: true, Awaits: "approver"},
	}
	pick := func(status string) []string {
		got := idsOf(selectRuns(runs, folds, runPaging{status: status, staleAfter: after, sort: "start", order: "asc"}, "", now))
		return got
	}
	want := func(ids ...string) []string { return ids }
	if got := pick("stale"); !sameSet(got, want("r-old-run", "r-old-wait", "r-edge", "r-nolast", "r-old-wait2")) {
		t.Fatalf("stale: %v", got)
	}
	if got := pick("active"); !sameSet(got, want("r-new-run", "r-new-wait")) {
		t.Fatalf("active holds only runs that moved lately: %v", got)
	}
	if got := pick("waiting"); !sameSet(got, want("r-new-wait")) {
		t.Fatalf("waiting for anyone leaves the stale out: %v", got)
	}
	if got := pick("finished"); !sameSet(got, want("r-old-done")) {
		t.Fatalf("finished: %v", got)
	}
	if got := pick("all"); len(got) != len(runs) {
		t.Fatalf("all keeps every run, stale or not: %v", got)
	}
	// with the setting off the same runs are all active
	if got := idsOf(selectRuns(runs, folds, runPaging{status: "stale"}, "", now)); len(got) != 0 {
		t.Fatalf("no age, no stale: %v", got)
	}
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	m := map[string]int{}
	for _, x := range a {
		m[x]++
	}
	for _, x := range b {
		m[x]--
	}
	for _, n := range m {
		if n != 0 {
			return false
		}
	}
	return true
}

// seedStale makes a plugin run, asked for by a button, and moves its first line `back` seconds into the past.
func (e *trigEnv) seedStale(id string, back int64) {
	e.t.Helper()
	run := Run{ID: id, Playbook: "roll", Version: 1, StartedAt: e.p.now().Unix() - back, StartedBy: "mallory", Phase: PhaseRunning, Trigger: "button", RequestedBy: "mallory",
		Digest: e.digest, Thread: starterThread, Channel: starterChannel, Authority: AuthorityPlugin}
	if err := e.p.store.CreateRequest(run, stamp(time.Now(), "run-requested", "mallory", "button", "", "", "mallory"), RequestLimit{}); err != nil {
		e.t.Fatal(err)
	}
	if ms, ok := e.p.store.(*MemoryStore); ok {
		ms.runs[id].LastAt = run.StartedAt
	}
}

func (e *trigEnv) rowsOf(q string) ([]map[string]any, map[string]any, string) {
	e.t.Helper()
	w := e.do("GET", "/api/v1/runs?"+q, "carol", nil)
	if w.Code != http.StatusOK {
		e.t.Fatalf("%s: %d %s", q, w.Code, w.Body.String())
	}
	rows := decodeList(e.t, w)
	var counts map[string]any
	if h := w.Header().Get("X-Run-Counts"); h != "" {
		if err := json.Unmarshal([]byte(h), &counts); err != nil {
			e.t.Fatal(err)
		}
	}
	return rows, counts, w.Header().Get("X-Total-Count")
}

func TestStaleOverTheApiMarksTheRunCountsItAndKeepsItOutOfActive(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	e.seedStale("run-stale-old1", 10*secDay)
	e.seedStale("run-stale-new1", 1*secDay)
	mirror := "run-stale-mir1" // a run the tool keeps: its line came from the machine; it is old by the clock below
	if _, err := e.p.store.AddRunEvents("roll", mirror, 1, "bot-alice", e.p.now().Unix(), []RunEvent{{Seq: 0, Ev: "start", Step: "0100-roll", TS: 1}}); err != nil {
		t.Fatal(err)
	}
	e.advance(8 * time.Hour * 24) // the server's own clock reads the mirror's last line as a week old too
	e.p.store.(*MemoryStore).runs["run-stale-new1"].LastAt = e.p.now().Unix() - 1*secDay
	rows, counts, _ := e.rowsOf("status=stale&counts=1&limit=50")
	got := map[string]bool{}
	for _, r := range rows {
		got[r["id"].(string)] = r["stale"] == true
	}
	if !got["run-stale-old1"] || !got[mirror] || got["run-stale-new1"] || len(rows) != 2 {
		t.Fatalf("the stale tab: %v", got)
	}
	if counts["stale"] != float64(2) || counts["all"] != float64(3) || counts["active"] != float64(1) {
		t.Fatalf("counts: %v", counts)
	}
	active, _, _ := e.rowsOf("status=active&limit=50")
	if len(active) != 1 || active[0]["id"] != "run-stale-new1" || active[0]["stale"] == true {
		t.Fatalf("active: %v", active)
	}
	all, _, _ := e.rowsOf("status=all&limit=50&counts=1")
	if len(all) != 3 {
		t.Fatalf("all keeps them: %d", len(all))
	}
	if w := e.do("GET", "/api/v1/runs/run-stale-old1", "carol", nil); decode(t, w)["stale"] != true {
		t.Fatalf("the run's own page says it: %s", w.Body.String())
	}
	if w := e.do("GET", "/api/v1/runs/run-stale-new1", "carol", nil); decode(t, w)["stale"] == true {
		t.Fatalf("a young run is not: %s", w.Body.String())
	}
	// the setting moves the line
	e.srv.settings["StaleAfter"] = "30d"
	if _, c, _ := e.rowsOf("status=stale&counts=1&limit=50"); c["stale"] != float64(0) || c["active"] != float64(3) {
		t.Fatalf("30d: %v", c)
	}
	if w := e.do("GET", "/api/v1/runs?status=nonsense", "carol", nil); w.Code != 400 || !strings.Contains(w.Body.String(), "stale") {
		t.Fatalf("the status word is checked: %d %s", w.Code, w.Body.String())
	}
}

// staleContract is what the stale view reads of a store: the rows say when a run began and when its last line came in.
func staleContract(t *testing.T, s Store) {
	t.Helper()
	first := RunEvent{T: "t", TS: 1, Ev: "run-requested", Origin: OriginPlugin}
	r := requestRow("run-sc-plug", "", 100)
	if err := s.CreateRequest(r, first, RequestLimit{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	if _, err := s.AddRunEvents("pb", "run-sc-mirr", 1, "u1", now, []RunEvent{{Seq: 0, Ev: "start", Step: "1", TS: 1}}); err != nil {
		t.Fatal(err)
	}
	rows, err := s.Runs("", 0)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]Run{}
	for _, x := range rows {
		by[x.ID] = x
	}
	if !runStale(by["run-sc-plug"], "requested", now, 7*secDay) {
		t.Fatalf("a plugin run that began long ago and has no later line is stale: %+v", by["run-sc-plug"])
	}
	if runStale(by["run-sc-mirr"], "running", now, 7*secDay) || !runStale(by["run-sc-mirr"], "running", now+8*secDay, 7*secDay) {
		t.Fatalf("a mirror run is as old as its last line: %+v", by["run-sc-mirr"])
	}
}

func TestStaleReadsOnlyWhatTheMemoryStoreKeeps(t *testing.T) { staleContract(t, NewMemoryStore()) }
