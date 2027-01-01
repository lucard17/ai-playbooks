package main

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
)

// D88: a new version that ends an active standing agreement orders the consent card of the new version at once in the thread
// where the withdrawal is told; a second edit while that card is open closes it and orders the card of the newest version; one
// card per playbook; a refusal or a failed draw never fails the publish, and the post says why there is no card and what to run;
// one reminder after min(two hours, half the card's life). The state is kept as ordered cards of the kind `standing-ask` (the open
// consent card) and `standing-remind` (its one reminder), with no migration.

const (
	reaskRemindAfter = 2 * 3600 // the longest wait before the one reminder; a shorter-lived card is reminded at half its life
	reaskCardGrace   = 300      // a young order whose card row is not inserted yet is kept for the next tick (not finished)
)

// standingAskMeta is what an order of kind `standing-ask` says in its `why`: the digest and version of the card, the approvers it was
// addressed to and the roles of the block's `by:` (for the reminder, resolved again as roleList resolves them at that moment).
type standingAskMeta struct {
	Digest  string   `json:"digest"`
	Version int      `json:"version"`
	To      []string `json:"to,omitempty"`
	By      []string `json:"by,omitempty"`
}

func standingAskWhy(m standingAskMeta) string {
	b, _ := json.Marshal(m)
	return string(b)
}

func standingAskOf(o Order) standingAskMeta {
	var m standingAskMeta
	_ = json.Unmarshal([]byte(o.Why), &m)
	return m
}

// lockStanding serializes the standing-card decision of a playbook in this process: a publish/edit and its re-ask, and the card route.
func (p *Plugin) lockStanding(name string) func() {
	p.standMu.Lock()
	if p.standLocks == nil {
		p.standLocks = map[string]*sync.Mutex{}
	}
	m := p.standLocks[name]
	if m == nil {
		m = &sync.Mutex{}
		p.standLocks[name] = m
	}
	p.standMu.Unlock()
	m.Lock()
	return m.Unlock
}

// keepStandingAsk keeps the open order of a consent card (D88): one open order per playbook, its life the life of the card.
func (p *Plugin) keepStandingAsk(row StandingCard, version int, to, by []string) error {
	if row.State != "on" {
		return nil
	}
	end := p.standingCardEnds(row)
	if end <= row.At {
		end = row.At + int64(p.cardTTL())
	}
	return p.store.AddOrder(Order{Card: row.Card, Kind: OrderStandingAsk, Target: row.Playbook, At: row.At, By: "ai-playbooks",
		Why: standingAskWhy(standingAskMeta{Digest: row.Digest, Version: version, To: to, By: by}), ExpiresAt: end})
}

// finishStandingAsks finishes every open order of a consent card of the playbook except keepCard ("" — all of them).
func (p *Plugin) finishStandingAsks(name, keepCard string, now int64) {
	orders, err := p.store.OrdersOf(OrderStandingAsk, name)
	if err != nil {
		return
	}
	for _, o := range orders {
		if o.DoneAt == 0 && (keepCard == "" || o.Card != keepCard) {
			_ = p.store.FinishOrder(o.Card, now)
		}
	}
}

// openStandingAsk is the open consent card of the playbook for the digest at `now`, nil when there is none.
func (p *Plugin) openStandingAsk(name, digest string, now int64) *StandingCard {
	cards, err := p.store.StandingCards(name)
	if err != nil {
		return nil
	}
	for i := range cards {
		c := cards[i]
		if c.State == "on" && c.Digest == digest && now < p.standingCardEnds(c) {
			return &c
		}
	}
	return nil
}

// closeOpenOnCards closes and forgets the open consent cards of a playbook whose digest is not keepDigest (one card per playbook).
func (p *Plugin) closeOpenOnCards(name, keepDigest string, now int64) {
	cards, err := p.store.StandingCards(name)
	if err != nil {
		return
	}
	for _, c := range cards {
		if c.State != "on" || c.Digest == keepDigest {
			continue
		}
		_ = p.orderer().Close(c.Card)
		_ = p.store.FinishOrder(c.Card, now)
		_ = p.store.DeleteStandingCard(c.Card)
	}
}

// reaskCardReady says whether the consent card of the version can be ordered: the addressees it is for ("" and a reason when not).
// The reason is already worded for the post (it names the block, or that nobody can press it).
func (p *Plugin) reaskCardReady(vi *verInfo, owner string) ([]string, string) {
	if !vi.hasBlock || vi.block == nil && len(vi.blockErrs) == 0 {
		return nil, p.tr("standing.no_card_no_block")
	}
	if vi.block == nil {
		return nil, p.tr("standing.no_card_block", strings.Join(vi.blockErrs, "; "))
	}
	if vi.hasStart && vi.start == nil {
		return nil, p.tr("standing.no_card_block", strings.Join(vi.startErrs, "; "))
	}
	if _, err := standingNoGo(vi); err != nil {
		return nil, p.tr("standing.no_card_block", err.Error())
	}
	to, bad := p.goAddressees(vi.v, owner)
	if bad != nil {
		return nil, bad.msg
	}
	if len(to) == 0 {
		return nil, p.tr("standing.no_card_nobody")
	}
	return to, ""
}

// versionOfDigest is the newest version below `before` whose concept digest is `digest` (0 when none is).
func (p *Plugin) versionOfDigest(name string, before int, digest string) int {
	if digest == "" {
		return 0
	}
	for v := before - 1; v >= 1; v-- {
		if vi, err := p.versionInfoOf(name, v); err == nil && vi.conceptDigest == digest {
			return v
		}
	}
	return 0
}

// reaskCardLine names the ordered consent card with its link (or without a link when the site is not known).
func (p *Plugin) reaskCardLine(n int, card string) string {
	if link := p.permalink(card); link != "" {
		return p.tr("standing.reask_card", n, link)
	}
	return p.tr("standing.reask_card_nolink", n)
}

// orderReaskCard draws and keeps the consent card of the new version; it returns the card or why none was ordered. The order
// insert is first, so a card whose insert loses (another node's open card) is closed and nothing is kept.
func (p *Plugin) orderReaskCard(name string, vi *verInfo, owner, thread, channel string, to, by []string, n int, now int64) (string, string, bool) {
	card, bad := p.orderStandingCard(name, "on", vi.conceptDigest, vi, vi.v, owner, thread, channel, 0)
	if bad != nil {
		p.logf("%s: the new standing card was not ordered: %s", name, bad.msg)
		return "", bad.msg, false
	}
	row := StandingCard{Card: card, Playbook: name, Digest: vi.conceptDigest, State: "on", Thread: thread, Channel: channel, At: now}
	if err := p.keepStandingAsk(row, n, to, by); err != nil {
		_ = p.orderer().Close(card)
		if errors.Is(err, ErrOrderOpen) {
			return "", "", true
		}
		p.logf("%s: the standing card order was not kept: %v", name, err)
		return "", err.Error(), false
	}
	if err := p.store.AddStandingCard(row); err != nil {
		_ = p.orderer().Close(card)
		_ = p.store.FinishOrder(card, now)
		p.logf("%s: the standing card row was not kept: %v", name, err)
		return "", err.Error(), false
	}
	return card, "", false
}

// reaskFromEdit orders the consent card of the new version (if one is to be ordered) and then posts one message in the thread:
// the withdrawal and the card above it with its diff link, or why no card was ordered and what to run.
func (p *Plugin) reaskFromEdit(name string, n int, vi *verInfo, ended []Standing, cards []StandingCard, closedOpenAsk bool, oldAskDigest string, now int64) {
	if len(ended) == 0 && !closedOpenAsk {
		return
	}
	channel, thread := "", ""
	for _, s := range ended {
		if channel, thread = p.standingOwnThread(s); thread != "" {
			break
		}
	}
	if thread == "" && len(ended) == 0 {
		for _, c := range cards {
			if c.State == "on" && c.Digest != vi.conceptDigest && now < p.standingCardEnds(c) && c.Thread != "" && c.Channel != "" {
				channel, thread = c.Channel, c.Thread
				break
			}
		}
	}
	if thread == "" {
		channel, thread = p.cardsThread(cards)
	}
	if thread == "" {
		p.logf("%s: the standing agreement was withdrawn by version %d, but no thread was found to say so", name, n)
		return
	}
	owner, _ := p.store.Owner(name)
	st, err := p.store.Standings(name)
	if err != nil {
		p.logf("%s: the standing agreement was not read again: %v", name, err)
	}
	already := standingCurrent(st, vi.conceptDigest, now) != nil
	sameOpen := p.openStandingAsk(name, vi.conceptDigest, now) != nil
	by := []string(nil)
	if vi.block != nil {
		by = vi.block.By
	}
	card, reason, taken := "", "", false
	if !already && !sameOpen {
		to, bad := p.reaskCardReady(vi, owner)
		if bad != "" {
			reason = bad
		} else {
			card, reason, taken = p.orderReaskCard(name, vi, owner, thread, channel, to, by, n, now)
		}
	}
	if len(ended) > 0 {
		var roles []string
		for _, s := range ended {
			for v := n - 1; v >= 1; v-- {
				if old, err := p.versionInfoOf(name, v); err == nil && old.block != nil && old.conceptDigest == s.Digest {
					roles = append(roles, old.block.By...)
					break
				}
			}
		}
		msg := p.mayLine("standing.may_not", p.roleList(owner, roles), name) + p.tr("standing.withdrawn_by_edit", name, n)
		if !already && !sameOpen {
			if card != "" {
				msg += p.reaskCardLine(n, card)
				oldN := p.versionOfDigest(name, n, ended[0].Digest)
				if link := p.diffLink(name, oldN, n); link != "" {
					msg += p.tr("standing.reask_diff", oldN, link)
				}
			} else if taken {
				msg += p.tr("standing.reask_taken_post", name)
			} else if reason != "" {
				msg += p.tr("standing.reask_no_card", reason, name)
			}
		}
		p.sayInThread(channel, thread, msg)
		return
	}
	if already || sameOpen {
		return
	}
	msg := p.tr("standing.reask_again", n)
	if card != "" {
		msg += p.reaskCardLine(n, card)
		oldN := p.versionOfDigest(name, n, oldAskDigest)
		if link := p.diffLink(name, oldN, n); link != "" {
			msg += p.tr("standing.reask_diff", oldN, link)
		}
	} else if taken {
		msg += p.tr("standing.reask_taken_post", name)
	} else if reason != "" {
		msg += p.tr("standing.reask_no_card", reason, name)
	}
	p.sayInThread(channel, thread, msg)
}

// reaskReminders says the one reminder of every open consent card after min(two hours, half its life): it names the approvers the card
// was addressed to and the roles of `by:` (as roleList resolves them), with a link to the card. The claim is a row of the orders
// table, so a restart keeps the state and two nodes say it once. A pressed, closed or expired card, or a digest already agreed,
// says nothing.
func (p *Plugin) reaskReminders(now int64) {
	orders, err := p.store.OpenOrders(now)
	if err != nil {
		p.logf("the reminder of the standing cards could not read the open orders: %v", err)
		return
	}
	for _, o := range orders {
		if o.Kind != OrderStandingAsk {
			continue
		}
		card, err := p.store.StandingCardByKey(o.Card)
		if err != nil {
			if errors.Is(err, ErrNotFound) { // closed or pressed, or its card row is not inserted yet (the order goes first)
				if now-o.At < reaskCardGrace {
					continue // a young order: the next tick looks again
				}
				_ = p.store.FinishOrder(o.Card, now)
			}
			continue
		}
		end := p.standingCardEnds(card)
		if card.Playbook != o.Target || card.State != "on" || now >= end {
			_ = p.store.FinishOrder(o.Card, now)
			continue
		}
		due := o.At + reaskRemindAfter
		if half := o.At + (end-o.At)/2; half < due {
			due = half // a card that lives less than four hours is reminded at half its life
		}
		if now < due {
			continue
		}
		st, err := p.store.Standings(card.Playbook)
		if err != nil {
			continue // a read that failed says nothing: the next tick tries again
		}
		if standingCurrent(st, card.Digest, now) != nil { // the digest is agreed: no reminder
			_ = p.store.FinishOrder(o.Card, now)
			continue
		}
		// one reminder per card: the claim row stays open longer than any card can live, so AddOrder refuses a second claim now and at
		// every later tick (and on another node)
		claim := Order{Card: "remind:" + o.Card, Kind: OrderStandingRemind, Target: o.Card, By: "ai-playbooks", At: now, ExpiresAt: now + maxCardTTL}
		if err := p.store.AddOrder(claim); err != nil {
			if !errors.Is(err, ErrOrderOpen) {
				p.logf("%s: the reminder of card %s was not claimed: %v", card.Playbook, o.Card, err)
			}
			continue
		}
		meta := standingAskOf(o)
		var tokens []string
		seenTok := map[string]bool{}
		add := func(t, key string) {
			t = strings.TrimSpace(t)
			if t == "" || seenTok[strings.ToLower(key)] {
				return
			}
			seenTok[strings.ToLower(key)] = true
			tokens = append(tokens, t)
		}
		owner, _ := p.store.Owner(card.Playbook)
		book := p.actorBookOf(owner)
		for _, login := range meta.To {
			if l := strings.ToLower(strings.TrimSpace(login)); loginShape.MatchString(l) && !isIn(l, "all", "here", "channel") {
				add(book.loginMention(login), l)
			}
		}
		for _, tok := range p.roleList(owner, meta.By) {
			add(tok, strings.TrimPrefix(tok, "@"))
		}
		msg := strings.Join(tokens, " ")
		if msg != "" {
			msg += " "
		}
		msg += p.tr("standing.reask_reminder", card.Playbook, meta.Version)
		msg = withLink(msg, p.permalink(card.Card))
		p.sayInThread(card.Channel, card.Thread, msg)
	}
}
