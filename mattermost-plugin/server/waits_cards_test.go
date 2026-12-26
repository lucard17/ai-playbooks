package main

import (
	"net/http"
	"testing"
)

// D74: the waits of the viewer hold the cards that belong to no step: a re-agreement, an order of a cancel or an archive, a standing agreement, a
// grant and the agreement of a version from git. A card is listed for an account that is among the addressees it was drawn for, read from the
// stored rows; the runs that wait for a step or a go are listed as before.

// ofKind is the rows of a waits list whose kind is `kind`.
func ofKind(list []map[string]any, kind string) []map[string]any {
	var out []map[string]any
	for _, m := range list {
		if m["expects"] == kind {
			out = append(out, m)
		}
	}
	return out
}

func TestWaitsMeAReagreementCardWaitsForTheAddresseesOfItsVersionOnly(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.running()
	now := c.now.Unix()
	if err := c.p.store.AddReagree(Reagree{Card: "reagree-1", Run: id, Version: 1, Digest: "d", Requester: "pbot", At: now - 60, ExpiresAt: now + 3600}); err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{"alice", "carol"} {
		rows := ofKind(c.waits(user), ExpectReagree)
		if len(rows) != 1 || rows[0]["id"] != id || rows[0]["card"] != "reagree-1" || rows[0]["expects_since"].(float64) != float64(now-60) {
			t.Fatalf("%s waits for the re-agreement: %v", user, rows)
		}
	}
	for _, user := range []string{"mallory", "bot-alice"} {
		if rows := ofKind(c.waits(user), ExpectReagree); len(rows) != 0 {
			t.Fatalf("the re-agreement is not %s's: %v", user, rows)
		}
	}
	if err := c.p.store.FinishReagree("reagree-1", now); err != nil {
		t.Fatal(err)
	}
	if rows := ofKind(c.waits("alice"), ExpectReagree); len(rows) != 0 {
		t.Fatalf("a card that was pressed is not waited for: %v", rows)
	}
}

func TestWaitsMeACancelOrderWaitsForTheApproversAndTheAskerAndAnArchiveOrderForTheApprovers(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.running()
	now := c.now.Unix()
	if err := c.p.store.AddOrder(Order{Card: "cancel-1", Kind: OrderCancel, Target: id, Why: "w", By: "mallory", At: now - 30, ExpiresAt: now + 3600}); err != nil {
		t.Fatal(err)
	}
	if err := c.p.store.AddOrder(Order{Card: "archive-1", Kind: OrderArchive, Target: "roll", By: "alice", At: now - 20, ExpiresAt: now + 3600}); err != nil {
		t.Fatal(err)
	}
	byCard := func(user string) map[string]map[string]any {
		out := map[string]map[string]any{}
		for _, r := range ofKind(c.waits(user), ExpectOrder) {
			out[r["card"].(string)] = r
		}
		return out
	}
	carol := byCard("carol")
	if len(carol) != 2 || carol["cancel-1"]["id"] != id || carol["cancel-1"]["expects_what"] != OrderCancel || carol["archive-1"]["expects_what"] != OrderArchive || carol["archive-1"]["playbook"] != "roll" {
		t.Fatalf("an approver waits for both cards: %v", carol)
	}
	if m := byCard("mallory"); len(m) != 1 || m["cancel-1"] == nil {
		t.Fatalf("the asker of a cancel waits for her card and not for the archive of a playbook she is not an approver of: %v", m)
	}
	if m := byCard("bot-alice"); len(m) != 0 {
		t.Fatalf("a bot waits for no card: %v", m)
	}
}

func TestWaitsMeAStandingCardWaitsForTheApproversOfThePlaybook(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	now := c.now.Unix()
	if err := c.p.store.AddStandingCard(StandingCard{Card: "stand-1", Playbook: "roll", Digest: "d", State: "on", Thread: "t", Channel: "ch", At: now - 10}); err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{"alice", "carol"} {
		rows := ofKind(c.waits(user), ExpectStanding)
		if len(rows) != 1 || rows[0]["card"] != "stand-1" || rows[0]["playbook"] != "roll" || rows[0]["expects_what"] != "on" {
			t.Fatalf("%s waits for the standing card: %v", user, rows)
		}
	}
	if rows := ofKind(c.waits("mallory"), ExpectStanding); len(rows) != 0 {
		t.Fatalf("a stranger waits for none: %v", rows)
	}
}

func TestWaitsMeAGrantCardWaitsForTheConfirmersOfTheServer(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	c.srv.settings["Confirmers"] = "alice,carol"
	now := c.now.Unix()
	if err := c.p.store.AddGrantCard(GrantCard{Card: "grant-1", GrantID: 1, Role: "builder", Kind: "folder", Value: "ops", State: "off", Thread: "t", Channel: "ch", At: now - 5}); err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{"alice", "carol"} {
		rows := ofKind(c.waits(user), ExpectGrant)
		if len(rows) != 1 || rows[0]["card"] != "grant-1" || rows[0]["expects_what"] != "off builder folder:ops" {
			t.Fatalf("%s waits for the grant card: %v", user, rows)
		}
	}
	if rows := ofKind(c.waits("mallory"), ExpectGrant); len(rows) != 0 {
		t.Fatalf("a stranger waits for none: %v", rows)
	}
}

func TestWaitsMeTheAgreementOfAVersionFromGitWaitsForItsApprovers(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	vs, _ := c.p.store.Versions("roll")
	// the version is agreed: its card, if it had one, waits for no one
	if err := c.p.store.SetVersionCard("roll", len(vs), "agree-1"); err != nil {
		t.Fatal(err)
	}
	if rows := ofKind(c.waits("alice"), ExpectAgree); len(rows) != 0 {
		t.Fatalf("an agreed version waits for nothing: %v", rows)
	}
	v2 := c.p.store
	if _, _, err := v2.AddVersion(Version{Playbook: "roll", Text: vs[len(vs)-1].Text + "\n<!-- v2 -->", SharedBy: "bot-alice", SharedAt: c.now.Unix()}, func(string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	vs, _ = c.p.store.Versions("roll")
	if err := c.p.store.SetVersionCard("roll", len(vs), "agree-2"); err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{"alice", "carol"} {
		rows := ofKind(c.waits(user), ExpectAgree)
		if len(rows) != 1 || rows[0]["card"] != "agree-2" || rows[0]["playbook"] != "roll" || rows[0]["version"] != float64(len(vs)) {
			t.Fatalf("%s waits for the agreement: %v", user, rows)
		}
	}
	if rows := ofKind(c.waits("mallory"), ExpectAgree); len(rows) != 0 {
		t.Fatalf("a stranger waits for none: %v", rows)
	}
}

func TestMayCancelIsTrueOnlyForWhoMayOrderTheCard(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	id := c.running()
	one := func(user string) bool {
		w := c.do("GET", "/api/v1/runs/"+id, user, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", user, w.Code, w.Body.String())
		}
		v, ok := decode(t, w)["may_cancel"].(bool)
		if !ok {
			t.Fatalf("may_cancel is a bool in the run's JSON: %s", w.Body.String())
		}
		return v
	}
	inList := func(user string) bool {
		for _, m := range decodeList(t, c.do("GET", "/api/v1/runs?limit=20&offset=0", user, nil)) {
			if m["id"] == id {
				return m["may_cancel"].(bool)
			}
		}
		t.Fatalf("the run is not in the list of %s", user)
		return false
	}
	for user, want := range map[string]bool{"alice": true, "carol": true, "mallory": false, "bot-alice": false} {
		if got := one(user); got != want {
			t.Errorf("run page, %s: may_cancel %v, want %v", user, got, want)
		}
		if got := inList(user); got != want {
			t.Errorf("runs list, %s: may_cancel %v, want %v", user, got, want)
		}
	}
	// a run that is over takes no cancel
	if _, _, err := c.p.store.Transit(id, "", c.now.Unix(), func(tc TransitCtx) (Transition, error) {
		next := tc.Run
		next.Phase = PhaseCancelled
		return Transition{Next: &next}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if one("alice") {
		t.Error("a run that is over may not be asked to cancel")
	}
}

// ── review of D74: the cards expire, the right people, no N+1, the archived, the playbook asked for ─────────────────────────

func TestWaitsMeACardThatLapsedWaitsForNoOne(t *testing.T) {
	c := newClkEnv(t)
	c.shareConcept("", "")
	c.srv.settings["Confirmers"] = "alice,carol"
	now := c.now.Unix()
	life := int64(c.p.cardTTL())
	st := func(card string, at int64) {
		if err := c.p.store.AddStandingCard(StandingCard{Card: card, Playbook: "roll", Digest: "d", State: "on", Thread: "t", Channel: "ch", At: at}); err != nil {
			t.Fatal(err)
		}
	}
	st("stand-old", now-life-5)
	st("stand-new", now-life+60)
	for _, card := range []string{"grant-old", "grant-new"} {
		at := now - life - 5
		if card == "grant-new" {
			at = now - life + 60
		}
		if err := c.p.store.AddGrantCard(GrantCard{Card: card, GrantID: 1, Role: "builder", Kind: "names", Value: "roll", State: "on", Thread: "t", Channel: "ch", At: at}); err != nil {
			t.Fatal(err)
		}
	}
	// a withdraw card lives as long as the term of the grant it withdraws (here the grant is not stored: the longest life a card has)
	if err := c.p.store.AddGrantCard(GrantCard{Card: "grant-off", GrantID: 9, Role: "builder", Kind: "names", Value: "roll", State: "off", Thread: "t", Channel: "ch", At: now - life - 5}); err != nil {
		t.Fatal(err)
	}
	cards := func(kind string) []string {
		var out []string
		for _, r := range ofKind(c.waits("alice"), kind) {
			out = append(out, r["card"].(string))
		}
		return out
	}
	if got := cards(ExpectStanding); len(got) != 1 || got[0] != "stand-new" {
		t.Fatalf("a standing card past its life is not waited for: %v", got)
	}
	if got := cards(ExpectGrant); len(got) != 2 {
		t.Fatalf("the grant card that is fresh and the withdraw card that lives longer: %v", got)
	}
	for _, g := range cards(ExpectGrant) {
		if g == "grant-old" {
			t.Fatalf("a grant consent card past its life is not waited for: %v", g)
		}
	}
	// the agreement card of a version from git lives as long as the agreement card does
	vs, _ := c.p.store.Versions("roll")
	if _, _, err := c.p.store.AddVersion(Version{Playbook: "roll", Text: vs[len(vs)-1].Text + "\n<!-- v2 -->", SharedBy: "bot-alice", SharedAt: now - life - 5}, anyone); err != nil {
		t.Fatal(err)
	}
	vs, _ = c.p.store.Versions("roll")
	if err := c.p.store.SetVersionCard("roll", len(vs), "agree-old"); err != nil {
		t.Fatal(err)
	}
	if got := cards(ExpectAgree); len(got) != 0 {
		t.Fatalf("an agreement card past its life is not waited for: %v", got)
	}
}

func TestWaitsMeAConsentCardOfAGrantIsOnlyForWhoMayGiveItAndTheWithdrawCardForEveryConfirmer(t *testing.T) {
	c := newClkEnv(t)
	c.shareConcept("", "")
	c.srv.settings["Confirmers"] = "alice,carol,mallory"
	now := c.now.Unix()
	for _, g := range []GrantCard{{Card: "grant-on", GrantID: 0, Role: "builder", Kind: "names", Value: "roll", State: "on", Thread: "t", Channel: "ch", At: now - 5},
		{Card: "grant-off", GrantID: 1, Role: "builder", Kind: "names", Value: "roll", State: "off", Thread: "t", Channel: "ch", At: now - 5}} {
		if err := c.p.store.AddGrantCard(g); err != nil {
			t.Fatal(err)
		}
	}
	cards := func(user string) map[string]bool {
		out := map[string]bool{}
		for _, r := range ofKind(c.waits(user), ExpectGrant) {
			out[r["card"].(string)] = true
		}
		return out
	}
	if m := cards("alice"); !m["grant-on"] || !m["grant-off"] {
		t.Fatalf("an approver who is a confirmer waits for both: %v", m)
	}
	if m := cards("mallory"); m["grant-on"] || !m["grant-off"] {
		t.Fatalf("a confirmer who approves nothing may withdraw, not give: %v", m)
	}
}

// versionsCounter counts the full reads of the versions of a playbook.
type versionsCounter struct {
	Store
	n int
}

func (v *versionsCounter) Versions(name string) ([]Version, error) {
	v.n++
	return v.Store.Versions(name)
}

func TestWaitsMeTheCardsAskForTheLatestVersionNumberInOneReadNotForEveryVersionText(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	now := c.now.Unix()
	for i := 0; i < 4; i++ {
		if err := c.p.store.AddStandingCard(StandingCard{Card: "stand-" + string(rune('a'+i)), Playbook: "roll", Digest: "d", State: "on", Thread: "t", Channel: "ch", At: now - 5}); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.p.store.AddOrder(Order{Card: "arch-1", Kind: OrderArchive, Target: "roll", By: "alice", At: now - 5, ExpiresAt: now + 3600}); err != nil {
		t.Fatal(err)
	}
	counter := &versionsCounter{Store: c.p.store}
	c.p.store = counter
	if rows := c.waits("alice"); len(ofKind(rows, ExpectStanding)) != 4 || len(ofKind(rows, ExpectOrder)) != 1 {
		t.Fatalf("the cards are listed: %v", rows)
	}
	if counter.n != 0 {
		t.Fatalf("the waits read the text of every version %d times to learn the number of the latest", counter.n)
	}
}

func TestLatestVersionsIsOneNumberForEachPlaybook(t *testing.T) {
	latestContract(t, NewMemoryStore())
}

func latestContract(t *testing.T, s Store) {
	t.Helper()
	for _, v := range []Version{{Playbook: "one", Text: "a", TextSHA: "a", SharedBy: "u"}, {Playbook: "one", Text: "b", TextSHA: "b", SharedBy: "u"}, {Playbook: "two", Text: "c", TextSHA: "c", SharedBy: "u"}} {
		if _, _, err := s.AddVersion(v, anyone); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.LatestVersions()
	if err != nil || len(got) != 2 || got["one"] != 2 || got["two"] != 1 {
		t.Fatalf("%v %v", got, err)
	}
}

func TestWaitsMeTheCardsOfAnArchivedPlaybookAreNotWaitedFor(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	now := c.now.Unix()
	if err := c.p.store.AddStandingCard(StandingCard{Card: "stand-1", Playbook: "roll", Digest: "d", State: "on", Thread: "t", Channel: "ch", At: now - 5}); err != nil {
		t.Fatal(err)
	}
	if len(ofKind(c.waits("alice"), ExpectStanding)) != 1 {
		t.Fatal("the card waits while the playbook is not archived")
	}
	if err := c.p.store.SetArchived(ArchiveAct{Playbook: "roll", On: true, At: now, By: "alice", Record: "rec-1", Card: "arch-card", PressAt: now}); err != nil {
		t.Fatal(err)
	}
	if rows := ofKind(c.waits("alice"), ExpectStanding); len(rows) != 0 {
		t.Fatalf("an archived playbook takes no standing agreement: %v", rows)
	}
}

func TestWaitsMeOnlyOfThePlaybookAskedFor(t *testing.T) {
	c := newClkEnv(t)
	c.shareTwo("", "", "")
	now := c.now.Unix()
	id := c.running()
	if err := c.p.store.AddStandingCard(StandingCard{Card: "stand-1", Playbook: "roll", Digest: "d", State: "on", Thread: "t", Channel: "ch", At: now - 5}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.p.store.AddVersion(Version{Playbook: "other", Text: "x", SharedBy: "bot-alice"}, anyone); err != nil {
		t.Fatal(err)
	}
	get := func(q string) []map[string]any {
		w := c.do("GET", "/api/v1/runs?waits=me"+q, "bot-alice", nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", q, w.Code, w.Body.String())
		}
		return decodeList(t, w)
	}
	if rows := get(""); len(rows) != 1 || rows[0]["id"] != id {
		t.Fatalf("all of them: %v", rows)
	}
	if rows := get("&playbook=roll"); len(rows) != 1 {
		t.Fatalf("the playbook asked for: %v", rows)
	}
	if rows := get("&playbook=other"); len(rows) != 0 {
		t.Fatalf("none of another playbook: %v", rows)
	}
	for _, q := range []string{"&playbook=Bad_Name", "&playbook=a&playbook=b"} {
		if w := c.do("GET", "/api/v1/runs?waits=me"+q, "alice", nil); w.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d", q, w.Code)
		}
	}
	if rows := ofKind(func() []map[string]any {
		w := c.do("GET", "/api/v1/runs?waits=me&playbook=roll", "alice", nil)
		return decodeList(t, w)
	}(), ExpectStanding); len(rows) != 1 {
		t.Fatalf("a card of the playbook is listed: %v", rows)
	}
	if rows := ofKind(func() []map[string]any {
		return decodeList(t, c.do("GET", "/api/v1/runs?waits=me&playbook=other", "alice", nil))
	}(), ExpectStanding); len(rows) != 0 {
		t.Fatalf("a card of another playbook is not: %v", rows)
	}
}
