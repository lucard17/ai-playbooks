"""A plan built from a concept and the values of one case (plan spec: "A concept and the values of a case").

  {data}/plans/<name>/source.json   {"concept": <path>, "values": <path>} or {"case": <path>} — references, not copies;
                                    a path under `playbook.root` is stored relative to it, any other absolute

The plan text is the concept with `${NAME}` replaced by the values; `$${…}` is a literal `${…}`. The agreement is the
digest of the pair (v2): sha256 of "digest v2\\nconcept\\t<path>\\t<sha256>\\nvalues\\t<path>\\t<sha256>\\n" — the path is from the
root of the file's git repository, so the same files digest the same on every machine; an edit or a move of either file
withdraws it, and an edit of a concept withdraws it from every case built on it.
"""

from __future__ import annotations

import hashlib
import json
import os
import posixpath
import re
import stat
import unicodedata
from typing import Dict, List, Optional, Tuple

from . import plan_format

NAME = re.compile(r"^[A-Z][A-Z0-9_]*$")
PLACEHOLDER = re.compile(r"(?<!\$)\$\{([A-Z][A-Z0-9_]*)\}")
LITERAL = "\x00LIT\x00"


def path(plans_dir: str) -> str:
    return os.path.join(plans_dir, "source.json")


class RootUnset(ValueError):
    """A registration names a file relative to the playbook root, and no root is set."""


def root_setting(cfg: Optional[dict] = None) -> str:
    """`playbook.root` — the folder of the plans and cases, expanded ("" — not set, or not usable). A registration whose files
    lie under it stores them relative to it and finds them through this setting at every read. Registrations are per user, not per
    project, and the timer pass has no project: so the setting is read from the USER's config only (never a project file; `cfg` is
    not consulted), and it must name one place — `~` and `{data}` expand, `{project}` and a relative path do not count."""
    from . import config
    raw = config.user_playbook().get("root")
    if not isinstance(raw, str) or not raw.strip() or "{project}" in raw:
        return ""
    path = os.path.expanduser(raw.strip())
    if "{data}" in path:
        from . import state
        path = path.replace("{data}", state.data_dir())
    return os.path.normpath(path) if os.path.isabs(path) else ""


def _under(p: str, root: str) -> Optional[str]:
    """`p` relative to `root` when it lies inside it (a plain path, no `..`), else None."""
    if not root:
        return None
    rel = os.path.relpath(os.path.abspath(p), root)
    return None if rel == os.curdir or rel == os.pardir or rel.startswith(os.pardir + os.sep) or os.path.isabs(rel) else rel


def _ref(p: str, root: str) -> str:
    """How a registration stores a path: relative to the root when it lies under it, else absolute."""
    rel = _under(p, root)
    return rel if rel is not None else os.path.abspath(p)


def _resolve_ref(ref: str, root: str) -> str:
    if os.path.isabs(ref):
        return ref
    if not root:
        from . import config
        raise RootUnset("the registration names %s relative to the playbook root, and the setting playbook.root is not set — "
                        "set it, in the user's config file only (%s), to the absolute folder of the playbooks and runs (`~` and "
                        "`{data}` expand; `{project}` and a relative path are not accepted)" % (ref, os.path.join(config.config_home(), "config.json")))
    return os.path.normpath(os.path.join(root, ref))


def raw_source(plans_dir: str) -> Optional[dict]:
    """source.json as stored (references as written); None — no such file, or not a registration."""
    try:
        with open(path(plans_dir), encoding="utf-8") as f:
            data = json.load(f)
    except (OSError, ValueError):
        return None
    return data if isinstance(data, dict) and (data.get("case") or (data.get("concept") and "values" in data)) else None


def resolved(data: dict, cfg: Optional[dict] = None) -> dict:
    """`data` of source.json with every reference made absolute through `playbook.root`; raises RootUnset."""
    refs = [k for k in ("case", "concept", "values") if isinstance(data.get(k), str) and data[k] and not os.path.isabs(data[k])]
    root = root_setting(cfg) if refs else ""
    return dict(data, **{k: _resolve_ref(data[k], root) for k in refs})


def source_problem(plans_dir: str) -> str:
    """Why a registration cannot be read ("" — it can, or there is none): today only a relative reference with no root set."""
    data = raw_source(plans_dir)
    if data is None:
        return ""
    try:
        resolved(data)
    except RootUnset as e:
        return str(e)
    return ""


def read_source(plans_dir: str) -> Optional[dict]:
    data = raw_source(plans_dir)
    if data is None:
        return None
    try:
        data = resolved(data)
        if data.get("case"):  # a case folder: re-read, the concept line may change
            return case_source(data["case"], bool(data.get("autorun")))[0]
        return with_includes(data)
    except (OSError, ValueError):
        return None


def is_autorun(plans_dir: str) -> bool:
    """Was the playbook created by autorun (a case folder agreed by its concept's standing agreement)?"""
    data = raw_source(plans_dir)
    return bool(data and data.get("autorun"))


def write_source(plans_dir: str, concept, values: str, cfg: Optional[dict] = None) -> str:
    """Write the registration: a path under `playbook.root` is stored relative to it, any other absolute."""
    os.makedirs(plans_dir, mode=0o700, exist_ok=True)
    p = path(plans_dir)
    root = root_setting(cfg)
    if isinstance(concept, dict):
        data = dict(concept)
        if data.get("case"):
            data["case"] = _ref(data["case"], root)
    else:
        data = {"concept": _ref(concept, root), "values": _ref(values, root) if values else ""}  # no values: a template
    with open(p + ".tmp", "w", encoding="utf-8") as f:
        json.dump(data, f, indent=1)
        f.write("\n")
    os.replace(p + ".tmp", p)
    return p


WHITE = " \t\n\r\f\v"  # white space is ASCII only: the plugin's Go code reads the same files and must agree on every byte
LINE_END = re.compile(r"\r\n|\r|\n")


def parse_values(text: str) -> Tuple[Dict[str, str], List[str]]:
    out, errors = {}, []
    for no, line in enumerate(LINE_END.split(text), 1):
        s = line.strip(WHITE)
        if not s or s.startswith("#"):
            continue
        k, eq, v = s.partition("=")
        k, v = k.strip(WHITE), v.strip(WHITE)
        if not eq or not NAME.match(k):
            errors.append("values line %d: not NAME=value: %s" % (no, s))
            continue
        if len(v) >= 2 and v[0] == v[-1] and v[0] in "'\"":
            v = v[1:-1]
        bad = next((c for c in v if c != "\t" and unicodedata.category(c) in ("Cc", "Zl", "Zp")), "")
        if bad:
            errors.append("values line %d: %s holds a control character or line separator (U+%04X) — refused"
                          % (no, k, ord(bad)))
        if k in out:
            errors.append("values line %d: %s given twice" % (no, k))
        out[k] = v
    return out, errors


def _note_line_indexes(text: str) -> set:
    """The 0-based line indexes of the `note` blocks of a block playbook text (a free text: no value is substituted there)."""
    from . import plan_blocks, plan_when
    spans = plan_blocks.say_note_spans(_blank_includes(text))
    out = set()
    for sp in spans or []:
        if sp["kind"] == "note":
            out.update(range(sp["start"] - 1, sp["end"]))
    return out


def expand(concept: str, values: Dict[str, str], builtin=frozenset()) -> Tuple[str, List[str]]:
    """(text, problems): one pass; unknown ${NAME} stays (and is a problem); a value the concept does not use is a
    problem; `$${…}` becomes a literal `${…}`. A `when:` condition mentions its value by name, not as a placeholder, and is
    evaluated here from the values: a false step is removed from the text and a kept step carries no `when:` line. Any
    `when:` field found after substitution that was not read before (a placeholder in the step header, a value in a `when:`
    line) is refused, never evaluated. A `note` block is free text: no value is substituted in it."""
    from . import plan_blocks, plan_when
    had_block = plan_blocks.has_block(concept)
    before_when = {c["index"]: c["text"] for c in plan_when.conditions(concept)} if had_block else {}
    when_lines = set(before_when)
    notes = _note_line_indexes(concept) if had_block else set()
    parts = plan_when.split_lines(concept)
    placeholders = set()
    for idx, (body, _) in enumerate(parts):
        if idx not in when_lines and idx not in notes:
            placeholders.update(PLACEHOLDER.findall(body))
    when_names = plan_when.used_names(concept) if when_lines else set()
    problems = ["unexpanded ${%s} — no such value" % n for n in sorted(placeholders - set(values))]
    used = placeholders | when_names
    problems += ["value %s is not used by the concept" % n for n in sorted(set(values) - used - set(builtin))]
    marked = "".join((body if idx in notes else body.replace("$${", LITERAL)) + end for idx, (body, end) in enumerate(parts))
    if when_lines or notes:
        out = []
        for idx, (body, end) in enumerate(plan_when.split_lines(marked)):
            if idx not in when_lines and idx not in notes:
                body = PLACEHOLDER.sub(lambda m: values.get(m.group(1), m.group(0)), body)
            out.append(body + end)
        text = "".join(out)
    else:
        text = PLACEHOLDER.sub(lambda m: values.get(m.group(1), m.group(0)), marked)
    text = text.replace(LITERAL, "${")
    if had_block:
        unexpected = [c for c in plan_when.conditions(text)
                      if c["index"] not in before_when or before_when[c["index"]] != c["text"]]
        if unexpected:
            for c in unexpected:
                problems.append("line %d: step %s: when: %s — a when: condition found after the values were substituted was "
                                "not read before (a placeholder in the step header? or a value in when:) — refused"
                                % (c["line"], c["step"], c["text"]))
            return text, problems
    if when_lines:
        text, wproblems = plan_when.filter_text(text, values, builtin)
    else:
        wproblems = []
    return text, problems + wproblems


CONCEPT_LINE = re.compile(r"^#\s*concept:\s*(\S+)\s*$", re.M)


def resolve(holder: str, rel: str) -> str:
    """A path written in a directive of the file `holder`, relative to it: from the root of holder's git repository;
    without git (a bare CI image) from the working directory when the path is there, else from holder's directory."""
    if os.path.isabs(rel):
        return rel
    import subprocess
    here = os.path.dirname(os.path.abspath(holder))
    try:
        top = subprocess.run(["git", "-C", here, "rev-parse", "--show-toplevel"], capture_output=True, text=True,
                             timeout=5).stdout.strip()
    except (OSError, subprocess.SubprocessError):
        top = ""
    if top:
        return os.path.normpath(os.path.join(top, rel))
    for base in (os.getcwd(), here):
        if os.path.exists(os.path.join(base, rel)):
            return os.path.normpath(os.path.join(base, rel))
    return os.path.normpath(os.path.join(here, rel))


def concept_of(values_path: str) -> Optional[str]:
    """The concept a values file names in a `# concept: <path>` comment. None — no such line."""
    try:
        with open(values_path, encoding="utf-8") as f:
            m = CONCEPT_LINE.search(f.read())
    except OSError:
        return None
    return resolve(values_path, m.group(1)) if m else None


KEYS = ("concept", "values", "readme")  # the order of the digest; `readme` — only in a case folder
CASE_PREFIX = re.compile(r"^\d{8}-\d{4}_")
INCLUDE_LINE = re.compile(r"^#\s*include:\s*(\S+)\s*$", re.M | re.ASCII)
INCLUDE = "include:"  # a digest key of an included file: "include:<path from the repo root>"


FILE = "file:"  # a digest key of a file of the case folder: "file:<POSIX path in the folder>"
CONCEPT_FILE = "concept-file:"  # ... of the folder of a concept named playbook.md (or plan.md): "concept-file:<POSIX path in that folder>"
BYTE_KEYS = (FILE, CONCEPT_FILE)  # hashed as bytes, with the executable bit; the folder's own path stays out of the digest
CONCEPT_NAME = "playbook.md"  # only a concept with this name (or the old one) owns its folder
OLD_CONCEPT_NAME = "plan.md"  # the name before 0.2: still accepted, the same rule
CONCEPT_NAMES = (CONCEPT_NAME, OLD_CONCEPT_NAME)
CONCEPT_SKIP_DIRS = ("runs",)  # the cases: each is agreed by its own digest
IGNORED_DIRS = ("__pycache__", ".git")
IGNORED_SUFFIXES = (".pyc", ".pyo", ".log", ".swp", "~")
IGNORED_NAMES = (".DS_Store",)
BASE_FILES = ("values.env", "README.md", "result.md")  # their own keys, or written after the work (top level only)
MAX_FILES, MAX_BYTES = 200, 5 * 1024 * 1024
CHUNK = 1024 * 1024  # files are hashed in chunks


def keys(src: dict) -> Tuple[str, ...]:
    """What the agreement is of, in digest order: concept, values, the case README, then the included files in the
    order their directives appear, then the other files of the case folder, then the files of the concept's folder
    (each group sorted bytewise by path)."""
    def group(prefix):
        return tuple(sorted((k for k in src if k.startswith(prefix) and src[k]), key=lambda k: k.encode("utf-8")))
    return (tuple(k for k in KEYS if src.get(k)) + tuple(k for k in src if k.startswith(INCLUDE) and src[k])
            + group(FILE) + group(CONCEPT_FILE))


def _ignored(rel: str, base_files=BASE_FILES) -> bool:
    parts = rel.split("/")
    return (any(d in IGNORED_DIRS for d in parts[:-1]) or parts[-1] in IGNORED_NAMES
            or parts[-1].endswith(IGNORED_SUFFIXES) or (len(parts) == 1 and parts[0] in base_files))


def folder_files(case_dir: str, base_files=BASE_FILES, skip_dirs=(), concept: str = "", exclude=frozenset(),
                 errors: Optional[list] = None) -> List[str]:
    """Paths (POSIX, relative to the folder) of every regular file or symlink under the folder that is not on the fixed
    ignore list — the part of the agreement that is not named anywhere. `base_files` are the top-level files that
    have their own keys; `skip_dirs` are top-level subfolders left out (directories only). `concept` — the path of the
    concept whose folder this is. A case folder is NOT recognised by its content (a forged `values.env` would
    hide scripts): cases live in `skip_dirs` (`runs/`). At the top level `.work/`, `.hg/` and a plain file `.git`
    stay out (a `.git` directory is skipped at any depth). `exclude` — real paths already in the agreement. A symlinked directory is always an
    entry (refused by `check`), before any skip. A FIFO, socket or device is skipped (it would hang the hash).
    A directory that cannot be read is appended to `errors`. The walk stops after MAX_FILES + 1 entries."""
    out = []
    for top, dirs, names in os.walk(case_dir, onerror=(errors.append if errors is not None else None)):
        dirs.sort()
        names.sort()
        names = names + [d for d in dirs if os.path.islink(os.path.join(top, d))]  # a symlinked directory: refused,
        dirs[:] = [d for d in dirs if not os.path.islink(os.path.join(top, d))]  # before any skip or ignore
        dirs[:] = [d for d in dirs if d not in IGNORED_DIRS]
        if top == case_dir:
            dirs[:] = [d for d in dirs if d not in skip_dirs]
            if concept:
                dirs[:] = [d for d in dirs if d not in (".work", ".hg")]
        real_top = os.path.realpath(top)
        for n in names:
            full = os.path.join(top, n)
            try:
                mode = os.lstat(full).st_mode
            except OSError:
                mode = stat.S_IFREG  # `check` will say unreadable
            if not (stat.S_ISREG(mode) or stat.S_ISLNK(mode)):
                continue
            rel = os.path.relpath(full, case_dir).replace(os.sep, "/")
            if _ignored(rel, base_files) or (concept and rel == ".git" and stat.S_ISREG(mode)) \
                    or os.path.join(real_top, n) in exclude:
                continue
            out.append(rel)
            if len(out) > MAX_FILES:
                return sorted(out, key=lambda r: r.encode("utf-8"))
    return sorted(out, key=lambda r: r.encode("utf-8"))


def with_folder(src: dict) -> dict:
    """`src` of a case plus a key per file of the folder: "file:<path>" = the absolute path. A file that is also an
    include is listed once, as the include."""
    case = src.get("case")
    if not case:
        return src
    taken = {v for k, v in src.items() if k.startswith(INCLUDE)}
    for rel in folder_files(case):
        p = os.path.join(case, rel)
        if p not in taken:
            src[FILE + rel] = p
    return src


def _taken(src: dict) -> set:
    """Real paths already in the agreement (concept, values, readme, include:, file:) — never listed a second time."""
    return {os.path.realpath(v) for k, v in src.items()
            if v and (k in KEYS or k.startswith((INCLUDE, FILE)))}


def is_concept_name(path: str) -> bool:
    """True for a concept file that owns its folder: `playbook.md`, or `plan.md` as the old name."""
    return os.path.basename(path or "") in CONCEPT_NAMES


_TITLE_LINE = re.compile(r"^#\s+(Playbook|Plan):\s*(.+?)\s*$", re.ASCII)


OLD_TITLE = ("WARNING: the title line is the old `# Plan:` — rename it to `# Playbook:` (a new version: the agreed digest changes)")


def title_warnings(text: str) -> List[str]:
    """The old title line `# Plan: <title>` is still read (D45) and `check` says so; the title that stands is the first one."""
    for l in (text or "").splitlines():
        m = _TITLE_LINE.match(l)
        if m:
            return [OLD_TITLE] if m.group(1) == "Plan" else []
    return []


def is_playbook_text(text: str) -> bool:
    """Is this text a playbook concept: it has a `# Playbook: <title>` line (or the old `# Plan:`) or a block. An ordinary document named `playbook.md`
    has neither and is not one (the plugin's `isPlaybookText` says the same; tests/vectors/concept-names.json)."""
    from . import plan_blocks
    return any(_TITLE_LINE.match(l) for l in (text or "").splitlines()) or plan_blocks.has_block(text or "")


def pick_concept(entries: Dict[str, Optional[str]]) -> Tuple[str, bool]:
    """(the concept file name, a clash) of a folder. `entries` maps a concept name that the folder holds (exactly as written) to its text,
    None for a symlink or a file that cannot be read — such an entry counts as a playbook. Both names being playbooks is a clash
    (no concept); else a `playbook.md` that is a playbook wins; else `plan.md` (the old name takes any file, as before); else none."""
    def counts(n: str) -> bool:
        return n in entries and (entries[n] is None or is_playbook_text(entries[n]))
    if counts(CONCEPT_NAME) and counts(OLD_CONCEPT_NAME):
        return "", True
    if counts(CONCEPT_NAME):
        return CONCEPT_NAME, False
    return (OLD_CONCEPT_NAME if OLD_CONCEPT_NAME in entries else ""), False


def folder_entries(folder: str) -> Dict[str, Optional[str]]:
    """The concept names a folder holds, compared exactly as written (a case-insensitive file system does not make `Playbook.md` one):
    name -> its text, None for a symlink or a file that cannot be read. A directory of that name is no entry."""
    try:
        present = set(os.listdir(folder))
    except OSError:
        return {}
    out: Dict[str, Optional[str]] = {}
    for n in CONCEPT_NAMES:
        p = os.path.join(folder, n)
        if n not in present or not (os.path.islink(p) or os.path.isfile(p)):
            continue
        text = None
        if not os.path.islink(p):
            try:
                with open(p, encoding="utf-8", newline="") as f:
                    text = f.read()
            except (OSError, UnicodeDecodeError):
                text = None
        out[n] = text
    return out


def concept_in(folder: str) -> str:
    """The concept file of a folder (see `pick_concept`), "" when it has none or when both names are a clash."""
    name, _ = pick_concept(folder_entries(folder))
    return os.path.join(folder, name) if name else ""


def name_clash(folder: str) -> str:
    """A refusal when both `playbook.md` and `plan.md` of the folder are playbooks (which one is it?); "" otherwise — an ordinary
    document that happens to be called `playbook.md` is no clash."""
    if pick_concept(folder_entries(folder))[1]:
        return ("%s holds both %s and %s — keep one: %s is the name, %s the old one"
                % (folder, CONCEPT_NAME, OLD_CONCEPT_NAME, CONCEPT_NAME, OLD_CONCEPT_NAME))
    return ""


def _concept_dir(src: dict) -> Optional[str]:
    concept = (src or {}).get("concept") or ""
    return os.path.dirname(concept) if is_concept_name(concept) else None


def _concept_entries(src: dict, errors: Optional[list] = None) -> List[str]:
    return folder_files(_concept_dir(src), (os.path.basename(src["concept"]), "result.md"), CONCEPT_SKIP_DIRS,
                        concept=src["concept"],
                        exclude=_taken(src), errors=errors)


def with_concept_folder(src: dict) -> dict:
    """`src` plus a key per file beside a concept named playbook.md (or plan.md): "concept-file:<path>" = the absolute path.
    Only a concept in its own folder (<dir>/playbook.md) owns <dir>; `runs/` (the runs), the top-level `.work/` and a file that is already in the agreement are
    left out. A case-like folder elsewhere is an ordinary folder."""
    here = _concept_dir(src)
    if here:
        for rel in _concept_entries(src):
            src[CONCEPT_FILE + rel] = os.path.join(here, rel)
    return src


def warnings(src: Optional[dict]) -> List[str]:
    """What `check` says without refusing: a concept that is not `playbook.md` owns no folder; a concept with the old title line."""
    concept = (src or {}).get("concept") or ""
    out: List[str] = []
    if concept and not is_concept_name(concept):
        out.append("WARNING: the concept has no folder of its own — the files next to it are not part of the agreement "
                   "(name it playbook.md in its own folder to agree them)")
    if concept:
        try:
            with open(concept, encoding="utf-8") as f:
                out += title_warnings(f.read())
        except (OSError, UnicodeDecodeError):
            pass
    return out


def folder_problems(src: dict, prefix: str = FILE) -> List[str]:
    """What keeps a folder from being agreed: a symlink, an unreadable file, more than 200 files or 5 MB — of the case
    folder (`file:`) or of the concept's folder (`concept-file:`)."""
    what = "the run folder" if prefix == FILE else "the concept folder"
    out, total, n = [], 0, 0
    if prefix == CONCEPT_FILE and _concept_dir(src) and name_clash(_concept_dir(src)):
        out.append(name_clash(_concept_dir(src)))
    for k in keys(src):
        if not k.startswith(prefix):
            continue
        n += 1
        p = src[k]
        if os.path.islink(p):
            out.append("%s %s is a symlink — it can point outside the folder or change on its own; copy the file" % (k, p))
            continue
        try:
            total += os.stat(p).st_size
            with open(p, "rb"):
                pass
        except OSError as e:
            out.append("%s %s is unreadable: %s" % (k, p, e.strerror or e))
    errors = []
    if prefix == FILE and src.get("case"):
        folder_files(src["case"], errors=errors)
    elif prefix == CONCEPT_FILE and _concept_dir(src):
        _concept_entries(src, errors)
    for e in errors:
        out.append("%s: directory %s is unreadable: %s" % (what, e.filename, e.strerror or e))
    if n > MAX_FILES:
        out.append("%s has more than %d files — it is not a data store; outputs go to result.md or "
                   "elsewhere" % (what, MAX_FILES))
    if total > MAX_BYTES:
        out.append("%s's files are more than %d MB in total" % (what, MAX_BYTES // (1024 * 1024)))
    return out


def with_includes(src: Optional[dict], concept_folder: bool = True) -> Optional[dict]:
    """`src` plus a key per `# include:` line of the concept: "include:<path from the repo root>" = the absolute path.
    Re-read on every read, so a directive added later joins the agreement (and withdraws it). A file that is missing is
    still listed — `check` names it, `show` prints MISSING."""
    concept = (src or {}).get("concept") or ""
    if not concept:
        return src
    try:
        with open(concept, encoding="utf-8") as f:
            text = f.read()
    except OSError:
        return src
    for rel in INCLUDE_LINE.findall(text):
        p = resolve(concept, rel)
        src.setdefault(INCLUDE + repo_path(p), p)
    return with_concept_folder(src) if concept_folder else src


def _splice(text: str, fragment) -> Tuple[str, List[str]]:
    """(text with every `# include:` line replaced by that file's text, problems); `fragment(rel)` is the text an include
    line names (None — missing)."""
    problems = []
    for rel in INCLUDE_LINE.findall(text):
        body = fragment(rel)
        if body is not None and INCLUDE_LINE.search(body):
            problems.append("include %s itself has an `# include:` — depth is 1, put the rest in the concept" % rel)

    def one(m: re.Match) -> str:
        body = fragment(m.group(1))
        if body is None:
            return m.group(0)
        return INCLUDE_LINE.sub("", body).rstrip("\n") + "\n"

    return INCLUDE_LINE.sub(one, text), problems


def splice(text: str, concept: str, read=None) -> Tuple[str, List[str]]:
    """`_splice` over the files: spliced before the values are substituted, so a fragment is parameterized by the case; a
    fragment that itself includes is refused (depth 1 — cycles are impossible by construction). A missing fragment needs no
    error here: it is one of `keys(src)`, so `build`'s read loop reports it as missing and `check` refuses. `read(path)` — the
    text of a fragment from bytes already read (the autorun path checks and records the same bytes), None — missing;
    default: the file."""
    def fragment(rel: str) -> Optional[str]:
        p = resolve(concept, rel)
        if read is not None:
            return read(p)
        if not os.path.isfile(p):
            return None
        with open(p, encoding="utf-8") as f:
            return f.read()

    return _splice(text, fragment)


def splice_kept(concept: str, includes: Dict[str, str]) -> str:
    """The concept text with its includes spliced in from texts already read (by their path from the repository root)."""
    return assemble_splice(concept, includes)[0]


def assemble_splice(concept: str, includes: Dict[str, str]) -> Tuple[str, List[str]]:
    # a path from the repository root has no leading slash: `/a` and `//a` are never an include (posixpath keeps `//a`, Go's path
    # package makes it `/a`, so neither is looked up)
    return _splice(concept, lambda rel: None if rel.startswith("/") else includes.get(posixpath.normpath(rel)))


def assemble(concept: str, values: str, includes: Dict[str, str], name: str) -> Tuple[str, List[str]]:
    """The expanded plan text from the three kinds of text a version holds — the concept, the values and the includes by
    their path from the repository root — and the playbook's name (`${PLAN}`). (text, problems). The plugin builds the text
    this way from its own copies and takes a share only if the text sent is this one; the shared vectors
    (tests/vectors/assemble.json) keep the two implementations equal."""
    text, problems = assemble_splice(concept, includes)
    vals, verr = parse_values(values)
    verr += ["values: %s is built in (the name of the run) — do not set it" % k for k in BUILTIN if k in vals]
    text, eproblems = expand(text, dict(vals, PLAN=name), builtin={"PLAN"})
    return text, verr + problems + eproblems


def case_source(case_dir: str, autorun: bool = False) -> Tuple[Optional[dict], str]:
    """A case folder: <dir>/values.env (naming its concept), <dir>/README.md (why, decisions, window — agreed too);
    `result.md` written after the work is not part of it. (source, error). A run started by autorun (playbook-autorun)
    needs no README: it is part of the agreement only when the file exists (one added later withdraws it)."""
    d = os.path.abspath(case_dir)
    values = os.path.join(d, "values.env")
    if not os.path.isdir(d):
        return None, "no run folder %s" % case_dir
    concept = concept_of(values) if os.path.isfile(values) else None
    src = {"case": d, "concept": concept or "", "values": values, "readme": os.path.join(d, "README.md")}
    if autorun and not os.path.isfile(src["readme"]):
        del src["readme"]
    return with_concept_folder(with_folder(with_includes(src, False))), ""


def case_name(case_dir: str) -> str:
    """The plan's name from a case folder: its name without the `YYYYMMDD-HHMM_` start prefix."""
    return CASE_PREFIX.sub("", os.path.basename(os.path.abspath(case_dir).rstrip(os.sep)))


def repo_path(p: str) -> str:
    """`p` relative to the root of its git repository (how a merge request names it), else as it is. git names the real
    top, so the folder of `p` is resolved first: a path through a symlinked directory is still inside its repository."""
    import subprocess
    here = os.path.dirname(os.path.abspath(p))
    try:
        top = subprocess.run(["git", "-C", here, "rev-parse", "--show-toplevel"], capture_output=True,
                             text=True, timeout=5).stdout.strip()
    except (OSError, subprocess.SubprocessError):
        top = ""
    real = os.path.join(os.path.realpath(here), os.path.basename(p))  # the file itself is not followed
    return os.path.relpath(real, top) if top and real.startswith(os.path.realpath(top) + os.sep) else p


def git_bytes(data: bytes) -> bytes:
    """The bytes as git reads a text file: CRLF becomes LF; a file with a NUL byte near its start (git's own test for a
    binary) is left as it is. The digest, the copies a share sends and the server's copies are all of these bytes."""
    return data if b"\0" in data[:8000] else data.replace(b"\r\n", b"\n")


def _xbit(p: str) -> bool:
    """The executable bit as git reads it: the owner's bit of the file itself, not what this user may do with it."""
    try:
        return bool(os.stat(p).st_mode & stat.S_IXUSR)
    except OSError:
        return False


def _hash_git(p: str) -> str:
    """sha256 of the file's bytes as `git_bytes` reads them, in chunks (a CRLF cut by a chunk edge is kept whole)."""
    h = hashlib.sha256()
    with open(p, "rb") as f:
        chunk, binary, carry = f.read(CHUNK), None, b""
        while chunk:
            if binary is None:
                binary = b"\0" in chunk[:8000]
            if not binary:
                chunk = carry + chunk
                carry = b"\r" if chunk.endswith(b"\r") else b""
                chunk = chunk[:len(chunk) - len(carry)].replace(b"\r\n", b"\n")
            h.update(chunk)
            chunk = f.read(CHUNK)
        h.update(carry)
    return h.hexdigest()


def files(src: dict) -> Dict[str, Optional[str]]:
    """{key: sha256 | None} of the files now (None — missing or unreadable), of the bytes as git reads them; a file of the
    case folder carries a `\tx` suffix after the hash when it is executable. In a flexible or draft playbook a plan-carrying file
    (`concept`, `include:`) carries its contract sha instead."""
    out, texts = {}, {}
    for k in keys(src):
        if k.startswith(BYTE_KEYS):
            try:
                out[k] = _hash_git(src[k]) + ("\tx" if _xbit(src[k]) else "")
            except OSError:
                out[k] = None
            continue
        try:
            with open(src[k], "rb") as f:
                t = text_of(git_bytes(f.read()))
            texts[k] = t
            out[k] = None if t is None else plan_format.sha(t)
        except (OSError, ValueError):  # an unreadable path (a NUL in it) is a missing file, as for `texts`
            out[k] = None
    if src.get("concept"):
        cm = _contract_map_for_src(src, texts)
        if cm is not None:
            for k, sha in cm.items():
                if k in out:
                    out[k] = sha
    return out


def raw_shas(src: dict) -> Dict[str, Optional[str]]:
    """{key: sha256 of the bytes} of the text files of a source (no contract sha): what an agreement record carries for a
    strict playbook, and what the server keeps of every file."""
    out = {}
    for k in keys(src):
        if k.startswith(BYTE_KEYS):
            continue
        try:
            with open(src[k], "rb") as f:
                t = text_of(git_bytes(f.read()))
            out[k] = None if t is None else plan_format.sha(t)
        except (OSError, ValueError):
            out[k] = None
    return out


DIGEST_HEAD = "digest v2\n"  # a v1 agreement (no head, absolute paths) never matches a v2 digest: it is agreed once more

CONTRACT_HEAD = "flexible v1\n"  # the head of the contract sha of a flexible playbook (design.md, D2)
DRAFT_HEAD = "draft v1\n"  # the head of the frame sha of a draft playbook (design.md, D12)
_LINE_ENDS = ("\r\n", "\n", "\r", "\v", "\f", "\x1c", "\x1d", "\x1e", "\x85", "\u2028", "\u2029")


def _line_parts(text: str) -> List[Tuple[str, str]]:
    """[(body, line ending)] of the lines of `text`, as Python's splitlines reads them, with each ending kept."""
    out = []
    for raw in (text or "").splitlines(keepends=True):
        for e in _LINE_ENDS:
            if raw.endswith(e):
                out.append((raw[:-len(e)], e))
                break
        else:
            out.append((raw, ""))
    return out


def _blank_includes(text: str) -> str:
    """The concept text with its `# include:` lines emptied (line numbers kept)."""
    return "".join(("" if INCLUDE_LINE.match(b) else b) + e for b, e in _line_parts(text))


_MODE_LINE = re.compile(r"^Mode:[ \t\f\r\v]*(.*?)[ \t\f\r\v]*$", re.ASCII)


def _has_nonstrict_mode(*texts: Optional[str]) -> bool:
    """True when any of the texts carries a `Mode:` line whose value is not `strict` (flexible, a bad value or a
    placeholder): such a playbook needs a contract sha, and cannot fall back to raw bytes when its text does not parse."""
    for text in texts:
        for line in (text or "").splitlines():
            m = _MODE_LINE.match(line)
            if m and m.group(1) != "strict":
                return True
    return False


def _splice_with_origins(text: str, includes: Dict[str, str]) -> Tuple[str, List[Tuple[str, str, int]]]:
    """The concept with its includes spliced exactly as `_splice` does, and for every line of the result where it came from:
    ("concept", "", index in the concept) or ("include", cleaned path, index in that file)."""
    from . import plan_when
    import bisect
    inc = {posixpath.normpath(k): t for k, t in includes.items()}
    parts = plan_when.split_lines(text)
    starts, off = [], 0
    for b, e in parts:
        starts.append(off)
        off += len(b) + len(e)
    def line_of(pos: int) -> int:
        return max(0, min(bisect.bisect_right(starts, pos) - 1, len(parts) - 1)) if parts else 0
    out: List[Tuple[str, str]] = []
    origins: List[Tuple[str, str, int]] = []
    def add_concept(seg: str, base: int) -> None:
        for i, (b, e) in enumerate(plan_when.split_lines(seg)):
            out.append((b, e))
            origins.append(("concept", "", base + i))
    last = 0
    for m in INCLUDE_LINE.finditer(text):
        if m.start() > last:
            add_concept(text[last:m.start()], line_of(last))
        rel = m.group(1)
        clean = posixpath.normpath(rel)
        frag = inc.get(clean) if not rel.startswith("/") else None
        if frag is None:
            # keep the directive and its line ending in one span: otherwise the line ending starts a phantom line whose
            # origin shifts every later line (a `who:` edit could then keep the contract sha)
            end = m.end()
            seg = m.group(0)
            if seg.endswith("\r") and end < len(text) and text[end] == "\n":
                seg += "\n"
                end += 1
            elif not any(seg.endswith(e) for e in _LINE_ENDS) and end < len(text):
                for e in sorted(_LINE_ENDS, key=len, reverse=True):
                    if text.startswith(e, end):
                        seg += e
                        end += len(e)
                        break
            add_concept(seg, line_of(m.start()))
            last = end
            continue
        else:
            sub = INCLUDE_LINE.sub("", frag)
            repl = sub.rstrip("\n") + "\n"
            fp = plan_when.split_lines(frag)
            for i, (b, e) in enumerate(plan_when.split_lines(repl)):
                out.append((b, e))
                origins.append(("include", clean, i if i < len(fp) else max(len(fp) - 1, 0)))
        last = m.end()
    if last < len(text):
        add_concept(text[last:], line_of(last))
    return "".join(b + e for b, e in out), origins


def _mask_lines(text: str, cuts: set, drops: set) -> str:
    """The text with the lines in `cuts` cut right after `say:` and the lines in `drops` removed with their line breaks."""
    parts = _line_parts(text)
    out = []
    for i, (body, end) in enumerate(parts):
        if i in drops:
            continue
        if i in cuts:
            lead = body[:len(body) - len(body.lstrip(" \t"))]
            out.append(lead + "say:" + end)
        else:
            out.append(body + end)
    return "".join(out)


def contract_shas(concept_text: str, includes: Dict[str, str], plan_key: str = "concept") -> Optional[Tuple[Dict[str, str], Dict[str, str]]]:
    """(masked texts, contract shas) of a flexible or draft playbook's plan-carrying file and its includes; None when the text does not
    parse (or cannot be masked). The say/note spans come from the parse of the spliced text and are mapped back to the
    file each line is written in. For a strict playbook (or a table plan) masked is the text itself and the contract sha is
    the sha256 of the bytes. `includes` maps the cleaned directive path to the file's text."""
    from . import plan_blocks
    spliced, origins = _splice_with_origins(concept_text, includes)
    plan, errs = plan_format.parse(spliced)
    if plan is None or errs:
        return None
    masked, shas = {}, {}
    if plan.get("mode") == "draft":
        from . import plan_blocks
        body = plan_blocks.block_body_lines(spliced)
        if body is None:
            return None
        total: Dict[str, Dict[int, int]] = {}
        hit: Dict[str, Dict[int, int]] = {}
        for kind, key, line in origins:
            dest = plan_key if kind == "concept" else "include:" + key
            total.setdefault(dest, {})[line] = total.get(dest, {}).get(line, 0) + 1
        for idx in body:
            if idx < 0 or idx >= len(origins):
                return None
            kind, key, line = origins[idx]
            dest = plan_key if kind == "concept" else "include:" + key
            hit.setdefault(dest, {})[line] = hit.get(dest, {}).get(line, 0) + 1
        drops: Dict[str, set] = {}
        for dest, lines in total.items():
            drops[dest] = {ln for ln, n in lines.items() if hit.get(dest, {}).get(ln, 0) >= n}
        m = _mask_lines(concept_text, set(), drops.get(plan_key, set()))
        masked[plan_key], shas[plan_key] = m, plan_format.sha(DRAFT_HEAD + m)
        for k, t in includes.items():
            clean = posixpath.normpath(k)
            dest = "include:" + clean
            mt = _mask_lines(t, set(), drops.get(dest, set()))
            masked["include:" + k], shas["include:" + k] = mt, plan_format.sha(DRAFT_HEAD + mt)
        return masked, shas
    if plan.get("mode") != "flexible":
        masked[plan_key] = concept_text
        shas[plan_key] = plan_format.sha(concept_text)
        for k, t in includes.items():
            masked["include:" + k] = t
            shas["include:" + k] = plan_format.sha(t)
        return masked, shas
    spans = plan_blocks.say_note_spans(spliced)
    if spans is None:
        return None
    cuts: Dict[str, set] = {}
    drops: Dict[str, set] = {}
    for sp in spans:
        if sp["kind"] == "say":
            idx = sp["line"] - 1
            if idx < 0 or idx >= len(origins):
                return None
            kind, key, line = origins[idx]
            dest = plan_key if kind == "concept" else "include:" + key
            cuts.setdefault(dest, set()).add(line)
        else:
            for idx in range(sp["start"] - 1, sp["end"]):
                if idx < 0 or idx >= len(origins):
                    return None
                kind, key, line = origins[idx]
                dest = plan_key if kind == "concept" else "include:" + key
                drops.setdefault(dest, set()).add(line)
    m = _mask_lines(concept_text, cuts.get(plan_key, set()), drops.get(plan_key, set()))
    masked[plan_key], shas[plan_key] = m, plan_format.sha(CONTRACT_HEAD + m)
    for k, t in includes.items():
        clean = posixpath.normpath(k)
        dest = "include:" + clean
        mt = _mask_lines(t, cuts.get(dest, set()), drops.get(dest, set()))
        masked["include:" + k], shas["include:" + k] = mt, plan_format.sha(CONTRACT_HEAD + mt)
    return masked, shas


def _contract_map_for_src(src: dict, texts: Dict[str, Optional[str]]) -> Optional[Dict[str, str]]:
    """The contract sha of every plan-carrying key of `src` (concept and includes); None when a strict text does not parse,
    ValueError when a playbook that asks for a contract sha does not parse as written."""
    concept_text = texts.get("concept")
    if concept_text is None or not src.get("concept"):
        return None
    directives = INCLUDE_LINE.findall(concept_text)
    includes, key_of = {}, {}
    for rel in directives:
        if rel.startswith("/"):
            continue
        norm = posixpath.normpath(rel)
        p = resolve(src["concept"], rel)
        key = next((k for k in keys(src) if k.startswith(INCLUDE) and src.get(k) == p), None)
        if key and texts.get(key) is not None:
            includes[norm] = texts[key]
            key_of[norm] = key
    res = contract_shas(concept_text, includes, plan_key="concept")
    if res is None:
        if _has_nonstrict_mode(concept_text, *includes.values()):
            raise ValueError("the playbook has no contract sha: the concept as written does not parse "
                             "(a value inside Mode or a step can change how the playbook reads)")
        return None
    _, shas = res
    out = {"concept": shas["concept"]}
    for norm, key in key_of.items():
        if "include:" + norm in shas:
            out[key] = shas["include:" + norm]
    return out


def entry_path(src: dict, k: str) -> str:
    """The path in a digest line of a key: from the repository root; a file outside any repository keeps its own path
    (a local playbook still works; a shared one is refused by `outside_repo`)."""
    return repo_path(src[k])


def outside_repo(src: dict) -> List[str]:
    """The keys whose file is in no git repository: they cannot be shared, their path is the machine's own."""
    return [k for k in keys(src) if not k.startswith(BYTE_KEYS) and os.path.isabs(repo_path(src[k]))]


PLAN = "plan"  # the digest key of a playbook that is only a plan.md: the plan's own bytes, no path (a line like a byte key's)


def plan_blob(text: str) -> bytes:
    """The bytes of a plan.md as git reads them: what the digest of a playbook without a concept is of, and what is sent."""
    return git_bytes(text.encode("utf-8"))


def _order(entries: List[dict]) -> List[dict]:
    def grp(e):
        k = e["key"]
        return (KEYS.index(k) if k in KEYS else 3 if k.startswith(INCLUDE) else 4 if k.startswith(FILE) else 5)
    rank = {id(e): i for i, e in enumerate(entries)}
    return sorted(entries, key=lambda e: (grp(e), e["key"].encode("utf-8") if grp(e) >= 4 else b"", rank[id(e)]))


def digest_of_entries(entries: List[dict]) -> str:
    """The digest from what a server can hold too: [{"key", "path" (a text key), "sha256", "exec" (a byte key)}]. The
    order of keys is the one of `keys()`; the includes keep the order given. Shared by the vectors of both languages."""
    out = DIGEST_HEAD
    for e in _order(entries):
        sha = e.get("sha256") or "-"
        if e["key"] == PLAN:
            out += "%s\t%s\n" % (PLAN, sha)
        elif e["key"].startswith(BYTE_KEYS):
            out += "%s\t%s%s\n" % (e["key"], sha, "\tx" if e.get("exec") and sha != "-" else "")
        else:
            out += "%s\t%s\t%s\n" % (e["key"], e["path"], sha)
    return plan_format.sha(out)


def texts(src: dict) -> Dict[str, str]:
    """{key: text} of the readable text files of the plan now (a file of bytes, such as a script, is left out)."""
    out = {}
    for k in keys(src):
        if k.startswith(BYTE_KEYS):
            continue
        try:
            with open(src[k], "rb") as f:
                t = text_of(git_bytes(f.read()))  # the bytes `files` hashes: what is kept is what was agreed
        except (OSError, ValueError):
            continue
        if t is not None:
            out[k] = t
    return out


def entries_of(src: dict, shas: Dict[str, Optional[str]]) -> List[dict]:
    entries = []
    for k in keys(src):
        sha, _, x = (shas.get(k) or "").partition("\t")
        entries.append({"key": k, "path": "" if k.startswith(BYTE_KEYS) else entry_path(src, k),
                        "sha256": sha, "exec": x == "x"})
    return entries


def digest(src: dict, shas: Dict[str, Optional[str]]) -> str:
    """The v2 digest: `digest_of_entries` of the keys of `src`, with `shas` as `files(src)` returns them."""
    return digest_of_entries(entries_of(src, shas))


CONCEPT_PART, VALUES_PART = "concept", "values"
PARTS = (CONCEPT_PART, VALUES_PART)


def part_of(key: str) -> str:
    """Which agreement a key belongs to: the values of the case (`values.env`, the README, the other files of the case
    folder) or the concept (the concept, its includes, the files beside it — what a merge request reviews)."""
    return VALUES_PART if key in ("values", "readme") or key.startswith(FILE) else CONCEPT_PART


def part_digests(entries: List[dict]) -> Dict[str, str]:
    """{part: the digest of the entries of that part} — the same head and order as the digest of the whole."""
    return {p: digest_of_entries([e for e in entries if part_of(e["key"]) == p]) for p in PARTS}


def record_entries(files) -> Optional[List[dict]]:
    """The entries of an approve record's `files` ({key: {"path", "sha"}}); None — damaged."""
    if not isinstance(files, dict):
        return None
    out = []
    for k, v in files.items():
        if not isinstance(v, dict) or not isinstance(v.get("sha"), (str, type(None))):
            return None
        sha, _, x = (v.get("sha") or "").partition("\t")
        out.append({"key": k, "path": "" if k.startswith(BYTE_KEYS) else _was_path(v), "sha256": sha, "exec": x == "x"})
    return out


def record_parts(rec: dict) -> Dict[str, Optional[str]]:
    """{part: digest} of the files of an approve record. A record whose files do not make its own digest (digest v1, or a
    hand-made one) has none: it agrees nothing. Which parts it agreed is its `scope`, not told here."""
    entries = record_entries(rec.get("files"))
    if entries is None or digest_of_entries(entries) != rec.get("sha"):
        return {p: None for p in PARTS}
    return part_digests(entries)


def v1_digest(src: dict, shas: Dict[str, Optional[str]]) -> str:
    """The digest of version 1, which an agreement made before digest v2 is of: no head, a file named by its absolute path. Only
    to tell such an agreement from an edit — it agrees nothing any more."""
    return plan_format.sha("".join(
        ("%s\t%s\n" % (k, shas.get(k))) if k.startswith(BYTE_KEYS) else "%s\t%s\t%s\n" % (k, src[k], shas.get(k)) for k in keys(src)))


def snapshot(src: dict) -> Tuple[Dict[str, Optional[bytes]], Dict[str, bool]]:
    """The bytes of every key of the agreement, read once: ({key: bytes | None}, {key: executable}). The autorun path
    checks the bounds on these bytes and records the digest of these same bytes (a file swapped in between is then
    simply not agreed). The bytes are as git reads them (`git_bytes`)."""
    blobs, xbits = {}, {}
    for k in keys(src):
        try:
            with open(src[k], "rb") as f:
                blobs[k] = git_bytes(f.read())
            xbits[k] = _xbit(src[k])
        except OSError:
            blobs[k], xbits[k] = None, False
    return blobs, xbits


def text_of(blob: Optional[bytes]) -> Optional[str]:
    try:
        return None if blob is None else blob.decode("utf-8")
    except UnicodeDecodeError:
        return None


def files_of(src: dict, blobs: Dict[str, Optional[bytes]], xbits: Dict[str, bool]) -> Dict[str, Optional[str]]:
    """What `files(src)` returns, computed from a snapshot."""
    out, texts = {}, {}
    for k in keys(src):
        b = blobs.get(k)
        if b is None:
            out[k] = None
        elif k.startswith(BYTE_KEYS):
            out[k] = hashlib.sha256(b).hexdigest() + ("\tx" if xbits.get(k) else "")
        else:
            t = text_of(b)
            texts[k] = t
            out[k] = None if t is None else plan_format.sha(t)
    if src.get("concept"):
        cm = _contract_map_for_src(src, texts)
        if cm:
            for k, sha in cm.items():
                if k in out:
                    out[k] = sha
    return out


def concept_src(concept: str) -> dict:
    """The part of an agreement that belongs to the concept alone: the file, its includes and the files beside it."""
    return with_includes({"concept": os.path.abspath(concept)})


def concept_digest(concept: str) -> str:
    """The digest of a concept on its own (concept, includes, `concept-file:` entries — the same keys and rules as a run's,
    minus values / README / case files): the standing agreement of playbook-autorun is of this."""
    src = concept_src(concept)
    return digest(src, files(src))


BUILTIN = ("PLAN",)  # ${PLAN} — the name of the case (a person's step says "/playbook agree ${PLAN} <step>")


def build(src: dict, name: str = "", preloaded: Optional[Dict[str, str]] = None) -> Tuple[Optional[str], List[str], List[str]]:
    """(expanded text or None, parse errors that stop reading, problems for check). `preloaded` — {key: text} already
    read (the autorun path: the bytes that were checked are the bytes that are expanded)."""
    texts = {}
    if src.get("case") and not src.get("concept"):
        return None, ["run %s: no concept — values.env needs a '# concept: <path>' line (or values.env is missing)"
                      % src["case"]], []
    for k in keys(src):
        if k.startswith(BYTE_KEYS):  # bytes, not text: `check` reads the problems from folder_problems
            continue
        if preloaded is not None:
            if preloaded.get(k) is None:
                return None, ["%s %s is missing" % (k, src[k])], []
            texts[k] = preloaded[k]
            continue
        try:
            with open(src[k], encoding="utf-8", newline="") as f:
                texts[k] = f.read()
        except OSError:
            return None, ["%s %s is missing" % (k, src[k])], []
    texts["concept"], iproblems = splice(texts["concept"], src["concept"], reader(src, preloaded))
    if "values" not in texts:  # a template: the concept as written, its placeholders left for the values of each run
        return texts["concept"], [], iproblems + folder_problems(src) + folder_problems(src, CONCEPT_FILE)
    values, verr = parse_values(texts["values"])
    verr += ["values: %s is built in (the name of the run) — do not set it" % k for k in BUILTIN if k in values]
    builtin = {"PLAN": name} if name else {}
    text, problems = expand(texts["concept"], dict(values, **builtin), builtin=set(builtin))
    return text, [], verr + iproblems + folder_problems(src) + folder_problems(src, CONCEPT_FILE) + problems


def reader(src: dict, preloaded: Optional[Dict[str, str]]):
    """A fragment reader over preloaded texts for `splice`; None — read the disk."""
    if preloaded is None:
        return None
    by_path = {src[k]: preloaded.get(k) for k in keys(src) if k.startswith(INCLUDE)}
    return lambda p: by_path.get(p)


def _was_path(rec: dict) -> str:
    """The path of an agreed file as a v2 digest line has it (a v1 record kept the absolute path)."""
    p = rec.get("path") or ""
    return repo_path(p) if os.path.isabs(p) else p


def changed_keys(src: dict, agreed: dict) -> List[Tuple[str, str]]:
    """[(key, what)] of the files that differ from the ones agreed (the approve record keeps their digests): `what` names
    the difference without any path, so it can go into a chat as it is."""
    now = files(src)
    was = {k: v for k, v in ((agreed or {}).get("files") or {}).items() if isinstance(v, dict)}  # a damaged entry: not kept
    out = []
    for k in keys(src):
        if k not in was:
            out.append((k, "is new since the agreement"))
        elif _was_path(was[k]) != entry_path(src, k) and not k.startswith(BYTE_KEYS):
            out.append((k, "moved"))
        elif was[k].get("sha") != now[k]:
            out.append((k, "changed" if now[k] else "is missing"))
    out += [(k, "is no longer part of the playbook") for k in was if k not in now]
    return out


def changed(src: dict, agreed: dict) -> List[str]:
    """Which files differ from the ones agreed (the approve record keeps their digests)."""
    now = files(src)
    was = {k: v for k, v in ((agreed or {}).get("files") or {}).items() if isinstance(v, dict)}  # a damaged entry: not kept
    out = []
    for k in keys(src):
        if k not in was:
            out.append("%s %s is new since the agreement" % (k, src[k]))
        elif _was_path(was[k]) != entry_path(src, k) and not k.startswith(BYTE_KEYS):
            out.append("%s moved: %s → %s" % (k, was[k].get("path"), src[k]))
        elif was[k].get("sha") != now[k]:
            out.append("%s %s changed" % (k, src[k]) if now[k] else "%s %s is missing" % (k, src[k]))
    out += ["%s %s is no longer part of the playbook" % (k, was[k].get("path")) for k in was if k not in now]
    return out
