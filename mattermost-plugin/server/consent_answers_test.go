package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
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
