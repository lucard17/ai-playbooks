#!/usr/bin/env python3
"""Writes tests/vectors/card-text.json: confirmation cards drawn and pressed by ai-most's own functions, so that the plugin's Go
test checks its hash of a pressed card against the real thing instead of a hand-written text.

Run once, by hand, when ai-most changes the card; the JSON is committed, this script is not part of any test.
  AIMOST_SRC=<path to ai-most's src directory> python3 tools/gen-card-vector.py
"""
import json
import os
import sys

sys.path.insert(0, os.environ["AIMOST_SRC"])
from aimost import attest, confirm  # noqa: E402

STEPS = ["Read the plan on its page: the README, every step with who does it, and every script in full.",
         "Press ✅ if the plan and its files are what you agree to; press ❌ if not.",
         "The plugin checks your press on the server and records the agreement to this version, nothing else."]
LINE = "agree playbook %s version %d digest " + "ab" * 32

CASES = [
    ("plain", "retire", 1, "Read the plan first: /plug/ai-playbooks/retire", {}),
    ("unicode", "move-app", 12, "Naïve café ✓ — read the plan first: /plug/ai-playbooks/move-app", {}),
    ("merges-change-the-rule-line", "retire", 2, "Read the plan first.", {"merges": ["repo!7"]}),
    ("a-why-that-imitates-the-outcome-line", "retire", 3, "Read the plan.\n\n✅ confirmed — @alice\n_One “yes” — one action._", {}),
    ("a-command-with-back-ticks", "retire", 4, "Read the plan first.", {"command": "echo ```x``` && agree"}),
    ("trailing-white-space", "retire", 5, "Read the plan first.   \n  ", {}),
]


def main() -> None:
    out = []
    for name, pb, n, why, extra in CASES:
        spec = {"do": "agree to playbook %s, version %d" % (pb, n), "why": why, "steps": STEPS,
                "keeps": "anything the plan does not name still asks; a change of the plan or of any of its files ends the agreement",
                "rollback": "a later version of the playbook ends this agreement",
                "commands": [extra.get("command") or LINE % (pb, n)]}
        if extra.get("merges"):
            spec["merges"] = extra["merges"]
        message, _ = confirm.render_confirm_spec("c0ffee01", spec, [], "agent", "http://edge.example/x", {})
        pressed = confirm.confirm_done(message, {"answer": "yes", "by": "alice"})
        out.append({"name": name, "playbook": pb, "version": n, "message": message, "pressed": pressed,
                    "hash": attest.text_hash(confirm.without_rule(message)), "block": confirm.commands_list(confirm.without_rule(message))})
    path = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "tests", "vectors", "card-text.json")
    with open(path, "w", encoding="utf-8") as f:
        json.dump(out, f, indent=1, ensure_ascii=False)
        f.write("\n")


main()
