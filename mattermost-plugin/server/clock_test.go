package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

// Slice 3 of playbook-plugin-run, "the clocks" (design.md, Decisions 22 to 25): the plugin's tick, the reminders and the lapse of a go card, the
// window of a step, the waiting of a ready step, `within:`, the plan that stood, the budget of the plugin's posts and the quiet hours.
// The time is the test's: nothing sleeps, and every test moves the clock by hand and ticks.

// rollTwo is a rollout in two steps, staging then prod; the keys of each step (a window, a within) are put after its `say`.
const rollTwo = `# Plan: roll a release
Goal: the release runs on both tiers
Approvers: alice, carol
Curator: alice-ops
%s
## Proposal
**Why.** w
**What changes.** c
**What does not change.** n
**Risks.** r
**Rollback.** b

` + "```plan" + `
step 0100-pre
  who:     alice-builder
  say:     Roll staging
%s  do       roll staging
  ensure   ` + "`check`" + ` exits 0
  else     stop

step 0200-prod
  who:     alice-builder
  after:   0100-pre
  say:     Roll prod
%s  do       roll prod
  ensure   ` + "`check`" + ` exits 0
  else     stop
` + "```" + `
`

type clkEnv struct {
	*trigEnv
	now time.Time
}

func at(t *testing.T, iso string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func newClkEnv(t *testing.T) *clkEnv {
	e := newTrigEnv(t)
	c := &clkEnv{trigEnv: e, now: at(t, "2026-12-20T10:00:00Z")}
	e.p.clock = func() time.Time { return c.now }
	e.srv.users["edge"] = "edge-bot"
	e.srv.settings["GoWithin"] = "24h" // the clock tests below were written for a day; the default (30m) is tested in cardttl_test.go
	return c
}

func (c *clkEnv) at(iso string)             { c.now = at(c.t, iso) }
func (c *clkEnv) advance(d time.Duration)   { c.now = c.now.Add(d) }
func (c *clkEnv) tick()                     { c.p.Tick() }
func (c *clkEnv) tickAfter(d time.Duration) { c.advance(d); c.p.Tick() }

// shareTwo shares `roll` as the plan of two steps and agrees to it.
func (c *clkEnv) shareTwo(headers, k1, k2 string) {
	c.t.Helper()
	text := fmt.Sprintf(rollTwo, headers, k1, k2)
	w := c.do("POST", "/api/v1/playbooks/"+c.name+"/versions", "bot-alice", map[string]any{"text": text, "structure": "{}",
		"files": []map[string]any{file("plan", "plan.md", text)}})
	if w.Code != http.StatusCreated && w.Code != http.StatusOK {
		c.t.Fatalf("share: %d %s", w.Code, w.Body.String())
	}
	c.refresh()
	c.agreeLatest()
}

// asked asks for a run as the approver alice and returns its id.
func (c *clkEnv) asked() string { return c.requested("alice", nil) }

// running asks and presses the go: the run is running.
func (c *clkEnv) running() string {
	c.t.Helper()
	id := c.asked()
	c.pressGo(id, "carol", "yes")
	if r := c.run(id); r.Phase != PhaseRunning {
		c.t.Fatalf("the run is %s, not running (events %v)", r.Phase, c.evs(id))
	}
	return id
}

func (c *clkEnv) rows(id string) string {
	c.t.Helper()
	rs, err := c.p.store.Clocks(id)
	if err != nil {
		c.t.Fatal(err)
	}
	var out []string
	for _, r := range rs {
		mark := ""
		if r.FiredAt > 0 {
			mark = "*"
		}
		out = append(out, fmt.Sprintf("%s/%s/%d%s", r.Kind, r.Step, r.N, mark))
	}
	return strings.Join(out, " ")
}

func (c *clkEnv) due(id, kind string) int64 {
	c.t.Helper()
	rs, _ := c.p.store.Clocks(id)
	for _, r := range rs {
		if r.Kind == kind && r.FiredAt == 0 {
			return r.DueAt
		}
	}
	c.t.Fatalf("no %s row in %s", kind, c.rows(id))
	return 0
}

// threadPosts counts the posts of the run's thread that hold the text.
func (c *clkEnv) threadPosts(id, substr string) int {
	n := 0
	root := c.run(id).Thread
	for _, p := range c.srv.sent {
		if p.RootId == root && strings.Contains(p.Message, substr) {
			n++
		}
	}
	return n
}

// told counts the posts of the run threads that mention the account and hold the text: what a person is told is said in the thread, never in a
// direct message (design.md, Decision 37).
func (c *clkEnv) told(user, substr string) int {
	n := 0
	for _, p := range c.srv.sent {
		if p.RootId != "" && strings.Contains(p.Message, "@"+user+" ") && strings.Contains(p.Message, substr) {
			n++
		}
	}
	return n
}

// untilStood lets the clocks run, half an hour at a time (the longest gap of a chain), until the run stands.
func (c *clkEnv) untilStood(id string) {
	c.t.Helper()
	for i := 0; i < 12 && c.run(id).Phase == PhaseRunning; i++ {
		c.tickAfter(30 * time.Minute)
	}
}

func (c *clkEnv) mark(id, user string, b map[string]any) *httpResult {
	w := c.do("POST", "/api/v1/runs/"+id+"/marks", user, b)
	return &httpResult{w.Code, w.Body.String()}
}

type httpResult struct {
	code int
	body string
}

// pressCard presses a card of the edge as `user`: the record is a post of the edge in the run's thread, newer than what is there, as the edge makes it.
func (c *clkEnv) pressCard(id, cardID, user, answer string) {
	c.t.Helper()
	o := c.cards.orders[cardID]
	line := o.Spec["commands"].([]string)[0]
	card := c.srv.posts[cardID]
	rec := c.press(card, pressOpts{user: user, answer: answer, requester: "pbot", id: o.ID, block: []any{line}})
	c.srv.seq++
	rec.RootId, rec.CreateAt = c.run(id).Thread, int64(c.srv.seq)
	if c.inCard {
		c.p.MessageHasBeenUpdated(nil, card, nil)
	} else {
		c.p.MessageHasBeenPosted(nil, rec)
	}
}

// pressGo presses the latest go card of the run.
func (c *clkEnv) pressGo(id, user, answer string) {
	c.t.Helper()
	card, _ := c.lastCard()
	c.pressCard(id, card, user, answer)
}

// pressStand presses the card that asks what a run that stands is to do.
func (c *clkEnv) pressStand(id, user, answer string) {
	c.t.Helper()
	r := c.run(id)
	if r.StandCard == "" {
		c.t.Fatalf("run %s has no stand card (it is %s)", id, r.Phase)
	}
	c.pressCard(id, r.StandCard, user, answer)
}

// personSays is a post of a person in the run's thread: the count of the posts of agents begins again.
func (c *clkEnv) personSays(id, user string) {
	c.srv.seq++
	run := c.run(id)
	post := &model.Post{Id: fmt.Sprintf("post%d", c.srv.seq), UserId: user, RootId: run.Thread, ChannelId: run.Channel, Message: "looking", CreateAt: int64(c.srv.seq)}
	c.srv.posts[post.Id] = post
}

// ── the go card: its reminders and its lapse ──────────────────────────────────────────────────────────────────────────

func TestClockTheGoCardIsRemindedThreeTimesWithDoublingGaps(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.asked()
	if got := c.rows(id); got != "go-remind//1 go-lapse//0" {
		t.Fatalf("a go card starts its two clocks: %s", got)
	}
	if got := c.due(id, ClockGoRemind) - c.now.Unix(); got != 3600 {
		t.Fatalf("the first reminder is RemindEvery after the card: %d", got)
	}
	c.tickAfter(59 * time.Minute)
	if c.threadPosts(id, "still waits for a press") != 0 {
		t.Fatal("not yet")
	}
	c.tickAfter(time.Minute) // 1h
	if c.threadPosts(id, "still waits for a press") != 1 || !c.said("@alice @carol") {
		t.Fatalf("the approvers are reminded in the thread: %v", c.srv.sent[len(c.srv.sent)-1].Message)
	}
	if got := c.due(id, ClockGoRemind) - c.now.Unix(); got != 7200 {
		t.Fatalf("the gap doubles: %d", got)
	}
	c.tickAfter(2 * time.Hour)
	c.tickAfter(4 * time.Hour)
	c.tickAfter(8 * time.Hour) // nothing more: three at most
	if n := c.threadPosts(id, "still waits for a press"); n != 3 {
		t.Fatalf("three reminders, not %d", n)
	}
	if c.rows(id) != "go-remind//1* go-lapse//0 go-remind//2* go-remind//3*" {
		t.Fatalf("the rows: %s", c.rows(id))
	}
	if got := strings.Join(c.evs(id), ","); got != "run-requested,go-ordered,go-reminded,go-reminded,go-reminded" {
		t.Fatalf("the timeline has the reminders: %s", got)
	}
}

func TestClockAPressedGoCancelsTheClocks(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("Lock: prod", "", "")
	a := c.asked()
	c.pressGo(a, "carol", "yes")
	b := c.asked()
	c.pressGo(b, "alice", "yes")
	if c.run(b).Phase != PhaseQueued || c.rows(b) != "" {
		t.Fatalf("a queued run has no clock of the go card: %s %s", c.run(b).Phase, c.rows(b))
	}
	c.tickAfter(30 * time.Hour) // past GoWithin and every reminder
	if r := c.run(b); r.Phase != PhaseQueued {
		t.Fatalf("a queued run does not lapse: %s", r.Phase)
	}
	if c.threadPosts(b, "still waits for a press") != 0 || c.threadPosts(b, "lapsed") != 0 {
		t.Fatal("no reminder and no lapse for a run that was pressed")
	}
}

func TestClockADeclineCancelsTheClocks(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.asked()
	c.pressGo(id, "carol", "no")
	if c.run(id).Phase != PhaseDeclined || c.rows(id) != "" {
		t.Fatalf("%s %s", c.run(id).Phase, c.rows(id))
	}
	c.tickAfter(30 * time.Hour)
	if c.run(id).Phase != PhaseDeclined {
		t.Fatal("a declined run stays declined")
	}
}

func TestClockNobodyPressesTheRunLapses(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.asked()
	card := c.run(id).GoCard
	c.tickAfter(23 * time.Hour)
	if c.run(id).Phase != PhaseRequested {
		t.Fatal("not yet")
	}
	c.tickAfter(time.Hour) // GoWithin
	r := c.run(id)
	if r.Phase != PhaseLapsed {
		t.Fatalf("the run lapses: %s", r.Phase)
	}
	if !contains(c.cards.closed, card) {
		t.Fatalf("the card is closed: %v", c.cards.closed)
	}
	if c.told("alice", "lapsed") != 1 {
		t.Fatalf("the requester is told in the thread: %v", c.srv.sent[len(c.srv.sent)-1])
	}
	if c.threadPosts(id, "lapsed") != 1 {
		t.Fatal("the thread says it")
	}
	if strings.Contains(c.rows(id), "go-remind//2 ") || strings.Contains(c.rows(id), "go-remind//3") {
		t.Fatalf("the reminders are cancelled: %s", c.rows(id))
	}
	c.tickAfter(48 * time.Hour)
	if got := c.evs(id); got[len(got)-1] != "go-lapsed" {
		t.Fatalf("it lapses once: %v", got)
	}
	// a press that comes after the lapse starts nothing
	c.pressGo(id, "carol", "yes")
	if c.run(id).Phase != PhaseLapsed {
		t.Fatal("a lapsed run is final")
	}
}

func TestClockAGoCardWithNoAgreementDoesNotLapse(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	c.shareTwo("Go: approvers", "", "") // version 2, not agreed... shareTwo agrees; undo by sharing once more without the agreement
	text := fmt.Sprintf(rollTwo, "Go: approvers\nNight: go", "", "")
	c.do("POST", "/api/v1/playbooks/roll/versions", "bot-alice", map[string]any{"text": text, "structure": "{}", "files": []map[string]any{file("plan", "plan.md", text)}})
	c.refresh()
	id := c.asked()
	if c.run(id).GoCard != "" || c.rows(id) != "" {
		t.Fatalf("no card and no clock while it waits for the agreement: %s", c.rows(id))
	}
	c.tickAfter(48 * time.Hour)
	if c.run(id).Phase != PhaseRequested {
		t.Fatalf("it waits, it does not lapse: %s", c.run(id).Phase)
	}
}

// ── downtime, retries ───────────────────────────────────────────────────────────────────────────────────────────────────

func TestClockAfterDowntimeAnOverdueClockFiresOnceNotOncePerPeriod(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.asked()
	// the plugin is down for ten hours: the reminder is overdue by nine periods of RemindEvery
	c.advance(10 * time.Hour)
	c.tick()
	if n := c.threadPosts(id, "still waits for a press"); n != 1 {
		t.Fatalf("one reminder after the downtime, not %d", n)
	}
	c.tick()
	c.tickAfter(time.Minute)
	if n := c.threadPosts(id, "still waits for a press"); n != 1 {
		t.Fatalf("the next tick adds none: %d", n)
	}
	if got := c.due(id, ClockGoRemind) - c.now.Unix(); got < 7100 || got > 7200 {
		t.Fatalf("the next one is a gap from now, not from the missed time: %d", got)
	}
}

func TestClockTheLapseAndAReminderBothDueAfterDowntimeSayOnlyTheLapse(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.asked()
	c.advance(40 * time.Hour)
	c.tick()
	if c.run(id).Phase != PhaseLapsed || c.threadPosts(id, "still waits for a press") != 0 {
		t.Fatalf("%s, reminders %d", c.run(id).Phase, c.threadPosts(id, "still waits for a press"))
	}
}

func TestClockAReminderOfACardThatIsNotTheRunsCardAnyMoreIsNotPosted(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.asked()
	run := c.run(id)
	if run.GoCard == "" || run.GoCard == "old-card" {
		t.Fatalf("the run has its own card: %q", run.GoCard)
	}
	// a row that was made for a card the run has left (a reminder that the refusal of a press did not take away)
	if _, _, err := c.p.store.Transit(id, run.Lock, c.now.Unix(), func(TransitCtx) (Transition, error) {
		return Transition{Clocks: []Clock{{Kind: ClockGoRemind, Performer: "old-card", DueAt: c.now.Unix() - 1, N: 1}}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	c.tick()
	if n := c.threadPosts(id, "still waits for a press"); n != 0 {
		t.Fatalf("the card of the row is not the run's card: nothing to remind of, %d posts", n)
	}
	if !strings.Contains(c.rows(id), ClockGoRemind+"//1*") {
		t.Fatalf("the stale row is spent: %s", c.rows(id))
	}
}

func TestClockAFailedPostIsRetriedAndNeverDuplicated(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.asked()
	fail := true
	c.srv.failPost = func(p *model.Post) bool { return fail && strings.Contains(p.Message, "still waits for a press") }
	c.tickAfter(time.Hour)
	if c.threadPosts(id, "still waits for a press") != 0 || c.rows(id) != "go-remind//1* go-lapse//0 go-remind//2" {
		t.Fatalf("the row fired and its post failed: %s", c.rows(id))
	}
	if len(c.evs(id)) != 3 {
		t.Fatalf("the event is written once, in the step that fires: %v", c.evs(id))
	}
	c.tickAfter(30 * time.Second) // the server is still busy
	fail = false
	c.tickAfter(30 * time.Second)
	if n := c.threadPosts(id, "still waits for a press"); n != 1 {
		t.Fatalf("exactly one post exists, not %d", n)
	}
	c.tickAfter(time.Minute)
	if n := c.threadPosts(id, "still waits for a press"); n != 1 || len(c.evs(id)) != 3 {
		t.Fatalf("and it stays one: %d", n)
	}
	// the plugin died between the post and the mark: the row says it is not delivered, the thread says it is
	rs, _ := c.p.store.Clocks(id)
	mem := c.p.store.(*MemoryStore)
	for i := range mem.clocks {
		if mem.clocks[i].ID == rs[0].ID {
			mem.clocks[i].PostedAt = 0
		}
	}
	c.tickAfter(time.Minute)
	if n := c.threadPosts(id, "still waits for a press"); n != 1 {
		t.Fatalf("a post that is in the thread is not made again: %d", n)
	}
}

func TestClockANoticeThatCannotBeDeliveredForADayIsGivenUp(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.asked()
	c.srv.failPost = func(p *model.Post) bool { return strings.Contains(p.Message, "still waits for a press") }
	c.tickAfter(time.Hour)
	tries := func() int {
		n := 0
		for _, l := range c.srv.logs {
			if strings.Contains(l, "tries again") {
				n++
			}
		}
		return n
	}
	c.tickAfter(time.Minute)
	if tries() < 2 {
		t.Fatalf("it is tried at every tick: %v", c.srv.logs)
	}
	c.tickAfter(23 * time.Hour)
	c.tickAfter(2 * time.Hour)
	before := tries()
	c.tickAfter(time.Minute)
	if tries() != before || !strings.Contains(strings.Join(c.srv.logs, "|"), "given up") {
		t.Fatalf("after a day it is given up: %v", c.srv.logs)
	}
	_ = id
}

func TestClockATickIsOneRunOfTheClocksAtATimeAndSaysWhenItRan(t *testing.T) {
	c := newClkEnv(t)
	if at, _ := c.p.store.LastTick(); at != 0 {
		t.Fatal("no tick yet")
	}
	c.tick()
	if at, _ := c.p.store.LastTick(); at != c.now.Unix() {
		t.Fatalf("the tick is noted: %d", at)
	}
	var started []time.Duration
	c.p.schedule = func(p *Plugin) (closer, error) {
		started = append(started, p.clockSettings().TickEvery)
		return nil, nil
	}
	if err := c.p.startClocks(); err != nil || len(started) != 1 || started[0] != 30*time.Second {
		t.Fatalf("the tick is started once, every TickSeconds (30 by default): %v %v", started, err)
	}
	c.srv.settings["TickSeconds"] = "5"
	if got := c.p.clockSettings().TickEvery; got != 5*time.Second {
		t.Fatalf("TickSeconds: %v", got)
	}
}

func TestClockTheClocksStalledAreSeenOnThePage(t *testing.T) {
	c := newClkEnv(t)
	get := func() map[string]any { return decode(t, c.do("GET", "/api/v1/clocks", "alice", nil)) }
	if m := get(); m["stalled"] != true || m["last_tick"].(float64) != 0 {
		t.Fatalf("no tick has ever run: %v", m)
	}
	c.tick()
	if m := get(); m["stalled"] != false || int64(m["last_tick"].(float64)) != c.now.Unix() {
		t.Fatalf("just ticked: %v", m)
	}
	c.advance(59 * time.Second)
	if get()["stalled"] != false {
		t.Fatal("a minute is not yet a stall")
	}
	c.advance(2 * time.Minute)
	if get()["stalled"] != true {
		t.Fatal("three minutes with no tick is")
	}
	if w := c.do("GET", "/api/v1/clocks", "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("no account: %d", w.Code)
	}
}

// ── the window ─────────────────────────────────────────────────────────────────────────────────────────────────────────

const window3to5 = "  not-before: 03:00 UTC\n  not-after: 05:00 UTC\n"

func TestWindowGoAfterTheWindowTheRunStandsAndAskedForTheCard(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", window3to5, "")
	c.at("2026-12-20T08:00:00Z")
	id := c.asked()
	c.at("2026-12-20T08:10:00Z")
	c.pressGo(id, "carol", "yes")
	r := c.run(id)
	if r.Phase != PhaseStood || r.StoodAt != c.now.Unix() || r.StandCard == "" {
		t.Fatalf("the step is not ready, the run stands, a card asks: %+v", r)
	}
	if got := strings.Join(c.evs(id), ","); got != "run-requested,go-ordered,go-pressed,run-started,stood,stand-card" {
		t.Fatalf("%s", got)
	}
	last, _ := c.p.store.RunEvents(id)
	if st := last[len(last)-2]; st.Step != "0100-pre" || st.Value != CauseWindow || !strings.Contains(st.Why, "the window of step 0100-pre passed") {
		t.Fatalf("the reason: %+v", st)
	}
	if c.threadPosts(id, "Ready now") != 0 && strings.Contains(c.lastPost(id), "@alice-builder") {
		t.Fatalf("nobody is called to a step that cannot run: %s", c.lastPost(id))
	}
	o := c.cards.orders[r.StandCard]
	if strings.Join(o.To, ",") != "alice,carol" || !strings.Contains(o.Spec["why"].(string), "new window") || !strings.Contains(o.Spec["do"].(string), "0100-pre") {
		t.Fatalf("the card offers run now, a new window or stop: %v", o)
	}
	// it holds its lock and a mark refused for the window
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0100-pre", "sid": "s1"}); w.code != http.StatusConflict || !strings.Contains(w.body, "after its window") {
		t.Fatalf("the start is refused: %d %s", w.code, w.body)
	}
}

func (c *clkEnv) lastPost(id string) string {
	root := c.run(id).Thread
	last := ""
	for _, p := range c.srv.sent {
		if p.RootId == root {
			last = p.Message
		}
	}
	return last
}

func TestWindowGoBeforeTheWindowTheStepIsReadyAtItsTimeAndItsActorIsMentionedOnce(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "  not-before: 22:00 UTC\n", "")
	c.at("2026-12-20T14:00:00Z")
	id := c.running()
	if strings.Contains(c.lastPost(id), "Ready now") {
		t.Fatalf("not ready at 14:00: %s", c.lastPost(id))
	}
	if got := c.due(id, ClockWindow); got != at(t, "2026-12-20T22:00:00Z").Unix() {
		t.Fatalf("the window clock is at the time: %d", got)
	}
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0100-pre", "sid": "s1"}); w.code != http.StatusConflict || !strings.Contains(w.body, "before its window") {
		t.Fatalf("a start before the window is refused: %d %s", w.code, w.body)
	}
	c.at("2026-12-20T21:59:59Z")
	c.tick()
	if c.threadPosts(id, "ready") != 0 {
		t.Fatal("not yet")
	}
	c.at("2026-12-20T22:00:00Z")
	c.tick()
	if n := c.threadPosts(id, "@alice-builder"); n < 1 || !strings.Contains(c.lastPost(id), "step 0100-pre") {
		t.Fatalf("the actor is mentioned at 22:00: %q", c.lastPost(id))
	}
	before := c.threadPosts(id, "@alice-builder")
	c.tick()
	if c.threadPosts(id, "@alice-builder") != before {
		t.Fatal("once")
	}
	if !strings.Contains(c.rows(id), "ready-wait/0100-pre/1") {
		t.Fatalf("a ready step starts its waiting: %s", c.rows(id))
	}
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0100-pre", "sid": "s1"}); w.code != http.StatusOK {
		t.Fatalf("a start inside the window: %d %s", w.code, w.body)
	}
	if strings.Contains(c.rows(id), "ready-wait/0100-pre/1 ") && !strings.Contains(c.rows(id), "ready-wait/0100-pre/1*") {
		t.Fatalf("a start ends the waiting: %s", c.rows(id))
	}
}

func TestWindowATimeThatPassedMakesTheStepReadyAtOnce(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", window3to5, "")
	c.at("2026-12-20T04:00:00Z") // the go is pressed inside the window: the not-before is behind
	id := c.running()
	if !strings.Contains(c.lastPost(id), "@alice-builder") || !strings.Contains(c.lastPost(id), "step 0100-pre") {
		t.Fatalf("the actor is called at the go: %q", c.lastPost(id))
	}
	if strings.Contains(c.rows(id), "window/0100-pre/0 ") || !strings.Contains(c.rows(id), "window-close/0100-pre/0") || !strings.Contains(c.rows(id), "ready-wait/0100-pre/1") {
		t.Fatalf("no clock waits for a time that has passed; the close and the waiting do: %s", c.rows(id))
	}
}

func TestWindowTheCloseOfTheWindowStandsTheRunWhenTheStepWasNotStarted(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", window3to5, "")
	c.at("2026-12-20T02:00:00Z")
	id := c.running()
	if !strings.Contains(c.rows(id), "window/0100-pre/0") || !strings.Contains(c.rows(id), "window-close/0100-pre/0") {
		t.Fatalf("both clocks: %s", c.rows(id))
	}
	c.at("2026-12-20T03:00:00Z")
	c.tick() // the step is ready; the actor does not start it
	c.at("2026-12-20T04:59:59Z")
	c.tick()
	if c.run(id).Phase != PhaseRunning {
		t.Fatalf("%s", c.run(id).Phase)
	}
	c.at("2026-12-20T05:00:00Z")
	c.tick()
	r := c.run(id)
	if r.Phase != PhaseStood || r.StandCard == "" {
		t.Fatalf("it stands at the close: %+v", r)
	}
}

func TestQuietTheCloseOfAClosedWindowStandsTheRunInTheMorningNotAtNight(t *testing.T) {
	c := newClkEnv(t)
	c.srv.settings["QuietFrom"], c.srv.settings["QuietTo"], c.srv.settings["QuietZone"] = "22:00", "08:00", "UTC"
	c.shareTwo("Night: go", window3to5, "")
	c.at("2026-12-20T02:00:00Z")
	id := c.running()
	c.at("2026-12-20T03:00:00Z")
	c.tick() // the step is ready; the actor does not start it
	c.at("2026-12-20T05:00:00Z")
	c.tick() // the window is closed now, and it is night: no window is open, the stand waits
	if c.run(id).Phase != PhaseRunning {
		t.Fatalf("a run is not stood at night when no window is open: %s", c.run(id).Phase)
	}
	c.at("2026-12-20T08:00:00Z")
	c.tick()
	if c.run(id).Phase != PhaseStood {
		t.Fatalf("it stands in the morning: %s", c.run(id).Phase)
	}
}

func TestWindowAStartedStepIsNotStoodByTheCloseOfItsWindow(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", window3to5, "")
	c.at("2026-12-20T03:30:00Z")
	id := c.running()
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0100-pre", "sid": "s1"}); w.code != http.StatusOK {
		t.Fatalf("%d %s", w.code, w.body)
	}
	c.at("2026-12-20T05:30:00Z")
	c.tick()
	if c.run(id).Phase != PhaseRunning {
		t.Fatalf("a step that started in its window runs on: %s", c.run(id).Phase)
	}
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "done", "step": "0100-pre", "sid": "s1", "proof": "`check` exits 0"}); w.code != http.StatusOK {
		t.Fatalf("its done is taken: %d %s", w.code, w.body)
	}
}

func TestWindowRunNowFromTheCardLetsTheStepStartAndMentionsItsActor(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", window3to5, "")
	c.at("2026-12-20T08:00:00Z")
	id := c.asked()
	c.pressGo(id, "carol", "yes")
	c.advance(10 * time.Minute)
	c.pressStand(id, "alice", "yes")
	r := c.run(id)
	if r.Phase != PhaseRunning || r.StandCard != "" || r.StoodAt != 0 || r.StoodTotal != 600 {
		t.Fatalf("the run runs again and says how long it stood: %+v", r)
	}
	if !strings.Contains(c.lastPost(id), "@alice-builder") {
		t.Fatalf("the actor is called: %s", c.lastPost(id))
	}
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0100-pre", "sid": "s1"}); w.code != http.StatusOK {
		t.Fatalf("the start is allowed after the person said run now: %d %s", w.code, w.body)
	}
	if !contains(c.evs(id), "window-override") {
		t.Fatalf("%v", c.evs(id))
	}
}

func TestWindowStopFromTheCardStopsTheRun(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", window3to5, "")
	c.at("2026-12-20T08:00:00Z")
	id := c.asked()
	c.pressGo(id, "carol", "yes")
	c.pressStand(id, "carol", "no")
	if r := c.run(id); r.Phase != "stopped" {
		t.Fatalf("%s", r.Phase)
	}
	d := decode(t, c.do("GET", "/api/v1/runs/"+id, "alice", nil))
	if d["state"] != "stopped" {
		t.Fatalf("the page: %v", d["state"])
	}
	for _, r := range rowsOf(c, id) {
		if r.FiredAt == 0 {
			t.Fatalf("a stopped run keeps no clock that has not fired: %s", c.rows(id))
		}
	}
	if got := c.evs(id); !contains(got, "stop") || got[len(got)-1] == "stood" {
		t.Fatalf("the stop is a line of the run: %v", got)
	}
}

func TestWindowAPressOfAStrangerOnTheStandCardChangesNothing(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", window3to5, "")
	c.at("2026-12-20T08:00:00Z")
	id := c.asked()
	c.pressGo(id, "carol", "yes")
	card := c.run(id).StandCard
	c.pressStand(id, "mallory", "yes")
	if r := c.run(id); r.Phase != PhaseStood || r.StandCard == "" {
		t.Fatalf("a stranger runs nothing: %+v", r)
	}
	c.pressStand(id, "alice", "yes")
	if c.run(id).Phase != PhaseRunning {
		t.Fatal("an approver does")
	}
	c.pressCard(id, card, "carol", "no") // the card is closed: a late press is nothing
	if c.run(id).Phase != PhaseRunning {
		t.Fatal("one press decides")
	}
}

// ── a ready step, within, the plan that stood ────────────────────────────────────────────────────────────────────────

func TestStoodNobodyTakesAReadyStepAfterTheWaitingChain(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.running()
	if c.threadPosts(id, "@alice-builder") != 1 || !strings.Contains(c.rows(id), "ready-wait/0100-pre/1") {
		t.Fatalf("the announcement is the first mention and the waiting starts: %s", c.rows(id))
	}
	c.tickAfter(15 * time.Minute)
	if got := c.due(id, ClockReadyWait) - c.now.Unix(); got != 30*60 {
		t.Fatalf("the gap doubles: %d seconds to the second mention", got)
	}
	for _, want := range []int64{30, 30, 30, 30} { // and stops at half an hour: never longer, never every few minutes
		c.tickAfter(30 * time.Minute)
		if got := c.due(id, ClockReadyWait) - c.now.Unix(); got != want*60 {
			t.Fatalf("the gap stays at half an hour: %d", got)
		}
	}
	if n := countOf(c.evs(id), "step-nudged"); n != 5 {
		t.Fatalf("the actor is mentioned again five times by now: %d", n)
	}
	if c.run(id).Phase != PhaseRunning {
		t.Fatal("not stood yet")
	}
	c.tickAfter(30 * time.Minute)
	if n := countOf(c.evs(id), "step-nudged"); n != 6 {
		t.Fatalf("six mentions in all: %d", n)
	}
	if c.threadPosts(id, "Status of run") != 1 || c.srv.updates < 2 || c.threadPosts(id, "still waits for @") > 3 {
		t.Fatalf("what the thread cannot take is one status post edited in place (%d edits, %d status, %d)", c.srv.updates, c.threadPosts(id, "Status of run"), c.threadPosts(id, "still waits for @"))
	}
	c.tickAfter(30 * time.Minute)
	r := c.run(id)
	if r.Phase != PhaseStood || r.StandCard == "" {
		t.Fatalf("the chain ended: %+v", r)
	}
	if st := lastStood(c, id); st.Value != CauseReady || st.Step != "0100-pre" {
		t.Fatalf("the cause: %+v", st)
	}
	if !contains(c.cards.closed, "") && len(c.cards.order) < 2 {
		t.Fatalf("a card is ordered for the approvers: %d", len(c.cards.order))
	}
	// a later mark returns the run to running and records how long it stood
	c.advance(10 * time.Minute)
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0100-pre", "sid": "s1"}); w.code != http.StatusOK {
		t.Fatalf("%d %s", w.code, w.body)
	}
	r = c.run(id)
	if r.Phase != PhaseRunning || r.StoodAt != 0 || r.StoodTotal != 600 || r.StandCard != "" || !contains(c.cards.closed, lastCardOf(c, id)) {
		t.Fatalf("the start returns it: %+v closed %v", r, c.cards.closed)
	}
}

func countOf(list []string, what string) int {
	n := 0
	for _, x := range list {
		if x == what {
			n++
		}
	}
	return n
}

func lastStood(c *clkEnv, id string) RunEvent {
	evs, _ := c.p.store.RunEvents(id)
	for i := len(evs) - 1; i >= 0; i-- {
		if evs[i].Ev == "stood" {
			return evs[i]
		}
	}
	c.t.Fatalf("the run never stood: %v", c.evs(id))
	return RunEvent{}
}

func lastCardOf(c *clkEnv, id string) string { return c.cards.order[len(c.cards.order)-1] }

func TestStoodTheDecisionCardIsOrderedEvenWhenTheThreadIsAtTheLimit(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.running()
	for _, d := range []time.Duration{15, 30, 30} { // announcement + three nudges: four posts of agents end the thread
		c.tickAfter(d * time.Minute)
	}
	if n := c.p.agentTail(c.run(id)); n < 4 {
		t.Fatalf("the thread ends with %d posts of agents", n)
	}
	posts := len(c.srv.sent)
	c.untilStood(id)
	r := c.run(id)
	if r.Phase != PhaseStood || r.StandCard == "" {
		t.Fatalf("the card is outside the budget: %+v", r)
	}
	if c.threadPosts(id, "Status of run") != 1 || c.threadPosts(id, "stands") < 1 {
		t.Fatal("what the thread could not take is written into the run's one status post")
	}
	if len(c.srv.sent) > posts+2 { // the status post, and the edge's card order (the card is outside the budget)
		t.Fatalf("no new post is made for each notice: %d new", len(c.srv.sent)-posts)
	}
}

func TestClockWithinTheCuratorIsToldOnceAndTheHolderIsWaitedForThenTheRunStands(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "  within:  1h\n", "")
	id := c.running()
	c.advance(5 * time.Minute)
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0100-pre", "sid": "s1"}); w.code != http.StatusOK {
		t.Fatalf("%d %s", w.code, w.body)
	}
	if got := c.due(id, ClockWithin); got != c.now.Unix()+3600 {
		t.Fatalf("within counts from the start: %d", got-c.now.Unix())
	}
	c.advance(59 * time.Minute)
	c.tick()
	if c.threadPosts(id, "past its within") != 0 {
		t.Fatal("not yet")
	}
	c.tickAfter(time.Minute)
	if c.threadPosts(id, "@alice-ops") != 1 || !contains(c.evs(id), "overdue") {
		t.Fatalf("the curator is told once and `overdue` is written: %v", c.evs(id))
	}
	if r := c.run(id); r.Phase != PhaseRunning {
		t.Fatal("the step is not stopped")
	}
	c.personSays(id, "carol")
	c.tickAfter(15 * time.Minute)
	c.tickAfter(30 * time.Minute)
	c.tickAfter(30 * time.Minute)
	if n := countOf(c.evs(id), "holder-nudged"); n != 3 {
		t.Fatalf("the holder is mentioned again three times: %d", n)
	}
	if c.threadPosts(id, "«") != 0 {
		t.Fatal("a reminder names the step by its id and does not repeat its text")
	}
	c.untilStood(id)
	r := c.run(id)
	if r.Phase != PhaseStood || r.StandCard == "" {
		t.Fatalf("the holder is gone: %+v", r)
	}
	if st := lastStood(c, id); st.Value != CauseHolder {
		t.Fatalf("%+v", st)
	}
	// the holder's done returns it
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "done", "step": "0100-pre", "sid": "s1", "proof": "`check` exits 0"}); w.code != http.StatusOK {
		t.Fatalf("%d %s", w.code, w.body)
	}
	if c.run(id).Phase != PhaseRunning {
		t.Fatalf("%s", c.run(id).Phase)
	}
	if strings.Contains(c.rows(id), "holder-wait") && strings.Contains(c.rows(id), "0 ") {
		t.Logf("rows: %s", c.rows(id))
	}
}

func TestClockALaptopIsClosedTheCuratorIsToldByThePluginWithNoLocalTimerInvolved(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "  within:  30m\n", "")
	id := c.running()
	c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0100-pre", "sid": "s1"})
	c.tickAfter(31 * time.Minute)
	if !contains(c.evs(id), "overdue") || c.threadPosts(id, "@alice-ops") != 1 {
		t.Fatalf("%v", c.evs(id))
	}
}

func TestClockAStepThatIsDoneEndsItsClocks(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "  within:  1h\n", "")
	id := c.running()
	c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0100-pre", "sid": "s1"})
	if !strings.Contains(c.rows(id), "within/0100-pre/0") {
		t.Fatalf("%s", c.rows(id))
	}
	c.mark(id, "bot-alice", map[string]any{"ev": "done", "step": "0100-pre", "sid": "s1", "proof": "`check` exits 0"})
	if strings.Contains(c.rows(id), "within/0100-pre/0 ") || strings.HasSuffix(c.rows(id), "within/0100-pre/0") {
		t.Fatalf("the within of a done step is gone: %s", c.rows(id))
	}
	if !strings.Contains(c.rows(id), "ready-wait/0200-prod/1") || !strings.Contains(c.lastPost(id), "step 0200-prod") {
		t.Fatalf("the next step is ready: the actor is mentioned and the waiting starts: %s / %s", c.rows(id), c.lastPost(id))
	}
	c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0200-prod", "sid": "s2"})
	c.mark(id, "bot-alice", map[string]any{"ev": "done", "step": "0200-prod", "sid": "s2", "proof": "`check` exits 0"})
	c.tickAfter(48 * time.Hour)
	if r := c.run(id); r.Phase != "finished" {
		t.Fatalf("%s", r.Phase)
	}
	for _, r := range rowsOf(c, id) {
		if r.FiredAt == 0 && r.Kind != "" {
			t.Fatalf("a finished run keeps no clock that has not fired: %+v", r)
		}
	}
}

func rowsOf(c *clkEnv, id string) []Clock { rs, _ := c.p.store.Clocks(id); return rs }

func TestStoodARunThatStandsKeepsItsLockAndShowsFirst(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("Lock: prod", window3to5, "")
	c.at("2026-12-20T08:00:00Z")
	a := c.asked()
	c.pressGo(a, "carol", "yes")
	b := c.asked()
	c.pressGo(b, "alice", "yes")
	if c.run(a).Phase != PhaseStood || c.run(b).Phase != PhaseQueued {
		t.Fatalf("a stood run holds the lock: %s %s", c.run(a).Phase, c.run(b).Phase)
	}
	c.p.promote("prod")
	if c.run(b).Phase != PhaseQueued {
		t.Fatal("the queue waits for a run that stands")
	}
	list := decodeList(t, c.do("GET", "/api/v1/runs", "alice", nil))
	if len(list) < 2 || list[0]["id"] != a || list[0]["state"] != "stood" {
		t.Fatalf("stood runs first: %v", list)
	}
}

func decodeList(t *testing.T, w *httptest.ResponseRecorder) []map[string]any {
	t.Helper()
	var out []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// ── the queue ───────────────────────────────────────────────────────────────────────────────────────────────────────────

// transitCounter counts the decisions asked of the store, by run.
type transitCounter struct {
	Store
	ids []string
}

func (s *transitCounter) Transit(id, lock string, at int64, decide func(TransitCtx) (Transition, error)) (Run, []RunEvent, error) {
	s.ids = append(s.ids, id)
	return s.Store.Transit(id, lock, at, decide)
}

func TestStoodTheQueueDoesNotEvenTryARunWhileTheOneThatStandsHoldsTheLock(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("Lock: prod", window3to5, "")
	c.at("2026-12-20T08:00:00Z")
	a := c.asked()
	c.pressGo(a, "carol", "yes")
	b := c.asked()
	c.pressGo(b, "alice", "yes")
	if c.run(a).Phase != PhaseStood || c.run(b).Phase != PhaseQueued {
		t.Fatalf("a stood run holds the lock: %s %s", c.run(a).Phase, c.run(b).Phase)
	}
	counter := &transitCounter{Store: c.p.store}
	c.p.store = counter
	c.p.promote("prod")
	if len(counter.ids) != 0 {
		t.Fatalf("the queue asks nothing of the store for the run that waits while the lock is held by a run that stands: %v", counter.ids)
	}
}

func TestClockTheTickAdvancesAQueuedRunWhenItsLockIsFreeWithNoOtherEvent(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("Lock: prod", "", "")
	a := c.asked()
	c.pressGo(a, "carol", "yes")
	b := c.asked()
	c.pressGo(b, "alice", "yes")
	if c.run(b).Phase != PhaseQueued {
		t.Fatal("queued")
	}
	// the holder ends with no request, press or mark that the queue could hear (its run is put to its end)
	if _, _, err := c.p.store.Transit(a, "prod", c.now.Unix(), func(ctx TransitCtx) (Transition, error) {
		next := ctx.Run
		next.Phase = "stopped"
		return Transition{Next: &next}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if c.run(b).Phase != PhaseQueued {
		t.Fatal("nothing advanced it yet")
	}
	c.tick()
	if c.run(b).Phase != PhaseRunning {
		t.Fatalf("the tick does: %s", c.run(b).Phase)
	}
}

// ── the budget of the plugin's posts, and the quiet hours ─────────────────────────────────────────────────────────────────

func TestBudgetFourPostsOfAgentsInARowThenTheNoticesAreOneStatusPostEditedInPlace(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.asked()
	run := c.run(id)
	for i := 0; i < 3; i++ { // the thread: its root and three more posts of the plugin's bot
		c.p.say(run, fmt.Sprintf("filler %d", i))
	}
	if n := c.p.agentTail(c.run(id)); n != 4 {
		t.Fatalf("four posts of agents end the thread: %d", n)
	}
	before := len(c.srv.sent)
	c.tickAfter(time.Hour)
	if c.threadPosts(id, "Status of run") != 1 || c.threadPosts(id, "still waits for a press") != 1 || len(c.srv.sent) != before+1 {
		t.Fatalf("it is the one status post of the run: %d new posts", len(c.srv.sent)-before)
	}
	for _, post := range c.srv.sent {
		if strings.Contains(post.Message, "Status of run") && strings.Contains(post.Message, "@") {
			t.Fatalf("the status post mentions nobody: %q", post.Message)
		}
	}
	c.tickAfter(2 * time.Hour)
	if c.threadPosts(id, "Status of run") != 1 || len(c.srv.sent) > before+1 || c.srv.updates < 1 {
		t.Fatalf("the next notice edits it in place: %d new posts, %d edits", len(c.srv.sent)-before, c.srv.updates)
	}
}

func TestBudgetAPostOfAPersonStartsTheCountAgain(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.asked()
	run := c.run(id)
	for i := 0; i < 3; i++ {
		c.p.say(run, fmt.Sprintf("filler %d", i))
	}
	c.srv.seq++
	reply := &model.Post{Id: fmt.Sprintf("post%d", c.srv.seq), UserId: "carol", RootId: run.Thread, ChannelId: run.Channel, Message: "looking", CreateAt: int64(c.srv.seq)}
	c.srv.posts[reply.Id] = reply
	c.srv.seq++
	if n := c.p.agentTail(run); n != 0 {
		t.Fatalf("a person's reply ends the run of agents' posts: %d", n)
	}
	c.tickAfter(time.Hour)
	if c.threadPosts(id, "still waits for a press") != 1 {
		t.Fatal("so the reminder goes into the thread")
	}
}

func TestBudgetAPressRecordCountsAsAPersonAndACardOfTheEdgeAsAnAgent(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.asked()
	run := c.run(id)
	c.srv.seq++
	card := &model.Post{Id: fmt.Sprintf("post%d", c.srv.seq), UserId: "edge", RootId: run.Thread, Message: "card", CreateAt: int64(c.srv.seq)}
	c.srv.posts[card.Id] = card
	if n := c.p.agentTail(run); n != 2 {
		t.Fatalf("the root of the thread and the edge's card: %d", n)
	}
	c.srv.seq++
	rec := &model.Post{Id: fmt.Sprintf("post%d", c.srv.seq), UserId: "edge", RootId: run.Thread, Message: "press", CreateAt: int64(c.srv.seq)}
	rec.AddProp("aimost_press", map[string]any{"post": card.Id})
	c.srv.posts[rec.Id] = rec
	if n := c.p.agentTail(run); n != 0 {
		t.Fatalf("a press is a person's act: %d", n)
	}
}

func TestQuietHoursHoldAReminderToPeopleUntilTheirEnd(t *testing.T) {
	c := newClkEnv(t)
	c.srv.settings["QuietFrom"], c.srv.settings["QuietTo"], c.srv.settings["QuietZone"] = "22:00", "08:00", "Europe/Moscow"
	c.shareTwo("", "", "")
	c.at("2026-12-20T18:00:00Z") // 21:00 in Moscow
	id := c.asked()
	c.at("2026-12-20T19:30:00Z") // 22:30: the reminder is due
	c.tick()
	if c.threadPosts(id, "still waits for a press") != 0 {
		t.Fatal("held")
	}
	if got := c.due(id, ClockGoRemind); got != at(t, "2026-12-21T05:00:00Z").Unix() {
		t.Fatalf("held until 08:00 in Moscow: %d", got)
	}
	c.at("2026-12-21T04:59:00Z")
	c.tick()
	if c.threadPosts(id, "still waits for a press") != 0 {
		t.Fatal("still the night")
	}
	c.at("2026-12-21T05:00:00Z")
	c.tick()
	if c.threadPosts(id, "still waits for a press") != 1 {
		t.Fatal("sent at the end of the quiet hours")
	}
	if len(c.evs(id)) != 3 || c.evs(id)[2] != "go-reminded" {
		t.Fatalf("a held reminder writes nothing: %v", c.evs(id))
	}
}

func TestQuietHoursDoNotHoldTheWakingOfAnAgent(t *testing.T) {
	c := newClkEnv(t)
	c.srv.settings["QuietFrom"], c.srv.settings["QuietTo"], c.srv.settings["QuietZone"] = "22:00", "08:00", "Europe/Moscow"
	c.shareTwo("Night: go", "", "")
	c.at("2026-12-20T19:50:00Z") // 22:50
	id := c.running()
	c.tickAfter(15 * time.Minute) // the agent is mentioned again in the night
	if c.threadPosts(id, "still waits for @alice-builder") != 1 {
		t.Fatalf("an agent's wake-up is not held: %s", c.rows(id))
	}
}

func TestQuietHoursStartOfAWindowIsNotHeld(t *testing.T) {
	c := newClkEnv(t)
	c.srv.settings["QuietFrom"], c.srv.settings["QuietTo"], c.srv.settings["QuietZone"] = "22:00", "08:00", "Europe/Moscow"
	c.at("2026-12-20T20:00:00Z") // 23:00 on the 20th in Moscow
	c.shareTwo("Night: go", "  not-before: 2026-12-21 02:00 Europe/Moscow\n  not-after: 2026-12-21 05:00 Europe/Moscow\n", "")
	id := c.running()
	c.at("2026-12-20T23:00:00Z") // 02:00 on the 21st in Moscow
	c.tick()
	if !strings.Contains(c.lastPost(id), "@alice-builder") || !strings.Contains(c.lastPost(id), "step 0100-pre") {
		t.Fatalf("the window opens in the night and its actor is called: %q", c.lastPost(id))
	}
}

func TestQuietANightRequestGoCardWaitsForTheMorning(t *testing.T) {
	c := newClkEnv(t)
	c.srv.settings["QuietFrom"], c.srv.settings["QuietTo"], c.srv.settings["QuietZone"] = "22:00", "08:00", "Europe/Moscow"
	c.shareTwo("", "", "")
	c.at("2026-12-20T23:00:00Z") // 02:00 on the 21st in Moscow
	id := c.asked()
	r := c.run(id)
	if r.GoCard != "" || len(c.cards.order) != 0 || c.rows(id) != "go-card//0" {
		t.Fatalf("no card at night, one clock for the morning: %q %s", r.GoCard, c.rows(id))
	}
	if !contains(c.evs(id), "go-held") || !c.said("until the end of the quiet hours") {
		t.Fatalf("the thread says why: %v", c.evs(id))
	}
	c.at("2026-12-21T04:59:00Z")
	c.tick()
	if len(c.cards.order) != 0 {
		t.Fatal("still the night")
	}
	c.at("2026-12-21T05:00:00Z")
	c.tick()
	r = c.run(id)
	if r.GoCard == "" || len(c.cards.order) != 1 {
		t.Fatalf("the card is ordered at the end of the quiet hours: %+v", r)
	}
	if got := c.due(id, ClockGoLapse); got != c.now.Unix()+24*3600 {
		t.Fatalf("the lapse starts with the card, so the night does not eat it: %d", got-c.now.Unix())
	}
	if len(c.cards.order) != 1 {
		t.Fatal("once")
	}
	c.pressGo(id, "carol", "yes")
	if c.run(id).Phase != PhaseRunning {
		t.Fatal("pressed")
	}
}

func TestQuietANightGoIsAllowedByThePlanThatSaysSo(t *testing.T) {
	c := newClkEnv(t)
	c.srv.settings["QuietFrom"], c.srv.settings["QuietTo"], c.srv.settings["QuietZone"] = "22:00", "08:00", "Europe/Moscow"
	c.shareTwo("Night: go", "", "")
	c.at("2026-12-20T23:00:00Z")
	id := c.asked()
	if c.run(id).GoCard == "" || len(c.cards.order) != 1 || strings.Contains(c.rows(id), "go-card") {
		t.Fatalf("Night: go orders the card at once: %s", c.rows(id))
	}
}

func TestQuietAPersonsReminderOfAReadyStepIsHeldAndTheAgentsIsNot(t *testing.T) {
	c := newClkEnv(t)
	c.srv.settings["QuietFrom"], c.srv.settings["QuietTo"], c.srv.settings["QuietZone"] = "22:00", "08:00", "Europe/Moscow"
	text := strings.Replace(fmt.Sprintf(rollTwo, "", "", ""), "who:     alice-builder\n  say:     Roll staging", "who:     carol\n  say:     Roll staging", 1)
	w := c.do("POST", "/api/v1/playbooks/roll/versions", "bot-alice", map[string]any{"text": text, "structure": "{}", "files": []map[string]any{file("plan", "plan.md", text)}})
	if w.Code != http.StatusCreated {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	c.refresh()
	c.agreeLatest()
	c.at("2026-12-20T18:50:00Z") // 21:50
	id := c.running()
	c.tickAfter(15 * time.Minute) // 22:05: carol's reminder is due, in the quiet hours
	if c.told("carol", "waits for you") != 0 {
		t.Fatal("a person is not woken at night")
	}
	c.at("2026-12-21T05:00:00Z")
	c.tick()
	if c.told("carol", "waits for you") != 1 {
		t.Fatalf("she is told in the thread in the morning: %v", c.rows(id))
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func TestClockWithinCountsFromTheLaterOfTheStartAndTheNotBefore(t *testing.T) {
	for _, c := range []struct{ start, notBefore, within, want int64 }{
		{1000, 0, 60, 1060},    // no window: from the start
		{1000, 500, 60, 1060},  // started inside it
		{1000, 2000, 60, 2060}, // carried over from before the window opened: from the window
	} {
		if got := withinDue(c.start, c.notBefore, c.within); got != c.want {
			t.Errorf("%+v: %d", c, got)
		}
	}
	for text, want := range map[string]int64{"30m": 1800, "2h": 7200, "1d": 86400, "": 0, "0m": 0, "m": 0, "3x": 0, "-5m": 0, "5": 0} {
		if got := durationSecs(text); got != want {
			t.Errorf("%q: %d, want %d", text, got, want)
		}
	}
}

func TestWindowAValueMayNotStandInTheNightHeader(t *testing.T) {
	e := newTrigEnv(t)
	concept := strings.Replace(rollConcept, "TAG matches /v[0-9]+/", "TAG matches /v[0-9]+/; PLACE any", 1)
	e.shareConceptText(fmt.Sprintf(concept, "Night: ${PLACE}", ""), "HOST=host-a\nTAG=v1\nPLACE=go\n")
	if w := e.giveStanding("alice"); w.Code != http.StatusCreated {
		t.Fatal(w.Body.String())
	}
	w := e.request("bot-alice", map[string]string{"HOST": "host-a", "TAG": "v2", "PLACE": "go"})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "may not stand in a header") {
		t.Fatalf("whether a night go is allowed is not a value's to say: %d %s", w.Code, w.Body.String())
	}
}

func TestClockAFreshCardAfterARefusedPressTakesTheRemindersOfTheOldOne(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.asked()
	old := c.run(id).GoCard
	c.pressGo(id, "mallory", "yes") // a stranger: the plugin refuses it and orders a fresh card
	fresh := c.run(id).GoCard
	if fresh == "" || fresh == old {
		t.Fatalf("a fresh card: %q %q", fresh, old)
	}
	var reminders []string
	for _, r := range rowsOf(c, id) {
		if r.Kind == ClockGoRemind && r.FiredAt == 0 {
			reminders = append(reminders, r.Performer)
		}
	}
	if len(reminders) != 1 || reminders[0] != fresh {
		t.Fatalf("the reminders of the refused card are gone and the new card has its own: %v", reminders)
	}
	if n := strings.Count(c.rows(id), "go-lapse"); n != 1 {
		t.Fatalf("one lapse, a refusal does not start another: %s", c.rows(id))
	}
}

// ── what the review found ───────────────────────────────────────────────────────────────────────────────────────────

func TestClockWhatIsSaidToARoleBotIsReadByTheOwnerOfTheBot(t *testing.T) {
	e := newTrigEnv(t)
	c := &clkEnv{trigEnv: e, now: at(t, "2026-12-20T10:00:00Z")}
	e.p.clock = func() time.Time { return c.now }
	e.srv.settings["GoWithin"] = "24h"
	goodConcept(e, "")
	id := e.requested("bot-alice", okValues) // an autorun: the run was started by the bot of the role
	if c.run(id).StartedBy != "bot-alice" {
		t.Fatalf("%+v", c.run(id))
	}
	c.tickAfter(time.Hour)
	if c.told("bot-alice", "") != 0 {
		t.Fatalf("nobody mentions the bot of a role as a person: %d", c.told("bot-alice", ""))
	}
	c.tickAfter(30 * time.Hour)
	if c.run(id).Phase != PhaseLapsed || c.told("bot-alice", "") != 0 || c.told("alice", "lapsed") != 1 {
		t.Fatalf("the lapse too: %s bot %d owner %d", c.run(id).Phase, c.told("bot-alice", ""), c.told("alice", "lapsed"))
	}
}

func TestClockARunOlderThanTheClocksOrWithoutItsRowsGetsThemAtTheNextSweep(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	waiting := c.asked()
	running := c.running()
	mem := c.p.store.(*MemoryStore)
	mem.clocks = nil // the runs began before the clocks did, or their rows could not be made
	c.tickAfter(6 * time.Minute)
	if got := c.rows(waiting); got != "go-remind//1 go-lapse//0" {
		t.Fatalf("a run that waits for its go gets its card's clocks: %q", got)
	}
	if got := c.rows(running); !strings.Contains(got, "ready-wait/0100-pre/1") {
		t.Fatalf("a run that runs gets what its steps need: %q", got)
	}
	before := c.rows(waiting) + c.rows(running)
	c.tickAfter(6 * time.Minute)
	if c.rows(waiting)+c.rows(running) != before {
		t.Fatal("a second sweep adds nothing")
	}
	c.advance(25 * time.Hour)
	c.tick()
	if c.run(waiting).Phase != PhaseLapsed {
		t.Fatalf("and the lapse works: %s", c.run(waiting).Phase)
	}
}

func TestBudgetThePropsOfAnotherAccountsPostAreNotAPress(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.asked()
	run := c.run(id)
	c.srv.seq++
	spoof := &model.Post{Id: fmt.Sprintf("post%d", c.srv.seq), UserId: "pbot", RootId: run.Thread, Message: "x", CreateAt: int64(c.srv.seq)}
	spoof.AddProp("aimost_press", map[string]any{"post": "x"})
	c.srv.posts[spoof.Id] = spoof
	c.srv.seq++
	if n := c.p.agentTail(run); n != 2 {
		t.Fatalf("a bot that writes press props is still an agent: %d", n)
	}
}

func TestClockAPostOfAnotherAccountWithTheRowsPropIsNotThePostOfTheRow(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.asked()
	fail := true
	c.srv.failPost = func(p *model.Post) bool { return fail && strings.Contains(p.Message, "still waits for a press") }
	c.tickAfter(time.Hour)
	rs, _ := c.p.store.Clocks(id)
	run := c.run(id)
	c.srv.seq++
	fake := &model.Post{Id: fmt.Sprintf("post%d", c.srv.seq), UserId: "mallory", RootId: run.Thread, Message: "looking", CreateAt: int64(c.srv.seq)}
	fake.AddProp(clockPostProp, fmt.Sprint(rs[0].ID))
	c.srv.posts[fake.Id] = fake
	fail = false
	c.tickAfter(time.Minute)
	if c.threadPosts(id, "still waits for a press") != 1 {
		t.Fatalf("somebody else's post does not stand for the plugin's: the reminder is made")
	}
}

func TestClockAGoCardThatCouldNotBeOrderedIsTriedAgainAndAfterADayTheRunLapses(t *testing.T) {
	c := newClkEnv(t)
	c.srv.settings["QuietFrom"], c.srv.settings["QuietTo"], c.srv.settings["QuietZone"] = "22:00", "08:00", "Europe/Moscow"
	c.shareTwo("", "", "")
	c.at("2026-12-20T23:00:00Z") // 02:00 in Moscow
	id := c.asked()
	c.cards.fail = errors.New("the edge is down")
	c.at("2026-12-21T05:00:00Z")
	c.tick()
	if r := c.run(id); r.GoCard != "" || r.Phase != PhaseRequested {
		t.Fatalf("no card yet: %+v", r)
	}
	if c.rows(id) != "go-card//0*" {
		t.Fatalf("the row fired and its card is not there: %s", c.rows(id))
	}
	c.cards.fail = nil
	c.tickAfter(time.Minute)
	if r := c.run(id); r.GoCard == "" || len(c.cards.order) != 1 {
		t.Fatalf("the next tick orders it: %+v", r)
	}
	// and an edge that stays down for a day: the run does not wait for ever
	c2 := newClkEnv(t)
	c2.srv.settings["QuietFrom"], c2.srv.settings["QuietTo"], c2.srv.settings["QuietZone"] = "22:00", "08:00", "Europe/Moscow"
	c2.shareTwo("", "", "")
	c2.at("2026-12-20T23:00:00Z")
	id2 := c2.asked()
	c2.cards.fail = errors.New("the edge is down")
	c2.at("2026-12-21T05:00:00Z")
	c2.tick()
	c2.advance(25 * time.Hour)
	c2.tick()
	if r := c2.run(id2); r.Phase != PhaseLapsed || c2.told("alice", "lapsed") != 1 {
		t.Fatalf("lapsed after a day with no card: %s", c2.run(id2).Phase)
	}
}

func TestWindowRunNowCallsTheActorAtOnceEvenWhenItWasCalledBefore(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", window3to5, "")
	c.at("2026-12-20T03:30:00Z")
	id := c.running() // called at the go, in the window
	c.at("2026-12-20T05:00:00Z")
	c.tick() // nobody started it: the window closes, the run stands
	if c.run(id).Phase != PhaseStood {
		t.Fatalf("%s", c.run(id).Phase)
	}
	called := c.threadPosts(id, "ready now")
	c.pressStand(id, "alice", "yes")
	if c.threadPosts(id, "ready now") != called+1 || !strings.Contains(c.lastPost(id), "step 0100-pre") {
		t.Fatalf("the actor hears at once, not after ReadyWait: %q", c.lastPost(id))
	}
}

func TestQuietAStandBroughtByAClockIsHeldForTheMorningUnlessAWindowIsOpen(t *testing.T) {
	c := newClkEnv(t)
	c.srv.settings["QuietFrom"], c.srv.settings["QuietTo"], c.srv.settings["QuietZone"] = "22:00", "08:00", "Europe/Moscow"
	c.shareTwo("Night: go", "", "")
	c.at("2026-12-20T18:30:00Z") // 21:30 in Moscow
	id := c.running()
	for _, d := range []time.Duration{15, 30, 30, 30, 30, 30} {
		c.personSays(id, "carol")
		c.tickAfter(d * time.Minute)
	}
	c.personSays(id, "carol")
	c.tickAfter(30 * time.Minute) // 01:15 or so: the end of the chain, in the night
	if c.run(id).Phase != PhaseRunning {
		t.Fatalf("not stood at night: %s", c.run(id).Phase)
	}
	c.at("2026-12-21T05:00:00Z")
	c.tick()
	if c.run(id).Phase != PhaseStood {
		t.Fatalf("stood in the morning: %s", c.run(id).Phase)
	}
	// a window of the run that is open: the stand is said at once
	d := newClkEnv(t)
	d.srv.settings["QuietFrom"], d.srv.settings["QuietTo"], d.srv.settings["QuietZone"] = "22:00", "08:00", "Europe/Moscow"
	d.shareTwo("Night: go", "  not-before: 2026-12-20 20:00 Europe/Moscow\n  not-after: 2026-12-21 05:00 Europe/Moscow\n", "")
	d.at("2026-12-20T18:30:00Z")
	id2 := d.running()
	for _, dd := range []time.Duration{15, 30, 30, 30, 30, 30} {
		d.personSays(id2, "carol")
		d.tickAfter(dd * time.Minute)
	}
	d.personSays(id2, "carol")
	d.tickAfter(30 * time.Minute)
	if d.run(id2).Phase != PhaseStood {
		t.Fatalf("a window is open: the stand is said at once: %s", d.run(id2).Phase)
	}
}

func TestQuietAPersonWhoHoldsAnOverdueStepIsToldInTheThreadAndNotAtNight(t *testing.T) {
	step := Step{"num": "0100-pre", "who": "carol", "what": "do it", "kind": "step", "after": []any{}, "within": "1h"}
	env := &clockEnv{plan: &Plan{}, steps: []Step{step}, digest: "d", people: map[string][]string{"0100-pre": {"carol"}},
		set: clockSettings{ReadyWait: 15 * time.Minute, Quiet: Quiet{From: "22:00", To: "08:00", Zone: "UTC"}}}
	start := RunEvent{Ev: "start", Step: "0100-pre", By: "carol", SHA: "d", SFP: Fingerprint(step), TS: 1000}
	ctx := ClockCtx{TransitCtx: TransitCtx{Run: Run{ID: "run-x", Authority: AuthorityPlugin, Phase: PhaseRunning}, Events: []RunEvent{start}},
		Clock: Clock{Kind: ClockHolderWait, Step: "0100-pre", Performer: "1000", N: 1}}
	env.now = at(t, "2026-12-20T23:00:00Z").Unix()
	if f, _ := env.decide(ctx); f.Hold != at(t, "2026-12-21T08:00:00Z").Unix() {
		t.Fatalf("she is not woken: %+v", f)
	}
	env.now = at(t, "2026-12-20T12:00:00Z").Unix()
	if f, _ := env.decide(ctx); f.Notice == nil || f.Notice.Way != "tell" || f.Notice.To[0] != "carol" {
		t.Fatalf("by day she is told in the thread: %+v", f.Notice)
	}
}

func TestClockANoticeIsNotSentTwiceToTheSameRecipientOnARetry(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	n := Notice{Way: "tell", To: []string{"alice", "carol"}, Msg: "hello"}
	c.srv.failPost = func(p *model.Post) bool { return strings.Contains(p.Message, "@carol ") }
	run := c.run(c.asked())
	if err := c.p.tellAll(run, &n, 0); err == nil {
		t.Fatal("carol's message fails")
	}
	c.srv.failPost = nil
	if err := c.p.tellAll(run, &n, 0); err != nil {
		t.Fatal(err)
	}
	if c.told("alice", "hello") != 1 || c.told("carol", "hello") != 1 {
		t.Fatalf("each is told once: alice %d carol %d", c.told("alice", "hello"), c.told("carol", "hello"))
	}
}

func TestNudgeGapDoublesFromReadyWaitAndStopsAtHalfAnHour(t *testing.T) {
	var got []time.Duration
	for n := 1; n <= 7; n++ {
		got = append(got, nudgeGap(2*time.Minute, n))
	}
	want := []time.Duration{2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 16 * time.Minute, 30 * time.Minute, 30 * time.Minute, 30 * time.Minute}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("the gaps %v, want %v", got, want)
	}
	if g := nudgeGap(time.Hour, 1); g != 30*time.Minute {
		t.Fatalf("a long ReadyWait is cut to the cap: %v", g)
	}
	if g := nudgeGap(15*time.Minute, 2); g != 30*time.Minute {
		t.Fatalf("the default doubles once: %v", g)
	}
}

func TestClockAReminderNamesTheStepByItsIdAndNeverRepeatsItsText(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.running()
	c.untilStood(id)
	for _, p := range c.srv.sent {
		if strings.Contains(p.Message, "still waits for") && strings.Contains(p.Message, "«") {
			t.Fatalf("a reminder repeats the step's text: %q", p.Message)
		}
		if strings.Contains(p.Message, "says nothing more") {
			t.Fatalf("the parenthetical is gone: %q", p.Message)
		}
	}
	if c.threadPosts(id, "still waits for @alice-builder to start step 0100-pre.") < 1 {
		t.Fatal("one line: who, which step")
	}
}

func TestClockAPersonIsToldInTheThreadByMentionAndAtTheBudgetInTheStatusPost(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.asked()
	run := c.run(id)
	if err := c.p.deliver(run, Notice{Way: "dm", To: []string{"carol"}, Msg: "an old row"}, 0, false); err != nil { // the name rows kept
		t.Fatal(err)
	}
	if c.told("carol", "an old row") != 1 {
		t.Fatal("a person is mentioned in the run's thread")
	}
	for i := 0; i < 3; i++ {
		c.p.say(run, "filler")
	}
	before := len(c.srv.sent)
	if err := c.p.deliver(run, Notice{Way: "tell", To: []string{"carol"}, Msg: "waits for you"}, 0, false); err != nil {
		t.Fatal(err)
	}
	if err := c.p.deliver(run, Notice{Way: "tell", To: []string{"carol"}, Msg: "still waits for you"}, 0, false); err != nil {
		t.Fatal(err)
	}
	if len(c.srv.sent) != before+1 || c.srv.updates != 1 || c.told("carol", "waits for you") != 0 || c.threadPosts(id, "still waits for you") != 1 {
		t.Fatalf("at the budget a person's notice is the status post, edited: %d new, %d edits", len(c.srv.sent)-before, c.srv.updates)
	}
}

func TestClockAPostOfAnotherAccountWithTheStatusPropertyIsNotTheStatusPost(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.asked()
	run := c.run(id)
	fake := &model.Post{UserId: "mallory", ChannelId: run.Channel, RootId: run.Thread, Message: "mine"}
	fake.AddProp(statusProp, "1")
	made, _ := c.p.API.CreatePost(fake)
	if err := c.p.status(run, "waits"); err != nil {
		t.Fatal(err)
	}
	if c.srv.posts[made.Id].Message != "mine" || c.srv.updates != 0 {
		t.Fatal("the plugin edits only a post of its own bot")
	}
}
