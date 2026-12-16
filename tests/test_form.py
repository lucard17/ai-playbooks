"""The form of a chat post: whatever plan text a phrase of aipb carries, the post that goes out is one ai-most accepts."""

import re
import unittest

import ai_most_post_rules as rules
from aipb import form, lang

LONG = "the quick brown fox jumps over the lazy dog, then merges the branch; " * 12


def fill(template):
    n = len(re.findall(r"%[sd]", template))
    parts = re.split(r"(%[sd])", template)
    out, i = [], 0
    for p in parts:
        if p == "%d":
            out.append("12"); i += 1
        elif p == "%s":
            out.append(LONG[:300 + 20 * i]); i += 1
        else:
            out.append(p)
    return "".join(out)


class Conform(unittest.TestCase):
    def test_text_in_form_is_unchanged(self):
        for t in ("point\n**Goal:** make it work\n- 1. step - who", "short"):
            self.assertEqual(form.conform(t), t)

    def test_every_phrase_of_aipb_in_both_languages_is_in_form_with_long_plan_text(self):
        for key, v in lang.T.items():
            for code, t in v.items():
                out = form.conform(fill(t))
                self.assertIsNone(rules.problem(out), "%s/%s: %s" % (key, code, rules.problem(out)))

    def test_a_link_on_the_last_line_stays_a_line_of_its_own_and_the_post_is_in_form(self):
        link = "https://chat.example.test/plug/ai-playbooks/run/run-0123456789ab"
        out = form.conform("playbook x is yours: " + LONG + "\n" + link)
        self.assertIsNone(rules.problem(out), rules.problem(out))
        self.assertEqual(out.splitlines()[-1], link)
        self.assertEqual(out.count(link), 1)
        self.assertEqual(form.conform("short\n" + link), "short\n" + link)  # a post in form is untouched

    def test_a_long_first_line_goes_below_a_short_one(self):
        out = form.conform("playbook x — " + LONG + "\n**Goal:** " + LONG)
        self.assertIsNone(rules.problem(out), rules.problem(out))
        self.assertLessEqual(len(out.splitlines()[0]), form.FIRST_MAX)

    def test_a_digest_is_not_an_at_sign_word_but_a_login_stays(self):
        self.assertNotIn("@3fa2b1c9", form.conform("agreed by autorun @3fa2b1c9 now " + LONG))
        self.assertIn("@l17", form.conform("tell @l17 now " + LONG))
        self.assertIn("@cafebabe-bot", form.conform("tell @cafebabe-bot now " + LONG))  # a login that only starts like a digest
        self.assertIn("pre/@0123abcd", form.conform("path pre/@0123abcd " + LONG))  # an address with an at-sign inside it
        self.assertIn("`@3fa2b1c9`", form.conform("code `@3fa2b1c9` " + LONG))

    def test_a_post_that_ai_most_accepts_is_returned_unchanged_fences_and_quotes_included(self):
        diff = "plan changed\n```\n" + "\n".join("-old line %d" % i for i in range(40)) + "\n```"
        log = "the log\n```\n" + "log line\n" * 80 + "```"
        quote = "> " + LONG + "\nanswer"
        for t in (diff, log, quote):
            self.assertIsNone(rules.problem(t))
            self.assertEqual(form.conform(t), t)

    def test_no_word_is_lost_a_long_item_goes_on_as_further_items(self):
        t = "point\n**Goal:** " + LONG * 2 + "\n- 1. " + LONG
        out = form.conform(t)
        self.assertIsNone(rules.problem(out), rules.problem(out))
        strip = lambda x: sorted(w for w in re.findall(r"\S+", x) if w not in ("-", "**Goal:**", "1."))
        self.assertEqual(strip(out), strip(t))

    def test_a_markdown_link_is_never_broken(self):
        link = "[a link with several words in it](https://example.com/x)"
        for pad in range(0, 340, 7):
            out = form.conform("p " * pad + link + " " + LONG)
            self.assertIn(link, out)

    def test_text_around_a_fence_or_a_quote_does_not_join_into_one_paragraph(self):
        t = LONG + "\n```\ncode\n```\n" + LONG + "\n> quoted\n" + LONG
        out = form.conform(t)
        self.assertIsNone(rules.problem(out), rules.problem(out))
        self.assertIn("```\ncode\n```", out)
        self.assertIn("> quoted", out)

    def test_a_fuzz_of_mixed_text_is_in_form_and_stable(self):
        import random
        rnd = random.Random(7)
        words = ["alpha", "beta", "`cmd`", "@l17", "done.", "ok;", "[a link](http://h/p)", "http://example.com/" + "p" * 80, "\u043c\u0438\u0440"]
        extra = ["> quoted", "```", "| a | b |", "**Goal:** g", "- item", "1. num", "# H", ""]
        for _ in range(1500):
            lines = [rnd.choice(extra) if rnd.random() < .35 else " ".join(rnd.choice(words) for _ in range(rnd.choice([3, 30, 90, 300])))
                     for _ in range(rnd.choice([1, 2, 4, 8]))]
            t = "\n".join(lines)
            if t.count("```") % 2:
                continue  # an unbalanced fence swallows the rest: the guard sees nothing to measure
            o = form.conform(t)
            self.assertIsNone(rules.problem(o), repr(t[:100]))
            self.assertLessEqual(len(o), 16000)

    def test_the_copy_of_the_rules_in_the_package_is_the_one_in_the_tests(self):
        import random
        rnd = random.Random(3)
        for _ in range(600):
            t = "\n".join(rnd.choice(["", "- x", "**F:** y", "> q", "```", "w " * rnd.choice([10, 80, 200])]) for _ in range(rnd.choice([1, 3, 6])))
            self.assertEqual(form.problem(t), rules.problem(t))

    def test_a_post_is_cut_under_the_server_limit(self):
        self.assertLess(len(form.conform("\n".join("- item " + LONG for _ in range(400)))), 16383)

    def test_conform_twice_is_conform_once(self):
        t = "p " + LONG + "\n- " + LONG + "\n" + LONG
        self.assertEqual(form.conform(form.conform(t)), form.conform(t))


if __name__ == "__main__":
    unittest.main()
