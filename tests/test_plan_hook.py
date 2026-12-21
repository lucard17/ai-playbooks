"""playbook surface (change playbook-command) — the person's command in the UserPromptSubmit hook.

`/playbook agree …` is the person's command; the hook never claims `/playbook free` — it is the skill's word."""

import os
import unittest

from aipb import plan as cli
from aipb import plan_store as ps
from test_plan import PlanWorld
from test_plan_blocks import BLOCKS

RUN = BLOCKS.replace("ops-curator", "ai-most").replace("who:     ops", "who:     builder")


class Prompt(PlanWorld):
    def prompt(self, text):
        return cli.handle_prompt({"session_id": "human", "prompt": text, "cwd": self.project})

    def agree_records(self, name="delivery"):
        return [(r.get("ev"), r.get("by"), r.get("via"), r.get("sha")) for r in ps.journal(name) if r.get("ev") == "approve"]

    def test_person_agrees_under_the_new_name(self):
        out = self.prompt("/playbook agree delivery")
        self.assertIsNotNone(out)
        self.assertTrue(out.startswith("⚙️ /playbook agree: agreed delivery @"), out)
        self.assertEqual(self.agree_records(), [("approve", "alice", "terminal", cli.load("delivery")[2])])

    def test_the_prefixed_form(self):
        self.assertTrue(self.prompt("/ai-playbooks:playbook agree delivery").startswith("⚙️ /playbook agree:"))

    def test_a_bare_playbook_owned_by_the_project_is_not_ours(self):
        self.write(os.path.join(self.project, ".claude", "commands", "playbook.md"), "ours\n")
        self.assertIsNone(self.prompt("/playbook agree delivery"))
        self.assertTrue(self.prompt("/ai-playbooks:playbook agree delivery").startswith("⚙️ /playbook agree:"))

    def test_free_is_not_the_hook(self):
        self.assertIsNone(self.prompt("/playbook free"))
        self.assertIsNone(self.prompt("/playbook"))
        self.assertIsNone(self.prompt("/playbook agrees delivery"))  # the subcommand is `agree`, whole
        self.assertIsNone(self.prompt("please /playbook agree delivery"))  # a prompt that is not the command


class Blocks(Prompt):
    """A person's step and a person's condition under the new name (the block format)."""

    def setUp(self):
        super().setUp()
        os.environ["AIPB_AIMOST"] = "-"
        ps.write("move", RUN)

    def marks(self):
        return cli.load("move")[3]["marks"]

    def test_go_of_a_confirm_step(self):
        self.prompt("/playbook agree move")
        out = self.prompt("/playbook agree move 0400-switch")
        self.assertTrue(out.startswith("⚙️ /playbook agree: go for step `0400-switch` «does the work» of move"), out)

    def test_a_persons_condition(self):
        ps.write("move", RUN.replace("if 0200-carried: `ssh host-a test -f /opt/app/.deployed-after-leave` exits 0\n"
                                     "  who:     builder", "if 0200-carried: is the window now?\n  who:     alice"))
        self.prompt("/playbook agree move")
        self.as_("builder")
        from test_plan import pb
        pb("start", "move", "0100-preflight")
        pb("done", "move", "0100-preflight", "--proof", "left")
        out = self.prompt("/playbook agree move 0200-carried no")
        self.assertIn("0200-carried decided no", out)
        self.assertEqual(self.marks()["0300-carry-opt"], "skip")


if __name__ == "__main__":
    unittest.main()
