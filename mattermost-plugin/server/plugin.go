package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/mattermost/mattermost/server/public/plugin"
)

// Plugin is the plugin object that Mattermost starts.
type Plugin struct {
	plugin.MattermostPlugin

	store Store
}

// OnActivate refuses a server whose database is not PostgreSQL (the migrations use BYTEA; MySQL is out of scope, design.md
// Decision 5), then wires the storage. Stage 1 has no write route yet, so the in-memory store is enough; the SQL store on
// the plugin API's database handle replaces it with the publish route.
func (p *Plugin) OnActivate() error {
	if err := p.checkDriver(); err != nil {
		return err
	}
	p.store = NewMemoryStore()
	return nil
}

func (p *Plugin) checkDriver() error {
	cfg := p.API.GetConfig()
	name := ""
	if cfg != nil && cfg.SqlSettings.DriverName != nil {
		name = *cfg.SqlSettings.DriverName
	}
	if name != "postgres" {
		return fmt.Errorf("ai-playbooks needs a PostgreSQL server database, this server uses %q", name)
	}
	return nil
}

// userID is the only identity the plugin trusts: the header that the Mattermost server sets on a request it has
// authenticated. Nothing in a body, a query or any other header says who the caller is.
func userID(r *http.Request) string {
	return strings.TrimSpace(r.Header.Get("Mattermost-User-Id"))
}

// ServeHTTP answers the requests that Mattermost forwards under /plugins/ai-playbooks/.
func (p *Plugin) ServeHTTP(_ *plugin.Context, w http.ResponseWriter, r *http.Request) {
	if userID(r) == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "not authenticated"})
		return
	}
	switch {
	case r.URL.Path == "/api/v1/health" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
