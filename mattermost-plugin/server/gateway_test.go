package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The plugin's half of role-without-bot (openspec/changes/role-without-bot): a role without a bot of its own reads
// runs through ai-most's gateway bot with a signed role assertion; the party rule and the audit line.

const (
	gwNow   = int64(1700000000)
	gwKey   = "gateway-test-key-4f9c2a"
	gwLogin = "gateway-bot"
	gwUID   = "gateway-bot-id"
)

func (e *env) gwSetup() {
	srv := e.p.API.(fakeAPI).srv
	srv.users[gwUID] = gwLogin
	srv.settings["GatewayAccount"] = gwLogin
	srv.settings["GatewayKey"] = gwKey
	e.p.clock = func() time.Time { return time.Unix(gwNow, 0) }
}

func gwRequest(e *env, method, path, user, body string, hdr http.Header) *httptest.ResponseRecorder {
	var rd io.Reader = http.NoBody
	if body != "" {
		rd = strings.NewReader(body)
	}
	r := httptest.NewRequest(method, path, rd)
	if user != "" {
		r.Header.Set("Mattermost-User-Id", user)
	}
	for k, vs := range hdr {
		for _, v := range vs {
			r.Header.Add(k, v)
		}
	}
	w := httptest.NewRecorder()
	e.p.ServeHTTP(nil, w, r)
	return w
}

// gwSignedPath is the path the bridge signed: the plugin prefix plus the forwarded path with its query.
func gwSignedPath(pluginPath string) string { return "/plugins/ai-playbooks" + pluginPath }

func gwSign(key, method, signedPath, role string, ts int64) string {
	sum := sha256.Sum256(nil)
	msg := method + "\n" + signedPath + "\n" + role + "\n" + strconv.FormatInt(ts, 10) + "\n" + hex.EncodeToString(sum[:])
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(msg))
	return hex.EncodeToString(m.Sum(nil))
}

func gwHdr(key, role string, ts int64, method, pluginPath string) http.Header {
	return http.Header{
		"X-Aimost-Role": {role},
		"X-Aimost-Ts":   {strconv.FormatInt(ts, 10)},
		"X-Aimost-Sig":  {gwSign(key, method, gwSignedPath(pluginPath), role, ts)},
	}
}

func gwLogs(e *env) []string {
	srv := e.p.API.(fakeAPI).srv
	var out []string
	for _, l := range srv.logs {
		if strings.HasPrefix(l, "gateway: role ") {
			out = append(out, l)
		}
	}
	return out
}

func gwLastLog(t *testing.T, e *env) string {
	t.Helper()
	ls := gwLogs(e)
	if len(ls) == 0 {
		t.Fatal("no gateway log line")
	}
	return ls[len(ls)-1]
}

func gwAssertError(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	if w.Code != http.StatusForbidden {
		t.Fatalf("got %d %s, want 403", w.Code, w.Body.String())
	}
	if m := decode(t, w); m["error"] != "the role assertion was not accepted" {
		t.Fatalf("error = %v, want the role assertion was not accepted", m["error"])
	}
}

func gwAssertLog(t *testing.T, e *env, want string) {
	t.Helper()
	if got := gwLastLog(t, e); got != want {
		t.Fatalf("log line = %q, want %q", got, want)
	}
}

func gwPlanText(curator, who string) string {
	cur := ""
	if curator != "" {
		cur = "Curator: " + curator + "\n"
	}
	return fmt.Sprintf("# Playbook: t\nGoal: g\n%s\n| # | Step | Who | After | Done when | If not |\n|---|---|---|---|---|---|\n| 1 | build | %s | | built | stop |\n", cur, who)
}

func (e *env) gwPlan(name, curator, who string) string {
	e.t.Helper()
	text := gwPlanText(curator, who)
	if w := e.share(name, "alice", text, file("plan", "plan.md", text)); w.Code != http.StatusCreated && w.Code != http.StatusOK {
		e.t.Fatalf("share %s: %d %s", name, w.Code, w.Body.String())
	}
	e.agree(name, 1)
	return text
}

func (e *env) gwRun(name, id string) {
	e.t.Helper()
	if w := e.send(name, id, "alice", 1, ev(0, "notified", "")); w.Code != http.StatusOK {
		e.t.Fatalf("run %s: %d %s", id, w.Code, w.Body.String())
	}
}

func (e *env) gwInjectVersion(name, owner, concept, text string) {
	e.t.Helper()
	ms := e.p.store.(*MemoryStore)
	ms.mu.Lock()
	defer ms.mu.Unlock()
	var files []FileRef
	if concept != "" {
		sum := sha256.Sum256([]byte(concept))
		sha := hex.EncodeToString(sum[:])
		ms.blobs[sha] = []byte(concept)
		files = append(files, FileRef{Key: "concept", Path: "plan.md", SHA256: sha})
	}
	n := len(ms.versions[name]) + 1
	ms.versions[name] = append(ms.versions[name], Version{Playbook: name, N: n, Text: text, TextSHA: hexsha([]byte(text)), SharedBy: owner, SharedAt: 1, Files: files})
	if _, ok := ms.owners[name]; !ok {
		ms.owners[name] = owner
	}
}

func (e *env) gwInjectGitVersion(name, owner, text string) {
	e.t.Helper()
	e.gwInjectVersion(name, owner, "", text)
	ms := e.p.store.(*MemoryStore)
	ms.mu.Lock()
	defer ms.mu.Unlock()
	if ms.git.meta == nil {
		ms.git.meta = map[string]PlaybookMeta{}
	}
	ms.git.meta[name] = PlaybookMeta{Name: name, Source: SourceGit}
}

func (e *env) gwInjectRun(playbook, id string, startedAt int64) {
	e.t.Helper()
	ms := e.p.store.(*MemoryStore)
	ms.mu.Lock()
	defer ms.mu.Unlock()
	ms.runs[id] = &Run{ID: id, Playbook: playbook, Version: 1, StartedAt: startedAt, StartedBy: "alice", Authority: AuthorityMirror, LastAt: startedAt}
	ms.runEvs[id] = []RunEvent{{Seq: 0, T: "2026-12-01T10:00:00+0000", TS: float64(startedAt), Ev: "notified"}}
}

// ── an allowed read, the signed path and the ordinary call ───────────────────────────────────────────────────────────

func TestGatewayAnAllowedReadIsAnsweredForTheRole(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	e.gwPlan("delivery", "", "ops")
	id := "run-1a2b3c4d5e6f"
	e.gwRun("delivery", id)
	w := gwRequest(e, "GET", "/api/v1/runs/"+id, gwUID, "", gwHdr(gwKey, "ops", gwNow, "GET", "/api/v1/runs/"+id))
	if w.Code != http.StatusOK {
		t.Fatalf("allowed read: %d %s", w.Code, w.Body.String())
	}
	m := decode(t, w)
	if m["id"] != id || m["playbook"] != "delivery" {
		t.Fatalf("detail: %v", m)
	}
	if m["may_cancel"] != false || m["may_ping"] != false {
		t.Fatalf("a role orders and presses nothing: %v", m)
	}
	gwAssertLog(t, e, "gateway: role ops run "+id+" allowed")
}

func TestGatewayTheSignedPathKeepsThePluginPrefixAndQuery(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	e.gwPlan("delivery", "", "ops")
	id := "run-7a2b3c4d5e6f"
	e.gwRun("delivery", id)
	pluginPath := "/api/v1/runs?limit=1"

	noPrefix := gwHdr(gwKey, "ops", gwNow, "GET", pluginPath)
	noPrefix["X-Aimost-Sig"] = []string{gwSign(gwKey, "GET", pluginPath, "ops", gwNow)}
	gwAssertError(t, gwRequest(e, "GET", pluginPath, gwUID, "", noPrefix))
	gwAssertLog(t, e, "gateway: role ops runs bad signature")

	noQuery := gwHdr(gwKey, "ops", gwNow, "GET", "/api/v1/runs")
	gwAssertError(t, gwRequest(e, "GET", pluginPath, gwUID, "", noQuery))
	gwAssertLog(t, e, "gateway: role ops runs bad signature")

	w := gwRequest(e, "GET", pluginPath, gwUID, "", gwHdr(gwKey, "ops", gwNow, "GET", pluginPath))
	if w.Code != http.StatusOK {
		t.Fatalf("signed path with prefix and query: %d %s", w.Code, w.Body.String())
	}
	var rows []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil || len(rows) != 1 || rows[0]["id"] != id {
		t.Fatalf("rows = %v (%v)", rows, err)
	}
}

func TestGatewayABadSignatureIsRefusedWith403(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	e.gwPlan("delivery", "", "ops")
	id := "run-1a2b3c4d5e70"
	e.gwRun("delivery", id)
	h := gwHdr(gwKey, "ops", gwNow, "GET", "/api/v1/runs")
	h["X-Aimost-Sig"] = []string{gwSign(gwKey, "GET", gwSignedPath("/api/v1/runs/another"), "ops", gwNow)}
	w := gwRequest(e, "GET", "/api/v1/runs", gwUID, "", h)
	gwAssertError(t, w)
	if strings.Contains(w.Body.String(), id) {
		t.Fatalf("a bad signature listed a run: %s", w.Body.String())
	}
	gwAssertLog(t, e, "gateway: role ops runs bad signature")
}

func TestGatewayAnOldTimeIsRefusedWith403(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	e.gwPlan("delivery", "", "ops")
	e.gwRun("delivery", "run-1a2b3c4d5e71")
	gwAssertError(t, gwRequest(e, "GET", "/api/v1/runs", gwUID, "", gwHdr(gwKey, "ops", gwNow-61, "GET", "/api/v1/runs")))
	gwAssertLog(t, e, "gateway: role ops runs stale time")
	gwAssertError(t, gwRequest(e, "GET", "/api/v1/runs", gwUID, "", gwHdr(gwKey, "ops", gwNow+61, "GET", "/api/v1/runs")))
	gwAssertLog(t, e, "gateway: role ops runs stale time")
	if w := gwRequest(e, "GET", "/api/v1/runs", gwUID, "", gwHdr(gwKey, "ops", gwNow-60, "GET", "/api/v1/runs")); w.Code != http.StatusOK {
		t.Fatalf("a timestamp 60 seconds old is still in the window: %d %s", w.Code, w.Body.String())
	}
}

func TestGatewayABadHeaderIsRefusedWith403(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	e.gwPlan("delivery", "", "ops")
	e.gwRun("delivery", "run-1a2b3c4d5e72")
	base := func() http.Header { return gwHdr(gwKey, "ops", gwNow, "GET", "/api/v1/runs") }
	cases := []struct {
		name string
		hdr  func() http.Header
	}{
		{"missing ts", func() http.Header { h := base(); h.Del("X-Aimost-Ts"); return h }},
		{"missing sig", func() http.Header { h := base(); h.Del("X-Aimost-Sig"); return h }},
		{"role repeated", func() http.Header { h := base(); h.Add("X-Aimost-Role", "ops"); return h }},
		{"ts repeated", func() http.Header {
			h := base()
			h["X-Aimost-Ts"] = append(h["X-Aimost-Ts"], h["X-Aimost-Ts"][0])
			return h
		}},
		{"sig repeated", func() http.Header {
			h := base()
			h["X-Aimost-Sig"] = append(h["X-Aimost-Sig"], h["X-Aimost-Sig"][0])
			return h
		}},
		{"role whitespace", func() http.Header { h := base(); h["X-Aimost-Role"] = []string{"ops bad"}; return h }},
		{"role empty", func() http.Header { h := base(); h["X-Aimost-Role"] = []string{""}; return h }},
		{"ts not a number", func() http.Header { h := base(); h["X-Aimost-Ts"] = []string{"soon"}; return h }},
		{"sig not hex", func() http.Header { h := base(); h["X-Aimost-Sig"] = []string{"zzzz"}; return h }},
		{"sig upper case", func() http.Header { h := base(); h["X-Aimost-Sig"] = []string{"ABCDEF"}; return h }},
	}
	for _, c := range cases {
		w := gwRequest(e, "GET", "/api/v1/runs", gwUID, "", c.hdr())
		if w.Code != http.StatusForbidden || decode(t, w)["error"] != "the role assertion was not accepted" {
			t.Fatalf("%s: %d %s", c.name, w.Code, w.Body.String())
		}
		if ls := gwLogs(e); !strings.HasSuffix(ls[len(ls)-1], " bad header") {
			t.Fatalf("%s: log line %q", c.name, ls[len(ls)-1])
		}
	}
}

func TestGatewayNoKeyAcceptsNoAssertion(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	e.gwPlan("delivery", "", "ops")
	e.gwRun("delivery", "run-1a2b3c4d5e73")
	srv := e.p.API.(fakeAPI).srv
	h := gwHdr(gwKey, "ops", gwNow, "GET", "/api/v1/runs")

	srv.settings["GatewayKey"] = ""
	gwAssertError(t, gwRequest(e, "GET", "/api/v1/runs", gwUID, "", h))
	gwAssertLog(t, e, "gateway: role ops runs no key")

	srv.settings["GatewayKey"] = gwKey
	srv.settings["GatewayAccount"] = ""
	gwAssertError(t, gwRequest(e, "GET", "/api/v1/runs", gwUID, "", h))
	gwAssertLog(t, e, "gateway: role ops runs no key")
}

func TestGatewayAnotherAccountGrantsNothing(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	e.gwPlan("delivery", "", "ops")
	e.gwRun("delivery", "run-1a2b3c4d5e74")
	h := gwHdr(gwKey, "ops", gwNow, "GET", "/api/v1/runs")
	gwAssertError(t, gwRequest(e, "GET", "/api/v1/runs", "someone-else", "", h))
	gwAssertLog(t, e, "gateway: role ops runs another account")
}

func TestGatewayNoHeaderIsAnOrdinaryCall(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	e.gwPlan("delivery", "", "alice") // the gateway's role ops is not a party
	id := "run-1a2b3c4d5e75"
	e.gwRun("delivery", id)
	w := gwRequest(e, "GET", "/api/v1/runs", gwUID, "", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("ordinary list: %d %s", w.Code, w.Body.String())
	}
	var rows []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil || len(rows) != 1 || rows[0]["id"] != id {
		t.Fatalf("ordinary list rows = %v (%v)", rows, err)
	}
	if ls := gwLogs(e); len(ls) != 0 {
		t.Fatalf("a call without the header made gateway log lines: %v", ls)
	}
}

// ── the replay set ───────────────────────────────────────────────────────────────────────────────────────────────────

func TestGatewayAReplayIsRefusedWith403(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	e.gwPlan("delivery", "", "ops")
	e.gwRun("delivery", "run-1a2b3c4d5e76")
	h := gwHdr(gwKey, "ops", gwNow, "GET", "/api/v1/runs")
	if w := gwRequest(e, "GET", "/api/v1/runs", gwUID, "", h); w.Code != http.StatusOK {
		t.Fatalf("first call: %d %s", w.Code, w.Body.String())
	}
	gwAssertError(t, gwRequest(e, "GET", "/api/v1/runs", gwUID, "", h))
	gwAssertLog(t, e, "gateway: role ops runs replay")
	if w := gwRequest(e, "GET", "/api/v1/runs", gwUID, "", gwHdr(gwKey, "ops", gwNow+1, "GET", "/api/v1/runs")); w.Code != http.StatusOK {
		t.Fatalf("a new time and signature: %d %s", w.Code, w.Body.String())
	}
}

func TestGatewayAReplayWithATimestampAheadOfTheClockIsRefused(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	now := gwNow
	e.p.clock = func() time.Time { return time.Unix(now, 0) }
	e.gwPlan("delivery", "", "ops")
	e.gwRun("delivery", "run-1a2b3c4d5e77")
	h := gwHdr(gwKey, "ops", gwNow+30, "GET", "/api/v1/runs")
	if w := gwRequest(e, "GET", "/api/v1/runs", gwUID, "", h); w.Code != http.StatusOK {
		t.Fatalf("first call ahead of the clock: %d %s", w.Code, w.Body.String())
	}
	gwAssertError(t, gwRequest(e, "GET", "/api/v1/runs", gwUID, "", h))
	gwAssertLog(t, e, "gateway: role ops runs replay")
	now = gwNow + 20 // the timestamp is still in the window, and the accepted triple is still remembered
	gwAssertError(t, gwRequest(e, "GET", "/api/v1/runs", gwUID, "", h))
	gwAssertLog(t, e, "gateway: role ops runs replay")
}

// ── methods, other routes and the audit line ──────────────────────────────────────────────────────────────────────────

func TestGatewayAnyMethodButGetAnswers403(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	e.gwPlan("delivery", "", "ops")
	id := "run-1a2b3c4d5e78"
	e.gwRun("delivery", id)
	ms := e.p.store.(*MemoryStore)
	before := len(ms.runEvs[id])
	path := "/api/v1/runs/" + id + "/marks"
	body := `{"ev":"start","step":"1"}`

	for _, c := range []struct {
		name, method, user string
		hdr                http.Header
	}{
		{"unsigned with account", "POST", gwUID, http.Header{"X-Aimost-Role": {"ops"}}},
		{"signed with account", "POST", gwUID, gwHdr(gwKey, "ops", gwNow, "POST", path)},
		{"unsigned with no account", "POST", "", http.Header{"X-Aimost-Role": {"ops"}}},
		{"delete with no account", "DELETE", "", http.Header{"X-Aimost-Role": {"ops"}}},
	} {
		w := gwRequest(e, c.method, path, c.user, body, c.hdr)
		if w.Code != http.StatusForbidden || decode(t, w)["error"] != "the role assertion was not accepted" {
			t.Fatalf("%s: %d %s", c.name, w.Code, w.Body.String())
		}
		if ls := gwLogs(e); !strings.HasSuffix(ls[len(ls)-1], " method not get") {
			t.Fatalf("%s: log line %q", c.name, ls[len(ls)-1])
		}
	}
	if len(ms.runEvs[id]) != before {
		t.Fatalf("a refused method wrote to the run: %d -> %d", before, len(ms.runEvs[id]))
	}
	if line := gwLastLog(t, e); !strings.Contains(line, "DELETE /api/v1/runs/"+id+"/marks") {
		t.Fatalf("the object names the method and the path: %q", line)
	}
}

func TestGatewayAnAssertionOnAnotherRouteOpensNothing(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	e.gwPlan("delivery", "", "alice") // the role ops is not a party
	p1, p2 := "run-1a2b3c4d5e79", "run-1a2b3c4d5e7a"
	e.gwRun("delivery", p1)
	e.gwRun("delivery", p2)

	health := "/api/v1/health"
	h := gwHdr(gwKey, "ops", gwNow, "GET", health)
	w := gwRequest(e, "GET", health, gwUID, "", h)
	if w.Code != http.StatusOK || decode(t, w)["status"] != "ok" {
		t.Fatalf("health with an assertion: %d %s", w.Code, w.Body.String())
	}
	gwAssertLog(t, e, "gateway: role ops GET /api/v1/health other route")

	playbookRuns := "/api/v1/playbooks/delivery/runs"
	h2 := gwHdr(gwKey, "ops", gwNow+1, "GET", playbookRuns)
	w2 := gwRequest(e, "GET", playbookRuns, gwUID, "", h2)
	if w2.Code != http.StatusOK {
		t.Fatalf("playbook runs with an assertion: %d %s", w2.Code, w2.Body.String())
	}
	var rows []map[string]any
	if err := json.Unmarshal(w2.Body.Bytes(), &rows); err != nil || len(rows) != 2 {
		t.Fatalf("the route is not role-scoped: %v (%v)", rows, err)
	}
	gwAssertLog(t, e, "gateway: role ops GET /api/v1/playbooks/delivery/runs other route")

	hBad := gwHdr(gwKey, "ops", gwNow+2, "GET", health)
	hBad["X-Aimost-Sig"] = []string{"deadbeef"}
	if w := gwRequest(e, "GET", health, gwUID, "", hBad); w.Code != http.StatusOK {
		t.Fatalf("on another route the assertion is not read: %d %s", w.Code, w.Body.String())
	}
	gwAssertLog(t, e, "gateway: role ops GET /api/v1/health other route")
}

func TestGatewayAGetWithoutAccountLogsNoAccount(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	e.gwPlan("delivery", "", "ops")
	id := "run-1a2b3c4d5e7b"
	e.gwRun("delivery", id)
	gwAssertError(t, gwRequest(e, "GET", "/api/v1/runs", "", "", gwHdr(gwKey, "ops", gwNow, "GET", "/api/v1/runs")))
	gwAssertLog(t, e, "gateway: role ops runs no account")

	gwAssertError(t, gwRequest(e, "GET", "/api/v1/runs/"+id, "", "", gwHdr(gwKey, "ops", gwNow, "GET", "/api/v1/runs/"+id)))
	gwAssertLog(t, e, "gateway: role ops run "+id+" no account")

	health := "/api/v1/health"
	w := gwRequest(e, "GET", health, "", "", gwHdr(gwKey, "ops", gwNow, "GET", health))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("health without an account: %d %s", w.Code, w.Body.String())
	}
	gwAssertLog(t, e, "gateway: role ops GET /api/v1/health no account")
}

func TestGatewayWaitsMeIsRefusedForARole(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	e.gwPlan("delivery", "", "ops")
	id := "run-1a2b3c4d5e7c"
	e.gwRun("delivery", id)
	ms := e.p.store.(*MemoryStore)
	ms.runs[id].Phase = PhaseRequested
	path := "/api/v1/runs?waits=me"
	w := gwRequest(e, "GET", path, gwUID, "", gwHdr(gwKey, "ops", gwNow, "GET", path))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("waits=me for a role: %d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), id) {
		t.Fatalf("waits=me returned a run: %s", w.Body.String())
	}
	gwAssertLog(t, e, "gateway: role ops runs waits=me")
}

func TestGatewayOneLogLinePerAssertedCall(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	e.gwPlan("party", "", "ops")
	idp := "run-1a2b3c4d5e7d"
	e.gwRun("party", idp)
	e.gwPlan("other", "", "alice")
	ido := "run-1a2b3c4d5e7e"
	e.gwRun("other", ido)

	if w := gwRequest(e, "GET", "/api/v1/runs", gwUID, "", gwHdr(gwKey, "ops", gwNow, "GET", "/api/v1/runs")); w.Code != http.StatusOK {
		t.Fatalf("allowed: %d %s", w.Code, w.Body.String())
	}
	if w := gwRequest(e, "GET", "/api/v1/runs/"+ido, gwUID, "", gwHdr(gwKey, "ops", gwNow, "GET", "/api/v1/runs/"+ido)); w.Code != http.StatusNotFound {
		t.Fatalf("not a party: %d %s", w.Code, w.Body.String())
	}
	h := gwHdr(gwKey, "ops", gwNow, "GET", "/api/v1/runs")
	h["X-Aimost-Sig"] = []string{gwSign(gwKey, "GET", gwSignedPath("/api/v1/runs/elsewhere"), "ops", gwNow)}
	if w := gwRequest(e, "GET", "/api/v1/runs", gwUID, "", h); w.Code != http.StatusForbidden {
		t.Fatalf("bad signature: %d %s", w.Code, w.Body.String())
	}
	if w := gwRequest(e, "POST", "/api/v1/runs/"+idp+"/marks", gwUID, `{"ev":"start","step":"1"}`, http.Header{"X-Aimost-Role": {"ops"}}); w.Code != http.StatusForbidden {
		t.Fatalf("POST with the header: %d %s", w.Code, w.Body.String())
	}
	want := []string{
		"gateway: role ops runs allowed",
		"gateway: role ops run " + ido + " not-a-party",
		"gateway: role ops runs bad signature",
		"gateway: role ops POST /api/v1/runs/" + idp + "/marks method not get",
	}
	got := gwLogs(e)
	if len(got) != len(want) {
		t.Fatalf("gateway log lines = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("line %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestGatewayTheLogLineHoldsNoKeyOrSignature(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	e.gwPlan("delivery", "", "ops")
	id := "run-1a2b3c4d5e7f"
	e.gwRun("delivery", id)
	path := "/api/v1/runs?status=all&token=TOPSECRET"
	h := gwHdr(gwKey, "ops", gwNow, "GET", path)
	sig := h.Get("X-Aimost-Sig")
	if w := gwRequest(e, "GET", path, gwUID, "", h); w.Code != http.StatusOK {
		t.Fatalf("allowed list: %d %s", w.Code, w.Body.String())
	}
	if w := gwRequest(e, "POST", "/api/v1/runs/"+id+"/marks", gwUID, "BODY-SECRET", http.Header{"X-Aimost-Role": {"ops"}}); w.Code != http.StatusForbidden {
		t.Fatalf("POST with the header: %d %s", w.Code, w.Body.String())
	}
	ls := gwLogs(e)
	if len(ls) != 2 {
		t.Fatalf("gateway log lines = %v", ls)
	}
	for _, line := range ls {
		for _, bad := range []string{gwKey, sig, "TOPSECRET", "token=", "status=", "?", "BODY-SECRET"} {
			if strings.Contains(line, bad) {
				t.Fatalf("log line %q holds %q", line, bad)
			}
		}
	}
	if ls[0] != "gateway: role ops runs allowed" {
		t.Fatalf("line = %q", ls[0])
	}
}

// ── the party rule ───────────────────────────────────────────────────────────────────────────────────────────────────

func TestGatewayPartyByWho(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	e.gwPlan("who-pb", "", "ops")
	id := "run-2a2b3c4d5e01"
	e.gwRun("who-pb", id)
	if w := gwRequest(e, "GET", "/api/v1/runs/"+id, gwUID, "", gwHdr(gwKey, "ops", gwNow, "GET", "/api/v1/runs/"+id)); w.Code != http.StatusOK {
		t.Fatalf("a step's who: %d %s", w.Code, w.Body.String())
	}
}

func TestGatewayPartyByCurator(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	e.gwPlan("cur-pb", "ops", "alice")
	id := "run-2a2b3c4d5e02"
	e.gwRun("cur-pb", id)
	if w := gwRequest(e, "GET", "/api/v1/runs/"+id, gwUID, "", gwHdr(gwKey, "ops", gwNow, "GET", "/api/v1/runs/"+id)); w.Code != http.StatusOK {
		t.Fatalf("a Curator: %d %s", w.Code, w.Body.String())
	}
}

func TestGatewayPartyByStandingBy(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	e.gwInjectVersion("standing-pb", "alice", "autorun:\n  by: ops\n  limit: 3 per 1d\n", gwPlanText("", "alice"))
	id := "run-2a2b3c4d5e03"
	e.gwInjectRun("standing-pb", id, 100)
	e.p.store.(*MemoryStore).runs[id].StandingID = 4
	if w := gwRequest(e, "GET", "/api/v1/runs/"+id, gwUID, "", gwHdr(gwKey, "ops", gwNow, "GET", "/api/v1/runs/"+id)); w.Code != http.StatusOK {
		t.Fatalf("the standing agreement's by: %d %s", w.Code, w.Body.String())
	}
}

func TestGatewayPartyByGrantRole(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	e.p.API.(fakeAPI).srv.bots = []string{"alice-ops"} // the bot of the role ops
	e.gwPlan("grant-pb", "", "alice")
	id := "run-2a2b3c4d5e04"
	e.gwRun("grant-pb", id)
	ms := e.p.store.(*MemoryStore)
	ms.grants = append(ms.grants, Grant{ID: 9, Role: "alice-ops", Kind: "names", Value: "grant-pb"})
	ms.runs[id].GrantID = 9
	if w := gwRequest(e, "GET", "/api/v1/runs/"+id, gwUID, "", gwHdr(gwKey, "ops", gwNow, "GET", "/api/v1/runs/"+id)); w.Code != http.StatusOK {
		t.Fatalf("a grant of the role: %d %s", w.Code, w.Body.String())
	}
}

func TestGatewayPartyByRequester(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	e.p.API.(fakeAPI).srv.bots = []string{"alice-ops"}
	e.gwPlan("req-pb", "", "alice")
	id := "run-2a2b3c4d5e05"
	e.gwRun("req-pb", id)
	e.p.store.(*MemoryStore).runs[id].RequestedBy = "alice-ops"
	if w := gwRequest(e, "GET", "/api/v1/runs/"+id, gwUID, "", gwHdr(gwKey, "ops", gwNow, "GET", "/api/v1/runs/"+id)); w.Code != http.StatusOK {
		t.Fatalf("the requester: %d %s", w.Code, w.Body.String())
	}
}

func TestGatewayPartyByStarter(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	srv := e.p.API.(fakeAPI).srv
	srv.bots = []string{"alice-ops"}
	srv.users["id-alice-ops"] = "alice-ops"
	e.gwPlan("start-pb", "", "alice")
	id := "run-2a2b3c4d5e06"
	e.gwRun("start-pb", id)
	e.p.store.(*MemoryStore).runs[id].StartedBy = "id-alice-ops"
	if w := gwRequest(e, "GET", "/api/v1/runs/"+id, gwUID, "", gwHdr(gwKey, "ops", gwNow, "GET", "/api/v1/runs/"+id)); w.Code != http.StatusOK {
		t.Fatalf("the starter: %d %s", w.Code, w.Body.String())
	}
}

func TestGatewayPartyOnAGitPlaybookIsByNameOnly(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	e.p.API.(fakeAPI).srv.bots = []string{"alice-ops"}
	e.gwInjectGitVersion("git-one", "pbot", gwPlanText("", "alice-ops"))
	e.gwInjectGitVersion("git-two", "pbot", gwPlanText("", "ops"))
	id1, id2 := "run-2a2b3c4d5e07", "run-2a2b3c4d5e08"
	e.gwInjectRun("git-one", id1, 100)
	e.gwInjectRun("git-two", id2, 101)
	if w := gwRequest(e, "GET", "/api/v1/runs/"+id1, gwUID, "", gwHdr(gwKey, "ops", gwNow, "GET", "/api/v1/runs/"+id1)); w.Code != http.StatusNotFound {
		t.Fatalf("on a git playbook a bot login matches nothing: %d %s", w.Code, w.Body.String())
	}
	if w := gwRequest(e, "GET", "/api/v1/runs/"+id2, gwUID, "", gwHdr(gwKey, "ops", gwNow, "GET", "/api/v1/runs/"+id2)); w.Code != http.StatusOK {
		t.Fatalf("on a git playbook the role's own name matches: %d %s", w.Code, w.Body.String())
	}
}

func TestGatewayAStrangerRoleSeesNoRun(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	e.gwPlan("stranger-pb", "", "alice")
	id := "run-2a2b3c4d5e09"
	e.gwRun("stranger-pb", id)
	w := gwRequest(e, "GET", "/api/v1/runs/"+id, gwUID, "", gwHdr(gwKey, "ops", gwNow, "GET", "/api/v1/runs/"+id))
	if w.Code != http.StatusNotFound || decode(t, w)["error"] != "not found" {
		t.Fatalf("a stranger role: %d %s", w.Code, w.Body.String())
	}
	gwAssertLog(t, e, "gateway: role ops run "+id+" not-a-party")
}

func TestGatewayAnUnknownRunIsTheSameNotFound(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	e.gwPlan("stranger-pb", "", "alice")
	id := "run-2a2b3c4d5e0a"
	e.gwRun("stranger-pb", id)
	stranger := gwRequest(e, "GET", "/api/v1/runs/"+id, gwUID, "", gwHdr(gwKey, "ops", gwNow, "GET", "/api/v1/runs/"+id))
	unknown := gwRequest(e, "GET", "/api/v1/runs/run-000000000000", gwUID, "", gwHdr(gwKey, "ops", gwNow, "GET", "/api/v1/runs/run-000000000000"))
	if unknown.Code != http.StatusNotFound || stranger.Code != http.StatusNotFound || unknown.Body.String() != stranger.Body.String() {
		t.Fatalf("unknown %d %s, stranger %d %s", unknown.Code, unknown.Body.String(), stranger.Code, stranger.Body.String())
	}
	if decode(t, unknown)["error"] != "not found" {
		t.Fatalf("unknown run: %s", unknown.Body.String())
	}
	gwAssertLog(t, e, "gateway: role ops run run-000000000000 not-a-party")
}

func TestGatewayReagreementMovesPartyToTheNewVersion(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	e.gwPlan("reagree-pb", "", "ops")
	text2 := gwPlanText("", "alice")
	if w := e.share("reagree-pb", "alice", text2, file("plan", "plan.md", text2)); w.Code != http.StatusCreated {
		t.Fatalf("version 2: %d %s", w.Code, w.Body.String())
	}
	idReq, idDrop := "run-2a2b3c4d5e0b", "run-2a2b3c4d5e0c"
	e.gwRun("reagree-pb", idReq)
	e.gwRun("reagree-pb", idDrop)
	ms := e.p.store.(*MemoryStore)
	ms.runs[idReq].Version = 2
	ms.runs[idReq].RequestedBy = "alice" // the requester still holds after the who: ended
	ms.runs[idDrop].Version = 2
	if w := gwRequest(e, "GET", "/api/v1/runs/"+idReq, gwUID, "", gwHdr(gwKey, "ops", gwNow, "GET", "/api/v1/runs/"+idReq)); w.Code != http.StatusNotFound {
		t.Fatalf("after a re-agreement the who: ended: %d %s", w.Code, w.Body.String())
	}
	ms.runs[idReq].RequestedBy = "alice-ops"
	e.p.API.(fakeAPI).srv.bots = []string{"alice-ops"}
	if w := gwRequest(e, "GET", "/api/v1/runs/"+idReq, gwUID, "", gwHdr(gwKey, "ops", gwNow+1, "GET", "/api/v1/runs/"+idReq)); w.Code != http.StatusOK {
		t.Fatalf("the requester still holds after the re-agreement: %d %s", w.Code, w.Body.String())
	}
}

func TestGatewayListHoldsOnlyThePartyRuns(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	e.gwPlan("party-pb", "", "ops")
	e.gwPlan("other-pb", "", "alice")
	p1, p2 := "run-3a2b3c4d5e01", "run-3a2b3c4d5e02"
	o1, o2, o3 := "run-3a2b3c4d5e03", "run-3a2b3c4d5e04", "run-3a2b3c4d5e05"
	for _, c := range []struct{ pb, id string }{{"party-pb", p1}, {"party-pb", p2}, {"other-pb", o1}, {"other-pb", o2}, {"other-pb", o3}} {
		e.gwRun(c.pb, c.id)
	}
	w := gwRequest(e, "GET", "/api/v1/runs", gwUID, "", gwHdr(gwKey, "ops", gwNow, "GET", "/api/v1/runs"))
	if w.Code != http.StatusOK {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	var rows []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil || len(rows) != 2 {
		t.Fatalf("party list = %v (%v)", rows, err)
	}
	got := map[string]bool{}
	for _, r := range rows {
		got[r["id"].(string)] = true
		if r["may_cancel"] != false {
			t.Fatalf("may_cancel in the list: %v", r)
		}
	}
	if !got[p1] || !got[p2] || len(got) != 2 {
		t.Fatalf("party list ids = %v", got)
	}
}

func TestGatewayListFiltersAndCountsOverTheRolesRuns(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	e.gwPlan("party-pb", "", "ops")
	e.gwPlan("other-pb", "", "alice")
	pw, pf := "run-3a2b3c4d5e11", "run-3a2b3c4d5e12"
	ow, of, or := "run-3a2b3c4d5e13", "run-3a2b3c4d5e14", "run-3a2b3c4d5e15"
	for _, c := range []struct{ pb, id string }{{"party-pb", pw}, {"party-pb", pf}, {"other-pb", ow}, {"other-pb", of}, {"other-pb", or}} {
		e.gwRun(c.pb, c.id)
	}
	ms := e.p.store.(*MemoryStore)
	ms.runs[pw].Phase = PhaseRequested
	ms.runs[pf].Phase = PhaseCancelled
	ms.runs[ow].Phase = PhaseRequested
	ms.runs[of].Phase = PhaseCancelled

	w0 := gwRequest(e, "GET", "/api/v1/runs", gwUID, "", gwHdr(gwKey, "ops", gwNow, "GET", "/api/v1/runs"))
	if w0.Code != http.StatusOK {
		t.Fatalf("plain list: %d %s", w0.Code, w0.Body.String())
	}
	var plain []map[string]any
	if err := json.Unmarshal(w0.Body.Bytes(), &plain); err != nil || len(plain) != 2 {
		t.Fatalf("plain party list = %v (%v)", plain, err)
	}

	path := "/api/v1/runs?status=waiting&limit=1&counts=1"
	w := gwRequest(e, "GET", path, gwUID, "", gwHdr(gwKey, "ops", gwNow+1, "GET", path))
	if w.Code != http.StatusOK {
		t.Fatalf("filtered list: %d %s", w.Code, w.Body.String())
	}
	var rows []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil || len(rows) != 1 || rows[0]["id"] != pw {
		t.Fatalf("waiting page = %v (%v)", rows, err)
	}
	if got := w.Header().Get("X-Total-Count"); got != "1" {
		t.Fatalf("total = %q, want 1", got)
	}
	var counts map[string]int
	if err := json.Unmarshal([]byte(w.Header().Get("X-Run-Counts")), &counts); err != nil {
		t.Fatalf("counts header: %v", err)
	}
	if counts["all"] != 2 || counts["waiting"] != 1 || counts["finished"] != 1 {
		t.Fatalf("counts = %v, want over the two party runs only", counts)
	}
}

// ── secrets and actions in the detail and the list ───────────────────────────────────────────────────────────────────

const gatewaySecretPlan = "# Playbook: secret\nGoal: g\n\n```playbook\nstep 0100-turn confirm\n  who:     ops\n  require: s3cr3t is set\n  say:     turn s3cr3t over\n  do      roll s3cr3t\n  ensure  `check s3cr3t` exits 0\n  else    rollback (undo s3cr3t)\n```\n"

func TestGatewayDetailHidesSecretsForARole(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	if w := e.share("secret-pb", "alice", gatewaySecretPlan, file("plan", "plan.md", gatewaySecretPlan)); w.Code != http.StatusCreated {
		t.Fatalf("share: %d %s", w.Code, w.Body.String())
	}
	e.agree("secret-pb", 1)
	id := "run-4a2b3c4d5e01"
	if w := e.send("secret-pb", id, "alice", 1,
		ev(0, "start", "0100-turn", "sha", e.digest("secret-pb", 1)),
		ev(1, "done", "0100-turn", "sha", e.digest("secret-pb", 1), "proof", "rolled with s3cr3t")); w.Code != http.StatusOK {
		t.Fatalf("run: %d %s", w.Code, w.Body.String())
	}
	e.p.store.(*MemoryStore).runs[id].Values = map[string]string{"API_TOKEN": "s3cr3t"}

	w := gwRequest(e, "GET", "/api/v1/runs/"+id, gwUID, "", gwHdr(gwKey, "ops", gwNow, "GET", "/api/v1/runs/"+id))
	if w.Code != http.StatusOK {
		t.Fatalf("detail: %d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "s3cr3t") {
		t.Fatalf("the secret is in the detail: %s", w.Body.String())
	}
	m := decode(t, w)
	if vals, _ := m["values"].(map[string]any); vals["API_TOKEN"] != "(secret)" {
		t.Fatalf("values = %v", m["values"])
	}
	var row map[string]any
	for _, x := range m["steps"].([]any) {
		if r := x.(map[string]any); r["num"] == "0100-turn" {
			row = r
		}
	}
	if row == nil {
		t.Fatalf("step 0100-turn not in the detail: %v", m["steps"])
	}
	if row["say"] != "turn (secret) over" || row["do"] != "roll (secret)" || row["ensure"] != "`check (secret)` exits 0" ||
		row["require"] != "(secret) is set" {
		t.Fatalf("step texts = %v", row)
	}
	if els, _ := row["else"].(map[string]any); els["text"] != "undo (secret)" {
		t.Fatalf("step else = %v", row["else"])
	}
	if !strings.Contains(w.Body.String(), "rolled with (secret)") {
		t.Fatalf("the journal and timeline do not show the masked proof: %s", w.Body.String())
	}
	if m["may_cancel"] != false || m["may_ping"] != false {
		t.Fatalf("action fields = may_cancel %v, may_ping %v", m["may_cancel"], m["may_ping"])
	}

	wl := gwRequest(e, "GET", "/api/v1/runs", gwUID, "", gwHdr(gwKey, "ops", gwNow+1, "GET", "/api/v1/runs"))
	if wl.Code != http.StatusOK {
		t.Fatalf("list: %d %s", wl.Code, wl.Body.String())
	}
	if strings.Contains(wl.Body.String(), "s3cr3t") {
		t.Fatalf("the secret is in the list: %s", wl.Body.String())
	}
	var rows []map[string]any
	if err := json.Unmarshal(wl.Body.Bytes(), &rows); err != nil || len(rows) != 1 {
		t.Fatalf("list rows = %v (%v)", rows, err)
	}
	if vals, _ := rows[0]["values"].(map[string]any); vals["API_TOKEN"] != "(secret)" || rows[0]["may_cancel"] != false {
		t.Fatalf("list row = %v", rows[0])
	}
}

func TestGatewayDetailAndListOfferNoActionToARole(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	srv := e.p.API.(fakeAPI).srv
	srv.settings["Confirmers"] = gwLogin
	text := "# Playbook: actions\nGoal: g\nApprovers: " + gwLogin + "\n\n```playbook\nstep 0100-turn\n  who:     ops\n  do:      turn\n  ensure:  ok\n  else:    stop\n```\n"
	if w := e.share("actions-pb", "alice", text, file("plan", "plan.md", text)); w.Code != http.StatusCreated {
		t.Fatalf("share: %d %s", w.Code, w.Body.String())
	}
	e.agree("actions-pb", 1)
	id := "run-4a2b3c4d5e02"
	e.gwRun("actions-pb", id)
	ms := e.p.store.(*MemoryStore)
	ms.runs[id].Authority = AuthorityPlugin
	ms.runs[id].Phase = PhaseRunning
	ms.runs[id].Thread = "starter1"
	ms.runs[id].Channel = "chan-runs"

	wOrd := gwRequest(e, "GET", "/api/v1/runs/"+id, gwUID, "", nil)
	if wOrd.Code != http.StatusOK {
		t.Fatalf("ordinary detail: %d %s", wOrd.Code, wOrd.Body.String())
	}
	mOrd := decode(t, wOrd)
	if mOrd["may_cancel"] != true || mOrd["may_ping"] != true {
		t.Fatalf("the ordinary viewer may act, the test's premise: may_cancel %v, may_ping %v", mOrd["may_cancel"], mOrd["may_ping"])
	}

	w := gwRequest(e, "GET", "/api/v1/runs/"+id, gwUID, "", gwHdr(gwKey, "ops", gwNow, "GET", "/api/v1/runs/"+id))
	if w.Code != http.StatusOK {
		t.Fatalf("asserted detail: %d %s", w.Code, w.Body.String())
	}
	m := decode(t, w)
	if m["may_cancel"] != false || m["may_ping"] != false {
		t.Fatalf("asserted detail action fields: may_cancel %v, may_ping %v", m["may_cancel"], m["may_ping"])
	}

	wOrdList := gwRequest(e, "GET", "/api/v1/runs", gwUID, "", nil)
	var ordRows []map[string]any
	if err := json.Unmarshal(wOrdList.Body.Bytes(), &ordRows); err != nil || len(ordRows) != 1 || ordRows[0]["may_cancel"] != true {
		t.Fatalf("ordinary list: %v (%v)", ordRows, err)
	}
	wl := gwRequest(e, "GET", "/api/v1/runs", gwUID, "", gwHdr(gwKey, "ops", gwNow+1, "GET", "/api/v1/runs"))
	var rows []map[string]any
	if err := json.Unmarshal(wl.Body.Bytes(), &rows); err != nil || len(rows) != 1 || rows[0]["may_cancel"] != false {
		t.Fatalf("asserted list: %v (%v)", rows, err)
	}
}

// ── the audit line is one line and cannot be forged by the path or the role header ─────────────────────────────────────

func TestGatewayLogLineIsSafeAgainstInjection(t *testing.T) {
	t.Run("encoded newline in the path", func(t *testing.T) {
		e := newEnv(t)
		e.gwSetup()
		path := "/api/v1/health%0Agateway:%20role%20ops%20runs%20allowed%0A"
		w := gwRequest(e, "GET", path, "", "", http.Header{"X-Aimost-Role": {"x"}})
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("health without an account: %d %s", w.Code, w.Body.String())
		}
		ls := gwLogs(e)
		if len(ls) != 1 || strings.ContainsAny(ls[0], "\r\n") {
			t.Fatalf("a path with an encoded newline forged a log line: %q", ls)
		}
		all := strings.Join(e.p.API.(fakeAPI).srv.logs, "\n")
		n := 0
		for _, line := range strings.Split(all, "\n") {
			if strings.HasPrefix(line, "gateway: role ") {
				n++
			}
		}
		if n != 1 {
			t.Fatalf("gateway lines after one call = %d (%q)", n, all)
		}
		if !strings.Contains(ls[0], "%0A") {
			t.Fatalf("the escaped path is not in the line: %q", ls[0])
		}
	})

	t.Run("encoded question mark in the path", func(t *testing.T) {
		e := newEnv(t)
		e.gwSetup()
		path := "/api/v1/health%3Ftoken=SECRET"
		w := gwRequest(e, "GET", path, gwUID, "", http.Header{"X-Aimost-Role": {"x"}})
		if w.Code != http.StatusNotFound {
			t.Fatalf("a path with an encoded question mark does not match health: %d %s", w.Code, w.Body.String())
		}
		ls := gwLogs(e)
		if len(ls) != 1 || strings.ContainsAny(ls[0], "\r\n") || strings.Contains(ls[0], "?") {
			t.Fatalf("an encoded query separator became a query-looking path: %q", ls)
		}
		if !strings.Contains(ls[0], "%3F") || !strings.Contains(ls[0], "GET /api/v1/health%3Ftoken=SECRET") {
			t.Fatalf("the escaped path is not in the line: %q", ls[0])
		}
	})

	t.Run("newline and length in the claimed role", func(t *testing.T) {
		e := newEnv(t)
		e.gwSetup()
		role := "x\ngateway: role ops runs allowed\n" + strings.Repeat("r", 200)
		w := gwRequest(e, "GET", "/api/v1/health", gwUID, "", http.Header{"X-Aimost-Role": {role}})
		if w.Code != http.StatusOK {
			t.Fatalf("health: %d %s", w.Code, w.Body.String())
		}
		ls := gwLogs(e)
		if len(ls) != 1 || strings.ContainsAny(ls[0], "\r\n") {
			t.Fatalf("a role header with newlines forged a log line: %q", ls)
		}
		if strings.Contains(ls[0], strings.Repeat("r", 80)) {
			t.Fatalf("the claimed role is not clipped: %q", ls[0])
		}
		if len(ls[0]) > 260 {
			t.Fatalf("the log line is %d bytes: %q", len(ls[0]), ls[0])
		}
	})
}

func TestGatewayTheAuditDecisionFollowsTheOutcome(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	e.gwPlan("delivery", "", "ops")
	id := "run-6a2b3c4d5e01"
	e.gwRun("delivery", id)

	req := func(path string, ts int64) *httptest.ResponseRecorder {
		return gwRequest(e, "GET", path, gwUID, "", gwHdr(gwKey, "ops", ts, "GET", path))
	}
	if w := req("/api/v1/runs?limit=0", gwNow); w.Code != http.StatusBadRequest {
		t.Fatalf("bad limit: %d %s", w.Code, w.Body.String())
	}
	gwAssertLog(t, e, "gateway: role ops runs bad request")

	if w := req("/api/v1/runs/bad", gwNow+1); w.Code != http.StatusBadRequest {
		t.Fatalf("bad run id: %d %s", w.Code, w.Body.String())
	}
	gwAssertLog(t, e, "gateway: role ops run bad bad request")

	e.p.API.(fakeAPI).srv.failing = map[string]bool{"weird": true}
	if w := req("/api/v1/runs?started_by=weird", gwNow+2); w.Code != http.StatusBadGateway {
		t.Fatalf("started_by lookup failure: %d %s", w.Code, w.Body.String())
	}
	gwAssertLog(t, e, "gateway: role ops runs bad gateway")
}

// ── a read the party rule needs that fails answers 500, never a wider view ───────────────────────────────────────────

type partyFailStore struct {
	*MemoryStore
	ownerErr      error
	ownerErrAfter int // fail from this 1-based Owner call on; 0 fails from the first
	ownerCalls    int
	grantErr      error
	versionErr    error
}

func (s *partyFailStore) Owner(playbook string) (string, error) {
	if s.ownerErr != nil {
		s.ownerCalls++
		if s.ownerErrAfter == 0 || s.ownerCalls >= s.ownerErrAfter {
			return "", s.ownerErr
		}
	}
	return s.MemoryStore.Owner(playbook)
}

func (s *partyFailStore) GrantByID(id int64) (Grant, error) {
	if s.grantErr != nil {
		return Grant{}, s.grantErr
	}
	return s.MemoryStore.GrantByID(id)
}

func (s *partyFailStore) Version(playbook string, n int) (Version, error) {
	if s.versionErr != nil {
		return Version{}, s.versionErr
	}
	return s.MemoryStore.Version(playbook, n)
}

func TestGatewayPartyReadFailureIs500(t *testing.T) {
	id := "run-6a2b3c4d5e02"
	cases := []struct {
		name  string
		setup func(e *env, id string)
	}{
		{"GetBots fails", func(e *env, _ string) { e.p.API.(fakeAPI).srv.botListErr = true }},
		{"role lookup fails", func(e *env, _ string) { e.p.API.(fakeAPI).srv.failing = map[string]bool{"ops": true} }},
		{"starter lookup fails", func(e *env, id string) { e.p.store.(*MemoryStore).runs[id].StartedBy = "ghost" }},
		{"grant read fails", func(e *env, id string) {
			e.p.store.(*MemoryStore).runs[id].GrantID = 5
			e.p.store = &partyFailStore{MemoryStore: e.p.store.(*MemoryStore), grantErr: fmt.Errorf("boom")}
		}},
		{"owner read fails", func(e *env, _ string) {
			e.p.store = &partyFailStore{MemoryStore: e.p.store.(*MemoryStore), ownerErr: fmt.Errorf("boom")}
		}},
		{"version read fails", func(e *env, _ string) {
			e.p.store = &partyFailStore{MemoryStore: e.p.store.(*MemoryStore), versionErr: fmt.Errorf("boom")}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			e.gwSetup()
			e.gwPlan("fail-pb", "", "alice")
			e.gwRun("fail-pb", id)
			c.setup(e, id)
			for _, q := range []struct{ name, path string }{
				{"list", "/api/v1/runs"},
				{"detail", "/api/v1/runs/" + id},
			} {
				w := gwRequest(e, "GET", q.path, gwUID, "", gwHdr(gwKey, "ops", gwNow, "GET", q.path))
				if w.Code != http.StatusInternalServerError {
					t.Fatalf("%s: %d %s, want 500", q.name, w.Code, w.Body.String())
				}
				if m := decode(t, w); m["error"] != "storage error" {
					t.Fatalf("%s: error = %v", q.name, m["error"])
				}
				if strings.Contains(w.Body.String(), id) || strings.Contains(w.Body.String(), `"id"`) || strings.Contains(w.Body.String(), "[") {
					t.Fatalf("%s: a failed party read returned data: %s", q.name, w.Body.String())
				}
				line := gwLastLog(t, e)
				if !strings.HasSuffix(line, " storage error") || strings.HasSuffix(line, " allowed") {
					t.Fatalf("%s: log line = %q", q.name, line)
				}
			}
		})
	}
}

// ── the party set is paged and filtered, never the whole table ───────────────────────────────────────────────────────

func TestGatewayListPagesAndFiltersOverThePartyRuns(t *testing.T) {
	e := newEnv(t)
	e.gwSetup()
	e.gwPlan("party-a", "", "ops")
	e.gwPlan("party-b", "", "ops")
	e.gwPlan("other-a", "", "alice")
	e.gwPlan("other-c", "", "alice")
	ids := map[string]string{
		"pa1": "run-7a2b3c4d5e01",
		"pa2": "run-7a2b3c4d5e02",
		"pa3": "run-7a2b3c4d5e03",
		"pb1": "run-7a2b3c4d5e04",
		"na1": "run-7a2b3c4d5e05",
		"na2": "run-7a2b3c4d5e06",
		"nc1": "run-7a2b3c4d5e07",
	}
	for _, c := range []struct{ key, pb string }{
		{"pa1", "party-a"}, {"pa2", "party-a"}, {"pa3", "party-a"}, {"pb1", "party-b"},
		{"na1", "other-a"}, {"na2", "other-a"}, {"nc1", "other-c"},
	} {
		e.gwRun(c.pb, ids[c.key])
	}
	ms := e.p.store.(*MemoryStore)
	type state struct {
		at int64
		by string
		ph string
	}
	states := map[string]state{
		"pa1": {1000, "alice", PhaseRequested},
		"pa2": {2000, "bob", PhaseCancelled},
		"pa3": {3000, "alice", PhaseCancelled},
		"pb1": {2500, "alice", PhaseCancelled},
		"na1": {1500, "bob", PhaseRequested},
		"na2": {3500, "alice", PhaseCancelled},
		"nc1": {2800, "alice", PhaseCancelled},
	}
	for k, st := range states {
		r := ms.runs[ids[k]]
		r.StartedAt, r.StartedBy, r.Phase = st.at, st.by, st.ph
	}
	ts := gwNow
	get := func(q string) ([]string, string, string, int) {
		t.Helper()
		ts++
		path := "/api/v1/runs" + q
		w := gwRequest(e, "GET", path, gwUID, "", gwHdr(gwKey, "ops", ts, "GET", path))
		return gwIDs(t, w), w.Header().Get("X-Total-Count"), w.Header().Get("X-Run-Counts"), w.Code
	}
	check := func(q string, want []string, total string) {
		t.Helper()
		got, tot, _, code := get(q)
		if code != http.StatusOK {
			t.Fatalf("%s: code %d", q, code)
		}
		if strings.Join(got, ",") != strings.Join(want, ",") || tot != total {
			t.Fatalf("%s: ids %v total %q, want %v total %q", q, got, tot, want, total)
		}
	}
	// every query works over the four party runs only; the three others never appear
	check("", []string{ids["pa3"], ids["pb1"], ids["pa2"], ids["pa1"]}, "")
	check("?limit=1&offset=1", []string{ids["pb1"]}, "4")
	check("?limit=2&offset=2", []string{ids["pa2"], ids["pa1"]}, "4")
	check("?playbook=party-a", []string{ids["pa3"], ids["pa2"], ids["pa1"]}, "3")
	check("?playbook=other-a", []string{}, "0")
	check("?started_by=bob", []string{ids["pa2"]}, "1")
	check("?sort=start&order=asc", []string{ids["pa1"], ids["pa2"], ids["pb1"], ids["pa3"]}, "4")
	check("?sort=start&order=desc", []string{ids["pa3"], ids["pb1"], ids["pa2"], ids["pa1"]}, "4")
	check("?status=finished&limit=1&offset=1", []string{ids["pb1"]}, "3")
	check("?awaited=approver", []string{ids["pa1"]}, "1")
	check("?since=2000&until=3000", []string{ids["pa3"], ids["pb1"], ids["pa2"]}, "3")
	if _, tot, raw, code := get("?counts=1"); code != http.StatusOK || tot != "4" {
		t.Fatalf("counts: code %d total %q", code, tot)
	} else {
		var counts map[string]int
		if err := json.Unmarshal([]byte(raw), &counts); err != nil {
			t.Fatalf("counts header %q: %v", raw, err)
		}
		if counts["all"] != 4 || counts["finished"] != 3 || counts["waiting"] != 1 || counts["active"] != 1 {
			t.Fatalf("counts = %v, want over the four party runs only", counts)
		}
	}
}

func gwIDs(t *testing.T, w *httptest.ResponseRecorder) []string {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	var rows []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
		t.Fatalf("list body %q: %v", w.Body.String(), err)
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r["id"].(string)
	}
	return out
}
