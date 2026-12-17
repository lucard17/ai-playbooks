package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/mattermost/mattermost/server/public/model"
)

// The request for a run (design.md, Decisions 18 to 21 and 30): `POST /api/v1/playbooks/{name}/runs` makes a run in `requested`, pinned to
// the version in force, from a person's Start (an approver) or from a role's autorun (the bot of a role listed in the concept's `by:`).
// It never starts a run by itself: with `Go: approvers` a go card does, in the run's thread.

type runRequest struct {
	Values  map[string]string `json:"values"`
	Trigger string            `json:"trigger"` // a label: `button` or `autorun`; the plugin decides which it is and refuses a label that disagrees
}

// mayRequest is the table "Who may do what" for a request: an approver who is a person (the Start button), the bot of a role the concept
// lists in `by:` (autorun). Every other account is refused with 403 and the reason.
func (p *Plugin) mayRequest(uid, owner string, vi *verInfo, name string) (trigger, login string, why *refusal) {
	u, appErr := p.API.GetUser(uid)
	if appErr != nil || u == nil {
		return "", "", refuse(http.StatusForbidden, "unknown account")
	}
	if bot, _ := p.botUserID(); bot != "" && uid == bot {
		return "", "", refuse(http.StatusForbidden, "the plugin's own bot asks for no run here (a request by an event is a later slice)")
	}
	if p.botOwner(uid) == "" && !u.IsBot {
		if !p.approvers(vi.v, owner)[strings.ToLower(u.Username)] {
			return "", "", refuse(http.StatusForbidden, "%s is not among the approvers of %s: only an approver may press Start", u.Username, name)
		}
		return "button", u.Username, nil
	}
	if vi.block == nil || !p.authorityBookOf(owner).names(vi.block.By, uid) {
		return "", "", refuse(http.StatusForbidden, "%s is a bot that no autorun block of %s lists in `by:` as a bot of the playbook's owner (a role is the owner's bot of that role): only such a bot may ask for a run on its own", u.Username, name)
	}
	if !p.mayPublish(uid, owner) {
		return "", "", refuse(http.StatusForbidden, "%s is a bot whose owner may not publish %s: only a bot of the playbook's owner may ask for a run on its own", u.Username, name)
	}
	return "autorun", u.Username, nil
}

func newRunID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "run-" + hex.EncodeToString(b)
}

// runChannel is the channel the threads of runs live in (the plugin setting RunChannel, `<team>/<channel>`).
func (p *Plugin) runChannel() (*model.Channel, *refusal) {
	spec := strings.TrimSpace(p.settings().RunChannel)
	team, name, ok := strings.Cut(spec, "/")
	if !ok || team == "" || name == "" {
		return nil, refuse(http.StatusConflict, "the plugin has no channel for the threads of runs (the plugin setting RunChannel, as <team>/<channel>): no run can be asked for yet")
	}
	ch, appErr := p.API.GetChannelByNameForTeamName(strings.TrimSpace(team), strings.TrimSpace(name), false)
	if appErr != nil || ch == nil {
		return nil, refuse(http.StatusConflict, "the channel %q of the plugin setting RunChannel is not found", spec)
	}
	return ch, nil
}

func valuesLine(values map[string]string) string {
	if len(values) == 0 {
		return "none"
	}
	var out []string
	for _, k := range sortedKeys(values) {
		v := values[k]
		if IsSecret(k) {
			v = "(secret)"
		}
		out = append(out, k+"="+v)
	}
	return strings.Join(out, ", ")
}

func (p *Plugin) requestRun(w http.ResponseWriter, r *http.Request) {
	uid, name := userID(r), r.PathValue("name")
	if p.API == nil || !p.knownAccount(uid) {
		fail(w, http.StatusForbidden, "unknown account")
		return
	}
	if !nameRe.MatchString(name) {
		fail(w, http.StatusBadRequest, "bad playbook name")
		return
	}
	var req runRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxMarkBody)).Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, "bad body")
		return
	}
	run, answer, why := p.makeRequest(uid, name, req)
	if why != nil {
		fail(w, why.code, why.msg)
		return
	}
	answer["run"], answer["page"] = run.ID, runPage(run.ID)
	writeJSON(w, http.StatusCreated, answer)
}

// makeRequest is every check of a request, in the order of design.md, then the run and what follows from it.
func (p *Plugin) makeRequest(uid, name string, req runRequest) (Run, map[string]any, *refusal) {
	vs, err := p.store.Versions(name)
	if err != nil {
		return Run{}, nil, refuse(http.StatusInternalServerError, "storage error")
	}
	if len(vs) == 0 {
		return Run{}, nil, refuse(http.StatusNotFound, "not found")
	}
	owner, err := p.store.Owner(name)
	if err != nil {
		return Run{}, nil, refuse(http.StatusNotFound, "not found")
	}
	if meta, err := p.store.PlaybookMeta(name); err == nil && meta.GoneAt != 0 {
		return Run{}, nil, refuse(http.StatusConflict, "%s is gone from the repository: it takes no new runs (its runs under way go on)", name)
	}
	if meta, err := p.store.PlaybookMeta(name); err == nil && meta.ArchivedAt != 0 {
		return Run{}, nil, refuse(http.StatusConflict, "%s is archived: it takes no new runs, and its standing agreement is paused (its runs under way go on); bring it back with `aipb playbook archive %s off`", name, name)
	}
	latest := vs[len(vs)-1]
	vi, err := p.verInfo(latest)
	if err != nil {
		return Run{}, nil, refuse(http.StatusInternalServerError, "storage error")
	}
	trigger, login, why := p.mayRequest(uid, owner, vi, name)
	if why != nil {
		return Run{}, nil, why
	}
	if req.Trigger != "" && req.Trigger != trigger {
		return Run{}, nil, refuse(http.StatusBadRequest, "the request says %q, but the plugin takes it as %q", req.Trigger, trigger)
	}
	plan, _, bad := vi.valuesPlan(name, trigger, req.Values)
	if bad != "" {
		return Run{}, nil, refusal409("%s", bad)
	}
	if bad = planProblems(plan); bad != "" {
		return Run{}, nil, refusal409("%s", bad)
	}
	now := p.now()
	ags, err := p.store.Agreements(name)
	if err != nil {
		return Run{}, nil, refuse(http.StatusInternalServerError, "storage error")
	}
	st, err := p.store.Standings(name)
	if err != nil {
		return Run{}, nil, refuse(http.StatusInternalServerError, "storage error")
	}
	current := vi.current(latest.N, ags, st)
	if !current && trigger == "autorun" && vi.hasBlock {
		return Run{}, nil, refusal409("no current standing agreement for %s: the person gives it on a card (`aipb playbook autorun-ask %s` orders it; its command block is %s)", name, name, standingLine(name, "on", vi.conceptDigest))
	}
	if plan.GoOf() == "approvers" && current {
		if to, bad := p.goAddressees(latest, owner); bad != nil || len(to) == 0 {
			return Run{}, nil, refusal409("nobody may press the go card of %s: its approvers are not among the confirmers of this server", name)
		}
	}
	ch, bad2 := p.runChannel()
	if bad2 != nil {
		return Run{}, nil, bad2
	}
	bot, err := p.botUserID()
	if err != nil {
		return Run{}, nil, refuse(http.StatusServiceUnavailable, "%s", err.Error())
	}
	run := Run{ID: newRunID(), Playbook: name, Version: latest.N, StartedAt: now.Unix(), StartedBy: uid, Phase: PhaseRequested, Trigger: trigger,
		RequestedBy: login, Digest: vi.digest, Lock: plan.Lock, Channel: ch.Id}
	if vi.block != nil {
		run.Values = req.Values
		if run.Values == nil {
			run.Values = map[string]string{}
		}
	}
	root, appErr := p.API.CreatePost(&model.Post{UserId: bot, ChannelId: ch.Id, Message: p.withRun(run, fmt.Sprintf(
		"▶ Run %s of %s, version %d — asked for by @%s (%s). Values: %s.", run.ID, name, latest.N, login, trigger, valuesLine(run.Values)))})
	if appErr != nil || root == nil {
		return Run{}, nil, refuse(http.StatusServiceUnavailable, "the chat server did not take the thread of the run")
	}
	run.Thread = root.Id
	first := stamp("run-requested", login, trigger, "", "", uid)
	first.SHA, first.What = vi.digest, "values "+valuesHash(run.Values)
	var limit RequestLimit
	if vi.block != nil && trigger == "autorun" {
		limit = RequestLimit{Max: vi.block.Limit, Since: now.Unix() - int64(vi.block.LimitSecs)}
	}
	var over LimitError
	switch err := p.store.CreateRequest(run, first, limit); {
	case err == nil:
	case errors.As(err, &over):
		_ = p.API.DeletePost(root.Id)
		return Run{}, nil, refusal409("limit %s reached (%d asked for in the window)", vi.block.LimitLabel, over.N)
	case errors.Is(err, ErrTooManyRuns):
		_ = p.API.DeletePost(root.Id)
		return Run{}, nil, refuse(http.StatusTooManyRequests, "%s", err.Error())
	default:
		_ = p.API.DeletePost(root.Id)
		return Run{}, nil, refuse(http.StatusInternalServerError, "storage error")
	}
	p.promote(run.Lock) // a lock that was freed with nobody to tell is looked at whenever another run asks
	out := map[string]any{"state": PhaseRequested, "go": plan.GoOf(), "lock": plan.Lock}
	switch {
	case !current:
		p.waitsForAgreement(run)
		out["waiting"], out["waits_for"] = "agreement", vi.waitsFor(name)
		out["message"] = "waiting for agreement; the approvers are told which part to agree first"
	case plan.GoOf() == "none":
		p.openGo(run.ID)
		got, _ := p.store.Run(run.ID)
		out["state"], out["waiting"] = got.Phase, ""
		out["message"] = "no go is asked for (Go: none): " + got.Phase
	default:
		p.openGo(run.ID)
		got, _ := p.store.Run(run.ID)
		out["waiting"] = "go"
		out["message"] = "waiting for go; the first actor is told at go"
		if got.GoCard == "" {
			out["message"] = "waiting for go; the go card could not be drawn yet"
		}
	}
	return run, out, nil
}
