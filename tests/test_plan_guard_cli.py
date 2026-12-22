"""The transition table of a mark as the tool's own commands apply it: every case of tests/vectors/mark-guard.json is run through
`aipb playbook start | done | fail | take | stop | wait | skip | decide` (and a person's ok, Cannot, answer and go) on a journal built from the
case's events, and the word the command's refusal says must be the word of the vector — the word the plugin's marks route gives.
A case where the tool deliberately says otherwise names it in the vector's `cli` field."""

import json
import os

from aipb import plan as cli
from aipb import plan_format, plan_store as ps
from test_plan import PlanWorld, pb
from test_vectors import ROOT, records

NAME = "gv"
STATE = ("is a recovery", "is skipped", "is a condition", "is a Confirm step", "a person's step", "is wait (", "is run (", "is done (",
         "is stop (", "is rollback (", "is skip (", "has one performer", "is given already", "already yours", "was decided", "no condition",
         "not a person's", "nothing to wait for")


def word(rc, msg):
    """The word of a refusal of the tool's command, from what it says; "" when it did the mark."""
    if rc is True or (rc is not False and rc == 0):
        return ""
    if "waits for step" in msg or "waits for the loop" in msg:
        return "waits"
    if "needs the person's go" in msg:
        return "go"
    if "proof is required" in msg or "say why" in msg or "yes or no" in msg:
        return "missing"
    if "is started by" in msg or " is now " in msg:
        return "taken"
    if any(x in msg for x in STATE):
        return "state"
    return "other: " + msg.strip()


class GuardThroughTheCli(PlanWorld):
    def session(self, name):
        sid = "c0000000-0000-0000-0000-%012d" % (sum(map(ord, name)) * 7919)
        self.named(sid, name)
        os.environ["CLAUDE_CODE_SESSION_ID"] = sid
        self.claude_above(["claude", "-n", name])

    def test_every_vector_gives_the_same_word_through_the_commands(self):
        with open(os.path.join(ROOT, "tests", "vectors", "mark-guard.json"), encoding="utf-8") as f:
            vectors = json.load(f)
        wrong = []
        for v in vectors:
            plan, errors = plan_format.parse(v["text"])
            ps.write(NAME, v["text"])
            for x in ("journal.jsonl", "plan.md.bak"):
                try:
                    os.remove(ps.path(NAME, x))
                except OSError:
                    pass
            digest = ps.digest(NAME, v["text"])
            for rec in records(plan, [dict(e, sha=digest) if e.get("sha") else e for e in v["events"]]):
                ps.append(NAME, rec)
            r = v["request"]
            step = next(x for x in plan["steps"] if str(x["num"]) == r["step"])
            n = str(step["num"])
            cfg = {"playbook": {"people": ["alice"]}}
            if r["person"]:
                if r["ev"] == "skip":  # a person's step takes no skip: the command refuses it as the table does
                    self.session("alice")
                    rc, out, err = pb("skip", NAME, n, "--why", r["why"])
                    got = word(rc, err)
                elif r["ev"] == "done" or r["ev"] == "go":
                    ok, msg = cli.person_ok(cfg, NAME, n, "chat", "alice")
                elif r["ev"] == "fail":
                    ok, msg = cli.person_cannot(cfg, NAME, n, "chat", "alice")
                else:
                    ok, msg = cli.decide(cfg, NAME, n, r["value"], "", "chat", "alice")
                if r["ev"] != "skip":
                    got = word(ok, msg)
            else:
                self.session(r["as"] or plan_format.performers(step["who"])[0])
                argv = {"start": ["start", NAME, n], "done": ["done", NAME, n, "--proof", r["proof"]],
                        "fail": ["fail", NAME, n, "--why", r["why"]], "rolled-back": ["fail", NAME, n, "--why", r["why"], "--rolled-back"],
                        "stop": ["stop", NAME, n, "--why", r["why"]], "wait": ["wait", NAME, n, "--why", r["why"]],
                        "skip": ["skip", NAME, n, "--why", r["why"]],
                        "take": ["take", NAME, n, "--why", r["why"]],
                        "decide": ["decide", NAME, n, r["value"], "--proof", r["proof"]]}[r["ev"]]
                rc, out, err = pb(*argv)
                got = word(rc, err)
            want = v.get("cli", v["reason"])
            if got != want:
                wrong.append("%s: the command says %r, the table %r" % (v["name"], got, want))
        self.maxDiff = None
        self.assertEqual(wrong, [])
