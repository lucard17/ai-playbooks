package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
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

const plainPlan = "# Playbook: t\nGoal: g\n\n| # | Step | Who | After | Done when | If not |\n|---|------|-----|-------|-----------|--------|\n| 1 | a | alice | | 1 | stop |\n"

func (e *env) share(name, user, text string, files ...map[string]any) *httptest.ResponseRecorder {
	return e.do("POST", "/api/v1/playbooks/"+name+"/versions", user, map[string]any{"text": text, "structure": "{}", "files": files})
}

func TestPublishTakesOnlyTheTextTheFilesMake(t *testing.T) {
	e := newEnv(t)
	concept := "# Playbook: ${W}\nGoal: g\n\n| # | Step | Who | After | Done when | If not |\n|---|------|-----|-------|-----------|--------|\n| 1 | ${WHAT} | alice | | 1 | stop |\n"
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

// bytesAllocated is what `f` allocated, for the tests that say an assembly stops at its cap instead of building the whole text.
func bytesAllocated(f func()) uint64 {
	var a, b runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&a)
	f()
	runtime.ReadMemStats(&b)
	return b.TotalAlloc - a.TotalAlloc
}

// A few hundred kilobytes of input must not become tens of megabytes of text: the assembly stops as soon as the text is larger than
// the cap a request's text has (maxTextSize), whatever the amplification (an include line repeated, a value used again and again).
func TestTheAssemblyStopsAtTheTextCap(t *testing.T) {
	body := strings.Repeat("x", 1000) + "\n"
	cases := map[string]struct {
		concept, values string
		includes        map[string]string
	}{
		"a loop of 100k include lines": {strings.Repeat("# include: a.md\n", 100000), "", map[string]string{"a.md": body}},
		"a value used 100k times":      {strings.Repeat("${A}\n", 100000), "A=" + strings.Repeat("v", 1000), nil},
		"a value in every include":     {"# include: a.md\n", "A=" + strings.Repeat("v", 1000), map[string]string{"a.md": strings.Repeat("${A}\n", 100000)}},
	}
	for name, c := range cases {
		var text string
		var ok, big bool
		alloc := bytesAllocated(func() { text, ok, big = AssembleMax(c.concept, c.values, c.includes, "pb", maxTextSize) })
		if !big || ok || len(text) > maxTextSize {
			t.Errorf("%s: big=%v ok=%v len=%d", name, big, ok, len(text))
		}
		if alloc > 64<<20 { // the cap, the builders and the match lists: tens of megabytes, not the hundreds an unbounded build takes
			t.Errorf("%s: %d bytes allocated for an input of %d", name, alloc, len(c.concept)+len(c.values))
		}
	}
	// a text exactly at the cap is built, one byte more is not
	at := strings.Repeat("a", maxTextSize-1) + "\n"
	if text, ok, big := AssembleMax(at, "", nil, "pb", maxTextSize); !ok || big || len(text) != maxTextSize {
		t.Errorf("a text at the cap: ok=%v big=%v len=%d", ok, big, len(text))
	}
	if _, _, big := AssembleMax(at+"b", "", nil, "pb", maxTextSize); !big {
		t.Error("a text over the cap is built")
	}
	// the cap counts the text that is made (`$${` is three bytes of the files and two of the text)
	lit := strings.Repeat("$${", maxTextSize/2)
	if text, ok, big := AssembleMax(lit, "", nil, "pb", maxTextSize); !ok || big || len(text) != 2*(maxTextSize/2) {
		t.Errorf("literals: ok=%v big=%v len=%d", ok, big, len(text))
	}
	// no cap, as the vectors read it
	if text, ok := Assemble(strings.Repeat("# include: a.md\n", 2000), "", map[string]string{"a.md": body}, "pb"); !ok || len(text) < 2000*1001 {
		t.Errorf("Assemble without a cap: ok=%v len=%d", ok, len(text))
	}
}

// Matches that make no text are bounded too: a 4 MB concept of `${A}` with A empty, or of include lines of an empty file, makes
// no text at all, but a list of all its matches is hundreds of megabytes. The number of placeholders and include lines the
// assembly walks is capped, whatever they make.
func TestTheMatchListsOfAHugeConceptStayBounded(t *testing.T) {
	const size = 4 << 20
	cases := map[string]struct {
		concept, values string
		includes        map[string]string
	}{
		"4 MB of an empty value":          {strings.Repeat("${A}", size/4), "A=", nil},
		"4 MB of include lines":           {strings.Repeat("# include: a\n", size/13), "", map[string]string{"a": ""}},
		"4 MB of empty values in include": {"# include: a\n", "A=", map[string]string{"a": strings.Repeat("${A}", size/4)}},
		"4 MB of unknown names":           {strings.Repeat("${A}", size/4), "", nil},
		"4 MB of escaped marks":           {strings.Repeat("$${A}", size/5), "", nil},
	}
	for name, c := range cases {
		var ok, big bool
		alloc := bytesAllocated(func() { _, ok, big = AssembleMax(c.concept, c.values, c.includes, "pb", maxTextSize) })
		if !big || ok {
			t.Errorf("%s: big=%v ok=%v", name, big, ok)
		}
		if alloc > 64<<20 {
			t.Errorf("%s: %d bytes allocated", name, alloc)
		}
	}
	// just past the number cap, with text far below the text cap: the walk is refused, not cut short into a wrong text
	past := maxMatches + 2
	short := map[string]struct {
		concept, values string
		includes        map[string]string
	}{
		"include lines":                  {strings.Repeat("# include: a\n", past), "", map[string]string{"a": ""}},
		"escaped marks":                  {strings.Repeat("$${A}", past), "", nil},
		"empty values":                   {strings.Repeat("${A}", past), "A=", nil},
		"empty values from an include":   {"# include: a\n", "A=", map[string]string{"a": strings.Repeat("${A}", past)}},
		"a name that only the tail uses": {strings.Repeat("${A}", past) + "${B}", "A=\nB=", nil},
	}
	for name, c := range short {
		if _, ok, big := AssembleMax(c.concept, c.values, c.includes, "pb", maxTextSize); !big || ok {
			t.Errorf("%s: big=%v ok=%v", name, big, ok)
		}
		if _, ok := Assemble(c.concept, c.values, c.includes, "pb"); !ok && name != "a name that only the tail uses" {
			t.Errorf("%s: an uncapped assembly refuses it", name)
		}
	}
	// a plan with many placeholders under the bound is built as before
	if text, ok, big := AssembleMax(strings.Repeat("${A}\n", 50000), "A=v", nil, "pb", maxTextSize); !ok || big || len(text) != 100000 {
		t.Errorf("50k placeholders: ok=%v big=%v len=%d", ok, big, len(text))
	}
	if text, ok, big := AssembleMax(strings.Repeat("# include: a\n", 50000), "", map[string]string{"a": "x"}, "pb", maxTextSize); !ok || big || len(text) < 100000 {
		t.Errorf("50k includes: ok=%v big=%v len=%d", ok, big, len(text))
	}
	// the share's own path says "too long" (the allocation is measured where the text is made: the request's own bytes are the test's)
	files := map[string][]byte{"concept": []byte(strings.Repeat("${A}", size/4)), "values": []byte("A=\n")}
	var err error
	if alloc := bytesAllocated(func() { _, err = textOfVersion("pb", files, maxTextSize) }); err != errTooLong || alloc > 64<<20 {
		t.Fatalf("share: %v, %d bytes", err, alloc)
	}
	e := newEnv(t)
	if w := e.share("empty", "u1", plainPlan, file("concept", "c.md", strings.Repeat("${A}", size/4)), file("values", "v.env", "A=\n")); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "too long") {
		t.Fatalf("share: %d %s", w.Code, w.Body.String())
	}
}

func TestAnAmplifyingShareIsRefusedBeforeItIsBuilt(t *testing.T) {
	e := newEnv(t)
	files := []map[string]any{file("concept", "c.md", strings.Repeat("# include: a.md\n", 80000)), file("values", "v.env", "X=1\n"),
		file("include:a.md", "a.md", strings.Repeat("x", 1000)+"\n")}
	var w *httptest.ResponseRecorder
	alloc := bytesAllocated(func() { w = e.share("amp", "u1", plainPlan, files...) })
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "too long") {
		t.Fatalf("an amplifying share: %d %s", w.Code, w.Body.String())
	}
	if alloc > 64<<20 {
		t.Fatalf("%d bytes allocated for a share of about 2 MB", alloc)
	}
	if names, _ := e.p.store.Playbooks(); len(names) != 0 {
		t.Fatalf("stored %v", names)
	}
}

// The name's owner is asked before anything is built: an account that may not publish the name gets no assembly at all.
func TestAnAccountThatMayNotPublishTheNameIsRefusedBeforeTheFilesAreAssembled(t *testing.T) {
	e := newEnv(t)
	if w := e.share("pb", "u1", plainPlan, file("plan", "plan.md", plainPlan)); w.Code != http.StatusCreated {
		t.Fatalf("the first share: %d %s", w.Code, w.Body.String())
	}
	files := []map[string]any{file("concept", "c.md", strings.Repeat("# include: a.md\n", 80000)), file("values", "v.env", "X=1\n"),
		file("include:a.md", "a.md", strings.Repeat("x", 1000)+"\n")}
	var w *httptest.ResponseRecorder
	alloc := bytesAllocated(func() { w = e.share("pb", "u2", "anything", files...) })
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "belongs to another account") {
		t.Fatalf("another account's amplifying share: %d %s", w.Code, w.Body.String())
	}
	if alloc > 24<<20 {
		t.Fatalf("%d bytes allocated for a share that is refused by its owner check", alloc)
	}
}

func TestAShareOfATextThatIsNoPlanIsRefusedAndStoresNothing(t *testing.T) {
	e := newEnv(t)
	text := "just words\n"
	w := e.share("words", "u1", text, file("plan", "plan.md", text))
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "cannot parse") {
		t.Fatalf("a text the server cannot read: %d %s", w.Code, w.Body.String())
	}
	if names, _ := e.p.store.Playbooks(); len(names) != 0 {
		t.Fatalf("stored %v", names)
	}
}
