"""agreement modes, slice 1: the Mode: line, note, the contract sha, the flexible fingerprint, the allowed edit,
the pointer to fresh explanations and the contract identifier."""

import hashlib
import json
import os
import subprocess
from unittest import mock

from aipb import bridge, plan, plan_format, plan_share, plan_source, plan_store
from aipb import config as config_mod
from aipb.lang import say as tr
from test_plan import PlanWorld, pb
from test_plan_blocks_run import README, VALUES

PROPOSAL = """
## Proposal
**Why.** a
**What changes.** b
**What does not change.** c
**Risks.** d
**Rollback.** e
"""

FLEX = """# Playbook: flex move
Goal: the app moves
Mode: flexible
""" + PROPOSAL + """
```playbook
step 0100-first
  who:     builder
  say:     Does the first thing
  note    A note for the first step
    continues on a second line
  do      first thing on host-a
  ensure  `first` exits 0
  else    stop

step 0200-second
  who:     builder
  say:     Does the second thing
  after:   0100-first
  do      second thing on host-b
  ensure  `second` exits 0
  else    stop
```
"""

STRICT = FLEX.replace("Mode: flexible\n", "").replace(
    "  note    A note for the first step\n    continues on a second line\n", "")

TABLE = """# Playbook: table move
Goal: the app moves

| # | Step | Who | After | Done when | If not |
|---|---|---|---|---|---|
| 1 | a | builder | | `x` exits 0 | stop |
"""

KNOWN = {"builder"}
WORDS = ["green", "merged", "exits 0"]


def problems(text, known=KNOWN, people={"alice"}):
    parsed, errors = plan_format.parse(text)
    return errors + (plan_format.check(parsed, known, people, WORDS) if parsed else [])


class Mode(PlanWorld):
    def test_mode_is_refused_on_a_table_plan_and_on_a_bad_value(self):
        # a table plan carrying Mode: is refused naming the line
        out = problems(TABLE.replace("Goal: the app moves\n", "Goal: the app moves\nMode: flexible\n"))
        self.assertTrue(any("Mode:" in p and "blocks" in p for p in out), out)
        # a bad value names the two values
        out = problems(FLEX.replace("Mode: flexible", "Mode: fast"))
        self.assertTrue(any("Mode:" in p and "strict" in p and "flexible" in p for p in out), out)
        # a repeated line is refused
        out = problems(FLEX.replace("Mode: flexible\n", "Mode: flexible\nMode: strict\n"))
        self.assertTrue(any("Mode:" in p and "twice" in p for p in out), out)
        # no line (or strict) passes as strict, and no mode key is in the parsed form
        self.assertEqual(problems(STRICT), [])
        p, _ = plan_format.parse(STRICT)
        self.assertNotIn("mode", p)
        p, _ = plan_format.parse(STRICT.replace("Goal: the app moves\n", "Goal: the app moves\nMode: strict\n"))
        self.assertNotIn("mode", p)
        p, _ = plan_format.parse(FLEX)
        self.assertEqual(p.get("mode"), "flexible")

    def test_strict_form_digest_and_fingerprint_are_unchanged(self):
        # strict is byte for byte today's: the parsed form has no mode, the digest is of the bytes, the fingerprint includes the line
        p, errors = plan_format.parse(STRICT)
        self.assertEqual(errors, [])
        self.assertNotIn("mode", p)
        self.assertEqual(plan_store.plan_digest(STRICT), plan_source.digest_of_entries(
            [{"key": "plan", "path": "plan.md", "sha256": hashlib.sha256(STRICT.encode("utf-8")).hexdigest()}]))
        s1 = next(s for s in p["steps"] if s["num"] == "0200-second")
        p2, _ = plan_format.parse(STRICT.replace("Goal: the app moves", "Goal: the app moves\n"))
        s2 = next(s for s in p2["steps"] if s["num"] == "0200-second")
        self.assertEqual(s1["line"], s2["line"] - 1)
        self.assertNotEqual(plan_store.step_fp(s1, "strict"), plan_store.step_fp(s2, "strict"))

    def test_note_is_refused_in_strict_and_holds_no_control_character(self):
        bad = STRICT.replace("  say:     Does the first thing\n", "  say:     Does the first thing\n  note    a free note\n")
        out = problems(bad)
        self.assertTrue(any("note" in p and "flexible" in p for p in out), out)
        bad = FLEX.replace("A note for the first step", "A note\u0007here")
        out = problems(bad)
        self.assertTrue(any("note" in p and "control" in p for p in out), out)
        twice = FLEX.replace("  note    A note for the first step\n    continues on a second line\n",
                             "  note    A note for the first step\n  note    twice\n")
        out = problems(twice)
        self.assertTrue(any("note given twice" in p for p in out), out)

    def test_check_and_show_print_the_mode(self):
        plan_store.write("flex", FLEX)
        rc, out, err = pb("check", "flex")
        self.assertEqual(rc, 0, err)
        self.assertIn("Mode: flexible", out)
        rc, out, _ = pb("show", "flex")
        self.assertEqual(rc, 0)
        self.assertIn("Mode: flexible", out)
        plan_store.write("strict", STRICT)
        rc, out, err = pb("check", "strict")
        self.assertEqual(rc, 0, err)
        self.assertNotIn("Mode: flexible", out + err)
        rc, out, _ = pb("show", "strict")
        self.assertEqual(rc, 0)
        self.assertNotIn("Mode: flexible", out)


class Contract(PlanWorld):
    def setUp(self):
        super().setUp()
        os.environ["AIPB_AIMOST"] = "-"
        self.config({"playbook": {"people": ["alice"], "actors": ["builder", "ai-most", "devops"]}}, user=True)

    def agree(self, name):
        out = self.agree_prompt({"session_id": "human", "prompt": "/playbook agree %s" % name, "cwd": self.project})
        self.assertIn("agreed %s" % name, out)
        return out

    def digest(self, name):
        text = plan_store.read(name)[0]
        return plan_store.digests(name, text)[0]

    def test_an_explanation_edit_keeps_the_digest_and_the_agreement(self):
        plan_store.write("flex", FLEX)
        self.agree("flex")
        before = self.digest("flex")
        edited = FLEX.replace("Does the first thing", "Does the first careful thing").replace(
            "A note for the first step", "Another note for the first step")
        plan_store.write("flex", edited)
        self.assertEqual(self.digest("flex"), before)
        rc, out, err = pb("check", "flex")
        self.assertEqual(rc, 0, err)
        rc, out, _ = pb("show", "flex")
        self.assertIn("agreed by", out)
        self.assertNotIn("not agreed", out)

    def test_an_include_say_and_note_are_free(self):
        repo = os.path.join(self.tmp, "repo")
        subprocess.run(["git", "init", "-q", repo], check=True)
        d = os.path.join(repo, "work-plans", "move")
        concept = os.path.join(d, "playbook.md")
        frag = os.path.join(repo, "shared", "extra.md")
        values = os.path.join(d, "runs", "20261201-1200_flex-inc", "values.env")
        inc_text = """step 0150-extra
  who:     builder
  say:     Extra step from the include
  note    include note line
  after:   0100-first
  do      do the extra work
  ensure  `extra` exits 0
  else    stop
"""
        concept_text = """# Playbook: flex include
Goal: the app moves
Mode: flexible
""" + PROPOSAL + """
```playbook
step 0100-first
  who:     builder
  say:     Does the first thing
  note    the note of first
  do      first thing
  ensure  `first` exits 0
  else    stop

# include: shared/extra.md

step 0200-second
  who:     builder
  say:     Does the second thing
  after:   0150-extra
  do      second thing
  ensure  `second` exits 0
  else    stop
```
"""
        self.write(concept, concept_text)
        self.write(frag, inc_text)
        self.write(values, "# concept: work-plans/move/playbook.md\n")
        self.write(os.path.join(os.path.dirname(values), "README.md"), README)
        self.assertEqual(pb("new", "flex-inc", "--concept", concept, "--values", values)[0], 0)
        self.agree("flex-inc")
        before = self.digest("flex-inc")
        # an explanation edit inside the include is free
        self.write(frag, inc_text.replace("Extra step from the include", "Another extra step")
                   .replace("include note line", "a changed include note\n    with a second line"))
        self.assertEqual(self.digest("flex-inc"), before)
        rc, out, _ = pb("show", "flex-inc")
        self.assertIn("agreed by", out)
        # a contract edit of the include changes the digest and names the file
        self.write(frag, inc_text.replace("do      do the extra work", "do      do other extra work"))
        after = self.digest("flex-inc")
        self.assertNotEqual(after, before)
        rc, out, _ = pb("show", "flex-inc")
        self.assertIn("not agreed", out)
        self.assertIn(frag, out)

    def test_a_contract_edit_changes_the_digest(self):
        plan_store.write("flex", FLEX)
        self.agree("flex")
        before = self.digest("flex")
        for a, b in (("Goal: the app moves", "Goal: the app moves at once"),
                     ("first thing on host-a", "first thing on host-c"),
                     ("`first` exits 0", "`first` exits 1"),
                     ("say:     Does the first thing", "say:     Does another thing")):
            pass
        plan_store.write("flex", FLEX.replace("first thing on host-a", "first thing on host-c"))
        self.assertNotEqual(self.digest("flex"), before)
        rc, out, _ = pb("show", "flex")
        self.assertIn("not agreed", out)

    def test_repeated_allowed_edits_then_one_contract_edit(self):
        plan_store.write("flex", FLEX)
        self.agree("flex")
        base = self.digest("flex")
        text = FLEX
        for i in range(1, 4):
            text = text.replace("Does the first thing", "Does the thing %d" % i).replace(
                "A note for the first step", "Note number %d" % i)
            plan_store.write("flex", text)
            self.assertEqual(self.digest("flex"), base)
            self.assertIn("agreed by", pb("show", "flex")[1])
        plan_store.write("flex", text.replace("first thing on host-a", "first thing on host-d"))
        self.assertNotEqual(self.digest("flex"), base)
        rc, out, _ = pb("show", "flex")
        self.assertIn("not agreed", out)
        approves = [r for r in plan_store.journal("flex") if r.get("ev") == "approve"]
        self.assertEqual(len(approves), 1)

    def test_a_run_points_to_the_fresh_explanations(self):
        run = "run-bfda6e0ae4ca"
        old_text = FLEX
        new_text = FLEX.replace("Does the first thing", "Does the newer first thing").replace(
            "A note for the first step", "A newer note")
        old_plan, _ = plan_format.parse(old_text)
        detail = {"id": run, "playbook": "flex", "version": 1, "authority": "plugin", "phase": "running", "state": "running",
                  "status": "running", "digest": "d" * 64, "contract": "d" * 64, "mode": "flexible",
                  "explanations_version": 2, "thread": "root1",
                  "steps": [{"num": "0100-first", "what": "0100-first: first thing", "who": "builder", "mark": "done", "by": "builder",
                             "say": "Does the first thing"}],
                  "events": []}

        def api(cfg, method, route, body=None, timeout=20, grace=10):
            if route == "/api/v1/runs/%s" % run:
                return bridge.ApiResult("ok", json.dumps(detail))
            if route == "/api/v1/playbooks/flex/versions/1":
                return bridge.ApiResult("ok", json.dumps({"n": 1, "text": old_text}))
            if route == "/api/v1/playbooks/flex/versions/2":
                return bridge.ApiResult("ok", json.dumps({"n": 2, "text": new_text}))
            return bridge.ApiResult("client", json.dumps({"error": "not found"}))
        with mock.patch.object(bridge, "api", api):
            rc, out, err = pb("show", run)
            self.assertEqual(rc, 0, err)
            self.assertIn("explanations: version 2 has the same contract", out)
            self.assertIn("--explanations", out)
            self.assertIn("0100-first", out)
            rc, out, err = pb("show", run, "--explanations")
            self.assertEqual(rc, 0, err)
            self.assertIn("the object, operations and criteria are unchanged", out)
            self.assertIn("- say: Does the first thing", out)
            self.assertIn("+ say: Does the newer first thing", out)
            self.assertIn("+ note: A newer note", out)
            self.assertNotIn("host-a", out)

    def test_contract_and_digest_are_equal_for_a_standalone_flexible_playbook(self):
        repo = os.path.join(self.tmp, "repo")
        subprocess.run(["git", "init", "-q", repo], check=True)
        d = os.path.join(repo, "plans", "move")
        path = os.path.join(d, "playbook.md")
        self.write(path, FLEX)
        self.assertEqual(pb("new", "stand", "--concept", path)[0], 0)
        _text, _plan, digest, _st = plan.load("stand")
        rc, out, err = pb("contract", "--concept", path)
        self.assertEqual(rc, 0, err)
        self.assertEqual(out.strip(), digest)
        rc, out, err = pb("contract", "stand", "--json")
        self.assertEqual(rc, 0, err)
        data = json.loads(out)
        self.assertEqual(data, {"contract": digest, "mode": "flexible", "digest": digest})
        rc, out, err = pb("contract", "--concept", path, "--json")
        self.assertEqual(rc, 0, err)
        self.assertEqual(json.loads(out), {"contract": digest, "mode": "flexible", "digest": digest})
        # usage errors exit 2
        self.assertEqual(pb("contract", "--concept", os.path.join(self.tmp, "missing.md"))[0], 2)
        self.assertEqual(pb("contract", "stand", "--concept", path)[0], 2)
        self.assertEqual(pb("contract", "no-such-playbook")[0], 2)

    def test_contract_identifier_is_stable_under_an_allowed_edit_and_changes_with_the_do(self):
        path = os.path.join(self.tmp, "plans", "playbook.md")
        self.write(path, FLEX)
        rc, out, err = pb("contract", "--concept", path)
        self.assertEqual(rc, 0, err)
        first = out.strip()
        self.write(path, FLEX.replace("Does the first thing", "Does the first careful thing"))
        rc, out, err = pb("contract", "--concept", path)
        self.assertEqual(rc, 0, err)
        self.assertEqual(out.strip(), first)
        self.write(path, FLEX.replace("first thing on host-a", "first thing on host-z"))
        rc, out, err = pb("contract", "--concept", path)
        self.assertEqual(rc, 0, err)
        self.assertNotEqual(out.strip(), first)

    def test_contract_of_a_strict_playbook_is_the_digest_of_the_bytes(self):
        path = os.path.join(self.tmp, "plans", "strict.md")
        self.write(path, STRICT)
        src = plan_source.with_includes({"concept": os.path.abspath(path)})
        want = plan_source.digest(src, plan_source.files(src))
        rc, out, err = pb("contract", "--concept", path)
        self.assertEqual(rc, 0, err)
        self.assertEqual(out.strip(), want)
        rc, out, err = pb("contract", "--concept", path, "--json")
        self.assertEqual(json.loads(out)["mode"], "strict")


class Fingerprint(PlanWorld):
    def test_a_line_shift_keeps_a_mark_in_flexible_and_not_in_strict(self):
        edited = FLEX.replace("    continues on a second line\n", "    continues on a second line\n    and a third line\n")
        a, _ = plan_format.parse(FLEX)
        b, _ = plan_format.parse(edited)
        sa = next(s for s in a["steps"] if s["num"] == "0200-second")
        sb = next(s for s in b["steps"] if s["num"] == "0200-second")
        self.assertEqual(sb["line"], sa["line"] + 1)
        self.assertEqual(plan_store.step_fp(sa, "flexible"), plan_store.step_fp(sb, "flexible"))
        self.assertNotEqual(plan_store.step_fp(sa, "strict"), plan_store.step_fp(sb, "strict"))
        # a mark of the step below stays in a flexible playbook after the explanation edit
        os.environ["AIPB_AIMOST"] = "-"
        self.config({"playbook": {"people": ["alice"], "actors": ["builder"]}}, user=True)
        plan_store.write("flex", FLEX)
        self.agree_prompt({"session_id": "human", "prompt": "/playbook agree flex", "cwd": self.project})
        self.as_("builder")
        self.assertEqual(pb("start", "flex", "0100-first")[0], 0)
        self.assertEqual(pb("done", "flex", "0100-first", "--proof", "ok 1")[0], 0)
        self.assertEqual(pb("start", "flex", "0200-second")[0], 0)
        self.assertEqual(pb("done", "flex", "0200-second", "--proof", "ok 2")[0], 0)
        plan_store.write("flex", edited)
        st = plan.load("flex")[3]
        self.assertTrue(st["current"])
        self.assertEqual(st["marks"]["0200-second"], "done")
        self.assertEqual([r for r in plan_store.journal("flex") if r.get("ev") == "approve"][-1].get("sha"), plan_store.digest("flex", edited))


class Card(PlanWorld):
    def test_a_flexible_card_states_the_allowance_and_a_strict_card_is_unchanged(self):
        import ai_most_confirm_rules
        p_flex, _ = plan_format.parse(FLEX)
        p_strict, _ = plan_format.parse(STRICT)
        state = {"latest": 1, "line": "agree playbook move version 1 digest " + "a" * 64}
        flex, why = plan_share.spec("move", state, p_flex, "/plug/ai-playbooks/move")
        self.assertEqual(why, "")
        self.assertEqual(ai_most_confirm_rules.check(flex), [])
        self.assertIn(tr(config_mod.load(), "ask.mode_flexible"), flex["steps"])
        strict, why = plan_share.spec("move", state, p_strict, "/plug/ai-playbooks/move")
        self.assertEqual(why, "")
        self.assertEqual(strict["steps"], plan_share.CARD_STEPS)
        # the local agreement card
        plan_store.write("flex", FLEX)
        text, plan_, sha, st = plan.load("flex")
        posts, spec, bad = plan.card_agree(config_mod.load(), "flex", plan_, text, sha, st, ["alice"])
        self.assertEqual(bad, [])
        self.assertIn(tr(config_mod.load(), "ask.mode_flexible"), spec["steps"])
        plan_store.write("strict", STRICT)
        text, plan_, sha, st = plan.load("strict")
        posts, spec, bad = plan.card_agree(config_mod.load(), "strict", plan_, text, sha, st, ["alice"])
        self.assertEqual(bad, [])
        self.assertNotIn(tr(config_mod.load(), "ask.mode_flexible"), spec["steps"])


class Vectors(PlanWorld):
    def test_parse_modes_vectors(self):
        from test_vectors import ParseModes
        ParseModes("test_vectors").test_vectors()

    def test_flexible_contract_vectors(self):
        from test_vectors import FlexibleContract
        FlexibleContract("test_vectors").test_vectors()
