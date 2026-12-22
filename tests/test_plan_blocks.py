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


W_HEAD = """# Playbook: drain
Goal: drain the donor
Curator: builder

## Proposal
**Why.** Donors fill up.
**What changes.** Clients move off.
**What does not change.** Nothing.
**Risks.** None.
**Rollback.** Put them back.

```playbook
"""

W_WHILE = W_HEAD + """step 0100-prepare
  who:     builder
  say:     Prepare the donor
  do       prepare
  ensure   ready 1
  else     stop

while 0200-has-clients: the donor has clients
  who:     builder
  say:     Check the donor
  after:   0100-prepare
  within:  30m
  not-before: 09:00
  max:     5
  else     run 0900-reinit
  body
    step 0300-move
      who:     builder
      say:     Move a batch
      do       move batch
      ensure   moved 1
      else     fix 1

    if 0400-retry: the move needs a retry
      who:     builder
      say:     Check the retry
      then
        step 0500-again
          who:     builder
          say:     Move again
          do       move again
          ensure   moved 2
          else     stop
      otherwise
        step 0500-skip
          who:     builder
          say:     Skip the retry
          do       skip retry
          ensure   skipped 1
          else     stop

step 0600-done
  who:     builder
  say:     Finish
  after:   0200-has-clients
  ensure   done 1
  else     stop

recovery 0900-reinit
  who:     builder
  say:     Reinit the donor
  do       reinit
  ensure   reinit 1
  else     stop
```
"""

W_DO = W_HEAD + """step 0100-prepare
  who:     builder
  say:     Prepare the donor
  do       prepare
  ensure   ready 1
  else     stop

do 0200-more: there are more clients
  who:     builder
  say:     Check again
  after:   0100-prepare
  max:     3
  body
    step 0300-clean
      who:     builder
      say:     Clean temp
      do       clean
      ensure   clean 0
      else     stop
```
"""


def _wparse(text=W_WHILE):
    return plan_format.parse(text)


def _wproblems(text=W_WHILE):
    p, errors = _wparse(text)
    if errors:
        return errors
    return plan_format.check(p, {"builder"}, {"alice"}, ["exits", "ready", "moved", "done", "reinit", "clients", "retry"])


class WhileLoops(unittest.TestCase):
    """plan spec — loops by a condition: while and do ... while."""

    def setUp(self):
        from aipb import plan_store as _ps
        from aipb import plan_when as _pw
        globals()["plan_store"] = _ps
        globals()["plan_when"] = _pw
    def test_while_parses_with_body_loop_key_and_else(self):
        p, errors = _wparse()
        self.assertEqual(errors, [])
        st = {s["num"]: s for s in p["steps"]}
        c = st["0200-has-clients"]
        self.assertEqual(c["kind"], "while")
        self.assertEqual(c["what"], "while 0200-has-clients: the donor has clients")
        self.assertEqual(c["done"], "the donor has clients")
        self.assertEqual(c["loop"], {"mode": "while", "max": 5,
                                     "body": ["0300-move", "0400-retry", "0500-again", "0500-skip"]})
        self.assertEqual(c["if_not"], {"kind": "run", "n": 0, "text": "", "run": "0900-reinit"})
        self.assertEqual((c["who"], c["say"], c["within"], c["not_before"], c["confirm"], c["require"], c["do"], c["group"]),
                         ("builder", "Check the donor", "30m", "09:00", "", "", "", ""))
        self.assertEqual(c["after"], ["0100-prepare"])
        for n in ("0300-move", "0400-retry", "0500-again", "0500-skip"):
            self.assertEqual(st[n]["loop"], "0200-has-clients", n)
        self.assertEqual(st["0400-retry"]["kind"], "if")
        self.assertEqual(st["0500-again"]["branch"], ("0400-retry", "then"))
        self.assertEqual(st["0100-prepare"].get("loop"), None)
        self.assertEqual(st["0600-done"]["after"], ["0200-has-clients"])
        self.assertEqual(_wproblems(), [])

    def test_do_parses_with_mode_do(self):
        p, errors = _wparse(W_DO)
        self.assertEqual(errors, [])
        st = {s["num"]: s for s in p["steps"]}
        c = st["0200-more"]
        self.assertEqual((c["kind"], c["what"], c["loop"]),
                         ("while", "do 0200-more: there are more clients", {"mode": "do", "max": 3, "body": ["0300-clean"]}))
        self.assertEqual(c["if_not"], {"kind": "", "n": 0, "text": "", "run": ""})
        self.assertEqual(st["0300-clean"]["loop"], "0200-more")
        self.assertEqual(_wproblems(W_DO), [])

    def test_else_fix_and_bad_max_are_refused(self):
        base = W_DO.replace("max:     3\n", "")
        self.assertTrue(any("a do takes max: <N>" in e for e in _wparse(base)[1]), _wparse(base)[1])
        for bad in ("0", "-1", "two", ""):
            t = W_DO.replace("max:     3", "max:     %s" % bad if bad else "max:")
            out = _wparse(t)[1]
            self.assertTrue(any("a do takes max: <N>" in e for e in out), (bad, out))
        fix = W_DO.replace("  max:     3\n", "  max:     3\n  else     fix 2\n")
        self.assertTrue(any("fix" in e for e in _wparse(fix)[1]), _wparse(fix)[1])
        bad_else = W_DO.replace("  max:     3\n", "  max:     3\n  else     jump\n")
        self.assertTrue(any("else" in e for e in _wparse(bad_else)[1]), _wparse(bad_else)[1])

    def test_nested_loops_are_refused_and_loop_in_an_if_branch_is_allowed(self):
        inner = W_WHILE.replace("    step 0300-move\n      who:     builder\n      say:     Move a batch\n      do       move batch\n      ensure   moved 1\n      else     fix 1\n",
                              "    while 0300-move: clients remain\n      who:     builder\n      say:     Loop inside\n      max:     2\n      body\n        step 0350-work\n          who:     builder\n          say:     Work\n          ensure   done 1\n          else     stop\n")
        out = _wparse(inner)[1]
        self.assertTrue(any("a loop inside a loop is not allowed" in e for e in out), out)
        for_stmt = W_WHILE.replace("    step 0300-move\n      who:     builder\n      say:     Move a batch\n      do       move batch\n      ensure   moved 1\n      else     fix 1\n",
                                 "    for gw in a, b:\n      step 0350-work\n        who:     builder\n        say:     Work\n        ensure   done 1\n        else     stop\n")
        self.assertTrue(any("a loop inside a loop is not allowed" in e for e in _wparse(for_stmt)[1]), _wparse(for_stmt)[1])
        in_if = W_WHILE.replace("step 0600-done\n", "if 0700-check: some check\n  who:     builder\n  say:     Check\n  then\n    while 0750-loop: still more\n      who:     builder\n      say:     Drain\n      max:     2\n      body\n        step 0760-work\n          who:     builder\n          say:     Work\n          ensure   done 1\n          else     stop\n\nstep 0600-done\n")
        p, errors = _wparse(in_if)
        self.assertEqual(errors, [])
        st = {s["num"]: s for s in p["steps"]}
        self.assertEqual(st["0750-loop"]["loop"]["body"], ["0760-work"])
        self.assertEqual(st["0760-work"]["loop"], "0750-loop")
        self.assertEqual(st["0750-loop"]["branch"], ("0700-check", "then"))

    def test_when_on_a_loop_header_and_other_fields_are_refused(self):
        for field, fragment in (("when:", "when:    ROLL=yes"), ("confirm:", "confirm: yes"),
                                ("do", "do       move batch"), ("require", "require  a host"),
                                ("ensure", "ensure   moved 1"), ("body", "else     stop")):
            t = W_DO.replace("  max:     3\n", "  max:     3\n  %s\n" % fragment) if field != "body" else W_DO.replace("  max:     3\n  body", "  max:     3\n  ensure   x\n  body")
            out = _wparse(t)[1]
            self.assertTrue(out, (field, out))

    def test_while_without_a_body_is_refused(self):
        no_body = W_DO.replace("  body\n    step 0300-clean\n      who:     builder\n      say:     Clean temp\n      do       clean\n      ensure   clean 0\n      else     stop\n", "")
        self.assertTrue(any("no body" in e for e in _wparse(no_body)[1]), _wparse(no_body)[1])

    def test_who_say_and_after_to_a_body_step_are_checked(self):
        no_who = W_WHILE.replace("while 0200-has-clients: the donor has clients\n  who:     builder\n", "while 0200-has-clients: the donor has clients\n")
        p, errors = _wparse(no_who)
        self.assertEqual(errors, [])
        self.assertIn("step 0200-has-clients: no actor (Who)", plan_format.check(p, {"builder"}, {"alice"}, ["exits", "ready", "moved", "done", "reinit", "clients", "retry"]))
        no_say = W_DO.replace("  say:     Check again\n", "")
        p, errors = _wparse(no_say)
        self.assertEqual(errors, [])
        self.assertTrue(any("step 0200-more: no say" in x for x in plan_format.check(p, {"builder"}, {"alice"}, ["exits", "ready", "moved", "done", "reinit", "clients", "retry"])), plan_format.check(p, {"builder"}, {"alice"}, ["exits", "ready", "moved", "done", "reinit", "clients", "retry"]))
        outside = W_WHILE.replace("  after:   0200-has-clients\n", "  after:   0300-move\n")
        out = _wproblems(outside)
        self.assertTrue(any("step 0600-done" in e and "0300-move" in e and "body" in e for e in out), out)

    def test_fingerprint_changes_with_max_and_body(self):
        p, _ = _wparse()
        c = next(s for s in p["steps"] if s["num"] == "0200-has-clients")
        other_max, _ = _wparse(W_WHILE.replace("max:     5", "max:     6"))
        c2 = next(s for s in other_max["steps"] if s["num"] == "0200-has-clients")
        self.assertNotEqual(plan_store.step_fp(c), plan_store.step_fp(c2))
        moved_say = W_WHILE.replace("say:     Check the donor", "say:     Look at the donor")
        c3 = next(s for s in _wparse(moved_say)[0]["steps"] if s["num"] == "0200-has-clients")
        self.assertEqual(plan_store.step_fp(c), plan_store.step_fp(c3))

    def test_when_inside_a_loop_body_filters_and_removes_an_empty_loop(self):
        t = W_DO.replace("    step 0300-clean\n", "    step 0300-clean\n      when:    DO_CLEAN=yes\n")
        text, probs = plan_when.filter_text(t, {"DO_CLEAN": "no"})
        self.assertEqual(probs, [])
        plan, errors = plan_format.parse(text)
        self.assertEqual(errors, [])
        self.assertNotIn("0200-more", [s["num"] for s in plan["steps"]])
        text, probs = plan_when.filter_text(t, {"DO_CLEAN": "yes"})
        plan, errors = plan_format.parse(text)
        self.assertEqual(errors, [])
        self.assertIn("0300-clean", [s["num"] for s in plan["steps"]])


if __name__ == "__main__":
    unittest.main()
