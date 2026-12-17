package main

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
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
	maxAgentPosts  = 4 // the posts of agents that may end a run's thread: ai-most pauses a thread at six (design.md, Decision 23)
	dueBatch       = 200
	giveUpAfter    = 24 * 3600     // seconds a fired row's notice is tried for
	sweepGap       = 300           // seconds between two looks for runs that have no clocks
	statusProp     = "aipb_status" // on the one post of a run that its notices are written into when the thread is at the budget
	clockPostProp  = "aipb_clock"  // on a post of a clock: its row's id, so that a retry finds the post that was made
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
					p.lapseNow(row.Run, "its go card could not be ordered for a day")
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
		p.logf("run %s: its clocks wait, the plan cannot be read: %v", run.ID, err)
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
	if n == nil || err != nil {
		_ = p.store.ClockPosted(row.ID, p.now().Unix())
		return
	}
	if err := p.deliver(run, *n, row.ID, retry); err != nil {
		p.logf("run %s: clock %d (%s): what it had to say was not delivered, the next tick tries again: %v", run.ID, row.ID, row.Kind, err)
		return
	}
	_ = p.store.ClockPosted(row.ID, p.now().Unix())
}

// deliver says a notice. key is the id of the row whose notice it is (0: none), so that a retry finds the post the row already made.
func (p *Plugin) deliver(run Run, n Notice, key int64, retry bool) error {
	switch n.Way {
	case "say":
		return p.budgeted(run, n.Msg, key, retry)
	case "tell", "dm": // "dm" is the name rows kept before the plugin stopped writing to people in direct messages
		return p.tellAll(run, &n, key)
	case "stood":
		if err := p.budgeted(run, n.Msg, key, retry); err != nil {
			return err
		}
		return p.orderStand(run.ID, n.Step, n.Cause)
	case "lapsed":
		if n.Card != "" {
			_ = p.orderer().Close(n.Card)
		}
		return p.budgeted(run, p.mention(n.To)+n.Msg, key, retry) // the requester is named in the one post that says it
	case "gocard":
		return p.orderGoErr(run.ID, "", !retry)
	}
	return fmt.Errorf("a notice of the way %q", n.Way)
}

// tellAll says the notice, in the run's thread, to each recipient that was not told yet and marks each on the row, so that a retry does not tell the same person twice.
func (p *Plugin) tellAll(run Run, n *Notice, key int64) error {
	for _, id := range n.To {
		if isIn(id, n.Sent...) {
			continue
		}
		if err := p.tellPerson(run, id, n.Msg); err != nil {
			return err
		}
		n.Sent = append(n.Sent, id)
		if key != 0 {
			_ = p.store.ClockNotice(key, n.json())
		}
	}
	return nil
}

// lapseNow lapses a run that still waits for its go: the requester is told, the card closed.
func (p *Plugin) lapseNow(runID, why string) {
	var card string
	got, _, err := p.store.Transit(runID, "", p.now().Unix(), func(ctx TransitCtx) (Transition, error) {
		if ctx.Run.Phase != PhaseRequested {
			return Transition{}, MarkDup{}
		}
		next := ctx.Run
		next.Phase, card = PhaseLapsed, ctx.Run.GoCard
		return Transition{Events: []RunEvent{stamp("go-lapsed", "ai-playbooks", "", why, "", "")}, Next: &next,
			Cancel: []ClockCancel{{Kind: ClockGoRemind}, {Kind: ClockGoLapse}, {Kind: ClockGoCard}}}, nil
	})
	if err != nil {
		return
	}
	if card != "" {
		_ = p.orderer().Close(card)
	}
	p.deliverNow(got, &Notice{Way: "tell", To: []string{got.StartedBy}, Msg: fmt.Sprintf("Run %s of %s lapsed: %s.", got.ID, got.Playbook, why)})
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
	got, _, err := p.store.Transit(run.ID, "", env.now, func(ctx TransitCtx) (Transition, error) {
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

// ── the budget (design.md, Decision 23) ─────────────────────────────────────────────────────────────────────────

// agentTail is how many posts of agents end a run's thread since the last post of a person: the plugin's own bot, the edge's cards and the
// bots of roles are agents; an account that is not a bot is a person, and so is the record of her press.
func (p *Plugin) agentTail(run Run) int {
	if run.Thread == "" {
		return 0
	}
	list, appErr := p.API.GetPostThread(run.Thread)
	if appErr != nil || list == nil {
		return 0
	}
	posts := make([]*model.Post, 0, len(list.Posts))
	for _, post := range list.Posts {
		posts = append(posts, post)
	}
	sort.Slice(posts, func(i, j int) bool {
		return posts[i].CreateAt > posts[j].CreateAt || posts[i].CreateAt == posts[j].CreateAt && posts[i].Id > posts[j].Id
	})
	bot, _ := p.botUserID()
	edge := p.edgeID()
	prefix := p.settings().PropsPrefix
	kinds := map[string]bool{}
	person := func(post *model.Post) bool {
		if post.UserId == edge && edge != "" && mapProp(post, prefix+"_press") != nil {
			return true // a press is a person's act, recorded by the edge: the props of any other account's post are not believed
		}
		uid := post.UserId
		if uid == bot || uid == edge {
			return false
		}
		if v, ok := kinds[uid]; ok {
			return v
		}
		u, appErr := p.API.GetUser(uid)
		v := appErr == nil && u != nil && !u.IsBot && p.botOwner(uid) == ""
		kinds[uid] = v
		return v
	}
	n := 0
	for _, post := range posts {
		if person(post) {
			break
		}
		n++
	}
	return n
}

// budgeted says a message in the run's thread, unless the thread already ends in as many posts of agents as the plugin allows itself: then
// the message becomes the run's one status post, edited in place (statusOf), and the thread gets no new post.
func (p *Plugin) budgeted(run Run, msg string, key int64, retry bool) error {
	_, err := p.budgetedTold(run, msg, key, retry)
	return err
}

// budgetedTold is budgeted that says whether the message went to the status post instead of a post of its own.
func (p *Plugin) budgetedTold(run Run, msg string, key int64, retry bool) (bool, error) {
	if retry && key != 0 && p.alreadyPosted(run, key) {
		return false, nil
	}
	if p.agentTail(run) >= maxAgentPosts {
		return true, p.status(run, msg)
	}
	return false, p.post(run, msg, key)
}

func (p *Plugin) alreadyPosted(run Run, key int64) bool {
	bot, err := p.botUserID()
	if err != nil {
		return false
	}
	list, appErr := p.API.GetPostThread(run.Thread)
	if appErr != nil || list == nil {
		return false
	}
	for _, post := range list.Posts {
		if v, _ := post.GetProp(clockPostProp).(string); v == strconv.FormatInt(key, 10) && post.UserId == bot {
			return true
		}
	}
	return false
}

// post puts a message into the run's thread as the plugin's bot; key marks the post as that of a row.
func (p *Plugin) post(run Run, msg string, key int64) error {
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
	}
	if _, appErr := p.API.CreatePost(post); appErr != nil {
		return errors.New(appErr.Error())
	}
	return nil
}

// mention is the "@name " of each account, by the name the server resolves; an account it cannot resolve is not mentioned. What is said to a
// bot's account is read by its owner (reader).
func (p *Plugin) mention(ids []string) string {
	out := ""
	for _, id := range ids {
		if id = p.reader(id); id == "" {
			continue
		}
		if u, appErr := p.API.GetUser(id); appErr == nil && u != nil && u.Username != "" && !strings.Contains(out, "@"+u.Username+" ") {
			out += "@" + u.Username + " "
		}
	}
	return out
}

// tellPerson tells a person something: a post in the run's thread that mentions her, as the plugin's bot — never a direct message (Decision 37):
// a question or a notice goes where the run is read, and a silence there would look like a breakage. When the thread already ends in as many
// posts of agents as the budget allows, the notice is written into the run's status post instead (no post is added; a mention in an edit
// would not reach her, so it carries her name without the mention).
func (p *Plugin) tellPerson(run Run, id, msg string) error {
	if p.agentTail(run) >= maxAgentPosts {
		return p.status(run, msg)
	}
	return p.post(run, p.mention([]string{id})+msg, 0)
}

// statusOf finds the run's status post: the one post of the plugin's bot in the thread that carries statusProp.
func (p *Plugin) statusOf(run Run) *model.Post {
	bot, err := p.botUserID()
	if err != nil {
		return nil
	}
	list, appErr := p.API.GetPostThread(run.Thread)
	if appErr != nil || list == nil {
		return nil
	}
	for _, post := range list.Posts {
		if v, _ := post.GetProp(statusProp).(string); v == "1" && post.UserId == bot {
			return post
		}
	}
	return nil
}

// status writes what the run is doing now into its one status post, edited in place; it makes the post only when there is none. It mentions
// nobody (an agent's mention in it must not wake the agent, and an edit would not reach a person) and names the time of the state.
func (p *Plugin) status(run Run, msg string) error {
	text := p.withRun(run, fmt.Sprintf("Status of run %s, %s UTC: %s", run.ID, p.now().UTC().Format("2006-01-02 15:04"), strings.ReplaceAll(msg, "@", "")))
	if post := p.statusOf(run); post != nil {
		upd := post.Clone()
		upd.Message = text
		if _, appErr := p.API.UpdatePost(upd); appErr != nil {
			return errors.New(appErr.Error())
		}
		return nil
	}
	bot, err := p.botUserID()
	if err != nil {
		return err
	}
	if run.Channel == "" {
		return errors.New("the run has no channel")
	}
	post := &model.Post{UserId: bot, ChannelId: run.Channel, RootId: run.Thread, Message: text}
	post.AddProp(statusProp, "1")
	if _, appErr := p.API.CreatePost(post); appErr != nil {
		return errors.New(appErr.Error())
	}
	return nil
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

func standDo(run, step, cause string) string {
	return fmt.Sprintf("continue run %s at step %s after %s", run, step, cause)
}

func standLine(run, step, cause string) string {
	return fmt.Sprintf("continue run %s step %s stood %s", run, step, cause)
}

func standTitled(rest, run, step, cause string) bool {
	title, _, _ := strings.Cut(rest, "\n")
	return title == "🛡 **Confirm: "+standDo(run, step, cause)+"**"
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

func standSpec(run Run, step, cause, line, link string) map[string]any {
	steps := []string{"Press ✅ to wait for the step once more, ❌ to stop the run.", "The plugin checks your press on the server."}
	why := fmt.Sprintf("Run %s of %s stands at step %s: nobody answered.", run.ID, run.Playbook, step)
	keeps := "Nothing moves before the press; the run keeps its lock while it stands."
	if cause == CauseWindow {
		steps = []string{"Press ✅ to run the step now, outside its window; ❌ to stop the run.",
			"For a new window ask for a new run (a window never moves under a running plan) and stop this one.", "The plugin checks your press on the server."}
		why = fmt.Sprintf("Run %s of %s stands: the window of step %s passed. Run it now, set a new window (a new run) or stop it.", run.ID, run.Playbook, step)
	}
	return map[string]any{"do": standDo(run.ID, step, cause), "why": whyWithLink(why, link), "steps": steps, "keeps": keeps,
		"rollback": "A stopped run does not start again; ask for a new one.", "commands": []string{line}}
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

// orderStand asks the approvers, on a card of the edge outside the budget of the thread, what a run that stands is to do.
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
		return p.tellPerson(run, run.StartedBy, fmt.Sprintf("Run %s of %s stands, but nobody can press its card: the approvers are not among the confirmers of this server.", run.ID, run.Playbook))
	}
	team := ""
	if ch, appErr := p.API.GetChannel(run.Channel); appErr == nil && ch != nil {
		team = ch.TeamId
	}
	card, err := p.orderer().Order(CardOrder{Channel: run.Channel, Root: run.Thread, TeamID: team, ID: newConfirmID(),
		Spec: standSpec(run, step, cause, standLine(run.ID, step, cause), p.runLink(run.ID)), To: to, Mention: to, TTL: p.standTTL(rc, step)})
	if err != nil {
		return err
	}
	lost := false
	_, _, err = p.store.Transit(runID, "", p.now().Unix(), func(ctx TransitCtx) (Transition, error) {
		if ctx.Run.Phase != PhaseStood || ctx.Run.StandCard != "" {
			lost = true
			return Transition{}, nil
		}
		next := ctx.Run
		next.StandCard = card
		return Transition{Events: []RunEvent{stamp("stand-card", "ai-playbooks", card, "", "", "")}, Next: &next}, nil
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
	step, cause := "", ""
	for _, e := range evs {
		if e.Record == record {
			return // read already
		}
		if e.Ev == "stood" {
			step, cause = e.Step, e.Value
		}
	}
	rc, err := p.runCtxOf(run)
	if err != nil || step == "" {
		return
	}
	bot, err := p.botUserID()
	if err != nil {
		return
	}
	approvers := p.approvers(rc.version, rc.owner)
	pid, login, _, bad := p.checkEdgeRecord(edgeCheck{record: record, answer: answer, owner: rc.owner, denied: "the decision", line: standLine(run.ID, step, cause),
		titled:      func(rest string) bool { return standTitled(rest, run.ID, step, cause) },
		titleHint:   fmt.Sprintf("%q", "🛡 **Confirm: "+standDo(run.ID, step, cause)+"**"),
		requesterOK: func(id string) bool { return id == bot },
		eligible:    func(id, l string) bool { return approvers[strings.ToLower(l)] && p.mayGive(approvers, id, l) == nil }})
	if bad == nil {
		bad = p.mayGive(approvers, pid, login)
	}
	if bad != nil {
		if bad.earlier != "" && follow {
			p.standPress(card, bad.earlier, false)
			if r, err := p.store.Run(run.ID); err == nil && r.StandCard != card {
				return
			}
		}
		_ = p.post(run, "That press on the card was not taken: "+bad.msg, 0)
		return
	}
	p.decideStand(run, card, step, cause, login, record, answer)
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
	got, _, err := p.store.Transit(run.ID, run.Lock, env.now, func(ctx TransitCtx) (Transition, error) {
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
				stop.SFP = Fingerprint(s)
			}
			evs = append(evs, stop)
			next.Phase = "stopped"
			told = fmt.Sprintf("Run %s was stopped by @%s from the card.", run.ID, login)
		} else {
			next.Phase = PhaseRunning
			if cause == CauseWindow {
				evs = append(evs, env.stamp("window-override", step, login, "run now, outside the window"))
				cancel = append(cancel, ClockCancel{Kind: ClockReadyWait, Step: step, Fired: true}) // the step is called afresh, now
			} else {
				evs = append(evs, env.stamp("stand-wait", step, login, "wait once more"))
				cancel = append(cancel, ClockCancel{Kind: ClockReadyWait, Step: step, Fired: true}, ClockCancel{Kind: ClockHolderWait, Step: step, Fired: true})
			}
			told = fmt.Sprintf("Run %s goes on by the decision of @%s.", run.ID, login)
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
