package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// D82: a standing agreement or a grant that is given or withdrawn is told to the roles it is for, by the bot's mention, in the post
// of the thread; the give post says how to withdraw it, and no withdraw card is ordered until someone asks for it.

// lastSaid is the last post the plugin made.
func (e *trigEnv) lastSaid() string {
	e.t.Helper()
	if len(e.srv.sent) == 0 {
		e.t.Fatal("the plugin said nothing")
	}
	return e.srv.sent[len(e.srv.sent)-1].Message
}

// givenStanding gives the standing agreement of `roll` (by: `by`) by a card press of alice and returns the give post.
func (e *trigEnv) givenStanding(by string) string {
	e.t.Helper()
	e.by = by
	e.shareConcept("", "")
	w := e.orderStandingCard("on")
	if w.Code != http.StatusCreated {
		e.t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	e.pressStandingCard(decode(e.t, w)["card"].(string), "alice")
	if st, _ := e.p.store.Standings("roll"); len(st) != 1 || st[0].WithdrawnAt != 0 {
		e.t.Fatalf("the agreement is not given: %+v", st)
	}
	return e.lastSaid()
}

func TestStandingGivePostMentionsEveryRoleOfByOnceAndSaysWhatTheyMayDo(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.siteURL = "https://chat.example.test"
	e.srv.bots = []string{"l17-zed-ops"}
	post := e.givenStanding("zed-ops, alice-builder, alice-builder")
	for _, want := range []string{"@l17-zed-ops", "@alice-builder", "may ask for runs of roll now", "given by @alice"} {
		if !strings.Contains(post, want) {
			t.Fatalf("the give post lacks %q: %q", want, post)
		}
	}
	if strings.Count(post, "@alice-builder") != 1 || strings.Count(post, "@l17-zed-ops") != 1 {
		t.Fatalf("a role is mentioned twice: %q", post)
	}
	for _, bad := range []string{"@channel", "@all", "@here"} {
		if strings.Contains(post, bad) {
			t.Fatalf("the post calls everyone (%s): %q", bad, post)
		}
	}
}

func TestStandingGivePostNamesARoleWithNoBotPlainly(t *testing.T) {
	e := newTrigEnv(t)
	post := e.givenStanding("ghost-role, alice-builder")
	if !strings.Contains(post, "ghost-role") || strings.Contains(post, "@ghost-role") || strings.Contains(post, "(no bot)") || !strings.Contains(post, "@alice-builder") {
		t.Fatalf("a role with no bot is named without an at-sign: %q", post)
	}
}

func TestStandingGivePostSaysHowToWithdrawAndOrdersNoWithdrawCard(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.siteURL = "https://chat.example.test"
	post := e.givenStanding("")
	if len(e.cards.order) != 1 {
		t.Fatalf("giving the agreement orders no withdraw card: %v", e.cards.order)
	}
	for _, want := range []string{"To withdraw it", "`aipb playbook autorun-ask roll off`", "https://chat.example.test/plug/ai-playbooks/permission/"} {
		if !strings.Contains(post, want) {
			t.Fatalf("the give post lacks %q: %q", want, post)
		}
	}
	if cards, _ := e.p.store.StandingCards("roll"); len(cards) != 0 {
		t.Fatalf("no card row is left: %+v", cards)
	}
	if st, _ := e.p.store.Standings("roll"); st[0].WithdrawCard != "" {
		t.Fatalf("no withdraw card is kept: %+v", st[0])
	}
	// asked for, the withdraw card is ordered and withdraws; the post then mentions the roles
	w := e.orderStandingCard("off")
	if w.Code != http.StatusCreated {
		t.Fatalf("the withdraw card on request: %d %s", w.Code, w.Body.String())
	}
	e.answerStandingCard(decode(t, w)["card"].(string), "carol", 2)
	post = e.lastSaid()
	if !strings.Contains(post, "@alice-builder") || !strings.Contains(post, "may no longer ask for runs of roll") || !strings.Contains(post, "withdrawn by @carol") {
		t.Fatalf("the withdraw post: %q", post)
	}
}

func TestStandingWithdrawnByAnEditMentionsTheRolesInTheThreadOfTheCard(t *testing.T) {
	e := newTrigEnv(t)
	e.givenStanding("")
	st, _ := e.p.store.Standings("roll")
	e.srv.posts[st[0].Card].ChannelId = starterChannel // the fake edge draws its cards with no channel
	e.shareConcept("tags: changed", "")
	if st, _ = e.p.store.Standings("roll"); st[0].WithdrawnAt == 0 {
		t.Fatalf("the edit did not withdraw the agreement: %+v", st)
	}
	post := e.lastSaid()
	if !strings.Contains(post, "@alice-builder may no longer ask for runs of roll") || !strings.Contains(post, "was withdrawn") {
		t.Fatalf("the edit withdrawal is not told to the role: %q", post)
	}
}

func TestStandingNotesSpeakRussianToo(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Lang"] = "ru"
	post := e.givenStanding("")
	if !strings.Contains(post, "@alice-builder") || !strings.Contains(post, "теперь может") || !strings.Contains(post, "autorun-ask roll off") {
		t.Fatalf("the Russian give post: %q", post)
	}
	e.answerStandingCard(decode(t, e.orderStandingCard("off"))["card"].(string), "carol", 2)
	if post = e.lastSaid(); !strings.Contains(post, "@alice-builder") || !strings.Contains(post, "больше не может") {
		t.Fatalf("the Russian withdraw post: %q", post)
	}
}

func TestARoleNamedLikeEveryoneIsNeverMentionedAsEveryone(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.users["u-all"], e.srv.users["u-channel"] = "all", "channel"
	got := e.p.roleMentions("", []string{"all", "channel", "here", "@all"})
	if strings.Contains(got, "@all") || strings.Contains(got, "@channel") || strings.Contains(got, "@here") {
		t.Fatalf("a role called like a broadcast was mentioned: %q", got)
	}
	if !strings.Contains(got, "all") || !strings.Contains(got, "channel") {
		t.Fatalf("the names are kept in plain words: %q", got)
	}
}

// givenGrantByCard gives the grant tag:incident to alice-builder for 12h on a press of alice and returns the give post and the grant id.
func (e *trigEnv) givenGrantByCard(role string) (string, int64) {
	e.t.Helper()
	e.srv.settings["Confirmers"] = "alice,carol"
	e.srv.siteURL = "https://chat.example.test"
	base := time.Unix(1800000000, 0).UTC()
	e.p.clock = func() time.Time { return base }
	e.t.Cleanup(func() { e.p.clock = nil })
	e.shareGrantConcept("roll", "tags: incident")
	e.giveGrant("bot-alice", role, "tag", "incident")
	gs, _ := e.p.store.Grants(role)
	if len(gs) != 1 || gs[0].WithdrawnAt != 0 {
		e.t.Fatalf("the grant is not given: %+v", gs)
	}
	return e.lastSaid(), gs[0].ID
}

func TestGrantGivePostMentionsTheRoleSaysHowToWithdrawAndOrdersNoWithdrawCard(t *testing.T) {
	e := newTrigEnv(t)
	post, id := e.givenGrantByCard("alice-builder")
	for _, want := range []string{"@alice-builder may ask for runs of playbooks tag:incident now", "given by @alice", "To withdraw it", "`aipb playbook grant-ask --off ", "https://chat.example.test/plug/ai-playbooks/grant/"} {
		if !strings.Contains(post, want) {
			t.Fatalf("the grant give post lacks %q: %q", want, post)
		}
	}
	if strings.Count(post, "@alice-builder") != 1 {
		t.Fatalf("the role is mentioned twice: %q", post)
	}
	if len(e.cards.order) != 1 {
		t.Fatalf("giving the grant orders no withdraw card: %v", e.cards.order)
	}
	if cards, _ := e.p.store.GrantCards("alice-builder", "tag", "incident"); len(cards) != 0 {
		t.Fatalf("no card row is left: %+v", cards)
	}
	// asked for by the role's own bot, the withdraw card is ordered and withdraws
	w := e.do("POST", "/api/v1/grants/card", "bot-alice", map[string]any{"state": "off", "grant": id, "thread": starterThread})
	if w.Code != http.StatusCreated {
		t.Fatalf("the withdraw card on request: %d %s", w.Code, w.Body.String())
	}
	e.answerGrantCard(decode(t, w)["card"].(string), "carol", 2)
	post = e.lastSaid()
	if !strings.Contains(post, "@alice-builder may no longer ask for runs of playbooks tag:incident") || !strings.Contains(post, "withdrawn by @carol") {
		t.Fatalf("the grant withdraw post: %q", post)
	}
}

func TestGrantWithdrawnByAnEditMentionsTheRole(t *testing.T) {
	e := newTrigEnv(t)
	e.givenGrantByCard("alice-builder")
	gs, _ := e.p.store.Grants("")
	e.srv.posts[gs[0].Card].ChannelId = starterChannel
	e.shareGrantRaw("roll", fmt.Sprintf(rollConcept, "tags: incident", "")+"\nA note.\n", "HOST=host-a\nTAG=v1\n")
	post := e.lastSaid()
	if !strings.Contains(post, "@alice-builder may no longer ask for runs of playbooks tag:incident") || !strings.Contains(post, "playbook roll was edited") {
		t.Fatalf("the edit withdrawal of the grant: %q", post)
	}
}

func TestGrantNotesSpeakRussianToo(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Lang"] = "ru"
	post, _ := e.givenGrantByCard("alice-builder")
	if !strings.Contains(post, "@alice-builder") || !strings.Contains(post, "теперь может") || !strings.Contains(post, "grant-ask --off") {
		t.Fatalf("the Russian grant give post: %q", post)
	}
}

// askGrantWithdrawCard orders the withdraw card of a grant of alice-builder, as the role's bot does (`grant-ask --off`), and returns its id.
func (e *trigEnv) askGrantWithdrawCard(id int64) string {
	e.t.Helper()
	w := e.do("POST", "/api/v1/grants/card", "bot-alice", map[string]any{"state": "off", "grant": id, "thread": starterThread})
	if w.Code != http.StatusCreated {
		e.t.Fatalf("the withdraw card of grant #%d: %d %s", id, w.Code, w.Body.String())
	}
	return decode(e.t, w)["card"].(string)
}

// askStandingWithdrawCard orders the withdraw card of the standing agreement of roll (`autorun-ask roll off`) and returns its id.
func (e *trigEnv) askStandingWithdrawCard() string {
	e.t.Helper()
	w := e.orderStandingCard("off")
	if w.Code != http.StatusCreated {
		e.t.Fatalf("the withdraw card of roll: %d %s", w.Code, w.Body.String())
	}
	return decode(e.t, w)["card"].(string)
}
