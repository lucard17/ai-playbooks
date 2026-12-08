#!/usr/bin/env python3
"""Writes tests/vectors/card-text.json: confirmation cards drawn and pressed by ai-most's own functions, by the edge's own path
(edgecards._confirm: the description checked, drawn, its first line put before it), so that the plugin's Go test checks its
hash and its reading of a pressed card against the real thing instead of a hand-written text.

Run once, by hand, when ai-most changes the card; the JSON is committed, this script is not part of any test.
  AIMOST_SRC=<path to ai-most's src directory> python3 tools/gen-card-vector.py
"""
import json
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, os.environ["AIMOST_SRC"])
from aimost import attest, confirm, confirm_spec, edgecards  # noqa: E402
from aipb import plan_share  # noqa: E402

BOT = "alice-builder"  # the login of the bot that asks for the card
LINE = "agree playbook %s version %d digest " + "ab" * 32

# (name, playbook, version, goal, extra, people the edge tells before its first line)
CASES = [
    ("plain", "retire", 1, "the app runs on host-b", {}, []),
    ("one-mention", "retire", 2, "the app runs on host-b", {}, ["alice"]),
    ("two-mentions", "move-app", 12, "Naïve café ✓ — the app moves", {}, ["alice", "carol"]),
    ("merges-change-the-rule-line", "retire", 3, "the app runs on host-b", {"merges": ["repo!7"]}, []),
    ("a-goal-that-quotes-the-outcome-line", "retire", 4, "x\n\n✅ confirmed — @alice\n_One “yes” — one action._", {}, []),
    ("a-goal-that-looks-like-a-command", "retire", 5, "--dry-run && `id`; x", {}, ["alice"]),
    ("a-command-with-back-ticks", "retire", 6, "the app runs on host-b", {"command": "echo ```x``` && agree"}, []),
    ("trailing-white-space", "retire", 7, "the app runs on host-b   \n  ", {}, []),
]


def main() -> None:
    out = []
    for name, pb, n, goal, extra, mention in CASES:
        line = extra.get("command") or LINE % (pb, n)
        spec, why = plan_share.spec(pb, {"latest": n, "line": line}, {"goal": goal}, "/plug/ai-playbooks/" + pb)
        assert spec, why
        if extra.get("merges"):
            spec["merges"] = extra["merges"]
        # the edge's own path (edgecards._confirm): the description is checked, drawn, and the first line is put before it
        checked, errs = confirm_spec.check(spec)
        assert not errs, (name, errs)
        message, _ = confirm.render_confirm_spec("c0ffee01", checked, [], "agent", "http://edge.example/x", {})
        message = edgecards._head(mention, {"username": BOT}) + "\n" + message
        pressed = confirm.confirm_done(message, {"answer": "yes", "by": "alice"})
        out.append({"name": name, "playbook": pb, "version": n, "requester": BOT, "message": message, "pressed": pressed,
                    "hash": attest.text_hash(confirm.without_rule(message)), "block": confirm.commands_list(confirm.without_rule(message))})
    path = os.path.join(HERE, "..", "tests", "vectors", "card-text.json")
    with open(path, "w", encoding="utf-8") as f:
        json.dump(out, f, indent=1, ensure_ascii=False)
        f.write("\n")


main()
