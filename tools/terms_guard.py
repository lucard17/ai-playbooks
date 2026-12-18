"""The guard of the terms rule: everything a person reads says only "playbook" (the agreed template) and "run" (its execution).

No English "plan" / "case" and no Russian «плейбук», «план», «случай», «дело» in the texts of the tool and the plugin that a person
reads: the phrases of `src/aipb/lang.py`, the strings of the CLI and its help, the strings of the plugin's Go code and page, the
descriptions of `plugin.json`, the prose of the README. What is not a text for a person stays: the file format (`plan.md`, the
`plan` fence, the `# Plan:` heading), the old spelling `--case` and the `case` subcommand, the `work-plans` folder, one-word
strings (a key, a field, a `switch` label) and comments. The list of what stays is `ALLOWED` — one place, named.

`--case` (the old spelling of `--run`) may stand in two places only: as the flag literal of the argument parser (`PARSER`), and in a help
line that says "old spelling"; it is looked for in every string and every line, one-word strings and code spans included.

`scan(root)` returns [(path, line, word, text)]; `tests/test_terms.py` fails with it, file:line first.
"""
import ast
import json
import os
import re

FORBIDDEN_EN = re.compile(r"\b(?:plans?|cases?)\b", re.I)
FORBIDDEN_RU = re.compile(r"плейбук|\bплан|\bслуча|\bдел[оаеуы]\b", re.I)

# The places where the old words are the thing itself, not a text for a person: the exact uses of the file format and of the words
# of the language. `--case` is NOT here: it is looked for apart (OLD_FLAG), because it may stand in the argument parser and in the help
# line that calls it the old spelling, and nowhere else.
ALLOWED = re.compile(
    r"```plan|'''plan|# Plan:|\bplan\.md\b|\bwork-plans\b|`plan` (?:fence|block|key)\b|\bplan fence\b|\bfile `plan`|\baipb playbook case\b|\bplaybook\|case\b"
    r"|\bCASE WHEN\b|\b(?:upper|lower) case\b|\bin any case\b|\bin case\b|\bnew\|case\|",
    re.I)
OLD_FLAG = "--case"

PY_FILES = "src/aipb"
PARSER = "src/aipb/plan.py"
GO_DIR = "mattermost-plugin/server"
JS_FILES = ("mattermost-plugin/webapp/main.js",)
JSON_FILES = ("mattermost-plugin/plugin.json", ".claude-plugin/plugin.json", "hooks/hooks.json")
JSON_KEYS = ("description", "help_text", "display_name", "header", "footer", "placeholder", "statusMessage")
PROSE_FILES = ("README.md", "skills/playbook/SKILL.md", "docs/glossary.md", "mattermost-plugin/manual-check.md", "CLAUDE.md")
SHELL_FILES = ("bin/aipb", "bin/aipb-hook")
PY_SCRIPTS = ("bin/reformat-prose",)
HELP_DOCSTRINGS = ("src/aipb/plan.py", "src/aipb/cli.py")  # their module docstring is the help `aipb` prints
ALL_FILES = JS_FILES + JSON_FILES + PROSE_FILES + SHELL_FILES + PY_SCRIPTS


def _read(path, source):
    if source is not None:
        return source
    with open(path, encoding="utf-8") as f:
        return f.read()


def forbidden(text):
    """The forbidden words in a text, the allowed uses taken out first; [] when the text is clean."""
    text = ALLOWED.sub(" ", text.replace(OLD_FLAG, " "))
    return [m.group(0) for m in FORBIDDEN_EN.finditer(text)] + [m.group(0) for m in FORBIDDEN_RU.finditer(text)]


def old_flag(rel, text):
    """True when `text` names `--case` where it may not: only the parser's own literal and a line that says "old spelling" may."""
    if OLD_FLAG not in text:
        return False
    return not ((rel == PARSER and text.strip() == OLD_FLAG) or "old spelling" in text)


def _hit(out, rel, line, text):
    if not text:
        return
    if old_flag(rel, text):
        out.append((rel, line, OLD_FLAG, text.strip()[:100]))
    if not re.search(r"\s", text):  # one word, no space around it: a key, a field, a label — not a sentence or a piece of one
        return
    for w in forbidden(text):
        out.append((rel, line, w, text.strip()[:100]))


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
    joined = set()
    for node in ast.walk(tree):  # "a" + "b plan": the pieces of one sentence are read together
        if isinstance(node, ast.BinOp) and isinstance(node.op, ast.Add):
            parts = []

            def flat(n):
                if isinstance(n, ast.BinOp) and isinstance(n.op, ast.Add):
                    return flat(n.left) and flat(n.right)
                if isinstance(n, ast.Constant) and isinstance(n.value, str):
                    parts.append(n)
                    return True
                return False
            if id(node) not in joined and flat(node) and len(parts) > 1:
                _hit(out, rel, parts[0].lineno, "".join(c.value for c in parts))
                joined.update(id(c) for c in parts)
    for node in ast.walk(tree):
        if isinstance(node, ast.Constant) and isinstance(node.value, str) and id(node) not in skip and id(node) not in joined:
            _hit(out, rel, node.lineno, node.value)
    return out


def _strings(text, quotes, line_comment="//"):
    """(line, string) of every string literal of Go or JS source, comments left out. `quotes` — the quote characters. Literals that
    only a `+` (and white space, line breaks included) separates are one string: a sentence cut over lines is read whole."""
    out = []  # (line, string, start, end)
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
                out.append((start, "".join(buf), i, j + 1))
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
    merged = []
    for line_, s, a, b in out:
        if merged and re.fullmatch(r"\s*\+\s*", text[merged[-1][3]:a]):
            merged[-1] = (merged[-1][0], merged[-1][1] + s, merged[-1][2], b)
        else:
            merged.append((line_, s, a, b))
    return [(line_, s) for line_, s, _, _ in merged]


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
            if old_flag(rel, v):
                out.append((rel, 0, OLD_FLAG, v[:100]))
            for w in forbidden(v):
                out.append((rel, 0, w, v[:100]))
    walk(data)
    return out


def scan_prose(path, rel, source=None):
    """The prose of a markdown file: the words outside the fenced blocks and the code spans; `--case` everywhere."""
    text = _read(path, source)
    out, fenced = [], False
    for no, line in enumerate(text.split("\n"), 1):
        if old_flag(rel, line):
            out.append((rel, no, OLD_FLAG, line.strip()[:100]))
        if line.lstrip().startswith("```"):
            fenced = not fenced
            continue
        if fenced:
            continue
        for w in forbidden(re.sub(r"`[^`]*`", " ", line)):
            out.append((rel, no, w, line.strip()[:100]))
    return out


def scan_shell(path, rel, source=None):
    """A shell script: what it says outside the comment lines."""
    text = _read(path, source)
    out = []
    for no, line in enumerate(text.split("\n"), 1):
        if line.lstrip().startswith("#"):
            continue
        _hit(out, rel, no, line)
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
    for rel in SHELL_FILES:
        out += scan_shell(os.path.join(root, rel), rel)
    for rel in PY_SCRIPTS:
        out += scan_python(os.path.join(root, rel), rel)
    return out
