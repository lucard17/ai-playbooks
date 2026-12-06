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
        if any(a in ("--bg", "bg-spare", "--bg-spare") for a in args[1:]):
            return True
    return False
