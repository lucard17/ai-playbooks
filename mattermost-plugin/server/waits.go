package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Slice 4 of playbook-plugin-run (design.md, Decision 28): what waits for whom. The list of the runs that wait for the viewer, the ping that
// asks and decides nothing, and the timeline of a run that merges its marks with the plugin's own events. Nothing here decides: a press that
// decides stays a card of the edge.

// The kinds of a wait: a go card to press, the card of a run that stands, a step to start or to say where it stands; then the cards that belong
// to no step (D74): the re-agreement of a run, a card that orders a cancel or an archive, a standing agreement, a grant, and the agreement of a
// version from git. A card of these waits for an account when it is among the card's addressees.
const (
	ExpectGo       = "go"
	ExpectCard     = "card"
	ExpectStep     = "step"
	ExpectReagree  = "reagree"
	ExpectOrder    = "order"
	ExpectStanding = "standing"
	ExpectGrant    = "grant"
	ExpectAgree    = "agree"
	// ExpectWatchdog is the ask card of a step that went stale (D83).
	ExpectWatchdog = "watchdog"
)

// WaitView is a run that waits for the viewer, with what is expected of her and since when (design.md, Decision 28).
type WaitView struct {
	RunView
	Expects string  `json:"expects"`
	Step    string  `json:"expects_step,omitempty"`
	Since   float64 `json:"expects_since"`
	// Card is the post of the card that waits for the viewer, for the kinds that are a card; What says which act the card orders (cancel, archive,
	// restore, on, off, or a grant's role and set); Playbook of the embedded run is the card's playbook when it has no run.
	Card string `json:"card,omitempty"`
	What string `json:"expects_what,omitempty"`
}

// waitsOf answers `GET runs?waits=me`: the runs of the plugin that wait for the viewer, the longest wait first. A run waits for an account when
// its go card is addressed to her, when it stands and the card that asks what to do is addressed to her, or when the step in hand is one she
// is named for; a mirror run, a run that has not begun or has ended waits for no one here.
func (p *Plugin) waitsOf(w http.ResponseWriter, uid, playbook string) {
	u, appErr := p.API.GetUser(uid)
	if appErr != nil || u == nil {
		fail(w, http.StatusForbidden, "unknown account")
		return
	}
	login := strings.ToLower(u.Username)
	all, err := p.store.Runs(playbook, 0) // one playbook's runs when asked for (the page of a playbook), else all
	if err != nil {
		storeErr(w, err)
		return
	}
	// the fold the runs list kept of each run says which runs can wait for the viewer: only those, and the runs that have no fold of the
	// state they are in now, have their events read
	folds, err := p.store.RunFolds(playbook)
	if err != nil {
		storeErr(w, err)
		return
	}
	rr := p.newRunReader()
	keys := map[string]string{}
	var cand []Run
	var ids []string
	for _, r := range all {
		if r.Authority != AuthorityPlugin || !isIn(r.Phase, PhaseRequested, PhaseRunning, PhaseStood) {
			continue
		}
		keys[r.ID] = foldKey(r, rr.agreedFor(r))
		if f, ok := folds[r.ID]; ok && f.Key == keys[r.ID] && !mayWaitFor(f, login) {
			continue
		}
		cand, ids = append(cand, r), append(ids, r.ID)
	}
	evs, err := p.store.EventsOfRuns(ids)
	if err != nil {
		storeErr(w, err)
		return
	}
	fresh := map[string]RunFold{}
	addressed := map[string]bool{} // "name@version" -> the viewer is among the addressees of its go card
	toMeOf := func(name string, n int) bool {
		key := name + "@" + strconv.Itoa(n)
		v, ok := addressed[key]
		if !ok {
			v = p.addressedTo(name, n, login)
			addressed[key] = v
		}
		return v
	}
	out := []WaitView{}
	for _, run := range cand {
		d := rr.detail(run, evs[run.ID])
		if f, ok := folds[run.ID]; !ok || f.Key != keys[run.ID] { // read in full: keep its fold, as the list does
			nf := foldOf(run, d.RunView)
			nf.Key = keys[run.ID]
			fresh[run.ID] = nf
		}
		if isIn(d.State, "done", "stopped", "failed") {
			continue
		}
		wv := WaitView{RunView: d.RunView}
		toMe := func() bool { return toMeOf(run.Playbook, run.Version) }
		switch {
		case run.Phase == PhaseRequested:
			if run.GoCard == "" || !toMe() {
				continue
			}
			wv.Expects, wv.Since = ExpectGo, float64(run.StartedAt)
			for _, e := range evs[run.ID] {
				if e.Ev == "go-ordered" && e.Value == run.GoCard {
					wv.Since = e.TS
				}
			}
		case d.State == PhaseStood && run.StandCard != "" && toMe():
			wv.Expects, wv.Since = ExpectCard, float64(run.StoodAt)
		case d.Current != "" && named(d.CurrentWho, login):
			wv.Expects, wv.Step, wv.Since = ExpectStep, d.Current, d.WaitingSince
		default:
			continue
		}
		out = append(out, wv)
	}
	more, err := p.cardWaits(login, playbook, all, rr, evs, toMeOf)
	if err != nil {
		storeErr(w, err)
		return
	}
	out = append(out, more...)
	if len(fresh) > 0 && !rr.failed {
		if err := p.store.SaveRunFolds(fresh); err != nil {
			p.logf("ai-playbooks: the folds of the waits could not be kept: %v", err)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Since < out[j].Since })
	writeJSON(w, http.StatusOK, out)
}

// addressedTo says whether the go card of a version is addressed to the login: the approvers the server's confirmers allow.
func (p *Plugin) addressedTo(playbook string, n int, login string) bool {
	v, err := p.store.Version(playbook, n)
	if err != nil {
		return false
	}
	owner, err := p.store.Owner(playbook)
	if err != nil {
		return false
	}
	to, bad := p.goAddressees(v, owner)
	if bad != nil {
		return false
	}
	for _, a := range to {
		if strings.EqualFold(a, login) {
			return true
		}
	}
	return false
}

// cardWaits are the waits that are cards of the stored rows (D74): the open re-agreement card of a run, the open card that orders a cancel of a
// run or an archive of a playbook, the cards of a standing agreement and of a grant, and the agreement card of a version from git, each when the
// login is among the addressees the card was drawn for (the same lists the cards were addressed by) and the card can still be pressed: a card
// that lapsed is not waited for. A card of a standing agreement or a grant has no expiry stored, so it is worked out from its time and the life
// it was ordered with. `playbook`, when not empty, keeps only the cards of that playbook. Nothing is read that is not stored.
func (p *Plugin) cardWaits(login, playbook string, all []Run, rr *runReader, evs map[string][]RunEvent, toMeOf func(string, int) bool) ([]WaitView, error) {
	now := p.now().Unix()
	byID := map[string]Run{}
	for _, r := range all {
		byID[r.ID] = r
	}
	reagrees, err := p.store.OpenReagrees(now)
	if err != nil {
		return nil, err
	}
	orders, err := p.store.OpenOrders(now)
	if err != nil {
		return nil, err
	}
	var out []WaitView
	// the runs the cards are of: the events of those not read yet are read in one step
	var need []string
	for _, x := range reagrees {
		if _, ok := evs[x.Run]; !ok {
			need = append(need, x.Run)
		}
	}
	for _, o := range orders {
		if _, ok := evs[o.Target]; (o.Kind == OrderCancel || o.Kind == OrderWatchdog) && !ok {
			need = append(need, o.Target)
		}
	}
	more := map[string][]RunEvent{}
	if len(need) > 0 {
		if more, err = p.store.EventsOfRuns(need); err != nil {
			return nil, err
		}
	}
	viewOf := func(id string) (RunView, bool) {
		run, ok := byID[id]
		if !ok || run.Authority != AuthorityPlugin {
			return RunView{}, false
		}
		list, read := evs[id]
		if !read {
			list = more[id]
		}
		d := rr.detail(run, list)
		return d.RunView, !isIn(d.State, "done", "stopped", "failed")
	}
	// the number of the latest version of a playbook, from one read of the numbers (no text of any version is loaded)
	var latest map[string]int
	latestN := func(name string) int {
		if latest == nil {
			latest, err = p.store.LatestVersions()
			if err != nil {
				latest = map[string]int{}
			}
		}
		return latest[name]
	}
	archived := map[string]bool{}
	isArchived := func(name string) bool {
		a, ok := archived[name]
		if !ok {
			a = p.archivedNow(name)
			archived[name] = a
		}
		return a
	}
	of := func(name string) bool { return playbook == "" || name == playbook }
	for _, x := range reagrees {
		if !of(byID[x.Run].Playbook) || !toMeOf(byID[x.Run].Playbook, x.Version) {
			continue
		}
		if v, ok := viewOf(x.Run); ok {
			out = append(out, WaitView{RunView: v, Expects: ExpectReagree, Since: float64(x.At), Card: x.Card})
		}
	}
	for _, o := range orders {
		switch o.Kind {
		case OrderCancel:
			run := byID[o.Target]
			if !of(run.Playbook) || (!strings.EqualFold(o.By, login) && !toMeOf(run.Playbook, run.Version)) {
				continue
			}
			if v, ok := viewOf(o.Target); ok {
				out = append(out, WaitView{RunView: v, Expects: ExpectOrder, Since: float64(o.At), Card: o.Card, What: OrderCancel})
			}
		case OrderWatchdog:
			run := byID[o.Target]
			if !of(run.Playbook) || !toMeOf(run.Playbook, run.Version) {
				continue
			}
			if v, ok := viewOf(o.Target); ok {
				out = append(out, WaitView{RunView: v, Expects: ExpectWatchdog, Since: float64(o.At), Card: o.Card, Step: epOf(o).Step})
			}
		case OrderArchive, OrderRestore:
			n := latestN(o.Target)
			if !of(o.Target) || n == 0 {
				continue
			}
			if strings.EqualFold(o.By, login) || toMeOf(o.Target, n) {
				out = append(out, WaitView{RunView: RunView{Run: Run{Playbook: o.Target}}, Expects: ExpectOrder, Since: float64(o.At), Card: o.Card, What: o.Kind})
			}
		}
	}
	standing, err := p.store.StandingCards("")
	if err != nil {
		return nil, err
	}
	for _, c := range standing {
		if !of(c.Playbook) || now >= p.standingCardEnds(c) || isArchived(c.Playbook) {
			continue
		}
		if n := latestN(c.Playbook); n == 0 || !toMeOf(c.Playbook, n) {
			continue
		}
		out = append(out, WaitView{RunView: RunView{Run: Run{Playbook: c.Playbook}}, Expects: ExpectStanding, Since: float64(c.At), Card: c.Card, What: c.State})
	}
	grants := []GrantCard{}
	if playbook == "" { // a grant card is of a set of playbooks, not of one
		if grants, err = p.store.GrantCards("", "", ""); err != nil {
			return nil, err
		}
	}
	var confirmers []string
	confirmersRead := false
	for _, c := range grants {
		if now >= p.grantCardEnds(c) {
			continue
		}
		if !confirmersRead {
			to, bad := p.grantAddressees()
			if bad == nil {
				confirmers = to
			}
			confirmersRead = true
		}
		if !hasLogin(confirmers, login) {
			continue
		}
		if c.State != "off" { // the consent card goes only to the confirmers who approve every playbook of the set
			items, err := p.grantSnapshot(c.Kind, c.Value)
			if err != nil {
				return nil, err
			}
			if len(items) == 0 {
				continue // the set is gone: nobody may give it
			}
			givers, bad := p.grantGivers(c.Kind, c.Value, items)
			if bad != nil || !hasLogin(givers, login) {
				continue
			}
		}
		out = append(out, WaitView{Expects: ExpectGrant, Since: float64(c.At), Card: c.Card, What: c.State + " " + c.Role + " " + c.Kind + ":" + c.Value})
	}
	agrees, err := p.store.OpenAgreeCards()
	if err != nil {
		return nil, err
	}
	for _, a := range agrees {
		if !of(a.Playbook) || isArchived(a.Playbook) || now >= p.agreeCardEnds(a) || !toMeOf(a.Playbook, a.N) {
			continue
		}
		out = append(out, WaitView{RunView: RunView{Run: Run{Playbook: a.Playbook, Version: a.N}}, Expects: ExpectAgree, Since: float64(a.At), Card: a.Card})
	}
	return out, nil
}

// The cards of a standing agreement, a grant and a version from git keep no expiry; it is the time of the card and the life it was ordered with
// (gocard.go: an agreement card's life is the setting's, a withdraw card lives as long as the term it withdraws, none more than a week).

// standingCardEnds is when the card of a standing agreement can no longer be pressed.
func (p *Plugin) standingCardEnds(c StandingCard) int64 {
	life := int64(p.cardTTL())
	if c.State == "off" {
		life = int64(maxCardTTL)
		if list, err := p.store.Standings(c.Playbook); err == nil {
			var of *Standing // the agreement the card withdraws: the last one of its digest given before the card
			for i, s := range list {
				if s.Digest == c.Digest && s.GivenAt <= c.At && (of == nil || s.GivenAt >= of.GivenAt) {
					of = &list[i]
				}
			}
			if of != nil && of.Until > 0 && of.Until-c.At < life {
				life = of.Until - c.At
			}
		}
	}
	return c.At + life
}

// grantCardEnds is when the card of a grant can no longer be pressed.
func (p *Plugin) grantCardEnds(c GrantCard) int64 {
	life := int64(p.cardTTL())
	if c.State == "off" {
		life = int64(maxCardTTL)
		if g, err := p.store.GrantByID(c.GrantID); err == nil && g.Until > 0 && g.Until-c.At < life {
			life = g.Until - c.At
		}
	}
	return c.At + life
}

// agreeCardEnds is when the agreement card of a version from git can no longer be pressed: the plan's own `Agree within:`, else the setting's.
func (p *Plugin) agreeCardEnds(a OpenAgree) int64 {
	life := int64(p.cardTTL())
	if v, err := p.store.Version(a.Playbook, a.N); err == nil {
		if plan, _ := ParsePlan(v.Text); plan != nil && plan.AgreeLife() > 0 {
			life = min(int64(plan.AgreeLife()/time.Second), int64(maxCardTTL))
		}
	}
	return a.At + life
}

func hasLogin(list []string, login string) bool {
	for _, x := range list {
		if strings.EqualFold(x, login) {
			return true
		}
	}
	return false
}

// named says whether the login is one of the performers a step lists.
func named(who, login string) bool {
	for _, n := range performerNames(who) {
		if strings.EqualFold(n, login) {
			return true
		}
	}
	return false
}

// ── the ping ─────────────────────────────────────────────────────────────────────────────────────────────────────────────

// The limits of a ping (design.md, Decision 28): one per run, step and account per ten minutes, ten per account per hour.
const (
	pingStepGap = 10 * 60
	pingHour    = 60 * 60
	pingPerHour = 10
	maxPingBody = 4096
	evPinged    = "pinged"
)

type pingRequest struct {
	Step string `json:"step"`
}

// pingLimit is a ping the limits refuse: the seconds until it would be taken, and what to tell the person.
type pingLimit struct {
	secs int64
	why  string
}

func (l pingLimit) Error() string { return l.why }

// waitWords says a number of seconds the way a person reads it.
func waitWords(secs int64) string {
	switch {
	case secs == 1:
		return "1 second"
	case secs < 60:
		return strconv.FormatInt(secs, 10) + " seconds"
	case (secs+59)/60 == 1:
		return "1 minute"
	}
	return strconv.FormatInt((secs+59)/60, 10) + " minutes"
}

// mayPing: an approver of the playbook, the account that requested the run, an actor of its plan or its curator; every other account is refused.
func (p *Plugin) mayPing(uid, login string, rc *runCtx) bool {
	if rc.run.StartedBy == uid {
		return true
	}
	if p.approvers(rc.version, rc.owner)[strings.ToLower(login)] {
		return true
	}
	if c := rc.plan.Curator; c != "" && strings.EqualFold(c, login) {
		return true
	}
	for _, s := range rc.plan.Steps {
		if named(asString(s["who"]), login) {
			return true
		}
	}
	return false
}

// pingGap is the refusal of a ping that comes within ten minutes of the account's last ping of the step, nil when it may be taken.
func pingGap(evs []RunEvent, uid, step string, now int64) *pingLimit {
	for _, e := range evs {
		if e.Ev == evPinged && e.Step == step && e.SentBy == uid && now-int64(e.TS) < pingStepGap {
			secs := int64(e.TS) + pingStepGap - now
			return &pingLimit{secs, fmt.Sprintf("you pinged step %s of this run %s ago: wait %s", step, waitWords(now-int64(e.TS)), waitWords(secs))}
		}
	}
	return nil
}

// pingsOf are the times of the pings an account made since the time given, in all the runs of the plugin.
func (p *Plugin) pingsOf(uid string, since int64) ([]int64, error) {
	all, err := p.store.Runs("", 0)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, r := range all {
		if r.Authority == AuthorityPlugin && r.LastAt >= since {
			ids = append(ids, r.ID)
		}
	}
	evs, err := p.store.EventsOfRuns(ids)
	if err != nil {
		return nil, err
	}
	var out []int64
	for _, list := range evs {
		for _, e := range list {
			if e.Ev == evPinged && e.SentBy == uid && int64(e.TS) > since {
				out = append(out, int64(e.TS))
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out, nil
}

func tooManyPings(w http.ResponseWriter, l pingLimit) {
	setHeader(w, "Retry-After", strconv.FormatInt(l.secs, 10))
	writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": l.why, "reason": "rate", "retry_after": l.secs})
}

// ping answers `POST runs/{run}/ping`: one mention of the actor of the step the run waits for, in the run's thread, and a line `pinged` in the run's timeline. It decides nothing.
func (p *Plugin) ping(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	if p.API == nil || !p.knownAccount(uid) {
		fail(w, http.StatusForbidden, "unknown account")
		return
	}
	u, _ := p.API.GetUser(uid)
	id := r.PathValue("run")
	if !validRunID(id) {
		fail(w, http.StatusBadRequest, "bad run id")
		return
	}
	var req pingRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPingBody)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		fail(w, http.StatusBadRequest, "bad body")
		return
	}
	run, err := p.store.Run(id)
	if err != nil {
		storeErr(w, err)
		return
	}
	if run.Authority != AuthorityPlugin || run.Thread == "" {
		fail(w, http.StatusConflict, "this run is a mirror of a journal on another machine: there is no thread of it to ping in")
		return
	}
	rc, err := p.runCtxOf(run)
	if err != nil {
		fail(w, http.StatusInternalServerError, "the playbook of the run cannot be read")
		return
	}
	if !p.mayPing(uid, u.Username, rc) {
		fail(w, http.StatusForbidden, fmt.Sprintf("%s may not ping run %s: only an approver, the account that asked for it, an actor of its playbook or its curator", u.Username, id))
		return
	}
	evs, err := p.store.RunEvents(id)
	if err != nil {
		storeErr(w, err)
		return
	}
	d := p.newRunReader().detail(run, evs)
	if !isIn(d.State, "running", PhaseStood) || d.Current == "" {
		fail(w, http.StatusConflict, fmt.Sprintf("run %s is %s: no step waits for anyone", id, d.State))
		return
	}
	step := req.Step
	if step == "" {
		step = d.Current
	}
	if step != d.Current {
		fail(w, http.StatusConflict, fmt.Sprintf("the run waits for step %s, not for %q", stepCalledIn(rc.plan.Steps, d.Current), step))
		return
	}
	now := p.now().Unix()
	mine, err := p.pingsOf(uid, now-pingHour)
	if err != nil {
		storeErr(w, err)
		return
	}
	if len(mine) >= pingPerHour {
		secs := mine[len(mine)-pingPerHour] + pingHour - now
		tooManyPings(w, pingLimit{secs, fmt.Sprintf("you have pinged ten times in the last hour: wait %s", waitWords(secs))})
		return
	}
	if l := pingGap(evs, uid, step, now); l != nil {
		tooManyPings(w, *l)
		return
	}
	what, who := "", ""
	for _, s := range rc.plan.Steps {
		if StepNum(s) == step {
			what, who = asString(s["what"]), asString(s["who"])
			if say := asString(s["say"]); say != "" { // the step as people read it: its say line, else what it does
				what = say
			}
		}
	}
	// the ping is sent first and written after: a send that failed uses up no limit (design.md, Decision 28)
	actors := ""
	if strings.TrimSpace(who) != "" {
		owner, _ := p.store.Owner(run.Playbook)
		actors = p.shownActorsOf(owner, who, " ")
	}
	err = p.post(run, secretHider(run.Values)(pingMessageIn(p.lang(), actors, p.mentionToken(u), step, what, id)), 0)
	if err != nil {
		p.logf("run %s: the ping of %s was not delivered: %v", id, u.Username, err)
		fail(w, http.StatusBadGateway, "the chat server did not take the ping: nothing is written, try again")
		return
	}
	line := RunEvent{T: time.Unix(now, 0).Format("2006-01-02T15:04:05-0700"), TS: float64(now), Ev: evPinged, Step: step, By: u.Username, SentBy: uid,
		Via: "plugin", Origin: OriginPlugin}
	_, _, err = p.transit(id, "", now, func(tc TransitCtx) (Transition, error) {
		// two pings of the same account at the same moment may both have passed the first look: the second is told so, though its message went
		if l := pingGap(tc.Events, uid, step, now); l != nil {
			return Transition{}, *l
		}
		return Transition{Events: []RunEvent{line}}, nil
	})
	var limit pingLimit
	switch {
	case errors.As(err, &limit):
		tooManyPings(w, limit)
		return
	case err != nil:
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"run": id, "step": step, "delivered": "thread"})
}

// ── the timeline ─────────────────────────────────────────────────────────────────────────────────────────────────────────

// TimelineEntry is one line of the timeline of a run: a mark or an event of the plugin, with the words a person reads. The journal's order is
// the order of the timeline.
type TimelineEntry struct {
	Seq    int     `json:"seq"`
	At     float64 `json:"at"`
	Ev     string  `json:"ev"`
	Step   string  `json:"step,omitempty"`
	By     string  `json:"by,omitempty"`
	As     string  `json:"as,omitempty"`
	SentBy string  `json:"sent_by,omitempty"`
	Plugin bool    `json:"plugin"` // an event the plugin wrote itself, not a mark of an actor
	Label  string  `json:"label"`
	Text   string  `json:"text,omitempty"`
	Iter   int     `json:"iter,omitempty"` // the pass of a step of a loop body (computed from the plan and the journal, never stored)
}

// quietEvents are the lines of the tool's own bookkeeping: kept in the mirror, not in the timeline.
var quietEvents = []string{"notified", "thread"}

// markVerbs say what a mark did to a step.
var markVerbs = map[string]string{"start": "started", "done": "done", "fail": "failed", "stop": "stopped", "rolled-back": "rolled back", "take": "taken over",
	"decide": "decided", "go": "given the go", "skip": "skipped", "rollback": "rolled back", "run": "started",
	"wait": "waiting for its condition"}

// eventLabels say what an event of the plugin's own was; %s is the step, %b the login (see label).
var eventLabels = map[string]string{
	"go-ordered": "go card ordered", "go-card-due": "go card ordered after the quiet hours", "go-held": "go card held for the end of the quiet hours",
	"go-reminded": "go reminder sent", "go-lapsed": "the go lapsed: nobody pressed it in time", "go-declined": "run declined",
	"go-refused": "go refused: the press was not valid", "go-stale": "go card stale: a newer version is in force",
	"run-queued": "run queued for its lock", "run-unqueued": "run left the queue", "run-started": "run started", "run-pinned": "run pinned to a newer version",
	"window-open": "window open", "step-nudged": "reminder sent: nobody started the step", "holder-nudged": "reminder sent: the holder has not answered",
	"nudges-paused": "reminders paused",
	"overdue":       "step overdue", "stood": "run stood", "unstood": "run returned to running", "stand-card": "card ordered: what to do with the run that stood",
	"stand-pressed": "stand card pressed", "cancelled": "run cancelled", "stand-wait": "wait once more", "window-override": "run now, outside the window",
	"permit": "one-time permit reserved", "finish": "draft finished",
}

// label is what a person reads of one line.
func label(e RunEvent) string {
	by := ""
	if e.By != "" {
		by = " by " + e.By
	}
	step := ""
	if e.Step != "" {
		step = "step " + e.Step + " "
	}
	switch e.Ev {
	case "run-requested":
		return "requested" + by + trail(e.Value)
	case "go-pressed":
		return "go pressed" + by
	case "pinged":
		return "pinged" + by + trail(e.Step)
	case "adopt":
		return "adopted" + by
	case "reagreed":
		return "run re-agreed to version " + e.Value + by
	case "late-refused":
		verb := markVerbs[e.Value]
		if verb == "" {
			verb = e.Value
		}
		return "late report refused: " + strings.TrimSpace(step+verb+by)
	}
	if verb, ok := markVerbs[e.Ev]; ok && e.Step != "" {
		l := strings.TrimSpace(step + verb + by)
		if e.Late {
			l = "late report accepted: " + l
		}
		return l
	}
	if l, ok := eventLabels[e.Ev]; ok {
		if e.Step != "" && e.Ev != "stood" {
			return l + " (step " + e.Step + ")"
		}
		return l
	}
	return e.Ev
}

func trail(s string) string {
	if s == "" {
		return ""
	}
	return " (" + s + ")"
}

// timelineOf is the timeline of a run's journal, oldest first: every line but the tool's bookkeeping, in the order of the journal, with the
// words of each. hide is the page's cover for the value of a secret.
func timelineOf(evs []RunEvent, hide func(string) string, plan ...[]Step) []TimelineEntry {
	loopOf := map[string]string{} // body step -> its loop condition
	modes := map[string]string{}  // loop condition -> while|do
	if len(plan) > 0 && plan[0] != nil {
		for _, s := range plan[0] {
			if cfg, ok := loopCfg(s); ok {
				c := StepNum(s)
				modes[c] = asString(cfg["mode"])
				for _, b := range loopStepsOf(plan[0], c) {
					loopOf[b] = c
				}
			}
		}
	}
	iters := map[string]int{}
	for c, mode := range modes {
		if mode == "do" {
			iters[c] = 1
		}
	}
	out := []TimelineEntry{}
	for _, e := range evs {
		if isIn(e.Ev, quietEvents...) {
			continue
		}
		iter := 0
		if _, isCond := modes[e.Step]; isCond {
			cond := e.Step
			if e.Ev == "decide" && e.Value == "yes" {
				iters[cond]++
			} else if e.Ev == "stand-wait" {
				iters[cond] = 0
			}
			iter = iters[cond]
		} else {
			if bodyLoop, isBody := loopOf[e.Step]; isBody {
				iter = iters[bodyLoop]
			}
		}
		text := e.Proof
		if text == "" {
			text = e.Why
		}
		if text == "" && e.Ev == "decide" { // the answer to a condition is its value
			text = e.Value
		}
		out = append(out, TimelineEntry{Seq: e.Seq, At: e.TS, Ev: e.Ev, Step: e.Step, By: e.By, As: e.As, SentBy: e.SentBy,
			Plugin: e.Origin == OriginPlugin && !isIn(e.Ev, markEvs...), Label: hide(label(e)), Text: hide(text), Iter: iter})
	}
	return out
}

// viewerMayPing says whether the Ping button is drawn for the viewer: the run is the plugin's, a step waits and the account may ping.
func (p *Plugin) viewerMayPing(uid string, run Run, d RunDetail) bool {
	if run.Authority != AuthorityPlugin || run.Thread == "" || !isIn(d.State, "running", PhaseStood) || d.Current == "" {
		return false
	}
	u, appErr := p.API.GetUser(uid)
	if appErr != nil || u == nil {
		return false
	}
	rc, err := p.runCtxOf(run)
	return err == nil && p.mayPing(uid, u.Username, rc)
}

// pingMessage is what a ping says: the actors of the step (as a person reads them, "" for a step with none) and who asks. A login
// given as plain text is a person here; pingMessageIn takes the mention itself (Decision 103: a bot by its plain login, no at-sign).
func pingMessage(actors, login, step, what, run string) string {
	return pingMessageIn("en", actors, "@"+login, step, what, run)
}

func pingMessageIn(lang, actors, mention, step, what, run string) string {
	head := ""
	if strings.TrimSpace(actors) != "" {
		head = actors + " — "
	}
	return trIn(lang, "ping.msg", head, mention, step, what, run) // the post carries the run's link (links.go)
}
