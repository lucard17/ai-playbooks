package main

import (
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// A run under way is re-agreed to a newer version of its playbook when every step it touched has a step with the same id in that
// version (docs/decisions.md, D57 as amended by D60): the plugin's own bot posts into the run's thread what changed in the touched
// steps and orders a confirmation card of the edge there, addressed to the approvers of the new version (the server's Confirmers
// bound them); a press of one of them moves the run to the new version, one step under the run's lock: the marks of the same steps
// stay and a changed step returns to wait and is done again. A press of someone who may not give it is answered on the card; a no
// leaves the run on its version.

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
	// OpenReagrees lists every re-agreement card that can still be pressed at `now`, oldest first.
	OpenReagrees(now int64) ([]Reagree, error)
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

func (m *MemoryStore) OpenReagrees(now int64) ([]Reagree, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Reagree
	for _, x := range m.reagrees {
		if x.open(now) {
			out = append(out, x)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At < out[j].At })
	return out, nil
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

func (s *SQLStore) OpenReagrees(now int64) ([]Reagree, error) {
	rows, err := s.db.Query("SELECT "+reagreeColumns+" FROM aipb_reagree WHERE done_at = 0 AND expires_at > $1 ORDER BY at", now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Reagree{}
	for rows.Next() {
		r, err := scanReagree(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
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
	return reagreeDoLang("en", run, name, n)
}

func reagreeDoLang(lang, run, name string, n int) string {
	return trIn(lang, "reagree.do", run, name, n)
}

func reagreeTitled(rest, run, name string, n int) bool {
	return confirmTitled(rest, reagreeDoLang("en", run, name, n), reagreeDoLang("ru", run, name, n))
}

// reagreeLine is the one line of the re-agreement card's command block: the run, the playbook, the new version and its digest.
func reagreeLine(run, name string, n int, digest string) string {
	return fmt.Sprintf("reagree run %s of %s version %d digest %s", run, name, n, digest)
}

// reagreeStep is the step with the id num of a plan (nil for no plan or no such step).
func reagreeStep(plan *Plan, num string) Step {
	if plan == nil {
		return nil
	}
	return stepByNum(plan.Steps, num)
}

// reagreeSay is the say of a step as a card or a post names it: the newer plan's, else the older's ("" when neither has one).
func reagreeSay(num string, oldPlan, newPlan *Plan) string {
	if s := reagreeStep(newPlan, num); s != nil {
		if say := asString(s["say"]); say != "" {
			return say
		}
	}
	return asString(reagreeStep(oldPlan, num)["say"])
}

// reagreeNames lists steps as a card names them: the id and, when the step has one, its say.
func reagreeNames(ids []string, oldPlan, newPlan *Plan) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if say := reagreeSay(id, oldPlan, newPlan); say != "" {
			out = append(out, id+" ("+say+")")
		} else {
			out = append(out, id)
		}
	}
	return out
}

func (p *Plugin) reagreeSpec(run Run, version int, kept, changed []string, oldPlan, newPlan *Plan, line string) map[string]any {
	lang := p.lang()
	why := trIn(lang, "reagree.why_same", version, run.Playbook, run.ID, run.Version, strings.Join(kept, ", "), version)
	keeps := trIn(lang, "reagree.keeps")
	third := trIn(lang, "reagree.step3")
	if len(changed) > 0 {
		var parts []string
		if len(kept) > 0 {
			parts = append(parts, trIn(lang, "reagree.part_kept", strings.Join(reagreeNames(kept, oldPlan, newPlan), ", ")))
		}
		parts = append(parts, trIn(lang, "reagree.part_changed", strings.Join(reagreeNames(changed, oldPlan, newPlan), ", "), version))
		why = trIn(lang, "reagree.why_mixed", version, run.Playbook, run.ID, run.Version, strings.Join(parts, "; "))
		keeps = trIn(lang, "reagree.keeps_changed")
		third = trIn(lang, "reagree.step3_changed")
	}
	return map[string]any{
		"do":  reagreeDoLang(lang, run.ID, run.Playbook, version),
		"why": whyWithLink(why, p.runLink(run.ID), trIn(lang, "card.read_first")),
		"steps": []string{trIn(lang, "reagree.step1", version),
			trIn(lang, "reagree.step2"),
			third},
		"keeps":    keeps,
		"rollback": trIn(lang, "reagree.rollback"),
		"commands": []string{line},
	}
}

// ── fit: do the steps done and in hand have a step in the new plan? ─────────────────────────────────────────────

// reagreeFit compares the plan of the run's version with the plan of the newer version made with the same values: every step
// touched by the run's journal (a mark of it) and the step in hand must have a step with the same id in the new plan. Those with
// the same fingerprint are kept (their marks stay); those whose fingerprint changed are changed (they return to wait and are done
// again). Nothing touched may be gone. Untouched steps may change, come or go. plan is the new plan (nil when the version does not
// fit); why says why not ("" when it fits).
func (p *Plugin) reagreeFit(run Run, version int) (kept, changed []string, plan *Plan, why string, err error) {
	oldPlan, oldDigest, err := p.runPlanOf(run)
	if err != nil {
		return nil, nil, nil, "", err
	}
	vi, err := p.versionInfoOf(run.Playbook, version)
	if err != nil {
		return nil, nil, nil, "", err
	}
	newPlan, _, bad := vi.valuesPlan(run.Playbook, run.Trigger, run.Values)
	if bad != "" {
		return nil, nil, nil, bad, nil
	}
	if newPlan == nil {
		return nil, nil, nil, "the playbook of version " + strconv.Itoa(version) + " cannot be read", nil
	}
	if bad := planProblems(newPlan); bad != "" {
		return nil, nil, nil, bad, nil
	}
	evs, err := p.store.RunEvents(run.ID)
	if err != nil {
		return nil, nil, nil, "", err
	}
	touched := map[string]bool{}
	for _, e := range evs {
		if e.Step != "" && isIn(e.Ev, markEvs...) {
			touched[e.Step] = true
		}
	}
	d := derive(run, oldPlan.Steps, evs, oldDigest, oldDigest, planMode(oldPlan))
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
		if !ok {
			continue
		}
		if Fingerprint(ns, planMode(newPlan)) == Fingerprint(s, planMode(oldPlan)) {
			kept = append(kept, num)
		} else {
			changed = append(changed, num)
		}
	}
	if len(kept)+len(changed) != len(touched) {
		return nil, nil, nil, "a step marked in the run is not among the steps of its version", nil
	}
	return kept, changed, newPlan, "", nil
}

// ── the post in the thread: what changed in the steps done or in hand ───────────────────────────────────────────

// reagreeField is one field of a plan step in the order a plan writes it: the key of Step and the name the plan uses.
type reagreeField struct{ key, name string }

var reagreeFields = []reagreeField{
	{"who", "who"}, {"after", "after"}, {"within", "within"}, {"say", "say"},
	{"not_before", "not-before"}, {"not_after", "not-after"}, {"when", "when"},
	{"require", "require"}, {"do", "do"}, {"done", "ensure"}, {"if_not", "else"},
	{"confirm", "confirm"}, {"what", "step"},
}

// reagreeValue writes a step field's value as the post shows it.
func reagreeValue(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case int:
		return strconv.Itoa(x)
	case []any:
		parts := make([]string, 0, len(x))
		for _, e := range x {
			parts = append(parts, reagreeValue(e))
		}
		return strings.Join(parts, ", ")
	case map[string]any:
		kind, text := asString(x["kind"]), asString(x["text"])
		switch kind {
		case "":
			return text
		case "fix":
			if text != "" {
				return fmt.Sprintf("fix %s: %s", anyStr(x["n"]), text)
			}
			return "fix " + anyStr(x["n"])
		case "run":
			return "run " + asString(x["run"])
		default:
			if text != "" {
				return kind + ": " + text
			}
			return kind
		}
	default:
		return fmt.Sprint(v)
	}
}

// reagreeDiffPost is the post the plugin's bot makes in the run's thread before the re-agreement card: the steps done or in hand
// whose content changed in the newer version, each with its say and the lines of its changed fields. It is bounded; the tail
// names the page of the version.
func (p *Plugin) reagreeDiffPost(run Run, version int, oldPlan, newPlan *Plan, changed []string) string {
	lang := p.lang()
	var b strings.Builder
	b.WriteString(trIn(lang, "reagree.diff_head", run.ID, run.Playbook, version))
	for _, id := range changed {
		os, ns := reagreeStep(oldPlan, id), reagreeStep(newPlan, id)
		head := "`" + id + "`"
		if say := reagreeSay(id, oldPlan, newPlan); say != "" {
			head += " — " + say
		}
		b.WriteString("\n\n**" + head + "**")
		oldKind, newKind := asString(os["kind"]), asString(ns["kind"])
		if oldKind != newKind {
			b.WriteString("\nkind: " + oldKind + " → " + newKind)
		}
		for _, f := range reagreeFields {
			ov, nv := reagreeValue(os[f.key]), reagreeValue(ns[f.key])
			if ov == nv {
				continue
			}
			b.WriteString("\n" + f.name + ":")
			if dl, ok := lineDiff(ov, nv); ok && (strings.Contains(ov, "\n") || strings.Contains(nv, "\n")) {
				for _, l := range dl {
					b.WriteString("\n" + l.Op + " " + l.Text)
				}
				continue
			}
			b.WriteString("\n- " + ov + "\n+ " + nv)
		}
	}
	msg := b.String()
	const maxReagreePost = 6000
	link := p.playbookLink(run.Playbook)
	tail := trIn(lang, "reagree.diff_tail", version)
	if link != "" {
		tail = trIn(lang, "reagree.diff_tail_link", version, link)
	}
	if len(msg)+len(tail) > maxReagreePost {
		msg = clip(msg, maxReagreePost-len(tail)) + tail
	}
	return msg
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
	oldPlan, oldDigest, err := p.runPlanOf(run)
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
		now := p.now().Unix()
		st, err := p.store.Standings(run.Playbook)
		if err != nil {
			p.logf("run %s: the standing agreement was not read: %v", run.ID, err)
			return "", 0
		}
		if standingCurrent(st, viOld.conceptDigest, now) != nil { // the standing agreement still stands: the run is not affected
			return "", 0
		}
		if run.Trigger == "autorun" { // a run under a grant of its role for this digest is unaffected too
			if gs, gerr := p.grantsOf(run.RequestedBy); gerr == nil && grantCurrent(gs, run.RequestedBy, run.Playbook, viOld.conceptDigest, now) != nil {
				return "", 0
			}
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
	kept, changed, plan, why, err := p.reagreeFit(run, latest)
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
	if len(changed) > 0 {
		p.say(run, p.reagreeDiffPost(run, latest, oldPlan, plan, changed), p.playbookLink(run.Playbook))
	}
	card, err := p.orderer().Order(CardOrder{Channel: run.Channel, Root: run.Thread, TeamID: team, ID: newConfirmID(),
		Spec: p.reagreeSpec(run, latest, kept, changed, oldPlan, plan, line), To: to, Mention: to, TTL: life, Agreement: true})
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
	if row.DoneAt != 0 || p.edgeID() == "" {
		return true
	}
	var (
		now int64
		run Run
	)
	finish := func() { // a card whose end could not be written is read again with the next press event
		if err := p.store.FinishReagree(card, now); err != nil {
			p.logf("run %s: the re-agreement card was not finished: %v", row.Run, err)
			p.pressSaid.release(record)
		}
	}
	world := func(c *pressCtx) *pressShape {
		now = p.now().Unix()
		var err error
		run, err = p.store.Run(row.Run)
		if err != nil {
			finish()
			return nil
		}
		if !isIn(run.Phase, PhaseRunning, PhaseStood) || run.Version >= row.Version || run.Reagreed == row.Digest {
			finish()
			switch {
			case run.Reagreed == row.Digest:
				p.sayOn(card, p.tr("reagree.already_digest", run.ID, run.Version))
			case run.Version >= row.Version:
				p.sayOn(card, p.tr("reagree.already_version", run.ID, run.Version))
			default:
				p.sayOn(card, p.tr("reagree.already_phase", run.ID, run.Phase))
			}
			return nil
		}
		vs, err := p.store.Versions(run.Playbook)
		if err != nil {
			p.logf("run %s: the re-agreement press was not read: %v", run.ID, err)
			p.pressSaid.release(record)
			return nil
		}
		if len(vs) != row.Version {
			latest := len(vs)
			finish()
			p.sayOn(card, p.tr("reagree.force_now", latest, run.Playbook, row.Version, run.Version))
			p.offerReagree(run)
			return nil
		}
		v := vs[row.Version-1]
		digest, err := p.VersionDigest(v)
		if err != nil || digest != row.Digest {
			finish()
			p.sayOn(card, p.tr("reagree.not_content", row.Version, run.Playbook))
			return nil
		}
		owner, err := p.store.Owner(run.Playbook)
		if err != nil {
			p.logf("run %s: the re-agreement press was not read: %v", run.ID, err)
			p.pressSaid.release(record)
			return nil
		}
		bot, err := p.botUserID()
		if err != nil {
			p.pressSaid.release(record)
			return nil
		}
		approvers := p.approvers(v, owner)
		return &pressShape{
			confirm: edgeCheck{owner: owner, denied: "the re-agreement",
				line:        reagreeLine(run.ID, run.Playbook, row.Version, row.Digest),
				titled:      func(rest string) bool { return reagreeTitled(rest, run.ID, run.Playbook, row.Version) },
				titleHint:   fmt.Sprintf("%q", "🛡 **Confirm: "+reagreeDo(run.ID, run.Playbook, row.Version)+"**"),
				requesterOK: func(id string) bool { return id == bot },
				eligible:    func(id, l string) bool { return approvers[strings.ToLower(l)] && p.mayGive(approvers, id, l) == nil }},
			mayGive: func(id, l string) *markRefusal { return p.mayGive(approvers, id, l) },
			refused: func(c *pressCtx, bad *markRefusal) { p.sayOn(card, p.tr("press.not_taken", bad.msg)) },
		}
	}
	act := func(c *pressCtx, r pressResult) bool {
		return p.reagreeAct(row, run, card, record, r.login, r.answer, now, finish)
	}
	return p.readPress(pressReader{card: card, record: record, answers: true, claim: claimEarly, world: world, act: act})
}

// reagreeAct is what a valid press on a re-agreement card does: a no leaves the run on its version, a yes moves the run to the new
// one (one step under the run's lock). It says whether its write was done: when it was not, the press is read again.
func (p *Plugin) reagreeAct(row Reagree, run Run, card, record, login, answer string, now int64, finish func()) bool {
	if answer == "no" {
		finish()
		p.sayOn(card, p.tr("reagree.declined", run.ID, run.Version, row.Version, login, row.Version))
		return true
	}
	kept, changed, _, fitWhy, err := p.reagreeFit(run, row.Version)
	if err != nil || fitWhy != "" {
		finish()
		p.logf("run %s: the re-agreement to version %d does not fit: %v %s", run.ID, row.Version, err, fitWhy)
		p.sayOn(card, p.tr("reagree.no_fit", row.Version, fitWhy))
		return true
	}
	whyText := "same steps"
	if len(kept) > 0 {
		whyText = "same steps: " + strings.Join(kept, ", ")
	} else if len(changed) > 0 {
		whyText = "same steps: none"
	}
	if len(changed) > 0 {
		whyText += "; changed: " + strings.Join(changed, ", ")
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
	got, _, err = p.transit(row.Run, "", now, func(tc TransitCtx) (Transition, error) {
		if tc.Run.Version != run.Version || tc.Run.Version >= row.Version || !isIn(tc.Run.Phase, PhaseRunning, PhaseStood) || tc.Run.Reagreed == row.Digest {
			return Transition{}, MarkDup{}
		}
		next := tc.Run
		next.Version, next.Digest, next.Reagreed = row.Version, row.Digest, row.Digest
		ev := stamp(p.now(), "reagreed", login, strconv.Itoa(row.Version), whyText, record, "")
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
		return false
	}
	finish()
	p.sayOn(card, p.tr("reagree.moved", run.ID, run.Playbook, row.Version, login))
	nextStep := ""
	if evs, e := p.store.RunEvents(run.ID); e == nil {
		nextStep = p.newRunReader().detail(got, evs).Current
	}
	msg := p.tr("reagree.said_head", got.ID, got.Playbook, row.Version, login)
	if len(changed) > 0 {
		msg += p.tr("reagree.said_changed", strings.Join(changed, ", "))
	}
	msg += p.tr("reagree.said_goes")
	if nextStep != "" {
		msg += p.tr("reagree.said_from", nextStep)
	}
	msg += "."
	p.say(got, msg, p.runLink(got.ID))
	if env != nil {
		p.deliverNow(got, env.readyNotice(got, readied))
	}
	p.deliverNow(got, stood)
	return true
}
