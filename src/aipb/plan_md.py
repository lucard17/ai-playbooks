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

def _git(cwd: str, *args: str) -> Optional[str]:
    """The standard output of a read-only git call, stripped; None — it failed, timed out or git is not there."""
    try:
        p = subprocess.run(["git", "-C", cwd] + list(args), capture_output=True, text=True, timeout=GIT_TIMEOUT,
                           env=dict(os.environ, GIT_TERMINAL_PROMPT="0", GIT_OPTIONAL_LOCKS="0"))
    except (OSError, ValueError, subprocess.SubprocessError):
        return None
    return p.stdout.strip() if p.returncode == 0 else None


_URL_FORM = re.compile(r"^(?P<scheme>https?|ssh|git|git\+ssh|ssh\+git)://(?:[^/@]*@)?(?P<host>[^/:@]+)(?::(?P<port>\d*))?/(?P<path>.+)$")
_SCP_FORM = re.compile(r"^(?:[^@/\s:]+@)?(?P<host>[^:/\s@]+):(?!//)(?P<path>[^\s]+)$")


def web_base(remote: str) -> Tuple[str, str]:
    """(host as the web UI is reached, "owner/repo" path) of a git remote URL, or ("", ""): ssh and https forms, the credentials
    and the ssh port stripped, a trailing `.git` and slash gone. A remote that is no web host (a local path, `file://`, a path of one
    segment) gives nothing."""
    remote = (remote or "").strip()
    m = _URL_FORM.match(remote)
    if m:
        host, path = m.group("host"), m.group("path")
        if m.group("scheme") in ("http", "https") and m.group("port"):
            host = "%s:%s" % (host, m.group("port"))  # the port of a web remote is the web server's
    else:
        m = None if remote.startswith(("/", ".", "~")) or "://" in remote else _SCP_FORM.match(remote)
        if not m or re.fullmatch(r"[A-Za-z]", m.group("host")):  # `C:\dir` is a drive
            return "", ""
        host, path = m.group("host"), m.group("path")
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


def web_link(cfg: dict, path: str) -> str:
    """The link to `path` at its last commit in the web UI of the git host, or "" — the file is not in a git repository, is not
    committed, has an uncommitted change, or the repository's `origin` is not a web host."""
    if not path or not os.path.isfile(path):
        return ""
    here = os.path.dirname(os.path.realpath(path))
    real = os.path.join(here, os.path.basename(path))  # the file itself is not followed: a link to it, not to its target
    top = _git(here, "rev-parse", "--show-toplevel")
    if not top:
        return ""
    top = os.path.realpath(top)
    if not real.startswith(top + os.sep):
        return ""
    rel = os.path.relpath(real, top).replace(os.sep, "/")
    if _git(top, "ls-files", "--error-unmatch", "--", rel) is None:  # not tracked: new, or ignored
        return ""
    if _git(top, "status", "--porcelain", "--untracked-files=no", "--", rel) != "":  # staged or unstaged change (None — failed)
        return ""
    sha = _git(top, "log", "-1", "--format=%H", "--", rel)
    if not sha or not re.fullmatch(r"[0-9a-f]{40}", sha):
        return ""
    host, repo = web_base(_git(top, "remote", "get-url", "origin") or "")
    if not host:
        return ""
    quote = lambda s: urllib.parse.quote(s, safe="/")
    blob = "/-/blob/" if style_of(cfg, host) == "gitlab" else "/blob/"
    return "https://%s/%s%s%s/%s" % (host, quote(repo), blob, sha, quote(rel))


def plan_file(name: str) -> str:
    """The plan.md the person agrees to: the concept of a playbook made of a concept and values, else the plan of the store."""
    src = plan_store.source(name)
    return str((src or {}).get("concept") or "") or plan_store.path(name, "plan.md")


def link_lines(cfg: dict, path: str) -> List[str]:
    """The link lines under a post and on a card, in order: the link to the plan file at its commit. The plugin's page link is
    added HERE, beside the file link, and nowhere else."""
    link = web_link(cfg, path)
    return ["%s %s" % (tr(cfg, "md.link"), link)] if link else []


# ── the post ─────────────────────────────────────────────────────────────────────────────────────────────────────────────────────

_CODE = re.compile(r"(?<!`)(`+)(?!`)(.+?)(?<!`)\1(?!`)")
_MARKS = re.compile(r"([\\`*_<>\[\]|#])")


def escape(text: str) -> str:
    """`text` for a markdown line, its words as written: the marks that markdown would read as formatting get a backslash, a code
    span (back-ticks) stays as it is."""
    out, at = [], 0
    for m in _CODE.finditer(text):
        out.append(_MARKS.sub(r"\\\1", text[at:m.start()]))
        out.append(m.group(0))
        at = m.end()
    out.append(_MARKS.sub(r"\\\1", text[at:]))
    return "".join(out)


def _code(text: str) -> str:
    """`text` in an inline code span whose back-ticks are longer than any run inside."""
    run = max([len(m) for m in re.findall(r"`+", text)] or [0])
    tick = "`" * (run + 1)
    return "%s%s%s%s%s" % (tick, " " if text.startswith("`") or text.endswith("`") else "", text,
                           " " if text.startswith("`") or text.endswith("`") else "", tick)


def _cut_line(text: str, limit: int) -> str:
    text = " ".join(text.split())
    return text if len(text) <= limit else text[:limit - 1].rstrip() + "…"


def _field(label: str, value: str) -> List[str]:
    """A field of a step: one line, escaped; a value of several lines goes in a fenced block, as written."""
    value = str(value)
    if "\n" in value.strip() or "\r" in value:
        return ["- **%s:**" % label] + ["  " + x for x in plan_cards.fenced(value.strip("\n")).split("\n")]  # nested in the item
    return ["- **%s:** %s" % (label, escape(" ".join(value.split())))]


def _else(n: dict) -> str:
    return " ".join(x for x in (n.get("kind", ""), str(n["n"]) if n.get("n") else "", str(n["run"]) if n.get("run") else "",
                                "(%s)" % n["text"] if n.get("text") else "") if x)


def step_block(cfg: dict, s: dict) -> List[str]:
    """One step as markdown lines: its name and who, then what it says and requires, does, ends with, and does if it fails."""
    out = ["**%s %s — %s**" % (tr(cfg, "md.step"), plan_cards.name(s), escape(str(s["who"])))]
    say = plan_cards.say_of(s)
    if say:
        out.append("- **%s:** %s" % (tr(cfg, "md.what"), escape(say)))
    if s.get("kind") == "if":
        out += _field(tr(cfg, "md.condition"), s.get("done") or "")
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
    """A function that puts `(secret)` for every value of a secret in a text: a value put into a step's words must not reach a chat."""
    hidden = secrets_of(name)

    def mask(text: str) -> str:
        for v in hidden:
            text = text.replace(v, SECRET)
        return text
    return mask


def values_block(cfg: dict, name: str) -> List[str]:
    values, missing = values_of(name)
    if not values and not missing:
        return []
    rows = ["- %s — %s" % (_code(k), SECRET if plan_autorun.secret(k) else _code(v) if v else tr(cfg, "md.empty")) for k, v in sorted(values.items())]
    rows += ["- %s — %s" % (_code(k), tr(cfg, "md.unset")) for k in missing]
    return ["**%s**" % tr(cfg, "md.values")] + rows


def head(cfg: dict, name: str, plan: dict) -> List[str]:
    title = " ".join(str(plan.get("title") or "").split())
    first = "**%s %s — %%s**" % (tr(cfg, "md.playbook"), _code(name))
    room = form.FIRST_MAX - 20 - len(first % "")
    out = [first % escape(_cut_line(title, max(20, room)))]
    goal = " ".join(str(plan.get("goal") or "").split())
    if goal:
        out += ["", "**%s:** %s" % (tr(cfg, "md.goal"), escape(goal))]
    return out


def units(cfg: dict, name: str, plan: dict) -> List[List[str]]:
    """The post as units that the cut keeps or drops whole: the head, the values, then each step."""
    out = [head(cfg, name, plan)]
    vals = values_block(cfg, name)
    if vals:
        out.append(vals)
    out += [step_block(cfg, s) for s in plan["steps"]]
    return out


def cut_tail(cfg: dict, links: List[str]) -> List[str]:
    """The last lines of a post that was cut: the rest is in the full plan, with its link, or the word that the path is not shown."""
    if links:
        return ["", "%s %s" % (tr(cfg, "md.cut_link"), links[0].rsplit(" ", 1)[-1])]
    return ["", tr(cfg, "md.cut_nolink")]


def text(cfg: dict, name: str, plan: dict, path: str = "") -> str:
    """The markdown post of a playbook: in the form ai-most accepts, under LIMIT characters (cut at a step boundary), no secret
    value in it, the permanent link (if there is one) as its last line."""
    mask = masker(name)
    links = link_lines(cfg, path or plan_file(name))
    blocks = [form.conform("\n".join(mask(x) for x in u)) for u in units(cfg, name, plan)]
    tail = ["", links[0]] if links else []
    whole = "\n\n".join(blocks)
    if len(whole) + len("\n".join(tail)) + 2 <= LIMIT:
        return whole + "\n" + "\n".join(tail) if tail else whole
    cut = cut_tail(cfg, links)
    room = LIMIT - len("\n".join(cut)) - 2
    kept, size = [], 0
    for b in blocks:
        if size + len(b) + 2 > room and kept:
            break
        kept.append(b)
        size += len(b) + 2
    return "\n\n".join(kept) + "\n" + "\n".join(cut)


def card_why(cfg: dict, body: str, links: List[str], limit: int = 300) -> str:
    """The `why` of a card: `body` cut to leave room for the link lines, which end it. Links too long for the card are left out
    (the post has them)."""
    tail = " ".join(links)
    if tail and len(tail) + 40 > limit:
        tail = ""
    return (plan_cards.say(body, limit - len(tail) - (1 if tail else 0)) + (" " + tail if tail else "")).strip()
