"""`aipb playbook share <name>`: publish a playbook to the Mattermost plugin (playbook-mattermost, stage 1).

What goes: the expanded plan text, its parsed structure, and every file of the agreement by content (the exact bytes the
digest is of). The one way to the server is `bridge.api`; this module never opens a connection and never reads ai-most's
configuration. The shared marker, `{data}/playbooks/<name>/shared.json`, is written only after the server accepted the
share — a refused or failed call changes nothing in the playbook's folder.
"""

from __future__ import annotations

import base64
import hashlib
import json
import os
import sys
import subprocess
import time
from typing import List, Optional, Tuple

from . import bridge, plan_cards, plan_format, plan_links, plan_md, plan_source, plan_store, state
from .lang import say

MARKER = "shared.json"
ROUTE = "/api/v1/playbooks/%s/versions"
AGREEMENT = "/api/v1/playbooks/%s/agreement"
AGREE = "/api/v1/playbooks/%s/versions/%d/agreement"


def _fail(msg: str, code: int = 1) -> int:
    print("aipb playbook: " + msg, file=sys.stderr)
    return code


def marker(name: str) -> Optional[dict]:
    """The shared marker of a playbook, or None — it was never shared."""
    try:
        with open(plan_store.path(name, MARKER), encoding="utf-8") as f:
            data = json.load(f)
        return data if isinstance(data, dict) else None
    except (OSError, ValueError):
        return None


def _git_ignored(p: str) -> bool:
    """Does git ignore this file (a `.gitignore` rule)? A file of an ignored kind is kept out of the repository on purpose —
    a secret, a local database — and must not reach a server. Outside a repository git cannot say: not ignored."""
    try:
        return subprocess.run(["git", "-C", os.path.dirname(p), "check-ignore", "-q", "--", os.path.basename(p)],
                              capture_output=True, timeout=10).returncode == 0
    except (OSError, subprocess.SubprocessError):
        return False


def _tracked(p: str) -> bool:
    try:
        return subprocess.run(["git", "-C", os.path.dirname(p), "ls-files", "--error-unmatch", "--", os.path.basename(p)],
                              capture_output=True, timeout=10).returncode == 0
    except (OSError, subprocess.SubprocessError):
        return False


def payload(name: str, notes: Optional[List[str]] = None) -> Tuple[Optional[dict], str]:
    """(the request body, "") or (None, why not): the expanded text, the structure as text, the files by content.
    Only what the agreement digest covers is sent, and only if `check` would accept it as a source (a symlink, an
    unreadable file, the limits) and git does not ignore it; a file that is not tracked yet is sent and named in `notes`."""
    text, plan, errors = plan_store.read(name)
    if text is None:
        return None, "no playbook %r (aipb playbook new %s)%s" % (name, name, (": " + "; ".join(errors)) if errors else "")
    if errors:
        return None, "playbook %r does not parse: %s" % (name, "; ".join(errors))
    if plan.get("source_problems"):
        return None, "%s cannot be shared, `check` would refuse it:\n- %s" % (name, "\n- ".join(plan["source_problems"]))
    files: List[dict] = []
    src = plan_store.source(name)
    if not src:  # a playbook that is only a plan.md: the plan is its one file, `plan`
        blob = plan_source.plan_blob(text)
        files.append({"key": plan_source.PLAN, "path": "plan.md", "exec": False, "sha256": hashlib.sha256(blob).hexdigest(),
                      "data": base64.b64encode(blob).decode("ascii")})
        text = blob.decode("utf-8")  # git's line ends: the text the person reads is the text of the bytes the digest is of
    if src:
        bad = [k for k in plan_source.keys(src) if os.path.islink(src[k])]
        if bad:
            return None, "%s: %s is a symlink — a shared file is read as itself, never through a link; copy it" % (name, bad[0])
        loose = plan_source.outside_repo(src)
        if loose:
            return None, ("%s: %s is outside any git repository: a shared playbook needs paths from a repository root\n- %s"
                          % (name, loose[0], "\n- ".join(src[k] for k in loose)))
        ignored = [k for k in plan_source.keys(src) if _git_ignored(src[k])]
        if ignored:
            return None, ("%s: git ignores %s — a file kept out of the repository on purpose is not sent; move it out of the "
                          "folder or take it off .gitignore:\n- %s" % (name, ", ".join(ignored), "\n- ".join(src[k] for k in ignored)))
        if notes is not None:
            notes += [k for k in plan_source.keys(src) if not _tracked(src[k])]
        keys = plan_source.keys(src)
        if len(keys) > plan_source.MAX_FILES:
            return None, "%s has %d files, at most %d can be shared" % (name, len(keys), plan_source.MAX_FILES)
        blobs, xbits = plan_source.snapshot(src)
        total = 0
        for k in keys:
            data = blobs.get(k)
            if data is None:
                return None, "%s %s is missing or unreadable" % (k, src[k])
            if k.startswith(plan_source.BYTE_KEYS):
                where = k.split(":", 1)[1]  # the path inside its folder
            else:
                where = plan_source.repo_path(src[k])
            total += len(data)
            files.append({"key": k, "path": where, "exec": bool(xbits.get(k)), "sha256": hashlib.sha256(data).hexdigest(),
                          "data": base64.b64encode(data).decode("ascii")})
        if total > plan_source.MAX_BYTES:
            return None, "%s has %d bytes of files, at most %d can be shared" % (name, total, plan_source.MAX_BYTES)
        texts = {k: plan_source.text_of(blobs[k]) for k in keys if not k.startswith(plan_source.BYTE_KEYS)}
        if any(t is None for t in texts.values()):
            return None, "%s: %s is not UTF-8 text" % (name, next(k for k, t in texts.items() if t is None))
        # the text is built from the bytes that are sent (git's line ends), never from the files read a second time
        text, hard, _ = plan_source.build(src, name, preloaded=texts)
        if text is None:
            return None, "%s cannot be shared: %s" % (name, "; ".join(hard))
        files_by_key = {f["key"]: f["path"] for f in files}
        includes = {files_by_key[k]: t for k, t in texts.items() if k.startswith(plan_source.INCLUDE)}
        template = "values" not in texts  # a concept with no values: its text is the concept as written (D80)
        made = plan_source.assemble_splice(texts["concept"], includes)[0] if template else plan_source.assemble(texts["concept"], texts["values"], includes, name)[0]
        if made != text:
            return None, ("%s: the server would build another text from these files (an include named by an absolute or "
                          "out-of-tree path?); name every include by a path inside the repository" % name)
    plan, errors = plan_format.parse(text)
    if plan is None:
        return None, "playbook %r does not parse: %s" % (name, "; ".join(errors))
    leftover = [s for s in plan["steps"] if "when" in s] if not (src and "values" not in texts) else []  # a template's when: is for the values of a run
    if leftover:
        s = leftover[0]
        return None, ("%s: step %s still carries when: %s — a when: condition is evaluated only from the values of a run; "
                      "share the run with its values or remove when:" % (name, s["num"], s.get("when") or ""))
    return {"text": text, "structure": json.dumps(plan, ensure_ascii=False, sort_keys=True, default=str), "files": files}, ""


def share(cfg: dict, name: str) -> int:
    if not plan_store.valid(name):
        return _fail("bad playbook name %r — [a-z0-9][a-z0-9-]*" % name, 2)
    notes: List[str] = []
    body, why = payload(name, notes)
    if body is None:
        return _fail(why)
    if notes:  # before anything leaves the machine
        print("aipb playbook: note: %d file(s) not tracked by git go to the server as they are: %s" % (
            len(notes), ", ".join(notes)), file=sys.stderr)
    for w in plan_source.title_warnings(body.get("text") or ""):
        print("aipb playbook: " + w, file=sys.stderr)
    src = plan_store.source(name)
    if src and src.get("concept"):
        from . import plan_autorun
        for w in plan_autorun.by_warnings(cfg, src["concept"]):
            print("aipb playbook: " + w, file=sys.stderr)
    res = bridge.api(cfg, "POST", ROUTE % name, json.dumps(body), timeout=60)
    if not res.ok:
        state.log("playbook", "%s share failed: %s" % (name, res.kind))
        return _fail("%s was not shared — %s" % (name, res.reason()))
    answer = res.json()
    if not isinstance(answer, dict) or not isinstance(answer.get("version"), int):
        return _fail("%s was not shared — the server's answer is not understood: %.200s" % (name, res.out.strip()))
    page = str(answer.get("page") or "")
    rec = {"plugin": bridge.PLUGIN_ID, "version": answer["version"], "page": page,
           "text_sha": hashlib.sha256(body["text"].encode("utf-8")).hexdigest(), "shared_at": int(state.now())}
    p = plan_store.path(name, MARKER)
    with open(p + ".tmp", "w", encoding="utf-8") as f:
        json.dump(rec, f, indent=1)
        f.write("\n")
    os.replace(p + ".tmp", p)
    state.log("playbook", "%s shared as version %s (%s)" % (name, answer["version"], "new" if answer.get("created") else "unchanged"))
    print("aipb playbook: %s shared as version %d (%s), %d file(s)" % (
        name, answer["version"], "new" if answer.get("created") else "no change since the last share", len(body["files"])))
    from . import plan_runs
    sent = plan_runs.mirror(cfg, name, force=True)  # the journal the playbook already has is mirrored too; a failure is a line, not an error
    if sent:
        print("aipb playbook: %d journal line(s) of %s sent to the plugin (its runs page)" % (sent, name))
    if page:
        print("aipb playbook: page: %s (on your Mattermost server)" % page)
    return 0


# ── stage 2: the agreement of a shared playbook is the server's ───────────────────────────────────────────────────────────

def is_shared(name: str) -> bool:
    return marker(name) is not None


def server_state(cfg: dict, name: str) -> Tuple[Optional[dict], str]:
    """(what the server says of the playbook's agreement, "") or (None, why not): the latest version, the digest of its copies,
    the line an agreement card must name, and the agreement now (None while there is none)."""
    res = bridge.api(cfg, "GET", AGREEMENT % name)
    if not res.ok:
        return None, "the server could not be asked about %s: %s" % (name, res.reason())
    data = res.json()
    if not isinstance(data, dict) or "agreed" not in data or not isinstance(data.get("digest"), str):
        return None, "the server's answer about %s is not understood: %.200s" % (name, res.out.strip())
    return data, ""


def _contract_files(name: str, ag: dict, files: dict) -> None:
    """For a flexible or draft playbook the server keeps the raw byte shas of the files while the local comparison uses the contract
    sha of the plan-carrying files: put the contract sha in the agreed record when the digest is the current one, or when
    the raw bytes of a file are the ones the server agreed (an unchanged include after a contract edit)."""
    try:
        text, plan_, _ = plan_store.read(name)
        if text is None or not plan_ or plan_.get("mode") not in ("flexible", "draft"):
            return
        src = plan_store.source(name)
        if not src:  # a playbook that is only a plan.md
            blob = plan_source.plan_blob(text)
            normalized = plan_source.text_of(blob)
            res = plan_source.contract_shas(normalized or "", {}, plan_key="plan") if normalized is not None else None
            if res is None:
                return
            contract = res[1]["plan"]
            same = plan_store.plan_digest(text) == ag.get("digest")
            raw = hashlib.sha256(blob).hexdigest()
            if "plan" in files and (same or files["plan"].get("sha") == raw):
                files["plan"]["sha"] = contract
            return
        cur, raw = plan_source.files(src), plan_source.raw_shas(src)
        same = plan_store.digests(name, text)[0] == ag.get("digest")
        for k, v in files.items():
            if k not in cur or not (k == "concept" or k.startswith(plan_source.INCLUDE)):
                continue
            if same or v.get("sha") == raw.get(k):
                v["sha"] = cur[k]
    except (OSError, ValueError):
        return


def _stamp(at) -> str:
    return time.strftime("%Y-%m-%dT%H:%M:%S%z", time.localtime(at if isinstance(at, (int, float)) else 0))


def overlay(cfg: dict, name: str, recs: List[dict]) -> Tuple[List[dict], dict]:
    """The journal of a shared playbook as the fold should read it: the agreement is the server's, so the local `approve`
    records are left out and, when the server holds an agreement, one record stands in for it, with the files it is of (the
    server's entries) so that `changed` names the file that differs. (records, {"note": why not agreed, "ended", "carried",
    "changed"}). A server that cannot be asked agrees nothing."""
    recs = [r for r in recs if r.get("ev") != "approve"]
    data, why = server_state(cfg, name)
    if data is None:
        return recs, {"note": why}
    extra = {"ended": data.get("ended"), "carried": data.get("carried") or [], "changed": data.get("changed") or [],
             "latest": data.get("latest")}
    ag = data.get("agreement")
    if not data.get("agreed") or not isinstance(ag, dict):
        return recs, extra
    files = {}
    for e in ag.get("entries") or []:
        key = e.get("key") or ""
        byte = key.startswith(plan_source.BYTE_KEYS)
        files[key] = {"path": e.get("path") or "", "sha": (e.get("sha256") or "") + ("\tx" if byte and e.get("exec") else "")}
    _contract_files(name, ag, files)
    recs.insert(0, {"ev": "approve", "by": ag.get("agreed_by_name") or "", "via": ag.get("via") or "edge-card", "sha": ag.get("digest"),
                    "t": _stamp(ag.get("agreed_at")), "ts": ag.get("agreed_at"), "files": files, "record": ag.get("record")})
    return recs, extra


CARD_STEPS = ["Read the playbook on its page: the README, every step with who does it, and every script in full.",
              "Press ✅ if the playbook and its files are what you agree to; press ❌ if not.",
              "The plugin checks your press on the server and records the agreement to this version, nothing else."]


def spec(name: str, state: dict, plan_: dict, page: str, cfg: Optional[dict] = None, path: str = "") -> Tuple[Optional[dict], str]:
    """(the card's description, "") or (None, why not). The description goes through `plan_cards.fit` like every card of this
    tool, so that a goal that reads as a command (`-d`, `&&`, a back-tick) still makes a card ai-most accepts. The page link
    leads the `why` and the title is the `do`: a long goal is cut at its own end, and a name or link that would be cut is refused,
    because the plugin reads the title and the person needs the link."""
    where = page or "the plugin's page"
    do = "agree to playbook %s, version %s" % (name, state.get("latest"))
    body = " ".join(["Read the playbook first: %s." % where, plan_md.masker(name)(plan_.get("goal") or plan_.get("title") or "")])
    links = plan_md.link_lines(cfg or {}, path, plan_md.beside(name)) if path else []
    why = plan_md.card_why(cfg, body, links)  # the link lines end it
    if where not in plan_cards.say(why, 300):
        why = body  # the page link is the one that must stay: a file link that crowds it out is left to the post
    steps = list(CARD_STEPS) + ([say(cfg, "ask.mode_flexible")] if plan_.get("mode") == "flexible" else [])
    if plan_.get("mode") == "draft":
        from . import plan_draft
        steps = steps + plan_draft.card_lines(plan_, lambda key, *a: say(cfg, key, *a) if a else say(cfg, key))
    card = plan_cards.fit({"do": do, "why": why, "steps": steps,
                           "keeps": "anything the playbook does not name still asks; a change of the playbook or of any of its files ends the agreement",
                           "rollback": "a later version of the playbook ends this agreement; the steps stop at any time with the stop verb of aipb",
                           "commands": [state["line"]]})
    if card["do"] != do:
        return None, "the name %r is too long for the card's title (at most 160 characters): the plugin reads the title" % name
    if where not in card["why"]:
        return None, "the page link %r does not fit the card's text: the person must be able to open it" % where
    return card, ""


def approvers(state: dict) -> List[str]:
    """The logins the card is for: the playbook's approvers as the server names them, else the person the name belongs to."""
    named = [a for a in (state.get("approvers") or []) if isinstance(a, str) and a]
    return named or ([state["owner"]] if isinstance(state.get("owner"), str) and state["owner"] else [])


def ask(cfg: dict, name: str) -> int:
    """`aipb playbook ask <name>` of a shared playbook: the edge's card in the plan's thread, the pressed record to the plugin.
    Nothing is written to the local journal — the agreement is the server's."""
    from . import plan, plan_handover, plan_store as store, state as _clock
    if not plan.chat_bridge(cfg):
        return _fail("no bridge: a shared playbook is agreed on a card of ai-most's edge in its thread")
    out = plan.problems(cfg, name)
    if out:
        return _fail("cannot be agreed yet:\n- " + "\n- ".join(out))
    try:
        text, plan_, sha, st = plan.load(name)
    except ValueError as e:
        return _fail(str(e))
    state, why = server_state(cfg, name)
    if state is None:
        return _fail(why)
    if state["digest"] != sha:
        return _fail("the server holds other copies than this checkout (its digest @%s, here @%s): aipb playbook share %s first"
                     % (state["digest"][:8], sha[:8], name))
    if state.get("agreed"):
        print("aipb playbook: %s is already agreed (version %s, @%s)" % (name, state.get("latest"), sha[:8]))
        return 0
    thread = plan_handover.ensure_thread(cfg, name)
    if not thread:
        return _fail("no thread for the card: the bridge did not make the playbook's thread")
    path = plan_md.plan_file(name)
    card, why = spec(name, state, plan_, plan_links.of_playbook(cfg, name), cfg, path)
    if card is None:
        return _fail(why)
    to = approvers(state)
    try:
        parts = plan_md.text(cfg, name, plan_, path)
    except plan_md.PostError as e:
        return _fail(str(e))
    with plan_cards.plain_actors():  # the hash does not depend on the machine's bots: a repeated ask does not repost for them
        plain = plan_md.text(cfg, name, plan_, path)
    h = hashlib.sha256("\x00".join(plain).encode("utf-8")).hexdigest()[:16]
    last = ""
    for r in plan_store.journal(name):
        if r.get("ev") == "shown" and r.get("root") == thread:
            last = r.get("h") or ""
    if last != h:  # the very same posts are already the last ones in this thread: a repeated ask does not post the playbook again
        for part in parts:  # what the person reads before the card
            shown = bridge.post(cfg, part, thread=thread, why="playbook %s: its text, read by the person before the agreement card" % name)
            if shown is None or shown.returncode != 0:
                return _fail("the playbook did not reach the thread: no card is sent, because the person must read what is agreed")
        plan_store.append(name, {"ev": "shown", "root": thread, "h": h})
    t = plan_cards.life(cfg, plan_, "agree")
    card_key = plan_cards.open_card(name, "agree", sha, _clock.now() + t, to)  # ai-most closes the card at t
    try:
        p = bridge.confirm_card(cfg, json.dumps(plan_cards.with_ttl(card, t), ensure_ascii=False), thread, timeout=t, wait=t + 60, to=to)
    finally:
        plan_cards.close_card(name, card_key)
    if p is None:
        return _fail("the bridge did not answer")
    try:
        pressed = json.loads(p.stdout or "")
    except ValueError:
        pressed = None
    by = pressed.get("by") if isinstance(pressed, dict) else None
    if p.returncode in (0, 1) and isinstance(by, str) and by and by.lower() not in {a.lower() for a in to}:
        # ai-most lets any of its own confirmers press and then removes the buttons: the thread is told, nothing is agreed
        bridge.post(cfg, plan_links.say(cfg, name, say(cfg, "share.pressed_other", name, by, ", ".join(to), name)), thread=thread,
                    why="playbook %s: %s pressed the agreement card but is not one of its approvers" % (name, by))
        return _fail("not agreed (%s is not an approver: %s)" % (by, ", ".join(to)))
    if p.returncode != 0:
        return _fail("not agreed (%s)" % ((p.stderr or p.stdout).strip().splitlines() or ["declined"])[-1])
    record = pressed.get("record") if isinstance(pressed, dict) else None
    if not isinstance(record, str) or not record or pressed.get("answer") != "yes":
        return _fail("not agreed: ai-most did not hand over the id of the edge's press record — update ai-most (`confirm --json`)")
    res = bridge.api(cfg, "POST", AGREE % (name, state["latest"]), json.dumps({"record": record}), timeout=30)
    if not res.ok:
        state_log = "%s agreement refused: %s" % (name, res.kind)
        _log(state_log)
        return _fail("not agreed — %s" % res.reason())
    answer = res.json() or {}
    try:  # what was agreed, for a later diff of a changed playbook
        src = plan_store.source(name)
        shas = None
        if src:
            now_shas = plan_source.files(src)
            shas = {k: {"path": plan_source.entry_path(src, k), "sha": now_shas.get(k)} for k in plan_source.keys(src)}
        plan_store.keep_agreed(name, sha, plan_source.texts(src) if src else {"plan.md": text}, shas)
    except OSError:
        pass
    print("aipb playbook: %s agreed by %s (version %s, @%s) — on the server" % (name, answer.get("agreed_by") or pressed.get("by"),
                                                                              answer.get("version") or state["latest"], sha[:8]))
    return 0


def _log(msg: str) -> None:
    state.log("playbook", msg)
