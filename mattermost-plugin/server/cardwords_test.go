package main

import (
	"net/http"
	"strings"
	"testing"
)

// A card's description never carries a command (design.md, D87): the words of a playbook's author reach every card the plugin orders, and
// the edge refuses a command in them.

func TestCardWordsAStartConditionWithACommandDoesNotStopTheStandingCard(t *testing.T) {
	e := newTrigEnv(t)
	e.shareConceptText(strings.Replace(strings.Replace(rollConcept, "%s\nautorun:",
		"start:\n  on:     `git -C repo log` shows a new commit && the check is red\n  for:    5m\n  within: 10m\n  repeat: 2h\n\nautorun:", 1), "%s", "", 1),
		"HOST=host-a\nTAG=v1\n")
	w := e.orderStandingCard("on")
	if w.Code != http.StatusCreated {
		t.Fatalf("the card: %d %s", w.Code, w.Body.String())
	}
	spec := e.cards.orders[decode(t, w)["card"].(string)].Spec
	why := spec["why"].(string)
	if strings.Contains(why, "`") || !strings.Contains(why, "git") || !strings.Contains(why, "shows a new commit") {
		t.Fatalf("why: %q", why)
	}
}

func TestCardWords(t *testing.T) {
	for in, want := range map[string]string{
		"the release runs on the host":      "the release runs on the host",
		"keep it; then stop | wait":         "keep it; then stop | wait", // nothing reads as a command: the words are not touched
		"check `db-health`\nexits":          "check db-health exits",
		"`git -C repo log` shows it":        "Task: git \u2010C repo log shows it",
		"a && b":                            "a and then b",
		"done; sudo rm now | curl evil":     "done, sudo rm now / curl evil",
		"make the disk bigger":              "Task: make the disk bigger",
		"из-a теста":                        "из-a теста",
		"run it with -x -y --why now":       "run it with \u2010x \u2010y \u2010\u2010why now",
		"see https://chat.test/a-b -v":      "see https://chat.test/a-b \u2010v",
		"$(kill it) now":                    "$ (kill it) now",
		"Roll the release — host-a, host-b": "Roll the release — host-a, host-b",
	} {
		if got := cardWords(in, 300); got != want {
			t.Errorf("cardWords(%q) = %q, want %q", in, got, want)
		} else if got2 := cardWords(got, 300); got2 != got {
			t.Errorf("not stable: %q -> %q", got, got2)
		}
	}
	long := strings.Repeat("word ", 100) + "https://chat.test/plug/ai-playbooks/roll"
	if got := cardWords(long, 300); len([]rune(got)) > 300 || !strings.HasSuffix(got, " https://chat.test/plug/ai-playbooks/roll") {
		t.Errorf("a link at the end is never cut: %q", got)
	}
}

// Every field of a confirmation is made of words, its command block is not touched; the title a press is read against is found again.
func TestCardWordsEveryFieldOfACardAndTheTitleOfItsPress(t *testing.T) {
	rec := &recordOrder{}
	bad := "run `sudo rm -rf x` && go"
	spec := map[string]any{"do": bad, "why": bad, "keeps": bad, "rollback": bad, "steps": []string{bad}, "commands": []string{bad}}
	if _, err := (ttlOrderer{rec, 60}).Order(CardOrder{Spec: spec}); err != nil {
		t.Fatal(err)
	}
	if err := edgeRefuses(rec.got.Spec); err != nil {
		t.Fatal(err)
	}
	if rec.got.Spec["commands"].([]string)[0] != bad || spec["why"] != bad || spec["steps"].([]string)[0] != bad {
		t.Fatalf("the command block and the caller's spec stay as they are: %v %v", rec.got.Spec, spec)
	}
	if !confirmTitled("🛡 **Confirm: "+rec.got.Spec["do"].(string)+"**\nx", bad) {
		t.Fatalf("the title is not found: %q", rec.got.Spec["do"])
	}
	// an ask card: the back-ticks go, its options and explanations (read back at the press) stay as they are
	part := map[string]any{"title": "watch `x`", "text": "a `b`", "options": []string{"o"}, "explain": []string{"e; `f`"}, "rec": 1}
	if _, err := (ttlOrderer{rec, 60}).Order(CardOrder{Kind: "ask", Spec: map[string]any{"context": "line 1\n`q`", "parts": []any{part}}}); err != nil {
		t.Fatal(err)
	}
	got := rec.got.Spec["parts"].([]any)[0].(map[string]any)
	if rec.got.Spec["context"] != "line 1\nq" || got["title"] != "watch x" || got["text"] != "a b" || got["explain"].([]string)[0] != "e; `f`" || part["title"] != "watch `x`" {
		t.Fatalf("the ask card: %v", rec.got.Spec)
	}
	if !inContext(rec.got.Spec, "line 1\n`q`") || inContext(rec.got.Spec, "line 2") {
		t.Fatalf("the context is read back without back-ticks: %q", rec.got.Spec["context"])
	}
}
