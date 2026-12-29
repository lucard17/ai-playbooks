package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The vectors of tests/vectors/run-fold.json are run by Python's tests/test_vectors.py too: the fold of a run's events here must be
// the one `plan_store.fold` makes.
func TestRunFoldVectors(t *testing.T) {
	raw, err := os.ReadFile("../../tests/vectors/run-fold.json")
	if err != nil {
		t.Fatalf("the vectors are not mounted (they are the parity guard): %v", err)
	}
	var vectors []struct {
		Name       string     `json:"name"`
		Text       string     `json:"text"`
		CurrentSHA string     `json:"current_sha"`
		Events     []RunEvent `json:"events"`
		Fold       Fold       `json:"fold"`
	}
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	if len(vectors) < 30 {
		t.Fatalf("%d vectors", len(vectors))
	}
	statuses := map[string]bool{}
	for _, v := range vectors {
		plan, errs := ParsePlan(v.Text)
		if plan == nil {
			t.Fatalf("%s: %v", v.Name, errs)
		}
		got := FoldRun(plan.Steps, v.Events, v.CurrentSHA)
		got.Marked = nil // a reading of this port only: the tool's fold has no such thing
		statuses[got.Status] = true
		if !reflect.DeepEqual(got, v.Fold) {
			t.Errorf("%s:\n got %+v\nwant %+v", v.Name, got, v.Fold)
		}
	}
	if len(statuses) < 5 {
		t.Fatalf("the vectors reach only %v", statuses)
	}
}

func TestFoldRunStoppedBeforeChanged(t *testing.T) {
	plan, errs := ParsePlan("# Playbook: t\nGoal: g\n\n| # | Step | Who | After | Done when | If not |\n|---|---|---|---|---|---|\n| 1 | drain | builder | | 0 requests | stop |\n")
	if plan == nil {
		t.Fatalf("%v", errs)
	}
	recs := []RunEvent{
		{Ev: "approve", By: "alice", SHA: "a1", TS: 900},
		{Seq: 0, Ev: "start", Step: "1", By: "alice", SHA: "a1", TS: 1000},
		{Seq: 1, Ev: "stop", Step: "1", By: "carol", SHA: "a1", TS: 1010, Why: "not now"},
	}
	f := FoldRun(plan.Steps, recs, "a2")
	if f.Status != "stopped" || f.Current {
		t.Fatalf("a stopped run whose playbook changed: status %s, current %v", f.Status, f.Current)
	}
}

const confirmDetailPlan = "# Playbook: t\nGoal: g\n\n```playbook\nstep 0100-roll confirm\n  who:     alice\n  say:     Roll the release\n  do       roll s3cr3t on host-a\n  ensure   `check s3cr3t` exits 0\n  else     fix 2\n\nstep 0200-switch confirm\n  who:     alice\n  say:     Switch the traffic\n  do       switch with s3cr3t\n  ensure   traffic moved\n  else     run 0900-back\n\nfor env in a, b confirm:\n  step 0300-gw\n    who:     alice\n    say:     Switch ${env}\n    do       switch ${env} with s3cr3t\n    ensure   `ok ${env}`\n    else     rollback (undo s3cr3t)\n\nstep 0400-plain\n  who:     alice\n  say:     Plain step\n  do       plain\n  ensure   plain done\n  else     stop\n\nrecovery 0900-back\n  who:     alice\n  say:     Move back\n  do       back\n  ensure   back\n  else     stop\n```\n"

func TestRunDetailOfAConfirmStepCarriesItsFields(t *testing.T) {
	e := newEnv(t)
	if w := e.share("confirm", "alice", confirmDetailPlan, file("plan", "plan.md", confirmDetailPlan)); w.Code != http.StatusCreated {
		t.Fatalf("share: %d %s", w.Code, w.Body.String())
	}
	id := "run-confirm-01"
	if w := e.send("confirm", id, "alice", 1, ev(0, "notified", "")); w.Code != http.StatusOK {
		t.Fatalf("run: %d %s", w.Code, w.Body.String())
	}
	e.p.store.(*MemoryStore).runs[id].Values = map[string]string{"API_TOKEN": "s3cr3t"}
	w := e.do("GET", "/api/v1/runs/"+id, "bob", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "s3cr3t") {
		t.Fatalf("the value of a secret is on the page: %s", w.Body.String())
	}
	steps := map[string]map[string]any{}
	for _, x := range decode(t, w)["steps"].([]any) {
		row := x.(map[string]any)
		steps[row["num"].(string)] = row
	}
	roll := steps["0100-roll"]
	if roll["confirm"] != "yes" || roll["say"] != "Roll the release" || roll["do"] != "roll (secret) on host-a" ||
		roll["ensure"] != "`check (secret)` exits 0" {
		t.Fatalf("a Confirm step: %v", roll)
	}
	if els, _ := roll["else"].(map[string]any); els["kind"] != "fix" || els["n"] != 2.0 || els["text"] != "" || els["run"] != "" {
		t.Fatalf("else of a fix step: %v", roll["else"])
	}
	if els, _ := steps["0200-switch"]["else"].(map[string]any); els["kind"] != "run" || els["run"] != "0900-back" || els["n"] != 0.0 {
		t.Fatalf("else of a run step: %v", steps["0200-switch"]["else"])
	}
	gw1, gw2 := steps["0300-gw[a]"], steps["0300-gw[b]"]
	if gw1["group"] == nil || gw1["group"] == "" || gw1["group"] != gw2["group"] || gw1["confirm"] != "yes" ||
		gw1["do"] != "switch a with (secret)" || gw2["say"] != "Switch b" {
		t.Fatalf("loop Confirm steps: %v / %v", gw1, gw2)
	}
	if els, _ := gw1["else"].(map[string]any); els["kind"] != "rollback" || els["text"] != "undo (secret)" {
		t.Fatalf("else of a rollback step: %v", gw1["else"])
	}
	plain := steps["0400-plain"]
	if plain["say"] != "Plain step" {
		t.Fatalf("an ordinary step with a say: %v", plain)
	}
	for _, k := range []string{"confirm", "group", "do", "ensure", "else"} {
		if _, has := plain[k]; has {
			t.Fatalf("an ordinary step carries %s: %v", k, plain)
		}
	}
}

const sayDetailPlan = "# Playbook: sayable\nGoal: g\n\n```playbook\nstep 0100-turn\n  who:     alice\n  say:     Turn the storage over\n  do:      turn the storage over to the new primary node\n           and wait until the cluster settles\n  ensure:  the cluster settled\n  else:    stop\n\nstep 0200-plain\n  who:     bob\n  do:      plain work\n  ensure:  plain done\n  else:    stop\n```\n"

const whoKindPlan = "# Playbook: whokind\nGoal: g\n\n```playbook\nstep 0100-person\n  who:     alice\n  do:      first\n  ensure:  ok\n  else:    stop\n\nstep 0200-role\n  who:     infra\n  do:      second\n  ensure:  ok\n  else:    stop\n\nstep 0300-unknown\n  who:     nobody\n  do:      third\n  ensure:  ok\n  else:    stop\n```\n"

func TestRunDetailCarriesWhoKindOfTheStepInHand(t *testing.T) {
	e := newEnv(t)
	srv := e.p.API.(fakeAPI).srv
	srv.users["u-alice"] = "alice"
	srv.bots = []string{"ops-infra"} // the bot of the role infra, owned by alice (the fake server's owner of every bot)
	if w := e.share("whokind", "alice", whoKindPlan, file("plan", "plan.md", whoKindPlan)); w.Code != http.StatusCreated {
		t.Fatalf("share: %d %s", w.Code, w.Body.String())
	}
	e.agree("whokind", 1)
	sha := e.digest("whokind", 1)
	id := "run-kind-1"
	if w := e.send("whokind", id, "alice", 1, ev(0, "start", "0100-person", "sha", sha)); w.Code != http.StatusOK {
		t.Fatalf("start: %d %s", w.Code, w.Body.String())
	}
	read := func() map[string]any {
		w := e.do("GET", "/api/v1/runs/"+id, "bob", nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		return decode(t, w)
	}
	if m := read(); m["current_who"] != "alice" || m["current_who_kind"] != "person" {
		t.Fatalf("a person's own step: %v", m)
	}
	if w := e.send("whokind", id, "alice", 1, ev(1, "done", "0100-person", "sha", sha, "proof", "ok")); w.Code != http.StatusOK {
		t.Fatalf("done: %d %s", w.Code, w.Body.String())
	}
	if m := read(); m["current_who"] != "infra" || m["current_who_kind"] != nil {
		t.Fatalf("a role's step: %v", m)
	}
	if w := e.send("whokind", id, "alice", 1, ev(2, "done", "0200-role", "sha", sha, "proof", "ok")); w.Code != http.StatusOK {
		t.Fatalf("done: %d %s", w.Code, w.Body.String())
	}
	if m := read(); m["current_who"] != "nobody" || m["current_who_kind"] != nil {
		t.Fatalf("an unknown actor: %v", m)
	}
}

func TestRunDetailHidesASecretInTheSayOfTheStepInHand(t *testing.T) {
	e := newEnv(t)
	const text = "# Playbook: saysecret\nGoal: g\n\n```playbook\nstep 0100-turn\n  who:     alice\n  say:     turn s3cr3t over\n  do:      turn s3cr3t over\n  ensure:  ok\n  else:    stop\n```\n"
	if w := e.share("saysecret", "alice", text, file("plan", "plan.md", text)); w.Code != http.StatusCreated {
		t.Fatalf("share: %d %s", w.Code, w.Body.String())
	}
	e.agree("saysecret", 1)
	sha := e.digest("saysecret", 1)
	id := "run-say-secret-1"
	if w := e.send("saysecret", id, "alice", 1, ev(0, "start", "0100-turn", "sha", sha)); w.Code != http.StatusOK {
		t.Fatalf("start: %d %s", w.Code, w.Body.String())
	}
	e.p.store.(*MemoryStore).runs[id].Values = map[string]string{"API_TOKEN": "s3cr3t"}
	w := e.do("GET", "/api/v1/runs/"+id, "bob", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "s3cr3t") {
		t.Fatalf("the value of a secret is on the page: %s", w.Body.String())
	}
	m := decode(t, w)
	if m["current_say"] != "turn (secret) over" {
		t.Fatalf("current_say: %v", m["current_say"])
	}
	if row := m["steps"].([]any)[0].(map[string]any); row["say"] != "turn (secret) over" {
		t.Fatalf("the step's say: %v", row["say"])
	}
}

func TestRunDetailCarriesTheSayOfTheStepInHand(t *testing.T) {
	e := newEnv(t)
	if w := e.share("sayable", "alice", sayDetailPlan, file("plan", "plan.md", sayDetailPlan)); w.Code != http.StatusCreated {
		t.Fatalf("share: %d %s", w.Code, w.Body.String())
	}
	e.agree("sayable", 1)
	sha := e.digest("sayable", 1)
	read := func(id string) map[string]any {
		w := e.do("GET", "/api/v1/runs/"+id, "bob", nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", id, w.Code, w.Body.String())
		}
		return decode(t, w)
	}
	stepRows := func(m map[string]any) map[string]map[string]any {
		out := map[string]map[string]any{}
		for _, x := range m["steps"].([]any) {
			row := x.(map[string]any)
			out[row["num"].(string)] = row
		}
		return out
	}
	// the step in hand has a say: the detail carries it, and its state and that of any step with a say carry it too
	e.send("sayable", "run-say-1", "alice", 1, ev(0, "start", "0100-turn", "sha", sha))
	m := read("run-say-1")
	if m["current_step"] != "0100-turn" || m["current_say"] != "Turn the storage over" {
		t.Fatalf("the say of the step in hand: %v", m)
	}
	steps := stepRows(m)
	if steps["0100-turn"]["say"] != "Turn the storage over" || steps["0100-turn"]["confirm"] != nil {
		t.Fatalf("an ordinary step with a say: %v", steps["0100-turn"])
	}
	if _, has := steps["0200-plain"]["say"]; has {
		t.Fatalf("a step without a say carries one: %v", steps["0200-plain"])
	}
	// the next step has no say: current_say is absent and so is its say
	e.send("sayable", "run-say-1", "alice", 1, ev(1, "done", "0100-turn", "sha", sha, "proof", "done"))
	m = read("run-say-1")
	if m["current_step"] != "0200-plain" || m["current_what"] != "0200-plain: plain work" || m["current_say"] != nil {
		t.Fatalf("the next step in hand: %v", m)
	}
	if _, has := stepRows(m)["0200-plain"]["say"]; has {
		t.Fatalf("a step without a say: %v", stepRows(m)["0200-plain"])
	}
}

func evs(from, n int) []RunEvent {
	out := []RunEvent{}
	for i := from; i < from+n; i++ {
		out = append(out, RunEvent{Seq: i, T: "t", TS: float64(1000 + i), Ev: "notified", By: "alice", What: "w" + strconv.Itoa(i)})
	}
	return out
}

// runStoreContract is what both stores must do with a run's events; the SQL store runs it on PostgreSQL (pg_test.go).
func runStoreContract(t *testing.T, s Store) {
	t.Helper()
	// a run does not start in the middle: the first seq is 0
	if _, err := s.AddRunEvents("pb", "run-0001", 1, "u1", 100, evs(2, 1)); !reflect.DeepEqual(err, RunGap{Next: 0}) {
		t.Fatalf("a first seq of 2: %v", err)
	}
	if _, err := s.Run("run-0001"); err != ErrNotFound {
		t.Fatalf("a refused batch made a run: %v", err)
	}
	next, err := s.AddRunEvents("pb", "run-0001", 1, "u1", 100, evs(0, 3))
	if err != nil || next != 3 {
		t.Fatalf("%d %v", next, err)
	}
	// the same batch again, and an overlapping one: nothing is stored twice
	if next, err = s.AddRunEvents("pb", "run-0001", 1, "u2", 200, evs(0, 3)); err != nil || next != 3 {
		t.Fatalf("resend: %d %v", next, err)
	}
	if next, err = s.AddRunEvents("pb", "run-0001", 1, "u2", 300, evs(1, 4)); err != nil || next != 5 {
		t.Fatalf("overlap: %d %v", next, err)
	}
	got, _ := s.RunEvents("run-0001")
	want := evs(0, 5)
	for i := range want {
		want[i].SentBy = map[bool]string{true: "u1", false: "u2"}[i < 3] // the account that sent each line first
		want[i].Origin = OriginMirror
	}
	if len(got) != 5 || !reflect.DeepEqual(got, want) {
		t.Fatalf("stored %+v", got)
	}
	r, _ := s.Run("run-0001")
	if r.StartedAt != 100 || r.StartedBy != "u1" || r.LastAt != 300 || r.Events != 5 || r.Version != 1 || r.Playbook != "pb" || r.Authority != AuthorityMirror {
		t.Fatalf("head %+v", r)
	}
	// a resend that adds nothing does not move the last time
	if _, err = s.AddRunEvents("pb", "run-0001", 1, "u2", 999, evs(0, 5)); err != nil {
		t.Fatal(err)
	}
	if r, _ = s.Run("run-0001"); r.LastAt != 300 {
		t.Fatalf("a resend moved last_at to %d", r.LastAt)
	}
	// a gap names the next seq; a place with other content is a conflict and the batch stores nothing, not even its new part
	if _, err = s.AddRunEvents("pb", "run-0001", 1, "u1", 400, evs(7, 1)); !reflect.DeepEqual(err, RunGap{Next: 5}) {
		t.Fatalf("gap: %v", err)
	}
	bad := evs(4, 2)
	bad[0].What = "other"
	if _, err = s.AddRunEvents("pb", "run-0001", 1, "u1", 400, bad); !reflect.DeepEqual(err, RunConflict{Seq: 4, Next: 5}) {
		t.Fatalf("conflict: %v", err)
	}
	mixed := append(evs(5, 1), evs(3, 1)...)
	mixed[1].Seq = 6
	mixed[1].What = "w3"
	_ = mixed
	if got, _ = s.RunEvents("run-0001"); len(got) != 5 {
		t.Fatalf("a refused batch stored %d events", len(got))
	}
	// the run belongs to its playbook
	if _, err = s.AddRunEvents("other", "run-0001", 1, "u1", 400, evs(5, 1)); err != ErrRunOther {
		t.Fatalf("another playbook: %v", err)
	}
	// the version is the one the run began on: a batch that names another is taken and does not move it
	if _, err = s.AddRunEvents("pb", "run-0001", 3, "u1", 500, evs(5, 1)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.AddRunEvents("pb", "run-0001", 2, "u1", 600, evs(6, 1)); err != nil {
		t.Fatal(err)
	}
	if r, _ = s.Run("run-0001"); r.Version != 1 || r.Events != 7 || r.LastAt != 600 {
		t.Fatalf("head %+v", r)
	}
	// lists: newest first, by playbook
	_, _ = s.AddRunEvents("pb", "run-0002", 1, "u1", 700, evs(0, 1))
	_, _ = s.AddRunEvents("pb2", "run-0003", 1, "u1", 650, evs(0, 1))
	all, _ := s.Runs("", 0)
	if len(all) != 3 || all[0].ID != "run-0002" || all[1].ID != "run-0003" || all[2].ID != "run-0001" {
		t.Fatalf("all: %+v", all)
	}
	if one, _ := s.Runs("pb", 0); len(one) != 2 || one[0].ID != "run-0002" {
		t.Fatalf("pb: %+v", one)
	}
	for i := 0; i < maxRunsOf; i++ { // a playbook holds at most maxRunsOf runs; the one that is over is refused and makes nothing
		if _, err := s.AddRunEvents("full-pb", "run-cap-"+strconv.Itoa(1000+i), 1, "u1", 5, evs(0, 1)); err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
	}
	if _, err := s.AddRunEvents("full-pb", "run-cap-over", 1, "u1", 5, evs(0, 1)); err != ErrTooManyRuns {
		t.Fatalf("the run over the limit: %v", err)
	}
	if _, err := s.Run("run-cap-over"); err != ErrNotFound {
		t.Fatalf("a refused run was made: %v", err)
	}
	if _, err := s.AddRunEvents("full-pb", "run-cap-1000", 1, "u1", 901, evs(1, 1)); err != nil {
		t.Fatalf("a run it has goes on: %v", err)
	}
	if two, _ := s.Runs("", 2); len(two) != 2 || two[0].ID != "run-0002" || two[1].ID != "run-0003" {
		t.Fatalf("limit 2: %+v", two)
	}
	byRun, err := s.EventsOfRuns([]string{"run-0001", "run-0003", "run-9999"})
	if err != nil || len(byRun["run-0001"]) != 7 || len(byRun["run-0003"]) != 1 || len(byRun["run-9999"]) != 0 || byRun["run-0001"][6].Seq != 6 {
		t.Fatalf("events of runs: %v %v", byRun, err)
	}
	// a page of the run rows and the counts, in the same order as the list (the newest first)
	every, _ := s.Runs("", 0)
	pg, total, err := s.RunsPage("", 1, 2)
	if err != nil || total != len(every) || len(pg) != 2 || pg[0].ID != every[1].ID || pg[1].ID != every[2].ID {
		t.Fatalf("a page: %+v of %d, %v", pg, total, err)
	}
	if pg, total, _ = s.RunsPage("", len(every)+5, 2); len(pg) != 0 || total != len(every) {
		t.Fatalf("past the end: %+v %d", pg, total)
	}
	counts, err := s.RunCounts()
	sum := 0
	for _, n := range counts {
		sum += n
	}
	if err != nil || sum != len(every) || counts["full-pb"] != maxRunsOf {
		t.Fatalf("counts %v %v", counts, err)
	}
	if none, err := s.Runs("nobody", 0); err != nil || none == nil || len(none) != 0 {
		t.Fatalf("a playbook without runs: %v %v", none, err)
	}
	if _, err := s.RunEvents("run-9999"); err != ErrNotFound {
		t.Fatalf("a missing run: %v", err)
	}
	// the neighbours of a run are its places in the newest-first list
	for _, pb := range []string{"pb", "full-pb"} {
		listed, _ := s.Runs(pb, 0)
		for i, r := range listed {
			wantNext, wantPrev := "", ""
			if i > 0 {
				wantNext = listed[i-1].ID
			}
			if i+1 < len(listed) {
				wantPrev = listed[i+1].ID
			}
			if prev, next, err := s.RunNeighbours(pb, r.ID, r.StartedAt); err != nil || prev != wantPrev || next != wantNext {
				t.Fatalf("%s %s: %q %q %v, want %q %q", pb, r.ID, prev, next, err, wantPrev, wantNext)
			}
		}
	}
	// the folds the list keeps: none at first, what is saved comes back for its playbook only, a run that is not there is not kept
	if got, err := s.RunFolds(""); err != nil || len(got) != 0 {
		t.Fatalf("folds before any: %v %v", got, err)
	}
	f := RunFold{Key: "3|x|7", State: "running", Waiting: true, Awaits: "builder"}
	if err := s.SaveRunFolds(map[string]RunFold{"run-0001": f, "run-nope": f}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.RunFolds(""); !reflect.DeepEqual(got, map[string]RunFold{"run-0001": f}) {
		t.Fatalf("folds: %v", got)
	}
	if got, _ := s.RunFolds("full-pb"); len(got) != 0 {
		t.Fatalf("folds of another playbook: %v", got)
	}
	f2 := RunFold{Key: "4|x|8", State: "done"}
	if err := s.SaveRunFolds(map[string]RunFold{"run-0001": f2}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.RunFolds("pb"); !reflect.DeepEqual(got["run-0001"], f2) {
		t.Fatalf("a fold is replaced: %v", got)
	}
}

func TestMemoryStoreRuns(t *testing.T) { runStoreContract(t, NewMemoryStore()) }

func TestRunHoldsAtMostMaxRunEvents(t *testing.T) {
	s := NewMemoryStore()
	for i := 0; i < maxRunEvents; i += 500 {
		if _, err := s.AddRunEvents("pb", "run-0001", 1, "u1", 1, evs(i, 500)); err != nil {
			t.Fatal(err)
		}
	}
	if next, err := s.AddRunEvents("pb", "run-0001", 1, "u1", 1, evs(maxRunEvents, 1)); err != ErrRunFull || next != maxRunEvents {
		t.Fatalf("one over the limit: %d %v (a full run says how many events it holds)", next, err)
	}
	// a batch whose first events are held already and whose later ones do not fit: it says how many are held
	if next, err := s.AddRunEvents("pb", "run-0001", 1, "u1", 1, evs(maxRunEvents-2, 4)); err != ErrRunFull || next != maxRunEvents {
		t.Fatalf("a batch across the limit: %d %v", next, err)
	}
	if got, _ := s.RunEvents("run-0001"); len(got) != maxRunEvents {
		t.Fatalf("%d", len(got))
	}
}

func TestPlanRunAppendJudgesWholeBatch(t *testing.T) {
	stored := evs(0, 2)
	bad := evs(1, 3)
	bad[0].What = "x" // the stored event at seq 1 differs: nothing of the batch is new
	if fresh, _, err := planRunAppend(stored, bad); err == nil || fresh != nil {
		t.Fatalf("%v %v", fresh, err)
	}
	if fresh, next, err := planRunAppend(stored, evs(1, 3)); err != nil || len(fresh) != 2 || next != 4 {
		t.Fatalf("%v %d %v", fresh, next, err)
	}
	if _, _, err := planRunAppend(stored, evs(3, 1)); !reflect.DeepEqual(err, RunGap{Next: 2}) {
		t.Fatalf("%v", err)
	}
}

// ── the routes ────────────────────────────────────────────────────────────────────────────────────────────────

const runPlan = "# Playbook: t\nGoal: g\n\n| # | Step | Who | After | Done when | If not |\n|---|------|-----|-------|-----------|--------|\n" +
	"| 1 | build | alice | | built | stop |\n| 2 | ship | bob | 1 | shipped | fix 1 |\n"

func (e *env) shareRunPlan(name, user string) {
	e.t.Helper()
	if w := e.share(name, user, runPlan, file("plan", "plan.md", runPlan)); w.Code != http.StatusCreated {
		e.t.Fatalf("share: %d %s", w.Code, w.Body.String())
	}
}

func (e *env) agree(name string, version int) {
	e.t.Helper()
	vs, _ := e.p.store.Versions(name)
	digest, err := e.p.VersionDigest(vs[version-1])
	if err != nil {
		e.t.Fatal(err)
	}
	if err := e.p.store.AddAgreement(Agreement{Playbook: name, Version: version, Digest: digest, AgreedBy: "u9", Record: name + strconv.Itoa(version)}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) digest(name string, version int) string {
	vs, _ := e.p.store.Versions(name)
	d, _ := e.p.VersionDigest(vs[version-1])
	return d
}

func ev(seq int, kind, step string, kw ...string) map[string]any {
	m := map[string]any{"seq": seq, "t": "2026-12-01T10:00:00+0000", "ts": 1000 + seq*10, "ev": kind, "step": step, "by": "alice", "sha": "x"}
	for i := 0; i+1 < len(kw); i += 2 {
		m[kw[i]] = kw[i+1]
	}
	return m
}

func (e *env) send(name, run, user string, version int, events ...map[string]any) *httptest.ResponseRecorder {
	return e.do("POST", "/api/v1/playbooks/"+name+"/runs/"+run+"/events", user, map[string]any{"version": version, "events": events})
}

func TestRunEventsAreWrittenByWhoMayPublishTheName(t *testing.T) {
	e := newEnv(t)
	e.shareRunPlan("delivery", "alice")
	first := ev(0, "notified", "")
	for user, want := range map[string]int{"alice": 200, "bot-alice": 200, "bot-alice2": 200, "bob": 403, "bot-bob": 403, "ghost": 403} {
		if c := e.send("delivery", "run-u-"+strings.ReplaceAll(user, "-", ""), user, 1, first).Code; c != want {
			t.Fatalf("%s: %d, want %d", user, c, want)
		}
	}
	if c := e.send("delivery", "run-nobody", "", 1, first).Code; c != 401 {
		t.Fatalf("no header: %d", c)
	}
	if c := e.send("never-shared", "run-0001", "alice", 1, first).Code; c != 404 {
		t.Fatalf("a name nobody published: %d", c)
	}
	// readers: any account that is logged in, bob too
	for _, p := range []string{"/api/v1/runs", "/api/v1/playbooks/delivery/runs", "/api/v1/runs/run-u-alice"} {
		if c := e.do("GET", p, "bob", nil).Code; c != 200 {
			t.Fatalf("bob reads %s: %d", p, c)
		}
	}
	if c := e.do("GET", "/api/v1/runs", "", nil).Code; c != 401 {
		t.Fatalf("no header: %d", c)
	}
	// who started the run is the header's account, never a field of the body
	w := e.send("delivery", "run-whose", "bot-alice", 1, ev(0, "notified", "", "started_by", "bob"))
	if w.Code != 200 {
		t.Fatalf("%d", w.Code)
	}
	if r, _ := e.p.store.Run("run-whose"); r.StartedBy != "bot-alice" {
		t.Fatalf("started by %q", r.StartedBy)
	}
}

func TestRunEventsAreChecked(t *testing.T) {
	e := newEnv(t)
	e.shareRunPlan("delivery", "alice")
	ok := ev(0, "notified", "")
	long := strings.Repeat("x", maxRunLong+1)
	cases := map[string]struct {
		run     string
		version int
		events  []map[string]any
		want    int
	}{
		"short run id":                    {"abc", 1, []map[string]any{ok}, 400},
		"upper-case run id":               {"RUN-0001", 1, []map[string]any{ok}, 400},
		"run id with a slash":             {"run%2F0001", 1, []map[string]any{ok}, 400},
		"leading dash run id":             {"-run00001", 1, []map[string]any{ok}, 400},
		"a 65 character run id":           {strings.Repeat("a", 65), 1, []map[string]any{ok}, 400},
		"a 64 character run id":           {strings.Repeat("a", 64), 1, []map[string]any{ok}, 200},
		"a long reason":                   {"run-0001", 1, []map[string]any{ev(0, "fail", "1", "why", long)}, 400},
		"a time in the far future":        {"run-0001", 1, []map[string]any{func() map[string]any { e := ev(0, "start", "1"); e["ts"] = 1e12; return e }()}, 400},
		"a negative time":                 {"run-0001", 1, []map[string]any{func() map[string]any { e := ev(0, "start", "1"); e["ts"] = -1; return e }()}, 400},
		"version 0":                       {"run-0001", 0, []map[string]any{ok}, 400},
		"a version not published":         {"run-0001", 2, []map[string]any{ok}, 400},
		"no events":                       {"run-0001", 1, nil, 400},
		"an ev the tool may learn":        {"run-0007", 1, []map[string]any{ev(0, "delete", "1")}, 200},
		"an ev that is no word":           {"run-0001", 1, []map[string]any{ev(0, "Bad Ev", "1")}, 400},
		"an ev of 33 characters":          {"run-0001", 1, []map[string]any{ev(0, strings.Repeat("a", 33), "1")}, 400},
		"a NUL in a proof":                {"run-0001", 1, []map[string]any{ev(0, "done", "1", "proof", "a\x00b")}, 400},
		"a NUL in an actor":               {"run-0001", 1, []map[string]any{ev(0, "done", "1", "by", "a\x00b")}, 400},
		"an escape in a reason":           {"run-0001", 1, []map[string]any{ev(0, "fail", "1", "why", "a\x1bb")}, 400},
		"a delete character":              {"run-0001", 1, []map[string]any{ev(0, "done", "1", "proof", "a\x7fb")}, 400},
		"the last control character":      {"run-0001", 1, []map[string]any{ev(0, "done", "1", "proof", "a\x1fb")}, 400},
		"the first printable character":   {"run-0011", 1, []map[string]any{ev(0, "done", "1", "proof", "a b")}, 200},
		"an empty ev":                     {"run-0001", 1, []map[string]any{ev(0, "", "1")}, 400},
		"a carriage return":               {"run-0001", 1, []map[string]any{ev(0, "done", "1", "proof", "a\rb")}, 400},
		"lines and tabs in a proof":       {"run-0008", 1, []map[string]any{ev(0, "done", "1", "proof", "a\nb\tc")}, 200},
		"a 4000 character Cyrillic proof": {"run-0009", 1, []map[string]any{ev(0, "done", "1", "proof", strings.Repeat("ж", maxRunLong))}, 200},
		"a 4001 character Cyrillic proof": {"run-0001", 1, []map[string]any{ev(0, "done", "1", "proof", strings.Repeat("ж", maxRunLong+1))}, 400},
		"a 200 character Cyrillic actor":  {"run-0010", 1, []map[string]any{ev(0, "done", "1", "by", strings.Repeat("ж", maxRunField))}, 200},
		"a 201 character Cyrillic actor":  {"run-0001", 1, []map[string]any{ev(0, "done", "1", "by", strings.Repeat("ж", maxRunField+1))}, 400},
		"negative seq":                    {"run-0001", 1, []map[string]any{ev(-1, "start", "1")}, 400},
		"a gap inside the batch":          {"run-0001", 1, []map[string]any{ev(0, "start", "1"), ev(2, "done", "1")}, 400},
		"a long proof":                    {"run-0001", 1, []map[string]any{ev(0, "done", "1", "proof", long)}, 400},
		"a long actor":                    {"run-0001", 1, []map[string]any{ev(0, "done", "1", "by", strings.Repeat("x", maxRunField+1))}, 400},
		"a proof at the limit":            {"run-0001", 1, []map[string]any{ev(0, "done", "1", "proof", long[:maxRunLong])}, 200},
		"the first seq is not 0":          {"run-0002", 1, []map[string]any{ev(3, "start", "1")}, 409},
		"a batch of 501 events":           {"run-0003", 1, many(501), 400},
		"a batch of 500 events":           {"run-0003", 1, many(500), 200},
	}
	for name, c := range cases {
		w := e.send("delivery", c.run, "alice", c.version, c.events...)
		if w.Code != c.want {
			t.Errorf("%s: %d %s, want %d", name, w.Code, w.Body.String(), c.want)
		}
	}
	// a body that is not JSON, or a field of a wrong type
	r := e.do("POST", "/api/v1/playbooks/delivery/runs/run-0009/events", "alice", map[string]any{"version": "one", "events": []any{}})
	if r.Code != 400 {
		t.Fatalf("%d", r.Code)
	}
	// nothing was stored for a refused batch: only the runs of the accepted ones exist
	got := map[string]bool{}
	runs, _ := e.p.store.Runs("", 0)
	for _, r := range runs {
		got[r.ID] = true
	}
	want := map[string]bool{"run-0001": true, "run-0003": true, "run-0007": true, "run-0008": true, "run-0009": true, "run-0010": true, "run-0011": true, strings.Repeat("a", 64): true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("runs %v", got)
	}
	if r := e.do("POST", "/api/v1/playbooks/Bad_Name/runs/run-0001/events", "alice", map[string]any{"version": 1, "events": []any{ok}}); r.Code != 400 {
		t.Fatalf("bad name: %d", r.Code)
	}
}

func many(n int) []map[string]any {
	out := make([]map[string]any, n)
	for i := range out {
		out[i] = ev(i, "notified", "")
	}
	return out
}

func TestRunEventsResendGapAndConflictAnswers(t *testing.T) {
	e := newEnv(t)
	e.shareRunPlan("delivery", "alice")
	w := e.send("delivery", "run-0001", "alice", 1, ev(0, "start", "1"), ev(1, "done", "1", "proof", "built"))
	if m := decode(t, w); w.Code != 200 || m["next"] != float64(2) || m["page"] != "/plug/ai-playbooks/run/run-0001" {
		t.Fatalf("%d %v", w.Code, m)
	}
	w = e.send("delivery", "run-0001", "alice", 1, ev(1, "done", "1", "proof", "built"), ev(2, "start", "2"))
	if m := decode(t, w); w.Code != 200 || m["next"] != float64(3) {
		t.Fatalf("overlap: %d %v", w.Code, m)
	}
	w = e.send("delivery", "run-0001", "alice", 1, ev(5, "start", "2"))
	if m := decode(t, w); w.Code != 409 || m["reason"] != "gap" || m["next"] != float64(3) {
		t.Fatalf("gap: %d %v", w.Code, m)
	}
	w = e.send("delivery", "run-0001", "alice", 1, ev(1, "done", "1", "proof", "forged"))
	if m := decode(t, w); w.Code != 409 || m["reason"] != "conflict" || m["seq"] != float64(1) || m["next"] != float64(3) {
		t.Fatalf("conflict: %d %v", w.Code, m)
	}
	if got, _ := e.p.store.RunEvents("run-0001"); got[1].Proof != "built" || len(got) != 3 {
		t.Fatalf("stored %+v", got)
	}
	// a run id is one playbook's
	e.shareRunPlan("other", "alice")
	w = e.send("other", "run-0001", "alice", 1, ev(3, "start", "2"))
	if m := decode(t, w); w.Code != 409 || m["reason"] != "other-playbook" {
		t.Fatalf("%d %v", w.Code, m)
	}
	// the routes have no way to change or remove an event
	for _, m := range []string{"PUT", "PATCH", "DELETE"} {
		if c := e.do(m, "/api/v1/runs/run-0001", "alice", nil).Code; c != 405 && c != 404 {
			t.Fatalf("%s: %d", m, c)
		}
	}
}

func TestARunIsReadWithItsStepsAndState(t *testing.T) {
	e := newEnv(t)
	e.shareRunPlan("delivery", "alice")
	sha := e.digest("delivery", 1)
	e.agree("delivery", 1)
	read := func(run string) map[string]any {
		w := e.do("GET", "/api/v1/runs/"+run, "bob", nil)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", run, w.Code, w.Body.String())
		}
		return decode(t, w)
	}
	// nothing marked: it waits at step 1, for alice, since the run began
	e.send("delivery", "run-wait1", "alice", 1, ev(0, "thread", "", "sha", sha))
	m := read("run-wait1")
	if m["state"] != "running" || m["current_step"] != "1" || m["current_who"] != "alice" || m["status"] != "agreed" || m["waiting_since"] == nil {
		t.Fatalf("%v", m)
	}
	// step 1 started by a session: it runs, and the holder is named
	e.send("delivery", "run-run1", "alice", 1, ev(0, "start", "1", "sha", sha, "by", "alice-session"))
	m = read("run-run1")
	if m["state"] != "running" || m["current_step"] != "1" || m["current_by"] != "alice-session" || m["waiting_since"] != float64(1000) {
		t.Fatalf("%v", m)
	}
	// step 1 done: step 2 waits, for bob, since the proof
	e.send("delivery", "run-wait2", "alice", 1, ev(0, "start", "1", "sha", sha), ev(1, "done", "1", "sha", sha, "proof", "built ok"))
	m = read("run-wait2")
	steps := m["steps"].([]any)
	s1 := steps[0].(map[string]any)
	if m["current_step"] != "2" || m["current_who"] != "bob" || m["waiting_since"] != float64(1010) || s1["mark"] != "done" || s1["why"] != "built ok" || s1["by"] != "alice" {
		t.Fatalf("%v", m)
	}
	if len(m["events"].([]any)) != 2 {
		t.Fatalf("%v", m["events"])
	}
	// all done
	e.send("delivery", "run-done1", "alice", 1, ev(0, "start", "1", "sha", sha), ev(1, "done", "1", "sha", sha, "proof", "a"), ev(2, "start", "2", "sha", sha), ev(3, "done", "2", "sha", sha, "proof", "b"))
	if m = read("run-done1"); m["state"] != "done" || m["current_step"] != nil {
		t.Fatalf("%v", m)
	}
	// stopped by a person, failed by a fail with no way out
	e.send("delivery", "run-stop01", "alice", 1, ev(0, "start", "1", "sha", sha), ev(1, "stop", "1", "sha", sha, "why", "not now"))
	if m = read("run-stop01"); m["state"] != "stopped" {
		t.Fatalf("%v", m)
	}
	e.send("delivery", "run-fail01", "alice", 1, ev(0, "start", "1", "sha", sha), ev(1, "fail", "1", "sha", sha, "why", "red"))
	if m = read("run-fail01"); m["state"] != "failed" {
		t.Fatalf("%v", m)
	}
	// a local approve line is not the agreement: the server's is
	e.send("delivery", "run-appr01", "alice", 1, ev(0, "approve", "", "sha", "forged"), ev(1, "start", "1", "sha", sha))
	if m = read("run-appr01"); m["status"] != "running" {
		t.Fatalf("%v", m)
	}
	// a playbook with no agreement of the server: the run is shown, its marks count for nothing
	e.shareRunPlan("loose", "alice")
	e.send("loose", "run-loose1", "alice", 1, ev(0, "start", "1"), ev(1, "done", "1", "proof", "x"))
	if m = read("run-loose1"); m["status"] != "draft" || m["state"] != "running" {
		t.Fatalf("%v", m)
	}
	if w := e.do("GET", "/api/v1/runs/run-nothere", "bob", nil); w.Code != 404 {
		t.Fatalf("%d", w.Code)
	}
	if w := e.do("GET", "/api/v1/runs/BAD", "bob", nil); w.Code != 400 {
		t.Fatalf("%d", w.Code)
	}
}

func TestRunListsAreNewestFirstAndPerPlaybook(t *testing.T) {
	e := newEnv(t)
	e.shareRunPlan("delivery", "alice")
	e.shareRunPlan("other", "alice")
	for i, c := range []struct{ pb, run string }{{"delivery", "run-aaaa1"}, {"other", "run-bbbb1"}, {"delivery", "run-cccc1"}} {
		e.send(c.pb, c.run, "alice", 1, ev(0, "notified", ""))
		ms := e.p.store.(*MemoryStore)
		ms.runs[c.run].StartedAt = int64(100 + i)
	}
	var all []map[string]any
	if err := json.Unmarshal(e.do("GET", "/api/v1/runs", "bob", nil).Body.Bytes(), &all); err != nil || len(all) != 3 {
		t.Fatalf("%v %d", err, len(all))
	}
	if all[0]["id"] != "run-cccc1" || all[1]["id"] != "run-bbbb1" || all[2]["id"] != "run-aaaa1" {
		t.Fatalf("%v", all)
	}
	var mine []map[string]any
	_ = json.Unmarshal(e.do("GET", "/api/v1/playbooks/delivery/runs", "bob", nil).Body.Bytes(), &mine)
	if len(mine) != 2 || mine[0]["id"] != "run-cccc1" || mine[0]["state"] != "running" || mine[0]["playbook"] != "delivery" {
		t.Fatalf("%v", mine)
	}
	if w := e.do("GET", "/api/v1/playbooks/Bad_Name/runs", "bob", nil); w.Code != 400 {
		t.Fatalf("%d", w.Code)
	}
	// a playbook with no run answers an empty list, not null
	if w := e.do("GET", "/api/v1/playbooks/nobody/runs", "bob", nil); w.Code != 200 || strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("%d %q", w.Code, w.Body.String())
	}
}

func TestARunOfAnEarlierVersionKeepsItsAgreement(t *testing.T) {
	e := newEnv(t)
	e.shareRunPlan("delivery", "alice")
	sha1 := e.digest("delivery", 1)
	e.agree("delivery", 1)
	e.send("delivery", "run-old01", "alice", 1, ev(0, "start", "1", "sha", sha1), ev(1, "done", "1", "sha", sha1, "proof", "p"))
	// a new version ends the agreement of the first; the run on the first stays what it was
	v2 := strings.Replace(runPlan, "build", "build well", 1)
	if w := e.share("delivery", "alice", v2, file("plan", "plan.md", v2)); w.Code != http.StatusCreated {
		t.Fatalf("%d", w.Code)
	}
	m := decode(t, e.do("GET", "/api/v1/runs/run-old01", "bob", nil))
	steps := m["steps"].([]any)
	if m["status"] != "running" || steps[0].(map[string]any)["mark"] != "done" || m["version"] != float64(1) {
		t.Fatalf("%v", m)
	}
	// the same run goes on after version 2 was shared: the run stays on the version it began on, and keeps its agreement
	e.send("delivery", "run-old01", "alice", 2, ev(2, "start", "2", "sha", sha1))
	m = decode(t, e.do("GET", "/api/v1/runs/run-old01", "bob", nil))
	steps = m["steps"].([]any)
	if m["version"] != float64(1) || m["status"] != "running" || steps[0].(map[string]any)["mark"] != "done" || steps[1].(map[string]any)["mark"] != "run" {
		t.Fatalf("%v", m)
	}
	if len(m["events"].([]any)) != 3 {
		t.Fatalf("the batch naming version 2 was refused: %v", m["events"])
	}
}

// An owner the server does not know cannot write a run, though her name says she may: the account check stands on its own.
func TestRunEventsNeedAKnownAccountEvenForTheOwner(t *testing.T) {
	e := newEnv(t)
	e.shareRunPlan("ghostly", "alice")
	e.p.store.(*MemoryStore).owners["ghostly"] = "ghost"
	if c := e.send("ghostly", "run-0001", "ghost", 1, ev(0, "notified", "")).Code; c != 403 {
		t.Fatalf("an unknown account that owns the name: %d", c)
	}
	if runs, _ := e.p.store.Runs("", 0); len(runs) != 0 {
		t.Fatalf("%d runs", len(runs))
	}
}

func TestAFullRunIsAnswered413(t *testing.T) {
	e := newEnv(t)
	e.shareRunPlan("delivery", "alice")
	for i := 0; i < maxRunEvents; i += 500 {
		if _, err := e.p.store.AddRunEvents("delivery", "run-0001", 1, "u1", 1, evs(i, 500)); err != nil {
			t.Fatal(err)
		}
	}
	w := e.send("delivery", "run-0001", "alice", 1, ev(maxRunEvents, "notified", ""))
	if m := decode(t, w); w.Code != http.StatusRequestEntityTooLarge || m["reason"] != "full" {
		t.Fatalf("%d %v: a full run says so, so that the client goes on in a new run", w.Code, m)
	} else if m["next"] != float64(maxRunEvents) {
		t.Fatalf("a full run says how many events it holds, so that a lost answer does not double a line: %v", m)
	}
	// the client's new run of the same playbook takes the rest, and both are listed
	if w := e.send("delivery", "run-0002", "alice", 1, ev(0, "notified", "")); w.Code != 200 {
		t.Fatalf("%d", w.Code)
	}
	var mine []map[string]any
	_ = json.Unmarshal(e.do("GET", "/api/v1/playbooks/delivery/runs", "bob", nil).Body.Bytes(), &mine)
	if len(mine) != 2 || mine[0]["events"] != float64(1) || mine[1]["events"] != float64(maxRunEvents) {
		t.Fatalf("%v", mine)
	}
	if c := e.send("delivery", "run-0001", "alice", 1, ev(0, "notified", "")).Code; c == http.StatusRequestEntityTooLarge {
		t.Fatalf("a resend into a full run is refused as too large: %d", c)
	}
}

func TestAStepIsMarkedByTheLineTheFoldCounted(t *testing.T) {
	e := newEnv(t)
	e.shareRunPlan("delivery", "alice")
	sha := e.digest("delivery", 1)
	e.agree("delivery", 1)
	// the condition-free steps: a second `done` after a done is counted (the last proof stands), but a `take` on a done step and a
	// line of a stale agreement and another step text are passed by, and so is who they were
	stale := ev(5, "done", "1", "sha", "other", "sfp", "stale", "by", "mallory", "proof", "old")
	e.send("delivery", "run-who001", "alice", 1,
		ev(0, "start", "1", "sha", sha, "by", "alice-session"),
		ev(1, "start", "1", "sha", sha, "by", "second-starter"),
		ev(2, "done", "1", "sha", sha, "by", "alice-session", "proof", "built"),
		ev(3, "take", "1", "sha", sha, "by", "taker"),
		ev(4, "go", "1", "sha", sha, "by", "goer"),
		stale)
	m := decode(t, e.do("GET", "/api/v1/runs/run-who001", "bob", nil))
	s1 := m["steps"].([]any)[0].(map[string]any)
	if s1["by"] != "alice-session" || s1["at"] != float64(1020) || s1["why"] != "built" {
		t.Fatalf("%v", s1)
	}
	// who has the step after it was started twice: the first start holds it
	e.send("delivery", "run-who002", "alice", 1, ev(0, "start", "1", "sha", sha, "by", "first"), ev(1, "start", "1", "sha", sha, "by", "second"))
	m = decode(t, e.do("GET", "/api/v1/runs/run-who002", "bob", nil))
	if s := m["steps"].([]any)[0].(map[string]any); s["by"] != "first" || m["current_by"] != "first" {
		t.Fatalf("%v", m)
	}
	// a failure is by the line that failed it, and the run is failed by it
	e.send("delivery", "run-who003", "alice", 1, ev(0, "start", "1", "sha", sha, "by", "a"), ev(1, "fail", "1", "sha", sha, "by", "b", "why", "red"),
		ev(2, "done", "1", "sha", "other", "sfp", "stale", "by", "mallory", "proof", "nope"))
	m = decode(t, e.do("GET", "/api/v1/runs/run-who003", "bob", nil))
	if s := m["steps"].([]any)[0].(map[string]any); s["by"] != "b" || m["state"] != "failed" {
		t.Fatalf("%v", m)
	}
}

func TestTheEventsAreSentByTheAccountThatPostedThem(t *testing.T) {
	e := newEnv(t)
	e.shareRunPlan("delivery", "alice")
	e.send("delivery", "run-sent01", "alice", 1, ev(0, "notified", ""), ev(1, "notified", "", "sent_by", "mallory"))
	e.send("delivery", "run-sent01", "bot-alice", 1, ev(1, "notified", ""), ev(2, "notified", ""))
	m := decode(t, e.do("GET", "/api/v1/runs/run-sent01", "bob", nil))
	var by []string
	for _, x := range m["events"].([]any) {
		by = append(by, x.(map[string]any)["sent_by"].(string))
	}
	if !reflect.DeepEqual(by, []string{"alice", "alice", "bot-alice"}) {
		t.Fatalf("sent_by %v: the first account stands for a line sent again, and a body never names it", by)
	}
}

func TestTheListIsCutInTheStoreAndReadsEventsOnce(t *testing.T) {
	e := newEnv(t)
	e.shareRunPlan("delivery", "alice")
	for i := 0; i < 3; i++ {
		e.send("delivery", "run-list-"+strconv.Itoa(i)+"-xx", "alice", 1, ev(0, "notified", ""))
		e.p.store.(*MemoryStore).runs["run-list-"+strconv.Itoa(i)+"-xx"].StartedAt = int64(100 + i)
	}
	counting := &countingStore{Store: e.p.store}
	e.p.store = counting
	var all []map[string]any
	_ = json.Unmarshal(e.do("GET", "/api/v1/runs", "bob", nil).Body.Bytes(), &all)
	if len(all) != 3 || counting.listLimit != maxRunList || counting.eventReads != 0 || counting.bulkReads != 1 {
		t.Fatalf("%d runs, limit %d, %d single reads, %d bulk reads", len(all), counting.listLimit, counting.eventReads, counting.bulkReads)
	}
}

type countingStore struct {
	Store
	listLimit, eventReads, bulkReads int
	runsCalls, pageCalls, bulkIDs    int
}

func (c *countingStore) RunsPage(playbook string, offset, limit int) ([]Run, int, error) {
	c.pageCalls++
	return c.Store.RunsPage(playbook, offset, limit)
}
func (c *countingStore) Runs(playbook string, limit int) ([]Run, error) {
	c.runsCalls++
	c.listLimit = limit
	return c.Store.Runs(playbook, limit)
}
func (c *countingStore) RunEvents(id string) ([]RunEvent, error) {
	c.eventReads++
	return c.Store.RunEvents(id)
}
func (c *countingStore) EventsOfRuns(ids []string) (map[string][]RunEvent, error) {
	c.bulkReads++
	c.bulkIDs += len(ids)
	return c.Store.EventsOfRuns(ids)
}

func TestARunIsReadAgainstTheAgreementOfItsOwnVersion(t *testing.T) {
	e := newEnv(t)
	e.shareRunPlan("delivery", "alice")
	e.agree("delivery", 1)
	v2 := strings.Replace(runPlan, "build", "build well", 1)
	if w := e.share("delivery", "alice", v2, file("plan", "plan.md", v2)); w.Code != http.StatusCreated {
		t.Fatalf("%d", w.Code)
	}
	e.agree("delivery", 2)
	sha2 := e.digest("delivery", 2)
	e.send("delivery", "run-onv2-01", "alice", 2, ev(0, "start", "1", "sha", sha2), ev(1, "done", "1", "sha", sha2, "proof", "p"))
	m := decode(t, e.do("GET", "/api/v1/runs/run-onv2-01", "bob", nil))
	if m["version"] != float64(2) || m["status"] != "running" || m["steps"].([]any)[0].(map[string]any)["mark"] != "done" {
		t.Fatalf("a run on version 2 is read against the agreement of version 2: %v", m)
	}
}

func TestTakeAndFixRoundsInTheMarkerOfAStep(t *testing.T) {
	e := newEnv(t)
	plan := strings.Replace(runPlan, "| 1 | build | alice |", "| 1 | build | alice, bob |", 1)
	if w := e.share("listed", "alice", plan, file("plan", "plan.md", plan)); w.Code != http.StatusCreated {
		t.Fatalf("%d", w.Code)
	}
	sha := e.digest("listed", 1)
	e.agree("listed", 1)
	e.send("listed", "run-take-01", "alice", 1, ev(0, "start", "1", "sha", sha, "by", "a", "as", "alice"), ev(1, "take", "1", "sha", sha, "by", "b", "as", "bob"))
	m := decode(t, e.do("GET", "/api/v1/runs/run-take-01", "bob", nil))
	s1 := m["steps"].([]any)[0].(map[string]any)
	if s1["mark"] != "run" || s1["by"] != "b" || s1["at"] != float64(1010) || m["waiting_since"] != float64(1010) {
		t.Fatalf("the step is the one who took it over, since then: %v %v", s1, m["waiting_since"])
	}
	// a step that failed into another round waits again and is nobody's
	e.send("listed", "run-fix-001", "alice", 1, ev(0, "start", "1", "sha", sha, "by", "a", "as", "alice"), ev(1, "done", "1", "sha", sha, "by", "a", "as", "alice", "proof", "p"),
		ev(2, "start", "2", "sha", sha, "by", "x"), ev(3, "fail", "2", "sha", sha, "by", "x", "why", "red"))
	m = decode(t, e.do("GET", "/api/v1/runs/run-fix-001", "bob", nil))
	s2 := m["steps"].([]any)[1].(map[string]any)
	if s2["mark"] != "wait" || s2["by"] != nil || s2["round"] != float64(1) {
		t.Fatalf("a step that waits again names nobody: %v", s2)
	}
}

func TestABodyOverTheLimitIsAnswered413TooBigAndASmallerOneIsTaken(t *testing.T) {
	e := newEnv(t)
	e.shareRunPlan("delivery", "alice")
	big := func(n int) []map[string]any {
		out := make([]map[string]any, n)
		for i := range out {
			out[i] = ev(i, "done", "1", "proof", strings.Repeat("ж", maxRunLong))
		}
		return out
	}
	w := e.send("delivery", "run-big-001", "alice", 1, big(maxBatch)...) // 500 proofs of 4000 two-byte characters: 4 MB
	if m := decode(t, w); w.Code != http.StatusRequestEntityTooLarge || m["reason"] != "too-big" {
		t.Fatalf("%d %v", w.Code, m)
	}
	if _, err := e.p.store.Run("run-big-001"); err != ErrNotFound {
		t.Fatalf("a refused body made a run: %v", err)
	}
	if w := e.send("delivery", "run-big-001", "alice", 1, big(200)...); w.Code != 200 {
		t.Fatalf("a smaller batch: %d %s", w.Code, w.Body.String()[:80])
	}
}

func TestAPlaybookHoldsAtMostMaxRunsOfRuns(t *testing.T) {
	e := newEnv(t)
	e.shareRunPlan("delivery", "alice")
	e.shareRunPlan("other", "alice")
	for i := 0; i < maxRunsOf; i++ {
		if _, err := e.p.store.AddRunEvents("delivery", "run-many-"+strconv.Itoa(1000+i), 1, "u1", 1, evs(0, 1)); err != nil {
			t.Fatal(err)
		}
	}
	w := e.send("delivery", "run-many-0", "alice", 1, ev(0, "notified", ""))
	if m := decode(t, w); w.Code != http.StatusTooManyRequests || m["reason"] != "too-many-runs" {
		t.Fatalf("%d %v", w.Code, m)
	}
	// a run it already has goes on; another playbook is not touched
	if w := e.send("delivery", "run-many-1000", "alice", 1, ev(1, "notified", "")); w.Code != 200 {
		t.Fatalf("a run of it: %d", w.Code)
	}
	if w := e.send("other", "run-many-0", "alice", 1, ev(0, "notified", "")); w.Code != 200 {
		t.Fatalf("another playbook: %d", w.Code)
	}
}

func TestTheListOfRunsHoldsAtMostMaxRunList(t *testing.T) {
	e := newEnv(t)
	e.shareRunPlan("delivery", "alice")
	for i := 0; i < maxRunList+20; i++ {
		if _, err := e.p.store.AddRunEvents("delivery", "run-list-"+strconv.Itoa(1000+i), 1, "u1", int64(i+1), evs(0, 1)); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"/api/v1/playbooks/delivery/runs", "/api/v1/runs"} {
		var got []map[string]any
		_ = json.Unmarshal(e.do("GET", path, "bob", nil).Body.Bytes(), &got)
		if len(got) != maxRunList {
			t.Fatalf("%s: %d runs", path, len(got))
		}
	}
}

// The list pages: ?limit and ?offset slice it, ?status and ?playbook filter it, X-Total-Count says how many match. Unfiltered, the runs that stand
// come first and then the newest; ?status=active|finished needs the state of each run, which is folded from its events.
func TestRunListPagesAndFilters(t *testing.T) {
	e := newEnv(t)
	e.shareRunPlan("delivery", "alice")
	e.shareRunPlan("other", "alice")
	e.agree("delivery", 1)
	sha := e.digest("delivery", 1)
	done := []map[string]any{ev(0, "start", "1", "sha", sha), ev(1, "done", "1", "sha", sha, "proof", "ok"), ev(2, "start", "2", "sha", sha), ev(3, "done", "2", "sha", sha, "proof", "ok")}
	for i := 0; i < 7; i++ {
		pb, id := "delivery", fmt.Sprintf("run-act%02d", i)
		if i%2 == 1 {
			pb = "other"
		}
		e.send(pb, id, "alice", 1, ev(0, "notified", ""))
		e.p.store.(*MemoryStore).runs[id].StartedAt = int64(1000 + i)
	}
	for i := 0; i < 3; i++ {
		id := fmt.Sprintf("run-fin%02d", i)
		e.send("delivery", id, "alice", 1, done...)
		e.p.store.(*MemoryStore).runs[id].StartedAt = int64(5000 + i) // newer than the active ones
	}
	e.p.store.(*MemoryStore).runs["run-act03"].Phase = PhaseStood
	ids := func(path string) ([]string, string) {
		w := e.do("GET", path, "bob", nil)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		var rows []map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, r := range rows {
			out = append(out, r["id"].(string))
		}
		return out, w.Header().Get("X-Total-Count")
	}
	same := func(got, want []string, what string) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: %v, want %v", what, got, want)
		}
	}
	all, total := ids("/api/v1/runs")
	if len(all) != 10 || total != "" {
		t.Fatalf("the plain list: %d runs, total %q", len(all), total)
	}
	page, total := ids("/api/v1/runs?limit=4&offset=0")
	same(page, []string{"run-act03", "run-fin02", "run-fin01", "run-fin00"}, "first page: the run that stands, then the newest")
	if total != "10" {
		t.Fatalf("total %q", total)
	}
	page, _ = ids("/api/v1/runs?limit=4&offset=4")
	same(page, []string{"run-act06", "run-act05", "run-act04", "run-act02"}, "second page")
	page, _ = ids("/api/v1/runs?limit=4&offset=8")
	same(page, []string{"run-act01", "run-act00"}, "last page")
	if page, _ = ids("/api/v1/runs?limit=4&offset=40"); len(page) != 0 {
		t.Fatalf("past the end: %v", page)
	}
	fin, total := ids("/api/v1/runs?limit=20&status=finished")
	same(fin, []string{"run-fin02", "run-fin01", "run-fin00"}, "finished")
	if total != "3" {
		t.Fatalf("finished total %q", total)
	}
	act, total := ids("/api/v1/runs?limit=3&offset=3&status=active")
	same(act, []string{"run-act04", "run-act02", "run-act01"}, "active, second page of three")
	if total != "7" {
		t.Fatalf("active total %q", total)
	}
	mine, total := ids("/api/v1/runs?limit=20&playbook=other")
	if len(mine) != 3 || total != "3" {
		t.Fatalf("one playbook: %v %q", mine, total)
	}
	if mine, total = ids("/api/v1/runs?limit=20&playbook=other&status=finished"); len(mine) != 0 || total != "0" {
		t.Fatalf("both: %v %q", mine, total)
	}
	for _, bad := range []string{"limit=0", "limit=101", "limit=x", "offset=-1", "limit=5&offset=x", "limit=5&status=any", "limit=5&playbook=Bad_Name"} {
		if w := e.do("GET", "/api/v1/runs?"+bad, "bob", nil); w.Code != 400 {
			t.Fatalf("%s: %d", bad, w.Code)
		}
	}
	if page, total = ids("/api/v1/runs?limit=20&playbook=nobody"); len(page) != 0 || total != "0" {
		t.Fatalf("a playbook with no run: %v %q", page, total)
	}
	if page, total = ids("/api/v1/runs?limit=20&playbook=nobody&status=active"); len(page) != 0 || total != "0" {
		t.Fatalf("a playbook with no run, a state asked: %v %q", page, total)
	}
	if page, total = ids("/api/v1/playbooks/delivery/runs?limit=3"); len(page) != 3 || total != "7" {
		t.Fatalf("a playbook's page: %v %q", page, total)
	}
}

// A page of a long list costs a page: the count and the slice are made on the run rows, and only the rows of the page have their events read.
func TestARunPageReadsTheEventsOfItsOwnRowsOnly(t *testing.T) {
	e := newEnv(t)
	e.shareRunPlan("delivery", "alice")
	ms := e.p.store.(*MemoryStore)
	for i := 0; i < 150; i++ {
		id := fmt.Sprintf("run-many%03d", i)
		e.send("delivery", id, "alice", 1, ev(0, "notified", ""))
		ms.runs[id].StartedAt = int64(1000 + i)
	}
	c := &countingStore{Store: e.p.store}
	e.p.store = c
	w := e.do("GET", "/api/v1/runs?limit=20&offset=120", "bob", nil)
	var rows []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil || w.Code != 200 {
		t.Fatalf("%d %v", w.Code, err)
	}
	if len(rows) != 20 || w.Header().Get("X-Total-Count") != "150" {
		t.Fatalf("%d rows, total %q", len(rows), w.Header().Get("X-Total-Count"))
	}
	if rows[0]["id"] != "run-many029" || rows[19]["id"] != "run-many010" {
		t.Fatalf("the page is the newest first, rows 121 to 140: %v %v", rows[0]["id"], rows[19]["id"])
	}
	if c.runsCalls != 0 || c.pageCalls != 1 || c.bulkIDs != 20 {
		t.Fatalf("the whole list was read: %d full reads, %d page reads, events of %d runs", c.runsCalls, c.pageCalls, c.bulkIDs)
	}
	// the list of playbooks counts runs in the store, it does not load them
	c.runsCalls, c.bulkIDs = 0, 0
	w = e.do("GET", "/api/v1/playbooks", "bob", nil)
	var pbs []map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &pbs)
	if len(pbs) != 1 || pbs[0]["runs"] != float64(150) || c.runsCalls != 0 || c.bulkIDs != 0 {
		t.Fatalf("%v: %d full reads, events of %d runs", pbs, c.runsCalls, c.bulkIDs)
	}
}

// The list of playbooks carries what a search and a sort need: the title, the goal and how many runs each has.
func TestPlaybookListHasTitleGoalAndRunCount(t *testing.T) {
	e := newEnv(t)
	e.shareRunPlan("delivery", "alice")
	e.shareRunPlan("other", "alice")
	e.send("delivery", "run-aaaa1", "alice", 1, ev(0, "notified", ""))
	e.send("delivery", "run-aaaa2", "alice", 1, ev(0, "notified", ""))
	var rows []map[string]any
	if err := json.Unmarshal(e.do("GET", "/api/v1/playbooks", "bob", nil).Body.Bytes(), &rows); err != nil || len(rows) != 2 {
		t.Fatalf("%v %d", err, len(rows))
	}
	by := map[string]map[string]any{}
	for _, r := range rows {
		by[r["name"].(string)] = r
	}
	if by["delivery"]["title"] != "t" || by["delivery"]["goal"] != "g" || by["delivery"]["runs"] != float64(2) || by["other"]["runs"] != float64(0) {
		t.Fatalf("%v", by)
	}
}

func TestARunNamesTheOlderAndTheNewerRunOfItsPlaybook(t *testing.T) {
	e := newEnv(t)
	e.shareRunPlan("delivery", "alice")
	e.shareRunPlan("other", "alice")
	for i, c := range []struct{ pb, run string }{{"delivery", "run-pn-aaa1"}, {"other", "run-pn-bbb1"}, {"delivery", "run-pn-ccc1"}, {"delivery", "run-pn-ddd1"}} {
		e.send(c.pb, c.run, "alice", 1, ev(0, "notified", ""))
		e.p.store.(*MemoryStore).runs[c.run].StartedAt = int64(100 + i)
	}
	cases := []struct{ run, prev, next string }{
		{"run-pn-aaa1", "", "run-pn-ccc1"}, // the oldest of its playbook: no older run; the run of another playbook is not its neighbour
		{"run-pn-ccc1", "run-pn-aaa1", "run-pn-ddd1"},
		{"run-pn-ddd1", "run-pn-ccc1", ""},
		{"run-pn-bbb1", "", ""},
	}
	for _, c := range cases {
		m := decode(t, e.do("GET", "/api/v1/runs/"+c.run, "bob", nil))
		prev, _ := m["prev_run"].(string)
		next, _ := m["next_run"].(string)
		if prev != c.prev || next != c.next {
			t.Fatalf("%s: prev %q next %q, want %q %q", c.run, prev, next, c.prev, c.next)
		}
	}
}

// the runs the list tests use: id, playbook, who began it, when, and the lines that make its state
func (e *env) seedRunList(t *testing.T) (sha string) {
	t.Helper()
	e.shareRunPlan("delivery", "alice")
	e.shareRunPlan("other", "alice")
	e.agree("delivery", 1)
	e.agree("other", 1)
	sha = e.digest("delivery", 1)
	return sha
}

func TestRunListFiltersAndSorts(t *testing.T) {
	e := newEnv(t)
	e.p.clock = func() time.Time { return time.Unix(10000, 0) } // the seeds are of the first hours of the epoch: none of them is a week old
	sha := e.seedRunList(t)
	osha := e.digest("other", 1)
	done := func(s string) []map[string]any {
		return []map[string]any{ev(0, "start", "1", "sha", s), ev(1, "done", "1", "sha", s, "proof", "ok"), ev(2, "start", "2", "sha", s), ev(3, "done", "2", "sha", s, "proof", "ok")}
	}
	type seed struct {
		pb, id, by string
		at, last   int64
		lines      []map[string]any
	}
	for _, c := range []seed{
		{"delivery", "run-lst-aa01", "alice", 1000, 1500, done(sha)},                          // finished, 500 s
		{"delivery", "run-lst-bb02", "alice", 2000, 9000, done(sha)},                          // finished, 7000 s
		{"other", "run-lst-cc03", "bob", 3000, 3100, []map[string]any{ev(0, "notified", "")}}, // active
		{"delivery", "run-lst-dd04", "bob", 4000, 4100, []map[string]any{ev(0, "start", "1", "sha", sha)}},
		{"other", "run-lst-ee05", "alice", 5000, 5200, done(osha)},
	} {
		e.send(c.pb, c.id, "alice", 1, c.lines...)
		r := e.p.store.(*MemoryStore).runs[c.id]
		r.StartedAt, r.StartedBy, r.LastAt = c.at, c.by, c.last
	}
	e.p.store.(*MemoryStore).runs["run-lst-dd04"].Phase = PhaseStood
	ids := func(q string) ([]string, string) {
		t.Helper()
		if !strings.Contains(q, "limit=") {
			q = "limit=50&" + q
		}
		w := e.do("GET", "/api/v1/runs?"+q, "bob", nil)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", q, w.Code, w.Body.String())
		}
		var rows []map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, r := range rows {
			out = append(out, r["id"].(string))
		}
		return out, w.Header().Get("X-Total-Count")
	}
	same := func(q string, want ...string) {
		t.Helper()
		if want == nil {
			want = []string{}
		}
		if got, _ := ids(q); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: %v, want %v", q, got, want)
		}
	}
	same("sort=start", "run-lst-ee05", "run-lst-dd04", "run-lst-cc03", "run-lst-bb02", "run-lst-aa01")
	same("sort=start&order=asc", "run-lst-aa01", "run-lst-bb02", "run-lst-cc03", "run-lst-dd04", "run-lst-ee05")
	same("sort=activity", "run-lst-bb02", "run-lst-ee05", "run-lst-dd04", "run-lst-cc03", "run-lst-aa01")
	same("sort=playbook", "run-lst-dd04", "run-lst-bb02", "run-lst-aa01", "run-lst-ee05", "run-lst-cc03")
	same("sort=playbook&order=desc", "run-lst-ee05", "run-lst-cc03", "run-lst-dd04", "run-lst-bb02", "run-lst-aa01")
	same("sort=status", "run-lst-dd04", "run-lst-cc03", "run-lst-ee05", "run-lst-bb02", "run-lst-aa01") // stands, goes on, then the ended
	same("sort=duration&status=finished", "run-lst-bb02", "run-lst-aa01", "run-lst-ee05")
	same("sort=duration&order=asc&status=finished", "run-lst-ee05", "run-lst-aa01", "run-lst-bb02")
	same("status=finished", "run-lst-ee05", "run-lst-bb02", "run-lst-aa01")
	same("status=active", "run-lst-dd04", "run-lst-cc03")
	same("status=waiting", "run-lst-dd04", "run-lst-cc03") // the one that stands and the one whose step waits for its role
	same("awaited=approver", "run-lst-dd04")
	folds, _ := e.p.store.RunFolds("")
	role := folds["run-lst-cc03"].Awaits
	if role == "" || role == "approver" {
		t.Fatalf("a step that waits names its role: %q", role)
	}
	same("awaited="+role, "run-lst-cc03")
	same("awaited=" + role + "&status=finished")
	same("started_by=bob", "run-lst-dd04", "run-lst-cc03")
	same("started_by=bob&status=finished")
	same("playbook=other&status=finished", "run-lst-ee05")
	same("since=2000&until=4000&sort=start&order=asc", "run-lst-bb02", "run-lst-cc03", "run-lst-dd04")
	same("since=4001", "run-lst-ee05")
	same("until=999")
	if _, total := ids("status=finished&started_by=alice"); total != "3" {
		t.Fatalf("total %q", total)
	}
	if got, total := ids("status=finished&limit=1&offset=1&sort=start"); !reflect.DeepEqual(got, []string{"run-lst-bb02"}) || total != "3" {
		t.Fatalf("page: %v %q", got, total)
	}
	for _, bad := range []string{"sort=name", "sort=", "order=up", "order=", "status=any", "status=me", "started_by=", "started_by=a%20b", "started_by=a%27%3Bdrop", "awaited=", "awaited=x%20y",
		"since=0", "since=-1", "since=x", "until=x", "since=9&until=3", "since=99999999999999999999", "sort=start%3Bx"} {
		if w := e.do("GET", "/api/v1/runs?"+bad, "bob", nil); w.Code != 400 {
			t.Fatalf("%s: %d", bad, w.Code)
		}
	}
}

func TestRunListAwaitedAndTheKeptFold(t *testing.T) {
	e := newEnv(t)
	sha := e.seedRunList(t)
	e.send("delivery", "run-awt-aa01", "alice", 1, ev(0, "start", "1", "sha", sha), ev(1, "done", "1", "sha", sha, "proof", "ok"), ev(2, "start", "2", "sha", sha), ev(3, "done", "2", "sha", sha, "proof", "ok"))
	e.send("delivery", "run-awt-bb02", "alice", 1, ev(0, "start", "1", "sha", sha))
	counting := &countingStore{Store: e.p.store}
	e.p.store = counting
	get := func(q string) []string {
		t.Helper()
		w := e.do("GET", "/api/v1/runs?"+q, "bob", nil)
		if w.Code != 200 {
			t.Fatalf("%s %d %s", q, w.Code, w.Body.String())
		}
		var rows []map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &rows)
		out := []string{}
		for _, r := range rows {
			out = append(out, r["id"].(string))
		}
		return out
	}
	// who is awaited: the one that has a step is the role the plan names, or the session that holds it
	got := get("awaited=nobody-at-all")
	if len(got) != 0 {
		t.Fatalf("%v", got)
	}
	if got = get("status=active"); len(got) != 1 || got[0] != "run-awt-bb02" {
		t.Fatalf("%v", got)
	}
	reads := counting.bulkIDs
	if reads != 3 { // both runs to fold them, then the one run on the page
		t.Fatalf("the first list reads the events of both runs: %d", reads)
	}
	// the second list reads no event: the folds are kept
	_ = get("status=finished")
	_ = get("status=active&sort=status")
	if counting.bulkIDs != reads+2 { // only the page's own rows are shown from their events
		t.Fatalf("the kept folds were not used: %d reads, was %d", counting.bulkIDs, reads)
	}
	folds, _ := e.p.store.RunFolds("")
	if len(folds) != 2 || folds["run-awt-aa01"].State != "done" || folds["run-awt-bb02"].State != "running" {
		t.Fatalf("%v", folds)
	}
	// a line added to a run makes its kept fold stale: it is read again
	e.send("delivery", "run-awt-bb02", "alice", 1, ev(1, "done", "1", "sha", sha, "proof", "ok"), ev(2, "start", "2", "sha", sha), ev(3, "done", "2", "sha", sha, "proof", "ok"))
	if got = get("status=active"); len(got) != 0 {
		t.Fatalf("a run that ended is not active: %v", got)
	}
	f := foldOf(Run{Events: 3}, RunView{State: "running", CurrentWho: "builder"})
	if !f.Waiting || f.Awaits != "builder" {
		t.Fatalf("%v", f)
	}
	if f = foldOf(Run{}, RunView{State: "running", CurrentBy: "sess-1", CurrentWho: "builder"}); f.Waiting || f.Awaits != "" {
		t.Fatalf("%v", f)
	}
	if f = foldOf(Run{}, RunView{State: PhaseRequested}); !f.Waiting || f.Awaits != "approver" {
		t.Fatalf("%v", f)
	}
	if f = foldOf(Run{}, RunView{State: PhaseQueued}); !f.Waiting || f.Awaits != "" {
		t.Fatalf("%v", f)
	}
	if f = foldOf(Run{}, RunView{State: "done"}); f.Waiting || f.Awaits != "" {
		t.Fatalf("%v", f)
	}
	if foldKey(Run{Events: 3, Phase: "x", LastAt: 9}, "") == foldKey(Run{Events: 4, Phase: "x", LastAt: 9}, "") || foldKey(Run{Phase: "a"}, "") == foldKey(Run{Phase: "b"}, "") || foldKey(Run{LastAt: 1}, "") == foldKey(Run{LastAt: 2}, "") || foldKey(Run{}, "d1") == foldKey(Run{}, "d2") {
		t.Fatal("the key must change with the lines, the phase and the last line")
	}
	// ranks: what stands comes before what waits, before what goes on, before what ended
	order := []RunFold{{State: PhaseStood}, {State: PhaseRequested}, {State: PhaseQueued}, {State: "running", Waiting: true}, {State: "running"}, {State: "failed"}, {State: "stopped"}, {State: "done"}, {State: PhaseDeclined}, {State: PhaseLapsed}}
	for i := 1; i < len(order); i++ {
		if statusRank(order[i-1]) >= statusRank(order[i]) {
			t.Fatalf("rank %d: %v", i, order[i])
		}
	}
}

// a store whose reads of the agreements fail while `down` is set
type flakyStore struct {
	Store
	down bool
}

func (f *flakyStore) Agreements(playbook string) ([]Agreement, error) {
	if f.down {
		return nil, errors.New("the database is busy")
	}
	return f.Store.Agreements(playbook)
}

func TestTheKeptFoldNeverKeepsAWrongState(t *testing.T) {
	e := newEnv(t)
	e.shareRunPlan("delivery", "alice")
	sha := e.digest("delivery", 1)
	all := []map[string]any{ev(0, "start", "1", "sha", sha), ev(1, "done", "1", "sha", sha, "proof", "ok"), ev(2, "start", "2", "sha", sha), ev(3, "done", "2", "sha", sha, "proof", "ok")}
	e.send("delivery", "run-heal-aa01", "alice", 1, all...) // marked to the end before the version was agreed: it reads as running
	ids := func(q string) []string {
		t.Helper()
		w := e.do("GET", "/api/v1/runs?limit=50&"+q, "bob", nil)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", q, w.Code, w.Body.String())
		}
		var rows []map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &rows)
		out := []string{}
		for _, r := range rows {
			out = append(out, r["id"].(string))
		}
		return out
	}
	if got := ids("status=finished"); len(got) != 0 {
		t.Fatalf("a run with no agreement is not finished: %v", got)
	}
	e.agree("delivery", 1)
	if got := ids("status=finished"); !reflect.DeepEqual(got, []string{"run-heal-aa01"}) {
		t.Fatalf("after the agreement the run is finished: %v", got)
	}
	if got := ids("status=active"); len(got) != 0 {
		t.Fatalf("and no longer active: %v", got)
	}
	// a read that fails while the list is made keeps nothing: the list is served and the next one folds again
	e2 := newEnv(t)
	e2.shareRunPlan("delivery", "alice")
	e2.agree("delivery", 1)
	sha2 := e2.digest("delivery", 1)
	e2.send("delivery", "run-heal-bb02", "alice", 1, ev(0, "start", "1", "sha", sha2), ev(1, "done", "1", "sha", sha2, "proof", "ok"), ev(2, "start", "2", "sha", sha2), ev(3, "done", "2", "sha", sha2, "proof", "ok"))
	flaky := &flakyStore{Store: e2.p.store, down: true}
	e2.p.store = flaky
	if w := e2.do("GET", "/api/v1/runs?status=active", "bob", nil); w.Code != 200 {
		t.Fatalf("a failed cache must not fail the list: %d", w.Code)
	}
	if folds, _ := flaky.Store.RunFolds(""); len(folds) != 0 {
		t.Fatalf("a fold made from a failed read was kept: %v", folds)
	}
	flaky.down = false
	w := e2.do("GET", "/api/v1/runs?status=finished", "bob", nil)
	var rows []map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &rows)
	if len(rows) != 1 {
		t.Fatalf("the run is finished once the read works: %s", w.Body.String())
	}
}

func TestARunNamesItsNeighboursWithoutReadingTheOthers(t *testing.T) {
	m := NewMemoryStore()
	for i, id := range []string{"run-nb-aaa1", "run-nb-bbb1", "run-nb-ccc1", "run-nb-ccc0"} {
		if _, err := m.AddRunEvents("pb", id, 1, "u1", int64(100+i/3), evs(0, 1)); err != nil { // the last two began in the same second
			t.Fatal(err)
		}
	}
	m.runs["run-nb-ccc1"].StartedAt, m.runs["run-nb-ccc0"].StartedAt = 101, 101
	// order, newest first: ccc0, ccc1 (same second: the id), then bbb1/aaa1 at 100
	prev, next, err := m.RunNeighbours("pb", "run-nb-ccc1", 101)
	if err != nil || prev == "" || next != "run-nb-ccc0" {
		t.Fatalf("%q %q %v", prev, next, err)
	}
	if prev, next, _ = m.RunNeighbours("pb", "run-nb-ccc0", 101); prev != "run-nb-ccc1" || next != "" {
		t.Fatalf("%q %q", prev, next)
	}
	if prev, next, _ = m.RunNeighbours("other", "run-nb-ccc0", 101); prev != "" || next != "" {
		t.Fatalf("another playbook: %q %q", prev, next)
	}
}

func TestAwaitedMatchesOneOfSeveralPerformersOnlyWhileTheRunWaits(t *testing.T) {
	runs := []Run{{ID: "r1", Playbook: "pb", StartedAt: 1}, {ID: "r2", Playbook: "pb", StartedAt: 2}, {ID: "r3", Playbook: "pb", StartedAt: 3}}
	folds := map[string]RunFold{
		"r1": foldOf(runs[0], RunView{State: "running", CurrentWho: "alice, bob"}),
		"r2": foldOf(runs[1], RunView{State: "running", CurrentWho: "carol", CurrentBy: "sess-1"}), // held: nobody is awaited
		"r3": foldOf(runs[2], RunView{State: "running", CurrentWho: "bob"}),
	}
	ids := func(who string) []string {
		out := []string{}
		for _, r := range selectRuns(runs, folds, runPaging{status: "all", awaited: who, sort: "start", order: "asc"}, "", 0) {
			out = append(out, r.ID)
		}
		return out
	}
	if got := ids("alice"); !reflect.DeepEqual(got, []string{"r1"}) {
		t.Fatalf("alice: %v", got)
	}
	if got := ids("bob"); !reflect.DeepEqual(got, []string{"r1", "r3"}) {
		t.Fatalf("bob: %v", got)
	}
	if got := ids("sess-1"); len(got) != 0 {
		t.Fatalf("a held step awaits nobody: %v", got)
	}
	if got := ids("ali"); len(got) != 0 {
		t.Fatalf("a part of a name is not the name: %v", got)
	}
}

func TestStartedByIsAskedByLoginAndAnApiErrorIsNotAnEmptyList(t *testing.T) {
	e := newEnv(t)
	e.shareRunPlan("delivery", "alice")
	e.send("delivery", "run-who-aa01", "alice", 1, ev(0, "notified", ""))
	e.send("delivery", "run-who-bb02", "alice", 1, ev(0, "notified", ""))
	ms := e.p.store.(*MemoryStore)
	ms.runs["run-who-aa01"].StartedBy = "id-carol"
	ms.runs["run-who-bb02"].StartedBy = "id-dave"
	srv := e.p.API.(fakeAPI).srv
	srv.users["id-carol"], srv.users["id-dave"] = "carol", "dave"
	srv.failing = map[string]bool{"erin": true}
	get := func(q string) (int, []map[string]any) {
		w := e.do("GET", "/api/v1/runs?"+q, "bob", nil)
		var rows []map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &rows)
		return w.Code, rows
	}
	if code, rows := get("started_by=carol"); code != 200 || len(rows) != 1 || rows[0]["id"] != "run-who-aa01" {
		t.Fatalf("by login: %d %v", code, rows)
	}
	if code, rows := get("started_by=id-dave"); code != 200 || len(rows) != 1 || rows[0]["id"] != "run-who-bb02" {
		t.Fatalf("by id: %d %v", code, rows)
	}
	if code, rows := get("started_by=nobody"); code != 200 || len(rows) != 0 {
		t.Fatalf("an unknown login finds nothing: %d %v", code, rows)
	}
	if code, _ := get("started_by=erin"); code != 502 {
		t.Fatalf("a failed lookup is an error, not an empty list: %d", code)
	}
}

func TestTheDefaultOrderFloatsARunByItsFoldedStateNotItsPhase(t *testing.T) {
	runs := []Run{{ID: "r-old", Playbook: "pb", StartedAt: 1, Phase: PhaseStood}, {ID: "r-new", Playbook: "pb", StartedAt: 2}, {ID: "r-std", Playbook: "pb", StartedAt: 0}}
	folds := map[string]RunFold{"r-old": {State: "done"}, "r-new": {State: "running"}, "r-std": {State: PhaseStood}}
	var got []string
	for _, r := range selectRuns(runs, folds, runPaging{status: "all"}, "", 0) {
		got = append(got, r.ID)
	}
	if !reflect.DeepEqual(got, []string{"r-std", "r-new", "r-old"}) {
		t.Fatalf("%v", got)
	}
}
