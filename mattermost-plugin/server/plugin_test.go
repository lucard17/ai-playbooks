package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
)

// fakeAPI answers only GetConfig; the embedded nil interface makes any other call panic, which a test would show.
type fakeAPI struct {
	plugin.API
	driver *string
}

// botOwners: the bots of the fake server and their owners.
var botOwners = map[string]string{"bot-alice": "alice", "bot-alice2": "alice", "bot-bob": "bob"}

func (f fakeAPI) GetBot(id string, _ bool) (*model.Bot, *model.AppError) {
	if o, ok := botOwners[id]; ok {
		return &model.Bot{UserId: id, OwnerId: o}, nil
	}
	return nil, model.NewAppError("GetBot", "app.bot.missing", nil, "", http.StatusNotFound)
}

func (f fakeAPI) GetUser(id string) (*model.User, *model.AppError) {
	if id == "ghost" {
		return nil, model.NewAppError("GetUser", "app.user.missing", nil, "", http.StatusNotFound)
	}
	return &model.User{Id: id}, nil
}

func (f fakeAPI) GetConfig() *model.Config {
	c := &model.Config{}
	c.SqlSettings.DriverName = f.driver
	return c
}

func newPlugin(driver string) *Plugin {
	return &Plugin{
		MattermostPlugin: plugin.MattermostPlugin{API: fakeAPI{driver: &driver}},
		openStore:        func() (Store, error) { return NewMemoryStore(), nil },
	}
}

func serve(t *testing.T, method, path string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	p := newPlugin("postgres")
	if err := p.OnActivate(); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(method, path, nil)
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	p.ServeHTTP(nil, w, r)
	return w
}

func TestHealthOK(t *testing.T) {
	w := serve(t, http.MethodGet, "/api/v1/health", map[string]string{"Mattermost-User-Id": "u1"})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"status":"ok"`) {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
}

func TestHealthNeedsTheServerHeader(t *testing.T) {
	// Other identity-looking headers and queries are ignored: only Mattermost-User-Id counts.
	hdr := map[string]string{"X-Forwarded-User": "u1", "Authorization": "Bearer x", "X-User-Id": "u1"}
	w := serve(t, http.MethodGet, "/api/v1/health?user_id=u1", hdr)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("got %d, want 401", w.Code)
	}
}

func TestUnknownRouteAndMethod(t *testing.T) {
	h := map[string]string{"Mattermost-User-Id": "u1"}
	if w := serve(t, http.MethodGet, "/api/v1/nope", h); w.Code != http.StatusNotFound {
		t.Fatalf("route: got %d", w.Code)
	}
	if w := serve(t, http.MethodPost, "/api/v1/health", h); w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("method: got %d", w.Code)
	}
}

func TestActivateRefusesNonPostgres(t *testing.T) {
	for _, d := range []string{"mysql", ""} {
		err := newPlugin(d).OnActivate()
		if err == nil || !strings.Contains(err.Error(), "PostgreSQL") {
			t.Fatalf("driver %q: err = %v", d, err)
		}
	}
	if err := newPlugin("postgres").OnActivate(); err != nil {
		t.Fatal(err)
	}
}
