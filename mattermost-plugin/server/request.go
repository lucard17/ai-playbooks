package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/mattermost/mattermost/server/public/model"
)

// The request for a run (design.md, Decisions 18 to 21, 30 and 48): `POST /api/v1/playbooks/{name}/runs` makes a run in `requested`, pinned to
// the version in force, from a person's Start (an approver) or from a role's autorun (the bot of a role listed in the concept's `by:`).
// It never starts a run by itself: with `Go: approvers` a go card does, in the thread its starter named.

// postIDRe is the shape of a post id the plugin takes as the thread of a run: letters, digits, `-` and `_`, at most 64 characters.
var postIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

type runRequest struct {
	Values  map[string]string `json:"values"`
	Trigger string            `json:"trigger"` // a label: `button` or `autorun`; the plugin decides which it is and refuses a label that disagrees
	Thread  string            `json:"thread"`  // the id of the post the thread of the run starts at (or a reply in it); the starter names it
	On      *int              `json:"on"`      // the number of the start: condition the run is asked on (1..); nil — none given
	Since   *int64            `json:"since"`   // seconds the condition has held; nil — none given
	Seen    *int64            `json:"seen"`    // seconds ago the condition was seen; nil — none given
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

// runChannel is the channel of the plugin's cards that belong to no run (the agreement card of a version read from git, a request to
// archive a playbook), the plugin setting RunChannel, `<team>/<channel>`. A run's thread is named by its starter and carries its channel.
func (p *Plugin) runChannel() (*model.Channel, *refusal) {
	spec := strings.TrimSpace(p.settings().RunChannel)
	team, name, ok := strings.Cut(spec, "/")
	if !ok || team == "" || name == "" {
		return nil, refuse(http.StatusConflict, "the plugin has no channel for the cards that belong to no run (the plugin setting RunChannel, as <team>/<channel>)")
	}
	ch, appErr := p.API.GetChannelByNameForTeamName(strings.TrimSpace(team), strings.TrimSpace(name), false)
	if appErr != nil || ch == nil {
		return nil, refuse(http.StatusConflict, "the channel %q of the plugin setting RunChannel is not found", spec)
	}
	return ch, nil
}

// runThread is the thread a run is asked into, named by its starter: the post must be in the chat, a reply post names its root, the root
// must be in the same channel, and the plugin's bot must be a member of that channel to post there.
func (p *Plugin) runThread(thread string) (root, channel, bot string, why *refusal) {
	post, appErr := p.API.GetPost(thread)
	if appErr != nil || post == nil {
		return "", "", "", refuse(http.StatusNotFound, "no post %q in the chat: pass the id of the post the thread starts at", thread)
	}
	if post.ChannelId == "" {
		return "", "", "", refuse(http.StatusConflict, "the post %q of the thread has no channel", thread)
	}
	root = post.Id
	if post.RootId != "" {
		rp, rErr := p.API.GetPost(post.RootId)
		if rErr != nil || rp == nil {
			return "", "", "", refuse(http.StatusConflict, "the root of the thread post %q is not found", thread)
		}
		if rp.ChannelId != post.ChannelId {
			return "", "", "", refuse(http.StatusConflict, "the post %q is not in the same channel as its thread root", thread)
		}
		root = rp.Id
	}
	ch, appErr := p.API.GetChannel(post.ChannelId)
	if appErr != nil || ch == nil {
		return "", "", "", refuse(http.StatusConflict, "the channel of the thread post %q is not found", thread)
	}
	bot, err := p.botUserID()
	if err != nil {
		return "", "", "", refuse(http.StatusServiceUnavailable, "%s", err.Error())
	}
	member, appErr := p.API.GetChannelMember(ch.Id, bot)
	if appErr != nil || member == nil {
		return "", "", "", refuse(http.StatusConflict, "the plugin's bot is not a member of the channel of the thread post %q: add the bot to that channel and ask again", thread)
	}
	return root, ch.Id, bot, nil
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

// effectiveGo is the go a run asks for: the plan's `Go:` header, or `none` for a run a role asks under the standing agreement when
// the concept's `autorun:` block says `go: none`. A person's Start still gets the go card of the header.
// needsGoCard says a go card is forced whatever `Go:` says (D80): a person's Start that brought values, or a start of a template, whose
// run is made of values somebody gave. A Start of an ordinary playbook, or of a concept with its own values asked for as agreed, is not.
func needsGoCard(trigger string, values map[string]string, vi *verInfo) bool {
	return trigger == "button" && (len(values) > 0 || vi != nil && vi.template)
}

func effectiveGo(trigger string, plan *Plan, vi *verInfo, values map[string]string) string {
	if needsGoCard(trigger, values, vi) {
		return "approvers" // the values of a person's Start are named on a card and an approver presses it, whatever `Go:` says (D80)
	}
	if trigger == "autorun" && vi != nil && vi.block != nil && vi.block.Go == "none" {
		return "none"
	}
	return plan.GoOf()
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
	thread := strings.TrimSpace(req.Thread)
	if thread == "" {
		fail(w, http.StatusBadRequest, "a run needs a thread: pass the id of the post the thread starts at")
		return
	}
	if !postIDRe.MatchString(thread) {
		fail(w, http.StatusBadRequest, "the thread is not a post id: pass the id of the post the thread starts at or the link to it")
		return
	}
	req.Thread = thread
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
	if msg, perr := p.variantPersonProblem(plan, owner); perr != nil {
		return Run{}, nil, refuse(perr.code, "%s", perr.msg)
	} else if msg != "" {
		return Run{}, nil, refusal409("%s", msg)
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
	gs, err := p.grantsOf(login)
	if err != nil {
		return Run{}, nil, refuse(http.StatusInternalServerError, "storage error")
	}
	current := vi.current(latest.N, ags, st, now.Unix())
	var grant *Grant
	if trigger == "autorun" && vi.hasBlock && vi.block != nil {
		grant = grantCurrent(gs, login, name, vi.conceptDigest, now.Unix())
	}
	covered := current || grant != nil
	if !covered && trigger == "autorun" && vi.hasBlock {
		return Run{}, nil, refusal409("no current standing agreement for %s: the person gives it on a card (`aipb playbook autorun-ask %s` orders it; its command block is %s) — or a grant for a set of playbooks (`aipb playbook grant-ask --role %s ...`)", name, name, standingLine(name, "on", vi.conceptDigest), login)
	}
	if vi.hasStart && !vi.hasBlock {
		return Run{}, nil, refusal409("start: needs an autorun: block — a run starts on its own only under a standing agreement")
	}
	if vi.hasStart && vi.start == nil {
		return Run{}, nil, refusal409("%s", "the concept's start: block cannot be read here: "+strings.Join(vi.startErrs, "; "))
	}
	hasStartReq := req.On != nil || req.Since != nil || req.Seen != nil
	if trigger == "button" && hasStartReq {
		return Run{}, nil, refuse(http.StatusBadRequest, "a person's Start names no start condition (the start: block is for a run a role starts on its own)")
	}
	if trigger == "autorun" && vi.start == nil && hasStartReq {
		return Run{}, nil, refuse(http.StatusBadRequest, "this playbook has no start: block: a request names no start condition")
	}
	if trigger == "autorun" && vi.start != nil {
		if req.On == nil {
			return Run{}, nil, refuse(http.StatusBadRequest, "this playbook starts on its own only on a start: condition — name it with --on <n> (1..%d)", len(vi.start.On))
		}
		if *req.On < 1 || *req.On > len(vi.start.On) {
			return Run{}, nil, refuse(http.StatusBadRequest, "start condition %d is not in the concept's start: block (1..%d)", *req.On, len(vi.start.On))
		}
		if req.Since == nil {
			return Run{}, nil, refuse(http.StatusBadRequest, "the observation says how long the condition has held: --since <duration>, like 6m")
		}
		if req.Seen == nil {
			return Run{}, nil, refuse(http.StatusBadRequest, "the observation says how long ago the condition was seen: --seen <duration>, like 1m")
		}
		if *req.Since < 0 {
			return Run{}, nil, refuse(http.StatusBadRequest, "--since must not be negative")
		}
		if *req.Seen < 0 {
			return Run{}, nil, refuse(http.StatusBadRequest, "--seen must not be negative")
		}
		if *req.Since < vi.start.ForSecs {
			return Run{}, nil, refusal409("condition %d has held %s: for is %s — a run starts on it only when it has held that long", *req.On, durText(*req.Since), vi.start.ForLabel)
		}
		if *req.Seen > vi.start.WithinSecs {
			return Run{}, nil, refusal409("the condition was observed %s ago: within is %s — check it again", durText(*req.Seen), vi.start.WithinLabel)
		}
	}
	effGo := effectiveGo(trigger, plan, vi, req.Values)
	if effGo == "approvers" && covered {
		if to, bad := p.goAddressees(latest, owner); bad != nil || len(to) == 0 {
			return Run{}, nil, refusal409("nobody may press the go card of %s: its approvers are not among the confirmers of this server", name)
		}
	}
	threadRoot, channel, bot, bad2 := p.runThread(req.Thread)
	if bad2 != nil {
		return Run{}, nil, bad2
	}
	var standingID, grantID int64
	if trigger == "autorun" && vi.hasBlock {
		if cur := standingCurrent(st, vi.conceptDigest, now.Unix()); cur != nil {
			standingID = cur.ID
		} else if grant != nil {
			grantID = grant.ID
		}
	}
	run := Run{ID: newRunID(), Playbook: name, Version: latest.N, StartedAt: now.Unix(), StartedBy: uid, Phase: PhaseRequested, Trigger: trigger,
		RequestedBy: login, Digest: vi.digest, Lock: plan.Lock, Thread: threadRoot, Channel: channel, StandingID: standingID, GrantID: grantID}
	if trigger == "autorun" && vi.start != nil {
		run.On = *req.On
	}
	if vi.block != nil || trigger == "button" && vi.concept != "" && (vi.template || len(req.Values) > 0) {
		run.Values = req.Values
		if run.Values == nil {
			run.Values = map[string]string{}
		}
	}
	asker := p.actorBookOf(owner).loginMention(login)
	line, appErr := p.API.CreatePost(&model.Post{UserId: bot, ChannelId: channel, RootId: threadRoot, Message: p.withRun(run,
		p.tr("run.requested_post", run.ID, name, latest.N, asker, trigger, valuesLine(run.Values)))})
	if appErr != nil || line == nil {
		return Run{}, nil, refuse(http.StatusServiceUnavailable, "the chat server did not take the post of the run in the thread")
	}
	first := stamp(p.now(), "run-requested", login, trigger, "", "", uid)
	first.SHA, first.What = vi.digest, "values "+valuesHash(run.Values)
	if trigger == "autorun" && vi.start != nil {
		first.Why = fmt.Sprintf("start condition %d: %s (held %s, seen %s ago)", *req.On, vi.start.On[*req.On-1], durText(*req.Since), durText(*req.Seen))
	}
	var limit RequestLimit
	if vi.block != nil && trigger == "autorun" {
		limit = RequestLimit{Max: vi.block.Limit, Since: now.Unix() - int64(vi.block.LimitSecs)}
	}
	if vi.start != nil && trigger == "autorun" {
		limit.Repeat = vi.start.RepeatSecs
	}
	var over LimitError
	var rep RepeatError
	switch err := p.store.CreateRequest(run, first, limit); {
	case err == nil:
	case errors.As(err, &over):
		_ = p.API.DeletePost(line.Id)
		return Run{}, nil, refusal409("limit %s reached (%d took place in the window)", vi.block.LimitLabel, over.N)
	case errors.As(err, &rep):
		_ = p.API.DeletePost(line.Id)
		return Run{}, nil, refusal409("a run of %s started on its own %s ago (%s): repeat is %s — the playbook starts no other run on its own until then", name, durText(now.Unix()-rep.At), rep.Run, vi.start.RepeatLabel)
	case errors.Is(err, ErrTooManyRuns):
		_ = p.API.DeletePost(line.Id)
		return Run{}, nil, refuse(http.StatusTooManyRequests, "%s", err.Error())
	default:
		_ = p.API.DeletePost(line.Id)
		return Run{}, nil, refuse(http.StatusInternalServerError, "storage error")
	}
	p.promote(run.Lock) // a lock that was freed with nobody to tell is looked at whenever another run asks
	out := map[string]any{"state": PhaseRequested, "go": effGo, "lock": plan.Lock}
	switch {
	case !covered:
		p.waitsForAgreement(run)
		out["waiting"], out["waits_for"] = "agreement", vi.waitsFor(name)
		out["message"] = "waiting for agreement; the approvers are told which part to agree first"
	case effGo == "none":
		p.openGo(run.ID)
		got, _ := p.store.Run(run.ID)
		out["state"], out["waiting"] = got.Phase, ""
		if trigger == "autorun" && vi.block != nil && vi.block.Go == "none" {
			out["message"] = "no go is asked for (autorun go: none): " + got.Phase
		} else {
			out["message"] = "no go is asked for (Go: none): " + got.Phase
		}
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
