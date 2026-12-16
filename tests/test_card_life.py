"""The life of a card: the plan says it (`Agree within:`, `Go within:`, a step's `within:`), else the configuration; the tool sends it
as the card's `ttl` (ai-most closes a card without one after its own 15 minutes), and the wait of the call never outlives it.
The plugin reads the same headers (tests/vectors/plan-parse.json, plan_parse_test.go)."""

import json

from aipb import plan as cli
from aipb import plan_cards, plan_format as pf, plan_store as ps
from test_plan import EXAMPLE, pb
from test_plan_approvers import ROOT, World, with_approvers


def table_with(extra_col, cells):
    """EXAMPLE with one more column; `cells` — the value of the column for each step number."""
    out = []
    for line in EXAMPLE.splitlines():
        if line.startswith("| # "):
            line += " %s |" % extra_col
        elif line.startswith("|---"):
            line += "---|"
        elif line.startswith("| ") and line[2].isdigit():
            line += " %s |" % cells.get(line[2], "")
        out.append(line)
    return "\n".join(out) + "\n"


class Parse(World):
    def parse(self, head):
        return pf.parse(EXAMPLE.replace("Goal:", head + "Goal:", 1))

    def test_both_headers_are_read_and_absent_when_the_plan_says_none(self):
        plan, errors = self.parse("Go within: 30m\nAgree within: 2h\n")
        self.assertEqual((errors, plan["go_within"], plan["agree_within"]), ([], "30m", "2h"))
        plain, _ = self.parse("")
        self.assertNotIn("go_within", plain)
        self.assertNotIn("agree_within", plain)

    def test_go_within_is_not_the_go_header(self):
        plan, _ = self.parse("Go within: 30m\n")
        self.assertNotIn("go", plan)
        plan, _ = self.parse("Go within: 30m\nGo: none\n")
        self.assertEqual((plan["go"], plan["go_within"]), ("none", "30m"))

    def test_the_first_line_of_each_stands(self):
        plan, _ = self.parse("Go within: 30m\nGo within: 5h\nAgree within: 1h\nAgree within: 9h\n")
        self.assertEqual((plan["go_within"], plan["agree_within"]), ("30m", "1h"))

    def test_bounds_are_a_minute_to_a_week_in_the_form_of_within(self):
        for ok in ("1m", "30m", "2h", "7d", "10080m", "168h"):
            plan, _ = self.parse("Go within: %s\nAgree within: %s\n" % (ok, ok))
            self.assertEqual(pf.header_problems(plan), [], ok)
        for bad in ("0m", "8d", "10081m", "169h", "soon", "30", "30s", "-5m", "1.5h"):
            plan, _ = self.parse("Go within: %s\n" % bad)
            out = pf.header_problems(plan)
            self.assertEqual(len(out), 1, bad)
            self.assertIn("Go within: %r" % bad, out[0])
            plan, _ = self.parse("Agree within: %s\n" % bad)
            self.assertIn("Agree within: %r" % bad, pf.header_problems(plan)[0], bad)

    def test_check_refuses_a_bad_life_and_names_it(self):
        ps.write("delivery", with_approvers("Go within: 3w\n"))
        rc, _, err = pb("check", "delivery")
        self.assertEqual(rc, 1)
        self.assertIn("Go within: '3w'", err)

    def test_a_life_is_agreed_text(self):
        self.assertNotEqual(pf.sha(EXAMPLE), pf.sha(EXAMPLE.replace("Goal:", "Agree within: 1h\nGoal:", 1)))


class Life(World):
    def test_the_plan_then_the_configuration_then_two_hours(self):
        plan, _ = pf.parse(EXAMPLE.replace("Goal:", "Go within: 20m\nAgree within: 3h\nGoal:", 1))
        bare, _ = pf.parse(EXAMPLE)
        s = {"within": "45m"}
        self.assertEqual(plan_cards.life({}, plan, "agree"), 3 * 3600)
        self.assertEqual(plan_cards.life({}, plan, "go"), 20 * 60)
        self.assertEqual(plan_cards.life({}, plan, "step", s), 45 * 60)
        self.assertEqual(plan_cards.life({}, plan, "step", {}), 20 * 60)  # no within of its own: the go's
        self.assertEqual(plan_cards.life({}, bare, "step", {}), 7200)
        self.assertEqual(plan_cards.life({}, bare, "agree"), 7200)
        self.assertEqual(plan_cards.life({"playbook": {"card_timeout": 7200 * 2}}, bare, "agree"), 14400)
        self.assertEqual(plan_cards.life({"playbook": {"card_timeout": 7200 * 2}}, plan, "agree"), 3 * 3600)  # the plan first
        self.assertEqual(plan_cards.life({}, bare, "go", fallback=3600), 3600)

    def test_an_absurd_life_is_cut_to_what_ai_most_allows(self):
        bare, _ = pf.parse(EXAMPLE)
        self.assertEqual(plan_cards.life({"playbook": {"card_timeout": 10 ** 9}}, bare, "agree"), 7 * 86400)
        self.assertEqual(plan_cards.with_ttl({"do": "x"}, 10 ** 9)["ttl"], 7 * 86400)
        self.assertEqual(plan_cards.with_ttl({"do": "x"}, 0.2)["ttl"], 1)
        self.assertEqual(plan_cards.with_ttl({"do": "x"}, 7200.9)["ttl"], 7200)  # whole seconds
        spec = {"do": "x"}
        plan_cards.with_ttl(spec, 60)
        self.assertEqual(spec, {"do": "x"})  # a copy


class Sent(World):
    def ttls(self):
        out, lines = [], self.sent().splitlines()
        for i, l in enumerate(lines):
            if l.startswith("confirm --spec"):
                out.append((l, json.loads(lines[i + 1])))
        return out

    def asked(self, text, cfg=None, step=None):
        ps.write("delivery", text)
        self.thread()
        if cfg:
            self.config({"playbook": dict(cfg, people=["alice", "bob"])}, user=True)
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        if step:
            self.agree()
            for who, n in (("builder", "1"), ("ai-most", "2")):
                self.as_(who); pb("start", "delivery", n); pb("done", "delivery", n, "--proof", "ok")
            self.as_("worker-7")
            pb("start", "delivery", "3"); pb("done", "delivery", "3", "--proof", "200")
            self.assertEqual(pb("ask", "delivery", step)[0], 0)
        else:
            self.assertEqual(pb("ask", "delivery")[0], 0)
        return self.ttls()[-1]

    def test_the_agreement_card_lives_two_hours_by_default_and_waits_as_long(self):
        line, spec = self.asked(with_approvers())
        self.assertEqual(spec["ttl"], 7200)
        self.assertIn("--timeout 7200 ", line + " ")

    def test_the_agreement_card_follows_agree_within(self):
        line, spec = self.asked(with_approvers("Approvers: alice, bob\nAgree within: 3h\n"))
        self.assertEqual(spec["ttl"], 10800)
        self.assertIn("--timeout 10800 ", line + " ")

    def test_the_configuration_is_the_fallback_and_an_absurd_one_is_cut(self):
        self.assertEqual(self.asked(with_approvers(), cfg={"card_timeout": 7200 * 2})[1]["ttl"], 14400)
        ps.write("delivery", with_approvers() + "\n")  # a new digest
        line, spec = self.asked(with_approvers() + "\n\n", cfg={"card_timeout": 10 ** 9})
        self.assertEqual(spec["ttl"], 7 * 86400)

    def test_a_person_steps_card_lives_its_within_else_the_go_within_else_the_default(self):
        within = table_with("Within", {"4": "45m"})
        self.assertEqual(self.asked(within, step="4")[1]["ttl"], 2700)

    def test_a_step_without_within_takes_go_within(self):
        text = EXAMPLE.replace("Goal:", "Go within: 90m\nGoal:", 1)
        self.assertEqual(self.asked(text, step="4")[1]["ttl"], 5400)

    def test_a_step_without_either_takes_the_default(self):
        self.assertEqual(self.asked(EXAMPLE, step="4")[1]["ttl"], 7200)

    def test_every_card_sent_holds_the_ttl_ai_most_will_take(self):
        self.asked(with_approvers())  # the fake ai-most (ai_most_confirm_rules) refuses a card whose ttl is not a number in range

    def go(self, text, cfg=None):
        from aipb import config
        ps.write("delivery", text)
        self.thread()
        if cfg:
            self.config({"playbook": dict(cfg, people=["alice", "bob"])}, user=True)
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        _, plan, sha, _ = cli.load("delivery")
        cli.ask_go(config.load(), "delivery", plan, plan["steps"][0], sha)
        return self.ttls()[-1]

    def test_the_go_card_lives_go_within_and_waits_as_long(self):
        line, spec = self.go(with_approvers("Approvers: alice, bob\nGo within: 20m\n"))
        self.assertEqual(spec["ttl"], 1200)
        self.assertIn("--timeout 1200 ", line + " ")

    def test_the_go_card_without_go_within_keeps_the_ask_timeout(self):
        line, spec = self.go(with_approvers(), cfg={"ask_timeout": 900})
        self.assertEqual(spec["ttl"], 900)
        self.assertEqual(self.go(with_approvers() + "\n\n")[1]["ttl"], 900)


class Timer(World):
    def test_the_timer_orders_the_step_card_for_its_own_life(self):
        text = table_with("Within", {"4": "45m"})
        ps.write("delivery", text)
        self.thread()
        self.aimost(0)
        self.agree()
        for who, n in (("builder", "1"), ("ai-most", "2")):
            self.as_(who); pb("start", "delivery", n); pb("done", "delivery", n, "--proof", "ok")
        self.as_("worker-7")
        pb("start", "delivery", "3"); pb("done", "delivery", "3", "--proof", "200")
        self.at(1_800_000_000.0)
        self.assertEqual(pb("watch")[0], 0)
        (rec,) = plan_cards.cards("delivery").values()
        self.assertEqual(rec["until"] - rec["asked"], 2700)  # the record ends when the card does: the step's within


class Skeleton(World):
    def test_a_value_may_not_change_the_life_of_a_card(self):
        from aipb import plan_autorun
        a, _ = pf.parse(EXAMPLE.replace("Goal:", "Go within: 20m\nGoal:", 1))
        for other in ("Go within: 30m\n", "Agree within: 20m\n", ""):
            b, _ = pf.parse(EXAMPLE.replace("Goal:", other + "Goal:", 1))
            self.assertNotEqual(plan_autorun.skeleton(a), plan_autorun.skeleton(b), other)


class Settings(Sent):
    def test_a_setting_under_a_minute_or_unreadable_gives_the_default_not_a_short_life(self):
        bare, _ = pf.parse(EXAMPLE)
        for bad in (30, 0.5, 59, "x", -5, 0, None, True):
            cfg = {"playbook": {"card_timeout": bad}}
            self.assertEqual(plan_cards.life(cfg, bare, "agree"), 7200, bad)
            self.assertEqual(plan_cards.life(cfg, bare, "step", {}), 7200, bad)
            cfg = {"playbook": {"ask_timeout": bad}}
            self.assertEqual(plan_cards.life(cfg, bare, "go", fallback=cli.ask_timeout(cfg)), 1800, bad)
        self.assertEqual(plan_cards.life({"playbook": {"card_timeout": 60}}, bare, "agree"), 60)
        self.assertEqual(plan_cards.life({"playbook": {"ask_timeout": 900}}, bare, "go", fallback=cli.ask_timeout({"playbook": {"ask_timeout": 900}})), 900)

    def test_the_go_card_of_the_tool_is_thirty_minutes_when_nothing_says_otherwise(self):
        self.assertEqual(cli.ask_timeout({}), 1800)
        line, spec = self.go(with_approvers())
        self.assertEqual(spec["ttl"], 1800)
        self.assertIn("--timeout 1800 ", line + " ")

    def test_an_explicit_ask_timeout_still_wins_for_the_go_card(self):
        self.assertEqual(self.go(with_approvers(), cfg={"ask_timeout": 900})[1]["ttl"], 900)

    def test_the_ttl_of_a_card_with_little_time_left_is_not_lifted_to_the_default(self):
        self.assertEqual(plan_cards.with_ttl({"do": "x"}, 20)["ttl"], 20)  # the fresh card after another person's press lives what is left
