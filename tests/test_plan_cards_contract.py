"""playbook-approvers: every card text is one the real `aimost confirm` accepts (the fake applies ai-most 0.2.1's rules,
see ai_most_confirm_rules.py; helpers.Isolated fails any test that posted a card the rules refuse), the process behind a
card is told from another pid namespace's, and damaged records do not break the pass."""

import json
import os
import unittest

import ai_most_confirm_rules as rules
from aipb import bridge
from aipb import plan_cards
from aipb import plan_handover
from aipb import plan_store as ps
from test_plan import pb
from test_plan_approvers import EXAMPLE, ROOT, T0, CardsWorld, World, with_approvers


class Rules(World):
    def test_the_fake_refuses_what_ai_most_refuses(self):
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        spec = {"do": "d", "why": "w", "steps": ["s"], "keeps": "k", "rollback": "stop it: aipb playbook stop x 1 --why \"…\""}
        p = bridge.confirm(self.config_cfg(), json.dumps(spec), timeout=5, wait=10, as_json=True)
        self.assertEqual(p.returncode, 4)
        self.assertIn("--why", p.stderr)
        os.unlink(os.path.join(self.tmp, "refused"))  # this test refused on purpose

    def config_cfg(self):
        from aipb import config
        return config.load()

    def test_rules_refuse_flags_chains_and_overlong_text(self):
        ok = {"do": "d", "why": "w", "steps": ["s"], "keeps": "k", "rollback": "r"}
        self.assertEqual(rules.check(ok), [])
        self.assertTrue(rules.check(dict(ok, rollback="x --why y")))
        self.assertTrue(rules.check(dict(ok, steps=["a -a b"])))
        self.assertTrue(rules.check(dict(ok, steps=["a && b"])))
        self.assertTrue(rules.check(dict(ok, steps=["`git push origin`"])))
        self.assertTrue(rules.check(dict(ok, steps=["x" * 201])))
        self.assertTrue(rules.check(dict(ok, steps=["s"] * 8)))

    def test_a_hostile_plan_still_gets_a_card(self):
        steps = "\n".join("| %d | step %d | builder | %s | `curl -s http://h/x` && rm -rf /tmp/x; git push --force; `ls -la` returns 0 %s | stop |"
                          % (i, i, "" if i == 1 else str(i - 1), "y" * 200, ) for i in range(1, 10))
        hostile = (EXAMPLE.split("| 1 |", 1)[0] + steps + "\n").replace("Goal:", "Approvers: alice, bob\nGoal:", 1)
        ps.write("delivery", hostile)
        self.thread()
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        rc, out, err = pb("ask", "delivery")
        self.assertEqual(rc, 0, err + out)
        lines = self.sent().splitlines()
        card = json.loads(lines[next(i for i, l in enumerate(lines) if l.startswith("confirm --spec -")) + 1])
        self.assertEqual(len(card["steps"]), 1)  # the steps are in the post, however many: the card never needs a "more steps" line
        self.assertEqual(rules.check(card), [])
        post = next(l for l in self.sent().split("confirm --spec")[0].split("post --thread ") if "**Playbook" in l)
        self.assertEqual(post.count("**Step "), 9)  # every step, whole

    def test_a_step_cell_that_reads_as_a_command_is_refused_at_the_agreement(self):
        cell = "step `curl -s http://h/x` && rm -rf /tmp/x; git push --force"
        text = EXAMPLE.replace("roll out to the personal server", cell)
        self.assertNotEqual(text, EXAMPLE)
        ps.write("delivery", text)
        self.thread()
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        rc, out, err = pb("ask", "delivery")
        self.assertEqual(rc, 1)
        self.assertIn("a line of the card reads as a command", err)
        self.assertNotIn("confirm --spec", self.sent())
        rc, out, err = pb("check", "delivery")  # the agreement is refused for the same reason `check` gives, by the same rule
        self.assertIn("reads as a command", err)

    def test_the_rollback_names_the_way_without_a_flag(self):
        self.thread()
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        pb("ask", "delivery")
        self.assertIn('"rollback": "stop it at any step with: aipb playbook stop delivery <step>"', self.sent())

    def test_fit_cuts_every_field(self):
        spec = plan_cards.fit({"do": "d" * 400, "why": "w" * 400, "steps": ["s"] * 9, "keeps": "k", "rollback": "r"})
        self.assertEqual(rules.check(spec), [])


@unittest.skipUnless(os.path.exists("/proc/self/ns/pid"), "pid namespaces are a Linux thing")
class Namespace(CardsWorld):
    def test_a_card_of_another_pid_namespace_is_not_judged_by_a_local_pid(self):
        self.aimost(0)
        self.card()
        data = plan_cards.cards("delivery")
        self.assertTrue(all(c.get("pns") == plan_cards._pns() for c in data.values()))
        for c in data.values():  # a pid that exists nowhere here, from a namespace that is not this one
            c.update(pid=2 ** 22 - 3, pstart="1", pns="pid:[4026539999]")
        with open(ps.path("delivery", "cards.json"), "w") as f:
            json.dump(data, f)
        self.at(T0 + 3601)
        self.watch()
        self.assertEqual(self.reminders(), 1)  # not dropped as dead; it is reminded until its own end
        self.at(T0 + 86401)
        self.watch()
        self.assertEqual(plan_cards.cards("delivery"), {})

    def test_the_same_namespace_with_a_dead_pid_is_dropped(self):
        self.aimost(0)
        self.card()
        data = plan_cards.cards("delivery")
        for c in data.values():
            c.update(pid=2 ** 22 - 3, pstart="1")
        with open(ps.path("delivery", "cards.json"), "w") as f:
            json.dump(data, f)
        self.at(T0 + 3601)
        self.watch()
        self.assertEqual(self.reminders(), 0)

    def test_a_command_name_that_is_not_utf8_does_not_break_the_start_time(self):
        proc = os.path.join(self.tmp, "proc")
        os.makedirs(os.path.join(proc, "42"), exist_ok=True)
        stat = b"42 (bad\xff\xfename) S " + b" ".join([b"0"] * 18) + b" 777 0\n"
        with open(os.path.join(proc, "42", "stat"), "wb") as f:
            f.write(stat)
        real_open = open

        def fake_open(path, *a, **kw):
            return real_open(os.path.join(proc, "42", "stat") if path == "/proc/42/stat" else path, *a, **kw)
        from unittest import mock
        with mock.patch("builtins.open", fake_open):
            self.assertEqual(plan_cards._pstart(42), "777")


class Damage(World):
    PLAN = EXAMPLE

    def setUp(self):
        super().setUp()
        self.config({"playbook": {"people": ["alice"]}}, user=True)
        self.config({"playbook": {"people": ["alice"]}})

    def test_an_agreed_record_with_a_non_dict_entry_is_no_copy(self):
        self.assertEqual(ps.agreed_copy("delivery", "x", {"readme": "oops"}), {})
        ps.write("delivery", self.text)
        with open(ps.path("delivery", "agreed.json"), "w") as f:
            json.dump({"sha": "abc", "files": {"readme": "text"}}, f)
        self.assertEqual(ps.agreed_copy("delivery", "abc", {"readme": "not a dict"}), {})

    def test_an_announced_digest_that_cannot_be_written_is_not_said_again(self):
        self.prompt("/playbook agree delivery")
        ps.write("delivery", self.text.replace("roll out to the personal server", "roll out to the second server", 1))
        self.thread()
        self.aimost(0)
        os.makedirs(ps.path("delivery", "announced.json"))  # a directory where the file goes: it cannot be written
        self.watch()
        self.watch()
        self.assertEqual(self.sent().count("plan changed"), 1)
        plan_handover._UNWRITTEN.clear()


class UnknownPresser(World):
    def test_a_no_of_an_unnamed_presser_says_ai_most_did_not_say(self):
        self.thread()
        self.aimost(1, no_json_flag=True, confirm_id="c1", post_rc=0)
        pb("ask", "delivery")
        note = self.sent().split("post --thread", 1)[1]
        self.assertIn("ai-most did not say who pressed", note)
        self.assertNotIn("not an approver", note)
        self.assertIn("alice, bob", note)


class LeadingCommandWordTest(unittest.TestCase):
    def test_goal_starting_like_a_command_passes_the_real_rules(self):
        for goal in ("make the disk bigger", "git history is cleaned", "ssh keys are rotated", "bin/tool runs once"):
            spec = plan_cards.fit({"do": goal, "why": goal, "keeps": goal, "rollback": goal, "steps": ["a step"]})
            self.assertEqual(rules.check(spec), [], goal)
