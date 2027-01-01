"""Actors are shown to a person by the chat login of their bot (Decisions 34 and 103): the plain login of a bot (never a mention —
a mention of a bot by a foreign bot makes the handler's guard mark that turn read-only), or the name and "(no bot)". The agreed text,
its digest and the plan are not touched; only a person's name may ever become a mention (on the plugin side)."""

import os
import unittest
import contextlib
from unittest import mock

from aipb import bridge, plan_cards, plan_md
from helpers import Isolated
from test_plan_md import one_step_plan

LOGINS = {"devops": "alice-devops", "devops-2": "alice-devops-2", "builder": "alice-builder"}


def fake(logins=LOGINS, exist=None):
    """The registry names `logins`; the chat knows them (`exist`, default: all of them) as bots."""
    known = set((logins or {}).values()) if exist is None else set(exist)
    stack = contextlib.ExitStack()
    stack.enter_context(mock.patch.object(bridge, "bot_logins", lambda cfg: logins))
    stack.enter_context(mock.patch.object(bridge, "login_exists", lambda cfg, l: l in known))
    return stack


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

    def test_the_files_are_read_once_per_process(self):
        self.conf()
        first = bridge.bot_logins({})
        os.remove(os.path.join(os.environ["AIMOST_CONFIG_DIR"], "default"))
        self.assertEqual(bridge.bot_logins({}), first)

    def test_a_role_file_that_is_no_login_is_not_a_bot(self):
        self.conf(roles=("devops", "Upper", "two words", ".hidden"))
        self.assertEqual(bridge.bot_logins({}), {"devops": "alice-devops"})

    def test_no_bridge_no_directory_no_owner_are_none(self):
        self.assertIsNone(bridge.bot_logins({}))  # AIPB_AIMOST=- in the isolated world
        self.conf()
        self.assertIsNone(bridge.bot_logins({"playbook": {"bridge": False}}))
        os.remove(os.path.join(os.environ["AIMOST_CONFIG_DIR"], "default"))
        bridge.reset_notes()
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


class Shown(Isolated):
    def shown(self, who, cfg=None, logins=LOGINS):
        with fake(logins):
            return plan_cards.who_shown(cfg or {}, who)

    def test_a_role_is_its_bots_login(self):
        self.assertEqual(self.shown("devops-2"), "alice-devops-2")

    def test_several_performers_keep_their_order(self):
        self.assertEqual(self.shown("builder, devops"), "alice-builder, alice-devops")

    def test_a_name_with_no_bot_says_so(self):
        self.assertEqual(self.shown("carol-box"), "carol-box (no bot)")

    def test_a_person_of_the_config_stays_as_written(self):
        self.assertEqual(self.shown("dave", {"playbook": {"people": ["dave"]}}), "dave")

    def test_a_login_stays_a_login(self):
        self.assertEqual(self.shown("alice-devops"), "alice-devops")
        self.assertEqual(self.shown("@alice-devops"), "alice-devops")

    def test_a_registry_that_cannot_be_read_leaves_the_name_with_no_note(self):
        self.assertEqual(self.shown("devops", logins=None), "devops")

    def test_a_login_wins_over_a_role_and_a_role_over_a_person(self):
        logins = {"devops": "alice-devops", "alice-devops": "alice-alice-devops", "dave": "alice-dave"}
        cfg = {"playbook": {"people": ["dave"]}}
        self.assertEqual(self.shown("alice-devops", cfg, logins), "alice-devops")  # exactly a login
        self.assertEqual(self.shown("dave", cfg, logins), "alice-dave")             # a role before a person
        self.assertEqual(self.shown("erin", cfg, logins), "erin (no bot)")

    def test_names_are_stripped_once_and_alike(self):
        self.assertEqual(self.shown(" devops "), "alice-devops")
        self.assertEqual(self.shown(" devops ,  builder"), "alice-devops, alice-builder")

    def test_a_case_that_differs_is_no_role(self):
        self.assertEqual(self.shown("Devops"), "Devops (no bot)")

    def test_only_the_registry_of_this_owner_is_used(self):
        # the plan's deployer may be another owner's bot: nothing is guessed beyond this owner's own prefix
        self.assertEqual(self.shown("deployer", logins={"deployer": "alice-deployer"}), "alice-deployer")

    def test_a_name_that_is_neither_login_nor_role_stays_as_written_without_the_note(self):
        with fake():
            self.assertEqual(plan_cards.who_shown({}, "carol", note=False), "carol")
            self.assertEqual(plan_cards.who_shown({}, "devops", note=False), "alice-devops")
            self.assertEqual(plan_cards.who_shown({}, "@mallory", note=False), "@\u200bmallory")
            self.assertEqual(plan_cards.who_shown({}, "", note=False), "")

    def test_the_plain_mode_asks_no_registry(self):
        with fake(), plan_cards.plain_actors():
            self.assertEqual(plan_cards.who_shown({}, "devops"), "devops")
        with fake():
            self.assertEqual(plan_cards.who_shown({}, "devops"), "alice-devops")

    def test_a_hostile_name_is_defused_in_every_branch_with_no_caller_help(self):
        for who in ("x @mallory", "@mallory", "evil, @mallory", "devops\n@mallory"):
            for logins in (LOGINS, None):
                out = self.shown(who, logins=logins)
                self.assertNotIn("@mallory", out, (who, logins))
        with fake():
            self.assertNotIn("@mallory", plan_cards.who_shown({"playbook": {"people": ["@mallory"]}}, "@mallory"))

    def test_a_hostile_name_is_defused_in_the_thread_head(self):
        from aipb import plan_handover
        with fake():
            line = plan_handover.step_line({"num": "a", "who": "x @mallory", "what": "w"}, {})
        self.assertNotIn("@mallory", line)
        self.assertIn("(no bot)", line)

    def test_a_hostile_name_is_defused_when_no_registry_can_be_read(self):
        with fake(None):
            self.assertNotIn("@mallory", plan_cards.who_shown({}, "x @mallory"))

    def test_a_hostile_name_mentions_no_one(self):
        for who in ("devops @mallory", "@mallory", "x, @mallory", "devops\n@mallory", "devops-evil"):
            with fake():
                out = plan_cards.who_shown({}, who, esc=plan_md.escape)
            self.assertNotRegex(out, r"@mallory", who)

    def test_a_known_bot_is_named_plainly_and_never_mentioned(self):
        with fake():
            out = plan_cards.who_shown({}, "devops, @mallory, alice-builder", esc=plan_md.escape)
        self.assertEqual(out.replace("\u200b", ""), "alice-devops, @mallory (no bot), alice-builder")
        self.assertEqual([m for m in out.split(", ") if m.startswith("@") and "\u200b" not in m], [])
        self.assertNotIn("@alice-devops", out)
        self.assertNotIn("@alice-builder", out)

    def test_the_escape_is_applied_to_what_is_no_bot(self):
        with fake():
            out = plan_cards.who_shown({}, "a*b @c", esc=plan_md.escape)
        self.assertEqual(out, plan_md.escape("a*b @c") + " (no bot)")
        self.assertNotIn("@c", out)


class TheHash(Isolated):
    def test_the_digest_and_the_shared_hash_do_not_depend_on_the_bots(self):
        plan = one_step_plan()
        with fake({}):
            bare = plan_md.text({}, "n", plan)
        with fake(), plan_cards.plain_actors():
            plain = plan_md.text({}, "n", plan)
        with fake():
            shown = plan_md.text({}, "n", plan)
        self.assertIn("(no bot)", bare[0])
        self.assertNotIn("(no bot)", plain[0])
        self.assertNotEqual(shown, plain)          # the posts differ with the bots ...
        self.assertEqual(plan["steps"][0]["who"], "builder")
        import hashlib
        digest = lambda p: hashlib.sha256(repr(p["steps"]).encode()).hexdigest()
        before = digest(plan)
        with fake():
            plan_md.text({}, "n", plan)
        self.assertEqual(digest(plan), before)     # ... the plan, and so its digest, does not


class InThePost(Isolated):
    def post(self, **fields):
        with fake():
            return "\n\n".join(plan_md.text({}, "nosuch", one_step_plan(**fields)))

    def test_the_step_header_names_the_bot(self):
        self.assertIn("— alice-builder**", self.post())
        self.assertNotIn("@alice-builder", self.post())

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



class TheChatKnowsTheBot(Isolated):
    """A login guessed from the registry is mentioned only when the chat knows it as a bot (a bot of a role can be named without
    the owner's prefix, and a post that mentions an unknown login is refused)."""

    def shown(self, name, logins, exist):
        with fake(logins, exist):
            return plan_cards.who_shown({}, name)

    def test_a_guessed_login_the_chat_does_not_know_is_not_mentioned_but_the_bare_role_is(self):
        self.assertEqual(self.shown("deployer", {"deployer": "alice-deployer"}, ["deployer"]), "deployer")

    def test_a_role_the_chat_knows_under_neither_name_is_shown_as_having_no_bot(self):
        self.assertEqual(self.shown("deployer", {"deployer": "alice-deployer"}, []), "deployer (no bot)")

    def test_a_login_that_cannot_be_asked_leaves_the_plain_name(self):
        with mock.patch.object(bridge, "bot_logins", lambda cfg: {"deployer": "alice-deployer"}), \
                mock.patch.object(bridge, "login_exists", lambda cfg, l: None):
            self.assertEqual(plan_cards.who_shown({}, "deployer"), "deployer")

    def test_a_person_whose_role_bot_the_chat_does_not_know_is_not_told_to_have_no_bot(self):
        cfg = {"playbook": {"people": ["deployer"]}}
        with fake({"deployer": "alice-deployer"}, []):
            self.assertEqual(plan_cards.who_shown(cfg, "deployer"), "deployer")

    def test_a_curator_line_does_not_mark_an_unknown_bot(self):
        with fake({"deployer": "alice-deployer"}, []):
            self.assertEqual(plan_cards.who_shown({}, "deployer", note=False), "deployer")

    def test_a_login_the_chat_does_not_know_is_defused_even_when_written_with_its_at_sign(self):
        with fake({"deployer": "alice-deployer"}, []):
            self.assertEqual(plan_cards.who_shown({}, "@alice-deployer"), "@\u200balice-deployer (no bot)")

    def test_an_at_name_outside_the_registry_is_never_a_mention_even_if_the_chat_knows_it(self):
        with fake({"deployer": "alice-deployer"}, ["alice-deployer", "stranger"]):
            self.assertEqual(plan_cards.who_shown({}, "@stranger"), "@\u200bstranger (no bot)")

class LoginExists(Isolated):
    """`bridge.login_exists` asks `aimost who` as the role it posts as, reads only the exact row of a bot, and tells a chat that did
    not answer from a login that is not a bot."""

    def ask(self, login, out="", err="", rc=0):
        calls = []

        def fake_run(args, timeout=20, text=None, env=None, exe=""):
            calls.append((args, env))
            return mock.Mock(returncode=rc, stdout=out, stderr=err)

        bridge.reset_notes()
        with mock.patch.object(bridge, "path", lambda cfg: "/x/aimost"), mock.patch.object(bridge, "run", fake_run):
            got = bridge.login_exists({}, login)
        return got, calls

    BOT = "chat (c1):\n  @deployer                 Deploy Er (dep) [bot]\n"

    def test_it_asks_with_the_environment_of_the_role_that_posts(self):
        os.environ.pop("AIMOST_ROLE", None)
        got, calls = self.ask("deployer", self.BOT)
        self.assertTrue(got)
        self.assertEqual(calls[0][0], ["who", "deployer"])
        self.assertEqual(calls[0][1].get("AIMOST_ROLE"), "ai-playbooks")

    def test_a_bot_row_with_no_name_is_a_bot(self):
        self.assertTrue(self.ask("deployer", "chat (c1):\n  @deployer                  [bot]\n")[0])

    def test_a_bot_row_with_a_directory_tag_is_a_bot(self):
        self.assertTrue(self.ask("deployer", "chat (c1):\n  @deployer                 Dep [bot] [login from a directory]\n")[0])

    def test_a_person_whose_nickname_says_bot_is_not_a_bot(self):
        self.assertFalse(self.ask("deployer", "chat (c1):\n  @deployer                 Dep Er ([bot])\n")[0])
        self.assertFalse(self.ask("deployer", "chat (c1):\n  @deployer                 [bot] Er\n")[0])
        self.assertFalse(self.ask("deployer", "chat (c1):\n  @deployer                 Dep ([x) [bot]\n")[0])

    def test_another_login_that_the_search_found_is_not_this_one(self):
        self.assertFalse(self.ask("deployer", "chat (c1):\n  @alice-deployer           Dep [bot]\n")[0])

    def test_a_chat_that_did_not_answer_is_not_a_missing_bot(self):
        got, _ = self.ask("deployer", "chat (c1):\n  —\n", "aimost who: chat did not answer: timed out\n")
        self.assertIsNone(got)

    def test_a_chat_that_answered_with_nobody_is_a_missing_bot(self):
        self.assertFalse(self.ask("deployer", "chat (c1):\n  —\n")[0])

    def test_no_answer_lines_at_all_is_not_a_missing_bot(self):
        self.assertIsNone(self.ask("deployer", "")[0])

    def test_both_logins_in_the_chat_the_bare_role_wins_as_on_the_plugin_side(self):
        known = {"deployer", "alice-deployer"}
        with mock.patch.object(bridge, "bot_logins", lambda cfg: {"deployer": "alice-deployer"}), \
                mock.patch.object(bridge, "login_exists", lambda cfg, l: l in known):
            self.assertEqual(plan_cards.who_shown({}, "deployer"), "deployer")


class SharedVectors(Isolated):
    """tests/vectors/actors.json: the same names, accounts and bots give the same shown text here and in the plugin
    (mattermost-plugin/server/actors_test.go). `roles` are the files of the registry (aipb's only source), `bots` the bot accounts of
    the chat, `persons` the people (for aipb the names of `playbook.people`, for the plugin the person accounts)."""

    def test_vectors(self):
        import json
        root = os.path.dirname(os.path.dirname(os.path.realpath(__file__)))
        with open(os.path.join(root, "tests", "vectors", "actors.json"), encoding="utf-8") as f:
            vectors = json.load(f)
        self.assertGreaterEqual(len(vectors), 15)
        for v in vectors:
            self.assertEqual(v["sep"], ", ", v["name"])
            logins = {r: "%s-%s" % (v["owner"], r) for r in v["roles"]}
            with fake(logins, v["bots"]):
                got = plan_cards.who_shown({"playbook": {"people": v["persons"]}}, v["who"])
            self.assertEqual(got, v.get("shown_aipb", v["shown"]), v["name"])  # aipb cannot know the accounts of the server: a person stays as written


class Reminders(Isolated):
    """A reminder of a card addressed to a bot names it plainly and mentions no bot (Decision 103); a person stays a mention;
    a name the tool cannot prove is not a bot stays plain with no at-sign."""

    def test_a_bot_in_a_reminder_is_named_plainly_and_a_person_is_mentioned(self):
        from aipb import plan_cards
        plan = {"steps": [{"num": "0100-a", "who": "devops", "say": "do"}]}
        known = {"devops": "alice-devops", "carol": "alice-carol"}
        with mock.patch.object(bridge, "bot_logins", lambda cfg: known), \
                mock.patch.object(bridge, "login_exists", lambda cfg, l: l == "alice-devops"):
            step = plan_cards._text({}, "p", "step:0100-a", {"to": ["devops"], "asked": 0.0}, plan, 7200.0)
            agree = plan_cards._text({}, "p", "agree", {"to": ["carol", "alice-builder"], "asked": 0.0}, plan, 7200.0)
            self.assertIn("waits for alice-devops", step)
            self.assertNotIn("@alice-devops", step)
            self.assertIn("@carol", agree)  # the chat answered it is no bot: a person's mention stays
            self.assertIn("alice-builder", agree)
            self.assertNotIn("@alice-builder", agree)

    def test_a_name_the_tool_cannot_prove_is_not_a_bot_is_plain_with_no_at_sign(self):
        from aipb import plan_cards
        known = {"devops": "alice-devops"}
        # the chat did not answer for the bot candidate: plain name, no @ (plain roles and logins alike)
        silent = lambda cfg, l: None
        with mock.patch.object(bridge, "bot_logins", lambda cfg: known), mock.patch.object(bridge, "login_exists", silent):
            self.assertEqual(plan_cards.at_name({}, "devops"), "devops")
            self.assertEqual(plan_cards.at_name({}, "alice-devops"), "alice-devops")
        # the registry cannot be read: plain harmless name, no @
        with mock.patch.object(bridge, "bot_logins", lambda cfg: None):
            self.assertEqual(plan_cards.at_name({}, "carol"), "carol")
            self.assertEqual(plan_cards.at_name({}, "@x@y"), "x@\u200by")
        # the chat knows the candidate is no bot: a mention, one leading at-sign alive, inner at-signs defused
        with mock.patch.object(bridge, "bot_logins", lambda cfg: {"ca@rol": "ca@rol"}), \
                mock.patch.object(bridge, "login_exists", lambda cfg, l: False):
            self.assertEqual(plan_cards.at_name({}, "ca@rol"), "@ca@\u200brol")


if __name__ == "__main__":
    unittest.main()
