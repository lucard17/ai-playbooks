package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/plugin"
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
	// Decision 103: a bot's login is plain text, never a mention; a person keeps her @login.
	p := actorsPlugin(nil, "l17-devops", "l17-devops-2", "l17-builder", "l17-superdevops")
	for who, want := range map[string]string{
		"devops":            "l17-devops",
		"devops-2":          "l17-devops-2", // the bot of devops-2 is not the bot of devops, though the login ends alike
		"builder, devops-2": "l17-builder l17-devops-2",
		"tool-x":            "tool-x (no bot)",
		"devops, tool-x":    "l17-devops tool-x (no bot)",
		" devops ":          "l17-devops", // stripped once, as aipb does
	} {
		if got := p.shownActors(who, " "); got != want {
			t.Errorf("%q: got %q, want %q", who, got, want)
		}
	}
}

func TestTheLoginOfAnotherRoleIsNotTheBotOfThisOne(t *testing.T) {
	p := actorsPlugin(nil, "l17-alice-builder", "l17-devops-2")
	for who, want := range map[string]string{"builder": "builder (no bot)", "2": "2 (no bot)", "alice-builder": "l17-alice-builder", "devops-2": "l17-devops-2"} {
		if got := p.shownActors(who, " "); got != want {
			t.Errorf("%q: got %q, want %q", who, got, want)
		}
	}
}

func TestAnActiveBotAccountOfExactlyThatNameIsTheActorAndAPersonIsMentionedByHerAccount(t *testing.T) {
	p := actorsPlugin(map[string]string{"bot-x": "l17-devops", "u1": "alice"}, "l17-devops")
	if got := p.shownActors("alice, l17-devops", " or "); got != "@alice or l17-devops" {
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
	if got := p.shownActors("late", " "); got != "l17-late" { // the last of more bots than one page holds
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
	if got := c.lastPost(id); !strings.Contains(got, "- step 0100-pre — alice-builder: Roll staging") || strings.Contains(got, "@alice-builder") {
		t.Fatalf("the actor is not named plainly in the ready post: %q", got)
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
	if got := c.lastPost(id); !strings.Contains(got, "- step 0100-pre — zed-alice-builder: Roll staging") || strings.Contains(got, "@zed-alice-builder") {
		t.Fatalf("the bot of the role is not named plainly in the ready post: %q", got)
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
	if c.threadPosts(id, "ready now") != called+1 || !strings.Contains(c.lastPost(id), "step 0100-pre — zed-alice-builder") || strings.Contains(c.lastPost(id), "@zed-alice-builder") {
		t.Fatalf("the clock's call names the bot with an at-sign: %q", c.lastPost(id))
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
	if !strings.Contains(c.lastPost(id), "zed-alice-builder — @carol asks") || strings.Contains(c.lastPost(id), "@zed-alice-builder") {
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
	p.API.(fakeAPI).srv.botListErr = true
	if got := p.shownActors("alice, devops, **x**", " "); got != "@alice devops \\*\\*x\\*\\*" {
		t.Fatalf("%q", got)
	}
}

// The authority of a mark and the display of an actor share one resolution (`actorBook.accounts`, Decision 39): a step that names a
// ROLE (`devops`) is marked by the bot of that role, and by no other bot.
func roleStep(who string) Step { return Step{"num": "1", "who": who, "kind": "step"} }

func TestTheBotOfARoleIsThePerformerOfAStepNamingTheRole(t *testing.T) {
	p := actorsPlugin(nil, "l17-devops", "l17-builder")
	botOwners["id-l17-devops"], botOwners["id-l17-builder"] = "alice", "alice"
	defer delete(botOwners, "id-l17-devops")
	defer delete(botOwners, "id-l17-builder")
	info, why := p.actorOf("id-l17-devops", "alice", roleStep("devops"), "start")
	if why != nil || info.by != "devops" {
		t.Fatalf("the bot of the role does not mark its step: %+v %v", info, why)
	}
	if _, why := p.actorOf("id-l17-builder", "alice", roleStep("devops"), "start"); why == nil || why.reason != "not-actor" {
		t.Fatalf("the bot of another role marked the step: %v", why)
	}
}

func TestTheOwnerOfTheBotOfARoleMarksItsStep(t *testing.T) {
	p := actorsPlugin(map[string]string{"alice": "alice"}, "l17-devops")
	info, why := p.actorOf("alice", "alice", roleStep("devops"), "start")
	if why != nil || info.by != "devops" {
		t.Fatalf("the person-owner rule is lost: %+v %v", info, why)
	}
	if _, why := p.actorOf("bob", "alice", roleStep("devops"), "start"); why == nil {
		t.Fatal("a person who does not own the bot marked its step")
	}
}

func TestTwoBotsOfARoleMarkNothing(t *testing.T) {
	p := actorsPlugin(nil, "l17-devops", "sam-devops")
	for _, uid := range []string{"id-l17-devops", "id-sam-devops"} {
		if _, why := p.actorOf(uid, "alice", roleStep("devops"), "start"); why == nil {
			t.Fatalf("%s marked a step that two bots could be the actor of", uid)
		}
	}
}

func TestADeactivatedBotOfARoleMarksNothing(t *testing.T) {
	p := actorsPlugin(nil)
	p.API.(fakeAPI).srv.deadBots = []string{"l17-devops"}
	if _, why := p.actorOf("id-l17-devops", "alice", roleStep("devops"), "start"); why == nil {
		t.Fatal("a deactivated bot marked the step of its role")
	}
}

func TestTheBotOfARoleWithADashInThePrefixIsNotTheBotOfTheShortName(t *testing.T) {
	p := actorsPlugin(nil, "l17-alice-builder")
	if _, why := p.actorOf("id-l17-alice-builder", "alice", roleStep("builder"), "start"); why == nil {
		t.Fatal("the bot of the role alice-builder marked a step of builder")
	}
}

func TestAnAccountOfExactlyThatNameBeatsTheBotOfTheRole(t *testing.T) {
	p := actorsPlugin(map[string]string{"bot-x": "devops"}, "l17-devops")
	perfs, why := p.performersOf(p.actorBook(), "devops")
	if why != nil || len(perfs) != 1 || perfs[0].id != "bot-x" {
		t.Fatalf("%+v %v", perfs, why)
	}
}

func TestDisplayAndAuthorityResolveAlike(t *testing.T) {
	p := actorsPlugin(nil, "l17-devops", "l17-builder", "sam-builder", "l17-alice-tool")
	for who, shown := range map[string]string{"devops": "l17-devops", "builder": "builder (no bot)", "tool": "tool (no bot)"} {
		perfs, why := p.performersOf(p.actorBook(), who)
		if why != nil || len(perfs) != 1 {
			t.Fatalf("%q: %+v %v", who, perfs, why)
		}
		got := p.shownActors(who, " ")
		if got != shown {
			t.Errorf("%q shown %q, want %q", who, got, shown)
		}
		if strings.Contains(got, "@") {
			t.Errorf("%q: the display mentions a bot: %q", who, got)
		}
		if perfs[0].id == "" && !strings.HasSuffix(got, " (no bot)") {
			t.Errorf("%q: a name with no account is not marked (no bot): %q", who, got)
		}
	}
}

// noAPI makes any call to the server a failure of the test: what a post inside the run's lock must not do.
type noAPI struct{ plugin.API }

func TestTheNamesOfAClockEnvAreResolvedBeforeTheRunsLock(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", window3to5, "")
	c.at("2026-12-20T03:30:00Z")
	id := c.running()
	env, err := c.p.clockEnvOf(c.run(id))
	if err != nil {
		t.Fatal(err)
	}
	api := c.p.API
	c.p.API = noAPI{}
	defer func() { c.p.API = api }()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("the server was asked for an actor after the env was loaded: %v", r)
		}
	}()
	for _, s := range env.steps {
		if got := env.actors(asString(s["who"]), " "); got == "" {
			t.Fatalf("no name for step %s", StepNum(s))
		}
	}
}

func TestTheStillWaitsNoticeNamesTheActorOnce(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.running()
	c.tickAfter(15 * time.Minute)
	got := c.lastPost(id)
	if !strings.Contains(got, "still waits for alice-builder") || strings.Count(got, "alice-builder") != 1 || strings.Contains(got, "@alice-builder") {
		t.Fatalf("the actor must be named once, plainly: %q", got)
	}
}

// The vectors of tests/vectors/actors.json are run by the Python tests too (tests/test_plan_actor_names.py): the same names, bots
// and people give the same text on both sides.
func TestTheActorVectors(t *testing.T) {
	raw, err := os.ReadFile("../../tests/vectors/actors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vs []struct {
		Name    string   `json:"name"`
		Bots    []string `json:"bots"`
		Persons []string `json:"persons"`
		Who     string   `json:"who"`
		Sep     string   `json:"sep"`
		Shown   string   `json:"shown"`
	}
	if err := json.Unmarshal(raw, &vs); err != nil || len(vs) < 15 {
		t.Fatalf("vectors: %v (%d)", err, len(vs))
	}
	for _, v := range vs {
		users := map[string]string{}
		for _, b := range v.Bots {
			users["bot-"+b] = b // the account of the bot; its id starts with "bot-", so the fake server says it is a bot
		}
		for _, l := range v.Persons {
			users["u-"+l] = l
		}
		p := actorsPlugin(users, v.Bots...)
		if got := p.shownActors(v.Who, v.Sep); got != v.Shown {
			t.Errorf("%s: %q shown as %q, want %q", v.Name, v.Who, got, v.Shown)
		}
	}
}

func TestTheReadyPostsTellTheCommandThatStartsAStep(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", window3to5, "")
	c.at("2026-12-20T03:30:00Z")
	id := c.running()
	want := "`aipb playbook start " + id + " <step>`"
	if !strings.Contains(c.lastPost(id), want) {
		t.Fatalf("the post that starts the run does not give the command: %q", c.lastPost(id))
	}
	c.at("2026-12-20T05:00:00Z")
	c.tick()
	c.pressStand(id, "alice", "yes")
	if !strings.Contains(c.lastPost(id), want) {
		t.Fatalf("the ready post does not give the command: %q", c.lastPost(id))
	}
}

// A playbook of git has no person owner (its owner is the plugin's own bot): no role is resolved to a bot for an authority check,
// else a bot of anyone named `<prefix>-<role>` would take the step of every git playbook.
func TestAGitPlaybookRoleIsNoBotsNameForAMark(t *testing.T) {
	p := actorsPlugin(nil, "sam-devops")
	bot, _ := p.botUserID()
	if _, why := p.actorOf("id-sam-devops", bot, roleStep("devops"), "start"); why == nil {
		t.Fatal("a bot of anyone marked the step of a role of a git playbook")
	}
	if got := p.shownActorsOf(bot, "devops", " "); got != "sam-devops" {
		t.Fatalf("the display of a git playbook lost the bot of the role: %q", got)
	}
}

// Decision 103: every place a login becomes text names a bot by its plain login (never a mention) and keeps a person's mention.
func TestABotIsNamedPlainlyWhereverALoginBecomesText(t *testing.T) {
	p := actorsPlugin(map[string]string{"bot-x": "alice-ops", "u1": "carol"}, "alice-builder")
	book := p.actorBook()
	if got := book.loginMention("alice-ops"); got != "alice-ops" {
		t.Errorf("a bot login is a mention: %q", got)
	}
	if got := book.loginMention("carol"); got != "@carol" {
		t.Errorf("a person is not mentioned: %q", got)
	}
	if got := book.loginMention("nobody"); got != "@nobody" {
		t.Errorf("an unknown login is no account and still harmless text: %q", got)
	}
	why, _ := goSpecLang("en", Run{ID: "run-0123456789ab", Playbook: "roll", Trigger: "autorun"}, "roll", book.loginMention("alice-ops"), "", "line", "")["why"].(string)
	if !strings.HasPrefix(why, "alice-ops asks for run run-0123456789ab") || strings.Contains(why, "@alice-ops") {
		t.Errorf("the go card mentions the bot that asked: %q", why)
	}
	why, _ = goSpecLang("en", Run{ID: "run-0123456789ab", Playbook: "roll", Trigger: "button"}, "roll", book.loginMention("carol"), "", "line", "")["why"].(string)
	if !strings.HasPrefix(why, "@carol asks for run run-0123456789ab") {
		t.Errorf("the go card lost the person's mention: %q", why)
	}
}

// A role asks for a run: the request line, the go card and the go reminder name the bot plainly; the people keep their mentions.
func TestARunRequestedByARoleMentionsNoBotInTheRequestPostOrTheGoCard(t *testing.T) {
	c := newClkEnv(t)
	concept := strings.Replace(fmt.Sprintf(rollConcept, "", ""), "by:     alice-builder", "by:     alice-ops", 1)
	c.shareConceptText(concept, "HOST=host-a\nTAG=v1\n")
	if w := c.giveStanding("alice"); w.Code != http.StatusCreated {
		t.Fatalf("standing: %d %s", w.Code, w.Body.String())
	}
	id := c.requested("bot-alice2", okValues)
	seen := false
	for _, p := range c.srv.sent {
		if strings.Contains(p.Message, "asked for by alice-ops") {
			seen = true
		}
		if strings.Contains(p.Message, "@alice-ops") || strings.Contains(p.Message, "@alice-builder") {
			t.Fatalf("a post of the request mentions a bot: %q", p.Message)
		}
	}
	if !seen {
		t.Fatal("the request line does not name the asking role plainly")
	}
	card := c.srv.posts[c.run(id).GoCard]
	if card == nil || !strings.Contains(card.Message, "alice-ops asks for run") || strings.Contains(card.Message, "@alice-ops") {
		t.Fatalf("the go card text names the requester with an at-sign: %v", card)
	}
	c.tickAfter(2 * time.Hour) // the first reminder of the go card
	got := c.lastPost(id)
	if !strings.Contains(got, "@alice") || !strings.Contains(got, "@carol") || strings.Contains(got, "@alice-ops") {
		t.Fatalf("the go reminder must mention the people only: %q", got)
	}
}
