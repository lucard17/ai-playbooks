package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

// The run watchdog (D83): a plugin run in `running` whose step in hand (taken or not) has passed its deadline is asked about at once, on the tick
// that sees it, and only a person ends the run. The state is kept in the table of ordered cards, which has a place for it already: an ask card is
// an order of the kind `watchdog` (one open at a time for a run), and a person's "keep waiting" or "postpone" is an order of the kind
// `watchdog-hold` that stays open until the time it holds to. What both say about the episode they belong to (the step and the moment it
// became current) is the JSON in the order's `why`; no column and no migration is added.

const (
	OrderWatchdog     = "watchdog"      // the ask card of a stale step: keep waiting, postpone, end the run
	OrderWatchdogHold = "watchdog-hold" // a person's answer that holds the question back: it stays open until `expires_at`

	defaultStepStale = 24 * 3600
	watchAskAgain    = 3 * 86400       // the next ask comes this long after the previous one when nobody pressed
	watchWeekly      = 7 * 86400       // and, after the fifth ask, this long
	watchLoudAt      = 3               // from the third ask (after the second lapse) the runs channel hears it too
	watchWeeklyAfter = watchLoudAt + 2 // the runs channel hears it three times; then once a week until a person presses
	watchEvery       = 60              // seconds between two passes of the watchdog
	watchRetry       = 300             // seconds before a card that could not be drawn or kept is tried again; it doubles up to an hour
	watchPending     = "pending:"      // the card key of an order kept before its card is drawn
	watchNobody      = "nobody:"       // the card key of an attempt that had nobody to ask: it counts as a lapsed ask
)

// watchLadder is what "postpone for ..." offers, as the term ladder of a standing agreement does.
var watchLadder = []struct {
	label string
	secs  int64
}{{"1h", 3600}, {"4h", 4 * 3600}, {"1d", 86400}, {"3d", 3 * 86400}, {"7d", 7 * 86400}}

const (
	watchOptKeep = 1
	watchOptEnd  = 2 + 5 // keep, five postpones, end
)

// stepStaleAfter is how many seconds a step with no `within:` may be in hand before the watchdog asks: the setting StepStaleAfter, read as StaleAfter is
// (whole hours or days, 1h to 90d), else a day.
func (p *Plugin) stepStaleAfter() int64 {
	raw := strings.TrimSpace(p.settings().StepStaleAfter)
	if raw == "" {
		return defaultStepStale
	}
	if secs, ok := parseStaleAfter(raw); ok {
		return secs
	}
	if _, seen := p.staleSaid.LoadOrStore("step:"+raw, true); !seen {
		p.logf("ai-playbooks: the setting StepStaleAfter %q is not a whole number of hours or days from 1h to 90d (for example 12h or 2d): 24h is used", clip(raw, 40))
	}
	return defaultStepStale
}

// watchEp is what an order of the watchdog says of its episode: the step in hand, the moment it became current (the anchor), the span that was
// counted from it, how many answers had held the question back by then (the generation, so that an answer begins the count again) and which ask
// of the generation it is.
type watchEp struct {
	Step   string `json:"step"`
	Anchor int64  `json:"anchor"`
	Span   int64  `json:"span"`
	Gen    int    `json:"gen"`
	Ask    int    `json:"ask,omitempty"`
}

func (e watchEp) json() string {
	b, _ := json.Marshal(e)
	return string(b)
}

func epOf(o Order) watchEp {
	var e watchEp
	_ = json.Unmarshal([]byte(o.Why), &e)
	return e
}

// watchStep is the step the watchdog looks at: the one in hand whose deadline comes first.
type watchStep struct {
	num                    string
	anchor, span, deadline int64
}

// watchSteps are the steps in hand of a run that is running, each with its deadline, the earliest first: a started step, or a ready one that nobody took;
// the step's own `within:` counts, else `stale` seconds. The count begins at the latest of the moment the step became current (mandateStepStart, D78: the
// role's own marks of the step and the marks of other steps do not move it, a loop pass does) with the failures of the step itself left out (a retry
// after `else fix` or `else rollback` is no new count), the go of the run and its leaving the queue, and the opening of the step's not-before window.
// When a step was stopped and left the run waiting for a person there is no step in hand: the step is "—" and the count begins at the last mark.
func (e *clockEnv) watchSteps(run Run, evs []RunEvent, f Fold, stale int64) []watchStep {
	if f.Status == "done" {
		return nil
	}
	var out []watchStep
	r := e.recon(run, evs, nil)
	for _, s := range e.steps {
		num := StepNum(s)
		switch f.Marks[num] {
		case "run", "rollback":
		case "wait":
			if !r.predecessorsDone(s, f) || windowOf(s, evs, run, e.now) != "open" {
				continue
			}
		default:
			continue
		}
		span := durationSecs(asString(s["within"]))
		if span == 0 {
			span = stale
		}
		start := e.watchStart(run, evs, s, num)
		out = append(out, watchStep{num, start, span, start + span})
	}
	if len(out) == 0 && f.Status == "stopped" {
		at := run.StartedAt
		for _, ev := range evs {
			if isIn(ev.Ev, markEvs...) {
				at = max(at, int64(ev.TS))
			}
		}
		out = append(out, watchStep{"—", at, stale, at + stale})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].deadline < out[j].deadline })
	return out
}

// watchStart is where the watchdog's count of a step begins.
func (e *clockEnv) watchStart(run Run, evs []RunEvent, s Step, num string) int64 {
	recs := foldRecords(evs, e.digest)
	kept := make([]RunEvent, 0, len(recs))
	for _, r := range recs {
		if !(r.Step == num && r.Ev == "fail") { // a failure of the step itself starts a retry, not a new count
			kept = append(kept, r)
		}
	}
	start, _ := mandateStepStart(e.steps, kept, e.digest, num, run, e.dropped, planMode(e.plan))
	at := max(int64(start), run.GoAt, run.StartedAt)
	for _, ev := range evs {
		if ev.Ev == "run-started" { // the run left the queue
			at = max(at, int64(ev.TS))
		}
	}
	if nb := asString(s["not_before"]); nb != "" && !overridden(evs, num) { // a step that waited for its window counts from its opening
		lo, _ := WindowInstants(nb, "", refDay(run))
		at = max(at, lo)
	}
	return at
}

func watchLine(runID, step string, anchor int64) string {
	return fmt.Sprintf("watchdog run %s step %s since %d", runID, step, anchor)
}

// ageText is a span of seconds as people read it: days and hours, hours and minutes, or minutes.
func ageText(secs int64) string {
	switch {
	case secs >= 86400:
		return fmt.Sprintf("%dd %dh", secs/86400, secs%86400/3600)
	case secs >= 3600:
		return fmt.Sprintf("%dh %dm", secs/3600, secs%3600/60)
	}
	return fmt.Sprintf("%dm", secs/60)
}

// watchWant is what a pass decided to do for one run: ask about one step (the n-th ask of the count).
type watchWant struct {
	run Run
	env *clockEnv
	f   Fold
	cur watchStep
	gen int
	n   int
}

// watchLook is the steps in hand of a run at `now`, with the environment and the journal they were read from.
func (p *Plugin) watchLook(run Run, now int64) (*clockEnv, []RunEvent, Fold, []watchStep, error) {
	env, err := p.clockEnvOf(run)
	if err != nil {
		return nil, nil, Fold{}, nil, err
	}
	env.now = now
	evs, err := p.store.RunEvents(run.ID)
	if err != nil {
		return nil, nil, Fold{}, nil, err
	}
	f := FoldRunWith(env.steps, foldRecords(evs, env.digest), env.digest, env.dropped, planMode(env.plan))
	return env, evs, f, env.watchSteps(run, evs, f, p.stepStaleAfter()), nil
}

// watchPlan is the first half of the watchdog's pass (at most once in watchEvery): it closes what belongs to another step or another moment, or to a run
// that is not running, and decides which runs are asked about now. A pause of a step's reminders does not silence it. The memory of a pass (when it was,
// when a card may be drawn again) is per node: another node only costs a pass more.
func (p *Plugin) watchPlan(now int64) []watchWant {
	p.watchMu.Lock()
	due := now-p.watchedAt >= watchEvery
	if due {
		p.watchedAt = now
	}
	p.watchPosted = nil // what was said in the last pass is not what is said in this one
	p.watchMu.Unlock()
	if !due {
		return nil
	}
	runs, err := p.store.Runs("", 0)
	if err != nil {
		p.logf("the watchdog could not read the runs: %v", err)
		return nil
	}
	open, err := p.store.OpenOrders(now)
	if err != nil {
		p.logf("the watchdog could not read the open orders: %v", err)
		return nil
	}
	held := map[string][]Order{}
	for _, o := range open {
		if o.Kind == OrderWatchdog || o.Kind == OrderWatchdogHold {
			held[o.Target] = append(held[o.Target], o)
		}
	}
	var wants []watchWant
	running := map[string]bool{}
	for _, run := range runs {
		if run.Authority != AuthorityPlugin || run.Phase != PhaseRunning {
			continue
		}
		running[run.ID] = true
		env, _, f, steps, err := p.watchLook(run, now)
		if err != nil {
			continue // the run's plan or journal could not be read: what it holds stays until it can be
		}
		matches := func(o Order, st watchStep) bool {
			ep := epOf(o)
			return ep.Step == st.num && ep.Anchor == st.anchor
		}
		inHand := func(o Order) bool {
			for _, st := range steps {
				if matches(o, st) {
					return true
				}
			}
			return false
		}
		openCard := false
		for _, o := range held[run.ID] {
			if !inHand(o) {
				p.watchClose(run, o, now, true) // the run moved on: another step in hand, or a new count
			} else if o.Kind == OrderWatchdog {
				openCard = true
			}
		}
		if openCard || p.watchRetryAt(run.ID) > now {
			continue // one open card for a run
		}
		staleNow := false
		for _, st := range steps {
			staleNow = staleNow || now >= st.deadline
		}
		if !staleNow {
			continue
		}
		asks, err1 := p.store.OrdersOf(OrderWatchdog, run.ID)
		holds, err2 := p.store.OrdersOf(OrderWatchdogHold, run.ID)
		if err1 != nil || err2 != nil {
			p.logf("run %s: the watchdog's orders were not read: %v %v", run.ID, err1, err2)
			continue
		}
		for _, st := range steps { // the earliest deadline among the steps whose question is not held back
			if now < st.deadline {
				continue
			}
			gen, holding := 0, false
			for _, h := range holds {
				if matches(h, st) {
					gen++
					holding = holding || h.DoneAt == 0 && h.ExpiresAt > now // an answer holds the question back
				}
			}
			var mine []Order
			for _, a := range asks {
				if matches(a, st) && epOf(a).Gen == gen && !strings.HasPrefix(a.Card, watchPending) {
					mine = append(mine, a)
				}
			}
			sort.SliceStable(mine, func(i, j int) bool {
				return mine[i].At < mine[j].At || mine[i].At == mine[j].At && mine[i].Card < mine[j].Card
			})
			gap := int64(watchAskAgain)
			if len(mine) >= watchWeeklyAfter {
				gap = watchWeekly
			}
			// a card that was closed with no answer (a stand, a window) counts as lapsed: the next ask comes after the gap from when it was drawn
			if holding || len(mine) > 0 && now < mine[len(mine)-1].At+gap {
				continue
			}
			wants = append(wants, watchWant{run: run, env: env, f: f, cur: st, gen: gen, n: len(mine) + 1})
			break
		}
	}
	for target, list := range held { // a run that is not running any more: what it left open goes, and nothing is said of it
		if running[target] {
			continue
		}
		run, err := p.store.Run(target)
		if err != nil && !errors.Is(err, ErrNotFound) {
			continue // a read that failed for a moment is no reason to close a card
		}
		if err == nil && run.Phase == PhaseRunning && run.Authority == AuthorityPlugin {
			continue
		}
		for _, o := range list {
			p.watchClose(Run{ID: target}, o, now, false)
		}
	}
	return wants
}

// watchPass is the watchdog's part of a tick, before the clocks fire: so that the overdue notice of a step the watchdog has just asked about is not said as
// well (watchSkips), and is said when the watchdog could not post.
func (p *Plugin) watchPass(now int64) {
	for _, w := range p.watchPlan(now) {
		p.watchAsk(w, now)
	}
}

// watchSkips says the watchdog posted about the step in this pass: the overdue notice of the step is not said (the watchdog's post names it).
func (p *Plugin) watchSkips(runID, step string) bool {
	p.watchMu.Lock()
	defer p.watchMu.Unlock()
	return p.watchPosted[runID+"|"+step]
}

func (p *Plugin) watchRetryAt(runID string) int64 {
	p.watchMu.Lock()
	defer p.watchMu.Unlock()
	return p.watchBackoff[runID]
}

// watchFailed puts off the next try for the run: five minutes, doubling up to an hour.
func (p *Plugin) watchFailed(runID string, now int64) {
	p.watchMu.Lock()
	defer p.watchMu.Unlock()
	if p.watchBackoff == nil {
		p.watchBackoff, p.watchFails = map[string]int64{}, map[string]int{}
	}
	n := p.watchFails[runID]
	p.watchFails[runID] = n + 1
	p.watchBackoff[runID] = now + min(int64(watchRetry)<<n, 3600)
}

func (p *Plugin) watchWorked(runID string) {
	p.watchMu.Lock()
	defer p.watchMu.Unlock()
	delete(p.watchBackoff, runID)
	delete(p.watchFails, runID)
}

// watchClose finishes an open order of the watchdog and closes its card; say tells the run's thread once that the run moved on.
func (p *Plugin) watchClose(run Run, o Order, now int64, say bool) {
	if err := p.store.FinishOrder(o.Card, now); err != nil {
		p.logf("run %s: the watchdog order %s was not finished: %v", o.Target, o.Card, err)
		return
	}
	if o.Kind == OrderWatchdog {
		_ = p.orderer().Close(o.Card)
		if say && run.Thread != "" {
			_ = p.post(run, p.tr("watchdog.moved_on", epOf(o).Step), 0)
		}
	}
}

func (p *Plugin) watchOptions(lang string) (labels, explain []string) {
	labels = append(labels, trIn(lang, "watchdog.opt_keep"))
	explain = append(explain, trIn(lang, "watchdog.explain_keep"))
	for _, l := range watchLadder {
		labels = append(labels, trIn(lang, "watchdog.opt_postpone", l.label))
		explain = append(explain, trIn(lang, "watchdog.explain_postpone", l.label))
	}
	return append(labels, trIn(lang, "watchdog.opt_end")), append(explain, trIn(lang, "watchdog.explain_end"))
}

func (p *Plugin) watchSpec(lang string, run Run, cur watchStep, to []string, called string, over int64) map[string]any {
	labels, explain := p.watchOptions(lang)
	ctx := watchLine(run.ID, cur.num, cur.anchor) + "\n" + trIn(lang, "watchdog.question", run.ID, called)
	if link := p.runLink(run.ID); link != "" {
		ctx += " " + link
	}
	part := map[string]any{
		"title":   clipRunes(trIn(lang, "watchdog.title", run.ID, called), 300),
		"text":    clipRunes(trIn(lang, "watchdog.text", ageText(cur.span), ageText(over)), 600),
		"options": labels,
		"explain": explain,
		"rec":     watchOptKeep,
	}
	return map[string]any{"context": ctx, "parts": []any{part}, "to": to, "mention": to}
}

var loginShape = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// watchMentions is who the post names: the starter, the actors of the step, the curator and the approvers, each account once, by the name the server resolves, never
// a name that reaches a whole channel.
func (p *Plugin) watchMentions(run Run, env *clockEnv, step string, to []string) (string, bool) {
	var tokens []string
	seen := map[string]bool{}
	add := func(t string) {
		if k := strings.ToLower(t); !seen[k] {
			seen[k] = true
			tokens = append(tokens, t)
		}
	}
	for _, t := range strings.Fields(p.mention([]string{run.StartedBy})) {
		add(t)
	}
	var named []string
	if s := env.step(step); s != nil {
		named = append(named, env.actors(asString(s["who"]), " "))
	}
	if c := env.plan.Curator; c != "" {
		named = append(named, env.actors(c, " ")) // the curator is told of what is overdue, as the overdue notice told her
	}
	owner, _ := p.store.Owner(run.Playbook)
	for _, n := range named {
		shown, failed := p.unfoldActors(owner, n)
		if failed {
			return "", false
		}
		for _, t := range strings.Fields(shown) {
			add(t)
		}
	}
	book := p.actorBookOf(owner)
	for _, l := range to {
		if k := strings.ToLower(l); loginShape.MatchString(k) && !isIn(k, "all", "here", "channel") {
			add(book.loginMention(l))
		}
	}
	return strings.Join(tokens, " "), true
}

// watchAsk asks: the order is kept first (a pending one, so that a store that cannot keep it costs no card), then the card to the approvers who confirm
// is drawn and kept as the order, then one post in the run's thread mentions the starter, the actors of the step, the curator and the approvers; from the
// third ask the runs channel hears it too. When nobody can be asked the attempt is counted all the same and said at once in the runs channel. A failure of
// the table or of the card puts the next try off by five minutes, doubling up to an hour.
func (p *Plugin) watchAsk(w watchWant, now int64) {
	run, env, cur := w.run, w.env, w.cur
	called := loopCalled(env.lang, env.steps, w.f, cur.num)
	over := now - cur.deadline
	ep := watchEp{Step: cur.num, Anchor: cur.anchor, Span: cur.span, Gen: w.gen, Ask: w.n}
	to := env.approvers
	if len(to) == 0 {
		p.watchNoOne(w, ep, called, now)
		return
	}
	who, ok := p.watchMentions(run, env, cur.num, to)
	if !ok {
		p.watchFailed(run.ID, now) // the bots of the server could not be listed
		return
	}
	ttl := int(min(p.stepStaleAfter(), watchAskAgain))
	pending := Order{Card: fmt.Sprintf("%s%s:%d", watchPending, run.ID, now), Kind: OrderWatchdog, Target: run.ID, Why: ep.json(), By: "ai-playbooks", At: now, ExpiresAt: now + int64(ttl)}
	if err := p.store.AddOrder(pending); err != nil {
		if !errors.Is(err, ErrOrderOpen) {
			p.logf("run %s: the watchdog's order was not kept: %v", run.ID, err)
			p.watchFailed(run.ID, now)
		}
		return
	}
	team := ""
	if ch, appErr := p.API.GetChannel(run.Channel); appErr == nil && ch != nil {
		team = ch.TeamId
	}
	card, err := p.orderer().Order(CardOrder{Channel: run.Channel, Root: run.Thread, TeamID: team, ID: newConfirmID(), Kind: "ask", Q: newAskQ(),
		Spec: p.watchSpec(p.lang(), run, cur, to, called, over), To: to, Mention: to, TTL: ttl})
	_ = p.store.FinishOrder(pending.Card, now) // the pending order has done its work: the card's own takes its place
	if err != nil {
		p.logf("run %s: the watchdog's card could not be drawn: %v", run.ID, err)
		p.watchFailed(run.ID, now)
		return
	}
	if err := p.store.AddOrder(Order{Card: card, Kind: OrderWatchdog, Target: run.ID, Why: ep.json(), By: "ai-playbooks", At: now, ExpiresAt: now + int64(ttl)}); err != nil {
		_ = p.orderer().Close(card)
		p.logf("run %s: the watchdog's order was not kept: %v", run.ID, err)
		p.watchFailed(run.ID, now)
		return
	}
	p.watchWorked(run.ID)
	since := time.Unix(cur.anchor, 0).UTC().Format("2006-01-02 15:04 UTC")
	msg := who + " " + env.tr("watchdog.post", run.ID, run.Playbook, called, since, ageText(cur.span), ageText(over))
	if err := p.deliver(run, Notice{Way: "say", Msg: msg}, 0, false); err != nil {
		p.logf("run %s: the watchdog's post was not made: %v", run.ID, err)
	} else {
		p.watchMu.Lock()
		if p.watchPosted == nil {
			p.watchPosted = map[string]bool{}
		}
		p.watchPosted[run.ID+"|"+cur.num] = true
		p.watchMu.Unlock()
	}
	if w.n >= watchLoudAt {
		p.watchLoud(run, p.tr("watchdog.loud", run.ID, run.Playbook, called, ageText(now-cur.anchor), w.n-1))
	}
}

// watchNoOne is an ask with nobody to ask: the approvers of the playbook are not among the confirmers of the server. It is said at once in the runs
// channel, and counted as a lapsed ask, so that the next attempt comes after the gap and not at every pass.
func (p *Plugin) watchNoOne(w watchWant, ep watchEp, called string, now int64) {
	run := w.run
	if err := p.store.AddOrder(Order{Card: fmt.Sprintf("%s%s:%d", watchNobody, run.ID, now), Kind: OrderWatchdog, Target: run.ID, Why: ep.json(), By: "ai-playbooks", At: now, ExpiresAt: now}); err != nil {
		p.logf("run %s: the watchdog's attempt was not kept: %v", run.ID, err)
		p.watchFailed(run.ID, now)
		return
	}
	p.logf("run %s: the watchdog has nobody to ask: the approvers are not among the confirmers of this server", run.ID)
	p.watchLoud(run, p.tr("watchdog.nobody", run.ID, run.Playbook, called, ageText(now-w.cur.anchor)))
}

// watchLoud says it where more people read: the runs channel, with the link to the thread.
func (p *Plugin) watchLoud(run Run, text string) {
	ch, bad := p.runChannel()
	bot, err := p.botUserID()
	if bad != nil || err != nil {
		p.logf("run %s: the watchdog's loud post was not made: no runs channel or no bot", run.ID)
		return
	}
	msg := withLink(text, p.permalink(run.Thread))
	if _, appErr := p.API.CreatePost(&model.Post{UserId: bot, ChannelId: ch.Id, Message: msg}); appErr != nil {
		p.logf("run %s: the watchdog's loud post failed: %v", run.ID, appErr)
	}
}

// ── the press on the ask card ───────────────────────────────────────────────────────────────────────────────────

// watchdogAskMatches checks the ask card the press came on: its question names this run, this step and this moment, and its options are the ones the
// plugin draws (so a bot cannot smuggle in another meaning for a number).
func (p *Plugin) watchdogAskMatches(spec map[string]any, runID string, ep watchEp) bool {
	if spec == nil || !inContext(spec, watchLine(runID, ep.Step, ep.Anchor)) {
		return false
	}
	parts, _ := spec["parts"].([]any)
	if len(parts) != 1 {
		return false
	}
	part, _ := parts[0].(map[string]any)
	if part == nil || numProp(part, "rec") != watchOptKeep {
		return false
	}
	got := anyStrings(part["options"])
	for _, lang := range []string{"en", "ru"} {
		labels, _ := p.watchOptions(lang)
		if strings.Join(labels, "\n") == strings.Join(got, "\n") {
			return true
		}
	}
	return false
}

// watchPresser checks who pressed, as for the go card of the playbook: a person who is an approver of it and a confirmer of the server.
func (p *Plugin) watchPresser(run Run, uid string) (string, *refusal) {
	owner, err := p.store.Owner(run.Playbook)
	v, verr := p.store.Version(run.Playbook, run.Version)
	if err != nil || verr != nil {
		return "", refuse(503, "the playbook of the run could not be read: try again")
	}
	return p.standingPresser(uid, p.approvers(v, owner))
}

// watchdogPress reads a press on a card of the watchdog; false when the card is not one.
func (p *Plugin) watchdogPress(card, record string) bool {
	o, err := p.store.OrderOfCard(card)
	if err != nil || o.Kind != OrderWatchdog {
		return false
	}
	run, err := p.store.Run(o.Target)
	if p.edgeID() == "" || err != nil || !o.open(p.now().Unix()) { // a card past its life or finished is pressed for nothing
		return true
	}
	ep := epOf(o)
	world := func(c *pressCtx) *pressShape {
		return &pressShape{ask: true, opts: watchOptEnd, refusedMsg: "watchdog.press_refused_who", channel: run.Channel, thread: run.Thread,
			spec:    func(spec map[string]any) bool { return p.watchdogAskMatches(spec, run.ID, ep) },
			presser: func(uid string) (string, *refusal) { return p.watchPresser(run, uid) }}
	}
	act := func(c *pressCtx, r pressResult) bool {
		return p.watchdogAct(o, run, ep, r.login, int(r.option), c.record)
	}
	return p.readPress(pressReader{card: card, record: record, claim: claimAfterShape, world: world, act: act})
}

// watchdogAct carries out a press that passed every check: end the run, or hold the question back (keep waiting: the same span again; postpone: the term
// of the ladder). It says whether its write was done.
func (p *Plugin) watchdogAct(o Order, run Run, ep watchEp, login string, option int, record string) bool {
	now := p.now().Unix()
	cur, err := p.store.Run(run.ID)
	if err != nil {
		return false
	}
	if cur.Phase != PhaseRunning {
		p.watchClose(cur, o, now, false)
		return true
	}
	_, _, _, steps, err := p.watchLook(cur, now)
	if err != nil {
		return false
	}
	still := false
	for _, st := range steps {
		still = still || st.num == ep.Step && st.anchor == ep.Anchor
	}
	if !still { // the step moved on since the card was drawn: nothing is carried out
		p.watchClose(cur, o, now, true)
		return true
	}
	if option == watchOptEnd {
		bot, err := p.botUserID()
		if err != nil {
			return false
		}
		why := "ended by @" + login + " on the watchdog card"
		actors := p.cancelActors(cur)
		got, err := p.cancelNow(cur, login, why, record, bot)
		switch {
		case errors.Is(err, errCancelOver):
			p.watchClose(cur, o, now, false)
			return true
		case err != nil:
			p.logf("run %s: the watchdog's end of the run was not written: %v", run.ID, err)
			return false
		}
		p.watchClose(got, o, now, false)
		p.tell(got, got.StartedBy, p.cancelledPost(got, login, why, actors))
		p.promote(got.Lock)
		return true
	}
	secs := ep.Span
	if option > watchOptKeep {
		secs = watchLadder[option-2].secs
	}
	hold := Order{Card: "hold:" + record, Kind: OrderWatchdogHold, Target: run.ID, Why: ep.json(), By: login, At: now, ExpiresAt: now + secs}
	kept := true
	if err := p.store.AddOrder(hold); errors.Is(err, ErrOrderOpen) {
		kept = false // another answer holds the question already: this one adds nothing and says nothing
	} else if err != nil {
		p.logf("run %s: the watchdog's answer was not kept: %v", run.ID, err)
		return false
	}
	p.watchClose(cur, o, now, false)
	if !kept {
		return true
	}
	until := time.Unix(now+secs, 0).UTC().Format("2006-01-02 15:04 UTC")
	if option == watchOptKeep {
		_ = p.post(cur, p.tr("watchdog.kept", login, ep.Step, ageText(secs), until), 0)
	} else {
		_ = p.post(cur, p.tr("watchdog.postponed", login, ep.Step, ageText(secs), until), 0)
	}
	return true
}
