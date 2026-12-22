"""plan spec — a step chosen by the values of a run: `when:` on a step and recovery block.

A `when:` condition is evaluated from the values of the case when the plan is expanded; a step whose condition is false is
removed from the plan text that is agreed, posted, rendered and executed. A kept step carries no `when:` line."""

import copy
import json
import os
import unittest

from aipb import config, plan_autorun, plan_format, plan_md, plan_share, plan_source, plan_values
from aipb import plan as cli
from aipb import plan_store as ps
from test_plan import PlanWorld, pb

CONCEPT = """# Playbook: rollout tiers
Goal: roll every tier the values choose, in order
Curator: builder

## Proposal
**Why.** Some tiers are optional for a run.
**What changes.** The tiers the values choose are rolled.
**What does not change.** The tier code.
**Risks.** A minute of downtime on the tier rolled.
**Rollback.** The rollback of the tier itself.

```playbook
step 0100-main
  who:     builder
  say:     does the work
  when:    ROLL_MAIN=yes
  do       roll main
  ensure   main exits 0
  else     fix 1

step 0200-predprod
  who:     builder
  say:     does the work
  when:    TIER in (predprod, both)
  do       roll predprod
  ensure   predprod exits 0
  else     stop

step 0300-report
  who:     builder
  say:     does the work
  after:   0100-main, 0200-predprod
  ensure   the report has 3 lines
  else     stop
```
"""

VALUES = "ROLL_MAIN=yes\nTIER=main\n"


def expanded(concept=CONCEPT, values=None, builtin=frozenset()):
    return plan_source.expand(concept, dict(ROLL_MAIN="yes", TIER="main") if values is None else values, builtin=builtin)


def steps_of(text):
    plan, errors = plan_format.parse(text)
    assert not errors, errors
    return plan, {s["num"]: s for s in plan["steps"]}


class Condition(unittest.TestCase):
    """The syntax of `when:` and its evaluation from the values."""

    def test_exact_and_in_forms_and_terms_joined_by_and(self):
        text, problems = expanded(values={"ROLL_MAIN": "yes", "TIER": "main"})
        self.assertEqual(problems, [])
        self.assertEqual(list(steps_of(text)[1]), ["0100-main", "0300-report"])
        text, problems = expanded(values={"ROLL_MAIN": "no", "TIER": "predprod"})
        self.assertEqual(problems, [])
        self.assertEqual(list(steps_of(text)[1]), ["0200-predprod", "0300-report"])
        text, problems = expanded(values={"ROLL_MAIN": "no", "TIER": "dt"})
        self.assertEqual(problems, [])
        self.assertEqual(list(steps_of(text)[1]), ["0300-report"])
        both = CONCEPT.replace("when:    ROLL_MAIN=yes", "when:    ROLL_MAIN=yes and TIER in (main, both)")
        text, problems = expanded(both, {"ROLL_MAIN": "yes", "TIER": "main"})
        self.assertEqual(problems, [])
        self.assertIn("0100-main", steps_of(text)[1])
        text, problems = expanded(both, {"ROLL_MAIN": "no", "TIER": "main"})
        self.assertEqual(problems, [])
        self.assertNotIn("0100-main", steps_of(text)[1])
        text, problems = expanded(both, {"ROLL_MAIN": "yes", "TIER": "dt"})   # the first term holds, the second decides
        self.assertEqual(problems, [])
        self.assertNotIn("0100-main", steps_of(text)[1])
        spaced = CONCEPT.replace("when:    ROLL_MAIN=yes", "when:    ROLL_MAIN = yes   and   TIER=main")
        self.assertEqual(expanded(spaced, {"ROLL_MAIN": "yes", "TIER": "main"})[1], [])

    def test_the_value_is_compared_exactly(self):
        text, problems = expanded(values={"ROLL_MAIN": "YES", "TIER": "main"})
        self.assertEqual(problems, [])
        self.assertNotIn("0100-main", steps_of(text)[1])
        text, _ = expanded(values={"ROLL_MAIN": "yes", "TIER": "predprod"})
        self.assertIn("0200-predprod", steps_of(text)[1])

    def test_a_malformed_condition_is_refused_with_its_line(self):
        line = CONCEPT.splitlines().index("  when:    ROLL_MAIN=yes") + 1
        for bad, words in (
            ("ROLL_MAIN", ["expected"]),
            ("ROLL_MAIN=", ["expected"]),
            ("ROLL_MAIN=yes or TIER=main", ["not allowed"]),
            ("not ROLL_MAIN=yes", ["not allowed"]),
            ("!ROLL_MAIN=yes", ["not allowed"]),
            ("ROLL_MAIN=yes and", ["and"]),
            ("TIER in ()", ["empty"]),
            ("TIER in (main,)", ["empty"]),
            ("tier=main", ["name"]),
            ("ROLL_MAIN=yes TIER=main", ["and"]),
            ("${ROLL_MAIN}=yes", ["placeholder"]),
            ("", ["empty"]),
        ):
            concept = CONCEPT.replace("when:    ROLL_MAIN=yes", "when:    " + bad, 1)
            _, problems = expanded(concept, {"ROLL_MAIN": "yes", "TIER": "main"})
            self.assertTrue(problems, bad)
            hit = [p for p in problems if p.startswith("line %d: step 0100-main: when:" % line)]
            self.assertEqual(len(hit), 1, (bad, problems))
            self.assertTrue(any(w in hit[0].lower() for w in words), (bad, hit[0]))

    def test_the_value_is_not_substituted_into_a_when_condition(self):
        concept = CONCEPT.replace("when:    ROLL_MAIN=yes", "when:    X=${ROLL_MAIN}", 1)
        text, problems = expanded(concept, {"ROLL_MAIN": "yes", "TIER": "main"})
        self.assertTrue(any("placeholder" in p for p in problems), problems)
        self.assertNotIn("when:    X=yes", text)
        self.assertIn("when:    X=${ROLL_MAIN}", text)  # left as written for the error

    def test_a_when_name_is_a_used_value(self):
        # ROLL_MAIN and TIER stand only in `when:` and are not placeholders: neither is "not used"
        _, problems = expanded()
        self.assertEqual(problems, [])

    def test_a_name_not_in_values_env_is_an_error_with_the_value_and_the_line(self):
        concept = CONCEPT.replace("when:    ROLL_MAIN=yes", "when:    MISSING=yes", 1)
        line = concept.splitlines().index("  when:    MISSING=yes") + 1
        text, problems = expanded(concept, {"ROLL_MAIN": "yes", "TIER": "main"})
        hit = [p for p in problems if "MISSING" in p]
        self.assertEqual(len(hit), 1, problems)
        self.assertIn("line %d" % line, hit[0])
        self.assertIn("values.env", hit[0])
        self.assertIn("0100-main", hit[0])
        # the step whose condition cannot be read is left as written
        self.assertIn("step 0100-main", text)

    def test_the_built_in_plan_name_is_not_a_value_of_the_case(self):
        concept = CONCEPT.replace("when:    ROLL_MAIN=yes", "when:    PLAN=roll", 1)
        _, problems = expanded(concept, {"ROLL_MAIN": "yes", "TIER": "main", "PLAN": "roll"}, builtin={"PLAN"})
        self.assertTrue(any("PLAN" in p and "built in" in p for p in problems), problems)

    def test_when_may_stand_only_on_a_step_or_recovery_and_once(self):
        with_if = CONCEPT.replace("```playbook\n",
                                  "```playbook\nif 0050-carried: `test -f /tmp/x` exits 0\n  who:     builder\n  say:     does the work\n  when:    ROLL_MAIN=yes\n  then\n    step 0060-opt\n      who:     builder\n      say:     does the work\n      ensure   opt exits 0\n      else     stop\n\n", 1)
        p, errors = plan_format.parse(with_if)
        self.assertTrue(any("when" in e and "if" in e for e in errors), errors)
        header = CONCEPT.replace("```playbook\n", "```playbook\nfor x in a, b when: ROLL_MAIN=yes:\n  step 0900-x\n    who:     builder\n    say:     does the work\n    ensure   x exits 0\n    else     stop\n\n", 1)
        p, errors = plan_format.parse(header)
        self.assertTrue(any("when" in e and "for" in e for e in errors), errors)
        body = CONCEPT.replace("```playbook\n", "```playbook\nfor x in a, b:\n  when: ROLL_MAIN=yes\n  step 0900-x\n    who:     builder\n    say:     does the work\n    ensure   x exits 0\n    else     stop\n\n", 1)
        p, errors = plan_format.parse(body)
        self.assertTrue(any("when" in e and "for" in e for e in errors), errors)
        twice = CONCEPT.replace("when:    ROLL_MAIN=yes\n", "when:    ROLL_MAIN=yes\n  when:    TIER=main\n", 1)
        p, errors = plan_format.parse(twice)
        self.assertTrue(any("when given twice" in e for e in errors), errors)

    def test_a_plain_plan_with_when_is_refused_by_check(self):
        plain = "# Playbook: t\nGoal: g\n\n```playbook\nstep 0100-x\n  who:     builder\n  say:     does the work\n  when:    X=yes\n  ensure   x exits 0\n  else     stop\n```\n"
        plan, errors = plan_format.parse(plain)
        self.assertEqual(errors, [])
        out = plan_format.check(plan, {"builder"}, {"alice"}, [], None)
        self.assertTrue(any("when" in p and "values of a run" in p for p in out), out)
        bad = plain.replace("X=yes", "X")
        plan, errors = plan_format.parse(bad)
        out = plan_format.check(plan, {"builder"}, {"alice"}, [], None)
        self.assertTrue(any("when" in p and "expected" in p for p in out), out)


class FilteredText(unittest.TestCase):
    """A skipped step is removed whole; a kept step appears as written without its `when:` line."""

    def test_a_kept_step_has_no_when_and_a_skipped_step_is_gone_whole(self):
        text, problems = expanded(values={"ROLL_MAIN": "no", "TIER": "predprod"})
        self.assertEqual(problems, [])
        self.assertNotIn("when:", text)
        self.assertNotIn("0100-main", text)
        self.assertNotIn("roll main", text)
        self.assertNotIn("fix 1", text)
        self.assertIn("step 0200-predprod\n  who:     builder\n  say:     does the work\n  do       roll predprod", text)
        self.assertIn("roll predprod", text)
        text, problems = expanded(values={"ROLL_MAIN": "yes", "TIER": "main"})
        self.assertEqual(problems, [])
        self.assertNotIn("when:", text)
        self.assertIn("step 0100-main\n  who:     builder\n  say:     does the work\n  do       roll main", text)

    def test_after_a_skipped_step_is_satisfied_and_ids_are_not_renumbered(self):
        text, _ = expanded(values={"ROLL_MAIN": "no", "TIER": "predprod"})
        plan, steps = steps_of(text)
        self.assertEqual(list(steps), ["0200-predprod", "0300-report"])
        self.assertEqual(steps["0300-report"]["after"], ["0200-predprod"])
        self.assertEqual([s["num"] for s in plan["steps"]], ["0200-predprod", "0300-report"])  # 0100 stays reserved
        text, _ = expanded(values={"ROLL_MAIN": "no", "TIER": "dt"})
        plan, steps = steps_of(text)
        self.assertEqual(list(steps), ["0300-report"])
        self.assertEqual(steps["0300-report"]["after"], [])
        self.assertNotIn("after:", text.split("step 0300-report", 1)[1])
        text, _ = expanded(values={"ROLL_MAIN": "yes", "TIER": "main"})
        _, steps = steps_of(text)
        self.assertEqual(steps["0300-report"]["after"], ["0100-main"])

    def test_a_skipped_steps_window_does_not_apply(self):
        concept = CONCEPT.replace("  when:    ROLL_MAIN=yes\n", "  when:    ROLL_MAIN=yes\n  not-before: 23:00 UTC\n  not-after: 01:00 UTC\n", 1)
        text, problems = expanded(concept, {"ROLL_MAIN": "no", "TIER": "main"})
        self.assertEqual(problems, [])
        plan, _ = steps_of(text)
        self.assertEqual(plan_format.check(plan, {"builder"}, {"alice"}, [], None), [])
        self.assertNotIn("not-before", text)
        kept_text, problems = expanded(concept, {"ROLL_MAIN": "yes", "TIER": "main"})
        self.assertEqual(problems, [])
        kept_plan, errors = plan_format.parse(kept_text)
        self.assertEqual(errors, [])
        self.assertTrue(any("not-after" in p for p in plan_format.check(kept_plan, {"builder"}, {"alice"}, [], None)))

    def test_else_run_a_skipped_recovery_is_refused(self):
        concept = CONCEPT.replace("  else     fix 1", "  else     run 0900-rb").replace(
            "```playbook\n", "```playbook\nrecovery 0900-rb\n  who:     builder\n  say:     does the work\n  when:    TIER=both\n  do       undo main\n  ensure   main is back on 1\n  else     stop\n\n", 1)
        # step 0100 kept, recovery skipped: refused
        _, problems = expanded(concept, {"ROLL_MAIN": "yes", "TIER": "main"})
        self.assertTrue(any("else run 0900-rb" in p and "skipped" in p for p in problems), problems)
        # both skipped: fine (0300-report remains)
        _, problems = expanded(concept, {"ROLL_MAIN": "no", "TIER": "main"})
        self.assertEqual([p for p in problems if "else run" in p], [])
        # kept step and kept recovery work
        text, problems = expanded(concept, {"ROLL_MAIN": "yes", "TIER": "both"})
        self.assertEqual(problems, [])
        plan, steps = steps_of(text)
        self.assertEqual(steps["0100-main"]["if_not"]["run"], "0900-rb")
        self.assertIn("0900-rb", steps)

    def test_a_recovery_of_a_skipped_step_is_never_run_and_the_message_names_when(self):
        concept = CONCEPT.replace("  else     fix 1", "  else     run 0900-rb").replace(
            "```playbook\n", "```playbook\nrecovery 0900-rb\n  who:     builder\n  say:     does the work\n  do       undo main\n  ensure   main is back on 1\n  else     stop\n\n", 1)
        text, problems = expanded(concept, {"ROLL_MAIN": "no", "TIER": "main"})
        self.assertEqual(problems, [])
        plan, _ = steps_of(text)
        out = plan_format.check(plan, {"builder"}, {"alice"}, [], None)
        self.assertTrue(any("recovery 0900-rb is never run" in p and "needs the same when:" in p for p in out), out)

    def test_noreturn_a_skipped_step_is_refused(self):
        concept = CONCEPT.replace("```playbook\n", "```playbook\nnoreturn 0200-predprod\n", 1)
        _, problems = expanded(concept, {"ROLL_MAIN": "yes", "TIER": "main"})
        self.assertTrue(any("noreturn 0200-predprod" in p and "skipped" in p for p in problems), problems)
        text, problems = expanded(concept, {"ROLL_MAIN": "yes", "TIER": "predprod"})
        self.assertEqual(problems, [])
        plan, _ = steps_of(text)
        self.assertEqual(plan["noreturn"], ["0200-predprod"])

    def test_every_step_skipped_is_refused(self):
        concept = CONCEPT.replace("when:    TIER in (predprod, both)", "when:    TIER=both").replace(
            "step 0300-report\n  who:     builder\n  say:     does the work\n", "step 0300-report\n  who:     builder\n  say:     does the work\n  when:    TIER=dt\n", 1)
        text, problems = expanded(concept, {"ROLL_MAIN": "no", "TIER": "main"})
        self.assertIn("every step is skipped by the values", problems)
        self.assertNotIn("0100-main", text)
        self.assertNotIn("when:", text)

    def test_for_a_loop_all_skipped_is_dropped_and_kept_is_unrolled(self):
        concept = """# Playbook: rollout tiers
Goal: roll the tiers the values choose
Curator: builder

## Proposal
**Why.** Some tiers are optional for a run.
**What changes.** The tiers the values choose are rolled.
**What does not change.** The tier code.
**Risks.** A minute of downtime on the tier rolled.
**Rollback.** The rollback of the tier itself.

```playbook
step 0100-main
  who:     builder
  say:     does the work
  when:    ROLL_MAIN=yes
  do       roll main
  ensure   main exits 0
  else     stop

for gw in gw-1, gw-2:
  step 0200-predprod
    who:     builder
    say:     does the work
    when:    TIER in (predprod, both)
    do       roll predprod on ${gw}
    ensure   predprod on ${gw} exits 0
    else     stop

step 0300-report
  who:     builder
  say:     does the work
  after:   0100-main, 0200-predprod
  ensure   the report has 3 lines
  else     stop
```
"""
        text, problems = expanded(concept, {"ROLL_MAIN": "yes", "TIER": "predprod"})
        self.assertEqual(problems, [])
        plan, steps = steps_of(text)
        self.assertEqual(list(steps), ["0100-main", "0200-predprod[gw-1]", "0200-predprod[gw-2]", "0300-report"])
        self.assertIn("roll predprod on gw-2", steps["0200-predprod[gw-2]"]["do"])
        text, problems = expanded(concept, {"ROLL_MAIN": "no", "TIER": "main"})
        self.assertEqual(problems, [])
        plan, steps = steps_of(text)
        self.assertEqual(list(steps), ["0300-report"])
        self.assertNotIn("for gw", text)
        self.assertEqual(steps["0300-report"]["after"], [])

    def test_an_if_whose_branches_are_all_skipped_is_dropped_and_its_after_passes_through(self):
        concept = """# Playbook: rollout tiers
Goal: roll the tiers the values choose
Curator: builder

## Proposal
**Why.** Some tiers are optional for a run.
**What changes.** The tiers the values choose are rolled.
**What does not change.** The tier code.
**Risks.** A minute of downtime on the tier rolled.
**Rollback.** The rollback of the tier itself.

```playbook
step 0100-main
  who:     builder
  say:     does the work
  when:    ROLL_MAIN=yes
  do       roll main
  ensure   main exits 0
  else     stop

if 0150-carried: `test -f /tmp/x` exits 0
  who:     builder
  say:     does the work
  after:   0100-main
  then
    step 0200-predprod
      who:     builder
      say:     does the work
      when:    TIER in (predprod, both)
      do       roll predprod
      ensure   predprod exits 0
      else     stop

step 0300-report
  who:     builder
  say:     does the work
  after:   0100-main, 0150-carried
  ensure   the report has 3 lines
  else     stop
```
"""
        text, problems = expanded(concept, {"ROLL_MAIN": "yes", "TIER": "main"})
        self.assertEqual(problems, [])
        plan, steps = steps_of(text)
        self.assertEqual(list(steps), ["0100-main", "0300-report"])
        self.assertNotIn("then", text)
        self.assertNotIn("0150-carried", text)
        self.assertEqual(steps["0300-report"]["after"], ["0100-main"])

    def test_a_skipped_steps_after_replaces_it_transitively(self):
        concept = """# Playbook: rollout tiers
Goal: keep the order through a skipped step
Curator: builder

## Proposal
**Why.** A skipped step still carries the order it waited for.
**What changes.** The step after it waits for what it waited for.
**What does not change.** The steps themselves.
**Risks.** None here.
**Rollback.** Undo the deploy.

```playbook
noreturn 0100-deploy

step 0100-deploy
  who:     builder
  say:     does the work
  do       deploy
  ensure   deploy exits 0
  else     stop

step 0200-migrate
  who:     builder
  say:     does the work
  when:    X=a
  after:   0100-deploy
  do       migrate
  ensure   migrate exits 0
  else     stop

step 0300-verify
  who:     builder
  say:     does the work
  after:   0200-migrate
  ensure   verify exits 0
  else     rollback (undo)
```
"""
        text, problems = expanded(concept, {"X": "a"})
        self.assertEqual(problems, [])
        plan, steps = steps_of(text)
        self.assertEqual(steps["0300-verify"]["after"], ["0200-migrate"])
        self.assertTrue(any("rollback after noreturn 0100-deploy" in p for p in
                            plan_format.check(plan, {"builder"}, {"alice"}, [], None)))
        text, problems = expanded(concept, {"X": "b"})
        self.assertEqual(problems, [])
        plan, steps = steps_of(text)
        self.assertNotIn("0200-migrate", steps)
        self.assertEqual(steps["0300-verify"]["after"], ["0100-deploy"])  # the order through 0200 is kept
        self.assertIn("after:   0100-deploy", text)
        self.assertTrue(any("rollback after noreturn 0100-deploy" in p for p in
                            plan_format.check(plan, {"builder"}, {"alice"}, [], None)))

    def test_a_chain_of_skipped_steps_is_replaced_transitively(self):
        concept = """# Playbook: rollout tiers
Goal: keep the order through a chain of skipped steps
Curator: builder

## Proposal
**Why.** Two skipped steps in a row carry the order.
**What changes.** The step after them waits for the root.
**What does not change.** The steps themselves.
**Risks.** None here.
**Rollback.** Undo the deploy.

```playbook
step 0050-root
  who:     builder
  say:     does the work
  do       root
  ensure   root exits 0
  else     stop

step 0100-deploy
  who:     builder
  say:     does the work
  when:    X=a
  after:   0050-root
  do       deploy
  ensure   deploy exits 0
  else     stop

step 0200-migrate
  who:     builder
  say:     does the work
  when:    Y=b
  after:   0100-deploy
  do       migrate
  ensure   migrate exits 0
  else     stop

step 0300-verify
  who:     builder
  say:     does the work
  after:   0200-migrate, 0050-root
  ensure   verify exits 0
  else     stop
```
"""
        text, problems = expanded(concept, {"X": "no", "Y": "no"})
        self.assertEqual(problems, [])
        plan, steps = steps_of(text)
        self.assertEqual(list(steps), ["0050-root", "0300-verify"])
        self.assertEqual(steps["0300-verify"]["after"], ["0050-root"])  # transitive, deduplicated
        self.assertIn("after:   0050-root", text)
        self.assertEqual(plan_format.check(plan, {"builder"}, {"alice"}, [], None), [])

    def test_an_if_branch_all_skipped_removes_its_label_and_keeps_the_other_branch(self):
        concept = """# Playbook: t
Goal: g
Curator: builder

## Proposal
**Why.** One branch may be off.
**What changes.** Only the chosen branch runs.
**What does not change.** The rest.
**Risks.** None.
**Rollback.** Stop.

```playbook
if 0100-q: `test -f /tmp/x` exits 0
  who:     builder
  say:     does the work
  then
    step 0200-yes
      who:     builder
      say:     does the work
      when:    X=a
      do       yes
      ensure   yes exits 0
      else     stop
  otherwise
    step 0300-no
      who:     builder
      say:     does the work
      do       no
      ensure   no exits 0
      else     stop
```
"""
        text, problems = expanded(concept, {"X": "b"})
        self.assertEqual(problems, [])
        plan, steps = steps_of(text)
        self.assertEqual(list(steps), ["0100-q", "0300-no"])
        self.assertNotIn("then", text)
        self.assertIn("otherwise", text)


class CaseFlow(PlanWorld):
    """check, new --case, render, show and the markdown post all agree with the filtered plan."""

    def setUp(self):
        super().setUp()
        self.aimost(known={"builder": {"inbox": True, "wakes_closed": True}})
        self.dir = os.path.join(self.tmp, "work")
        os.makedirs(self.dir, exist_ok=True)
        self.concept = os.path.join(self.dir, "plan.md")
        self.values = os.path.join(self.dir, "roll.env")
        self.write(self.concept, CONCEPT)
        self.write(self.values, VALUES)

    def new_pair(self, name="roll", values=None):
        rc, out, err = pb("new", name, "--concept", self.concept, "--values", values or self.values)
        self.assertEqual(rc, 0, err)

    def edit_values(self, values):
        self.write(self.values, values)

    def test_check_show_and_render_agree_on_the_kept_steps(self):
        self.new_pair()
        self.edit_values("ROLL_MAIN=no\nTIER=dt\n")
        self.assertEqual(pb("check", "roll")[0], 0)
        rc, out, err = pb("show", "roll")
        self.assertEqual(rc, 0, err)
        self.assertIn("0300-report", out)
        self.assertNotIn("0100-main", out)
        self.assertNotIn("0200-predprod", out)
        self.assertNotIn("when:", out)
        rc, out, err = pb("render", "--concept", self.concept, "--values", self.values)
        self.assertEqual(rc, 0, err)
        self.assertIn("0300-report", out)
        self.assertNotIn("0100-main", out)
        self.assertNotIn("when:", out)
        rc, out, err = pb("render", "--concept", self.concept, "--values", self.values, "--format", "md")
        self.assertEqual(rc, 0, err)
        self.assertIn("| 0300-report |", out)
        self.assertNotIn("| 0100-main |", out)

    def test_the_markdown_post_shows_only_the_kept_steps(self):
        self.new_pair()
        self.edit_values("ROLL_MAIN=yes\nTIER=main\n")
        _, plan, _, _ = cli.load("roll")
        posts = plan_md.text(config.load(), "roll", plan)
        whole = "\n".join(posts)
        self.assertIn("0100-main", whole)
        self.assertIn("0300-report", whole)
        self.assertNotIn("0200-predprod", whole)

    def test_a_missing_value_is_refused_by_check_and_render_with_line_and_name(self):
        concept = CONCEPT.replace("when:    ROLL_MAIN=yes", "when:    MISSING=yes", 1)
        line = concept.splitlines().index("  when:    MISSING=yes") + 1
        self.write(self.concept, concept)
        self.new_pair()
        rc, _, err = pb("check", "roll")
        self.assertEqual(rc, 1)
        self.assertIn("line %d" % line, err)
        self.assertIn("MISSING", err)
        self.assertIn("values.env", err)
        rc, out, err = pb("render", "--concept", self.concept, "--values", self.values, "--format", "md")
        self.assertEqual(rc, 1)
        self.assertIn("MISSING", out + err)
        self.assertIn("line %d" % line, out + err)

    def test_every_step_skipped_is_refused_by_new_check_and_render(self):
        concept = CONCEPT.replace("when:    ROLL_MAIN=yes", "when:    ROLL_MAIN=no").replace(
            "when:    TIER in (predprod, both)", "when:    TIER=both").replace(
            "step 0300-report\n  who:     builder\n  say:     does the work\n", "step 0300-report\n  who:     builder\n  say:     does the work\n  when:    TIER=dt\n", 1)
        self.write(self.concept, concept)
        # a case folder written by hand
        case = os.path.join(self.tmp, "cases", "all-skipped")
        os.makedirs(case, exist_ok=True)
        self.write(os.path.join(case, "values.env"), "# concept: %s\nROLL_MAIN=yes\nTIER=main\n" % self.concept)
        self.write(os.path.join(case, "README.md"), "# all-skipped\n")
        rc, _, err = pb("new", "--case", case)
        self.assertEqual(rc, 1)
        self.assertIn("every step is skipped by the values", err)
        self.assertIsNone(ps.read("all-skipped")[0])
        rc, out, err = pb("render", "--case", case)
        self.assertEqual(rc, 1)
        self.assertIn("every step is skipped by the values", out + err)
        self.new_pair("roll2", self.values)
        rc, _, err = pb("check", "roll2")
        self.assertEqual(rc, 1)
        self.assertIn("every step is skipped by the values", err)

    def test_a_case_folder_with_kept_steps_new_check_show_and_render(self):
        case = os.path.join(self.tmp, "cases", "roll-case")
        os.makedirs(case, exist_ok=True)
        self.write(os.path.join(case, "values.env"), "# concept: %s\nROLL_MAIN=yes\nTIER=main\n" % self.concept)
        self.write(os.path.join(case, "README.md"), "# roll-case\n")
        rc, out, err = pb("new", "--case", case)
        self.assertEqual(rc, 0, err)
        self.assertEqual(pb("check", "roll-case")[0], 0)
        out = pb("show", "roll-case")[1]
        self.assertIn("0100-main", out)
        self.assertNotIn("0200-predprod", out)
        self.assertNotIn("when:", out)
        rc, out, err = pb("render", "--case", case)
        self.assertEqual(rc, 0, err)
        self.assertIn("0100-main", out)
        self.assertNotIn("when:", out)
    def test_a_when_under_a_placeholder_header_or_with_a_placeholder_value_is_refused(self):
        concept = """# Playbook: rollout tiers
Goal: roll the tier the values choose
Curator: builder

## Proposal
**Why.** A placeholder in a step header must not hide a when: line.
**What changes.** The step header is filled from a value.
**What does not change.** The tier code.
**Risks.** None here.
**Rollback.** Undo the roll.

```playbook
step ${S}
  who:     builder
  say:     does the work
  when:    X=${V}
  do       roll ${V}
  ensure   roll exits 0
  else     stop
```
"""
        values = "S=0100-a\nX=z\nV=z\n"
        self.write(self.concept, concept)
        self.write(self.values, values)
        text, problems = expanded(concept, {"S": "0100-a", "X": "z", "V": "z"})
        self.assertTrue(any("when:" in p and "not read before" in p for p in problems), problems)
        self.new_pair()
        rc, _, err = pb("check", "roll")
        self.assertEqual(rc, 1)
        self.assertIn("not read before", err)
        rc, out, err = pb("render", "--concept", self.concept, "--values", self.values, "--format", "md")
        self.assertEqual(rc, 1)
        self.assertIn("not read before", out + err)
        # a when: field under a placeholder header is refused even without a placeholder in the condition
        concept2 = concept.replace("when:    X=${V}", "when:    X=z")
        self.write(self.concept, concept2)
        _, problems = expanded(concept2, {"S": "0100-a", "X": "z", "V": "z"})
        self.assertTrue(any("when:" in p and "not read before" in p for p in problems), problems)

    def test_a_plain_plan_with_when_is_refused_by_share(self):
        ps.write("plain", CONCEPT)
        body, why = plan_share.payload("plain")
        self.assertIsNone(body)
        self.assertIn("when:", why)
        self.assertIn("values of a run", why)

    def test_a_line_separator_in_a_value_is_refused_for_every_case(self):
        concept = CONCEPT.replace("do       roll main", "do       roll ${M}")
        self.write(self.concept, concept)
        for sep in ("\u2028", "\u2029", "\x85", "\x0b", "\x0c", "\x00"):
            self.write(self.values, "ROLL_MAIN=yes\nTIER=main\nM=\"a%s  when: X=q\"\n" % sep)
            self.new_pair("roll-sep")
            rc, _, err = pb("check", "roll-sep")
            self.assertEqual(rc, 1, repr(sep))
            self.assertIn("control character", err, repr(sep))
            rc, out, err = pb("render", "--concept", self.concept, "--values", self.values, "--format", "md")
            self.assertEqual(rc, 1, repr(sep))
            self.assertIn("control character", out + err, repr(sep))
            for n in list(ps.names()):
                if n == "roll-sep":
                    import shutil
                    shutil.rmtree(os.path.dirname(ps.path(n)))
        _, errors = plan_source.parse_values('M="a\u2028b"\n')
        self.assertTrue(any("control character" in e for e in errors), errors)


AUTORUN_CONCEPT = """# Playbook: rollout tiers
Goal: roll every tier the values choose, in order
Curator: builder

autorun:
  by:     devops
  values: ROLL_MAIN in (yes, no); TIER in (main, predprod)
  limit:  2 per 1d

## Proposal
**Why.** Some tiers are optional for a run.
**What changes.** The tiers the values choose are rolled.
**What does not change.** The tier code.
**Risks.** A minute of downtime on the tier rolled.
**Rollback.** The rollback of the tier itself.

```playbook
step 0100-main
  who:     builder
  say:     does the work
  when:    ROLL_MAIN=yes
  do       roll main
  ensure   main exits 0
  else     stop

step 0200-predprod
  who:     builder
  say:     does the work
  when:    TIER=predprod
  do       roll predprod
  ensure   predprod exits 0
  else     stop
```
"""



class Skeleton(unittest.TestCase):
    """plan_autorun.skeleton_problems: only a when: step (and an if whose branches are all skipped) may disappear; an
    after: reference to it must be replaced by its own after: list transitively."""

    BASE = """# Playbook: order through a skipped step
Goal: keep the order

```playbook
step 0050-root
  who:     builder
  say:     does the work
  do       root
  ensure   root exits 0
  else     stop

step 0100-deploy
  who:     builder
  say:     does the work
  when:    X=a
  after:   0050-root
  do       deploy
  ensure   deploy exits 0
  else     stop

step 0200-verify
  who:     builder
  say:     does the work
  after:   0100-deploy
  ensure   verify exits 0
  else     stop
```
"""

    def run_plan(self, base, values):
        text, problems = plan_source.assemble(base, values, {}, "roll")
        self.assertEqual(problems, [])
        plan, errors = plan_format.parse(text)
        self.assertEqual(errors, [])
        return plan

    def test_the_skeleton_expects_the_transitive_after(self):
        run = self.run_plan(self.BASE, "X=b\n")
        self.assertEqual([s["num"] for s in run["steps"]], ["0050-root", "0200-verify"])
        self.assertEqual(run["steps"][1]["after"], ["0050-root"])
        self.assertEqual(plan_autorun.skeleton_problems(self.BASE, run), [])
        wrong = copy.deepcopy(run)
        wrong["steps"][1]["after"] = []
        self.assertTrue(plan_autorun.skeleton_problems(self.BASE, wrong))

    def test_an_if_with_every_branch_skipped_may_disappear(self):
        base = """# Playbook: empty if
Goal: g

```playbook
step 0050-root
  who:     builder
  say:     does the work
  do       root
  ensure   root exits 0
  else     stop

if 0100-q: `test -f /tmp/x` exits 0
  who:     builder
  say:     does the work
  after:   0050-root
  then
    step 0150-opt
      who:     builder
      say:     does the work
      when:    X=a
      do       opt
      ensure   opt exits 0
      else     stop

step 0200-verify
  who:     builder
  say:     does the work
  after:   0100-q
  ensure   verify exits 0
  else     stop
```
"""
        run = self.run_plan(base, "X=b\n")
        self.assertEqual([s["num"] for s in run["steps"]], ["0050-root", "0200-verify"])
        self.assertEqual(run["steps"][1]["after"], ["0050-root"])
        self.assertEqual(plan_autorun.skeleton_problems(base, run), [])

    def test_a_non_when_step_missing_in_the_middle_or_at_the_end_is_refused(self):
        base = """# Playbook: t
Goal: g

```playbook
step 0100-a
  who:     builder
  say:     does the work
  do       a
  ensure   a exits 0
  else     stop

step 0200-b
  who:     builder
  say:     does the work
  when:    X=a
  do       b
  ensure   b exits 0
  else     stop
```
"""
        full = self.run_plan(base, "X=a\n")
        middle = copy.deepcopy(full)
        middle["steps"] = [s for s in middle["steps"] if s["num"] != "0100-a"]
        self.assertTrue(plan_autorun.skeleton_problems(base, middle))
        trailing_base = base.replace("  when:    X=a\n", "")
        trailing = self.run_plan(trailing_base, "")
        trailing["steps"] = [s for s in trailing["steps"] if s["num"] != "0200-b"]
        self.assertTrue(plan_autorun.skeleton_problems(trailing_base, trailing))

class AutorunWhen(PlanWorld):
    """Autorun: `when:` names are bounded, literals are inside the bounds, the skeleton allows a step to disappear whole."""

    def setUp(self):
        super().setUp()
        self.aimost(known={n: {"inbox": True, "wakes_closed": True} for n in ("builder", "devops", "ai-most")})
        self.dir = os.path.join(self.tmp, "work-plans", "rollout")
        os.makedirs(self.dir, exist_ok=True)
        self.concept = os.path.join(self.dir, "plan.md")
        self.write(self.concept, AUTORUN_CONCEPT)
        self.cfg = config.load()
        self.n = 0

    def standing(self):
        src = plan_source.concept_src(self.concept)
        shas = plan_source.files(src)
        plan_autorun.write_standing(self.concept, {
            "path": os.path.realpath(self.concept), "digest": plan_source.digest(src, shas), "by": "alice",
            "sid": "human", "via": "terminal", "active": True, "t": "2026-12-17T10:00:00+0000", "name": "rollout",
            "files": {k: {"path": src[k], "sha": shas[k]} for k in plan_source.keys(src)}})

    def case(self, values="ROLL_MAIN=yes\nTIER=main\n"):
        self.n += 1
        d = os.path.join(self.dir, "runs", "20261217-100%d_run%d" % (self.n, self.n))
        self.write(os.path.join(d, "values.env"), "# concept: %s\n%s" % (self.concept, values))
        return d

    def create(self, values):
        case = self.case(values)
        return plan_autorun.create(self.cfg, plan_source.case_name(case), case, who=("worker-7", "devops", "sid"))

    def test_concept_check_bounds_when_names_and_literals(self):
        raw = AUTORUN_CONCEPT
        self.assertEqual(plan_autorun.concept_problems(self.cfg, raw, raw), [])
        self.assertEqual(plan_autorun.position_problems(raw), [])
        unbounded = raw.replace("ROLL_MAIN in (yes, no); TIER in (main, predprod)", "TIER in (main, predprod)")
        out = plan_autorun.concept_problems(self.cfg, unbounded, unbounded)
        self.assertTrue(any("ROLL_MAIN" in p and "not bounded" in p for p in out), out)
        outside = raw.replace("when:    ROLL_MAIN=yes", "when:    ROLL_MAIN=maybe")
        line = outside.splitlines().index("  when:    ROLL_MAIN=maybe") + 1
        out = plan_autorun.concept_problems(self.cfg, outside, outside)
        hit = [p for p in out if "out of bounds" in p]
        self.assertEqual(len(hit), 1, out)
        self.assertIn("ROLL_MAIN=maybe", hit[0])
        self.assertIn("line %d" % line, hit[0])
        outside_list = raw.replace("when:    TIER=predprod", "when:    TIER=dev")
        out = plan_autorun.concept_problems(self.cfg, outside_list, outside_list)
        self.assertTrue(any("TIER=dev" in p and "out of bounds" in p for p in out), out)
        placeholder = raw.replace("when:    ROLL_MAIN=yes", "when:    ${ROLL_MAIN}=yes")
        out = plan_autorun.concept_problems(self.cfg, placeholder, placeholder)
        self.assertTrue(any("placeholder" in p.lower() for p in out), out)
        pos = plan_autorun.position_problems(placeholder)
        self.assertTrue(any("in when" in p for p in pos), pos)

    def test_bounds_header_of_a_case_checks_when_literals_too(self):
        concept = "# Playbook: t\nGoal: g\nBounds: TIER in (main, predprod)\n\n```playbook\nstep 0100-x\n  who:     builder\n  say:     does the work\n  when:    TIER=dev\n  do       ${TIER}\n  ensure   x exits 0\n  else     stop\n```\n"
        values = {"TIER": "main"}
        out = plan_values.bound_problems(concept, values)
        self.assertTrue(any("TIER=dev" in p and "out of bounds" in p for p in out), out)
        # a bound of a name used only in `when:` is not "not a value of the concept"
        only_when = "# Playbook: t\nGoal: g\nBounds: ROLL_MAIN in (yes, no)\n\n```playbook\nstep 0100-x\n  who:     builder\n  say:     does the work\n  when:    ROLL_MAIN=yes\n  ensure   x exits 0\n  else     stop\n```\n"
        self.assertEqual(plan_values.bound_problems(only_when, {"ROLL_MAIN": "yes"}), [])

    def test_a_when_step_may_disappear_whole_and_the_skeleton_allows_it(self):
        self.standing()
        res = self.create("ROLL_MAIN=no\nTIER=predprod\n")
        self.assertEqual((res["outcome"], res["reason"]), ("agreed", ""))
        text, plan, sha, st = cli.load(res["name"])
        self.assertEqual([s["num"] for s in plan["steps"]], ["0200-predprod"])
        self.assertNotIn("when:", text)
        self.assertTrue(st["current"])

    def test_a_value_outside_its_bound_cannot_turn_a_step_on(self):
        self.standing()
        res = self.create("ROLL_MAIN=maybe\nTIER=main\n")
        self.assertEqual(res["outcome"], "draft")
        self.assertIn("out of bounds", res["reason"])
        self.assertIn("ROLL_MAIN=maybe", res["reason"])

    def test_every_step_skipped_is_a_draft_naming_the_values(self):
        self.standing()
        res = self.create("ROLL_MAIN=no\nTIER=main\n")
        self.assertEqual(res["outcome"], "draft")
        self.assertIn("every step is skipped by the values", res["reason"])

    def test_a_value_cannot_change_the_skeleton_of_a_kept_step(self):
        concept = AUTORUN_CONCEPT.replace("who:     builder", "who:     ${WHO}").replace(
            "values: ROLL_MAIN in (yes, no); TIER in (main, predprod)",
            "values: ROLL_MAIN in (yes, no); TIER in (main, predprod); WHO in (builder, ai-most)")
        self.write(self.concept, concept)
        self.standing()
        real = plan_autorun.position_problems
        plan_autorun.position_problems = lambda t: []
        self.addCleanup(setattr, plan_autorun, "position_problems", real)
        res = self.create("ROLL_MAIN=yes\nTIER=main\nWHO=ai-most\n")
        self.assertEqual(res["outcome"], "draft")
        self.assertIn("structure", res["reason"])

    def test_skeleton_refuses_a_structural_change_and_allows_only_a_when_step_to_disappear(self):
        self.standing()
        base, errors = plan_format.parse(AUTORUN_CONCEPT)
        self.assertEqual(errors, [])
        text, problems = plan_source.assemble(AUTORUN_CONCEPT, "ROLL_MAIN=no\nTIER=predprod\n", {}, "rollout")
        self.assertEqual(problems, [])
        run, errors = plan_format.parse(text)
        self.assertEqual(errors, [])
        self.assertEqual(plan_autorun.skeleton_problems(AUTORUN_CONCEPT, run), [])
        self.assertEqual([s["num"] for s in run["steps"]], ["0200-predprod"])
        for change in (lambda p: p["steps"][0].__setitem__("who", "ai-most"),
                       lambda p: p["steps"][0].__setitem__("within", "5m"),
                       lambda p: p["steps"][0].__setitem__("confirm", "yes"),
                       lambda p: p["steps"][0].__setitem__("after", ["0100-main"]),
                       lambda p: p["steps"][0].__setitem__("kind", "recovery"),
                       lambda p: p["steps"][0]["if_not"].__setitem__("kind", "rollback"),
                       lambda p: p["steps"][0].__setitem__("num", "0200-other"),
                       lambda p: p.__setitem__("curator", "ai-most")):
            bad = copy.deepcopy(run)
            change(bad)
            self.assertTrue(plan_autorun.skeleton_problems(AUTORUN_CONCEPT, bad), bad)
        kept_text, _ = plan_source.assemble(AUTORUN_CONCEPT, "ROLL_MAIN=yes\nTIER=predprod\n", {}, "rollout")
        kept, _ = plan_format.parse(kept_text)
        self.assertEqual(plan_autorun.skeleton_problems(AUTORUN_CONCEPT, kept), [])
        reordered = copy.deepcopy(kept)
        reordered["steps"].reverse()
        self.assertTrue(plan_autorun.skeleton_problems(AUTORUN_CONCEPT, reordered))
        # a non-when step may not disappear
        no_when = AUTORUN_CONCEPT.replace("  when:    TIER=predprod\n", "")
        missing = copy.deepcopy(kept)
        missing["steps"] = [s for s in missing["steps"] if s["num"] != "0200-predprod"]
        self.assertTrue(plan_autorun.skeleton_problems(no_when, missing))


if __name__ == "__main__":
    unittest.main()


class LoopWhen(unittest.TestCase):
    """A loop of a block plan whose body steps are all skipped by `when:` is dropped whole; its after passes through."""

    CONCEPT = """# Playbook: rollout tiers
Goal: drain the jobs of the tiers
Curator: builder

## Proposal
**Why.** Some tiers are optional for a run.
**What changes.** The jobs of the chosen tiers are drained.
**What does not change.** The tier code.
**Risks.** A minute of downtime on the tier.
**Rollback.** The rollback of the tier itself.

```playbook
while 0150-more: jobs remain
  who:     builder
  say:     does the work
  max:     2
  body
    step 0200-predprod
      who:     builder
      say:     does the work
      when:    TIER in (predprod, both)
      do       drain predprod
      ensure   predprod exits 0
      else     stop

step 0300-report
  who:     builder
  say:     does the work
  after:   0150-more
  ensure   the report has 3 lines
  else     stop
```
"""

    def test_a_while_loop_whose_body_is_all_skipped_is_dropped_whole(self):
        text, problems = expanded(self.CONCEPT, {"TIER": "main"})
        self.assertEqual(problems, [])
        plan, steps = steps_of(text)
        self.assertEqual(list(steps), ["0300-report"])
        self.assertNotIn("while 0150-more", text)
        self.assertEqual(steps["0300-report"]["after"], [])

    def test_a_while_loop_with_a_kept_body_step_stays(self):
        text, problems = expanded(self.CONCEPT, {"TIER": "predprod"})
        self.assertEqual(problems, [])
        plan, steps = steps_of(text)
        self.assertEqual(list(steps), ["0150-more", "0200-predprod", "0300-report"])
        self.assertEqual(steps["0200-predprod"]["loop"], "0150-more")
        self.assertEqual(steps["0300-report"]["after"], ["0150-more"])
