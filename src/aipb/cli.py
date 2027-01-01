"""aipb — agreed playbooks for agent sessions: one agreement by the person, then the steps run without questions.

  aipb playbook new|case|run|check|show|verify|ls|start|done|fail|take|stop|wait|skip|decide|choose|ask|autorun-ask|grant-ask|grants|watch|thread|render|contract|concepts|set-value|relocate|share|adopt|pause|archive|cancel|draft   (`aipb playbook` lists them)
  aipb hook prompt                  the Claude Code UserPromptSubmit hook: the person's `/playbook agree …` and `/playbook autorun …` (JSON on stdin)
  aipb migrate                      copy the playbooks of ai-most-agents here once (also done at the first use)
  aipb --version

Delivery, chat posts and the person's buttons go through the ai-most CLI (`aimost`) — nothing else is called.
"""

from __future__ import annotations

import sys

from . import __version__


def main(argv=None) -> int:
    argv = sys.argv[1:] if argv is None else argv
    if not argv or argv[0] in ("-h", "--help", "help"):
        print(__doc__.strip())
        return 0 if argv else 2
    if argv[0] in ("--version", "version"):
        print("aipb " + __version__)
        return 0
    if argv[0] == "playbook":
        from . import plan
        return plan.main(argv[1:])
    if argv[0] == "hook":
        from . import hooks
        return hooks.main(argv[1:])
    if argv[0] == "migrate":
        from . import migrate
        print("aipb: migration: " + (migrate.once() or "already done"))
        return 0
    print("aipb: unknown command %r\n\n%s" % (argv[0], __doc__.strip()), file=sys.stderr)
    return 2
