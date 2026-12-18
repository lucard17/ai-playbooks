"""playbook-plugin-run, slice 3 (the clocks), the part the local tool keeps: the header `Night:`, the rule of a window that both sides
judge (tests/vectors/window.json "states"; the Go side runs the same cases in plan_window_test.go), the refusal of a local `start`
outside the window of its step, and the local `watch` that does nothing clock-like for a run of the plugin."""

import json
import os
import unittest
from datetime import datetime

from aipb import config, plan_format, plan_handover
from aipb import plan_store as ps
from test_plan import pb
from test_plan_runs_authority import NAME, World
from test_plan_trigger_format import plan_text, problems

VECTORS = os.path.join(os.path.dirname(__file__), "vectors", "window.json")


def epoch(iso):
    return datetime.fromisoformat(iso.replace("Z", "+00:00")).timestamp()


class NightHeader(unittest.TestCase):
    def test_night_go_is_read_and_a_plan_without_it_has_no_night(self):
        plan, errors = plan_format.parse(plan_text("Night: go\n"))
        self.assertEqual((errors, plan["night"]), ([], "go"))
        self.assertNotIn("night", plan_format.parse(plan_text())[0])
        self.assertEqual(problems(plan_text("Night: go\n")), [])

    def test_the_first_line_stands_and_any_other_value_is_refused_and_named(self):
        self.assertEqual(plan_format.parse(plan_text("Night: go\nNight: never\n"))[0]["night"], "go")
        out = problems(plan_text("Night: sometimes\n"))
        self.assertEqual(len(out), 1)
        self.assertIn("Night:", out[0])
        self.assertIn("use go", out[0])

    def test_a_value_may_not_change_it(self):
        from aipb import plan_autorun
        a, _ = plan_format.parse(plan_text("Night: go\n"))
        b, _ = plan_format.parse(plan_text())
        self.assertNotEqual(plan_autorun.skeleton(a), plan_autorun.skeleton(b))


class WindowStates(unittest.TestCase):
    def test_the_vectors_both_sides_run(self):
        with open(VECTORS, encoding="utf-8") as f:
            states = json.load(f)["states"]
        self.assertGreaterEqual(len(states), 20)
        self.assertEqual({x["state"] for x in states}, {"open", "before", "after"})
        for x in states:
            ref = epoch(x["ref"]) if x.get("ref") else None
            self.assertEqual(plan_format.window_state(x["not_before"], x["not_after"], epoch(x["now"]), ref), x["state"], x)


WINDOW = "  not-before: 03:00 UTC\n  not-after: 05:00 UTC\n"


class LocalStart(World):
    """A local `start` outside the window of its step is refused, with the same rule the plugin applies (Decision 24)."""

    def setUp(self):
        super().setUp()
        self.text = plan_text(keys=WINDOW).replace("Curator: ops\n", "").replace("who:     builder", "who:     builder")
        ps.write(NAME, self.text)
        self.server.digest = ps.digest(NAME, ps.read(NAME)[0])  # the server's agreement is of the text now in the file
        self.as_("builder")

    def at(self, iso):
        os.environ["AIPB_NOW"] = str(epoch(iso))

    def test_before_the_window_the_step_is_not_started_and_says_when(self):
        self.at("2026-12-20T02:00:00Z")
        rc, _, err = pb("start", NAME, "0100-roll")
        self.assertEqual(rc, 1)
        self.assertIn("not-before 03:00 UTC", err)
        self.assertEqual(self.local("start"), [])

    def test_after_the_window_the_step_is_not_started_and_says_so(self):
        self.at("2026-12-20T08:10:00Z")
        rc, _, err = pb("start", NAME, "0100-roll")
        self.assertEqual(rc, 1)
        self.assertIn("not-after 05:00 UTC", err)
        self.assertEqual(self.local("start"), [])

    def test_inside_the_window_it_starts(self):
        self.at("2026-12-20T04:00:00Z")
        rc, _, err = pb("start", NAME, "0100-roll")
        self.assertEqual(rc, 0, err)
        self.assertEqual(len(self.local("start")), 1)

    def test_a_time_with_no_date_is_on_the_day_the_run_began(self):
        """The run was begun on the 20th: its window of 03:00 to 05:00 UTC is the 20th's, so at 04:00 on the 21st the step is past it, here and in the
        plugin (tests/vectors/window.json states, the case with a reference day)."""
        self.at("2026-12-20T08:10:00Z")
        ps.append(NAME, {"ev": "approve", "by": "alice", "via": "terminal", "sha": self.server.digest})
        self.at("2026-12-21T04:00:00Z")
        rc, _, err = pb("start", NAME, "0100-roll")
        self.assertEqual(rc, 1)
        self.assertIn("after its window", err)
        self.assertEqual(self.local("start"), [])

    def test_a_step_with_no_window_is_not_judged(self):
        ps.write(NAME, plan_text())
        self.server.digest = ps.digest(NAME, ps.read(NAME)[0])
        self.at("2026-12-20T08:10:00Z")
        self.assertEqual(pb("start", NAME, "0100-roll")[0], 0)


class WatchStepsAside(World):
    """The plugin owns the clocks of its runs: `aipb playbook watch` tells nobody that a step of a plugin run is overdue."""

    def setUp(self):
        super().setUp()
        self.aimost(0)
        os.environ["AIPB_NOW"] = "1000000"

    def overdue(self):
        return [g for g in plan_handover.watch(config.load()) if g[1] == "overdue"]

    def test_a_mirror_run_is_still_told_overdue_by_the_local_watch(self):
        self.as_("builder")
        pb("start", NAME, "1")
        ps.append(NAME, {"ev": "thread", "root": "t1"})  # a person is told in the plan's thread, never in a direct message
        os.environ["AIPB_NOW"] = str(1000000 + 4 * 3600 + 1)
        self.assertEqual([g[:3] for g in self.overdue()], [(NAME, "overdue", 1)])
        self.assertTrue(any(x.startswith("post --thread t1 ") for x in self.sent().splitlines()))

    def test_a_person_with_no_thread_and_no_session_is_told_nowhere_not_in_a_direct_message(self):
        self.as_("builder")
        pb("start", NAME, "1")
        os.environ["AIPB_NOW"] = str(1000000 + 4 * 3600 + 1)
        self.assertEqual(self.overdue(), [])  # not delivered: the next pass tries again
        self.assertNotIn("dm", self.sent())
        self.assertEqual([r for r in ps.journal(NAME) if r.get("ev") == "notified" and r.get("what") == "overdue"], [])

    def test_a_plugin_run_is_not(self):
        self.plugin_run()
        ps.append(NAME, {"ev": "thread", "root": "t1"})  # a thread exists: were the local watch to tell, it would be delivered there
        with open(ps.path(NAME, "journal.jsonl"), "a") as f:  # the journal, a cache of the run, shows the step running
            f.write(json.dumps({"ev": "start", "step": 1, "by": "builder", "sha": self.server.digest, "ts": 1000000}) + "\n")
        os.environ["AIPB_NOW"] = str(1000000 + 4 * 3600 + 1)
        sent = self.sent()
        self.assertEqual(self.overdue(), [])
        self.assertEqual(self.sent(), sent)  # nothing was sent to anybody
        self.assertEqual([r for r in ps.journal(NAME) if r.get("ev") == "notified"], [])

    def test_nor_does_it_remind_or_hand_over_for_a_plugin_run(self):
        self.plugin_run()
        os.environ["AIPB_NOW"] = str(1000000 + 3 * 86400)
        got = plan_handover.watch(config.load())
        self.assertEqual([g for g in got if g[1] in ("actor", "person", "overdue", "mark", "remind")], [])


if __name__ == "__main__":
    unittest.main()
