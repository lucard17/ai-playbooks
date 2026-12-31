"""`aipb playbook new --run <dir>` of a concept the plugin holds (playbook-plugin-run, slice 2; design.md, Decision 18): a role that the
concept's `autorun:` block lists asks the plugin for a run instead of making a local one. The plugin checks who asks, the bounds, the
limit and the standing agreement it holds itself, makes the run in `requested` and orders the go card in the run's thread; nothing here
decides, and nothing is written to this machine (no run may depend on a participant's laptop).
"""

from __future__ import annotations

import json
import os
import re
import sys
import urllib.parse
from typing import Optional, Tuple

from . import bridge, plan_autorun, plan_handover, plan_links, plan_share, plan_source, plan_store, state

ROUTE = "/api/v1/playbooks/%s/runs"
STANDING = "/api/v1/playbooks/%s/standing"
STANDING_CARD = "/api/v1/playbooks/%s/standing/card"
GRANTS = "/api/v1/grants"
GRANT_CARD = "/api/v1/grants/card"

POST_ID = re.compile(r"^[A-Za-z0-9_-]{1,64}$")
DURATION = re.compile(r"^([0-9]+)([mhd])$", re.ASCII)
LOCAL_NO_CONDITIONS = "--local runs are the person's agreement path; conditions are the plugin's (--on, --since and --seen name a start: condition of a playbook the plugin holds)"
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


def shared_name_quiet(concept: str) -> str:
    """`shared_name` for a machine that holds no shared playbook: it writes nothing and asks nothing (no state folder is made for it)."""
    base = os.path.join(os.environ.get("AIPB_DATA_DIR") or state.state_home(), "playbooks")
    try:
        held = [n for n in os.listdir(base) if os.path.isfile(os.path.join(base, n, plan_share.MARKER))]
    except OSError:
        return ""
    return shared_name(concept) if held else ""


def twin_of(concept: str, name: str = "") -> str:
    """The name of a playbook shared from here whose concept (the file, its includes and the files beside it) is the same as this one's.
    The plugin has no lookup by digest, so every shared marker on this machine is compared. "" — none."""
    base = os.path.join(os.environ.get("AIPB_DATA_DIR") or state.state_home(), "playbooks")
    try:
        held = [n for n in os.listdir(base) if n != name and os.path.isfile(os.path.join(base, n, plan_share.MARKER))]
    except OSError:
        return ""
    if not held:
        return ""
    try:
        mine = _content(concept)
        for n in held:
            src = plan_store.source(n)
            if src and src.get("concept") and not src.get("case") and _content(src["concept"]) == mine:
                return n
    except (OSError, ValueError):
        return ""
    return ""


def _content(concept: str) -> str:
    """What the concept says, whatever the paths are: its text and the texts of its includes, in the order of their lines."""
    import hashlib
    src = plan_source.concept_src(concept)
    texts = plan_source.texts(src)
    return hashlib.sha256(json.dumps([texts.get(k) for k in plan_source.keys(src) if not k.startswith(plan_source.BYTE_KEYS)]).encode()).hexdigest()


def _in_plugin(cfg: dict, name: str, concept: str = "") -> Tuple[str, str]:
    """Is there a playbook `name` in the plugin, and is it this concept's? ("shared", "") — yes; ("other", "") — a playbook of that name
    made of another concept; ("unknown", "") — the plugin answers and has none; ("unreachable", why) — it cannot be asked. With a
    concept the playbook's concept digest (the standing route) is compared with this concept's; without one, the name is enough."""
    res = bridge.api(cfg, "GET", (STANDING if concept else plan_share.AGREEMENT) % name)
    if res.ok:
        data = res.json()
        if concept:
            if isinstance(data, dict) and isinstance(data.get("digest"), str):
                try:
                    same = data["digest"] == plan_source.concept_digest(concept)
                except (OSError, ValueError):
                    same = False
                return ("shared" if same else "other"), ""
        elif isinstance(data, dict) and "agreed" in data and isinstance(data.get("digest"), str):
            return "shared", ""
        return "unreachable", "its answer is not understood"
    if res.kind == "client":
        return "unknown", ""
    return "unreachable", res.reason()


MAX_REASON = 300


def one_line(reason: str) -> str:
    """A reason as one line the chat shows as text: no line break, no mention of a group, no markup, at most 300 characters."""
    s = " ".join(str(reason).split()).replace("`", "'")
    s = re.sub(r"@(channel|all|here)\b", r"\1", s, flags=re.I)
    return s[:MAX_REASON]


def tell_local(cfg: dict, playbook: str, local: str, what: str) -> None:
    """The reason of a local run of a playbook the plugin holds goes into that playbook's thread, so that people see it; when no thread is
    known here, the tool says that it was not posted."""
    if not playbook or not local:
        return
    root = plan_handover.thread_of(playbook)
    done = bool(root) and (lambda p: p is not None and p.returncode == 0)(
        bridge.post(cfg, "A local run, not the plugin's: %s of playbook %s — `%s`" % (what, playbook, one_line(local)), thread=root,
                    why="playbook %s: the reason of a local run (%s), told in its thread" % (playbook, what)))
    if not done:
        print("aipb playbook: note: the reason was not posted: no thread of playbook %s is known here" % playbook, file=sys.stderr)


def twin_refusal(twin: str) -> str:
    return ("aipb playbook: playbook %s is in the plugin, and this is the same concept as playbook %s: ask for a run there (`aipb playbook run %s … "
            "--thread <post>` or Start on its page); a local one needs `--local \"<why>\"`" % (twin, twin, twin))


def find_in_plugin(cfg: dict, concept: str) -> Tuple[str, str, str]:
    """(the playbook of this concept that the plugin holds, "") — by the marker of a playbook shared from here, by a playbook shared
    from here whose concept is the same, or by the concept's name when the plugin's playbook of that name is made of this concept;
    ("", note) — it holds none, with what to say of it."""
    held = shared_name_quiet(concept)
    if held:
        state_, why = _in_plugin(cfg, held)
        if state_ == "unreachable":
            return "", "unreachable", why
        return held, "shared", ""
    twin = twin_of(concept)
    if twin:
        return twin, "twin", ""
    asked = plan_autorun.concept_name(concept)
    if not asked:
        return "", "unknown", ""
    state_, why = _in_plugin(cfg, asked, concept)
    return (asked, "shared", "") if state_ == "shared" else ("", state_, why)


def local_gate(cfg: dict, concept: str, local: str = "", what: str = "run") -> Optional[int]:
    """The plugin is the place of a run (D80): a run folder of a concept whose playbook the plugin holds is not made here unless
    `--local "<why>"` says why. None — go on locally; an int — the exit code of a refusal. The reason of a local run is told in the
    playbook's thread. A concept the plugin does not hold (or holds another one under that name), or a plugin that cannot be asked,
    goes on locally with one line that says the plugin is the default and why it was not taken."""
    name, how, why = find_in_plugin(cfg, concept)
    if name:
        if local:
            tell_local(cfg, name, local, what)
            return None
        print(twin_refusal(name) if how == "twin" else
              "aipb playbook: playbook %s is in the plugin: ask for a run there (`aipb playbook run %s … --thread <post>` or Start on its page); "
              "a local run needs `--local \"<why>\"`" % (name, name), file=sys.stderr)
        return 1
    if local:
        return None
    if how == "unreachable":
        print("aipb playbook: note: runs live in the plugin by default; this one is local because the plugin cannot be asked (%s)" % why, file=sys.stderr)
    elif how == "other":
        print("aipb playbook: note: runs live in the plugin by default; this one is local because the plugin's playbook of that name is another playbook "
              "(another concept)", file=sys.stderr)
    else:
        print("aipb playbook: note: runs live in the plugin by default; this one is local because its concept was never shared "
              "(aipb playbook new <name> --concept <file>, then aipb playbook share <name>)", file=sys.stderr)
    return None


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
    answer = res.json()
    if isinstance(answer, dict) and answer.get("existing") is True:
        link = answer.get("link") if isinstance(answer.get("link"), str) else ""
        print("aipb playbook: a card for the same digest of %s is open already: no second card is ordered%s"
              % (name, (": " + link) if link else ""))
        return 0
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

# ── grants of a set of playbooks (D64): a role's own bot orders the card in a thread; Confirmers press it ──────────────────────────

GRANT_KINDS = {"--tag": "tag", "--folder": "folder", "--name": "names"}


def _grant_fail(msg: str, code: int = 1) -> int:
    print("aipb playbook: " + msg, file=sys.stderr)
    return code


def _grant_flags(args) -> Tuple[Optional[dict], str]:
    """{flag: value} of grant-ask's flags; (None, why not) for an unknown flag or one given twice. `--flag=value` is the
    spelling when a value starts with `--`; a missing value raises the plan CLI usage error."""
    from . import plan as plan_cli
    usage = "grant-ask takes --role <role> (--tag <t> | --folder <glob> | --name a,b,...) --term <dur> --thread <post>, or --off <id> --thread <post>"
    known = ("--role", "--tag", "--folder", "--name", "--term", "--thread", "--off")
    got: dict = {}
    rest = list(args)
    while rest:
        name = rest[0].partition("=")[0]
        if name not in known:
            return None, usage
        if name in got:
            return None, "%s given twice" % name
        val, rest = plan_cli._opt(rest, name)
        if not val:
            return None, usage
        got[name] = val
    return got, ""


def _grant_thread(got: dict) -> Tuple[str, str]:
    raw = got.get("--thread", "")
    if not raw.strip():
        return "", "a grant card needs a thread: pass --thread <id|link> (the id of the post the thread starts at, or the link to it)"
    tid = thread_id(raw)
    if not tid:
        return "", "--thread is not the id of a post or a link to a post in the chat"
    return tid, ""


def _grant_term(spec: str) -> Tuple[int, str, str]:
    s = str(spec or "").strip()
    m = plan_autorun.TERM.fullmatch(s)
    if not m or int(m.group(1)) < 1:
        return 0, "", "term: a duration like 12h, 2d (m, h, d); at most 7d"
    secs = int(m.group(1)) * {"m": 60, "h": 3600, "d": 86400}[m.group(2)]
    if secs > plan_autorun.MAX_TERM:
        return 0, "", "term: a duration like 12h, 2d (m, h, d); at most 7d"
    return secs, s, ""


def _grant_value(kind: str, value: str) -> Tuple[str, str]:
    value = str(value or "").strip()
    if kind == "names":
        names = []
        for x in value.split(","):
            x = x.strip()
            if not x or not re.fullmatch(r"[a-z0-9][a-z0-9-]*", x) or len(x) > 64:
                return "", "names: playbook names separated by commas"
            if x not in names:
                names.append(x)
        if not names or len(names) > 32:
            return "", "names: at most 32 playbook names"
        names.sort()
        if len(",".join(names)) > 400:
            return "", "names: the list is too long"
        return ",".join(names), ""
    if kind == "tag":
        if not re.fullmatch(r"[a-z0-9][a-z0-9_-]*", value) or len(value) > 64:
            return "", "tag: a tag name: lowercase letters, digits, _ and -"
        return value, ""
    if not value or len(value) > 400 or value.startswith("/") or ".." in value or "\\" in value:
        return "", "folder: a path glob in the source, like playbooks/web-*"
    depth, i = 0, 0
    while i < len(value):
        c = value[i]
        if c == "\\":
            i += 1
        elif c == "[":
            depth += 1
        elif c == "]":
            depth -= 1
            if depth < 0:
                return "", "folder: the glob cannot be read: syntax error in pattern"
        i += 1
    if depth:
        return "", "folder: the glob cannot be read: syntax error in pattern"
    return value, ""


def grant_ask(cfg: dict, args) -> int:
    """`aipb playbook grant-ask --role <role> (--tag <t> | --folder <glob> | --name a,b,...) --term 12h --thread <post>` or
    `--off <id> --thread <post>`: orders the card of a grant (or its withdrawal) in the thread. The plugin orders and checks
    the card itself (D64); nothing is written here — only a person's press gives or withdraws the right."""
    got, bad = _grant_flags(list(args))
    if bad:
        return _grant_fail(bad, 2)
    tid, bad = _grant_thread(got)
    if bad:
        return _grant_fail(bad, 2)
    if "--off" in got:
        if any(k in got for k in GRANT_KINDS) or "--term" in got or "--role" in got:
            return _grant_fail("grant-ask --off takes only --off <id> and --thread <post>", 2)
        raw = got["--off"].strip()
        if not re.fullmatch(r"[0-9]+", raw) or int(raw) < 1:
            return _grant_fail("--off is the id of a grant: a number", 2)
        gid = int(raw)
        res = bridge.api(cfg, "POST", GRANT_CARD, json.dumps({"state": "off", "grant": gid, "thread": tid}, ensure_ascii=False), timeout=30)
        if not res.ok:
            return _grant_fail(res.reason(), 1)
        answer = res.json()
        if not isinstance(answer, dict):
            return _grant_fail("the server's answer is not understood: %.200s" % res.out.strip(), 1)
        line = "aipb playbook: the card that withdraws the right #%d is ordered in the thread: the Confirmers press it; the plugin withdraws the right on the press" % gid
        print(line)
        if isinstance(answer.get("link"), str) and answer["link"]:
            print("aipb playbook: the card: " + answer["link"])
        return 0
    selectors = [k for k in GRANT_KINDS if k in got]
    if len(selectors) != 1:
        return _grant_fail("grant-ask needs one selector: --tag <t>, --folder <glob> or --name a,b,...", 2)
    flag = selectors[0]
    kind = GRANT_KINDS[flag]
    value, bad = _grant_value(kind, got[flag])
    if bad:
        return _grant_fail(bad, 2)
    role = (got.get("--role") or os.environ.get("AIMOST_ROLE") or "").strip()
    if not role:
        return _grant_fail("grant-ask needs --role <role> (the role's own bot asks for itself)", 2)
    role = role.split(":", 1)[0]  # a session's AIMOST_ROLE may name its tab: the role is the name before the colon
    term_secs, term, bad = _grant_term(got.get("--term", ""))
    if bad:
        return _grant_fail(bad, 2)
    body = {"state": "on", "role": role, "kind": kind, "value": value, "term": term, "thread": tid}
    res = bridge.api(cfg, "POST", GRANT_CARD, json.dumps(body, ensure_ascii=False), timeout=30)
    if not res.ok:
        return _grant_fail(res.reason(), 1)
    answer = res.json()
    if not isinstance(answer, dict):
        return _grant_fail("the server's answer is not understood: %.200s" % res.out.strip(), 1)
    print("aipb playbook: the card is ordered in the thread: the Confirmers press it; the plugin gives role %s the right to run playbooks "
          "%s:%s on the press — check: aipb playbook grants --role %s" % (role, kind, value, role))
    opts = plan_autorun.term_options(term_secs, term)
    if len(opts) >= 2:
        print("aipb playbook: the card asks for how long: up to %s" % term)
        print("aipb playbook: options: " + ", ".join(o["label"] for o in opts))
    else:
        print("aipb playbook: the card names the term %s in its text: up to %s" % (term, term))
    items = answer.get("items")
    if isinstance(items, list):
        set_digest = answer.get("set_digest") if isinstance(answer.get("set_digest"), str) else ""
        shown = []
        for it in items[:15]:
            if isinstance(it, dict):
                d = str(it.get("digest") or "")[:8]
                title = (" " + str(it.get("title"))) if it.get("title") else ""
                shown.append("%s (%s)%s" % (it.get("playbook") or "", d, title))
        more = (" … and %d more" % (len(items) - 15)) if len(items) > 15 else ""
        tail = (" set " + set_digest[:12]) if set_digest else ""
        print("aipb playbook: the set: %d playbooks%s: %s%s" % (len(items), tail, "; ".join(shown), more))
    if isinstance(answer.get("link"), str) and answer["link"]:
        print("aipb playbook: the card: " + answer["link"])
    return 0


def grants(cfg: dict, args) -> int:
    """`aipb playbook grants [--role <role>]`: the grants of playbooks held on the server, newest first."""
    from . import plan as plan_cli
    role = ""
    rest = list(args)
    while rest:
        if rest[0].partition("=")[0] != "--role" or role:
            return _grant_fail("grants takes --role <role>, or nothing", 2)
        val, rest = plan_cli._opt(rest, "--role")
        if not val.strip():
            return _grant_fail(plan_cli._missing_msg("--role"), 2)
        role = val.strip()
    route = GRANTS + (("?role=" + urllib.parse.quote(role)) if role else "")
    res = bridge.api(cfg, "GET", route)
    if not res.ok:
        return _grant_fail(res.reason(), 1)
    data = res.json()
    if not isinstance(data, list):
        return _grant_fail("the server's answer is not understood: %.200s" % res.out.strip(), 1)
    if not data:
        print("aipb playbook: no grants of playbooks" + ((" for role " + role) if role else ""))
        return 0
    for g in data:
        if not isinstance(g, dict):
            continue
        term = g.get("term") or (("%s s" % g.get("term_secs")) if g.get("term_secs") else "no term")
        until = (" until " + str(g.get("until"))) if g.get("until") else ""
        print("#%s %s %s:%s %s given by @%s term %s%s" % (g.get("id"), g.get("role"), g.get("kind"), g.get("value"),
                                                           g.get("state") or "", g.get("given_by") or "", term, until))
    return 0
