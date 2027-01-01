package main

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/pluginapi/cluster"
)

// The tick (design.md, Decision 22): every TickSeconds, on one node at a time, the rows that are due fire, each once, and what a firing must say is
// said; a say that failed is tried again at the next tick, from the row, and a post of a clock is never made twice.

const (
	tickKey        = "aipb_tick"
	dueBatch       = 200
	giveUpAfter    = 24 * 3600    // seconds a fired row's notice is tried for
	sweepGap       = 300          // seconds between two looks for runs that have no clocks
	clockPostProp  = "aipb_clock" // on a post of a clock: its row's id, so that a retry finds the post that was made
	clockToProp    = "aipb_to"    // on a post that tells people: their ids, so that a retry of a row tells the same ones
	freshStandCard = "stand"
)

// startClocks runs the tick on the cluster helper of the plugin API: one node at a time, spaced by TickSeconds (it is read at activation).
func (p *Plugin) startClocks() error {
	if p.schedule != nil {
		t, err := p.schedule(p)
		p.ticker = t
		return err
	}
	job, err := cluster.Schedule(p.API, tickKey, cluster.MakeWaitForInterval(p.clockSettings().TickEvery), p.Tick)
	if err != nil {
		return fmt.Errorf("ai-playbooks: the tick could not be scheduled: %w", err)
	}
	p.ticker = job
	return nil
}

// Tick is one pass of the clocks: it notes that it ran, fires what is due, delivers what a firing could not say, and starts the runs whose lock is free.
func (p *Plugin) Tick() {
	if p.store == nil || p.API == nil {
		return
	}
	p.retryBot()
	now := p.now().Unix()
	if err := p.store.NoteTick(now); err != nil {
		p.logf("the tick could not be noted: %v", err)
	}
	p.watchPass(now)
	p.reaskReminders(now)
	rows, err := p.store.DueClocks(now, dueBatch)
	if err != nil {
		p.logf("the due clocks could not be read: %v", err)
		return
	}
	for _, row := range rows {
		if row.FiredAt > 0 {
			if now-row.FiredAt > giveUpAfter { // a notice that could not be delivered for a day (the channel is gone) is not tried for ever
				p.logf("run %s: clock %d (%s) could not say what it had to say for a day: given up", row.Run, row.ID, row.Kind)
				_ = p.store.ClockPosted(row.ID, now)
				if n := noticeOf(row); n != nil && n.Way == "gocard" { // a go card nobody could order in a day: the run does not wait for it for ever
					p.lapseNow(row.Run, "its go card could not be ordered for a day", p.tr("lapse.no_card"))
				}
				continue
			}
			p.deliverRow(row, true)
			continue
		}
		p.fireRow(row, now)
	}
	p.sweepEvery(now)
	if p.pollDue() { // the poll of the repository: it waits on the network, so it does not hold the tick
		p.run(p.pollSource)
	}
	locks, err := p.store.QueuedLocks() // a queue that nothing else advances: the lock may have been freed with nobody to tell
	if err == nil {
		for _, l := range locks {
			p.promote(l)
		}
	}
}

func (p *Plugin) fireRow(row Clock, now int64) {
	run, err := p.store.Run(row.Run)
	if err != nil {
		return
	}
	env, err := p.clockEnvOf(run)
	if err != nil {
		p.logf("run %s: its clocks wait, the playbook cannot be read: %v", run.ID, err)
		return
	}
	env.now = now
	fired, f, err := p.store.FireClock(row.ID, now, env.decide)
	if err != nil {
		p.logf("run %s: clock %d (%s) failed: %v", run.ID, row.ID, row.Kind, err)
		return
	}
	if !fired || f.Notice == nil {
		return
	}
	row.FiredAt, row.Notice = now, f.Notice.json()
	p.deliverRow(row, false)
}

// deliverRow says what a fired row had to say; a row that was said is marked, one that failed is tried again at the next tick.
func (p *Plugin) deliverRow(row Clock, retry bool) {
	n := noticeOf(row)
	run, err := p.store.Run(row.Run)
	if n != nil && n.Overdue != "" && err == nil && p.watchSkips(run.ID, n.Overdue) { // the watchdog asks about this step in this pass: its post names the overdue
		_ = p.store.ClockPosted(row.ID, p.now().Unix())
		return
	}
	if n == nil || err != nil || run.Phase == PhaseCancelled { // a run that was cancelled says nothing more: no reminder follows it
		_ = p.store.ClockPosted(row.ID, p.now().Unix())
		return
	}
	if err := p.deliver(run, *n, row.ID, retry); err != nil {
		p.logf("run %s: clock %d (%s): what it had to say was not delivered, the next tick tries again: %v", run.ID, row.ID, row.Kind, err)
		return
	}
	_ = p.store.ClockPosted(row.ID, p.now().Unix())
}

// deliver says a notice. key is the id of the row whose notice it is (0: none), so that a retry finds the post the row already made. The names
// the decision left as marks become the shown names here, outside the lock of the run; when the list of bots is not there a row's notice is
// not said (the next tick tries again) rather than said without the mention it is for.
func (p *Plugin) deliver(run Run, n Notice, key int64, retry bool) error {
	owner, _ := p.store.Owner(run.Playbook)
	msg, failed := p.unfoldActors(owner, n.Msg)
	if failed && key != 0 {
		return errors.New("the bots of the server could not be listed, so the names of the actors are not known")
	}
	n.Msg = msg
	switch n.Way {
	case "say":
		return p.postOnce(run, n.Msg, key, retry)
	case "tell", "dm": // "dm" is the name rows kept before the plugin stopped writing to people in direct messages
		return p.tellAll(run, n, key, retry)
	case "stood":
		if err := p.postOnce(run, n.Msg, key, retry); err != nil {
			return err
		}
		return p.orderStand(run.ID, n.Step, n.Cause)
	case "lapsed":
		if n.Card != "" {
			_ = p.orderer().Close(n.Card)
		}
		return p.postOnce(run, p.mention(n.To)+n.Msg, key, retry) // the requester is named in the one post that says it
	case "gocard":
		return p.orderGoErr(run.ID, "", !retry)
	}
	return fmt.Errorf("a notice of the way %q", n.Way)
}

// tellAll says the notice once, in a new post of the run's thread that mentions every recipient (a step of three people gets one post a
// reminder, not three). The post carries the row's id and its recipients, so that a retry after a lost answer finds it and tells nobody twice;
// a recipient a row of the older kind already marked as told is left out.
func (p *Plugin) tellAll(run Run, n Notice, key int64, retry bool) error {
	var pending []string
	for _, id := range n.To {
		if !isIn(id, n.Sent...) {
			pending = append(pending, id)
		}
	}
	if len(pending) == 0 {
		return nil
	}
	to := strings.Join(pending, ",")
	if retry && key != 0 && p.alreadyPosted(run, key, to) {
		return nil
	}
	return p.postTo(run, p.mention(pending)+n.Msg, key, to)
}

// lapseNow lapses a run that still waits for its go: the requester is told, the card closed. `why` is the journal's reason
// (English), `whyText` what the thread reads in the configured language.
func (p *Plugin) lapseNow(runID, why, whyText string) {
	var card string
	got, _, err := p.transit(runID, "", p.now().Unix(), func(ctx TransitCtx) (Transition, error) {
		if ctx.Run.Phase != PhaseRequested {
			return Transition{}, MarkDup{}
		}
		next := ctx.Run
		next.Phase, card = PhaseLapsed, ctx.Run.GoCard
		return Transition{Events: []RunEvent{stamp(p.now(), "go-lapsed", "ai-playbooks", "", why, "", "")}, Next: &next,
			Cancel: []ClockCancel{{Kind: ClockGoRemind}, {Kind: ClockGoLapse}, {Kind: ClockGoCard}}}, nil
	})
	if err != nil {
		return
	}
	if card != "" {
		_ = p.orderer().Close(card)
	}
	p.deliverNow(got, &Notice{Way: "tell", To: []string{got.StartedBy}, Msg: p.tr("run.lapsed_reason", got.ID, got.Playbook, whyText)})
}

// reader is who reads what is sent to an account: a bot has no one to read it, so its owner does (a run asked for by a role's bot is read by the
// person who owns the bot).
func (p *Plugin) reader(userID string) string {
	if o := p.botOwner(userID); o != "" {
		return o
	}
	return userID
}

// sweepEvery looks, at most once in sweepGap, for runs that should have clocks and have none: runs that are older than the clocks, and runs whose
// rows could not be made when their state changed. The rows are made by the same reconcile every change of state calls.
func (p *Plugin) sweepEvery(now int64) {
	p.sweepMu.Lock()
	due := now-p.sweptAt >= sweepGap
	if due {
		p.sweptAt = now
	}
	p.sweepMu.Unlock()
	if !due {
		return
	}
	runs, err := p.store.UnclockedRuns()
	if err != nil {
		p.logf("the runs without clocks could not be read: %v", err)
		return
	}
	for _, run := range runs {
		p.sweepRun(run)
	}
}

func (p *Plugin) sweepRun(run Run) {
	env, err := p.clockEnvOf(run)
	if err != nil {
		p.logf("run %s: its clocks cannot be made: %v", run.ID, err)
		return
	}
	var readied []string
	var stood *Notice
	got, _, err := p.transit(run.ID, "", env.now, func(ctx TransitCtx) (Transition, error) {
		for _, c := range ctx.Clocks {
			if c.FiredAt == 0 {
				return Transition{}, MarkDup{}
			}
		}
		if ctx.Run.Phase == PhaseRequested {
			if ctx.Run.GoCard == "" {
				return Transition{}, MarkDup{}
			}
			// the card's life counts from its order: a run found long after its request lapses at the next tick
			lapse := ctx.Run.StartedAt + int64(env.set.GoWithin/time.Second)
			remind := max(env.now, ctx.Run.StartedAt+int64(env.set.RemindEvery/time.Second))
			clocks := []Clock{{Kind: ClockGoLapse, DueAt: lapse}}
			if !env.set.lateForReminder(remind, lapse) {
				clocks = append([]Clock{{Kind: ClockGoRemind, Performer: ctx.Run.GoCard, N: 1, DueAt: remind}}, clocks...)
			}
			return Transition{Clocks: clocks}, nil
		}
		r := env.recon(ctx.Run, ctx.Events, ctx.Clocks)
		r.reconcile()
		readied, stood = r.readied, r.stood
		return r.transition(), nil
	})
	if err != nil {
		return
	}
	p.deliverNow(got, env.readyNotice(got, readied))
	p.deliverNow(got, stood)
}

// deliverNow says what a decision of the plugin's own made (not a row's): a failure is logged, the state it was about is already written.
func (p *Plugin) deliverNow(run Run, n *Notice) {
	if n == nil {
		return
	}
	if err := p.deliver(run, *n, 0, false); err != nil {
		p.logf("run %s: %q was not delivered: %v", run.ID, clip(n.Msg, 60), err)
	}
}

// postOnce puts a message into the run's thread as a new post, whatever the thread holds: what the plugin says is read by the actor it names, and a
// mention is made only by a new post (an edit reaches nobody), so no count of posts holds a notice back (D41 of docs/decisions.md). A retry of a
// row finds the post its first try made (key).
func (p *Plugin) postOnce(run Run, msg string, key int64, retry bool) error {
	if retry && key != 0 && p.alreadyPosted(run, key, "") {
		return nil
	}
	return p.post(run, msg, key)
}

// alreadyPosted says the plugin's bot already made the post of the row; to (the recipients, when the post tells people) must be the same.
func (p *Plugin) alreadyPosted(run Run, key int64, to string) bool {
	bot, err := p.botUserID()
	if err != nil {
		return false
	}
	list, appErr := p.API.GetPostThread(run.Thread)
	if appErr != nil || list == nil {
		return false
	}
	for _, post := range list.Posts {
		v, _ := post.GetProp(clockPostProp).(string)
		sent, _ := post.GetProp(clockToProp).(string)
		if v == strconv.FormatInt(key, 10) && post.UserId == bot && sent == to {
			return true
		}
	}
	return false
}

// post puts a message into the run's thread as the plugin's bot; key marks the post as that of a row.
func (p *Plugin) post(run Run, msg string, key int64) error { return p.postTo(run, msg, key, "") }

// postTo is post for a post that tells people: to (their ids) is kept on it beside the row's id.
func (p *Plugin) postTo(run Run, msg string, key int64, to string) error {
	bot, err := p.botUserID()
	if err != nil {
		return err
	}
	if run.Channel == "" {
		return errors.New("the run has no channel")
	}
	post := &model.Post{UserId: bot, ChannelId: run.Channel, RootId: run.Thread, Message: p.withRun(run, msg)}
	if key != 0 {
		post.AddProp(clockPostProp, strconv.FormatInt(key, 10))
		if to != "" {
			post.AddProp(clockToProp, to)
		}
	}
	if _, appErr := p.API.CreatePost(post); appErr != nil {
		return errors.New(appErr.Error())
	}
	return nil
}

// mention is the "@name " of each person account, by the name the server resolves; an account it cannot resolve is not mentioned.
// What is said to a bot's account is read by its owner (reader). A bot account is a bot even after reader (Decision 103): it is named
// by its plain login, never by an at-sign.
func (p *Plugin) mention(ids []string) string {
	out := ""
	seen := map[string]bool{}
	for _, id := range ids {
		if id = p.reader(id); id == "" {
			continue
		}
		if u, appErr := p.API.GetUser(id); appErr == nil && u != nil && u.Username != "" {
			t := p.mentionToken(u)
			if !seen[t] {
				seen[t] = true
				out += t + " "
			}
		}
	}
	return out
}

// mentionToken is an account as a mention writes it (Decision 103): `@login` for a person, the plain login of a bot (no at-sign);
// a broadcast name (`all`, `here`, `channel`) is never a mention.
func (p *Plugin) mentionToken(u *model.User) string {
	if p.isBotUser(u) {
		return botShown(u.Username)
	}
	if isChannelName(u.Username) {
		return harmless(u.Username)
	}
	return "@" + u.Username
}

// tellPerson tells a person something: a new post in the run's thread that mentions her, as the plugin's bot — never a direct message (D41 of
// docs/decisions.md): a question or a notice goes where the run is read, and a silence there would look like a breakage. A name the server does not resolve
// is left out of the mention; the post is made all the same.
func (p *Plugin) tellPerson(run Run, id, msg string) error {
	return p.post(run, p.mention([]string{id})+msg, 0)
}

// ── the page: the time of the last tick ─────────────────────────────────────────────────────────────────────────

type clocksView struct {
	LastTick    int64 `json:"last_tick"`
	Stalled     bool  `json:"stalled"`
	TickSeconds int64 `json:"tick_seconds"`
}

// clocks answers `GET clocks`: when the tick last ran, and whether that is so long ago that the page says the clocks stalled (design.md, "Risks").
func (p *Plugin) clocks(w http.ResponseWriter, r *http.Request) {
	last, err := p.store.LastTick()
	if err != nil {
		storeErr(w, err)
		return
	}
	tick := p.clockSettings().TickEvery
	writeJSON(w, http.StatusOK, clocksView{LastTick: last, Stalled: last == 0 || p.now().Unix()-last > stalledAfter(tick), TickSeconds: int64(tick / time.Second)})
}

// ── the card that asks the people who decide what a run that stands is to do (design.md, Decisions 24 and 25) ─────────

// maxCardTitle is ai-most's limit of a card's `do`, in characters (`aimost confirm`).
const maxCardTitle = 160

// fitCardTitle cuts a card's title to ai-most's limit at the end, never inside a character: the step's name at its front and
// the start of its say line stay.
func fitCardTitle(s string) string {
	if r := []rune(s); len(r) > maxCardTitle {
		return string(r[:maxCardTitle-1]) + "…"
	}
	return s
}

func standDo(run, step, cause string, steps []Step) string {
	return standDoLang("en", run, step, cause, steps)
}

func causeText(lang, cause string) string {
	if _, ok := chatText["cause."+cause]; ok {
		return trIn(lang, "cause."+cause)
	}
	return cause
}

func standDoLang(lang, run, step, cause string, steps []Step) string {
	if cause == CauseLoop {
		return fitCardTitle(trIn(lang, "stand.do_loop", stepCalledIn(steps, step), run))
	}
	return fitCardTitle(trIn(lang, "stand.do_continue", run, stepCalledIn(steps, step), causeText(lang, cause)))
}

func standLine(run, step, cause string) string {
	return fmt.Sprintf("continue run %s step %s stood %s", run, step, cause)
}

func standTitled(rest, run, step, cause string, steps []Step) bool {
	return confirmTitled(rest, standDoLang("en", run, step, cause, steps), standDoLang("ru", run, step, cause, steps))
}

// whyWithLink is the text of a card's `why`: cut to the card's limit with room kept for the link, which is its last word and never cut.
func whyWithLink(why, link string, label ...string) string {
	if link == "" {
		return clip(why, 300)
	}
	tail := strings.Join(append(label, link), " ")
	if 300-len(tail)-1 < 20 { // no room for the words: the link is dropped, the card is not refused for it
		return clip(why, 300)
	}
	return clip(why, 300-len(tail)-1) + " " + tail
}

func standSpec(run Run, step, cause, line, link string, planSteps []Step) map[string]any {
	return standSpecLang("en", run, step, cause, line, link, planSteps)
}

func standSpecLang(lang string, run Run, step, cause, line, link string, planSteps []Step) map[string]any {
	called := stepCalledIn(planSteps, step)
	steps := []string{trIn(lang, "stand.press_yes"), trIn(lang, "stand.checks")}
	why := trIn(lang, "stand.why_ready", run.ID, run.Playbook, called)
	keeps := trIn(lang, "stand.keeps")
	if cause == CauseWindow {
		steps = []string{trIn(lang, "stand.press_window"), trIn(lang, "stand.window_ask_new"), trIn(lang, "stand.checks")}
		why = trIn(lang, "stand.why_window", run.ID, run.Playbook, called)
	} else if cause == CauseLoop {
		maxN := 0
		if s := stepByNum(planSteps, step); s != nil {
			if cfg, ok := loopCfg(s); ok {
				maxN, _ = cfg["max"].(int)
			}
		}
		steps = []string{trIn(lang, "stand.press_loop"), trIn(lang, "stand.checks")}
		why = trIn(lang, "stand.why_loop", run.ID, run.Playbook, called, maxN)
	}
	return map[string]any{"do": standDoLang(lang, run.ID, step, cause, planSteps), "why": whyWithLink(why, link), "steps": steps, "keeps": keeps,
		"rollback": trIn(lang, "stand.rollback"), "commands": []string{line}}
}

// standTTL is how long the card of a run that stands can be pressed: a step's card — the step's own within when it has one, else the life of
// the go card (the plan's `Go within:`, else GoWithin).
func (p *Plugin) standTTL(rc *runCtx, step string) int {
	for _, s := range rc.plan.Steps {
		if StepNum(s) == step {
			if w := durationSecs(asString(s["within"])); w > 0 {
				return int(min(w, maxCardTTL))
			}
		}
	}
	return int(p.clockSettings().forPlan(rc.plan).GoWithin / time.Second)
}

// orderStand asks the approvers, on a card of the edge, what a run that stands is to do.
func (p *Plugin) orderStand(runID, step, cause string) error {
	run, err := p.store.Run(runID)
	if err != nil || run.Phase != PhaseStood || run.StandCard != "" {
		return nil
	}
	rc, err := p.runCtxOf(run)
	if err != nil {
		return err
	}
	to, bad := p.goAddressees(rc.version, rc.owner)
	if bad != nil || len(to) == 0 {
		return p.tellPerson(run, run.StartedBy, p.tr("stand.nobody", run.ID, run.Playbook))
	}
	team := ""
	if ch, appErr := p.API.GetChannel(run.Channel); appErr == nil && ch != nil {
		team = ch.TeamId
	}
	life := p.standTTL(rc, step)
	card, err := p.orderer().Order(CardOrder{Channel: run.Channel, Root: run.Thread, TeamID: team, ID: newConfirmID(),
		Spec: standSpecLang(p.lang(), run, step, cause, standLine(run.ID, step, cause), p.runLink(run.ID), rc.plan.Steps), To: to, Mention: to, TTL: life})
	if err != nil {
		return err
	}
	lost := false
	_, _, err = p.transit(runID, "", p.now().Unix(), func(ctx TransitCtx) (Transition, error) {
		if ctx.Run.Phase != PhaseStood || ctx.Run.StandCard != "" {
			lost = true
			return Transition{}, nil
		}
		next := ctx.Run
		next.StandCard = card
		ev := stamp(p.now(), "stand-card", "ai-playbooks", card, "", "", "")
		ev.What = strconv.Itoa(life) // the life the card was ordered with, kept off the timeline (what is not rendered)
		return Transition{Events: []RunEvent{ev}, Next: &next}, nil
	})
	if err != nil || lost {
		_ = p.orderer().Close(card)
	}
	return err
}

// standPress reads a press on a stand card, as goPress reads one on a go card.
func (p *Plugin) standPress(card, record string, follow bool) {
	run, err := p.store.RunOfStandCard(card)
	if err != nil || run.Phase != PhaseStood || run.Authority != AuthorityPlugin {
		return
	}
	var step, cause string
	var cardAt float64
	var orderedLife int
	world := func(c *pressCtx) *pressShape {
		evs, err := p.store.RunEvents(run.ID)
		if err != nil {
			return nil
		}
		for _, e := range evs {
			if e.Record == record {
				return nil // read already
			}
			if e.Ev == "stood" {
				step, cause = e.Step, e.Value
			}
			if e.Ev == "stand-card" && e.Value == card {
				cardAt = e.TS
				if n, err := strconv.Atoi(e.What); err == nil && n > 0 {
					orderedLife = n
				}
			}
		}
		rc, err := p.runCtxOf(run)
		if err != nil || step == "" {
			return nil
		}
		bot, err := p.botUserID()
		if err != nil {
			return nil
		}
		approvers := p.approvers(rc.version, rc.owner)
		life := orderedLife
		if life <= 0 { // a card ordered before its life was kept in the event
			life = p.standTTL(rc, step)
		}
		expired := cardAt > 0 && p.now().Unix() >= int64(cardAt)+int64(life)
		return &pressShape{
			confirm: edgeCheck{owner: rc.owner, denied: "the decision", line: standLine(run.ID, step, cause),
				titled:      func(rest string) bool { return standTitled(rest, run.ID, step, cause, rc.plan.Steps) },
				titleHint:   fmt.Sprintf("%q", "🛡 **Confirm: "+standDo(run.ID, step, cause, rc.plan.Steps)+"**"),
				requesterOK: func(id string) bool { return id == bot },
				eligible:    func(id, l string) bool { return approvers[strings.ToLower(l)] && p.mayGive(approvers, id, l) == nil }},
			mayGive: func(id, l string) *markRefusal {
				if expired {
					return refuseMark(http.StatusForbidden, "card-expired", "", "%s", p.tr("card.expired", durText(int64(life))))
				}
				return p.mayGive(approvers, id, l)
			},
			refused: func(c *pressCtx, bad *markRefusal) {
				if bad.earlier != "" && follow {
					p.standPress(card, bad.earlier, false)
					if r, err := p.store.Run(run.ID); err == nil && r.StandCard != card {
						return
					}
				}
				_ = p.post(run, p.tr("stand.press_refused", bad.msg), 0)
			},
		}
	}
	act := func(c *pressCtx, r pressResult) bool {
		p.decideStand(run, card, step, cause, r.login, record, r.answer)
		return true
	}
	p.readPress(pressReader{card: card, record: record, answers: true, claim: claimByKind, world: world, act: act})
}

// decideStand carries out a press on the stand card: yes runs the step now (a window) or waits once more, no stops the run.
func (p *Plugin) decideStand(run Run, card, step, cause, login, record, answer string) {
	env, err := p.clockEnvOf(run)
	if err != nil {
		p.logf("run %s: the stand card cannot be carried out: %v", run.ID, err)
		return
	}
	var readied *Notice
	var told string
	got, _, err := p.transit(run.ID, run.Lock, env.now, func(ctx TransitCtx) (Transition, error) {
		if ctx.Run.Phase != PhaseStood || ctx.Run.StandCard != card {
			return Transition{}, MarkDup{}
		}
		next := ctx.Run
		pressed := env.stamp("stand-pressed", step, answer, "")
		pressed.By, pressed.Record = login, record
		evs := []RunEvent{pressed}
		next.StoodTotal += env.now - next.StoodAt
		next.StoodAt, next.StandCard = 0, ""
		var cancel []ClockCancel
		if answer == "no" {
			stop := env.stamp("stop", step, "", "stopped from the stand card by "+login)
			stop.By, stop.Via, stop.Record, stop.SHA = login, via, record, env.digest
			if s := env.step(step); s != nil {
				stop.SFP = Fingerprint(s, planMode(env.plan))
			}
			evs = append(evs, stop)
			next.Phase = "stopped"
			told = env.tr("stand.stopped", run.ID, login)
		} else {
			next.Phase = PhaseRunning
			if cause == CauseWindow {
				evs = append(evs, env.stamp("window-override", step, login, "run now, outside the window"))
				cancel = append(cancel, ClockCancel{Kind: ClockReadyWait, Step: step, Fired: true}) // the step is called afresh, now
			} else {
				sw := env.stamp("stand-wait", step, login, "wait once more")
				if s := env.step(step); s != nil { // the reset of a loop's fuse is a mark of its condition: it needs the content's key
					sw.SHA, sw.SFP = env.digest, Fingerprint(s, planMode(env.plan))
				}
				evs = append(evs, sw)
				cancel = append(cancel, ClockCancel{Kind: ClockReadyWait, Step: step, Fired: true}, ClockCancel{Kind: ClockHolderWait, Step: step, Fired: true})
			}
			told = env.tr("stand.goes_on", run.ID, login)
		}
		r := env.recon(next, append(append([]RunEvent(nil), ctx.Events...), evs...), ctx.Clocks)
		for _, c := range cancel {
			r.cancelRows(c)
		}
		r.reconcile()
		readied = env.readyNotice(run, r.readied)
		tr := r.transition()
		tr.Events = append(evs, tr.Events...)
		nx := r.run
		tr.Next = &nx
		return tr, nil
	})
	var dup MarkDup
	if err != nil {
		if !errors.As(err, &dup) {
			p.logf("run %s: the stand card could not be carried out: %v", run.ID, err)
		}
		return
	}
	p.deliverNow(got, &Notice{Way: "say", Msg: told})
	p.deliverNow(got, readied)
	if got.Lock != "" && got.Phase == "stopped" {
		p.promote(got.Lock)
	}
}
