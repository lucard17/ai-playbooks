"""plan spec (change numbered-step-ids) — numbered step ids `nnnn-name`, the `Ids: numbered` header."""

import re
import unittest

from aipb import plan_blocks, plan_format
from test_plan_blocks import BLOCKS, KNOWN

NUM = {"preflight": "0100-preflight", "carried": "0200-carried", "carry-opt": "0210-carry-opt",
       "switch-back": "0910-switch-back", "switch": "0300-switch", "gateway": "0400-gateway",
       "accept": "0500-accept", "report": "0600-report", "move-back": "0920-move-back"}


def numbered(text=BLOCKS, header=True):
    """BLOCKS with every id numbered (whole words only), plus the `Ids: numbered` header."""
    out = re.sub(r"\b(%s)\b" % "|".join(sorted(NUM, key=len, reverse=True)), lambda m: NUM[m.group(1)], text)
    out = out.replace("Before 0300-switch nothing changed; 0300-switch has", "Before `0300-switch` nothing changed; it has")
    return out.replace("Goal:", "Ids: numbered\nGoal:", 1) if header else out


def problems(text, people=("alice",)):
    p, errors = plan_format.parse(text)
    if errors:
        return errors
    return plan_format.check(p, KNOWN, set(people), ["exits", "returns", "green"])


class Ids(unittest.TestCase):
    def test_numbered_id_pattern(self):
        for ok in ("0100-compose", "0001-a", "9999-x1-y"):
            self.assertTrue(plan_blocks.NUMBERED.match(ok), ok)
        for bad in ("compose", "100-compose", "01000-compose", "0100compose", "0100-", "0100-1a", "0100-Compose"):
            self.assertFalse(plan_blocks.NUMBERED.match(bad), bad)

    def test_numbered_plan_parses_in_every_position(self):
        text = numbered(header=True)
        p, errors = plan_format.parse(text)
        self.assertEqual(errors, [])
        self.assertEqual(p["ids"], "numbered")
        ids = [s["num"] for s in p["steps"]]
        self.assertEqual(ids[:3], ["0100-preflight", "0200-carried", "0210-carry-opt"])
        self.assertIn("0400-gateway[gw-1]", ids)
        s = {x["num"]: x for x in p["steps"]}
        self.assertEqual(s["0300-switch"]["after"], ["0100-preflight", "0210-carry-opt"])   # after
        self.assertEqual(s["0300-switch"]["if_not"]["run"], "0910-switch-back")             # else run
        self.assertEqual(s["0500-accept"]["after"], ["0400-gateway[gw-1]", "0400-gateway[gw-2]"])
        self.assertEqual(s["0210-carry-opt"]["branch"], ("0200-carried", "then"))           # if
        self.assertEqual(s["0910-switch-back"]["kind"], "recovery")                         # recovery
        self.assertEqual(p["noreturn"], ["0500-accept"])                                    # noreturn
        self.assertEqual(problems(text), [])

    def test_old_plan_still_passes_without_a_header(self):
        p, errors = plan_format.parse(BLOCKS)
        self.assertEqual(errors, [])
        self.assertNotIn("ids", p)
        self.assertEqual(problems(BLOCKS), [])
        self.assertTrue(any("preflight" in w for w in plan_blocks.id_warnings(p)))

    def test_numbered_ids_without_a_header_are_fine_and_quiet(self):
        text = numbered(header=False)
        p, errors = plan_format.parse(text)
        self.assertEqual((errors, problems(text), plan_blocks.id_warnings(p)), ([], [], []))

    def test_numbered_plan_has_no_warning(self):
        p, _ = plan_format.parse(numbered())
        self.assertEqual(plan_blocks.id_warnings(p), [])

    def test_numbered_plan_with_a_plain_id_is_an_error_not_a_warning(self):
        p, _ = plan_format.parse(BLOCKS.replace("Goal:", "Ids: numbered\nGoal:", 1))
        self.assertEqual(plan_blocks.id_warnings(p), [])
        self.assertTrue(any("nnnn-" in x for x in problems(BLOCKS.replace("Goal:", "Ids: numbered\nGoal:", 1))))

    def test_plain_id_in_a_numbered_plan_is_an_error(self):
        text = numbered().replace("0600-report", "report", 1).replace("step report", "step report")
        out = problems(text)
        self.assertTrue(any("report" in x and "nnnn-" in x for x in out), out)

    def test_plain_loop_step_id_is_an_error_once(self):
        text = numbered().replace("0400-gateway", "gateway")
        out = [x for x in problems(text) if "nnnn-" in x]
        self.assertEqual(len(out), 1, out)

    def test_unknown_ids_value(self):
        out = problems(numbered().replace("Ids: numbered", "Ids: serial"))
        self.assertTrue(any("Ids: serial" in x for x in out), out)

    def test_template_declares_numbered_ids(self):
        from aipb import plan
        p, errors = plan_format.parse(plan.TEMPLATE)
        self.assertEqual((errors, p.get("ids")), ([], "numbered"))
        self.assertEqual([s["num"] for s in p["steps"]], ["0100-first", "0200-second"])

    def test_agree_command_takes_a_numbered_step(self):
        from aipb import plan
        m = plan.PROMPT.match("/playbook agree move 0100-compose yes")
        self.assertEqual((m.group(4), m.group(5)), ("0100-compose", "yes"))


class BareNames(unittest.TestCase):
    """A step's name in a text is written in backticks, in a plan that says `Ids: numbered`."""

    def bare(self, text):
        return [x for x in problems(text) if "bare" in x]

    def test_numbered_example_has_none(self):
        self.assertEqual(self.bare(numbered()), [])

    def test_bare_name_in_do(self):
        text = numbered().replace("rsync /opt/app", "after 0100-preflight rsync /opt/app")
        out = self.bare(text)
        self.assertEqual(len(out), 1, out)
        self.assertIn("`0100-preflight`", out[0])
        self.assertIn("0210-carry-opt", out[0])

    def test_backticked_name_is_fine(self):
        text = numbered().replace("rsync /opt/app", "after `0100-preflight` rsync /opt/app")
        self.assertEqual(self.bare(text), [])

    def test_each_text_field_is_scanned(self):
        for old, new in (("host-b is up;", "0100-preflight again;"),                       # require
                         ("`diff -r` of the two trees is empty", "`diff -r` is empty after 0100-preflight"),  # ensure
                         ("else     fix 1", "else     rollback (undo 0100-preflight)"),      # else
                         ("**Risks.** About", "**Risks.** 0300-switch is the risk. About")):  # Proposal
            out = self.bare(numbered().replace(old, new, 1))
            self.assertEqual(len(out), 1, (old, out))

    def test_else_run_and_after_are_references_not_text(self):
        self.assertEqual(self.bare(numbered()), [])
        self.assertIn("0910-switch-back", numbered())

    def test_word_boundaries(self):
        for ok in ("x0100-preflight", "0100-preflight2", "0100-preflight-b", "10100-preflight", "0100_preflight"):
            text = numbered().replace("rsync /opt/app", "see %s and rsync /opt/app" % ok, 1)
            self.assertEqual(self.bare(text), [], ok)

    def test_name_inside_a_fenced_code_in_the_proposal_is_code(self):
        text = numbered().replace("**Risks.**", "```\n0100-preflight\n```\n**Risks.**", 1)
        self.assertEqual(self.bare(text), [])

    def test_old_plans_are_not_checked_for_this(self):
        text = BLOCKS.replace("rsync /opt/app", "after preflight rsync /opt/app")
        self.assertEqual(self.bare(text), [])


if __name__ == "__main__":
    unittest.main()
