"""Plugin state and logs: $AIPB_STATE_DIR, else $XDG_RUNTIME_DIR/ai-playbooks, else ~/.local/state/ai-playbooks.

Adapted from ai-most-agents' `state.py` (MIT, same author): same layout under this tool's own names.
Runtime dir is preferred: logs and "not delivered" marks are meaningless after a reboot. Directories are mode 0700.
"""

from __future__ import annotations

import os
import time


def state_home() -> str:
    """The durable base: $XDG_STATE_HOME/ai-playbooks, else ~/.local/state/ai-playbooks."""
    return os.path.join(os.environ.get("XDG_STATE_HOME") or os.path.expanduser("~/.local/state"), "ai-playbooks")


def state_dir(*parts: str) -> str:
    base = os.environ.get("AIPB_STATE_DIR")
    if not base:
        rt = os.environ.get("XDG_RUNTIME_DIR")
        base = os.path.join(rt, "ai-playbooks") if rt and os.path.isdir(rt) else state_home()
    path = os.path.join(base, *parts)
    os.makedirs(path, mode=0o700, exist_ok=True)
    return path


def data_dir(*parts: str) -> str:
    """Durable per-user data that must survive a reboot (the playbooks): $AIPB_DATA_DIR, else the state home. Never the
    runtime dir."""
    base = os.environ.get("AIPB_DATA_DIR") or state_home()
    path = os.path.join(base, *parts)
    os.makedirs(path, mode=0o700, exist_ok=True)
    return path


def now() -> float:
    v = os.environ.get("AIPB_NOW")
    return float(v) if v else time.time()


def log(component: str, msg: str) -> None:
    try:
        with open(os.path.join(state_dir(), component + ".log"), "a", encoding="utf-8") as f:
            f.write("%s %s\n" % (time.strftime("%Y-%m-%d %H:%M:%S"), msg))
    except OSError:
        pass
