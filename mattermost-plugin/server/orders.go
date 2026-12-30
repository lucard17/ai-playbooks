package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/mattermost/mattermost/server/public/model"
)

// The page orders a card, a person presses it (design.md, Decision 46). Cancelling a run and archiving a playbook are decisions (Decision 42): the
// page has no button that carries one out. A person may, from the page, ask the plugin's own bot to draw the card of the edge that carries it
// out, in the run's thread; the press on that card is the act, and it takes the same path as a press ordered from the terminal (`runCancel`,
// `archive`: the edge's record is checked on the server). The page changes no state until the press.

const (
	OrderCancel      = "cancel"       // the card that cancels a run
	OrderArchive     = "archive"      // the card that archives a playbook
	OrderRestore     = "restore"      // the card that brings an archived playbook back
	OrderCancelBatch = "cancel-batch" // the card that cancels several runs at once (D75); its target is the run ids, sorted, joined by commas

	OrderStandingAsk    = "standing-ask"    // the consent card of a standing agreement (D88), one open order per playbook
	OrderStandingRemind = "standing-remind" // the one reminder of an open consent card; its target is the card
)

// Order is a card the plugin ordered for a person's request and its press has not been read yet. An order is open while its card can still be
// pressed: not finished and not expired. One run (or playbook) has one open order per kind.
type Order struct {
	Card      string `json:"card"`
	Kind      string `json:"kind"`
	Target    string `json:"target"` // a run id, or a playbook name
	Why       string `json:"why,omitempty"`
	By        string `json:"by"` // the login of the person who asked
	At        int64  `json:"at"`
	ExpiresAt int64  `json:"expires_at"`
	DoneAt    int64  `json:"done_at,omitempty"`
}

// ErrOrderOpen is what AddOrder returns when the target has an open order of the kind already.
var ErrOrderOpen = errors.New("a card was ordered for this already")

// OrderStore is the part of Store that the ordered cards need.
type OrderStore interface {
	// AddOrder keeps an order in one step: ErrOrderOpen when the target has an open order of the kind at o.At (two requests at once keep one).
	AddOrder(o Order) error
	// OpenOrder is the open order of the kind for the target at `now`, or ErrNotFound.
	OpenOrder(kind, target string, now int64) (Order, error)
	// OpenOrders lists every open order at `now`, oldest first.
	OpenOrders(now int64) ([]Order, error)
	// OrdersOf lists the orders of the kind for the target, finished and lapsed ones too, oldest first.
	OrdersOf(kind, target string) ([]Order, error)
	// OrderOfCard is the order the card was drawn for (finished ones too), or ErrNotFound.
	OrderOfCard(card string) (Order, error)
	// FinishOrder marks the order of the card as carried out or refused for good: it is not open any more.
	FinishOrder(card string, at int64) error
}

func (o Order) open(now int64) bool { return o.DoneAt == 0 && o.ExpiresAt > now }

func (m *MemoryStore) AddOrder(o Order) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range m.orders {
		if x.Kind == o.Kind && x.Target == o.Target && x.open(o.At) {
			return ErrOrderOpen
		}
	}
	m.orders = append(m.orders, o)
	return nil
}

func (m *MemoryStore) OpenOrder(kind, target string, now int64) (Order, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range m.orders {
		if x.Kind == kind && x.Target == target && x.open(now) {
			return x, nil
		}
	}
	return Order{}, ErrNotFound
}

func (m *MemoryStore) OpenOrders(now int64) ([]Order, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Order
	for _, x := range m.orders {
		if x.open(now) {
			out = append(out, x)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At < out[j].At })
	return out, nil
}

func (m *MemoryStore) OrdersOf(kind, target string) ([]Order, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Order
	for _, x := range m.orders {
		if x.Kind == kind && x.Target == target {
			out = append(out, x)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].At < out[j].At || out[i].At == out[j].At && out[i].Card < out[j].Card
	})
	return out, nil
}

func (m *MemoryStore) OrderOfCard(card string) (Order, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range m.orders {
		if card != "" && x.Card == card {
			return x, nil
		}
	}
	return Order{}, ErrNotFound
}

func (m *MemoryStore) FinishOrder(card string, at int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.orders {
		if m.orders[i].Card == card && m.orders[i].DoneAt == 0 {
			m.orders[i].DoneAt = at
		}
	}
	return nil
}

const orderColumns = "card, kind, target, why, by, at, expires_at, done_at"

func scanOrder(row interface{ Scan(...any) error }) (Order, error) {
	var o Order
	err := row.Scan(&o.Card, &o.Kind, &o.Target, &o.Why, &o.By, &o.At, &o.ExpiresAt, &o.DoneAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	return o, err
}

func (s *SQLStore) AddOrder(o Order) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext($1))", "aipb_order:"+o.Kind+":"+o.Target); err != nil {
		return err
	}
	var one int
	if err := tx.QueryRow("SELECT 1 FROM aipb_order WHERE kind = $1 AND target = $2 AND done_at = 0 AND expires_at > $3", o.Kind, o.Target, o.At).Scan(&one); err == nil {
		return ErrOrderOpen
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if _, err := tx.Exec("INSERT INTO aipb_order ("+orderColumns+") VALUES ($1, $2, $3, $4, $5, $6, $7, $8)",
		o.Card, o.Kind, o.Target, o.Why, o.By, o.At, o.ExpiresAt, o.DoneAt); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLStore) OpenOrder(kind, target string, now int64) (Order, error) {
	return scanOrder(s.db.QueryRow("SELECT "+orderColumns+" FROM aipb_order WHERE kind = $1 AND target = $2 AND done_at = 0 AND expires_at > $3 ORDER BY at DESC LIMIT 1", kind, target, now))
}

func (s *SQLStore) OpenOrders(now int64) ([]Order, error) {
	rows, err := s.db.Query("SELECT "+orderColumns+" FROM aipb_order WHERE done_at = 0 AND expires_at > $1 ORDER BY at", now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Order{}
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *SQLStore) OrdersOf(kind, target string) ([]Order, error) {
	rows, err := s.db.Query("SELECT "+orderColumns+" FROM aipb_order WHERE kind = $1 AND target = $2 ORDER BY at, card", kind, target)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Order{}
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *SQLStore) OrderOfCard(card string) (Order, error) {
	return scanOrder(s.db.QueryRow("SELECT "+orderColumns+" FROM aipb_order WHERE card = $1", card))
}

func (s *SQLStore) FinishOrder(card string, at int64) error {
	_, err := s.db.Exec("UPDATE aipb_order SET done_at = $2 WHERE card = $1 AND done_at = 0", card, at)
	return err
}

// ── asking for a card ────────────────────────────────────────────────────────────────────────────────────────────

// ownBot says the account is the plugin's own bot: the one that orders these cards, and the one whose carrying of a pressed card the act routes accept
// (the plugin has checked who asked for the card; the press is checked as for any card).
func (p *Plugin) ownBot(uid string) bool {
	bot, err := p.botUserID()
	return err == nil && bot != "" && uid == bot
}

// strictBody reads one JSON object with no field the route does not know and nothing after it.
func strictBody(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return false
	}
	var rest json.RawMessage
	return dec.Decode(&rest) == io.EOF
}

// cleanWhy is the one-line reason of a cancel as every cancel route reads it: trimmed, 1 to maxCancelWhy characters, no control character.
func cleanWhy(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if n := utf8.RuneCountInString(s); n == 0 || n > maxCancelWhy || hasControl(s) || strings.ContainsAny(s, "\n\r\t") {
		return "", false
	}
	return s, true
}

// askedFor is the answer of a request that ordered a card: the page says where it is, and that nothing has changed until it is pressed.
func (p *Plugin) askedFor(w http.ResponseWriter, o Order) {
	writeJSON(w, http.StatusAccepted, map[string]any{"card": o.Card, "link": p.permalink(o.Card), "kind": o.Kind, "target": o.Target, "expires_at": o.ExpiresAt,
		"message": "A card was sent to the approvers in the thread; nothing changes until one of them presses it."})
}

func (p *Plugin) permalink(post string) string {
	if base := p.siteURL(); base != "" && post != "" {
		return fitLink(base + "/_redirect/pl/" + post)
	}
	return ""
}

// addressees are the logins a card is addressed to: the approvers the server's Confirmers allow, and the person who asked (she is allowed to press it:
// the caller has checked that).
func (p *Plugin) addressees(v Version, owner, asker string) ([]string, *refusal) {
	to, bad := p.goAddressees(v, owner)
	if bad != nil {
		return nil, bad
	}
	for _, l := range to {
		if strings.EqualFold(l, asker) {
			return to, nil
		}
	}
	to = append(to, asker)
	sortStrings(to)
	return to, nil
}

type cancelAsk struct {
	Why string `json:"why"`
}

// runCancelAsk orders the card that cancels a run, for a person who may press it: an approver of the playbook, the person it belongs to, or the person
// who asked for the run. The plugin's own bot draws the card in the run's thread; the cancelling itself happens on the press.
func (p *Plugin) runCancelAsk(w http.ResponseWriter, r *http.Request) {
	uid, id := userID(r), r.PathValue("run")
	if !validRunID(id) {
		fail(w, http.StatusBadRequest, "bad run id")
		return
	}
	var req cancelAsk
	if !strictBody(w, r, &req) {
		fail(w, http.StatusBadRequest, "asking for the card that cancels a run names only the reason, one line")
		return
	}
	why, ok := cleanWhy(req.Why)
	if !ok {
		fail(w, http.StatusBadRequest, fmt.Sprintf("the reason is a line of 1 to %d characters", maxCancelWhy))
		return
	}
	if p.API == nil || !p.knownAccount(uid) {
		fail(w, http.StatusForbidden, "unknown account")
		return
	}
	run, err := p.store.Run(id)
	if err != nil {
		storeErr(w, err)
		return
	}
	if run.Authority != AuthorityPlugin {
		fail(w, http.StatusConflict, "this run is kept by the tool on the machine that made it: stop it there (aipb playbook stop); the plugin only mirrors it")
		return
	}
	if runOver(run.Phase) {
		fail(w, http.StatusConflict, "this run is over already ("+run.Phase+"): nothing is left to cancel")
		return
	}
	owner, err := p.store.Owner(run.Playbook)
	if err != nil {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	v, err := p.store.Version(run.Playbook, run.Version)
	if err != nil {
		storeErr(w, err)
		return
	}
	u, appErr := p.API.GetUser(uid)
	if appErr != nil || u == nil || u.IsBot || p.botOwner(uid) != "" {
		fail(w, http.StatusForbidden, "a card to cancel a run is asked for by a person")
		return
	}
	login := u.Username
	if !mayOrderCancel(login, run, p.approvers(v, owner), p.ownerLogin(owner)) {
		fail(w, http.StatusForbidden, login+" is neither among the approvers of "+run.Playbook+", nor the person it belongs to, nor the person who asked for this run: a card from this account would be refused when pressed")
		return
	}
	if bad := p.confirmed(uid, login); bad != nil {
		bad.write(w)
		return
	}
	if run.Channel == "" || run.Thread == "" {
		fail(w, http.StatusConflict, "this run has no thread to draw the card in")
		return
	}
	now := p.now().Unix()
	if o, err := p.store.OpenOrder(OrderCancel, id, now); err == nil {
		setHeader(w, "Retry-After", fmt.Sprint(o.ExpiresAt-now))
		writeJSON(w, http.StatusConflict, map[string]any{"error": "a card to cancel this run was asked for already: press it, or wait for it to lapse", "card": o.Card, "link": p.permalink(o.Card)})
		return
	}
	to, bad := p.addressees(v, owner, login)
	if bad != nil {
		fail(w, bad.code, bad.msg)
		return
	}
	team := ""
	if ch, appErr := p.API.GetChannel(run.Channel); appErr == nil && ch != nil {
		team = ch.TeamId
	}
	life := p.cardTTL()
	card, err := p.orderer().Order(CardOrder{Channel: run.Channel, Root: run.Thread, TeamID: team, ID: newConfirmID(),
		Spec: cancelSpecLang(p.lang(), run, login, why, p.runLink(run.ID)), To: to, Mention: to, TTL: life})
	if err != nil {
		fail(w, http.StatusBadGateway, "the card could not be drawn: "+err.Error())
		return
	}
	o := Order{Card: card, Kind: OrderCancel, Target: id, Why: why, By: login, At: now, ExpiresAt: now + int64(life)}
	p.keepOrder(w, o)
}

// mayOrderCancel is the rule of who may ask for the card that cancels a run (D46): an approver of the playbook, the person it belongs to, or the person
// who asked for the run by a button.
func mayOrderCancel(login string, run Run, approvers map[string]bool, person string) bool {
	return approvers[strings.ToLower(login)] || (person != "" && strings.EqualFold(login, person)) ||
		(run.Trigger == "button" && run.RequestedBy != "" && strings.EqualFold(login, run.RequestedBy))
}

// cancelRule answers, for the viewer, whether the page may offer "Request cancel" on a run (D74): the run is the plugin's, is not over, has a thread to
// draw the card in, and the viewer is a person (not a bot) among the confirmers who may order it by the rule of runCancelAsk. The server still refuses
// an ask it should not take; this only keeps the button from a person who would be refused.
func (p *Plugin) cancelRule(uid string) func(Run) bool {
	var login string
	ok := false
	if p.API != nil {
		if u, appErr := p.API.GetUser(uid); appErr == nil && u != nil && !u.IsBot && p.botOwner(uid) == "" && p.confirmed(uid, u.Username) == nil {
			login, ok = u.Username, true
		}
	}
	people := p.newCancelPeople()
	return func(run Run) bool {
		if !ok || run.Authority != AuthorityPlugin || runOver(run.Phase) || run.Channel == "" || run.Thread == "" {
			return false
		}
		return people.may(login, run)
	}
}

// cancelPeople answers, for a login, whether the rule of runCancelAsk lets it order or press the card that cancels a run; the people of a playbook's
// version are read once.
type cancelPeople struct {
	p     *Plugin
	cache map[string]cancelWho
}

type cancelWho struct {
	approvers map[string]bool
	person    string
	known     bool
}

func (p *Plugin) newCancelPeople() *cancelPeople {
	return &cancelPeople{p: p, cache: map[string]cancelWho{}}
}

func (c *cancelPeople) of(run Run) cancelWho {
	key := run.Playbook + "@" + fmt.Sprint(run.Version)
	w, seen := c.cache[key]
	if !seen {
		owner, err := c.p.store.Owner(run.Playbook)
		v, verr := c.p.store.Version(run.Playbook, run.Version)
		if err == nil && verr == nil {
			w = cancelWho{c.p.approvers(v, owner), c.p.ownerLogin(owner), true}
		}
		c.cache[key] = w
	}
	return w
}

func (c *cancelPeople) may(login string, run Run) bool {
	w := c.of(run)
	return w.known && mayOrderCancel(login, run, w.approvers, w.person)
}

// keepOrder stores an order whose card is drawn and answers the request; an order that lost to another request at once has its card closed.
func (p *Plugin) keepOrder(w http.ResponseWriter, o Order) {
	switch err := p.store.AddOrder(o); {
	case err == nil:
		p.askedFor(w, o)
	case errors.Is(err, ErrOrderOpen):
		_ = p.orderer().Close(o.Card)
		fail(w, http.StatusConflict, "a card for this was asked for at the same moment: press that one")
	default:
		_ = p.orderer().Close(o.Card)
		fail(w, http.StatusInternalServerError, "storage error")
	}
}

func cancelSpec(run Run, login, why, link string) map[string]any {
	return cancelSpecLang("en", run, login, why, link)
}

func cancelSpecLang(lang string, run Run, login, why, link string) map[string]any {
	text := trIn(lang, "order.cancel_why", login, run.ID, run.Playbook, why)
	return map[string]any{
		"do":  cancelDoLang(lang, run.ID),
		"why": whyWithLink(text, link, trIn(lang, "card.the_run")),
		"steps": []string{trIn(lang, "order.cancel_step1"),
			trIn(lang, "order.cancel_step2")},
		"keeps":    trIn(lang, "order.cancel_keeps"),
		"rollback": trIn(lang, "order.cancel_rollback"),
		"commands": []string{cancelLine(run.ID, why)},
	}
}

type archiveAsk struct {
	State string `json:"state"` // "on" asks to archive, "off" to bring the playbook back
}

// archiveAsk orders the card that archives a playbook (or brings it back) for a person who may press it: an approver, or the person the name belongs to.
// Archiving hides the playbook from the list and keeps its history; there is no deletion.
func (p *Plugin) archiveAsk(w http.ResponseWriter, r *http.Request) {
	uid, name := userID(r), r.PathValue("name")
	if !nameRe.MatchString(name) {
		fail(w, http.StatusBadRequest, "bad playbook name")
		return
	}
	var req archiveAsk
	if !strictBody(w, r, &req) || (req.State != "on" && req.State != "off") {
		fail(w, http.StatusBadRequest, "asking for the card that archives names `on` or `off`")
		return
	}
	if p.API == nil || !p.knownAccount(uid) {
		fail(w, http.StatusForbidden, "unknown account")
		return
	}
	owner, err := p.store.Owner(name)
	if err != nil {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	vs, err := p.store.Versions(name)
	if err != nil || len(vs) == 0 {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	latest := vs[len(vs)-1]
	u, appErr := p.API.GetUser(uid)
	if appErr != nil || u == nil || u.IsBot || p.botOwner(uid) != "" {
		fail(w, http.StatusForbidden, "a card to archive a playbook is asked for by a person")
		return
	}
	login, person := u.Username, p.ownerLogin(owner)
	if !p.approvers(latest, owner)[strings.ToLower(login)] && !(person != "" && strings.EqualFold(login, person)) {
		fail(w, http.StatusForbidden, login+" is not among the approvers of "+name+", nor is the person it belongs to: a card from this account would be refused when pressed")
		return
	}
	if bad := p.confirmed(uid, login); bad != nil {
		bad.write(w)
		return
	}
	meta, err := p.store.PlaybookMeta(name)
	if err != nil {
		storeErr(w, err)
		return
	}
	if archived := meta.ArchivedAt != 0; archived == (req.State == "on") {
		fail(w, http.StatusConflict, name+" is "+map[bool]string{true: "archived", false: "not archived"}[archived]+" already")
		return
	}
	kind := map[string]string{"on": OrderArchive, "off": OrderRestore}[req.State]
	now := p.now().Unix()
	if o, err := p.store.OpenOrder(kind, name, now); err == nil {
		setHeader(w, "Retry-After", fmt.Sprint(o.ExpiresAt-now))
		writeJSON(w, http.StatusConflict, map[string]any{"error": "a card for this was asked for already: press it, or wait for it to lapse", "card": o.Card, "link": p.permalink(o.Card)})
		return
	}
	digest, err := p.VersionDigest(latest)
	if err != nil {
		storeErr(w, err)
		return
	}
	to, bad := p.addressees(latest, owner, login)
	if bad != nil {
		fail(w, bad.code, bad.msg)
		return
	}
	ch, bad := p.runChannel()
	if bad != nil {
		fail(w, bad.code, bad.msg)
		return
	}
	bot, err := p.botUserID()
	if err != nil {
		fail(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	what := "on"
	if req.State == "off" {
		what = "off"
	}
	head, appErr := p.API.CreatePost(&model.Post{UserId: bot, ChannelId: ch.Id, Message: withLink(p.tr("order.archive_ask_post", login,
		p.tr("order.archive_what_"+what), name), p.playbookLink(name))})
	if appErr != nil || head == nil {
		fail(w, http.StatusServiceUnavailable, "the chat server did not take the post of the card")
		return
	}
	life := p.cardTTL()
	card, err := p.orderer().Order(CardOrder{Channel: ch.Id, Root: head.Id, TeamID: ch.TeamId, ID: newConfirmID(),
		Spec: archiveSpecLang(p.lang(), name, req.State, login, archiveLine(name, req.State, digest), p.playbookLink(name)), To: to, Mention: to, TTL: life})
	if err != nil {
		_ = p.API.DeletePost(head.Id)
		fail(w, http.StatusBadGateway, "the card could not be drawn: "+err.Error())
		return
	}
	p.keepOrder(w, Order{Card: card, Kind: kind, Target: name, By: login, At: now, ExpiresAt: now + int64(life)})
}

func archiveSpec(name, state, login, line, link string) map[string]any {
	return archiveSpecLang("en", name, state, login, line, link)
}

func archiveSpecLang(lang, name, state, login, line, link string) map[string]any {
	side := "on"
	if state == "off" {
		side = "off"
	}
	keeps := trIn(lang, "order.archive_keeps_"+side)
	rollback := trIn(lang, "order.archive_rb_"+side)
	return map[string]any{
		"do":  archiveDoLang(lang, name, state),
		"why": whyWithLink(trIn(lang, "order.archive_why", login, trIn(lang, "order.archive_what_"+side), name), link, trIn(lang, "card.the_playbook")),
		"steps": []string{trIn(lang, "order.archive_step1"),
			trIn(lang, "order.archive_step2")},
		"keeps":    keeps,
		"rollback": rollback,
		"commands": []string{line},
	}
}

// ── the press ────────────────────────────────────────────────────────────────────────────────────────────────────

// orderPress reads a press on a card the plugin ordered for a person's request. It says whether the post is such a card. A ✅ press takes the path of
// the act itself, as a terminal's bot would carry it (the same route, the same checks of the edge's record); the plugin's own bot carries it. A ❌ press
// changes nothing and ends the order (the edge takes no ✅ after it from this card): a new card may be asked for.
func (p *Plugin) orderPress(card, record string) bool {
	o, err := p.store.OrderOfCard(card)
	if err != nil || o.Kind == OrderStandingAsk || o.Kind == OrderStandingRemind {
		return false // a standing card is read by permissionCardPress; the order rows are only the state of D88
	}
	if p.edgeID() == "" || o.DoneAt != 0 {
		return true
	}
	world := func(c *pressCtx) *pressShape { return &pressShape{routed: true} }
	act := func(c *pressCtx, r pressResult) bool { return p.orderAct(o, card, record, r.answer) }
	return p.readPress(pressReader{card: card, record: record, answers: true, claim: claimEarly, world: world, act: act})
}

// orderAct is what a press on an order's card does once it is claimed. It says whether its write was done: when it was not, the press
// is read again.
func (p *Plugin) orderAct(o Order, card, record, answer string) bool {
	done := true // the press is handled once its order is written as done; a failed write leaves it to be read again
	finish := func() {
		if err := p.store.FinishOrder(card, p.now().Unix()); err != nil {
			p.logf("order %s: not finished: %v", card, err)
			p.pressSaid.release(record)
		}
	}
	if answer == "no" { // a card is decided by the first valid press: after a ❌ no ✅ is taken from this card, so a new one must be asked for
		finish()
		p.sayOn(card, p.tr("order.declined"))
		return true
	}
	bot, err := p.botUserID()
	if err != nil {
		return true
	}
	var path string
	var body map[string]any
	switch o.Kind {
	case OrderCancel:
		path, body = "/api/v1/runs/"+o.Target+"/cancel", map[string]any{"record": record, "why": o.Why}
	case OrderCancelBatch:
		path, body = "/api/v1/runs/cancel-batch", map[string]any{"record": record, "why": o.Why, "runs": strings.Split(o.Target, ",")}
	case OrderArchive, OrderRestore:
		path, body = "/api/v1/playbooks/"+o.Target+"/archive", map[string]any{"record": record, "state": map[string]string{OrderArchive: "on", OrderRestore: "off"}[o.Kind]}
	default:
		return true
	}
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
	req.Header.Set("Mattermost-User-Id", bot)
	rec := httptest.NewRecorder()
	p.serve(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	switch {
	case rec.Code == http.StatusOK:
		finish()
		p.sayOn(card, p.orderDone(o, out))
	case rec.Code == http.StatusConflict: // over already, in the state asked for already, or the card gave its act: nothing is left to do
		finish()
		p.sayOn(card, p.tr("order.nothing_changed", p.orderWhy(out)))
	case rec.Code >= http.StatusInternalServerError: // the act was not done (a store that failed): the press is read again
		p.sayOn(card, p.tr("press.not_taken", p.orderWhy(out)))
		done = false
	default: // refused: the card stays open for a press that is valid
		p.sayOn(card, p.tr("press.not_taken", p.orderWhy(out)))
	}
	return done
}

func (p *Plugin) orderWhy(out map[string]any) string {
	for _, k := range []string{"error", "reason", "message"} {
		if s, ok := out[k].(string); ok && s != "" {
			return s
		}
	}
	return p.tr("order.why_default")
}

func (p *Plugin) orderDone(o Order, out map[string]any) string {
	by, _ := out["by"].(string)
	switch o.Kind {
	case OrderCancel:
		return p.tr("order.done_cancel", o.Target, by)
	case OrderCancelBatch:
		return p.batchDone(out, by)
	case OrderArchive:
		return p.tr("order.done_archive", o.Target, by)
	}
	return p.tr("order.done_restore", o.Target, by)
}

// openCard is the card of the open order of the kind for the target, "" when there is none.
func (p *Plugin) openCard(kind, target string) string {
	if o, err := p.store.OpenOrder(kind, target, p.now().Unix()); err == nil {
		return o.Card
	}
	return ""
}
