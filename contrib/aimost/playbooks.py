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

A one-time operation of a draft playbook (D14, D102): when the check (the ordinary call) is covered and its answer names
the one-time operation in `once`, the grant calls the same route once more with `reserve=1` immediately before the run and
uses that answer as the single authorization: a granted reserve gives the grant line and must name the same one-time
operation in `once` as the check, a refused reserve (`kind` "command") gives `NoGrant` with the reason (the actor settles
the open permit). It does not retry on its own; every other command keeps the plain check, single call. A present `once`
that is not a string is malformed: the grant abstains (fail closed) rather than taking a covered check as a plain command.
An older plugin never writes `once` (version skew): its covered answer is taken as a plain command and no reserve is
asked; the one-time limits begin with a plugin that names `once`.
"""

from __future__ import annotations

import json
import re
import unicodedata
import urllib.parse

NAME = "playbooks"
VERSION = "0.6.0"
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


def _answer(cli_api, role, query):
    """The mandate answer dict of one call, or None when it abstains: non-2xx, unreadable JSON or no `why`."""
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
    return data


def _grant_line(data):
    """The grant answer of one mandate response: the grant line, NoGrant with the reason of a command refusal, or None."""
    if data.get("ok") is not True:
        if data.get("kind") != "command":
            return None   # a general refusal (no run, no go, several runs): silence, not noise
        from aimost import confirm
        no_grant = getattr(confirm, "NoGrant", None)
        if no_grant is None:
            return None
        return no_grant(_one_line(data["why"])[:300])
    return "ai-playbooks: " + data["why"]


def grant(role, command, hook_input):
    """The reason the go of a run covers this role and command, or None (abstain)."""
    try:
        from aimost import cli_api
        query = ("role=" + urllib.parse.quote(role or "", safe="")
                 + "&command=" + urllib.parse.quote(command or "", safe=""))
        run = _run_of(command)
        if run:
            query += "&run=" + urllib.parse.quote(run, safe="")
        data = _answer(cli_api, role, query)
        if data is None:
            return None
        if data.get("ok") is True:
            once = data.get("once")
            if once is not None and not isinstance(once, str):
                return None  # malformed once: fail closed
            if once:
                # a one-time operation (D14, D102): the reserve is taken now, once, and its answer is the single authorization
                data = _answer(cli_api, role, query + "&reserve=1")
                if data is None:
                    return None
                if data.get("ok") is True:
                    got = data.get("once")
                    if not isinstance(got, str) or not got or got != once:
                        return None  # a granted reserve must name the same one-time operation as the check
        return _grant_line(data)
    except Exception:
        return None


def register(reg) -> None:
    reg.grant(grant)
