package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The standing agreement's cards (D63): the plugin orders a confirm card (no term, or withdrawal) or an ask card with the term
// ladder in the playbook's thread; a press on it is checked and carried out by the plugin.

func (e *trigEnv) shareTermConcept(term string, headers ...string) {
	e.t.Helper()
	hdr := ""
	if len(headers) > 0 {
		hdr = headers[0]
	}
	block := "  limit:  3 per 1d\n  term:    " + term + "\n"
	if strings.Contains(hdr, "Go: none") {
		block += "  go:     none\n"
	}
	concept := strings.Replace(fmt.Sprintf(rollConcept, hdr, ""), "  limit:  3 per 1d\n", block, 1)
	e.shareConceptText(concept, "HOST=host-a\nTAG=v1\n")
}

func (e *trigEnv) orderStandingCard(state string) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.do("POST", "/api/v1/playbooks/"+e.name+"/standing/card", "bot-alice", map[string]any{"state": state, "thread": starterThread})
}

func (e *trigEnv) pressStandingCard(id, user string) {
	e.t.Helper()
	o := e.cards.orders[id]
	card := e.srv.posts[id]
	var line string
	if cs, ok := o.Spec["commands"].([]string); ok && len(cs) > 0 {
		line = cs[0]
	}
	rec := e.press(card, pressOpts{user: user, requester: "pbot", id: o.ID, block: []any{line}})
	if e.inCard {
		e.p.MessageHasBeenUpdated(nil, card, nil)
	} else {
		e.p.MessageHasBeenPosted(nil, rec)
	}
}

func (e *trigEnv) answerStandingCard(id, user string, option int) {
	e.t.Helper()
	card := e.srv.posts[id]
	rec := e.press(card, pressOpts{user: user, kind: "answer", part: "1", option: option, requester: "pbot"})
	if e.inCard {
		e.p.MessageHasBeenUpdated(nil, card, nil)
	} else {
		e.p.MessageHasBeenPosted(nil, rec)
	}
}

func TestStandingCardConfirmGivesTheAgreementOrdersTheWithdrawCardAndItWithdraws(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.siteURL = "https://chat.example.test"
	e.shareConcept("", "")
	digest := e.conceptDigest()
	w := e.orderStandingCard("on")
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	cardID := decode(t, w)["card"].(string)
	o, ok := e.cards.orders[cardID]
	if !ok || o.Kind != "" {
		t.Fatalf("a confirmation card: %+v", o)
	}
	line := standingLine("roll", "on", digest)
	if got := o.Spec["commands"].([]string); len(got) != 1 || got[0] != line {
		t.Fatalf("commands: %v", got)
	}
	if o.Spec["do"] != standingDo("roll", "on") || !strings.Contains(o.Spec["why"].(string), "Read the concept first: https://chat.example.test/plug/ai-playbooks/roll.") {
		t.Fatalf("spec: %v", o.Spec)
	}
	if o.Spec["ttl"] != float64(e.p.cardTTL()) && o.Spec["ttl"] != int64(e.p.cardTTL()) && o.Spec["ttl"] != e.p.cardTTL() {
		t.Fatalf("ttl: %v (want %d)", o.Spec["ttl"], e.p.cardTTL())
	}
	e.pressStandingCard(cardID, "alice")
	st, _ := e.p.store.Standings("roll")
	if len(st) != 1 || st[0].GivenBy != "alice" || st[0].WithdrawnAt != 0 || st[0].TermSecs != 0 || st[0].ID == 0 {
		t.Fatalf("standing: %+v", st)
	}
	if len(e.cards.order) != 2 {
		t.Fatalf("a withdraw card is ordered after the consent: %v", e.cards.order)
	}
	wid := e.cards.order[1]
	wo := e.cards.orders[wid]
	if got := wo.Spec["commands"].([]string); len(got) != 1 || got[0] != standingLine("roll", "off", digest) || wo.Kind != "" {
		t.Fatalf("withdraw card: %+v", wo)
	}
	if wo.Spec["ttl"] != maxCardTTL && wo.Spec["ttl"] != int64(maxCardTTL) {
		t.Fatalf("withdraw card ttl: %v, want %d", wo.Spec["ttl"], maxCardTTL)
	}
	if st[0].WithdrawCard != wid {
		t.Fatalf("the withdraw card is kept on the standing agreement: %q vs %q", st[0].WithdrawCard, wid)
	}
	cards, _ := e.p.store.StandingCards("roll")
	if len(cards) != 1 || cards[0].Card != wid || cards[0].State != "off" {
		t.Fatalf("card rows: %+v", cards)
	}
	if !e.said("standing agreement #") || !e.said("given by @alice") || !e.said("https://chat.example.test/plug/ai-playbooks/permission/") {
		t.Fatalf("the thread says the agreement is given with its page: %v", e.srv.sent)
	}
	// the withdraw card takes the agreement away
	e.pressStandingCard(wid, "carol")
	st, _ = e.p.store.Standings("roll")
	if st[0].WithdrawnAt == 0 || st[0].WithdrawnWhy != "withdrawn on the card of carol" {
		t.Fatalf("withdrawn: %+v", st[0])
	}
	if !e.said("was withdrawn by @carol") {
		t.Fatalf("the thread says it was withdrawn: %v", e.srv.sent)
	}
	if cards, _ := e.p.store.StandingCards("roll"); len(cards) != 0 {
		t.Fatalf("the cards are done: %+v", cards)
	}
	if w := e.orderStandingCard("off"); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "no standing agreement to withdraw") {
		t.Fatalf("no current agreement to withdraw: %d %s", w.Code, w.Body.String())
	}
}

func TestStandingCardAskChoosesTheTermFromTheLadderAndTheWithdrawCardLivesThatLong(t *testing.T) {
	e := newTrigEnv(t)
	e.shareTermConcept("12h")
	digest := e.conceptDigest()
	w := e.orderStandingCard("on")
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	cardID := decode(t, w)["card"].(string)
	o := e.cards.orders[cardID]
	if o.Kind != "ask" || !strings.HasPrefix(o.Q, "ask-") || len(o.Q) > 40 {
		t.Fatalf("an ask card: %+v", o)
	}
	parts := o.Spec["parts"].([]any)
	part := parts[0].(map[string]any)
	labels := anyStrings(part["options"])
	want := []string{"30m", "1h", "2h", "4h", "8h", "12h"}
	if strings.Join(labels, ",") != strings.Join(want, ",") || part["rec"] != len(want) {
		t.Fatalf("options %v rec %v", labels, part["rec"])
	}
	if !strings.Contains(o.Spec["context"].(string), standingLine("roll", "on", digest)) {
		t.Fatalf("context: %v", o.Spec["context"])
	}
	e.answerStandingCard(cardID, "alice", 3) // 2h
	st, _ := e.p.store.Standings("roll")
	if len(st) != 1 || st[0].TermSecs != 7200 || st[0].GivenBy != "alice" {
		t.Fatalf("standing: %+v", st)
	}
	wo := e.cards.orders[e.cards.order[len(e.cards.order)-1]]
	if wo.Spec["ttl"] != 7200 && wo.Spec["ttl"] != int64(7200) {
		t.Fatalf("the withdraw card lives as long as the term: %v", wo.Spec["ttl"])
	}
}

func TestStandingCardAskRefusesATermThatTheCardChanged(t *testing.T) {
	e := newTrigEnv(t)
	e.shareTermConcept("12h")
	w := e.orderStandingCard("on")
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	cardID := decode(t, w)["card"].(string)
	card := e.srv.posts[cardID]
	spec, _ := card.GetProp("aimost_ask").(map[string]any)
	spec["parts"].([]any)[0].(map[string]any)["options"] = []any{"1y", "12h"}
	for _, who := range []string{"mallory", "carol"} {
		e.answerStandingCard(cardID, who, 2)
	}
	if st, _ := e.p.store.Standings("roll"); len(st) != 0 {
		t.Fatalf("nothing given from a changed card or by a stranger: %+v", st)
	}
}

func TestStandingCardAskRefusesAChangedNumberOfOptions(t *testing.T) {
	e := newTrigEnv(t)
	e.shareTermConcept("12h")
	w := e.orderStandingCard("on")
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	cardID := decode(t, w)["card"].(string)
	card := e.srv.posts[cardID]
	spec, _ := card.GetProp("aimost_ask").(map[string]any)
	spec["parts"].([]any)[0].(map[string]any)["options"] = []any{"30m", "1h"}
	e.answerStandingCard(cardID, "carol", 2)
	if st, _ := e.p.store.Standings("roll"); len(st) != 0 {
		t.Fatalf("a card with fewer options than the ladder gave an agreement: %+v", st)
	}
}

func TestStandingCardAskRefusesAnAskCardOfAnotherConceptOrDigest(t *testing.T) {
	e := newTrigEnv(t)
	e.shareTermConcept("12h")
	w := e.orderStandingCard("on")
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	cardID := decode(t, w)["card"].(string)
	card := e.srv.posts[cardID]
	spec, _ := card.GetProp("aimost_ask").(map[string]any)
	spec["context"] = "a question about another playbook or digest"
	e.answerStandingCard(cardID, "carol", 2)
	if st, _ := e.p.store.Standings("roll"); len(st) != 0 {
		t.Fatalf("an ask card of another context gave an agreement: %+v", st)
	}
}

func TestStandingTheOldRouteRefusesAConceptWithATerm(t *testing.T) {
	e := newTrigEnv(t)
	e.shareTermConcept("12h")
	w := e.standingRecord("alice", "on", "yes", e.conceptDigest(), "bot-alice")
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "this concept has term:") {
		t.Fatalf("old route with term: %d %s", w.Code, w.Body.String())
	}
}

func TestStandingATermEndsByItselfAndTheAgreementIsGivenAgainOnANewCard(t *testing.T) {
	e := newTrigEnv(t)
	base := time.Unix(1800000000, 0).UTC()
	e.p.clock = func() time.Time { return base }
	t.Cleanup(func() { e.p.clock = nil })
	e.shareTermConcept("2h")
	w := e.orderStandingCard("on")
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	cardID := decode(t, w)["card"].(string)
	e.answerStandingCard(cardID, "alice", 3) // the whole term, 2h
	st, _ := e.p.store.Standings("roll")
	if len(st) != 1 || st[0].TermSecs != 7200 || st[0].Until != base.Unix()+7200 || st[0].Term != "2h" {
		t.Fatalf("standing: %+v", st)
	}
	v := decode(t, e.do("GET", "/api/v1/playbooks/roll/standing", "bob", nil))
	if v["status"] != "active" || v["term"] != "2h" || v["until"] != float64(base.Unix()+7200) || v["term_secs"] != float64(7200) {
		t.Fatalf("view: %v", v)
	}
	hist, _ := v["history"].([]any)
	if len(hist) != 1 || hist[0].(map[string]any)["state"] != "active" || hist[0].(map[string]any)["id"] == nil {
		t.Fatalf("history: %v", v["history"])
	}
	// after the term ends the agreement is expired: no request passes it
	base = base.Add(2*time.Hour + time.Second)
	v = decode(t, e.do("GET", "/api/v1/playbooks/roll/standing", "bob", nil))
	if v["status"] != "expired" {
		t.Fatalf("status after the term: %v", v)
	}
	if w := e.request("bot-alice", okValues); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "no current standing agreement") {
		t.Fatalf("an expired agreement does not allow a request: %d %s", w.Code, w.Body.String())
	}
	// the withdraw card of the expired agreement changes nothing
	wid := e.cards.order[len(e.cards.order)-1]
	e.pressStandingCard(wid, "carol")
	if !e.said("is not active") {
		t.Fatalf("nothing changed was said: %v", e.srv.sent)
	}
	// a fresh card gives it again
	w = e.orderStandingCard("on")
	if w.Code != http.StatusCreated {
		t.Fatalf("order again: %d %s", w.Code, w.Body.String())
	}
	cardID = decode(t, w)["card"].(string)
	e.answerStandingCard(cardID, "alice", 1) // 30m
	st, _ = e.p.store.Standings("roll")
	if len(st) != 2 || st[0].WithdrawnWhy != "term ended" || st[1].TermSecs != 1800 {
		t.Fatalf("standing rows: %+v", st)
	}
	if w := e.request("bot-alice", okValues); w.Code != http.StatusCreated {
		t.Fatalf("given again: %d %s", w.Code, w.Body.String())
	}
}

func TestStandingCardRouteNeedsABotThatMayPublishAndAThread(t *testing.T) {
	e := newTrigEnv(t)
	e.shareConcept("", "")
	for name, w := range map[string]*httptest.ResponseRecorder{
		"a person asks":     e.do("POST", "/api/v1/playbooks/roll/standing/card", "alice", map[string]any{"state": "on", "thread": starterThread}),
		"an unknown thread": e.do("POST", "/api/v1/playbooks/roll/standing/card", "bot-alice", map[string]any{"state": "on", "thread": "nosuch"}),
		"a wrong state":     e.do("POST", "/api/v1/playbooks/roll/standing/card", "bot-alice", map[string]any{"state": "maybe", "thread": starterThread}),
	} {
		if w.Code < 400 {
			t.Errorf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}
	w := e.orderStandingCard("on")
	if w.Code != http.StatusCreated {
		t.Fatal(w.Body.String())
	}
	e.pressStandingCard(decode(t, w)["card"].(string), "alice")
	if w := e.orderStandingCard("on"); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "already") {
		t.Fatalf("twice: %d %s", w.Code, w.Body.String())
	}
	// the ask card's spec is JSON-serialisable as ai-most reads it
	o := e.cards.orders[e.cards.order[0]]
	if _, err := json.Marshal(o.Spec); err != nil {
		t.Fatal(err)
	}
}

func TestStandingExpiredMidRunStandsAndAnewStandingLetsItGo(t *testing.T) {
	e := newTrigEnv(t)
	base := time.Unix(1800000000, 0).UTC()
	e.p.clock = func() time.Time { return base }
	t.Cleanup(func() { e.p.clock = nil })
	e.shareTermConcept("2h", "Go: none")
	w := e.orderStandingCard("on")
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	e.answerStandingCard(decode(t, w)["card"].(string), "alice", 3)
	id := e.requested("bot-alice", okValues)
	if r := e.run(id); r.Phase != PhaseRunning {
		t.Fatalf("the concept run starts at once: %+v", r)
	}
	base = base.Add(2*time.Hour + time.Second)
	w = e.do("POST", "/api/v1/runs/"+id+"/marks", "bot-alice", map[string]any{"ev": "start", "step": "0100-roll", "sid": "s1"})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "agreement-ended") || !strings.Contains(w.Body.String(), "has expired (term 2h)") {
		t.Fatalf("an expired standing agreement refuses the mark: %d %s", w.Code, w.Body.String())
	}
	w = e.orderStandingCard("on")
	if w.Code != http.StatusCreated {
		t.Fatalf("order again: %d %s", w.Code, w.Body.String())
	}
	e.answerStandingCard(decode(t, w)["card"].(string), "alice", 1)
	w = e.do("POST", "/api/v1/runs/"+id+"/marks", "bot-alice", map[string]any{"ev": "start", "step": "0100-roll", "sid": "s1"})
	if w.Code != http.StatusOK {
		t.Fatalf("a standing agreement given again lets the mark go: %d %s", w.Code, w.Body.String())
	}
}

func TestStandingRunRemembersTheStandingAgreementAndThePermissionPageShowsItsRuns(t *testing.T) {
	e := newTrigEnv(t)
	base := time.Unix(1800000000, 0).UTC()
	e.p.clock = func() time.Time { return base }
	t.Cleanup(func() { e.p.clock = nil })
	e.srv.siteURL = "https://chat.example.test"
	e.shareTermConcept("2h", "Go: none")
	w := e.orderStandingCard("on")
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	e.answerStandingCard(decode(t, w)["card"].(string), "alice", 3)
	st, _ := e.p.store.Standings("roll")
	if len(st) != 1 || st[0].ID == 0 {
		t.Fatalf("standing: %+v", st)
	}
	sid := st[0].ID
	w = e.request("bot-alice", okValues)
	if w.Code != http.StatusCreated {
		t.Fatalf("request: %d %s", w.Code, w.Body.String())
	}
	id := decode(t, w)["run"].(string)
	if r := e.run(id); r.StandingID != sid {
		t.Fatalf("the run remembers its standing agreement: %+v", r)
	}
	evs, _ := e.p.store.RunEvents(id)
	until := time.Unix(base.Unix()+7200, 0).UTC().Format("2006-01-02 15:04 UTC")
	wantWhy := fmt.Sprintf("no go card (autorun go: none): the standing agreement #%d given by @alice (term 2h, until %s)", sid, until)
	found := false
	for _, ev := range evs {
		if ev.Ev == "go-pressed" {
			found = true
			if ev.Why != wantWhy {
				t.Fatalf("go-pressed why: %q, want %q", ev.Why, wantWhy)
			}
		}
	}
	if !found {
		t.Fatalf("a go-pressed line for the go:none run: %v", evs)
	}
	v := decode(t, e.do("GET", "/api/v1/runs/"+id, "bob", nil))
	if v["standing_id"] != float64(sid) {
		t.Fatalf("the run page names the standing agreement: %v", v)
	}
	pv := decode(t, e.do("GET", fmt.Sprintf("/api/v1/permissions/%d", sid), "bob", nil))
	runs, _ := pv["runs"].([]any)
	if pv["id"] != float64(sid) || pv["playbook"] != "roll" || pv["given_by"] != "alice" || pv["term"] != "2h" ||
		pv["term_secs"] != float64(7200) || pv["until"] != float64(base.Unix()+7200) || pv["state"] != "active" ||
		len(runs) != 1 || runs[0].(map[string]any)["id"] != id || !strings.Contains(pv["playbook_link"].(string), "/plug/ai-playbooks/roll") {
		t.Fatalf("the permission page: %v", pv)
	}
	if w := e.do("GET", "/api/v1/permissions/999999", "bob", nil); w.Code != http.StatusNotFound {
		t.Fatalf("unknown permission: %d", w.Code)
	}
	if w := e.do("GET", "/api/v1/permissions/abc", "bob", nil); w.Code != http.StatusBadRequest {
		t.Fatalf("bad permission id: %d", w.Code)
	}
	base = base.Add(2*time.Hour + time.Second)
	pv = decode(t, e.do("GET", fmt.Sprintf("/api/v1/permissions/%d", sid), "bob", nil))
	if pv["state"] != "expired" {
		t.Fatalf("once the term is over: %v", pv["state"])
	}
}
