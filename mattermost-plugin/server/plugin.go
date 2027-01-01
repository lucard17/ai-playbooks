package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/mattermost/mattermost/server/public/plugin"
	"github.com/mattermost/mattermost/server/public/pluginapi"
)

// Plugin is the plugin object that Mattermost starts.
type Plugin struct {
	plugin.MattermostPlugin

	store Store
	mux   *http.ServeMux

	conceptDigests sync.Map // "name#n#text sha" -> the concept digest of that version
	grantSeen      sync.Map // "grant id|playbook" -> the last version number looked at
	grantUnchecked sync.Map // grant id -> why it cannot be checked against edits
	grantLogged    sync.Map // "grant id|playbook|n" -> true: the line was written
	reagreeDropsMu sync.Mutex
	reagreeDrops   map[string]dropsBySHA // "d6|<run>|<version>|<digest>|<values>" -> the steps a re-agreement dropped for each earlier digest

	// what a request reads of a version, kept by the version's content (plancache.go)
	planOnce  sync.Once
	planCache *planCache

	// the edge account's login as last resolved, and its id: the id is what the checks compare
	edgeMu    sync.Mutex
	edgeLogin string
	edgeUID   string

	// the gateway bot account's login as last resolved, and its id
	gatewayMu    sync.Mutex
	gatewayLogin string
	gatewayUID   string
	// the accepted assertion triples (role, time, signature) and the time each was accepted (gateway.go)
	gatewayReplayMu sync.Mutex
	gatewaySeen     map[string]int64

	// the plugin's own bot (made on first use) and the Orderer that asks the edge for cards (nil: the edge's own, see orderer())
	botMu sync.Mutex
	botID string
	// the last error of making it (its text only) and when it was last logged
	botErr      string
	botLoggedAt time.Time
	botTriedAt  time.Time
	cards       Orderer

	// openStore opens the storage at activation; nil means the SQL store on the plugin API's database handle.
	openStore func() (Store, error)

	// clock is the time of the plugin (nil: the server's); a test sets it. schedule starts the tick at activation (nil: the cluster
	// helper of the plugin API runs it on one node at a time); a test puts its own, and stops it with the closer.
	clock    func() time.Time
	schedule func(p *Plugin) (closer, error)
	ticker   closer

	// the source of playbooks in git (design.md, Decision 27): src is the one a test puts in place of the platform's (nil: made from the
	// settings); importMu lets one import run at a time; spawn runs what must not hold a request or the tick (nil: a goroutine);
	// polling keeps one poll from starting over another.
	src      Source
	importMu sync.Mutex
	spawn    func(func())
	polling  atomic.Bool

	// the push waiting for the one import that runs at a time (queueImport)
	hookMu      sync.Mutex
	hookPending string
	hookRunning bool

	// the presses on an agreement card that were refused and answered already (a card's list is read again at each press)
	pressSaid pressLog
	staleSaid sync.Map // the bad values of the StaleAfter setting already named in the log

	// one standing-card decision at a time per playbook in this process (D88): a publish/edit, its re-ask and the card route
	standMu    sync.Mutex
	standLocks map[string]*sync.Mutex

	// the last look for runs that have no clocks (see sweepEvery)
	watchMu      sync.Mutex
	watchedAt    int64            // when the watchdog last made a pass (D83)
	watchPosted  map[string]bool  // run|step the watchdog posted about in the pass that is going on
	watchFails   map[string]int   // run -> how many tries in a row failed
	watchBackoff map[string]int64 // run -> when a card whose order could not be kept may be drawn again
	sweepMu      sync.Mutex
	sweptAt      int64
}

const pluginID = "ai-playbooks"

// OnActivate refuses a server whose database is not PostgreSQL (the migrations use BYTEA; MySQL is out of scope, design.md
// Decision 9), then opens the storage (the SQL store on the plugin API's database handle) and the routes.
func (p *Plugin) OnActivate() error {
	if err := p.checkDriver(); err != nil {
		return err
	}
	open := p.openStore
	if open == nil {
		open = p.openSQLStore
	}
	st, err := open()
	if err != nil {
		return err
	}
	p.store = st
	p.mux = p.routes()
	// The bot is made now, not on first use: a server's log then says at once whether it exists. A failure does not stop the plugin;
	// the first use makes another try (botUserID).
	if id, err := p.botUserID(); err == nil {
		p.logInfo("ai-playbooks: the plugin's bot is ready, id " + id)
	}
	return p.startClocks()
}

// OnDeactivate stops the tick.
func (p *Plugin) OnDeactivate() error {
	if p.ticker != nil {
		return p.ticker.Close()
	}
	return nil
}

// openSQLStore takes the server's database handle from the plugin API, applies the migrations and wraps it.
func (p *Plugin) openSQLStore() (Store, error) {
	db, err := pluginapi.NewClient(p.API, p.Driver).Store.GetMasterDB()
	if err != nil {
		return nil, fmt.Errorf("ai-playbooks: no database handle from the server: %w", err)
	}
	if err := Migrate(db); err != nil {
		return nil, fmt.Errorf("ai-playbooks: migrations: %w", err)
	}
	return NewSQLStore(db), nil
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
	if gatewayCarriesRole(r) { // design.md, D2, D3, D6 of role-without-bot
		claimed := gatewayClaimedRole(r)
		object := gatewayObjectOf(r)
		if r.Method != http.MethodGet {
			p.gatewayLog(claimed, object, "method not get")
			fail(w, http.StatusForbidden, gatewayDenied)
			return
		}
		kind, _ := gatewayRouteOf(r)
		if kind == gatewayOther {
			if userID(r) == "" {
				p.gatewayLog(claimed, object, "no account")
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "not authenticated"})
				return
			}
			p.gatewayLog(claimed, object, "other route")
			p.serve(w, r)
			return
		}
		if userID(r) == "" {
			p.gatewayLog(claimed, object, "no account")
			fail(w, http.StatusForbidden, gatewayDenied)
			return
		}
		role, decision, ok := p.checkGatewayAssertion(r)
		if !ok {
			p.gatewayLog(claimed, object, decision)
			fail(w, http.StatusForbidden, gatewayDenied)
			return
		}
		p.serve(w, r.WithContext(context.WithValue(r.Context(), gatewayCtxKey{}, gatewayCall{role: role})))
		return
	}
	// The one door that is open to a caller the server has not authenticated: the platform's webhook, which proves itself by its signature
	// (design.md, Decision 27). It has no account, so it can do nothing an account may only do.
	if userID(r) == "" && !(r.Method == http.MethodPost && r.URL.Path == hookRoute) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "not authenticated"})
		return
	}
	p.serve(w, r)
}

// serve runs the mux under a recover of its own (D90): a panic in a handler is one log line naming only the path and the
// panic value, and the answer is 500 by the guarded writeJSON while the stream is still there. ServeHTTP and the internal
// dispatch of an order card press (orderAct) both come through here: neither has a recovery of its own in the bridge.
func (p *Plugin) serve(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if rec := recover(); rec != nil {
			p.logf("%s: the handler panicked: %s", r.URL.Path, panicText(rec))
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the handler failed"})
		}
	}()
	p.mux.ServeHTTP(w, r)
}

// panicText is a panic value as one line: control characters become spaces, and a value whose String or Error panics is
// named by a fixed text instead, so the recovery's own log cannot panic or break into several lines (D90).
func panicText(v any) string {
	raw := func() (s string) {
		defer func() {
			if recover() != nil {
				s = "unprintable panic value"
			}
		}()
		switch x := v.(type) {
		case string:
			return x
		case error:
			return x.Error()
		case fmt.Stringer:
			return x.String()
		default:
			return fmt.Sprintf("%v", x)
		}
	}()
	var b strings.Builder
	for _, ch := range raw {
		if unicode.IsControl(ch) {
			b.WriteRune(' ')
			continue
		}
		b.WriteRune(ch)
	}
	return b.String()
}

// setHeader sets a response header and says whether the writer had a header at all. Mattermost's plugin HTTP bridge gives a
// nil header when its RPC call for the header failed, as it does when the client's request was cancelled (D90): a nil header
// means the stream is gone, so nothing is set and the caller writes no status and no body.
func setHeader(w http.ResponseWriter, key, value string) bool {
	h := w.Header()
	if h == nil {
		return false
	}
	h.Set(key, value)
	return true
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	if !setHeader(w, "Content-Type", "application/json") {
		return
	}
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
