package main

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
)

// The plugin's own chat phrases follow the Lang setting (D66, D67): Russian cards, thread notes and reminders by default and for
// an unknown language; English when Lang is en or a Russian translation is missing; a press is accepted in either language;
// command lines stay English.

var placeholderRe = regexp.MustCompile(`%[-+ #0]*\d*(?:\.\d+)?[sdr]`)
var cyrillicRe = regexp.MustCompile(`[а-яА-Я]`)

// latinWords stay Latin in Russian (the domain word "playbook" itself).
var latinWords = map[string]bool{"card.the_playbook": true, "card.the_run": true}

func TestChatTextTableHasBothLanguagesWithTheSamePlaceholders(t *testing.T) {
	if len(chatText) < 100 {
		t.Fatalf("the table is too small: %d phrases", len(chatText))
	}
	for id, row := range chatText {
		if row.en == "" || row.ru == "" {
			t.Errorf("%s: both languages are required: en=%q ru=%q", id, row.en, row.ru)
			continue
		}
		en, ru := placeholderRe.FindAllString(row.en, -1), placeholderRe.FindAllString(row.ru, -1)
		if strings.Join(en, ",") != strings.Join(ru, ",") {
			t.Errorf("%s: placeholders differ: en %v, ru %v", id, en, ru)
		}
		if row.en == row.ru && !latinWords[id] {
			t.Errorf("%s: the Russian phrase equals the English one", id)
		}
		if !cyrillicRe.MatchString(row.ru) && !latinWords[id] {
			t.Errorf("%s: the Russian phrase has no Cyrillic: %q", id, row.ru)
		}
	}
}

func TestTrInFallsBackToEnglishAndNeverFails(t *testing.T) {
	en := trIn("en", "go.do", "r1", "roll", 2)
	ru := trIn("ru", "go.do", "r1", "roll", 2)
	for _, lang := range []string{"en", "EN", " en "} {
		if got := trIn(lang, "go.do", "r1", "roll", 2); got != en {
			t.Errorf("lang %q: got %q, want the English phrase %q", lang, got, en)
		}
	}
	for _, lang := range []string{"", "xx", "de", "en-GB", "ru"} {
		if got := trIn(lang, "go.do", "r1", "roll", 2); got != ru {
			t.Errorf("lang %q: got %q, want the Russian phrase %q", lang, got, ru)
		}
	}
	if ru == en || !strings.Contains(ru, "запустить run") {
		t.Errorf("ru: got %q", ru)
	}
	if got := trIn(" RU ", "go.do", "r1", "roll", 2); got != ru {
		t.Errorf("a padded upper-case ru: got %q, want %q", got, ru)
	}
	if got := trIn("ru", "no.such.phrase"); got != "no.such.phrase" {
		t.Errorf("unknown phrase: got %q", got)
	}
	row := chatText["go.do"]
	row.ru = ""
	chatText["t.only_en"] = row
	defer delete(chatText, "t.only_en")
	if got := trIn("ru", "t.only_en", "r1", "roll", 2); got != en {
		t.Errorf("missing Russian entry: got %q, want the English phrase %q", got, en)
	}
	if got := trIn("", "t.only_en", "r1", "roll", 2); got != en {
		t.Errorf("default language with a missing Russian entry: got %q, want the English phrase %q", got, en)
	}
	row = chatText["go.step1"]
	row.en, row.ru = "100% sure", "100% точно"
	chatText["t.pct"] = row
	defer delete(chatText, "t.pct")
	if got := trIn("en", "t.pct"); got != "100% sure" {
		t.Errorf("a phrase with no args kept %%-signs: got %q", got)
	}
}

func TestSettingsNormalizeLang(t *testing.T) {
	e := newTrigEnv(t)
	for in, want := range map[string]string{"": "ru", "en": "en", "EN": "en", "de": "ru", "ru": "ru", " RU ": "ru", "Ru": "ru"} {
		e.srv.settings["Lang"] = in
		if got := e.p.lang(); got != want {
			t.Errorf("Lang %q: got %q, want %q", in, got, want)
		}
		if got := e.p.settings().Lang; got != want {
			t.Errorf("settings() Lang %q: got %q, want %q", in, got, want)
		}
	}
}

// ── the limits ai-most applies to a card (tests/ai_most_confirm_rules.py, confirm_spec and questions) ───────────────────

func checkConfirmSpec(t *testing.T, name string, spec map[string]any) {
	t.Helper()
	limits := map[string]int{"do": 160, "why": 300, "keeps": 300, "rollback": 300}
	for _, k := range []string{"do", "why", "keeps", "rollback"} {
		v, _ := spec[k].(string)
		if strings.TrimSpace(v) == "" {
			t.Errorf("%s: %s is empty", name, k)
			continue
		}
		if n := len([]rune(v)); n > limits[k] {
			t.Errorf("%s: %s is %d characters, limit %d: %q", name, k, n, limits[k], v)
		}
	}
	steps := anyStrings(spec["steps"])
	if len(steps) == 0 || len(steps) > 7 {
		t.Errorf("%s: steps: %d", name, len(steps))
	}
	for i, s := range steps {
		if strings.TrimSpace(s) == "" || len([]rune(s)) > 200 {
			t.Errorf("%s: step %d is empty or too long (%d characters)", name, i+1, len([]rune(s)))
		}
	}
	if cmds, ok := spec["commands"].([]string); !ok || len(cmds) != 1 || cmds[0] == "" {
		t.Errorf("%s: commands: %v", name, spec["commands"])
	}
}

func checkAskSpec(t *testing.T, name string, spec map[string]any) {
	t.Helper()
	if ctx, _ := spec["context"].(string); ctx == "" {
		t.Errorf("%s: no context", name)
	}
	parts, _ := spec["parts"].([]any)
	if len(parts) != 1 {
		t.Fatalf("%s: parts: %d", name, len(parts))
	}
	part, _ := parts[0].(map[string]any)
	if part == nil {
		t.Fatalf("%s: no part", name)
	}
	title, _ := part["title"].(string)
	if title == "" || strings.Contains(title, "\n") || len([]rune(title)) > 300 {
		t.Errorf("%s: title is empty, has a newline or is over 300 characters: %q (%d)", name, title, len([]rune(title)))
	}
	opts := anyStrings(part["options"])
	if len(opts) < 2 {
		t.Errorf("%s: options: %d (at least two)", name, len(opts))
	}
	for i, o := range opts {
		if o == "" || strings.Contains(o, "\n") || len([]rune(o)) > 40 {
			t.Errorf("%s: option %d is empty, has a newline or is over 40 characters: %q", name, i+1, o)
		}
	}
	es := anyStrings(part["explain"])
	if len(es) != len(opts) {
		t.Errorf("%s: explain has %d lines for %d options", name, len(es), len(opts))
	}
	for i, e := range es {
		if strings.TrimSpace(e) == "" {
			t.Errorf("%s: explain line %d is empty", name, i+1)
		}
	}
	rec := numProp(part, "rec")
	if rec < 1 || rec > int64(len(opts)) {
		t.Errorf("%s: rec %d out of 1..%d", name, rec, len(opts))
	}
}

func longName() string { return strings.Repeat("a", 70) }

func TestRussianCardsPassAiMostLimits(t *testing.T) {
	name := longName()
	longGoal := strings.Repeat("длинное описание работы на всех хостах сервиса ", 12)
	digest := strings.Repeat("d", 64)
	link := "https://chat.example.test/plug/ai-playbooks/" + name

	goCard := goSpecLang("ru", Run{ID: "run-0123456789ab", Playbook: name, Version: 2, Trigger: "autorun", RequestedBy: "alice-builder"},
		name, "alice-builder", longGoal, "start run line of the card", link)
	checkConfirmSpec(t, "go card", goCard)
	if goCard["do"] != goDoLang("ru", "run-0123456789ab", name, 2) || !strings.Contains(goCard["why"].(string), link) {
		t.Errorf("go card: do %q, why %q", goCard["do"], goCard["why"])
	}
	if got := goCard["commands"].([]string)[0]; got != "start run line of the card" {
		t.Errorf("go card command line changed: %q", got)
	}
	if !strings.Contains(goCard["do"].(string), "запустить run") || !strings.Contains(goCard["keeps"].(string), "До подтверждения") {
		t.Errorf("go card is not Russian: %v", goCard)
	}

	agreeCard := agreeSpec("ru", name, 3, "0123456789abcdef", longGoal, "agree playbook line")
	checkConfirmSpec(t, "agree card", agreeCard)
	if !strings.Contains(agreeCard["do"].(string), "согласовать playbook") || agreeCard["commands"].([]string)[0] != "agree playbook line" {
		t.Errorf("agree card: %v", agreeCard)
	}

	e := newTrigEnv(t)
	e.srv.settings["Lang"] = "ru"
	oldPlan := &Plan{Steps: []Step{{"n": "0100-a", "say": "Шаг A"}}}
	newPlan := &Plan{Steps: []Step{{"n": "0100-a", "say": "Шаг A"}, {"n": "0200-b", "say": "Шаг B"}}}
	reagreeCard := e.p.reagreeSpec(Run{ID: "run-0123456789ab", Playbook: name, Version: 1}, 2,
		[]string{"0100-a"}, []string{"0200-b"}, oldPlan, newPlan, "reagree run line")
	checkConfirmSpec(t, "reagree card", reagreeCard)
	if re := reagreeCard["commands"].([]string)[0]; re != "reagree run line" {
		t.Errorf("reagree command line changed: %q", re)
	}

	for _, cause := range []string{CauseReady, CauseWindow, CauseLoop} {
		stand := standSpecLang("ru", Run{ID: "run-0123456789ab", Playbook: name}, "0100-pre", cause, "stand line", link, nil)
		checkConfirmSpec(t, "stand card "+cause, stand)
		if !strings.Contains(stand["why"].(string), "встал") || stand["commands"].([]string)[0] != "stand line" {
			t.Errorf("stand card %s: %v", cause, stand)
		}
	}

	cancel := cancelSpecLang("ru", Run{ID: "run-0123456789ab", Playbook: name}, "alice", "причина отмены", link)
	checkConfirmSpec(t, "cancel card", cancel)
	if cancel["commands"].([]string)[0] != cancelLine("run-0123456789ab", "причина отмены") {
		t.Errorf("cancel command line is not English: %q", cancel["commands"].([]string)[0])
	}
	for _, state := range []string{"on", "off"} {
		arch := archiveSpecLang("ru", name, state, "alice", "archive line", link)
		checkConfirmSpec(t, "archive card "+state, arch)
		if arch["commands"].([]string)[0] != "archive line" {
			t.Errorf("archive command line changed: %q", arch["commands"].([]string)[0])
		}
	}

	vi := &verInfo{
		v: Version{N: 1}, conceptDigest: digest, hasBlock: true, concept: fmt.Sprintf(rollConcept, "", ""),
		block: &Autorun{By: []string{"alice-builder"}, Limit: 3, LimitSecs: 86400, LimitLabel: "3 per 1d", Go: "none", TermSecs: 7200, TermLabel: "2h"},
		start: &Start{On: []string{"a host is up", "a tag is seen"}, ForLabel: "5m", WithinLabel: "2m", RepeatLabel: "1h"},
	}
	standConfirm, why := e.p.standingConfirmSpec(name, "on", vi, digest)
	if why != "" {
		t.Fatalf("standing confirm spec: %s", why)
	}
	checkConfirmSpec(t, "standing confirm", standConfirm)
	if !strings.Contains(standConfirm["do"].(string), "выдать постоянное согласие") ||
		standConfirm["commands"].([]string)[0] != standingLine(name, "on", digest) {
		t.Errorf("standing confirm: %v", standConfirm)
	}
	opts := standingTermOptionsIn("ru", vi.block.TermSecs, vi.block.TermLabel)
	standAsk := e.p.standingAskSpec(name, digest, vi, []string{"alice"}, opts)
	checkAskSpec(t, "standing ask", standAsk)
	if !strings.Contains(standAsk["context"].(string), standingLine(name, "on", digest)) ||
		!strings.Contains(standAsk["context"].(string), "Выдать постоянное согласие") {
		t.Errorf("standing ask context: %q", standAsk["context"])
	}
	cur := &Standing{Playbook: name, Digest: digest, GivenBy: "alice", GivenAt: 1000, TermSecs: 7200, Until: 8200}
	standWithdraw := e.p.standingWithdrawSpec(name, digest, cur, []string{"alice"})
	checkAskSpec(t, "standing withdraw", standWithdraw)
	if !strings.Contains(standWithdraw["context"].(string), standingLine(name, "off", digest)) ||
		!strings.Contains(standWithdraw["context"].(string), "Отозвать постоянное согласие") {
		t.Errorf("standing withdraw context: %q", standWithdraw["context"])
	}

	items := []GrantItem{{Playbook: name, Digest: digest, Title: "длинное название"}}
	term, termSecs := "12h", int64(43200)
	setDigest := grantSetDigest(items)
	grantConfirm, why := grantConfirmSpec("ru", "alice-builder", "tag", "incident", term, termSecs, setDigest, items, nil)
	if why != "" {
		t.Fatalf("grant confirm spec: %s", why)
	}
	checkConfirmSpec(t, "grant confirm", grantConfirm)
	if !strings.Contains(grantConfirm["do"].(string), "дать роли alice-builder") ||
		grantConfirm["commands"].([]string)[0] != grantLine("alice-builder", "tag", "incident", term, setDigest) {
		t.Errorf("grant confirm: %v", grantConfirm)
	}
	gopts := standingTermOptionsIn("ru", termSecs, term)
	grantAsk := grantAskSpec("ru", "alice-builder", "tag", "incident", term, setDigest, items, nil, []string{"alice"}, gopts)
	checkAskSpec(t, "grant ask", grantAsk)
	if !strings.Contains(grantAsk["context"].(string), grantLine("alice-builder", "tag", "incident", term, setDigest)) {
		t.Errorf("grant ask context: %q", grantAsk["context"])
	}
	g := Grant{ID: 7, Role: "alice-builder", Kind: "tag", Value: "incident", GivenBy: "alice", GivenAt: 1000,
		TermSecs: termSecs, Term: term, Until: 44200, Items: items}
	grantWithdraw := grantWithdrawSpec("ru", g, []string{"alice"})
	checkAskSpec(t, "grant withdraw", grantWithdraw)
	if !strings.Contains(grantWithdraw["context"].(string), withdrawGrantLine("alice-builder", "tag", "incident", 7)) {
		t.Errorf("grant withdraw context: %q", grantWithdraw["context"])
	}
}

func TestStandingAndGrantAskCardsMatchBothLanguages(t *testing.T) {
	e := newTrigEnv(t)
	digest := strings.Repeat("d", 64)
	vi := &verInfo{v: Version{N: 1}, conceptDigest: digest, hasBlock: true,
		block: &Autorun{By: []string{"alice-builder"}, TermSecs: 7200, TermLabel: "2h"}}
	e.srv.settings["Lang"] = "ru"
	opts := standingTermOptionsIn("ru", vi.block.TermSecs, vi.block.TermLabel)
	ruAsk := e.p.standingAskSpec("roll", digest, vi, []string{"alice"}, opts)
	if !standingAskMatchesIn("ru", ruAsk, "roll", digest, vi) {
		t.Error("the Russian standing ask card does not match in ru")
	}
	if standingAskMatchesIn("en", ruAsk, "roll", digest, vi) {
		t.Error("the Russian standing ask card matches in en")
	}
	if !standingAskMatches(ruAsk, "roll", digest, vi) {
		t.Error("standingAskMatches must accept the Russian card (either language)")
	}
	e.srv.settings["Lang"] = "en"
	enAsk := e.p.standingAskSpec("roll", digest, vi, []string{"alice"}, StandingTermOptions(vi.block.TermSecs, vi.block.TermLabel))
	if !standingAskMatchesIn("en", enAsk, "roll", digest, vi) || !standingAskMatches(enAsk, "roll", digest, vi) {
		t.Error("the English standing ask card does not match")
	}
	if standingAskMatchesIn("ru", enAsk, "roll", digest, vi) {
		t.Error("the English standing ask card matches in ru")
	}
	cur := &Standing{Playbook: "roll", Digest: digest, GivenBy: "alice", GivenAt: 1000, TermSecs: 7200, Until: 8200}
	e.srv.settings["Lang"] = "ru"
	ruWithdraw := e.p.standingWithdrawSpec("roll", digest, cur, []string{"alice"})
	if !standingWithdrawMatchesIn("ru", ruWithdraw, "roll", digest) || !standingWithdrawMatches(ruWithdraw, "roll", digest) {
		t.Error("the Russian withdraw card does not match")
	}
	if standingWithdrawMatchesIn("en", ruWithdraw, "roll", digest) {
		t.Error("the Russian withdraw card matches in en")
	}

	items := []GrantItem{{Playbook: "roll", Digest: digest, Title: "Roll"}}
	setDigest := grantSetDigest(items)
	grantAsk := grantAskSpec("ru", "alice-builder", "tag", "incident", "12h", setDigest, items, nil, []string{"alice"},
		standingTermOptionsIn("ru", 43200, "12h"))
	if !grantAskMatchesIn("ru", grantAsk, "alice-builder", "tag", "incident", "12h", 43200, setDigest) ||
		!grantAskMatches(grantAsk, "alice-builder", "tag", "incident", "12h", 43200, setDigest) {
		t.Error("the Russian grant ask card does not match")
	}
	if grantAskMatchesIn("en", grantAsk, "alice-builder", "tag", "incident", "12h", 43200, setDigest) {
		t.Error("the Russian grant ask card matches in en")
	}
	g := Grant{ID: 7, Role: "alice-builder", Kind: "tag", Value: "incident", GivenBy: "alice", GivenAt: 1000,
		TermSecs: 43200, Term: "12h", Until: 44200, Items: items}
	grantWithdraw := grantWithdrawSpec("ru", g, []string{"alice"})
	if !grantWithdrawMatchesIn("ru", grantWithdraw, "alice-builder", "tag", "incident", 7) ||
		!grantWithdrawMatches(grantWithdraw, "alice-builder", "tag", "incident", 7) {
		t.Error("the Russian grant withdraw card does not match")
	}
	if grantWithdrawMatchesIn("en", grantWithdraw, "alice-builder", "tag", "incident", 7) {
		t.Error("the Russian grant withdraw card matches in en")
	}
}

func TestCardTitlesAreAcceptedInBothLanguages(t *testing.T) {
	titleOf := func(do string) string { return "🛡 **Confirm: " + do + "**\nmore" }
	for _, tc := range []struct {
		name string
		en   func() bool
		ru   func() bool
	}{
		{"go", func() bool { return goTitled(titleOf(goDoLang("en", "run-1", "roll", 2)), "run-1", "roll", 2) },
			func() bool { return goTitled(titleOf(goDoLang("ru", "run-1", "roll", 2)), "run-1", "roll", 2) }},
		{"agree", func() bool { return agreeTitled(titleOf(agreeDoLang("en", "roll", 2)), "roll", 2) },
			func() bool { return agreeTitled(titleOf(agreeDoLang("ru", "roll", 2)), "roll", 2) }},
		{"reagree", func() bool {
			return reagreeTitled(titleOf(reagreeDoLang("en", "run-1", "roll", 2)), "run-1", "roll", 2)
		},
			func() bool {
				return reagreeTitled(titleOf(reagreeDoLang("ru", "run-1", "roll", 2)), "run-1", "roll", 2)
			}},
		{"stand", func() bool {
			return standTitled(titleOf(standDoLang("en", "run-1", "0100-pre", CauseReady, nil)), "run-1", "0100-pre", CauseReady, nil)
		},
			func() bool {
				return standTitled(titleOf(standDoLang("ru", "run-1", "0100-pre", CauseReady, nil)), "run-1", "0100-pre", CauseReady, nil)
			}},
		{"cancel", func() bool { return cancelTitled(titleOf(cancelDoLang("en", "run-1")), "run-1") },
			func() bool { return cancelTitled(titleOf(cancelDoLang("ru", "run-1")), "run-1") }},
		{"archive", func() bool { return archiveTitled(titleOf(archiveDoLang("en", "roll", "on")), "roll", "on") },
			func() bool { return archiveTitled(titleOf(archiveDoLang("ru", "roll", "on")), "roll", "on") }},
		{"standing", func() bool { return standingTitled(titleOf(standingDoLang("en", "roll", "on")), "roll", "on") },
			func() bool { return standingTitled(titleOf(standingDoLang("ru", "roll", "on")), "roll", "on") }},
		{"grant", func() bool {
			return grantTitled(titleOf(grantDoLang("en", "alice-builder", "tag", "incident", "12h")), "alice-builder", "tag", "incident", "12h")
		},
			func() bool {
				return grantTitled(titleOf(grantDoLang("ru", "alice-builder", "tag", "incident", "12h")), "alice-builder", "tag", "incident", "12h")
			}},
		{"grant withdraw", func() bool {
			return grantWithdrawTitled(titleOf(withdrawGrantDoLang("en", "alice-builder", "tag", "incident", 7)), "alice-builder", "tag", "incident", 7)
		},
			func() bool {
				return grantWithdrawTitled(titleOf(withdrawGrantDoLang("ru", "alice-builder", "tag", "incident", 7)), "alice-builder", "tag", "incident", 7)
			}},
	} {
		if !tc.en() {
			t.Errorf("%s: the English title is not accepted", tc.name)
		}
		if !tc.ru() {
			t.Errorf("%s: the Russian title is not accepted", tc.name)
		}
	}
	if goTitled(titleOf(goDoLang("ru", "run-1", "roll", 3)), "run-1", "roll", 2) {
		t.Error("a Russian title of another version is accepted")
	}
	if cancelTitled(titleOf(cancelDoLang("ru", "run-2")), "run-1") {
		t.Error("a Russian title of another run is accepted")
	}
}

func TestRussianStandingCardsThreadNotesAndPressAcrossLanguages(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Lang"] = "ru"
	e.srv.settings["Confirmers"] = "alice,carol"
	e.srv.siteURL = "https://chat.example.test"
	e.shareConcept("", "")
	if w := e.orderStandingCard("on"); w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	id := e.cards.order[0]
	o := e.cards.orders[id]
	if o.Spec["do"] != "выдать постоянное согласие playbook roll" || !strings.Contains(o.Spec["why"].(string), "Сначала прочитайте концепт") {
		t.Fatalf("Russian standing confirm spec: %v", o.Spec)
	}
	if o.Spec["commands"].([]string)[0] != standingLine("roll", "on", e.conceptDigest()) {
		t.Errorf("the command line of the Russian card is not English: %q", o.Spec["commands"])
	}
	e.pressStandingCard(id, "alice")
	if st, _ := e.p.store.Standings("roll"); len(st) != 1 || st[0].GivenBy != "alice" {
		t.Fatalf("the Russian card did not give the standing agreement: %+v", st)
	}
	if !e.said("Постоянное согласие #1 playbook roll выдано @alice") {
		t.Errorf("the thread note is not Russian: %v", e.srv.sent)
	}
	if len(e.cards.order) != 1 {
		t.Fatalf("no withdraw card is ordered after the give (D82): %v", e.cards.order)
	}
	wid := e.askStandingWithdrawCard()
	wo := e.cards.orders[wid]
	part := wo.Spec["parts"].([]any)[0].(map[string]any)
	if part["title"] != "Отозвать постоянное согласие playbook roll?" {
		t.Errorf("withdraw title: %v", part["title"])
	}
	if got := anyStrings(part["options"]); strings.Join(got, ",") != "оставить согласие,отозвать согласие сейчас" {
		t.Errorf("withdraw options: %v", got)
	}
	if !strings.Contains(wo.Spec["context"].(string), standingLine("roll", "off", e.conceptDigest())) {
		t.Errorf("withdraw context lost the command line: %q", wo.Spec["context"])
	}
	// The card was ordered in Russian and is answered with the setting in English: the press is still taken.
	e.srv.settings["Lang"] = "en"
	e.answerStandingCard(wid, "alice", 1)
	if !e.said("is kept by @alice") {
		t.Errorf("the kept note (now English) is not posted: %v", e.srv.sent)
	}
	if st, _ := e.p.store.Standings("roll"); len(st) != 1 || st[0].WithdrawnAt != 0 {
		t.Fatalf("option one changed the standing agreement: %+v", st)
	}
}

func TestRussianTermAskCardIsAcceptedAfterTheLanguageChanges(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Lang"] = "ru"
	e.shareTermConcept("12h")
	if w := e.orderStandingCard("on"); w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	id := e.cards.order[0]
	o := e.cards.orders[id]
	part := o.Spec["parts"].([]any)[0].(map[string]any)
	if part["title"] != "На сколько playbook roll может запускаться сам?" {
		t.Errorf("ask title: %v", part["title"])
	}
	es := anyStrings(part["explain"])
	if len(es) == 0 || !strings.Contains(es[0], "закончится само через") || es[len(es)-1] != "весь срок из текста playbook" {
		t.Errorf("ask explain is not Russian: %v", es)
	}
	e.srv.settings["Lang"] = "en"
	e.answerStandingCard(id, "alice", 3) // 2h
	st, _ := e.p.store.Standings("roll")
	if len(st) != 1 || st[0].TermSecs != 7200 || st[0].GivenBy != "alice" {
		t.Fatalf("the Russian ask card answered with Lang=en gave nothing: %+v", st)
	}
}

func TestRussianGrantCardsThreadNotesAndPressAcrossLanguages(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Lang"] = "ru"
	e.srv.settings["Confirmers"] = "alice,carol"
	e.srv.siteURL = "https://chat.example.test"
	e.shareGrantConcept("roll", "tags: incident")
	w := e.orderGrant(map[string]any{"state": "on", "role": "alice-builder", "kind": "tag", "value": "incident", "term": "12h", "thread": starterThread})
	if w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	id := decode(t, w)["card"].(string)
	o := e.cards.orders[id]
	part := o.Spec["parts"].([]any)[0].(map[string]any)
	if part["title"] != "На сколько роль alice-builder может сама запускать playbook из tag:incident?" {
		t.Errorf("grant ask title: %v", part["title"])
	}
	if !strings.Contains(o.Spec["context"].(string), "Дать роли alice-builder право запускать playbook tag:incident?") ||
		!strings.Contains(o.Spec["context"].(string), "grant playbooks to alice-builder tag:incident term 12h set ") {
		t.Errorf("grant ask context: %q", o.Spec["context"])
	}
	e.answerGrantCard(id, "alice", 3) // 2h
	gs, _ := e.p.store.Grants("alice-builder")
	if len(gs) != 1 || gs[0].GivenBy != "alice" {
		t.Fatalf("grant not given: %+v", gs)
	}
	if !e.said("Право роли alice-builder запускать playbook tag:incident (#") || !e.said("выдано @alice") {
		t.Errorf("grant note is not Russian: %v", e.srv.sent)
	}
	if len(e.cards.order) != 1 {
		t.Fatalf("no withdraw card is ordered after the give (D82): %v", e.cards.order)
	}
	wid := e.askGrantWithdrawCard(gs[0].ID)
	wo := e.cards.orders[wid]
	wpart := wo.Spec["parts"].([]any)[0].(map[string]any)
	if wpart["title"] != "Отозвать право роли alice-builder для tag:incident?" {
		t.Errorf("grant withdraw title: %v", wpart["title"])
	}
	if got := anyStrings(wpart["options"]); strings.Join(got, ",") != "оставить право,отозвать право сейчас" {
		t.Errorf("grant withdraw options: %v", got)
	}
	e.srv.settings["Lang"] = "en"
	e.answerGrantCard(wid, "alice", 1)
	if !e.said("is kept by @alice") {
		t.Errorf("the grant kept note (now English) is not posted: %v", e.srv.sent)
	}
}

func TestRussianGoCardReminderAndAnnounce(t *testing.T) {
	c := newClkEnv(t)
	c.srv.settings["Lang"] = "ru"
	c.srv.settings["RemindEvery"] = "1h"
	c.shareTwo("", "", "")
	id := c.asked()
	if !c.said("▶ Run ") || !c.said("— просит @alice") || !c.said("Значения:") {
		t.Errorf("the run's first post is not Russian: %v", c.srv.sent)
	}
	cardID, o := c.lastCard()
	if !strings.Contains(o.Spec["do"].(string), "запустить run") || !strings.Contains(o.Spec["why"].(string), "@alice просит запустить run") {
		t.Errorf("the go card is not Russian: %v", o.Spec)
	}
	if got := o.Spec["commands"].([]string)[0]; !strings.HasPrefix(got, "start run ") {
		t.Errorf("the go card command line is not English: %q", got)
	}
	if !strings.Contains(o.Spec["steps"].([]string)[0], "Нажмите ✅") || !strings.Contains(o.Spec["keeps"].(string), "До подтверждения") {
		t.Errorf("the go card fields are not Russian: %v", o.Spec)
	}
	c.advance(time.Hour)
	c.tick()
	if !c.said("карточка «добро»") || !c.said("всё ещё ждёт подтверждения") {
		t.Errorf("the go reminder is not Russian: %v", c.srv.sent)
	}
	// The card lives in Russian; the setting changes to English and the press is still taken.
	c.srv.settings["Lang"] = "en"
	c.pressGo(id, "carol", "yes")
	if r := c.run(id); r.Phase != PhaseRunning {
		t.Fatalf("the Russian go card pressed with Lang=en did not start the run: %s (%v)", r.Phase, c.evs(id))
	}
	_ = cardID
	if !c.said("started on the go of @carol") {
		t.Errorf("the announcement after the press (Lang=en) is not posted: %v", c.srv.sent)
	}
}

func TestRussianAnnounceAndReadyNotice(t *testing.T) {
	c := newClkEnv(t)
	c.srv.settings["Lang"] = "ru"
	c.shareTwo("", "", "")
	id := c.asked()
	c.pressGo(id, "carol", "yes")
	if !c.said("запущен по «добро» @carol") {
		t.Errorf("the start announcement is not Russian: %v", c.srv.sent)
	}
	if !c.said("Готовы сейчас:") || !c.said("шаг 0100-pre —") {
		t.Errorf("the ready notice is not Russian: %v", c.srv.sent)
	}
}

func TestUnknownLangIsRussianCard(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Lang"] = "de"
	e.srv.settings["Confirmers"] = "alice,carol"
	e.shareConcept("", "")
	if w := e.orderStandingCard("on"); w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	id := e.cards.order[0]
	o := e.cards.orders[id]
	if o.Spec["do"] != standingDoLang("ru", "roll", "on") || !strings.Contains(o.Spec["why"].(string), "Сначала прочитайте концепт") {
		t.Errorf("an unknown Lang did not give Russian: %v", o.Spec)
	}
}

func TestEnglishLangSettingGivesEnglishCard(t *testing.T) {
	e := newTrigEnv(t)
	e.srv.settings["Lang"] = "en"
	e.srv.settings["Confirmers"] = "alice,carol"
	e.shareConcept("", "")
	if w := e.orderStandingCard("on"); w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	id := e.cards.order[0]
	o := e.cards.orders[id]
	if o.Spec["do"] != standingDoLang("en", "roll", "on") || !strings.Contains(o.Spec["why"].(string), "Read the concept first:") {
		t.Errorf("Lang=en did not give English: %v", o.Spec)
	}
}

func TestPluginWithoutLangSettingSpeaksRussian(t *testing.T) {
	e := newTrigEnv(t)
	delete(e.srv.settings, "Lang")
	e.srv.settings["Confirmers"] = "alice,carol"
	e.shareConcept("", "")
	if w := e.orderStandingCard("on"); w.Code != http.StatusCreated {
		t.Fatalf("order: %d %s", w.Code, w.Body.String())
	}
	id := e.cards.order[0]
	o := e.cards.orders[id]
	if o.Spec["do"] != standingDoLang("ru", "roll", "on") || !strings.Contains(o.Spec["why"].(string), "Сначала прочитайте концепт") {
		t.Errorf("a plugin without Lang did not give a Russian card: %v", o.Spec)
	}
	e.pressStandingCard(id, "alice")
	if !e.said("Постоянное согласие #1 playbook roll выдано @alice") {
		t.Errorf("a plugin without Lang did not give a Russian thread note: %v", e.srv.sent)
	}
}

func TestRussianCommandStringsStayEnglish(t *testing.T) {
	digest := strings.Repeat("d", 64)
	cases := map[string]string{
		"standing line": standingLine("roll", "on", digest),
		"agree line":    agreementLine("roll", 2, digest),
		"grant line":    grantLine("alice-builder", "tag", "incident", "12h", digest),
		"withdraw line": withdrawGrantLine("alice-builder", "tag", "incident", 7),
		"reagree line":  reagreeLine("run-1", "roll", 2, digest),
		"archive line":  archiveLine("roll", "on", digest),
		"cancel line":   cancelLine("run-1", "причина"),
		"go line":       goLine("run-1", "roll", 2, digest, map[string]string{"A": "b"}),
		"stand line":    standLine("run-1", "0100-pre", CauseWindow),
	}
	want := map[string]string{
		"standing line": "standing playbook roll on digest " + digest,
		"agree line":    "agree playbook roll version 2 digest " + digest,
		"grant line":    "grant playbooks to alice-builder tag:incident term 12h set " + digest[:12],
		"withdraw line": "withdraw the grant of playbooks to alice-builder tag:incident grant #7",
		"reagree line":  "reagree run run-1 of roll version 2 digest " + digest,
		"archive line":  "archive playbook roll on digest " + digest,
	}
	for name, want := range want {
		if got := cases[name]; got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
}

// A run is "run" in every Russian phrase (D43, D71): the noun "запуск" in any case is not used for it; the verbs "запустить",
// "запускать", "запущен" mean starting and stay.
var runNounRe = regexp.MustCompile(`(?i)(?:^|[^а-яё])запуск(?:[аеуо]|ом|и|ов|ами|ах)?(?:[^а-яё]|$)`)

func TestNoRussianPhraseCallsARunALaunchNoun(t *testing.T) {
	for id, row := range chatText {
		if m := runNounRe.FindString(row.ru); m != "" {
			t.Errorf("%s: the Russian phrase says %q for a run; use \"run\": %q", id, m, row.ru)
		}
	}
	if !runNounRe.MatchString("Запуск: x") || !runNounRe.MatchString("до запуска") || runNounRe.MatchString("автозапуск") || runNounRe.MatchString("запустить run, запускать, запущен") {
		t.Error("the pattern does not tell the noun from the verbs")
	}
}

func TestArchivedPhrasesNameThePageButtonAndKeepTheCommandForASession(t *testing.T) {
	for _, lang := range []string{"en", "ru"} {
		for _, id := range []string{"go.archived", "promote.archived"} {
			got := trIn(lang, id, "run-1", "roll", "run-1", "roll")
			if id == "promote.archived" {
				got = trIn(lang, id, "run-1", "prod", "roll", "run-1", "roll")
			}
			if !strings.Contains(got, `"Request cancel…"`) && !strings.Contains(got, "«Request cancel…»") ||
				!strings.Contains(got, "Request restore") || !strings.Contains(got, "aipb playbook cancel run-1 --why") {
				t.Errorf("%s/%s: %q", lang, id, got)
			}
		}
	}
}

func TestGoCardWhyNamesTheTriggerInWords(t *testing.T) {
	ru := trIn("ru", "go.why", "alice", "run-1", "roll", triggerWord("ru", "autorun"))
	if !strings.Contains(ru, "(автозапуск)") || strings.Contains(ru, "(autorun)") {
		t.Errorf("ru: %q", ru)
	}
	if got := triggerWord("en", "autorun"); got != "autorun" {
		t.Errorf("en: %q", got)
	}
	if got := triggerWord("ru", "odd"); got != "odd" {
		t.Errorf("an unknown trigger stays as it is: %q", got)
	}
}

func TestEarlierRussianWithdrawExplainTextsStayAccepted(t *testing.T) {
	if !chatTextIs("ru", "grant.withdraw_explain_now", "роль теряет право сразу; запуски под ним встанут на следующей отметке") ||
		!chatTextIs("ru", "grant.withdraw_explain_now", trIn("ru", "grant.withdraw_explain_now")) ||
		chatTextIs("ru", "grant.withdraw_explain_now", "иное") || chatTextIs("en", "grant.withdraw_explain_now", "роль теряет право сразу; запуски под ним встанут на следующей отметке") {
		t.Error("the earlier wording is accepted in Russian only, and nothing else")
	}
}
