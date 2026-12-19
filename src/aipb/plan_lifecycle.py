"""The end of a playbook and of a run (playbook-plugin spec: "A playbook is archived on a card" and "A run is cancelled on a card";
design.md, Decisions 42 and 52). Both are decisions, so both are a person's press on an edge card, as the standing agreement is: a session
orders the card in the thread, hands the pressed record to the plugin, and the plugin checks the press and writes the row. Nothing is
written here. A run of the plugin that waits for its go (`requested`) is withdrawn by the bot that asked for it, with no card, through
`POST /api/v1/runs/{run}/withdraw`; any other run is cancelled on a person's card.

  aipb playbook archive <name> [off]            a shared playbook: hidden from the Playbooks tab, no new runs; its history stays
  aipb playbook cancel <run-id> --why "<…>"     a run of the plugin that has not ended: put in the final state `cancelled`
                                             a run that waits for its go is withdrawn by the bot that asked (no card); any other on a card

A name is removed completely only by the operator of the plugin: ask the operator.
"""

from __future__ import annotations

import hashlib
import json
import re
import sys
from typing import List, Optional, Tuple

from . import bridge, plan_cards, plan_handover, plan_links, plan_share

ARCHIVE = "/api/v1/playbooks/%s/archive"
RUN = "/api/v1/runs/%s"
CANCEL = "/api/v1/runs/%s/cancel"
WITHDRAW = "/api/v1/runs/%s/withdraw"
LISTING = "/api/v1/playbooks"
WHY_MAX = 200  # characters of the reason: the card says it and the plugin keeps it
RUN_ID = re.compile(r"[a-z0-9][a-z0-9-]{7,63}\Z")
OVER = ("done", "stopped", "failed", "declined", "lapsed", "cancelled")  # the states in which nothing is left to cancel


def _fail(msg: str) -> int:
    return plan_share._fail(msg)


def archive_line(name: str, state: str, digest: str) -> str:
    return "archive playbook %s %s digest %s" % (name, state, digest)


def archive_do(name: str, state: str) -> str:
    return ("bring playbook %s back from the archive" if state == "off" else "archive playbook %s") % name


def why_hash(why: str) -> str:
    return hashlib.sha256(why.encode("utf-8")).hexdigest()[:16]


def cancel_line(run: str, why: str) -> str:
    return "cancel run %s why %s" % (run, why_hash(why))


def cancel_do(run: str) -> str:
    return "cancel run " + run


def _unique(items: List[str]) -> List[str]:
    out: List[str] = []
    for x in items:
        if isinstance(x, str) and x and x not in out:
            out.append(x)
    return out


def _press(cfg: dict, spec: dict, thread: str, to: List[str]) -> Tuple[Optional[str], str]:
    """(the id of the edge's press record of a yes, "") or (None, why not): the card goes to the thread and waits for a person's press."""
    t = plan_cards.life(cfg, {}, "agree")
    p = bridge.confirm_card(cfg, json.dumps(plan_cards.with_ttl(spec, t), ensure_ascii=False), thread, timeout=t, wait=t + 60, to=to)
    if p is None:
        return None, "the bridge did not answer"
    try:
        pressed = json.loads(p.stdout or "")
    except ValueError:
        pressed = None
    if p.returncode != 0:
        return None, "not done (%s)" % ((p.stderr or p.stdout).strip().splitlines() or ["declined"])[-1]
    record = pressed.get("record") if isinstance(pressed, dict) else None
    if not isinstance(record, str) or not record or pressed.get("answer") != "yes":
        return None, "not done: ai-most did not hand over the id of the edge's press record — update ai-most (`confirm --json`)"
    return record, ""


def archived_names(cfg: dict) -> Optional[set]:
    """The names of the archived playbooks on the server, or None when the server cannot say (the caller then marks nothing)."""
    res = bridge.api(cfg, "GET", LISTING + "?archived=1")
    items = res.json() if res.ok else None
    if not isinstance(items, list):
        return None
    return {x["name"] for x in items if isinstance(x, dict) and isinstance(x.get("name"), str)}


def ask_archive(cfg: dict, name: str, state: str = "on") -> int:
    """`aipb playbook archive <name> [off]`: the card in the plan's thread, the pressed record to the plugin. A session orders the card and
    never presses it; the plugin writes the flag."""
    if not plan_share.is_shared(name):
        return _fail("%s was never shared: only a playbook on the server is archived" % name)
    res = bridge.api(cfg, "GET", ARCHIVE % name)
    view = res.json() if res.ok else None
    if not isinstance(view, dict) or "archived" not in view or not isinstance(view.get("digest"), str) or not isinstance(view.get("line"), str):
        return _fail("the server could not be asked about %s: %s" % (name, res.reason() if not res.ok else "its answer is not understood"))
    if (state == "on") == bool(view["archived"]):
        print("aipb playbook: %s is %s already" % (name, "archived" if state == "on" else "not archived"))
        return 0
    thread = plan_handover.ensure_thread(cfg, name)
    if not thread:
        return _fail("no thread for the card: the bridge did not make the playbook's thread")
    agreement, bad = plan_share.server_state(cfg, name)  # the approvers: the archive route does not list who may press
    if agreement is None:
        return _fail(bad)
    to = _unique(plan_share.approvers(agreement) + [view.get("owner")])
    page = plan_links.of_playbook(cfg, name)
    do = archive_do(name, state)
    why = ("Hides %s from the Playbooks tab and refuses new runs of it; its versions and runs stay." if state == "on" else
           "Shows %s in the Playbooks tab again and takes new runs.") % name
    card = plan_cards.fit({"do": do, "why": " ".join([why, "Read the playbook: %s." % (page or "the plugin's page")]),
                           "steps": ["Read the playbook on its page.", "Press ✅ to " + ("archive" if state == "on" else "bring it back") + "; press ❌ to leave it.",
                                     "The plugin checks your press on the server."],
                           "keeps": "nothing is deleted: the versions, the runs and their pages stay, and runs under way go on",
                           "rollback": "press the card that does the opposite (aipb playbook archive %s%s)" % (name, "" if state == "off" else " off"),
                           "commands": [archive_line(name, state, view["digest"])]})
    if card["do"] != do:
        return _fail("the card of %s does not fit ai-most's limits (the name is too long)" % name)
    record, bad = _press(cfg, card, thread, to)
    if record is None:
        return _fail(bad)
    res = bridge.api(cfg, "POST", ARCHIVE % name, json.dumps({"record": record, "state": state}), timeout=30)
    if not res.ok:
        return _fail("not done — %s" % res.reason())
    print("aipb playbook: %s is %s — on the server" % (name, "archived" if state == "on" else "brought back from the archive"))
    return 0


def ask_cancel(cfg: dict, run: str, why: str) -> int:
    """`aipb playbook cancel <run-id> --why "<…>"`: a run that waits for its go is withdrawn by the bot that asked, with no card; any
    other run goes on a person's card in the run's thread, and the pressed record to the plugin, which puts the run in the final state
    `cancelled`."""
    why = (why or "").strip()
    if not RUN_ID.match(run or ""):
        return _fail('usage: aipb playbook cancel <run-id> --why "<the reason>"')
    if not why or len(why) > WHY_MAX or any(ord(c) < 32 or ord(c) == 127 for c in why):
        return _fail('--why is one line of 1 to %d characters: the card shows it and the run keeps it' % WHY_MAX)
    res = bridge.api(cfg, "GET", RUN % run)
    view = res.json() if res.ok else None
    if not isinstance(view, dict) or not isinstance(view.get("playbook"), str):
        return _fail("the server could not be asked about run %s: %s" % (run, res.reason() if not res.ok else "its answer is not understood"))
    if view.get("authority") != "plugin":
        return _fail("run %s is kept by the tool on the machine that made it: stop it there (aipb playbook stop %s <step> --why …)" % (run, run))
    if view.get("state") in OVER:
        return _fail("run %s is over already (%s): nothing is left to cancel" % (run, view.get("state")))
    if view.get("state") == "requested":
        res = bridge.api(cfg, "POST", WITHDRAW % run, json.dumps({"why": why}), timeout=30)
        if res.ok:
            print("aipb playbook: run %s is cancelled — on the server" % run)
            return 0
    thread = view.get("thread")
    if not isinstance(thread, str) or not thread:
        return _fail("run %s has no thread for the card" % run)
    state, bad = plan_share.server_state(cfg, view["playbook"])
    if state is None:
        return _fail(bad)
    asker = view.get("requested_by") if view.get("trigger") == "button" else ""  # the person who asked for the run may press it too
    to = _unique(plan_share.approvers(state) + [asker])
    site = plan_links.site(cfg)
    link = plan_links.run_link(site, run)
    tail = (" Run page: " + link) if link else ""
    do = cancel_do(run)
    card = plan_cards.fit({"do": do, "why": why + (tail if len(why) + len(tail) <= 300 else ""),
                           "steps": ["Read the reason above and the run on its page.", "Press ✅ to end the run for good; press ❌ to leave it as it is.",
                                     "The plugin checks your press on the server."],
                           "keeps": "the run and its history stay on its page; only what is still to come ends: no step starts, its lock is freed, its reminders stop",
                           "rollback": "a cancelled run does not start again; ask for a new one",
                           "commands": [cancel_line(run, why)]})
    if card["do"] != do or card["why"].split(" Run page:")[0] != why:
        return _fail("the card of run %s does not fit ai-most's limits (the reason would be cut: say it shorter, without command-like words)" % run)
    record, bad = _press(cfg, card, thread, to)
    if record is None:
        return _fail(bad)
    res = bridge.api(cfg, "POST", CANCEL % run, json.dumps({"record": record, "why": why}), timeout=30)
    if not res.ok:
        return _fail("not cancelled — %s" % res.reason())
    print("aipb playbook: run %s is cancelled — on the server" % run)
    return 0


def main(cfg: dict, cmd: str, rest: List[str]) -> Optional[int]:
    """The commands of this module as plan.py hands them over: an exit code, or None when the line is not one of them."""
    if cmd == "archive" and (len(rest) == 1 or (len(rest) == 2 and rest[1] == "off")):
        return ask_archive(cfg, rest[0], "off" if len(rest) == 2 else "on")
    if cmd == "cancel":
        why = None
        args = list(rest)
        if "--why" in args:
            i = args.index("--why")
            why = args[i + 1] if i + 1 < len(args) else ""
            del args[i:i + 2]
        if len(args) == 1:
            return ask_cancel(cfg, args[0], why or "")
    return None
