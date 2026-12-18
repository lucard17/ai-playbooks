"""The guard of the terms rule: everything a person reads says only "playbook" (the agreed template) and "run" (its execution).

No English "plan" / "case" and no Russian «плейбук», «план», «случай», «дело» in the texts of the tool and the plugin that a person
reads: the phrases of `src/aipb/lang.py`, the strings of the CLI and its help, the strings of the plugin's Go code and page, the
descriptions of `plugin.json`, the prose of the README. What is not a text for a person stays: the file format (`plan.md`, the
`plan` fence, the `# Plan:` heading), the old spelling `--case` and the `case` subcommand, the `work-plans` folder, one-word
strings (a key, a field, a `switch` label) and comments. The list of what stays is `ALLOWED` — one place, named.

`scan(root)` returns [(path, line, word, text)]; `tests/test_terms.py` fails with it, file:line first.
"""
import ast
import json
import os
import re

FORBIDDEN_EN = re.compile(r"\b(?:plans?|cases?)\b", re.I)
FORBIDDEN_RU = re.compile(r"плейбук|\bплан|\bслуча|\bдел[оаеуы]\b", re.I)

# The places where the old words are the thing itself, not a text for a person.
ALLOWED = re.compile(
    r"```plan|'''plan|# Plan:|\bplan\.md\b|\bplan\.people\b|\bwork-plans\b|--case\b|\bplaybook case\b|\bplan fence\b|\bPlan:"
    r"|`plan`|\bCASE WHEN\b|\b(?:upper|lower) case\b|\bin any case\b|\bin case\b|\bnew\|case\|",
    re.I)

PY_FILES = "src/aipb"
GO_DIR = "mattermost-plugin/server"
JS_FILES = ("mattermost-plugin/webapp/main.js",)
JSON_FILES = ("mattermost-plugin/plugin.json", ".claude-plugin/plugin.json")
JSON_KEYS = ("description", "help_text", "display_name", "header", "footer", "placeholder")
PROSE_FILES = ("README.md", "skills/playbook/SKILL.md", "docs/glossary.md")
HELP_DOCSTRINGS = ("src/aipb/plan.py", "src/aipb/cli.py")  # their module docstring is the help `aipb` prints


def _read(path, source):
    if source is not None:
        return source
    with open(path, encoding="utf-8") as f:
        return f.read()


def forbidden(text):
    """The forbidden words in a text, the allowed uses taken out first; [] when the text is clean."""
    text = ALLOWED.sub(" ", text)
    return [m.group(0) for m in FORBIDDEN_EN.finditer(text)] + [m.group(0) for m in FORBIDDEN_RU.finditer(text)]


def _hit(out, path, line, text):
    if not text or not re.search(r"\s", text.strip()):  # one word: a key, a field, a label — not a sentence
        return
    for w in forbidden(text):
        out.append((path, line, w, text.strip()[:100]))


def scan_python(path, rel, source=None):
    src = _read(path, source)
    tree = ast.parse(src)
    skip = set()
    for node in ast.walk(tree):
        if isinstance(node, (ast.Module, ast.FunctionDef, ast.AsyncFunctionDef, ast.ClassDef)):
            body = node.body
            if body and isinstance(body[0], ast.Expr) and isinstance(getattr(body[0], "value", None), ast.Constant) \
                    and isinstance(body[0].value.value, str):
                if not (isinstance(node, ast.Module) and rel in HELP_DOCSTRINGS):
                    skip.add(id(body[0].value))
    out = []
    for node in ast.walk(tree):
        if isinstance(node, ast.Constant) and isinstance(node.value, str) and id(node) not in skip:
            _hit(out, rel, node.lineno, node.value)
    return out


def _strings(text, quotes, line_comment="//"):
    """(line, string) of every string literal of Go or JS source, comments left out. `quotes` — the quote characters."""
    out = []
    i, n, line = 0, len(text), 1
    while i < n:
        c = text[i]
        if c == "\n":
            line += 1
            i += 1
        elif text.startswith(line_comment, i):
            while i < n and text[i] != "\n":
                i += 1
        elif text.startswith("/*", i):
            j = text.find("*/", i + 2)
            j = n if j < 0 else j + 2
            line += text.count("\n", i, j)
            i = j
        elif c in quotes:
            start, j, buf = line, i + 1, []
            while j < n and text[j] != c:
                if text[j] == "\\" and c != "`":
                    buf.append(text[j:j + 2])
                    j += 2
                    continue
                if text[j] == "\n":
                    if c != "`":  # an unclosed quote: not a string (a rune literal, a regular expression)
                        break
                    line += 1
                buf.append(text[j])
                j += 1
            if j < n and text[j] == c:
                out.append((start, "".join(buf)))
                i = j + 1
            else:
                i += 1
        elif c == "'" and "'" not in quotes:  # a Go rune literal: '"' must not open a string
            j = i + 1
            while j < n and text[j] != "'":
                j += 2 if text[j] == "\\" else 1
            i = j + 1
        else:
            i += 1
    return out


def scan_go(path, rel, source=None):
    text = _read(path, source)
    out = []
    for line, s in _strings(text, '"`'):
        _hit(out, rel, line, s)
    return out


def scan_js(path, rel, source=None):
    text = _read(path, source)
    out = []
    for line, s in _strings(text, "\"'`"):
        _hit(out, rel, line, s)
    return out


def scan_json(path, rel, source=None):
    data = json.loads(_read(path, source))
    out = []

    def walk(v, key=""):
        if isinstance(v, dict):
            for k, x in v.items():
                walk(x, k)
        elif isinstance(v, list):
            for x in v:
                walk(x, key)
        elif isinstance(v, str) and key in JSON_KEYS:
            for w in forbidden(v):
                out.append((rel, 0, w, v[:100]))
    walk(data)
    return out


def scan_prose(path, rel, source=None):
    """The prose of a markdown file: outside the fenced blocks and the code spans."""
    text = _read(path, source)
    out, fenced = [], False
    for no, line in enumerate(text.split("\n"), 1):
        if line.lstrip().startswith("```"):
            fenced = not fenced
            continue
        if fenced:
            continue
        for w in forbidden(re.sub(r"`[^`]*`", " ", line)):
            out.append((rel, no, w, line.strip()[:100]))
    return out


def scan(root):
    out = []
    base = os.path.join(root, PY_FILES)
    for name in sorted(os.listdir(base)):
        if name.endswith(".py"):
            out += scan_python(os.path.join(base, name), "%s/%s" % (PY_FILES, name))
    gdir = os.path.join(root, GO_DIR)
    for name in sorted(os.listdir(gdir)):
        if name.endswith(".go") and not name.endswith("_test.go"):
            out += scan_go(os.path.join(gdir, name), "%s/%s" % (GO_DIR, name))
    for rel in JS_FILES:
        out += scan_js(os.path.join(root, rel), rel)
    for rel in JSON_FILES:
        out += scan_json(os.path.join(root, rel), rel)
    for rel in PROSE_FILES:
        out += scan_prose(os.path.join(root, rel), rel)
    return out
