"""ci spec (openspec change ci-mutation-on-diff): a pull request runs the mutation lists its diff touches;
the full run is nightly. Red on the repository before the change: no selector, the step loops over every list."""

from __future__ import annotations

import fnmatch
import glob
import importlib.util
import json
import os
import re
import unittest

repo = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
spec = importlib.util.spec_from_file_location("mutation_select", os.path.join(repo, "tools", "mutation_select.py"))
ms = importlib.util.module_from_spec(spec)
spec.loader.exec_module(ms)


def lists():
    out = {}
    for p in sorted(glob.glob(os.path.join(repo, "tools", "mutations-*.json"))):
        with open(p, encoding="utf-8") as f:
            out[os.path.basename(p)] = json.load(f)
    return out


def patterns():
    with open(os.path.join(repo, "tools", "mutation-tests.json"), encoding="utf-8") as f:
        return json.load(f)


def sel(changed):
    got, _ = ms.select(changed, lists(), patterns())
    return [os.path.basename(p) for p, _ in got]


class Selector(unittest.TestCase):
    def test_one_module_selects_its_list(self):
        # WHEN a diff names only src/aipb/plan_source.py  THEN the list naming it, with its pattern
        got = dict((os.path.basename(p), pat) for p, pat in ms.select(["src/aipb/plan_source.py"], lists(), patterns())[0])
        self.assertEqual(got, {"mutations-playbook-autorun.json": "test_plan_autorun.py",
                               "mutations-playbook-relocate.json": "test_plan_relocate.py",
                               "mutations-playbook-shared.json": "test_plan_share.py,test_plan_shared_agree.py,test_digest_v2.py,test_plan_modes.py",
                               "mutations-playbook-source.json": "test_plan_blocks_run.py,test_vectors.py,test_digest_v2.py,test_plan_modes.py",
                               "mutations-playbook-terms.json": "test_terms.py,test_plan_concept_names.py,test_plan_request.py,test_plan_title.py,test_vectors.py",
                               "mutations-playbook-values.json": "test_plan_values.py,test_plan_shared_agree.py,test_plan_modes.py",
                               "mutations-playbook-when.json": "test_plan_when.py"})

    def test_shared_module_selects_every_list_naming_it(self):
        # plan.py is held by eighteen lists; no other may run
        self.assertEqual(sorted(sel(["src/aipb/plan.py"])),
                         ["mutations-playbook-approvers.json", "mutations-playbook-autorun.json", "mutations-playbook-bridge.json", "mutations-playbook-cli.json", "mutations-playbook-lifecycle.json", "mutations-playbook-links.json",
                          "mutations-playbook-mdcard.json", "mutations-playbook-model.json", "mutations-playbook-person-press.json", "mutations-playbook-plugin-default.json", "mutations-playbook-plugin-run.json", "mutations-playbook-run-marks.json", "mutations-playbook-run-request.json", "mutations-playbook-runs.json",
                          "mutations-playbook-shared.json", "mutations-playbook-terms.json", "mutations-playbook-values.json", "mutations-playbook-when.json"])

    def test_a_test_file_selects_the_lists_whose_pattern_it_matches(self):
        self.assertEqual(sel(["tests/test_plan_blocks.py"]), ["mutations-playbook-model.json"])
        # a pattern may be a comma list: a file named second or later in it selects the list too
        self.assertEqual(sel(["tests/test_plan_store.py"]), ["mutations-playbook-bridge.json"])

    def test_the_autorun_list_is_selected_by_its_module_and_its_tests(self):
        self.assertEqual(sel(["src/aipb/plan_autorun.py"]), ["mutations-playbook-autorun.json", "mutations-playbook-lifecycle.json", "mutations-playbook-plugin-run.json", "mutations-playbook-terms.json", "mutations-playbook-values.json", "mutations-playbook-when.json"])
        self.assertIn("mutations-playbook-autorun.json", sel(["tests/test_plan_autorun.py"]))

    def test_the_list_file_itself_selects_its_list(self):
        self.assertEqual(sel(["tools/mutations-playbook-handover.json"]), ["mutations-playbook-handover.json"])

    def test_a_tool_change_smokes_the_smallest_list_only(self):
        # the tool itself is what broke — every list is affected, running all is the wall again
        ls = lists()
        smallest = min(sorted(ls), key=lambda n: len(ls[n]))  # the same choice as mutation_select.smoke
        for f in ("tools/mutate.py", "tools/mutation_select.py", "tools/mutation-tests.json",
                  "tests/helpers.py", ".github/workflows/test.yml"):
            got = sel([f, "src/aipb/plan_source.py"])
            self.assertEqual(got, [smallest], f)

    def test_an_unlisted_source_is_reported_not_failed(self):
        got, warns = ms.select(["src/aipb/brand_new.py"], lists(), patterns())
        self.assertEqual(got, [])
        self.assertIn("::warning::src/aipb/brand_new.py", "\n".join(warns))

    def test_a_change_touching_no_list_selects_nothing(self):
        got, warns = ms.select(["README.md", "docs/decisions.md"], lists(), patterns())
        self.assertEqual((got, warns), ([], []))

    def test_a_list_without_a_pattern_falls_back_loudly(self):
        ls, pats = lists(), dict(patterns())
        pats.pop("mutations-playbook-source.json")
        got, warns = ms.select(["src/aipb/plan_source.py"], ls, pats)
        self.assertIn(("tools/mutations-playbook-source.json", "test*.py"), got)
        self.assertIn("::warning::", "\n".join(warns))

    def test_every_list_has_its_pattern(self):
        missing = sorted(set(lists()) - set(patterns()))
        self.assertEqual(missing, [], "lists without a test pattern: %s" % missing)

    def test_a_pattern_matches_its_own_feature_tests(self):
        tests = [os.path.basename(p) for p in glob.glob(os.path.join(repo, "tests", "test_*.py"))]
        for name, pats in patterns().items():
            for pat in pats.split(","):   # a value may be a comma list — each part must hit a test file
                self.assertTrue(any(fnmatch.fnmatch(t, pat) for t in tests), "%s pattern %s matches no test" % (name, pat))


class Workflows(unittest.TestCase):
    """The shape of the two workflows — a mutation step that runs the wall again is the defect, so pin it."""

    @classmethod
    def setUpClass(cls):
        cls.test_yml = os.path.join(repo, ".github", "workflows", "test.yml")
        cls.nightly = os.path.join(repo, ".github", "workflows", "mutation-nightly.yml")

    def read(self, path):
        if not os.path.exists(path):  # the mutation copy carries no .github — the shape is checked on the checkout
            self.skipTest("%s is not in this copy" % path)
        with open(path, encoding="utf-8") as f:
            return f.read()

    def test_the_pull_request_step_selects_and_is_time_limited(self):
        t = self.read(self.test_yml)
        self.assertIn("fetch-depth: 0", t)                       # the diff needs history
        self.assertIn("mutation_select.py", t)                   # the step asks the selector
        self.assertNotIn("for m in tools/mutations-*.json", t)   # not the wall loop again
        self.assertLessEqual(int(re.search(r"timeout-minutes:\s*(\d+)", t).group(1)), 60)
        self.assertIn("refs/heads/main", t)                      # a push to a branch with a PR does not repeat it

    def test_the_nightly_runs_every_list_one_job_each(self):
        t = self.read(self.nightly)
        self.assertIn("schedule:", t)
        self.assertRegex(t, r"cron:\s*\"?\d*[1-9]\d* \d+ \* \* \*")     # off the hour
        self.assertIn("workflow_dispatch", t)
        self.assertIn("fail-fast: false", t)
        self.assertLessEqual(int(re.search(r"timeout-minutes:\s*(\d+)", t).group(1)), 360)
        for p in glob.glob(os.path.join(repo, "tools", "mutations-*.json")):
            name = os.path.basename(p)
            self.assertIn(name, t, "%s is in no nightly job" % name)
            self.assertRegex(t, r"%s.*?%s" % (re.escape(name), re.escape(patterns()[name]).replace("\\*", ".*")))

    def test_the_go_list_is_split_and_the_web_list_has_a_job_of_its_own(self):
        t = self.read(self.nightly)
        parts = [(int(a), int(b)) for a, b in re.findall(r'"(\d+)/(\d+)"', re.search(r"part: \[[^\]]*\]", t).group(0))]
        n = len(parts)
        self.assertGreaterEqual(n, 2)
        self.assertEqual(parts, [(i, n) for i in range(1, n + 1)], "every part of the split is named once")
        self.assertIn('mutate_go.py tools/go-mutations-plugin.json --part "' + "$" + '{{ matrix.part }}"', t)
        go, web = t.split("  plugin-web:")
        self.assertNotIn("mutate_js.py", go.split("  plugin-go:")[1])
        self.assertIn("mutate_js.py tools/js-mutations-plugin.json", web)


class Parts(unittest.TestCase):
    def test_the_parts_of_a_list_are_the_list_each_item_once(self):
        items = list(range(10))
        for n in (1, 2, 3, 4, 10, 12):
            got = [x for i in range(1, n + 1) for x in ms.take_part(items, "%d/%d" % (i, n))]
            self.assertEqual(sorted(got), items, n)
        self.assertEqual(ms.take_part(items, "2/3"), [1, 4, 7])
        self.assertEqual(ms.take_part(items, ""), items)

    def test_a_malformed_part_is_refused(self):
        for bad in ("0/3", "4/3", "1/0", "a/b", "1", "1/3/4", "-1/3"):
            with self.assertRaises(ValueError, msg=bad):
                ms.take_part([1, 2, 3], bad)


if __name__ == "__main__":
    unittest.main()
