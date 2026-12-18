"""The terms rule (decision D43): a person reads only "playbook" (the agreed template) and "run" (its execution).

The guard is `tools/terms_guard.py`: it scans the visible-string sources and this test fails with file:line. What stays is named
in `ALLOWED` there (the file format, the old `--case` spelling, the `case` subcommand)."""

import os
import sys
import unittest

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, os.path.join(ROOT, "tools"))

import terms_guard as g  # noqa: E402


@unittest.skipUnless(os.path.isdir(os.path.join(ROOT, "mattermost-plugin")),
                     "the mutation runner copies only src, tests and tools; the repository itself is scanned by the full run")
class Repo(unittest.TestCase):
    def test_no_visible_string_says_plan_case_or_the_russian_words_for_them(self):
        hits = g.scan(ROOT)
        self.assertEqual(hits, [], "words a person must not read:\n" + "\n".join(
            "%s:%d: %r in %r" % (path, line, word, text) for path, line, word, text in hits))

    def test_the_scan_reads_the_files_it_is_meant_to_read(self):
        """A scan that finds nothing because it read nothing is no guard: every source named is there and holds strings."""
        for rel in g.JS_FILES + g.JSON_FILES + g.PROSE_FILES + tuple(g.HELP_DOCSTRINGS):
            self.assertTrue(os.path.isfile(os.path.join(ROOT, rel)), rel)
        self.assertTrue([f for f in os.listdir(os.path.join(ROOT, g.GO_DIR)) if f.endswith(".go")])
        from aipb import lang
        self.assertGreater(len(lang.T), 50)


class Sources(unittest.TestCase):
    def test_every_kind_of_source_is_read_and_a_go_test_file_is_not(self):
        import tempfile
        with tempfile.TemporaryDirectory() as root:
            files = {
                "src/aipb/a.py": 'x = "the plan runs"\n',
                "mattermost-plugin/server/a.go": 'package x\n\nvar s = "the plan runs"\n',
                "mattermost-plugin/server/a_test.go": 'package x\n\nvar s = "the plan runs"\n',
                "mattermost-plugin/webapp/main.js": "const s = 'the plan runs';\n",
                "mattermost-plugin/plugin.json": '{"description": "the plan runs"}',
                "README.md": "the plan runs\n",
                "skills/playbook/SKILL.md": "the plan runs\n",
                "docs/glossary.md": "the plan runs\n",
                ".claude-plugin/plugin.json": '{"description": "the plan runs"}',
            }
            for rel, text in files.items():
                os.makedirs(os.path.dirname(os.path.join(root, rel)), exist_ok=True)
                with open(os.path.join(root, rel), "w", encoding="utf-8") as f:
                    f.write(text)
            hits = sorted(h[0] for h in g.scan(root))
        self.assertEqual(hits, [".claude-plugin/plugin.json", "README.md", "docs/glossary.md", "mattermost-plugin/plugin.json", "mattermost-plugin/server/a.go",
                                "mattermost-plugin/webapp/main.js", "skills/playbook/SKILL.md", "src/aipb/a.py"])


class Guard(unittest.TestCase):
    def test_english_words_are_found_in_every_kind_of_source(self):
        self.assertEqual([h[2] for h in g.scan_python("x", "a.py", 'x = "the plan is agreed"\n')], ["plan"])
        self.assertEqual([h[2] for h in g.scan_python("x", "a.py", 'x = "a case of this"\n')], ["case"])
        self.assertEqual([h[2] for h in g.scan_go("x", "a.go", 'var e = errors.New("the plans differ")\n')], ["plans"])
        self.assertEqual([h[2] for h in g.scan_js("x", "a.js", "const t = 'the plan text';\n")], ["plan"])
        self.assertEqual([h[2] for h in g.scan_json("x", "p.json", '{"description": "a plan text"}')], ["plan"])
        self.assertEqual([h[2] for h in g.scan_prose("x", "R.md", "The plan runs.\n")], ["plan"])

    def test_russian_words_are_found_and_the_latin_word_is_not(self):
        for text in ("плейбук готов", "поправьте план", "в этом случае", "это дело"):
            self.assertTrue(g.scan_python("x", "a.py", 'x = "%s"\n' % text), text)
        self.assertEqual(g.scan_python("x", "a.py", 'x = "playbook готов, делайте"\n'), [])

    def test_a_hit_names_the_line(self):
        hit = g.scan_python("x", "a.py", 'a = 1\nb = "one\\nplan two"\n')[0]
        self.assertEqual(hit[:2], ("a.py", 2))
        hit = g.scan_go("x", "a.go", 'package x\n\nvar s = "a\\nb plan"\n')[0]
        self.assertEqual(hit[:2], ("a.go", 3))
        hit = g.scan_prose("x", "R.md", "fine\nthe plan\n")[0]
        self.assertEqual(hit[:2], ("R.md", 2))

    def test_the_file_format_the_old_flag_and_the_old_idioms_are_allowed(self):
        for text in ("the ```plan block is not closed", "the first heading must be '# Plan: <title>'", "the plan.md the tool keeps",
                     "the old spelling --case <dir>", "usage: aipb playbook case <dir> --concept <f>", "folder work-plans/x",
                     "a lower case name", "an upper case name", "ORDER BY x LIMIT CASE WHEN 1 THEN 2 END",
                     "the files `concept` and `plan`"):
            self.assertEqual(g.scan_python("x", "a.py", "x = %r\n" % text), [], text)

    def test_one_word_strings_are_keys_not_texts(self):
        self.assertEqual(g.scan_python("x", "a.py", 'k = {"plan": 1, "case": 2}\nif c == "case":\n    pass\n'), [])
        self.assertEqual(g.scan_go("x", "a.go", 'switch s {\ncase "plan":\n}\nvar t struct{ P int `json:"plan"` }\n'), [])

    def test_comments_and_docstrings_are_not_texts_for_people(self):
        self.assertEqual(g.scan_python("x", "a.py", '"""A plan for the case."""\n\ndef f():\n    """a plan"""\n    # a plan in a case\n'), [])
        self.assertEqual(g.scan_go("x", "a.go", '// say "the plan" here\n/* a "plan\nof a case" */\nvar x = 1 // a "case here"\n'), [])
        self.assertEqual(g.scan_js("x", "a.js", '// say "a plan of the case"\nconst a = 1; /* "a plan" */\n'), [])

    def test_the_help_docstring_of_the_cli_is_a_text_for_people(self):
        src = '"""aipb playbook new <name> --case <dir>   a plan of a case"""\n'
        self.assertEqual(g.scan_python("x", "src/aipb/plan.py", src)[0][2], "plan")
        self.assertEqual(g.scan_python("x", "src/aipb/other.py", src), [])

    def test_the_go_scan_does_not_trip_on_a_rune_literal_or_a_raw_string(self):
        src = "package x\n\nfunc f(r rune) string {\n\tswitch r {\n\tcase '\"':\n\t\treturn \"ok\"\n\t}\n\treturn `a raw plan\ntext`\n}\n"
        hits = g.scan_go("x", "a.go", src)
        self.assertEqual([(h[1], h[2]) for h in hits], [(8, "plan")])

    def test_a_quote_rune_does_not_open_a_string(self):
        hits = g.scan_go("x", "a.go", "package x\n\nvar r = '\"'; var s = \"a plan here\"\n")
        self.assertEqual([(h[1], h[2]) for h in hits], [(3, "plan")])

    def test_prose_outside_the_code_is_scanned_and_code_is_not(self):
        text = "The `plan` fence and:\n\n```\naipb --case x   # a plan of a case\n```\n\nA case here.\n"
        self.assertEqual([(h[1], h[2]) for h in g.scan_prose("x", "R.md", text)], [(7, "case")])
        self.assertEqual(g.scan_prose("x", "R.md", "The `a plan here` is code.\n"), [])

    def test_json_looks_only_at_the_texts_of_the_settings(self):
        text = '{"id": "plan-thing", "settings": [{"key": "plan", "help_text": "how long a plan lives"}]}'
        self.assertEqual([h[2] for h in g.scan_json("x", "p.json", text)], ["plan"])


if __name__ == "__main__":
    unittest.main()
