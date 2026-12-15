"""`aipb playbook new --case <dir>` of a concept the plugin holds (playbook-plugin-run, slice 2; design.md, Decision 18): a role that the
concept's `autorun:` block lists asks the plugin for a run instead of making a local one. The plugin checks who asks, the bounds, the
limit and the standing agreement it holds itself, makes the run in `requested` and orders the go card in the run's thread; nothing here
decides, and nothing is written to this machine (no run may depend on a participant's laptop).
"""

from __future__ import annotations

import json
import sys
from typing import Optional, Tuple

from . import bridge, plan_autorun, plan_share, plan_source

ROUTE = "/api/v1/playbooks/%s/runs"


def shared_name(concept: str) -> str:
    """The name of the shared playbook the concept is the plan of: the folder name of `<dir>/plan.md` (else the file name), when that
    name was shared from here. "" — the concept is not a shared one: its runs are local, as before."""
    name = plan_autorun.concept_name(concept)
    return name if name and plan_share.is_shared(name) else ""


def ask(cfg: dict, playbook: str, values: dict) -> Tuple[Optional[dict], str]:
    """(the plugin's answer, "") or (None, why not): the request goes to `POST /api/v1/playbooks/<playbook>/runs` as the account of
    the role that sends it."""
    res = bridge.api(cfg, "POST", ROUTE % playbook, json.dumps({"values": values}), timeout=30)
    if not res.ok:
        return None, res.reason()
    answer = res.json()
    if not isinstance(answer, dict) or not isinstance(answer.get("run"), str):
        return None, "the server's answer is not understood: %.200s" % res.out.strip()
    return answer, ""


def new_case(cfg: dict, case: str, as_json: bool = False) -> Optional[int]:
    """The request of a role for a run of a shared concept: exit 0 when the plugin made the run (it waits for its go, or for an
    agreement), 1 when it refused, and None when the concept is not a shared one (the caller makes a local run)."""
    src, err = plan_source.case_source(case, True)
    if not src or not src.get("concept"):
        return None
    playbook = shared_name(src["concept"])
    if not playbook:
        return None
    try:
        with open(src["values"], encoding="utf-8", newline="") as f:
            values, errors = plan_source.parse_values(f.read())
    except (OSError, UnicodeDecodeError, KeyError):
        values, errors = {}, ["values.env cannot be read"]
    answer, why = (None, "values.env: " + "; ".join(errors)) if errors else ask(cfg, playbook, values)
    if as_json:
        print(json.dumps(dict(answer, outcome="requested", playbook=playbook) if answer else {"outcome": "refused", "playbook": playbook, "reason": why},
                         ensure_ascii=False, sort_keys=True))
    elif answer:
        print("aipb playbook: %s — run %s requested (%s); %s%s" % (playbook, answer["run"], answer.get("state") or "requested",
              answer.get("message") or "waiting for go", (" — " + answer["page"]) if answer.get("page") else ""))
    else:
        print("aipb playbook: refused — %s" % why, file=sys.stderr)
    return 0 if answer else 1
