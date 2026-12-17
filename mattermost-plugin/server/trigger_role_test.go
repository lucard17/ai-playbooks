package main

import (
	"net/http"
	"strings"
	"testing"
)

// A concept's `by:` names a ROLE (`builder`); the bot of that role is the account whose login is `<prefix>-builder` — the same
// resolution as the display of an actor and the authority of a mark (`actorBook.accounts`, Decision 39).
func roleEnv(t *testing.T, bots map[string]string, dead ...string) *trigEnv {
	e := newTrigEnv(t)
	e.by = "builder"
	for login, owner := range bots { // the bot of a login: its id is the one the bot list shows
		id := "id-" + login
		e.srv.users[id] = login
		botOwners[id] = owner
		e.srv.bots = append(e.srv.bots, login)
		t.Cleanup(func() { delete(botOwners, id) })
	}
	e.srv.deadBots = dead
	goodConcept(e, "")
	return e
}

func TestAutorunTheBotOfTheListedRoleMayAsk(t *testing.T) {
	e := roleEnv(t, map[string]string{"l17-builder": "alice"})
	w := e.request("id-l17-builder", okValues)
	if w.Code != http.StatusCreated {
		t.Fatalf("the bot of the role builder: %d %s", w.Code, w.Body.String())
	}
	if run := e.run(decode(t, w)["run"].(string)); run.Trigger != "autorun" || run.RequestedBy != "l17-builder" {
		t.Fatalf("%+v", run)
	}
}

func TestAutorunAnotherRolesBotMayNot(t *testing.T) {
	e := roleEnv(t, map[string]string{"l17-builder": "alice", "l17-deployer": "alice", "l17-alice-builder": "alice"})
	for _, user := range []string{"id-l17-deployer", "id-l17-alice-builder"} { // another role; the role alice-builder is not builder
		if w := e.request(user, okValues); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "no autorun block of roll lists in `by:`") {
			t.Errorf("%s: %d %s", user, w.Code, w.Body.String())
		}
	}
}

func TestAutorunTwoBotsOfTheRoleMayNot(t *testing.T) {
	e := roleEnv(t, map[string]string{"l17-builder": "alice", "sam-builder": "alice"})
	for _, user := range []string{"id-l17-builder", "id-sam-builder"} {
		if w := e.request(user, okValues); w.Code != http.StatusForbidden {
			t.Errorf("%s: a role that two bots fit is nobody's: %d %s", user, w.Code, w.Body.String())
		}
	}
}

func TestAutorunADeactivatedBotOfTheRoleMayNot(t *testing.T) {
	e := roleEnv(t, map[string]string{}, "l17-builder")
	e.srv.users["id-l17-builder"] = "l17-builder"
	botOwners["id-l17-builder"] = "alice"
	defer delete(botOwners, "id-l17-builder")
	if w := e.request("id-l17-builder", okValues); w.Code != http.StatusForbidden {
		t.Fatalf("a deactivated bot asked: %d %s", w.Code, w.Body.String())
	}
}

func TestAutorunTheBotOfARoleOfAnotherOwnerIsNotTheOwners(t *testing.T) {
	e := roleEnv(t, map[string]string{"sam-builder": "bob"}) // a bot of another owner is no bot of the role of the playbook's owner
	if w := e.request("id-sam-builder", okValues); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "lists in `by:` as a bot of the playbook's owner") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}
