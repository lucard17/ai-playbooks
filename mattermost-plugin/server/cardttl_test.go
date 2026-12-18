package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// The edge's card lives for the `ttl` of its spec (ai-most: 1 s to a week; its own default is 15 minutes), so every card the plugin
// orders names its own life. The plan says it (`Go within:`, `Agree within:`, a step's `within:`); else the settings do (GoWithin, 30m;
// CardTTLHours, 2); a stand card is a step's card.

func (c *clkEnv) goTTL(id string) any {
	c.t.Helper()
	o, ok := c.cards.orders[c.run(id).GoCard]
	if !ok {
		c.t.Fatalf("no go card ordered for %+v", c.run(id))
	}
	return o.Spec["ttl"]
}

func (c *clkEnv) fresh(settings map[string]any, headers string) string {
	c.t.Helper()
	delete(c.srv.settings, "GoWithin")
	for k, v := range settings {
		c.srv.settings[k] = v
	}
	c.shareTwo(headers, "", "")
	return c.asked()
}

func TestCardTTLTheGoCardLivesHalfAnHourByDefault(t *testing.T) {
	c := newClkEnv(t)
	if got := c.goTTL(c.fresh(nil, "")); got != 30*60 {
		t.Fatalf("GoWithin defaults to 30 minutes: %v", got)
	}
}

func TestCardTTLTheGoWithinSettingIsTheFallbackAndTheHeaderWins(t *testing.T) {
	c := newClkEnv(t)
	if got := c.goTTL(c.fresh(map[string]any{"GoWithin": "2h"}, "")); got != 7200 {
		t.Fatalf("the setting: %v", got)
	}
	c = newClkEnv(t)
	if got := c.goTTL(c.fresh(map[string]any{"GoWithin": "2h"}, "Go within: 20m")); got != 1200 {
		t.Fatalf("the plan says it first: %v", got)
	}
}

func TestCardTTLAnOutOfRangeGoWithinSettingFallsBackOrIsCut(t *testing.T) {
	for bad, want := range map[string]int{"0": 1800, "x": 1800, "-5m": 1800, "": 1800, "240h": 7 * 86400, "10d": 1800, "30s": 1800, "59s": 1800, "500ms": 1800, "1m": 60} {
		c := newClkEnv(t)
		id := c.fresh(map[string]any{"GoWithin": bad}, "")
		if got := c.goTTL(id); got != want {
			t.Fatalf("%q: %v, want %d", bad, got, want)
		}
		if got := c.due(id, ClockGoLapse) - c.now.Unix(); got != int64(want) {
			t.Fatalf("%q: the run lapses when the card does: %d, want %d", bad, got, want)
		}
	}
}

func TestCardTTLTheRunLapsesWhenItsCardCanNoLongerBePressed(t *testing.T) {
	c := newClkEnv(t)
	id := c.fresh(nil, "Go within: 20m")
	if got := c.due(id, ClockGoLapse) - c.now.Unix(); got != 1200 {
		t.Fatalf("the lapse follows the card's life: %d", got)
	}
	c = newClkEnv(t)
	id = c.fresh(nil, "")
	if got := c.due(id, ClockGoLapse) - c.now.Unix(); got != 1800 {
		t.Fatalf("the lapse of the default life: %d", got)
	}
}

func TestCardTTLAReminderComesInsideTheCardsLifeAtHalfOfItWhenTheIntervalIsLonger(t *testing.T) {
	c := newClkEnv(t)
	id := c.fresh(nil, "Go within: 20m") // RemindEvery is an hour
	if got := c.due(id, ClockGoRemind) - c.now.Unix(); got != 600 {
		t.Fatalf("half of the life: %d", got)
	}
	c = newClkEnv(t)
	id = c.fresh(map[string]any{"GoWithin": "24h"}, "")
	if got := c.due(id, ClockGoRemind) - c.now.Unix(); got != 3600 {
		t.Fatalf("a long life keeps RemindEvery: %d", got)
	}
	c = newClkEnv(t)
	id = c.fresh(map[string]any{"GoWithin": "24h", "RemindEvery": "10m"}, "")
	if got := c.due(id, ClockGoRemind) - c.now.Unix(); got != 600 {
		t.Fatalf("a shorter interval is kept: %d", got)
	}
}

func TestCardTTLTheStandCardLivesTheStepsWithinElseTheGoWithinElseTheSetting(t *testing.T) {
	for _, tc := range []struct {
		name, headers, k1 string
		setting           any
		want              int
	}{
		{"the step's within", "Go within: 20m", "  within:  40m\n", nil, 2400},
		{"the plan's go within", "Go within: 20m", "", nil, 1200},
		{"the GoWithin setting", "", "", "3h", 3 * 3600},
		{"the default", "", "", nil, 1800},
	} {
		c := newClkEnv(t)
		delete(c.srv.settings, "GoWithin")
		if tc.setting != nil {
			c.srv.settings["GoWithin"] = tc.setting
		}
		c.shareTwo(tc.headers, window3to5+tc.k1, "")
		c.at("2026-12-20T08:00:00Z")
		id := c.asked()
		c.at("2026-12-20T08:10:00Z")
		c.pressGo(id, "carol", "yes")
		r := c.run(id)
		if r.StandCard == "" {
			t.Fatalf("%s: the run stands with a card: %+v", tc.name, r)
		}
		if got := c.cards.orders[r.StandCard].Spec["ttl"]; got != tc.want {
			t.Fatalf("%s: %v, want %d", tc.name, got, tc.want)
		}
	}
}

func TestCardTTLTheAgreementCardFromGit(t *testing.T) {
	for _, tc := range []struct {
		name    string
		setting any
		header  string
		want    int
	}{
		{"two hours by default", nil, "", 7200},
		{"the setting", "3", "", 3 * 3600},
		{"the edges", "168", "", 168 * 3600},
		{"zero falls back", "0", "", 7200},
		{"a week and an hour falls back", "169", "", 7200},
		{"not a number falls back", "soon", "", 7200},
		{"the plan says it first", "3", "Agree within: 90m\n", 5400},
	} {
		g := newGitEnv(t)
		if tc.setting != nil {
			g.srv.settings["CardTTLHours"] = tc.setting
		}
		text := planOf("roll the release")
		if tc.header != "" {
			text = strings.Replace(text, "Goal:", tc.header+"Goal:", 1)
		}
		g.mustPush(g.commit(sh(1), ftree{}.put("ops/rollout/backend/plan.md", text), ""))
		ids := g.agreeCards()
		if len(ids) != 1 {
			t.Fatalf("%s: one agreement card: %v", tc.name, g.cards.order)
		}
		if got := g.cards.orders[ids[0]].Spec["ttl"]; got != tc.want {
			t.Fatalf("%s: %v, want %d", tc.name, got, tc.want)
		}
	}
}

func TestCardTTLNoCardGoesOutWithoutATTL(t *testing.T) {
	c := newClkEnv(t)
	c.fresh(nil, "")
	for _, id := range c.cards.order {
		if _, ok := c.cards.orders[id].Spec["ttl"].(int); !ok {
			t.Fatalf("card %s has no ttl: %v", id, c.cards.orders[id].Spec)
		}
	}
}

func TestCardTTLABadHeaderRefusesTheRequestAndNamesIt(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("Go within: 9d", "", "")
	w := c.request("alice", nil)
	if w.Code < 400 || !strings.Contains(w.Body.String(), "Go within: '9d'") {
		t.Fatal(fmt.Sprintf("a life over a week is refused with its name: %d %s", w.Code, w.Body.String()))
	}
	_ = time.Second
}

type recordOrder struct{ got CardOrder }

func (r *recordOrder) Order(o CardOrder) (string, error) { r.got = o; return "c", nil }
func (r *recordOrder) Close(string) error                { return nil }

func TestCardTTLTheOrdererNamesALifeInRangeAndLeavesTheSpecOfTheCallerAlone(t *testing.T) {
	for _, tc := range []struct {
		ttl       int
		agreement bool
		want      int
	}{{0, true, 7200}, {-4, true, 7200}, {0, false, 1800}, {-4, false, 1800}, {1, false, 1}, {1800, false, 1800}, {7 * 86400, false, 7 * 86400}, {8 * 86400, false, 7 * 86400}} {
		rec := &recordOrder{}
		spec := map[string]any{"do": "x"}
		if _, err := (ttlOrderer{rec, 7200}).Order(CardOrder{Spec: spec, TTL: tc.ttl, Agreement: tc.agreement}); err != nil {
			t.Fatal(err)
		}
		if rec.got.Spec["ttl"] != tc.want {
			t.Fatalf("%d (agreement %v): %v, want %d", tc.ttl, tc.agreement, rec.got.Spec["ttl"], tc.want)
		}
		if _, ok := spec["ttl"]; ok {
			t.Fatalf("the caller's spec is not touched: %v", spec)
		}
	}
}

func TestCardTTLAValueMayNotChangeTheLifeOfACard(t *testing.T) {
	base := "# Playbook: t\nGoal: g\n%s| # | Step | Who | After | Done when | If not |\n|--|--|--|--|--|--|\n| 1 | a | alice | | 1 | stop |\n"
	a, _ := ParsePlan(fmt.Sprintf(base, "Go within: 20m\n"))
	for _, other := range []string{"Go within: 30m\n", "Agree within: 20m\n", ""} {
		b, _ := ParsePlan(fmt.Sprintf(base, other))
		if skeleton(a) == skeleton(b) {
			t.Fatalf("%q must change the skeleton", other)
		}
	}
}

func TestCardTTLNoNextReminderIsSetWhenItWouldComeAtTheCardsDeath(t *testing.T) {
	c := newClkEnv(t)
	id := c.fresh(nil, "Go within: 20m") // reminders at 10 m, then the gap doubles; the lapse is at 20 m
	c.tickAfter(10 * time.Minute)
	if c.threadPosts(id, "still waits for a press") != 1 {
		t.Fatal("the first reminder came at half the life")
	}
	if got := c.rows(id); strings.Contains(got, "go-remind//2") {
		t.Fatalf("the next one would come at the card's death, so it is not set: %s", got)
	}
}

func TestCardTTLARunFoundWithoutRowsExpiresFromItsRequestNotFromTheSweep(t *testing.T) {
	c := newClkEnv(t)
	delete(c.srv.settings, "GoWithin") // the default, 30 minutes
	c.shareTwo("", "", "")
	late, soon := c.asked(), c.asked()
	mem := c.p.store.(*MemoryStore)
	mem.clocks = nil // the rows are gone: the sweep makes them again
	c.tickAfter(6 * time.Minute)
	for _, id := range []string{late, soon} {
		if got, want := c.due(id, ClockGoLapse), c.run(id).StartedAt+1800; got != want {
			t.Fatalf("the lapse counts from the request: %d, want %d", got, want)
		}
	}
	// and one found long after its life has run out lapses at the next tick
	d := c.asked()
	c.p.store.(*MemoryStore).clocks = nil
	c.advance(40 * time.Minute)
	c.tick()
	c.tick()
	if c.run(d).Phase != PhaseLapsed {
		t.Fatalf("requested 40 minutes ago, GoWithin 30m: %s", c.run(d).Phase)
	}
}

func TestCardTTLNoReminderFallsInTheLastTenthOfACardsLife(t *testing.T) {
	c := newClkEnv(t)
	delete(c.srv.settings, "GoWithin")
	c.srv.settings["RemindEvery"] = "10m" // 600 s, then the gap doubles: the second would come at 1800 s, the death of the card
	c.shareTwo("", "", "")
	id := c.asked()
	c.tickAfter(10 * time.Minute)
	if c.threadPosts(id, "still waits for a press") != 1 {
		t.Fatal("the first reminder")
	}
	if got := c.rows(id); strings.Contains(got, "go-remind//2") {
		t.Fatalf("a reminder is set for the last tenth of the card's life: %s", got)
	}
}

func TestCardTTLTheLapseNamesTheLifeOfThePlansCardNotTheSetting(t *testing.T) {
	c := newClkEnv(t)
	id := c.fresh(nil, "Go within: 20m")
	c.tickAfter(21 * time.Minute)
	if c.run(id).Phase != PhaseLapsed || c.told("alice", "within 20m0s") != 1 {
		t.Fatalf("the requester is told the plan's life: %s", c.run(id).Phase)
	}
}

func TestCardTTLARunFoundWithoutRowsIsRemindedAtOnceWhenItsReminderIsOverdue(t *testing.T) {
	c := newClkEnv(t)
	delete(c.srv.settings, "GoWithin")
	c.srv.settings["RemindEvery"] = "5m"
	c.shareTwo("", "", "")
	id := c.asked()
	c.p.store.(*MemoryStore).clocks = nil
	c.tickAfter(6 * time.Minute) // the sweep makes the rows: the reminder was due a minute ago
	c.tick()
	if c.threadPosts(id, "still waits for a press") != 1 {
		t.Fatalf("an overdue reminder comes at the next tick: %s", c.rows(id))
	}
}
