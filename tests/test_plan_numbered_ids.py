"""playbook spec (change numbered-step-ids, openspec/changes/numbered-step-ids) — numbered step ids `nnnn-name`: read
everywhere, required by check."""

import re
import unittest

from aipb import plan_blocks, plan_format
from test_plan_blocks import BLOCKS, KNOWN


def numbered(text=BLOCKS):
    return text


def plain(text=BLOCKS):
    """BLOCKS as an older playbook wrote it: ids without the number."""
    return re.sub(r"\b[0-9]{4}-(?=[a-z])", "", text)


def problems(text, people=("alice",)):
    p, errors = plan_format.parse(text)
    if errors:
        return errors
    return plan_format.check(p, KNOWN, set(people), ["exits", "returns", "green"])


class Ids(unittest.TestCase):
    def test_numbered_id_pattern(self):
        for ok in ("0100-compose", "0001-a", "9999-x1-y", "0300.0100-compose", "0300.0100.0200-x"):
            self.assertTrue(plan_blocks.NUMBERED.match(ok), ok)
        for bad in ("compose", "100-compose", "01000-compose", "0100compose", "0100-", "0100-1a", "0100-Compose", "0300.01-x", "0300.-x", "0300.0100", ".0100-x", "0300..0100-x"):
            self.assertFalse(plan_blocks.NUMBERED.match(bad), bad)

    def test_numbered_plan_parses_in_every_position(self):
        text = numbered()
        p, errors = plan_format.parse(text)
        self.assertEqual(errors, [])
        ids = [s["num"] for s in p["steps"]]
        self.assertEqual(ids[:3], ["0100-preflight", "0200-carried", "0300-carry-opt"])
        self.assertIn("0500-gateway[gw-1]", ids)
        s = {x["num"]: x for x in p["steps"]}
        self.assertEqual(s["0400-switch"]["after"], ["0100-preflight", "0300-carry-opt"])   # after
        self.assertEqual(s["0400-switch"]["if_not"]["run"], "0800-switch-back")             # else run
        self.assertEqual(s["0600-accept"]["after"], ["0500-gateway[gw-1]", "0500-gateway[gw-2]"])
        self.assertEqual(s["0300-carry-opt"]["branch"], ("0200-carried", "then"))           # if
        self.assertEqual(s["0800-switch-back"]["kind"], "recovery")                         # recovery
        self.assertEqual(p["noreturn"], ["0600-accept"])                                    # noreturn
        self.assertEqual(problems(text), [])

    def test_an_old_plan_is_read_but_check_refuses_its_ids(self):
        p, errors = plan_format.parse(plain())
        self.assertEqual(errors, [])                                  # read: show, ls, start, done work as before
        self.assertEqual(len(p["steps"]), 10)
        out = problems(plain())
        self.assertTrue(any("preflight" in x and "nnnn-" in x for x in out), out)
        self.assertEqual(len([x for x in out if "nnnn-" in x]), 9)    # once per base id, a loop is one id

    def test_a_nested_id_is_read_everywhere_and_is_no_duplicate_of_its_tail(self):
        text = numbered().replace("0100-preflight", "0300-preflight")
        text = text.replace("step 0700-report", "step 0300.0100-preflight\n  who:     ops\n  say:     does the work\n  ensure   `x` exits 0\n  else     stop\n\nstep 0700-report")
        p, errors = plan_format.parse(text)
        self.assertEqual(errors, [])
        ids = [s["num"] for s in p["steps"]]
        self.assertIn("0300-preflight", ids)
        self.assertIn("0300.0100-preflight", ids)
        self.assertEqual(problems(text), [])

    def test_a_repeated_full_id_is_a_duplicate(self):
        text = numbered().replace("step 0700-report", "step 0300-x\n  who:     ops\n  say:     does the work\n  ensure   `x` exits 0\n  else     stop\n\nstep 0300-x\n"
                                  "  who:     ops\n  say:     does the work\n  ensure   `x` exits 0\n  else     stop\n\nstep 0700-report")
        self.assertTrue(any("0300-x: the id repeats" in x for x in problems(text)))

    def test_a_malformed_nested_id_is_refused_by_check(self):
        for bad in ("0300.01-x", "0300.-x"):
            text = numbered().replace("step 0700-report", "step %s\n  who:     ops\n  say:     does the work\n  ensure   `x` exits 0\n  else     stop\n\nstep 0700-report" % bad)
            self.assertTrue(problems(text), bad)
            self.assertEqual(problems(text.replace(bad, "0300.0100-x")), [], bad)  # the same step in form passes: the id is the fault

    def test_plain_loop_step_id_is_an_error_once(self):
        text = numbered().replace("0500-gateway", "gateway")
        out = [x for x in problems(text) if "nnnn-" in x]
        self.assertEqual(len(out), 1, out)

    def test_template_uses_numbered_ids(self):
        from aipb import plan
        p, errors = plan_format.parse(plan.TEMPLATE)
        self.assertEqual(errors, [])
        self.assertEqual(plan_blocks.id_problems(p), [])  # the template's own ids pass the rule
        self.assertEqual([s["num"] for s in p["steps"]], ["0100-first", "0200-second"])

    def test_agree_command_takes_a_numbered_step(self):
        from aipb import plan
        m = plan.PROMPT.match("/playbook agree move 0100-compose yes")
        self.assertEqual((m.group(4), m.group(5)), ("0100-compose", "yes"))


class BareNames(unittest.TestCase):
    """A step's name in a text is written in backticks; a bare one is a problem."""

    def bare(self, text):
        return [x for x in problems(text) if "bare" in x]

    def test_numbered_example_has_none(self):
        self.assertEqual(self.bare(numbered()), [])

    def test_bare_name_in_do(self):
        text = numbered().replace("rsync /opt/app", "after 0100-preflight rsync /opt/app")
        out = self.bare(text)
        self.assertEqual(len(out), 1, out)
        self.assertIn("`0100-preflight`", out[0])
        self.assertIn("0300-carry-opt", out[0])

    def test_backticked_name_is_fine(self):
        text = numbered().replace("rsync /opt/app", "after `0100-preflight` rsync /opt/app")
        self.assertEqual(self.bare(text), [])

    def test_each_text_field_is_scanned(self):
        for old, new in (("host-b is up;", "0100-preflight again;"),                       # require
                         ("`diff -r` of the two trees is empty", "`diff -r` is empty after 0100-preflight"),  # ensure
                         ("else     fix 1", "else     rollback (undo 0100-preflight)"),      # else
                         ("**Risks.** About", "**Risks.** 0400-switch is the risk. About")):  # Proposal
            out = self.bare(numbered().replace(old, new, 1))
            self.assertEqual(len(out), 1, (old, out))

    def test_else_run_and_after_are_references_not_text(self):
        self.assertEqual(self.bare(numbered()), [])
        self.assertIn("0800-switch-back", numbered())

    def test_the_tail_of_a_nested_id_is_not_a_bare_name(self):
        text = numbered().replace("0100-preflight", "0100-preflight", 1)
        text = text.replace("step 0700-report", "step 0300.0100-preflight\n  who:     ops\n  say:     does the work\n  do       see 0300.0100-preflight\n  ensure   `x` exits 0\n  else     stop\n\nstep 0700-report")
        out = self.bare(text)
        self.assertEqual(len(out), 1, out)
        self.assertIn("0300.0100-preflight", out[0])

    def test_word_boundaries(self):
        for ok in ("x0100-preflight", "0100-preflight2", "0100-preflight-b", "10100-preflight", "0100_preflight"):
            text = numbered().replace("rsync /opt/app", "see %s and rsync /opt/app" % ok, 1)
            self.assertEqual(self.bare(text), [], ok)

    def test_name_inside_a_fenced_code_in_the_proposal_is_code(self):
        text = numbered().replace("**Risks.**", "```\n0100-preflight\n```\n**Risks.**", 1)
        self.assertEqual(self.bare(text), [])

    # the survivors of the mutation list ------------------------------------------------------------------------------

    def test_a_loop_step_name_without_its_suffix_is_bare(self):
        out = self.bare(numbered().replace("mover go", "mover go after 0500-gateway", 1))
        self.assertEqual(len(out), 1, out)
        self.assertIn("step 0400-switch (do)", out[0])
        self.assertIn("`0500-gateway`", out[0])

    def test_a_name_bare_in_a_loop_body_is_told_once(self):
        out = self.bare(numbered().replace("reload", "reload, then 0100-preflight", 1))
        self.assertEqual(len(out), 1, out)         # gw-1 and gw-2 are one step name
        self.assertIn("step 0500-gateway (do)", out[0])

    def test_the_proposal_ends_at_the_next_section(self):
        text = numbered().replace("```playbook\n", "## Notes\n0100-preflight was the first.\n\n```playbook\n", 1)
        self.assertEqual(self.bare(text), [])

    def test_the_proposal_ends_at_the_plan_block(self):
        text = numbered().rstrip("\n")
        self.assertTrue(text.endswith("```"))
        self.assertEqual(self.bare(text + "\n\nSee 0100-preflight for the first step.\n"), [])

    def test_a_path_or_a_url_is_not_a_bare_name(self):
        for ok in ("scripts/0100-preflight.sh", "https://example.test/y/0100-preflight", "0100-preflight.sh", "dir/0100-preflight/x"):
            text = numbered().replace("rsync /opt/app", "run %s and rsync /opt/app" % ok, 1)
            self.assertEqual(self.bare(text), [], ok)

    def test_a_name_at_the_end_of_a_sentence_is_bare(self):
        for bad in ("see 0100-preflight.", "(0100-preflight)", "0100-preflight, then"):
            text = numbered().replace("rsync /opt/app", "%s rsync /opt/app" % bad, 1)
            self.assertEqual(len(self.bare(text)), 1, bad)

    def test_a_tilde_fence_and_a_comment_in_the_proposal(self):
        for old in ("~~~\n0100-preflight\n~~~\n", "<!-- 0100-preflight -->\n", "<!--\n0100-preflight\n-->\n"):
            text = numbered().replace("**Risks.**", old + "**Risks.**", 1)
            self.assertEqual(self.bare(text), [], old)

    def test_a_code_span_over_two_lines_of_a_do_is_code(self):
        text = numbered().replace("rsync /opt/app", "rsync `/opt/app\n           0100-preflight` /opt/app", 1)
        self.assertEqual(self.bare(text), [])
        self.assertTrue(plan_blocks._bare("`a\n\n0100-preflight` b", "0100-preflight"))   # a blank line ends the span

    def test_the_condition_of_an_if_is_signed_if(self):
        out = self.bare(numbered().replace("exits 0\n  who:     ops\n  say:     does the work\n  after:   0100-preflight\n  then", "exits 0 after 0100-preflight\n  who:     ops\n  say:     does the work\n  after:   0100-preflight\n  then", 1))
        self.assertEqual(len(out), 1, out)
        self.assertIn("step 0200-carried (if)", out[0])

    def test_old_plans_have_no_numbered_name_to_find(self):
        text = plain().replace("rsync /opt/app", "after preflight rsync /opt/app")
        self.assertEqual(self.bare(text), [])


if __name__ == "__main__":
    unittest.main()
