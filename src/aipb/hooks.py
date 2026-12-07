"""Claude Code hook: `aipb hook prompt` with the hook JSON on stdin (UserPromptSubmit).

The person's `/playbook agree <name> […]` and `/playbook autorun <concept> [off]` are applied here, from the person's own prompt — a session cannot type it for
them. The answer goes back as `additionalContext`; the skill tells the session to relay it. Never fails the prompt.
"""

from __future__ import annotations

import json
import sys

from . import plan, state


def _emit(event: str, text: str) -> None:
    print(json.dumps({"hookSpecificOutput": {"hookEventName": event, "additionalContext": text}}))


def prompt(data: dict) -> None:
    text = plan.handle_prompt(data)
    if text:
        _emit("UserPromptSubmit", text)


def main(argv: list) -> int:
    try:
        data = json.loads(sys.stdin.read() or "{}")
    except ValueError:
        data = {}
    fn = {"prompt": prompt}.get(argv[0] if argv else "")
    if fn:
        try:
            fn(data if isinstance(data, dict) else {})
        except Exception as e:  # a hook never fails the session
            state.log("hooks", "%s: %r" % (argv[0], e))
    return 0
