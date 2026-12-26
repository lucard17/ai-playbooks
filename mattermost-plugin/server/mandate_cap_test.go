package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// D78: the mandate of a run begun without a go card lives as long as the step in hand — its own `within:` counted from the
// moment the step was taken, else two hours — and no longer than the agreement or the grant it comes from.

type capEnv struct {
	*mandateEnv
	latest  Version
	vi      *verInfo
	digest  string
	values  map[string]string
	standID int64
	grantID int64
}

func newCapEnv(t *testing.T) *capEnv {
	m := newMandateEnv(t)
	concept := strings.Replace(mandatePlan, "## Proposal",
		"autorun:\n  by:     deployer\n  values: PIN matches /[0-9a-f]+/\n  limit:  3 per 1d\n  go:     none\n  term:   2d\n\n## Proposal", 1)
	concept = strings.Replace(concept, "step 0100-deploy\n  who:     deployer\n", "step 0100-deploy\n  who:     deployer\n  within:  30m\n", 1)
	values := map[string]string{"PIN": "3ec003bbc"}
	text, ok := Assemble(concept, valuesEnv(values), nil, m.name)
	if !ok {
		t.Fatal("the concept does not assemble")
	}
	w := m.do("POST", "/api/v1/playbooks/"+m.name+"/versions", "bot-alice", map[string]any{"text": text, "structure": "{}",
		"files": []map[string]any{file("concept", "plans/roll/plan.md", concept), file("values", "runs/v.env", valuesEnv(values))}})
	if w.Code != http.StatusCreated && w.Code != http.StatusOK {
		t.Fatalf("share: %d %s", w.Code, w.Body.String())
	}
	vs, _ := m.p.store.Versions(m.name)
	latest := vs[len(vs)-1]
	vi, err := m.p.verInfo(latest)
	if err != nil {
		t.Fatal(err)
	}
	digest, _ := m.p.VersionDigest(latest)
	e := &capEnv{mandateEnv: m, latest: latest, vi: vi, digest: digest, values: values}
	// the grant must be younger than every version of the playbook (an edit after it would withdraw it), so the clock moves to real time
	wall := time.Now().Unix()
	m.now = time.Unix(wall+60, 0)
	st := &Standing{Playbook: m.name, Digest: vi.conceptDigest, GivenBy: "alice", GivenAt: wall, Record: "rec-st-1", Card: "card-st-1", TermSecs: 2 * 86400}
	if err := m.p.store.AddStanding(st); err != nil {
		t.Fatal(err)
	}
	e.standID = st.ID
	g := &Grant{Role: "carol-builder", Kind: "names", Value: m.name, GivenBy: "alice", GivenAt: wall, Record: "rec-g-1", Card: "card-g-1", TermSecs: 2 * 86400,
		Items: []GrantItem{{Playbook: m.name, Digest: vi.conceptDigest}}}
	if err := m.p.store.AddGrant(g); err != nil {
		t.Fatal(err)
	}
	e.grantID = g.ID
	return e
}

// run makes a go-none run (under the standing agreement or under the grant) with the marks given; a mark's TS is as the test set it.
func (e *capEnv) run(id string, grant bool, evs ...RunEvent) {
	e.t.Helper()
	now := e.now.Unix()
	r := Run{ID: id, Playbook: e.name, Version: e.latest.N, StartedAt: now - 3*86400, StartedBy: "bot-alice", Phase: PhaseRunning, Trigger: "autorun",
		RequestedBy: "bot-alice", Values: e.values, Digest: e.digest, Thread: "thread1", Channel: "chan1", StandingID: e.standID}
	if grant {
		r.StandingID, r.GrantID, r.RequestedBy = 0, e.grantID, "carol-builder"
	}
	first := RunEvent{T: "t", TS: float64(r.StartedAt), Ev: "run-requested", By: "bot-alice", Origin: OriginPlugin}
	if err := e.p.store.CreateRequest(r, first, RequestLimit{}); err != nil {
		e.t.Fatal(err)
	}
	for i, ev := range evs {
		ev.SHA, ev.T, ev.Origin, ev.SID, ev.By = e.digest, "t", OriginPlugin, fmt.Sprintf("sid-%d", i), "deployer"
		if _, err := e.p.store.AppendMark(id, now, func(run Run, list []RunEvent, ags []Agreement) (MarkDecision, error) {
			return MarkDecision{Event: ev}, nil
		}); err != nil {
			e.t.Fatal(err)
		}
	}
}

func (e *capEnv) at(ago int64) float64 { return float64(e.now.Unix() - ago) }

func utc(ts float64) string { return time.Unix(int64(ts), 0).UTC().Format("2006-01-02 15:04 UTC") }

func TestMandateOfAGoNoneRunLivesAsLongAsTheStep(t *testing.T) {
	for _, grant := range []bool{false, true} {
		kind := map[bool]string{false: "standing", true: "grant"}[grant]
		t.Run(kind, func(t *testing.T) {
			e := newCapEnv(t)
			id := "run-00000000ca01"
			// within 30m: 29 minutes after the step was taken
			e.run(id, grant, RunEvent{Ev: "start", Step: "0100-deploy", TS: e.at(29 * 60)})
			w, got := e.get("deployer", mandateDeployCmd, id)
			if w.Code != http.StatusOK || got["ok"] != true || got["step"] != "0100-deploy" {
				t.Fatalf("%s: 29 min into a 30m step: %d %v", kind, w.Code, got)
			}
			// 31 minutes
			id2 := "run-00000000ca02"
			started := e.at(31 * 60)
			e.run(id2, grant, RunEvent{Ev: "start", Step: "0100-deploy", TS: started})
			w, got = e.get("deployer", mandateDeployCmd, id2)
			want := "the mandate of step 0100-deploy ended at " + utc(started+30*60) + " (within 30m from its start at " + utc(started) + ")"
			if w.Code != http.StatusOK || got["ok"] != false || got["why"] != want || got["step"] != "0100-deploy" || got["run"] != id2 {
				t.Fatalf("%s: 31 min into a 30m step: %d %v, want %q", kind, w.Code, got, want)
			}
			// a step without within: two hours
			id3 := "run-00000000ca03"
			e.run(id3, grant, RunEvent{Ev: "done", Step: "0100-deploy", TS: e.at(5 * 3600)}, RunEvent{Ev: "start", Step: "0200-roll", TS: e.at(2*3600 - 60)})
			w, got = e.get("deployer", "ansible-playbook deploy-instances.yml -i inventories/hosts.ini --limit staging -e app_version=3ec003bbc", id3)
			if w.Code != http.StatusOK || got["ok"] != true || got["step"] != "0200-roll" {
				t.Fatalf("%s: 1h59 into a step without within: %d %v", kind, w.Code, got)
			}
			id4 := "run-00000000ca04"
			started = e.at(2*3600 + 60)
			e.run(id4, grant, RunEvent{Ev: "done", Step: "0100-deploy", TS: e.at(5 * 3600)}, RunEvent{Ev: "start", Step: "0200-roll", TS: started})
			w, got = e.get("deployer", "ansible-playbook deploy-instances.yml -i inventories/hosts.ini --limit staging -e app_version=3ec003bbc", id4)
			want = "the mandate of step 0200-roll ended at " + utc(started+2*3600) + " (within 2h from its start at " + utc(started) + ")"
			if w.Code != http.StatusOK || got["ok"] != false || got["why"] != want || got["step"] != "0200-roll" {
				t.Fatalf("%s: 2h01 into a step without within: %d %v, want %q", kind, w.Code, got, want)
			}
		})
	}
}

func TestMandateCoveredTextNamesTheEndOfTheCap(t *testing.T) {
	e := newCapEnv(t)
	started := e.at(10 * 60)
	e.run("run-00000000ca05", false, RunEvent{Ev: "start", Step: "0100-deploy", TS: started})
	_, got := e.get("deployer", mandateDeployCmd, "run-00000000ca05")
	tail := "; the step's mandate ends at " + utc(started+30*60) + " (within 30m)"
	if why, _ := got["why"].(string); got["ok"] != true || !strings.HasSuffix(why, ": step's command"+tail) {
		t.Fatalf("the cap's end in the covered text: %v, want the suffix %q", got, tail)
	}
}

func TestMandateCapOfARecoveryStep(t *testing.T) {
	e := newCapEnv(t)
	fail := []RunEvent{{Ev: "start", Step: "0100-deploy", TS: e.at(4 * 3600)}, {Ev: "fail", Step: "0100-deploy", TS: e.at(3 * 3600), Why: "the deploy failed"}}
	cmd := "ansible-playbook deploy-main.yml --tags rollback"
	e.run("run-00000000ca06", false, append(fail, RunEvent{Ev: "start", Step: "0900-rollback", TS: e.at(119 * 60)})...)
	if _, got := e.get("deployer", cmd, "run-00000000ca06"); got["ok"] != true || got["step"] != "0900-rollback" {
		t.Fatalf("a recovery step taken 119 min ago: %v", got)
	}
	started := e.at(121 * 60)
	e.run("run-00000000ca07", false, append(fail, RunEvent{Ev: "start", Step: "0900-rollback", TS: started})...)
	_, got := e.get("deployer", cmd, "run-00000000ca07")
	want := "the mandate of step 0900-rollback ended at " + utc(started+2*3600) + " (within 2h from its start at " + utc(started) + ")"
	if got["ok"] != false || got["why"] != want {
		t.Fatalf("a recovery step taken 121 min ago: %v, want %q", got, want)
	}
}

func TestMandateCapCountsFromTheLatestTake(t *testing.T) {
	e := newCapEnv(t)
	// the step was taken 3h ago and taken again 10 min ago (it was put back to wait in between): the second mark is the start
	again := []RunEvent{{Ev: "start", Step: "0100-deploy", TS: e.at(3 * 3600)}, {Ev: "wait", Step: "0100-deploy", TS: e.at(2 * 3600), Why: "not now"},
		{Ev: "start", Step: "0100-deploy", TS: e.at(10 * 60)}}
	e.run("run-00000000ca08", false, again...)
	if _, got := e.get("deployer", mandateDeployCmd, "run-00000000ca08"); got["ok"] != true {
		t.Fatalf("taken again 10 min ago: %v", got)
	}
}

func TestMandateOfAStepNotYetTakenIsCountedFromWhenItWasReady(t *testing.T) {
	e := newCapEnv(t)
	// 0100-deploy has within 30m; it never began, and the run began 3 days ago: ready since the run's start
	e.run("run-00000000ca09", false)
	_, got := e.get("deployer", mandateDeployCmd, "run-00000000ca09")
	ready := float64(e.now.Unix() - 3*86400)
	want := "the mandate of step 0100-deploy ended at " + utc(ready+30*60) + " (within 30m from the moment it was ready at " + utc(ready) + ")"
	if got["ok"] != false || got["why"] != want {
		t.Fatalf("a step ready for 3 days, never taken: %v, want %q", got, want)
	}
	// 0200-roll has no within: ready since 0100 was done
	roll := "ansible-playbook deploy-instances.yml -i inventories/hosts.ini --limit staging -e app_version=3ec003bbc"
	e.run("run-00000000ca0b", false, RunEvent{Ev: "done", Step: "0100-deploy", TS: e.at(3 * 3600)})
	ready = e.at(3 * 3600)
	_, got = e.get("deployer", roll, "run-00000000ca0b")
	want = "the mandate of step 0200-roll ended at " + utc(ready+2*3600) + " (within 2h from the moment it was ready at " + utc(ready) + ")"
	if got["ok"] != false || got["why"] != want {
		t.Fatalf("a step ready 3h ago, never taken: %v, want %q", got, want)
	}
	e.run("run-00000000ca0c", false, RunEvent{Ev: "done", Step: "0100-deploy", TS: e.at(3600)})
	_, got = e.get("deployer", roll, "run-00000000ca0c")
	if got["ok"] != true || got["step"] != "0200-roll" || !strings.Contains(got["why"].(string), "; the step's mandate ends at "+utc(e.at(3600)+2*3600)+" (within 2h)") {
		t.Fatalf("a step ready 1h ago, never taken: %v", got)
	}
	// a wait mark moves the start: waited again 10 minutes ago, 0100 within 30m
	e.run("run-00000000ca0d", false, RunEvent{Ev: "wait", Step: "0100-deploy", TS: e.at(10 * 60), Why: "not now"})
	if _, got := e.get("deployer", mandateDeployCmd, "run-00000000ca0d"); got["ok"] != true {
		t.Fatalf("waited 10 min ago: %v", got)
	}
}

func TestMandateGoCardRunIsNotCapped(t *testing.T) {
	m := newMandateEnv(t)
	id := "run-00000000ca0a"
	m.newRun(id, PhaseRunning, "alice", mandateNow, RunEvent{Ev: "start", Step: "0100-deploy", TS: float64(mandateNow - 3*3600)})
	if _, got := m.get("deployer", "ansible-playbook deploy-main.yml -e app_version=3ec003bbc", id); got["ok"] != true {
		t.Fatalf("a go-card run, step taken 3h ago, go fresh: %v", got)
	}
}
