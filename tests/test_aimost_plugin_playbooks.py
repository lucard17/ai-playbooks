"""The ai-most plugin `playbooks` (contrib/aimost/playbooks.py): a grant that asks the plugin's mandate route whether the go
of a run covers a role and a command. Fail closed: any error, a non-2xx, a body that is not JSON or `ok` not true abstains."""

from __future__ import annotations

import importlib.util
import json
import os
import sys
import types
import unittest
import urllib.parse

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
PLUGIN = os.path.join(ROOT, "contrib", "aimost", "playbooks.py")


def load_plugin():
    spec = importlib.util.spec_from_file_location("aimost_plugin_playbooks_under_test", PLUGIN)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


class Fake:
    """Stands in for aimost.cli_api: records the call and answers what the test set."""

    def __init__(self, status=200, body=None, error=None, answers=None):
        self.status, self.body, self.error = status, body, error
        self.answers = list(answers) if answers is not None else None
        self.calls = []

    def call(self, role, via, method, path, data, timeout):
        self.calls.append({"role": role, "via": via, "method": method, "path": path, "data": data, "timeout": timeout})
        if self.error is not None:
            raise self.error
        if self.answers is not None:
            i = min(len(self.calls) - 1, len(self.answers) - 1)
            return self.answers[i]
        return self.status, self.body


class PlaybooksPlugin(unittest.TestCase):
    def setUp(self):
        self._saved = {k: sys.modules.get(k) for k in ("aimost", "aimost.cli_api", "aimost.confirm")}
        self.plugin = load_plugin()
        self.fake = None

    def tearDown(self):
        for k, v in self._saved.items():
            if v is None:
                sys.modules.pop(k, None)
            else:
                sys.modules[k] = v

    def install(self, no_grant=None, **kw):
        self.fake = Fake(**kw)
        aimost = types.ModuleType("aimost")
        aimost.cli_api = self.fake
        sys.modules["aimost"] = aimost
        sys.modules["aimost.cli_api"] = self.fake
        # the confirm module of an ai-most that has `NoGrant` (a falsy object that carries the reason) or of one that has not
        confirm = types.ModuleType("aimost.confirm")
        if no_grant is not None:
            confirm.NoGrant = no_grant
        aimost.confirm = confirm
        sys.modules["aimost.confirm"] = confirm

    def test_name_version_and_kinds(self):
        self.assertEqual(self.plugin.NAME, "playbooks")
        self.assertEqual(self.plugin.VERSION, "0.6.0")
        self.assertEqual(tuple(self.plugin.KINDS), ("grant",))

    def test_register_registers_the_grant(self):
        class Reg:
            def __init__(self):
                self.grants = []

            def grant(self, fn):
                self.grants.append(fn)

        reg = Reg()
        self.plugin.register(reg)
        self.assertEqual(reg.grants, [self.plugin.grant])

    def test_ok_true_returns_the_reason_and_encodes_the_query(self):
        self.install(status=200, body=json.dumps({"ok": True, "why": "the go of run run-1 covers the command", "run": "run-1", "step": "0100"}).encode())
        command = "echo 'a & b' ; 100% — проверка"
        reason = self.plugin.grant("deployer", command, {})
        self.assertEqual(reason, "ai-playbooks: the go of run run-1 covers the command")
        self.assertEqual(len(self.fake.calls), 1)
        c = self.fake.calls[0]
        self.assertEqual(c["role"], "deployer")
        self.assertIsNone(c["via"])
        self.assertEqual(c["method"], "GET")
        self.assertIsNone(c["data"])
        self.assertEqual(c["timeout"], 5.0)
        path = c["path"]
        self.assertTrue(path.startswith("/plugins/ai-playbooks/api/v1/mandate?"))
        # nothing raw that ai-most's check_path would refuse: no space and no non-ASCII in the query
        self.assertNotIn(" ", path)
        self.assertTrue(all(ord(ch) < 128 for ch in path))
        q = urllib.parse.parse_qs(urllib.parse.urlsplit(path).query, strict_parsing=False)
        self.assertEqual(q.get("role"), ["deployer"])
        self.assertEqual(q.get("command"), [command])

    def test_ok_false_abstains(self):
        self.install(status=200, body=json.dumps({"ok": False, "why": "the run has no go", "run": "r", "step": ""}).encode())
        self.assertIsNone(self.plugin.grant("deployer", "echo hi", {}))

    def test_ok_false_with_a_why_returns_a_no_grant_that_carries_the_reason(self):
        class NoGrant:
            def __init__(self, why):
                self.why = why

            def __bool__(self):
                return False

        why = "the command is not of step 0100 of run run-1: the command holds a backslash"
        self.install(no_grant=NoGrant, status=200, body=json.dumps({"ok": False, "kind": "command", "why": why, "run": "run-1", "step": "0100"}).encode())
        got = self.plugin.grant("deployer", "echo hi", {})
        self.assertIsInstance(got, NoGrant)
        self.assertFalse(got)
        self.assertEqual(got.why, why)

    def test_the_reason_of_a_no_grant_is_cut_to_300_characters(self):
        class NoGrant:
            def __init__(self, why):
                self.why = why

        self.install(no_grant=NoGrant, status=200, body=json.dumps({"ok": False, "kind": "command", "why": "x" * 900}).encode())
        self.assertEqual(self.plugin.grant("deployer", "echo hi", {}).why, "x" * 300)

    def test_the_reason_of_a_no_grant_is_one_line(self):
        self.install(no_grant=lambda why: why, status=200, body=json.dumps({"ok": False, "kind": "command", "why": "first\nsecond\t third e\u202en\u200bd\x00x"}).encode())
        self.assertEqual(self.plugin.grant("deployer", "echo hi", {}), "first second third end x")

    def test_a_general_refusal_abstains_even_with_no_grant(self):
        # no kind: "no running run waits for role X", "the run has no go", "several running runs wait" — silence, no noise
        for why in ("no running run waits for role deployer", "the run has no go", "several running runs wait for deployer: run-1, run-2"):
            self.install(no_grant=lambda why: ("no", why), status=200, body=json.dumps({"ok": False, "why": why, "run": "run-1"}).encode())
            self.assertIsNone(self.plugin.grant("deployer", "echo hi", {}), why)
        self.install(no_grant=lambda why: ("no", why), status=200, body=json.dumps({"ok": False, "kind": "other", "why": "x"}).encode())
        self.assertIsNone(self.plugin.grant("deployer", "echo hi", {}))

    def test_ok_false_without_no_grant_in_ai_most_abstains(self):
        self.install(status=200, body=json.dumps({"ok": False, "kind": "command", "why": "the command is not of step 0100"}).encode())
        self.assertIsNone(self.plugin.grant("deployer", "echo hi", {}))

    def test_ok_false_without_a_why_abstains_even_with_no_grant(self):
        for body in ({"ok": False, "kind": "command"}, {"ok": False, "kind": "command", "why": "  "}, {"ok": False, "kind": "command", "why": 7}):
            self.install(no_grant=lambda why: ("no", why), status=200, body=json.dumps(body).encode())
            self.assertIsNone(self.plugin.grant("deployer", "echo hi", {}), body)

    def test_a_failing_no_grant_abstains(self):
        def broken(why):
            raise ValueError("no")

        self.install(no_grant=broken, status=200, body=json.dumps({"ok": False, "kind": "command", "why": "a reason"}).encode())
        self.assertIsNone(self.plugin.grant("deployer", "echo hi", {}))

    def test_ok_true_is_not_a_no_grant(self):
        self.install(no_grant=lambda why: ("no", why), status=200, body=json.dumps({"ok": True, "why": "covered"}).encode())
        self.assertEqual(self.plugin.grant("deployer", "echo hi", {}), "ai-playbooks: covered")

    def test_a_non_2xx_answer_with_a_why_stays_silent(self):
        self.install(no_grant=lambda why: ("no", why), status=500, body=json.dumps({"ok": False, "kind": "command", "why": "a reason"}).encode())
        self.assertIsNone(self.plugin.grant("deployer", "echo hi", {}))

    def test_ok_true_without_a_why_abstains(self):
        self.install(status=200, body=json.dumps({"ok": True, "why": "  "}).encode())
        self.assertIsNone(self.plugin.grant("deployer", "echo hi", {}))

    def test_http_error_abstains(self):
        self.install(status=500, body=json.dumps({"ok": True, "why": "would cover"}).encode())
        self.assertIsNone(self.plugin.grant("deployer", "echo hi", {}))

    def test_call_error_abstains(self):
        self.install(error=OSError("no answer"))
        self.assertIsNone(self.plugin.grant("deployer", "echo hi", {}))

    def test_bad_json_abstains(self):
        self.install(status=200, body=b"not json")
        self.assertIsNone(self.plugin.grant("deployer", "echo hi", {}))

    def test_a_body_that_is_not_an_object_abstains(self):
        self.install(status=200, body=b'["ok"]')
        self.assertIsNone(self.plugin.grant("deployer", "echo hi", {}))


    def test_a_plain_command_makes_one_call_without_reserve(self):
        for body in ({"ok": True, "why": "covered: step's command", "run": "run-1", "step": "0100"},
                     {"ok": True, "why": "covered: step's command", "run": "run-1", "step": "0100", "once": ""}):
            self.install(status=200, body=json.dumps(body).encode())
            self.assertEqual(self.plugin.grant("ops", "echo hi", {}), "ai-playbooks: covered: step's command")
            self.assertEqual(len(self.fake.calls), 1)
            self.assertNotIn("reserve", self.fake.calls[0]["path"])

    def test_a_one_time_operation_checks_then_reserves(self):
        ok = json.dumps({"ok": True, "why": "covered: step's command", "run": "run-1", "step": "0100", "once": "probe"}).encode()
        self.install(answers=[(200, ok), (200, ok)])
        command = "bin/dedic-ssh 19511041 hostname -s"
        self.assertEqual(self.plugin.grant("ops", command, {}), "ai-playbooks: covered: step's command")
        self.assertEqual(len(self.fake.calls), 2)
        c1, c2 = self.fake.calls
        self.assertNotIn("reserve", c1["path"])
        self.assertIn("reserve=1", c2["path"])
        q1 = urllib.parse.parse_qs(urllib.parse.urlsplit(c1["path"]).query)
        q2 = urllib.parse.parse_qs(urllib.parse.urlsplit(c2["path"]).query)
        self.assertEqual(q1.get("command"), [command])
        self.assertEqual(q2.get("command"), [command])
        self.assertEqual(q2.get("reserve"), ["1"])
        self.assertEqual(q1.get("role"), q2.get("role"))

    def test_a_refused_reserve_returns_the_reason(self):
        class NoGrant:
            def __init__(self, why):
                self.why = why

            def __bool__(self):
                return False

        check = json.dumps({"ok": True, "why": "covered", "run": "run-1", "step": "0100", "once": "probe"}).encode()
        why = "the command is not of step 0100 of run run-1: the operation «probe» is one-time: its permit was given to alice at 2027-01-01 12:00 UTC"
        refused = json.dumps({"ok": False, "kind": "command", "why": why, "run": "run-1", "step": "0100"}).encode()
        self.install(no_grant=NoGrant, answers=[(200, check), (200, refused)])
        got = self.plugin.grant("ops", "bin/dedic-ssh 19511041 hostname -s", {})
        self.assertIsInstance(got, NoGrant)
        self.assertFalse(got)
        self.assertEqual(got.why, why)
        self.assertEqual(len(self.fake.calls), 2)
        self.assertIn("reserve=1", self.fake.calls[1]["path"])

    def test_a_malformed_once_abstains_without_a_grant_or_a_reserve(self):
        for once in (True, 7, ["probe"], {"name": "probe"}):
            self.install(status=200, body=json.dumps({"ok": True, "why": "covered: step's command", "once": once}).encode())
            self.assertIsNone(self.plugin.grant("ops", "echo hi", {}), once)
            self.assertEqual(len(self.fake.calls), 1, once)
            self.assertNotIn("reserve", self.fake.calls[0]["path"])

    def test_a_granted_reserve_must_name_the_one_time_operation(self):
        check = json.dumps({"ok": True, "why": "covered", "run": "run-1", "step": "0100", "once": "probe"}).encode()
        for reserve in ({"ok": True, "why": "covered"},
                        {"ok": True, "why": "covered", "once": True},
                        {"ok": True, "why": "covered", "once": ""},
                        {"ok": True, "why": "covered", "once": "scan"}):
            self.install(answers=[(200, check), (200, json.dumps(reserve).encode())])
            self.assertIsNone(self.plugin.grant("ops", "bin/dedic-ssh 19511041 hostname -s", {}), reserve)
            self.assertEqual(len(self.fake.calls), 2)

    def test_a_reserve_that_fails_abstains_without_a_retry(self):
        check = json.dumps({"ok": True, "why": "covered", "run": "run-1", "step": "0100", "once": "probe"}).encode()
        for second in ((500, check), (200, b"not json"), (200, json.dumps({"ok": False, "why": "the run has no go"}).encode())):
            self.install(answers=[(200, check), second])
            self.assertIsNone(self.plugin.grant("ops", "bin/dedic-ssh 19511041 hostname -s", {}))
            self.assertEqual(len(self.fake.calls), 2)

    def test_a_refused_check_makes_no_reserve_call(self):
        class NoGrant:
            def __init__(self, why):
                self.why = why

            def __bool__(self):
                return False

        refused = json.dumps({"ok": False, "kind": "command", "why": "not in the frame", "run": "run-1", "step": "0100"}).encode()
        self.install(no_grant=NoGrant, status=200, body=refused)
        got = self.plugin.grant("ops", "bin/dedic-ssh 19511041 hostname -s", {})
        self.assertEqual(got.why, "not in the frame")
        self.assertEqual(len(self.fake.calls), 1)
        self.assertNotIn("reserve", self.fake.calls[0]["path"])

    def test_a_step_mark_asks_the_mandate_for_its_run(self):
        self.install(status=200, body=json.dumps({"ok": True, "why": "the grant #1 to role ops covers the command: step's mark", "run": "run-37bd56371c68", "step": "0100-spec"}).encode())
        command = "aipb playbook start run-37bd56371c68 0100-spec"
        reason = self.plugin.grant("ops", command, {})
        self.assertEqual(reason, "ai-playbooks: the grant #1 to role ops covers the command: step's mark")
        q = urllib.parse.parse_qs(urllib.parse.urlsplit(self.fake.calls[0]["path"]).query)
        self.assertEqual(q.get("role"), ["ops"])
        self.assertEqual(q.get("command"), [command])
        self.assertEqual(q.get("run"), ["run-37bd56371c68"])

    def test_every_mark_verb_names_its_run(self):
        for verb in ("start", "done", "fail", "wait", "stop", "decide", "choose"):
            self.install(status=200, body=b'{"ok": true, "why": "covered"}')
            self.plugin.grant("ops", "aipb playbook %s run-37bd56371c68 0100-spec" % verb, {})
            q = urllib.parse.parse_qs(urllib.parse.urlsplit(self.fake.calls[0]["path"]).query)
            self.assertEqual(q.get("run"), ["run-37bd56371c68"], verb)

    def test_a_command_that_is_no_mark_names_no_run(self):
        for command in ("aipb playbook show run-37bd56371c68", "aipb playbook start run-37bd56371c6 0100-spec",
                        "aipb playbook start run-37BD56371C68 0100-spec", "echo aipb run-37bd56371c68"):
            self.install(status=200, body=b'{"ok": true, "why": "covered"}')
            self.plugin.grant("ops", command, {})
            q = urllib.parse.parse_qs(urllib.parse.urlsplit(self.fake.calls[0]["path"]).query)
            self.assertNotIn("run", q, command)

    def test_a_choose_mark_names_its_run(self):
        # a `choose` mark of a variant step names its run, with its variant and a trailing --attempt plain words
        for command in ("aipb playbook choose run-37bd56371c68 0400-install fresh --why \"first attempt\"",
                        "aipb playbook done run-37bd56371c68 0400-install --attempt 2 --variant repair --proof \"ok\""):
            self.install(status=200, body=b'{"ok": true, "why": "covered"}')
            self.plugin.grant("ops", command, {})
            q = urllib.parse.parse_qs(urllib.parse.urlsplit(self.fake.calls[0]["path"]).query)
            self.assertEqual(q.get("run"), ["run-37bd56371c68"], command)

    def test_the_grant_with_a_choose_mark_still_names_its_run_among_several_running_runs(self):
        self.install(status=200, body=json.dumps({"ok": False, "why": "several running runs wait for ops: run-37bd56371c68, run-8cbb9f573010"}).encode())
        command = "aipb playbook choose run-37bd56371c68 0400-install fresh --why \"first attempt\""
        self.assertIsNone(self.plugin.grant("ops", command, {}))
        q = urllib.parse.parse_qs(urllib.parse.urlsplit(self.fake.calls[0]["path"]).query)
        self.assertEqual(q.get("run"), ["run-37bd56371c68"])

    def test_a_command_with_a_mark_in_the_middle_names_the_run(self):
        self.install(status=200, body=b'{"ok": true, "why": "covered"}')
        self.plugin.grant("ops", "cd /srv && aipb playbook done run-37bd56371c68 0100-spec", {})
        q = urllib.parse.parse_qs(urllib.parse.urlsplit(self.fake.calls[0]["path"]).query)
        self.assertEqual(q.get("run"), ["run-37bd56371c68"])

    def test_two_runs_waiting_abstain_without_the_run_and_grant_with_it(self):
        self.install(status=200, body=json.dumps({"ok": False, "why": "several running runs wait for ops: run-37bd56371c68, run-8cbb9f573010"}).encode())
        self.assertIsNone(self.plugin.grant("ops", "echo hi", {}))
        self.assertNotIn("run=", self.fake.calls[0]["path"])
        self.fake.body = json.dumps({"ok": True, "why": "the grant covers the command: step's mark", "run": "run-37bd56371c68", "step": "0100-spec"}).encode()
        self.assertEqual(self.plugin.grant("ops", "aipb playbook start run-37bd56371c68 0100-spec", {}),
                         "ai-playbooks: the grant covers the command: step's mark")
        self.assertIn("run=run-37bd56371c68", self.fake.calls[1]["path"])


if __name__ == "__main__":
    unittest.main()
