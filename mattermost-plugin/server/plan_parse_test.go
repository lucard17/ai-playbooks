package main

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The vectors of tests/vectors/plan-parse.json are made by the Python tool and run by its tests too: the same text gives the
// same plan (or the same errors) and the same fingerprint of every step in both languages.
type parseVector struct {
	Name          string              `json:"name"`
	Text          string              `json:"text"`
	Errors        []string            `json:"errors"`
	Plan          map[string]any      `json:"plan"`
	Duration      *string             `json:"duration"` // a duration as `within:` writes it (then Text is empty)
	Seconds       *int64              `json:"seconds"`
	Fingerprints  map[string]string   `json:"fingerprints"`
	VariantsOrder map[string][]string `json:"variants_order"`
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
		if v.Duration != nil {
			want := int64(0)
			if v.Seconds != nil {
				want = *v.Seconds
			}
			if got := durationSecs(*v.Duration); got != want {
				t.Errorf("%s: %q is %d seconds, want %d", v.Name, *v.Duration, got, want)
			}
			continue
		}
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

// TestPlanParseModesVectors runs tests/vectors/parse-modes.json: the Mode: line, note and the flexible fingerprints.
func TestPlanParseModesVectors(t *testing.T) {
	raw, err := os.ReadFile("../../tests/vectors/parse-modes.json")
	if err != nil {
		t.Fatal(err)
	}
	var vs []parseVector
	if err := json.Unmarshal(raw, &vs); err != nil || len(vs) < 4 {
		t.Fatalf("vectors: %v (%d)", err, len(vs))
	}
	for _, v := range vs {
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
		if fps := Fingerprints(plan.Steps, planMode(plan)); !reflect.DeepEqual(fps, v.Fingerprints) {
			t.Errorf("%s: fingerprints\n got  %v\n want %v", v.Name, fps, v.Fingerprints)
		}
		order := map[string][]string{}
		for _, s := range plan.Steps {
			if len(stepVariants(s)) > 0 {
				order[StepNum(s)] = variantNames(s)
			}
		}
		wantOrder := map[string][]string{}
		for k, list := range v.VariantsOrder {
			wantOrder[k] = list
		}
		if !reflect.DeepEqual(order, wantOrder) && !(len(order) == 0 && len(wantOrder) == 0) {
			t.Errorf("%s: variant source order\n got  %v\n want %v", v.Name, order, wantOrder)
		}
	}
}

func TestApproversLine(t *testing.T) {
	for _, c := range []struct {
		text string
		want []string
	}{
		{"# Playbook: t\nApprovers: alice, bob ,alice\nGoal: g\n", []string{"alice", "bob"}},
		{"# Playbook: t\nApprovers: alice\nApprovers: bob\n", []string{"alice"}},
		{"# Playbook: t\nGoal: g\n", nil},
		{"# Playbook: t\n approvers: alice\n", nil},
		{"Approvers:   \n", nil},
	} {
		if got := ParseApprovers(c.text); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q: got %v, want %v", c.text, got, c.want)
		}
	}
	p, errs := ParsePlan("# Playbook: t\nGoal: g\nApprovers: alice\n| # | Step | Who | After | Done when | If not |\n|--|--|--|--|--|--|\n| 1 | a | alice | | 1 | stop |\n")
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

func TestPlanHeadersAndWindowsAreReadAsThePythonToolReadsThem(t *testing.T) {
	p, errs := ParsePlan("# Playbook: t\nGoal: g\nGo: none\nGo: approvers\nLock: prod\n| # | Step | Who | After | Done when | If not |\n|--|--|--|--|--|--|\n| 1 | a | alice | | 1 | stop |\n")
	if p == nil || len(errs) != 0 || p.Go != "none" || p.Lock != "prod" || p.GoOf() != "none" {
		t.Fatalf("headers: %v %v", p, errs)
	}
	plain, _ := ParsePlan("# Playbook: t\nGoal: g\n| # | Step | Who | After | Done when | If not |\n|--|--|--|--|--|--|\n| 1 | a | alice | | 1 | stop |\n")
	if plain.GoOf() != "approvers" || len(plain.HeaderProblems()) != 0 {
		t.Fatalf("default: %q", plain.GoOf())
	}
	bad := &Plan{Go: "sometimes", Lock: "Prod"}
	if got := bad.HeaderProblems(); len(got) != 2 || !strings.HasPrefix(got[0], "Go: 'sometimes'") || !strings.HasPrefix(got[1], "Lock: 'Prod'") {
		t.Fatalf("problems: %q", got)
	}
}

func TestWindowVectors(t *testing.T) {
	raw, err := os.ReadFile("../../tests/vectors/window.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Times []struct {
			Text string   `json:"text"`
			Read []string `json:"read"`
		} `json:"times"`
		Pairs []struct {
			NotBefore string `json:"not_before"`
			NotAfter  string `json:"not_after"`
			Empty     bool   `json:"empty"`
		} `json:"pairs"`
	}
	if err := json.Unmarshal(raw, &v); err != nil || len(v.Times) < 20 || len(v.Pairs) < 8 {
		t.Fatalf("vectors: %v", err)
	}
	for _, c := range v.Times {
		d, clock, zone, ok := TimeOf(c.Text)
		if ok != (c.Read != nil) || (ok && !reflect.DeepEqual([]string{d, clock, zone}, c.Read)) {
			t.Errorf("%q: got %v %q %q %q, want %v", c.Text, ok, d, clock, zone, c.Read)
		}
	}
	for _, c := range v.Pairs {
		if got := WindowEmpty(c.NotBefore, c.NotAfter); got != c.Empty {
			t.Errorf("%q .. %q: empty %v, want %v", c.NotBefore, c.NotAfter, got, c.Empty)
		}
	}
}

func TestCardLifeHeadersAreReadAndCheckedAsThePythonToolDoes(t *testing.T) {
	head := "# Playbook: t\nGoal: g\n%s| # | Step | Who | After | Done when | If not |\n|--|--|--|--|--|--|\n| 1 | a | alice | | 1 | stop |\n"
	p, errs := ParsePlan(strings.Replace(head, "%s", "Go within: 20m\nGo within: 2h\nAgree within: 3h\n", 1))
	if p == nil || len(errs) != 0 || p.GoWithin != "20m" || p.AgreeWithin != "3h" || p.Go != "" {
		t.Fatalf("both headers, the first line of each, no Go: %+v %v", p, errs)
	}
	if p.GoLife() != 20*time.Minute || p.AgreeLife() != 3*time.Hour || len(p.HeaderProblems()) != 0 {
		t.Fatalf("their lives: %v %v %v", p.GoLife(), p.AgreeLife(), p.HeaderProblems())
	}
	plain, _ := ParsePlan(strings.Replace(head, "%s", "", 1))
	if plain.GoLife() != 0 || plain.AgreeLife() != 0 || len(plain.HeaderProblems()) != 0 {
		t.Fatalf("a plan that says none: %v %v", plain.GoLife(), plain.AgreeLife())
	}
	for _, ok := range []string{"1m", "30m", "2h", "7d", "10080m", "168h"} {
		q := &Plan{GoWithin: ok, AgreeWithin: ok}
		if len(q.HeaderProblems()) != 0 || q.GoLife() == 0 || q.AgreeLife() == 0 {
			t.Errorf("%s is allowed: %v", ok, q.HeaderProblems())
		}
	}
	for _, bad := range []string{"0m", "8d", "10081m", "169h", "soon", "30", "30s", "-5m", "1.5h"} {
		q := &Plan{GoWithin: bad}
		got := q.HeaderProblems()
		if len(got) != 1 || got[0] != "Go within: "+pyRepr(bad)+" — use 30m, 2h or 1d, from 1m to 7d" || q.GoLife() != 0 {
			t.Errorf("%s: %q", bad, got)
		}
		r := &Plan{AgreeWithin: bad}
		if got := r.HeaderProblems(); len(got) != 1 || !strings.HasPrefix(got[0], "Agree within: "+pyRepr(bad)) || r.AgreeLife() != 0 {
			t.Errorf("%s: %q", bad, got)
		}
	}
}

func TestPlaybookTitleAndBlockFormsAreAllRead(t *testing.T) {
	base := "{title}: move the app\nGoal: g\n\n```{fence}\nstep 0100-move\n  who:     builder\n  say:     moves it\n  do       move it\n  ensure   `true` exits 0\n  else     stop\n```\n"
	mk := func(title, fence string) string {
		return strings.NewReplacer("{title}", title, "{fence}", fence).Replace(base)
	}
	var want *Plan
	for _, title := range []string{"# Plan", "# Playbook"} {
		for _, fence := range []string{"plan", "playbook"} {
			p, errs := ParsePlan(mk(title, fence))
			if p == nil || len(errs) != 0 {
				t.Fatalf("%s / %s: %q", title, fence, errs)
			}
			if want == nil {
				want = p
			} else if !reflect.DeepEqual(p, want) {
				t.Errorf("%s / %s reads differently", title, fence)
			}
			if !isPlaybookText([]byte(mk(title, fence))) || !hasBlock(mk(title, fence)) {
				t.Errorf("%s / %s: not seen as a playbook with a block", title, fence)
			}
		}
	}
	if isPlaybookText([]byte("# Playbook notes\n")) || hasBlock("```playbooks\nx\n```\n") {
		t.Error("a heading that is no title, a fence of another name")
	}
	if _, errs := ParsePlan(strings.Replace(mk("# Playbook", "playbook"), "# Playbook: move the app\n", "# Playbook:\n", 1)); len(errs) == 0 || errs[0] != "no title: the first heading must be '# Playbook: <title>'" {
		t.Errorf("the refusal text: %q", errs)
	}
	if got, _ := outsideFence(mk("# Playbook", "playbook") + "\nafter\n"); !strings.Contains(strings.Join(got, "\n"), "after") || strings.Contains(strings.Join(got, "\n"), "step 0100") {
		t.Error("lines outside a playbook fence are read")
	}
}

func TestMixedTitleLinesAndMixedBlockNamesAreRefused(t *testing.T) {
	base := "# Playbook: t\nGoal: g\n\n```playbook\nstep 0100-a\n  who:     builder\n  say:     x\n  ensure   `true` exits 0\n  else     stop\n```\n"
	for name, text := range map[string]string{
		"new above old": strings.Replace(base, "Goal:", "# Plan: second\nGoal:", 1),
		"old above new": strings.Replace(strings.Replace(base, "# Playbook: t", "# Plan: t", 1), "Goal:", "# Playbook: second\nGoal:", 1),
	} {
		if p, errs := ParsePlan(text); p != nil || len(errs) != 1 || !strings.HasPrefix(errs[0], "two title lines") {
			t.Errorf("%s: %v %q", name, p != nil, errs)
		}
	}
	both := base + "\n```plan\nstep 0200-b\n  who:     builder\n  say:     x\n  ensure   `true` exits 0\n  else     stop\n```\n"
	if p, errs := ParsePlan(both); p != nil || len(errs) != 1 || !strings.HasPrefix(errs[0], "a ```playbook block and an old ```plan block") {
		t.Errorf("both block names: %v %q", p != nil, errs)
	}
	if p, errs := ParsePlan(strings.Replace(base, "Goal:", "# Playbook: second\nGoal:", 1)); p == nil || len(errs) != 0 || p.Title != "t" {
		t.Errorf("two titles of one form: the first stands: %v", errs)
	}
}
