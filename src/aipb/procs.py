"""The few /proc readings the playbook needs: which `claude` process runs this one, with which `--agent`, and whether it
runs in the background.

Adapted from ai-most-agents' `procs.py` (MIT, same author), cut to what playbooks use. `$AIPB_PROC` replaces /proc
(tests). Where /proc is absent every helper returns "unknown" (None / empty).
"""

from __future__ import annotations

import os
from typing import List, Optional


def root() -> str:
    return os.environ.get("AIPB_PROC") or "/proc"


def _read(pid: int, name: str) -> Optional[bytes]:
    try:
        with open(os.path.join(root(), str(pid), name), "rb") as f:
            return f.read()
    except OSError:
        return None


def parent(pid: int) -> Optional[int]:
    data = _read(pid, "status")
    if data:
        for line in data.decode("utf-8", "replace").splitlines():
            if line.startswith("PPid:"):
                try:
                    return int(line.split()[1])
                except (IndexError, ValueError):
                    return None
    stat = _read(pid, "stat")
    if stat:
        s = stat.decode("utf-8", "replace")
        try:
            return int(s[s.rindex(")") + 2:].split()[1])
        except (ValueError, IndexError):
            return None
    return None


def cmdline(pid: int) -> List[str]:
    data = _read(pid, "cmdline")
    return [a.decode("utf-8", "replace") for a in data.split(b"\0")[:-1]] if data else []


def ancestors(pid: int, depth: int = 12):
    p = pid
    for _ in range(depth):
        p = parent(p)
        if not p or p < 1:
            return
        yield p


def is_claude(pid: int) -> bool:
    args = cmdline(pid)
    # `claude.exe daemon run` is the background daemon, not a session
    return bool(args) and os.path.basename(args[0]) in ("claude", "claude.exe") and args[1:2] != ["daemon"]


def claude_ancestor(pid: Optional[int] = None) -> Optional[int]:
    """Nearest ancestor that is a `claude` process."""
    for p in ancestors(pid or os.getpid()):
        if is_claude(p):
            return p
    return None


def in_background(pid: Optional[int] = None) -> bool:
    """The calling Claude session runs in the background (claude --bg / its spare process)."""
    for p in ancestors(pid or os.getpid(), 10):
        args = cmdline(p)
        if flags(args)["bg"] or "bg-spare" in args[1:]:
            return True
    return False


# long flags that take a value (`--flag value` or `--flag=value`) and short ones that may end a cluster with one
_LONG_VALUE = ("--agent", "--name", "--resume")
_SHORT_VALUE = ("n", "r")


def flags(args: List[str]) -> dict:
    """What matters of a `claude` command line (args[0] is the program): `agent` (the `--agent` role or ""), `print`, `bg`,
    `cont` (--continue / -c), `resume` (None — not resumed; else the name or id given, "" for a bare flag) and `name`
    (-n / --name). Both `--flag=value` and `--flag value` are read, and combined short flags (`-cp`, `-pr x`). A value
    taken by a flag is not read as a flag. Reading errs toward finding a flag: a value that looks like one of ours (the
    argument of `--append-system-prompt`, say) counts as the flag — the callers refuse on it, never allow."""
    out = {"agent": "", "print": False, "bg": False, "cont": False, "resume": None, "name": ""}
    rest = list(args[1:])
    i = 0
    while i < len(rest):
        a = rest[i]
        i += 1
        if a == "--":
            break
        if a.startswith("--"):
            key, eq, val = a.partition("=")
            if key in _LONG_VALUE:
                if not eq and i < len(rest) and (key != "--resume" or not rest[i].startswith("-")):
                    val = rest[i]
                    i += 1
                if key == "--agent":
                    out["agent"] = val
                elif key == "--name":
                    out["name"] = val
                else:
                    out["resume"] = val
            elif key == "--print":
                out["print"] = True
            elif key in ("--bg", "--bg-spare"):
                out["bg"] = True
            elif key == "--continue":
                out["cont"] = True
        elif a.startswith("-") and len(a) > 1 and a[1:].isalpha():
            for j, ch in enumerate(a[1:]):
                last = j == len(a) - 2
                if ch == "p":
                    out["print"] = True
                elif ch == "c":
                    out["cont"] = True
                elif ch in _SHORT_VALUE:
                    val = ""
                    if last and i < len(rest) and (ch == "n" or not rest[i].startswith("-")):
                        val = rest[i]
                        i += 1
                    if ch == "n":
                        out["name"] = val
                    else:
                        out["resume"] = val
    return out
