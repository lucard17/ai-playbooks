package main

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
)

// A pause of a step's reminders (docs/decisions.md, D53): the actor of a step silences the nudges of a ready step or of an overdue
// holder and the stand that ends the chain, for 1m to 4h, so that a clean turn of the session is not taken over by a turn that a
// mention of a reminder starts. A mark of the step newer than the pause supersedes it.

const (
	minPauseSecs = 60    // 1m
	maxPauseSecs = 14400 // 4h
)

var (
	pauseForRe         = regexp.MustCompile(`^([0-9]+)([mh])$`)
	errPauseNotRunning = errors.New("the run is not running")
)

type pauseRequest struct {
	Step string `json:"step"`
	Why  string `json:"why"`
	For  string `json:"for"`
}

// pauseSecs reads `for` of a pause: a number and m or h, from 1m to 4h; false otherwise.
func pauseSecs(text string) (int64, bool) {
	m := pauseForRe.FindStringSubmatch(text)
	if m == nil {
		return 0, false
	}
	n, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil || n <= 0 || n > maxPauseSecs {
		return 0, false
	}
	unit := map[string]int64{"m": 60, "h": 3600}[m[2]]
	secs := n * unit
	if secs < minPauseSecs || secs > maxPauseSecs {
		return 0, false
	}
	return secs, true
}

// pausePhase is the error of a pause on a run that is not running: the route and the step that writes both ask it.
func pausePhase(run Run) error {
	if run.Phase != PhaseRunning {
		return errPauseNotRunning
	}
	return nil
}

// runPause holds the reminders of one step of a running run for a while (docs/decisions.md, D53). Only the bot that is the step's
// actor may call it; a person's step, a mirror run and a run that is not running are refused. The run's state, its clocks and its
// lock are untouched: the line in the journal silences the chain.
func (p *Plugin) runPause(w http.ResponseWriter, r *http.Request) {
	uid, id := userID(r), r.PathValue("run")
	if !validRunID(id) {
		fail(w, http.StatusBadRequest, "bad run id")
		return
	}
	var req pauseRequest
	if !strictBody(w, r, &req) {
		fail(w, http.StatusBadRequest, "pausing the reminders names only the step, the reason and for")
		return
	}
	if req.Step == "" {
		fail(w, http.StatusBadRequest, "a pause names its step")
		return
	}
	why, ok := cleanWhy(req.Why)
	if !ok {
		fail(w, http.StatusBadRequest, fmt.Sprintf("the reason is a line of 1 to %d characters", maxCancelWhy))
		return
	}
	secs, ok := pauseSecs(req.For)
	if !ok {
		fail(w, http.StatusBadRequest, "for is a duration from 1m to 4h, like 30m or 2h")
		return
	}
	if p.API == nil || !p.knownAccount(uid) {
		fail(w, http.StatusForbidden, "unknown account")
		return
	}
	if p.botOwner(uid) == "" {
		fail(w, http.StatusForbidden, "pausing reminders comes only from a bot, through aimost api")
		return
	}
	run, err := p.store.Run(id)
	if err != nil {
		storeErr(w, err)
		return
	}
	if run.Authority != AuthorityPlugin {
		fail(w, http.StatusConflict, "this run is the mirror's: the tool on the machine that made it keeps its clocks; the plugin only mirrors it")
		return
	}
	if pausePhase(run) != nil {
		fail(w, http.StatusConflict, "the run is not running: "+run.Phase)
		return
	}
	steps, _, err := p.runPlan(run)
	if err != nil {
		planErr(w, err)
		return
	}
	var step Step
	for _, s := range steps {
		if StepNum(s) == req.Step {
			step = s
		}
	}
	if step == nil {
		fail(w, http.StatusNotFound, "no step "+req.Step+" in playbook "+run.Playbook)
		return
	}
	owner, _ := p.store.Owner(run.Playbook)
	actor, whyRef := p.actorOf(uid, owner, step, "pause")
	if whyRef != nil {
		whyRef.write(w)
		return
	}
	num := StepNum(step)
	if actor.person {
		refuseMark(http.StatusForbidden, "not-actor", num, "step %s is a person's: the reminders of her step are not paused by a tool", num).write(w)
		return
	}
	now := p.now().Unix()
	until := now + secs
	phase := run.Phase
	_, _, err = p.store.Transit(run.ID, run.Lock, now, func(ctx TransitCtx) (Transition, error) {
		if pausePhase(ctx.Run) != nil {
			phase = ctx.Run.Phase
			return Transition{}, errPauseNotRunning
		}
		if ctx.Run.Version != run.Version || num != req.Step { // the run moved under the pause: the step checked is not its own
			phase = ctx.Run.Phase
			return Transition{}, errPauseNotRunning
		}
		ev := stamp(p.now(), "nudges-paused", actor.by, strconv.FormatInt(until, 10), why, "", uid)
		ev.Step, ev.SHA = num, ctx.Run.Digest
		return Transition{Events: []RunEvent{ev}}, nil
	})
	if errors.Is(err, errPauseNotRunning) {
		fail(w, http.StatusConflict, "the run is not running: "+phase)
		return
	}
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"run": id, "step": num, "paused_until": until, "for": req.For, "by": actor.by, "why": why})
}
