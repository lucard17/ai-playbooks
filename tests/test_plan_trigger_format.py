"""playbook spec (change playbook-plugin-run, slice 2) — the headers `Go:` and `Lock:` and the step keys `not-before:` and
`not-after:`: parse and check. The Go parser reads the same texts (tests/vectors/plan-parse.json, plan_parse_test.go)."""

import unittest

from aipb import plan_blocks, plan_format

HEAD = """# Playbook: roll the release
Goal: the release runs on both hosts
Curator: ops
%s
## Proposal
**Why.** w
**What changes.** c
**What does not change.** n
**Risks.** r
**Rollback.** b

```playbook
step 0100-roll
  who:     builder
  say:     Roll the release
%s  ensure   `check` exits 0
  else     stop
```
"""


def plan_text(headers="", keys=""):
    return HEAD % (headers, keys)


def problems(text):
    plan, errors = plan_format.parse(text)
    assert plan is not None, errors
    return plan_format.check(plan, ["builder", "ops"], [], [])


class Headers(unittest.TestCase):
    def test_a_plan_without_the_headers_has_no_go_and_no_lock_in_its_plan(self):
        plan, errors = plan_format.parse(plan_text())
        self.assertEqual(errors, [])
        self.assertNotIn("go", plan)
        self.assertNotIn("lock", plan)
        self.assertEqual(plan_format.go_of(plan), "approvers")

    def test_go_and_lock_are_read_from_the_header(self):
        plan, _ = plan_format.parse(plan_text("Go: none\nLock: prod-tier\n"))
        self.assertEqual((plan["go"], plan["lock"]), ("none", "prod-tier"))
        self.assertEqual(plan_format.go_of(plan), "none")
        self.assertEqual(problems(plan_text("Go: none\nLock: prod-tier\n")), [])
        self.assertEqual(problems(plan_text("Go: approvers\n")), [])

    def test_the_first_line_of_a_header_stands(self):
        plan, _ = plan_format.parse(plan_text("Go: none\nGo: approvers\nLock: a\nLock: b\n"))
        self.assertEqual((plan["go"], plan["lock"]), ("none", "a"))

    def test_an_unknown_go_is_refused_and_named(self):
        out = problems(plan_text("Go: sometimes\n"))
        self.assertEqual(len(out), 1)
        self.assertIn("Go: 'sometimes'", out[0])

    def test_a_lock_name_outside_the_safe_alphabet_is_refused(self):
        for bad in ("Prod", "a b", "a/b", "-x", "x" * 65, "a;b"):
            out = problems(plan_text("Lock: %s\n" % bad))
            self.assertEqual(len(out), 1, bad)
            self.assertIn("Lock:", out[0])
        self.assertEqual(problems(plan_text("Lock: a0-b\n")), [])

    def test_the_headers_are_agreed_text(self):
        self.assertNotEqual(plan_format.sha(plan_text("Go: none\n")), plan_format.sha(plan_text()))


class Tags(unittest.TestCase):
    def test_tags_are_read_from_the_lowercase_line_and_empty_without_it(self):
        plan, errors = plan_format.parse(plan_text())
        self.assertEqual((errors, plan["tags"]), ([], []))
        plan, errors = plan_format.parse(plan_text("Tags: WEB\n"))
        self.assertEqual((errors, plan["tags"]), ([], []), "Tags: is not the line")
        plan, errors = plan_format.parse(plan_text("tags: incident, web\n"))
        self.assertEqual((errors, plan["tags"]), ([], ["incident", "web"]))
        plan, _ = plan_format.parse(plan_text("tags: a\ntags: b\n"))
        self.assertEqual(plan["tags"], ["a"], "the first line stands")
        self.assertEqual(problems(plan_text("tags: incident, web-7_x\n")), [])

    def test_a_bad_tag_a_repeat_and_too_many_are_refused_by_check(self):
        for line, want in (("tags: WEB\n", "tags: 'WEB' is not a tag name (lowercase letters, digits, _ and -)"),
                           ("tags: incident, -web\n", "tags: '-web' is not a tag name"),
                           ("tags: a,\n", "tags: '' is not a tag name"),
                           ("tags: web, web\n", "tags: web given twice"),
                           ("tags: " + ", ".join("t%d" % i for i in range(17)) + "\n", "tags: at most 16 on one line")):
            out = problems(plan_text(line))
            self.assertTrue(any(want in p for p in out), (line, out))


class Windows(unittest.TestCase):
    def test_not_before_and_not_after_are_step_keys_carried_in_the_step(self):
        text = plan_text(keys="  not-before: 03:00 Europe/Moscow\n  not-after:  2026-12-20 05:00 UTC\n")
        plan, errors = plan_format.parse(text)
        self.assertEqual(errors, [])
        step = plan["steps"][0]
        self.assertEqual((step["not_before"], step["not_after"]), ("03:00 Europe/Moscow", "2026-12-20 05:00 UTC"))
        self.assertEqual(plan_format.check(plan, ["builder", "ops"], [], []), [])

    def test_a_step_without_them_has_no_such_key(self):
        plan, _ = plan_format.parse(plan_text())
        self.assertNotIn("not_before", plan["steps"][0])
        self.assertNotIn("not_after", plan["steps"][0])

    def test_a_window_is_part_of_the_step_fingerprint(self):
        from aipb import plan_store
        a, _ = plan_format.parse(plan_text(keys="  not-before: 03:00\n"))
        b, _ = plan_format.parse(plan_text(keys="  not-before: 04:00\n"))
        self.assertNotEqual(plan_store.step_fp(a["steps"][0]), plan_store.step_fp(b["steps"][0]))

    def test_a_value_may_stand_in_a_window(self):
        plan, errors = plan_format.parse(plan_text(keys="  not-before: ${FROM}\n  not-after: ${TO}\n"))
        self.assertEqual(errors, [])
        self.assertEqual(plan["steps"][0]["not_before"], "${FROM}")
        # check is of the text a case expands: a placeholder that is still there is a value nobody gave
        out = plan_format.check(plan, ["builder", "ops"], [], [])
        self.assertTrue(any("unexpanded ${FROM}" in x for x in out), out)
        self.assertFalse(any("does not read as a time" in x for x in out), out)  # a value that is not given is not a time that cannot be read

    def test_a_time_that_does_not_read_as_a_time_is_refused_and_the_line_named(self):
        for bad in ("tomorrow-ish", "25:00", "03:60", "3:00", "2026-13-01 03:00", "2026-02-30 03:00", "03:00 mars", "03:00 +3"):
            out = problems(plan_text(keys="  not-before: %s\n" % bad))
            self.assertEqual(len(out), 1, bad)
            self.assertIn("line 13", out[0], bad)
            self.assertIn("not-before", out[0], bad)
        out = problems(plan_text(keys="  not-after: soon\n"))
        self.assertIn("not-after", out[0])

    def test_the_times_that_read(self):
        for good in ("03:00", "03:00 UTC", "03:00 Z", "03:00 +03:00", "03:00 -05:30", "03:00 Europe/Moscow",
                     "2026-12-20 03:00", "2026-12-20 03:00 America/Argentina/Buenos_Aires", "23:59"):
            self.assertEqual(problems(plan_text(keys="  not-before: %s\n" % good)), [], good)

    def test_a_window_that_ends_before_it_starts_is_refused_when_both_are_literal(self):
        out = problems(plan_text(keys="  not-before: 05:00 UTC\n  not-after: 03:00 UTC\n"))
        self.assertEqual(len(out), 1)
        self.assertIn("not-after", out[0])
        self.assertEqual(problems(plan_text(keys="  not-before: 03:00 UTC\n  not-after: 05:00 UTC\n")), [])
        self.assertEqual(problems(plan_text(keys="  not-before: 03:00 UTC\n  not-after: 03:00 UTC\n")), [])  # check says earlier

    def test_two_times_that_cannot_be_compared_here_are_not_refused(self):
        self.assertEqual(problems(plan_text(keys="  not-before: 05:00 UTC\n  not-after: 03:00 Europe/Moscow\n")), [])
        self.assertEqual(problems(plan_text(keys="  not-before: 2026-12-20 05:00\n  not-after: 03:00\n")), [])

    def test_the_order_of_two_times_is_a_pure_function(self):
        self.assertTrue(plan_format.window_empty("05:00 UTC", "05:00 UTC"))  # a request refuses a window that is not later
        self.assertTrue(plan_format.window_empty("05:00 UTC", "03:00 UTC"))
        self.assertFalse(plan_format.window_empty("03:00 UTC", "05:00 UTC"))
        self.assertFalse(plan_format.window_empty("05:00 UTC", "03:00 Europe/Moscow"))
        self.assertTrue(plan_format.window_empty("2026-12-20 05:00", "2026-12-19 23:00"))

    def test_a_key_with_a_hyphen_does_not_break_the_others(self):
        errs = plan_blocks.parse_steps(plan_text(keys="  not-sooner: 03:00\n"))[1]
        self.assertEqual(len(errs), 1)
        self.assertIn("unknown field: not-sooner: 03:00", errs[0])


class Headers2(unittest.TestCase):
    """A value never says who presses, how many runs go at once or whether a go is asked (autorun): the concept's check refuses a
    placeholder in those headers, and what a value may not change includes them."""

    def test_a_placeholder_in_go_lock_or_approvers_is_refused_in_a_concept(self):
        from aipb import plan_autorun
        for hdr in ("Go: ${X}", "Lock: ${X}", "Approvers: ${X}"):
            text = plan_text(hdr + "\n").replace("Curator: ops\n", "Curator: ops\nautorun:\n  by: ops\n  values: X any\n  limit: 1 per 1d\n")
            out = plan_autorun.position_problems(text)
            self.assertTrue(any("${X}" in x for x in out), (hdr, out))

    def test_the_skeleton_of_a_run_holds_the_headers(self):
        from aipb import plan_autorun
        a, _ = plan_format.parse(plan_text("Lock: a\nGo: none\n"))
        for other in ("Lock: b\nGo: none\n", "Lock: a\nGo: approvers\n", "Lock: a\nGo: none\nApprovers: bob\n"):
            b, _ = plan_format.parse(plan_text(other))
            self.assertNotEqual(plan_autorun.skeleton(a), plan_autorun.skeleton(b), other)
        self.assertEqual(plan_autorun.skeleton(a), plan_autorun.skeleton(plan_format.parse(plan_text("Lock: a\nGo: none\n"))[0]))


class WindowVectors(unittest.TestCase):
    """tests/vectors/window.json: how a time is read and when two times make an empty window — the Go side runs the same cases
    (mattermost-plugin/server/plan_parse_test.go TestWindowVectors)."""

    def test_vectors(self):
        import json
        import os
        with open(os.path.join(os.path.dirname(__file__), "vectors", "window.json"), encoding="utf-8") as f:
            v = json.load(f)
        self.assertGreaterEqual(len(v["times"]), 20)
        self.assertTrue(any(x["read"] is None for x in v["times"]) and any(x["read"] for x in v["times"]))
        for x in v["times"]:
            got = plan_format.time_of(x["text"])
            self.assertEqual(list(got) if got else None, x["read"], x["text"])
        for x in v["pairs"]:
            self.assertEqual(plan_format.window_empty(x["not_before"], x["not_after"]), x["empty"], x)


if __name__ == "__main__":
    unittest.main()
