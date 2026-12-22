package main

import (
	"fmt"
	"strings"
	"testing"
)

const whenConcept = "# Playbook: t\nGoal: g\n\n## Proposal\n**Why.** y\n**What changes.** w\n**What does not change.** n\n**Risks.** r\n**Rollback.** b\n\n```playbook\nstep 0100-a\n  who:     builder\n  say:     does the work\n  when:    GO=yes\n  do       x\n  ensure   x exits 0\n  else     stop\n\nstep 0200-b\n  who:     builder\n  say:     does the work\n  do       y\n  ensure   y exits 0\n  else     stop\n```\n"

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

const whenChain = "# Playbook: t\nGoal: g\n\n```playbook\nstep 0050-root\n  who:     builder\n  say:     does the work\n  do       root\n  ensure   root exits 0\n  else     stop\n\nstep 0100-deploy\n  who:     builder\n  say:     does the work\n  when:    X=a\n  after:   0050-root\n  do       deploy\n  ensure   deploy exits 0\n  else     stop\n\nstep 0200-migrate\n  who:     builder\n  say:     does the work\n  when:    Y=b\n  after:   0100-deploy\n  do       migrate\n  ensure   migrate exits 0\n  else     stop\n\nstep 0300-verify\n  who:     builder\n  say:     does the work\n  after:   0200-migrate, 0050-root\n  ensure   verify exits 0\n  else     stop\n```\n"

// A skipped step's id in another step's after: is replaced by the skipped step's own after: list, transitively.
func TestWhenAfterReplacesSkippedStepsTransitively(t *testing.T) {
	base, errs := ParsePlan(whenChain)
	if base == nil || len(errs) != 0 {
		t.Fatalf("base: %v", errs)
	}
	text, ok := Assemble(whenChain, "X=no\nY=no\n", nil, "app")
	if !ok {
		t.Fatal("assemble")
	}
	if !strings.Contains(text, "after:   0050-root") {
		t.Fatalf("after was not replaced transitively: %q", text)
	}
	run, errs := ParsePlan(text)
	if run == nil || len(errs) != 0 {
		t.Fatalf("run: %v", errs)
	}
	if len(run.Steps) != 2 || StepNum(run.Steps[1]) != "0300-verify" {
		t.Fatalf("steps: %v", run.Steps)
	}
	if got := pyJSON(run.Steps[1]["after"]); got != `["0050-root"]` {
		t.Fatalf("verify after: %s", got)
	}
	if msg := skeletonProblems(base, run); msg != "" {
		t.Fatalf("transitive after in skeleton: %s", msg)
	}
	wrong := run.Steps[1]
	wrong["after"] = []any{}
	if msg := skeletonProblems(base, run); msg == "" {
		t.Fatal("an after: that drops the skipped step's ordering passes the skeleton")
	}
	wrong["after"] = []any{"0100-deploy"} // the skipped id itself: the run must already carry the replacement
	if msg := skeletonProblems(base, run); msg == "" {
		t.Fatal("a run step still waiting on a skipped id passes the skeleton")
	}
}

func TestWhenConditionSyntaxErrors(t *testing.T) {
	for bad, want := range map[string]string{
		"X=${V}":      "placeholder",
		"!X=a":        "not allowed",
		"X=a or Y=b":  "not allowed",
		"X=a not Y=b": "not allowed",
		"X=a Y=b":     "expected and",
		"X=a and":     "expected and",
		"X in ()":     "empty item",
		"tier=main":   "NAME",
		"":            "empty condition",
	} {
		if _, err := parseWhenCondition(bad); err == "" || !strings.Contains(err, want) {
			t.Errorf("%q: got error %q, want %q", bad, err, want)
		}
	}
}

func TestWhenEmptyIfIsDroppedAndPassesItsAfterThrough(t *testing.T) {
	concept := "# Playbook: t\nGoal: g\n\n```playbook\nstep 0050-root\n  who:     builder\n  say:     does the work\n  do       root\n  ensure   root exits 0\n  else     stop\n\nif 0100-q: `test -f /tmp/x` exits 0\n  who:     builder\n  say:     does the work\n  after:   0050-root\n  then\n    step 0150-opt\n      who:     builder\n      say:     does the work\n      when:    X=a\n      do       opt\n      ensure   opt exits 0\n      else     stop\n\nstep 0200-verify\n  who:     builder\n  say:     does the work\n  after:   0100-q\n  ensure   verify exits 0\n  else     stop\n```\n"
	text, ok := Assemble(concept, "X=b\n", nil, "app")
	if !ok {
		t.Fatal("assemble")
	}
	if strings.Contains(text, "0100-q") || strings.Contains(text, "0150-opt") {
		t.Fatalf("empty if stayed: %q", text)
	}
	run, errs := ParsePlan(text)
	if run == nil || len(errs) != 0 || len(run.Steps) != 2 || StepNum(run.Steps[1]) != "0200-verify" {
		t.Fatalf("run: %v %v", run, errs)
	}
	if got := pyJSON(run.Steps[1]["after"]); got != `["0050-root"]` {
		t.Fatalf("verify after: %s", got)
	}
	base, _ := ParsePlan(concept)
	if msg := skeletonProblems(base, run); msg != "" {
		t.Fatalf("dropped empty if in skeleton: %s", msg)
	}
}

func TestWhenSkeletonRefusesMissingNonWhenStepsAndHeaderChanges(t *testing.T) {
	base, _ := ParsePlan(whenConcept)
	text, _ := Assemble(whenConcept, "GO=yes\n", nil, "app")
	run, _ := ParsePlan(text)
	if len(run.Steps) != 2 {
		t.Fatalf("steps: %v", run.Steps)
	}
	// trailing non-when step missing (0200-b)
	run.Steps = run.Steps[:1]
	if msg := skeletonProblems(base, run); msg == "" {
		t.Fatal("a trailing non-when step that disappears passes the skeleton")
	}
	// middle non-when step missing
	pair := "# Playbook: t\nGoal: g\n\n```playbook\nstep 0100-a\n  who:     builder\n  say:     does the work\n  do       a\n  ensure   a exits 0\n  else     stop\n\nstep 0200-b\n  who:     builder\n  say:     does the work\n  do       b\n  ensure   b exits 0\n  else     stop\n```\n"
	base2, _ := ParsePlan(pair)
	full, _ := Assemble(pair, "", nil, "app")
	run2, _ := ParsePlan(full)
	run2.Steps = run2.Steps[1:]
	if msg := skeletonProblems(base2, run2); msg == "" {
		t.Fatal("a middle non-when step that disappears passes the skeleton")
	}
	// a header (life of a card) changed
	text, _ = Assemble(whenConcept, "GO=yes\n", nil, "app")
	run3, _ := ParsePlan(text)
	run3.GoWithin = "2h"
	if msg := skeletonProblems(base, run3); msg == "" {
		t.Fatal("a changed Go within passes the skeleton")
	}
}

func TestWhenUnderAPlaceholderHeaderIsRefusedAndLeftoverWhenRefused(t *testing.T) {
	concept := "# Playbook: t\nGoal: g\n\n```playbook\nstep ${S}\n  who:     builder\n  say:     does the work\n  when:    X=${V}\n  do       roll ${V} ${X}\n  ensure   roll exits 0\n  else     stop\n```\n"
	if _, ok := Assemble(concept, "S=0100-a\nX=z\nV=z\n", nil, "app"); ok {
		t.Fatal("a when: substituted under a placeholder header is accepted")
	}
	plain := "# Playbook: t\nGoal: g\n\n```playbook\nstep 0100-a\n  who:     builder\n  say:     does the work\n  when:    X=a\n  ensure   a exits 0\n  else     stop\n```\n"
	p, errs := ParsePlan(plain)
	if p == nil || len(errs) != 0 {
		t.Fatalf("parse: %v", errs)
	}
	if whenLeftover(p) == "" {
		t.Fatal("a leftover when: is not reported")
	}
	if msg := planProblems(p); !strings.Contains(msg, "when:") {
		t.Fatalf("planProblems: %q", msg)
	}
	if _, err := textOfVersion("pb", map[string][]byte{"plan": []byte(plain)}, -1); err == nil || !strings.Contains(err.Error(), "when:") {
		t.Fatalf("textOfVersion accepted a leftover when:: %v", err)
	}
}

func TestWhenConceptWithMillionsOfPlaceholdersStopsAtTheCap(t *testing.T) {
	concept := "# Playbook: t\nGoal: g\n\n```playbook\nstep 0100-a\n  who:     builder\n  say:     does the work\n  when:    X=a\n  do       " + strings.Repeat("${A}", maxMatches+2) + "\n  ensure   a exits 0\n  else     stop\n```\n"
	text, ok, big := AssembleMax(concept, "X=a\nA=\n", nil, "app", maxTextSize)
	if !big || ok || text != "" {
		t.Fatalf("big=%v ok=%v len=%d", big, ok, len(text))
	}
}

func TestWhenTheAfterRewriteIsCountedInTheLimit(t *testing.T) {
	var b strings.Builder
	b.WriteString("# Playbook: t\nGoal: g\n\n```playbook\nstep 0001-a\n  who:     builder\n  say:     does the work\n  do       a\n  ensure   a exits 0\n  else     stop\n\nstep 0002-dep\n  who:     builder\n  say:     does the work\n  do       dep\n  ensure   dep exits 0\n  else     stop\n\nstep 0003-b\n  who:     builder\n  say:     does the work\n  when:    OFF=yes\n  after:   0001-a, 0002-dep\n  do       b\n  ensure   b exits 0\n  else     stop\n\n")
	for i := 0; i < 40; i++ {
		fmt.Fprintf(&b, "step %04d-k%d\n  who:     builder\n  say:     does the work\n  after:   0003-b\n  do       k\n  ensure   k exits 0\n  else     stop\n\n", 10+i, i)
	}
	b.WriteString("```\n")
	concept := b.String()
	filtered, ok := Assemble(concept, "OFF=no\n", nil, "app")
	if !ok {
		t.Fatal("assemble")
	}
	if !strings.Contains(filtered, "after:   0001-a, 0002-dep") {
		t.Fatalf("the rewrite did not happen")
	}
	if text, ok, big := AssembleMax(concept, "OFF=no\n", nil, "app", len(filtered)-1); !big || ok || text != "" {
		t.Fatalf("text over the limit after the after: rewrite: big=%v ok=%v len=%d", big, ok, len(text))
	}
	if _, ok, big := AssembleMax(concept, "OFF=no\n", nil, "app", len(filtered)); !ok || big {
		t.Fatalf("text at the limit is refused: ok=%v big=%v", ok, big)
	}
}

func TestWhenNoreturnOfASkippedStepIsRefused(t *testing.T) {
	concept := "# Playbook: t\nGoal: g\n\n```playbook\nnoreturn 0100-a\n\nstep 0100-a\n  who:     builder\n  say:     does the work\n  when:    X=a\n  do       a\n  ensure   a exits 0\n  else     stop\n\nstep 0200-b\n  who:     builder\n  say:     does the work\n  do       b\n  ensure   b exits 0\n  else     stop\n```\n"
	if _, ok := Assemble(concept, "X=b\n", nil, "app"); ok {
		t.Fatal("a noreturn of a skipped step is accepted")
	}
}

// A `when:` is read in a `playbook` block and in an old `plan` block alike: a value in the line is refused in both.
func TestWhenInABlockOfEitherNameIsEvaluatedAndAValueInItsLineIsRefused(t *testing.T) {
	for _, fence := range []string{"playbook", "plan"} {
		concept := strings.Replace(whenConcept, "```playbook", "```"+fence, 1)
		text, ok := Assemble(concept, "GO=no\n", nil, "app")
		if !ok || strings.Contains(text, "0100-a") || !strings.Contains(text, "0200-b") {
			t.Errorf("%s: the false step is removed: %v %q", fence, ok, text)
		}
		withValue := strings.Replace(concept, "when:    GO=yes", "when:    GO=${V}", 1)
		if _, ok := Assemble(withValue, "V=yes\nGO=yes\n", nil, "app"); ok {
			t.Errorf("%s: a value in a when line is accepted", fence)
		}
	}
}

// `when:` on a step inside a `while` body filters like any step; a loop whose body is all skipped is removed whole.
func TestWhenInsideALoopBodyFiltersAndRemovesAnEmptyLoop(t *testing.T) {
	concept := "# Playbook: t\nGoal: g\n\n```playbook\nwhile 0100-more: clients remain\n  who:     builder\n  say:     Check more\n  max:     3\n  body\n    step 0200-clean\n      who:     builder\n      say:     Clean temp\n      when:    CLEAN=yes\n      do       clean\n      ensure   clean exits 0\n      else     stop\n```\n"
	text, ok := Assemble(concept, "CLEAN=yes\n", nil, "app")
	if !ok || !strings.Contains(text, "0200-clean") || !strings.Contains(text, "0100-more") {
		t.Fatalf("kept: %v %q", ok, text)
	}
	text, ok = Assemble(concept, "CLEAN=no\n", nil, "app")
	if ok {
		t.Fatalf("every step is skipped: %v %q", ok, text)
	}
	withLast := strings.Replace(concept, "```\n", "\nstep 0300-last\n  who:     builder\n  say:     Last\n  do       last\n  ensure   last exits 0\n  else     stop\n```\n", 1)
	text2, ok := Assemble(withLast, "CLEAN=no\n", nil, "app")
	if !ok || strings.Contains(text2, "0100-more") || !strings.Contains(text2, "0300-last") {
		t.Fatalf("the empty loop stays: %v %q", ok, text2)
	}
}
