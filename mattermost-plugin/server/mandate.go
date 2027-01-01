package main

import (
	"errors"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// D50: the go of a run is a mandate for the commands of its steps. `GET /api/v1/mandate` answers whether the go of a run
// covers a role and a command — for ai-most's confirm guard, which asks it before it demands a card of the person. The read
// changes nothing: no event is written and the store is not changed.

// mandateGoFresh is how long a go stands as a mandate, in seconds (two hours).
const mandateGoFresh = 2 * 3600

var (
	mandateMarkRe     = regexp.MustCompile(`^aipb\s+playbook\s+(start|done|fail|wait|stop|decide|choose)\s+(run-[0-9a-f]{12})\s+(\S+)(\s+.*)?$`)
	mandateFileToken  = regexp.MustCompile(`^[A-Za-z0-9_./-]+\.(?:ya?ml|sh|py)$`)
	mandateFileInDo   = regexp.MustCompile(`[A-Za-z0-9_./-]+\.(?:ya?ml|sh|py)`)
	mandateWhitespace = regexp.MustCompile(`\s+`)
)

// mandateAnswer is what the route answers: ok and why, and the run and the step in hand when one was found.
type mandateAnswer struct {
	OK   bool   `json:"ok"`
	Why  string `json:"why"`
	Run  string `json:"run"`
	Step string `json:"step"`
	// Kind is "command" only when the role's step in hand was found and the command did not match it (D85); a general refusal has none.
	Kind string `json:"kind,omitempty"`
}

// mandate answers `GET /api/v1/mandate?role=<role>&command=<command>[&run=<id>]`.
func (p *Plugin) mandate(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	role := strings.TrimSpace(q.Get("role"))
	raw := q.Get("command")
	cmd := normalizeCommand(raw)
	if role == "" {
		fail(w, http.StatusBadRequest, "role is required")
		return
	}
	if cmd == "" {
		fail(w, http.StatusBadRequest, "command is required")
		return
	}
	id := q.Get("run")
	if id != "" && !validRunID(id) {
		fail(w, http.StatusBadRequest, "bad run id")
		return
	}
	rr := p.newRunReader()
	if id != "" {
		run, err := p.store.Run(id)
		if errors.Is(err, ErrNotFound) {
			writeJSON(w, http.StatusOK, mandateAnswer{Why: "run " + id + " not found"})
			return
		} else if err != nil {
			storeErr(w, err)
			return
		}
		ans, err := p.mandateFor(rr, run, role, raw, cmd)
		if err != nil {
			storeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, ans)
		return
	}
	ans, err := p.mandateFind(rr, role, raw, cmd)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ans)
}

// mandateFind picks the single running run whose step in hand waits for role, and evaluates it.
func (p *Plugin) mandateFind(rr *runReader, role, raw, cmd string) (mandateAnswer, error) {
	all, err := p.store.Runs("", 0)
	if err != nil {
		return mandateAnswer{}, err
	}
	var cand []Run
	var ids []string
	for _, r := range all {
		if r.Phase == PhaseRunning {
			cand = append(cand, r)
			ids = append(ids, r.ID)
		}
	}
	evs, err := p.store.EventsOfRuns(ids)
	if err != nil {
		return mandateAnswer{}, err
	}
	var matched []Run
	for _, run := range cand {
		planObj, digest, err := p.runPlanOf(run)
		if errors.Is(err, errUnreadablePlan) {
			continue
		} else if err != nil {
			return mandateAnswer{}, err
		}
		d := deriveWith(run, planObj.Steps, evs[run.ID], digest, rr.agreedFor(run), p.reagreeDropped(run), planMode(planObj))
		if d.Current != "" && named(d.CurrentWho, role) {
			matched = append(matched, run)
		}
	}
	switch len(matched) {
	case 0:
		return mandateAnswer{Why: "no running run waits for role " + role}, nil
	case 1:
		return p.mandateFor(rr, matched[0], role, raw, cmd)
	}
	sort.Slice(matched, func(i, j int) bool { return matched[i].ID < matched[j].ID })
	shown := matched
	if len(shown) > 5 {
		shown = shown[:5]
	}
	names := make([]string, len(shown))
	for i, r := range shown {
		names[i] = r.ID
	}
	why := "several running runs wait for " + role + ": " + strings.Join(names, ", ")
	if len(matched) > len(shown) {
		why += " and " + strconv.Itoa(len(matched)-len(shown)) + " more"
	}
	return mandateAnswer{Why: why}, nil
}

// mandateFor judges a run against the role and the normalized command; an error is a failure of the store only.
func (p *Plugin) mandateFor(rr *runReader, run Run, role, raw, cmd string) (mandateAnswer, error) {
	if run.Authority != AuthorityPlugin {
		return mandateAnswer{Why: "the run is not the plugin's", Run: run.ID}, nil
	}
	planObj, digest, err := p.runPlanOf(run)
	if errors.Is(err, errUnreadablePlan) {
		return mandateAnswer{Why: "the playbook of the run cannot be read", Run: run.ID}, nil
	} else if err != nil {
		return mandateAnswer{}, err
	}
	steps := planObj.Steps
	evs, err := p.store.RunEvents(run.ID)
	if err != nil {
		return mandateAnswer{}, err
	}
	d := deriveWith(run, steps, evs, digest, rr.agreedFor(run), p.reagreeDropped(run), planMode(planObj))
	no := func(why, step string) (mandateAnswer, error) {
		return mandateAnswer{Why: why, Run: run.ID, Step: step}, nil
	}
	cur := stepByNum(steps, d.Current)
	recovery := cur != nil && asString(cur["kind"]) == "recovery"
	inHand := run.Phase == PhaseRunning && d.State == "running"
	recoveryRun := recovery && isIn(run.Phase, PhaseRunning, "stopped") && isIn(d.State, "running", "stopped", "failed")
	if !inHand && !recoveryRun {
		word := run.Phase
		if word == "" || run.Phase == PhaseRunning {
			word = d.State
		}
		return no("the run is not running: "+word, d.Current)
	}
	v, err := p.store.Version(run.Playbook, run.Version)
	if errors.Is(err, ErrNotFound) {
		return no("the playbook version of the run is not found", d.Current)
	} else if err != nil {
		return mandateAnswer{}, err
	}
	vi, err := p.verInfo(v)
	if err != nil {
		return no("the playbook of the run cannot be read", d.Current)
	}
	// D63: a run of a concept with `go: none` began without a go card, under the standing agreement; that agreement is its mandate.
	// D64: a run begun under a grant gets its mandate from that grant.
	standingRun := run.GoCard == "" && run.Trigger == "autorun" && vi.hasBlock && vi.block != nil && vi.block.Go == "none"
	draft := planObj.Mode == "draft"
	var covered string  // the source of the mandate, with a %s for what the command is
	var termUntil int64 // when the grant or the standing agreement ends, 0 without a term
	if standingRun && run.GrantID > 0 && run.StandingID == 0 {
		gs, err := p.grantsOf(run.RequestedBy)
		if err != nil {
			return mandateAnswer{}, err
		}
		now := p.now().Unix()
		var g *Grant
		if draft {
			g = grantCurrent(gs, run.RequestedBy, run.Playbook, vi.conceptDigest, now)
		} else {
			g = grantByID(gs, run.GrantID)
		}
		if g == nil && draft {
			// a draft right is by the frame digest: a renewed right of the same digest (a grant or a standing agreement)
			st, serr := p.store.Standings(run.Playbook)
			if serr == nil {
				if ok, why := authorityEnded(vi, run, run.Version, st, gs, now); !ok {
					return no(why, d.Current)
				}
				if cur := standingCurrent(st, vi.conceptDigest, now); cur != nil {
					when := time.Unix(cur.GivenAt, 0).UTC().Format("2006-01-02 15:04 UTC")
					if cur.TermSecs > 0 {
						termUntil = cur.Until
						until := time.Unix(cur.Until, 0).UTC().Format("2006-01-02 15:04 UTC")
						covered = fmt.Sprintf("the standing agreement of %s given by @%s at %s (term %s, until %s) covers the command: %%s",
							run.Playbook, cur.GivenBy, when, standingTermLabel(vi, cur), until)
					} else {
						covered = fmt.Sprintf("the standing agreement of %s given by @%s at %s covers the command: %%s", run.Playbook, cur.GivenBy, when)
					}
				}
			}
		}
		if covered == "" {
			if g == nil {
				return no(fmt.Sprintf("the run has no grant #%d", run.GrantID), d.Current)
			}
			if g.Role != run.RequestedBy {
				return no(fmt.Sprintf("the grant #%d is not of role %s", g.ID, run.RequestedBy), d.Current)
			}
			switch grantState(*g, now) {
			case "expired":
				return no(fmt.Sprintf("the grant #%d for role %s has expired (term %s)", g.ID, g.Role, grantTermLabel(*g)), d.Current)
			case "withdrawn":
				return no(fmt.Sprintf("the grant #%d for role %s %s", g.ID, g.Role, grantEnded(*g)), d.Current)
			}
			if !g.covers(run.Playbook, vi.conceptDigest) {
				return no(fmt.Sprintf("the grant #%d for role %s no longer covers %s", g.ID, g.Role, run.Playbook), d.Current)
			}
			when := time.Unix(g.GivenAt, 0).UTC().Format("2006-01-02 15:04 UTC")
			if g.TermSecs > 0 {
				termUntil = g.Until
				until := time.Unix(g.Until, 0).UTC().Format("2006-01-02 15:04 UTC")
				covered = fmt.Sprintf("the grant #%d to role %s given by @%s at %s (term %s, until %s) covers the command: %%s",
					g.ID, g.Role, g.GivenBy, when, grantTermLabel(*g), until)
			} else {
				covered = fmt.Sprintf("the grant #%d to role %s given by @%s at %s (no term) covers the command: %%s", g.ID, g.Role, g.GivenBy, when)
			}
		}
	} else if standingRun {
		now := p.now().Unix()
		st, err := p.store.Standings(run.Playbook)
		if err != nil {
			return mandateAnswer{}, err
		}
		cur := standingCurrent(st, vi.conceptDigest, now)
		if cur == nil {
			why := "the run has no current standing agreement of " + run.Playbook
			var last *Standing
			for i := range st {
				if st[i].Digest == vi.conceptDigest {
					last = &st[i]
				}
			}
			if last != nil {
				switch standingState(*last, now) {
				case "expired":
					why = fmt.Sprintf("the standing agreement of %s has expired (term %s)", run.Playbook, standingTermLabel(vi, last))
				case "withdrawn":
					why = fmt.Sprintf("the standing agreement of %s was withdrawn", run.Playbook)
				}
			}
			if draft {
				why += ": renew the right — a person gives it again"
			}
			return no(why, d.Current)
		}
		if cur.ID != run.StandingID && !draft {
			return no(fmt.Sprintf("the run was begun under standing agreement #%d; the standing agreement in force is #%d", run.StandingID, cur.ID), d.Current)
		}
		approver := false
		for _, a := range ParseApprovers(v.Text) {
			if strings.EqualFold(a, cur.GivenBy) {
				approver = true
				break
			}
		}
		if !approver {
			return no("the standing agreement was given by @"+cur.GivenBy+", not an approver of the playbook", d.Current)
		}
		when := time.Unix(cur.GivenAt, 0).UTC().Format("2006-01-02 15:04 UTC")
		if cur.TermSecs > 0 {
			termUntil = cur.Until
			until := time.Unix(cur.Until, 0).UTC().Format("2006-01-02 15:04 UTC")
			covered = fmt.Sprintf("the standing agreement of %s given by @%s at %s (term %s, until %s) covers the command: %%s",
				run.Playbook, cur.GivenBy, when, standingTermLabel(vi, cur), until)
		} else {
			covered = fmt.Sprintf("the standing agreement of %s given by @%s at %s (no term) covers the command: %%s", run.Playbook, cur.GivenBy, when)
		}
	} else {
		if run.GoBy == "" || run.GoAt <= 0 {
			return no("the run has no go", d.Current)
		}
		approver := false
		for _, a := range ParseApprovers(v.Text) {
			if strings.EqualFold(a, run.GoBy) {
				approver = true
				break
			}
		}
		if !approver {
			return no("the go was given by @"+run.GoBy+", not an approver of the playbook", d.Current)
		}
		if p.now().Unix()-run.GoAt > mandateGoFresh {
			return no("the go of the run is older than 2 hours", d.Current)
		}
		covered = fmt.Sprintf("the go of run %s (step %s, @%s) covers the command: %%s", run.ID, stepCalledIn(steps, d.Current), run.GoBy)
	}
	if d.Current == "" {
		return no("the run has no step in hand", "")
	}
	if !named(d.CurrentWho, role) {
		return no("step "+d.Current+" is "+d.CurrentWho+"'s, not "+role+"'s", d.Current)
	}
	do := ""
	isMark := false
	if m := mandateMarkRe.FindStringSubmatch(cmd); m != nil {
		isMark = m[2] == run.ID && m[3] == d.Current && !hasShellControl(raw)
	}
	varNames := []string{}
	variantName, variantOpen := "", true
	if cur != nil && len(stepVariants(cur)) > 0 {
		varNames = variantNames(cur)
		ra := roundAttemptOf(steps, evs, digest, d.Current, planMode(planObj), p.reagreeDropped(run))
		variantName, variantOpen = ra.Variant, ra.Open
	} else if cur != nil {
		do = normalizeCommand(asString(cur["do"]))
	}
	ok, what := false, ""
	if planObj.Mode == "draft" {
		if isMark {
			ok, what = true, "step's mark"
		} else {
			fields := strings.Fields(cmd)
			if cur == nil {
				return no("the run has no step in hand", "")
			}
			opMatched := false
			for _, op := range draftOpsOfText(asString(cur["do"])) {
				if slices.Equal(strings.Fields(op), fields) {
					opMatched = true
					break
				}
			}
			reason := ""
			if !opMatched {
				reason = "the command is not an operation of the revision's do"
			} else {
				hits := draftMatchAllow(planObj.Frame, fields, draftValuesSet(p.draftValues(run)))
				if len(hits) == 0 {
					reason = "the operation is not in the frame"
				} else if len(hits) > 1 {
					reason = fmt.Sprintf("the operation is ambiguous: it matches Allow %s and Allow %s", hits[0], hits[1])
				}
			}
			if reason != "" {
				why := "the command is not of step " + d.Current + " of run " + run.ID + ": " + reason
				return mandateAnswer{Why: mandateCut(why, mandateWhyMax), Run: run.ID, Step: d.Current, Kind: "command"}, nil
			}
			ok, what = true, "step's command"
		}
	} else if len(varNames) > 0 {
		if isMark {
			ok, what = true, "step's mark"
		} else if !variantOpen {
			return mandateAnswer{Why: mandateCut("the command is not of step "+d.Current+" of run "+run.ID+
				": no attempt of the step is open — start it with a variant ("+strings.Join(varNames, ", ")+")", mandateWhyMax),
				Run: run.ID, Step: d.Current, Kind: "command"}, nil
		} else {
			vdo := normalizeCommand(variantText(cur, variantName, "do"))
			if ok2, why2 := mandateDoCovers(raw, cmd, vdo); ok2 {
				ok, what = true, "step's command (variant "+variantName+")"
			} else {
				if why2 == "" {
					why2 = "the command is not of the step's variant " + variantName
				}
				return mandateAnswer{Why: mandateCut("the command is not of step "+d.Current+" of run "+run.ID+": "+why2, mandateWhyMax),
					Run: run.ID, Step: d.Current, Kind: "command"}, nil
			}
		}
	} else {
		ok, what = mandateCovers(raw, cmd, run.ID, d.Current, do)
		if !ok {
			// what is the reason of the refusal; "" keeps the generic text (the reason names only the role's own words)
			why := "the command is not of step " + d.Current + " of run " + run.ID
			if what != "" {
				why += ": " + what
			}
			return mandateAnswer{Why: mandateCut(why, mandateWhyMax), Run: run.ID, Step: d.Current, Kind: "command"}, nil
		}
	}
	// D78: a run without a go card has no go to grow stale; its mandate for the step's work lives as long as the step's own
	// `within` (at most mandateCapMax), else two hours, counted from the start of the step's round (mandateStepStart). The
	// run's own mark commands do no work — the plugin judges them — so they stay covered and an agent can record a failure.
	capNote := ""
	if standingRun && what != "step's mark" {
		start, from := mandateStepStart(steps, foldRecords(evs, rr.agreedFor(run)), digest, d.Current, run, p.reagreeDropped(run), planMode(planObj))
		if cur == nil || start <= 0 {
			return no("the start of step "+d.Current+" is unknown: no mandate", d.Current)
		}
		within := asString(cur["within"])
		limit, label := durationSecs(within), within
		if limit <= 0 {
			limit, label = mandateGoFresh, "2h"
		}
		if limit > mandateCapMax {
			limit, label = mandateCapMax, "7d (at most)"
		}
		started := int64(start)
		end := started + limit
		at := time.Unix(started, 0).UTC().Format("2006-01-02 15:04 UTC")
		endText := time.Unix(end, 0).UTC().Format("2006-01-02 15:04 UTC")
		if p.now().Unix() >= end {
			return no(fmt.Sprintf("the mandate of step %s ended at %s (within %s from %s at %s)", d.Current, endText, label, from, at), d.Current)
		}
		if termUntil > 0 && termUntil < end {
			capNote = fmt.Sprintf("; the step's mandate ends at %s (the end of the term)", time.Unix(termUntil, 0).UTC().Format("2006-01-02 15:04 UTC"))
		} else {
			capNote = fmt.Sprintf("; the step's mandate ends at %s (within %s)", endText, label)
		}
	}
	return mandateAnswer{OK: true, Why: fmt.Sprintf(covered, what) + capNote, Run: run.ID, Step: d.Current}, nil
}

// mandateWhyMax is the longest refusal text the route sends: one line, so the bridge can show it whole.
const mandateWhyMax = 300

// mandateCapMax bounds the cap of a step's mandate: a `within` of weeks does not lend a mandate of weeks (D78).
const mandateCapMax = 7 * 86400

// mandateStepStart is the moment the cap of step num is counted from, and how the text names it: the moment the step became the
// current step in its current round, never the moment somebody took it (a start delayed to the end of the window would double
// it) and never moved by a mark of the step's own — not a wait, not a take, not a start again (the role would restart its own
// clock). A round opens when the step became the current step: its predecessors done, decided or skipped (the run's start
// without any), a pass of its loop, the moment a failure or the end of its loop sent the run to a recovery step, the failure of
// its own `else fix` or `else rollback` when the step was taken (held by a start): a new round, a new count. The loop may renew
// the count at most `max` passes — the playbook's own bound, agreed by the person. 0 means the start is unknown.
func mandateStepStart(steps []Step, recs []RunEvent, digest, num string, run Run, dropped map[string]bool, mode ...string) (float64, string) {
	cur := stepByNum(steps, num)
	if cur == nil {
		return 0, ""
	}
	f := FoldRunWith(steps, recs, digest, dropped, mode...)
	open, from := float64(run.StartedAt), "the moment it was ready"
	if after, ok := cur["after"].([]any); ok {
		for _, a := range after {
			if m, ok := f.Marked[anyStr(a)]; ok && m.TS > open && isIn(m.Ev, "done", "decide", "skip") {
				open = m.TS
			}
		}
	}
	cond, inLoop := cur["loop"].(string)
	ifNot := asString(stepMap(cur, "if_not")["kind"])
	held := false // the step was started and not yet waited, done, stopped or skipped in the records read so far
	for _, r := range recs {
		switch {
		case inLoop && r.Step == cond && r.Ev == "decide" && r.Value == "yes" && r.TS > open:
			open = r.TS
		case r.Step == num && r.Ev == "start":
			held = true
		case r.Step == num && isIn(r.Ev, "wait", "done", "stop", "skip", "rolled-back"):
			held = false
		case r.Step == num && r.Ev == "fail":
			if held && (ifNot == "fix" || ifNot == "rollback") && r.TS > open {
				open = r.TS
				if ifNot == "rollback" {
					from = "the rollback mark"
				}
			}
			held = false
		}
	}
	if asString(cur["kind"]) == "recovery" {
		// the moment the fold turned the step on: a failure or the end of a loop sent the run to it, as many times as a pass reset it
		prev := "off"
		for i := range recs {
			now := FoldRunWith(steps, recs[:i+1], digest, dropped, mode...).Marks[num]
			if prev == "off" && now != "off" && recs[i].TS > open {
				open = recs[i].TS
			}
			prev = now
		}
	}
	return open, from
}

// standingTermLabel is the term label of a standing agreement: the concept's own as written when it matches, else the derived one.
func standingTermLabel(vi *verInfo, s *Standing) string {
	if vi != nil && vi.block != nil && vi.block.TermSecs > 0 && vi.block.TermSecs == s.TermSecs && vi.block.TermLabel != "" {
		return vi.block.TermLabel
	}
	if s.Term != "" {
		return s.Term
	}
	if s.TermSecs > 0 {
		return TermText(s.TermSecs)
	}
	return "no term"
}

func stepByNum(steps []Step, num string) Step {
	for _, s := range steps {
		if StepNum(s) == num {
			return s
		}
	}
	return nil
}

// mandateCovers says whether the command is of the step: a mark of the run for the step, or a command the step's `do` names.
// The text is what the command is when it is covered, and the reason of the refusal ("" for none) when it is not.
func mandateCovers(raw, cmd, runID, step, do string) (bool, string) {
	if m := mandateMarkRe.FindStringSubmatch(cmd); m != nil {
		if m[2] == runID && m[3] == step && !hasShellControl(raw) {
			return true, "step's mark"
		}
		return false, ""
	}
	ok, why := mandateDoCovers(raw, cmd, do)
	if ok {
		return true, "step's command"
	}
	return false, why
}

// normalizeCommand collapses every run of whitespace to one space and trims; the case is kept.
func normalizeCommand(s string) string {
	return strings.TrimSpace(mandateWhitespace.ReplaceAllString(s, " "))
}

// hasShellControl refuses a mark whose raw text holds a shell control before any whitespace is collapsed; a step's own
// command may be wrapped in ssh with shell controls (a redirect to a log, `echo rc=$?`), and only its tokens are compared.
func hasShellControl(raw string) bool {
	return strings.ContainsAny(raw, ";|&`><\n\r") || strings.Contains(raw, "$(")
}

// mandateTokens splits the raw command on whitespace and shell punctuation: a quoted `do` of a step is one command, and
// its tokens (a file, a `--limit` value, a pin) are read whole.
func mandateTokens(raw string) []string {
	return strings.FieldsFunc(raw, func(r rune) bool {
		switch r {
		case ';', '|', '&', '<', '>', '(', ')', '`', '\'', '"':
			return true
		}
		return unicode.IsSpace(r)
	})
}

func isWordByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '.' || b == '_' || b == '/' || b == '-'
}

// wordIn says whether tok occurs in text as a word: the byte before and after it is not [A-Za-z0-9._/-].
func wordIn(text, tok string) bool {
	if tok == "" {
		return false
	}
	for off := 0; off <= len(text); {
		i := strings.Index(text[off:], tok)
		if i < 0 {
			return false
		}
		i += off
		j := i + len(tok)
		before := i == 0 || !isWordByte(text[i-1])
		after := j == len(text) || !isWordByte(text[j])
		if before && after {
			return true
		}
		off = i + 1
	}
	return false
}

// mandateDoCovers says whether the command is the command of the step as its rendered `do` names it (Decision 69): an
// ansible command is read as a shell structure, anything else must be a whole-token span of the `do`.
func mandateDoCovers(raw, cmd, do string) (bool, string) {
	if do == "" {
		return false, ""
	}
	tokens := mandateTokens(raw)
	if len(tokens) == 0 {
		return false, ""
	}
	ansible := false
	for _, tok := range tokens {
		if strings.ToLower(path.Base(tok)) == "ansible-playbook" {
			ansible = true
			break
		}
	}
	if !ansible {
		return wordIn(do, cmd), ""
	}
	return mandateAnsibleCovers(raw, do)
}
