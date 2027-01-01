package main

import (
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// The pilot's concept of docs/examples/backend-rollout, run end to end through the plugin's own routes, store and tick on a fake chat server and
// a fake edge, on a clock of the test: this repository has no local Mattermost to run it on (the live run is in manual-check.md).

func TestClockTheExampleRolloutRunsInItsWindowEndToEnd(t *testing.T) {
	raw, err := os.ReadFile("../../docs/examples/backend-rollout/playbook.md")
	if err != nil {
		t.Fatal(err)
	}
	values, err := os.ReadFile("../../docs/examples/backend-rollout/run-2026-12-21/values.env")
	if err != nil {
		t.Fatal(err)
	}
	botOwners["bot-rollout"], botOwners["bot-curator"] = "alice", "alice" // the roles of the example: bots of the owner
	defer delete(botOwners, "bot-rollout")
	defer delete(botOwners, "bot-curator")
	c := newClkEnv(t)
	c.srv.users["bot-rollout"], c.srv.users["bot-curator"] = "rollout-bot", "rollout-curator"
	c.shareConceptText(string(raw), strings.ReplaceAll(strings.TrimPrefix(string(values), "# concept: ../plan.md\n"), "\r", ""))
	if w := c.giveStanding("alice"); w.Code != http.StatusCreated {
		t.Fatalf("the standing agreement: %d %s", w.Code, w.Body.String())
	}
	asked := map[string]string{"TAG": "v1.8.0", "DAY": "2026-12-21"}

	// 09:00 in Moscow: the role asks, the owner's co-owner presses, and nothing is called before the window of its step
	c.at("2026-12-21T06:00:00Z")
	first := c.requested("bot-rollout", asked)
	second := c.requested("bot-rollout", asked)
	c.pressCard(first, c.run(first).GoCard, "carol", "yes")
	c.pressCard(second, c.run(second).GoCard, "alice", "yes")
	if c.run(first).Phase != PhaseRunning || c.run(second).Phase != PhaseQueued {
		t.Fatalf("the lock backend-prod lets one run in: %s %s %v %v", c.run(first).Phase, c.run(second).Phase, c.evs(second), c.srv.logs)
	}
	if strings.Contains(c.lastPost(first), "ready now") {
		t.Fatalf("staging is not ready before 10:00: %s", c.lastPost(first))
	}
	if got := c.due(first, ClockWindow); got != at(t, "2026-12-21T07:00:00Z").Unix() {
		t.Fatalf("the window of staging opens at 10:00 in Moscow: %d", got)
	}

	// 10:00: staging opens, its actor is called once, does it
	c.at("2026-12-21T07:00:00Z")
	c.tick()
	if !strings.Contains(c.lastPost(first), "step 0100-staging") || !strings.Contains(c.lastPost(first), "rollout-bot") || strings.Contains(c.lastPost(first), "@rollout-bot") {
		t.Fatalf("the actor is called at the window by its plain login: %q", c.lastPost(first))
	}
	do := func(run, step, sid string) {
		t.Helper()
		if w := c.mark(run, "bot-rollout", map[string]any{"ev": "start", "step": step, "sid": sid}); w.code != http.StatusOK {
			t.Fatalf("start %s: %d %s", step, w.code, w.body)
		}
		if w := c.mark(run, "bot-rollout", map[string]any{"ev": "done", "step": step, "sid": sid, "proof": "`smoke` exits 0"}); w.code != http.StatusOK {
			t.Fatalf("done %s: %d %s", step, w.code, w.body)
		}
	}
	c.advance(5 * time.Minute)
	do(first, "0100-staging", "s1")

	// prod waits for 10:30
	if w := c.mark(first, "bot-rollout", map[string]any{"ev": "start", "step": "0200-prod", "sid": "s2"}); w.code != http.StatusConflict || !strings.Contains(w.body, "before its window") {
		t.Fatalf("prod is not started before its window: %d %s", w.code, w.body)
	}
	c.at("2026-12-21T07:30:00Z")
	c.tick()
	if !strings.Contains(c.lastPost(first), "step 0200-prod") {
		t.Fatalf("prod opens at 10:30: %q", c.lastPost(first))
	}
	do(first, "0200-prod", "s2")

	// the curator reports, and the run ends: the lock passes to the run that waited, with its window already open
	if w := c.mark(first, "bot-curator", map[string]any{"ev": "start", "step": "0300-report", "sid": "s3"}); w.code != http.StatusOK {
		t.Fatalf("%d %s", w.code, w.body)
	}
	if w := c.mark(first, "bot-curator", map[string]any{"ev": "done", "step": "0300-report", "sid": "s3", "proof": "https://chat.example/p/9"}); w.code != http.StatusOK {
		t.Fatalf("%d %s", w.code, w.body)
	}
	if c.run(first).Phase != "finished" || c.run(second).Phase != PhaseRunning {
		t.Fatalf("%s %s", c.run(first).Phase, c.run(second).Phase)
	}
	if !strings.Contains(c.lastPost(second), "step 0100-staging") {
		t.Fatalf("the second run calls its first actor: %q", c.lastPost(second))
	}
	for _, r := range rowsOf(c, first) {
		if r.FiredAt == 0 {
			t.Fatalf("a finished run keeps no clock: %+v", r)
		}
	}

	// nobody does the second run's step: it stands when the window closes at 12:00, and its card asks the people who decide
	c.at("2026-12-21T09:00:00Z")
	c.tick()
	if r := c.run(second); r.Phase != PhaseStood || r.StandCard == "" {
		t.Fatalf("the window closed with staging not started: %+v", r)
	}
	c.pressStand(second, "alice", "no")
	if c.run(second).Phase != "stopped" {
		t.Fatalf("%s", c.run(second).Phase)
	}

	// the role asks again and nobody presses: the run lapses, and it is the owner of the role's bot who is told, not the bot
	c.advance(25 * time.Hour) // the limit of the role is two a day
	third := c.requested("bot-rollout", asked)
	c.advance(25 * time.Hour)
	c.tick()
	if c.run(third).Phase != PhaseLapsed || c.told("bot-rollout", "") != 0 || c.told("alice", "lapsed") < 1 {
		t.Fatalf("%s: bot %d, owner %d", c.run(third).Phase, c.told("bot-rollout", ""), c.told("alice", "lapsed"))
	}
}
