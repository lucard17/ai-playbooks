package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
)

func hexsha(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func file(key, path, content string) map[string]any {
	return map[string]any{"key": key, "path": path, "exec": false, "sha256": hexsha([]byte(content)), "data": base64.StdEncoding.EncodeToString([]byte(content))}
}

type env struct {
	t *testing.T
	p *Plugin
}

func newEnv(t *testing.T) *env {
	p := newPlugin("postgres")
	if err := p.OnActivate(); err != nil {
		t.Fatal(err)
	}
	return &env{t, p}
}

func (e *env) do(method, path, user string, body any) *httptest.ResponseRecorder {
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	r := httptest.NewRequest(method, path, rd)
	if user != "" {
		r.Header.Set("Mattermost-User-Id", user)
	}
	w := httptest.NewRecorder()
	e.p.ServeHTTP(nil, w, r)
	return w
}

// publish shares a plan whose one file `plan` holds the text; a text that is not a plan (most tests care only that the texts
// differ) is made the goal of one. `share` (assemble_test.go) sends exactly what it is given.
func (e *env) publish(name, user string, text string, files ...map[string]any) *httptest.ResponseRecorder {
	if plan, _ := ParsePlan(text); plan == nil && strings.TrimSpace(text) != "" && len(text) <= maxTextSize {
		text = strings.ReplaceAll(plainPlan, "Goal: g", "Goal: "+strings.NewReplacer("\n", " ", "\r", " ").Replace(text))
	}
	if strings.TrimSpace(text) != "" && len(text) <= maxTextSize {
		files = append([]map[string]any{file("plan", "plan.md", text)}, files...)
	}
	return e.share(name, user, text, files...)
}

func decode(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("not JSON: %s", w.Body.String())
	}
	return m
}

func TestPublishNeedsAKnownAccount(t *testing.T) {
	e := newEnv(t)
	if w := e.publish("delivery", "", "plan"); w.Code != http.StatusUnauthorized {
		t.Fatalf("no header: %d", w.Code)
	}
	if w := e.publish("delivery", "ghost", "plan"); w.Code != http.StatusForbidden {
		t.Fatalf("unknown account: %d", w.Code)
	}
	// the identity is the header alone: a user id in the body or the query is ignored
	r := httptest.NewRequest("POST", "/api/v1/playbooks/delivery/versions?user_id=u1", strings.NewReader(`{"text":"plan","user_id":"u1","shared_by":"u1"}`))
	w := httptest.NewRecorder()
	e.p.ServeHTTP(nil, w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("body identity: %d", w.Code)
	}
	if names, _ := e.p.store.Playbooks(); len(names) != 0 {
		t.Fatalf("stored %v", names)
	}
}

func TestPublishStoresVersionsAndFilesOnce(t *testing.T) {
	e := newEnv(t)
	w := e.publish("delivery", "u1", "plan v1", file("file:plans/delivery.md", "plans/delivery.md", "C"), file("file:move.sh", "move.sh", "echo"))
	m := decode(t, w)
	if w.Code != http.StatusCreated || m["version"] != float64(1) || m["created"] != true {
		t.Fatalf("first share: %d %v", w.Code, m)
	}
	// the same content again: no new version
	w = e.publish("delivery", "u1", "plan v1", file("file:plans/delivery.md", "plans/delivery.md", "C"), file("file:move.sh", "move.sh", "echo"))
	m = decode(t, w)
	if w.Code != http.StatusOK || m["version"] != float64(1) || m["created"] != false {
		t.Fatalf("same content: %d %v", w.Code, m)
	}
	// a changed script: version 2; the unchanged concept is stored once
	w = e.publish("delivery", "u1", "plan v1", file("file:plans/delivery.md", "plans/delivery.md", "C"), file("file:move.sh", "move.sh", "echo 2"))
	if m = decode(t, w); w.Code != http.StatusCreated || m["version"] != float64(2) {
		t.Fatalf("changed file: %d %v", w.Code, m)
	}
	ms := e.p.store.(*MemoryStore)
	if len(ms.blobs) != 4 {
		t.Fatalf("blobs = %d, want 4 (the plan, C, echo, echo 2)", len(ms.blobs))
	}
	// the earlier version stays readable, with its own script
	w = e.do("GET", "/api/v1/playbooks/delivery/versions/1/file?key=file:move.sh", "u1", nil)
	if w.Code != 200 || w.Body.String() != "echo" {
		t.Fatalf("v1 file: %d %q", w.Code, w.Body.String())
	}
	w = e.do("GET", "/api/v1/playbooks/delivery/versions/2/file?key=file:move.sh", "u1", nil)
	if w.Body.String() != "echo 2" {
		t.Fatalf("v2 file: %q", w.Body.String())
	}
	w = e.do("GET", "/api/v1/playbooks/delivery/versions/2", "u1", nil)
	v2 := decode(t, w)
	if v2["shared_by"] != "u1" {
		t.Fatalf("shared_by comes from the header: %v", v2)
	}
	sizes := map[string]float64{}
	for _, f := range v2["files"].([]any) {
		m := f.(map[string]any)
		sizes[m["key"].(string)] = m["size"].(float64)
	}
	if sizes["file:plans/delivery.md"] != 1 || sizes["file:move.sh"] != 6 {
		t.Fatalf("sizes in the version answer: %v", sizes)
	}
	if got, _ := e.p.store.Version("delivery", 2); got.Files[0].Size != 0 {
		t.Fatalf("the version answer changed the store's own copy")
	}
}

func TestPublishChecksTheInput(t *testing.T) {
	e := newEnv(t)
	bad := file("file:c.md", "c.md", "C")
	bad["sha256"] = hexsha([]byte("other"))
	abs := file("concept", "/etc/passwd", "C")
	up := file("concept", "../x", "C")
	cases := map[string]*httptest.ResponseRecorder{
		"sha mismatch":  e.publish("d", "u1", "p", bad),
		"absolute path": e.publish("d", "u1", "p", abs),
		"parent path":   e.publish("d", "u1", "p", up),
		"duplicate key": e.publish("d", "u1", "p", file("k", "a", "1"), file("k", "b", "2")),
		"empty text":    e.publish("d", "u1", "  "),
		"bad name":      e.publish("Bad_Name", "u1", "p"),
	}
	for what, w := range cases {
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", what, w.Code, w.Body.String())
		}
	}
	many := make([]map[string]any, maxFiles+1)
	for i := range many {
		many[i] = file("k"+string(rune('a'+i%26))+strings.Repeat("x", i), "f", "x")
	}
	if w := e.publish("d", "u1", "p", many...); w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("too many files: %d", w.Code)
	}
	big := file("k", "f", strings.Repeat("x", maxBytes+1))
	if w := e.publish("d", "u1", "p", big); w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("too many bytes: %d", w.Code)
	}
	if names, _ := e.p.store.Playbooks(); len(names) != 0 {
		t.Fatalf("a refused share stored %v", names)
	}
}

func TestReadsNeedAnAccountAndFindThings(t *testing.T) {
	e := newEnv(t)
	e.publish("delivery", "u1", "plan", file("file:c.md", "c.md", "C"))
	if w := e.do("GET", "/api/v1/playbooks", "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("list without account: %d", w.Code)
	}
	w := e.do("GET", "/api/v1/playbooks", "u9", nil)
	var list []map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &list)
	if len(list) != 1 || list[0]["name"] != "delivery" || list[0]["version"] != float64(1) {
		t.Fatalf("list = %v", list)
	}
	for path, want := range map[string]int{
		"/api/v1/playbooks/none/versions":                      404,
		"/api/v1/playbooks/delivery/versions/7":                404,
		"/api/v1/playbooks/delivery/versions/x":                400,
		"/api/v1/playbooks/delivery/versions/1/file?key=nokey": 404,
		"/api/v1/playbooks/delivery/diff?from=1":               400,
	} {
		if w := e.do("GET", path, "u1", nil); w.Code != want {
			t.Errorf("%s: %d, want %d", path, w.Code, want)
		}
	}
}

func TestDiffRoute(t *testing.T) {
	e := newEnv(t)
	e.publish("d", "u1", "line1\nline2\n", file("file:move.sh", "move.sh", "a\nb\nc\n"), file("file:c.md", "c.md", "same"), file("file:old", "old", "x"))
	e.publish("d", "u1", "line1\nline2 changed\n", file("file:move.sh", "move.sh", "a\nB\nc\n"), file("file:c.md", "c.md", "same"), file("file:new", "new", "y"))
	w := e.do("GET", "/api/v1/playbooks/d/diff?from=1&to=2", "u1", nil)
	var got struct {
		Text  struct{ Changed bool }
		Files []fileDiff
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if !got.Text.Changed {
		t.Fatal("text should differ")
	}
	status := map[string]string{}
	var script fileDiff
	for _, f := range got.Files {
		status[f.Key] = f.Status
		if f.Key == "file:move.sh" {
			script = f
		}
	}
	want := map[string]string{"file:c.md": "same", "file:move.sh": "changed", "file:new": "added", "file:old": "removed"}
	for k, v := range want {
		if status[k] != v {
			t.Errorf("%s: %q, want %q", k, status[k], v)
		}
	}
	var ops []string
	for _, d := range script.Diff {
		ops = append(ops, d.Op+d.Text)
	}
	if strings.Join(ops, "|") != " a|-b|+B| c" {
		t.Fatalf("diff = %v", ops)
	}
}

func TestLineDiff(t *testing.T) {
	d, ok := lineDiff("a\nb\nc\n", "a\nc\nd\n")
	if !ok {
		t.Fatal("not ok")
	}
	var ops []string
	for _, l := range d {
		ops = append(ops, l.Op+l.Text)
	}
	if strings.Join(ops, "|") != " a|-b| c|+d" {
		t.Fatalf("%v", ops)
	}
	if d, _ := lineDiff("", "x\n"); len(d) != 1 || d[0].Op != "+" {
		t.Fatalf("%v", d)
	}
	big := strings.Repeat("l\n", 3000)
	if _, ok := lineDiff(big, big+"x\n"); ok {
		t.Fatal("a huge diff should be refused")
	}
}

func TestPublishNameOwnership(t *testing.T) {
	e := newEnv(t)
	code := func(user string) int { return e.publish("delivery", user, "plan "+user, file("k", "a", user)).Code }
	if c := code("alice"); c != http.StatusCreated {
		t.Fatalf("the first account publishes: %d", c)
	}
	if c := code("bob"); c != http.StatusForbidden {
		t.Fatalf("a second account to an owned name: %d", c)
	}
	if c := code("bot-bob"); c != http.StatusForbidden {
		t.Fatalf("another person's bot: %d", c)
	}
	if c := code("bot-alice"); c != http.StatusCreated {
		t.Fatalf("the owner's bot: %d", c)
	}
	if c := code("alice"); c != http.StatusCreated {
		t.Fatalf("the owner again: %d", c)
	}
	ms := e.p.store.(*MemoryStore)
	blobs := len(ms.blobs)
	w := e.publish("delivery", "bob", "x", file("k", "a", "content only bob has"))
	if len(ms.blobs) != blobs {
		t.Fatalf("a refused account stored a copy: %d -> %d", blobs, len(ms.blobs))
	}
	if !strings.Contains(w.Body.String(), "belongs to another account") {
		t.Fatalf("the refusal says why: %s", w.Body.String())
	}
	vs, _ := e.p.store.Versions("delivery")
	if len(vs) != 3 {
		t.Fatalf("refused publishes stored versions: %d", len(vs))
	}
}

func TestPublishPersonForTheirOwnBotName(t *testing.T) {
	e := newEnv(t)
	if c := e.publish("botplan", "bot-alice", "p").Code; c != http.StatusCreated {
		t.Fatalf("a bot claims a name: %d", c)
	}
	if c := e.publish("botplan", "alice", "p2").Code; c != http.StatusCreated {
		t.Fatalf("the person that owns the bot: %d", c)
	}
	if c := e.publish("botplan", "bob", "p3").Code; c != http.StatusForbidden {
		t.Fatalf("another person: %d", c)
	}
	if c := e.publish("botplan", "bot-bob", "p4").Code; c != http.StatusForbidden {
		t.Fatalf("another person's bot: %d", c)
	}
}

func TestPublishFirstClaimIsKeptWhenTheInputIsBad(t *testing.T) {
	e := newEnv(t)
	if c := e.publish("delivery", "bob", "  ").Code; c != http.StatusBadRequest {
		t.Fatalf("%d", c)
	}
	// a refused input claims nothing: alice can still be the first
	if c := e.publish("delivery", "alice", "plan").Code; c != http.StatusCreated {
		t.Fatalf("%d", c)
	}
}

func TestPublishBodyAndTextLimits(t *testing.T) {
	e := newEnv(t)
	// a share that is whole and right, but for a structure that makes the body too big: only the body limit stops this one
	planFile, _ := json.Marshal(file("plan", "plan.md", plainPlan))
	huge := `{"text":` + strconv.Quote(plainPlan) + `,"files":[` + string(planFile) + `],"structure":"` + strings.Repeat("x", maxBody+10) + `"}`
	r := httptest.NewRequest("POST", "/api/v1/playbooks/d/versions", strings.NewReader(huge))
	r.Header.Set("Mattermost-User-Id", "alice")
	w := httptest.NewRecorder()
	e.p.ServeHTTP(nil, w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("a body over the limit: %d", w.Code)
	}
	// a plan that is whole and right, but for a line of padding that makes it longer than the limit
	long := plainPlan + strings.Repeat("x", maxTextSize)
	if w := e.share("d", "alice", long, file("plan", "plan.md", long)); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "too long") {
		t.Fatalf("a text over the limit: %d %s", w.Code, w.Body.String())
	}
	if w := e.share("d", "alice", plainPlan, file("plan", "plan.md", plainPlan)); w.Code != http.StatusCreated {
		t.Fatalf("the same plan within the limit: %d", w.Code)
	}
}

func TestBadPaths(t *testing.T) {
	for _, bad := range []string{"", "/abs", "../x", "a/../b", "a/./b", "..", `a\b`, "a//b"} {
		if !badPath(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
	for _, good := range []string{"a", "scripts/move.sh", "work-plans/x/plan.md"} {
		if badPath(good) {
			t.Errorf("%q refused", good)
		}
	}
}

// raceStore shows the owner as free, as a store does for the account that loses a race to publish a new name.
type raceStore struct{ *MemoryStore }

func (raceStore) Owner(string) (string, error) { return "", ErrNotFound }

func TestTheStoreRefusesWhatTheEarlyCheckMissed(t *testing.T) {
	e := newEnv(t)
	if c := e.publish("delivery", "alice", "plan").Code; c != http.StatusCreated {
		t.Fatalf("%d", c)
	}
	e.p.store = raceStore{e.p.store.(*MemoryStore)}
	if c := e.publish("delivery", "bob", "other plan").Code; c != http.StatusForbidden {
		t.Fatalf("the store let bob in: %d", c)
	}
}

type textVector struct {
	Name   string `json:"name"`
	Text   string `json:"text"`
	SHA256 string `json:"sha256"`
}

// The vectors of tests/vectors/ are run by the Python tests too: the text goes in and out byte for byte, with the same sha256.
func TestExpandedTextVectors(t *testing.T) {
	raw, err := os.ReadFile("../../tests/vectors/expanded-text.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors []textVector
	if err := json.Unmarshal(raw, &vectors); err != nil || len(vectors) < 6 {
		t.Fatalf("vectors: %v (%d)", err, len(vectors))
	}
	e := newEnv(t)
	for _, v := range vectors {
		name := strings.ReplaceAll(v.Name, "_", "-")
		// the store takes the text as it is (the route's own checks are in assemble_test.go)
		if _, _, err := e.p.store.AddVersion(Version{Playbook: name, Text: v.Text, TextSHA: hexsha([]byte(v.Text)), SharedBy: "u1"}, func(string) bool { return true }); err != nil {
			t.Fatalf("%s: %v", v.Name, err)
		}
		got, err := e.p.store.Version(name, 1)
		if err != nil || got.Text != v.Text || got.TextSHA != v.SHA256 {
			t.Errorf("%s: stored %q sha %s, want %q sha %s (%v)", v.Name, got.Text, got.TextSHA, v.Text, v.SHA256, err)
		}
	}
}

func TestPublishBotsOfOnePersonShareNames(t *testing.T) {
	e := newEnv(t)
	if c := e.publish("shared", "bot-alice", "p").Code; c != http.StatusCreated {
		t.Fatalf("bot A claims: %d", c)
	}
	if c := e.publish("shared", "bot-alice2", "p2").Code; c != http.StatusCreated {
		t.Fatalf("another bot of the same person: %d", c)
	}
	if c := e.publish("shared", "alice", "p3").Code; c != http.StatusCreated {
		t.Fatalf("the person: %d", c)
	}
	if c := e.publish("shared", "bot-bob", "p4").Code; c != http.StatusForbidden {
		t.Fatalf("a bot of another person: %d", c)
	}
	if c := e.publish("shared", "bob", "p5").Code; c != http.StatusForbidden {
		t.Fatalf("another person: %d", c)
	}
	// and the other way: a person's name is open to her bots only
	e.publish("mine", "alice", "p")
	if c := e.publish("mine", "bot-alice2", "q").Code; c != http.StatusCreated {
		t.Fatalf("her second bot: %d", c)
	}
}

const tablePlan = "# Playbook: t\nGoal: g\nApprovers: alice\n| # | Step | Who | After | Done when | If not |\n|---|---|---|---|---|---|\n| 1 | a | builder | | 1 | stop |\n"

func TestVersionShowsTheStepsTheServerParsed(t *testing.T) {
	e := newEnv(t)
	// the structure the publisher sends claims a step that is not in the text: it is not what the page shows
	lie := `{"steps":[{"num":99,"who":"nobody","what":"never"}]}`
	w := e.do("POST", "/api/v1/playbooks/delivery/versions", "alice", map[string]any{"text": tablePlan, "structure": lie, "files": []map[string]any{
		file("plan", "plan.md", tablePlan)}})
	if w.Code != http.StatusCreated {
		t.Fatalf("share: %d %s", w.Code, w.Body.String())
	}
	m := decode(t, e.do("GET", "/api/v1/playbooks/delivery/versions/1", "bob", nil))
	steps := m["plan"].(map[string]any)["steps"].([]any)
	if len(steps) != 1 || steps[0].(map[string]any)["who"] != "builder" {
		t.Fatalf("plan steps: %v", steps)
	}
	if fp := m["fingerprints"].(map[string]any); len(fp) != 1 || fp["1"] == "" {
		t.Fatalf("fingerprints: %v", fp)
	}
	if ap := m["approvers"].([]any); len(ap) != 1 || ap[0] != "alice" {
		t.Fatalf("approvers: %v", ap)
	}
	want := DigestOf([]FileRef{{Key: "plan", Path: "plan.md", SHA256: hexsha([]byte(tablePlan))}}, "")
	if m["digest"] != want {
		t.Fatalf("digest %v, want %s", m["digest"], want)
	}
	// a text that does not parse: no plan, and the plugin's own reasons
	if _, _, err := e.p.store.AddVersion(Version{Playbook: "broken", Text: "just words", Structure: lie, SharedBy: "alice"}, func(string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	m = decode(t, e.do("GET", "/api/v1/playbooks/broken/versions/1", "alice", nil))
	if m["plan"] != nil || len(m["plan_errors"].([]any)) == 0 {
		t.Fatalf("unreadable text: plan %v errors %v", m["plan"], m["plan_errors"])
	}
}

func TestAFileEntryWhoseKeyAndPathDisagreeIsRefused(t *testing.T) {
	e := newEnv(t)
	for name, f := range map[string]map[string]any{
		"a byte key with another path":          file("file:move.sh", "other.sh", "echo"),
		"a concept file with another path":      file("concept-file:a/b.sh", "a/c.sh", "echo"),
		"the plan file with the executable bit": func() map[string]any { m := file("plan", "plan.md", plainPlan); m["exec"] = true; return m }(),
	} {
		w := e.share("bad-"+strings.ReplaceAll(strings.ToLower(name[:6]), " ", ""), "u1", plainPlan, f)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "bad file entry") {
			t.Errorf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}
	if w := e.share("fine", "u1", plainPlan, file("plan", "plan.md", plainPlan), file("file:s/move.sh", "s/move.sh", "echo")); w.Code != http.StatusCreated {
		t.Errorf("a byte key with its own path: %d %s", w.Code, w.Body.String())
	}
}
