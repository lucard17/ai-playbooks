package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// Grants of a set of playbooks (D64): the plugin orders the consent card (ask with the term ladder, or confirm) and the
// withdraw card in the thread; a press is checked on the server; the set is a snapshot of digests; a grant authorizes an
// autorun run, stands it when it ends, and is the mandate of a go: none run.

func (e *trigEnv) shareGrantConcept(name, headers string) string {
	e.t.Helper()
	return e.shareGrantRaw(name, fmt.Sprintf(rollConcept, headers, ""), "HOST=host-a\nTAG=v1\n")
}

func (e *trigEnv) shareGrantRaw(name, concept, values string) string {
	e.t.Helper()
	text, ok := Assemble(concept, values, nil, name)
	if !ok {
		e.t.Fatal("the concept does not assemble")
	}
	w := e.do("POST", "/api/v1/playbooks/"+name+"/versions", "bot-alice", map[string]any{"text": text, "structure": "{}",
		"files": []map[string]any{file("concept", "plans/"+name+"/playbook.md", concept), file("values", "runs/v.env", values)}})
	if w.Code != http.StatusCreated && w.Code != http.StatusOK {
		e.t.Fatalf("share %s: %d %s", name, w.Code, w.Body.String())
	}
	vs, _ := e.p.store.Versions(name)
	vi, err := e.p.verInfo(vs[len(vs)-1])
	if err != nil {
		e.t.Fatal(err)
	}
	return vi.conceptDigest
}

// setSourcePath gives the latest version of a shared playbook the folder of a git source (the memory store only).
func setSourcePath(e *trigEnv, name, p string) {
	ms, ok := e.p.store.(*MemoryStore)
	if !ok {
		e.t.Fatal("not a memory store")
	}
	ms.mu.Lock()
	defer ms.mu.Unlock()
	vs := ms.versions[name]
	for i := range vs {
		vs[i].SourcePath = p
	}
	ms.versions[name] = vs
}

func (e *trigEnv) orderGrant(body map[string]any) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.do("POST", "/api/v1/grants/card", "bot-alice", body)
}

func (e *trigEnv) answerGrantCard(id, user string, option int) {
	e.t.Helper()
	card := e.srv.posts[id]
	rec := e.press(card, pressOpts{user: user, kind: "answer", part: "1", option: option, requester: "pbot"})
	if e.inCard {
		e.p.MessageHasBeenUpdated(nil, card, nil)
	} else {
		e.p.MessageHasBeenPosted(nil, rec)
	}
}

func (e *trigEnv) pressGrantConfirm(id, user string) {
	e.t.Helper()
	o := e.cards.orders[id]
	card := e.srv.posts[id]
	line := o.Spec["commands"].([]string)[0]
	rec := e.press(card, pressOpts{user: user, requester: "pbot", id: o.ID, block: []any{line}})
	if e.inCard {
		e.p.MessageHasBeenUpdated(nil, card, nil)
	} else {
		e.p.MessageHasBeenPosted(nil, rec)
	}
}

func TestGrantCardByTagGivesTheRightOrdersWithdrawAndARunStartsUnderIt(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	e.srv.siteURL = "https://chat.example.test"
	base := time.Unix(1800000000, 0).UTC()
	e.p.clock = func() time.Time { return base }
	t.Cleanup(func() { e.p.clock = nil })
	digest := e.shareGrantConcept("roll", "tags: incident")
	w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "12h", "thread": starterThread})
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	m := decode(t, w)
	cardID := m["card"].(string)
	o := e.cards.orders[cardID]
	if o.Kind != "ask" || !strings.HasPrefix(o.Q, "ask-") {
		t.Fatalf("an ask card: %+v", o)
	}
	setDigest := m["set_digest"].(string)
	if len(setDigest) != 64 {
		t.Fatalf("set digest: %q", setDigest)
	}
	parts := o.Spec["parts"].([]any)
	part := parts[0].(map[string]any)
	labels := anyStrings(part["options"])
	if strings.Join(labels, ",") != "30m,1h,2h,4h,8h,12h" || part["rec"] != len(labels) {
		t.Fatalf("options %v rec %v", labels, part["rec"])
	}
	if !strings.Contains(o.Spec["context"].(string), grantLine("alice-builder", "tag", "incident", "12h", setDigest)) {
		t.Fatalf("context: %v", o.Spec["context"])
	}
	if !strings.Contains(part["text"].(string), "roll ("+digest[:8]+")") || !strings.Contains(part["text"].(string), "roll a release") {
		t.Fatalf("the card names the set: %v", part["text"])
	}
	items, _ := m["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["playbook"] != "roll" || items[0].(map[string]any)["digest"] != digest {
		t.Fatalf("items: %v", m["items"])
	}
	e.answerGrantCard(cardID, "alice", 3) // 2h
	gs, _ := e.p.store.Grants("alice-builder")
	if len(gs) != 1 || gs[0].ID == 0 || gs[0].Role != "alice-builder" || gs[0].Kind != "tag" || gs[0].Value != "incident" ||
		gs[0].GivenBy != "alice" || gs[0].TermSecs != 7200 || gs[0].Until != base.Unix()+7200 || gs[0].Term != "2h" ||
		len(gs[0].Items) != 1 || gs[0].Items[0].Digest != digest {
		t.Fatalf("grant: %+v", gs)
	}
	sid := gs[0].ID
	if len(e.cards.order) != 2 {
		t.Fatalf("a withdraw card follows: %v", e.cards.order)
	}
	wid := e.cards.order[1]
	wo := e.cards.orders[wid]
	if wo.Kind != "ask" || !strings.HasPrefix(wo.Q, "ask-") || len(wo.Q) > 40 {
		t.Fatalf("the withdraw card is an ask card: %+v", wo)
	}
	if got := wo.Spec["context"].(string); !strings.Contains(got, withdrawGrantLine("alice-builder", "tag", "incident", sid)) ||
		!strings.Contains(got, "Withdraw the grant of role alice-builder for tag:incident?") {
		t.Fatalf("withdraw card context: %q", got)
	}
	wpart := wo.Spec["parts"].([]any)[0].(map[string]any)
	if wpart["title"] != "Withdraw the grant of role alice-builder for tag:incident?" {
		t.Fatalf("withdraw card title: %v", wpart["title"])
	}
	if got := anyStrings(wpart["options"]); strings.Join(got, ",") != "keep the grant,withdraw the grant now" || wpart["rec"] != 1 {
		t.Fatalf("withdraw card options %v rec %v", got, wpart["rec"])
	}
	if got := anyStrings(wpart["explain"]); len(got) != 2 || !strings.Contains(got[0], "keeps the right until the term ends") || !strings.Contains(got[1], "stand at the next mark") {
		t.Fatalf("withdraw card explain: %v", got)
	}
	if text, _ := wpart["text"].(string); !strings.Contains(text, "given the right by @alice") || !strings.Contains(text, "roll ("+digest[:8]+")") {
		t.Fatalf("withdraw card text: %q", text)
	}
	if wo.Spec["ttl"] != 7200 && wo.Spec["ttl"] != int64(7200) {
		t.Fatalf("withdraw card ttl: %v", wo.Spec["ttl"])
	}
	cards, _ := e.p.store.GrantCards("alice-builder", "tag", "incident")
	if len(cards) != 1 || cards[0].Card != wid || cards[0].State != "off" {
		t.Fatalf("card rows: %+v", cards)
	}
	if !e.said("The right of role alice-builder") || !e.said("is given by @alice") || !e.said("https://chat.example.test/plug/ai-playbooks/grant/") {
		t.Fatalf("the thread says the grant is given with its page: %v", e.srv.sent)
	}
	// a run of the role is authorized by the grant and remembers it
	runID := e.requested("bot-alice", okValues)
	r := e.run(runID)
	if r.GrantID != sid || r.StandingID != 0 || r.Phase != PhaseRequested {
		t.Fatalf("the run under the grant: %+v", r)
	}
	v := decode(t, e.do("GET", "/api/v1/runs/"+runID, "bob", nil))
	if v["grant_id"] != float64(sid) || v["standing_id"] != nil {
		t.Fatalf("the run page names the grant: %v", v)
	}
	// the list and the page of the grant
	list := grantListOf(t, e.do("GET", "/api/v1/grants?role=alice-builder", "bob", nil))
	if len(list) != 1 || list[0]["id"] != float64(sid) || list[0]["state"] != "active" || list[0]["kind"] != "tag" {
		t.Fatalf("grants list: %v", list)
	}
	gv := decode(t, e.do("GET", fmt.Sprintf("/api/v1/grants/%d", sid), "bob", nil))
	gitems, _ := gv["items"].([]any)
	runs, _ := gv["runs"].([]any)
	if gv["id"] != float64(sid) || gv["role"] != "alice-builder" || gv["given_by"] != "alice" || gv["term"] != "2h" ||
		gv["state"] != "active" || len(gitems) != 1 || !strings.Contains(gitems[0].(map[string]any)["playbook_link"].(string), "/plug/ai-playbooks/roll") ||
		len(runs) != 1 || runs[0].(map[string]any)["id"] != runID {
		t.Fatalf("grant page: %v", gv)
	}
	if w := e.do("GET", "/api/v1/grants/999999", "bob", nil); w.Code != http.StatusNotFound {
		t.Fatalf("unknown grant: %d", w.Code)
	}
	if w := e.do("GET", "/api/v1/grants/abc", "bob", nil); w.Code != http.StatusBadRequest {
		t.Fatalf("bad grant id: %d", w.Code)
	}
	// the withdraw card takes the grant away: the next request is refused, naming the card to ask for
	e.answerGrantCard(wid, "carol", 2)
	gs, _ = e.p.store.Grants("alice-builder")
	if len(gs) != 1 || gs[0].WithdrawnAt == 0 || gs[0].WithdrawnWhy != "withdrawn on the card of carol" {
		t.Fatalf("withdrawn: %+v", gs)
	}
	if !e.said("was withdrawn by @carol") {
		t.Fatalf("the thread says it was withdrawn: %v", e.srv.sent)
	}
	if cards, _ := e.p.store.GrantCards("alice-builder", "tag", "incident"); len(cards) != 0 {
		t.Fatalf("cards of the selector are done: %+v", cards)
	}
	if w := e.request("bot-alice", okValues); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "no current standing agreement") ||
		!strings.Contains(w.Body.String(), "grant-ask") {
		t.Fatalf("a withdrawn grant authorizes nothing: %d %s", w.Code, w.Body.String())
	}
}

func grantListOf(t *testing.T, w *httptest.ResponseRecorder) []map[string]any {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	var out []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("not a JSON list: %s", w.Body.String())
	}
	return out
}

func TestGrantConfirmCardForAShortTermAndOnlyARoleBotAsksAndOnlyAConfirmerPresses(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	e.shareGrantConcept("roll", "tags: incident")
	// a person, another role's bot and a wrong role are refused
	for name, w := range map[string]*httptest.ResponseRecorder{
		"a person":         e.do("POST", "/api/v1/grants/card", "alice", map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "30m", "thread": starterThread}),
		"another bot":      e.do("POST", "/api/v1/grants/card", "bot-bob", map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "30m", "thread": starterThread}),
		"wrong role":       e.orderGrant(map[string]any{"state": "on", "role": "alice-ops", "kind": "tag", "value": "incident", "term": "30m", "thread": starterThread}),
		"bad term":         e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "1y", "thread": starterThread}),
		"bad kind":         e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "path", "value": "incident", "term": "30m", "thread": starterThread}),
		"no such playbook": e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "nothing", "term": "30m", "thread": starterThread}),
	} {
		if w.Code < 400 {
			t.Errorf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}
	w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "30m", "thread": starterThread})
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	cardID := decode(t, w)["card"].(string)
	o := e.cards.orders[cardID]
	if o.Kind != "" {
		t.Fatalf("a short term is asked on a confirmation card: %+v", o)
	}
	// a non-confirmer and a bot give nothing
	e.pressGrantConfirm(cardID, "mallory")
	if gs, _ := e.p.store.Grants("alice-builder"); len(gs) != 0 {
		t.Fatalf("a stranger gave a grant: %+v", gs)
	}
	// a second card for the same selector is refused while the first one is open? (no active grant yet: allowed; the old card is closed on consent)
	e.pressGrantConfirm(cardID, "carol")
	gs, _ := e.p.store.Grants("alice-builder")
	if len(gs) != 1 || gs[0].TermSecs != 1800 || gs[0].GivenBy != "carol" || gs[0].Kind != "tag" || gs[0].Value != "incident" {
		t.Fatalf("grant by the short confirm card: %+v", gs)
	}
	// while it is active another card for the same selector is refused
	if w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "30m", "thread": starterThread}); w.Code != http.StatusConflict ||
		!strings.Contains(w.Body.String(), "already") {
		t.Fatalf("a second grant of the same selector: %d %s", w.Code, w.Body.String())
	}
}

func TestGrantSelectorsFolderTagAndNamesAndTheSnapshotFollowsAnEdit(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	share := e.shareGrantConcept
	d1 := share("web-1", "")
	share("web-2", "")
	share("other-1", "")
	setSourcePath(e, "web-1", "playbooks/web-1")
	setSourcePath(e, "web-2", "playbooks/web-2")
	setSourcePath(e, "other-1", "elsewhere/other-1")
	// a playbook without an autorun: block is not part of any set
	if w := e.do("POST", "/api/v1/playbooks/web-3/versions", "bot-alice", map[string]any{"text": planOf("roll the release"), "structure": "{}",
		"files": []map[string]any{file("plan", "plan.md", planOf("roll the release"))}}); w.Code != http.StatusCreated && w.Code != http.StatusOK {
		t.Fatalf("share web-3: %d %s", w.Code, w.Body.String())
	}
	setSourcePath(e, "web-3", "playbooks/web-3")
	// folder glob
	w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "folder", "value": "playbooks/web-*", "term": "1h", "thread": starterThread})
	if w.Code != http.StatusCreated {
		t.Fatalf("folder order: %d %s", w.Code, w.Body.String())
	}
	m := decode(t, w)
	items := m["items"].([]any)
	if len(items) != 2 || items[0].(map[string]any)["playbook"] != "web-1" || items[1].(map[string]any)["playbook"] != "web-2" {
		t.Fatalf("folder set: %v", m["items"])
	}
	// cancel that card without consenting: order another selector instead (cards of another selector do not close it)
	cardID := m["card"].(string)
	e.answerGrantCard(cardID, "alice", 2) // 1h -> full term (options 30m, 1h)
	gs, _ := e.p.store.Grants("alice-builder")
	if len(gs) != 1 || gs[0].Kind != "folder" || gs[0].Value != "playbooks/web-*" {
		t.Fatalf("folder grant: %+v", gs)
	}
	// names: canonical list (sorted), only the named playbooks
	w = e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "names", "value": "other-1, web-1", "term": "1h", "thread": starterThread})
	if w.Code != http.StatusCreated {
		t.Fatalf("names order: %d %s", w.Code, w.Body.String())
	}
	m = decode(t, w)
	if m["value"] != "other-1,web-1" || len(m["items"].([]any)) != 2 {
		t.Fatalf("names set: %v", m)
	}
	if w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "names", "value": "web-1,,web-2", "term": "1h", "thread": starterThread}); w.Code != http.StatusBadRequest {
		t.Fatalf("an empty name: %d %s", w.Code, w.Body.String())
	}
	// the snapshot: an edit of a concept takes that playbook out of the set; the other stays covered
	concept := fmt.Sprintf(rollConcept, "", "") + "\nA note.\n"
	text, _ := Assemble(concept, "HOST=host-a\nTAG=v1\n", nil, "web-1")
	if w := e.do("POST", "/api/v1/playbooks/web-1/versions", "bot-alice", map[string]any{"text": text, "structure": "{}",
		"files": []map[string]any{file("concept", "plans/web-1/playbook.md", concept), file("values", "runs/v.env", "HOST=host-a\nTAG=v1\n")}}); w.Code != http.StatusCreated && w.Code != http.StatusOK {
		t.Fatalf("edit web-1: %d %s", w.Code, w.Body.String())
	}
	// a request for web-1 (edited) is refused, for web-2 still covered
	old := e.name
	e.name = "web-1"
	if w := e.request("bot-alice", okValues); w.Code != http.StatusConflict {
		t.Fatalf("edited playbook still covered: %d %s", w.Code, w.Body.String())
	}
	e.name = "web-2"
	if w := e.request("bot-alice", okValues); w.Code != http.StatusCreated {
		t.Fatalf("the other playbook of the set: %d %s", w.Code, w.Body.String())
	}
	// a new playbook appearing after the grant is not covered
	share("web-4", "")
	setSourcePath(e, "web-4", "playbooks/web-4")
	e.name = "web-4"
	if w := e.request("bot-alice", okValues); w.Code != http.StatusConflict {
		t.Fatalf("a playbook that appeared after the grant is covered: %d %s", w.Code, w.Body.String())
	}
	e.name = old
	if d1 == "" {
		t.Fatal("no digest")
	}
}

func TestGrantCardWithAChangedSetIsClosedAndGivesNothing(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	share := e.shareGrantConcept
	share("roll", "tags: incident")
	w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "12h", "thread": starterThread})
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	cardID := decode(t, w)["card"].(string)
	// the concept is edited between the order and the press
	concept := fmt.Sprintf(rollConcept, "tags: incident", "") + "\nA note.\n"
	text, _ := Assemble(concept, "HOST=host-a\nTAG=v1\n", nil, "roll")
	if w := e.do("POST", "/api/v1/playbooks/roll/versions", "bot-alice", map[string]any{"text": text, "structure": "{}",
		"files": []map[string]any{file("concept", "plans/roll/playbook.md", concept), file("values", "runs/v.env", "HOST=host-a\nTAG=v1\n")}}); w.Code != http.StatusCreated && w.Code != http.StatusOK {
		t.Fatalf("edit: %d %s", w.Code, w.Body.String())
	}
	e.answerGrantCard(cardID, "alice", 2)
	if gs, _ := e.p.store.Grants("alice-builder"); len(gs) != 0 {
		t.Fatalf("a changed set gave a grant: %+v", gs)
	}
	if cards, _ := e.p.store.GrantCards("alice-builder", "", ""); len(cards) != 0 {
		t.Fatalf("the stale card is forgotten: %+v", cards)
	}
	if !e.said("The set of playbooks changed") {
		t.Fatalf("the thread says the set changed: %v", e.srv.sent)
	}
}

func TestGrantExpiresMidRunStandsAndTheMandateAndGoPressedNameTheGrant(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	base := time.Unix(1800000000, 0).UTC()
	e.p.clock = func() time.Time { return base }
	t.Cleanup(func() { e.p.clock = nil })
	concept := strings.Replace(fmt.Sprintf(rollConcept, "tags: incident", ""), "  limit:  3 per 1d\n", "  limit:  3 per 1d\n  go:     none\n", 1)
	e.shareGrantRaw("roll", concept, "HOST=host-a\nTAG=v1\n")
	order := func(term string) string {
		t.Helper()
		w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": term, "thread": starterThread})
		if w.Code != http.StatusCreated {
			t.Fatalf("order: %d %s", w.Code, w.Body.String())
		}
		return decode(t, w)["card"].(string)
	}
	cardID := order("2h")
	e.answerGrantCard(cardID, "alice", 3) // the whole term, 2h
	gs, _ := e.p.store.Grants("alice-builder")
	if len(gs) != 1 || gs[0].TermSecs != 7200 {
		t.Fatalf("grant: %+v", gs)
	}
	sid := gs[0].ID
	runID := e.requested("bot-alice", okValues)
	r := e.run(runID)
	if r.Phase != PhaseRunning || r.GrantID != sid || r.StandingID != 0 {
		t.Fatalf("the go: none run under the grant: %+v", r)
	}
	until := time.Unix(base.Unix()+7200, 0).UTC().Format("2006-01-02 15:04 UTC")
	wantWhy := fmt.Sprintf("no go card (autorun go: none): the grant #%d given by @alice (term 2h, until %s)", sid, until)
	evs, _ := e.p.store.RunEvents(runID)
	found := false
	for _, ev := range evs {
		if ev.Ev == "go-pressed" {
			found = true
			if ev.Why != wantWhy {
				t.Fatalf("go-pressed why: %q, want %q", ev.Why, wantWhy)
			}
		}
	}
	if !found {
		t.Fatalf("no go-pressed line: %v", evs)
	}
	when := time.Unix(base.Unix(), 0).UTC().Format("2006-01-02 15:04 UTC")
	wantCovered := fmt.Sprintf("the grant #%d to role alice-builder given by @alice at %s (term 2h, until %s) covers the command: ", sid, when, until)
	mcmd := url.QueryEscape("roll v2 on host-a")
	m := decode(t, e.do("GET", "/api/v1/mandate?role=alice-builder&command="+mcmd+"&run="+runID, "bob", nil))
	if m["ok"] != true || !strings.HasPrefix(fmt.Sprint(m["why"]), wantCovered) {
		t.Fatalf("the grant is the mandate: %v, want prefix %q", m, wantCovered)
	}
	// the term ends: the mark is refused, the run stands, and the mandate says why
	base = base.Add(2*time.Hour + time.Second)
	w := e.do("POST", "/api/v1/runs/"+runID+"/marks", "bot-alice", map[string]any{"ev": "start", "step": "0100-roll", "sid": "s1"})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "agreement-ended") || !strings.Contains(w.Body.String(), "the grant #") ||
		!strings.Contains(w.Body.String(), "has expired (term 2h)") {
		t.Fatalf("an expired grant refuses the mark: %d %s", w.Code, w.Body.String())
	}
	m = decode(t, e.do("GET", "/api/v1/mandate?role=alice-builder&command="+mcmd+"&run="+runID, "bob", nil))
	if m["ok"] != false || !strings.Contains(fmt.Sprint(m["why"]), "has expired (term 2h)") {
		t.Fatalf("the mandate after the term: %v", m)
	}
	// a person gives the right again: the mark of the run passes
	cardID = order("2h")
	e.answerGrantCard(cardID, "alice", 3)
	w = e.do("POST", "/api/v1/runs/"+runID+"/marks", "bot-alice", map[string]any{"ev": "start", "step": "0100-roll", "sid": "s1"})
	if w.Code != http.StatusOK {
		t.Fatalf("a grant given again lets the mark go: %d %s", w.Code, w.Body.String())
	}
}

func TestGrantCardPressNeedsAnUnchangedAskCardAndTheRightConfirmer(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	e.shareGrantConcept("roll", "tags: incident")
	w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "12h", "thread": starterThread})
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	cardID := decode(t, w)["card"].(string)
	card := e.srv.posts[cardID]
	spec, _ := card.GetProp("aimost_ask").(map[string]any)
	spec["parts"].([]any)[0].(map[string]any)["options"] = []any{"1y", "12h"}
	for _, who := range []string{"mallory", "carol"} {
		e.answerGrantCard(cardID, who, 2)
	}
	if gs, _ := e.p.store.Grants("alice-builder"); len(gs) != 0 {
		t.Fatalf("nothing given from a changed card or by a stranger: %+v", gs)
	}
	// a fresh card: a bot (not a person) gives nothing; a person who is not a confirmer gives nothing; a confirmer gives
	if w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "12h", "thread": starterThread}); w.Code != http.StatusCreated {
		t.Fatalf("order again: %d %s", w.Code, w.Body.String())
	}
	cardID = e.cards.order[len(e.cards.order)-1]
	card2 := e.srv.posts[cardID]
	rec := e.press(card2, pressOpts{user: "bot-alice", kind: "answer", part: "1", option: 2, requester: "pbot"})
	e.p.MessageHasBeenPosted(nil, rec)
	if gs, _ := e.p.store.Grants("alice-builder"); len(gs) != 0 {
		t.Fatalf("a bot gave a grant: %+v", gs)
	}
	e.answerGrantCard(cardID, "mallory", 2)
	if gs, _ := e.p.store.Grants("alice-builder"); len(gs) != 0 {
		t.Fatalf("a person who is not a confirmer gave a grant: %+v", gs)
	}
	e.answerGrantCard(cardID, "alice", 2)
	if gs, _ := e.p.store.Grants("alice-builder"); len(gs) != 1 || gs[0].TermSecs != 3600 {
		t.Fatalf("the confirmer gave the grant: %+v", gs)
	}
}

func TestGrantLinesVectors(t *testing.T) {
	raw, err := os.ReadFile("../../tests/vectors/grant-lines.json")
	if err != nil {
		t.Fatal(err)
	}
	var v []struct {
		Name      string `json:"name"`
		Kind      string `json:"kind"`
		Role      string `json:"role"`
		Selector  string `json:"selector"`
		Value     string `json:"value"`
		Term      string `json:"term"`
		SetDigest string `json:"set_digest"`
		GrantID   int64  `json:"grant_id"`
		Line      string `json:"line"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	if len(v) < 4 {
		t.Fatalf("too few vectors: %d", len(v))
	}
	for _, c := range v {
		var got string
		if c.Kind == "grant" {
			got = grantLine(c.Role, c.Selector, c.Value, c.Term, c.SetDigest)
		} else {
			got = withdrawGrantLine(c.Role, c.Selector, c.Value, c.GrantID)
		}
		if got != c.Line {
			t.Errorf("%s: got %q, want %q", c.Name, got, c.Line)
		}
	}
}

// D65: the withdraw card of a grant is an ask card — keep the grant (recommended) changes nothing, withdraw now takes it away.
func TestGrantWithdrawAskCardKeepsTheGrantOnOptionOne(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	e.shareGrantConcept("roll", "tags: incident")
	w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "12h", "thread": starterThread})
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	e.answerGrantCard(decode(t, w)["card"].(string), "alice", 3) // 2h
	gs, _ := e.p.store.Grants("alice-builder")
	if len(gs) != 1 {
		t.Fatalf("grant: %+v", gs)
	}
	sid := gs[0].ID
	if len(e.cards.order) != 2 {
		t.Fatalf("a withdraw card is ordered: %v", e.cards.order)
	}
	wid := e.cards.order[1]
	// a stranger and a bot cannot answer the withdraw card
	e.answerGrantCard(wid, "mallory", 1)
	rec := e.press(e.srv.posts[wid], pressOpts{user: "bot-alice", kind: "answer", part: "1", option: 1, requester: "pbot"})
	e.p.MessageHasBeenPosted(nil, rec)
	// carol keeps the grant: nothing changes and the card row is forgotten, the edge card is not closed
	e.answerGrantCard(wid, "carol", 1)
	gs, _ = e.p.store.Grants("alice-builder")
	if len(gs) != 1 || gs[0].WithdrawnAt != 0 || gs[0].GivenBy != "alice" {
		t.Fatalf("keep changed the grant: %+v", gs)
	}
	if !e.said(fmt.Sprintf("The right of role alice-builder to run playbooks tag:incident (#%d) is kept by @carol.", sid)) {
		t.Fatalf("the thread says it is kept: %v", e.srv.sent)
	}
	if cards, _ := e.p.store.GrantCards("alice-builder", "tag", "incident"); len(cards) != 0 {
		t.Fatalf("the keep row is forgotten: %+v", cards)
	}
	for _, c := range e.cards.closed {
		if c == wid {
			t.Fatalf("the answered withdraw card was closed: %v", e.cards.closed)
		}
	}
	// a fresh withdraw card still withdraws on option two
	w = e.orderGrant(map[string]any{"state": "off", "grant": sid, "thread": starterThread})
	if w.Code != http.StatusCreated {
		t.Fatalf("order off again: %d %s", w.Code, w.Body.String())
	}
	wid = decode(t, w)["card"].(string)
	e.answerGrantCard(wid, "carol", 2)
	gs, _ = e.p.store.Grants("alice-builder")
	if gs[0].WithdrawnAt == 0 || gs[0].WithdrawnWhy != "withdrawn on the card of carol" {
		t.Fatalf("withdrawn on option two: %+v", gs[0])
	}
}

// D65: the old confirmation card that withdraws a grant is still taken on its record.
func TestGrantOldConfirmWithdrawCardStillWithdraws(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	e.shareGrantConcept("roll", "tags: incident")
	w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "12h", "thread": starterThread})
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	e.answerGrantCard(decode(t, w)["card"].(string), "alice", 3) // 2h
	gs, _ := e.p.store.Grants("alice-builder")
	if len(gs) != 1 {
		t.Fatalf("grant: %+v", gs)
	}
	g := gs[0]
	spec := map[string]any{
		"do":       withdrawGrantDo(g.Role, g.Kind, g.Value, g.ID),
		"why":      "The right of role alice-builder to run playbooks tag:incident was given for term 2h. Press the button to withdraw it now; press the other to keep it.",
		"steps":    []string{"Press the yes button to withdraw the grant at once; press the no button if it stays."},
		"keeps":    "nothing changes before the press",
		"rollback": "give the role the right again on a new card (aipb playbook grant-ask ...)",
		"commands": []string{withdrawGrantLine(g.Role, g.Kind, g.Value, g.ID)},
	}
	card, err := e.p.orderer().Order(CardOrder{Channel: starterChannel, Root: starterThread, TeamID: e.p.teamOf(starterChannel), ID: newConfirmID(), To: []string{"alice", "carol"}, Mention: []string{"alice", "carol"}, TTL: maxCardTTL, Agreement: true, Spec: spec})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.p.store.AddGrantCard(GrantCard{Card: card, GrantID: g.ID, Role: g.Role, Kind: g.Kind, Value: g.Value, State: "off", TermSecs: g.TermSecs, Term: g.Term, Thread: starterThread, Channel: starterChannel, At: 1}); err != nil {
		t.Fatal(err)
	}
	e.pressGrantConfirm(card, "carol")
	gs, _ = e.p.store.Grants("alice-builder")
	if len(gs) != 1 || gs[0].WithdrawnAt == 0 || gs[0].WithdrawnWhy != "withdrawn on the card of carol" {
		t.Fatalf("an old confirmation withdraw card still withdraws: %+v", gs)
	}
}

// D65: a withdraw ask card of a grant whose context, options, explanations or recommendation changed is refused.
func TestGrantWithdrawAskCardRefusesATamperedSpec(t *testing.T) {
	for name, tamper := range map[string]func(part map[string]any, spec map[string]any){
		"another grant": func(part map[string]any, spec map[string]any) {
			spec["context"] = "withdraw the grant of playbooks to alice-builder tag:incident grant #999"
		},
		"changed options": func(part map[string]any, spec map[string]any) {
			part["options"] = []any{"keep the grant", "withdraw the grant"}
		},
		"changed explain": func(part map[string]any, spec map[string]any) {
			part["explain"] = []any{"it stays", "the role loses the right at once; runs under it stand at the next mark"}
		},
		"another rec": func(part map[string]any, spec map[string]any) {
			part["rec"] = 2
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newTrigEnv(t)
			e.srv.settings["Confirmers"] = "alice,carol"
			e.shareGrantConcept("roll", "tags: incident")
			w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "12h", "thread": starterThread})
			if w.Code != http.StatusCreated {
				t.Fatalf("order: %d %s", w.Code, w.Body.String())
			}
			e.answerGrantCard(decode(t, w)["card"].(string), "alice", 3) // 2h
			if len(e.cards.order) != 2 {
				t.Fatalf("a withdraw card is ordered: %v", e.cards.order)
			}
			wid := e.cards.order[1]
			card := e.srv.posts[wid]
			spec, _ := card.GetProp("aimost_ask").(map[string]any)
			part := spec["parts"].([]any)[0].(map[string]any)
			tamper(part, spec)
			for _, who := range []string{"mallory", "carol"} {
				e.answerGrantCard(wid, who, 2)
			}
			gs, _ := e.p.store.Grants("alice-builder")
			if len(gs) != 1 || gs[0].WithdrawnAt != 0 {
				t.Fatalf("a tampered withdraw card withdrew the grant: %+v", gs)
			}
			if cards, _ := e.p.store.GrantCards("alice-builder", "tag", "incident"); len(cards) != 1 || cards[0].Card != wid {
				t.Fatalf("the card row stays for the real card: %+v", cards)
			}
		})
	}
}

// D70: the right to run a whole set is given only by a person who approves every playbook of it, and is a confirmer.

// shareApprovedBy shares a playbook tagged incident whose Approvers: line is exactly the given one.
func (e *trigEnv) shareApprovedBy(name, approvers string) {
	e.t.Helper()
	concept := strings.Replace(fmt.Sprintf(rollConcept, "tags: incident", ""), "Approvers: alice, carol", "Approvers: "+approvers, 1)
	e.shareGrantRaw(name, concept, "HOST=host-a\nTAG=v1\n")
}

func TestGrantPressCountsOnlyFromAnApproverOfEveryPlaybookOfTheSet(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	e.shareApprovedBy("roll", "alice, carol")
	e.shareApprovedBy("deploy", "alice")
	w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "12h", "thread": starterThread})
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	cardID := decode(t, w)["card"].(string)
	if to := strings.Join(e.cards.orders[cardID].To, ","); to != "alice" {
		t.Fatalf("the card goes to the confirmers who approve every playbook: %q", to)
	}
	// carol is a confirmer and approves roll, not deploy: the refusal names the first missing playbook, nothing is given
	if _, why := e.p.grantGiver("carol", map[string]map[string]bool{"roll": {"alice": true, "carol": true}, "deploy": {"alice": true}}); why == nil ||
		why.code != http.StatusForbidden || why.msg != "carol is not among the approvers of playbook deploy" {
		t.Fatalf("the refusal: %+v", why)
	}
	e.answerGrantCard(cardID, "carol", 2)
	if gs, _ := e.p.store.Grants("alice-builder"); len(gs) != 0 {
		t.Fatalf("a confirmer who is not an approver of deploy gave a grant: %+v", gs)
	}
	e.answerGrantCard(cardID, "alice", 2)
	if gs, _ := e.p.store.Grants("alice-builder"); len(gs) != 1 || gs[0].GivenBy != "alice" || len(gs[0].Items) != 2 {
		t.Fatalf("the approver of every playbook gave the grant: %+v", gs)
	}
}

func TestGrantConfirmCardPressNeedsAnApproverOfEveryPlaybookToo(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	e.shareApprovedBy("roll", "alice, carol")
	e.shareApprovedBy("deploy", "alice")
	w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "30m", "thread": starterThread})
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	cardID := decode(t, w)["card"].(string)
	e.pressGrantConfirm(cardID, "carol")
	if gs, _ := e.p.store.Grants("alice-builder"); len(gs) != 0 {
		t.Fatalf("a non-approver gave a grant on the confirmation card: %+v", gs)
	}
	e.pressGrantConfirm(cardID, "alice")
	if gs, _ := e.p.store.Grants("alice-builder"); len(gs) != 1 || gs[0].GivenBy != "alice" {
		t.Fatalf("the approver gave it: %+v", gs)
	}
}

func TestGrantCardAddressesAreTheConfirmersApprovingEverythingAndNobodyIs409(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	e.shareApprovedBy("roll", "alice, carol, mallory")
	e.shareApprovedBy("deploy", "alice, carol")
	w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "12h", "thread": starterThread})
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	if to := strings.Join(e.cards.orders[decode(t, w)["card"].(string)].To, ","); to != "alice,carol" {
		t.Fatalf("the intersection, sorted, without a non-confirmer approver: %q", to)
	}
	// a third playbook that no confirmer approves: nobody may give the right
	e.shareApprovedBy("zeta", "mallory")
	n := len(e.cards.order)
	w = e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "12h", "thread": starterThread})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "nobody may give this right: no confirmer approves every playbook of tag:incident") {
		t.Fatalf("nobody: %d %s", w.Code, w.Body.String())
	}
	if len(e.cards.order) != n {
		t.Fatalf("no card is ordered: %v", e.cards.order)
	}
}

func TestGrantWithdrawStaysOpenToAnyConfirmer(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	e.shareApprovedBy("roll", "alice, carol")
	e.shareApprovedBy("deploy", "alice")
	w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "12h", "thread": starterThread})
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	e.answerGrantCard(decode(t, w)["card"].(string), "alice", 2)
	gs, _ := e.p.store.Grants("alice-builder")
	if len(gs) != 1 {
		t.Fatalf("grant: %+v", gs)
	}
	wid := e.cards.order[1]
	if to := strings.Join(e.cards.orders[wid].To, ","); to != "alice,carol" {
		t.Fatalf("the withdraw card goes to every confirmer: %q", to)
	}
	e.answerGrantCard(wid, "carol", 2)
	gs, _ = e.p.store.Grants("alice-builder")
	if gs[0].WithdrawnAt == 0 || gs[0].WithdrawnWhy != "withdrawn on the card of carol" {
		t.Fatalf("a confirmer who is not an approver withdrew it: %+v", gs[0])
	}
}

// shareNoApprovers shares a playbook tagged incident whose concept has no Approvers: line at all.
func (e *trigEnv) shareNoApprovers(name string) {
	e.t.Helper()
	concept := strings.Replace(fmt.Sprintf(rollConcept, "tags: incident", ""), "Approvers: alice, carol\n", "", 1)
	if strings.Contains(concept, "Approvers:") {
		e.t.Fatal("the concept still has an Approvers line")
	}
	e.shareGrantRaw(name, concept, "HOST=host-a\nTAG=v1\n")
}

func TestGrantWithoutApproversTheOwnersPersonIsTheApprover(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	e.shareNoApprovers("roll") // shared by bot-alice: its person is alice
	w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "12h", "thread": starterThread})
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	cardID := decode(t, w)["card"].(string)
	if to := strings.Join(e.cards.orders[cardID].To, ","); to != "alice" {
		t.Fatalf("only the owner's person may give it: %q", to)
	}
	e.answerGrantCard(cardID, "carol", 2)
	if gs, _ := e.p.store.Grants("alice-builder"); len(gs) != 0 {
		t.Fatalf("another confirmer gave a grant on a playbook with no approvers: %+v", gs)
	}
	e.answerGrantCard(cardID, "alice", 2)
	if gs, _ := e.p.store.Grants("alice-builder"); len(gs) != 1 || gs[0].GivenBy != "alice" {
		t.Fatalf("the owner's person gave it: %+v", gs)
	}
}

func TestGrantOfAGitPlaybookWithoutApproversHasNoGiverAndIs409(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	e.shareNoApprovers("roll")
	bot, err := e.p.botUserID()
	if err != nil || bot == "" {
		t.Fatalf("bot: %q %v", bot, err)
	}
	e.p.store.(*MemoryStore).owners["roll"] = bot // read from git: owned by the plugin's own bot, no person to fall back on
	n := len(e.cards.order)
	w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "12h", "thread": starterThread})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "nobody may give this right: no confirmer approves every playbook of tag:incident") {
		t.Fatalf("nobody: %d %s", w.Code, w.Body.String())
	}
	if len(e.cards.order) != n {
		t.Fatalf("no card is ordered: %v", e.cards.order)
	}
}

func TestGrantApproversAreComparedInLowerCase(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	e.shareApprovedBy("roll", "Alice")
	w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "12h", "thread": starterThread})
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	cardID := decode(t, w)["card"].(string)
	if to := strings.Join(e.cards.orders[cardID].To, ","); to != "alice" {
		t.Fatalf("addressees: %q", to)
	}
	e.answerGrantCard(cardID, "alice", 2)
	if gs, _ := e.p.store.Grants("alice-builder"); len(gs) != 1 || gs[0].GivenBy != "alice" {
		t.Fatalf("Approvers: Alice lets alice give it: %+v", gs)
	}
}
