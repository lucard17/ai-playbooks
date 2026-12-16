"""The form of a chat post. ai-most refuses a post that is not in form (first line over 200 characters, a paragraph, a field or
a list item over 350, a long post with no list, field or heading); a refused plan post is lost and the person is never told.
`conform` returns a post that is in form unchanged and reflows one that is not, so no plan text, however long, makes a post
that is refused — and no word of it is dropped. Fenced blocks and quotes are never touched (ai-most does not measure them).
The limits and `problem` are ai-most's (`aimost/markup.py`, 0.2.6); `tests/test_form.py` holds them to the real copy.
"""

from __future__ import annotations

import re
from typing import List, Optional

FIRST_MAX = 200
PARA_MAX = 350
FLAT_MAX = 500
POST_MAX = 15000  # Mattermost refuses a post over 16383 characters
SAFE = PARA_MAX - 20   # a piece we cut stays well under the limit (the guard measures after links and addresses are stripped)
FIRST = FIRST_MAX - 20
STRUCT = re.compile(r"^\s*(?:[-*+]\s|\d+[.)]\s|\*\*|#{1,6}\s|\|)")
TABLE_ROW = re.compile(r"^\s*\|")
MENTIONS_ONLY = re.compile(r"^\s*(?:@[\w.-]+[\s,]*)+$")
LINK_LINE = re.compile(r"^\s*https?://\S+\s*$")  # a line that is only a link (the last line of a notice: plan_links.add) stays a line of its own
HINT = ("the form of a post: the first line — the point in one sentence; then fields in **bold:**, each on its own line; "
        "lists — as `- ` items; a paragraph — up to three lines. A quote or a log — --plain")


def _clean(text: str) -> List[str]:
    out, fence = [], False
    for line in (text or "").splitlines():
        if line.lstrip().startswith("```"):
            fence = not fence
            continue
        if fence or line.lstrip().startswith(">"):
            continue
        line = re.sub(r"\[([^\]]*)\]\([^)]*\)", r"\1", line)      # [text](address) → text
        line = re.sub(r"https?://\S+", "", line)
        out.append(line.rstrip())
    return out


def problem(text: str) -> Optional[str]:
    """Why the text is not in form — a line with the hint, or None."""
    lines = _clean(text)
    body = [x for x in lines if x.strip()]
    if not body:
        return None
    first = next((x for x in body if not MENTIONS_ONLY.match(x)), "")
    if len(first.strip()) > FIRST_MAX:
        return (f"the first line is {len(first.strip())} characters (limit {FIRST_MAX}): the point in one sentence, the "
                "details below. " + HINT)
    run: List[str] = []
    worst = 0
    for x in lines + [""]:
        if x.strip() and not STRUCT.match(x):
            run.append(x.strip())
            continue
        worst = max(worst, len(" ".join(run)))
        run = []
    # a field line and a list item too: "**What:** …; **not:** …" at 600. A table row is not: a cell does not break into
    # lines, several values in it go with <br>
    longest = max([len(x.strip()) for x in body if not TABLE_ROW.match(x)] or [0])
    if longest > PARA_MAX and longest >= worst:
        return f"a line of {longest} characters (limit {PARA_MAX}) — each field and item on its own line. " + HINT
    if worst > PARA_MAX:
        return f"a paragraph of {worst} characters (limit {PARA_MAX}) — split it. " + HINT
    total = len(" ".join(x.strip() for x in body))
    if total > FLAT_MAX and not any(STRUCT.match(x) for x in body):
        return f"a post of {total} characters without a single field, list or heading. " + HINT
    return None


_FENCE = re.compile(r"^\s*```")
_TOKEN = re.compile(r"\[[^\]]*\]\([^)]*\)|\S+")  # a markdown link is one token: it is never broken at the spaces of its text
# `@3fa2b1c9` is a digest (the first eight hex characters), but ai-most reads an at-sign word as a login: only a bare one outside code
_DIGEST = re.compile(r"(?<![\w@./+-])@([0-9a-f]{8})(?![\w.-])")


def _pieces(text: str, limit: int) -> List[str]:
    """`text` as pieces of at most `limit` characters (after the guard strips links and addresses), broken at a space and never
    inside a markdown link; every word is kept."""
    out: List[str] = []
    cur = ""
    for tok in _TOKEN.findall(text):
        if cur and len(_clean(cur + " " + tok)[0].strip() if _clean(cur + " " + tok) else "") > limit:
            out.append(cur)
            cur = tok
        else:
            cur = (cur + " " + tok) if cur else tok
    if cur:
        out.append(cur)
    return out


def _strip_digests(text: str) -> str:
    out, fence = [], False
    for line in text.splitlines():
        if _FENCE.match(line):
            fence = not fence
        out.append(line if fence or line.lstrip().startswith(">") else
                   "".join(p if i % 2 else _DIGEST.sub(r"\1", p) for i, p in enumerate(re.split(r"(`[^`]*`)", line))))
    return "\n".join(out)


def _skipped(lines: List[str]) -> List[bool]:
    """Which lines the guard does not measure: a fence, what is inside it, a quote."""
    out, fence = [], False
    for x in lines:
        if _FENCE.match(x):
            fence = not fence
            out.append(True)
        else:
            out.append(fence or x.lstrip().startswith(">"))
    return out


def _isolate(lines: List[str]) -> List[str]:
    """A blank line between text and a fence or a quote: the guard drops those lines, and the paragraphs on both sides would join."""
    skip = _skipped(lines)
    res: List[str] = []
    for i, x in enumerate(lines):
        if i and skip[i] != skip[i - 1] and x.strip() and lines[i - 1].strip():
            res.append("")
        res.append(x)
    return res


def conform(text: str) -> str:
    """The same words in the form ai-most accepts; a post already in form is returned as it is."""
    text = (text or "").replace("\r\n", "\n")
    if problem(text) is None and len(text) <= POST_MAX:
        return text
    text = _strip_digests(text)
    out: List[str] = []
    run: List[str] = []
    fence = False

    def flush() -> None:
        if run:
            for j, x in enumerate(_pieces(" ".join(run), SAFE)):
                out.extend(([""] if j else []) + [x])  # a blank line ends a paragraph: pieces on lines of their own would join again
            run.clear()

    def item(line: str) -> None:
        """A list item, a field or a heading: too long, it goes on as further items — nothing is cut."""
        marker = re.match(r"^\s*(?:[-*+]\s|\d+[.)]\s|#{1,6}\s)?", line).group(0)
        rest = _pieces(line[len(marker):].strip(), SAFE - len(marker.strip()) - 1) or [""]
        out.append((marker.strip() + " " + rest[0]) if marker.strip() else rest[0])
        for x in rest[1:]:
            out.append("- " + x)

    for line in text.split("\n"):
        if _FENCE.match(line):
            flush()
            fence = not fence
            out.append(line)
        elif fence or line.lstrip().startswith(">"):
            flush() if not fence else None
            out.append(line)
        elif not line.strip():
            flush()
            out.append("")
        elif LINK_LINE.match(line):
            flush()
            if out and out[-1].strip():
                out.append("")
            out.append(line.strip())
        elif STRUCT.match(line) and not TABLE_ROW.match(line):
            flush()
            item(line.strip())
        elif TABLE_ROW.match(line):
            flush()
            out.append(line.rstrip())
        else:
            run.append(line.strip())
    flush()
    out = _isolate(out)
    # the first line is the first one the guard measures (not a quote, not inside a fence): the point in one sentence
    fence = False
    for i, x in enumerate(out):
        if _FENCE.match(x):
            fence = not fence
            continue
        if fence or x.lstrip().startswith(">") or not x.strip():
            continue
        if len(_clean(x)[0].strip() if _clean(x) else "") > FIRST_MAX - 5 and not STRUCT.match(x):
            head = _pieces(x, FIRST)
            out[i:i + 1] = [head[0]] + [y for h in head[1:] for y in ("", h)]
        break
    # a post over the server's limit is cut at a line, a fence left open is closed (the words after it are the only ones lost, and the
    # tail says so)
    if len("\n".join(out)) > POST_MAX:
        n, size = 0, 0
        while n < len(out) and size + len(out[n]) + 1 <= POST_MAX - 20:
            size += len(out[n]) + 1
            n += 1
        out = out[:n]
        if "\n".join(out).count("```") % 2:
            out.append("```")
        out += ["", "…"]
    # a long post with no list, field or heading is refused: the paragraphs after the first become list items
    body = [x for x in _clean("\n".join(out)) if x.strip()]
    if len(" ".join(x.strip() for x in body)) > FLAT_MAX and not any(STRUCT.match(x) for x in body):
        first, fence = True, False
        for i, x in enumerate(out):
            if _FENCE.match(x):
                fence = not fence
                continue
            if fence or not x.strip() or x.lstrip().startswith(">") or LINK_LINE.match(x):
                continue
            if first:
                first = False
                continue
            out[i] = "- " + x.strip()
    return "\n".join(out)
