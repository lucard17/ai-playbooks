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

// standingGives is the short human text of what the agreement gives, for the ask card.
func (p *Plugin) standingGives(vi *verInfo) string {
	by := strings.Join(vi.block.By, ", ")
	text := p.tr("standing.roles", by)
	if vi.block.LimitLabel != "" {
		text += p.tr("standing.limit", vi.block.LimitLabel)
	}
	if vi.block.Go == "none" {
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
	noGo := vi.block != nil && vi.block.Go == "none"
	link := p.playbookLink(name)
	page := link
	if page == "" {
		page = p.tr("standing.plugin_page")
	}
	by := strings.Join(vi.block.By, ", ")
	why := []string{p.tr("card.read_concept", page), p.tr("standing.roles", by)}
	if vi.block.LimitLabel != "" {
		why = append(why, strings.TrimSpace(p.tr("standing.limit", vi.block.LimitLabel)))
	}
	if vi.start != nil && len(vi.start.On) > 0 {
		why = append(why, p.tr("standing.starts",
			strings.Join(vi.start.On, "; "), vi.start.ForLabel, vi.start.WithinLabel, vi.start.RepeatLabel))
	}
	if noGo {
		why = append(why, p.tr("standing.confirm_nogo"))
	}
	keeps := p.tr("standing.keeps")
	if noGo {
		keeps = p.tr("standing.keeps_nogo")
	}
	rollback := p.tr("standing.rollback", name)
	do := standingDoLang(lang, name, state)
	spec := map[string]any{
		"do":       do,
		"why":      clipRunes(strings.Join(why, " "), maxConfirmWhy),
		"steps":    standingSteps(lang, noGo),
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
	part := map[string]any{
		"title":   clipRunes(p.tr("standing.ask_title", name), 300),
		"text":    p.standingGives(vi),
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
	if spec == nil || !strings.Contains(strProp(spec, "context"), standingLine(name, "off", digest)) {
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
	to, bad := p.goAddressees(latest, owner)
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
	card, bad := p.orderStandingCard(name, req.State, vi.conceptDigest, vi, latest, owner, root, channel, 0)
	if bad != nil {
		fail(w, bad.code, bad.msg)
		return
	}
	if err := p.store.AddStandingCard(StandingCard{Card: card, Playbook: name, Digest: vi.conceptDigest, State: req.State, Thread: root, Channel: channel, At: now}); err != nil {
		_ = p.orderer().Close(card)
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"playbook": name, "state": req.State, "card": card, "link": p.permalink(card),
		"digest": vi.conceptDigest, "term_secs": vi.block.TermSecs, "term": vi.block.TermLabel})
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
	for _, c := range cards {
		if keepDigest != "" && c.Digest == keepDigest {
			continue
		}
		_ = p.orderer().Close(c.Card)
		_ = p.store.DeleteStandingCard(c.Card)
	}
}

// standingCardPress reads a press on a standing agreement's card: the consent card (confirm or ask with the term ladder), or the
// withdraw card (an ask card with keep / withdraw now, or an old confirmation card). It says whether the card is such a card.
func (p *Plugin) standingCardPress(card, record string) bool {
	row, err := p.store.StandingCardByKey(card)
	if err != nil {
		return false
	}
	edge := p.edgeID()
	if edge == "" {
		return true
	}
	prefix := p.settings().PropsPrefix
	press, _, _, bad := p.pressRecord(record, edge, prefix)
	if bad != nil || strProp(press, "post") != card {
		return true
	}
	post, appErr := p.API.GetPost(card)
	if appErr != nil || post == nil || post.UserId != edge || post.DeleteAt != 0 {
		return true
	}
	meta := mapProp(post, prefix+"_card")
	if meta == nil || strProp(meta, "requester") == "" {
		return true
	}
	bot, err := p.botUserID()
	if err != nil || bot == "" || strProp(meta, "requester") != bot {
		return true
	}
	if strProp(press, "author") != edge || strProp(press, "requester") != bot {
		return true
	}
	vs, err := p.store.Versions(row.Playbook)
	if err != nil || len(vs) == 0 {
		return true
	}
	latest := vs[len(vs)-1]
	vi, err := p.verInfo(latest)
	if err != nil {
		return true
	}
	if vi.conceptDigest != row.Digest || vi.block == nil {
		_ = p.orderer().Close(card)
		_ = p.store.DeleteStandingCard(card)
		p.sayInThread(row.Channel, row.Thread, p.tr("standing.changed"))
		return true
	}
	owner, err := p.store.Owner(row.Playbook)
	if err != nil {
		return true
	}
	approvers := p.approvers(latest, owner)
	askOn := row.State == "on" && vi.block.TermSecs > 0 && len(StandingTermOptions(vi.block.TermSecs, vi.block.TermLabel)) >= 2
	askOff := row.State == "off" && strProp(meta, "kind") == "ask"
	var login string
	var chosen int64
	var pressID string
	var keep bool
	switch {
	case askOn:
		if strProp(press, "kind") != "answer" || strProp(press, "part") != "1" {
			return true
		}
		if strProp(meta, "kind") != "ask" {
			return true
		}
		q := strProp(meta, "q")
		question, _ := post.GetProp(prefix + "_question").(string)
		if q == "" || q != question {
			return true
		}
		if spec := mapProp(post, prefix+"_ask"); !standingAskMatches(spec, row.Playbook, row.Digest, vi) {
			return true
		}
		opts := StandingTermOptions(vi.block.TermSecs, vi.block.TermLabel)
		n := numProp(press, "option")
		if n < 1 || n > int64(len(opts)) {
			return true
		}
		chosen = opts[n-1].Secs
		pressID = strProp(press, "user_id")
		who, why := p.standingPresser(pressID, approvers)
		if why != nil {
			p.strangerPressed("standing.press_refused_who", row.Channel, row.Thread, record, pressID, why.code, why.msg)
			return true
		}
		login = who
	case askOff:
		if strProp(press, "kind") != "answer" || strProp(press, "part") != "1" {
			return true
		}
		q := strProp(meta, "q")
		question, _ := post.GetProp(prefix + "_question").(string)
		if q == "" || q != question {
			return true
		}
		if spec := mapProp(post, prefix+"_ask"); !standingWithdrawMatches(spec, row.Playbook, row.Digest) {
			return true
		}
		n := numProp(press, "option")
		if n != 1 && n != 2 {
			return true
		}
		keep = n == 1
		pressID = strProp(press, "user_id")
		who, why := p.standingPresser(pressID, approvers)
		if why != nil {
			p.strangerPressed("standing.press_refused_who", row.Channel, row.Thread, record, pressID, why.code, why.msg)
			return true
		}
		login = who
	default:
		if strProp(meta, "kind") != "confirm" || strProp(press, "kind") != "confirm" || strProp(press, "answer") != "yes" {
			return true
		}
		if strProp(press, "id") != strProp(meta, "id") {
			return true
		}
		state := row.State
		var why *markRefusal
		pressID, login, _, why = p.checkEdgeRecord(edgeCheck{record: record, line: standingLine(row.Playbook, state, row.Digest), answer: "yes", owner: owner,
			titled:      func(rest string) bool { return standingTitled(rest, row.Playbook, state) },
			titleHint:   fmt.Sprintf("%q", "🛡 **Confirm: "+standingDo(row.Playbook, state)+"**"),
			requesterOK: func(id string) bool { return id == bot },
			eligible:    func(id, l string) bool { return p.mayGive(approvers, id, l) == nil }})
		if why != nil {
			return true
		}
		if why = p.mayGive(approvers, pressID, login); why != nil {
			p.strangerPressed("standing.press_refused_who", row.Channel, row.Thread, record, pressID, why.code, why.msg)
			return true
		}
		chosen = 0
	}
	if !p.pressSaid.claim(record, p.now()) {
		return true
	}
	now := p.now().Unix()
	done := true
	switch row.State {
	case "on":
		done = p.standingCardOn(row, vi, latest, owner, login, record, card, chosen, now)
	case "off":
		if keep {
			_ = p.store.DeleteStandingCard(card)
			p.sayInThread(row.Channel, row.Thread, p.tr("standing.kept", row.Playbook, login))
			return true
		}
		done = p.standingCardOff(row, login, now)
	}
	if !done { // the write failed: the same press is read again with the next event
		p.pressSaid.release(record)
	}
	return true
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

// standingAskMatches checks the ask card the press came on: its question context names this concept and its single part's options
// equal the ladder recomputed from the concept's own term (so a bot cannot smuggle in another term).
func standingAskMatches(spec map[string]any, name, digest string, vi *verInfo) bool {
	return standingAskMatchesIn("en", spec, name, digest, vi) || standingAskMatchesIn("ru", spec, name, digest, vi)
}

func standingAskMatchesIn(lang string, spec map[string]any, name, digest string, vi *verInfo) bool {
	if spec == nil || vi == nil || vi.block == nil || !strings.Contains(strProp(spec, "context"), standingLine(name, "on", digest)) {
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

// standingCardOn carries out a yes on a consent card: stores the standing agreement with the chosen term, orders the withdraw card
// in the same thread and says in the thread that the agreement is given.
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
	ttl := maxCardTTL
	if s.TermSecs > 0 && int(s.TermSecs) < ttl {
		ttl = int(s.TermSecs)
	}
	wcard, bad := p.orderStandingCard(row.Playbook, "off", row.Digest, vi, latest, owner, row.Thread, row.Channel, ttl)
	if bad != nil {
		p.logf("%s: the withdraw card was not drawn: %s", row.Playbook, bad.msg)
		p.sayInThread(row.Channel, row.Thread, p.tr("standing.withdraw_not_drawn", bad.msg))
	} else {
		if err := p.store.SetStandingWithdrawCard(s.ID, wcard); err != nil {
			p.logf("%s: the withdraw card was not kept: %v", row.Playbook, err)
		}
		if err := p.store.AddStandingCard(StandingCard{Card: wcard, Playbook: row.Playbook, Digest: row.Digest, State: "off", Thread: row.Thread, Channel: row.Channel, At: now}); err != nil {
			p.logf("%s: the withdraw card row was not kept: %v", row.Playbook, err)
		}
	}
	msg := p.tr("standing.given", s.ID, row.Playbook, login)
	if s.TermSecs > 0 {
		msg += p.tr("term.until", TermText(s.TermSecs), time.Unix(s.Until, 0).UTC().Format("2006-01-02 15:04 UTC"))
	}
	msg += "."
	p.sayInThread(row.Channel, row.Thread, withLink(msg, p.permissionLink(s.ID)))
	p.resumeWaiting(row.Playbook)
	return true
}

// standingCardOff carries out a yes on the withdraw card: withdraws the active standing agreements of the playbook, closes the other
// cards of its standing agreement and says in the thread that it was withdrawn.
func (p *Plugin) standingCardOff(row StandingCard, login string, now int64) bool {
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
	p.sayInThread(row.Channel, row.Thread, p.tr("standing.withdrawn", row.Playbook, login))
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
