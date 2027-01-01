"""Playbooks — agreed playbooks (playbook spec): one agreement by the person, then the steps run without questions.

A run lives in the plugin (the template is shared once; each run brings its own values):
  aipb playbook new <name> --concept <f>          a template: a concept with no values — read in place, shared once
  aipb playbook share <name>                      publish the playbook and its files to the Mattermost plugin (through `aimost api`)
                                             and mark the playbook shared; the page link is printed
  aipb playbook run <playbook> [NAME=value …] [--values-json <f>|-] --thread <id|link> [--on <n> --since <dur> --seen <dur>] [--json]   ask the plugin for a run
                                             of a shared playbook, no run folder; a person's Start on its page takes values too
  aipb playbook ask <name> [n]                    ask the person in the chat (the ai-most bridge): the agreement; with
                                             n — the ok of a person's step, or the yes/no of a person's condition
On this machine (a playbook never shared, or a plugin that cannot be reached; a shared playbook needs `--local "<why>"` on `new --run` and on `aipb playbook case`):
  aipb playbook new <name> [--from <file>]        a new playbook (a template, or the file's content; a file with `# include:` lines is a concept)
  aipb playbook new <name> --concept <f> --values <f>   a playbook of a concept and the values of one run — read in place
  aipb playbook new [<name>] --run <dir> [--local "<why>"] [--on <n> --since <dur> --seen <dur>] [--json]
                                             a run folder: values.env (+ its concept) and README.md, read in place;
                                             a concept with an `autorun:` block: a bot of its `by:` role inside the bounds
                                             gets the run agreed by the standing agreement — exit 0 agreed, 3 a
                                             draft (the reason), 1 refused; a concept with a `start:` block names its
                                             start condition: --on its number, --since how long it has held, --seen how
                                             long ago it was seen
  aipb playbook autorun-ask <name> [off]           a shared concept: the person's card that gives (or withdraws) its standing agreement on the server
  aipb playbook grant-ask --role <role> (--tag <t> | --folder <glob> | --name a,b,...) --term <dur> --thread <id|link>
                                             a role's own bot: the card that gives the role the right to run playbooks of a set
                                             (a tag, a folder glob or names) for a term — the Confirmers press it
  aipb playbook grant-ask --off <id> --thread <id|link>   a role's own bot: the card that withdraws its grant #<id>
  aipb playbook grants [--role <role>]             the grants of playbooks held on the server, newest first
  aipb playbook case <dir> --concept <f> [--values-json <f>|-] [--force] [--local "<why>"] [NAME=value …]   write a run folder
                                             (values.env with its concept line, README.md) — no state, no chat; then `new --run`
  aipb playbook concepts                          the concepts with an `autorun:` block and their standing agreement
  aipb playbook show <name> --card [<step>]       exactly what `ask` would send to the chat (posts, card, its check); nothing is sent
  aipb playbook show concept <name>               what the person agrees to when they allow a concept to run on its own
  aipb playbook render (--run <dir> | [--concept <f>] --values <f>) [--name <n>] [--format md]   no local state (CI)
  aipb playbook contract <name|run-id> [--json]  the contract identifier: the digest the agreement of the playbook is of (64 hex)
  aipb playbook contract --concept <f> [--values <f>] [--json]   the identifier of a concept file (with the values of a run)
  aipb playbook decide <name> <if> yes|no --proof "<…>"   answer a condition (its actor; a person's: /playbook agree …)
  aipb playbook check <name>                      what keeps the playbook from being agreed (code 1) — or nothing (code 0)
  aipb playbook set-value <name> NAME=value …     change a value of the run in place (no merge request); the concept's
                                             agreement stands, the approver that stood agrees the values
  aipb playbook relocate <name> (--run <dir> | --concept <f> --values <f>) [--dry-run]   the files moved: re-point the
                                             registration (only to files that are what the agreement holds; a journal line, the carry-over record, is appended when the digest changes)
  aipb playbook verify <name>                     read-only: the files on disk against the agreement, per file (code 0 / 1)
  aipb playbook show <name> [--full] | ls [--all]          the table with the marks and the agreement / all playbooks (--all: the archived ones too)
  aipb playbook archive <name>… [on|off]           shared playbooks (2 to 30 on one card): the person's card that archives it (hidden from the Playbooks tab, no new
                                             runs, history kept) or, with `off`, brings it back; in a list a trailing `on`/`off` is the state (`archive on other`, or `archive other on on` for a playbook named `on`)
  aipb playbook cancel <run-id> --why "<…>"        a run of the plugin that has not ended: a run that waits for its go is withdrawn by the bot that asked
                                             for it (no card); any other is cancelled on a person's card
  aipb playbook pause <run-id> <step> --why "<…>" --for <30m|1h>   hold the reminders (nudges and stand) of a step of a running run
                                             for 1m to 4h; only the actor of the step, through its bot; a mark of the step lifts the pause
  aipb playbook step <name> <n>                    a draft playbook: the author records or changes the step revision from the
                                             local file, without starting it (the plugin run: `step <run-id> <step>`)
  aipb playbook draft finish <name|run-id> --must <n>=<evidence> …   a draft playbook: the completion record — one evidence per
                                             Must: line, 1-based over them (the kinds a step's ensure takes); no card, no press;
                                             refused naming the criterion that lacks evidence or while a step is in an open attempt
  aipb playbook draft export <name|run-id> <dir> [--mode strict|flexible] [--inline-values]   a draft playbook: write the run's
                                             current revisions as an ordinary concept folder (playbook.md, values.env; with
                                             --inline-values the values are expanded in playbook.md and no values.env is written);
                                             a file operation only — it closes nothing and carries no mark or right
  aipb playbook start <name> <n> [--variant <name> --why "<…>"] [--rev <n>]   start step n — only inside the agreed playbook, only its
                                             actor, only after the steps it waits for; a step with variants names one; a draft's
                                             author starts the step text from the file, --rev <n> starts the recorded fixed revision
  aipb playbook choose <name> <n> <variant> --why "<…>"   a preliminary variant choice of a step in hand, not started
  aipb playbook done <name> <n> [--attempt <n> --variant <name>] --proof "<…>"   the step is done — a proof is required (a link, a number, an output)
  aipb playbook fail <name> <n> [--attempt <n> --variant <name>] --why "<…>" [--rolled-back]   the step failed: follows its "If not"
  aipb playbook take <name> <n> --why "<…>"       take a started step of several performers over from its holder
  aipb playbook stop <name> <n> --why "<…>"       stop the playbook at this step and ask the person
  aipb playbook wait <name> <n> [--attempt <n> --variant <name>] --why "<…>"   the step's require does not hold yet: it waits; repeat start when it does
  aipb playbook skip <name> <n> --why "<…>"       the step is not needed: it is skipped, the next step goes on
  aipb playbook watch                             one pass: steps running longer than their Within → the curator
  aipb playbook adopt <name>                      a shared playbook's local run becomes the plugin's when the plugin's fold of its lines
                                             equals the local one (else: the first step that differs); its marks then go through the plugin
  aipb playbook start|done|fail|take|stop|wait|skip|decide|choose <run-id> <step> …   mark a run the plugin made (`new --run` of a shared concept; id `run-…`):
                                             no local playbook is needed, the plugin judges the mark; `aipb playbook show <run-id>` reads it; a draft's
                                             `start <run-id> <step> [--rev <n>]` and `step <run-id> <step>` work as for a local draft file
  aipb playbook thread <name>                     the playbook's chat thread (created at the agreement when the bridge is)
  aipb playbook thread <name> <root> [--move]     use an existing thread (the 26-character id of its root post) as the playbook's thread;
                                             with --move, move a bound thread to another root (its earlier cards and notices stay in the old one)

The person agrees on the chat card (`aipb playbook ask <name>`, in the run's thread) and gives the "ok" of a person's step the same way
(`aipb playbook ask <name> <n>`). Only when the chat is unavailable: `/playbook agree <name>`, `/playbook agree <name> digest <12 hex>` (the digest `show` printed) and `/playbook agree <name> <n>`
typed in the terminal (applied by the plugin's prompt hook from the person's own prompt). No command here writes
an agreement — the one exception is `new --run` inside a standing agreement (`/playbook autorun <concept> [off]`, the
person's own verb, never a command). Inside a run folder the file names (`playbook.md`, the old `plan.md`, the ```playbook fence and the old ```plan one) are the format's own and
do not change.
Exit codes: 0 done; 1 refused (the reason); 2 usage; 3 (`new`) created as a draft.
"""

from __future__ import annotations

import os
import re
import sys
from typing import List, Optional, Set, Tuple

from . import bridge, config, plan_cards, plan_format, plan_guard, plan_links, plan_run_marks, plan_runs, plan_store, procs, session, state
from .lang import say as tr

TEMPLATE = """# Playbook: <title>
Goal: <one sentence: what is true when the playbook is done>

## Proposal
**Why.** <why the work is done>
**What changes.** <what is different afterwards>
**What does not change.** <what stays as it is>
**Risks.** <what can go wrong>
**Rollback.** <how to go back>

```playbook
step 0100-first
  who:     <session or role>
  say:     <one line for the person: what the step does, no command, no step name>
  do       <what is done>
  ensure   <checkable: a number, a link, a `command` exits 0, CI green, merged>
  else     fix 2

step 0200-second
  who:     <person>
  say:     <one line for the person>
  after:   0100-first
  ensure   "ok" from <person>
  else     stop
```
"""


def _fail(msg: str, code: int = 1) -> int:
    print("aipb playbook: " + msg, file=sys.stderr)
    return code


def _log(msg: str) -> None:
    state.log("playbook", msg)


def chat_bridge(cfg: dict) -> str:
    """The ai-most CLI, or "" — `playbook.bridge: false` keeps playbooks off the chat; no `aimost`: nothing is sent."""
    return bridge.path(cfg)


def people(cfg: dict) -> Set[str]:
    return set((cfg.get("playbook") or {}).get("people") or [])


ACTOR_NAME = re.compile(r"^[A-Za-z0-9][A-Za-z0-9._@-]*$")


class Known:
    """The actors of a playbook, as ai-most knows them (`aimost inbox known`): a role with an inbox or a registry entry
    exists, one with neither does not, and the check fails on it — whatever `playbook.people` or a role file says. A person
    (`playbook.people`) is not an ai-most session and is never asked about. Where ai-most cannot tell (no `aimost`, no such
    subcommand, an error, a role missing from the answer) a plausible name is taken as known and `bridge.NOTES` says so
    once — a warning, not a failure. `warnings` lists, per actor, what ai-most says about waking it when it is closed."""

    def __init__(self, cfg: dict):
        self.cfg = cfg
        self.seen: dict = {}  # name -> bridge.Role, or None when ai-most did not say

    def _ask(self, names) -> None:
        todo = [n for n in names if n and n not in self.seen]
        if todo:
            got = bridge.roles(self.cfg, todo)
            for n in todo:
                self.seen[n] = (got or {}).get(n)

    def __contains__(self, name) -> bool:
        if name in people(self.cfg):  # a person is nobody to ask ai-most about
            return True
        if not ACTOR_NAME.match(name or ""):  # a template's `<session or role>` is nobody, whatever ai-most can tell
            return False
        self._ask([name])
        r = self.seen.get(name)
        return True if r is None else r.exists

    def __iter__(self):
        return iter(self.names)

    def unwoken(self, actors) -> list:
        """[(actor, reasons)] of the actors that exist but are not woken when closed, `reasons` as ai-most says them
        (`bridge.Role.reasons`)."""
        self._ask(actors)
        return [(a, self.seen[a].reasons) for a in sorted(actors) if self.seen.get(a) is not None and self.seen[a].exists
                and not self.seen[a].wakes_closed]

    def warnings(self, actors) -> List[str]:
        self._ask(actors)
        out = []
        for a in sorted(actors):
            r = self.seen.get(a)
            if r is None:
                continue
            if r.exists and not r.wakes_closed:
                out.append(r.text)
        return out


def known_actors(cfg: dict) -> Known:
    return Known(cfg)


def caller() -> Tuple[str, str, str]:
    """(session name, its role, session id) of the calling session. The name is its ai-most role (`aimost inbox name`),
    else the custom title of its transcript; the role of a copy (`claude --agent <role> -n <name>`) is the `--agent` of
    the claude process above this one — never a name it was resumed or titled by (`resumed_role` only refuses)."""
    sid = os.environ.get("CLAUDE_CODE_SESSION_ID", "")
    if not sid:
        return "", "", ""
    name = bridge.own_name(sid, config.load()) or session.title(sid)
    pid = procs.claude_ancestor()
    args = procs.cmdline(pid) if pid else []
    return name, procs.flags(args)["agent"], sid


def resumed_names(args: List[str], sid: str = "") -> List[str]:
    """The names a claude process resumed without `--agent` goes by (the name resumed, `-n`, the session's own name and
    title); [] — it was not resumed or it goes by none."""
    f = procs.flags(args)
    if f["resume"] is None and not f["cont"]:
        return []
    cfg = config.load()
    names: List[str] = []
    for n in (f["resume"], f["name"], bridge.own_name(sid, cfg) if sid else "", session.title(sid) if sid else ""):
        if n and n not in names:
            names.append(n)
    return names


def resumed_role(args: List[str], sid: str = "") -> Tuple[str, bool]:
    """(role, cannot_tell) of a claude process resumed without `--agent` (`claude --resume <sid or name>`, `-r`, `--continue`,
    `-c`): a role session restarted that way has no `--agent` above it. ai-most cannot say which role owns a session id —
    `inbox name <sid>` answers with the session's title — so the names it goes by (`resumed_names`) are asked of `inbox
    known`. This only REFUSES a verb; it never credits a role (`caller` takes the role from `--agent` alone — a title is
    not a role). ("", False) — not resumed, or no name is a role. cannot_tell — ai-most is installed but gave no answer
    for ANY of the names (none, or one missing from the answer): the callers that grant refuse on it."""
    names = resumed_names(args, sid)
    cfg = config.load()
    if not names or not bridge.path(cfg):
        return "", False
    got = bridge.roles(cfg, names)
    if got is None or any(n not in got for n in names):
        return "", True
    return next((n for n in names if got[n].exists), ""), False


def heads_up(cfg: dict, name: str, known: Optional[Known] = None) -> List[str]:
    """Lines the person should see before agreeing (also printed by `check`, `show` and the chat ask): what ai-most says
    about waking each session actor when it is closed, and — once — that it cannot tell, if it cannot."""
    text, plan, errors = plan_store.read(name)
    if plan is None:
        return []
    out = (known or known_actors(cfg)).warnings(session_actors(cfg, plan))
    return out + ([bridge.note("known")] if bridge.note("known") else [])


def load(name: str):
    """(text, plan, sha, state) or raises ValueError with the reason."""
    if not plan_store.valid(name):
        raise ValueError("bad playbook name %r — [a-z0-9][a-z0-9-]*" % name)
    text, plan, errors = plan_store.read(name)
    if text is None:
        raise ValueError("no playbook %r (aipb playbook new %s)%s" % (name, name, (": " + "; ".join(errors)) if errors else ""))
    if errors:
        raise ValueError("playbook %r does not parse: %s" % (name, "; ".join(errors)))
    sha, parts = plan_store.digests(name, text)
    recs, shared = plan_runs.visible(name, plan_store.journal(name)), None
    from . import plan_share
    if plan_share.is_shared(name):  # the agreement of a shared playbook is the server's (playbook-mattermost, stage 2)
        recs, shared = plan_share.overlay(config.load(), name, recs)
        parts = None  # one agreement of the whole version
    if plan.get("mode") == "draft":
        plan = plan_store.draft_plan(plan, recs)
    st = plan_store.fold(plan, recs, sha, parts, name=name)
    if shared is not None:
        st["shared"] = shared
    src = plan_store.source(name)
    if src and st["agreed"] and not st["current"]:
        from . import plan_source
        st["changed_files"] = plan_source.changed(src, st["agreed"])
    if st["agreed"] and not st["current"] and shared is None and st["agreed"].get("sha") == plan_store.v1_digest(name, text):
        st["v1"] = True  # the files are what the person agreed to; only the digest's form has changed
    return text, plan, sha, st


def verify(name: str) -> int:
    """Read-only: does what is on disk now match what the person agreed? One line per file; exit 0 / 1. A step that runs
    a script calls it first — `start` checked the digest when the step began, this checks it again at the moment."""
    try:
        text, plan, sha, st = load(name)
    except ValueError as e:
        return _fail(str(e))
    if not st["agreed"]:
        print("aipb playbook: %s is not agreed" % name, file=sys.stderr)
        return 1
    src = plan_store.source(name)
    if src:
        from . import plan_source
        bad = {w.split(" ")[0] for w in plan_source.changed(src, st["agreed"])}
        for k in plan_source.keys(src):
            print("%-8s %s  %s" % ("ok" if k not in bad else "DIFFERS", k, src[k]))
    if st["current"]:
        print("verify %s: matches the agreement of %s" % (name, st["agreed"].get("t")))
        return 0
    print("verify %s: does NOT match the agreement — %s" % (name, "; ".join(st.get("changed_files") or ["changed"])),
          file=sys.stderr)
    return 1


def channels(cfg: dict) -> object:
    """`playbook.channels` as configured (None — absent): the channels a plan may name in `Channel:`; `check` judges it."""
    return (cfg.get("playbook") or {}).get("channels")


def session_actors(cfg: dict, plan: dict) -> set:
    """The sessions a playbook hands work to: every performer that is not a person, and the curator."""
    out = {x for s in plan["steps"] for x in plan_format.performers(s["who"]) if x and x not in people(cfg)}
    if plan.get("curator"):
        out.add(plan["curator"])
    return out


def problems(cfg: dict, name: str, known: Optional[Known] = None, warnings: Optional[List[str]] = None) -> List[str]:
    text, plan, errors = plan_store.read(name)
    if text is None:
        return errors or ["no playbook %r" % name]
    if errors:
        return errors
    words = (cfg.get("playbook") or {}).get("check_words") or []
    known = known or known_actors(cfg)
    known._ask(session_actors(cfg, plan))  # one question to ai-most for all of them
    out = plan_format.check(plan, known, people(cfg), words, channels(cfg))
    if is_template(name):  # the placeholders are what a run gives its values to
        out = [x for x in out if "unexpanded ${" not in x]
    from . import plan_share
    if plan_share.is_shared(name):  # who may press is the server's answer (the line, else the name's owner), not this machine's list
        out = [x for x in out if not x.startswith("Approvers:")]
    src = plan_store.source(name)
    if src and src.get("concept"):
        from . import plan_autorun, plan_values
        out += plan_autorun.run_problems(cfg, src, warnings)
        try:
            agreed_state = load(name)[3]
        except ValueError:
            agreed_state = None
        out += plan_values.problems(src, name, agreed_state, plan)
    return out


def _step(plan: dict, n: str) -> Optional[dict]:
    """A step by its number (table) or id (`preflight`, `gateway[gw-2]`)."""
    return next((s for s in plan["steps"] if str(s["num"]) == str(n).strip()), None)


def _waits_for(st: dict, s: dict) -> List:
    return [a for a in s["after"] if st["marks"].get(a) not in plan_store.DONE]


def _agreement_refusal(plan: Optional[dict], st: dict, name: str = "") -> str:
    line = _agreement_line(st)
    if (plan or {}).get("mode") == "draft":
        line += " — the draft's right ended; renew it with /playbook agree %s" % (name or "the playbook")
    return line


def _agreement_line(st: dict) -> str:
    a = st["agreed"]
    sh = st.get("shared")
    if sh is not None and (not a or not st["current"]):
        why = sh.get("note") or ""
        if a:
            what = st.get("changed_files") or []
            why = "%s after the agreement of %s on the server" % (", ".join(what) if what else "changed", a.get("t"))
        elif sh.get("ended"):
            why = "the agreement of version %s ended: %s%s" % (sh["ended"].get("version"), sh["ended"].get("ended_why"),
                                                               ("; unchanged steps: " + ", ".join(sh["carried"])) if sh.get("carried") else "")
        return "not agreed%s — a shared playbook is agreed by a person's press on the card in its thread: aipb playbook ask <name>" % (
            (" (" + why + ")") if why else "")
    if not a:
        return "not agreed (draft) — the person agrees with /playbook agree <name> or aipb playbook ask <name>"
    if st.get("v1"):
        return "not agreed: the agreement of %s was agreed under digest v1: agree again (the files are as they were; digest v2 names them differently)" % a.get("t")
    if not st["current"]:
        what = st.get("changed_files") or []
        pend = st.get("pending") or []
        part = " (the agreement of the %s stands)" % ("concept" if pend == ["values"] else "values") if len(pend) == 1 else ""
        return "not agreed: %s after the agreement of %s — the person agrees again%s" % (
            ", ".join(what) if what else "changed", a.get("t"), part)
    if a.get("via") == "autorun":
        return "agreed by autorun (standing agreement of %s @%s), started by %s · %s · @%s" % (
            a.get("standing_by"), (a.get("standing") or "")[:8], a.get("by"), a.get("t"), (a.get("sha") or "")[:8])
    return "agreed by %s · %s · %s · @%s" % (a.get("by"), a.get("via"), a.get("t"), (a.get("sha") or "")[:8])


def origin(st: dict, cfg: Optional[dict] = None) -> str:
    """" (agreed by autorun: …)" for a run agreed by a standing agreement, else "" — added to what the person is told."""
    a = (st or {}).get("agreed") or {}
    if a.get("via") != "autorun":
        return ""
    return tr(cfg, "origin", a.get("standing_by"), (a.get("standing") or "")[:8], a.get("by"))


def _autorun_draft(name: str) -> Optional[dict]:
    """The record of a run that autorun created as a draft (the last one), else None."""
    return next((r for r in reversed(plan_store.journal(name)) if r.get("ev") == "autorun-draft"), None)


def _note_shown(name: str, sha: str) -> None:
    """Remember the digest the person was just shown: the terminal `agree` records only what was read (D76)."""
    try:
        with open(os.path.join(state.state_dir("shown"), name), "w", encoding="utf-8") as f:
            f.write(sha[:12] + "\n")
    except OSError as e:
        _log("%s shown digest: %r" % (name, e))


def _shown(name: str) -> str:
    """The digest last shown for `name` ("" — nothing was shown)."""
    try:
        with open(os.path.join(state.state_dir("shown"), name), encoding="utf-8") as f:
            return f.read().strip()
    except OSError:
        return ""


def show(name: str, full: bool = False) -> int:
    try:
        text, plan, sha, st = load(name)
    except ValueError as e:
        return _fail(str(e))
    src = plan_store.source(name)
    if src and src.get("concept"):
        from . import plan_autorun
        for w in plan_autorun.by_warnings(config.load(), src["concept"]):
            print("aipb playbook: " + w, file=sys.stderr)
    whole = full or (plan.get("format") == "blocks" and st["status"] in ("draft", "changed"))
    if whole:
        # what the person agrees to: the case's README, then the plan as it will run — with the real names and addresses
        readme = _readme(src)
        if readme:
            print(readme.rstrip("\n"))
            print("=" * 40)
        print(text.rstrip("\n"))
        print("-" * 40)
    if src:
        from . import plan_source
        shas = plan_source.files(src)
        for k in plan_source.keys(src):
            print("%-8s %s  sha256 %s" % (k, src[k], shas[k] or "MISSING"))
    print("playbook %s — %s" % (name, plan["title"]))
    link = plan_links.about(config.load(), name)
    if link:
        print("link: " + link)
    print("Goal: " + plan["goal"])
    if plan.get("mode") in ("flexible", "draft"):
        print(mode_line(plan))
    if plan.get("mode") == "draft":
        from . import plan_draft
        for l in plan_draft.frame_lines(plan):
            print(l)
    if plan.get("channel"):
        print("Channel: " + (bridge.channel_name(plan["channel"]) or plan["channel"]))
    print(_agreement_line(st))
    print("digest " + sha[:12])
    if whole:  # a table that left out Done when, If not, notes and Approvers is not what the person read
        _note_shown(name, sha)
    from . import plan_values
    changed_values = plan_values.since_agreed(name, st)
    if changed_values:
        print(tr(config.load(), "values.changed", plan_values.say(config.load(), changed_values)))
    d = _autorun_draft(name)
    if d and not st["current"]:
        print("autorun: created by %s as a draft — %s" % (d.get("by"), d.get("reason")))
    if st["status"] in ("draft", "changed"):
        for note in heads_up(config.load(), name):
            print("aipb playbook: warning: " + note, file=sys.stderr)
    width = max([len(str(s["num"])) for s in plan["steps"]] + [2])
    for s in plan["steps"]:
        n = s["num"]
        extra = st["why"].get(n) or ""
        if isinstance(s.get("loop"), str):
            info = (st.get("loops") or {}).get(s["loop"]) or {}
            if info.get("iter"):
                extra = ("iteration %d" % info["iter"]) + (" · " + extra if extra else "")
        elif s.get("kind") == "while":
            info = (st.get("loops") or {}).get(n) or {}
            extra = ("loop pass %d, %s" % (info.get("iter", 0), info.get("phase", ""))) + (" · " + extra if extra else "")
        h = st["holder"].get(n) if len(plan_format.performers(s["who"])) > 1 and st["marks"][n] in ("run", "rollback") else None
        if h:
            extra = ("held by %s" % h.get("as")) + (" · " + extra if extra else "")
        # a block step: what will count as done matters more before the agreement than how
        what = s["what"] if plan.get("format") != "blocks" else (
            ("%s — variants: %s" % (n, ", ".join(s["variants"])) if s.get("variants") else
             "%s — ensure: %s" % (n, " ".join(s["done"].split())[:90])) if s.get("kind") not in ("if", "while") else s["what"])
        print((" %s %2d  %-14s %s%s" if isinstance(n, int) else " %s " + "%%-%ds" % width + "  %-14s %s%s") % (
            plan_store.MARKS[st["marks"][n]], n, s["who"], what,
                                        ("  — " + extra) if extra else ""))
    print(_summary(plan, st))
    if plan.get("mode") == "draft":
        fin = next((r for r in reversed(plan_store.journal(name)) if r.get("ev") == "finish" and r.get("sha") == sha), None)
        if fin:
            print("draft finished by %s: %s" % (fin.get("by") or "?", fin.get("proof") or ""))
    cur = current_step_num(plan, st)
    for s in plan["steps"]:
        n = s["num"]
        if not s.get("variants"):
            continue
        if n == cur:
            ra = plan_store.round_attempt(plan, plan_store.journal(name), sha, str(n), name=name)
            if ra["open"]:
                print("  step %s variants: %s — chosen: %s · attempt %d" % (
                    n, ", ".join(s["variants"]), ra["variant"], ra["attempt"]))
            elif ra["choice"]:
                print("  step %s variants: %s — choice: %s (not started)" % (
                    n, ", ".join(s["variants"]), ra["choice"]))
            else:
                print("  step %s variants: %s" % (n, ", ".join(s["variants"])))
    return 0


def mode_line(plan: dict) -> str:
    """`Mode: flexible — N variants in M steps` or `Mode: draft`: the mode line of `check`, `show` and `render` (D9, D12)."""
    if plan.get("mode") == "draft":
        return "Mode: draft"
    from . import plan_blocks
    n, m = plan_blocks.variant_stats(plan)
    return "Mode: flexible — %d variants in %d steps" % (n, m)


def current_step_num(plan: dict, st: dict) -> str:
    """The step in hand of a run: the one that runs, else the first that waits and is ready (a recovery too)."""
    for s in plan["steps"]:
        if st["marks"].get(s["num"]) in ("run", "rollback"):
            return s["num"]
    if st.get("status") in ("done", "stopped", "draft", "changed"):
        return ""
    for s in plan["steps"]:
        if st["marks"].get(s["num"]) == "wait" and plan_store.step_ready(plan, st, s):
            return s["num"]
    for s in plan["steps"]:
        if s.get("kind") == "recovery" and st["marks"].get(s["num"]) == "wait" and plan_store.step_ready(plan, st, s):
            return s["num"]
    return ""


def ready(plan: dict, st: dict) -> List[dict]:
    """Steps (and conditions) that may start now: waiting, with every step of After done or skipped and their loop in a phase that lets them."""
    return [s for s in plan["steps"] if plan_store.step_ready(plan, st, s)]


def _summary(plan: dict, st: dict) -> str:
    if st["status"] in ("draft", "changed"):
        return "status: " + st["status"]
    if st["status"] == "done":
        return "status: done"
    stopped = [s for s in plan["steps"] if st["marks"][s["num"]] == "stop"]
    recovering = [s for s in plan["steps"] if s.get("kind") == "recovery" and st["marks"][s["num"]] in ("wait", "run")]
    if stopped:
        s = stopped[0]
        return "stopped at step %s «%s» (%s): %s%s" % (plan_cards.name(s), plan_cards.spoken(s), s["who"], st["why"][s["num"]], "".join(
            " · recovering: %s (%s)" % (r["num"], r["who"]) for r in recovering))
    running = [s for s in plan["steps"] if st["marks"][s["num"]] in ("run", "rollback")]
    parts = ["running: step %s «%s» (%s)" % (plan_cards.name(s), plan_cards.spoken(s), s["who"]) for s in running]
    parts += ["waits for: step %s «%s» (%s)" % (plan_cards.name(s), plan_cards.spoken(s), s["who"]) for s in ready(plan, st)]
    return " · ".join(parts) or "status: " + st["status"]


def ls(show_all: bool = False, cfg: Optional[dict] = None) -> int:
    from . import plan_lifecycle, plan_share
    names = plan_store.names()
    archived = plan_lifecycle.archived_names(cfg if cfg is not None else config.load()) if any(plan_share.is_shared(n) for n in names) else None  # one question to the server
    hidden = 0
    for n in names:
        if archived and n in archived and plan_share.is_shared(n) and not show_all:
            hidden += 1
            continue
        try:
            _, plan, _, st = load(n)
            d = _autorun_draft(n)
            tag = ("  [autorun by %s]" % st["agreed"].get("by")) if (st["agreed"] or {}).get("via") == "autorun" else (
                ("  [autorun draft by %s]" % d.get("by")) if d and not st["agreed"] else "")
            if archived and n in archived and plan_share.is_shared(n):
                tag += "  [archived]"
            print("%-28s %-8s %s%s" % (n, st["status"], plan["title"], tag))
        except ValueError as e:
            print("%-28s %-8s %s" % (n, "broken", e))
    if hidden:
        print("(%d archived playbook%s not shown: `aipb playbook ls --all` lists them)" % (hidden, "" if hidden == 1 else "s"))
    return 0


def _matched(cfg: dict, s: dict) -> str:
    """The listed performer the caller is (by session name first, then by role); "" — none."""
    name, role, _ = caller()
    for x in plan_format.performers(s["who"]):
        if x and x in (name, role):
            return x
    return ""


def _actor_check(cfg: dict, s: dict) -> Optional[str]:
    names = plan_format.performers(s["who"])
    if s["who"] in people(cfg) or (len(names) == 1 and names[0] in people(cfg)):
        return "step %s is %s's (a person's step — the person gives the ok: aipb playbook ask <playbook> %s, or /playbook agree <playbook> %s if the chat is unavailable)" % (
            s["num"], s["who"], s["num"], s["num"])
    name, role, _ = caller()
    if not name:
        return "call it from a named Claude Code session"
    if not _matched(cfg, s):
        return "step %s is %s's" % (s["num"], s["who"])
    return None


def _guard(cfg: dict, name: str, n: str, ev: str):
    """(plan, sha, state, step) when the caller may take the mark `ev` of step n now (its mark and its holder: `plan_guard`, the table
    the plugin's marks route applies too), else raises ValueError."""
    text, plan, sha, st = load(name)
    if not st["current"]:
        raise ValueError(_agreement_refusal(plan, st, name))
    s = _step(plan, n)
    if not s:
        raise ValueError("no step %s in playbook %s" % (n, name))
    err = _actor_check(cfg, s)
    if err:
        raise ValueError(err)
    mark = st["marks"][s["num"]]
    why = plan_guard.state_refusal(st, s, ev, _matched(cfg, s), plan=plan)
    if why == "taken":
        h = st["holder"].get(s["num"])
        if ev == "start":
            raise ValueError("step %s is started by %s" % (s["num"], h.get("as")))
        raise ValueError("step %s is now %s's" % (s["num"], h.get("as")))
    if why and (ev == "start" or ev == "skip" or (ev in ("done", "fail") and mark == "wait")) and s.get("kind") in ("if", "while"):
        raise ValueError("%s is a condition, not a step — decide it: aipb playbook decide %s %s yes|no --proof \"…\""
                         % (s["num"], name, s["num"]))
    if why and ev in ("done", "fail") and mark == "wait" and s.get("confirm") == "yes":
        raise ValueError("step %s is a Confirm step: it starts first — the person's go is asked at its start" % s["num"])
    if why and mark == "off":
        raise ValueError("%s is a recovery — it runs only when a step fails into it (else run %s)" % (s["num"], s["num"]))
    if why and mark == "skip":
        raise ValueError("step %s is skipped" % s["num"])
    if why and ev == "wait" and s.get("kind") in ("if", "while"):
        raise ValueError("%s is a condition, not a step — it takes no wait (decide it: aipb playbook decide %s %s yes|no --proof \"…\")"
                         % (s["num"], name, s["num"]))
    if why and ev == "decide" and s.get("kind") == "if":
        raise ValueError("condition %s was decided" % s["num"])
    if why and ev == "wait" and not (s.get("require") or "").strip() and not ((plan or {}).get("frame") or {}).get("require"):
        raise ValueError("step %s has nothing to wait for: it has no require" % s["num"])
    if why:
        raise ValueError("step %s is %s (%s)" % (s["num"], mark, plan_store.MARKS[mark]))
    return plan, sha, st, s


def _edge_sid(via: str, by: str, record: str) -> str:
    """The session of a person's act, which has no session of hers: the press itself — one per press, so that the key of a resend
    (step, ev, sid) holds and two presses are two marks. Without a press record (the terminal) it is her login on that way in."""
    return "edge:%s" % record if record else "%s:%s" % (via, by)


def _record(name: str, ev: str, s: dict, sha: str, plan: Optional[dict] = None, **kw) -> dict:
    who, _, sid = caller()
    extra = {"as": _matched({}, s)} if len(plan_format.performers(s["who"])) > 1 else {}
    mode = (plan or {}).get("mode") or "strict"
    if mode == "draft":
        cur = plan_store.draft_revisions(plan_store.journal(name)).get(str(s["num"]))
        if cur and "rev" not in kw:
            kw = dict(kw, rev=cur["rev"], fp=cur["fp"])
    rec = plan_store.append(name, dict({"ev": ev, "step": s["num"], "by": who, "sid": sid, "sha": sha,
                                        "sfp": plan_store.step_fp(s, mode), "via": "cli"},
                                       **extra, **kw))
    _log("%s %s step %s by %s%s" % (name, ev, s["num"], who,
                                   (": " + (kw.get("proof") or kw.get("why") or "")) if kw else ""))
    return rec


def _after_mark(cfg: dict, name: str) -> None:
    """Hand the work over after a mark (plan spec: "The tool hands the work over")."""
    try:
        from . import plan_handover
        plan_handover.notify(cfg, name)
        plan_handover.order_ready_cards(cfg, name)  # the person's card now, not at the next timer pass
    except ImportError:
        pass
    except Exception as e:  # a failed delivery never undoes a mark
        _log("%s handover: %r" % (name, e))


def bind_thread(cfg: dict, name: str, root: str, move: bool = False) -> int:
    """Make an existing chat thread (its root post id) the plan's thread: its cards and notices go there, none is created;
    the curator and the actors follow it. A plan that already has another thread is refused (its open cards stay there),
    unless `move`: then a new thread record moves it to `root`, its earlier cards and notices staying in the old thread."""
    from . import plan_handover
    if not re.fullmatch(r"[a-z0-9]{26}", root or ""):
        return _fail("not a thread id (the 26-character id of the root post): %r" % root)
    try:
        text, p, sha, st = load(name)
    except ValueError as e:
        return _fail(str(e))
    old = ""
    with plan_store.locked(name):
        have = plan_handover.thread_of(name)
        if have != root:
            if have and not move:
                return _fail("%s already has the thread %s; its open cards and reminders are there — nothing was changed" % (name, have))
            old = have
            plan_store.append(name, {"ev": "thread", "root": root, "sha": sha})
    if chat_bridge(cfg):
        plan_handover.follow_thread(cfg, p, root)
    if old:
        print("aipb playbook: %s now uses the thread %s (moved from %s; its earlier cards and notices stay there)" % (name, root, old))
    else:
        print("aipb playbook: %s now uses the thread %s" % (name, root))
    return 0


def _refusals(tuple_result: bool = False):
    """A mark of a run of the plugin that the plugin refuses (or a start with no plugin to ask) is the command's answer, not a crash."""
    import functools

    def deco(fn):
        @functools.wraps(fn)
        def inner(*a, **k):
            try:
                return fn(*a, **k)
            except plan_runs.MarkError as e:
                return (False, str(e)) if tuple_result else _fail(str(e))
        return inner
    return deco


@_refusals()
def start(cfg: dict, name: str, n: str, variant: str = "", why: str = "", rev: int = 0) -> int:
    with plan_store.locked(name):
        return _start(cfg, name, n, variant, why, rev)


def _start(cfg: dict, name: str, n: str, variant: str = "", why: str = "", rev: int = 0) -> int:
    _ftext, fplan, _ferrs = plan_store.read(name)
    if fplan and fplan.get("mode") == "draft":
        return _draft_start(cfg, name, n, rev, variant, why)
    if rev:
        return _fail("--rev is for a draft playbook", 2)
    try:
        plan, sha, st, s = _guard(cfg, name, n, "start")
    except ValueError as e:
        return _fail(str(e))
    return _start_tail(cfg, name, n, variant, why, plan, sha, st, s)


def _start_tail(cfg: dict, name: str, n: str, variant: str, why: str, plan: dict, sha: str, st: dict, s: dict,
                rev: int = 0, fp: str = "") -> int:
    missing = _waits_for(st, s)
    if missing:
        return _fail("step %s waits for step %s — not done yet" % (s["num"], ", ".join(str(a) for a in missing)))
    lw = plan_store.loop_wait(plan, st, s)
    if lw:
        return _fail(lw)
    where = plan_format.window_state(s.get("not_before") or "", s.get("not_after") or "", state.now(), _begun(name, sha))
    if where != "open":  # the rule the plugin applies too (design.md, Decision 24)
        return _fail("step %s is not started %s its window (not-before %s, not-after %s)" % (
            s["num"], "before" if where == "before" else "after", s.get("not_before") or "-", s.get("not_after") or "-"))
    vs = s.get("variants") or {}
    ra, att_new, chosen = None, 0, ""
    if not vs and variant:
        return _fail("step %s has no variants: --variant is for a step with variants" % s["num"])
    if vs:
        ra = plan_store.round_attempt(plan, plan_store.journal(name), sha, str(s["num"]), name=name)
        chosen = variant or ra["choice"]
        if not chosen:
            return _fail("the step has variants: name one — variant %s" % ", ".join(vs))
        if chosen not in vs:
            return _fail("the step has no variant %r — its variants: %s" % (chosen, ", ".join(vs)))
        if not why.strip():
            return _fail("why is required for start", 2)
        att_new = ra["attempt"] + 1
    if s.get("confirm") == "yes" and not (go_given(name, s["num"], sha, plan) or group_go(plan, name, s, sha)):
        if not ask_go(cfg, name, plan, s, sha):
            return _fail("step %s needs the person's go at its start — the person: the chat button (aipb playbook ask %s %s), or /playbook agree %s %s if the chat is unavailable"
                         % (s["num"], name, s["num"], name, s["num"]))
    _set_mode(cfg, plan, s)
    extra = {"rev": rev, "fp": fp} if rev else {}
    if vs:
        _record(name, "start", s, sha, plan, value=chosen, round=ra["round"], attempt=att_new, why=why.strip(), **extra)
    else:
        _record(name, "start", s, sha, plan, **extra)
    if s.get("require"):
        print(plan_run_marks.require_hint(name, s["num"], s["require"]))
    for rq in ((plan.get("frame") or {}).get("require") or []) if plan.get("mode") == "draft" else []:
        print(plan_run_marks.require_hint(name, s["num"], rq))
    do_text = s.get("do", "") if not vs else vs[chosen]["do"]
    done_text = s.get("done", "") if not vs else vs[chosen]["ensure"]
    if do_text:
        print("do:\n  " + do_text.replace("\n", "\n  "))
    if vs:
        print("variant %s · attempt %d" % (chosen, att_new))
    print("aipb playbook: step %s «%s» started%s%s. Do exactly this step, without asking; done when: %s. Then: aipb playbook done "
          "%s %s %s--proof \"…\"" % (plan_cards.name(s), plan_cards.spoken(s),
                                      (" (attempt %d)" % att_new) if vs else "",
                                      (" (revision %d)" % rev) if rev else "", done_text, name, s["num"],
                                      ("--attempt %d --variant %s " % (att_new, chosen)) if vs else ""))
    link = plan_links.about(cfg, name)
    if link:
        print("link: " + link)
    return 0


def _draft_author(frame: dict, name: str, role: str) -> bool:
    a = (frame or {}).get("author")
    return bool(a and (name == a or role == a))


def _draft_step(plan: dict, n: str) -> Optional[dict]:
    return next((s for s in (plan or {}).get("steps") or [] if str(s.get("num")) == str(n).strip()), None)


def _draft_canon(step: dict) -> dict:
    return {k: v for k, v in step.items() if k != "line"}


def _draft_values(name: str) -> dict:
    from . import plan_source
    src = plan_store.source(name)
    if not src or not src.get("values"):
        return {}
    try:
        with open(src["values"], encoding="utf-8") as f:
            code = f.read()
    except (OSError, KeyError):
        return {}
    vals, _ = plan_source.parse_values(code)
    return vals


def _draft_bounds(cfg: dict, name: str, fplan: dict, raw_recs: list, step: dict, sha: str,
                  cur: Optional[dict] = None, changed: Optional[bool] = None, by: str = ""):
    from . import plan_draft
    """(problems, changed, rev, fp, state, playbook) of a candidate revision (or the current one when unchanged). The Order
    evidence is read from the fold as it is AFTER the candidate revision replaces its step's stale marks; Attempts is the
    run's start records. The same check is used for recording a revision and for every start (D14)."""
    revs = plan_store.draft_revisions(raw_recs)
    if cur is None:
        cur = revs.get(str(step["num"]))
    if changed is None:
        changed = cur is None or _draft_canon(cur["text"]) != _draft_canon(step)
    if changed:
        new_rev = (cur["rev"] + 1) if cur else 1
        fp = plan_store.step_fp(step, "draft")
        sim = list(raw_recs) + [{"ev": "revision", "step": str(step["num"]), "rev": new_rev, "text": step,
                                 "fp": fp, "by": by, "sha": sha, "t": "", "ts": 0}]
    else:
        new_rev, fp = cur["rev"], cur["fp"]
        sim = list(raw_recs)
    eff = plan_store.draft_plan(fplan, sim)
    st_sim = plan_store.fold(eff, sim, sha, name=name)
    revs_sim = plan_store.draft_revisions(sim)
    done_steps = [revs_sim[k]["text"] for k in sorted(revs_sim) if st_sim["marks"].get(k) == "done"]
    words = (cfg.get("playbook") or {}).get("check_words") or []
    probs = plan_draft.revision_problems(fplan, step, _draft_values(name), words, done_steps,
                                        plan_store.draft_starts(raw_recs))
    return probs, changed, new_rev, fp, st_sim, eff


def _draft_go_record(s: dict, sha: str, rev: int, fp: str, press) -> dict:
    by, record = press
    return dict({"ev": "go", "step": s["num"], "by": by, "via": "chat", "sha": sha,
                 "sid": _edge_sid("chat", by, record), "rev": rev, "fp": fp},
                **({"record": record} if record else {}))


def _draft_start_checks(cfg: dict, name: str, n: str, s: dict, plan: dict, st: dict, sha: str,
                        variant: str, why: str, rev: int = 0, fp: str = "", changed: bool = False):
    """The checks before any draft start is written (the same for the author with unchanged or changed text and for a
    fixed revision): actor, state, predecessors, window, the person's go of a Confirm step for the candidate revision and
    the full start guard against the journal as it will be after the candidate revision and its go (the press is returned
    without writing it, so a refused start leaves no record)."""
    err = _actor_check(cfg, s)
    if err:
        raise ValueError(err)
    mark = st["marks"].get(str(s["num"]), "wait")
    if mark != "wait":
        raise ValueError("step %s is %s (%s)" % (s["num"], mark, plan_store.MARKS.get(mark, mark)))
    missing = _waits_for(st, s)
    if missing:
        raise ValueError("step %s waits for step %s — not done yet" % (s["num"], ", ".join(str(a) for a in missing)))
    lw = plan_store.loop_wait(plan, st, s)
    if lw:
        raise ValueError(lw)
    where = plan_format.window_state(s.get("not_before") or "", s.get("not_after") or "", state.now(), _begun(name, sha))
    if where != "open":
        raise ValueError("step %s is not started %s its window (not-before %s, not-after %s)" % (
            s["num"], "before" if where == "before" else "after", s.get("not_before") or "-", s.get("not_after") or "-"))
    vs = s.get("variants") or {}
    if not vs and variant:
        raise ValueError("step %s has no variants: --variant is for a step with variants" % s["num"])
    chosen, att_new, ra = "", 0, None
    if vs:
        ra = plan_store.round_attempt(plan, plan_store.journal(name), sha, str(s["num"]), name=name)
        chosen = variant or ra["choice"]
        if not chosen:
            raise ValueError("the step has variants: name one — variant %s" % ", ".join(vs))
        if chosen not in vs:
            raise ValueError("the step has no variant %r — its variants: %s" % (chosen, ", ".join(vs)))
        if not why.strip():
            raise ValueError("why is required for start")
        att_new = ra["attempt"] + 1
    recs = list(plan_store.journal(name))
    if changed:
        recs.append({"ev": "revision", "step": str(s["num"]), "rev": rev, "text": s, "fp": fp, "sha": sha})
    pending = None
    if s.get("confirm") == "yes" and not plan_guard.go_given(plan, recs, sha, s):
        press = ask_go_press(cfg, name, plan, s, sha)
        if press is None:
            raise ValueError("step %s needs the person's go at its start — the person: the chat button (aipb playbook ask %s %s), "
                             "or /playbook agree %s %s if the chat is unavailable" % (s["num"], name, s["num"], name, s["num"]))
        pending = press
        recs = recs + [_draft_go_record(s, sha, rev, fp, press)]
    st_go = plan_store.fold(plan, recs, sha, name=name)
    bad = plan_guard.refusal(plan, st_go, recs, s, "start", _matched(cfg, s), False, digest=sha)
    if bad:
        raise ValueError("step %s cannot start (%s)" % (s["num"], bad))
    return chosen, att_new, ra, pending


def _draft_record_go(name: str, s: dict, sha: str, rev: int, fp: str, press) -> None:
    plan_store.append(name, _draft_go_record(s, sha, rev, fp, press))


def _draft_start(cfg: dict, name: str, n: str, rev: int = 0, variant: str = "", why: str = "") -> int:
    """`start` of a draft playbook: the author's start with the step text of the local file, or a fixed revision (--rev or
    a performer) already recorded (D13, D14). Every check runs before any record is written; the revision and the start
    are written only when the start succeeds."""
    try:
        _text, plan, sha, st = load(name)
    except ValueError as e:
        return _fail(str(e))
    _ftext, fplan, ferrs = plan_store.read(name)
    if ferrs or fplan is None:
        return _fail("playbook %r does not parse: %s" % (name, "; ".join(ferrs)))
    if not st["current"]:
        return _fail(_agreement_refusal(plan, st, name))
    frame = fplan.get("frame") or {}
    name_c, role_c, _sid = caller()
    is_author = _draft_author(frame, name_c, role_c)
    raw = plan_store.journal(name)
    revs = plan_store.draft_revisions(raw)
    if not rev and is_author:
        s_file = _draft_step(fplan, n)
        if not s_file:
            return _fail("no step %s in playbook %s" % (n, name))
        step = str(s_file["num"])
        cur = revs.get(step)
        if st["marks"].get(step) in ("run", "rollback"):
            return _fail("the step is in its attempt %d; close it with fail or wait" % plan_store.draft_starts(raw, step))
        probs, changed, new_rev, fp, st_sim, eff = _draft_bounds(cfg, name, fplan, raw, s_file, sha,
                                                                cur=cur, changed=None, by=name_c or role_c)
        if probs:
            return _fail(probs[0])
        s_use = _draft_step(eff, n) or s_file
        try:
            _chosen, _att, _ra, pending = _draft_start_checks(cfg, name, n, s_use, eff, st_sim, sha, variant, why,
                                                              rev=new_rev, fp=fp, changed=changed)
        except ValueError as e:
            return _fail(str(e))
        if changed:
            plan_store.append(name, {"ev": "revision", "step": step, "rev": new_rev, "text": s_file, "fp": fp,
                                     "by": name_c or role_c, "sha": sha})
        if pending:
            _draft_record_go(name, s_use, sha, new_rev, fp, pending)
        try:
            plan2, sha2, st2, s2 = _guard(cfg, name, n, "start")
        except ValueError as e:
            return _fail(str(e))
        return _start_tail(cfg, name, n, variant, why, plan2, sha2, st2, s2, rev=new_rev, fp=fp)
    # a fixed revision (--rev, or any caller that is not the author)
    step = str(n).strip()
    cur = revs.get(step)
    if cur is None:
        return _fail("the step %s has no revision — the author records one first" % step)
    if rev and rev != cur["rev"]:
        return _fail("the step is at revision %d; rev %d is not current" % (cur["rev"], rev))
    if st["marks"].get(step) in ("run", "rollback"):
        return _fail("the step is in its attempt %d; close it with fail or wait" % plan_store.draft_starts(raw, step))
    s_use = _draft_step(plan, n) or cur["text"]
    probs, _changed, _new_rev, fp, st_sim, eff = _draft_bounds(cfg, name, fplan, raw, s_use, sha,
                                                               cur=cur, changed=False, by=name_c or role_c)
    if probs:
        return _fail(probs[0])
    try:
        _chosen, _att, _ra, pending = _draft_start_checks(cfg, name, n, s_use, eff, st_sim, sha, variant, why,
                                                          rev=cur["rev"], fp=cur["fp"], changed=False)
    except ValueError as e:
        return _fail(str(e))
    if pending:
        _draft_record_go(name, s_use, sha, cur["rev"], cur["fp"], pending)
    try:
        plan2, sha2, st2, s2 = _guard(cfg, name, n, "start")
    except ValueError as e:
        return _fail(str(e))
    return _start_tail(cfg, name, n, variant, why, plan2, sha2, st2, s2, rev=cur["rev"], fp=cur["fp"])


@_refusals()
def step_revision(cfg: dict, name: str, n: str) -> int:
    """`aipb playbook step <name> <step>`: the author registers or changes a step revision from the local file without
    starting it (D13, D14). The plugin run of the same command is `plan_run_marks.register_step`."""
    from . import plan_run_marks as prm
    if prm.is_run(name):
        return prm.register_step(cfg, name, n)
    with plan_store.locked(name):
        _ftext, fplan, ferrs = plan_store.read(name)
        if ferrs or fplan is None:
            return _fail("playbook %r does not parse: %s" % (name, "; ".join(ferrs)))
        if fplan.get("mode") != "draft":
            return _fail("%s is not a draft playbook: a step revision is for Mode: draft" % name)
        try:
            _text, plan, sha, st = load(name)
        except ValueError as e:
            return _fail(str(e))
        if not st["current"]:
            return _fail(_agreement_refusal(plan, st, name))
        frame = fplan.get("frame") or {}
        name_c, role_c, _sid = caller()
        if not _draft_author(frame, name_c, role_c):
            return _fail("the author of the draft is %s" % (frame.get("author") or "unset"))
        s_file = _draft_step(fplan, n)
        if not s_file:
            return _fail("no step %s in playbook %s" % (n, name))
        step = str(s_file["num"])
        raw = plan_store.journal(name)
        revs = plan_store.draft_revisions(raw)
        cur = revs.get(step)
        if st["marks"].get(step) in ("run", "rollback"):
            return _fail("the step is in its attempt %d; close it with fail or wait" % plan_store.draft_starts(raw, step))
        probs, changed, new_rev, fp, _st_sim, _eff = _draft_bounds(cfg, name, fplan, raw, s_file, sha,
                                                                  cur=cur, changed=None, by=name_c or role_c)
        if probs:
            return _fail(probs[0])
        if changed:
            plan_store.append(name, {"ev": "revision", "step": step, "rev": new_rev, "text": s_file, "fp": fp,
                                     "by": name_c or role_c, "sha": sha})
            print("aipb playbook: step %s «%s» is at revision %d" % (step, plan_cards.spoken(s_file), new_rev))
        else:
            print("aipb playbook: step %s is at revision %d (unchanged)" % (step, cur["rev"]))
        return 0


@_refusals()
def draft_finish(cfg: dict, arg: str, specs: List[str]) -> int:
    """`aipb playbook draft finish <name|run-id> --must <n>=<evidence> …`: the completion record of a draft run with one
    evidence per Must: criterion (D16, D102). A plugin run goes through the plugin's finish route; a local run appends the
    `finish` record to its journal. No card and no press; a refusal records nothing."""
    from . import plan_draft, plan_run_marks as prm
    if prm.is_run(arg):
        return prm.finish(cfg, arg, specs)
    with plan_store.locked(arg):
        try:
            _text, plan, sha, st = load(arg)
        except ValueError as e:
            return _fail(str(e))
        if (plan.get("mode") or "") != "draft":
            return _fail("%s is not a draft playbook: a draft finish is for Mode: draft" % arg)
        if not st["current"]:
            return _fail(_agreement_refusal(plan, st, arg))
        if st.get("status") == "stopped":
            return _fail("the run is final (stopped): it takes no more marks")
        frame = plan.get("frame") or {}
        crit = [str(c) for c in (frame.get("must") or [])]
        evs, err = plan_draft.must_evidence(crit, specs)
        if err:
            return _fail(err)
        name_c, role_c, sid = caller()
        if not name_c:
            return _fail("call it from a named Claude Code session")
        perfs = [str(x) for x in (frame.get("performers") or [])]
        if not (_draft_author(frame, name_c, role_c) or name_c in perfs or role_c in perfs):
            return _fail("only a session of the author or a performer may finish the draft")
        raw = plan_store.journal(arg)
        if st.get("finished") or any(isinstance(r, dict) and r.get("ev") == "finish" and r.get("sha") == sha for r in raw):
            return _fail("the draft run is already finished")
        for s in plan["steps"]:
            num = str(s["num"])
            if st["marks"].get(num) in ("run", "rollback"):
                return _fail("step %s is in its attempt %d; close it with fail or wait before finishing the draft" % (
                    num, plan_store.draft_starts(raw, num)))
        proof = "; ".join("%s: %s" % (c, e) for c, e in evs)
        plan_store.append(arg, {"ev": "finish", "by": name_c, "sid": sid, "sha": sha, "proof": proof, "via": "cli"})
    print("aipb playbook: draft %s is finished — %d Must: criteria with evidence." % (arg, len(crit)))
    return 0


def _proposal_section(text: str) -> str:
    """The `## Proposal` section of a concept text as it stands, "" when it has none (D16)."""
    from . import plan_blocks
    lines = (text or "").splitlines()
    start = next((i for i, l in enumerate(lines) if re.match(r"^##\s+Proposal\s*$", l)), None)
    if start is None:
        return ""
    out = [lines[start]]
    for l in lines[start + 1:]:
        if re.match(r"^##\s", l) or plan_blocks.FENCE.match(l):
            break
        out.append(l)
    return "\n".join(out).rstrip()


_EXPORT_PROPOSAL = """## Proposal
**Why.** the work of the draft run, exported as a playbook.
**What changes.** the steps the draft run's revisions hold.
**What does not change.** no agreement, grant or mark of the draft is carried by this export.
**Risks.** the exported playbook is agreed anew before it runs.
**Rollback.** use the draft run's history.
"""


def _export_headers(plan: dict, mode: str) -> List[str]:
    """The ordinary headers of an exported draft (D16, D102): the frame headers (Author, Performers, Allow, Order, Once,
    Require, Must, Attempts) are left out and the mode is written as chosen at export."""
    out = ["# Playbook: %s" % (plan.get("title") or "playbook"), "Goal: %s" % (plan.get("goal") or "")]
    if plan.get("approvers"):
        out.append("Approvers: " + ", ".join(plan["approvers"]))
    if plan.get("curator"):
        out.append("Curator: " + plan["curator"])
    if plan.get("channel"):
        out.append("Channel: " + plan["channel"])
    if plan.get("modes"):
        out.append("Actors: " + ", ".join("%s=%s" % (k, v) for k, v in plan["modes"].items()))
    for key, head in (("go", "Go"), ("go_within", "Go within"), ("agree_within", "Agree within"),
                      ("lock", "Lock"), ("night", "Night")):
        if plan.get(key):
            out.append("%s: %s" % (head, plan[key]))
    if plan.get("tags"):
        out.append("tags: " + ", ".join(plan["tags"]))
    out.append("Mode: " + mode)
    return out


def _export_field_lines(label: str, text: str, section: bool = False) -> List[str]:
    """One field of a block step as lines; continuation lines are indented deeper than the keyword (the block grammar)."""
    lines = str(text or "").splitlines() or [""]
    head = ("  %s %s" % (label, lines[0].strip())) if section else ("  %s: %s" % (label, lines[0].strip()))
    out = [head.rstrip()]
    for l in lines[1:]:
        out.append("    " + l.strip())
    return out


def _export_else(if_not: dict) -> str:
    kind = (if_not or {}).get("kind") or "stop"
    if kind == "fix":
        return "fix %s" % (if_not.get("n") or 0)
    if kind == "rollback":
        t = if_not.get("text") or ""
        return "rollback (%s)" % t if t else "rollback"
    if kind == "run":
        return "run %s" % (if_not.get("run") or "")
    return "stop"


def _export_step_lines(step: dict, extra_ensure: str = "") -> List[str]:
    """One current revision as an ordinary block step (D16, D102): its text as recorded, with the `Must:` criteria joined to
    the last step's ensure after its own ensure by `"; "` in the frame's order."""
    sid = str(step.get("num") or "")
    out = ["step %s%s" % (sid, " confirm" if step.get("confirm") == "yes" else "")]
    if step.get("who"):
        out.append("  who:     %s" % step["who"])
    after = step.get("after") or []
    if after:
        out.append("  after:   %s" % ", ".join(str(a) for a in after))
    if step.get("within"):
        out.append("  within:  %s" % step["within"])
    if step.get("not_before"):
        out.append("  not-before: %s" % step["not_before"])
    if step.get("not_after"):
        out.append("  not-after: %s" % step["not_after"])
    if step.get("say"):
        out.append("  say:     %s" % step["say"])
    if step.get("note"):
        out += _export_field_lines("note", step["note"], section=False)
    if step.get("require"):
        out += _export_field_lines("require", step["require"], section=True)
    if step.get("do"):
        out += _export_field_lines("do", step["do"], section=True)
    ensure = step.get("done") or step.get("ensure") or ""
    if extra_ensure:
        ensure = (ensure.rstrip() + "; " + extra_ensure) if ensure.strip() else extra_ensure
    out += _export_field_lines("ensure", ensure, section=True)
    out += _export_field_lines("else", _export_else(step.get("if_not") or {}), section=True)
    return out


def _export_checked(cfg: dict, expanded: str, aprobs: List[str]) -> Optional[str]:
    """The first reason the exported text would not pass `check`, or None."""
    plan2, errs = plan_format.parse(expanded)
    if plan2 is None:
        return "the export does not pass check: " + "; ".join(errs)
    if aprobs:
        return "the export does not pass check: " + aprobs[0]
    plan2["source_problems"] = aprobs
    actors = {x for s in plan2["steps"] for x in plan_format.performers(s["who"])} | (
        {plan2["curator"]} if plan2.get("curator") else set())
    probs = errs + plan_format.check(plan2, actors, people(cfg), (cfg.get("playbook") or {}).get("check_words") or [],
                                     channels(cfg))
    if probs:
        return "the export does not pass check: " + probs[0]
    return None


def _secret_refusal(name: str, value: str, masked: bool = False) -> str:
    """The refusal of a needed secret-named value an export would write; "" when it is empty, a placeholder or not secret."""
    from . import plan_autorun, plan_source
    if value == "" or not plan_autorun.secret(name):
        return ""
    if plan_source.PLACEHOLDER.fullmatch(value):
        return ""
    if masked:
        return ("the value of secret %s is masked by the server: a draft export cannot write it — "
                "keep the placeholder ${%s} and fill the secret after export" % (name, name))
    return ("the value of secret %s is not exported: a draft export cannot write a secret value — "
            "keep the placeholder ${%s} and fill the secret after export" % (name, name))


def draft_export(cfg: dict, arg: str, dest: str, mode: str = "", inline_values: bool = False) -> int:
    """`aipb playbook draft export <name|run-id> <dir>`: the run's current revisions as an ordinary concept folder (D16,
    D102). A file operation only: it changes no record of the draft run, closes nothing and carries no right or mark."""
    from . import plan_autorun, plan_case, plan_run_marks, plan_source
    if mode not in ("", "strict", "flexible"):
        return _fail("--mode is strict or flexible", 2)
    dest = os.path.abspath(dest)
    if os.path.exists(dest) and not os.path.isdir(dest):
        return _fail("%s is not a directory" % dest)
    plugin = plan_run_marks.is_run(arg)
    values: dict = {}
    masked: set = set()  # secret values of the run the server masks and cannot be exported
    secret_vals: dict = {}  # secret-named values with a real (non-empty, non-placeholder) value
    name = arg
    raw_source = False  # the concept text still holds its placeholders and reads the values file
    if plugin:
        d, err = plan_run_marks.fetch(cfg, arg)
        if d is None:
            return _fail(err)
        if d.get("mode") != "draft" and not isinstance(d.get("frame"), dict):
            return _fail("run %s is not a draft run: a draft export is for Mode: draft" % arg)
        playbook, vnum = str(d.get("playbook") or ""), int(d.get("version") or 0)
        view, err = plan_run_marks._version(cfg, playbook, vnum)
        if view is None:
            return _fail(err)
        if not isinstance(view.get("text"), str):
            return _fail("version %s of %s: the server's answer is not understood" % (vnum, playbook))
        run_values = {str(k): str(v) for k, v in (d.get("values") or {}).items()
                      if isinstance(k, str) and isinstance(v, str)} if isinstance(d.get("values"), dict) else {}
        masked = {k for k in run_values if plan_autorun.secret(k)}
        secret_vals = {n: v for n, v in run_values.items()
                       if v and plan_autorun.secret(n) and not plan_source.PLACEHOLDER.fullmatch(v)}
        fkeys = [f.get("key") for f in (view.get("files") or []) if isinstance(f, dict) and isinstance(f.get("key"), str)]
        name = playbook or "draft"
        revs = plan_store.draft_revisions([e for e in (d.get("events") or []) if isinstance(e, dict)])
        if "concept" in fkeys:
            raw, err = plan_run_marks._version_file(cfg, playbook, vnum, "concept")
            if raw is None:
                return _fail(err)
            defaults: dict = {}
            if "values" in fkeys:
                vtxt, err = plan_run_marks._version_file(cfg, playbook, vnum, "values")
                if vtxt is None:
                    return _fail(err)
                defaults, vprobs = plan_source.parse_values(vtxt)
                if vprobs:
                    return _fail("the values of version %s of %s do not parse: %s" % (vnum, playbook, vprobs[0]))
            includes = {}
            for key in fkeys:
                if key.startswith("include:"):
                    itxt, err = plan_run_marks._version_file(cfg, playbook, vnum, key)
                    if itxt is None:
                        return _fail(err)
                    includes[key[len("include:"):]] = itxt
            vals = dict(defaults)
            vals.update(run_values)
            secret_vals = {n: v for n, v in vals.items()
                           if v and plan_autorun.secret(n) and not plan_source.PLACEHOLDER.fullmatch(v)}
            if plan_source.INCLUDE_LINE.search(raw):
                # includes would point outside the export folder: build the expanded text with the run's values instead
                spliced, _sprobs = plan_source.assemble_splice(raw, includes)
                needed = sorted(set(plan_source.PLACEHOLDER.findall(spliced)) - {"PLAN"})
                missing = [n for n in needed if n not in vals]
                if missing:
                    return _fail("the export does not pass check: unexpanded ${%s} — no such value" % missing[0])
                for n in needed:
                    why = _secret_refusal(n, vals[n], n in masked)
                    if why:
                        return _fail(why)
                svals = {n: vals[n] for n in needed}
                svtext = "# values of the draft export of %s\n" % name + "".join(
                    '%s="%s"\n' % (n, svals[n]) for n in sorted(svals))
                built, aprobs = plan_source.assemble(raw, svtext, includes, name)
                if aprobs:
                    return _fail("the version of run %s does not build: %s" % (arg, aprobs[0]))
                src_text = built
            else:
                src_text = raw
                raw_source = True
                values = vals
        else:
            # a plan file or an answer without files: the built text; a template answer keeps its placeholders
            src_text = view["text"]
            raw_source = bool(plan_source.PLACEHOLDER.search(src_text))
            values = dict(run_values) if raw_source else {}
        plan, perr = plan_format.parse(src_text)
        if plan is None:
            return _fail("the version of run %s does not parse: %s" % (arg, "; ".join(perr)))
    else:
        if not plan_store.valid(arg):
            return _fail("bad playbook name or run id %r" % arg)
        try:
            text, lplan, _sha, _st = load(arg)
        except ValueError as e:
            return _fail(str(e))
        if (lplan.get("mode") or "") != "draft":
            return _fail("%s is not a draft playbook: a draft export is for Mode: draft" % arg)
        revs = plan_store.draft_revisions(plan_store.journal(arg))
        raw = ""
        src = plan_store.source(arg)
        if src and src.get("concept"):
            try:
                with open(src["concept"], encoding="utf-8", newline="") as f:
                    raw = f.read()
            except OSError:
                raw = ""
            if raw and plan_source.INCLUDE_LINE.search(raw):
                raw = ""  # includes would point outside the export folder: export the built text instead
        if raw:
            src_text = raw
            raw_source = True
            plan, perr = plan_format.parse(raw)
            if plan is None:
                return _fail("the concept of %s does not parse: %s" % (arg, "; ".join(perr)))
            values = _draft_values(arg)
        else:
            src_text = text or ""
            plan = lplan
        secret_vals = {n: v for n, v in _draft_values(arg).items()
                       if v and plan_autorun.secret(n) and not plan_source.PLACEHOLDER.fullmatch(v)}
    if not revs:
        return _fail("the draft run has no step revisions to export")
    frame = plan.get("frame") or {}
    musts = [str(m) for m in (frame.get("must") or [])]
    steps = [revs[k]["text"] for k in sorted(revs)]
    if mode == "":
        mode = "flexible" if any(str(s.get("note") or "").strip() for s in steps) else "strict"
    if mode == "strict":
        for s in steps:
            if str(s.get("note") or "").strip():
                return _fail("step %s has note: a strict playbook refuses a note — export with --mode flexible" % s["num"])
    combined = "; ".join(m for m in musts if m.strip())
    blocks = ["\n".join(_export_step_lines(s, combined if i == len(steps) - 1 else "")) for i, s in enumerate(steps)]
    propose = _proposal_section(src_text) or _EXPORT_PROPOSAL.rstrip("\n")
    concept_text = "\n".join(_export_headers(plan, mode)) + "\n\n" + propose + "\n\n```playbook\n" + "\n\n".join(blocks) + "\n```\n"
    ppath = os.path.join(dest, "playbook.md")
    vpath = os.path.join(dest, "values.env")
    needed: List[str] = []
    if raw_source:
        needed = sorted(set(plan_source.PLACEHOLDER.findall(concept_text)) - {"PLAN"})
        missing = [n for n in needed if n not in values]
        if missing:
            return _fail("the export does not pass check: unexpanded ${%s} — no such value" % missing[0])
        for n in needed:
            why = _secret_refusal(n, values[n], n in masked)
            if why:
                return _fail(why)
    for n, v in secret_vals.items():
        why = _secret_refusal(n, v, n in masked)
        if why and v in concept_text:
            return _fail(why)
    if inline_values:
        concept_out = concept_text
        if raw_source:
            vals = {n: values[n] for n in needed}
            vals["PLAN"] = name
            concept_out, aprobs = plan_source.expand(concept_text, vals, builtin={"PLAN"})
            if aprobs:
                return _fail("the export does not pass check: " + aprobs[0])
        why = _export_checked(cfg, concept_out, [])
        if why:
            return _fail(why)
        os.makedirs(dest, exist_ok=True)
        with open(ppath, "w", encoding="utf-8", newline="") as f:
            f.write(concept_out)
        print("aipb playbook: draft %s exported to %s — playbook.md (%d steps, Mode: %s, values inline)" % (
            arg, dest, len(steps), mode))
        return 0
    vals_out: dict = {}
    expanded = concept_text
    if raw_source:
        vals_out = {n: values[n] for n in needed}
        vtext = plan_case.values_text("# concept: playbook.md", vals_out)
        expanded, aprobs = plan_source.assemble(concept_text, vtext, {}, name)
        why = _export_checked(cfg, expanded, aprobs)
    else:
        why = _export_checked(cfg, expanded, [])
    if why:
        return _fail(why)
    os.makedirs(dest, exist_ok=True)
    cline = plan_case.concept_line(vpath, ppath)
    vtext = plan_case.values_text(cline, vals_out)
    with open(ppath, "w", encoding="utf-8", newline="") as f:
        f.write(concept_text)
    with open(vpath, "w", encoding="utf-8", newline="") as f:
        f.write(vtext)
    print("aipb playbook: draft %s exported to %s — playbook.md (%d steps, Mode: %s) and values.env" % (
        arg, dest, len(steps), mode))
    return 0


def _begun(name: str, sha: str):
    """The moment the run of this content began — the first line of its journal that is of this content — which is the day a time with no
    date is on (the plugin reads the day of the go); None when nothing was written yet (then it is now)."""
    for r in plan_store.journal(name):
        if r.get("sha") == sha and r.get("ts"):
            return float(r["ts"])
    return None


def group_go(plan: dict, name: str, s: dict, sha: str) -> bool:
    """`for … confirm:` — one go for the whole loop: a go given to any of its iterations in this agreement. A draft step's
    go counts only for its current revision (rev and fp)."""
    if not s.get("group"):
        return False
    members = {x["num"] for x in plan["steps"] if x.get("group") == s["group"]}
    recs = plan_store.journal(name)
    revs = plan_store.draft_revisions(recs) if (plan or {}).get("mode") == "draft" else {}
    given = False
    for r in recs:
        if r.get("step") not in members or r.get("sha") != sha:
            continue
        if (plan or {}).get("mode") == "draft":
            cur = revs.get(str(r.get("step")))
            if not cur or r.get("rev") != cur["rev"] or (r.get("fp") or "") != cur["fp"]:
                continue
        if r.get("ev") == "go":
            given = True
        elif r.get("ev") == "take":
            given = False  # a take hands the step to another performer: the group's go is asked again
    return given


def go_given(name: str, n: int, sha: str, plan: Optional[dict] = None) -> bool:
    """The person's go for step n of this content, given after the step's last start (one go — one run). A draft step's go
    counts only for its current revision (rev and fp)."""
    recs = plan_store.journal(name)
    draft = (plan or {}).get("mode") == "draft"
    revs = plan_store.draft_revisions(recs) if draft else {}
    given = False
    for r in recs:
        if r.get("step") != n or r.get("sha") != sha:
            continue
        if draft:
            cur = revs.get(str(r.get("step")))
            if not cur or r.get("rev") != cur["rev"] or (r.get("fp") or "") != cur["fp"]:
                continue
        if r.get("ev") == "go":
            given = True
        elif r.get("ev") in ("start", "take"):
            given = False
    return given


def _draft_mark_extra(plan: Optional[dict], name: str, s: dict) -> dict:
    """The current revision's rev and fp for a mark of a draft step (the plugin fills the same on its own marks)."""
    if (plan or {}).get("mode") != "draft":
        return {}
    cur = plan_store.draft_revisions(plan_store.journal(name)).get(str(s["num"]))
    return {"rev": cur["rev"], "fp": cur["fp"]} if cur else {}


def ask_go(cfg: dict, name: str, plan: dict, s: dict, sha: str) -> bool:
    """Ask the person for the go of a Confirm step through the bridge's owner confirmation; True — given."""
    got = ask_go_press(cfg, name, plan, s, sha)
    if got is None:
        return False
    by, record = got
    plan_store.append(name, dict({"ev": "go", "step": s["num"], "by": by, "via": "chat", "sha": sha,
                                  "sid": _edge_sid("chat", by, record), **_draft_mark_extra(plan, name, s)},
                                 **({"record": record} if record else {})))
    return True


def ask_go_press(cfg: dict, name: str, plan: dict, s: dict, sha: str):
    """(by, record) of the person's press on the go card of a Confirm step, without writing the journal line; None when
    not given."""
    import json
    if not chat_bridge(cfg):
        return None
    from . import plan_cards, plan_handover
    root = plan_handover.ensure_thread(cfg, name)  # the go card belongs in the plan's thread, not in a new post of its own
    if not root:
        print("aipb playbook: " + NO_THREAD, file=sys.stderr)
        return None
    posts, spec, bad = card_go(cfg, name, plan, s, sha)
    if bad:
        print("aipb playbook: the card is not in form, nothing is sent:\n- " + "\n- ".join(bad), file=sys.stderr)
        return None
    if not _send(cfg, name, posts, root):  # a go is never asked for a step that was not shown
        print("aipb playbook: the step did not reach the thread: no card is sent, because the person must read what is agreed", file=sys.stderr)
        return None
    t = plan_cards.life(cfg, plan, "go", fallback=ask_timeout(cfg))
    cand = approvers(cfg, plan)
    deadline, wrong = state.now() + t, 0
    while True:
        left = t if not wrong else max(1.0, deadline - state.now())
        p, by = bridge.confirm_person(cfg, json.dumps(plan_cards.with_ttl(spec, left), ensure_ascii=False), ",".join(cand), root, timeout=left, wait=left + 60)
        if p is None or p.returncode != 0:
            return None
        record = bridge.confirm_record(p)  # the edge's press record: the plugin takes the go of a run of its own only with it
        who, why = agreer(cfg, plan, by or "", "chat")
        if who:
            break
        # ai-most counts the press of any of its confirmers and then closes the card: a press of someone who may not
        # give the go burns it, so a fresh card for the approvers goes up (as for a person's step) before the step is refused
        if by and wrong < WRONG_PRESSES and deadline - state.now() > 5:
            wrong += 1
            bridge.post(cfg, plan_links.say(cfg, name, tr(cfg, "ask.wrong_press_post", name, s["num"], plan_cards.spoken(s), by, ", ".join(cand), ", ".join(cand))), thread=root,
                        why="playbook %s: %s pressed the go of step %s but may not give it; a new card follows" % (name, by, s["num"]))
            continue
        print("aipb playbook: %s" % why, file=sys.stderr)  # a press of someone who may not give the go is not the go
        return None
    return (who if who != UNKNOWN else _person(cfg)), (record or "")


def ask_timeout(cfg: dict) -> float:
    """How long the go card of a Confirm step can be pressed (`playbook.ask_timeout`, seconds, a minute or more; else 30 minutes),
    passed on as `--timeout` and as the card's `ttl`."""
    from . import plan_cards
    return plan_cards.setting_life((cfg.get("playbook") or {}).get("ask_timeout"), 1800)


def _set_mode(cfg: dict, plan: dict, s: dict) -> None:
    """The actor's inbox mode while its step runs (plan header `Actors: <name>=cli|chat|auto`)."""
    mode = (plan.get("modes") or {}).get(_matched(cfg, s) or s["who"])
    me, _, _ = caller()
    if mode and me:
        bridge.set_mode(cfg, me, mode)


def _first_mark_error(st: dict, s: dict, name: str, sha: str, plan: dict = None) -> Optional[str]:
    """What a done or fail as the first mark of a step from wait must satisfy as a start does: its predecessors and its window."""
    missing = _waits_for(st, s)
    if missing:
        return "step %s waits for step %s — not done yet" % (s["num"], ", ".join(str(a) for a in missing))
    if plan is not None:
        lw = plan_store.loop_wait(plan, st, s)
        if lw:
            return lw
    where = plan_format.window_state(s.get("not_before") or "", s.get("not_after") or "", state.now(), _begun(name, sha))
    if where != "open":
        return "step %s cannot be marked %s its window (not-before %s, not-after %s)" % (
            s["num"], "before" if where == "before" else "after", s.get("not_before") or "-", s.get("not_after") or "-")
    return None


def _variant_mark(plan: dict, st: dict, name: str, sha: str, s: dict, ev: str, attempt: int, variant: str):
    """(extra record fields, error) of a mark done/fail/wait/rolled-back of a variant step: the mark names its attempt and the
    variant of that attempt. done/fail/wait are accepted only for the step's current open attempt; rolled-back closes the
    attempt that failed into rollback."""
    vs = s.get("variants") or {}
    if not vs:
        if attempt or variant:
            return {}, "step %s has no variants: --attempt and --variant are for a step with variants" % s["num"]
        return {}, ""
    if not attempt or not variant:
        return {}, "the step has variants: a %s names its attempt and its variant (--attempt <n> --variant <name>)" % ev
    ra = plan_store.round_attempt(plan, plan_store.journal(name), sha, str(s["num"]), name=name)
    if ev == "rolled-back":
        cur_att, cur_var = ra.get("rollback_attempt", 0), ra.get("rollback_variant", "")
        base = cur_att or ra["attempt"]
        if not cur_att or attempt != cur_att:
            return {}, "the step is in attempt %d: a mark of attempt %d is refused" % (base, attempt)
        if variant != cur_var:
            return {}, "the step's variant is %s: a %s of %s is refused" % (cur_var, ev, variant)
        return {"attempt": attempt, "value": variant}, ""
    if not ra["open"] or attempt != ra["attempt"]:
        return {}, "the step is in attempt %d: a mark of attempt %d is refused" % (ra["attempt"], attempt)
    if variant != ra["variant"]:
        return {}, "the step's variant is %s: a %s of %s is refused" % (ra["variant"], ev, variant)
    return {"attempt": attempt, "value": variant}, ""


@_refusals()
def choose(cfg: dict, name: str, n: str, variant: str, why: str) -> int:
    """A preliminary variant choice of the step in hand: refused on a started step; a second choice replaces the earlier one."""
    if not variant.strip():
        return _fail("usage: aipb playbook choose <playbook> <step> <variant> --why \"<reason>\"", 2)
    with plan_store.locked(name):
        try:
            _text, plan, sha, st = load(name)
        except ValueError as e:
            return _fail(str(e))
        if not st["current"]:
            return _fail(_agreement_line(st))
        s = _step(plan, n)
        if not s:
            return _fail("no step %s in playbook %s" % (n, name))
        err = _actor_check(cfg, s)
        if err:
            return _fail(err)
        vs = s.get("variants") or {}
        if not vs:
            return _fail("step %s has no variants" % s["num"])
        mark = st["marks"].get(s["num"])
        if mark == "run":
            return _fail("the step is started: close it first — fail or wait — then choose in the next attempt")
        if mark == "rollback":
            return _fail("the step is rolling back: close the rollback with fail --rolled-back, then choose in the next attempt")
        if mark != "wait":
            return _fail("step %s is %s (%s)" % (s["num"], mark, plan_store.MARKS.get(mark, mark)))
        if variant not in vs:
            return _fail("the step has no variant %r — its variants: %s" % (variant, ", ".join(vs)))
        if not why.strip():
            return _fail("why is required for choose", 2)
        missing = _waits_for(st, s)
        if missing:
            return _fail("step %s waits for step %s — not done yet" % (s["num"], ", ".join(str(a) for a in missing)))
        lw = plan_store.loop_wait(plan, st, s)
        if lw:
            return _fail(lw)
        ra = plan_store.round_attempt(plan, plan_store.journal(name), sha, str(s["num"]), name=name)
        _record(name, "variant", s, sha, plan, value=variant, why=why.strip(), round=ra["round"])
    print("aipb playbook: step %s «%s»: variant %s chosen for the next attempt (round %d)" % (
        plan_cards.name(s), plan_cards.spoken(s), variant, ra["round"]))
    return 0


@_refusals()
def done(cfg: dict, name: str, n: str, proof: str, attempt: int = 0, variant: str = "") -> int:
    if not proof.strip():
        return _fail('a proof is required: --proof "<a link, a number, an output>"', 2)
    with plan_store.locked(name):  # the check and the write are one step, also when the write adopts the run
        try:
            plan, sha, st, s = _guard(cfg, name, n, "done")
        except ValueError as e:
            return _fail(str(e))
        if st["marks"][s["num"]] == "wait":
            err = _first_mark_error(st, s, name, sha, plan)
            if err:
                return _fail(err)
        extra, err = _variant_mark(plan, st, name, sha, s, "done", attempt, variant)
        if err:
            return _fail(err)
        _record(name, "done", s, sha, plan, proof=proof.strip(), **extra)
    print("aipb playbook: step %s «%s» done." % (plan_cards.name(s), plan_cards.spoken(s)))
    _after_mark(cfg, name)
    return 0


@_refusals()
def fail(cfg: dict, name: str, n: str, why: str, rolled_back: bool, attempt: int = 0, variant: str = "") -> int:
    if not why.strip():
        return _fail('say why: --why "…"', 2)
    with plan_store.locked(name):
        ev = "rolled-back" if rolled_back else "fail"
        try:
            plan, sha, st, s = _guard(cfg, name, n, ev)
        except ValueError as e:
            return _fail(str(e))
        if st["marks"][s["num"]] == "wait":
            err = _first_mark_error(st, s, name, sha, plan)
            if err:
                return _fail(err)
        extra, err = _variant_mark(plan, st, name, sha, s, ev, attempt, variant)
        if err:
            return _fail(err)
        _record(name, ev, s, sha, plan, why=why.strip(), **extra)
    if rolled_back:
        print("aipb playbook: step %s «%s» rolled back — the playbook stops here, the person is told." % (
            plan_cards.name(s), plan_cards.spoken(s)))
    else:
        kind, limit = s["if_not"]["kind"], s["if_not"]["n"]
        st2 = load(name)[3]
        mark = st2["marks"][s["num"]]
        if mark == "wait":
            print("aipb playbook: step %s «%s» failed (round %d of %d) — fix it and start it again." % (
                plan_cards.name(s), plan_cards.spoken(s), st2["rounds"][s["num"]], limit))
        elif kind == "run":
            print("aipb playbook: step %s «%s» failed — recovery %s is handed to its actor; the playbook stops after it." % (
                plan_cards.name(s), plan_cards.spoken(s), s["if_not"]["run"]))
        elif mark == "rollback":
            flags = (" --attempt %d --variant %s" % (attempt, variant)) if s.get("variants") else ""
            print("aipb playbook: step %s «%s» failed — roll it back now, then: aipb playbook fail %s %s%s --why \"…\" --rolled-back"
                  % (plan_cards.name(s), plan_cards.spoken(s), name, s["num"], flags))
        else:
            print("aipb playbook: step %s «%s» stopped (%s) — the person is told." % (plan_cards.name(s), plan_cards.spoken(s), kind))
    _after_mark(cfg, name)
    return 0


@_refusals()
def take(cfg: dict, name: str, n: str, why: str) -> int:
    """Another listed performer takes a started (or rolling-back) step over — the holder is gone or stuck. The journal
    keeps from → to; the agreement is untouched (playbook spec: "A started step can be taken over")."""
    if not why.strip():
        return _fail('say why: --why "…"', 2)
    with plan_store.locked(name):
        try:
            plan, sha, st, s = _guard(cfg, name, n, "take")
        except ValueError as e:
            return _fail(str(e))
        if len(plan_format.performers(s["who"])) < 2:
            return _fail("step %s has one performer — take is for a step with several (Who: a, b)" % s["num"])
        h = st["holder"].get(s["num"]) or {}
        me = _matched(cfg, s)
        if h.get("as") == me:
            return _fail("step %s is already yours" % s["num"])
        if s.get("confirm") == "yes" and st["marks"][s["num"]] == "run" and not ask_go(cfg, name, plan, s, sha):
            return _fail("step %s is a Confirm step: the person's go is needed again for the new holder — the person: "
                         "the chat button (aipb playbook ask %s %s), or /playbook agree %s %s if the chat is unavailable" % (s["num"], name, s["num"], name, s["num"]))
        _record(name, "take", s, sha, plan, why=why.strip(), **{"from": h.get("as") or h.get("by") or ""})
    print("aipb playbook: step %s «%s» is now yours (from %s). The previous holder must stop at once; check what was already done "
          "(require / ensure) before you repeat anything." % (plan_cards.name(s), plan_cards.spoken(s), h.get("as") or "?"))
    try:
        from . import plan_handover
        plan_handover.taken(cfg, name, plan, s, h.get("as") or "", me, why.strip())
    except Exception as e:  # a notice never undoes a take
        _log("%s take notice: %r" % (name, e))
    return 0


@_refusals()
def stop(cfg: dict, name: str, n: str, why: str) -> int:
    if not why.strip():
        return _fail('say why: --why "…"', 2)
    with plan_store.locked(name):
        try:
            plan, sha, st, s = _guard(cfg, name, n, "stop")
        except ValueError as e:
            return _fail(str(e))
        _record(name, "stop", s, sha, plan, why=why.strip())
    print("aipb playbook: %s stopped at step %s «%s» — the person is told." % (name, plan_cards.name(s), plan_cards.spoken(s)))
    _after_mark(cfg, name)
    return 0


@_refusals()
def wait(cfg: dict, name: str, n: str, why: str, attempt: int = 0, variant: str = "") -> int:
    """The step's require does not hold yet: back to wait with the reason; start is repeated when it holds."""
    if not why.strip():
        return _fail('say why: --why "…"', 2)
    with plan_store.locked(name):
        try:
            plan, sha, st, s = _guard(cfg, name, n, "wait")
        except ValueError as e:
            return _fail(str(e))
        missing = _waits_for(st, s)
        if missing:
            return _fail("step %s waits for step %s — not done yet" % (s["num"], ", ".join(str(a) for a in missing)))
        lw = plan_store.loop_wait(plan, st, s)
        if lw:
            return _fail(lw)
        extra, err = _variant_mark(plan, st, name, sha, s, "wait", attempt, variant)
        if err:
            return _fail(err)
        _record(name, "wait", s, sha, plan, why=why.strip(), **extra)
    cond = "; ".join([x for x in [s.get("require") or ""] + list(((plan or {}).get("frame") or {}).get("require") or []) if x])
    print("aipb playbook: step %s «%s» waits for its condition: %s — repeat aipb playbook start %s %s when it holds." % (
        plan_cards.name(s), plan_cards.spoken(s), cond.replace("\n", "; "), name, s["num"]))
    return 0


@_refusals()
def skip(cfg: dict, name: str, n: str, why: str) -> int:
    """The step is not needed: it is skipped with the reason, the next step goes on, and the else is not touched."""
    if not why.strip():
        return _fail('say why: --why "…"', 2)
    with plan_store.locked(name):
        try:
            plan, sha, st, s = _guard(cfg, name, n, "skip")
        except ValueError as e:
            return _fail(str(e))
        missing = _waits_for(st, s)
        if missing:
            return _fail("step %s waits for step %s — not done yet" % (s["num"], ", ".join(str(a) for a in missing)))
        lw = plan_store.loop_wait(plan, st, s)
        if lw:
            return _fail(lw)
        _record(name, "skip", s, sha, plan, why=why.strip())
    print("aipb playbook: step %s «%s» skipped: %s" % (plan_cards.name(s), plan_cards.spoken(s), why.strip()))
    _after_mark(cfg, name)
    return 0


@_refusals(True)
def decide(cfg: dict, name: str, ifid: str, value: str, proof: str, via: str = "cli", by: str = "", record: str = "") -> Tuple[bool, str]:
    with plan_store.locked(name):
        return _decide(cfg, name, ifid, value, proof, via, by, record)


def _decide(cfg: dict, name: str, ifid: str, value: str, proof: str, via: str = "cli", by: str = "", record: str = "") -> Tuple[bool, str]:
    """The answer to a condition (`if <id>`): by its actor (`aipb playbook decide`) or, for a person's `if`, by the person
    (`/playbook agree <plan> <id> yes|no`). Once per agreement."""
    if value not in ("yes", "no"):
        return False, "the answer is yes or no"
    try:
        text, plan, sha, st = load(name)
    except ValueError as e:
        return False, str(e)
    if not st["current"]:
        return False, _agreement_line(st)
    s = _step(plan, ifid)
    if not s or s.get("kind") not in ("if", "while"):
        return False, "no condition %s in playbook %s" % (ifid, name)
    if via == "cli":
        if not proof.strip():
            return False, 'a proof is required: --proof "<the output the answer rests on>"'
        err = _actor_check(cfg, s)
        if err:
            return False, err.replace("step ", "condition ", 1)
    elif s["who"] not in people(cfg):
        return False, "%s is decided by %s, not by the person" % (ifid, s["who"])
    if s.get("kind") == "while":
        info = (st.get("loops") or {}).get(s["num"])
        if not info or info.get("phase") != "check":
            return False, plan_store.loop_wait(plan, st, s) or ("%s is decided between passes" % ifid)
    if st["marks"][s["num"]] != "wait":
        return False, "%s was decided %s" % (ifid, (st["why"].get(s["num"]) or st["marks"][s["num"]]).split(":")[0])
    missing = _waits_for(st, s)
    if missing:
        return False, "%s waits for step %s" % (ifid, ", ".join(str(a) for a in missing))
    who, _, sid = caller() if via == "cli" else (by, "", _edge_sid(via, by, record))
    mode = plan.get("mode") or "strict"
    extra = {}
    if mode == "draft":
        cur = plan_store.draft_revisions(plan_store.journal(name)).get(str(s["num"]))
        if cur:
            extra = {"rev": cur["rev"], "fp": cur["fp"]}
    plan_store.append(name, dict({"ev": "decide", "step": s["num"], "value": value, "by": who, "sid": sid, "sha": sha,
                                  "sfp": plan_store.step_fp(s, mode), "via": via,
                                  "proof": proof.strip() or "%s: %s from %s" % (via, value, by)}, **extra,
                                 **({"record": record} if record else {})))
    _log("%s decide %s=%s by %s" % (name, ifid, value, who))
    _after_mark(cfg, name)
    if s.get("kind") == "while":
        if value == "yes":
            it = int(((load(name)[3].get("loops") or {}).get(s["num"]) or {}).get("iter") or 1)
            return True, "%s decided yes — pass %d starts" % (ifid, it)
        return True, "%s decided no — the loop ended" % ifid
    return True, "%s decided %s — the branch %s runs, the other is skipped" % (ifid, value,
                                                                               "then" if value == "yes" else "otherwise")


def _readme(src: Optional[dict]) -> str:
    try:
        with open((src or {}).get("readme") or "", encoding="utf-8") as f:
            return f.read()
    except OSError:
        return ""


def render(concept: str, values: str, name: str = "", fmt: str = "text", case: str = "") -> int:
    """`aipb playbook render`: the expanded plan of a concept + values pair, with no local state — for CI (a note in the
    merge request). Prints what `show` prints before the agreement; code 1 with the check's problems. Actors are not
    checked: there are no sessions to know them by."""
    from . import plan_source
    if case:
        src, err = plan_source.case_source(case)
        if not src:
            return _fail(err, 2)
        name = name or plan_source.case_name(case)
    else:
        if values and not concept:
            concept = plan_source.concept_of(values) or ""
            if not concept:
                return _fail("no concept: give --concept <file> or a '# concept: <path>' line in %s" % values, 2)
        if not (concept and values):
            return _fail("usage: aipb playbook render (--run <dir> | [--concept <file>] --values <file>) [--name <run>] "
                         "[--format md]", 2)
        src = plan_source.with_includes({"concept": os.path.abspath(concept), "values": os.path.abspath(values)})
        name = name or re.sub(r"\.[^.]*$", "", os.path.basename(values))
    text, hard, src_problems = plan_source.build(src, name)
    plan = None
    if text is not None:
        plan, errors = plan_format.parse(text)
        problems = errors + src_problems
        if plan is not None:
            plan["source_problems"] = src_problems
            cfg = config.load()
            actors = {x for s in plan["steps"] for x in plan_format.performers(s["who"])} | ({plan["curator"]} if plan.get("curator") else set())
            problems = plan_format.check(plan, actors, people(cfg), (cfg.get("playbook") or {}).get("check_words") or [], channels(cfg))
            from . import plan_autorun, plan_values
            problems += plan_autorun.run_problems(cfg, src)
            problems += plan_values.problems(src)
    else:
        problems = hard
    try:
        shas = plan_source.files(src)
    except ValueError as e:
        return _fail(str(e))
    digest = plan_source.digest(src, shas)
    rows = []
    for s in (plan or {}).get("steps") or []:
        ensure = s["done"] if s.get("kind") not in ("if", "while") else s["what"]
        if s.get("variants"):
            ensure = "variants: " + ", ".join(s["variants"])
        rows.append((str(s["num"]), s["who"], ensure, s.get("kind")))
    readme = _readme(src)
    if fmt == "md":
        print("### Agreed playbook `%s` — %s" % (name, "❌ does not pass check" if problems else "✅ passes check"))
        print()
        if plan and plan.get("mode") in ("flexible", "draft"):
            print(mode_line(plan))
            if plan.get("mode") == "draft":
                from . import plan_draft
                for l in plan_draft.frame_lines(plan):
                    print()
                    print(l)
            print()
        if problems:
            print("Problems:")
            for p in problems:
                print("- " + p)
            print()
        if readme:
            print("<details open><summary>The run (README.md — agreed too)</summary>\n\n~~~~markdown")
            print(readme.rstrip("\n"))
            print("~~~~\n\n</details>\n")
        print("| | file | sha256 |\n|---|---|---|")
        for k in plan_source.keys(src):
            print("| %s | `%s` | `%s` |" % (k, plan_source.repo_path(src[k]), shas.get(k) or "MISSING"))
        print("\nThe agreement will be of digest `%s` — `aipb playbook show %s` prints the same." % (digest[:16], name))
        if rows:
            print("\n| step | who | ensure |\n|---|---|---|")
            for sid, who, ens, kind in rows:
                print("| %s%s | %s | %s |" % ("⤷ " if kind == "recovery" else "", sid, who,
                                              " ".join(ens.split()).replace("|", "\\|")))
        if text is not None:
            print("\n<details><summary>The expanded playbook (what the person agrees to)</summary>\n\n~~~~markdown")
            print(text.rstrip("\n"))
            print("~~~~\n\n</details>")
    else:
        if readme:
            print(readme.rstrip("\n"))
            print("=" * 40)
        if text is not None:
            print(text.rstrip("\n"))
            print("-" * 40)
        for k in plan_source.keys(src):
            print("%-8s %s  sha256 %s" % (k, src[k], shas.get(k) or "MISSING"))
        if plan and plan.get("mode") in ("flexible", "draft"):
            print(mode_line(plan))
            if plan.get("mode") == "draft":
                from . import plan_draft
                for l in plan_draft.frame_lines(plan):
                    print(l)
        print("digest   %s" % digest)
        width = max([len(r[0]) for r in rows] + [2])
        for sid, who, ens, kind in rows:
            print((" %%-%ds  %%-14s %%s" % width) % (sid, who, " ".join(ens.split())[:100]))
    for p in problems + plan_source.warnings(src):
        print("aipb playbook: " + p, file=sys.stderr)
    return 1 if problems else 0


def _contract_out(contract: str, mode: str, digest: str, as_json: bool) -> int:
    import json
    if as_json:
        print(json.dumps({"contract": contract, "mode": mode, "digest": digest}, ensure_ascii=False))
    else:
        print(contract)
    return 0


def contract_playbook(cfg: dict, arg: str, as_json: bool) -> int:
    """`aipb playbook contract <name|run-id>`: the contract identifier — the digest the agreement of the playbook is of."""
    if plan_run_marks.is_run(arg):
        d, err = plan_run_marks.fetch(cfg, arg)
        if d is None:
            return _fail(err)
        contract, mode = d.get("contract") or "", d.get("mode") or ""
        if not contract:
            # read the run's version through the existing version route
            res = bridge.api(cfg, "GET", "/api/v1/playbooks/%s/versions/%s" % (d.get("playbook"), d.get("version")))
            if not res.ok:
                return _fail("run %s: the version could not be read: %s" % (arg, res.reason()))
            data = res.json() or {}
            contract = data.get("digest") or ""
            mode = ((data.get("plan") or {}).get("mode") or "strict") if isinstance(data.get("plan"), dict) else "strict"
        if not contract:
            return _fail("run %s: the server gave no contract identifier" % arg)
        return _contract_out(contract, mode or "strict", contract, as_json)
    if not plan_store.valid(arg):
        return _fail("no playbook %r — give a playbook name, a run id or --concept <file>" % arg, 2)
    try:
        text, plan, sha, st = load(arg)
    except ValueError as e:
        msg = str(e)
        return _fail(msg, 2 if msg.startswith("no playbook ") else 1)
    return _contract_out(sha, plan.get("mode") or "strict", sha, as_json)


def contract_concept(cfg: dict, concept: str, values: str, as_json: bool) -> int:
    """`aipb playbook contract --concept <file> [--values <file>]`: the identifier of a concept file (with the values of a run)."""
    from . import plan_source
    for f, what in ((concept, "concept"), (values, "values")):
        if f and not os.path.isfile(f):
            return _fail("no %s file %s" % (what, f), 2)
    if plan_source.is_concept_name(concept) and plan_source.name_clash(os.path.dirname(os.path.abspath(concept))):
        return _fail("not read — " + plan_source.name_clash(os.path.dirname(os.path.abspath(concept))), 2)
    src = {"concept": os.path.abspath(concept)}
    if values:
        src["values"] = os.path.abspath(values)  # before the folder walk, so the values file is not also a concept-file
    src = plan_source.with_includes(src)
    text, hard, problems = plan_source.build(src)
    if text is None:
        return _fail("the playbook does not read: %s" % "; ".join(hard or problems or ["not readable"]))
    plan, errors = plan_format.parse(text)
    if plan is None or errors:
        return _fail("the playbook does not parse: %s" % "; ".join(errors))
    try:
        shas = plan_source.files(src)
    except ValueError as e:
        return _fail(str(e))
    digest = plan_source.digest(src, shas)
    return _contract_out(digest, plan.get("mode") or "strict", digest, as_json)


def _new_autorun(name: str, case: str, as_json: bool) -> int:
    """`new --run` of a concept with an `autorun:` block: exit 0 agreed by the standing agreement, 3 a draft, 1 refused."""
    import json
    from . import plan_autorun
    res = plan_autorun.create(config.load(), name, case)
    code = {"agreed": 0, "draft": 3}.get(res["outcome"], 1)
    if as_json:
        print(json.dumps(res, ensure_ascii=False, sort_keys=True))
    elif res["outcome"] == "agreed":
        print("aipb playbook: %s agreed by autorun (standing agreement of %s @%s), started by %s — its first steps are "
              "announced to their actors" % (name, res["standing_by"], res["standing"], res["caller"]))
    elif res["outcome"] == "draft":
        print("aipb playbook: %s created as a draft — %s\naipb playbook: the person agrees it as any run: aipb playbook ask %s (chat unavailable: /playbook agree %s)"
              % (name, res["reason"], name, name), file=sys.stderr)
    else:
        print("aipb playbook: refused — %s" % res["reason"], file=sys.stderr)
    return code


_RUN_SHAPED = "playbook name %r is the shape of a run id of the plugin (run- and twelve hex digits): its commands would go to the plugin — choose another name"


def _clash(concept: str) -> str:
    """The refusal of a concept whose folder holds both concept names (a playbook that is not one is no clash), else ""."""
    from . import plan_source
    return plan_source.name_clash(os.path.dirname(os.path.abspath(concept))) if plan_source.is_concept_name(concept) else ""


def _no_values(concept: str, values: str) -> bool:
    """A values file that holds no value, for a concept whose text asks for some: the concept is shared as a template."""
    from . import plan_source
    try:
        with open(values, encoding="utf-8", newline="") as f:
            given, errors = plan_source.parse_values(f.read())
        with open(concept, encoding="utf-8", newline="") as f:
            text, _ = plan_source.splice(f.read(), concept)
    except (OSError, UnicodeDecodeError):
        return False
    return not given and not errors and any(n != "PLAN" for n in plan_source.PLACEHOLDER.findall(text))


def new(name: str, src: str, concept: str = "", values: str = "", case: str = "", as_json: bool = False, thread: str = "",
        start: Optional[dict] = None, local: str = "") -> int:
    from . import plan_request
    if case:
        from . import plan_autorun, plan_source
        csrc, err = plan_source.case_source(case)
        if not csrc:
            return _fail(err, 2)
        if csrc.get("concept") and _clash(csrc["concept"]):
            return _fail("not created — " + _clash(csrc["concept"]))
        name = name or plan_source.case_name(case)
        if not plan_store.valid(name):
            return _fail("bad playbook name %r — [a-z0-9][a-z0-9-]*; give a name: aipb playbook new <name> --run <dir>" % name, 2)
        if plan_run_marks.is_run(name):
            return _fail(_RUN_SHAPED % name, 2)
        if plan_store.read(name)[0] is not None or plan_store.source(name):
            if as_json:
                import json
                print(json.dumps({"outcome": "refused", "name": name, "reason": "playbook %r exists" % name}))
                return 1
            return _fail("playbook %r exists" % name)
        by_role = bool(csrc.get("concept")) and not local and plan_autorun.eligible(config.load(), csrc["concept"])
        if by_role:
            asked = plan_request.new_case(config.load(), case, as_json, thread, start)  # a concept the plugin holds: the plugin makes the run
            if asked is not None:
                return asked
        if start:
            return _fail(plan_request.LOCAL_NO_CONDITIONS if local else plan_request.START_NEEDS_PLUGIN, 2)
        if csrc.get("concept"):
            gate = plan_request.local_gate(config.load(), csrc["concept"], local, "run " + name)  # the plugin is the default place of a run (D80)
            if gate is not None:
                return gate
        if by_role:
            return _new_autorun(name, case, as_json)
        if csrc.get("concept"):
            body, hard, bproblems = plan_source.build(csrc, name)
            if "every step is skipped by the values" in (hard + bproblems):
                return _fail("not created — every step is skipped by the values")
        plan_source.write_source(plan_store.path(name), {"case": csrc["case"]}, "")
        if local:
            plan_store.append(name, {"ev": "local", "why": local})  # the first line of the run's journal: why it is not the plugin's
        print("aipb playbook: %s = run %s (values.env, README.md and the concept it names — read in place) — then: "
              "aipb playbook check %s; aipb playbook show %s" % (name, csrc["case"], name, name))
        return 0
    if not plan_store.valid(name):
        return _fail("bad playbook name %r — [a-z0-9][a-z0-9-]*" % name, 2)
    if plan_run_marks.is_run(name):
        return _fail(_RUN_SHAPED % name, 2)
    if plan_store.read(name)[0] is not None or plan_store.source(name):
        return _fail("playbook %r exists" % name)
    if start:
        return _fail(plan_request.START_NEEDS_PLUGIN, 2)
    if values and not concept:
        from . import plan_source
        concept = plan_source.concept_of(values) or ""
    if concept or values:
        if not concept:
            return _fail("a values file needs its concept: --concept <file>", 2)
        for f in (concept, values):
            if f and not os.path.isfile(f):
                return _fail("no file %s" % f, 2)
        if _clash(concept):
            return _fail("not created — " + _clash(concept))
        from . import plan_source
        if values and _no_values(concept, values):
            values = ""  # a values file with no value in it, for a concept that asks for values: a template
        plan_source.write_source(plan_store.path(name), concept, values)
        if not values:
            print("aipb playbook: %s = the template %s (read in place, not copied; every run brings its own values) — then: aipb playbook check %s; "
                  "aipb playbook share %s; a run: aipb playbook run %s NAME=value … --thread <post>" % (name, os.path.abspath(concept), name, name, name))
            return 0
        print("aipb playbook: %s = %s + %s (read in place, not copied) — then: aipb playbook check %s; aipb playbook show %s"
              % (name, os.path.abspath(concept), os.path.abspath(values), name, name))
        return 0
    if src:
        from . import plan_source
        try:
            with open(src, encoding="utf-8", newline="") as f:
                has_include = plan_source.INCLUDE_LINE.search(f.read())
        except (OSError, UnicodeDecodeError):
            has_include = None  # the read below says why
        if has_include:
            return _fail("%s has `# include:` lines: a concept is made with `aipb playbook new %s --concept %s` (values per run, or `--values <file>`)"
                         % (src, name, src), 2)
    text = TEMPLATE
    if src:
        try:
            with open(src, encoding="utf-8", newline="") as f:
                text = f.read()
        except OSError as e:
            return _fail("cannot read %s: %s" % (src, e), 2)
    print("aipb playbook: %s — fill it in, then: aipb playbook check %s" % (plan_store.write(name, text), name))
    return 0


def _run_mark(cfg: dict, cmd: str, rest: List[str]) -> int:
    """`<cmd> <run-id> <step> …` of a run of the plugin (`plan_run_marks`): the words each act needs are asked for here, as for a local one."""
    run = rest[0]
    if cmd == "show":
        if len(rest) == 1:
            return plan_run_marks.show(cfg, run)
        flags = rest[1:]
        if all(f in ("--full", "--explanations") for f in flags):
            return plan_run_marks.show(cfg, run, explanations="--explanations" in flags)
        return _fail("usage: aipb playbook show <run-id> [--full] [--explanations]", 2)
    proof, rest = _opt(rest, "--proof")
    why, rest = _opt(rest, "--why")
    variant, rest = _opt(rest, "--variant")
    attempt_s, rest = _opt(rest, "--attempt")
    rev_s, rest = _opt(rest, "--rev")
    rev = _attempt_num(rev_s)
    if rev is None or (rev_s and rev <= 0):
        return _fail("--rev needs a whole number: --rev <n>", 2)
    if rev_s and cmd != "start":
        return _fail("--rev is for start, not " + cmd, 2)
    rolled = "--rolled-back" in rest
    rest = [a for a in rest if a != "--rolled-back"]
    attempt = _attempt_num(attempt_s)
    if attempt is None:
        return _fail("--attempt needs a whole number: --attempt <n>", 2)
    need = {"start": 2, "done": 2, "fail": 2, "take": 2, "stop": 2, "wait": 2, "skip": 2, "decide": 3, "choose": 3,
            "variant": 3}[cmd]
    if len(rest) != need:
        return _fail("usage: aipb playbook %s <run-id> <step>%s" % (
            cmd, " yes|no" if cmd == "decide" else (" <variant>" if cmd in ("choose", "variant") else "")), 2)
    if cmd in ("done", "decide") and not proof.strip():  # proof required for a plugin run too (the plugin asks it of a decide as well)
        return _fail('a proof is required: --proof "<%s>"' % ("the output the answer rests on" if cmd == "decide" else "a link, a number, an output"), 2)
    if cmd in ("fail", "take", "stop", "wait", "skip") and not why.strip():
        return _fail('say why: --why "…"', 2)
    if cmd == "decide" and rest[2] not in ("yes", "no"):
        return _fail("the answer is yes or no", 2)
    if cmd == "start" and attempt_s:
        return _fail("--attempt is for done, fail, wait or rolled-back, not start", 2)
    if cmd in ("choose", "variant"):
        if variant:
            return _fail("--attempt and --variant are not flags of choose: aipb playbook choose <run-id> <step> <variant> --why \"<reason>\"", 2)
        if attempt_s:
            return _fail("--attempt is for done, fail, wait or rolled-back, not choose", 2)
        if not why.strip():
            return _fail("why is required for choose", 2)
        return plan_run_marks.mark(cfg, "variant", run, rest[1], why=why, value=rest[2])
    value = rest[2] if cmd == "decide" else (variant if cmd in ("start", "done", "fail", "wait") else "")
    return plan_run_marks.mark(cfg, "rolled-back" if rolled and cmd == "fail" else cmd, run, rest[1], proof=proof, why=why,
                               value=value, attempt=attempt if cmd != "start" else 0, rev=rev if cmd == "start" else 0)


def _attempt_num(text: str):
    """An --attempt value: 0 when absent, the whole number when it reads as one, None when it does not."""
    if not text:
        return 0
    if not re.fullmatch(r"[0-9]{1,9}", text):
        return None
    return int(text)


_VALUE_FLAGS = ("--attempt", "--case", "--concept", "--folder", "--for", "--format", "--from", "--local", "--mode",
                "--must", "--name", "--off", "--on", "--proof", "--rev", "--role", "--run", "--seen", "--since", "--tag",
                "--term", "--thread", "--values", "--values-json", "--variant", "--why")
_KNOWN_FLAGS = frozenset(_VALUE_FLAGS + ("--all", "--card", "--dry-run", "--explanations", "--force", "--full",
                                         "--help", "--inline-values", "--json", "--move", "--rolled-back"))


def _missing_msg(flag: str) -> str:
    if flag in ("--run", "--case"):
        return "%s needs a run folder: %s <dir> (use %s=<dir> when the value starts with --)" % (flag, flag, flag)
    return "%s needs a value (use %s=<value> when the value starts with --)" % (flag, flag)


def _is_flag(tok: str) -> bool:
    return tok.partition("=")[0] in _KNOWN_FLAGS


def _next_value(rest: List[str], i: int, flag: str) -> str:
    """The value of `flag` at `rest[i]`: absent or a known flag after it is a missing value, never a value."""
    if i + 1 >= len(rest) or _is_flag(rest[i + 1]):
        raise _Usage(_missing_msg(flag))
    return rest[i + 1]


def _opt(rest: List[str], flag: str) -> Tuple[str, List[str]]:
    i, prefix = 0, flag + "="
    while i < len(rest):
        tok = rest[i]
        if tok == flag:
            return _next_value(rest, i, flag), rest[:i] + rest[i + 2:]
        if tok.startswith(prefix):
            value = tok[len(prefix):]
            if not value:
                raise _Usage(_missing_msg(flag))
            return value, rest[:i] + rest[i + 1:]
        name, eq, value = tok.partition("=")
        if name in _VALUE_FLAGS:
            if eq:
                if not value:
                    raise _Usage(_missing_msg(name))
                i += 1
            else:
                _next_value(rest, i, name)
                i += 2
        else:
            i += 1
    return "", rest


def _opt_all(rest: List[str], flag: str) -> Tuple[List[str], List[str]]:
    """Every value of a repeatable flag (`--must <v>` or `--must=<v>`), the rest; a missing value is a usage error."""
    out: List[str] = []
    i, prefix = 0, flag + "="
    while i < len(rest):
        tok = rest[i]
        if tok == flag:
            out.append(_next_value(rest, i, flag))
            rest = rest[:i] + rest[i + 2:]
        elif tok.startswith(prefix):
            value = tok[len(prefix):]
            if not value:
                raise _Usage(_missing_msg(flag))
            out.append(value)
            rest = rest[:i] + rest[i + 1:]
        else:
            i += 1
    return out, rest


TEMPLATE_VERBS = ("start", "done", "fail", "decide", "take", "stop", "wait", "skip", "pause", "choose")


def is_template(name: str) -> bool:
    """A playbook of a concept with no values: a run of it has values of its own, and lives in the plugin."""
    from . import plan_source
    data = plan_source.raw_source(plan_store.path(name))
    if not (data and not data.get("case") and data.get("concept") and not data.get("values")):
        return False
    return bool(placeholders_of(name))


def placeholders_of(name: str) -> List[str]:
    """The names a template's text asks the values of a run for (the built-in PLAN is the run's own); a concept that asks for none
    is an ordinary playbook."""
    from . import plan_source
    text = plan_store.read(name)[0] or ""
    return sorted(set(n for n in plan_source.PLACEHOLDER.findall(text) if n != "PLAN"))


TEMPLATE_LINE = "playbook %s is a template: its runs live in the plugin (`aipb playbook run %s NAME=… --thread <post>` or Start on its page)"


def _opt_local(rest: List[str]) -> Tuple[str, List[str]]:
    """`--local "<why>"`: a run made on this machine although the plugin could take it. The reason is required."""
    if "--local" not in rest and not any(a.startswith("--local=") for a in rest):
        return "", rest
    why, rest = _opt(rest, "--local")
    if len(why.strip()) < 10:
        raise _Usage('--local needs a reason of at least 10 characters: --local "<why the plugin is not used>"')
    return why.strip(), rest


def _start_flags(rest: List[str]) -> Tuple[dict, List[str]]:
    """--on <n>, --since <dur>, --seen <dur> of a run the plugin starts on its own: {name: value} for those given."""
    got: dict = {}
    for name in ("on", "since", "seen"):
        flag = "--" + name
        if flag in rest or any(a.startswith(flag + "=") for a in rest):
            got[name], rest = _opt(rest, flag)
    return got, rest


class _Usage(Exception):
    """A command line that cannot be read: said once, exit 2."""


def _opt_run(rest: List[str]) -> Tuple[str, List[str]]:
    """The run folder: `--run <dir>`; `--case <dir>` is its old spelling, still accepted (not shown in the help). Both together, or
    the flag without a folder, is a usage error."""
    got = []
    for flag in ("--run", "--case"):
        if flag in rest or any(a.startswith(flag + "=") for a in rest):
            i = next(i for i, a in enumerate(rest) if a == flag or a.startswith(flag + "="))
            if rest[i].startswith(flag + "="):
                value = rest[i][len(flag) + 1:]
                if not value:
                    raise _Usage(_missing_msg(flag))
                got.append(value)
                rest = rest[:i] + rest[i + 1:]
            else:
                got.append(_next_value(rest, i, flag))
                rest = rest[:i] + rest[i + 2:]
    if len(got) > 1:
        raise _Usage("give the run folder once: --run <dir>")
    return (got[0] if got else ""), rest


def main(argv: list) -> int:
    cfg = config.load()
    from . import plan_runs
    plan_runs.remember(cfg)  # the mirror of an append reads the configuration this command has already read
    try:
        return _main(argv, cfg)
    except _Usage as e:
        return _fail(str(e), 2)
    finally:
        plan_runs.remember(None)


def _main(argv: list, cfg: dict) -> int:
    cmd, rest = (argv[0], list(argv[1:])) if argv else ("", [])
    if cmd in ("adopt", "thread", "pause") and rest and rest[0] in ("-h", "--help"):
        print(__doc__)
        return 0
    move = False
    if cmd == "thread":  # `--move` may stand before, between or after the two positionals
        move = "--move" in rest
        rest = [a for a in rest if a != "--move"]
        if any(a.startswith("--") for a in rest):
            raise _Usage("unknown flag for thread: aipb playbook thread <name> <root> [--move]")
    if cmd in ("adopt", "thread") and rest and not plan_store.valid(rest[0]):  # a name that is no playbook's makes no folder, no traceback
        print("aipb playbook %s: %r is no playbook name (a-z, 0-9, '-')" % (cmd, rest[0]), file=sys.stderr)
        return 2
    if (cmd in TEMPLATE_VERBS or (cmd == "ask" and len(rest) >= 2)) and rest and plan_store.valid(rest[0]) and is_template(rest[0]):
        return _fail(TEMPLATE_LINE % (rest[0], rest[0]))
    if cmd == "ls" and rest in ([], ["--all"]):
        return ls("--all" in rest, cfg)
    if cmd == "new" and rest:
        src, rest = _opt(rest, "--from")
        concept, rest = _opt(rest, "--concept")
        values, rest = _opt(rest, "--values")
        thread, rest = _opt(rest, "--thread")
        start_args, rest = _start_flags(rest)
        case, rest = _opt_run(rest)
        local, rest = _opt_local(rest)
        as_json = "--json" in rest
        rest = [a for a in rest if a != "--json"]
        if len(rest) == 1 or (case and not rest):
            return new(rest[0] if rest else "", src, concept, values, case, as_json, thread, start_args, local)
    if cmd == "check" and len(rest) == 1:
        known = known_actors(cfg)
        out = problems(cfg, rest[0], known, warnings=[])  # concept_warnings below prints them once
        for p in out:
            print("aipb playbook: " + p, file=sys.stderr)
        if plan_store.valid(rest[0]) and is_template(rest[0]):
            print("aipb playbook: template: every run brings values for %s" % (", ".join(placeholders_of(rest[0])) or "nothing"))
        if plan_store.valid(rest[0]):
            from . import plan_source
            for w in plan_source.warnings(plan_store.source(rest[0])):
                print("aipb playbook: " + w, file=sys.stderr)
            csrc = plan_store.source(rest[0])
            if csrc and csrc.get("concept"):
                from . import plan_autorun
                for w in plan_autorun.concept_warnings(cfg, csrc["concept"]):
                    print("aipb playbook: " + w, file=sys.stderr)
        for note in heads_up(cfg, rest[0], known):
            print("aipb playbook: warning: " + note, file=sys.stderr)
        if plan_store.valid(rest[0]):
            for note in plan_format.within_warnings(plan_store.read(rest[0])[1]):
                print("aipb playbook: warning: " + note, file=sys.stderr)
        if not out:
            if plan_store.valid(rest[0]):
                parsed = plan_store.read(rest[0])[1]
                if parsed and parsed.get("mode") in ("flexible", "draft"):
                    print(mode_line(parsed))
                    if parsed.get("mode") == "draft":
                        from . import plan_draft
                        for l in plan_draft.frame_lines(parsed):
                            print(l)
            print("aipb playbook: %s can be agreed — the person: aipb playbook ask %s (chat unavailable: /playbook agree %s)"
                  % (rest[0], rest[0], rest[0]))
        return 1 if out else 0
    if cmd == "set-value" and len(rest) >= 2 and all(re.match(r"^[A-Z][A-Z0-9_]*=", a) for a in rest[1:]):
        from . import plan_values
        return plan_values.set_value(cfg, rest[0], rest[1:])
    if cmd == "relocate":
        concept, rest = _opt(rest, "--concept")
        values, rest = _opt(rest, "--values")
        case, rest = _opt_run(rest)
        dry = "--dry-run" in rest
        rest = [a for a in rest if a != "--dry-run"]
        if len(rest) == 1:
            from . import plan_relocate
            return plan_relocate.relocate(cfg, rest[0], case, concept, values, dry)
    if cmd == "verify" and len(rest) == 1:
        return verify(rest[0])
    if cmd == "contract":
        concept, rest = _opt(rest, "--concept")
        values, rest = _opt(rest, "--values")
        as_json = "--json" in rest
        rest = [a for a in rest if a != "--json"]
        if concept:
            if rest or (not values and False):
                return _fail("usage: aipb playbook contract <name|run-id> [--json] | aipb playbook contract --concept <file> [--values <file>] [--json]", 2)
            return contract_concept(cfg, concept, values, as_json)
        if values:
            return _fail("usage: --values needs --concept: aipb playbook contract --concept <file> [--values <file>]", 2)
        if len(rest) == 1:
            return contract_playbook(cfg, rest[0], as_json)
        return _fail("usage: aipb playbook contract <name|run-id> [--json] | aipb playbook contract --concept <file> [--values <file>] [--json]", 2)
    if cmd == "share" and len(rest) == 1:
        from . import plan_share
        return plan_share.share(cfg, rest[0])
    if cmd == "concepts" and not rest:
        from . import plan_autorun
        return plan_autorun.listing(cfg)
    if cmd in ("start", "done", "fail", "decide", "take", "stop", "wait", "skip", "show", "choose", "variant") and rest and plan_run_marks.is_run(rest[0]):
        return _run_mark(cfg, cmd, rest)  # a run the plugin made: no local playbook, the plugin decides
    if cmd == "pause":
        why, rest = _opt(rest, "--why")
        for_, rest = _opt(rest, "--for")
        if len(rest) == 2 or (len(rest) == 1 and not plan_run_marks.is_run(rest[0])):
            return plan_run_marks.pause(cfg, rest[0], rest[1] if len(rest) > 1 else "", why, for_)
        return _fail(plan_run_marks.PAUSE_USAGE, 2)
    if cmd == "show" and len(rest) == 2 and rest[0] == "concept":
        from . import plan_autorun
        return plan_autorun.show_concept(cfg, rest[1])
    if cmd == "show" and "--card" in rest and 1 <= len([a for a in rest if not a.startswith("--")]) <= 2:
        args = [a for a in rest if not a.startswith("--")]
        return show_card(cfg, args[0], args[1] if len(args) > 1 else "")
    if cmd == "show" and len([a for a in rest if a != "--full"]) == 1:
        return show([a for a in rest if a != "--full"][0], "--full" in rest)
    if cmd == "case":
        concept, rest = _opt(rest, "--concept")
        vjson, rest = _opt(rest, "--values-json")
        force = "--force" in rest
        local, rest = _opt_local(rest)
        from . import plan_case, plan_request
        if concept:
            gate = plan_request.local_gate(cfg, os.path.abspath(concept), local, "run folder " + os.path.basename(os.path.abspath(rest[0]) if rest else ""))
            if gate is not None:
                return gate
        return plan_case.main([a for a in rest if a != "--force"], concept, vjson, force, local)
    if cmd == "run":
        vjson, rest = _opt(rest, "--values-json")
        thread, rest = _opt(rest, "--thread")
        start_args, rest = _start_flags(rest)
        as_json = "--json" in rest
        from . import plan_run_request
        return plan_run_request.main(cfg, [a for a in rest if a != "--json"], vjson, as_json, thread, start_args)
    if cmd == "render":
        concept, rest = _opt(rest, "--concept")
        values, rest = _opt(rest, "--values")
        nm, rest = _opt(rest, "--name")
        fmt, rest = _opt(rest, "--format")
        case, rest = _opt_run(rest)
        if not rest and fmt in ("", "text", "md"):
            return render(concept, values, nm, fmt or "text", case)
    if cmd == "decide":
        proof, rest = _opt(rest, "--proof")
        if len(rest) == 3:
            ok, text = decide(cfg, rest[0], rest[1], rest[2], proof)
            print("aipb playbook: " + text, file=sys.stdout if ok else sys.stderr)
            return 0 if ok else 1
    if cmd == "step" and len(rest) == 2:
        return step_revision(cfg, rest[0], rest[1])
    if cmd == "draft":
        sub = rest[0] if rest else ""
        if sub == "finish":
            specs, left = _opt_all(rest[1:], "--must")
            if len(left) != 1:
                raise _Usage("usage: aipb playbook draft finish <name|run-id> --must <n>=<evidence> …")
            return draft_finish(cfg, left[0], specs)
        if sub == "export":
            mode, left = _opt(rest[1:], "--mode")
            inline = "--inline-values" in left
            left = [a for a in left if a != "--inline-values"]
            if len(left) != 2:
                raise _Usage("usage: aipb playbook draft export <name|run-id> <dir> [--mode strict|flexible] [--inline-values]")
            return draft_export(cfg, left[0], left[1], mode, inline)
        raise _Usage("usage: aipb playbook draft finish <name|run-id> --must <n>=<evidence> … | "
                     "aipb playbook draft export <name|run-id> <dir> [--mode strict|flexible] [--inline-values]")
    if cmd in ("start", "done", "fail", "wait") or cmd == "choose":
        variant, rest = _opt(rest, "--variant")
        attempt_s, rest = _opt(rest, "--attempt")
        attempt = _attempt_num(attempt_s)
        if attempt is None:
            return _fail("--attempt needs a whole number: --attempt <n>", 2)
        if cmd == "start":
            rev_s, rest = _opt(rest, "--rev")
            rev = _attempt_num(rev_s)
            if rev is None or (rev_s and rev <= 0):
                return _fail("--rev needs a whole number: --rev <n>", 2)
            if attempt_s:
                return _fail("--attempt is for done, fail, wait or rolled-back, not start", 2)
            why, rest = _opt(rest, "--why")
            if len(rest) == 2:
                return start(cfg, rest[0], rest[1], variant, why, rev)
        elif "--rev" in rest:
            return _fail("--rev is for start, not " + cmd, 2)
        if cmd == "choose":
            if attempt_s or variant:
                return _fail("--attempt and --variant are not flags of choose: aipb playbook choose <playbook> <step> <variant> --why \"<reason>\"", 2)
            why, rest = _opt(rest, "--why")
            if len(rest) == 3:
                return choose(cfg, rest[0], rest[1], rest[2], why)
        if cmd == "done":
            proof, rest = _opt(rest, "--proof")
            if len(rest) == 2:
                return done(cfg, rest[0], rest[1], proof, attempt, variant)
        if cmd == "fail":
            rolled = "--rolled-back" in rest
            why, rest = _opt([a for a in rest if a != "--rolled-back"], "--why")
            if len(rest) == 2:
                return fail(cfg, rest[0], rest[1], why, rolled, attempt, variant)
        if cmd == "wait":
            why, rest = _opt(rest, "--why")
            if len(rest) == 2:
                return wait(cfg, rest[0], rest[1], why, attempt, variant)
    if cmd == "take":
        why, rest = _opt(rest, "--why")
        if len(rest) == 2:
            return take(cfg, rest[0], rest[1], why)
    if cmd == "stop":
        why, rest = _opt(rest, "--why")
        if len(rest) == 2:
            return stop(cfg, rest[0], rest[1], why)
    if cmd == "skip":
        why, rest = _opt(rest, "--why")
        if len(rest) == 2:
            return skip(cfg, rest[0], rest[1], why)
    if cmd == "ask" and len(rest) in (1, 2):
        return ask(cfg, rest[0]) if len(rest) == 1 else ask_step(cfg, rest[0], rest[1])
    if cmd == "autorun-ask" and (len(rest) == 1 or (len(rest) == 2 and rest[1] == "off")):
        from . import plan_request
        return plan_request.ask_standing(cfg, rest[0], "off" if len(rest) == 2 else "on")
    if cmd == "grant-ask":
        from . import plan_request
        return plan_request.grant_ask(cfg, rest)
    if cmd == "grants":
        from . import plan_request
        return plan_request.grants(cfg, rest)
    if cmd in ("archive", "cancel"):
        from . import plan_lifecycle
        code = plan_lifecycle.main(cfg, cmd, rest)
        if code is not None:
            return code
    if cmd == "adopt" and len(rest) == 1:
        with plan_store.locked(rest[0]):  # no mark is written between the fold that is sent and the flip
            ok, text = plan_runs.adopt(cfg, rest[0])
        print("aipb playbook: " + text, file=sys.stdout if ok else sys.stderr)
        return 0 if ok else 1
    if cmd == "watch" and not rest:
        from . import plan_handover
        for name, what, step, how in plan_handover.watch(cfg):
            print("aipb playbook: %s %s step %s → %s" % (name, what, step, how or "nowhere"))
        return 0
    if cmd == "thread" and len(rest) == 2:  # bind a thread that already exists (a case's work thread) instead of creating one
        return bind_thread(cfg, rest[0], rest[1], move)
    if cmd == "thread" and len(rest) == 1 and not move:
        from . import plan_handover
        root = plan_handover.ensure_thread(cfg, rest[0])
        if not root:
            return _fail("no thread: the ai-most bridge did not answer, or the channel refused the thread — see the line above")
        print("aipb playbook: thread %s" % root)
        return 0
    if cmd == "thread" and move:
        raise _Usage("--move needs a playbook name and a thread id: aipb playbook thread <name> <root> --move")
    print(__doc__, file=sys.stderr if cmd else sys.stdout)
    return 2


# the person ---------------------------------------------------------------------------------------------------------

PROMPT = re.compile(r"^\s*/(?:(?P<plug>ai-playbooks:)?(?P<cmd>playbook\s+agree)\s+"
                    r"([a-z0-9][a-z0-9-]*)(?:\s+(\d+|(?:[0-9]{4}(?:\.[0-9]{4})*-)?[a-z][a-z0-9-]*(?:\[[^\]\s]+\])?)(?:\s+(yes|no))?|\s+digest\s+([0-9a-f]{12}))?)\s*$")
AUTORUN = re.compile(r"^\s*/(?P<plug>ai-playbooks:)?playbook\s+autorun\s+([^\s]+)(?:\s+(off))?\s*$")
PREFIX_AUTORUN = "⚙️ /playbook autorun: "
PREFIX = "⚙️ /playbook agree: "
RELAY = "\n(Relay this to the person in one or two lines and do nothing else.)"


UNKNOWN = "the person"  # nobody can tell which person it is (several persons, no `playbook.owner`)


def _person(cfg: dict) -> str:
    """The terminal's login: `playbook.owner`, else the one person of `playbook.people`, else "the person"."""
    owner = str((cfg.get("playbook") or {}).get("owner") or "").strip()
    if owner:
        return owner
    p = sorted(people(cfg))
    return p[0] if len(p) == 1 else UNKNOWN


def approvers(cfg: dict, plan: dict) -> List[str]:
    """Who may agree to the playbook: its `Approvers:` line, else the persons of `playbook.people` (a placeholder
    default: today's behaviour, limited to that list); empty — nobody is named and any press is accepted."""
    return list(plan.get("approvers") or []) or sorted(people(cfg))


def agreer(cfg: dict, plan: dict, by: str, via: str) -> Tuple[str, str]:
    """(the login that agrees, "") or ("", why not). A known login must be an approver (logins compare without case).
    An unknown one (`by` empty or "the person"): with the plan's own `Approvers:` line it is accepted only for the chat of
    an ai-most that does not say who pressed, when the one approver is also the only person of the install; without the
    line it is today's behaviour — accepted."""
    cand = approvers(cfg, plan)
    listed = bool(plan.get("approvers"))
    if by and by != UNKNOWN:
        if not cand or by.lower() in {c.lower() for c in cand}:
            return by, ""
        return "", "%s may not agree to this playbook — its approvers: %s; nothing is agreed" % (by, ", ".join(cand))
    if not listed:
        return (cand[0] if len(cand) == 1 else UNKNOWN), ""
    if via == "chat" and len(cand) == 1 and people(cfg) <= {cand[0]}:
        return cand[0], ""
    if via == "chat":
        return "", ("this ai-most does not say who pressed; update ai-most (the approvers are %s, and the press of one of "
                    "them cannot be told from another's) — nothing is agreed" % ", ".join(cand))
    return "", ("the terminal's login is not known, and the playbook names its approvers (%s): %s — "
                "nothing is agreed" % (", ".join(cand), config.owner_hint()))


def agree_view(name: str, plan: dict, st: dict) -> dict:
    """The plan as far as who may agree it goes: after an agreement, whatever is pending, the approvers are the ones that
    agreement recorded — not the ones the changed values or an edited concept line name, or whoever edits a local file would
    make themselves an approver and agree their own edit."""
    if st.get("agreed") and st.get("pending"):
        from . import plan_values
        stood = plan_values.prior_approvers(name, st, plan)
        return dict(plan, approvers=["\0nobody"] if stood is None else stood)  # nobody can be told: no press matches
    return plan


def standing_approvers(name: str, plan: dict, st: dict) -> List[str]:
    """The `Approvers:` in force after the agreement being recorded. They are only narrowed by an edit or a press: a name the
    standing set does not hold comes in only as the value of an approver placeholder of the agreed concept (inside its
    bound — `check` holds that), never from a concept line, so whatever is edited the plan's line is only filtered."""
    now = list(plan.get("approvers") or [])
    if not st.get("agreed"):
        return now
    from . import plan_values
    stood = plan_values.prior_approvers(name, st, plan) or []
    allowed = stood + plan_values.approver_value_names(name, st, plan_store.source(name))
    low = {a.lower() for a in allowed}
    return [a for a in now if a.lower() in low] or stood


def started_by_values(name: str, plan: dict, st: dict) -> str:
    """Why the new values cannot be agreed: a step is started and not done, and the change would drop its mark. "" — nothing."""
    if st["agreed"] and "values" in (st.get("pending") or []):
        from . import plan_values
        stale = plan_values.started(name, st, plan, plan, plan_store.journal(name))
        if stale:
            return plan_values.refuse_started(name, stale, "the new value")
    return ""


def approve(cfg: dict, name: str, via: str, sid: str, by: str, read: Optional[str] = None) -> Tuple[bool, str]:
    """Record the person's agreement to the current content, if it passes `check`.
    `read` (the terminal only): the digest the person read or named, "" — none; it is held to the text recorded here (D79)."""
    from . import plan_share
    if plan_share.is_shared(name):
        return False, ("%s is shared: its agreement is a person's press on the card in its thread, checked by the plugin on the "
                       "server — the terminal does not agree it. Ask for the card: aipb playbook ask %s" % (name, name))
    if is_template(name):  # its text still has its placeholders: it is agreed in the plugin, where it is shared
        return False, "not agreed — " + TEMPLATE_LINE % (name, name)
    out = problems(cfg, name)
    if out:
        return False, "not agreed — %s cannot be agreed yet:\n- %s" % (name, "\n- ".join(out))
    text, plan, sha, st = load(name)
    if st["current"]:
        return True, "%s is already agreed (@%s)" % (name, sha[:8])
    by, why = agreer(cfg, agree_view(name, plan, st), by, "chat" if via == "chat" else "terminal")
    if why:
        return False, "not agreed — " + why
    if read is not None:
        gone = _read_changed(name, read, sha[:12])
        if gone:
            return False, gone
    rec = {"ev": "approve", "by": by, "via": via, "sid": sid, "sha": sha}
    src = plan_store.source(name)
    kept = {"plan.md": text}
    scope = ""
    if src:  # which files were read: `show` names the one that changes later
        from . import plan_source
        pend = st.get("pending") or []
        held = started_by_values(name, plan, st)
        if held:
            return False, "not agreed — " + held
        scope = pend[0] if len(pend) == 1 else ""
        shas = plan_source.files(src)
        rec["files"] = {k: {"path": plan_source.entry_path(src, k), "sha": shas[k]} for k in plan_source.keys(src)}
        rec["approvers"] = standing_approvers(name, plan, st)
        if scope:
            rec["scope"] = scope
        kept = plan_source.texts(src)
    plan_store.append(name, rec)
    try:
        plan_store.keep_agreed(name, sha, kept, rec.get("files"))  # what a later edit is compared with
    except OSError as e:
        _log("%s agreed copy: %r" % (name, e))
    _log("%s approve @%s by %s via %s" % (name, sha[:8], by, via))
    try:
        from . import plan_handover
        plan_handover.ensure_thread(cfg, name)
    except Exception as e:  # no thread is not a reason to undo the agreement
        _log("%s thread: %r" % (name, e))
    _after_mark(cfg, name)
    part = {"values": " The agreement of the concept stands; an edit of the values withdraws this one.",
            "concept": " The agreement of the values stands; an edit of the concept withdraws this one."}.get(
        scope, " An edit of the playbook withdraws the part of the agreement it touches." if src else " Any edit of the playbook "
        "withdraws this agreement.")
    return True, ("agreed %s @%s by %s. From now on its steps run without questions — including the merges and "
                  "rollouts they name; anything not in it still asks.%s" % (name, sha[:8], by, part)) + "".join("\nHeads-up: " + w for w in heads_up(cfg, name))


@_refusals(True)
def person_ok(cfg: dict, name: str, n: str, via: str, by: str, record: str = "") -> Tuple[bool, str]:
    """The person's "ok" for a person's step (or the go of a Confirm step)."""
    if is_template(name):
        return False, TEMPLATE_LINE % (name, name)
    with plan_store.locked(name):  # the check and the write are one step, also when the write adopts the run
        ok, msg, wrote = _person_ok(cfg, name, n, via, by, record)
    if wrote:
        _after_mark(cfg, name)
    return ok, msg


@_refusals(True)
def person_cannot(cfg: dict, name: str, n: str, via: str, by: str, record: str = "") -> Tuple[bool, str]:
    """The person's "Cannot" for their step: the step is marked failed, and its If not runs as for any failed step."""
    with plan_store.locked(name):
        ok, msg, wrote = _person_cannot(cfg, name, n, via, by, record)
    if not wrote:
        return ok, msg
    _after_mark(cfg, name)
    s = _step(load(name)[1], n)
    mark = load(name)[3]["marks"][s["num"]]
    return True, "marked failed (If not: %s) — now %s %s" % (
        s["if_not"]["kind"] + (" %d" % s["if_not"]["n"] if s["if_not"]["n"] else ""), mark, plan_store.MARKS[mark])


def _person_ok(cfg: dict, name: str, n: str, via: str, by: str, record: str = "") -> Tuple[bool, str, bool]:
    """The person's "ok" for a person's step."""
    try:
        text, plan, sha, st = load(name)
    except ValueError as e:
        return False, str(e), False
    if not st["current"]:
        return False, _agreement_line(st), False
    s = _step(plan, n)
    if not s:
        return False, "no step %s in %s" % (n, name), False
    if s["who"] not in people(cfg):
        if s.get("confirm") == "yes" and st["marks"][s["num"]] == "wait":
            if go_given(name, s["num"], sha, plan) or group_go(plan, name, s, sha):  # one go, one start: a second press adds no line
                return False, "the go of step %s is given already — %s may start it" % (s["num"], s["who"]), False
            plan_store.append(name, dict({"ev": "go", "step": s["num"], "by": by, "via": via, "sha": sha, "sid": _edge_sid(via, by, record),
                                          **_draft_mark_extra(plan, name, s)}, **({"record": record} if record else {})))
            _log("%s step %s go by %s via %s" % (name, s["num"], by, via))
            return True, "go for step %s «%s» of %s (%s may start it now)" % (
                plan_cards.name(s), plan_cards.spoken(s), name, s["who"]), True
        return False, "step %s is %s's, not a person's — its actor marks it" % (s["num"], s["who"]), False
    missing = _waits_for(st, s)
    if missing:
        return False, "step %s waits for step %s" % (s["num"], ", ".join(str(a) for a in missing)), False
    lw = plan_store.loop_wait(plan, st, s)
    if lw:
        return False, lw, False
    if st["marks"][s["num"]] == "done":
        return True, "step %s is already done" % s["num"], False
    plan_store.append(name, dict({"ev": "done", "step": s["num"], "by": by, "via": via, "sha": sha, "sid": _edge_sid(via, by, record),
                                  "sfp": plan_store.step_fp(s, plan.get("mode") or "strict"), "proof": "%s: ok from %s" % (via, by),
                                  **_draft_mark_extra(plan, name, s)}, **({"record": record} if record else {})))
    _log("%s step %s ok by %s via %s" % (name, s["num"], by, via))
    return True, "step %s «%s» of %s done (ok from %s)" % (plan_cards.name(s), plan_cards.spoken(s), name, by), True


def _person_cannot(cfg: dict, name: str, n: str, via: str, by: str, record: str = "") -> Tuple[bool, str, bool]:
    """The person's "Cannot" for their step: the step is marked failed, and its If not runs as for any failed step."""
    try:
        text, plan, sha, st = load(name)
    except ValueError as e:
        return False, str(e), False
    if not st["current"]:
        return False, _agreement_line(st), False
    s = _step(plan, n)
    if not s or s["who"] not in people(cfg) or s.get("kind") in ("if", "while"):
        return False, "no person's step %s in %s" % (n, name), False
    missing = _waits_for(st, s)
    if missing:
        return False, "step %s waits for step %s" % (s["num"], ", ".join(str(a) for a in missing)), False
    lw = plan_store.loop_wait(plan, st, s)
    if lw:
        return False, lw, False
    if st["marks"][s["num"]] != "wait":
        return False, "step %s is %s (%s) — it cannot fail now" % (s["num"], st["marks"][s["num"]], plan_store.MARKS[st["marks"][s["num"]]]), False
    plan_store.append(name, dict({"ev": "fail", "step": s["num"], "by": by, "via": via, "sha": sha, "sfp": plan_store.step_fp(s, plan.get("mode") or "strict"),
                                  "sid": _edge_sid(via, by, record), "why": "%s: cannot — pressed by %s" % (via, by),
                                  **_draft_mark_extra(plan, name, s)}, **({"record": record} if record else {})))
    _log("%s step %s cannot by %s via %s" % (name, s["num"], by, via))
    return True, "", True


def handle_prompt(data: dict) -> Optional[str]:
    """UserPromptSubmit: `/playbook agree <name> …` typed by the person;
    None — not this command. `/playbook free` and any other sub-word are not the hook's: they reach the skill."""
    a = AUTORUN.match(data.get("prompt") or "")
    if a:
        cfg = config.load(data.get("cwd") or None)
        if not a.group("plug") and session.bare_name_taken(cfg["_root"], "playbook"):
            return None
        from . import plan_autorun
        why = plan_autorun.not_a_person_session(data.get("session_id") or "")
        if why:
            return PREFIX_AUTORUN + "refused — " + why + RELAY
        ok, text = plan_autorun.person_verb(cfg, a.group(2), bool(a.group(3)), data.get("session_id") or "", _person(cfg),
                                            data.get("cwd") or "")
        return PREFIX_AUTORUN + text + RELAY
    m = PROMPT.match(data.get("prompt") or "")
    if not m:
        return None
    cfg = config.load(data.get("cwd") or None)
    if not m.group("plug") and session.bare_name_taken(cfg["_root"], "playbook"):
        return None
    name, n = m.group(3), m.group(4)
    by = _person(cfg)
    digest = m.group(6) or ""  # `agree <name> digest <12 hex>`: the word keeps a digest apart from a step id
    try:
        if n and m.group(5):
            ok, text = decide(cfg, name, n, m.group(5), "", "terminal", by)
        elif n:
            ok, text = person_ok(cfg, name, n, "terminal", by)
        else:
            ok, text = approve(cfg, name, "terminal", data.get("session_id") or "", by, digest or _shown(name))
    except ValueError as e:
        text = str(e)
    return PREFIX + text + RELAY


def _read_changed(name: str, seen: str, now: str) -> str:
    """Why the terminal agreement is not of what the person read: "" — nothing in the way (`seen`, the digest shown in full
    or named by the person, is the one of the text now); a playbook never shown in full and given no digest is refused (D79)."""
    if not seen:
        return ("playbook %s was not shown in full: ask the agent to show it (`aipb playbook show %s --full`) "
                "or agree with `digest <12 hex>` of what you read" % (name, name))
    if seen != now:
        return "playbook %s changed since you read it (shown %s, now %s): read it again" % (name, seen, now)
    return ""


POST_CHUNK = 2800


def _chunks(parts: list) -> list:
    """`parts` joined into pieces of at most POST_CHUNK characters: a part is kept whole when it fits, a longer one is cut at
    its line breaks (a single line is never cut)."""
    pieces, cur = [], ""
    for x in parts:
        for line_group in ([x] if len(x) <= POST_CHUNK else _by_lines(x)):
            if cur and len(cur) + len(line_group) + 2 > POST_CHUNK:
                pieces.append(cur)
                cur = ""
            cur = (cur + "\n\n" + line_group) if cur else line_group
    if cur:
        pieces.append(cur)
    return pieces


def _by_lines(text: str) -> list:
    """`text` in pieces of at most POST_CHUNK characters, cut at line breaks; a line longer than that is cut at its words (a
    word longer than that stays whole)."""
    out, cur = [], ""
    for line in text.split("\n"):
        for piece in ([line] if len(line) <= POST_CHUNK else _by_words(line)):
            if cur and len(cur) + len(piece) + 1 > POST_CHUNK:
                out.append(cur)
                cur = piece
            else:
                cur = (cur + "\n" + piece) if cur else piece
    return out + ([cur] if cur else [])


def _by_words(line: str) -> list:
    out, cur = [], ""
    for w in line.split(" "):
        if cur and len(cur) + len(w) + 1 > POST_CHUNK:
            out.append(cur)
            cur = w
        else:
            cur = (cur + " " + w) if cur else w
    return out + ([cur] if cur else [])


def _steps_posts(cfg: dict, name: str, steps: list, commands: Optional[list] = None) -> list:
    """The whole text of the steps (and the commands a card cannot carry) as posts for the plan's thread — plain posts in a
    code block whose fence is longer than any run of back-ticks inside — before the card that names the steps and says each
    in one short line. [(text, plain)]"""
    from . import plan_cards, plan_md
    mask = plan_md.masker(name)  # a secret put into a step's words never reaches the thread
    # an at-sign in a step's words gets a zero-width space after it, as in the markdown post: the fence does not stop a mention
    pieces = _chunks([mask(plan_cards.full(s)).replace("@", "@" + plan_md.ZWSP) for s in steps] + (["\n".join(commands)] if commands else []))
    return [(tr(cfg, "card.full", name, i, len(pieces), plan_cards.fenced(x)), True) for i, x in enumerate(pieces, 1)]


def _send(cfg: dict, name: str, posts: list, root: str) -> bool:
    """The step posts into the plan's thread — once per text: a repeated ask whose posts are the very same as the last ones
    sent into this thread (the hash of their text is in the journal) sends none again; the card itself is not one of them."""
    import hashlib
    h = hashlib.sha256("\x00".join("%s\x01%d" % (t, bool(pl)) for t, pl in posts).encode("utf-8")).hexdigest()[:16]
    last = ""
    for r in plan_store.journal(name):
        if r.get("ev") == "posted" and r.get("root") == root:
            last = r.get("h") or ""
    if not posts or last == h:
        return True
    done = True
    for text, plain in posts:
        out = bridge.post(cfg, text, thread=root, plain=plain, why="playbook %s: the step in hand, shown to the person before its card" % name)
        done = done and out is not None and out.returncode == 0
    if done:  # a refused or lost post is sent again by the next ask
        plan_store.append(name, {"ev": "posted", "root": root, "h": h})
    return done


NO_THREAD = "cannot ask: no chat thread for the playbook — the card is not sent, because the commands of the steps could not be shown"


def card_go(cfg: dict, name: str, plan: dict, s: dict, sha: str):
    """(posts, spec, problems) of the go card of a Confirm step — what is sent, built the one way for `ask` and `show --card`."""
    from . import plan_cards, plan_md
    spec = {"do": tr(cfg, "go.do", plan_cards.name(s), plan_cards.lead(s), name),
            "why": tr(cfg, "go.why", sha[:8]),
            "steps": [plan_cards.say_of(s)],
            "keeps": tr(cfg, "go.keeps"),
            "rollback": {"fix": lambda: tr(cfg, "go.rb_fix", s["if_not"]["n"]),
                         "rollback": lambda: tr(cfg, "go.rb_rollback"), "stop": lambda: tr(cfg, "go.rb_stop"),
                         "run": lambda: tr(cfg, "go.rb_run", plan_cards.name({"num": s["if_not"].get("run")}))}.get(
                             s["if_not"]["kind"], lambda: tr(cfg, "go.rb_default"))()}
    posts = _steps_posts(cfg, name, [s])  # the whole text of the step is in the thread, as written
    spec = plan_links.card_why(plan_cards.fit(plan_md.masked(spec, plan_md.masker(name)), cfg), plan_links.about(cfg, name))  # one step's own card: its words go on as further lines, uncut
    problems = plan_cards.lint(plan, spec, steps=[s])  # the words of the card; the title's tail is the protocol's (`_act_card`)
    return posts, _act_card(name, s, spec, "go"), problems


def card_step(cfg: dict, name: str, plan: dict, s: dict, sha: str):
    """(posts, spec, problems) of the card of a person's step (or condition)."""
    from . import plan_cards, plan_md
    cond = s.get("kind") in ("if", "while")
    yes_no = tr(cfg, "step.yes_no", s["if_not"]["kind"] + (" %d" % s["if_not"]["n"] if s["if_not"]["n"] else ""))
    spec = {"do": tr(cfg, "step.do_cond" if cond else "step.do", plan_cards.name(s), plan_cards.lead(s), name, sha[:8]),
            "why": tr(cfg, "step.why_cond" if cond else "step.why", plan_cards.name(s), plan_cards.lead(s), s["who"]),
            "steps": [plan_cards.say_of(s), tr(cfg, "step.loop_steps" if s.get("kind") == "while" else "step.cond_steps") if cond else yes_no],
            "keeps": tr(cfg, "step.keeps"),
            "rollback": tr(cfg, "step.rollback", name, s["num"])}
    posts = _steps_posts(cfg, name, [s])
    spec = plan_links.card_why(plan_cards.fit(plan_md.masked(spec, plan_md.masker(name)), cfg), plan_links.about(cfg, name))
    problems = plan_cards.lint(plan, spec, steps=[s])
    return posts, _act_card(name, s, spec, "decide" if cond else "done"), problems


def _act_card(name: str, s: dict, spec: dict, ev: str) -> dict:
    """A card that asks a person for an act of a run the plugin owns: its title ends with the run and the step and its command block
    is the act's line, so that the plugin can tell which act the press record is of. Any other card is as it was."""
    if plan_runs.authority(name) != "plugin" or not plan_runs.run_id(name):
        return spec
    run, step = plan_runs.run_id(name), str(s["num"])
    suffix = plan_runs.act_suffix(run, step)
    return dict(spec, do=plan_cards.titled(spec["do"], suffix), commands=[plan_runs.mark_line(run, step, ev)])


def card_agree(cfg: dict, name: str, plan: dict, text: str, sha: str, st: dict, cand: list):
    """(posts, spec, problems) of the agreement card: the changes and the whole steps in the thread, a name and one short
    line per step on the card."""
    from . import plan_cards, plan_md, plan_values
    values = plan_values.since_agreed(name, st)
    changed = plan_cards.summary(name, text, st, cfg)
    shown = plan_cards.diff(name, text, st, cfg)
    mask = plan_md.masker(name)
    unwoken = known_actors(cfg).unwoken(session_actors(cfg, plan))
    # the fix `aimost wake add <role> --relaunch on` is offered only where it can help: the role is in the registry and there
    # is a session to resume; "not in the registry" is not mended by relaunch and no session to resume is not mended by it either
    wake = ["aimost wake add %s --relaunch on" % a for a, why in unwoken if not any(k in ("registry", "resume") for k, _ in why)]
    notes = [bridge.note("known")] if bridge.note("known") else []
    headsup = [tr(cfg, "ask.unwoken", a, ", ".join(tr(cfg, "wake." + k, v) if v else tr(cfg, "wake." + k) for k, v in why)) for a, why in unwoken] + notes
    goal, goal_post = plan["goal"], []
    if plan_cards.commandish(goal):  # a goal that holds a command goes as written into the thread
        goal = tr(cfg, "ask.goal_aside")
        goal_post = [(tr(cfg, "card.commands", name, plan_cards.fenced(mask(plan["goal"]))), True)]
    spec = {"do": mask(tr(cfg, "ask.do", name, sha[:8], plan["title"])),
            "why": plan_md.card_why(cfg, mask(goal + "".join(tr(cfg, "ask.headsup") + w for w in headsup) +
                                              (tr(cfg, "ask.approvers", ", ".join(cand)) if cand else "")),
                                    plan_md.name_links(cfg, name)),
            "steps": [plan_cards.say(x, plan_cards.STEP_LINE) for x in (
                ([changed] if changed else []) + ([tr(cfg, "values.changed", plan_values.say(cfg, values))] if values else [])
                + [tr(cfg, "ask.card_steps")])] + ([tr(cfg, "ask.mode_flexible")] if plan.get("mode") == "flexible" else [])
            + (__import__("aipb.plan_draft", fromlist=["card_lines"]).card_lines(plan, lambda key, *a: tr(cfg, key, *a) if a else tr(cfg, key))
               if plan.get("mode") == "draft" else []),
            "keeps": (tr(cfg, "ask.keeps_part", tr(cfg, "part." + st["pending"][0]))
                      if len(st.get("pending") or []) == 1 else tr(cfg, "ask.keeps")),
            "rollback": tr(cfg, "ask.rollback", name)}
    posts = goal_post + ([(tr(cfg, "ask.changed_post", name, "\n".join(shown)), False)] if shown else [])
    posts += _steps_posts(cfg, name, [], wake)  # the commands a card cannot carry
    refused = []
    try:
        posts += [(t, False) for t in plan_md.text(cfg, name, plan)]  # the playbook as the person reads it, the last posts before the card
    except plan_md.PostError as e:
        refused = [str(e)]
    spec = plan_cards.fit(spec, cfg)
    return posts, spec, plan_cards.lint(plan, spec, steps=plan["steps"], author=("do", "why")) + refused


def show_card(cfg: dict, name: str, n: str = "") -> int:
    """`aipb playbook show <name> --card [<step>]` — exactly what `ask` would send, built by the same functions: the posts of
    the thread, then the card (JSON, as `aimost confirm --spec` reads it), then what the check of the card says. Nothing is
    sent. Without a step — the agreement card; with a person's step — its card; with a Confirm step — its go card."""
    import json
    from . import plan_cards, plan_handover
    try:
        text, plan, sha, st = load(name)
    except ValueError as e:
        return _fail(str(e))
    if not plan_handover.thread_of(name) and not chat_bridge(cfg):  # `ask` would make the thread; with no bridge it sends nothing
        return _fail("no thread: ask would send nothing — the card is not built, because the commands of the steps could not be shown")
    if n:
        s = _step(plan, n)
        if not s:
            return _fail("no step %s in playbook %s" % (n, name))
        if s["who"] in people(cfg):
            posts, spec, bad = card_step(cfg, name, plan, s, sha)
            life = plan_cards.life(cfg, plan, "step", s)
        elif s.get("confirm") == "yes":
            posts, spec, bad = card_go(cfg, name, plan, s, sha)
            life = plan_cards.life(cfg, plan, "go", fallback=ask_timeout(cfg))
        else:
            return _fail("step %s is %s's and needs no go — it has no card" % (s["num"], s["who"]))
    else:
        posts, spec, bad = card_agree(cfg, name, plan, text, sha, st, approvers(cfg, agree_view(name, plan, st)))
        life = plan_cards.life(cfg, plan, "agree")
    spec = plan_cards.with_ttl(spec, life)  # as `ask` sends it: the card's life is part of it
    for x, _ in posts:
        print("--- post in the thread ---\n" + x)
    print("--- card ---\n" + json.dumps(spec, ensure_ascii=False, indent=1, sort_keys=False))
    print("--- check of the card: %s ---" % ("ok" if not bad else "%d problem(s)" % len(bad)))
    for x in bad:
        print("- " + x)
    return 1 if bad else 0


def ask(cfg: dict, name: str) -> int:
    """Ask the approvers to agree: one card in the plan's thread addressed to all of them; the press of any one approver
    agrees, anyone else's agrees nothing (a note says so in the thread). Without a thread the card goes to the owner as
    before. A plan changed after its agreement is asked with what changed."""
    import json
    from . import plan_cards, plan_handover, plan_share
    if plan_share.is_shared(name):
        return plan_share.ask(cfg, name)
    if not chat_bridge(cfg):
        return _fail("no bridge: the person agrees in the terminal (the chat is unavailable) — /playbook agree %s" % name)
    out = problems(cfg, name)
    if out:
        return _fail("cannot be agreed yet:\n- " + "\n- ".join(out))
    try:
        text, plan, sha, st = load(name)
    except ValueError as e:
        return _fail(str(e))
    if st["current"]:
        print("aipb playbook: %s is already agreed (@%s)" % (name, sha[:8]))
        return 0
    held = started_by_values(name, plan, st)
    if held:
        return _fail("cannot be agreed yet: " + held)
    view = agree_view(name, plan, st)
    cand = approvers(cfg, view)
    root = plan_handover.ensure_thread(cfg, name)
    if not root:
        return _fail(NO_THREAD)
    posts, spec, bad = card_agree(cfg, name, plan, text, sha, st, cand)
    if bad:
        return _fail("the card is not in form, nothing is sent:\n- " + "\n- ".join(bad))
    if not _send(cfg, name, posts, root):  # a person never agrees to what was not shown
        return _fail("the playbook did not reach the thread: no card is sent, because the person must read what is agreed")
    t = plan_cards.life(cfg, plan, "agree")
    card_key = plan_cards.open_card(name, "agree", sha, state.now() + t, cand)  # ai-most closes the card at t
    try:
        p, by = bridge.confirm_person(cfg, json.dumps(plan_cards.with_ttl(spec, t), ensure_ascii=False), ",".join(cand) if root else "", root, timeout=t,
                                      wait=t + 60)
    finally:
        plan_cards.close_card(name, card_key)
    if p is None:
        return _fail("the bridge did not answer")
    if p.returncode == 1:
        who, err = agreer(cfg, view, by or "", "chat")
        if err:  # a no of someone who may not agree declines nothing
            if root:
                who_pressed = tr(cfg, "ask.pressed_by_other", by, ", ".join(cand)) if by and by != UNKNOWN else \
                    tr(cfg, "ask.pressed_unknown", ", ".join(cand))
                bridge.post(cfg, plan_links.say(cfg, name, tr(cfg, "ask.pressed_no", name, who_pressed, name)), thread=root,
                            why="playbook %s: the agreement card was declined by someone who may not decline it" % name)
            return _fail("not agreed (%s)" % err)
        return _fail("not agreed (declined%s)" % ((" by " + by) if by else ""))
    if p.returncode != 0:
        return _fail("not agreed (%s)" % ((p.stdout or p.stderr).strip() or "no answer"))
    who, err = agreer(cfg, view, by or "", "chat")
    if err:
        if root:  # the thread is told, so nobody waits for an agreement that did not happen
            bridge.post(cfg, plan_links.say(cfg, name, tr(cfg, "ask.pressed_err", name, by or tr(cfg, "ask.someone"), err)), thread=root,
                        why="playbook %s: the agreement card was pressed by someone who may not agree" % name)
        return _fail(err)
    if plan_store.digest(name, plan_store.read(name)[0] or "") != sha:  # the agreement's own digest (a case: its files)
        return _fail("the playbook changed while the person was asked — not agreed; ask again")
    ok, msg = approve(cfg, name, "chat", os.environ.get("CLAUDE_CODE_SESSION_ID", ""), who)
    print("aipb playbook: " + msg)
    return 0 if ok else 1


def presser(cfg: dict, who: str, by: Optional[str]) -> Tuple[str, str]:
    """(the login to record, "") for a press of `who`'s button, or ("", why not). A known presser must be `who` (logins
    compare without case); an unknown one (an ai-most that does not say) is accepted only where `who` is the one person
    of the install."""
    if by:
        if by.lower() != who.lower():
            return "", "the button is %s's, but %s pressed it — nothing is marked; %s answers it" % (who, by, who)
        return by, ""
    if people(cfg) == {who}:
        return who, ""
    return "", "this ai-most does not say who pressed; update ai-most (several people are listed, so the press of %s " \
               "cannot be told from another's) — nothing is marked" % who


WRONG_PRESSES = 3  # cards reordered after another person's press before the step is left to /playbook agree


def ask_step(cfg: dict, name: str, n: str) -> int:
    """The ok of a person's step (the yes/no of a person's condition) asked in the chat, with the answer written into
    THIS journal by the waiting call — the writer is the one who waits. A plan running on a machine where the person
    has no session (the plan's journal is local to it) is therefore marked on the machine its journal lives on: the
    bridge never writes to a plan store and the answer needs no addressing. The exit code of `aimost confirm` is the
    press itself: 0 — yes, 1 — no, 2 — no answer in time (nothing is then marked)."""
    import json
    if not chat_bridge(cfg):
        return _fail("no bridge: the person answers in the terminal (the chat is unavailable) — /playbook agree %s %s" % (name, n))
    try:
        text, plan, sha, st = load(name)
    except ValueError as e:
        return _fail(str(e))
    if not st["current"]:
        return _fail(_agreement_line(st))
    s = _step(plan, n)
    if not s:
        return _fail("no step %s in playbook %s" % (n, name))
    if s["who"] not in people(cfg):
        return _fail("step %s is %s's, not a person's — its actor marks it" % (s["num"], s["who"]))
    cond = s.get("kind") in ("if", "while")
    from . import plan_cards, plan_handover
    root = plan_handover.ensure_thread(cfg, name)
    if not root:
        return _fail(NO_THREAD)
    posts, spec, bad = card_step(cfg, name, plan, s, sha)
    if bad:
        return _fail("the card is not in form, nothing is sent:\n- " + "\n- ".join(bad))
    if not _send(cfg, name, posts, root):
        return _fail("the step did not reach the thread: no card is sent, because the person must read what is agreed")
    t, key = plan_cards.life(cfg, plan, "step", s), "step:%s" % s["num"]
    # the timer pass ordered this ask and made its record (AIPB_CARD); a hand-run ask makes its own
    key = os.environ.pop("AIPB_CARD", "") or plan_cards.open_card(name, key, sha, state.now() + t, [s["who"]])
    deadline, wrong = state.now() + t, 0
    try:
        while True:
            left = t if not wrong else max(1.0, deadline - state.now())
            p, by = bridge.confirm_person(cfg, json.dumps(plan_cards.with_ttl(spec, left), ensure_ascii=False), s["who"], root, timeout=left, wait=left + 60)
            record = bridge.confirm_record(p)
            # ai-most counts the press of any of its confirmers and then closes the card: another person's press
            # (the owner's) would burn it, so a fresh card for the right person goes up
            if (p is not None and p.returncode in (0, 1) and by and by.lower() != s["who"].lower()
                    and wrong < WRONG_PRESSES and deadline - state.now() > 5):
                wrong += 1
                bridge.post(cfg, plan_links.say(cfg, name, tr(cfg, "ask.wrong_press_post", name, s["num"], plan_cards.spoken(s), by, s["who"], s["who"])), thread=root,
                            why="playbook %s: %s pressed the card of step %s, which is the person %s's to press; a new card follows" % (name, by, s["num"], s["who"]))
                continue
            break
    finally:
        plan_cards.close_card(name, key)
    if p is None:
        return _fail("the bridge did not answer")
    press = {0: "yes", 1: "no", 2: ""}.get(p.returncode)
    if press is None:
        return _fail((p.stdout or p.stderr).strip() or "the bridge refused (code %d)" % p.returncode)
    if press == "" and (p.stderr or "").strip():  # code 2 with a complaint is a refused call, not a silent person
        return _fail("cannot ask: %s" % (p.stderr or "").strip().splitlines()[0])
    if press == "":
        return _fail("no answer in time — nothing is marked; ask again when %s is ready" % s["who"])
    if press == "no" and not cond and not by and people(cfg) != {s["who"]}:  # nobody can tell whose "Cannot" it is
        return _fail("step %s declined on %s's card, but nobody can tell who pressed — nothing is marked; it stays ⏳ until %s "
                     "answers" % (s["num"], s["who"], s["who"]))
    by, err = presser(cfg, s["who"], by)
    if err:
        return _fail(err)
    try:
        now_text, _, now_sha, now_st = load(name)
    except ValueError:
        now_sha, now_st = "", {"current": False}
    if now_st["current"] and now_sha != sha:  # re-agreed on other content while this card waited: it was not asked for that
        return _fail("the playbook changed while the person was asked — nothing is marked; the new content asks again")
    if press == "no" and not cond:
        ok, msg = person_cannot(cfg, name, str(s["num"]), "chat", by, record)
        return _fail("step %s declined by %s (Cannot) — %s%s" % (s["num"], by, "" if ok else "nothing is marked: ", msg))
    if cond:
        ok, msg = decide(cfg, name, str(s["num"]), "yes" if press == "yes" else "no", "", "chat", by, record)
    else:
        ok, msg = person_ok(cfg, name, str(s["num"]), "chat", by, record)
    print("aipb playbook: " + msg, file=sys.stdout if ok else sys.stderr)
    return 0 if ok else 1
