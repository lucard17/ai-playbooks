package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func serve(t *testing.T, method, path string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	p := &Plugin{}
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
	if w := serve(t, http.MethodPost, "/api/v1/health", h); w.Code != http.StatusNotFound {
		t.Fatalf("method: got %d", w.Code)
	}
}
