package main

import (
	"strings"
	"testing"
)

const whenConcept = "# Plan: t\nGoal: g\n\n## Proposal\n**Why.** y\n**What changes.** w\n**What does not change.** n\n**Risks.** r\n**Rollback.** b\n\n```plan\nstep 0100-a\n  who:     builder\n  say:     does the work\n  when:    GO=yes\n  do       x\n  ensure   x exits 0\n  else     stop\n\nstep 0200-b\n  who:     builder\n  say:     does the work\n  do       y\n  ensure   y exits 0\n  else     stop\n```\n"

// Assemble evaluates `when:` as the Python tool does: a false step is removed whole, a kept step carries no `when:` line.
func TestWhenAssembleFiltersSteps(t *testing.T) {
	text, ok := Assemble(whenConcept, "GO=no\n", nil, "app")
	if !ok {
		t.Fatal("GO=no does not assemble")
	}
	if strings.Contains(text, "when:") || strings.Contains(text, "0100-a") || !strings.Contains(text, "0200-b") {
		t.Fatalf("GO=no: %q", text)
	}
	plan, errs := ParsePlan(text)
	if plan == nil || len(errs) != 0 || len(plan.Steps) != 1 || StepNum(plan.Steps[0]) != "0200-b" {
		t.Fatalf("GO=no plan: %v %v", plan, errs)
	}
	both, ok := Assemble(whenConcept, "GO=yes\n", nil, "app")
	if !ok {
		t.Fatal("GO=yes does not assemble")
	}
	plan, errs = ParsePlan(both)
	if plan == nil || len(errs) != 0 || len(plan.Steps) != 2 || strings.Contains(both, "when:") {
		t.Fatalf("GO=yes: %q %v", both, errs)
	}
	if _, ok := Assemble(whenConcept, "", nil, "app"); ok {
		t.Fatal("a missing value is accepted")
	}
	bad := strings.Replace(whenConcept, "when:    GO=yes", "when:    GO=yes or ON=yes", 1)
	if _, ok := Assemble(bad, "GO=yes\nON=yes\n", nil, "app"); ok {
		t.Fatal("a malformed condition is accepted")
	}
}

func TestWhenSkeletonAllowsADisappearingStepAndRefusesAChange(t *testing.T) {
	base, errs := ParsePlan(whenConcept)
	if base == nil || len(errs) != 0 {
		t.Fatalf("base: %v", errs)
	}
	text, ok := Assemble(whenConcept, "GO=no\n", nil, "app")
	if !ok {
		t.Fatal("assemble")
	}
	run, errs := ParsePlan(text)
	if run == nil || len(errs) != 0 {
		t.Fatalf("run: %v", errs)
	}
	if msg := skeletonProblems(base, run); msg != "" {
		t.Fatalf("a when step that disappears whole is refused: %s", msg)
	}
	if msg := skeletonProblems(base, base); msg != "" {
		t.Fatalf("the same structure is refused: %s", msg)
	}
	changed := run.Steps[0]
	changed["who"] = "ai-most"
	if msg := skeletonProblems(base, run); msg == "" {
		t.Fatal("a changed kept step passes the skeleton")
	}
	changed["who"] = "builder"
	changed["after"] = []any{"0100-a"}
	if msg := skeletonProblems(base, run); msg == "" {
		t.Fatal("a changed after passes the skeleton")
	}
	noWhen := strings.Replace(whenConcept, "  when:    GO=yes\n", "", 1)
	noWhenBase, _ := ParsePlan(noWhen)
	if noWhenBase == nil {
		t.Fatal("base without when")
	}
	textA, ok := Assemble(noWhen, "", nil, "app")
	if !ok {
		t.Fatal("assemble without when")
	}
	planA, _ := ParsePlan(textA)
	planA.Steps = planA.Steps[1:] // 0200-b (no when) is gone
	if msg := skeletonProblems(noWhenBase, planA); msg == "" {
		t.Fatal("a non-when step that disappears passes the skeleton")
	}
}
