package main

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/mattermost/mattermost/server/public/model"
)

// D82: a person who may press a withdraw card can order it from the page of the standing agreement or of the grant. The page decides
// nothing (Decision 7): the request only orders the card, in the agreement's own thread, and the press is the act. One open withdraw card at a
// time: a second request names the open one.

// withdrawTTL is the life of a withdraw card ordered now: what is left of the term, none more than a week (a week without a term).
func withdrawTTL(until, now int64) int {
	ttl := maxCardTTL
	if until > 0 {
		if left := until - now; left < int64(ttl) {
			ttl = int(max(left, 1))
		}
	}
	return ttl
}

// threadOfPosts is the channel and thread of the first of the posts that exists: a post that starts a thread is the thread's own root.
func (p *Plugin) threadOfPosts(ids ...string) (channel, thread string) {
	if p.API == nil {
		return "", ""
	}
	for _, id := range ids {
		if id == "" {
			continue
		}
		if post, appErr := p.API.GetPost(id); appErr == nil && post != nil {
			channel, thread = post.ChannelId, post.RootId
			if thread == "" {
				thread = post.Id
			}
			return channel, thread
		}
	}
	return "", ""
}

// standingThread is where the standing agreement is talked about: the thread of its own consent or withdraw card, else of any card of the
// playbook that the plugin still holds.
func (p *Plugin) standingThread(s Standing, cards []StandingCard) (channel, thread string) {
	if channel, thread = p.standingOwnThread(s); thread != "" {
		return channel, thread
	}
	return p.cardsThread(cards)
}

// standingOwnThread is the thread of the agreement's own consent or withdraw card.
func (p *Plugin) standingOwnThread(s Standing) (channel, thread string) {
	if channel, thread = p.threadOfPosts(s.Card, s.WithdrawCard); thread != "" && channel != "" {
		return channel, thread
	}
	return "", ""
}

// cardsThread is the thread of the first card of the playbook that the plugin still holds.
func (p *Plugin) cardsThread(cards []StandingCard) (channel, thread string) {
	for _, c := range cards {
		if c.Thread != "" && c.Channel != "" {
			return c.Channel, c.Thread
		}
	}
	return "", ""
}

// grantThread is standingThread for a grant.
func (p *Plugin) grantThread(g Grant, cards []GrantCard) (channel, thread string) {
	if channel, thread = p.threadOfPosts(g.Card, g.WithdrawCard); thread != "" && channel != "" {
		return channel, thread
	}
	for _, c := range cards {
		if c.Thread != "" && c.Channel != "" {
			return c.Channel, c.Thread
		}
	}
	return "", ""
}

// askerPerson is the account of an asker who is a person: a bot never asks for a withdraw card.
func (p *Plugin) askerPerson(uid string) (*model.User, *refusal) {
	u, appErr := p.API.GetUser(uid)
	if uid == "" || appErr != nil || u == nil || u.IsBot || p.botOwner(uid) != "" {
		return nil, refuse(http.StatusForbidden, "a withdraw card is asked for by a person")
	}
	return u, nil
}

// mayAskAnyWithdraw is what is known of the asker before the agreement is looked at: a person, and where the setting Confirmers names some, one of them.
func (p *Plugin) mayAskAnyWithdraw(uid string) *refusal {
	u, bad := p.askerPerson(uid)
	if bad != nil {
		return bad
	}
	if len(p.confirmerLogins()) > 0 {
		if why := p.confirmed(uid, u.Username); why != nil {
			return refuse(why.code, "%s", why.msg)
		}
	}
	return nil
}

// mayAskStandingWithdraw says whether the account may order the withdraw card of a standing agreement: a person who may press it (D77).
func (p *Plugin) mayAskStandingWithdraw(uid string, s Standing) (string, *refusal) {
	u, bad := p.askerPerson(uid)
	if bad != nil {
		return "", bad
	}
	vs, err := p.store.Versions(s.Playbook)
	if err != nil || len(vs) == 0 {
		return "", refuse(http.StatusNotFound, "not found")
	}
	owner, err := p.store.Owner(s.Playbook)
	if err != nil {
		return "", refuse(http.StatusNotFound, "not found")
	}
	if why := p.mayWithdrawStanding(p.approvers(vs[len(vs)-1], owner), uid, u.Username); why != nil {
		return "", refuse(why.code, "%s", why.msg)
	}
	return u.Username, nil
}

// openStandingWithdrawCard is the withdraw card of the agreement that can still be pressed ("" when there is none).
func (p *Plugin) openStandingWithdrawCard(s Standing, now int64) string {
	cards, err := p.store.StandingCards(s.Playbook)
	if err != nil {
		return ""
	}
	for _, c := range cards {
		if c.State == "off" && c.Digest == s.Digest && p.standingCardEnds(c) > now {
			return c.Card
		}
	}
	return ""
}

// permissionWithdrawAsk answers `POST /api/v1/permissions/{id}/withdraw-request`.
func (p *Plugin) permissionWithdrawAsk(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, http.StatusBadRequest, "bad permission id")
		return
	}
	var req struct{}
	if !strictBody(w, r, &req) {
		fail(w, http.StatusBadRequest, "the request takes an empty object: {}")
		return
	}
	uid := userID(r)
	if p.API == nil || uid == "" || !p.knownAccount(uid) {
		fail(w, http.StatusForbidden, "unknown account")
		return
	}
	if bad := p.mayAskAnyWithdraw(uid); bad != nil { // a refusal comes before the answer about the id (the grant route does the same)
		fail(w, bad.code, bad.msg)
		return
	}
	s, err := p.store.StandingByID(id)
	if errors.Is(err, ErrNotFound) {
		fail(w, http.StatusNotFound, "not found")
		return
	} else if err != nil {
		storeErr(w, err)
		return
	}
	login, bad := p.mayAskStandingWithdraw(uid, s)
	if bad != nil {
		fail(w, bad.code, bad.msg)
		return
	}
	now := p.now().Unix()
	if standingState(s, now) != "active" {
		fail(w, http.StatusConflict, fmt.Sprintf("the standing agreement #%d is not active: nothing to withdraw", s.ID))
		return
	}
	if card := p.openStandingWithdrawCard(s, now); card != "" {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "a withdraw card is open already: press it", "card": card, "link": p.permalink(card)})
		return
	}
	vs, err := p.store.Versions(s.Playbook)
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
	owner, _ := p.store.Owner(s.Playbook)
	cards, _ := p.store.StandingCards(s.Playbook)
	channel, thread := p.standingThread(s, cards)
	if thread == "" {
		fail(w, http.StatusConflict, "no thread of this agreement is known: ask for the card from a session (aipb playbook autorun-ask "+s.Playbook+" off)")
		return
	}
	card, why := p.orderStandingCard(s.Playbook, "off", s.Digest, vi, latest, owner, thread, channel, withdrawTTL(s.Until, now))
	if why != nil {
		fail(w, why.code, why.msg)
		return
	}
	if err := p.store.AddStandingCard(StandingCard{Card: card, Playbook: s.Playbook, Digest: s.Digest, State: "off", Thread: thread, Channel: channel, At: now}); err != nil {
		_ = p.orderer().Close(card)
		storeErr(w, err)
		return
	}
	if err := p.store.SetStandingWithdrawCard(s.ID, card); err != nil {
		p.logf("%s: the withdraw card was not kept: %v", s.Playbook, err)
	}
	p.logf("%s: %s asked for the withdraw card of standing agreement #%d", s.Playbook, login, s.ID)
	writeJSON(w, http.StatusCreated, map[string]any{"card": card, "link": p.permalink(card), "standing": s.ID})
}

// mayAskGrantWithdraw says whether the account may order the withdraw card of a grant: a person who is a confirmer (D77).
func (p *Plugin) mayAskGrantWithdraw(uid string) (string, *refusal) {
	if p.API == nil || uid == "" {
		return "", refuse(http.StatusForbidden, "unknown account")
	}
	return p.grantPresser(uid)
}

// openGrantWithdrawCard is the withdraw card of the grant that can still be pressed ("" when there is none).
func (p *Plugin) openGrantWithdrawCard(g Grant, now int64) string {
	cards, err := p.store.GrantCards(g.Role, g.Kind, g.Value)
	if err != nil {
		return ""
	}
	for _, c := range cards {
		if c.State == "off" && c.GrantID == g.ID && p.grantCardEnds(c) > now {
			return c.Card
		}
	}
	return ""
}

// grantWithdrawAsk answers `POST /api/v1/grants/{id}/withdraw-request`.
func (p *Plugin) grantWithdrawAsk(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, http.StatusBadRequest, "bad grant id")
		return
	}
	var req struct{}
	if !strictBody(w, r, &req) {
		fail(w, http.StatusBadRequest, "the request takes an empty object: {}")
		return
	}
	uid := userID(r)
	login, bad := p.mayAskGrantWithdraw(uid)
	if bad != nil {
		fail(w, bad.code, bad.msg)
		return
	}
	g, err := p.grantByID(id)
	if errors.Is(err, ErrNotFound) {
		fail(w, http.StatusNotFound, "not found")
		return
	} else if err != nil {
		storeErr(w, err)
		return
	}
	now := p.now().Unix()
	if grantState(g, now) != "active" {
		fail(w, http.StatusConflict, fmt.Sprintf("the grant #%d is not active: nothing to withdraw", g.ID))
		return
	}
	if card := p.openGrantWithdrawCard(g, now); card != "" {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "a withdraw card is open already: press it", "card": card, "link": p.permalink(card)})
		return
	}
	cards, _ := p.store.GrantCards(g.Role, g.Kind, g.Value)
	channel, thread := p.grantThread(g, cards)
	if thread == "" {
		fail(w, http.StatusConflict, "no thread of this grant is known: the role's bot asks for the card (aipb playbook grant-ask --off "+strconv.FormatInt(g.ID, 10)+" --thread <post>)")
		return
	}
	card, why := p.orderGrantWithdrawCard(g, thread, channel, withdrawTTL(g.Until, now))
	if why != nil {
		fail(w, why.code, why.msg)
		return
	}
	if err := p.store.AddGrantCard(GrantCard{Card: card, GrantID: g.ID, Role: g.Role, Kind: g.Kind, Value: g.Value, State: "off", TermSecs: g.TermSecs, Term: g.Term, Thread: thread, Channel: channel, At: now}); err != nil {
		_ = p.orderer().Close(card)
		storeErr(w, err)
		return
	}
	if err := p.store.SetGrantWithdrawCard(g.ID, card); err != nil {
		p.logf("grant #%d: the withdraw card was not kept: %v", g.ID, err)
	}
	p.logf("grant #%d: %s asked for the withdraw card", g.ID, login)
	writeJSON(w, http.StatusCreated, map[string]any{"card": card, "link": p.permalink(card), "grant": g.ID})
}
