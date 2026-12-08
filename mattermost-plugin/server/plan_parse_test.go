package main

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

// The vectors of tests/vectors/plan-parse.json are made by the Python tool and run by its tests too: the same text gives the
// same plan (or the same errors) and the same fingerprint of every step in both languages.
type parseVector struct {
	Name         string            `json:"name"`
	Text         string            `json:"text"`
	Errors       []string          `json:"errors"`
	Plan         map[string]any    `json:"plan"`
	Fingerprints map[string]string `json:"fingerprints"`
}

func loadParseVectors(t *testing.T) []parseVector {
	t.Helper()
	raw, err := os.ReadFile("../../tests/vectors/plan-parse.json")
	if err != nil {
		t.Fatal(err)
	}
	var vs []parseVector
	if err := json.Unmarshal(raw, &vs); err != nil || len(vs) < 12 {
		t.Fatalf("vectors: %v (%d)", err, len(vs))
	}
	return vs
}

func roundTrip(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestPlanParseVectors(t *testing.T) {
	for _, v := range loadParseVectors(t) {
		plan, errs := ParsePlan(v.Text)
		if v.Plan == nil {
			if plan != nil || len(errs) == 0 {
				t.Errorf("%s: want errors, got a plan %v", v.Name, plan != nil)
			}
			if !reflect.DeepEqual(append([]string{}, errs...), append([]string{}, v.Errors...)) {
				t.Errorf("%s: errors\n got  %q\n want %q", v.Name, errs, v.Errors)
			}
			continue
		}
		if plan == nil || len(errs) != 0 {
			t.Errorf("%s: no plan: %q", v.Name, errs)
			continue
		}
		got := roundTrip(t, plan.Canon())
		if !reflect.DeepEqual(got, any(v.Plan)) {
			gb, _ := json.MarshalIndent(got, "", " ")
			wb, _ := json.MarshalIndent(v.Plan, "", " ")
			t.Errorf("%s: plan differs\n got  %s\n want %s", v.Name, gb, wb)
			continue
		}
		if fps := Fingerprints(plan.Steps); !reflect.DeepEqual(fps, v.Fingerprints) {
			t.Errorf("%s: fingerprints\n got  %v\n want %v", v.Name, fps, v.Fingerprints)
		}
	}
}

func TestApproversLine(t *testing.T) {
	for _, c := range []struct {
		text string
		want []string
	}{
		{"# Plan: t\nApprovers: alice, bob ,alice\nGoal: g\n", []string{"alice", "bob"}},
		{"# Plan: t\nApprovers: alice\nApprovers: bob\n", []string{"alice"}},
		{"# Plan: t\nGoal: g\n", nil},
		{"# Plan: t\n approvers: alice\n", nil},
		{"Approvers:   \n", nil},
	} {
		if got := ParseApprovers(c.text); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q: got %v, want %v", c.text, got, c.want)
		}
	}
	p, errs := ParsePlan("# Plan: t\nGoal: g\nApprovers: alice\n| # | Step | Who | After | Done when | If not |\n|--|--|--|--|--|--|\n| 1 | a | alice | | 1 | stop |\n")
	if p == nil || len(errs) != 0 || !reflect.DeepEqual(p.Approvers, []string{"alice"}) {
		t.Fatalf("plan with approvers: %v %v", p, errs)
	}
}

func TestPythonJSONOfAStep(t *testing.T) {
	s := Step{"num": 1, "what": "a \"q\" \\ é ✓\n\x01", "after": []any{1, 2}, "branch": nil, "if_not": map[string]any{"n": 0, "kind": "stop"}}
	want := `{"after": [1, 2], "branch": null, "if_not": {"kind": "stop", "n": 0}, "num": 1, "what": "a \"q\" \\ é ✓\n\u0001"}`
	if got := pyJSON(s); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestSplitLinesLikePython(t *testing.T) {
	got := pySplitLines("a\r\nb\rc\nd e\x0bf\n")
	want := []string{"a", "b", "c", "d", "e", "f"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
	if got := pySplitLines(""); len(got) != 0 {
		t.Fatalf("empty: %q", got)
	}
	if got := pySplitLines("a\n\nb"); strings.Join(got, "|") != "a||b" {
		t.Fatalf("blank line: %q", got)
	}
}
