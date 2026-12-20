package main

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// A run under way is re-agreed to a newer version of its playbook when the steps done or in hand are the same (docs/decisions.md,
// D57): the plugin's own bot orders a confirmation card of the edge in the run's thread, addressed to the approvers of the new
// version (the server's Confirmers bound them); a press of one of them moves the run to the new version, one step under the run's
// lock, and the marks of the same steps stay. A press of someone who may not give it is answered on the card; a no leaves the run
// on its version.

// Reagree is a card the plugin ordered to re-agree a run to a newer version of its playbook. It is open while the card can still be
// pressed: not finished and not expired. One run has one open re-agreement card.
type Reagree struct {
	Card      string `json:"card"`
	Run       string `json:"run"`
	Version   int    `json:"version"`
	Digest    string `json:"digest"`
	Requester string `json:"requester"`
	At        int64  `json:"at"`
	ExpiresAt int64  `json:"expires_at"`
	DoneAt    int64  `json:"done_at,omitempty"`
}

// ErrReagreeOpen is what AddReagree returns when the run has an open re-agreement card already.
var ErrReagreeOpen = errors.New("a re-agreement card is open for this run already")

// ReagreeStore is the part of Store that the re-agreement cards need.
type ReagreeStore interface {
	// AddReagree keeps a re-agreement card in one step: ErrReagreeOpen when the run has an open card at r.At (two attempts at once keep one).
	AddReagree(r Reagree) error
	// OpenReagree is the open re-agreement card of the run at `now`, or ErrNotFound.
	OpenReagree(run string, now int64) (Reagree, error)
	// ReagreeOfCard is the re-agreement card the card post was drawn for (finished ones too), or ErrNotFound.
	ReagreeOfCard(card string) (Reagree, error)
	// FinishReagree marks the card as carried out, declined or stale for good: it is not open any more.
	FinishReagree(card string, at int64) error
}

func (r Reagree) open(now int64) bool { return r.DoneAt == 0 && r.ExpiresAt > now }

func (m *MemoryStore) AddReagree(r Reagree) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range m.reagrees {
		if x.Run == r.Run && x.open(r.At) {
			return ErrReagreeOpen
		}
	}
	m.reagrees = append(m.reagrees, r)
	return nil
}

func (m *MemoryStore) OpenReagree(run string, now int64) (Reagree, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range m.reagrees {
		if x.Run == run && x.open(now) {
			return x, nil
		}
	}
	return Reagree{}, ErrNotFound
}

func (m *MemoryStore) ReagreeOfCard(card string) (Reagree, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range m.reagrees {
		if card != "" && x.Card == card {
			return x, nil
		}
	}
	return Reagree{}, ErrNotFound
}

func (m *MemoryStore) FinishReagree(card string, at int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.reagrees {
		if m.reagrees[i].Card == card && m.reagrees[i].DoneAt == 0 {
			m.reagrees[i].DoneAt = at
		}
	}
	return nil
}

const reagreeColumns = "card, run, version, digest, requester, at, expires_at, done_at"

func scanReagree(row interface{ Scan(...any) error }) (Reagree, error) {
	var r Reagree
	err := row.Scan(&r.Card, &r.Run, &r.Version, &r.Digest, &r.Requester, &r.At, &r.ExpiresAt, &r.DoneAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Reagree{}, ErrNotFound
	}
	return r, err
}

func (s *SQLStore) AddReagree(r Reagree) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext($1))", "aipb_reagree:"+r.Run); err != nil {
		return err
	}
	var one int
	if err := tx.QueryRow("SELECT 1 FROM aipb_reagree WHERE run = $1 AND done_at = 0 AND expires_at > $2", r.Run, r.At).Scan(&one); err == nil {
		return ErrReagreeOpen
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if _, err := tx.Exec("INSERT INTO aipb_reagree ("+reagreeColumns+") VALUES ($1, $2, $3, $4, $5, $6, $7, $8)",
		r.Card, r.Run, r.Version, r.Digest, r.Requester, r.At, r.ExpiresAt, r.DoneAt); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLStore) OpenReagree(run string, now int64) (Reagree, error) {
	return scanReagree(s.db.QueryRow("SELECT "+reagreeColumns+" FROM aipb_reagree WHERE run = $1 AND done_at = 0 AND expires_at > $2 ORDER BY at DESC LIMIT 1", run, now))
}

func (s *SQLStore) ReagreeOfCard(card string) (Reagree, error) {
	if card == "" {
		return Reagree{}, ErrNotFound
	}
	return scanReagree(s.db.QueryRow("SELECT "+reagreeColumns+" FROM aipb_reagree WHERE card = $1", card))
}

func (s *SQLStore) FinishReagree(card string, at int64) error {
	_, err := s.db.Exec("UPDATE aipb_reagree SET done_at = $2 WHERE card = $1 AND done_at = 0", card, at)
	return err
}

// ── the card ──────────────────────────────────────────────────────────────────────────────────────────────────────

func reagreeDo(run, name string, n int) string {
	return fmt.Sprintf("agree to run %s of %s, version %d", run, name, n)
}

func reagreeTitled(rest, run, name string, n int) bool {
	title, _, _ := strings.Cut(rest, "\n")
	return title == "🛡 **Confirm: "+reagreeDo(run, name, n)+"**"
}

// reagreeLine is the one line of the re-agreement card's command block: the run, the playbook, the new version and its digest.
func reagreeLine(run, name string, n int, digest string) string {
	return fmt.Sprintf("reagree run %s of %s version %d digest %s", run, name, n, digest)
}

func (p *Plugin) reagreeSpec(run Run, version int, kept []string, line string) map[string]any {
	why := fmt.Sprintf("Version %d of %s is in force now. Run %s began on version %d; the steps done or in hand are the same (%s). Press ✅ to move the run to version %d.",
		version, run.Playbook, run.ID, run.Version, strings.Join(kept, ", "), version)
	return map[string]any{
		"do":  reagreeDo(run.ID, run.Playbook, version),
		"why": whyWithLink(why, p.runLink(run.ID), "Read what it does first:"),
		"steps": []string{"Read version " + strconv.Itoa(version) + " of the playbook on its page.",
			"Press ✅ if the run may move to this version, ❌ if not.",
			"The plugin checks your press on the server and moves the run; its marks stay."},
		"keeps":    "The marks of the steps whose fingerprint is the same stay; a Confirm step asks its go again; the run's go and its Lock stay.",
		"rollback": "❌, or no press, leaves the run on its version: it takes no marks and a new run is needed for the new version.",
		"commands": []string{line},
	}
}

// ── fit: are the steps done and in hand the same? ───────────────────────────────────────────────────────────────

// reagreeFit compares the plan of the run's version with the plan of the newer version made with the same values: every step
// touched by the run's journal (a mark of it) and the step in hand must have the same id and the same fingerprint in the new plan.
// Untouched steps may change, come or go. plan is the new plan (nil when the version does not fit); why says why not ("" when it fits).
func (p *Plugin) reagreeFit(run Run, version int) (kept []string, plan *Plan, why string, err error) {
	oldPlan, oldDigest, err := p.runPlanOf(run)
	if err != nil {
		return nil, nil, "", err
	}
	vi, err := p.versionInfoOf(run.Playbook, version)
	if err != nil {
		return nil, nil, "", err
	}
	newPlan, _, bad := vi.valuesPlan(run.Playbook, run.Trigger, run.Values)
	if bad != "" {
		return nil, nil, bad, nil
	}
	if newPlan == nil {
		return nil, nil, "the playbook of version " + strconv.Itoa(version) + " cannot be read", nil
	}
	if bad := planProblems(newPlan); bad != "" {
		return nil, nil, bad, nil
	}
	evs, err := p.store.RunEvents(run.ID)
	if err != nil {
		return nil, nil, "", err
	}
	touched := map[string]bool{}
	for _, e := range evs {
		if e.Step != "" && isIn(e.Ev, markEvs...) {
			touched[e.Step] = true
		}
	}
	d := derive(run, oldPlan.Steps, evs, oldDigest, oldDigest)
	if d.Current != "" {
		touched[d.Current] = true
	}
	byNum := map[string]Step{}
	for _, s := range newPlan.Steps {
		byNum[StepNum(s)] = s
	}
	for _, s := range oldPlan.Steps {
		num := StepNum(s)
		if !touched[num] {
			continue
		}
		ns, ok := byNum[num]
		if !ok || Fingerprint(ns) != Fingerprint(s) {
			return nil, nil, "step " + num + " done or in hand is not the same in version " + strconv.Itoa(version), nil
		}
		kept = append(kept, num)
	}
	if len(kept) != len(touched) {
		return nil, nil, "a step marked in the run is not among the steps of its version", nil
	}
	return kept, newPlan, "", nil
}

// ── offering the card ───────────────────────────────────────────────────────────────────────────────────────────

// offerReagree returns the open re-agreement card of the run for the latest version of its playbook, ordering one when the run needs
// it and has none. A card of an older version is closed first. It returns ("", 0) when no card is offered; a failure is logged, never
// answered: a mark or a share does not depend on it.
func (p *Plugin) offerReagree(run Run) (string, int) {
	if run.Authority != AuthorityPlugin || !isIn(run.Phase, PhaseRunning, PhaseStood) {
		return "", 0
	}
	vs, err := p.store.Versions(run.Playbook)
	if err != nil || len(vs) == 0 {
		p.logf("run %s: the re-agreement card was not looked at: %v", run.ID, err)
		return "", 0
	}
	latest := vs[len(vs)-1].N
	now := p.now().Unix()
	old, err := p.store.OpenReagree(run.ID, now)
	hasOld := err == nil
	if err != nil && !errors.Is(err, ErrNotFound) {
		p.logf("run %s: the open re-agreement card was not read: %v", run.ID, err)
		return "", 0
	}
	if run.Version >= latest {
		if hasOld {
			if err := p.orderer().Close(old.Card); err != nil {
				p.logf("run %s: the stale card was not closed: %v", run.ID, err)
			}
			_ = p.store.FinishReagree(old.Card, now)
		}
		return "", 0
	}
	if hasOld && old.Version == latest {
		return old.Card, old.Version
	}
	if hasOld { // a newer version arrived: the card of the version before is of no use any more
		if err := p.orderer().Close(old.Card); err != nil {
			p.logf("run %s: the card of version %d was not closed: %v", run.ID, old.Version, err)
		}
		_ = p.store.FinishReagree(old.Card, now)
	}
	_, oldDigest, err := p.runPlanOf(run)
	if err != nil {
		p.logf("run %s: no re-agreement card: %v", run.ID, err)
		return "", 0
	}
	if run.Reagreed != "" && run.Reagreed == oldDigest {
		return "", 0
	}
	viOld, err := p.versionInfoOf(run.Playbook, run.Version)
	if err != nil {
		p.logf("run %s: no re-agreement card: %v", run.ID, err)
		return "", 0
	}
	if viOld.hasBlock {
		st, err := p.store.Standings(run.Playbook)
		if err != nil {
			p.logf("run %s: the standing agreement was not read: %v", run.ID, err)
			return "", 0
		}
		if standingCurrent(st, viOld.conceptDigest) != nil { // the standing agreement still stands: the run is not affected
			return "", 0
		}
	} else {
		ags, err := p.store.Agreements(run.Playbook)
		if err != nil {
			p.logf("run %s: the agreements were not read: %v", run.ID, err)
			return "", 0
		}
		if agreementOf(ags, run.Version, oldDigest) == nil { // the agreement of the run's version still stands
			return "", 0
		}
	}
	kept, plan, why, err := p.reagreeFit(run, latest)
	if err != nil {
		p.logf("run %s: no re-agreement card: %v", run.ID, err)
		return "", 0
	}
	if why != "" {
		p.logf("run %s: no re-agreement card to version %d: %s", run.ID, latest, why)
		return "", 0
	}
	if meta, err := p.store.PlaybookMeta(run.Playbook); err != nil {
		p.logf("run %s: no re-agreement card: %v", run.ID, err)
		return "", 0
	} else if meta.Source == SourceGit && len(p.confirmerLogins()) == 0 {
		return "", 0
	}
	vNew, err := p.store.Version(run.Playbook, latest)
	if err != nil {
		p.logf("run %s: no re-agreement card: %v", run.ID, err)
		return "", 0
	}
	digest, err := p.VersionDigest(vNew)
	if err != nil {
		p.logf("run %s: no re-agreement card: %v", run.ID, err)
		return "", 0
	}
	owner, err := p.store.Owner(run.Playbook)
	if err != nil {
		p.logf("run %s: no re-agreement card: %v", run.ID, err)
		return "", 0
	}
	to, bad := p.goAddressees(vNew, owner)
	if bad != nil {
		p.logf("run %s: no re-agreement card: %s", run.ID, bad.msg)
		return "", 0
	}
	if len(to) == 0 {
		p.logf("run %s: no re-agreement card: nobody among the approvers of %s may press it", run.ID, run.Playbook)
		return "", 0
	}
	if run.Channel == "" || run.Thread == "" {
		p.logf("run %s: no re-agreement card: the run has no thread", run.ID)
		return "", 0
	}
	bot, err := p.botUserID()
	if err != nil {
		p.logf("run %s: no re-agreement card: %v", run.ID, err)
		return "", 0
	}
	team := ""
	if ch, appErr := p.API.GetChannel(run.Channel); appErr == nil && ch != nil {
		team = ch.TeamId
	}
	life := int(plan.AgreeLife() / time.Second)
	line := reagreeLine(run.ID, run.Playbook, latest, digest)
	card, err := p.orderer().Order(CardOrder{Channel: run.Channel, Root: run.Thread, TeamID: team, ID: newConfirmID(),
		Spec: p.reagreeSpec(run, latest, kept, line), To: to, Mention: to, TTL: life, Agreement: true})
	if err != nil {
		p.logf("run %s: the re-agreement card was not ordered: %v", run.ID, err)
		return "", 0
	}
	ttl := life
	if ttl <= 0 {
		ttl = p.cardTTL()
	}
	row := Reagree{Card: card, Run: run.ID, Version: latest, Digest: digest, Requester: bot, At: now, ExpiresAt: now + int64(ttl)}
	switch err := p.store.AddReagree(row); {
	case err == nil:
		return card, latest
	case errors.Is(err, ErrReagreeOpen):
		_ = p.orderer().Close(card)
		if o, e := p.store.OpenReagree(run.ID, now); e == nil {
			return o.Card, o.Version
		}
		return "", 0
	default:
		_ = p.orderer().Close(card)
		p.logf("run %s: the re-agreement card was not kept: %v", run.ID, err)
		return "", 0
	}
}

// ── the press ───────────────────────────────────────────────────────────────────────────────────────────────────

// reagreePress reads a press on a re-agreement card. It says whether the post is such a card: a valid press of a person among the
// approvers of the new version moves the run to it (one step under the run's lock); a no leaves the run on its version; any other
// press is answered on the card and the card stays open.
func (p *Plugin) reagreePress(card, record string) bool {
	row, err := p.store.ReagreeOfCard(card)
	if err != nil {
		return false
	}
	edge := p.edgeID()
	if row.DoneAt != 0 || edge == "" {
		return true
	}
	press, _, _, why := p.pressRecord(record, edge, p.settings().PropsPrefix)
	if why != nil || strProp(press, "post") != card {
		return true
	}
	answer := strProp(press, "answer")
	if answer != "yes" && answer != "no" {
		return true
	}
	if _, seen := p.pressSaid.LoadOrStore(record, true); seen {
		return true
	}
	now := p.now().Unix()
	finish := func() { _ = p.store.FinishReagree(card, now) }
	run, err := p.store.Run(row.Run)
	if err != nil {
		finish()
		return true
	}
	if !isIn(run.Phase, PhaseRunning, PhaseStood) || run.Version >= row.Version || run.Reagreed == row.Digest {
		finish()
		switch {
		case run.Reagreed == row.Digest:
			p.sayOn(card, fmt.Sprintf("Nothing to agree: run %s is already on version %d.", run.ID, run.Version))
		case run.Version >= row.Version:
			p.sayOn(card, fmt.Sprintf("Nothing to agree: run %s is on version %d already.", run.ID, run.Version))
		default:
			p.sayOn(card, fmt.Sprintf("Nothing to agree: run %s is %s.", run.ID, run.Phase))
		}
		return true
	}
	vs, err := p.store.Versions(run.Playbook)
	if err != nil {
		p.logf("run %s: the re-agreement press was not read: %v", run.ID, err)
		return true
	}
	if len(vs) != row.Version {
		latest := len(vs)
		finish()
		p.sayOn(card, fmt.Sprintf("Version %d of %s is in force now: this card was for version %d. The run stays on version %d.",
			latest, run.Playbook, row.Version, run.Version))
		p.offerReagree(run)
		return true
	}
	v := vs[row.Version-1]
	digest, err := p.VersionDigest(v)
	if err != nil || digest != row.Digest {
		finish()
		p.sayOn(card, fmt.Sprintf("Nothing to agree: version %d of %s is not the content this card was for.", row.Version, run.Playbook))
		return true
	}
	owner, err := p.store.Owner(run.Playbook)
	if err != nil {
		p.logf("run %s: the re-agreement press was not read: %v", run.ID, err)
		return true
	}
	bot, err := p.botUserID()
	if err != nil {
		return true
	}
	approvers := p.approvers(v, owner)
	pid, login, _, bad := p.checkEdgeRecord(edgeCheck{record: record, answer: answer, owner: owner, denied: "the re-agreement",
		line:        reagreeLine(run.ID, run.Playbook, row.Version, row.Digest),
		titled:      func(rest string) bool { return reagreeTitled(rest, run.ID, run.Playbook, row.Version) },
		titleHint:   fmt.Sprintf("%q", "🛡 **Confirm: "+reagreeDo(run.ID, run.Playbook, row.Version)+"**"),
		requesterOK: func(id string) bool { return id == bot },
		eligible:    func(id, l string) bool { return approvers[strings.ToLower(l)] && p.mayGive(approvers, id, l) == nil }})
	if bad == nil {
		bad = p.mayGive(approvers, pid, login)
	}
	if bad != nil {
		p.sayOn(card, "That press was not taken: "+bad.msg)
		return true
	}
	if answer == "no" {
		finish()
		p.sayOn(card, fmt.Sprintf("Run %s stays on version %d: agreeing to move it to version %d was declined by @%s. A new run is needed for version %d.",
			run.ID, run.Version, row.Version, login, row.Version))
		return true
	}
	kept, _, fitWhy, err := p.reagreeFit(run, row.Version)
	if err != nil || fitWhy != "" {
		finish()
		p.logf("run %s: the re-agreement to version %d does not fit: %v %s", run.ID, row.Version, err, fitWhy)
		p.sayOn(card, fmt.Sprintf("Nothing to agree: the steps done or in hand are not the same in version %d.", row.Version))
		return true
	}
	whyText := "same steps"
	if len(kept) > 0 {
		whyText = "same steps: " + strings.Join(kept, ", ")
	}
	newRun := run
	newRun.Version, newRun.Digest = row.Version, row.Digest
	env, envErr := p.clockEnvOf(newRun)
	if envErr != nil {
		p.logf("run %s: its clocks are not looked at after this re-agreement: %v", run.ID, envErr)
	}
	var got Run
	var readied []string
	var stood *Notice
	got, _, err = p.store.Transit(row.Run, "", now, func(tc TransitCtx) (Transition, error) {
		if tc.Run.Version != run.Version || tc.Run.Version >= row.Version || !isIn(tc.Run.Phase, PhaseRunning, PhaseStood) || tc.Run.Reagreed == row.Digest {
			return Transition{}, MarkDup{}
		}
		next := tc.Run
		next.Version, next.Digest, next.Reagreed = row.Version, row.Digest, row.Digest
		ev := stamp("reagreed", login, strconv.Itoa(row.Version), whyText, record, "")
		ev.SHA, ev.Via = row.Digest, via
		tr := Transition{Events: []RunEvent{ev}}
		if env != nil {
			rc := env.recon(next, append(append([]RunEvent(nil), tc.Events...), tr.Events...), tc.Clocks)
			rc.reconcile()
			tr.Events = append(tr.Events, rc.add...)
			tr.Clocks, tr.Cancel = rc.clocks, rc.cancel
			next, readied, stood = rc.run, rc.readied, rc.stood
		}
		tr.Next = &next
		return tr, nil
	})
	var dup MarkDup
	if errors.As(err, &dup) {
		finish()
		return true
	}
	if err != nil {
		p.logf("run %s: the re-agreement could not be written: %v", run.ID, err)
		return true
	}
	finish()
	p.sayOn(card, fmt.Sprintf("Run %s of %s moves to version %d, agreed by @%s.", run.ID, run.Playbook, row.Version, login))
	nextStep := ""
	if evs, e := p.store.RunEvents(run.ID); e == nil {
		nextStep = p.newRunReader().detail(got, evs).Current
	}
	msg := fmt.Sprintf("Run %s of %s was re-agreed to version %d by @%s: the steps done or in hand are the same; the run goes on", got.ID, got.Playbook, row.Version, login)
	if nextStep != "" {
		msg += " from step " + nextStep
	}
	msg += "."
	p.say(got, msg, p.runLink(got.ID))
	if env != nil {
		p.deliverNow(got, env.readyNotice(got, readied))
	}
	p.deliverNow(got, stood)
	return true
}
