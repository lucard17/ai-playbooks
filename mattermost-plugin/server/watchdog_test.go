package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

// The run watchdog (D83): a step that went stale is asked about at once, on one ask card, and only a person ends the run.

// watchRun shares a plan whose first step has `keys` (a within), starts the run and has the first step taken by the bot: the run is running, its
// step is in hand, nothing else of the clocks is armed when there is no within.
func (c *clkEnv) watchRun(keys string) string {
	c.t.Helper()
	c.shareTwo("", keys, "")
	id := c.running()
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0100-pre", "sid": "s1"}); w.code != 200 {
		c.t.Fatalf("start: %d %s", w.code, w.body)
	}
	return id
}

// watchCards are the ask cards of the watchdog of a run, oldest first.
func (c *clkEnv) watchCards(id string) []string {
	var out []string
	for _, card := range c.cards.order {
		o := c.cards.orders[card]
		if ctx, _ := o.Spec["context"].(string); o.Kind == "ask" && strings.Contains(ctx, "watchdog run "+id+" ") {
			out = append(out, card)
		}
	}
	return out
}

// watchCard is the n-th (from 0) ask card of the watchdog of a run; the test stops when there is none.
func (c *clkEnv) watchCard(id string, n int) string {
	c.t.Helper()
	cards := c.watchCards(id)
	if len(cards) <= n {
		c.t.Fatalf("no watchdog card %d of %s (%d)", n, id, len(cards))
	}
	return cards[n]
}

func (c *clkEnv) watchPosts(id string) int { return c.threadPosts(id, "has had no mark") }

const watchHour = time.Hour

func TestWatchdogAsksAtOnceWhenTheStepIsPastItsWithin(t *testing.T) {
	c := newClkEnv(t)
	id := c.watchRun("  within:  2h\n")
	botsOnly(c)
	c.tickAfter(2*watchHour - time.Minute)
	if c.watchPosts(id) != 0 || len(c.watchCards(id)) != 0 {
		t.Fatal("not yet past the within")
	}
	c.tickAfter(time.Minute)
	if c.watchPosts(id) != 1 || len(c.watchCards(id)) != 1 {
		t.Fatalf("one post and one card at the tick that sees it: %d posts, %d cards", c.watchPosts(id), len(c.watchCards(id)))
	}
	post := ""
	for _, p := range c.srv.sent {
		if strings.Contains(p.Message, "has had no mark") {
			post = p.Message
		}
	}
	if !strings.HasPrefix(post, "@alice @zed-alice-builder @alice-ops @carol ") {
		t.Fatalf("the starter, the actor, the curator and the approvers (the starter once), in this order: %q", post)
	}
	for _, want := range []string{"0100-pre", "2026-12-20 10:00 UTC"} {
		if !strings.Contains(post, want) {
			t.Fatalf("the post names %q: %q", want, post)
		}
	}
	o := c.cards.orders[c.watchCard(id, 0)]
	if got := strings.Join(o.To, ","); got != "alice,carol" {
		t.Fatalf("the card goes to the approvers: %v", o.To)
	}
	part := o.Spec["parts"].([]any)[0].(map[string]any)
	if labels := anyStrings(part["options"]); len(labels) != 7 || labels[0] != "keep waiting" || labels[6] != "end the run" {
		t.Fatalf("keep waiting, five postpones, end the run: %v", labels)
	}
	if rows := ofKind(c.waits("alice"), "watchdog"); len(rows) != 1 || rows[0]["id"] != id {
		t.Fatalf("the card waits for the approver in her list: %v", c.waits("alice"))
	}
	if rows := ofKind(c.waits("mallory"), "watchdog"); len(rows) != 0 {
		t.Fatalf("not for a stranger: %v", rows)
	}
}

func TestWatchdogAStepWithNoWithinIsStaleAfterStepStaleAfterTwentyFourHoursByDefault(t *testing.T) {
	c := newClkEnv(t)
	id := c.watchRun("")
	c.tickAfter(24*watchHour - time.Minute)
	if c.watchPosts(id) != 0 {
		t.Fatal("not before a day")
	}
	c.tickAfter(time.Minute)
	if c.watchPosts(id) != 1 || len(c.watchCards(id)) != 1 {
		t.Fatalf("at a day: %d %d", c.watchPosts(id), len(c.watchCards(id)))
	}
	if ttl := c.cards.orders[c.watchCard(id, 0)].Spec["ttl"]; ttl != 86400 {
		t.Fatalf("the card lives min(StepStaleAfter, 3d): %d", ttl)
	}
}

func TestWatchdogStepStaleAfterIsReadAsStaleAfterIsAndABadValueGivesADay(t *testing.T) {
	for in, want := range map[string]time.Duration{"1h": watchHour, "36h": 36 * watchHour, "2d": 48 * watchHour, "30m": 24 * watchHour, "91d": 24 * watchHour, "soon": 24 * watchHour, "": 24 * watchHour} {
		c := newClkEnv(t)
		c.srv.settings["StepStaleAfter"] = in
		if got := c.p.stepStaleAfter(); got != int64(want/time.Second) {
			t.Errorf("%q: %d, want %d", in, got, int64(want/time.Second))
		}
	}
	c := newClkEnv(t)
	c.srv.settings["StepStaleAfter"] = "1h"
	id := c.watchRun("")
	c.tickAfter(watchHour)
	if len(c.watchCards(id)) != 1 {
		t.Fatalf("the setting sets the span of a step with no within")
	}
	if ttl := c.cards.orders[c.watchCard(id, 0)].Spec["ttl"]; ttl != 3600 {
		t.Fatalf("the card lives as long as StepStaleAfter when that is less than 3d: %d", ttl)
	}
}

func TestWatchdogTheCardNeverLivesLongerThanThreeDays(t *testing.T) {
	c := newClkEnv(t)
	c.srv.settings["StepStaleAfter"] = "5d"
	id := c.watchRun("")
	c.tickAfter(5 * 24 * watchHour)
	if ttl := c.cards.orders[c.watchCard(id, 0)].Spec["ttl"]; ttl != 3*86400 {
		t.Fatalf("min(StepStaleAfter, 3d): %v", ttl)
	}
}

func TestWatchdogAReadyStepNobodyTookIsStaleToo(t *testing.T) {
	c := newClkEnv(t)
	c.srv.settings["StepStaleAfter"] = "1h"
	c.shareTwo("", "", "")
	id := c.running() // the first step is ready, nobody takes it
	for i := 0; i < 2; i++ {
		c.tickAfter(30 * time.Minute)
	}
	if c.run(id).Phase == PhaseStood { // the waiting chain of a ready step stands the run in about 90 minutes: by then the watchdog has asked
		if len(c.watchCards(id)) != 1 {
			t.Fatalf("asked at the hour, before the run stood")
		}
	}
	if len(c.watchCards(id)) != 1 || c.watchPosts(id) != 1 {
		t.Fatalf("a step in hand, taken or not: %d %d", len(c.watchCards(id)), c.watchPosts(id))
	}
}

func TestWatchdogAsksOnceNotOnEveryTick(t *testing.T) {
	c := newClkEnv(t)
	id := c.watchRun("  within:  2h\n")
	c.tickAfter(2 * watchHour)
	for i := 0; i < 6; i++ {
		c.tickAfter(30 * time.Second)
	}
	if c.watchPosts(id) != 1 || len(c.watchCards(id)) != 1 {
		t.Fatalf("one post and one card, however many ticks: %d %d", c.watchPosts(id), len(c.watchCards(id)))
	}
}

func TestWatchdogKeepWaitingGivesANewDeadlineOfTheSameSpanAndTheCountBeginsAgain(t *testing.T) {
	c := newClkEnv(t)
	id := c.watchRun("  within:  2h\n")
	c.tickAfter(2 * watchHour)
	first := c.watchCard(id, 0)
	c.answerStandingCard(first, "carol", 1)
	if got := c.cards.closed; len(got) == 0 || got[len(got)-1] != first {
		t.Fatalf("the answered card is finished: %v", got)
	}
	if c.threadPosts(id, "run moved on") != 0 {
		t.Fatalf("an answer is not a move of the run: %q", c.lastPost(id))
	}
	c.tickAfter(2*watchHour - time.Minute)
	if len(c.watchCards(id)) != 1 {
		t.Fatalf("no question before the new deadline: %d", len(c.watchCards(id)))
	}
	c.tickAfter(time.Minute)
	if len(c.watchCards(id)) != 2 || c.watchPosts(id) != 2 {
		t.Fatalf("a new deadline of the same span (2h) passed: %d cards, %d posts", len(c.watchCards(id)), c.watchPosts(id))
	}
}

func TestWatchdogPostponeBringsTheQuestionBackAfterTheLadderTerm(t *testing.T) {
	for opt, wait := range map[int]time.Duration{2: watchHour, 3: 4 * watchHour, 4: 24 * watchHour, 5: 72 * watchHour, 6: 168 * watchHour} {
		c := newClkEnv(t)
		id := c.watchRun("  within:  2h\n")
		c.tickAfter(2 * watchHour)
		c.answerStandingCard(c.watchCard(id, 0), "alice", opt)
		c.tickAfter(wait - time.Minute)
		if len(c.watchCards(id)) != 1 {
			t.Fatalf("option %d: not asked again before %v", opt, wait)
		}
		c.tickAfter(time.Minute)
		if len(c.watchCards(id)) != 2 {
			t.Fatalf("option %d: asked again after %v: %d", opt, wait, len(c.watchCards(id)))
		}
	}
}

func TestWatchdogEndTheRunCancelsItWithTheReason(t *testing.T) {
	c := newClkEnv(t)
	id := c.watchRun("  within:  2h\n")
	c.tickAfter(2 * watchHour)
	c.answerStandingCard(c.watchCard(id, 0), "carol", 7)
	if c.run(id).Phase != PhaseCancelled {
		t.Fatalf("the run is %s", c.run(id).Phase)
	}
	evs, _ := c.p.store.RunEvents(id)
	last := evs[len(evs)-1]
	if last.Ev != "cancelled" || last.By != "carol" || last.Why != "ended by @carol on the watchdog card" {
		t.Fatalf("the cancel line: %+v", last)
	}
	if c.threadPosts(id, "run moved on") != 0 {
		t.Fatalf("ending is not a move of the run: %q", c.lastPost(id))
	}
	c.tickAfter(30 * watchHour)
	if len(c.watchCards(id)) != 1 {
		t.Fatal("a run that ended is not asked about")
	}
}

func TestWatchdogAMarkClosesTheCardAndTheCountBeginsAgain(t *testing.T) {
	c := newClkEnv(t)
	id := c.watchRun("  within:  2h\n")
	c.tickAfter(2 * watchHour)
	first := c.watchCard(id, 0)
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "done", "step": "0100-pre", "sid": "s1", "proof": "`check` exits 0"}); w.code != 200 {
		t.Fatalf("done: %d %s", w.code, w.body)
	}
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0200-prod", "sid": "s2"}); w.code != 200 {
		t.Fatalf("start the next: %d %s", w.code, w.body)
	}
	c.tickAfter(time.Minute)
	if got := c.cards.closed; len(got) == 0 || got[len(got)-1] != first {
		t.Fatalf("the card of the old step is closed: %v", got)
	}
	if c.threadPosts(id, "run moved on") != 1 {
		t.Fatalf("the thread is told once: %q", c.lastPost(id))
	}
	if len(c.watchCards(id)) != 1 {
		t.Fatalf("the next step is not stale yet: %d", len(c.watchCards(id)))
	}
	c.tickAfter(24 * watchHour) // the next step has no within: StepStaleAfter
	if len(c.watchCards(id)) < 2 {
		t.Fatalf("the new current step is asked about after its own deadline: %d", len(c.watchCards(id)))
	}
	o := c.cards.orders[c.watchCard(id, 1)]
	if ctx, _ := o.Spec["context"].(string); !strings.Contains(ctx, "0200-prod") {
		t.Fatalf("the question is about the new step: %v", ctx)
	}
}

func TestWatchdogNoAnswerAsksAgainAfterThreeDaysAndTheSecondLapseIsLouder(t *testing.T) {
	c := newClkEnv(t)
	c.srv.settings["StepStaleAfter"] = "2d"
	id := c.watchRun("")
	c.tickAfter(48 * watchHour)
	if len(c.watchCards(id)) != 1 {
		t.Fatal("first ask")
	}
	loud := func() int {
		n := 0
		for _, p := range c.srv.sent {
			if p.RootId == "" && p.ChannelId == "chan-runs" && strings.Contains(p.Message, id) {
				n++
			}
		}
		return n
	}
	c.tickAfter(72*watchHour - time.Minute)
	if len(c.watchCards(id)) != 1 {
		t.Fatalf("the next ask is 3 days after the first, not before: %d", len(c.watchCards(id)))
	}
	c.tickAfter(time.Minute)
	if len(c.watchCards(id)) != 2 || loud() != 0 {
		t.Fatalf("the second ask, still in the thread only: %d cards, %d loud", len(c.watchCards(id)), loud())
	}
	c.tickAfter(72 * watchHour)
	if len(c.watchCards(id)) != 3 || loud() != 1 {
		t.Fatalf("after the second lapse the post goes into the runs channel too: %d cards, %d loud", len(c.watchCards(id)), loud())
	}
	c.tickAfter(30 * time.Second)
	if loud() != 1 || len(c.watchCards(id)) != 3 {
		t.Fatal("never a post per tick")
	}
}

func TestWatchdogOnlyOneCardIsOpenForARun(t *testing.T) {
	c := newClkEnv(t)
	c.srv.settings["StepStaleAfter"] = "1h"
	id := c.watchRun("")
	c.tickAfter(watchHour)
	for i := 0; i < 5; i++ {
		c.tickAfter(20 * time.Minute)
	}
	if len(c.watchCards(id)) != 1 {
		t.Fatalf("the open card is not asked for again: %d", len(c.watchCards(id)))
	}
}

func TestWatchdogARunThatStandsIsNotItsConcern(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.running() // the first step is ready, nobody takes it: the chain stands the run
	c.untilStood(id)
	if c.run(id).Phase != PhaseStood {
		t.Fatalf("the run is %s", c.run(id).Phase)
	}
	c.tickAfter(48 * watchHour)
	if len(c.watchCards(id)) != 0 || c.watchPosts(id) != 0 {
		t.Fatalf("a run that stands has its stand card: %d %d", len(c.watchCards(id)), c.watchPosts(id))
	}
}

func TestWatchdogAPressByAnApproverWhoIsNotAConfirmerIsRefused(t *testing.T) {
	c := newClkEnv(t)
	id := c.watchRun("  within:  2h\n")
	c.srv.settings["Confirmers"] = "alice"
	c.tickAfter(2 * watchHour)
	card := c.watchCard(id, 0)
	if o := c.cards.orders[card]; strings.Join(o.To, ",") != "alice" {
		t.Fatalf("the card goes to the approvers who confirm: %v", o.To)
	}
	for _, who := range []string{"carol", "mallory"} {
		c.answerStandingCard(card, who, 7)
	}
	if c.run(id).Phase != PhaseRunning {
		t.Fatalf("a press by one who may not give it ended the run: %s", c.run(id).Phase)
	}
	if got := c.cards.closed; len(got) != 0 {
		t.Fatalf("the card stays for the right person: %v", got)
	}
	c.answerStandingCard(card, "alice", 7)
	if c.run(id).Phase != PhaseCancelled {
		t.Fatalf("a confirmer ends it: %s", c.run(id).Phase)
	}
}

func TestWatchdogAMirrorRunIsAbandonedInTheViewAndGetsNoCard(t *testing.T) {
	c := newClkEnv(t)
	id := c.watchRun("")
	mirror := "run-wd-mirr1"
	if _, err := c.p.store.AddRunEvents("roll", mirror, 1, "bot-alice", c.now.Unix(), []RunEvent{{Seq: 0, Ev: "start", Step: "0100-pre", TS: float64(c.now.Unix())}}); err != nil {
		t.Fatal(err)
	}
	c.tickAfter(30 * 24 * watchHour)
	if n := len(c.watchCards(mirror)); n != 0 || c.threadPosts(mirror, "has had no mark") != 0 {
		t.Fatalf("a mirror run has no card: %d", n)
	}
	w := c.do("GET", "/api/v1/runs?status=stale", "alice", nil)
	var row map[string]any
	for _, m := range decodeList(t, w) {
		if m["id"] == mirror {
			row = m
		}
	}
	if row == nil || row["stale"] != true || row["abandoned"] != true {
		t.Fatalf("shown as stale and abandoned: %v", row)
	}
	// a plugin run that is stale is stale, not abandoned: it has a card and a person
	c.tickAfter(8 * 24 * watchHour)
	found := false
	for _, m := range decodeList(t, c.do("GET", "/api/v1/runs?status=stale", "alice", nil)) {
		if m["id"] == id {
			found = true
			if m["stale"] != true || m["abandoned"] == true {
				t.Fatalf("a plugin run is stale, never abandoned: %v", m)
			}
		}
	}
	if !found {
		t.Fatal("the plugin run is in the Stale tab")
	}
	var d map[string]any
	if w := c.do("GET", "/api/v1/runs/"+mirror, "alice", nil); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &d) != nil || d["abandoned"] != true {
		t.Fatalf("the page of the run says it too: %d %v", w.Code, d)
	}
	d = map[string]any{}
	if w := c.do("GET", "/api/v1/runs/"+id, "alice", nil); json.Unmarshal(w.Body.Bytes(), &d) != nil || d["abandoned"] == true || d["stale"] != true {
		t.Fatalf("a plugin run's page is stale, not abandoned: %v", d)
	}
}

func TestWatchdogWithNoConfirmersTheApproversDecideAndStrangersDoNot(t *testing.T) {
	c := newClkEnv(t)
	id := c.watchRun("  within:  2h\n")
	c.tickAfter(2 * watchHour)
	card := c.watchCard(id, 0)
	c.answerStandingCard(card, "mallory", 7)
	if c.run(id).Phase != PhaseRunning {
		t.Fatalf("a stranger ended the run: %s", c.run(id).Phase)
	}
	c.answerStandingCard(card, "carol", 7)
	if c.run(id).Phase != PhaseCancelled {
		t.Fatalf("an approver ends it while the server names no confirmers: %s", c.run(id).Phase)
	}
}

func TestWatchdogACardChangedAfterItWasDrawnGivesNothing(t *testing.T) {
	c := newClkEnv(t)
	id := c.watchRun("  within:  2h\n")
	c.tickAfter(2 * watchHour)
	card := c.watchCard(id, 0)
	c.answerStandingCard(card, "carol", 8)
	if c.run(id).Phase != PhaseRunning || len(c.cards.closed) != 0 {
		t.Fatalf("an option the card does not have gave an act: %s %v", c.run(id).Phase, c.cards.closed)
	}
	spec, _ := c.srv.posts[card].GetProp("aimost_ask").(map[string]any)
	part := spec["parts"].([]any)[0].(map[string]any)
	opts := part["options"].([]any)
	opts[0], opts[6] = opts[6], opts[0] // "end the run" under the first button
	c.answerStandingCard(card, "carol", 1)
	opts[0], opts[6] = opts[6], opts[0]
	part["rec"] = float64(7)
	c.answerStandingCard(card, "carol", 7)
	part["rec"] = float64(1)
	spec["context"] = "a question about another run"
	c.answerStandingCard(card, "carol", 7)
	if c.run(id).Phase != PhaseRunning || len(c.cards.closed) != 0 {
		t.Fatalf("a changed card gave an act: %s %v", c.run(id).Phase, c.cards.closed)
	}
	spec["context"] = watchLine(id, "0100-pre", 0) + " the same run, another moment"
	c.answerStandingCard(card, "carol", 7)
	spec["context"] = watchLine(id, "0100-pre", c.watchEpAnchor(id))
	spec["parts"] = []any{part, part}
	c.answerStandingCard(card, "carol", 7)
	if c.run(id).Phase != PhaseRunning {
		t.Fatalf("a card of another moment or with two parts gave an act: %s", c.run(id).Phase)
	}
	opts = append(opts, "another way")
	part["options"] = opts
	spec["parts"] = []any{part}
	spec["context"] = watchLine(id, "0100-pre", c.watchEpAnchor(id))
	c.answerStandingCard(card, "carol", 8)
	if c.run(id).Phase != PhaseRunning {
		t.Fatalf("an option the card does not have gave an act: %s", c.run(id).Phase)
	}
}

func (c *clkEnv) watchEpAnchor(id string) int64 {
	c.t.Helper()
	os, err := c.p.store.OrdersOf(OrderWatchdog, id)
	if err != nil || len(os) == 0 {
		c.t.Fatalf("no watchdog order: %v", err)
	}
	return epOf(os[0]).Anchor
}

func TestWatchdogARunThatEndedOtherwiseLosesItsOpenCard(t *testing.T) {
	c := newClkEnv(t)
	id := c.watchRun("  within:  2h\n")
	c.tickAfter(2 * watchHour)
	card := c.watchCard(id, 0)
	bot, _ := c.p.botUserID()
	if _, err := c.p.cancelNow(c.run(id), "carol", "by hand", "rec-1", bot); err != nil {
		t.Fatal(err)
	}
	c.tickAfter(time.Minute)
	if got := c.cards.closed; !isIn(card, got...) {
		t.Fatalf("the card of a run that ended is closed: %v", got)
	}
	if open, _ := c.p.store.OpenOrder(OrderWatchdog, id, c.now.Unix()); open.Card != "" {
		t.Fatalf("and its order is finished: %+v", open)
	}
	c.answerStandingCard(card, "carol", 7)
	if evs := c.evs(id); evs[len(evs)-1] != "cancelled" || strings.Count(strings.Join(evs, ","), "cancelled") != 1 {
		t.Fatalf("a press on it cancels nothing again: %v", evs)
	}
}

func TestWatchdogAnOrderOfAnotherMomentOfTheSameStepIsClosed(t *testing.T) {
	c := newClkEnv(t)
	id := c.watchRun("  within:  2h\n")
	ep := watchEp{Step: "0100-pre", Anchor: 1, Span: 7200}
	if err := c.p.store.AddOrder(Order{Card: "old-card", Kind: OrderWatchdog, Target: id, Why: ep.json(), By: "ai-playbooks", At: c.now.Unix(), ExpiresAt: c.now.Unix() + 86400}); err != nil {
		t.Fatal(err)
	}
	c.tickAfter(time.Minute)
	if !isIn("old-card", c.cards.closed...) {
		t.Fatalf("a card of the same step but another moment is closed: %v", c.cards.closed)
	}
}

func TestWatchdogTheDeadlineCountsFromTheMomentTheStepBecameCurrentNotFromItsStart(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "  within:  2h\n", "")
	id := c.running()
	c.advance(time.Hour)
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0100-pre", "sid": "s1"}); w.code != 200 {
		t.Fatalf("start: %d %s", w.code, w.body)
	}
	c.tickAfter(59 * time.Minute)
	if len(c.watchCards(id)) != 0 {
		t.Fatal("not yet: two hours from the moment the step became current")
	}
	c.tickAfter(time.Minute)
	if len(c.watchCards(id)) != 1 {
		t.Fatalf("two hours after the go, an hour after the start: %d", len(c.watchCards(id)))
	}
}

func TestWatchdogMarksOfTheRoleItselfDoNotResetTheDeadline(t *testing.T) {
	c := newClkEnv(t)
	c.srv.settings["StepStaleAfter"] = "2h"
	c.shareTwo("", "  require  host is up\n", "")
	id := c.running()
	c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0100-pre", "sid": "s1"})
	for i := 0; i < 3; i++ { // the role writes a wait and starts again, every half hour
		c.tickAfter(30 * time.Minute)
		if w := c.mark(id, "bot-alice", map[string]any{"ev": "wait", "step": "0100-pre", "sid": "s1", "why": "require: host is not up"}); w.code != 200 {
			t.Fatalf("wait: %d %s", w.code, w.body)
		}
		if w := c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0100-pre", "sid": "s1"}); w.code != 200 {
			t.Fatalf("start again: %d %s", w.code, w.body)
		}
	}
	if len(c.watchCards(id)) != 0 {
		t.Fatal("not yet")
	}
	c.tickAfter(30 * time.Minute)
	if len(c.watchCards(id)) != 1 {
		t.Fatalf("the role's own marks do not push the deadline: %d (%v)", len(c.watchCards(id)), c.evs(id))
	}
}

func TestWatchdogMarksOfAnotherStepDoNotMoveTheDeadline(t *testing.T) {
	c := newClkEnv(t)
	c.sharedWith("  after:   0100-pre\n", "")
	c.srv.settings["StepStaleAfter"] = "2h"
	id := c.running()
	c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0100-pre", "sid": "s1"})
	c.tickAfter(time.Hour)
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0200-prod", "sid": "s2"}); w.code != 200 {
		t.Fatalf("start the parallel step: %d %s", w.code, w.body)
	}
	c.tickAfter(time.Hour)
	if len(c.watchCards(id)) != 1 || !strings.Contains(c.cards.orders[c.watchCard(id, 0)].Spec["context"].(string), "step 0100-pre ") {
		t.Fatalf("the first step is asked about at its own deadline: %d", len(c.watchCards(id)))
	}
}

func TestWatchdogAPressByAConfirmerWhoIsNotAnApproverIsRefused(t *testing.T) {
	c := newClkEnv(t)
	id := c.watchRun("  within:  2h\n")
	c.srv.settings["Confirmers"] = "alice,mallory"
	c.tickAfter(2 * watchHour)
	card := c.watchCard(id, 0)
	for _, opt := range []int{1, 3, 7} {
		c.answerStandingCard(card, "mallory", opt)
	}
	if c.run(id).Phase != PhaseRunning || len(c.cards.closed) != 0 {
		t.Fatalf("a confirmer who is no approver gave an act: %s %v", c.run(id).Phase, c.cards.closed)
	}
	if holds, _ := c.p.store.OrdersOf(OrderWatchdogHold, id); len(holds) != 0 {
		t.Fatalf("or held the question back: %v", holds)
	}
}

func TestWatchdogAThrottleOfAMinuteBetweenPasses(t *testing.T) {
	c := newClkEnv(t)
	id := c.watchRun("  within:  2h\n")
	c.tickAfter(2*watchHour - 45*time.Second)
	c.tickAfter(45 * time.Second)
	if len(c.watchCards(id)) != 0 {
		t.Fatal("the pass is at most once a minute")
	}
	c.tickAfter(30 * time.Second)
	if len(c.watchCards(id)) != 1 {
		t.Fatal("the next pass asks")
	}
}

// a store that fails the way a database does for a moment
type flakyRuns struct {
	Store
	fail bool
}

func (f *flakyRuns) Run(id string) (Run, error) {
	if f.fail {
		return Run{}, errors.New("connection reset")
	}
	return f.Store.Run(id)
}

func TestWatchdogATransientErrorDoesNotCloseTheCard(t *testing.T) {
	c := newClkEnv(t)
	id := c.watchRun("  within:  2h\n")
	c.tickAfter(2 * watchHour)
	card := c.watchCard(id, 0)
	bot, _ := c.p.botUserID()
	if _, err := c.p.cancelNow(c.run(id), "carol", "by hand", "rec-1", bot); err != nil {
		t.Fatal(err)
	}
	real := c.p.store
	flaky := &flakyRuns{Store: real, fail: true}
	c.p.store = flaky
	c.tickAfter(2 * time.Minute)
	if isIn(card, c.cards.closed...) {
		t.Fatalf("a read that failed for a moment closed the card: %v", c.cards.closed)
	}
	c.p.store = real
	c.tickAfter(2 * time.Minute)
	if !isIn(card, c.cards.closed...) {
		t.Fatalf("a run that is gone closes it when it can be read: %v", c.cards.closed)
	}
}

// a store that cannot keep an order
type noOrders struct {
	Store
	tries int
}

func (n *noOrders) AddOrder(o Order) error {
	if o.Kind == OrderWatchdog {
		n.tries++
		return errors.New("the table is locked")
	}
	return n.Store.AddOrder(o)
}

func TestWatchdogAnOrderThatCannotBeKeptCostsNoCardAndIsTriedAgainWithGrowingPauses(t *testing.T) {
	c := newClkEnv(t)
	id := c.watchRun("  within:  2h\n")
	no := &noOrders{Store: c.p.store}
	c.p.store = no
	counter := &countingCards{Orderer: c.cards}
	c.p.cards = counter
	c.tickAfter(2 * watchHour)
	for i := 0; i < 60; i++ { // an hour, a tick a minute
		c.tickAfter(time.Minute)
	}
	if counter.n != 0 || len(c.watchCards(id)) != 0 || len(c.cards.closed) != 0 {
		t.Fatalf("a table that cannot keep the order is asked before a card is drawn: %d draws, %d cards", counter.n, len(c.watchCards(id)))
	}
	if no.tries < 3 || no.tries > 5 {
		t.Fatalf("tried again after 5m, 10m, 20m, 40m: %d tries in an hour", no.tries)
	}
}

// a card that cannot be drawn
type countingCards struct {
	Orderer
	n    int
	fail bool
}

func (cc *countingCards) Order(o CardOrder) (string, error) {
	cc.n++
	if cc.fail {
		return "", errors.New("the edge is down")
	}
	return cc.Orderer.Order(o)
}

func TestWatchdogACardThatCannotBeDrawnIsTriedAgainWithGrowingPausesAndLeavesNoOpenOrder(t *testing.T) {
	c := newClkEnv(t)
	id := c.watchRun("  within:  2h\n")
	counter := &countingCards{Orderer: c.cards, fail: true}
	c.p.cards = counter
	c.tickAfter(2 * watchHour)
	for i := 0; i < 60; i++ {
		c.tickAfter(time.Minute)
	}
	if counter.n < 3 || counter.n > 5 {
		t.Fatalf("draws in an hour with the edge down: %d", counter.n)
	}
	if open, _ := c.p.store.OpenOrder(OrderWatchdog, id, c.now.Unix()); open.Card != "" {
		t.Fatalf("no order stays open for a card that was not drawn: %+v", open)
	}
	counter.fail = false
	c.tickAfter(time.Hour)
	if len(c.watchCards(id)) != 1 {
		t.Fatalf("when the edge is back the question is asked: %d", len(c.watchCards(id)))
	}
}

func TestWatchdogTheMentionsNameEachAccountOnceAndNeverAWholeChannel(t *testing.T) {
	c := newClkEnv(t)
	id := c.watchRun("")
	run := c.run(id)
	env, err := c.p.clockEnvOf(run)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := c.p.watchMentions(run, env, "0100-pre", []string{"alice", "ALICE", "all", "here", "channel", "carol", "bad name"})
	if !ok || strings.Count(strings.ToLower(got), "@alice ") != 1 || strings.Contains(got, "@all") || strings.Contains(got, "@here") || strings.Contains(got, "@channel") || strings.Contains(got, "bad name") || !strings.Contains(got, "@carol") {
		t.Fatalf("each once, no channel mention: %q", got)
	}
}
func TestWatchdogACardClosedWithNoAnswerIsAsAGoneAsALapsedOne(t *testing.T) {
	c := newClkEnv(t)
	c.srv.settings["StepStaleAfter"] = "2d"
	id := c.watchRun("")
	c.tickAfter(48 * watchHour)
	card := c.watchCard(id, 0)
	if err := c.p.store.FinishOrder(card, c.now.Unix()); err != nil { // closed with no hold: a stand, a window
		t.Fatal(err)
	}
	c.tickAfter(time.Hour)
	if len(c.watchCards(id)) != 1 {
		t.Fatalf("not asked again at once: %d", len(c.watchCards(id)))
	}
	c.tickAfter(72 * watchHour)
	if len(c.watchCards(id)) != 2 {
		t.Fatalf("the next ask is not lost: %d", len(c.watchCards(id)))
	}
}

func TestWatchdogAPressOnACardOfAStepThatMovedOnClosesItAndDoesNothing(t *testing.T) {
	c := newClkEnv(t)
	id := c.watchRun("  within:  2h\n")
	c.tickAfter(2 * watchHour)
	card := c.watchCard(id, 0)
	c.mark(id, "bot-alice", map[string]any{"ev": "done", "step": "0100-pre", "sid": "s1", "proof": "`check` exits 0"})
	c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0200-prod", "sid": "s2"})
	c.answerStandingCard(card, "carol", 7) // no tick between
	if c.run(id).Phase != PhaseRunning {
		t.Fatalf("a press on a card of a step that is done ended the run: %s", c.run(id).Phase)
	}
	if !isIn(card, c.cards.closed...) || c.threadPosts(id, "run moved on") != 1 {
		t.Fatalf("the card is closed and the thread told once: %v", c.cards.closed)
	}
}

func TestWatchdogAskedInTheSameTickAsTheOverdueNoticeIsOnePostAndOneCard(t *testing.T) {
	c := newClkEnv(t)
	id := c.watchRun("  within:  2h\n")
	c.tickAfter(2 * watchHour)
	if c.threadPosts(id, "past its within") != 0 || c.watchPosts(id) != 1 || len(c.watchCards(id)) != 1 {
		t.Fatalf("one post (the watchdog's), one card: overdue %d, watchdog %d", c.threadPosts(id, "past its within"), c.watchPosts(id))
	}
	if !isIn("overdue", c.evs(id)...) {
		t.Fatalf("the overdue is still in the journal: %v", c.evs(id))
	}
}

func TestWatchdogARunWhoseStepStoppedAndWhichStillRunsIsAskedAboutWithNoStep(t *testing.T) {
	e := &clockEnv{steps: []Step{{"num": "a", "who": "x"}}, now: 9000}
	f := Fold{Status: "stopped", Marks: map[string]string{"a": "stop"}}
	evs := []RunEvent{{Ev: "start", Step: "a", TS: 300}, {Ev: "fail", Step: "a", TS: 500}, {Ev: "go-reminded", TS: 800}}
	curs := e.watchSteps(Run{StartedAt: 100}, evs, f, 3600)
	if len(curs) != 1 || curs[0].num != "—" || curs[0].anchor != 500 || curs[0].deadline != 4100 {
		t.Fatalf("no step in hand: the run waits for a person, from the stop mark: %+v", curs)
	}
	if got := e.watchSteps(Run{StartedAt: 100}, evs, Fold{Status: "done", Marks: map[string]string{"a": "done"}}, 3600); got != nil {
		t.Fatalf("a run that is done is not asked about: %+v", got)
	}
}

func TestWatchdogTheLoudPostComesThreeTimesThenOnceAWeekAndNeverStops(t *testing.T) {
	c := newClkEnv(t)
	c.srv.settings["StepStaleAfter"] = "1h"
	id := c.watchRun("")
	loud := func() int {
		n := 0
		for _, p := range c.srv.sent {
			if p.RootId == "" && p.ChannelId == "chan-runs" && strings.Contains(p.Message, id) {
				n++
			}
		}
		return n
	}
	c.tickAfter(watchHour)
	for i := 0; i < 4; i++ { // asks 2 to 5, three days apart
		c.tickAfter(72 * watchHour)
	}
	if loud() != 3 || len(c.watchCards(id)) != 5 {
		t.Fatalf("three loud posts in five asks: %d loud, %d asks", loud(), len(c.watchCards(id)))
	}
	c.tickAfter(72 * watchHour)
	if loud() != 3 || len(c.watchCards(id)) != 5 {
		t.Fatalf("nothing three days later: the gap is a week now: %d %d", loud(), len(c.watchCards(id)))
	}
	c.tickAfter(4 * 24 * watchHour)
	if loud() != 4 || len(c.watchCards(id)) != 6 {
		t.Fatalf("one a week: %d %d", loud(), len(c.watchCards(id)))
	}
	for i := 0; i < 3; i++ {
		c.tickAfter(7 * 24 * watchHour)
	}
	if loud() != 7 || c.threadPosts(id, "stops asking") != 0 {
		t.Fatalf("it never stops while nobody presses: %d", loud())
	}
}

func TestWatchdogARunThatWaitedForItsGoIsNotAskedRightAfterTheGo(t *testing.T) {
	c := newClkEnv(t)
	c.srv.settings["GoWithin"] = "96h"
	c.srv.settings["StepStaleAfter"] = "2h"
	c.shareTwo("", "", "")
	id := c.asked()
	c.advance(48 * watchHour)
	c.pressGo(id, "carol", "yes")
	c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0100-pre", "sid": "s1"})
	c.tickAfter(time.Minute)
	if len(c.watchCards(id)) != 0 {
		t.Fatal("the run was asked for two days ago, its go was given a minute ago")
	}
	c.tickAfter(2 * watchHour)
	if len(c.watchCards(id)) != 1 {
		t.Fatalf("two hours after the go: %d", len(c.watchCards(id)))
	}
}

func TestWatchdogAStepThatWaitedForItsWindowCountsFromItsOpening(t *testing.T) {
	c := newClkEnv(t)
	c.srv.settings["StepStaleAfter"] = "1h"
	c.shareTwo("", "  not-before: 22:00 UTC\n", "")
	id := c.running()
	c.at("2026-12-20T21:59:00Z")
	c.tickAfter(2 * time.Minute) // the window opens at 22:00: the step is ready
	if len(c.watchCards(id)) != 0 {
		t.Fatal("not asked the moment the window opens")
	}
	c.tickAfter(50 * time.Minute)
	if len(c.watchCards(id)) != 0 {
		t.Fatalf("not an hour yet: %d", len(c.watchCards(id)))
	}
	c.tickAfter(11 * time.Minute) // 23:02
	if len(c.watchCards(id)) != 1 {
		t.Fatalf("an hour after the opening: %d (%s)", len(c.watchCards(id)), c.run(id).Phase)
	}
}

func TestWatchdogAPauseOfTheRemindersDoesNotSilenceIt(t *testing.T) {
	c := newClkEnv(t)
	c.srv.settings["StepStaleAfter"] = "1h"
	id := c.watchRun("")
	if w := c.pause(id, "bot-alice", "0100-pre", "a long clean turn", "4h"); w.Code != 200 {
		t.Fatalf("pause: %d %s", w.Code, w.Body.String())
	}
	c.tickAfter(watchHour)
	if len(c.watchCards(id)) != 1 {
		t.Fatalf("a pause silences reminders, not the watchdog: %d", len(c.watchCards(id)))
	}
}

func TestWatchdogWithNobodyToAskItSaysSoInTheRunsChannelAtOnceAndCountsTheTry(t *testing.T) {
	c := newClkEnv(t)
	c.srv.settings["StepStaleAfter"] = "1h"
	id := c.watchRun("  within:  1h\n")
	c.srv.settings["Confirmers"] = "mallory" // a confirmer who is no approver: nobody can answer
	c.tickAfter(watchHour)
	said := func() int {
		n := 0
		for _, p := range c.srv.sent {
			if p.RootId == "" && p.ChannelId == "chan-runs" && strings.Contains(p.Message, "nobody can answer") && strings.Contains(p.Message, id) {
				n++
			}
		}
		return n
	}
	if said() != 1 || len(c.watchCards(id)) != 0 {
		t.Fatalf("one loud post, no card: %d %d", said(), len(c.watchCards(id)))
	}
	if c.threadPosts(id, "past its within") != 1 {
		t.Fatalf("the overdue notice is said: the watchdog posted nothing in the thread: %q", c.lastPost(id))
	}
	for i := 0; i < 20; i++ {
		c.tickAfter(5 * time.Minute)
	}
	if said() != 1 {
		t.Fatalf("not at every pass: %d", said())
	}
	c.tickAfter(72 * watchHour)
	if said() != 2 {
		t.Fatalf("the next try comes after three days: %d", said())
	}
	orders, _ := c.p.store.OrdersOf(OrderWatchdog, id)
	if len(orders) != 2 {
		t.Fatalf("the tries are counted as asks that lapsed: %d", len(orders))
	}
}

func TestWatchdogAHoldOnOneStepDoesNotSilenceAnother(t *testing.T) {
	c := newClkEnv(t)
	c.sharedWith("  after:   0100-pre\n", "")
	c.srv.settings["StepStaleAfter"] = "2h"
	id := c.running()
	c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0100-pre", "sid": "s1"})
	c.advance(time.Hour)
	c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0200-prod", "sid": "s2"})
	c.tickAfter(time.Hour) // A is stale
	a := c.watchCard(id, 0)
	if !strings.Contains(c.cards.orders[a].Spec["context"].(string), "step 0100-pre ") {
		t.Fatalf("the first question is about the first step")
	}
	c.answerStandingCard(a, "carol", 4) // postpone A for a day
	c.tickAfter(time.Hour)              // B is stale now, its own count
	if len(c.watchCards(id)) != 2 || !strings.Contains(c.cards.orders[c.watchCard(id, 1)].Spec["context"].(string), "step 0200-prod ") {
		t.Fatalf("a hold on A does not silence B: %d cards", len(c.watchCards(id)))
	}
}

func TestWatchdogAFailAndRetryOfTheSameStepIsNoNewCountButALoopPassIs(t *testing.T) {
	steps := []Step{{"num": "a", "who": "x", "if_not": map[string]any{"kind": "fix"}}}
	e := &clockEnv{steps: steps, now: 100000, digest: "d"}
	f := Fold{Marks: map[string]string{"a": "run"}, Status: "running"}
	evs := []RunEvent{{Ev: "start", Step: "a", TS: 1000}, {Ev: "fail", Step: "a", TS: 2000}, {Ev: "start", Step: "a", TS: 2100},
		{Ev: "fail", Step: "a", TS: 3000}, {Ev: "start", Step: "a", TS: 3100}}
	got := e.watchSteps(Run{StartedAt: 500}, evs, f, 3600)
	if len(got) != 1 || got[0].anchor != 500 {
		t.Fatalf("a retry after a failure of the step itself is the same count: %+v", got)
	}
}

func TestWatchdogAPressOnACardPastItsLifeChangesNothing(t *testing.T) {
	c := newClkEnv(t)
	c.srv.settings["StepStaleAfter"] = "1h"
	id := c.watchRun("")
	c.tickAfter(watchHour)
	card := c.watchCard(id, 0)
	c.advance(2 * watchHour) // the card lived an hour
	c.answerStandingCard(card, "carol", 7)
	if c.run(id).Phase != PhaseRunning {
		t.Fatalf("a card past its life ended the run: %s", c.run(id).Phase)
	}
}

func TestWatchdogASecondAnswerSaysNothingWhenAnotherHoldsTheQuestionAlready(t *testing.T) {
	c := newClkEnv(t)
	id := c.watchRun("  within:  2h\n")
	c.tickAfter(2 * watchHour)
	card := c.watchCard(id, 0)
	ep := epOf(Order{Why: func() string { os, _ := c.p.store.OrdersOf(OrderWatchdog, id); return os[0].Why }()})
	if err := c.p.store.AddOrder(Order{Card: "hold:other", Kind: OrderWatchdogHold, Target: id, Why: ep.json(), By: "alice", At: c.now.Unix(), ExpiresAt: c.now.Unix() + 3600}); err != nil {
		t.Fatal(err)
	}
	before := len(c.srv.sent)
	c.answerStandingCard(card, "carol", 3)
	for _, p := range c.srv.sent[before:] {
		if strings.Contains(p.Message, "Ожидание") || strings.Contains(p.Message, "отложен") || strings.Contains(p.Message, "postponed") || strings.Contains(p.Message, "keeps waiting") {
			t.Fatalf("a post that says the question is held for a time that is not the real one: %q", p.Message)
		}
	}
}

func TestWatchdogTheCountBeginsAtTheGoAndAtTheLeavingOfTheQueue(t *testing.T) {
	step := Step{"num": "a", "who": "x"}
	e := &clockEnv{steps: []Step{step}, digest: "d"}
	if got := e.watchStart(Run{StartedAt: 100, GoAt: 5000}, nil, step, "a"); got != 5000 {
		t.Fatalf("a run that was asked for at 100 and given its go at 5000: %d", got)
	}
	evs := []RunEvent{{Ev: "run-started", TS: 6000}}
	if got := e.watchStart(Run{StartedAt: 100, GoAt: 5000}, evs, step, "a"); got != 6000 {
		t.Fatalf("a run that waited in the queue for its lock: %d", got)
	}
}
