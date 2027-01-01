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
	// Once is the Allow name of a draft one-time operation the covered command matches (D14, D102): the hook calls again with reserve=1.
	Once string `json:"once,omitempty"`
}

// errReserveStop ends a reserve decision with the answer written by the decision itself and no event to write.
var errReserveStop = errors.New("reserve stopped")

// mandate answers `GET /api/v1/mandate?role=<role>&command=<command>[&run=<id>][&reserve=1]` (D50, D14, D102).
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
	if q.Has("reserve") && q.Get("reserve") != "1" {
		fail(w, http.StatusBadRequest, "reserve is 1")
		return
	}
	reserve := q.Get("reserve") == "1"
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
		p.answerMandate(w, rr, run, role, raw, cmd, reserve)
		return
	}
	if reserve { // a reserve names its run, or the single running run that waits for the role
		run, ans, err := p.mandatePick(rr, role)
		if err != nil {
			storeErr(w, err)
			return
		}
		if ans != nil {
			writeJSON(w, http.StatusOK, *ans)
			return
		}
		p.answerMandate(w, rr, run, role, raw, cmd, true)
		return
	}
	ans, err := p.mandateFind(rr, role, raw, cmd)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ans)
}

// mandatePick picks the single running run whose step in hand waits for role: the run, or the refusal answer (nil run).
func (p *Plugin) mandatePick(rr *runReader, role string) (Run, *mandateAnswer, error) {
	all, err := p.store.Runs("", 0)
	if err != nil {
		return Run{}, nil, err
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
		return Run{}, nil, err
	}
	var matched []Run
	for _, run := range cand {
		planObj, digest, err := p.runPlanOf(run)
		if errors.Is(err, errUnreadablePlan) {
			continue
		} else if err != nil {
			return Run{}, nil, err
		}
		mode := planMode(planObj)
		steps := planObj.Steps
		if mode == "draft" {
			steps = draftStepsOf(draftRevisions(evs[run.ID]))
		}
		d := deriveWith(run, steps, evs[run.ID], digest, rr.agreedFor(run), p.reagreeDropped(run), mode)
		if d.Current != "" && named(d.CurrentWho, role) {
			matched = append(matched, run)
		}
	}
	switch len(matched) {
	case 0:
		return Run{}, &mandateAnswer{Why: "no running run waits for role " + role}, nil
	case 1:
		return matched[0], nil, nil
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
	return Run{}, &mandateAnswer{Why: why}, nil
}

// mandateFind picks the single running run whose step in hand waits for role, and evaluates it.
func (p *Plugin) mandateFind(rr *runReader, role, raw, cmd string) (mandateAnswer, error) {
	run, ans, err := p.mandatePick(rr, role)
	if err != nil || ans != nil {
		if ans != nil {
			return *ans, nil
		}
		return mandateAnswer{}, err
	}
	a, _, err := p.mandateFor(rr, run, role, raw, cmd)
	return a, err
}

// mandateState is everything the judgement of a mandate reads, gathered before the pure judgement so the reserve can judge
// again inside the run's lock from the fresh run and journal without calling the store.
type mandateState struct {
	run       Run
	planObj   *Plan
	steps     []Step
	evs       []RunEvent
	digest    string
	agreed    string
	dropped   dropsBySHA
	mode      string
	v         Version
	vi        *verInfo
	grants    []Grant
	standings []Standing
	standsOK  bool
	now       int64
	dvals     map[string]bool
}

// mandateInfo is what the judgement found beyond the answer for a draft work command (D14, D102).
type mandateInfo struct {
	op     string // the matched Allow name
	once   bool   // the operation is listed in Once:
	rev    int    // the step's current revision
	open   bool   // the step is in an open attempt
	permit int    // the permit state of the operation
	holder RunEvent
}

// mandateCommandRefusal is the refusal of a command of the step in hand that fails a bound of the revision or the frame.
func mandateCommandRefusal(runID, step, reason string) mandateAnswer {
	why := "the command is not of step " + step + " of run " + runID + ": " + reason
	return mandateAnswer{Why: mandateCut(why, mandateWhyMax), Run: runID, Step: step, Kind: "command"}
}

// mandateFor judges a run against the role and the normalized command; an error is a failure of the store only.
func (p *Plugin) mandateFor(rr *runReader, run Run, role, raw, cmd string) (mandateAnswer, mandateInfo, error) {
	env, early, err := p.mandatePrep(rr, run)
	if err != nil || early != nil {
		if early != nil {
			return *early, mandateInfo{}, nil
		}
		return mandateAnswer{}, mandateInfo{}, err
	}
	return mandateJudge(env, role, raw, cmd)
}

// answerMandate judges the run and, for a one-time operation with reserve=1, reserves the permit in one transaction of the
// run's store (D14, D102): the bounds are judged again inside the lock against the fresh run and its journal.
func (p *Plugin) answerMandate(w http.ResponseWriter, rr *runReader, run Run, role, raw, cmd string, reserve bool) {
	env, early, err := p.mandatePrep(rr, run)
	if err != nil {
		storeErr(w, err)
		return
	}
	if early != nil {
		writeJSON(w, http.StatusOK, *early)
		return
	}
	ans, _, err := mandateJudge(env, role, raw, cmd)
	if err != nil {
		storeErr(w, err)
		return
	}
	if !reserve || !ans.OK {
		writeJSON(w, http.StatusOK, ans)
		return
	}
	rp := rr.plan(run.Playbook, run.Version)
	now := p.now().Unix()
	var final mandateAnswer
	_, _, terr := p.transit(run.ID, "", now, func(tc TransitCtx) (Transition, error) {
		e := &mandateState{run: tc.Run, planObj: env.planObj, steps: draftStepsOf(draftRevisions(tc.Events)), evs: tc.Events, digest: env.digest,
			agreed: draftAgreedOf(tc.Agreements, rp, tc.Run, tc.Standings, tc.Grants, now), dropped: env.dropped, mode: env.mode, v: env.v, vi: env.vi,
			grants: tc.Grants, standings: tc.Standings, standsOK: true, now: now, dvals: env.dvals}
		a, inf, jerr := mandateJudge(e, role, raw, cmd)
		if jerr != nil {
			return Transition{}, jerr
		}
		if !a.OK {
			final = a
			return Transition{}, errReserveStop
		}
		if !inf.once {
			final = mandateCommandRefusal(tc.Run.ID, a.Step,
				"the operation is not one-time in the current revision: a reserve is only for a one-time operation")
			return Transition{}, errReserveStop
		}
		if !inf.open {
			final = mandateCommandRefusal(tc.Run.ID, a.Step, "the step is not in an open attempt: start it before a one-time operation")
			return Transition{}, errReserveStop
		}
		ev := RunEvent{Ev: "permit", Op: inf.op, Step: a.Step, Rev: inf.rev, By: role, TS: float64(now),
			T: time.Unix(now, 0).Format("2006-01-02T15:04:05-0700"), SHA: env.digest, Via: "api", Origin: OriginPlugin}
		final = a
		return Transition{Events: []RunEvent{ev}}, nil
	})
	if terr != nil {
		if errors.Is(terr, errReserveStop) {
			writeJSON(w, http.StatusOK, final)
			return
		}
		storeErr(w, terr)
		return
	}
	writeJSON(w, http.StatusOK, final)
}

// mandatePrep gathers what the judgement of a mandate needs from the store; early is a refusal that needs no judgement.
func (p *Plugin) mandatePrep(rr *runReader, run Run) (*mandateState, *mandateAnswer, error) {
	if run.Authority != AuthorityPlugin {
		return nil, &mandateAnswer{Why: "the run is not the plugin's", Run: run.ID}, nil
	}
	planObj, digest, err := p.runPlanOf(run)
	if errors.Is(err, errUnreadablePlan) {
		return nil, &mandateAnswer{Why: "the playbook of the run cannot be read", Run: run.ID}, nil
	} else if err != nil {
		return nil, nil, err
	}
	evs, err := p.store.RunEvents(run.ID)
	if err != nil {
		return nil, nil, err
	}
	mode := planMode(planObj)
	steps := planObj.Steps
	if mode == "draft" {
		steps = draftStepsOf(draftRevisions(evs))
	}
	agreed := rr.agreedFor(run)
	dropped := p.reagreeDropped(run)
	d := deriveWith(run, steps, evs, digest, agreed, dropped, mode)
	no := func(why, step string) (*mandateState, *mandateAnswer, error) {
		return nil, &mandateAnswer{Why: why, Run: run.ID, Step: step}, nil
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
		return nil, nil, err
	}
	vi, err := p.verInfo(v)
	if err != nil {
		return no("the playbook of the run cannot be read", d.Current)
	}
	// D63: a run of a concept with `go: none` began without a go card, under the standing agreement; that agreement is its mandate.
	// D64: a run begun under a grant gets its mandate from that grant.
	standingRun := run.GoCard == "" && run.Trigger == "autorun" && vi.hasBlock && vi.block != nil && vi.block.Go == "none"
	draft := planObj.Mode == "draft"
	env := &mandateState{run: run, planObj: planObj, steps: steps, evs: evs, digest: digest, agreed: agreed, dropped: dropped,
		mode: mode, v: v, vi: vi, now: p.now().Unix()}
	if draft {
		env.dvals = draftValuesOf(vi, run)
	}
	if standingRun && run.GrantID > 0 && run.StandingID == 0 {
		gs, err := p.grantsOf(run.RequestedBy)
		if err != nil {
			return nil, nil, err
		}
		env.grants = gs
		if draft {
			st, serr := p.store.Standings(run.Playbook)
			env.standings, env.standsOK = st, serr == nil
		}
	} else if standingRun {
		st, err := p.store.Standings(run.Playbook)
		if err != nil {
			return nil, nil, err
		}
		env.standings, env.standsOK = st, true
	}
	return env, nil, nil
}

// mandateJudge is the pure judgement of a mandate over the gathered env: the same rules for the check and for the reserve
// inside the run's lock (D14, D102).
func mandateJudge(env *mandateState, role, raw, cmd string) (mandateAnswer, mandateInfo, error) {
	run, planObj, steps, evs, digest, agreed, dropped, mode, v, vi, now := env.run, env.planObj, env.steps, env.evs, env.digest, env.agreed, env.dropped, env.mode, env.v, env.vi, env.now
	d := deriveWith(run, steps, evs, digest, agreed, dropped, mode)
	no := func(why, step string) (mandateAnswer, mandateInfo, error) {
		return mandateAnswer{Why: why, Run: run.ID, Step: step}, mandateInfo{}, nil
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
	// D63: a run of a concept with `go: none` began without a go card, under the standing agreement; that agreement is its mandate.
	// D64: a run begun under a grant gets its mandate from that grant.
	standingRun := run.GoCard == "" && run.Trigger == "autorun" && vi.hasBlock && vi.block != nil && vi.block.Go == "none"
	draft := planObj.Mode == "draft"
	var covered string  // the source of the mandate, with a %s for what the command is
	var termUntil int64 // when the grant or the standing agreement ends, 0 without a term
	if standingRun && run.GrantID > 0 && run.StandingID == 0 {
		gs := env.grants
		var g *Grant
		if draft {
			g = grantCurrent(gs, run.RequestedBy, run.Playbook, vi.conceptDigest, now)
		} else {
			g = grantByID(gs, run.GrantID)
		}
		if g == nil && draft {
			// a draft right is by the frame digest: a renewed right of the same digest (a grant or a standing agreement)
			st := env.standings
			if env.standsOK {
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
		st := env.standings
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
		if now-run.GoAt > mandateGoFresh {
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
		ra := roundAttemptOf(steps, evs, digest, d.Current, mode, dropped)
		variantName, variantOpen = ra.Variant, ra.Open
	} else if cur != nil {
		do = normalizeCommand(asString(cur["do"]))
	}
	ok, what := false, ""
	onceOut := ""
	info := mandateInfo{}
	if draft {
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
			matched := ""
			isOnce := false
			if !opMatched {
				reason = "the command is not an operation of the revision's do"
			} else {
				hits := draftMatchAllow(planObj.Frame, fields, env.dvals)
				if len(hits) == 0 {
					reason = "the operation is not in the frame"
				} else if len(hits) > 1 {
					reason = fmt.Sprintf("the operation is ambiguous: it matches Allow %s and Allow %s", hits[0], hits[1])
				} else {
					matched = hits[0]
					isOnce = slices.Contains(planObj.Frame.Once, matched)
				}
			}
			revs := draftRevisions(evs)
			fold := FoldRunWith(steps, foldRecords(evs, agreed), digest, dropped, mode)
			if reason == "" {
				if prob := draftOnceRevisionProblem(planObj.Frame, cur, env.dvals); prob != "" {
					reason = prob
				}
			}
			if reason == "" {
				if prob := draftOrderProblem(planObj.Frame, strings.Join(fields, " "), matched, env.dvals, draftDoneSteps(revs, fold)); prob != "" {
					reason = prob
				}
			}
			st, holder := draftPermitFree, RunEvent{}
			if reason == "" && isOnce {
				st, holder = draftPermitState(evs, matched)
				if st != draftPermitFree {
					reason = draftPermitWhy(matched, st, holder)
				}
			}
			info = mandateInfo{op: matched, once: isOnce, rev: revs[d.Current].Rev, open: isIn(fold.Marks[d.Current], "run", "rollback"), permit: st, holder: holder}
			if reason != "" {
				return mandateCommandRefusal(run.ID, d.Current, reason), info, nil
			}
			ok, what = true, "step's command"
			if isOnce {
				onceOut = matched
			}
		}
	} else if len(varNames) > 0 {
		if isMark {
			ok, what = true, "step's mark"
		} else if !variantOpen {
			return mandateAnswer{Why: mandateCut("the command is not of step "+d.Current+" of run "+run.ID+
				": no attempt of the step is open — start it with a variant ("+strings.Join(varNames, ", ")+")", mandateWhyMax),
				Run: run.ID, Step: d.Current, Kind: "command"}, mandateInfo{}, nil
		} else {
			vdo := normalizeCommand(variantText(cur, variantName, "do"))
			if ok2, why2 := mandateDoCovers(raw, cmd, vdo); ok2 {
				ok, what = true, "step's command (variant "+variantName+")"
			} else {
				if why2 == "" {
					why2 = "the command is not of the step's variant " + variantName
				}
				return mandateAnswer{Why: mandateCut("the command is not of step "+d.Current+" of run "+run.ID+": "+why2, mandateWhyMax),
					Run: run.ID, Step: d.Current, Kind: "command"}, mandateInfo{}, nil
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
			return mandateAnswer{Why: mandateCut(why, mandateWhyMax), Run: run.ID, Step: d.Current, Kind: "command"}, mandateInfo{}, nil
		}
	}
	// D78: a run without a go card has no go to grow stale; its mandate for the step's work lives as long as the step's own
	// `within` (at most mandateCapMax), else two hours, counted from the start of the step's round (mandateStepStart). The
	// run's own mark commands do no work — the plugin judges them — so they stay covered and an agent can record a failure.
	capNote := ""
	if standingRun && what != "step's mark" {
		start, from := mandateStepStart(steps, foldRecords(evs, agreed), digest, d.Current, run, dropped, mode)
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
		if now >= end {
			return no(fmt.Sprintf("the mandate of step %s ended at %s (within %s from %s at %s)", d.Current, endText, label, from, at), d.Current)
		}
		if termUntil > 0 && termUntil < end {
			capNote = fmt.Sprintf("; the step's mandate ends at %s (the end of the term)", time.Unix(termUntil, 0).UTC().Format("2006-01-02 15:04 UTC"))
		} else {
			capNote = fmt.Sprintf("; the step's mandate ends at %s (within %s)", endText, label)
		}
	}
	ans := mandateAnswer{OK: true, Why: fmt.Sprintf(covered, what) + capNote, Run: run.ID, Step: d.Current, Once: onceOut}
	return ans, info, nil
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
func mandateStepStart(steps []Step, recs []RunEvent, digest, num string, run Run, dropped dropsBySHA, mode ...string) (float64, string) {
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
