package main

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
)

// The agreement route: every scenario of the spec requirement "The agreement is the person's press on an edge card" against a fake
// chat server. The records and cards are drawn the way ai-most's edge draws them (the layout is documented in agree.go).

const approverPlan = "# Playbook: t\nGoal: g\nApprovers: alice\n| # | Step | Who | After | Done when | If not |\n|---|---|---|---|---|---|\n| 1 | a | builder | | 1 | stop |\n"

type agreeEnv struct {
	*env
	srv    *fakeServer
	bodies map[string]string // card id -> the text the presser saw
	name   string
	n      int // the latest version
	digest string
	line   string
	seq    int
	inCard bool // the records are entries of the cards' own lists (EDGE_PRESS_POSTS=off)
}

// pressInCard makes newAgreeEnv draw the records as entries of the cards' own lists (see TestEveryCheckAlsoHoldsForARecordInTheCard).
var pressInCard bool

func newAgreeEnv(t *testing.T) *agreeEnv {
	e := newEnv(t)
	srv := e.p.API.(fakeAPI).srv
	srv.users = map[string]string{"edge": "edge-bot", "alice": "alice", "carol": "carol", "bot-alice": "alice-builder", "bot-alice2": "alice-ops", "bot-bob": "bob-builder", "mallory": "mallory"}
	srv.settings["EdgeAccount"] = "edge-bot"
	a := &agreeEnv{env: e, srv: srv, name: "retire", bodies: map[string]string{}, inCard: pressInCard}
	t.Cleanup(func() { // every test that builds on the agreement env: the plugin never opens a direct channel to a person
		if len(srv.personDMs) > 0 {
			t.Errorf("the plugin opened a direct channel to a person: %v", srv.personDMs)
		}
	})
	a.share(approverPlan)
	return a
}

func (a *agreeEnv) share(text string) {
	a.t.Helper()
	w := a.do("POST", "/api/v1/playbooks/"+a.name+"/versions", "bot-alice", map[string]any{"text": text, "structure": "{}", "files": []map[string]any{
		file("plan", "plan.md", text), file("file:move.sh", "move.sh", "echo "+text[:3])}})
	if w.Code != http.StatusCreated && w.Code != http.StatusOK {
		a.t.Fatalf("share: %d %s", w.Code, w.Body.String())
	}
	vs, _ := a.p.store.Versions(a.name)
	v := vs[len(vs)-1]
	a.n = v.N
	a.digest, _ = a.p.VersionDigest(v)
	a.line = agreementLine(a.name, v.N, a.digest)
}

type cardOpts struct {
	author, requester, text string
	block                   string
	id                      string
	kind                    string
	mention                 []string // the people the edge's first line tells (the card's `mention`)
}

// headed is the text the edge posts: its first line (edgecards._head — who is told, and which bot asks) and then the card.
func (a *agreeEnv) headed(requester string, mention []string, card string) string {
	head := ""
	for _, m := range mention {
		head += "@" + m + " "
	}
	return head + "🗂 for @" + a.srv.users[requester] + "\n" + card
}

// seenHash is what the edge hashes at press time: the card's text as the presser saw it (written here by hand, not by the plugin's
// own function, so that a fault in that function cannot hide itself).
func seenHash(body string) string { return hexsha([]byte(strings.TrimSpace(body))) }

// card draws a confirmation card the way the edge does after a press: its text without the rule line, plus the outcome line.
func (a *agreeEnv) card(o cardOpts) *model.Post {
	a.seq++
	if o.author == "" {
		o.author = "edge"
	}
	if o.requester == "" {
		o.requester = "bot-alice"
	}
	if o.block == "" {
		o.block = a.line
	}
	if o.id == "" {
		o.id = "c0ffee01"
	}
	if o.text == "" {
		o.text = a.headed(o.requester, o.mention, "🛡 **Confirm: agree to playbook retire, version "+itoa(a.n)+"**\nRead the plan: /plug/ai-playbooks/retire\n\n**Commands:**\n```\n"+o.block+"\n```")
	}
	if o.kind == "" {
		o.kind = "confirm"
	}
	p := &model.Post{Id: "card" + itoa(a.seq), UserId: o.author, RootId: "thread1", CreateAt: 1000, Message: o.text + "\n\n✅ confirmed — @alice"}
	p.AddProp("aimost_card", map[string]any{"kind": o.kind, "id": o.id, "requester": o.requester})
	a.srv.posts[p.Id] = p
	a.bodies[p.Id] = o.text
	return p
}

type pressOpts struct {
	author, user, answer, kind, hash, requester, id string
	recAuthor                                       string
	block                                           []any
	at                                              int64
	part                                            string // an answer to an ask card
	option                                          int
}

func (a *agreeEnv) press(card *model.Post, o pressOpts) *model.Post {
	a.seq++
	if o.author == "" {
		o.author = "edge"
	}
	if o.user == "" {
		o.user = "alice"
	}
	if o.answer == "" {
		o.answer = "yes"
	}
	if o.kind == "" {
		o.kind = "confirm"
	}
	if o.hash == "" {
		o.hash = seenHash(a.bodies[card.Id])
	}
	if o.recAuthor == "" {
		o.recAuthor = "edge"
	}
	if o.block == nil {
		o.block = []any{a.line}
	}
	if o.requester == "" {
		o.requester = "bot-alice"
	}
	if o.id == "" {
		o.id = "c0ffee01"
	}
	if o.at == 0 {
		o.at = 2000
	}
	rec := map[string]any{"post": card.Id, "kind": o.kind, "user_id": o.user, "by": o.user, "hash": o.hash,
		"author": o.recAuthor, "requester": o.requester, "id": o.id, "answer": o.answer, "block": o.block}
	if o.kind == "answer" {
		rec["part"], rec["option"] = o.part, o.option
	}
	if a.inCard { // ai-most with EDGE_PRESS_POSTS=off: the record is an entry of the card's own list, its id `<card>:<n>`
		rec["at"] = float64(o.at) // as the props are after a round trip through JSON
		list, _ := card.GetProp("aimost_presses").([]any)
		card.AddProp("aimost_presses", append(list, rec))
		return &model.Post{Id: card.Id + ":" + itoa(len(list)+1)}
	}
	p := &model.Post{Id: "rec" + itoa(a.seq), UserId: o.author, RootId: "thread1", CreateAt: o.at}
	p.AddProp("aimost_press", rec)
	a.srv.posts[p.Id] = p
	return p
}

func (a *agreeEnv) agree(user, record string, n int) *httptest.ResponseRecorder {
	return a.do("POST", "/api/v1/playbooks/"+a.name+"/versions/"+itoa(n)+"/agreement", user, map[string]any{"record": record})
}

func itoa(n int) string { return strconv.Itoa(n) }

func (a *agreeEnv) agreed() bool {
	a.t.Helper()
	m := decode(a.t, a.do("GET", "/api/v1/playbooks/"+a.name+"/agreement", "alice", nil))
	return m["agreed"] == true
}

func (a *agreeEnv) mustRefuse(w *httptest.ResponseRecorder, code int, why string) {
	a.t.Helper()
	if w.Code != code || !strings.Contains(w.Body.String(), why) {
		a.t.Fatalf("want %d with %q, got %d %s", code, why, w.Code, w.Body.String())
	}
	if a.agreed() {
		a.t.Fatalf("refused, but the playbook reads as agreed")
	}
}

func TestAPersonsPressOnTheCardAgrees(t *testing.T) {
	a := newAgreeEnv(t)
	rec := a.press(a.card(cardOpts{}), pressOpts{})
	w := a.agree("bot-alice", rec.Id, 1)
	m := decode(t, w)
	if w.Code != http.StatusCreated || m["agreed_by"] != "alice" || m["digest"] != a.digest {
		t.Fatalf("agree: %d %v", w.Code, m)
	}
	if !a.agreed() {
		t.Fatal("not agreed after the press")
	}
	v := decode(t, a.do("GET", "/api/v1/playbooks/"+a.name+"/agreement", "carol", nil))
	ag := v["agreement"].(map[string]any)
	if ag["record"] != rec.Id || ag["card"] != "card1" || len(ag["entries"].([]any)) != 2 {
		t.Fatalf("agreement: %v", ag)
	}
	// one of the owner's other bots may carry the record too
	if w := a.agree("bot-alice2", rec.Id, 1); w.Code != http.StatusConflict {
		t.Fatalf("the same record again: %d %s", w.Code, w.Body.String())
	}
}

func TestOnlyABotThatMayPublishCarriesAnAgreement(t *testing.T) {
	a := newAgreeEnv(t)
	rec := a.press(a.card(cardOpts{}), pressOpts{})
	a.mustRefuse(a.agree("alice", rec.Id, 1), 403, "only from a bot")              // a person's own session or token
	a.mustRefuse(a.agree("bot-bob", rec.Id, 1), 403, "belongs to another account") // another person's bot
	if w := a.do("POST", "/api/v1/playbooks/retire/versions/1/agreement", "", map[string]any{"record": rec.Id}); w.Code != 401 {
		t.Fatalf("no account: %d", w.Code)
	}
}

func TestNoPersonsActIsTakenWhileTheEdgeIsUnset(t *testing.T) {
	a := newAgreeEnv(t)
	rec := a.press(a.card(cardOpts{}), pressOpts{})
	delete(a.srv.settings, "EdgeAccount")
	a.mustRefuse(a.agree("bot-alice", rec.Id, 1), 403, "does not know ai-most's edge account")
	a.srv.settings["EdgeAccount"] = "nobody-here"
	a.mustRefuse(a.agree("bot-alice", rec.Id, 1), 403, "does not know ai-most's edge account")
}

func TestTheEdgeIsRecognisedByIdNotByLogin(t *testing.T) {
	a := newAgreeEnv(t)
	rec := a.press(a.card(cardOpts{}), pressOpts{})
	a.srv.settings["EdgeAccount"] = "mallory" // a setting that names another account: its id is now the edge
	a.mustRefuse(a.agree("bot-alice", rec.Id, 1), 403, "not a press record of the edge")
	a.srv.settings["EdgeAccount"] = "edge-bot"
	if w := a.agree("bot-alice", rec.Id, 1); w.Code != 201 {
		t.Fatalf("the edge again: %d %s", w.Code, w.Body.String())
	}
}

func TestAPersonWhoIsNotAnApproverDoesNotAgree(t *testing.T) {
	a := newAgreeEnv(t)
	rec := a.press(a.card(cardOpts{}), pressOpts{user: "carol"})
	a.mustRefuse(a.agree("bot-alice", rec.Id, 1), 403, "not among the approvers")
}

func TestWithoutAnApproversLineTheOwnerAgrees(t *testing.T) {
	a := newAgreeEnv(t)
	a.share("# Playbook: t\nGoal: g\n| # | Step | Who | After | Done when | If not |\n|---|---|---|---|---|---|\n| 1 | a | builder | | 1 | stop |\n")
	v := decode(t, a.do("GET", "/api/v1/playbooks/retire/agreement", "alice", nil))
	if ap := v["approvers"].([]any); len(ap) != 1 || ap[0] != "alice" {
		t.Fatalf("default approvers: %v", ap)
	}
	if v["owner"] != "alice" { // the login of the person the name belongs to (the bot that shared it stands for her)
		t.Fatalf("owner: %v", v["owner"])
	}
	a.mustRefuse(a.agree("bot-alice", a.press(a.card(cardOpts{}), pressOpts{user: "carol"}).Id, 2), 403, "not among the approvers")
	if w := a.agree("bot-alice", a.press(a.card(cardOpts{}), pressOpts{user: "alice"}).Id, 2); w.Code != 201 {
		t.Fatalf("owner: %d %s", w.Code, w.Body.String())
	}
}

func TestABotAgreesWithoutAPress(t *testing.T) {
	a := newAgreeEnv(t)
	a.mustRefuse(a.agree("bot-alice", "", 1), 403, "needs the id")
	a.mustRefuse(a.agree("bot-alice", "no-such-post", 1), 403, "not a press record")
	// an ordinary post of a person, and a post of a bot that carries the very props of a record
	own := &model.Post{Id: "mine", UserId: "alice", RootId: "thread1", Message: "yes"}
	a.srv.posts["mine"] = own
	a.mustRefuse(a.agree("bot-alice", "mine", 1), 403, "not a press record")
	forged := a.press(a.card(cardOpts{}), pressOpts{author: "bot-alice"})
	a.mustRefuse(a.agree("bot-alice", forged.Id, 1), 403, "not a press record")
	// a post of the edge that is not a record (a card)
	a.mustRefuse(a.agree("bot-alice", a.card(cardOpts{}).Id, 1), 403, "no press record")
}

func TestARecordOfAnotherPlaybookVersionOrDigest(t *testing.T) {
	a := newAgreeEnv(t)
	for name, block := range map[string]string{
		"playbook": agreementLine("other", 1, a.digest),
		"version":  agreementLine("retire", 2, a.digest),
		"digest":   agreementLine("retire", 1, strings.Repeat("0", 64)),
		"text":     "agree playbook retire",
	} {
		rec := a.press(a.card(cardOpts{block: block}), pressOpts{block: []any{block}})
		a.mustRefuse(a.agree("bot-alice", rec.Id, 1), 403, "does not name this playbook")
		_ = name
	}
	// two commands in the block: not exactly the line
	rec := a.press(a.card(cardOpts{}), pressOpts{block: []any{a.line, "rm -rf /"}})
	a.mustRefuse(a.agree("bot-alice", rec.Id, 1), 403, "does not name this playbook")
}

func TestAnEditedCard(t *testing.T) {
	a := newAgreeEnv(t)
	card := a.card(cardOpts{})
	rec := a.press(card, pressOpts{})
	card.Message = strings.Replace(card.Message, "Read the plan", "Read nothing", 1)
	a.mustRefuse(a.agree("bot-alice", rec.Id, 1), 403, "not what it was when it was pressed")
	// the outcome line the edge adds after the press is not an edit
	card2 := a.card(cardOpts{})
	if w := a.agree("bot-alice", a.press(card2, pressOpts{}).Id, 1); w.Code != 201 {
		t.Fatalf("the unedited card: %d %s", w.Code, w.Body.String())
	}
}

func TestABotPressed(t *testing.T) {
	a := newAgreeEnv(t)
	rec := a.press(a.card(cardOpts{}), pressOpts{user: "bot-alice2"})
	a.mustRefuse(a.agree("bot-alice", rec.Id, 1), 403, "not made by a person")
	rec = a.press(a.card(cardOpts{}), pressOpts{user: "bot-alice"})
	a.mustRefuse(a.agree("bot-alice", rec.Id, 1), 403, "not made by a person")
	rec = a.press(a.card(cardOpts{}), pressOpts{user: "ghost"})
	a.mustRefuse(a.agree("bot-alice", rec.Id, 1), 403, "not made by a person")
}

func TestACardABotDrew(t *testing.T) {
	a := newAgreeEnv(t)
	// a bot posts its own message with Agree buttons and its own props; a person's press on it gives no edge record, and a
	// record the bot writes itself is not the edge's
	card := a.card(cardOpts{author: "bot-alice"})
	rec := a.press(card, pressOpts{author: "edge"}) // an edge record that names a card of a bot
	a.mustRefuse(a.agree("bot-alice", rec.Id, 1), 403, "no card of the edge")
	rec = a.press(card, pressOpts{author: "bot-alice"})
	a.mustRefuse(a.agree("bot-alice", rec.Id, 1), 403, "not a press record")
}

func TestACardWhoseTitleDoesNotNameThePlaybookAndVersionDoesNotAgree(t *testing.T) {
	a := newAgreeEnv(t)
	line := "\n\n**Commands:**\n```\n" + a.line + "\n```"
	head := "🗂 for @alice-builder\n"
	for name, text := range map[string]string{
		"another title":                          head + "🛡 **Confirm: tidy the desk**\nRead the plan." + line,
		"another playbook":                       head + "🛡 **Confirm: agree to playbook other, version 1**\nRead the plan." + line,
		"another version":                        head + "🛡 **Confirm: agree to playbook retire, version 2**\nRead the plan." + line,
		"no title":                               head + "Read the plan." + line,
		"the title below":                        head + "Read the plan.\n🛡 **Confirm: agree to playbook retire, version 1**" + line,
		"no head line":                           "🛡 **Confirm: agree to playbook retire, version 1**\nRead the plan." + line,
		"another bot's head":                     "🗂 for @alice-ops\n🛡 **Confirm: agree to playbook retire, version 1**\nRead the plan." + line,
		"a head that only starts like it":        "🗂 for @alice-builder2\n🛡 **Confirm: agree to playbook retire, version 1**\nRead the plan." + line,
		"a head with a word before the mentions": "hello @alice 🗂 for @alice-builder\n🛡 **Confirm: agree to playbook retire, version 1**\nRead the plan." + line,
		"a title two lines down":                 head + "Read the plan.\n🛡 **Confirm: agree to playbook retire, version 1**\n" + line,
		"a head line twice":                      head + head + "🛡 **Confirm: agree to playbook retire, version 1**\nRead the plan." + line,
	} {
		rec := a.press(a.card(cardOpts{text: text}), pressOpts{})
		w := a.agree("bot-alice", rec.Id, 1)
		if w.Code != 403 || !strings.Contains(w.Body.String(), "title") {
			t.Errorf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}
	// the card as the edge posts it: its head line, with the people it tells before it or none
	for _, mention := range [][]string{nil, {"alice"}, {"alice", "carol"}} {
		b := newAgreeEnv(t)
		rec := b.press(b.card(cardOpts{mention: mention}), pressOpts{})
		if w := b.agree("bot-alice", rec.Id, 1); w.Code != 201 {
			t.Fatalf("the card as the edge draws it (mention %v): %d %s", mention, w.Code, w.Body.String())
		}
	}
}

func TestAPlanTheServerCannotParseIsNotAgreed(t *testing.T) {
	a := newAgreeEnv(t)
	// a version the route would refuse today (an older store, a store written another way): no one agrees to a text the
	// server itself cannot read
	text := "just words\n"
	f := FileRef{Key: "plan", Path: "plan.md", SHA256: hexsha([]byte(text))}
	if err := a.p.store.PutBlob(f.SHA256, []byte(text)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.p.store.AddVersion(Version{Playbook: "unreadable", Text: text, TextSHA: hexsha([]byte(text)), SharedBy: "bot-alice", Files: []FileRef{f}}, func(string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	a.name = "unreadable"
	v, _ := a.p.store.Version("unreadable", 1)
	a.n = 1
	a.digest, _ = a.p.VersionDigest(v)
	a.line = agreementLine(a.name, 1, a.digest)
	card := a.card(cardOpts{text: "🛡 **Confirm: agree to playbook unreadable, version 1**\nRead.\n\n**Commands:**\n```\n" + a.line + "\n```"})
	a.mustRefuse(a.agree("bot-alice", a.press(card, pressOpts{}).Id, 1), 403, "cannot parse")
}

func TestARecordUsedTwice(t *testing.T) {
	a := newAgreeEnv(t)
	rec := a.press(a.card(cardOpts{}), pressOpts{})
	if w := a.agree("bot-alice", rec.Id, 1); w.Code != 201 {
		t.Fatalf("first: %d", w.Code)
	}
	// the same record for a later version of the same playbook, and for another playbook
	a.share("# Playbook: t\nGoal: g2\nApprovers: alice\n| # | Step | Who | After | Done when | If not |\n|---|---|---|---|---|---|\n| 1 | a | builder | | 1 | stop |\n")
	if w := a.agree("bot-alice", rec.Id, 2); w.Code != http.StatusForbidden && w.Code != http.StatusConflict {
		t.Fatalf("reused for version 2: %d %s", w.Code, w.Body.String())
	}
	if a.agreed() {
		t.Fatal("version 2 reads as agreed on a record of version 1")
	}
	st := a.p.store
	if err := st.AddAgreement(Agreement{Playbook: a.name, Version: 2, Record: rec.Id}); err != ErrRecordUsed {
		t.Fatalf("the store's guard: %v", err)
	}
}

func TestADeletedRecordOrCardIsNoProof(t *testing.T) {
	a := newAgreeEnv(t)
	card := a.card(cardOpts{})
	rec := a.press(card, pressOpts{})
	rec.DeleteAt = 5
	a.mustRefuse(a.agree("bot-alice", rec.Id, 1), 403, "not a press record")
	rec.DeleteAt, card.DeleteAt = 0, 5
	a.mustRefuse(a.agree("bot-alice", rec.Id, 1), 403, "no card of the edge")
}

func TestARecordThatIsNotAYes(t *testing.T) {
	a := newAgreeEnv(t)
	card := a.card(cardOpts{})
	a.mustRefuse(a.agree("bot-alice", a.press(card, pressOpts{answer: "no"}).Id, 1), 403, "answered yes")
	a.mustRefuse(a.agree("bot-alice", a.press(a.card(cardOpts{}), pressOpts{kind: "answer"}).Id, 1), 403, "answered yes")
}

func TestADeclineThatCameFirstStands(t *testing.T) {
	a := newAgreeEnv(t)
	card := a.card(cardOpts{})
	a.press(card, pressOpts{answer: "no", at: 1500})
	yes := a.press(card, pressOpts{at: 2500})
	a.mustRefuse(a.agree("bot-alice", yes.Id, 1), 403, "declined")
	// a no of a person who may not agree does not stop the card
	card2 := a.card(cardOpts{id: "c0ffee02"})
	a.press(card2, pressOpts{answer: "no", user: "carol", at: 1500, id: "c0ffee02"})
	if w := a.agree("bot-alice", a.press(card2, pressOpts{at: 2500, id: "c0ffee02"}).Id, 1); w.Code != 201 {
		t.Fatalf("a no of a stranger: %d %s", w.Code, w.Body.String())
	}
}

func TestTheCardMustBeAskedByABotThatMayPublish(t *testing.T) {
	a := newAgreeEnv(t)
	for _, req := range []string{"bot-bob", "alice", "mallory"} {
		rec := a.press(a.card(cardOpts{requester: req}), pressOpts{requester: req})
		a.mustRefuse(a.agree("bot-alice", rec.Id, 1), 403, "not asked for by a bot that may publish")
	}
	// the record and the card must agree on who asked
	rec := a.press(a.card(cardOpts{}), pressOpts{requester: "bot-alice2"})
	a.mustRefuse(a.agree("bot-alice", rec.Id, 1), 403, "do not agree")
}

func TestOnlyTheLatestVersionIsAgreed(t *testing.T) {
	a := newAgreeEnv(t)
	oldLine := a.line
	rec := a.press(a.card(cardOpts{}), pressOpts{})
	a.share("# Playbook: t\nGoal: other\nApprovers: alice\n| # | Step | Who | After | Done when | If not |\n|---|---|---|---|---|---|\n| 1 | a | builder | | 1 | stop |\n")
	a.mustRefuse(a.agree("bot-alice", rec.Id, 1), 409, "agree to the latest version")
	_ = oldLine
}

func TestAChangedShareEndsTheAgreementAndNamesTheStepsItCarried(t *testing.T) {
	a := newAgreeEnv(t)
	two := "# Playbook: t\nGoal: g\nApprovers: alice\n| # | Step | Who | After | Done when | If not |\n|---|---|---|---|---|---|\n| 1 | a | builder | | 1 | stop |\n| 2 | b | builder | 1 | 2 | stop |\n"
	a.share(two)
	if w := a.agree("bot-alice", a.press(a.card(cardOpts{}), pressOpts{}).Id, 2); w.Code != 201 {
		t.Fatalf("agree v2: %d %s", w.Code, w.Body.String())
	}
	line2 := a.line
	// the same content shared again changes nothing
	a.share(two)
	if !a.agreed() {
		t.Fatal("an unchanged share ended the agreement")
	}
	// step 2 changes; step 1 does not
	three := strings.Replace(two, "| 2 | b | builder | 1 | 2 | stop |", "| 2 | b | builder | 1 | 3 | stop |", 1)
	a.share(three)
	v := decode(t, a.do("GET", "/api/v1/playbooks/retire/agreement", "alice", nil))
	if v["agreed"] != false || v["latest"] != float64(3) {
		t.Fatalf("after a new version: %v", v)
	}
	if ended := v["ended"].(map[string]any); ended["version"] != float64(2) || !strings.Contains(ended["ended_why"].(string), "version 3") {
		t.Fatalf("ended: %v", ended)
	}
	if c := v["carried"].([]any); len(c) != 1 || c[0] != "1" {
		t.Fatalf("carried: %v", c)
	}
	if c := v["changed"].([]any); len(c) != 1 || c[0] != "2" {
		t.Fatalf("changed: %v", c)
	}
	// the old record does not agree the new version
	old := a.press(a.card(cardOpts{block: line2}), pressOpts{block: []any{line2}})
	if w := a.agree("bot-alice", old.Id, 3); w.Code != 403 {
		t.Fatalf("a record of version 2's line for version 3: %d", w.Code)
	}
}

func TestThePageStatesNoButtonAndTheLimits(t *testing.T) {
	// the route list holds no way for a person to agree: a browser session is refused like any account that is not a bot
	a := newAgreeEnv(t)
	rec := a.press(a.card(cardOpts{}), pressOpts{})
	for _, user := range []string{"alice", "carol"} {
		a.mustRefuse(a.agree(user, rec.Id, 1), 403, "only from a bot")
	}
}

func TestACardThatIsNotAConfirmationOrNamesAnotherAuthorOrConfirmation(t *testing.T) {
	a := newAgreeEnv(t)
	ask := a.press(a.card(cardOpts{kind: "ask"}), pressOpts{})
	a.mustRefuse(a.agree("bot-alice", ask.Id, 1), 403, "not a confirmation card")
	other := a.press(a.card(cardOpts{}), pressOpts{recAuthor: "mallory"})
	a.mustRefuse(a.agree("bot-alice", other.Id, 1), 403, "do not agree on who drew")
	wrongID := a.press(a.card(cardOpts{}), pressOpts{id: "deadbeef"})
	a.mustRefuse(a.agree("bot-alice", wrongID.Id, 1), 403, "do not agree on who drew")
}

func TestAYesAfterAnEarlierYesIsNotAnEarlierNo(t *testing.T) {
	a := newAgreeEnv(t)
	card := a.card(cardOpts{})
	a.press(card, pressOpts{at: 1500}) // an earlier yes of an approver: the card was answered twice, not declined
	if w := a.agree("bot-alice", a.press(card, pressOpts{at: 2500}).Id, 1); w.Code != 201 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestTheStoreGuardsWhatTheRouteChecksBeforeIt(t *testing.T) {
	st := NewMemoryStore()
	ok := func(string) bool { return true }
	for _, text := range []string{"one", "two"} {
		if _, _, err := st.AddVersion(Version{Playbook: "x", Text: text, SharedBy: "u", SharedAt: 5}, ok); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.AddAgreement(Agreement{Playbook: "x", Version: 1, Record: "r1"}); err != ErrStale {
		t.Fatalf("an older version: %v", err)
	}
	if err := st.AddAgreement(Agreement{Playbook: "x", Version: 2, Record: "r1"}); err != nil {
		t.Fatal(err)
	}
	if err := st.AddAgreement(Agreement{Playbook: "x", Version: 2, Record: "r2"}); err != ErrAlreadyAgreed {
		t.Fatalf("the version twice: %v", err)
	}
	if _, _, err := st.AddVersion(Version{Playbook: "y", Text: "t", SharedBy: "u"}, ok); err != nil {
		t.Fatal(err)
	}
	if err := st.AddAgreement(Agreement{Playbook: "y", Version: 1, Record: "r1"}); err != ErrRecordUsed {
		t.Fatalf("the record twice: %v", err)
	}
}

func TestAnEdgeAccountMadeAgainUnderTheSameLoginIsFound(t *testing.T) {
	a := newAgreeEnv(t)
	first := a.press(a.card(cardOpts{}), pressOpts{})
	if w := a.agree("bot-alice", first.Id, 1); w.Code != 201 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	// the account is deleted and made again: a new id under the login the setting names
	delete(a.srv.users, "edge")
	a.srv.users["edge2"] = "edge-bot"
	a.share("# Playbook: t\nGoal: g3\nApprovers: alice\n| # | Step | Who | After | Done when | If not |\n|---|---|---|---|---|---|\n| 1 | a | builder | | 1 | stop |\n")
	old := a.press(a.card(cardOpts{}), pressOpts{})
	a.mustRefuse(a.agree("bot-alice", old.Id, 2), 403, "not a press record of the edge")
	for _, p := range a.srv.posts {
		if p.UserId == "edge" {
			p.UserId = "edge2"
		}
	}
	for _, p := range a.srv.posts {
		if pr := mapProp(p, "aimost_press"); pr != nil {
			pr["author"] = "edge2"
		}
	}
	if w := a.agree("bot-alice", old.Id, 2); w.Code != 201 {
		t.Fatalf("the edge made again: %d %s", w.Code, w.Body.String())
	}
}

const twoApproversPlan = "# Playbook: t\nGoal: g\nApprovers: alice, carol\n| # | Step | Who | After | Done when | If not |\n|---|---|---|---|---|---|\n| 1 | a | builder | | 1 | stop |\n"

// The plugin setting Confirmers is the server's own list of people whose press may agree to anything; a bot that writes an
// Approvers line cannot widen it.
func TestConfirmersNarrowTheApprovers(t *testing.T) {
	a := newAgreeEnv(t)
	a.share(twoApproversPlan)
	a.srv.settings["Confirmers"] = "alice"
	// carol is on the plan's line, a bot wrote it, and the server does not list her
	a.mustRefuse(a.agree("bot-alice", a.press(a.card(cardOpts{}), pressOpts{user: "carol"}).Id, a.n), 403, "not among the confirmers")
	// alice is on both
	if w := a.agree("bot-alice", a.press(a.card(cardOpts{}), pressOpts{user: "alice"}).Id, a.n); w.Code != http.StatusCreated {
		t.Fatalf("on both lists: %d %s", w.Code, w.Body.String())
	}
}

func TestAConfirmerWhoIsNotAnApproverDoesNotAgree(t *testing.T) {
	a := newAgreeEnv(t)
	a.srv.settings["Confirmers"] = "alice, carol" // the plan's line is alice alone
	a.mustRefuse(a.agree("bot-alice", a.press(a.card(cardOpts{}), pressOpts{user: "carol"}).Id, a.n), 403, "not among the approvers")
}

func TestWithoutConfirmersThePlansApproversDecideAsBefore(t *testing.T) {
	a := newAgreeEnv(t)
	a.share(twoApproversPlan)
	for _, empty := range []string{"", "  ", " , "} { // a setting with no login in it is no setting
		c := newAgreeEnv(t)
		c.share(twoApproversPlan)
		c.srv.settings["Confirmers"] = empty
		if w := c.agree("bot-alice", c.press(c.card(cardOpts{}), pressOpts{user: "carol"}).Id, c.n); w.Code != http.StatusCreated {
			t.Fatalf("setting %q: %d %s", empty, w.Code, w.Body.String())
		}
	}
	if w := a.agree("bot-alice", a.press(a.card(cardOpts{}), pressOpts{user: "carol"}).Id, a.n); w.Code != http.StatusCreated {
		t.Fatalf("no setting: %d %s", w.Code, w.Body.String())
	}
}

func TestConfirmersAreLoginsWithSpacesAndAtSignsAndAnUnknownOneRefusesEverything(t *testing.T) {
	a := newAgreeEnv(t)
	a.share(twoApproversPlan)
	a.srv.settings["Confirmers"] = " @alice ,@carol, "
	if w := a.agree("bot-alice", a.press(a.card(cardOpts{}), pressOpts{user: "carol"}).Id, a.n); w.Code != http.StatusCreated {
		t.Fatalf("a login with an at sign: %d %s", w.Code, w.Body.String())
	}
	b := newAgreeEnv(t)
	b.share(twoApproversPlan)
	b.srv.settings["Confirmers"] = "alice, ghost"
	b.mustRefuse(b.agree("bot-alice", b.press(b.card(cardOpts{}), pressOpts{user: "alice"}).Id, b.n), 403, "ghost")
	b.mustRefuse(b.agree("bot-alice", b.press(b.card(cardOpts{}), pressOpts{user: "alice"}).Id, b.n), 403, "Confirmers")
}

func TestTheAgreementViewNamesTheConfirmers(t *testing.T) {
	a := newAgreeEnv(t)
	a.srv.settings["Confirmers"] = "alice"
	v := decode(t, a.do("GET", "/api/v1/playbooks/retire/agreement", "alice", nil))
	if c, _ := v["confirmers"].([]any); len(c) != 1 || c[0] != "alice" {
		t.Fatalf("confirmers: %v", v["confirmers"])
	}
}

// A lookup that fails for a reason other than "no such user" is a server error to be tried again, not a typo in the setting.
func TestAConfirmerLookupThatFailsIsAServerErrorNotAnUnknownLogin(t *testing.T) {
	a := newAgreeEnv(t)
	a.srv.settings["Confirmers"] = "alice"
	a.srv.failing = map[string]bool{"alice": true}
	rec := a.press(a.card(cardOpts{}), pressOpts{user: "alice"})
	w := a.agree("bot-alice", rec.Id, 1)
	if w.Code != http.StatusServiceUnavailable || strings.Contains(w.Body.String(), "does not know") || !strings.Contains(w.Body.String(), "try again") {
		t.Fatalf("a failing lookup: %d %s", w.Code, w.Body.String())
	}
	a.srv.failing = nil // the server is back: the same press agrees
	if w := a.agree("bot-alice", rec.Id, 1); w.Code != http.StatusCreated {
		t.Fatalf("after the retry: %d %s", w.Code, w.Body.String())
	}
}
