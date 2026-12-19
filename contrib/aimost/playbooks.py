"""The ai-most plugin `playbooks`: a grant that asks the ai-playbooks plugin's mandate route whether the go of a run
covers a role and a command (docs/decisions.md, D50).

Install: link this file into `<config>/plugins/playbooks.py` (`~/.config/aimost/plugins/` by default) and list
`playbooks` in `PLUGINS` of the connection the role runs under; ai-most's core must accept the `grant` kind and ask
the grants from its guard. The call goes as the role's own bot to `GET /plugins/ai-playbooks/api/v1/mandate`.

Fail closed: any error, a non-2xx answer, an unreadable body or an `ok` that is not true abstains (returns None) and
never raises.
"""

from __future__ import annotations

import json
import urllib.parse

NAME = "playbooks"
VERSION = "0.1.0"
KINDS = ("grant",)


def grant(role, command, hook_input):
    """The reason the go of a run covers this role and command, or None (abstain)."""
    try:
        from aimost import cli_api
        query = ("role=" + urllib.parse.quote(role or "", safe="")
                 + "&command=" + urllib.parse.quote(command or "", safe=""))
        status, body = cli_api.call(role, None, "GET",
                                    "/plugins/ai-playbooks/api/v1/mandate?" + query, None, 5.0)
        if not 200 <= status < 300:
            return None
        if isinstance(body, (bytes, bytearray)):
            body = body.decode("utf-8")
        data = json.loads(body)
        if not isinstance(data, dict) or data.get("ok") is not True:
            return None
        why = data.get("why")
        if not isinstance(why, str) or not why.strip():
            return None
        return "ai-playbooks: " + why
    except Exception:
        return None


def register(reg) -> None:
    reg.grant(grant)
