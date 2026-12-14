"""plan spec (change numbered-step-ids) — numbered step ids `nnnn-name`: read everywhere, required by check."""

import os
import re
import unittest

from aipb import config, plan_blocks, plan_format
from aipb import plan as cli
from aipb import plan_store as ps
from test_plan import PlanWorld, pb
from test_plan_blocks import BLOCKS, KNOWN
from test_plan_blocks_run import RUN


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
        for ok in ("0100-compose", "0001-a", "9999-x1-y"):
            self.assertTrue(plan_blocks.NUMBERED.match(ok), ok)
        for bad in ("compose", "100-compose", "01000-compose", "0100compose", "0100-", "0100-1a", "0100-Compose"):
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

    def test_plain_loop_step_id_is_an_error_once(self):
        text = numbered().replace("0500-gateway", "gateway")
        out = [x for x in problems(text) if "nnnn-" in x]
        self.assertEqual(len(out), 1, out)

    def test_template_uses_numbered_ids(self):
        from aipb import plan
        p, errors = plan_format.parse(plan.TEMPLATE)
        self.assertEqual(errors, [])
        self.assertEqual(plan_blocks.check(p, set()), [])  # the template's own ids pass the rule
        self.assertEqual([s["num"] for s in p["steps"]], ["0100-first", "0200-second"])

    def test_agree_command_takes_a_numbered_step(self):
        from aipb import plan
        m = plan.PROMPT.match("/playbook agree move 0100-compose yes")
        self.assertEqual((m.group(4), m.group(5)), ("0100-compose", "yes"))


class BareNames(unittest.TestCase):
    """A step's name in a text is written in backticks, ."""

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

    def test_word_boundaries(self):
        for ok in ("x0100-preflight", "0100-preflight2", "0100-preflight-b", "10100-preflight", "0100_preflight"):
            text = numbered().replace("rsync /opt/app", "see %s and rsync /opt/app" % ok, 1)
            self.assertEqual(self.bare(text), [], ok)

    def test_name_inside_a_fenced_code_in_the_proposal_is_code(self):
        text = numbered().replace("**Risks.**", "```\n0100-preflight\n```\n**Risks.**", 1)
        self.assertEqual(self.bare(text), [])

    def test_old_plans_have_no_numbered_name_to_find(self):
        text = plain().replace("rsync /opt/app", "after preflight rsync /opt/app")
        self.assertEqual(self.bare(text), [])


class Grandfather(PlanWorld):
    """A playbook that already has an agreement or journal marks keeps its old ids: the rule warns, it does not block."""

    def setUp(self):
        super().setUp()
        os.environ["AIPB_AIMOST"] = "-"
        self.cfg = config.load()

    def old(self):
        ps.write("move", plain(RUN))

    def agreed_old(self):
        """An old plan as it stood before the rule: agreed, its first step done."""
        self.old()
        text = ps.read("move")[0]
        ps.append("move", {"ev": "approve", "by": "alice", "via": "terminal", "sid": "s", "sha": ps.digest("move", text)})
        self.as_("builder")
        self.assertEqual(pb("start", "move", "preflight")[0], 0)
        self.assertEqual(pb("done", "move", "preflight", "--proof", "ok")[0], 0)

    def agree(self):
        return cli.handle_prompt({"session_id": "human", "prompt": "/playbook agree move", "cwd": self.project})

    def test_a_draft_with_old_ids_is_an_error(self):
        self.old()
        out = cli.problems(self.cfg, "move")
        self.assertEqual(len([x for x in out if "nnnn-" in x]), 9, out)
        self.assertNotIn("agreed move", self.agree())
        self.assertEqual(ps.journal("move"), [])

    def test_a_running_plan_with_old_ids_warns_only(self):
        self.agreed_old()
        self.assertEqual(cli.problems(self.cfg, "move"), [])
        notes = cli.legacy_notes(self.cfg, "move")
        self.assertEqual(len(notes), 9, notes)
        self.assertTrue(all("keeps its old ids" in x and "nnnn-name" in x for x in notes), notes)
        self.assertFalse(any("rename" in x or "agree the plan again" in x for x in notes), notes)

    def test_an_edit_and_agree_keep_the_marks(self):
        self.agreed_old()
        self.assertEqual(cli.load("move")[3]["marks"]["preflight"], "done")
        ps.write("move", ps.read("move")[0].replace("Goal: the app runs", "Goal: the whole app runs"))
        self.assertIn("agreed move", self.agree())
        st = cli.load("move")[3]
        self.assertEqual(st["marks"]["preflight"], "done")
        self.assertEqual(st["status"], "running")

    def test_a_running_plan_with_a_bare_name_warns_only(self):
        text = numbered(RUN).replace("rsync /opt/app", "after 0100-preflight rsync /opt/app")
        ps.write("move", text)
        ps.append("move", {"ev": "approve", "by": "alice", "via": "terminal", "sid": "s", "sha": ps.digest("move", text)})
        self.assertEqual(cli.problems(self.cfg, "move"), [])
        self.assertTrue(any("bare" in x for x in cli.legacy_notes(self.cfg, "move")))

    def test_a_new_numbered_plan_is_strict(self):
        text = numbered(RUN).replace("rsync /opt/app", "after 0100-preflight rsync /opt/app")
        ps.write("move", text)
        self.assertTrue(any("bare" in x for x in cli.problems(self.cfg, "move")))

    def test_check_prints_the_notes_as_warnings_and_exits_0(self):
        self.agreed_old()
        rc, out, err = pb("check", "move")
        self.assertEqual(rc, 0, err)
        self.assertIn("warning:", err)
        self.assertIn("keeps its old ids", err)

    def test_the_message_of_a_draft_does_not_say_rename(self):
        self.old()
        out = [x for x in cli.problems(self.cfg, "move") if "nnnn-" in x]
        self.assertFalse(any("agree the plan again" in x for x in out), out)


OLD_CONCEPT = """# Plan: move ${APP}
Approvers: alice
Goal: ${APP} runs on ${HOST}

## Proposal
**Why.** The host goes to maintenance.
**What changes.** The app runs elsewhere.
**What does not change.** The data.
**Risks.** A short stop.
**Rollback.** Start it on the old host.

```plan
step prepare
  who:     builder
  do       prepare the host
  ensure   `check-host` exits 0
  else     stop

step move
  who:     builder
  after:   prepare
  do       move ${APP} to ${HOST}
  ensure   `curl ${HOST}` returns 200
  else     stop
```
"""


class SetValueOnRunning(PlanWorld):
    def test_set_value_works_on_a_running_case_with_old_ids(self):
        import subprocess
        from aipb import plan_source
        os.environ["AIPB_AIMOST"] = "-"
        self.config({"playbook": {"people": ["alice"], "owner": "alice"}}, user=True)
        repo = os.path.join(self.tmp, "repo")
        subprocess.run(["git", "init", "-q", repo], check=True)
        case = os.path.join(repo, "plans", "runs", "20261130-1900_move-a")
        self.write(os.path.join(repo, "plans", "move.md"), OLD_CONCEPT)
        self.write(os.path.join(case, "values.env"), "# concept: plans/move.md\nAPP=shop\nHOST=host-b\n")
        self.write(os.path.join(case, "README.md"), "# Case: move the shop\n\nWhy: maintenance.\n")
        self.assertEqual(pb("new", "--case", case)[0], 0)
        name = "move-a"
        self.assertTrue(any("nnnn-" in x for x in cli.problems(config.load(), name)))   # a new case: strict
        text = ps.read(name)[0]
        src = ps.source(name)
        shas = plan_source.files(src)
        ps.append(name, {"ev": "approve", "by": "alice", "via": "terminal", "sid": "s", "sha": ps.digest(name, text),
                         "files": {k: {"path": plan_source.entry_path(src, k), "sha": shas[k]} for k in plan_source.keys(src)}})
        self.as_("builder")
        self.assertEqual(pb("start", name, "prepare")[0], 0)
        self.assertEqual(pb("done", name, "prepare", "--proof", "ok")[0], 0)
        rc, out, err = pb("set-value", name, "HOST=host-c")
        self.assertEqual(rc, 0, err)
        self.assertEqual(cli.load(name)[3]["marks"]["prepare"], "done")
        self.assertEqual(cli.problems(config.load(), name), [])


if __name__ == "__main__":
    unittest.main()
