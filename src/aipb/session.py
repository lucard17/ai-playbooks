"""The calling session's name, without asking anything but the transcript.

The name of a session is first the ai-most role name (`bridge.own_name`); this is the fallback when `aimost` is not
installed: the last custom-title record of the session's transcript (`/rename`, `claude -n`) — adapted from
ai-most-agents' `claude.py` (MIT, same author). `$AIPB_PROJECTS` replaces ~/.claude/projects (tests).
"""

from __future__ import annotations

import glob
import json
import os
from typing import Optional


def projects_dir() -> str:
    return os.environ.get("AIPB_PROJECTS") or os.path.join(
        os.environ.get("CLAUDE_CONFIG_DIR") or os.path.expanduser("~/.claude"), "projects")


def transcript(sid: str) -> Optional[str]:
    hits = sorted(glob.glob(os.path.join(projects_dir(), "*", sid + ".jsonl")))
    return hits[0] if hits else None


def title(sid: str) -> str:
    path = transcript(sid)
    out = ""
    if not path:
        return out
    try:
        with open(path, encoding="utf-8", errors="replace") as f:
            for line in f:
                try:
                    rec = json.loads(line)
                except ValueError:
                    continue
                if rec.get("type") == "custom-title" and rec.get("customTitle"):
                    out = rec["customTitle"]
    except OSError:
        pass
    return out


def bare_name_taken(root: str, name: str = "playbook") -> bool:
    """A project or user command/skill of the same name owns the bare `/<name>` (Claude Code gives the bare name to it,
    the plugin's one is `/ai-playbooks:<name>`): then only the prefixed form is the plugin's. Copied from ai-most-agents'
    `session_config.py` (MIT, same author)."""
    for base in (os.path.join(root, ".claude"), os.path.expanduser("~/.claude")):
        if os.path.isfile(os.path.join(base, "commands", name + ".md")) or os.path.isdir(
                os.path.join(base, "skills", name)):
            return True
    return False
