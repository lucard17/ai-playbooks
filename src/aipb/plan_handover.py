"""Hand the work of an agreed plan over (playbook spec: "The tool hands the work over").

After every mark: each step that may start now is announced to its actor once; a person's step, a stop and the end of
the plan go to the person once. Once = a `notified` record per (what, step, sha) in the journal.
"""

from __future__ import annotations

import hashlib
import json
import os
import re
import sys
from typing import Optional

from . import bridge, plan, plan_cards, plan_format, plan_links, plan_store, state
from .lang import say as tr


def _log(msg: str) -> None:
    state.log("playbook", msg)


def _told_once(msg: str, key: str) -> None:
    """Log a notice that could not be delivered once, not at every retry (the timer comes every few minutes)."""
    path = os.path.join(state.state_dir("playbook"), "undelivered.json")
    try:
        with open(path, encoding="utf-8") as f:
            seen = json.load(f)
    except (OSError, ValueError):
        seen = []
    if key in seen:
        return
    _log(msg)
    try:
        with open(path, "w", encoding="utf-8") as f:
            json.dump(seen[-500:] + [key], f)
    except OSError:
        pass


def _notified(recs: list, sha: str) -> set:
    return {(r.get("what"), r.get("step")) for r in recs if r.get("ev") == "notified" and r.get("sha") == sha}


def announce(cfg: dict, once, what: str, step, who: str, text: str) -> None:
    """A ready step goes to its actor; with several performers — to each of the live ones once (a dead session is not
    woken for a notice); none live (or ai-most cannot say) — to the first listed, as for a one-name step."""
    names = plan_format.performers(who)
    if len(names) == 1:
        once(what, step, lambda: to_actor(cfg, who, text))
        return
    for x in [n for n in names if bridge.alive(cfg, n)] or names[:1]:
        once("%s:%s" % (what, x), step, lambda x=x: to_actor(cfg, x, text))


def taken(cfg: dict, name: str, plan_: dict, s: dict, previous: str, now: str, why: str) -> None:
    """After a take: the previous holder (only if its session is alive — never start a dead one) and the curator."""
    msg = plan_links.add(tr(cfg, "n.taken", name, plan_cards.name(s), plan_cards.spoken(s), now, why), plan_links.about(cfg, name))
    if previous and bridge.alive(cfg, previous):
        to_actor(cfg, previous, msg)
    cur = plan_.get("curator")
    if cur:
        to_actor(cfg, cur, "[curator] " + msg)


def to_actor(cfg: dict, actor: str, text: str) -> str:
    """How the text reached the actor: "aimost", or "" (nowhere). The delivery is `aimost inbox put`; waking the actor
    is ai-most's own dispatch (a live idle session is nudged, a closed one resumed if its registry says so, otherwise the
    owner is told "nobody to wake") — nothing is typed into a pane here. No `aimost`: the step waits."""
    if not plan.chat_bridge(cfg):
        _told_once("handover %s: no aimost (not installed or playbook.bridge is off) — nothing delivered, the step waits"
                   % actor, "nobridge|%s" % actor)
        return ""
    if bridge.put(cfg, actor, text):
        return "aimost"
    _log("handover %s: `aimost inbox put` did not succeed" % actor)
    return ""


def thread_of(name: str) -> str:
    root = ""
    for r in plan_store.journal(name):
        if r.get("ev") == "thread" and r.get("root"):
            root = r["root"]
    return root


def step_line(s: dict, cfg: Optional[dict] = None) -> str:
    """One step of the thread head: the id once, in code, then who, then what — the id a plan writes again at the start of the
    step's text ("analyze: read the …") is not repeated."""
    what = plan_cards.spoken(s)
    return "- `%s` · %s — %s" % (str(s["num"]).replace("`", "'"), plan_cards.say(plan_cards.who_shown(cfg, str(s["who"])) if cfg is not None else str(s["who"]), 60), plan_cards.say(what, 240))


def ensure_thread(cfg: dict, name: str) -> str:
    """The plan's chat thread: created once (the bridge), the curator and every actor follow it. "" — no bridge."""
    root = thread_of(name)
    if root or not plan.chat_bridge(cfg):
        return root
    text, p, sha, st = plan.load(name)
    # the form ai-most accepts: the first line short, the goal a field, every step its own list item, nothing over a paragraph
    head = tr(cfg, "thread.head", name, plan_cards.say(p["title"], 90), plan.origin(st, cfg), plan_cards.say(p["goal"], 300), "\n".join(
        step_line(s, cfg) for s in p["steps"]))
    ch = bridge.channel_name(p.get("channel"))
    allowed = plan_format.allowed_channels(plan.channels(cfg))
    if ch and allowed and ch not in allowed:  # `check` refuses it, but a thread may be opened without `check`: the default stands
        print("aipb playbook: %s: Channel: %s is not in playbook.channels — the thread opens in the default channel" % (name, ch),
              file=sys.stderr)
        ch = ""
    return _open_thread(cfg, name, head, p, sha, ch)


def _open_thread(cfg: dict, name: str, head: str, p: dict, sha: str, ch: str = "") -> str:
    """Post `head` as a new thread, note it as the plan's thread and let its actors follow it. "" — nothing was posted."""
    out = bridge.post(cfg, head, new_thread=True, channel=ch, why="playbook %s: its work thread" % name)
    if bridge.fell_back():  # the named channel refused it: ai-most opened it elsewhere — do not bind a thread there
        from . import config
        why = bridge.fell_back_said()
        if out is None:
            why += "; the retry without a channel got no answer or could not be started"
        elif out.returncode != 0:
            why += "; the retry without a channel failed: %s" % ((out.stdout or out.stderr).strip()[:200] or "no answer")
        _log("thread %s: not bound: %s" % (name, why))
        print("aipb playbook: %s: the playbook has no chat thread — %s; set Channel: or playbook.channel in %s to a channel where "
              "the plugin's bot is a member" % (name, why, os.path.join(config.config_home(), "config.json")), file=sys.stderr)
        return ""
    if out is None:
        return ""
    if out.returncode == 0 and (not ch and not bridge.plan_channel(cfg)):  # ai-most opened it in a direct message: the plugin's bot is no member
        from . import config
        print("aipb playbook: %s: no channel for the thread — set playbook.channel in %s to the channel where the plugin's bot is a "
              "member" % (name, os.path.join(config.config_home(), "config.json")), file=sys.stderr)
    ids = re.findall(r"\b[a-z0-9]{26}\b", out.stdout or "")
    if out.returncode != 0 or not ids:
        why = (out.stdout or out.stderr).strip()[:300]
        _log("thread %s: not created: %s" % (name, why))
        # said aloud: a plan with no thread has no card for its person, and the log is read by nobody
        print("aipb playbook: %s: the chat thread was NOT created — %s" % (name, why or "no answer"), file=sys.stderr)
        return ""
    root = ids[-1]
    plan_store.append(name, {"ev": "thread", "root": root, "sha": sha})
    follow_thread(cfg, p, root)
    return root


def follow_thread(cfg: dict, p: dict, root: str) -> None:
    """The curator and every actor of the plan follow its thread (the person's replies reach them)."""
    for who in sorted({x for s in p["steps"] for x in plan_format.performers(s["who"])} - plan.people(cfg) | ({p["curator"]} if p.get("curator")
                                                                           else set())):
        bridge.follow(cfg, who, root)


def _notice_why(label: str) -> str:
    """The reason of a notice to the person, from its label (`<playbook>`, or `<playbook>|autorun|draft|changed|overdue…`)."""
    name, _, kind = label.partition("|")
    what = {"autorun": "the notice of an autorun", "draft": "the notice of a draft", "changed": "the notice of a changed playbook",
            "overdue": "the notice of an overdue step"}.get(kind.split("|")[0], "a notice")
    return "playbook %s: %s, for the person in its thread" % (name or "(unnamed)", what)


def to_person(cfg: dict, text: str, agreed: dict, root: str = "", label: str = "") -> str:
    """The person: the playbook's thread, else the inbox of the session where it was agreed — never a direct message.
    `label` names the notice in the log (a retry that finds nowhere to say is logged once per label, without the text)."""
    if plan.chat_bridge(cfg):
        p = bridge.post(cfg, text, thread=root, why=_notice_why(label)) if root else None
        if p is not None and p.returncode == 0:
            return "aimost"
        sid = (agreed or {}).get("sid") or ""
        name = bridge.own_name(sid, cfg) if sid else ""
        if name and bridge.put(cfg, name, text):
            return "aimost"
    label = label or "notice " + hashlib.sha1(text.encode("utf-8", "replace")).hexdigest()[:10]
    _told_once("handover person: nowhere to say (%s): no thread, no session — will retry" % label, "nowhere|" + label)
    return ""


def notify(cfg: dict, name: str) -> list:
    """Announce what is due now; returns [(what, step, how)]."""
    if plan.is_template(name):  # a template has no run here: its work is handed out by the plugin
        return []
    text, p, sha, st = plan.load(name)
    if not st["current"]:
        return []
    recs = plan_store.journal(name)
    done_before = _notified(recs, sha)
    people = plan.people(cfg)
    root = thread_of(name)
    curator = p.get("curator") or ""
    out = []
    link = plan_links.about(cfg, name)  # the playbook's page, or its run's: the last line of what is said about it
    L = lambda msg: plan_links.add(msg, link)
    person = lambda msg: (lambda: to_person(cfg, L(msg + plan.origin(st, cfg)), st["agreed"], root, label=name))

    def once(what, step, how_fn):
        if (what, step) in done_before:
            return
        how = how_fn()
        if not how:  # nowhere to say it (a refused wake, no bridge): not recorded, so the next round tries again
            _told_once("%s step %s %s: not delivered — will retry" % (name, step, what), "%s|%s|%s|%s" % (name, what, step, sha))
            return
        plan_store.append(name, {"ev": "notified", "what": what, "step": step, "sha": sha, "how": how})
        out.append((what, step, how))

    loops = st.get("loops") or {}

    def iter_of(s):
        if s.get("kind") == "while":
            return int((loops.get(str(s["num"])) or {}).get("iter") or 0)
        if isinstance(s.get("loop"), str):
            return int((loops.get(s["loop"]) or {}).get("iter") or 0)
        return 0

    def key_of(what, s):
        it = iter_of(s)
        if s.get("kind") == "while" and it > 0:
            return "%s:%d" % (what, it)
        if isinstance(s.get("loop"), str) and it > 1:
            return "%s:%d" % (what, it)
        return what

    for s in plan.ready(p, st):
        n = s["num"]
        if s.get("kind") in ("if", "while"):
            is_loop = s["kind"] == "while"
            if s["who"] in people:
                msg = tr(cfg, "n.loop_person" if is_loop else "n.cond_person", name, n, s["done"], name, n, name, n, name, n)
                once(key_of("person", s), n, person(msg))
            else:
                msg = tr(cfg, "n.loop_actor" if is_loop else "n.cond_actor", name, n, s["done"], name, n)
                announce(cfg, once, key_of("actor", s), n, s["who"], L(msg))
            continue
        it = iter_of(s)
        suffix = tr(cfg, "n.iteration", it) if isinstance(s.get("loop"), str) and it > 1 else ""
        if s["who"] in people:
            msg = tr(cfg, "n.step_person", name, plan_cards.name(s), plan_cards.spoken(s), s["done"], name, n) + suffix
            once(key_of("person", s), n, person(msg))
        else:
            if s.get("variants"):
                msg = tr(cfg, "n.step_variant", name, plan_cards.name(s), plan_cards.spoken(s), name, n, ", ".join(s["variants"]))
            else:
                msg = tr(cfg, "n.step_actor", name, plan_cards.name(s), plan_cards.spoken(s), name, n, s["done"])
            if s.get("confirm") == "yes":
                msg += tr(cfg, "n.confirm_suffix")
            announce(cfg, once, key_of("actor", s), n, s["who"], L(msg + suffix))
            go = [r for r in recs if r.get("ev") == "go" and r.get("step") == n and r.get("sha") == sha]
            if s.get("confirm") == "yes" and go and plan.go_given(name, n, sha, p):
                key = "%s:%s" % (n, go[-1].get("ts") or go[-1].get("t"))
                gmsg = tr(cfg, "n.go", name, plan_cards.name(s), plan_cards.spoken(s), name, n)
                announce(cfg, once, "go", key, s["who"], L(gmsg))
    for s in p["steps"]:
        n = s["num"]
        if s.get("kind") == "recovery" and st["marks"][n] == "done":  # rolled back by a recovery step
            msg = tr(cfg, "n.recovered", name, n, st["why"][n], name, name)
            if curator:
                once("recovered", n, lambda: to_actor(cfg, curator, L("[curator] " + msg)))
            else:
                once("recovered", n, person(msg))
        if st["marks"][n] == "stop" and s["if_not"].get("kind") == "run" and \
                st["why"][n].startswith("failed → recovery"):
            rec = s["if_not"]["run"]
            msg = tr(cfg, "n.stop_recovery", name, plan_cards.name(s), plan_cards.spoken(s), plan_cards.who_shown(cfg, s["who"]), st["why"][n], rec)
            if curator:
                once("stop", n, lambda: to_actor(cfg, curator, L("[curator] " + msg)))
            else:
                once("stop", n, person(msg))
            continue
        if st["marks"][n] == "stop":
            msg = tr(cfg, "n.stop", name, plan_cards.name(s), plan_cards.spoken(s), plan_cards.who_shown(cfg, s["who"]), st["why"][n], name, name)
            if curator:  # the curator looks into it and brings the person the options
                once("stop", n, lambda: to_actor(cfg, curator, L("[curator] " + msg + " Find the cause in the journal "
                                                 "(aipb playbook show %s) and bring the person the options with buttons."
                                                 % name)))
            else:
                once("stop", n, person(msg))
    if curator:  # every mark of the agreed content
        for r in recs:
            if r.get("sha") == sha and r.get("ev") in ("start", "done", "fail", "rolled-back", "go", "decide"):
                key = "%s:%s:%s" % (r["ev"], r.get("step"), r.get("ts") or r.get("t"))
                ms = next((x for x in p["steps"] if str(x["num"]) == str(r.get("step"))), None)
                called = "step %s «%s»" % (plan_cards.name(ms), plan_cards.spoken(ms)) if ms else "step %s" % r.get("step")
                once("mark", key, lambda r=r, called=called: to_actor(cfg, curator, L("[curator] playbook %s: %s %s by %s%s" % (
                    name, called, r["ev"], plan_cards.who_shown(cfg, str(r.get("by")), note=False) if r.get("by") else r.get("by"), (": " + (r.get("proof") or r.get("why") or ""))
                    if (r.get("proof") or r.get("why")) else ""))))
    if st["status"] == "done":
        once("done", 0, person(tr(cfg, "n.done", name, p["goal"])))
    return out


def _one_line(text: str) -> str:
    return " ".join(str(text).split())


def autorun_started(cfg: dict, name: str, caller: str, values: dict, std: dict) -> str:
    """A run was agreed by the standing agreement: its first steps go to their actors, the person gets one line after the
    fact (the playbook's thread, else the inbox of the session where the standing agreement was given)."""
    root = ensure_thread(cfg, name)
    plan._after_mark(cfg, name)
    st = plan.load(name)[3]
    text = plan_links.add(_one_line(tr(cfg, "n.autorun", name, caller, ", ".join("%s=%s" % kv for kv in values.items()),
                                       std.get("by"), (std.get("digest") or "")[:8], name)), plan_links.about(cfg, name))
    how = to_person(cfg, text, {"sid": std.get("sid")}, root, label="%s|autorun" % name)
    plan_store.append(name, {"ev": "notified", "what": "autorun", "step": 0, "sha": (st["agreed"] or {}).get("sha"), "how": how})
    return how


def autorun_draft_notice(cfg: dict, name: str, concept: str, caller: str, reason: str, std: dict, period: int) -> str:
    """One line per period for the drafts of a concept (not one per draft), with no value in it (a draft's values may be out of
    bounds, and `reason` names them): into the draft's thread, and a draft that has none gets a new one, as a run that started
    does. "" — nothing was sent (no bridge): the caller does not count the period's notice as given."""
    line = tr(cfg, "n.draft", concept, name, caller, period) if period > 0 else tr(cfg, "n.draft_each", concept, name, caller)
    text = plan_links.add(_one_line(line), plan_links.about(cfg, name))
    root = thread_of(name)
    if not root and plan.chat_bridge(cfg):
        _text, p, sha, _st = plan.load(name)
        root = _open_thread(cfg, name, text, p, sha, bridge.channel_name(p.get("channel")))
        return "aimost" if root else ""
    return to_person(cfg, text, {"sid": (std or {}).get("sid")}, root, label="%s|draft" % concept)


_UNWRITTEN: dict = {}  # name -> digest announced while announced.json could not be written (kept for this process)


def _announced(name: str) -> str:
    """The digest of the plan whose change was last announced ("" — none since the plan was last the agreed one)."""
    try:
        with open(plan_store.path(name, "announced.json"), encoding="utf-8") as f:
            return str((json.load(f) or {}).get("sha") or "")
    except (OSError, ValueError, AttributeError):
        return _UNWRITTEN.get(name, "")


def _announce(name: str, sha: str) -> None:
    p = plan_store.path(name, "announced.json")
    _UNWRITTEN.pop(name, None)
    try:
        if sha:
            with open(p + ".tmp", "w", encoding="utf-8") as f:
                json.dump({"sha": sha}, f)
            os.replace(p + ".tmp", p)
        elif os.path.exists(p):
            os.unlink(p)
    except OSError as e:  # the digest is remembered in memory and the failure logged once, not at every pass
        if sha:
            _UNWRITTEN[name] = sha
        _told_once("%s announced digest: %r" % (name, e), "%s|announced-unwritable" % name)


def changed_note(cfg: dict, name: str, text: str, st: dict, sha: str, root: str) -> list:
    """A plan changed after its agreement: one note per change into the thread, with what changed — none while a card of
    that digest is open (its own card says it), none for a digest already announced at the last pass. The announced digest
    is forgotten when the plan is the agreed one again, so a later change is said again. The card with buttons is posted
    by `aipb playbook ask`, which waits for the press; the timer's pass must not."""
    if not st["agreed"] or st["current"]:
        if _announced(name):
            _announce(name, "")
        return []
    if plan_cards.is_open(name, "agree", sha) or _announced(name) == sha:
        return []
    what = plan_cards.changes(name, text, st, cfg) or tr(cfg, "n.files_differ")
    msg = plan_links.add(_one_line(tr(cfg, "n.changed", name, what, st["agreed"].get("t"), name, name)), plan_links.about(cfg, name))
    how = to_person(cfg, msg, st["agreed"], root, label="%s|changed" % name)
    if not how:
        _told_once("%s playbook changed: not delivered — will retry" % name, "%s|changed|%s" % (name, sha))
        return []
    plan_store.append(name, {"ev": "notified", "what": "changed", "step": 0, "sha": sha, "how": how})
    _announce(name, sha)
    return [("changed", 0, how)]


CARD_ORDERS = 3  # cards ordered for one step and one agreed content before only the plain notice is left


def order_cards(cfg: dict, name: str, p: dict, st: dict, sha: str) -> list:
    """The card (Done / Cannot) of a person's step that became ready, ordered per plan, step and agreed content — again when its process is gone or it ended unpressed, at most CARD_ORDERS times: a
    detached `ask` posts it and waits for the press (the timer pass never waits). The plain notice `notify` posts stays as
    the way when the card cannot be ordered. Returns [("card", step, "ask")]."""
    if not plan.chat_bridge(cfg) or not st["current"]:
        return []
    people = plan.people(cfg)
    recs = plan_store.journal(name)
    out = []
    for s in plan.ready(p, st):
        n = s["num"]
        if s["who"] not in people:
            continue
        orders = sum(1 for r in recs if r.get("ev") == "notified" and r.get("what") == "card" and r.get("step") == n
                     and r.get("sha") == sha)
        if orders >= CARD_ORDERS:  # the card was ordered the allowed number of times and the step still waits
            _told_once("%s step %s: its card was ordered %d times without an answer — the plain notice is what is left"
                       % (name, n, orders), "%s|card-limit|%s|%s" % (name, n, sha))
            continue
        try:  # no open card of this step (none, or its process is gone, or it ended unpressed): one is ordered
            key = plan_cards.order_step_card(cfg, name, str(n), sha, s["who"], plan_cards.life(cfg, p, "step", s))
        except OSError as e:  # the plain notice stands; the next pass tries again
            _told_once("%s step %s card: cannot start the ask (%r) — will retry" % (name, n, e), "%s|card|%s|%s" % (name, n, sha))
            continue
        if key:
            plan_store.append(name, {"ev": "notified", "what": "card", "step": n, "sha": sha, "how": "ask"})
            out.append(("card", n, "ask"))
    return out


def order_ready_cards(cfg: dict, name: str) -> list:
    """The cards of the person's steps that are ready right after a mark, so the person is not left to the next timer pass."""
    if plan.is_template(name):
        return []
    text, p, sha, st = plan.load(name)
    return order_cards(cfg, name, p, st, sha)



def watch(cfg: dict) -> list:
    """One pass over all plans: a handover that could not be delivered earlier is tried again; a step running longer than its Within (or plan.step_within) is told once to the
    curator, else to the person. Returns [(plan, what, step, how)]."""
    out = []
    default = plan_format.seconds((cfg.get("playbook") or {}).get("step_within") or "4h") or 4 * 3600
    from . import plan_runs
    for name in plan_store.names():
        if plan.is_template(name):
            continue
        plan_runs.mirror(cfg, name, force=True)  # what the plugin has not taken of a shared playbook's journal is sent again
        if plan_runs.authority(name) == "plugin":  # the reports a step could not make while the plugin was out of reach
            plan_runs.flush(cfg, name, plan_runs.curator_of(name))
        try:
            text, p, sha, st = plan.load(name)
        except ValueError:
            continue
        root = thread_of(name)
        owned = plan_runs.authority(name) == "plugin"  # the plugin owns every clock of its run: reminders, the handover, `within`
        try:  # the open cards: a reminder is due (not for the plugin's run), a changed plan is said once
            if not owned:
                out.extend((name,) + x for x in plan_cards.remind(cfg, name, p, st, sha, root))
            out.extend((name,) + x for x in changed_note(cfg, name, text, st, sha, root))
        except Exception as e:
            _log("%s watch: cards failed: %r" % (name, e))
        if not st["current"]:
            continue
        try:  # what an earlier round could not deliver is tried again (notify is idempotent: done_before)
            if not owned:
                out.extend((name,) + tuple(x) for x in notify(cfg, name))
        except Exception as e:
            _log("%s watch: handover failed: %r" % (name, e))
        try:  # a person's ready step gets its card
            out.extend((name,) + x for x in order_cards(cfg, name, p, st, sha))
        except Exception as e:
            _log("%s watch: step card failed: %r" % (name, e))
        if owned:
            continue
        recs = plan_store.journal(name)
        seen = _notified(recs, sha)
        for s in p["steps"]:
            n = s["num"]
            if st["marks"][n] != "run":
                continue
            limit = plan_format.seconds(s.get("within") or "") or default
            if state.now() - st["started"][n] <= limit:
                continue
            key = "%s:%s" % (n, st["started"][n])
            if ("overdue", key) in seen:
                continue
            msg = plan_links.add(tr(cfg, "n.overdue", name, plan_cards.name(s), plan_cards.spoken(s), plan_cards.who_shown(cfg, s["who"]), s.get("within") or tr(cfg, "n.default_within")),
                                 plan_links.about(cfg, name))
            if p.get("curator"):
                how = to_actor(cfg, p["curator"], "[curator] " + msg)
            else:
                how = to_person(cfg, msg, st["agreed"], root, label="%s|overdue|%s" % (name, n))
            if not how:  # nowhere to say it: not recorded, the next pass tries again
                _told_once("%s step %s overdue: not delivered — will retry" % (name, n), "%s|overdue|%s|%s" % (name, key, sha))
                continue
            plan_store.append(name, {"ev": "notified", "what": "overdue", "step": key, "sha": sha, "how": how})
            out.append((name, "overdue", n, how))
    return out
