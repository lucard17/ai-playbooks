"""docs/examples: an example is a plan the tool itself accepts — its concept reads, its autorun block is bounded, its values fit the bounds
and its plan checks. The plugin's Go test runs the same files end to end (mattermost-plugin/server/clock_example_test.go)."""

import os
import re
import unittest

from aipb import plan_autorun, plan_format, plan_source

ROOT = os.path.dirname(os.path.dirname(os.path.realpath(__file__)))
EXAMPLE = os.path.join(ROOT, "docs", "examples", "backend-rollout")


def read(*parts):
    with open(os.path.join(EXAMPLE, *parts), encoding="utf-8") as f:
        return f.read()


class BackendRollout(unittest.TestCase):
    def test_the_concept_reads_and_its_values_stand_inside_its_bounds(self):
        concept = read("playbook.md")
        block, errors = plan_autorun.parse_block(concept)
        self.assertEqual(errors, [])
        self.assertEqual(block["by"], ["rollout-bot"])
        self.assertEqual(plan_autorun.position_problems(concept), [])
        values, errors = plan_source.parse_values(read("run-2026-12-21", "values.env"))
        self.assertEqual(errors, [])
        for name, value in values.items():
            self.assertEqual(plan_autorun.check_value(name, value, block["values"][name]), "", name)

    def test_the_plan_the_values_make_checks_and_carries_what_the_pilot_needs(self):
        values, _ = plan_source.parse_values(read("run-2026-12-21", "values.env"))
        text, errors = plan_source.expand(read("playbook.md"), values)
        self.assertEqual(errors, [])
        plan, errors = plan_format.parse(text)
        self.assertEqual(errors, [])
        self.assertEqual(plan_format.check(plan, {"rollout-bot", "rollout-curator"}, {"alice", "carol"}, ["exits", "returns", "green"]), [])
        self.assertEqual((plan_format.go_of(plan), plan["lock"], plan["approvers"]), ("approvers", "backend-prod", ["alice", "carol"]))
        steps = {s["num"]: s for s in plan["steps"]}
        self.assertEqual((steps["0100-staging"]["not_before"], steps["0100-staging"]["not_after"]),
                         ("2026-12-21 10:00 Europe/Moscow", "2026-12-21 12:00 Europe/Moscow"))
        self.assertEqual(steps["0200-prod"]["if_not"]["run"], "0900-rollback")  # the rollback step
        self.assertEqual(steps["0200-prod"]["after"], ["0100-staging"])
        self.assertNotIn("night", plan)  # nobody is woken at night: the go card of a night request waits for the morning

    def test_the_run_folder_names_its_concept_and_has_a_readme(self):
        self.assertTrue(read("run-2026-12-21", "values.env").startswith("# concept: ../playbook.md"))
        self.assertIn("Window:", read("run-2026-12-21", "README.md"))

    def test_the_example_names_only_what_is_neutral(self):
        """A public repository: a host is under `.example`, a name is on the list below, nothing else is a name of anybody's."""
        names = {"rollout-bot", "rollout-curator", "alice", "carol", "backend-prod"}
        for part in (("playbook.md",), ("run-2026-12-21", "values.env"), ("run-2026-12-21", "README.md")):
            text = read(*part)
            for host in re.findall(r"\b[a-z0-9-]+(?:\.[a-z0-9-]+)+\b", text):
                ok = host.endswith(".example") or re.fullmatch(r"v\d+\.\d+\.\d+", host) or host in ("playbook.md", "values.env", "run-2026-12-21")
                self.assertTrue(ok, (part, host))
        plan = read("playbook.md")
        used = set(re.findall(r"^\s*(?:who|Curator|by):\s*(\S+)", plan, re.M)) | set(re.findall(r"^Lock:\s*(\S+)", plan, re.M))
        used |= {x.strip() for line in re.findall(r"^Approvers:\s*(.+)$", plan, re.M) for x in line.split(",")}
        self.assertTrue(used <= names, sorted(used - names))


if __name__ == "__main__":
    unittest.main()
