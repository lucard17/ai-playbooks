package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
)

// Slice 1 of playbook-plugin-run, "authority": a run is `plugin` or `mirror`; for a `plugin` run the plugin's journal is the only
// source of the marks, written under the rules of stage 3 with the digests the server computes; a mark that was written offline
// is sent late and kept once; a local run is adopted only when the two folds agree.

const authPlan = "# Playbook: t\nGoal: g\nApprovers: alice\n\n| # | Step | Who | After | Done when | If not |\n|---|------|-----|-------|-----------|--------|\n" +
	"| 1 | build | alice-builder | | built | fix 2 |\n" +
	"| 2 | ship | alice-builder, alice-ops | 1 | shipped | stop |\n" +
	"| 3 | look | alice | 2 | looked | stop |\n"

type authEnv struct {
	*agreeEnv
	run string
}

// newAuthEnv: a playbook "retire" of alice (agreed), a `plugin` run of it, the accounts of the fake server.
func newAuthEnv(t *testing.T) *authEnv {
	a := &authEnv{agreeEnv: newAgreeEnv(t), run: "run-auth-1"}
	a.share(authPlan)
	a.agreePress()
	if err := a.p.store.NewPluginRun(a.name, a.run, a.n, "bot-alice", 1000); err != nil {
		t.Fatal(err)
	}
	return a
}

// agreePress agrees to the latest version by a real press, the way a person does.
func (a *authEnv) agreePress() {
	a.t.Helper()
	rec := a.press(a.card(cardOpts{}), pressOpts{})
	if w := a.agree("bot-alice", rec.Id, a.n); w.Code != http.StatusCreated {
		a.t.Fatalf("agree: %d %s", w.Code, w.Body.String())
	}
}

func (a *authEnv) mark(user string, body map[string]any) *httptest.ResponseRecorder {
	return a.do("POST", "/api/v1/runs/"+a.run+"/marks", user, body)
}

func (a *authEnv) must(w *httptest.ResponseRecorder, code int, why string) map[string]any {
	a.t.Helper()
	if w.Code != code || !strings.Contains(w.Body.String(), why) {
		a.t.Fatalf("want %d with %q, got %d %s", code, why, w.Code, w.Body.String())
	}
	return decode(a.t, w)
}

func (a *authEnv) events() []RunEvent {
	a.t.Helper()
	evs, err := a.p.store.RunEvents(a.run)
	if err != nil {
		a.t.Fatal(err)
	}
	return evs
}

func (a *authEnv) runView() map[string]any {
	return decode(a.t, a.do("GET", "/api/v1/runs/"+a.run, "bob", nil))
}

// step1 starts and finishes step 1 as its actor.
func (a *authEnv) step1() {
	a.t.Helper()
	a.must(a.mark("bot-alice", map[string]any{"ev": "start", "step": "1", "sid": "s1"}), 200, "")
	a.must(a.mark("bot-alice", map[string]any{"ev": "done", "step": "1", "sid": "s1", "proof": "built"}), 200, "")
}

// actCard is the card of the edge that asks a person for an act: its title names the run and the step, its command block is the act's line.
func (a *authEnv) actCard(run, step, ev string, requester ...string) *model.Post {
	by := "bot-alice"
	if len(requester) > 0 {
		by = requester[0]
	}
	line := markLine(run, step, ev)
	text := a.headed(by, nil, "🛡 **Confirm: do the step"+markTitleSuffix(run, step)+"**\nRead the plan: /plug/ai-playbooks/retire\n\n**Commands:**\n```\n"+line+"\n```")
	return a.card(cardOpts{block: line, text: text, requester: by})
}

// ── 1.1 the columns ──────────────────────────────────────────────────────────────────────────────────────────────

func TestAuthorityEveryRunThatTheMirrorMadeReadsMirror(t *testing.T) {
	e := newEnv(t)
	e.shareRunPlan("delivery", "alice")
	if m := decode(t, e.send("delivery", "run-mirror1", "alice", 1, ev(0, "notified", ""))); m["authority"] != "mirror" {
		t.Fatalf("the mirror's answer names the authority, so that a tool knows this plugin can adopt: %v", m)
	}
	m := decode(t, e.do("GET", "/api/v1/runs/run-mirror1", "bob", nil))
	if m["authority"] != "mirror" {
		t.Fatalf("authority = %v", m["authority"])
	}
	evs, _ := e.p.store.RunEvents("run-mirror1")
	if evs[0].Origin != "aipb" || evs[0].Late || evs[0].ClientAt != 0 {
		t.Fatalf("a mirrored line is of origin aipb, on time: %+v", evs[0])
	}
}

func TestAuthorityTheMirrorRouteNeverSetsTheServersFacts(t *testing.T) {
	e := newEnv(t)
	e.shareRunPlan("delivery", "alice")
	forged := ev(0, "notified", "", "origin", "plugin", "record", "x")
	forged["late"], forged["client_at"] = true, 5
	e.send("delivery", "run-mirror1", "alice", 1, forged)
	evs, _ := e.p.store.RunEvents("run-mirror1")
	if evs[0].Origin != "aipb" || evs[0].Late || evs[0].ClientAt != 0 || evs[0].Record != "" {
		t.Fatalf("a body sets none of origin, late, client_at, record: %+v", evs[0])
	}
}

// ── 1.2 the two routes ───────────────────────────────────────────────────────────────────────────────────────────

func TestAuthorityTwoSourcesNeverExist(t *testing.T) {
	a := newAuthEnv(t)
	w := a.send(a.name, a.run, "bot-alice", a.n, ev(0, "start", "1"))
	m := a.must(w, http.StatusConflict, "this run is the plugin's")
	if m["reason"] != "plugin" {
		t.Fatalf("reason %v", m["reason"])
	}
	if len(a.events()) != 0 {
		t.Fatalf("stored %v", a.events())
	}
	// and a mirror run does not take a mark of the plugin's route
	a.send(a.name, "run-mirror1", "bot-alice", a.n, ev(0, "notified", ""))
	w = a.do("POST", "/api/v1/runs/run-mirror1/marks", "bot-alice", map[string]any{"ev": "start", "step": "1", "sid": "s1"})
	if m = a.must(w, http.StatusConflict, "mirror"); m["reason"] != "mirror" {
		t.Fatalf("reason %v", m["reason"])
	}
}

func TestAuthorityTheActorsAccountWritesTheMarkAndTheServerComputesTheDigests(t *testing.T) {
	a := newAuthEnv(t)
	forged := map[string]any{"ev": "start", "step": "1", "sid": "s1", "sha": "forged", "sfp": "forged", "by": "bob", "as": "bob", "origin": "aipb", "ts": 5}
	m := a.must(a.mark("bot-alice", forged), 200, "")
	got := a.events()
	if len(got) != 1 {
		t.Fatalf("%v", got)
	}
	e := got[0]
	vs, _ := a.p.store.Versions(a.name)
	plan, _ := ParsePlan(vs[a.n-1].Text)
	if e.SHA != a.digest || e.SFP != Fingerprint(plan.Steps[0]) || e.By != "alice-builder" || e.SentBy != "bot-alice" || e.Origin != "plugin" || e.As != "" || e.Late {
		t.Fatalf("the server writes sha, sfp, by and origin itself: %+v", e)
	}
	if e.TS < 1e9 {
		t.Fatalf("the time is the server's: %v", e.TS)
	}
	fold, _ := m["fold"].(map[string]any)
	if marks, _ := fold["marks"].(map[string]any); marks["1"] != "run" {
		t.Fatalf("the answer is the fold: %v", m)
	}
	if v := a.runView(); v["status"] != "running" || v["authority"] != "plugin" {
		t.Fatalf("%v", v)
	}
}

func TestAuthorityWhoMayWriteAMark(t *testing.T) {
	a := newAuthEnv(t)
	start := map[string]any{"ev": "start", "step": "1", "sid": "s1"}
	for user, want := range map[string]int{"bot-bob": 403, "bob": 403, "carol": 403, "ghost": 403, "bot-alice2": 403} {
		if w := a.mark(user, start); w.Code != want {
			t.Fatalf("%s: %d %s", user, w.Code, w.Body.String())
		}
	}
	if c := a.mark("", start).Code; c != 401 {
		t.Fatalf("no header: %d", c)
	}
	if len(a.events()) != 0 {
		t.Fatalf("a refused mark is stored: %v", a.events())
	}
	// a person marks the steps of the bots she owns
	m := a.must(a.mark("alice", start), 200, "")
	if ev := m["event"].(map[string]any); ev["by"] != "alice-builder" || ev["sent_by"] != "alice" {
		t.Fatalf("%v", m)
	}
	if got := a.events()[0]; got.SentBy != "alice" {
		t.Fatalf("the person who sent it is recorded: %+v", got)
	}
}

func TestAuthorityABotNeverMarksAPersonsStepAndAPersonsActNeedsAnEdgeRecord(t *testing.T) {
	a := newAuthEnv(t)
	a.step1()
	a.must(a.mark("bot-alice", map[string]any{"ev": "start", "step": "2", "sid": "s2"}), 200, "")
	a.must(a.mark("bot-alice", map[string]any{"ev": "done", "step": "2", "sid": "s2", "proof": "shipped"}), 200, "")
	done := map[string]any{"ev": "done", "step": "3", "sid": "s3", "proof": "looked"}
	a.must(a.mark("bot-alice", done), 403, "a person")
	a.must(a.mark("alice", done), 403, "edge")
	a.must(a.mark("bot-bob", done), 403, "is alice's") // another person's bot does not even carry it
	n := len(a.events())

	line := markLine(a.run, "3", "done")
	press := func(o pressOpts) string { // every press on a card of its own: the first press on a card decides it
		if o.block == nil {
			o.block = []any{line}
		}
		return a.press(a.actCard(a.run, "3", "done"), o).Id
	}
	// a press by another person, a press that names another act, a press that said no: none counts
	with := func(rec string) map[string]any {
		return map[string]any{"ev": "done", "step": "3", "sid": "s3", "proof": "looked", "record": rec}
	}
	a.must(a.mark("bot-alice", with(press(pressOpts{user: "carol"}))), 403, "the step's person")
	a.must(a.mark("bot-alice", with(press(pressOpts{block: []any{markLine(a.run, "3", "stop")}}))), 403, "does not name this act")
	a.must(a.mark("bot-alice", with(press(pressOpts{answer: "no"}))), 403, "yes")
	a.must(a.mark("bot-alice", with(press(pressOpts{user: "bot-alice"}))), 403, "not made by a person")
	a.must(a.mark("bot-alice", with(press(pressOpts{hash: "00"}))), 403, "text") // a card edited after the press
	strange := a.card(cardOpts{block: line, requester: "bot-bob"})               // a card another person's bot asked for
	a.must(a.mark("bot-alice", with(a.press(strange, pressOpts{block: []any{line}, requester: "bot-bob"}).Id)), 403, "asked for")
	a.must(a.mark("bot-alice", with(press(pressOpts{author: "mallory", recAuthor: "mallory"}))), 403, "edge")
	if len(a.events()) != n {
		t.Fatalf("a refused act is stored")
	}
	// alice's own press, carried by her bot (or by herself)
	rec := press(pressOpts{})
	m := a.must(a.mark("bot-alice", with(rec)), 200, "")
	e := a.events()[n]
	if e.Ev != "done" || e.By != "alice" || e.Via != "edge-card" || e.Record != rec || e.SentBy != "bot-alice" {
		t.Fatalf("%+v", e)
	}
	if v := a.runView(); v["status"] != "done" || m["fold"] == nil {
		t.Fatalf("%v", v)
	}
}

func TestAuthorityOnePressRecordGivesOneAct(t *testing.T) {
	a := newAuthEnv(t)
	a.step1()
	a.must(a.mark("bot-alice", map[string]any{"ev": "start", "step": "2", "sid": "s2"}), 200, "")
	a.must(a.mark("bot-alice", map[string]any{"ev": "done", "step": "2", "sid": "s2", "proof": "shipped"}), 200, "")
	line := markLine(a.run, "3", "done")
	rec := a.press(a.actCard(a.run, "3", "done"), pressOpts{block: []any{line}}).Id
	body := map[string]any{"ev": "done", "step": "3", "sid": "s3", "proof": "looked", "record": rec}
	a.must(a.mark("bot-alice", body), 200, "")
	// the same record again for the same act is the resend that changes nothing; it is not another act
	if m := a.must(a.mark("bot-alice", body), 200, ""); m["dup"] != true {
		t.Fatalf("%v", m)
	}
	if len(a.events()) != 5 {
		t.Fatalf("%d events", len(a.events()))
	}
}

const confirmPlan = "# Playbook: t\nGoal: g\nApprovers: alice, carol\n\n| # | Step | Who | After | Done when | If not | Confirm |\n|---|------|-----|-------|-----------|--------|---------|\n" +
	"| 1 | build | alice-builder | | built | fix 3 | yes |\n"

func TestAuthorityTheGoOfAConfirmStepIsAPersonsActOfAnApprover(t *testing.T) {
	a := newAuthEnv(t)
	a.share(confirmPlan)
	a.agreePress()
	a.run = "run-auth-3"
	if err := a.p.store.NewPluginRun(a.name, a.run, a.n, "bot-alice", 1000); err != nil {
		t.Fatal(err)
	}
	start := map[string]any{"ev": "start", "step": "1", "sid": "s1"}
	a.must(a.mark("bot-alice", start), 409, "go")
	line := markLine(a.run, "1", "go")
	card := a.actCard(a.run, "1", "go")
	rec := func(sid string, o pressOpts) map[string]any {
		o.block = []any{line}
		return map[string]any{"ev": "go", "step": "1", "sid": sid, "record": a.press(card, o).Id}
	}
	a.must(a.mark("bot-alice", map[string]any{"ev": "go", "step": "1", "sid": "g1"}), 403, "edge")
	a.must(a.mark("bot-bob", rec("g1", pressOpts{})), 403, "is alice-builder's") // the go is carried by the step's side only
	a.must(a.mark("bot-alice", rec("g1", pressOpts{user: "mallory"})), 403, "Approvers")
	// the server's own limit of who may press: carol is an approver of the plan, not a confirmer of the server
	a.srv.settings["Confirmers"] = "alice"
	a.must(a.mark("bot-alice", rec("g1", pressOpts{user: "carol"})), 403, "confirmers")
	delete(a.srv.settings, "Confirmers")
	first := rec("g1", pressOpts{})
	a.must(a.mark("bot-alice", first), 200, "")
	a.must(a.mark("bot-alice", rec("g3", pressOpts{})), 409, "given already")
	a.must(a.mark("bot-alice", start), 200, "")
	if v := a.runView(); v["current_by"] != "alice-builder" {
		t.Fatalf("%v", v)
	}
	// one go, one start: after a failed round the same press is not a second go
	a.must(a.mark("bot-alice", map[string]any{"ev": "fail", "step": "1", "sid": "s1", "why": "red"}), 200, "")
	again := map[string]any{"ev": "go", "step": "1", "sid": "g2", "record": first["record"]}
	a.must(a.mark("bot-alice", again), 409, "press record")
	a.must(a.mark("bot-alice", start), 409, "go")
}

func TestAuthorityAStepMustBeReadyAndHeldByTheActor(t *testing.T) {
	a := newAuthEnv(t)
	b := func(ev, step string, kw ...string) map[string]any {
		m := map[string]any{"ev": ev, "step": step, "sid": "s1"}
		for i := 0; i+1 < len(kw); i += 2 {
			m[kw[i]] = kw[i+1]
		}
		return m
	}
	a.must(a.mark("bot-alice", b("done", "1", "proof", "x")), 409, "is wait")
	a.must(a.mark("bot-alice", b("start", "2")), 409, "waits for step 1")
	a.must(a.mark("bot-alice", b("start", "9")), 404, "no step 9")
	a.must(a.mark("bot-alice", b("jump", "1")), 400, "ev")
	a.must(a.mark("bot-alice", b("start", "1")), 200, "")
	a.must(a.mark("bot-alice", b("start", "1", "sid", "s9")), 409, "is run")
	a.must(a.mark("bot-alice", b("done", "1")), 400, "proof")
	a.must(a.mark("bot-alice", b("fail", "1")), 400, "why")
	a.must(a.mark("bot-alice", b("done", "1", "proof", "built")), 200, "")
	// the fix round: a failed step goes back to wait and may start again by the same session
	a.must(a.mark("bot-alice", b("start", "2", "sid", "s2")), 200, "")
	a.must(a.mark("bot-alice", b("fail", "2", "sid", "s2", "why", "red")), 200, "")
	if len(a.events()) != 4 {
		t.Fatalf("%d events", len(a.events()))
	}
}

func TestAuthorityOnlyTheHolderMarksAStepWithSeveralPerformers(t *testing.T) {
	a := newAuthEnv(t)
	a.step1()
	a.must(a.mark("bot-alice", map[string]any{"ev": "start", "step": "2", "sid": "s2"}), 200, "")
	if h := a.events()[2]; h.As != "alice-builder" || h.By != "alice-builder" {
		t.Fatalf("a listed step records who of the list holds it: %+v", h)
	}
	done := map[string]any{"ev": "done", "step": "2", "sid": "s5", "proof": "x"}
	a.must(a.mark("bot-alice2", done), 409, "alice-builder")
	a.must(a.mark("bot-alice2", map[string]any{"ev": "take", "step": "2", "sid": "s5"}), 400, "why")
	a.must(a.mark("bot-alice2", map[string]any{"ev": "take", "step": "2", "sid": "s5", "why": "gone"}), 200, "")
	a.must(a.mark("bot-alice", map[string]any{"ev": "done", "step": "2", "sid": "s2", "proof": "x"}), 409, "alice-ops")
	a.must(a.mark("bot-alice2", done), 200, "")
}

func TestAuthorityAFinalRunTakesNoMark(t *testing.T) {
	a := newAuthEnv(t)
	a.must(a.mark("bot-alice", map[string]any{"ev": "start", "step": "1", "sid": "s1"}), 200, "")
	a.must(a.mark("bot-alice", map[string]any{"ev": "stop", "step": "1", "sid": "s1", "why": "enough"}), 200, "")
	a.must(a.mark("bot-alice", map[string]any{"ev": "start", "step": "1", "sid": "s7"}), 409, "final")
	if v := a.runView(); v["state"] != "stopped" {
		t.Fatalf("%v", v)
	}
}

func TestAuthorityNoMarkWithoutTheAgreementOfItsVersion(t *testing.T) {
	a := newAuthEnv(t)
	a.share(authPlan + "\nNote: edited\n") // a new version ends the agreement of the old one
	a.must(a.mark("bot-alice", map[string]any{"ev": "start", "step": "1", "sid": "s1"}), 409, "agreement")
	// a version nobody agreed
	a.share(authPlan + "\nNote: edited again\n")
	if err := a.p.store.NewPluginRun(a.name, "run-auth-2", a.n, "bot-alice", 1000); err != nil {
		t.Fatal(err)
	}
	w := a.do("POST", "/api/v1/runs/run-auth-2/marks", "bot-alice", map[string]any{"ev": "start", "step": "1", "sid": "s1"})
	a.must(w, 409, "agreement")
}

func TestAuthorityAMarkIsKeyedByRunStepEvAndSid(t *testing.T) {
	a := newAuthEnv(t)
	start := map[string]any{"ev": "start", "step": "1", "sid": "s1"}
	a.must(a.mark("bot-alice", start), 200, "")
	m := a.must(a.mark("bot-alice", start), 200, "")
	if m["dup"] != true || len(a.events()) != 1 {
		t.Fatalf("a resend is a no-op: %v %d", m, len(a.events()))
	}
	done := map[string]any{"ev": "done", "step": "1", "sid": "s1", "proof": "built"}
	a.must(a.mark("bot-alice", done), 200, "")
	// the resend of the last mark after the answer was lost, with another sid, is another mark: refused, not stored twice
	a.must(a.mark("bot-alice", map[string]any{"ev": "done", "step": "1", "sid": "s2", "proof": "built"}), 409, "")
	if m = a.must(a.mark("bot-alice", done), 200, ""); m["dup"] != true || len(a.events()) != 2 {
		t.Fatalf("%v", m)
	}
}

func TestAuthorityNoRouteUpdatesOrDeletesAMark(t *testing.T) {
	a := newAuthEnv(t)
	a.step1()
	for _, method := range []string{"PUT", "PATCH", "DELETE"} {
		for _, path := range []string{"/api/v1/runs/" + a.run + "/marks", "/api/v1/runs/" + a.run + "/marks/0", "/api/v1/runs/" + a.run} {
			if w := a.do(method, path, "bot-alice", map[string]any{"ev": "start"}); w.Code < 400 {
				t.Fatalf("%s %s: %d", method, path, w.Code)
			}
		}
	}
	if len(a.events()) != 2 {
		t.Fatalf("%v", a.events())
	}
}

func TestAuthorityABadMarkIsRefused(t *testing.T) {
	a := newAuthEnv(t)
	for name, body := range map[string]map[string]any{
		"a control character": {"ev": "start", "step": "1", "sid": "s\x01"},
		"no sid":              {"ev": "start", "step": "1"},
		"a long proof":        {"ev": "done", "step": "1", "sid": "s1", "proof": strings.Repeat("x", maxRunLong+1)},
		"no step":             {"ev": "start", "sid": "s1"},
	} {
		if w := a.mark("bot-alice", body); w.Code != 400 {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}
	r := httptest.NewRequest("POST", "/api/v1/runs/"+a.run+"/marks", strings.NewReader("{"))
	r.Header.Set("Mattermost-User-Id", "bot-alice")
	w := httptest.NewRecorder()
	a.p.ServeHTTP(nil, w, r)
	if w.Code != 400 {
		t.Fatalf("bad JSON: %d", w.Code)
	}
	if w := a.do("POST", "/api/v1/runs/nothere01/marks", "bot-alice", map[string]any{"ev": "start", "step": "1", "sid": "s1"}); w.Code != 404 {
		t.Fatalf("no such run: %d", w.Code)
	}
}

// ── 1.3 the late report ──────────────────────────────────────────────────────────────────────────────────────────

func TestLateADoneAfterAnOutageIsAcceptedOnceWithBothTimes(t *testing.T) {
	a := newAuthEnv(t)
	a.must(a.mark("bot-alice", map[string]any{"ev": "start", "step": "1", "sid": "s1"}), 200, "")
	late := map[string]any{"ev": "done", "step": "1", "sid": "s1", "proof": "built", "late": true, "client_at": 1700000000.5}
	a.must(a.mark("bot-alice", late), 200, "")
	m := a.must(a.mark("bot-alice", late), 200, "") // sent twice
	if m["dup"] != true {
		t.Fatalf("%v", m)
	}
	evs := a.events()
	if len(evs) != 2 {
		t.Fatalf("%v", evs)
	}
	e := evs[1]
	if !e.Late || e.ClientAt != 1700000000.5 || e.TS < 1.7e9 || e.TS == e.ClientAt || e.Ev != "done" {
		t.Fatalf("both times, and late: %+v", e)
	}
	// the page shows both times
	got := a.runView()["events"].([]any)[1].(map[string]any)
	if got["late"] != true || got["client_at"] != 1700000000.5 {
		t.Fatalf("%v", got)
	}
}

func TestAMarkThatIsNotLateKeepsTheClientsTimeAndIsNotLate(t *testing.T) {
	a := newAuthEnv(t)
	a.must(a.mark("bot-alice", map[string]any{"ev": "start", "step": "1", "sid": "s1", "client_at": 1}), 200, "")
	if e := a.events()[0]; e.Late || e.ClientAt != 1 {
		t.Fatalf("the client's time is kept as it said, late only when it says so: %+v", e)
	}
}

func TestLateARefusalSaysWhyIsRecordedOnceAndKeepsTheJournal(t *testing.T) {
	a := newAuthEnv(t)
	a.step1()
	a.must(a.mark("bot-alice", map[string]any{"ev": "start", "step": "2", "sid": "s2"}), 200, "")
	a.must(a.mark("bot-alice2", map[string]any{"ev": "take", "step": "2", "sid": "t2", "why": "gone"}), 200, "")
	late := map[string]any{"ev": "done", "step": "2", "sid": "s2", "proof": "x", "late": true, "client_at": 1700000100}
	m := a.must(a.mark("bot-alice", late), 409, "alice-ops")
	if m["reason"] != "taken" {
		t.Fatalf("%v", m)
	}
	a.must(a.mark("bot-alice", late), 409, "alice-ops") // the resend
	var refused []RunEvent
	marks := 0
	for _, e := range a.events() {
		if e.Ev == "late-refused" {
			refused = append(refused, e)
		}
		if e.Ev == "done" && e.Step == "2" {
			marks++
		}
	}
	if marks != 0 || len(refused) != 1 {
		t.Fatalf("the late mark is not in the journal, its refusal is, once: %d %v", marks, a.events())
	}
	r := refused[0]
	if r.Value != "done" || r.SID != "s2" || !strings.Contains(r.Why, "alice-ops") || !r.Late || r.ClientAt != 1700000100 || r.Origin != "plugin" {
		t.Fatalf("%+v", r)
	}
	// the fold did not change: the step is still the taker's
	if v := a.runView(); v["current_by"] != "alice-ops" {
		t.Fatalf("%v", v)
	}
	// a refusal of a mark that is not late is the answer only, nothing is recorded
	n := len(a.events())
	a.must(a.mark("bot-alice", map[string]any{"ev": "done", "step": "2", "sid": "s3", "proof": "x"}), 409, "alice-ops")
	if len(a.events()) != n {
		t.Fatalf("a live refusal is not a line of the journal")
	}
}

func TestLateARefusalWhenTheRunIsFinalOrTheAgreementEnded(t *testing.T) {
	a := newAuthEnv(t)
	a.must(a.mark("bot-alice", map[string]any{"ev": "start", "step": "1", "sid": "s1"}), 200, "")
	late := map[string]any{"ev": "done", "step": "1", "sid": "s1", "proof": "x", "late": true, "client_at": 1700000100}
	a.share(authPlan + "\nNote: edited\n")
	m := a.must(a.mark("bot-alice", late), 409, "agreement")
	if m["reason"] != "agreement-ended" {
		t.Fatalf("%v", m)
	}
	b := newAuthEnv(t)
	b.must(b.mark("bot-alice", map[string]any{"ev": "start", "step": "1", "sid": "s1"}), 200, "")
	b.must(b.mark("alice", map[string]any{"ev": "stop", "step": "1", "sid": "s9", "why": "no"}), 200, "")
	m = b.must(b.mark("bot-alice", late), 409, "final")
	if m["reason"] != "final" {
		t.Fatalf("%v", m)
	}
}

// ── 1.4 adoption ─────────────────────────────────────────────────────────────────────────────────────────────────

// mirrored makes a mirror run whose journal has step 1 started by a session of alice's bot, and returns its id.
func (a *authEnv) mirrored(id string, events ...map[string]any) string {
	a.t.Helper()
	if w := a.send(a.name, id, "bot-alice", a.n, events...); w.Code != 200 {
		a.t.Fatalf("mirror: %d %s", w.Code, w.Body.String())
	}
	return id
}

func (a *authEnv) adopt(user, id string, fold map[string]any) *httptest.ResponseRecorder {
	return a.do("POST", "/api/v1/runs/"+id+"/adopt", user, map[string]any{"fold": fold})
}

func localFold(a *authEnv, marks map[string]any, kw ...any) map[string]any {
	f := map[string]any{"agreed_sha": a.digest, "marks": marks, "holder": map[string]any{}, "started": map[string]any{}}
	for i := 0; i+1 < len(kw); i += 2 {
		f[kw[i].(string)] = kw[i+1]
	}
	return f
}

func TestAdoptEqualFoldsFlipTheRunAndCarryAStartedStep(t *testing.T) {
	a := newAuthEnv(t)
	id := a.mirrored("run-local-1", ev(0, "start", "1", "sha", a.digest, "by", "builder-session"), ev(1, "notified", ""))
	w := a.adopt("bot-alice", id, localFold(a, map[string]any{"1": "run", "2": "wait", "3": "wait"},
		"holder", map[string]any{"1": map[string]any{"by": "builder-session", "as": ""}}, "started", map[string]any{"1": 1000}))
	m := a.must(w, 200, "")
	if m["authority"] != "plugin" {
		t.Fatalf("%v", m)
	}
	run, _ := a.p.store.Run(id)
	evs, _ := a.p.store.RunEvents(id)
	last := evs[len(evs)-1]
	if run.Authority != "plugin" || last.Ev != "adopt" || last.Origin != "plugin" || last.SentBy != "bot-alice" || last.Seq != 2 {
		t.Fatalf("%+v %+v", run, last)
	}
	// the started step keeps its holder and start time, and the holder's done is accepted
	view := decode(t, a.do("GET", "/api/v1/runs/"+id, "bob", nil))
	if view["current_by"] != "builder-session" || view["waiting_since"] != float64(1000) {
		t.Fatalf("%v", view)
	}
	a.run = id
	a.must(a.mark("bot-alice", map[string]any{"ev": "done", "step": "1", "sid": "s1", "proof": "built"}), 200, "")
	// after the flip the mirror route refuses the run
	a.must(a.send(a.name, id, "bot-alice", a.n, ev(2, "notified", "")), 409, "this run is the plugin's")
	// adopting again is not another flip
	if m = a.must(a.adopt("bot-alice", id, localFold(a, map[string]any{})), 200, ""); m["authority"] != "plugin" {
		t.Fatalf("%v", m)
	}
	n := 0
	evs, _ = a.p.store.RunEvents(id)
	for _, e := range evs {
		if e.Ev == "adopt" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d adopt events", n)
	}
}

func TestAdoptDifferentFoldsNameTheFirstDifferingStepAndChangeNothing(t *testing.T) {
	a := newAuthEnv(t)
	id := a.mirrored("run-local-2", ev(0, "start", "1", "sha", a.digest), ev(1, "done", "1", "sha", a.digest, "proof", "x"))
	// the local journal has a mark the plugin does not hold: step 2 started
	w := a.adopt("bot-alice", id, localFold(a, map[string]any{"1": "done", "2": "run", "3": "wait"}))
	m := a.must(w, 409, "step 2")
	if m["reason"] != "mismatch" || m["step"] != "2" {
		t.Fatalf("%v", m)
	}
	// two steps differ: the first in the plan's order is named
	w = a.adopt("bot-alice", id, localFold(a, map[string]any{"1": "run", "2": "run", "3": "wait"}))
	if m = a.must(w, 409, "step 1"); m["step"] != "1" {
		t.Fatalf("%v", m)
	}
	run, _ := a.p.store.Run(id)
	evs, _ := a.p.store.RunEvents(id)
	if run.Authority != "mirror" || len(evs) != 2 {
		t.Fatalf("nothing changed: %+v %v", run, evs)
	}
	// the mirror still takes lines
	a.must(a.send(a.name, id, "bot-alice", a.n, ev(2, "notified", "")), 200, "")
}

func TestAdoptADifferentHolderOrAgreementDigestIsAMismatch(t *testing.T) {
	a := newAuthEnv(t)
	id := a.mirrored("run-local-3", ev(0, "start", "1", "sha", a.digest, "by", "builder-session"))
	marks := map[string]any{"1": "run", "2": "wait", "3": "wait"}
	holder := map[string]any{"1": map[string]any{"by": "another-session", "as": ""}}
	m := a.must(a.adopt("bot-alice", id, localFold(a, marks, "holder", holder, "started", map[string]any{"1": 1000})), 409, "step 1")
	if m["reason"] != "mismatch" {
		t.Fatalf("%v", m)
	}
	good := map[string]any{"1": map[string]any{"by": "builder-session", "as": ""}}
	a.must(a.adopt("bot-alice", id, localFold(a, marks, "holder", good, "started", map[string]any{"1": 2000})), 409, "step 1")
	m = a.must(a.adopt("bot-alice", id, localFold(a, marks, "holder", good, "started", map[string]any{"1": 1000}, "agreed_sha", "other")), 409, "agreement")
	if m["reason"] != "mismatch" || m["step"] != nil && m["step"] != "" {
		t.Fatalf("%v", m)
	}
	if run, _ := a.p.store.Run(id); run.Authority != "mirror" {
		t.Fatalf("%+v", run)
	}
}

func TestAdoptIsAllowedToWhoMayPublishTheNameAndNeedsAnAgreement(t *testing.T) {
	a := newAuthEnv(t)
	id := a.mirrored("run-local-4", ev(0, "notified", ""))
	f := localFold(a, map[string]any{"1": "wait", "2": "wait", "3": "wait"})
	for user, want := range map[string]int{"bot-bob": 403, "bob": 403, "ghost": 403} {
		if c := a.adopt(user, id, f).Code; c != want {
			t.Fatalf("%s: %d", user, c)
		}
	}
	if c := a.do("POST", "/api/v1/runs/nothere01/adopt", "bot-alice", map[string]any{"fold": f}).Code; c != 404 {
		t.Fatalf("%d", c)
	}
	a.must(a.adopt("alice", id, f), 200, "")
	// a version whose agreement ended cannot be adopted
	b := newAuthEnv(t)
	id = b.mirrored("run-local-5", ev(0, "notified", ""))
	b.share(authPlan + "\nNote: edited\n")
	b.must(b.adopt("bot-alice", id, f), 409, "agreement")
}

// pluginRunContract is what both stores must do with a `plugin` run and its marks; the SQL store runs it on PostgreSQL (pg_test.go).
func pluginRunContract(t *testing.T, s Store) {
	t.Helper()
	if err := s.NewPluginRun("pb", "run-plug-1", 2, "u1", 100); err != nil {
		t.Fatal(err)
	}
	if err := s.NewPluginRun("pb", "run-plug-1", 2, "u1", 100); err == nil {
		t.Fatal("an id that is taken made a second run")
	}
	r, err := s.Run("run-plug-1")
	if err != nil || r.Authority != AuthorityPlugin || r.Version != 2 || r.StartedBy != "u1" || r.Events != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	// the mirror route is refused for it, and stores nothing
	if _, err := s.AddRunEvents("pb", "run-plug-1", 2, "u1", 101, evs(0, 1)); !errors.Is(err, ErrRunPlugin) {
		t.Fatalf("the mirror on a plugin run: %v", err)
	}
	// the decision reads the agreements of the run's playbook in the same step
	if _, _, err := s.AddVersion(Version{Playbook: "pb", Text: "t", TextSHA: "x", SharedBy: "u1", SharedAt: 1}, func(string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if err := s.AddAgreement(Agreement{Playbook: "pb", Version: 1, Digest: "d1", Entries: []FileRef{}, AgreedBy: "u1", Record: "rec-contract"}); err != nil {
		t.Fatal(err)
	}
	var seenAgreements []Agreement
	if _, err := s.AppendMark("run-plug-1", 150, func(_ Run, _ []RunEvent, ags []Agreement) (MarkDecision, error) {
		seenAgreements = ags
		return MarkDecision{}, nil
	}); err != nil || len(seenAgreements) != 1 || seenAgreements[0].Digest != "d1" {
		t.Fatalf("decide saw %v: %v", seenAgreements, err)
	}
	line := RunEvent{T: "t", TS: 1500, Ev: "start", Step: "1", By: "builder", SID: "s1", SentBy: "u1", Origin: OriginPlugin, ClientAt: 7.5, Late: true, Record: "rec1"}
	put := func(e RunEvent, phase string) func(Run, []RunEvent, []Agreement) (MarkDecision, error) {
		return func(Run, []RunEvent, []Agreement) (MarkDecision, error) {
			return MarkDecision{Event: e, Phase: phase}, nil
		}
	}
	got, err := s.AppendMark("run-plug-1", 200, put(line, "running"))
	if err != nil || got.Seq != 0 {
		t.Fatalf("%+v %v", got, err)
	}
	line.Ev, line.SID = "done", "s2"
	if got, err = s.AppendMark("run-plug-1", 300, put(line, "finished")); err != nil || got.Seq != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	stored, _ := s.RunEvents("run-plug-1")
	if len(stored) != 2 || stored[1].Origin != OriginPlugin || stored[1].ClientAt != 7.5 || !stored[1].Late || stored[1].Record != "rec1" || stored[1].SentBy != "u1" || stored[0].Seq != 0 {
		t.Fatalf("%+v", stored)
	}
	if r, _ = s.Run("run-plug-1"); r.Phase != "finished" || r.LastAt != 300 || r.Events != 2 {
		t.Fatalf("%+v", r)
	}
	// decide sees the run and its events, under the lock; a refusal with a line stores the line and keeps the state
	var seen []RunEvent
	refuse := errors.New("no")
	_, err = s.AppendMark("run-plug-1", 400, func(r Run, e []RunEvent, _ []Agreement) (MarkDecision, error) {
		seen = e
		if r.Authority != AuthorityPlugin || r.Events != 2 {
			t.Errorf("decide saw %+v", r)
		}
		return MarkDecision{Event: RunEvent{T: "t", TS: 1600, Ev: "late-refused", Origin: OriginPlugin}, Phase: "stopped", Adopt: true}, refuse
	})
	if err != refuse || len(seen) != 2 {
		t.Fatalf("%v %v", err, seen)
	}
	if r, _ = s.Run("run-plug-1"); r.Phase != "finished" || r.Events != 3 || r.LastAt != 400 {
		t.Fatalf("a refusal moves no state: %+v", r)
	}
	// nothing to store, a duplicate: the run is not touched
	if _, err = s.AppendMark("run-plug-1", 500, func(Run, []RunEvent, []Agreement) (MarkDecision, error) { return MarkDecision{}, MarkDup{} }); !errors.As(err, new(MarkDup)) {
		t.Fatalf("%v", err)
	}
	if r, _ = s.Run("run-plug-1"); r.LastAt != 400 || r.Events != 3 {
		t.Fatalf("%+v", r)
	}
	if _, err = s.AppendMark("run-nothere", 500, put(line, "")); err != ErrNotFound {
		t.Fatalf("%v", err)
	}
	// adoption of a mirror run: the line is appended and the run flips
	if _, err = s.AddRunEvents("pb", "run-mirr-1", 1, "u1", 100, evs0(1)); err != nil {
		t.Fatal(err)
	}
	// a refused adoption flips nothing, whatever the decision said
	if _, err = s.AppendMark("run-mirr-1", 550, func(Run, []RunEvent, []Agreement) (MarkDecision, error) {
		return MarkDecision{Phase: "stopped", Adopt: true}, refuse
	}); err != refuse {
		t.Fatalf("%v", err)
	}
	if r, _ = s.Run("run-mirr-1"); r.Authority != AuthorityMirror || r.Phase != "" {
		t.Fatalf("a refusal flipped the run: %+v", r)
	}
	flip := RunEvent{T: "t", TS: 1700, Ev: "adopt", Origin: OriginPlugin, SentBy: "u1"}
	if got, err = s.AppendMark("run-mirr-1", 600, func(r Run, _ []RunEvent, _ []Agreement) (MarkDecision, error) {
		return MarkDecision{Event: flip, Phase: "running", Adopt: true}, nil
	}); err != nil || got.Seq != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	if r, _ = s.Run("run-mirr-1"); r.Authority != AuthorityPlugin || r.Phase != "running" {
		t.Fatalf("%+v", r)
	}
	if _, err = s.AddRunEvents("pb", "run-mirr-1", 1, "u1", 700, evs(2, 1)); !errors.Is(err, ErrRunPlugin) {
		t.Fatalf("the mirror after the flip: %v", err)
	}
	// the other fields of a mirrored line did not move
	if all, _ := s.RunEvents("run-mirr-1"); all[0].Origin != OriginMirror || all[0].Late || all[1].Ev != "adopt" {
		t.Fatalf("%+v", all)
	}
}

func evs0(n int) []RunEvent { return evs(0, n) }

func TestMemoryStorePluginRuns(t *testing.T) { pluginRunContract(t, NewMemoryStore()) }

func TestAuthorityTheTitleOfAnActCardNamesTheRunAndTheStep(t *testing.T) {
	a := newAuthEnv(t)
	a.step1()
	a.must(a.mark("bot-alice", map[string]any{"ev": "start", "step": "2", "sid": "s2"}), 200, "")
	a.must(a.mark("bot-alice", map[string]any{"ev": "done", "step": "2", "sid": "s2", "proof": "x"}), 200, "")
	line := markLine(a.run, "3", "done")
	// the title of an agreement card, or of a card of another step or another run: not this act's
	for name, title := range map[string]string{"another title": "agree to playbook retire, version 2", "another step": "do the step" + markTitleSuffix(a.run, "2"),
		"another run": "do the step" + markTitleSuffix("run-other-9", "3"), "no suffix": "do the step"} {
		text := a.headed("bot-alice", nil, "🛡 **Confirm: "+title+"**\nRead\n\n**Commands:**\n```\n"+line+"\n```")
		card := a.card(cardOpts{block: line, text: text})
		rec := a.press(card, pressOpts{block: []any{line}}).Id
		w := a.mark("bot-alice", map[string]any{"ev": "done", "step": "3", "sid": "s3", "proof": "x", "record": rec})
		if w.Code != 403 || !strings.Contains(w.Body.String(), "title") {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}
	// a card whose title line is not a Confirm title at all, though it ends as one should
	text := a.headed("bot-alice", nil, "do the step"+markTitleSuffix(a.run, "3")+"**\nRead\n\n**Commands:**\n```\n"+line+"\n```")
	rec := a.press(a.card(cardOpts{block: line, text: text}), pressOpts{block: []any{line}}).Id
	if w := a.mark("bot-alice", map[string]any{"ev": "done", "step": "3", "sid": "s3", "proof": "x", "record": rec}); w.Code != 403 || !strings.Contains(w.Body.String(), "title") {
		t.Fatalf("a title that is not a Confirm title: %d %s", w.Code, w.Body.String())
	}
}

func TestAuthorityCannotIsTheAnswerNoToTheCardThatAsksForTheDone(t *testing.T) {
	a := newAuthEnv(t)
	a.step1()
	a.must(a.mark("bot-alice", map[string]any{"ev": "start", "step": "2", "sid": "s2"}), 200, "")
	a.must(a.mark("bot-alice", map[string]any{"ev": "done", "step": "2", "sid": "s2", "proof": "x"}), 200, "")
	card := a.actCard(a.run, "3", "done")
	line := []any{markLine(a.run, "3", "done")}
	fail := func(sid, rec string) map[string]any {
		return map[string]any{"ev": "fail", "step": "3", "sid": sid, "why": "cannot", "record": rec}
	}
	yes := a.press(card, pressOpts{block: line}).Id
	a.must(a.mark("bot-alice", fail("s3", yes)), 403, "answered no") // a yes is not a Cannot
	no := a.press(card, pressOpts{block: line, answer: "no"}).Id
	a.must(a.mark("bot-alice", map[string]any{"ev": "done", "step": "3", "sid": "s3", "proof": "x", "record": no}), 403, "answered yes")
	// a no that came after a yes of the same person on the same card does not count: the first press decides
	a.must(a.mark("bot-alice", fail("s3", no)), 403, "earlier press")
	card2 := a.actCard(a.run, "3", "done")
	only := a.press(card2, pressOpts{block: line, answer: "no"}).Id
	a.must(a.mark("bot-alice", fail("s4", only)), 200, "")
	if e := a.events()[len(a.events())-1]; e.Ev != "fail" || e.By != "alice" || e.Via != "edge-card" || e.Record != only {
		t.Fatalf("%+v", e)
	}
}

func TestAuthorityTheFirstPressOfAnEligiblePersonDecidesTheCard(t *testing.T) {
	a := newAuthEnv(t)
	a.step1()
	a.must(a.mark("bot-alice", map[string]any{"ev": "start", "step": "2", "sid": "s2"}), 200, "")
	a.must(a.mark("bot-alice", map[string]any{"ev": "done", "step": "2", "sid": "s2", "proof": "x"}), 200, "")
	card := a.actCard(a.run, "3", "done")
	line := []any{markLine(a.run, "3", "done")}
	// someone who may not give the act pressed no first: it does not stop her
	a.press(card, pressOpts{block: line, answer: "no", user: "carol", at: 1500})
	ok := a.press(card, pressOpts{block: line, at: 2000}).Id
	a.must(a.mark("bot-alice", map[string]any{"ev": "done", "step": "3", "sid": "s3", "proof": "x", "record": ok}), 200, "")
	// but her own no that came first does
	b := newAuthEnv(t)
	b.step1()
	b.must(b.mark("bot-alice", map[string]any{"ev": "start", "step": "2", "sid": "s2"}), 200, "")
	b.must(b.mark("bot-alice", map[string]any{"ev": "done", "step": "2", "sid": "s2", "proof": "x"}), 200, "")
	c2 := b.actCard(b.run, "3", "done")
	l2 := []any{markLine(b.run, "3", "done")}
	b.press(c2, pressOpts{block: l2, answer: "no", at: 1500})
	late := b.press(c2, pressOpts{block: l2, at: 2000}).Id
	b.must(b.mark("bot-alice", map[string]any{"ev": "done", "step": "3", "sid": "s3", "proof": "x", "record": late}), 403, "earlier press")
}

const decidePlan = "# Playbook: t\nGoal: g\nApprovers: alice\n\n```playbook\nif ok: `t` exits 0\n  who: alice\n  then\n    step y\n      who: alice-builder\n      ensure 1\n      else stop\n  otherwise\n    step n\n      who: alice-builder\n      ensure 2\n      else stop\n```\n"

func TestAuthorityAPersonsAnswerToAConditionIsThePressItself(t *testing.T) {
	a := newAuthEnv(t)
	a.share(decidePlan)
	a.agreePress()
	a.run = "run-auth-4"
	if err := a.p.store.NewPluginRun(a.name, a.run, a.n, "bot-alice", 1000); err != nil {
		t.Fatal(err)
	}
	card := a.actCard(a.run, "ok", "decide")
	line := []any{markLine(a.run, "ok", "decide")}
	no := a.press(card, pressOpts{block: line, answer: "no"}).Id
	yes := a.press(a.actCard(a.run, "ok", "decide"), pressOpts{block: line}).Id
	body := func(v, rec string) map[string]any {
		return map[string]any{"ev": "decide", "step": "ok", "sid": "d1", "value": v, "record": rec}
	}
	a.must(a.mark("bot-alice", body("yes", no)), 403, "answered yes") // the value is the press
	a.must(a.mark("bot-alice", body("no", yes)), 403, "answered no")
	a.must(a.mark("bot-alice", body("yes", yes)), 200, "")
	if v := a.runView(); v["current_step"] != "y" {
		t.Fatalf("the then branch runs: %v", v)
	}
	// a person does not start, take or stop her own step with a press: only her answer
	a.must(a.mark("alice", map[string]any{"ev": "stop", "step": "ok", "sid": "d2", "why": "x"}), 403, "ok, her Cannot")
}

func TestLateOnlyAReportCanBeLate(t *testing.T) {
	a := newAuthEnv(t)
	for _, ev := range []string{"start", "take", "go", "decide", "wait"} {
		w := a.mark("bot-alice", map[string]any{"ev": ev, "step": "1", "sid": "s1", "why": "x", "late": true})
		if w.Code != 400 || !strings.Contains(w.Body.String(), "needs the plugin now") {
			t.Fatalf("%s: %d %s", ev, w.Code, w.Body.String())
		}
	}
	if len(a.events()) != 0 {
		t.Fatalf("%v", a.events())
	}
	a.must(a.mark("bot-alice", map[string]any{"ev": "start", "step": "1", "sid": "s1"}), 200, "")
	a.must(a.mark("bot-alice", map[string]any{"ev": "fail", "step": "1", "sid": "s1", "why": "red", "late": true}), 200, "")
}

// The agreement is read inside the locked decision, with the events it judges: an agreement that ends between the first read and
// the append is seen by the decision.
func TestAuthorityTheAgreementIsReadInsideTheDecision(t *testing.T) {
	a := newAuthEnv(t)
	a.must(a.mark("bot-alice", map[string]any{"ev": "start", "step": "1", "sid": "s1"}), 200, "")
	ms := a.p.store.(*MemoryStore)
	seen := 0
	_, err := ms.AppendMark(a.run, 5, func(r Run, evs []RunEvent, ags []Agreement) (MarkDecision, error) {
		seen = len(ags)
		return MarkDecision{}, nil
	})
	if err != nil || seen == 0 {
		t.Fatalf("decide saw %d agreements: %v", seen, err)
	}
	// the end of the agreement lands after the handler read the run and before the append: the mark is still refused
	steps, digest, _ := a.p.runPlan(Run{Playbook: a.name, Version: a.n})
	ctx := &markCtx{req: markRequest{Ev: "done", Step: "1", SID: "s1", Proof: "x"}, steps: steps, digest: digest, version: a.n, step: steps[0],
		actor: actorInfo{by: "alice-builder"}, now: 1}
	a.share(authPlan + "\nNote: edited\n")
	_, err = ms.AppendMark(a.run, 5, ctx.decide)
	var mr *markRefusal
	if !errors.As(err, &mr) || mr.reason != "agreement-ended" {
		t.Fatalf("%v", err)
	}
}

func TestAuthorityAdoptionComparesTheFixRoundsAndTheAnswers(t *testing.T) {
	a := newAuthEnv(t)
	id := a.mirrored("run-local-6", ev(0, "start", "1", "sha", a.digest), ev(1, "fail", "1", "sha", a.digest, "why", "red"))
	marks := map[string]any{"1": "wait", "2": "wait", "3": "wait"}
	f := localFold(a, marks, "rounds", map[string]any{"1": 0})
	m := a.must(a.adopt("bot-alice", id, f), 409, "fix rounds")
	if m["step"] != "1" {
		t.Fatalf("%v", m)
	}
	a.must(a.adopt("bot-alice", id, localFold(a, marks, "rounds", map[string]any{"1": 1})), 200, "")
}

func TestAuthorityAdoptionComparesTheAnswersOfConditions(t *testing.T) {
	a := newAuthEnv(t)
	a.share(decidePlan)
	a.agreePress()
	id := a.mirrored("run-local-7", ev(0, "decide", "ok", "sha", a.digest, "value", "yes", "proof", "g"))
	marks := map[string]any{"ok": "done", "y": "wait", "n": "skip"}
	m := a.must(a.adopt("bot-alice", id, localFold(a, marks, "decided", map[string]any{})), 409, "answer")
	if m["step"] != "ok" {
		t.Fatalf("%v", m)
	}
	a.must(a.adopt("bot-alice", id, localFold(a, marks, "decided", map[string]any{"ok": "yes"})), 200, "")
}

func TestAuthorityARefusalOfAFullRunSaysWhy(t *testing.T) {
	ms := NewMemoryStore()
	if err := ms.NewPluginRun("pb", "run-full-1", 1, "u1", 1); err != nil {
		t.Fatal(err)
	}
	put := func(Run, []RunEvent, []Agreement) (MarkDecision, error) {
		return MarkDecision{Event: RunEvent{T: "t", TS: 5, Ev: "late-refused"}}, nil
	}
	for i := 0; i < maxRunEvents; i++ {
		if _, err := ms.AppendMark("run-full-1", 5, put); err != nil {
			t.Fatal(i, err)
		}
	}
	why := refuseMark(409, "taken", "1", "step 1 is now ops's")
	_, err := ms.AppendMark("run-full-1", 6, func(Run, []RunEvent, []Agreement) (MarkDecision, error) {
		return MarkDecision{Event: RunEvent{T: "t", TS: 6, Ev: "late-refused"}}, why
	})
	if err != why {
		t.Fatalf("the reason is kept: %v", err)
	}
	if _, err := ms.AppendMark("run-full-1", 6, put); !errors.Is(err, ErrRunFull) {
		t.Fatalf("%v", err)
	}
}

// The vectors of tests/vectors/mark-guard.json are run by Python's tests/test_vectors.py too: the transition table of the marks route
// must give the word the tool's own table gives.
func TestMarkGuardVectors(t *testing.T) {
	raw, err := os.ReadFile("../../tests/vectors/mark-guard.json")
	if err != nil {
		t.Fatalf("the vectors are not mounted (they are the parity guard): %v", err)
	}
	var vectors []struct {
		Name    string     `json:"name"`
		Text    string     `json:"text"`
		SHA     string     `json:"sha"`
		Events  []RunEvent `json:"events"`
		Request struct {
			Ev, Step, As, Proof, Why, Value string
			Person                          bool
		} `json:"request"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	if len(vectors) < 40 {
		t.Fatalf("%d vectors", len(vectors))
	}
	words := map[string]bool{}
	for _, v := range vectors {
		plan, errs := ParsePlan(v.Text)
		if plan == nil {
			t.Fatalf("%s: %v", v.Name, errs)
		}
		var step Step
		for _, s := range plan.Steps {
			if StepNum(s) == v.Request.Step {
				step = s
			}
		}
		if step == nil {
			t.Fatalf("%s: no step %s", v.Name, v.Request.Step)
		}
		c := &markCtx{req: markRequest{Ev: v.Request.Ev, Step: v.Request.Step, Proof: v.Request.Proof, Why: v.Request.Why, Value: v.Request.Value},
			steps: plan.Steps, digest: v.SHA, step: step, actor: actorInfo{as: v.Request.As, person: v.Request.Person}}
		if v.Request.Person {
			c.record = "rec" // a person's act rests on the press record, which stands for its proof
		}
		got := ""
		if r := c.guard(FoldRun(plan.Steps, v.Events, v.SHA), v.Events); r != nil {
			got = r.reason
		}
		words[got] = true
		if got != v.Reason {
			t.Errorf("%s: got %q, want %q", v.Name, got, v.Reason)
		}
	}
	if len(words) != 6 {
		t.Fatalf("the vectors reach only %v", words)
	}
}

// tests/vectors/mark-act.json: the command block and the title of a person's act card, the card its answer belongs to, the answer.
func TestMarkActVectors(t *testing.T) {
	raw, err := os.ReadFile("../../tests/vectors/mark-act.json")
	if err != nil {
		t.Fatalf("the vectors are not mounted: %v", err)
	}
	var vectors []struct {
		Name, Run, Step, Ev, Value, CardEv, Answer, Line, Suffix string
	}
	if err := json.Unmarshal([]byte(strings.NewReplacer(`"card_ev"`, `"cardev"`).Replace(string(raw))), &vectors); err != nil {
		t.Fatal(err)
	}
	if len(vectors) < 6 {
		t.Fatalf("%d vectors", len(vectors))
	}
	for _, v := range vectors {
		cardEv, answer := actCard(v.Ev, v.Value)
		if markLine(v.Run, v.Step, v.CardEv) != v.Line || markTitleSuffix(v.Run, v.Step) != v.Suffix || cardEv != v.CardEv || answer != v.Answer {
			t.Errorf("%s: %q %q %q %q", v.Name, markLine(v.Run, v.Step, v.CardEv), markTitleSuffix(v.Run, v.Step), cardEv, answer)
		}
		if !cardTitled("🛡 **Confirm: do it"+v.Suffix+"**\nmore", v.Run, v.Step) || cardTitled("🛡 **Confirm: do it**", v.Run, v.Step) {
			t.Errorf("%s: the title form", v.Name)
		}
	}
}

// tests/vectors/mark-body.json: the bodies the marks route refuses with 400 before it looks at the run. The Python stub of the tool's
// tests answers the same bodies the same way (tests/test_plan_runs_authority.py), so a stub that is softer than the route is found.
func TestMarkBodyVectors(t *testing.T) {
	raw, err := os.ReadFile("../../tests/vectors/mark-body.json")
	if err != nil {
		t.Fatalf("the vectors are not mounted: %v", err)
	}
	var vectors []struct {
		Name string          `json:"name"`
		Body json.RawMessage `json:"body"`
		OK   bool            `json:"ok"`
	}
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	if len(vectors) < 15 {
		t.Fatalf("%d vectors", len(vectors))
	}
	a := newAuthEnv(t)
	for _, v := range vectors {
		var req markRequest
		if err := json.Unmarshal(v.Body, &req); err != nil {
			t.Fatalf("%s: %v", v.Name, err)
		}
		if got := badMarkRequest(req, 1.8e9) == ""; got != v.OK {
			t.Errorf("%s: ok = %v, want %v (%q)", v.Name, got, v.OK, badMarkRequest(req, 1.8e9))
		}
		// and the route itself answers 400 for the bodies that are refused
		if !v.OK {
			var body map[string]any
			_ = json.Unmarshal(v.Body, &body)
			if w := a.mark("bot-alice", body); w.Code != 400 {
				t.Errorf("%s: the route answers %d", v.Name, w.Code)
			}
		}
	}
}

// A report of a refusal says whether the plugin wrote it down: a client drops its line only then.
func TestLateRefusalSaysWhetherItWasRecorded(t *testing.T) {
	a := newAuthEnv(t)
	a.step1()
	a.must(a.mark("bot-alice", map[string]any{"ev": "start", "step": "2", "sid": "s2"}), 200, "")
	a.must(a.mark("bot-alice2", map[string]any{"ev": "take", "step": "2", "sid": "t2", "why": "gone"}), 200, "")
	late := map[string]any{"ev": "done", "step": "2", "sid": "s2", "proof": "x", "late": true, "client_at": 1700000100}
	if m := a.must(a.mark("bot-alice", late), 409, "alice-ops"); m["recorded"] != true {
		t.Fatalf("a refusal the plugin wrote down says so: %v", m)
	}
	if m := a.must(a.mark("bot-alice", late), 409, "alice-ops"); m["recorded"] != true { // the resend finds its line and says so too
		t.Fatalf("%v", m)
	}
	// a refusal before the decision (the wrong account, no such step) writes nothing and does not say it did
	if m := a.must(a.mark("bot-bob", late), 403, "alice-builder"); m["recorded"] != nil {
		t.Fatalf("%v", m)
	}
	// a person's late Cannot whose record the plugin does not accept: 403, not written
	b := newAuthEnv(t)
	b.step1()
	b.must(b.mark("bot-alice", map[string]any{"ev": "start", "step": "2", "sid": "s2"}), 200, "")
	b.must(b.mark("bot-alice", map[string]any{"ev": "done", "step": "2", "sid": "s2", "proof": "x"}), 200, "")
	line := []any{markLine(b.run, "3", "done")}
	rec := b.press(b.actCard(b.run, "3", "done"), pressOpts{block: line, answer: "no"}).Id
	fail := map[string]any{"ev": "fail", "step": "3", "sid": "edge:" + rec, "why": "cannot", "record": rec, "late": true}
	b.must(b.mark("bot-alice", map[string]any{"ev": "fail", "step": "3", "sid": "edge:bad", "why": "cannot", "record": "nothere", "late": true}), 403, "press record")
	b.must(b.mark("bot-alice", fail), 200, "")
	// the same press record again for another sid: a refusal in the decision, written down
	again := map[string]any{"ev": "fail", "step": "3", "sid": "edge:other", "why": "cannot", "record": rec, "late": true}
	if m := b.must(b.mark("bot-alice", again), 409, ""); m["recorded"] != true {
		t.Fatalf("%v", m)
	}
}

// A store that fails is not a refusal: the answer is a server error, so that a client keeps its report in the outbox.
type failingVersions struct{ *MemoryStore }

func (failingVersions) Version(string, int) (Version, error) {
	return Version{}, errors.New("the database is gone")
}

func TestAStoreErrorIsNotAConflict(t *testing.T) {
	a := newAuthEnv(t)
	a.p.store = failingVersions{a.p.store.(*MemoryStore)}
	w := a.mark("bot-alice", map[string]any{"ev": "start", "step": "1", "sid": "s1"})
	if w.Code != 500 {
		t.Fatalf("mark: %d %s", w.Code, w.Body.String())
	}
	id := a.mirroredPlain("run-local-9")
	if w := a.adopt("bot-alice", id, localFold(a, map[string]any{})); w.Code != 500 {
		t.Fatalf("adopt: %d %s", w.Code, w.Body.String())
	}
}

// the plan of a version that cannot be read is a conflict, not a server error
func TestAnUnreadablePlanIsAConflict(t *testing.T) {
	a := newAuthEnv(t)
	ms := a.p.store.(*MemoryStore)
	ms.versions[a.name][a.n-1].Text = "not a plan"
	w := a.mark("bot-alice", map[string]any{"ev": "start", "step": "1", "sid": "s1"})
	if w.Code != 409 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func (a *authEnv) mirroredPlain(id string) string {
	return a.mirrored(id, ev(0, "notified", ""))
}
