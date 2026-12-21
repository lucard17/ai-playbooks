package main

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A pause of a step's reminders (docs/decisions.md, D53): the actor of the step holds the nudges of a ready step or of an overdue
// holder and the stand that ends the chain for 1m to 4h; a mark of the step supersedes the pause.

func (c *clkEnv) pause(id, user, step, why, for_ string) *httptest.ResponseRecorder {
	c.t.Helper()
	return c.do("POST", "/api/v1/runs/"+id+"/pause", user, map[string]any{"step": step, "why": why, "for": for_})
}

func TestPauseTheActorHoldsTheNudgesAndTheStandForAWhile(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.running()
	before := len(c.evs(id))
	until := c.now.Unix() + 1800
	w := c.pause(id, "bot-alice", "0100-pre", "peer guard turn", "30m")
	if w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	m := decode(t, w)
	if m["run"] != id || m["step"] != "0100-pre" || int64(m["paused_until"].(float64)) != until || m["for"] != "30m" ||
		m["by"] != "alice-builder" || m["why"] != "peer guard turn" {
		t.Fatalf("answer: %v", m)
	}
	// the journal has the line, with the step, the actor, the reason and until; the run's state is unchanged
	evs, _ := c.p.store.RunEvents(id)
	if len(evs) != before+1 {
		t.Fatalf("one line is written: %v", c.evs(id))
	}
	ev := evs[len(evs)-1]
	if ev.Ev != "nudges-paused" || ev.Step != "0100-pre" || ev.By != "alice-builder" || ev.Why != "peer guard turn" ||
		ev.Value != strconv.FormatInt(until, 10) || ev.SHA != c.digest || ev.Via != "plugin" || ev.Origin != OriginPlugin || ev.SentBy != "bot-alice" {
		t.Fatalf("line: %+v", ev)
	}
	if r := c.run(id); r.Phase != PhaseRunning {
		t.Fatalf("the run is unchanged: %+v", r)
	}
	// the timeline shows the pause with who and why
	d := decode(t, c.do("GET", "/api/v1/runs/"+id, "mallory", nil))
	var found map[string]any
	for _, x := range d["timeline"].([]any) {
		if entry := x.(map[string]any); entry["ev"] == "nudges-paused" {
			found = entry
		}
	}
	if found == nil || !strings.Contains(found["label"].(string), "reminders paused") || found["by"] != "alice-builder" ||
		found["text"] != "peer guard turn" {
		t.Fatalf("timeline: %v", found)
	}
	// 2, 4, 8 and 16 minutes into the pause: no nudge and no stand
	for _, step := range []time.Duration{2 * time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute} {
		c.tickAfter(step)
		if n := c.threadPosts(id, "still waits for @alice-builder to start step 0100-pre — Roll staging."); n != 0 {
			t.Fatalf("a nudge during the pause at %s: %d", c.now.Format(time.RFC3339), n)
		}
		if c.threadPosts(id, "stands:") != 0 || c.run(id).Phase != PhaseRunning {
			t.Fatalf("the run stood during the pause: %s %v", c.run(id).Phase, c.evs(id))
		}
	}
	// at the end of the pause the chain goes on with the same count: the first nudge is fired, not a reset
	c.tickAfter(14 * time.Minute) // +30m
	if n := c.threadPosts(id, "still waits for @alice-builder to start step 0100-pre — Roll staging."); n != 1 || countOf(c.evs(id), "step-nudged") != 1 {
		t.Fatalf("the chain goes on when the pause ends: %d posts, %v", n, c.evs(id))
	}
	evs, _ = c.p.store.RunEvents(id)
	if last := evs[len(evs)-1]; last.Ev != "step-nudged" || last.Value != "1" {
		t.Fatalf("the count of nudges is not reset: %+v", last)
	}
	// and the chain reaches the stand
	c.untilStood(id)
	if c.run(id).Phase != PhaseStood || lastStood(c, id).Value != CauseReady {
		t.Fatalf("the stand after the pause: %s %+v", c.run(id).Phase, lastStood(c, id))
	}
}

func TestPauseTheHolderChainAndTheStampOfTheStep(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "  within:  1h\n", "")
	id := c.running()
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0100-pre", "sid": "s1"}); w.code != http.StatusOK {
		t.Fatalf("%d %s", w.code, w.body)
	}
	c.tickAfter(time.Hour) // 11:00: overdue, the chain of the holder begins for 11:15
	if !contains(c.evs(id), "overdue") {
		t.Fatalf("the step is overdue: %v", c.evs(id))
	}
	until := c.now.Unix() + 1800
	if w := c.pause(id, "bot-alice", "0100-pre", "a clean turn", "30m"); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	evs, _ := c.p.store.RunEvents(id)
	ev := evs[len(evs)-1]
	if ev.Ev != "nudges-paused" || ev.Step != "0100-pre" || ev.By != "alice-builder" || ev.Why != "a clean turn" ||
		ev.Value != strconv.FormatInt(until, 10) || ev.SHA != c.digest || ev.SentBy != "bot-alice" {
		t.Fatalf("stamp of the step: %+v", ev)
	}
	// the row is due at +15m and is held until the end of the pause: no holder nudge
	c.tickAfter(15 * time.Minute)
	if countOf(c.evs(id), "holder-nudged") != 0 || c.threadPosts(id, "still holds step 0100-pre") != 0 {
		t.Fatalf("a holder nudge during the pause: %v", c.evs(id))
	}
	if got := c.due(id, ClockHolderWait); got != until {
		t.Fatalf("the row waits for the end of the pause: %d, want %d", got, until)
	}
	// after the pause the chain goes on
	c.tickAfter(15 * time.Minute)
	if countOf(c.evs(id), "holder-nudged") != 1 || c.threadPosts(id, "still holds step 0100-pre") != 1 {
		t.Fatalf("the holder chain goes on after the pause: %v", c.evs(id))
	}
	c.untilStood(id)
	if c.run(id).Phase != PhaseStood || lastStood(c, id).Value != CauseHolder {
		t.Fatalf("the stand after the pause: %s %+v", c.run(id).Phase, lastStood(c, id))
	}
}

func TestPauseAMarkOfTheStepSupersedesIt(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "  within:  1h\n", "")
	id := c.running()
	if w := c.pause(id, "bot-alice", "0100-pre", "a clean turn", "4h"); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	c.advance(5 * time.Minute)
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0100-pre", "sid": "s1"}); w.code != http.StatusOK {
		t.Fatalf("%d %s", w.code, w.body)
	}
	c.tickAfter(time.Hour) // 11:05: overdue, the holder's chain begins for 11:20
	if !contains(c.evs(id), "overdue") {
		t.Fatalf("%v", c.evs(id))
	}
	c.tickAfter(15 * time.Minute) // 11:20: the old pause does not hold the nudge
	if countOf(c.evs(id), "holder-nudged") != 1 || c.threadPosts(id, "still holds step 0100-pre") != 1 {
		t.Fatalf("the mark supersedes the pause: %v", c.evs(id))
	}
}

func TestPausedUntilReadsTheLatestPauseAfterTheLastMark(t *testing.T) {
	pause := func(v string) RunEvent { return RunEvent{Ev: "nudges-paused", Step: "1", Value: v} }
	mark := RunEvent{Ev: "start", Step: "1"}
	for _, c := range []struct {
		events []RunEvent
		want   int64
	}{
		{[]RunEvent{pause("5000"), mark}, 0},
		{[]RunEvent{mark, pause("5000")}, 5000},
		{[]RunEvent{pause("5000"), pause("7000")}, 7000},
		{[]RunEvent{pause("not-a-time")}, 0},
		{[]RunEvent{{Ev: "nudges-paused", Step: "2", Value: "5000"}, mark}, 0},
		{[]RunEvent{{Ev: "overdue", Step: "1"}, pause("5000")}, 5000},
	} {
		if got := pausedUntil(c.events, "1"); got != c.want {
			t.Errorf("pausedUntil(%+v) = %d, want %d", c.events, got, c.want)
		}
	}
}

func TestPauseWhoMayAndWhatIsRefused(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.running()
	before := len(c.evs(id))
	refuse := func(name string, w *httptest.ResponseRecorder, code int, msg string) {
		t.Helper()
		if w.Code != code || !strings.Contains(w.Body.String(), msg) {
			t.Errorf("%s: %d %s, want %d with %q", name, w.Code, w.Body.String(), code, msg)
		}
	}
	// who may pause: only the actor's bot
	refuse("another bot of the owner", c.pause(id, "bot-alice2", "0100-pre", "clean turn", "30m"), 403, "step 0100-pre is alice-builder's")
	refuse("a bot of another owner", c.pause(id, "bot-bob", "0100-pre", "clean turn", "30m"), 403, "step 0100-pre is alice-builder's")
	refuse("a person", c.pause(id, "alice", "0100-pre", "clean turn", "30m"), 403, "pausing reminders comes only from a bot, through aimost api")
	refuse("an unknown account", c.pause(id, "ghost", "0100-pre", "clean turn", "30m"), 403, "unknown account")
	// a step of a person is not paused by a tool
	pc := newClkEnv(t)
	pc.sharedWith("who:     alice-builder\n  say:     Roll staging", "who:     carol\n  say:     Roll staging")
	pid := pc.running()
	refuse("a person's step", pc.pause(pid, "bot-alice", "0100-pre", "clean turn", "30m"), 403,
		"step 0100-pre is a person's: the reminders of her step are not paused by a tool")
	if countOf(pc.evs(pid), "nudges-paused") != 0 {
		t.Fatalf("a person's step took a pause: %v", pc.evs(pid))
	}
	// another actor's step
	oc := newClkEnv(t)
	oc.sharedWith("who:     alice-builder\n  after:   0100-pre", "who:     alice-ops\n  after:   0100-pre")
	oid := oc.running()
	refuse("another actor's step", oc.pause(oid, "bot-alice", "0200-prod", "clean turn", "30m"), 403, "step 0200-prod is alice-ops's")
	// a mirror run
	if _, err := c.p.store.AddRunEvents("roll", "mirror-run-1", 1, "bot-alice", 100, []RunEvent{{Seq: 0, Ev: "start", Step: "0100-pre", TS: 1}}); err != nil {
		t.Fatal(err)
	}
	refuse("a mirror run", c.pause("mirror-run-1", "bot-alice", "0100-pre", "clean turn", "30m"), 409,
		"this run is the mirror's: the tool on the machine that made it keeps its clocks; the plugin only mirrors it")
	// a run that is not running
	asked := c.asked()
	refuse("a requested run", c.pause(asked, "bot-alice", "0100-pre", "clean turn", "30m"), 409, "the run is not running: requested")
	for _, phase := range []string{PhaseQueued, PhaseStood, "finished", "stopped", PhaseCancelled, PhaseLapsed, PhaseDeclined} {
		if _, _, err := c.p.store.Transit(id, "", c.now.Unix(), func(ctx TransitCtx) (Transition, error) {
			next := ctx.Run
			next.Phase = phase
			return Transition{Next: &next}, nil
		}); err != nil {
			t.Fatal(err)
		}
		refuse("a "+phase+" run", c.pause(id, "bot-alice", "0100-pre", "clean turn", "30m"), 409, "the run is not running: "+phase)
	}
	if _, _, err := c.p.store.Transit(id, "", c.now.Unix(), func(ctx TransitCtx) (Transition, error) { // back to running for the rest
		next := ctx.Run
		next.Phase = PhaseRunning
		return Transition{Next: &next}, nil
	}); err != nil {
		t.Fatal(err)
	}
	// an unknown step, a missing step, a bad duration, a bad reason and a bad body
	refuse("an unknown step", c.pause(id, "bot-alice", "9", "clean turn", "30m"), 404, "no step 9 in playbook roll")
	refuse("no step", c.pause(id, "bot-alice", "", "clean turn", "30m"), 400, "a pause names its step")
	for _, bad := range []string{"0m", "59s", "5h", "1d", "abc", "241m", "", "30M", " 30m"} {
		refuse("for "+strconv.Quote(bad), c.pause(id, "bot-alice", "0100-pre", "clean turn", bad), 400,
			"for is a duration from 1m to 4h, like 30m or 2h")
	}
	for _, why := range []string{"", "   ", strings.Repeat("x", 201), "a\nb", "a\rb", "a\x01b"} {
		refuse("why "+strconv.Quote(why), c.pause(id, "bot-alice", "0100-pre", why, "30m"), 400,
			"the reason is a line of 1 to 200 characters")
	}
	refuse("a field the route does not know", c.do("POST", "/api/v1/runs/"+id+"/pause", "bot-alice",
		map[string]any{"step": "0100-pre", "why": "clean turn", "for": "30m", "record": "r1"}), 400,
		"pausing the reminders names only the step, the reason and for")
	refuse("no body", c.do("POST", "/api/v1/runs/"+id+"/pause", "bot-alice", nil), 400,
		"pausing the reminders names only the step, the reason and for")
	refuse("a bad run id", c.pause("BAD", "bot-alice", "0100-pre", "clean turn", "30m"), 400, "bad run id")
	if got := c.evs(id); len(got) != before {
		t.Fatalf("a refusal wrote a line: %v", got)
	}
	// the ends of the range are taken
	for _, x := range []struct {
		for_ string
		secs int64
	}{{"1m", 60}, {"4h", 14400}} {
		w := c.pause(id, "bot-alice", "0100-pre", "clean turn", x.for_)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", x.for_, w.Code, w.Body.String())
		}
		if m := decode(t, w); int64(m["paused_until"].(float64)) != c.now.Unix()+x.secs || m["for"] != x.for_ {
			t.Fatalf("%s: %v", x.for_, m)
		}
	}
}
