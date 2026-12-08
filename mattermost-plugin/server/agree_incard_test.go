package main

import (
	"net/http"
	"strings"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
)

// ai-most >= 0.2.2 with EDGE_PRESS_POSTS=off keeps the press record in the card itself: the list `aimost_presses` of the card's
// props, an entry's id `<card post id>:<n>` (n from 1 over the raw list), its time the edge's own `at`. The layout was read from
// ai-most's sources (src/aimost/attest.py `in_card`, edge.py `record_press`), not from a released document.

// Every check of the agreement holds for a record of this shape as for a record post: the scenarios of the tests above, run again
// with the records drawn into the cards' lists.
func TestEveryCheckAlsoHoldsForARecordInTheCard(t *testing.T) {
	pressInCard = true
	defer func() { pressInCard = false }()
	for name, f := range map[string]func(*testing.T){
		"agrees":          TestAPersonsPressOnTheCardAgrees,
		"only a bot":      TestOnlyABotThatMayPublishCarriesAnAgreement,
		"edge unset":      TestNoPersonsActIsTakenWhileTheEdgeIsUnset,
		"not an approver": TestAPersonWhoIsNotAnApproverDoesNotAgree,
		"no approvers":    TestWithoutAnApproversLineTheOwnerAgrees,
		"other block":     TestARecordOfAnotherPlaybookVersionOrDigest,
		"edited card":     TestAnEditedCard,
		"a bot pressed":   TestABotPressed,
		"title":           TestACardWhoseTitleDoesNotNameThePlaybookAndVersionDoesNotAgree,
		"used twice":      TestARecordUsedTwice,
		"not a yes":       TestARecordThatIsNotAYes,
		"declined first":  TestADeclineThatCameFirstStands,
		"asked by a bot":  TestTheCardMustBeAskedByABotThatMayPublish,
		"latest only":     TestOnlyTheLatestVersionIsAgreed,
		"yes after yes":   TestAYesAfterAnEarlierYesIsNotAnEarlierNo,
		"confirmers":      TestConfirmersNarrowTheApprovers,
		"confirmer only":  TestAConfirmerWhoIsNotAnApproverDoesNotAgree,
		"not a confirm":   TestACardThatIsNotAConfirmationOrNamesAnotherAuthorOrConfirmation,
	} {
		t.Run(name, f)
	}
}

func TestAnEntryOfTheCardsListIsOneAgreementKeyedByItsId(t *testing.T) {
	a := newAgreeEnv(t)
	a.inCard = true
	card := a.card(cardOpts{})
	first := a.press(card, pressOpts{user: "carol", answer: "no", at: 3000}) // a stranger's no, then the approver's yes
	yes := a.press(card, pressOpts{at: 2500})
	if first.Id != "card1:1" || yes.Id != "card1:2" {
		t.Fatalf("ids: %s %s", first.Id, yes.Id)
	}
	// the same entry under another spelling of its number is no other record
	for _, id := range []string{"card1:02", "card1:+2", "card1:2 ", "card1:0", "card1:-1", "card1:3", "card1:", "card1:x", ":2", "card1:2:2", "nope:1"} {
		if w := a.agree("bot-alice", id, 1); w.Code != http.StatusForbidden {
			t.Errorf("%q: %d %s", id, w.Code, w.Body.String())
		}
	}
	if w := a.agree("bot-alice", first.Id, 1); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "answered yes") {
		t.Fatalf("a no: %d %s", w.Code, w.Body.String())
	}
	if a.agreed() {
		t.Fatal("agreed on refusals")
	}
	w := a.agree("bot-alice", yes.Id, 1)
	if w.Code != http.StatusCreated {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if ag, _ := a.p.store.Agreements(a.name); len(ag) != 1 || ag[0].Record != "card1:2" || ag[0].Card != "card1" || ag[0].AgreedByName != "alice" {
		t.Fatalf("stored: %+v", ag)
	}
	if w := a.agree("bot-alice2", yes.Id, 1); w.Code != http.StatusConflict { // one entry, one agreement
		t.Fatalf("again: %d %s", w.Code, w.Body.String())
	}
}

func TestAListOnACardOfAnotherAuthorOrAnEntryOfAnotherCardIsNoRecord(t *testing.T) {
	a := newAgreeEnv(t)
	a.inCard = true
	// a bot's own post with a list of the very shape
	forged := a.card(cardOpts{author: "bot-alice"})
	rec := a.press(forged, pressOpts{})
	a.mustRefuse(a.agree("bot-alice", rec.Id, 1), 403, "not a press record")
	// a post of a person
	own := &model.Post{Id: "mine", UserId: "alice", RootId: "thread1"}
	own.AddProp("aimost_presses", []any{map[string]any{"post": "mine", "kind": "confirm", "answer": "yes", "user_id": "alice"}})
	a.srv.posts["mine"] = own
	a.mustRefuse(a.agree("bot-alice", "mine:1", 1), 403, "not a press record")
	// an entry that sits in one card and names another
	one, two := a.card(cardOpts{}), a.card(cardOpts{})
	rec = a.press(one, pressOpts{})
	one.AddProp("aimost_presses", []any{map[string]any{"post": two.Id, "kind": "confirm", "answer": "yes", "user_id": "alice", "block": []any{a.line}}})
	a.mustRefuse(a.agree("bot-alice", rec.Id, 1), 403, "no press record")
	// an entry that is not a record at all
	one.AddProp("aimost_presses", []any{"yes", 7, nil})
	a.mustRefuse(a.agree("bot-alice", one.Id+":1", 1), 403, "no press record")
	a.mustRefuse(a.agree("bot-alice", one.Id+":2", 1), 403, "no press record")
	// a deleted card
	good := a.card(cardOpts{})
	rec = a.press(good, pressOpts{})
	good.DeleteAt = 5
	a.mustRefuse(a.agree("bot-alice", rec.Id, 1), 403, "not a press record")
}

func TestADeclineInTheCardOrInAPostThatCameFirstStandsInEitherShape(t *testing.T) {
	a := newAgreeEnv(t)
	card := a.card(cardOpts{})
	a.press(card, pressOpts{answer: "no", at: 1500}) // a post
	a.inCard = true
	yes := a.press(card, pressOpts{at: 2500}) // an entry
	a.mustRefuse(a.agree("bot-alice", yes.Id, 1), 403, "declined")
	card2 := a.card(cardOpts{id: "c0ffee02"})
	a.inCard = true
	a.press(card2, pressOpts{answer: "no", at: 1500, id: "c0ffee02"}) // an entry
	a.inCard = false
	yes2 := a.press(card2, pressOpts{at: 2500, id: "c0ffee02"}) // a post
	a.mustRefuse(a.agree("bot-alice", yes2.Id, 1), 403, "declined")
	// a no that came after the yes does not undo it
	card3 := a.card(cardOpts{id: "c0ffee03"})
	a.inCard = true
	yes3 := a.press(card3, pressOpts{at: 2500, id: "c0ffee03"})
	a.press(card3, pressOpts{answer: "no", at: 3500, id: "c0ffee03"})
	if w := a.agree("bot-alice", yes3.Id, 1); w.Code != http.StatusCreated {
		t.Fatalf("a later no: %d %s", w.Code, w.Body.String())
	}
}
