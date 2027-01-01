package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

// What the plugin says to an actor or to a person is said in the thread of the run (docs/decisions.md, D41): who is mentioned, how often, and
// what a failure of the server does to a notice.

// sharedWith shares the plan of two steps with the text of the plan changed by the replacer pairs (old, new, old, new ...).
func (c *clkEnv) sharedWith(replace ...string) {
	c.t.Helper()
	text := fmt.Sprintf(rollTwo, "", "", "")
	for i := 0; i+1 < len(replace); i += 2 {
		if !strings.Contains(text, replace[i]) {
			c.t.Fatalf("the plan has no %q", replace[i])
		}
		text = strings.Replace(text, replace[i], replace[i+1], 1)
	}
	c.shareTwoOf(text)
}

// standPost is the post that says the run stands.
func (c *clkEnv) standPost(id string) string {
	root := c.run(id).Thread
	for _, p := range c.srv.sent {
		if p.RootId == root && strings.Contains(p.Message, "stands:") {
			return p.Message
		}
	}
	return ""
}

func TestStandTheCuratorIsMentionedByTheLoginOfItsBot(t *testing.T) {
	c := newClkEnv(t)
	c.sharedWith("Curator: alice-ops", "Curator: ops")
	c.srv.bots = []string{"zed-ops"}
	id := c.running()
	c.untilStood(id)
	got := c.standPost(id)
	if !strings.HasPrefix(got, "zed-ops ") || strings.Contains(got, "@zed-ops") || strings.Contains(got, "@ops") {
		t.Fatalf("the stand names the plain login of the curator's bot: %q", got)
	}
}

func TestStandTheCuratorNamedAllOrHereIsNeverAChannelMention(t *testing.T) {
	for _, name := range []string{"all", "here", "channel", "**x**"} {
		c := newClkEnv(t)
		c.sharedWith("Curator: alice-ops", "Curator: "+name)
		id := c.running()
		c.untilStood(id)
		got := c.standPost(id)
		if got == "" || strings.Contains(got, "@"+name) || strings.Contains(got, "**x**") {
			t.Fatalf("Curator: %s must not become a mention or live markup: %q", name, got)
		}
	}
}

// the list of bots is not there: a reminder is not stored, or posted, with no mention in it; it waits for the next tick, and no slot of the six is lost
func TestClockAFailedLookupOfBotsIsNotBakedIntoAReminder(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.running()
	botsOnly(c)
	c.srv.botListErr = true
	c.tickAfter(15 * time.Minute) // the first reminder is due
	if c.threadPosts(id, "still waits for") != 0 {
		t.Fatalf("a reminder that mentions nobody is not posted: %q", c.lastPost(id))
	}
	rows, _ := c.p.store.Clocks(id)
	for _, r := range rows {
		if strings.Contains(r.Notice, "zed-") || strings.Contains(r.Notice, "(no bot)") {
			t.Fatalf("the row keeps the name as written, not a lookup that failed: %s", r.Notice)
		}
	}
	c.srv.botListErr = false
	c.tickAfter(time.Minute)
	if c.threadPosts(id, "still waits for zed-alice-builder to start step 0100-pre — Roll staging.") != 1 {
		t.Fatalf("the next tick delivers it with the bot's plain login: %q", c.lastPost(id))
	}
	c.untilStood(id)
	if n := c.threadPosts(id, "still waits for zed-alice-builder to start"); n != 6 || c.threadPosts(id, "(no bot)") != 0 || c.threadPosts(id, "@zed-alice-builder") != 0 {
		t.Fatalf("six reminders in all, each with the bot named plainly: %d", n)
	}
}

// the names of a decision are looked up when the notice is delivered, never inside the step that holds the run's lock
func TestClockTheDecisionAsksTheServerNothing(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.running()
	botsOnly(c)
	c.srv.failPost = func(*model.Post) bool { return true } // nothing is delivered: what stays is what the decision wrote
	c.tickAfter(15 * time.Minute)
	rows, _ := c.p.store.Clocks(id)
	for _, r := range rows {
		if r.FiredAt > 0 && r.Notice != "" && strings.Contains(r.Notice, "@zed-alice-builder") {
			t.Fatalf("a login was looked up inside the decision: %s", r.Notice)
		}
	}
}

func personStep(c *clkEnv, who string) {
	c.sharedWith("who:     alice-builder\n  say:     Roll staging", "who:     "+who+"\n  say:     Roll staging")
}

// a post whose answer was lost, or a row that could not be marked, does not tell the people twice
func TestClockAReminderThatWasMadeButNotConfirmedIsNotPostedAgain(t *testing.T) {
	c := newClkEnv(t)
	personStep(c, "carol")
	id := c.running()
	c.srv.errAfter = func(p *model.Post) bool { return strings.Contains(p.Message, "waits for you") }
	c.tickAfter(15 * time.Minute)
	c.srv.errAfter = nil
	c.tickAfter(time.Minute)
	c.tickAfter(time.Minute)
	if n := c.told("carol", "Run "+id+" waits for you at step 0100-pre — Roll staging"); n != 1 {
		t.Fatalf("the post that was made is found again by its row and the person, not posted again: %d", n)
	}
}

func TestClockTheFirstGapOfAChainIsCappedToo(t *testing.T) {
	c := newClkEnv(t)
	c.srv.settings["ReadyWait"] = "2h"
	c.shareTwo("", "", "")
	id := c.running()
	if got := c.due(id, ClockReadyWait) - c.now.Unix(); got != 30*60 {
		t.Fatalf("the first reminder comes after half an hour at most, not after ReadyWait: %d seconds", got)
	}
}

func TestClockTheFirstGapOfAHolderChainIsCappedToo(t *testing.T) {
	c := newClkEnv(t)
	c.srv.settings["ReadyWait"] = "2h"
	c.shareTwo("", "  within:  1h\n", "")
	id := c.running()
	if w := c.mark(id, "bot-alice", map[string]any{"ev": "start", "step": "0100-pre", "sid": "s1"}); w.code != http.StatusOK {
		t.Fatalf("%d %s", w.code, w.body)
	}
	c.tickAfter(time.Hour + time.Minute)
	if got := c.due(id, ClockHolderWait) - c.now.Unix(); got != 30*60 {
		t.Fatalf("the holder is reminded after half an hour at most: %d seconds", got)
	}
}

func TestClockADeclineIsOnePostAndItMentionsThePersonWhoAsked(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.asked()
	c.pressGo(id, "carol", "no")
	n, last := 0, ""
	for _, p := range c.srv.sent {
		if p.RootId == c.run(id).Thread && strings.Contains(p.Message, "declined") {
			n++
			last = p.Message
		}
	}
	if n != 1 || !strings.Contains(last, "@alice ") || !strings.Contains(last, "carol") {
		t.Fatalf("one post: who asked, who declined: %d %q", n, last)
	}
}

func TestClockAStepOfSeveralPeopleIsOnePostPerReminderMentioningThemAll(t *testing.T) {
	c := newClkEnv(t)
	personStep(c, "carol, alice")
	id := c.running()
	c.tickAfter(15 * time.Minute)
	n, last := 0, ""
	for _, p := range c.srv.sent {
		if strings.Contains(p.Message, "waits for you") {
			n++
			last = p.Message
		}
	}
	if n != 1 || !strings.Contains(last, "@carol ") || !strings.Contains(last, "@alice ") {
		t.Fatalf("one post that mentions both: %d %q (%s)", n, last, c.rows(id))
	}
}

func TestClockAPersonWhoIsTheActorIsMentionedByHerAccountInTheReadyPost(t *testing.T) {
	c := newClkEnv(t)
	personStep(c, "carol")
	id := c.running()
	if got := c.threadPosts(id, "Ready now"); got != 1 || c.threadPosts(id, "- step 0100-pre — @carol:") != 1 {
		t.Fatalf("the ready-now post names her account as a mention: %q", c.lastPost(id))
	}
}

// what a decision of the plugin's own says (not a row's, so it cannot be tried again) is said even when the list of bots is not there
func TestClockTheCallOfAnActorAfterAStandIsSaidWithoutAGuessWhenTheListOfBotsIsNotThere(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", window3to5, "")
	c.at("2026-12-20T03:30:00Z")
	id := c.running()
	c.at("2026-12-20T05:00:00Z")
	c.tick() // nobody started it: the window closes, the run stands
	botsOnly(c)
	c.srv.botListErr = true
	called := c.threadPosts(id, "ready now")
	c.pressStand(id, "alice", "yes")
	got := c.lastPost(id)
	if c.threadPosts(id, "ready now") != called+1 || strings.Contains(got, "(no bot)") || strings.ContainsAny(got, "\x01\x02") {
		t.Fatalf("the actor is named as written, with no guess and no mark left in the text: %q", got)
	}
}

func TestClockAPostOfARowIsFoundAgainOnlyForTheSameRecipients(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	run := c.run(c.asked())
	if err := c.p.postTo(run, "@alice hi", 9, "alice"); err != nil {
		t.Fatal(err)
	}
	if !c.p.alreadyPosted(run, 9, "alice") || c.p.alreadyPosted(run, 9, "carol") || c.p.alreadyPosted(run, 8, "alice") {
		t.Fatal("the post of row 9 told alice: nobody else, no other row")
	}
	c.srv.sent[len(c.srv.sent)-1].UserId = "someone-else"
	if c.p.alreadyPosted(run, 9, "alice") {
		t.Fatal("a post of another account with the row's props is not the plugin's post")
	}
}

func TestActorsAMarkNeverHoldsAMarkOfItsOwn(t *testing.T) {
	got := foldActors("evil\x01x\x02y, bob", " or ")
	if strings.Count(got, nameOpen) != 2 || strings.Count(got, nameClose) != 2 {
		t.Fatalf("one pair of marks for each performer, however the name is written: %q", got)
	}
	p := actorsPlugin(nil)
	if shown, failed := p.unfoldActors("", got); failed || strings.ContainsAny(shown, nameOpen+nameClose) {
		t.Fatalf("%q %v", shown, failed)
	}
}

// an overdue step whose waiting chain was not begun has it made at the next reconcile: its first gap is capped like every other
func TestClockAnOverdueStepWithNoChainGetsItsFirstGapCapped(t *testing.T) {
	step := Step{"num": "0100-pre", "who": "bot-x", "what": "do it", "kind": "step", "after": []any{}, "within": "1h"}
	env := &clockEnv{plan: &Plan{}, steps: []Step{step}, digest: "d", people: map[string][]string{},
		set: clockSettings{ReadyWait: 2 * time.Hour}, now: 5000}
	evs := []RunEvent{{Ev: "start", Step: "0100-pre", By: "bot-x", SHA: "d", SFP: Fingerprint(step), TS: 1000},
		{Ev: "overdue", Step: "0100-pre", Value: "1000", SHA: "d"}}
	r := env.recon(Run{ID: "run-x", Authority: AuthorityPlugin, Phase: PhaseRunning}, evs, nil)
	r.reconcile()
	for _, c := range r.clocks {
		if c.Kind == ClockHolderWait {
			if c.DueAt != 5000+30*60 {
				t.Fatalf("the first reminder of the holder is due after half an hour at most: %d", c.DueAt-5000)
			}
			return
		}
	}
	t.Fatalf("no waiting for the holder was made: %+v", r.clocks)
}
