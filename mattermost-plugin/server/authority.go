package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A run the plugin created is the plugin's (design.md, Decisions 16 and 17): its journal is the only source of the marks. `aipb`
// sends each mark to the marks route, the plugin checks it under the rules of stage 3 — the actor's account, a person for the bots
// she owns, a person's act only with the edge's press record, the digests computed here — folds, and answers with the fold. A mark
// that was written while the plugin was out of reach comes late and is kept once. A run the tool began locally is adopted when the
// two folds agree.

// MarkDecision is what the rules decide for one request on a run, under the run's lock: the line to append, the state the run is
// put in, and whether the run flips to `plugin`.
type MarkDecision struct {
	Event RunEvent
	// Prior are the records written before Event in the same transition (a draft revision before its start, D13).
	Prior []RunEvent
	Phase string
	Adopt bool
}

// MarkDup is returned for a mark that is already in the journal under the same key (run, step, ev, sid): the stored line comes
// back and nothing is written. A zero Event says the run was the plugin's already (a second adoption).
type MarkDup struct{ Event RunEvent }

func (MarkDup) Error() string { return "the mark is already in the journal" }

// markRefusal is a mark the rules refuse: the HTTP status, a word for the client, the words for the person and, when it is the
// step's, the step.
type markRefusal struct {
	code         int
	reason, step string
	msg          string
	// recorded: the plugin wrote this refusal of a late mark into the run's timeline (a client drops its line only then)
	recorded bool
	// earlier: the record of an earlier press the other way by someone who may give the act, when that is why the act was refused
	earlier string
}

func (r *markRefusal) Error() string { return r.msg }

func refuseMark(code int, reason, step, format string, a ...any) *markRefusal {
	return &markRefusal{code: code, reason: reason, step: step, msg: fmt.Sprintf(format, a...)}
}

// withRightToGive ends a refusal with a full stop and adds the right-to-give hint.
func withRightToGive(why, hint string) string {
	why = strings.TrimSpace(why)
	if why != "" && !strings.HasSuffix(why, ".") && !strings.HasSuffix(why, "!") && !strings.HasSuffix(why, "?") {
		why += "."
	}
	hint = strings.TrimSpace(hint)
	if hint == "" {
		return why
	}
	if why == "" {
		return hint
	}
	return why + " " + hint
}

// noRightOfNewDigest says a run without a go card has a newer version whose contract digest differs from its own and no
// current standing agreement or grant at the newer digest (D6): only then does the refusal name the right to give.
func noRightOfNewDigest(vi, latestVi *verInfo, run Run, st []Standing, gs []Grant, now int64) bool {
	if vi == nil || run.Trigger != "autorun" || run.GoCard != "" || latestVi == nil || !latestVi.hasBlock {
		return false
	}
	if latestVi.conceptDigest == vi.conceptDigest {
		return false
	}
	if standingCurrent(st, latestVi.conceptDigest, now) != nil {
		return false
	}
	return grantCurrent(gs, run.RequestedBy, run.Playbook, latestVi.conceptDigest, now) == nil
}

func (r *markRefusal) write(w http.ResponseWriter) {
	m := map[string]any{"error": r.msg, "reason": r.reason}
	if r.step != "" {
		m["step"] = r.step
	}
	if r.recorded {
		m["recorded"] = true
	}
	writeJSON(w, r.code, m)
}

// markEvs are the lines that move a step; a body names one of them, nothing else is a mark.
var markEvs = []string{"start", "done", "fail", "rolled-back", "stop", "wait", "skip", "take", "decide", "go", "variant"}

// markLine is the command block of the edge card a person's act rests on: it names the run, the step and the act.
func markLine(run, step, ev string) string {
	return fmt.Sprintf("mark run %s step %s %s", run, step, ev)
}

// markTitleSuffix ends the title of a card that asks for a person's act: the title is what the person reads first, so it names the
// run and the step too (the analogue of the agreement's `cardNamesPlaybook`).
func markTitleSuffix(run, step string) string { return fmt.Sprintf(" — run %s, step %s", run, step) }

// actCard says what the edge card behind a person's act must be: the act its command block names (a step's "Cannot" is the answer
// no to the card that asks for its done, a condition's answer is the press itself) and the answer the press must have.
func actCard(ev, value string) (cardEv, answer string) {
	switch ev {
	case "fail":
		return "done", "no"
	case "decide":
		return "decide", value
	}
	return ev, "yes"
}

// personActs are the marks a person gives; every other mark of a person's step is refused (the person gives her ok, her Cannot,
// her answer to a condition, or the go of a Confirm step).
var personActs = []string{"done", "fail", "decide", "go"}

// markRequest is what a body may say: the fields of the mark a sender knows. The digests, the actor and the origin are the
// server's, and a body that carries them has them ignored.
type markRequest struct {
	Ev       string         `json:"ev"`
	Step     string         `json:"step"`
	SID      string         `json:"sid"`
	Value    string         `json:"value"`
	Attempt  int            `json:"attempt"`
	Rev      int            `json:"rev"`
	Text     map[string]any `json:"text"`
	Proof    string         `json:"proof"`
	Why      string         `json:"why"`
	Record   string         `json:"record"`
	ClientAt float64        `json:"client_at"`
	Late     bool           `json:"late"`
}

func performerNames(who string) []string {
	if !strings.Contains(who, ",") {
		return []string{who}
	}
	var out []string
	for _, x := range strings.Split(who, ",") {
		out = append(out, asciiTrim(x))
	}
	return out
}

// performer is a name a step lists, as the server knows it: the account of that login, and for a bot the person who owns it.
type performer struct {
	name, id, owner string
	bot             bool
}

func (p *Plugin) performersOf(book *actorBook, who string) ([]performer, *markRefusal) {
	var out []performer
	for _, n := range performerNames(who) {
		// the resolution is the display's (`actorBook.accounts`, Decision 39), among the bots of the owner: the active account of that name, else her bot of the role
		exact, role, busy := book.accounts(n)
		switch {
		case busy:
			return nil, refuseMark(http.StatusServiceUnavailable, "busy", "", "the server could not look up @%s: try again", n)
		case exact != nil: // an account of that name is the performer, a person's too: the person-owner rule is unchanged
			o := p.botOwner(exact.Id)
			out = append(out, performer{name: n, id: exact.Id, owner: o, bot: o != ""})
		case role != nil:
			out = append(out, performer{name: n, id: role.UserId, owner: role.OwnerId, bot: role.OwnerId != ""})
		default:
			out = append(out, performer{name: n})
		}
	}
	return out, nil
}

// whoKind says whether the actor a step names is a person or a role, by the lookup the mark check uses (`performersOf`): an
// account that is not a bot is a person; a bot, an unknown name or a failed lookup is no person ("" — the page reads it as a role).
func (p *Plugin) whoKind(owner, who string) string {
	book := p.authorityBookOf(owner)
	perfs, why := p.performersOf(book, who)
	if why != nil {
		return ""
	}
	for _, pf := range perfs {
		if pf.id != "" && !pf.bot {
			return "person"
		}
	}
	return ""
}

// actor says who a mark is made as and whether it is a person's act (design.md, Stage 3): the account that is the step's actor
// marks it; a person may mark the steps of the bots she owns; a bot never marks a person's step. A person's step, and the go of a
// Confirm step, are a person's acts: the account that sends them only carries the edge's record of her press.
type actorInfo struct {
	by, as string
	person bool
	// presser: the accounts whose press the record may be of (the ids)
	pressers map[string]string // id -> login the performer is listed as
}

func (p *Plugin) actorOf(uid, owner string, s Step, ev string) (actorInfo, *markRefusal) {
	num := StepNum(s)
	who, _ := s["who"].(string)
	perfs, why := p.performersOf(p.authorityBookOf(owner), who)
	if why != nil {
		return actorInfo{}, why
	}
	listed := len(perfs) > 1
	senderIsBot := p.botOwner(uid) != ""
	var matched *performer
	for i := range perfs {
		if perfs[i].id != "" && perfs[i].id == uid {
			matched = &perfs[i]
			break
		}
	}
	for i := range perfs {
		if matched == nil && perfs[i].bot && perfs[i].owner == uid && !senderIsBot {
			matched = &perfs[i]
		}
	}
	nobody := refuseMark(http.StatusForbidden, "not-actor", num, "step %s is %s's: the account that is its actor marks it (a person marks the steps of her own bots)", num, who)
	asOf := func(pf performer) string {
		if listed {
			return pf.name
		}
		return ""
	}
	carrier := matched != nil || p.mayPublish(uid, owner)
	if ev == "go" {
		if !carrier {
			return actorInfo{}, nobody
		}
		return actorInfo{person: true}, nil
	}
	if matched != nil && matched.bot {
		return actorInfo{by: matched.name, as: asOf(*matched)}, nil
	}
	// a person's step: every performer that is an account is a person
	people := map[string]string{}
	for _, pf := range perfs {
		if pf.id != "" && !pf.bot {
			people[pf.id] = pf.name
		}
	}
	if len(people) == 0 || !carrier {
		return actorInfo{}, nobody
	}
	return actorInfo{person: true, pressers: people}, nil
}

// edgeCheck says what the edge card behind a person's act must be (the one check of every act that rests on a press: a step's ok or
// Cannot, the go of a Confirm step, the go card of a run, the standing agreement): the answer the press must have, the one line of the
// card's command block, the title, who may have asked for the card, and who may give this act.
type edgeCheck struct {
	record, line, answer string
	owner                string                      // the owner of the playbook, for a card asked for by a bot that may publish it
	titled               func(rest string) bool      // the card's text after its head line
	titleHint            string                      // what the title must be, for the refusal
	requesterOK          func(id string) bool        // nil: a bot that may publish the playbook
	requesterWhy         func(id string) string      // the refusal of requesterOK when it names the one who may not ask
	eligible             func(id, login string) bool // who may give this act: the first press of one of them decides the card
	denied               string                      // what the refusal says the act is
	lines                []string                    // a card of several commands: its command block is exactly these (then `line` is not read)
	got                  *edgePress                  // when not nil, it is filled with the card and the time of the press that passed
}

// edgePress is what a press that passed says beyond who made it: the post it was pressed on and the millisecond of the press.
type edgePress struct {
	card string
	at   int64
}

// checkActRecord is the check of the edge's press record behind a person's act, as the agreement's (agree.go checkAgreement): the
// record is the edge's, of a confirmation with the answer the act needs on an unedited card of the edge, whose title names the run and
// the step and whose command block is exactly the act's line, asked for by a bot that may publish the playbook, pressed by a person;
// no one who may press it has pressed the other way before. `eligible` says who may give this act. It returns the presser.
func (p *Plugin) checkActRecord(owner, record, run, step, ev, value string, eligible func(id, login string) bool) (presserID, presserLogin string, why *markRefusal) {
	cardEv, answer := actCard(ev, value)
	id, login, _, why := p.checkEdgeRecord(edgeCheck{record: record, line: markLine(run, step, cardEv), answer: answer, owner: owner, eligible: eligible,
		titled:    func(rest string) bool { return cardTitled(rest, run, step) },
		titleHint: "a Confirm title ending " + strconv.Quote(markTitleSuffix(run, step)+"**"), denied: "this act"})
	return id, login, why
}

// checkEdgeRecord is the check of an edge press record: see edgeCheck. It returns the presser and the press.
func (p *Plugin) checkEdgeRecord(c edgeCheck) (presserID, presserLogin string, press map[string]any, why *markRefusal) {
	deny := func(format string, a ...any) (string, string, map[string]any, *markRefusal) {
		return "", "", nil, refuseMark(http.StatusForbidden, "record", "", format, a...)
	}
	edge := p.edgeID()
	if edge == "" {
		return deny("the plugin does not know ai-most's edge account (the plugin setting EdgeAccount): no person's act is taken")
	}
	if c.record == "" || len(c.record) > 64 {
		return deny("a person's act needs the id of the edge's press record")
	}
	prefix := p.settings().PropsPrefix
	press, recAt, listed, bad := p.pressRecord(c.record, edge, prefix)
	if bad != nil {
		return deny("%s", bad.msg)
	}
	if strProp(press, "kind") != "confirm" || strProp(press, "answer") != c.answer {
		return deny("the record is not a confirmation answered %s", c.answer)
	}
	cardID := strProp(press, "post")
	card, appErr := p.API.GetPost(cardID)
	if cardID == "" || appErr != nil || card == nil || card.UserId != edge || card.DeleteAt != 0 {
		return deny("the record names no card of the edge account")
	}
	meta := mapProp(card, prefix+"_card")
	requester := strProp(meta, "requester")
	if meta == nil || requester == "" || strProp(meta, "kind") != "confirm" {
		return deny("the pressed post is not a confirmation card of the edge")
	}
	if strProp(press, "author") != edge || strProp(press, "requester") != requester || strProp(press, "id") != strProp(meta, "id") {
		return deny("the record and the card do not agree on who drew and who asked for the card")
	}
	if strProp(press, "hash") != cardHash(card.Message) {
		return deny("the card's text is not what it was when it was pressed")
	}
	lines := c.lines
	if len(lines) == 0 {
		lines = []string{c.line}
	}
	if block, _ := press["block"].([]any); !slices.EqualFunc(block, lines, func(x any, line string) bool { return x == line }) {
		what := strconv.Quote(c.line)
		if len(c.lines) > 0 {
			what = fmt.Sprintf("%q", c.lines)
		}
		return deny("the card does not name this act (it names %v; this act is %s)", press["block"], what)
	}
	requesterOK := c.requesterOK
	if requesterOK == nil {
		requesterOK = func(id string) bool { return p.botOwner(id) != "" && p.mayPublish(id, c.owner) }
	}
	if !requesterOK(requester) {
		if c.requesterWhy != nil {
			if msg := c.requesterWhy(requester); msg != "" {
				return deny("%s", msg)
			}
		}
		return deny("the card was not asked for by a bot that may publish this playbook")
	}
	if _, rest, _ := strings.Cut(card.Message, "\n"); !c.titled(rest) {
		return deny("the card's title does not name this act (its first line after the head must be %s)", c.titleHint)
	}
	id := strProp(press, "user_id")
	u, appErr := p.API.GetUser(id)
	if id == "" || appErr != nil || u == nil || u.IsBot || p.botOwner(id) != "" {
		return deny("the press was not made by a person")
	}
	others, bad := p.otherPresses(card, cardID, c.record, listed, prefix, edge)
	if bad != nil {
		return "", "", nil, refuseMark(bad.code, "record", "", "%s", bad.msg)
	}
	for _, x := range others { // the first press of someone who may give this act on this card decides it
		who, e := p.API.GetUser(strProp(x.press, "user_id"))
		if strProp(x.press, "kind") == "confirm" && strProp(x.press, "id") == strProp(meta, "id") && strProp(x.press, "answer") != c.answer &&
			e == nil && who != nil && c.eligible(who.Id, who.Username) && x.at <= recAt {
			_, _, _, r := deny("an earlier press on this card, by %s, said %s", who.Username, strProp(x.press, "answer"))
			r.earlier = x.rec
			return "", "", nil, r
		}
	}
	if c.got != nil {
		*c.got = edgePress{card: cardID, at: recAt}
	}
	return id, u.Username, press, nil
}

// cardTitled: the title line of a card (`🛡 **Confirm: <do>**`) ends with the run and the step.
func cardTitled(rest, run, step string) bool {
	title, _, _ := strings.Cut(rest, "\n")
	return strings.HasPrefix(title, "🛡 **Confirm: ") && strings.HasSuffix(title, markTitleSuffix(run, step)+"**")
}

// markCtx is everything one decision reads: it is built before the run's lock is taken, so that the decision itself touches no
// storage and no chat server.
type markCtx struct {
	req     markRequest
	steps   []Step
	digest  string // of the version's content; the agreement's too when it is current
	mode    string // planMode of the run's version: "flexible" or ""
	version int
	round   int // the round of a variant step's record (computed for c.line)
	step    Step
	actor   actorInfo
	by      string // the account the line is written as
	sentBy  string // the account that sent it
	record  string
	pressed string // the login of the press the record is of ("" when no record is needed)
	now     float64
	// byStanding: the run's version is a concept with an `autorun:` block, whose authority is a standing agreement or a grant (design.md,
	// Decision 30; D63, D64); standingOK is whether it is current, read in the step that writes, else standingWhy says why not.
	byStanding, standingOK bool
	standingWhy            string
	// reagreeCard is the open card that asks to re-agree the run to version reagreeTo of its playbook ("" when there is none, D57).
	reagreeCard string
	reagreeTo   int
	// where is the step's window at this moment: `before`, `after` or `open` (design.md, Decision 24); a start outside it is refused
	where string
	// dropped is the steps whose marks of an earlier digest a re-agreement of a flexible or draft playbook drops (design.md, D6).
	dropped map[string]bool
	// draft mode fields (D13, D14): the frame, the revision steps, the current revision and fingerprint of the step,
	// and the records written before this one in the same transition (a new revision before its start).
	uid, owner string
	draft      bool
	frame      *DraftFrame
	planObj    *Plan
	values     map[string]string
	revision   int
	fp         string
	extra      []RunEvent
}

func (c *markCtx) refuseLate(code int, reason, format string, a ...any) *markRefusal {
	return refuseMark(code, reason, StepNum(c.step), format, a...)
}

// lastMark is the latest line of a step that moves it.
func lastMark(evs []RunEvent, num string) (RunEvent, bool) {
	for i := len(evs) - 1; i >= 0; i-- {
		if evs[i].Step == num && isIn(evs[i].Ev, markEvs...) {
			return evs[i], true
		}
	}
	return RunEvent{}, false
}

// goGiven: the person's go for the step (or, for a loop of Confirm steps, for its group) given after its last start or take —
// one go, one start (plan.go_given and plan.group_go of the tool). In a draft playbook a go counts only for the step's current
// revision (its rev and fp), like every other mark.
func goGiven(steps []Step, evs []RunEvent, digest string, s Step, mode ...string) bool {
	draft := len(mode) > 0 && mode[0] == "draft"
	members := map[string]bool{StepNum(s): true}
	group, _ := s["group"].(string)
	if group != "" {
		for _, x := range steps {
			if g, _ := x["group"].(string); g == group {
				members[StepNum(x)] = true
			}
		}
	}
	var revs map[string]draftRev
	if draft {
		revs = draftRevisions(evs)
	}
	given := false
	for _, e := range evs {
		if !members[e.Step] || e.SHA != digest {
			continue
		}
		if draft {
			cur, ok := revs[e.Step]
			if !ok || e.Rev != cur.Rev || e.Fp != cur.Fp {
				continue
			}
		}
		switch {
		case e.Ev == "go":
			given = true
		case e.Ev == "take" || (group == "" && e.Ev == "start"):
			given = false
		}
	}
	return given
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func (c *markCtx) stateWord(f Fold, num string) string {
	return fmt.Sprintf("step %s is %s", num, f.Marks[num])
}

// decide judges the request against the run as it stands. A refusal of a late mark is also written to the journal (the timeline shows
// it), once.
func (c *markCtx) decide(run Run, evs []RunEvent, ags []Agreement) (MarkDecision, error) {
	num := StepNum(c.step)
	if last, ok := lastMark(evs, num); ok && last.Ev == c.req.Ev && last.SID == c.req.SID {
		return MarkDecision{}, MarkDup{Event: last}
	}
	refuse := func(r *markRefusal) (MarkDecision, error) {
		if !c.req.Late {
			return MarkDecision{}, r
		}
		r.recorded = true // the refusal of a late mark is in the timeline: this one, or the line an earlier try wrote
		for _, e := range evs {
			if e.Ev == "late-refused" && e.Step == num && e.SID == c.req.SID && e.Value == c.req.Ev {
				return MarkDecision{}, r
			}
		}
		e := c.line(len(evs))
		e.Ev, e.Value, e.Why, e.Proof, e.Record = "late-refused", c.req.Ev, clip(r.msg, maxRunLong), "", ""
		return MarkDecision{Event: e}, r
	}
	if run.Phase == PhaseCancelled {
		return refuse(refuseMark(http.StatusConflict, "final", num, "the run was cancelled: it takes no more marks"))
	}
	if notStarted(run.Phase) { // a run that was asked for and has not begun takes no mark: its go is pressed first
		return refuse(refuseMark(http.StatusConflict, "not-started", num, "the run has not started (it is %s): no step is marked before its go", run.Phase))
	}
	if run.Reagreed == "" || run.Reagreed != c.digest {
		addCard := func(r *markRefusal) *markRefusal {
			if c.reagreeCard != "" && r.reason == "agreement-ended" {
				r.msg += fmt.Sprintf(" — a card to agree version %d for this run is in its thread: press it, then repeat the mark", c.reagreeTo)
			}
			return r
		}
		if c.byStanding {
			if !c.standingOK {
				return refuse(addCard(refuseMark(http.StatusConflict, "agreement-ended", "", "%s", c.standingWhy)))
			}
		} else if why := agreementOf(ags, c.version, c.digest); why != nil { // read under the run's lock, with the events it judges
			return refuse(addCard(why))
		}
	}
	recs := foldRecords(evs, c.digest)
	if c.mode == "draft" && len(c.extra) > 0 {
		recs = foldRecords(append(append([]RunEvent(nil), evs...), c.extra...), c.digest)
	}
	f := FoldRunWith(c.steps, recs, c.digest, c.dropped, c.mode)
	if f.Status == "done" || f.Status == "stopped" {
		return refuse(refuseMark(http.StatusConflict, "final", num, "the run is final (%s): it takes no more marks", f.Status))
	}
	c.where = windowOf(c.step, evs, run, int64(c.now))
	if why := c.guard(f, evs); why != nil {
		return refuse(why)
	}
	for _, e := range evs { // one press, one act
		if c.record != "" && e.Record == c.record {
			return refuse(refuseMark(http.StatusConflict, "record", num, "this press record gave an act already; one press is one act"))
		}
	}
	if len(stepVariants(c.step)) > 0 {
		ra := roundAttemptOf(c.steps, evs, c.digest, num, c.mode, c.dropped)
		c.round = ra.Round
		switch c.req.Ev {
		case "variant":
			// the preliminary choice record carries its round; attempt stays none
		case "start":
			if c.req.Value == "" {
				c.req.Value = ra.Choice
			}
			c.req.Attempt = ra.Attempt + 1
		}
	}
	e := c.line(len(evs) + len(c.extra))
	afterRecs := foldRecords(append(append([]RunEvent(nil), evs...), e), c.digest)
	if c.mode == "draft" && len(c.extra) > 0 {
		all := append(append([]RunEvent(nil), evs...), c.extra...)
		all = append(all, e)
		afterRecs = foldRecords(all, c.digest)
	}
	after := FoldRunWith(c.steps, afterRecs, c.digest, c.dropped, c.mode)
	return MarkDecision{Event: e, Prior: c.extra, Phase: phaseOf(c.steps, after)}, nil
}

// phaseOf is the state a rule puts a plugin run in after a mark. A fused loop with no else is left running here: the
// clocks' reconcile puts the run to stand for it (CauseLoop).
func phaseOf(steps []Step, f Fold) string {
	switch f.Status {
	case "done":
		return "finished"
	case "stopped":
		if c, _ := fusedLoopNoElse(steps, f); c != "" {
			return PhaseRunning
		}
		return "stopped"
	}
	return "running"
}

// line is the journal line of the request, with what the server fills in.
func (c *markCtx) line(seq int) RunEvent {
	via := "api"
	if c.record != "" {
		via = "edge-card"
	}
	proof := c.req.Proof
	if c.record != "" && strings.TrimSpace(proof) == "" {
		proof = "edge-card: ok from " + c.pressed
	}
	return RunEvent{Seq: seq, T: time.Unix(int64(c.now), 0).Format("2006-01-02T15:04:05-0700"), TS: c.now, Ev: c.req.Ev, Step: StepNum(c.step),
		By: c.by, SID: c.req.SID, SHA: c.digest, SFP: Fingerprint(c.step, c.mode), Fp: c.fp, Rev: c.revision, Via: via, As: c.actor.as, Value: c.req.Value,
		Attempt: c.req.Attempt, Round: c.round, Proof: proof, Why: c.req.Why,
		SentBy: c.sentBy, Origin: OriginPlugin, ClientAt: c.req.ClientAt, Late: c.req.Late, Record: c.record}
}

// guard is the transition table: which mark a step may take now, the same rules the tool applies locally (plan.py `_guard`).
func (c *markCtx) guard(f Fold, evs []RunEvent) *markRefusal {
	s, num, ev := c.step, StepNum(c.step), c.req.Ev
	mark := f.Marks[num]
	bad := func(reason, format string, a ...any) *markRefusal {
		return refuseMark(http.StatusConflict, reason, num, format, a...)
	}
	if mark == "off" {
		return bad("state", "step %s is a recovery: it runs only when a step fails into it", num)
	}
	if mark == "skip" {
		return bad("state", "step %s is skipped", num)
	}
	who, _ := s["who"].(string)
	listed := performerCount(who) > 1
	kind, _ := s["kind"].(string)
	isCond := kind == "if" || kind == "while"
	waits := func() *markRefusal {
		after, _ := s["after"].([]any)
		for _, a := range after {
			if !isIn(f.Marks[anyStr(a)], "done", "skip") {
				return bad("waits", "step %s waits for step %s: not done yet", num, anyStr(a))
			}
		}
		if txt := loopWaitText(c.steps, f, s); txt != "" {
			return bad("waits", "%s", txt)
		}
		return nil
	}
	condState := func() *markRefusal {
		if kind == "while" {
			if info, ok := f.Loops[num]; !ok || info.Phase != "check" {
				if ok && info.Phase == "body" {
					return bad("state", "%s is a condition: the body of the loop goes first", num)
				}
				return bad("state", "%s is a condition: it is decided between passes", num)
			}
		}
		return bad("state", "%s is a condition, not a step: it is decided", num)
	}
	holder := func() *markRefusal { // a step with several performers: only its holder marks it
		h, held := f.Holder[num]
		if listed && held && isIn(mark, "run", "rollback") && h.As != c.actor.as {
			return bad("taken", "step %s is now %s's", num, h.As)
		}
		return nil
	}
	allowed := func(marks ...string) *markRefusal {
		if !isIn(mark, marks...) {
			if h, held := f.Holder[num]; held && listed && isIn(mark, "run", "rollback") && isIn("wait", marks...) {
				return bad("taken", "step %s is started by %s", num, h.As)
			}
			return bad("state", "%s", c.stateWord(f, num))
		}
		return nil
	}
	needs := func(field, name string) *markRefusal {
		if strings.TrimSpace(field) == "" {
			return refuseMark(http.StatusBadRequest, "missing", num, "%s is required for %s", name, ev)
		}
		return nil
	}
	confirm, _ := s["confirm"].(string)
	window := func(verb string) *markRefusal { // the rule the local tool applies too (plan_format.window_state)
		if c.where == "before" || c.where == "after" {
			return bad("window", "step %s cannot be %s %s its window (not-before %s, not-after %s); after its window a person decides on the card of the run",
				num, verb, c.where, orDash(asString(s["not_before"])), orDash(asString(s["not_after"])))
		}
		return nil
	}
	firstMark := func() *markRefusal { // done or fail from wait: the checks of a start, without its go or holder
		if isCond {
			return condState()
		}
		if confirm == "yes" {
			return bad("state", "step %s is a Confirm step: its go is asked at its start", num)
		}
		return waits()
	}
	hasVar := len(stepVariants(s)) > 0
	if !hasVar && (c.req.Attempt != 0 || (isIn(ev, "start", "done", "fail", "rolled-back", "wait") && c.req.Value != "")) {
		return bad("state", "step %s has no variants: --attempt and --variant are for a step with variants", num)
	}
	variantMark := func() *markRefusal { // done, fail, wait and rolled-back of a variant step name its attempt and variant
		if !hasVar {
			return nil
		}
		if c.req.Attempt == 0 || c.req.Value == "" {
			return refuseMark(http.StatusBadRequest, "missing", num, "the step has variants: a %s names its attempt and its variant (--attempt <n> --variant <name>)", ev)
		}
		ra := roundAttemptOf(c.steps, evs, c.digest, num, c.mode, c.dropped)
		if ev == "rolled-back" {
			base := ra.RollbackAttempt
			if base == 0 {
				base = ra.Attempt
			}
			if ra.RollbackAttempt == 0 || c.req.Attempt != ra.RollbackAttempt {
				return bad("state", "the step is in attempt %d: a mark of attempt %d is refused", base, c.req.Attempt)
			}
			if c.req.Value != ra.RollbackVariant {
				return bad("state", "the step's variant is %s: a %s of %s is refused", ra.RollbackVariant, ev, c.req.Value)
			}
			return nil
		}
		if !ra.Open || c.req.Attempt != ra.Attempt {
			return bad("state", "the step is in attempt %d: a mark of attempt %d is refused", ra.Attempt, c.req.Attempt)
		}
		if c.req.Value != ra.Variant {
			return bad("state", "the step's variant is %s: a %s of %s is refused", ra.Variant, ev, c.req.Value)
		}
		return nil
	}
	if ev == "variant" { // a preliminary choice of a variant step, in hand and not started in its current attempt
		if !hasVar {
			return bad("state", "step %s has no variants", num)
		}
		if c.req.Attempt != 0 {
			return bad("state", "a choose takes no attempt")
		}
		if mark == "run" {
			return bad("state", "the step is started: close it first — fail or wait — then choose in the next attempt")
		}
		if mark == "rollback" {
			return bad("state", "the step is rolling back: close the rollback with fail --rolled-back, then choose in the next attempt")
		}
		if mark != "wait" {
			return bad("state", "%s", c.stateWord(f, num))
		}
		if r := waits(); r != nil {
			return r
		}
		if strings.TrimSpace(c.req.Why) == "" {
			return refuseMark(http.StatusBadRequest, "missing", num, "why is required for choose")
		}
		if c.req.Value == "" {
			return bad("state", "the step has variants: name one — variant %s", variantNamesText(s))
		}
		if !variantDeclared(s, c.req.Value) {
			return bad("state", "the step has no variant %q — its variants: %s", c.req.Value, variantNamesText(s))
		}
		return nil
	}
	switch ev {
	case "start":
		if isCond {
			return condState()
		}
		if r := allowed("wait"); r != nil {
			return r
		}
		if r := waits(); r != nil {
			return r
		}
		if r := window("started"); r != nil {
			return r
		}
		if hasVar {
			if r := needs(c.req.Why, "why"); r != nil {
				return r
			}
			ra := roundAttemptOf(c.steps, evs, c.digest, num, c.mode, c.dropped)
			v := c.req.Value
			if v == "" {
				v = ra.Choice
			}
			if v == "" {
				return bad("state", "the step has variants: name one — variant %s", variantNamesText(s))
			}
			if !variantDeclared(s, v) {
				return bad("state", "the step has no variant %q — its variants: %s", v, variantNamesText(s))
			}
		}
		if confirm == "yes" && !goGiven(c.steps, evs, c.digest, s, c.mode) {
			return bad("go", "step %s needs the person's go at its start", num)
		}
	case "done":
		if r := variantMark(); r != nil {
			return r
		}
		if r := needs(c.req.Proof, "proof"); r != nil && c.record == "" {
			return r
		}
		if c.actor.person { // a person's step is not started: her press marks it from where it waits
			if r := allowed("wait"); r != nil {
				return r
			}
			return waits()
		}
		if mark == "wait" {
			if r := firstMark(); r != nil {
				return r
			}
			return window("marked")
		}
		if r := allowed("run"); r != nil {
			return r
		}
		return holder()
	case "fail":
		if r := variantMark(); r != nil {
			return r
		}
		if r := needs(c.req.Why, "why"); r != nil {
			return r
		}
		if c.actor.person {
			if r := allowed("wait"); r != nil {
				return r
			}
			return waits()
		}
		if mark == "wait" {
			if r := firstMark(); r != nil {
				return r
			}
			return window("marked")
		}
		if r := allowed("run"); r != nil {
			return r
		}
		return holder()
	case "rolled-back":
		if r := variantMark(); r != nil {
			return r
		}
		if r := needs(c.req.Why, "why"); r != nil {
			return r
		}
		if r := allowed("rollback"); r != nil {
			return r
		}
		return holder()
	case "stop":
		if r := needs(c.req.Why, "why"); r != nil {
			return r
		}
		if r := allowed("wait", "run", "rollback"); r != nil {
			return r
		}
		return holder()
	case "skip":
		if r := needs(c.req.Why, "why"); r != nil {
			return r
		}
		if c.actor.person {
			return bad("state", "step %s is a person's: her ok, her Cannot or her answer marks it", num)
		}
		if isCond {
			return condState()
		}
		if r := allowed("wait", "run", "rollback"); r != nil {
			return r
		}
		if r := holder(); r != nil {
			return r
		}
		if r := waits(); r != nil {
			return r
		}
	case "wait":
		if r := variantMark(); r != nil {
			return r
		}
		if r := needs(c.req.Why, "why"); r != nil {
			return r
		}
		if isCond {
			return condState()
		}
		if strings.TrimSpace(asString(s["require"])) == "" && (c.frame == nil || len(c.frame.Require) == 0) {
			return bad("state", "step %s has nothing to wait for: it has no require", num)
		}
		if r := allowed("wait", "run"); r != nil {
			return r
		}
		if r := holder(); r != nil {
			return r
		}
		return waits()
	case "take":
		if r := needs(c.req.Why, "why"); r != nil {
			return r
		}
		if !listed {
			return bad("state", "step %s has one performer: take is for a step with several", num)
		}
		if r := allowed("run", "rollback"); r != nil {
			return r
		}
		if h := f.Holder[num]; h.As == c.actor.as {
			return bad("state", "step %s is already yours", num)
		}
		if confirm == "yes" && mark == "run" && !goGiven(c.steps, evs, c.digest, s, c.mode) {
			return bad("go", "step %s is a Confirm step: the person's go is needed again for the new holder", num)
		}
	case "decide":
		if kind != "if" && kind != "while" {
			return bad("state", "no condition %s in this playbook", num)
		}
		if c.req.Value != "yes" && c.req.Value != "no" {
			return refuseMark(http.StatusBadRequest, "missing", num, "the answer is yes or no")
		}
		if r := needs(c.req.Proof, "proof"); r != nil && c.record == "" {
			return r
		}
		if kind == "while" {
			if info, ok := f.Loops[num]; !ok || info.Phase != "check" {
				if ok && info.Phase == "body" {
					return bad("state", "%s is a condition: the body of the loop goes first", num)
				}
				return bad("state", "%s is a condition: it is decided between passes", num)
			}
		}
		if mark != "wait" {
			return bad("state", "%s was decided", num)
		}
		return waits()
	case "go":
		if confirm != "yes" {
			return bad("state", "step %s is not a Confirm step", num)
		}
		if r := allowed("wait"); r != nil {
			return r
		}
		if goGiven(c.steps, evs, c.digest, s, c.mode) {
			return bad("state", "the go of step %s is given already", num)
		}
		return waits()
	}
	return nil
}

// ── the routes ───────────────────────────────────────────────────────────────────────────────────────────────────

// errUnreadablePlan: the stored plan of the version cannot be parsed (a conflict, not a failure of the server).
var errUnreadablePlan = errors.New("the server cannot read the playbook of this version")

// runPlan reads the steps and the digest of the run's version. A store that fails is the store's error (a server error to the
// client, which keeps its report); a plan that cannot be read is errUnreadablePlan.
func (p *Plugin) runPlan(run Run) (steps []Step, digest string, err error) {
	plan, digest, err := p.runPlanOf(run)
	if err != nil {
		return nil, "", err
	}
	return plan.Steps, digest, nil
}

// runPlanOf is the plan of the run's version, as the run reads it (the concept with the values of its request), and the version's digest.
func (p *Plugin) runPlanOf(run Run) (*Plan, string, error) {
	v, err := p.store.Version(run.Playbook, run.Version)
	if err != nil {
		return nil, "", err
	}
	text := v.Text
	if run.Values != nil { // a run asked for with values is the plan the concept makes with them
		vi, err := p.verInfo(v)
		if err != nil {
			return nil, "", err
		}
		if text, err = vi.assemble(run.Playbook, run.Values); err != nil {
			return nil, "", fmt.Errorf("%w: %v", errUnreadablePlan, err) // a conflict like any plan the server cannot read, not a failure of the server
		}
	}
	plan, _ := ParsePlan(text)
	if plan == nil {
		return nil, "", errUnreadablePlan
	}
	digest, err := p.VersionDigest(v)
	if err != nil {
		return nil, "", err
	}
	if plan.Mode == "draft" {
		// the steps of a draft run are its journal's revisions, not the steps written in the version's text (D13)
		evs, eerr := p.store.RunEvents(run.ID)
		if eerr != nil {
			return nil, "", eerr
		}
		revs := draftRevisions(evs)
		plan.Steps = draftStepsOf(revs)
	}
	return plan, digest, nil
}

func planErr(w http.ResponseWriter, err error) {
	if errors.Is(err, errUnreadablePlan) {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	storeErr(w, err)
}

// agreementOf says why the agreements do not stand for the version (nil when one does): none, ended, or of other content. An
// active agreement covers every version of the playbook whose digest equals the agreed digest (D5): an allowed edit keeps it.
func agreementOf(ags []Agreement, version int, digest string) *markRefusal {
	why := refuseMark(http.StatusConflict, "not-agreed", "", "version %d has no agreement: a person agrees to it first", version)
	for _, a := range ags {
		if a.EndedAt == 0 && a.Digest == digest {
			return nil
		}
	}
	for _, a := range ags {
		switch {
		case a.Version != version:
		case a.EndedAt != 0:
			why = refuseMark(http.StatusConflict, "agreement-ended", "", "the agreement of version %d ended: %s", version, a.EndedWhy)
		case a.Digest != digest:
			why = refuseMark(http.StatusConflict, "agreement-changed", "", "the agreement of version %d is not of its content as stored", version)
		}
	}
	for _, a := range ags {
		if a.EndedAt != 0 && a.Digest == digest {
			why = refuseMark(http.StatusConflict, "agreement-ended", "", "the agreement of version %d ended: %s", version, a.EndedWhy)
		}
	}
	return why
}

func (p *Plugin) writeMarkErr(w http.ResponseWriter, err error) {
	var mr *markRefusal
	var gap RunGap
	switch {
	case errors.As(err, &mr):
		mr.write(w)
	case errors.Is(err, ErrNotFound):
		fail(w, http.StatusNotFound, "not found")
	case errors.Is(err, ErrRunFull):
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": err.Error(), "reason": "full"})
	case errors.As(err, &gap):
		fail(w, http.StatusConflict, gap.Error())
	default:
		fail(w, http.StatusInternalServerError, "storage error")
	}
}

const maxMarkBody = 64 << 10

// badMarkRequest says what is wrong with a body before the run is looked at; "" when it is fine (tests/vectors/mark-body.json).
func badMarkRequest(req markRequest, now float64) string {
	if !isIn(req.Ev, markEvs...) {
		return "the ev is not a mark: " + strconv.Quote(clip(req.Ev, 40))
	}
	if req.Step == "" || req.SID == "" {
		return "a mark names its step and its session (sid)"
	}
	if why := badEvent(RunEvent{Ev: req.Ev, Step: req.Step, SID: req.SID, Value: req.Value, Proof: req.Proof, Why: req.Why, Record: req.Record, TS: now}); why != "" {
		return why
	}
	if !(req.ClientAt >= 0 && req.ClientAt < 1e11) || len(req.Record) > maxRunField {
		return "bad client_at or record"
	}
	if req.Late && !isIn(req.Ev, "done", "fail", "stop", "rolled-back") { // only a report of a step that had started can be late
		return "only a done, fail, stop or rolled-back can be reported late: a " + req.Ev + " needs the plugin now"
	}
	return ""
}

// runMark takes one mark of a `plugin` run (design.md, Decision 16).
func (p *Plugin) runMark(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	if p.API == nil || !p.knownAccount(uid) {
		fail(w, http.StatusForbidden, "unknown account")
		return
	}
	id := r.PathValue("run")
	if !validRunID(id) {
		fail(w, http.StatusBadRequest, "bad run id")
		return
	}
	var req markRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxMarkBody)).Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, "bad body")
		return
	}
	if req.Ev == "choose" { // the CLI verb of the preliminary choice; its journal record is `variant` (D7)
		req.Ev = "variant"
	}
	now := float64(p.now().UnixMilli()) / 1000
	if why := badMarkRequest(req, now); why != "" {
		fail(w, http.StatusBadRequest, why)
		return
	}
	run, err := p.store.Run(id)
	if err != nil {
		storeErr(w, err)
		return
	}
	if run.Authority != AuthorityPlugin {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "this run is the mirror's: the local journal decides its marks, and the plugin only records them", "reason": "mirror"})
		return
	}
	owner, err := p.store.Owner(run.Playbook)
	if err != nil {
		storeErr(w, err)
		return
	}
	planObj, digest, err := p.runPlanOf(run)
	if err != nil {
		planErr(w, err)
		return
	}
	steps := planObj.Steps
	var step Step
	if planObj.Mode == "draft" && req.Ev == "start" && len(req.Text) > 0 {
		step = normalizeStepMap(req.Text)
		step["num"] = req.Step
	} else {
		for _, s := range steps {
			if StepNum(s) == req.Step {
				step = s
			}
		}
	}
	if step == nil {
		if planObj.Mode == "draft" && req.Ev == "start" && len(req.Text) == 0 {
			refuseMark(http.StatusConflict, "no-revision", req.Step, "the step %s has no revision — the author records one first", req.Step).write(w)
			return
		}
		fail(w, http.StatusNotFound, "no step "+req.Step+" in playbook "+run.Playbook)
		return
	}
	actor, why := p.actorOf(uid, owner, step, req.Ev)
	if why != nil {
		why.write(w)
		return
	}
	ctx := &markCtx{req: req, steps: steps, digest: digest, mode: planMode(planObj), version: run.Version, step: step, actor: actor, by: actor.by, sentBy: uid, record: req.Record, now: now, dropped: p.reagreeDropped(run),
		uid: uid, owner: owner, draft: planObj.Mode == "draft", frame: planObj.Frame, planObj: planObj}
	if ctx.draft {
		ctx.values = p.draftValues(run)
	}
	var standingOf func([]Standing, []Grant) (bool, string) // set for a concept with an `autorun:` block: judged below, on the authority the step reads
	if vi, err := p.versionInfoOf(run.Playbook, run.Version); err == nil && vi.hasBlock {
		ctx.byStanding = true
		var latestVi *verInfo
		if vs, verr := p.store.Versions(run.Playbook); verr == nil && len(vs) > 0 && vs[len(vs)-1].N > run.Version {
			if v, verr := p.verInfo(vs[len(vs)-1]); verr == nil && v.hasBlock {
				latestVi = v
			}
		}
		standingOf = func(st []Standing, gs []Grant) (bool, string) {
			ok, why := authorityEnded(vi, run, run.Version, st, gs, int64(now))
			if !ok && noRightOfNewDigest(vi, latestVi, run, st, gs, int64(now)) { // the actor reads what right to give (D6)
				why = withRightToGive(why, p.tr("right.to_give", run.Playbook, run.RequestedBy, run.Playbook, run.RequestedBy))
			}
			return ok, why
		}
	}
	if actor.person {
		if !isIn(req.Ev, personActs...) {
			refuseMark(http.StatusForbidden, "not-actor", StepNum(step), "step %s is a person's: she gives her ok, her Cannot or her answer, nothing else marks it", StepNum(step)).write(w)
			return
		}
		approvers := p.approvers(Version{Text: p.versionText(run)}, owner)
		eligible := func(id, login string) bool { _, ok := actor.pressers[id]; return ok }
		if req.Ev == "go" {
			eligible = func(id, login string) bool { return approvers[strings.ToLower(login)] }
		}
		pid, login, why := p.checkActRecord(owner, req.Record, id, StepNum(step), req.Ev, req.Value, eligible)
		if why != nil {
			why.msg = "step " + StepNum(step) + " is a person's act: it needs the edge record of her press. " + why.msg
			why.write(w)
			return
		}
		if req.Ev == "go" {
			if !approvers[strings.ToLower(login)] {
				refuseMark(http.StatusForbidden, "record", StepNum(step), "%s is not among the Approvers of %s", login, run.Playbook).write(w)
				return
			}
			if ids, set, bad := p.confirmerIDs(); bad != nil {
				fail(w, bad.code, bad.msg)
				return
			} else if set && !ids[pid] {
				refuseMark(http.StatusForbidden, "record", StepNum(step), "%s is not among the confirmers of this server", login).write(w)
				return
			}
			ctx.by = login
		} else {
			name, ok := actor.pressers[pid]
			if !ok {
				refuseMark(http.StatusForbidden, "record", StepNum(step), "the press is not of the step's person: step %s is %s's", StepNum(step), asString(step["who"])).write(w)
				return
			}
			ctx.by = login
			if performerCount(asString(step["who"])) > 1 {
				ctx.actor.as = name
			}
		}
		ctx.pressed = login
	}
	card, ver := p.offerReagree(run) // the open re-agreement card for a newer version, ordered when the run needs one; before the run's lock
	ctx.reagreeCard, ctx.reagreeTo = card, ver
	var got RunEvent
	env, envErr := p.clockEnvOf(run) // what the clocks read, loaded before the run's lock is taken
	if envErr != nil {
		p.logf("run %s: its clocks are not looked at after this mark: %v", run.ID, envErr)
	}
	var readied []string
	var stood *Notice
	var closeStand string
	_, wrote, err := p.transit(id, "", int64(now), func(tc TransitCtx) (Transition, error) {
		c := *ctx // the standing agreement is read in the step that writes, under the run's lock, with the events it judges
		if standingOf != nil {
			c.standingOK, c.standingWhy = standingOf(tc.Standings, tc.Grants)
		}
		if c.mode == "draft" {
			c.extra = nil
			if r := p.draftPrepare(&c, tc.Run, tc.Events); r != nil {
				return Transition{}, r
			}
		}
		dec, derr := c.decide(tc.Run, tc.Events, tc.Agreements)
		var tr Transition
		if len(dec.Prior) > 0 {
			tr.Events = append(tr.Events, dec.Prior...)
		}
		if dec.Event.Ev != "" {
			tr.Events = append(tr.Events, dec.Event)
		}
		if derr == nil && dec.Phase != "" {
			next := tc.Run
			next.Phase = dec.Phase
			if tc.Run.Phase == PhaseStood { // any mark returns a run that stood to its state, and says how long it stood
				secs := int64(now) - tc.Run.StoodAt
				next.StoodTotal += secs
				next.StoodAt, next.StandCard, closeStand = 0, "", tc.Run.StandCard
				if env != nil {
					tr.Events = append(tr.Events, env.stamp("unstood", "", strconv.FormatInt(secs, 10), "a mark returned the run to running"))
				}
			}
			if env != nil { // the rows the steps need now, the steps that became ready, a window that has passed
				rc := env.recon(next, append(append([]RunEvent(nil), tc.Events...), tr.Events...), tc.Clocks)
				rc.reconcile()
				tr.Events = append(tr.Events, rc.add...)
				tr.Clocks, tr.Cancel = rc.clocks, rc.cancel
				next, readied, stood = rc.run, rc.readied, rc.stood
			}
			if c.mode == "draft" && next.Trigger == "autorun" && next.GoCard == "" {
				// D15: a renewed right of the same frame digest re-binds the run at its next accepted record
				if st := standingCurrent(tc.Standings, c.digest, int64(c.now)); st != nil {
					next.StandingID, next.GrantID = st.ID, 0
				} else if g := grantCurrent(tc.Grants, next.RequestedBy, next.Playbook, c.digest, int64(c.now)); g != nil {
					next.StandingID, next.GrantID = 0, g.ID
				}
			}
			tr.Next = &next
		}
		return tr, derr
	})
	if len(wrote) > 0 {
		got = wrote[len(wrote)-1]
	}
	if err == nil {
		defer func() {
			if closeStand != "" {
				_ = p.orderer().Close(closeStand)
			}
			if after, e := p.store.Run(id); e == nil {
				p.deliverNow(after, env.readyNotice(after, readied))
				p.deliverNow(after, stood)
			}
		}()
	}
	if err == nil && run.Lock != "" {
		defer p.afterMark(run.ID, run.Lock)
	}
	var dup MarkDup
	if errors.As(err, &dup) {
		evs, _ := p.store.RunEvents(id)
		writeJSON(w, http.StatusOK, markAnswer(id, dup.Event, p.foldOf(run, evs), true))
		return
	}
	if err != nil {
		p.writeMarkErr(w, err)
		return
	}
	evs, _ := p.store.RunEvents(id)
	ans := markAnswer(id, got, p.foldOf(run, evs), false)
	if planObj.Mode == "draft" && planObj.Frame != nil && got.Ev == "start" && len(planObj.Frame.Require) > 0 {
		ans["require"] = append([]string(nil), planObj.Frame.Require...)
	}
	writeJSON(w, http.StatusOK, ans)
}

func asString(v any) string { s, _ := v.(string); return s }

// afterMark frees the lock of a run that this mark ended: the run that waits first for it starts.
func (p *Plugin) afterMark(id, lock string) {
	if r, err := p.store.Run(id); err == nil && isIn(r.Phase, "finished", "stopped") {
		p.promote(lock)
	}
}

// versionText is the plan text of the run's version ("" when it cannot be read).
func (p *Plugin) versionText(run Run) string {
	v, err := p.store.Version(run.Playbook, run.Version)
	if err != nil {
		return ""
	}
	return v.Text
}

// foldOf is the fold of a run read the way the marks were checked: against the agreement of its own version.
func (p *Plugin) foldOf(run Run, evs []RunEvent) Fold {
	planObj, digest, err := p.runPlanOf(run)
	if err != nil {
		return Fold{}
	}
	return FoldRunWith(planObj.Steps, foldRecords(evs, digest), digest, p.reagreeDropped(run), planMode(planObj))
}

func markAnswer(run string, e RunEvent, f Fold, dup bool) map[string]any {
	ans := map[string]any{"run": run, "seq": e.Seq, "event": e, "fold": f, "dup": dup, "page": runPage(run)}
	if e.Attempt > 0 {
		ans["attempt"] = e.Attempt
	}
	return ans
}

type adoptRequest struct {
	Fold struct {
		AgreedSHA string             `json:"agreed_sha"`
		Marks     map[string]string  `json:"marks"`
		Holder    map[string]Holder  `json:"holder"`
		Started   map[string]float64 `json:"started"`
		Rounds    map[string]int     `json:"rounds"`  // nil: not compared (a client that does not send them)
		Decided   map[string]string  `json:"decided"` // nil: not compared
	} `json:"fold"`
}

// mismatch names the first step, in the plan's order, whose mark, holder or start time differs between the two folds; "" when equal.
func mismatch(steps []Step, plugin Fold, local adoptRequest) (step, what string) {
	for _, s := range steps {
		n := StepNum(s)
		lm, ok := local.Fold.Marks[n]
		switch {
		case !ok || lm != plugin.Marks[n]:
			return n, fmt.Sprintf("the plugin holds %q for it, the local journal %q", plugin.Marks[n], lm)
		case isIn(lm, "run", "rollback"):
			ph, lh := plugin.Holder[n], local.Fold.Holder[n]
			if ph.By != lh.By || ph.As != lh.As {
				return n, fmt.Sprintf("the plugin holds %q (as %q) as its holder, the local journal %q (as %q)", ph.By, ph.As, lh.By, lh.As)
			}
			if math.Abs(plugin.Started[n]-local.Fold.Started[n]) > 0.001 {
				return n, "the two journals have another start time for it"
			}
		}
		if local.Fold.Rounds != nil && local.Fold.Rounds[n] != plugin.Rounds[n] {
			return n, fmt.Sprintf("the plugin counts %d failed fix rounds for it, the local journal %d", plugin.Rounds[n], local.Fold.Rounds[n])
		}
		if local.Fold.Decided != nil && local.Fold.Decided[n] != plugin.Decided[n] {
			return n, fmt.Sprintf("the plugin holds the answer %q of this condition, the local journal %q", plugin.Decided[n], local.Fold.Decided[n])
		}
	}
	return "", ""
}

// runAdopt flips a `mirror` run to `plugin` when the plugin's fold of the lines it holds equals the local fold the tool sends
// (design.md, Decision 17).
func (p *Plugin) runAdopt(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	if p.API == nil || !p.knownAccount(uid) {
		fail(w, http.StatusForbidden, "unknown account")
		return
	}
	id := r.PathValue("run")
	if !validRunID(id) {
		fail(w, http.StatusBadRequest, "bad run id")
		return
	}
	var req adoptRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxMarkBody)).Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, "bad body")
		return
	}
	run, err := p.store.Run(id)
	if err != nil {
		storeErr(w, err)
		return
	}
	owner, err := p.store.Owner(run.Playbook)
	if err != nil {
		storeErr(w, err)
		return
	}
	if !p.mayPublish(uid, owner) {
		fail(w, http.StatusForbidden, notYours(run.Playbook))
		return
	}
	if run.Authority == AuthorityPlugin {
		writeJSON(w, http.StatusOK, map[string]any{"run": id, "authority": AuthorityPlugin, "already": true})
		return
	}
	planObj, digest, err := p.runPlanOf(run)
	if err != nil {
		planErr(w, err)
		return
	}
	steps := planObj.Steps
	u, appErr := p.API.GetUser(uid)
	if appErr != nil || u == nil {
		fail(w, http.StatusServiceUnavailable, "the account could not be read")
		return
	}
	now := float64(p.now().UnixMilli()) / 1000
	lock := ""
	if plan, _ := ParsePlan(p.versionText(run)); plan != nil {
		lock = plan.Lock // a plan that names a lock is adopted only while no other run holds it (design.md, Decision 17)
	}
	vi, _ := p.versionInfoOf(run.Playbook, run.Version)
	env, _ := p.clockEnvOf(run) // a started step that is carried over has its clocks from the moment of the flip
	var readied []string
	var stood *Notice
	decide := func(ctx TransitCtx) (Transition, error) {
		run, evs := ctx.Run, ctx.Events
		if run.Authority == AuthorityPlugin {
			return Transition{}, MarkDup{}
		}
		if vi != nil && vi.hasBlock {
			if ok, why := authorityEnded(vi, run, run.Version, ctx.Standings, ctx.Grants, p.now().Unix()); !ok {
				return Transition{}, refuseMark(http.StatusConflict, "agreement-ended", "", "%s", why)
			}
		} else if why := agreementOf(ctx.Agreements, run.Version, digest); why != nil {
			return Transition{}, why
		}
		f := FoldRunWith(steps, foldRecords(evs, digest), digest, p.reagreeDropped(run), planMode(planObj))
		if n, what := mismatch(steps, f, req); n != "" {
			return Transition{}, refuseMark(http.StatusConflict, "mismatch", n, "the folds differ at step %s: %s; the run stays the local journal's", n, what)
		}
		if req.Fold.AgreedSHA != digest {
			return Transition{}, refuseMark(http.StatusConflict, "mismatch", "", "the agreement digests differ (the plugin holds %s, the local journal %s); the run stays the local journal's",
				clip(digest, 12), clip(req.Fold.AgreedSHA, 12))
		}
		if lock != "" && len(ctx.Holders) > 0 {
			h := ctx.Holders[0]
			return Transition{}, refuseMark(http.StatusConflict, "lock-held", "", "the lock %s is held by run %s of %s: the run stays the local journal's until that run is final", lock, h.ID, h.Playbook)
		}
		e := RunEvent{T: time.Unix(int64(now), 0).Format("2006-01-02T15:04:05-0700"), TS: now, Ev: "adopt", By: u.Username, SHA: digest,
			Via: "api", SentBy: uid, Origin: OriginPlugin}
		next := run
		next.Authority, next.Phase, next.Lock = AuthorityPlugin, phaseOf(steps, f), lock
		tr := Transition{Events: []RunEvent{e}}
		if env != nil {
			rc := env.recon(next, append(append([]RunEvent(nil), evs...), e), ctx.Clocks)
			rc.reconcile()
			tr.Events = append(tr.Events, rc.add...)
			tr.Clocks, tr.Cancel = rc.clocks, rc.cancel
			next, readied, stood = rc.run, rc.readied, rc.stood
		}
		tr.Next = &next
		return tr, nil
	}
	_, wrote, err := p.transit(id, lock, int64(now), decide)
	var dup MarkDup
	if errors.As(err, &dup) {
		writeJSON(w, http.StatusOK, map[string]any{"run": id, "authority": AuthorityPlugin, "already": true})
		return
	}
	if err != nil {
		p.writeMarkErr(w, err)
		return
	}
	got := wrote[0]
	if after, e := p.store.Run(id); e == nil {
		p.deliverNow(after, env.readyNotice(after, readied))
		p.deliverNow(after, stood)
	}
	evs, _ := p.store.RunEvents(id)
	m := markAnswer(id, got, p.foldOf(run, evs), false)
	m["authority"] = AuthorityPlugin
	writeJSON(w, http.StatusOK, m)
}
