package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

// Standing permission (D63, D65): the plugin orders the cards of the standing agreement of a playbook in the playbook's thread — a
// confirmation card (no term), an ask card that lets the person choose how long the agreement stands, or the ask card that withdraws
// it with two words on its buttons (keep / withdraw now). The press on the card is read from the edge's record, checked on the
// server and carried out by the plugin itself: the standing agreement row, the withdraw card that follows, and the note in the thread.

const (
	maxConfirmDo       = 160
	maxConfirmWhy      = 300
	maxConfirmKeeps    = 300
	maxConfirmRollback = 300
)

func newAskQ() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return "ask-" + hex.EncodeToString(b)
}

func standingSteps(lang string, noGo bool) []string {
	s := []string{
		trIn(lang, "standing.step1"),
		trIn(lang, "standing.step2"),
		trIn(lang, "standing.step3"),
	}
	if noGo {
		s[1] = trIn(lang, "standing.step2_nogo")
	}
	return s
}

// standingNoGo says whether the runs a role asks under the agreement begin with no go card: the go the request path gives them. That path
// assembles a run from the concept (`valuesPlan`), not from the text uploaded with the version, and no value may stand in a header, so the
// plan read here is the concept with its placeholders in place; the go is the block's `go: none`, else that plan's `Go:` header.
func standingNoGo(vi *verInfo) (bool, error) {
	spliced, _, _ := splice(vi.concept, vi.includeAt, -1)
	plan, errs := ParsePlan(spliced)
	if plan == nil {
		return false, fmt.Errorf("the concept does not parse with its placeholders in place: %s", strings.Join(errs, "; "))
	}
	return effectiveGo("autorun", plan, vi, nil) == "none", nil
}

// limitSentence is the limit of the block as a sentence of the card: " Limit: up to 4 runs in 7 days." or " No limit.".
func (p *Plugin) limitSentence(lang string, b *Autorun) string {
	if b.Limit <= 0 || b.LimitSecs <= 0 {
		return trIn(lang, "standing.limit_none")
	}
	return trIn(lang, "standing.limit", limitWords(lang, b))
}

// limitWords is the limit of the autorun block as a sentence: "up to 4 runs in 7 days", "no limit".
func limitWords(lang string, b *Autorun) string {
	secs := int64(b.LimitSecs)
	var n int64
	var en, ru [3]string // the words for one, for two to four and for five and more (English: one and many)
	switch {
	case secs%86400 == 0:
		n, en, ru = secs/86400, [3]string{"day", "days", "days"}, [3]string{"день", "дня", "дней"}
	case secs%3600 == 0:
		n, en, ru = secs/3600, [3]string{"hour", "hours", "hours"}, [3]string{"час", "часа", "часов"}
	case secs%60 == 0:
		n, en, ru = secs/60, [3]string{"minute", "minutes", "minutes"}, [3]string{"минута", "минуты", "минут"}
	default:
		n, en, ru = secs, [3]string{"second", "seconds", "seconds"}, [3]string{"секунда", "секунды", "секунд"}
	}
	if normalizeLang(lang) != "ru" {
		runs, per := "runs", en[1]
		if b.Limit == 1 {
			runs = "run"
		}
		if n == 1 {
			per = en[0]
		}
		return fmt.Sprintf("up to %d %s in %d %s", b.Limit, runs, n, per)
	}
	form := 2
	switch {
	case n%100 >= 11 && n%100 <= 14:
	case n%10 == 1:
		form = 0
	case n%10 >= 2 && n%10 <= 4:
		form = 1
	}
	return fmt.Sprintf("не больше %d run за %d %s", b.Limit, n, ru[form])
}

// standingGives is the short human text of what the agreement gives, for the ask card.
func (p *Plugin) standingGives(vi *verInfo) string {
	by := strings.Join(vi.block.By, ", ")
	text := p.tr("standing.roles", by)
	text += p.limitSentence(p.lang(), vi.block)
	if noGo, _ := standingNoGo(vi); noGo { // a concept that cannot be read has no card (orderStandingCard)
		text += p.tr("standing.gives_nogo")
	} else {
		text += p.tr("standing.gives_go")
	}
	text += p.tr("standing.gives_tail")
	return text
}

// standingConfirmSpec is the confirmation card's description (ai-most's confirm_spec), as the terminal tool used to build it.
func (p *Plugin) standingConfirmSpec(name, state string, vi *verInfo, digest string) (map[string]any, string) {
	lang := p.lang()
	noGo := false
	if vi.block != nil {
		var err error
		if noGo, err = standingNoGo(vi); err != nil {
			return nil, err.Error()
		}
	}
	link := p.playbookLink(name)
	page := link
	if page == "" {
		page = p.tr("standing.plugin_page")
	}
	by := strings.Join(vi.block.By, ", ")
	why := []string{p.tr("card.read_concept", page), p.tr("standing.roles", by)}
	why = append(why, strings.TrimSpace(p.limitSentence(lang, vi.block)))
	if vi.start != nil && len(vi.start.On) > 0 {
		why = append(why, p.tr("standing.starts",
			strings.Join(vi.start.On, "; "), vi.start.ForLabel, vi.start.WithinLabel, vi.start.RepeatLabel))
	}
	keeps := p.tr("standing.keeps")
	if noGo && len(vi.block.By) > 1 {
		keeps = p.tr("standing.keeps_nogo_many", by)
	} else if noGo {
		keeps = p.tr("standing.keeps_nogo", by)
	}
	rollback := p.tr("standing.rollback", name)
	do := standingDoLang(lang, name, state)
	steps := standingSteps(lang, noGo)
	if vi.plan != nil && vi.plan.Mode == "draft" {
		steps = append(steps, draftCardLines(lang, vi.plan)...)
	}
	spec := map[string]any{
		"do":       do,
		"why":      clipRunes(strings.Join(why, " "), maxConfirmWhy),
		"steps":    steps,
		"keeps":    clipRunes(keeps, maxConfirmKeeps),
		"rollback": clipRunes(rollback, maxConfirmRollback),
		"commands": []string{standingLine(name, state, digest)},
	}
	if len([]rune(do)) > maxConfirmDo || link != "" && !strings.Contains(spec["why"].(string), link) {
		return nil, "the card of " + name + " does not fit ai-most's limits (the name or the page link is too long)"
	}
	return spec, ""
}

func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// standingAskSpec is the ask card's description (ai-most's questions spec): one part that asks how long the agreement stands, with the
// term ladder as its options and the full term recommended.
func (p *Plugin) standingAskSpec(name, digest string, vi *verInfo, to []string, opts []TermOption) map[string]any {
	lang := p.lang()
	ctx := standingLine(name, "on", digest) + "\n" + p.tr("standing.ask_question", name)
	if page := p.playbookLink(name); page != "" {
		ctx += " " + p.tr("card.read_concept", page)
	}
	labels, explain := make([]string, len(opts)), make([]string, len(opts))
	for i, o := range opts {
		m := trIn(lang, "term.meaning_ends", o.Label)
		if i == len(opts)-1 {
			m = trIn(lang, "term.meaning_whole")
		}
		labels[i], explain[i] = o.Label, m
	}
	askText := p.standingGives(vi)
	if vi != nil && vi.plan != nil && vi.plan.Mode == "draft" {
		askText += " " + strings.Join(draftCardLines(lang, vi.plan), " ")
	}
	part := map[string]any{
		"title":   clipRunes(p.tr("standing.ask_title", name), 300),
		"text":    askText,
		"options": labels,
		"explain": explain,
		"rec":     len(opts),
	}
	return map[string]any{"context": ctx, "parts": []any{part}, "to": to, "mention": to}
}

// standingWithdrawSpec is the ask card that withdraws the standing agreement (D65): two words on its buttons, keep the agreement
// (recommended) or withdraw it now, with what is given now in its text.
func (p *Plugin) standingWithdrawSpec(name, digest string, cur *Standing, to []string) map[string]any {
	ctx := standingLine(name, "off", digest) + "\n" + p.tr("standing.withdraw_question", name)
	var text string
	if cur != nil {
		text = p.tr("standing.withdraw_given", name, cur.GivenBy, time.Unix(cur.GivenAt, 0).UTC().Format("2006-01-02 15:04 UTC"))
		if cur.TermSecs > 0 {
			until := cur.Until
			if until == 0 {
				until = cur.GivenAt + cur.TermSecs
			}
			text += p.tr("term.until", TermText(cur.TermSecs), time.Unix(until, 0).UTC().Format("2006-01-02 15:04 UTC"))
		}
		text += ". "
	}
	text += p.tr("standing.withdraw_effects")
	if page := p.playbookLink(name); page != "" {
		text += " " + p.tr("card.read_concept", page)
	}
	part := map[string]any{
		"title":   clipRunes(p.tr("standing.withdraw_question", name), 300),
		"text":    text,
		"options": []string{p.tr("standing.withdraw_keep"), p.tr("standing.withdraw_now")},
		"explain": []string{p.tr("standing.withdraw_explain_keep"), p.tr("standing.withdraw_explain_now")},
		"rec":     1,
	}
	return map[string]any{"context": ctx, "parts": []any{part}, "to": to, "mention": to}
}

func standingWithdrawMatches(spec map[string]any, name, digest string) bool {
	return standingWithdrawMatchesIn("en", spec, name, digest) || standingWithdrawMatchesIn("ru", spec, name, digest)
}

func standingWithdrawMatchesIn(lang string, spec map[string]any, name, digest string) bool {
	if spec == nil || !inContext(spec, standingLine(name, "off", digest)) {
		return false
	}
	parts, _ := spec["parts"].([]any)
	if len(parts) != 1 {
		return false
	}
	part, _ := parts[0].(map[string]any)
	if part == nil {
		return false
	}
	labels := anyStrings(part["options"])
	if len(labels) != 2 || labels[0] != trIn(lang, "standing.withdraw_keep") || labels[1] != trIn(lang, "standing.withdraw_now") {
		return false
	}
	es := anyStrings(part["explain"])
	if len(es) != 2 || !chatTextIs(lang, "standing.withdraw_explain_keep", es[0]) ||
		!chatTextIs(lang, "standing.withdraw_explain_now", es[1]) {
		return false
	}
	return numProp(part, "rec") == 1
}

// orderStandingCard asks the edge for a card of the playbook's standing agreement: a confirm card (on without a term or without
// a ladder), the ask card of the term ladder (on with a term whose ladder has at least two steps), or the ask card that withdraws
// it (off). `ttl` 0 takes the agreement card's life.
func (p *Plugin) orderStandingCard(name, state, digest string, vi *verInfo, latest Version, owner, thread, channel string, ttl int) (string, *refusal) {
	var to []string
	var bad *refusal
	if state == "off" && len(p.confirmerLogins()) > 0 { // any confirmer withdraws (D77); the giving card goes to the approvers who confirm
		to, bad = p.confirmerAddressees("the standing agreement of " + name)
	} else {
		to, bad = p.goAddressees(latest, owner)
	}
	if bad != nil {
		return "", bad
	}
	if len(to) == 0 {
		return "", refuse(http.StatusConflict, "nobody can press the card of %s: the approvers are not among the confirmers of this server", name)
	}
	team := ""
	if ch, appErr := p.API.GetChannel(channel); appErr == nil && ch != nil {
		team = ch.TeamId
	}
	order := CardOrder{Channel: channel, Root: thread, TeamID: team, ID: newConfirmID(), To: to, Mention: to, TTL: ttl, Agreement: true}
	if state == "on" && vi.block != nil {
		if _, err := standingNoGo(vi); err != nil { // the card says whether a go card is kept: with the concept unread it cannot say it
			return "", refuse(http.StatusConflict, "%s", err.Error())
		}
	}
	if state == "on" && vi.block != nil && vi.block.TermSecs > 0 {
		if opts := StandingTermOptions(vi.block.TermSecs, vi.block.TermLabel); len(opts) >= 2 {
			order.Kind, order.Q = "ask", newAskQ()
			order.Spec = p.standingAskSpec(name, digest, vi, to, opts)
		}
	}
	if state == "off" {
		var cur *Standing
		if st, err := p.store.Standings(name); err == nil {
			cur = standingCurrent(st, digest, p.now().Unix())
		}
		order.Kind, order.Q = "ask", newAskQ()
		order.Spec = p.standingWithdrawSpec(name, digest, cur, to)
	}
	if order.Spec == nil {
		spec, why := p.standingConfirmSpec(name, state, vi, digest)
		if why != "" {
			return "", refuse(http.StatusConflict, "%s", why)
		}
		order.Spec = spec
	}
	card, err := p.orderer().Order(order)
	if err != nil {
		return "", refuse(http.StatusBadGateway, "the card could not be drawn: %s", err.Error())
	}
	return card, nil
}

type standingCardRequest struct {
	State  string `json:"state"` // "on" or "off"
	Thread string `json:"thread"`
}

// standingCard orders the card of the standing agreement of the latest version of a playbook in the playbook's thread, for a bot
// that may publish it. Nothing changes until a person presses the card.
func (p *Plugin) standingCard(w http.ResponseWriter, r *http.Request) {
	uid, name := userID(r), r.PathValue("name")
	if !nameRe.MatchString(name) {
		fail(w, http.StatusBadRequest, "bad playbook name")
		return
	}
	var req standingCardRequest
	if err := decodeBody(w, r, &req); err != nil || (req.State != "on" && req.State != "off") || strings.TrimSpace(req.Thread) == "" {
		fail(w, http.StatusBadRequest, "a standing card names `on` or `off` and the post of the thread it goes into")
		return
	}
	if p.API == nil || p.botOwner(uid) == "" {
		fail(w, http.StatusForbidden, "a standing agreement comes only from a bot, through aimost api; the page has no button that decides")
		return
	}
	owner, err := p.store.Owner(name)
	if err != nil {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	if !p.mayPublish(uid, owner) {
		fail(w, http.StatusForbidden, notYours(name))
		return
	}
	unlock := p.lockStanding(name)
	defer unlock()
	vs, err := p.store.Versions(name)
	if err != nil || len(vs) == 0 {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	latest := vs[len(vs)-1]
	vi, err := p.verInfo(latest)
	if err != nil {
		storeErr(w, err)
		return
	}
	if vi.hasStart && !vi.hasBlock {
		fail(w, http.StatusConflict, "start: needs an autorun: block — a run starts on its own only under a standing agreement")
		return
	}
	if vi.hasStart && vi.start == nil {
		fail(w, http.StatusConflict, "the concept's start: block cannot be read here: "+strings.Join(vi.startErrs, "; "))
		return
	}
	if !vi.hasBlock || vi.block == nil {
		fail(w, http.StatusConflict, "the latest version of "+name+" has no readable autorun block: there is nothing to give a standing agreement to")
		return
	}
	now := p.now().Unix()
	st, err := p.store.Standings(name)
	if err != nil {
		storeErr(w, err)
		return
	}
	cur := standingCurrent(st, vi.conceptDigest, now)
	if req.State == "on" && cur != nil {
		fail(w, http.StatusConflict, "this concept is agreed to run on its own already")
		return
	}
	if req.State == "off" && cur == nil {
		fail(w, http.StatusConflict, "no standing agreement to withdraw")
		return
	}
	root, channel, _, bad := p.runThread(req.Thread)
	if bad != nil {
		fail(w, bad.code, bad.msg)
		return
	}
	ttl := 0 // the agreement card's life (the setting's)
	if req.State == "off" {
		ttl = withdrawTTL(cur.Until, now) // what is left of the term, none more than a week (as the waits list reads it)
	}
	if req.State == "on" {
		if existing := p.openStandingAsk(name, vi.conceptDigest, now); existing != nil {
			p.finishStandingAsks(name, existing.Card, now)
			to, _ := p.goAddressees(latest, owner)
			if err := p.keepStandingAsk(*existing, latest.N, to, vi.block.By); err != nil && !errors.Is(err, ErrOrderOpen) {
				p.logf("%s: the standing card order was not kept: %v", name, err)
			}
			p.writeStandingCard(w, http.StatusOK, name, req.State, existing.Card, vi, true)
			return
		}
		p.closeOpenOnCards(name, vi.conceptDigest, now)
	}
	card, bad := p.orderStandingCard(name, req.State, vi.conceptDigest, vi, latest, owner, root, channel, ttl)
	if bad != nil {
		fail(w, bad.code, bad.msg)
		return
	}
	row := StandingCard{Card: card, Playbook: name, Digest: vi.conceptDigest, State: req.State, Thread: root, Channel: channel, At: now}
	if req.State == "on" {
		to, _ := p.goAddressees(latest, owner)
		if err := p.keepStandingAsk(row, latest.N, to, vi.block.By); err != nil {
			_ = p.orderer().Close(card)
			if errors.Is(err, ErrOrderOpen) { // another node (or a request before the lock) holds the one open card
				if ex := p.openStandingAsk(name, vi.conceptDigest, now); ex != nil {
					p.writeStandingCard(w, http.StatusOK, name, req.State, ex.Card, vi, true)
					return
				}
				fail(w, http.StatusConflict, "a card for this playbook was ordered at the same moment: try again")
				return
			}
			p.logf("%s: the standing card order was not kept: %v", name, err)
			fail(w, http.StatusInternalServerError, "storage error")
			return
		}
	}
	if err := p.store.AddStandingCard(row); err != nil {
		_ = p.orderer().Close(card)
		if req.State == "on" {
			_ = p.store.FinishOrder(card, now)
		}
		storeErr(w, err)
		return
	}
	if req.State == "off" { // the card that withdraws the agreement now is the one the agreement keeps
		if err := p.store.SetStandingWithdrawCard(cur.ID, card); err != nil {
			p.logf("%s: the withdraw card was not kept: %v", name, err)
		}
	}
	p.writeStandingCard(w, http.StatusCreated, name, req.State, card, vi, false)
}

// writeStandingCard answers the card route: the card and its fields, and whether it was ordered now or was open already (D88).
func (p *Plugin) writeStandingCard(w http.ResponseWriter, code int, name, state, card string, vi *verInfo, existing bool) {
	termSecs, term := int64(0), ""
	if vi != nil && vi.block != nil {
		termSecs, term = vi.block.TermSecs, vi.block.TermLabel
	}
	writeJSON(w, code, map[string]any{"playbook": name, "state": state, "card": card, "link": p.permalink(card),
		"digest": vi.conceptDigest, "term_secs": termSecs, "term": term, "existing": existing})
}

// sayInThread posts into a thread as the plugin's bot.
func (p *Plugin) sayInThread(channel, root, msg string) {
	bot, err := p.botUserID()
	if err != nil || channel == "" {
		p.logf("standing card: %q was not posted: %v", clip(msg, 60), err)
		return
	}
	if _, appErr := p.API.CreatePost(&model.Post{UserId: bot, ChannelId: channel, RootId: root, Message: msg}); appErr != nil {
		p.logf("standing card: a post failed: %v", appErr)
	}
}

// strangerPressed answers a press by a person who may not give the card (D76): one short reply in the card's thread, once per press
// record; the card stays open, it is still the right person's card. A press that is no person's (a bot's) is not answered.
func (p *Plugin) strangerPressed(msgID, channel, thread, record, uid string, code int, why string) {
	// only "this person may not give it" is told: a configuration or a transient error is not the presser's, and does not quote the setting
	at := strings.Index(why, "not among the ")
	if code != http.StatusForbidden || at < 0 {
		return
	}
	why, _, _ = strings.Cut(why[at:], " (")
	u, appErr := p.API.GetUser(uid)
	if uid == "" || appErr != nil || u == nil || u.IsBot || p.botOwner(uid) != "" {
		return
	}
	if !p.pressSaid.claim("stranger:"+record, p.now()) {
		return
	}
	p.sayInThread(channel, thread, p.tr(msgID, u.Username, why))
}

// closeStandingCards closes and forgets the cards of the standing agreement of a playbook, except those of keepDigest ("" closes
// all of them).
func (p *Plugin) closeStandingCards(name, keepDigest string) {
	cards, err := p.store.StandingCards(name)
	if err != nil {
		p.logf("%s: the standing cards were not read: %v", name, err)
		return
	}
	now := p.now().Unix()
	for _, c := range cards {
		if keepDigest != "" && c.Digest == keepDigest {
			continue
		}
		_ = p.orderer().Close(c.Card)
		_ = p.store.FinishOrder(c.Card, now)
		_ = p.store.DeleteStandingCard(c.Card)
	}
}

// standingPresser checks the presser of an answer: a person who may give the standing agreement.
func (p *Plugin) standingPresser(uid string, approvers map[string]bool) (string, *refusal) {
	u, appErr := p.API.GetUser(uid)
	if uid == "" || appErr != nil || u == nil || u.IsBot || p.botOwner(uid) != "" {
		return "", refuse(http.StatusForbidden, "the press was not made by a person")
	}
	if why := p.mayGive(approvers, uid, u.Username); why != nil {
		return "", refuse(http.StatusForbidden, "%s", why.msg)
	}
	return u.Username, nil
}

// mayWithdrawStanding says whether a person may withdraw the standing agreement (D77): any confirmer of this server; while the
// setting Confirmers names nobody the confirmers are not narrowed, and the approvers decide as they do for the go card.
func (p *Plugin) mayWithdrawStanding(approvers map[string]bool, pid, login string) *markRefusal {
	if len(p.confirmerLogins()) > 0 {
		return p.confirmed(pid, login)
	}
	return p.mayGive(approvers, pid, login)
}

// standingWithdrawPresser checks the presser of the answer of a withdraw card, as mayWithdrawStanding.
func (p *Plugin) standingWithdrawPresser(uid string, approvers map[string]bool) (string, *refusal) {
	if len(p.confirmerLogins()) > 0 {
		return p.grantPresser(uid)
	}
	return p.standingPresser(uid, approvers)
}

// standingAskMatches checks the ask card the press came on: its question context names this concept and its single part's options
// equal the ladder recomputed from the concept's own term (so a bot cannot smuggle in another term).
func standingAskMatches(spec map[string]any, name, digest string, vi *verInfo) bool {
	return standingAskMatchesIn("en", spec, name, digest, vi) || standingAskMatchesIn("ru", spec, name, digest, vi)
}

func standingAskMatchesIn(lang string, spec map[string]any, name, digest string, vi *verInfo) bool {
	if spec == nil || vi == nil || vi.block == nil || !inContext(spec, standingLine(name, "on", digest)) {
		return false
	}
	parts, _ := spec["parts"].([]any)
	if len(parts) != 1 {
		return false
	}
	part, _ := parts[0].(map[string]any)
	if part == nil {
		return false
	}
	opts := standingTermOptionsIn(lang, vi.block.TermSecs, vi.block.TermLabel)
	labels := anyStrings(part["options"])
	if len(opts) < 2 || len(labels) != len(opts) {
		return false
	}
	for i, l := range labels {
		if l != opts[i].Label {
			return false
		}
	}
	if explain, ok := part["explain"]; ok && explain != nil {
		es := anyStrings(explain)
		if len(es) != len(opts) {
			return false
		}
		for i, e := range es {
			if e != opts[i].Meaning {
				return false
			}
		}
	}
	return numProp(part, "rec") == int64(len(opts))
}

// anyStrings reads a JSON list of strings as it comes from the server ([]any) or as a test built it ([]string).
func anyStrings(v any) []string {
	switch x := v.(type) {
	case []any:
		out := make([]string, len(x))
		for i, e := range x {
			s, _ := e.(string)
			out[i] = s
		}
		return out
	case []string:
		return x
	}
	return nil
}

// standingCardOn carries out a yes on a consent card: stores the standing agreement with the chosen term and says in the thread that
// the agreement is given, to the roles it is for and how to withdraw it (D82); no withdraw card is ordered until it is asked for.
func (p *Plugin) standingCardOn(row StandingCard, vi *verInfo, latest Version, owner, login, record, card string, chosen, now int64) bool {
	s := &Standing{Playbook: row.Playbook, Digest: row.Digest, GivenBy: login, GivenAt: now, Record: record, Card: card, TermSecs: chosen}
	err := p.store.AddStanding(s)
	if err != nil && !errors.Is(err, ErrStandingGiven) && !errors.Is(err, ErrRecordUsed) { // not stored: the cards stay for the press to be read again
		p.logf("%s: the standing agreement was not stored: %v", row.Playbook, err)
		p.sayInThread(row.Channel, row.Thread, p.tr("standing.not_stored", row.Playbook))
		return false
	}
	p.closeStandingCards(row.Playbook, "")
	switch {
	case errors.Is(err, ErrStandingGiven):
		p.sayInThread(row.Channel, row.Thread, p.tr("standing.given_already", row.Playbook))
		return true
	case errors.Is(err, ErrRecordUsed):
		p.sayInThread(row.Channel, row.Thread, p.tr("press.act_already"))
		return true
	}
	msg := p.standingMayLine("standing.may_now", owner, vi, row.Playbook)
	msg += p.tr("standing.given", s.ID, row.Playbook, login)
	if s.TermSecs > 0 {
		msg += p.tr("term.until", TermText(s.TermSecs), time.Unix(s.Until, 0).UTC().Format("2006-01-02 15:04 UTC"))
	}
	msg += "." + p.tr("standing.how_withdraw", row.Playbook)
	p.sayInThread(row.Channel, row.Thread, withLink(msg, p.permissionLink(s.ID)))
	p.resumeWaiting(row.Playbook)
	return true
}

// standingCardOff carries out a yes on the withdraw card: withdraws the active standing agreements of the playbook, closes the other
// cards of its standing agreement and says in the thread that it was withdrawn.
func (p *Plugin) standingCardOff(row StandingCard, vi *verInfo, owner, login string, now int64) bool {
	st, err := p.store.Standings(row.Playbook)
	if err != nil {
		p.logf("%s: the standing agreement was not read: %v", row.Playbook, err)
		return false
	}
	active := false
	for i := range st {
		if standingState(st[i], now) == "active" {
			active = true
			break
		}
	}
	if !active {
		p.closeStandingCards(row.Playbook, "")
		p.sayInThread(row.Channel, row.Thread, p.tr("standing.not_active", row.Playbook))
		return true
	}
	if _, err := p.store.WithdrawStandings(row.Playbook, "", now, "withdrawn on the card of "+login); err != nil {
		p.logf("%s: the standing agreement was not withdrawn: %v", row.Playbook, err)
		return false // the cards stay, and the press is read again
	}
	p.closeStandingCards(row.Playbook, "")
	p.sayInThread(row.Channel, row.Thread, p.standingMayLine("standing.may_not", owner, vi, row.Playbook)+p.tr("standing.withdrawn", row.Playbook, login))
	return true
}

// standingEnded says whether the standing agreement of a concept is current at `now`; when it is not and its last row expired,
// expired is true with the term's label (so a refusal can say "has expired (term 12h)" instead of "withdrawn").
func standingEnded(vi *verInfo, st []Standing, now int64) (ok, expired bool, label string) {
	if vi != nil && vi.block != nil && standingCurrent(st, vi.conceptDigest, now) != nil {
		return true, false, ""
	}
	var last *Standing
	if vi != nil {
		for i := range st {
			if st[i].Digest == vi.conceptDigest {
				last = &st[i]
			}
		}
	}
	if last != nil && standingState(*last, now) == "expired" {
		return false, true, standingTermLabel(vi, last)
	}
	return false, false, ""
}
