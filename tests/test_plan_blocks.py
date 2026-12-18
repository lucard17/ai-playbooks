"""plan spec (change plan-blocks) — block plans: parsing and check."""

import re
import unittest

from aipb import plan_blocks, plan_format

BLOCKS = """# Playbook: move the app from host-a to host-b
Goal: the app runs on host-b; nothing points to 203.0.113.1
Curator: ops-curator

## Proposal
**Why.** host-a goes away for maintenance.
**What changes.** The app runs on host-b.
**What does not change.** Code and images.
**Risks.** About a minute of downtime.
**Rollback.** Before `0400-switch` nothing changed; it has its own rollback.

```playbook
step 0100-preflight
  who:     ops
  say:     does the work
  within:  10m
  require  host-b is up; the app's containers there are stopped
  do       mover verify
           host-verify before
  ensure   `mover verify` exits 0
  else     stop

if 0200-carried: `ssh host-a test -f /opt/app/.deployed-after-leave` exits 0
  who:     ops
  say:     does the work
  after:   0100-preflight
  then
    step 0300-carry-opt
      who:     ops
      say:     does the work
      do       rsync /opt/app from host-a to host-b
      ensure   `diff -r` of the two trees is empty
      else     fix 1

step 0400-switch confirm   # the person picks the minute
  who:     ops
  say:     does the work
  after:   0100-preflight, 0300-carry-opt
  do       mover go
  ensure   `mover check` exits 0; 203.0.113.1 in the proxy config — 0
  else     run 0800-switch-back

for gw in gw-1, gw-2:
  step 0500-gateway
    who:     ops
    say:     does the work
    after:   0400-switch
    do       on ${gw}: upstreams 203.0.113.1 -> 203.0.113.2, `nginx -t`, reload
    ensure   203.0.113.1 in the file on ${gw} — 0
    else     fix 2

noreturn 0600-accept
step 0600-accept
  who:     ops
  say:     does the work
  after:   0500-gateway
  ensure   `verify after` shows 0 red lines
  else     run 0900-move-back

step 0700-report
  who:     ops-curator
  say:     does the work
  after:   0600-accept
  ensure   a link to the post https://chat.example/p/1
  else     fix 1

recovery 0800-switch-back
  who:     ops
  say:     does the work
  do       mover rollback
  ensure   the app answers 200 on host-a
  else     stop

recovery 0900-move-back
  who:     ops
  say:     does the work
  do       the same move from host-b to host-a
  ensure   `verify` on host-a exits 0
  else     stop
```
"""

KNOWN = {"ops", "ops-curator"}


def parse(text=BLOCKS):
    return plan_format.parse(text)


def problems(text=BLOCKS, people=("alice",)):
    p, errors = parse(text)
    if errors:
        return errors
    return plan_format.check(p, KNOWN, set(people), ["exits", "returns", "green"])


class Parse(unittest.TestCase):
    def test_example_parses_and_checks(self):
        p, errors = parse()
        self.assertEqual(errors, [])
        self.assertEqual(problems(), [])
        ids = [s["num"] for s in p["steps"]]
        self.assertEqual(ids, ["0100-preflight", "0200-carried", "0300-carry-opt", "0400-switch", "0500-gateway[gw-1]", "0500-gateway[gw-2]",
                               "0600-accept", "0700-report", "0800-switch-back", "0900-move-back"])

    def test_step_fields(self):
        s = {x["num"]: x for x in parse()[0]["steps"]}
        self.assertEqual(s["0100-preflight"]["do"], "mover verify\nhost-verify before")
        self.assertEqual(s["0100-preflight"]["require"], "host-b is up; the app's containers there are stopped")
        self.assertEqual(s["0100-preflight"]["within"], "10m")
        self.assertEqual((s["0400-switch"]["confirm"], s["0400-switch"]["if_not"]["kind"], s["0400-switch"]["if_not"]["run"]),
                         ("yes", "run", "0800-switch-back"))
        self.assertEqual(s["0300-carry-opt"]["if_not"], {"kind": "fix", "n": 1, "text": "", "run": ""})

    def test_if_branch_waits_for_its_decision(self):
        s = {x["num"]: x for x in parse()[0]["steps"]}
        self.assertEqual(s["0200-carried"]["kind"], "if")
        self.assertEqual(s["0200-carried"]["after"], ["0100-preflight"])
        self.assertEqual(s["0300-carry-opt"]["branch"], ("0200-carried", "then"))
        self.assertIn("0200-carried", s["0300-carry-opt"]["after"])

    def test_loop_is_unrolled_and_after_means_all_iterations(self):
        s = {x["num"]: x for x in parse()[0]["steps"]}
        self.assertIn("on gw-2:", s["0500-gateway[gw-2]"]["do"])
        self.assertEqual(s["0500-gateway[gw-1]"]["after"], ["0400-switch"])
        self.assertEqual(s["0600-accept"]["after"], ["0500-gateway[gw-1]", "0500-gateway[gw-2]"])

    def test_after_inside_a_loop_is_the_same_iteration(self):
        text = BLOCKS.replace('''    else     fix 2
''', '''    else     fix 2
  step 1000-probe
    who:     ops
    say:     does the work
    after:   0500-gateway
    ensure   `curl -s ${gw}` returns 307
    else     stop
''')
        s = {x["num"]: x for x in parse(text)[0]["steps"]}
        self.assertEqual(s["1000-probe[gw-2]"]["after"], ["0500-gateway[gw-2]"])

    def test_recovery_and_noreturn(self):
        p = parse()[0]
        s = {x["num"]: x for x in p["steps"]}
        self.assertEqual(s["0800-switch-back"]["kind"], "recovery")
        self.assertEqual(p["noreturn"], ["0600-accept"])

    def test_loop_confirm_is_one_group(self):
        text = BLOCKS.replace("for gw in gw-1, gw-2:", "for gw in gw-1, gw-2 confirm:")
        s = {x["num"]: x for x in parse(text)[0]["steps"]}
        self.assertEqual(s["0500-gateway[gw-1]"]["confirm"], "yes")
        self.assertTrue(s["0500-gateway[gw-1]"]["group"])
        self.assertEqual(s["0500-gateway[gw-1]"]["group"], s["0500-gateway[gw-2]"]["group"])
        self.assertEqual(parse()[0]["steps"][4]["group"], "")

    def test_table_plans_are_untouched(self):
        from test_plan import EXAMPLE
        p, errors = plan_format.parse(EXAMPLE)
        self.assertEqual(errors, [])
        self.assertNotIn("format", p)


class Say(unittest.TestCase):
    """plan spec (change step-say) — every step says in one line what it does: `say:`."""

    def with_say(self, say, first=True):
        return BLOCKS.replace("say:     does the work", "say:     " + say, 1)

    def say_problems(self, text):
        return [x for x in problems(text) if "say" in x]

    def test_the_example_says_every_step(self):
        p = parse()[0]
        self.assertTrue(all(s.get("say") for s in p["steps"]))
        self.assertEqual(self.say_problems(BLOCKS), [])

    def test_a_step_without_say_is_refused_with_its_line_and_a_sample(self):
        out = self.say_problems(BLOCKS.replace("  say:     does the work\n", "", 1))
        self.assertEqual(len(out), 1, out)
        self.assertRegex(out[0], r"^line \d+: step 0100-preflight: no say")
        self.assertIn("`say:     Roll the release to both hosts`", out[0])  # a sample of the line to write

    def test_an_if_and_a_recovery_say_too(self):
        no = re.sub(r"^ *say: .*\n", "", BLOCKS, flags=re.M)
        out = [x for x in problems(no) if "no say" in x]
        self.assertEqual(len(out), 9, out)  # every step once; the iterations of a loop that say the same are one

    def test_what_a_say_may_not_hold_and_the_message_names_the_sign(self):
        for bad, sign in (("run `ls`", "'`'"), ("a; b", "';'"), ("a | b", "'|'"), ("pay $5", "'$'"), ("say \"hi\"", "'\"'"),
                          ("wait…", "'…'"), ("a \u2010 b", "'\u2010'"), ("a – b", "'–'"), ("a — b", "'—'"), ("a − b", "'−'"),
                          ("ping @all", "'@'"), ("see [x](y)", "'['"), ("a *b*", "'*'"), ("a ~b~", "'~'"), ("a <b>", "'<'"),
                          ("a > b", "'>'"), ("# title", "'#'"), ("a \\ b", "'\\\\'"),
                          ("pay ＄5", "'$'"), ("run ｀ls｀", "'`'"), ("a \u2011 b", "'\u2011'"), ("a ＆ b", "'&'")):  # NFKC first
            out = self.say_problems(self.with_say(bad))
            self.assertEqual(len(out), 1, (bad, out))
            self.assertIn("holds the mark " + sign, out[0], bad)

    def test_the_limit_the_commands_the_names_and_the_empty_lines(self):
        for bad, word in (("x" * 101, "101 characters"), ("make the disk bigger", "reads as a command"),
                          ("git history is cleaned", "reads as a command"), ("Run sudo rm now", "reads as a command"),
                          ("Запустить git push origin main", "reads as a command"), ("see /--force and a?a=--force", "`--`"),
                          ("after 0100-preflight", "names a step"), (".", "no letter or digit"), ("- - -", "no letter or digit"),
                          ("\u200b", "invisible"), ("a\u200bb", "invisible"), ("a\u00a0b", "invisible")):
            out = self.say_problems(self.with_say(bad))
            self.assertEqual(len(out), 1, (bad, out))
            self.assertIn(word, out[0], bad)

    def test_a_say_of_exactly_the_limit_and_plain_words_pass(self):
        for ok in ("x" * 100, "Roll the release to both hosts, one by one (host-a first)", "Подтвердить, что цена не выросла",
                   "Put the tool in place and set the executable bit", "Check 1.2.3 on host-a: it must answer"):
            self.assertEqual(self.say_problems(self.with_say(ok)), [], ok)

    def test_a_say_given_twice_is_an_error_of_the_plan(self):
        text = BLOCKS.replace("  say:     does the work\n", "  say:     one\n  say:     two\n", 1)
        p, errors = parse(text)
        self.assertIsNone(p)
        self.assertTrue(any("say given twice" in e for e in errors), errors)

    def test_every_iteration_of_a_loop_says_after_its_variables_are_put_in(self):
        text = BLOCKS.replace("for gw in gw-1, gw-2:\n  step 0500-gateway\n    who:     ops\n    say:     does the work",
                              "for gw in gw-1, @gw-2:\n  step 0500-gateway\n    who:     ops\n    say:     Reload ${gw}")
        self.assertNotEqual(text, BLOCKS)
        out = self.say_problems(text)
        self.assertEqual(len(out), 1, out)
        self.assertIn("step 0500-gateway[@gw-2]", out[0])  # the second iteration, not the first
        self.assertIn("holds the mark '@'", out[0])
        again = text.replace("@gw-2", "gw-2").replace("Reload ${gw}", "Reload ${gw} after 0100-preflight")
        out = self.say_problems(again)
        self.assertEqual(len(out), 2, out)  # both iterations say a step name
        self.assertTrue(all("names a step" in x for x in out))

    def test_a_value_that_calls_the_channel_is_refused_and_the_plan_stays_a_draft(self):
        text = BLOCKS.replace("say:     does the work", "say:     Restart because ${REASON}", 1).replace("${REASON}", "@all")
        out = self.say_problems(text)
        self.assertEqual(len(out), 1, out)
        self.assertIn("holds the mark '@'", out[0])

    def test_table_plans_have_no_say_and_need_none(self):
        table = ("# Playbook: t\nGoal: g\n\n| # | Step | Who | After | Done when | If not |\n|---|------|-----|-------|-----------|--------|\n"
                 "| 1 | drain host-a | alice | | 0 requests in 5m | stop |\n")
        p, errors = plan_format.parse(table)
        self.assertEqual(errors, [])
        self.assertEqual(plan_format.check(p, {"alice"}, {"alice"}, ["requests"]), [])

    def test_the_cell_of_a_table_plan_is_judged_as_the_line_of_a_card_is(self):
        table = ("# Playbook: t\nGoal: g\n\n| # | Step | Who | After | Done when | If not |\n|---|------|-----|-------|-----------|--------|\n"
                 "| 1 | `curl -s http://h/x` && rm -rf /tmp/x | alice | | 0 requests in 5m | stop |\n"
                 "| 2 | %s | alice | 1 | 0 requests in 5m | stop |\n" % ("w " * 120))
        p, errors = plan_format.parse(table)
        out = plan_format.check(p, {"alice"}, {"alice"}, ["requests"])
        self.assertTrue(any("step 1: a line of the card reads as a command" in x for x in out), out)
        self.assertTrue(any("step 2: " in x and "a line of a step is at most 200" in x for x in out), out)


class Check(unittest.TestCase):
    def test_a_step_without_a_checkable_ensure(self):
        out = problems(BLOCKS.replace("`mover verify` exits 0", "works well"))
        self.assertIn("step 0100-preflight: 'ensure' cannot be checked — give a number, a link, a command or a state "
                      "(line 13): 'works well'", out)

    def test_a_step_without_ensure_or_else(self):
        out = problems(BLOCKS.replace("  ensure   `mover verify` exits 0\n", "").replace("  else     stop\n", "", 1))
        self.assertIn("step 0100-preflight: no ensure", out)
        self.assertIn("step 0100-preflight: no else (fix <N> | rollback (…) | stop | run <recovery>)", out)

    def test_proposal_label_missing(self):
        out = problems(BLOCKS.replace("**Risks.** About a minute of downtime.\n", ""))
        self.assertEqual(out, ["proposal: no Risks"])

    def test_run_to_no_recovery(self):
        out = problems(BLOCKS.replace("else     run 0800-switch-back", "else     run 0100-preflight"))
        self.assertIn("step 0400-switch: else run 0100-preflight — no such recovery", out)
        self.assertIn("recovery 0800-switch-back is never run (no step says else run 0800-switch-back) — if the step that used it is skipped by a when:, the recovery needs the same when:", out)

    def test_rollback_after_noreturn(self):
        out = problems(BLOCKS.replace("  ensure   a link to the post https://chat.example/p/1\n  else     fix 1",
                                      "  ensure   a link to the post https://chat.example/p/1\n  else     rollback (delete)"))
        self.assertEqual(out, ["step 0700-report: else rollback after noreturn 0600-accept — the way back is a recovery "
                               "(else run …)"])

    def test_unexpanded_placeholder(self):
        out = problems(BLOCKS.replace("mover go", "mover go ${NEW_IP}"))
        self.assertIn("step 0400-switch: unexpanded ${NEW_IP}", out)

    def test_if_condition_must_be_checkable_unless_a_person_decides(self):
        vague = BLOCKS.replace("`ssh host-a test -f /opt/app/.deployed-after-leave` exits 0", "it seems so")
        self.assertIn("if 0200-carried (line 23): the condition cannot be checked — give a number, a link, a command or a "
                      "state: 'it seems so'", problems(vague))
        by_person = vague.replace("if 0200-carried: it seems so\n  who:     ops\n  say:     does the work", "if 0200-carried: it seems so\n  who:     alice\n  say:     does the work")
        self.assertEqual(problems(by_person), [])

    def test_bad_statement_and_field(self):
        out = problems(BLOCKS.replace("step 0700-report\n", "stepp report\n"))
        self.assertTrue(any("not a statement" in e for e in out), out)
        out = problems(BLOCKS.replace("  within:  10m\n", "  whithin: 10m\n"))
        self.assertTrue(any("unknown field: whithin: 10m" in e for e in out), out)

    def test_else_forms(self):
        self.assertEqual(plan_blocks._else("rollback (mover rollback)")["text"], "mover rollback")
        self.assertEqual(plan_blocks._else("fix 3")["n"], 3)
        self.assertEqual(plan_blocks._else("jump x")["kind"], "")


if __name__ == "__main__":
    unittest.main()
