package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// The consent card of a standing agreement or a grant says in plain words what it gives (the maintainer could not read it, 26.12): "Stays the
// same" follows the go the runs really get, the limit is a sentence, and the digest is in the command block only.

// cardOfStanding orders the consent card of roll's standing agreement for a concept with the autorun `limit` and `go:` line and the plan headers,
// and returns the spec of the card.
func (e *trigEnv) cardOfStanding(limit, goLine, headers string) map[string]any {
	e.t.Helper()
	concept := strings.Replace(fmt.Sprintf(rollConcept, headers, ""), "limit:  3 per 1d", "limit:  "+limit, 1)
	if goLine != "" {
		concept = strings.Replace(concept, "  limit:  "+limit+"\n", "  limit:  "+limit+"\n  go:     "+goLine+"\n", 1)
	}
	if e.by != "" {
		concept = strings.Replace(concept, "by:     alice-builder", "by:     "+e.by, 1)
	}
	e.shareConceptText(concept, "HOST=host-a\nTAG=v1\n")
	w := e.orderStandingCard("on")
	if w.Code != http.StatusCreated {
		e.t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	return e.cards.orders[decode(e.t, w)["card"].(string)].Spec
}

func TestTheStayThePartFollowsTheGoTheRunsReallyGet(t *testing.T) {
	for _, c := range []struct {
		name, goLine, headers string
		none                  bool
	}{
		{"no go line, a go card", "", "", false},
		{"the block says go none", "none", "", true},
		{"the plan header says Go none", "", "Go: none", true},
		{"the plan header says Go approvers", "", "Go: approvers", false},
	} {
		for _, lang := range []string{"en", "ru"} {
			e := newTrigEnv(t)
			e.srv.settings["Lang"] = lang
			spec := e.cardOfStanding("3 per 1d", c.goLine, c.headers)
			keeps, step2 := spec["keeps"].(string), spec["steps"].([]string)[1]
			wantNone, wantGo := "begins by itself, without a go card", "waits for the go of an approver"
			if lang == "ru" {
				wantNone, wantGo = "начнётся сам, без карточки «добро»", "ждёт «добро» согласующего"
			}
			if c.none && (!strings.Contains(keeps, wantNone) || strings.Contains(keeps, wantGo) || !strings.Contains(keeps, "alice-builder")) {
				t.Errorf("%s/%s: the card says a go card is kept: %q", c.name, lang, keeps)
			}
			if !c.none && (!strings.Contains(keeps, wantGo) || strings.Contains(keeps, wantNone)) {
				t.Errorf("%s/%s: the card says there is no go card: %q", c.name, lang, keeps)
			}
			if c.none != strings.Contains(step2, map[string]string{"en": "without a go card", "ru": "без карточки «добро»"}[lang]) {
				t.Errorf("%s/%s: the step does not follow the go: %q", c.name, lang, step2)
			}
		}
	}
}

func TestTheStandingCardSaysTheLimitInWordsAndKeepsTheDigestInTheCommandOnly(t *testing.T) {
	for _, c := range []struct{ lang, limit, want string }{
		{"en", "4 per 7d", "up to 4 runs in 7 days"},
		{"en", "1 per 1d", "up to 1 run in 1 day."},
		{"en", "3 per 2h", "up to 3 runs in 2 hours"},
		{"en", "none", "No limit."},
		{"ru", "4 per 7d", "не больше 4 run за 7 дней"},
		{"ru", "2 per 1d", "не больше 2 run за 1 день"},
		{"ru", "5 per 3h", "не больше 5 run за 3 часа"},
		{"ru", "none", "Без ограничения."},
		{"ru", "1 per 12h", "не больше 1 run за 12 часов"},
	} {
		e := newTrigEnv(t)
		e.srv.settings["Lang"] = c.lang
		spec := e.cardOfStanding(c.limit, "", "")
		why := spec["why"].(string)
		if !strings.Contains(why, c.want) || strings.Contains(why, "per 7d") || strings.Contains(why, "Limit: none") || strings.Contains(why, "Предел: none") {
			t.Errorf("%s %s: the limit is not in words: %q", c.lang, c.limit, why)
		}
		digest := e.conceptDigest()
		cmds := spec["commands"].([]string)
		if len(cmds) != 1 || cmds[0] != standingLine("roll", "on", digest) {
			t.Fatalf("the command line is the exact one the press binds to: %v", cmds)
		}
		for _, k := range []string{"do", "why", "keeps", "rollback"} {
			if strings.Contains(spec[k].(string), digest[:12]) {
				t.Errorf("%s %s: the digest is in the prose of %s: %q", c.lang, c.limit, k, spec[k])
			}
		}
		for _, st := range spec["steps"].([]string) {
			if strings.Contains(st, digest[:12]) {
				t.Errorf("the digest is in a step: %q", st)
			}
		}
	}
}

func TestTheStandingAskCardTextFollowsTheEffectiveGoToo(t *testing.T) {
	for _, c := range []struct{ goLine, headers, want, notWant string }{
		{"none", "", "without a go card", "waits for the go of an approver"},
		{"", "Go: none", "without a go card", "waits for the go of an approver"},
		{"", "", "waits for the go of an approver", "without a go card"},
	} {
		e := newTrigEnv(t)
		concept := strings.Replace(fmt.Sprintf(rollConcept, c.headers, ""), "  limit:  3 per 1d\n", "  limit:  3 per 1d\n  term:   12h\n", 1)
		if c.goLine != "" {
			concept = strings.Replace(concept, "  term:   12h\n", "  term:   12h\n  go:     none\n", 1)
		}
		e.shareConceptText(concept, "HOST=host-a\nTAG=v1\n")
		w := e.orderStandingCard("on")
		if w.Code != http.StatusCreated {
			t.Fatalf("order: %d %s", w.Code, w.Body.String())
		}
		o := e.cards.orders[decode(t, w)["card"].(string)]
		text := o.Spec["parts"].([]any)[0].(map[string]any)["text"].(string)
		if !strings.Contains(text, c.want) || strings.Contains(text, c.notWant) {
			t.Errorf("go %q: the ask card says: %q", c.goLine, text)
		}
	}
}

func TestTheGrantCardNamesThePlaybooksOfTheSetThatBeginByThemselves(t *testing.T) {
	ask := func(e *trigEnv) string {
		w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "12h", "thread": starterThread})
		if w.Code != http.StatusCreated {
			t.Fatalf("order: %d %s", w.Code, w.Body.String())
		}
		return e.cards.orders[decode(t, w)["card"].(string)].Spec["parts"].([]any)[0].(map[string]any)["text"].(string)
	}
	withGo, none := fmt.Sprintf(rollConcept, "tags: incident", ""), fmt.Sprintf(rollConcept, "tags: incident\nGo: none", "")
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	e.shareGrantRaw("roll", withGo, "HOST=host-a\nTAG=v1\n")
	if text := ask(e); !strings.Contains(text, "Every run of the set still waits for the go of an approver") || strings.Contains(text, "without a go card") {
		t.Fatalf("a set with a go card says so: %q", text)
	}
	e2 := newTrigEnv(t)
	e2.srv.settings["Confirmers"] = "alice,carol"
	e2.shareGrantRaw("roll", none, "HOST=host-a\nTAG=v1\n")
	e2.shareGrantRaw("deploy", withGo, "HOST=host-a\nTAG=v1\n")
	if text := ask(e2); !strings.Contains(text, "A run of roll begins by itself, without a go card; every other run waits for the go of an approver") {
		t.Fatalf("the playbook that begins by itself is named: %q", text)
	}
	e3 := newTrigEnv(t)
	e3.srv.settings["Confirmers"] = "alice,carol"
	e3.shareGrantRaw("roll", none, "HOST=host-a\nTAG=v1\n")
	if text := ask(e3); !strings.Contains(text, "Every run of the set begins by itself, without a go card") || strings.Contains(text, "other run") {
		t.Fatalf("a set that all begins by itself does not say others wait: %q", text)
	}
}

func TestTheGrantConfirmCardSaysWhichRunsBeginByThemselves(t *testing.T) {
	withGo, none := fmt.Sprintf(rollConcept, "tags: incident", ""), fmt.Sprintf(rollConcept, "tags: incident\nGo: none", "")
	for _, c := range []struct{ lang, roll, deploy, want string }{
		{"en", withGo, "", "every run of the set still waits for the go of an approver"},
		{"en", none, withGo, "a run of roll begins by itself, without a go card; every other run waits"},
		{"en", none, "", "every run of the set begins by itself, without a go card"},
		{"ru", withGo, "", "каждый run набора по-прежнему ждёт «добро» согласующего"},
		{"ru", none, withGo, "run playbook roll начнётся сам, без карточки «добро»; остальные run ждут"},
		{"ru", none, "", "каждый run набора начнётся сам, без карточки «добро»"},
	} {
		e := newTrigEnv(t)
		e.srv.settings["Lang"] = c.lang
		e.srv.settings["Confirmers"] = "alice,carol"
		e.shareGrantRaw("roll", c.roll, "HOST=host-a\nTAG=v1\n")
		if c.deploy != "" {
			e.shareGrantRaw("deploy", c.deploy, "HOST=host-a\nTAG=v1\n")
		}
		w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "30m", "thread": starterThread})
		if w.Code != http.StatusCreated {
			t.Fatalf("order: %d %s", w.Code, w.Body.String())
		}
		if keeps := e.cards.orders[decode(t, w)["card"].(string)].Spec["keeps"].(string); !strings.Contains(keeps, c.want) {
			t.Errorf("%s %q: keeps %q", c.lang, c.want, keeps)
		}
	}
}

// ── the blind review of D84: the source of the go, the version a grant item names, the 300 characters, the words ─────────────────────

// shareDisagreeing shares `roll` with a concept whose headers are `conceptHeaders` and an uploaded text assembled from a concept with
// `textHeaders`: the store holds two stories about `Go:`, and a run is assembled from the concept.
func (e *trigEnv) shareDisagreeing(conceptHeaders, textHeaders string) {
	e.t.Helper()
	concept := fmt.Sprintf(rollConcept, conceptHeaders, "")
	other := fmt.Sprintf(rollConcept, textHeaders, "")
	values := "HOST=host-a\nTAG=v1\n"
	text, ok := Assemble(concept, values, nil, e.name)
	if !ok {
		e.t.Fatal("the text does not assemble")
	}
	w := e.do("POST", "/api/v1/playbooks/"+e.name+"/versions", "bot-alice", map[string]any{"text": text, "structure": "{}",
		"files": []map[string]any{file("concept", "plans/roll/plan.md", concept), file("values", "runs/v.env", values)}})
	if w.Code != http.StatusCreated && w.Code != http.StatusOK {
		e.t.Fatalf("share: %d %s", w.Code, w.Body.String())
	}
	// the server refuses a text that is not what its files build, so the other story is put into the store directly
	otherText, ok := Assemble(other, values, nil, e.name)
	if !ok {
		e.t.Fatal("the other text does not assemble")
	}
	ms := e.p.store.(*MemoryStore)
	ms.mu.Lock()
	vs := ms.versions[e.name]
	vs[len(vs)-1].Text = otherText
	ms.mu.Unlock()
	e.refresh()
}

func TestTheCardReadsTheGoFromTheConceptTheRunIsAssembledFrom(t *testing.T) {
	for _, c := range []struct {
		name, concept, text string
		none                bool
	}{
		{"the concept says none, the uploaded text says approvers", "Go: none", "Go: approvers", true},
		{"the concept says approvers, the uploaded text says none", "Go: approvers", "Go: none", false},
	} {
		e := newTrigEnv(t)
		e.shareDisagreeing(c.concept, c.text)
		w := e.orderStandingCard("on")
		if w.Code != http.StatusCreated {
			t.Fatalf("order: %d %s", w.Code, w.Body.String())
		}
		keeps := e.cards.orders[decode(t, w)["card"].(string)].Spec["keeps"].(string)
		if c.none != strings.Contains(keeps, "without a go card") {
			t.Errorf("%s: the card says %q", c.name, keeps)
		}
		// and the run the role then asks really gets what the card said
		if w := e.giveStanding("alice"); w.Code != http.StatusCreated {
			t.Fatalf("standing: %d %s", w.Code, w.Body.String())
		}
		m := decode(t, e.request("bot-alice", okValues))
		if (m["waiting"] != "go") != c.none {
			t.Errorf("%s: the run says %v", c.name, m)
		}
	}
}

func TestAGrantItemIsReadFromTheVersionItNamesAndAnItemThatCannotBeReadRefusesTheCard(t *testing.T) {
	e := newTrigEnv(t)
	e.shareGrantRaw("roll", fmt.Sprintf(rollConcept, "tags: incident\nGo: none", ""), "HOST=host-a\nTAG=v1\n")
	d1 := e.conceptDigestOf("roll")
	e.shareGrantRaw("roll", fmt.Sprintf(rollConcept, "tags: incident\nGo: approvers", ""), "HOST=host-a\nTAG=v1\n")
	names, bad := e.p.grantNoGo([]GrantItem{{Playbook: "roll", Digest: d1, N: 1}})
	if bad != nil || len(names) != 1 || names[0] != "roll" {
		t.Fatalf("version 1 gives no go card, the latest does: %v %v", names, bad)
	}
	if _, bad = e.p.grantNoGo([]GrantItem{{Playbook: "roll", Digest: d1, N: 2}}); bad == nil {
		t.Fatal("the digest of version 1 is not version 2's: the card is refused")
	}
	if _, bad = e.p.grantNoGo([]GrantItem{{Playbook: "roll", Digest: d1, N: 99}}); bad == nil {
		t.Fatal("a version that is not there: the card is refused")
	}
	if _, bad = e.p.grantNoGo([]GrantItem{{Playbook: "ghost", Digest: d1, N: 1}}); bad == nil {
		t.Fatal("a playbook that is not there: the card is refused")
	}
}

func TestTheGrantKeepsNeverDropsNamesSilently(t *testing.T) {
	var items []GrantItem
	var names []string
	for i := 0; i < 15; i++ {
		n := fmt.Sprintf("playbook-name-%05d", i) // 18 characters
		n += "xy"
		names = append(names, n)
		items = append(items, GrantItem{Playbook: n, Digest: strings.Repeat("a", 64), Title: "t"})
	}
	items = append(items, GrantItem{Playbook: "one-that-waits", Digest: strings.Repeat("a", 64), Title: "t"})
	for _, lang := range []string{"en", "ru"} {
		spec, why := grantConfirmSpec(lang, "alice-builder", "tag", "incident", "30m", 1800, strings.Repeat("b", 64), items, names)
		if why != "" {
			t.Fatal(why)
		}
		keeps := spec["keeps"].(string)
		if n := len([]rune(keeps)); n > 300 {
			t.Fatalf("%s: keeps is %d characters", lang, n)
		}
		listed := 0
		for _, n := range names {
			if strings.Contains(keeps, n) {
				listed++
			}
		}
		if lang == "en" {
			if !strings.Contains(keeps, fmt.Sprintf("and %d more", 15-listed)) {
				t.Fatalf("en: %d listed, the rest is not counted: %q", listed, keeps)
			}
		} else if !strings.Contains(keeps, fmt.Sprintf("и ещё %d", 15-listed)) {
			t.Fatalf("ru: %d listed, the rest is not counted: %q", listed, keeps)
		}
		if listed == 0 || listed == 15 {
			t.Fatalf("%s: some names fit and some do not: %d", lang, listed)
		}
	}
}

func TestTheGrantSaysTheFullListInWhyWhenItFitsAndDoesNotCallTheOthersWaitingWhenThereAreNone(t *testing.T) {
	items := []GrantItem{{Playbook: "roll", Digest: strings.Repeat("a", 64), Title: "t"}}
	spec, _ := grantConfirmSpec("en", "alice-builder", "tag", "incident", "30m", 1800, strings.Repeat("b", 64), items, []string{"roll"})
	if !strings.Contains(spec["why"].(string), "Without a go card: roll.") {
		t.Fatalf("the full list is in why when it fits: %q", spec["why"])
	}
	for _, c := range []struct {
		lang, none, mixed string
	}{{"en", "every other run waits", "every other run waits"}, {"ru", "остальные run ждут", "остальные run ждут"}} {
		all, _ := grantConfirmSpec(c.lang, "alice-builder", "tag", "incident", "30m", 1800, strings.Repeat("b", 64), items, []string{"roll"})
		if strings.Contains(all["keeps"].(string), c.none) {
			t.Errorf("%s: every playbook of the set begins by itself, the others are not waiting: %q", c.lang, all["keeps"])
		}
		two := append(items, GrantItem{Playbook: "deploy", Digest: strings.Repeat("c", 64), Title: "t"})
		mixed, _ := grantConfirmSpec(c.lang, "alice-builder", "tag", "incident", "30m", 1800, strings.Repeat("b", 64), two, []string{"roll"})
		if !strings.Contains(mixed["keeps"].(string), c.mixed) {
			t.Errorf("%s: one of two waits: %q", c.lang, mixed["keeps"])
		}
		askAll := grantAskSpec(c.lang, "alice-builder", "tag", "incident", "12h", strings.Repeat("b", 64), items, []string{"roll"}, []string{"alice"}, StandingTermOptions(43200, "12h"))
		if strings.Contains(askAll["parts"].([]any)[0].(map[string]any)["text"].(string), c.none) {
			t.Errorf("%s: the ask card says others wait: %v", c.lang, askAll["parts"])
		}
	}
}

func TestTheWordsOfTheCardArePlain(t *testing.T) {
	e := newTrigEnv(t)
	e.by = "alice-builder, alice-ops"
	spec := e.cardOfStanding("none", "none", "")
	why, keeps := spec["why"].(string), spec["keeps"].(string)
	if strings.Contains(why, "Limit: no limit") || !strings.Contains(why, "No limit.") || !strings.Contains(keeps, "a run of alice-builder, alice-ops begins by itself") {
		t.Errorf("en: %q / %q", why, keeps)
	}
	e2 := newTrigEnv(t)
	e2.srv.settings["Lang"] = "ru"
	e2.by = "alice-builder, alice-ops"
	spec = e2.cardOfStanding("none", "none", "")
	why, keeps = spec["why"].(string), spec["keeps"].(string)
	if strings.Contains(why, "Ограничение: без ограничения") || !strings.Contains(why, "Без ограничения.") || !strings.Contains(keeps, "run ролей alice-builder, alice-ops начнётся сам") {
		t.Errorf("ru: %q / %q", why, keeps)
	}
	e3 := newTrigEnv(t)
	e3.srv.settings["Lang"] = "ru"
	e3.srv.settings["Confirmers"] = "alice,carol"
	e3.shareGrantRaw("roll", fmt.Sprintf(rollConcept, "tags: incident\nGo: none", ""), "HOST=host-a\nTAG=v1\n")
	e3.shareGrantRaw("deploy", fmt.Sprintf(rollConcept, "tags: incident", ""), "HOST=host-a\nTAG=v1\n")
	for _, term := range []string{"30m", "12h"} {
		w := e3.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": term, "thread": starterThread})
		if w.Code != http.StatusCreated {
			t.Fatalf("order: %d %s", w.Code, w.Body.String())
		}
		body := strings.ToLower(fmt.Sprint(e3.cards.orders[decode(t, w)["card"].(string)].Spec)) // the ask card begins a sentence with it
		if !strings.Contains(body, "run playbook roll начнётся сам, без карточки «добро»") || strings.Contains(body, "run из roll") || !strings.Contains(body, "остальные run ждут") {
			t.Errorf("ru grant card (%s): %s", term, body)
		}
	}
}
