package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

// The end of a playbook and of a run (design.md, Decision 42): archiving and cancelling are a person's press on an edge card, checked on the
// server; the page decides nothing. The cards are drawn the way the edge draws them (agree_test.go, trigger_test.go).

// advance moves the clock of the plugin: the press records carry their time, and a press is valid only for the state of the playbook it was made in.
func (e *trigEnv) advance(d time.Duration) {
	cur := e.p.now().Add(d)
	e.p.clock = func() time.Time { return cur }
}

// archiveCardPost draws the card that archives (state "on") or brings back (state "off") the playbook, as the edge draws it.
func (e *trigEnv) archiveCardPost(state, digest string) (*model.Post, string) {
	e.t.Helper()
	line := archiveLine(e.name, state, digest)
	text := e.headed("bot-alice", nil, "🛡 **Confirm: "+archiveDo(e.name, state)+"**\nRead the playbook: /plug/ai-playbooks/"+e.name+"\n\n**Commands:**\n```\n"+line+"\n```")
	return e.card(cardOpts{text: text, block: line}), line
}

// pressArchive presses a card as `user` one second after the clock stands now, and returns the id of the press record.
func (e *trigEnv) pressArchive(card *model.Post, line, user, answer string) string {
	e.t.Helper()
	e.advance(time.Second)
	return e.press(card, pressOpts{user: user, answer: answer, block: []any{line}, at: e.p.now().UnixMilli()}).Id
}

// sendArchive hands a record to the plugin as `sender`, one second after the clock stands now.
func (e *trigEnv) sendArchive(state, record, sender string) *httptest.ResponseRecorder {
	e.t.Helper()
	e.advance(time.Second)
	return e.do("POST", "/api/v1/playbooks/"+e.name+"/archive", sender, map[string]any{"record": record, "state": state})
}

// archiveCard draws a card, presses it as `user` and sends its record as `sender`; the digest is the one the card names.
func (e *trigEnv) archiveCard(user, state, digest, answer, sender string) *httptest.ResponseRecorder {
	e.t.Helper()
	card, line := e.archiveCardPost(state, digest)
	return e.sendArchive(state, e.pressArchive(card, line, user, answer), sender)
}

func (e *trigEnv) latestDigest() string {
	vs, _ := e.p.store.Versions(e.name)
	d, err := e.p.VersionDigest(vs[len(vs)-1])
	if err != nil {
		e.t.Fatal(err)
	}
	return d
}

func (e *trigEnv) listed(query string) map[string]bool {
	e.t.Helper()
	w := e.do("GET", "/api/v1/playbooks"+query, "bob", nil)
	if w.Code != http.StatusOK {
		e.t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	var items []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &items); err != nil {
		e.t.Fatal(err)
	}
	out := map[string]bool{}
	for _, it := range items {
		out[it["name"].(string)] = it["archived"] == true
	}
	return out
}

func TestArchiveAnApproversPressHidesThePlaybookAndKeepsItsHistory(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	if got := e.listed(""); len(got) != 2 || got["roll"] || got["retire"] {
		t.Fatalf("listed before: %v", got)
	}
	w := e.archiveCard("carol", "on", e.latestDigest(), "yes", "bot-alice")
	if w.Code != http.StatusOK || decode(t, w)["archived"] != true || decode(t, w)["by"] != "carol" {
		t.Fatalf("archive: %d %s", w.Code, w.Body.String())
	}
	if got := e.listed(""); len(got) != 1 || got["retire"] {
		t.Fatalf("the default list hides it: %v", got)
	}
	if got := e.listed("?archived=1"); len(got) != 1 || !got["roll"] {
		t.Fatalf("?archived=1 shows only the archived: %v", got)
	}
	if got := e.listed("?archived=all"); len(got) != 2 || !got["roll"] || got["retire"] {
		t.Fatalf("?archived=all shows both: %v", got)
	}
	if got := e.listed("?archived=0"); len(got) != 1 || got["roll"] {
		t.Fatalf("?archived=0 is the default: %v", got)
	}
	if w := e.do("GET", "/api/v1/playbooks?archived=maybe", "bob", nil); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "0 (not archived), 1 (archived), all") {
		t.Fatalf("a word the list does not know: %d %s", w.Code, w.Body.String())
	}
	// the history stays: the versions, the old run and its page
	if w := e.do("GET", "/api/v1/playbooks/roll/versions", "bob", nil); w.Code != http.StatusOK {
		t.Fatalf("versions: %d", w.Code)
	}
	if v := decode(t, e.do("GET", "/api/v1/runs/"+id, "bob", nil)); v["state"] != "requested" {
		t.Fatalf("the old run reads as before: %v", v["state"])
	}
	v := decode(t, e.do("GET", "/api/v1/playbooks/roll/archive", "bob", nil))
	if v["archived"] != true || v["archived_by"] != "carol" || v["line"] != archiveLine("roll", "off", e.latestDigest()) {
		t.Fatalf("the state: %v", v)
	}
	if _, has := v["approvers"]; has { // the page needs the state and the command, not who may press
		t.Fatalf("the state carries the approvers: %v", v)
	}
	// the same card with off brings it back
	if w := e.archiveCard("alice", "off", e.latestDigest(), "yes", "bot-alice"); w.Code != http.StatusOK || decode(t, w)["archived"] != false {
		t.Fatalf("un-archive: %d %s", w.Code, w.Body.String())
	}
	if got := e.listed(""); len(got) != 2 || got["roll"] {
		t.Fatalf("back in the list: %v", got)
	}
}

func TestArchiveAnArchivedPlaybookTakesNoNewRunAndItsStandingAgreementIsPaused(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	if w := e.archiveCard("alice", "on", e.latestDigest(), "yes", "bot-alice"); w.Code != http.StatusOK {
		t.Fatalf("archive: %d %s", w.Code, w.Body.String())
	}
	for _, user := range []string{"alice", "bot-alice"} { // a person's Start and a role's autorun
		w := e.request(user, okValues)
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "is archived: it takes no new runs") || !strings.Contains(w.Body.String(), "aipb playbook archive roll off") {
			t.Fatalf("%s: %d %s", user, w.Code, w.Body.String())
		}
	}
	if runs, _ := e.p.store.Runs("roll", 0); len(runs) != 0 {
		t.Fatalf("a refused request makes nothing: %d", len(runs))
	}
	if w := e.archiveCard("alice", "off", e.latestDigest(), "yes", "bot-alice"); w.Code != http.StatusOK {
		t.Fatalf("un-archive: %d %s", w.Code, w.Body.String())
	}
	if w := e.request("bot-alice", okValues); w.Code != http.StatusCreated { // the standing agreement was only paused
		t.Fatalf("after the return the role asks again: %d %s", w.Code, w.Body.String())
	}
}

func TestArchiveNeedsAPersonOfTheApproversOnACardThatNamesThisDigest(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	d := e.latestDigest()
	e.srv.settings["Confirmers"] = "alice"
	cases := map[string]*httptest.ResponseRecorder{
		"a person outside the approvers":           e.archiveCard("mallory", "on", d, "yes", "bot-alice"),
		"an approver outside the Confirmers":       e.archiveCard("carol", "on", d, "yes", "bot-alice"),
		"a press that says no":                     e.archiveCard("alice", "on", d, "no", "bot-alice"),
		"a card of another digest (a stale card)":  e.archiveCard("alice", "on", strings.Repeat("0", 64), "yes", "bot-alice"),
		"a card that names off for on":             e.archiveCard("alice", "off", d, "yes", "bot-alice"),
		"a card titled for another playbook":       e.do("POST", "/api/v1/playbooks/roll/archive", "bot-alice", map[string]any{"state": "on", "record": e.press(e.card(cardOpts{text: e.headed("bot-alice", nil, "🛡 **Confirm: archive playbook other**\nx\n\n**Commands:**\n```\n"+archiveLine("roll", "on", d)+"\n```"), block: archiveLine("roll", "on", d)}), pressOpts{user: "alice", block: []any{archiveLine("roll", "on", d)}}).Id}),
		"a person carrying the record":             e.archiveCard("alice", "on", d, "yes", "alice"),
		"a bot of another person carrying it":      e.archiveCard("alice", "on", d, "yes", "bot-bob"),
		"a request with a state the plugin lacks":  e.do("POST", "/api/v1/playbooks/roll/archive", "bot-alice", map[string]any{"record": "x", "state": "maybe"}),
		"a request with no record":                 e.do("POST", "/api/v1/playbooks/roll/archive", "bot-alice", map[string]any{"state": "on"}),
		"a playbook that does not exist":           e.do("POST", "/api/v1/playbooks/nothere/archive", "bot-alice", map[string]any{"record": "x", "state": "on"}),
		"an archive of a playbook that is not one": e.do("POST", "/api/v1/playbooks/roll/archive", "", map[string]any{"record": "x", "state": "on"}),
	}
	want := map[string]int{"a person outside the approvers": 403, "an approver outside the Confirmers": 403, "a press that says no": 403,
		"a card of another digest (a stale card)": 403, "a card that names off for on": 409, "a card titled for another playbook": 403, "a person carrying the record": 403,
		"a bot of another person carrying it": 403, "a request with a state the plugin lacks": 400, "a request with no record": 400,
		"a playbook that does not exist": 404, "an archive of a playbook that is not one": 401}
	for name, w := range cases {
		if w.Code != want[name] {
			t.Errorf("%s: %d %s, want %d", name, w.Code, w.Body.String(), want[name])
		}
	}
	if got := e.listed(""); len(got) != 2 || got["roll"] {
		t.Fatalf("nothing was archived: %v", got)
	}
}

func TestArchiveTheStaleCardNamesTheReasonAndAPressIsOneAct(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	old := e.latestDigest()
	e.shareConcept("Lock: other", "") // a new version: the card of the old digest is stale
	w := e.archiveCard("alice", "on", old, "yes", "bot-alice")
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "the card does not name this act") {
		t.Fatalf("stale: %d %s", w.Code, w.Body.String())
	}
	// one press is one act: an old press of `on` cannot archive the playbook again after it came back
	line := archiveLine("roll", "on", e.latestDigest())
	text := e.headed("bot-alice", nil, "🛡 **Confirm: "+archiveDo("roll", "on")+"**\nRead\n\n**Commands:**\n```\n"+line+"\n```")
	rec := e.press(e.card(cardOpts{text: text, block: line}), pressOpts{user: "alice", block: []any{line}})
	post := func(state, record string) *httptest.ResponseRecorder {
		return e.do("POST", "/api/v1/playbooks/roll/archive", "bot-alice", map[string]any{"record": record, "state": state})
	}
	if w := post("on", rec.Id); w.Code != http.StatusOK {
		t.Fatalf("first: %d %s", w.Code, w.Body.String())
	}
	if w := e.archiveCard("alice", "off", e.latestDigest(), "yes", "bot-alice"); w.Code != http.StatusOK {
		t.Fatalf("off: %d %s", w.Code, w.Body.String())
	}
	if w := post("on", rec.Id); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "one press is one act") {
		t.Fatalf("replay: %d %s", w.Code, w.Body.String())
	}
	if got := e.listed(""); got["roll"] || len(got) != 2 {
		t.Fatalf("it stays in the list, not archived: %v", got)
	}
}

// A press is valid only for the state of the playbook it was made in (Decision 42): a card gives one act, and a press older than the last change of the
// state gives none. alice archives, carol brings it back, and the old press of a second approver on the same card, or on an older card, archives nothing.
func TestArchiveAPressOlderThanTheLastChangeOfTheStateGivesNoAct(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	d := e.latestDigest()
	card, line := e.archiveCardPost("on", d)
	r1 := e.pressArchive(card, line, "alice", "yes")
	r2 := e.pressArchive(card, line, "carol", "yes") // a second yes on the same card
	oldCard, oldLine := e.archiveCardPost("on", d)
	r3 := e.pressArchive(oldCard, oldLine, "carol", "yes") // an older card, never sent
	if w := e.sendArchive("on", r1, "bot-alice"); w.Code != http.StatusOK {
		t.Fatalf("alice archives: %d %s", w.Code, w.Body.String())
	}
	if w := e.archiveCard("carol", "off", d, "yes", "bot-alice"); w.Code != http.StatusOK {
		t.Fatalf("carol brings it back: %d %s", w.Code, w.Body.String())
	}
	late := e.pressArchive(card, line, "carol", "yes") // a press of the used card made AFTER the return: after the last change, but the card gave its act
	for name, rec := range map[string]string{"the other press of the card": r2, "a press on an older card": r3, "a late press of the used card": late} {
		w := e.sendArchive("on", rec, "bot-alice")
		if w.Code != http.StatusConflict {
			t.Errorf("%s: %d %s", name, w.Code, w.Body.String())
		}
		if name == "a late press of the used card" && !strings.Contains(w.Body.String(), "a card gives one") {
			t.Errorf("a card gives one act: %s", w.Body.String())
		}
		if name == "a press on an older card" && !strings.Contains(w.Body.String(), "before the last change") {
			t.Errorf("the reason is the time: %s", w.Body.String())
		}
	}
	if got := e.listed(""); got["roll"] || len(got) != 2 {
		t.Fatalf("it stays in the list, not archived: %v", got)
	}
	v := decode(t, e.do("GET", "/api/v1/playbooks/roll/archive", "bob", nil))
	if v["archived"] != false || v["archived_by"] != nil {
		t.Fatalf("not archived, and it does not say who archived it: %v", v)
	}
	meta, _ := e.p.store.PlaybookMeta("roll")
	if meta.ArchiveChangedAt == 0 || meta.ArchivedAt != 0 {
		t.Fatalf("the time of the return is kept: %+v", meta)
	}
	// a new card pressed after the return archives
	if w := e.archiveCard("alice", "on", d, "yes", "bot-alice"); w.Code != http.StatusOK {
		t.Fatalf("a fresh press: %d %s", w.Code, w.Body.String())
	}
}

func TestArchiveThePersonTheNameBelongsToMayPressWithoutAnApproversLine(t *testing.T) {
	a := newAgreeEnv(t)
	a.share("# Playbook: t\nGoal: g\n| # | Step | Who | After | Done when | If not |\n|---|---|---|---|---|---|\n| 1 | a | builder | | 1 | stop |\n")
	d, _ := a.p.VersionDigest(mustLatest(t, a))
	card := func(user string) *httptest.ResponseRecorder {
		line := archiveLine(a.name, "on", d)
		text := a.headed("bot-alice", nil, "🛡 **Confirm: "+archiveDo(a.name, "on")+"**\nRead\n\n**Commands:**\n```\n"+line+"\n```")
		rec := a.press(a.card(cardOpts{text: text, block: line}), pressOpts{user: user, block: []any{line}})
		return a.do("POST", "/api/v1/playbooks/"+a.name+"/archive", "bot-alice", map[string]any{"record": rec.Id, "state": "on"})
	}
	if w := card("carol"); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "not among the approvers") {
		t.Fatalf("carol: %d %s", w.Code, w.Body.String())
	}
	if w := card("alice"); w.Code != http.StatusOK {
		t.Fatalf("the owner: %d %s", w.Code, w.Body.String())
	}
}

func mustLatest(t *testing.T, a *agreeEnv) Version {
	t.Helper()
	vs, err := a.p.store.Versions(a.name)
	if err != nil || len(vs) == 0 {
		t.Fatal("no version")
	}
	return vs[len(vs)-1]
}

// ── cancelling a run ─────────────────────────────────────────────────────────────────────────────────────────────

func (e *trigEnv) cancelRecord(id, user, answer, line string) string {
	e.t.Helper()
	text := e.headed("bot-alice", nil, "🛡 **Confirm: "+cancelDo(id)+"**\nReason shown\n\n**Commands:**\n```\n"+line+"\n```")
	return e.press(e.card(cardOpts{text: text, block: line}), pressOpts{user: user, answer: answer, block: []any{line}}).Id
}

// cancel draws the card that names `cardWhy`, presses it as `user` and sends the record with the reason `why` as `sender`.
func (e *trigEnv) cancel(id, user, answer, cardWhy, why, sender string) *httptest.ResponseRecorder {
	e.t.Helper()
	rec := e.cancelRecord(id, user, answer, cancelLine(id, cardWhy))
	return e.do("POST", "/api/v1/runs/"+id+"/cancel", sender, map[string]any{"record": rec, "why": why})
}

// withdraw sends the reason to the withdraw route as `sender` (Decision 52).
func (e *trigEnv) withdraw(id, sender, why string) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.do("POST", "/api/v1/runs/"+id+"/withdraw", sender, map[string]any{"why": why})
}

func TestCancelAnApproversPressEndsARunThatWaitsForItsGo(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	goCard := e.run(id).GoCard
	if _, _, err := e.p.store.Transit(id, "", 100, func(ctx TransitCtx) (Transition, error) {
		return Transition{Clocks: []Clock{{Run: id, Kind: ClockGoRemind, DueAt: 1}}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if cl, _ := e.p.store.Clocks(id); len(cl) == 0 {
		t.Fatal("the test needs a clock row to see it go")
	}
	w := e.cancel(id, "carol", "yes", "test run", "test run", "bot-alice")
	m := decode(t, w)
	if w.Code != http.StatusOK || m["state"] != "cancelled" || m["by"] != "carol" {
		t.Fatalf("cancel: %d %s", w.Code, w.Body.String())
	}
	r := e.run(id)
	if r.Phase != PhaseCancelled || r.GoCard != "" {
		t.Fatalf("the run: %+v", r)
	}
	if got := strings.Join(e.evs(id), ","); got != "run-requested,go-ordered,cancelled" {
		t.Fatalf("events: %s", got)
	}
	evs, _ := e.p.store.RunEvents(id)
	last := evs[len(evs)-1]
	if last.By != "carol" || last.Why != "test run" || last.Record == "" || last.Origin != OriginPlugin || last.Via != "edge-card" || last.SHA != e.digest {
		t.Fatalf("the line says who, why and on which press: %+v", last)
	}
	if cl, _ := e.p.store.Clocks(id); len(cl) != 0 {
		t.Fatalf("the clocks are gone: %v", cl)
	}
	closed := strings.Join(e.cards.closed, ",")
	if !strings.Contains(closed, goCard) {
		t.Fatalf("the go card is closed: %q (was %s)", closed, goCard)
	}
	if !e.said("Run " + id + " was cancelled by @carol: test run") {
		t.Fatal("the thread says who and why")
	}
	v := decode(t, e.do("GET", "/api/v1/runs/"+id, "bob", nil))
	if v["state"] != "cancelled" {
		t.Fatalf("the page: %v", v["state"])
	}
	tl := v["timeline"].([]any)
	if last := tl[len(tl)-1].(map[string]any); last["ev"] != "cancelled" || last["by"] != "carol" || last["text"] != "test run" || last["label"] != "run cancelled" {
		t.Fatalf("timeline: %v", last)
	}
	// a late press of the old go card starts nothing, and a mark is refused
	e.pressGo(id, "alice", "yes")
	if e.run(id).Phase != PhaseCancelled {
		t.Fatalf("a cancelled run does not start: %s", e.run(id).Phase)
	}
	if w := e.do("POST", "/api/v1/runs/"+id+"/marks", "bot-alice", map[string]any{"ev": "start", "step": "0100-roll", "sid": "s2"}); w.Code != http.StatusConflict {
		t.Fatalf("no mark of a cancelled run: %d %s", w.Code, w.Body.String())
	}
	// it is finished in the runs list, and not among the active
	for status, want := range map[string]int{"finished": 1, "active": 0} {
		w := e.do("GET", "/api/v1/runs?status="+status, "bob", nil)
		if w.Header().Get("X-Total-Count") != itoa(want) {
			t.Fatalf("%s: %s %s", status, w.Header().Get("X-Total-Count"), w.Body.String())
		}
	}
	// a second cancel finds nothing to cancel
	if w := e.cancel(id, "alice", "yes", "again", "again", "bot-alice"); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "over already") {
		t.Fatalf("again: %d %s", w.Code, w.Body.String())
	}
}

func TestCancelARunThatHoldsALockFreesItForTheRunBehind(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "Go: none\nLock: prod")
	a := e.requested("bot-alice", okValues)
	b := e.requested("bot-alice", okValues)
	if e.run(a).Phase != PhaseRunning || e.run(b).Phase != PhaseQueued {
		t.Fatalf("%s %s", e.run(a).Phase, e.run(b).Phase)
	}
	if w := e.cancel(a, "alice", "yes", "stop it", "stop it", "bot-alice"); w.Code != http.StatusOK {
		t.Fatalf("cancel: %d %s", w.Code, w.Body.String())
	}
	if e.run(b).Phase != PhaseRunning {
		t.Fatalf("the run behind starts: %s", e.run(b).Phase)
	}
	// a queued run is cancelled the same way
	c := e.requested("bot-alice", okValues)
	if e.run(c).Phase != PhaseQueued {
		t.Fatalf("c: %s", e.run(c).Phase)
	}
	if w := e.cancel(c, "alice", "yes", "no need", "no need", "bot-alice"); w.Code != http.StatusOK || e.run(c).Phase != PhaseCancelled {
		t.Fatalf("a queued run: %d %s", w.Code, w.Body.String())
	}
}

func TestCancelARunThatStandsEndsItAndClosesItsCard(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "Go: none")
	id := e.requested("bot-alice", okValues)
	if _, _, err := e.p.store.Transit(id, "", 100, func(ctx TransitCtx) (Transition, error) {
		next := ctx.Run
		next.Phase, next.StoodAt, next.StandCard = PhaseStood, 50, "stand-card-1"
		return Transition{Next: &next}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if w := e.cancel(id, "carol", "yes", "gave up", "gave up", "bot-alice"); w.Code != http.StatusOK {
		t.Fatalf("cancel: %d %s", w.Code, w.Body.String())
	}
	r := e.run(id)
	if r.Phase != PhaseCancelled || r.StandCard != "" || r.StoodAt != 0 || r.StoodTotal <= 0 {
		t.Fatalf("the run: %+v", r)
	}
	if !strings.Contains(strings.Join(e.cards.closed, ","), "stand-card-1") {
		t.Fatalf("the stand card is closed: %v", e.cards.closed)
	}
}

func TestCancelNeedsAnApproverOrTheRequesterOnACardThatNamesThisRunAndReason(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	other := e.requested("bot-alice", okValues)
	e.srv.settings["Confirmers"] = "alice"
	type try struct {
		w    *httptest.ResponseRecorder
		code int
		why  string
	}
	tries := map[string]try{
		"a person outside the approvers":      {e.cancel(id, "mallory", "yes", "r", "r", "bot-alice"), 403, "neither among the approvers"},
		"an approver outside the Confirmers":  {e.cancel(id, "carol", "yes", "r", "r", "bot-alice"), 403, "not among the confirmers"},
		"a press that says no":                {e.cancel(id, "alice", "no", "r", "r", "bot-alice"), 403, "not a confirmation answered yes"},
		"another reason than the card's":      {e.cancel(id, "alice", "yes", "the card", "the body", "bot-alice"), 403, "does not name this act"},
		"a card of another run":               {e.do("POST", "/api/v1/runs/"+id+"/cancel", "bot-alice", map[string]any{"record": e.cancelRecord(other, "alice", "yes", cancelLine(other, "r")), "why": "r"}), 403, "the card does not name this act"},
		"a card titled for another run":       {e.do("POST", "/api/v1/runs/"+id+"/cancel", "bot-alice", map[string]any{"record": e.press(e.card(cardOpts{text: e.headed("bot-alice", nil, "🛡 **Confirm: "+cancelDo(other)+"**\nx\n\n**Commands:**\n```\n"+cancelLine(id, "r")+"\n```"), block: cancelLine(id, "r")}), pressOpts{user: "alice", block: []any{cancelLine(id, "r")}}).Id, "why": "r"}), 403, "the card's title does not name this act"},
		"a person carrying the record":        {e.cancel(id, "alice", "yes", "r", "r", "alice"), 403, "only from a bot"},
		"a bot of another person carrying it": {e.cancel(id, "alice", "yes", "r", "r", "bot-bob"), 403, "was not asked for"},
		"no reason":                           {e.cancel(id, "alice", "yes", "", "", "bot-alice"), 400, "a line of 1 to 200"},
		"a reason with a line break":          {e.cancel(id, "alice", "yes", "a\nb", "a\nb", "bot-alice"), 400, "a line of 1 to 200"},
		"a reason that is too long":           {e.cancel(id, "alice", "yes", strings.Repeat("x", 201), strings.Repeat("x", 201), "bot-alice"), 400, "a line of 1 to 200"},
		"a run that does not exist":           {e.do("POST", "/api/v1/runs/run-nothere0/cancel", "bot-alice", map[string]any{"record": "x", "why": "r"}), 404, ""},
		"no account":                          {e.do("POST", "/api/v1/runs/"+id+"/cancel", "", map[string]any{"record": "x", "why": "r"}), 401, ""},
	}
	for name, c := range tries {
		if c.w.Code != c.code || !strings.Contains(c.w.Body.String(), c.why) {
			t.Errorf("%s: %d %s, want %d with %q", name, c.w.Code, c.w.Body.String(), c.code, c.why)
		}
	}
	if e.run(id).Phase != PhaseRequested || e.run(other).Phase != PhaseRequested {
		t.Fatalf("nothing was cancelled: %s %s", e.run(id).Phase, e.run(other).Phase)
	}
}

func TestCancelAFinishedRunOrAMirrorRunIsRefused(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "Go: none")
	id := e.requested("bot-alice", okValues)
	for _, phase := range []string{"finished", "stopped", PhaseDeclined, PhaseLapsed} {
		if _, _, err := e.p.store.Transit(id, "", 100, func(ctx TransitCtx) (Transition, error) {
			next := ctx.Run
			next.Phase = phase
			return Transition{Next: &next}, nil
		}); err != nil {
			t.Fatal(err)
		}
		if w := e.cancel(id, "alice", "yes", "r"+phase, "r"+phase, "bot-alice"); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "over already ("+phase+")") {
			t.Fatalf("%s: %d %s", phase, w.Code, w.Body.String())
		}
		if e.run(id).Phase != phase {
			t.Fatalf("the phase is unchanged: %s", e.run(id).Phase)
		}
	}
	// a run the tool keeps on its machine is the tool's to stop
	if _, err := e.p.store.AddRunEvents("roll", "mirror-run-1", 1, "bot-alice", 100, []RunEvent{{Seq: 0, Ev: "start", Step: "0100-roll", TS: 1}}); err != nil {
		t.Fatal(err)
	}
	if w := e.cancel("mirror-run-1", "alice", "yes", "r", "r", "bot-alice"); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "kept by the tool") {
		t.Fatalf("mirror: %d %s", w.Code, w.Body.String())
	}
}

func TestCancelAnOldPressCannotCancelTwice(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	rec := e.cancelRecord(id, "alice", "yes", cancelLine(id, "r"))
	send := func() *httptest.ResponseRecorder {
		return e.do("POST", "/api/v1/runs/"+id+"/cancel", "bot-alice", map[string]any{"record": rec, "why": "r"})
	}
	if w := send(); w.Code != http.StatusOK {
		t.Fatalf("first: %d %s", w.Code, w.Body.String())
	}
	if w := send(); w.Code != http.StatusConflict {
		t.Fatalf("second: %d %s", w.Code, w.Body.String())
	}
	if got := strings.Join(e.evs(id), ","); got != "run-requested,go-ordered,cancelled" {
		t.Fatalf("one line: %s", got)
	}
}

func TestCancelNoReminderFollowsACancelledRun(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	if w := e.cancel(id, "alice", "yes", "r", "r", "bot-alice"); w.Code != http.StatusOK {
		t.Fatalf("cancel: %d %s", w.Code, w.Body.String())
	}
	before := len(e.srv.sent)
	// a notice that was fired before the cancel and not yet said is not said afterwards
	row := Clock{ID: 99, Run: id, Kind: ClockGoRemind, FiredAt: 5, Notice: (&Notice{Way: "say", Msg: "REMINDER of the go"}).json()}
	e.p.deliverRow(row, false)
	for _, p := range e.srv.sent[before:] {
		if strings.Contains(p.Message, "REMINDER") {
			t.Fatalf("a reminder followed the cancel: %s", p.Message)
		}
	}
	if _, _, err := e.p.store.Transit(id, "", 100, func(ctx TransitCtx) (Transition, error) { // a row that is due, made after the cancel
		return Transition{Clocks: []Clock{{Run: id, Kind: ClockGoRemind, DueAt: 1}}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	e.p.Tick()
	if cl, _ := e.p.store.Clocks(id); len(cl) != 0 {
		t.Fatalf("a row of a cancelled run is removed, not fired: %v", cl)
	}
	for _, p := range e.srv.sent[before:] {
		if strings.Contains(p.Message, "go reminder") || strings.Contains(p.Message, "stands") {
			t.Fatalf("a clock spoke after the cancel: %s", p.Message)
		}
	}
}

// ── withdrawing a run that waits for its go (Decision 52) ────────────────────────────────────────────────────────

// The bot that asked for a run in `requested` withdraws it with no card of a person: its go card is closed, its clocks are gone, the
// run is cancelled with the bot's login and the reason, and a late go press or a mark changes nothing.
func TestWithdrawTheBotThatAskedEndsARequestedRunWithoutACard(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	goCard := e.run(id).GoCard
	if goCard == "" {
		t.Fatal("the test needs a go card")
	}
	if _, _, err := e.p.store.Transit(id, "", 100, func(ctx TransitCtx) (Transition, error) {
		return Transition{Clocks: []Clock{{Run: id, Kind: ClockGoRemind, DueAt: 1}, {Run: id, Kind: ClockGoLapse, DueAt: 2}}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	w := e.withdraw(id, "bot-alice", "the head moved")
	m := decode(t, w)
	if w.Code != http.StatusOK || m["state"] != "cancelled" || m["by"] != "alice-builder" || m["why"] != "the head moved" {
		t.Fatalf("withdraw: %d %s", w.Code, w.Body.String())
	}
	r := e.run(id)
	if r.Phase != PhaseCancelled || r.GoCard != "" {
		t.Fatalf("the run: %+v", r)
	}
	if got := strings.Join(e.evs(id), ","); got != "run-requested,go-ordered,cancelled" {
		t.Fatalf("events: %s", got)
	}
	evs, _ := e.p.store.RunEvents(id)
	last := evs[len(evs)-1]
	if last.By != "alice-builder" || last.Why != "the head moved" || last.Record != "" || last.Origin != OriginPlugin || last.Via != "plugin" || last.SentBy != "bot-alice" {
		t.Fatalf("the line says who and why, with no press record: %+v", last)
	}
	if cl, _ := e.p.store.Clocks(id); len(cl) != 0 {
		t.Fatalf("the clocks are gone: %v", cl)
	}
	if !strings.Contains(strings.Join(e.cards.closed, ","), goCard) {
		t.Fatalf("the go card is closed: %v (was %s)", e.cards.closed, goCard)
	}
	if !e.said("Run "+id+" was cancelled by alice-builder before its go: the head moved") || e.said("Run "+id+" was cancelled by @alice-builder before its go") {
		t.Fatal("the thread says who and why, the bot without a mention")
	}
	v := decode(t, e.do("GET", "/api/v1/runs/"+id, "bob", nil))
	if v["state"] != "cancelled" {
		t.Fatalf("the page: %v", v["state"])
	}
	tl := v["timeline"].([]any)
	if last := tl[len(tl)-1].(map[string]any); last["ev"] != "cancelled" || last["by"] != "alice-builder" || last["text"] != "the head moved" || last["label"] != "run cancelled" {
		t.Fatalf("timeline: %v", last)
	}
	e.pressGo(id, "alice", "yes")
	if e.run(id).Phase != PhaseCancelled {
		t.Fatalf("a withdrawn run does not start: %s", e.run(id).Phase)
	}
	if w := e.do("POST", "/api/v1/runs/"+id+"/marks", "bot-alice", map[string]any{"ev": "start", "step": "0100-roll", "sid": "s2"}); w.Code != http.StatusConflict {
		t.Fatalf("no mark of a withdrawn run: %d %s", w.Code, w.Body.String())
	}
	for status, want := range map[string]int{"finished": 1, "active": 0} {
		w := e.do("GET", "/api/v1/runs?status="+status, "bob", nil)
		if w.Header().Get("X-Total-Count") != itoa(want) {
			t.Fatalf("%s: %s %s", status, w.Header().Get("X-Total-Count"), w.Body.String())
		}
	}
}

func TestWithdrawNeedsTheBotThatAsked(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	for name, sender := range map[string]string{"a bot of another owner": "bot-bob", "another bot of the same owner": "bot-alice2"} {
		w := e.withdraw(id, sender, "the head moved")
		if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "comes only from the bot that asked for this run (@alice-builder)") {
			t.Errorf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}
	if w := e.withdraw(id, "bob", "the head moved"); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "comes only from a bot") {
		t.Fatalf("a person: %d %s", w.Code, w.Body.String())
	}
	// a run a person started with Start names that person: its owner's bot does not withdraw it, and the person herself is no bot
	pid := e.requested("alice", okValues)
	r := e.run(pid)
	if r.Trigger != "button" || r.RequestedBy != "alice" {
		t.Fatalf("the person's run: %+v", r)
	}
	if w := e.withdraw(pid, "alice", "the head moved"); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "comes only from a bot") {
		t.Fatalf("the person herself: %d %s", w.Code, w.Body.String())
	}
	if w := e.withdraw(pid, "bot-alice", "the head moved"); !strings.Contains(w.Body.String(), "comes only from the bot that asked for this run (@alice)") {
		t.Fatalf("the owner's bot on the person's run: %d %s", w.Code, w.Body.String())
	}
	if e.run(id).Phase != PhaseRequested || e.run(pid).Phase != PhaseRequested {
		t.Fatalf("nothing was withdrawn: %s %s", e.run(id).Phase, e.run(pid).Phase)
	}
}

func TestWithdrawARunThatHasBegunOrIsOverIsRefused(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	e.pressGo(id, "alice", "yes")
	if e.run(id).Phase != PhaseRunning {
		t.Fatalf("the run is running: %s", e.run(id).Phase)
	}
	if w := e.withdraw(id, "bot-alice", "r"); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "this run has begun (running)") ||
		!strings.Contains(w.Body.String(), "only a run that waits for its go is withdrawn by the bot that asked") {
		t.Fatalf("running: %d %s", w.Code, w.Body.String())
	}
	// a queued run of a plan that goes at once
	e2 := newTrigEnv(t)
	goodConcept(e2, "Go: none\nLock: prod")
	a := e2.requested("bot-alice", okValues)
	b := e2.requested("bot-alice", okValues)
	if e2.run(a).Phase != PhaseRunning || e2.run(b).Phase != PhaseQueued {
		t.Fatalf("a %s b %s", e2.run(a).Phase, e2.run(b).Phase)
	}
	if w := e2.withdraw(b, "bot-alice", "r"); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "this run has begun (queued)") {
		t.Fatalf("queued: %d %s", w.Code, w.Body.String())
	}
	// a run that is over
	e3 := newTrigEnv(t)
	goodConcept(e3, "")
	oid := e3.requested("bot-alice", okValues)
	for _, phase := range []string{"finished", "stopped", PhaseDeclined, PhaseLapsed, PhaseCancelled} {
		if _, _, err := e3.p.store.Transit(oid, "", 100, func(ctx TransitCtx) (Transition, error) {
			next := ctx.Run
			next.Phase = phase
			return Transition{Next: &next}, nil
		}); err != nil {
			t.Fatal(err)
		}
		if w := e3.withdraw(oid, "bot-alice", "r"); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "this run is over already ("+phase+")") {
			t.Fatalf("%s: %d %s", phase, w.Code, w.Body.String())
		}
		if e3.run(oid).Phase != phase {
			t.Fatalf("the phase is unchanged: %s", e3.run(oid).Phase)
		}
	}
	// a run the tool keeps on its machine is the tool's to stop
	if _, err := e3.p.store.AddRunEvents("roll", "mirror-run-1", 1, "bot-alice", 100, []RunEvent{{Seq: 0, Ev: "start", Step: "0100-roll", TS: 1}}); err != nil {
		t.Fatal(err)
	}
	if w := e3.withdraw("mirror-run-1", "bot-alice", "r"); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "kept by the tool") {
		t.Fatalf("mirror: %d %s", w.Code, w.Body.String())
	}
}

func TestWithdrawABadReasonNameOrBodyIsRefused(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	tries := map[string]struct {
		path string
		body any
		msg  string
	}{
		"no reason":                       {"/api/v1/runs/" + id + "/withdraw", map[string]any{"why": ""}, "a line of 1 to 200"},
		"a reason that is too long":       {"/api/v1/runs/" + id + "/withdraw", map[string]any{"why": strings.Repeat("x", 201)}, "a line of 1 to 200"},
		"a reason with a line break":      {"/api/v1/runs/" + id + "/withdraw", map[string]any{"why": "a\nb"}, "a line of 1 to 200"},
		"a field the route does not know": {"/api/v1/runs/" + id + "/withdraw", map[string]any{"why": "r", "record": "r1"}, "only the reason"},
		"no body":                         {"/api/v1/runs/" + id + "/withdraw", nil, "only the reason"},
		"a bad run id":                    {"/api/v1/runs/BAD/withdraw", map[string]any{"why": "r"}, "bad run id"},
	}
	for name, c := range tries {
		if w := e.do("POST", c.path, "bot-alice", c.body); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), c.msg) {
			t.Errorf("%s: %d %s, want 400 with %q", name, w.Code, w.Body.String(), c.msg)
		}
	}
	if e.run(id).Phase != PhaseRequested {
		t.Fatalf("nothing was withdrawn: %s", e.run(id).Phase)
	}
}

func TestWithdrawInQuietHoursOrdersNoGoCardLater(t *testing.T) {
	c := newClkEnv(t)
	c.srv.settings["QuietFrom"], c.srv.settings["QuietTo"], c.srv.settings["QuietZone"] = "22:00", "08:00", "Europe/Moscow"
	goodConcept(c.trigEnv, "")
	c.at("2026-12-20T23:00:00Z") // 02:00 on the 21st in Moscow
	id := c.requested("bot-alice", okValues)
	r := c.run(id)
	if r.GoCard != "" || len(c.cards.order) != 0 || !strings.Contains(c.rows(id), ClockGoCard) {
		t.Fatalf("no card at night, one clock for the morning: %q %s", r.GoCard, c.rows(id))
	}
	before := len(c.srv.sent)
	if w := c.withdraw(id, "bot-alice", "the head moved"); w.Code != http.StatusOK {
		t.Fatalf("withdraw: %d %s", w.Code, w.Body.String())
	}
	if r := c.run(id); r.Phase != PhaseCancelled || c.rows(id) != "" {
		t.Fatalf("the run and its clocks: %+v %q", r, c.rows(id))
	}
	c.at("2026-12-21T05:00:00Z")
	c.tick()
	if len(c.cards.order) != 0 {
		t.Fatalf("no go card is ordered after the withdraw: %v", c.cards.order)
	}
	for _, p := range c.srv.sent[before:] {
		if strings.Contains(p.Message, "go card") || strings.Contains(p.Message, "go reminder") || strings.Contains(p.Message, "waits for the morning") {
			t.Fatalf("a clock spoke after the withdraw: %s", p.Message)
		}
	}
	if c.run(id).Phase != PhaseCancelled {
		t.Fatalf("the run stays cancelled: %s", c.run(id).Phase)
	}
}

func TestWithdrawDoesNotMoveTheLock(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "Lock: deploy")
	id := e.requested("bot-alice", okValues)
	if r := e.run(id); r.Lock != "deploy" {
		t.Fatalf("the run names its lock: %q", r.Lock)
	}
	if held, _ := e.p.store.LockRuns("deploy"); len(held) != 0 {
		t.Fatalf("a run that waits for its go holds or queues for no lock: %v", held)
	}
	if w := e.withdraw(id, "bot-alice", "the head moved"); w.Code != http.StatusOK {
		t.Fatalf("withdraw: %d %s", w.Code, w.Body.String())
	}
	if r := e.run(id); r.Phase != PhaseCancelled || r.Lock != "deploy" {
		t.Fatalf("the lock of the run is not touched: %+v", r)
	}
	if held, _ := e.p.store.LockRuns("deploy"); len(held) != 0 {
		t.Fatalf("a withdrawn run holds no lock: %v", held)
	}
	b := e.requested("bot-alice", okValues)
	e.pressGo(b, "alice", "yes")
	if e.run(b).Phase != PhaseRunning {
		t.Fatalf("another run of the lock starts as usual: %s", e.run(b).Phase)
	}
}

// archiveContract is the contract of the archive mark, the same for the memory store and the SQL one: it is kept apart from the versions, an
// import does not rewrite it, a press gives one act and so does its card, a press older than the last change of the state is refused, a change
// is one atomic step, and a name nobody published cannot be archived. Times are in milliseconds, as the edge writes them.
func archiveContract(t *testing.T, s Store) {
	t.Helper()
	v := Version{Playbook: "pb", Text: "t", TextSHA: "x", Structure: "{}", SharedBy: "u", SharedAt: 5}
	if _, _, err := s.AddVersion(v, anyone); err != nil {
		t.Fatal(err)
	}
	if m, err := s.PlaybookMeta("pb"); err != nil || m.ArchivedAt != 0 || m.ArchivedBy != "" || m.ArchiveChangedAt != 0 {
		t.Fatalf("not archived at first: %+v %v", m, err)
	}
	act := func(on bool, at, pressAt int64, by, rec, card string) error {
		return s.SetArchived(ArchiveAct{Playbook: "pb", On: on, At: at, By: by, Record: rec, Card: card, PressAt: pressAt})
	}
	if err := s.SetArchived(ArchiveAct{Playbook: "nobody", On: true, At: 10000, By: "alice", Record: "rec-0", Card: "card-0", PressAt: 9000}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a name nobody published: %v", err)
	}
	if err := act(true, 10000, 9000, "alice", "rec-1", "card-1"); err != nil {
		t.Fatal(err)
	}
	if m, _ := s.PlaybookMeta("pb"); m.ArchivedAt != 10 || m.ArchivedBy != "alice" || m.ArchiveChangedAt != 10000 {
		t.Fatalf("archived: %+v", m)
	}
	if ms, _ := s.PlaybookMetas(); ms["pb"].ArchivedAt != 10 || ms["pb"].ArchiveChangedAt != 10000 {
		t.Fatalf("the list of metas says it too: %+v", ms["pb"])
	}
	if err := act(false, 11000, 10500, "alice", "rec-1", "card-9"); !errors.Is(err, ErrRecordUsed) {
		t.Fatalf("one press, one act: %v", err)
	}
	if err := act(false, 11000, 10500, "alice", "rec-2", "card-1"); !errors.Is(err, ErrRecordUsed) {
		t.Fatalf("another press of the same card is not another act: %v", err)
	}
	if err := act(true, 11000, 10500, "bob", "rec-3", "card-3"); !errors.Is(err, ErrArchiveState) {
		t.Fatalf("archived already: %v", err)
	}
	if err := act(false, 11000, 9500, "carol", "rec-4", "card-4"); !errors.Is(err, ErrArchiveStale) {
		t.Fatalf("a press older than the last change: %v", err)
	}
	if err := act(false, 11000, 10000, "carol", "rec-5", "card-5"); !errors.Is(err, ErrArchiveStale) {
		t.Fatalf("a press at the moment of the last change is not after it: %v", err)
	}
	if m, _ := s.PlaybookMeta("pb"); m.ArchivedAt != 10 || m.ArchivedBy != "alice" || m.ArchiveChangedAt != 10000 {
		t.Fatalf("a refused act changes nothing: %+v", m)
	}
	v.Text = "t2"
	if n, _, err := s.AddVersion(v, anyone); err != nil || n != 2 {
		t.Fatalf("a new version of an archived playbook is kept: %d %v", n, err)
	}
	if err := act(false, 12000, 11000, "carol", "rec-3", "card-6"); err != nil { // rec-3 was refused before: a refused act burns nothing
		t.Fatal(err)
	}
	if m, _ := s.PlaybookMeta("pb"); m.ArchivedAt != 0 || m.ArchivedBy != "" || m.ArchiveChangedAt != 12000 {
		t.Fatalf("brought back: the time of the return is kept, the name of who archived is not: %+v", m)
	}
	if err := act(true, 13000, 11500, "bob", "rec-7", "card-7"); !errors.Is(err, ErrArchiveStale) {
		t.Fatalf("a press made before the return cannot archive again: %v", err)
	}
	if err := act(true, 13000, 12500, "bob", "rec-8", "card-8"); err != nil {
		t.Fatal(err)
	}
	if vs, _ := s.Versions("pb"); len(vs) != 2 {
		t.Fatalf("the history stays: %d", len(vs))
	}
	// two presses at once on two cards: one change, the other is told the state is as it asks already
	if err := act(false, 14000, 13500, "alice", "rec-9", "card-9"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	res := make([]error, 4)
	for i := range res {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			res[i] = act(true, 15000, 14500, "u"+itoa(i), "rec-c"+itoa(i), "card-c"+itoa(i))
		}(i)
	}
	wg.Wait()
	ok, already := 0, 0
	for _, err := range res {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, ErrArchiveState):
			already++
		default:
			t.Fatalf("a concurrent press: %v", err)
		}
	}
	if ok != 1 || already != 3 {
		t.Fatalf("one change, the rest told archived already: %d %d", ok, already)
	}
	// an import of a name from git never rewrites the mark
	if _, err := s.ImportCommit(oneItemCommit(sh(1), "roll")); err != nil {
		t.Fatal(err)
	}
	if err := s.SetArchived(ArchiveAct{Playbook: "backend", On: true, At: 20000, By: "alice", Record: "rec-g1", Card: "card-g1", PressAt: 19000}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ImportCommit(oneItemCommit(sh(2), "roll twice")); err != nil {
		t.Fatal(err)
	}
	if m, err := s.PlaybookMeta("backend"); err != nil || m.ArchivedAt != 20 || m.ArchivedBy != "alice" || m.Source != SourceGit {
		t.Fatalf("an import of a newer commit keeps the archive mark: %+v %v", m, err)
	}
}

func TestMemoryStoreArchive(t *testing.T) { archiveContract(t, NewMemoryStore()) }

// The words of the two cards are the ones the tool sends (tests/test_plan_lifecycle.py holds the same literals): a test that builds a card with the
// plugin's own functions cannot see a word that both sides lost.
func TestLifecycleTheWordsOfTheCardsAreFixed(t *testing.T) {
	for got, want := range map[string]string{
		archiveDo("x", "on"):                       "archive playbook x",
		archiveDo("x", "off"):                      "bring playbook x back from the archive",
		archiveLine("x", "on", "d"):                "archive playbook x on digest d",
		archiveLine("x", "off", "d"):               "archive playbook x off digest d",
		cancelDo("run-abcdefgh"):                   "cancel run run-abcdefgh",
		cancelLine("run-abcdefgh", "r"):            "cancel run run-abcdefgh why 454349e422f05297",
		whyHash("a rehearsal"):                     hexsha([]byte("a rehearsal"))[:16],
		whyHash(strings.Repeat("x", maxCancelWhy)): hexsha([]byte(strings.Repeat("x", maxCancelWhy)))[:16],
	} {
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
	if !archiveTitled("🛡 **Confirm: archive playbook x**\nmore", "x", "on") || archiveTitled("🛡 **Confirm: archive playbook x**", "x", "off") || archiveTitled("archive playbook x", "x", "on") {
		t.Error("the title of an archive card")
	}
	if !cancelTitled("🛡 **Confirm: cancel run run-abcdefgh**\nmore", "run-abcdefgh") || cancelTitled("🛡 **Confirm: cancel run run-abcdefgh2**", "run-abcdefgh") {
		t.Error("the title of a cancel card")
	}
}

func TestCancelTheReasonIsTrimmedAsTheToolTrimsIt(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	if w := e.cancel(id, "alice", "yes", "r", "  r \n", "bot-alice"); w.Code != http.StatusOK || decode(t, w)["why"] != "r" {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

// The person who asked for a run may press its card too, even when she is not among the approvers; for a run a role asked for there is no such person.
func TestCancelThePersonWhoAskedForTheRunMayPressItsCard(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	for trigger, want := range map[string]int{"button": http.StatusOK, "autorun": http.StatusForbidden} {
		id := "run-asked-" + trigger
		run := Run{ID: id, Playbook: "roll", Version: 1, StartedAt: 100, StartedBy: "mallory", Phase: PhaseRequested, Trigger: trigger, RequestedBy: "mallory",
			Digest: e.digest, Thread: "post1", Channel: "chan-runs", Authority: AuthorityPlugin}
		if err := e.p.store.CreateRequest(run, stamp(time.Now(), "run-requested", "mallory", trigger, "", "", "mallory"), RequestLimit{}); err != nil {
			t.Fatal(err)
		}
		if w := e.cancel(id, "mallory", "yes", "mine", "mine", "bot-alice"); w.Code != want {
			t.Errorf("%s: %d %s, want %d", trigger, w.Code, w.Body.String(), want)
		}
	}
}

func TestLifecycleABadNameOrRunIdIsRefusedBeforeAnythingIsRead(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	if w := e.do("POST", "/api/v1/playbooks/Bad_Name/archive", "bot-alice", map[string]any{"record": "x", "state": "on"}); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "bad playbook name") {
		t.Fatalf("archive: %d %s", w.Code, w.Body.String())
	}
	if w := e.do("POST", "/api/v1/runs/BAD/cancel", "bot-alice", map[string]any{"record": "x", "why": "r"}); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "bad run id") {
		t.Fatalf("cancel: %d %s", w.Code, w.Body.String())
	}
}

// ── a playbook from git, and the owner of a name (Decision 42) ──────────────────────────────────────────────────

// gitPlaybook imports the playbook `backend` the way the source does: its owner is the plugin's own bot, which no person stands behind.
func (e *trigEnv) gitPlaybook() {
	e.t.Helper()
	if _, err := e.p.botUserID(); err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.p.store.ImportCommit(oneItemCommit(sh(1), "roll the release")); err != nil {
		e.t.Fatal(err)
	}
	e.name = "backend"
}

// A playbook read from git has the plugin's own bot as its owner and no person: the check of the owner's bot is not the thing that refuses it. An
// approver's press is enough, whichever bot carries the record, and no one else's.
func TestArchiveAPlaybookFromGitNeedsAnApproversPressAndNoOwnersBot(t *testing.T) {
	e := newTrigEnv(t)
	e.gitPlaybook()
	d := e.latestDigest()
	if w := e.archiveCard("mallory", "on", d, "yes", "bot-alice"); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "not among the approvers") {
		t.Fatalf("a person outside the approvers: %d %s", w.Code, w.Body.String())
	}
	if w := e.archiveCard("alice", "on", d, "yes", "alice"); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "only from a bot") {
		t.Fatalf("a person carrying the record: %d %s", w.Code, w.Body.String())
	}
	if w := e.archiveCard("carol", "on", d, "yes", "bot-bob"); w.Code != http.StatusOK || decode(t, w)["by"] != "carol" {
		t.Fatalf("an approver's press carried by a bot of someone else: %d %s", w.Code, w.Body.String())
	}
	if got := e.listed(""); got["backend"] {
		t.Fatalf("it is hidden: %v", got)
	}
	if w := e.archiveCard("alice", "off", d, "yes", "bot-alice"); w.Code != http.StatusOK {
		t.Fatalf("back: %d %s", w.Code, w.Body.String())
	}
}

// A run of a playbook from git, even one a person started with the Start button, is cancelled on the press of an approver or of the person who asked for it.
func TestCancelARunOfAPlaybookFromGitIsPressedByAnApproverOrTheRequester(t *testing.T) {
	e := newTrigEnv(t)
	e.gitPlaybook()
	mk := func(id, trigger, by string) {
		run := Run{ID: id, Playbook: "backend", Version: 1, StartedAt: 100, StartedBy: by, Phase: PhaseRequested, Trigger: trigger, RequestedBy: by,
			Digest: e.latestDigest(), Thread: "post1", Channel: "chan-runs", Authority: AuthorityPlugin}
		if err := e.p.store.CreateRequest(run, stamp(time.Now(), "run-requested", by, trigger, "", "", by), RequestLimit{}); err != nil {
			t.Fatal(err)
		}
	}
	e.srv.users["dave"] = "dave"
	mk("run-gitstart1", "button", "mallory")
	mk("run-gitstart2", "button", "mallory")
	mk("run-gitstart3", "button", "mallory")
	if w := e.cancel("run-gitstart1", "mallory", "yes", "mine", "mine", "bot-bob"); w.Code != http.StatusOK {
		t.Fatalf("the person who pressed Start: %d %s", w.Code, w.Body.String())
	}
	if w := e.cancel("run-gitstart2", "carol", "yes", "stuck", "stuck", "bot-alice"); w.Code != http.StatusOK {
		t.Fatalf("an approver: %d %s", w.Code, w.Body.String())
	}
	if w := e.cancel("run-gitstart3", "dave", "yes", "x", "x", "bot-alice"); w.Code == http.StatusOK || e.run("run-gitstart3").Phase != PhaseRequested {
		t.Fatalf("someone else: %d %s", w.Code, w.Body.String())
	}
	if w := e.cancel("run-gitstart3", "mallory", "yes", "x", "x", "alice"); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "only from a bot") {
		t.Fatalf("a person carrying the record: %d %s", w.Code, w.Body.String())
	}
}

// The person the name belongs to may press the cancel of its runs too, as she may press its archive, when the Approvers line names others.
func TestCancelThePersonTheNameBelongsToMayPressItsCardWhenOthersAreTheApprovers(t *testing.T) {
	e := newTrigEnv(t)
	e.shareConceptText(strings.Replace(fmt.Sprintf(rollConcept, "", ""), "Approvers: alice, carol", "Approvers: carol", 1), "HOST=host-a\nTAG=v1\n")
	if w := e.giveStanding("carol"); w.Code != http.StatusCreated {
		t.Fatalf("standing: %d %s", w.Code, w.Body.String())
	}
	id := e.requested("bot-alice", okValues)
	if w := e.cancel(id, "mallory", "yes", "r", "r", "bot-alice"); w.Code != http.StatusForbidden {
		t.Fatalf("a stranger: %d %s", w.Code, w.Body.String())
	}
	if w := e.cancel(id, "alice", "yes", "stuck", "stuck", "bot-alice"); w.Code != http.StatusOK || decode(t, w)["by"] != "alice" {
		t.Fatalf("the owner: %d %s", w.Code, w.Body.String())
	}
}

// ── a run that was asked for before the playbook was archived ────────────────────────────────────────────────────

// An archived playbook takes no new run, and a run asked for before it was archived does not begin on a go press either: the go is refused with the
// reason, its card is closed, and the run waits (it can be cancelled). Bringing the playbook back asks for the go again.
func TestArchiveARunThatWaitsForItsGoDoesNotStartOnAGoPress(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	goCard := e.run(id).GoCard
	if goCard == "" {
		t.Fatal("the test needs a go card")
	}
	if w := e.archiveCard("alice", "on", e.latestDigest(), "yes", "bot-alice"); w.Code != http.StatusOK {
		t.Fatalf("archive: %d %s", w.Code, w.Body.String())
	}
	e.pressGo(id, "alice", "yes")
	r := e.run(id)
	if r.Phase != PhaseRequested || r.GoCard != "" {
		t.Fatalf("the run does not start and its card is not waited for: %+v", r)
	}
	if !strings.Contains(strings.Join(e.cards.closed, ","), goCard) {
		t.Fatalf("the go card is closed: %v", e.cards.closed)
	}
	evs, _ := e.p.store.RunEvents(id)
	if last := evs[len(evs)-1]; last.Ev != "go-refused" || !strings.Contains(last.Why, "archived") {
		t.Fatalf("the journal says why: %+v", last)
	}
	if !e.said("is archived") {
		t.Fatal("the thread says why")
	}
	if got := len(e.cards.order); got != 1 {
		t.Fatalf("no fresh go card is ordered for an archived playbook: %d", got)
	}
	// the run can be cancelled, and the playbook brought back asks for the go again
	if w := e.archiveCard("alice", "off", e.latestDigest(), "yes", "bot-alice"); w.Code != http.StatusOK {
		t.Fatalf("back: %d %s", w.Code, w.Body.String())
	}
	if r := e.run(id); r.Phase != PhaseRequested || r.GoCard == "" || r.GoCard == goCard {
		t.Fatalf("the go is asked for again: %+v", r)
	}
	e.pressGo(id, "alice", "yes")
	if e.run(id).Phase != PhaseRunning {
		t.Fatalf("it starts after the return: %s", e.run(id).Phase)
	}
}

func TestArchiveAQueuedRunDoesNotStartWhenItsLockIsFree(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "Go: none\nLock: prod")
	a := e.requested("bot-alice", okValues)
	b := e.requested("bot-alice", okValues)
	if e.run(a).Phase != PhaseRunning || e.run(b).Phase != PhaseQueued {
		t.Fatalf("%s %s", e.run(a).Phase, e.run(b).Phase)
	}
	if w := e.archiveCard("alice", "on", e.latestDigest(), "yes", "bot-alice"); w.Code != http.StatusOK {
		t.Fatalf("archive: %d %s", w.Code, w.Body.String())
	}
	if w := e.cancel(a, "alice", "yes", "stop it", "stop it", "bot-alice"); w.Code != http.StatusOK {
		t.Fatalf("cancel: %d %s", w.Code, w.Body.String())
	}
	if r := e.run(b); r.Phase != PhaseRequested || r.QueuedAt != 0 {
		t.Fatalf("the run behind does not start: %+v", r)
	}
	if !e.said("is archived") || e.said("waits for agreement") {
		t.Fatal("the thread says why, and does not say it waits for an agreement")
	}
}

// A no is still a no: the approvers may decline the go of a run of an archived playbook.
func TestArchiveAnArchivedPlaybooksRunMayStillBeDeclined(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	if w := e.archiveCard("alice", "on", e.latestDigest(), "yes", "bot-alice"); w.Code != http.StatusOK {
		t.Fatalf("archive: %d %s", w.Code, w.Body.String())
	}
	e.pressGo(id, "alice", "no")
	if e.run(id).Phase != PhaseDeclined {
		t.Fatalf("a no declines: %s", e.run(id).Phase)
	}
}

// A card asked for by a bot of another person is no card of this playbook, whoever carries its record.
func TestLifecycleACardAskedForByTheBotOfAnotherPersonIsRefused(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	d := e.latestDigest()
	line := archiveLine("roll", "on", d)
	text := e.headed("bot-bob", nil, "🛡 **Confirm: "+archiveDo("roll", "on")+"**\nx\n\n**Commands:**\n```\n"+line+"\n```")
	rec := e.press(e.card(cardOpts{text: text, block: line, requester: "bot-bob"}), pressOpts{user: "alice", block: []any{line}, requester: "bot-bob", at: e.p.now().UnixMilli()})
	if w := e.do("POST", "/api/v1/playbooks/roll/archive", "bot-alice", map[string]any{"record": rec.Id, "state": "on"}); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "not asked for by a bot that may publish") {
		t.Fatalf("archive: %d %s", w.Code, w.Body.String())
	}
	cline := cancelLine(id, "r")
	ctext := e.headed("bot-bob", nil, "🛡 **Confirm: "+cancelDo(id)+"**\nx\n\n**Commands:**\n```\n"+cline+"\n```")
	crec := e.press(e.card(cardOpts{text: ctext, block: cline, requester: "bot-bob"}), pressOpts{user: "alice", block: []any{cline}, requester: "bot-bob"})
	if w := e.do("POST", "/api/v1/runs/"+id+"/cancel", "bot-alice", map[string]any{"record": crec.Id, "why": "r"}); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "not asked for by a bot that may publish") {
		t.Fatalf("cancel: %d %s", w.Code, w.Body.String())
	}
}

// a store whose look at a lock fails a number of times
type lockFlaky struct {
	Store
	fail int
}

func (f *lockFlaky) LockRuns(lock string) ([]Run, error) {
	if f.fail > 0 {
		f.fail--
		return nil, errors.New("the database is busy")
	}
	return f.Store.LockRuns(lock)
}

// A handover of the lock that fails after a cancel is logged and tried again on the next tick: the run behind does not wait for another trigger.
func TestCancelAFailedHandoverOfTheLockIsLoggedAndRetriedOnTheNextTick(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "Go: none\nLock: prod")
	a := e.requested("bot-alice", okValues)
	b := e.requested("bot-alice", okValues)
	e.p.store = &lockFlaky{Store: e.p.store, fail: 1}
	e.srv.logs = nil
	if w := e.cancel(a, "alice", "yes", "stop it", "stop it", "bot-alice"); w.Code != http.StatusOK {
		t.Fatalf("cancel: %d %s", w.Code, w.Body.String())
	}
	if e.run(b).Phase != PhaseQueued {
		t.Fatalf("the handover failed: the run behind waits: %s", e.run(b).Phase)
	}
	if !strings.Contains(strings.Join(e.srv.logs, "\n"), "lock prod") {
		t.Fatalf("the failure is logged: %v", e.srv.logs)
	}
	e.p.Tick()
	if e.run(b).Phase != PhaseRunning {
		t.Fatalf("the next tick hands the lock over: %s", e.run(b).Phase)
	}
}

// The cancel is said in the run's thread and mentions the actor of the step in hand by the login of its bot, so that the actor learns at once.
func TestCancelTheThreadMentionsTheActorOfTheStepInHand(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "Go: none")
	id := e.requested("bot-alice", okValues)
	if e.run(id).Phase != PhaseRunning {
		t.Fatalf("the run is under way: %s", e.run(id).Phase)
	}
	if w := e.cancel(id, "carol", "yes", "wrong host", "wrong host", "bot-alice"); w.Code != http.StatusOK {
		t.Fatalf("cancel: %d %s", w.Code, w.Body.String())
	}
	said := ""
	for _, p := range e.srv.sent {
		if strings.Contains(p.Message, "was cancelled by @carol") && p.RootId != "" { // the post in the run's thread, not the direct message
			said = p.Message
		}
	}
	if !strings.Contains(said, "alice-builder: the run is over") || strings.Contains(said, "@alice-builder") {
		t.Fatalf("the thread says who cancelled and names the actor plainly: %q", said)
	}
	// a run that has not begun has no step in hand: nobody is mentioned
	e2 := newTrigEnv(t)
	goodConcept(e2, "")
	id2 := e2.requested("bot-alice", okValues)
	if w := e2.cancel(id2, "carol", "yes", "r", "r", "bot-alice"); w.Code != http.StatusOK {
		t.Fatalf("cancel: %d %s", w.Code, w.Body.String())
	}
	for _, p := range e2.srv.sent {
		if strings.Contains(p.Message, "was cancelled by @carol") && strings.Contains(p.Message, "alice-builder") {
			t.Fatalf("no step is in hand: %q", p.Message)
		}
	}
}

// the second an archive is kept as is never 0, which reads "not archived"
func TestArchiveTheSecondOfAnArchiveIsNeverZero(t *testing.T) {
	for at, want := range map[int64]int64{0: 1, 1: 1, 999: 1, 1000: 1, 1999: 1, 2000: 2, 10500: 10} {
		if got := archiveSecond(at); got != want {
			t.Errorf("archiveSecond(%d) = %d, want %d", at, got, want)
		}
	}
}

// The actor of the step in hand is read among the bots of the owner of the playbook: the bot of the same role that another owner holds is not mentioned.
func TestCancelTheActorIsResolvedAmongTheBotsOfTheOwnerOnly(t *testing.T) {
	e := newTrigEnv(t)
	e.shareConceptText(strings.Replace(fmt.Sprintf(rollConcept, "Go: none", ""), "  who:     alice-builder\n  say:", "  who:     builder\n  say:", 1), "HOST=host-a\nTAG=v1\n")
	if w := e.giveStanding("alice"); w.Code != http.StatusCreated {
		t.Fatalf("standing: %d %s", w.Code, w.Body.String())
	}
	e.srv.bots = append(e.srv.bots, "alice-builder") // the bot list shows the account bot-alice has (its owner is alice by default)
	ownedBots(t, e.p, map[string]string{"bob-builder": "bob"})
	id := e.requested("bot-alice", okValues)
	if w := e.cancel(id, "carol", "yes", "wrong host", "wrong host", "bot-alice"); w.Code != http.StatusOK {
		t.Fatalf("cancel: %d %s", w.Code, w.Body.String())
	}
	said := ""
	for _, p := range e.srv.sent {
		if strings.Contains(p.Message, "was cancelled by @carol") && p.RootId != "" {
			said = p.Message
		}
	}
	if !strings.Contains(said, "alice-builder: the run is over") || strings.Contains(said, "@alice-builder") || strings.Contains(said, "no bot") {
		t.Fatalf("the owner's bot of the role is named plainly: %q", said)
	}
}
