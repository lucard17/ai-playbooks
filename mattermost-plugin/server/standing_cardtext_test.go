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
		{"en", "none", "no limit"},
		{"ru", "4 per 7d", "не больше 4 run за 7 дней"},
		{"ru", "2 per 1d", "не больше 2 run за 1 день"},
		{"ru", "5 per 3h", "не больше 5 run за 3 часа"},
		{"ru", "none", "без ограничения"},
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
	e := newTrigEnv(t)
	e.srv.settings["Confirmers"] = "alice,carol"
	e.shareGrantConcept("roll", "tags: incident")
	w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "12h", "thread": starterThread})
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	body := fmt.Sprint(e.cards.orders[decode(t, w)["card"].(string)].Spec)
	if !strings.Contains(body, "Every run of the set still waits for the go of an approver") || strings.Contains(body, "without a go card") {
		t.Fatalf("a set with a go card says so: %s", body)
	}
	e2 := newTrigEnv(t)
	e2.srv.settings["Confirmers"] = "alice,carol"
	concept := fmt.Sprintf(rollConcept, "tags: incident\nGo: none", "")
	e2.shareGrantRaw("roll", concept, "HOST=host-a\nTAG=v1\n")
	w = e2.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "12h", "thread": starterThread})
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	spec := e2.cards.orders[decode(t, w)["card"].(string)].Spec
	part := spec["parts"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(part, "roll") || !strings.Contains(part, "A run of roll begins by itself, without a go card; every other run waits for the go of an approver") {
		t.Fatalf("the playbooks that begin by themselves are named: %q", part)
	}
}

func TestTheGrantConfirmCardSaysWhichRunsBeginByThemselves(t *testing.T) {
	for _, c := range []struct{ lang, headers, want string }{
		{"en", "tags: incident", "every run of the set still waits for the go of an approver"},
		{"en", "tags: incident\nGo: none", "a run of roll begins by itself, without a go card"},
		{"ru", "tags: incident", "каждый run набора по-прежнему ждёт «добро» согласующего"},
		{"ru", "tags: incident\nGo: none", "run из roll начнётся сам, без карточки «добро»"},
	} {
		e := newTrigEnv(t)
		e.srv.settings["Lang"] = c.lang
		e.srv.settings["Confirmers"] = "alice,carol"
		e.shareGrantRaw("roll", fmt.Sprintf(rollConcept, c.headers, ""), "HOST=host-a\nTAG=v1\n")
		w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "30m", "thread": starterThread})
		if w.Code != http.StatusCreated {
			t.Fatalf("order: %d %s", w.Code, w.Body.String())
		}
		if keeps := e.cards.orders[decode(t, w)["card"].(string)].Spec["keeps"].(string); !strings.Contains(keeps, c.want) {
			t.Errorf("%s %q: keeps %q", c.lang, c.headers, keeps)
		}
	}
}
