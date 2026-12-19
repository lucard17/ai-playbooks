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

    def __init__(self, status=200, body=None, error=None):
        self.status, self.body, self.error = status, body, error
        self.calls = []

    def call(self, role, via, method, path, data, timeout):
        self.calls.append({"role": role, "via": via, "method": method, "path": path, "data": data, "timeout": timeout})
        if self.error is not None:
            raise self.error
        return self.status, self.body


class PlaybooksPlugin(unittest.TestCase):
    def setUp(self):
        self._saved = {k: sys.modules.get(k) for k in ("aimost", "aimost.cli_api")}
        self.plugin = load_plugin()
        self.fake = None

    def tearDown(self):
        for k, v in self._saved.items():
            if v is None:
                sys.modules.pop(k, None)
            else:
                sys.modules[k] = v

    def install(self, **kw):
        self.fake = Fake(**kw)
        aimost = types.ModuleType("aimost")
        aimost.cli_api = self.fake
        sys.modules["aimost"] = aimost
        sys.modules["aimost.cli_api"] = self.fake

    def test_name_version_and_kinds(self):
        self.assertEqual(self.plugin.NAME, "playbooks")
        self.assertEqual(self.plugin.VERSION, "0.1.0")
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


if __name__ == "__main__":
    unittest.main()
