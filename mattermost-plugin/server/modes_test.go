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
