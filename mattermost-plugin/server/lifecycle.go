package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"
)

// The end of a playbook and of a run (design.md, Decision 42). Both are decisions, so both are a person's press on an edge card, as the
// standing agreement is: the plugin takes the act only from a bot, through `aimost api`, with the id of the edge's press record, and checks
// that record and the card it names on the server itself. The page shows the command that orders the card and has no button that decides.
//
//   - archive: the playbook is hidden from the list and takes no new run; its versions, runs and pages stay. The same card with `off` brings it back.
//   - cancel: a run that has not ended is put in the final state `cancelled`, with who and why; its lock is free and its clocks are gone.

const maxCancelWhy = 200 // characters of the reason a card carries

func archiveLine(name, state, digest string) string {
	return fmt.Sprintf("archive playbook %s %s digest %s", name, state, digest)
}

func archiveDo(name, state string) string {
	return archiveDoLang("en", name, state)
}

func archiveDoLang(lang, name, state string) string {
	if state == "off" {
		return trIn(lang, "order.archive_do_off", name)
	}
	return trIn(lang, "order.archive_do_on", name)
}

func archiveTitled(rest, name, state string) bool {
	return confirmTitled(rest, archiveDoLang("en", name, state), archiveDoLang("ru", name, state))
}

// whyHash is the part of the reason a card's command line carries: the press is of exactly this reason, the body cannot change it (16 hex
// digits, 64 bits: a second reason with the same hash is out of reach of anyone who could order the card).
func whyHash(why string) string {
	sum := sha256.Sum256([]byte(why))
	return hex.EncodeToString(sum[:])[:16]
}

func cancelLine(run, why string) string {
	return fmt.Sprintf("cancel run %s why %s", run, whyHash(why))
}

func cancelDo(run string) string { return cancelDoLang("en", run) }

func cancelDoLang(lang, run string) string { return trIn(lang, "order.cancel_do", run) }

func cancelTitled(rest, run string) bool {
	return confirmTitled(rest, cancelDoLang("en", run), cancelDoLang("ru", run))
}

// confirmed is the server's own limit on who may give an act: the Confirmers setting, when it names anyone.
func (p *Plugin) confirmed(pid, login string) *markRefusal {
	ids, set, bad := p.confirmerIDs()
	if bad != nil {
		return refuseMark(bad.code, "record", "", "%s", bad.msg)
	}
	if set && !ids[pid] {
		return refuseMark(http.StatusForbidden, "record", "", "%s is not among the confirmers of this server (the plugin setting Confirmers)", login)
	}
	return nil
}

// fromGit says a name belongs to the plugin's own bot, as a playbook read from git does: no person stands behind it, so no owner's bot can be told
// from another bot. For such a name the check of the owner's bot is not what refuses an act: a person of the `Approvers:` line pressing the card is.
func (p *Plugin) fromGit(owner string) bool {
	bot, _ := p.botUserID()
	return bot != "" && owner == bot
}

// maySend says a bot may carry the act on a name: the bots of the owner, and for a name from git any bot (the press of an approver is the proof).
func (p *Plugin) maySend(uid, owner string) bool {
	if p.ownBot(uid) { // the plugin vouches for the card it ordered for a person it checked (orders.go); the press is checked as for any card
		return true
	}
	return p.botOwner(uid) != "" && (p.fromGit(owner) || p.mayPublish(uid, owner))
}

// archivedNow says a playbook is archived: a run of it does not begin.
func (p *Plugin) archivedNow(name string) bool {
	meta, err := p.store.PlaybookMeta(name)
	return err == nil && meta.ArchivedAt != 0
}

// ownerLogin is the login of the person a name belongs to ("" when it belongs to the plugin's own bot, which has no person).
func (p *Plugin) ownerLogin(owner string) string {
	if p.fromGit(owner) {
		return ""
	}
	if u, appErr := p.API.GetUser(p.principal(owner)); appErr == nil && u != nil && !u.IsBot {
		return u.Username
	}
	return ""
}

type archiveRequest struct {
	Record string `json:"record"`
	State  string `json:"state"` // "on" archives, "off" brings the playbook back
}

// archive takes the archiving of a playbook, or its return, from a bot that may publish it, on the proof of an edge press record. Only a person
// of the playbook's `Approvers:` line, or the person the name belongs to, may press the card.
func (p *Plugin) archive(w http.ResponseWriter, r *http.Request) {
	uid, name := userID(r), r.PathValue("name")
	if !nameRe.MatchString(name) {
		fail(w, http.StatusBadRequest, "bad playbook name")
		return
	}
	var req archiveRequest
	if err := decodeBody(w, r, &req); err != nil || req.Record == "" || len(req.Record) > 64 || (req.State != "on" && req.State != "off") {
		fail(w, http.StatusBadRequest, "archiving names `on` or `off` and the id of the edge's press record")
		return
	}
	if p.API == nil || (p.botOwner(uid) == "" && !p.ownBot(uid)) {
		fail(w, http.StatusForbidden, "archiving comes only from a bot, through aimost api; the page has no button that decides")
		return
	}
	owner, err := p.store.Owner(name)
	if err != nil {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	if !p.maySend(uid, owner) {
		fail(w, http.StatusForbidden, notYours(name))
		return
	}
	vs, err := p.store.Versions(name)
	if err != nil || len(vs) == 0 {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	latest := vs[len(vs)-1]
	digest, err := p.VersionDigest(latest)
	if err != nil {
		storeErr(w, err)
		return
	}
	approvers, person := p.approvers(latest, owner), p.ownerLogin(owner)
	eligible := func(id, l string) bool {
		return approvers[strings.ToLower(l)] || (person != "" && strings.EqualFold(l, person))
	}
	var press edgePress
	pid, login, _, why := p.checkEdgeRecord(edgeCheck{record: req.Record, line: archiveLine(name, req.State, digest), answer: "yes", owner: owner,
		titled:      func(rest string) bool { return archiveTitled(rest, name, req.State) },
		titleHint:   fmt.Sprintf("%q", "🛡 **Confirm: "+archiveDo(name, req.State)+"**"),
		requesterOK: func(id string) bool { return p.maySend(id, owner) },
		eligible:    eligible, denied: "the archiving", got: &press})
	if why == nil && !eligible(pid, login) {
		why = refuseMark(http.StatusForbidden, "record", "", "%s is not among the approvers of %s, nor is the person it belongs to", login, name)
	}
	if why == nil {
		why = p.confirmed(pid, login)
	}
	if why != nil {
		why.write(w)
		return
	}
	// the press is valid for the state of the playbook it was made in: the store takes the act only when the state is not the one asked for and
	// the press is after the last change of the state, in one step (two presses at once give one change)
	switch err := p.store.SetArchived(ArchiveAct{Playbook: name, On: req.State == "on", At: p.now().UnixMilli(), By: login, Record: req.Record, Card: press.card, PressAt: press.at}); {
	case errors.Is(err, ErrRecordUsed):
		fail(w, http.StatusConflict, "this press, or another press of the same card, gave an act already; one press is one act, and a card gives one")
	case errors.Is(err, ErrArchiveState):
		fail(w, http.StatusConflict, name+" is "+map[bool]string{true: "archived", false: "not archived"}[req.State == "on"]+" already")
	case errors.Is(err, ErrArchiveStale):
		fail(w, http.StatusConflict, "this press was made before the last change of the archive state of "+name+": the card is of a state that is gone; ask for a new card (aipb playbook archive "+name+map[bool]string{true: "", false: " off"}[req.State == "on"]+")")
	case err != nil:
		storeErr(w, err)
	default:
		if req.State == "off" {
			p.resumeWaiting(name) // the runs that were asked for before it was archived ask for their go again
		}
		writeJSON(w, http.StatusOK, map[string]any{"playbook": name, "archived": req.State == "on", "by": login})
	}
}

// archiveView is what the page and `aipb playbook archive` read: whether the playbook is archived, and the line the card that changes it names. It
// carries no list of who may press: the approvers are read from the agreement route, which every account reads as well.
type archiveView struct {
	Playbook   string `json:"playbook"`
	Archived   bool   `json:"archived"`
	ArchivedAt int64  `json:"archived_at,omitempty"`
	ArchivedBy string `json:"archived_by,omitempty"`
	Digest     string `json:"digest"`
	Line       string `json:"line"`               // the command block of the card that changes the state
	Owner      string `json:"owner"`              // the person the name belongs to, who may press the card too (the tool tells her with the approvers)
	AskCard    string `json:"ask_card,omitempty"` // the card a person asked the plugin for to change the state, while it can be pressed (Decision 46)
}

func (p *Plugin) archiveState(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	vs, err := p.store.Versions(name)
	if err != nil || len(vs) == 0 {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	latest := vs[len(vs)-1]
	digest, err := p.VersionDigest(latest)
	if err != nil {
		storeErr(w, err)
		return
	}
	meta, err := p.store.PlaybookMeta(name)
	if err != nil {
		storeErr(w, err)
		return
	}
	owner, _ := p.store.Owner(name)
	next := "on"
	if meta.ArchivedAt != 0 {
		next = "off"
	}
	out := archiveView{Playbook: name, Archived: meta.ArchivedAt != 0, ArchivedAt: meta.ArchivedAt, ArchivedBy: meta.ArchivedBy, Digest: digest,
		Line: archiveLine(name, next, digest), Owner: p.ownerLogin(owner), AskCard: p.openCard(map[string]string{"on": OrderArchive, "off": OrderRestore}[next], name)}
	writeJSON(w, http.StatusOK, out)
}

// ── cancelling a run ─────────────────────────────────────────────────────────────────────────────────────────────

type cancelRequest struct {
	Record string `json:"record"`
	Why    string `json:"why"`
}

// runOver says a run has no more life: a mark ended it, its go lapsed or was declined, or a person cancelled it.
func runOver(phase string) bool {
	return isIn(phase, "finished", "stopped", PhaseLapsed, PhaseDeclined, PhaseCancelled)
}

var errCancelOver = errors.New("the run is over already")

// mayOrderCancel: the bot that sends a cancel is one of the playbook's owner, or the bot that asked for the run; for a playbook from git any bot.
func (p *Plugin) mayOrderCancel(uid string, run Run, owner string) bool {
	if p.maySend(uid, owner) {
		return true
	}
	if p.botOwner(uid) == "" {
		return false
	}
	u, appErr := p.API.GetUser(uid)
	return appErr == nil && u != nil && run.RequestedBy != "" && strings.EqualFold(u.Username, run.RequestedBy)
}

// runCancel takes the cancelling of a run as a whole from a bot, on the proof of an edge press record: a person of the playbook's approvers, or
// the person who asked for the run, pressed a card that names this run and this reason.
func (p *Plugin) runCancel(w http.ResponseWriter, r *http.Request) {
	uid, id := userID(r), r.PathValue("run")
	if !validRunID(id) {
		fail(w, http.StatusBadRequest, "bad run id")
		return
	}
	var req cancelRequest
	if err := decodeBody(w, r, &req); err != nil || req.Record == "" || len(req.Record) > 64 {
		fail(w, http.StatusBadRequest, "cancelling names the reason and the id of the edge's press record")
		return
	}
	req.Why = strings.TrimSpace(req.Why)
	if n := utf8.RuneCountInString(req.Why); n == 0 || n > maxCancelWhy || hasControl(req.Why) || strings.ContainsAny(req.Why, "\n\r\t") {
		fail(w, http.StatusBadRequest, fmt.Sprintf("the reason is a line of 1 to %d characters", maxCancelWhy))
		return
	}
	if p.API == nil || (p.botOwner(uid) == "" && !p.ownBot(uid)) {
		fail(w, http.StatusForbidden, "cancelling comes only from a bot, through aimost api; the page has no button that decides")
		return
	}
	run, err := p.store.Run(id)
	if err != nil {
		storeErr(w, err)
		return
	}
	if run.Authority != AuthorityPlugin {
		fail(w, http.StatusConflict, "this run is kept by the tool on the machine that made it: stop it there (aipb playbook stop); the plugin only mirrors it")
		return
	}
	if runOver(run.Phase) {
		fail(w, http.StatusConflict, "this run is over already ("+run.Phase+"): nothing is left to cancel")
		return
	}
	owner, err := p.store.Owner(run.Playbook)
	if err != nil {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	if !p.mayOrderCancel(uid, run, owner) {
		fail(w, http.StatusForbidden, "the card was not asked for by a bot of the person who owns "+run.Playbook+" or of the one who asked for this run")
		return
	}
	v, err := p.store.Version(run.Playbook, run.Version)
	if err != nil {
		storeErr(w, err)
		return
	}
	approvers := p.approvers(v, owner)
	person := p.ownerLogin(owner)
	eligible := func(id, l string) bool { // an approver, the person the name belongs to (as she may archive it), the person who started the run
		return approvers[strings.ToLower(l)] || (person != "" && strings.EqualFold(l, person)) ||
			(run.Trigger == "button" && run.RequestedBy != "" && strings.EqualFold(l, run.RequestedBy))
	}
	pid, login, _, why := p.checkEdgeRecord(edgeCheck{record: req.Record, line: cancelLine(run.ID, req.Why), answer: "yes", owner: owner,
		titled:      func(rest string) bool { return cancelTitled(rest, run.ID) },
		titleHint:   fmt.Sprintf("%q", "🛡 **Confirm: "+cancelDo(run.ID)+"**"),
		requesterOK: func(rid string) bool { return p.mayOrderCancel(rid, run, owner) },
		eligible:    eligible, denied: "the cancelling"})
	if why == nil && !eligible(pid, login) {
		why = refuseMark(http.StatusForbidden, "record", "", "%s is neither among the approvers of %s, nor the person it belongs to, nor the person who asked for this run", login, run.Playbook)
	}
	if why == nil {
		why = p.confirmed(pid, login)
	}
	if why != nil {
		why.write(w)
		return
	}
	actors := p.cancelActors(run)
	got, err := p.cancelNow(run, login, req.Why, req.Record, uid)
	switch {
	case errors.Is(err, errCancelOver):
		fail(w, http.StatusConflict, "this run is over already: nothing is left to cancel (a cancel is final, so one press cannot give a second act)")
		return
	case err != nil:
		storeErr(w, err)
		return
	}
	// one post in the thread: it mentions who asked and the actor of the step in hand (D41, D42)
	p.tell(got, got.StartedBy, p.cancelledPost(got, login, req.Why, actors))
	p.promote(got.Lock) // the lock it held, or waited for, is free for the run behind it
	writeJSON(w, http.StatusOK, map[string]any{"run": got.ID, "state": PhaseCancelled, "by": login, "why": req.Why})
}

// cancelActors is the actor of the step in hand of a run, as the display resolves it (Decision 39): the login of its bot, so that the thread's post reaches it.
func (p *Plugin) cancelActors(run Run) string {
	owner, err := p.store.Owner(run.Playbook)
	if err != nil {
		return ""
	}
	if evs, err := p.store.RunEvents(run.ID); err == nil {
		if d := p.newRunReader().detail(run, evs); strings.TrimSpace(d.CurrentWho) != "" {
			return p.shownActorsOf(owner, d.CurrentWho, " ")
		}
	}
	return ""
}

// cancelledPost is what a run's thread is told when the run is cancelled: who, why, and the actors of the step that was in hand.
func (p *Plugin) cancelledPost(got Run, login, why, actors string) string {
	msg := p.tr("run.cancelled", got.ID, login, why)
	if actors != "" {
		msg += p.tr("run.cancelled_actors", actors)
	}
	return msg
}

// cancelNow puts a run that is not over in the final state cancelled, with who and why, on the record of a press that has been checked: one line in its
// journal, its clocks gone, its go card and stand card closed. errCancelOver when it ended first. The caller says it in the thread and frees its lock
// (`promote`).
func (p *Plugin) cancelNow(run Run, login, why, record, uid string) (Run, error) {
	now := p.now().Unix()
	var goCard, standCard string
	got, _, err := p.transit(run.ID, run.Lock, now, func(ctx TransitCtx) (Transition, error) {
		if runOver(ctx.Run.Phase) {
			return Transition{}, errCancelOver
		}
		next := ctx.Run
		goCard, standCard = next.GoCard, next.StandCard
		if next.StoodAt > 0 { // the time it stood is counted to its end
			next.StoodTotal += now - next.StoodAt
		}
		next.Phase, next.StoodAt, next.GoCard, next.StandCard = PhaseCancelled, 0, "", ""
		ev := stamp(p.now(), "cancelled", login, "", why, record, uid)
		ev.Via, ev.SHA = via, ctx.Run.Digest
		return Transition{Events: []RunEvent{ev}, Next: &next, Cancel: []ClockCancel{{Fired: true}}}, nil
	})
	if err != nil {
		return Run{}, err
	}
	for _, c := range []string{goCard, standCard} {
		if c != "" {
			_ = p.orderer().Close(c)
		}
	}
	return got, nil
}

type withdrawRequest struct {
	Why string `json:"why"`
}

var (
	errWithdrawOver  = errors.New("the run is over already")
	errWithdrawBegun = errors.New("the run has begun")
)

// runWithdraw takes back a run that still waits for its go, from the bot that asked for it, with no card of a person (Decision 52): its go
// card is closed, its clocks are gone and the run is in the final state `cancelled`, with who and why. A run that has begun or ended, a
// mirror run and a run a person started (Start) are left to a person's card (`runCancel`).
func (p *Plugin) runWithdraw(w http.ResponseWriter, r *http.Request) {
	uid, id := userID(r), r.PathValue("run")
	if !validRunID(id) {
		fail(w, http.StatusBadRequest, "bad run id")
		return
	}
	var req withdrawRequest
	if !strictBody(w, r, &req) {
		fail(w, http.StatusBadRequest, "withdrawing a request names only the reason, one line")
		return
	}
	why, ok := cleanWhy(req.Why)
	if !ok {
		fail(w, http.StatusBadRequest, fmt.Sprintf("the reason is a line of 1 to %d characters", maxCancelWhy))
		return
	}
	if p.API == nil || p.botOwner(uid) == "" {
		fail(w, http.StatusForbidden, "withdrawing a request comes only from a bot, through aimost api; the page has no button that decides")
		return
	}
	run, err := p.store.Run(id)
	if err != nil {
		storeErr(w, err)
		return
	}
	if run.Authority != AuthorityPlugin {
		fail(w, http.StatusConflict, "this run is kept by the tool on the machine that made it: stop it there (aipb playbook stop); the plugin only mirrors it")
		return
	}
	if runOver(run.Phase) {
		fail(w, http.StatusConflict, "this run is over already ("+run.Phase+"): nothing is left to cancel")
		return
	}
	if run.Phase != PhaseRequested {
		fail(w, http.StatusConflict, fmt.Sprintf("this run has begun (%s): only a run that waits for its go is withdrawn by the bot that asked; a person cancels it on a card (aipb playbook cancel %s --why \"…\")", run.Phase, run.ID))
		return
	}
	u, appErr := p.API.GetUser(uid)
	if appErr != nil || u == nil || run.RequestedBy == "" || !strings.EqualFold(u.Username, run.RequestedBy) {
		asked := ""
		if run.RequestedBy != "" {
			asked = " (@" + run.RequestedBy + ")"
		}
		fail(w, http.StatusForbidden, "withdrawing a request comes only from the bot that asked for this run"+asked)
		return
	}
	login := u.Username
	now := p.now().Unix()
	var goCard, standCard string
	got, _, err := p.transit(run.ID, run.Lock, now, func(ctx TransitCtx) (Transition, error) {
		if runOver(ctx.Run.Phase) {
			return Transition{}, errWithdrawOver
		}
		if ctx.Run.Phase != PhaseRequested {
			return Transition{}, errWithdrawBegun
		}
		next := ctx.Run
		goCard, standCard = next.GoCard, next.StandCard
		next.Phase, next.GoCard, next.StandCard = PhaseCancelled, "", ""
		ev := stamp(p.now(), "cancelled", login, "", why, "", uid)
		return Transition{Events: []RunEvent{ev}, Next: &next, Cancel: []ClockCancel{{Fired: true}}}, nil
	})
	switch {
	case errors.Is(err, errWithdrawOver):
		fail(w, http.StatusConflict, "this run is over already: nothing is left to cancel")
		return
	case errors.Is(err, errWithdrawBegun):
		fail(w, http.StatusConflict, "this run has begun: it is no longer waiting for its go")
		return
	case err != nil:
		storeErr(w, err)
		return
	}
	if goCard != "" {
		_ = p.orderer().Close(goCard)
	}
	if standCard != "" {
		_ = p.orderer().Close(standCard)
	}
	p.tell(got, got.StartedBy, p.tr("run.withdrawn", got.ID, p.actorBook().loginMention(login), why))
	p.promote(got.Lock) // a requested run holds no lock, so this is harmless; the lock is not touched
	writeJSON(w, http.StatusOK, map[string]any{"run": got.ID, "state": PhaseCancelled, "by": login, "why": why})
}
