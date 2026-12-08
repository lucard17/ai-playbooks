package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

type cardVector struct {
	Name      string `json:"name"`
	Requester string `json:"requester"`
	Playbook  string `json:"playbook"`
	Version   int    `json:"version"`
	Message   string `json:"message"`
	Pressed   string `json:"pressed"`
	Hash      string `json:"hash"`
}

// tests/vectors/card-text.json holds cards drawn and pressed by ai-most's own render_confirm_spec and confirm_done and the hash its
// edge records (tools/gen-card-vector.py): the plugin's reading of a pressed card is checked against the real thing.
func TestCardTextVectorsOfAiMost(t *testing.T) {
	raw, err := os.ReadFile("../../tests/vectors/card-text.json")
	if err != nil {
		t.Fatal(err)
	}
	var vs []cardVector
	if err := json.Unmarshal(raw, &vs); err != nil || len(vs) < 8 {
		t.Fatalf("vectors: %v (%d)", err, len(vs))
	}
	for _, v := range vs {
		if got := cardHash(v.Pressed); got != v.Hash {
			t.Errorf("%s: hash of the pressed card %s, want %s", v.Name, got, v.Hash)
		}
		if got := cardHash(v.Message); got != v.Hash {
			t.Errorf("%s: hash of the card before the press %s, want %s", v.Name, got, v.Hash)
		}
		if !cardNamesPlaybook(v.Pressed, v.Playbook, v.Version, v.Requester) || !cardNamesPlaybook(v.Message, v.Playbook, v.Version, v.Requester) {
			t.Errorf("%s: the title of the card is not read", v.Name)
		}
		if cardNamesPlaybook(v.Pressed, v.Playbook, v.Version+1, v.Requester) || cardNamesPlaybook(v.Pressed, v.Playbook+"x", v.Version, v.Requester) ||
			cardNamesPlaybook(v.Pressed, v.Playbook, v.Version, v.Requester+"2") || cardNamesPlaybook(v.Pressed, v.Playbook, v.Version, "") {
			t.Errorf("%s: another version, playbook or asking bot passes", v.Name)
		}
		_, title, _ := strings.Cut(v.Pressed, "\n") // the card without the edge's first line is not the edge's card
		if cardNamesPlaybook(title, v.Playbook, v.Version, v.Requester) {
			t.Errorf("%s: a card without the first line passes", v.Name)
		}
	}
}

func TestACardMustNameTheBotThatAskedEvenWhenTheLoginIsUnknown(t *testing.T) {
	card := "🗂 for @\n" + cardTitle("retire", 1)
	if cardNamesPlaybook(card, "retire", 1, "") {
		t.Fatal("a first line that names no bot passes for an asking bot of no login")
	}
	if !cardNamesPlaybook("🗂 for @bot\n"+cardTitle("retire", 1), "retire", 1, "bot") {
		t.Fatal("the card as the edge draws it is not read")
	}
}
