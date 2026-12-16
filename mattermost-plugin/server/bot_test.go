package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func logsText(p *Plugin) string { return strings.Join(p.API.(fakeAPI).srv.logs, "\n") }

func serveOn(p *Plugin) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	r.Header.Set("Mattermost-User-Id", "u1")
	w := httptest.NewRecorder()
	p.ServeHTTP(nil, w, r)
	return w
}

func TestActivationMakesTheBot(t *testing.T) {
	p := newPlugin("postgres")
	if err := p.OnActivate(); err != nil {
		t.Fatal(err)
	}
	if got := p.API.(fakeAPI).srv.users["pbot"]; got != "ai-playbooks" {
		t.Fatalf("the bot was not made at activation: %v", p.API.(fakeAPI).srv.users)
	}
	if !strings.Contains(logsText(p), "pbot") {
		t.Fatalf("no log line with the bot id: %q", logsText(p))
	}
}

func TestActivationSurvivesABotError(t *testing.T) {
	p := newPlugin("postgres")
	p.API.(fakeAPI).srv.botErr = errors.New("permission denied for bots")
	if err := p.OnActivate(); err != nil {
		t.Fatalf("the plugin must activate without its bot: %v", err)
	}
	if l := logsText(p); !strings.Contains(l, "permission denied for bots") {
		t.Fatalf("the cause is not in the log: %q", l)
	}
	// the lazy path is the retry
	p.API.(fakeAPI).srv.botErr = nil
	if id, err := p.botUserID(); err != nil || id != "pbot" {
		t.Fatalf("retry: %q %v", id, err)
	}
}

func TestSwallowedBotErrorIsLoggedOncePerMinute(t *testing.T) {
	p := newPlugin("postgres")
	now := time.Unix(1_000_000, 0)
	p.clock = func() time.Time { return now }
	p.API.(fakeAPI).srv.botErr = errors.New("bot refused")
	if err := p.OnActivate(); err != nil {
		t.Fatal(err)
	}
	count := func() int { return strings.Count(logsText(p), "bot refused") }
	base := count()
	for i := 0; i < 5; i++ {
		p.approvers(Version{Text: "no approvers line"}, "someone") // swallows the bot's error
	}
	if count() != base {
		t.Fatalf("logged again within the minute: %d vs %d", count(), base)
	}
	now = now.Add(59 * time.Second)
	p.approvers(Version{Text: "no approvers line"}, "someone")
	if count() != base {
		t.Fatalf("logged at 59 s: %d vs %d", count(), base)
	}
	now = now.Add(time.Second) // 60 s since the last line
	p.approvers(Version{Text: "no approvers line"}, "someone")
	if count() != base+1 {
		t.Fatalf("a swallowed error at 60 s was not logged: %d vs %d", count(), base+1)
	}
}

func TestSwallowedBotErrorLogsWithoutActivation(t *testing.T) {
	p := newPlugin("postgres") // OnActivate is not called: the lazy path alone
	p.API.(fakeAPI).srv.botErr = errors.New("late failure")
	p.approvers(Version{Text: "x"}, "someone")
	if !strings.Contains(logsText(p), "late failure") {
		t.Fatalf("not logged: %q", logsText(p))
	}
}

func healthAs(p *Plugin, uid string) string {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	r.Header.Set("Mattermost-User-Id", uid)
	w := httptest.NewRecorder()
	p.ServeHTTP(nil, w, r)
	return w.Body.String()
}

func TestHealthReportsTheBot(t *testing.T) {
	p := newPlugin("postgres")
	if err := p.OnActivate(); err != nil {
		t.Fatal(err)
	}
	if b := healthAs(p, "u1"); !strings.Contains(b, `"bot":"ok"`) || strings.Contains(b, "bot_error") {
		t.Fatalf("got %s", b)
	}
	q := newPlugin("postgres")
	q.API.(fakeAPI).srv.admins = map[string]bool{"root": true}
	q.API.(fakeAPI).srv.botErr = errors.New("bot refused")
	if err := q.OnActivate(); err != nil {
		t.Fatal(err)
	}
	b := healthAs(q, "root")
	if !strings.Contains(b, `"bot":"missing"`) || !strings.Contains(b, `"bot_error":"`) || !strings.Contains(b, "bot refused") || !strings.Contains(b, `"status":"ok"`) {
		t.Fatalf("admin got %s", b)
	}
}

func TestHealthHidesTheBotErrorFromANonAdmin(t *testing.T) {
	p := newPlugin("postgres")
	p.API.(fakeAPI).srv.admins = map[string]bool{"root": true}
	p.API.(fakeAPI).srv.botErr = errors.New("bot refused")
	if err := p.OnActivate(); err != nil {
		t.Fatal(err)
	}
	b := healthAs(p, "u1")
	if !strings.Contains(b, `"bot":"missing"`) || strings.Contains(b, "bot_error") || strings.Contains(b, "bot refused") {
		t.Fatalf("got %s", b)
	}
}

func TestHealthNeverMakesTheBot(t *testing.T) {
	p := newPlugin("postgres")
	srv := p.API.(fakeAPI).srv
	srv.admins = map[string]bool{"root": true}
	srv.botErr = errors.New("bot refused")
	if err := p.OnActivate(); err != nil {
		t.Fatal(err)
	}
	calls := srv.botCalls
	for i := 0; i < 3; i++ {
		healthAs(p, "u1")
		healthAs(p, "root")
	}
	if srv.botCalls != calls {
		t.Fatalf("health called EnsureBotUser %d times", srv.botCalls-calls)
	}
	// before any attempt: missing, and still no call
	q := newPlugin("postgres")
	q.API.(fakeAPI).srv.admins = map[string]bool{"root": true}
	q.store = NewMemoryStore()
	q.mux = q.routes()
	if b := healthAs(q, "root"); !strings.Contains(b, `"bot":"missing"`) || q.API.(fakeAPI).srv.botCalls != 0 {
		t.Fatalf("got %s, calls %d", b, q.API.(fakeAPI).srv.botCalls)
	}
}

func TestHealthFollowsARepairedBot(t *testing.T) {
	p := newPlugin("postgres")
	srv := p.API.(fakeAPI).srv
	srv.admins = map[string]bool{"root": true}
	now := time.Unix(1_000_000, 0)
	p.clock = func() time.Time { return now }
	srv.botErr = errors.New("bot refused")
	if err := p.OnActivate(); err != nil {
		t.Fatal(err)
	}
	srv.botErr = nil
	if b := healthAs(p, "root"); !strings.Contains(b, `"bot":"missing"`) {
		t.Fatalf("health made the bot: %s", b)
	}
	now = now.Add(30 * time.Second)
	p.Tick() // the clock tick is the retry
	if b := healthAs(p, "root"); !strings.Contains(b, `"bot":"ok"`) || strings.Contains(b, "bot_error") || strings.Contains(b, "bot refused") {
		t.Fatalf("got %s", b)
	}
}

func TestTickRetriesTheBotNotMoreOftenThanEvery30Seconds(t *testing.T) {
	p := newPlugin("postgres")
	srv := p.API.(fakeAPI).srv
	now := time.Unix(1_000_000, 0)
	p.clock = func() time.Time { return now }
	srv.botErr = errors.New("bot refused")
	if err := p.OnActivate(); err != nil {
		t.Fatal(err)
	}
	calls := srv.botCalls
	now = now.Add(29 * time.Second)
	p.Tick()
	if srv.botCalls != calls {
		t.Fatalf("retried at 29 s")
	}
	now = now.Add(time.Second)
	p.Tick()
	if srv.botCalls != calls+1 {
		t.Fatalf("not retried at 30 s: %d vs %d", srv.botCalls, calls+1)
	}
}

func TestActivationWithoutAPIDoesNotPanicOnLog(t *testing.T) {
	p := &Plugin{}
	p.logInfo("x") // no API: nothing to log to, and no panic
}
