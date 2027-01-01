package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

// Slice 4 of playbook-plugin-run, "what waits for whom" (design.md, Decision 28): the list of the runs that wait for the viewer, the ping
// that asks and decides nothing, and the timeline that merges the marks with the plugin's own events. The time is the test's.

// waits reads `GET runs?waits=me` as `user`.
func (c *clkEnv) waits(user string) []map[string]any {
	c.t.Helper()
	w := c.do("GET", "/api/v1/runs?waits=me", user, nil)
	if w.Code != http.StatusOK {
		c.t.Fatalf("waits as %s: %d %s", user, w.Code, w.Body.String())
	}
	return decodeList(c.t, w)
}

func ids(list []map[string]any) []string {
	out := []string{}
	for _, m := range list {
		out = append(out, m["id"].(string))
	}
	return out
}

// eventOf is the last event of the run with that name.
func (c *clkEnv) eventOf(id, ev string) RunEvent {
	c.t.Helper()
	evs, _ := c.p.store.RunEvents(id)
	for i := len(evs) - 1; i >= 0; i-- {
		if evs[i].Ev == ev {
			return evs[i]
		}
	}
	c.t.Fatalf("run %s has no %s: %v", id, ev, c.evs(id))
	return RunEvent{}
}

func (c *clkEnv) ping(id, user, step string) *httptest.ResponseRecorder {
	body := map[string]any{}
	if step != "" {
		body["step"] = step
	}
	return c.do("POST", "/api/v1/runs/"+id+"/ping", user, body)
}

// ── what waits for whom ──────────────────────────────────────────────────────────────────────────────────────────────────

func TestWaitsMeTheGoCardWaitsForTheApproversAndForNoOneElse(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	c.advance(1500 * time.Millisecond) // the request is kept in whole seconds, the card's line in fractions: they differ
	id := c.asked()
	ordered := c.eventOf(id, "go-ordered")
	if ordered.TS == float64(c.run(id).StartedAt) {
		t.Fatalf("the test needs the card ordered at another time than the request: %v", ordered.TS)
	}
	c.advance(7 * time.Minute)
	for _, user := range []string{"alice", "carol"} {
		list := c.waits(user)
		if len(list) != 1 || list[0]["id"] != id || list[0]["expects"] != "go" {
			t.Fatalf("%s waits for the go: %v", user, list)
		}
		if got := list[0]["expects_since"].(float64); got != ordered.TS {
			t.Fatalf("since the card was ordered (%v), not since the request: %v", ordered.TS, got)
		}
	}
	for _, user := range []string{"mallory", "bot-alice", "bot-alice2", "bot-bob"} {
		if list := c.waits(user); len(list) != 0 {
			t.Fatalf("nothing waits for %s: %v", user, list)
		}
	}
	// the list is a JSON list even when nothing waits
	if w := c.do("GET", "/api/v1/runs?waits=me", "mallory", nil); strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("an empty list: %q", w.Body.String())
	}
}

func TestWaitsMeAStepWaitsForItsActorAndNotForTheOwnerOfTheBot(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.running()
	started := c.now.Unix()
	list := c.waits("bot-alice")
	if len(list) != 1 || list[0]["id"] != id || list[0]["expects"] != "step" || list[0]["expects_step"] != "0100-pre" {
		t.Fatalf("the actor waits for her step: %v", list)
	}
	if list[0]["expects_since"].(float64) != float64(started) {
		t.Fatalf("a step that waits since the run began: %v (%d)", list[0]["expects_since"], started)
	}
	for _, user := range []string{"alice", "carol", "mallory", "bot-alice2"} {
		if list := c.waits(user); len(list) != 0 {
			t.Fatalf("the step is not %s's: %v", user, list)
		}
	}
	// once she started it, the step waits for her to say where it stands, since the start
	c.advance(3 * time.Minute)
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0100-pre", "sid": "s1"}); w.code != http.StatusOK {
		t.Fatalf("%d %s", w.code, w.body)
	}
	list = c.waits("bot-alice")
	if len(list) != 1 || list[0]["expects_since"].(float64) != float64(c.now.Unix()) {
		t.Fatalf("since the start: %v (%d)", list, c.now.Unix())
	}
}

func TestWaitsMeARunThatStandsWaitsForTheApproversCard(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", window3to5, "")
	c.at("2026-12-20T08:00:00Z")
	id := c.asked()
	c.at("2026-12-20T08:10:00Z")
	c.pressGo(id, "carol", "yes")
	if c.run(id).Phase != PhaseStood {
		t.Fatalf("the run stands: %+v", c.run(id))
	}
	c.advance(5 * time.Minute)
	for _, user := range []string{"alice", "carol"} {
		list := c.waits(user)
		if len(list) != 1 || list[0]["expects"] != "card" || list[0]["state"] != "stood" {
			t.Fatalf("%s waits for the card: %v", user, list)
		}
		if list[0]["expects_since"].(float64) != float64(c.run(id).StoodAt) {
			t.Fatalf("since it stood: %v", list[0])
		}
	}
	if list := c.waits("mallory"); len(list) != 0 {
		t.Fatalf("a stranger waits for nothing: %v", list)
	}
}

func TestWaitsMeTheOldestWaitIsFirstAndAnEndedRunIsNotListed(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	first := c.running()
	c.advance(10 * time.Minute)
	second := c.running()
	c.advance(10 * time.Minute)
	third := c.asked()
	if got := ids(c.waits("bot-alice")); strings.Join(got, ",") != first+","+second {
		t.Fatalf("the longest wait first: %v (want %s, %s)", got, first, second)
	}
	if got := ids(c.waits("carol")); len(got) != 1 || got[0] != third {
		t.Fatalf("the go card of the third: %v", got)
	}
	c.pressGo(third, "carol", "no")
	if c.run(third).Phase != PhaseDeclined || len(c.waits("carol")) != 0 {
		t.Fatalf("a declined run waits for no one: %v", c.waits("carol"))
	}
	if w := c.mark(first, "bot-alice", map[string]any{"ev": "stop", "step": "0100-pre", "sid": "s9", "why": "no"}); w.code != http.StatusOK {
		t.Fatalf("%d %s", w.code, w.body)
	}
	if got := ids(c.waits("bot-alice")); len(got) != 1 || got[0] != second {
		t.Fatalf("a stopped run waits for no one: %v", got)
	}
}

func TestWaitsMeAMirrorRunIsNotTheirs(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	if _, err := c.p.store.AddRunEvents(c.name, "mirror-0001", 1, "bot-alice", c.now.Unix(), evs(0, 1)); err != nil {
		t.Fatal(err)
	}
	if list := c.waits("bot-alice"); len(list) != 0 {
		t.Fatalf("the local journal decides a mirror run: %v", list)
	}
}

func TestWaitsMeTheOnlyAnswerOfTheQueryIsMe(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	c.asked()
	for _, q := range []string{"waits=all", "waits=", "waits=alice"} {
		if w := c.do("GET", "/api/v1/runs?"+q, "alice", nil); w.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d", q, w.Code)
		}
	}
	if list := decodeList(t, c.do("GET", "/api/v1/runs", "mallory", nil)); len(list) != 1 {
		t.Fatalf("with no query the list is of all runs: %v", list)
	}
	if w := c.do("GET", "/api/v1/runs?waits=me", "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("a list of whose? %d", w.Code)
	}
}

// ── the ping ─────────────────────────────────────────────────────────────────────────────────────────────────────────────

func TestPingMentionsTheActorInTheThreadWritesTheTimelineAndDecidesNothing(t *testing.T) {
	c := newClkEnv(t)
	c.srv.siteURL = siteForLinks
	c.shareTwo("", "", "")
	id := c.running()
	before, after := c.evs(id), 0
	c.advance(time.Minute)
	w := c.ping(id, "carol", "0100-pre")
	if w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if got := c.lastPost(id); !strings.Contains(got, "alice-builder") || strings.Contains(got, "@alice-builder") || !strings.Contains(got, "0100-pre") || !strings.Contains(got, "@carol") || lastLine(got) != RunLink(siteForLinks, id) || strings.Count(got, "/plug/") != 1 {
		t.Fatalf("one mention of the actor, naming who asks and the step, and the run's link on the last line, once: %q", got)
	}
	if decode(t, w)["delivered"] != "thread" {
		t.Fatalf("%v", decode(t, w))
	}
	ev := c.eventOf(id, "pinged")
	if ev.By != "carol" || ev.Step != "0100-pre" || ev.SentBy != "carol" || ev.Origin != OriginPlugin || ev.TS != float64(c.now.Unix()) {
		t.Fatalf("the timeline records who pinged what and when: %+v", ev)
	}
	after = len(c.evs(id))
	if after != len(before)+1 || c.run(id).Phase != PhaseRunning {
		t.Fatalf("a ping writes its line and nothing else: %v -> %v, %s", before, c.evs(id), c.run(id).Phase)
	}
	// the step is still waiting: no mark was made by it
	if list := c.waits("bot-alice"); len(list) != 1 {
		t.Fatalf("the step still waits: %v", list)
	}
}

func TestPingWhoMay(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.running()
	for _, user := range []string{"alice", "carol", "bot-alice", "bot-alice2"} { // an approver, an approver, an actor, the curator
		c.personSays(id, "carol") // a person's post in the thread
		if w := c.ping(id, user, ""); w.Code != http.StatusOK {
			t.Fatalf("%s may ping: %d %s", user, w.Code, w.Body.String())
		}
	}
	for _, user := range []string{"mallory", "bot-bob"} {
		w := c.ping(id, user, "")
		if w.Code != http.StatusForbidden {
			t.Fatalf("%s may not: %d %s", user, w.Code, w.Body.String())
		}
	}
	if n := c.threadPosts(id, "asks for step"); n != 4 {
		t.Fatalf("a refused ping posts nothing: %d", n)
	}
	if w := c.ping(id, "ghost", ""); w.Code != http.StatusForbidden {
		t.Fatalf("an unknown account: %d", w.Code)
	}
	if w := c.do("POST", "/api/v1/runs/"+id+"/ping", "", map[string]any{}); w.Code != http.StatusUnauthorized {
		t.Fatalf("no account: %d", w.Code)
	}
	// the page is told who may ping
	for user, want := range map[string]bool{"carol": true, "bot-alice": true, "mallory": false} {
		if got := decode(t, c.do("GET", "/api/v1/runs/"+id, user, nil))["may_ping"]; got != want {
			t.Fatalf("may_ping for %s: %v", user, got)
		}
	}
}

func TestPingTheAccountThatRequestedTheRunMay(t *testing.T) {
	c := newClkEnv(t)
	concept := strings.Replace(fmt.Sprintf(rollConcept, "", ""), "by:     alice-builder", "by:     alice-ops", 1)
	c.shareConceptText(concept, "HOST=host-a\nTAG=v1\n")
	if w := c.giveStanding("alice"); w.Code != http.StatusCreated {
		t.Fatalf("standing: %d %s", w.Code, w.Body.String())
	}
	id := c.requested("bot-alice2", okValues)
	c.pressGo(id, "carol", "yes")
	if c.run(id).Phase != PhaseRunning {
		t.Fatalf("%+v", c.run(id))
	}
	if w := c.ping(id, "bot-alice2", ""); w.Code != http.StatusOK {
		t.Fatalf("the requester, who is no approver, actor or curator of it: %d %s", w.Code, w.Body.String())
	}
	if got := c.lastPost(id); !strings.Contains(got, "alice-ops asks") || strings.Contains(got, "@alice-ops") || strings.Contains(got, "@alice-builder") {
		t.Fatalf("a ping by a bot names it plainly and mentions nobody of the bots: %q", got)
	}
	if w := c.ping(id, "mallory", ""); w.Code != http.StatusForbidden {
		t.Fatalf("%d", w.Code)
	}
}

func TestPingOnlyTheStepTheRunWaitsForOfARunThatIsOn(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.asked()
	if w := c.ping(id, "carol", ""); w.Code != http.StatusConflict {
		t.Fatalf("a run that waits for its go has no step to ping: %d %s", w.Code, w.Body.String())
	}
	c.pressGo(id, "carol", "yes")
	if w := c.ping(id, "carol", "0200-prod"); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "0100-pre") {
		t.Fatalf("a step that does not wait yet: %d %s", w.Code, w.Body.String())
	}
	if w := c.ping(id, "carol", "no-such-step"); w.Code != http.StatusConflict {
		t.Fatalf("%d", w.Code)
	}
	if w := c.do("POST", "/api/v1/runs/run-ffffffffffff/ping", "carol", map[string]any{}); w.Code != http.StatusNotFound {
		t.Fatalf("no such run: %d", w.Code)
	}
	if w := c.do("POST", "/api/v1/runs/NOT_AN_ID/ping", "carol", map[string]any{}); w.Code != http.StatusBadRequest {
		t.Fatalf("%d", w.Code)
	}
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "stop", "step": "0100-pre", "sid": "s1", "why": "enough"}); w.code != http.StatusOK {
		t.Fatalf("%d %s", w.code, w.body)
	}
	if w := c.ping(id, "carol", ""); w.Code != http.StatusConflict {
		t.Fatalf("a run that ended: %d %s", w.Code, w.Body.String())
	}
	if _, err := c.p.store.AddRunEvents(c.name, "mirror-0002", 1, "bot-alice", c.now.Unix(), evs(0, 1)); err != nil {
		t.Fatal(err)
	}
	if w := c.ping("mirror-0002", "carol", ""); w.Code != http.StatusConflict {
		t.Fatalf("a mirror run has no thread to ping in: %d %s", w.Code, w.Body.String())
	}
}

func TestPingOnePerRunStepAndAccountPerTenMinutes(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.running()
	if w := c.ping(id, "carol", ""); w.Code != http.StatusOK {
		t.Fatalf("%d", w.Code)
	}
	c.advance(time.Minute)
	w := c.ping(id, "carol", "")
	if w.Code != http.StatusTooManyRequests || decode(t, w)["retry_after"] != float64(540) || w.Header().Get("Retry-After") != "540" || !strings.Contains(w.Body.String(), "9 minutes") {
		t.Fatalf("the second is refused with the time left: %d %s %v", w.Code, w.Body.String(), w.Header())
	}
	if n := c.threadPosts(id, "asks for step"); n != 1 {
		t.Fatalf("the refused ping posts nothing: %d", n)
	}
	if got := strings.Count(strings.Join(c.evs(id), ","), "pinged"); got != 1 {
		t.Fatalf("and writes nothing: %d", got)
	}
	if w := c.ping(id, "alice", ""); w.Code != http.StatusOK {
		t.Fatalf("another account is not held by carol's ping: %d", w.Code)
	}
	c.advance(8*time.Minute + 59*time.Second) // 9:59 after carol's first
	if w := c.ping(id, "carol", ""); w.Code != http.StatusTooManyRequests || decode(t, w)["retry_after"] != float64(1) {
		t.Fatalf("one second early: %d %s", w.Code, w.Body.String())
	}
	c.advance(time.Second) // exactly ten minutes
	if w := c.ping(id, "carol", ""); w.Code != http.StatusOK {
		t.Fatalf("after ten minutes: %d %s", w.Code, w.Body.String())
	}
}

func TestPingTenPerAccountPerHourWhateverTheRun(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	var runs []string
	for i := 0; i < 11; i++ {
		runs = append(runs, c.running())
	}
	for i := 0; i < 10; i++ {
		c.advance(time.Second)
		if w := c.ping(runs[i], "carol", ""); w.Code != http.StatusOK {
			t.Fatalf("ping %d: %d %s", i, w.Code, w.Body.String())
		}
	}
	c.advance(time.Second)
	w := c.ping(runs[10], "carol", "")
	if w.Code != http.StatusTooManyRequests || !strings.Contains(w.Body.String(), "ten") || decode(t, w)["retry_after"] != float64(3590) {
		t.Fatalf("the eleventh in the hour, with the time until the first leaves it: %d %s", w.Code, w.Body.String())
	}
	if n := c.threadPosts(runs[10], "asks for step"); n != 0 {
		t.Fatalf("it posts nothing: %d", n)
	}
	if w := c.ping(runs[10], "alice", ""); w.Code != http.StatusOK {
		t.Fatalf("the limit is the account's: %d", w.Code)
	}
	c.advance(3589 * time.Second) // the first ping was at +1 s: it leaves the hour at +3601 s
	if w := c.ping(runs[10], "carol", ""); w.Code != http.StatusTooManyRequests || decode(t, w)["retry_after"] != float64(1) {
		t.Fatalf("a second early: %d %s", w.Code, w.Body.String())
	}
	c.advance(time.Second)
	if w := c.ping(runs[10], "carol", ""); w.Code != http.StatusOK {
		t.Fatalf("the oldest is an hour old: %d %s", w.Code, w.Body.String())
	}
}

func TestPingIsAThreadPostWhateverTheThreadHolds(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.running()
	run := c.run(id)
	for i := 0; i < 8; i++ {
		c.p.say(run, "filler")
	}
	before := len(c.srv.sent)
	w := c.ping(id, "carol", "")
	if w.Code != http.StatusOK || decode(t, w)["delivered"] != "thread" {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if c.threadPosts(id, "asks for step") != 1 || len(c.srv.sent) != before+1 {
		t.Fatalf("the ping is one new post in the thread")
	}
	c.eventOf(id, "pinged") // and the timeline has it
}

// ── the timeline ─────────────────────────────────────────────────────────────────────────────────────────────────────────

func TestTimelineMergesTheMarksWithThePluginsOwnEventsInTheOrderOfTheJournal(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.running()
	c.advance(time.Minute)
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0100-pre", "sid": "s1"}); w.code != http.StatusOK {
		t.Fatalf("%d %s", w.code, w.body)
	}
	c.advance(time.Minute)
	if w := c.ping(id, "carol", ""); w.Code != http.StatusOK {
		t.Fatal(w.Body.String())
	}
	d := decode(t, c.do("GET", "/api/v1/runs/"+id, "mallory", nil))
	raw, _ := d["timeline"].([]any)
	var evsOf, labels []string
	var plugin []bool
	for _, x := range raw {
		m := x.(map[string]any)
		evsOf, labels, plugin = append(evsOf, m["ev"].(string)), append(labels, m["label"].(string)), append(plugin, m["plugin"].(bool))
	}
	if got := strings.Join(evsOf, ","); got != "run-requested,go-ordered,go-pressed,run-started,start,pinged" {
		t.Fatalf("the journal's order, oldest first: %s", got)
	}
	if got := fmt.Sprint(plugin); got != "[true true true true false true]" {
		t.Fatalf("the plugin's own events are told from the marks: %s", got)
	}
	for i, want := range []string{"requested by alice", "go card ordered", "go pressed by carol", "run started", "step 0100-pre started by alice-builder", "pinged by carol"} {
		if !strings.Contains(labels[i], want) {
			t.Fatalf("label %d is %q, want %q", i, labels[i], want)
		}
	}
	first := raw[0].(map[string]any)
	if first["seq"] != float64(0) || first["at"] != c.eventOf(id, "run-requested").TS {
		t.Fatalf("%v", first)
	}
}

func TestTimelineLeavesOutTheToolsOwnBookkeepingAndNamesEveryOwnEvent(t *testing.T) {
	list := timelineOf([]RunEvent{
		{Seq: 0, Ev: "thread"}, {Seq: 1, Ev: "notified", Step: "1"}, {Seq: 2, Ev: "done", Step: "1", By: "bob", Origin: OriginMirror},
		{Seq: 3, Ev: "done", Step: "2", By: "bob", Late: true, Origin: OriginPlugin}, {Seq: 4, Ev: "late-refused", Step: "2", By: "bob", Value: "done", Why: "the step was stopped"},
		{Seq: 5, Ev: "adopt", By: "alice"}, {Seq: 6, Ev: "a-newer-word", Step: "3", By: "x"},
	}, func(s string) string { return s })
	var got []string
	for _, e := range list {
		got = append(got, e.Label)
	}
	want := []string{"step 1 done by bob", "late report accepted: step 2 done by bob", "late report refused: step 2 done by bob", "adopted by alice", "a-newer-word"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for ev, want := range map[string]string{
		"go-reminded": "go reminder sent", "window-open": "window open", "step-nudged": "reminder sent", "holder-nudged": "reminder sent", "overdue": "overdue",
		"stood": "stood", "unstood": "returned to running", "go-lapsed": "lapsed", "go-declined": "declined", "go-refused": "go refused", "run-queued": "queued",
		"stand-card": "card", "window-override": "run now",
	} {
		l := timelineOf([]RunEvent{{Ev: ev, Step: "1", By: "p", Origin: OriginPlugin}}, func(s string) string { return s })
		if len(l) != 1 || !strings.Contains(l[0].Label, want) {
			t.Fatalf("%s: %v want %q", ev, l, want)
		}
	}
}

func TestTimelineTheValueOfASecretIsNotShown(t *testing.T) {
	hide := secretHider(map[string]string{"API_TOKEN": "s3cr3t-value"})
	l := timelineOf([]RunEvent{{Ev: "stood", Step: "1", Why: "step 1 said s3cr3t-value", Origin: OriginPlugin}}, hide)
	if strings.Contains(l[0].Label+l[0].Text, "s3cr3t-value") || !strings.Contains(l[0].Text, "(secret)") {
		t.Fatalf("%+v", l[0])
	}
}

// ── what the blind review asked for ─────────────────────────────────────────────────────────────────────────────────────────

func TestPingAFailedSendDoesNotUseUpTheLimit(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.running()
	c.srv.failPost = func(p *model.Post) bool { return strings.Contains(p.Message, "asks for step") }
	for i := 0; i < 11; i++ { // more than the hour allows: none of them was delivered
		if w := c.ping(id, "carol", ""); w.Code != http.StatusBadGateway {
			t.Fatalf("the chat server refuses: %d %s", w.Code, w.Body.String())
		}
	}
	if strings.Contains(strings.Join(c.evs(id), ","), "pinged") {
		t.Fatalf("a ping that was not delivered is not in the timeline: %v", c.evs(id))
	}
	c.srv.failPost = nil
	if w := c.ping(id, "carol", ""); w.Code != http.StatusOK {
		t.Fatalf("the retry at once is taken: %d %s", w.Code, w.Body.String())
	}
	if c.threadPosts(id, "asks for step") != 1 {
		t.Fatal("one mention")
	}
}

func TestPingTheTextOfAStepWithNoActorDoesNotStartWithADash(t *testing.T) {
	for _, who := range []string{"", "  "} {
		if got := pingMessage(who, "carol", "1", "Roll", "run-0123456789ab"); !strings.HasPrefix(got, "@carol asks for step 1") {
			t.Fatalf("%q", got)
		}
	}
	if got := pingMessage("@alice-builder @bob", "carol", "1", "Roll", "run-0123456789ab"); !strings.HasPrefix(got, "@alice-builder @bob — @carol asks") {
		t.Fatalf("%q", got)
	}
}

func TestTimelineTheRawEventsOfTheRunPageHideTheValueOfASecret(t *testing.T) {
	c := newClkEnv(t)
	concept := strings.Replace(rollConcept, "TAG matches /v[0-9]+/", "TAG matches /v[0-9]+/; API_TOKEN matches /[a-z0-9]+/", 1)
	concept = strings.Replace(concept, "roll ${TAG} on ${HOST}", "roll ${TAG} on ${HOST} with ${API_TOKEN}", 1)
	c.shareConceptText(fmt.Sprintf(concept, "", ""), "HOST=host-a\nTAG=v1\nAPI_TOKEN=abc\n")
	if w := c.giveStanding("alice"); w.Code != http.StatusCreated {
		t.Fatal(w.Body.String())
	}
	id := c.requested("bot-alice", map[string]string{"HOST": "host-a", "TAG": "v2", "API_TOKEN": "s3cr3t"})
	c.pressGo(id, "carol", "yes")
	for _, b := range []map[string]any{{"ev": "start", "step": "0100-roll", "sid": "s1"}, {"ev": "done", "step": "0100-roll", "sid": "s2", "proof": "rolled with s3cr3t ok"}} {
		if w := c.mark(id, "bot-alice", b); w.code != http.StatusOK {
			t.Fatalf("%d %s", w.code, w.body)
		}
	}
	body := c.do("GET", "/api/v1/runs/"+id, "bob", nil).Body.String()
	if strings.Contains(body, "s3cr3t") || !strings.Contains(body, "rolled with (secret) ok") {
		t.Fatalf("the proof is on the page with the secret covered, in the events and in the timeline: %s", body)
	}
}

func TestPingTwoAtTheSameMomentTheSecondIsToldAndTheLineIsWrittenOnce(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.running()
	inner := false
	c.srv.failPost = func(p *model.Post) bool { // while the first message is on its way, the same account's second ping goes through
		if !inner && strings.Contains(p.Message, "asks for step") {
			inner = true
			if w := c.ping(id, "carol", ""); w.Code != http.StatusOK {
				t.Fatalf("the inner ping: %d %s", w.Code, w.Body.String())
			}
		}
		return false
	}
	if w := c.ping(id, "carol", ""); w.Code != http.StatusTooManyRequests {
		t.Fatalf("the outer ping is told: %d %s", w.Code, w.Body.String())
	}
	if n := strings.Count(strings.Join(c.evs(id), ","), "pinged"); n != 1 {
		t.Fatalf("one line: %d", n)
	}
}

func TestTimelineEveryTextFieldOfALineHidesASecret(t *testing.T) {
	hide := secretHider(map[string]string{"API_TOKEN": "s3cr3t"})
	got := hideEvents([]RunEvent{{Value: "s3cr3t", Proof: "s3cr3t", Why: "s3cr3t", What: "s3cr3t", How: "s3cr3t", Step: "1"}}, hide)[0]
	for name, v := range map[string]string{"value": got.Value, "proof": got.Proof, "why": got.Why, "what": got.What, "how": got.How} {
		if v != "(secret)" {
			t.Fatalf("%s: %q", name, v)
		}
	}
	if got.Step != "1" {
		t.Fatal("the rest stays")
	}
}
