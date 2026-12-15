package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Slice 1 of playbook-plugin-run, "authority": a run is `plugin` or `mirror`; for a `plugin` run the plugin's journal is the only
// source of the marks, written under the rules of stage 3 with the digests the server computes; a mark that was written offline
// is sent late and kept once; a local run is adopted only when the two folds agree.

const authPlan = "# Plan: t\nGoal: g\nApprovers: alice\n\n| # | Step | Who | After | Done when | If not |\n|---|------|-----|-------|-----------|--------|\n" +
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
	card := a.card(cardOpts{block: line})
	press := func(o pressOpts) string {
		if o.block == nil {
			o.block = []any{line}
		}
		return a.press(card, o).Id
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
	rec := a.press(a.card(cardOpts{block: line}), pressOpts{block: []any{line}}).Id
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

const confirmPlan = "# Plan: t\nGoal: g\nApprovers: alice, carol\n\n| # | Step | Who | After | Done when | If not | Confirm |\n|---|------|-----|-------|-----------|--------|---------|\n" +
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
	card := a.card(cardOpts{block: line})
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

func TestLateAMarkThatIsNotLateCarriesNoClientTime(t *testing.T) {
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
	line := RunEvent{T: "t", TS: 1500, Ev: "start", Step: "1", By: "builder", SID: "s1", SentBy: "u1", Origin: OriginPlugin, ClientAt: 7.5, Late: true, Record: "rec1"}
	put := func(e RunEvent, phase string) func(Run, []RunEvent) (MarkDecision, error) {
		return func(Run, []RunEvent) (MarkDecision, error) { return MarkDecision{Event: e, Phase: phase}, nil }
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
	_, err = s.AppendMark("run-plug-1", 400, func(r Run, e []RunEvent) (MarkDecision, error) {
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
	if _, err = s.AppendMark("run-plug-1", 500, func(Run, []RunEvent) (MarkDecision, error) { return MarkDecision{}, MarkDup{} }); !errors.As(err, new(MarkDup)) {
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
	if _, err = s.AppendMark("run-mirr-1", 550, func(Run, []RunEvent) (MarkDecision, error) {
		return MarkDecision{Phase: "stopped", Adopt: true}, refuse
	}); err != refuse {
		t.Fatalf("%v", err)
	}
	if r, _ = s.Run("run-mirr-1"); r.Authority != AuthorityMirror || r.Phase != "" {
		t.Fatalf("a refusal flipped the run: %+v", r)
	}
	flip := RunEvent{T: "t", TS: 1700, Ev: "adopt", Origin: OriginPlugin, SentBy: "u1"}
	if got, err = s.AppendMark("run-mirr-1", 600, func(r Run, _ []RunEvent) (MarkDecision, error) {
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
