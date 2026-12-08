r"""`re` and string helpers whose idea of a letter, a digit and white space is ASCII only.

The plan text is read twice — by this tool and by the Mattermost plugin's Go code — and the two must read the same plan from the
same bytes. Python's own `\s`, `\d`, `str.strip` and `int` know non-ASCII white space (a no-break space, `\x1f`) and digits
(Arabic-Indic); Go's do not. A module that parses a plan text imports this one as `re` and uses `strip`, `lower` and `to_int`.
"""

import re as _re

I, M, S = _re.I, _re.M, _re.S
escape = _re.escape
Match = _re.Match
WHITE = " \t\n\r\f\v"
_UPPER = {c: c + 32 for c in range(ord("A"), ord("Z") + 1)}
_INT = _re.compile(r"[+-]?[0-9]+")


def compile(pattern, flags=0):
    return _re.compile(pattern, flags | _re.ASCII)


def match(pattern, string, flags=0):
    return _re.match(pattern, string, flags | _re.ASCII)


def search(pattern, string, flags=0):
    return _re.search(pattern, string, flags | _re.ASCII)


def sub(pattern, repl, string, count=0, flags=0):
    return _re.sub(pattern, repl, string, count=count, flags=flags | _re.ASCII)


def split(pattern, string, maxsplit=0, flags=0):
    return _re.split(pattern, string, maxsplit=maxsplit, flags=flags | _re.ASCII)


def finditer(pattern, string, flags=0):
    return _re.finditer(pattern, string, flags | _re.ASCII)


def strip(s: str) -> str:
    return s.strip(WHITE)


def lstrip(s: str) -> str:
    return s.lstrip(WHITE)


def lower(s: str) -> str:
    """Lower case for A-Z only."""
    return s.translate(_UPPER)


def to_int(s: str) -> int:
    """`int` for an optional sign and ASCII digits that fit 64 bits — nothing else (not `1_0`, not `٣`); ValueError otherwise."""
    if not _INT.fullmatch(s) or not -(2 ** 63) <= int(s) < 2 ** 63:
        raise ValueError("not an integer: %r" % s)
    return int(s)
