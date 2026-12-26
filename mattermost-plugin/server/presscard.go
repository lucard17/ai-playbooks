package main

import (
	"fmt"

	"github.com/mattermost/mattermost/server/public/model"
)

// pressCtx is what every press on a card shares once the edge's own checks hold: the card post, its meta, the press record and the
// plugin's bot.
type pressCtx struct {
	card, record, prefix, bot string
	press, meta               map[string]any
	post                      *model.Post
}

// pressShape is what a kind wants of the press after it has read the world: an ask card (a press of kind answer on option 1..opts
// whose spec the kind matches) or a confirmation (checked by checkEdgeRecord with the kind's line and title), and who may give.
type pressShape struct {
	ask  bool
	spec func(spec map[string]any) bool // the ask card's spec the press came on
	opts int64                          // an ask press names an option 1..opts
	// ask: the presser of the answer, the login or a refusal
	presser func(uid string) (string, *refusal)
	// confirmation: the check of the record (record and answer are filled in), and the rule on the presser after it
	confirm edgeCheck
	give    func(id, login string) *refusal
	// who is told "not among the ...", in which thread
	refusedMsg, channel, thread string
	// what an ask option chooses (nil: nothing)
	chosen func(n int64) int64
}

// pressResult is a press that passed every check: the person who gave it, the option of an ask (0 for a confirmation) and what
// that option chose.
type pressResult struct {
	login  string
	option int64
	chosen int64
}

// readPress reads a press on a card whose row the kind has found: the edge's checks, the kind's look at the world (it returns the
// shape of the press, or nil when the press is not to be acted on), the shape, the presser, the claim, and the act. The act says
// whether its write was done; when it was not, the claim is released and the same press is read again with the next event. It
// always says the card is of this kind.
func (p *Plugin) readPress(card, record string, world func(c *pressCtx) *pressShape, act func(c *pressCtx, r pressResult) bool) bool {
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
	c := &pressCtx{card: card, record: record, prefix: prefix, bot: bot, press: press, meta: meta, post: post}
	s := world(c)
	if s == nil {
		return true
	}
	var r pressResult
	if s.ask {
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
		if !s.spec(mapProp(post, prefix+"_ask")) {
			return true
		}
		n := numProp(press, "option")
		if n < 1 || n > s.opts {
			return true
		}
		r.option = n
		if s.chosen != nil {
			r.chosen = s.chosen(n)
		}
		uid := strProp(press, "user_id")
		who, why := s.presser(uid)
		if why != nil {
			p.strangerPressed(s.refusedMsg, s.channel, s.thread, record, uid, why.code, why.msg)
			return true
		}
		r.login = who
	} else {
		if strProp(meta, "kind") != "confirm" || strProp(press, "kind") != "confirm" || strProp(press, "answer") != "yes" {
			return true
		}
		if strProp(press, "id") != strProp(meta, "id") {
			return true
		}
		chk := s.confirm
		chk.record, chk.answer = record, "yes"
		chk.requesterOK = func(id string) bool { return id == bot }
		pid, who, _, why := p.checkEdgeRecord(chk)
		if why != nil {
			return true
		}
		if bad := s.give(pid, who); bad != nil {
			p.strangerPressed(s.refusedMsg, s.channel, s.thread, record, pid, bad.code, bad.msg)
			return true
		}
		r.login = who
		if s.chosen != nil {
			r.chosen = s.chosen(0)
		}
	}
	if !p.pressSaid.claim(record, p.now()) {
		return true
	}
	if !act(c, r) { // the write failed: the same press is read again with the next event
		p.pressSaid.release(record)
	}
	return true
}

// permissionPress is the part of a press on a permission's card that belongs to its origin: where the card stands, the look at
// the world and the act.
type permissionPress struct {
	world func(c *pressCtx) *pressShape
	act   func(c *pressCtx, r pressResult) bool
}

// permissionOrigin is the table of what differs between the two origins of a permission on a card: the lookup of the card's row.
type permissionOrigin struct {
	name   string
	lookup func(p *Plugin, card string) (permissionPress, bool)
}

// permissionOrigins is read in this order: a standing agreement's card first.
var permissionOrigins = []permissionOrigin{
	{"standing", (*Plugin).standingPressOf},
	{"grant", (*Plugin).grantPressOf},
}

// permissionCardPress reads a press on a permission's card: the consent card (confirm or ask with the term ladder), or the
// withdraw card (an ask card with keep / withdraw now, or an old confirmation card). It says whether the card is such a card.
func (p *Plugin) permissionCardPress(card, record string) bool {
	for _, o := range permissionOrigins {
		if pp, ok := o.lookup(p, card); ok {
			return p.readPress(card, record, pp.world, pp.act)
		}
	}
	return false
}

// standingPressOf finds the row of a standing agreement's card and gives its parts of a press.
func (p *Plugin) standingPressOf(card string) (permissionPress, bool) {
	row, err := p.store.StandingCardByKey(card)
	if err != nil {
		return permissionPress{}, false
	}
	var (
		vi        *verInfo
		latest    Version
		owner     string
		askOn     bool
		approvers map[string]bool
	)
	world := func(c *pressCtx) *pressShape {
		vs, err := p.store.Versions(row.Playbook)
		if err != nil || len(vs) == 0 {
			return nil
		}
		latest = vs[len(vs)-1]
		vi, err = p.verInfo(latest)
		if err != nil {
			return nil
		}
		if vi.conceptDigest != row.Digest || vi.block == nil {
			_ = p.orderer().Close(card)
			_ = p.store.DeleteStandingCard(card)
			p.sayInThread(row.Channel, row.Thread, p.tr("standing.changed"))
			return nil
		}
		owner, err = p.store.Owner(row.Playbook)
		if err != nil {
			return nil
		}
		approvers = p.approvers(latest, owner)
		askOn = row.State == "on" && vi.block.TermSecs > 0 && len(StandingTermOptions(vi.block.TermSecs, vi.block.TermLabel)) >= 2
		askOff := row.State == "off" && strProp(c.meta, "kind") == "ask"
		s := &pressShape{refusedMsg: "standing.press_refused_who", channel: row.Channel, thread: row.Thread}
		presser := func(uid string) (string, *refusal) { return p.standingPresser(uid, approvers) }
		switch {
		case askOn:
			opts := StandingTermOptions(vi.block.TermSecs, vi.block.TermLabel)
			s.ask, s.presser, s.opts = true, presser, int64(len(opts))
			s.spec = func(spec map[string]any) bool { return standingAskMatches(spec, row.Playbook, row.Digest, vi) }
			s.chosen = func(n int64) int64 {
				if n < 1 {
					return 0
				}
				return opts[n-1].Secs
			}
		case askOff:
			s.ask, s.presser, s.opts = true, presser, 2
			s.spec = func(spec map[string]any) bool { return standingWithdrawMatches(spec, row.Playbook, row.Digest) }
		default:
			state := row.State
			s.confirm = edgeCheck{line: standingLine(row.Playbook, state, row.Digest), owner: owner,
				titled:    func(rest string) bool { return standingTitled(rest, row.Playbook, state) },
				titleHint: fmt.Sprintf("%q", "🛡 **Confirm: "+standingDo(row.Playbook, state)+"**"),
				eligible:  func(id, l string) bool { return p.mayGive(approvers, id, l) == nil }}
			s.give = func(id, login string) *refusal {
				if why := p.mayGive(approvers, id, login); why != nil {
					return refuse(why.code, "%s", why.msg)
				}
				return nil
			}
		}
		return s
	}
	act := func(c *pressCtx, r pressResult) bool {
		now := p.now().Unix()
		switch row.State {
		case "on":
			return p.standingCardOn(row, vi, latest, owner, r.login, c.record, card, r.chosen, now)
		case "off":
			if r.option == 1 {
				_ = p.store.DeleteStandingCard(card)
				p.sayInThread(row.Channel, row.Thread, p.tr("standing.kept", row.Playbook, r.login))
				return true
			}
			return p.standingCardOff(row, r.login, now)
		}
		return true
	}
	return permissionPress{world, act}, true
}

// grantPressOf finds the row of a grant's card and gives its parts of a press.
func (p *Plugin) grantPressOf(card string) (permissionPress, bool) {
	row, err := p.store.GrantCardByKey(card)
	if err != nil {
		return permissionPress{}, false
	}
	var items []GrantItem
	world := func(c *pressCtx) *pressShape {
		s := &pressShape{refusedMsg: "grant.press_refused_who", channel: row.Channel, thread: row.Thread}
		if row.State == "on" {
			cur, err := p.grantSnapshot(row.Kind, row.Value)
			if err != nil {
				p.logf("grant card: the set was not read: %v", err)
				return nil
			}
			if grantSetDigest(cur) != row.SetDigest {
				_ = p.orderer().Close(card)
				_ = p.store.DeleteGrantCard(card)
				p.sayInThread(row.Channel, row.Thread, p.tr("grant.set_changed"))
				return nil
			}
			items = cur
			approvers, bad := p.grantApprovers(cur)
			if bad != nil {
				return nil
			}
			if len(StandingTermOptions(row.TermSecs, row.Term)) >= 2 {
				opts := StandingTermOptions(row.TermSecs, row.Term)
				s.ask, s.opts = true, int64(len(opts))
				s.spec = func(spec map[string]any) bool {
					return grantAskMatches(spec, row.Role, row.Kind, row.Value, row.Term, row.TermSecs, row.SetDigest)
				}
				s.presser = func(uid string) (string, *refusal) { return p.grantGiver(uid, approvers) }
				s.chosen = func(n int64) int64 {
					if n < 1 {
						return row.TermSecs
					}
					return opts[n-1].Secs
				}
				return s
			}
			s.confirm = edgeCheck{line: grantLine(row.Role, row.Kind, row.Value, row.Term, row.SetDigest),
				titled:    func(rest string) bool { return grantTitled(rest, row.Role, row.Kind, row.Value, row.Term) },
				titleHint: fmt.Sprintf("%q", "🛡 **Confirm: "+grantDo(row.Role, row.Kind, row.Value, row.Term)+"**"),
				eligible: func(id, l string) bool {
					return p.confirmed(id, l) == nil && grantMissingApprover(approvers, l) == ""
				}}
			s.give = func(id, _ string) *refusal {
				_, why := p.grantGiver(id, approvers)
				return why
			}
			s.chosen = func(int64) int64 { return row.TermSecs }
			return s
		}
		if strProp(c.meta, "kind") == "ask" {
			s.ask, s.opts = true, 2
			s.spec = func(spec map[string]any) bool {
				return grantWithdrawMatches(spec, row.Role, row.Kind, row.Value, row.GrantID)
			}
			s.presser = p.grantPresser
			return s
		}
		s.confirm = edgeCheck{line: withdrawGrantLine(row.Role, row.Kind, row.Value, row.GrantID),
			titled:    func(rest string) bool { return grantWithdrawTitled(rest, row.Role, row.Kind, row.Value, row.GrantID) },
			titleHint: fmt.Sprintf("%q", "🛡 **Confirm: "+withdrawGrantDo(row.Role, row.Kind, row.Value, row.GrantID)+"**"),
			eligible:  func(id, l string) bool { return p.confirmed(id, l) == nil }}
		s.give = func(id, login string) *refusal {
			if why := p.confirmed(id, login); why != nil {
				return refuse(why.code, "%s", why.msg)
			}
			return nil
		}
		return s
	}
	act := func(c *pressCtx, r pressResult) bool {
		now := p.now().Unix()
		if row.State == "on" {
			return p.grantCardOn(row, items, r.login, c.record, card, r.chosen, now)
		}
		if r.option == 1 {
			_ = p.store.DeleteGrantCard(card)
			p.sayInThread(row.Channel, row.Thread, p.tr("grant.kept", row.Role, row.Kind, row.Value, row.GrantID, r.login))
			return true
		}
		return p.grantCardOff(row, r.login, now)
	}
	return permissionPress{world, act}, true
}
