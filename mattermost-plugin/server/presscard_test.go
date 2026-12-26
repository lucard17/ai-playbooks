package main

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

// consent-unify, group 1: every kind of card the plugin reads a press on gets the same tampered presses, and today's outcome of each is
// kept in testdata/presscard-oracle.json: what changed in the world, what the plugin said in the threads, which cards it closed and
// which it ordered. With AIPB_WRITE_ORACLE=1 the test writes the file from the code it runs on; without it the test compares and a
// difference names the kind and the press. The readers sit behind `cardPress`, which the tests call with a card and a record, so that
// a press the hook would not even pass on still reaches the reader it is made for.

const pressOracleFile = "testdata/presscard-oracle.json"

// pressRig is one open card of one kind, with the means to press it and to look at the world it changes.
type pressRig struct {
	t      *testing.T
	e      *trigEnv
	c      *clkEnv
	name   string
	card   string
	ask    bool // an ask card (a press is an answer with an option)
	option int  // the option of the valid press on an ask card
	user   string
	line   string // the command line of a confirmation card
	id     string // the id of a confirmation card
	state  func() string
	stales []pressStale
}

type pressStale struct {
	name string
	do   func()
}

func (r *pressRig) post() *model.Post { return r.e.srv.posts[r.card] }

// base is the valid press on the card, made one second after the clock stands now (a press is judged against the state of the world
// when it was made).
func (r *pressRig) base() pressOpts {
	r.c.now = r.e.p.now().Add(time.Second) // some helpers of the other tests fix the plugin's clock: this one makes it the rig's again
	r.e.p.clock = func() time.Time { return r.c.now }
	at := r.e.p.now().UnixMilli()
	if r.ask {
		return pressOpts{user: r.user, kind: "answer", part: "1", option: r.option, requester: "pbot", at: at}
	}
	return pressOpts{user: r.user, requester: "pbot", id: r.id, block: []any{r.line}, at: at}
}

// attach reads the order the plugin drew for the card: its shape and its line.
func (r *pressRig) attach(card string) {
	r.t.Helper()
	o, ok := r.e.cards.orders[card]
	if !ok {
		r.t.Fatalf("%s: %s is not a card the plugin ordered", r.name, card)
	}
	r.card, r.ask = card, o.Kind == "ask"
	if !r.ask {
		r.line, r.id = o.Spec["commands"].([]string)[0], o.ID
	}
}

func (r *pressRig) record(o pressOpts) *model.Post { return r.e.press(r.post(), o) }

// rowOfAnotherDigest rewrites the stored row of a standing card so that it names another digest than the concept has (the memory store).
func (r *pressRig) rowOfAnotherDigest() {
	ms := r.e.p.store.(*MemoryStore)
	ms.mu.Lock()
	defer ms.mu.Unlock()
	c := ms.standingCards[r.card]
	c.Digest = strings.Repeat("0", 64)
	ms.standingCards[r.card] = c
}

// ── the kinds ─────────────────────────────────────────────────────────────────────────────────────────────────────────

type pressKind struct {
	name  string
	build func(t *testing.T) *pressRig
}

func newRig(t *testing.T, name string) (*pressRig, *clkEnv) {
	c := newClkEnv(t)
	c.srv.settings["Confirmers"] = "alice,carol"
	return &pressRig{t: t, e: c.trigEnv, c: c, name: name, user: "alice"}, c
}

func pressRunsState(e *trigEnv, ids ...string) string {
	var out []string
	for _, id := range ids {
		r, err := e.p.store.Run(id)
		if err != nil {
			out = append(out, id+": "+err.Error())
			continue
		}
		evs, _ := e.p.store.RunEvents(id)
		names := make([]string, len(evs))
		for i, ev := range evs {
			names[i] = ev.Ev + ":" + ev.By
		}
		out = append(out, fmt.Sprintf("%s phase=%s version=%d reagreed=%t go=%t stand=%t events=%s", id, r.Phase, r.Version, r.Reagreed != "", r.GoCard != "", r.StandCard != "", strings.Join(names, ",")))
	}
	return strings.Join(out, "; ")
}

func pressStandingState(e *trigEnv) string {
	st, _ := e.p.store.Standings("roll")
	var out []string
	for _, s := range st {
		out = append(out, fmt.Sprintf("standing#%d by=%s term=%d withdrawn=%d/%s card=%t", s.ID, s.GivenBy, s.TermSecs, s.WithdrawnAt, s.WithdrawnWhy, s.WithdrawCard != ""))
	}
	cs, _ := e.p.store.StandingCards("roll")
	for _, c := range cs {
		out = append(out, fmt.Sprintf("standing-card %s %s", c.Card, c.State))
	}
	return strings.Join(out, "; ")
}

func pressGrantsState(e *trigEnv) string {
	gs, _ := e.p.store.Grants("")
	var out []string
	for _, g := range gs {
		out = append(out, fmt.Sprintf("grant#%d %s %s:%s by=%s term=%d items=%d withdrawn=%d/%s card=%t", g.ID, g.Role, g.Kind, g.Value, g.GivenBy, g.TermSecs, len(g.Items), g.WithdrawnAt, g.WithdrawnWhy, g.WithdrawCard != ""))
	}
	cs, _ := e.p.store.GrantCards("", "", "")
	for _, c := range cs {
		out = append(out, fmt.Sprintf("grant-card %s #%d %s", c.Card, c.GrantID, c.State))
	}
	return strings.Join(out, "; ")
}

func pressOrderState(e *trigEnv, card string) string {
	o, err := e.p.store.OrderOfCard(card)
	if err != nil {
		return "order: " + err.Error()
	}
	return fmt.Sprintf("order %s %s done=%t", o.Kind, o.Target, o.DoneAt != 0)
}

var pressKinds = []pressKind{
	{"agreement-of-a-git-version", func(t *testing.T) *pressRig {
		g := newGitEnv(t)
		r := &pressRig{t: t, e: g.trigEnv, c: g.clkEnv, name: "agreement-of-a-git-version", user: "alice"}
		g.mustPush(g.commit(sh(1), oneBackend("roll the release"), ""))
		r.attach(g.cardOf("backend", 1))
		r.state = func() string {
			ags, _ := g.p.store.Agreements("backend")
			out := []string{fmt.Sprintf("versions=%d", len(g.versions("backend")))}
			for _, a := range ags {
				out = append(out, fmt.Sprintf("agreed v%d by=%s via=%s", a.Version, a.AgreedByName, a.Via))
			}
			return strings.Join(out, "; ")
		}
		r.stales = []pressStale{{"a-newer-version", func() { g.mustPush(g.commit(sh(2), oneBackend("roll the release again"), sh(1))) }}}
		return r
	}},
	{"reagreement", func(t *testing.T) *pressRig {
		r, c := newRig(t, "reagreement")
		e := c.trigEnv
		e.shareReagree(reagreePlain(reagreeStepRoll, reagreeStepCheck, reagreeStepTail))
		e.agreeLatest()
		id := e.reagreeRunning()
		e.reagreeDone(id, "bot-alice")
		e.shareReagree(reagreePlain(reagreeStepRoll, reagreeStepCheck, reagreeStepExtra))
		r.attach(e.cards.order[len(e.cards.order)-1])
		r.state = func() string {
			re, err := e.p.store.ReagreeOfCard(r.card)
			return pressRunsState(e, id) + fmt.Sprintf("; reagree done=%t err=%v", re.DoneAt != 0, err)
		}
		r.stales = []pressStale{
			{"a-newer-version", func() { e.shareReagree(reagreePlain(reagreeStepRoll, reagreeStepCheck)) }},
			{"the-run-ended", func() { e.cancel(id, "alice", "yes", "other way", "other way", "bot-alice") }},
		}
		return r
	}},
	{"go", func(t *testing.T) *pressRig {
		r, c := newRig(t, "go")
		e := c.trigEnv
		goodConcept(e, "")
		id := e.requested("bot-alice", okValues)
		card, _ := e.lastCard()
		r.attach(card)
		r.user = "carol"
		r.state = func() string { return pressRunsState(e, id) }
		r.stales = []pressStale{
			{"the-agreement-moved", func() { e.shareConcept("Lock: prod", "") }},
			{"the-run-ended", func() { e.cancel(id, "alice", "yes", "other way", "other way", "bot-alice") }},
		}
		return r
	}},
	{"stand", func(t *testing.T) *pressRig {
		r, c := newRig(t, "stand")
		c.shareTwo("", window3to5, "")
		c.at("2026-12-20T08:00:00Z")
		id := c.asked()
		c.pressGo(id, "carol", "yes")
		r.attach(c.run(id).StandCard)
		r.state = func() string { return pressRunsState(c.trigEnv, id) }
		r.stales = []pressStale{{"the-run-went-on", func() { c.p.store.(*MemoryStore).runs[id].Phase = "stopped" }}}
		return r
	}},
	{"cancel-order", func(t *testing.T) *pressRig {
		r, c := newRig(t, "cancel-order")
		e := c.trigEnv
		goodConcept(e, "")
		id := e.requested("bot-alice", okValues)
		r.attach(e.cardOf(e.askCancel("carol", id, "wrong host")))
		r.user = "carol"
		r.state = func() string { return pressRunsState(e, id) + "; " + pressOrderState(e, r.card) }
		r.stales = []pressStale{{"the-run-ended", func() { e.cancel(id, "alice", "yes", "other way", "other way", "bot-alice") }}}
		return r
	}},
	{"cancel-batch-order", func(t *testing.T) *pressRig {
		r, c := newRig(t, "cancel-batch-order")
		e := c.trigEnv
		goodConcept(e, "")
		runs := e.batchRuns(2)
		r.attach(e.cardOf(e.askBatch("carol", runs, "abandoned", starterThread)))
		r.state = func() string { return pressRunsState(e, runs...) + "; " + pressOrderState(e, r.card) }
		r.stales = []pressStale{{"one-run-ended", func() { e.cancel(runs[0], "alice", "yes", "other way", "other way", "bot-alice") }}}
		return r
	}},
	{"archive-order", func(t *testing.T) *pressRig {
		r, c := newRig(t, "archive-order")
		e := c.trigEnv
		goodConcept(e, "")
		r.attach(e.cardOf(e.askArchive("alice", "on")))
		r.user = "carol"
		r.state = func() string {
			m, _ := e.p.store.PlaybookMeta("roll")
			return fmt.Sprintf("archived=%t; %s", m.ArchivedAt != 0, pressOrderState(e, r.card))
		}
		r.stales = []pressStale{{"archived-already", func() {
			e.archiveCard("alice", "on", e.latestDigest(), "yes", "bot-alice")
		}}}
		return r
	}},
	{"restore-order", func(t *testing.T) *pressRig {
		r, c := newRig(t, "restore-order")
		e := c.trigEnv
		goodConcept(e, "")
		e.archiveCard("alice", "on", e.latestDigest(), "yes", "bot-alice")
		r.attach(e.cardOf(e.askArchive("carol", "off")))
		r.state = func() string {
			m, _ := e.p.store.PlaybookMeta("roll")
			return fmt.Sprintf("archived=%t; %s", m.ArchivedAt != 0, pressOrderState(e, r.card))
		}
		r.stales = []pressStale{{"restored-already", func() {
			e.archiveCard("alice", "off", e.latestDigest(), "yes", "bot-alice")
		}}}
		return r
	}},
	{"standing-on-confirm", func(t *testing.T) *pressRig {
		r, c := newRig(t, "standing-on-confirm")
		e := c.trigEnv
		e.shareConcept("", "")
		r.attach(decode(t, e.orderStandingCard("on"))["card"].(string))
		r.state = func() string { return pressStandingState(e) }
		r.stales = []pressStale{{"the-concept-changed", func() { e.shareConcept("Lock: prod", "") }}, {"the-row-names-another-digest", r.rowOfAnotherDigest}}
		return r
	}},
	{"standing-on-ask", func(t *testing.T) *pressRig {
		r, c := newRig(t, "standing-on-ask")
		e := c.trigEnv
		e.shareTermConcept("12h")
		r.attach(decode(t, e.orderStandingCard("on"))["card"].(string))
		r.option = 3
		r.state = func() string { return pressStandingState(e) }
		r.stales = []pressStale{{"the-concept-changed", func() { e.shareTermConcept("8h") }}, {"the-row-names-another-digest", r.rowOfAnotherDigest}}
		return r
	}},
	{"standing-off-ask", func(t *testing.T) *pressRig {
		r, c := newRig(t, "standing-off-ask")
		e := c.trigEnv
		e.shareConcept("", "")
		e.pressStandingCard(decode(t, e.orderStandingCard("on"))["card"].(string), "alice")
		r.attach(e.askStandingWithdrawCard())
		r.option = 2
		r.user = "carol"
		r.state = func() string { return pressStandingState(e) }
		r.stales = []pressStale{
			{"the-concept-changed", func() { e.shareConcept("Lock: prod", "") }},
			{"the-row-names-another-digest", r.rowOfAnotherDigest},
			{"withdrawn-already", func() { _, _ = e.p.store.WithdrawStandings("roll", "", e.p.now().Unix(), "elsewhere") }},
		}
		return r
	}},
	{"standing-off-confirm", func(t *testing.T) *pressRig {
		r, c := newRig(t, "standing-off-confirm")
		e := c.trigEnv
		e.shareConcept("", "")
		digest := e.conceptDigest()
		e.pressStandingCard(decode(t, e.orderStandingCard("on"))["card"].(string), "alice")
		e.askStandingWithdrawCard() // the withdraw card that stands beside the old confirmation card
		vs, _ := e.p.store.Versions("roll")
		latest := vs[len(vs)-1]
		vi, err := e.p.verInfo(latest)
		if err != nil {
			t.Fatal(err)
		}
		owner, _ := e.p.store.Owner("roll")
		to, bad := e.p.goAddressees(latest, owner)
		if bad != nil {
			t.Fatal(bad.msg)
		}
		spec, why := e.p.standingConfirmSpec("roll", "off", vi, digest)
		if why != "" {
			t.Fatal(why)
		}
		card, err := e.p.orderer().Order(CardOrder{Channel: starterChannel, Root: starterThread, ID: newConfirmID(), To: to, Mention: to, TTL: maxCardTTL, Agreement: true, Spec: spec})
		if err != nil {
			t.Fatal(err)
		}
		if err := e.p.store.AddStandingCard(StandingCard{Card: card, Playbook: "roll", Digest: digest, State: "off", Thread: starterThread, Channel: starterChannel, At: 1}); err != nil {
			t.Fatal(err)
		}
		r.attach(card)
		r.user = "carol"
		r.state = func() string { return pressStandingState(e) }
		r.stales = []pressStale{
			{"the-concept-changed", func() { e.shareConcept("Lock: prod", "") }},
			{"the-row-names-another-digest", r.rowOfAnotherDigest},
			{"withdrawn-already", func() { _, _ = e.p.store.WithdrawStandings("roll", "", e.p.now().Unix(), "elsewhere") }},
		}
		return r
	}},
	{"grant-on-ask", func(t *testing.T) *pressRig {
		r, c := newRig(t, "grant-on-ask")
		e := c.trigEnv
		e.shareGrantConcept("roll", "tags: incident")
		r.attach(decode(t, e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "12h", "thread": starterThread}))["card"].(string))
		r.option = 3
		r.state = func() string { return pressGrantsState(e) }
		r.stales = []pressStale{{"the-set-changed", func() {
			e.shareGrantRaw("roll", fmt.Sprintf(rollConcept, "tags: incident", "")+"\nA note.\n", "HOST=host-a\nTAG=v1\n")
		}}}
		return r
	}},
	{"grant-on-confirm", func(t *testing.T) *pressRig {
		r, c := newRig(t, "grant-on-confirm")
		e := c.trigEnv
		e.shareGrantConcept("roll", "tags: incident")
		r.attach(decode(t, e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "30m", "thread": starterThread}))["card"].(string))
		r.state = func() string { return pressGrantsState(e) }
		r.stales = []pressStale{{"the-set-changed", func() {
			e.shareGrantRaw("roll", fmt.Sprintf(rollConcept, "tags: incident", "")+"\nA note.\n", "HOST=host-a\nTAG=v1\n")
		}}}
		return r
	}},
	{"grant-off-ask", func(t *testing.T) *pressRig {
		r, c := newRig(t, "grant-off-ask")
		e := c.trigEnv
		e.shareGrantConcept("roll", "tags: incident")
		e.answerGrantCard(decode(t, e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "12h", "thread": starterThread}))["card"].(string), "alice", 3)
		r.attach(e.askGrantWithdrawCard(1))
		r.option = 2
		r.user = "carol"
		r.state = func() string { return pressGrantsState(e) }
		r.stales = []pressStale{{"withdrawn-already", func() { _, _ = e.p.store.WithdrawGrant(1, e.p.now().Unix(), "elsewhere") }}}
		return r
	}},
	{"grant-off-confirm", func(t *testing.T) *pressRig {
		r, c := newRig(t, "grant-off-confirm")
		e := c.trigEnv
		e.shareGrantConcept("roll", "tags: incident")
		e.answerGrantCard(decode(t, e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "12h", "thread": starterThread}))["card"].(string), "alice", 3)
		gs, _ := e.p.store.Grants("alice-builder")
		g := gs[0]
		e.askGrantWithdrawCard(g.ID) // the withdraw card that stands beside the old confirmation card
		spec := map[string]any{
			"do":       withdrawGrantDo(g.Role, g.Kind, g.Value, g.ID),
			"why":      "The right of role alice-builder to run playbooks tag:incident was given for term 2h. Press the button to withdraw it now; press the other to keep it.",
			"steps":    []string{"Press the yes button to withdraw the grant at once; press the no button if it stays."},
			"keeps":    "nothing changes before the press",
			"rollback": "give the role the right again on a new card (aipb playbook grant-ask ...)",
			"commands": []string{withdrawGrantLine(g.Role, g.Kind, g.Value, g.ID)},
		}
		card, err := e.p.orderer().Order(CardOrder{Channel: starterChannel, Root: starterThread, TeamID: e.p.teamOf(starterChannel), ID: newConfirmID(), To: []string{"alice", "carol"}, Mention: []string{"alice", "carol"}, TTL: maxCardTTL, Agreement: true, Spec: spec})
		if err != nil {
			t.Fatal(err)
		}
		if err := e.p.store.AddGrantCard(GrantCard{Card: card, GrantID: g.ID, Role: g.Role, Kind: g.Kind, Value: g.Value, State: "off", TermSecs: g.TermSecs, Term: g.Term, Thread: starterThread, Channel: starterChannel, At: 1}); err != nil {
			t.Fatal(err)
		}
		r.attach(card)
		r.user = "carol"
		r.state = func() string { return pressGrantsState(e) }
		r.stales = []pressStale{{"withdrawn-already", func() { _, _ = e.p.store.WithdrawGrant(g.ID, e.p.now().Unix(), "elsewhere") }}}
		return r
	}},
}

// ── the tampered presses ──────────────────────────────────────────────────────────────────────────────────────────────

type pressTamper struct {
	name string
	only string // "ask", "confirm" or "" for both
	do   func(r *pressRig) func()
}

// valid makes the press (after mod changed its options) and returns what fires it.
func pressValid(r *pressRig, mod func(*pressOpts)) func() {
	o := r.base()
	if mod != nil {
		mod(&o)
	}
	rec := r.record(o)
	return func() { r.e.p.cardPress(r.card, rec.Id) }
}

func pressEditMeta(r *pressRig, f func(m map[string]any)) {
	m, _ := r.post().GetProp("aimost_card").(map[string]any)
	cp := map[string]any{}
	for k, v := range m {
		cp[k] = v
	}
	f(cp)
	r.post().AddProp("aimost_card", cp)
}

var pressTampers = []pressTamper{
	{"control", "", func(r *pressRig) func() { return pressValid(r, nil) }},
	{"replayed-record", "", func(r *pressRig) func() {
		fire := pressValid(r, nil)
		fire()
		return fire
	}},
	{"second-person-after-the-first", "", func(r *pressRig) func() {
		pressValid(r, nil)()
		return pressValid(r, func(o *pressOpts) { o.user = "carol" })
	}},
	{"unknown-record", "", func(r *pressRig) func() { return func() { r.e.p.cardPress(r.card, "no-such-record") } }},
	{"record-is-a-plain-post", "", func(r *pressRig) func() {
		r.e.srv.posts["mine"] = &model.Post{Id: "mine", UserId: "alice", RootId: "thread1", Message: "yes"}
		return func() { r.e.p.cardPress(r.card, "mine") }
	}},
	{"record-names-another-card", "", func(r *pressRig) func() {
		other := r.e.card(cardOpts{})
		rec := r.e.press(other, pressOpts{user: r.user})
		return func() { r.e.p.cardPress(r.card, rec.Id) }
	}},
	{"record-posted-by-a-bot", "", func(r *pressRig) func() { return pressValid(r, func(o *pressOpts) { o.author = "bot-alice" }) }},
	{"record-author-field-is-a-bot", "", func(r *pressRig) func() { return pressValid(r, func(o *pressOpts) { o.recAuthor = "bot-alice" }) }},
	{"record-requester-is-another-bot", "", func(r *pressRig) func() { return pressValid(r, func(o *pressOpts) { o.requester = "bot-alice2" }) }},
	{"card-posted-by-a-bot", "", func(r *pressRig) func() {
		r.post().UserId = "bot-alice"
		return pressValid(r, nil)
	}},
	{"card-deleted", "", func(r *pressRig) func() {
		r.post().DeleteAt = 5
		return pressValid(r, nil)
	}},
	{"card-requester-is-another-bot", "", func(r *pressRig) func() {
		pressEditMeta(r, func(m map[string]any) { m["requester"] = "bot-alice" })
		return pressValid(r, nil)
	}},
	{"card-has-no-requester", "", func(r *pressRig) func() {
		pressEditMeta(r, func(m map[string]any) { delete(m, "requester") })
		return pressValid(r, nil)
	}},
	{"edge-account-unset", "", func(r *pressRig) func() {
		fire := pressValid(r, nil)
		delete(r.e.srv.settings, "EdgeAccount")
		return fire
	}},
	{"presser-is-a-stranger", "", func(r *pressRig) func() { return pressValid(r, func(o *pressOpts) { o.user = "mallory" }) }},
	{"presser-is-a-bot", "", func(r *pressRig) func() { return pressValid(r, func(o *pressOpts) { o.user = "bot-alice2" }) }},
	{"presser-is-unknown", "", func(r *pressRig) func() { return pressValid(r, func(o *pressOpts) { o.user = "ghost" }) }},
	{"wrong-line", "confirm", func(r *pressRig) func() {
		return pressValid(r, func(o *pressOpts) { o.block = []any{"echo not the line"} })
	}},
	{"line-and-another-command", "confirm", func(r *pressRig) func() {
		return pressValid(r, func(o *pressOpts) { o.block = []any{r.line, "rm -rf /"} })
	}},
	{"wrong-confirmation-id", "confirm", func(r *pressRig) func() { return pressValid(r, func(o *pressOpts) { o.id = "other-id" }) }},
	{"card-text-edited-after-the-press", "confirm", func(r *pressRig) func() {
		fire := pressValid(r, nil)
		r.post().Message = strings.Replace(r.post().Message, "Confirm", "Confirmed", 1)
		return fire
	}},
	{"answer-no", "confirm", func(r *pressRig) func() { return pressValid(r, func(o *pressOpts) { o.answer = "no" }) }},
	{"press-is-an-answer", "confirm", func(r *pressRig) func() {
		return pressValid(r, func(o *pressOpts) { o.kind, o.part, o.option = "answer", "1", 1 })
	}},
	{"press-is-a-confirmation", "ask", func(r *pressRig) func() { return pressValid(r, func(o *pressOpts) { o.kind = "confirm" }) }},
	{"wrong-part", "ask", func(r *pressRig) func() { return pressValid(r, func(o *pressOpts) { o.part = "2" }) }},
	{"option-zero", "ask", func(r *pressRig) func() { return pressValid(r, func(o *pressOpts) { o.option = 0 }) }},
	{"option-out-of-range", "ask", func(r *pressRig) func() { return pressValid(r, func(o *pressOpts) { o.option = 99 }) }},
	{"option-one", "ask", func(r *pressRig) func() { return pressValid(r, func(o *pressOpts) { o.option = 1 }) }},
	{"ask-spec-emptied", "ask", func(r *pressRig) func() {
		r.post().AddProp("aimost_ask", map[string]any{})
		return pressValid(r, nil)
	}},
	{"ask-question-changed", "ask", func(r *pressRig) func() {
		r.post().AddProp("aimost_question", "ask-other")
		return pressValid(r, nil)
	}},
	{"ask-options-changed", "ask", func(r *pressRig) func() {
		spec := jsonRoundTrip(r.post().GetProp("aimost_ask")).(map[string]any)
		if parts, _ := spec["parts"].([]any); len(parts) > 0 {
			part, _ := parts[0].(map[string]any)
			part["options"] = []any{"keep", "drop", "other"}
		}
		r.post().AddProp("aimost_ask", spec)
		return pressValid(r, nil)
	}},
}

// ── what a press did ──────────────────────────────────────────────────────────────────────────────────────────────────

type pressSnap struct {
	state   string
	sent    int
	closed  int
	ordered int
	posts   int
}

func (r *pressRig) snap() pressSnap {
	return pressSnap{state: r.state(), sent: len(r.e.srv.sent), closed: len(r.e.cards.closed), ordered: len(r.e.cards.order)}
}

func normPress(s string) string {
	s = oracleRunRe.ReplaceAllString(s, "run-X")
	return oracleCardRe.ReplaceAllString(s, "$1#")
}

func (r *pressRig) observe(before, after pressSnap) map[string]any {
	out := map[string]any{"changed": before.state != after.state}
	if before.state != after.state {
		out["state"] = normPress(after.state)
	}
	var said []string
	for _, p := range r.e.srv.sent[before.sent:after.sent] {
		said = append(said, normPress(p.Message))
	}
	if len(said) > 0 {
		out["said"] = said
	}
	var closed []string
	for _, c := range r.e.cards.closed[before.closed:after.closed] {
		closed = append(closed, normPress(c))
	}
	if len(closed) > 0 {
		out["closed"] = closed
	}
	if after.ordered > before.ordered {
		out["ordered"] = after.ordered - before.ordered
	}
	return out
}

func pressTamperCases(r *pressRig) []pressTamper {
	var out []pressTamper
	for _, tm := range pressTampers {
		if tm.only == "" || (tm.only == "ask") == r.ask {
			out = append(out, tm)
		}
	}
	for _, st := range r.stales {
		st := st
		out = append(out, pressTamper{name: "stale/" + st.name, do: func(r *pressRig) func() {
			for _, mine := range r.stales { // the means of this rig, not of the one that listed the names
				if mine.name == st.name {
					mine.do()
				}
			}
			return pressValid(r, nil)
		}})
	}
	return out
}

func TestConsentPressCardTable(t *testing.T) {
	got := map[string]any{}
	cases := 0
	for _, k := range pressKinds {
		probe := k.build(t)
		for _, tm := range pressTamperCases(probe) {
			key := k.name + "/" + tm.name
			tm := tm
			t.Run(key, func(t *testing.T) {
				r := k.build(t)
				fire := tm.do(r)
				before := r.snap()
				fire()
				after := r.snap()
				got[key] = r.observe(before, after)
				cases++
			})
		}
	}
	if cases < 150 {
		t.Fatalf("the table holds %d presses; at least 150", cases)
	}
	// the control press acts on every kind, and no tampered press does what the control does
	for _, k := range pressKinds {
		if c, _ := got[k.name+"/control"].(map[string]any); c == nil || c["changed"] != true {
			t.Errorf("%s: the valid press changed nothing: %v", k.name, c)
		}
	}
	var round map[string]any
	b, err := json.MarshalIndent(got, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	b = append(b, '\n')
	if err := json.Unmarshal(b, &round); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("AIPB_WRITE_ORACLE") != "" {
		if err := os.WriteFile(pressOracleFile, b, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s: %d presses", pressOracleFile, len(got))
		return
	}
	raw, err := os.ReadFile(pressOracleFile)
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
	for _, n := range names {
		if !reflect.DeepEqual(round[n], want[n]) {
			t.Errorf("press %s: today's outcome differs%s", n, firstDifference(want[n], round[n], ""))
		}
	}
}
