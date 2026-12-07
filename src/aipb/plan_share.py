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
from typing import List, Optional, Tuple

from . import bridge, plan_source, plan_store, state

MARKER = "shared.json"
ROUTE = "/api/v1/playbooks/%s/versions"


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
    plan = {k: v for k, v in (plan or {}).items() if k != "source_problems"}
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
    if page:
        print("aipb playbook: page: %s (on your Mattermost server)" % page)
    return 0
