"""playbook.lang: the fixed phrases put into chat come in the configured language; English is the default and the fallback."""

import json
import re
import unittest

import ai_most_confirm_rules as rules
from aipb import config, lang, plan_cards, plan_handover
from aipb import plan as cli
from aipb import plan_store as ps
from test_plan import EXAMPLE, PlanWorld, pb
from test_plan_person_press import ROOT

SPEC = re.compile(r"%[-+ #0]*\d*(?:\.\d+)?[sdr]")
LATIN_WORD = ("md.playbook",)  # the word "playbook" stays Latin in Russian: its phrase is the same in both languages
LONG = "very long words about the rollout of the whole service to every host we have, " * 12


def cards(sent: str) -> list:
    """The descriptions of the cards the fake `aimost` was asked to post, in order."""
    lines = sent.splitlines()
    return [json.loads(lines[i + 1]) for i, l in enumerate(lines) if l.startswith("confirm --spec -")]


class Table(unittest.TestCase):
    def test_every_id_has_both_languages_with_the_same_placeholders(self):
        for mid, row in lang.T.items():
            self.assertEqual(set(row), {"en", "ru"}, mid)
            self.assertEqual(SPEC.findall(row["en"]), SPEC.findall(row["ru"]), mid)
            if mid not in lang.FOR_AGENTS and mid not in LATIN_WORD:
                self.assertNotEqual(row["ru"], row["en"], mid)

    def test_russian_text_is_cyrillic_where_it_is_a_phrase(self):
        for mid, row in lang.T.items():
            if mid not in lang.FOR_AGENTS and mid not in LATIN_WORD:
                self.assertTrue(re.search("[а-яА-Я]", row["ru"]), mid)

    def test_say_falls_back_to_english_and_never_crashes(self):
        for cfg in (None, {}, {"playbook": {}}, {"playbook": {"lang": "xx"}}, {"playbook": {"lang": None}},
                    {"playbook": {"lang": "EN"}}):
            self.assertEqual(lang.say(cfg, "n.done", "x", "y"), "playbook x is done: y")
        self.assertEqual(lang.say({"playbook": {"lang": "ru"}}, "n.done", "x", "y"), "playbook x выполнен: y")

    def test_a_missing_russian_entry_gives_english(self):
        lang.T["t.only_en"] = {"en": "only %s"}
        try:
            self.assertEqual(lang.say({"playbook": {"lang": "ru"}}, "t.only_en", "a"), "only a")
        finally:
            del lang.T["t.only_en"]

    def test_a_phrase_without_arguments_keeps_its_percent_signs(self):
        lang.T["t.pct"] = {"en": "100% sure"}
        try:
            self.assertEqual(lang.say(None, "t.pct"), "100% sure")
        finally:
            del lang.T["t.pct"]

    def test_russian_plan_summary_and_fit(self):
        ru = {"playbook": {"lang": "ru"}}
        spec = plan_cards.fit({"do": "d", "why": "w", "steps": ["s"] * 9, "keeps": "k", "rollback": "r"}, ru)
        self.assertEqual(spec["steps"][-1], "… и ещё шагов: 3")
        self.assertEqual(rules.check(spec), [])


class Ru(PlanWorld):
    """Cards built with playbook.lang = ru pass the real ai-most rules (the fake applies them to every card it is asked for)."""
    PLAN = EXAMPLE

    def setUp(self):
        super().setUp()
        self.config({"playbook": {"lang": "ru", "people": ["alice"]}}, user=True)

    def thread(self):
        ps.append("delivery", {"ev": "thread", "root": ROOT, "sha": ps.digest("delivery", ps.read("delivery")[0])})

    def card(self, *args):
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        rc, out, err = pb("ask", "delivery", *args)
        self.assertEqual(rc, 0, err + out)
        return cards(self.sent())[-1]

    def test_the_agreement_card_is_russian_and_within_the_rules(self):
        self.thread()
        card = self.card()
        self.assertTrue(card["do"].startswith("Согласовать playbook delivery @"), card["do"])
        self.assertIn("aipb playbook stop delivery <step>", card["rollback"])  # a command stays as it is
        self.assertEqual(rules.check(plan_cards.fit(card)), [])

    def test_long_titles_and_goals_still_make_a_card(self):
        ps.write("delivery", EXAMPLE.replace("builder inside ai-most", LONG).replace("the builder page opens", LONG))
        self.thread()
        card = self.card()
        self.assertEqual(rules.check(card), [])
        self.assertTrue(card["do"].startswith("Согласовать playbook"))
        self.assertLessEqual(len(card["do"]), 160)

    def test_a_goal_that_reads_as_a_command_still_makes_a_card(self):
        ps.write("delivery", EXAMPLE.replace("the builder page opens", "-d && rm -rf x; `ls` | cat the page opens"))
        self.thread()
        self.assertEqual(rules.check(self.card()), [])

    def test_the_changed_plan_card_says_it_in_russian(self):
        self.assertIn("agreed delivery", self.prompt_agree())
        ps.write("delivery", EXAMPLE.replace("the builder page opens", "the builder page opens " + LONG))
        self.thread()
        card = self.card()
        self.assertEqual(card["steps"][0], "playbook изменён, файлов: 1 (plan.md), +%d -1" % 1)
        self.assertEqual(rules.check(card), [])
        self.assertIn("что изменилось в playbook", self.sent())

    def prompt_agree(self):
        return cli.handle_prompt({"session_id": "human-sid", "prompt": "/playbook agree delivery", "cwd": self.project})

    def test_the_reminder_is_russian(self):
        plan = cli.load("delivery")[1]
        txt = plan_cards._text({"playbook": {"lang": "ru"}}, "delivery", "agree", {"to": ["alice"], "asked": 1.0}, plan, 7201.0)
        self.assertEqual(txt, "напоминание: playbook delivery ждёт согласия: @alice — нажмите кнопку на карточке выше (спросили 2 ч назад).")

    def test_the_threads_first_post_is_russian(self):
        self.aimost(0)
        plan_handover.ensure_thread(config.load(), "delivery")
        sent = self.sent()
        self.assertIn("playbook delivery — builder inside ai-most", sent)
        self.assertIn("**Цель:** ", sent)


class RuPerson(PlanWorld):
    def setUp(self):
        super().setUp()
        self.config({"playbook": {"lang": "ru"}}, user=True)
        self.agree()
        for who, n in (("builder", "1"), ("ai-most", "2")):
            self.as_(who); pb("start", "delivery", n); pb("done", "delivery", n, "--proof", "ok")
        self.as_("worker-7")
        pb("start", "delivery", "3"); pb("done", "delivery", "3", "--proof", "200")
        ps.append("delivery", {"ev": "thread", "root": ROOT, "sha": ps.digest("delivery", ps.read("delivery")[0])})

    def test_the_persons_step_card_is_russian_and_within_the_rules(self):
        self.aimost(0, confirm_json={"id": "c1", "by": "alice"})
        self.assertEqual(pb("ask", "delivery", "4")[0], 0)
        card = cards(self.sent())[-1]
        self.assertTrue(card["do"].startswith("Подтвердить шаг 4: look at the page playbook delivery"), card["do"])
        self.assertIn("Готово", card["steps"][1])
        self.assertEqual(rules.check(card), [])

    def test_the_handover_to_the_person_is_russian(self):
        self.aimost(0)
        plan_handover.notify(config.load(), "delivery")
        self.assertIn("— ваш:", self.sent())
        self.assertIn("/playbook agree delivery 4", self.sent())


if __name__ == "__main__":
    unittest.main()


class AgentNoticesStayEnglish(unittest.TestCase):
    def test_a_notice_to_an_agent_is_the_same_in_both_languages(self):
        for mid in lang.FOR_AGENTS:
            self.assertEqual(lang.T[mid]["ru"], lang.T[mid]["en"], mid)


class WrongPressNote(unittest.TestCase):
    def test_the_thread_note_of_a_wrong_press_has_both_languages(self):
        en = lang.say({}, "ask.wrong_press_post", "p", "2", "Roll it", "alice", "bob", "bob")
        ru = lang.say({"playbook": {"lang": "ru"}}, "ask.wrong_press_post", "p", "2", "Roll it", "alice", "bob", "bob")
        self.assertIn("step 2 «Roll it»", en)
        self.assertIn("шаг 2 «Roll it»", ru)
        self.assertIn("nothing is marked", en)
        self.assertRegex(ru, "[а-яА-Я]")
        self.assertIn("alice", ru)
