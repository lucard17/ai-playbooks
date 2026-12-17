package main

import (
	"net/http"
	"strings"
	"testing"
)

// actorsPlugin is a server with person accounts and bots; an account whose id starts with "bot-" is a bot account too.
func actorsPlugin(users map[string]string, bots ...string) *Plugin {
	p := newPlugin("postgres")
	srv := p.API.(fakeAPI).srv
	for id, l := range users {
		srv.users[id] = l
		if strings.HasPrefix(id, "bot-") {
			botOwners[id] = "alice"
		}
	}
	srv.bots = bots
	return p
}

func TestActorsAreShownByTheLoginOfTheirBot(t *testing.T) {
	p := actorsPlugin(nil, "l17-devops", "l17-devops-2", "l17-builder", "l17-superdevops")
	for who, want := range map[string]string{
		"devops":            "@l17-devops",
		"devops-2":          "@l17-devops-2", // the bot of devops-2 is not the bot of devops, though the login ends alike
		"builder, devops-2": "@l17-builder @l17-devops-2",
		"tool-x":            "tool-x (no bot)",
		"devops, tool-x":    "@l17-devops tool-x (no bot)",
		" devops ":          "@l17-devops", // stripped once, as aipb does
	} {
		if got := p.shownActors(who, " "); got != want {
			t.Errorf("%q: got %q, want %q", who, got, want)
		}
	}
}

func TestTheLoginOfAnotherRoleIsNotTheBotOfThisOne(t *testing.T) {
	p := actorsPlugin(nil, "l17-alice-builder", "l17-devops-2")
	for who, want := range map[string]string{"builder": "builder (no bot)", "2": "2 (no bot)", "alice-builder": "@l17-alice-builder", "devops-2": "@l17-devops-2"} {
		if got := p.shownActors(who, " "); got != want {
			t.Errorf("%q: got %q, want %q", who, got, want)
		}
	}
}

func TestAnActiveBotAccountOfExactlyThatNameIsTheActorAndAPersonIsMentionedByHerAccount(t *testing.T) {
	p := actorsPlugin(map[string]string{"bot-x": "l17-devops", "u1": "alice"}, "l17-devops")
	if got := p.shownActors("alice, l17-devops", " or "); got != "@alice or @l17-devops" {
		t.Fatalf("%q", got)
	}
}

func TestTheNameIsMatchedCaseSensitively(t *testing.T) {
	p := actorsPlugin(map[string]string{"bot-x": "l17-devops"}, "l17-devops")
	if got := p.shownActors("L17-Devops, Devops", " "); got != "L17-Devops (no bot) Devops (no bot)" {
		t.Fatalf("%q", got)
	}
}

func TestADeactivatedAccountOfExactlyThatNameIsNoActor(t *testing.T) {
	p := actorsPlugin(map[string]string{"bot-gone": "l17-gone", "u9": "bob"})
	p.API.(fakeAPI).srv.deactivated = map[string]bool{"l17-gone": true, "bob": true}
	if got := p.shownActors("l17-gone, bob", " "); got != "l17-gone (no bot) bob (no bot)" {
		t.Fatalf("%q", got)
	}
}

func TestTwoBotsOfTheSameRoleAreNoActor(t *testing.T) {
	p := actorsPlugin(nil, "l17-devops", "sam-devops")
	if got := p.shownActors("devops", " "); got != "devops (no bot)" {
		t.Fatalf("an ambiguous name must not pick a bot: %q", got)
	}
}

func TestAHostileNameMentionsNoOneElse(t *testing.T) {
	p := actorsPlugin(map[string]string{"u1": "mallory"}, "l17-devops")
	for _, who := range []string{"x @mallory", "@mallory", "devops @mallory", "evil, @mallory", "devops\n@mallory", "-devops", "17-devops"} {
		got := p.shownActors(who, " ")
		if strings.Contains(strings.ReplaceAll(got, "@\u200b", ""), "@mallory") {
			t.Errorf("%q mentions mallory: %q", who, got)
		}
		if strings.Contains(got, "@mallory") {
			t.Errorf("%q: a live mention of mallory in %q", who, got)
		}
	}
}

func TestMarkdownInANameWithNoBotIsMadeHarmless(t *testing.T) {
	p := actorsPlugin(nil)
	if got := p.shownActors("[x](https://evil), **b**", " "); strings.ContainsAny(strings.ReplaceAll(strings.ReplaceAll(got, "\\[", ""), "\\*", ""), "[*") || !strings.Contains(got, "\\[x\\]") {
		t.Fatalf("%q", got)
	}
}

func TestTheServerIsAskedOncePerBook(t *testing.T) {
	p := actorsPlugin(nil, "l17-devops")
	b := p.actorBook()
	b.shown("devops, devops, tool", " ")
	b.shown("devops", " ")
	if !b.listed || len(b.bots) != 1 {
		t.Fatalf("%+v", b)
	}
}

func TestTheBotListIsReadPageByPage(t *testing.T) {
	var bots []string
	for i := 0; i < botPerPage+5; i++ {
		bots = append(bots, "l17-r"+strings.Repeat("x", i%7)+string(rune('a'+i%26))+strings.Repeat("y", i/26))
	}
	bots = append(bots, "l17-late")
	p := actorsPlugin(nil, bots...)
	if got := p.shownActors("late", " "); got != "@l17-late" { // the last of more bots than one page holds
		t.Fatalf("a bot on the second page is lost: %q", got)
	}
}

func TestAClockEnvWithoutAPluginShowsTheNamesAsWritten(t *testing.T) {
	e := &clockEnv{}
	if got := e.actors("a, b", " or "); got != "@a or @b" {
		t.Fatalf("%q", got)
	}
}

func TestPingNamesTheBotsOfTheStep(t *testing.T) {
	if got := pingMessage("@l17-builder tool (no bot)", "carol", "1", "Roll", "run-0123456789ab"); !strings.HasPrefix(got, "@l17-builder tool (no bot) — @carol asks") {
		t.Fatalf("%q", got)
	}
}

func TestTheReadyPostOfARunNamesTheAccountOfTheActor(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", window3to5, "")
	c.at("2026-12-20T03:30:00Z")
	id := c.running()
	if got := c.lastPost(id); !strings.Contains(got, "- step 0100-pre — @alice-builder: Roll staging") {
		t.Fatalf("the actor is not named in the ready post: %q", got)
	}
}

// a role that has no account of its own name but a bot "<prefix>-<role>": the post names the bot (the account of the step's actor is
// found by its role, as the chat shows it)
func TestTheReadyPostOfARunNamesTheBotOfARole(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", window3to5, "")
	c.at("2026-12-20T03:30:00Z")
	srv := c.p.API.(fakeAPI).srv
	for id, l := range srv.users {
		if l == "alice-builder" {
			delete(srv.users, id)
		}
	}
	srv.bots = []string{"zed-alice-builder"}
	id := c.running()
	if got := c.lastPost(id); !strings.Contains(got, "- step 0100-pre — @zed-alice-builder: Roll staging") {
		t.Fatalf("the bot of the role is not named in the ready post: %q", got)
	}
}

func TestARetiredBotIsNoActor(t *testing.T) {
	p := actorsPlugin(nil)
	p.API.(fakeAPI).srv.deadBots = []string{"l17-old"}
	if got := p.shownActors("old", " "); got != "old (no bot)" {
		t.Fatalf("%q", got)
	}
}

// bots only: no account of the name the plan uses
func botsOnly(c *clkEnv) {
	srv := c.p.API.(fakeAPI).srv
	for id, l := range srv.users {
		if l == "alice-builder" {
			delete(srv.users, id)
		}
	}
	srv.bots = []string{"zed-alice-builder"}
}

func TestTheClockNoticeNamesTheBotOfARole(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", window3to5, "")
	c.at("2026-12-20T03:30:00Z")
	id := c.running()
	c.at("2026-12-20T05:00:00Z")
	c.tick() // nobody started it: the window closes, the run stands
	botsOnly(c)
	called := c.threadPosts(id, "ready now")
	c.pressStand(id, "alice", "yes")
	if c.threadPosts(id, "ready now") != called+1 || !strings.Contains(c.lastPost(id), "step 0100-pre — @zed-alice-builder") {
		t.Fatalf("the clock's call does not name the bot: %q", c.lastPost(id))
	}
}

func TestAPingNamesTheBotOfARole(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.running()
	botsOnly(c)
	if w := c.ping(id, "carol", ""); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(c.lastPost(id), "@zed-alice-builder — @carol asks") {
		t.Fatalf("%q", c.lastPost(id))
	}
}

func TestAnAccountTheServerReturnsForAnotherNameIsNoActor(t *testing.T) {
	p := actorsPlugin(map[string]string{"bot-x": "l17-devops"}, "l17-devops")
	p.API.(fakeAPI).srv.fuzzy = true
	if got := p.shownActors("L17-DEVOPS", " "); got != "L17-DEVOPS (no bot)" {
		t.Fatalf("%q", got)
	}
}

// the list of bots is not there: a person is still mentioned by her account, a name that is no account is shown as written, no guess either way
func TestActorsWhenTheListOfBotsIsNotThereAPersonIsMentionedAndTheRestIsNotGuessed(t *testing.T) {
	p := actorsPlugin(map[string]string{"u1": "alice"}, "l17-devops")
	p.API.(fakeAPI).srv.botsFail = true
	if got := p.shownActors("alice, devops, **x**", " "); got != "@alice devops \\*\\*x\\*\\*" {
		t.Fatalf("%q", got)
	}
}
