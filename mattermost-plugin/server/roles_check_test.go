package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// D89: a bot asks the plugin whether the authority check of a playbook would accept a list of role names, because a machine's
// ai-most may not know a role whose bot is on the chat server.

type roleCheckAnswer struct {
	Playbook string `json:"playbook"`
	Roles    []struct {
		Name   string `json:"name"`
		Known  bool   `json:"known"`
		Reason string `json:"reason"`
	} `json:"roles"`
}

func roleCheck(t *testing.T, e *trigEnv, name, user, names string) (*roleCheckAnswer, int, string) {
	t.Helper()
	path := "/api/v1/playbooks/" + name + "/roles"
	if names != "" {
		path += "?names=" + names
	}
	w := e.do("GET", path, user, nil)
	var out roleCheckAnswer
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("not JSON: %s", w.Body.String())
		}
	}
	return &out, w.Code, w.Body.String()
}

func TestTheRoleCheckRouteSaysWhetherTheAuthorityCheckAcceptsEachName(t *testing.T) {
	e := newTrigEnv(t)
	e.shareConcept("", "")
	// the bot of the role builder belongs to alice (the owner of roll); bob-builder is a bot of another owner
	e.srv.users["id-zed-builder"] = "zed-builder"
	botOwners["id-zed-builder"] = "alice"
	e.srv.bots = append(e.srv.bots, "zed-builder")
	t.Cleanup(func() { delete(botOwners, "id-zed-builder") })

	got, code, body := roleCheck(t, e, "roll", "bot-alice", "builder,ghost,carol,bob-builder,alice-builder")
	if code != http.StatusOK {
		t.Fatalf("the check of the owner's bot: %d %s", code, body)
	}
	if got.Playbook != "roll" || len(got.Roles) != 5 {
		t.Fatalf("the answer names the playbook and each name in order: %s", body)
	}
	want := []struct {
		name, reason string
		known        bool
	}{
		{"builder", "", true},               // the bot of the role builder, of the playbook's owner
		{"ghost", "no such account", false}, // no account at all
		{"carol", "a person", false},        // a person account
		{"bob-builder", "a bot of another owner", false},
		{"alice-builder", "", true}, // the owner's bot of exactly that login
	}
	for i, w := range want {
		r := got.Roles[i]
		if r.Name != w.name || r.Known != w.known || r.Reason != w.reason {
			t.Fatalf("name %q: got %+v, want known %v reason %q", w.name, r, w.known, w.reason)
		}
	}

	// the same access rule as the other bot reads of a playbook: a person and a stranger learn nothing
	for _, user := range []string{"alice", "carol", "bot-bob", "nobody"} {
		_, code, body := roleCheck(t, e, "roll", user, "builder")
		if code != http.StatusForbidden || strings.Contains(body, "builder") || strings.Contains(body, "roles") {
			t.Fatalf("%s asks about roll: %d %s", user, code, body)
		}
	}
	// a new playbook is resolved against the calling bot's owner
	got, code, body = roleCheck(t, e, "fresh", "bot-alice", "builder")
	if code != http.StatusOK || len(got.Roles) != 1 || !got.Roles[0].Known {
		t.Fatalf("a new playbook of alice's bot: %d %s", code, body)
	}
	got, code, body = roleCheck(t, e, "fresh", "bot-bob", "builder")
	if code != http.StatusOK || len(got.Roles) != 1 || got.Roles[0].Known || got.Roles[0].Reason != "no such account" {
		t.Fatalf("a new playbook of bob's bot has no builder of its own: %d %s", code, body)
	}
	// the bot of the owner may ask for its other bot too
	got, code, body = roleCheck(t, e, "roll", "bot-alice2", "builder")
	if code != http.StatusOK || !got.Roles[0].Known {
		t.Fatalf("the owner's other bot: %d %s", code, body)
	}
}

func TestTheRoleCheckRouteAnswers503WhenALookupFails(t *testing.T) {
	e := newTrigEnv(t)
	e.shareConcept("", "")
	e.srv.users["id-zed-builder"] = "zed-builder"
	botOwners["id-zed-builder"] = "alice"
	e.srv.bots = append(e.srv.bots, "zed-builder")
	t.Cleanup(func() { delete(botOwners, "id-zed-builder") })
	// the bot list fails
	e.srv.botListErr = true
	if _, code, body := roleCheck(t, e, "roll", "bot-alice", "builder"); code != http.StatusServiceUnavailable {
		t.Fatalf("the bot list fails: %d %s", code, body)
	}
	e.srv.botListErr = false
	// an account lookup fails
	e.srv.failing = map[string]bool{"carol": true}
	if _, code, body := roleCheck(t, e, "roll", "bot-alice", "carol"); code != http.StatusServiceUnavailable {
		t.Fatalf("an account lookup fails: %d %s", code, body)
	}
	e.srv.failing = nil
	// the bot of the caller cannot be read
	e.srv.botGetErr = map[string]bool{"bot-alice": true}
	if _, code, body := roleCheck(t, e, "roll", "bot-alice", "zed-builder"); code != http.StatusServiceUnavailable {
		t.Fatalf("the caller's bot fails: %d %s", code, body)
	}
	// the bot of an account named in the list cannot be read
	e.srv.botGetErr = map[string]bool{"carol": true}
	if _, code, body := roleCheck(t, e, "roll", "bot-alice", "carol"); code != http.StatusServiceUnavailable {
		t.Fatalf("a named account's bot fails: %d %s", code, body)
	}
	e.srv.botGetErr = nil
}

func TestTheRoleCheckRouteAnswers503OnATransientGetBotFailureAndThenRecovers(t *testing.T) {
	e := newTrigEnv(t)
	e.shareConcept("", "")
	// the owner's bot lookup fails once after the caller's own check passed: 503, not 403
	e.srv.botGetOnce = map[string]bool{"bot-alice": true}
	if _, code, body := roleCheck(t, e, "roll", "bot-alice2", "ghost"); code != http.StatusServiceUnavailable {
		t.Fatalf("the owner's bot fails once: %d %s", code, body)
	}
	if _, code, body := roleCheck(t, e, "roll", "bot-alice2", "ghost"); code != http.StatusOK {
		t.Fatalf("the next call recovers: %d %s", code, body)
	}
	// a bot of another owner: a failed lookup is not taken as its owner nor as known
	e.srv.botGetOnce = map[string]bool{"bot-bob": true}
	if _, code, body := roleCheck(t, e, "roll", "bot-alice", "bob-builder"); code != http.StatusServiceUnavailable {
		t.Fatalf("another owner's bot fails once: %d %s", code, body)
	}
	e.srv.botGetOnce = nil
	got, code, body := roleCheck(t, e, "roll", "bot-alice", "bob-builder")
	if code != http.StatusOK || len(got.Roles) != 1 || got.Roles[0].Known || got.Roles[0].Reason != "a bot of another owner" {
		t.Fatalf("after the recovery the bot of another owner is still refused: %d %s", code, body)
	}
	// a person's bot lookup fails once: 503, then a person
	e.srv.botGetOnce = map[string]bool{"carol": true}
	if _, code, body := roleCheck(t, e, "roll", "bot-alice", "carol"); code != http.StatusServiceUnavailable {
		t.Fatalf("a person's bot lookup fails once: %d %s", code, body)
	}
	e.srv.botGetOnce = nil
	got, code, body = roleCheck(t, e, "roll", "bot-alice", "carol")
	if code != http.StatusOK || len(got.Roles) != 1 || got.Roles[0].Known || got.Roles[0].Reason != "a person" {
		t.Fatalf("after the recovery the person is still a person: %d %s", code, body)
	}
}

func TestTheRoleCheckRouteRefusesABadListAndABadName(t *testing.T) {
	e := newTrigEnv(t)
	e.shareConcept("", "")
	if _, code, body := roleCheck(t, e, "bad_name", "bot-alice", "builder"); code != http.StatusBadRequest {
		t.Fatalf("a bad playbook name: %d %s", code, body)
	}
	if _, code, body := roleCheck(t, e, "roll", "bot-alice", ""); code != http.StatusBadRequest {
		t.Fatalf("no names: %d %s", code, body)
	}
	many := make([]string, 51)
	for i := range many {
		many[i] = fmt.Sprintf("role%d", i)
	}
	if _, code, body := roleCheck(t, e, "roll", "bot-alice", strings.Join(many, ",")); code != http.StatusBadRequest {
		t.Fatalf("more than 50 names: %d %s", code, body)
	}
	if _, code, body := roleCheck(t, e, "roll", "bot-alice", "builder,,"); code != http.StatusBadRequest {
		t.Fatalf("an empty name: %d %s", code, body)
	}
	if _, code, body := roleCheck(t, e, "roll", "bot-alice", strings.Repeat("a", 65)); code != http.StatusBadRequest {
		t.Fatalf("a name too long: %d %s", code, body)
	}
	// a name with a space (or another forbidden character) is not a role name
	if _, code, body := roleCheck(t, e, "roll", "bot-alice", url.QueryEscape("a b")); code != http.StatusBadRequest {
		t.Fatalf("a name with a space: %d %s", code, body)
	}
}
