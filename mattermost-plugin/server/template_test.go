package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// A run lives in the plugin: the template (the concept with no values) is shared once, every run brings its own values (D80).

// tmplConcept is the rollout concept with no autorun block: only a person's Start asks for it.
func tmplConcept() string {
	c := fmt.Sprintf(rollConcept, "", "")
	i := strings.Index(c, "autorun:")
	j := strings.Index(c, "## Proposal")
	return c[:i] + c[j:]
}

// shareTemplate shares `roll` as a template: the concept and no values.
func (e *trigEnv) tryShareTemplate(concept string) *httptestResult {
	e.t.Helper()
	text, ok := TemplateText(concept, nil)
	if !ok {
		e.t.Fatal("the concept does not splice")
	}
	w := e.do("POST", "/api/v1/playbooks/"+e.name+"/versions", "bot-alice", map[string]any{"text": text, "structure": "{}",
		"files": []map[string]any{file("concept", "plans/roll/playbook.md", concept)}})
	return &httptestResult{code: w.Code, body: w.Body.String()}
}

func (e *trigEnv) shareTemplate(concept string) {
	e.t.Helper()
	if r := e.tryShareTemplate(concept); r.code != http.StatusCreated && r.code != http.StatusOK {
		e.t.Fatalf("share of a template: %d %s", r.code, r.body)
	}
	e.refresh()
}

type httptestResult struct {
	code int
	body string
}

func TestTemplateShareKeepsThePlaceholdersAndHoldsNoValues(t *testing.T) {
	e := newTrigEnv(t)
	if r := e.tryShareTemplate(tmplConcept()); r.code != http.StatusCreated {
		t.Fatalf("a concept with no values is a template: %d %s", r.code, r.body)
	}
	e.refresh()
	vs, _ := e.p.store.Versions("roll")
	v := vs[len(vs)-1]
	if !strings.Contains(v.Text, "roll ${TAG} on ${HOST}") {
		t.Fatalf("the text keeps the placeholders as written:\n%s", v.Text)
	}
	for _, f := range v.Files {
		if f.Key == "values" {
			t.Fatalf("a template holds no values file: %+v", v.Files)
		}
	}
	vi, err := e.p.verInfo(v)
	if err != nil || !vi.template || strings.Join(vi.placeholders(), ",") != "HOST,TAG" {
		t.Fatalf("the version reads as a template of HOST and TAG: %v %v %v", err, vi.template, vi.placeholders())
	}
}

func TestTemplateShareRefusesTheTextOfOtherFiles(t *testing.T) {
	e := newTrigEnv(t)
	concept := tmplConcept()
	text, _ := TemplateText(concept, nil)
	text = strings.Replace(text, "roll ${TAG}", "roll v9", 1)
	w := e.do("POST", "/api/v1/playbooks/roll/versions", "bot-alice", map[string]any{"text": text, "structure": "{}",
		"files": []map[string]any{file("concept", "plans/roll/playbook.md", concept)}})
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "not the text the server builds") {
		t.Fatalf("a text that is not the concept as written: %d %s", w.Code, w.Body.String())
	}
}

func TestTemplateRunNeedsAllItsValues(t *testing.T) {
	e := newTrigEnv(t)
	e.shareTemplate(tmplConcept())
	e.agreeLatest()
	for _, c := range []struct {
		values map[string]string
		want   string
	}{
		{nil, "the template roll needs values: HOST, TAG"},
		{map[string]string{"HOST": "host-a"}, "the template roll needs values: TAG"},
	} {
		w := e.request("alice", c.values)
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("values %v: %d %s, want 409 with %q", c.values, w.Code, w.Body.String(), c.want)
		}
	}
	if runs, _ := e.p.store.Runs("roll", 0); len(runs) != 0 {
		t.Fatalf("a refused Start creates nothing: %d runs", len(runs))
	}
}

func TestStartWithValuesMakesTheRunOfTheTemplateAndTheGoCardNamesEveryValue(t *testing.T) {
	e := newTrigEnv(t)
	e.shareTemplate(tmplConcept())
	e.agreeLatest()
	id := e.requested("alice", map[string]string{"HOST": "host-b", "TAG": "v7"})
	r := e.run(id)
	if r.Trigger != "button" || r.Phase != PhaseRequested || r.GoCard == "" || r.Values["HOST"] != "host-b" || r.Values["TAG"] != "v7" {
		t.Fatalf("a person's Start with values asks for a go card: %+v", r)
	}
	_, o := e.lastCard()
	line := o.Spec["commands"].([]string)[0]
	for _, want := range []string{"start run " + id + " of roll", `HOST="host-b"`} {
		if !strings.Contains(line, want) {
			t.Errorf("the go card's command %q lacks %q", line, want)
		}
	}
	t.Logf("go card: do=%q why=%q steps=%q commands=%q", o.Spec["do"], o.Spec["why"], o.Spec["steps"], o.Spec["commands"])
	steps, _, err := e.p.runPlan(r)
	if err != nil || fmt.Sprint(steps[0]["do"]) == "" || !strings.Contains(fmt.Sprint(steps), "roll v7 on host-b") {
		t.Fatalf("the run's text is the concept with the values: %v %v", steps, err)
	}
}

func TestStartValuesMayNotChangeTheSkeleton(t *testing.T) {
	e := newTrigEnv(t)
	concept := strings.Replace(tmplConcept(), "  who:     alice-builder\n  say:     Roll the release", "  who:     ${WHO}\n  say:     Roll the release", 1)
	e.shareTemplate(concept)
	e.agreeLatest()
	w := e.request("alice", map[string]string{"HOST": "host-a", "TAG": "v2", "WHO": "alice-ops"})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "the run's structure") {
		t.Fatalf("a value that changes who does a step: %d %s", w.Code, w.Body.String())
	}
	hdr := strings.Replace(tmplConcept(), "Approvers: alice, carol", "Approvers: alice, carol\nLock: ${WHO}", 1)
	e2 := newTrigEnv(t)
	e2.shareTemplate(hdr)
	e2.agreeLatest()
	w = e2.request("alice", map[string]string{"HOST": "host-a", "TAG": "v2", "WHO": "alice"})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "a value may not stand in a header") {
		t.Fatalf("a value in a header: %d %s", w.Code, w.Body.String())
	}
}

func TestStartValuesAreOneSafeLineEach(t *testing.T) {
	e := newTrigEnv(t)
	e.shareTemplate(tmplConcept())
	e.agreeLatest()
	for _, c := range []struct {
		values map[string]string
		want   string
	}{
		{map[string]string{"HOST": "host-a\nTAG=v1", "TAG": "v2"}, "one line"},
		{map[string]string{"HOST": "", "TAG": "v2"}, "HOST is empty"},
		{map[string]string{"HOST": "host-a", "TAG": "v2", "EXTRA": "x"}, "EXTRA is not a placeholder"},
		{map[string]string{"HOST": "host-a", "TAG": "v2", "lower": "x"}, "is not a value name"},
	} {
		w := e.request("alice", c.values)
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("%v: %d %s, want 409 with %q", c.values, w.Code, w.Body.String(), c.want)
		}
	}
	// a secret does not go through a Start with no bounds
	conc := strings.Replace(tmplConcept(), "roll ${TAG} on ${HOST}", "roll ${TAG} on ${HOST} with ${API_TOKEN}", 1)
	e3 := newTrigEnv(t)
	e3.shareTemplate(conc)
	e3.agreeLatest()
	w := e3.request("alice", map[string]string{"HOST": "host-a", "TAG": "v2", "API_TOKEN": "s3cr3t"})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "API_TOKEN looks like a secret") || strings.Contains(w.Body.String(), "s3cr3t") {
		t.Fatalf("a secret in a Start: %d %s", w.Code, w.Body.String())
	}
}

func TestStartOfAConceptWithValuesTakesValuesOrNone(t *testing.T) {
	e := newTrigEnv(t)
	concept := tmplConcept()
	text, _ := Assemble(concept, "HOST=host-a\nTAG=v1\n", nil, "roll")
	w := e.do("POST", "/api/v1/playbooks/roll/versions", "bot-alice", map[string]any{"text": text, "structure": "{}",
		"files": []map[string]any{file("concept", "plans/roll/playbook.md", concept), file("values", "runs/v.env", "HOST=host-a\nTAG=v1\n")}})
	if w.Code != http.StatusCreated {
		t.Fatalf("share: %d %s", w.Code, w.Body.String())
	}
	e.refresh()
	e.agreeLatest()
	id := e.requested("alice", nil)
	if r := e.run(id); r.Values != nil {
		t.Fatalf("a Start with no values runs the version as agreed: %+v", r)
	}
	id = e.requested("alice", map[string]string{"HOST": "host-b", "TAG": "v3"})
	if r := e.run(id); r.Values["HOST"] != "host-b" {
		t.Fatalf("a Start with values runs the concept with them: %+v", r)
	}
	if w := e.request("alice", map[string]string{"HOST": "host-b"}); w.Code != http.StatusConflict {
		t.Fatalf("a part of the values is not a run: %d %s", w.Code, w.Body.String())
	}
}

func TestStartOfAPlainPlanStillTakesNoValuesAndABotNeedsTheBlock(t *testing.T) {
	e := newTrigEnv(t)
	e.sharePlain("", "")
	e.agreeLatest()
	if w := e.request("alice", map[string]string{"HOST": "host-a"}); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "takes no values from a request") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	e2 := newTrigEnv(t)
	e2.shareTemplate(tmplConcept())
	e2.agreeLatest()
	if w := e2.request("bot-alice", map[string]string{"HOST": "host-a", "TAG": "v2"}); w.Code != http.StatusForbidden {
		t.Fatalf("a bot asks only through an autorun block: %d %s", w.Code, w.Body.String())
	}
}

func TestStandingViewTellsTheStartFormWhatToAsk(t *testing.T) {
	e := newTrigEnv(t)
	e.shareTemplate(tmplConcept())
	w := e.do("GET", "/api/v1/playbooks/roll/standing", "alice", nil)
	got := decode(t, w)
	if got["has_concept"] != true || got["template"] != true || fmt.Sprint(got["names"]) != "[HOST TAG]" {
		t.Fatalf("the form needs a values box named by the placeholders: %v", got)
	}
	e2 := newTrigEnv(t)
	e2.sharePlain("", "")
	if got := decode(t, e2.do("GET", "/api/v1/playbooks/roll/standing", "alice", nil)); got["has_concept"] == true {
		t.Fatalf("a plain plan has no values box: %v", got)
	}
	e3 := newTrigEnv(t)
	e3.shareConcept("", "")
	got = decode(t, e3.do("GET", "/api/v1/playbooks/roll/standing", "alice", nil))
	if got["has_concept"] != true || got["template"] == true || fmt.Sprint(got["values"]) != "map[HOST:host-a TAG:v1]" {
		t.Fatalf("a concept with values pre-fills the box with them: %v", got)
	}
}

// ── the review of D80: the go card of a Start is never skipped, and it shows what the values do ───────────────────────────────

func TestStartWithValuesAlwaysGetsAGoCardWhateverTheGoHeaderSays(t *testing.T) {
	e := newTrigEnv(t)
	e.shareTemplate(strings.Replace(tmplConcept(), "Approvers: alice, carol", "Approvers: alice, carol\nGo: none", 1))
	e.agreeLatest()
	id := e.requested("alice", map[string]string{"HOST": "host-b", "TAG": "v7"})
	if r := e.run(id); r.Phase != PhaseRequested || r.GoCard == "" {
		t.Fatalf("a run whose values came from a Start waits for a press, Go: none or not: %+v", r)
	}
	// a Start with no values on a plan that says Go: none begins as before
	e2 := newTrigEnv(t)
	e2.sharePlain("Go: none", "")
	e2.agreeLatest()
	id = e2.requested("alice", nil)
	if r := e2.run(id); r.Phase == PhaseRequested {
		t.Fatalf("Go: none with no values is as it was: %+v", r)
	}
}

func TestStartValuesRefuseUnicodeFormatCharacters(t *testing.T) {
	e := newTrigEnv(t)
	e.shareTemplate(tmplConcept())
	e.agreeLatest()
	for _, v := range []string{"host\u202ea", "host\u200ba", "\ufeffhost", "host\u2066a"} {
		w := e.request("alice", map[string]string{"HOST": v, "TAG": "v2"})
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "format character") {
			t.Errorf("%q: %d %s", v, w.Code, w.Body.String())
		}
	}
	if w := e.request("alice", map[string]string{"HOST": "höst-ü", "TAG": "v2"}); w.Code != http.StatusCreated {
		t.Fatalf("other printable Unicode is kept: %d %s", w.Code, w.Body.String())
	}
}

func TestGoCardNamesOneQuotedValueToALineAndKeepsTheHashInTheFirst(t *testing.T) {
	e := newTrigEnv(t)
	e.shareTemplate(tmplConcept())
	e.agreeLatest()
	id := e.requested("alice", map[string]string{"HOST": `a", TAG="x`, "TAG": "v 7"})
	_, o := e.lastCard()
	block := o.Spec["commands"].([]string)[0]
	lines := strings.Split(block, "\n")
	if !strings.HasPrefix(lines[0], "start run "+id+" of roll version 1 digest ") || !strings.Contains(lines[0], " values "+valuesHash(e.run(id).Values)) {
		t.Fatalf("the first line is the command with the hash: %q", lines[0])
	}
	want := map[string]bool{`HOST="a\", TAG=\"x"`: true, `TAG="v 7"`: true}
	for _, l := range lines[1:] {
		delete(want, l)
	}
	if len(want) != 0 {
		t.Fatalf("each value on its own line, quoted: %q (missing %v)", block, want)
	}
}

func TestStartValuesTogetherAreLimited(t *testing.T) {
	e := newTrigEnv(t)
	names := []string{}
	body := tmplConcept()
	for i := 0; i < 10; i++ {
		n := fmt.Sprintf("V%d", i)
		names = append(names, n)
		body = strings.Replace(body, "roll ${TAG} on ${HOST}", "roll ${TAG} on ${HOST} ${"+n+"}", 1)
	}
	e.shareTemplate(body)
	e.agreeLatest()
	vals := map[string]string{"HOST": "h", "TAG": "t"}
	for _, n := range names {
		vals[n] = strings.Repeat("x", 480)
	}
	w := e.request("alice", vals)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "together") {
		t.Fatalf("values over the total limit: %d %s", w.Code, w.Body.String())
	}
}

const effectConcept = `# Playbook: roll a release
Goal: the release runs on the host
Approvers: alice, carol

## Proposal
**Why.** w
**What changes.** c
**What does not change.** n
**Risks.** r
**Rollback.** b

` + "```playbook" + `
step 0100-roll
  who:     alice-builder
  say:     Roll the release
  do       roll ${TAG} on ${HOST}
  ensure   ` + "`check ${HOST}`" + ` exits 0
  else     stop

step 0200-notify
  who:     alice-builder
  say:     Tell the channel
  when:    HOST=host-a
  after:   0100-roll
  do       notify ${HOST}
  ensure   notified exits 0
  else     stop
` + "```" + `
`

func TestGoCardShowsWhatTheValuesDo(t *testing.T) {
	e := newTrigEnv(t)
	e.shareTemplate(effectConcept)
	e.agreeLatest()
	e.requested("alice", map[string]string{"HOST": "host-b", "TAG": "v7"})
	_, o := e.lastCard()
	block := o.Spec["commands"].([]string)[0]
	t.Logf("go card block:\n%s", block)
	for _, want := range []string{"0100-roll: roll v7 on host-b", "not run: 0200-notify — Tell the channel"} {
		if !strings.Contains(block, want) {
			t.Errorf("the card lacks %q:\n%s", want, block)
		}
	}
	if strings.Contains(block, "notify host-b") {
		t.Errorf("a step the values leave out is not shown as run:\n%s", block)
	}
	if len(block) > 6000 {
		t.Errorf("the card block is too long: %d", len(block))
	}
}

func TestGoCardOfAConceptWithValuesSaysWhatDiffersFromTheAgreedOnes(t *testing.T) {
	e := newTrigEnv(t)
	concept := tmplConcept()
	text, _ := Assemble(concept, "HOST=host-a\nTAG=v1\n", nil, "roll")
	if w := e.do("POST", "/api/v1/playbooks/roll/versions", "bot-alice", map[string]any{"text": text, "structure": "{}",
		"files": []map[string]any{file("concept", "plans/roll/playbook.md", concept), file("values", "runs/v.env", "HOST=host-a\nTAG=v1\n")}}); w.Code != http.StatusCreated {
		t.Fatalf("share: %d", w.Code)
	}
	e.refresh()
	e.agreeLatest()
	e.requested("alice", map[string]string{"HOST": "host-a", "TAG": "v7"})
	_, o := e.lastCard()
	if block := o.Spec["commands"].([]string)[0]; !strings.Contains(block, `values differ from the agreed ones: TAG ("v1" → "v7")`) || strings.Contains(block, "HOST (") {
		t.Fatalf("the differing value only:\n%s", block)
	}
}

func TestGoCardFoldsTheRestWhenTheStepsAreMany(t *testing.T) {
	e := newTrigEnv(t)
	steps := ""
	for i := 1; i <= 60; i++ {
		steps += fmt.Sprintf("step %04d-s\n  who:     alice-builder\n  say:     Step number %d\n  do       roll ${TAG} on ${HOST} %s\n  ensure   ok exits 0\n  else     stop\n\n", i*10, i, strings.Repeat("w", 150))
	}
	concept := strings.Replace(effectConcept, "step 0100-roll", "step 0005-first", 1)
	concept = strings.Replace(concept, "step 0200-notify\n  who:     alice-builder\n  say:     Tell the channel\n  when:    HOST=host-a\n  after:   0100-roll\n  do       notify ${HOST}\n  ensure   notified exits 0\n  else     stop\n", steps, 1)
	e.shareTemplate(concept)
	e.agreeLatest()
	e.requested("alice", map[string]string{"HOST": "host-b", "TAG": "v7"})
	_, o := e.lastCard()
	block := o.Spec["commands"].([]string)[0]
	if !strings.Contains(block, "… and ") || !strings.Contains(block, " more lines; the full text is on the run page") || len(block) > 6000 {
		t.Fatalf("many steps are folded (len %d):\n%.400s", len(block), block)
	}
}

func TestAConceptWithValuesTakesTheWholeSetOrNoneAndSaysSo(t *testing.T) {
	e := newTrigEnv(t)
	concept := tmplConcept()
	text, _ := Assemble(concept, "HOST=host-a\nTAG=v1\n", nil, "roll")
	e.do("POST", "/api/v1/playbooks/roll/versions", "bot-alice", map[string]any{"text": text, "structure": "{}",
		"files": []map[string]any{file("concept", "plans/roll/playbook.md", concept), file("values", "runs/v.env", "HOST=host-a\nTAG=v1\n")}})
	e.refresh()
	e.agreeLatest()
	if w := e.request("alice", map[string]string{"HOST": "host-b"}); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "takes the whole set of values or none: TAG is missing") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestPlaceholdersAndValuesReadIncludesByTheirCleanPath(t *testing.T) {
	e := newTrigEnv(t)
	concept := strings.Replace(tmplConcept(), "## Proposal", "# include: work/./frag.md\n\n## Proposal", 1)
	frag := "Extra: ${EXTRA}\n"
	text, ok := TemplateText(concept, map[string]string{"work/frag.md": frag})
	if !ok {
		t.Fatal("the include does not splice")
	}
	w := e.do("POST", "/api/v1/playbooks/roll/versions", "bot-alice", map[string]any{"text": text, "structure": "{}",
		"files": []map[string]any{file("concept", "plans/roll/playbook.md", concept), file("include:work/frag.md", "work/frag.md", frag)}})
	if w.Code != http.StatusCreated {
		t.Fatalf("share: %d %s", w.Code, w.Body.String())
	}
	e.refresh()
	vs, _ := e.p.store.Versions("roll")
	vi, _ := e.p.verInfo(vs[len(vs)-1])
	if got := strings.Join(vi.placeholders(), ","); got != "EXTRA,HOST,TAG" {
		t.Fatalf("a placeholder of an include named by an unclean path: %s", got)
	}
}

// ── the second review of D80 ─────────────────────────────────────────────────────────────────────────────────────────────────

func TestGoCardNeverShowsAPartOfASecretAtTheCutOfAStep(t *testing.T) {
	e := newTrigEnv(t)
	concept := strings.Replace(rollConcept, "TAG matches /v[0-9]+/", "TAG matches /v[0-9]+/; API_TOKEN matches /[a-z0-9]+/", 1)
	concept = strings.Replace(concept, "roll ${TAG} on ${HOST}", "roll ${TAG} on ${HOST} "+strings.Repeat("x", 80)+" with ${API_TOKEN}", 1)
	concept = strings.Replace(concept, "Goal: the release runs on the host", "Goal: the release runs with ${API_TOKEN}", 1)
	e.shareConceptText(fmt.Sprintf(concept, "", ""), "HOST=host-a\nTAG=v1\nAPI_TOKEN=abc\n")
	if w := e.giveStanding("alice"); w.Code != http.StatusCreated {
		t.Fatal(w.Body.String())
	}
	token := "tokenabcdefgh0123456789abcdef"
	e.requested("bot-alice", map[string]string{"HOST": "host-a", "TAG": "v2", "API_TOKEN": token})
	_, o := e.lastCard()
	all := fmt.Sprint(o.Spec)
	t.Logf("autorun card block:\n%s", o.Spec["commands"].([]string)[0])
	for n := 6; n <= len(token); n += 4 {
		if strings.Contains(all, token[:n]) {
			t.Fatalf("a part of the secret (%d characters) is on the card:\n%s", n, all)
		}
	}
}

func TestGoalOfTheCardMasksSecretsAndEscapesMentionsAndMarkup(t *testing.T) {
	e := newTrigEnv(t)
	concept := strings.Replace(tmplConcept(), "Goal: the release runs on the host", "Goal: the release runs on ${HOST}", 1)
	e.shareTemplate(concept)
	e.agreeLatest()
	e.requested("alice", map[string]string{"HOST": "@channel `x` *bold* [l](http://x)", "TAG": "v2"})
	_, o := e.lastCard()
	why := o.Spec["why"].(string)
	for _, bad := range []string{"@channel", "`", "*bold*", "[l]("} {
		if strings.Contains(why, bad) {
			t.Fatalf("the goal on the card carries %q: %s", bad, why)
		}
	}
}

func TestGoNoneWithAStartWithNoValuesOnABlockConceptBeginsAsBefore(t *testing.T) {
	e := newTrigEnv(t)
	concept := strings.NewReplacer("${TAG}", "v1", "${HOST}", "host-a").Replace(fmt.Sprintf(rollConcept, "Go: none", ""))
	e.shareConceptText(concept, "")
	if w := e.giveStanding("alice"); w.Code != http.StatusCreated {
		t.Fatalf("standing: %d %s", w.Code, w.Body.String())
	}
	id := e.requested("alice", nil)
	if r := e.run(id); r.GoCard != "" || r.Phase == PhaseRequested {
		t.Fatalf("a Start that brought no values is as it was under Go: none: %+v", r)
	}
}

func TestAConceptWithNoPlaceholderAndNoValuesIsAnOrdinaryPlaybook(t *testing.T) {
	e := newTrigEnv(t)
	plain := strings.NewReplacer("${TAG}", "v1", "${HOST}", "host-a").Replace(strings.Replace(tmplConcept(), "Approvers: alice, carol", "Approvers: alice, carol\nGo: none", 1))
	e.shareTemplate(plain)
	e.agreeLatest()
	vs, _ := e.p.store.Versions("roll")
	if vi, _ := e.p.verInfo(vs[len(vs)-1]); vi.template {
		t.Fatal("no placeholder: not a template")
	}
	id := e.requested("alice", nil)
	if r := e.run(id); r.GoCard != "" || r.Phase == PhaseRequested {
		t.Fatalf("an ordinary playbook under Go: none begins with no card: %+v", r)
	}
}

func manySteps(n int) string {
	out := ""
	for i := 1; i <= n; i++ {
		out += fmt.Sprintf("\nstep %04d-s\n  who:     alice-builder\n  say:     Step number %d\n  after:   0100-roll\n  do       roll ${TAG} on ${HOST} %s\n  ensure   ok exits 0\n  else     stop\n", 300+i, i, strings.Repeat("w", 150))
	}
	return out
}

func TestGoCardPutsTheLeftOutStepsFirstAndFoldsTheDoLinesFirst(t *testing.T) {
	e := newTrigEnv(t)
	concept := strings.Replace(effectConcept, "  else     stop\n```", "  else     stop\n"+manySteps(60)+"```", 1)
	e.shareTemplate(concept)
	e.agreeLatest()
	e.requested("alice", map[string]string{"HOST": "host-b", "TAG": "v7"})
	_, o := e.lastCard()
	block := o.Spec["commands"].([]string)[0]
	iNot, iDo, iFold := strings.Index(block, "not run: 0200-notify"), strings.Index(block, "0100-roll: roll v7"), strings.Index(block, "… and ")
	if iNot < 0 || iDo < 0 || iFold < 0 || !(iNot < iDo && iDo < iFold) {
		t.Fatalf("the left-out steps come first and the fold last (%d %d %d):\n%.600s", iNot, iDo, iFold, block)
	}
	if strings.Contains(block, "/plug/") || strings.Contains(block, "http") {
		t.Fatalf("the link to the full text is outside the code block:\n%.600s", block)
	}
}

func TestGoCardQuotesTheDifferingValuesAndKeepsCyrillicReadable(t *testing.T) {
	e := newTrigEnv(t)
	concept := tmplConcept()
	text, _ := Assemble(concept, "HOST=host-a\nTAG=v1\n", nil, "roll")
	e.do("POST", "/api/v1/playbooks/roll/versions", "bot-alice", map[string]any{"text": text, "structure": "{}",
		"files": []map[string]any{file("concept", "plans/roll/playbook.md", concept), file("values", "runs/v.env", "HOST=host-a\nTAG=v1\n")}})
	e.refresh()
	e.agreeLatest()
	e.requested("alice", map[string]string{"HOST": "хост-б", "TAG": "v1"})
	_, o := e.lastCard()
	block := o.Spec["commands"].([]string)[0]
	if !strings.Contains(block, `values differ from the agreed ones: HOST ("host-a" → "хост-б")`) || !strings.Contains(block, `HOST="хост-б"`) {
		t.Fatalf("the differing value is quoted and Cyrillic is left readable:\n%s", block)
	}
}

func TestStartValuesRefuseCharactersThatLookLikeNothing(t *testing.T) {
	e := newTrigEnv(t)
	e.shareTemplate(tmplConcept())
	e.agreeLatest()
	for _, v := range []string{"hostㅤa", "hostﾠa", "host⠀a", "hostá"} {
		w := e.request("alice", map[string]string{"HOST": v, "TAG": "v2"})
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "invisible or combining") {
			t.Errorf("%q: %d %s", v, w.Code, w.Body.String())
		}
	}
}
