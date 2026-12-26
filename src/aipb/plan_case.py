"""A run folder written from a concept and values (playbook spec: "A case folder is written from a concept and values").

  aipb playbook case <dir> --concept <file> [--values-json <file>|-] [--force] [NAME=value …]

The values come from a JSON object of strings (a script that gathers them from the world prints it), then `NAME=value`
arguments override. The folder gets `values.env` — a `# concept: <path>` line and every value in double quotes, which
`plan_source.parse_values` reads back byte for byte — and a short `README.md` when there is none. What the format cannot
carry (a line break) is refused, not mangled. Nothing is written to the playbook state and no chat is needed: it neither
agrees nor starts anything (`aipb playbook new --run <dir>` does the next step).
"""

from __future__ import annotations

import datetime
import json
import os
import re
import sys
import unicodedata
from typing import Dict, List, Optional, Tuple

from . import plan_source, plan_values

USAGE = ("usage: aipb playbook case <dir> --concept <file> [--values-json <file>|-] [--force] [NAME=value …]")
ARG = re.compile(r"^([^=]*)=(.*)$", re.S)


def _fail(msg: str, code: int = 1) -> int:
    print("aipb playbook: " + msg, file=sys.stderr)
    return code


def _pairs(pairs: List[Tuple[str, object]]) -> dict:
    out: dict = {}
    for k, v in pairs:
        if k in out:
            raise ValueError("%s given twice" % k)
        out[k] = v
    return out


def read_json(spec: str) -> Tuple[Optional[dict], str]:
    """(object, error) of `--values-json`: a file, or `-` for the standard input."""
    try:
        if spec == "-":
            raw = sys.stdin.read()
        else:
            with open(spec, encoding="utf-8") as f:
                raw = f.read()
    except (OSError, ValueError) as e:
        return None, "cannot read %s: %s" % (spec, getattr(e, "strerror", None) or e)
    try:
        data = json.loads(raw, object_pairs_hook=_pairs)
    except ValueError as e:
        return None, "--values-json %s: %s" % (spec, e if "given twice" in str(e) else "not JSON")
    if not isinstance(data, dict):
        return None, "--values-json %s: not a JSON object of NAME: \"value\"" % spec
    return data, ""


def value_problems(values: dict) -> List[str]:
    out = []
    for n, v in values.items():
        if not isinstance(n, str) or not plan_source.NAME.match(n):
            out.append("%r is not a value name — capital letters, digits and _, starting with a letter" % n)
        elif not isinstance(v, str):
            out.append("value %s is not a string (%s)" % (n, type(v).__name__))
        elif plan_source.LINE_END.search(v):
            out.append("value %s has a line break — values.env keeps one value to a line" % n)
        elif any(c != "\t" and unicodedata.category(c) in ("Cc", "Zl", "Zp") for c in v):
            bad = next(c for c in v if c != "\t" and unicodedata.category(c) in ("Cc", "Zl", "Zp"))
            out.append("value %s has a control character or line separator (U+%04X) — refused" % (n, ord(bad)))
        else:
            try:
                v.encode("utf-8")
            except UnicodeEncodeError:
                out.append("value %s is not text that can be written as UTF-8" % n)
    out += ["%s is built in (the name of the run) — do not set it" % n for n in plan_source.BUILTIN if n in values]
    return out


def values_text(concept_line: str, values: Dict[str, str]) -> str:
    return "# concept: %s\n" % concept_line + "".join('%s="%s"\n' % (n, v) for n, v in values.items())


def concept_line(values_path: str, concept: str) -> str:
    """The path as the reader resolves it back to the concept: from the root of the git repository when the concept is in
    one, else relative to the case folder, else absolute — the first the reader resolves to the same file."""
    rel = plan_source.repo_path(concept)
    for cand in (rel, os.path.relpath(concept, os.path.dirname(os.path.abspath(values_path))), concept):
        if os.path.realpath(plan_source.resolve(values_path, cand)) == os.path.realpath(concept):
            return cand
    return concept


def concept_problems(concept: str, values: Dict[str, str]) -> List[str]:
    """What keeps the values from the concept (its includes spliced in): a missing include, a placeholder without a value,
    a value nobody uses, a value outside the concept's bounds."""
    with open(concept, encoding="utf-8", newline="") as f:
        raw = f.read()
    out = ["include %s is missing" % rel for rel in plan_source.INCLUDE_LINE.findall(raw)
           if not os.path.isfile(plan_source.resolve(concept, rel))]
    text, problems = plan_source.splice(raw, concept)
    problems += plan_source.expand(text, dict(values, PLAN=""), builtin={"PLAN"})[1]
    return out + problems + plan_values.value_problems(text, values)


def readme_text(concept_line: str, name: str) -> str:
    return ("# %s\n\nA run folder of the concept `%s`; `values.env` was written by `aipb playbook case` on %s.\n"
            % (name, concept_line, datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%d %H:%M UTC")))


def main(args: List[str], concept: str, values_json: str, force: bool, local: str = "") -> int:
    pos = [a for a in args if not ARG.match(a)]
    named = [a for a in args if ARG.match(a)]
    if len(pos) != 1 or not concept:
        return _fail(USAGE, 2)
    case = os.path.abspath(pos[0])
    values: Dict[str, object] = {}
    if values_json:
        data, err = read_json(values_json)
        if data is None:
            return _fail(err, 2 if "given twice" not in err else 1)
        values.update(data)
    seen = set()
    for a in named:
        k, v = ARG.match(a).groups()
        if not plan_source.NAME.match(k):
            return _fail("%r is not NAME=value — NAME is capital letters, digits and _, starting with a letter" % a, 2)
        if k in seen:
            return _fail("%s given twice" % k)
        seen.add(k)
        values[k] = v
    problems = value_problems(values)
    concept = os.path.abspath(concept)
    if not os.path.isfile(concept):
        return _fail("no concept %s" % concept)
    if re.search(r"\s", concept) and not problems:
        return _fail("the concept path has white space — a `# concept:` line cannot name it; move the concept")
    if not problems:
        problems = concept_problems(concept, values)  # type: ignore[arg-type]
    if os.path.exists(case) and not os.path.isdir(case):
        problems.append("%s is not a folder" % case)
    target = os.path.join(case, "values.env")
    if os.path.exists(target) and not force:
        problems.append("%s already exists — --force replaces it" % target)
    if problems:
        for p in problems:
            _fail(p)
        return 1
    os.makedirs(case, exist_ok=True)
    line = concept_line(target, concept)
    text = values_text(line, values)  # type: ignore[arg-type]
    if re.search(r"\s", line) or plan_source.parse_values(text) != (values, []):  # the reader must read what was meant
        return _fail("values.env would not read back as given — nothing written")
    with open(target + ".tmp", "w", encoding="utf-8", newline="") as f:
        f.write(text)
    os.replace(target + ".tmp", target)
    readme = os.path.join(case, "README.md")
    if not os.path.exists(readme):
        with open(readme, "w", encoding="utf-8") as f:
            f.write(readme_text(line, plan_source.case_name(case)) + (("\nA local run, not the plugin's: %s\n" % local) if local else ""))
    print("aipb playbook: run folder written: %s (values.env, README.md) — then: aipb playbook new --run %s" % (case, case))
    return 0
