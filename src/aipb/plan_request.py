"""`aipb playbook new --run <dir>` of a concept the plugin holds (playbook-plugin-run, slice 2; design.md, Decision 18): a role that the
concept's `autorun:` block lists asks the plugin for a run instead of making a local one. The plugin checks who asks, the bounds, the
limit and the standing agreement it holds itself, makes the run in `requested` and orders the go card in the run's thread; nothing here
decides, and nothing is written to this machine (no run may depend on a participant's laptop).
"""

from __future__ import annotations

import json
import re
import sys
from typing import Optional, Tuple

from . import bridge, plan_autorun, plan_handover, plan_links, plan_share, plan_source

ROUTE = "/api/v1/playbooks/%s/runs"
STANDING = "/api/v1/playbooks/%s/standing"
STANDING_CARD = "/api/v1/playbooks/%s/standing/card"

POST_ID = re.compile(r"^[A-Za-z0-9_-]{1,64}$")
DURATION = re.compile(r"^([0-9]+)([mhd])$", re.ASCII)
START_NEEDS_PLUGIN = "--on, --since and --seen are for a run the plugin starts on its own: share the playbook (aipb playbook share)"


def start_flags(raw: dict) -> Tuple[Optional[dict], str]:
    """(the start fields of a request, "") or (None, why not): `on` is the number of a `start:` condition (1, 2, …),
    `since` and `seen` are durations in seconds (0m allowed). Keys are present only when their flag was given."""
    out: dict = {}
    for name in ("on", "since", "seen"):
        if name not in raw:
            continue
        v = raw[name]
        if name == "on":
            if not re.fullmatch(r"[0-9]+", v or ""):
                return None, "--on is the number of a start: condition: 1, 2, …"
            n = int(v)
            if n < 1:
                return None, "--on is the number of a start: condition: 1, 2, …"
            out["on"] = n
            continue
        m = DURATION.fullmatch(v or "")
        if not m:
            return None, "--%s is a duration like 6m or 2h" % name
        out[name] = int(m.group(1)) * {"m": 60, "h": 3600, "d": 86400}[m.group(2)]
    return (out or None), ""


def thread_id(spec: str) -> str:
    """The id of the post a run's thread starts at, from the id itself or from a link to the post in the chat; "" when it is neither."""
    s = str(spec or "").strip()
    if not s:
        return ""
    if POST_ID.match(s):
        return s
    path = s.split("#", 1)[0].split("?", 1)[0]
    if "://" in path:
        host, _, rest = path.partition("://")
        path = "/" + rest.split("/", 1)[1] if "/" in rest else ""
    parts = [p for p in path.split("/") if p]
    for i in range(len(parts) - 2, -1, -1):
        if parts[i] == "pl" and POST_ID.match(parts[i + 1]):
            return parts[i + 1]
    return ""


def clean_thread(spec: str) -> Tuple[str, str]:
    """(the post id of the thread, "") or ("", why not): every new run belongs to a thread its starter names."""
    if not str(spec or "").strip():
        return "", "a run needs a thread: pass --thread <id|link> (the id of the post the thread starts at, or the link to it)"
    tid = thread_id(spec)
    if not tid:
        return "", "--thread is neither the id of a post nor a link to a post in the chat"
    return tid, ""


def shared_name(concept: str) -> str:
    """The name of the shared playbook the concept is the playbook of: the name it was registered with, else the folder name of
    `<dir>/playbook.md` (or the old `<dir>/plan.md`; else the file name), when that name was shared from here. "" — the concept is
    not a shared one: its runs are local, as before."""
    name = plan_autorun.name_of(concept)
    return name if name and plan_share.is_shared(name) else ""


def ask(cfg: dict, playbook: str, values: dict, thread: str, start: Optional[dict] = None) -> Tuple[Optional[dict], str]:
    """(the plugin's answer, "") or (None, why not): the request goes to `POST /api/v1/playbooks/<playbook>/runs` as the account of
    the role that sends it, into the thread its starter named. `start` names the start condition: `on`, `since`, `seen`."""
    body = {"values": values, "thread": thread}
    if start:
        body.update(start)
    res = bridge.api(cfg, "POST", ROUTE % playbook, json.dumps(body), timeout=30)
    if not res.ok:
        return None, res.reason()
    answer = res.json()
    if not isinstance(answer, dict) or not isinstance(answer.get("run"), str):
        return None, "the server's answer is not understood: %.200s" % res.out.strip()
    return answer, ""


def next_line(run: str) -> str:
    """What the requester says next: the run is the plugin's, so its steps are marked by its id."""
    return "mark with: aipb playbook start %s <step>; read it: aipb playbook show %s" % (run, run)


def new_case(cfg: dict, case: str, as_json: bool = False, thread: str = "", start: Optional[dict] = None) -> Optional[int]:
    """The request of a role for a run of a shared concept: exit 0 when the plugin made the run (it waits for its go, or for an
    agreement), 1 when it refused, 2 when the command line names no thread or a bad start flag, and None when the concept is not
    a shared one (the caller makes a local run)."""
    src, err = plan_source.case_source(case, True)
    if not src or not src.get("concept"):
        return None
    playbook = shared_name(src["concept"])
    if not playbook:
        return None
    tid, bad = clean_thread(thread)
    if bad:
        print("aipb playbook: " + bad, file=sys.stderr)
        return 2
    parsed, bad = start_flags(start or {})
    if bad:
        print("aipb playbook: " + bad, file=sys.stderr)
        return 2
    try:
        with open(src["values"], encoding="utf-8", newline="") as f:
            values, errors = plan_source.parse_values(f.read())
    except (OSError, UnicodeDecodeError, KeyError):
        values, errors = {}, ["values.env cannot be read"]
    answer, why = (None, "values.env: " + "; ".join(errors)) if errors else ask(cfg, playbook, values, tid, start=parsed)
    return report(cfg, playbook, answer, why, as_json)


def report(cfg: dict, playbook: str, answer: Optional[dict], why: str, as_json: bool) -> int:
    """What a request printed, whoever asked: the run, its link and how to mark it; or the refusal as the plugin said it. 0 / 1."""
    link = plan_links.run_link(plan_links.site(cfg), answer["run"]) if answer else ""  # built here from the chat's site: the page of the answer is relative
    if as_json:
        out = dict(answer, outcome="requested", playbook=playbook) if answer else {"outcome": "refused", "playbook": playbook, "reason": why}
        if link:
            out["link"] = link
        if answer:
            out["mark_with"] = "aipb playbook start %s <step>" % answer["run"]
        print(json.dumps(out, ensure_ascii=False, sort_keys=True))
    elif answer:
        print("aipb playbook: %s — run %s requested (%s); %s%s" % (playbook, answer["run"], answer.get("state") or "requested",
              answer.get("message") or "waiting for go", (" — " + link) if link else ""))
        print(next_line(answer["run"]))
    else:
        print("aipb playbook: refused — %s" % why, file=sys.stderr)
    return 0 if answer else 1


# ── the standing agreement of a shared concept: a card of the edge, the record to the plugin (Decision 30) ─────────────────────────

def ask_standing(cfg: dict, name: str, state: str = "on") -> int:
    """`aipb playbook autorun-ask <name> [off]` of a shared concept: orders the card of the standing agreement in the playbook's
    thread. The plugin orders and checks the card itself (D63); nothing is written here — only a person's press gives or withdraws
    the agreement."""
    if not plan_share.is_shared(name):
        return plan_share._fail("%s was never shared: its standing agreement is given with /playbook autorun <concept>" % name)
    res = bridge.api(cfg, "GET", STANDING % name)
    view = res.json() if res.ok else None
    if not isinstance(view, dict) or "status" not in view or not isinstance(view.get("digest"), str):
        return plan_share._fail("the server could not be asked about the standing agreement of %s: %s" % (name, res.reason() if not res.ok else "its answer is not understood"))
    if not view.get("has_block"):
        return plan_share._fail("%s has no readable autorun block on the server: there is nothing to give a standing agreement to — publish the "
            "playbook with its values (aipb playbook new %s --concept <playbook.md> --values <values.env>), then share it "
            "(aipb playbook share %s)" % (name, name, name))
    if (state == "on") == (view["status"] == "active"):
        print("aipb playbook: the standing agreement of %s is %s already" % (name, "given" if state == "on" else "not given"))
        return 0
    thread = plan_handover.ensure_thread(cfg, name)
    if not thread:
        return plan_share._fail("no thread for the card: the bridge did not make the playbook's thread")
    res = bridge.api(cfg, "POST", STANDING_CARD % name, json.dumps({"state": state, "thread": thread}, ensure_ascii=False), timeout=30)
    if not res.ok:
        return plan_share._fail(res.reason())
    print("aipb playbook: the card is ordered in the thread of %s: the person presses it; the plugin %s on the press — check: "
          "aipb playbook concepts / aipb playbook show %s" % (name, "writes the standing agreement" if state == "on" else "withdraws the standing agreement", name))
    term_secs, term = view.get("term_secs") or 0, view.get("term") or ""
    if state == "on" and isinstance(term_secs, int) and term_secs > 0 and term:
        opts = plan_autorun.term_options(term_secs, term)
        if len(opts) >= 2:
            print("aipb playbook: the card asks for how long: the term in the text is up to %s" % term)
            print("aipb playbook: options: " + ", ".join(o["label"] for o in opts))
        else:
            print("aipb playbook: the card names the term in its text: up to %s" % term)
    page = plan_links.of_playbook(cfg, name)
    if page:
        print("aipb playbook: the playbook: " + page)
    return 0
