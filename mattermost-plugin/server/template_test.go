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
	for _, want := range []string{"start run " + id + " of roll", "{HOST=host-b, TAG=v7}"} {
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
