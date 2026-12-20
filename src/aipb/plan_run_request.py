"""`aipb playbook run <playbook> [NAME=value …] [--values-json <file>|-] --thread <id|link> [--on <n> --since <dur> --seen <dur>] [--json]`:
ask the plugin for a run of a shared playbook with the values given here, no case folder in a repository, into the thread its starter
named. A playbook with a `start:` block names its start condition: `--on` its number, `--since` how long it has held, `--seen` how long
ago it was seen. The plugin decides (who may ask, the bounds, the limit, the agreement, the start conditions) and its refusal is printed
as it said it; nothing is written to this machine.
"""

from __future__ import annotations

import sys
from typing import Dict, List, Optional

from . import plan_autorun, plan_case, plan_request, plan_share, plan_store

USAGE = "usage: aipb playbook run <playbook> [NAME=value …] [--values-json <file>|-] --thread <id|link> [--on <n> --since <dur> --seen <dur>] [--json]"


def _fail(msg: str, code: int = 1) -> int:
    print("aipb playbook: " + msg, file=sys.stderr)
    return code


def main(cfg: dict, args: List[str], values_json: str, as_json: bool, thread: str = "", start: Optional[dict] = None) -> int:
    pos = [a for a in args if not plan_case.ARG.match(a)]
    if len(pos) != 1:
        return _fail(USAGE, 2)
    name = pos[0]
    tid, bad = plan_request.clean_thread(thread)
    if bad:
        return _fail(bad, 2)
    parsed, bad = plan_request.start_flags(start or {})
    if bad:
        return _fail(bad, 2)
    values: Dict[str, object] = {}
    if values_json:
        data, err = plan_case.read_json(values_json)
        if data is None:
            return _fail(err, 2 if "given twice" not in err else 1)
        values.update(data)
    seen = set()
    for a in args:
        m = plan_case.ARG.match(a)
        if not m:
            continue
        k, v = m.groups()
        if not plan_case.plan_source.NAME.match(k):
            return _fail("%r is not NAME=value — NAME is capital letters, digits and _, starting with a letter" % a, 2)
        if k in seen:
            return _fail("%s given twice" % k)
        seen.add(k)
        values[k] = v  # an argument wins over the JSON
    if not plan_store.valid(name):
        return _fail("bad playbook name %r — [a-z0-9][a-z0-9-]*" % name, 2)
    if not plan_share.is_shared(name):
        return _fail("%s was never shared from here: only a shared playbook takes a run request (aipb playbook share %s)" % (name, name))
    problems = plan_case.value_problems(values)
    problems += ["%s holds a secret: its value does not travel in a run request" % n for n in values if isinstance(n, str) and plan_autorun.secret(n)]
    if problems:
        for p in problems:
            _fail(p)
        return 1
    answer, why = plan_request.ask(cfg, name, values, tid, start=parsed)  # type: ignore[arg-type]
    return plan_request.report(cfg, name, answer, why, as_json)
