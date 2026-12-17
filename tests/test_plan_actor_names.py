"""Actors are shown to a person by the chat login of their bot (Decision 34): `@login`, or the name and "(no bot)". The agreed text,
its digest and the plan are not touched; only a name that is exactly a known bot's role ever becomes a mention."""

import os
import unittest
from unittest import mock

from aipb import bridge, plan_cards, plan_md
from helpers import Isolated
from test_plan_md import one_step_plan

LOGINS = {"devops": "alice-devops", "devops-2": "alice-devops-2", "builder": "alice-builder"}


def fake(logins=LOGINS):
    return mock.patch.object(bridge, "bot_logins", lambda cfg: logins)


class Registry(Isolated):
    def conf(self, default="c1", owner="alice", roles=("devops", "alice-agents", "builder"), extra=""):
        root = os.path.join(self.tmp, "aimost-conf")
        os.makedirs(os.path.join(root, "connections"))
        os.makedirs(os.path.join(root, "bots", "c1"))
        self.write(os.path.join(root, "default"), default + "\n")
        self.write(os.path.join(root, "connections", "c1.env"), "BOT_TOKEN=SECRET-TOKEN-VALUE\nCO_OWNER=zed\nOWNER=%s\n%s" % (owner, extra))
        for r in roles:
            self.write(os.path.join(root, "bots", "c1", r), "SECRET-ROLE-TOKEN")
        os.environ["AIMOST_CONFIG_DIR"] = root
        os.environ["AIPB_AIMOST"] = self.aimost_path

    def test_the_login_is_the_owner_prefix_and_the_role_name_and_no_token_is_in_the_answer(self):
        self.conf()
        got = bridge.bot_logins({})
        self.assertEqual(got, {"devops": "alice-devops", "alice-agents": "alice-agents", "builder": "alice-builder"})
        self.assertNotIn("SECRET", repr(got))

    def test_a_role_file_that_is_no_login_is_not_a_bot(self):
        self.conf(roles=("devops", "Upper", "two words", ".hidden"))
        self.assertEqual(bridge.bot_logins({}), {"devops": "alice-devops"})

    def test_no_bridge_no_directory_no_owner_are_none(self):
        self.assertIsNone(bridge.bot_logins({}))  # AIPB_AIMOST=- in the isolated world
        self.conf()
        self.assertIsNone(bridge.bot_logins({"playbook": {"bridge": False}}))
        os.remove(os.path.join(os.environ["AIMOST_CONFIG_DIR"], "default"))
        self.assertIsNone(bridge.bot_logins({}))

    def test_a_connection_without_a_usable_owner_is_none(self):
        self.conf(owner="Bad Owner")
        self.assertIsNone(bridge.bot_logins({}))

    def test_a_default_that_climbs_out_of_the_directory_is_none(self):
        self.conf(default="../x")
        root = os.environ["AIMOST_CONFIG_DIR"]
        os.makedirs(os.path.join(root, "x"))  # bots/../x and connections/../x.env exist: only the name check refuses
        self.write(os.path.join(root, "x", "devops"), "t")
        self.write(os.path.join(root, "x.env"), "OWNER=alice\n")
        self.assertIsNone(bridge.bot_logins({}))


class Shown(unittest.TestCase):
    def shown(self, who, cfg=None, logins=LOGINS):
        with fake(logins):
            return plan_cards.who_shown(cfg or {}, who)

    def test_a_role_is_its_bots_login(self):
        self.assertEqual(self.shown("devops-2"), "@alice-devops-2")

    def test_several_performers_keep_their_order(self):
        self.assertEqual(self.shown("builder, devops"), "@alice-builder, @alice-devops")

    def test_a_name_with_no_bot_says_so(self):
        self.assertEqual(self.shown("carol-box"), "carol-box (no bot)")

    def test_a_person_of_the_config_stays_as_written(self):
        self.assertEqual(self.shown("dave", {"playbook": {"people": ["dave"]}}), "dave")

    def test_a_login_stays_a_login(self):
        self.assertEqual(self.shown("alice-devops"), "@alice-devops")
        self.assertEqual(self.shown("@alice-devops"), "@alice-devops")

    def test_a_registry_that_cannot_be_read_leaves_the_name_with_no_note(self):
        self.assertEqual(self.shown("devops", logins=None), "devops")

    def test_a_hostile_name_mentions_no_one(self):
        for who in ("devops @mallory", "@mallory", "x, @mallory", "devops\n@mallory", "devops-evil"):
            with fake():
                out = plan_cards.who_shown({}, who, esc=plan_md.escape)
            self.assertNotRegex(out, r"@mallory", who)

    def test_only_a_name_that_is_exactly_a_known_bot_is_a_mention(self):
        with fake():
            out = plan_cards.who_shown({}, "devops, @mallory, alice-builder", esc=plan_md.escape)
        self.assertEqual(out.replace("\u200b", ""), "@alice-devops, \\@mallory, @alice-builder".replace("\\@", "@"))
        self.assertEqual(out.count("@"), 3)
        self.assertEqual([m for m in out.split(", ") if m.startswith("@") and "\u200b" not in m], ["@alice-devops", "@alice-builder"])

    def test_the_escape_is_applied_to_what_is_no_bot(self):
        with fake():
            out = plan_cards.who_shown({}, "a*b @c", esc=plan_md.escape)
        self.assertEqual(out, plan_md.escape("a*b @c") + " (no bot)")
        self.assertNotIn("@c", out)


class InThePost(unittest.TestCase):
    def post(self, **fields):
        with fake():
            return "\n\n".join(plan_md.text({}, "nosuch", one_step_plan(**fields)))

    def test_the_step_header_names_the_bot(self):
        self.assertIn("— @alice-builder**", self.post())

    def test_an_actor_with_no_bot_is_marked(self):
        self.assertIn("— tool-x (no bot)**", self.post(who="tool-x"))

    def test_the_plan_itself_is_not_changed(self):
        plan = one_step_plan()
        with fake():
            plan_md.text({}, "nosuch", plan)
        self.assertEqual(plan["steps"][0]["who"], "builder")

    def test_without_a_registry_the_post_is_as_before(self):
        with fake(None):
            post = "\n\n".join(plan_md.text({}, "nosuch", one_step_plan()))
        self.assertIn("— builder**", post)
        self.assertNotIn("no bot", post)


if __name__ == "__main__":
    unittest.main()
