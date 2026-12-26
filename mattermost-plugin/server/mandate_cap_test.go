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

// capRunAge is how long ago the runs of these tests began: older than any cap, so a start that is not counted from a mark is refused.
const capRunAge = 20 * 86400

type capEnv struct {
	*mandateEnv
	latest  Version
	vi      *verInfo
	digest  string
	values  map[string]string
	standID int64
	grantID int64
	// noStart makes the next run begin at time 0, as a run whose start was lost does.
	noStart bool
}

func newCapEnv(t *testing.T) *capEnv { return newCapEnvTerm(t, 7*86400) }

// newCapEnvTerm is newCapEnv with the term of the standing agreement given in seconds.
func newCapEnvTerm(t *testing.T, term int64) *capEnv { return newCapEnvOn(t, term, mandatePlan) }

// newCapEnvOn is newCapEnvTerm over another plan (the edits of the steps of mandatePlan do not match elsewhere).
func newCapEnvOn(t *testing.T, term int64, plan string) *capEnv {
	m := newMandateEnv(t)
	concept := strings.Replace(plan, "## Proposal",
		"autorun:\n  by:     deployer\n  values: PIN matches /[0-9a-f]+/\n  limit:  3 per 1d\n  go:     none\n  term:   7d\n\n## Proposal", 1)
	concept = strings.Replace(concept, "step 0100-deploy\n  who:     deployer\n", "step 0100-deploy\n  who:     deployer\n  within:  30m\n", 1)
	concept = strings.Replace(concept, "step 0400-mark\n  who:     deployer\n", "step 0400-mark\n  who:     deployer\n  within:  10d\n", 1)
	concept = strings.Replace(concept, "ensure   the roll exits 0\n  else     run 0900-rollback", "ensure   the roll exits 0\n  else     rollback (undo the roll)", 1)
	concept = strings.Replace(concept, "ensure   the service answers\n  else     stop", "ensure   the service answers\n  else     fix 2", 1)
	values := map[string]string{"PIN": "3ec003bbc"}
	if plan != mandatePlan { // a plan that does not use the pin
		values = map[string]string{}
		concept = strings.Replace(concept, "  values: PIN matches /[0-9a-f]+/\n", "", 1)
	}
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
	st := &Standing{Playbook: m.name, Digest: vi.conceptDigest, GivenBy: "alice", GivenAt: wall, Record: "rec-st-1", Card: "card-st-1", TermSecs: term}
	if err := m.p.store.AddStanding(st); err != nil {
		t.Fatal(err)
	}
	e.standID = st.ID
	g := &Grant{Role: "carol-builder", Kind: "names", Value: m.name, GivenBy: "alice", GivenAt: wall, Record: "rec-g-1", Card: "card-g-1", TermSecs: 7 * 86400,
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
	r := Run{ID: id, Playbook: e.name, Version: e.latest.N, StartedAt: now - capRunAge, StartedBy: "bot-alice", Phase: PhaseRunning, Trigger: "autorun",
		RequestedBy: "bot-alice", Values: e.values, Digest: e.digest, Thread: "thread1", Channel: "chan1", StandingID: e.standID}
	if e.noStart {
		r.StartedAt = 0
	}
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
	if _, got := e.get("deployer", cmd, "run-00000000ca06"); got["ok"] != true || got["step"] != "0900-rollback" ||
		!strings.HasSuffix(got["why"].(string), "; the step's mandate ends at "+utc(e.at(119*60)+2*3600)+" (within 2h)") {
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

// a recovery step not taken yet is ready from the failure that sent the run to it, not from the start of the run.
func TestMandateCapOfARecoveryStepNotTakenIsCountedFromTheFailure(t *testing.T) {
	e := newCapEnv(t)
	cmd := "ansible-playbook deploy-main.yml --tags rollback"
	failed := e.at(3600)
	e.run("run-00000000ca0e", false, RunEvent{Ev: "start", Step: "0100-deploy", TS: e.at(2 * 3600)}, RunEvent{Ev: "fail", Step: "0100-deploy", TS: failed, Why: "the deploy failed"})
	_, got := e.get("deployer", cmd, "run-00000000ca0e")
	if got["ok"] != true || got["step"] != "0900-rollback" || !strings.HasSuffix(got["why"].(string), "; the step's mandate ends at "+utc(failed+2*3600)+" (within 2h)") {
		t.Fatalf("a recovery step ready for an hour: %v", got)
	}
	failed = e.at(3 * 3600)
	e.run("run-00000000ca0f", false, RunEvent{Ev: "start", Step: "0100-deploy", TS: e.at(4 * 3600)}, RunEvent{Ev: "fail", Step: "0100-deploy", TS: failed, Why: "the deploy failed"})
	_, got = e.get("deployer", cmd, "run-00000000ca0f")
	want := "the mandate of step 0900-rollback ended at " + utc(failed+2*3600) + " (within 2h from the moment it was ready at " + utc(failed) + ")"
	if got["ok"] != false || got["why"] != want {
		t.Fatalf("a recovery step ready for 3 hours: %v, want %q", got, want)
	}
}

// no mark of the step's own moves the start: not a wait and a start again, not a take, not a start twice.
func TestMandateCapIsNotRestartedByTheStepsOwnMarks(t *testing.T) {
	for _, grant := range []bool{false, true} {
		e := newCapEnv(t)
		first := e.at(3 * 3600)
		want := "the mandate of step 0100-deploy ended at " + utc(first+30*60) + " (within 30m from its start at " + utc(first) + ")"
		n := 0
		for name, evs := range map[string][]RunEvent{
			"wait and start": {{Ev: "start", Step: "0100-deploy", TS: first}, {Ev: "wait", Step: "0100-deploy", TS: e.at(2 * 3600), Why: "not now"}, {Ev: "start", Step: "0100-deploy", TS: e.at(10 * 60)}},
			"wait on wait":   {{Ev: "start", Step: "0100-deploy", TS: first}, {Ev: "wait", Step: "0100-deploy", TS: e.at(2 * 3600), Why: "a"}, {Ev: "wait", Step: "0100-deploy", TS: e.at(60), Why: "b"}, {Ev: "start", Step: "0100-deploy", TS: e.at(30)}},
			"a take":         {{Ev: "start", Step: "0100-deploy", TS: first}, {Ev: "take", Step: "0100-deploy", TS: e.at(10 * 60), By: "builder"}},
			"a second start": {{Ev: "start", Step: "0100-deploy", TS: first}, {Ev: "start", Step: "0100-deploy", TS: e.at(10 * 60)}},
		} {
			n++
			id := fmt.Sprintf("run-%012x", 0xe00+n*2+map[bool]int{false: 0, true: 1}[grant])
			e.run(id, grant, evs...)
			if _, got := e.get("deployer", mandateDeployCmd, id); got["ok"] != false || got["why"] != want {
				t.Fatalf("grant=%v %s: %v, want %q", grant, name, got, want)
			}
		}
	}
	// a wait alone: the step is not taken and counts from when it was first ready (the run's start), not from the wait
	e := newCapEnv(t)
	e.run("run-00000000ca10", false, RunEvent{Ev: "start", Step: "0100-deploy", TS: e.at(3 * 3600)}, RunEvent{Ev: "wait", Step: "0100-deploy", TS: e.at(60), Why: "not now"})
	if _, got := e.get("deployer", mandateDeployCmd, "run-00000000ca10"); got["ok"] != false || !strings.Contains(got["why"].(string), "from the moment it was ready at "+utc(float64(e.now.Unix()-capRunAge))) {
		t.Fatalf("a wait does not make the step ready again: %v", got)
	}
}

// a new round — the retry that `else fix` sends — starts a new count.
func TestMandateCapOfANewRoundAfterAFailureIsFresh(t *testing.T) {
	e := newCapEnv(t)
	cmd := "ssh host-a docker restart web"
	prior := []RunEvent{{Ev: "done", Step: "0100-deploy", TS: e.at(8 * 3600)}, {Ev: "done", Step: "0200-roll", TS: e.at(7 * 3600)}, {Ev: "start", Step: "0300-web", TS: e.at(6 * 3600)}}
	// the first round is long past its cap: refused
	e.run("run-00000000ca11", false, prior...)
	if _, got := e.get("deployer", cmd, "run-00000000ca11"); got["ok"] != false || got["step"] != "0300-web" {
		t.Fatalf("the first round, 6 hours in: %v", got)
	}
	// it failed 20 minutes ago and the fix round began: ready now, its count starts at the failure
	failed := e.at(20 * 60)
	e.run("run-00000000ca12", false, append(prior, RunEvent{Ev: "fail", Step: "0300-web", TS: failed, Why: "no answer"})...)
	_, got := e.get("deployer", cmd, "run-00000000ca12")
	if got["ok"] != true || got["step"] != "0300-web" || !strings.HasSuffix(got["why"].(string), "; the step's mandate ends at "+utc(failed+2*3600)+" (within 2h)") {
		t.Fatalf("a new round 20 minutes in: %v", got)
	}
	// started in the new round, and past its cap: the first start of that round counts
	started := e.at(3 * 3600)
	e.run("run-00000000ca13", false, append(prior, RunEvent{Ev: "fail", Step: "0300-web", TS: e.at(4 * 3600), Why: "no answer"}, RunEvent{Ev: "start", Step: "0300-web", TS: started})...)
	_, got = e.get("deployer", cmd, "run-00000000ca13")
	want := "the mandate of step 0300-web ended at " + utc(started+2*3600) + " (within 2h from its start at " + utc(started) + ")"
	if got["ok"] != false || got["why"] != want {
		t.Fatalf("the second round, started 3 hours ago: %v, want %q", got, want)
	}
}

// a step sent to rollback starts a new count at the rollback mark.
func TestMandateCapOfARollbackStartsAtTheRollbackMark(t *testing.T) {
	e := newCapEnv(t)
	roll := "ansible-playbook deploy-instances.yml -i inventories/hosts.ini --limit staging -e app_version=3ec003bbc"
	prior := []RunEvent{{Ev: "done", Step: "0100-deploy", TS: e.at(8 * 3600)}, {Ev: "start", Step: "0200-roll", TS: e.at(6 * 3600)}}
	failed := e.at(3600)
	e.run("run-00000000ca14", false, append(prior, RunEvent{Ev: "fail", Step: "0200-roll", TS: failed, Why: "the roll broke"})...)
	if _, got := e.get("deployer", roll, "run-00000000ca14"); got["ok"] != true || got["step"] != "0200-roll" || !strings.HasSuffix(got["why"].(string), "; the step's mandate ends at "+utc(failed+2*3600)+" (within 2h)") {
		t.Fatalf("a rollback an hour in: %v", got)
	}
	failed = e.at(3 * 3600)
	e.run("run-00000000ca15", false, append(prior, RunEvent{Ev: "fail", Step: "0200-roll", TS: failed, Why: "the roll broke"})...)
	_, got := e.get("deployer", roll, "run-00000000ca15")
	want := "the mandate of step 0200-roll ended at " + utc(failed+2*3600) + " (within 2h from the rollback mark at " + utc(failed) + ")"
	if got["ok"] != false || got["why"] != want {
		t.Fatalf("a rollback three hours in: %v, want %q", got, want)
	}
}

// the start of a step that cannot be told is no mandate.
func TestMandateCapRefusesWhenTheStartIsUnknown(t *testing.T) {
	e := newCapEnv(t)
	e.noStart = true
	e.run("run-00000000ca16", false) // 0100-deploy waits, nothing before it, the run has no start
	_, got := e.get("deployer", mandateDeployCmd, "run-00000000ca16")
	if got["ok"] != false || got["why"] != "the start of step 0100-deploy is unknown: no mandate" || got["step"] != "0100-deploy" {
		t.Fatalf("a step with no known start: %v", got)
	}
	// a mark of the run still passes: it does no work
	mark := "aipb playbook fail run-00000000ca16 0100-deploy --why x"
	if _, got := e.get("deployer", mark, "run-00000000ca16"); got["ok"] != true {
		t.Fatalf("a mark without a known start: %v", got)
	}
}

// the exact moment the cap ends is already refused, and the text names that moment.
func TestMandateCapEndsAtTheExactMoment(t *testing.T) {
	e := newCapEnv(t)
	started := e.at(30 * 60)
	e.run("run-00000000ca17", false, RunEvent{Ev: "start", Step: "0100-deploy", TS: started})
	_, got := e.get("deployer", mandateDeployCmd, "run-00000000ca17")
	if got["ok"] != false || !strings.HasPrefix(got["why"].(string), "the mandate of step 0100-deploy ended at "+utc(started+30*60)) {
		t.Fatalf("at start+cap: %v", got)
	}
	e.run("run-00000000ca18", false, RunEvent{Ev: "start", Step: "0100-deploy", TS: started + 1})
	if _, got := e.get("deployer", mandateDeployCmd, "run-00000000ca18"); got["ok"] != true {
		t.Fatalf("one second before start+cap: %v", got)
	}
}

// the run's own marks do no work: after the cap they are still covered, and the step's work command is not.
func TestMandateCapDoesNotRefuseTheRunsOwnMarks(t *testing.T) {
	e := newCapEnv(t)
	id := "run-00000000ca19"
	e.run(id, false, RunEvent{Ev: "start", Step: "0100-deploy", TS: e.at(3 * 3600)})
	if _, got := e.get("deployer", mandateDeployCmd, id); got["ok"] != false {
		t.Fatalf("the work command after the cap: %v", got)
	}
	for _, ev := range []string{"done", "fail", "wait", "stop"} {
		mark := "aipb playbook " + ev + " " + id + " 0100-deploy --why x"
		w, got := e.get("deployer", mark, id)
		if w.Code != http.StatusOK || got["ok"] != true || !strings.HasSuffix(got["why"].(string), "covers the command: step's mark") {
			t.Fatalf("%s after the cap: %v", ev, got)
		}
	}
}

// the end named in the covered text is the earlier of the cap and the term of the agreement.
func TestMandateCoveredTextNamesTheTermWhenItEndsFirst(t *testing.T) {
	e := newCapEnvTerm(t, 20*60)
	st, _ := e.p.store.StandingByID(e.standID)
	e.run("run-00000000ca1a", false, RunEvent{Ev: "start", Step: "0100-deploy", TS: e.at(60)})
	_, got := e.get("deployer", mandateDeployCmd, "run-00000000ca1a")
	tail := "; the step's mandate ends at " + utc(float64(st.Until)) + " (the end of the term)"
	if why, _ := got["why"].(string); got["ok"] != true || !strings.HasSuffix(why, tail) {
		t.Fatalf("the term ends before the cap: %v, want the suffix %q", got, tail)
	}
}

// a within of weeks does not lend a mandate of weeks: the cap is at most seven days.
func TestMandateCapIsAtMostSevenDays(t *testing.T) {
	e := newCapEnv(t)
	prior := []RunEvent{{Ev: "done", Step: "0100-deploy", TS: e.at(9 * 86400)}, {Ev: "done", Step: "0200-roll", TS: e.at(9 * 86400)}, {Ev: "done", Step: "0300-web", TS: e.at(9 * 86400)}}
	e.run("run-00000000ca1b", false, append(prior, RunEvent{Ev: "start", Step: "0400-mark", TS: e.at(6 * 86400)})...)
	if _, got := e.get("deployer", "report the release", "run-00000000ca1b"); got["ok"] != true || !strings.HasSuffix(got["why"].(string), "(within 10d)") {
		t.Fatalf("a 10d step, 6 days in: %v", got)
	}
	started := e.at(8 * 86400)
	e.run("run-00000000ca1c", false, append(prior, RunEvent{Ev: "start", Step: "0400-mark", TS: started})...)
	_, got := e.get("deployer", "report the release", "run-00000000ca1c")
	want := "the mandate of step 0400-mark ended at " + utc(started+7*86400) + " (within 10d from its start at " + utc(started) + ")"
	if got["ok"] != false || got["why"] != want {
		t.Fatalf("a 10d step, 8 days in: %v, want %q", got, want)
	}
}

func TestMandateOfAStepNotYetTakenIsCountedFromWhenItWasReady(t *testing.T) {
	e := newCapEnv(t)
	// 0100-deploy has within 30m; it never began, and the run began 20 days ago: ready since the run's start
	e.run("run-00000000ca09", false)
	_, got := e.get("deployer", mandateDeployCmd, "run-00000000ca09")
	ready := float64(e.now.Unix() - capRunAge)
	want := "the mandate of step 0100-deploy ended at " + utc(ready+30*60) + " (within 30m from the moment it was ready at " + utc(ready) + ")"
	if got["ok"] != false || got["why"] != want {
		t.Fatalf("a step ready for 20 days, never taken: %v, want %q", got, want)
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
}

func TestMandateGoCardRunIsNotCapped(t *testing.T) {
	m := newMandateEnv(t)
	id := "run-00000000ca0a"
	m.newRun(id, PhaseRunning, "alice", mandateNow, RunEvent{Ev: "start", Step: "0100-deploy", TS: float64(mandateNow - 3*3600)})
	if _, got := m.get("deployer", "ansible-playbook deploy-main.yml -e app_version=3ec003bbc", id); got["ok"] != true || strings.Contains(got["why"].(string), "the step's mandate ends") {
		t.Fatalf("a go-card run, step taken 3h ago, go fresh: %v", got)
	}
}

// a pass of a loop opens a new round for its body: the decision "yes" is the moment the body step became the current step.
func TestMandateCapOfALoopBodyIsCountedFromTheLatestPass(t *testing.T) {
	e := newCapEnvOn(t, 7*86400, loopRoll)
	move := func(id string, evs ...RunEvent) map[string]any {
		e.run(id, false, evs...)
		_, got := e.get("alice-builder", "move", id)
		return got
	}
	// the first pass began 10 minutes ago: the body step is ready from the decision, not from the start of the run 20 days ago
	decided := e.at(10 * 60)
	got := move("run-00000000ca20", RunEvent{Ev: "decide", Step: "0100-more", Value: "yes", Proof: "jobs", TS: decided})
	if got["ok"] != true || got["step"] != "0200-move" || !strings.HasSuffix(got["why"].(string), "; the step's mandate ends at "+utc(decided+2*3600)+" (within 2h)") {
		t.Fatalf("the first pass, 10 minutes in: %v", got)
	}
	// the first pass is 5 hours old and the body step was started in it: the count holds from that start
	pass1 := RunEvent{Ev: "decide", Step: "0100-more", Value: "yes", Proof: "jobs", TS: e.at(5 * 3600)}
	started := e.at(4 * 3600)
	got = move("run-00000000ca21", pass1, RunEvent{Ev: "start", Step: "0200-move", TS: started})
	want := "the mandate of step 0200-move ended at " + utc(started+2*3600) + " (within 2h from its start at " + utc(started) + ")"
	if got["ok"] != false || got["why"] != want {
		t.Fatalf("the first pass, 4 hours after the start: %v, want %q", got, want)
	}
	// the body was done and the condition decided yes again 10 minutes ago: a new pass, a fresh count, the old start does not hold
	decided = e.at(10 * 60)
	got = move("run-00000000ca22", pass1, RunEvent{Ev: "start", Step: "0200-move", TS: e.at(290 * 60)}, RunEvent{Ev: "done", Step: "0200-move", TS: e.at(280 * 60), Proof: "ok"},
		RunEvent{Ev: "decide", Step: "0100-more", Value: "yes", Proof: "more", TS: decided})
	if got["ok"] != true || got["step"] != "0200-move" || !strings.HasSuffix(got["why"].(string), "; the step's mandate ends at "+utc(decided+2*3600)+" (within 2h)") {
		t.Fatalf("the second pass, 10 minutes in: %v", got)
	}
}
