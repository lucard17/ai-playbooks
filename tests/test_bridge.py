"""The one door to ai-most: what `aimost inbox known` says before the agreement, the identity of posts, own name."""

import io
import json
import os
import unittest
from contextlib import redirect_stderr, redirect_stdout

from helpers import Isolated

from aipb import bridge, cli, hooks
from aipb import plan as cli_plan
from aipb import plan_store as ps
from test_plan import EXAMPLE, PlanWorld, SIDS, pb

ACTORS = ("builder", "ai-most", "devops")


def role(wakes=True, relaunch="on", **kw):
    return dict({"inbox": True, "in_registry": True, "relaunch": relaunch, "adapter": "claude", "has_resume_session": True,
                 "wakes_closed": wakes}, **kw)


class Known(PlanWorld):
    """`aimost inbox known <role>... --json`: exit 0 all wake when closed, 1 not all, 2 call error; or no such command."""

    def setUp(self):
        super().setUp()
        self.config({"playbook": {"actors": []}}, user=True)  # nothing is known but what ai-most says

    def all_wake(self):
        return {a: role() for a in ACTORS}

    def check(self):
        rc, out, err = pb("check", "delivery")  # the watchdog's warnings of a step with no within: (D83) are not what these tests are about
        return rc, out, "".join(l + "\n" for l in err.splitlines() if "has no within:" not in l)

    def test_exit_0_every_actor_wakes_closed_no_warning(self):
        self.aimost(known=self.all_wake())
        rc, out, err = self.check()
        self.assertEqual(rc, 0, err)
        self.assertNotIn("warning", err)
        self.assertIn("inbox known", self.queries())

    def test_exit_1_one_actor_does_not_wake_closed_passes_with_a_warning_for_it(self):
        known = self.all_wake()
        known["devops"] = role(wakes=False, relaunch="warn")
        self.aimost(known=known)
        rc, out, err = self.check()
        self.assertEqual(rc, 0, err)  # the plan can still be agreed
        warns = [l for l in err.splitlines() if "warning" in l]
        self.assertEqual(len(warns), 1, err)
        self.assertIn("devops will not be woken when closed: relaunch=warn", warns[0])
        self.assertIn("`aimost wake add devops --relaunch on`", warns[0])

    def test_the_text_of_ai_most_is_copied_when_it_gives_one(self):
        known = self.all_wake()
        known["ai-most"] = role(wakes=False, text="ai-most has no session to resume — start it once")
        self.aimost(known=known)
        _, _, err = self.check()
        self.assertIn("ai-most has no session to resume — start it once", err)
        self.assertNotIn("will not be woken when closed", err)

    def test_an_actor_with_no_inbox_and_not_in_the_registry_fails_the_check(self):
        known = self.all_wake()
        known["builder"] = {"inbox": False, "in_registry": False, "relaunch": "off", "wakes_closed": False}
        self.aimost(known=known)
        rc, _, err = self.check()
        self.assertEqual(rc, 1)
        self.assertIn("unknown actor 'builder'", err)
        self.assertIn("playbook.people", err)

    def test_an_inbox_alone_or_the_registry_alone_is_enough_to_exist(self):
        known = self.all_wake()
        known["builder"] = dict(role(wakes=False), in_registry=False)
        known["ai-most"] = dict(role(wakes=False), inbox=False)
        self.aimost(known=known)
        rc, _, err = self.check()
        self.assertEqual(rc, 0, err)

    def test_exit_2_a_call_error_is_one_warning_never_a_failure(self):
        self.aimost(known="error")
        rc, out, err = self.check()
        self.assertEqual(rc, 0, err)
        self.assertEqual(err.count("ai-most cannot tell whether actors can be woken"), 1, err)

    def test_a_missing_subcommand_is_one_warning_never_a_failure(self):
        self.aimost(known=None)
        rc, out, err = self.check()
        self.assertEqual(rc, 0, err)
        self.assertEqual(err.count("ai-most cannot tell whether actors can be woken"), 1, err)
        self.assertIn("warning", err)
        self.assertEqual(self.queries().count("inbox known"), 1, "one question for all the actors")

    def test_a_placeholder_is_never_an_actor_even_when_ai_most_cannot_tell(self):
        for conf in ({"known": None}, {"known": "error"}):
            self.aimost(**conf)
            pb("new", "tmpl")
            rc, _, err = pb("check", "tmpl")
            self.assertEqual(rc, 1, err)
            self.assertIn("unknown actor '<session or role>'", err)
            os.remove(ps.path("tmpl", "plan.md"))

    def test_no_aimost_at_all_is_silent_here(self):
        os.environ["AIPB_AIMOST"] = "-"
        rc, _, err = self.check()
        self.assertEqual((rc, err), (0, ""))

    def test_the_warning_reaches_the_person_before_they_agree(self):
        known = self.all_wake()
        known["devops"] = role(wakes=False, relaunch="warn")
        self.aimost(known=known)
        _, _, err = pb("show", "delivery")  # what the session shows the person
        self.assertIn("devops will not be woken when closed", err)
        self.assertEqual(pb("ask", "delivery")[0], 0)  # the chat button carries it in the question
        self.assertIn("Heads-up: devops will not be woken when closed", self.sent())
        ps.write("delivery", EXAMPLE + "\n")  # a new text: not agreed any more
        pb("show", "delivery", "--full")  # the person reads the new text in full
        out = cli_plan.handle_prompt({"session_id": "h", "prompt": "/playbook agree delivery", "cwd": self.project})
        self.assertIn("Heads-up: devops will not be woken when closed", out)

    def test_an_actor_ai_most_does_not_know_fails_even_when_configured_or_a_role_file(self):
        self.config({"playbook": {"actors": list(ACTORS)}}, user=True)  # keys of an older version are not consulted
        self.write(os.path.join(self.project, ".claude", "agents", "builder.md"), "---\nname: builder\n---\n")
        known = self.all_wake()
        known["builder"] = {"inbox": False, "in_registry": False, "wakes_closed": False}
        self.aimost(known=known)
        rc, _, err = self.check()
        self.assertEqual(rc, 1)
        self.assertIn("unknown actor 'builder'", err)

    def test_a_person_is_not_asked_about(self):
        self.aimost(known=self.all_wake())
        self.check()
        self.assertNotIn("alice", self.queries())

    def test_a_role_missing_from_the_answer_is_cannot_tell_never_known(self):
        known = self.all_wake()
        del known["devops"]  # the fake answers for it with "no such role"; drop it from the answer itself instead
        self.aimost(known=known, omit=["devops"])
        rc, _, err = self.check()
        self.assertEqual(rc, 0, err)
        self.assertEqual(err.count("ai-most cannot tell whether actors can be woken"), 1, err)
        self.assertIsNone(known_of(self, "devops"))

    def test_the_answer_may_be_an_array_an_object_keyed_by_role_or_lines(self):
        known = self.all_wake()
        known["devops"] = role(wakes=False, relaunch="warn")
        for shape in ("list", "keyed", "roles", "lines"):
            self.aimost(known=known, shape=shape)
            bridge.reset_notes()
            rc, _, err = self.check()
            self.assertEqual(rc, 0, (shape, err))
            self.assertIn("devops will not be woken", err, shape)
            self.assertNotIn("cannot tell", err, shape)

    def test_an_entry_without_a_role_field_is_not_an_answer(self):
        for shape in ("list", "lines"):
            self.aimost(known=self.all_wake(), shape=shape, no_role_field=True)
            bridge.reset_notes()
            rc, _, err = self.check()
            self.assertEqual(rc, 0, err)
            self.assertIn("cannot tell", err, shape)

    def test_the_exact_answer_of_ai_most_is_understood(self):
        # `aimost inbox known tesla-x ghost-x --json` of ai-most main: one array, an object per role in argument order
        answer = ('[{"role": "tesla-x", "inbox": true, "in_registry": true, "relaunch": "on", "adapter": "claude", '
                  '"has_resume_session": true, "wakes_closed": true}, {"role": "ghost-x", "inbox": false, '
                  '"in_registry": false, "relaunch": null, "adapter": "claude", "has_resume_session": false, '
                  '"wakes_closed": false}, {"role": "sleepy", "inbox": true, "in_registry": true, "relaunch": "warn", '
                  '"adapter": "claude", "has_resume_session": null, "wakes_closed": false}]')
        got = {r["role"]: r for r in bridge._parse(answer).values()}
        self.assertEqual(list(got), ["tesla-x", "ghost-x", "sleepy"])
        r = {n: bridge.Role(n, d) for n, d in bridge._parse(answer).items()}
        self.assertEqual((r["tesla-x"].exists, r["tesla-x"].wakes_closed), (True, True))
        self.assertEqual((r["ghost-x"].exists, r["ghost-x"].wakes_closed), (False, False))
        self.assertIn("relaunch=warn", r["sleepy"].text)
        self.assertNotIn("no session", r["sleepy"].text)  # null is "could not say", not "none"

    def test_the_text_names_why_and_the_command(self):
        self.assertEqual(bridge.Role("a", {"inbox": True, "in_registry": True, "relaunch": "warn", "has_resume_session": True}).text,
                         "a will not be woken when closed: relaunch=warn — `aimost wake add a --relaunch on`")
        self.assertIn("no session to resume", bridge.Role("a", {"inbox": True, "in_registry": True, "relaunch": "on",
                                                                  "has_resume_session": False}).text)
        self.assertIn("not in the registry", bridge.Role("a", {"inbox": True, "in_registry": False, "relaunch": None}).text)

    def test_a_name_ai_most_refuses_as_a_role_fails_that_actor_not_cannot_tell(self):
        self.aimost(known=self.all_wake(), invalid=["devops"])
        rc, _, err = self.check()
        self.assertEqual(rc, 1)
        self.assertIn("unknown actor 'devops'", err)
        self.assertNotIn("cannot tell", err)
        self.assertEqual(self.queries().count("inbox known"), 2, "asked again without the refused name")

    def test_a_refusal_is_not_a_missing_subcommand(self):
        self.aimost(known=None)  # `invalid choice` is exit 2 as well, but it names no role
        rc, _, err = self.check()
        self.assertEqual(rc, 0, err)
        self.assertIn("cannot tell", err)

    def test_roles_returns_what_the_json_says(self):
        self.aimost(known={"a": role(wakes=False, relaunch="warn"), "b": role()})
        got = bridge.roles({}, ["a", "b", "c"])
        self.assertEqual((got["a"].wakes_closed, got["a"].relaunch, got["b"].wakes_closed), (False, "warn", True))
        self.assertFalse(got["c"].exists)


def known_of(world, name):
    got = bridge.roles({}, [name])
    return (got or {}).get(name)


class Identity(PlanWorld):
    def test_own_name_comes_from_aimost_first(self):
        self.aimost(names={SIDS["builder"]: "from-aimost"})
        os.environ["CLAUDE_CODE_SESSION_ID"] = SIDS["builder"]  # its transcript title says builder
        self.assertEqual(cli_plan.caller()[0], "from-aimost")
        self.assertIn("inbox name %s" % SIDS["builder"], self.queries())

    def test_bridge_off_asks_aimost_nothing(self):
        self.aimost(names={SIDS["builder"]: "from-aimost"})
        self.config({"playbook": {"bridge": False}}, user=True)
        os.environ["CLAUDE_CODE_SESSION_ID"] = SIDS["builder"]
        self.assertEqual(cli_plan.caller()[0], "builder")
        self.assertEqual(self.queries(), "")

    def test_the_transcript_title_is_the_fallback(self):
        self.aimost(names={})  # aimost does not know the session
        os.environ["CLAUDE_CODE_SESSION_ID"] = SIDS["builder"]
        self.assertEqual(cli_plan.caller()[0], "builder")
        os.environ["AIPB_AIMOST"] = "-"
        self.assertEqual(cli_plan.caller()[0], "builder")

    def test_a_failed_name_query_is_not_a_name(self):
        self.aimost(names={}, noisy=True)  # exit 1 with a line of text
        os.environ["CLAUDE_CODE_SESSION_ID"] = SIDS["builder"]
        self.assertEqual(cli_plan.caller()[0], "builder")  # the transcript's title, not "error: no such session"

    def test_no_session_no_name(self):
        self.assertEqual(cli_plan.caller(), ("", "", ""))

    def test_the_role_of_a_copy_is_the_agent_of_the_claude_above(self):
        self.as_("worker-7")
        self.assertEqual(cli_plan.caller(), ("worker-7", "devops", SIDS["worker-7"]))
        self.as_("builder")
        self.assertEqual(cli_plan.caller()[1], "")

    def roles_of_posts(self):
        return [json.loads(l)["AIMOST_ROLE"] for l in self.read(os.path.join(self.tmp, "envs")).splitlines()]

    def test_a_post_from_no_session_is_made_as_the_service_role(self):
        self.aimost(0)
        bridge.post({}, "text", thread="t1", why="a test of the post")
        self.assertEqual(self.roles_of_posts(), ["ai-playbooks"])
        self.config({"playbook": {"bot": "pb-bot"}}, user=True)
        from aipb import config
        bridge.post(config.load(), "text", thread="t1", why="a test of the post")
        self.assertEqual(self.roles_of_posts()[-1], "pb-bot")

    def test_a_post_from_a_session_is_its_own(self):
        self.aimost(0, names={SIDS["builder"]: "builder"})
        os.environ["CLAUDE_CODE_SESSION_ID"] = SIDS["builder"]
        bridge.post({}, "text", thread="t1", why="a test of the post")
        self.assertEqual(self.roles_of_posts(), [None])  # left to aimost: it names the role itself

    def test_an_explicit_role_is_kept(self):
        self.aimost(0)
        os.environ["AIMOST_ROLE"] = "mine"
        bridge.post({}, "text", thread="t1", why="a test of the post")
        self.assertEqual(self.roles_of_posts(), ["mine"])

    def test_the_post_forms(self):
        self.aimost(0)
        bridge.post({}, "a", thread="t1", why="a test of the post")
        self.assertIsNone(bridge.post({}, "b", why="a test of the post"))  # neither a thread nor a new thread: never a direct message
        bridge.post({}, "c", new_thread=True, why="a test of the post")
        self.assertEqual(self.sent().splitlines(), ["post --thread t1 a", "post --new-thread c"])


    def test_a_new_thread_opens_in_the_plans_channel(self):
        self.aimost(0)
        bridge.post({"playbook": {"channel": "~playbooks"}}, "c", new_thread=True, why="a test of the post")
        bridge.post({"playbook": {"channel": "playbooks"}}, "d", thread="t1", why="a test of the post")
        bridge.post({"playbook": {"channel": "bad name; rm"}}, "e", new_thread=True, why="a test of the post")
        self.assertEqual(self.sent().splitlines(),
                         ["post --channel playbooks --new-thread c", "post --thread t1 d", "post --new-thread e"])

    def test_the_channel_name_may_be_written_as_the_screen_shows_it(self):
        self.assertEqual(bridge.plan_channel({"playbook": {"channel": " ~Playbooks "}}), "playbooks")
        self.assertEqual(bridge.plan_channel({"playbook": {"channel": "Play books"}}), "")

    def test_a_channel_that_does_not_take_the_thread_falls_back_to_the_direct_message(self):
        import subprocess
        from unittest import mock
        self.aimost(0)
        calls = []

        def run(args, **kw):
            if args[:2] == ["post", "--help"]:
                return subprocess.CompletedProcess(args, 0, stdout='[--why "<reason>"]', stderr="")
            calls.append(args)
            code = 3 if "--channel" in args else 0  # ai-most: a relay (3), a bot outside the channel (8), no channel (2)
            return subprocess.CompletedProcess(args, code, stdout="posted abcdefghijklmnopqrstuvwxyz", stderr="")

        with mock.patch.object(bridge, "run", run):
            out = bridge.post({"playbook": {"channel": "playbooks"}}, "c", new_thread=True, why="a test of the post")
        self.assertEqual(out.returncode, 0)
        self.assertEqual([c[:4] for c in calls], [["post", "--channel", "playbooks", "--new-thread"], ["post", "--new-thread", "--why", "a test of the post"]])

    def test_a_failure_that_may_have_posted_is_not_retried(self):
        import subprocess
        from unittest import mock
        self.aimost(0)
        for answer in (1, None):  # the server answered late (exit 1) or the call timed out (None): the thread may exist
            calls = []

            def run(args, **kw):
                if args[:2] == ["post", "--help"]:
                    return subprocess.CompletedProcess(args, 0, stdout='[--why "<reason>"]', stderr="")
                calls.append(args)
                return None if answer is None else subprocess.CompletedProcess(args, answer, stdout="", stderr="no answer")

            with mock.patch.object(bridge, "run", run):
                bridge.post({"playbook": {"channel": "playbooks"}}, "c", new_thread=True, why="a test of the post")
            self.assertEqual(len(calls), 1, answer)


class Surface(Isolated):
    def test_the_hook_answers_the_persons_command_only(self):
        import sys
        self.config({"playbook": {"people": ["alice"], "actors": list(ACTORS)}}, user=True)
        ps.write("delivery", EXAMPLE)
        run = lambda prompt: self.hook({"session_id": "h", "prompt": prompt, "cwd": self.project})
        out = run("/playbook agree delivery digest " + cli_plan.load("delivery")[2][:12])  # D79: nothing was shown here
        ctx = json.loads(out)["hookSpecificOutput"]
        self.assertEqual(ctx["hookEventName"], "UserPromptSubmit")
        self.assertIn("⚙️ /playbook agree: agreed delivery", ctx["additionalContext"])
        self.assertEqual(run("hello"), "")
        self.assertEqual(run("/playbook free"), "")

    def hook(self, data):
        import sys
        old, sys.stdin = sys.stdin, io.StringIO(json.dumps(data))
        buf = io.StringIO()
        try:
            with redirect_stdout(buf):
                self.assertEqual(hooks.main(["prompt"]), 0)
        finally:
            sys.stdin = old
        return buf.getvalue().strip()

    def test_the_hook_never_fails_on_garbage(self):
        import sys
        old, sys.stdin = sys.stdin, io.StringIO("not json")
        try:
            self.assertEqual(hooks.main(["prompt"]), 0)
        finally:
            sys.stdin = old

    def test_cli_entry(self):
        buf = io.StringIO()
        with redirect_stdout(buf), redirect_stderr(io.StringIO()):  # the usage text is not test output
            self.assertEqual(cli.main(["--version"]), 0)
            self.assertTrue(buf.getvalue().startswith("aipb "))
            self.assertEqual(cli.main(["nonsense"]), 2)
            self.assertEqual(cli.main([]), 2)


WHO = """#!/usr/bin/env python3
import json, os, sys
d = os.environ["WHO_DIR"]
open(os.path.join(d, "who.log"), "a").write(" ".join(sys.argv[1:]) + "\\n")
conf = json.load(open(os.path.join(d, "who.json")))
if sys.argv[1:2] != ["who"]:
    sys.exit(2)
sys.stdout.write(conf.get("out", ""))
sys.exit(conf.get("rc", 0))
"""


class LoginExists(Isolated):
    """`bridge.login_exists`: the real function over a fake `aimost who` (an exact line `@<login> ... [bot]`), asked once per login."""

    def setUp(self):
        super().setUp()
        self.who = os.path.join(self.tmp, "who-aimost")
        with open(self.who, "w") as f:
            f.write(WHO)
        os.chmod(self.who, 0o755)
        os.environ["AIPB_AIMOST"] = self.who
        os.environ["WHO_DIR"] = self.tmp
        self.addCleanup(os.environ.pop, "WHO_DIR", None)
        self.says(0, "")

    def says(self, rc, out):
        with open(os.path.join(self.tmp, "who.json"), "w") as f:
            json.dump({"rc": rc, "out": out}, f)

    def asked(self):
        p = os.path.join(self.tmp, "who.log")
        if not os.path.exists(p):
            return []
        with open(p) as f:
            return f.read().splitlines()

    def test_a_bot_line_of_the_login_is_a_bot(self):
        self.says(0, "chat (c1):\n  @alice-builder  Alice Builder  [bot]\n")
        self.assertIs(bridge.login_exists({}, "alice-builder"), True)
        self.assertEqual(self.asked(), ["who alice-builder"])

    def test_a_person_line_is_not_a_bot(self):
        self.says(0, "chat (c1):\n  @alice-builder  Alice Builder\n")
        self.assertIs(bridge.login_exists({}, "alice-builder"), False)

    def test_an_unknown_login_with_no_line_is_not_a_bot(self):
        self.says(0, "chat (c1):\n  —\n")
        self.assertIs(bridge.login_exists({}, "nobody"), False)

    def test_a_line_that_only_starts_with_the_login_is_not_it(self):
        self.says(0, "chat (c1):\n  @alice-builder-2  Other  [bot]\n  @x-alice-builder  Else  [bot]\n")
        self.assertIs(bridge.login_exists({}, "alice-builder"), False)

    def test_a_mention_inside_another_line_is_not_the_line_of_the_bot(self):
        self.says(0, "chat (c1):\n  @zed  talks to  @alice-builder  [bot]\n")
        self.assertIs(bridge.login_exists({}, "alice-builder"), False)

    def test_the_line_may_be_among_others_and_indented(self):
        self.says(0, "chat (c1):\n  @zed  Zed\n  @alice-builder  Alice Builder  [bot]\n")
        self.assertIs(bridge.login_exists({}, "alice-builder"), True)

    def test_a_failed_lookup_is_unknown_not_no(self):
        self.says(1, "chat (c1):\n  @alice-builder  A  [bot]\n")
        self.assertIsNone(bridge.login_exists({}, "alice-builder"))

    def test_no_aimost_is_unknown(self):
        os.environ["AIPB_AIMOST"] = "-"
        self.assertIsNone(bridge.login_exists({}, "alice-builder"))
        self.assertEqual(self.asked(), [])

    def test_an_aimost_that_cannot_be_started_is_unknown(self):
        os.environ["AIPB_AIMOST"] = os.path.join(self.tmp, "no-such-aimost")
        self.assertIsNone(bridge.login_exists({}, "alice-builder"))

    def test_playbook_bridge_false_asks_nothing(self):
        self.says(0, "chat (c1):\n  @alice-builder  A  [bot]\n")
        self.assertIsNone(bridge.login_exists({"playbook": {"bridge": False}}, "alice-builder"))
        self.assertEqual(self.asked(), [])

    def test_a_name_that_is_no_login_is_never_passed_to_aimost(self):
        for bad in ("../x", "Upper", "two words", "", "-x", "a;b"):
            self.assertIsNone(bridge.login_exists({}, bad), bad)
        self.assertEqual(self.asked(), [])

    def test_the_answer_is_kept_for_the_process_unknown_too(self):
        self.says(0, "chat (c1):\n  @alice-builder  A  [bot]\n")
        self.assertIs(bridge.login_exists({}, "alice-builder"), True)
        self.says(0, "")
        self.assertIs(bridge.login_exists({}, "alice-builder"), True)
        self.says(1, "")
        self.assertIsNone(bridge.login_exists({}, "other"))
        self.says(0, "chat (c1):\n  @other  O  [bot]\n")
        self.assertIsNone(bridge.login_exists({}, "other"))
        self.assertEqual(self.asked(), ["who alice-builder", "who other"])

    def test_resetting_the_notes_forgets_the_answers(self):
        self.says(0, "chat (c1):\n  @alice-builder  A  [bot]\n")
        self.assertIs(bridge.login_exists({}, "alice-builder"), True)
        bridge.reset_notes()
        self.says(0, "chat (c1):\n  —\n")
        self.assertIs(bridge.login_exists({}, "alice-builder"), False)


if __name__ == "__main__":
    unittest.main()


class Api(Isolated):
    """`aimost api <METHOD> /plugins/ai-playbooks/<path> [--data -] [--timeout N]`: exit 0 2xx, 1 4xx, 2 5xx / no answer /
    network, 3 refused before the network, 64 usage; an ai-most without the subcommand is "old"."""

    def call(self, *a, **kw):
        bridge.reset_notes()
        return bridge.api({}, *a, **kw)

    def test_the_route_is_under_the_plugin_id_and_the_body_goes_on_standard_input(self):
        self.aimost(api={"rc": 0, "stdout": '{"ok": 1}'})
        r = self.call("POST", "/api/v1/x", '{"a": 1}', timeout=7)
        self.assertTrue(r.ok)
        self.assertEqual(r.json(), {"ok": 1})
        (c,) = self.api_calls()
        self.assertEqual(c["args"], ["api", "POST", "/plugins/ai-playbooks/api/v1/x", "--data", "-", "--timeout", "7"])
        self.assertEqual(c["body"], '{"a": 1}')

    def test_no_body_means_no_data_flag(self):
        self.aimost(api={"rc": 0})
        self.call("GET", "/api/v1/playbooks")
        self.assertNotIn("--data", self.api_calls()[0]["args"])

    def test_the_call_is_made_as_the_playbook_bot_unless_a_session_speaks(self):
        self.aimost(api={"rc": 0})
        self.call("GET", "/api/v1/playbooks")
        self.assertEqual(self.api_calls()[0]["role"], "ai-playbooks")

    def test_a_route_outside_the_plugin_is_never_sent(self):
        self.aimost(api={"rc": 0})
        for route in ("/../users/me", "api/v1/x", "//evil", "/api/v1/a b", "/api/../x"):
            with self.assertRaises(ValueError, msg=route):
                self.call("GET", route)
        with self.assertRaises(ValueError):
            self.call("TRACE", "/api/v1/x")
        self.assertEqual(self.api_calls(), [])

    def test_the_exit_code_tells_the_kind(self):
        for rc, kind in ((0, "ok"), (1, "client"), (2, "server"), (3, "refused"), (64, "usage"), (9, "server")):
            self.aimost(api={"rc": rc, "stderr": "HTTP trouble"})
            self.assertEqual(self.call("GET", "/api/v1/x").kind, kind, rc)

    def test_an_ai_most_without_the_call_is_old_and_says_so_in_one_line(self):
        self.aimost()  # no `api` in the fake: what the real `aimost nosuchcmd` prints, exit 2
        r = self.call("GET", "/api/v1/x")
        self.assertEqual(r.kind, "old")
        self.assertEqual(r.reason(), "the shared mode needs a newer ai-most (this one has no `aimost api`)")

    def test_the_earlier_argparse_message_is_old_too(self):
        self.aimost(old_style="argparse")
        self.assertEqual(self.call("GET", "/api/v1/x").kind, "old")

    def test_a_5xx_that_only_quotes_the_old_message_is_not_an_old_ai_most(self):
        for err in ("HTTP 502: the upstream said: aimost: unknown command 'api' (commands: inbox)",
                    "gateway: aimost: error: argument command: invalid choice: 'api'"):
            self.aimost(api={"rc": 2, "stderr": err})
            self.assertEqual(self.call("GET", "/api/v1/x").kind, "server", err)

    def test_a_5xx_is_not_mistaken_for_an_old_ai_most(self):
        self.aimost(api={"rc": 2, "stderr": "HTTP 502"})
        self.assertEqual(self.call("GET", "/api/v1/x").kind, "server")

    def test_a_refused_plugin_names_the_api_plugins_file(self):
        self.aimost(api={"rc": 3, "stderr": "plugin ai-playbooks is not allowed"})
        why = self.call("GET", "/api/v1/x").reason()
        self.assertIn("api-plugins", why)
        self.assertIn("plugin ai-playbooks is not allowed", why)

    def test_the_reason_of_a_4xx_is_the_servers_own_word(self):
        self.aimost(api={"rc": 1, "stdout": '{"error": "unknown account"}', "stderr": "HTTP 403"})
        self.assertEqual(self.call("POST", "/api/v1/x", "{}").reason(), "the server refused (HTTP 403): unknown account")

    def test_the_error_of_the_body_is_named_with_the_status_whatever_the_kind(self):
        body = json.dumps({"error": "the card could not be drawn: the edge refused:\n why \x1b[31m: a command"})
        for rc, status, kind in ((1, 409, "client"), (2, 502, "server")):
            self.aimost(api={"rc": rc, "stdout": body, "stderr": "aimost api: HTTP %d" % status})
            r = self.call("POST", "/api/v1/x", "{}")
            self.assertEqual(r.kind, kind)
            self.assertEqual(r.reason(), "the server refused (HTTP %d): the card could not be drawn: the edge refused: why [31m: a command" % status)

    def test_a_long_error_of_the_body_is_cut_and_a_body_without_one_reads_as_before(self):
        self.aimost(api={"rc": 2, "stdout": json.dumps({"error": "x" * 1000}), "stderr": "aimost api: HTTP 502"})
        self.assertEqual(len(self.call("GET", "/api/v1/x").reason()), 300)
        for body in ("", "not json", json.dumps({"error": ""}), json.dumps({"error": 5}), json.dumps(["a"])):
            self.aimost(api={"rc": 2, "stdout": body, "stderr": "aimost api: HTTP 502"})
            self.assertEqual(self.call("GET", "/api/v1/x").reason(), "the server is unreachable or failed: aimost api: HTTP 502", body)
            self.aimost(api={"rc": 1, "stdout": body, "stderr": "aimost api: HTTP 403"})
            self.assertEqual(self.call("GET", "/api/v1/x").reason(), "the server refused: aimost api: HTTP 403", body)

    def test_no_aimost_and_a_switched_off_bridge_are_none(self):
        os.environ["AIPB_AIMOST"] = "-"
        self.assertEqual(self.call("GET", "/api/v1/x").kind, "none")
        self.aimost(api={"rc": 0})
        self.assertEqual(bridge.api({"playbook": {"bridge": False}}, "GET", "/api/v1/x").kind, "none")
        self.assertEqual(self.api_calls(), [])


class CardToThoseWhoCanPress(unittest.TestCase):
    """ai-most refuses a card whose addressee may not press it on this server; the others still get it, never more people."""

    REFUSAL = ("aimost confirm: --to @eugenepasternak, @tess: a confirmation of devops is pressed only by @l17, @urr2tc, "
               "@xoma_zver (OWNER, CO_OWNERS, CONFIRMERS) — another press would not count")

    def run_with(self, replies, to):
        from types import SimpleNamespace
        from unittest import mock
        calls = []

        def fake(cfg, spec, timeout, wait, to="", thread="", as_json=False):
            calls.append(to)
            return replies.pop(0)
        err = io.StringIO()
        with mock.patch.object(bridge, "confirm", fake), redirect_stderr(err):
            p, by = bridge.confirm_person({}, "{}", to, "t" * 26)
        return calls, p, err.getvalue()

    def reply(self, rc, out="", err=""):
        from types import SimpleNamespace
        return SimpleNamespace(returncode=rc, stdout=out, stderr=err)

    def test_the_card_goes_on_to_those_who_may_press_and_the_person_is_told_who_was_left_out(self):
        calls, p, said = self.run_with([self.reply(2, err=self.REFUSAL), self.reply(0, '{"by": "xoma_zver"}')],
                                       "eugenepasternak,l17,xoma_zver,tess")
        self.assertEqual(calls, ["eugenepasternak,l17,xoma_zver,tess", "l17,xoma_zver"])
        self.assertEqual(p.returncode, 0)
        self.assertIn("eugenepasternak, tess cannot press", said)

    def test_nobody_who_may_press_leaves_the_refusal_standing(self):
        calls, p, said = self.run_with([self.reply(2, err=self.REFUSAL)], "eugenepasternak,tess")
        self.assertEqual(calls, ["eugenepasternak,tess"])
        self.assertEqual(p.returncode, 2)

    def test_the_pressers_text_with_another_exit_code_is_not_a_refusal_to_narrow(self):
        for rc in (1, 4, 0):
            calls, p, said = self.run_with([self.reply(rc, err=self.REFUSAL)], "eugenepasternak,l17")
            self.assertEqual(calls, ["eugenepasternak,l17"], rc)

    def test_another_refusal_is_not_retried_and_the_card_is_never_widened(self):
        calls, p, said = self.run_with([self.reply(2, err="aimost confirm: session x is not admitted")], "l17,tess")
        self.assertEqual(calls, ["l17,tess"])
        calls, p, said = self.run_with([self.reply(2, err=self.REFUSAL.replace("@eugenepasternak, @tess", "@l17"))], "l17")
        self.assertEqual(calls, ["l17"])  # all asked may press: nothing to drop, nothing retried

    def run_card_with(self, replies, to):
        from unittest import mock
        calls = []

        def fake(cfg, spec, timeout, wait, to="", thread="", as_json=False):
            calls.append((spec, to, timeout, wait, thread, as_json))
            return replies.pop(0)
        err = io.StringIO()
        with mock.patch.object(bridge, "confirm", fake), redirect_stderr(err):
            p = bridge.confirm_card({}, "{}", "t" * 26, timeout=30, wait=90, to=to)
        return calls, p, err.getvalue()

    @staticmethod
    def neutral_refusal(to, allowed):
        return ("aimost confirm: --to %s: a confirmation of builder is pressed only by %s (OWNER)"
                % (to, allowed))

    def test_a_card_order_is_retried_with_only_those_who_may_press(self):
        calls, p, said = self.run_card_with(
            [self.reply(2, err=self.neutral_refusal("@alice, @bob", "@carol")),
             self.reply(0, '{"by": "carol"}')],
            ["alice", "carol", "bob"])
        self.assertEqual([c[1] for c in calls], ["alice,carol,bob", "carol"])
        self.assertEqual(calls[1], ("{}", "carol", 30, 90, "t" * 26, True))
        self.assertEqual(p.returncode, 0)
        self.assertIn("alice, bob cannot press", said)

    def test_a_card_order_with_nobody_or_everyone_allowed_is_not_retried(self):
        calls, p, said = self.run_card_with([self.reply(2, err=self.neutral_refusal("@alice, @bob", "@carol"))],
                                            ["alice", "bob"])
        self.assertEqual([c[1] for c in calls], ["alice,bob"])
        self.assertEqual(p.returncode, 2)
        calls, p, said = self.run_card_with([self.reply(2, err=self.neutral_refusal("@carol", "@carol"))], ["carol"])
        self.assertEqual([c[1] for c in calls], ["carol"])  # all asked may press: nothing to drop, nothing retried
        self.assertEqual(p.returncode, 2)

    def test_another_refusal_of_a_card_order_is_not_retried(self):
        refusal = self.reply(2, err="aimost confirm: session builder is not admitted on this server")
        calls, p, said = self.run_card_with([refusal], ["alice", "bob"])
        self.assertEqual([c[1] for c in calls], ["alice,bob"])
        self.assertIs(p, refusal)
        self.assertEqual(p.returncode, 2)
        self.assertNotIn("cannot press", said)



class RoleCheck(Isolated):
    """D89: `bridge.role_check` asks the plugin whether its authority check accepts role names; `bridge.connection` names the
    ai-most connection the share would use."""

    def test_the_plugin_answer_is_read_per_name(self):
        self.aimost(api={"stdout": json.dumps({"playbook": "roll", "roles": [
            {"name": "builder", "known": True},
            {"name": "ghost", "known": False, "reason": "no such account"}]})})
        got, why = bridge.role_check({}, "roll", ["builder", "ghost"])
        self.assertEqual(why, "")
        self.assertEqual(got["builder"]["known"], True)
        self.assertEqual(got["ghost"], {"known": False, "reason": "no such account"})
        (call,) = self.api_calls()
        self.assertEqual(call["args"][:3], ["api", "GET", "/plugins/ai-playbooks/api/v1/playbooks/roll/roles?names=builder,ghost"])
        self.assertNotIn("--data", call["args"])

    def test_a_refusal_a_bad_answer_or_a_missing_name_is_no_answer(self):
        for conf in ({"api": {"rc": 1, "stdout": json.dumps({"error": "not found"})}},
                     {"api": {"rc": 2, "stderr": "HTTP 502"}},
                     {"api": None},
                     {"api": {"stdout": "not json"}},
                     {"api": {"stdout": json.dumps({"playbook": "roll", "roles": [{"name": "builder", "known": True}]})}}):
            self.aimost(**conf)
            got, why = bridge.role_check({}, "roll", ["builder", "ghost"])
            self.assertIsNone(got, conf)
            self.assertTrue(why, conf)

    def test_the_connection_the_share_would_use_is_read_from_ai_mosts_config(self):
        self.aimost()
        root = os.environ["AIMOST_CONFIG_DIR"]
        self.assertEqual(bridge.connection({}), "")
        os.makedirs(os.path.join(root, "connections"), exist_ok=True)
        with open(os.path.join(root, "default"), "w") as f:
            f.write("c1\n")
        self.assertEqual(bridge.connection({}), "", "the connection file is part of the connection")
        with open(os.path.join(root, "connections", "c1.env"), "w") as f:
            f.write("OWNER=alice\n")
        self.assertEqual(bridge.connection({}), "c1")
        self.assertEqual(bridge.connection({"playbook": {"bridge": False}}), "")

if __name__ == "__main__":
    unittest.main()
