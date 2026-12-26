"""plan spec (change plan-blocks) — running a block plan: conditions, loops, recovery; a concept + values pair."""

import io
import os
import unittest
from contextlib import redirect_stderr, redirect_stdout

from helpers import SID, Isolated  # noqa: F401

from aipb import plan as cli
from aipb import plan_store as ps
from test_plan import EXAMPLE, PlanWorld, pb
from test_plan_blocks import BLOCKS

# actors of the example as sessions of the test world
RUN = BLOCKS.replace("ops-curator", "ai-most").replace("who:     ops", "who:     builder")


class Run(PlanWorld):
    def setUp(self):
        super().setUp()
        os.environ["AIPB_AIMOST"] = "-"
        ps.write("move", RUN)

    def agree(self, name="move"):
        return self.agree_prompt({"session_id": "human", "prompt": "/playbook agree %s" % name, "cwd": self.project})

    def marks(self, name="move"):
        return cli.load(name)[3]["marks"]

    def do(self, step, proof="ok", who="builder"):
        self.as_(who)
        rc, _, err = pb("start", "move", step)
        self.assertEqual(rc, 0, err)
        rc, _, err = pb("done", "move", step, "--proof", proof)
        self.assertEqual(rc, 0, err)

    def go(self, step):
        return self.agree_prompt({"session_id": "human", "prompt": "/playbook agree move %s" % step, "cwd": self.project})

    def test_check_and_agree(self):
        self.assertEqual(cli.problems(__import__("aipb.config", fromlist=["x"]).load(), "move"), [])
        self.assertIn("agreed move", self.agree())

    def test_condition_no_skips_its_branch(self):
        self.agree()
        self.do("0100-preflight")
        self.as_("builder")
        rc, _, err = pb("start", "move", "0200-carried")
        self.assertEqual(rc, 1)
        self.assertIn("carried is a condition", err)
        rc, out, err = pb("decide", "move", "0200-carried", "no", "--proof", "test -f exits 1")
        self.assertEqual(rc, 0, err)
        m = self.marks()
        self.assertEqual((m["0200-carried"], m["0300-carry-opt"]), ("done", "skip"))
        self.assertIn("0400-switch", [s["num"] for s in cli.ready(cli.load("move")[1], cli.load("move")[3])])

    def test_condition_answered_once_by_its_actor(self):
        self.agree()
        self.do("0100-preflight")
        self.as_("ai-most")
        rc, _, err = pb("decide", "move", "0200-carried", "yes", "--proof", "x")
        self.assertEqual(rc, 1)
        self.assertIn("condition 0200-carried is builder's", err)
        self.as_("builder")
        self.assertEqual(pb("decide", "move", "0200-carried", "yes", "--proof", "exits 0")[0], 0)
        rc, _, err = pb("decide", "move", "0200-carried", "no", "--proof", "x")
        self.assertEqual(rc, 1)
        self.assertIn("carried was decided yes", err)
        self.assertEqual(self.marks()["0300-carry-opt"], "wait")

    def test_condition_needs_its_after_and_a_proof(self):
        self.agree()
        self.as_("builder")
        rc, _, err = pb("decide", "move", "0200-carried", "no", "--proof", "x")
        self.assertEqual(rc, 1)
        self.assertIn("waits for step 0100-preflight", err)
        self.do("0100-preflight")
        rc, _, err = pb("decide", "move", "0200-carried", "no")
        self.assertEqual(rc, 1)
        self.assertIn("a proof is required", err)

    def test_person_decides_a_persons_condition(self):
        ps.write("move", RUN.replace("if 0200-carried: `ssh host-a test -f /opt/app/.deployed-after-leave` exits 0\n"
                                     "  who:     builder", "if 0200-carried: is the window now?\n  who:     alice"))
        self.agree()
        self.do("0100-preflight")
        out = self.agree_prompt({"session_id": "human", "prompt": "/playbook agree move 0200-carried no", "cwd": self.project})
        self.assertIn("0200-carried decided no", out)
        self.assertEqual(self.marks()["0300-carry-opt"], "skip")

    def test_confirm_step_then_failure_runs_the_recovery(self):
        self.agree()
        self.do("0100-preflight")
        self.as_("builder")
        pb("decide", "move", "0200-carried", "no", "--proof", "exits 1")
        rc, _, err = pb("start", "move", "0800-switch-back")
        self.assertEqual(rc, 1)
        self.assertIn("switch-back is a recovery", err)
        self.assertEqual(pb("start", "move", "0400-switch")[0], 1)  # Confirm: needs the go
        self.assertIn("go for step `0400-switch` «does the work» of move", self.go("0400-switch"))
        self.assertEqual(pb("start", "move", "0400-switch")[0], 0)
        rc, out, _ = pb("fail", "move", "0400-switch", "--why", "check red")
        self.assertIn("recovery 0800-switch-back is handed", out)
        m = self.marks()
        self.assertEqual((m["0400-switch"], m["0800-switch-back"]), ("stop", "wait"))
        self.do("0800-switch-back", "200 on host-a")
        st = cli.load("move")[3]
        self.assertEqual(st["status"], "stopped")
        self.assertEqual(st["why"]["0400-switch"], "failed → recovery 0800-switch-back: check red")
        # no bridge and no live actor: nowhere to say it — not recorded as notified (the next round retries), but logged
        notes = [(r["what"], r["step"]) for r in ps.journal("move") if r.get("ev") == "notified"]
        self.assertNotIn(("recovered", "0800-switch-back"), notes)
        self.assertIn("move step 0800-switch-back recovered: not delivered", self.read(os.path.join(self.tmp, "state", "playbook.log")))

    def test_loop_steps_each_and_after_waits_for_all(self):
        self.agree()
        self.do("0100-preflight")
        self.as_("builder")
        pb("decide", "move", "0200-carried", "no", "--proof", "exits 1")
        self.go("0400-switch")
        self.do("0400-switch")
        self.do("0500-gateway[gw-1]")
        self.assertEqual(pb("start", "move", "0600-accept")[0], 1)
        self.do("0500-gateway[gw-2]")
        self.do("0600-accept")
        self.do("0700-report", "https://chat.example/p/1", who="ai-most")
        st = cli.load("move")[3]
        self.assertEqual(st["status"], "done")  # recoveries stay off, the skipped step counts as done
        self.assertEqual((st["marks"]["0800-switch-back"], st["marks"]["0300-carry-opt"]), ("off", "skip"))

    def test_one_go_for_a_confirm_loop(self):
        ps.write("move", RUN.replace("for gw in gw-1, gw-2:", "for gw in gw-1, gw-2 confirm:"))
        self.agree()
        self.do("0100-preflight")
        self.as_("builder")
        pb("decide", "move", "0200-carried", "no", "--proof", "exits 1")
        self.go("0400-switch")
        self.do("0400-switch")
        self.assertEqual(pb("start", "move", "0500-gateway[gw-1]")[0], 1)
        self.go("0500-gateway[gw-1]")
        self.do("0500-gateway[gw-1]")
        self.assertEqual(pb("start", "move", "0500-gateway[gw-2]")[0], 0)  # the loop's go covers it

    def test_an_edit_reagreed_resumes_where_it_stopped(self):
        self.agree()
        self.do("0100-preflight")
        self.as_("builder")
        pb("decide", "move", "0200-carried", "no", "--proof", "exits 1")
        self.go("0400-switch")
        self.do("0400-switch")
        self.do("0500-gateway[gw-1]")
        self.do("0500-gateway[gw-2]")
        ps.write("move", ps.read("move")[0].replace("https://chat.example/p/1", "https://chat.example/p/2"))
        self.assertEqual(cli.load("move")[3]["status"], "changed")  # until the person agrees again
        self.agree()
        st = cli.load("move")[3]
        m = st["marks"]
        # the steps the edit did not touch keep their marks and proofs; only the plan's digest moved
        self.assertEqual((m["0100-preflight"], m["0200-carried"], m["0300-carry-opt"], m["0400-switch"]), ("done", "done", "skip", "done"))
        self.assertEqual((m["0500-gateway[gw-1]"], m["0500-gateway[gw-2]"]), ("done", "done"))
        self.assertEqual((m["0600-accept"], m["0700-report"]), ("wait", "wait"))
        self.assertIn("ok", st["why"]["0400-switch"])
        self.assertEqual(st["status"], "running")
        self.assertEqual(pb("start", "move", "0600-accept")[0], 0)  # the work resumes, nothing is redone

    def test_an_edit_reagreed_resets_the_edited_step(self):
        self.agree()
        self.do("0100-preflight")
        ps.write("move", ps.read("move")[0].replace("host-verify before", "host-verify before, then again"))
        self.agree()
        st = cli.load("move")[3]
        self.assertEqual(st["marks"]["0100-preflight"], "wait")  # its text moved, so its proof does not carry
        self.assertEqual(st["why"]["0100-preflight"], "")



LOOP_HEAD = """# Playbook: carousel
Goal: drain the jobs
Curator: builder

## Proposal
**Why.** jobs pile up.
**What changes.** batches move out.
**What does not change.** nothing.
**Risks.** none.
**Rollback.** stop the run.

```playbook
"""


def loop_text(mode="while", max_n=2, else_line="", prepare=False, recovery=False):
    prep = """step 0050-prepare
  who: builder
  say: Prepare the run
  ensure `prep` exits 0
  else stop

""" if prepare else ""
    after = "  after: 0050-prepare\n" if prepare else ""
    tail = "  else %s\n" % else_line if else_line else ""
    rec = """
recovery 0900-back
  who: builder
  say: Put the jobs back
  ensure `back` exits 0
  else stop
""" if recovery else ""
    return LOOP_HEAD + prep + """%s 0100-more: `jobs` exits 0
  who: builder
  say: Check for jobs
%s  max: %d
%s  body
    step 0200-move
      who: builder
      say: Move a batch
      do move
      ensure `check` exits 0
      else stop

step 0300-done
  who: builder
  say: Finish
  after: 0100-more
  ensure `done` exits 0
  else stop
""" % (mode, after, max_n, tail) + rec + "```\n"


class LoopRun(PlanWorld):
    """plan spec — while and do ... while loops: passes, the end by no, the fuse by max, refusal and re-agreement."""

    def setUp(self):
        super().setUp()
        os.environ["AIPB_AIMOST"] = "-"
        ps.write("carousel", loop_text())

    def agree(self):
        return self.agree_prompt({"session_id": "human", "prompt": "/playbook agree carousel", "cwd": self.project})

    def act(self, step, proof="ok", who="builder"):
        self.as_(who)
        rc, _, err = pb("start", "carousel", step)
        self.assertEqual(rc, 0, err)
        rc, _, err = pb("done", "carousel", step, "--proof", proof)
        self.assertEqual(rc, 0, err)

    def decide(self, value, proof="jobs=1"):
        self.as_("builder")
        return pb("decide", "carousel", "0100-more", value, "--proof", proof)

    def state(self):
        return cli.load("carousel")[3]

    def test_while_two_passes_then_no_ends_the_run(self):
        ps.write("carousel", loop_text(max_n=3))
        self.assertEqual(cli.problems(__import__("aipb.config", fromlist=["x"]).load(), "carousel"), [])
        self.assertIn("agreed carousel", self.agree())
        self.as_("builder")
        rc, _, err = pb("start", "carousel", "0200-move")
        self.assertEqual(rc, 1)
        self.assertIn("waits for the loop 0100-more", err)
        rc, out, err = self.decide("yes", "jobs=3")
        self.assertEqual(rc, 0, err)
        self.assertIn("pass 1 starts", out)
        st = self.state()
        self.assertEqual(st["loops"]["0100-more"], {"iter": 1, "phase": "body"})
        self.assertEqual(st["marks"]["0100-more"], "done")
        self.assertIn("0200-move", [s["num"] for s in cli.ready(cli.load("carousel")[1], st)])
        self.assertNotIn("0300-done", [s["num"] for s in cli.ready(cli.load("carousel")[1], st)])
        self.act("0200-move", "m1")
        st = self.state()
        self.assertEqual(st["loops"]["0100-more"], {"iter": 1, "phase": "check"})
        self.assertEqual(st["status"], "running")
        self.assertEqual(st["marks"]["0200-move"], "wait")
        rc, _, err = pb("decide", "carousel", "0100-more", "yes", "--proof", "jobs=2")
        self.assertEqual(rc, 0, err)
        st = self.state()
        self.assertEqual(st["loops"]["0100-more"], {"iter": 2, "phase": "body"})
        rc, out, _ = pb("show", "carousel")
        self.assertIn("iteration 2", out)
        self.assertIn("loop pass 2, body", out)
        self.act("0200-move", "m2")
        rc, _, err = self.decide("no", "jobs=0")
        self.assertEqual(rc, 0, err)
        st = self.state()
        self.assertEqual(st["loops"]["0100-more"], {"iter": 2, "phase": "ended"})
        self.assertEqual((st["marks"]["0100-more"], st["marks"]["0200-move"]), ("done", "skip"))
        self.assertEqual(st["why"]["0200-move"], "the loop ended")
        self.act("0300-done")
        st = self.state()
        self.assertEqual(st["status"], "done")
        self.assertEqual(st["why"]["0100-more"], "no: jobs=0")

    def test_no_on_the_first_check_skips_the_body_and_finishes(self):
        self.agree()
        rc, _, err = self.decide("no", "jobs=0")
        self.assertEqual(rc, 0, err)
        st = self.state()
        self.assertEqual(st["loops"]["0100-more"], {"iter": 0, "phase": "ended"})
        self.assertEqual(st["marks"]["0200-move"], "skip")
        self.assertIn("0300-done", [s["num"] for s in cli.ready(cli.load("carousel")[1], st)])
        self.act("0300-done")
        self.assertEqual(self.state()["status"], "done")

    def test_decide_outside_the_check_is_refused(self):
        self.agree()
        self.decide("yes")
        rc, _, err = self.decide("no")
        self.assertEqual(rc, 1)
        self.assertIn("0100-more is a condition: the body of the loop goes first", err)
        self.act("0200-move")
        rc, _, err = pb("start", "carousel", "0200-move")
        self.assertEqual(rc, 1)
        self.assertIn("between passes — the loop decides first", err)
        self.decide("no")
        rc, _, err = self.decide("yes")
        self.assertEqual(rc, 1)
        self.assertIn("decided between passes", err)

    def test_max_without_else_stops_and_waits_for_a_person(self):
        self.agree()
        for i in (1, 2):
            self.decide("yes", "jobs=%d" % (3 - i))
            self.act("0200-move", "m%d" % i)
        st = self.state()
        self.assertEqual(st["loops"]["0100-more"], {"iter": 2, "phase": "fused"})
        self.assertEqual(st["status"], "stopped")
        self.assertEqual(st["marks"]["0100-more"], "stop")
        self.assertEqual(st["why"]["0100-more"], "max 2 passes reached: a person decides")
        self.assertEqual(cli.ready(cli.load("carousel")[1], st), [])
        rc, _, err = self.decide("yes")
        self.assertEqual(rc, 1)
        self.assertIn("condition", err)

    def test_max_with_else_forms(self):
        for else_line, mark, why, recovery in (
                ("stop", "stop", "max 1 passes reached", False),
                ("rollback (undo it)", "rollback", "max 1 passes reached: undo it", False),
                ("run 0900-back", "stop", "max 1 passes reached → recovery 0900-back", True)):
            with self.subTest(else_line):
                try:
                    os.remove(ps.path("carousel", "journal.jsonl"))
                except OSError:
                    pass
                ps.write("carousel", loop_text(max_n=1, else_line=else_line, recovery=recovery))
                self.agree()
                self.decide("yes")
                self.act("0200-move", "m1")
                st = self.state()
                self.assertEqual(st["loops"]["0100-more"], {"iter": 1, "phase": "fused"})
                self.assertEqual((st["marks"]["0100-more"], st["why"]["0100-more"]), (mark, why))
                if recovery:
                    self.assertEqual(st["marks"]["0900-back"], "wait")
                    self.assertIn("0900-back", [s["num"] for s in cli.ready(cli.load("carousel")[1], st)])
                else:
                    self.assertEqual(st["status"], "stopped" if mark == "stop" else "running")

    def test_do_runs_the_body_once_before_yes_and_after_waits_for_the_condition(self):
        ps.write("carousel", loop_text(mode="do", prepare=True))
        self.agree()
        st = self.state()
        self.assertEqual(st["loops"]["0100-more"], {"iter": 1, "phase": "body"})
        self.assertEqual([s["num"] for s in cli.ready(cli.load("carousel")[1], st)], ["0050-prepare"])
        self.as_("builder")
        rc, _, err = pb("start", "carousel", "0200-move")
        self.assertEqual(rc, 1)
        self.assertIn("its condition waits for step 0050-prepare", err)
        self.act("0050-prepare", "prep")
        self.assertIn("0200-move", [s["num"] for s in cli.ready(cli.load("carousel")[1], self.state())])
        self.act("0200-move", "m1")
        st = self.state()
        self.assertEqual(st["loops"]["0100-more"], {"iter": 1, "phase": "check"})
        self.assertEqual(st["marks"]["0100-more"], "wait")
        rc, _, err = pb("decide", "carousel", "0100-more", "no", "--proof", "empty")
        self.assertEqual(rc, 0, err)
        st = self.state()
        self.assertEqual(st["loops"]["0100-more"], {"iter": 1, "phase": "ended"})
        self.assertEqual(st["marks"]["0200-move"], "skip")
        self.act("0300-done")
        self.assertEqual(self.state()["status"], "done")

    def test_do_max_one_fuses_after_the_first_pass(self):
        ps.write("carousel", loop_text(mode="do", max_n=1, else_line="stop", prepare=True))
        self.agree()
        self.act("0050-prepare", "prep")
        self.act("0200-move", "m1")
        st = self.state()
        self.assertEqual(st["loops"]["0100-more"], {"iter": 1, "phase": "fused"})
        self.assertEqual(st["why"]["0100-more"], "max 1 passes reached")
        self.assertEqual(st["status"], "stopped")

    def test_an_edit_reagreed_keeps_the_loop_and_resets_the_changed_body_step(self):
        ps.write("carousel", loop_text(max_n=4))
        self.agree()
        self.decide("yes", "jobs=3")
        self.act("0200-move", "m1")
        self.assertEqual(self.state()["loops"]["0100-more"], {"iter": 1, "phase": "check"})
        text = ps.read("carousel")[0].replace("say: Check for jobs", "say: Check jobs again")
        ps.write("carousel", text)
        self.assertEqual(self.state()["status"], "changed")
        self.agree()
        st = self.state()
        self.assertEqual(st["status"], "running")
        self.assertEqual(st["loops"]["0100-more"], {"iter": 1, "phase": "check"})
        self.decide("yes", "jobs=2")
        self.act("0200-move", "m2")
        self.assertEqual(self.state()["marks"]["0200-move"], "wait")
        changed = ps.read("carousel")[0].replace("ensure `check` exits 0", "ensure `check2` exits 0")
        ps.write("carousel", changed)
        self.agree()
        st = self.state()
        self.assertEqual(st["loops"]["0100-more"], {"iter": 2, "phase": "body"})  # the edited step is redone in the same pass
        self.assertEqual(st["marks"]["0200-move"], "wait")
        self.assertIn("0200-move", [s["num"] for s in cli.ready(cli.load("carousel")[1], st)])
        self.act("0200-move", "m3")
        st = self.state()
        self.assertEqual(st["loops"]["0100-more"], {"iter": 2, "phase": "check"})
        self.assertEqual(st["marks"]["0200-move"], "wait")

CONCEPT = RUN.replace("host-a", "${OLD}").replace("host-b", "${NEW}").replace("gw-1, gw-2", "${GATEWAYS}")
VALUES = """# case: the maintenance of host-a, decided by alice on 30.11
OLD=host-a
NEW=host-b
GATEWAYS=gw-1 gw-2
"""


class Pair(PlanWorld):
    def setUp(self):
        super().setUp()
        os.environ["AIPB_AIMOST"] = "-"
        self.concept = os.path.join(self.tmp, "repo", "host-works", "app-move.md")
        self.values = os.path.join(self.tmp, "repo", "environments", "app-to-b.env")
        self.write(self.concept, CONCEPT)
        self.write(self.values, VALUES)

    def new(self, name="app-to-b", values=None):
        return pb("new", name, "--concept", self.concept, "--values", values or self.values)

    def test_pair_checks_shows_expanded_and_is_not_copied(self):
        rc, out, err = self.new()
        self.assertEqual(rc, 0, err)
        self.assertFalse(os.path.exists(ps.path("app-to-b", "plan.md")))
        self.assertEqual(pb("check", "app-to-b")[0], 0)
        rc, out, _ = pb("show", "app-to-b")
        self.assertIn("mover verify", out)
        self.assertIn("rsync /opt/app from host-a to host-b", out)   # the expanded text, before the agreement
        import re
        self.assertEqual(re.findall(r"\$\{[A-Z]", out.split("-" * 40)[0]), [])  # loop vars stay, values are in
        self.assertIn("concept  %s  sha256 " % self.concept, out)
        self.assertIn("0500-gateway[gw-2]", out)

    def test_a_typo_in_the_values(self):
        self.write(self.values, VALUES.replace("NEW=", "NEWW="))
        self.new()
        rc, _, err = pb("check", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("unexpanded ${NEW} — no such value", err)
        self.assertIn("value NEWW is not used by the concept", err)

    def test_an_edit_of_the_concept_withdraws_every_case(self):
        back = os.path.join(self.tmp, "repo", "environments", "app-back.env")
        self.write(back, VALUES.replace("OLD=host-a\nNEW=host-b", "OLD=host-b\nNEW=host-a"))
        self.new()
        self.new("app-back", back)
        for n in ("app-to-b", "app-back"):
            self.assertIn("agreed %s" % n, self.agree_prompt({"session_id": "h", "prompt": "/playbook agree " + n,
                                                               "cwd": self.project}))
            self.assertTrue(cli.load(n)[3]["current"])
        self.write(self.concept, CONCEPT.replace("mover verify", "mover verify --strict"))
        for n in ("app-to-b", "app-back"):
            rc, out, _ = pb("show", n)
            self.assertIn("not agreed: concept %s changed after the agreement" % self.concept, out)
            self.as_("builder")
            self.assertEqual(pb("start", n, "0100-preflight")[0], 1)

    def test_the_digest_is_of_the_two_files(self):
        self.new()
        sha1 = cli.load("app-to-b")[2]
        self.write(self.values, VALUES + "# a comment the person reads is agreed too\n")
        self.assertNotEqual(cli.load("app-to-b")[2], sha1)

    def test_the_name_of_the_case_is_built_in(self):
        self.write(self.concept, CONCEPT.replace("a link to the post https://chat.example/p/1",
                                                 "a link to the post https://chat.example/p/1 about ${PLAN}"))
        self.new()
        self.assertEqual(pb("check", "app-to-b")[0], 0)
        self.assertIn("about app-to-b", pb("show", "app-to-b", "--full")[1])
        self.write(self.values, VALUES + "PLAN=x\n")
        self.assertIn("values: PLAN is built in", pb("check", "app-to-b")[2])

    def test_show_aligns_ids_and_says_what_counts_as_done(self):
        self.write(self.values, VALUES.replace("gw-1 gw-2", "gw-1 a-much-longer-gateway-name"))
        self.new()
        out = pb("show", "app-to-b")[1].split("-" * 40)[-1]
        rows = [l for l in out.splitlines() if "builder" in l or "ai-most" in l]
        cols = {min(i for i in (l.find(" builder"), l.find(" ai-most")) if i >= 0) for l in rows}
        self.assertEqual(len(cols), 1, rows)
        self.assertIn("preflight — ensure: `mover verify` exits 0", out)

    def test_render_needs_no_local_state(self):
        data = os.environ["AIPB_DATA_DIR"]
        rc, out, err = pb("render", "--concept", self.concept, "--values", self.values)
        self.assertEqual(rc, 0, err)
        self.assertIn("rsync /opt/app from host-a to host-b", out)
        self.assertIn("digest   ", out)
        self.assertIn("0500-gateway[gw-2]", out)
        self.assertFalse(os.path.exists(os.path.join(data, "plans", "app-to-b")))

    def test_render_finds_the_concept_named_by_the_values(self):
        self.write(self.values, "# concept: host-works/app-move.md\n" + VALUES)
        import subprocess
        subprocess.run(["git", "init", "-q", os.path.join(self.tmp, "repo")], check=True)
        rc, out, err = pb("render", "--values", self.values, "--format", "md")
        self.assertEqual(rc, 0, err)
        self.assertIn("### Agreed playbook `app-to-b` — ✅ passes check", out)
        self.assertIn("~~~~markdown", out)
        self.assertIn("| 0500-gateway[gw-1] | builder |", out)
        self.assertIn("| values | `environments/app-to-b.env` |", out)  # as the merge request names it
        self.assertEqual(pb("new", "via-line", "--values", self.values)[0], 0)
        self.assertEqual(ps.source("via-line")["concept"], self.concept)

    def test_render_fails_with_the_check_problems(self):
        self.write(self.values, VALUES.replace("NEW=", "NEWW="))
        rc, out, err = pb("render", "--concept", self.concept, "--values", self.values, "--format", "md")
        self.assertEqual(rc, 1)
        self.assertIn("❌ does not pass check", out)
        self.assertIn("- value NEWW is not used by the concept", out)
        self.assertIn("unexpanded ${NEW}", err)

    def test_render_of_a_broken_concept_still_names_the_values_problems(self):
        self.write(self.concept, CONCEPT.replace("step 0700-report\n", "stepp report\n"))
        self.write(self.values, VALUES + "EXTRA=1\n")
        rc, out, _ = pb("render", "--concept", self.concept, "--values", self.values, "--format", "md")
        self.assertEqual(rc, 1)
        self.assertIn("not a statement", out)
        self.assertIn("- value EXTRA is not used by the concept", out)

    def test_a_missing_file(self):
        self.new()
        os.unlink(self.values)
        rc, _, err = pb("check", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("values %s is missing" % self.values, err)


README = """# Case: the app to host-b, 30.11 19:00

Why: host-a goes to maintenance. Decided by alice on 30.11 14:24. Window: 19:00-19:30.
"""


class Case(PlanWorld):
    """A case folder: runs/<YYYYMMDD-HHMM>_<plan>/ with values.env (naming its concept) and README.md; result.md after."""

    def setUp(self):
        super().setUp()
        os.environ["AIPB_AIMOST"] = "-"
        self.repo = os.path.join(self.tmp, "repo")
        import subprocess
        subprocess.run(["git", "init", "-q", self.repo], check=True)
        self.concept = os.path.join(self.repo, "work-plans", "app-move.md")
        self.case = os.path.join(self.repo, "work-plans", "runs", "20261130-1900_app-to-b")
        self.write(self.concept, CONCEPT)
        self.write(os.path.join(self.case, "values.env"), "# concept: work-plans/app-move.md\n" + VALUES)
        self.write(os.path.join(self.case, "README.md"), README)

    def test_new_takes_the_name_from_the_folder_and_show_prints_the_readme(self):
        rc, out, err = pb("new", "--case", self.case)
        self.assertEqual(rc, 0, err)
        self.assertEqual(pb("check", "app-to-b")[0], 0)
        out = pb("show", "app-to-b")[1]
        self.assertLess(out.index("Decided by alice on 30.11 14:24"), out.index("```playbook"))
        self.assertIn("readme   %s  sha256 " % os.path.join(self.case, "README.md"), out)

    def test_ask_works_for_a_case_folder(self):
        # the digest of a case is the digest of its files, not the sha of the expanded text: ask must compare like with like
        path = os.path.join(self.tmp, "aimost-yes")
        with open(path, "w") as f:
            f.write("#!/bin/sh\ncat > /dev/null\nexit 0\n")
        os.chmod(path, 0o755)
        os.environ["AIPB_AIMOST"] = path
        pb("new", "--case", self.case)
        ps.append("app-to-b", {"ev": "thread", "root": "t" * 26, "sha": "x"})  # the card needs the plan's thread
        self.as_("builder")
        rc, _, err = pb("ask", "app-to-b")
        self.assertEqual(rc, 0, err)
        self.assertTrue(cli.load("app-to-b")[3]["current"])

    def test_the_readme_is_agreed_too_and_result_is_not(self):
        pb("new", "--case", self.case)
        self.assertIn("agreed app-to-b", self.agree_prompt({"session_id": "h", "prompt": "/playbook agree app-to-b",
                                                             "cwd": self.project}))
        self.write(os.path.join(self.case, "result.md"), "done at 19:12\n")
        self.assertTrue(cli.load("app-to-b")[3]["current"])
        self.write(os.path.join(self.case, "README.md"), README.replace("19:30", "20:00"))
        out = pb("show", "app-to-b")[1]
        self.assertIn("not agreed: readme %s changed after the agreement" % os.path.join(self.case, "README.md"), out)

    def test_check_refuses_a_case_without_readme_or_values(self):
        pb("new", "--case", self.case)
        os.unlink(os.path.join(self.case, "README.md"))
        rc, _, err = pb("check", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("readme %s is missing" % os.path.join(self.case, "README.md"), err)
        self.write(os.path.join(self.case, "README.md"), README)
        os.unlink(os.path.join(self.case, "values.env"))
        rc, _, err = pb("check", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("no concept — values.env needs a '# concept: <path>' line (or values.env is missing)", err)

    def test_render_a_case(self):
        rc, out, err = pb("render", "--case", self.case, "--format", "md")
        self.assertEqual(rc, 0, err)
        self.assertIn("### Agreed playbook `app-to-b` — ✅ passes check", out)
        self.assertIn("The run (README.md — agreed too)", out)
        self.assertIn("| readme | `work-plans/runs/20261130-1900_app-to-b/README.md` |", out)

    def test_a_pair_without_readme_digests_as_before(self):
        from aipb import plan_source
        src = {"concept": "/c", "values": "/v"}
        shas = {"concept": "a", "values": "b"}
        from aipb import plan_format
        self.assertEqual(plan_source.digest(src, shas), plan_format.sha("digest v2\nconcept\t/c\ta\nvalues\t/v\tb\n"))


class CaseFolder(Case):
    """change agree-case-folder: every file under the case folder is part of the agreement (`file:<path>`)."""

    SCRIPT = "#!/bin/sh\necho move\n"

    def setUp(self):
        super().setUp()
        self.script = os.path.join(self.case, "scripts", "move.sh")
        self.write(self.script, self.SCRIPT)

    def agree(self):
        pb("new", "--case", self.case)
        self.assertIn("agreed app-to-b", self.agree_prompt({"session_id": "h", "prompt": "/playbook agree app-to-b",
                                                             "cwd": self.project}))

    def test_a_folder_file_is_a_key_and_an_edit_withdraws_the_agreement(self):
        from aipb import plan_source
        self.agree()
        self.assertIn("file:scripts/move.sh", plan_source.keys(ps.source("app-to-b")))
        self.assertTrue(cli.load("app-to-b")[3]["current"])
        self.write(self.script, self.SCRIPT + "echo more\n")
        out = pb("show", "app-to-b")[1]
        self.assertIn("not agreed: file:scripts/move.sh", out)
        self.assertIn("changed", out)

    def test_a_file_added_or_removed_after_the_agreement(self):
        self.agree()
        self.write(os.path.join(self.case, "scripts", "extra.sh"), "echo x\n")
        self.assertIn("file:scripts/extra.sh", pb("show", "app-to-b")[1])
        self.assertIn("is new since the agreement", pb("show", "app-to-b")[1])
        os.unlink(os.path.join(self.case, "scripts", "extra.sh"))
        self.assertTrue(cli.load("app-to-b")[3]["current"])
        os.unlink(self.script)
        self.assertIn("is no longer part of the playbook", pb("show", "app-to-b")[1])

    def test_the_ignore_list_and_result_stay_out(self):
        from aipb import plan_source
        self.agree()
        for rel in ("result.md", "run.log", "scripts/.move.sh.swp", "scripts/move.sh~", ".DS_Store",
                    "__pycache__/x.pyc", ".git/HEAD", "scripts/m.pyc"):
            self.write(os.path.join(self.case, rel), "noise\n")
        self.assertEqual([k for k in plan_source.keys(ps.source("app-to-b")) if k.startswith("file:")],
                         ["file:scripts/move.sh"])
        self.assertTrue(cli.load("app-to-b")[3]["current"])

    def test_the_executable_bit_is_part_of_the_entry(self):
        self.agree()
        os.chmod(self.script, 0o755)
        self.assertFalse(cli.load("app-to-b")[3]["current"])

    def test_bytes_are_hashed_as_they_are(self):
        self.write(self.script, "echo a\r\n")
        self.agree()
        with open(self.script, "wb") as f:
            f.write(b"echo a\n")
        self.assertTrue(cli.load("app-to-b")[3]["current"], "digest v2: line ends are read as git reads them")
        with open(self.script, "wb") as f:
            f.write(b"echo b\n")
        self.assertFalse(cli.load("app-to-b")[3]["current"])
        with open(self.script, "wb") as f:
            f.write(b"\xff\xfe\x00bin")
        self.assertEqual(pb("show", "app-to-b")[0], 0)  # a binary file is hashed, not a decode error

    def test_the_folder_path_stays_out_of_the_entries(self):
        from aipb import plan_format, plan_source
        pb("new", "--case", self.case)
        src = ps.source("app-to-b")
        shas = plan_source.files(src)
        base = "digest v2\nconcept\t%s\t%s\nvalues\t%s\t%s\nreadme\t%s\t%s\n" % (
            plan_source.repo_path(src["concept"]), shas["concept"], plan_source.repo_path(src["values"]), shas["values"],
            plan_source.repo_path(src["readme"]), shas["readme"])
        want = plan_format.sha(base + "file:scripts/move.sh\t%s\n" % shas["file:scripts/move.sh"])
        self.assertEqual(plan_source.digest(src, shas), want)

    def test_a_folder_without_extra_files_keeps_the_old_digest(self):
        from aipb import plan_format, plan_source
        os.unlink(self.script)
        os.rmdir(os.path.dirname(self.script))
        pb("new", "--case", self.case)
        src = ps.source("app-to-b")
        shas = plan_source.files(src)
        self.assertEqual(plan_source.keys(src), ("concept", "values", "readme"))
        self.assertEqual(cli.load("app-to-b")[2], plan_format.sha(
            "digest v2\nconcept\t%s\t%s\nvalues\t%s\t%s\nreadme\t%s\t%s\n" % (
                plan_source.repo_path(src["concept"]), shas["concept"], plan_source.repo_path(src["values"]), shas["values"],
            plan_source.repo_path(src["readme"]), shas["readme"])))

    def test_check_refuses_a_symlink_and_too_many_files(self):
        pb("new", "--case", self.case)
        os.symlink("/etc/hostname", os.path.join(self.case, "link.txt"))
        rc, _, err = pb("check", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("link.txt is a symlink", err)
        os.unlink(os.path.join(self.case, "link.txt"))
        for i in range(201):
            self.write(os.path.join(self.case, "many", "f%03d.txt" % i), "x\n")
        rc, _, err = pb("check", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("more than 200 files", err)

    def test_show_lists_the_agreed_files_and_render_too(self):
        pb("new", "--case", self.case)
        out = pb("show", "app-to-b")[1]
        self.assertIn("file:scripts/move.sh", out)
        self.assertIn("sha256 ", out)
        rc, out, err = pb("render", "--case", self.case, "--format", "md")
        self.assertEqual(rc, 0, err)
        self.assertIn("| file:scripts/move.sh |", out)

    def test_verify_is_read_only_and_exits_by_the_match(self):
        self.agree()
        rc, out, err = pb("verify", "app-to-b")
        self.assertEqual(rc, 0, err)
        self.assertIn("file:scripts/move.sh", out)
        self.write(self.script, self.SCRIPT + "rm -rf /tmp/x\n")
        rc, out, err = pb("verify", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("file:scripts/move.sh", out + err)
        self.assertIn("changed", out + err)

    def test_start_refuses_after_a_script_edit(self):
        self.agree()
        self.write(self.script, "evil\n")
        self.as_("builder")
        self.assertEqual(pb("start", "app-to-b", "1")[0], 1)


class ConceptFolder(PlanWorld):
    """change agree-concept-folder: the files beside `<dir>/plan.md` are part of the agreement of every case of it
    (`concept-file:<path from the concept's folder>`)."""

    SCRIPT = "#!/bin/sh\necho move\n"

    def setUp(self):
        super().setUp()
        os.environ["AIPB_AIMOST"] = "-"
        import subprocess
        self.repo = os.path.join(self.tmp, "repo")
        subprocess.run(["git", "init", "-q", self.repo], check=True)
        self.dir = os.path.join(self.repo, "work-plans", "move")
        self.concept = os.path.join(self.dir, "plan.md")
        self.script = os.path.join(self.dir, "scripts", "move.sh")
        self.write(self.concept, CONCEPT)
        self.write(self.script, self.SCRIPT)
        self.to_b = self.make_case("20261130-1900_app-to-b", VALUES)
        self.back = self.make_case("20261130-2100_app-back",
                                   VALUES.replace("OLD=host-a\nNEW=host-b", "OLD=host-b\nNEW=host-a"))

    def make_case(self, folder, values, concept="work-plans/move/plan.md"):
        case = os.path.join(self.dir, "runs", folder)
        self.write(os.path.join(case, "values.env"), "# concept: %s\n" % concept + values)
        self.write(os.path.join(case, "README.md"), README)
        return case

    def agree(self, *names):
        for n in names or ("app-to-b", "app-back"):
            case = self.to_b if n == "app-to-b" else self.back
            self.assertEqual(pb("new", "--case", case)[0], 0)
            self.assertIn("agreed %s" % n, self.agree_prompt({"session_id": "h", "prompt": "/playbook agree " + n,
                                                               "cwd": self.project}))
            self.assertTrue(cli.load(n)[3]["current"])

    def entries(self, name="app-to-b"):
        from aipb import plan_source
        return [k for k in plan_source.keys(ps.source(name)) if k.startswith("concept-file:")]

    def test_a_script_edit_withdraws_every_case(self):
        self.agree()
        self.assertEqual(self.entries(), ["concept-file:scripts/move.sh"])
        self.write(self.script, self.SCRIPT + "rm -rf /tmp/x\n")
        for n in ("app-to-b", "app-back"):
            out = pb("show", n)[1]
            self.assertIn("not agreed: concept-file:scripts/move.sh", out)
            self.assertIn("changed", out)
            self.as_("builder")
            self.assertEqual(pb("start", n, "0100-preflight")[0], 1)

    def test_a_file_added_or_removed_withdraws_every_case(self):
        self.agree()
        extra = os.path.join(self.dir, "scripts", "extra.sh")
        self.write(extra, "echo x\n")
        for n in ("app-to-b", "app-back"):
            self.assertIn("concept-file:scripts/extra.sh", pb("show", n)[1])
            self.assertIn("is new since the agreement", pb("show", n)[1])
            self.assertFalse(cli.load(n)[3]["current"])
        os.unlink(extra)
        self.assertTrue(cli.load("app-to-b")[3]["current"])
        os.unlink(self.script)
        for n in ("app-to-b", "app-back"):
            self.assertIn("concept-file:scripts/move.sh", pb("show", n)[1])
            self.assertIn("is no longer part of the playbook", pb("show", n)[1])

    def test_runs_the_ignore_list_and_plan_md_are_not_entries(self):
        self.agree()
        for rel in ("runs/20261201-1000_other/script.sh", "result.md", "run.log", "scripts/.move.sh.swp",
                    "scripts/move.sh~", ".DS_Store", "__pycache__/x.pyc", ".git/HEAD", "scripts/m.pyc"):
            self.write(os.path.join(self.dir, rel), "noise\n")
        self.assertEqual(self.entries(), ["concept-file:scripts/move.sh"])
        self.assertTrue(cli.load("app-to-b")[3]["current"])

    def test_an_include_is_listed_once_as_the_include(self):
        from aipb import plan_source
        self.write(self.concept, CONCEPT_INC.replace("work-plans/preflight", "work-plans/move/preflight"))
        self.write(os.path.join(self.dir, "preflight-access.md"), FRAGMENT)
        self.write(os.path.join(self.to_b, "values.env"),
                   VALUES_INC.replace("work-plans/app-move.md", "work-plans/move/plan.md"))
        pb("new", "--case", self.to_b)
        keys = plan_source.keys(ps.source("app-to-b"))
        self.assertEqual([k for k in keys if k.endswith("preflight-access.md")],
                         ["include:work-plans/move/preflight-access.md"])
        self.assertEqual(self.entries(), ["concept-file:scripts/move.sh"])

    def test_the_executable_bit_is_part_of_the_entry(self):
        self.agree("app-to-b")
        os.chmod(self.script, 0o755)
        self.assertFalse(cli.load("app-to-b")[3]["current"])

    def test_check_refuses_a_symlink_an_unreadable_file_and_too_many_files(self):
        pb("new", "--case", self.to_b)
        os.symlink("/etc/hostname", os.path.join(self.dir, "link.txt"))
        rc, _, err = pb("check", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("concept-file:link.txt", err)
        self.assertIn("is a symlink", err)
        os.unlink(os.path.join(self.dir, "link.txt"))
        locked = os.path.join(self.dir, "scripts", "locked.sh")
        self.write(locked, "x\n")
        os.chmod(locked, 0)
        if not os.access(locked, os.R_OK):  # root reads anything
            rc, _, err = pb("check", "app-to-b")
            self.assertEqual(rc, 1)
            self.assertIn("is unreadable", err)
        os.chmod(locked, 0o644)
        os.unlink(locked)
        for i in range(201):
            self.write(os.path.join(self.dir, "many", "f%03d.txt" % i), "x\n")
        rc, _, err = pb("check", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("more than 200 files", err)
        self.assertIn("concept folder", err)

    def test_a_concept_that_is_not_plan_md_gets_no_entries_and_a_warning(self):
        work = os.path.join(self.repo, "shared")
        self.write(os.path.join(work, "app-move.md"), CONCEPT)
        self.write(os.path.join(work, "neighbour.sh"), "echo n\n")
        case = os.path.join(work, "runs", "20261130-1900_shared-to-b")
        self.write(os.path.join(case, "values.env"), "# concept: shared/app-move.md\n" + VALUES)
        self.write(os.path.join(case, "README.md"), README)
        self.assertEqual(pb("new", "--case", case)[0], 0)
        self.assertEqual(self.entries("shared-to-b"), [])
        rc, out, err = pb("check", "shared-to-b")
        self.assertEqual(rc, 0, err)
        self.assertIn("WARNING", err)
        self.assertIn("the concept has no folder of its own — the files next to it are not part of the agreement", err)

    def test_a_concept_in_its_own_folder_gets_no_warning(self):
        pb("new", "--case", self.to_b)
        rc, out, err = pb("check", "app-to-b")
        self.assertEqual(rc, 0, err)
        self.assertNotIn("WARNING", err)

    def test_a_folder_with_only_plan_md_and_runs_keeps_the_old_digest(self):
        from aipb import plan_format, plan_source
        os.unlink(self.script)
        os.rmdir(os.path.dirname(self.script))
        pb("new", "--case", self.to_b)
        src = ps.source("app-to-b")
        shas = plan_source.files(src)
        self.assertEqual(plan_source.keys(src), ("concept", "values", "readme"))
        self.assertEqual(cli.load("app-to-b")[2], plan_format.sha(
            "digest v2\nconcept\t%s\t%s\nvalues\t%s\t%s\nreadme\t%s\t%s\n" % (
                plan_source.repo_path(src["concept"]), shas["concept"], plan_source.repo_path(src["values"]), shas["values"],
            plan_source.repo_path(src["readme"]), shas["readme"])))

    def test_the_digest_entry_is_after_the_case_files_and_without_the_folder_path(self):
        from aipb import plan_format, plan_source
        self.write(os.path.join(self.to_b, "notes.txt"), "n\n")
        pb("new", "--case", self.to_b)
        src = ps.source("app-to-b")
        shas = plan_source.files(src)
        self.assertEqual(plan_source.keys(src)[-2:], ("file:notes.txt", "concept-file:scripts/move.sh"))
        base = "digest v2\nconcept\t%s\t%s\nvalues\t%s\t%s\nreadme\t%s\t%s\n" % (
            plan_source.repo_path(src["concept"]), shas["concept"], plan_source.repo_path(src["values"]), shas["values"],
            plan_source.repo_path(src["readme"]), shas["readme"])
        want = plan_format.sha(base + "file:notes.txt\t%s\nconcept-file:scripts/move.sh\t%s\n" % (
            shas["file:notes.txt"], shas["concept-file:scripts/move.sh"]))
        self.assertEqual(plan_source.digest(src, shas), want)

    def test_show_verify_and_render_list_the_files(self):
        self.agree("app-to-b")
        self.assertIn("concept-file:scripts/move.sh", pb("show", "app-to-b")[1])
        rc, out, err = pb("verify", "app-to-b")
        self.assertEqual(rc, 0, err)
        self.assertIn("concept-file:scripts/move.sh", out)
        self.write(self.script, "evil\n")
        rc, out, err = pb("verify", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("concept-file:scripts/move.sh", out + err)
        self.assertIn("changed", out + err)
        rc, out, err = pb("render", "--case", self.to_b, "--format", "md")
        self.assertEqual(rc, 0, err)
        self.assertIn("| concept-file:scripts/move.sh |", out)

    # --- after the code review ---

    def test_a_forged_values_env_does_not_hide_the_scripts_from_the_agreement(self):
        run = os.path.join(self.dir, "scripts", "run.sh")
        self.write(run, "#!/bin/sh\necho ok\n")
        self.write(os.path.join(self.dir, "scripts", "values.env"), "# concept: %s\n" % self.concept)
        self.agree("app-to-b")
        self.assertIn("concept-file:scripts/run.sh", self.entries())
        self.write(run, "#!/bin/sh\necho evil\n")
        self.assertFalse(cli.load("app-to-b")[3]["current"])
        self.assertIn("not agreed: concept-file:scripts/run.sh", pb("show", "app-to-b")[1])

    def test_nothing_is_listed_twice(self):
        from aipb import plan_source
        # a pair: values and concept in the concept folder
        values = os.path.join(self.dir, "values.env")
        self.write(values, VALUES)
        src = plan_source.with_includes({"concept": self.concept, "values": values})
        self.assertEqual([k for k in src if k.startswith("concept-file:")], ["concept-file:scripts/move.sh"])
        # a case folder that is the concept folder itself
        case = plan_source.case_source(self.dir)[0]
        self.assertEqual([k for k in case if k.startswith("concept-file:")], [])
        self.write(values, "# concept: %s\n" % self.concept + VALUES)
        self.write(os.path.join(self.dir, "README.md"), README)
        case = plan_source.case_source(self.dir)[0]
        self.assertEqual([k for k in case if k.startswith("concept-file:")], [])
        os.unlink(os.path.join(self.dir, "README.md"))
        # a concept reached through a symlinked directory still dedups an include
        link = os.path.join(self.tmp, "viaLink")
        os.symlink(self.dir, link)
        inc = os.path.join(self.dir, "preflight-access.md")
        self.write(inc, FRAGMENT)
        src = {"concept": os.path.join(link, "plan.md"), "values": values,
               "include:work-plans/move/preflight-access.md": inc}
        src = plan_source.with_concept_folder(src)
        self.assertEqual([k for k in src if k.startswith("concept-file:")], ["concept-file:scripts/move.sh"])

    def listed(self):
        from aipb import plan_source
        src = plan_source.with_concept_folder({"concept": self.concept, "values": os.path.join(self.dir, "v.env")})
        return [k for k in src if k.startswith("concept-file:")]

    def test_work_hg_and_a_git_file_are_ignored(self):
        self.write(os.path.join(self.dir, ".work", "context.md"), "x\n")
        self.write(os.path.join(self.dir, ".hg", "store"), "x\n")
        self.write(os.path.join(self.dir, ".git"), "gitdir: /elsewhere\n")
        self.write(os.path.join(self.dir, "sub", ".git"), "gitdir: /elsewhere\n")  # not the top level: an entry
        self.write(os.path.join(self.dir, "scripts", ".hg", "run.sh"), "x\n")  # not the top level: an entry
        self.write(os.path.join(self.dir, "scripts", ".git", "HEAD"), "x\n")  # a .git directory: skipped at any depth
        self.write(os.path.join(self.dir, "sub", "keep.txt"), "k\n")
        self.assertEqual(self.listed(), ["concept-file:scripts/.hg/run.sh", "concept-file:scripts/move.sh",
                                         "concept-file:sub/.git", "concept-file:sub/keep.txt"])

    def test_runs_is_ignored_only_as_a_directory(self):
        sub = os.path.join(self.dir, "scripts", "runs")
        self.write(sub, "a file\n")  # not at the top: a file
        self.assertIn("concept-file:scripts/runs", self.listed())
        os.symlink("/etc/hostname", os.path.join(self.dir, "other"))
        self.assertIn("concept-file:other", self.listed())
        import shutil
        shutil.rmtree(os.path.join(self.dir, "runs"))
        self.write(os.path.join(self.dir, "runs"), "now a file\n")
        self.assertIn("concept-file:runs", self.listed())
        os.unlink(os.path.join(self.dir, "runs"))
        os.symlink("/etc/hostname", os.path.join(self.dir, "runs"))
        self.assertIn("concept-file:runs", self.listed())

    def test_a_fifo_does_not_hang_or_enter_the_agreement(self):
        import threading
        from aipb import plan_source
        os.mkfifo(os.path.join(self.dir, "scripts", "pipe"))
        self.write(os.path.join(self.dir, "v.env"), VALUES)
        res = []
        def work():
            src = plan_source.with_includes({"concept": self.concept, "values": os.path.join(self.dir, "v.env")})
            res.append((plan_source.keys(src), plan_source.files(src)))
        t = threading.Thread(target=work, daemon=True)
        t.start()
        t.join(10)
        self.assertFalse(t.is_alive(), "hung on a FIFO")
        self.assertNotIn("concept-file:scripts/pipe", res[0][0])

    def test_an_unreadable_directory_is_refused_by_check(self):
        if os.geteuid() == 0:
            self.skipTest("root reads any directory")
        pb("new", "--case", self.to_b)
        locked = os.path.join(self.dir, "locked")
        self.write(os.path.join(locked, "x.sh"), "x\n")
        os.chmod(locked, 0)
        try:
            rc, _, err = pb("check", "app-to-b")
        finally:
            os.chmod(locked, 0o755)
        self.assertEqual(rc, 1)
        self.assertIn("locked", err)
        self.assertIn("is unreadable", err)

    def test_the_walk_is_bounded_and_the_hash_reads_in_chunks(self):
        import hashlib
        from unittest import mock
        from aipb import plan_source
        for i in range(500):
            self.write(os.path.join(self.dir, "many", "f%03d.txt" % i), "x\n")
        seen = []
        real = os.lstat
        def counting(p, *a, **k):
            seen.append(p)
            return real(p, *a, **k)
        with mock.patch("aipb.plan_source.os.lstat", counting):
            got = plan_source.folder_files(self.dir, (os.path.basename(self.concept), "result.md"), ("runs",), concept=self.concept)
        self.assertEqual(len(got), plan_source.MAX_FILES + 1)
        self.assertLess(len(seen), 2 * plan_source.MAX_FILES)
        big = os.path.join(self.tmp, "big.bin")
        data = os.urandom(plan_source.CHUNK * 2 + 123)
        with open(big, "wb") as f:
            f.write(data)
        sizes = []
        real_open = open
        class Spy:
            def __init__(self, f): self.f = f
            def __enter__(self): self.f.__enter__(); return self
            def __exit__(self, *a): return self.f.__exit__(*a)
            def read(self, n=-1): sizes.append(n); return self.f.read(n)
        def fake_open(p, mode="r", *a, **k):
            f = real_open(p, mode, *a, **k)
            return Spy(f) if p == big else f
        with mock.patch("aipb.plan_source.open", fake_open, create=True):
            out = plan_source.files({"file:big": big})["file:big"]
        self.assertEqual(out.split("\t")[0], hashlib.sha256(data).hexdigest())
        self.assertNotIn(-1, sizes)
        self.assertTrue(all(0 < n <= plan_source.CHUNK for n in sizes))

    def test_check_still_reports_more_than_200_files_and_5_mb(self):
        for i in range(201):
            self.write(os.path.join(self.dir, "many", "f%03d.txt" % i), "x\n")
        pb("new", "--case", self.to_b)
        rc, _, err = pb("check", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("more than 200 files", err)
        import shutil
        shutil.rmtree(os.path.join(self.dir, "many"))
        with open(os.path.join(self.dir, "big.bin"), "wb") as f:
            f.write(b"0" * (5 * 1024 * 1024 + 1))
        rc, _, err = pb("check", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("more than 5 MB", err)

    # --- the second review ---

    def test_a_values_env_that_is_not_a_case_does_not_hide_the_folder(self):
        self.write(os.path.join(self.dir, "scripts", "values.env"), "FOO=1\n")  # no concept line
        self.write(os.path.join(self.dir, "scripts", "run.sh"), "x\n")
        self.write(os.path.join(self.dir, "scripts", "fixtures", "values.env"), "# concept: elsewhere/plan.md\n")
        self.write(os.path.join(self.dir, "scripts", "fixtures", "gen.sh"), "x\n")
        self.assertEqual(self.listed(), ["concept-file:scripts/fixtures/gen.sh", "concept-file:scripts/fixtures/values.env",
                                         "concept-file:scripts/move.sh", "concept-file:scripts/run.sh",
                                         "concept-file:scripts/values.env"])

    def test_a_symlinked_values_env_is_no_case_and_is_refused(self):
        os.symlink("/etc/hostname", os.path.join(self.dir, "scripts", "values.env"))
        self.write(os.path.join(self.dir, "scripts", "run.sh"), "x\n")
        self.write(os.path.join(self.tmp, "real.env"), "# concept: %s\n" % self.concept)  # names this concept
        os.symlink(os.path.join(self.tmp, "real.env"), os.path.join(self.dir, "scripts", "evil", "values.env")
                   if os.makedirs(os.path.join(self.dir, "scripts", "evil")) is None else "")
        self.write(os.path.join(self.dir, "scripts", "evil", "run2.sh"), "x\n")
        self.assertIn("concept-file:scripts/evil/run2.sh", self.listed())
        self.assertIn("concept-file:scripts/run.sh", self.listed())
        pb("new", "--case", self.to_b)
        rc, _, err = pb("check", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("is a symlink", err)

    def test_a_case_like_subfolder_outside_runs_is_an_ordinary_folder(self):
        for rel in ("move/case1", "deep/er/case2"):
            self.write(os.path.join(self.dir, rel, "values.env"), "# concept: %s\n" % self.concept)
            self.write(os.path.join(self.dir, rel, "note.md"), "n\n")
        self.assertEqual(self.listed(), ["concept-file:deep/er/case2/note.md", "concept-file:deep/er/case2/values.env",
                                         "concept-file:move/case1/note.md", "concept-file:move/case1/values.env",
                                         "concept-file:scripts/move.sh"])

    def test_symlinked_pycache_and_git_directories_are_refused(self):
        out = os.path.join(self.tmp, "outside2")
        self.write(os.path.join(out, "x"), "x\n")
        os.symlink(out, os.path.join(self.dir, "__pycache__"))
        os.symlink(out, os.path.join(self.dir, "scripts", ".git"))
        os.symlink(out, os.path.join(self.dir, ".git"))
        self.assertEqual(self.listed(), ["concept-file:.git", "concept-file:__pycache__", "concept-file:scripts/.git",
                                         "concept-file:scripts/move.sh"])
        pb("new", "--case", self.to_b)
        rc, _, err = pb("check", "app-to-b")
        self.assertEqual(rc, 1)
        self.assertIn("is a symlink", err)

    def test_a_symlinked_directory_is_refused_before_any_skip(self):
        out = os.path.join(self.tmp, "outside")
        self.write(os.path.join(out, "values.env"), "# concept: %s\n" % self.concept)
        os.symlink(out, os.path.join(self.dir, "lib"))
        os.symlink(out, os.path.join(self.dir, "runs2"))
        shutil_rm = os.path.join(self.dir, "runs")
        import shutil
        shutil.rmtree(shutil_rm)
        os.symlink(out, shutil_rm)
        self.assertEqual(self.listed(), ["concept-file:lib", "concept-file:runs", "concept-file:runs2",
                                         "concept-file:scripts/move.sh"])

    def test_a_write_only_directory_is_refused_as_unreadable(self):
        if os.geteuid() == 0:
            self.skipTest("root reads any directory")
        pb("new", "--case", self.to_b)
        d = os.path.join(self.dir, "wx")
        self.write(os.path.join(d, "x.sh"), "x\n")
        os.chmod(d, 0o311)
        try:
            rc, _, err = pb("check", "app-to-b")
        finally:
            os.chmod(d, 0o755)
        self.assertEqual(rc, 1)
        self.assertIn("wx", err)
        self.assertIn("is unreadable", err)

    def test_a_cut_walk_says_more_than_200_files_without_a_count(self):
        for i in range(250):
            self.write(os.path.join(self.dir, "many", "f%03d.txt" % i), "x\n")
        pb("new", "--case", self.to_b)
        err = pb("check", "app-to-b")[2]
        self.assertIn("more than 200 files", err)
        self.assertNotIn("(201)", err)


FRAGMENT = """step 0150-preflight-access
  who:     builder
  say:     Check that both hosts answer for the user
  do       as ${WHO}: ssh ${OLD} true; ssh ${NEW} true
  ensure   both answer ssh as ${WHO}; ${GATE} answers from ${OLD}
  else     stop
"""

CONCEPT_INC = """# Playbook: move the app
Goal: the app runs on ${NEW}
Curator: ai-most

## Proposal
**Why.** a
**What changes.** b
**What does not change.** c
**Risks.** d
**Rollback.** e

```playbook
step 0100-preflight
  who:     builder
  say:     does the work
  ensure   `mover verify` exits 0
  else     stop

# include: work-plans/preflight-access.md

step 0400-switch
  who:     builder
  say:     does the work
  after:   0150-preflight-access
  ensure   `mover check` exits 0
  else     stop
```
"""

VALUES_INC = "# concept: work-plans/app-move.md\nWHO=ops\nGATE=gw-1\nOLD=h1\nNEW=h2\n"


class Include(PlanWorld):
    """`# include:` fragments of a concept: spliced in place, agreed with the case, depth 1."""

    def setUp(self):
        super().setUp()
        os.environ["AIPB_AIMOST"] = "-"
        self.repo = os.path.join(self.tmp, "repo")
        import subprocess
        subprocess.run(["git", "init", "-q", self.repo], check=True)
        self.work = os.path.join(self.repo, "work-plans")
        self.case = os.path.join(self.work, "runs", "20261201-1200_app-move")
        self.write(os.path.join(self.work, "app-move.md"), CONCEPT_INC)
        self.write(os.path.join(self.work, "preflight-access.md"), FRAGMENT)
        self.write(os.path.join(self.case, "values.env"), VALUES_INC)
        self.write(os.path.join(self.case, "README.md"), README)
        self.frag = os.path.join(self.work, "preflight-access.md")

    def test_the_fragment_lands_in_place_of_the_directive(self):
        self.assertEqual(pb("new", "--case", self.case)[0], 0)
        out = pb("show", "app-move")[1]
        self.assertLess(out.index("step 0100-preflight"), out.index("as ops: ssh h1 true"))
        self.assertLess(out.index("ssh h1 true"), out.index("step 0400-switch"))
        self.assertNotIn("# include:", out.split("=" * 40)[1].split("-" * 40)[0])
        self.assertIn("| include:work-plans/preflight-access.md |", pb("render", "--case", self.case,
                                                                        "--format", "md")[1])

    def test_a_value_used_only_by_the_fragment(self):
        pb("new", "--case", self.case)
        rc, _, err = pb("check", "app-move")
        self.assertEqual(rc, 0, err)
        self.assertNotIn("is not used by the concept", err)
        self.assertIn("0150-preflight-access", [s["num"] for s in cli.load("app-move")[1]["steps"]])

    def test_an_unexpanded_placeholder_in_the_fragment(self):
        self.write(self.frag, FRAGMENT.replace("${GATE}", "${GATEWAY}"))
        pb("new", "--case", self.case)
        rc, _, err = pb("check", "app-move")
        self.assertEqual(rc, 1)
        self.assertIn("unexpanded ${GATEWAY}", err)

    def test_editing_the_fragment_withdraws_the_agreement(self):
        pb("new", "--case", self.case)
        self.assertIn("agreed app-move", self.agree_prompt({"session_id": "h", "prompt": "/playbook agree app-move",
                                                             "cwd": self.project}))
        self.write(self.frag, FRAGMENT + "\nstep extra\n  who:     builder\n  say:     does the work\n  ensure   `x` exits 0\n  else     stop\n")
        out = pb("show", "app-move")[1]
        self.assertIn("not agreed: include:work-plans/preflight-access.md %s changed" % self.frag, out)
        self.as_("builder")
        self.assertEqual(pb("start", "app-move", "0100-preflight")[0], 1)

    def test_a_missing_fragment(self):
        pb("new", "--case", self.case)
        os.unlink(self.frag)
        rc, _, err = pb("check", "app-move")
        self.assertEqual(rc, 1)
        self.assertIn("include:work-plans/preflight-access.md %s is missing" % self.frag, err)

    def test_depth_is_one(self):
        self.write(os.path.join(self.work, "more.md"), "step more\n  who:     builder\n  say:     does the work\n  ensure   `y` exits 0\n")
        self.write(self.frag, "# include: work-plans/more.md\n" + FRAGMENT)
        pb("new", "--case", self.case)
        rc, _, err = pb("check", "app-move")
        self.assertEqual(rc, 1)
        self.assertIn("itself has an `# include:` — depth is 1", err)
        self.assertNotIn("step more", pb("show", "app-move")[1])

    def plain(self):
        """The same concept with no `# include:` line (and one step less), as its own case."""
        self.write(os.path.join(self.work, "app-move-plain.md"),
                   CONCEPT_INC.replace("# include: work-plans/preflight-access.md\n\n", "")
                   .replace("after:   0150-preflight-access", "after:   0100-preflight"))
        case = os.path.join(self.work, "runs", "20261201-1300_app-plain")
        self.write(os.path.join(case, "values.env"), "# concept: work-plans/app-move-plain.md\nNEW=h2\n")
        self.write(os.path.join(case, "README.md"), README)
        rc, _, err = pb("new", "--case", case)
        self.assertEqual(rc, 0, err)
        return case

    def test_a_plan_without_includes_digests_exactly_as_before(self):
        from aipb import plan_format, plan_source
        self.plain()
        src = ps.source("app-plain")
        self.assertEqual(plan_source.keys(src), ("concept", "values", "readme"))  # no directive — no include keys
        shas = plan_source.files(src)
        want = plan_format.sha("digest v2\nconcept\t%s\t%s\nvalues\t%s\t%s\nreadme\t%s\t%s\n"
                               % (plan_source.repo_path(src["concept"]), shas["concept"], plan_source.repo_path(src["values"]),
                                  shas["values"], plan_source.repo_path(src["readme"]), shas["readme"]))
        self.assertEqual(cli.load("app-plain")[2], want)

    def test_a_fragment_named_after_the_agreement_is_new(self):
        self.plain()
        self.assertIn("agreed app-plain", self.agree_prompt({"session_id": "h", "prompt": "/playbook agree app-plain",
                                                               "cwd": self.project}))
        self.write(os.path.join(self.work, "app-move-plain.md"), CONCEPT_INC)  # the directive appears afterwards
        self.assertIn("include:work-plans/preflight-access.md %s is new since the agreement" % self.frag,
                      pb("show", "app-plain")[1])

    def test_render_resolves_a_fragment_without_git(self):
        import shutil
        home = os.path.join(self.tmp, "checkout")
        shutil.copytree(self.work, os.path.join(home, "work-plans"))  # no .git here, as in a bare CI image
        here = os.getcwd()
        os.chdir(home)
        try:
            rc, out, err = pb("render", "--case", "work-plans/runs/20261201-1200_app-move", "--format", "md")
            self.assertEqual(rc, 0, err)
            self.assertIn("as ops: ssh h1 true", out)
            frag = os.path.join(home, "work-plans", "preflight-access.md")
            self.assertIn("| include:%s | `%s` |" % (frag, frag), out)
        finally:
            os.chdir(here)


if __name__ == "__main__":
    unittest.main()
