"""Test isolation and a fake `aimost`: every test gets its own state, config, transcripts and /proc.

The fake ai-most CLI is a script driven by <tmp>/aimost.json (see `Isolated.aimost`): every call that does something is
appended to <tmp>/bridge.log as the line the tool sent (`inbox put devops <text> …`, `confirm --spec -` followed by the
spec); the read-only questions (`inbox name|known|alive`) go to <tmp>/queries instead.
"""

from __future__ import annotations

import json
import os
import shutil
import sys
import tempfile
import types
import textwrap
import unittest

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SRC = os.path.join(ROOT, "src")
if SRC not in sys.path:
    sys.path.insert(0, SRC)

FAKE_AIMOST = textwrap.dedent('''\
    #!/usr/bin/env python3
    import json, os, sys
    T = os.environ["AIPB_TEST_DIR"]
    args = sys.argv[1:]
    conf = json.load(open(os.path.join(T, "aimost.json")))
    def log(name, text):
        with open(os.path.join(T, name), "a") as f:
            f.write(text)
    if args[:2] == ["inbox", "name"]:
        log("queries", " ".join(args) + "\\n")
        name = conf.get("names", {}).get(args[2] if len(args) > 2 else "")
        if name is None:
            if conf.get("noisy"):  # a failure that still says something: its text is not a name
                print("error: no such session")
            sys.exit(1)
        print(name); sys.exit(0)
    if args[:2] == ["inbox", "alive"]:
        log("queries", " ".join(args) + "\\n")
        if conf.get("alive") is None:
            print("aimost inbox: error: invalid choice: 'alive'", file=sys.stderr); sys.exit(2)
        sys.exit(0 if args[2] in conf["alive"] else 1)
    if args[:2] == ["inbox", "known"]:
        log("queries", " ".join(args) + "\\n")
        known = conf.get("known")  # None — a build without the subcommand
        if known is None:
            print("aimost inbox: error: invalid choice: 'known'", file=sys.stderr); sys.exit(2)
        if known == "error":
            print(json.dumps({"error": "boom"})); sys.exit(2)
        for a in args[2:]:
            if a in conf.get("invalid", []):  # what ai-most says of a name that cannot be a role
                print("aimost inbox: bad role name '%s'" % a, file=sys.stderr); sys.exit(2)
        roles = [a for a in args[2:] if not a.startswith("--") and a not in conf.get("omit", [])]
        out = {}
        for r in roles:
            e = known.get(r, {"inbox": False, "in_registry": False, "relaunch": None, "adapter": "claude", "has_resume_session": False, "wakes_closed": False})
            out[r] = e
        shape = conf.get("shape", "list")  # the one ai-most prints: an array, `role` first, in argument order
        rows = [dict(role=k, **v) if not conf.get("no_role_field") else dict(v) for k, v in out.items()]
        if shape == "list":
            print(json.dumps(rows))
        elif shape == "lines":
            for r in rows:
                print(json.dumps(r))
        elif shape == "keyed":
            print(json.dumps(out))
        else:
            print(json.dumps({"roles": out}))
        sys.exit(0 if all(v.get("wakes_closed") for v in out.values()) else 1)
    if args[:1] == ["confirm"] and "--json" in args and conf.get("no_json_flag"):  # ai-most before 0.2.0: posts nothing
        log("rejected", " ".join(args) + "\\n")
        print("aimost confirm: error: unrecognized arguments: --json", file=sys.stderr); sys.exit(2)
    if args[:1] == ["api"]:
        reply = conf.get("api")  # None: an ai-most build without the call
        if reply is None:
            if conf.get("old_style") == "argparse":  # the earlier builds
                print("aimost: error: argument command: invalid choice: 'api' (choose from 'inbox', 'post', 'confirm')", file=sys.stderr)
            else:  # what `aimost nosuchcmd` prints today
                print("aimost: unknown command 'api' (commands: activity, admin, agents, bot, channel, commands, confirm, inbox, post)", file=sys.stderr)
            sys.exit(2)
        body = sys.stdin.read() if "--data" in args else ""
        log("api.log", json.dumps({"args": args, "body": body, "role": os.environ.get("AIMOST_ROLE")}) + "\\n")
        route = reply.get("routes", {}).get(args[1] + " " + args[2], reply)
        if route.get("stdout"):
            print(route["stdout"])
        if route.get("stderr"):
            print(route["stderr"], file=sys.stderr)
        sys.exit(route.get("rc", 0))
    if args[:2] == ["post", "--help"]:  # the help names `--why` in the build that has it (0.2.35 and later)
        if conf.get("help_unreadable"):
            sys.exit(1)
        print("aimost post [--channel <name>] [--thread <root_id>|--new-thread]" + ("" if conf.get("old_why") else ' [--why "<reason>"]'))
        sys.exit(0)
    if args[:1] == ["post"]:  # ai-most 0.2.35: a post that opens a thread or goes into a thread says why, else exit 2, nothing posted
        why = args[args.index("--why") + 1] if "--why" in args and args.index("--why") + 1 < len(args) else None
        if "--why" in args and conf.get("old_why"):  # the real old one: its own parser stops at the unknown flag, exit 2, no word of it
            log("rejected", " ".join(args) + "\\n")
            print("aimost post: one text argument (quote it); see --help", file=sys.stderr); sys.exit(2)
        if ("--new-thread" in args or "--thread" in args) and not why and not conf.get("old_why"):
            log("refused", "post without --why: " + " ".join(args) + "\\n")
            print("aimost post: a post that starts a thread names why (--why \\"<reason>\\")", file=sys.stderr); sys.exit(2)
        if why is not None:  # kept apart: the log of what was sent stays the line of the post itself
            log("whys", why + "\\n")
            i = args.index("--why")
            args = args[:i] + args[i + 2:]
    log("bridge.log", " ".join(args) + "\\n")
    if args[:1] == ["confirm"]:
        body = sys.stdin.read()
        log("bridge.log", body + "\\n")
        sys.path.insert(0, "@TESTS@")
        import ai_most_confirm_rules  # the rules of the real ai-most, see that file
        try:
            errs = ai_most_confirm_rules.check(json.loads(body))
        except ValueError:
            errs = ["not JSON"]
        if errs:  # the real one: nothing is posted, code 4
            log("refused", json.dumps(errs) + "\\n")
            print("aimost confirm: the description is not in form: " + "; ".join(errs), file=sys.stderr)
            sys.exit(4)
        if "--json" in args and conf.get("confirm_seq"):  # one answer per call, the last one repeats (a card burnt by a press)
            counter = os.path.join(os.environ["AIPB_TEST_DIR"], "confirm.n")
            n = int(open(counter).read()) if os.path.exists(counter) else 0
            open(counter, "w").write(str(n + 1))
            seq = conf["confirm_seq"]
            print(json.dumps(dict(seq[min(n, len(seq) - 1)], answer="yes")))
            sys.exit(0)
        if "--json" in args and conf.get("confirm_json") is not None:
            out = conf["confirm_json"]  # ai-most: one object for both outcomes, "answer" says yes (exit 0) or no (exit 1)
            if isinstance(out, dict):
                out = dict(out, answer="yes" if conf.get("rc", 0) == 0 else "no")
            print(out if isinstance(out, str) else json.dumps(out))
        elif "--json" in args and conf.get("confirm_stdout"):
            print(conf["confirm_stdout"])  # raw text, as it is
        elif "--json" not in args and conf.get("confirm_id"):
            print(conf["confirm_id"])
    if args[:1] == ["post"] and "--new-thread" in args:
        print("posted abcdefghijklmnopqrstuvwxyz")
    log("envs", json.dumps({"AIMOST_ROLE": os.environ.get("AIMOST_ROLE")}) + "\\n")
    if conf.get("stderr"):
        print(conf["stderr"], file=sys.stderr)
    if args[:1] == ["post"]:  # a post has its own code, `post_rc` (0 unless a test says): `rc` is the answer of the press
        sys.exit(conf.get("post_rc", 0))
    sys.exit(conf.get("rc", 0))
''')

SID = "11111111-2222-3333-4444-555555555555"


class Isolated(unittest.TestCase):
    """Temp dir with state, config, projects and /proc; a fake `aimost`; helpers."""

    ENV_KEYS = ("AIPB_STATE_DIR", "AIPB_DATA_DIR", "AIPB_CONFIG_HOME", "AIPB_PROJECTS", "AIPB_PROC", "AIPB_TEST_DIR",
                "AIPB_AIMOST", "AIPB_NOW", "AIPB_LEGACY_DATA", "AIPB_LEGACY_CONFIG", "AIMOST_ROLE", "CLAUDE_PROJECT_DIR",
                "CLAUDE_CODE_SESSION_ID", "CLAUDE_CONFIG_DIR", "XDG_RUNTIME_DIR", "XDG_STATE_HOME", "XDG_CONFIG_HOME",
                "AIA_DATA_DIR", "AIA_CONFIG_HOME", "AIMOST_CONFIG_DIR")

    def setUp(self):
        # on macOS the temp dir sits under /var, a symlink to /private/var: build every expectation from the resolved one
        self.tmp = os.path.realpath(tempfile.mkdtemp(prefix="aipb-test-"))
        self._env = {k: os.environ.get(k) for k in self.ENV_KEYS}
        for k in self.ENV_KEYS:
            os.environ.pop(k, None)
        self.project = os.path.join(self.tmp, "project")
        os.makedirs(self.project)
        for d in ("state", "config", "projects/p", "proc"):
            os.makedirs(os.path.join(self.tmp, d), exist_ok=True)
        os.environ.update({
            "AIPB_TEST_DIR": self.tmp,
            "AIPB_STATE_DIR": os.path.join(self.tmp, "state"),
            "AIPB_DATA_DIR": os.path.join(self.tmp, "data"),
            "AIPB_CONFIG_HOME": os.path.join(self.tmp, "config"),
            "AIPB_PROJECTS": os.path.join(self.tmp, "projects"),
            "AIPB_PROC": os.path.join(self.tmp, "proc"),
            "AIPB_LEGACY_DATA": os.path.join(self.tmp, "legacy-data"),      # never the machine's own old state
            "AIPB_LEGACY_CONFIG": os.path.join(self.tmp, "legacy-config.json"),
            "CLAUDE_PROJECT_DIR": self.project,
            "AIMOST_CONFIG_DIR": os.path.join(self.tmp, "no-aimost-config"),  # never the machine's own bots
            "AIPB_AIMOST": "-",  # no bridge unless a test installs the fake with `self.aimost()`
        })
        self.aimost_path = os.path.join(self.tmp, "aimost")
        with open(self.aimost_path, "w") as f:
            f.write(FAKE_AIMOST.replace("@TESTS@", os.path.dirname(os.path.abspath(__file__))))
        os.chmod(self.aimost_path, 0o755)
        self.aimost_conf = {}
        self._save_aimost()
        from aipb import bridge, plan_cards
        bridge.reset_notes()
        # the timer pass starts a detached `ask`; tests record the order and never start a process
        self.spawned = []
        self.spawn_pid = 0
        self._spawn = plan_cards.spawn_ask
        plan_cards.spawn_ask = self._fake_spawn

    def _fake_spawn(self, name, n, rec_key):
        self.spawned.append((name, str(n), rec_key))
        return types.SimpleNamespace(pid=self.spawn_pid or os.getpid())

    def tearDown(self):
        from aipb import plan_cards
        plan_cards.spawn_ask = self._spawn
        for k, v in self._env.items():
            if v is None:
                os.environ.pop(k, None)
            else:
                os.environ[k] = v
        refused = os.path.join(self.tmp, "refused")  # the fake applies ai-most's rules to every card (ai_most_confirm_rules)
        seen = open(refused).read() if os.path.exists(refused) else ""
        shutil.rmtree(self.tmp, ignore_errors=True)
        if seen:
            self.fail("ai-most would refuse a post or a card of this test: " + seen)

    # the fake aimost
    def _save_aimost(self):
        with open(os.path.join(self.tmp, "aimost.json"), "w") as f:
            json.dump(self.aimost_conf, f)

    def aimost(self, rc: int = 0, **conf) -> str:
        """Install the fake `aimost` (exit code `rc` for what it is asked to do); conf: names {sid: name}, alive [names] or
        None (no such subcommand), known {role: entry} / None (no such subcommand) / "error", shape roles|list|keyed|lines, omit [roles left out of the answer], no_role_field, noisy, stderr, confirm_json (what `confirm --json` prints: a dict or raw text), confirm_seq (a list of such dicts, one per call, answer yes), confirm_id (what a plain confirm prints), no_json_flag (an ai-most that refuses --json); api {rc, stdout, stderr, routes: {"METHOD /path": {...}}} or None (no `aimost api` — an old ai-most)."""
        self.aimost_conf = dict(conf, rc=rc)
        self._save_aimost()
        os.environ["AIPB_AIMOST"] = self.aimost_path
        return os.path.join(self.tmp, "bridge.log")

    def sent(self) -> str:
        path = os.path.join(self.tmp, "bridge.log")
        return self.read(path) if os.path.exists(path) else ""

    def whys(self) -> list:
        """The reasons (`--why`) of the posts the fake took, in order."""
        path = os.path.join(self.tmp, "whys")
        return self.read(path).splitlines() if os.path.exists(path) else []

    def api_calls(self) -> list:
        """The calls of `aimost api` the fake received: [{args, body, role}]."""
        path = os.path.join(self.tmp, "api.log")
        return [json.loads(l) for l in self.read(path).splitlines()] if os.path.exists(path) else []

    def queries(self) -> str:
        path = os.path.join(self.tmp, "queries")
        return self.read(path) if os.path.exists(path) else ""

    def config(self, data: dict, user: bool = False):
        path = os.path.join(self.tmp, "config", "config.json") if user else os.path.join(
            self.project, ".claude", "ai-playbooks.json")
        os.makedirs(os.path.dirname(path), exist_ok=True)
        old = {}
        if os.path.exists(path):
            with open(path) as f:
                old = json.load(f)
        with open(path, "w") as f:
            json.dump(_deep(old, data), f)

    @staticmethod
    def read(path: str) -> str:
        with open(path, encoding="utf-8") as f:
            return f.read()

    @staticmethod
    def write(path: str, text: str) -> None:
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, "w", encoding="utf-8") as f:
            f.write(text)

    def log(self, component: str = "playbook") -> str:
        path = os.path.join(self.tmp, "state", component + ".log")
        return self.read(path) if os.path.exists(path) else ""

    # transcripts
    def transcript(self, sid: str, records: list) -> str:
        path = os.path.join(self.tmp, "projects", "p", sid + ".jsonl")
        with open(path, "a") as f:
            for r in records:
                f.write(json.dumps(r) + "\n")
        return path

    def named(self, sid: str, name: str) -> str:
        return self.transcript(sid, [{"type": "custom-title", "customTitle": name}])

    # /proc
    def proc(self, pid: int, ppid: int, argv: list):
        d = os.path.join(self.tmp, "proc", str(pid))
        os.makedirs(d, exist_ok=True)
        with open(os.path.join(d, "status"), "w") as f:
            f.write("Name:\t%s\nPPid:\t%d\n" % (os.path.basename(argv[0]), ppid))
        with open(os.path.join(d, "cmdline"), "wb") as f:
            f.write(b"".join(a.encode() + b"\0" for a in argv))

    def claude_above(self, argv: list):
        """This test process runs under a `claude` process started with `argv` (the role of a copy is its `--agent`)."""
        self.proc(os.getpid(), 5000, ["python3"])
        self.proc(5000, 1, argv)


def _deep(a: dict, b: dict) -> dict:
    out = dict(a)
    for k, v in b.items():
        out[k] = _deep(out.get(k) or {}, v) if isinstance(v, dict) and isinstance(out.get(k), dict) else v
    return out
