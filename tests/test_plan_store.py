"""playbook surface (change playbook-command) — the store root is {data}/playbooks/; the playbooks of ai-most-agents are
copied in once (spec: the old store and configuration are carried over once)."""

import json
import os
import unittest

from helpers import Isolated

from aipb import migrate
from aipb import plan_store as ps
from test_plan import EXAMPLE, pb

DATA = lambda t: os.path.join(t.tmp, "data")  # AIPB_DATA_DIR of the isolated world
LEGACY = lambda t: os.path.join(t.tmp, "legacy-data", "playbooks")  # where ai-most-agents kept them


def old_playbook(t, name="delivery", journal='{"ev": "approve", "by": "alice", "via": "terminal", "sha": "deadbeef"}\n'):
    d = os.path.join(LEGACY(t), name)
    os.makedirs(d, exist_ok=True)
    with open(os.path.join(d, "plan.md"), "w", encoding="utf-8") as f:
        f.write(EXAMPLE)
    with open(os.path.join(d, "journal.jsonl"), "w", encoding="utf-8") as f:
        f.write(journal)
    with open(os.path.join(d, ".lock"), "w", encoding="utf-8"):
        pass
    return d


class Store(Isolated):
    def test_writes_go_to_playbooks(self):
        path = ps.write("delivery", EXAMPLE)
        self.assertEqual(path, os.path.join(DATA(self), "playbooks", "delivery", "plan.md"))

    def test_the_state_home_is_the_tools_own(self):
        del os.environ["AIPB_DATA_DIR"]
        os.environ["XDG_STATE_HOME"] = os.path.join(self.tmp, "xdg")
        self.assertEqual(ps.path("x"), os.path.join(self.tmp, "xdg", "ai-playbooks", "playbooks", "x"))


class Migration(Isolated):
    def marker(self):
        return os.path.join(DATA(self), migrate.MARKER)

    def test_old_playbooks_are_copied_once_on_first_touch(self):
        d = old_playbook(self)
        self.assertEqual(ps.names(), ["delivery"])
        self.assertTrue(os.path.isdir(d), "the old directory is never moved")
        self.assertEqual(ps.journal("delivery")[0]["by"], "alice")  # the journal survived byte for byte
        self.assertEqual(self.read(ps.path("delivery", "journal.jsonl")), self.read(os.path.join(d, "journal.jsonl")))
        self.assertTrue(os.path.exists(ps.path("delivery", ".lock")))
        marker = json.loads(self.read(self.marker()))
        self.assertEqual((marker["result"], marker["playbooks"], marker["from"]), ("copied", 1, LEGACY(self)))
        self.assertIn("migration from", self.log())

    def test_the_old_directory_is_not_touched_afterwards(self):
        d = old_playbook(self)
        ps.names()
        ps.append("delivery", {"ev": "start", "step": 1})
        self.assertEqual(len(self.read(os.path.join(d, "journal.jsonl")).splitlines()), 1)  # only the new one grew

    def test_once_only(self):
        old_playbook(self)
        ps.names()
        old_playbook(self, "second")  # a playbook appearing in the old place later is not copied: the marker is written
        self.assertEqual(ps.names(), ["delivery"])
        self.assertEqual(migrate.once(), "")

    def test_our_playbooks_win_nothing_is_merged(self):
        old_playbook(self)
        self.write(os.path.join(DATA(self), "playbooks", "mine", "plan.md"), EXAMPLE)  # before the first touch
        self.assertEqual(ps.names(), ["mine"])
        self.assertEqual(json.loads(self.read(self.marker()))["result"], "skipped")

    def test_nothing_to_copy(self):
        self.assertEqual(ps.names(), [])
        self.assertEqual(json.loads(self.read(self.marker()))["result"], "none")

    def test_the_old_default_location_follows_the_old_tools_variables(self):
        del os.environ["AIPB_LEGACY_DATA"]
        os.environ["AIA_DATA_DIR"] = os.path.join(self.tmp, "pb-data")
        self.assertEqual(migrate.legacy_playbooks(), os.path.join(self.tmp, "pb-data", "playbooks"))
        del os.environ["AIA_DATA_DIR"]
        os.environ["XDG_STATE_HOME"] = os.path.join(self.tmp, "xdg")
        self.assertEqual(migrate.legacy_playbooks(), os.path.join(self.tmp, "xdg", "ai-most-agents", "playbooks"))

    def test_a_tool_call_triggers_it(self):
        old_playbook(self)
        rc, out, err = pb("show", "delivery")
        self.assertEqual(rc, 0, err)
        self.assertIn("delivery —", out)

    def test_symlinks_and_nested_files_survive(self):
        d = old_playbook(self)
        os.makedirs(os.path.join(d, "sub"))
        with open(os.path.join(d, "sub", "x"), "w") as f:
            f.write("x")
        os.symlink("plan.md", os.path.join(d, "link"))
        ps.names()
        self.assertEqual(self.read(ps.path("delivery", "sub", "x")), "x")
        self.assertTrue(os.path.islink(ps.path("delivery", "link")))

    def test_the_cli_command(self):
        import io
        from contextlib import redirect_stdout
        from aipb import cli
        old_playbook(self)
        with redirect_stdout(io.StringIO()) as out:
            self.assertEqual(cli.main(["migrate"]), 0)
        self.assertIn("copied", out.getvalue())
        self.assertTrue(os.path.exists(self.marker()))

    def test_the_pre_rename_plans_directory_is_copied_when_playbooks_is_absent(self):
        d = os.path.join(self.tmp, "legacy-data", "plans", "delivery")
        os.makedirs(d)
        self.write(os.path.join(d, "plan.md"), EXAMPLE)
        self.assertEqual(ps.names(), ["delivery"])
        self.assertTrue(os.path.isdir(d))
        # with both, the newer name wins
        self.assertEqual(migrate.legacy_playbooks(), os.path.join(self.tmp, "legacy-data", "plans"))
        os.makedirs(LEGACY(self))
        self.assertEqual(migrate.legacy_playbooks(), LEGACY(self))

    def test_a_copy_left_by_a_dead_process_is_cleaned_and_a_live_one_is_left(self):
        old_playbook(self)
        base = os.path.join(DATA(self), "playbooks")
        dead, live = base + ".migrating-2999999", base + ".migrating-%d" % os.getppid()
        for d in (dead, live):
            os.makedirs(d)
        ps.names()
        self.assertFalse(os.path.exists(dead))
        self.assertTrue(os.path.exists(live))

    def test_the_loser_of_a_race_says_already_migrated_not_failed(self):
        from unittest import mock
        old_playbook(self)
        real = os.rename

        def lost(src, dst):  # the other process renames its copy first
            os.makedirs(os.path.join(dst, "delivery"))
            return real(src, dst)
        with mock.patch("aipb.migrate.os.rename", lost):
            self.assertEqual(migrate.once(), "")
        self.assertIn("already migrated by another process", self.log())
        self.assertNotIn("failed", self.log())


class LegacyConfig(Isolated):
    def old(self, data):
        self.write(os.path.join(self.tmp, "legacy-config.json"), json.dumps(data))

    def test_old_playbook_keys_are_defaults(self):
        from aipb import config
        self.old({"playbook": {"people": ["alice"], "step_within": "2h", "bridge": False}, "tab": {"x": 1}})
        cfg = config.load()
        self.assertEqual((cfg["playbook"]["people"], cfg["playbook"]["step_within"]), (["alice"], "2h"))
        self.assertIs(cfg["playbook"]["bridge"], True)  # `bridge: false` meant panes instead of the chat: not carried over
        self.assertNotIn("tab", cfg)

    def test_the_new_files_win(self):
        from aipb import config
        self.old({"playbook": {"people": ["alice"], "actors": ["a"]}})
        self.config({"playbook": {"people": ["bob"]}}, user=True)
        cfg = config.load()
        self.assertEqual((cfg["playbook"]["people"], cfg["playbook"]["actors"]), (["bob"], ["a"]))
        self.config({"playbook": {"people": ["carol"]}})  # the project file beats both
        self.assertEqual(config.load()["playbook"]["people"], ["carol"])

    def test_no_old_file_no_change(self):
        from aipb import config
        self.assertEqual(config.load()["playbook"]["people"], [])

    def test_the_old_file_is_never_written(self):
        from aipb import config
        self.old({"playbook": {"people": ["alice"]}})
        before = self.read(os.path.join(self.tmp, "legacy-config.json"))
        config.load()
        self.assertEqual(self.read(os.path.join(self.tmp, "legacy-config.json")), before)


if __name__ == "__main__":
    unittest.main()
