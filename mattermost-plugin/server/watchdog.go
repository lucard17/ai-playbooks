package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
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
	ExpectWatchdog    = "watchdog"

	defaultStepStale = 24 * 3600
	watchAskAgain    = 3 * 86400 // the next ask comes this long after the previous one when nobody pressed
	watchLoudAt      = 3         // from the third ask (after the second lapse) the runs channel hears it too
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

// watchStepStart is the moment the step in hand became current, or the last mark of the run, whichever is later: the count of its deadline begins there,
// and any mark of the run begins it again. To be unified with mandateStepStart (D78).
func watchStepStart(run Run, evs []RunEvent, f Fold, num string) int64 {
	at := max(run.StartedAt, run.GoAt)
	if isIn(f.Marks[num], "run", "rollback") {
		at = max(at, int64(f.Started[num]))
	}
	for _, e := range evs {
		ts := int64(e.TS)
		if ts > at && (isIn(e.Ev, markEvs...) || e.Ev == "window-open" && e.Step == num || isIn(e.Ev, "unstood", "stand-wait", "window-override")) {
			at = ts
		}
	}
	return at
}

// watchCurrent is the step in hand of a run that is running, with its deadline: a started step, or a ready one that nobody took; the step's own
// `within:` counts, else `stale` seconds. nil when no step is in hand (a step waits for its window, for the steps before it, or the run is done).
func (e *clockEnv) watchCurrent(run Run, evs []RunEvent, f Fold, stale int64) *watchStep {
	var best *watchStep
	r := e.recon(run, evs, nil)
	for _, s := range e.steps {
		num := StepNum(s)
		switch f.Marks[num] {
		case "run", "rollback":
		case "wait":
			if asString(s["kind"]) == "if" || !r.predecessorsDone(s, f) || windowOf(s, evs, run, e.now) != "open" {
				continue
			}
		default:
			continue
		}
		span := durationSecs(asString(s["within"]))
		if span == 0 {
			span = stale
		}
		start := watchStepStart(run, evs, f, num)
		if c := (watchStep{num, start, span, start + span}); best == nil || c.deadline < best.deadline {
			best = &c
		}
	}
	return best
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

// watchAll is the watchdog's part of a tick: every plugin run that is running is looked at, and the open cards of a run that is not running any more are closed.
func (p *Plugin) watchAll(now int64) {
	runs, err := p.store.Runs("", 0)
	if err != nil {
		p.logf("the watchdog could not read the runs: %v", err)
		return
	}
	for _, run := range runs {
		if run.Authority == AuthorityPlugin && !runOver(run.Phase) {
			p.watchRun(run, now)
		}
	}
	open, err := p.store.OpenOrders(now)
	if err != nil {
		return
	}
	for _, o := range open { // a run that is over: what it left open goes
		if o.Kind != OrderWatchdog && o.Kind != OrderWatchdogHold {
			continue
		}
		if run, err := p.store.Run(o.Target); err != nil || runOver(run.Phase) {
			p.watchClose(Run{ID: o.Target}, o, now, false)
		}
	}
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

// watchRun is what the watchdog does for one run on one tick: close what belongs to another step or another moment, and ask when the step in hand is
// past its deadline and nobody holds the question back.
func (p *Plugin) watchRun(run Run, now int64) {
	asks, err := p.store.OrdersOf(OrderWatchdog, run.ID)
	if err != nil {
		p.logf("run %s: the watchdog's orders were not read: %v", run.ID, err)
		return
	}
	holds, err := p.store.OrdersOf(OrderWatchdogHold, run.ID)
	if err != nil {
		p.logf("run %s: the watchdog's orders were not read: %v", run.ID, err)
		return
	}
	var cur *watchStep
	var env *clockEnv
	var evs []RunEvent
	if run.Phase == PhaseRunning {
		if env, err = p.clockEnvOf(run); err != nil {
			return
		}
		env.now = now
		if evs, err = p.store.RunEvents(run.ID); err != nil {
			return
		}
		if f := FoldRun(env.steps, foldRecords(evs, env.digest), env.digest); f.Status != "done" && f.Status != "stopped" {
			cur = env.watchCurrent(run, evs, f, p.stepStaleAfter())
		}
	}
	same := func(o Order) bool {
		ep := epOf(o)
		return cur != nil && ep.Step == cur.num && ep.Anchor == cur.anchor
	}
	for _, o := range append(append([]Order(nil), asks...), holds...) {
		if o.DoneAt == 0 && !same(o) && o.ExpiresAt > now {
			p.watchClose(run, o, now, true) // the run moved on: a mark, or another step in hand
		}
	}
	if cur == nil || now < cur.deadline || pausedUntil(evs, cur.num) > now {
		return
	}
	gen := 0
	for _, h := range holds {
		if same(h) {
			gen++
			if h.DoneAt == 0 && h.ExpiresAt > now {
				return // an answer holds the question back
			}
		}
	}
	var mine []Order
	for _, a := range asks {
		if same(a) && epOf(a).Gen == gen {
			mine = append(mine, a)
		}
	}
	sort.SliceStable(mine, func(i, j int) bool { return mine[i].At < mine[j].At })
	if n := len(mine); n > 0 {
		last := mine[n-1]
		if last.DoneAt != 0 || now < last.At+watchAskAgain {
			return // an answered card, or not yet time for the next (a card never lives longer than that)
		}
	}
	p.watchAsk(run, env, *cur, gen, len(mine)+1, now)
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

// watchAsk asks: the card to the approvers who confirm, then one post in the run's thread that mentions the starter, the actors of the step and the
// approvers (and from the third ask one in the runs channel too). The order is the state: a second card for the run is refused by the table.
func (p *Plugin) watchAsk(run Run, env *clockEnv, cur watchStep, gen, n int, now int64) {
	to := env.approvers
	if len(to) == 0 {
		p.logf("run %s: the watchdog has nobody to ask: the approvers are not among the confirmers of this server", run.ID)
		return
	}
	called := stepCalledIn(env.steps, cur.num)
	over := now - cur.deadline
	team := ""
	if ch, appErr := p.API.GetChannel(run.Channel); appErr == nil && ch != nil {
		team = ch.TeamId
	}
	ttl := int(min(p.stepStaleAfter(), watchAskAgain))
	card, err := p.orderer().Order(CardOrder{Channel: run.Channel, Root: run.Thread, TeamID: team, ID: newConfirmID(), Kind: "ask", Q: newAskQ(),
		Spec: p.watchSpec(p.lang(), run, cur, to, called, over), To: to, Mention: to, TTL: ttl})
	if err != nil {
		p.logf("run %s: the watchdog's card could not be drawn: %v", run.ID, err)
		return
	}
	ep := watchEp{Step: cur.num, Anchor: cur.anchor, Span: cur.span, Gen: gen, Ask: n}
	if err := p.store.AddOrder(Order{Card: card, Kind: OrderWatchdog, Target: run.ID, Why: ep.json(), By: "ai-playbooks", At: now, ExpiresAt: now + int64(ttl)}); err != nil {
		_ = p.orderer().Close(card)
		if !errors.Is(err, ErrOrderOpen) {
			p.logf("run %s: the watchdog's order was not kept: %v", run.ID, err)
		}
		return
	}
	tokens := strings.Fields(p.mention([]string{run.StartedBy}))
	who := ""
	if s := env.step(cur.num); s != nil {
		who = env.actors(asString(s["who"]), " ")
	}
	if who != "" {
		tokens = append(tokens, who)
	}
	for _, l := range to {
		if t := "@" + l; !isIn(t, tokens...) {
			tokens = append(tokens, t)
		}
	}
	since := time.Unix(cur.anchor, 0).UTC().Format("2006-01-02 15:04 UTC")
	msg := strings.Join(tokens, " ") + " " + env.tr("watchdog.post", run.ID, run.Playbook, called, since, ageText(cur.span), ageText(over))
	if err := p.deliver(run, Notice{Way: "say", Msg: msg}, 0, false); err != nil {
		p.logf("run %s: the watchdog's post was not made: %v", run.ID, err)
	}
	if n >= watchLoudAt {
		p.watchLoud(run, called, n-1, now-cur.anchor)
	}
}

// watchLoud says it where more people read: the runs channel, with the link to the thread.
func (p *Plugin) watchLoud(run Run, called string, lapsed int, age int64) {
	ch, bad := p.runChannel()
	bot, err := p.botUserID()
	if bad != nil || err != nil {
		p.logf("run %s: the watchdog's loud post was not made: no runs channel or no bot", run.ID)
		return
	}
	msg := withLink(p.tr("watchdog.loud", run.ID, run.Playbook, called, ageText(age), lapsed), p.permalink(run.Thread))
	if _, appErr := p.API.CreatePost(&model.Post{UserId: bot, ChannelId: ch.Id, Message: msg}); appErr != nil {
		p.logf("run %s: the watchdog's loud post failed: %v", run.ID, appErr)
	}
}

// ── the press on the ask card ───────────────────────────────────────────────────────────────────────────────────

// watchdogAskMatches checks the ask card the press came on: its question names this run, this step and this moment, and its options are the ones the
// plugin draws (so a bot cannot smuggle in another meaning for a number).
func (p *Plugin) watchdogAskMatches(spec map[string]any, runID string, ep watchEp) bool {
	if spec == nil || !strings.Contains(strProp(spec, "context"), watchLine(runID, ep.Step, ep.Anchor)) {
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

// watchPresser checks who pressed: a person who is a confirmer, and an approver of the playbook while the server names no confirmers.
func (p *Plugin) watchPresser(run Run, uid string) (string, *refusal) {
	login, why := p.grantPresser(uid)
	if why != nil {
		return "", why
	}
	if len(p.confirmerLogins()) == 0 {
		owner, err := p.store.Owner(run.Playbook)
		v, verr := p.store.Version(run.Playbook, run.Version)
		if err != nil || verr != nil || !p.approvers(v, owner)[strings.ToLower(login)] {
			return "", refuse(http.StatusForbidden, "%s is not among the approvers of this playbook", login)
		}
	}
	return login, nil
}

// watchdogPress reads a press on a card of the watchdog; false when the card is not one.
func (p *Plugin) watchdogPress(card, record string) bool {
	o, err := p.store.OrderOfCard(card)
	if err != nil || o.Kind != OrderWatchdog {
		return false
	}
	run, err := p.store.Run(o.Target)
	if p.edgeID() == "" || o.DoneAt != 0 || err != nil {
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
	if err := p.store.AddOrder(hold); err != nil && !errors.Is(err, ErrOrderOpen) {
		p.logf("run %s: the watchdog's answer was not kept: %v", run.ID, err)
		return false
	}
	p.watchClose(cur, o, now, false)
	until := time.Unix(now+secs, 0).UTC().Format("2006-01-02 15:04 UTC")
	if option == watchOptKeep {
		_ = p.post(cur, p.tr("watchdog.kept", login, ep.Step, ageText(secs), until), 0)
	} else {
		_ = p.post(cur, p.tr("watchdog.postponed", login, ep.Step, ageText(secs), until), 0)
	}
	return true
}
