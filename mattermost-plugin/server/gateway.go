package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode"
)

// A role without a bot of its own reads through ai-most's gateway bot with a signed role assertion (design.md,
// openspec/changes/role-without-bot). The plugin accepts the assertion on the two runs read routes only, scopes the
// answer by the party rule and keeps one audit line per call that carried the header.

const (
	gatewayRoleHeader = "X-Aimost-Role"
	gatewayTsHeader   = "X-Aimost-Ts"
	gatewaySigHeader  = "X-Aimost-Sig"
	gatewayPrefix     = "/plugins/ai-playbooks"
	gatewayWindow     = int64(60)
	gatewayDenied     = "the role assertion was not accepted"
)

type gatewayCtxKey struct{}

type gatewayCall struct{ role string }

// gatewayRoleOf is the role an accepted assertion names on this request (ok false on any ordinary call).
func gatewayRoleOf(r *http.Request) (string, bool) {
	v, ok := r.Context().Value(gatewayCtxKey{}).(gatewayCall)
	if !ok || v.role == "" {
		return "", false
	}
	return v.role, true
}

// gatewayCarriesRole says the call carries the assertion header, whatever its values.
func gatewayCarriesRole(r *http.Request) bool {
	return len(r.Header.Values(gatewayRoleHeader)) > 0
}

// gatewayLogToken makes a value safe for one log line: spaces, control and other non-printable
// characters are percent-escaped and the text is clipped to max bytes.
func gatewayLogToken(s string, max int) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		var part string
		if unicode.IsSpace(r) || !unicode.IsPrint(r) || r == '\u0085' || r == '\u2028' || r == '\u2029' {
			if r <= 0xFF {
				part = fmt.Sprintf("%%%02X", r)
			} else {
				part = fmt.Sprintf("%%U%04X", r)
			}
		} else {
			part = string(r)
		}
		if n+len(part) > max {
			b.WriteString("...")
			break
		}
		b.WriteString(part)
		n += len(part)
	}
	return b.String()
}

// gatewayClaimedRole is the role named in the log line: the header's value made safe and clipped, "-" when empty or repeated.
func gatewayClaimedRole(r *http.Request) string {
	vs := r.Header.Values(gatewayRoleHeader)
	if len(vs) != 1 || vs[0] == "" {
		return "-"
	}
	if s := gatewayLogToken(vs[0], 64); s != "" {
		return s
	}
	return "-"
}

type gatewayRouteKind int

const (
	gatewayOther gatewayRouteKind = iota
	gatewayList
	gatewayDetail
)

// gatewayRouteOf says whether the call is one of the two routes that accept the assertion.
func gatewayRouteOf(r *http.Request) (gatewayRouteKind, string) {
	if r.Method != http.MethodGet {
		return gatewayOther, ""
	}
	p := r.URL.Path
	if p == "/api/v1/runs" {
		return gatewayList, ""
	}
	if rest, ok := strings.CutPrefix(p, "/api/v1/runs/"); ok && rest != "" && !strings.Contains(rest, "/") {
		return gatewayDetail, rest
	}
	return gatewayOther, ""
}

// gatewayObjectOf is what the audit line names: the list, the run, else the method and the (escaped)
// plugin-side path without its query. The values are tokenized so one call writes one line.
func gatewayObjectOf(r *http.Request) string {
	kind, id := gatewayRouteOf(r)
	switch kind {
	case gatewayList:
		return "runs"
	case gatewayDetail:
		if rest, ok := strings.CutPrefix(r.URL.EscapedPath(), "/api/v1/runs/"); ok && rest != "" && !strings.Contains(rest, "/") {
			id = rest
		}
		return "run " + gatewayLogToken(id, 64)
	}
	return gatewayLogToken(r.Method, 16) + " " + gatewayLogToken(r.URL.EscapedPath(), 200)
}

func (p *Plugin) gatewayLog(role, object, decision string) {
	p.logInfo("gateway: role " + gatewayLogToken(role, 64) + " " + object + " " + decision)
}

// gatewayResponse remembers the status a handler wrote, for the audit line's decision word.
type gatewayResponse struct {
	http.ResponseWriter
	status int
}

func (w *gatewayResponse) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *gatewayResponse) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(p)
}

// gatewayStatusDecision is the audit decision word of an accepted assertion that did not end through waits=me or not-a-party.
func gatewayStatusDecision(code int) string {
	switch code {
	case http.StatusOK:
		return "allowed"
	case http.StatusBadRequest:
		return "bad request"
	case http.StatusNotFound:
		return "not-a-party"
	case http.StatusInternalServerError:
		return "storage error"
	case http.StatusBadGateway:
		return "bad gateway"
	}
	return "failed"
}

// gatewayID is the id of the account named by GatewayAccount, "" while it is unset or unknown to the server. As edgeID,
// the login is resolved to an id and the remembered id counts only while the server says it still belongs to that login.
func (p *Plugin) gatewayID() string {
	login := p.settings().GatewayAccount
	if login == "" || p.API == nil {
		return ""
	}
	p.gatewayMu.Lock()
	defer p.gatewayMu.Unlock()
	if p.gatewayLogin == login && p.gatewayUID != "" {
		if u, appErr := p.API.GetUser(p.gatewayUID); appErr == nil && u != nil && strings.EqualFold(u.Username, login) {
			return p.gatewayUID
		}
	}
	u, appErr := p.API.GetUserByUsername(login)
	if appErr != nil || u == nil || !strings.EqualFold(u.Username, login) {
		return ""
	}
	p.gatewayLogin, p.gatewayUID = login, u.Id
	return u.Id
}

func gatewayValidSig(s string) bool {
	if s == "" || len(s)%2 != 0 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func gatewayDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// gatewayRemember records an accepted triple (role, time, signature) and says whether it was new. An entry is dropped
// once its timestamp is more than the window behind the clock, when the time check refuses it anyway.
func (p *Plugin) gatewayRemember(role, tsStr, sig string, ts, now int64) bool {
	p.gatewayReplayMu.Lock()
	defer p.gatewayReplayMu.Unlock()
	if p.gatewaySeen == nil {
		p.gatewaySeen = map[string]int64{}
	}
	for k, t := range p.gatewaySeen {
		if now-t > gatewayWindow {
			delete(p.gatewaySeen, k)
		}
	}
	key := role + "\n" + tsStr + "\n" + sig
	if _, ok := p.gatewaySeen[key]; ok {
		return false
	}
	p.gatewaySeen[key] = ts
	return true
}

// checkGatewayAssertion runs the checks of the shared contract, in the order of the audit line's decisions (the caller
// checked that the call has an account). It answers the role when the assertion is accepted, else the decision word.
func (p *Plugin) checkGatewayAssertion(r *http.Request) (role, decision string, ok bool) {
	c := p.settings()
	if c.GatewayKey == "" || c.GatewayAccount == "" {
		return "", "no key", false
	}
	id := p.gatewayID()
	if id == "" || id != userID(r) {
		return "", "another account", false
	}
	roleVals := r.Header.Values(gatewayRoleHeader)
	if len(roleVals) != 1 {
		return "", "bad header", false
	}
	role = roleVals[0]
	if role == "" || strings.IndexFunc(role, unicode.IsSpace) >= 0 {
		return "", "bad header", false
	}
	tsVals := r.Header.Values(gatewayTsHeader)
	if len(tsVals) != 1 || !gatewayDigits(tsVals[0]) {
		return "", "bad header", false
	}
	tsStr := tsVals[0]
	ts, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil {
		return "", "bad header", false
	}
	sigVals := r.Header.Values(gatewaySigHeader)
	if len(sigVals) != 1 || !gatewayValidSig(sigVals[0]) {
		return "", "bad header", false
	}
	sigHex := sigVals[0]
	got, derr := hex.DecodeString(sigHex)
	if derr != nil {
		return "", "bad header", false
	}
	path := gatewayPrefix + r.URL.Path
	if r.URL.RawQuery != "" {
		path += "?" + r.URL.RawQuery
	}
	sum := sha256.Sum256(nil)
	msg := r.Method + "\n" + path + "\n" + role + "\n" + tsStr + "\n" + hex.EncodeToString(sum[:])
	mac := hmac.New(sha256.New, []byte(c.GatewayKey))
	mac.Write([]byte(msg))
	if !hmac.Equal(got, mac.Sum(nil)) {
		return "", "bad signature", false
	}
	now := p.now().Unix()
	if ts < now-gatewayWindow || ts > now+gatewayWindow {
		return "", "stale time", false
	}
	if !p.gatewayRemember(role, tsStr, sigHex, ts, now) {
		return "", "replay", false
	}
	return role, "", true
}

// roleNameMatches says a name or login names the role: after one leading @ and the surrounding spaces are trimmed, it is
// the role, or the login of the role's bot for the playbook's owner when there is one.
func roleNameMatches(raw, role, botLogin string) bool {
	name := strings.TrimPrefix(asciiTrim(raw), "@")
	if name == "" {
		return false
	}
	return name == role || (botLogin != "" && name == botLogin)
}

// partyChecker reads the party rule for one asserted role within one request: the owners, the role's bot per owner and
// the lookups are kept once, and any read that fails is an error (the route answers 500, never a wider view).
type partyChecker struct {
	p         *Plugin
	role      string
	rr        *runReader
	owners    map[string]string
	ownerSeen map[string]bool
	botLogins map[string]string // owner -> the login of the role's bot ("" when none)
	botSeen   map[string]bool
	logins    map[string]string // account id -> login
	loginSeen map[string]bool
	grants    map[int64]*Grant
	grantSeen map[int64]bool
}

func (p *Plugin) newPartyChecker(role string) *partyChecker {
	return &partyChecker{p: p, role: role, rr: p.newRunReader(), owners: map[string]string{}, ownerSeen: map[string]bool{},
		botLogins: map[string]string{}, botSeen: map[string]bool{}, logins: map[string]string{}, loginSeen: map[string]bool{},
		grants: map[int64]*Grant{}, grantSeen: map[int64]bool{}}
}

var errPartyRead = errors.New("the party rule could not read what it needs")

func (c *partyChecker) ownerOf(playbook string) (string, error) {
	if c.ownerSeen[playbook] {
		return c.owners[playbook], nil
	}
	owner, err := c.p.store.Owner(playbook)
	if errors.Is(err, ErrNotFound) {
		owner = ""
	} else if err != nil {
		return "", err
	}
	c.ownerSeen[playbook], c.owners[playbook] = true, owner
	return owner, nil
}

// botLoginOf resolves the role to the single active bot of the playbook's owner as the authority does; a playbook read
// from git has no person owner, so no role resolves to a bot there.
func (c *partyChecker) botLoginOf(owner string) (string, error) {
	if c.botSeen[owner] {
		return c.botLogins[owner], nil
	}
	book := c.p.authorityBookOf(owner)
	book.botStrict = true
	_, bot, busy := book.accounts(c.role)
	if busy || book.failed || book.scopeBusy {
		return "", errPartyRead
	}
	login := ""
	if bot != nil {
		login = bot.Username
	}
	c.botSeen[owner], c.botLogins[owner] = true, login
	return login, nil
}

func (c *partyChecker) loginOf(uid string) (string, error) {
	if c.loginSeen[uid] {
		return c.logins[uid], nil
	}
	if c.p.API == nil {
		return "", errPartyRead
	}
	u, appErr := c.p.API.GetUser(uid)
	if appErr != nil || u == nil {
		return "", errPartyRead
	}
	c.loginSeen[uid], c.logins[uid] = true, u.Username
	return u.Username, nil
}

func (c *partyChecker) grantOf(id int64) (*Grant, error) {
	if c.grantSeen[id] {
		return c.grants[id], nil
	}
	g, err := c.p.store.GrantByID(id)
	if errors.Is(err, ErrNotFound) {
		c.grantSeen[id], c.grants[id] = true, nil
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	cc := g
	c.grantSeen[id], c.grants[id] = true, &cc
	return &cc, nil
}

func (c *partyChecker) party(run Run) (bool, error) {
	owner, err := c.ownerOf(run.Playbook)
	if err != nil {
		return false, err
	}
	botLogin, err := c.botLoginOf(owner)
	if err != nil {
		return false, err
	}
	rp := c.rr.plan(run.Playbook, run.Version)
	if rp.planErr {
		return false, errPartyRead
	}
	steps, curator := rp.steps, rp.curator
	if run.Values != nil { // the run detail reads the plan its values make; who: and Curator: are skeleton
		plan, _, perr := c.p.runPlanOf(run)
		switch {
		case perr == nil:
			steps, curator = plan.Steps, plan.Curator
		case errors.Is(perr, errUnreadablePlan):
		default:
			return false, perr
		}
	}
	for _, s := range steps {
		who, _ := s["who"].(string)
		for _, n := range performerNames(who) {
			if roleNameMatches(n, c.role, botLogin) {
				return true, nil
			}
		}
	}
	if roleNameMatches(curator, c.role, botLogin) {
		return true, nil
	}
	if run.StandingID != 0 {
		if rp.verInfoErr || rp.blockBad {
			return false, errPartyRead
		}
		for _, n := range rp.blockBy {
			if roleNameMatches(n, c.role, botLogin) {
				return true, nil
			}
		}
	}
	if run.GrantID != 0 {
		g, err := c.grantOf(run.GrantID)
		if err != nil {
			return false, err
		}
		if g != nil && roleNameMatches(g.Role, c.role, botLogin) {
			return true, nil
		}
	}
	if run.RequestedBy != "" && roleNameMatches(run.RequestedBy, c.role, botLogin) {
		return true, nil
	}
	if run.StartedBy != "" {
		login, err := c.loginOf(run.StartedBy)
		if err != nil {
			return false, err
		}
		if roleNameMatches(login, c.role, botLogin) {
			return true, nil
		}
	}
	return false, nil
}

func (p *Plugin) runIsParty(role string, run Run) (bool, error) {
	return p.newPartyChecker(role).party(run)
}

func (p *Plugin) filterPartyRuns(role string, runs []Run) ([]Run, error) {
	pc := p.newPartyChecker(role)
	out := make([]Run, 0, len(runs))
	for _, r := range runs {
		ok, err := pc.party(r)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, r)
		}
	}
	return out, nil
}
