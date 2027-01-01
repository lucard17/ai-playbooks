"""The playbook as a readable markdown post, and the permanent link to its plan file (Decision 32).

Before the short agreement card `aipb` posts ONE markdown post into the run's thread: the title, the goal, the values of the case,
every step in order with who does it, what it does, "done when" and "if not". The person agrees to what they read there — no
plugin is needed. The last line of the post and of the card is a link to `plan.md` at a COMMIT in the web UI of the git host, when
the file is committed with no change (otherwise no link: the text the person agrees to must be what the link shows).

Everything here is a pure function of its inputs plus read-only `git` calls with a timeout: a failure of git is "no link", never
an error. `link_lines` is the one place that lists the lines under a post and a card — the plugin's page link goes beside the file
link there.
"""

from __future__ import annotations

import os
import re
import subprocess
import urllib.parse
from typing import Callable, Dict, List, Optional, Tuple

from . import form, plan_autorun, plan_cards, plan_source, plan_store
from .lang import say as tr

GIT_TIMEOUT = 5
LIMIT = 15000  # a post is cut at a step boundary below this (the server refuses a post over 16383 characters)
STYLES = ("github", "gitlab")
SECRET = "(secret)"


# ── the permanent link ────────────────────────────────────────────────────────────────────────────────────────────────────────────

# no replace ref (it makes the hash check pass for content the host does not hold), no program named by the repository's own config:
# not a file monitor, not a hook, not a signature checker (`log.showSignature` + `gpg.program` runs on a commit with a signature)
SAFE_GIT = ["--no-replace-objects", "-c", "core.useReplaceRefs=false", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null",
            "-c", "protocol.ext.allow=never", "-c", "log.showSignature=false", "-c", "gpg.program=false", "-c", "gpg.ssh.program=false",
            "-c", "gpg.x509.program=false"]


def _git_env() -> dict:
    """The environment of a git call on a checkout nobody vouched for: no GIT_* variable that redirects the repository, no system
    config, no locks, no prompt."""
    env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
    env.update(GIT_CONFIG_NOSYSTEM="1", GIT_OPTIONAL_LOCKS="0", GIT_TERMINAL_PROMPT="0", GIT_NO_REPLACE_OBJECTS="1")
    return env


def _git(cwd: str, *args: str, data: Optional[bytes] = None) -> Optional[str]:
    """The standard output of a read-only git call, stripped; None — it failed, timed out or git is not there. The repository's own
    config cannot start a program here (`core.fsmonitor`, hooks), and no content filter runs (callers hash with `--no-filters`)."""
    try:
        p = subprocess.run(["git"] + SAFE_GIT + ["-C", cwd] + list(args), capture_output=True, timeout=GIT_TIMEOUT, env=_git_env(),
                           input=data)
    except (OSError, ValueError, subprocess.SubprocessError):
        return None
    return p.stdout.decode("utf-8", "replace").strip() if p.returncode == 0 else None


_URL_FORM = re.compile(r"^(?P<scheme>https?|ssh|git|git\+ssh|ssh\+git)://(?:[^/@]*@)?(?P<host>[^/:@]+)(?::(?P<port>\d*))?/(?P<path>.+)$")
_SCP_FORM = re.compile(r"^(?:[^@/\s:]+@)?(?P<host>[^:/\s@]+):(?!//)(?P<path>[^\s]+)$")


def web_base(remote: str) -> Tuple[str, str]:
    """(host as the web UI is reached, "owner/repo" path) of a git remote URL, or ("", ""): ssh and https forms, the credentials
    and the ssh port stripped, a trailing `.git` and slash gone. A remote that is no web host (a local path, `file://`, a path of one
    segment) gives nothing."""
    remote = (remote or "").strip()
    if "?" in remote or "#" in remote:  # a query or a fragment may carry a token (`?private_token=…`): no link
        return "", ""
    m = _URL_FORM.match(remote)
    if m:
        host, path = m.group("host"), m.group("path")
        if "@" in path:  # `https://u:12/pw@host/o/r`: the password parts fall into the path, a secret would reach the link
            return "", ""
        if m.group("scheme") in ("http", "https") and m.group("port"):
            host = "%s:%s" % (host, m.group("port"))  # the port of a web remote is the web server's
    else:
        m = None if remote.startswith(("/", ".", "~")) or "://" in remote else _SCP_FORM.match(remote)
        if not m or re.fullmatch(r"[A-Za-z]", m.group("host")):  # `C:\dir` is a drive
            return "", ""
        host, path = m.group("host"), m.group("path")
        if "@" in path or ":" in path:  # `user:TOKEN@host:owner/repo` is no scp form: a secret would reach the link
            return "", ""
    path = re.sub(r"(?:\.git)?/*$", "", path.strip("/"))
    if not host or len([x for x in path.split("/") if x]) < 2 or any(x in ("", ".", "..") for x in path.split("/")):
        return "", ""
    return host, path


def style_of(cfg: dict, host: str) -> str:
    """`playbook.web_url_style` (github or gitlab) if the config says it, else gitlab for a host that has the word in its name."""
    want = str((cfg.get("playbook") or {}).get("web_url_style") or "").strip().lower() if isinstance(cfg, dict) else ""
    if want in STYLES:
        return want
    return "gitlab" if "gitlab" in host.lower() else "github"


def _read(path: str) -> Optional[bytes]:
    try:
        with open(path, "rb") as f:
            return f.read()
    except OSError:
        return None


def _located(path: str) -> Optional[Tuple[str, str]]:
    """(the root of the file's repository, the file's path from it) — the file itself is not followed, a link to it and not to its target."""
    here = os.path.dirname(os.path.realpath(path))
    top = _git(here, "rev-parse", "--show-toplevel")
    if not top:
        return None
    top = os.path.realpath(top)
    real = os.path.join(here, os.path.basename(path))
    if not real.startswith(top + os.sep):
        return None
    return top, os.path.relpath(real, top).replace(os.sep, "/")


def _tracked(top: str, rel: str) -> bool:
    return _git(top, "ls-files", "--error-unmatch", "--", rel) is not None


def _same_as(top: str, rev: str, rel: str, data: bytes) -> bool:
    """Is the content just read the very blob of `rev:rel`? Decided by the hash of the bytes (no content filter), so a file git was told
    to ignore changes of (`assume-unchanged`, `skip-worktree`) or one that changed after it was read cannot pass."""
    mine = _git(top, "hash-object", "--no-filters", "--stdin", data=data)
    return bool(mine) and mine == _git(top, "rev-parse", "--verify", "-q", "%s:%s" % (rev, rel))


def web_link_sha(cfg: dict, path: str, beside: Tuple[str, ...] = ()) -> Tuple[str, str]:
    """(the link to `path` at the last commit that changed it in the web UI of the git host, that commit) or ("", ""): the file is not in
    a git repository, is not committed, differs from its commit in any byte, or the `origin` is not a web host. `beside` — the files the
    plan is agreed with (includes, case files): one of them that is untracked or differs from the committed one also gives no link."""
    data = _read(path) if path else None
    if data is None:
        return "", ""
    where = _located(path)
    if not where:
        return "", ""
    top, rel = where
    sha = _git(top, "log", "-1", "--no-show-signature", "--format=%H", "--", rel)
    if not sha or not re.fullmatch(r"[0-9a-f]{40}", sha) or not _same_as(top, sha, rel, data):
        return "", ""
    for other in beside:
        d = _read(other)
        w = _located(other) if d is not None else None
        if d is None:
            return "", ""
        if not w or w[0] != top or not (_tracked(top, w[1]) and _same_as(top, "HEAD", w[1], d)):  # not tracked in THIS repo: no link
            return "", ""
    host, repo = web_base(_git(top, "remote", "get-url", "origin") or "")
    if not host:
        return "", ""
    quote = lambda x: urllib.parse.quote(x, safe="/")
    blob = "/-/blob/" if style_of(cfg, host) == "gitlab" else "/blob/"
    return "https://%s/%s%s%s/%s" % (host, quote(repo), blob, sha, quote(rel)), sha


def web_link(cfg: dict, path: str, beside: Tuple[str, ...] = ()) -> str:
    return web_link_sha(cfg, path, beside)[0]


def plan_file(name: str) -> str:
    """The plan.md the person agrees to: the concept of a playbook made of a concept and values, else the plan of the store."""
    src = plan_store.source(name)
    return str((src or {}).get("concept") or "") or plan_store.path(name, "plan.md")


def beside(name: str) -> Tuple[str, ...]:
    """The files the playbook is agreed with besides its plan.md: the values, the README, the includes, the files of the folders."""
    src = plan_store.source(name)
    return tuple(str(src[k]) for k in plan_source.keys(src) if k != "concept" and isinstance(src.get(k), str)) if src else ()


def link_lines(cfg: dict, path: str, beside_: Tuple[str, ...] = ()) -> List[str]:
    """The link lines under a post and on a card, in order: the link to the plan file at its commit. The plugin's page link is
    added HERE, beside the file link, and nowhere else."""
    link, sha = web_link_sha(cfg, path, beside_)
    return ["%s %s" % (tr(cfg, "md.link", os.path.basename(path), sha[:8]), link)] if link else []


def name_links(cfg: dict, name: str) -> List[str]:
    return link_lines(cfg, plan_file(name), beside(name))


# ── the post ─────────────────────────────────────────────────────────────────────────────────────────────────────────────────────

_CODE = re.compile(r"(?<!`)(`+)(?!`)(.+?)(?<!`)\1(?!`)")
_MARKS = re.compile(r"([\\`*_<>\[\]|#~])")
ZWSP = "\u200b"  # after an at-sign: a word of the plan never notifies anybody


def escape(text: str) -> str:
    """`text` for a markdown line, its words as written: the marks that markdown would read as formatting get a backslash, a code
    span (back-ticks) stays as it is — unless it holds a back-tick itself (the server may close such a span early and leave what
    follows live), then it is escaped like the rest; an at-sign inside a span gets its zero-width space too."""
    out, at = [], 0
    for m in _CODE.finditer(text):
        out.append(plain(text[at:m.start()]))
        out.append(plain(m.group(0)) if "`" in m.group(2) else m.group(1) + m.group(2).replace("@", "@" + ZWSP) + m.group(1))
        at = m.end()
    out.append(plain(text[at:]))
    return "".join(out)


def plain(text: str) -> str:
    """`text` with no markup that is alive: every mark escaped (a back-tick too) and no mention (a zero-width space after an at-sign)."""
    return _MARKS.sub(r"\\\1", text).replace("@", "@" + ZWSP)


def _code(text: str) -> str:
    """`text` in an inline code span; a text that holds a back-tick is no code span but an escaped text (the server's rule for a span
    that holds back-ticks is not ours to trust), and an at-sign in a span has its zero-width space (ai-most scans code for handles)."""
    if "`" in text:
        return plain(text)
    return "`%s`" % text.replace("@", "@" + ZWSP)


def _fence_line(x: str) -> bool:
    """A line that starts a fence (back-ticks or tildes): it would end a fenced block for ai-most or the chat."""
    return x.lstrip().startswith(("```", "~~~"))


def _field(label: str, value: str, indent: str = "") -> List[str]:
    """A field of a step: one line, escaped; a value of several lines goes in a fenced block, as written (an at-sign gets its
    zero-width space even there: ai-most scans the whole message for handles). A block with a line that itself starts a fence
    cannot be fenced, so it goes as a quote with every mark escaped."""
    value = str(value).replace("\r\n", "\n").replace("\r", "\n")
    if "\n" in value.strip():
        lines = value.strip("\n").split("\n")
        if any(_fence_line(x) for x in lines):
            return [indent + "- **%s:**" % label] + [indent + "  > " + plain(x) if x.strip() else indent + "  >" for x in lines]
        lines = [x.replace("@", "@" + ZWSP) for x in lines]
        return [indent + "- **%s:**" % label] + [indent + "  " + x
                                                 for x in plan_cards.fenced("\n".join(lines)).split("\n")]  # nested in the item
    return [indent + "- **%s:** %s" % (label, escape(" ".join(value.split())))]


def _else(n: dict) -> str:
    return " ".join(x for x in (n.get("kind", ""), str(n["n"]) if n.get("n") else "", str(n["run"]) if n.get("run") else "",
                                "(%s)" % n["text"] if n.get("text") else "") if x)


def branches_of(plan: dict) -> Dict[str, Dict[str, List[str]]]:
    """{if id: {"then": [step ids], "otherwise": [step ids]}} of a block plan."""
    out: Dict[str, Dict[str, List[str]]] = {}
    for s in plan.get("steps") or []:
        b = s.get("branch")
        if b:
            out.setdefault(str(b[0]), {"then": [], "otherwise": []})[b[1]].append(str(s["num"]))
    return out


def _explanation_lines(cfg: dict, s: dict) -> List[str]:
    """The explanations of a flexible step, under their label: every line indented and escaped, so a line of a `say:` or a
    `note` cannot pose as a label or as the agreed part of the step."""
    out = []
    for key, label in (("what", "md.what"), ("note", "md.note")):
        value = plan_cards.say_of(s) if key == "what" else s.get("note")
        if not value:
            continue
        text = str(value).replace("\r\n", "\n").replace("\r", "\n")
        out.append("  - **%s:**" % tr(cfg, label))
        out += ["    > " + escape(x) if x.strip() else "    >" for x in text.split("\n")]
    return out


def flex_step_block(cfg: dict, s: dict, plan: Optional[dict] = None) -> List[str]:
    """One step of a flexible or draft playbook: its agreed part (`who`, `after`, the windows, `require`, `do`, `ensure`, `else`, the
    condition and loop of an `if`/`while`) apart from its explanations (`say`, `note`), each under a label the tool makes
    (design.md, D9)."""
    out = ["**%s %s**" % (tr(cfg, "md.step"), plan_cards.name(s))]
    agreed = ["  - **%s:** %s" % (tr(cfg, "md.who"), plan_cards.who_shown(cfg, str(s["who"]), escape))]
    if s.get("kind") == "recovery":
        agreed.append("  - **%s**" % tr(cfg, "md.recovery"))
    b = s.get("branch")
    if b:
        agreed.append("  - **%s:** %s" % (tr(cfg, "md.branch"), tr(cfg, "md.then" if b[1] == "then" else "md.otherwise", _code(str(b[0])))))
    if str(s["num"]) in [str(x) for x in (plan or {}).get("noreturn") or []]:
        agreed.append("  - **%s**" % tr(cfg, "md.noreturn"))
    for key, label in (("not_before", "md.not_before"), ("not_after", "md.not_after")):
        if s.get(key):
            agreed += _field(tr(cfg, label), s[key], "  ")
    if s.get("kind") == "while":
        agreed += _field(tr(cfg, "md.condition"), s.get("done") or "", "  ")
        lp = s.get("loop") or {}
        agreed.append("  - **%s:** %s; max %d; %s: %s" % (
            tr(cfg, "md.loop"), tr(cfg, "md.loop_do" if lp.get("mode") == "do" else "md.loop_while"), lp.get("max", 0),
            tr(cfg, "md.body"), ", ".join(_code(x) for x in lp.get("body") or []) or tr(cfg, "md.nothing")))
    elif s.get("kind") == "if":
        agreed += _field(tr(cfg, "md.condition"), s.get("done") or "", "  ")
        arms = branches_of(plan or {}).get(str(s["num"]))
        if arms:
            for arm, label in (("then", "md.if_yes"), ("otherwise", "md.if_no")):
                agreed.append("  - **%s:** %s" % (tr(cfg, label), ", ".join(_code(x) for x in arms[arm]) or tr(cfg, "md.nothing")))
    else:
        for label, v in ((tr(cfg, "md.require"), s.get("require")), (tr(cfg, "md.do"), s.get("do"))):
            if v:
                agreed += _field(label, v, "  ")
        if s.get("variants"):
            agreed.append("  - **%s:**" % tr(cfg, "md.variants"))
            for vname, v in s["variants"].items():
                agreed.append("    - **%s**" % _code(str(vname)))
                if isinstance(v, dict):
                    if v.get("do"):
                        agreed += _field(tr(cfg, "md.do"), v["do"], "      ")
                    if v.get("ensure"):
                        agreed += _field(tr(cfg, "md.done"), v["ensure"], "      ")
        after = s.get("after")
        if after:
            agreed.append("  - **%s:** %s" % (tr(cfg, "md.after"), ", ".join(_code(str(x)) for x in after)))
        if s.get("within"):
            agreed += _field(tr(cfg, "md.within"), s["within"], "  ")
        if s.get("confirm") == "yes":
            agreed.append("  - **%s**" % tr(cfg, "md.go"))
        if s.get("done") and not s.get("variants"):
            agreed += _field(tr(cfg, "md.done"), s["done"], "  ")
        agreed += _field(tr(cfg, "md.else"), _else(s["if_not"]), "  ")
    out.append("- **%s:**" % tr(cfg, "md.agreed"))
    out += agreed
    expl = _explanation_lines(cfg, s)
    if expl:
        out.append("- **%s:**" % tr(cfg, "md.explanations"))
        out += expl
    return out


def step_block(cfg: dict, s: dict, plan: Optional[dict] = None) -> List[str]:
    """One step as markdown lines: its name and who, then what it says and requires, does, ends with, and does if it fails — and
    what changes when it runs: the branch it belongs to, that it is a recovery, its window, that nothing may be rolled back after it.
    In a flexible or draft playbook the agreed part and the explanations are shown apart (`flex_step_block`)."""
    if (plan or {}).get("mode") == "flexible":
        return flex_step_block(cfg, s, plan)
    out = ["**%s %s — %s**" % (tr(cfg, "md.step"), plan_cards.name(s), plan_cards.who_shown(cfg, str(s["who"]), escape))]
    say = plan_cards.say_of(s)
    if say:
        out.append("- **%s:** %s" % (tr(cfg, "md.what"), escape(say)))
    if s.get("kind") == "recovery":
        out.append("- **%s**" % tr(cfg, "md.recovery"))
    b = s.get("branch")
    if b:
        out.append("- **%s:** %s" % (tr(cfg, "md.branch"), tr(cfg, "md.then" if b[1] == "then" else "md.otherwise", _code(str(b[0])))))
    if str(s["num"]) in [str(x) for x in (plan or {}).get("noreturn") or []]:
        out.append("- **%s**" % tr(cfg, "md.noreturn"))
    for key, label in (("not_before", "md.not_before"), ("not_after", "md.not_after")):
        if s.get(key):
            out += _field(tr(cfg, label), s[key])
    if s.get("kind") == "while":
        out += _field(tr(cfg, "md.condition"), s.get("done") or "")
        lp = s.get("loop") or {}
        out.append("- **%s:** %s; max %d; %s: %s" % (
            tr(cfg, "md.loop"), tr(cfg, "md.loop_do" if lp.get("mode") == "do" else "md.loop_while"), lp.get("max", 0),
            tr(cfg, "md.body"), ", ".join(_code(x) for x in lp.get("body") or []) or tr(cfg, "md.nothing")))
        return out
    if s.get("kind") == "if":
        out += _field(tr(cfg, "md.condition"), s.get("done") or "")
        arms = branches_of(plan or {}).get(str(s["num"]))
        if arms:
            for arm, label in (("then", "md.if_yes"), ("otherwise", "md.if_no")):
                out.append("- **%s:** %s" % (tr(cfg, label), ", ".join(_code(x) for x in arms[arm]) or tr(cfg, "md.nothing")))
        return out
    for label, v in ((tr(cfg, "md.require"), s.get("require")), (tr(cfg, "md.do"), s.get("do"))):
        if v:
            out += _field(label, v)
    after = s.get("after")
    if after:
        out.append("- **%s:** %s" % (tr(cfg, "md.after"), ", ".join(_code(str(x)) for x in after)))
    if s.get("within"):
        out += _field(tr(cfg, "md.within"), s["within"])
    if s.get("confirm") == "yes":
        out.append("- **%s**" % tr(cfg, "md.go"))
    if s.get("done"):
        out += _field(tr(cfg, "md.done"), s["done"])
    out += _field(tr(cfg, "md.else"), _else(s["if_not"]))
    return out


def values_of(name: str) -> Tuple[Dict[str, str], List[str]]:
    """({NAME: value}, [names the concept has no value for]) of a playbook made of a concept and the values of a case; ({}, []) —
    a plain plan has none."""
    src = plan_store.source(name)
    if not src:
        return {}, []
    texts = plan_source.texts(src)
    values, _ = plan_source.parse_values(texts.get("values") or "")
    missing = sorted(set(plan_source.PLACEHOLDER.findall(texts.get("concept") or "")) - set(values))
    return values, missing


def secrets_of(name: str) -> List[str]:
    """The values the tool treats as secret (by the name, `plan_autorun.secret`), longest first."""
    values, _ = values_of(name)
    return sorted({v for k, v in values.items() if plan_autorun.secret(k) and v}, key=lambda v: (-len(v), v))


def masker(name: str) -> Callable[[str], str]:
    """A function that puts `(secret)` for every value of a secret in a text: a value put into a step's words must not reach a chat.
    It is applied to the RAW text, before any escape, fence or cut (an escaped value no longer matches)."""
    hidden = secrets_of(name)

    def mask(text: str) -> str:
        for v in hidden:
            text = text.replace(v, SECRET)
        return text
    return mask


def masked(obj, mask: Callable[[str], str]):
    """`obj` (a plan: dicts, lists, strings) with every string masked."""
    if isinstance(obj, str):
        return mask(obj)
    if isinstance(obj, dict):
        return {k: masked(v, mask) for k, v in obj.items()}
    if isinstance(obj, (list, tuple)):
        return type(obj)(masked(v, mask) for v in obj)
    return obj


def values_block(cfg: dict, name: str, mask: Callable[[str], str] = lambda t: t) -> List[str]:
    values, missing = values_of(name)
    if not values and not missing:
        return []
    rows = ["- %s — %s" % (_code(k), SECRET if plan_autorun.secret(k) else _code(mask(v)) if v else tr(cfg, "md.empty")) for k, v in sorted(values.items())]
    rows += ["- %s — %s" % (_code(k), tr(cfg, "md.unset")) for k in missing]
    return ["**%s**" % tr(cfg, "md.values")] + rows


def _fit_title(title: str, room: int) -> Tuple[str, bool]:
    """(the title escaped and at most `room` characters long, whether it was cut): the cut is made on the raw words and the escape
    after it, so no escape or zero-width pair is ever cut in two."""
    n = len(title)
    while True:
        cut = title if n >= len(title) else title[:max(n - 1, 0)].rstrip() + "…"
        e = escape(cut)
        if len(e) <= room or n <= 1:
            return e, n < len(title)
        n = max(1, n - max(1, len(e) - room))


def head(cfg: dict, name: str, plan: dict) -> List[str]:
    title = " ".join(str(plan.get("title") or "").split())
    first = "**%s %s — %%s**" % (tr(cfg, "md.playbook"), _code(name))
    room = max(20, form.FIRST_MAX - 20 - len(first % ""))
    shown, cut = _fit_title(title, room)
    out = [first % shown]
    if cut:  # the whole title is somewhere in the post
        out += ["", "**%s:** %s" % (tr(cfg, "md.title"), escape(title))]
    goal = " ".join(str(plan.get("goal") or "").split())
    if goal:
        out += ["", "**%s:** %s" % (tr(cfg, "md.goal"), escape(goal))]
    rules = []
    if plan.get("approvers"):
        rules.append("**%s:** %s" % (tr(cfg, "md.approvers"), ", ".join(_code(str(x)) for x in plan["approvers"])))
    if plan.get("modes"):
        rules.append("**%s:** %s" % (tr(cfg, "md.modes"), ", ".join(_code("%s=%s" % kv) for kv in plan["modes"].items())))
    for key in ("go", "lock", "night"):
        if plan.get(key):
            rules.append("**%s:** %s" % (tr(cfg, "md.plan_" + key), _code(str(plan[key]))))
    if plan.get("mode") == "draft":
        from . import plan_draft
        for fl in plan_draft.frame_lines(plan):
            rules.append("**%s**" % escape(fl))
    if rules:
        out += [""] + ["- " + x for x in rules]
    return out


def units(cfg: dict, name: str, plan: dict, mask: Callable[[str], str] = lambda t: t) -> List[List[str]]:
    """The post as units that a split keeps whole: the head, the values, then each step. The plan is masked first, raw."""
    plan = masked(plan, mask)
    out = [head(cfg, name, plan)]
    vals = values_block(cfg, name, mask)
    if vals:
        out.append(vals)
    out += [step_block(cfg, s, plan) for s in plan["steps"]]
    return out


class PostError(Exception):
    """The playbook cannot be shown whole in the chat: nothing may be asked."""


def _chunks_of(line: str, size: int, fenced: bool) -> List[str]:
    """A line longer than a post, as lines of at most `size` characters broken at spaces (a word longer than that, anywhere); every
    piece keeps the indent of the line, and no piece outside a fence starts like a list item."""
    indent = line[:len(line) - len(line.lstrip(" "))]
    body = line.strip(" ")
    quote = ""
    if not fenced and body.startswith(">") and (len(body) == 1 or body[1] == " "):  # a quoted line: every piece is quoted
        quote, body = "> ", body[1:].lstrip(" ")
    size = max(size - len(indent) - len(quote), 20)
    out, cur = [], ""
    word = size if fenced else min(size, 190)  # outside a fence a line over 350 (a first line over 200) is refused by ai-most: a longer word is broken
    for w in body.split(" "):
        while len(w) > word:
            if cur:
                out.append(cur)
                cur = ""
            out.append(w[:word])
            w = w[word:]
        if cur and len(cur) + 1 + len(w) > size:
            out.append(cur)
            cur = w
        else:
            cur = cur + " " + w if cur else w
    out.append(cur)
    res = []
    for i, x in enumerate(out):
        if i and not fenced and not quote and re.match(r"(?:[-+*>#]|\d+[.)]|~~~|```)(?:\s|$)?", x):
            x = "\\" + x
        res.append(indent + quote + x)
    return res


def _split_block(block: str, limit: int) -> List[str]:
    """A block longer than a post, cut at its lines (a line longer than a post at its words); a fence that is open where a piece ends
    is closed there and opened again."""
    out, cur, opener = [], [], ""
    for line in block.split("\n"):
        for piece in [line] if len(line) + 8 <= limit else _chunks_of(line, limit - 8, bool(opener)):
            if len("\n".join(cur + [piece])) + 8 > limit and cur:
                out.append("\n".join(cur + ([re.match(r"\s*`+", opener).group(0)] if opener else [])))
                cur = [opener] if opener else []
            cur.append(piece)
        if line.lstrip().startswith("```"):
            opener = "" if opener else line
    return out + ["\n".join(cur)]


def _squash(text: str) -> str:
    return re.sub(r"[\W_]+", "", text)


def _required(plan: dict) -> List[str]:
    """The words of the plan, in the order the post shows them: title, goal, then per step what it says, requires, does and ends
    with; in a flexible or draft playbook the agreed part first (require, do, ensure, else), then the explanations (say, note)."""
    flexible = plan.get("mode") == "flexible"
    out = [plan.get("title") or "", plan.get("goal") or ""]
    for s in plan["steps"]:
        if flexible:
            if s.get("variants"):
                vs = [x for v in s["variants"].values() for x in ((v or {}).get("do") or "", (v or {}).get("ensure") or "")]
                out += [s.get("require") or ""] + vs + [(s.get("if_not") or {}).get("text") or "", plan_cards.say_of(s), s.get("note") or ""]
            else:
                out += [s.get("require") or "", s.get("do") or "", s.get("done") or "", (s.get("if_not") or {}).get("text") or "",
                        plan_cards.say_of(s), s.get("note") or ""]
        else:
            out += [plan_cards.say_of(s), s.get("require") or "", s.get("do") or "", s.get("done") or "",
                    (s.get("if_not") or {}).get("text") or ""]
    return [_squash(str(x)) for x in out if _squash(str(x))]


def check_whole(plan: dict, posts: List[str]) -> None:
    """Raises PostError unless the posts hold every word of the plan in order and none is over the server's limit: text that was
    cut would be text the person agrees to without having read."""
    for i, p in enumerate(posts, 1):
        if len(p) > form.POST_MAX:
            raise PostError("post %d of the playbook is %d characters, over the limit of %d: nothing is asked, because it would be cut"
                            % (i, len(p), form.POST_MAX))
    have, at = _squash("\n".join(posts)), 0
    for need in _required(plan):
        found = have.find(need, at)
        if found < 0:
            raise PostError("the posts do not hold the playbook whole (%.40s… is missing): nothing is asked, because the person must read "
                            "everything they agree to" % need)
        at = found + len(need)


def text(cfg: dict, name: str, plan: dict, path: str = "") -> List[str]:
    """The markdown posts of a playbook, in order — no word is ever left out: each post is in the form ai-most accepts, under LIMIT
    characters, split at step boundaries (a block longer than a post at its lines, a line longer than a post at its words); no secret
    value is in them; the permanent link (if there is one) is the last line of the last. Raises PostError when the posts would not
    hold the whole plan."""
    links = link_lines(cfg, path, beside(name)) if path else name_links(cfg, name)
    tail = "\n\n" + links[0] if links else ""
    mask = masker(name)
    blocks = ["\n".join(u) for u in units(cfg, name, plan, mask)]
    room = LIMIT - len(tail) - 2
    posts, cur = [], ""
    for b in blocks:
        # conform last: it cuts a text over the server's limit, and it grows a text a little (long lines become items)
        for piece in [form.conform(x) for x in ([b] if len(b) <= room * 0.9 else _split_block(b, int(room * 0.9)))]:
            if cur and len(cur) + len(piece) + 2 > room:
                posts.append(cur)
                cur = ""
            cur = cur + "\n\n" + piece if cur else piece
    posts.append(cur)
    posts[-1] += tail
    check_whole(masked(plan, mask), posts)
    return posts


def card_why(cfg: dict, body: str, links: List[str], limit: int = 300) -> str:
    """The `why` of a card: `body` cut to leave room for the link lines, which end it. Links too long for the card are left out
    (the post has them)."""
    tail = " ".join(links)
    if tail and len(tail) + 40 > limit:
        tail = ""
    return (plan_cards.say(body, limit - len(tail) - (1 if tail else 0)) + (" " + tail if tail else "")).strip()
