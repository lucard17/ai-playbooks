package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

// Slice 2 of playbook-plugin-run, "the trigger": a run is requested (a person's Start, a role's autorun), a go card of the plugin's bot
// starts it, a lock queues it, and a standing agreement is what a role's request rests on. The cards are drawn the way ai-most's edge
// draws them (agree_test.go); the edge itself is the fake `fakeCards`.

// fakeCards is the edge: it draws the card of an order and keeps what was asked, closed or refused.
type fakeCards struct {
	a      *agreeEnv
	orders map[string]CardOrder // card id -> its order
	order  []string             // the card ids in the order they were drawn
	closed []string
	fail   error
}

func (f *fakeCards) Order(o CardOrder) (string, error) {
	if f.fail != nil {
		return "", f.fail
	}
	var card *model.Post
	if o.Kind == "ask" {
		parts, _ := o.Spec["parts"].([]any)
		part, _ := parts[0].(map[string]any)
		title, _ := part["title"].(string)
		text, _ := part["text"].(string)
		body := title + "\n" + text
		f.a.seq++
		card = &model.Post{Id: "card" + itoa(f.a.seq), UserId: "edge", RootId: o.Root, CreateAt: 1000, Message: f.a.headed("pbot", o.Mention, body)}
		card.AddProp("aimost_card", map[string]any{"kind": "ask", "requester": "pbot", "q": o.Q, "ask_button": false})
		card.AddProp("aimost_question", o.Q)
		card.AddProp("aimost_ask", jsonRoundTrip(o.Spec))
		f.a.srv.posts[card.Id] = card
		f.a.bodies[card.Id] = f.a.headed("pbot", o.Mention, body)
	} else {
		line := o.Spec["commands"].([]string)[0]
		text := f.a.headed("pbot", o.Mention, "🛡 **Confirm: "+o.Spec["do"].(string)+"**\n"+o.Spec["why"].(string)+"\n\n**Commands:**\n```\n"+line+"\n```")
		card = f.a.card(cardOpts{requester: "pbot", block: line, text: text, id: o.ID})
	}
	f.orders[card.Id] = o
	f.order = append(f.order, card.Id)
	return card.Id, nil
}

// jsonRoundTrip makes what the server's props hold after a round trip through JSON: numbers float64, lists []any.
func jsonRoundTrip(v any) any {
	b, _ := json.Marshal(v)
	var out any
	_ = json.Unmarshal(b, &out)
	return out
}

func (f *fakeCards) Close(card string) error {
	f.closed = append(f.closed, card)
	return nil
}

// the concept of a rollout: a role may ask for it inside bounds, an approver may press its go, runs queue on the lock `prod`.
const rollConcept = `# Playbook: roll a release
Goal: the release runs on the host
Approvers: alice, carol
%s
autorun:
  by:     alice-builder
  values: HOST in (host-a, host-b); TAG matches /v[0-9]+/
  limit:  3 per 1d

## Proposal
**Why.** w
**What changes.** c
**What does not change.** n
**Risks.** r
**Rollback.** b

` + "```playbook" + `
step 0100-roll
  who:     alice-builder
  say:     Roll the release
%s  do       roll ${TAG} on ${HOST}
  ensure   ` + "`check ${HOST}`" + ` exits 0
  else     stop
` + "```" + `
`

// rollPlain is a plan with no autorun block: its agreement is the agreement of the version.
const rollPlain = `# Playbook: roll a release
Goal: the release runs on the host
Approvers: alice, carol
%s
## Proposal
**Why.** w
**What changes.** c
**What does not change.** n
**Risks.** r
**Rollback.** b

` + "```playbook" + `
step 0100-roll
  who:     alice-builder
  say:     Roll the release
%s  do       roll the release
  ensure   ` + "`check`" + ` exits 0
  else     stop
` + "```" + `
`

type trigEnv struct {
	*agreeEnv
	cards   *fakeCards
	by      string // the role `by:` lists in the concept ("": alice-builder, the login of a bot of the fixture)
	threads int    // how many threads the helper `request` has opened
}

// The thread a test's starter opens: a post of the chat in channel chan-runs, where the plugin's bot may post.
const (
	starterThread  = "starter1"
	starterChannel = "chan-runs"
)

func newTrigEnv(t *testing.T) *trigEnv {
	a := newAgreeEnv(t)
	a.srv.users["pbot"] = "ai-playbooks"
	a.srv.settings["RunChannel"] = "ops/runs"
	a.srv.posts[starterThread] = &model.Post{Id: starterThread, UserId: "alice", ChannelId: starterChannel, Message: "the window thread"}
	a.srv.members[starterChannel] = map[string]bool{"pbot": true}
	e := &trigEnv{agreeEnv: a, cards: &fakeCards{a: a, orders: map[string]CardOrder{}}}
	a.p.cards = e.cards
	a.name = "roll"
	return e
}

// shareConcept shares the playbook `roll` as a concept with its values and returns the text the plugin builds.
func (e *trigEnv) shareConcept(headers, keys string) {
	e.t.Helper()
	concept := fmt.Sprintf(rollConcept, headers, keys)
	if e.by != "" { // the role the autorun lists, when a test needs another than the login of the bot
		concept = strings.Replace(concept, "by:     alice-builder", "by:     "+e.by, 1)
	}
	values := "HOST=host-a\nTAG=v1\n"
	text, ok := Assemble(concept, values, nil, e.name)
	if !ok {
		e.t.Fatal("the concept does not assemble")
	}
	w := e.do("POST", "/api/v1/playbooks/"+e.name+"/versions", "bot-alice", map[string]any{"text": text, "structure": "{}",
		"files": []map[string]any{file("concept", "plans/roll/plan.md", concept), file("values", "runs/v.env", values)}})
	if w.Code != http.StatusCreated && w.Code != http.StatusOK {
		e.t.Fatalf("share: %d %s", w.Code, w.Body.String())
	}
	e.refresh()
}

// sharePlain shares `roll` as a plan with no concept.
func (e *trigEnv) sharePlain(headers, keys string) {
	e.t.Helper()
	text := fmt.Sprintf(rollPlain, headers, keys)
	w := e.do("POST", "/api/v1/playbooks/"+e.name+"/versions", "bot-alice", map[string]any{"text": text, "structure": "{}",
		"files": []map[string]any{file("plan", "plan.md", text)}})
	if w.Code != http.StatusCreated && w.Code != http.StatusOK {
		e.t.Fatalf("share: %d %s", w.Code, w.Body.String())
	}
	e.refresh()
}

func (e *trigEnv) refresh() {
	vs, _ := e.p.store.Versions(e.name)
	v := vs[len(vs)-1]
	e.n = v.N
	e.digest, _ = e.p.VersionDigest(v)
	e.line = agreementLine(e.name, v.N, e.digest)
}

// agreeLatest agrees to the latest version the way a person does (a card, a press, the route).
func (e *trigEnv) agreeLatest() {
	e.t.Helper()
	text := e.headed("bot-alice", nil, "🛡 **Confirm: agree to playbook "+e.name+", version "+itoa(e.n)+"**\nRead the plan: /plug/ai-playbooks/"+e.name+"\n\n**Commands:**\n```\n"+e.line+"\n```")
	rec := e.press(e.card(cardOpts{text: text}), pressOpts{})
	if w := e.agree("bot-alice", rec.Id, e.n); w.Code != http.StatusCreated {
		e.t.Fatalf("agree: %d %s", w.Code, w.Body.String())
	}
}

func (e *trigEnv) conceptDigest() string {
	vs, _ := e.p.store.Versions(e.name)
	vi, err := e.p.verInfo(vs[len(vs)-1])
	if err != nil {
		e.t.Fatal(err)
	}
	return vi.conceptDigest
}

// standingCard draws the card of the standing agreement, presses it as `user` and sends the record as `bot`.
func (e *trigEnv) giveStanding(user string) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.standingRecord(user, "on", "yes", e.conceptDigest(), "bot-alice")
}

func (e *trigEnv) standingRecord(user, state, answer, digest, sender string) *httptest.ResponseRecorder {
	line := standingLine(e.name, state, digest)
	text := e.headed("bot-alice", nil, "🛡 **Confirm: "+standingDo(e.name, state)+"**\nRead the concept: /plug/ai-playbooks/"+e.name+"\n\n**Commands:**\n```\n"+line+"\n```")
	card := e.card(cardOpts{text: text, block: line})
	rec := e.press(card, pressOpts{user: user, answer: answer, block: []any{line}})
	return e.do("POST", "/api/v1/playbooks/"+e.name+"/standing", sender, map[string]any{"record": rec.Id, "state": state})
}

// newThread opens a thread of the chat for one request: a post of a starter in starterChannel; each call names its own thread.
func (e *trigEnv) newThread() string {
	e.threads++
	id := starterThread
	if e.threads > 1 {
		id = "starter" + itoa(e.threads)
		if _, ok := e.srv.posts[id]; !ok {
			e.srv.posts[id] = &model.Post{Id: id, UserId: "alice", ChannelId: starterChannel, Message: "the window thread"}
		}
	}
	return id
}

func (e *trigEnv) request(user string, values map[string]string) *httptest.ResponseRecorder {
	body := map[string]any{"thread": e.newThread()}
	if values != nil {
		body["values"] = values
	}
	return e.do("POST", "/api/v1/playbooks/"+e.name+"/runs", user, body)
}

var okValues = map[string]string{"HOST": "host-a", "TAG": "v2"}

// requested makes a request that must pass and returns the run's id.
func (e *trigEnv) requested(user string, values map[string]string) string {
	e.t.Helper()
	w := e.request(user, values)
	if w.Code != http.StatusCreated {
		e.t.Fatalf("request: %d %s", w.Code, w.Body.String())
	}
	return decode(e.t, w)["run"].(string)
}

func (e *trigEnv) run(id string) Run {
	e.t.Helper()
	r, err := e.p.store.Run(id)
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

func (e *trigEnv) evs(id string) []string {
	e.t.Helper()
	evs, err := e.p.store.RunEvents(id)
	if err != nil {
		e.t.Fatal(err)
	}
	out := make([]string, len(evs))
	for i, x := range evs {
		out[i] = x.Ev
	}
	return out
}

func (e *trigEnv) lastCard() (string, CardOrder) {
	e.t.Helper()
	if len(e.cards.order) == 0 {
		e.t.Fatal("no go card was ordered")
	}
	id := e.cards.order[len(e.cards.order)-1]
	return id, e.cards.orders[id]
}

// pressGo presses the latest go card of the run as `user` (the edge writes the record; the plugin reads it from its hook).
func (e *trigEnv) pressGo(runID, user, answer string) {
	e.t.Helper()
	run := e.run(runID)
	id, o := e.lastCard()
	line := o.Spec["commands"].([]string)[0]
	card := e.srv.posts[id]
	rec := e.press(card, pressOpts{user: user, answer: answer, requester: "pbot", id: o.ID, block: []any{line}})
	if e.inCard {
		e.p.MessageHasBeenUpdated(nil, card, nil)
	} else {
		e.p.MessageHasBeenPosted(nil, rec)
	}
	_ = run
}

func (e *trigEnv) said(substr string) bool {
	for _, p := range e.srv.sent {
		if strings.Contains(p.Message, substr) {
			return true
		}
	}
	return false
}

func goodConcept(e *trigEnv, headers string) {
	e.shareConcept(headers, "")
	if w := e.giveStanding("alice"); w.Code != http.StatusCreated {
		e.t.Fatalf("standing: %d %s", w.Code, w.Body.String())
	}
}

// shareRoll shares the rollout concept with the given autorun limit, an optional `go:` line of the block (empty — none) and the
// plan headers, then gives the standing agreement as alice.
func shareRoll(e *trigEnv, limit, goLine, headers string) {
	e.t.Helper()
	concept := strings.Replace(fmt.Sprintf(rollConcept, headers, ""), "limit:  3 per 1d", "limit:  "+limit, 1)
	if goLine != "" {
		concept = strings.Replace(concept, "  limit:  "+limit+"\n", "  limit:  "+limit+"\n  go:     "+goLine+"\n", 1)
	}
	e.shareConceptText(concept, "HOST=host-a\nTAG=v1\n")
	if w := e.giveStanding("alice"); w.Code != http.StatusCreated {
		e.t.Fatalf("standing: %d %s", w.Code, w.Body.String())
	}
}

// ── Decision 18: a request, and a role's autorun ──────────────────────────────────────────────────────────────────────────

func TestRequestARoleRequestsARollout(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "Lock: prod")
	w := e.request("bot-alice", okValues)
	m := decode(t, w)
	if w.Code != http.StatusCreated || m["state"] != "requested" || m["waiting"] != "go" || !strings.Contains(m["message"].(string), "waiting for go; the first actor is told at go") {
		t.Fatalf("request: %d %v", w.Code, m)
	}
	run := e.run(m["run"].(string))
	if run.Authority != AuthorityPlugin || run.Phase != PhaseRequested || run.Version != 1 || run.Trigger != "autorun" || run.RequestedBy != "alice-builder" ||
		run.Values["TAG"] != "v2" || run.Lock != "prod" || run.Digest != e.digest || run.Thread != starterThread || run.Channel != starterChannel || run.GoCard == "" {
		t.Fatalf("the run: %+v", run)
	}
	if got := e.evs(run.ID); strings.Join(got, ",") != "run-requested,go-ordered" {
		t.Fatalf("events: %v", got)
	}
	_, o := e.lastCard()
	if strings.Join(o.To, ",") != "alice,carol" || o.Root != run.Thread || o.Channel != "chan-runs" {
		t.Fatalf("the card is for the approvers, in the run's thread: %+v", o)
	}
	line := o.Spec["commands"].([]string)[0]
	rc, rerr := e.p.runCtxOf(run)
	if rerr != nil || !strings.HasPrefix(line, goLine(run.ID, "roll", 1, e.digest, okValues)) || line != goBlock(run, rc) || !strings.Contains(o.Spec["do"].(string), run.ID) {
		t.Fatalf("the card names the run, the version, the digest and the values: %v", o.Spec)
	}
	// the page of the run reads it as requested, not as running
	if v := decode(t, e.do("GET", "/api/v1/runs/"+run.ID, "bob", nil)); v["state"] != "requested" {
		t.Fatalf("state: %v", v["state"])
	}
}

func TestRequestAPersonStartsOnlyAsAnApprover(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	for _, c := range []struct{ user, why string }{
		{"mallory", "only an approver may press Start"},           // a person who is not an approver
		{"bot-alice2", "no autorun block of roll lists in `by:`"}, // a bot of a role that is not listed
		{"bot-bob", "no autorun block of roll lists"},
		{"pbot", "the plugin's own bot asks for no run"},
	} {
		w := e.request(c.user, okValues)
		if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), c.why) {
			t.Errorf("%s: %d %s, want 403 with %q", c.user, w.Code, w.Body.String(), c.why)
		}
	}
	if runs, _ := e.p.store.Runs("roll", 0); len(runs) != 0 {
		t.Fatalf("a refused request creates nothing: %d runs", len(runs))
	}
	if w := e.request("alice", okValues); w.Code != http.StatusCreated || decode(t, w)["state"] != "requested" {
		t.Fatalf("an approver who is a person asks: %d %s", w.Code, w.Body.String())
	}
	if w := e.do("POST", "/api/v1/playbooks/roll/runs", "", map[string]any{}); w.Code != 401 {
		t.Fatalf("no account: %d", w.Code)
	}
	if w := e.do("POST", "/api/v1/playbooks/nothere/runs", "alice", map[string]any{"thread": starterThread}); w.Code != 404 {
		t.Fatalf("no playbook: %d", w.Code)
	}
}

func TestRequestTheLabelIsTheServersToDecide(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	w := e.do("POST", "/api/v1/playbooks/roll/runs", "alice", map[string]any{"values": okValues, "trigger": "autorun", "thread": starterThread})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("a person's request that calls itself autorun: %d %s", w.Code, w.Body.String())
	}
	if w := e.do("POST", "/api/v1/playbooks/roll/runs", "alice", map[string]any{"values": okValues, "trigger": "button", "thread": starterThread}); w.Code != http.StatusCreated {
		t.Fatalf("the label that agrees: %d %s", w.Code, w.Body.String())
	}
}

func TestRequestOutsideTheBoundsOrNotListed(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	for name, values := range map[string]map[string]string{
		"a value outside its list":    {"HOST": "host-c", "TAG": "v1"},
		"a value that does not match": {"HOST": "host-a", "TAG": "latest"},
		"a value nobody bounded":      {"HOST": "host-a", "TAG": "v1", "EXTRA": "x"},
		"a value that is missing":     {"HOST": "host-a"},
		"a shell in a value":          {"HOST": "host-a", "TAG": "v1; rm"},
	} {
		w := e.request("bot-alice", values)
		if w.Code != http.StatusConflict {
			t.Errorf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}
	if w := e.request("bot-alice", map[string]string{"HOST": "host-c", "TAG": "v1"}); !strings.Contains(w.Body.String(), "out of bounds: HOST=host-c is not in (host-a, host-b)") {
		t.Fatalf("the reason is named: %s", w.Body.String())
	}
	if runs, _ := e.p.store.Runs("roll", 0); len(runs) != 0 {
		t.Fatalf("a request that is itself invalid creates nothing: %d runs", len(runs))
	}
	if len(e.cards.order) != 0 {
		t.Fatal("and orders no card")
	}
}

func TestRequestTheLimitOfAutorunHolds(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	for i := 0; i < 3; i++ {
		id := e.requested("bot-alice", okValues)
		e.pressGo(id, "alice", "yes")
	}
	w := e.request("bot-alice", okValues)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "limit 3 per 1d reached (3 took place in the window)") {
		t.Fatalf("the fourth: %d %s", w.Code, w.Body.String())
	}
	if w := e.request("alice", okValues); w.Code != http.StatusCreated {
		t.Fatalf("a person's Start is not an autorun: %d %s", w.Code, w.Body.String())
	}
}

func TestRequestStartForAPlanWithNoAutorunBlockTakesNoValues(t *testing.T) {
	e := newTrigEnv(t)
	e.sharePlain("", "")
	e.agreeLatest()
	w := e.request("alice", map[string]string{"HOST": "host-a"})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "takes no values from a request") {
		t.Fatalf("values for a plan with no block: %d %s", w.Code, w.Body.String())
	}
	if runs, _ := e.p.store.Runs("roll", 0); len(runs) != 0 {
		t.Fatalf("created %d", len(runs))
	}
	id := e.requested("alice", nil)
	if r := e.run(id); r.Values != nil || r.Phase != PhaseRequested || r.GoCard == "" {
		t.Fatalf("the run is the agreed case as it is, asked for on a card: %+v", r)
	}
	// a bot with no block to be listed in is refused
	if w := e.request("bot-alice", nil); w.Code != http.StatusForbidden {
		t.Fatalf("a bot, no block: %d", w.Code)
	}
}

func TestRequestAnEmptyWindowIsRefusedOnceTheValuesAreIn(t *testing.T) {
	e := newTrigEnv(t)
	concept := strings.Replace(rollConcept, "values: HOST in (host-a, host-b); TAG matches /v[0-9]+/", "values: HOST in (host-a, host-b); TAG matches /v[0-9]+/; FROM matches /[0-9:]+/; TO matches /[0-9:]+/", 1)
	e.shareConceptText(fmt.Sprintf(concept, "", "  not-before: ${FROM} UTC\n  not-after: ${TO} UTC\n"), "HOST=host-a\nTAG=v1\nFROM=03:00\nTO=05:00\n")
	if w := e.giveStanding("alice"); w.Code != http.StatusCreated {
		t.Fatalf("standing: %d %s", w.Code, w.Body.String())
	}
	bad := map[string]string{"HOST": "host-a", "TAG": "v2", "FROM": "05:00", "TO": "05:00"}
	w := e.request("bot-alice", bad)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "empty window") {
		t.Fatalf("not-after not later than not-before: %d %s", w.Code, w.Body.String())
	}
	if w := e.request("bot-alice", map[string]string{"HOST": "host-a", "TAG": "v2", "FROM": "03:00", "TO": "tomorrow"}); w.Code != http.StatusConflict {
		t.Fatalf("a window that is not a time: %d %s", w.Code, w.Body.String())
	}
	good := map[string]string{"HOST": "host-a", "TAG": "v2", "FROM": "03:00", "TO": "05:00"}
	id := e.requested("bot-alice", good)
	steps, _, err := e.p.runPlan(e.run(id))
	if err != nil || steps[0]["not_before"] != "03:00 UTC" || steps[0]["not_after"] != "05:00 UTC" {
		t.Fatalf("a window is carried by the step of the run: %v %v", steps, err)
	}
}

func (e *trigEnv) shareConceptText(concept, values string) {
	e.t.Helper()
	text, ok := Assemble(concept, values, nil, e.name)
	if !ok {
		e.t.Fatal("the concept does not assemble")
	}
	w := e.do("POST", "/api/v1/playbooks/"+e.name+"/versions", "bot-alice", map[string]any{"text": text, "structure": "{}",
		"files": []map[string]any{file("concept", "plans/roll/plan.md", concept), file("values", "runs/v.env", values)}})
	if w.Code != http.StatusCreated && w.Code != http.StatusOK {
		e.t.Fatalf("share: %d %s", w.Code, w.Body.String())
	}
	e.refresh()
}

func TestRequestAValueMayNotChangeTheStructureOfTheConcept(t *testing.T) {
	e := newTrigEnv(t)
	concept := strings.Replace(rollConcept, "  who:     alice-builder\n  say:     Roll the release", "  who:     ${WHO}\n  say:     Roll the release", 1)
	concept = strings.Replace(concept, "TAG matches /v[0-9]+/", "TAG matches /v[0-9]+/; WHO in (alice-builder, alice-ops)", 1)
	e.shareConceptText(fmt.Sprintf(concept, "", ""), "HOST=host-a\nTAG=v1\nWHO=alice-builder\n")
	if w := e.giveStanding("alice"); w.Code != http.StatusCreated {
		t.Fatalf("standing: %d %s", w.Code, w.Body.String())
	}
	w := e.request("bot-alice", map[string]string{"HOST": "host-a", "TAG": "v2", "WHO": "alice-ops"})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "the run's structure") {
		t.Fatalf("a value that changes who does a step: %d %s", w.Code, w.Body.String())
	}
}

func TestRequestARegexTheServerCannotReadRefusesTheRequestNamingIt(t *testing.T) {
	e := newTrigEnv(t)
	concept := strings.Replace(rollConcept, "TAG matches /v[0-9]+/", "TAG matches /(?=v)v[0-9]+/", 1)
	e.shareConceptText(fmt.Sprintf(concept, "", ""), "HOST=host-a\nTAG=v1\n")
	w := e.request("alice", okValues)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "does not compile") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

// ── Decision 48: the thread a run belongs to is named by its starter ────────────────────────────────────────────────────────

func TestRequestNeedsAThread(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	before := len(e.srv.sent)
	for _, user := range []string{"bot-alice", "alice"} {
		for _, body := range []map[string]any{
			{"values": okValues},
			{"values": okValues, "thread": ""},
			{"values": okValues, "thread": "   "},
		} {
			w := e.do("POST", "/api/v1/playbooks/roll/runs", user, body)
			if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "a run needs a thread") {
				t.Errorf("%s %v: %d %s", user, body, w.Code, w.Body.String())
			}
		}
	}
	if runs, _ := e.p.store.Runs("roll", 0); len(runs) != 0 {
		t.Fatalf("a request with no thread created %d runs", len(runs))
	}
	if len(e.cards.order) != 0 || len(e.srv.sent) != before {
		t.Fatalf("a request with no thread drew %d cards and %d posts", len(e.cards.order), len(e.srv.sent)-before)
	}
}

func TestRequestTheThreadIsAPostOfTheChatWithNoBadCharacters(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	before := len(e.srv.sent)
	for name, thread := range map[string]string{
		"another path":      "../post",
		"a space":           "post 1",
		"a control char":    "post\x01x",
		"a line break":      "post1\ninjected",
		"a delete char":     "post\x7f",
		"markup":            "<script>",
		"too long":          strings.Repeat("a", 65),
		"a link, not an id": "https://chat.example.test/team/pl/abcdefghijklmnopqrstuvwxyz",
	} {
		w := e.do("POST", "/api/v1/playbooks/roll/runs", "alice", map[string]any{"values": okValues, "thread": thread})
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "not a post id") {
			t.Errorf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}
	w := e.do("POST", "/api/v1/playbooks/roll/runs", "alice", map[string]any{"values": okValues, "thread": "nosuchpost"})
	if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "no post") {
		t.Fatalf("a post that is not in the chat: %d %s", w.Code, w.Body.String())
	}
	if runs, _ := e.p.store.Runs("roll", 0); len(runs) != 0 || len(e.cards.order) != 0 || len(e.srv.sent) != before {
		t.Fatalf("a refused thread created %d runs, %d cards, %d posts", len(runs), len(e.cards.order), len(e.srv.sent)-before)
	}
}

func TestRequestAReplyPostNamesItsThreadRootAndTheRunLineIsAReplyThere(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	root := &model.Post{Id: "root1", UserId: "alice", ChannelId: starterChannel, Message: "the window"}
	reply := &model.Post{Id: "reply1", UserId: "alice", RootId: "root1", ChannelId: starterChannel, Message: "a note in the window"}
	e.srv.posts[root.Id], e.srv.posts[reply.Id] = root, reply
	before := len(e.srv.sent)
	w := e.do("POST", "/api/v1/playbooks/roll/runs", "alice", map[string]any{"values": okValues, "thread": "reply1"})
	if w.Code != http.StatusCreated {
		t.Fatalf("request: %d %s", w.Code, w.Body.String())
	}
	id := decode(t, w)["run"].(string)
	run := e.run(id)
	if run.Thread != "root1" || run.Channel != starterChannel {
		t.Fatalf("the run is stored in the root and the channel of the post it was asked into: %+v", run)
	}
	if len(e.srv.sent) != before+1 {
		t.Fatalf("a request makes one post in the thread and no root post: %d -> %d", before, len(e.srv.sent))
	}
	line := e.srv.sent[len(e.srv.sent)-1]
	if line.RootId != "root1" || line.ChannelId != starterChannel || !strings.Contains(line.Message, "▶ Run "+id+" of roll") {
		t.Fatalf("the ▶ Run line is a reply in the starter's thread: %+v", line)
	}
	_, o := e.lastCard()
	if o.Root != "root1" || o.Channel != starterChannel {
		t.Fatalf("the go card is in the starter's thread: %+v", o)
	}
}

func TestRequestTheThreadsChannelComesFromThePostNotRunChannel(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	delete(e.srv.settings, "RunChannel") // the setting is no longer needed for a run
	e.srv.posts["deploy1"] = &model.Post{Id: "deploy1", UserId: "alice", ChannelId: "chan-deploy", Message: "the deploy window"}
	e.srv.members["chan-deploy"] = map[string]bool{"pbot": true}
	before := len(e.srv.sent)
	w := e.do("POST", "/api/v1/playbooks/roll/runs", "alice", map[string]any{"values": okValues, "thread": "deploy1"})
	if w.Code != http.StatusCreated {
		t.Fatalf("request without RunChannel: %d %s", w.Code, w.Body.String())
	}
	id := decode(t, w)["run"].(string)
	run := e.run(id)
	if run.Thread != "deploy1" || run.Channel != "chan-deploy" {
		t.Fatalf("the run takes the thread and the channel of its starter's post: %+v", run)
	}
	line := e.srv.sent[len(e.srv.sent)-1]
	if len(e.srv.sent) != before+1 || line.RootId != "deploy1" || line.ChannelId != "chan-deploy" {
		t.Fatalf("the ▶ Run line is in the channel of the starter's post: %+v", line)
	}
	_, o := e.lastCard()
	if o.Root != "deploy1" || o.Channel != "chan-deploy" {
		t.Fatalf("the go card is in the channel of the starter's post: %+v", o)
	}
}

func TestRequestTheBotMustBeAMemberOfTheThreadsChannelAndTheRootInIt(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	// a post of another channel (another team's channel) where the plugin's bot is not a member
	e.srv.posts["elsewhere1"] = &model.Post{Id: "elsewhere1", UserId: "mallory", ChannelId: "chan-elsewhere", Message: "not for the bot"}
	before := len(e.srv.sent)
	w := e.do("POST", "/api/v1/playbooks/roll/runs", "alice", map[string]any{"values": okValues, "thread": "elsewhere1"})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "not a member") {
		t.Fatalf("another channel: %d %s", w.Code, w.Body.String())
	}
	// a reply post whose root is in another channel than the post itself
	e.srv.posts["cross1"] = &model.Post{Id: "cross1", UserId: "mallory", RootId: rootIn(t, e, "root-other", "chan-elsewhere"), ChannelId: starterChannel, Message: "forged reply"}
	w = e.do("POST", "/api/v1/playbooks/roll/runs", "alice", map[string]any{"values": okValues, "thread": "cross1"})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "same channel") {
		t.Fatalf("a root in another channel: %d %s", w.Code, w.Body.String())
	}
	// a post whose channel the chat server does not know
	delete(e.srv.posts, "elsewhere1")
	e.srv.posts["lost1"] = &model.Post{Id: "lost1", UserId: "mallory", ChannelId: "chan-lost", Message: "a channel gone"}
	e.srv.missing["chan-lost"] = true
	w = e.do("POST", "/api/v1/playbooks/roll/runs", "alice", map[string]any{"values": okValues, "thread": "lost1"})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "channel of the thread post") {
		t.Fatalf("a channel that is not found: %d %s", w.Code, w.Body.String())
	}
	if runs, _ := e.p.store.Runs("roll", 0); len(runs) != 0 || len(e.cards.order) != 0 || len(e.srv.sent) != before {
		t.Fatalf("a refused thread created %d runs, %d cards, %d posts", len(runs), len(e.cards.order), len(e.srv.sent)-before)
	}
}

// rootIn puts a post in the chat and returns its id.
func rootIn(t *testing.T, e *trigEnv, id, channel string) string {
	t.Helper()
	e.srv.posts[id] = &model.Post{Id: id, UserId: "alice", ChannelId: channel, Message: "root"}
	return id
}

func TestRequestThePluginNeverOpensAThreadItself(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	before := len(e.srv.sent)
	id := e.requested("alice", okValues)
	run := e.run(id)
	if run.Thread != starterThread || run.Channel != starterChannel {
		t.Fatalf("the run is in the thread the starter named: %+v", run)
	}
	// every new post is a reply in that thread: there is no root post of the bot's
	if got := len(e.srv.sent) - before; got != 1 {
		t.Fatalf("the request made %d posts, want the one ▶ Run line", got)
	}
	line := e.srv.sent[len(e.srv.sent)-1]
	if line.RootId != starterThread || line.ChannelId != starterChannel || !strings.HasPrefix(line.Message, "▶ Run "+id+" of roll") {
		t.Fatalf("the ▶ Run line is a reply in the starter's thread: %+v", line)
	}
	for _, p := range e.srv.sent[before:] {
		if p.RootId == "" {
			t.Fatalf("the plugin opened a root post of its own: %+v", p)
		}
	}
}

func TestRequestWhenNobodyMayPressTheCardNothingIsCreated(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	e.srv.settings["Confirmers"] = "mallory"
	w := e.request("alice", okValues)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "nobody may press") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

// ── Decision 30: the standing agreement ─────────────────────────────────────────────────────────────────────────────────

func TestStandingTheAgreementIsTheCardsPressAndNoRoleRequestsWithoutIt(t *testing.T) {
	e := newTrigEnv(t)
	e.shareConcept("", "")
	w := e.request("bot-alice", okValues)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "no current standing agreement") || !strings.Contains(w.Body.String(), standingLine("roll", "on", e.conceptDigest())) {
		t.Fatalf("no standing agreement, the card is named: %d %s", w.Code, w.Body.String())
	}
	if w := e.giveStanding("alice"); w.Code != http.StatusCreated || decode(t, w)["standing"] != "active" {
		t.Fatalf("give: %d %s", w.Code, w.Body.String())
	}
	v := decode(t, e.do("GET", "/api/v1/playbooks/roll/standing", "bob", nil))
	if v["status"] != "active" || v["digest"] != e.conceptDigest() || v["has_block"] != true {
		t.Fatalf("the page reads it: %v", v)
	}
	if w := e.request("bot-alice", okValues); w.Code != http.StatusCreated {
		t.Fatalf("with it: %d %s", w.Code, w.Body.String())
	}
}

func TestStandingIsWithdrawnByAMergeThatEditsTheConcept(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	e.requested("bot-alice", okValues)
	e.shareConcept("Go: approvers", "") // the concept is edited: the header is part of it
	w := e.request("bot-alice", okValues)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "no current standing agreement") {
		t.Fatalf("the role asks before the person gives it again: %d %s", w.Code, w.Body.String())
	}
	if v := decode(t, e.do("GET", "/api/v1/playbooks/roll/standing", "bob", nil)); v["status"] != "withdrawn" {
		t.Fatalf("status: %v", v)
	}
	if runs, _ := e.p.store.Runs("roll", 0); len(runs) != 1 {
		t.Fatalf("the refused request created nothing: %d runs", len(runs))
	}
	// a change of the values file alone is not a change of the concept: the standing agreement of version 3 is given again, and a new
	// version that edits only the default values keeps it
	if w := e.giveStanding("alice"); w.Code != http.StatusCreated {
		t.Fatal(w.Body.String())
	}
	concept := fmt.Sprintf(rollConcept, "Go: approvers", "")
	e.shareConceptText(concept, "HOST=host-b\nTAG=v9\n")
	if v := decode(t, e.do("GET", "/api/v1/playbooks/roll/standing", "bob", nil)); v["status"] != "active" {
		t.Fatalf("the defaults are not the concept: %v", v)
	}
}

func TestStandingNeedsAPersonsPressOfAnApproverOnACardThatNamesTheDigest(t *testing.T) {
	e := newTrigEnv(t)
	e.shareConcept("", "")
	for name, w := range map[string]*httptest.ResponseRecorder{
		"a stranger presses":           e.standingRecord("mallory", "on", "yes", e.conceptDigest(), "bot-alice"),
		"a card for another digest":    e.standingRecord("alice", "on", "yes", "0000", "bot-alice"),
		"the answer is no":             e.standingRecord("alice", "on", "no", e.conceptDigest(), "bot-alice"),
		"a person sends it herself":    e.standingRecord("alice", "on", "yes", e.conceptDigest(), "alice"),
		"another person's bot sends":   e.standingRecord("alice", "on", "yes", e.conceptDigest(), "bot-bob"),
		"a card that names off for on": e.do("POST", "/api/v1/playbooks/roll/standing", "bot-alice", map[string]any{"record": "none", "state": "maybe"}),
	} {
		if w.Code < 400 {
			t.Errorf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}
	if v := decode(t, e.do("GET", "/api/v1/playbooks/roll/standing", "bob", nil)); v["status"] != "none" {
		t.Fatalf("nothing was given: %v", v)
	}
	if w := e.giveStanding("alice"); w.Code != http.StatusCreated {
		t.Fatal(w.Body.String())
	}
	if w := e.giveStanding("alice"); w.Code != http.StatusConflict {
		t.Fatalf("given twice: %d %s", w.Code, w.Body.String())
	}
	if w := e.standingRecord("carol", "off", "yes", e.conceptDigest(), "bot-alice"); w.Code != http.StatusOK || decode(t, w)["standing"] != "withdrawn" {
		t.Fatalf("off: %d %s", w.Code, w.Body.String())
	}
	if w := e.request("bot-alice", okValues); w.Code != http.StatusConflict {
		t.Fatalf("withdrawn on a card: %d", w.Code)
	}
}

// ── Decision 18: no agreement for the new version ─────────────────────────────────────────────────────────────────────────

func TestRequestNoAgreementForTheNewVersionTheRunWaitsAndNoCardIsOrdered(t *testing.T) {
	e := newTrigEnv(t)
	e.sharePlain("", "")
	e.agreeLatest()
	e.sharePlain("Go: approvers", "") // version 2: nobody has agreed it
	w := e.request("alice", nil)
	m := decode(t, w)
	if w.Code != http.StatusCreated || m["waiting"] != "agreement" || !strings.Contains(m["waits_for"].(string), "version 2") {
		t.Fatalf("%d %v", w.Code, m)
	}
	id := m["run"].(string)
	if r := e.run(id); r.Phase != PhaseRequested || r.GoCard != "" || r.Version != 2 {
		t.Fatalf("the run waits: %+v", r)
	}
	if len(e.cards.order) != 0 {
		t.Fatal("no go card for a version that has no agreement")
	}
	if !e.said("waits for agreement") || !e.said("@alice") || !e.said("@carol") || !e.said(agreementLine("roll", 2, e.digest)) {
		t.Fatalf("the approvers and the requester are told which part to agree: %v", e.srv.sent[len(e.srv.sent)-1].Message)
	}
	// the agreement comes: the card is ordered, for the version then in force
	e.agreeLatest()
	if r := e.run(id); r.GoCard == "" || r.Version != 2 {
		t.Fatalf("after the agreement the card is ordered: %+v", r)
	}
	if got := e.evs(id); strings.Join(got, ",") != "run-requested,run-pinned,go-ordered" {
		t.Fatalf("events: %v", got)
	}
}

// ── Decision 18: the go card ────────────────────────────────────────────────────────────────────────────────────────────

func TestGoEitherApproverStartsTheRunOnceAndTheSecondPressIsANoOp(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	e.pressGo(id, "carol", "yes")
	r := e.run(id)
	if r.Phase != PhaseRunning || r.GoBy != "carol" || r.GoAt == 0 {
		t.Fatalf("the first press is the go: %+v", r)
	}
	e.pressGo(id, "alice", "yes")
	if got := e.evs(id); strings.Join(got, ",") != "run-requested,go-ordered,go-pressed,run-started" {
		t.Fatalf("one start: %v", got)
	}
	if !e.said("started on the go of @carol") || !e.said("@alice-builder") || !e.said("Roll the release") {
		t.Fatalf("the first actor is mentioned: %v", e.srv.sent[len(e.srv.sent)-1].Message)
	}
	// the owner presses first in another run
	id2 := e.requested("bot-alice", okValues)
	e.pressGo(id2, "alice", "yes")
	if r := e.run(id2); r.GoBy != "alice" || r.Phase != PhaseRunning {
		t.Fatalf("either approver: %+v", r)
	}
}

func TestGoAFirstNoDeclinesAndALaterYesStartsNothing(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	e.pressGo(id, "carol", "no")
	if r := e.run(id); r.Phase != PhaseDeclined || r.GoBy != "carol" {
		t.Fatalf("declined: %+v", r)
	}
	e.pressGo(id, "alice", "yes")
	if r := e.run(id); r.Phase != PhaseDeclined {
		t.Fatalf("a yes after the no: %+v", r)
	}
	if v := decode(t, e.do("GET", "/api/v1/runs/"+id, "bob", nil)); v["state"] != "declined" {
		t.Fatalf("state: %v", v["state"])
	}
	if !e.said("was declined by @carol") {
		t.Fatal("the thread is told")
	}
	// a mark of a run that did not start is refused
	w := e.do("POST", "/api/v1/runs/"+id+"/marks", "bot-alice", map[string]any{"ev": "start", "step": "0100-roll", "sid": "s1"})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "not-started") {
		t.Fatalf("a mark of a declined run: %d %s", w.Code, w.Body.String())
	}
}

func TestGoABotOrAStrangerStartsNothingAndTheRefusalBringsAFreshCard(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	e.pressGo(id, "bot-alice", "yes") // a bot's press
	if r := e.run(id); r.Phase != PhaseRequested {
		t.Fatalf("a bot's press: %+v", r)
	}
	if len(e.cards.order) != 2 || e.cards.closed[0] != e.cards.order[0] || !e.said("That press was not taken: the press was not made by a person") {
		t.Fatalf("answered on the card and a fresh card: %v %v", e.cards.order, e.cards.closed)
	}
	e.pressGo(id, "mallory", "yes") // a person who is not an approver
	if r := e.run(id); r.Phase != PhaseRequested || len(e.cards.order) != 3 {
		t.Fatalf("a stranger: %+v %d", r, len(e.cards.order))
	}
	e.pressGo(id, "alice", "yes")
	if r := e.run(id); r.Phase != PhaseRunning || r.GoBy != "alice" {
		t.Fatalf("an approver on the fresh card: %+v", r)
	}
}

func TestGoAtMostThreeFreshCardsThenTheRequesterIsToldInTheThread(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	for i := 0; i < 5; i++ {
		e.pressGo(id, "mallory", "yes")
	}
	if len(e.cards.order) != 1+maxFreshGoCards {
		t.Fatalf("cards: %d", len(e.cards.order))
	}
	inThread := 0
	for _, p := range e.srv.sent {
		if p.RootId == e.run(id).Thread && strings.Contains(p.Message, "That press was not taken") {
			inThread++
		}
	}
	if inThread != maxFreshGoCards {
		t.Fatalf("a refusal past the limit posts nothing into the thread: %d answers there", inThread)
	}
	told := false
	for _, p := range e.srv.sent {
		told = told || p.RootId == e.run(id).Thread && strings.Contains(p.Message, "No more cards")
	}
	if !told {
		t.Fatal("the requester is told, in the thread")
	}
}

func TestGoAnApproverOutsideTheConfirmersIsNotAddressed(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	e.srv.settings["Confirmers"] = "alice"
	id := e.requested("bot-alice", okValues)
	if _, o := e.lastCard(); strings.Join(o.To, ",") != "alice" {
		t.Fatalf("the card is for the approvers that are confirmers: %v", o.To)
	}
	e.pressGo(id, "carol", "yes") // the edge took no press from him; one that reaches the plugin is refused all the same
	if r := e.run(id); r.Phase != PhaseRequested || len(e.cards.order) != 2 {
		t.Fatalf("%+v %d", r, len(e.cards.order))
	}
}

func TestGoTheCardMustBeTheOneTheRunOrdered(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	card, o := e.lastCard()
	line := o.Spec["commands"].([]string)[0]
	base := e.srv.posts[card]
	for name, mut := range map[string]func(*pressOpts){
		"another command block": func(o *pressOpts) { o.block = []any{strings.Replace(line, "values ", "values x", 1)} },
		"a card edited after":   func(o *pressOpts) { o.hash = "0000" },
		"another asker":         func(o *pressOpts) { o.requester = "bot-alice" },
	} {
		po := pressOpts{user: "alice", requester: "pbot", id: o.ID, block: []any{line}}
		mut(&po)
		rec := e.press(base, po)
		e.p.MessageHasBeenPosted(nil, rec)
		if r := e.run(id); r.Phase != PhaseRequested {
			t.Fatalf("%s: %+v", name, r)
		}
		if len(e.cards.order) > 0 {
			card, o = e.lastCard()
			base, line = e.srv.posts[card], o.Spec["commands"].([]string)[0]
		}
	}
	// a press on a post that is not a go card is none of the plugin's business
	e.p.MessageHasBeenPosted(nil, &model.Post{Id: "x", UserId: "edge", Props: model.StringInterface{"aimost_press": map[string]any{"post": "elsewhere"}}})
}

func TestGoTheAgreementMovedTheCardIsStaleAndNothingStarted(t *testing.T) {
	e := newTrigEnv(t)
	e.sharePlain("", "")
	e.agreeLatest()
	id := e.requested("alice", nil)
	first := e.run(id).GoCard
	e.sharePlain("Go: approvers", "") // version 2
	e.agreeLatest()
	e.pressGo(id, "carol", "yes") // on the card of version 1
	r := e.run(id)
	if r.Phase != PhaseRequested || r.Version != 2 || r.GoCard == "" || r.GoCard == first {
		t.Fatalf("stale, re-pinned, a fresh card for version 2: %+v", r)
	}
	if len(e.cards.closed) == 0 || e.cards.closed[0] != first || !e.said("was not started: version 2") {
		t.Fatalf("the old card is closed as stale: %v", e.cards.closed)
	}
	_, o := e.lastCard()
	if !strings.Contains(o.Spec["do"].(string), "version 2") {
		t.Fatalf("the fresh card names the new version: %v", o.Spec["do"])
	}
	if got := e.evs(id); !strings.Contains(strings.Join(got, ","), "go-stale") {
		t.Fatalf("events: %v", got)
	}
	e.pressGo(id, "carol", "yes")
	if r := e.run(id); r.Phase != PhaseRunning || r.Version != 2 {
		t.Fatalf("the fresh card starts it: %+v", r)
	}
}

func TestGoTheAgreementMovedAndTheNewVersionIsNotAgreedNoFreshCardIsOrdered(t *testing.T) {
	e := newTrigEnv(t)
	e.sharePlain("", "")
	e.agreeLatest()
	id := e.requested("alice", nil)
	e.sharePlain("Go: approvers", "") // version 2, not agreed
	e.pressGo(id, "carol", "yes")
	r := e.run(id)
	if r.Phase != PhaseRequested || r.GoCard != "" || len(e.cards.order) != 1 {
		t.Fatalf("the run waits for agreement: %+v cards %d", r, len(e.cards.order))
	}
	if !e.said("waits for agreement") {
		t.Fatal("the approvers are told")
	}
	e.agreeLatest()
	if r := e.run(id); r.GoCard == "" || len(e.cards.order) != 2 {
		t.Fatalf("a card when the agreement is current: %+v", r)
	}
}

func TestGoTheValuesThatLeftTheBoundsOfANewVersionDeclineTheRun(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	narrow := strings.Replace(rollConcept, "HOST in (host-a, host-b)", "HOST in (host-b)", 1)
	e.shareConceptText(fmt.Sprintf(narrow, "", ""), "HOST=host-b\nTAG=v1\n")
	if w := e.giveStanding("alice"); w.Code != http.StatusCreated {
		t.Fatal(w.Body.String())
	}
	e.pressGo(id, "carol", "yes")
	if r := e.run(id); r.Phase != PhaseDeclined || !e.said("was declined") {
		t.Fatalf("%+v", r)
	}
}

func TestGoTheEdgeCannotDrawTheCardTheRunStaysAndTheThreadSaysWhy(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	e.cards.fail = fmt.Errorf("the edge refused: the caller is not a member of the request's place")
	w := e.request("bot-alice", okValues)
	m := decode(t, w)
	if w.Code != http.StatusCreated || !strings.Contains(m["message"].(string), "could not be drawn") || !e.said("The go card could not be drawn") {
		t.Fatalf("%d %v", w.Code, m)
	}
	if r := e.run(m["run"].(string)); r.Phase != PhaseRequested || r.GoCard != "" {
		t.Fatalf("%+v", r)
	}
}

func TestGoNoneStartsAtOnceAndAsksNoOne(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "Go: none")
	w := e.request("bot-alice", okValues)
	m := decode(t, w)
	if w.Code != http.StatusCreated || m["state"] != "running" || len(e.cards.order) != 0 {
		t.Fatalf("%d %v cards %d", w.Code, m, len(e.cards.order))
	}
	if got := e.evs(m["run"].(string)); strings.Join(got, ",") != "run-requested,go-pressed,run-started" || !e.said("@alice-builder") {
		t.Fatalf("%v", got)
	}
	if evs, _ := e.p.store.RunEvents(m["run"].(string)); len(evs) < 2 || evs[1].Ev != "go-pressed" || evs[1].Why != "no go card (Go: none)" {
		t.Fatalf("the journal says why no card was pressed: %+v", evs)
	}
}

func TestAutorunGoNoneStartsAtOnceAndAsksNoOne(t *testing.T) {
	e := newTrigEnv(t)
	shareRoll(e, "none", "none", "")
	w := e.request("bot-alice", okValues)
	m := decode(t, w)
	if w.Code != http.StatusCreated || m["state"] != "running" || m["go"] != "none" || m["waiting"] != "" ||
		!strings.Contains(m["message"].(string), "(autorun go: none)") || len(e.cards.order) != 0 {
		t.Fatalf("%d %v cards %d", w.Code, m, len(e.cards.order))
	}
	id := m["run"].(string)
	if r := e.run(id); r.Phase != PhaseRunning || r.GoCard != "" || r.Trigger != "autorun" {
		t.Fatalf("the run: %+v", r)
	}
	if got := e.evs(id); strings.Join(got, ",") != "run-requested,go-pressed,run-started" || !e.said("@alice-builder") {
		t.Fatalf("events %v", got)
	}
}

func TestAutorunGoNoneWithALockQueuesTheSecond(t *testing.T) {
	e := newTrigEnv(t)
	shareRoll(e, "none", "none", "Lock: prod")
	a := e.requested("bot-alice", okValues)
	b := e.requested("bot-alice", okValues)
	if e.run(a).Phase != PhaseRunning || e.run(b).Phase != PhaseQueued {
		t.Fatalf("%s %s", e.run(a).Phase, e.run(b).Phase)
	}
	if got := e.evs(b); strings.Join(got, ",") != "run-requested,go-pressed,run-queued" {
		t.Fatalf("%v", got)
	}
	if len(e.cards.order) != 0 {
		t.Fatalf("cards %d", len(e.cards.order))
	}
}

func TestAutorunGoNoneAsksNobodySoNoConfirmerIsNeeded(t *testing.T) {
	e := newTrigEnv(t)
	shareRoll(e, "none", "none", "")
	e.srv.settings["Confirmers"] = "mallory"
	if w := e.request("bot-alice", okValues); w.Code != http.StatusCreated || decode(t, w)["state"] != "running" {
		t.Fatalf("the role's run needs no press, so no confirmer: %d %s", w.Code, w.Body.String())
	}
	if w := e.request("alice", okValues); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "nobody may press") {
		t.Fatalf("a person's Start still needs a go card: %d %s", w.Code, w.Body.String())
	}
	if len(e.cards.order) != 0 {
		t.Fatalf("cards %d", len(e.cards.order))
	}
}

func TestAutorunGoNoneDoesNotCoverAPersonsStart(t *testing.T) {
	e := newTrigEnv(t)
	shareRoll(e, "3 per 1d", "none", "")
	w := e.request("alice", okValues)
	m := decode(t, w)
	if w.Code != http.StatusCreated || m["state"] != "requested" || m["waiting"] != "go" || m["go"] != "approvers" || len(e.cards.order) != 1 {
		t.Fatalf("%d %v cards %d", w.Code, m, len(e.cards.order))
	}
	if r := e.run(m["run"].(string)); r.Trigger != "button" || r.Phase != PhaseRequested || r.GoCard == "" {
		t.Fatalf("the person's run waits for a go card: %+v", r)
	}
}

func TestAutorunGoNoneStillNeedsAStandingAgreement(t *testing.T) {
	e := newTrigEnv(t)
	concept := strings.Replace(rollConcept, "limit:  3 per 1d", "limit:  none\n  go:     none", 1)
	e.shareConceptText(fmt.Sprintf(concept, "", ""), "HOST=host-a\nTAG=v1\n")
	w := e.request("bot-alice", okValues)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "no current standing agreement") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if runs, _ := e.p.store.Runs("roll", 0); len(runs) != 0 || len(e.cards.order) != 0 {
		t.Fatalf("runs %d cards %d", len(runs), len(e.cards.order))
	}
}

func TestRequestNoLimitLetsEveryAutorunRunThrough(t *testing.T) {
	e := newTrigEnv(t)
	shareRoll(e, "none", "", "")
	seen := map[string]bool{}
	for i := 0; i < 7; i++ {
		id := e.requested("bot-alice", okValues)
		if seen[id] {
			t.Fatalf("the same run twice: %s", id)
		}
		seen[id] = true
	}
	if len(e.cards.order) != 7 {
		t.Fatalf("every run asks for its go card: %d cards", len(e.cards.order))
	}
}

func TestRequestALimitOfOneStillRefusesTheSecond(t *testing.T) {
	e := newTrigEnv(t)
	shareRoll(e, "1 per 1d", "", "")
	id := e.requested("bot-alice", okValues)
	e.pressGo(id, "alice", "yes")
	w := e.request("bot-alice", okValues)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "limit 1 per 1d reached (1 took place in the window)") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestRequestLimitDoesNotCountARequestWaitingForGo(t *testing.T) {
	e := newTrigEnv(t)
	shareRoll(e, "1 per 1d", "", "")
	ids := []string{e.requested("bot-alice", okValues), e.requested("bot-alice", okValues)}
	for _, id := range ids {
		if r := e.run(id); r.Phase != PhaseRequested || r.GoAt != 0 {
			t.Fatalf("the run asks, it has not begun: %+v", r)
		}
	}
	if len(e.cards.order) != 2 {
		t.Fatalf("every request asks for its go card: %d cards", len(e.cards.order))
	}
}

func TestRequestLimitCountsARunOnceItsGoIsPressed(t *testing.T) {
	e := newTrigEnv(t)
	shareRoll(e, "1 per 1d", "", "")
	id := e.requested("bot-alice", okValues)
	e.pressGo(id, "alice", "yes")
	if r := e.run(id); r.Phase != PhaseRunning || r.GoAt == 0 {
		t.Fatalf("the go began the run: %+v", r)
	}
	w := e.request("bot-alice", okValues)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "limit 1 per 1d reached (1 took place in the window)") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestRequestLimitDoesNotCountDeclinedLapsedWithdrawn(t *testing.T) {
	e := newTrigEnv(t)
	shareRoll(e, "1 per 1d", "", "Go within: 1m")
	// a run that was declined: its GoAt is set by the decision, and it is not a run that took place
	id1 := e.requested("bot-alice", okValues)
	e.pressGo(id1, "alice", "no")
	if r := e.run(id1); r.Phase != PhaseDeclined || r.GoAt == 0 {
		t.Fatalf("the decline keeps its GoAt: %+v", r)
	}
	id2 := e.requested("bot-alice", okValues)
	// a go card that lapses: nobody pressed its go, so its GoAt stays 0
	e.advance(2 * time.Minute)
	e.p.Tick()
	if r := e.run(id2); r.Phase != PhaseLapsed || r.GoAt != 0 {
		t.Fatalf("the run lapsed without a go: %+v", r)
	}
	id3 := e.requested("bot-alice", okValues)
	// a run the bot that asked withdraws before its go
	if w := e.withdraw(id3, "bot-alice", "retry"); w.Code != http.StatusOK {
		t.Fatalf("withdraw: %d %s", w.Code, w.Body.String())
	}
	if r := e.run(id3); r.Phase != PhaseCancelled || r.GoAt != 0 {
		t.Fatalf("the queued request was withdrawn before its go: %+v", r)
	}
	id4 := e.requested("bot-alice", okValues)
	if runs, _ := e.p.store.Runs("roll", 0); len(runs) != 4 {
		t.Fatalf("all four runs were made, ids %s %s %s %s: %d", id1, id2, id3, id4, len(runs))
	}
}

func TestRequestLimitCountsARunStartedByGoNone(t *testing.T) {
	e := newTrigEnv(t)
	shareRoll(e, "1 per 1d", "none", "")
	id := e.requested("bot-alice", okValues)
	if r := e.run(id); r.Phase != PhaseRunning || r.GoAt == 0 {
		t.Fatalf("go: none begins the run at once: %+v", r)
	}
	w := e.request("bot-alice", okValues)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "limit 1 per 1d reached (1 took place in the window)") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestStandingViewNamesGoNoneAndTheLimit(t *testing.T) {
	e := newTrigEnv(t)
	shareRoll(e, "none", "none", "")
	v := decode(t, e.do("GET", "/api/v1/playbooks/roll/standing", "bob", nil))
	if v["go"] != "none" || v["limit"] != "none" {
		t.Fatalf("view: %v", v)
	}
	e2 := newTrigEnv(t)
	e2.shareConcept("", "")
	v2 := decode(t, e2.do("GET", "/api/v1/playbooks/roll/standing", "bob", nil))
	if v2["limit"] != "3 per 1d" || v2["go"] != nil {
		t.Fatalf("ordinary view: %v", v2)
	}
}

func TestGoThePressInTheCardsOwnListIsReadToo(t *testing.T) {
	pressInCard = true
	defer func() { pressInCard = false }()
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	e.pressGo(id, "carol", "yes")
	if r := e.run(id); r.Phase != PhaseRunning || r.GoBy != "carol" {
		t.Fatalf("%+v", r)
	}
	e.pressGo(id, "alice", "yes") // read again: the entry is known
	if got := e.evs(id); strings.Join(got, ",") != "run-requested,go-ordered,go-pressed,run-started" {
		t.Fatalf("%v", got)
	}
}

// ── Decision 21: the queue ──────────────────────────────────────────────────────────────────────────────────────────────

// finish makes the run's one step done as its actor, which ends the run.
func (e *trigEnv) finish(id string) {
	e.t.Helper()
	for _, b := range []map[string]any{{"ev": "start", "step": "0100-roll", "sid": "s1"}, {"ev": "done", "step": "0100-roll", "sid": "s1", "proof": "`check` exits 0"}} {
		if w := e.do("POST", "/api/v1/runs/"+id+"/marks", "bot-alice", b); w.Code != http.StatusOK {
			e.t.Fatalf("%v: %d %s", b["ev"], w.Code, w.Body.String())
		}
	}
}

func TestLockASecondRolloutWithNoGoWaitsInTheQueueAndStartsWhenTheFirstIsFinal(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "Go: none\nLock: prod")
	a := e.requested("bot-alice", okValues)
	b := e.requested("bot-alice", okValues)
	c := e.requested("bot-alice", okValues)
	if e.run(a).Phase != PhaseRunning || e.run(b).Phase != PhaseQueued || e.run(c).Phase != PhaseQueued {
		t.Fatalf("%s %s %s", e.run(a).Phase, e.run(b).Phase, e.run(c).Phase)
	}
	if got := e.evs(b); strings.Join(got, ",") != "run-requested,go-pressed,run-queued" {
		t.Fatalf("%v", got)
	}
	if w := e.do("POST", "/api/v1/runs/"+b+"/marks", "bot-alice", map[string]any{"ev": "start", "step": "0100-roll", "sid": "s2"}); w.Code != http.StatusConflict {
		t.Fatalf("no step of a queued run starts: %d %s", w.Code, w.Body.String())
	}
	if v := decode(t, e.do("GET", "/api/v1/runs/"+c, "bob", nil)); v["queue_position"] != 2.0 || v["queue_length"] != 2.0 {
		t.Fatalf("position 2 of 2 for prod: %v", v)
	}
	list := e.do("GET", "/api/v1/playbooks/roll/runs", "bob", nil).Body.String()
	if !strings.Contains(list, `"queue_position":1`) {
		t.Fatalf("the list says it too: %s", list)
	}
	e.finish(a)
	if e.run(b).Phase != PhaseRunning || e.run(c).Phase != PhaseQueued {
		t.Fatalf("in the order of the requests: %s %s", e.run(b).Phase, e.run(c).Phase)
	}
	e.finish(b)
	if e.run(c).Phase != PhaseRunning {
		t.Fatalf("c: %s", e.run(c).Phase)
	}
	if v := decode(t, e.do("GET", "/api/v1/runs/"+c, "bob", nil)); v["lock"] != "prod" || v["state"] != "running" || v["status"] != "agreed" {
		t.Fatalf("%v", v)
	}
}

func TestLockASecondRolloutBehindItsGoStartsInTheOrderOfThePresses(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "Lock: prod")
	a := e.requested("bot-alice", okValues)
	b := e.requested("bot-alice", okValues)
	c := e.requested("bot-alice", okValues)
	cards := map[string]string{} // run -> its card
	for _, id := range []string{a, b, c} {
		cards[id] = e.run(id).GoCard
	}
	press := func(id, user string) {
		e.cards.order = append(e.cards.order[:0:0], cards[id])
		e.pressGo(id, user, "yes")
	}
	press(a, "alice")
	press(c, "carol") // c is pressed before b
	press(b, "alice")
	if e.run(a).Phase != PhaseRunning || e.run(c).Phase != PhaseQueued || e.run(b).Phase != PhaseQueued {
		t.Fatalf("%s %s %s", e.run(a).Phase, e.run(b).Phase, e.run(c).Phase)
	}
	if !e.said("Run " + c + " waits for the lock prod") {
		t.Fatal("the thread is told")
	}
	e.finish(a)
	if e.run(c).Phase != PhaseRunning || e.run(b).Phase != PhaseQueued {
		t.Fatalf("the order of the presses: c %s, b %s", e.run(c).Phase, e.run(b).Phase)
	}
}

func TestLockTheQueueRechecksTheAgreementAtTheStart(t *testing.T) {
	e := newTrigEnv(t)
	e.sharePlain("Go: none\nLock: prod", "")
	e.agreeLatest()
	a := e.requested("alice", nil)
	b := e.requested("alice", nil)
	if e.run(a).Phase != PhaseRunning || e.run(b).Phase != PhaseQueued {
		t.Fatalf("%s %s", e.run(a).Phase, e.run(b).Phase)
	}
	e.sharePlain("Go: none\nLock: prod\nNight: go", "") // version 2: the agreement of version 1 ended with it, nobody agreed version 2
	// the lock is freed the way the first run's end frees it (its marks are refused now: its agreement ended)
	if _, _, err := e.p.store.Transit(a, "prod", 1, func(ctx TransitCtx) (Transition, error) {
		next := ctx.Run
		next.Phase = "finished"
		return Transition{Next: &next}, nil
	}); err != nil {
		t.Fatal(err)
	}
	e.p.promote("prod")
	r := e.run(b)
	if r.Phase != PhaseRequested || r.GoCard != "" {
		t.Fatalf("the agreement is no longer current: back to requested: %+v", r)
	}
	if !e.said("no longer current") {
		t.Fatal("the approvers are told")
	}
	if got := e.evs(b); !strings.Contains(strings.Join(got, ","), "run-unqueued") {
		t.Fatalf("%v", got)
	}
	e.agreeLatest() // the agreement is current again: Go none starts it at once, the lock is free
	if r := e.run(b); r.Phase != PhaseRunning || r.Version != 2 {
		t.Fatalf("%+v", r)
	}
}

func TestLockAdoptionIsRefusedIntoAHeldLock(t *testing.T) {
	e := newTrigEnv(t)
	e.sharePlain("Go: none\nLock: prod", "")
	e.agreeLatest()
	a := e.requested("alice", nil)
	if e.run(a).Phase != PhaseRunning {
		t.Fatal("not running")
	}
	// a local run of the same plan, mirrored: the tool asks to adopt it
	body := map[string]any{"version": 1, "events": []map[string]any{ev(0, "notified", "")}}
	if w := e.do("POST", "/api/v1/playbooks/roll/runs/run-local-1/events", "bot-alice", body); w.Code != 200 {
		t.Fatalf("mirror: %d %s", w.Code, w.Body.String())
	}
	adopt := map[string]any{"fold": map[string]any{"agreed_sha": e.digest, "marks": map[string]string{"0100-roll": "wait"}}}
	w := e.do("POST", "/api/v1/runs/run-local-1/adopt", "bot-alice", adopt)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "lock-held") || !strings.Contains(w.Body.String(), a) {
		t.Fatalf("adoption into a held lock names the holder: %d %s", w.Code, w.Body.String())
	}
	if r := e.run("run-local-1"); r.Authority != AuthorityMirror {
		t.Fatalf("the local journal still decides: %+v", r)
	}
	e.finish(a)
	w = e.do("POST", "/api/v1/runs/run-local-1/adopt", "bot-alice", adopt)
	if w.Code != http.StatusOK || e.run("run-local-1").Authority != AuthorityPlugin || e.run("run-local-1").Lock != "prod" {
		t.Fatalf("adopted once the lock is free: %d %s", w.Code, w.Body.String())
	}
	// the adopted run holds the lock now
	b := e.requested("alice", nil)
	if e.run(b).Phase != PhaseQueued {
		t.Fatalf("an adopted run holds the lock: %s", e.run(b).Phase)
	}
}

// ── the edge's own protocol ─────────────────────────────────────────────────────────────────────────────────────────────────

func TestTheEdgeOrdererPostsARequestIntoItsDirectMessageAndCallsTheCommand(t *testing.T) {
	e := newTrigEnv(t)
	e.p.cards = nil
	var asked *model.CommandArgs
	e.srv.slash = func(args *model.CommandArgs) (*model.CommandResponse, error) {
		asked = args
		return &model.CommandResponse{Text: "card c1"}, nil
	}
	card, err := e.p.orderer().Order(CardOrder{Channel: "chan-runs", Root: "root1", TeamID: "team1", ID: "0123abcd", Spec: map[string]any{"do": "x"}, To: []string{"alice"}, Mention: []string{"alice"}})
	if err != nil || card != "c1" {
		t.Fatalf("%q %v", card, err)
	}
	if asked == nil || asked.UserId != "pbot" || asked.TeamId != "team1" || !strings.HasPrefix(asked.Command, "/agent card post") || asked.ChannelId != "dm-pbot-edge" {
		t.Fatalf("the command: %+v", asked)
	}
	req := e.srv.sent[0]
	body := mapProp(req, "aimost_card_request")
	place, _ := body["place"].(map[string]any)
	if req.ChannelId != "dm-pbot-edge" || body["kind"] != "confirm" || body["id"] != "0123abcd" || place["channel_id"] != "chan-runs" || place["root_id"] != "root1" {
		t.Fatalf("the request: %+v %v", req, body)
	}
	if _, still := e.srv.posts[req.Id]; still {
		t.Fatal("the request is deleted after the answer")
	}
	e.srv.slash = func(args *model.CommandArgs) (*model.CommandResponse, error) {
		return &model.CommandResponse{Text: "refused: the description does not pass"}, nil
	}
	if _, err := e.p.orderer().Order(CardOrder{Channel: "c", ID: "0123abcd"}); err == nil || !strings.Contains(err.Error(), "the edge refused: the description does not pass") {
		t.Fatalf("%v", err)
	}
	e.srv.slash = nil
	if _, err := e.p.orderer().Order(CardOrder{Channel: "c", ID: "0123abcd"}); err == nil || !strings.Contains(err.Error(), "did not answer") {
		t.Fatalf("%v", err)
	}
	e.srv.slash = func(args *model.CommandArgs) (*model.CommandResponse, error) {
		asked = args
		return &model.CommandResponse{Text: "card card9"}, nil
	}
	if err := e.p.orderer().Close("card9"); err != nil || mapProp(e.srv.sent[len(e.srv.sent)-1], "aimost_card_request")["kind"] != "close" {
		t.Fatalf("close: %v", err)
	}
}

func TestClipNeverCutsInsideACharacter(t *testing.T) {
	if got := clip("ab—cd", 3); got != "ab" {
		t.Fatalf("%q", got)
	}
	if got := clip("ab—cd", 5); got != "ab—" || clip("abc", 9) != "abc" {
		t.Fatalf("%q", got)
	}
}

func TestTheHooksReadNothingFromPostsThatAreNotPressesOfTheEdge(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	card, o := e.lastCard()
	line := o.Spec["commands"].([]string)[0]
	rec := e.press(e.srv.posts[card], pressOpts{user: "alice", requester: "pbot", id: o.ID, block: []any{line}})
	for name, post := range map[string]*model.Post{
		"no props":           {Id: "a", UserId: "edge"},
		"a post of a person": {Id: rec.Id, UserId: "alice", Props: rec.Props},
		"a nil post":         nil,
	} {
		e.p.MessageHasBeenPosted(nil, post)
		e.p.MessageHasBeenUpdated(nil, post, nil)
		if r := e.run(id); r.Phase != PhaseRequested {
			t.Fatalf("%s: %+v", name, r)
		}
	}
	e.p.MessageHasBeenPosted(nil, rec) // the edge's own record is the one that starts it
	if r := e.run(id); r.Phase != PhaseRunning {
		t.Fatalf("%+v", r)
	}
}

func TestRequestTheValueOfASecretIsNotOnThePageOfTheRun(t *testing.T) {
	e := newTrigEnv(t)
	concept := strings.Replace(rollConcept, "TAG matches /v[0-9]+/", "TAG matches /v[0-9]+/; API_TOKEN matches /[a-z0-9]+/", 1)
	concept = strings.Replace(concept, "roll ${TAG} on ${HOST}", "roll ${TAG} on ${HOST} with ${API_TOKEN}", 1)
	e.shareConceptText(fmt.Sprintf(concept, "", ""), "HOST=host-a\nTAG=v1\nAPI_TOKEN=abc\n")
	if w := e.giveStanding("alice"); w.Code != http.StatusCreated {
		t.Fatal(w.Body.String())
	}
	id := e.requested("bot-alice", map[string]string{"HOST": "host-a", "TAG": "v2", "API_TOKEN": "s3cr3t"})
	for _, path := range []string{"/api/v1/runs/" + id, "/api/v1/runs", "/api/v1/playbooks/roll/runs"} {
		body := e.do("GET", path, "bob", nil).Body.String()
		if strings.Contains(body, "s3cr3t") || !strings.Contains(body, `"API_TOKEN":"(secret)","HOST":"host-a","TAG":"v2"`) {
			t.Fatalf("%s: %s", path, body)
		}
	}
	if body := e.do("GET", "/api/v1/runs/"+id, "bob", nil).Body.String(); !strings.Contains(body, `"what":"0100-roll: roll v2 on host-a with (secret)"`) {
		t.Fatalf("the text of the step names the value it was asked for with, but not a secret one: %s", body)
	}
	e.pressGo(id, "carol", "yes")
	if body := e.do("GET", "/api/v1/runs", "bob", nil).Body.String(); !strings.Contains(body, `"current_what":"0100-roll: roll v2 on host-a with (secret)"`) {
		t.Fatalf("the step in hand too: %s", body)
	}
	if e.run(id).Values["API_TOKEN"] != "s3cr3t" {
		t.Fatal("the run keeps the value it was asked for with")
	}
	if e.said("s3cr3t") {
		t.Fatal("no post carries it")
	}
}

// ── what the mutations of the guards asked for ──────────────────────────────────────────────────────────────────────────────

func TestRequestAWindowThatIsNotATimeIsRefusedEvenInsideTheBounds(t *testing.T) {
	e := newTrigEnv(t)
	concept := strings.Replace(rollConcept, "values: HOST in (host-a, host-b); TAG matches /v[0-9]+/", "values: HOST in (host-a, host-b); TAG matches /v[0-9]+/; FROM matches /[a-z0-9:]+/", 1)
	e.shareConceptText(fmt.Sprintf(concept, "", "  not-before: ${FROM} UTC\n"), "HOST=host-a\nTAG=v1\nFROM=03:00\n")
	if w := e.giveStanding("alice"); w.Code != http.StatusCreated {
		t.Fatal(w.Body.String())
	}
	w := e.request("bot-alice", map[string]string{"HOST": "host-a", "TAG": "v2", "FROM": "tomorrow"})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "does not read as a time") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestRequestARunIsAssembledFromTheValuesItWasAskedForWith(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues) // the concept's own defaults say v1
	steps, _, err := e.p.runPlan(e.run(id))
	if err != nil || !strings.Contains(steps[0]["what"].(string), "roll v2 on host-a") {
		t.Fatalf("%v %v", steps, err)
	}
}

func TestRequestTheLimitCountsAutorunInsideItsPeriodOnly(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	for i := 0; i < 5; i++ { // a person's Start is not an autorun
		e.requested("alice", okValues)
	}
	old := requestRow("run-old-autorun-"+itoa(1), "", 1000) // two days old, asked for by a role
	old.Playbook, old.StartedAt = "roll", time.Now().Unix()-2*86400
	for i := 0; i < 5; i++ {
		old.ID = "run-old-autorun-" + itoa(i)
		if err := e.p.store.CreateRequest(old, RunEvent{T: "t", TS: 1, Ev: "run-requested", Origin: OriginPlugin}, RequestLimit{}); err != nil {
			t.Fatal(err)
		}
	}
	if w := e.request("bot-alice", okValues); w.Code != http.StatusCreated {
		t.Fatalf("neither a person's Start nor a run of two days ago counts: %d %s", w.Code, w.Body.String())
	}
}

func TestGoAnEarlierNoDeclinesTheRunWhateverOrderTheHooksCome(t *testing.T) {
	for _, inCard := range []bool{false, true} {
		pressInCard = inCard
		e := newTrigEnv(t)
		goodConcept(e, "")
		id := e.requested("bot-alice", okValues)
		card, o := e.lastCard()
		line := o.Spec["commands"].([]string)[0]
		e.press(e.srv.posts[card], pressOpts{user: "carol", answer: "no", requester: "pbot", id: o.ID, block: []any{line}, at: 1500})
		yes := e.press(e.srv.posts[card], pressOpts{user: "alice", answer: "yes", requester: "pbot", id: o.ID, block: []any{line}, at: 2500})
		if inCard {
			e.p.MessageHasBeenUpdated(nil, e.srv.posts[card], nil) // the later entry is read last of the list, the earlier one decides
		} else {
			e.p.MessageHasBeenPosted(nil, yes) // the later press reaches the plugin first
		}
		r := e.run(id)
		if r.Phase != PhaseDeclined || r.GoBy != "carol" || len(e.cards.order) != 1 || strings.Contains(strings.Join(e.evs(id), ","), "go-refused") {
			t.Fatalf("inCard=%v: the first press decides, the card is not refused or drawn again: %+v %v", inCard, r, e.evs(id))
		}
	}
	pressInCard = false
	// and the other way: an earlier yes starts the run when the later no is read first
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	card, o := e.lastCard()
	line := o.Spec["commands"].([]string)[0]
	e.press(e.srv.posts[card], pressOpts{user: "alice", answer: "yes", requester: "pbot", id: o.ID, block: []any{line}, at: 1500})
	no := e.press(e.srv.posts[card], pressOpts{user: "carol", answer: "no", requester: "pbot", id: o.ID, block: []any{line}, at: 2500})
	e.p.MessageHasBeenPosted(nil, no)
	if r := e.run(id); r.Phase != PhaseRunning || r.GoBy != "alice" {
		t.Fatalf("%+v", r)
	}
}

func TestGoTheSamePressDeliveredTwiceIsAnsweredOnce(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	card, o := e.lastCard()
	line := o.Spec["commands"].([]string)[0]
	rec := e.press(e.srv.posts[card], pressOpts{user: "mallory", requester: "pbot", id: o.ID, block: []any{line}})
	e.p.MessageHasBeenPosted(nil, rec)
	cards, posts := len(e.cards.order), len(e.srv.sent)
	e.p.MessageHasBeenPosted(nil, rec)
	if len(e.cards.order) != cards || len(e.srv.sent) != posts || e.run(id).Phase != PhaseRequested {
		t.Fatalf("the second delivery did something: cards %d->%d posts %d->%d", cards, len(e.cards.order), posts, len(e.srv.sent))
	}
}

func TestQueuePlaceKeepsTheOrderOfPressesInOneMillisecond(t *testing.T) {
	far := time.Now().UnixMilli() + 600000
	if got := queuePlace([]Run{{QueuedAt: far}}, time.Now()); got != far+1 {
		t.Fatalf("%d", got)
	}
	if got := queuePlace(nil, time.Now()); got < time.Now().UnixMilli()-1000 {
		t.Fatalf("%d", got)
	}
}

func TestStandingTheWithdrawnRowIsKeptWithItsReason(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	e.shareConcept("Go: approvers", "")
	st, _ := e.p.store.Standings("roll")
	if len(st) != 1 || st[0].WithdrawnAt == 0 || !strings.Contains(st[0].WithdrawnWhy, "version 2 changed the concept") {
		t.Fatalf("%+v", st)
	}
}

func TestStandingAStateThatIsNeitherOnNorOffIsABadRequest(t *testing.T) {
	e := newTrigEnv(t)
	e.shareConcept("", "")
	if w := e.do("POST", "/api/v1/playbooks/roll/standing", "bot-alice", map[string]any{"record": "x", "state": "maybe"}); w.Code != http.StatusBadRequest {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestStandingAPlanWithNoBlockHasNothingToGiveItTo(t *testing.T) {
	e := newTrigEnv(t)
	e.sharePlain("", "")
	line := standingLine("roll", "on", "0000")
	card := e.card(cardOpts{text: e.headed("bot-alice", nil, "🛡 **Confirm: "+standingDo("roll", "on")+"**\n\n**Commands:**\n```\n"+line+"\n```"), block: line})
	rec := e.press(card, pressOpts{user: "alice", block: []any{line}})
	if w := e.do("POST", "/api/v1/playbooks/roll/standing", "bot-alice", map[string]any{"record": rec.Id, "state": "on"}); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "no readable autorun block") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestLockARunThatStopsFreesTheLockToo(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "Go: none\nLock: prod")
	a := e.requested("bot-alice", okValues)
	b := e.requested("bot-alice", okValues)
	e.do("POST", "/api/v1/runs/"+a+"/marks", "bot-alice", map[string]any{"ev": "start", "step": "0100-roll", "sid": "s1"})
	if w := e.do("POST", "/api/v1/runs/"+a+"/marks", "bot-alice", map[string]any{"ev": "fail", "step": "0100-roll", "sid": "s1", "why": "red"}); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if e.run(a).Phase != "stopped" || e.run(b).Phase != PhaseRunning {
		t.Fatalf("a %s, b %s", e.run(a).Phase, e.run(b).Phase)
	}
}

func TestStandingAMarkOfARunIsRefusedOnceItsStandingAgreementIsWithdrawn(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "Go: none")
	id := e.requested("bot-alice", okValues)
	if w := e.standingRecord("carol", "off", "yes", e.conceptDigest(), "bot-alice"); w.Code != http.StatusOK {
		t.Fatal(w.Body.String())
	}
	w := e.do("POST", "/api/v1/runs/"+id+"/marks", "bot-alice", map[string]any{"ev": "start", "step": "0100-roll", "sid": "s1"})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "agreement-ended") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestLockAQueuedRunOfAConceptWhoseStandingAgreementWasWithdrawnDoesNotStart(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "Go: none\nLock: prod")
	a := e.requested("bot-alice", okValues)
	b := e.requested("bot-alice", okValues)
	if e.run(b).Phase != PhaseQueued {
		t.Fatal("not queued")
	}
	if w := e.standingRecord("carol", "off", "yes", e.conceptDigest(), "bot-alice"); w.Code != http.StatusOK {
		t.Fatal(w.Body.String())
	}
	if _, _, err := e.p.store.Transit(a, "prod", 1, func(ctx TransitCtx) (Transition, error) { // the first run ends
		next := ctx.Run
		next.Phase = "finished"
		return Transition{Next: &next}, nil
	}); err != nil {
		t.Fatal(err)
	}
	e.p.promote("prod")
	if r := e.run(b); r.Phase != PhaseRequested || !e.said("no longer current") {
		t.Fatalf("the same version, a withdrawn standing agreement: %+v", r)
	}
}

func TestRequestTooManyValuesAreRefused(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	many := map[string]string{}
	for i := 0; i < 65; i++ {
		many["V"+itoa(i)] = "x"
	}
	if w := e.request("bot-alice", many); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "too many values") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestRequestAPlanWithABadGoHeaderIsRefusedNamingIt(t *testing.T) {
	e := newTrigEnv(t)
	e.sharePlain("Go: sometimes", "")
	e.agreeLatest()
	if w := e.request("alice", nil); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "Go: 'sometimes'") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestGoAnAnswerThatIsNeitherYesNorNoStartsNothing(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	e.pressGo(id, "alice", "maybe")
	if r := e.run(id); r.Phase != PhaseRequested || len(e.evs(id)) != 2 {
		t.Fatalf("%+v %v", r, e.evs(id))
	}
}

func TestGoACardAnotherBotAskedForIsNotTheGoCardEvenWhenTheRunNamesIt(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues)
	run := e.run(id)
	line := goLine(id, "roll", 1, run.Digest, run.Values)
	forged := e.card(cardOpts{requester: "bot-alice", block: line, text: e.headed("bot-alice", nil, "🛡 **Confirm: "+goDo(id, "roll", 1)+"**\n\n**Commands:**\n```\n"+line+"\n```")})
	if _, _, err := e.p.store.Transit(id, "", 1, func(ctx TransitCtx) (Transition, error) {
		next := ctx.Run
		next.GoCard = forged.Id
		return Transition{Next: &next}, nil
	}); err != nil {
		t.Fatal(err)
	}
	rec := e.press(forged, pressOpts{user: "alice", requester: "bot-alice", block: []any{line}})
	e.p.MessageHasBeenPosted(nil, rec)
	if r := e.run(id); r.Phase != PhaseRequested || !e.said("not asked for by a bot that may publish") && !e.said("That press was not taken") {
		t.Fatalf("%+v", r)
	}
}

func TestLockAPressWhileTheLockIsFreeButARunWaitsQueuesBehindIt(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "Lock: prod")
	a := e.requested("bot-alice", okValues)
	b := e.requested("bot-alice", okValues)
	c := e.requested("bot-alice", okValues)
	cards := map[string]string{a: e.run(a).GoCard, b: e.run(b).GoCard, c: e.run(c).GoCard}
	press := func(id string) {
		e.cards.order = append(e.cards.order[:0:0], cards[id])
		e.pressGo(id, "alice", "yes")
	}
	press(a)
	press(b)
	if e.run(a).Phase != PhaseRunning || e.run(b).Phase != PhaseQueued {
		t.Fatalf("%s %s", e.run(a).Phase, e.run(b).Phase)
	}
	if _, _, err := e.p.store.Transit(a, "prod", 1, func(ctx TransitCtx) (Transition, error) { // the first ends; nobody has promoted b yet
		next := ctx.Run
		next.Phase = "finished"
		return Transition{Next: &next}, nil
	}); err != nil {
		t.Fatal(err)
	}
	press(c)
	if e.run(c).Phase != PhaseQueued {
		t.Fatalf("c asked later than b and must not pass it: %s", e.run(c).Phase)
	}
	if e.run(b).Phase != PhaseRunning {
		t.Fatalf("the press that queued c advanced the queue: b %s", e.run(b).Phase)
	}
}

func TestStandingAPersonsRunThatWaitedForItGetsItsCardWhenItIsGiven(t *testing.T) {
	e := newTrigEnv(t)
	e.shareConcept("", "")
	w := e.request("alice", okValues)
	m := decode(t, w)
	if w.Code != http.StatusCreated || m["waiting"] != "agreement" || !strings.Contains(m["waits_for"].(string), "the standing agreement of roll") {
		t.Fatalf("%d %v", w.Code, m)
	}
	id := m["run"].(string)
	if len(e.cards.order) != 0 {
		t.Fatal("no card yet")
	}
	if w := e.giveStanding("alice"); w.Code != http.StatusCreated {
		t.Fatal(w.Body.String())
	}
	if r := e.run(id); r.GoCard == "" || len(e.cards.order) != 1 {
		t.Fatalf("the standing agreement is given: the run asks for its go: %+v", r)
	}
}

func TestGoTheCardShowsTheValuesInClearAndASecretMasked(t *testing.T) {
	e := newTrigEnv(t)
	concept := strings.Replace(rollConcept, "TAG matches /v[0-9]+/", "TAG matches /v[0-9]+/; API_TOKEN matches /[a-z0-9]+/", 1)
	concept = strings.Replace(concept, "roll ${TAG} on ${HOST}", "roll ${TAG} on ${HOST} with ${API_TOKEN}", 1)
	e.shareConceptText(fmt.Sprintf(concept, "", ""), "HOST=host-a\nTAG=v1\nAPI_TOKEN=abc\n")
	if w := e.giveStanding("alice"); w.Code != http.StatusCreated {
		t.Fatal(w.Body.String())
	}
	e.requested("bot-alice", map[string]string{"HOST": "host-a", "TAG": "v2", "API_TOKEN": "s3cr3t"})
	_, o := e.lastCard()
	line := o.Spec["commands"].([]string)[0]
	if !strings.Contains(line, "\nAPI_TOKEN=\"(secret)\"\nHOST=\"host-a\"\nTAG=\"v2\"") || strings.Contains(line, "s3cr3t") {
		t.Fatalf("%s", line)
	}
}

func TestGoNoneOnAVersionThatNoLongerStandsStartsNothing(t *testing.T) {
	e := newTrigEnv(t)
	e.sharePlain("", "")
	e.agreeLatest()
	id := e.requested("alice", nil) // asked for with a go card
	e.sharePlain("Go: none", "")    // version 2, not agreed
	e.p.begin(id, beginHow{by: "alice"})
	if r := e.run(id); r.Phase != PhaseRequested || r.Version != 2 || r.GoCard != "" {
		t.Fatalf("the path with no card re-checks the agreement too: %+v", r)
	}
	e.agreeLatest() // the agreement is current: Go none starts it
	if r := e.run(id); r.Phase != PhaseRunning || r.Version != 2 {
		t.Fatalf("%+v", r)
	}
}

func TestRequestTheBotOfARoleMustBelongToTheOwnerOfThePlaybook(t *testing.T) {
	e := newTrigEnv(t)
	concept := strings.Replace(rollConcept, "by:     alice-builder", "by:     alice-builder, bob-builder", 1)
	e.shareConceptText(fmt.Sprintf(concept, "", ""), "HOST=host-a\nTAG=v1\n")
	if w := e.giveStanding("alice"); w.Code != http.StatusCreated {
		t.Fatal(w.Body.String())
	}
	w := e.request("bot-bob", okValues) // a listed role, another person's bot
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "lists in `by:` as a bot of the playbook's owner") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestGoAStaleReorderDoesNotUseUpTheFreshCardsOfRefusals(t *testing.T) {
	e := newTrigEnv(t)
	e.sharePlain("", "")
	e.agreeLatest()
	id := e.requested("alice", nil)
	e.sharePlain("Go: approvers", "")
	e.agreeLatest()
	e.pressGo(id, "carol", "yes") // stale: a fresh card for version 2
	before := len(e.cards.order)
	for i := 0; i < maxFreshGoCards; i++ {
		e.pressGo(id, "mallory", "yes")
	}
	if len(e.cards.order) != before+maxFreshGoCards {
		t.Fatalf("cards %d -> %d", before, len(e.cards.order))
	}
}

func TestStandingTheRunPageSaysChangedOnceTheStandingAgreementIsWithdrawn(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "Go: none")
	id := e.requested("bot-alice", okValues)
	if v := decode(t, e.do("GET", "/api/v1/runs/"+id, "bob", nil)); v["status"] != "agreed" {
		t.Fatalf("%v", v["status"])
	}
	e.standingRecord("carol", "off", "yes", e.conceptDigest(), "bot-alice")
	if v := decode(t, e.do("GET", "/api/v1/runs/"+id, "bob", nil)); v["status"] != "changed" {
		t.Fatalf("a withdrawn agreement is not shown as a standing one: %v", v["status"])
	}
}

func TestStandingARunStoppedBeforeItsAgreementIsWithdrawnStaysStopped(t *testing.T) {
	e := newTrigEnv(t)
	goodConcept(e, "Go: none")
	id := e.requested("bot-alice", okValues)
	if w := e.do("POST", "/api/v1/runs/"+id+"/marks", "bot-alice", map[string]any{"ev": "stop", "step": "0100-roll", "sid": "s1", "why": "stop it"}); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if w := e.standingRecord("carol", "off", "yes", e.conceptDigest(), "bot-alice"); w.Code != http.StatusOK {
		t.Fatal(w.Body.String())
	}
	if v := decode(t, e.do("GET", "/api/v1/runs/"+id, "bob", nil)); v["status"] != "stopped" || v["state"] != "stopped" {
		t.Fatalf("a run stopped before its agreement was withdrawn: status %v, state %v", v["status"], v["state"])
	}
	if w := e.do("GET", "/api/v1/runs?limit=50&status=finished", "bob", nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), id) {
		t.Fatalf("finished: %d %s", w.Code, w.Body.String())
	}
	if w := e.do("GET", "/api/v1/runs?limit=50&status=active", "bob", nil); w.Code != http.StatusOK || strings.Contains(w.Body.String(), id) {
		t.Fatalf("active: %d %s", w.Code, w.Body.String())
	}
}

func TestRequestAValueMayNotStandInAHeader(t *testing.T) {
	e := newTrigEnv(t)
	concept := strings.Replace(rollConcept, "TAG matches /v[0-9]+/", "TAG matches /v[0-9]+/; PLACE any", 1)
	e.shareConceptText(fmt.Sprintf(concept, "Lock: ${PLACE}", ""), "HOST=host-a\nTAG=v1\nPLACE=prod\n")
	if w := e.giveStanding("alice"); w.Code != http.StatusCreated {
		t.Fatal(w.Body.String())
	}
	w := e.request("bot-alice", map[string]string{"HOST": "host-a", "TAG": "v2", "PLACE": "elsewhere"})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "may not stand in a header") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestGoNoneAStaleRunIsPinnedAgainAndStartsAtOnceWithNoCardClosed(t *testing.T) {
	e := newTrigEnv(t)
	e.sharePlain("", "")
	e.agreeLatest()
	id := e.requested("alice", nil)
	e.sharePlain("Go: none", "") // version 2, agreed before the run is looked at again
	e.agreeLatest()
	e.cards.closed = nil
	e.p.begin(id, beginHow{by: "alice"}) // the path of Go: none, with no card behind it
	if r := e.run(id); r.Phase != PhaseRunning || r.Version != 2 {
		t.Fatalf("%+v", r)
	}
	if len(e.cards.closed) != 1 || e.cards.closed[0] != e.cards.order[0] || len(e.cards.order) != 1 {
		t.Fatalf("the old card is closed, no card is drawn for a plan that asks for none, and no empty card is closed: closed %q, drawn %v", e.cards.closed, e.cards.order)
	}
}

func TestGoNoneARunThatNeverHadACardClosesNoCardWhenItIsPinnedAgain(t *testing.T) {
	e := newTrigEnv(t)
	e.sharePlain("Go: none", "") // version 1, nobody agreed it
	id := e.requested("alice", nil)
	e.sharePlain("Go: none\nLock: l1", "")
	if err := e.p.store.AddAgreement(Agreement{Playbook: "roll", Version: 2, Digest: e.digest, AgreedBy: "u9", Record: "rec-direct"}); err != nil { // not through the route, which would ask the waiting run for its go itself
		t.Fatal(err)
	}
	e.p.begin(id, beginHow{by: "alice"})
	if r := e.run(id); r.Phase != PhaseRunning || r.Version != 2 || len(e.cards.closed) != 0 {
		t.Fatalf("%+v closed %q", r, e.cards.closed)
	}
}
