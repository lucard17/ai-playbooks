"""The ai-most plugin `playbooks`: a grant that asks the ai-playbooks plugin's mandate route whether the go of a run
covers a role and a command (docs/decisions.md, D50).

Install: link this file into `<config>/plugins/playbooks.py` (`~/.config/aimost/plugins/` by default) and list
`playbooks` in `PLUGINS` of the connection the role runs under; ai-most's core must accept the `grant` kind and ask
the grants from its guard. The call goes as the role's own bot to `GET /plugins/ai-playbooks/api/v1/mandate`. A mark
command of a step (`aipb playbook start|done|fail|wait|stop|decide|choose run-<12 hex> <step> ...`) names its run in the query
(`run=`), so two running runs waiting for the same role do not turn the answer into the general refusal (D93); a trailing
`--attempt <n>` stays a plain trailing word (D99).

Fail closed: any error, a non-2xx answer or an unreadable body abstains (returns None) and never raises.

A refused mandate says why (D85): when `ok` is not true and the answer is of `kind` "command" (the role's step in hand was
found and its command did not match) with a `why`, the grant returns ai-most's `confirm.NoGrant("<why>")` — a falsy object
that carries the reason to the role (ai-most names the plugin itself), so the role reads that its command holds a backslash
instead of "needs a button". A general refusal (no run, no go, several runs) and an ai-most without `NoGrant` give None. The grant is
not a refusal hook of its own: ai-most's `grant_refusal` is not registered here.
"""

from __future__ import annotations

import json
import re
import unicodedata
import urllib.parse

NAME = "playbooks"
VERSION = "0.5.0"
KINDS = ("grant",)


def _one_line(text):
    """The text on one line: a format character (Cf) is dropped, a control character or a whitespace run becomes one space."""
    out = []
    for ch in text:
        cat = unicodedata.category(ch)
        if cat == "Cf":
            continue
        out.append(" " if cat.startswith("C") or ch.isspace() else ch)
    return " ".join("".join(out).split())


_MARK = re.compile(r"\baipb\s+playbook\s+(?:start|done|fail|wait|stop|decide|choose)\s+(run-[0-9a-f]{12})(?=\s|$)")


def _run_of(command):
    """The run a step's mark in the command names, "" when the command holds no mark of a run."""
    m = _MARK.search(command or "")
    return m.group(1) if m else ""


def grant(role, command, hook_input):
    """The reason the go of a run covers this role and command, or None (abstain)."""
    try:
        from aimost import cli_api
        query = ("role=" + urllib.parse.quote(role or "", safe="")
                 + "&command=" + urllib.parse.quote(command or "", safe=""))
        run = _run_of(command)
        if run:
            query += "&run=" + urllib.parse.quote(run, safe="")
        status, body = cli_api.call(role, None, "GET",
                                    "/plugins/ai-playbooks/api/v1/mandate?" + query, None, 5.0)
        if not 200 <= status < 300:
            return None
        if isinstance(body, (bytes, bytearray)):
            body = body.decode("utf-8")
        data = json.loads(body)
        if not isinstance(data, dict):
            return None
        why = data.get("why")
        if not isinstance(why, str) or not why.strip():
            return None
        if data.get("ok") is not True:
            if data.get("kind") != "command":
                return None   # a general refusal (no run, no go, several runs): silence, not noise
            from aimost import confirm
            no_grant = getattr(confirm, "NoGrant", None)
            if no_grant is None:
                return None
            return no_grant(_one_line(why)[:300])
        return "ai-playbooks: " + why
    except Exception:
        return None


def register(reg) -> None:
    reg.grant(grant)
