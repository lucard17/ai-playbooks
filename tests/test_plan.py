"""plan spec — agreed plans: format and check (task 1), store (task 2), CLI (task 3), the person's commands (task 4)."""

import hashlib
import json
import re
import unittest

from helpers import Isolated  # noqa: F401  (later tasks)

import os

import io
from contextlib import redirect_stderr, redirect_stdout

from aipb import plan as cli
from aipb import plan_format as pf
from aipb import plan_store as ps

EXAMPLE = """# Playbook: builder inside ai-most
Goal: the builder page opens in the personal chat, the CLI writes to the shared service.

Notes are free text.

| # | Step | Who | After | Done when | If not |
|---|------|-----|-------|-----------|--------|
| 1 | Mattermost plugin for builder: code and regression | builder | | CI green on the PR, PR merged | fix 2 |
| 2 | /plan command in the bridge | ai-most | | CI green on the PR, PR merged | fix 2: then ask |
| 3 | roll out to the personal server | devops | 1, 2 | `curl -s https://x/healthz` returns 200 | rollback |
| 4 | look at the page | alice | 3 | "ok" from alice | stop |
"""
KNOWN = {"builder", "ai-most", "devops"}
PEOPLE = {"alice"}
WORDS = ["green", "merged", "deployed", "enabled", "passes", "returns", "exists", '"ok" from']


def problems(text, known=KNOWN, people=PEOPLE):
    plan, errors = pf.parse(text)
    return errors + (pf.check(plan, known, people, WORDS) if plan else [])


class Parse(unittest.TestCase):
    def test_example(self):
        plan, errors = pf.parse(EXAMPLE)
        self.assertEqual(errors, [])
        self.assertEqual(plan["title"], "builder inside ai-most")
        self.assertTrue(plan["goal"].startswith("the builder page"))
        self.assertEqual([s["num"] for s in plan["steps"]], [1, 2, 3, 4])
        s3 = plan["steps"][2]
        self.assertEqual((s3["who"], s3["after"], s3["if_not"]["kind"]), ("devops", [1, 2], "rollback"))
        self.assertEqual(plan["steps"][0]["if_not"], {"kind": "fix", "n": 2, "text": ""})
        self.assertEqual(plan["steps"][1]["if_not"], {"kind": "fix", "n": 2, "text": "then ask"})
        self.assertEqual(problems(EXAMPLE), [])

    def test_escaped_pipe(self):
        text = EXAMPLE.replace("look at the page", "look at a \\| b")
        plan, _ = pf.parse(text)
        self.assertEqual(plan["steps"][3]["what"], "look at a | b")

    def test_missing_parts(self):
        self.assertTrue(any("title" in p for p in problems(EXAMPLE.replace("# Playbook: builder inside ai-most\n", ""))))
        self.assertTrue(any("Goal" in p for p in problems(EXAMPLE.replace("Goal:", "Aim:"))))
        no_table = EXAMPLE.split("| # |")[0]
        self.assertTrue(any("table" in p for p in problems(no_table)))

    def test_sha_is_of_the_exact_bytes(self):
        self.assertEqual(pf.sha(EXAMPLE), hashlib.sha256(EXAMPLE.encode("utf-8")).hexdigest())
        self.assertNotEqual(pf.sha(EXAMPLE), pf.sha(EXAMPLE + " "))


class Check(unittest.TestCase):
    def row(self, n, who="devops", after="", done="CI green", if_not="stop"):
        return "| %s | step %s | %s | %s | %s | %s |\n" % (n, n, who, after, done, if_not)

    def plan(self, *rows):
        return "# Playbook: t\nGoal: g\n\n| # | Step | Who | After | Done when | If not |\n|---|---|---|---|---|---|\n" + "".join(rows)

    def test_duplicate_number(self):
        self.assertTrue(any("step 1" in p and "repeat" in p for p in problems(self.plan(self.row(1), self.row(1)))))

    def test_unknown_actor(self):
        out = problems(self.plan(self.row(1, who="ghost")))
        self.assertTrue(any("ghost" in p for p in out), out)

    def test_after_missing_step(self):
        out = problems(self.plan(self.row(1, after="7")))
        self.assertTrue(any("7" in p and "no such step" in p for p in out), out)

    def test_cycle(self):
        out = problems(self.plan(self.row(1, after="2"), self.row(2, after="1")))
        self.assertTrue(any("cycle" in p for p in out), out)

    def test_bad_if_not(self):
        out = problems(self.plan(self.row(1, if_not="retry")))
        self.assertTrue(any("If not" in p for p in out), out)
        self.assertTrue(problems(self.plan(self.row(1, if_not="fix x"))))

    def test_done_when_must_be_checkable(self):
        out = problems(self.plan(self.row(3, done="works well")))
        self.assertIn("step 3: 'Done when' cannot be checked — give a number, a link, a command or a state", out)
        for ok in ["returns 200", "see https://ci.example/run/1", "`make test` passes", "CI green",
                   '"ok" from alice', "3 hosts", "PR merged"]:
            self.assertEqual(problems(self.plan(self.row(1, done=ok))), [], ok)

    def test_optional_columns_and_header(self):
        head = "# Playbook: t\nGoal: g\nCurator: %s\nActors: %s\n\n| # | Step | Who | After | Done when | If not | %s |\n|---|---|---|---|---|---|---|\n"
        bad = problems(head % ("devops", "devops=loud", "Within") + "| 1 | x | devops | | CI green | stop | soon |\n")
        self.assertTrue(any("Within 'soon'" in p for p in bad), bad)
        self.assertTrue(any("devops=loud" in p for p in bad), bad)
        bad = problems(head % ("ghost", "devops=chat", "Confirm") + "| 1 | x | devops | | CI green | stop | maybe |\n")
        self.assertTrue(any("Confirm 'maybe'" in p for p in bad), bad)
        self.assertTrue(any("unknown curator 'ghost'" in p for p in bad), bad)
        bad = problems(head % ("devops", "stranger=chat", "Within") + "| 1 | x | devops | | CI green | stop | 2h |\n")
        self.assertTrue(any("stranger is neither" in p for p in bad), bad)
        self.assertTrue(problems(head % ("devops", "devops=chat", "Colour") + "| 1 | x | devops | | CI green | stop | red |\n"))

    def test_empty_actor(self):
        out = problems(self.plan(self.row(1, who="")))
        self.assertTrue(any("no actor" in p for p in out), out)


class ContractCommand(Isolated):
    def test_contract_prints_the_digest_and_json(self):
        text = """# Playbook: contract command
Goal: g
Mode: flexible

## Proposal
**Why.** a
**What changes.** b
**What does not change.** c
**Risks.** d
**Rollback.** e

```playbook
step 0100-a
  who:     builder
  say:     Does the work
  note    a note
  do      work
  ensure  `x` exits 0
  else    stop
```
"""
        path = os.path.join(self.tmp, "plans", "playbook.md")
        self.write(path, text)
        src = __import__("aipb.plan_source", fromlist=["x"])
        src_data = src.with_includes({"concept": os.path.abspath(path)})
        want = src.digest(src_data, src.files(src_data))
        rc, out, err = pb("contract", "--concept", path)
        self.assertEqual(rc, 0, err)
        self.assertEqual(out.strip(), want)
        rc, out, err = pb("contract", "--concept", path, "--json")
        self.assertEqual(rc, 0, err)
        self.assertEqual(json.loads(out), {"contract": want, "mode": "flexible", "digest": want})


class WithinWarning(unittest.TestCase):
    """`check` warns of a step with no `within:` (D83): the watchdog asks about it after StepStaleAfter; a warning, not a refusal."""

    WITHIN = EXAMPLE.replace("| # | Step | Who | After | Done when | If not |", "| # | Step | Who | After | Done when | If not | Within |") \
        .replace("|---|------|-----|-------|-----------|--------|", "|---|------|-----|-------|-----------|--------|--------|")

    def table(self, within):
        rows = []
        for line in self.WITHIN.splitlines():
            if re.match(r"^\| [0-9]+ \|", line):
                line += " %s |" % within
            rows.append(line)
        return "\n".join(rows) + "\n"

    def test_every_step_with_no_within_is_named(self):
        plan, errors = pf.parse(EXAMPLE)
        self.assertEqual(errors, [])
        got = pf.within_warnings(plan)
        self.assertEqual(len(got), 4)
        self.assertEqual(got[0], "step 1 has no within: — if it runs in the plugin, the watchdog will ask after StepStaleAfter (24h by default)")

    def test_a_step_with_a_within_is_not(self):
        plan, errors = pf.parse(self.table("2h"))
        self.assertEqual(errors, [])
        self.assertEqual(pf.within_warnings(plan), [])
        plan, _ = pf.parse(self.table("").replace("|  |", "| 2h |", 1))
        self.assertEqual(len(pf.within_warnings(plan)), 3)

    def test_a_warning_is_no_problem_for_check(self):
        self.assertEqual(problems(EXAMPLE), [])


class Store(Isolated):
    def setUp(self):
        super().setUp()
        ps.write("delivery", EXAMPLE)
        self.text, self.plan, _ = ps.read("delivery")
        self.sha = ps.digest("delivery", self.text)

    def state(self):
        return ps.fold(self.plan, ps.journal("delivery"), ps.digest("delivery", ps.read("delivery")[0]))

    def ev(self, ev, step=None, sha=None, **kw):
        return ps.append("delivery", dict({"ev": ev, "step": step, "sha": sha or self.sha, "by": "x"}, **kw))

    def test_read_back_exact_bytes(self):
        self.assertEqual(self.text, EXAMPLE)
        self.assertEqual(ps.names(), ["delivery"])

    def test_append_only(self):
        self.ev("start", 1)
        first = self.read(ps.path("delivery", "journal.jsonl"))
        self.ev("done", 1, proof="x")
        self.assertTrue(self.read(ps.path("delivery", "journal.jsonl")).startswith(first))

    def test_draft_agreed_changed(self):
        self.assertEqual(self.state()["status"], "draft")
        self.ev("approve", via="terminal")
        self.assertEqual((self.state()["status"], self.state()["current"]), ("agreed", True))
        ps.write("delivery", EXAMPLE + "| 5 | extra | devops | | CI green | stop |\n")
        st = self.state()
        self.assertEqual((st["status"], st["current"]), ("changed", False))

    def test_stopped_before_changed(self):
        self.ev("approve", via="terminal")
        self.ev("start", 1)
        self.ev("stop", 1, why="host gone")
        ps.write("delivery", EXAMPLE + "| 5 | extra | devops | | CI green | stop |\n")
        st = self.state()
        self.assertEqual((st["status"], st["current"]), ("stopped", False))

    def test_marks_and_done(self):
        self.ev("approve")
        for n in (1, 2, 3, 4):
            self.ev("start", n)
            self.ev("done", n, proof="p%d" % n)
        st = self.state()
        self.assertEqual(st["status"], "done")
        self.assertEqual(st["why"][3], "p3")

    def test_running_and_stopped(self):
        self.ev("approve")
        self.ev("start", 1)
        self.assertEqual(self.state()["status"], "running")
        self.ev("stop", 1, why="host gone")
        st = self.state()
        self.assertEqual((st["status"], st["marks"][1], st["why"][1]), ("stopped", "stop", "host gone"))

    def test_fix_rounds(self):
        self.ev("approve")
        for i in range(2):
            self.ev("start", 1)
            self.ev("fail", 1, why="red %d" % i)
            self.assertEqual(self.state()["marks"][1], "wait")
        self.ev("start", 1)
        self.ev("fail", 1, why="red again")
        st = self.state()
        self.assertEqual(st["marks"][1], "stop")
        self.assertEqual(st["why"][1], "3 rounds, limit 2: red again")

    def test_rollback_then_stop(self):
        self.ev("approve")
        self.ev("start", 3)
        self.ev("fail", 3, why="500")
        self.assertEqual(self.state()["marks"][3], "rollback")
        self.ev("rolled-back", 3)
        st = self.state()
        self.assertEqual((st["marks"][3], st["why"][3]), ("stop", "rolled back: 500"))

    def test_marks_of_other_content_do_not_count(self):
        self.ev("approve")
        self.ev("done", 1, sha="0" * 64, proof="x")
        self.assertEqual(self.state()["marks"][1], "wait")

    def test_wait_sets_its_mark_reason_and_clears_the_start(self):
        self.ev("approve")
        self.ev("start", 1)
        self.assertIn(1, self.state()["holder"])
        self.ev("wait", 1, why="require: host-b is up")
        st = self.state()
        self.assertEqual((st["marks"][1], st["why"][1], st["started"][1]), ("wait", "require: host-b is up", 0.0))
        self.assertNotIn(1, st["holder"])
        self.ev("start", 1)
        st = self.state()
        self.assertEqual((st["marks"][1], st["why"][1]), ("run", ""))

    def test_a_start_after_a_fix_round_clears_the_failure_reason(self):
        self.ev("approve")
        self.ev("start", 1)
        self.ev("fail", 1, why="red")
        self.assertEqual(self.state()["marks"][1], "wait")
        self.ev("start", 1)
        self.assertEqual((self.state()["marks"][1], self.state()["why"][1]), ("run", ""))

    def test_skip_sets_its_mark_reason_and_clears_the_holder(self):
        self.assertIn("skip", ps.MARK_EVS)
        self.ev("approve")
        self.ev("start", 1)
        self.assertIn(1, self.state()["holder"])
        self.ev("skip", 1, why="the host is already on the pin")
        st = self.state()
        self.assertEqual((st["marks"][1], st["why"][1]), ("skip", "the host is already on the pin"))
        self.assertNotIn(1, st["holder"])

    def test_names_are_not_paths(self):
        self.assertFalse(ps.valid("../x"))
        self.assertFalse(ps.valid("Big"))
        self.assertTrue(ps.valid("builder-delivery"))


def pb(*argv):
    out, err = io.StringIO(), io.StringIO()
    with redirect_stdout(out), redirect_stderr(err):
        rc = cli.main(list(argv))
    return rc, out.getvalue(), err.getvalue()


SIDS = {"builder": "a0000000-0000-0000-0000-000000000001", "ai-most": "a0000000-0000-0000-0000-000000000002",
        "worker-7": "a0000000-0000-0000-0000-000000000003"}


ROLES = {"worker-7": "devops"}  # a session that is a copy of a role


class PlanWorld(Isolated):
    def setUp(self):
        super().setUp()
        self.config({"playbook": {"people": ["alice"], "actors": ["builder", "ai-most", "devops"]}}, user=True)
        for name, sid in SIDS.items():
            self.named(sid, name)
        ps.write("delivery", EXAMPLE)

    def reads(self, name="delivery"):
        """The person reads the playbook in full, as a real flow does before the terminal agree (D79)."""
        with redirect_stdout(io.StringIO()), redirect_stderr(io.StringIO()):
            cli.show(name, True)

    def agree_prompt(self, data):
        """The person's prompt to the hook; a bare `/playbook agree <name>` comes after the person read the playbook in full (D79)."""
        m = re.match(r"^/(?:ai-playbooks:)?playbook agree (\S+)$", data.get("prompt") or "")
        if m:
            self.reads(m.group(1))
        return cli.handle_prompt(data)

    def as_(self, name):
        os.environ["CLAUDE_CODE_SESSION_ID"] = SIDS[name]
        # a copy of a role runs as `claude --agent <role> -n <name>`: the role is the `--agent` above the process
        self.claude_above(["claude", "--agent", ROLES[name], "-n", name] if name in ROLES else ["claude", "-n", name])

    def agree(self):
        text = ps.read("delivery")[0]
        ps.append("delivery", {"ev": "approve", "by": "alice", "via": "terminal", "sha": ps.digest("delivery", text)})

    def marks(self):
        _, _, _, st = cli.load("delivery")
        return st["marks"]


class Cli(PlanWorld):
    def test_new_and_check(self):
        rc, _, _ = pb("new", "fresh")
        self.assertEqual(rc, 0)
        self.assertEqual(pb("new", "fresh")[0], 1)
        self.aimost(known={})  # ai-most knows no role at all: the template's actors are nobody
        rc, _, err = pb("check", "fresh")
        self.assertEqual(rc, 1)
        self.assertIn("unknown actor", err)
        self.aimost(known={n: {"inbox": True, "wakes_closed": True} for n in ("builder", "ai-most", "devops")})
        rc, out, err = pb("check", "delivery")
        self.assertEqual(rc, 0)
        self.assertIn("/playbook agree delivery", out)
        self.assertIn("step 1 has no within: — if it runs in the plugin, the watchdog will ask after StepStaleAfter (24h by default)", err)
        self.assertIn("aipb playbook ask delivery", out)
        self.assertLess(out.index("aipb playbook ask delivery"), out.index("/playbook agree delivery"))  # the card first, the terminal last
        self.assertEqual(pb("new", "../evil")[0], 2)

    def test_start_refused_until_agreed(self):
        self.as_("builder")
        rc, _, err = pb("start", "delivery", "1")
        self.assertEqual(rc, 1)
        self.assertIn("not agreed (draft)", err)

    def test_edit_after_agreement_withdraws_it(self):
        self.agree()
        ps.write("delivery", EXAMPLE.replace("fix 2 |", "fix 9 |", 1))
        self.as_("builder")
        rc, _, err = pb("start", "delivery", "1")
        self.assertEqual(rc, 1)
        self.assertIn("changed after the agreement", err)

    def test_only_the_actor(self):
        self.agree()
        self.as_("ai-most")
        rc, _, err = pb("start", "delivery", "1")
        self.assertEqual(rc, 1)
        self.assertIn("step 1 is builder's", err)

    def test_role_counts_as_the_actor(self):
        self.agree()
        self.as_("builder"); pb("start", "delivery", "1"); pb("done", "delivery", "1", "--proof", "ci/1")
        self.as_("ai-most"); pb("start", "delivery", "2"); pb("done", "delivery", "2", "--proof", "ci/2")
        self.as_("worker-7")
        rc, out, err = pb("start", "delivery", "3")
        self.assertEqual(rc, 0, err)
        self.assertIn("without asking", out)

    def test_predecessors_first(self):
        self.agree()
        self.as_("builder"); pb("start", "delivery", "1"); pb("done", "delivery", "1", "--proof", "ci/1")
        self.as_("worker-7")
        rc, _, err = pb("start", "delivery", "3")
        self.assertEqual(rc, 1)
        self.assertIn("waits for step 2", err)

    def test_done_needs_proof_and_a_running_step(self):
        self.agree()
        self.as_("builder")
        self.assertEqual(pb("done", "delivery", "1")[0], 2)  # a proof is required
        self.assertEqual(pb("done", "delivery", "1", "--proof", "  ")[0], 2)
        self.assertEqual(pb("done", "delivery", "1", "--proof", "https://ci/1")[0], 0)  # the first mark of a short step
        self.assertEqual(self.marks()[1], "done")
        self.assertEqual(pb("start", "delivery", "1")[0], 1)  # done is done
        self.as_("ai-most")
        self.assertEqual(pb("done", "delivery", "2", "--proof", "https://ci/2")[0], 0)  # the first mark of another short step
        self.assertEqual(self.marks()[2], "done")

    def test_fail_with_fix_rounds(self):
        self.agree()
        self.as_("builder")
        for _ in range(2):
            pb("start", "delivery", "1")
            rc, out, _ = pb("fail", "delivery", "1", "--why", "red")
            self.assertIn("fix it and start it again", out)
        pb("start", "delivery", "1")
        rc, out, _ = pb("fail", "delivery", "1", "--why", "red")
        self.assertIn("stopped", out)
        self.assertEqual(self.marks()[1], "stop")
        self.assertEqual(pb("fail", "delivery", "1")[0], 2)

    def test_rollback_needs_confirmation(self):
        self.agree()
        for who, n in (("builder", "1"), ("ai-most", "2")):
            self.as_(who); pb("start", "delivery", n); pb("done", "delivery", n, "--proof", "ok")
        self.as_("worker-7")
        pb("start", "delivery", "3")
        rc, out, _ = pb("fail", "delivery", "3", "--why", "500 on healthz")
        self.assertIn("roll it back now", out)
        self.assertEqual(self.marks()[3], "rollback")
        self.assertEqual(pb("fail", "delivery", "3", "--why", "undone", "--rolled-back")[0], 0)
        self.assertEqual(self.marks()[3], "stop")

    def test_stop(self):
        self.agree()
        self.as_("builder")
        self.assertEqual(pb("stop", "delivery", "1", "--why", "the repo is archived")[0], 0)
        _, out, _ = pb("show", "delivery")
        self.assertIn("stopped at step 1 «Mattermost plugin for builder: code and regression» (builder): the repo is archived", out)

    def test_stop_before_edit_stays_stopped(self):
        self.agree()
        self.as_("builder")
        self.assertEqual(pb("stop", "delivery", "1", "--why", "the repo is archived")[0], 0)
        ps.write("delivery", EXAMPLE.replace("fix 2 |", "fix 9 |", 1))
        st = cli.load("delivery")[3]
        self.assertEqual((st["status"], st["current"]), ("stopped", False))
        _, out, _ = pb("show", "delivery")
        self.assertIn("stopped at step 1 «Mattermost plugin for builder: code and regression» (builder): the repo is archived", out)
        self.assertNotIn("status: changed", out)
        _, out, _ = pb("ls")
        self.assertIn("stopped", out)
        self.assertNotIn("changed", out)

    def test_person_step_is_not_a_sessions(self):
        self.agree()
        self.as_("builder")
        rc, _, err = pb("start", "delivery", "4")
        self.assertEqual(rc, 1)
        self.assertIn("a person's step", err)

    def test_show(self):
        self.agree()
        self.as_("builder"); pb("start", "delivery", "1"); pb("done", "delivery", "1", "--proof", "ci/1")
        self.as_("ai-most"); pb("start", "delivery", "2")
        rc, out, _ = pb("show", "delivery")
        self.assertEqual(rc, 0)
        self.assertIn("agreed by alice · terminal", out)
        self.assertIn("✅  1  builder", out)
        self.assertIn("▶  2  ai-most", out)
        self.assertIn("⏳  3  devops", out)
        self.assertIn("running: step 2 «/plan command in the bridge» (ai-most)", out)
        self.assertIn("ci/1", out)

    def test_ls(self):
        rc, out, _ = pb("ls")
        self.assertIn("delivery", out)
        self.assertIn("draft", out)

    def test_no_command_writes_an_agreement(self):
        for argv in (["approve", "delivery"], ["agree", "delivery"]):
            self.assertEqual(pb(*argv)[0], 2)
        self.assertEqual([r for r in ps.journal("delivery") if r.get("ev") == "approve"], [])


WAIT_PLAN = """# Playbook: wait for the condition
Goal: the work runs when its condition holds

## Proposal
**Why.** The condition is not met at once.
**What changes.** The work is done.
**What does not change.** Nothing else.
**Risks.** None.
**Rollback.** Nothing changed yet.

```playbook
step 0100-first
  who:     builder
  say:     First step
  require  host-b is up
  do       first
  ensure   `true` exits 0
  else     stop

step 0200-second
  who:     builder, ai-most
  say:     Second step
  after:   0100-first
  require  the first step is done
  do       second
  ensure   `true` exits 0
  else     stop

step 0300-plain
  who:     builder
  say:     Plain step
  after:   0200-second
  do       plain
  ensure   `true` exits 0
  else     stop

if 0400-ok: `true` exits 0
  who:     builder
  say:     Does the condition hold
  after:   0300-plain
  then
    step 0500-then
      who:     builder
      say:     Then branch
      do       then
      ensure   `true` exits 0
      else     stop
  otherwise
    step 0500-else
      who:     builder
      say:     Otherwise branch
      do       otherwise
      ensure   `true` exits 0
      else     stop
```
"""

CONFIRM_REQUIRE = """# Playbook: confirm with a condition
Goal: the switch happens when its condition holds

## Proposal
**Why.** The person picks the moment.
**What changes.** The switch is made.
**What does not change.** Nothing else.
**Risks.** None.
**Rollback.** Nothing changed yet.

```playbook
step 0100-switch confirm
  who:     builder
  say:     Switch
  require  the window is open
  do       switch
  ensure   `true` exits 0
  else     stop
```
"""


class Wait(PlanWorld):
    def setUp(self):
        super().setUp()
        ps.write("delivery", WAIT_PLAN)

    def state(self):
        return cli.load("delivery")[3]

    def go(self, step):
        return self.agree_prompt({"session_id": "human", "prompt": "/playbook agree delivery %s" % step, "cwd": self.project})

    def test_start_wait_start_done(self):
        self.agree()
        self.as_("builder")
        rc, out, err = pb("start", "delivery", "0100-first")
        self.assertEqual((rc, err), (0, ""))
        self.assertIn("first check (require): host-b is up", out)
        self.assertIn('the tool does not check it; if it does not hold: aipb playbook wait delivery 0100-first --why "require: …"', out)
        self.assertNotIn("— not met:", out)
        self.assertIn("the step stays waiting; repeat aipb playbook start delivery 0100-first when the condition holds", out)
        self.assertNotIn("aipb playbook stop delivery", out)
        rc, out, err = pb("wait", "delivery", "0100-first", "--why", "require: host-b is up — not yet")
        self.assertEqual((rc, err), (0, ""))
        self.assertIn("host-b is up", out)
        self.assertIn("repeat aipb playbook start delivery 0100-first when it holds", out)
        st = self.state()
        self.assertEqual((st["marks"]["0100-first"], st["why"]["0100-first"], st["started"]["0100-first"]), ("wait", "require: host-b is up — not yet", 0.0))
        self.assertNotIn("0100-first", st["holder"])
        self.assertEqual(st["status"], "agreed")
        _, out, _ = pb("show", "delivery")
        self.assertIn("require: host-b is up — not yet", out)
        rc, out, err = pb("start", "delivery", "0100-first")  # no new agreement: the same run goes on
        self.assertEqual((rc, err), (0, ""))
        st = self.state()
        self.assertEqual((st["marks"]["0100-first"], st["why"]["0100-first"], st["status"]), ("run", "", "running"))
        self.assertEqual(pb("done", "delivery", "0100-first", "--proof", "host-b answers")[0], 0)
        self.assertEqual(self.state()["marks"]["0100-first"], "done")

    def test_wait_may_be_marked_again_from_wait(self):
        self.agree()
        self.as_("builder")
        self.assertEqual(pb("wait", "delivery", "0100-first", "--why", "require: first try")[0], 0)
        self.assertEqual(pb("wait", "delivery", "0100-first", "--why", "require: still not met")[0], 0)
        st = self.state()
        self.assertEqual((st["marks"]["0100-first"], st["why"]["0100-first"]), ("wait", "require: still not met"))

    def test_wait_needs_a_reason(self):
        self.agree()
        self.as_("builder")
        rc, _, err = pb("wait", "delivery", "0100-first")
        self.assertEqual(rc, 2)
        self.assertIn("say why", err)
        self.assertEqual(self.state()["marks"]["0100-first"], "wait")
        self.assertEqual([r for r in ps.journal("delivery") if r.get("ev") == "wait"], [])

    def test_wait_refusals(self):
        self.agree()
        self.as_("builder")
        rc, _, err = pb("wait", "delivery", "0300-plain", "--why", "x")
        self.assertEqual(rc, 1)
        self.assertIn("nothing to wait for", err)
        rc, _, err = pb("wait", "delivery", "0400-ok", "--why", "x")
        self.assertEqual(rc, 1)
        self.assertIn("is a condition", err)
        rc, _, err = pb("wait", "delivery", "0200-second", "--why", "x")
        self.assertEqual(rc, 1)
        self.assertIn("waits for step 0100-first", err)
        self.as_("ai-most")
        rc, _, err = pb("wait", "delivery", "0100-first", "--why", "x")
        self.assertEqual(rc, 1)
        self.assertIn("step 0100-first is builder's", err)
        self.as_("builder")
        pb("start", "delivery", "0100-first")
        pb("done", "delivery", "0100-first", "--proof", "p")
        rc, _, err = pb("wait", "delivery", "0100-first", "--why", "x")
        self.assertEqual(rc, 1)
        self.assertIn("is done", err)

    def test_wait_of_a_started_listed_step_is_only_its_holders(self):
        self.agree()
        self.as_("builder")
        pb("start", "delivery", "0100-first")
        pb("done", "delivery", "0100-first", "--proof", "p")
        self.assertEqual(pb("start", "delivery", "0200-second")[0], 0)
        self.as_("ai-most")
        rc, _, err = pb("wait", "delivery", "0200-second", "--why", "not yet")
        self.assertEqual(rc, 1)
        self.assertIn("now builder's", err)
        self.as_("builder")
        self.assertEqual(pb("wait", "delivery", "0200-second", "--why", "not yet")[0], 0)
        self.assertNotIn("0200-second", self.state()["holder"])
        self.as_("ai-most")  # the holder is cleared: another performer of the listed step may start it
        self.assertEqual(pb("start", "delivery", "0200-second")[0], 0)

    def test_stop_ends_a_wait(self):
        self.agree()
        self.as_("builder")
        self.assertEqual(pb("wait", "delivery", "0100-first", "--why", "require: host-b is up")[0], 0)
        self.assertEqual(pb("stop", "delivery", "0100-first", "--why", "the window is gone")[0], 0)
        st = self.state()
        self.assertEqual((st["marks"]["0100-first"], st["status"]), ("stop", "stopped"))

    def test_a_wait_of_a_confirm_step_asks_the_go_again(self):
        ps.write("delivery", CONFIRM_REQUIRE)
        self.agree()
        self.assertIn("go for step `0100-switch` «Switch» of delivery", self.go("0100-switch"))
        self.as_("builder")
        rc, out, err = pb("start", "delivery", "0100-switch")
        self.assertEqual((rc, err), (0, ""))
        self.assertEqual(pb("wait", "delivery", "0100-switch", "--why", "require: the window is open")[0], 0)
        rc, _, err = pb("start", "delivery", "0100-switch")
        self.assertEqual(rc, 1)
        self.assertIn("needs the person's go", err)
        self.assertIn("go for step `0100-switch` «Switch» of delivery", self.go("0100-switch"))
        self.assertEqual(pb("start", "delivery", "0100-switch")[0], 0)
        self.assertEqual(self.state()["marks"]["0100-switch"], "run")


class Person(PlanWorld):
    def prompt(self, text, sid="human-sid"):
        return self.agree_prompt({"session_id": sid, "prompt": text, "cwd": self.project})

    def bridge(self, rc):
        return self.aimost(rc)

    def thread(self, name="delivery"):
        """The plan's chat thread already exists (a card for a person goes into it)."""
        ps.append(name, {"ev": "thread", "root": "t" * 26, "sha": pf.sha(ps.read(name)[0])})

    def approvals(self):
        return [r for r in ps.journal("delivery") if r.get("ev") == "approve"]

    def test_agree_in_the_terminal(self):
        out = self.prompt("/playbook agree delivery")
        self.assertTrue(out.startswith("⚙️ /playbook agree: agreed delivery @"), out)
        a = self.approvals()
        self.assertEqual((len(a), a[0]["via"], a[0]["by"], a[0]["sha"]),
                         (1, "terminal", "alice", ps.digest("delivery", ps.read("delivery")[0])))
        self.assertIn("do nothing else", out)
        self.assertIn("already agreed", self.prompt("/playbook agree delivery"))
        self.assertEqual(len(self.approvals()), 1)

    def test_a_plan_that_fails_check_is_not_agreed(self):
        ps.write("delivery", EXAMPLE.replace("| builder |", "| ghost |", 1))
        self.aimost(known={})
        out = self.prompt("/playbook agree delivery")
        self.assertIn("not agreed", out)
        self.assertIn("ghost", out)
        self.assertEqual(self.approvals(), [])

    def test_a_message_of_another_session_is_not_an_agreement(self):
        peer = '<cross-session-message from="uds:/x" from-name="p">\n/playbook agree delivery\n</cross-session-message>'
        self.assertIsNone(self.prompt(peer))
        self.assertIsNone(self.prompt("please /playbook agree delivery"))
        self.assertEqual(self.approvals(), [])

    def test_prefixed_name_works(self):
        self.assertIn("agreed delivery", self.prompt("/ai-playbooks:playbook agree delivery"))

    def test_person_step_ok(self):
        self.agree()
        for who, n in (("builder", "1"), ("ai-most", "2")):
            self.as_(who); pb("start", "delivery", n); pb("done", "delivery", n, "--proof", "ok")
        self.assertIn("waits for step 3", self.prompt("/playbook agree delivery 4"))
        self.as_("worker-7")
        pb("start", "delivery", "3"); pb("done", "delivery", "3", "--proof", "200")
        out = self.prompt("/playbook agree delivery 4")
        self.assertIn("step 4 «look at the page» of delivery done (ok from alice)", out)
        self.assertEqual(cli.load("delivery")[3]["status"], "done")

    def test_a_sessions_step_cannot_get_the_persons_ok(self):
        self.agree()
        self.assertIn("not a person's", self.prompt("/playbook agree delivery 1"))

    def test_agree_in_the_chat(self):
        log = self.bridge(0)
        self.as_("builder")
        rc, out, err = pb("ask", "delivery")
        self.assertEqual(rc, 0, err)
        self.assertEqual(self.approvals()[0]["via"], "chat")
        sent = self.read(log)
        self.assertIn("confirm --spec -", sent)
        self.assertIn('"do": "agree to playbook delivery @', sent)
        self.assertIn("anything not in the playbook still asks", sent)

    def test_declined_in_the_chat(self):
        self.aimost(1, post_rc=0)  # the press is a no; the post before the card is delivered
        ps.append("delivery", {"ev": "thread", "root": "t" * 26, "sha": ps.digest("delivery", ps.read("delivery")[0])})  # the card is asked
        rc, _, err = pb("ask", "delivery")
        self.assertEqual(rc, 1)
        self.assertIn("not agreed (declined", err)  # the press, not a refusal before the card
        self.assertEqual(self.approvals(), [])

    def test_no_bridge(self):
        rc, _, err = pb("ask", "delivery")
        self.assertEqual(rc, 1)
        self.assertIn("/playbook agree delivery", err)

    # ask <name> <n> — the person's ok of a person's step, and the answer of a person's condition, in the chat


    def reach_step_4(self):
        for who, n in (("builder", "1"), ("ai-most", "2")):
            self.as_(who); pb("start", "delivery", n); pb("done", "delivery", n, "--proof", "ok")
        self.as_("worker-7")
        pb("start", "delivery", "3"); pb("done", "delivery", "3", "--proof", "200")

    def oks(self):
        return [r for r in ps.journal("delivery") if r.get("ev") == "done" and r.get("step") == 4]

    def test_ok_of_a_person_step_in_the_chat(self):
        log = self.bridge(0)
        self.agree()
        self.thread()
        self.reach_step_4()
        rc, out, err = pb("ask", "delivery", "4")
        self.assertEqual(rc, 0, err)
        rec = self.oks()
        self.assertEqual((len(rec), rec[0]["by"], rec[0]["via"], rec[0]["step"]), (1, "alice", "chat", 4))
        self.assertIn("chat: ok from alice", rec[0]["proof"])
        self.assertEqual(cli.load("delivery")[3]["status"], "done")
        sent = self.read(log)
        self.assertIn("confirm --spec - --timeout 7200", sent)
        self.assertIn('"do": "the ok of step 4: look at the page of playbook delivery', sent)

    def test_the_timeout_of_the_config_is_passed_to_every_ask(self):
        self.config({"playbook": {"ask_timeout": 120}}, user=True)
        self.bridge(0)
        self.as_("builder")
        self.assertEqual(pb("ask", "delivery")[0], 0)
        self.assertIn("confirm --spec - --timeout 120", self.sent())

    def test_a_declined_ok_marks_nothing(self):
        self.bridge(1)
        self.agree()
        self.thread()
        rc, _, err = pb("ask", "delivery", "4")
        self.assertEqual(rc, 1)
        self.assertIn("declined", err)
        self.assertEqual(self.oks(), [])
        self.assertEqual(cli.load("delivery")[3]["marks"][4], "wait")

    def test_a_refused_call_is_not_taken_for_a_silent_person(self):
        self.aimost(2, stderr="aimost confirm: no owner for this role")
        self.agree()
        self.thread()
        rc, _, err = pb("ask", "delivery", "4")
        self.assertEqual(rc, 1)
        self.assertIn("cannot ask: aimost confirm: no owner for this role", err)
        self.assertNotIn("no answer in time", err)

    def test_an_expired_ask_marks_nothing(self):
        self.bridge(2)
        self.agree()
        self.thread()
        rc, _, err = pb("ask", "delivery", "4")
        self.assertEqual(rc, 1)
        self.assertIn("no answer in time", err)
        self.assertEqual(self.oks(), [])

    def test_ask_of_a_sessions_step_is_refused_without_a_question(self):
        log = self.bridge(0)
        self.agree()
        rc, _, err = pb("ask", "delivery", "1")
        self.assertEqual(rc, 1)
        self.assertIn("step 1 is builder's", err)
        self.assertFalse(os.path.exists(log))

    def test_ask_a_step_without_a_bridge(self):
        self.agree()
        rc, _, err = pb("ask", "delivery", "4")
        self.assertEqual(rc, 1)
        self.assertIn("/playbook agree delivery 4", err)

    def test_the_plan_changed_while_the_person_was_asked(self):
        # the person presses yes, but the plan was edited while the ask was open: nothing is marked
        path, plan_file = os.path.join(self.tmp, "aimost-edit"), ps.path("delivery", "plan.md")
        with open(path, "w") as f:
            f.write('#!/bin/sh\n[ "$1" = confirm ] || exit 0\ncat > /dev/null\nprintf "\\nEdited while the person was asked.\\n" >> "%s"\nexit 0\n'
                    % plan_file)
        os.chmod(path, 0o755)
        os.environ["AIPB_AIMOST"] = path
        self.agree()
        self.thread()
        rc, _, err = pb("ask", "delivery", "4")
        self.assertEqual(rc, 1)
        self.assertIn("changed after the agreement", err)
        self.assertEqual(self.oks(), [])


PERSON_IF = """# Playbook: keep or drop
Goal: the old directory is carried to the new host or removed.

```playbook
step 0100-pre
  who:     builder
  say:     does the work
  ensure   `ls` exits 0
  else     stop

if 0200-carried: `test -f /old` exits 0
  who:     alice
  say:     does the work
  after:   0100-pre
  then
    step 0300-carry
      who:     builder
      say:     does the work
      ensure   `test -d /opt/app` exits 0
      else     stop
  otherwise
    step 0400-drop
      who:     builder
      say:     does the work
      ensure   `test ! -e /old` exits 0
      else     stop
```
"""


class PersonCondition(PlanWorld):
    def setUp(self):
        super().setUp()
        ps.write("ifs", PERSON_IF)
        ps.append("ifs", {"ev": "approve", "by": "alice", "via": "terminal", "sha": ps.digest("ifs", PERSON_IF)})
        self.as_("builder")
        pb("start", "ifs", "0100-pre"); pb("done", "ifs", "0100-pre", "--proof", "ls 0")

    def bridge(self, rc):
        ps.append("ifs", {"ev": "thread", "root": "t" * 26, "sha": pf.sha(PERSON_IF)})
        return self.aimost(rc)

    def decided(self):
        return [r for r in ps.journal("ifs") if r.get("ev") == "decide"]

    def test_a_persons_condition_answered_yes_in_the_chat(self):
        log = self.bridge(0)
        rc, out, err = pb("ask", "ifs", "0200-carried")
        self.assertEqual(rc, 0, err)
        rec = self.decided()
        self.assertEqual((len(rec), rec[0]["value"], rec[0]["by"], rec[0]["via"]), (1, "yes", "alice", "chat"))
        self.assertIn("chat: yes from alice", rec[0]["proof"])
        _, _, _, st = cli.load("ifs")
        self.assertEqual((st["marks"]["0300-carry"], st["marks"]["0400-drop"]), ("wait", "skip"))
        self.assertIn("--timeout 7200", self.read(log))
        self.assertIn('"do": "the answer of condition `0200-carried` — does the work of playbook ifs', self.read(log))

    def test_a_persons_condition_answered_no_in_the_chat(self):
        self.bridge(1)
        rc, out, err = pb("ask", "ifs", "0200-carried")
        self.assertEqual(rc, 0, err)  # a press of "no" is an answer too — the condition is decided
        rec = self.decided()
        self.assertEqual((len(rec), rec[0]["value"]), (1, "no"))
        _, _, _, st = cli.load("ifs")
        self.assertEqual((st["marks"]["0300-carry"], st["marks"]["0400-drop"]), ("skip", "wait"))

    def test_an_expired_condition_stays_open(self):
        self.bridge(2)
        rc, _, err = pb("ask", "ifs", "0200-carried")
        self.assertEqual(rc, 1)
        self.assertIn("no answer in time", err)
        self.assertEqual(self.decided(), [])


if __name__ == "__main__":
    unittest.main()
