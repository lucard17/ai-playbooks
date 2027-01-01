"""`aipb playbook run <playbook> [NAME=value …] [--values-json <f>|-] --thread <id|link>`: a run of a shared playbook asked for with
values given on the line and the thread its starter opened, no run folder; the plugin decides and its refusal is passed through;
nothing is written here."""

import json
import os

from aipb import plan_store as ps
from test_plan_autorun import NAME, pb
from test_plan_request import THREAD, Request

LINK = "https://chat.example.test/deploy/pl/" + THREAD


def run(*args):
    return pb("run", NAME, "--thread", THREAD, *args)


class RunRequest(Request):
    def body(self):
        calls = [c for c in self.server.calls if c[1] != "/api/v1/health"]
        self.assertEqual(len(calls), 1, calls)
        return calls[0]

    def test_arguments_make_the_values_and_the_run_is_asked_for(self):
        self.share()
        rc, out, err = run("HOST=host-a", "SERVICE=api")
        self.assertEqual((rc, err), (0, ""))
        self.assertIn("run-0123456789ab", out)
        self.assertIn("mark with: aipb playbook start run-0123456789ab <step>", out)
        method, route, body = self.body()
        self.assertEqual((method, route, body), ("POST", "/api/v1/playbooks/%s/runs" % NAME,
                                               {"values": {"HOST": "host-a", "SERVICE": "api"}, "thread": THREAD}))

    def test_the_start_condition_flags_travel_in_the_body(self):
        self.share()
        rc, out, err = run("HOST=host-a", "SERVICE=api", "--on", "2", "--since", "6m", "--seen", "1m")
        self.assertEqual((rc, err), (0, ""))
        self.assertEqual(self.body()[2], {"values": {"HOST": "host-a", "SERVICE": "api"}, "thread": THREAD,
                                          "on": 2, "since": 360, "seen": 60})
        for flag in ("on", "since", "seen"):
            before = len(self.server.calls)
            rc, out, err = run("HOST=host-a", "SERVICE=api", "--" + flag, "1" if flag == "on" else "1m")
            self.assertEqual((rc, err), (0, ""), flag)
            calls = [c for c in self.server.calls[before:] if c[1] != "/api/v1/health"]
            self.assertEqual(len(calls), 1, flag)
            want = {"on": 1, "since": 60, "seen": 60}[flag]
            self.assertEqual(calls[0][2], {"values": {"HOST": "host-a", "SERVICE": "api"}, "thread": THREAD, flag: want}, flag)

    def test_bad_start_flags_are_usage_errors_before_any_call(self):
        self.share()
        for argv, want in ((("--on", "0"), "--on is the number of a start: condition: 1, 2, …"),
                           (("--on", "abc"), "--on is the number of a start: condition: 1, 2, …"),
                           (("--on", "-1"), "--on is the number of a start: condition: 1, 2, …"),
                           (("--since", "10"), "--since is a duration like 6m or 2h"),
                           (("--since", "1.5h"), "--since is a duration like 6m or 2h"),
                           (("--since", "-5m"), "--since is a duration like 6m or 2h"),
                           (("--seen", "abc"), "--seen is a duration like 6m or 2h")):
            rc, out, err = run("HOST=host-a", *argv)
            self.assertEqual(rc, 2, (argv, out, err))
            self.assertIn(want, err)
        for argv, want in ((("--on",), "--on needs a value (use --on=<value> when the value starts with --)"),
                           (("--on", "--since", "6m"), "--on needs a value (use --on=<value> when the value starts with --)"),
                           (("--since",), "--since needs a value (use --since=<value> when the value starts with --)"),
                           (("--seen",), "--seen needs a value (use --seen=<value> when the value starts with --)")):
            rc, out, err = run("HOST=host-a", *argv)
            self.assertEqual(rc, 2, (argv, out, err))
            self.assertIn(want, err)
        self.assertEqual(self.server.calls, [])

    def test_the_start_flags_are_in_the_usage(self):
        rc, out, err = pb("run")
        self.assertEqual(rc, 2)
        self.assertIn("[--on <n> --since <dur> --seen <dur>]", err)

    def test_an_argument_wins_over_the_json(self):
        self.share()
        path = os.path.join(self.tmp, "v.json")
        self.write(path, json.dumps({"HOST": "host-b", "SERVICE": "api"}))
        rc, out, err = run("--values-json", path, "HOST=host-a")
        self.assertEqual((rc, err), (0, ""))
        self.assertEqual(self.body()[2], {"values": {"HOST": "host-a", "SERVICE": "api"}, "thread": THREAD})

    def test_a_playbook_that_was_not_shared_is_refused_and_the_plugin_is_not_asked(self):
        rc, out, err = run("HOST=host-a")
        self.assertEqual(rc, 1)
        self.assertIn("never shared", err)
        self.assertEqual(self.server.calls, [])

    def test_a_secret_is_refused_and_the_plugin_is_not_asked(self):
        self.share()
        rc, out, err = run("API_TOKEN=abc")
        self.assertEqual(rc, 1)
        self.assertIn("API_TOKEN holds a secret", err)
        self.assertNotIn("abc", err)
        self.assertEqual(self.server.calls, [])

    def test_a_bad_value_is_refused_here(self):
        self.share()
        rc, out, err = run("HOST=a\nb")
        self.assertEqual(rc, 1)
        self.assertIn("line break", err)
        self.assertEqual(self.server.calls, [])

    def test_the_plugins_refusal_is_printed_as_it_said_it_and_exit_1(self):
        self.share()
        self.server.answer = ("client", {"error": "alice is not among the approvers of %s" % NAME})
        rc, out, err = run("HOST=host-a")
        self.assertEqual(rc, 1)
        self.assertIn("alice is not among the approvers", err)
        rc, out, err = run("HOST=host-a", "--json")
        self.assertEqual((rc, json.loads(out)["outcome"]), (1, "refused"))

    def test_nothing_is_written_here(self):
        self.share()
        before = sorted(os.listdir(ps.path(NAME)))
        rc, out, err = run("HOST=host-a", "--json")
        self.assertEqual(rc, 0, err)
        got = json.loads(out)
        self.assertEqual((got["outcome"], got["run"], got["mark_with"]), ("requested", "run-0123456789ab", "aipb playbook start run-0123456789ab <step>"))
        self.assertEqual(sorted(os.listdir(ps.path(NAME))), before)

    def test_a_thread_is_required_before_any_call(self):
        self.share()
        for argv in (pb("run", NAME, "HOST=host-a"), pb("run", NAME)):
            rc, out, err = argv
            self.assertEqual(rc, 2, (out, err))
            self.assertIn("needs a thread", err)
        rc, out, err = pb("run")
        self.assertEqual(rc, 2, (out, err))
        self.assertEqual(self.server.calls, [])

    def test_a_bare_post_id_is_the_thread(self):
        self.share()
        rc, out, err = run("HOST=host-a")
        self.assertEqual((rc, err), (0, ""))
        self.assertEqual(self.body()[2]["thread"], THREAD)

    def test_a_link_to_the_post_gives_the_thread_id(self):
        self.share()
        for link in (LINK, LINK + "?focus=true#note", "https://chat.example.test/_redirect/pl/" + THREAD, "/deploy/pl/" + THREAD + "/"):
            before = len(self.server.calls)
            rc, out, err = pb("run", NAME, "--thread", link, "HOST=host-a")
            self.assertEqual((rc, err), (0, ""), link)
            calls = [c for c in self.server.calls[before:] if c[1] != "/api/v1/health"]
            self.assertEqual(len(calls), 1, calls)
            self.assertEqual(calls[0][2]["thread"], THREAD, link)

    def test_a_bad_thread_is_a_usage_error_before_any_call(self):
        self.share()
        for bad in ("not a post id", "https://chat.example.test/deploy/channels/window", "https://chat.example.test/deploy/pl/",
                    "https://chat.example.test/deploy/pl/" + "a" * 65, "abc\x01def"):
            rc, out, err = pb("run", NAME, "--thread", bad, "HOST=host-a")
            self.assertEqual(rc, 2, (bad, out, err))
            self.assertIn("--thread", err)
        self.assertEqual(self.server.calls, [])

    def test_usage(self):
        rc, out, err = pb("run")
        self.assertEqual(rc, 2)

    def test_unusable_input_is_a_usage_error_and_the_plugin_is_not_asked(self):
        self.share()
        bad = os.path.join(self.tmp, "bad.json")
        self.write(bad, "{nope")
        dup = os.path.join(self.tmp, "dup.json")
        self.write(dup, '{"HOST": "a", "HOST": "b"}')
        self.assertEqual(run("--values-json", bad)[0], 2)
        self.assertEqual(run("--values-json", dup)[0], 1)
        self.assertEqual(run("HOST=a", "HOST=b")[0], 1)
        self.assertEqual(run("host=a")[0], 2)
        self.assertEqual(pb("run", "Bad_Name", "--thread", THREAD, "HOST=a")[0], 2)
        self.assertEqual(run("other")[0], 2)
        self.assertEqual(self.server.calls, [])

    def test_the_refusal_in_json_and_the_marking_line(self):
        self.share()
        self.server.answer = ("client", {"error": "no"})
        rc, out, err = run("--json")
        self.assertEqual((rc, json.loads(out)["outcome"]), (1, "refused"))
        self.server.answer = None
        rc, out, err = run()
        self.assertIn("aipb playbook start run-0123456789ab <step>; read it: aipb playbook show run-0123456789ab", out)

    def test_the_json_answer_names_the_playbook_and_the_run(self):
        self.share()
        rc, out, err = run("HOST=host-a", "--json")
        self.assertEqual((rc, err), (0, ""))
        got = json.loads(out)
        self.assertEqual((got["outcome"], got["playbook"], got["run"], got["state"]), ("requested", NAME, "run-0123456789ab", "requested"))
        self.assertEqual(got["mark_with"], "aipb playbook start run-0123456789ab <step>")
