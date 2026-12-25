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
	if _, _, err := v2.AddVersion(Version{Playbook: "roll", Text: vs[len(vs)-1].Text + "\n<!-- v2 -->", SharedBy: "bot-alice"}, func(string) bool { return true }); err != nil {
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
