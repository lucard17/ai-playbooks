package main

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

// A run under way is re-agreed to a newer version when the steps done or in hand are the same (D57): the card is ordered in the run's
// thread by the plugin's bot, the press of an approver moves the run, and the marks of the same steps stay.

const reagreeHead = `# Playbook: roll a release
Goal: the release runs on the host
Approvers: alice, carol

## Proposal
**Why.** w
**What changes.** c
**What does not change.** n
**Risks.** r
**Rollback.** b

` + "```playbook" + `
`

const (
	reagreeStepRoll = `step 0100-roll
  who:     alice-builder
  say:     Roll the release
  do       roll the release
  ensure   ` + "`check`" + ` exits 0
  else     stop
`
	reagreeStepRollConfirm = `step 0100-roll confirm
  who:     alice-builder
  say:     Roll the release
  do       roll the release
  ensure   ` + "`check`" + ` exits 0
  else     stop
`
	reagreeStepTail = `step 0220-tail
  who:     alice-builder
  after:   0210-check
  say:     Finish the release
  do       finish the release
  ensure   ` + "`check`" + ` exits 0
  else     stop
`
	reagreeStepCheck = `step 0210-check
  who:     alice-builder
  after:   0100-roll
  say:     Check the release
  do       check the release
  ensure   ` + "`check`" + ` exits 0
  else     stop
`
	reagreeStepExtra = `step 0230-extra
  who:     alice-builder
  after:   0210-check
  say:     Extra work
  do       extra work
  ensure   ` + "`check`" + ` exits 0
  else     stop
`
)

func reagreePlain(steps ...string) string {
	return reagreeHead + strings.Join(steps, "\n") + "```\n"
}

// shareReagree shares the plan text as the plan of `roll`.
func (e *trigEnv) shareReagree(text string) {
	e.t.Helper()
	w := e.do("POST", "/api/v1/playbooks/"+e.name+"/versions", "bot-alice", map[string]any{"text": text, "structure": "{}",
		"files": []map[string]any{file("plan", "plan.md", text)}})
	if w.Code != http.StatusCreated && w.Code != http.StatusOK {
		e.t.Fatalf("share: %d %s", w.Code, w.Body.String())
	}
	e.refresh()
}

// newReagreeEnv shares and agrees version 1 of `roll` with the three steps 0100-roll, 0210-check and 0220-tail. After 0100-roll is
// done the run is still running: 0210-check is in hand and 0220-tail waits for it (pending, not touched).
func newReagreeEnv(t *testing.T) *trigEnv {
	e := newTrigEnv(t)
	e.shareReagree(reagreePlain(reagreeStepRoll, reagreeStepCheck, reagreeStepTail))
	e.agreeLatest()
	return e
}

// reagreeRunning asks for a run of `roll` as alice and presses go as carol: the run is running on version 1.
func (e *trigEnv) reagreeRunning() string {
	e.t.Helper()
	id := e.requested("alice", nil)
	e.pressGo(id, "carol", "yes")
	if r := e.run(id); r.Phase != PhaseRunning || r.Version != 1 {
		e.t.Fatalf("the run is not running on version 1: %+v", r)
	}
	return id
}

// reacteerDone marks step 0100-roll started and done by its actor.
func (e *trigEnv) reagreeDone(id, actor string) {
	e.t.Helper()
	for _, b := range []map[string]any{
		{"ev": "start", "step": "0100-roll", "sid": "s1"},
		{"ev": "done", "step": "0100-roll", "sid": "s1", "proof": "`check` exits 0"},
	} {
		if w := e.do("POST", "/api/v1/runs/"+id+"/marks", actor, b); w.Code != http.StatusOK {
			e.t.Fatalf("mark %v: %d %s", b, w.Code, w.Body.String())
		}
	}
}

// pressReagree presses a card the plugin ordered as `user`; the edge writes the record, the plugin reads it from its hook.
func (e *trigEnv) pressReagree(card, user, answer string) *model.Post {
	e.t.Helper()
	o, ok := e.cards.orders[card]
	if !ok {
		e.t.Fatalf("%s is not a card the plugin ordered", card)
	}
	line := o.Spec["commands"].([]string)[0]
	post := e.srv.posts[card]
	e.advance(time.Second)
	rec := e.press(post, pressOpts{user: user, answer: answer, requester: "pbot", id: o.ID, block: []any{line}, at: e.p.now().UnixMilli()})
	if e.inCard {
		e.p.MessageHasBeenUpdated(nil, post, nil)
	} else {
		e.p.MessageHasBeenPosted(nil, rec)
	}
	return rec
}

// giveStepGo gives the person's go for a Confirm step of the run: an approver's press on the act's card, sent as the actor's bot.
func (e *trigEnv) giveStepGo(id, step string) {
	e.t.Helper()
	line := markLine(id, step, "go")
	text := e.headed("bot-alice", nil, "🛡 **Confirm: do the step"+markTitleSuffix(id, step)+"**\nRead the playbook\n\n**Commands:**\n```\n"+line+"\n```")
	card := e.card(cardOpts{text: text, block: line})
	rec := e.press(card, pressOpts{user: "alice", block: []any{line}})
	w := e.do("POST", "/api/v1/runs/"+id+"/marks", "bot-alice", map[string]any{"ev": "go", "step": step, "sid": "g1", "record": rec.Id})
	if w.Code != http.StatusOK {
		e.t.Fatalf("the go of step %s: %d %s", step, w.Code, w.Body.String())
	}
}

// addPlaybookStep puts a step block before the closing fence of a playbook text.
func addPlaybookStep(text, block string) string {
	i := strings.LastIndex(text, "```\n")
	if i < 0 {
		return text
	}
	return text[:i] + block + "\n" + text[i:]
}

func TestReagreeAVersionChangeAfterDoneStepsOrdersTheCardInTheRunThread(t *testing.T) {
	e := newReagreeEnv(t)
	id := e.reagreeRunning()
	e.reagreeDone(id, "bot-alice")
	beforeCards := len(e.cards.order)
	e.shareReagree(reagreePlain(reagreeStepRoll, reagreeStepCheck, reagreeStepExtra)) // same 0100-roll and 0210-check; 0220-tail replaced by 0230-extra
	digest2 := e.digest
	if len(e.cards.order) != beforeCards+1 {
		t.Fatalf("one re-agreement card is ordered: %v -> %v", beforeCards, e.cards.order)
	}
	card := e.cards.order[len(e.cards.order)-1]
	o := e.cards.orders[card]
	run := e.run(id)
	if o.Root != run.Thread || o.Channel != run.Channel {
		t.Fatalf("the card is in the run's thread: %+v (thread %s, channel %s)", o, run.Thread, run.Channel)
	}
	if strings.Join(o.To, ",") != "alice,carol" || strings.Join(o.Mention, ",") != "alice,carol" {
		t.Fatalf("addressed to the approvers: to %v, mention %v", o.To, o.Mention)
	}
	if o.Spec["do"] != reagreeDo(id, "roll", 2) {
		t.Fatalf("do: %v", o.Spec["do"])
	}
	if got := o.Spec["commands"].([]string)[0]; got != reagreeLine(id, "roll", 2, digest2) {
		t.Fatalf("command line: %q", got)
	}
	if ttl, _ := o.Spec["ttl"].(int); ttl <= 0 {
		t.Fatalf("the card has a life: %v", o.Spec["ttl"])
	}
	v := decode(t, e.do("GET", "/api/v1/runs/"+id, "bob", nil))
	if v["version"] != 1.0 || v["reagree_card"] != card {
		t.Fatalf("before the press: version %v, reagree_card %v", v["version"], v["reagree_card"])
	}
	w := e.do("POST", "/api/v1/runs/"+id+"/marks", "bot-alice", map[string]any{"ev": "start", "step": "0210-check", "sid": "s2"})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "agreement-ended") ||
		!strings.Contains(w.Body.String(), "a card to agree version 2 for this run is in its thread") {
		t.Fatalf("a mark before the press: %d %s", w.Code, w.Body.String())
	}
	if len(e.cards.order) != beforeCards+1 {
		t.Fatalf("the open card is kept, no second card: %v", e.cards.order)
	}
	rec := e.pressReagree(card, "alice", "yes")
	run = e.run(id)
	if run.Version != 2 || run.Digest != digest2 || run.Reagreed != digest2 || run.Phase != PhaseRunning {
		t.Fatalf("the run moved to version 2: %+v", run)
	}
	evs, _ := e.p.store.RunEvents(id)
	var re *RunEvent
	for i := range evs {
		if evs[i].Ev == "reagreed" {
			re = &evs[i]
		}
	}
	if re == nil || re.By != "alice" || re.Record != rec.Id || re.SHA != digest2 || re.Value != "2" {
		t.Fatalf("the reagreed line: %+v (record %s)", re, rec.Id)
	}
	v = decode(t, e.do("GET", "/api/v1/runs/"+id, "bob", nil))
	if v["reagree_card"] != nil || v["current_step"] != "0210-check" || v["state"] != "running" {
		t.Fatalf("after the press: card %v, current %v, state %v", v["reagree_card"], v["current_step"], v["state"])
	}
	marks := map[string]string{}
	for _, x := range v["steps"].([]any) {
		st := x.(map[string]any)
		marks[st["num"].(string)] = st["mark"].(string)
	}
	if marks["0100-roll"] != "done" {
		t.Fatalf("the done mark stays: %v", marks)
	}
	foundLabel := false
	for _, x := range v["timeline"].([]any) {
		m := x.(map[string]any)
		label, _ := m["label"].(string)
		if strings.Contains(label, "run re-agreed to version 2") && strings.Contains(label, "alice") {
			foundLabel = true
		}
	}
	if !foundLabel {
		t.Fatalf("the timeline shows the re-agreement: %v", v["timeline"])
	}
	if w := e.do("POST", "/api/v1/runs/"+id+"/marks", "bot-alice", map[string]any{"ev": "start", "step": "0210-check", "sid": "s2"}); w.Code != http.StatusOK {
		t.Fatalf("a mark after the move: %d %s", w.Code, w.Body.String())
	}
}

func TestReagreeRefusedWhenADoneStepChanged(t *testing.T) {
	e := newReagreeEnv(t)
	id := e.reagreeRunning()
	e.reagreeDone(id, "bot-alice")
	before := len(e.cards.order)
	changed := strings.Replace(reagreeStepRoll, "roll the release", "roll the release now", 1)
	e.shareReagree(reagreePlain(changed, reagreeStepCheck, reagreeStepTail))
	if len(e.cards.order) != before {
		t.Fatalf("no card when a done step changed: %v", e.cards.order)
	}
	w := e.do("POST", "/api/v1/runs/"+id+"/marks", "bot-alice", map[string]any{"ev": "start", "step": "0210-check", "sid": "s2"})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "agreement-ended") || strings.Contains(w.Body.String(), "a card to agree") {
		t.Fatalf("the mark is refused as before, with no card hint: %d %s", w.Code, w.Body.String())
	}
	if r := e.run(id); r.Version != 1 {
		t.Fatalf("the run stays on version 1: %+v", r)
	}
}

func TestReagreeRefusedWhenTheStepInHandChanged(t *testing.T) {
	e := newReagreeEnv(t)
	id := e.reagreeRunning()
	v := decode(t, e.do("GET", "/api/v1/runs/"+id, "bob", nil))
	if v["current_step"] != "0100-roll" {
		t.Fatalf("the step in hand before any mark: %v", v["current_step"])
	}
	before := len(e.cards.order)
	changed := strings.Replace(reagreeStepRoll, "roll the release", "roll the release now", 1)
	e.shareReagree(reagreePlain(changed, reagreeStepCheck, reagreeStepTail))
	if len(e.cards.order) != before {
		t.Fatalf("no card when the step in hand changed: %v", e.cards.order)
	}
}

func TestReagreeAllowsChangedPendingSteps(t *testing.T) {
	e := newReagreeEnv(t)
	id := e.reagreeRunning()
	e.reagreeDone(id, "bot-alice")
	before := len(e.cards.order)
	changedTail := strings.Replace(reagreeStepTail, "finish the release", "finish the release now", 1)
	e.shareReagree(reagreePlain(reagreeStepRoll, reagreeStepCheck, changedTail, reagreeStepExtra))
	if len(e.cards.order) != before+1 {
		t.Fatalf("a card when only pending steps changed: %v", e.cards.order)
	}
	card := e.cards.order[len(e.cards.order)-1]
	if e.cards.orders[card].Spec["do"] != reagreeDo(id, "roll", 2) {
		t.Fatalf("the card is for version 2: %v", e.cards.orders[card].Spec)
	}
}

func TestReagreeAPressOfSomeoneWhoMayNotIsNotTaken(t *testing.T) {
	e := newReagreeEnv(t)
	id := e.reagreeRunning()
	e.reagreeDone(id, "bot-alice")
	e.shareReagree(reagreePlain(reagreeStepRoll, reagreeStepCheck))
	card := e.cards.order[len(e.cards.order)-1]
	e.pressReagree(card, "mallory", "yes")
	if r := e.run(id); r.Version != 1 || r.Reagreed != "" {
		t.Fatalf("a press of someone who may not moves nothing: %+v", r)
	}
	if !e.said("That press was not taken") || !e.said("not among the approvers") {
		t.Fatal("the card says the press was not taken")
	}
	if o, err := e.p.store.OpenReagree(id, e.p.now().Unix()); err != nil || o.Card != card {
		t.Fatalf("the card stays open: %+v %v", o, err)
	}
	e.pressReagree(card, "alice", "yes")
	if r := e.run(id); r.Version != 2 {
		t.Fatalf("an approver's press moves the run: %+v", r)
	}
}

func TestReagreeDeclineLeavesTheRunOnItsVersion(t *testing.T) {
	e := newReagreeEnv(t)
	id := e.reagreeRunning()
	e.reagreeDone(id, "bot-alice")
	e.shareReagree(reagreePlain(reagreeStepRoll, reagreeStepCheck))
	card := e.cards.order[len(e.cards.order)-1]
	rec := e.pressReagree(card, "carol", "no")
	r := e.run(id)
	if r.Version != 1 || r.Reagreed != "" {
		t.Fatalf("a decline leaves the run on version 1: %+v", r)
	}
	if o, err := e.p.store.ReagreeOfCard(card); err != nil || o.DoneAt == 0 {
		t.Fatalf("the card is finished: %+v %v", o, err)
	}
	if _, err := e.p.store.OpenReagree(id, e.p.now().Unix()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("the card is not open any more: %v", err)
	}
	if !e.said("stays on version 1") || !e.said("declined by @carol") || !e.said("A new run is needed for version 2") {
		t.Fatal("the card says the run stays on version 1")
	}
	e.p.MessageHasBeenPosted(nil, rec)   // the same record again
	e.pressReagree(card, "alice", "yes") // and a new press on the finished card
	if r := e.run(id); r.Version != 1 || r.Reagreed != "" {
		t.Fatalf("a press on the finished card changes nothing: %+v", r)
	}
}

func TestReagreeCardIsOrderedAgainWhenTheLastOneLapsed(t *testing.T) {
	e := newReagreeEnv(t)
	id := e.reagreeRunning()
	e.reagreeDone(id, "bot-alice")
	e.shareReagree(reagreePlain(reagreeStepRoll, reagreeStepCheck))
	first := e.cards.order[len(e.cards.order)-1]
	before := len(e.cards.order)
	e.advance(3 * time.Hour) // past CardTTLHours (2h)
	w := e.do("POST", "/api/v1/runs/"+id+"/marks", "bot-alice", map[string]any{"ev": "start", "step": "0210-check", "sid": "s2"})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "agreement-ended") {
		t.Fatalf("the mark is refused while the card is wanted: %d %s", w.Code, w.Body.String())
	}
	if len(e.cards.order) != before+1 {
		t.Fatalf("a fresh card is ordered after the lapse: %v", e.cards.order)
	}
	second := e.cards.order[len(e.cards.order)-1]
	if second == first || e.cards.orders[second].Spec["do"] != reagreeDo(id, "roll", 2) {
		t.Fatalf("the new card is for version 2: %s %v", second, e.cards.orders[second].Spec)
	}
	v := decode(t, e.do("GET", "/api/v1/runs/"+id, "bob", nil))
	if v["reagree_card"] != second {
		t.Fatalf("the page names the new card: %v", v["reagree_card"])
	}
	if row, err := e.p.store.OpenReagree(id, e.p.now().Unix()); err != nil || row.Card != second {
		t.Fatalf("the open card is the new one: %+v %v", row, err)
	}
}

const (
	reagreeConceptCheck = `step 0210-check
  who:     alice-builder
  after:   0100-roll
  say:     Check the release
  do       check ${TAG} on ${HOST}
  ensure   ` + "`check ${HOST}`" + ` exits 0
  else     stop
`
	reagreeConceptTail = `step 0220-tail
  who:     alice-builder
  after:   0210-check
  say:     Finish the release
  do       finish ${TAG} on ${HOST}
  ensure   ` + "`check ${HOST}`" + ` exits 0
  else     stop
`
	reagreeConceptExtra = `step 0230-extra
  who:     alice-builder
  after:   0210-check
  say:     Extra work
  do       extra ${TAG} on ${HOST}
  ensure   ` + "`check ${HOST}`" + ` exits 0
  else     stop
`
)

// shareReagreeConcept shares the concept `roll` with the standing agreement header and the extra steps appended to its plan.
func shareReagreeConcept(e *trigEnv, steps ...string) {
	concept := fmt.Sprintf(rollConcept, "Go: none", "")
	for _, s := range steps {
		concept = addPlaybookStep(concept, s)
	}
	e.shareConceptText(concept, "HOST=host-a\nTAG=v1\n")
}

func TestReagreeOfAConceptRunWhoseStandingAgreementWasWithdrawn(t *testing.T) {
	e := newTrigEnv(t)
	shareReagreeConcept(e, reagreeConceptCheck, reagreeConceptTail)
	if w := e.giveStanding("alice"); w.Code != http.StatusCreated {
		t.Fatalf("standing: %d %s", w.Code, w.Body.String())
	}
	id := e.requested("bot-alice", okValues)
	if r := e.run(id); r.Phase != PhaseRunning {
		t.Fatalf("the concept run starts at once: %+v", r)
	}
	e.reagreeDone(id, "bot-alice")
	changedTail := strings.Replace(reagreeConceptTail, "finish ${TAG}", "finish ${TAG} now", 1)
	before := len(e.cards.order)
	shareReagreeConcept(e, reagreeConceptCheck, changedTail, reagreeConceptExtra)
	digest2 := e.digest
	if len(e.cards.order) != before+1 {
		t.Fatalf("one re-agreement card is ordered: %v", e.cards.order)
	}
	card := e.cards.order[len(e.cards.order)-1]
	w := e.do("POST", "/api/v1/runs/"+id+"/marks", "bot-alice", map[string]any{"ev": "start", "step": "0100-roll", "sid": "s2"})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "standing agreement") || !strings.Contains(w.Body.String(), "withdrawn") ||
		!strings.Contains(w.Body.String(), "a card to agree version 2 for this run is in its thread") {
		t.Fatalf("the withdrawn standing agreement refuses the mark and names the card: %d %s", w.Code, w.Body.String())
	}
	e.pressReagree(card, "alice", "yes")
	r := e.run(id)
	if r.Version != 2 || r.Reagreed != digest2 {
		t.Fatalf("the run moved to version 2: %+v", r)
	}
	v := decode(t, e.do("GET", "/api/v1/runs/"+id, "bob", nil))
	marks := map[string]string{}
	for _, x := range v["steps"].([]any) {
		st := x.(map[string]any)
		marks[st["num"].(string)] = st["mark"].(string)
	}
	if marks["0100-roll"] != "done" {
		t.Fatalf("the done mark stays: %v", marks)
	}
	if w := e.do("POST", "/api/v1/runs/"+id+"/marks", "bot-alice", map[string]any{"ev": "start", "step": "0210-check", "sid": "s2"}); w.Code != http.StatusOK {
		t.Fatalf("a mark after the move: %d %s", w.Code, w.Body.String())
	}
}

func TestReagreeNotOfferedForAFinishedOrStoppedRun(t *testing.T) {
	for _, ending := range []string{"finished", "stopped"} {
		t.Run(ending, func(t *testing.T) {
			e := newTrigEnv(t)
			e.shareReagree(reagreePlain(reagreeStepRoll))
			e.agreeLatest()
			id := e.requested("alice", nil)
			e.pressGo(id, "carol", "yes")
			if ending == "finished" {
				e.reagreeDone(id, "bot-alice")
				if r := e.run(id); r.Phase != "finished" {
					t.Fatalf("the run is finished: %+v", r)
				}
			} else {
				w := e.do("POST", "/api/v1/runs/"+id+"/marks", "bot-alice", map[string]any{"ev": "stop", "step": "0100-roll", "sid": "s1", "why": "stop it"})
				if w.Code != http.StatusOK {
					t.Fatalf("stop: %d %s", w.Code, w.Body.String())
				}
				if r := e.run(id); r.Phase != "stopped" {
					t.Fatalf("the run is stopped: %+v", r)
				}
			}
			before := len(e.cards.order)
			e.shareReagree(reagreePlain(strings.Replace(reagreeStepRoll, "roll the release", "roll the release now", 1)))
			if len(e.cards.order) != before {
				t.Fatalf("no card for a run that is over: %v", e.cards.order)
			}
		})
	}
}

func TestReagreeStaleCardIsClosedWhenANewerVersionArrives(t *testing.T) {
	e := newReagreeEnv(t)
	id := e.reagreeRunning()
	e.reagreeDone(id, "bot-alice")
	e.shareReagree(reagreePlain(reagreeStepRoll, reagreeStepCheck))
	oldCard := e.cards.order[len(e.cards.order)-1]
	before := len(e.cards.order)
	e.shareReagree(reagreePlain(reagreeStepRoll, reagreeStepCheck, reagreeStepExtra)) // version 3: the same 0100 and 0210, another pending step
	digest3 := e.digest
	if len(e.cards.order) != before+1 {
		t.Fatalf("a new card is ordered for version 3: %v", e.cards.order)
	}
	newCard := e.cards.order[len(e.cards.order)-1]
	if newCard == oldCard {
		t.Fatal("the card of version 2 is not the card of version 3")
	}
	closed := false
	for _, c := range e.cards.closed {
		if c == oldCard {
			closed = true
		}
	}
	if !closed {
		t.Fatalf("the card of version 2 is closed: %v", e.cards.closed)
	}
	if row, err := e.p.store.ReagreeOfCard(oldCard); err != nil || row.DoneAt == 0 {
		t.Fatalf("the card of version 2 is finished: %+v %v", row, err)
	}
	o := e.cards.orders[newCard]
	if o.Spec["do"] != reagreeDo(id, "roll", 3) || o.Spec["commands"].([]string)[0] != reagreeLine(id, "roll", 3, digest3) {
		t.Fatalf("the new card names version 3: %v", o.Spec)
	}
	e.pressReagree(oldCard, "alice", "yes")
	if r := e.run(id); r.Version != 1 || r.Reagreed != "" {
		t.Fatalf("a press on the finished card changes nothing: %+v", r)
	}
}

func TestReagreeRunStaysOnItsAgreedVersionAfterALaterVersion(t *testing.T) {
	e := newReagreeEnv(t)
	id := e.reagreeRunning()
	e.reagreeDone(id, "bot-alice")
	e.shareReagree(reagreePlain(reagreeStepRoll, reagreeStepCheck))
	digest2 := e.digest
	card := e.cards.order[len(e.cards.order)-1]
	e.pressReagree(card, "alice", "yes")
	if r := e.run(id); r.Version != 2 || r.Reagreed != digest2 {
		t.Fatalf("the run is on version 2: %+v", r)
	}
	before := len(e.cards.order)
	e.shareReagree(reagreePlain(reagreeStepRoll, reagreeStepCheck, reagreeStepExtra)) // version 3 adds a pending step
	if len(e.cards.order) != before {
		t.Fatalf("no card after a later version: %v", e.cards.order)
	}
	r := e.run(id)
	if r.Version != 2 || r.Reagreed != digest2 {
		t.Fatalf("the run keeps its agreed version: %+v", r)
	}
	v := decode(t, e.do("GET", "/api/v1/runs/"+id, "bob", nil))
	if v["state"] != "running" || v["status"] == "changed" || v["current_step"] != "0210-check" {
		t.Fatalf("the run reads as running on version 2: state %v status %v current %v", v["state"], v["status"], v["current_step"])
	}
	marks := map[string]string{}
	for _, x := range v["steps"].([]any) {
		st := x.(map[string]any)
		marks[st["num"].(string)] = st["mark"].(string)
	}
	if marks["0100-roll"] != "done" {
		t.Fatalf("the done mark stays: %v", marks)
	}
	if w := e.do("POST", "/api/v1/runs/"+id+"/marks", "bot-alice", map[string]any{"ev": "start", "step": "0210-check", "sid": "s2"}); w.Code != http.StatusOK {
		t.Fatalf("a mark of the run passes: %d %s", w.Code, w.Body.String())
	}
}

func TestReagreeAConfirmStepAsksItsGoAgainAfterTheMove(t *testing.T) {
	e := newTrigEnv(t)
	e.shareReagree(reagreePlain(reagreeStepRollConfirm, reagreeStepCheck))
	e.agreeLatest()
	id := e.requested("alice", nil)
	e.pressGo(id, "carol", "yes")
	e.giveStepGo(id, "0100-roll")
	before := len(e.cards.order)
	changedCheck := strings.Replace(reagreeStepCheck, "check the release", "check the release twice", 1)
	e.shareReagree(reagreePlain(reagreeStepRollConfirm, changedCheck))
	if len(e.cards.order) != before+1 {
		t.Fatalf("one re-agreement card is ordered: %v", e.cards.order)
	}
	card := e.cards.order[len(e.cards.order)-1]
	e.pressReagree(card, "alice", "yes")
	if r := e.run(id); r.Version != 2 {
		t.Fatalf("the run moved to version 2: %+v", r)
	}
	w := e.do("POST", "/api/v1/runs/"+id+"/marks", "bot-alice", map[string]any{"ev": "start", "step": "0100-roll", "sid": "s1"})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "needs the person's go at its start") {
		t.Fatalf("the go of the step does not carry over: %d %s", w.Code, w.Body.String())
	}
	if m := decode(t, w); m["reason"] != "go" {
		t.Fatalf("reason: %v", m["reason"])
	}
}

func TestReagreeNeedsConfirmersForAGitPlaybook(t *testing.T) {
	g := newGitEnv(t)
	twoSteps := reagreePlain(reagreeStepRoll, reagreeStepCheck, reagreeStepTail)
	c1 := g.commit(sh(1), ftree{}.put("ops/rollout/backend/plan.md", twoSteps), "")
	g.mustPush(c1)
	g.agree(1)
	id := g.asked()
	g.pressGo(id, "carol", "yes")
	g.reagreeDone(id, "bot-alice")
	reagreeCards := func() []string {
		var out []string
		for _, card := range g.cards.order {
			if do, _ := g.cards.orders[card].Spec["do"].(string); strings.HasPrefix(do, "agree to run ") {
				out = append(out, card)
			}
		}
		return out
	}
	delete(g.srv.settings, "Confirmers")
	g.advance(time.Minute)
	changedTail := strings.Replace(reagreeStepTail, "finish the release", "finish the release now", 1)
	c2 := g.commit(sh(2), ftree{}.put("ops/rollout/backend/plan.md", reagreePlain(reagreeStepRoll, reagreeStepCheck, changedTail)), c1)
	g.mustPush(c2)
	if len(g.versions("backend")) != 2 {
		t.Fatalf("version 2 is imported: %d", len(g.versions("backend")))
	}
	if cards := reagreeCards(); len(cards) != 0 {
		t.Fatalf("a git playbook with no Confirmers gets no re-agreement card: %v", cards)
	}
	g.srv.settings["Confirmers"] = "alice,carol"
	g.advance(time.Minute)
	changedAgain := strings.Replace(reagreeStepTail, "finish the release", "finish the release again", 1)
	c3 := g.commit(sh(3), ftree{}.put("ops/rollout/backend/plan.md", reagreePlain(reagreeStepRoll, reagreeStepCheck, changedAgain)), c2)
	g.mustPush(c3)
	vs := g.versions("backend")
	if len(vs) != 3 {
		t.Fatalf("version 3 is imported: %d", len(vs))
	}
	cards := reagreeCards()
	if len(cards) != 1 {
		t.Fatalf("with Confirmers a pending change gets a re-agreement card: %v", cards)
	}
	digest3, _ := g.p.VersionDigest(vs[2])
	o := g.cards.orders[cards[0]]
	if o.Spec["do"] != reagreeDo(id, "backend", 3) || o.Spec["commands"].([]string)[0] != reagreeLine(id, "backend", 3, digest3) {
		t.Fatalf("the card names version 3: %v", o.Spec)
	}
	if o.Root != g.run(id).Thread || o.Channel != g.run(id).Channel {
		t.Fatalf("the card is in the run's thread: %+v", o)
	}
}

func TestReagreeStoreContract(t *testing.T) {
	reagreeStoreContract(t, NewMemoryStore())
}

func TestSQLStoreReagree(t *testing.T) {
	db := openPG(t)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	s := NewSQLStore(db)
	reagreeStoreContract(t, s)
	// the run keeps the digest it was re-agreed to
	first := RunEvent{T: "t", TS: 1, Ev: "run-requested", By: "builder", Origin: OriginPlugin, SentBy: "u1"}
	r := requestRow("run-reagree-sql", "", 100)
	r.Phase = PhaseRunning
	if err := s.CreateRequest(r, first, RequestLimit{}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Transit(r.ID, "", 200, func(ctx TransitCtx) (Transition, error) {
		next := ctx.Run
		next.Reagreed = "d9"
		return Transition{Next: &next}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Run(r.ID); err != nil || got.Reagreed != "d9" {
		t.Fatalf("the run's reagreed digest: %+v %v", got, err)
	}
}

func reagreeStoreContract(t *testing.T, s Store) {
	t.Helper()
	row := Reagree{Card: "card-1", Run: "run-1", Version: 2, Digest: "d2", Requester: "pbot", At: 100, ExpiresAt: 200}
	if err := s.AddReagree(row); err != nil {
		t.Fatal(err)
	}
	second := row
	second.Card, second.At, second.ExpiresAt = "card-2", 150, 250
	if err := s.AddReagree(second); !errors.Is(err, ErrReagreeOpen) {
		t.Fatalf("a second open card for the run: %v", err)
	}
	if o, err := s.OpenReagree("run-1", 150); err != nil || o.Card != "card-1" || o.Version != 2 || o.Digest != "d2" || o.Requester != "pbot" {
		t.Fatalf("open: %+v %v", o, err)
	}
	if _, err := s.OpenReagree("run-1", 200); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an expired card is not open: %v", err)
	}
	if o, err := s.ReagreeOfCard("card-1"); err != nil || o.Run != "run-1" || o.DoneAt != 0 {
		t.Fatalf("by card: %+v %v", o, err)
	}
	if _, err := s.ReagreeOfCard("nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an unknown card: %v", err)
	}
	if _, err := s.ReagreeOfCard(""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an empty card: %v", err)
	}
	if err := s.FinishReagree("card-1", 160); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenReagree("run-1", 160); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a finished card is not open: %v", err)
	}
	if o, _ := s.ReagreeOfCard("card-1"); o.DoneAt != 160 {
		t.Fatalf("done_at: %+v", o)
	}
	third := row
	third.Card, third.Version, third.Digest, third.At, third.ExpiresAt = "card-3", 3, "d3", 160, 300
	if err := s.AddReagree(third); err != nil {
		t.Fatalf("a new card after the first was finished: %v", err)
	}
	if o, err := s.OpenReagree("run-1", 170); err != nil || o.Card != "card-3" {
		t.Fatalf("the new open card: %+v %v", o, err)
	}
}
