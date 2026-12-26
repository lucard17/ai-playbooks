package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The one card that cancels a batch of runs (Decision 75): ordered from a page, decided by the press.

// askBatch asks as `user`, who is a member of the channel of the thread (as the people who press are); askBatchOutside asks as one who is not.
func (e *trigEnv) askBatch(user string, runs []string, why, thread string) *httptest.ResponseRecorder {
	e.t.Helper()
	e.srv.members[starterChannel][user] = true
	return e.askBatchOutside(user, runs, why, thread)
}

func (e *trigEnv) askBatchOutside(user string, runs []string, why, thread string) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.do("POST", "/api/v1/runs/cancel-batch/card", user, map[string]any{"runs": runs, "why": why, "thread": thread})
}

// batchRuns makes `n` plugin runs of `roll` that are going on, asked for by mallory's button (so mallory may cancel them, besides the approvers).
func (e *trigEnv) batchRuns(n int) []string {
	e.t.Helper()
	var out []string
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("run-batch-%02d", i)
		e.seedStale(id, 9*secDay)
		out = append(out, id)
	}
	return out
}

func TestBatchCardOrderDrawsOneCardInTheGivenThreadNamingTheRunsAndChangesNothing(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	runs := e.batchRuns(3)
	n := len(e.cards.order)
	w := e.askBatch("carol", []string{runs[2], runs[0], runs[1]}, "  abandoned  ", starterThread)
	card := e.cardOf(w)
	if m := decode(t, w); m["kind"] != OrderCancelBatch || m["target"] != strings.Join(runs, ",") || !strings.Contains(m["message"].(string), "nothing changes until") {
		t.Fatalf("the answer: %v", m)
	}
	if len(e.cards.order) != n+1 {
		t.Fatalf("one card: %d -> %d", n, len(e.cards.order))
	}
	o := e.cards.orders[card]
	line := o.Spec["commands"].([]string)[0]
	if line != cancelBatchLine(runs, "abandoned") || !strings.HasPrefix(line, "cancel runs "+strings.Join(runs, ",")+" batch ") || len(strings.TrimPrefix(line, "cancel runs "+strings.Join(runs, ",")+" batch ")) != 12 {
		t.Fatalf("the canonical line over the sorted ids: %q", line)
	}
	if o.Channel != starterChannel || o.Root != starterThread || o.Spec["do"] != cancelBatchDoLang("en", runs, "abandoned") || o.TTL != e.p.cardTTL() {
		t.Fatalf("the card is in the thread given: %+v", o)
	}
	if strings.Join(o.To, ",") != "alice,carol,mallory" {
		t.Fatalf("addressed to the approvers and the one who asked for the runs by a button: %v", o.To)
	}
	for _, id := range runs {
		if !strings.Contains(strings.Join(o.Spec["steps"].([]string), "|"), id+" (roll, 9d)") {
			t.Errorf("the card names %s with its playbook and age: %v", id, o.Spec["steps"])
		}
		if r := e.run(id); r.Phase != PhaseRunning {
			t.Fatalf("the order changed run %s: %s", id, r.Phase)
		}
	}
	if ord, err := e.p.store.OrderOfCard(card); err != nil || ord.Kind != OrderCancelBatch || ord.By != "carol" || ord.Why != "abandoned" || ord.DoneAt != 0 {
		t.Fatalf("the order: %+v %v", ord, err)
	}
}

func TestBatchCardOfFiftyRunsFitsTheLimitsOfTheEdge(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	var runs []string
	for i := 0; i < maxCancelBatch; i++ {
		id := fmt.Sprintf("run-%012d", 1000+i)
		e.seedStale(id, 30*secDay)
		runs = append(runs, id)
	}
	card := e.cardOf(e.askBatch("carol", runs, strings.Repeat("x", maxCancelWhy), starterThread))
	spec := e.cards.orders[card].Spec
	steps := spec["steps"].([]string)
	if len([]rune(spec["do"].(string))) > maxConfirmDo || len([]rune(spec["why"].(string))) > maxConfirmWhy || len(steps) > 7 {
		t.Fatalf("limits: do %d why %d steps %d", len([]rune(spec["do"].(string))), len([]rune(spec["why"].(string))), len(steps))
	}
	for _, s := range steps {
		if len([]rune(s)) > 200 {
			t.Fatalf("a step is %d characters: %q", len([]rune(s)), s)
		}
	}
	if !strings.Contains(steps[len(steps)-1], "more") {
		t.Fatalf("the runs that did not fit are counted: %q", steps[len(steps)-1])
	}
	if got := spec["commands"].([]string)[0]; !strings.Contains(got, runs[49]) {
		t.Fatalf("every id is in the command line: %q", got)
	}
}

func TestBatchCardOrderRefusalsDrawNoCard(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	runs := e.batchRuns(2)
	over := "run-batch-over"
	e.seedStale(over, 9*secDay)
	if w := e.cancel(over, "carol", "yes", "done with it", "done with it", "bot-alice"); w.Code != http.StatusOK {
		t.Fatalf("setup: %d %s", w.Code, w.Body.String())
	}
	mirror := "run-batch-mirr"
	if _, err := e.p.store.AddRunEvents("roll", mirror, 1, "bot-alice", 100, []RunEvent{{Seq: 0, Ev: "start", Step: "0100-roll", TS: 1}}); err != nil {
		t.Fatal(err)
	}
	// a run mallory did not ask for: she may order a card for her own runs, not for this one
	e.seedStale("run-batch-foreign", 9*secDay)
	e.p.store.(*MemoryStore).runs["run-batch-foreign"].RequestedBy = "carol"
	e.srv.posts["bare"] = nil
	var many []string
	for i := 0; i <= maxCancelBatch; i++ {
		many = append(many, fmt.Sprintf("run-many-%04d", i))
	}
	post := func(body map[string]any, user string) *httptest.ResponseRecorder {
		return e.do("POST", "/api/v1/runs/cancel-batch/card", user, body)
	}
	cases := []struct {
		name string
		w    *httptest.ResponseRecorder
		want int
		say  string
	}{
		{"a person outside the approvers and the starters", e.askBatch("mallory", append(append([]string{}, runs...), "run-batch-foreign"), "why", starterThread), 403, "may not ask for a card that cancels run run-batch-foreign"},
		{"a bot", e.askBatch("bot-alice", runs, "why", starterThread), 403, "asked for by a person"},
		{"nobody logged in", e.askBatch("", runs, "why", starterThread), 401, ""},
		{"no run", e.askBatch("carol", []string{}, "why", starterThread), 400, "1 to 50"},
		{"fifty-one runs", e.askBatch("carol", many, "why", starterThread), 400, "1 to 50"},
		{"a run twice", e.askBatch("carol", []string{runs[0], runs[0]}, "why", starterThread), 400, "named twice"},
		{"a bad id", e.askBatch("carol", []string{runs[0], "BAD"}, "why", starterThread), 400, "bad run id"},
		{"a run that is not there", e.askBatch("carol", []string{runs[0], "run-nothere-001"}, "why", starterThread), 404, ""},
		{"a mirror run", e.askBatch("carol", []string{runs[0], mirror}, "why", starterThread), 409, "kept by the tool"},
		{"a run that is over", e.askBatch("carol", []string{runs[0], over}, "why", starterThread), 409, "over already"},
		{"an empty reason", e.askBatch("carol", runs, "   ", starterThread), 400, "1 to"},
		{"a reason with a line break", e.askBatch("carol", runs, "two\nlines", starterThread), 400, "1 to"},
		{"no thread", e.askBatch("carol", runs, "why", ""), 400, "needs a thread"},
		{"a thread that is not a post id", e.askBatch("carol", runs, "why", "not a post!"), 400, "not a post id"},
		{"a thread that is not in the chat", e.askBatch("carol", runs, "why", "nopost999"), 404, "no post"},
		{"a field the route does not know", post(map[string]any{"runs": runs, "why": "w", "thread": starterThread, "record": "r1"}, "carol"), 400, "names only"},
		{"no body", e.do("POST", "/api/v1/runs/cancel-batch/card", "carol", nil), 400, "names only"},
	}
	cards := len(e.cards.order)
	for _, c := range cases {
		if c.w.Code != c.want || !strings.Contains(c.w.Body.String(), c.say) {
			t.Errorf("%s: %d %s, want %d with %q", c.name, c.w.Code, c.w.Body.String(), c.want, c.say)
		}
	}
	if len(e.cards.order) != cards {
		t.Fatalf("no refusal drew a card: %d -> %d", cards, len(e.cards.order))
	}
	// the Confirmers of the server bound the asker like they bound the single cancel
	e.srv.settings["Confirmers"] = "alice"
	if w := e.askBatch("carol", runs, "why", starterThread); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "not among the confirmers") {
		t.Fatalf("a person who may not press is not asked for: %d %s", w.Code, w.Body.String())
	}
	if card := e.cardOf(e.askBatch("alice", runs, "why", starterThread)); strings.Join(e.cards.orders[card].To, ",") != "alice" {
		t.Fatalf("addressed to the confirmers among the approvers: %v", e.cards.orders[card].To)
	}
}

func TestBatchCardIsAddressedToThePeopleWhoMayConfirmEveryRunAsTheSingleCardIsPerRun(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	first := e.batchRuns(1)[0] // asked for by mallory's button, approvers alice and carol, the name is alice's
	// version 2 of the playbook is approved by someone else
	concept := strings.Replace(rollConcept, "Approvers: alice, carol", "Approvers: dave", 1)
	e.shareConceptText(fmt.Sprintf(concept, "", ""), "HOST=host-a\nTAG=v1\n")
	if e.n != 2 {
		t.Fatalf("version %d", e.n)
	}
	e.seedStale("run-batch-v2", 9*secDay)
	e.p.store.(*MemoryStore).runs["run-batch-v2"].Version = 2
	both := []string{first, "run-batch-v2"}
	// the one who asked for both runs by a button may press a card for each, so the batch is asked for as the single cards are
	card := e.cardOf(e.askBatch("mallory", both, "why", starterThread))
	if got := strings.Join(e.cards.orders[card].To, ","); got != "alice,mallory" {
		t.Fatalf("per run: approvers, the person the name belongs to, who asked by a button, the asker; then the intersection: %s", got)
	}
	e.advance(time.Duration(e.p.cardTTL()+1) * time.Second)
	if card := e.cardOf(e.askBatch("alice", both, "why", starterThread)); strings.Join(e.cards.orders[card].To, ",") != "alice,mallory" {
		t.Fatalf("the owner: %v", e.cards.orders[card].To)
	}
	e.advance(time.Duration(e.p.cardTTL()+1) * time.Second)
	if card := e.cardOf(e.askBatch("alice", []string{first}, "why", starterThread)); strings.Join(e.cards.orders[card].To, ",") != "alice,carol,mallory" {
		t.Fatalf("each batch on its own: %v", e.cards.orders[card].To)
	}
	// the Confirmers of the server bound the people the card is addressed to
	e.advance(time.Duration(e.p.cardTTL()+1) * time.Second)
	e.srv.settings["Confirmers"] = "alice"
	if card := e.cardOf(e.askBatch("alice", []string{first}, "why", starterThread)); strings.Join(e.cards.orders[card].To, ",") != "alice" {
		t.Fatalf("only the confirmers: %v", e.cards.orders[card].To)
	}
}

func TestBatchCardTheAskerMustBeInTheChannelOfTheThread(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	runs := e.batchRuns(2)
	n := len(e.cards.order)
	if w := e.askBatchOutside("carol", runs, "why", starterThread); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "not a member of the channel") || len(e.cards.order) != n {
		t.Fatalf("not in the channel: %d %s", w.Code, w.Body.String())
	}
	if w := e.askBatch("carol", runs, "why", starterThread); w.Code != http.StatusAccepted {
		t.Fatalf("a member: %d %s", w.Code, w.Body.String())
	}
}

func TestBatchCardRefusesARunWithNoThreadAsTheSingleCardDoes(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	runs := e.batchRuns(2)
	e.p.store.(*MemoryStore).runs[runs[1]].Thread = ""
	n := len(e.cards.order)
	if w := e.askBatch("carol", runs, "why", starterThread); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), runs[1]) || !strings.Contains(w.Body.String(), "no thread") || len(e.cards.order) != n {
		t.Fatalf("a run with no thread: %d %s", w.Code, w.Body.String())
	}
}

func TestBatchPressSkipsARunThatIsNotStaleAnyMoreAndNamesIt(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	runs := e.batchRuns(3)
	card := e.cardOf(e.askBatch("carol", runs, "abandoned", starterThread))
	e.p.store.(*MemoryStore).runs[runs[1]].LastAt = e.p.now().Unix() // a line came in after the card was ordered
	e.pressOrdered(card, "alice", "yes")
	if e.run(runs[0]).Phase != PhaseCancelled || e.run(runs[2]).Phase != PhaseCancelled || e.run(runs[1]).Phase != PhaseRunning {
		t.Fatalf("the run that lives again is left alone: %s %s %s", e.run(runs[0]).Phase, e.run(runs[1]).Phase, e.run(runs[2]).Phase)
	}
	if !e.said("Cancelled by @alice: 2 runs ("+runs[0]+", "+runs[2]+").") || !e.said("Skipped, they were over already or moving again: "+runs[1]+".") {
		t.Fatalf("the summary names it: %v", e.srv.sent[len(e.srv.sent)-1].Message)
	}
}

func TestBatchPressTellsEachRunsOwnThreadAsTheSingleCancelDoes(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	runs := e.batchRuns(2)
	card := e.cardOf(e.askBatch("carol", runs, "abandoned", starterThread))
	before := len(e.srv.sent)
	e.pressOrdered(card, "alice", "yes")
	for _, id := range runs {
		if !e.said("Run " + id + " was cancelled by @alice: abandoned") {
			t.Errorf("no post in the thread of %s", id)
		}
	}
	if len(e.srv.sent) != before+3 {
		t.Fatalf("one post for each run and the summary: %d -> %d", before, len(e.srv.sent))
	}
}

func TestBatchCardOneOpenCardPerBatchUntilItLapses(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	runs := e.batchRuns(2)
	card := e.cardOf(e.askBatch("carol", runs, "first", starterThread))
	n := len(e.cards.order)
	w := e.askBatch("alice", []string{runs[1], runs[0]}, "second", starterThread)
	if w.Code != http.StatusConflict || decode(t, w)["card"] != card || w.Header().Get("Retry-After") == "" || len(e.cards.order) != n {
		t.Fatalf("a second request for the same runs: %d %s", w.Code, w.Body.String())
	}
	if w := e.askBatch("carol", runs[:1], "other batch", starterThread); w.Code != http.StatusAccepted {
		t.Fatalf("another set of runs is its own: %d %s", w.Code, w.Body.String())
	}
	e.advance(time.Duration(e.p.cardTTL()+1) * time.Second)
	if w := e.askBatch("carol", runs, "third", starterThread); w.Code != http.StatusAccepted {
		t.Fatalf("after the lapse: %d %s", w.Code, w.Body.String())
	}
}

func TestBatchCardAFailedEdgeLeavesNoOrder(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	runs := e.batchRuns(2)
	e.cards.fail = http.ErrServerClosed
	if w := e.askBatch("carol", runs, "why", starterThread); w.Code != http.StatusBadGateway {
		t.Fatalf("edge down: %d %s", w.Code, w.Body.String())
	}
	e.cards.fail = nil
	if w := e.askBatch("carol", runs, "why", starterThread); w.Code != http.StatusAccepted {
		t.Fatalf("no order was left behind: %d %s", w.Code, w.Body.String())
	}
}

func TestBatchPressByAnApproverCancelsEachRunClosesTheCardAndSumsUpInOnePost(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	runs := e.batchRuns(3)
	card := e.cardOf(e.askBatch("carol", runs, "abandoned", starterThread))
	said := len(e.srv.sent)
	e.pressOrdered(card, "alice", "yes")
	for _, id := range runs {
		if r := e.run(id); r.Phase != PhaseCancelled {
			t.Fatalf("%s: %s", id, r.Phase)
		}
		evs, _ := e.p.store.RunEvents(id)
		last := evs[len(evs)-1]
		if last.Ev != "cancelled" || last.By != "alice" || last.Why != "abandoned" || last.Record == "" {
			t.Fatalf("the line of %s: %+v", id, last)
		}
	}
	if len(e.srv.sent) != said+len(runs)+1 || !e.said("Cancelled by @alice: 3 runs ("+strings.Join(runs, ", ")+").") {
		t.Fatalf("one post for each run and one that sums it up: %d -> %d", said, len(e.srv.sent))
	}
	if ord, _ := e.p.store.OrderOfCard(card); ord.DoneAt == 0 {
		t.Fatal("the order is finished: the card is closed")
	}
	e.pressOrdered(card, "carol", "yes") // a card gives one act
	if len(e.srv.sent) != said+len(runs)+1 || strings.Count(strings.Join(e.evs(runs[0]), ","), "cancelled") != 1 {
		t.Fatal("a second press does nothing")
	}
}

func TestBatchPressOfAPersonWhoMayCancelNoneOfTheRunsChangesNothingAndLeavesTheCardOpen(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	runs := e.batchRuns(2)
	for _, id := range runs { // nobody asked for them by a button now: mallory is nothing to them
		e.p.store.(*MemoryStore).runs[id].RequestedBy = "someone"
	}
	card := e.cardOf(e.askBatch("carol", runs, "why", starterThread))
	said := len(e.srv.sent)
	e.pressOrdered(card, "mallory", "yes")
	for _, id := range runs {
		if e.run(id).Phase != PhaseRunning {
			t.Fatalf("a press of a person who may not cancel them cancelled %s", id)
		}
	}
	if !e.said("That press was not taken") || len(e.srv.sent) != said+1 {
		t.Fatalf("the card answers the refused press once: %d -> %d", said, len(e.srv.sent))
	}
	if ord, _ := e.p.store.OrderOfCard(card); ord.DoneAt != 0 {
		t.Fatal("a refused press leaves the card open for a valid one")
	}
	e.pressOrdered(card, "alice", "yes")
	for _, id := range runs {
		if e.run(id).Phase != PhaseCancelled {
			t.Fatalf("then an approver's press: %s %s", id, e.run(id).Phase)
		}
	}
}

func TestBatchPressOfAPersonWhoMayCancelOnlyOneOfTheRunsIsRefused(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	a, b := "run-batch-a", "run-batch-b"
	e.seedStale(a, 9*secDay) // asked for by mallory's button
	e.seedStale(b, 9*secDay)
	e.p.store.(*MemoryStore).runs[b].RequestedBy = "dave"
	card := e.cardOf(e.askBatch("carol", []string{a, b}, "why", starterThread))
	e.pressOrdered(card, "mallory", "yes") // mallory may cancel a, not b
	if e.run(a).Phase != PhaseRunning || e.run(b).Phase != PhaseRunning {
		t.Fatal("one run of the two is not hers: nothing is cancelled")
	}
	if !e.said("That press was not taken") {
		t.Fatal("it says so")
	}
}

func TestBatchPressWithARecordOfAnotherCardIsRefusedAndNothingIsCancelled(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	runs := e.batchRuns(3)
	rec := func(ids []string, why string) string {
		line := cancelBatchLine(ids, why)
		text := e.headed("pbot", nil, "🛡 **Confirm: "+cancelBatchDoLang("en", ids, why)+"**\nReason shown\n\n**Commands:**\n```\n"+line+"\n```")
		return e.press(e.card(cardOpts{text: text, block: line, requester: "pbot"}), pressOpts{user: "alice", requester: "pbot", block: []any{line}}).Id
	}
	good := rec(runs[:2], "why")
	send := func(sender, record string, ids []string, why string) int {
		return e.do("POST", "/api/v1/runs/cancel-batch", sender, map[string]any{"record": record, "runs": ids, "why": why}).Code
	}
	for name, code := range map[string]int{
		"more runs than the card named":   send("pbot", good, runs, "why"),
		"other runs than the card named":  send("pbot", good, runs[1:], "why"),
		"another reason than the card's":  send("pbot", good, runs[:2], "another"),
		"a record that is not there":      send("pbot", "nonesuch", runs[:2], "why"),
		"a person calling the route":      send("alice", good, runs[:2], "why"),
		"another bot's call of the route": send("bot-alice", good, runs[:2], "why"),
		"a card that a bot asked for": send("pbot", func() string {
			e.t.Helper()
			return e.press(e.card(cardOpts{text: e.headed("bot-alice", nil, "🛡 **Confirm: "+cancelBatchDoLang("en", runs[:2], "why")+"**\nx\n\n**Commands:**\n```\n"+cancelBatchLine(runs[:2], "why")+"\n```"), block: cancelBatchLine(runs[:2], "why")}), pressOpts{user: "alice", block: []any{cancelBatchLine(runs[:2], "why")}}).Id
		}(), runs[:2], "why"),
		"a record of a no": send("pbot", func() string {
			return e.press(e.card(cardOpts{text: e.headed("pbot", nil, "🛡 **Confirm: "+cancelBatchDoLang("en", runs[:2], "why")+"**\nx\n\n**Commands:**\n```\n"+cancelBatchLine(runs[:2], "why")+"\n```"), block: cancelBatchLine(runs[:2], "why"), requester: "pbot"}), pressOpts{user: "alice", answer: "no", requester: "pbot", block: []any{cancelBatchLine(runs[:2], "why")}}).Id
		}(), runs[:2], "why"),
	} {
		if code == http.StatusOK {
			t.Errorf("%s: taken", name)
		}
	}
	for _, id := range runs {
		if e.run(id).Phase != PhaseRunning {
			t.Fatalf("%s was cancelled by a press that was refused", id)
		}
	}
	if code := send("pbot", good, runs[:2], "why"); code != http.StatusOK {
		t.Fatalf("the right record cancels them: %d", code)
	}
	if e.run(runs[0]).Phase != PhaseCancelled || e.run(runs[2]).Phase != PhaseRunning {
		t.Fatal("exactly the runs of the card")
	}
}

func TestBatchPressSkipsARunThatEndedMeanwhileAndNamesIt(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	runs := e.batchRuns(3)
	card := e.cardOf(e.askBatch("carol", runs, "abandoned", starterThread))
	if w := e.cancel(runs[1], "carol", "yes", "other way", "other way", "bot-alice"); w.Code != http.StatusOK {
		t.Fatalf("setup: %d %s", w.Code, w.Body.String())
	}
	e.pressOrdered(card, "alice", "yes")
	if e.run(runs[0]).Phase != PhaseCancelled || e.run(runs[2]).Phase != PhaseCancelled {
		t.Fatal("the others are cancelled")
	}
	evs, _ := e.p.store.RunEvents(runs[1])
	if got := e.evs(runs[1]); strings.Count(strings.Join(got, ","), "cancelled") != 1 || evs[len(evs)-1].Why != "other way" {
		t.Fatalf("the run that ended keeps its own end: %v", got)
	}
	if !e.said("Cancelled by @alice: 2 runs ("+runs[0]+", "+runs[2]+").") || !e.said("Skipped, they were over already or moving again: "+runs[1]+".") {
		t.Fatalf("the post names the skipped run: %v", e.srv.sent[len(e.srv.sent)-1].Message)
	}
	if ord, _ := e.p.store.OrderOfCard(card); ord.DoneAt == 0 {
		t.Fatal("the card is closed")
	}
}

func TestBatchPressWhenEveryRunEndedMeanwhileChangesNothingAndEndsTheOrder(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	runs := e.batchRuns(2)
	card := e.cardOf(e.askBatch("carol", runs, "why", starterThread))
	for _, id := range runs {
		if w := e.cancel(id, "carol", "yes", "other way", "other way", "bot-alice"); w.Code != http.StatusOK {
			t.Fatalf("setup: %d %s", w.Code, w.Body.String())
		}
	}
	e.pressOrdered(card, "alice", "yes")
	if !e.said("Nothing was changed: ") {
		t.Fatal("it says nothing was changed")
	}
	if ord, _ := e.p.store.OrderOfCard(card); ord.DoneAt == 0 {
		t.Fatal("the order is ended")
	}
}

func TestBatchPressOfNoChangesNothingAndLetsAnotherCardBeAsked(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	runs := e.batchRuns(2)
	card := e.cardOf(e.askBatch("carol", runs, "why", starterThread))
	e.pressOrdered(card, "alice", "no")
	for _, id := range runs {
		if e.run(id).Phase != PhaseRunning {
			t.Fatal("a no cancels nothing")
		}
	}
	if !e.said("Declined: nothing was changed") {
		t.Fatal("it says so")
	}
	if w := e.askBatch("carol", runs, "again", starterThread); w.Code != http.StatusAccepted {
		t.Fatalf("a new card: %d %s", w.Code, w.Body.String())
	}
}

func TestBatchAPersonCannotCancelByCallingTheRoute(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	runs := e.batchRuns(1)
	if w := e.do("POST", "/api/v1/runs/cancel-batch", "carol", map[string]any{"record": "x", "runs": runs, "why": "w"}); w.Code != http.StatusForbidden {
		t.Fatalf("by a person: %d %s", w.Code, w.Body.String())
	}
	if e.run(runs[0]).Phase != PhaseRunning {
		t.Fatal("nothing changed")
	}
}

// a store that cannot write the cancel of one run
type transitFails struct {
	Store
	id string
}

func (t *transitFails) Transit(id, lock string, at int64, decide func(TransitCtx) (Transition, error)) (Run, []RunEvent, error) {
	if id == t.id {
		return Run{}, nil, fmt.Errorf("store down")
	}
	return t.Store.Transit(id, lock, at, decide)
}

func TestBatchPressThatFailsHalfWayNamesTheRunsCancelledBeforeTheError(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	runs := e.batchRuns(3)
	card := e.cardOf(e.askBatch("carol", runs, "abandoned", starterThread))
	e.p.store = &transitFails{Store: e.p.store, id: runs[1]}
	e.pressOrdered(card, "alice", "yes")
	if !e.said("storage error after cancelling "+runs[0]) || e.said("storage error after cancelling "+runs[0]+", "+runs[1]) {
		t.Fatalf("the card says what was cancelled before the error: %v", e.srv.sent)
	}
	if e.said(runs[2] + " was cancelled") {
		t.Fatalf("nothing after the failure was cancelled")
	}
}
