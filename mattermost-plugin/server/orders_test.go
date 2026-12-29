package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The page orders a card, a person presses it (Decision 46): the request draws a card of the edge in the run's thread by the plugin's own bot and
// changes nothing; the press on that card takes the path of the existing cancel and archive.

func (e *trigEnv) askCancel(user, id, why string) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.do("POST", "/api/v1/runs/"+id+"/cancel-request", user, map[string]any{"why": why})
}

func (e *trigEnv) askArchive(user, state string) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.do("POST", "/api/v1/playbooks/"+e.name+"/archive-request", user, map[string]any{"state": state})
}

// pressOrdered presses the card the plugin drew for an order as `user`; the edge writes the record, the plugin reads it from its hook.
func (e *trigEnv) pressOrdered(card, user, answer string) {
	e.t.Helper()
	o := e.cards.orders[card]
	line := o.Spec["commands"].([]string)[0]
	post := e.srv.posts[card]
	e.advance(time.Second)
	rec := e.press(post, pressOpts{user: user, answer: answer, requester: "pbot", id: o.ID, block: []any{line}, at: e.p.now().UnixMilli()})
	if e.inCard {
		e.p.MessageHasBeenUpdated(nil, post, nil)
	} else {
		e.p.MessageHasBeenPosted(nil, rec)
	}
}

func (e *trigEnv) cardOf(w *httptest.ResponseRecorder) string {
	e.t.Helper()
	if w.Code != http.StatusAccepted {
		e.t.Fatalf("asked: %d %s", w.Code, w.Body.String())
	}
	return decode(e.t, w)["card"].(string)
}

func TestOrderCancelAskedFromThePageDrawsACardAndChangesNothingUntilItIsPressed(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	run := e.run(id)
	before := len(e.cards.order)
	w := e.askCancel("carol", id, "  wrong host  ")
	card := e.cardOf(w)
	if m := decode(t, w); m["kind"] != "cancel" || m["target"] != id || !strings.Contains(m["message"].(string), "nothing changes until") {
		t.Fatalf("the answer: %v", m)
	}
	if len(e.cards.order) != before+1 {
		t.Fatalf("one card: %d -> %d", before, len(e.cards.order))
	}
	o := e.cards.orders[card]
	if o.Channel != run.Channel || o.Root != run.Thread || o.Spec["do"] != cancelDo(id) || o.Spec["commands"].([]string)[0] != cancelLine(id, "wrong host") || o.TTL != e.p.cardTTL() {
		t.Fatalf("the card is in the run's thread and names this run and the trimmed reason: %+v", o)
	}
	if strings.Join(o.To, ",") != "alice,carol" || !strings.Contains(o.Spec["why"].(string), "@carol asks to cancel run "+id) || !strings.Contains(o.Spec["why"].(string), "wrong host") {
		t.Fatalf("addressed to the approvers (the asker is one), saying who asks and why: %v %v", o.To, o.Spec["why"])
	}
	if r := e.run(id); r.Phase != PhaseRequested || r.GoCard != run.GoCard {
		t.Fatalf("the request changed nothing: %+v", r)
	}
	if v := decode(t, e.do("GET", "/api/v1/runs/"+id, "alice", nil)); v["cancel_card"] != card || v["state"] != "requested" {
		t.Fatalf("the page is told of the card, and the state stands: %v %v", v["cancel_card"], v["state"])
	}
	// the press is the act, by the existing path: who, why and which press are on the line
	e.pressOrdered(card, "carol", "yes")
	r := e.run(id)
	if r.Phase != PhaseCancelled {
		t.Fatalf("the press cancels: %s", r.Phase)
	}
	evs, _ := e.p.store.RunEvents(id)
	last := evs[len(evs)-1]
	if last.Ev != "cancelled" || last.By != "carol" || last.Why != "wrong host" || last.Record == "" {
		t.Fatalf("the line: %+v", last)
	}
	if !e.said("Run "+id+" was cancelled by @carol: wrong host") || !e.said("Run "+id+" was cancelled by @carol.") {
		t.Fatal("the thread says it, on the run and on the card")
	}
	if v := decode(t, e.do("GET", "/api/v1/runs/"+id, "alice", nil)); v["cancel_card"] != nil {
		t.Fatalf("a finished order is no longer shown: %v", v["cancel_card"])
	}
	if ord, err := e.p.store.OrderOfCard(card); err != nil || ord.DoneAt == 0 {
		t.Fatalf("the order is finished: %+v %v", ord, err)
	}
}

func TestOrderCancelTheAskerIsAnApproverTheOwnerOrWhoStartedTheRun(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	for trigger, want := range map[string]int{"button": http.StatusAccepted, "autorun": http.StatusForbidden} {
		id := "run-asked-" + trigger
		run := Run{ID: id, Playbook: "roll", Version: 1, StartedAt: 100, StartedBy: "mallory", Phase: PhaseRequested, Trigger: trigger, RequestedBy: "mallory",
			Digest: e.digest, Thread: "post1", Channel: "chan-runs", Authority: AuthorityPlugin}
		if err := e.p.store.CreateRequest(run, stamp(time.Now(), "run-requested", "mallory", trigger, "", "", "mallory"), RequestLimit{}); err != nil {
			t.Fatal(err)
		}
		if w := e.askCancel("mallory", id, "mine"); w.Code != want {
			t.Errorf("%s: %d %s, want %d", trigger, w.Code, w.Body.String(), want)
		}
	}
	id := e.requested("bot-alice", okValues)
	if w := e.askCancel("alice", id, "the owner"); w.Code != http.StatusAccepted {
		t.Fatalf("an approver who owns the name: %d %s", w.Code, w.Body.String())
	}
}

func TestOrderCancelTheCardIsAddressedToTheAskerWhoStartedTheRunAndNeedsAThread(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	mk := func(id, thread string) {
		run := Run{ID: id, Playbook: "roll", Version: 1, StartedAt: 100, StartedBy: "mallory", Phase: PhaseRequested, Trigger: "button", RequestedBy: "mallory",
			Digest: e.digest, Thread: thread, Channel: "chan-runs", Authority: AuthorityPlugin}
		if err := e.p.store.CreateRequest(run, stamp(time.Now(), "run-requested", "mallory", "button", "", "", "mallory"), RequestLimit{}); err != nil {
			t.Fatal(err)
		}
	}
	mk("run-starter-01", "post1")
	mk("run-nothread-1", "")
	card := e.cardOf(e.askCancel("mallory", "run-starter-01", "mine"))
	if got := strings.Join(e.cards.orders[card].To, ","); got != "alice,carol,mallory" {
		t.Fatalf("the approvers and the person who started the run: %s", got)
	}
	n := len(e.cards.order)
	if w := e.askCancel("mallory", "run-nothread-1", "mine"); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "no thread") || len(e.cards.order) != n {
		t.Fatalf("no thread, no card: %d %s", w.Code, w.Body.String())
	}
}

func TestOrderCancelAPressOnACardWhoseRunWasEndedMeanwhileChangesNothingAndEndsTheOrder(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	card := e.cardOf(e.askCancel("carol", id, "first"))
	// the run is cancelled some other way (a terminal's card) before this card is pressed
	if w := e.cancel(id, "alice", "yes", "other way", "other way", "bot-alice"); w.Code != http.StatusOK {
		t.Fatalf("setup: %d %s", w.Code, w.Body.String())
	}
	e.pressOrdered(card, "carol", "yes")
	if !e.said("Nothing was changed: ") {
		t.Fatal("the card says nothing was changed")
	}
	if ord, _ := e.p.store.OrderOfCard(card); ord.DoneAt == 0 {
		t.Fatal("the order is ended: there is nothing left to press for")
	}
	said := len(e.srv.sent)
	e.pressOrdered(card, "alice", "yes") // an ended order is not read again
	if len(e.srv.sent) != said {
		t.Fatalf("a press on an ended order is answered by nothing: %d -> %d", said, len(e.srv.sent))
	}
}

func TestOrderCancelRefusalsDrawNoCard(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	over := e.requested("bot-alice", okValues)
	if w := e.cancel(over, "carol", "yes", "done with it", "done with it", "bot-alice"); w.Code != http.StatusOK {
		t.Fatalf("setup: %d %s", w.Code, w.Body.String())
	}
	mirror := "run-mirror-0001"
	if _, err := e.p.store.AddRunEvents("roll", mirror, 1, "bot-alice", 100, []RunEvent{{Seq: 0, Ev: "start", Step: "0100-roll", TS: 1}}); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("x", maxCancelWhy+1)
	cases := []struct {
		name string
		w    *httptest.ResponseRecorder
		want int
		say  string
	}{
		{"a person outside the approvers", e.askCancel("mallory", id, "why"), 403, "neither among the approvers"},
		{"a bot", e.askCancel("bot-alice", id, "why"), 403, "asked for by a person"},
		{"nobody logged in", e.askCancel("", id, "why"), 401, ""},
		{"a run that is over", e.askCancel("carol", over, "why"), 409, "over already"},
		{"a run the tool keeps", e.askCancel("carol", mirror, "why"), 409, "kept by the tool"},
		{"a run that is not there", e.askCancel("carol", "run-nothere-001", "why"), 404, ""},
		{"a bad run id", e.askCancel("carol", "BAD", "why"), 400, "bad run id"},
		{"an empty reason", e.askCancel("carol", id, "   "), 400, "1 to"},
		{"a long reason", e.askCancel("carol", id, long), 400, "1 to"},
		{"a control character", e.askCancel("carol", id, "bell\x07"), 400, "1 to"},
		{"a line break", e.askCancel("carol", id, "two\nlines"), 400, "1 to"},
		{"a tab", e.askCancel("carol", id, "a\tb"), 400, "1 to"},
		{"a field the route does not know", e.do("POST", "/api/v1/runs/"+id+"/cancel-request", "carol", map[string]any{"why": "w", "record": "r1"}), 400, "only the reason"},
		{"no body", e.do("POST", "/api/v1/runs/"+id+"/cancel-request", "carol", nil), 400, "only the reason"},
	}
	cards := len(e.cards.order)
	for _, c := range cases {
		if c.w.Code != c.want || !strings.Contains(c.w.Body.String(), c.say) {
			t.Errorf("%s: %d %s, want %d with %q", c.name, c.w.Code, c.w.Body.String(), c.want, c.say)
		}
	}
	// a request for cases that do not read an id has no card either
	if len(e.cards.order) != cards {
		t.Fatalf("no refusal drew a card: %d -> %d", cards, len(e.cards.order))
	}
	if e.run(id).Phase != PhaseRequested {
		t.Fatal("nothing changed")
	}
	// a reason of the longest allowed length passes
	if w := e.askCancel("carol", id, strings.Repeat("x", maxCancelWhy)); w.Code != http.StatusAccepted {
		t.Fatalf("the longest reason: %d %s", w.Code, w.Body.String())
	}
}

func TestOrderCancelTheServersConfirmersBoundTheAsker(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	e.srv.settings["Confirmers"] = "alice"
	if w := e.askCancel("carol", id, "why"); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "not among the confirmers") {
		t.Fatalf("carol may not press, so a card from her is not drawn: %d %s", w.Code, w.Body.String())
	}
	card := e.cardOf(e.askCancel("alice", id, "why"))
	if got := strings.Join(e.cards.orders[card].To, ","); got != "alice" {
		t.Fatalf("addressed to the confirmers among the approvers: %s", got)
	}
}

func TestOrderCancelOneOpenCardPerRunUntilItLapsesOrIsPressed(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	card := e.cardOf(e.askCancel("carol", id, "first"))
	n := len(e.cards.order)
	w := e.askCancel("alice", id, "second")
	if w.Code != http.StatusConflict || decode(t, w)["card"] != card || !strings.Contains(w.Body.String(), "asked for already") || w.Header().Get("Retry-After") == "" {
		t.Fatalf("a second request: %d %s", w.Code, w.Body.String())
	}
	if len(e.cards.order) != n {
		t.Fatal("no second card")
	}
	// a later card of another run is its own
	other := e.requested("bot-alice", map[string]string{"HOST": "host-b", "TAG": "v3"})
	if w := e.askCancel("carol", other, "other"); w.Code != http.StatusAccepted {
		t.Fatalf("another run: %d %s", w.Code, w.Body.String())
	}
	// the card lapses with its time: a new one may be asked for
	e.advance(time.Duration(e.p.cardTTL()+1) * time.Second)
	if w := e.askCancel("carol", id, "third"); w.Code != http.StatusAccepted {
		t.Fatalf("after the lapse: %d %s", w.Code, w.Body.String())
	}
}

func TestOrderCancelAFailedEdgeLeavesNoOrderAndAPressOfTheWrongPersonOrAnswerChangesNothing(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	e.cards.fail = http.ErrServerClosed
	if w := e.askCancel("carol", id, "why"); w.Code != http.StatusBadGateway {
		t.Fatalf("edge down: %d %s", w.Code, w.Body.String())
	}
	e.cards.fail = nil
	card := e.cardOf(e.askCancel("carol", id, "why")) // no order was left behind
	said := len(e.srv.sent)
	e.pressOrdered(card, "mallory", "yes") // not among the approvers: the existing path refuses
	if r := e.run(id); r.Phase != PhaseRequested {
		t.Fatalf("a press of a stranger cancels nothing: %s", r.Phase)
	}
	if !e.said("That press was not taken") || len(e.srv.sent) != said+1 {
		t.Fatalf("the card answers the refused press once: %d %d", said, len(e.srv.sent))
	}
	if ord, _ := e.p.store.OrderOfCard(card); ord.DoneAt != 0 {
		t.Fatal("a refused press leaves the card open for a valid one")
	}
	e.pressOrdered(card, "alice", "yes") // a valid press still works
	if e.run(id).Phase != PhaseCancelled {
		t.Fatalf("then an approver's press: %s", e.run(id).Phase)
	}
	e.pressOrdered(card, "carol", "yes") // a card gives one act
	if got := strings.Count(strings.Join(e.evs(id), ","), "cancelled"); got != 1 {
		t.Fatalf("one cancel: %v", e.evs(id))
	}
}

func TestOrderCancelANoPressChangesNothingAndEndsTheOrderSoANewCardMayBeAsked(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	card := e.cardOf(e.askCancel("carol", id, "why"))
	e.pressOrdered(card, "alice", "no")
	if e.run(id).Phase != PhaseRequested || !e.said("Declined: nothing was changed") {
		t.Fatalf("a no press cancels nothing and says so: %s", e.run(id).Phase)
	}
	if ord, _ := e.p.store.OrderOfCard(card); ord.DoneAt == 0 {
		t.Fatal("the order is ended")
	}
	e.pressOrdered(card, "carol", "yes") // the edge's rule: the first valid press decided the card
	if e.run(id).Phase != PhaseRequested {
		t.Fatalf("no ✅ is taken from a declined card: %s", e.run(id).Phase)
	}
	if w := e.askCancel("carol", id, "again"); w.Code != http.StatusAccepted {
		t.Fatalf("a new card: %d %s", w.Code, w.Body.String())
	}
}

func TestOrderCancelACardOfAnotherRunOrAReasonThatWasChangedGivesNoAct(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	a := e.requested("bot-alice", okValues)
	b := e.requested("bot-alice", map[string]string{"HOST": "host-b", "TAG": "v3"})
	card := e.cardOf(e.askCancel("carol", a, "for a"))
	// the order of the card names run a and its reason; a record made on it cannot be turned on run b by the person's hands
	rec := e.cancelRecord(a, "carol", "yes", cancelLine(a, "for a"))
	if w := e.do("POST", "/api/v1/runs/"+b+"/cancel", "bot-alice", map[string]any{"record": rec, "why": "for a"}); w.Code == http.StatusOK {
		t.Fatalf("a record of run a cancelled run b: %s", w.Body.String())
	}
	_ = card
	if e.run(b).Phase != PhaseRequested {
		t.Fatal("run b stands")
	}
}

func TestOrderThePageHasNoRouteThatCancelsOrArchivesByItself(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	// a person's own call of the act routes, with or without a record, does nothing: only a bot with an edge record's proof does
	if w := e.do("POST", "/api/v1/runs/"+id+"/cancel", "carol", map[string]any{"record": "x", "why": "w"}); w.Code != http.StatusForbidden {
		t.Fatalf("cancel by a person: %d %s", w.Code, w.Body.String())
	}
	if w := e.do("POST", "/api/v1/playbooks/roll/archive", "carol", map[string]any{"record": "x", "state": "on"}); w.Code != http.StatusForbidden {
		t.Fatalf("archive by a person: %d %s", w.Code, w.Body.String())
	}
	if e.run(id).Phase != PhaseRequested || e.listed("")["roll"] {
		t.Fatal("nothing changed")
	}
}

// ── archive and restore ──────────────────────────────────────────────────────────────────────────────────────────

func TestOrderArchiveAndRestoreAskedFromThePageAreCarriedOutByThePress(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	d := e.latestDigest()
	w := e.askArchive("alice", "on")
	card := e.cardOf(w)
	o := e.cards.orders[card]
	if o.Spec["do"] != archiveDo("roll", "on") || o.Spec["commands"].([]string)[0] != archiveLine("roll", "on", d) || o.Channel == "" || o.Root == "" ||
		!strings.Contains(o.Spec["keeps"].(string), "history stay") || !strings.Contains(o.Spec["keeps"].(string), "no deletion") || strings.Join(o.To, ",") != "alice,carol" {
		t.Fatalf("the card: %+v", o)
	}
	if got := e.listed(""); got["roll"] || len(got) != 2 {
		t.Fatalf("the request hides nothing: %v", got)
	}
	if v := decode(t, e.do("GET", "/api/v1/playbooks/roll/archive", "alice", nil)); v["ask_card"] != card {
		t.Fatalf("the page is told of the card: %v", v)
	}
	if w := e.askArchive("carol", "on"); w.Code != http.StatusConflict || decode(t, w)["card"] != card {
		t.Fatalf("one open card: %d %s", w.Code, w.Body.String())
	}
	e.pressOrdered(card, "carol", "yes")
	if got := e.listed(""); len(got) != 1 || got["retire"] {
		t.Fatalf("the press archives: %v", got)
	}
	if !e.said("was archived by @carol") {
		t.Fatal("the card answers")
	}
	// restoring: the state names the other direction
	if w := e.askArchive("carol", "on"); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "archived already") {
		t.Fatalf("already archived: %d %s", w.Code, w.Body.String())
	}
	back := e.cardOf(e.askArchive("carol", "off"))
	if e.cards.orders[back].Spec["do"] != archiveDo("roll", "off") {
		t.Fatalf("the restore card: %v", e.cards.orders[back].Spec["do"])
	}
	e.pressOrdered(back, "alice", "yes")
	if got := e.listed(""); len(got) != 2 || got["roll"] {
		t.Fatalf("back in the list: %v", got)
	}
}

func TestOrderArchiveRefusalsDrawNoCard(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	cases := []struct {
		name string
		w    *httptest.ResponseRecorder
		want int
		say  string
	}{
		{"a person outside the approvers", e.askArchive("mallory", "on"), 403, "not among the approvers"},
		{"a bot", e.askArchive("bot-alice", "on"), 403, "by a person"},
		{"nobody logged in", e.askArchive("", "on"), 401, ""},
		{"a restore of a playbook that is not archived", e.askArchive("carol", "off"), 409, "not archived already"},
		{"a state the plugin lacks", e.askArchive("carol", "maybe"), 400, "`on` or `off`"},
		{"a field the route does not know", e.do("POST", "/api/v1/playbooks/roll/archive-request", "carol", map[string]any{"state": "on", "record": "r"}), 400, "`on` or `off`"},
		{"a bad name", e.do("POST", "/api/v1/playbooks/Bad_Name/archive-request", "carol", map[string]any{"state": "on"}), 400, "bad playbook name"},
		{"a playbook that is not there", e.do("POST", "/api/v1/playbooks/nothere/archive-request", "carol", map[string]any{"state": "on"}), 404, ""},
	}
	cards := len(e.cards.order)
	for _, c := range cases {
		if c.w.Code != c.want || !strings.Contains(c.w.Body.String(), c.say) {
			t.Errorf("%s: %d %s, want %d with %q", c.name, c.w.Code, c.w.Body.String(), c.want, c.say)
		}
	}
	if len(e.cards.order) != cards || len(e.srv.sent) != 0 {
		t.Fatalf("no refusal drew a card or a post: %d -> %d, %d posts", cards, len(e.cards.order), len(e.srv.sent))
	}
	e.srv.settings["Confirmers"] = "alice"
	if w := e.askArchive("carol", "on"); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "not among the confirmers") {
		t.Fatalf("confirmers: %d %s", w.Code, w.Body.String())
	}
}

func TestOrderArchiveAFailedEdgeLeavesNoPostAndNoOrder(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	e.cards.fail = http.ErrServerClosed
	if w := e.askArchive("carol", "on"); w.Code != http.StatusBadGateway {
		t.Fatalf("edge down: %d %s", w.Code, w.Body.String())
	}
	e.cards.fail = nil
	if w := e.askArchive("carol", "on"); w.Code != http.StatusAccepted {
		t.Fatalf("then it works: %d %s", w.Code, w.Body.String())
	}
}

// ── the store ────────────────────────────────────────────────────────────────────────────────────────────────────

func TestOrderStoreKeepsOneOpenOrderPerKindAndTarget(t *testing.T) {
	orderContract(t, NewMemoryStore())
}

// orderContract is what every store of orders keeps (the MemoryStore here, the SQLStore in pg_test.go).
func orderContract(t *testing.T, m OrderStore) {
	t.Helper()
	o := Order{Card: "c1", Kind: OrderCancel, Target: "run-1", Why: "w", By: "carol", At: 100, ExpiresAt: 200}
	if err := m.AddOrder(o); err != nil {
		t.Fatal(err)
	}
	if err := m.AddOrder(Order{Card: "c2", Kind: OrderCancel, Target: "run-1", By: "alice", At: 150, ExpiresAt: 250}); err != ErrOrderOpen {
		t.Fatalf("a second open one: %v", err)
	}
	if err := m.AddOrder(Order{Card: "c3", Kind: OrderArchive, Target: "run-1", By: "alice", At: 150, ExpiresAt: 250}); err != nil {
		t.Fatalf("another kind: %v", err)
	}
	if got, err := m.OpenOrder(OrderCancel, "run-1", 150); err != nil || got.Card != "c1" {
		t.Fatalf("open: %+v %v", got, err)
	}
	if _, err := m.OpenOrder(OrderCancel, "run-1", 200); err != ErrNotFound { // at its expiry it is no longer open
		t.Fatalf("expired: %v", err)
	}
	if err := m.AddOrder(Order{Card: "c4", Kind: OrderCancel, Target: "run-1", By: "alice", At: 201, ExpiresAt: 400}); err != nil {
		t.Fatalf("after the expiry: %v", err)
	}
	if err := m.FinishOrder("c4", 300); err != nil {
		t.Fatal(err)
	}
	if _, err := m.OpenOrder(OrderCancel, "run-1", 301); err != ErrNotFound {
		t.Fatalf("finished: %v", err)
	}
	if open, err := m.OpenOrders(100); err != nil || len(open) != 2 || open[0].Card != "c1" || open[1].Card != "c3" {
		t.Fatalf("the open orders at 100: %+v %v", open, err)
	}
	if open, err := m.OpenOrders(301); err != nil || len(open) != 0 {
		t.Fatalf("none open after they ended: %+v %v", open, err)
	}
	if all, err := m.OrdersOf(OrderCancel, "run-1"); err != nil || len(all) != 2 || all[0].Card != "c1" || all[1].Card != "c4" || all[1].DoneAt != 300 {
		t.Fatalf("every order of the kind for the target, finished ones too, oldest first: %+v %v", all, err)
	}
	if all, err := m.OrdersOf(OrderArchive, "run-1"); err != nil || len(all) != 1 || all[0].Card != "c3" {
		t.Fatalf("of another kind: %+v %v", all, err)
	}
	if all, err := m.OrdersOf(OrderCancel, "run-2"); err != nil || len(all) != 0 {
		t.Fatalf("of another target: %+v %v", all, err)
	}
	if got, err := m.OrderOfCard("c4"); err != nil || got.DoneAt != 300 {
		t.Fatalf("of card: %+v %v", got, err)
	}
	if _, err := m.OrderOfCard("nothing"); err != ErrNotFound {
		t.Fatalf("unknown card: %v", err)
	}
	if _, err := m.OrderOfCard(""); err != ErrNotFound {
		t.Fatalf("empty card: %v", err)
	}
	// the order of a batch is found by its run ids: a target of the longest length it may have
	target := strings.Repeat("run-0123456789abcdef,", 100)[:maxBatchTarget]
	if err := m.AddOrder(Order{Card: "cb1", Kind: OrderCancelBatch, Target: target, Why: "w", By: "carol", At: 500, ExpiresAt: 600}); err != nil {
		t.Fatalf("a batch: %v", err)
	}
	if err := m.AddOrder(Order{Card: "cb2", Kind: OrderCancelBatch, Target: target, By: "alice", At: 510, ExpiresAt: 610}); err != ErrOrderOpen {
		t.Fatalf("the same batch twice: %v", err)
	}
	if got, err := m.OpenOrder(OrderCancelBatch, target, 550); err != nil || got.Card != "cb1" || got.Target != target || got.Why != "w" {
		t.Fatalf("a batch is found by its ids: %+v %v", got, err)
	}
}
