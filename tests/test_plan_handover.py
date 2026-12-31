"""plan spec — the tool hands the work over: the next actor once, the person on their steps, a stop and the end."""

import os
import unittest

from helpers import SID  # noqa: F401

from aipb import config, plan_handover
from aipb import plan_store as ps
from test_plan import EXAMPLE, PlanWorld, pb
from test_plan_blocks_run import loop_text


class Handover(PlanWorld):
    def setUp(self):
        super().setUp()
        self.aimost(0)

    def agree_now(self):
        from aipb import plan as cli
        self.agree_prompt({"session_id": "human", "prompt": "/playbook agree delivery", "cwd": self.project})

    def step(self, who, n, proof="ok"):
        self.as_(who)
        pb("start", "delivery", n)
        return pb("done", "delivery", n, "--proof", proof)

    def notices(self):
        return [(r["what"], r["step"]) for r in ps.journal("delivery") if r.get("ev") == "notified"]

    def test_agreement_announces_the_first_steps(self):
        self.agree_now()
        self.assertIn("inbox put builder playbook delivery, step 1", self.sent())
        self.assertIn("inbox put ai-most playbook delivery, step 2", self.sent())
        self.assertNotIn("step 3", self.sent())
        self.assertEqual(sorted(self.notices()), [("actor", 1), ("actor", 2)])

    def test_parallel_steps_meet_once(self):
        self.agree_now()
        self.step("builder", "1")
        self.assertNotIn("step 3", self.sent())
        self.step("ai-most", "2")
        self.assertEqual(self.sent().count("inbox put devops playbook delivery, step 3"), 1)
        self.as_("ai-most")
        pb("show", "delivery")
        from aipb import plan_handover
        plan_handover.notify(__import__("aipb.config", fromlist=["load"]).load(), "delivery")
        self.assertEqual(self.sent().count("step 3"), 1)

    def announce(self, who):
        from aipb import config, plan_handover
        got = []
        plan_handover.announce(config.load(), lambda what, step, how: got.append((what, how())), "actor", 3, who, "TEXT")
        return got

    def test_several_performers_go_to_the_live_ones(self):
        self.aimost(0, alive=["ai-most", "devops"])
        self.assertEqual(self.announce("builder, ai-most, devops"), [("actor:ai-most", "aimost"), ("actor:devops", "aimost")])
        self.assertIn("inbox put ai-most TEXT", self.sent())
        self.assertIn("inbox put devops TEXT", self.sent())
        self.assertNotIn("inbox put builder", self.sent())

    def test_several_performers_none_alive_the_first_listed(self):
        self.aimost(0, alive=[])
        self.assertEqual(self.announce("builder, ai-most"), [("actor:builder", "aimost")])

    def test_several_performers_without_a_liveness_answer_the_first_listed_and_a_note(self):
        self.aimost(0, alive=None)  # a build of aimost without `inbox alive`
        self.assertEqual(self.announce("ai-most, builder"), [("actor:ai-most", "aimost")])
        from aipb import bridge
        self.assertIn("cannot say whether a session is alive", bridge.note("alive"))
        self.assertIn("cannot say whether a session is alive", self.log())

    def test_the_put_has_no_via_and_names_the_tool_as_the_sender(self):
        self.agree_now()
        line = [l for l in self.sent().splitlines() if l.startswith("inbox put builder")][0]
        self.assertTrue(line.endswith("--from ai-playbooks --kind message"), line)
        self.assertNotIn("--via", line)

    def test_person_step_stop_and_end_go_to_the_person(self):
        self.agree_now()
        self.step("builder", "1")
        self.step("ai-most", "2")
        self.step("worker-7", "3", "200")
        self.assertIn("post --thread abcdefghijklmnopqrstuvwxyz playbook delivery, step 4", self.sent())
        self.assertIn("/playbook agree delivery 4", self.sent())
        from aipb import plan as cli
        self.agree_prompt({"session_id": "human", "prompt": "/playbook agree delivery 4", "cwd": self.project})
        self.assertIn("playbook delivery is done", self.sent())
        self.assertEqual(self.sent().count("is done"), 1)

    def test_a_stop_asks_the_person_once(self):
        self.agree_now()
        self.as_("builder")
        pb("stop", "delivery", "1", "--why", "the repo is archived")
        self.assertEqual(self.sent().count("stopped at step 1"), 1)
        self.as_("ai-most")
        pb("start", "delivery", "2")
        pb("done", "delivery", "2", "--proof", "ok")
        self.assertEqual(self.sent().count("stopped at step 1"), 1)

    def test_no_aimost_the_step_waits_and_the_log_says_why(self):
        os.environ["AIPB_AIMOST"] = "-"
        self.agree_now()
        self.assertEqual(self.sent(), "")
        self.assertEqual(self.notices(), [])  # not recorded: the next pass tries again
        self.assertIn("no aimost", self.log())

    def test_a_failed_put_is_not_recorded_either(self):
        self.aimost(1)
        self.agree_now()
        self.assertEqual(self.notices(), [])
        self.assertIn("`aimost inbox put` did not succeed", self.log())

    def test_bridge_off_keeps_the_plan_off_the_chat(self):
        self.config({"playbook": {"bridge": False}}, user=True)
        self.agree_now()
        self.assertEqual(self.sent(), "")  # no thread, no inbox, no post
        self.assertEqual(self.notices(), [])

    def test_an_edited_plan_announces_nothing(self):
        self.agree_now()
        before = self.sent()
        ps.write("delivery", ps.read("delivery")[0] + "\n")
        from aipb import plan_handover, config
        self.assertEqual(plan_handover.notify(config.load(), "delivery"), [])
        self.assertEqual(self.sent(), before)

    def test_nothing_to_say_to_is_logged_once_and_without_the_text(self):
        for _ in range(3):
            self.assertEqual(plan_handover.to_person(config.load(), "SECRET-TEXT of a notice", {}, "", label="p|stop"), "")
        log = self.log()
        self.assertEqual(log.count("nowhere to say"), 1, log)
        self.assertNotIn("SECRET-TEXT", log)


CURATED = EXAMPLE.replace("Notes are free text.", "Curator: plan-cur\nActors: devops=chat, builder=cli\n\nNotes.").replace(
    "| # | Step | Who | After | Done when | If not |\n|---|------|-----|-------|-----------|--------|",
    "| # | Step | Who | After | Done when | If not | Within | Confirm |\n|---|---|---|---|---|---|---|---|").replace(
    "| fix 2 |\n| 2 |", "| fix 2 | 1h | |\n| 2 |").replace(
    "| fix 2: then ask |", "| fix 2: then ask | | |").replace("| rollback |", "| rollback | 2h | yes |").replace(
    "| stop |\n", "| stop | | |\n")


class LoopHandover(Handover):
    """plan spec — handover notices of a loop: the condition goes to its actor, every pass asks the body actor anew."""

    def setUp(self):
        super().setUp()
        ps.write("carousel", loop_text(max_n=3))

    def agree_loop(self):
        from aipb import plan as cli
        self.agree_prompt({"session_id": "human", "prompt": "/playbook agree carousel", "cwd": self.project})

    def act(self, step, proof="ok"):
        self.as_("builder")
        pb("start", "carousel", step)
        return pb("done", "carousel", step, "--proof", proof)

    def test_loop_condition_and_every_pass_reach_their_actor(self):
        self.agree_loop()
        self.assertIn("playbook carousel, loop condition 0100-more is yours", self.sent())
        self.assertIn("yes — another pass, no — leave the loop", self.sent())
        self.as_("builder")
        pb("decide", "carousel", "0100-more", "yes", "--proof", "jobs=3")
        self.assertIn("step `0200-move` «Move a batch» is yours", self.sent())
        self.act("0200-move", "m1")
        self.assertIn("loop condition 0100-more is yours", self.sent())
        self.as_("builder")
        pb("decide", "carousel", "0100-more", "yes", "--proof", "jobs=2")
        sent = self.sent()
        self.assertIn("step `0200-move` «Move a batch» is yours", sent)
        self.assertIn("(iteration 2)", sent)
        from aipb import config, plan_handover
        before = sent.count("step `0200-move`")
        plan_handover.notify(config.load(), "carousel")
        self.assertEqual(self.sent().count("step `0200-move`"), before)  # no second notice of the same pass
        self.act("0200-move", "m2")
        self.as_("builder")
        pb("decide", "carousel", "0100-more", "no", "--proof", "jobs=0")
        self.assertIn("step `0300-done` «Finish» is yours", self.sent())
        self.assertNotIn("iteration 2", self.sent().split("step `0300-done`")[-1])


class Curated(Handover):
    def setUp(self):
        super().setUp()
        self.config({"playbook": {"actors": ["builder", "ai-most", "devops", "plan-cur"]}}, user=True)
        ps.write("delivery", CURATED)

    def test_curated_plan_parses_and_checks(self):
        from aipb import plan as cli, config
        self.assertEqual(cli.problems(config.load(), "delivery"), [])
        _, p, _ = ps.read("delivery")
        self.assertEqual((p["curator"], p["modes"]["devops"], p["steps"][2]["confirm"], p["steps"][0]["within"]),
                         ("plan-cur", "chat", "yes", "1h"))

    def test_thread_and_followers_at_the_agreement(self):
        self.agree_now()
        sent = self.sent()
        self.assertIn("post --new-thread playbook delivery", sent)
        for who in ("builder", "ai-most", "devops", "plan-cur"):
            self.assertIn("inbox follow %s abcdefghijklmnopqrstuvwxyz" % who, sent)
        self.assertNotIn("inbox follow alice", sent)

    def test_the_thread_head_is_in_the_form_aimost_post_accepts(self):
        import types
        from unittest import mock
        import ai_most_post_rules as rules
        from aipb import plan_handover
        posted = []

        def fake_post(cfg, text, thread="", new_thread=False, timeout=30, plain=False, channel="", why=""):
            posted.append(text)
            return types.SimpleNamespace(returncode=0, stdout="abcdefghijklmnopqrstuvwxyz", stderr="")
        long = "word " * 120  # a step and a goal of 600 characters: one line, over the limit, if sent as written
        text = ps.read("delivery")[0].replace("| 1 |", "| 1 |", 1)
        for old in [l for l in text.splitlines() if l.startswith("| 1 |")]:
            cells = old.split("|")
            cells[2] = " " + "word " * 30 + " "  # a Step cell is a line of the card: at most a line of it
            text = text.replace(old, "|".join(cells))
        text = text.replace("Goal:", "Goal: " + long + " ", 1)
        with open(ps.path("delivery") + "/plan.md", "w") as f:
            f.write(text)
        with mock.patch.object(plan_handover.bridge, "post", fake_post):
            self.agree_now()
        self.assertEqual(len(posted), 1)
        self.assertIsNone(rules.problem(posted[0]), posted[0][:400])
        self.assertIn("\n- `1` · ", posted[0])  # a step is a list item of its own: the id in code, then who

    def test_a_step_line_names_the_id_once_in_code_and_then_who(self):
        from aipb import plan_handover as h
        self.assertEqual(h.step_line({"num": "analyze", "who": "devops-worker", "what": "analyze: read-only look at the host"}),
                         "- `analyze` · devops-worker — read-only look at the host")
        self.assertEqual(h.step_line({"num": "merge", "who": "devops", "what": "merge: confirm — the MR"}),
                         "- `merge` · devops — confirm — the MR")
        self.assertEqual(h.step_line({"num": "3", "who": "alice", "what": "3. Check the page"}), "- `3` · alice — Check the page")
        self.assertEqual(h.step_line({"num": "3", "who": "alice", "what": "3-5 hosts first"}), "- `3` · alice — 3-5 hosts first")
        self.assertEqual(h.step_line({"num": "2", "who": "alice", "what": "2.5 GB more disk"}), "- `2` · alice — 2.5 GB more disk")
        self.assertEqual(h.step_line({"num": "build", "who": "ci", "what": "builds the image"}), "- `build` · ci — builds the image")  # not a repeat: kept

    def test_a_thread_that_cannot_be_created_is_said_aloud(self):
        import io
        import types
        from contextlib import redirect_stderr
        from unittest import mock
        from aipb import config, plan_handover
        refused = types.SimpleNamespace(returncode=2, stdout="aimost post: session ai-playbooks is not admitted by any connection", stderr="")
        err = io.StringIO()
        self.agree()
        with mock.patch.object(plan_handover.bridge, "post", lambda *a, **k: refused), redirect_stderr(err):
            self.assertEqual(plan_handover.ensure_thread(config.load(), "delivery"), "")
        self.assertIn("NOT created", err.getvalue())
        self.assertIn("not admitted", err.getvalue())

    def test_mode_of_the_actor_is_set_at_start(self):
        self.agree_now()
        self.step("builder", "1")
        self.assertIn("inbox mode builder cli", self.sent())

    def test_the_curator_line_and_the_thread_head_name_the_bot_of_an_actor(self):
        from unittest import mock
        from aipb import bridge, plan_handover
        with mock.patch.object(bridge, "bot_logins", lambda cfg: {"builder": "alice-builder"}), mock.patch.object(bridge, "login_exists", lambda cfg, l: l.startswith("alice-")):
            self.agree_now()
            self.step("builder", "1", "ci/7")
            self.step("ai-most", "2", "pr/3")  # not in the registry: the curator's line names it as written, with no note
            self.assertEqual(plan_handover.step_line({"num": "a", "who": "builder", "what": "x"}, {}), "- `a` · @alice-builder — x")
            self.assertEqual(plan_handover.step_line({"num": "a", "who": "tool", "what": "x"}, {}), "- `a` · tool (no bot) — x")
        self.assertIn("inbox put plan-cur [curator] playbook delivery: step 1 «Mattermost plugin for builder: code and regression» done by @alice-builder: ci/7", self.sent())
        self.assertIn("playbook delivery: step 2 «/plan command in the bridge» done by ai-most: pr/3", self.sent())

    def test_curator_gets_the_marks_and_the_stop(self):
        self.agree_now()
        self.step("builder", "1", "ci/7")
        self.assertIn("inbox put plan-cur [curator] playbook delivery: step 1 «Mattermost plugin for builder: code and regression» done by builder: ci/7", self.sent())
        self.as_("ai-most")
        pb("stop", "delivery", "2", "--why", "bridge repo locked")
        self.assertIn("inbox put plan-cur [curator] playbook delivery stopped at step 2", self.sent())
        self.assertNotIn("post --thread abcdefghijklmnopqrstuvwxyz playbook delivery stopped", self.sent())

    def test_confirm_step_needs_the_go(self):
        self.agree_now()
        self.step("builder", "1")
        self.step("ai-most", "2")
        os.environ["AIPB_AIMOST"] = "-"
        self.as_("worker-7")
        rc, _, err = pb("start", "delivery", "3")
        self.assertEqual(rc, 1)
        self.assertIn("needs the person's go", err)
        from aipb import plan as cli
        out = self.agree_prompt({"session_id": "human", "prompt": "/playbook agree delivery 3", "cwd": self.project})
        self.assertIn("go for step 3", out)
        # live 2026-11-28: after the go nobody woke the actor
        # nobody to tell (no bridge, the actor is not live): not recorded as notified, so a later round tries again
        self.assertEqual([r["what"] for r in ps.journal("delivery") if r.get("ev") == "notified"].count("go"), 0)
        self.assertIn(" go: not delivered", self.read(os.path.join(self.tmp, "state", "playbook.log")))
        self.assertEqual(pb("start", "delivery", "3")[0], 0)
        pb("fail", "delivery", "3", "--why", "500")
        pb("fail", "delivery", "3", "--why", "undone", "--rolled-back")

    def test_go_is_for_one_run(self):
        from aipb import plan as cli
        self.agree_now()
        os.environ["AIPB_AIMOST"] = "-"
        _, p, _ = ps.read("delivery")
        sha = __import__("aipb.plan_format", fromlist=["sha"]).sha(ps.read("delivery")[0])
        ps.append("delivery", {"ev": "go", "step": 3, "sha": sha})
        self.assertTrue(cli.go_given("delivery", 3, sha))
        ps.append("delivery", {"ev": "start", "step": 3, "sha": sha})
        self.assertFalse(cli.go_given("delivery", 3, sha))

    def test_confirm_step_asks_through_the_bridge(self):
        self.agree_now()
        self.step("builder", "1")
        self.step("ai-most", "2")
        self.as_("worker-7")
        rc, _, err = pb("start", "delivery", "3")
        self.assertEqual(rc, 0, err)
        self.assertIn("confirm --spec -", self.sent())
        self.assertIn('"do": "step 3: roll out to the personal server of playbook delivery', self.sent())

    def test_the_go_question_carries_the_timeout_of_thirty_minutes(self):
        self.agree_now()
        self.step("builder", "1")
        self.step("ai-most", "2")
        self.as_("worker-7")
        self.assertEqual(pb("start", "delivery", "3")[0], 0)
        self.assertIn("confirm --spec - --timeout 1800", self.sent())

    def test_the_go_wakes_the_actor(self):
        from aipb import plan as cli
        self.agree_now()
        self.step("builder", "1")
        self.step("ai-most", "2")
        self.agree_prompt({"session_id": "human", "prompt": "/playbook agree delivery 3", "cwd": self.project})
        self.assertEqual(self.sent().count("the person gave the go — aipb playbook start delivery 3"), 1)

    def test_a_declined_go_stops_the_start(self):
        self.agree_now()
        self.step("builder", "1")
        self.step("ai-most", "2")
        self.aimost(1)
        self.as_("worker-7")
        rc, _, err = pb("start", "delivery", "3")
        self.assertEqual(rc, 1)
        self.assertIn("needs the person's go", err)
        self.assertEqual([r for r in ps.journal("delivery") if r.get("ev") == "go"], [])

    def test_watch_tells_the_curator_once(self):
        from aipb import plan as cli, config
        os.environ["AIPB_NOW"] = "1000000"
        self.agree_now()
        self.as_("builder")
        pb("start", "delivery", "1")
        from aipb import plan_handover
        overdue = lambda: [g for g in plan_handover.watch(config.load()) if g[1] == "overdue"]
        self.assertEqual(overdue(), [])
        os.environ["AIPB_NOW"] = str(1000000 + 3601)
        got = overdue()
        self.assertEqual([(g[0], g[1], g[2]) for g in got], [("delivery", "overdue", 1)])
        self.assertIn("[curator] playbook delivery: step 1", self.sent())
        self.assertEqual(plan_handover.watch(config.load()), [])  # nothing redelivered either

    def test_watch_hands_over_what_an_earlier_round_could_not(self):
        from aipb import config, plan_handover
        real = os.environ["AIPB_AIMOST"]
        os.environ["AIPB_AIMOST"] = "-"
        self.agree_now()
        self.assertEqual(self.notices(), [])  # nowhere to say it: not recorded
        os.environ["AIPB_AIMOST"] = real  # the bridge is back; no mark will ever come from the undelivered actor
        plan_handover.watch(config.load())
        self.assertIn("inbox put builder playbook delivery, step 1", self.sent())
        self.assertEqual(sorted(w for w in self.notices() if w[0] == "actor"), [("actor", 1), ("actor", 2)])
        before = self.sent()
        plan_handover.watch(config.load())
        self.assertEqual(self.sent(), before, "once delivered, not again")

    def test_watch_does_not_record_an_overdue_notice_nobody_got(self):
        from aipb import config, plan_handover
        os.environ["AIPB_NOW"] = "1000000"
        self.agree_now()
        self.as_("builder")
        pb("start", "delivery", "1")
        real = os.environ["AIPB_AIMOST"]
        os.environ["AIPB_AIMOST"] = "-"
        os.environ["AIPB_NOW"] = str(1000000 + 3601)
        self.assertEqual(plan_handover.watch(config.load()), [])
        self.assertNotIn("overdue", [w for w, _ in self.notices()])
        os.environ["AIPB_AIMOST"] = real
        got = plan_handover.watch(config.load())
        self.assertEqual([(g[1], g[2]) for g in got if g[1] == "overdue"], [("overdue", 1)])
        self.assertIn(("mark", "start:1:1000000.0"), [(g[1], g[2]) for g in got])  # redelivered ones are reported too

    def test_the_overdue_and_the_stop_notice_name_the_bot_of_the_actor(self):
        from unittest import mock
        from aipb import bridge, config, plan_handover
        os.environ["AIPB_NOW"] = "1000000"
        with mock.patch.object(bridge, "bot_logins", lambda cfg: {"builder": "alice-builder"}), mock.patch.object(bridge, "login_exists", lambda cfg, l: l.startswith("alice-")):
            self.agree_now()
            self.as_("builder")
            pb("start", "delivery", "1")
            os.environ["AIPB_NOW"] = str(1000000 + 3601)
            plan_handover.watch(config.load())
            self.assertRegex(self.sent(), r"step 1 «[^»]*» \(@alice-builder\) runs longer")
            pb("stop", "delivery", "1", "--why", "locked")
            plan_handover.notify(config.load(), "delivery")
            self.assertIn("@alice-builder", [l for l in self.sent().splitlines() if "stopped at step 1" in l][0])

    def test_an_undelivered_notice_is_logged_once_not_at_every_pass(self):
        from aipb import config, plan_handover
        os.environ["AIPB_AIMOST"] = "-"
        self.agree_now()
        for _ in range(3):
            plan_handover.watch(config.load())
        log = self.read(os.path.join(self.tmp, "state", "playbook.log"))
        self.assertEqual(log.count("delivery step 1 actor: not delivered"), 1)

    def test_watch_default_limit(self):
        from aipb import config, plan_handover
        os.environ["AIPB_NOW"] = "1000000"
        self.agree_now()
        self.as_("ai-most")
        pb("start", "delivery", "2")
        overdue = lambda: [g for g in plan_handover.watch(config.load()) if g[1] == "overdue"]
        os.environ["AIPB_NOW"] = str(1000000 + 3 * 3600)
        self.assertEqual(overdue(), [])
        os.environ["AIPB_NOW"] = str(1000000 + 4 * 3600 + 1)
        self.assertEqual(len(overdue()), 1)


if __name__ == "__main__":
    unittest.main()


class VariantReady(PlanWorld):
    def setUp(self):
        super().setUp()
        self.aimost(0)

    def test_the_ready_notice_of_a_variant_step_names_it_and_hints_variant(self):
        text = """# Playbook: flex ready
Goal: the app installs
Mode: flexible

## Proposal
**Why.** a
**What changes.** b
**What does not change.** c
**Risks.** d
**Rollback.** e

```playbook
step 0100-install
  who:     builder
  say:     Install the application
  variant fresh
    do      install the application
    ensure  `check` exits 0
  variant repair
    do      repair the application
    ensure  `check` exits 0
  else    stop
```
"""
        ps.write("flex", text)
        txt = ps.read("flex")[0]
        ps.append("flex", {"ev": "approve", "by": "alice", "via": "terminal", "sha": ps.digest("flex", txt)})
        plan_handover.notify(config.load(), "flex")
        sent = self.sent()
        self.assertIn("the step has variants: fresh, repair", sent)
        self.assertIn("--variant <name>", sent)
        self.assertIn("--why", sent)
