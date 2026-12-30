"""The only door to the outside: the ai-most CLI (`aimost`). No other tool, no other package of the session layer.

Every function is one `aimost` call. `aimost` is optional at runtime: absent (or `playbook.bridge: false`) — each call
says "no" (`put` is False, `post` is None), the caller logs a clear line and the step waits (a notice not delivered is
not recorded, so the next pass of `aipb playbook watch` tries again).

What ai-most has today:

  aimost inbox put <actor> <text> --from ai-playbooks --kind message   deliver to an actor; ai-most wakes it (no --via)
  aimost inbox follow <role> <thread> · aimost inbox mode <role> <mode> · aimost inbox name [<sid>]
  aimost post [--thread <id> | --new-thread] <text>      chat posts, as the bot of AIMOST_ROLE
  aimost confirm --spec - [--timeout N] [--to <login>] [--thread <id>] [--json]  the person's button; exit 0 yes, 1 no, 2 no answer
                  without `--thread` the card goes to the owner's DM and `--to` mentions no one; in a thread `--to` mentions
                  that person on the card; it does NOT narrow who may press (the owner's press also
                  returns 0), so who pressed is checked from `--json` (ai-most 0.2.0: {"id","by","user_id","record"} on
                  stdout; without the flag only the id). An older ai-most refuses the flag (exit 2, "unrecognized
                  arguments", nothing posted): the call is repeated once without it and `by` is unknown.

The shared mode (playbook-mattermost) reaches the Mattermost plugin through one more call, live since ai-most 0.1.36:

  aimost api <GET|POST|PUT|PATCH|DELETE> /plugins/ai-playbooks/<path> [--data -] [--timeout N]
      as the bot of the calling role; the token never leaves ai-most. Exit 0 — 2xx, 1 — 4xx, 2 — 5xx / no answer / network,
      3 — refused before the network (the plugin id is not a line of ai-most's `<config>/api-plugins`, no role), 64 — usage.
  `api()` turns it into an `ApiResult`; an ai-most without the subcommand answers "unknown command 'api'" (kind "old").

One gap ai-most has not closed (the chat server's public address, for the links in texts): `site_url()` asks the plugin on its health route
(`GET /api/v1/health`, `site_url`, the server's own setting) through `api()`, once per process; no answer is "no link" (`plan_links`).

What it says about roles (decided with ai-most, spec PR 159) — read-only, no temporary wakes from here:

  aimost inbox known <role>... --json   per role: inbox, in_registry, relaunch (with the install default), adapter,
                                        has_resume_session (null if unknown), wakes_closed (in the registry + relaunch=on +
                                        a session to resume). Exit 0 — all wakes_closed, 1 — not all, 2 — call error.
  `roles()` turns it into {name: Role}. Where ai-most cannot tell (no `aimost`, no such subcommand — exit 2 without a
  JSON answer) it returns None and ONE line, "ai-most cannot tell whether actors can be woken", goes to `NOTES`:
  a warning, never a failure. A role with no inbox and not in the registry does not exist (the check fails); one that
  exists but is not `wakes_closed` passes with a warning naming ai-most's own text.

Two more gaps, assumed contracts, same rule (a missing subcommand is "unknown", never a failure):

  alive(name)   — `aimost inbox alive <name>`: exit 0 — a live session answers to it, 1 — none. Unknown counts as "not
                  alive": a step of several performers goes to the first listed one, a stop notice is not sent to a
                  previous holder (the curator is told anyway).
  post identity — a post needs a role; the timer and the prompt hook run in no session, so they post as the
                  `playbook.bot` role (`AIMOST_ROLE`), unless a session or `AIMOST_ROLE` already speaks.
"""

from __future__ import annotations

import json
import os
import re
import shutil
import subprocess
import sys
import unicodedata
import urllib.parse
from typing import Dict, List, Optional, Sequence, Tuple

from . import form, state

NOTES: List[str] = []  # one-line remarks (once per process each); the CLI prints the ones that matter to the person
_noted: Dict[str, str] = {}


def _note(key: str, line: str) -> None:
    if key not in _noted:
        _noted[key] = line
        NOTES.append(line)
        state.log("playbook", line)


_site: Dict[str, str] = {}  # `aimost` path -> the chat's site URL as the plugin told it (asked once per process)


def reset_notes() -> None:
    """Forget the remarks made so far (a long-lived process, and tests)."""
    NOTES.clear()
    _noted.clear()
    _site.clear()
    _LOGINS.clear()
    _EXISTS.clear()
    _WHY.clear()
    del _fell_back[:]


def note(key: str) -> str:
    """The remark of `key` ("known", "alive") if it was made in this process, else ""."""
    return _noted.get(key, "")


def aimost() -> str:
    """Path of the ai-most CLI, or "" — `AIPB_AIMOST=-` means "no bridge" (tests, or to opt out)."""
    v = os.environ.get("AIPB_AIMOST")
    if v == "-":
        return ""
    return v or shutil.which("aimost") or ""


def path(cfg: dict) -> str:
    """`aimost`, or "" — `playbook.bridge: false` keeps playbooks off the chat altogether."""
    if (cfg.get("playbook") or {}).get("bridge", True) is False:
        return ""
    return aimost()


def run(args: List[str], timeout: float = 20, text: Optional[str] = None, env: Optional[dict] = None,
        exe: str = "") -> Optional[subprocess.CompletedProcess]:
    exe = exe or aimost()
    if not exe:
        return None
    try:
        return subprocess.run([exe] + args, input=text, stdin=None if text is not None else subprocess.DEVNULL,
                              capture_output=True, text=True, timeout=timeout, env=env)
    except (OSError, subprocess.SubprocessError):
        return None


def _unsupported(p: Optional[subprocess.CompletedProcess]) -> bool:
    return p is None or p.returncode not in (0, 1)


class Role:
    """What ai-most says about one actor. The answer's shape (ai-most `inbox known --json`, one array, an object per role in
    argument order): role, inbox, in_registry, relaunch (null when not in the registry), adapter, has_resume_session (null
    when the adapter could not say), wakes_closed."""

    def __init__(self, name: str, data: dict):
        self.name = name
        self.exists = bool(data.get("inbox")) or bool(data.get("in_registry"))
        self.wakes_closed = bool(data.get("wakes_closed"))
        relaunch = data.get("relaunch")
        self.relaunch = "?" if relaunch is None else str(relaunch)
        text = next((data[k] for k in ("text", "message", "hint", "reason") if isinstance(data.get(k), str) and data[k]), "")
        why, self.reasons = [], []   # (kind, value): registry, relaunch, resume — the card words them in its own language
        if not data.get("in_registry"):
            why.append("not in the registry")
            self.reasons.append(("registry", ""))
        elif self.relaunch != "on":
            why.append("relaunch=%s" % self.relaunch)
            self.reasons.append(("relaunch", self.relaunch))
        if data.get("has_resume_session") is False:
            why.append("no session to resume")
            self.reasons.append(("resume", ""))
        self.text = text.strip() or "%s will not be woken when closed: %s — `aimost wake add %s --relaunch on`" % (
            name, ", ".join(why) or "ai-most says so", name)


def _entries(data) -> Dict[str, dict]:
    """{role: entry} from one of the answer's shapes: an array of entries, an object keyed by role (or holding such an
    object under `roles`), or a single entry. An entry of an array (or a single one) must carry `role` or `name` — one
    without is dropped, so its role is "missing from the answer", never "known"."""
    if isinstance(data, dict) and isinstance(data.get("roles"), (list, dict)):
        data = data["roles"]
    if isinstance(data, dict):
        if isinstance(data.get("role") or data.get("name"), str):
            data = [data]
        else:
            return {k: v for k, v in data.items() if isinstance(v, dict)}
    out: Dict[str, dict] = {}
    if isinstance(data, list):
        for e in data:
            key = e.get("role") or e.get("name") if isinstance(e, dict) else None
            if isinstance(key, str) and key:
                out[key] = e
    return out


def _parse(text: str) -> Optional[Dict[str, dict]]:
    """The entries of the answer: one JSON document, or one JSON object per line; None — not JSON at all."""
    try:
        return _entries(json.loads(text or ""))
    except ValueError:
        pass
    out: Dict[str, dict] = {}
    for line in (text or "").splitlines():
        if not line.strip():
            continue
        try:
            out.update(_entries(json.loads(line)))
        except ValueError:
            return None
    return out or None


BAD_NAME = re.compile(r"bad role name '([^']*)'")


def roles(cfg: dict, names: List[str]) -> Optional[Dict[str, Role]]:
    """`aimost inbox known <names> --json` as {name: Role}; None — ai-most cannot tell (and `NOTES` says so once). A role
    missing from an answer that did come is "cannot tell" for that role (the same line), never "known". A name ai-most
    refuses as a role name (exit 2, "bad role name '<x>'") cannot be an inbox: it is answered as a role that does not
    exist — the check fails on that actor — and the others are asked again without it."""
    unknown = ("ai-most cannot tell whether actors can be woken (no usable answer of `aimost inbox known`): the actors it "
               "does not answer for are taken as known")
    exe = path(cfg)
    if not exe or not names:
        return None  # no aimost at all: nothing can deliver anyway, and delivery says so where it fails
    refused: Dict[str, Role] = {}
    left = list(names)
    while left:
        p = run(["inbox", "known"] + left + ["--json"], exe=exe)
        bad = BAD_NAME.search((p.stderr or "") + (p.stdout or "")) if p is not None and p.returncode == 2 else None
        if bad and bad.group(1) in left:
            refused[bad.group(1)] = Role(bad.group(1), {})
            left.remove(bad.group(1))
            continue
        break
    if not left:
        return refused
    if p is None or p.returncode not in (0, 1):
        _note("known", unknown)
        return refused or None
    got = _parse(p.stdout)
    if got is None:
        _note("known", unknown)
        return refused or None
    if any(n not in got for n in left):
        _note("known", unknown)
    out = {n: Role(n, got[n]) for n in left if n in got}
    out.update(refused)
    return out


def alive(cfg: dict, name: str) -> bool:
    """Does a live session answer to this name? Unknown (no `inbox alive`) is False — see the module doc."""
    exe = path(cfg)
    p = run(["inbox", "alive", name], exe=exe) if exe else None
    if _unsupported(p):
        _note("alive", "aimost cannot say whether a session is alive (no `inbox alive`): a step of several performers "
                       "goes to the first listed one")
        return False
    return p.returncode == 0


def own_name(sid: str, cfg: Optional[dict] = None) -> str:
    """The calling session's name for ai-most (its role); "" — unknown (the caller falls back to the transcript).
    With `playbook.bridge: false` ai-most is not asked at all."""
    if cfg is not None and not path(cfg):
        return ""
    p = run(["inbox", "name", sid]) if sid else None
    return (p.stdout or "").strip() if p is not None and p.returncode == 0 else ""


def post_env(cfg: dict) -> dict:
    """The environment of a post: a session posts as itself; the timer and the hook (no session) as `playbook.bot`."""
    env: Dict[str, str] = dict(os.environ)
    if env.get("AIMOST_ROLE"):
        return env
    sid = env.get("CLAUDE_CODE_SESSION_ID", "")
    if sid and own_name(sid, cfg):
        return env
    bot = (cfg.get("playbook") or {}).get("bot") or "ai-playbooks"
    env["AIMOST_ROLE"] = bot
    return env


def sender(cfg: dict) -> str:
    """The account a call of `aimost api` is made as: the role it runs under, else the session's own name, else `playbook.bot`
    (the timer and the hook) — the account the plugin sees as the sender of a mark."""
    env = post_env(cfg)
    return env.get("AIMOST_ROLE") or own_name(env.get("CLAUDE_CODE_SESSION_ID", ""), cfg)


def put(cfg: dict, actor: str, text: str) -> bool:
    """Deliver `text` to the actor's inbox; ai-most wakes the actor (a live idle session is nudged, a closed one is
    resumed only if its registry entry says so — otherwise the owner is told "nobody to wake"). No `--via`."""
    exe = path(cfg)
    p = run(["inbox", "put", actor, text, "--from", "ai-playbooks", "--kind", "message"], exe=exe) if exe else None
    return p is not None and p.returncode == 0


def follow(cfg: dict, role: str, thread: str) -> None:
    exe = path(cfg)
    if exe:
        run(["inbox", "follow", role, thread], exe=exe)


def set_mode(cfg: dict, role: str, mode: str) -> None:
    exe = path(cfg)
    if exe:
        run(["inbox", "mode", role, mode], exe=exe)


CHANNEL_REFUSED = (2, 3, 8)  # ai-most: no such channel, a relay may not post there, the bot is not in it — nothing is posted


def channel_name(value: object) -> str:
    """A channel name as the bridge takes it: no capitals, no leading `~`; "" — not a channel name."""
    v = value.strip().lower() if isinstance(value, str) else ""  # people copy the name as the screen shows it, with capitals
    return v.lstrip("~") if re.fullmatch(r"~?[a-z0-9][a-z0-9_-]*", v) else ""


def plan_channel(cfg: dict) -> str:
    """The channel the plans' threads open in (`playbook.channel`), "" — where ai-most puts a new thread when none is set."""
    return channel_name((cfg.get("playbook") or {}).get("channel"))


WHY_MAX = 300  # ai-most: `--why` is one line of at most 300 characters


def reason(text: str) -> str:
    """A reason as `aimost post --why` takes it: one line, no control or format characters, at most WHY_MAX characters."""
    clean = "".join(" " if unicodedata.category(c) in ("Cc", "Zl", "Zp") else c for c in str(text or "")
                    if unicodedata.category(c) != "Cf")
    return " ".join(clean.split())[:WHY_MAX].strip()


_WHY: Dict[str, bool] = {}
_fell_back: List[str] = []  # the last thread post fell back after its channel refused it: channel and refusal, "" if not


def takes_why(exe: str, env: dict) -> bool:
    """Whether this ai-most knows `aimost post --why` — asked once per process of its own help (an ai-most before 0.2.35 dies with
    exit 2 on the flag, and nothing in its words names it). A help that cannot be read: yes, the current ai-most needs it."""
    if exe not in _WHY:
        out = run(["post", "--help"], env=env, exe=exe)
        said = ((out.stdout or "") + (out.stderr or "")) if out is not None and out.returncode == 0 else ""
        _WHY[exe] = "--why" in said or not said.strip()
    return _WHY[exe]


def fell_back() -> bool:
    """True when the last `post` opened its thread in the default place because its channel refused it."""
    return bool(_fell_back and _fell_back[-1])


def fell_back_said() -> str:
    """The channel and the refusal of the last `post` that fell back, as `post` printed them; "" — it did not fall back."""
    return _fell_back[-1] if _fell_back else ""


def _post_run(front: List[str], text: str, why: str, timeout: float, cfg: dict, exe: str) -> Optional[subprocess.CompletedProcess]:
    """One `aimost post`, with the reason when this ai-most knows the flag."""
    env = post_env(cfg)
    return run(["post"] + front + (["--why", why] if takes_why(exe, env) else []) + [text], timeout=timeout, env=env, exe=exe)


def post(cfg: dict, text: str, thread: str = "", new_thread: bool = False, timeout: float = 30, plain: bool = False,
         channel: str = "", *, why: str) -> Optional[subprocess.CompletedProcess]:
    """A chat post: into a thread, or as a new thread (in `channel` — the plan's own — else in the plans' channel when one is
    set). A post with neither is never sent: the tool writes to a person in a thread, not in a direct message, so there
    is no third place (None, as when ai-most is absent).
    `why` is the caller's own reason, built from its context ("run r1 of playbook p: …"): ai-most refuses a post that opens a
    thread, or goes into one where the role has no dialog, without it, and the post is lost. It is passed on every post."""
    why = reason(why)
    if not why:
        raise ValueError("a chat post needs its reason (why)")
    exe = path(cfg)
    if not exe or not (new_thread or thread):
        return None
    if not plain:  # a plain post (`--plain`: a quote or a log) is sent as it is — its text is never re-broken
        text = form.conform(text)  # ai-most refuses a post out of form, and a refused plan post is lost
    ch = (channel_name(channel) or plan_channel(cfg)) if new_thread else ""
    where = (["--channel", ch, "--new-thread"] if ch else ["--new-thread"]) if new_thread \
        else ["--thread", thread]
    out = _post_run((["--plain"] if plain else []) + where, text, why, timeout, cfg, exe)
    _fell_back.append("")
    if ch and out is not None and out.returncode in CHANNEL_REFUSED:  # refused before anything was posted: no thread twice
        said = (out.stdout or out.stderr).strip()[:120]
        print("aipb: the channel %s did not take the thread (%s) — it opens where ai-most puts a new thread"
              % (ch, said), file=sys.stderr)
        out = _post_run(["--new-thread"], text, why, timeout, cfg, exe)
        _fell_back[-1] = "the channel %s did not take the thread (%s)" % (ch, said)
    return out


def confirm(cfg: dict, spec_json: str, timeout: Optional[float] = None, wait: float = 3600, to: str = "", thread: str = "",
            as_json: bool = False) -> Optional[subprocess.CompletedProcess]:
    """The person's button. Exit code: 0 yes, 1 no, 2 no answer in time. `timeout` is passed on as `--timeout`."""
    exe = path(cfg)
    if not exe:
        return None
    args = ["confirm", "--spec", "-"] + (["--timeout", "%d" % timeout] if timeout else [])
    args += (["--to", to] if to else []) + (["--thread", thread] if thread else []) + (["--json"] if as_json else [])
    return run(args, timeout=wait, text=spec_json, env=post_env(cfg), exe=exe)


def confirm_by(p: Optional[subprocess.CompletedProcess]) -> Optional[str]:
    """Who pressed, from the stdout of `aimost confirm --json` — the ONE place that knows the contract
    (`{"by": "<login>", ...}`). None — unknown: an old ai-most (only the id), no output, not JSON, no `by`."""
    if p is None:
        return None
    try:
        data = json.loads(p.stdout or "")
    except ValueError:
        return None
    by = data.get("by") if isinstance(data, dict) else None
    return by.strip() if isinstance(by, str) and by.strip() else None


def confirm_record(p: Optional[subprocess.CompletedProcess]) -> str:
    """The id of the edge's press record, from the stdout of `aimost confirm --json` ("" — an ai-most that gives none)."""
    if p is None:
        return ""
    try:
        data = json.loads(p.stdout or "")
    except ValueError:
        return ""
    rec = data.get("record") if isinstance(data, dict) else None
    return rec.strip() if isinstance(rec, str) else ""


def confirm_person(cfg: dict, spec_json: str, to: str, thread: str, timeout: Optional[float] = None, wait: float = 3600
                   ) -> Tuple[Optional[subprocess.CompletedProcess], Optional[str]]:
    """The button for a person: `confirm --to <to> --thread <thread> --json`; ai-most posts a card into the owner's DM
    unless told a thread, and `--to` only mentions the person in a channel — so the plan's thread is where it goes. (the call, the presser's login or None). An ai-most that does
    not know `--json` refuses it before posting anything — then the same call is made once without it."""
    p = confirm(cfg, spec_json, timeout, wait, to=to, thread=thread, as_json=True)
    if p is not None and p.returncode == 2 and "unrecognized arguments" in (p.stderr or ""):
        return confirm(cfg, spec_json, timeout, wait, to=to, thread=thread), None
    kept = _those_who_can_press(p, to)
    if kept is not None:  # ai-most refused the card because some addressees cannot press it here: the others still get it
        p = confirm(cfg, spec_json, timeout, wait, to=",".join(kept), thread=thread, as_json=True)
    return p, confirm_by(p)


_ONLY_BY = re.compile(r"--to ((?:@[\w.-]+(?:, )?)+): .*pressed only by ((?:@[\w.-]+(?:, )?)+)")


def _those_who_can_press(p: Optional[subprocess.CompletedProcess], to: str) -> Optional[List[str]]:
    """The addressees of a refused card that may press it, from ai-most's refusal ("--to @a, @b: a confirmation of <role> is
    pressed only by @c, @d (…)", exit 2, nothing posted); None — it was not that refusal, or none of them may press (the
    refusal stands), or all may. The card is never widened: only addressees are dropped, and the person is told who."""
    if p is None or p.returncode != 2:
        return None
    m = _ONLY_BY.search((p.stderr or "") + "\n" + (p.stdout or ""))
    if not m:
        return None
    allowed = {x.strip().lstrip("@") for x in m.group(2).split(",")}
    asked = [x.strip() for x in to.split(",") if x.strip()]
    kept = [x for x in asked if x in allowed]
    if not kept or len(kept) == len(asked):
        return None
    print("aipb: the card goes to %s only; %s cannot press a card of this role on this server (ai-most's confirmers)"
          % (", ".join(kept), ", ".join(x for x in asked if x not in kept)), file=sys.stderr)
    return kept


def confirm_card(cfg: dict, spec_json: str, thread: str, timeout: Optional[float] = None, wait: float = 3600,
                 to: Sequence[str] = ()) -> Optional[subprocess.CompletedProcess]:
    """A card of ai-most's edge in a plan's thread: `confirm --spec - --thread <root> --json`. Exit code 0 yes (the answer
    on standard output: {"id", "answer", "by", "user_id", "record"}), 1 no, 2 no answer in time, 3 the session may not post,
    4 the description is not in form or the chat server failed. `to` — the logins the card is for (`--to`): without it ai-most
    asks only its own confirmers. When ai-most refuses the card because some addressees may not press it here, the same
    card is asked once more with only those who may press it (the refusal of none or of all stands)."""
    p = confirm(cfg, spec_json, timeout, wait, to=",".join(to), thread=thread, as_json=True)
    kept = _those_who_can_press(p, ",".join(to))
    if kept is not None:  # ai-most refused the card because some addressees cannot press it here: the others still get it
        p = confirm(cfg, spec_json, timeout, wait, to=",".join(kept), thread=thread, as_json=True)
    return p


PLUGIN_ID = "ai-playbooks"
METHODS = ("GET", "POST", "PUT", "PATCH", "DELETE")
# what an ai-most without the subcommand says: `aimost: unknown command 'api' (commands: …)` today, an argparse
# "invalid choice: 'api'" in earlier builds. The text must start the error output: a 5xx that merely quotes it is not
# an old ai-most
OLD_AIMOST = re.compile(r"\s*aimost: (?:unknown command 'api'|error: .*invalid choice: 'api')")
NO_API = "the shared mode needs a newer ai-most (this one has no `aimost api`)"


HTTP_STATUS = re.compile(r"\bHTTP ([1-5][0-9]{2})\b")  # `aimost api: HTTP 502`


class ApiResult:
    """The answer of `aimost api`. `kind`: ok (2xx) · client (4xx) · server (5xx, no answer, network) · refused (ai-most
    refused before the network) · usage · old (no such subcommand) · none (no aimost, or `playbook.bridge: false`)."""

    def __init__(self, kind: str, out: str = "", err: str = ""):
        self.kind, self.out, self.err = kind, out, err

    @property
    def ok(self) -> bool:
        return self.kind == "ok"

    def json(self):
        try:
            return json.loads(self.out)
        except ValueError:
            return None

    def reason(self) -> str:
        """One line for the person. A server that says why in its body (`error`) is named with those words, whatever the status."""
        body = self.json()
        said = body.get("error") if isinstance(body, dict) else None
        if not self.ok and isinstance(said, str) and said.strip():
            status = HTTP_STATUS.search(self.err or "")
            return reason("the server refused%s: %s" % (" (HTTP %s)" % status.group(1) if status else "", said))
        if self.kind == "none":
            return "the shared mode needs ai-most (`aimost` is not installed or the bridge is off)"
        if self.kind == "old":
            return NO_API
        if self.kind == "refused":
            last = ((self.err or "").strip().splitlines()[-1:] or ["no reason given"])[0]
            return ("ai-most refused the call: %s — the plugin `%s` must be a line of the `api-plugins` file in ai-most's "
                    "configuration folder" % (last, PLUGIN_ID))
        if self.kind == "server":
            return "the server is unreachable or failed: %s" % ((self.err or "").strip().splitlines()[-1:] or ["no answer"])[0]
        last = ((self.err or "").strip().splitlines()[-1:] or [""])[0]
        if self.kind == "usage":
            return "ai-most did not understand the call: %s" % (last or "usage error")
        return "the server refused: %s" % (last or "no reason given")


def site_url(cfg: dict) -> str:
    """The chat's site URL as the plugin tells it, "" when it does not (no `aimost`, no plugin, no answer, nothing set). A gap of ai-most:
    it has no call that names its server's public address, so the tool asks the plugin, which reads it from the server's own setting
    (the health route, `site_url`); asked once per process. The text is as the plugin gave it — `plan_links.base` judges whether it is
    an address."""
    exe = path(cfg)
    if not exe:
        return ""
    if exe not in _site:
        res = api(cfg, "GET", "/api/v1/health", timeout=5, grace=3)
        data = res.json() if res.ok else None
        got = data.get("site_url") if isinstance(data, dict) else None
        _site[exe] = got if isinstance(got, str) else ""
    return _site[exe]


def api(cfg: dict, method: str, route: str, body: Optional[str] = None, timeout: float = 20, grace: float = 10) -> ApiResult:
    """One `aimost api` call to a route of the plugin `ai-playbooks`: `route` is the part after `/plugins/ai-playbooks`
    (it starts with `/`); `body` goes to standard input as `--data -`. Only this plugin's routes can be reached. `timeout` is what
    `aimost api` is told for one operation; the process itself is given `grace` seconds more before it is killed."""
    if method not in METHODS or not route.startswith("/") or ".." in route or "//" in route or any(c.isspace() for c in route):
        raise ValueError("bad plugin route %s %r" % (method, route))
    exe = path(cfg)
    if not exe:
        return ApiResult("none")
    args = ["api", method, "/plugins/%s%s" % (PLUGIN_ID, route)] + (["--data", "-"] if body is not None else []) \
        + ["--timeout", "%d" % max(1, int(timeout))]
    p = run(args, timeout=timeout + grace, text=body, env=post_env(cfg), exe=exe)
    if p is None:
        return ApiResult("server", err="ai-most did not answer")
    err = p.stderr or ""
    if p.returncode == 0:
        return ApiResult("ok", p.stdout or "", err)
    if p.returncode == 1:
        return ApiResult("client", p.stdout or "", err)
    if p.returncode == 3:
        return ApiResult("refused", p.stdout or "", err)
    if p.returncode == 64:
        return ApiResult("usage", p.stdout or "", err)
    if p.returncode == 2 and OLD_AIMOST.match(err):
        return ApiResult("old", err=err)
    return ApiResult("server", p.stdout or "", err)


_LOGINS: Dict[str, Optional[Dict[str, str]]] = {}
BOT_NAME = re.compile(r"^[a-z0-9][a-z0-9._-]*$")


def _aimost_config_root() -> str:
    return os.environ.get("AIMOST_CONFIG_DIR") or os.path.join(
        os.environ.get("XDG_CONFIG_HOME") or os.path.join(os.path.expanduser("~"), ".config"), "aimost")


def connection(cfg: dict) -> str:
    """The name of the ai-most connection the share would use ("" when none: the bridge is off, no default connection, or the
    connection's file is not there). Read by names only, as `bot_logins` reads ai-most's configuration: no token is opened."""
    if not path(cfg):
        return ""
    root = _aimost_config_root()
    try:
        with open(os.path.join(root, "default"), encoding="utf-8") as f:
            conn = f.read().strip()
    except OSError:
        return ""
    if not re.fullmatch(r"[A-Za-z0-9._-]+", conn):
        return ""
    if not os.path.isfile(os.path.join(root, "connections", conn + ".env")):
        return ""
    return conn


ROLES = "/api/v1/playbooks/%s/roles"


def role_check(cfg: dict, playbook: str, names: Sequence[str], timeout: float = 20) -> Tuple[Optional[Dict[str, dict]], str]:
    """Ask the plugin whether its authority check accepts each role name for the playbook (D89):
    `GET /api/v1/playbooks/<playbook>/roles?names=<a,b,...>`. -> ({name: {"known": bool, "reason": str}}, "") or (None, why)
    when the plugin has no such route (an older plugin) or did not answer or its answer is not understood."""
    route = ROLES % urllib.parse.quote(playbook, safe="") + "?names=" + ",".join(urllib.parse.quote(n, safe="") for n in names)
    res = api(cfg, "GET", route, timeout=timeout)
    if not res.ok:
        return None, res.reason()
    data = res.json()
    bad = "the plugin's answer about the roles of %s is not understood" % playbook
    if not isinstance(data, dict) or not isinstance(data.get("roles"), list):
        return None, bad
    out: Dict[str, dict] = {}
    for e in data["roles"]:
        if not isinstance(e, dict) or not isinstance(e.get("name"), str) or not isinstance(e.get("known"), bool):
            return None, bad
        reason = e.get("reason") if isinstance(e.get("reason"), str) else ""
        out[e["name"]] = {"known": e["known"], "reason": reason}
    missing = [n for n in names if n not in out]
    if missing:
        return None, "the plugin's answer does not name %s" % ", ".join(missing)
    return out, ""


def bot_logins(cfg: dict) -> Optional[Dict[str, str]]:
    """{role: chat login of its bot} for the default connection of ai-most, read from its config directory by NAMES only: the
    files of `bots/<connection>/` name the roles that have a bot, the connection's `OWNER` is the bot prefix, and a bot's login is
    `<prefix>-<role>` (a role that already starts with `<prefix>-` is not prefixed twice). Lines of the connection file other than
    `OWNER` are skipped without being kept, and no token file is opened. Only this machine's `OWNER` is a prefix: a bot of another
    owner is not guessed. A bot made `--shared` has no prefix and is not seen here; the caller finds it by asking
    the chat for the bare role (`login_exists`). None — it cannot be read (no `aimost`, no default connection, no owner,
    no directory): the caller shows the plain name with no note. Used for the display and, advisory only, for the local refusal of a mark (`plan_run_marks`): the plugin judges every mark again."""
    if not path(cfg):
        return None
    root = _aimost_config_root()
    if root not in _LOGINS:  # once per process (a command, a timer pass): the files are read once, not once per step and post
        _LOGINS[root] = _read_logins(root)
    return _LOGINS[root]


_EXISTS: Dict[str, Optional[bool]] = {}


def login_exists(cfg: dict, login: str) -> Optional[bool]:
    """Whether `login` is a bot of the chat, asked of `aimost who` (an exact row `@<login> … [bot]`), once per process, as the role
    the tool posts as (`post_env`: the timer has no session, and `aimost who` needs a role). None — it could not be asked (no
    `aimost`, a failed call, a chat that did not answer: `aimost who` still exits 0 then): the caller shows the plain name.
    The guessed `<prefix>-<role>` of `bot_logins` is a candidate only: a login the chat does not know must never be mentioned
    (the post would be refused)."""
    if login in _EXISTS:
        return _EXISTS[login]
    out: Optional[bool] = None
    if path(cfg) and BOT_NAME.match(login):
        try:
            r = run(["who", login], timeout=20, env=post_env(cfg))
            if r is not None and r.returncode == 0 and "chat did not answer" not in (r.stderr or "") \
                    and re.search(r"(?m)^chat \(", r.stdout or ""):
                row = re.compile(BOT_ROW % re.escape(login))
                out = any(row.match(l) for l in r.stdout.splitlines())
        except Exception:
            out = None
    _EXISTS[login] = out
    return out


# a bot's row of `aimost who`, as it prints it: two spaces, `@login`, what is left of its column, the name (no bracket or
# parenthesis in it), the nickname in parentheses, `[bot]`, and the directory tag; a person's nickname or name that says "[bot]"
# does not fit
BOT_ROW = r"  @%s(?: +[^\[\]()\n]*?)?(?: \([^()\[\]\n]*\))? ?\[bot\](?: \[[^\[\]\n]*\])?$"


def _read_logins(root: str) -> Optional[Dict[str, str]]:
    try:
        with open(os.path.join(root, "default"), encoding="utf-8") as f:
            conn = f.read().strip()
        if not re.fullmatch(r"[A-Za-z0-9._-]+", conn):
            return None
        owner = ""
        with open(os.path.join(root, "connections", conn + ".env"), encoding="utf-8") as f:
            for line in f:
                if line.startswith("OWNER="):
                    owner = line.split("=", 1)[1].strip()
                    break
        roles = sorted(n for n in os.listdir(os.path.join(root, "bots", conn)) if not n.startswith("."))
    except OSError:
        return None
    if not BOT_NAME.match(owner):
        return None
    out = {}
    for r in roles:
        login = r if r.startswith(owner + "-") else "%s-%s" % (owner, r)
        if BOT_NAME.match(r) and BOT_NAME.match(login):
            out[r] = login
    return out
