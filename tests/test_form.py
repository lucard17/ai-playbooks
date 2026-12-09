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

    def test_a_long_first_line_goes_below_a_short_one(self):
        out = form.conform("playbook x — " + LONG + "\n**Goal:** " + LONG)
        self.assertIsNone(rules.problem(out), rules.problem(out))
        self.assertLessEqual(len(out.splitlines()[0]), form.FIRST_MAX)

    def test_a_digest_is_not_an_at_sign_word(self):
        self.assertNotIn("@3fa2b1c9", form.conform("agreed by autorun @3fa2b1c9 now"))
        self.assertIn("@l17", form.conform("tell @l17 now"))  # a login stays

    def test_a_long_flat_post_gets_list_items_and_stays_whole(self):
        out = form.conform(LONG * 3)
        self.assertIsNone(rules.problem(out), rules.problem(out))
        self.assertIn("- ", out)
        words = re.sub(r"[-\s…]+", " ", out).split()
        self.assertIn("lazy", words)

    def test_a_post_is_cut_under_the_server_limit(self):
        self.assertLess(len(form.conform("\n".join("- item " + LONG for _ in range(400)))), 16383)

    def test_conform_twice_is_conform_once(self):
        t = "p " + LONG + "\n- " + LONG + "\n" + LONG
        self.assertEqual(form.conform(form.conform(t)), form.conform(t))


if __name__ == "__main__":
    unittest.main()
