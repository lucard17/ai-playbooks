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
        out = self.prompt("/playbook agree delivery digest " + cli.load("delivery")[2][:12])  # D79: the text read, named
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


class AgreeBindsWhatWasRead(Prompt):
    """D76: the terminal agreement is of the text the person read — `show` prints its digest and `agree` checks it."""

    def shown(self):
        import io
        from contextlib import redirect_stdout
        buf = io.StringIO()
        with redirect_stdout(buf):
            cli.show("delivery", True)
        line = [l for l in buf.getvalue().splitlines() if l.startswith("digest ")]
        self.assertEqual(len(line), 1, buf.getvalue())
        return line[0].split()[1]

    def edit(self):
        text = ps.read("delivery")[0]
        ps.write("delivery", text.replace("Goal:", "Goal: (edited)", 1))

    def test_show_prints_the_first_12_hex_of_the_digest(self):
        self.assertEqual(self.shown(), cli.load("delivery")[2][:12])

    def test_agree_after_the_text_changed_is_refused(self):
        d1 = self.shown()
        self.edit()
        d2 = cli.load("delivery")[2][:12]
        out = self.prompt("/playbook agree delivery")
        self.assertIn("playbook delivery changed since you read it (shown %s, now %s): read it again" % (d1, d2), out)
        self.assertEqual(self.agree_records(), [])

    def test_agree_of_what_was_shown_goes_through(self):
        self.shown()
        self.assertIn("agreed delivery @", self.prompt("/playbook agree delivery"))

    def test_the_digest_given_must_match_the_current_text(self):
        d = self.shown()
        self.edit()
        now = cli.load("delivery")[2][:12]
        self.assertIn("changed since you read it", self.prompt("/playbook agree delivery digest " + d))
        self.assertEqual(self.agree_records(), [])
        self.assertIn("agreed delivery @", self.prompt("/playbook agree delivery digest " + now))

    def test_a_bare_token_is_a_step_id_never_a_digest(self):
        m = cli.PROMPT.match("/playbook agree delivery abcdefabcdef")
        self.assertEqual((m.group(4), m.group(6)), ("abcdefabcdef", None))
        m = cli.PROMPT.match("/playbook agree delivery digest abcdefabcdef")
        self.assertEqual((m.group(4), m.group(6)), (None, "abcdefabcdef"))
        self.assertIsNone(cli.PROMPT.match("/playbook agree delivery digest abc"))

    def test_show_again_after_the_edit_lets_agree_through(self):
        self.shown()
        self.edit()
        self.shown()
        self.assertIn("agreed delivery @", self.prompt("/playbook agree delivery"))


    # D79: a playbook not shown in full to this user (the shown digest is per user, in the state dir) and agreed without a digest is refused.
    NOT_SHOWN = "playbook delivery was not shown in full: ask the agent to show it (`aipb playbook show delivery --full`) or agree with `digest <12 hex>` of what you read"

    def plain_show(self):
        import io
        from contextlib import redirect_stdout, redirect_stderr
        with redirect_stdout(io.StringIO()), redirect_stderr(io.StringIO()):
            cli.show("delivery")

    def test_never_shown_bare_agree_is_refused_and_records_nothing(self):
        self.assertIn(self.NOT_SHOWN, self.prompt("/playbook agree delivery"))
        self.assertEqual(self.agree_records(), [])

    def test_never_shown_with_the_right_digest_is_agreed(self):
        now = cli.load("delivery")[2][:12]
        self.assertIn("agreed delivery @", self.prompt("/playbook agree delivery digest " + now))

    def test_never_shown_with_a_wrong_digest_is_refused_as_changed(self):
        out = self.prompt("/playbook agree delivery digest abcdefabcdef")
        self.assertIn("changed since you read it (shown abcdefabcdef, now ", out)
        self.assertNotIn("was not shown", out)
        self.assertEqual(self.agree_records(), [])

    def test_the_shown_digest_lost_is_the_same_as_never_shown(self):
        import shutil
        from aipb import state
        self.shown()
        shutil.rmtree(state.state_dir("shown"))  # the runtime dir emptied (a reboot)
        self.assertIn(self.NOT_SHOWN, self.prompt("/playbook agree delivery"))
        self.assertEqual(self.agree_records(), [])

    def test_a_plain_show_does_not_count_as_read(self):
        self.plain_show()  # the table: Done when, If not, notes and Approvers are not printed
        self.assertIn(self.NOT_SHOWN, self.prompt("/playbook agree delivery"))
        self.assertEqual(self.agree_records(), [])

    def test_the_full_show_counts_as_read(self):
        self.shown()
        self.assertIn("agreed delivery @", self.prompt("/playbook agree delivery"))

    def test_a_shared_playbook_never_shown_says_ask_for_the_card(self):
        from aipb import plan_share
        from unittest import mock
        with mock.patch.object(plan_share, "is_shared", return_value=True):
            out = self.prompt("/playbook agree delivery")
        self.assertIn("is shared", out)
        self.assertNotIn("was not shown", out)

    def test_a_non_approver_never_shown_gets_the_approver_refusal(self):
        self.config({"playbook": {"people": ["bob"], "owner": "alice", "actors": ["builder", "ai-most", "devops"]}}, user=True)
        out = self.prompt("/playbook agree delivery")
        self.assertIn("may not agree", out)
        self.assertNotIn("was not shown", out)

    def test_an_already_agreed_playbook_never_shown_says_already_agreed(self):
        now = cli.load("delivery")[2][:12]
        self.prompt("/playbook agree delivery digest " + now)
        self.assertIn("is already agreed", self.prompt("/playbook agree delivery"))


class Blocks(Prompt):
    """A person's step and a person's condition under the new name (the block format)."""

    def setUp(self):
        super().setUp()
        os.environ["AIPB_AIMOST"] = "-"
        ps.write("move", RUN)

    def marks(self):
        return cli.load("move")[3]["marks"]

    def test_go_of_a_confirm_step(self):
        self.reads("move")
        self.prompt("/playbook agree move")
        out = self.prompt("/playbook agree move 0400-switch")
        self.assertTrue(out.startswith("⚙️ /playbook agree: go for step `0400-switch` «does the work» of move"), out)

    def test_a_persons_condition(self):
        ps.write("move", RUN.replace("if 0200-carried: `ssh host-a test -f /opt/app/.deployed-after-leave` exits 0\n"
                                     "  who:     builder", "if 0200-carried: is the window now?\n  who:     alice"))
        self.reads("move")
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
