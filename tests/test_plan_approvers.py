"""playbook-approvers: named approvers agree, any one press does, cards are reminded, a person can say "Cannot",
a changed plan is asked again with what changed."""

import json
import os
from unittest import mock

from aipb import bridge, config
from aipb import plan as cli
from aipb import plan_cards
from aipb import plan_format as pf
from aipb import plan_store as ps
from test_plan import EXAMPLE, PlanWorld, pb
from test_plan_blocks_run import CONCEPT, README, VALUES

ROOT = "t" * 26
LINE = "Approvers: alice, bob\n"
T0 = 1_800_000_000.0


def with_approvers(line=LINE):
    return EXAMPLE.replace("Goal:", line + "Goal:", 1) if line else EXAMPLE


class World(PlanWorld):
    PLAN = None

    def setUp(self):
        super().setUp()
        self.config({"playbook": {"people": ["alice", "bob"]}}, user=True)
        self.text = self.PLAN if self.PLAN is not None else with_approvers()
        ps.write("delivery", self.text)

    def thread(self, name="delivery"):
        ps.append(name, {"ev": "thread", "root": ROOT, "sha": ps.digest(name, ps.read(name)[0])})

    def approvals(self):
        return [r for r in ps.journal("delivery") if r.get("ev") == "approve"]

    def at(self, t):
        os.environ["AIPB_NOW"] = "%.0f" % t

    def reminders(self):
        return self.sent().count("reminder")

    def watch(self):
        return pb("watch")

    def prompt(self, text, sid="human-sid"):
        return cli.handle_prompt({"session_id": sid, "prompt": text, "cwd": self.project})

    def silent_aimost(self):
        """An ai-most that posts nothing it can be asked about: every call exits 0 and prints nothing (no thread can be had)."""
        path = os.path.join(self.tmp, "aimost-silent")
        with open(path, "w") as f:
            f.write("#!/bin/sh\necho \"$@\" >> \"$AIPB_TEST_DIR/silent.log\"\ncat > /dev/null\nexit 0\n")
        os.chmod(path, 0o755)
        os.environ["AIPB_AIMOST"] = path
        return os.path.join(self.tmp, "silent.log")


class Approvers(World):
    def test_the_card_goes_to_the_thread_addressed_to_all_approvers(self):
        self.thread()
        self.aimost(0, confirm_json={"id": "c1", "by": "bob"})
        rc, _, err = pb("ask", "delivery")
        self.assertEqual(rc, 0, err)
        self.assertIn("--to alice,bob --thread %s --json" % ROOT, self.sent())

    def test_any_one_approver_agrees(self):
        self.thread()
        self.aimost(0, confirm_json={"id": "c1", "by": "bob"})
        self.assertEqual(pb("ask", "delivery")[0], 0)
        rec = self.approvals()
        self.assertEqual((len(rec), rec[0]["by"], rec[0]["via"]), (1, "bob", "chat"))

    def test_logins_compare_without_case(self):
        self.thread()
        self.aimost(0, confirm_json={"id": "c1", "by": "BOB"})
        self.assertEqual(pb("ask", "delivery")[0], 0)
        self.assertEqual(self.approvals()[0]["by"], "BOB")

    def test_a_press_by_someone_else_agrees_nothing_and_says_so_in_the_thread(self):
        self.thread()
        self.aimost(0, confirm_json={"id": "c1", "by": "carol"})
        rc, _, err = pb("ask", "delivery")
        self.assertEqual(rc, 1)
        for word in ("carol", "alice", "bob"):
            self.assertIn(word, err)
        self.assertEqual(self.approvals(), [])
        self.assertIn("post --thread %s" % ROOT, self.sent())
        self.assertIn("carol", self.sent().split("post --thread", 1)[1])
        self.assertEqual(self.sent().count("confirm --spec -"), 1)  # not asked again by itself

    def test_a_no_of_an_approver_is_a_decline(self):
        self.thread()
        self.aimost(1, confirm_json={"id": "c1", "by": "alice"})
        rc, _, err = pb("ask", "delivery")
        self.assertEqual(rc, 1)
        self.assertIn("declined", err)
        self.assertEqual(self.approvals(), [])

    def test_the_card_names_who_may_press(self):
        self.thread()
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        pb("ask", "delivery")
        self.assertIn("alice, bob", self.sent().split("confirm --spec -", 1)[1])

    def test_no_line_means_the_people_of_the_config(self):
        ps.write("delivery", EXAMPLE)
        self.config({"playbook": {"people": ["alice"]}}, user=True)
        self.config({"playbook": {"people": ["alice"]}})
        self.thread()
        self.aimost(0, confirm_json={"id": "c1", "by": "carol"})
        self.assertEqual(pb("ask", "delivery")[0], 1)
        self.assertEqual(self.approvals(), [])
        self.aimost(0, confirm_json={"id": "c2", "by": "alice"})
        self.assertEqual(pb("ask", "delivery")[0], 0)

    def test_with_nobody_named_any_press_agrees_as_today(self):
        ps.write("delivery", EXAMPLE)
        self.config({"playbook": {"people": []}}, user=True)
        self.thread()
        self.aimost(0, confirm_json={"id": "c1", "by": "carol"})
        self.assertEqual(pb("ask", "delivery")[0], 0)
        self.assertNotIn("--to", self.sent().split("confirm", 1)[1].split("\n")[0])

    def test_an_unknown_presser_is_refused_for_two_approvers_and_accepted_for_one(self):
        self.thread()
        self.aimost(0, no_json_flag=True, confirm_id="c1")
        rc, _, err = pb("ask", "delivery")
        self.assertEqual(rc, 1)
        self.assertIn("update ai-most", err)
        self.assertEqual(self.approvals(), [])
        ps.write("delivery", with_approvers("Approvers: bob\n"))  # one approver, but alice is a person of the install too
        self.thread()
        self.assertEqual(pb("ask", "delivery")[0], 1)
        self.config({"playbook": {"people": ["bob"]}}, user=True)
        self.config({"playbook": {"people": ["bob"]}})
        self.assertEqual(pb("ask", "delivery")[0], 0)
        self.assertEqual(self.approvals()[0]["by"], "bob")

    def test_without_a_thread_no_card_is_asked(self):
        """The commands of the steps are shown in the thread; where there is none the card is not asked at all."""
        self.config({"playbook": {"people": ["alice"]}}, user=True)
        self.config({"playbook": {"people": ["alice"]}})
        ps.write("delivery", with_approvers("Approvers: alice\n"))
        log = self.silent_aimost()
        rc, _, err = pb("ask", "delivery")
        self.assertEqual(rc, 1)
        self.assertIn("no chat thread for the playbook", err)
        self.assertEqual([l for l in self.read(log).splitlines() if l.startswith("confirm")], [])

    def test_a_created_thread_is_used(self):
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        pb("ask", "delivery")
        self.assertIn("post --new-thread", self.sent())

    def test_check_reports_an_approver_outside_the_people(self):
        ps.write("delivery", with_approvers("Approvers: alice, dave\n"))
        rc, _, err = pb("check", "delivery")
        self.assertEqual(rc, 1)
        self.assertIn("dave", err)
        self.assertIn("playbook.people", err)

    def test_check_passes_with_listed_approvers(self):
        rc, _, err = pb("check", "delivery")
        self.assertEqual(rc, 0, err)

    def test_the_line_is_in_the_digest(self):
        a = ps.digest("delivery", ps.read("delivery")[0])
        ps.write("delivery", with_approvers("Approvers: alice\n"))
        self.assertNotEqual(a, ps.digest("delivery", ps.read("delivery")[0]))
        self.assertEqual(cli.load("delivery")[1]["approvers"], ["alice"])

    # the terminal
    def test_the_terminal_without_an_owner_is_refused_when_the_line_is_there(self):
        out = self.prompt("/playbook agree delivery")
        self.assertIn('"owner" in the "playbook" section', out)
        self.assertIn(os.path.join(config.config_home(), "config.json"), out)
        self.assertEqual(self.approvals(), [])

    def test_the_readme_says_who_needs_the_owner(self):
        readme = os.path.join(os.path.dirname(__file__), "..", "README.md")
        if not os.path.exists(readme):
            self.skipTest("README.md is not in the mutation copy")
        text = open(readme, encoding="utf-8").read()
        self.assertIn("needed only when a playbook names `Approvers:`", text)

    def test_the_terminal_owner_who_is_an_approver_agrees(self):
        self.config({"playbook": {"owner": "bob"}}, user=True)
        out = self.prompt("/playbook agree delivery")
        self.assertIn("agreed delivery", out)
        self.assertEqual(self.approvals()[0]["by"], "bob")

    def test_the_terminal_owner_who_is_not_an_approver_is_refused(self):
        ps.write("delivery", with_approvers("Approvers: alice\n"))
        self.config({"playbook": {"owner": "bob"}}, user=True)
        out = self.prompt("/playbook agree delivery")
        self.assertIn("bob", out)
        self.assertIn("alice", out)
        self.assertEqual(self.approvals(), [])

    def test_the_one_person_of_the_config_is_the_owner(self):
        self.config({"playbook": {"people": ["alice"]}}, user=True)
        self.config({"playbook": {"people": ["alice"]}})
        ps.write("delivery", with_approvers("Approvers: alice\n"))
        self.assertIn("agreed delivery", self.prompt("/playbook agree delivery"))

    def test_without_the_line_the_terminal_is_as_before(self):
        ps.write("delivery", EXAMPLE)
        self.assertIn("agreed delivery", self.prompt("/playbook agree delivery"))


class CardsWorld(World):
    def setUp(self):
        super().setUp()
        self.thread()
        self.sha = ps.digest("delivery", ps.read("delivery")[0])

    def card(self, key="agree", asked=T0, until=T0 + 86400, to=("alice", "bob"), sha=None):
        self.at(asked)
        plan_cards.open_card("delivery", key, sha or self.sha, until, list(to))


class CardLife(CardsWorld):
    def test_a_card_shorter_than_the_interval_is_reminded_at_half_its_life(self):
        self.aimost(0)
        self.card(until=T0 + 1800)  # reminders every hour, the card lives half of one
        self.at(T0 + 800)
        self.watch()
        self.assertEqual(self.reminders(), 0)
        self.at(T0 + 901)
        self.watch()
        self.assertEqual(self.reminders(), 1)

    def test_no_reminder_falls_in_the_last_tenth_of_a_cards_life(self):
        self.aimost(0)
        self.config({"playbook": {"people": ["alice", "bob"], "remind_after": 850}}, user=True)
        self.card(until=T0 + 1800)  # reminded at half (900 > 850: the interval stands), then 850 later is 1701 — the card is all but dead
        self.at(T0 + 851)
        self.watch()
        self.assertEqual(self.reminders(), 1)
        self.at(T0 + 1710)
        self.watch()
        self.assertEqual(self.reminders(), 1)

    def test_a_card_longer_than_two_intervals_keeps_the_interval(self):
        self.aimost(0)
        self.card(until=T0 + 86400)
        self.at(T0 + 3000)
        self.watch()
        self.assertEqual(self.reminders(), 0)


class Reminders(CardsWorld):
    def test_not_yet_due(self):
        self.aimost(0)
        self.card()
        self.at(T0 + 1800)
        self.assertEqual(self.watch()[0], 0)
        self.assertEqual(self.reminders(), 0)

    def test_due_after_an_hour_into_the_thread_naming_the_approvers(self):
        self.aimost(0)
        self.card()
        self.at(T0 + 3601)
        self.watch()
        self.assertEqual(self.reminders(), 1)
        line = [l for l in self.sent().splitlines() if "reminder" in l][0]
        self.assertTrue(line.startswith("post --thread %s " % ROOT), line)
        self.assertIn("alice", line)
        self.assertIn("bob", line)

    def test_once_per_interval(self):
        self.aimost(0)
        self.card()
        self.at(T0 + 3601); self.watch()
        self.at(T0 + 3700); self.watch()
        self.assertEqual(self.reminders(), 1)
        self.at(T0 + 7300); self.watch()
        self.assertEqual(self.reminders(), 2)

    def test_a_failed_post_is_tried_again_and_not_recorded(self):
        self.card()
        self.at(T0 + 4000)
        self.aimost(1, post_rc=1)
        self.watch()
        self.aimost(0)
        self.watch()
        self.assertEqual(self.reminders(), 2)  # the failed try and the retry both reached the bridge

    def test_the_interval_is_configurable(self):
        self.config({"playbook": {"remind_after": 60}}, user=True)
        self.aimost(0)
        self.card()
        self.at(T0 + 61)
        self.watch()
        self.assertEqual(self.reminders(), 1)

    def test_an_agreed_plan_has_no_agreement_card_to_remind(self):
        self.aimost(0)
        self.card()
        self.agree()
        self.at(T0 + 9000)
        self.watch()
        self.assertEqual(self.reminders(), 0)
        self.assertEqual(plan_cards.cards("delivery"), {})

    def test_an_expired_card_is_dropped(self):
        self.aimost(0)
        self.card(until=T0 + 3000)
        self.at(T0 + 9000)
        self.watch()
        self.assertEqual(self.reminders(), 0)
        self.assertEqual(plan_cards.cards("delivery"), {})

    def reach_step_4(self):
        self.agree()
        for who, n in (("builder", "1"), ("ai-most", "2")):
            self.as_(who); pb("start", "delivery", n); pb("done", "delivery", n, "--proof", "ok")
        self.as_("worker-7")
        pb("start", "delivery", "3"); pb("done", "delivery", "3", "--proof", "200")

    def test_the_step_card_ends_exactly_when_the_press_window_does(self):
        self.reach_step_4()
        seen = {}
        real = bridge.confirm_person

        def spy(*a, **kw):
            seen.update(plan_cards.cards("delivery"))
            return real(*a, **kw)
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        self.at(T0)
        with mock.patch.object(bridge, "confirm_person", spy):
            pb("ask", "delivery", "4")
        self.assertEqual([c["until"] for c in seen.values()], [T0 + 7200])

    def test_a_person_step_card_is_reminded_until_the_step_is_done(self):
        self.reach_step_4()
        self.aimost(0)
        self.card("step:4", to=("alice",))
        self.at(T0 + 3601)
        self.watch()
        self.assertEqual(self.reminders(), 1)
        self.assertIn("alice", [l for l in self.sent().splitlines() if "reminder" in l][0])
        ps.append("delivery", {"ev": "done", "step": 4, "by": "alice", "via": "chat", "sha": self.sha,
                               "sfp": ps.step_fp(cli.load("delivery")[1]["steps"][3]), "proof": "chat: ok from alice"})
        self.at(T0 + 8000)
        self.watch()
        self.assertEqual(self.reminders(), 1)
        self.assertEqual(plan_cards.cards("delivery"), {})

    def test_a_card_of_another_digest_is_dropped(self):
        self.reach_step_4()
        self.aimost(0)
        self.card("step:4", to=("alice",), sha="0" * 64)
        self.at(T0 + 3601)
        self.watch()
        self.assertEqual(self.reminders(), 0)

    def test_ask_opens_its_card_while_waiting_and_closes_it_after(self):
        seen = {}
        real = bridge.confirm_person

        def spy(*a, **kw):
            seen.update(plan_cards.cards("delivery"))
            return real(*a, **kw)
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        self.at(T0)
        with mock.patch.object(bridge, "confirm_person", spy):
            self.assertEqual(pb("ask", "delivery")[0], 0)
        self.assertEqual([k.split("#")[0] for k in seen], ["agree"])
        card = list(seen.values())[0]
        self.assertEqual(card["asked"], T0)
        self.assertEqual(card["to"], ["alice", "bob"])
        self.assertEqual(plan_cards.cards("delivery"), {})

    def test_the_card_window_is_two_hours_by_default_and_follows_ask_timeout(self):
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        for conf, expected in (({}, "7200"), ({"ask_timeout": 120}, "120"), ({"ask_timeout": 120, "card_timeout": 600}, "600")):
            ps.write("delivery", self.text + "\n" * (len(conf) + 1))  # a new digest: not agreed yet
            self.thread()
            self.config({"playbook": conf}, user=True)
            self.assertEqual(pb("ask", "delivery")[0], 0)
            self.assertIn("--timeout %s " % expected, self.sent().rsplit("confirm --spec -", 1)[1])


class Cannot(World):
    PLAN = EXAMPLE

    def setUp(self):
        super().setUp()
        self.agree()
        for who, n in (("builder", "1"), ("ai-most", "2")):
            self.as_(who); pb("start", "delivery", n); pb("done", "delivery", n, "--proof", "ok")
        self.as_("worker-7")
        pb("start", "delivery", "3"); pb("done", "delivery", "3", "--proof", "200")
        self.thread()

    def fails(self):
        return [r for r in ps.journal("delivery") if r.get("ev") == "fail" and r.get("step") == 4]

    def test_a_no_of_the_person_fails_the_step_and_its_if_not_runs(self):
        self.aimost(1, confirm_json={"id": "c1", "by": "alice"})
        rc, _, err = pb("ask", "delivery", "4")
        self.assertEqual(rc, 1)
        self.assertIn("Cannot", err)
        rec = self.fails()
        self.assertEqual((len(rec), rec[0]["by"], rec[0]["via"]), (1, "alice", "chat"))
        self.assertEqual(cli.load("delivery")[3]["marks"][4], "stop")  # If not: stop

    def test_if_not_fix_gives_another_round(self):
        text = EXAMPLE.replace('"ok" from alice | stop', '"ok" from alice | fix 2')
        ps.write("delivery", text)
        self.agree()
        self.thread()
        self.aimost(1, confirm_json={"id": "c1", "by": "alice"})
        pb("ask", "delivery", "4")
        st = cli.load("delivery")[3]
        self.assertEqual((st["marks"][4], st["rounds"][4]), ("wait", 1))

    def test_a_no_of_another_person_marks_nothing(self):
        self.aimost(1, confirm_json={"id": "c1", "by": "bob"})
        rc, _, err = pb("ask", "delivery", "4")
        self.assertEqual(rc, 1)
        self.assertIn("bob", err)
        self.assertEqual(self.fails(), [])

    def test_a_no_of_an_unknown_presser_with_two_people_is_only_declined(self):
        self.aimost(1, no_json_flag=True)
        rc, _, err = pb("ask", "delivery", "4")
        self.assertEqual(rc, 1)
        self.assertIn("declined", err)
        self.assertEqual(self.fails(), [])

    def test_a_no_of_an_unknown_presser_with_one_person_is_hers(self):
        self.config({"playbook": {"people": ["alice"]}}, user=True)
        self.config({"playbook": {"people": ["alice"]}})
        self.aimost(1, no_json_flag=True)
        pb("ask", "delivery", "4")
        self.assertEqual(self.fails()[0]["by"], "alice")

    def test_a_yes_is_done_with_who_and_when(self):
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        self.assertEqual(pb("ask", "delivery", "4")[0], 0)
        rec = [r for r in ps.journal("delivery") if r.get("ev") == "done" and r.get("step") == 4][0]
        self.assertEqual((rec["by"], rec["via"]), ("alice", "chat"))
        self.assertTrue(rec["t"])

    def test_a_no_after_the_step_is_done_fails_nothing(self):
        ps.append("delivery", {"ev": "done", "step": 4, "by": "alice", "via": "chat", "sha": cli.load("delivery")[2],
                               "sfp": ps.step_fp(cli.load("delivery")[1]["steps"][3]), "proof": "chat: ok from alice"})
        self.aimost(1, confirm_json={"id": "c1", "by": "alice"})
        rc, _, err = pb("ask", "delivery", "4")
        self.assertEqual(rc, 1)
        self.assertIn("cannot fail now", err)
        self.assertEqual(self.fails(), [])
        self.assertEqual(cli.load("delivery")[3]["marks"][4], "done")

    def test_the_card_says_what_the_buttons_mean(self):
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        pb("ask", "delivery", "4")
        sent = self.sent().split("confirm --spec -", 1)[1]
        self.assertIn("Done", sent)
        self.assertIn("Cannot", sent)

    def test_the_step_card_is_open_while_waiting(self):
        seen = {}
        real = bridge.confirm_person

        def spy(*a, **kw):
            seen.update(plan_cards.cards("delivery"))
            return real(*a, **kw)
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        with mock.patch.object(bridge, "confirm_person", spy):
            pb("ask", "delivery", "4")
        self.assertEqual([k.split("#")[0] for k in seen], ["step:4"])
        self.assertEqual(list(seen.values())[0]["to"], ["alice"])
        self.assertEqual(plan_cards.cards("delivery"), {})


class ChangedPlan(World):
    PLAN = EXAMPLE

    def setUp(self):
        super().setUp()
        self.config({"playbook": {"people": ["alice"]}}, user=True)
        self.config({"playbook": {"people": ["alice"]}})
        self.thread()

    def edit(self, old="roll out to the personal server", new="roll out to the second server"):
        ps.write("delivery", self.text.replace(old, new, 1))
        self.thread()

    def card(self):
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        self.assertEqual(pb("ask", "delivery")[0], 0)
        return self.sent().split("confirm --spec -", 1)[1]

    def test_the_card_says_what_changed(self):
        self.assertIn("agreed delivery", self.prompt("/playbook agree delivery"))
        self.edit()
        card = self.card()
        self.assertIn("playbook changed: 1 file (plan.md), +1 -1", card)

    def test_an_unchanged_plan_card_has_no_such_line(self):
        self.assertNotIn("playbook changed", self.card())

    def test_an_agreed_current_plan_has_no_changes(self):
        self.prompt("/playbook agree delivery")
        text, _, _, st = cli.load("delivery")
        self.assertEqual(plan_cards.changes("delivery", text, st), "")

    def test_without_the_agreed_copy_only_the_file_names(self):
        self.agree()  # an agreement written before the copies were kept
        self.edit()
        card = self.card()
        self.assertIn("playbook changed: 1 file (plan.md)", card)
        self.assertNotIn(", +", card)

    def test_done_steps_keep_their_marks(self):
        self.prompt("/playbook agree delivery")
        self.as_("builder"); pb("start", "delivery", "1"); pb("done", "delivery", "1", "--proof", "ok")
        self.edit()
        self.assertEqual(self.card().count("playbook changed"), 1)
        st = cli.load("delivery")[3]
        self.assertTrue(st["current"])
        self.assertEqual(st["marks"][1], "done")

    def test_watch_says_it_once_per_digest(self):
        self.prompt("/playbook agree delivery")
        self.edit()
        self.aimost(0)
        self.watch()
        self.watch()
        sent = self.sent()
        self.assertEqual(sent.count("— changed:"), 1)
        self.assertIn("post --thread %s" % ROOT, sent)
        self.assertIn("plan.md: 2 changed lines", sent)
        ps.write("delivery", self.text.replace("roll out to the personal server", "roll out to the third server"))
        self.thread()
        self.watch()
        self.assertEqual(self.sent().count("— changed:"), 2)

    def test_the_diff_is_a_post_of_its_own_before_the_card_not_in_the_card(self):
        self.prompt("/playbook agree delivery")
        self.edit()
        text, _, _, st = cli.load("delivery")
        lines = plan_cards.diff("delivery", text, st)
        self.assertEqual([l[0] for l in lines], ["-", "+"])
        card = self.card()
        before = self.sent().split("confirm --spec -", 1)[0]
        self.assertNotIn("personal server", card)  # only the removed line of the old text has it
        self.assertIn("personal server", before)
        self.assertIn("post --thread %s" % ROOT, before)
        self.assertIn("```", before)

    def test_a_long_diff_is_twenty_lines_and_the_count_of_the_rest(self):
        self.prompt("/playbook agree delivery")
        self.edit()
        text, _, _, st = cli.load("delivery")
        lines = plan_cards.diff("delivery", text + "x\n" * 23, st)  # 2 + 23 lines
        self.assertEqual(len(lines), 21)
        self.assertEqual(lines[-1], "… and 5 more lines")
        self.assertIn("changed lines", plan_cards.changes("delivery", text, st))

    def test_a_diff_line_is_cut_and_a_secret_is_not_shown(self):
        self.prompt("/playbook agree delivery")
        ps.write("delivery", self.text + "long " + "y" * 300 + "\nDEPLOY_TOKEN=s3cr3t-value\napi_key: other-secret\n")
        text, _, _, st = cli.load("delivery")
        lines = plan_cards.diff("delivery", text, st)
        self.assertTrue(all(len(l) <= 120 for l in lines))
        self.assertIn("DEPLOY_TOKEN changed", lines)
        self.assertIn("api_key changed", lines)
        self.assertNotIn("secret", "\n".join(lines).replace("DEPLOY", "").replace("api_key changed", ""))

    def test_no_path_of_the_machine_reaches_the_chat(self):
        self.prompt("/playbook agree delivery")
        self.edit()
        self.aimost(0)
        self.watch()
        self.card()
        self.assertNotIn(self.tmp, self.sent())

    def test_a_diff_of_twenty_one_lines_is_cut_to_twenty(self):
        self.prompt("/playbook agree delivery")
        self.edit()
        text, _, _, st = cli.load("delivery")
        lines = plan_cards.diff("delivery", text + "x\n" * 19, st)  # 2 + 19 lines
        self.assertEqual((len(lines), lines[-1]), (21, "… and 1 more lines"))

    def test_a_diff_of_twenty_lines_is_kept(self):
        self.prompt("/playbook agree delivery")
        self.edit()
        text, _, _, st = cli.load("delivery")
        lines = plan_cards.diff("delivery", text + "x\n" * 18, st)
        self.assertEqual(len(lines), 20)
        self.assertNotIn("more lines", lines[-1])

    def test_a_tampered_copy_is_not_the_agreed_text(self):
        self.prompt("/playbook agree delivery")
        with open(ps.path("delivery", "agreed.json")) as f:
            data = json.load(f)
        data["files"]["plan.md"] = data["files"]["plan.md"].replace("personal", "tampered")
        with open(ps.path("delivery", "agreed.json"), "w") as f:
            json.dump(data, f)
        self.edit()
        card = self.card()
        self.assertIn("playbook changed: 1 file (plan.md)", card)
        self.assertNotIn(", +", card)
        self.assertNotIn("tampered", self.sent())

    def test_watch_says_it_again_when_the_plan_is_changed_again_after_a_return_to_the_agreed(self):
        self.prompt("/playbook agree delivery")
        self.aimost(0)
        self.edit()
        self.watch()
        ps.write("delivery", self.text)  # back to the agreed text: nothing is changed
        self.watch()
        self.assertEqual(self.sent().count("— changed:"), 1)
        self.edit()  # the same edit as before is a change again
        self.watch()
        self.watch()
        self.assertEqual(self.sent().count("— changed:"), 2)

    def test_a_note_that_was_not_delivered_is_tried_again_and_then_said_once(self):
        self.prompt("/playbook agree delivery")
        self.edit()
        self.aimost(1, post_rc=1)
        self.watch()
        self.assertFalse(os.path.exists(ps.path("delivery", "announced.json")))
        self.aimost(0)
        self.watch()
        self.watch()
        self.assertEqual(self.sent().count("— changed:"), 2)  # the refused try and the one that went through
        self.assertTrue(os.path.exists(ps.path("delivery", "announced.json")))

    def test_watch_is_silent_while_a_card_of_that_digest_is_open(self):
        self.prompt("/playbook agree delivery")
        self.edit()
        self.aimost(0)
        plan_cards.open_card("delivery", "agree", ps.digest("delivery", ps.read("delivery")[0]), T0 + 86400, ["alice"])
        self.at(T0)
        self.watch()
        self.assertEqual(self.sent().count("— changed:"), 0)

    def test_a_stale_copy_is_not_the_agreed_text(self):
        self.prompt("/playbook agree delivery")
        self.edit()
        self.agree()  # agreed again without a copy: the kept copy is of the first agreement
        self.edit("roll out to the second server", "roll out to the fourth server")
        card = self.card()
        self.assertIn("playbook changed: 1 file (plan.md)", card)
        self.assertNotIn(", +", card)

    def test_watch_is_silent_for_an_agreed_current_plan(self):
        self.prompt("/playbook agree delivery")
        self.aimost(0)
        self.watch()
        self.assertEqual(self.sent().count("— changed:"), 0)


class ChangedCase(World):
    """A concept + values + README case: the summary is per file, from the kept text of each."""

    def setUp(self):
        super().setUp()
        self.config({"playbook": {"people": ["alice"]}}, user=True)
        self.config({"playbook": {"people": ["alice"]}})
        import subprocess
        self.repo = os.path.join(self.tmp, "repo")
        subprocess.run(["git", "init", "-q", self.repo], check=True)
        self.case = os.path.join(self.repo, "work-plans", "runs", "20261130-1900_app-to-b")
        self.write(os.path.join(self.repo, "work-plans", "app-move.md"), CONCEPT)
        self.write(os.path.join(self.case, "values.env"), "# concept: work-plans/app-move.md\n" + VALUES)
        self.write(os.path.join(self.case, "README.md"), README)
        self.assertEqual(pb("new", "--case", self.case)[0], 0)
        ps.append("app-to-b", {"ev": "thread", "root": ROOT, "sha": "x"})

    def test_the_card_names_the_changed_file_with_its_lines(self):
        self.assertIn("agreed app-to-b", self.prompt("/playbook agree app-to-b"))
        self.write(os.path.join(self.case, "README.md"), README.replace("19:30", "20:00"))
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        self.assertEqual(pb("ask", "app-to-b")[0], 0)
        card = self.sent().split("confirm --spec -", 1)[1]
        self.assertIn("playbook changed: 1 file (readme), +1 -1", card)

    def test_a_case_file_that_is_not_the_agreed_one_gives_the_file_name_only(self):
        self.assertIn("agreed app-to-b", self.prompt("/playbook agree app-to-b"))
        with open(ps.path("app-to-b", "agreed.json")) as f:
            data = json.load(f)
        data["files"]["readme"] = data["files"]["readme"].replace("19:30", "18:45")
        with open(ps.path("app-to-b", "agreed.json"), "w") as f:
            json.dump(data, f)
        self.write(os.path.join(self.case, "README.md"), README.replace("19:30", "20:00"))
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        pb("ask", "app-to-b")
        card = self.sent().split("confirm --spec -", 1)[1]
        self.assertIn("playbook changed: 1 file (readme)", card)
        self.assertNotIn(", +", card)
        self.assertNotIn("18:45", self.sent())

    def test_a_case_card_carries_the_diff_of_its_file(self):
        self.assertIn("agreed app-to-b", self.prompt("/playbook agree app-to-b"))
        self.write(os.path.join(self.case, "README.md"), README.replace("19:30", "20:00"))
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        pb("ask", "app-to-b")
        before, card = self.sent().split("confirm --spec -", 1)
        self.assertNotIn("20:00", card)
        self.assertIn("20:00", before)
        self.assertIn("19:30", before)
        self.assertIn("readme:", before)

    def test_a_case_agreed_without_a_copy_gives_the_file_name_only(self):
        self.assertIn("agreed app-to-b", self.prompt("/playbook agree app-to-b"))
        os.unlink(ps.path("app-to-b", "agreed.json"))
        self.write(os.path.join(self.case, "README.md"), README.replace("19:30", "20:00"))
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        pb("ask", "app-to-b")
        card = self.sent().split("confirm --spec -", 1)[1]
        self.assertIn("playbook changed: 1 file (readme)", card)
        self.assertNotIn(", +", card)


def rewrite_cards(name, change):
    """Edit the stored cards in place (to stage a card of a process that is gone)."""
    data = plan_cards.cards(name)
    for c in data.values():
        change(c)
    with open(ps.path(name, "cards.json"), "w") as f:
        json.dump(data, f)


class CardWindow(World):
    def setUp(self):
        super().setUp()
        self.thread()

    def test_the_card_ends_exactly_when_the_press_window_does(self):
        seen = {}
        real = bridge.confirm_person

        def spy(*a, **kw):
            seen.update(plan_cards.cards("delivery"))
            return real(*a, **kw)
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        self.at(T0)
        with mock.patch.object(bridge, "confirm_person", spy):
            self.assertEqual(pb("ask", "delivery")[0], 0)
        self.assertEqual([c["until"] for c in seen.values()], [T0 + 7200])

    def test_check_does_not_warn_about_a_window_shorter_than_the_reminder_interval(self):
        # such a card is reminded at half its life instead (CardLife.test_a_card_shorter_than_the_interval_is_reminded_at_half_its_life)
        self.config({"playbook": {"card_timeout": 600, "remind_after": 3600}}, user=True)
        self.assertNotIn("remind_after", pb("check", "delivery")[2])

    def test_check_is_quiet_when_a_reminder_can_come(self):
        rc, _, err = pb("check", "delivery")
        self.assertNotIn("remind_after", err)


class DeadAsker(CardsWorld):
    def test_a_card_of_a_killed_ask_is_dropped_not_reminded(self):
        import subprocess
        gone = subprocess.Popen(["true"])
        gone.wait()
        self.aimost(0)
        self.card()
        rewrite_cards("delivery", lambda c: c.update(pid=gone.pid))
        self.at(T0 + 3601)
        self.watch()
        self.assertEqual(self.reminders(), 0)
        self.assertEqual(plan_cards.cards("delivery"), {})

    def test_a_reused_pid_is_not_the_asking_process(self):
        self.aimost(0)
        self.card()
        rewrite_cards("delivery", lambda c: c.update(pid=os.getpid(), pstart="1"))
        self.at(T0 + 3601)
        self.watch()
        self.assertEqual(self.reminders(), 0)
        self.assertEqual(plan_cards.cards("delivery"), {})

    def test_a_card_of_a_gone_process_is_not_open(self):
        self.card()
        self.at(T0 + 10)
        self.assertTrue(plan_cards.is_open("delivery", "agree", self.sha))
        rewrite_cards("delivery", lambda c: c.update(pid=os.getpid(), pstart="1"))
        self.assertFalse(plan_cards.is_open("delivery", "agree", self.sha))

    def test_the_card_of_a_living_ask_is_reminded(self):
        self.aimost(0)
        self.card()
        self.assertEqual(list(plan_cards.cards("delivery").values())[0]["pid"], os.getpid())
        self.at(T0 + 3601)
        self.watch()
        self.assertEqual(self.reminders(), 1)


class TwoAsks(CardsWorld):
    def test_two_cards_of_one_plan_are_two_records(self):
        k1 = plan_cards.open_card("delivery", "agree", self.sha, T0 + 86400, ["alice"])
        k2 = plan_cards.open_card("delivery", "agree", self.sha, T0 + 86400, ["bob"])
        self.assertNotEqual(k1, k2)
        self.assertEqual(len(plan_cards.cards("delivery")), 2)
        plan_cards.close_card("delivery", k1)
        self.assertEqual(list(plan_cards.cards("delivery")), [k2])
        self.assertTrue(plan_cards.is_open("delivery", "agree", self.sha))


class NonApproverRefusal(World):
    def test_a_no_of_someone_else_declines_nothing_and_says_so(self):
        self.thread()
        self.aimost(1, confirm_json={"id": "c1", "by": "carol"})
        rc, _, err = pb("ask", "delivery")
        self.assertEqual(rc, 1)
        self.assertNotIn("declined", err)
        post = self.sent().split("post --thread", 1)[1]
        for word in ("carol", "not an approver", "nothing is declined", "ask again"):
            self.assertIn(word, post)
        self.assertEqual(self.approvals(), [])

    def test_a_no_of_an_unknown_presser_is_not_a_decline_either(self):
        self.thread()
        self.aimost(1, confirm_json={"id": "c1"})
        rc, _, err = pb("ask", "delivery")
        self.assertEqual(rc, 1)
        self.assertNotIn("declined", err)


if __name__ == "__main__":
    import unittest
    unittest.main()
