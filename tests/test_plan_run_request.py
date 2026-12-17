"""`aipb playbook run <playbook> [NAME=value …] [--values-json <f>|-]`: a run of a shared playbook asked for with values given on the
line, no case folder; the plugin decides and its refusal is passed through; nothing is written here."""

import json
import os

from aipb import plan_store as ps
from test_plan_autorun import NAME, pb
from test_plan_request import Request


class RunRequest(Request):
    def body(self):
        (call,) = [c for c in self.server.calls if c[1] != "/api/v1/health"]
        return call

    def test_arguments_make_the_values_and_the_run_is_asked_for(self):
        self.share()
        rc, out, err = pb("run", NAME, "HOST=host-a", "SERVICE=api")
        self.assertEqual((rc, err), (0, ""))
        self.assertIn("run-0123456789ab", out)
        self.assertIn("mark with: aipb playbook start run-0123456789ab <step>", out)
        method, route, body = self.body()
        self.assertEqual((method, route, body), ("POST", "/api/v1/playbooks/%s/runs" % NAME, {"values": {"HOST": "host-a", "SERVICE": "api"}}))

    def test_an_argument_wins_over_the_json(self):
        self.share()
        path = os.path.join(self.tmp, "v.json")
        self.write(path, json.dumps({"HOST": "host-b", "SERVICE": "api"}))
        rc, out, err = pb("run", NAME, "--values-json", path, "HOST=host-a")
        self.assertEqual((rc, err), (0, ""))
        self.assertEqual(self.body()[2], {"values": {"HOST": "host-a", "SERVICE": "api"}})

    def test_a_playbook_that_was_not_shared_is_refused_and_the_plugin_is_not_asked(self):
        rc, out, err = pb("run", NAME, "HOST=host-a")
        self.assertEqual(rc, 1)
        self.assertIn("never shared", err)
        self.assertEqual(self.server.calls, [])

    def test_a_secret_is_refused_and_the_plugin_is_not_asked(self):
        self.share()
        rc, out, err = pb("run", NAME, "API_TOKEN=abc")
        self.assertEqual(rc, 1)
        self.assertIn("API_TOKEN holds a secret", err)
        self.assertNotIn("abc", err)
        self.assertEqual(self.server.calls, [])

    def test_a_bad_value_is_refused_here(self):
        self.share()
        rc, out, err = pb("run", NAME, "HOST=a\nb")
        self.assertEqual(rc, 1)
        self.assertIn("line break", err)
        self.assertEqual(self.server.calls, [])

    def test_the_plugins_refusal_is_printed_as_it_said_it_and_exit_1(self):
        self.share()
        self.server.answer = ("client", {"error": "alice is not among the approvers of %s" % NAME})
        rc, out, err = pb("run", NAME, "HOST=host-a")
        self.assertEqual(rc, 1)
        self.assertIn("alice is not among the approvers", err)
        rc, out, err = pb("run", NAME, "HOST=host-a", "--json")
        self.assertEqual((rc, json.loads(out)["outcome"]), (1, "refused"))

    def test_nothing_is_written_here(self):
        self.share()
        before = sorted(os.listdir(ps.path(NAME)))
        rc, out, err = pb("run", NAME, "HOST=host-a", "--json")
        self.assertEqual(rc, 0, err)
        got = json.loads(out)
        self.assertEqual((got["outcome"], got["run"], got["mark_with"]), ("requested", "run-0123456789ab", "aipb playbook start run-0123456789ab <step>"))
        self.assertEqual(sorted(os.listdir(ps.path(NAME))), before)

    def test_usage(self):
        rc, out, err = pb("run")
        self.assertEqual(rc, 2)

    def test_unusable_input_is_a_usage_error_and_the_plugin_is_not_asked(self):
        self.share()
        bad = os.path.join(self.tmp, "bad.json")
        self.write(bad, "{nope")
        dup = os.path.join(self.tmp, "dup.json")
        self.write(dup, '{"HOST": "a", "HOST": "b"}')
        self.assertEqual(pb("run", NAME, "--values-json", bad)[0], 2)
        self.assertEqual(pb("run", NAME, "--values-json", dup)[0], 1)
        self.assertEqual(pb("run", NAME, "HOST=a", "HOST=b")[0], 1)
        self.assertEqual(pb("run", NAME, "host=a")[0], 2)
        self.assertEqual(pb("run", "Bad_Name", "HOST=a")[0], 2)
        self.assertEqual(pb("run", NAME, "other")[0], 2)
        self.assertEqual(self.server.calls, [])

    def test_the_refusal_in_json_and_the_marking_line(self):
        self.share()
        self.server.answer = ("client", {"error": "no"})
        rc, out, err = pb("run", NAME, "--json")
        self.assertEqual((rc, json.loads(out)["outcome"]), (1, "refused"))
        self.server.answer = None
        rc, out, err = pb("run", NAME)
        self.assertIn("aipb playbook start run-0123456789ab <step>; read it: aipb playbook show run-0123456789ab", out)
