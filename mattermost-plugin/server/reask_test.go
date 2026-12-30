package main

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

// D88: a new version that ends an active standing agreement asks for the new one at once, in one post in the thread where the
// withdrawal is told; a second edit while that card is open closes it and asks for the newest version; one card per playbook; the
// refusal says why there is no card and what to run; one reminder after min(two hours, half the card's life).

// givenAgreed gives the standing agreement of roll (by the concept's `by:`) and leaves the thread of the consent card readable.
func (e *trigEnv) givenAgreed(concept string) string {
	e.t.Helper()
	e.shareConcept(concept, "")
	w := e.orderStandingCard("on")
	if w.Code != http.StatusCreated {
		e.t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	card := decode(e.t, w)["card"].(string)
	e.ownThreadOf(card, starterThread)
	e.pressStandingCard(card, "alice")
	if st, _ := e.p.store.Standings("roll"); len(st) == 0 || st[len(st)-1].WithdrawnAt != 0 {
		e.t.Fatalf("the agreement is not given: %+v", st)
	}
	return card
}

// standingCardRow returns the open card row of the playbook for a digest and state, nil when there is none.
func (e *trigEnv) standingCardRow(digest, state string) *StandingCard {
	e.t.Helper()
	cards, _ := e.p.store.StandingCards(e.name)
	for i := range cards {
		if cards[i].Digest == digest && cards[i].State == state {
			return &cards[i]
		}
	}
	return nil
}

func hasString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func TestAnEditThatEndsAnActiveStandingOrdersTheNewCardAtOnceInOnePostWithTheDiffLink(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.siteURL = "https://chat.example.test"
	c1 := e.givenAgreed("")
	if st, _ := e.p.store.Standings("roll"); len(st) != 1 || st[0].WithdrawnAt != 0 {
		t.Fatalf("standing before the edit: %+v", st)
	}
	before := len(e.srv.sent)
	e.shareConcept("tags: changed", "")
	d2 := e.conceptDigest()
	if len(e.srv.sent) != before+1 {
		t.Fatalf("one post tells the withdrawal and the new card: %d posts", len(e.srv.sent)-before)
	}
	if len(e.cards.order) != 2 {
		t.Fatalf("the new card is ordered at once: %v", e.cards.order)
	}
	c2 := e.cards.order[1]
	post := e.srv.sent[len(e.srv.sent)-1]
	if post.RootId != starterThread || post.ChannelId != starterChannel {
		t.Fatalf("the withdrawal is told in the agreement's own thread: root %q channel %q", post.RootId, post.ChannelId)
	}
	for _, want := range []string{"may no longer ask for runs of roll", "The new card", "above", e.p.permalink(c2),
		"https://chat.example.test/plug/ai-playbooks/roll?", "v=2", "from=1", "open=changes"} {
		if !strings.Contains(post.Message, want) {
			t.Fatalf("the withdrawal post lacks %q: %q", want, post.Message)
		}
	}
	if strings.Contains(post.Message, "below") {
		t.Fatalf("the card is above the post now: %q", post.Message)
	}
	if st, _ := e.p.store.Standings("roll"); len(st) != 1 || st[0].WithdrawnAt == 0 || standingCurrent(st, d2, e.p.now().Unix()) != nil {
		t.Fatalf("the old agreement is withdrawn and no new one is given without a press: %+v", st)
	}
	o := e.cards.orders[c2]
	if o.Root != starterThread || o.Channel != starterChannel || o.Kind != "" {
		t.Fatalf("the new card is the consent card of the new version in the same thread: %+v", o)
	}
	if got := o.Spec["commands"].([]string)[0]; got != standingLine("roll", "on", d2) {
		t.Fatalf("the card names the new digest: %q", got)
	}
	if row := e.standingCardRow(d2, "on"); row == nil || row.Card != c2 || row.Thread != starterThread || row.Channel != starterChannel {
		t.Fatalf("the card row of the new version: %+v", row)
	}
	if c1 == c2 {
		t.Fatal("the old consent card is not reused")
	}
	// Decision 7 stands: nothing is agreed until a person presses the new card
	if w := e.request("bot-alice", okValues); w.Code != http.StatusConflict {
		t.Fatalf("a run is refused until the new card is pressed: %d %s", w.Code, w.Body.String())
	}
}

func TestAnEditOrdersNothingWhenTheAgreementIsExpiredOrWithdrawnByHand(t *testing.T) {
	// expired: the term ended by itself; an edit withdraws the row but asks nothing
	e := newTrigEnv(t)
	base := time.Unix(1800000000, 0).UTC()
	e.p.clock = func() time.Time { return base }
	t.Cleanup(func() { e.p.clock = nil })
	e.shareTermConcept("2h")
	w := e.orderStandingCard("on")
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	card := decode(t, w)["card"].(string)
	e.ownThreadOf(card, starterThread)
	e.answerStandingCard(card, "alice", 3) // the whole term, 2h
	base = base.Add(2*time.Hour + time.Second)
	cards, sent := len(e.cards.order), len(e.srv.sent)
	e.shareConcept("tags: changed", "")
	if len(e.cards.order) != cards || len(e.srv.sent) != sent {
		t.Fatalf("an expired agreement orders nothing and tells nothing: %d cards, %d posts", len(e.cards.order)-cards, len(e.srv.sent)-sent)
	}
	if e.standingCardRow(e.conceptDigest(), "on") != nil {
		t.Fatal("no card row of the new version")
	}
	// withdrawn by hand: the withdraw card was pressed; an edit asks nothing
	e2 := newTrigEnv(t)
	e2.givenAgreed("")
	w = e2.orderStandingCard("off")
	if w.Code != http.StatusCreated {
		t.Fatalf("withdraw card: %d %s", w.Code, w.Body.String())
	}
	e2.ownThreadOf(decode(t, w)["card"].(string), starterThread)
	e2.answerStandingCard(decode(t, w)["card"].(string), "carol", 2)
	cards, sent = len(e2.cards.order), len(e2.srv.sent)
	e2.shareConcept("tags: changed", "")
	if len(e2.cards.order) != cards || len(e2.srv.sent) != sent {
		t.Fatalf("a hand-withdrawn agreement orders nothing: %d cards, %d posts", len(e2.cards.order)-cards, len(e2.srv.sent)-sent)
	}
}

func TestASecondEditWhileTheReaskCardIsOpenClosesItAndOrdersTheNewestVersion(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.siteURL = "https://chat.example.test"
	e.shareConcept("", "")
	w := e.orderStandingCard("on")
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	e.ownThreadOf(decode(t, w)["card"].(string), starterThread)
	e.pressStandingCard(decode(t, w)["card"].(string), "alice")
	e.shareConcept("tags: two", "")
	if len(e.cards.order) != 2 {
		t.Fatalf("the re-ask card of version 2: %v", e.cards.order)
	}
	old := e.cards.order[1]
	d2 := e.conceptDigest()
	sent2 := len(e.srv.sent)
	e.shareConcept("tags: three", "")
	d3 := e.conceptDigest()
	if d3 == d2 {
		t.Fatal("the third version has another digest")
	}
	if !hasString(e.cards.closed, old) {
		t.Fatalf("the second edit closes the open re-ask card: %v", e.cards.closed)
	}
	if e.standingCardRow(d2, "on") != nil {
		t.Fatal("the old re-ask card row is gone")
	}
	if len(e.cards.order) != 3 {
		t.Fatalf("the newest version gets its card: %v", e.cards.order)
	}
	newest := e.cards.order[2]
	o := e.cards.orders[newest]
	if got := o.Spec["commands"].([]string)[0]; got != standingLine("roll", "on", d3) {
		t.Fatalf("the newest card names the newest digest: %q", got)
	}
	if row := e.standingCardRow(d3, "on"); row == nil || row.Card != newest {
		t.Fatalf("the row of the newest card: %+v", row)
	}
	if len(e.srv.sent) != sent2+1 {
		t.Fatalf("the second edit says it in one post: %d", len(e.srv.sent)-sent2)
	}
	last := e.srv.sent[len(e.srv.sent)-1]
	if !strings.Contains(last.Message, "new card") || !strings.Contains(last.Message, "above") || !strings.Contains(last.Message, e.p.permalink(newest)) ||
		!strings.Contains(last.Message, "from=2") || !strings.Contains(last.Message, "v=3") || strings.Contains(last.Message, "below") {
		t.Fatalf("the second edit names the new card above with its link and the diff from the previous version: %q", last.Message)
	}
	// a second edit whose card cannot be ordered closes the old card and says why in one post, with no new card
	e4 := newTrigEnv(t)
	e4.srv.siteURL = "https://chat.example.test"
	e4.givenAgreed("")
	e4.shareConcept("tags: two", "")
	closedCard := e4.cards.order[len(e4.cards.order)-1]
	e4.srv.settings["Confirmers"] = "mallory"
	cardsBefore4, sentBefore4 := len(e4.cards.order), len(e4.srv.sent)
	e4.shareConcept("tags: three", "")
	if !hasString(e4.cards.closed, closedCard) {
		t.Fatalf("the second edit closes the old card: %v", e4.cards.closed)
	}
	if len(e4.cards.order) != cardsBefore4 || len(e4.srv.sent) != sentBefore4+1 {
		t.Fatalf("no new card and one post: %d cards, %d posts", len(e4.cards.order)-cardsBefore4, len(e4.srv.sent)-sentBefore4)
	}
	msg4 := e4.srv.sent[len(e4.srv.sent)-1].Message
	for _, want := range []string{"nobody can press", "aipb playbook autorun-ask roll"} {
		if !strings.Contains(msg4, want) {
			t.Fatalf("the second-edit refusal lacks %q: %q", want, msg4)
		}
	}
	if e4.standingCardRow(e4.conceptDigest(), "on") != nil {
		t.Fatal("no card row of the newest version after a refused order")
	}
	// an edit to a digest that still has an active agreement orders nothing
	e2 := newTrigEnv(t)
	e2.givenAgreed("")
	d1 := e2.conceptDigest()
	beforeCards, beforeSent := len(e2.cards.order), len(e2.srv.sent)
	e2.shareConceptText(fmt.Sprintf(rollConcept, "", ""), "HOST=host-b\nTAG=v1\n")
	if e2.conceptDigest() != d1 {
		t.Fatal("a change of the default values keeps the concept digest")
	}
	if len(e2.cards.order) != beforeCards || len(e2.srv.sent) != beforeSent {
		t.Fatalf("an edit to a digest that is agreed orders nothing: %d cards, %d posts", len(e2.cards.order)-beforeCards, len(e2.srv.sent)-beforeSent)
	}
	// an edit back to a digest whose agreement is active orders nothing either (even while a re-ask card is open)
	e3 := newTrigEnv(t)
	e3.srv.siteURL = "https://chat.example.test"
	e3.givenAgreed("")
	dBack := e3.conceptDigest()
	e3.shareConcept("tags: changed", "")
	if e3.standingCardRow(e3.conceptDigest(), "on") == nil {
		t.Fatal("the re-ask card of version 2 is open")
	}
	if err := e3.p.store.AddStanding(&Standing{Playbook: "roll", Digest: dBack, GivenBy: "alice", GivenAt: e3.p.now().Unix(), Record: "r-back", Card: "c-back"}); err != nil {
		t.Fatal(err)
	}
	cardsBefore3, sentBefore3 := len(e3.cards.order), len(e3.srv.sent)
	e3.shareConcept("", "") // version 3 is the concept of version 1 again: its digest is agreed
	if e3.conceptDigest() != dBack {
		t.Fatal("version 3 is the digest of version 1")
	}
	if len(e3.cards.order) != cardsBefore3 || len(e3.srv.sent) != sentBefore3 {
		t.Fatalf("an edit back to a digest that is agreed orders nothing: %d cards, %d posts", len(e3.cards.order)-cardsBefore3, len(e3.srv.sent)-sentBefore3)
	}
}

func TestAutorunAskOnGetsTheOpenCardBackAndTheCliLinksIt(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.siteURL = "https://chat.example.test"
	e.shareConcept("", "")
	w := e.orderStandingCard("on")
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	first := decode(t, w)
	card := first["card"].(string)
	w = e.orderStandingCard("on")
	if w.Code != http.StatusOK {
		t.Fatalf("an open card of the same digest is got back: %d %s", w.Code, w.Body.String())
	}
	got := decode(t, w)
	if got["existing"] != true || got["card"] != card || got["playbook"] != "roll" || got["state"] != "on" ||
		got["digest"] != e.conceptDigest() || got["link"] != first["link"] {
		t.Fatalf("the same card, same fields and existing: %v (first %v)", got, first)
	}
	for _, k := range []string{"playbook", "state", "card", "link", "digest", "term_secs", "term"} {
		if _, ok := got[k]; !ok {
			t.Fatalf("the answer keeps the field %q: %v", k, got)
		}
	}
	if len(e.cards.order) != 1 {
		t.Fatalf("no second card is ordered: %v", e.cards.order)
	}
	// the same after an edit left a re-ask card open
	e2 := newTrigEnv(t)
	e2.srv.siteURL = "https://chat.example.test"
	e2.givenAgreed("")
	e2.shareConcept("tags: second", "")
	reask := e2.cards.order[len(e2.cards.order)-1]
	w = e2.orderStandingCard("on")
	if w.Code != http.StatusOK || decode(t, w)["card"] != reask || decode(t, w)["existing"] != true {
		t.Fatalf("autorun-ask on gets the open re-ask card back: %d %s", w.Code, w.Body.String())
	}
	if len(e2.cards.order) != 2 {
		t.Fatalf("no second card is ordered after the edit: %v", e2.cards.order)
	}
}

func TestAnEditThatCannotOrderTheCardSaysWhyAndWhatToRunAndStillPublishes(t *testing.T) {
	// nobody can press it: the Confirmers name no approver
	e := newTrigEnv(t)
	e.givenAgreed("")
	e.srv.settings["Confirmers"] = "mallory"
	cards, sent := len(e.cards.order), len(e.srv.sent)
	e.shareConcept("tags: changed", "") // fatal in the helper when the publish fails
	if len(e.cards.order) != cards {
		t.Fatalf("no card is ordered when nobody can press it: %v", e.cards.order)
	}
	if len(e.srv.sent) != sent+1 {
		t.Fatalf("one post says why there is no card: %d", len(e.srv.sent)-sent)
	}
	msg := e.srv.sent[len(e.srv.sent)-1].Message
	for _, want := range []string{"nobody can press", "aipb playbook autorun-ask roll"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("the post lacks %q: %q", want, msg)
		}
	}
	if st, _ := e.p.store.Standings("roll"); st[0].WithdrawnAt == 0 {
		t.Fatal("the old agreement is withdrawn all the same")
	}
	// the block cannot be read: an invalid autorun block
	e2 := newTrigEnv(t)
	e2.givenAgreed("")
	cards, sent = len(e2.cards.order), len(e2.srv.sent)
	badConcept := strings.Replace(fmt.Sprintf(rollConcept, "tags: changed", ""), "  limit:  3 per 1d\n", "  limit:  many\n", 1)
	e2.shareConceptText(badConcept, "HOST=host-a\nTAG=v1\n")
	if len(e2.cards.order) != cards {
		t.Fatalf("no card for an unreadable block: %v", e2.cards.order)
	}
	if len(e2.srv.sent) != sent+1 {
		t.Fatalf("one post says why: %d", len(e2.srv.sent)-sent)
	}
	msg = e2.srv.sent[len(e2.srv.sent)-1].Message
	for _, want := range []string{"block", "cannot be read", "aipb playbook autorun-ask roll"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("the post lacks %q: %q", want, msg)
		}
	}
	// no block any more: the new version is a plain plan
	e3 := newTrigEnv(t)
	e3.givenAgreed("")
	cards, sent = len(e3.cards.order), len(e3.srv.sent)
	e3.sharePlain("tags: changed", "")
	if len(e3.cards.order) != cards {
		t.Fatalf("no card when there is no block any more: %v", e3.cards.order)
	}
	if len(e3.srv.sent) != sent+1 {
		t.Fatalf("one post says why: %d", len(e3.srv.sent)-sent)
	}
	msg = e3.srv.sent[len(e3.srv.sent)-1].Message
	for _, want := range []string{"no autorun", "block", "any more", "aipb playbook autorun-ask roll"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("the post lacks %q: %q", want, msg)
		}
	}
	// a failed draw never fails the publish and is said in one post, not after a false promise
	e4 := newTrigEnv(t)
	e4.givenAgreed("")
	cards, sent = len(e4.cards.order), len(e4.srv.sent)
	e4.cards.fail = errors.New("the edge is down")
	e4.shareConcept("tags: changed", "") // fatal in the helper when the publish fails
	if len(e4.cards.order) != cards {
		t.Fatalf("no card when the edge is down: %v", e4.cards.order)
	}
	if len(e4.srv.sent) != sent+1 {
		t.Fatalf("one post says the draw failed: %d", len(e4.srv.sent)-sent)
	}
	last := e4.srv.sent[len(e4.srv.sent)-1].Message
	for _, want := range []string{"could not be drawn", "the edge is down", "aipb playbook autorun-ask roll"} {
		if !strings.Contains(last, want) {
			t.Fatalf("the post lacks %q: %q", want, last)
		}
	}
	if strings.Contains(last, "above") {
		t.Fatalf("no card was ordered, the post promises none: %q", last)
	}
}

func TestTheReAskCardIsRemindedOnceAfterTwoHoursToApproversRolesAndTheCard(t *testing.T) {
	c := newClkEnv(t)
	c.srv.settings["CardTTLHours"] = "4"
	c.srv.siteURL = "https://chat.example.test"
	c.shareConcept("", "")
	w := c.orderStandingCard("on")
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	c.ownThreadOf(decode(t, w)["card"].(string), starterThread)
	c.pressStandingCard(decode(t, w)["card"].(string), "alice")
	c.shareConcept("tags: changed", "")
	card := c.cards.order[len(c.cards.order)-1]
	before := len(c.srv.sent)
	c.tickAfter(2*time.Hour - time.Minute)
	if len(c.srv.sent) != before {
		t.Fatalf("not yet two hours: %v", c.srv.sent[len(c.srv.sent)-1].Message)
	}
	c.tickAfter(time.Minute)
	if len(c.srv.sent) != before+1 {
		t.Fatalf("one reminder at two hours: %d", len(c.srv.sent)-before)
	}
	post := c.srv.sent[len(c.srv.sent)-1]
	if post.RootId != starterThread || post.ChannelId != starterChannel {
		t.Fatalf("the reminder is in the card's thread: root %q channel %q", post.RootId, post.ChannelId)
	}
	for _, want := range []string{"@alice", "@carol", "@alice-builder", c.p.permalink(card), "standing agreement of roll"} {
		if !strings.Contains(post.Message, want) {
			t.Fatalf("the reminder lacks %q: %q", want, post.Message)
		}
	}
	c.tickAfter(time.Hour)
	c.p.Tick()
	if len(c.srv.sent) != before+1 {
		t.Fatalf("never a second reminder for the same card: %d", len(c.srv.sent)-before)
	}
}

func TestTheReAskReminderIsNotSentForAPressedClosedOrExpiredCard(t *testing.T) {
	// pressed before two hours
	e := newTrigEnv(t)
	base := time.Unix(1800000000, 0).UTC()
	e.p.clock = func() time.Time { return base }
	e.srv.siteURL = "https://chat.example.test"
	e.givenAgreed("")
	e.shareConcept("tags: changed", "")
	card := e.cards.order[len(e.cards.order)-1]
	w := e.orderStandingCard("on")
	if w.Code != http.StatusOK || decode(t, w)["card"] != card {
		t.Fatalf("the open card is got back: %d %s", w.Code, w.Body.String())
	}
	e.pressStandingCard(card, "alice")
	before := len(e.srv.sent)
	base = base.Add(3 * time.Hour)
	e.p.Tick()
	if len(e.srv.sent) != before {
		t.Fatalf("a pressed card is not reminded: %q", e.srv.sent[len(e.srv.sent)-1].Message)
	}
	// closed by a second edit before two hours: the old card is not reminded; the new one is, with its own link
	e2 := newTrigEnv(t)
	base2 := time.Unix(1800000000, 0).UTC()
	e2.p.clock = func() time.Time { return base2 }
	e2.srv.settings["CardTTLHours"] = "4"
	e2.srv.siteURL = "https://chat.example.test"
	e2.givenAgreed("")
	e2.shareConcept("tags: two", "")
	old := e2.cards.order[len(e2.cards.order)-1]
	base2 = base2.Add(time.Hour)
	e2.shareConcept("tags: three", "")
	newest := e2.cards.order[len(e2.cards.order)-1]
	if newest == old {
		t.Fatal("a new card for the newest version")
	}
	before = len(e2.srv.sent)
	base2 = base2.Add(2 * time.Hour)
	e2.p.Tick()
	if len(e2.srv.sent) != before+1 {
		t.Fatalf("the newest card gets its reminder: %d", len(e2.srv.sent)-before)
	}
	msg := e2.srv.sent[len(e2.srv.sent)-1].Message
	if strings.Contains(msg, e2.p.permalink(old)) || !strings.Contains(msg, e2.p.permalink(newest)) {
		t.Fatalf("the reminder links the newest card, not the closed one: %q", msg)
	}
	// the digest is agreed while the card stays open: no reminder
	e4 := newTrigEnv(t)
	base4 := time.Unix(1800000000, 0).UTC()
	e4.p.clock = func() time.Time { return base4 }
	e4.srv.settings["CardTTLHours"] = "4"
	e4.srv.siteURL = "https://chat.example.test"
	e4.givenAgreed("")
	e4.shareConcept("tags: changed", "")
	dNew := e4.conceptDigest()
	if err := e4.p.store.AddStanding(&Standing{Playbook: "roll", Digest: dNew, GivenBy: "alice", GivenAt: base4.Unix(), Record: "r-agreed", Card: "c-agreed"}); err != nil {
		t.Fatal(err)
	}
	before = len(e4.srv.sent)
	base4 = base4.Add(2 * time.Hour)
	e4.p.Tick()
	if len(e4.srv.sent) != before {
		t.Fatalf("a digest that is agreed gets no reminder: %q", e4.srv.sent[len(e4.srv.sent)-1].Message)
	}
	// expired before two hours
	e3 := newTrigEnv(t)
	base3 := time.Unix(1800000000, 0).UTC()
	e3.p.clock = func() time.Time { return base3 }
	e3.srv.settings["CardTTLHours"] = "1"
	e3.srv.siteURL = "https://chat.example.test"
	e3.givenAgreed("")
	e3.shareConcept("tags: changed", "")
	before = len(e3.srv.sent)
	base3 = base3.Add(2 * time.Hour)
	e3.p.Tick()
	if len(e3.srv.sent) != before {
		t.Fatalf("an expired card is not reminded: %q", e3.srv.sent[len(e3.srv.sent)-1].Message)
	}
}

func TestTheReAskReminderSurvivesARestartAndTwoNodesPostOnce(t *testing.T) {
	c := newClkEnv(t)
	c.srv.settings["CardTTLHours"] = "4"
	c.srv.siteURL = "https://chat.example.test"
	c.shareConcept("", "")
	w := c.orderStandingCard("on")
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	c.ownThreadOf(decode(t, w)["card"].(string), starterThread)
	c.pressStandingCard(decode(t, w)["card"].(string), "alice")
	c.shareConcept("tags: changed", "")
	// a second plugin on the same store and chat server (a restart or another node)
	q := newPlugin("postgres")
	q.MattermostPlugin.API = c.p.API
	q.openStore = func() (Store, error) { return c.p.store, nil }
	q.cards = c.cards
	q.clock = c.p.clock
	if err := q.OnActivate(); err != nil {
		t.Fatal(err)
	}
	before := len(c.srv.sent)
	c.advance(2 * time.Hour)
	q.Tick()
	if len(c.srv.sent) != before+1 {
		t.Fatalf("after a restart the reminder is still said: %d", len(c.srv.sent)-before)
	}
	c.p.Tick()
	q.Tick()
	if len(c.srv.sent) != before+1 {
		t.Fatalf("two nodes post once: %d", len(c.srv.sent)-before)
	}
}

func TestTheReAskNotesSpeakRussianToo(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Lang"] = "ru"
	e.srv.siteURL = "https://chat.example.test"
	e.givenAgreed("")
	e.shareConcept("tags: changed", "")
	msg := e.srv.sent[len(e.srv.sent)-1].Message
	for _, want := range []string{"Новая карточка", "выше"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("the Russian withdrawal post lacks %q: %q", want, msg)
		}
	}
	if strings.Contains(msg, "ниже") {
		t.Fatalf("the Russian post says the card is above: %q", msg)
	}
	e2 := newTrigEnv(t)
	e2.srv.settings["Lang"] = "ru"
	e2.srv.siteURL = "https://chat.example.test"
	e2.givenAgreed("")
	e2.srv.settings["Confirmers"] = "mallory"
	e2.shareConcept("tags: changed", "")
	msg = e2.srv.sent[len(e2.srv.sent)-1].Message
	for _, want := range []string{"некому нажать", "aipb playbook autorun-ask roll"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("the Russian no-card post lacks %q: %q", want, msg)
		}
	}
	e3 := newTrigEnv(t)
	base := time.Unix(1800000000, 0).UTC()
	e3.p.clock = func() time.Time { return base }
	e3.srv.settings["CardTTLHours"] = "4"
	e3.srv.settings["Lang"] = "ru"
	e3.srv.siteURL = "https://chat.example.test"
	e3.givenAgreed("")
	e3.shareConcept("tags: changed", "")
	base = base.Add(2 * time.Hour)
	e3.p.Tick()
	msg = e3.srv.sent[len(e3.srv.sent)-1].Message
	for _, want := range []string{"@alice", "@carol", "ждёт нажатия"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("the Russian reminder lacks %q: %q", want, msg)
		}
	}
}

func TestTheReAskCardWithTheDefaultLifeIsRemindedAfterHalfItsLife(t *testing.T) {
	c := newClkEnv(t)
	c.srv.siteURL = "https://chat.example.test" // CardTTLHours unset: the card lives 2h, half of it is 1h
	c.shareConcept("", "")
	w := c.orderStandingCard("on")
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	c.ownThreadOf(decode(t, w)["card"].(string), starterThread)
	c.pressStandingCard(decode(t, w)["card"].(string), "alice")
	c.shareConcept("tags: changed", "")
	card := c.cards.order[len(c.cards.order)-1]
	before := len(c.srv.sent)
	c.tickAfter(time.Hour - time.Minute)
	if len(c.srv.sent) != before {
		t.Fatalf("not yet half the card's life: %q", c.srv.sent[len(c.srv.sent)-1].Message)
	}
	c.tickAfter(time.Minute)
	if len(c.srv.sent) != before+1 {
		t.Fatalf("one reminder at half the card's life: %d", len(c.srv.sent)-before)
	}
	post := c.srv.sent[len(c.srv.sent)-1]
	for _, want := range []string{"@alice", "@carol", c.p.permalink(card)} {
		if !strings.Contains(post.Message, want) {
			t.Fatalf("the reminder lacks %q: %q", want, post.Message)
		}
	}
	c.tickAfter(time.Hour)
	c.p.Tick()
	if len(c.srv.sent) != before+1 {
		t.Fatalf("never a second reminder for the same card: %d", len(c.srv.sent)-before)
	}
}

// slowOrderer delays the edge's draw and records how many drew at once; the underlying fake is called under mu, the mutex
// lockedAPI uses too, so two concurrent requests cannot race in the fake server's maps.
type slowOrderer struct {
	Orderer
	mu      *sync.Mutex
	delay   time.Duration
	entered chan string
	active  int32
	max     int32
}

func (s *slowOrderer) Order(o CardOrder) (string, error) {
	cur := atomic.AddInt32(&s.active, 1)
	for {
		old := atomic.LoadInt32(&s.max)
		if cur <= old || atomic.CompareAndSwapInt32(&s.max, old, cur) {
			break
		}
	}
	if s.entered != nil {
		select {
		case s.entered <- o.ID:
		default:
		}
	}
	time.Sleep(s.delay)
	s.mu.Lock()
	card, err := s.Orderer.Order(o)
	s.mu.Unlock()
	atomic.AddInt32(&s.active, -1)
	return card, err
}

type lockedAPI struct {
	fakeAPI
	mu *sync.Mutex
}

func (a lockedAPI) CreatePost(p *model.Post) (*model.Post, *model.AppError) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.fakeAPI.CreatePost(p)
}

func rollVersionBody(tags string) map[string]any {
	concept := fmt.Sprintf(rollConcept, tags, "")
	values := "HOST=host-a\nTAG=v1\n"
	text, ok := Assemble(concept, values, nil, "roll")
	if !ok {
		panic("the concept does not assemble")
	}
	return map[string]any{"text": text, "structure": "{}",
		"files": []map[string]any{file("concept", "plans/roll/plan.md", concept), file("values", "runs/v.env", values)}}
}

func TestTwoConcurrentPublishesLeaveTheNewestVersionWithItsCardAndItsPost(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.siteURL = "https://chat.example.test"
	e.givenAgreed("")
	mu := &sync.Mutex{}
	e.p.MattermostPlugin.API = lockedAPI{fakeAPI: e.p.API.(fakeAPI), mu: mu}
	entered := make(chan string, 4)
	e.p.cards = &slowOrderer{Orderer: e.cards, mu: mu, delay: 400 * time.Millisecond, entered: entered}
	var wg sync.WaitGroup
	codes := make([]int, 2)
	start := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		w := e.do("POST", "/api/v1/playbooks/roll/versions", "bot-alice", rollVersionBody("tags: two"))
		codes[0] = w.Code
	}()
	close(start)
	select {
	case <-entered: // the draw of version 2 is under way (holding the playbook's lock)
	case <-time.After(3 * time.Second):
		t.Fatal("the first publish never drew its card")
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		w := e.do("POST", "/api/v1/playbooks/roll/versions", "bot-alice", rollVersionBody("tags: three"))
		codes[1] = w.Code
	}()
	wg.Wait()
	if codes[0] != http.StatusCreated || codes[1] != http.StatusCreated {
		t.Fatalf("both publishes created a version: %v", codes)
	}
	vs, _ := e.p.store.Versions("roll")
	if len(vs) != 3 {
		t.Fatalf("versions: %d", len(vs))
	}
	vi, err := e.p.verInfo(vs[len(vs)-1])
	if err != nil {
		t.Fatal(err)
	}
	row := e.standingCardRow(vi.conceptDigest, "on")
	if row == nil {
		t.Fatalf("the newest version %d has no open card", vi.v.N)
	}
	open := 0
	if cards, _ := e.p.store.StandingCards("roll"); true {
		for _, c := range cards {
			if c.State == "on" && e.p.now().Unix() < e.p.standingCardEnds(c) {
				open++
			}
		}
	}
	if open != 1 {
		t.Fatalf("one open consent card per playbook: %d", open)
	}
	link := e.p.permalink(row.Card)
	found := false
	for _, p := range e.srv.sent {
		if strings.Contains(p.Message, link) {
			found = true
		}
	}
	if !found {
		t.Fatalf("no post names the newest card %s (%s): %v", row.Card, link, e.srv.sent)
	}
}

func TestTwoConcurrentStandingCardOpenRequestsOrderOneCard(t *testing.T) {
	e := newTrigEnv(t)
	e.shareConcept("", "")
	mu := &sync.Mutex{}
	e.p.cards = &slowOrderer{Orderer: e.cards, mu: mu, delay: 200 * time.Millisecond}
	codes := make([]int, 2)
	bodies := make([]string, 2)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			w := e.do("POST", "/api/v1/playbooks/roll/standing/card", "bot-alice", map[string]any{"state": "on", "thread": starterThread})
			codes[i], bodies[i] = w.Code, w.Body.String()
		}(i)
	}
	close(start)
	wg.Wait()
	sort.Ints(codes)
	if codes[0] != http.StatusOK || codes[1] != http.StatusCreated {
		t.Fatalf("one card is created and the other got it back: %v %v", codes, bodies)
	}
	if len(e.cards.order) != 1 {
		t.Fatalf("one card ordered: %v", e.cards.order)
	}
	if cards, _ := e.p.store.StandingCards("roll"); len(cards) != 1 {
		t.Fatalf("one card row: %+v", cards)
	}
}

func TestACardWhoseOrderInsertLosesIsClosed(t *testing.T) {
	e := newTrigEnv(t)
	e.shareConcept("", "")
	now := e.p.now().Unix()
	if err := e.p.store.AddOrder(Order{Card: "other-node", Kind: OrderStandingAsk, Target: "roll", By: "ai-playbooks", At: now, ExpiresAt: now + 3600}); err != nil {
		t.Fatal(err)
	}
	w := e.orderStandingCard("on")
	if w.Code != http.StatusConflict {
		t.Fatalf("the order insert loses: %d %s", w.Code, w.Body.String())
	}
	if len(e.cards.order) != 1 {
		t.Fatalf("one card was drawn: %v", e.cards.order)
	}
	if !hasString(e.cards.closed, e.cards.order[0]) {
		t.Fatalf("the drawn card whose order lost is closed: %v", e.cards.closed)
	}
	if cards, _ := e.p.store.StandingCards("roll"); len(cards) != 0 {
		t.Fatalf("no card row is left: %+v", cards)
	}
}

func TestTheGitImportOrdersTheReAskCardAndPostsOneMessage(t *testing.T) {
	g := newGitEnv(t)
	g.srv.siteURL = "https://chat.example.test"
	concept := fmt.Sprintf(rollConcept, "tags: one", "")
	values := "HOST=host-a\nTAG=v1\n"
	tr := baseTree().
		put("ops/rollout/reask/plan.md", concept).
		put("ops/rollout/runs/20261221-0900_reask-roll/values.env", "# concept: ops/rollout/reask/plan.md\n"+values)
	g.mustPush(g.commit(sh(1), tr, ""))
	vs := g.versions("reask-roll")
	if len(vs) != 1 {
		t.Fatalf("the git case playbook: %v %v", g.gitNames(), g.state().Problems)
	}
	vi1, err := g.p.versionInfoOf("reask-roll", 1)
	if err != nil {
		t.Fatal(err)
	}
	g.srv.posts["consent-git"] = &model.Post{Id: "consent-git", ChannelId: starterChannel, RootId: starterThread, UserId: "alice", Message: "the consent card"}
	if err := g.p.store.AddStanding(&Standing{Playbook: "reask-roll", Digest: vi1.conceptDigest, GivenBy: "alice", GivenAt: g.now.Unix(),
		Record: "r-git", Card: "consent-git"}); err != nil {
		t.Fatal(err)
	}
	before := len(g.srv.sent)
	g.mustPush(g.commit(sh(2), tr.put("ops/rollout/reask/plan.md", concept+"\nA note.\n"), sh(1)))
	vs = g.versions("reask-roll")
	if len(vs) != 2 {
		t.Fatalf("versions after the edit: %d", len(vs))
	}
	vi2, err := g.p.versionInfoOf("reask-roll", 2)
	if err != nil {
		t.Fatal(err)
	}
	var card string
	wantLine := standingLine("reask-roll", "on", vi2.conceptDigest)
	for _, c := range g.cards.order {
		if o, ok := g.cards.orders[c]; ok {
			if cs, ok := o.Spec["commands"].([]string); ok && len(cs) == 1 && cs[0] == wantLine {
				card = c
			}
		}
	}
	if card == "" {
		t.Fatalf("the git import orders the consent card of version 2: %v", g.cards.order)
	}
	if row := g.standingCardRowFor("reask-roll", vi2.conceptDigest, "on"); row == nil || row.Card != card {
		t.Fatalf("the card row: %+v", row)
	}
	var inThread []*model.Post
	for _, p := range g.srv.sent[before:] {
		if p.RootId == starterThread && p.ChannelId == starterChannel {
			inThread = append(inThread, p)
		}
	}
	if len(inThread) != 1 {
		t.Fatalf("one re-ask message in the agreement's thread: %d", len(inThread))
	}
	post := inThread[0]
	for _, want := range []string{"may no longer ask for runs of reask-roll", "The new card", "above", g.p.permalink(card), "from=1", "v=2"} {
		if !strings.Contains(post.Message, want) {
			t.Fatalf("the git edit post lacks %q: %q", want, post.Message)
		}
	}
	if e := g.p.store; e == nil {
		t.Fatal("no store")
	}
}

func (e *trigEnv) standingCardRowFor(name, digest, state string) *StandingCard {
	e.t.Helper()
	cards, _ := e.p.store.StandingCards(name)
	for i := range cards {
		if cards[i].Digest == digest && cards[i].State == state {
			return &cards[i]
		}
	}
	return nil
}

func TestAnOlderVersionWithdrawDoesNotDisturbTheNewestCard(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.siteURL = "https://chat.example.test"
	e.givenAgreed("")
	e.shareConcept("tags: two", "")
	e.shareConcept("tags: three", "")
	newest := e.cards.order[len(e.cards.order)-1]
	d3 := e.conceptDigest()
	beforeCards, beforeSent := len(e.cards.order), len(e.srv.sent)
	e.p.withdrawStanding("roll", 2) // a late call of the older version, after version 3 was stored
	if len(e.cards.order) != beforeCards || len(e.srv.sent) != beforeSent {
		t.Fatalf("an older version changes nothing: %d cards, %d posts", len(e.cards.order)-beforeCards, len(e.srv.sent)-beforeSent)
	}
	if row := e.standingCardRow(d3, "on"); row == nil || row.Card != newest {
		t.Fatalf("the newest card stays: %+v", row)
	}
	if !strings.Contains(e.srv.sent[len(e.srv.sent)-1].Message, e.p.permalink(newest)) {
		t.Fatalf("nothing newer was said")
	}
}

func TestTheReminderWaitsForACardRowInsertedAfterItsOrder(t *testing.T) {
	c := newClkEnv(t)
	c.srv.settings["CardTTLHours"] = "4"
	c.srv.siteURL = "https://chat.example.test"
	base := c.now.Unix()
	order := Order{Card: "late-card", Kind: OrderStandingAsk, Target: "roll", At: base, ExpiresAt: base + 4*3600, By: "ai-playbooks",
		Why: standingAskWhy(standingAskMeta{Digest: "d1", Version: 2, To: []string{"alice", "carol"}, By: []string{"alice-builder"}})}
	if err := c.p.store.AddOrder(order); err != nil {
		t.Fatal(err)
	}
	c.tick() // the card row is not inserted yet: a young order is not finished
	if o, err := c.p.store.OpenOrder(OrderStandingAsk, "roll", base); err != nil || o.Card != "late-card" {
		t.Fatalf("the young order stays open: %+v %v", o, err)
	}
	if err := c.p.store.AddStandingCard(StandingCard{Card: "late-card", Playbook: "roll", Digest: "d1", State: "on", Thread: starterThread, Channel: starterChannel, At: base}); err != nil {
		t.Fatal(err)
	}
	before := len(c.srv.sent)
	c.tickAfter(2 * time.Hour)
	if len(c.srv.sent) != before+1 {
		t.Fatalf("the reminder still fires at its due time: %d", len(c.srv.sent)-before)
	}
	if msg := c.srv.sent[len(c.srv.sent)-1].Message; !strings.Contains(msg, c.p.permalink("late-card")) || !strings.Contains(msg, "@alice") {
		t.Fatalf("the reminder names the card and the approvers: %q", msg)
	}
}

func TestAnOldOrderWhoseCardRowNeverAppearsIsFinished(t *testing.T) {
	c := newClkEnv(t)
	base := c.now.Unix()
	old := Order{Card: "gone-card", Kind: OrderStandingAsk, Target: "old-playbook", At: base - 600, ExpiresAt: base + 3600, By: "ai-playbooks"}
	if err := c.p.store.AddOrder(old); err != nil {
		t.Fatal(err)
	}
	c.tick()
	orders, _ := c.p.store.OrdersOf(OrderStandingAsk, "old-playbook")
	if len(orders) != 1 || orders[0].DoneAt == 0 {
		t.Fatalf("an old order whose card row never appeared is finished: %+v", orders)
	}
}

func TestAReaskWhoseOrderInsertLosesSaysACardWasJustOrdered(t *testing.T) {
	for _, lang := range []string{"en", "ru"} {
		t.Run(lang, func(t *testing.T) {
			e := newTrigEnv(t)
			e.srv.settings["Lang"] = lang
			e.srv.siteURL = "https://chat.example.test"
			e.givenAgreed("")
			base := e.p.now().Unix()
			if err := e.p.store.AddOrder(Order{Card: "other-node", Kind: OrderStandingAsk, Target: "roll", By: "ai-playbooks", At: base, ExpiresAt: base + 3600}); err != nil {
				t.Fatal(err)
			}
			before := len(e.srv.sent)
			cardsBefore := len(e.cards.order)
			e.shareConcept("tags: changed", "")
			if len(e.srv.sent) != before+1 {
				t.Fatalf("one post: %d", len(e.srv.sent)-before)
			}
			if len(e.cards.order) != cardsBefore+1 || !hasString(e.cards.closed, e.cards.order[len(e.cards.order)-1]) {
				t.Fatalf("the drawn card whose order lost is closed: %v %v", e.cards.order, e.cards.closed)
			}
			msg := e.srv.sent[len(e.srv.sent)-1].Message
			want, bad := "just ordered by another call", "No card was ordered"
			if lang == "ru" {
				want, bad = "только что заказана другим вызовом", "Карточка не заказана"
			}
			if !strings.Contains(msg, want) || !strings.Contains(msg, "aipb playbook autorun-ask roll") || strings.Contains(msg, bad) {
				t.Fatalf("the losing re-ask says a card was just ordered (%s): %q", lang, msg)
			}
		})
	}
}
