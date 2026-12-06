"""One-time copy of the playbooks from where ai-most-agents kept them.

Before this tool, playbooks lived in `$AIA_DATA_DIR/playbooks` (default `~/.local/state/ai-most-agents/playbooks`).
On the first touch of the store, if that directory exists and ours has no playbooks, it is COPIED (journals, source
files, locks — byte for byte; the old directory is never moved, changed or deleted) and a marker is written so the
question is not asked again. Copy first into a sibling directory and rename, so an interrupted copy leaves nothing half-done.
"""

from __future__ import annotations

import glob
import json
import os
import shutil
import time

from . import state

MARKER = ".migrated-from-ai-most-agents"


def legacy_playbooks() -> str:
    """Where the old tool kept them; $AIPB_LEGACY_DATA replaces the old data directory (tests, "-" = none). Before its
    own rename to playbooks the old tool called the directory `plans`: that one is taken when `playbooks` is absent."""
    v = os.environ.get("AIPB_LEGACY_DATA")
    if v == "-":
        return ""
    base = v or os.environ.get("AIA_DATA_DIR") or os.path.join(
        os.environ.get("XDG_STATE_HOME") or os.path.expanduser("~/.local/state"), "ai-most-agents")
    new, old = os.path.join(base, "playbooks"), os.path.join(base, "plans")
    return old if not os.path.isdir(new) and os.path.isdir(old) else new


def _empty(path: str) -> bool:
    try:
        return not os.listdir(path)
    except OSError:
        return True


def _drop_stale(new: str) -> None:
    """A half-made copy left by a process that died: its directory is removed (a live one is left alone)."""
    for d in glob.glob(new + ".migrating-*"):
        try:
            pid = int(d.rsplit("-", 1)[1])
            os.kill(pid, 0)
        except ProcessLookupError:
            shutil.rmtree(d, ignore_errors=True)
        except (ValueError, OSError):
            pass


def once() -> str:
    """Run the migration if it has not run: returns "copied" | "skipped" | "none" | "" (already done)."""
    base = state.data_dir()
    marker = os.path.join(base, MARKER)
    if os.path.exists(marker):
        return ""
    old, new = legacy_playbooks(), os.path.join(base, "playbooks")
    result, n = "none", 0
    if old and os.path.isdir(old):
        if not _empty(new):
            result = "skipped"  # ours has playbooks: the old ones are not merged in
        else:
            _drop_stale(new)
            tmp = "%s.migrating-%d" % (new, os.getpid())
            try:
                shutil.copytree(old, tmp, symlinks=True)
                n = sum(1 for e in os.listdir(tmp) if os.path.isdir(os.path.join(tmp, e)))
                if os.path.isdir(new):
                    os.rmdir(new)  # an empty one made by an earlier touch
                os.rename(tmp, new)
                result = "copied"
            except OSError as e:
                shutil.rmtree(tmp, ignore_errors=True)
                if not _empty(new):  # another process finished first: its copy stands, and it writes the marker
                    state.log("playbook", "migration from %s: already migrated by another process" % old)
                    return ""
                state.log("playbook", "migration from %s failed: %r — will try again" % (old, e))
                return "failed"
    try:
        with open(marker, "w", encoding="utf-8") as f:
            json.dump({"from": old, "result": result, "playbooks": n, "t": time.strftime("%Y-%m-%dT%H:%M:%S%z")}, f)
    except OSError:
        pass
    if result != "none":
        state.log("playbook", "migration from %s: %s (%d playbooks; the old directory is untouched)" % (old, result, n))
    return result
