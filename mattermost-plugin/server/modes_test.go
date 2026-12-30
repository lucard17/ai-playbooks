package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// modes_test.go: strict and flexible agreement modes, slice 1 — the allowed edit (same contract digest), the contract edit
// (re-agreement and withdrawal), the flexible fingerprint, the agreement card line and the contract identifier.

func modFlexConcept(say, note, do string) string {
	return fmt.Sprintf(`# Playbook: roll a release
Goal: the release runs on the host
Approvers: alice, carol
Mode: flexible
tags: incident
autorun:
  by:     alice-builder
  values: HOST in (host-a, host-b); TAG matches /v[0-9]+/
  limit:  3 per 1d

## Proposal
**Why.** w
**What changes.** c
**What does not change.** n
**Risks.** r
**Rollback.** b

`+"```playbook"+`
step 0100-roll
  who:     alice-builder
  say:     %s
  note    %s
  do      %s
  ensure  `+"`check ${HOST}`"+` exits 0
  else     stop
`+"```"+`
`, say, note, do)
}

func modFlexPlain(say, note, do string, extra string) string {
	return fmt.Sprintf(`# Playbook: roll a release
Goal: the release runs on the host
Approvers: alice, carol
Mode: flexible

## Proposal
**Why.** w
**What changes.** c
**What does not change.** n
**Risks.** r
**Rollback.** b

`+"```playbook"+`
step 0100-roll
  who:     alice-builder
  say:     %s
  note    %s
  do      %s
  ensure  `+"`check`"+` exits 0
  else    stop
`+extra+`
`+"```"+`
`, say, note, do)
}

func modFlexPlainTwo(say, note, do, say2, note2, do2 string) string {
	return fmt.Sprintf(`# Playbook: roll a release
Goal: the release runs on the host
Approvers: alice, carol
Mode: flexible

## Proposal
**Why.** w
**What changes.** c
**What does not change.** n
**Risks.** r
**Rollback.** b

`+"```playbook"+`
step 0100-roll
  who:     alice-builder
  say:     %s
  note    %s
  do      %s
  ensure  `+"`check`"+` exits 0
  else    stop

step 0210-check
  who:     alice-builder
  after:   0100-roll
  say:     %s
  note    %s
  do      %s
  ensure  `+"`check`"+` exits 0
  else    stop
`+"```"+`
`, say, note, do, say2, note2, do2)
}

const modStepTail = `
step 0220-tail
  who:     alice-builder
  after:   0210-check
  say:     Finish the release
  do      finish the release
  ensure  ` + "`check`" + ` exits 0
  else    stop
`

func (e *trigEnv) shareModConcept(concept string) {
	e.t.Helper()
	values := "HOST=host-a\nTAG=v1\n"
	text, ok := Assemble(concept, values, nil, e.name)
	if !ok {
		e.t.Fatal("the concept does not assemble")
	}
	w := e.do("POST", "/api/v1/playbooks/"+e.name+"/versions", "bot-alice", map[string]any{"text": text, "structure": "{}",
		"files": []map[string]any{file("concept", "plans/roll/playbook.md", concept), file("values", "runs/v.env", values)}})
	if w.Code != http.StatusCreated && w.Code != http.StatusOK {
		e.t.Fatalf("share: %d %s", w.Code, w.Body.String())
	}
	e.refresh()
}

func (e *trigEnv) shareModPlain(text string) {
	e.t.Helper()
	w := e.do("POST", "/api/v1/playbooks/"+e.name+"/versions", "bot-alice", map[string]any{"text": text, "structure": "{}",
		"files": []map[string]any{file("plan", "plan.md", text)}})
	if w.Code != http.StatusCreated && w.Code != http.StatusOK {
		e.t.Fatalf("share: %d %s", w.Code, w.Body.String())
	}
	e.refresh()
}

func TestModAllowedEditOrdersNoCardAndKeepsRights(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	e.shareModConcept(modFlexConcept("Roll the release", "a note about the roll", "roll ${TAG} on ${HOST}"))
	w := e.orderStandingCard("on")
	if w.Code != http.StatusCreated {
		t.Fatalf("standing card: %d %s", w.Code, w.Body.String())
	}
	e.ownThreadOf(decode(t, w)["card"].(string), starterThread)
	e.pressStandingCard(decode(t, w)["card"].(string), "alice")
	e.giveGrant("bot-alice", "alice-builder", "tag", "incident")
	digest1, cd1 := e.digest, e.conceptDigest()
	gs1, _ := e.p.store.Grants("alice-builder")
	if len(gs1) != 1 || gs1[0].WithdrawnAt != 0 {
		t.Fatalf("grant before the edit: %+v", gs1)
	}
	cards, posts := len(e.cards.order), len(e.srv.sent)
	// an allowed edit: only the explanation changed
	e.shareModConcept(modFlexConcept("Roll the release carefully", "another note about the roll\n    with a second line", "roll ${TAG} on ${HOST}"))
	if e.digest != digest1 {
		t.Fatalf("the digest changed on an allowed edit: %s -> %s", digest1, e.digest)
	}
	if len(e.cards.order) != cards {
		t.Fatalf("an allowed edit ordered a card: %v", e.cards.order[cards:])
	}
	st, _ := e.p.store.Standings("roll")
	if len(st) != 1 || st[0].WithdrawnAt != 0 || standingCurrent(st, cd1, e.p.now().Unix()) == nil {
		t.Fatalf("the standing agreement is not kept: %+v", st)
	}
	gs, _ := e.p.store.Grants("alice-builder")
	if len(gs) != 1 || gs[0].WithdrawnAt != 0 || grantCurrent(gs, "alice-builder", "roll", cd1, e.p.now().Unix()) == nil {
		t.Fatalf("the grant is not kept: %+v", gs)
	}
	// one line in the playbook's thread says version 2 has the same contract
	found := false
	for i := posts; i < len(e.srv.sent); i++ {
		if strings.Contains(e.srv.sent[i].Message, "Version 2 of roll was published with the same contract") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no line in the thread about the allowed edit: %v", e.srv.sent[posts:])
	}
	// the agreement of a plan-only playbook stands too, and no consent card is ordered
	e2 := newTrigEnv(t)
	e2.shareModPlain(modFlexPlain("Roll the release", "a note", "roll the release", ""))
	e2.agreeLatest()
	d2 := e2.digest
	cards2 := len(e2.cards.order)
	e2.shareModPlain(modFlexPlain("Roll the release again", "a new note\n    with another line", "roll the release", ""))
	if e2.digest != d2 {
		t.Fatalf("allowed edit changed the digest: %s -> %s", d2, e2.digest)
	}
	if len(e2.cards.order) != cards2 {
		t.Fatalf("an allowed edit ordered a consent card: %v", e2.cards.order[cards2:])
	}
	m := decode(t, e2.do("GET", "/api/v1/playbooks/roll/agreement", "bob", nil))
	if m["agreed"] != true || len(agreementEntriesOf(t, e2, "roll")) != 1 {
		t.Fatalf("the agreement did not stand: %v", m)
	}
}

func agreementEntriesOf(t *testing.T, e *trigEnv, name string) []Agreement {
	t.Helper()
	ags, err := e.p.store.Agreements(name)
	if err != nil {
		t.Fatal(err)
	}
	var out []Agreement
	for _, a := range ags {
		if a.EndedAt == 0 {
			out = append(out, a)
		}
	}
	return out
}

func TestModAContractEditReasksAndWithdrawsTheGrant(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	e.srv.siteURL = "https://chat.example.test"
	e.shareModConcept(modFlexConcept("Roll the release", "a note", "roll ${TAG} on ${HOST}"))
	if w := e.orderStandingCard("on"); w.Code != http.StatusCreated {
		t.Fatalf("standing card: %d %s", w.Code, w.Body.String())
	} else {
		card := decode(t, w)["card"].(string)
		e.ownThreadOf(card, starterThread)
		e.pressStandingCard(card, "alice")
	}
	e.giveGrant("bot-alice", "alice-builder", "tag", "incident")
	if gs, _ := e.p.store.Grants("alice-builder"); len(gs) != 1 || gs[0].WithdrawnAt != 0 {
		t.Fatalf("grant before: %+v", gs)
	}
	cards := len(e.cards.order)
	// a contract edit: the do changed
	e.shareModConcept(modFlexConcept("Roll the release", "a note", "roll ${TAG} on ${HOST} again"))
	if e.digest == "" {
		t.Fatal("no digest")
	}
	if len(e.cards.order) != cards+1 {
		t.Fatalf("a contract edit orders one new standing consent card: %v -> %v", cards, e.cards.order)
	}
	st, _ := e.p.store.Standings("roll")
	if len(st) != 1 || st[0].WithdrawnAt == 0 {
		t.Fatalf("the standing agreement is not withdrawn by the contract edit: %+v", st)
	}
	gs, _ := e.p.store.Grants("alice-builder")
	if len(gs) != 1 || gs[0].WithdrawnAt == 0 {
		t.Fatalf("the grant is not withdrawn by the contract edit: %+v", gs)
	}
	if !e.said("withdrawn") {
		t.Fatalf("the thread says the standing agreement was withdrawn: %v", e.srv.sent)
	}
}

func TestModAllowedEditLeavesARunningRunOnItsVersionAndItsClocks(t *testing.T) {
	e := newTrigEnv(t)
	e.shareModPlain(modFlexPlainTwo("Roll the release", "a note", "roll the release", "Check the release", "check note", "check the release"))
	e.agreeLatest()
	id := e.reagreeRunning()
	e.reagreeDone(id, "bot-alice")
	run := e.run(id)
	goAt, startedAt, digest := run.GoAt, run.StartedAt, e.digest
	cards := len(e.cards.order)
	e.shareModPlain(modFlexPlainTwo("Roll the release carefully", "a note about the roll\n    with a second line", "roll the release", "Check the release", "check note", "check the release"))
	if e.digest != digest {
		t.Fatalf("the allowed edit changed the digest")
	}
	if len(e.cards.order) != cards {
		t.Fatalf("an allowed edit ordered a re-agreement card: %v", e.cards.order[cards:])
	}
	run = e.run(id)
	if run.Version != 1 || run.GoAt != goAt || run.StartedAt != startedAt {
		t.Fatalf("the run moved or its clocks were reset: %+v", run)
	}
	if got := e.reagreeMarks(id); got["0100-roll"] != "done" || got["0210-check"] != "wait" {
		t.Fatalf("marks after the allowed edit: %v", got)
	}
	// marks still pass under the same agreement (the agreement stands by digest)
	e.reagreeDoneStep(id, "0210-check", "bot-alice")
	if got := e.reagreeMarks(id); got["0100-roll"] != "done" || got["0210-check"] != "done" {
		t.Fatalf("marks after the allowed edit: %v", got)
	}
}

func TestModAContractEditKeepsTheRunAndItsValidMarks(t *testing.T) {
	e := newTrigEnv(t)
	e.shareModPlain(modFlexPlainTwo("Roll the release", "a note", "roll the release", "Check the release", "check note", "check the release") + modStepTail)
	e.agreeLatest()
	id := e.reagreeRunning()
	e.reagreeDone(id, "bot-alice")
	before := len(e.cards.order)
	// a contract edit of 0210-check only
	e.shareModPlain(modFlexPlainTwo("Roll the release", "a note", "roll the release", "Check the release", "check note", "check the release again") + modStepTail)
	if len(e.cards.order) != before+1 {
		t.Fatalf("a contract edit orders a re-agreement card: %v", e.cards.order)
	}
	card := e.cards.order[len(e.cards.order)-1]
	e.pressReagree(card, "alice", "yes")
	run := e.run(id)
	if run.Version != 2 {
		t.Fatalf("the run did not move to version 2: %+v", run)
	}
	got := e.reagreeMarks(id)
	if got["0100-roll"] != "done" {
		t.Fatalf("the mark of the untouched step was lost: %v", got)
	}
	if got["0210-check"] != "wait" {
		t.Fatalf("the changed step must be proved again: %v", got)
	}
}

func TestModFingerprintIgnoresTheLineInFlexible(t *testing.T) {
	a := modFlexPlainTwo("Roll the release", "a note", "roll the release", "Check the release", "check note", "check the release")
	b := modFlexPlainTwo("Roll the release", "a note\n    with a second line", "roll the release", "Check the release", "check note", "check the release")
	pa, _ := ParsePlan(a)
	pb, _ := ParsePlan(b)
	sa, sb := stepByNum(pa.Steps, "0210-check"), stepByNum(pb.Steps, "0210-check")
	if sa == nil || sb == nil {
		t.Fatal("no step 0210-check")
	}
	if sb["line"].(int) == sa["line"].(int) {
		t.Fatalf("the line did not shift: %v %v", sa["line"], sb["line"])
	}
	if Fingerprint(sa, "flexible") != Fingerprint(sb, "flexible") {
		t.Fatal("the flexible fingerprint changed on a moved line")
	}
	if Fingerprint(sa, "strict") == Fingerprint(sb, "strict") {
		t.Fatal("the strict fingerprint did not change on a moved line")
	}
	if Fingerprint(sa, "flexible") == Fingerprint(sa, "strict") {
		t.Fatal("the flexible and strict fingerprints are the same")
	}
}

func TestModTheAgreementCardOfAFlexiblePlaybookStatesTheAllowance(t *testing.T) {
	sha := strings.Repeat("a", 64)
	line := "agree playbook roll version 1 digest " + strings.Repeat("b", 64)
	for _, lang := range []string{"en", "ru"} {
		card := agreeSpec(lang, "roll", 1, sha, "the goal", line, true)
		steps := card["steps"].([]string)
		if len(steps) != 4 || steps[3] != trIn(lang, "agree.mode_flexible") {
			t.Errorf("%s flexible card steps: %v", lang, steps)
		}
		if len([]rune(steps[3])) > 200 {
			t.Errorf("%s card line too long for ai-most: %d", lang, len([]rune(steps[3])))
		}
		strict := agreeSpec(lang, "roll", 1, sha, "the goal", line)
		want := []string{trIn(lang, "agree.step1"), trIn(lang, "agree.step2"), trIn(lang, "agree.step3")}
		if strings.Join(strict["steps"].([]string), "\x00") != strings.Join(want, "\x00") {
			t.Errorf("%s strict card changed: %v", lang, strict["steps"])
		}
	}
}

func TestModRunDetailPointsToFreshExplanations(t *testing.T) {
	e := newTrigEnv(t)
	e.shareModPlain(modFlexPlain("Roll the release", "a note", "roll the release", ""))
	e.agreeLatest()
	id := e.reagreeRunning()
	before := len(e.cards.order)
	e.shareModPlain(modFlexPlain("Roll the release carefully", "a new note", "roll the release", ""))
	if len(e.cards.order) != before {
		t.Fatalf("an allowed edit ordered a re-agreement card")
	}
	w := e.do("GET", "/api/v1/runs/"+id, "bob", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("run detail: %d %s", w.Code, w.Body.String())
	}
	v := decode(t, w)
	if v["version"] != 1.0 || v["explanations_version"] != 2.0 {
		t.Fatalf("the run stays on version 1 and points to 2: %v", v)
	}
	if _, has := v["contract"]; has {
		t.Fatalf("the run detail carries no contract field (the version route answers it): %v", v["contract"])
	}
	steps := v["steps"].([]any)
	if len(steps) != 1 || steps[0].(map[string]any)["say"] != "Roll the release" {
		t.Fatalf("the run's own step text stays: %v", steps)
	}
	old := decode(t, e.do("GET", "/api/v1/playbooks/roll/versions/1", "bob", nil))
	cur := decode(t, e.do("GET", "/api/v1/playbooks/roll/versions/2", "bob", nil))
	if old["digest"] != cur["digest"] || old["text"] == cur["text"] {
		t.Fatalf("versions 1 and 2 share the contract digest and differ in text")
	}
}

func TestModContractIdentifierOfAVersion(t *testing.T) {
	e := newTrigEnv(t)
	e.shareModPlain(modFlexPlain("Roll the release", "a note", "roll the release", ""))
	e.agreeLatest()
	d1 := e.digest
	e.shareModPlain(modFlexPlain("Roll the release carefully", "a new note", "roll the release", ""))
	if e.digest != d1 {
		t.Fatal("an allowed edit changed the contract identifier")
	}
	e.shareModPlain(modFlexPlain("Roll the release carefully", "a new note", "roll the release now", ""))
	if e.digest == d1 {
		t.Fatal("a contract edit kept the contract identifier")
	}
	v1 := decode(t, e.do("GET", "/api/v1/playbooks/roll/versions/1", "bob", nil))
	v3 := decode(t, e.do("GET", "/api/v1/playbooks/roll/versions/3", "bob", nil))
	if v1["digest"] != d1 || v3["digest"] != e.digest {
		t.Fatalf("version digest as the contract identifier: %v %v", v1["digest"], v3["digest"])
	}
}

func (e *trigEnv) shareModRawPlain(text string) int {
	e.t.Helper()
	w := e.do("POST", "/api/v1/playbooks/"+e.name+"/versions", "bot-alice", map[string]any{"text": text, "structure": "{}",
		"files": []map[string]any{file("plan", "plan.md", text)}})
	return w.Code
}

func TestModAllowedEditKeepsARequestedRunsGoCardAndClocks(t *testing.T) {
	e := newTrigEnv(t)
	e.shareModPlain(modFlexPlain("Roll the release", "a note", "roll the release", ""))
	e.agreeLatest()
	digest := e.digest
	id := e.requested("alice", nil)
	run := e.run(id)
	if run.Phase != PhaseRequested || run.GoCard == "" {
		t.Fatalf("the run waits for its go: %+v", run)
	}
	cards := len(e.cards.order)
	e.shareModPlain(modFlexPlain("Roll the release carefully", "a new note\n    continued", "roll the release", ""))
	if e.digest != digest {
		t.Fatal("an allowed edit changed the digest")
	}
	if len(e.cards.order) != cards {
		t.Fatalf("the allowed edit ordered a card: %v", e.cards.order[cards:])
	}
	e.pressGo(id, "carol", "yes")
	run = e.run(id)
	if run.Phase != PhaseRunning || run.Version != 1 || run.GoAt == 0 || run.GoCard == "" {
		t.Fatalf("the go press did not start the run on its version: %+v", run)
	}
	if got := strings.Join(e.evs(id), ","); got != "run-requested,go-ordered,go-pressed,run-started" {
		t.Fatalf("the go press went stale: %s", got)
	}
}

func TestModAllowedEditPromotesAQueuedRunWithoutPushingItBack(t *testing.T) {
	e := newTrigEnv(t)
	withLock := func(say, note string) string {
		return strings.Replace(modFlexPlain(say, note, "roll the release", ""), "Mode: flexible\n", "Mode: flexible\nGo: none\nLock: prod\n", 1)
	}
	e.shareModPlain(withLock("Roll the release", "a note"))
	e.agreeLatest()
	digest := e.digest
	a := e.requested("alice", nil)
	b := e.requested("alice", nil)
	if e.run(a).Phase != PhaseRunning || e.run(b).Phase != PhaseQueued {
		t.Fatalf("phases: %s %s", e.run(a).Phase, e.run(b).Phase)
	}
	e.shareModPlain(withLock("Roll the release carefully", "a note\n    continued"))
	if e.digest != digest {
		t.Fatal("an allowed edit changed the digest")
	}
	e.finish(a)
	if r := e.run(b); r.Phase != PhaseRunning || r.Version != 1 {
		t.Fatalf("the queued run was pushed back or moved: %+v", r)
	}
	for _, ev := range e.evs(b) {
		if ev == "run-unqueued" || ev == "go-stale" {
			t.Fatalf("the queued run got %s", ev)
		}
	}
	if !strings.Contains(strings.Join(e.evs(b), ","), "run-started") {
		t.Fatalf("the queued run did not start: %v", e.evs(b))
	}
}

func TestModAGrantOnlyRunIsNotOfferedAReagreementOnAnAllowedEdit(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	e.shareModConcept(modFlexConcept("Roll the release", "a note", "roll ${TAG} on ${HOST}"))
	e.giveGrant("bot-alice", "alice-builder", "tag", "incident")
	id := e.requested("bot-alice", okValues)
	e.pressGo(id, "carol", "yes")
	if r := e.run(id); r.Phase != PhaseRunning {
		t.Fatalf("the run is not running: %+v", r)
	}
	digest := e.digest
	cards := len(e.cards.order)
	e.shareModConcept(modFlexConcept("Roll the release carefully", "a note\n    continued", "roll ${TAG} on ${HOST}"))
	if e.digest != digest {
		t.Fatal("an allowed edit changed the digest")
	}
	if len(e.cards.order) != cards {
		t.Fatalf("a grant-only run was offered a re-agreement card: %v", e.cards.order[cards:])
	}
	if r := e.run(id); r.Version != 1 {
		t.Fatalf("the run moved: %+v", r)
	}
}

func TestModTheAgreementPressOnAnEarlierVersionOfTheSameDigestIsTaken(t *testing.T) {
	e := newTrigEnv(t)
	e.shareModPlain(modFlexPlain("Roll the release", "a note", "roll the release", ""))
	line1, digest1 := e.line, e.digest
	text := e.headed("bot-alice", nil, "🛡 **Confirm: agree to playbook roll, version 1**\nRead the plan: /plug/ai-playbooks/roll\n\n**Commands:**\n```\n"+line1+"\n```")
	card := e.card(cardOpts{text: text, block: line1})
	e.shareModPlain(modFlexPlain("Roll the release carefully", "a new note", "roll the release", ""))
	if e.digest != digest1 {
		t.Fatal("an allowed edit changed the digest")
	}
	rec := e.press(card, pressOpts{block: []any{line1}})
	if w := e.agree("bot-alice", rec.Id, 1); w.Code != http.StatusCreated {
		t.Fatalf("the press on the version 1 card was refused: %d %s", w.Code, w.Body.String())
	}
	if m := decode(t, e.do("GET", "/api/v1/playbooks/roll/agreement", "bob", nil)); m["agreed"] != true {
		t.Fatalf("the agreement of the digest does not stand: %v", m)
	}

	e2 := newTrigEnv(t)
	e2.sharePlain("", "")
	line, dig := e2.line, e2.digest
	text2 := e2.headed("bot-alice", nil, "🛡 **Confirm: agree to playbook roll, version 1**\nRead the plan: /plug/ai-playbooks/roll\n\n**Commands:**\n```\n"+line+"\n```")
	card2 := e2.card(cardOpts{text: text2, block: line})
	e2.sharePlain("tags: incident", "")
	if e2.digest == dig {
		t.Fatal("the strict edit changed no digest")
	}
	rec2 := e2.press(card2, pressOpts{block: []any{line}})
	if w := e2.agree("bot-alice", rec2.Id, 1); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "not the latest") {
		t.Fatalf("the strict earlier card was taken: %d %s", w.Code, w.Body.String())
	}
}

func TestModTheServerRefusesANoteInAStrictPlaybookOrWithAControlCharacter(t *testing.T) {
	e := newTrigEnv(t)
	strict := strings.Replace(modFlexPlain("Roll the release", "a note", "roll the release", ""), "Mode: flexible\n", "", 1)
	if code := e.shareModRawPlain(strict); code != http.StatusBadRequest {
		t.Fatalf("a note in a strict playbook was taken: %d", code)
	}
	ctl := modFlexPlain("Roll the release", "a note\x1b", "roll the release", "")
	if code := e.shareModRawPlain(ctl); code != http.StatusBadRequest {
		t.Fatalf("a note with a control character was taken: %d", code)
	}
	if code := e.shareModRawPlain(modFlexPlain("Roll the release", "a note\n    continued", "roll the release", "")); code != http.StatusCreated {
		t.Fatalf("a flexible note was refused: %d", code)
	}
}

func TestModAllowedEditLineDoesNotClaimAnAgreementWhenThereIsNone(t *testing.T) {
	e := newTrigEnv(t)
	e.shareModPlain(modFlexPlain("Roll the release", "a note", "roll the release", ""))
	e.agreeLatest()
	id := e.requested("alice", nil)
	_ = id
	e.shareModPlain(modFlexPlain("Roll the release", "a note", "roll the release again", ""))
	e.shareModPlain(modFlexPlain("Roll the release carefully", "another note", "roll the release again", ""))
	found := false
	for _, p := range e.srv.sent {
		if strings.Contains(p.Message, "Version 3 of roll was published with the same contract") {
			found = true
			if strings.Contains(p.Message, "agreement stands") {
				t.Fatalf("the line claims an agreement that ended: %q", p.Message)
			}
		}
	}
	if !found {
		t.Fatalf("no line about the allowed edit: %v", e.srv.sent)
	}
}

func TestModAMissingIncludeKeepsOriginsAligned(t *testing.T) {
	concept := "# Playbook: missing include\nGoal: the app moves\nMode: flexible\n\n## Proposal\n**Why.** a\n**What changes.** b\n**What does not change.** c\n**Risks.** d\n**Rollback.** e\n\n# include: missing.md\n```playbook\nstep 0100-a\n  who:     builder\n  say:     Does the work\n  note    a free note\n  do      work\n  ensure  `x` exits 0\n  else    stop\n```\n"
	masked, shas, flexible, ok := contractShas(concept, nil, "concept")
	if !ok || !flexible {
		t.Fatal("a missing include outside the block has no contract sha")
	}
	if !strings.Contains(masked["concept"], "who:     builder") {
		t.Fatalf("the origin mapping lost who: %q", masked["concept"])
	}
	if strings.Contains(masked["concept"], "Does the work") || strings.Contains(masked["concept"], "a free note") {
		t.Fatalf("the say or note was not masked: %q", masked["concept"])
	}
	edited := strings.Replace(concept, "who:     builder", "who:     attacker", 1)
	_, shas2, _, ok2 := contractShas(edited, nil, "concept")
	if !ok2 || shas["concept"] == shas2["concept"] {
		t.Fatal("an edit of who kept the contract sha when a missing include was present")
	}
	files := []FileRef{{Key: "concept", Path: "p.md", SHA256: "a"}}
	if DigestOf(files, concept, nil) == DigestOf(files, edited, nil) {
		t.Fatal("the digest kept an edit of who when a missing include was present")
	}
}

func TestModARawConceptWithoutAReadableContractIsRefused(t *testing.T) {
	e := newTrigEnv(t)
	base := modFlexPlain("Roll the release", "a note", "roll the release", "")
	cases := []struct {
		name, concept, values string
	}{
		{"mode-value", strings.Replace(base, "Mode: flexible", "Mode: ${MODE}", 1), "MODE=flexible\n"},
		{"step-value", strings.Replace(base, "step 0100-roll", "step ${ID}", 1), "ID=0100-roll\n"},
	}
	for _, c := range cases {
		text, ok := Assemble(c.concept, c.values, nil, e.name)
		if !ok {
			t.Fatalf("%s: the concept does not assemble after values", c.name)
		}
		if plan, perrs := ParsePlan(text); plan == nil {
			t.Fatalf("%s: the expanded text does not parse: %v", c.name, perrs)
		}
		w := e.do("POST", "/api/v1/playbooks/"+e.name+"/versions", "bot-alice", map[string]any{"text": text, "structure": "{}",
			"files": []map[string]any{file("concept", "plans/roll/playbook.md", c.concept), file("values", "runs/v.env", c.values)}})
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s: a raw concept without a contract sha was taken: %d %s", c.name, w.Code, w.Body.String())
		}
	}
}

func TestModAGitImportRefusesANoteInAStrictPlaybook(t *testing.T) {
	g := newGitEnv(t)
	bad := strings.Replace(planOf("roll the release"), "step 0100-roll\n", "step 0100-roll\n  note    hidden note\n", 1)
	g.mustPush(g.commit(sh(1), ftree{}.put("ops/rollout/backend/plan.md", bad), ""))
	if vs := g.versions("backend"); len(vs) != 0 {
		t.Fatalf("a git playbook with a note in strict mode was imported: %+v", vs)
	}
	if p := strings.Join(g.state().Problems, "\n"); !strings.Contains(p, "note is only for a flexible playbook") {
		t.Fatalf("the import did not report the note: %q", p)
	}
}

func TestModTheStoreRefusesAVersionOrImportWithoutAContractSHA(t *testing.T) {
	e := newEnv(t)
	st := e.p.store
	raw := strings.Replace(modFlexPlain("Roll the release", "a note", "roll the release", ""), "Mode: flexible", "Mode: ${MODE}", 1)
	sum := sha256hex(raw)
	if err := st.PutBlob(sum, []byte(raw)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.AddVersion(Version{Playbook: "bad-version", Text: raw, TextSHA: sum, Structure: "{}", SharedBy: "u1", SharedAt: 1,
		Files: []FileRef{{Key: "plan", Path: "plan.md", SHA256: sum}}}, func(string) bool { return true }); err == nil {
		t.Fatal("the store took a version without a contract sha")
	}
	if _, err := st.ImportCommit(CommitImport{SHA: sh(1), At: 1, By: "pbot", Present: []string{"bad-import"},
		Blobs: map[string][]byte{sum: []byte(raw)},
		Items: []ImportItem{{Version: Version{Playbook: "bad-import", Text: raw, TextSHA: sum, Structure: "{}",
			Files: []FileRef{{Key: "plan", Path: "plan.md", SHA256: sum}}}, Path: "ops/rollout/bad-import", Category: "rollout"}}}); err == nil {
		t.Fatal("the store imported a version without a contract sha")
	}
}

func TestModAGitAgreementPressRefusesANoteInAStrictPlaybook(t *testing.T) {
	g := newGitEnv(t)
	bad := strings.Replace(planOf("roll the release"), "step 0100-roll\n", "step 0100-roll\n  note    hidden note\n", 1)
	sum := sha256hex(bad)
	if err := g.p.store.PutBlob(sum, []byte(bad)); err != nil {
		t.Fatal(err)
	}
	if _, err := g.p.store.ImportCommit(CommitImport{SHA: sh(1), At: g.now.Unix(), By: "pbot", Present: []string{"backend"},
		Blobs: map[string][]byte{sum: []byte(bad)},
		Items: []ImportItem{{Version: Version{Playbook: "backend", Text: bad, TextSHA: sum, Structure: "{}",
			Files: []FileRef{{Key: "plan", Path: "plan.md", SHA256: sum}}}, Path: "ops/rollout/backend", Category: "rollout"}}}); err != nil {
		t.Fatal(err)
	}
	vs := g.versions("backend")
	if len(vs) != 1 {
		t.Fatalf("versions: %d", len(vs))
	}
	digest, err := g.p.VersionDigest(vs[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := g.p.orderAgreement("backend", 1, digest); err != nil {
		t.Fatalf("order card: %v", err)
	}
	g.pressAgreement(g.cardOf("backend", 1), "alice", "yes")
	if g.agreedNow() {
		t.Fatal("a press agreed a strict playbook with a note from git")
	}
}

func TestModAMissingIncludeCRLFKeepsOriginsAligned(t *testing.T) {
	lf := "# Playbook: missing include\nGoal: the app moves\nMode: flexible\n\n## Proposal\n**Why.** a\n**What changes.** b\n**What does not change.** c\n**Risks.** d\n**Rollback.** e\n\n# include: missing.md\n```playbook\nstep 0100-a\n  who:     builder\n  say:     Does the work\n  note    a free note\n  do      work\n  ensure  `x` exits 0\n  else    stop\n```\n"
	concept := strings.ReplaceAll(lf, "\n", "\r\n")
	masked, shas, flexible, ok := contractShas(concept, nil, "concept")
	if !ok || !flexible {
		t.Fatal("a CRLF missing include outside the block has no contract sha")
	}
	if !strings.Contains(masked["concept"], "who:     builder") {
		t.Fatalf("the CRLF origin mapping lost who: %q", masked["concept"])
	}
	if strings.Contains(masked["concept"], "Does the work") || strings.Contains(masked["concept"], "a free note") {
		t.Fatalf("the CRLF say or note was not masked: %q", masked["concept"])
	}
	edited := strings.Replace(concept, "who:     builder", "who:     attacker", 1)
	_, shas2, _, ok2 := contractShas(edited, nil, "concept")
	if !ok2 || shas["concept"] == shas2["concept"] {
		t.Fatal("an edit of who kept the CRLF contract sha")
	}
}

func TestModAPlanVersionCannotUseAnInclude(t *testing.T) {
	e := newTrigEnv(t)
	text := strings.Replace(planOf("roll the release"), "```playbook\n", "# include: hood.md\n```playbook\n", 1)
	masked, shas, flexible, ok := contractShas(text, map[string]string{"hood.md": "Mode: flexible\n"}, "plan")
	if !ok || flexible || masked["plan"] != text || shas["plan"] != sha256hex(text) {
		t.Fatalf("a plan.md read a flexible contract from an include: flexible=%v masked=%q", flexible, masked["plan"])
	}
	w := e.do("POST", "/api/v1/playbooks/"+e.name+"/versions", "bot-alice", map[string]any{"text": text, "structure": "{}",
		"files": []map[string]any{file("plan", "plan.md", text), file("include:hood.md", "hood.md", "Mode: flexible\n")}})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("a plan version with an include file was taken: %d %s", w.Code, w.Body.String())
	}
}

func TestModTheRunReaderReadsTheAgreementOfItsOwnVersionOnly(t *testing.T) {
	rr := &runReader{
		plans:  map[string]*readPlan{"p@2": {digest: "d2"}, "p@3": {digest: "d3"}},
		agrees: map[string][]Agreement{"p": {{Version: 1, Digest: "d1"}, {Version: 2, Digest: "d2-old"}}},
	}
	if got := rr.agreed("p", 2); got != "d2-old" {
		t.Fatalf("the run of version 2 read the agreement %q, not its own version's", got)
	}
	if got := rr.agreed("p", 3); got != "" {
		t.Fatalf("a run of a version with no agreement read %q", got)
	}
}

func TestModAnEndedAgreementOfAnotherDigestIsRefusedAsEnded(t *testing.T) {
	ags := []Agreement{{Playbook: "p", Version: 1, Digest: "old", EndedAt: 10, EndedWhy: "version 2 was shared"}}
	mr := agreementOf(ags, 1, "new")
	if mr == nil || mr.reason != "agreement-ended" || !strings.Contains(mr.msg, "version 2 was shared") {
		t.Fatalf("an ended agreement of another digest was refused as %+v", mr)
	}
}
