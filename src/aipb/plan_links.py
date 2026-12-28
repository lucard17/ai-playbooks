"""The address of a playbook's page and of a run's page, and where it goes into the words (design.md, Decision 31).

A card, a notice or a message about a shared playbook or its run carries the link to its page, built from the site URL of the chat
(the plugin tells it; `bridge.site_url`). With no site URL there is no link at all — never a relative or a broken one. A link is the
last line of a notice, the last words of a card's `why` and a `link:` line of a command's output; never a part of a card's command
block. A playbook that was never shared has no page: it gets no link and the chat is not even asked for the site.

The two builders are the same as the plugin's (mattermost-plugin/server/links.go); tests/vectors/links.json is run by both.
"""

from __future__ import annotations

import os
import re

from . import bridge, plan_store

PLUGIN = bridge.PLUGIN_ID
MAX_LINK = 200  # a link longer than this is no link: a card's text has 300 characters, and the words before the link need their room
_SITE = re.compile(r"[A-Za-z0-9._~:/%-]+")  # what a base of links is made of; no `@`, `;`, `|`, back-tick or space (a card clears them out of its text)
_UNRESERVED = frozenset("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~")


def base(site: str) -> str:
    """A site URL as the base of links: no spaces around it, no trailing slash; "" for what is not an http or https address with a host
    (a relative path, a bare host name, another scheme, a query or a fragment, a user name or any character a URL does not need)."""
    site = (site or "").strip()
    rest = site[8:] if site.startswith("https://") else site[7:] if site.startswith("http://") else ""
    if not rest or rest[0] == "/" or not _SITE.fullmatch(rest):
        return ""
    return site.rstrip("/")


def _part(s: str) -> str:
    """One segment of a page's path: every byte but a letter, a digit and `-._~` as %XX, so that no name or id can leave its place."""
    if not s or s in (".", ".."):
        return ""
    return "".join(chr(b) if chr(b) in _UNRESERVED else "%%%02X" % b for b in s.encode("utf-8"))


def playbook_link(site: str, name: str) -> str:
    b, p = base(site), _part(name)
    link = "%s/plug/%s/%s" % (b, PLUGIN, p) if b and p else ""
    return link if len(link) <= MAX_LINK else ""


def run_link(site: str, run: str) -> str:
    b, p = base(site), _part(run)
    link = "%s/plug/%s/run/%s" % (b, PLUGIN, p) if b and p else ""
    return link if len(link) <= MAX_LINK else ""


def post_link(site: str, post: str) -> str:
    """The permalink of a post of the chat ("" without a site or an id)."""
    b, p = base(site), _part(post)
    link = "%s/_redirect/pl/%s" % (b, p) if b and p else ""
    return link if len(link) <= MAX_LINK else ""


def site(cfg: dict) -> str:
    """The base of the chat's links, "" when the chat does not tell it."""
    return base(bridge.site_url(cfg))


def _shared(name: str) -> bool:
    return os.path.exists(plan_store.path(name, "shared.json"))


def of_playbook(cfg: dict, name: str) -> str:
    """The link of the playbook's page; "" when it was never shared (it has no page) or the site is not known."""
    return playbook_link(site(cfg), name) if _shared(name) else ""


def of_run(cfg: dict, name: str) -> str:
    """The link of the page of the playbook's run; "" when it has none yet, was never shared, or the site is not known."""
    from . import plan_runs
    # a run the plugin has not taken a line of (it was down) has no page there: the playbook's is what can be shown
    run = plan_runs.run_id(name) if _shared(name) and plan_runs.known_to_plugin(name) else None
    return run_link(site(cfg), run) if run else ""


def about(cfg: dict, name: str) -> str:
    """What a text about the playbook links: its run when it has one, else the playbook."""
    return of_run(cfg, name) or of_playbook(cfg, name)


def add(text: str, link: str) -> str:
    """`text` with the link on a last line of its own; the text as it is when there is no link or it ends with it already."""
    if not link or link in text:
        return text
    return text.rstrip("\n") + "\n" + link


def say(cfg: dict, name: str, text: str) -> str:
    """`text` about the playbook with its link (its run's, or its own) on the last line."""
    return add(text, about(cfg, name))


def card_why(spec: dict, link: str) -> dict:
    """A card's description with the link as the last words of its `why` (cut to the card's limit before the link, never the link). The
    command block and every other field are not touched."""
    room = 300 - len(link) - 1
    if not link or room < 20:  # a link that leaves no room for the words is dropped: a card never fails for it
        return spec
    from . import plan_cards
    return dict(spec, why=plan_cards.say(spec["why"], room) + " " + link)
