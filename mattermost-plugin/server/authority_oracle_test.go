package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// consent-unify, group 1: today's answers of the authority rules, pinned. A situation is a short script of gives, withdrawals, edits,
// clock moves and requests over one playbook; at its end the test records what `runCurrent`, `authorityEnded`, the mandate and a mark
// say for the runs the script made and for probe runs (every trigger, role and recorded right), and what `makeRequest` answered at
// each request. The answers are kept in testdata/authority-oracle.json: with AIPB_WRITE_ORACLE=1 the test writes the file from the
// code it runs on, without it the test reads the file back and a difference names the situation. A later change that moves these
// rules behind one model must leave the file byte for byte as it is.

const oracleFile = "testdata/authority-oracle.json"

type oracleSit struct {
	Name  string
	Go    string // "none": the autorun block says `go: none`; "": a go card of the approvers
	Term  string // the concept's `term:` ("" — none)
	By    string // the concept's `by:` ("" — alice-builder)
	Plain bool   // the plan has no autorun block (the agreement of a version)
	Steps []string
}

var oracleSits = []oracleSit{
	// go: none, a standing agreement
	{Name: "none/nothing-given", Go: "none", Steps: []string{"request bot"}},
	{Name: "none/standing", Go: "none", Steps: []string{"standing", "request bot", "request person"}},
	{Name: "none/standing-by-a-carol", Go: "none", Steps: []string{"standing carol", "request bot"}},
	{Name: "none/standing-given-by-a-non-approver", Go: "none", Steps: []string{"standing dave", "request bot"}},
	{Name: "none/standing-term-then-expired", Go: "none", Term: "2h", Steps: []string{"standing", "request bot", "advance 7300", "request bot"}},
	{Name: "none/standing-term-expires-under-a-run", Go: "none", Term: "2h", Steps: []string{"standing", "request bot", "advance 7300"}},
	{Name: "none/standing-withdrawn-under-a-run", Go: "none", Steps: []string{"standing", "request bot", "withdraw-standing", "request bot"}},
	{Name: "none/standing-edited-under-a-run", Go: "none", Steps: []string{"standing", "request bot", "edit", "request bot"}},
	{Name: "none/standing-edited-and-reverted", Go: "none", Steps: []string{"standing", "request bot", "edit", "revert", "request bot"}},
	{Name: "none/standing-given-again-after-a-withdrawal", Go: "none", Steps: []string{"standing", "request bot", "withdraw-standing", "standing", "request bot"}},
	{Name: "none/standing-term-given-again-after-the-end", Go: "none", Term: "2h", Steps: []string{"standing", "request bot", "advance 7300", "standing", "request bot"}},
	// go: none, a grant
	{Name: "none/grant-tag", Go: "none", Steps: []string{"grant tag alice-builder 3600", "request bot", "request person"}},
	{Name: "none/grant-folder", Go: "none", Steps: []string{"grant folder alice-builder 3600", "request bot"}},
	{Name: "none/grant-names", Go: "none", Steps: []string{"grant names alice-builder 3600", "request bot"}},
	{Name: "none/grant-expires-under-a-run", Go: "none", Steps: []string{"grant names alice-builder 3600", "request bot", "advance 4000", "request bot"}},
	{Name: "none/grant-withdrawn-under-a-run", Go: "none", Steps: []string{"grant tag alice-builder 3600", "request bot", "withdraw-grant", "request bot"}},
	{Name: "none/grant-set-changed-under-a-run", Go: "none", Steps: []string{"grant names alice-builder 3600", "request bot", "edit", "request bot"}},
	{Name: "none/grant-set-changed-and-reverted", Go: "none", Steps: []string{"grant names alice-builder 3600", "request bot", "edit", "revert", "request bot"}},
	{Name: "none/grant-of-another-role", Go: "none", Steps: []string{"grant tag alice-ops 3600", "request bot"}},
	{Name: "none/grant-given-again-after-the-end", Go: "none", Steps: []string{"grant names alice-builder 3600", "request bot", "advance 4000", "grant names alice-builder 3600", "request bot"}},
	// go: none, both
	{Name: "none/both-the-standing-agreement-wins", Go: "none", Steps: []string{"standing", "grant names alice-builder 3600", "request bot"}},
	{Name: "none/both-the-standing-agreement-is-withdrawn", Go: "none", Steps: []string{"standing", "grant names alice-builder 3600", "request bot", "withdraw-standing", "request bot"}},
	{Name: "none/both-the-grant-is-withdrawn", Go: "none", Steps: []string{"standing", "grant names alice-builder 3600", "request bot", "withdraw-grant", "request bot"}},
	{Name: "none/both-an-edit-takes-both", Go: "none", Steps: []string{"standing", "grant names alice-builder 3600", "request bot", "edit", "request bot"}},
	{Name: "none/a-run-under-a-grant-then-a-standing-agreement-is-given", Go: "none", Steps: []string{"grant names alice-builder 3600", "request bot", "standing", "withdraw-grant"}},
	{Name: "none/a-run-under-a-standing-agreement-then-a-grant-is-given", Go: "none", Steps: []string{"standing", "request bot", "grant names alice-builder 3600", "withdraw-standing"}},
	// roles and a person's Start
	{Name: "role/two-roles-listed-standing", Go: "none", By: "alice-builder, alice-ops", Steps: []string{"standing", "request bot", "request other"}},
	{Name: "role/two-roles-listed-a-grant-of-one", Go: "none", By: "alice-builder, alice-ops", Steps: []string{"grant names alice-ops 3600", "request bot", "request other"}},
	{Name: "role/a-role-that-by-does-not-list", Go: "none", Steps: []string{"standing", "request other"}},
	{Name: "role/a-bot-of-another-owner", Go: "none", Steps: []string{"standing", "request foreign"}},
	{Name: "role/a-stranger-starts", Go: "none", Steps: []string{"standing", "request stranger"}},
	{Name: "role/a-person-starts-with-nothing-given", Go: "none", Steps: []string{"request person"}},
	{Name: "role/a-person-starts-on-a-grant-only", Go: "none", Steps: []string{"grant names alice-builder 3600", "request person"}},
	{Name: "role/a-person-starts-on-a-standing-agreement", Go: "none", Steps: []string{"standing", "request person", "withdraw-standing"}},
	// the go of the approvers
	{Name: "go/standing", Steps: []string{"standing", "request bot", "request person"}},
	{Name: "go/grant", Steps: []string{"grant names alice-builder 3600", "request bot"}},
	{Name: "go/nothing-given", Steps: []string{"request bot", "request person"}},
	{Name: "go/standing-withdrawn-under-a-run", Steps: []string{"standing", "request bot", "withdraw-standing"}},
	{Name: "go/grant-expires-under-a-run", Steps: []string{"grant names alice-builder 3600", "request bot", "advance 4000"}},
	{Name: "go/standing-term-ended", Term: "2h", Steps: []string{"standing", "request bot", "advance 7300", "request bot"}},
	{Name: "go/standing-edited", Steps: []string{"standing", "request bot", "edit"}},
	// a plan with no autorun block
	{Name: "plain/nothing-agreed", Plain: true, Steps: []string{"request bot", "request person"}},
	{Name: "plain/agreed", Plain: true, Steps: []string{"agree", "request person", "request bot"}},
	{Name: "plain/edited-after-the-agreement", Plain: true, Steps: []string{"agree", "request person", "edit", "request person"}},
}

// oracleConcept is the text of the playbook `roll` for a situation; rev > 0 is an edit of it (a note after the plan).
func oracleConcept(s oracleSit, rev int) string {
	var c string
	if s.Plain {
		c = fmt.Sprintf(rollPlain, "tags: incident", "")
	} else {
		block := "  limit:  9 per 1d\n"
		if s.Term != "" {
			block += "  term:    " + s.Term + "\n"
		}
		if s.Go == "none" {
			block += "  go:     none\n"
		}
		c = strings.Replace(fmt.Sprintf(rollConcept, "tags: incident", ""), "  limit:  3 per 1d\n", block, 1)
		if s.By != "" {
			c = strings.Replace(c, "by:     alice-builder", "by:     "+s.By, 1)
		}
	}
	if rev > 0 {
		c += "\nA note, revision " + strconv.Itoa(rev) + ".\n"
	}
	return c
}

var (
	oracleRunRe  = regexp.MustCompile(`run-[0-9a-f]{12}`)
	oracleCardRe = regexp.MustCompile(`\b(card|rec|post)[0-9]+\b`)
)

type oracleWorld struct {
	t      *testing.T
	c      *clkEnv
	sit    oracleSit
	labels map[string]string // run id -> r1, r2, ...
	runs   []string          // run ids in the order they were made
	rev    int
	given  int
	grants []int64
	log    []any
}

// norm turns every run id in a text into its label, and the ids of cards and posts into a bare word.
func (w *oracleWorld) norm(s string) string {
	s = oracleRunRe.ReplaceAllStringFunc(s, func(id string) string {
		if l, ok := w.labels[id]; ok {
			return l
		}
		return "run-?"
	})
	return oracleCardRe.ReplaceAllString(s, "$1#")
}

// normAny normalises every string of a decoded JSON value.
func (w *oracleWorld) normAny(v any) any {
	switch x := v.(type) {
	case string:
		return w.norm(x)
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			out[k] = w.normAny(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = w.normAny(e)
		}
		return out
	}
	return v
}

func (w *oracleWorld) share(rev int) {
	w.t.Helper()
	concept := oracleConcept(w.sit, rev)
	if w.sit.Plain {
		text := concept
		resp := w.c.do("POST", "/api/v1/playbooks/roll/versions", "bot-alice", map[string]any{"text": text, "structure": "{}",
			"files": []map[string]any{file("plan", "plan.md", text)}})
		if resp.Code != 201 && resp.Code != 200 {
			w.t.Fatalf("share: %d %s", resp.Code, resp.Body.String())
		}
		w.c.refresh()
	} else {
		w.c.shareConceptText(concept, "HOST=host-a\nTAG=v1\n")
	}
	setSourcePath(w.c.trigEnv, "roll", "playbooks/roll")
}

func (w *oracleWorld) verInfo() (*verInfo, Version) {
	w.t.Helper()
	vs, err := w.c.p.store.Versions("roll")
	if err != nil || len(vs) == 0 {
		w.t.Fatalf("no versions: %v", err)
	}
	vi, err := w.c.p.verInfo(vs[len(vs)-1])
	if err != nil {
		w.t.Fatal(err)
	}
	return vi, vs[len(vs)-1]
}

func (w *oracleWorld) note(step string, v any) {
	w.log = append(w.log, map[string]any{"step": step, "answer": v})
}

func (w *oracleWorld) run(step string) {
	w.t.Helper()
	f := strings.Fields(step)
	e, now := w.c.trigEnv, w.c.now.Unix()
	switch f[0] {
	case "standing":
		giver := "alice"
		if len(f) > 1 {
			giver = f[1]
		}
		vi, _ := w.verInfo()
		st := &Standing{Playbook: "roll", Digest: vi.conceptDigest, GivenBy: giver, GivenAt: now, Record: "rec-s" + strconv.Itoa(w.given)}
		if vi.block != nil {
			st.TermSecs = vi.block.TermSecs
		}
		w.given++
		err := e.p.store.AddStanding(st)
		w.note(step, map[string]any{"id": st.ID, "err": fmt.Sprint(err)})
	case "grant":
		kind, role := f[1], f[2]
		secs, _ := strconv.ParseInt(f[3], 10, 64)
		value := map[string]string{"tag": "incident", "folder": "playbooks/*", "names": "roll"}[kind]
		items, err := e.p.grantSnapshot(kind, value)
		if err != nil {
			w.t.Fatal(err)
		}
		g := &Grant{Role: role, Kind: kind, Value: value, GivenBy: "alice", GivenAt: now, Record: "rec-g" + strconv.Itoa(w.given), TermSecs: secs, Items: items}
		w.given++
		err = e.p.store.AddGrant(g)
		if err == nil {
			w.grants = append(w.grants, g.ID)
		}
		w.note(step, map[string]any{"id": g.ID, "items": len(items), "err": fmt.Sprint(err)})
	case "withdraw-standing":
		n, err := e.p.store.WithdrawStandings("roll", "", now, "withdrawn on the card of carol")
		w.note(step, map[string]any{"n": n, "err": fmt.Sprint(err)})
	case "withdraw-grant":
		n, err := e.p.store.WithdrawGrant(w.grants[len(w.grants)-1], now, "withdrawn on the card of carol")
		w.note(step, map[string]any{"n": n, "err": fmt.Sprint(err)})
	case "edit":
		w.rev++
		w.share(w.rev)
	case "revert":
		w.share(0)
	case "agree":
		e.agreeLatest()
	case "advance":
		secs, _ := strconv.Atoi(f[1])
		w.c.advance(time.Duration(secs) * time.Second)
	case "request":
		user := map[string]string{"bot": "bot-alice", "other": "bot-alice2", "foreign": "bot-bob", "person": "alice", "stranger": "mallory"}[f[1]]
		values := okValues
		if w.sit.Plain { // a plan with no autorun block takes no values
			values = nil
		}
		rec := e.request(user, values)
		var body map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		label := ""
		if id, _ := body["run"].(string); id != "" {
			label = "r" + strconv.Itoa(len(w.runs)+1)
			w.labels[id] = label
			w.runs = append(w.runs, id)
		}
		answer := map[string]any{"code": rec.Code, "body": w.normAny(body)}
		if label != "" {
			r, _ := e.p.store.Run(w.runs[len(w.runs)-1])
			answer["run"] = map[string]any{"label": label, "phase": r.Phase, "trigger": r.Trigger, "requested_by": r.RequestedBy,
				"standing_id": r.StandingID, "grant_id": r.GrantID, "go_card": r.GoCard != ""}
		}
		w.note(step, answer)
	default:
		w.t.Fatalf("a step of the situation %s: %q", w.sit.Name, step)
	}
}

// ask is one authority question about a run, as the code asks it today.
func (w *oracleWorld) ask(run Run) map[string]any {
	w.t.Helper()
	p := w.c.p
	vs, _ := p.store.Versions("roll")
	latest := vs[len(vs)-1]
	pinned := latest
	if run.Version >= 1 && run.Version <= len(vs) {
		pinned = vs[run.Version-1]
	}
	vi, err := p.verInfo(pinned)
	if err != nil {
		w.t.Fatal(err)
	}
	newest, err := p.verInfo(latest)
	if err != nil {
		w.t.Fatal(err)
	}
	ags, _ := p.store.Agreements("roll")
	st, _ := p.store.Standings("roll")
	gs, _ := p.store.Grants(run.RequestedBy)
	now := p.now().Unix()
	ok, why := authorityEnded(vi, run, run.Version, st, gs, now)
	return map[string]any{
		"current_pinned": runCurrent(vi, latest.N, run, ags, st, gs, now),
		"current_newest": runCurrent(newest, latest.N, run, ags, st, gs, now),
		"authority_ok":   ok,
		"authority_why":  w.norm(why),
	}
}

func (w *oracleWorld) mandate(role, runID string) any {
	w.t.Helper()
	q := url.Values{}
	q.Set("role", role)
	q.Set("command", "aipb playbook start "+runID+" 0100-roll")
	q.Set("run", runID)
	rec := w.c.do("GET", "/api/v1/mandate?"+q.Encode(), "bot-alice", nil)
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return map[string]any{"code": rec.Code, "body": w.normAny(body)}
}

// finish records what the rules say at the end of the script.
func (w *oracleWorld) finish() map[string]any {
	w.t.Helper()
	p := w.c.p
	vs, _ := p.store.Versions("roll")
	out := map[string]any{"log": w.log, "versions": len(vs), "now": w.c.now.Unix()}
	probes := map[string]any{}
	for _, pr := range []Run{
		{Trigger: "autorun", RequestedBy: "alice-builder"},
		{Trigger: "autorun", RequestedBy: "alice-builder", StandingID: 1},
		{Trigger: "autorun", RequestedBy: "alice-builder", StandingID: 2},
		{Trigger: "autorun", RequestedBy: "alice-builder", GrantID: 1},
		{Trigger: "autorun", RequestedBy: "alice-builder", GrantID: 2},
		{Trigger: "autorun", RequestedBy: "alice-ops"},
		{Trigger: "autorun", RequestedBy: "alice-ops", GrantID: 1},
		{Trigger: "button", RequestedBy: "alice"},
		{Trigger: "button", RequestedBy: "alice", StandingID: 1},
	} {
		pr.Playbook, pr.Version = "roll", len(vs)
		key := fmt.Sprintf("%s/%s/standing=%d/grant=%d", pr.Trigger, pr.RequestedBy, pr.StandingID, pr.GrantID)
		probes[key] = w.ask(pr)
	}
	out["probes"] = probes
	runs := map[string]any{}
	for _, id := range w.runs {
		r, err := p.store.Run(id)
		if err != nil {
			w.t.Fatal(err)
		}
		a := w.ask(r)
		a["phase"] = r.Phase
		a["mandate"] = w.mandate("alice-builder", id)
		a["mandate_other_role"] = w.mandate("alice-ops", id)
		mark := w.c.do("POST", "/api/v1/runs/"+id+"/marks", "bot-alice", map[string]any{"ev": "start", "step": "0100-roll", "sid": "s-" + w.labels[id]})
		var body map[string]any
		_ = json.Unmarshal(mark.Body.Bytes(), &body)
		a["mark_start"] = map[string]any{"code": mark.Code, "body": w.normAny(body)}
		runs[w.labels[id]] = a
	}
	out["runs"] = runs
	return out
}

func runOracleSituation(t *testing.T, s oracleSit) map[string]any {
	t.Helper()
	c := newClkEnv(t)
	c.srv.settings["Confirmers"] = "alice,carol"
	w := &oracleWorld{t: t, c: c, sit: s, labels: map[string]string{}}
	w.share(0)
	for _, step := range s.Steps {
		w.run(step)
	}
	return w.finish()
}

func oracleBytes(t *testing.T, all map[string]any) []byte {
	t.Helper()
	b, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(b, '\n')
}

func TestConsentAuthorityOracle(t *testing.T) {
	if len(oracleSits) < 30 {
		t.Fatalf("the oracle holds %d situations; at least 30", len(oracleSits))
	}
	seen := map[string]bool{}
	got := map[string]any{}
	for _, s := range oracleSits {
		if seen[s.Name] {
			t.Fatalf("two situations are called %s", s.Name)
		}
		seen[s.Name] = true
		s := s
		t.Run(s.Name, func(t *testing.T) { got[s.Name] = runOracleSituation(t, s) })
	}
	// what went through JSON once is what the file holds
	var round map[string]any
	if err := json.Unmarshal(oracleBytes(t, got), &round); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("AIPB_WRITE_ORACLE") != "" {
		if err := os.WriteFile(oracleFile, oracleBytes(t, got), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s: %d situations", oracleFile, len(got))
		return
	}
	raw, err := os.ReadFile(oracleFile)
	if err != nil {
		t.Fatalf("%v (AIPB_WRITE_ORACLE=1 writes it from today's code)", err)
	}
	var want map[string]any
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	var names []string
	for n := range round {
		names = append(names, n)
	}
	for n := range want {
		if _, ok := round[n]; !ok {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	bad := 0
	for _, n := range names {
		if !reflect.DeepEqual(round[n], want[n]) {
			bad++
			t.Errorf("situation %s: the answers differ%s", n, firstDifference(want[n], round[n], ""))
		}
	}
	if bad == 0 && !bytes.Equal(raw, oracleBytes(t, got)) {
		t.Errorf("the answers are equal but the file is not byte for byte what the test writes")
	}
}

// firstDifference names the first place where two decoded JSON values differ.
func firstDifference(want, got any, at string) string {
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return fmt.Sprintf(" at %s: want a map, got %v", at, got)
		}
		keys := map[string]bool{}
		for k := range w {
			keys[k] = true
		}
		for k := range g {
			keys[k] = true
		}
		var ks []string
		for k := range keys {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		for _, k := range ks {
			if !reflect.DeepEqual(w[k], g[k]) {
				return firstDifference(w[k], g[k], at+"/"+k)
			}
		}
	case []any:
		g, ok := got.([]any)
		if !ok || len(g) != len(w) {
			return fmt.Sprintf(" at %s: want %v, got %v", at, want, got)
		}
		for i := range w {
			if !reflect.DeepEqual(w[i], g[i]) {
				return firstDifference(w[i], g[i], at+"/"+strconv.Itoa(i))
			}
		}
	}
	return fmt.Sprintf(" at %s: want %v, got %v", at, want, got)
}
