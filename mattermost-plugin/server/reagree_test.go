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

// A run under way is re-agreed to a newer version when every step it touched has a step with the same id in that version (D57, D60):
// the card is ordered in the run's thread by the plugin's bot, the press of an approver moves the run, the marks of the same steps
// stay and a changed step is done again.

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

// reagreeDone marks step 0100-roll started and done by its actor.
func (e *trigEnv) reagreeDone(id, actor string) {
	e.t.Helper()
	e.reagreeDoneStep(id, "0100-roll", actor)
}

// reagreeDoneStep marks a step started and done by its actor.
func (e *trigEnv) reagreeDoneStep(id, step, actor string) {
	e.t.Helper()
	for _, b := range []map[string]any{
		{"ev": "start", "step": step, "sid": "s-" + step},
		{"ev": "done", "step": step, "sid": "s-" + step, "proof": "`check` exits 0"},
	} {
		if w := e.do("POST", "/api/v1/runs/"+id+"/marks", actor, b); w.Code != http.StatusOK {
			e.t.Fatalf("mark %v: %d %s", b, w.Code, w.Body.String())
		}
	}
}

// reagreeThreadPost is the last post of the run's thread that holds substr ("" when none).
func (e *trigEnv) reagreeThreadPost(id, substr string) string {
	root := e.run(id).Thread
	out := ""
	for _, p := range e.srv.sent {
		if p.RootId == root && strings.Contains(p.Message, substr) {
			out = p.Message
		}
	}
	return out
}

// reagreeMarks reads the marks of the steps of a run as its page shows them.
func (e *trigEnv) reagreeMarks(id string) map[string]string {
	e.t.Helper()
	v := decode(e.t, e.do("GET", "/api/v1/runs/"+id, "bob", nil))
	marks := map[string]string{}
	for _, x := range v["steps"].([]any) {
		st := x.(map[string]any)
		marks[st["num"].(string)] = st["mark"].(string)
	}
	return marks
}

// reagreedLine is the last `reagreed` event of a run (nil when none).
func (e *trigEnv) reagreedLine(id string) *RunEvent {
	evs, _ := e.p.store.RunEvents(id)
	var re *RunEvent
	for i := range evs {
		if evs[i].Ev == "reagreed" {
			re = &evs[i]
		}
	}
	return re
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
	e.giveStepGoSID(id, step, "g1")
}

func (e *trigEnv) giveStepGoSID(id, step, sid string) {
	e.t.Helper()
	line := markLine(id, step, "go")
	text := e.headed("bot-alice", nil, "🛡 **Confirm: do the step"+markTitleSuffix(id, step)+"**\nRead the playbook\n\n**Commands:**\n```\n"+line+"\n```")
	card := e.card(cardOpts{text: text, block: line})
	rec := e.press(card, pressOpts{user: "alice", block: []any{line}})
	w := e.do("POST", "/api/v1/runs/"+id+"/marks", "bot-alice", map[string]any{"ev": "go", "step": step, "sid": sid, "record": rec.Id})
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

func TestReagreeADoneStepChangedOffersTheCardAndTheStepIsDoneAgain(t *testing.T) {
	e := newReagreeEnv(t)
	id := e.reagreeRunning()
	e.reagreeDone(id, "bot-alice")
	before := len(e.cards.order)
	changed := strings.Replace(reagreeStepRoll, "roll the release", "roll the release now", 1)
	e.shareReagree(reagreePlain(changed, reagreeStepCheck, reagreeStepTail))
	digest2 := e.digest
	if len(e.cards.order) != before+1 {
		t.Fatalf("a card when a done step changed: %v", e.cards.order)
	}
	card := e.cards.order[len(e.cards.order)-1]
	o := e.cards.orders[card]
	if o.Spec["do"] != reagreeDo(id, "roll", 2) {
		t.Fatalf("do: %v", o.Spec["do"])
	}
	if why, _ := o.Spec["why"].(string); !strings.Contains(why, "0100-roll") || !strings.Contains(why, "Roll the release") ||
		!strings.Contains(why, "done again") || !strings.Contains(why, "0210-check") || !strings.Contains(why, "keep their marks") {
		t.Fatalf("the card says which steps stay and which are done again: %q", why)
	}
	if keeps, _ := o.Spec["keeps"].(string); !strings.Contains(keeps, "returns to wait and is done again") {
		t.Fatalf("the card says a changed step is done again: %q", keeps)
	}
	post := e.reagreeThreadPost(id, "changes the steps done or in hand")
	if post == "" {
		t.Fatalf("the thread has the post about the changed steps: %v", e.srv.sent)
	}
	for _, want := range []string{
		fmt.Sprintf("Run %s of roll: version 2 changes the steps done or in hand", id),
		"**`0100-roll` — Roll the release**",
		"- roll the release",
		"+ roll the release now",
	} {
		if !strings.Contains(post, want) {
			t.Fatalf("the post shows %q: %q", want, post)
		}
	}
	rec := e.pressReagree(card, "alice", "yes")
	run := e.run(id)
	if run.Version != 2 || run.Digest != digest2 || run.Reagreed != digest2 || run.Phase != PhaseRunning {
		t.Fatalf("the run moved to version 2: %+v", run)
	}
	re := e.reagreedLine(id)
	if re == nil || re.By != "alice" || re.Record != rec.Id || re.SHA != digest2 || re.Value != "2" {
		t.Fatalf("the reagreed line: %+v (record %s)", re, rec.Id)
	}
	if !strings.Contains(re.Why, "same steps: 0210-check") || !strings.Contains(re.Why, "changed: 0100-roll") {
		t.Fatalf("the reagreed line names the kept and the changed steps: %q", re.Why)
	}
	if marks := e.reagreeMarks(id); marks["0100-roll"] != "wait" || marks["0210-check"] != "wait" || marks["0220-tail"] != "wait" {
		t.Fatalf("the changed step lost its done mark: %v", marks)
	}
	v := decode(t, e.do("GET", "/api/v1/runs/"+id, "bob", nil))
	if v["current_step"] != "0100-roll" {
		t.Fatalf("the changed step is in hand again: %v", v["current_step"])
	}
	if !e.said("the changed steps 0100-roll are done again") || !e.said("the run goes on from step 0100-roll") {
		t.Fatalf("the post after the press says the changed step is done again: %v", e.srv.sent)
	}
	if w := e.do("POST", "/api/v1/runs/"+id+"/marks", "bot-alice", map[string]any{"ev": "start", "step": "0100-roll", "sid": "s3"}); w.Code != http.StatusOK {
		t.Fatalf("the changed step starts again under version 2: %d %s", w.Code, w.Body.String())
	}
}

func TestReagreeKeepsAnUnchangedDoneStepWhenAnotherDoneStepChanged(t *testing.T) {
	e := newReagreeEnv(t)
	id := e.reagreeRunning()
	e.reagreeDoneStep(id, "0100-roll", "bot-alice")
	e.reagreeDoneStep(id, "0210-check", "bot-alice")
	if marks := e.reagreeMarks(id); marks["0100-roll"] != "done" || marks["0210-check"] != "done" {
		t.Fatalf("both steps are done: %v", marks)
	}
	before := len(e.cards.order)
	changed := strings.Replace(reagreeStepRoll, "roll the release", "roll the release now", 1)
	e.shareReagree(reagreePlain(changed, reagreeStepCheck, reagreeStepTail))
	digest2 := e.digest
	if len(e.cards.order) != before+1 {
		t.Fatalf("a card when a done step changed: %v", e.cards.order)
	}
	card := e.cards.order[len(e.cards.order)-1]
	why, _ := e.cards.orders[card].Spec["why"].(string)
	if !strings.Contains(why, "0210-check") || !strings.Contains(why, "keep their marks") || !strings.Contains(why, "0100-roll") {
		t.Fatalf("the card says which done step stays and which is done again: %q", why)
	}
	e.pressReagree(card, "alice", "yes")
	run := e.run(id)
	if run.Version != 2 || run.Reagreed != digest2 {
		t.Fatalf("the run moved to version 2: %+v", run)
	}
	marks := e.reagreeMarks(id)
	if marks["0100-roll"] != "wait" || marks["0210-check"] != "done" || marks["0220-tail"] != "wait" {
		t.Fatalf("the unchanged done step keeps its mark and the changed one returns to wait: %v", marks)
	}
	v := decode(t, e.do("GET", "/api/v1/runs/"+id, "bob", nil))
	if v["current_step"] != "0100-roll" {
		t.Fatalf("the changed step is in hand again: %v", v["current_step"])
	}
}

func TestReagreeTheStepInHandChangedOffersTheCard(t *testing.T) {
	e := newReagreeEnv(t)
	id := e.reagreeRunning()
	v := decode(t, e.do("GET", "/api/v1/runs/"+id, "bob", nil))
	if v["current_step"] != "0100-roll" {
		t.Fatalf("the step in hand before any mark: %v", v["current_step"])
	}
	before := len(e.cards.order)
	changed := strings.Replace(reagreeStepRoll, "roll the release", "roll the release now", 1)
	e.shareReagree(reagreePlain(changed, reagreeStepCheck, reagreeStepTail))
	digest2 := e.digest
	if len(e.cards.order) != before+1 {
		t.Fatalf("a card when the step in hand changed: %v", e.cards.order)
	}
	card := e.cards.order[len(e.cards.order)-1]
	why, _ := e.cards.orders[card].Spec["why"].(string)
	if !strings.Contains(why, "0100-roll") || !strings.Contains(why, "done again") {
		t.Fatalf("the card names the changed step in hand: %q", why)
	}
	post := e.reagreeThreadPost(id, "changes the steps done or in hand")
	if !strings.Contains(post, "**`0100-roll` — Roll the release**") || !strings.Contains(post, "- roll the release") ||
		!strings.Contains(post, "+ roll the release now") {
		t.Fatalf("the post shows the changed step in hand: %q", post)
	}
	e.pressReagree(card, "alice", "yes")
	run := e.run(id)
	if run.Version != 2 || run.Reagreed != digest2 {
		t.Fatalf("the run moved to version 2: %+v", run)
	}
	v = decode(t, e.do("GET", "/api/v1/runs/"+id, "bob", nil))
	if v["current_step"] != "0100-roll" {
		t.Fatalf("the changed step in hand stays in hand under version 2: %v", v["current_step"])
	}
	if marks := e.reagreeMarks(id); marks["0100-roll"] != "wait" || marks["0210-check"] != "wait" || marks["0220-tail"] != "wait" {
		t.Fatalf("there are no marks after the move: %v", marks)
	}
	if !e.said("the changed steps 0100-roll are done again") {
		t.Fatalf("the post after the press says the changed step is done again: %v", e.srv.sent)
	}
	if w := e.do("POST", "/api/v1/runs/"+id+"/marks", "bot-alice", map[string]any{"ev": "start", "step": "0100-roll", "sid": "s2"}); w.Code != http.StatusOK {
		t.Fatalf("the changed step starts again under version 2: %d %s", w.Code, w.Body.String())
	}
}

func TestReagreeRefusesWhenATouchedStepIsGone(t *testing.T) {
	e := newReagreeEnv(t)
	id := e.reagreeRunning()
	e.reagreeDone(id, "bot-alice")
	before := len(e.cards.order)
	other := strings.Replace(reagreeStepRoll, "step 0100-roll", "step 0100-other", 1)
	checkOther := strings.Replace(reagreeStepCheck, "after:   0100-roll", "after:   0100-other", 1)
	e.shareReagree(reagreePlain(other, checkOther, reagreeStepTail))
	if len(e.cards.order) != before {
		t.Fatalf("no card when a touched step is gone: %v", e.cards.order)
	}
	if post := e.reagreeThreadPost(id, "changes the steps done or in hand"); post != "" {
		t.Fatalf("no post about changes when no card is offered: %q", post)
	}
	w := e.do("POST", "/api/v1/runs/"+id+"/marks", "bot-alice", map[string]any{"ev": "start", "step": "0210-check", "sid": "s2"})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "agreement-ended") || strings.Contains(w.Body.String(), "a card to agree") {
		t.Fatalf("the mark is refused as before, with no card hint: %d %s", w.Code, w.Body.String())
	}
	if r := e.run(id); r.Version != 1 {
		t.Fatalf("the run stays on version 1: %+v", r)
	}
}

const reagreeStepRollMulti = `step 0100-roll
  who:     alice-builder
  say:     Roll the release twice
  do       run the release
           and check it
  ensure   ` + "`check`" + ` exits 0
  else     stop
`

func TestReagreeThreadPostShowsWhatChanged(t *testing.T) {
	e := newReagreeEnv(t)
	id := e.reagreeRunning()
	e.reagreeDone(id, "bot-alice")
	changedTail := strings.Replace(reagreeStepTail, "finish the release", "finish the release later", 1)
	e.shareReagree(reagreePlain(reagreeStepRollMulti, reagreeStepCheck, changedTail))
	if len(e.cards.order) == 0 {
		t.Fatalf("a card is ordered: %v", e.cards.order)
	}
	post := e.reagreeThreadPost(id, "changes the steps done or in hand")
	if post == "" {
		t.Fatalf("the thread has the post about the changed steps: %v", e.srv.sent)
	}
	if !strings.Contains(post, "**`0100-roll` — Roll the release twice**") {
		t.Fatalf("the post names the step with its say from the new version: %q", post)
	}
	for _, want := range []string{"do:", "- roll the release", "+ run the release", "+ and check it"} {
		if !strings.Contains(post, want) {
			t.Fatalf("the post shows %q: %q", want, post)
		}
	}
	if strings.Contains(post, "0220-tail") || strings.Contains(post, "- finish the release") || strings.Contains(post, "+ finish the release later") {
		t.Fatalf("a changed pending step is not in the post: %q", post)
	}
}

func TestReagreeAStepThatChangedKindIsChanged(t *testing.T) {
	e := newReagreeEnv(t)
	id := e.reagreeRunning()
	e.reagreeDone(id, "bot-alice")
	before := len(e.cards.order)
	recovery := strings.Replace(reagreeStepRoll, "step 0100-roll", "recovery 0100-roll", 1)
	e.shareReagree(reagreePlain(recovery, reagreeStepCheck, reagreeStepTail))
	if len(e.cards.order) != before+1 {
		t.Fatalf("a card when a done step changed its kind: %v", e.cards.order)
	}
	card := e.cards.order[len(e.cards.order)-1]
	why, _ := e.cards.orders[card].Spec["why"].(string)
	if !strings.Contains(why, "0100-roll") || !strings.Contains(why, "done again") {
		t.Fatalf("the card names the changed step: %q", why)
	}
	post := e.reagreeThreadPost(id, "changes the steps done or in hand")
	if !strings.Contains(post, "kind: step → recovery") {
		t.Fatalf("the post says the step changed its kind: %q", post)
	}
	if !strings.Contains(post, "**`0100-roll` — Roll the release**") {
		t.Fatalf("the post names the changed step: %q", post)
	}
}

func TestReagreeThreadDiffPostIsBounded(t *testing.T) {
	e := newReagreeEnv(t)
	e.srv.siteURL = "https://chat.example.test"
	id := e.reagreeRunning()
	e.reagreeDone(id, "bot-alice")
	var big strings.Builder
	big.WriteString("step 0100-roll\n  who:     alice-builder\n  say:     Roll the release\n  do       run the release\n")
	for i := 0; i < 300; i++ {
		big.WriteString(fmt.Sprintf("           verify the release on host-a, line %d\n", i))
	}
	big.WriteString("  ensure   `check` exits 0\n  else     stop\n")
	e.shareReagree(reagreePlain(big.String(), reagreeStepCheck, reagreeStepTail))
	post := e.reagreeThreadPost(id, "changes the steps done or in hand")
	if post == "" {
		t.Fatalf("the thread has the post about the changed steps: %v", e.srv.sent)
	}
	if len(post) > 6100 {
		t.Fatalf("the post is bounded (got %d characters)", len(post))
	}
	if !strings.Contains(post, "… read version 2 on its page: "+e.p.playbookLink("roll")) {
		t.Fatalf("the post ends with the link of the version's page: %q", post[len(post)-300:])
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
	if post := e.reagreeThreadPost(id, "changes the steps done or in hand"); post != "" {
		t.Fatalf("no post about changes when only pending steps changed: %q", post)
	}
	card := e.cards.order[len(e.cards.order)-1]
	if e.cards.orders[card].Spec["do"] != reagreeDo(id, "roll", 2) {
		t.Fatalf("the card is for version 2: %v", e.cards.orders[card].Spec)
	}
	if why, _ := e.cards.orders[card].Spec["why"].(string); strings.Contains(why, "done again") {
		t.Fatalf("the card of unchanged steps does not say they are done again: %q", why)
	}
}

func TestReagreeAPressWhenOwnerCannotBeReadNamesTheFailure(t *testing.T) {
	e := newReagreeEnv(t)
	id := e.reagreeRunning()
	e.reagreeDone(id, "bot-alice")
	e.shareReagree(reagreePlain(reagreeStepRoll, reagreeStepCheck))
	card := e.cards.order[len(e.cards.order)-1]
	e.p.store = &partyFailStore{MemoryStore: e.p.store.(*MemoryStore), ownerErr: fmt.Errorf("boom"), ownerErrAfter: 2}
	e.pressReagree(card, "alice", "yes")
	if r := e.run(id); r.Version != 1 || r.Reagreed != "" {
		t.Fatalf("a press whose check failed moves nothing: %+v", r)
	}
	if !e.said("could not be checked") || !e.said("boom") {
		t.Fatal("the card does not name the failure")
	}
	if o, err := e.p.store.ReagreeOfCard(card); err != nil || o.DoneAt == 0 {
		t.Fatalf("the card is finished: %+v %v", o, err)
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
	if len(e.cards.order) != before {
		t.Fatalf("no re-agreement card without a current right of the new digest: %v", e.cards.order)
	}
	w := e.do("POST", "/api/v1/runs/"+id+"/marks", "bot-alice", map[string]any{"ev": "start", "step": "0100-roll", "sid": "s2"})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "agreement-ended") || !strings.Contains(w.Body.String(), "standing agreement") ||
		!strings.Contains(w.Body.String(), "withdrawn") || !strings.Contains(w.Body.String(), "new standing agreement") ||
		!strings.Contains(w.Body.String(), "new grant") || !strings.Contains(w.Body.String(), "gives it again. The way forward:") {
		t.Fatalf("the withdrawn standing agreement refuses the mark and names the right to give: %d %s", w.Code, w.Body.String())
	}
	if r := e.run(id); r.Version != 1 {
		t.Fatalf("the run stays on version 1: %+v", r)
	}
	// a person gives the standing agreement of the new digest: the next mark orders the card, the press re-binds the run's right
	if w := e.giveStanding("alice"); w.Code != http.StatusCreated {
		t.Fatalf("a new standing agreement: %d %s", w.Code, w.Body.String())
	}
	sts, _ := e.p.store.Standings("roll")
	newStanding := sts[len(sts)-1]
	w = e.do("POST", "/api/v1/runs/"+id+"/marks", "bot-alice", map[string]any{"ev": "start", "step": "0100-roll", "sid": "s2b"})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "a card to agree version 2 for this run is in its thread") ||
		strings.Contains(w.Body.String(), "The way forward") {
		t.Fatalf("with the new right a card is ordered and the mark names it (with no right-to-give hint): %d %s", w.Code, w.Body.String())
	}
	if len(e.cards.order) != before+1 {
		t.Fatalf("one re-agreement card is ordered once a right of the new digest stands: %v", e.cards.order)
	}
	card := e.cards.order[len(e.cards.order)-1]
	e.pressReagree(card, "alice", "yes")
	r := e.run(id)
	if r.Version != 2 || r.Reagreed != digest2 || r.StandingID != newStanding.ID {
		t.Fatalf("the run moved to version 2 and re-bound its standing right: %+v (standing %d)", r, newStanding.ID)
	}
	if re := e.reagreedLine(id); re == nil || re.What != fmt.Sprintf("standing #%d", newStanding.ID) ||
		!strings.Contains(re.Why, fmt.Sprintf("right: standing #%d", newStanding.ID)) {
		t.Fatalf("the reagreed record names the version and the right: %+v", re)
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
	if open, err := s.OpenReagrees(165); err != nil || len(open) != 0 {
		t.Fatalf("a finished card is not open: %+v %v", open, err)
	}
	third := row
	third.Card, third.Version, third.Digest, third.At, third.ExpiresAt = "card-3", 3, "d3", 160, 300
	if err := s.AddReagree(third); err != nil {
		t.Fatalf("a new card after the first was finished: %v", err)
	}
	if o, err := s.OpenReagree("run-1", 170); err != nil || o.Card != "card-3" {
		t.Fatalf("the new open card: %+v %v", o, err)
	}
	if open, err := s.OpenReagrees(170); err != nil || len(open) != 1 || open[0].Card != "card-3" {
		t.Fatalf("the open cards: %+v %v", open, err)
	}
}

// The per-run cache of steps a re-agreement dropped is capped: putting past maxReagreeDrops evicts an entry, the newest
// entry is kept, and overwriting an existing key at the cap evicts nothing.
func TestReagreeDropCacheKeepsItsBound(t *testing.T) {
	p := &Plugin{}
	entry := func(step string) dropsBySHA { return dropsBySHA{"old": {step: true}} }
	for i := 0; i <= maxReagreeDrops; i++ {
		p.reagreeDropPut(fmt.Sprintf("k%d", i), entry("0100-a"))
	}
	p.reagreeDropsMu.Lock()
	size := len(p.reagreeDrops)
	p.reagreeDropsMu.Unlock()
	if size != maxReagreeDrops {
		t.Fatalf("cache size %d, want %d", size, maxReagreeDrops)
	}
	last := fmt.Sprintf("k%d", maxReagreeDrops)
	got, ok := p.reagreeDropGet(last)
	if !ok || !got["old"]["0100-a"] {
		t.Fatalf("the most recent entry is missing: %v %v", got, ok)
	}
	p.reagreeDropPut(last, entry("0200-b"))
	p.reagreeDropsMu.Lock()
	size = len(p.reagreeDrops)
	p.reagreeDropsMu.Unlock()
	if size != maxReagreeDrops {
		t.Fatalf("overwrite at the cap: cache size %d, want %d", size, maxReagreeDrops)
	}
	if got, ok := p.reagreeDropGet(last); !ok || !got["old"]["0200-b"] {
		t.Fatalf("the overwritten entry is missing: %v %v", got, ok)
	}
}
