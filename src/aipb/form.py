"""The form of a chat post. ai-most refuses a post that is not in form (first line over 200 characters, a paragraph, a field or a
list item over 350, a long post with no list or field, a digest read as a login); a refused plan post is lost — the person is
never told. `conform` puts any text in form before it goes out, so no plan text, however long, makes a post that is refused.
The limits are ai-most's (`aimost/markup.py`, 0.2.6); the tests run its rules."""

from __future__ import annotations

import re
from typing import List

FIRST_MAX = 200
PARA_MAX = 350
FLAT_MAX = 500
POST_MAX = 15000  # Mattermost refuses a post over 16383 characters
_STRUCT = re.compile(r"^\s*(?:[-*+]\s|\d+[.)]\s|\*\*|#{1,6}\s|\|)")
_FENCE = re.compile(r"^\s*```")
_DIGEST = re.compile(r"@([0-9a-f]{8})\b")  # `@3fa2b1c9` is a digest, but ai-most reads an at-sign word as a login


def _cut(text: str, limit: int) -> str:
    return text if len(text) <= limit else text[:limit - 1].rstrip() + "…"


def _pieces(text: str, limit: int) -> List[str]:
    """`text` as pieces of at most `limit` characters, broken at the last sentence end or space."""
    out: List[str] = []
    t = " ".join(text.split())
    while len(t) > limit:
        k = max(t.rfind(". ", 0, limit), t.rfind("; ", 0, limit), t.rfind(", ", 0, limit))
        k = k + 1 if k > limit // 3 else t.rfind(" ", 0, limit)
        if k <= 0:
            k = limit
        out.append(t[:k].rstrip())
        t = t[k:].lstrip()
    if t:
        out.append(t)
    return out


def conform(text: str) -> str:
    """The same words in the form ai-most accepts."""
    text = _DIGEST.sub(r"\1", text or "")
    lines = text.splitlines()
    out: List[str] = []
    run: List[str] = []
    fence = False

    def flush() -> None:
        if run:
            ps = _pieces(" ".join(run), PARA_MAX - 10)
            for j, x in enumerate(ps):
                out.extend(([""] if j else []) + [x])  # a blank line ends a paragraph: pieces on lines of their own would join again
            run.clear()

    for line in lines:
        if _FENCE.match(line):
            flush()
            fence = not fence
            out.append(line)
        elif fence or line.lstrip().startswith(">"):
            out.append(line)
        elif not line.strip():
            flush()
            out.append("")
        elif _STRUCT.match(line):
            flush()
            out.append(_cut(" ".join(line.split()), PARA_MAX - 10))
        else:
            run.append(line.strip())
    flush()
    # the first line: the point in one sentence; what does not fit goes below it
    for i, x in enumerate(out):
        if x.strip():
            if len(x.strip()) > FIRST_MAX - 5 and not _STRUCT.match(x):
                head = _pieces(x, FIRST_MAX - 10)
                out[i:i + 1] = [head[0]] + [y for h in head[1:] for y in ("", h)]
            elif len(x.strip()) > FIRST_MAX - 5:
                out[i] = _cut(x.strip(), FIRST_MAX - 10)
            break
    # a long post with no list, field or heading is refused: the pieces after the first line become list items
    body = [x for x in out if x.strip()]
    if len(" ".join(x.strip() for x in body)) > FLAT_MAX and not any(_STRUCT.match(x) for x in body):
        first = True
        for i, x in enumerate(out):
            if not x.strip():
                continue
            if first:
                first = False
                continue
            out[i] = "- " + x.strip()
    res = "\n".join(out)
    return res if len(res) <= POST_MAX else res[:POST_MAX - 1].rsplit("\n", 1)[0] + "\n…"
