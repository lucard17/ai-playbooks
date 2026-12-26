package main

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

// D76: a press by someone who may not give a standing or a grant card is answered once, and the press record is marked as handled
// only when its action was done.

func (e *trigEnv) sentCount(substr string) int {
	n := 0
	for _, p := range e.srv.sent {
		if strings.Contains(p.Message, substr) {
			n++
		}
	}
	return n
}

// reread makes the plugin read the card's presses again (the card's own list, or one more event of the thread).
func (e *trigEnv) reread(card *model.Post, rec *model.Post) {
	if e.inCard {
		e.p.MessageHasBeenUpdated(nil, card, nil)
	} else {
		e.p.cardPress(card.Id, rec.Id)
	}
}

func (e *trigEnv) confirmPress(cardID, user string) (*model.Post, *model.Post) {
	e.t.Helper()
	o := e.cards.orders[cardID]
	card := e.srv.posts[cardID]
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
	return card, rec
}

func TestStrangerPressOnAStandingCardIsAnsweredOnceAndTheCardStaysOpen(t *testing.T) {
	e := newTrigEnv(t)
	e.shareConcept("", "")
	w := e.orderStandingCard("on")
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	cardID := decode(t, w)["card"].(string)
	card, rec := e.confirmPress(cardID, "mallory")
	if e.sentCount("mallory may not confirm this card:") != 1 {
		t.Fatalf("the stranger is answered in the thread: %v", e.srv.sent)
	}
	e.reread(card, rec)
	e.reread(card, rec)
	if n := e.sentCount("mallory may not confirm this card:"); n != 1 {
		t.Fatalf("the same press is answered once, got %d", n)
	}
	if _, err := e.p.store.StandingCardByKey(cardID); err != nil {
		t.Fatalf("the card is still the right person's card: %v", err)
	}
	e.pressStandingCard(cardID, "alice")
	if st, _ := e.p.store.Standings("roll"); len(st) != 1 {
		t.Fatalf("the approver gives it on the same card: %+v", st)
	}
}

func TestStrangerAnswerOnAStandingAskCardIsAnswered(t *testing.T) {
	e := newTrigEnv(t)
	e.shareTermConcept("12h")
	cardID := decode(t, e.orderStandingCard("on"))["card"].(string)
	e.answerStandingCard(cardID, "mallory", 2)
	if e.sentCount("mallory may not confirm this card:") != 1 {
		t.Fatalf("the stranger is answered: %v", e.srv.sent)
	}
	if _, err := e.p.store.StandingCardByKey(cardID); err != nil {
		t.Fatalf("the card stays open: %v", err)
	}
}

func TestStrangerPressOnAGrantCardIsAnsweredOnceAndTheCardStaysOpen(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	e.shareGrantConcept("roll", "tags: incident")
	w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "30m", "thread": starterThread})
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	cardID := decode(t, w)["card"].(string)
	card, rec := e.confirmPress(cardID, "mallory")
	if e.sentCount("mallory may not confirm this card:") != 1 {
		t.Fatalf("the stranger is answered in the thread: %v", e.srv.sent)
	}
	e.reread(card, rec)
	if n := e.sentCount("mallory may not confirm this card:"); n != 1 {
		t.Fatalf("the same press is answered once, got %d", n)
	}
	if cards, _ := e.p.store.GrantCards("alice-builder", "tag", "incident"); len(cards) != 1 {
		t.Fatalf("the card stays: %+v", cards)
	}
	e.pressGrantConfirm(cardID, "carol")
	if gs, _ := e.p.store.Grants("alice-builder"); len(gs) != 1 {
		t.Fatalf("a confirmer gives it on the same card: %+v", gs)
	}
}

func TestStrangerAnswerOnAGrantAskCardIsAnswered(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	e.shareGrantConcept("roll", "tags: incident")
	w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "12h", "thread": starterThread})
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	cardID := decode(t, w)["card"].(string)
	e.answerGrantCard(cardID, "mallory", 2)
	if e.sentCount("mallory may not confirm this card:") != 1 {
		t.Fatalf("the stranger is answered: %v", e.srv.sent)
	}
}

func TestAPressByABotIsNotAnsweredAsAStranger(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	e.shareGrantConcept("roll", "tags: incident")
	w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "12h", "thread": starterThread})
	cardID := decode(t, w)["card"].(string)
	e.answerGrantCard(cardID, "bot-alice", 2)
	if e.sentCount("may not confirm this card") != 0 {
		t.Fatalf("a bot is no stranger to answer: %v", e.srv.sent)
	}
}

// a store that fails the write of the standing agreement and the grant while it is down
type writesDown struct {
	Store
	down bool
}

func (w *writesDown) AddStanding(s *Standing) error {
	if w.down {
		return errors.New("store down")
	}
	return w.Store.AddStanding(s)
}

func (w *writesDown) AddGrant(g *Grant) error {
	if w.down {
		return errors.New("store down")
	}
	return w.Store.AddGrant(g)
}

func TestAFailedWriteLeavesTheStandingPressReadableAgain(t *testing.T) {
	e := newTrigEnv(t)
	e.shareConcept("", "")
	cardID := decode(t, e.orderStandingCard("on"))["card"].(string)
	down := &writesDown{Store: e.p.store, down: true}
	e.p.store = down
	card, rec := e.confirmPress(cardID, "alice")
	if !e.said("could not be stored") && !e.said("not stored") {
		t.Fatalf("the failure is said: %v", e.srv.sent)
	}
	if _, err := e.p.store.StandingCardByKey(cardID); err != nil {
		t.Fatalf("a failed write keeps the card: %v", err)
	}
	down.down = false
	e.reread(card, rec)
	if st, _ := e.p.store.Standings("roll"); len(st) != 1 {
		t.Fatalf("the same press is read again and gives it: %+v", st)
	}
}

func TestAFailedWriteLeavesTheGrantPressReadableAgain(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	e.shareGrantConcept("roll", "tags: incident")
	w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "30m", "thread": starterThread})
	cardID := decode(t, w)["card"].(string)
	down := &writesDown{Store: e.p.store, down: true}
	e.p.store = down
	card, rec := e.confirmPress(cardID, "carol")
	if cards, _ := e.p.store.GrantCards("alice-builder", "tag", "incident"); len(cards) != 1 {
		t.Fatalf("a failed write keeps the card: %+v", cards)
	}
	down.down = false
	e.reread(card, rec)
	if gs, _ := e.p.store.Grants("alice-builder"); len(gs) != 1 {
		t.Fatalf("the same press is read again and gives it: %+v", gs)
	}
}

func TestPressLogClaimsOnceAndReleases(t *testing.T) {
	var l pressLog
	now := time.Unix(1800000000, 0)
	if !l.claim("r1", now) || l.claim("r1", now) {
		t.Fatal("a record is claimed once")
	}
	l.release("r1")
	if !l.claim("r1", now) {
		t.Fatal("a released record is claimed again")
	}
}

func TestPressLogIsBounded(t *testing.T) {
	var l pressLog
	now := time.Unix(1800000000, 0)
	for i := 0; i < pressLogMax*2; i++ {
		l.claim("r"+itoa(i), now.Add(time.Duration(i)*time.Millisecond))
	}
	if n := l.size(); n > pressLogMax {
		t.Fatalf("the log holds %d records, the bound is %d", n, pressLogMax)
	}
	if !l.claim("r0", now.Add(time.Hour)) {
		t.Fatal("the oldest record was dropped")
	}
	if l.claim("r"+itoa(pressLogMax*2-1), now.Add(time.Hour)) {
		t.Fatal("the newest record is kept")
	}
}

func TestPressLogDropsWhatIsOlderThanACardLives(t *testing.T) {
	var l pressLog
	now := time.Unix(1800000000, 0)
	for i := 0; i < pressLogMax; i++ {
		l.claim("old"+itoa(i), now)
	}
	later := now.Add(time.Duration(maxCardTTL+1) * time.Second)
	l.claim("fresh", later)
	if n := l.size(); n != 1 {
		t.Fatalf("every record older than the card's life is dropped, %d left", n)
	}
}

// a store that cannot finish an order while it is down
type finishDown struct {
	Store
	down bool
}

func (f *finishDown) FinishOrder(card string, at int64) error {
	if f.down {
		return errors.New("store down")
	}
	return f.Store.FinishOrder(card, at)
}

func TestAFailedFinishOfAnOrderLeavesItsPressReadableAgain(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	card := e.cardOf(e.askCancel("carol", id, "why"))
	o := e.cards.orders[card]
	post := e.srv.posts[card]
	rec := e.press(post, pressOpts{user: "alice", answer: "no", requester: "pbot", id: o.ID, block: []any{o.Spec["commands"].([]string)[0]}})
	down := &finishDown{Store: e.p.store, down: true}
	e.p.store = down
	e.reread(post, rec)
	if ord, _ := e.p.store.OrderOfCard(card); ord.DoneAt != 0 {
		t.Fatalf("the write failed, the order is not done: %+v", ord)
	}
	down.down = false
	e.reread(post, rec)
	if ord, _ := e.p.store.OrderOfCard(card); ord.DoneAt == 0 {
		t.Fatalf("the same press is read again and ends the order: %+v", ord)
	}
}
