package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/mattermost/mattermost/server/public/model"
)

// The agreement is the person's press on an edge card (design.md, Stage 2 and Decision 7). The plugin takes it only from a bot
// that may publish the playbook, through `aimost api`, with the id of the edge's press record, and checks that record and the
// card it names on the server itself. The page has no button that decides.
//
// The layout of the records is ai-most's (src/aimost/attest.py, edge.py `record_press`, edgecards.py): a record is a post of
// the edge account whose props `<prefix>_press` hold {post (the card's id), kind, user_id (the presser, read by the edge from
// the server), by, at, hash (of the card's text without its rule line), author, requester, id (the confirmation's id), answer,
// block (the commands the presser saw, one per code block), rule, buttons}; a card is a post of the edge account whose props
// `<prefix>_card` hold {kind, id, requester (the bot that asked), request, agent, nonce, at}. Both were read from that code, not
// from a running edge (the live check of this stage says whether it holds). With EDGE_PRESS_POSTS=off the record is an entry of
// the card's own list instead (pressRecord).

const (
	defaultPropsPrefix = "aimost"
	via                = "edge-card"
)

// settings are the plugin's own settings (plugin.json): the login of ai-most's edge account, and the prefix ai-most puts before
// the names of its post props (its AIMOST_PROPS_PREFIX; the default is its default).
type settings struct {
	EdgeAccount string
	// GatewayAccount is the login of ai-most's gateway bot (the bot of the role named by API_GATEWAY); GatewayKey is the
	// installation key of that gateway, a secret setting: read in the assertion check only and shown nowhere.
	GatewayAccount string
	GatewayKey     string
	PropsPrefix    string
	Confirmers     string // logins, comma-separated: the people whose press may agree on this server; empty — no limit
	RunChannel     string // `<team>/<channel>`: where the threads of runs live (the go card, the mentions of the actors)
	// the clocks (design.md, Decisions 22 to 25): Go durations ("90m"; a bare number is minutes), the tick in seconds, and the quiet hours
	RemindEvery, GoWithin, ReadyWait string
	TickSeconds                      string
	CardTTLHours                     string // how long a card of the plugin can be pressed (1 to 168 hours; default 2)
	StepStaleAfter                   string // how long a step in hand may have no mark before the watchdog asks (D83): `^[0-9]+[hd]$`, 1h to 90d; default 24h; a step's own `within:` wins
	StaleAfter                       string // how long a run that is not over may have no line before the lists call it stale (D75): `^[0-9]+[hd]$`, 1h to 90d; default 7d
	QuietFrom, QuietTo, QuietZone    string
	// the source of playbooks in git (design.md, Decision 27). SourceToken and SourceHookSecret are secrets: they are read here and
	// nowhere else, and no route, log or page shows them.
	SourceKind, SourceBaseURL, SourceRepo, SourceRef, SourceRoot string
	SourceToken, SourceHookSecret                                string
	Lang                                                         string // the language of the phrases the plugin puts into chat (D66, D67): "ru" (default) or "en"
}

func (p *Plugin) settings() settings {
	var c settings
	if p.API != nil {
		_ = p.API.LoadPluginConfiguration(&c)
	}
	if c.PropsPrefix = strings.TrimSpace(c.PropsPrefix); c.PropsPrefix == "" {
		c.PropsPrefix = defaultPropsPrefix
	}
	c.EdgeAccount = strings.TrimPrefix(strings.TrimSpace(c.EdgeAccount), "@")
	c.GatewayAccount = strings.TrimPrefix(strings.TrimSpace(c.GatewayAccount), "@")
	c.Lang = normalizeLang(c.Lang)
	return c
}

// confirmerLogins are the logins of the Confirmers setting, trimmed, without an at sign, once each; nil while the setting names
// no one (then the server sets no limit of its own).
func (p *Plugin) confirmerLogins() []string {
	var out []string
	seen := map[string]bool{}
	for _, x := range strings.Split(p.settings().Confirmers, ",") {
		x = strings.TrimPrefix(strings.TrimSpace(x), "@")
		if k := strings.ToLower(x); x != "" && !seen[k] {
			seen[k] = true
			out = append(out, x)
		}
	}
	return out
}

// confirmerIDs resolves the Confirmers setting to account ids (what every check compares); set is false while the setting names
// no one. A login the server does not know refuses every agreement until it is corrected: a typo must not read as "no limit" or
// quietly drop a person; a lookup that fails for another reason is a server error, to be tried again.
func (p *Plugin) confirmerIDs() (ids map[string]bool, set bool, why *refusal) {
	logins := p.confirmerLogins()
	if len(logins) == 0 {
		return nil, false, nil
	}
	ids = map[string]bool{}
	for _, l := range logins {
		u, appErr := p.API.GetUserByUsername(l)
		if appErr != nil && appErr.StatusCode != http.StatusNotFound { // the server could not say: not a typo, try again
			return nil, true, refuse(http.StatusServiceUnavailable, "the server could not look up @%s of the plugin setting Confirmers: try again", l)
		}
		if appErr != nil || u == nil || !strings.EqualFold(u.Username, l) {
			return nil, true, refuse(http.StatusForbidden, "the plugin setting Confirmers names @%s, which the server does not know: no agreement is taken until the setting is corrected", l)
		}
		ids[u.Id] = true
	}
	return ids, true, nil
}

// edgeID is the id of the edge account named in the settings, "" while none is set or the server does not know it. The login is
// resolved to an id and the id is kept; what every check compares is the id, never a login. A kept id is asked about again
// each time (as ai-most does): an account deleted and made again under the same login has another id.
func (p *Plugin) edgeID() string {
	login := p.settings().EdgeAccount
	if login == "" {
		return ""
	}
	p.edgeMu.Lock()
	defer p.edgeMu.Unlock()
	if p.edgeLogin == login && p.edgeUID != "" {
		// the remembered id is only a hint: it counts while the server says that id still belongs to that login
		if u, appErr := p.API.GetUser(p.edgeUID); appErr == nil && u != nil && strings.EqualFold(u.Username, login) {
			return p.edgeUID
		}
	}
	u, appErr := p.API.GetUserByUsername(login)
	if appErr != nil || u == nil || !strings.EqualFold(u.Username, login) {
		return ""
	}
	p.edgeLogin, p.edgeUID = login, u.Id
	return u.Id
}

// agreementLine is the command block of the card, built from the plugin's own database: what exactly is agreed.
func agreementLine(name string, version int, digest string) string {
	return fmt.Sprintf("agree playbook %s version %d digest %s", name, version, digest)
}

// cardTitle is the first line of the card ai-most's template draws for an action "agree to playbook <name>, version <n>"
// (confirm.TEMPLATE: `🛡 **Confirm: {do}**`). The command line says what is agreed; the title is what the person reads first,
// so both must name the same playbook and version.
func cardTitle(name string, version int) string {
	return fmt.Sprintf("🛡 **Confirm: agree to playbook %s, version %d**\n", name, version)
}

// cardNamesPlaybook reads the text the edge posts: its first line, `[@person ]…🗂 for @<the bot that asked>` (edgecards._head —
// who is told and which bot asks), then the template's title on the next line. The head must name the requesting bot of the
// card's record, and the title must come right after it.
func cardNamesPlaybook(message, name string, version int, requesterLogin string) bool {
	head, rest, ok := strings.Cut(message, "\n")
	if !ok || requesterLogin == "" || !strings.HasPrefix(rest, cardTitle(name, version)) {
		return false
	}
	asks := "🗂 for @" + requesterLogin
	if head != asks {
		before, found := strings.CutSuffix(head, " "+asks)
		if !found {
			return false
		}
		for _, w := range strings.Split(before, " ") { // the people the edge tells, each as @login
			if len(w) < 2 || w[0] != '@' || strings.ContainsAny(w, "\n\r") {
				return false
			}
		}
	}
	return true
}

var outcomeRe = regexp.MustCompile(`\n\n(?:✅ confirmed|❌ declined) — @\S+\z`)

// cardHash is ai-most's attest.text_hash of a pressed confirmation card: the text as the presser saw it (the outcome line
// the edge adds after the press, and the italic rule line, are not part of it), trimmed.
func cardHash(message string) string {
	m := outcomeRe.ReplaceAllString(strings.TrimRight(message, " \t\r\n"), "")
	lines := strings.Split(strings.TrimRight(m, " \t\r\n"), "\n")
	if n := len(lines); n > 1 && strings.HasPrefix(lines[n-1], "_") && strings.HasSuffix(lines[n-1], "_") {
		m = strings.Join(lines[:n-1], "\n")
	}
	sum := sha256.Sum256([]byte(strings.TrimSpace(strings.TrimRight(m, " \t\r\n"))))
	return hex.EncodeToString(sum[:])
}

// numProp is a number of a props map (a JSON number, or the integer a caller put in), 0 where there is none.
func numProp(m map[string]any, k string) int64 {
	switch v := m[k].(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case int:
		return int64(v)
	case json.Number:
		n, _ := v.Int64()
		return n
	}
	return 0
}

// cardPresses is the list of press records a card of the edge keeps in its own props (ai-most with EDGE_PRESS_POSTS=off).
func cardPresses(card *model.Post, prefix string) []any {
	l, _ := card.GetProp(prefix + "_presses").([]any)
	return l
}

// pressRecord reads the press record the agreement names, in either shape the edge writes it in (ai-most's `attest.records`):
//   - a post of the edge account carrying `<prefix>_press`; its id is the post's id, its time the server's `create_at`;
//   - an entry of the list `<prefix>_presses` in the props of a card of the edge account (EDGE_PRESS_POSTS=off, ai-most >= 0.2.2):
//     its id is `<card post id>:<n>`, n counted from 1 over the raw list, its time the edge's own `at`. The entry must name the
//     card it sits in. The layout was read from ai-most's sources (src/aimost/attest.py, edge.py) and docs/authority.md.
//
// listed is n for an entry of a card's list, 0 for a post; recAt is the record's time in ms.
func (p *Plugin) pressRecord(record, edge, prefix string) (press map[string]any, recAt int64, listed int, why *refusal) {
	if cardID, ns, has := strings.Cut(record, ":"); has {
		n, err := strconv.Atoi(ns)
		if err != nil || n < 1 || strconv.Itoa(n) != ns { // `1`, not `01` or `+1`: one entry has one id, the one the store keys it by
			return nil, 0, 0, refuse(http.StatusForbidden, "that is not a press record of the edge account")
		}
		card, appErr := p.API.GetPost(cardID)
		if appErr != nil || card == nil || card.UserId != edge || card.DeleteAt != 0 {
			return nil, 0, 0, refuse(http.StatusForbidden, "that is not a press record of the edge account")
		}
		list := cardPresses(card, prefix)
		if n > len(list) {
			return nil, 0, 0, refuse(http.StatusForbidden, "that post of the edge account carries no press record")
		}
		press, _ = list[n-1].(map[string]any)
		if press == nil || strProp(press, "post") != cardID {
			return nil, 0, 0, refuse(http.StatusForbidden, "that post of the edge account carries no press record")
		}
		return press, numProp(press, "at"), n, nil
	}
	rec, appErr := p.API.GetPost(record)
	if appErr != nil || rec == nil || rec.UserId != edge || rec.DeleteAt != 0 {
		return nil, 0, 0, refuse(http.StatusForbidden, "that is not a press record of the edge account")
	}
	if press = mapProp(rec, prefix+"_press"); press == nil {
		return nil, 0, 0, refuse(http.StatusForbidden, "that post of the edge account carries no press record")
	}
	return press, rec.CreateAt, 0, nil
}

func strProp(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

func mapProp(post *model.Post, key string) map[string]any {
	m, _ := post.GetProp(key).(map[string]any)
	return m
}

// refusal is a reason the plugin gives for not taking an agreement.
type refusal struct {
	code int
	msg  string
}

func (r *refusal) Error() string { return r.msg }

func refuse(code int, format string, a ...any) *refusal {
	return &refusal{code, fmt.Sprintf(format, a...)}
}

type agreementRequest struct {
	Record string `json:"record"`
}

// approvers are the logins that may agree to a version: the `Approvers:` line of its text (Decision 8); without one, the person
// the name belongs to.
func (p *Plugin) approvers(v Version, owner string) map[string]bool {
	out := map[string]bool{}
	for _, a := range ParseApprovers(v.Text) {
		out[strings.ToLower(a)] = true
	}
	if len(out) == 0 {
		if bot, _ := p.botUserID(); bot != "" && owner == bot {
			return out // a name from git is the plugin's own: it has no person to fall back on, the plan must name its approvers
		}
		if u, appErr := p.API.GetUser(p.principal(owner)); appErr == nil && u != nil {
			out[strings.ToLower(u.Username)] = true
		}
	}
	return out
}

func decodeBody(w http.ResponseWriter, r *http.Request, v any) error {
	return json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(v)
}

func sortStrings(s []string) { sort.Strings(s) }

// carried compares the steps of the version whose agreement ended with the latest version by the fingerprint the plugin computes
// itself: a step with the same fingerprint is carried (the marks of stage 3 stay with it), the others are changed or new.
func (p *Plugin) carried(vs []Version, from, to int) (carried, changed []string) {
	if from < 1 || to > len(vs) || from >= to {
		return nil, nil
	}
	old, _ := ParsePlan(vs[from-1].Text)
	cur, _ := ParsePlan(vs[to-1].Text)
	if old == nil || cur == nil {
		return nil, nil
	}
	was := Fingerprints(old.Steps, planMode(old))
	for _, s := range cur.Steps {
		num := StepNum(s)
		if fp, ok := was[num]; ok && fp == Fingerprint(s, planMode(cur)) {
			carried = append(carried, num)
		} else {
			changed = append(changed, num)
		}
	}
	return carried, changed
}

// agree takes the agreement of one version from a bot, on the proof of an edge press record.
func (p *Plugin) agree(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	name := r.PathValue("name")
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || !nameRe.MatchString(name) {
		fail(w, http.StatusBadRequest, "bad playbook or version")
		return
	}
	var req agreementRequest
	if err := decodeBody(w, r, &req); err != nil || req.Record == "" || len(req.Record) > 64 {
		fail(w, http.StatusForbidden, "an agreement needs the id of the edge's press record")
		return
	}
	a, why := p.checkAgreement(uid, name, n, req.Record)
	if why != nil {
		fail(w, why.code, why.msg)
		return
	}
	switch err := p.store.AddAgreement(a); {
	case errors.Is(err, ErrStale):
		fail(w, http.StatusConflict, "version "+strconv.Itoa(n)+" is not the latest any more; a new card is needed for the latest version")
	case errors.Is(err, ErrRecordUsed):
		fail(w, http.StatusConflict, "this press record gave an agreement already; one press is one agreement")
	case errors.Is(err, ErrAlreadyAgreed):
		fail(w, http.StatusConflict, "this version is agreed already")
	case err != nil:
		storeErr(w, err)
	default:
		p.resumeWaiting(name) // a run that waited for this agreement asks for its go now
		writeJSON(w, http.StatusCreated, map[string]any{"playbook": name, "version": n, "digest": a.Digest, "agreed_by": a.AgreedByName, "agreed_at": a.AgreedAt})
	}
}

// checkAgreement is every check of the spec requirement "The agreement is the person's press on an edge card", in the order of
// its text. It reads only from the server's posts and the plugin's own database; nothing that decides comes from the body but
// the id of the record.
func (p *Plugin) checkAgreement(uid, name string, n int, record string) (Agreement, *refusal) {
	var none Agreement
	edge := p.edgeID()
	if edge == "" {
		return none, refuse(http.StatusForbidden, "the plugin does not know ai-most's edge account (the plugin setting EdgeAccount): no person's act is taken")
	}
	if p.API == nil || p.botOwner(uid) == "" {
		return none, refuse(http.StatusForbidden, "an agreement comes only from a bot, through aimost api; the page has no button that decides")
	}
	owner, err := p.store.Owner(name)
	if err != nil {
		return none, refuse(http.StatusNotFound, "not found")
	}
	if !p.mayPublish(uid, owner) {
		return none, refuse(http.StatusForbidden, "%s", notYours(name))
	}
	v, err := p.store.Version(name, n)
	if err != nil {
		return none, refuse(http.StatusNotFound, "not found")
	}
	all, verr := p.store.Versions(name)
	if verr != nil {
		return none, refuse(http.StatusInternalServerError, "storage error")
	}
	if len(all) != n {
		allowed := false
		if len(all) > n {
			latest := all[len(all)-1]
			dv, e1 := p.VersionDigest(v)
			dl, e2 := p.VersionDigest(latest)
			pv, _ := ParsePlan(v.Text)
			allowed = e1 == nil && e2 == nil && pv != nil && (pv.Mode == "flexible" || pv.Mode == "draft") && dv == dl
		}
		if !allowed {
			return none, refuse(http.StatusConflict, "version %d is not the latest; agree to the latest version", n)
		}
	}
	if plan, perrs := ParsePlan(v.Text); plan == nil {
		return none, refuse(http.StatusForbidden, "the server cannot parse the playbook of version %d (%s): no one agrees to a playbook the plugin cannot read", n, strings.Join(perrs, "; "))
	} else if bad := playbookProblems(plan); bad != "" {
		return none, refuse(http.StatusForbidden, "the server refuses the playbook of version %d: %s", n, bad)
	} else if msg, perr := p.variantPersonProblem(plan, owner); perr != nil {
		return none, refuse(perr.code, "%s", perr.msg)
	} else if msg != "" {
		return none, refuse(http.StatusForbidden, "the server refuses the playbook of version %d: %s", n, msg)
	} else if bad := whenLeftover(plan); bad != "" && !isTemplateVersion(v) {
		return none, refuse(http.StatusForbidden, "the server refuses the playbook of version %d: %s", n, bad)
	}
	digest, err := p.VersionDigest(v)
	if err != nil {
		return none, refuse(http.StatusInternalServerError, "storage error")
	}
	line := agreementLine(name, n, digest)

	prefix := p.settings().PropsPrefix
	press, recAt, listed, why := p.pressRecord(record, edge, prefix)
	if why != nil {
		return none, why
	}
	if strProp(press, "kind") != "confirm" || strProp(press, "answer") != "yes" {
		return none, refuse(http.StatusForbidden, "the record is not a confirmation answered yes")
	}
	cardID := strProp(press, "post")
	card, appErr := p.API.GetPost(cardID)
	if cardID == "" || appErr != nil || card == nil || card.UserId != edge || card.DeleteAt != 0 {
		return none, refuse(http.StatusForbidden, "the record names no card of the edge account")
	}
	meta := mapProp(card, prefix+"_card")
	requester := strProp(meta, "requester")
	if meta == nil || requester == "" || strProp(meta, "kind") != "confirm" {
		return none, refuse(http.StatusForbidden, "the pressed post is not a confirmation card of the edge")
	}
	if strProp(press, "author") != edge || strProp(press, "requester") != requester || strProp(press, "id") != strProp(meta, "id") {
		return none, refuse(http.StatusForbidden, "the record and the card do not agree on who drew and who asked for the card")
	}
	if strProp(press, "hash") != cardHash(card.Message) {
		return none, refuse(http.StatusForbidden, "the card's text is not what it was when it was pressed")
	}
	if block, _ := press["block"].([]any); len(block) != 1 || block[0] != line {
		return none, refuse(http.StatusForbidden, "the card does not name this playbook, this version and this digest (it names %v; this version is %s)", press["block"], line)
	}
	if p.botOwner(requester) == "" || !p.mayPublish(requester, owner) {
		return none, refuse(http.StatusForbidden, "the card was not asked for by a bot that may publish %s", name)
	}
	asker, appErr := p.API.GetUser(requester)
	if appErr != nil || asker == nil {
		return none, refuse(http.StatusServiceUnavailable, "the bot that asked for the card could not be read")
	}
	if !cardNamesPlaybook(card.Message, name, n, asker.Username) {
		return none, refuse(http.StatusForbidden, "the card's title does not name this playbook and this version (the edge's first line must be %q and the next %q)",
			"🗂 for @"+asker.Username, strings.TrimSpace(cardTitle(name, n)))
	}
	presserID := strProp(press, "user_id")
	presser, appErr := p.API.GetUser(presserID)
	if presserID == "" || appErr != nil || presser == nil || presser.IsBot || p.botOwner(presserID) != "" {
		return none, refuse(http.StatusForbidden, "the press was not made by a person")
	}
	approvers := p.approvers(v, owner)
	if !approvers[strings.ToLower(presser.Username)] {
		return none, refuse(http.StatusForbidden, "%s is not among the approvers of %s", presser.Username, name)
	}
	if ids, set, why := p.confirmerIDs(); why != nil {
		return none, why
	} else if set && !ids[presserID] {
		return none, refuse(http.StatusForbidden, "%s is not among the confirmers of this server (the plugin setting Confirmers): the Approvers line of a playbook does not widen it", presser.Username)
	}
	others, why := p.otherPresses(card, cardID, record, listed, prefix, edge)
	if why != nil {
		return none, why
	}
	for _, x := range others { // a "no" of an approver on this card that came first makes the card declined
		o := x.press
		who, e := p.API.GetUser(strProp(o, "user_id"))
		if strProp(o, "kind") == "confirm" && strProp(o, "id") == strProp(meta, "id") && strProp(o, "answer") == "no" &&
			e == nil && who != nil && approvers[strings.ToLower(who.Username)] && x.at <= recAt {
			return none, refuse(http.StatusForbidden, "an approver declined this card first")
		}
	}
	entries := make([]FileRef, len(v.Files))
	copy(entries, v.Files)
	return Agreement{Playbook: name, Version: n, Digest: digest, Entries: entries, TextSHA: v.TextSHA, AgreedBy: presserID,
		AgreedByName: presser.Username, AgreedAt: p.now().Unix(), Via: via, Record: record, Card: card.Id, Requester: requester}, nil
}

// otherPress is another press on the same card, whichever shape the edge wrote it in.
type otherPress struct {
	press map[string]any
	at    int64
	rec   string // the id of the record, as a record is named (a post, or `<card>:<n>`)
}

// otherPresses are the other presses on a card: posts of the edge in the card's thread, and entries of the card's own list
// (EDGE_PRESS_POSTS=off). `record` is the one being judged, `listed` its place in the card's list (0 for a post).
func (p *Plugin) otherPresses(card *model.Post, cardID, record string, listed int, prefix, edge string) ([]otherPress, *refusal) {
	thread, appErr := p.API.GetPostThread(cardID)
	if appErr != nil || thread == nil {
		return nil, refuse(http.StatusServiceUnavailable, "the card's thread could not be read")
	}
	var others []otherPress
	for _, x := range thread.Posts {
		if o := mapProp(x, prefix+"_press"); x.UserId == edge && x.DeleteAt == 0 && o != nil && x.Id != record && strProp(o, "post") == cardID {
			others = append(others, otherPress{o, x.CreateAt, x.Id})
		}
	}
	for i, e := range cardPresses(card, prefix) {
		if o, _ := e.(map[string]any); o != nil && (listed == 0 || i != listed-1) && strProp(o, "post") == cardID {
			others = append(others, otherPress{o, numProp(o, "at"), fmt.Sprintf("%s:%d", cardID, i+1)})
		}
	}
	return others, nil
}

// agreementView is what the page, `aipb playbook verify` and a shared `start` read: whether the playbook is agreed now, by whom,
// to what, and — after a new version ended an agreement — which steps the new version left as they were.
type agreementView struct {
	Playbook   string     `json:"playbook"`
	Latest     int        `json:"latest"`
	Digest     string     `json:"digest"` // of the latest version's stored copies
	Line       string     `json:"line"`   // the command block of the card that agrees to it
	Agreed     bool       `json:"agreed"`
	Agreement  *Agreement `json:"agreement,omitempty"`
	Ended      *Agreement `json:"ended,omitempty"`
	Carried    []string   `json:"carried,omitempty"`
	Changed    []string   `json:"changed,omitempty"`
	Approvers  []string   `json:"approvers"`
	Confirmers []string   `json:"confirmers,omitempty"` // the plugin setting: who may agree on this server, whatever a plan says
	Owner      string     `json:"owner"`                // the login of the person the name belongs to: whose bots may publish it
	EdgeSet    bool       `json:"edge_set"`
}

func (p *Plugin) agreement(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	vs, err := p.store.Versions(name)
	if err != nil {
		storeErr(w, err)
		return
	}
	if len(vs) == 0 {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	latest := vs[len(vs)-1]
	digest, err := p.VersionDigest(latest)
	if err != nil {
		storeErr(w, err)
		return
	}
	ags, err := p.store.Agreements(name)
	if err != nil {
		storeErr(w, err)
		return
	}
	out := agreementView{Playbook: name, Latest: latest.N, Digest: digest, Line: agreementLine(name, latest.N, digest), EdgeSet: p.edgeID() != ""}
	owner, _ := p.store.Owner(name)
	if u, appErr := p.API.GetUser(p.principal(owner)); appErr == nil && u != nil {
		out.Owner = u.Username
	}
	for a := range p.approvers(latest, owner) {
		out.Approvers = append(out.Approvers, a)
	}
	sortStrings(out.Approvers)
	out.Confirmers = p.confirmerLogins()
	for i := range ags {
		a := ags[i]
		switch {
		case a.EndedAt == 0 && a.Digest == digest:
			out.Agreed, out.Agreement = true, &a
		case a.EndedAt != 0:
			out.Ended = &a
		}
	}
	if !out.Agreed && out.Ended != nil && out.Ended.Version < latest.N {
		out.Carried, out.Changed = p.carried(vs, out.Ended.Version, latest.N)
	}
	writeJSON(w, http.StatusOK, out)
}
