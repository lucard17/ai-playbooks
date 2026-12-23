package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
)

// The go card (design.md, Decision 18): the plugin's own bot orders a card of the edge in the run's thread, addressed to the accounts that are
// on `Approvers:` and on Confirmers; the first valid `yes` of one of them starts the run, a valid `no` that came first declines it, and a
// press that is not valid is answered on the card. The press is read from the card (the edge's press record, a post or an entry of the
// card's own list), never from a page or a route that could carry a start by itself.

const maxFreshGoCards = 3 // fresh cards ordered after refused presses, per run; a further refusal is told to the requester in the thread

// goLine is the one line of the go card's command block: the run, the playbook, the version, the digest and the values in clear (a
// secret masked) after the hash that covers them all.
func goLine(run, name string, version int, digest string, values map[string]string) string {
	return fmt.Sprintf("start run %s of %s version %d digest %s values %s {%s}", run, name, version, digest, valuesHash(values), valuesLine(maskSecrets(values)))
}

func goDo(run, name string, version int) string {
	return fmt.Sprintf("start run %s of %s, version %d", run, name, version)
}

func goTitled(rest, run, name string, version int) bool {
	title, _, _ := strings.Cut(rest, "\n")
	return title == "🛡 **Confirm: "+goDo(run, name, version)+"**"
}

// CardOrder is what the plugin asks the edge to draw: a confirmation card in a thread (ai-most's description of an action, `spec`),
// addressed to `To` (who may press it) and telling `Mention`.
type CardOrder struct {
	Channel, Root string
	TeamID        string
	ID            string
	Kind          string // "" or "confirm": a confirmation card; "ask": a question card (D63, the term ladder)
	Q             string // the question id of an ask card
	Spec          map[string]any
	To, Mention   []string
	TTL           int  // seconds the card can be pressed
	Agreement     bool // an agreement card: with no TTL of its own it lives CardTTLHours; any other card always names its own
}

// Orderer asks the edge for a card and for the closing of one. The production Orderer is the plugin's bot posting a card request into its
// direct message with the edge account and calling `/agent card` (design.md, Decision 15); tests put a fake in its place.
type Orderer interface {
	Order(o CardOrder) (card string, err error)
	Close(card string) error
}

type edgeOrderer struct{ p *Plugin }

const cardRequestText = "🗂 card request — the edge draws it"

func (e edgeOrderer) request(kind string, body map[string]any, team string) (string, error) {
	p := e.p
	bot, err := p.botUserID()
	if err != nil {
		return "", err
	}
	edge := p.edgeID()
	if edge == "" {
		return "", errors.New("the plugin does not know ai-most's edge account (the plugin setting EdgeAccount)")
	}
	dm, appErr := p.API.GetDirectChannel(bot, edge)
	if appErr != nil {
		return "", appErr
	}
	prefix := p.settings().PropsPrefix
	body["kind"] = kind
	req := &model.Post{UserId: bot, ChannelId: dm.Id, Message: cardRequestText}
	req.AddProp(prefix+"_card_request", body)
	made, appErr := p.API.CreatePost(req)
	if appErr != nil {
		return "", appErr
	}
	defer p.API.DeletePost(made.Id) // the edge serves a request once: it is no use after the answer
	resp, err := p.API.ExecuteSlashCommand(&model.CommandArgs{UserId: bot, ChannelId: dm.Id, TeamId: team, Command: "/agent card " + made.Id})
	if err != nil {
		return "", err
	}
	text := ""
	if resp != nil {
		text = strings.TrimSpace(resp.Text)
	}
	if id, ok := strings.CutPrefix(text, "card "); ok && id != "" && !strings.ContainsAny(id, " \n") {
		return id, nil
	}
	if why, ok := strings.CutPrefix(text, "refused: "); ok {
		return "", errors.New("the edge refused: " + why)
	}
	return "", errors.New("the edge did not answer — nothing to press")
}

func (e edgeOrderer) Order(o CardOrder) (string, error) {
	place := map[string]any{"channel_id": o.Channel}
	if o.Root != "" {
		place["root_id"] = o.Root
	}
	if o.Kind == "ask" {
		spec := make(map[string]any, len(o.Spec)+2)
		for k, v := range o.Spec {
			spec[k] = v
		}
		spec["to"], spec["mention"] = o.To, o.Mention
		return e.request("ask", map[string]any{"q": o.Q, "spec": spec, "to": o.To, "mention": o.Mention, "place": place, "ask_button": false}, o.TeamID)
	}
	return e.request("confirm", map[string]any{"id": o.ID, "spec": o.Spec, "to": o.To, "mention": o.Mention, "place": place}, o.TeamID)
}

func (e edgeOrderer) Close(card string) error {
	_, err := e.request("close", map[string]any{"card": card}, "")
	return err
}

// The life of a card (ai-most's confirm `ttl`): the edge closes a card without a spec ttl in 15 minutes, so every card the plugin orders
// names its own: a go card and a stand card live as long as their run waits (GoWithin, or the step's own within), an agreement card
// as long as CardTTLHours says.
const (
	defaultCardTTLHours = 2
	maxCardTTLHours     = 168 // ai-most allows a week at most
	maxCardTTL          = maxCardTTLHours * 3600
)

// cardTTL is the seconds an agreement card can be pressed: the CardTTLHours setting if it is a whole number from 1 to 168, else two hours.
func (p *Plugin) cardTTL() int {
	h, err := strconv.Atoi(strings.TrimSpace(p.settings().CardTTLHours))
	if err != nil || h < 1 || h > maxCardTTLHours {
		h = defaultCardTTLHours
	}
	return h * 3600
}

// ttlOrderer puts the card's life into the spec of every order, whoever draws the card: the order's own, else the agreement card's,
// and never less than a second or more than a week (ai-most refuses a ttl outside that).
type ttlOrderer struct {
	Orderer
	ttl int
}

func (t ttlOrderer) Order(o CardOrder) (string, error) {
	spec := make(map[string]any, len(o.Spec)+1)
	for k, v := range o.Spec {
		spec[k] = v
	}
	ttl := o.TTL
	if ttl <= 0 && o.Agreement {
		ttl = t.ttl
	} else if ttl <= 0 { // a go card or a stand card never takes the agreement card's life
		ttl = int(defaultGoWithin / time.Second)
	}
	spec["ttl"] = min(ttl, maxCardTTL)
	o.Spec = spec
	return t.Orderer.Order(o)
}

// orderer is the Orderer in use: a test's, or the edge's; either way it names the card's life.
func (p *Plugin) orderer() Orderer {
	var o Orderer = edgeOrderer{p}
	if p.cards != nil {
		o = p.cards
	}
	return ttlOrderer{o, p.cardTTL()}
}

// botUserID is the plugin's own bot, made at activation and, failing that, again on first use. A failure is kept (botError) and logged at
// most once a minute, so a caller that swallows the error still leaves a line in the server's log.
func (p *Plugin) botUserID() (string, error) {
	p.botMu.Lock()
	defer p.botMu.Unlock()
	if p.botID != "" {
		return p.botID, nil
	}
	p.botTriedAt = p.now()
	id, err := p.API.EnsureBotUser(&model.Bot{Username: "ai-playbooks", DisplayName: "ai-playbooks", Description: "Runs of agreed playbooks: asks for the go, mentions the next actor."})
	if err != nil {
		p.botErr = err.Error()
		if now := p.now(); now.Sub(p.botLoggedAt) >= time.Minute {
			p.botLoggedAt = now
			p.API.LogError("ai-playbooks: the plugin's bot could not be made: " + p.botErr)
		}
		return "", fmt.Errorf("the plugin's bot could not be made: %w", err)
	}
	p.botID, p.botErr = id, ""
	return id, nil
}

// botState is what the health request says of the bot: "ok" or "missing", and the last error's text (empty when ok), read in one look
// from what is stored. It never makes the bot: the retry is the clock tick's (retryBot) and the lazy path's.
func (p *Plugin) botState() (state, why string) {
	p.botMu.Lock()
	defer p.botMu.Unlock()
	if p.botID != "" {
		return "ok", ""
	}
	return "missing", p.botErr
}

// botRetryEvery is the least gap between two tries of the clock tick to make a missing bot.
const botRetryEvery = 30 * time.Second

// retryBot is the clock tick's try at a missing bot, at most every botRetryEvery.
func (p *Plugin) retryBot() {
	p.botMu.Lock()
	skip := p.botID != "" || p.now().Sub(p.botTriedAt) < botRetryEvery
	p.botMu.Unlock()
	if skip {
		return
	}
	if id, err := p.botUserID(); err == nil {
		p.logInfo("ai-playbooks: the plugin's bot is ready, id " + id)
	}
}

func (p *Plugin) logInfo(msg string) {
	if p.API != nil {
		p.API.LogInfo(msg)
	}
}

func (p *Plugin) logf(format string, a ...any) {
	if p.API != nil {
		p.API.LogWarn(fmt.Sprintf(format, a...))
	}
}

// say posts into a run's thread as the plugin's bot (nothing when the run has none).
func (p *Plugin) say(run Run, msg string, extra ...string) {
	msg = p.withRun(run, msg, extra...)
	bot, err := p.botUserID()
	if err != nil || run.Channel == "" {
		p.logf("run %s: %q was not posted: %v", run.ID, clip(msg, 60), err)
		return
	}
	if _, appErr := p.API.CreatePost(&model.Post{UserId: bot, ChannelId: run.Channel, RootId: run.Thread, Message: msg}); appErr != nil {
		p.logf("run %s: a post failed: %v", run.ID, appErr)
	}
}

// tell tells a person in the run's thread (tellPerson): the plugin never writes to a person in a direct message.
func (p *Plugin) tell(run Run, userID, msg string) {
	if err := p.tellPerson(run, userID, msg); err != nil {
		p.logf("run %s: the notice for %s was not posted: %v", run.ID, userID, err)
	}
}

func newConfirmID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// stamp is a journal line of the plugin's own: a run-level event (it names no step, so no fold reads it).
func stamp(ev, by, value, why, record string, sentBy string) RunEvent {
	now := float64(time.Now().UnixMilli()) / 1000
	return RunEvent{T: time.Unix(int64(now), 0).Format("2006-01-02T15:04:05-0700"), TS: now, Ev: ev, By: by, Value: value, Why: clip(why, maxRunLong),
		Record: record, Via: "plugin", Origin: OriginPlugin, SentBy: sentBy}
}

// goAddressees are the logins the go card is addressed to: the playbook's approvers that the server's Confirmers allow.
func (p *Plugin) goAddressees(v Version, owner string) ([]string, *refusal) {
	approvers := p.approvers(v, owner)
	ids, set, why := p.confirmerIDs()
	if why != nil {
		return nil, why
	}
	var out []string
	for login := range approvers {
		if set {
			u, appErr := p.API.GetUserByUsername(login)
			if appErr != nil || u == nil || !ids[u.Id] {
				continue
			}
		}
		out = append(out, login)
	}
	sortStrings(out)
	return out, nil
}

// goSpec is the description of the action the go card asks for (ai-most's confirm_spec): the command block is the one line the press
// is read against.
func goSpec(run Run, name, requesterLogin, goal, line, link string) map[string]any {
	why := fmt.Sprintf("@%s asks for run %s of %s (%s).", requesterLogin, run.ID, name, run.Trigger)
	if goal != "" {
		why += " — " + goal
	}
	why = whyWithLink(why, link, "Read what it does first:")
	return map[string]any{
		"do":  goDo(run.ID, name, run.Version),
		"why": why,
		"steps": []string{"Press ✅ if this run may start now, ❌ if not.",
			"The plugin checks your press on the server and starts the run, or declines it.",
			"The first actor is mentioned in this thread when the run starts."},
		"keeps":    "Nothing starts before the press; a newer version of the playbook before it makes this card stale and no run starts from it.",
		"rollback": "Nothing to undo before the start; once started the run stops at any step with its stop verb.",
		"commands": []string{line},
	}
}

// runCtx is what a run's cards and checks read about its pinned version.
type runCtx struct {
	run     Run
	owner   string
	vi      *verInfo
	plan    *Plan
	text    string
	version Version
}

func (p *Plugin) runCtxOf(run Run) (*runCtx, error) {
	owner, err := p.store.Owner(run.Playbook)
	if err != nil {
		return nil, err
	}
	v, err := p.store.Version(run.Playbook, run.Version)
	if err != nil {
		return nil, err
	}
	vi, err := p.verInfo(v)
	if err != nil {
		return nil, err
	}
	rc := &runCtx{run: run, owner: owner, vi: vi, version: v}
	if run.Values != nil {
		var bad string
		if rc.plan, rc.text, bad = vi.valuesPlan(run.Playbook, run.Trigger, run.Values); bad != "" {
			return nil, errors.New(bad)
		}
	} else if vi.plan != nil {
		rc.plan, rc.text = vi.plan, v.Text
	} else {
		return nil, errors.New("the playbook of the version cannot be read")
	}
	return rc, nil
}

// orderGo asks the edge for the go card of a run that waits for it (GoCard is `old`: "" for the first, the card that was refused or
// closed for a fresh one) and keeps the card's id on the run; a run that has moved on meanwhile gets its new card closed.
func (p *Plugin) orderGo(runID, old string) { _ = p.orderGoErr(runID, old, true) }

// orderGoErr is orderGo that says whether the card was ordered: nil when it was, or when the run no longer waits for one; an error when the
// edge or the storage failed (the clock of a held card tries again at the next tick). say: a failure is said in the run's thread.
func (p *Plugin) orderGoErr(runID, old string, say bool) error {
	run, err := p.store.Run(runID)
	if err != nil || run.Phase != PhaseRequested || run.GoCard != old {
		return nil
	}
	rc, err := p.runCtxOf(run)
	if err != nil {
		p.logf("run %s: no go card: %v", runID, err)
		return err
	}
	to, bad := p.goAddressees(rc.version, rc.owner)
	if bad != nil || len(to) == 0 {
		p.tell(run, run.StartedBy, fmt.Sprintf("Run %s of %s waits for a go, but nobody can press its card: the approvers are not among the confirmers of this server.", run.ID, run.Playbook))
		return nil
	}
	ch, appErr := p.API.GetChannel(run.Channel)
	team := ""
	if appErr == nil && ch != nil {
		team = ch.TeamId
	}
	line := goLine(run.ID, run.Playbook, run.Version, rc.vi.digest, run.Values)
	cid := newConfirmID()
	card, err := p.orderer().Order(CardOrder{Channel: run.Channel, Root: run.Thread, TeamID: team, ID: cid,
		Spec: goSpec(run, run.Playbook, run.RequestedBy, rc.plan.Goal, line, p.runLink(run.ID)), To: to, Mention: to,
		TTL: int(p.clockSettings().forPlan(rc.plan).GoWithin / time.Second)})
	if err != nil {
		if say {
			p.say(run, "The go card could not be drawn: "+err.Error()+". Nothing starts; ask for the run again.")
		}
		return err
	}
	lost := false
	_, _, err = p.store.Transit(runID, "", p.now().Unix(), func(ctx TransitCtx) (Transition, error) {
		if ctx.Run.Phase != PhaseRequested || ctx.Run.GoCard != old {
			lost = true
			return Transition{}, nil
		}
		next := ctx.Run
		next.GoCard = card
		set, now := p.clockSettings().forPlan(rc.plan), p.now().Unix()
		clocks := []Clock{{Kind: ClockGoRemind, Performer: card, N: 1, DueAt: now + int64(set.RemindEvery/time.Second)},
			{Kind: ClockGoLapse, DueAt: now + int64(set.GoWithin/time.Second)}}
		return Transition{Events: []RunEvent{stamp("go-ordered", "ai-playbooks", card, "", "", "")}, Next: &next, Clocks: clocks}, nil
	})
	if err != nil || lost {
		_ = p.orderer().Close(card)
	}
	return err
}

// goPress is the press on a go card, read from the edge's record of it.
func (p *Plugin) goPress(card, record string) { p.goPressFollowing(card, record, true) }

// goPressFollowing reads a press; when it is refused only because someone who may give the go pressed the other way earlier, that
// earlier press is read first (once): the first valid press decides the card, whatever order the edge's records reach the plugin in.
func (p *Plugin) goPressFollowing(card, record string, follow bool) {
	run, err := p.store.RunOfGoCard(card)
	if err != nil || run.Phase != PhaseRequested || run.Authority != AuthorityPlugin {
		return
	}
	edge := p.edgeID()
	if edge == "" {
		return
	}
	press, _, _, why := p.pressRecord(record, edge, p.settings().PropsPrefix)
	if why != nil || strProp(press, "post") != card {
		return
	}
	answer := strProp(press, "answer")
	if answer != "yes" && answer != "no" {
		return
	}
	evs, err := p.store.RunEvents(run.ID)
	if err != nil {
		return
	}
	for _, e := range evs {
		if e.Record == record {
			return // this press was read already
		}
	}
	rc, err := p.runCtxOf(run)
	if err != nil {
		return
	}
	bot, err := p.botUserID()
	if err != nil {
		return
	}
	approvers := p.approvers(rc.version, rc.owner)
	pid, login, _, bad := p.checkEdgeRecord(edgeCheck{record: record, answer: answer, owner: rc.owner, denied: "the go",
		line:        goLine(run.ID, run.Playbook, run.Version, rc.vi.digest, run.Values),
		titled:      func(rest string) bool { return goTitled(rest, run.ID, run.Playbook, run.Version) },
		titleHint:   fmt.Sprintf("%q", "🛡 **Confirm: "+goDo(run.ID, run.Playbook, run.Version)+"**"),
		requesterOK: func(id string) bool { return id == bot },
		eligible:    func(id, l string) bool { return approvers[strings.ToLower(l)] && p.mayGive(approvers, id, l) == nil }})
	if bad == nil {
		bad = p.mayGive(approvers, pid, login)
	}
	if bad != nil {
		if bad.earlier != "" && follow {
			p.goPressFollowing(card, bad.earlier, false)
			if r, err := p.store.Run(run.ID); err == nil && r.Phase != PhaseRequested {
				return
			}
		}
		p.goRefused(run, record, bad.msg)
		return
	}
	p.begin(run.ID, beginHow{by: login, record: record, card: card, answer: answer})
}

// goRefused answers a press the plugin does not take: on the card, then a fresh card (at most maxFreshGoCards per run) or, past that, a
// mention of the person who asked, in a new post of the thread (D41 of docs/decisions.md).
func (p *Plugin) goRefused(run Run, record, why string) {
	fresh := false
	_, _, err := p.store.Transit(run.ID, "", p.now().Unix(), func(ctx TransitCtx) (Transition, error) {
		refusals := 0 // the fresh cards of a run are paid for by refusals, not by the re-orders a stale version makes
		for _, e := range ctx.Events {
			if e.Ev == "go-refused" && e.Record == record {
				return Transition{}, MarkDup{}
			}
			if e.Ev == "go-refused" {
				refusals++
			}
		}
		if ctx.Run.Phase != PhaseRequested || ctx.Run.GoCard != run.GoCard {
			return Transition{}, MarkDup{}
		}
		fresh = refusals < maxFreshGoCards
		next := ctx.Run
		if fresh {
			next.GoCard = ""
		}
		return Transition{Events: []RunEvent{stamp("go-refused", "ai-playbooks", run.GoCard, why, record, "")}, Next: &next,
			Cancel: []ClockCancel{{Kind: ClockGoRemind}}}, nil
	})
	if err != nil {
		return
	}
	if fresh { // a fresh card is ordered; past the limit of them the person who asked is told instead, below
		p.say(run, "That press was not taken: "+why)
		_ = p.orderer().Close(run.GoCard)
		p.orderGo(run.ID, "")
		return
	}
	p.tell(run, run.StartedBy, fmt.Sprintf("A press on the go card of run %s was refused (%s). No more cards are ordered for it.", run.ID, why))
}

// beginHow says what starts or declines a run: a press (by, record, card, answer) or the plan's own `Go: none`.
type beginHow struct {
	by, record, card, answer string
}

// begin moves a run that waits for its go: a `yes` starts it (at once, or into the queue while its lock is held), a `no` declines it,
// and a press for a version that no longer stands closes the card as stale. The decision and its writes are one step per run and lock.
func (p *Plugin) begin(runID string, how beginHow) {
	run, err := p.store.Run(runID)
	if err != nil {
		return
	}
	pinned, err := p.versionInfoOf(run.Playbook, run.Version)
	if err != nil {
		return
	}
	vs, _ := p.store.Versions(run.Playbook)
	latest := len(vs)
	var newest *verInfo
	if latest != run.Version {
		if newest, err = p.versionInfoOf(run.Playbook, latest); err != nil {
			return
		}
	}
	env, envErr := p.clockEnvOf(run) // what the clocks of the run read, loaded before its lock is taken
	if envErr != nil {
		p.logf("run %s: its clocks cannot start now: %v", runID, envErr)
	}
	var outcome string
	var staleCard string
	var readied []string
	var stood *Notice
	archived := p.archivedNow(run.Playbook) // a yes (or a `Go: none`) of an archived playbook starts nothing; a no still declines (it is decided first)
	got, _, err := p.store.Transit(runID, run.Lock, p.now().Unix(), func(ctx TransitCtx) (Transition, error) {
		r := ctx.Run
		if r.Phase != PhaseRequested {
			return Transition{}, MarkDup{}
		}
		for _, e := range ctx.Events {
			if how.record != "" && e.Record == how.record {
				return Transition{}, MarkDup{}
			}
		}
		next := r
		pressed := stamp("go-pressed", how.by, how.card, how.answer, how.record, "")
		goClocks := []ClockCancel{{Kind: ClockGoRemind}, {Kind: ClockGoLapse}} // a press, a decline and a lapse end the clocks of the card
		if how.answer == "no" {
			next.Phase, next.GoBy, next.GoAt = PhaseDeclined, how.by, p.now().Unix()
			pressed.Ev = "go-declined"
			outcome = "declined"
			return Transition{Events: []RunEvent{pressed}, Next: &next, Cancel: goClocks}, nil
		}
		if archived { // the playbook was archived after the run was asked for (Decision 42): the go is refused, the run waits to be cancelled or for the return
			staleCard, outcome = r.GoCard, "archived"
			next.GoCard = ""
			return Transition{Events: []RunEvent{stamp("go-refused", how.by, r.GoCard, "the playbook is archived: its runs do not begin", how.record, "")}, Next: &next, Cancel: goClocks}, nil
		}
		if !(r.Version == latest && runCurrent(pinned, latest, r, ctx.Agreements, ctx.Standings, ctx.Grants, p.now().Unix())) {
			// the agreement moved between the request and the go (a press, or the plan's own Go: none): nothing started
			staleCard, outcome = r.GoCard, "stale"
			next.GoCard = ""
			ev := stamp("go-stale", how.by, r.GoCard, fmt.Sprintf("version %d is in force, the run was pinned to %d", latest, r.Version), how.record, "")
			if newest != nil {
				if plan, _, bad := newest.valuesPlan(r.Playbook, r.Trigger, r.Values); bad != "" || plan == nil || planProblems(plan) != "" {
					next.Phase = PhaseDeclined
					ev.Why = clip("the values of the run are outside the bounds of version "+fmt.Sprint(latest)+": "+bad, maxRunLong)
					outcome = "declined"
				} else {
					next.Version, next.Digest, next.Lock = latest, newest.digest, plan.Lock
					if runCurrent(newest, latest, r, ctx.Agreements, ctx.Standings, ctx.Grants, p.now().Unix()) {
						outcome = "stale-fresh"
					}
				}
			}
			return Transition{Events: []RunEvent{ev}, Next: &next, Cancel: goClocks}, nil
		}
		next.GoBy, next.GoAt = how.by, p.now().Unix()
		evs := []RunEvent{}
		if how.card != "" {
			evs = append(evs, pressed)
		} else {
			// a run that needs no go card (Go: none, or a concept's `autorun go: none`) says so in its journal: under which
			// standing agreement it began, when it is a concept's (D63)
			pressed.Why = "no go card (Go: none)"
			if r.Trigger == "autorun" && pinned.hasBlock && pinned.block != nil && pinned.block.Go == "none" {
				if cur := standingCurrent(ctx.Standings, pinned.conceptDigest, p.now().Unix()); cur != nil {
					termPart := "no term"
					if cur.TermSecs > 0 {
						termPart = fmt.Sprintf("term %s, until %s", standingTermLabel(pinned, cur), time.Unix(cur.Until, 0).UTC().Format("2006-01-02 15:04 UTC"))
					}
					pressed.Why = fmt.Sprintf("no go card (autorun go: none): the standing agreement #%d given by @%s (%s)", cur.ID, cur.GivenBy, termPart)
				} else if r.GrantID > 0 {
					if g := grantByID(ctx.Grants, r.GrantID); g != nil && grantState(*g, p.now().Unix()) == "active" {
						pressed.Why = fmt.Sprintf("no go card (autorun go: none): the grant #%d given by @%s (term %s, until %s)", g.ID, g.GivenBy,
							grantTermLabel(*g), time.Unix(g.Until, 0).UTC().Format("2006-01-02 15:04 UTC"))
					} else {
						pressed.Why = "no go card (autorun go: none)"
					}
				} else {
					pressed.Why = "no go card (autorun go: none)"
				}
			}
			evs = append(evs, pressed)
		}
		tr := Transition{Cancel: goClocks}
		if r.Lock != "" && (len(ctx.Holders) > 0 || len(ctx.Queue) > 0) {
			next.Phase, next.QueuedAt = PhaseQueued, queuePlace(ctx.Queue)
			evs = append(evs, stamp("run-queued", "ai-playbooks", fmt.Sprint(len(ctx.Holders)+len(ctx.Queue)+1), "the lock "+r.Lock+" is held", "", ""))
			outcome = "queued"
		} else {
			next.Phase = PhaseRunning
			evs = append(evs, stamp("run-started", "ai-playbooks", how.by, "", "", ""))
			outcome = "started"
			if env != nil { // the rows the steps need, the steps that are ready, a window that has passed
				rc := env.recon(next, append(append([]RunEvent(nil), ctx.Events...), evs...), ctx.Clocks)
				rc.reconcile()
				evs = append(evs, rc.add...)
				next, readied, stood = rc.run, rc.readied, rc.stood
				tr.Clocks, tr.Cancel = rc.clocks, append(tr.Cancel, rc.cancel...)
			}
		}
		tr.Events, tr.Next = evs, &next
		return tr, nil
	})
	var dup MarkDup
	if err != nil && !errors.As(err, &dup) {
		p.logf("run %s: begin failed: %v", runID, err)
		return
	}
	if err != nil {
		return
	}
	switch outcome {
	case "started":
		p.announce(got, how.by, readied, env != nil)
		p.deliverNow(got, stood)
	case "queued":
		p.say(got, fmt.Sprintf("Run %s waits for the lock %s: it starts when the run before it is final.", got.ID, got.Lock))
		p.promote(got.Lock) // the lock may have been freed between the look and the queue: nothing else would advance it before the clocks do
	case "declined":
		p.tell(got, got.StartedBy, fmt.Sprintf("Run %s of %s was declined by @%s.", got.ID, got.Playbook, how.by)) // one post: it names who declined and mentions who asked
	case "archived":
		if staleCard != "" {
			_ = p.orderer().Close(staleCard)
		}
		p.say(got, fmt.Sprintf("Run %s was not started: %s is archived and its runs do not begin. Cancel the run (aipb playbook cancel %s --why \"…\"), or bring the playbook back (aipb playbook archive %s off) and its go is asked for again.", got.ID, got.Playbook, got.ID, got.Playbook))
	case "stale", "stale-fresh":
		if staleCard != "" {
			_ = p.orderer().Close(staleCard)
		}
		p.say(got, fmt.Sprintf("Run %s was not started: version %d of %s is in force now, and the agreement it was asked for under is not. Nothing started.", got.ID, got.Version, got.Playbook))
		if outcome == "stale-fresh" {
			p.openGo(got.ID)
		} else {
			p.waitsForAgreement(got)
		}
	}
}

// versionInfoOf reads version n of a playbook as a request reads it.
func (p *Plugin) versionInfoOf(name string, n int) (*verInfo, error) {
	v, err := p.store.Version(name, n)
	if err != nil {
		return nil, err
	}
	return p.verInfo(v)
}

// waitsForAgreement tells the approvers and the requester, in one post, which part is to be agreed first.
func (p *Plugin) waitsForAgreement(run Run) {
	vi, err := p.versionInfoOf(run.Playbook, run.Version)
	if err != nil {
		return
	}
	owner, _ := p.store.Owner(run.Playbook)
	v, _ := p.store.Version(run.Playbook, run.Version)
	var who []string
	for a := range p.approvers(v, owner) {
		who = append(who, "@"+a)
	}
	sortStrings(who)
	p.say(run, fmt.Sprintf("Run %s of %s waits for agreement since the request; no go card is ordered until it is current. %s: the person agrees to %s", run.ID, run.Playbook,
		strings.Join(append(who, "@"+run.RequestedBy), " "), vi.waitsFor(run.Playbook)), p.playbookLink(run.Playbook))
}

// announce says in the thread that the run started and mentions the actors of the steps that are ready (design.md, Decision 6: a post of
// the plugin's bot reaches an agent only when it mentions that agent's bot).
func (p *Plugin) announce(run Run, by string, only []string, restrict bool) {
	evs, err := p.store.RunEvents(run.ID)
	if err != nil {
		return
	}
	steps, digest, err := p.runPlan(run)
	if err != nil {
		return
	}
	f := FoldRun(steps, foldRecords(evs, digest), digest)
	var ready []string
	owner, _ := p.store.Owner(run.Playbook)
	book := p.actorBookOf(owner)
	for _, s := range steps {
		n := StepNum(s)
		if f.Marks[n] != "wait" || s["kind"] == "if" || restrict && !isIn(n, only...) { // only the steps the clocks declared ready: one with a window ahead is called at its time
			continue
		}
		if !stepReady(steps, f, s) {
			continue
		}
		label := n
		if lp, ok := s["loop"].(string); ok && f.Loops[lp].Iter > 1 {
			label = fmt.Sprintf("%s (iteration %d)", n, f.Loops[lp].Iter)
		}
		line := fmt.Sprintf("step %s — %s", label, book.shown(asString(s["who"]), " or "))
		if say := asString(s["say"]); say != "" {
			line += ": " + say
		}
		ready = append(ready, line)
	}
	msg := fmt.Sprintf("Run %s of %s started", run.ID, run.Playbook)
	if by != "" {
		msg += " on the go of @" + by
	}
	msg += "."
	if len(ready) > 0 {
		msg += " Ready now:\n- " + strings.Join(ready, "\n- ") + "\n" + startHint(run)
	}
	p.say(run, msg)
}

// promote starts the run that waits first for a lock when the lock is free and its agreement is still current; a run whose agreement is no
// longer current goes back to `requested` (the lock passes to the next queued run, and the approvers are told).
func (p *Plugin) promote(lock string) {
	if lock == "" {
		return
	}
	for guard := 0; guard < maxRunsOf; guard++ {
		runs, err := p.store.LockRuns(lock)
		if err != nil {
			p.logf("lock %s: the next run could not be looked for, the next tick tries again: %v", lock, err) // the tick promotes every queue again
			return
		}
		var head *Run
		for i := range runs {
			if runs[i].Phase == PhaseRunning || runs[i].Phase == PhaseStood { // a run that stands holds its lock
				return
			}
			if head == nil && runs[i].Phase == PhaseQueued {
				head = &runs[i]
			}
		}
		if head == nil {
			return
		}
		pinned, err := p.versionInfoOf(head.Playbook, head.Version)
		if err != nil {
			p.logf("lock %s: run %s could not be started, the next tick tries again: %v", lock, head.ID, err)
			return
		}
		vs, _ := p.store.Versions(head.Playbook)
		latest := len(vs)
		started := false
		archived := p.archivedNow(head.Playbook)
		env, envErr := p.clockEnvOf(*head)
		if envErr != nil {
			p.logf("run %s: its clocks cannot start now: %v", head.ID, envErr)
		}
		var readied []string
		var stood *Notice
		got, _, err := p.store.Transit(head.ID, lock, p.now().Unix(), func(ctx TransitCtx) (Transition, error) {
			r := ctx.Run
			if r.Phase != PhaseQueued || len(ctx.Holders) > 0 {
				return Transition{}, MarkDup{}
			}
			for _, q := range ctx.Queue {
				if q.QueuedAt < r.QueuedAt || q.QueuedAt == r.QueuedAt && q.ID < r.ID {
					return Transition{}, MarkDup{} // another run waits ahead of this one: it is promoted first
				}
			}
			next := r
			if !archived && r.Version == latest && runCurrent(pinned, latest, r, ctx.Agreements, ctx.Standings, ctx.Grants, p.now().Unix()) {
				next.Phase, next.QueuedAt = PhaseRunning, 0
				started = true
				evs := []RunEvent{stamp("run-started", "ai-playbooks", r.GoBy, "the lock "+lock+" is free", "", "")}
				tr := Transition{}
				if env != nil {
					rc := env.recon(next, append(append([]RunEvent(nil), ctx.Events...), evs...), ctx.Clocks)
					rc.reconcile()
					evs = append(evs, rc.add...)
					next, readied, stood = rc.run, rc.readied, rc.stood
					tr.Clocks, tr.Cancel = rc.clocks, rc.cancel
				}
				tr.Events, tr.Next = evs, &next
				return tr, nil
			}
			next.Phase, next.QueuedAt, next.GoCard = PhaseRequested, 0, ""
			why := "the agreement is no longer current"
			if archived {
				why = "the playbook is archived: its runs do not begin"
			}
			return Transition{Events: []RunEvent{stamp("run-unqueued", "ai-playbooks", "", why, "", "")}, Next: &next}, nil
		})
		var dup MarkDup
		if errors.As(err, &dup) {
			return
		}
		if err != nil {
			p.logf("lock %s: promote failed, the next tick tries again: %v", lock, err)
			return
		}
		if started {
			p.announce(got, got.GoBy, readied, env != nil)
			p.deliverNow(got, stood)
			return
		}
		if archived {
			p.say(got, fmt.Sprintf("Run %s waited for the lock %s, but %s is archived and its runs do not begin: it waits. Cancel it (aipb playbook cancel %s --why \"…\"), or bring the playbook back (aipb playbook archive %s off).", got.ID, lock, got.Playbook, got.ID, got.Playbook))
			continue
		}
		p.say(got, fmt.Sprintf("Run %s waited for the lock %s, but its agreement is no longer current: it waits for agreement again.", got.ID, lock))
		p.waitsForAgreement(got)
	}
}

// resumeWaiting orders the go card (or starts a `Go: none` run) of every run of the playbook that waits for an agreement, now that the
// agreement may be current: each is pinned to the version in force first.
func (p *Plugin) resumeWaiting(name string) {
	runs, err := p.store.Runs(name, 0)
	if err != nil {
		return
	}
	for _, r := range runs {
		if r.Authority == AuthorityPlugin && r.Phase == PhaseRequested && r.GoCard == "" {
			p.repinAndOpen(r.ID)
		}
	}
}

// repinAndOpen pins a run that waits for an agreement to the version in force, when that version has a current agreement and the values
// of the run are inside its bounds, and then asks for its go.
func (p *Plugin) repinAndOpen(runID string) {
	run, err := p.store.Run(runID)
	if err != nil || run.Phase != PhaseRequested || run.GoCard != "" {
		return
	}
	vs, err := p.store.Versions(run.Playbook)
	if err != nil || len(vs) == 0 {
		return
	}
	newest, err := p.verInfo(vs[len(vs)-1])
	if err != nil {
		return
	}
	plan, _, bad := newest.valuesPlan(run.Playbook, run.Trigger, run.Values)
	if bad == "" {
		bad = planProblemsOf(plan)
	}
	repinned := false
	declined := false
	got, _, err := p.store.Transit(runID, "", p.now().Unix(), func(ctx TransitCtx) (Transition, error) {
		r := ctx.Run
		if r.Phase != PhaseRequested || r.GoCard != "" || !runCurrent(newest, newest.v.N, r, ctx.Agreements, ctx.Standings, ctx.Grants, p.now().Unix()) {
			return Transition{}, MarkDup{}
		}
		next := r
		if bad != "" {
			next.Phase = PhaseDeclined
			declined = true
			return Transition{Events: []RunEvent{stamp("go-declined", "ai-playbooks", "", "the values of the run are outside the bounds of version "+fmt.Sprint(newest.v.N)+": "+bad, "", "")}, Next: &next,
				Cancel: []ClockCancel{{Kind: ClockGoRemind}, {Kind: ClockGoLapse}}}, nil
		}
		repinned = true
		next.Version, next.Digest, next.Lock = newest.v.N, newest.digest, plan.Lock
		return Transition{Events: []RunEvent{stamp("run-pinned", "ai-playbooks", fmt.Sprint(newest.v.N), "", "", "")}, Next: &next}, nil
	})
	if err != nil {
		return
	}
	if declined {
		p.tell(got, got.StartedBy, "Run "+got.ID+" of "+got.Playbook+" was declined: "+bad)
		return
	}
	if repinned {
		p.openGo(got.ID)
	}
}

func planProblemsOf(plan *Plan) string {
	if plan == nil {
		return "the playbook cannot be read"
	}
	return planProblems(plan)
}

// openGo is what a run does once its version has a current agreement: a plan with `Go: none` (or an autorun run of a concept whose
// `autorun:` block says `go: none`) goes to running (or the queue) at once, any other asks the approvers on a card.
func (p *Plugin) openGo(runID string) {
	run, err := p.store.Run(runID)
	if err != nil || run.Phase != PhaseRequested || run.GoCard != "" {
		return
	}
	rc, err := p.runCtxOf(run)
	if err != nil {
		p.logf("run %s: %v", runID, err)
		return
	}
	if effectiveGo(run.Trigger, rc.plan, rc.vi) == "none" {
		p.begin(runID, beginHow{by: run.RequestedBy})
		return
	}
	// a request that comes in the quiet hours waits for the morning unless the plan allows a night go: its card is ordered at their end
	if in, end := p.clockSettings().Quiet.At(p.now().Unix()); in && !rc.plan.NightGo() {
		held := false
		_, _, err := p.store.Transit(runID, "", p.now().Unix(), func(ctx TransitCtx) (Transition, error) {
			if ctx.Run.Phase != PhaseRequested || ctx.Run.GoCard != "" {
				return Transition{}, MarkDup{}
			}
			held = true
			ev := stamp("go-held", "ai-playbooks", strconv.FormatInt(end, 10), "the go card waits for the end of the quiet hours", "", "")
			return Transition{Events: []RunEvent{ev}, Clocks: []Clock{{Kind: ClockGoCard, DueAt: end}}}, nil
		})
		if err == nil && held {
			p.say(run, fmt.Sprintf("Run %s waits for the morning: its go card is held until the end of the quiet hours, %s (nobody is woken at night; a playbook that allows it says `Night: go`).",
				run.ID, time.Unix(end, 0).UTC().Format("15:04 MST on 2 Jan")))
		}
		return
	}
	p.orderGo(runID, "")
}

// MessageHasBeenPosted reads a press on a go card: the edge writes each press as a post of its own account in the card's thread.
func (p *Plugin) MessageHasBeenPosted(_ *plugin.Context, post *model.Post) {
	if p.store == nil || post == nil || len(post.Props) == 0 { // every post of the server comes by: most have no props at all
		return
	}
	edge := p.edgeID()
	if edge == "" || post.UserId != edge {
		return
	}
	if press := mapProp(post, p.settings().PropsPrefix+"_press"); press != nil {
		p.cardPress(strProp(press, "post"), post.Id)
	}
}

// cardPress reads a press on a card of a run: the go card, the card of a run that stands, a card of a playbook's standing
// agreement (D63) or a card of a grant of a set of playbooks (D64).
func (p *Plugin) cardPress(card, record string) {
	if p.agreePress(card, record) || p.reagreePress(card, record) || p.orderPress(card, record) {
		return
	}
	if p.standingCardPress(card, record) {
		return
	}
	if p.grantCardPress(card, record) {
		return
	}
	if _, err := p.store.RunOfStandCard(card); err == nil {
		p.standPress(card, record, true)
		return
	}
	p.goPress(card, record)
}

// MessageHasBeenUpdated reads a press kept in the card's own list (ai-most with EDGE_PRESS_POSTS=off): the card is edited by the edge
// at each press, and each entry of its list is a record with the id `<card>:<n>`.
func (p *Plugin) MessageHasBeenUpdated(_ *plugin.Context, post, _ *model.Post) {
	if p.store == nil || post == nil || len(post.Props) == 0 {
		return
	}
	edge := p.edgeID()
	if edge == "" || post.UserId != edge {
		return
	}
	for i := range cardPresses(post, p.settings().PropsPrefix) {
		p.cardPress(post.Id, fmt.Sprintf("%s:%d", post.Id, i+1))
	}
}

// queuePlace is the place a run takes in the queue: the time of its press in milliseconds, and always after every run that is queued
// already, so that two presses in one millisecond keep the order they came in.
func queuePlace(queue []Run) int64 {
	at := time.Now().UnixMilli()
	for _, q := range queue {
		if q.QueuedAt >= at {
			at = q.QueuedAt + 1
		}
	}
	return at
}
