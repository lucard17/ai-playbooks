package main

import (
	"encoding/json"
	"os"
	"testing"
)

type cardVector struct {
	Name     string `json:"name"`
	Playbook string `json:"playbook"`
	Version  int    `json:"version"`
	Message  string `json:"message"`
	Pressed  string `json:"pressed"`
	Hash     string `json:"hash"`
}

// tests/vectors/card-text.json holds cards drawn and pressed by ai-most's own render_confirm_spec and confirm_done and the hash its
// edge records (tools/gen-card-vector.py): the plugin's reading of a pressed card is checked against the real thing.
func TestCardTextVectorsOfAiMost(t *testing.T) {
	raw, err := os.ReadFile("../../tests/vectors/card-text.json")
	if err != nil {
		t.Fatal(err)
	}
	var vs []cardVector
	if err := json.Unmarshal(raw, &vs); err != nil || len(vs) < 6 {
		t.Fatalf("vectors: %v (%d)", err, len(vs))
	}
	for _, v := range vs {
		if got := cardHash(v.Pressed); got != v.Hash {
			t.Errorf("%s: hash of the pressed card %s, want %s", v.Name, got, v.Hash)
		}
		if got := cardHash(v.Message); got != v.Hash {
			t.Errorf("%s: hash of the card before the press %s, want %s", v.Name, got, v.Hash)
		}
		if !cardNamesPlaybook(v.Pressed, v.Playbook, v.Version) {
			t.Errorf("%s: the title of the card is not read", v.Name)
		}
		if cardNamesPlaybook(v.Pressed, v.Playbook, v.Version+1) || cardNamesPlaybook(v.Pressed, v.Playbook+"x", v.Version) {
			t.Errorf("%s: another version or playbook passes", v.Name)
		}
	}
}
