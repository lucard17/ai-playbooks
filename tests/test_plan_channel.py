"""plan spec (change plan-channel) — a plan chooses the chat channel its thread opens in: the `Channel:` header."""

import os
import subprocess

from helpers import Isolated  # noqa: F401

from aipb import config, plan_format
from aipb import plan as cli
from aipb import plan_handover
from aipb import plan_store as ps
from test_plan import EXAMPLE, KNOWN, PEOPLE, WORDS, PlanWorld, pb

ROOT = "a" * 26
WITH = EXAMPLE.replace("Goal:", "Channel: ~Deploy\nGoal:", 1)


def parse(text):
    plan, errors = plan_format.parse(text)
    assert plan is not None, errors
    return plan


class Header(Isolated):
    def test_the_table_format_reads_it_and_a_plan_without_it_has_no_key(self):
        self.assertEqual(parse(WITH)["channel"], "~Deploy")
        self.assertNotIn("channel", parse(EXAMPLE))

    def test_the_first_line_wins_and_an_empty_one_is_no_line(self):
        text = EXAMPLE.replace("Goal:", "Channel:\nChannel: first\nChannel: second\nGoal:", 1)
        self.assertEqual(parse(text)["channel"], "first")

    def test_a_line_of_spaces_is_no_line(self):
        for blank in ("Channel:   ", "Channel:\t ", "Channel: "):
            text = EXAMPLE.replace("Goal:", "%s\nChannel: real\nGoal:" % blank, 1)
            self.assertEqual(parse(text)["channel"], "real", repr(blank))
        self.assertNotIn("channel", parse(EXAMPLE.replace("Goal:", "Channel:   \nGoal:", 1)))

    def test_a_list_that_is_not_a_list_of_channels_is_a_check_error(self):
        for bad in ("deploy", {"a": 1}, ["two words", 5, ""], 7):
            out = plan_format.check(parse(EXAMPLE), KNOWN, PEOPLE, WORDS, bad)
            self.assertEqual(len(out), 1, (bad, out))
            self.assertIn("playbook.channels is not a list of channel names", out[0])
        self.assertEqual(plan_format.check(parse(EXAMPLE), KNOWN, PEOPLE, WORDS, ["ops", 5]), [])

    def test_a_malformed_value_is_a_check_error(self):
        for bad in ("two words", "-lead", "a;b", "~", "~~x", "ops/alerts"):
            plan = parse(EXAMPLE.replace("Goal:", "Channel: %s\nGoal:" % bad, 1))
            out = plan_format.check(plan, KNOWN, PEOPLE, WORDS)
            self.assertTrue(any(p.startswith("Channel:") and "not a channel name" in p for p in out), (bad, out))

    def test_a_good_value_passes_in_any_case_with_or_without_the_tilde(self):
        for good in ("deploy", "~deploy", "Deploy", "~Ops-Alerts_2"):
            plan = parse(EXAMPLE.replace("Goal:", "Channel: %s\nGoal:" % good, 1))
            self.assertEqual(plan_format.check(plan, KNOWN, PEOPLE, WORDS), [], good)

    def test_the_allowlist_names_the_allowed_ones(self):
        plan = parse(WITH)
        self.assertEqual(plan_format.check(plan, KNOWN, PEOPLE, WORDS, ["~Deploy", "ops"]), [])
        out = plan_format.check(parse(EXAMPLE.replace("Goal:", "Channel: other\nGoal:", 1)), KNOWN, PEOPLE, WORDS, ["~Deploy", "ops"])
        self.assertEqual(out, ["Channel: other is not in playbook.channels — the allowed ones: deploy, ops"])

    def test_with_no_list_only_the_form_is_checked(self):
        plan = parse(EXAMPLE.replace("Goal:", "Channel: anything-else\nGoal:", 1))
        for none in (None, []):
            self.assertEqual(plan_format.check(plan, KNOWN, PEOPLE, WORDS, none), [])

    def test_the_block_format_reads_it_too(self):
        from test_plan_blocks import BLOCKS as PLAN
        text = PLAN.replace("Goal:", "Channel: ~ops\nGoal:", 1)
        self.assertEqual(parse(text)["channel"], "~ops")
        self.assertNotIn("channel", parse(PLAN))


class Thread(PlanWorld):
    def setUp(self):
        super().setUp()
        self.aimost(0)

    def open_thread(self):
        return plan_handover.ensure_thread(config.load(), "delivery")

    def posts(self):
        return [l for l in self.sent().splitlines() if l.startswith("post ")]

    def test_the_plans_channel_wins_over_the_default(self):
        self.config({"playbook": {"channel": "playbooks"}}, user=True)
        ps.write("delivery", WITH)
        self.agree()
        self.assertTrue(self.open_thread())
        self.assertTrue(self.posts()[0].startswith("post --channel deploy --new-thread "), self.posts())

    def test_without_the_header_the_default_stays(self):
        self.config({"playbook": {"channel": "playbooks"}}, user=True)
        self.agree()
        self.open_thread()
        self.assertTrue(self.posts()[0].startswith("post --channel playbooks --new-thread "), self.posts())

    def test_with_neither_it_is_the_direct_message_as_before(self):
        self.agree()
        self.open_thread()
        self.assertTrue(self.posts()[0].startswith("post --new-thread "), self.posts())

    def test_the_plans_channel_without_a_default(self):
        ps.write("delivery", WITH)
        self.agree()
        self.open_thread()
        self.assertTrue(self.posts()[0].startswith("post --channel deploy --new-thread "), self.posts())

    def test_a_refused_channel_leaves_the_plan_without_a_thread(self):
        from unittest import mock
        import io
        ps.write("delivery", WITH)
        self.agree()
        calls = []

        def run(args, **kw):
            if args[:2] == ["post", "--help"]:
                return subprocess.CompletedProcess(args, 0, stdout='[--why "<reason>"]', stderr="")
            calls.append(args)
            if "--channel" in args:
                return subprocess.CompletedProcess(args, 3, stdout="", stderr="the bot is not in the channel")
            return subprocess.CompletedProcess(args, 0, stdout="posted abcdefghijklmnopqrstuvwxyz", stderr="")

        from aipb import bridge
        err = io.StringIO()
        with mock.patch.object(bridge, "run", run), mock.patch("sys.stderr", err):
            self.assertEqual(self.open_thread(), "")
        posts = [c for c in calls if c[0] == "post"]
        self.assertEqual(posts[0][:4], ["post", "--channel", "deploy", "--new-thread"])
        self.assertEqual(posts[1][:2], ["post", "--new-thread"])
        self.assertNotIn("--channel", posts[1])
        self.assertEqual([r for r in ps.journal("delivery") if r.get("ev") == "thread"], [])
        self.assertEqual([c for c in calls if c[:1] == ["inbox"]], [])
        said = [l for l in err.getvalue().splitlines() if "the playbook has no chat thread" in l]
        self.assertEqual(len(said), 1, err.getvalue())
        self.assertIn("deploy", said[0])
        self.assertIn("the bot is not in the channel", said[0])
        self.assertIn("playbook.channel", said[0])

    def test_a_channel_outside_the_list_is_replaced_by_the_default_when_the_thread_opens(self):
        self.config({"playbook": {"channel": "playbooks", "channels": ["ops"]}}, user=True)
        ps.write("delivery", WITH)
        self.agree()
        from unittest import mock
        import io
        err = io.StringIO()
        with mock.patch("sys.stderr", err):
            self.assertTrue(self.open_thread())
        self.assertTrue(self.posts()[0].startswith("post --channel playbooks --new-thread "), self.posts())
        lines = [l for l in err.getvalue().splitlines() if "playbook.channels" in l]
        self.assertEqual(len(lines), 1, err.getvalue())
        self.assertIn("Channel: deploy", lines[0])

    def test_a_listed_channel_opens_as_named(self):
        self.config({"playbook": {"channel": "playbooks", "channels": ["~deploy"]}}, user=True)
        ps.write("delivery", WITH)
        self.agree()
        self.open_thread()
        self.assertTrue(self.posts()[0].startswith("post --channel deploy --new-thread "), self.posts())

    def test_a_bound_thread_wins_over_any_channel(self):
        ps.write("delivery", WITH)
        self.agree()
        self.assertEqual(pb("thread", "delivery", ROOT)[0], 0)
        before = self.sent()
        self.assertEqual(self.open_thread(), ROOT)
        self.assertEqual(self.sent(), before)  # no thread was created, in any channel

    def test_a_change_of_the_channel_is_a_change_of_the_plan(self):
        ps.write("delivery", WITH)
        self.agree()
        self.assertTrue(cli.load("delivery")[3]["current"])
        ps.write("delivery", WITH.replace("~Deploy", "~ops"))
        st = cli.load("delivery")[3]
        self.assertEqual((st["status"], st["current"]), ("changed", False))

    def test_check_refuses_a_channel_outside_the_list(self):
        self.config({"playbook": {"channels": ["ops", "~Deploy"]}}, user=True)
        self.aimost(known={n: {"inbox": True, "wakes_closed": True} for n in KNOWN})
        ps.write("delivery", WITH)
        self.assertEqual(pb("check", "delivery")[0], 0)
        ps.write("delivery", WITH.replace("~Deploy", "other"))
        rc, _, err = pb("check", "delivery")
        self.assertEqual(rc, 1)
        self.assertIn("Channel: other is not in playbook.channels — the allowed ones: deploy, ops", err)

    def test_check_refuses_a_list_that_is_not_a_list(self):
        self.config({"playbook": {"channels": "deploy"}}, user=True)
        self.aimost(known={n: {"inbox": True, "wakes_closed": True} for n in KNOWN})
        ps.write("delivery", WITH)
        rc, _, err = pb("check", "delivery")
        self.assertEqual(rc, 1)
        self.assertIn("playbook.channels is not a list of channel names", err)

    def test_show_prints_the_channel(self):
        self.assertNotIn("Channel:", pb("show", "delivery")[1])
        ps.write("delivery", WITH)
        self.assertIn("\nChannel: deploy\n", pb("show", "delivery")[1])  # the normalised name, as the bridge takes it


class Values(Isolated):
    """A concept names the channel as a value: `Channel: ${CHANNEL}` goes through the usual substitution."""

    def test_the_value_is_substituted_and_the_plan_has_the_channel(self):
        from aipb import plan_source
        concept = os.path.join(self.tmp, "c.md")
        values = os.path.join(self.tmp, "v.env")
        with open(concept, "w") as f:
            f.write(EXAMPLE.replace("Goal:", "Channel: ${CHANNEL}\nGoal:", 1))
        with open(values, "w") as f:
            f.write("# concept: c.md\nCHANNEL=~Deploy\n")
        text, hard, _ = plan_source.build({"concept": concept, "values": values}, "case")
        self.assertIsNotNone(text, hard)
        self.assertIn("\nChannel: ~Deploy\n", text)
        self.assertEqual(parse(text)["channel"], "~Deploy")

    def test_in_a_concept_with_autorun_the_header_may_not_hold_a_value(self):
        from aipb import plan_autorun
        out = plan_autorun.position_problems(EXAMPLE.replace("Goal:", "Channel: ${CHANNEL}\nGoal:", 1))
        self.assertEqual(len(out), 1, out)
        self.assertIn("${CHANNEL} outside do / ensure / require", out[0])
