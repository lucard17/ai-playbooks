package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// The rules of the clocks (design.md, Decisions 22 to 25): what the table of rows must hold for a run in the state it is in, and what a row does
// when it fires. Everything here is a decision over data loaded beforehand (a clockEnv), so that it runs inside the step that writes
// and touches neither the store nor the chat server; what a decision must say is returned as a Notice and delivered after the step.

// maxChain is how many times the go card is reminded of (design.md, Decision 23); the row after the last is the end. A chain of a ready or an
// overdue step has its own number, maxNudges.
const maxChain = 3

// maxNudges is how many times a chain of a ready or an overdue step mentions again before the run stands, and maxNudgeGap the longest wait
// between two of them: the gaps double from ReadyWait and stop growing at half an hour (2m, 4m, 8m, 16m, 30m, 30m for a ReadyWait of 2m), so an
// actor is never called every few minutes and a long wait is still looked at (D41 of docs/decisions.md).
const (
	maxNudges   = 6
	maxNudgeGap = 30 * time.Minute
)

// nudgeGap is the wait before the n-th mention of a chain (n counts from 1): ReadyWait doubled n-1 times, at most maxNudgeGap.
func nudgeGap(readyWait time.Duration, n int) time.Duration {
	if readyWait >= maxNudgeGap || n < 1 {
		return min(readyWait, maxNudgeGap)
	}
	for ; n > 1 && readyWait < maxNudgeGap; n-- {
		readyWait *= 2
	}
	return min(readyWait, maxNudgeGap)
}

// clockEnv is what a decision reads of a run besides its state and journal: its plan and digest, who the performers of each step are, who may
// press its cards, the settings and the time.
type clockEnv struct {
	plan      *Plan
	steps     []Step
	digest    string
	people    map[string][]string // step -> the ids of its performers, for a step whose performers are all people
	approvers []string            // the logins the run's cards are addressed to
	// approverMentions: the approvers as the go reminder names them (Decision 103: a bot by its plain login, never by an at-sign),
	// resolved outside the run's lock so that the decision asks the server nothing
	approverMentions []string
	set              clockSettings
	now              int64
	shown            func(who, sep string) string // how the performers of a step are written in a notice (actors.go, foldActors); nil: as written
	iters            map[string]int               // loop condition -> pass, as the last reconcile read it
	lang             string                       // the plugin setting Lang (D66): the language of the notices this clock env says
	dropped          dropsBySHA                   // the steps whose marks of each earlier digest a re-agreement drops (D6)
}

// tr is one phrase of the clock env in the configured language.
func (e *clockEnv) tr(id string, args ...any) string { return trIn(e.lang, id, args...) }

// clockEnvOf loads what a decision of the run reads; a plan that cannot be read is an error (the clocks of that run wait).
func (p *Plugin) clockEnvOf(run Run) (*clockEnv, error) {
	plan, digest, err := p.runPlanOf(run)
	if err != nil {
		return nil, err
	}
	owner, _ := p.store.Owner(run.Playbook) // the bots of her role are the ones that count (actors.go)
	book := p.actorBookOf(owner)
	e := &clockEnv{plan: plan, steps: plan.Steps, digest: digest, people: map[string][]string{}, set: p.clockSettings().forPlan(plan), now: p.now().Unix(), shown: foldActors, lang: p.lang(), dropped: p.reagreeDropped(run)}
	for _, s := range plan.Steps {
		perfs, why := p.performersOf(book, asString(s["who"]))
		if why != nil || len(perfs) == 0 {
			continue
		}
		var ids []string
		for _, pf := range perfs {
			if pf.id == "" || pf.bot {
				ids = nil
				break
			}
			ids = append(ids, pf.id)
		}
		if len(ids) > 0 {
			e.people[StepNum(s)] = ids
		}
	}
	if owner, err := p.store.Owner(run.Playbook); err == nil {
		if v, err := p.store.Version(run.Playbook, run.Version); err == nil {
			if to, bad := p.goAddressees(v, owner); bad == nil {
				e.approvers = to
				for _, a := range to {
					e.approverMentions = append(e.approverMentions, book.loginMention(a))
				}
			}
		}
	}
	return e, nil
}

func (e *clockEnv) stamp(ev, step, value, why string) RunEvent {
	t := time.Unix(e.now, 0)
	return RunEvent{T: t.Format("2006-01-02T15:04:05-0700"), TS: float64(e.now), Ev: ev, Step: step, By: "ai-playbooks", Value: value, Why: clip(why, maxRunLong),
		Via: "plugin", Origin: OriginPlugin}
}

func (e *clockEnv) step(num string) Step {
	for _, s := range e.steps {
		if StepNum(s) == num {
			return s
		}
	}
	return nil
}

// durationSecs is a `within:` as the tool reads it: a number and m, h or d.
func durationSecs(text string) int64 {
	if len(text) < 2 { // ASCII digits and a unit, nothing else: no sign, no space (as plan_format.DURATION)
		return 0
	}
	digits := text[:len(text)-1]
	for i := 0; i < len(digits); i++ {
		if digits[i] < '0' || digits[i] > '9' {
			return 0
		}
	}
	unit := map[byte]int64{'m': 60, 'h': 3600, 'd': 86400}[text[len(text)-1]]
	n, err := strconv.ParseInt(digits, 10, 64)
	if unit == 0 || err != nil || n <= 0 || n > 1<<40 {
		return 0
	}
	return n * unit
}

// recon is a run as it will be once the decision's changes are made: its state, its journal with the lines added, and what the step must write.
type recon struct {
	e       *clockEnv
	run     Run
	events  []RunEvent
	rows    []Clock // the rows of the run as they will be
	add     []RunEvent
	clocks  []Clock
	cancel  []ClockCancel
	readied []string // the steps that became ready in this decision
	stood   *Notice  // what the run's stand says, when it began to stand in this decision
	dirty   bool
}

func (e *clockEnv) recon(run Run, events []RunEvent, rows []Clock) *recon {
	return &recon{e: e, run: run, events: append([]RunEvent(nil), events...), rows: append([]Clock(nil), rows...)}
}

func (r *recon) emit(ev RunEvent) {
	r.add = append(r.add, ev)
	r.events = append(r.events, ev)
}

func (r *recon) ensure(c Clock) {
	r.clocks = append(r.clocks, c)
	r.rows = append(r.rows, c)
}

// drop removes the rows of the kind and step that have not fired, but those of the performer keep.
func (r *recon) drop(kind, step string, keep ...string) {
	c := ClockCancel{Kind: kind, Step: step}
	if len(keep) > 0 {
		c.Keep = keep[0]
	}
	r.cancelRows(c)
}

func (r *recon) cancelRows(c ClockCancel) {
	r.cancel = append(r.cancel, c)
	kept := r.rows[:0:0]
	for _, x := range r.rows {
		gone := (c.Kind == "" || x.Kind == c.Kind) && (c.Step == "" || x.Step == c.Step) && (c.Keep == "" || x.Performer != c.Keep) &&
			(x.FiredAt == 0 || c.Fired && (x.Notice == "" || x.PostedAt > 0))
		if !gone {
			kept = append(kept, x)
		}
	}
	r.rows = kept
}

// began says a step's readiness was noted (its marker row is there): the actor was called once for this round.
func (r *recon) began(kind, step string) bool {
	for _, x := range r.rows {
		if x.Kind == kind && x.Step == step && x.N == 0 {
			return true
		}
	}
	return false
}

// transition is what the decision writes.
func (r *recon) transition() Transition {
	t := Transition{Events: r.add, Clocks: r.clocks, Cancel: r.cancel}
	if r.dirty {
		next := r.run
		t.Next = &next
	}
	return t
}

// lastMarkAt is the index of the latest line that moved a step, -1 when none did.
func lastMarkAt(evs []RunEvent, num string) int {
	for i := len(evs) - 1; i >= 0; i-- {
		if evs[i].Step == num && isIn(evs[i].Ev, markEvs...) {
			return i
		}
	}
	return -1
}

// pausedUntil is when the reminders of the step are paused to (0 when they are not): the time of the latest nudges-paused line of the
// step, unless a mark of the step came after it (a mark lifts the pause).
func pausedUntil(events []RunEvent, step string) int64 {
	for i := len(events) - 1; i >= 0; i-- {
		ev := events[i]
		if ev.Step != step {
			continue
		}
		if ev.Ev == "nudges-paused" {
			until, err := strconv.ParseInt(ev.Value, 10, 64)
			if err != nil || until < 0 {
				return 0
			}
			return until
		}
		if isIn(ev.Ev, markEvs...) {
			return 0
		}
	}
	return 0
}

// refDay is the day a time with no date is on: the day of the go (the day the run began, for a run that was never pressed).
func refDay(run Run) int64 {
	if run.GoAt > 0 {
		return run.GoAt
	}
	return run.StartedAt
}

// overridden says a person told the step to run outside its window.
func overridden(evs []RunEvent, num string) bool {
	for _, e := range evs {
		if e.Ev == "window-override" && e.Step == num {
			return true
		}
	}
	return false
}

// windowOf is where now is against the step's window ("open" for a step with none, or one a person let run).
func windowOf(s Step, evs []RunEvent, run Run, now int64) string {
	nb, na := asString(s["not_before"]), asString(s["not_after"])
	if (nb == "" && na == "") || overridden(evs, StepNum(s)) {
		return "open"
	}
	return WindowState(nb, na, now, refDay(run))
}

// stand puts the run in the state `stood` for a cause (design.md, Decision 25): a mark, not an end. `why` is the reason the
// journal keeps (English); `msgID` with msgArgs is the same reason as the thread reads it in the configured language.
func (r *recon) stand(num, cause, why, msgID string, msgArgs ...any) {
	if r.run.Phase == PhaseStood {
		return
	}
	r.run.Phase, r.run.StoodAt = PhaseStood, r.e.now
	r.dirty = true
	r.emit(r.e.stamp("stood", num, cause, why))
	shown := why
	if msgID != "" {
		shown = r.e.tr(msgID, msgArgs...)
	}
	msg := r.e.tr("run.stands", r.run.ID, shown)
	if c := r.e.plan.Curator; c != "" {
		msg = r.e.actors(c, " ") + " " + msg
	}
	r.stood = &Notice{Way: "stood", Msg: msg, Step: num, Cause: cause}
}

// reconcile makes the table of rows agree with the run: the rows each step needs now, the rows that no longer matter, the steps that became
// ready, the stand of a step whose window has passed. It is level-triggered and idempotent: every change of a run's state calls it, and a
// second call with nothing changed adds nothing.
func (r *recon) reconcile() {
	e, run := r.e, r.run
	if run.Authority != AuthorityPlugin || !isIn(run.Phase, PhaseRunning, PhaseStood) {
		if isIn(run.Phase, "finished", "stopped", PhaseLapsed, PhaseDeclined, PhaseCancelled) {
			r.cancel = append(r.cancel, ClockCancel{})
		}
		return
	}
	f := FoldRunWith(e.steps, foldRecords(r.events, e.digest), e.digest, e.dropped, planMode(e.plan))
	if f.Status == "done" {
		r.cancel = append(r.cancel, ClockCancel{})
		return
	}
	if f.Status == "stopped" {
		if c, maxN := fusedLoopNoElse(e.steps, f); c != "" && run.Phase == PhaseRunning {
			why := fmt.Sprintf("the loop of step %s reached max: %d passes and waits for a person", stepCalledIn(e.steps, c), maxN)
			r.stand(c, CauseLoop, why, "stand.why_loop_reached", stepCalledIn(e.steps, c), maxN)
		} else {
			r.cancel = append(r.cancel, ClockCancel{})
			return
		}
	}
	if e.iters == nil {
		e.iters = map[string]int{}
	}
	for c, info := range f.Loops {
		e.iters[c] = info.Iter
	}
	for _, s := range e.steps {
		num := StepNum(s)
		switch f.Marks[num] {
		case "wait":
			r.waiting(s, f)
		case "run", "rollback":
			r.running(s, f)
		default:
			r.cancel = append(r.cancel, ClockCancel{Step: num})
		}
	}
}

func (r *recon) predecessorsDone(s Step, f Fold) bool {
	after, _ := s["after"].([]any)
	for _, a := range after {
		if !isIn(f.Marks[anyStr(a)], "done", "skip") {
			return false
		}
	}
	return true
}

func (r *recon) waiting(s Step, f Fold) {
	e, num := r.e, StepNum(s)
	r.drop(ClockWithin, num)
	r.drop(ClockHolderWait, num)
	nb, na := asString(s["not_before"]), asString(s["not_after"])
	state := windowOf(s, r.events, r.run, e.now)
	lo, hi := WindowInstants(nb, na, refDay(r.run))
	if overridden(r.events, num) {
		lo, hi = 0, 0
	}
	switch state {
	case "after":
		r.drop(ClockReadyWait, num)
		if r.run.Phase == PhaseRunning {
			r.stand(num, CauseWindow, fmt.Sprintf("the window of step %s passed", stepCalled(s)), "stand.why_window_passed", stepCalled(s))
		}
		return
	case "before":
		r.drop(ClockReadyWait, num)
		r.ensure(Clock{Kind: ClockWindow, Step: num, DueAt: lo})
		if hi != 0 {
			r.ensure(Clock{Kind: ClockWindowClose, Step: num, DueAt: hi})
		}
		return
	}
	if hi != 0 {
		r.ensure(Clock{Kind: ClockWindowClose, Step: num, DueAt: hi})
	}
	if asString(s["kind"]) == "if" || !r.predecessorsDone(s, f) {
		r.drop(ClockReadyWait, num)
		return
	}
	if asString(s["kind"]) == "while" {
		if info := f.Loops[num]; info.Phase == "check" && info.Iter > 0 {
			r.cancelRows(ClockCancel{Kind: ClockReadyWait, Step: num, Fired: true}) // the check of a new pass calls its actor afresh
			r.cancelRows(ClockCancel{Kind: ClockHolderWait, Step: num, Fired: true})
		}
	}
	if loopWaitText(e.steps, f, s) != "" {
		r.cancelRows(ClockCancel{Kind: ClockReadyWait, Step: num, Fired: true}) // a new pass of a loop starts its waiting afresh
		r.cancelRows(ClockCancel{Kind: ClockHolderWait, Step: num, Fired: true})
		return
	}
	if r.run.Phase != PhaseRunning { // a run that stands waits: nothing new is called
		return
	}
	if !r.began(ClockReadyWait, num) { // the first time this round the step is ready: its actor is called, and the row n=0 says so
		r.ensure(Clock{Kind: ClockReadyWait, Step: num, Performer: asString(s["who"]), N: 0, DueAt: e.now, FiredAt: e.now, PostedAt: e.now})
		r.readied = append(r.readied, num)
	}
	r.ensure(Clock{Kind: ClockReadyWait, Step: num, Performer: asString(s["who"]), N: 1, DueAt: e.now + int64(nudgeGap(e.set.ReadyWait, 1)/time.Second)})
}

func (r *recon) running(s Step, f Fold) {
	e, num := r.e, StepNum(s)
	r.cancelRows(ClockCancel{Kind: ClockReadyWait, Step: num, Fired: true}) // the round of waiting is over: the next round of the step begins afresh
	r.drop(ClockWindow, num)
	r.drop(ClockWindowClose, num)
	start := int64(f.Started[num])
	key := strconv.FormatInt(start, 10)
	r.drop(ClockWithin, num, key) // the within of an earlier holder goes
	r.drop(ClockHolderWait, num, key)
	within := durationSecs(asString(s["within"]))
	if within == 0 {
		return
	}
	lo, _ := WindowInstants(asString(s["not_before"]), "", refDay(r.run))
	r.ensure(Clock{Kind: ClockWithin, Step: num, Performer: key, DueAt: withinDue(start, lo, within)})
	for i := len(r.events) - 1; i >= 0; i-- { // an overdue step whose waiting chain is not begun (or was begun again by a person) has its chain
		ev := r.events[i]
		if ev.Step == num && isIn(ev.Ev, markEvs...) {
			break
		}
		if ev.Step == num && ev.Ev == "overdue" && ev.Value == key {
			r.ensure(Clock{Kind: ClockHolderWait, Step: num, Performer: key, N: 1, DueAt: e.now + int64(nudgeGap(e.set.ReadyWait, 1)/time.Second)})
			break
		}
	}
}

// withinDue is when a step that started at `start` is past its within: counted from the later of the start and the not-before (design.md,
// Decision 24), so a step carried over from a local run that began before its window is not overdue before the window opened.
func withinDue(start, notBefore, within int64) int64 {
	if notBefore > start {
		start = notBefore
	}
	return start + within
}

// readyNotice is what the plugin says when steps became ready: it mentions their actors (design.md, Decision 6: a post of the plugin's bot
// reaches an agent only when it mentions that agent's bot).
func (e *clockEnv) readyNotice(run Run, nums []string) *Notice {
	var lines []string
	anyVariants := false
	for _, num := range nums {
		s := e.step(num)
		if s == nil {
			continue
		}
		label := num
		if lp, ok := s["loop"].(string); ok && e.iters[lp] > 1 {
			label = num + e.tr("notice.iteration", e.iters[lp])
		}
		line := e.tr("step.line", label, e.actors(asString(s["who"]), e.tr("actors.or")))
		if say := asString(s["say"]); say != "" {
			line += ": " + say
		}
		if names := variantNames(s); len(names) > 0 {
			anyVariants = true
			line += " (" + e.tr("step.variants", strings.Join(names, ", ")) + ")"
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return nil
	}
	msg := e.tr("clock.ready", run.ID, run.Playbook, strings.Join(lines, "\n- "), startHintFor(e.lang, run, anyVariants))
	if e.plan != nil && e.plan.Mode == "draft" && e.plan.Frame != nil && len(e.plan.Frame.Require) > 0 {
		msg += "\n" + trIn(e.lang, "draft.card_require", strings.Join(e.plan.Frame.Require, "; "))
	}
	return &Notice{Way: "say", Msg: msg}
}

var pluginRunID = regexp.MustCompile(`^run-[0-9a-f]{12}$`) // the id `newRunID` makes; the tool reads only this shape as a run of the plugin

// startHint is the command an actor starts a ready step with: a run the plugin made is marked by its id, a run the tool began and the
// plugin adopted by the name of its playbook (its local id is no id the tool sends to the plugin).
func startHint(run Run) string {
	return startHintIn("en", run)
}

func startHintIn(lang string, run Run) string { return startHintFor(lang, run, false) }

// startHintFor is startHintIn, naming --variant and --why only when a ready step has variants (strict output stays as it was).
func startHintFor(lang string, run Run, variant bool) string {
	name := run.Playbook // a run the tool began keeps its local id: the tool reads that command by the name of the playbook
	if pluginRunID.MatchString(run.ID) {
		name = run.ID
	}
	key := "start.hint"
	if variant {
		key = "start.hint_variant"
	}
	return trIn(lang, key, name)
}

func prefixAt(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = "@" + n
	}
	return out
}

// decide is what a row does when it fires (the table "Clocks" of design.md): the run's changes, a Hold, and what must be said.
func (e *clockEnv) decide(ctx ClockCtx) (ClockFiring, error) {
	row, run := ctx.Clock, ctx.Run
	if run.Authority != AuthorityPlugin || isIn(run.Phase, "finished", "stopped", PhaseLapsed, PhaseDeclined, PhaseCancelled) {
		return ClockFiring{Transition: Transition{Cancel: []ClockCancel{{}}}}, nil // the run is over: its clocks are
	}
	if f := FoldRunWith(e.steps, foldRecords(ctx.Events, e.digest), e.digest, e.dropped, planMode(e.plan)); f.Status == "done" || f.Status == "stopped" {
		return ClockFiring{Transition: Transition{Cancel: []ClockCancel{{}}}}, nil
	}
	moot := ClockFiring{}
	r := e.recon(run, ctx.Events, ctx.Clocks)
	done := func(n *Notice) (ClockFiring, error) { return ClockFiring{Transition: r.transition(), Notice: n}, nil }
	switch row.Kind {
	case ClockGoCard:
		if run.Phase != PhaseRequested || run.GoCard != "" {
			return moot, nil
		}
		r.emit(e.stamp("go-card-due", "", "", "the quiet hours ended"))
		return done(&Notice{Way: "gocard"})

	case ClockGoRemind:
		if run.Phase != PhaseRequested || run.GoCard != row.Performer {
			return moot, nil
		}
		for _, o := range ctx.Others { // the lapse is due as well (downtime): it says it, the reminder would only come before it
			if o.Kind == ClockGoLapse && o.FiredAt == 0 && o.DueAt <= e.now {
				return moot, nil
			}
		}
		if in, end := e.set.Quiet.At(e.now); in {
			return ClockFiring{Hold: end}, nil
		}
		r.emit(e.stamp("go-reminded", "", strconv.Itoa(row.N), ""))
		next := e.now + int64(e.set.RemindEvery/time.Second)<<row.N
		lapse := int64(0)
		for _, o := range ctx.Others {
			if o.Kind == ClockGoLapse && o.FiredAt == 0 {
				lapse = o.DueAt
			}
		}
		if row.N < maxChain && !e.set.lateForReminder(next, lapse) { // none in the last tenth of the card's life
			r.ensure(Clock{Kind: ClockGoRemind, Performer: row.Performer, N: row.N + 1, DueAt: next})
		}
		return done(&Notice{Way: "say", Msg: e.tr("clock.go_remind", strings.Join(e.approverMentions, " "), run.ID, run.Playbook)})

	case ClockGoLapse:
		if run.Phase != PhaseRequested {
			return moot, nil
		}
		r.run.Phase = PhaseLapsed
		r.dirty = true
		r.emit(e.stamp("go-lapsed", "", "", "nobody pressed the go in time"))
		r.drop(ClockGoRemind, "")
		return done(&Notice{Way: "lapsed", To: []string{run.StartedBy}, Card: run.GoCard,
			Msg: e.tr("clock.go_lapsed", run.ID, run.Playbook, e.set.GoWithin)})

	case ClockWindow:
		if !isIn(run.Phase, PhaseRunning, PhaseStood) || FoldRunWith(e.steps, foldRecords(ctx.Events, e.digest), e.digest, e.dropped, planMode(e.plan)).Marks[row.Step] != "wait" {
			return moot, nil
		}
		r.emit(e.stamp("window-open", row.Step, "", ""))
		r.reconcile()
		return done(e.readyNotice(run, r.readied))

	case ClockWindowClose:
		if run.Phase != PhaseRunning || FoldRunWith(e.steps, foldRecords(ctx.Events, e.digest), e.digest, e.dropped, planMode(e.plan)).Marks[row.Step] != "wait" {
			return moot, nil
		}
		if end := e.holdStand(run, ctx.Events, FoldRunWith(e.steps, foldRecords(ctx.Events, e.digest), e.digest, e.dropped, planMode(e.plan))); end > 0 {
			return ClockFiring{Hold: end}, nil
		}
		r.stand(row.Step, CauseWindow, fmt.Sprintf("the window of step %s passed", stepCalledIn(e.steps, row.Step)), "stand.why_window_passed", stepCalledIn(e.steps, row.Step))
		return done(r.stood)

	case ClockReadyWait, ClockHolderWait:
		return e.chain(ctx, r)

	case ClockWithin:
		f := FoldRunWith(e.steps, foldRecords(ctx.Events, e.digest), e.digest, e.dropped, planMode(e.plan))
		if f.Marks[row.Step] != "run" || strconv.FormatInt(int64(f.Started[row.Step]), 10) != row.Performer {
			return moot, nil
		}
		s := e.step(row.Step)
		who := e.actors(f.Holder[row.Step].By, " ")
		called := loopCalled(e.lang, e.steps, f, row.Step)
		r.emit(e.stamp("overdue", row.Step, row.Performer, fmt.Sprintf("step %s is past its within (%s)", called, asString(s["within"]))))
		r.ensure(Clock{Kind: ClockHolderWait, Step: row.Step, Performer: row.Performer, N: 1, DueAt: e.now + int64(nudgeGap(e.set.ReadyWait, 1)/time.Second)})
		msg := e.tr("clock.overdue", run.ID, run.Playbook, called, asString(s["within"]), who)
		if c := e.plan.Curator; c != "" {
			return done(&Notice{Way: "say", Msg: e.actors(c, " ") + " " + msg, Overdue: row.Step})
		}
		return done(&Notice{Way: "tell", To: []string{run.StartedBy}, Msg: msg, Overdue: row.Step})
	}
	return moot, nil
}

// holdStand is when a stand that a clock brings about may be said: a run is not stood at night, unless a window of the run is open (people are
// at work in it, design.md Decision 23); 0 when it may be said now.
func (e *clockEnv) holdStand(run Run, evs []RunEvent, f Fold) int64 {
	in, end := e.set.Quiet.At(e.now)
	if !in {
		return 0
	}
	for _, s := range e.steps {
		if isIn(f.Marks[StepNum(s)], "wait", "run") && (asString(s["not_before"]) != "" || asString(s["not_after"]) != "") && windowOf(s, evs, run, e.now) == "open" {
			return 0
		}
	}
	return end
}

// loopCalled is stepCalledIn with the pass when the step is of a loop body and the pass is above the first.
func loopCalled(lang string, steps []Step, f Fold, num string) string {
	called := stepCalledIn(steps, num)
	if s := stepByNum(steps, num); s != nil {
		if lp, ok := s["loop"].(string); ok && f.Loops[lp].Iter > 1 {
			called += trIn(lang, "step.iteration", f.Loops[lp].Iter)
		}
	}
	return called
}

// chain is a step's waiting: the actor of a ready step, or the holder of an overdue one, is mentioned again up to six times (maxNudges) with doubling
// gaps; when the chain ends with no mark the run stands. A person is reminded by a mention in the thread and not in the quiet hours.
func (e *clockEnv) chain(ctx ClockCtx, r *recon) (ClockFiring, error) {
	row, run := ctx.Clock, ctx.Run
	f := FoldRunWith(e.steps, foldRecords(ctx.Events, e.digest), e.digest, e.dropped, planMode(e.plan))
	holder := row.Kind == ClockHolderWait
	switch {
	case holder && (f.Marks[row.Step] != "run" || strconv.FormatInt(int64(f.Started[row.Step]), 10) != row.Performer):
		return ClockFiring{}, nil
	case !holder && (f.Marks[row.Step] != "wait" || !r.began(ClockReadyWait, row.Step)):
		return ClockFiring{}, nil
	}
	if run.Phase != PhaseRunning { // a run that stands waits for its person: the chain waits with it
		return ClockFiring{Hold: e.now + int64(e.set.ReadyWait/time.Second)}, nil
	}
	if until := pausedUntil(ctx.Events, row.Step); until > e.now { // a paused step: neither a nudge nor the stand before the pause ends
		return ClockFiring{Hold: until}, nil
	}
	s := e.step(row.Step)
	called := stepCalledIn(e.steps, row.Step)
	person := len(e.people[row.Step]) > 0 // a step of people: she is reminded in the thread by a mention, and not in the quiet hours
	if row.N > maxNudges {
		if end := e.holdStand(r.run, ctx.Events, f); end > 0 {
			return ClockFiring{Hold: end}, nil
		}
		why := fmt.Sprintf("nobody started step %s", called)
		whyID := "stand.why_not_started"
		cause := CauseReady
		if holder {
			why, whyID, cause = fmt.Sprintf("the holder of step %s did not answer", called), "stand.why_holder", CauseHolder
		}
		r.stand(row.Step, cause, why, whyID, called)
		return ClockFiring{Transition: r.transition(), Notice: r.stood}, nil
	}
	if person {
		if in, end := e.set.Quiet.At(e.now); in {
			return ClockFiring{Hold: end}, nil
		}
	}
	gap := int64(nudgeGap(e.set.ReadyWait, row.N+1) / time.Second)
	r.ensure(Clock{Kind: row.Kind, Step: row.Step, Performer: row.Performer, N: row.N + 1, DueAt: e.now + gap})
	ev := "step-nudged"
	var n *Notice
	switch {
	case holder && person:
		ev = "holder-nudged"
		n = &Notice{Way: "tell", To: e.people[row.Step], Msg: e.tr("clock.nudge_holder_person", run.ID, called)}
	case holder:
		ev = "holder-nudged"
		n = &Notice{Way: "say", Msg: e.tr("clock.nudge_holder", e.actors(f.Holder[row.Step].By, " "), run.ID, called)}
	case person:
		n = &Notice{Way: "tell", To: e.people[row.Step], Msg: e.tr("clock.nudge_person", run.ID, called)}
	default:
		m := e.actors(asString(s["who"]), " ")
		n = &Notice{Way: "say", Msg: e.tr("clock.nudge", run.ID, m, called)}
	}
	r.emit(e.stamp(ev, row.Step, strconv.Itoa(row.N), ""))
	return ClockFiring{Transition: r.transition(), Notice: n}, nil
}
