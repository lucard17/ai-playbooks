"""playbook spec (change playbook-autorun) — a concept the person agreed to once: its runs start on their own, inside bounds.

The person gives the standing agreement (`/playbook autorun <concept>`, the prompt hook only); a named bot session whose
role is in `by:` creates a run with `aipb playbook new --case <dir>`; inside the bounds the tool records the run's `approve`
(`via: autorun`), outside them the run is a draft with the reason."""

import io
import json
import os
import shutil
import subprocess
import sys
import threading
import time
import unittest
from contextlib import redirect_stderr

from aipb import config, plan_autorun, plan_format, plan_handover, plan_source, procs
from aipb import plan as cli
from aipb import plan_store as ps
from test_plan import SIDS, PlanWorld, pb

CONCEPT = """# Playbook: restart a service
Goal: the service answers again after a restart

autorun:
  by:     devops
  values: HOST in (host-a, host-b); SERVICE in (api, worker); REASON any
  limit:  2 per 1d

## Proposal
**Why.** A service that fails its health check is restarted by a bot.
**What changes.** One restart of one service on one host.
**What does not change.** Configuration and data.
**Risks.** A second of downtime.
**Rollback.** Start the service again.

```playbook
step 0100-restart
  who:     builder
  say:     does the work
  do       on ${HOST}: `systemctl restart ${SERVICE}` because ${REASON}
  ensure   `curl -s http://${HOST}/health` returns 200
  else     stop
```
"""

PERSON_STEP = """
step 0200-accept
  who:     alice
  say:     does the work
  after:   0100-restart
  ensure   alice confirms in the chat https://chat.example/p/1
  else     stop
```
"""

TABLE = """# Playbook: restart a service
Goal: the service answers again

autorun:
  by:     devops
  values: HOST in (host-a, host-b)
  limit:  2 per 1d

| # | Step | Who | After | Done when | If not |
|---|------|-----|-------|-----------|--------|
| 1 | restart the service | builder | | `curl -s http://${HOST}/health` returns 200 | stop |
"""

VALUES = "# concept: work-plans/restart-service/plan.md\nHOST=host-a\nSERVICE=api\nREASON=health-check-red\n"
BOT = "worker-7"
BOT_SID = SIDS[BOT]
NAME = "restart-service"
BLOCK_ONLY = "autorun:\n  by:     devops\n  values: HOST in (host-a, host-b)\n  limit:  2 per 1d\n"


class Autorun(PlanWorld):
    def setUp(self):
        super().setUp()
        self.repo = os.path.join(self.tmp, "repo")
        subprocess.run(["git", "init", "-q", self.repo], check=True)
        self.dir = os.path.join(self.repo, "work-plans", NAME)
        self.concept = os.path.join(self.dir, "plan.md")
        self.script = os.path.join(self.dir, "scripts", "restart.sh")
        self.write(self.concept, CONCEPT)
        self.write(self.script, "#!/bin/sh\nsystemctl restart \"$1\"\n")
        self.config({"playbook": {"concept_dirs": [os.path.join(self.repo, "work-plans")]}}, user=True)
        self.aimost(known={n: {"inbox": True, "wakes_closed": True} for n in ("builder", "ai-most", "devops")})
        self.n = 0
        self.cfg = config.load()

    # helpers
    def person(self, text="/playbook autorun " + NAME, chain=True):
        if chain:  # the person's own session: a plain interactive claude, whatever a bot did before in this test
            self.claude_above(["claude"])
        return cli.handle_prompt({"session_id": "human-sid", "prompt": text, "cwd": self.project})

    def agree_concept(self):
        out = self.person()
        self.assertIn("autorun agreed", out)
        return out

    def case(self, values=VALUES, label=None):
        self.n += 1
        label = label or "run-%d" % self.n
        d = os.path.join(self.dir, "runs", "20261206-03%02d_%s" % (self.n, label))
        self.write(os.path.join(d, "values.env"), values)
        return d

    def new(self, case, *extra, who=BOT):
        if who:
            self.as_(who)
        else:
            os.environ.pop("CLAUDE_CODE_SESSION_ID", None)
        return pb("new", "--case", case, *extra)

    def approvals(self, name):
        return [r for r in ps.journal(name) if r.get("ev") == "approve"]

    def set_concept(self, text):
        self.write(self.concept, text)

    def problems(self, text=None):
        if text is not None:
            self.set_concept(text)
        return plan_autorun.concept_check(config.load(), self.concept)

    def started(self, label="r"):
        case = self.case(label=label)
        rc, out, err = self.new(case)
        self.assertEqual(rc, 0, err)
        return plan_source.case_name(case)

    def drafted(self, case, rc=3):
        got, out, err = self.new(case)
        self.assertEqual(got, rc, err)
        return plan_source.case_name(case), err


class Block(PlanWorld):
    """task 2.1: the `autorun:` block parses; a bad one is a problem."""

    def test_the_block_parses(self):
        block, errors = plan_autorun.parse_block(CONCEPT)
        self.assertEqual(errors, [])
        self.assertEqual(block["by"], ["devops"])
        self.assertEqual(block["values"]["HOST"], ("in", ["host-a", "host-b"]))
        self.assertEqual(block["values"]["REASON"][0], "any")
        self.assertEqual(block["limit"][:2], (2, 86400))

    def test_matches_and_other_periods(self):
        text = BLOCK_ONLY.replace("HOST in (host-a, host-b)", "HOST matches /host-[a-z]/; N any").replace("2 per 1d", "5 per 1h")
        block, errors = plan_autorun.parse_block(text)
        self.assertEqual(errors, [])
        self.assertEqual(block["values"]["HOST"], ("matches", "host-[a-z]"))
        self.assertEqual(block["limit"][:2], (5, 3600))

    def test_no_block_is_not_an_error(self):
        self.assertEqual(plan_autorun.parse_block("# Playbook: x\nGoal: y\n"), (None, []))
    def test_a_flexible_concept_without_a_contract_sha_is_refused_cleanly(self):
        path = os.path.join(self.tmp, "plans", "bad.md")
        bad = CONCEPT.replace("Goal: the service answers again after a restart\n",
                              "Goal: the service answers again after a restart\nMode: ${MODE}\n", 1)
        self.write(path, bad)
        ok, msg = plan_autorun.person_verb(config.load(), path, False, "sid", "alice")
        self.assertFalse(ok)
        self.assertIn("contract sha", msg)
        rc, _out, err = pb("show", "concept", path)
        self.assertEqual(rc, 1)
        self.assertIn("contract sha", err)


    def test_a_bad_block(self):
        for bad, what in ((BLOCK_ONLY.replace("  limit:  2 per 1d\n", ""), "limit"),
                          (BLOCK_ONLY.replace("2 per 1d", "many"), "limit"),
                          (BLOCK_ONLY.replace("2 per 1d", "0 per 1d"), "limit"),
                          (BLOCK_ONLY.replace("2 per 1d", "2 per week"), "limit"),
                          (BLOCK_ONLY.replace("  by:     devops\n", ""), "by"),
                          (BLOCK_ONLY.replace("HOST in (host-a, host-b)", "HOST is host-a"), "values"),
                          (BLOCK_ONLY.replace("HOST in (host-a, host-b)", "HOST in (host-a, )"), "values"),
                          (BLOCK_ONLY.replace("HOST in (host-a, host-b)", "HOST matches /(/"), "values"),
                          (BLOCK_ONLY.replace("HOST in (host-a, host-b)", "HOST in (a b$c)"), "values"),
                          (BLOCK_ONLY + "  colour: red\n", "colour")):
            block, errors = plan_autorun.parse_block(bad)
            self.assertTrue(any(what in e for e in errors), (bad, errors))

    def test_go_none_and_limit_none_parse(self):
        block, errors = plan_autorun.parse_block(BLOCK_ONLY.replace("  limit:  2 per 1d\n", "  limit:  none\n  go:     none\n"))
        self.assertEqual(errors, [])
        self.assertEqual(block["go"], "none")
        self.assertEqual(block["limit"], (0, 0, "none"))
        block, errors = plan_autorun.parse_block(BLOCK_ONLY.replace("2 per 1d", "none"))
        self.assertEqual(errors, [])
        self.assertEqual(block["go"], "")
        self.assertEqual(block["limit"], (0, 0, "none"))
        block, errors = plan_autorun.parse_block(BLOCK_ONLY + "  go:     none\n")
        self.assertEqual(errors, [])
        self.assertEqual(block["go"], "none")
        self.assertEqual(block["limit"][:2], (2, 86400))
        block, errors = plan_autorun.parse_block(BLOCK_ONLY)
        self.assertEqual(block["go"], "")

    def test_a_bad_go_or_none_limit_is_refused(self):
        for bad, what in ((BLOCK_ONLY + "  go:     approvers\n", "autorun go: must be none — leave the line out for the go card"),
                          (BLOCK_ONLY + "  go:\n", "autorun go: must be none — leave the line out for the go card"),
                          (BLOCK_ONLY + "  go:     none\n  go:     none\n", "autorun: go: given twice"),
                          (BLOCK_ONLY + "  limit:  none\n", "autorun: limit: given twice"),
                          (BLOCK_ONLY.replace("2 per 1d", "none per 1d"), "limit")):
            block, errors = plan_autorun.parse_block(bad)
            self.assertIsNone(block, (bad, errors))
            self.assertTrue(any(what in e for e in errors), (bad, errors))

    def test_term_parses_and_has_a_week_at_most(self):
        block, errors = plan_autorun.parse_block(BLOCK_ONLY)
        self.assertEqual((errors, block["term"]), ([], (0, "")))
        for line, want in (("12h", (43200, "12h")), ("7d", (604800, "7d")), ("90m", (5400, "90m"))):
            block, errors = plan_autorun.parse_block(BLOCK_ONLY + "  term:   %s\n" % line)
            self.assertEqual(errors, [], line)
            self.assertEqual(block["term"], want, line)
        block, errors = plan_autorun.parse_block(BLOCK_ONLY + "  term:   8d\n")
        self.assertIsNone(block)
        self.assertEqual(errors, ["autorun term: at most 7d — a card lives a week at most"])
        for bad in ("30s", "abc", "0h", ""):
            block, errors = plan_autorun.parse_block(BLOCK_ONLY + "  term:   %s\n" % bad)
            self.assertIsNone(block, bad)
            self.assertTrue(any(e.startswith("autorun term: a duration like 12h, 2d (m, h, d); got ") for e in errors), (bad, errors))
        block, errors = plan_autorun.parse_block(BLOCK_ONLY + "  term:   1h\n  term:   2h\n")
        self.assertIsNone(block)
        self.assertIn("autorun: term: given twice", errors)
        block, errors = plan_autorun.parse_block(BLOCK_ONLY + "  colour: red\n")
        self.assertTrue(any("is not by:, values:, limit:, go: or term:" in e for e in errors), errors)
        for secs, label, want in ((300, "5m", ["5m"]), (1800, "30m", ["30m"]), (3600, "1h", ["30m", "1h"]),
                                  (5400, "90m", ["30m", "1h", "90m"]), (43200, "12h", ["30m", "1h", "2h", "4h", "8h", "12h"])):
            opts = plan_autorun.term_options(secs, label)
            self.assertEqual([o["label"] for o in opts], want, (secs, label))
            self.assertTrue(all(o["secs"] < secs for o in opts[:-1]), (secs, label, opts))

    def test_a_tag_not_lowercase_is_refused(self):
        plan, errors = plan_format.parse(CONCEPT.replace("autorun:", "tags: WEB\n\nautorun:"))
        self.assertEqual(errors, [])
        out = plan_format.check(plan, ["devops", "builder"], [], [])
        self.assertTrue(any("tags: 'WEB' is not a tag name" in x for x in out), out)


class Check(Autorun):
    """task 1.1: `check` of the concept — every value bounded, the block valid, `by:` known and not a person."""

    def test_the_example_passes(self):
        self.assertEqual(self.problems(), [])

    def test_a_value_the_block_does_not_name_is_refused(self):
        out = self.problems(CONCEPT.replace("; REASON any", ""))
        self.assertTrue(any("${REASON}" in p and "not bounded" in p for p in out), out)

    def test_a_bad_limit_is_refused(self):
        out = self.problems(CONCEPT.replace("2 per 1d", "lots"))
        self.assertTrue(any("limit" in p for p in out), out)
        out = self.problems(CONCEPT.replace("  limit:  2 per 1d\n", ""))
        self.assertTrue(any("limit" in p for p in out), out)

    def test_go_none_and_limit_none_pass_check(self):
        self.assertEqual(self.problems(CONCEPT.replace("  limit:  2 per 1d\n", "  limit:  none\n  go:     none\n")), [])

    def test_a_bad_go_is_refused_by_check(self):
        out = self.problems(CONCEPT.replace("  limit:  2 per 1d\n", "  limit:  2 per 1d\n  go:     approvers\n"))
        self.assertTrue(any("must be none" in p for p in out), out)

    def test_an_unknown_by_is_refused(self):
        out = self.problems(CONCEPT.replace("by:     devops", "by:     ghost"))
        self.assertTrue(any("ghost" in p and "unknown" in p for p in out), out)

    def test_a_person_in_by_is_refused(self):
        out = self.problems(CONCEPT.replace("by:     devops", "by:     devops, alice"))
        self.assertTrue(any("alice" in p and "person" in p for p in out), out)

    def test_an_include_may_not_carry_the_block(self):
        frag = os.path.join(self.dir, "frag.md")
        self.write(frag, BLOCK_ONLY)
        out = self.problems(CONCEPT.replace("autorun:\n  by:     devops\n  values: HOST in (host-a, host-b); SERVICE in (api, worker); "
                                            "REASON any\n  limit:  2 per 1d\n",
                                            "# include: work-plans/restart-service/frag.md\n"))
        self.assertTrue(any("include" in p and "autorun" in p for p in out), out)

    def test_a_person_step_is_a_warning_not_a_refusal(self):
        self.set_concept(CONCEPT.replace("  else     stop\n```\n", "  else     stop\n" + PERSON_STEP))
        self.assertEqual(plan_autorun.concept_check(config.load(), self.concept), [])
        self.assertTrue(any("stops for a person at step `0200-accept`" in w for w in plan_autorun.concept_warnings(
            config.load(), self.concept)))

    def test_a_concept_with_old_ids_is_refused(self):
        # change numbered-step-ids: every run of such a concept would be refused by check
        old = CONCEPT.replace("0100-restart", "restart")
        out = self.problems(old)
        self.assertTrue(any("nnnn-" in p for p in out), out)
        self.assertEqual([p for p in self.problems(CONCEPT) if "nnnn-" in p or "bare" in p], [])

    def test_a_concept_with_a_bare_step_name_is_refused(self):
        out = self.problems(CONCEPT.replace("**Rollback.** Start", "**Rollback.** Undo 0100-restart. Start"))
        self.assertTrue(any("bare" in p for p in out), out)


class Positions(Autorun):
    """review attack: a value in who / after / within / else / for / if / a table cell / the title / the block changes the
    structure, not a parameter."""

    def refused(self, text, where):
        out = self.problems(text)
        self.assertTrue(any(where in p for p in out), (where, out))

    def test_who(self):
        self.refused(CONCEPT.replace("who:     builder", "who:     ${WHO}").replace("REASON any", "REASON any; WHO any"), "who")

    def test_after(self):
        self.refused(CONCEPT.replace("  who:     builder\n", "  who:     builder\n  after:   ${AFTER}\n")
                     .replace("REASON any", "REASON any; AFTER any"), "after")

    def test_within(self):
        self.refused(CONCEPT.replace("  who:     builder\n", "  who:     builder\n  within:  ${T}\n")
                     .replace("REASON any", "REASON any; T any"), "within")

    def test_else(self):
        self.refused(CONCEPT.replace("else     stop", "else     ${E}").replace("REASON any", "REASON any; E any"), "else")

    def test_for(self):
        text = CONCEPT.replace("step 0100-restart\n  who:     builder\n  say:     does the work\n  do       on ${HOST}: `systemctl restart ${SERVICE}` because "
                               "${REASON}\n  ensure   `curl -s http://${HOST}/health` returns 200\n  else     stop\n",
                               "for h in ${HOSTS}:\n  step 0100-restart\n    who:     builder\n    say:     does the work\n    do       restart on ${h}\n"
                               "    ensure   `curl -s http://${h}/health` returns 200\n    else     stop\n")
        self.refused(text.replace("REASON any", "REASON any; HOSTS any"), "for")

    def test_if(self):
        text = CONCEPT.replace("  else     stop\n```\n", "  else     stop\n\nif up: `curl -s http://${HOST}/health` returns 200\n"
                               "  who:     builder\n  after:   0100-restart\n  then\n    step again\n      who:     builder\n      say:     does the work\n"
                               "      do       restart again\n      ensure   `curl -s http://host-a/health` returns 200\n"
                               "      else     stop\n```\n")
        self.refused(text, "if")

    def test_the_title_and_the_goal_and_the_block_itself(self):
        self.refused(CONCEPT.replace("# Playbook: restart a service", "# Playbook: restart ${SERVICE}"), "title")
        self.refused(CONCEPT.replace("Goal: the service", "Goal: ${SERVICE} the service"), "outside")
        self.refused(CONCEPT.replace("2 per 1d", "${REASON} per 1d"), "outside")

    def test_a_table_cell_other_than_done_when(self):
        self.refused(TABLE.replace("restart the service", "restart ${HOST}"), "Step")
        self.refused(TABLE.replace("| builder |", "| ${HOST} |"), "Who")
        self.refused(TABLE.replace("| stop |", "| ${HOST} |"), "If not")
        self.assertEqual(self.problems(TABLE), [])  # the Done-when cell may hold it

    def test_do_ensure_and_require_may(self):
        self.assertEqual(self.problems(CONCEPT.replace("  do       on", "  require  ${HOST} answers ping 1\n  do       on")), [])


class Standing(Autorun):
    """task 1.1: the person gives the standing agreement; no command does; an edit or `off` withdraws it."""

    def standing(self):
        return plan_autorun.read_standing(self.concept)

    def test_the_person_agrees_and_the_answer_names_the_concept(self):
        out = self.person()
        d8 = plan_source.concept_digest(self.concept)[:8]
        self.assertTrue(out.startswith("⚙️ /playbook autorun: "), out)
        self.assertIn(os.path.realpath(self.concept), out)
        self.assertIn(d8, out)
        self.assertIn("Relay", out)
        st = self.standing()
        self.assertEqual((st["by"], st["digest"], st["active"]), ("alice", plan_source.concept_digest(self.concept), True))
        self.assertEqual(st["path"], os.path.realpath(self.concept))

    def test_no_command_writes_it(self):
        for argv in (["autorun", NAME], ["autorun", NAME, "off"], ["agree", "concept", NAME]):
            self.assertEqual(pb(*argv)[0], 2, argv)
        self.assertIsNone(self.standing())
        self.assertIsNone(cli.handle_prompt({"session_id": "x", "prompt": "please /playbook autorun " + NAME, "cwd": self.project}))
        self.assertIsNone(self.standing())

    def test_the_prefixed_form_and_the_agree_verb_are_separate(self):
        self.assertIn("autorun agreed", self.person("/ai-playbooks:playbook autorun " + NAME))
        # `/playbook agree concept …` is a step's ok in the old grammar, never the standing agreement
        out = self.person("/playbook agree " + NAME)
        self.assertNotIn("autorun agreed", out or "")

    def test_the_agreement_line_names_no_limit_and_no_go_card(self):
        self.set_concept(CONCEPT.replace("  limit:  2 per 1d\n", "  limit:  none\n  go:     none\n"))
        out = self.person()
        self.assertIn("autorun agreed", out)
        self.assertIn("no limit", out)
        self.assertIn("runs start without a go card", out)
        self.assertNotIn("limit none", out)

    def test_the_agreement_line_of_an_ordinary_concept_names_the_limit(self):
        out = self.person()
        self.assertIn("limit 2 per 1d", out)
        self.assertNotIn("without a go card", out)

    def test_a_concept_that_fails_check_is_not_agreed(self):
        self.set_concept(CONCEPT.replace("; REASON any", ""))
        out = self.person()
        self.assertIn("not agreed", out)
        self.assertIn("not bounded", out)
        self.assertIsNone(self.standing())

    def test_an_unknown_concept(self):
        self.assertIn("no concept", self.person("/playbook autorun nothing-here"))

    def test_an_edit_of_the_concept_an_include_or_a_script_withdraws_it(self):
        frag = os.path.join(self.dir, "frag.md")
        self.write(frag, "step 0100-restart\n  who:     builder\n  say:     does the work\n  do       on ${HOST}: `systemctl restart ${SERVICE}` because ${REASON}\n"
                         "  ensure   `curl -s http://${HOST}/health` returns 200\n  else     stop\n")
        body = CONCEPT.split("```playbook\n")[0] + "```playbook\n# include: work-plans/restart-service/frag.md\n```\n"
        self.set_concept(body)
        self.agree_concept()
        self.assertTrue(plan_autorun.standing_valid(self.standing(), plan_source.concept_digest(self.concept)))
        for path, edit in ((self.concept, body + "\nnote\n"), (frag, self.read(frag) + "# x\n"),
                           (self.script, "#!/bin/sh\nrm -rf /\n")):
            old = self.read(path)
            self.write(path, edit)
            self.assertFalse(plan_autorun.standing_valid(self.standing(), plan_source.concept_digest(self.concept)), path)
            self.write(path, old)
            self.assertTrue(plan_autorun.standing_valid(self.standing(), plan_source.concept_digest(self.concept)), path)

    def test_a_new_file_beside_the_concept_withdraws_it(self):
        self.agree_concept()
        self.write(os.path.join(self.dir, "scripts", "extra.sh"), "echo x\n")
        self.assertFalse(plan_autorun.standing_valid(self.standing(), plan_source.concept_digest(self.concept)))

    def test_off_withdraws_and_is_sticky_for_that_digest(self):
        self.agree_concept()
        out = self.person("/playbook autorun %s off" % NAME)
        self.assertIn("off", out)
        self.assertFalse(plan_autorun.standing_valid(self.standing(), plan_source.concept_digest(self.concept)))
        name, err = self.drafted(self.case())
        self.assertIn("standing agreement", err)
        self.assertIn("autorun agreed", self.person())  # the person may agree again explicitly
        self.assertEqual(self.new(self.case())[0], 0)

    def test_off_does_not_stop_a_run_already_started(self):
        self.agree_concept()
        name = self.started()
        self.person("/playbook autorun %s off" % NAME)
        self.assertTrue(cli.load(name)[3]["current"])
        self.as_("builder")
        self.assertEqual(pb("start", name, "0100-restart")[0], 0)

    def test_aba_only_the_latest_agreed_version_counts(self):
        v1 = self.read(self.concept)
        self.agree_concept()
        v2 = v1.replace("A second of downtime.", "Two seconds of downtime.")
        self.set_concept(v2)
        self.agree_concept()
        self.set_concept(v1)  # revert to v1: it was agreed once, but it is not the latest
        name, err = self.drafted(self.case())
        self.assertIn("changed after the standing agreement", err)
        self.assertEqual(self.approvals(name), [])

    def test_two_concepts_with_one_name_are_refused(self):
        self.write(os.path.join(self.repo, "work-plans", NAME + ".md"), CONCEPT)
        out = self.person()
        self.assertIn(self.concept, out)
        self.assertIn(os.path.join(self.repo, "work-plans", NAME + ".md"), out)
        self.assertIsNone(self.standing())

    def test_a_concept_through_a_symlink_is_refused(self):
        os.symlink(self.dir, os.path.join(self.repo, "work-plans", "linked"))
        out = self.person("/playbook autorun linked")
        self.assertIn("symlink", out)
        self.assertIsNone(plan_autorun.read_standing(os.path.join(self.repo, "work-plans", "linked", "plan.md")))
        os.symlink(self.concept, os.path.join(self.repo, "work-plans", "lnk.md"))
        self.assertIn("symlink", self.person("/playbook autorun lnk"))

    def test_concepts_lists_the_status(self):
        rc, out, err = pb("concepts")
        self.assertEqual(rc, 0, err)
        self.assertRegex(out, r"%s\s+not agreed" % NAME)
        self.agree_concept()
        self.assertRegex(pb("concepts")[1], r"%s\s+agreed @%s" % (NAME, plan_source.concept_digest(self.concept)[:8]))
        self.write(self.script, "changed\n")
        self.assertRegex(pb("concepts")[1], r"%s\s+withdrawn" % NAME)
        self.write(self.script, "#!/bin/sh\nsystemctl restart \"$1\"\n")
        self.person("/playbook autorun %s off" % NAME)
        self.assertRegex(pb("concepts")[1], r"%s\s+off" % NAME)

    def test_show_concept_prints_what_the_person_agrees_to(self):
        rc, out, err = pb("show", "concept", NAME)
        self.assertEqual(rc, 0, err)
        for want in ("autorun:", "by:     devops", "${HOST}", "HOST in (host-a, host-b)", "concept-file:scripts/restart.sh",
                     "sha256", os.path.realpath(self.concept), "limit:  2 per 1d"):
            self.assertIn(want, out)
        self.assertEqual(pb("show", "concept", "nothing-here")[0], 1)

    def test_term_is_shown_and_agreed_with_an_until(self):
        self.set_concept(CONCEPT.replace("  limit:  2 per 1d\n", "  limit:  2 per 1d\n  term:   12h\n"))
        base = 1796000000
        os.environ["AIPB_NOW"] = str(base)
        out = self.person()
        self.assertIn("autorun agreed", out)
        self.assertIn("term 12h", out)
        st = self.standing()
        self.assertEqual((st["until"], st["term"]), (base + 43200, "12h"))
        with open(os.path.join(os.environ["AIPB_DATA_DIR"], "concepts", plan_autorun.cid(self.concept) + ".history.jsonl"), encoding="utf-8") as f:
            hist = [json.loads(l) for l in f]
        self.assertEqual(hist[-1]["until"], base + 43200)
        out = pb("show", "concept", NAME)[1]
        self.assertIn("term", out)
        self.assertIn("12h", out)
        self.assertRegex(pb("concepts")[1], r"%s\s+agreed .*term 12h" % NAME)
        # the term ends: a run becomes a draft saying it expired, and the status reads expired
        os.environ["AIPB_NOW"] = str(base + 43201)
        self.assertFalse(plan_autorun.standing_valid(self.standing(), plan_source.concept_digest(self.concept)))
        self.assertEqual(plan_autorun.status(config.load(), self.concept)[0], "expired")
        name, err = self.drafted(self.case())
        self.assertIn("has expired (term 12h)", err)
        self.assertRegex(pb("concepts")[1], r"%s\s+expired — the term ended" % NAME)
        # the person agrees again and a new run starts
        os.environ["AIPB_NOW"] = str(base + 43202)
        self.agree_concept()
        self.assertEqual(self.new(self.case(label="again"))[0], 0)


class Runs(Autorun):
    """task 1.1: a run by a listed bot inside the bounds is agreed by the standing agreement and starts; else a draft."""

    def setUp(self):
        super().setUp()
        self.agree_concept()

    def test_a_run_inside_the_bounds_is_agreed_and_starts(self):
        case = self.case()
        rc, out, err = self.new(case)
        self.assertEqual(rc, 0, err)
        name = plan_source.case_name(case)
        st = cli.load(name)[3]
        self.assertTrue(st["current"])
        (a,) = self.approvals(name)
        std = plan_autorun.read_standing(self.concept)
        self.assertEqual((a["by"], a["via"], a["standing_by"], a["standing"]), (BOT, "autorun", "alice", std["digest"]))
        self.assertEqual(a["values"]["REASON"], "health-check-red")
        self.assertEqual(st["agreed"]["sid"], BOT_SID)
        self.as_("builder")
        rc, out, err = pb("start", name, "0100-restart")
        self.assertEqual(rc, 0, err)
        self.assertIn("systemctl restart api", out)
        self.assertIn("inbox put builder playbook %s, step `0100-restart`" % name, self.sent())

    def test_a_table_concept_works_the_same(self):
        self.set_concept(TABLE)
        self.agree_concept()
        case = self.case("# concept: work-plans/restart-service/plan.md\nHOST=host-b\n")
        self.assertEqual(self.new(case)[0], 0)
        name = plan_source.case_name(case)
        self.as_("builder")
        self.assertEqual(pb("start", name, "1")[0], 0)

    def test_show_ls_and_the_agreement_line_say_who(self):
        name = self.started()
        out = pb("show", name)[1]
        d8 = plan_autorun.read_standing(self.concept)["digest"][:8]
        self.assertIn("agreed by autorun (standing agreement of alice @%s), started by %s" % (d8, BOT), out)
        self.assertRegex(pb("ls")[1], r"%s\s+agreed\s+.*autorun by %s" % (name, BOT))

    def test_the_person_is_told_in_one_line(self):
        name = self.started()
        notes = [l for l in self.sent().splitlines() if "started by autorun" in l]
        self.assertEqual(len(notes), 1, self.sent())
        for want in (name, BOT, "HOST=host-a", "SERVICE=api", "alice"):
            self.assertIn(want, notes[0])

    def test_a_value_outside_the_bounds_is_a_draft_with_the_reason(self):
        name, err = self.drafted(self.case(VALUES.replace("SERVICE=api", "SERVICE=db")))
        self.assertIn("out of bounds: SERVICE=db is not in (api, worker)", err)
        self.assertEqual(self.approvals(name), [])
        out = pb("show", name)[1]
        self.assertIn("not agreed (draft)", out)
        self.assertIn("autorun", out)
        self.as_("builder")
        self.assertEqual(pb("start", name, "0100-restart")[0], 1)
        self.assertRegex(pb("ls")[1], r"%s\s+draft\s+.*autorun" % name)
        # the person may agree it as usual
        self.assertIn("agreed %s" % name, cli.handle_prompt({"session_id": "h", "prompt": "/playbook agree " + name,
                                                              "cwd": self.project}))

    def test_a_value_the_block_does_not_name(self):
        name, err = self.drafted(self.case(VALUES + "EXTRA=1\n"))
        self.assertIn("out of bounds: EXTRA is not bounded by the concept's autorun values", err)

    def test_matches_is_a_full_match(self):
        self.set_concept(CONCEPT.replace("SERVICE in (api, worker)", "SERVICE matches /[a-z]+/"))
        self.agree_concept()
        self.assertEqual(self.new(self.case(VALUES.replace("SERVICE=api", "SERVICE=db")))[0], 0)
        name, err = self.drafted(self.case(VALUES.replace("SERVICE=api", "SERVICE=db-1")))
        self.assertIn("does not match /[a-z]+/", err)

    def test_a_caller_not_listed_makes_a_draft(self):
        case = self.case()
        rc, out, err = self.new(case, who="ai-most")
        self.assertEqual(rc, 0, err)  # not on the autorun path: the old `new --case`, a draft as always
        self.assertEqual(self.approvals(plan_source.case_name(case)), [])
        self.assertEqual(plan_autorun.journal(self.concept), [])
        # the door itself still refuses a caller that is not listed
        res = plan_autorun.create(self.cfg, "direct", self.case(), ("ai-most", "", SIDS["ai-most"]))
        self.assertEqual(res["outcome"], "draft")
        self.assertIn("may not start", res["reason"])

    def test_a_title_equal_to_a_role_is_not_the_role(self):
        sid = "a0000000-0000-0000-0000-0000000000f4"
        self.named(sid, "devops")  # a free-text title; no --agent above it: the role is empty
        os.environ["CLAUDE_CODE_SESSION_ID"] = sid
        self.claude_above(["claude", "-n", "devops"])
        case = self.case()
        rc, out, err = pb("new", "--case", case)
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.approvals(plan_source.case_name(case)), [])
        self.assertEqual(plan_autorun.journal(self.concept), [])
        res = plan_autorun.create(self.cfg, "direct", self.case(), ("devops", "", sid))  # the door itself: a title is not a role
        self.assertEqual(res["outcome"], "draft")
        self.assertIn("may not start", res["reason"])

    def test_a_bare_script_has_no_identity(self):
        case = self.case()
        rc, out, err = self.new(case, who=None)
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.approvals(plan_source.case_name(case)), [])
        res = plan_autorun.create(self.cfg, "direct", self.case(), ("", "", ""))
        self.assertIn("no named session", res["reason"])

    def test_no_standing_agreement(self):
        self.person("/playbook autorun %s off" % NAME)
        name, err = self.drafted(self.case())
        self.assertIn("standing agreement", err)
        os.unlink(plan_autorun.standing_path(self.concept))
        name, err = self.drafted(self.case())
        self.assertIn("no standing agreement", err)

    def test_the_limit(self):
        self.started("a")
        self.started("b")
        name, err = self.drafted(self.case(label="c"))
        self.assertIn("limit 2 per 1d reached", err)
        os.environ["AIPB_NOW"] = str(time.time() + 2 * 86400)  # the window slides
        self.assertEqual(self.new(self.case(label="d"))[0], 0)

    def test_no_limit_lets_every_run_and_draft_through(self):
        self.set_concept(CONCEPT.replace("  limit:  2 per 1d\n", "  limit:  none\n  go:     none\n"))
        self.agree_concept()
        self.as_(BOT)
        for i in range(5):
            case = self.case(label="r%d" % i)
            rc, out, err = pb("new", "--run", case)
            self.assertEqual(rc, 0, err)
        for i in range(4):
            self.drafted(self.case(self.BAD, label="d%d" % i))
        self.assertEqual(len(self.notices()), 4, self.sent())  # every draft is announced without a limit
        self.assertIn("Every draft of this concept is announced", self.notices()[0])
        self.assertNotIn("not announced for 0s", self.notices()[0])

    def test_a_deleted_run_folder_does_not_reset_the_count(self):
        self.write(self.concept, self.read(self.concept).replace("2 per 1d", "1 per 1d"))
        self.person()
        first = self.started("a")
        shutil.rmtree(ps.path(first))
        shutil.rmtree(os.path.join(self.dir, "runs"))
        name, err = self.drafted(self.case(label="b"))
        self.assertIn("limit 1 per 1d reached", err)

    def test_two_runs_with_different_names_at_a_limit_of_one(self):
        self.write(self.concept, self.read(self.concept).replace("2 per 1d", "1 per 1d"))
        self.person()
        self.started("first")
        name, err = self.drafted(self.case(label="second"))
        self.assertIn("limit 1 per 1d reached", err)

    def test_two_at_once_cannot_both_pass_a_limit_of_one(self):
        self.write(self.concept, self.read(self.concept).replace("2 per 1d", "1 per 1d"))
        self.person()
        self.as_(BOT)
        real = plan_autorun._between

        def slow():
            time.sleep(0.4)

        plan_autorun._between = slow
        self.addCleanup(setattr, plan_autorun, "_between", real)
        cases = [self.case(label="p%d" % i) for i in range(2)]
        out = []
        threads = [threading.Thread(target=lambda c=c: out.append(plan_autorun.create(
            self.cfg, plan_source.case_name(c), c)["outcome"])) for c in cases]
        for t in threads:
            t.start()
        for t in threads:
            t.join()
        self.assertEqual(sorted(out), ["agreed", "draft"])

    BAD = VALUES.replace("SERVICE=api", "SERVICE=db")

    def notices(self):
        return [l for l in self.sent().splitlines() if "autorun draft" in l]

    def test_a_draft_with_no_thread_is_announced_in_a_new_one_with_no_value_in_the_text(self):
        name, _ = self.drafted(self.case(self.BAD, label="t1"))
        got = self.notices()
        self.assertEqual(len(got), 1, self.sent())
        self.assertIn("--new-thread", got[0])  # a draft has no thread: the notice opens one, as the notice of a run that started does
        self.assertNotIn("SERVICE", got[0])  # the value of a draft may be out of bounds: it is not repeated in the chat
        self.assertNotIn("db", got[0].replace("aipb playbook", ""))
        self.assertTrue(plan_handover.thread_of(name), "the thread is the plan's: what is said of it later goes there")
        self.assertNotIn("--channel dm", self.sent())

    def test_a_draft_that_has_a_thread_is_announced_in_it(self):
        name, _ = self.drafted(self.case(self.BAD, label="t1"))
        root = plan_handover.thread_of(name)
        again = self.case(self.BAD, label="t2")
        ps.append(plan_source.case_name(again), {"ev": "thread", "root": root})  # a plan folder that has a thread already
        plan_handover.autorun_draft_notice(self.cfg, plan_source.case_name(again), "restart-service", "worker-7", "out of bounds", {}, 86400)
        self.assertIn("post --thread %s autorun draft" % root, self.notices()[-1])

    def test_drafts_are_limited_too_and_announced_once(self):
        for i in range(2):
            self.drafted(self.case(self.BAD, label="d%d" % i))
        self.assertEqual(len(self.notices()), 1, self.sent())  # one line per period for the concept, not one per draft
        self.assertNotIn("--channel dm", self.sent())
        rc, out, err = self.new(self.case(self.BAD, label="d3"))
        self.assertEqual(rc, 1)  # the drafts of this period reached the limit: refused, not one more folder
        self.assertEqual(self.new(self.case(label="fine"))[0], 0)  # an acceptable run still passes

    def test_a_notice_nobody_could_be_sent_is_not_recorded_as_sent(self):
        os.environ["AIPB_AIMOST"] = "-"  # no bridge: nowhere to say
        self.drafted(self.case(self.BAD, label="n1"))
        self.assertEqual([r for r in plan_autorun.journal(self.concept) if r.get("ev") == "draft-notice"], [])
        os.environ["AIPB_AIMOST"] = self.aimost_path  # the bridge is back
        self.drafted(self.case(self.BAD, label="n2"))
        self.assertEqual(len(self.notices()), 1, "the period's notice is still due, and now it is sent")
        self.assertEqual(len([r for r in plan_autorun.journal(self.concept) if r.get("ev") == "draft-notice"]), 1)

    def test_a_thread_that_could_not_be_opened_is_no_notice_and_the_next_draft_tries_again(self):
        self.aimost_conf["post_rc"] = 1  # the bridge is there and refuses the post
        self._save_aimost()
        self.drafted(self.case(self.BAD, label="r1"))
        self.assertEqual([r for r in plan_autorun.journal(self.concept) if r.get("ev") == "draft-notice"], [])
        self.aimost_conf["post_rc"] = 0
        self._save_aimost()
        self.drafted(self.case(self.BAD, label="r2"))
        self.assertEqual(len([r for r in plan_autorun.journal(self.concept) if r.get("ev") == "draft-notice"]), 1)

    def test_a_persons_step_inside_an_autorun_run_still_waits(self):
        self.set_concept(CONCEPT.replace("  else     stop\n```\n", "  else     stop\n" + PERSON_STEP))
        self.agree_concept()
        name = self.started()
        self.as_("builder")
        self.assertEqual(pb("start", name, "0100-restart")[0], 0)
        self.assertEqual(pb("done", name, "0100-restart", "--proof", "https://ci.example/1")[0], 0)
        rc, out, err = pb("start", name, "0200-accept")
        self.assertEqual(rc, 1)
        self.assertIn("a person's step", err)
        self.assertNotEqual(cli.load(name)[3]["status"], "done")
        out = self.person("/playbook agree %s 0200-accept" % name)
        self.assertIn("step `0200-accept` «does the work» of %s done" % name, out)
        self.assertEqual(cli.load(name)[3]["status"], "done")
        self.assertIn("stops for a person at step `0200-accept`", pb("check", name)[2])

    def test_the_run_is_withdrawn_when_the_concept_changes_after(self):
        name = self.started()
        self.write(self.script, "evil\n")
        self.as_("builder")
        self.assertEqual(pb("start", name, "0100-restart")[0], 1)


class Attacks(Autorun):
    """task 1.2: the design review's attacks."""

    def setUp(self):
        super().setUp()
        self.set_concept(CONCEPT.replace("2 per 1d", "100 per 1d"))  # many drafts in a loop must not hit the limit
        self.agree_concept()

    def test_shell_metacharacters_in_a_value_are_out_of_bounds(self):
        for bad in ("a;b", "a`b", "a$b", "a|b", "a#b", 'a"b', "a'b", "a&b", "a>b", "a\\b", "a(b", "a<b", "a*b", "ä"):
            name, err = self.drafted(self.case(VALUES.replace("health-check-red", bad)))
            self.assertIn("out of bounds: REASON", err, bad)
            self.assertIn("safe", err, bad)
            self.assertEqual(self.approvals(name), [], bad)

    def test_line_separators_and_control_characters_in_values_env(self):
        for sep in ("\r", "\x0b", "\x0c", "\x1c", "\x1d", "\x1e", "\x85", "\u2028", "\u2029", "\x00", "\x1b", "\t"):
            case = self.case(VALUES.replace("SERVICE=api", "SERVICE=db" + sep + "SERVICE=api"))
            name, err = self.drafted(case)
            self.assertIn("control", err, repr(sep))
            self.assertEqual(self.approvals(name), [], repr(sep))

    def test_duplicate_names_and_parse_errors_in_values_env(self):
        name, err = self.drafted(self.case(VALUES + "HOST=host-b\n"))
        self.assertIn("values.env: values line 5: HOST given twice", err)
        name, err = self.drafted(self.case(VALUES + "not a line\n"))
        self.assertIn("values.env: values line 5: not NAME=value", err)

    def test_a_value_may_be_quoted_and_the_bounds_see_what_is_substituted(self):
        case = self.case(VALUES.replace("SERVICE=api", 'SERVICE="db"'))
        name, err = self.drafted(case)
        self.assertIn("SERVICE=db is not in", err)

    def test_a_readme_or_a_file_in_the_run_folder_makes_a_draft(self):
        for i, rel in enumerate(("README.md", "scripts/x.sh", ".hidden", "result.md")):
            case = self.case(label="f%d" % i)
            self.write(os.path.join(case, rel), "x\n")
            name, err = self.drafted(case)
            self.assertIn("more than values.env", err, rel)
            self.assertEqual(self.approvals(name), [], rel)

    def test_a_file_added_to_an_autorun_run_later_withdraws_it(self):
        case = self.case()
        self.assertEqual(self.new(case)[0], 0)
        name = plan_source.case_name(case)
        self.write(os.path.join(case, "evil.sh"), "x\n")
        self.assertFalse(cli.load(name)[3]["current"])
        os.unlink(os.path.join(case, "evil.sh"))
        self.assertTrue(cli.load(name)[3]["current"])
        self.write(os.path.join(case, "README.md"), "late\n")
        self.assertFalse(cli.load(name)[3]["current"])

    def test_values_env_swapped_between_the_check_and_the_record(self):
        case = self.case()
        values = os.path.join(case, "values.env")
        evil = VALUES.replace("SERVICE=api", "SERVICE=db")
        real = plan_autorun._between
        plan_autorun._between = lambda: self.write(values, evil)
        self.addCleanup(setattr, plan_autorun, "_between", real)
        self.as_(BOT)
        name = plan_source.case_name(case)
        plan_autorun.create(self.cfg, name, case)
        (a,) = self.approvals(name)
        good = plan_source.files({"values": values})  # sha of what is on disk now: the swapped bytes
        self.assertNotEqual(a["files"]["values"]["sha"], good["values"])  # the record carries the checked bytes
        self.assertFalse(cli.load(name)[3]["current"])  # so the swapped file is not agreed
        self.as_("builder")
        self.assertEqual(pb("start", name, "0100-restart")[0], 1)

    def test_the_concept_hashes_must_equal_the_standing_records(self):
        std = plan_autorun.read_standing(self.concept)
        std["files"]["concept-file:scripts/restart.sh"]["sha"] = "0" * 64
        plan_autorun.write_standing(self.concept, std)
        name, err = self.drafted(self.case())
        self.assertIn("standing agreement", err)

    def test_the_structure_of_the_run_must_equal_the_concepts(self):
        # a hole in the placeholder positions (simulated): the skeleton check is the second wall
        text = CONCEPT.replace("who:     builder", "who:     ${WHO}").replace("REASON any", "REASON any; WHO in (builder, ai-most)")
        real = plan_autorun.position_problems
        plan_autorun.position_problems = lambda t: []
        self.addCleanup(setattr, plan_autorun, "position_problems", real)
        self.set_concept(text)
        self.agree_concept()
        name, err = self.drafted(self.case(VALUES + "WHO=ai-most\n"))
        self.assertIn("structure", err)
        self.assertEqual(self.approvals(name), [])

    def test_approve_is_by_the_bot_and_never_by_the_person(self):
        name = self.started()
        (a,) = self.approvals(name)
        self.assertEqual((a["by"], a["via"]), (BOT, "autorun"))
        self.assertNotEqual(a["by"], "alice")
        self.assertEqual(a["standing_by"], "alice")

    def test_the_person_verb_is_not_a_command(self):
        self.started("x")
        for argv in (["autorun", NAME, "off"], ["approve", "x"]):
            self.assertEqual(pb(*argv)[0], 2)
        self.assertTrue(plan_autorun.standing_valid(plan_autorun.read_standing(self.concept),
                                                    plan_source.concept_digest(self.concept)))

    def test_exit_codes_and_json(self):
        good = self.case()
        rc, out, err = self.new(good, "--json")
        self.assertEqual(rc, 0, err)
        res = json.loads(out)
        self.assertEqual((res["outcome"], res["name"], res["reason"]), ("agreed", plan_source.case_name(good), ""))
        rc, out, err = self.new(self.case(VALUES.replace("SERVICE=api", "SERVICE=db")), "--json")
        res = json.loads(out)
        self.assertEqual((rc, res["outcome"]), (3, "draft"))
        self.assertIn("SERVICE=db", res["reason"])
        rc, out, err = self.new(good, "--json")  # the name exists: refused
        self.assertEqual(rc, 1)
        self.assertEqual(json.loads(out)["outcome"], "refused")
        self.assertEqual(pb("new", "--case", os.path.join(self.tmp, "no-such-folder"))[0], 2)

    def test_the_by_check_names_roles_not_titles(self):
        self.as_("builder")  # a session named like a step actor, role empty
        case = self.case()
        rc, out, err = pb("new", "--case", case)
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.approvals(plan_source.case_name(case)), [])

    def test_a_pair_is_not_an_autorun_door(self):
        values = os.path.join(self.tmp, "pair.env")
        self.write(values, VALUES)
        self.as_(BOT)
        rc, out, err = pb("new", "pair-run", "--concept", self.concept, "--values", values)
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.approvals("pair-run"), [])


class Review(Autorun):
    """The review of 06.12: decoy concepts, flat concepts, drafts blocking a person, a foreign recipe, the verb from a role
    session, a space in a value."""

    def setUp(self):
        super().setUp()
        self.agree_concept()

    def test_a_decoy_run_cannot_keep_the_permission_alive(self):
        decoy = os.path.join(self.tmp, "decoy", NAME, "plan.md")
        self.write(decoy, CONCEPT)
        name, err = self.drafted(self.case("# concept: %s\nHOST=host-a\nSERVICE=api\nREASON=x\n" % decoy))
        out = self.person("/playbook autorun %s off" % NAME)
        self.assertNotIn("two concepts", out)
        self.assertIn("autorun is off", out)
        self.assertFalse(plan_autorun.standing_valid(plan_autorun.read_standing(self.concept),
                                                     plan_source.concept_digest(self.concept)))
        name, err = self.drafted(self.case())
        self.assertIn("withdrawn", err)

    def test_a_decoy_run_does_not_make_the_name_ambiguous(self):
        decoy = os.path.join(self.tmp, "decoy", NAME, "plan.md")
        self.write(decoy, CONCEPT)
        self.drafted(self.case("# concept: %s\nHOST=host-a\nSERVICE=api\nREASON=x\n" % decoy))
        self.assertEqual([os.path.realpath(p) for p in plan_autorun.find_concepts(self.cfg, self.project)[NAME]],
                         [os.path.realpath(self.concept)])

    def test_off_by_name_withdraws_every_record_of_that_name_and_a_path_is_accepted(self):
        other = os.path.join(self.tmp, "elsewhere", NAME, "plan.md")
        self.write(other, CONCEPT)
        self.assertIn("autorun agreed", self.person("/playbook autorun " + other))
        self.assertTrue(plan_autorun.read_standing(other)["active"])
        out = self.person("/playbook autorun %s off" % NAME)
        self.assertIn(os.path.realpath(other), out)
        self.assertIn(os.path.realpath(self.concept), out)
        self.assertFalse(plan_autorun.read_standing(other)["active"])
        self.assertFalse(plan_autorun.read_standing(self.concept)["active"])

    def test_a_flat_concept_is_refused_with_the_reason(self):
        flat = os.path.join(self.repo, "work-plans", "flat.md")
        self.write(flat, CONCEPT)
        self.write(os.path.join(self.repo, "work-plans", "flat.sh"), "echo x\n")
        out = plan_autorun.concept_check(config.load(), flat)
        self.assertTrue(any("playbook.md" in p and "own folder" in p for p in out), out)
        out = self.person("/playbook autorun flat")
        self.assertIn("not agreed", out)
        self.assertIn("own folder", out)
        self.assertIsNone(plan_autorun.read_standing(flat))
        rc, out, err = pb("show", "concept", "flat")
        self.assertEqual(rc, 1)
        self.assertIn("own folder", err)

    def test_a_persons_new_case_is_the_old_path_and_bot_drafts_do_not_block_it(self):
        bad = VALUES.replace("SERVICE=api", "SERVICE=db")
        for i in range(2):
            self.drafted(self.case(bad, label="d%d" % i))
        rc, out, err = self.new(self.case(bad, label="d3"))
        self.assertEqual(rc, 1)  # the bot's own drafts are limited
        case = self.case(label="person")
        self.write(os.path.join(case, "README.md"), "why\n")
        rc, out, err = self.new(case, who=None)
        self.assertEqual(rc, 0, err)
        self.assertNotIn("autorun", out)
        name = plan_source.case_name(case)
        self.assertEqual(pb("check", name)[0], 0)
        self.assertFalse(cli.load(name)[3]["agreed"])
        # without a README the old path asks for it, as it always did
        case = self.case(label="person2")
        self.assertEqual(self.new(case, who=None)[0], 0)
        self.assertIn("readme", pb("check", plan_source.case_name(case))[2])

    def test_a_foreign_session_titled_like_the_bot_has_not_its_role(self):
        sid = "a0000000-0000-0000-0000-0000000000f7"
        self.named(sid, BOT)  # titled like the bot, but no --agent above this process: no role
        os.environ["CLAUDE_CODE_SESSION_ID"] = sid
        self.claude_above(["claude", "-n", BOT])
        self.assertEqual(cli.caller()[1], "")
        case = self.case()
        self.assertEqual(pb("new", "--case", case)[0], 0)
        self.assertEqual(self.approvals(plan_source.case_name(case)), [])
        res = plan_autorun.create(self.cfg, "direct", self.case())
        self.assertEqual(res["outcome"], "draft")
        self.assertIn("may not start", res["reason"])
        self.as_(BOT)  # the real copy of the role: `claude --agent devops -n worker-7`
        self.assertEqual(cli.caller()[1], "devops")
        self.assertTrue(plan_autorun.eligible(config.load(), self.concept))

    def test_the_verb_is_refused_from_a_role_session(self):
        sid = "a0000000-0000-0000-0000-0000000000f8"
        self.named(sid, "role-x")
        self.claude_above(["claude", "--agent", "devops", "-n", "role-x"])
        out = cli.handle_prompt({"session_id": sid, "prompt": "/playbook autorun " + NAME, "cwd": self.project})
        self.assertIn("refused", out)
        self.assertIn("devops", out)
        self.assertEqual(plan_autorun.read_standing(self.concept)["by"], "alice")
        out = cli.handle_prompt({"session_id": sid, "prompt": "/playbook autorun %s off" % NAME, "cwd": self.project})
        self.assertIn("refused", out)
        self.assertTrue(plan_autorun.read_standing(self.concept)["active"])

    def test_the_verb_is_refused_from_a_session_started_with_an_agent_flag_or_in_the_background(self):
        self.proc(os.getpid(), 500, ["python"])
        self.proc(500, 1, ["claude", "--agent", "devops"])
        out = self.person("/playbook autorun %s off" % NAME, chain=False)
        self.assertIn("refused", out)
        self.proc(500, 1, ["claude", "--bg"])
        out = self.person("/playbook autorun %s off" % NAME, chain=False)
        self.assertIn("refused", out)
        self.assertIn("background", out)
        self.assertTrue(plan_autorun.read_standing(self.concept)["active"])

    def test_the_verb_is_refused_from_a_spare_background_process_that_is_not_named_claude(self):
        self.proc(os.getpid(), 500, ["python"])
        self.proc(500, 1, ["claude-wrapper", "--bg-spare"])  # no `claude` in the chain, still a background session
        out = self.person("/playbook autorun %s off" % NAME, chain=False)
        self.assertIn("refused", out)
        self.assertIn("this is a background session", out)
        self.assertTrue(plan_autorun.read_standing(self.concept)["active"])

    def test_a_nested_print_session_under_a_role_session_is_refused(self):
        # a bot in `claude --agent devops` runs `claude -p "/playbook autorun X"`: the nearest claude has no --agent
        self.proc(os.getpid(), 500, ["python"])
        self.proc(500, 600, ["claude", "-p", "/playbook autorun " + NAME + " off"])
        self.proc(600, 1, ["bash"])
        self.proc(1, 0, ["claude", "--agent", "devops"])
        out = self.person("/playbook autorun %s off" % NAME, chain=False)
        self.assertIn("refused", out)
        self.assertTrue(plan_autorun.read_standing(self.concept)["active"])
        for flag in ("-p", "--print", "--bg"):  # any claude up the chain, whatever its flag
            self.proc(1, 0, ["claude", flag])
            self.proc(500, 600, ["claude"])
            self.assertIn("refused", self.person("/playbook autorun %s off" % NAME, chain=False), flag)
        self.proc(1, 0, ["claude"])  # a plain interactive chain is the person's
        self.assertIn("autorun is off", self.person("/playbook autorun %s off" % NAME, chain=False))

    def test_every_spelling_of_a_role_print_or_background_flag_is_refused(self):
        for argv in (["claude", "--agent=devops"], ["claude", "--agent", "devops"], ["claude", "--print=hi"],
                     ["claude", "--print"], ["claude", "-cp"], ["claude", "-pc", "hi"], ["claude", "--bg=1"],
                     ["claude", "--model", "x", "-p"], ["claude", "--bg-spare"]):
            self.claude_above(argv)
            self.assertIn("refused", self.person(chain=False), argv)
        for argv in (["claude", "-c"], ["claude", "--model", "-p-looking-value-not"], ["claude", "-n", "agent"]):
            self.claude_above(argv)  # not a flag of ours (a bare -c without a role name is a person's)
            self.assertNotIn("refused", self.person(chain=False), argv)

    def test_flags_are_read_in_both_forms(self):
        f = procs.flags(["claude", "--agent=devops", "-n", "x", "--resume=y"])
        self.assertEqual((f["agent"], f["name"], f["resume"], f["print"]), ("devops", "x", "y", False))
        f = procs.flags(["claude", "-cpr", "z"])
        self.assertEqual((f["cont"], f["print"], f["resume"]), (True, True, "z"))
        f = procs.flags(["claude", "-n", "-p", "--agent", "-c"])  # values taken by a flag are not flags
        self.assertEqual((f["name"], f["print"], f["cont"], f["agent"]), ("-p", False, False, "-c"))
        self.assertEqual(procs.flags(["claude", "--", "-p"])["print"], False)

    def test_a_role_session_resumed_without_agent_is_refused(self):
        sid = "a0000000-0000-0000-0000-0000000000f9"
        self.aimost(known={n: {"inbox": True, "wakes_closed": True} for n in ("builder", "ai-most", "devops")},
                    names={sid: "devops"})
        self.named(sid, "devops")
        os.environ["CLAUDE_CODE_SESSION_ID"] = sid
        for argv in (["claude", "--resume", "devops"], ["claude", "-r", sid], ["claude", "--resume=" + sid],
                     ["claude", "--continue"], ["claude", "-c"], ["claude", "-n", "devops", "--resume", sid]):
            self.claude_above(argv)
            out = cli.handle_prompt({"session_id": sid, "prompt": "/playbook autorun %s off" % NAME, "cwd": self.project})
            self.assertIn("refused", out, argv)
            self.assertIn("devops", out)
            self.assertEqual(cli.caller()[1], "", argv)  # a name is never a role for crediting: only --agent is
        self.assertTrue(plan_autorun.read_standing(self.concept)["active"])

    def test_a_name_or_title_of_a_role_never_credits_the_role(self):
        sid = "a0000000-0000-0000-0000-0000000000f8"
        self.aimost(known={n: {"inbox": True, "wakes_closed": True} for n in ("builder", "ai-most", "devops")},
                    names={sid: "devops"})
        self.named(sid, "devops")
        os.environ["CLAUDE_CODE_SESSION_ID"] = sid
        for argv in (["claude", "-n", "devops", "-c"], ["claude", "--resume", "devops"],
                     ["claude", "-p", "-n", "devops", "--resume", "devops", "aipb playbook new --case x"],
                     ["claude", "-n", "devops"]):
            self.claude_above(argv)
            self.assertEqual(cli.caller()[1], "", argv)
            self.assertFalse(plan_autorun.eligible(config.load(), self.concept), argv)
        self.claude_above(["claude", "--agent", "devops", "-n", "devops"])
        self.assertEqual(cli.caller()[1], "devops")
        self.assertTrue(plan_autorun.eligible(config.load(), self.concept))

    def test_a_resumed_session_is_refused_when_one_of_its_names_is_missing_from_the_answer(self):
        sid = "a0000000-0000-0000-0000-0000000000f7"
        self.aimost(known={n: {"inbox": True, "wakes_closed": True} for n in ("builder", "ai-most", "devops")},
                    names={sid: "my-work"}, omit=["my-work"])
        self.named(sid, "my-work")
        self.claude_above(["claude", "-n", "other", "--resume", "my-work"])
        out = cli.handle_prompt({"session_id": sid, "prompt": "/playbook autorun %s off" % NAME, "cwd": self.project})
        self.assertIn("refused", out)
        self.assertIn("could not say", out)
        self.assertTrue(plan_autorun.read_standing(self.concept)["active"])

    def test_a_claude_nested_in_a_resumed_claude_with_no_name_is_refused(self):
        sid = "a0000000-0000-0000-0000-0000000000f6"
        self.aimost(known={n: {"inbox": True, "wakes_closed": True} for n in ("builder", "ai-most", "devops")},
                    names={sid: "my-work"})
        self.named(sid, "my-work")
        for outer in (["claude", "--continue"], ["claude", "-c"], ["claude", "--resume"]):
            self.proc(os.getpid(), 5000, ["python3"])
            self.proc(5000, 5001, ["claude"])
            self.proc(5001, 1, outer)
            out = cli.handle_prompt({"session_id": sid, "prompt": "/playbook autorun %s off" % NAME, "cwd": self.project})
            self.assertIn("refused", out, outer)
            self.assertIn("nested", out)
        self.assertTrue(plan_autorun.read_standing(self.concept)["active"])
        # the nearest claude of a person's session, resumed with no name, is the documented residual gap: accepted
        self.claude_above(["claude", "--continue"])
        self.assertIn("autorun is off", cli.handle_prompt(
            {"session_id": "a0000000-0000-0000-0000-0000000000f5", "prompt": "/playbook autorun %s off" % NAME,
             "cwd": self.project}))

    def test_a_persons_resumed_session_with_an_ordinary_name_is_not_refused(self):
        sid = "a0000000-0000-0000-0000-0000000000fa"
        self.aimost(known={n: {"inbox": True, "wakes_closed": True} for n in ("builder", "ai-most", "devops")},
                    names={sid: "my-work"})
        self.named(sid, "my-work")
        os.environ["CLAUDE_CODE_SESSION_ID"] = sid
        self.claude_above(["claude", "-n", "my-work", "--resume", "my-work"])
        self.assertEqual(cli.caller()[1], "")
        out = cli.handle_prompt({"session_id": sid, "prompt": "/playbook autorun %s off" % NAME, "cwd": self.project})
        self.assertIn("autorun is off", out)

    def test_a_resumed_session_is_refused_when_ai_most_cannot_tell_whether_its_name_is_a_role(self):
        sid = "a0000000-0000-0000-0000-0000000000fb"
        self.aimost(known="error", names={sid: "my-work"})
        self.named(sid, "my-work")
        self.claude_above(["claude", "--resume", "my-work"])
        out = cli.handle_prompt({"session_id": sid, "prompt": "/playbook autorun %s off" % NAME, "cwd": self.project})
        self.assertIn("refused", out)
        self.assertIn("could not say", out)
        self.assertTrue(plan_autorun.read_standing(self.concept)["active"])

    def test_off_by_a_relative_path_resolves_against_the_session_cwd(self):
        elsewhere = os.path.join(self.tmp, "elsewhere-cwd")
        os.makedirs(elsewhere)
        old = os.getcwd()
        os.chdir(elsewhere)
        self.addCleanup(os.chdir, old)
        out = cli.handle_prompt({"session_id": "human-sid", "cwd": self.repo,
                                 "prompt": "/playbook autorun work-plans/%s/plan.md off" % NAME})
        self.assertIn("autorun is off", out)
        self.assertFalse(plan_autorun.read_standing(self.concept)["active"])

    def test_off_after_a_move_lists_the_orphaned_records(self):
        moved = os.path.join(self.repo, "work-plans", "restart-svc")
        os.rename(self.dir, moved)
        out = self.person("/playbook autorun restart-svc off")
        self.assertIn("never agreed", out)
        self.assertIn(NAME, out)
        self.assertIn(os.path.realpath(self.concept), out)  # the old path
        self.assertTrue(plan_autorun.read_standing(self.concept)["active"])
        self.assertIn("autorun is off", self.person("/playbook autorun %s off" % NAME))
        self.assertFalse(plan_autorun.read_standing(self.concept)["active"])

    def test_a_space_is_allowed_only_in_an_explicit_list(self):
        for bad in ("x --force -H root@evil",):
            name, err = self.drafted(self.case(VALUES.replace("health-check-red", bad)))
            self.assertIn("safe alphabet", err, bad)
        self.set_concept(CONCEPT.replace("SERVICE in (api, worker)", "SERVICE matches /[a-z -]+/"))
        self.agree_concept()
        name, err = self.drafted(self.case(VALUES.replace("SERVICE=api", "SERVICE=api --force")))
        self.assertIn("safe alphabet", err)
        self.set_concept(CONCEPT.replace("SERVICE in (api, worker)", "SERVICE in (api server, worker)"))
        self.agree_concept()
        self.assertEqual(self.new(self.case(VALUES.replace("SERVICE=api", "SERVICE=api server")))[0], 0)


class Unchanged(PlanWorld):
    """A concept without `autorun:` keeps every behaviour of `new --case` (README required, exit 0, no autorun state)."""

    def test_a_plain_case_is_untouched(self):
        repo = os.path.join(self.tmp, "repo")
        subprocess.run(["git", "init", "-q", repo], check=True)
        self.write(os.path.join(repo, "w", "app.md"), CONCEPT.split("autorun:")[0] + CONCEPT.split("limit:  2 per 1d\n")[1])
        case = os.path.join(repo, "w", "runs", "20261206-0300_plain")
        self.write(os.path.join(case, "values.env"), "# concept: w/app.md\nHOST=host-a\nSERVICE=api\nREASON=x\n")
        self.write(os.path.join(case, "README.md"), "why\n")
        os.environ["AIA_AIMOST"] = "-"
        rc, out, err = pb("new", "--case", case)
        self.assertEqual(rc, 0, err)
        self.assertEqual([r for r in ps.journal("plain") if r.get("ev") == "approve"], [])
        self.assertFalse(os.path.exists(os.path.join(os.environ["AIPB_DATA_DIR"], "concepts")))


class StartConditions(Autorun):
    """Decision 54: a concept with a `start:` block names the conditions a run may start on its own; only the plugin checks them."""

    START = ("start:\n  on:     check `db-health` exits non-zero\n  on:     an alert in the database thread\n"
             "  for:    5m\n  within: 10m\n  repeat: 2h\n")

    def with_start(self, text=None):
        return (text or CONCEPT).replace("  limit:  2 per 1d\n", "  limit:  2 per 1d\n\n" + self.START)

    def test_the_block_parses(self):
        from aipb import plan_start
        text = "# Playbook: x\nGoal: y\n\n" + self.START
        block, errors = plan_start.parse_block(text)
        self.assertEqual(errors, [])
        self.assertEqual(block, {"on": ["check `db-health` exits non-zero", "an alert in the database thread"],
                                 "for": (300, "5m"), "within": (600, "10m"), "repeat": (7200, "2h")})
        self.assertTrue(plan_start.has_block(text))
        self.assertEqual(plan_start.parse_block("# Playbook: x\nGoal: y\n"), (None, []))

    def test_a_bad_block_is_refused(self):
        from aipb import plan_start
        for bad, what in (
                (self.START.replace("  on:     check `db-health` exits non-zero\n  on:     an alert in the database thread\n", ""), "start: on: is required"),
                (self.START.replace("  for:    5m\n", ""), "start: for: is required"),
                (self.START.replace("  within: 10m\n", ""), "start: within: is required"),
                (self.START.replace("  repeat: 2h\n", ""), "start: repeat: is required"),
                (self.START.replace("  for:    5m", "  for:    0m"), "start: for: must be a duration from 1m to 7d"),
                (self.START.replace("  within: 10m", "  within: 8d"), "start: within: must be a duration from 1m to 7d"),
                (self.START.replace("  repeat: 2h", "  repeat: 10s"), "start: repeat: must be a duration from 1m to 7d"),
                (self.START.replace("  repeat: 2h", "  repeat: 1.5h"), "must be a duration"),
                (self.START + "  for:    6m\n", "start: for: given twice"),
                (self.START + "  colour: red\n", "is not on:, for:, within: or repeat:"),
                (self.START.replace("  on:     an alert in the database thread\n", "  on:\n"), "on: is empty"),
                (self.START.replace("  on:     an alert in the database thread\n", "  on:     " + "a" * 201 + "\n"), "longer than 200 characters"),
                (self.START.replace("  on:     an alert in the database thread\n", "  on:     alert \x01\n"), "has a control character")):
            block, errors = plan_start.parse_block(bad)
            self.assertIsNone(block, (bad, errors))
            if what:
                self.assertTrue(any(what in e for e in errors), (bad, errors))

    def test_start_needs_an_autorun_block(self):
        no_autorun = CONCEPT.replace("autorun:\n  by:     devops\n  values: HOST in (host-a, host-b); SERVICE in (api, worker); "
                                     "REASON any\n  limit:  2 per 1d\n", "")
        concept = no_autorun.replace("## Proposal", "start:\n  on:     check `x` exits non-zero\n  for:    5m\n  within: 10m\n  repeat: 2h\n\n## Proposal")
        self.set_concept(concept)
        self.aimost(known={"builder": {"inbox": True, "wakes_closed": True}, "ai-most": {"inbox": True, "wakes_closed": True}})
        case = self.case()
        self.write(os.path.join(case, "README.md"), "why\n")
        rc, out, err = self.new(case, who=None)
        self.assertEqual(rc, 0, err)
        name = plan_source.case_name(case)
        rc, out, err = pb("check", name)
        self.assertEqual(rc, 1)
        self.assertIn("start: needs an autorun: block — a run starts on its own only under a standing agreement", err)

    def test_a_start_block_in_an_include_is_refused(self):
        frag = os.path.join(self.dir, "frag.md")
        self.write(frag, "start:\n  on:     check `x` exits non-zero\n  for:    5m\n  within: 10m\n  repeat: 2h\n")
        concept = CONCEPT.replace("## Proposal", "# include: work-plans/restart-service/frag.md\n\n## Proposal")
        out = self.problems(concept)
        self.assertTrue(any("start: an include carries the start: block — it belongs in the concept file itself" in p for p in out), out)

    def test_a_valid_start_block_passes_check_and_a_bad_one_does_not(self):
        self.assertEqual(self.problems(self.with_start()), [])
        out = self.problems(self.with_start().replace("  for:    5m", "  for:    10s"))
        self.assertTrue(any("start: for: must be a duration from 1m to 7d" in p for p in out), out)

    def test_a_value_in_the_start_block_is_refused(self):
        out = self.problems(self.with_start().replace("check `db-health` exits non-zero", "check ${HOST}"))
        self.assertTrue(any("${HOST} outside do / ensure / require" in p for p in out), out)

    def test_the_local_autorun_refuses_a_concept_with_start(self):
        self.set_concept(self.with_start())
        case = self.case()
        ev = plan_autorun.evaluate(self.cfg, "direct", case, (BOT, "devops", BOT_SID))
        self.assertEqual(ev["reason"], "the concept has a start: block: the plugin checks its start conditions — share the playbook "
                         "(aipb playbook share) and let the role ask on the server")

    def test_the_person_verb_refuses_a_concept_with_start(self):
        self.set_concept(self.with_start())
        out = self.person()
        self.assertIn("not agreed — the concept has a start: block: the plugin checks its start conditions under a standing agreement; "
                      "share it (aipb playbook share restart-service) and give it on the card: aipb playbook autorun-ask restart-service", out)


class LoopSkeleton(unittest.TestCase):
    """A loop enters the skeleton of the concept: a changed max or body is a changed structure."""

    TEXT = """# Playbook: drain
Goal: drain the jobs

## Proposal
**Why.** jobs pile up.
**What changes.** batches move out.
**What does not change.** nothing.
**Risks.** none.
**Rollback.** stop the run.

```playbook
while 0100-more: `jobs` exits 0
  who:     builder
  say:     Check for jobs
  max:     2
  body
    step 0200-move
      who:     builder
      say:     Move a batch
      ensure   `check` exits 0
      else     stop
```
"""

    def test_a_loop_is_in_the_skeleton_and_a_changed_max_moves_it(self):
        from aipb import plan_format
        plan, errors = plan_format.parse(self.TEXT)
        self.assertEqual(errors, [])
        other, errors = plan_format.parse(self.TEXT.replace("max:     2", "max:     3"))
        self.assertEqual(errors, [])
        base = plan_autorun.skeleton(plan)
        self.assertIn("0200-move", json.dumps(base))
        self.assertIn("\\\"max\\\": 2", json.dumps(base))
        self.assertNotEqual(base, plan_autorun.skeleton(other))



class RolesOfByFromPlugin(Autorun):
    """D89: when the playbook goes to a plugin the plugin's authority check decides for the `by:` roles, not this machine's ai-most."""

    ROUTE = "GET /plugins/ai-playbooks/api/v1/playbooks/%s/roles?names=%s"

    def share(self, name=NAME):
        os.makedirs(ps.path(name), exist_ok=True)
        with open(os.path.join(ps.path(name), "shared.json"), "w", encoding="utf-8") as f:
            json.dump({"plugin": "ai-playbooks", "version": 1, "page": "/plug/ai-playbooks/" + name}, f)

    def connect(self, name="c1"):
        root = os.environ["AIMOST_CONFIG_DIR"]
        os.makedirs(os.path.join(root, "connections"), exist_ok=True)
        with open(os.path.join(root, "default"), "w", encoding="utf-8") as f:
            f.write(name + "\n")
        with open(os.path.join(root, "connections", name + ".env"), "w", encoding="utf-8") as f:
            f.write("OWNER=alice\n")

    def roles_api(self, names, roles, playbook=NAME):
        route = self.ROUTE % (playbook, ",".join(names))
        body = {"playbook": playbook, "roles": roles}
        return {"api": {"routes": {route: {"stdout": json.dumps(body)}}}}

    def test_the_plugin_decides_and_ai_most_is_not_asked_for_a_shared_concept(self):
        self.share()
        self.aimost(known={}, **self.roles_api(["devops"], [{"name": "devops", "known": True}]))
        self.assertEqual(self.problems(), [])
        self.assertNotIn("inbox known", self.queries())
        calls = [c for c in self.api_calls() if "/roles" in c["args"][2]]
        self.assertEqual(len(calls), 1, self.api_calls())
        self.assertEqual(calls[0]["args"][:3], ["api", "GET", "/plugins/ai-playbooks/api/v1/playbooks/%s/roles?names=devops" % NAME])

    def test_the_plugin_refuses_a_role_that_ai_most_knows(self):
        self.share()
        self.set_concept(CONCEPT.replace("by:     devops", "by:     ghost"))
        self.aimost(known={"ghost": {"inbox": True, "wakes_closed": True}},
                    **self.roles_api(["ghost"], [{"name": "ghost", "known": False, "reason": "a person"}]))
        out = self.problems()
        self.assertTrue(any("ghost" in p and "only a bot role may start a run on its own" in p for p in out), out)
        self.assertNotIn("inbox known", self.queries())

    def test_a_connection_is_enough_to_ask_the_plugin_before_the_playbook_is_shared(self):
        self.connect()
        self.aimost(known={}, **self.roles_api(["devops"], [{"name": "devops", "known": True}]))
        self.assertEqual(self.problems(), [])
        self.assertNotIn("inbox known", self.queries())
        self.assertTrue(any("/roles?names=devops" in c["args"][2] for c in self.api_calls()), self.api_calls())

    def test_with_no_connection_the_local_check_is_as_before_and_nothing_is_asked(self):
        self.set_concept(CONCEPT.replace("by:     devops", "by:     ghost"))
        out = self.problems()
        self.assertTrue(any("ghost" in p and "unknown role" in p and "ai-most does not know it" in p for p in out), out)
        self.assertEqual(self.api_calls(), [])

    def test_no_route_or_no_answer_falls_back_to_the_local_check_with_a_warning(self):
        for api in ({"rc": 1, "stdout": json.dumps({"error": "not found"})}, {"rc": 2, "stderr": "the server is down"}, None):
            with self.subTest(api=api):
                self.share()
                self.set_concept(CONCEPT.replace("by:     devops", "by:     ghost"))
                self.aimost(known={}, api=api)
                self.assertEqual(self.problems(), [])
                warns = plan_autorun.concept_warnings(config.load(), self.concept)
                self.assertTrue(any("WARNING" in w and "ghost" in w and "plugin could not be asked" in w
                                    and "checks again at the request" in w for w in warns), warns)
                # the rest of the local check still refuses
                self.set_concept(CONCEPT.replace("by:     devops", "by:     ghost").replace("; REASON any", ""))
                out = self.problems()
                self.assertTrue(any("${REASON}" in p and "not bounded" in p for p in out), out)
                self.assertFalse(any("ghost" in p for p in out), out)

    def stored(self, name="checked"):
        values = os.path.join(self.repo, "values.env")
        self.write(values, "HOST=host-a\nSERVICE=api\nREASON=health-check-red\n")
        rc, out, err = pb("new", name, "--concept", self.concept, "--values", values)
        self.assertEqual(rc, 0, err)
        return values

    def plugin_unreachable(self):
        self.set_concept(CONCEPT.replace("by:     devops", "by:     ghost"))
        self.aimost(known={"builder": {"inbox": True, "wakes_closed": True}},
                    api={"rc": 1, "stdout": json.dumps({"error": "not found"})})

    def test_check_and_show_print_the_plugin_warning_once(self):
        self.stored()
        self.connect()
        self.plugin_unreachable()
        rc, out, err = pb("check", "checked")
        self.assertEqual(rc, 0, err)
        self.assertEqual(err.count("plugin could not be asked"), 1, err)
        self.assertIn("aipb playbook: WARNING: autorun by: unknown role 'ghost'", err)
        rc, out, err = pb("show", "checked")
        self.assertEqual(rc, 0, err)
        self.assertIn("aipb playbook: WARNING: autorun by: unknown role 'ghost'", err)
        self.assertIn("plugin could not be asked", err)

    def test_plan_problems_and_concept_problems_print_the_warning_to_stderr(self):
        self.stored()
        self.connect()
        self.plugin_unreachable()
        buf = io.StringIO()
        with redirect_stderr(buf):
            out = cli.problems(config.load(), "checked")
        self.assertEqual(out, [])
        self.assertIn("aipb playbook: WARNING: autorun by: unknown role 'ghost'", buf.getvalue())
        self.assertIn("plugin could not be asked", buf.getvalue())
        raw = self.read(self.concept)
        buf = io.StringIO()
        with redirect_stderr(buf):
            out = plan_autorun.concept_problems(config.load(), raw, raw, self.concept)
        self.assertEqual(out, [])
        self.assertIn("aipb playbook: WARNING: autorun by: unknown role 'ghost'", buf.getvalue())
        self.assertIn("plugin could not be asked", buf.getvalue())

    def test_share_prints_the_plugin_warning(self):
        self.stored()
        self.connect()
        self.set_concept(CONCEPT.replace("by:     devops", "by:     ghost"))
        routes = {self.ROUTE % ("checked", "ghost"): {"rc": 1, "stdout": json.dumps({"error": "not found"})},
                  "POST /plugins/ai-playbooks/api/v1/playbooks/checked/versions": {"stdout": json.dumps(
                      {"playbook": "checked", "version": 1, "created": True, "page": "/plug/ai-playbooks/checked"})}}
        self.aimost(known={"builder": {"inbox": True, "wakes_closed": True}}, api={"routes": routes})
        rc, out, err = pb("share", "checked")
        self.assertEqual(rc, 0, err)
        self.assertIn("aipb playbook: WARNING: autorun by: unknown role 'ghost'", err)
        self.assertIn("plugin could not be asked", err)

    def test_a_person_of_playbook_people_in_by_stays_an_error(self):
        self.connect()
        self.set_concept(CONCEPT.replace("by:     devops", "by:     devops, alice"))
        self.aimost(known={}, **self.roles_api(["devops"], [{"name": "devops", "known": True}]))
        out = self.problems()
        self.assertTrue(any("alice" in p and "person" in p for p in out), out)
        self.assertFalse(any("devops" in p for p in out), out)
        self.assertFalse(any("roles?names" in c["args"][2] and "alice" in c["args"][2] for c in self.api_calls()), self.api_calls())

if __name__ == "__main__":
    unittest.main()
