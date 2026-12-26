package main

import (
	"errors"
	"strings"
	"testing"
)

// consent-unify, group 3: a press that a reader answers is answered once, whatever number of times the edge's record of it reaches
// the plugin. The readers of the agreement of a version from git, of a re-agreement and of an order claim the record (each at its
// own point); the table of presscard_test.go replays only a valid press, which these readers also stop by other means.

func pressRigOf(t *testing.T, name string) *pressRig {
	for _, k := range pressKinds {
		if k.name == name {
			return k.build(t)
		}
	}
	t.Fatalf("no kind %s", name)
	return nil
}

func TestARefusedPressOnAnAnswerCardIsAnsweredOnce(t *testing.T) {
	for _, name := range []string{"agreement-of-a-git-version", "reagreement", "cancel-order", "cancel-batch-order", "archive-order", "restore-order"} {
		t.Run(name, func(t *testing.T) {
			r := pressRigOf(t, name)
			o := r.base()
			o.user = "mallory"
			rec := r.record(o)
			before := len(r.e.srv.sent)
			r.e.p.cardPress(r.card, rec.Id)
			once := len(r.e.srv.sent)
			if once <= before {
				t.Fatalf("a stranger's press is answered on the card: %d -> %d", before, once)
			}
			r.e.p.cardPress(r.card, rec.Id)
			r.e.p.cardPress(r.card, rec.Id)
			if n := len(r.e.srv.sent); n != once {
				t.Errorf("the same press is answered once: %d posts, then %d", once, n)
			}
		})
	}
}

func TestADeclineOfAnAgreementCardIsSaidOnce(t *testing.T) {
	r := pressRigOf(t, "agreement-of-a-git-version")
	o := r.base()
	o.answer = "no"
	rec := r.record(o)
	before := len(r.e.srv.sent)
	r.e.p.cardPress(r.card, rec.Id)
	once := len(r.e.srv.sent)
	if once <= before {
		t.Fatalf("a decline is said on the card: %d -> %d", before, once)
	}
	r.e.p.cardPress(r.card, rec.Id)
	if n := len(r.e.srv.sent); n != once {
		t.Errorf("the same decline is said once: %d posts, then %d", once, n)
	}
}

// a store whose runs cannot be written while it is down
type transitDown struct {
	Store
	down bool
}

func (s *transitDown) Transit(id, lock string, at int64, decide func(TransitCtx) (Transition, error)) (Run, []RunEvent, error) {
	if s.down {
		return Run{}, nil, errors.New("store down")
	}
	return s.Store.Transit(id, lock, at, decide)
}

// A press whose act could not write is read again with the next event, whichever way the kind says its write failed.
func TestAFailedWriteOfARunLeavesThePressOfAnAnswerCardReadableAgain(t *testing.T) {
	for _, name := range []string{"reagreement", "cancel-order"} {
		t.Run(name, func(t *testing.T) {
			r := pressRigOf(t, name)
			rec := r.record(r.base())
			down := &transitDown{Store: r.e.p.store, down: true}
			r.e.p.store = down
			before := r.state()
			r.e.p.cardPress(r.card, rec.Id)
			if after := r.state(); after != before {
				t.Fatalf("the write failed, nothing changed: %q -> %q", before, after)
			}
			down.down = false
			r.e.p.cardPress(r.card, rec.Id)
			if after := r.state(); after == before {
				t.Errorf("the same press is read again and acts: %q", after)
			}
		})
	}
}

// The first valid press on a card decides it, whatever order the records reach the plugin in: the earlier press the other way is read
// first, once.
func TestAnEarlierPressTheOtherWayIsReadFirstOnAStandCard(t *testing.T) {
	r := pressRigOf(t, "stand")
	at := r.e.p.now().UnixMilli()
	r.e.press(r.post(), pressOpts{user: "carol", answer: "no", requester: "pbot", id: r.id, block: []any{r.line}, at: at + 1000})
	yes := r.e.press(r.post(), pressOpts{user: "alice", answer: "yes", requester: "pbot", id: r.id, block: []any{r.line}, at: at + 2000})
	r.e.p.cardPress(r.card, yes.Id)
	if s := r.state(); !strings.Contains(s, "phase=stopped") {
		t.Errorf("the earlier no decides: %s", s)
	}
}

// Two presses of the same millisecond the other way each name the other as the earlier one: the reader follows once and stops.
func TestTwoPressesOfOneMillisecondAreFollowedOnceOnAGoCard(t *testing.T) {
	r := pressRigOf(t, "go")
	at := r.e.p.now().UnixMilli() + 1000
	yes := r.e.press(r.post(), pressOpts{user: "carol", answer: "yes", requester: "pbot", id: r.id, block: []any{r.line}, at: at})
	r.e.press(r.post(), pressOpts{user: "alice", answer: "no", requester: "pbot", id: r.id, block: []any{r.line}, at: at})
	r.e.p.cardPress(r.card, yes.Id)
	if s := r.state(); strings.Contains(s, "phase=running") || strings.Contains(s, "phase=declined") {
		t.Errorf("neither press decided: %s", s)
	}
}
