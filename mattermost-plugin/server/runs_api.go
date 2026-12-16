package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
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
	next, err := p.store.AddRunEvents(name, id, req.Version, uid, time.Now().Unix(), req.Events)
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
}

type readPlan struct {
	steps  []Step
	digest string
	// byStanding: the version is a concept with an `autorun:` block, whose agreement is the standing agreement, not an agreement of the version
	byStanding    bool
	conceptDigest string
}

func (p *Plugin) newRunReader() *runReader {
	return &runReader{p: p, plans: map[string]*readPlan{}, agrees: map[string][]Agreement{}}
}

func (rr *runReader) plan(name string, n int) *readPlan {
	key := name + "@" + strconv.Itoa(n)
	if rp, ok := rr.plans[key]; ok {
		return rp
	}
	rp := &readPlan{}
	if v, err := rr.p.store.Version(name, n); err == nil {
		if plan, _ := ParsePlan(v.Text); plan != nil {
			rp.steps = plan.Steps
		}
		rp.digest, _ = rr.p.VersionDigest(v)
		if vi, err := rr.p.verInfo(v); err == nil && vi.hasBlock {
			rp.byStanding, rp.conceptDigest = true, vi.conceptDigest
		}
	}
	rr.plans[key] = rp
	return rp
}

// agreed is the digest the server holds an agreement of for the version, ended or not ("" when it never had one).
func (rr *runReader) agreed(name string, n int) string {
	ags, ok := rr.agrees[name]
	if !ok {
		ags, _ = rr.p.store.Agreements(name)
		rr.agrees[name] = ags
	}
	for _, a := range ags {
		if a.Version == n {
			return a.Digest
		}
	}
	return ""
}

func (rr *runReader) detail(run Run, evs []RunEvent) RunDetail {
	rp := rr.plan(run.Playbook, run.Version)
	agreed := rr.agreed(run.Playbook, run.Version)
	if rp.byStanding && run.Authority == AuthorityPlugin {
		// the run was asked for under a standing agreement: its marks are of the content it was asked for while that agreement stands; once it is
		// withdrawn the page reads the run as changed after its agreement (a digest that is not the content's)
		agreed = "standing-withdrawn"
		if st, _ := rr.p.store.Standings(run.Playbook); standingCurrent(st, rp.conceptDigest) != nil {
			agreed = rp.digest
		}
	}
	steps := rp.steps
	if run.Values != nil { // a run asked for with values reads the plan its values make
		if s, _, err := rr.p.runPlan(run); err == nil {
			steps = s
		}
	}
	d := derive(run, steps, evs, rp.digest, agreed)
	d.Values = maskSecrets(run.Values) // the page of a run is read by every account: the value of a secret is not shown
	hide := secretHider(run.Values)
	d.CurrentWhat = hide(d.CurrentWhat)
	for i := range d.Steps {
		d.Steps[i].What, d.Steps[i].Why = hide(d.Steps[i].What), hide(d.Steps[i].Why)
	}
	return d
}

const maxRunList = 100

func (p *Plugin) writeRuns(w http.ResponseWriter, playbook string) {
	runs, err := p.store.Runs(playbook, maxRunList)
	if err != nil {
		storeErr(w, err)
		return
	}
	ids := make([]string, len(runs))
	for i, r := range runs {
		ids[i] = r.ID
	}
	evs, err := p.store.EventsOfRuns(ids) // one read for the whole list
	if err != nil {
		storeErr(w, err)
		return
	}
	rr := p.newRunReader()
	out := make([]RunView, 0, len(runs))
	for _, run := range runs {
		v := rr.detail(run, evs[run.ID]).RunView
		p.withQueue(&v)
		out = append(out, v)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].State == PhaseStood && out[j].State != PhaseStood }) // the list shows the runs that stand first
	writeJSON(w, http.StatusOK, out)
}

// allRuns lists the runs of all playbooks; with `waits=me` only those that wait for the viewer (waits.go).
func (p *Plugin) allRuns(w http.ResponseWriter, r *http.Request) {
	if q, asked := r.URL.Query()["waits"]; asked {
		if len(q) != 1 || q[0] != "me" {
			fail(w, http.StatusBadRequest, "the only value of waits is me")
			return
		}
		if p.API == nil || !p.knownAccount(userID(r)) {
			fail(w, http.StatusForbidden, "unknown account")
			return
		}
		p.waitsOf(w, userID(r))
		return
	}
	p.writeRuns(w, "")
}

func (p *Plugin) playbookRuns(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !nameRe.MatchString(name) {
		fail(w, http.StatusBadRequest, "bad playbook name")
		return
	}
	p.writeRuns(w, name)
}

func (p *Plugin) oneRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("run")
	if !validRunID(id) {
		fail(w, http.StatusBadRequest, "bad run id")
		return
	}
	run, err := p.store.Run(id)
	if err != nil {
		storeErr(w, err)
		return
	}
	evs, err := p.store.RunEvents(id)
	if err != nil {
		storeErr(w, err)
		return
	}
	d := p.newRunReader().detail(run, evs)
	p.withQueue(&d.RunView)
	hide := secretHider(run.Values)
	d.Events = hideEvents(evs, hide)
	d.Timeline = timelineOf(evs, hide)
	d.MayPing = p.viewerMayPing(userID(r), run, d)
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
