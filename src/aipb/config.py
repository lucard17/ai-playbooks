"""Configuration: built-in defaults <- the old ai-most-agents file's `playbook.*` <- user file <- project file.

User file:    $AIPB_CONFIG_HOME/config.json, default ($XDG_CONFIG_HOME or ~/.config)/ai-playbooks/config.json
Project file: <project root>/.claude/ai-playbooks.json
Project root: $CLAUDE_PROJECT_DIR, else the git top level of the current directory, else the current directory.

The old file (`~/.config/ai-most-agents/config.json`, where playbooks lived before this tool existed) is only *read*, and
only its `playbook` section, as defaults — never written, never imported as code. Its `bridge: false` is left out: that
key meant "use panes instead of the chat", and there are no panes here.
"""

from __future__ import annotations

import copy
import json
import os
import subprocess

DEFAULTS = {
    "playbook": {
        "people": [],
        "step_within": "4h",
        "remind_after": 3600,  # seconds an unanswered card waits before `watch` reminds the thread (and between reminders)
        "owner": "",  # the terminal's login for `/playbook agree` (default: the one person of `people`)
        "bridge": True,
        "bot": "ai-playbooks",  # the ai-most role that posts when no session speaks (the timer, the prompt hook)
        "web_url_style": "",  # "github" or "gitlab": the form of the link to the plan file at its commit; "" — by the host's name
        "root": "",  # the folder of the plans and cases: files under it are registered relative to it (`aipb playbook relocate` moves one)
        "lang": "en",  # the language of the fixed phrases put into chat for people: "en" or "ru"
        "check_words": ["green", "merged", "deployed", "enabled", "passes", "returns", "exists", "\"ok\" from"],
    },
}


def _merge(base: dict, over: dict) -> dict:
    out = copy.deepcopy(base)
    for k, v in (over or {}).items():
        if isinstance(v, dict) and isinstance(out.get(k), dict):
            out[k] = _merge(out[k], v)
        else:
            out[k] = copy.deepcopy(v)
    return out


def project_root(cwd: str | None = None) -> str:
    env = os.environ.get("CLAUDE_PROJECT_DIR")
    if env:
        return env
    cwd = cwd or os.getcwd()
    try:
        top = subprocess.run(["git", "-C", cwd, "rev-parse", "--show-toplevel"], capture_output=True, text=True,
                             timeout=5).stdout.strip()
        if top:
            return top
    except (OSError, subprocess.SubprocessError):
        pass
    return cwd


def config_home() -> str:
    return os.environ.get("AIPB_CONFIG_HOME") or os.path.join(
        os.environ.get("XDG_CONFIG_HOME") or os.path.expanduser("~/.config"), "ai-playbooks")


def owner_hint() -> str:
    """Where `playbook.owner` is set, for a refusal that asks for it: the key, its section and the real file."""
    return ('set the key "owner" in the "playbook" section of %s (or of the project file .claude/ai-playbooks.json), '
            'e.g. {"playbook": {"owner": "<your chat login>"}}' % os.path.join(config_home(), "config.json"))


def legacy_file() -> str:
    """The old config file of ai-most-agents (read only); $AIPB_LEGACY_CONFIG replaces it (tests, "-" = none)."""
    v = os.environ.get("AIPB_LEGACY_CONFIG")
    if v:
        return "" if v == "-" else v
    return os.path.join(os.environ.get("AIA_CONFIG_HOME") or os.path.join(
        os.environ.get("XDG_CONFIG_HOME") or os.path.expanduser("~/.config"), "ai-most-agents"), "config.json")


def _read(path: str) -> dict:
    try:
        with open(path, encoding="utf-8") as f:
            data = json.load(f)
        return data if isinstance(data, dict) else {}
    except (OSError, ValueError):
        return {}


def legacy_playbook() -> dict:
    """`playbook.*` of the old file, as defaults for keys the new files lack."""
    old = _read(legacy_file()) if legacy_file() else {}
    sec = old.get("playbook")
    if not isinstance(sec, dict):
        return {}
    return {k: v for k, v in sec.items() if k != "bridge"}


def load(root: str | None = None) -> dict:
    root = root or project_root()
    cfg = _merge(DEFAULTS, {"playbook": legacy_playbook()})
    cfg = _merge(cfg, _read(os.path.join(config_home(), "config.json")))
    cfg = _merge(cfg, _read(os.path.join(root, ".claude", "ai-playbooks.json")))
    cfg["_root"] = root
    return cfg


def user_playbook() -> dict:
    """`playbook.*` as the USER's files set it (the old file of ai-most-agents as defaults, then `<config home>/config.json`), no
    project file: a key that every session and the timer must read alike (`playbook.root`) comes from here only."""
    sec = _read(os.path.join(config_home(), "config.json")).get("playbook")
    return dict(legacy_playbook(), **(sec if isinstance(sec, dict) else {}))


def expand(path: str, root: str) -> str:
    """`~`, `{project}` and `{data}` (the tool's durable per-user dir) expanded; relative paths are relative to the
    project root."""
    if "{data}" in path:
        from . import state
        path = path.replace("{data}", state.data_dir())
    path = os.path.expanduser(path.replace("{project}", root))
    return path if os.path.isabs(path) else os.path.join(root, path)
