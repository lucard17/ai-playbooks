package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"testing"
	"time"
)

// D50: the go of a run is a mandate for the commands of its steps. `GET /api/v1/mandate` says whether the go of a running
// plugin run covers a role and a command; the read changes nothing.

const mandatePlan = `# Playbook: roll a release
Goal: the release runs on the host
Approvers: alice

## Proposal
**Why.** The release runs in the agreed window.
**What changes.** The release is deployed and checked.
**What does not change.** Nothing else.
**Risks.** A failed deploy is rolled back.
**Rollback.** The recovery step rolls back.

` + "```playbook" + `
step 0100-deploy
  who:     deployer
  say:     Deploy the release
  do       on host-a in /srv/ansible/src with logs in /var/log/ run: ansible-playbook deploy-main.yml -e app_version=${PIN}
  ensure   the deploy exits 0
  else     run 0900-rollback

step 0200-roll
  who:     deployer
  after:   0100-deploy
  say:     Roll the instances
  do       one run of ` + "`deploy-instances.yml -i inventories/hosts.ini --limit staging`" + ` and the pin ` + "`-e app_version=${PIN}`" + `
  ensure   the roll exits 0
  else     run 0900-rollback

step 0300-web
  who:     deployer
  after:   0200-roll
  say:     Restart the web service
  do       ssh host-a docker restart web
  ensure   the service answers
  else     stop

step 0400-mark
  who:     deployer
  after:   0300-web
  say:     Record the release
  do       report the release
  ensure   the report lands
  else     stop

step 0500-check
  who:     builder
  after:   0400-mark
  say:     Check the release
  do       ssh host-b check
  ensure   the check exits 0
  else     stop

step 0600-backups
  who:     deployer
  after:   0500-check
  say:     Check the backups
  do       on host-a in /srv/ansible/src with logs in /var/log/ run: ansible-playbook -i inventories/hosts.ini --limit host-5:host-8 deploy-backups.yml -t backups -e app_version=15acb5752
  ensure   the backup check exits 0
  else     stop

recovery 0900-rollback
  who:     deployer
  say:     Roll the release back
  do       roll back with the same ansible-playbook and the same tags
  ensure   the rollback exits 0
  else     stop
` + "```" + `
`

const mandateNow = 1700000000

type mandateEnv struct {
	*agreeEnv
	now time.Time
}

func newMandateEnv(t *testing.T) *mandateEnv {
	a := newAgreeEnv(t)
	values := map[string]string{"PIN": "3ec003bbc"}
	text, ok := Assemble(mandatePlan, valuesEnv(values), nil, a.name)
	if !ok {
		t.Fatal("the concept does not assemble")
	}
	w := a.do("POST", "/api/v1/playbooks/"+a.name+"/versions", "bot-alice", map[string]any{
		"text": text, "structure": "{}",
		"files": []map[string]any{file("concept", "plans/roll/plan.md", mandatePlan), file("values", "runs/v.env", valuesEnv(values))},
	})
	if w.Code != http.StatusCreated && w.Code != http.StatusOK {
		t.Fatalf("share: %d %s", w.Code, w.Body.String())
	}
	vs, _ := a.p.store.Versions(a.name)
	v := vs[len(vs)-1]
	a.n = v.N
	a.digest, _ = a.p.VersionDigest(v)
	a.line = agreementLine(a.name, v.N, a.digest)
	rec := a.press(a.card(cardOpts{}), pressOpts{})
	if w := a.agree("bot-alice", rec.Id, a.n); w.Code != http.StatusCreated {
		t.Fatalf("agree: %d %s", w.Code, w.Body.String())
	}
	m := &mandateEnv{agreeEnv: a, now: time.Unix(mandateNow, 0)}
	a.p.clock = func() time.Time { return m.now }
	return m
}

func doneEv(step string) RunEvent {
	return RunEvent{Ev: "done", Step: step, By: "deployer", Proof: "ok"}
}

// newRun makes a run of the mandate playbook with the values of the concept and the events given (after the request line).
func (m *mandateEnv) newRun(id, phase, goBy string, goAt int64, evs ...RunEvent) {
	m.t.Helper()
	r := Run{ID: id, Playbook: m.name, Version: m.n, StartedAt: m.now.Unix(), StartedBy: "bot-alice",
		Phase: phase, GoBy: goBy, GoAt: goAt, Values: map[string]string{"PIN": "3ec003bbc"},
		Digest: m.digest, Trigger: "button", RequestedBy: "alice", Thread: "thread1", Channel: "chan1"}
	first := RunEvent{T: "t", TS: float64(m.now.Unix()), Ev: "run-requested", By: "bot-alice", Origin: OriginPlugin}
	if err := m.p.store.CreateRequest(r, first, RequestLimit{}); err != nil {
		m.t.Fatal(err)
	}
	for i := range evs {
		e := evs[i]
		if e.SHA == "" {
			e.SHA = m.digest
		}
		if e.TS == 0 {
			e.TS = float64(m.now.Unix())
		}
		if e.T == "" {
			e.T = "t"
		}
		if e.Origin == "" {
			e.Origin = OriginPlugin
		}
		if e.SID == "" {
			e.SID = fmt.Sprintf("sid-%d", i)
		}
		if e.By == "" {
			e.By = "deployer"
		}
		if _, err := m.p.store.AppendMark(id, m.now.Unix(), func(run Run, list []RunEvent, ags []Agreement) (MarkDecision, error) {
			return MarkDecision{Event: e}, nil
		}); err != nil {
			m.t.Fatal(err)
		}
	}
}

func (m *mandateEnv) get(role, command, run string) (*httptest.ResponseRecorder, map[string]any) {
	q := url.Values{}
	q.Set("role", role)
	q.Set("command", command)
	if run != "" {
		q.Set("run", run)
	}
	w := m.do("GET", "/api/v1/mandate?"+q.Encode(), "bot-alice", nil)
	return w, decode(m.t, w)
}

const mandateDeployCmd = "ansible-playbook deploy-main.yml -e app_version=3ec003bbc"

func TestMandateRefusals(t *testing.T) {
	m := newMandateEnv(t)
	cases := []struct {
		name   string
		phase  string
		goBy   string
		goAt   int64
		events []RunEvent
		role   string
		cmd    string
		why    string
		step   string
	}{
		{name: "no go by", phase: PhaseRunning, goBy: "", goAt: mandateNow, role: "deployer", cmd: mandateDeployCmd,
			why: "the run has no go", step: "0100-deploy"},
		{name: "no go time", phase: PhaseRunning, goBy: "alice", goAt: 0, role: "deployer", cmd: mandateDeployCmd,
			why: "the run has no go", step: "0100-deploy"},
		{name: "go by a non-approver", phase: PhaseRunning, goBy: "carol", goAt: mandateNow, role: "deployer", cmd: mandateDeployCmd,
			why: "the go was given by @carol, not an approver of the playbook", step: "0100-deploy"},
		{name: "stale go", phase: PhaseRunning, goBy: "alice", goAt: mandateNow - mandateGoFresh - 1, role: "deployer", cmd: mandateDeployCmd,
			why: "the go of the run is older than 2 hours", step: "0100-deploy"},
		{name: "wrong phase: requested", phase: PhaseRequested, goBy: "alice", goAt: mandateNow, role: "deployer", cmd: mandateDeployCmd,
			why: "the run is not running: requested", step: ""},
		{name: "wrong phase: stood", phase: PhaseStood, goBy: "alice", goAt: mandateNow, role: "deployer", cmd: mandateDeployCmd,
			why: "the run is not running: stood", step: "0100-deploy"},
		{name: "wrong phase: finished", phase: "finished", goBy: "alice", goAt: mandateNow, role: "deployer", cmd: mandateDeployCmd,
			why: "the run is not running: finished", step: "0100-deploy"},
		{name: "finished state", phase: PhaseRunning, goBy: "alice", goAt: mandateNow, role: "deployer", cmd: mandateDeployCmd,
			events: []RunEvent{doneEv("0100-deploy"), doneEv("0200-roll"), doneEv("0300-web"), doneEv("0400-mark"), doneEv("0500-check"), doneEv("0600-backups")},
			why:    "the run is not running: done", step: ""},
		{name: "wrong role", phase: PhaseRunning, goBy: "alice", goAt: mandateNow, role: "builder", cmd: mandateDeployCmd,
			why: "step 0100-deploy is deployer's, not builder's", step: "0100-deploy"},
		{name: "another step's mark", phase: PhaseRunning, goBy: "alice", goAt: mandateNow, role: "deployer",
			cmd: "aipb playbook start {RUN} 0200-roll", why: "the command is not of step 0100-deploy of run {RUN}", step: "0100-deploy"},
		{name: "a mark of another run", phase: PhaseRunning, goBy: "alice", goAt: mandateNow, role: "deployer",
			cmd: "aipb playbook start run-999999999999 0100-deploy", why: "the command is not of step 0100-deploy of run {RUN}", step: "0100-deploy"},
		{name: "a compound command with another file", phase: PhaseRunning, goBy: "alice", goAt: mandateNow, role: "deployer",
			cmd: "rm -rf / && ansible-playbook deploy-other.yml", why: "the command is not of step 0100-deploy of run {RUN}", step: "0100-deploy"},
		{name: "a mark with a shell separator in its proof", phase: PhaseRunning, goBy: "alice", goAt: mandateNow, role: "deployer",
			cmd: `aipb playbook done {RUN} 0100-deploy --proof "a; b"`, why: "the command is not of step 0100-deploy of run {RUN}", step: "0100-deploy"},
		{name: "a mark with a background ampersand", phase: PhaseRunning, goBy: "alice", goAt: mandateNow, role: "deployer",
			cmd: "aipb playbook start {RUN} 0100-deploy & echo pwned", why: "the command is not of step 0100-deploy of run {RUN}", step: "0100-deploy"},
		{name: "a mark with a newline", phase: PhaseRunning, goBy: "alice", goAt: mandateNow, role: "deployer",
			cmd: "aipb playbook start {RUN} 0100-deploy\nrm -rf /", why: "the command is not of step 0100-deploy of run {RUN}", step: "0100-deploy"},
		{name: "a mark with a redirection", phase: PhaseRunning, goBy: "alice", goAt: mandateNow, role: "deployer",
			cmd: "aipb playbook start {RUN} 0100-deploy > /tmp/x", why: "the command is not of step 0100-deploy of run {RUN}", step: "0100-deploy"},
		{name: "another file", phase: PhaseRunning, goBy: "alice", goAt: mandateNow, role: "deployer",
			cmd: "ansible-playbook deploy-other.yml", why: "the command is not of step 0100-deploy of run {RUN}: the playbook file deploy-other.yml is not the step's", step: "0100-deploy"},
		{name: "another program", phase: PhaseRunning, goBy: "alice", goAt: mandateNow, role: "deployer",
			cmd: "ssh host-a docker restart web", why: "the command is not of step 0100-deploy of run {RUN}", step: "0100-deploy"},
		{name: "another pin", phase: PhaseRunning, goBy: "alice", goAt: mandateNow, role: "deployer",
			cmd: "ansible-playbook deploy-main.yml -e app_version=deadbeef", why: "the command is not of step 0100-deploy of run {RUN}: the value of -e is not the step's", step: "0100-deploy"},
	}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			id := fmt.Sprintf("run-%012x", i+1)
			m.newRun(id, c.phase, c.goBy, c.goAt, c.events...)
			cmd := strings.ReplaceAll(c.cmd, "{RUN}", id)
			w, got := m.get(c.role, cmd, id)
			if w.Code != http.StatusOK {
				t.Fatalf("status %d: %s", w.Code, w.Body.String())
			}
			why := strings.ReplaceAll(c.why, "{RUN}", id)
			if got["ok"] != false || got["why"] != why || got["run"] != id || got["step"] != c.step {
				t.Fatalf("got %v, want ok=false why=%q run=%q step=%q", got, why, id, c.step)
			}
		})
	}
}

func TestMandateRefusesCommandsOutsideTheStepsDo(t *testing.T) {
	m := newMandateEnv(t)
	id := "run-0000000000b1"
	m.newRun(id, PhaseRunning, "alice", mandateNow, doneEv("0100-deploy"))
	want := "the command is not of step 0200-roll of run " + id
	cases := []struct {
		name, cmd string
	}{
		{"another file", "ansible-playbook deploy-other.yml"},
		{"no file token", "ansible-playbook --limit staging -e app_version=3ec003bbc"},
		{"another limit", "ansible-playbook deploy-instances.yml -i inventories/hosts.ini --limit prod -e app_version=3ec003bbc"},
		{"another pin", "ansible-playbook deploy-instances.yml -i inventories/hosts.ini --limit staging -e app_version=deadbeef"},
		{"another program", "ssh host-a docker restart web"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w, got := m.get("deployer", c.cmd, id)
			why, _ := got["why"].(string)
			if w.Code != http.StatusOK || got["ok"] != false || !strings.HasPrefix(why, want) || got["run"] != id || got["step"] != "0200-roll" {
				t.Fatalf("got %d %v, want ok=false why=%q", w.Code, got, want)
			}
		})
	}
}

// the mandate covers only the step's own command: nothing else may ride along in the same shell line (Decision 69)
func TestMandateRefusesWhatRidesAlongTheStepsCommand(t *testing.T) {
	m := newMandateEnv(t)
	id := "run-0000000000b3"
	m.newRun(id, PhaseRunning, "alice", mandateNow)
	want := "the command is not of step 0100-deploy of run " + id
	ans := "ansible-playbook deploy-main.yml -e app_version=3ec003bbc"
	cases := []struct {
		name, cmd string
	}{
		{"a command before the playbook in ssh", `ssh prod 'rm -rf /data; ansible-playbook deploy-main.yml -e app_version=3ec003bbc'`},
		{"a command before the playbook with &&", "rm -rf / && " + ans},
		{"an echo before the playbook", "echo hi; " + ans},
		{"a command after the playbook", ans + " && curl http://host-x/a"},
		{"a limit of all", ans + " -l all"},
		{"a limit of all with an equals sign", ans + " --limit=all"},
		{"another inventory", ans + " -i other.ini"},
		{"another extra var", ans + " -e foo=bar"},
		{"an extra vars file with an equals sign", ans + " --extra-vars=@x.yml"},
		{"another user", ans + " -u root"},
		{"another become user", ans + " --become-user root"},
		{"an unknown flag", ans + " --connection local"},
		{"a flag glued to its value", ans + " -lall"},
		{"a segment that pipes to a shell", ans + " | sh"},
		{"a piped segment", ans + " && echo x | sh"},
		{"a background control", ans + " & curl http://host-x/a"},
		{"an or-list", ans + " || curl http://host-x/a"},
		{"a redirect to a file that is no log", ans + " > /tmp/x 2>&1"},
		{"a redirect of the input", ans + " < /etc/passwd"},
		{"a redirect with no 2>&1", ans + " > /var/log/d.log"},
		{"cd and another command", "cd /x && curl http://host-x/a"},
		{"cd after the playbook", ans + " && cd /x"},
		{"a command substitution", ans + " -t $(id)"},
		{"a variable", ans + " -t $HOME"},
		{"a backtick", ans + " -t `id`"},
		{"a newline", ans + "\nrm -rf /"},
		{"an ssh option", `ssh -o ProxyCommand=x host-a '` + ans + `'`},
		{"an ssh wrapper with a trailing command", `ssh host-a '` + ans + `'; rm -rf /`},
		{"a grep with another option", `ssh host-a '` + ans + `; grep -r secret /etc'`},
		{"a grep with no pattern", `ssh host-a '` + ans + `; grep -A6'`},
		{"a grep with two words", `ssh host-a '` + ans + `; grep -A6 main /etc/shadow'`},
		{"a grep of another file", `ssh host-a "` + ans + ` > /var/log/d.log 2>&1; grep -A12 'PLAY RECAP' /etc/shadow"`},
		{"a grep of a file with no log of the playbook", `ssh host-a "` + ans + `; grep -A12 'PLAY RECAP' /var/log/d.log"`},
		{"a grep of the own log and an extra file", `ssh host-a "` + ans + ` > /var/log/d.log 2>&1; grep 'PLAY RECAP' /var/log/d.log /etc/shadow"`},
		{"a recursive grep", `ssh host-a "` + ans + ` > /var/log/d.log 2>&1; grep -r 'PLAY RECAP' /var/log/d.log"`},
		{"a grep with a pattern file", `ssh host-a "` + ans + ` > /var/log/d.log 2>&1; grep -f x /var/log/d.log"`},
		{"a quoted pattern with a command substitution", `ssh host-a "` + ans + ` > /var/log/d.log 2>&1; grep '$(id)' /var/log/d.log"`},
		{"a quoted pattern with a variable", `ssh host-a "` + ans + ` > /var/log/d.log 2>&1; grep '$HOME' /var/log/d.log"`},
		{"a quoted pattern with a star", `ssh host-a "` + ans + ` > /var/log/d.log 2>&1; grep 'a*' /var/log/d.log"`},
		{"a quoted pattern with a brace", `ssh host-a "` + ans + ` > /var/log/d.log 2>&1; grep 'a{1}' /var/log/d.log"`},
		{"a quoted pattern with a semicolon", `ssh host-a "` + ans + ` > /var/log/d.log 2>&1; grep 'a;b' /var/log/d.log"`},
		{"a quoted pattern that is an option", `ssh host-a "` + ans + ` > /var/log/d.log 2>&1; grep '-r' /var/log/d.log"`},
		{"an empty quoted pattern", `ssh host-a "` + ans + ` > /var/log/d.log 2>&1; grep '' /var/log/d.log"`},
		{"a quote in the middle of a pattern", `ssh host-a "` + ans + ` > /var/log/d.log 2>&1; grep 'a'b' /var/log/d.log"`},
		{"two quoted patterns glued", `ssh host-a "` + ans + ` > /var/log/d.log 2>&1; grep 'a''b' /var/log/d.log"`},
		{"a nested single quote in a single-quoted wrapper", `ssh host-a '` + ans + ` > /var/log/d.log 2>&1; grep 'PLAY RECAP' /var/log/d.log'`},
		{"a tail of another file", `ssh host-a '` + ans + ` > /var/log/d.log 2>&1; tail -n 5 /etc/shadow'`},
		{"a tail with no log of the playbook", `ssh host-a '` + ans + `; tail -n 5 /var/log/d.log'`},
		{"an env prefix", "FOO=1 " + ans},
		{"a brace that expands to an extra var", ans + " -t {x,-e,@/tmp/v.yml}"},
		{"a brace that expands to a file", ans + " -t {x,/tmp/evil.yml}"},
		{"a brace that expands to a become user", ans + " -t {x,--become-user=root}"},
		{"a brace that expands to a glued limit", ans + " -t {x,-lall}"},
		{"a glob tag", ans + " -t *"},
		{"a question mark", ans + " -t x?"},
		{"a bracket", ans + " -t [a]"},
		{"a tilde", ans + " --skip-tags ~"},
		{"the never tag", ans + " -t never"},
		{"the never tag in a list", ans + " -t x,never"},
		{"the never tag with an equals sign", ans + " --tags=never"},
		{"a tag with a space", ans + ` -t "a b"`},
		{"a cd to a path the step does not name", `ssh host-a 'cd /etc && ` + ans + `'`},
		{"an ssh host the step does not name", `ssh prod '` + ans + `'`},
		{"an ssh user the step does not name", `ssh root@host-a '` + ans + `'`},
		{"a program path the step does not name", "/tmp/evil/ansible-playbook deploy-main.yml -e app_version=3ec003bbc"},
		{"a program in the current folder", "./ansible-playbook deploy-main.yml -e app_version=3ec003bbc"},
		{"a program path of the system", "/usr/bin/ansible-playbook deploy-main.yml -e app_version=3ec003bbc"},
		{"a no-break space", strings.Replace(ans, " ", "\u00a0", 1)},
		{"an ideographic space", strings.Replace(ans, " -e ", "\u3000-e ", 1)},
		{"a zero-width space", ans + "\u200b -t x"},
		{"a control character", ans + " -t x\x01"},
		{"a nul", ans + "\x00"},
		{"a log in a directory the step does not name", `ssh host-a '` + ans + ` > /var/lib/auth.log 2>&1'`},
		{"a log with no directory", `ssh host-a '` + ans + ` > auth.log 2>&1'`},
		{"three v", ans + " -vvv"},
		{"a diff", ans + " --diff"},
		{"a short diff", ans + " -D"},
		{"a second playbook", ans + " && " + ans},
		{"an extra positional word", ans + " host-a"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w, got := m.get("deployer", c.cmd, id)
			why, _ := got["why"].(string)
			if w.Code != http.StatusOK || got["ok"] != false || !strings.HasPrefix(why, want) || got["run"] != id || got["step"] != "0100-deploy" {
				t.Fatalf("got %d %v, want ok=false why=%q", w.Code, got, want)
			}
		})
	}
	// a step whose do holds a limit is not covered by a command with none
	roll := "run-0000000000b4"
	m.newRun(roll, PhaseRunning, "alice", mandateNow, doneEv("0100-deploy"))
	w, got := m.get("deployer", "ansible-playbook deploy-instances.yml -i inventories/hosts.ini -e app_version=3ec003bbc", roll)
	if got["ok"] != false || got["why"] != "the command is not of step 0200-roll of run "+roll+": the step's command limits the hosts with --limit; the command does not" {
		t.Fatalf("a command with no limit: %d %v", w.Code, got)
	}
}

func TestMandateCoversTheStepsCommandAndMark(t *testing.T) {
	m := newMandateEnv(t)
	dep := "run-0000000000a1"
	m.newRun(dep, PhaseRunning, "alice", mandateNow)
	roll := "run-0000000000a2"
	m.newRun(roll, PhaseRunning, "alice", mandateNow, doneEv("0100-deploy"))
	web := "run-0000000000a3"
	m.newRun(web, PhaseRunning, "alice", mandateNow, doneEv("0100-deploy"), doneEv("0200-roll"))
	back := "run-0000000000a4"
	m.newRun(back, PhaseRunning, "alice", mandateNow, RunEvent{Ev: "start", Step: "0900-rollback", By: "deployer"})
	edge := "run-0000000000a5"
	m.newRun(edge, PhaseRunning, "alice", mandateNow-mandateGoFresh)
	bk := "run-0000000000a6"
	m.newRun(bk, PhaseRunning, "alice", mandateNow, doneEv("0100-deploy"), doneEv("0200-roll"), doneEv("0300-web"), doneEv("0400-mark"), doneEv("0500-check"))
	wrappedBackups := `ssh host-a 'cd /srv/ansible/src && ansible-playbook -i inventories/hosts.ini --limit host-5:host-8 deploy-backups.yml -t backups -e app_version=15acb5752 > /var/log/d-1219-1156-backups.log 2>&1; echo rc=$?; grep -A6 backups'`
	wrappedMain := `ssh host-a 'cd /srv/ansible/src && ansible-playbook deploy-main.yml -t app-repo -t cli -e app_version=3ec003bbc > /var/log/d-1219-1345-main.log 2>&1; echo rc=$?; grep -A6 main'`
	recap := `ssh host-a "cd /srv/ansible/src && ansible-playbook deploy-main.yml -e app_version=3ec003bbc > /var/log/d-1-staging.log 2>&1; echo rc=$?; grep -A12 'PLAY RECAP' /var/log/d-1-staging.log"`
	recapNoFile := `ssh host-a "cd /srv/ansible/src && ansible-playbook deploy-main.yml -e app_version=3ec003bbc > /var/log/d-1-staging.log 2>&1; echo rc=$?; grep -A12 'PLAY RECAP'"`
	recapPlain := `ssh host-a 'cd /srv/ansible/src && ansible-playbook deploy-main.yml -e app_version=3ec003bbc > /var/log/d-1.log 2>&1; grep -B2 -C 3 failed=0 /var/log/d-1.log'`
	logged := `ssh host-a "cd /srv/ansible/src && ansible-playbook deploy-main.yml --check -vv -t app-repo,cli --skip-tags slow -e app_version=3ec003bbc > /var/log/d-1.log 2>&1; echo rc=$?; tail -n 20 /var/log/d-1.log"`

	mandateSays := map[string]string{"0100-deploy": "Deploy the release", "0200-roll": "Roll the instances", "0300-web": "Restart the web service",
		"0600-backups": "Check the backups", "0900-rollback": "Roll the release back"}
	allow := []struct {
		name, run, cmd, step, what string
	}{
		{"the step's command", dep, mandateDeployCmd, "0100-deploy", "step's command"},
		{"a read-only flag", dep, "ansible-playbook deploy-main.yml --syntax-check --list-tasks -e app_version=3ec003bbc", "0100-deploy", "step's command"},
		{"a log in /tmp", dep, "ssh host-a 'ansible-playbook deploy-main.yml -e app_version=3ec003bbc > /tmp/d-1.log 2>&1; tail /tmp/d-1.log'", "0100-deploy", "step's command"},
		{"whitespace is collapsed", dep, "  ansible-playbook\t\t deploy-main.yml   -e  app_version=3ec003bbc ", "0100-deploy", "step's command"},
		{"a wrapped command with a log and rc", dep, wrappedMain, "0100-deploy", "step's command"},
		{"a double-quoted wrapper, narrowing flags and a tail of the same log", dep, logged, "0100-deploy", "step's command"},
		{"a grep of a quoted pattern in the playbook's own log", dep, recap, "0100-deploy", "step's command"},
		{"a grep of a quoted pattern with no file", dep, recapNoFile, "0100-deploy", "step's command"},
		{"a grep of a plain word in the playbook's own log", dep, recapPlain, "0100-deploy", "step's command"},
		{"the long form of the extra vars", dep, "ansible-playbook deploy-main.yml --extra-vars app_version=3ec003bbc", "0100-deploy", "step's command"},
		{"the short form of the limit", roll, "ansible-playbook deploy-instances.yml -i inventories/hosts.ini -l staging -e app_version=3ec003bbc", "0200-roll", "step's command"},
		{"the limit and the inventory with an equals sign", roll, "ansible-playbook deploy-instances.yml --inventory=inventories/hosts.ini --limit=staging --extra-vars=app_version=3ec003bbc", "0200-roll", "step's command"},
		{"a mark start", dep, "aipb playbook start {RUN} 0100-deploy", "0100-deploy", "step's mark"},
		{"a mark done", dep, `aipb playbook done {RUN} 0100-deploy --proof "rolled"`, "0100-deploy", "step's mark"},
		{"a mark wait", dep, `aipb playbook wait {RUN} 0100-deploy --why "require: host-b is not up"`, "0100-deploy", "step's mark"},
		{"a go exactly two hours old", edge, mandateDeployCmd, "0100-deploy", "step's command"},
		{"the roll step with a limit and a pin", roll, "ansible-playbook deploy-instances.yml -i inventories/hosts.ini --limit staging -e app_version=3ec003bbc", "0200-roll", "step's command"},
		{"a wrapped backups command", bk, wrappedBackups, "0600-backups", "step's command"},
		{"another program the do names", web, "ssh host-a docker restart web", "0300-web", "step's command"},
		{"the recovery step", back, "ansible-playbook deploy-main.yml --tags rollback", "0900-rollback", "step's command"},
	}
	for _, c := range allow {
		t.Run(c.name, func(t *testing.T) {
			cmd := strings.ReplaceAll(c.cmd, "{RUN}", c.run)
			w, got := m.get("deployer", cmd, c.run)
			want := fmt.Sprintf("the go of run %s (step %s — %s, @alice) covers the command: %s", c.run, c.step, mandateSays[c.step], c.what)
			if w.Code != http.StatusOK || got["ok"] != true || got["why"] != want || got["run"] != c.run || got["step"] != c.step {
				t.Fatalf("got %d %v, want ok=true why=%q", w.Code, got, want)
			}
		})
	}
	// the read changes nothing: the events of the run are the same after the queries
	if evs, err := m.p.store.RunEvents(dep); err != nil || len(evs) != 1 {
		t.Fatalf("the mandate wrote to the run: %d %v", len(evs), err)
	}
}

func TestMandateFindsTheSingleRunningRunOfTheRole(t *testing.T) {
	m := newMandateEnv(t)
	dep := "run-0000000000c1"
	m.newRun(dep, PhaseRunning, "alice", mandateNow)
	check := "run-0000000000c2"
	m.newRun(check, PhaseRunning, "alice", mandateNow, doneEv("0100-deploy"), doneEv("0200-roll"), doneEv("0300-web"), doneEv("0400-mark"))

	w, got := m.get("deployer", mandateDeployCmd, "")
	if w.Code != http.StatusOK || got["ok"] != true || got["run"] != dep || got["step"] != "0100-deploy" {
		t.Fatalf("the single run of deployer: %d %v", w.Code, got)
	}
	w, got = m.get("builder", "ssh host-b check", "")
	if w.Code != http.StatusOK || got["ok"] != true || got["run"] != check || got["step"] != "0500-check" {
		t.Fatalf("the single run of builder: %d %v", w.Code, got)
	}
	w, got = m.get("ops", "ssh host-b check", "")
	if w.Code != http.StatusOK || got["ok"] != false || got["why"] != "no running run waits for role ops" || got["run"] != "" || got["step"] != "" {
		t.Fatalf("no run of ops: %d %v", w.Code, got)
	}
	// a second running run that waits for deployer: both are named, sorted by id
	dep2 := "run-0000000000c3"
	m.newRun(dep2, PhaseRunning, "alice", mandateNow)
	ids := []string{dep, dep2}
	sort.Strings(ids)
	want := "several running runs wait for deployer: " + strings.Join(ids, ", ")
	w, got = m.get("deployer", mandateDeployCmd, "")
	if w.Code != http.StatusOK || got["ok"] != false || got["why"] != want || got["run"] != "" || got["step"] != "" {
		t.Fatalf("two runs of deployer: %d %v, want why=%q", w.Code, got, want)
	}
}

func TestMandateNeedsRoleCommandAndARunID(t *testing.T) {
	m := newMandateEnv(t)
	for _, c := range []struct{ query, want string }{
		{"command=x", "role is required"},
		{"role=deployer", "command is required"},
		{"role=deployer&command=x&run=bad", "bad run id"},
	} {
		w := m.do("GET", "/api/v1/mandate?"+c.query, "bot-alice", nil)
		got := decode(t, w)
		if w.Code != http.StatusBadRequest || got["error"] != c.want {
			t.Fatalf("%s: got %d %v, want 400 %q", c.query, w.Code, got, c.want)
		}
	}
	w, got := m.get("deployer", "x", "run-ffffffffffff")
	if w.Code != http.StatusOK || got["ok"] != false || got["why"] != "run run-ffffffffffff not found" || got["run"] != "" || got["step"] != "" {
		t.Fatalf("an unknown run: %d %v", w.Code, got)
	}
}

func TestMandateRefusesAMirrorRun(t *testing.T) {
	m := newMandateEnv(t)
	id := "run-0000000000d1"
	if _, err := m.p.store.AddRunEvents(m.name, id, m.n, "bot-alice", mandateNow, []RunEvent{
		{T: "t", TS: mandateNow, Ev: "notified", Origin: OriginMirror},
	}); err != nil {
		t.Fatal(err)
	}
	w, got := m.get("deployer", mandateDeployCmd, id)
	if w.Code != http.StatusOK || got["ok"] != false || got["why"] != "the run is not the plugin's" || got["run"] != id || got["step"] != "" {
		t.Fatalf("a mirror run: %d %v", w.Code, got)
	}
}

func TestMandateCoversARecoveryStepOfAFailedRun(t *testing.T) {
	m := newMandateEnv(t)
	id := "run-0000000000e1"
	m.newRun(id, "stopped", "alice", mandateNow,
		RunEvent{Ev: "start", Step: "0100-deploy", By: "deployer"},
		RunEvent{Ev: "fail", Step: "0100-deploy", By: "deployer", Why: "the deploy failed"})
	cmd := "ansible-playbook deploy-main.yml --tags rollback"
	w, got := m.get("deployer", cmd, id)
	want := "the go of run " + id + " (step 0900-rollback — Roll the release back, @alice) covers the command: step's command"
	if w.Code != http.StatusOK || got["ok"] != true || got["why"] != want || got["run"] != id || got["step"] != "0900-rollback" {
		t.Fatalf("a recovery step: %d %v, want %q", w.Code, got, want)
	}
	// a stopped run with no recovery step in hand stays refused
	stopped := "run-0000000000e2"
	m.newRun(stopped, "stopped", "alice", mandateNow,
		RunEvent{Ev: "start", Step: "0100-deploy", By: "deployer"},
		RunEvent{Ev: "stop", Step: "0100-deploy", By: "deployer", Why: "not now"})
	w, got = m.get("deployer", cmd, stopped)
	if w.Code != http.StatusOK || got["ok"] != false || got["why"] != "the run is not running: stopped" || got["run"] != stopped || got["step"] != "" {
		t.Fatalf("a stopped run without recovery: %d %v", w.Code, got)
	}
}

func TestMandateNonAnsibleNeedsTheWholeCommand(t *testing.T) {
	m := newMandateEnv(t)
	id := "run-0000000000b2"
	m.newRun(id, PhaseRunning, "alice", mandateNow, doneEv("0100-deploy"), doneEv("0200-roll"))
	w, got := m.get("deployer", "ssh host-a docker restart other", id)
	want := "the command is not of step 0300-web of run " + id
	if w.Code != http.StatusOK || got["ok"] != false || got["why"] != want || got["run"] != id || got["step"] != "0300-web" {
		t.Fatalf("another non-ansible command: %d %v, want %q", w.Code, got, want)
	}
	w, got = m.get("deployer", "ssh host-a docker restart web", id)
	if w.Code != http.StatusOK || got["ok"] != true || got["run"] != id || got["step"] != "0300-web" {
		t.Fatalf("the step's own non-ansible command: %d %v", w.Code, got)
	}
}

func TestMandateFromTheStandingAgreementOfAGoNoneRun(t *testing.T) {
	m := newMandateEnv(t)
	concept := strings.Replace(mandatePlan, "## Proposal",
		"autorun:\n  by:     deployer\n  values: PIN matches /[0-9a-f]+/\n  limit:  3 per 1d\n  go:     none\n  term:   2h\n\n## Proposal", 1)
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
	now := m.now.Unix()
	st := &Standing{Playbook: m.name, Digest: vi.conceptDigest, GivenBy: "alice", GivenAt: now - 100, Record: "rec-st-1", Card: "card-st-1", TermSecs: 7200}
	if err := m.p.store.AddStanding(st); err != nil {
		t.Fatal(err)
	}
	newRun := func(id string, standingID int64) {
		r := Run{ID: id, Playbook: m.name, Version: latest.N, StartedAt: now, StartedBy: "bot-alice", Phase: PhaseRunning, Trigger: "autorun",
			RequestedBy: "bot-alice", GoBy: "bot-alice", GoAt: now, Values: values, Digest: digest, Thread: "thread1", Channel: "chan1", StandingID: standingID}
		first := RunEvent{T: "t", TS: float64(now), Ev: "run-requested", By: "bot-alice", Origin: OriginPlugin}
		if err := m.p.store.CreateRequest(r, first, RequestLimit{}); err != nil {
			t.Fatal(err)
		}
	}
	id := "run-0000000000f1"
	newRun(id, st.ID)
	when := time.Unix(st.GivenAt, 0).UTC().Format("2006-01-02 15:04 UTC")
	until := time.Unix(st.Until, 0).UTC().Format("2006-01-02 15:04 UTC")
	want := fmt.Sprintf("the standing agreement of %s given by @alice at %s (term 2h, until %s) covers the command: step's command; the step's mandate ends at %s (the end of the term)", m.name, when, until, until)
	w, got := m.get("deployer", mandateDeployCmd, id)
	if w.Code != http.StatusOK || got["ok"] != true || got["why"] != want || got["step"] != "0100-deploy" {
		t.Fatalf("the standing agreement is the mandate: %d %v, want %q", w.Code, got, want)
	}
	other := "run-0000000000f2"
	newRun(other, st.ID+999)
	w, got = m.get("deployer", mandateDeployCmd, other)
	if w.Code != http.StatusOK || got["ok"] != false || !strings.Contains(got["why"].(string), "begun under standing agreement") {
		t.Fatalf("another standing agreement: %d %v", w.Code, got)
	}
	m.now = time.Unix(st.Until+1, 0)
	w, got = m.get("deployer", mandateDeployCmd, id)
	if w.Code != http.StatusOK || got["ok"] != false || got["why"] != "the standing agreement of retire has expired (term 2h)" {
		t.Fatalf("expired: %d %v", w.Code, got)
	}
	st2 := &Standing{Playbook: m.name, Digest: vi.conceptDigest, GivenBy: "alice", GivenAt: m.now.Unix(), Record: "rec-st-2", Card: "card-st-2", TermSecs: 7200}
	if err := m.p.store.AddStanding(st2); err != nil {
		t.Fatal(err)
	}
	id3 := "run-0000000000f3"
	newRun(id3, st2.ID)
	w, got = m.get("deployer", mandateDeployCmd, id3)
	if w.Code != http.StatusOK || got["ok"] != true || !strings.Contains(got["why"].(string), "the standing agreement of retire given by @alice") {
		t.Fatalf("given again: %d %v", w.Code, got)
	}
	if _, err := m.p.store.WithdrawStandings(m.name, "", m.now.Unix(), "withdrawn on the card of carol"); err != nil {
		t.Fatal(err)
	}
	w, got = m.get("deployer", mandateDeployCmd, id3)
	if w.Code != http.StatusOK || got["ok"] != false || got["why"] != "the standing agreement of retire was withdrawn" {
		t.Fatalf("withdrawn: %d %v", w.Code, got)
	}
}

// the refusal of a command says why, in one short line, with the way out; a refusal stays a refusal (D50, D69)
func TestMandateRefusalSaysWhy(t *testing.T) {
	m := newMandateEnv(t)
	id := "run-0000000000c1"
	m.newRun(id, PhaseRunning, "alice", mandateNow)
	pre := "the command is not of step 0100-deploy of run " + id + ": "
	hint := "; escapes are not read — put the remote part in single quotes, unescaped (ssh host 'cd …; ansible-playbook …; echo rc=$?')"
	inner := "cd /srv/ansible/src && ansible-playbook deploy-main.yml -e app_version=3ec003bbc > /var/log/d.log 2>&1; echo rc=%s"
	cases := []struct{ name, cmd, why string }{
		{"a backslash in double quotes", `ssh host-a "` + fmt.Sprintf(inner, `\$?`) + `"`, pre + "the command holds a backslash" + hint},
		{"a backtick", "ssh host-a '" + fmt.Sprintf(inner, "`id`") + "'", pre + "the command holds a backtick" + hint},
		{"a command substitution", "ssh host-a '" + fmt.Sprintf(inner, "$(id)") + "'", pre + "the command holds a command substitution $(" + hint},
		{"a newline", "ssh host-a '" + fmt.Sprintf(inner, "0") + "\nid'", pre + "the command holds a newline" + hint},
		{"another host", "ssh host-z '" + fmt.Sprintf(inner, "0") + "'", pre + "the ssh host host-z is not one the step's command names"},
		{"another file", "ansible-playbook deploy-other.yml", pre + "the playbook file deploy-other.yml is not the step's"},
		{"another pin", "ansible-playbook deploy-main.yml -e app_version=deadbeef", pre + "the value of -e is not the step's"},
		{"another program", "ssh host-a docker restart web", "the command is not of step 0100-deploy of run " + id},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w, got := m.get("deployer", c.cmd, id)
			why, _ := got["why"].(string)
			if w.Code != http.StatusOK || got["ok"] != false || why != c.why || got["step"] != "0100-deploy" {
				t.Fatalf("got %d %v, want ok=false why=%q", w.Code, got, c.why)
			}
			if len([]rune(why)) > 300 || strings.ContainsAny(why, "\n\r\t") {
				t.Fatalf("the reason is not one short line: %q", why)
			}
		})
	}
	// the covered command answers as before
	w, got := m.get("deployer", "ssh host-a 'cd /srv/ansible/src && ansible-playbook deploy-main.yml -e app_version=3ec003bbc > /var/log/d.log 2>&1; echo rc=$?'", id)
	if w.Code != http.StatusOK || got["ok"] != true || !strings.Contains(got["why"].(string), "covers the command: step's command") {
		t.Fatalf("got %d %v", w.Code, got)
	}
}

// a refusal names only what the role sent: a value of the run (the pin of the step's own command) is never in it
func TestMandateRefusalKeepsTheRunsValuesOut(t *testing.T) {
	m := newMandateEnv(t)
	id := "run-0000000000c2"
	m.newRun(id, PhaseRunning, "alice", mandateNow)
	for _, cmd := range []string{
		"ansible-playbook deploy-main.yml -e app_version=deadbeef",
		"ansible-playbook deploy-main.yml -l prod -e app_version=3ec003bbc",
		"ssh host-z 'ansible-playbook deploy-main.yml -e app_version=3ec003bbc'",
		"ansible-playbook deploy-other.yml -e app_version=3ec003bbc",
	} {
		w, got := m.get("deployer", cmd, id)
		why, _ := got["why"].(string)
		if w.Code != http.StatusOK || got["ok"] != false || why == "" {
			t.Fatalf("%q: got %d %v", cmd, w.Code, got)
		}
		if strings.Contains(why, "3ec003bbc") && !strings.Contains(cmd, "3ec003bbc") {
			t.Fatalf("%q: the reason holds a value the role did not send: %q", cmd, why)
		}
	}
	// the value of the step's own pin is not echoed back even when the role's wrong one is close
	_, got := m.get("deployer", "ansible-playbook deploy-main.yml -e app_version=deadbeef", id)
	if strings.Contains(got["why"].(string), "deadbeef") || strings.Contains(got["why"].(string), "3ec003bbc") {
		t.Fatalf("the reason names a pin: %v", got["why"])
	}
}

// a piece of the role's words in a reason is one short line: no control character, cut with an ellipsis
func TestMandateCutMakesOneShortLine(t *testing.T) {
	if got := mandateCut("a\nb\tc\x00d", 40); got != "a b c d" {
		t.Fatalf("got %q", got)
	}
	if got := mandateCut(strings.Repeat("é", 50), 10); got != strings.Repeat("é", 10)+"…" {
		t.Fatalf("got %q", got)
	}
	if got := mandateCut("  short  ", 10); got != "short" {
		t.Fatalf("got %q", got)
	}
}

// the answer says `kind: command` only for a command that does not match the role's step in hand: the bridge speaks up for that one
func TestMandateKindMarksOnlyACommandMismatch(t *testing.T) {
	m := newMandateEnv(t)
	id := "run-0000000000c3"
	m.newRun(id, PhaseRunning, "alice", mandateNow)
	for _, cmd := range []string{"ansible-playbook deploy-other.yml", "ssh host-a docker restart web", "aipb playbook start " + id + " 0200-roll", "ssh host-a 'echo \\$?'"} {
		_, got := m.get("deployer", cmd, id)
		if got["ok"] != false || got["kind"] != "command" {
			t.Fatalf("%q: got %v", cmd, got)
		}
	}
	_, got := m.get("deployer", mandateDeployCmd, id)
	if got["ok"] != true || got["kind"] != nil {
		t.Fatalf("a covered command: %v", got)
	}
	// general refusals carry no kind
	_, got = m.get("builder", mandateDeployCmd, id)
	if got["ok"] != false || got["kind"] != nil {
		t.Fatalf("another role's step: %v", got)
	}
	nogo := "run-0000000000c4"
	m.newRun(nogo, PhaseRunning, "", 0)
	_, got = m.get("deployer", mandateDeployCmd, nogo)
	if got["ok"] != false || got["kind"] != nil {
		t.Fatalf("a run without a go: %v", got)
	}
	_, got = m.get("deployer", mandateDeployCmd, "run-0000000000ff")
	if got["ok"] != false || got["kind"] != nil {
		t.Fatalf("an unknown run: %v", got)
	}
}

// the longest reason with a 30-character step and a 20-character run still holds its whole hint
func TestMandateTheHintSurvivesTheCut(t *testing.T) {
	why := "the command is not of step " + strings.Repeat("s", 30) + " of run " + strings.Repeat("r", 20) + ": " + mandateEscapeWhy("a command substitution $(")
	got := mandateCut(why, mandateWhyMax)
	if got != why || len([]rune(why)) > mandateWhyMax || !strings.HasSuffix(got, "echo rc=$?')") {
		t.Fatalf("%d runes: %q", len([]rune(why)), got)
	}
}

// the format characters (a right-to-left override) are dropped as the control characters are
func TestMandateCutDropsFormatCharacters(t *testing.T) {
	if got := mandateCut("a\u202eb\u200bc", 40); got != "abc" {
		t.Fatalf("got %q", got)
	}
}

// no value the step's `do` holds and the role did not send itself comes back in a refusal
func TestMandateRefusalNeverEchoesTheStepsOwnValues(t *testing.T) {
	m := newMandateEnv(t)
	cases := []struct {
		name   string
		done   []RunEvent
		values []string
		cmds   []string
	}{
		{"deploy", nil, []string{"/srv/ansible/src", "3ec003bbc", "host-a", "/var/log/"}, []string{
			"ansible-playbook deploy-other.yml",
			"ansible-playbook deploy-main.yml -e app_version=deadbeef",
			"ansible-playbook deploy-main.yml -e x=1 -l prod",
			"ansible-playbook deploy-main.yml -u root",
			"ansible-playbook deploy-main.yml host-b",
			"ssh host-z 'cd /tmp && ansible-playbook deploy-main.yml'",
			"ssh host-z \"cd /tmp; ansible-playbook deploy-main.yml; echo rc=\\$?\"",
			"ssh host-z 'ansible-playbook deploy-main.yml `id`'",
			"ssh host-z 'ansible-playbook deploy-main.yml $(id)'",
			"ssh host-z 'ansible-playbook deploy-main.yml'\nid",
			"ssh host-z 'cd /tmp && ansible-playbook deploy-main.yml'",
			"ssh host-z docker restart web",
		}},
		{"roll", []RunEvent{doneEv("0100-deploy")}, []string{"inventories/hosts.ini", "staging", "3ec003bbc", "deploy-instances.yml"}, []string{
			"ansible-playbook deploy-other.yml",
			"ansible-playbook deploy-x.yml -i other.ini --limit prod -e app_version=deadbeef",
			"ansible-playbook deploy-x.yml -i other.ini",
			"ansible-playbook deploy-x.yml -l prod",
			"ansible-playbook deploy-x.yml --limit=prod",
			"ansible-playbook deploy-x.yml -e app_version=deadbeef",
			"ansible-playbook deploy-x.yml --diff",
			"ssh host-z 'ansible-playbook deploy-x.yml --limit prod'",
		}},
	}
	for i, c := range cases {
		id := fmt.Sprintf("run-0000000000d%d", i+1)
		m.newRun(id, PhaseRunning, "alice", mandateNow, c.done...)
		for _, cmd := range c.cmds {
			_, got := m.get("deployer", cmd, id)
			why, _ := got["why"].(string)
			if got["ok"] != false || got["kind"] != "command" {
				t.Fatalf("%s %q: got %v", c.name, cmd, got)
			}
			for _, v := range c.values {
				if !strings.Contains(cmd, v) && strings.Contains(why, v) {
					t.Fatalf("%s %q: the reason holds %q the role did not send: %q", c.name, cmd, v, why)
				}
			}
		}
	}
}
