package main

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
)

// goneWriter is a response writer whose Header() is nil: what Mattermost's plugin HTTP bridge hands a handler when its
// header RPC call failed because the client's request was cancelled (D90). It records what the handler tried to write.
type goneWriter struct {
	headerWrites int
	body         bytes.Buffer
}

func (w *goneWriter) Header() http.Header { return nil }
func (w *goneWriter) WriteHeader(int)     { w.headerWrites++ }

// Write fails like the dead bridge's writer and still records what the handler tried to write.
func (w *goneWriter) Write(b []byte) (int, error) {
	w.body.Write(b)
	return 0, errors.New("the response stream is gone")
}

func activatedPlugin(t *testing.T) *Plugin {
	t.Helper()
	p := newPlugin("postgres")
	if err := p.OnActivate(); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestNilHeaderWriteJSONWritesNothingAndDoesNotPanic(t *testing.T) {
	w := &goneWriter{}
	writeJSON(w, http.StatusOK, map[string]string{"ok": "yes"})
	if w.headerWrites != 0 || w.body.Len() != 0 {
		t.Fatalf("a nil header wrote %d status lines and %d body bytes, want none", w.headerWrites, w.body.Len())
	}
}

func TestNilHeaderRouteAnswersNothingAndDoesNotPanic(t *testing.T) {
	p := activatedPlugin(t)
	r := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	r.Header.Set("Mattermost-User-Id", "u1")
	w := &goneWriter{}
	p.ServeHTTP(nil, w, r)
	if w.headerWrites != 0 || w.body.Len() != 0 {
		t.Fatalf("a nil-header request wrote %d status lines and %d body bytes, want none", w.headerWrites, w.body.Len())
	}
}

func TestAPanickingHandlerAnswers500LogsAndTheNextRequestIsServed(t *testing.T) {
	p := activatedPlugin(t)
	p.mux.HandleFunc("GET /api/v1/boom", func(http.ResponseWriter, *http.Request) { panic("boom") })

	r := httptest.NewRequest(http.MethodGet, "/api/v1/boom?token=topsecret", nil)
	r.Header.Set("Mattermost-User-Id", "u1")
	w := httptest.NewRecorder()
	p.ServeHTTP(nil, w, r)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("a panicking handler answered %d, want 500", w.Code)
	}
	logs := p.API.(fakeAPI).srv.logs
	joined := strings.Join(logs, "\n")
	if !strings.Contains(joined, "boom") || !strings.Contains(joined, "/api/v1/boom") {
		t.Fatalf("the panic was not logged with the path and value: %v", logs)
	}
	if strings.Contains(joined, "topsecret") {
		t.Fatalf("the query was logged: %v", logs)
	}

	// the same panic with a nil header writes nothing and still does not escape
	gone := &goneWriter{}
	r2 := httptest.NewRequest(http.MethodGet, "/api/v1/boom", nil)
	r2.Header.Set("Mattermost-User-Id", "u1")
	p.ServeHTTP(nil, gone, r2)
	if gone.headerWrites != 0 || gone.body.Len() != 0 {
		t.Fatalf("a panic with a nil header wrote %d status lines and %d body bytes, want none", gone.headerWrites, gone.body.Len())
	}

	// the plugin still serves the next request
	next := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	next.Header.Set("Mattermost-User-Id", "u1")
	nw := httptest.NewRecorder()
	p.ServeHTTP(nil, nw, next)
	if nw.Code != http.StatusOK || !strings.Contains(nw.Body.String(), `"status":"ok"`) {
		t.Fatalf("the next request after a panic: %d %s", nw.Code, nw.Body.String())
	}
}

func TestNilHeaderFileDownloadWritesNothingAndDoesNotPanic(t *testing.T) {
	e := newEnv(t)
	if w := e.publish("delivery", "u1", "plan", file("file:move.sh", "move.sh", "echo")); w.Code != http.StatusCreated {
		t.Fatalf("publish: %d %s", w.Code, w.Body.String())
	}
	r := httptest.NewRequest(http.MethodGet, "/api/v1/playbooks/delivery/versions/1/file?key=file:move.sh", nil)
	r.Header.Set("Mattermost-User-Id", "u1")
	w := &goneWriter{}
	e.p.ServeHTTP(nil, w, r)
	if w.headerWrites != 0 || w.body.Len() != 0 {
		t.Fatalf("a nil-header file download wrote %d status lines and %d body bytes, want none", w.headerWrites, w.body.Len())
	}
}

func TestNormalWriterKeepsItsHeaders(t *testing.T) {
	e := newEnv(t)
	if w := e.publish("delivery", "u1", "plan", file("file:move.sh", "move.sh", "echo")); w.Code != http.StatusCreated {
		t.Fatalf("publish: %d %s", w.Code, w.Body.String())
	}
	health := e.do("GET", "/api/v1/health", "u1", nil)
	if health.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("health Content-Type = %q", health.Header().Get("Content-Type"))
	}
	f := e.do("GET", "/api/v1/playbooks/delivery/versions/1/file?key=file:move.sh", "u1", nil)
	if f.Code != http.StatusOK || f.Body.String() != "echo" {
		t.Fatalf("file: %d %q", f.Code, f.Body.String())
	}
	if f.Header().Get("Content-Type") != "application/octet-stream" || f.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("file headers: %v", f.Header())
	}
}

// noisyPanic is a panic value with control characters that must not break the log line.
type noisyPanic struct{}

func (noisyPanic) String() string { return "first\nsecond\tthird\x00fourth" }

// hostileString and hostileError panic when the logger formats them.
type hostileString struct{}

func (hostileString) String() string { panic("stringer boom") }

type hostileError struct{}

func (hostileError) Error() string { panic("error boom") }

func TestPanicLogStaysOnOneLineAndAHostileValueDoesNotEscape(t *testing.T) {
	p := activatedPlugin(t)
	p.mux.HandleFunc("GET /api/v1/noisy", func(http.ResponseWriter, *http.Request) { panic(noisyPanic{}) })
	p.mux.HandleFunc("GET /api/v1/hostile-string", func(http.ResponseWriter, *http.Request) { panic(hostileString{}) })
	p.mux.HandleFunc("GET /api/v1/hostile-error", func(http.ResponseWriter, *http.Request) { panic(hostileError{}) })
	srv := p.API.(fakeAPI).srv

	do := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Header.Set("Mattermost-User-Id", "u1")
		w := httptest.NewRecorder()
		p.ServeHTTP(nil, w, r)
		return w
	}
	if w := do("/api/v1/noisy"); w.Code != http.StatusInternalServerError {
		t.Fatalf("noisy panic answered %d, want 500", w.Code)
	}
	last := srv.logs[len(srv.logs)-1]
	if strings.ContainsAny(last, "\n\t\x00") || !strings.Contains(last, "first second third fourth") {
		t.Fatalf("the log line is not one sanitized line: %q", last)
	}
	for _, path := range []string{"/api/v1/hostile-string", "/api/v1/hostile-error"} {
		if w := do(path); w.Code != http.StatusInternalServerError {
			t.Fatalf("%s answered %d, want 500", path, w.Code)
		}
		line := srv.logs[len(srv.logs)-1]
		if !strings.Contains(line, path) || !strings.Contains(line, "unprintable panic value") {
			t.Fatalf("%s: log line %q lacks the path or the fixed text", path, line)
		}
	}
}

func TestAHandlerPanicDuringAnOrderPressIsRecoveredAndThePressIsReadAgain(t *testing.T) {
	p := activatedPlugin(t)
	srv := p.API.(fakeAPI).srv
	srv.posts["card1"] = &model.Post{Id: "card1", ChannelId: "chan-1"}
	p.mux = http.NewServeMux()
	p.mux.HandleFunc("POST /api/v1/runs/{run}/cancel", func(http.ResponseWriter, *http.Request) { panic("cancel boom") })

	o := Order{Card: "card1", Kind: OrderCancel, Target: "run-1", Why: "w", By: "carol", At: 100, ExpiresAt: 200}
	if done := p.orderAct(o, "card1", "rec1", "yes"); done {
		t.Fatalf("a 500 answer must leave the press to be read again")
	}
	joined := strings.Join(srv.logs, "\n")
	if !strings.Contains(joined, "cancel boom") || !strings.Contains(joined, "/api/v1/runs/run-1/cancel") {
		t.Fatalf("the press panic was not logged with path and value: %v", srv.logs)
	}
	if len(srv.sent) == 0 || !strings.Contains(srv.sent[len(srv.sent)-1].Message, "the handler failed") {
		t.Fatalf("the 500 answer is not the reason given to the press: %v", srv.sent)
	}
}
