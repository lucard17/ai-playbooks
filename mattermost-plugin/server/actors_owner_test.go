package main

import (
	"net/http"
	"strings"
	"testing"
)

// The role of a name is resolved among the bots of the OWNER of the playbook only (design.md, Decision 39; the owner rule is
// `mayPublish`): a bot of the same role that another owner holds neither widens the authority of a mark nor blocks it.

// ownedBots puts bots on the fake server: login -> the person who owns the bot. The account of a bot is `id-<login>`.
func ownedBots(t *testing.T, p *Plugin, bots map[string]string) {
	t.Helper()
	srv := p.API.(fakeAPI).srv
	for login, owner := range bots {
		id := "id-" + login
		srv.users[id] = login
		botOwners[id] = owner
		srv.bots = append(srv.bots, login)
		t.Cleanup(func() { delete(botOwners, id) })
	}
}

func marksAs(p *Plugin, uid, who string) *markRefusal {
	_, why := p.actorOf(uid, "alice", roleStep(who), "start")
	return why
}

func TestABotOfTheRoleThatAnotherOwnerHoldsIsNoPerformer(t *testing.T) {
	p := actorsPlugin(map[string]string{"alice": "alice", "sam": "sam"})
	ownedBots(t, p, map[string]string{"sam-devops": "sam"})
	if why := marksAs(p, "id-sam-devops", "devops"); why == nil || why.reason != "not-actor" {
		t.Fatalf("the bot of sam marked the step of alice's playbook: %v", why)
	}
	if why := marksAs(p, "sam", "devops"); why == nil { // sam, as the owner of that bot, is no one in alice's playbook
		t.Fatal("the owner of a foreign bot marked the step of alice's playbook")
	}
	if perfs, _ := p.performersOf(p.actorBookOf("alice"), "devops"); len(perfs) != 1 || perfs[0].id != "" {
		t.Fatalf("the foreign bot is a performer: %+v", perfs)
	}
}

func TestTheOwnersBotMarksAndAForeignBotOfTheSameRoleNeitherWidensNorBlocks(t *testing.T) {
	p := actorsPlugin(map[string]string{"alice": "alice", "sam": "sam"})
	ownedBots(t, p, map[string]string{"alice-devops": "alice", "sam-devops": "sam"})
	if why := marksAs(p, "id-alice-devops", "devops"); why != nil {
		t.Fatalf("the bot of the owner is blocked by a bot of another owner: %v", why)
	}
	if why := marksAs(p, "id-sam-devops", "devops"); why == nil {
		t.Fatal("the bot of another owner marked")
	}
	if why := marksAs(p, "alice", "devops"); why != nil { // the person-owner rule is the owner's
		t.Fatalf("the owner lost her bot's step: %v", why)
	}
}

func TestABotOfAnotherOwnerCreatedAfterTheAgreementTakesNothing(t *testing.T) {
	p := actorsPlugin(map[string]string{"alice": "alice", "sam": "sam"})
	if why := marksAs(p, "id-evil-devops", "devops"); why == nil { // not yet there
		t.Fatal("an account that does not exist marked")
	}
	ownedBots(t, p, map[string]string{"evil-devops": "sam"}) // created later, while alice has no devops bot
	if why := marksAs(p, "id-evil-devops", "devops"); why == nil {
		t.Fatal("a bot created after the agreement became the performer of a role")
	}
}

func TestTwoBotsOfTheOwnersRoleMarkNothing(t *testing.T) {
	p := actorsPlugin(nil)
	ownedBots(t, p, map[string]string{"alice-devops": "alice", "ci-devops": "alice"})
	for _, uid := range []string{"id-alice-devops", "id-ci-devops"} {
		if why := marksAs(p, uid, "devops"); why == nil {
			t.Fatalf("%s marked a step that two bots of the owner could be the actor of", uid)
		}
	}
}

func TestADeactivatedBotOfTheOwnerDoesNotCountAndDoesNotBlock(t *testing.T) {
	p := actorsPlugin(nil)
	ownedBots(t, p, map[string]string{"alice-devops": "alice"})
	srv := p.API.(fakeAPI).srv
	srv.deadBots = []string{"old-devops"}
	srv.users["id-old-devops"] = "old-devops"
	botOwners["id-old-devops"] = "alice"
	defer delete(botOwners, "id-old-devops")
	if why := marksAs(p, "id-alice-devops", "devops"); why != nil {
		t.Fatalf("a deactivated bot blocks the live one: %v", why)
	}
	if why := marksAs(p, "id-old-devops", "devops"); why == nil {
		t.Fatal("a deactivated bot marked")
	}
}

func TestAPersonRenamedToTheRoleNameDoesNotTakeTheStepOfTheOwnersBot(t *testing.T) {
	p := actorsPlugin(map[string]string{"alice": "alice", "mallory": "devops"})
	ownedBots(t, p, map[string]string{"alice-devops": "alice"})
	if why := marksAs(p, "mallory", "devops"); why == nil {
		t.Fatal("a person named like the role marked the step of the owner's bot")
	}
	if why := marksAs(p, "id-alice-devops", "devops"); why != nil {
		t.Fatalf("the bot of the role lost its step to a person of that name: %v", why)
	}
	if got := p.shownActorsOf("alice", "devops", " "); got != "@alice-devops" {
		t.Fatalf("the display follows the squatter: %q", got)
	}
}

func TestABotNamedLikeTheRoleThatAnotherOwnerHoldsDoesNotCaptureIt(t *testing.T) {
	p := actorsPlugin(nil)
	ownedBots(t, p, map[string]string{"alice-devops": "alice", "devops": "sam"})
	if why := marksAs(p, "id-devops", "devops"); why == nil {
		t.Fatal("a foreign bot named exactly like the role marked the step")
	}
	if why := marksAs(p, "id-alice-devops", "devops"); why != nil {
		t.Fatalf("the owner's bot lost its role to a foreign bot of that exact name: %v", why)
	}
}

func TestAnAccountNamedExactlyLikeTheRoleStaysThePerformerOnlyAsTheOwnersBotOrThePerson(t *testing.T) {
	p := actorsPlugin(nil)
	ownedBots(t, p, map[string]string{"devops": "alice"}) // the owner's own bot of exactly that name
	if why := marksAs(p, "id-devops", "devops"); why != nil {
		t.Fatalf("the owner's bot named exactly so does not mark: %v", why)
	}
	q := actorsPlugin(map[string]string{"alice": "devops"}) // the owner person herself holds that login
	perfs, why := q.performersOf(q.actorBookOf("alice"), "devops")
	if why != nil || len(perfs) != 1 || perfs[0].id != "alice" {
		t.Fatalf("%+v %v", perfs, why)
	}
	r := actorsPlugin(map[string]string{"alice": "devops"}) // and she holds a bot of the role too: her own login still names her
	ownedBots(t, r, map[string]string{"alice-devops": "alice"})
	perfs, why = r.performersOf(r.actorBookOf("alice"), "devops")
	if why != nil || len(perfs) != 1 || perfs[0].id != "alice" {
		t.Fatalf("the owner lost her own login to her bot of the role: %+v %v", perfs, why)
	}
}

func TestADisplayWithoutAnOwnerKeepsWorkingAndWithAnOwnerLooksAmongHisBots(t *testing.T) {
	p := actorsPlugin(nil)
	ownedBots(t, p, map[string]string{"sam-devops": "sam"})
	if got := p.shownActors("devops", " "); got != "@sam-devops" {
		t.Fatalf("no owner: %q", got)
	}
	if got := p.shownActorsOf("alice", "devops", " "); got != "devops (no bot)" {
		t.Fatalf("a foreign bot is shown as the actor of alice's role: %q", got)
	}
	if got := p.shownActorsOf("sam", "devops", " "); got != "@sam-devops" {
		t.Fatalf("%q", got)
	}
}

func TestTheAuthorityStripsOneAtSignLikeTheDisplay(t *testing.T) {
	p := actorsPlugin(map[string]string{"alice": "alice"})
	ownedBots(t, p, map[string]string{"alice-devops": "alice"})
	if why := marksAs(p, "id-alice-devops", "@alice-devops"); why != nil {
		t.Fatalf("a mention is shown as an actor and does not mark: %v", why)
	}
	if why := marksAs(p, "id-alice-devops", "@@alice-devops"); why == nil {
		t.Fatal("two at-signs name an account")
	}
	if got := p.shownActors("@devops", " "); got != "@alice-devops" {
		t.Fatalf("%q", got)
	}
}

func TestTheNamesOfABlockDoNotSwallowAFailedLookup(t *testing.T) {
	p := actorsPlugin(nil)
	ownedBots(t, p, map[string]string{"alice-builder": "alice"})
	p.API.(fakeAPI).srv.failing = map[string]bool{"builder": true}
	if p.actorBookOf("alice").names([]string{"builder"}, "id-alice-builder") {
		t.Fatal("a lookup that failed counted as no account, and the role bot matched")
	}
	logged := false
	for _, l := range p.API.(fakeAPI).srv.logs {
		logged = logged || strings.Contains(l, "builder")
	}
	if !logged {
		t.Fatal("the failed lookup is not logged")
	}
}

func TestOneMarkListsTheBotsOnce(t *testing.T) {
	p := actorsPlugin(map[string]string{"alice": "alice"})
	ownedBots(t, p, map[string]string{"alice-devops": "alice", "alice-builder": "alice"})
	srv := p.API.(fakeAPI).srv
	before := srv.botLists
	if why := marksAs(p, "id-alice-devops", "devops, builder, devops"); why != nil {
		t.Fatal(why)
	}
	if n := srv.botLists - before; n != 1 {
		t.Fatalf("a mark listed the bots %d times", n)
	}
}

func TestTheClockEnvListsTheBotsOnceForAllItsSteps(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.running()
	before := c.srv.botLists
	if _, err := c.p.clockEnvOf(c.run(id)); err != nil {
		t.Fatal(err)
	}
	if n := c.srv.botLists - before; n > 1 {
		t.Fatalf("the clock env listed the bots %d times", n)
	}
}

// ── autorun: the bot of a listed role is the owner's ───────────────────────────────────────────────────────────

func TestAutorunABotOfTheRoleThatAnotherOwnerHoldsNeitherAsksNorBlocks(t *testing.T) {
	e := roleEnv(t, map[string]string{"alice-builder": "alice", "sam-builder": "bob"})
	w := e.request("id-sam-builder", okValues)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "lists in `by:`") {
		t.Fatalf("the bot of another owner is not the role of this playbook: %d %s", w.Code, w.Body.String())
	}
	if w := e.request("id-alice-builder", okValues); w.Code != http.StatusCreated {
		t.Fatalf("the owner's bot is blocked by the foreign one: %d %s", w.Code, w.Body.String())
	}
}

func TestAutorunABotOfAnotherOwnerNamedLikeTheRoleDoesNotAsk(t *testing.T) {
	e := roleEnv(t, map[string]string{"alice-builder": "alice", "builder": "bob"})
	if w := e.request("id-builder", okValues); w.Code != http.StatusForbidden {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestAutorunALookupThatFailedMatchesNoRole(t *testing.T) {
	e := roleEnv(t, map[string]string{"alice-builder": "alice"})
	e.srv.failing = map[string]bool{"builder": true}
	if w := e.request("id-alice-builder", okValues); w.Code != http.StatusForbidden {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

// ── the command that starts a step ─────────────────────────────────────────────────────────────────────────────

func TestTheStartHintIsByTheRunIdForTheRunOfThePluginAndByTheNameForAnAdoptedOne(t *testing.T) {
	for _, c := range []struct{ id, want string }{
		{"run-0123456789ab", "`aipb playbook start run-0123456789ab <step>`"},
		{"0123456789abcdef", "`aipb playbook start retire <step>`"}, // a run the tool began, adopted
		{"run-local-1", "`aipb playbook start retire <step>`"},
		{"run-0123456789abc", "`aipb playbook start retire <step>`"}, // not the shape of the plugin's id
	} {
		if got := startHint(Run{ID: c.id, Playbook: "retire"}); !strings.Contains(got, c.want) {
			t.Errorf("%s: %q", c.id, got)
		}
	}
}

func TestTheReadyPostOfAnAdoptedRunGivesTheNameOfThePlaybook(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.running()
	env, err := c.p.clockEnvOf(c.run(id))
	if err != nil {
		t.Fatal(err)
	}
	adopted := c.run(id)
	adopted.ID = "0123456789abcdef"
	n := env.readyNotice(adopted, []string{"0100-pre"})
	if n == nil || !strings.Contains(n.Msg, "`aipb playbook start "+adopted.Playbook+" <step>`") || strings.Contains(n.Msg, "start 0123456789abcdef") {
		t.Fatalf("%+v", n)
	}
}

// ── what a post names, who the clocks address ──────────────────────────────────────────────────────────────────

func TestNoPostNamesTheBotOfARoleThatAnotherOwnerHolds(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	botsOnly(c)
	botOwners["id-zed-alice-builder"] = "sam" // the only bot of the role belongs to someone else
	t.Cleanup(func() { delete(botOwners, "id-zed-alice-builder") })
	id := c.running()
	if w := c.ping(id, "carol", ""); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	root, n := c.run(id).Thread, 0
	for _, p := range c.srv.sent {
		if p.RootId == root && strings.Contains(p.Message, "alice-builder") {
			n++
			if strings.Contains(p.Message, "@zed-alice-builder") || !strings.Contains(p.Message, "alice-builder (no bot)") {
				t.Errorf("a post names the bot of another owner: %q", p.Message)
			}
		}
	}
	if n < 2 {
		t.Fatalf("only %d posts name the actor", n)
	}
}

func TestAPersonNamedLikeTheRoleIsNotAddressedByTheClocksWhenTheOwnerHasABot(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.running()
	botsOnly(c)
	srv := c.p.API.(fakeAPI).srv
	srv.users["mallory"] = "alice-builder" // a person who took the login of the role
	env, err := c.p.clockEnvOf(c.run(id))
	if err != nil {
		t.Fatal(err)
	}
	if got := env.people["0100-pre"]; len(got) != 0 {
		t.Fatalf("the clocks address a person who only took the name of a bot's role: %v", got)
	}
}

func TestOneBookAsksTheServerOnceForANameAndSaysWhatItCannotRead(t *testing.T) {
	p := actorsPlugin(map[string]string{"carol": "carol", "kim": "kim_x"})
	b := p.actorBookOf("alice")
	b.accounts("carol")
	b.accounts("@carol")
	b.accounts("carol")
	if n := p.API.(fakeAPI).srv.lookups["carol"]; n != 1 {
		t.Fatalf("the account was asked for %d times", n)
	}
	p.API.(fakeAPI).srv.botListErr = true // the bot list is not there: a person is her account, a stranger is no (no bot), no guess
	b = p.actorBookOf("alice")
	if got := b.shown("kim_x, nobody, @kim_x", " "); got != "@kim_x nobody @​kim\\_x" {
		t.Fatalf("%q", got)
	}
}

func TestAutorunABotThatMatchesTheRoleStillNeedsTheOwnersLeave(t *testing.T) {
	e := roleEnv(t, map[string]string{"alice-builder": "alice"})
	bot, err := e.p.botUserID()
	if err != nil {
		t.Fatal(err)
	}
	// a playbook read from git is owned by the plugin's own bot: it has no person whose bots could be told apart, so no role is
	// resolved to a bot for an authority check (a bot of anyone named like the role must not ask for its runs)
	e.p.store.(*MemoryStore).owners[e.name] = bot
	w := e.request("id-alice-builder", okValues)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "no autorun block") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestAutorunAGitPlaybookRefusesTheExactBotOfAnotherPerson(t *testing.T) {
	e := roleEnv(t, map[string]string{"sam-ci": "sam"})
	e.by = "sam-ci" // the login of a bot of someone else, listed in `by:` as it stands
	goodConcept(e, "")
	bot, err := e.p.botUserID()
	if err != nil {
		t.Fatal(err)
	}
	e.p.store.(*MemoryStore).owners[e.name] = bot // read from git: owned by the plugin's own bot, no person's bots are told apart
	w := e.request("id-sam-ci", okValues)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "whose owner may not publish") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}
