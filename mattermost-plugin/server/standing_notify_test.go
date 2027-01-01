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
	e.srv.bots = []string{"ops-deploy"}
	post := e.givenStanding("deploy, alice-builder, alice-builder")
	for _, want := range []string{"ops-deploy", "alice-builder", "may ask for runs of roll now", "given by @alice"} {
		if !strings.Contains(post, want) {
			t.Fatalf("the give post lacks %q: %q", want, post)
		}
	}
	if strings.Contains(post, "@ops-deploy") || strings.Contains(post, "@alice-builder") || strings.Count(post, "alice-builder") != 1 || strings.Count(post, "ops-deploy") != 1 {
		t.Fatalf("a role is named plainly, once: %q", post)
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
	if !strings.Contains(post, "ghost-role") || strings.Contains(post, "@ghost-role") || strings.Contains(post, "(no bot)") || !strings.Contains(post, "alice-builder") || strings.Contains(post, "@alice-builder") {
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
	if st, _ := e.p.store.Standings("roll"); st[0].WithdrawCard != decode(t, w)["card"].(string) {
		t.Fatalf("the agreement keeps the withdraw card asked for by the agent's route: %+v", st[0])
	}
	e.answerStandingCard(decode(t, w)["card"].(string), "carol", 2)
	post = e.lastSaid()
	if !strings.Contains(post, "alice-builder") || strings.Contains(post, "@alice-builder") || !strings.Contains(post, "may no longer ask for runs of roll") || !strings.Contains(post, "withdrawn by @carol") {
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
	if !strings.HasPrefix(post, "alice-builder may no longer ask for runs of roll") || strings.Contains(post, "@alice-builder") || !strings.Contains(post, "was withdrawn") {
		t.Fatalf("the edit withdrawal is not told to the role plainly: %q", post)
	}
}

func TestStandingNotesSpeakRussianToo(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Lang"] = "ru"
	post := e.givenStanding("")
	if !strings.Contains(post, "alice-builder") || strings.Contains(post, "@alice-builder") || !strings.Contains(post, "теперь может") || !strings.Contains(post, "autorun-ask roll off") {
		t.Fatalf("the Russian give post: %q", post)
	}
	e.answerStandingCard(decode(t, e.orderStandingCard("off"))["card"].(string), "carol", 2)
	if post = e.lastSaid(); !strings.Contains(post, "alice-builder") || strings.Contains(post, "@alice-builder") || !strings.Contains(post, "больше не может") {
		t.Fatalf("the Russian withdraw post: %q", post)
	}
}

func TestARoleNamedLikeEveryoneIsNeverMentionedAsEveryone(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.users["u-all"], e.srv.users["u-channel"] = "all", "channel"
	botOwners["u-all"], botOwners["u-channel"] = "alice", "alice" // two bots called like a broadcast
	t.Cleanup(func() { delete(botOwners, "u-all"); delete(botOwners, "u-channel") })
	got := strings.Join(e.p.roleList("", []string{"all", "channel", "here", "@all"}), ", ")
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
	for _, want := range []string{"alice-builder may ask for runs of playbooks tag:incident now", "given by @alice", "To withdraw it", "`aipb playbook grant-ask --off ", "https://chat.example.test/plug/ai-playbooks/grant/"} {
		if !strings.Contains(post, want) {
			t.Fatalf("the grant give post lacks %q: %q", want, post)
		}
	}
	if strings.Contains(post, "@alice-builder") || !strings.HasPrefix(post, "alice-builder may ask for runs of playbooks tag:incident now") {
		t.Fatalf("the role is named plainly: %q", post)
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
	if gs, _ := e.p.store.Grants("alice-builder"); gs[0].WithdrawCard != decode(t, w)["card"].(string) {
		t.Fatalf("the grant keeps the withdraw card asked for by the role's bot: %+v", gs[0])
	}
	e.answerGrantCard(decode(t, w)["card"].(string), "carol", 2)
	post = e.lastSaid()
	if !strings.Contains(post, "alice-builder may no longer ask for runs of playbooks tag:incident") || strings.Contains(post, "@alice-builder") || !strings.Contains(post, "withdrawn by @carol") {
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
	if !strings.HasPrefix(post, "alice-builder may no longer ask for runs of playbooks tag:incident") || strings.Contains(post, "@alice-builder") || !strings.Contains(post, "playbook roll was edited") {
		t.Fatalf("the edit withdrawal of the grant: %q", post)
	}
}

func TestGrantNotesSpeakRussianToo(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Lang"] = "ru"
	post, _ := e.givenGrantByCard("alice-builder")
	if !strings.Contains(post, "alice-builder") || strings.Contains(post, "@alice-builder") || !strings.Contains(post, "теперь может") || !strings.Contains(post, "grant-ask --off") {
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

// ── the review of D82: who is pinged, the request of a person, the life of the card, the thread of an edit ─────────────────────────

func TestAPersonOrABotOfAnotherOwnerNamedInByIsNamedPlainly(t *testing.T) {
	e := newTrigEnv(t)
	post := e.givenStanding("carol, bob-builder, alice-builder")
	if strings.Contains(post, "@carol") || strings.Contains(post, "@bob-builder") || strings.Contains(post, "@alice-builder") {
		t.Fatalf("a role named in a post mentions no account: %q", post)
	}
	if !strings.Contains(post, "carol, bob-builder, alice-builder") {
		t.Fatalf("the roles are named in plain words (Decisions 82 and 103): %q", post)
	}
}

func TestSeveralRolesAreJoinedByCommasAndTheTextIsPlural(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.bots = []string{"ops-deploy"}
	post := e.givenStanding("deploy, alice-builder")
	if !strings.Contains(post, "ops-deploy, alice-builder may ask for runs of roll now") || strings.Contains(post, "@ops-deploy") || strings.Contains(post, "@alice-builder") {
		t.Fatalf("roles are joined by a comma, plainly: %q", post)
	}
	e2 := newTrigEnv(t)
	e2.srv.settings["Lang"] = "ru"
	e2.srv.bots = []string{"ops-deploy"}
	if post = e2.givenStanding("deploy, alice-builder"); !strings.Contains(post, "могут") || strings.Contains(post, "теперь может") {
		t.Fatalf("the Russian text of several roles is plural: %q", post)
	}
}

func TestGiveStandingPostPointsToTheRequestButtonAndTheCommand(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.siteURL = "https://chat.example.test"
	post := e.givenStanding("")
	for _, want := range []string{"«Request withdraw»", "`aipb playbook autorun-ask roll off`", "https://chat.example.test/plug/ai-playbooks/permission/"} {
		if !strings.Contains(post, want) {
			t.Fatalf("the give post lacks %q: %q", want, post)
		}
	}
}

func TestGiveGrantPostNamesTheRealThreadInTheCommand(t *testing.T) {
	e := newTrigEnv(t)
	post, id := e.givenGrantByCard("alice-builder")
	if !strings.Contains(post, fmt.Sprintf("`aipb playbook grant-ask --off %d --thread %s`", id, starterThread)) || strings.Contains(post, "<post>") || !strings.Contains(post, "«Request withdraw»") {
		t.Fatalf("the grant give post: %q", post)
	}
	for _, id := range []string{"grant.rollback", "standing.rollback"} {
		if got := trIn("en", id, "roll"); strings.Contains(got, "<id>") || strings.Contains(got, "<post>") {
			t.Fatalf("%s keeps a placeholder: %q", id, got)
		}
	}
}

// ownThreadOf puts the consent card of the standing agreement of roll in the thread `thread` of the starter's channel.
func (e *trigEnv) ownThreadOf(card, thread string) {
	e.t.Helper()
	e.srv.posts[card].ChannelId, e.srv.posts[card].RootId = starterChannel, thread
}

func (e *trigEnv) requestWithdraw(path, user string) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.do("POST", path, user, map[string]any{})
}

func TestAConfirmerRequestsTheWithdrawCardOfAStandingAgreementFromItsPage(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	e.givenStanding("")
	st, _ := e.p.store.Standings("roll")
	e.ownThreadOf(st[0].Card, starterThread)
	path := fmt.Sprintf("/api/v1/permissions/%d/withdraw-request", st[0].ID)
	for _, who := range []string{"mallory", "bot-alice", "bot-bob", ""} {
		if w := e.requestWithdraw(path, who); w.Code != http.StatusForbidden && w.Code != http.StatusUnauthorized {
			t.Fatalf("%q asks for the card: %d %s", who, w.Code, w.Body.String())
		}
	}
	if len(e.cards.order) != 1 {
		t.Fatalf("a refused request orders nothing: %v", e.cards.order)
	}
	w := e.requestWithdraw(path, "carol")
	if w.Code != http.StatusCreated {
		t.Fatalf("a confirmer asks: %d %s", w.Code, w.Body.String())
	}
	card := decode(t, w)["card"].(string)
	o := e.cards.orders[card]
	if o.Kind != "ask" || o.Root != starterThread || o.Channel != starterChannel || strings.Join(o.To, ",") != "alice,carol" {
		t.Fatalf("the card is an ask card in the agreement's own thread, to every confirmer: %+v", o)
	}
	if st, _ = e.p.store.Standings("roll"); st[0].WithdrawCard != card {
		t.Fatalf("the agreement keeps its withdraw card: %+v", st[0])
	}
	// a second request points to the open card
	w = e.requestWithdraw(path, "carol")
	if w.Code != http.StatusConflict || decode(t, w)["card"] != card {
		t.Fatalf("a second request names the open card: %d %s", w.Code, w.Body.String())
	}
	if len(e.cards.order) != 2 {
		t.Fatalf("one open withdraw card at a time: %v", e.cards.order)
	}
	// the page tells who may ask, and the open card
	v := decode(t, e.do("GET", fmt.Sprintf("/api/v1/permissions/%d", st[0].ID), "carol", nil))
	if v["may_withdraw"] != true || v["withdraw_open_card"] != card {
		t.Fatalf("the page of a confirmer: %v", v)
	}
	if v = decode(t, e.do("GET", fmt.Sprintf("/api/v1/permissions/%d", st[0].ID), "mallory", nil)); v["may_withdraw"] == true {
		t.Fatalf("the page of a stranger offers the button: %v", v)
	}
	// the press withdraws, and then there is nothing to ask
	e.answerStandingCard(card, "carol", 2)
	if w = e.requestWithdraw(path, "carol"); w.Code != http.StatusConflict {
		t.Fatalf("a withdrawn agreement has no card to ask: %d %s", w.Code, w.Body.String())
	}
}

func TestTheWithdrawCardAskedForLivesTheRestOfTheTermOrAWeek(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	base := time.Unix(1800000000, 0).UTC()
	e.p.clock = func() time.Time { return base }
	t.Cleanup(func() { e.p.clock = nil })
	e.shareTermConcept("12h")
	id := decode(t, e.orderStandingCard("on"))["card"].(string)
	e.answerStandingCard(id, "alice", 3) // 2h
	st, _ := e.p.store.Standings("roll")
	e.ownThreadOf(st[0].Card, starterThread)
	base = base.Add(30 * time.Minute)
	// the bot's route and the person's route give the same life: what is left of the term
	card := decode(t, e.orderStandingCard("off"))["card"].(string)
	if ttl := e.cards.orders[card].TTL; ttl != 5400 {
		t.Fatalf("the withdraw card of the bot lives the rest of the term: %d", ttl)
	}
	if got := e.p.standingCardEnds(StandingCard{Card: card, Playbook: "roll", Digest: st[0].Digest, State: "off", At: base.Unix()}); got != base.Unix()+5400 {
		t.Fatalf("the waits list ends the card the same way: %d", got-base.Unix())
	}
	e.answerStandingCard(card, "carol", 1) // keep: the row is forgotten, a new card may be asked for
	w := e.requestWithdraw(fmt.Sprintf("/api/v1/permissions/%d/withdraw-request", st[0].ID), "carol")
	if w.Code != http.StatusCreated || e.cards.orders[decode(t, w)["card"].(string)].TTL != 5400 {
		t.Fatalf("the person's route: %d %s", w.Code, w.Body.String())
	}
}

func TestAConfirmerRequestsTheWithdrawCardOfAGrantAndItLivesTheRestOfTheTerm(t *testing.T) {
	e := newTrigEnv(t)
	base := time.Unix(1800000000, 0).UTC()
	post, id := e.givenGrantByCard("alice-builder")
	_ = post
	gs, _ := e.p.store.Grants("alice-builder")
	e.p.clock = func() time.Time { return base.Add(time.Hour) } // the grant was given for 12h at `base`
	e.ownThreadOf(gs[0].Card, starterThread)
	path := fmt.Sprintf("/api/v1/grants/%d/withdraw-request", id)
	for _, who := range []string{"mallory", "bot-alice"} {
		if w := e.requestWithdraw(path, who); w.Code != http.StatusForbidden {
			t.Fatalf("%q asks for the card: %d %s", who, w.Code, w.Body.String())
		}
	}
	w := e.requestWithdraw(path, "carol")
	if w.Code != http.StatusCreated {
		t.Fatalf("a confirmer asks: %d %s", w.Code, w.Body.String())
	}
	card := decode(t, w)["card"].(string)
	o := e.cards.orders[card]
	if o.Root != starterThread || o.Channel != starterChannel || o.TTL != 11*3600 {
		t.Fatalf("the card is in the grant's thread and lives the rest of the term: %+v", o)
	}
	if gs, _ = e.p.store.Grants("alice-builder"); gs[0].WithdrawCard != card {
		t.Fatalf("the grant keeps the withdraw card asked for by a person: %+v", gs[0])
	}
	if got := e.p.grantCardEnds(GrantCard{Card: card, GrantID: id, State: "off", At: base.Add(time.Hour).Unix()}); got != base.Add(12*time.Hour).Unix() {
		t.Fatalf("the waits list ends the grant's card with the term: %d", got-base.Unix())
	}
	if w = e.requestWithdraw(path, "carol"); w.Code != http.StatusConflict || decode(t, w)["card"] != card {
		t.Fatalf("a second request names the open card: %d %s", w.Code, w.Body.String())
	}
	v := decode(t, e.do("GET", fmt.Sprintf("/api/v1/grants/%d", id), "carol", nil))
	if v["may_withdraw"] != true || v["withdraw_open_card"] != card {
		t.Fatalf("the page of a confirmer: %v", v)
	}
	if v = decode(t, e.do("GET", fmt.Sprintf("/api/v1/grants/%d", id), "mallory", nil)); v["may_withdraw"] == true {
		t.Fatalf("the page of a stranger offers the button: %v", v)
	}
	// the card the role's bot asks for lives the same
	e.answerGrantCard(card, "carol", 1)
	card = e.askGrantWithdrawCard(id)
	if e.cards.orders[card].TTL != 11*3600 {
		t.Fatalf("the bot's card lives the rest of the term: %d", e.cards.orders[card].TTL)
	}
	e.answerGrantCard(card, "carol", 2)
	if w = e.requestWithdraw(path, "carol"); w.Code != http.StatusConflict {
		t.Fatalf("a withdrawn grant has no card to ask for: %d %s", w.Code, w.Body.String())
	}
}

// editEnv gives the standing agreement of roll (by alice-builder) and returns the standing row.
func (e *trigEnv) givenStandingRow() Standing {
	e.t.Helper()
	e.givenStanding("")
	st, _ := e.p.store.Standings("roll")
	return st[0]
}

func TestAnEditWithdrawalIsToldInTheAgreementsOwnThreadBeforeAnyOtherCardsThread(t *testing.T) {
	e := newTrigEnv(t)
	st := e.givenStandingRow()
	e.ownThreadOf(st.Card, "own-thread")
	e.srv.posts["own-thread"] = &model.Post{Id: "own-thread", ChannelId: starterChannel}
	// a card of another time in another thread stays in the table
	if err := e.p.store.AddStandingCard(StandingCard{Card: "other-card", Playbook: "roll", Digest: st.Digest, State: "off", Thread: "other-thread", Channel: starterChannel, At: 1}); err != nil {
		t.Fatal(err)
	}
	e.shareConcept("tags: changed", "")
	last := e.srv.sent[len(e.srv.sent)-1]
	if last.RootId != "own-thread" || !strings.Contains(last.Message, "may no longer ask for runs of roll") {
		t.Fatalf("the edit is told in the agreement's own thread: root %q %q", last.RootId, last.Message)
	}
}

func TestAnEditWithdrawalFindsTheThreadOfTheWithdrawCardWhenTheConsentCardIsGone(t *testing.T) {
	e := newTrigEnv(t)
	st := e.givenStandingRow()
	card := decode(t, e.orderStandingCard("off"))["card"].(string) // the withdraw card, kept in the agreement
	e.ownThreadOf(card, "wd-thread")
	delete(e.srv.posts, st.Card)
	if err := e.p.store.DeleteStandingCard(card); err != nil {
		t.Fatal(err)
	}
	e.shareConcept("tags: changed", "")
	if last := e.srv.sent[len(e.srv.sent)-1]; last.RootId != "wd-thread" {
		t.Fatalf("the thread of the withdraw card: root %q %q", last.RootId, last.Message)
	}
}

func TestAnEditWithdrawalNamesTheRolesOfTheVersionOfTheAgreementsDigest(t *testing.T) {
	e := newTrigEnv(t)
	e.by = "alice-builder"
	e.shareConcept("", "") // version 1, by alice-builder
	d1 := e.conceptDigest()
	e.by = "alice-ops"
	e.shareConcept("tags: second", "") // version 2, by alice-ops: another digest
	if e.conceptDigest() == d1 {
		t.Fatal("the second version has another digest")
	}
	// an agreement of the first digest that no edit has withdrawn yet (a given row that was kept when version 2 came)
	s := &Standing{Playbook: "roll", Digest: d1, GivenBy: "alice", GivenAt: e.p.now().Unix(), Record: "r1", Card: "c1"}
	if err := e.p.store.AddStanding(s); err != nil {
		t.Fatal(err)
	}
	e.srv.posts["c1"] = &model.Post{Id: "c1", ChannelId: starterChannel, RootId: starterThread}
	e.by = "alice-ops"
	e.shareConcept("tags: third", "") // version 3
	last := e.srv.sent[len(e.srv.sent)-1]
	if !strings.Contains(last.Message, "alice-builder may no longer") || strings.Contains(last.Message, "@alice-builder") || strings.Contains(last.Message, "@alice-ops") {
		t.Fatalf("the roles come from the version of the agreement's digest, not the version before: %q", last.Message)
	}
}

// ── the second review of D82 ──────────────────────────────────────────────────────────────────────────────────────────

func TestAWithdrawRequestWithABadBodyIsAnswered400(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	e.givenStanding("")
	st, _ := e.p.store.Standings("roll")
	e.ownThreadOf(st[0].Card, starterThread)
	_, id := e.givenGrantByCard("alice-builder")
	for _, path := range []string{fmt.Sprintf("/api/v1/permissions/%d/withdraw-request", st[0].ID), fmt.Sprintf("/api/v1/grants/%d/withdraw-request", id)} {
		for _, body := range []any{map[string]any{"state": "off"}, "not an object"} {
			if w := e.do("POST", path, "carol", body); w.Code != http.StatusBadRequest {
				t.Fatalf("%s with %v: %d %s", path, body, w.Code, w.Body.String())
			}
		}
	}
}

func TestTheGrantPageOffersTheButtonOnlyWhileConfirmersIsSet(t *testing.T) {
	e := newTrigEnv(t)
	_, id := e.givenGrantByCard("alice-builder")
	gs, _ := e.p.store.Grants("alice-builder")
	e.ownThreadOf(gs[0].Card, starterThread)
	e.srv.settings["Confirmers"] = ""
	path := fmt.Sprintf("/api/v1/grants/%d", id)
	if v := decode(t, e.do("GET", path, "carol", nil)); v["may_withdraw"] == true {
		t.Fatalf("with Confirmers empty nobody has the button: %v", v)
	}
	if w := e.requestWithdraw(path+"/withdraw-request", "carol"); w.Code != http.StatusConflict {
		t.Fatalf("the request is a 409 while nobody can press the card: %d %s", w.Code, w.Body.String())
	}
}

func TestOnlyAConfirmerWhoIsAPersonMayAskForTheStandingWithdrawCard(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol,alice-builder" // a bot among the confirmers is still no person
	e.givenStanding("")
	st, _ := e.p.store.Standings("roll")
	e.ownThreadOf(st[0].Card, starterThread)
	path := fmt.Sprintf("/api/v1/permissions/%d/withdraw-request", st[0].ID)
	if w := e.requestWithdraw(path, "bot-alice"); w.Code != http.StatusForbidden {
		t.Fatalf("a bot asks: %d %s", w.Code, w.Body.String())
	}
	if v := decode(t, e.do("GET", fmt.Sprintf("/api/v1/permissions/%d", st[0].ID), "bot-alice", nil)); v["may_withdraw"] == true {
		t.Fatalf("the page does not offer the button to a bot: %v", v)
	}
	e.srv.settings["Confirmers"] = "alice" // carol approves the playbook but is no confirmer now
	if w := e.requestWithdraw(path, "carol"); w.Code != http.StatusForbidden {
		t.Fatalf("an approver who is no confirmer asks: %d %s", w.Code, w.Body.String())
	}
	if w := e.requestWithdraw(path, "alice"); w.Code != http.StatusCreated {
		t.Fatalf("a confirmer asks: %d %s", w.Code, w.Body.String())
	}
}

func TestWithConfirmersEmptyTheApproversAskAndPressTheStandingWithdrawCard(t *testing.T) {
	e := newTrigEnv(t)
	e.givenStanding("")
	st, _ := e.p.store.Standings("roll")
	e.ownThreadOf(st[0].Card, starterThread)
	path := fmt.Sprintf("/api/v1/permissions/%d/withdraw-request", st[0].ID)
	if w := e.requestWithdraw(path, "mallory"); w.Code != http.StatusForbidden {
		t.Fatalf("a stranger asks: %d %s", w.Code, w.Body.String())
	}
	v := decode(t, e.do("GET", fmt.Sprintf("/api/v1/permissions/%d", st[0].ID), "carol", nil))
	if v["may_withdraw"] != true {
		t.Fatalf("an approver has the button: %v", v)
	}
	w := e.requestWithdraw(path, "carol")
	if w.Code != http.StatusCreated {
		t.Fatalf("an approver asks: %d %s", w.Code, w.Body.String())
	}
	card := decode(t, w)["card"].(string)
	if to := strings.Join(e.cards.orders[card].To, ","); to != "alice,carol" {
		t.Fatalf("the approvers are the addressees: %q", to)
	}
	e.answerStandingCard(card, "carol", 2)
	if st, _ = e.p.store.Standings("roll"); st[0].WithdrawnAt == 0 {
		t.Fatalf("an approver pressed it: %+v", st[0])
	}
}

func TestAStrangerIsRefusedBeforeTheIdIsLookedAt(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	if w := e.requestWithdraw("/api/v1/permissions/999/withdraw-request", "mallory"); w.Code != http.StatusForbidden {
		t.Fatalf("a stranger asks for an agreement that is not there: %d %s", w.Code, w.Body.String())
	}
	if w := e.requestWithdraw("/api/v1/grants/999/withdraw-request", "mallory"); w.Code != http.StatusForbidden {
		t.Fatalf("a stranger asks for a grant that is not there: %d %s", w.Code, w.Body.String())
	}
	if w := e.requestWithdraw("/api/v1/permissions/999/withdraw-request", "carol"); w.Code != http.StatusNotFound {
		t.Fatalf("a confirmer asks for an agreement that is not there: %d %s", w.Code, w.Body.String())
	}
}

func TestNoThreadKnownIsA409AndAnyCardOfTheAgreementIsTheFallback(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	e.givenStanding("")
	st, _ := e.p.store.Standings("roll")
	path := fmt.Sprintf("/api/v1/permissions/%d/withdraw-request", st[0].ID)
	// the consent card of the fake edge has no channel: its own thread is not known, and no other card is held
	if w := e.requestWithdraw(path, "carol"); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "no thread of this agreement is known") {
		t.Fatalf("no thread: %d %s", w.Code, w.Body.String())
	}
	if err := e.p.store.AddStandingCard(StandingCard{Card: "elsewhere", Playbook: "roll", Digest: st[0].Digest, State: "on", Thread: "row-thread", Channel: starterChannel, At: 1}); err != nil {
		t.Fatal(err)
	}
	w := e.requestWithdraw(path, "carol")
	if w.Code != http.StatusCreated || e.cards.orders[decode(t, w)["card"].(string)].Root != "row-thread" {
		t.Fatalf("a card the plugin holds gives the thread: %d %s", w.Code, w.Body.String())
	}
	// a grant
	e2 := newTrigEnv(t)
	_, id := e2.givenGrantByCard("alice-builder")
	gpath := fmt.Sprintf("/api/v1/grants/%d/withdraw-request", id)
	if w := e2.requestWithdraw(gpath, "carol"); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "no thread of this grant is known") {
		t.Fatalf("no thread: %d %s", w.Code, w.Body.String())
	}
	if err := e2.p.store.AddGrantCard(GrantCard{Card: "elsewhere", Role: "alice-builder", Kind: "tag", Value: "incident", State: "on", Thread: "row-thread", Channel: starterChannel, At: 1}); err != nil {
		t.Fatal(err)
	}
	w = e2.requestWithdraw(gpath, "carol")
	if w.Code != http.StatusCreated || e2.cards.orders[decode(t, w)["card"].(string)].Root != "row-thread" {
		t.Fatalf("a card the plugin holds gives the thread: %d %s", w.Code, w.Body.String())
	}
}

func TestAnEditWithdrawalTellsTheOwnThreadOfAnyEndedAgreementBeforeAFallback(t *testing.T) {
	e := newTrigEnv(t)
	e.by = "alice-builder"
	e.shareConcept("", "")
	d1 := e.conceptDigest()
	e.shareConcept("tags: second", "")
	d2 := e.conceptDigest()
	now := e.p.now().Unix()
	// two agreements of old digests that no edit has withdrawn: the first has no thread of its own, the second has
	for i, d := range []string{d1, d2} {
		if err := e.p.store.AddStanding(&Standing{Playbook: "roll", Digest: d, GivenBy: "alice", GivenAt: now, Record: fmt.Sprintf("r%d", i), Card: fmt.Sprintf("c%d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	e.srv.posts["c1"] = &model.Post{Id: "c1", ChannelId: starterChannel, RootId: "second-own"}
	if err := e.p.store.AddStandingCard(StandingCard{Card: "row", Playbook: "roll", Digest: d1, State: "on", Thread: "row-thread", Channel: starterChannel, At: 1}); err != nil {
		t.Fatal(err)
	}
	e.shareConcept("tags: third", "")
	if last := e.srv.sent[len(e.srv.sent)-1]; last.RootId != "second-own" {
		t.Fatalf("the own thread of an ended agreement comes before a fallback: %q %q", last.RootId, last.Message)
	}
}
