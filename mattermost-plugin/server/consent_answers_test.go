package main

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// D77: the maintainer's answers to consent-unify, as behaviour. An edit withdraws a grant for good, a standing agreement is
// withdrawn by any confirmer, and the old route of a standing agreement is gone.

func TestGrantIsWithdrawnForGoodByAnEditOfAPlaybookOfItsSet(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	oldConcept := fmt.Sprintf(rollConcept, "tags: incident", "")
	e.shareGrantRaw("roll", oldConcept, "HOST=host-a\nTAG=v1\n")
	e.shareGrantRaw("deploy", oldConcept, "HOST=host-a\nTAG=v1\n")
	w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "12h", "thread": starterThread})
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	e.answerGrantCard(decode(t, w)["card"].(string), "alice", 6)
	gs, _ := e.p.store.Grants("alice-builder")
	if len(gs) != 1 || gs[0].WithdrawnAt != 0 || len(gs[0].Items) != 2 {
		t.Fatalf("the grant: %+v", gs)
	}
	wid := e.cards.order[1]
	e.cards.closed = nil

	// an edit that is not a change of the concept (the values file) keeps the grant
	e.shareGrantRaw("roll", oldConcept, "HOST=host-b\nTAG=v9\n")
	if gs, _ = e.p.store.Grants("alice-builder"); gs[0].WithdrawnAt != 0 {
		t.Fatalf("a change of the defaults withdrew the grant: %+v", gs[0])
	}

	// an edit of the concept of one playbook of the set withdraws the whole grant
	e.shareGrantRaw("roll", oldConcept+"\nA note.\n", "HOST=host-a\nTAG=v1\n")
	gs, _ = e.p.store.Grants("alice-builder")
	if gs[0].WithdrawnAt == 0 || gs[0].WithdrawnWhy != "withdrawn by an edit of roll" {
		t.Fatalf("the grant stands after an edit: %+v", gs[0])
	}
	if len(e.cards.closed) != 1 || e.cards.closed[0] != wid {
		t.Fatalf("the withdraw card is closed: %v", e.cards.closed)
	}
	if cards, _ := e.p.store.GrantCards("alice-builder", "tag", "incident"); len(cards) != 0 {
		t.Fatalf("the cards of the grant are done: %+v", cards)
	}
	if !e.said("was withdrawn: playbook roll was edited") {
		t.Fatalf("the thread of the grant says why: %v", e.srv.sent)
	}

	// a revert to the old text does not give it back, and the other playbook is not covered either
	e.shareGrantRaw("roll", oldConcept, "HOST=host-a\nTAG=v1\n")
	for _, name := range []string{"roll", "deploy"} {
		e.name = name
		if w := e.request("bot-alice", okValues); w.Code != http.StatusConflict {
			t.Fatalf("%s after the revert: %d %s", name, w.Code, w.Body.String())
		}
	}
}

func TestStandingIsWithdrawnByAnyConfirmerNotOnlyAnApprover(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	e.shareConceptText(strings.Replace(fmt.Sprintf(rollConcept, "", ""), "Approvers: alice, carol", "Approvers: alice", 1), "HOST=host-a\nTAG=v1\n")
	w := e.orderStandingCard("on")
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	if to := strings.Join(e.cards.orders[decode(t, w)["card"].(string)].To, ","); to != "alice" {
		t.Fatalf("the giving card goes to the approvers who confirm: %q", to)
	}
	e.pressStandingCard(decode(t, w)["card"].(string), "alice")
	wid := e.cards.order[1]
	if to := strings.Join(e.cards.orders[wid].To, ","); to != "alice,carol" {
		t.Fatalf("the withdraw card goes to every confirmer: %q", to)
	}
	e.answerStandingCard(wid, "mallory", 2) // not a confirmer
	if st, _ := e.p.store.Standings("roll"); st[0].WithdrawnAt != 0 {
		t.Fatalf("a stranger withdrew it: %+v", st[0])
	}
	e.answerStandingCard(wid, "carol", 2) // a confirmer who is not an approver
	if st, _ := e.p.store.Standings("roll"); st[0].WithdrawnAt == 0 || st[0].WithdrawnWhy != "withdrawn on the card of carol" {
		t.Fatalf("a confirmer did not withdraw it: %+v", st[0])
	}
}

func TestTheOldStandingRouteIsGone(t *testing.T) {
	e := newTrigEnv(t)
	e.shareConcept("", "")
	w := e.do("POST", "/api/v1/playbooks/roll/standing", "bot-alice", map[string]any{"record": "x", "state": "on"})
	if w.Code != http.StatusNotFound && w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if st, _ := e.p.store.Standings("roll"); len(st) != 0 {
		t.Fatalf("%+v", st)
	}
}

// grantEnv is an environment with a clock that tests move, a confirmer pair and the playbook `roll` tagged incident.
func grantEnv(t *testing.T) (*trigEnv, *time.Time, string) {
	t.Helper()
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	base := time.Unix(1800000000, 0).UTC()
	e.p.clock = func() time.Time { return base }
	t.Cleanup(func() { e.p.clock = nil })
	concept := fmt.Sprintf(rollConcept, "tags: incident", "")
	e.shareGrantRaw("roll", concept, "HOST=host-a\nTAG=v1\n")
	return e, &base, concept
}

func (e *trigEnv) giveGrant(sender, role, kind, value string) {
	e.t.Helper()
	w := e.do("POST", "/api/v1/grants/card", sender, map[string]any{"state": "on", "role": role, "kind": kind, "value": value, "term": "12h", "thread": starterThread})
	if w.Code != http.StatusCreated {
		e.t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	e.answerGrantCard(decode(e.t, w)["card"].(string), "alice", 6)
}

// addGrantStore runs a function just before the grant is stored: an edit that lands between the check of the set and the write.
type addGrantStore struct {
	Store
	before func()
}

func (s *addGrantStore) AddGrant(g *Grant) error {
	if s.before != nil {
		f := s.before
		s.before = nil
		f()
	}
	return s.Store.AddGrant(g)
}

func TestGrantGivenOnAStaleSnapshotIsWithdrawnAtOnce(t *testing.T) {
	e, _, concept := grantEnv(t)
	w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "12h", "thread": starterThread})
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	e.p.store = &addGrantStore{Store: e.p.store, before: func() { // the edit comes after the check of the set, before the write
		e.shareGrantRaw("roll", concept+"\nA note.\n", "HOST=host-a\nTAG=v1\n")
	}}
	e.answerGrantCard(decode(t, w)["card"].(string), "alice", 6)
	gs, _ := e.p.store.Grants("alice-builder")
	if len(gs) != 1 || gs[0].WithdrawnAt == 0 || gs[0].WithdrawnWhy != "withdrawn by an edit of roll" {
		t.Fatalf("a grant of a stale snapshot stands: %+v", gs)
	}
	if !e.said("was withdrawn: playbook roll was edited") {
		t.Fatalf("the thread says why: %v", e.srv.sent)
	}
	if len(e.cards.order) != 1 {
		t.Fatalf("no withdraw card is drawn for a grant that is gone: %v", e.cards.order)
	}
}

func TestGrantThatAnEagerWithdrawMissedIsWithdrawnAtTheFirstReadAndARevertDoesNotReviveIt(t *testing.T) {
	e, base, concept := grantEnv(t)
	d1 := e.conceptDigestOf("roll")
	*base = base.Add(10 * time.Second)
	e.shareGrantRaw("roll", concept+"\nA note.\n", "HOST=host-a\nTAG=v1\n") // version 2, an edit
	*base = base.Add(10 * time.Second)
	e.shareGrantRaw("roll", concept, "HOST=host-a\nTAG=v1\n") // version 3, a revert
	if got := e.conceptDigestOf("roll"); got != d1 {
		t.Fatalf("the revert has the old digest: %s %s", got, d1)
	}
	// a grant that was given on version 1 (before the edit) and was never withdrawn: no eager step ran for it
	g := &Grant{Role: "alice-builder", Kind: "tag", Value: "incident", GivenBy: "alice", GivenAt: base.Unix() - 15, Record: "old-rec", Card: "old-card", TermSecs: 43200,
		Items: []GrantItem{{Playbook: "roll", Digest: d1, Title: "roll a release"}}}
	if err := e.p.store.AddGrant(g); err != nil {
		t.Fatal(err)
	}
	if w := e.request("bot-alice", okValues); w.Code != http.StatusConflict {
		t.Fatalf("the latest version has the old digest, but an edit stood between: %d %s", w.Code, w.Body.String())
	}
	gs, _ := e.p.store.Grants("alice-builder") // the raw store: the first read kept the withdrawal
	if gs[0].WithdrawnAt == 0 || gs[0].WithdrawnWhy != "withdrawn by an edit of roll" {
		t.Fatalf("the first read did not keep the withdrawal: %+v", gs[0])
	}
	list := grantListOf(t, e.do("GET", "/api/v1/grants?role=alice-builder", "bob", nil))
	if len(list) != 1 || list[0]["state"] != "withdrawn" {
		t.Fatalf("the list: %v", list)
	}
}

func (e *trigEnv) conceptDigestOf(name string) string {
	e.t.Helper()
	old := e.name
	e.name = name
	defer func() { e.name = old }()
	return e.conceptDigest()
}

func TestOneEditWithdrawsTheGrantsOfSeveralRoles(t *testing.T) {
	e, _, concept := grantEnv(t)
	setSourcePath(e, "roll", "playbooks/roll")
	e.giveGrant("bot-alice", "alice-builder", "folder", "playbooks/*")
	e.giveGrant("bot-alice2", "alice-ops", "folder", "playbooks/*")
	if a, _ := e.p.store.Grants(""); len(a) != 2 || a[0].WithdrawnAt != 0 || a[1].WithdrawnAt != 0 {
		t.Fatalf("two grants: %+v", a)
	}
	e.shareGrantRaw("roll", concept+"\nA note.\n", "HOST=host-a\nTAG=v1\n")
	for _, g := range mustGrants(t, e) {
		if g.WithdrawnAt == 0 || g.WithdrawnWhy != "withdrawn by an edit of roll" {
			t.Fatalf("a grant survived the edit: %+v", g)
		}
	}
}

func mustGrants(t *testing.T, e *trigEnv) []Grant {
	t.Helper()
	gs, err := e.p.store.Grants("")
	if err != nil {
		t.Fatal(err)
	}
	return gs
}

func TestGrantWithdrawnByAnEditTellsItsThreadEvenWithoutCardRows(t *testing.T) {
	e, _, concept := grantEnv(t)
	e.giveGrant("bot-alice", "alice-builder", "tag", "incident")
	cards, _ := e.p.store.GrantCards("alice-builder", "tag", "incident")
	for _, c := range cards {
		_ = e.p.store.DeleteGrantCard(c.Card) // the withdraw card was never drawn or its row was lost
	}
	gg, _ := e.p.store.Grants("")
	e.srv.posts[gg[0].Card].ChannelId = starterChannel // the fake edge draws its cards with no channel
	e.shareGrantRaw("roll", concept+"\nA note.\n", "HOST=host-a\nTAG=v1\n")
	if !e.said("was withdrawn: playbook roll was edited") {
		t.Fatalf("the thread of the grant is not told: %v", e.srv.sent)
	}
}

func TestAGitVersionThatEditsAConceptWithdrawsTheGrantOfItsSet(t *testing.T) {
	g := newGitEnv(t)
	g.mustPush(g.commit(sh(1), oneBackend("roll the release"), ""))
	vi, err := g.p.verInfo(g.versions("backend")[0])
	if err != nil {
		t.Fatal(err)
	}
	gr := &Grant{Role: "alice-builder", Kind: "names", Value: "backend", GivenBy: "alice", GivenAt: g.p.now().Unix(), Record: "r1", Card: "c1", TermSecs: 3600,
		Items: []GrantItem{{Playbook: "backend", Digest: vi.conceptDigest + "-before", Title: "t"}}}
	if err := g.p.store.AddGrant(gr); err != nil {
		t.Fatal(err)
	}
	g.mustPush(g.commit(sh(2), oneBackend("roll twice"), sh(1)))
	gs, _ := g.p.store.Grants("alice-builder")
	if len(gs) != 1 || gs[0].WithdrawnAt == 0 || gs[0].WithdrawnWhy != "withdrawn by an edit of backend" {
		t.Fatalf("a version read from git left the grant standing: %+v", gs)
	}
}

// The press of a standing card is read by the one reader of every card (presscard_test.go keeps the tampered presses: another
// version, the answer no, a bot, a stranger, a replay, a card of another post); this is the rule that is the maintainer's.
func TestStandingGivingCardIsPressedByAnApproverWhoConfirmsNotByAnyConfirmer(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	e.shareConceptText(strings.Replace(fmt.Sprintf(rollConcept, "", ""), "Approvers: alice, carol", "Approvers: alice", 1), "HOST=host-a\nTAG=v1\n")
	w := e.orderStandingCard("on")
	card := decode(t, w)["card"].(string)
	e.pressStandingCard(card, "carol") // a confirmer who does not approve
	if st, _ := e.p.store.Standings("roll"); len(st) != 0 {
		t.Fatalf("a confirmer who is not an approver gave the agreement: %+v", st)
	}
	if !e.said("carol may not confirm this card") {
		t.Fatalf("the stranger is answered: %v", e.srv.sent)
	}
	e.pressStandingCard(card, "alice")
	if st, _ := e.p.store.Standings("roll"); len(st) != 1 || st[0].GivenBy != "alice" {
		t.Fatalf("the approver gave it: %+v", st)
	}
}

// holdWithdraw makes the store refuse to withdraw a grant while `hold` is set: an eager step that failed.
type holdWithdraw struct {
	Store
	hold bool
}

func (s *holdWithdraw) WithdrawGrant(id, at int64, why string) (int, error) {
	if s.hold {
		return 0, errors.New("the store is down")
	}
	return s.Store.WithdrawGrant(id, at, why)
}

func TestAMarkUnderAGrantThatAnEditEndedIsRefusedEvenWhenTheEagerWithdrawFailed(t *testing.T) {
	e, _, concept := grantEnv(t)
	concept = strings.Replace(concept, "  limit:  3 per 1d\n", "  limit:  3 per 1d\n  go:     none\n", 1)
	e.shareGrantRaw("roll", concept, "HOST=host-a\nTAG=v1\n")
	e.giveGrant("bot-alice", "alice-builder", "tag", "incident")
	id := e.requested("bot-alice", okValues)
	hold := &holdWithdraw{Store: e.p.store, hold: true}
	e.p.store = hold
	e.shareGrantRaw("roll", concept+"\nA note.\n", "HOST=host-a\nTAG=v1\n")
	if gs, _ := hold.Store.Grants("alice-builder"); gs[0].WithdrawnAt != 0 {
		t.Fatalf("the eager step was meant to fail: %+v", gs[0])
	}
	hold.hold = false
	w := e.do("POST", "/api/v1/runs/"+id+"/marks", "bot-alice", map[string]any{"ev": "start", "step": "0100-roll", "sid": "s1"})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "agreement-ended") {
		t.Fatalf("a grant that an edit ended lets a mark pass: %d %s", w.Code, w.Body.String())
	}
}

func TestThePageOfAGrantThatAnEditEndedSaysWithdrawnEvenWhenTheEagerWithdrawFailed(t *testing.T) {
	e, _, concept := grantEnv(t)
	e.giveGrant("bot-alice", "alice-builder", "tag", "incident")
	gs, _ := e.p.store.Grants("alice-builder")
	hold := &holdWithdraw{Store: e.p.store, hold: true}
	e.p.store = hold
	e.shareGrantRaw("roll", concept+"\nA note.\n", "HOST=host-a\nTAG=v1\n")
	hold.hold = false
	gv := decode(t, e.do("GET", fmt.Sprintf("/api/v1/grants/%d", gs[0].ID), "bob", nil))
	if gv["state"] != "withdrawn" || gv["withdrawn_why"] != "withdrawn by an edit of roll" {
		t.Fatalf("the page of the grant: %v", gv)
	}
}
