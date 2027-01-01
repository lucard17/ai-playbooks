package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// The routes of runs (design.md, Decision 14). A write is allowed to exactly who may publish the playbook's name; a read, to any
// logged-in account like the other read routes. Nothing here decides anything for a `mirror` run: the mirror only records and shows (a `plugin` run takes its marks on the marks route, authority.go).

type runEventsRequest struct {
	Version int        `json:"version"`
	Events  []RunEvent `json:"events"`
}

func runPage(id string) string { return "/plug/" + pluginID + "/run/" + id }

// runEvents takes a batch of a run's events. It answers 200 with the next seq the run expects; a batch that starts after that
// is 409 with reason "gap" and the next seq, so the client sends from there; a seq already stored with other content is 409
// with reason "conflict".
func (p *Plugin) runEvents(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	if p.API == nil || !p.knownAccount(uid) {
		fail(w, http.StatusForbidden, "unknown account")
		return
	}
	name, id := r.PathValue("name"), r.PathValue("run")
	if !nameRe.MatchString(name) {
		fail(w, http.StatusBadRequest, "bad playbook name")
		return
	}
	if !validRunID(id) {
		fail(w, http.StatusBadRequest, "bad run id")
		return
	}
	owner, err := p.store.Owner(name)
	if err != nil {
		storeErr(w, err)
		return
	}
	if !p.mayPublish(uid, owner) {
		fail(w, http.StatusForbidden, notYours(name))
		return
	}
	var req runEventsRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRunBody)).Decode(&req); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) { // the client may send fewer lines at a time
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": "the body is too big: send fewer events at a time", "reason": "too-big"})
			return
		}
		fail(w, http.StatusBadRequest, "bad body")
		return
	}
	if len(req.Events) == 0 || len(req.Events) > maxBatch {
		fail(w, http.StatusBadRequest, "a batch holds 1 to 500 events")
		return
	}
	for i, e := range req.Events {
		// what the server knows of a line is the server's: a mirrored line is of the tool, on time, with no press record
		req.Events[i].Origin, req.Events[i].ClientAt, req.Events[i].Late, req.Events[i].Record = OriginMirror, 0, false, ""
		if why := badEvent(e); why != "" {
			fail(w, http.StatusBadRequest, "event "+strconv.Itoa(e.Seq)+": "+why)
			return
		}
		if i > 0 && e.Seq != req.Events[i-1].Seq+1 {
			fail(w, http.StatusBadRequest, "the seq of a batch must be consecutive")
			return
		}
	}
	vs, err := p.store.Versions(name)
	if err != nil {
		storeErr(w, err)
		return
	}
	if req.Version < 1 || req.Version > len(vs) {
		fail(w, http.StatusBadRequest, "the version is not a published version of "+name)
		return
	}
	next, err := p.store.AddRunEvents(name, id, req.Version, uid, p.now().Unix(), req.Events)
	var gap RunGap
	var conflict RunConflict
	switch {
	case errors.As(err, &gap):
		writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "reason": "gap", "next": gap.Next})
	case errors.As(err, &conflict):
		writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "reason": "conflict", "seq": conflict.Seq, "next": conflict.Next})
	case errors.Is(err, ErrRunOther):
		writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "reason": "other-playbook"})
	case errors.Is(err, ErrRunPlugin):
		writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "reason": "plugin"})
	case errors.Is(err, ErrRunFull): // the client goes on in a new run
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": err.Error(), "reason": "full", "next": next})
	case errors.Is(err, ErrTooManyRuns):
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": err.Error(), "reason": "too-many-runs"})
	case err != nil:
		storeErr(w, err)
	default:
		// the answer names the run's authority: a client that sees it knows this plugin can adopt a mirror run
		writeJSON(w, http.StatusOK, map[string]any{"run": id, "next": next, "page": runPage(id), "authority": AuthorityMirror})
	}
}

// runReader derives runs, reading each playbook version, its plan and its agreement once per request.
type runReader struct {
	p      *Plugin
	plans  map[string]*readPlan
	agrees map[string][]Agreement
	stands map[string][]Standing
	grants map[string][]Grant
	// failed says a read of a plan, an agreement or a standing did not work: what was derived from it is not to be kept
	failed bool
}

type readPlan struct {
	steps   []Step
	curator string
	digest  string
	mode    string
	// byStanding: the version is a concept with an `autorun:` block, whose agreement is the standing agreement, not an agreement of the version
	byStanding    bool
	conceptDigest string
	// the party rule (gateway.go) reads what an `autorun:` block's by: lists, and whether the reads it needed failed
	blockBy    []string
	blockBad   bool // the concept has an autorun: block that cannot be read
	planErr    bool // the version could not be read (not "not found")
	verInfoErr bool // the version's content (digest, concept blob) could not be read
}

func (p *Plugin) newRunReader() *runReader {
	return &runReader{p: p, plans: map[string]*readPlan{}, agrees: map[string][]Agreement{}, stands: map[string][]Standing{}, grants: map[string][]Grant{}}
}

func (rr *runReader) plan(name string, n int) *readPlan {
	key := name + "@" + strconv.Itoa(n)
	if rp, ok := rr.plans[key]; ok {
		return rp
	}
	rp := &readPlan{}
	v, err := rr.p.store.Version(name, n)
	if err != nil && !errors.Is(err, ErrNotFound) {
		rr.failed = true
		rp.planErr = true
	}
	if err == nil {
		ck := versionKey(v)
		if c, ok := rr.p.plans().get(ck); ok {
			*rp = c
		} else if vi, verr := rr.p.verInfo(v); verr == nil { // verInfo reads the digest and parses the plan once for all that is read of a version
			if vi.plan != nil {
				rp.steps, rp.curator = vi.plan.Steps, vi.plan.Curator
				rp.mode = planMode(vi.plan)
			}
			rp.digest = vi.digest
			if vi.hasBlock {
				rp.byStanding, rp.conceptDigest = true, vi.conceptDigest
				if vi.block != nil {
					rp.blockBy = vi.block.By
				} else {
					rp.blockBad = true
				}
			}
			rr.p.plans().put(ck, *rp)
		} else { // a copy that cannot be read: what can be read is read, and nothing is kept
			if plan, _ := ParsePlan(v.Text); plan != nil {
				rp.steps, rp.curator = plan.Steps, plan.Curator
				rp.mode = planMode(plan)
			}
			rp.digest, _ = rr.p.VersionDigest(v)
			rp.verInfoErr = true
		}
	}
	rr.plans[key] = rp
	return rp
}

// agreed is the digest the server holds an agreement of for the version, ended or not ("" when it never had one).
func (rr *runReader) agreed(name string, n int) string {
	ags, ok := rr.agrees[name]
	if !ok {
		var err error
		if ags, err = rr.p.store.Agreements(name); err != nil {
			rr.failed = true
		} else {
			rr.agrees[name] = ags
		}
	}
	digest := rr.plan(name, n).digest
	found := ""
	for _, a := range ags {
		if digest != "" && a.Digest == digest {
			if a.EndedAt == 0 {
				return a.Digest
			}
			if found == "" {
				found = a.Digest
			}
		}
	}
	if found != "" {
		return found
	}
	for _, a := range ags {
		if a.Version == n {
			return a.Digest
		}
	}
	return ""
}

// grantsOfRole reads the grants of a role once per request (the authority of an autorun run under a grant, D64).
func (rr *runReader) grantsOfRole(role string) []Grant {
	if gs, ok := rr.grants[role]; ok {
		return gs
	}
	gs, err := rr.p.grantsOf(role)
	if err != nil {
		rr.failed = true
	} else {
		rr.grants[role] = gs
	}
	return gs
}

// agreedFor is the digest a run is read against: the server's agreement of its version, or for a run asked for under a standing
// agreement or a grant the version's digest while that agreement or grant stands.
func (rr *runReader) agreedFor(run Run) string {
	rp := rr.plan(run.Playbook, run.Version)
	if run.Authority == AuthorityPlugin && run.Reagreed != "" && run.Reagreed == rp.digest {
		return rp.digest
	}
	agreed := rr.agreed(run.Playbook, run.Version)
	if rp.byStanding && run.Authority == AuthorityPlugin {
		// the run was asked for under a standing agreement or a grant: its marks are of the content it was asked for while that authority
		// stands; once it is gone the page reads the run as changed after its agreement (a digest that is not the content's)
		agreed = "standing-withdrawn"
		st, ok := rr.stands[run.Playbook]
		if !ok {
			var err error
			if st, err = rr.p.store.Standings(run.Playbook); err != nil {
				rr.failed = true
			} else {
				rr.stands[run.Playbook] = st
			}
		}
		if standingCurrent(st, rp.conceptDigest, rr.p.now().Unix()) != nil {
			agreed = rp.digest
		} else if run.Trigger == "autorun" && grantCurrent(rr.grantsOfRole(run.RequestedBy), run.RequestedBy, run.Playbook, rp.conceptDigest, rr.p.now().Unix()) != nil {
			agreed = rp.digest
		}
	}
	return agreed
}

func (rr *runReader) detail(run Run, evs []RunEvent) RunDetail {
	rp := rr.plan(run.Playbook, run.Version)
	agreed := rr.agreedFor(run)
	steps := rp.steps
	var frame map[string]any
	if run.Values != nil || rp.mode == "draft" { // a run asked for with values reads the plan its values make; a draft run reads its revisions
		planObj, _, err := rr.p.runPlanOf(run)
		switch {
		case err == nil:
			steps = planObj.Steps
			if planObj.Mode == "draft" && planObj.Frame != nil {
				frame = planObj.Frame.Canon()
			}
		case !errors.Is(err, errUnreadablePlan): // the store failed: the steps are the plan's without the values, and no fold made of them is kept
			rr.failed = true
		}
	} else if rp.mode == "draft" {
		frame = nil
	}
	d := deriveWith(run, steps, evs, rp.digest, agreed, rr.p.reagreeDropped(run), rp.mode)
	d.Frame = frame
	d.Values = maskSecrets(run.Values) // the page of a run is read by every account: the value of a secret is not shown
	hide := secretHider(run.Values)
	d.CurrentWhat = hide(d.CurrentWhat)
	d.CurrentSay = hide(d.CurrentSay)
	d.CurrentVariant = hide(d.CurrentVariant)
	d.CurrentChoice = hide(d.CurrentChoice)
	for i := range d.Steps {
		d.Steps[i].What, d.Steps[i].Why, d.Steps[i].Require = hide(d.Steps[i].What), hide(d.Steps[i].Why), hide(d.Steps[i].Require)
		d.Steps[i].Variant = hide(d.Steps[i].Variant)
		d.Steps[i].Choice = hide(d.Steps[i].Choice)
		for j := range d.Steps[i].Variants {
			d.Steps[i].Variants[j] = hide(d.Steps[i].Variants[j])
		}
	}
	byNum := make(map[string]*StepState, len(d.Steps))
	for i := range d.Steps {
		byNum[d.Steps[i].Num] = &d.Steps[i]
	}
	for _, s := range steps {
		st, ok := byNum[StepNum(s)]
		if !ok {
			continue
		}
		if say := asString(s["say"]); say != "" {
			st.Say = hide(say)
		}
		if asString(s["confirm"]) == "yes" {
			st.Confirm = "yes"
			st.Do = hide(asString(s["do"]))
			st.Ensure = hide(asString(s["done"]))
			if m, ok := s["if_not"].(map[string]any); ok {
				st.Else = map[string]any{"kind": hide(asString(m["kind"])), "n": m["n"], "text": hide(asString(m["text"])),
					"run": hide(asString(m["run"]))}
			}
		}
		if g := asString(s["group"]); g != "" {
			st.Group = hide(g)
		}
	}
	return d
}

const maxRunList = 100

// runFinished says whether a run has ended its life: nothing more will be asked of anyone.
func runFinished(state string) bool {
	switch state {
	case "done", "stopped", "failed", PhaseDeclined, PhaseLapsed, PhaseCancelled:
		return true
	}
	return false
}

// runPaging is what a list asks for beyond the plain list: a page, a status, a playbook, who started it, who is awaited, a period and a sort.
type runPaging struct {
	on             bool
	limit, offset  int
	status, filter string
	startedBy      string // an account's login or id, as asked
	awaited        string
	since, until   int64 // the time a run began, in seconds; 0 is open
	sort, order    string
	counts         bool  // ?counts=1: the answer says how many runs each status holds under the same other filters
	staleAfter     int64 // seconds without a line after which a run that is not over is stale (D75); set from the plugin setting, never from the query: 0 — none is
}

// maxRunPage is the most runs one page may hold.
const maxRunPage = 100

var (
	runSorts  = []string{"start", "activity", "status", "duration", "playbook"}
	whoRe     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@-]{0,63}$`)
	runStates = []string{"active", "finished", "waiting", "stale", "all"}
)

// general says the list needs the fold of each run (a state, a waiting one, a sort by state or time); a plain page is cut on the run rows alone.
func (pg runPaging) general() bool {
	return pg.status != "all" || pg.startedBy != "" || pg.awaited != "" || pg.since > 0 || pg.until > 0 || pg.sort != "" || pg.order != "" || pg.counts
}

// pagingOf reads ?limit, ?offset, ?status (all, active, waiting or finished), ?playbook, ?started_by, ?awaited, ?since, ?until, ?sort and ?order;
// a call with none of them is the plain list. A value that is not one of the allowed is an answer of 400: nothing here is put into a query as text.
func pagingOf(r *http.Request) (runPaging, string) {
	q := r.URL.Query()
	pg := runPaging{status: "all", filter: q.Get("playbook")}
	for _, k := range []string{"limit", "offset", "status", "playbook", "started_by", "awaited", "since", "until", "sort", "order", "counts"} {
		if q.Has(k) {
			pg.on = true
		}
	}
	if !pg.on {
		return pg, ""
	}
	pg.limit = maxRunPage
	if q.Has("counts") {
		if q.Get("counts") != "1" {
			return pg, "counts is 1"
		}
		pg.counts = true
	}
	if q.Has("limit") {
		n, err := strconv.Atoi(q.Get("limit"))
		if err != nil || n < 1 || n > maxRunPage {
			return pg, "limit is a number from 1 to 100"
		}
		pg.limit = n
	}
	if q.Has("offset") {
		n, err := strconv.Atoi(q.Get("offset"))
		if err != nil || n < 0 {
			return pg, "offset is a number from 0"
		}
		pg.offset = n
	}
	if q.Has("status") {
		pg.status = q.Get("status")
		if !isIn(pg.status, runStates...) {
			return pg, "status is all, active, waiting, stale or finished"
		}
	}
	if pg.filter != "" && !nameRe.MatchString(pg.filter) {
		return pg, "bad playbook name"
	}
	if q.Has("started_by") {
		if pg.startedBy = q.Get("started_by"); !whoRe.MatchString(pg.startedBy) {
			return pg, "started_by is an account's login or id"
		}
	}
	if q.Has("awaited") {
		if pg.awaited = q.Get("awaited"); !whoRe.MatchString(pg.awaited) {
			return pg, "awaited is a login, a role or a session name"
		}
	}
	for k, dst := range map[string]*int64{"since": &pg.since, "until": &pg.until} {
		if q.Has(k) {
			n, err := strconv.ParseInt(q.Get(k), 10, 64)
			if err != nil || n < 1 || n > 1<<40 {
				return pg, k + " is a time in seconds"
			}
			*dst = n
		}
	}
	if pg.until > 0 && pg.since > pg.until {
		return pg, "since is after until"
	}
	if q.Has("sort") {
		if pg.sort = q.Get("sort"); !isIn(pg.sort, runSorts...) {
			return pg, "sort is start, activity, status, duration or playbook"
		}
	}
	if q.Has("order") {
		if pg.order = q.Get("order"); pg.order != "asc" && pg.order != "desc" {
			return pg, "order is asc or desc"
		}
	}
	return pg, ""
}

func (p *Plugin) writeRuns(w http.ResponseWriter, req *http.Request, playbook, role string) {
	pg, bad := pagingOf(req)
	if bad != "" {
		fail(w, http.StatusBadRequest, bad)
		return
	}
	if playbook == "" {
		playbook = pg.filter
	}
	pg.staleAfter = p.staleAfter()
	var party []Run
	if role != "" { // the list of an asserted role is its party's runs only, and every filter works over that set
		all, err := p.store.Runs(playbook, 0)
		if err != nil {
			storeErr(w, err)
			return
		}
		if party, err = p.filterPartyRuns(role, all); err != nil {
			fail(w, http.StatusInternalServerError, "storage error")
			return
		}
	}
	rr := p.newRunReader()
	view := func(runs []Run) ([]RunView, bool) {
		ids := make([]string, len(runs))
		for i, r := range runs {
			ids[i] = r.ID
		}
		evs, err := p.store.EventsOfRuns(ids) // one read for these runs
		if err != nil {
			storeErr(w, err)
			return nil, false
		}
		out := make([]RunView, 0, len(runs))
		for _, run := range runs {
			out = append(out, rr.detail(run, evs[run.ID]).RunView)
		}
		return out, true
	}
	var out []RunView
	switch {
	case !pg.on: // the plain list, as it always was
		var runs []Run
		if role != "" {
			runs = party
			if len(runs) > maxRunList {
				runs = runs[:maxRunList]
			}
		} else {
			var err error
			runs, err = p.store.Runs(playbook, maxRunList)
			if err != nil {
				storeErr(w, err)
				return
			}
		}
		var ok bool
		if out, ok = view(runs); !ok {
			return
		}
		sort.SliceStable(out, func(i, j int) bool { return out[i].State == PhaseStood && out[j].State != PhaseStood })
	case !pg.general(): // count and slice on the run rows; only the page's runs have their events read
		var runs []Run
		var total int
		if role != "" {
			total = len(party)
			all := append([]Run(nil), party...)
			sort.SliceStable(all, func(i, j int) bool { return all[i].Phase == PhaseStood && all[j].Phase != PhaseStood })
			if pg.offset >= len(all) {
				runs = all[:0]
			} else {
				runs = all[pg.offset:]
			}
			if len(runs) > pg.limit {
				runs = runs[:pg.limit]
			}
		} else {
			var err error
			runs, total, err = p.store.RunsPage(playbook, pg.offset, pg.limit)
			if err != nil {
				storeErr(w, err)
				return
			}
		}
		var ok bool
		if out, ok = view(runs); !ok {
			return
		}
		setHeader(w, "X-Total-Count", strconv.Itoa(total))
	default: // a state is folded from the events: the list keeps each run's fold, so only a run that changed since has its events read
		var runs []Run
		if role != "" {
			runs = party
		} else {
			var err error
			runs, err = p.store.Runs(playbook, 0)
			if err != nil {
				storeErr(w, err)
				return
			}
		}
		folds, err := p.store.RunFolds(playbook)
		if err != nil {
			storeErr(w, err)
			return
		}
		keys := map[string]string{} // what each run was read against: its lines, its phase and the agreement it was read with
		var stale []Run
		for _, r := range runs {
			keys[r.ID] = foldKey(r, rr.agreedFor(r))
			if f, ok := folds[r.ID]; !ok || f.Key != keys[r.ID] {
				stale = append(stale, r)
			}
		}
		if len(stale) > 0 {
			views, ok := view(stale)
			if !ok {
				return
			}
			fresh := map[string]RunFold{}
			for i, v := range views {
				f := foldOf(stale[i], v)
				f.Key = keys[v.ID]
				fresh[v.ID], folds[v.ID] = f, f
			}
			if rr.failed { // a read that did not work gave a state that may be wrong: the list is served, nothing is kept
				p.logf("ai-playbooks: the runs list read a playbook or an agreement that failed; its folds are not kept")
			} else if err := p.store.SaveRunFolds(fresh); err != nil {
				p.logf("ai-playbooks: the folds of the runs list could not be kept: %v", err)
			}
		}
		by := pg.startedBy
		if by != "" && p.API != nil {
			u, appErr := p.API.GetUserByUsername(by)
			switch {
			case appErr == nil && u != nil:
				by = u.Id
			case appErr != nil && appErr.StatusCode != http.StatusNotFound: // not "no such account": the lookup failed, and an empty list would lie
				fail(w, http.StatusBadGateway, "could not look the account up")
				return
			}
		}
		now := p.now().Unix()
		if pg.counts { // one pass of the folds the list already made: each status under the same other filters
			c := map[string]int{}
			for _, st := range runStates {
				q := pg
				q.status = st
				c[st] = len(selectRuns(runs, folds, q, by, now))
			}
			if b, err := json.Marshal(c); err == nil {
				setHeader(w, "X-Run-Counts", string(b))
			}
		}
		rows := selectRuns(runs, folds, pg, by, now)
		setHeader(w, "X-Total-Count", strconv.Itoa(len(rows)))
		if pg.offset >= len(rows) {
			rows = rows[:0]
		} else {
			rows = rows[pg.offset:]
		}
		if len(rows) > pg.limit {
			rows = rows[:pg.limit]
		}
		var ok bool
		if out, ok = view(rows); !ok {
			return
		}
	}
	var mayCancel func(Run) bool
	if role == "" {
		mayCancel = p.cancelRule(userID(req))
	}
	nowSec := p.now().Unix()
	for i := range out {
		p.withQueue(&out[i]) // the place in a queue, for the rows that are shown
		if role == "" {
			out[i].MayCancel = mayCancel(out[i].Run)
		} else {
			out[i].MayCancel = false // a role orders and presses nothing (design.md, D5, D7)
		}
		out[i].Stale = runStale(out[i].Run, out[i].State, nowSec, pg.staleAfter)
		out[i].Abandoned = out[i].Stale && out[i].Authority == AuthorityMirror
	}
	if out == nil {
		out = []RunView{}
	}
	writeJSON(w, http.StatusOK, out)
}

// allRuns lists the runs of all playbooks; with `waits=me` only those that wait for the viewer (waits.go).
func (p *Plugin) allRuns(w http.ResponseWriter, r *http.Request) {
	if role, asserted := gatewayRoleOf(r); asserted {
		sw := &gatewayResponse{ResponseWriter: w}
		decision := ""
		defer func() {
			if decision == "" {
				decision = gatewayStatusDecision(sw.status)
			}
			p.gatewayLog(role, gatewayObjectOf(r), decision)
		}()
		if _, asked := r.URL.Query()["waits"]; asked {
			decision = "waits=me"
			fail(sw, http.StatusBadRequest, "waits=me is not available to a role")
			return
		}
		p.writeRuns(sw, r, "", role)
		return
	}
	if q, asked := r.URL.Query()["waits"]; asked {
		if len(q) != 1 || q[0] != "me" {
			fail(w, http.StatusBadRequest, "the only value of waits is me")
			return
		}
		if p.API == nil || !p.knownAccount(userID(r)) {
			fail(w, http.StatusForbidden, "unknown account")
			return
		}
		pb := ""
		if has := r.URL.Query()["playbook"]; len(has) > 0 {
			if len(has) != 1 || !nameRe.MatchString(has[0]) {
				fail(w, http.StatusBadRequest, "bad playbook name")
				return
			}
			pb = has[0]
		}
		p.waitsOf(w, userID(r), pb)
		return
	}
	p.writeRuns(w, r, "", "")
}

func (p *Plugin) playbookRuns(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !nameRe.MatchString(name) {
		fail(w, http.StatusBadRequest, "bad playbook name")
		return
	}
	p.writeRuns(w, r, name, "")
}

func (p *Plugin) oneRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("run")
	role, asserted := gatewayRoleOf(r)
	var gw *gatewayResponse
	decision := ""
	if asserted {
		gw = &gatewayResponse{ResponseWriter: w}
		w = gw
		defer func() {
			if decision == "" {
				decision = gatewayStatusDecision(gw.status)
			}
			p.gatewayLog(role, gatewayObjectOf(r), decision)
		}()
	}
	if !validRunID(id) {
		fail(w, http.StatusBadRequest, "bad run id")
		return
	}
	run, err := p.store.Run(id)
	if err != nil {
		if asserted && errors.Is(err, ErrNotFound) {
			decision = "not-a-party"
		}
		storeErr(w, err)
		return
	}
	if asserted {
		ok, perr := p.runIsParty(role, run)
		if perr != nil {
			fail(w, http.StatusInternalServerError, "storage error")
			return
		}
		if !ok {
			decision = "not-a-party"
			fail(w, http.StatusNotFound, "not found")
			return
		}
	}
	evs, err := p.store.RunEvents(id)
	if err != nil {
		storeErr(w, err)
		return
	}
	rr := p.newRunReader()
	d := rr.detail(run, evs)
	p.withQueue(&d.RunView)
	if asserted {
		d.MayCancel = false // a role orders and presses nothing (design.md, D5, D7)
	} else {
		d.MayCancel = p.cancelRule(userID(r))(run)
	}
	d.Stale = runStale(run, d.State, p.now().Unix(), p.staleAfter())
	d.Abandoned = d.Stale && run.Authority == AuthorityMirror
	hide := secretHider(run.Values)
	d.Events = hideEvents(evs, hide)
	d.Timeline = timelineOf(evs, hide, rr.plan(run.Playbook, run.Version).steps)
	if asserted {
		d.MayPing = false
	} else {
		d.MayPing = p.viewerMayPing(userID(r), run, d)
	}
	if d.CurrentWho != "" {
		if owner, err := p.store.Owner(run.Playbook); err == nil {
			d.CurrentWhoKind = p.whoKind(owner, d.CurrentWho)
		}
	}
	d.CancelCard = p.openCard(OrderCancel, run.ID)
	if row, err := p.store.OpenReagree(run.ID, p.now().Unix()); err == nil {
		d.ReagreeCard = row.Card
	}
	d.PlaybookLink = p.playbookLink(run.Playbook)
	if vs, err := p.store.Versions(run.Playbook); err == nil && len(vs) > 0 {
		latest := vs[len(vs)-1]
		if latest.N > run.Version {
			if vRun, rerr := p.store.Version(run.Playbook, run.Version); rerr == nil && latest.Text != vRun.Text {
				rp := rr.plan(run.Playbook, run.Version)
				if ld, derr := p.VersionDigest(latest); derr == nil && rp.digest != "" && ld == rp.digest {
					d.ExplanationsVersion = latest.N
				}
			}
		}
	}
	if prev, next, err := p.store.RunNeighbours(run.Playbook, run.ID, run.StartedAt); err == nil {
		d.PrevRun, d.NextRun = prev, next
	}
	writeJSON(w, http.StatusOK, d)
}

// withQueue puts the place of a run that waits for its lock into its view.
func (p *Plugin) withQueue(v *RunView) {
	if v.Phase != PhaseQueued || v.Lock == "" {
		return
	}
	runs, err := p.store.LockRuns(v.Lock)
	if err != nil {
		return
	}
	n := 0
	for _, r := range runs {
		if r.Phase != PhaseQueued {
			continue
		}
		n++
		if r.ID == v.ID {
			v.QueuePosition = n
		}
	}
	v.QueueLength = n
}

// maskSecrets is the values of a run as a page shows them: the value of a name that holds a secret (TOKEN, KEY, SECRET, PASS) is not.
func maskSecrets(values map[string]string) map[string]string {
	if values == nil {
		return nil
	}
	out := make(map[string]string, len(values))
	for k, v := range values {
		if IsSecret(k) {
			v = "(secret)"
		}
		out[k] = v
	}
	return out
}

// secretHider puts "(secret)" in place of the value of a secret wherever the text of a step would show it (`do` names a value).
func secretHider(values map[string]string) func(string) string {
	var pairs []string
	for k, v := range values {
		if IsSecret(k) && v != "" {
			pairs = append(pairs, v, "(secret)")
		}
	}
	if len(pairs) == 0 {
		return func(s string) string { return s }
	}
	return strings.NewReplacer(pairs...).Replace
}

// hideEvents is the journal as a page shows it: the value of a secret is covered in every text field of a line.
func hideEvents(evs []RunEvent, hide func(string) string) []RunEvent {
	out := make([]RunEvent, len(evs))
	for i, e := range evs {
		e.Value, e.Proof, e.Why, e.What, e.How = hide(e.Value), hide(e.Proof), hide(e.Why), hide(e.What), hide(e.How)
		out[i] = e
	}
	return out
}
