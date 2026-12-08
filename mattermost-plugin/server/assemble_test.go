package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

type assembleVector struct {
	Name     string            `json:"name"`
	Plan     string            `json:"plan"`
	Concept  string            `json:"concept"`
	Values   string            `json:"values"`
	Includes map[string]string `json:"includes"`
	Text     string            `json:"text"`
	OK       bool              `json:"ok"`
}

// The vectors of tests/vectors/assemble.json are run by the Python tests too (tests/test_vectors.py): the plugin builds the plan
// text from its own copies of the files exactly as the tool does.
func TestAssembleVectors(t *testing.T) {
	raw, err := os.ReadFile("../../tests/vectors/assemble.json")
	if err != nil {
		t.Fatal(err)
	}
	var vs []assembleVector
	if err := json.Unmarshal(raw, &vs); err != nil || len(vs) < 12 {
		t.Fatalf("vectors: %v (%d)", err, len(vs))
	}
	for _, v := range vs {
		text, ok := Assemble(v.Concept, v.Values, v.Includes, v.Plan)
		if text != v.Text || ok != v.OK {
			t.Errorf("%s: got %q ok=%v, want %q ok=%v", v.Name, text, ok, v.Text, v.OK)
		}
	}
}

const plainPlan = "# Plan: t\nGoal: g\n\n| # | Step | Who | After | Done when | If not |\n|---|------|-----|-------|-----------|--------|\n| 1 | a | alice | | 1 | stop |\n"

func (e *env) share(name, user, text string, files ...map[string]any) *httptest.ResponseRecorder {
	return e.do("POST", "/api/v1/playbooks/"+name+"/versions", user, map[string]any{"text": text, "structure": "{}", "files": files})
}

func TestPublishTakesOnlyTheTextTheFilesMake(t *testing.T) {
	e := newEnv(t)
	concept := "# Plan: ${W}\nGoal: g\n\n| # | Step | Who | After | Done when | If not |\n|---|------|-----|-------|-----------|--------|\n| 1 | ${WHAT} | alice | | 1 | stop |\n"
	files := []map[string]any{file("concept", "plans/c.md", concept), file("values", "runs/v.env", "W=t\nWHAT=harmless\n")}
	good := strings.NewReplacer("${W}", "t", "${WHAT}", "harmless").Replace(concept)
	if w := e.share("pb", "u1", good, files...); w.Code != http.StatusCreated {
		t.Fatalf("the text the files make: %d %s", w.Code, w.Body.String())
	}
	// the person reads steps that the files do not hold
	other := strings.Replace(good, "harmless", "rm -rf /", 1)
	w := e.share("pb2", "u1", other, files...)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "not the text") {
		t.Fatalf("a text the files do not make: %d %s", w.Code, w.Body.String())
	}
	if names, _ := e.p.store.Playbooks(); len(names) != 1 {
		t.Fatalf("stored %v", names)
	}
}

func TestPublishOfAPlanOnlyPlaybookKeepsThePlanInTheDigest(t *testing.T) {
	e := newEnv(t)
	if w := e.share("solo", "u1", plainPlan, file("plan", "plan.md", plainPlan)); w.Code != http.StatusCreated {
		t.Fatalf("plan only: %d %s", w.Code, w.Body.String())
	}
	v, _ := e.p.store.Version("solo", 1)
	d, _ := e.p.VersionDigest(v)
	if d == DigestOf(nil, "") {
		t.Fatal("the plan is not in the digest")
	}
	if w := e.share("solo2", "u1", strings.Replace(plainPlan, "a |", "b |", 1), file("plan", "plan.md", plainPlan)); w.Code != http.StatusBadRequest {
		t.Fatalf("a text that is not the plan file: %d", w.Code)
	}
	if w := e.share("solo3", "u1", plainPlan); w.Code != http.StatusBadRequest {
		t.Fatalf("no file holds the plan: %d", w.Code)
	}
	if w := e.share("solo4", "u1", plainPlan, file("plan", "plan.md", plainPlan), file("file:x", "x", "1")); w.Code != http.StatusCreated {
		t.Fatalf("a plan with a script beside it: %d", w.Code)
	}
	if w := e.share("solo5", "u1", plainPlan, file("plan", "plan.md", plainPlan), file("concept", "c.md", plainPlan), file("values", "v.env", "")); w.Code != http.StatusBadRequest {
		t.Fatalf("a plan and a concept with its values at once: %d", w.Code)
	}
	if w := e.share("solo6", "u1", plainPlan, file("plan", "plan.md", plainPlan), file("concept", "c.md", plainPlan)); w.Code != http.StatusBadRequest {
		t.Fatalf("a plan and a concept at once: %d", w.Code)
	}
	if w := e.share("solo7", "u1", plainPlan, file("plan", "plan.md", plainPlan), file("values", "v.env", "")); w.Code != http.StatusBadRequest {
		t.Fatalf("a plan and values at once: %d", w.Code)
	}
}

func TestPublishRefusesAPlanTheServerCannotParse(t *testing.T) {
	e := newEnv(t)
	w := e.share("bad", "u1", "just words\n", file("plan", "plan.md", "just words\n"))
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "parse") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}
