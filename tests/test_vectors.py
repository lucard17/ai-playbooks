"""The vectors of tests/vectors/ are run by Python (here) and by the plugin's Go tests (mattermost-plugin/server): the
expanded text the tool sends is stored byte for byte, and its sha256 is the same in both languages."""
import json
import os
import unittest

from aipb import plan_format, plan_source

ROOT = os.path.dirname(os.path.dirname(os.path.realpath(__file__)))


class ExpandedText(unittest.TestCase):
    def test_vectors(self):
        with open(os.path.join(ROOT, "tests", "vectors", "expanded-text.json"), encoding="utf-8") as f:
            vectors = json.load(f)
        self.assertGreaterEqual(len(vectors), 6)
        for v in vectors:
            text, problems = plan_source.expand(v["concept"], v["values"])
            self.assertEqual(problems, [], v["name"])
            self.assertEqual(text, v["text"], v["name"])
            self.assertEqual(plan_format.sha(text), v["sha256"], v["name"])


def records(plan, events):
    """The events of a run as the tool's journal holds them: no empty field, no seq, a step by its own number."""
    nums = {str(s["num"]): s["num"] for s in plan["steps"]}
    recs = []
    for e in events:
        r = {k: v for k, v in e.items() if v not in ("", None) and k != "seq"}
        if "step" in r:
            r["step"] = nums.get(r["step"], r["step"])
        recs.append(r)
    return recs


def fold_of(plan, events, current_sha):
    """The run `events` as the plugin carries them (every field a string, "" for a field the journal line lacks) folded by the
    tool's own `plan_store.fold`, as the dict tests/vectors/run-fold.json holds."""
    from aipb import plan_store
    recs = records(plan, events)
    f = plan_store.fold(plan, recs, current_sha)
    key = str
    out = {"agreed_sha": (f["agreed"] or {}).get("sha") or "", "agreed": bool(f["agreed"]), "current": f["current"],
           "marks": {key(k): v for k, v in f["marks"].items()}, "rounds": {key(k): v for k, v in f["rounds"].items()},
           "why": {key(k): v for k, v in f["why"].items()}, "started": {key(k): float(v) for k, v in f["started"].items()},
           "status": f["status"], "decided": {key(k): v for k, v in f["decided"].items()},
           "holder": {key(k): {"by": v.get("by") or "", "as": v.get("as") or ""} for k, v in f["holder"].items()}}
    if f.get("loops"):
        out["loops"] = {key(k): {"iter": v["iter"], "phase": v["phase"]} for k, v in f["loops"].items()}
    return out


class RunFold(unittest.TestCase):
    """tests/vectors/run-fold.json: runs as events and the state the tool's fold makes of them — the plugin's Go fold gives the
    same (mattermost-plugin/server/runs_test.go). The file is made by tools/gen-run-fold-vector.py."""

    def test_vectors(self):
        with open(os.path.join(ROOT, "tests", "vectors", "run-fold.json"), encoding="utf-8") as f:
            vectors = json.load(f)
        self.assertGreaterEqual(len(vectors), 30)
        self.assertGreaterEqual(len({v["fold"]["status"] for v in vectors}), 5)
        for v in vectors:
            plan, errors = plan_format.parse(v["text"])
            self.assertEqual(errors, [], v["name"])
            self.assertEqual(fold_of(plan, v["events"], v["current_sha"]), v["fold"], v["name"])


class MarkGuard(unittest.TestCase):
    """tests/vectors/mark-guard.json: a run, a mark someone asks for and the word the transition table gives — the plugin's marks
    route gives the same (mattermost-plugin/server/authority_test.go). The file is made by tools/gen-guard-vector.py."""

    def test_vectors(self):
        from aipb import plan_guard, plan_store
        with open(os.path.join(ROOT, "tests", "vectors", "mark-guard.json"), encoding="utf-8") as f:
            vectors = json.load(f)
        self.assertGreaterEqual(len(vectors), 40)
        self.assertEqual({v["reason"] for v in vectors}, {"", "state", "waits", "taken", "go", "missing"})
        for v in vectors:
            plan, errors = plan_format.parse(v["text"])
            self.assertEqual(errors, [], v["name"])
            recs = records(plan, v["events"])
            st = plan_store.fold(plan, recs, v["sha"])
            r = v["request"]
            s = next(x for x in plan["steps"] if str(x["num"]) == r["step"])
            got = plan_guard.refusal(plan, st, recs, s, r["ev"], r["as"], r["person"], r["proof"], r["why"], r["value"], v["sha"])
            self.assertEqual(got, v["reason"], v["name"])


class MarkAct(unittest.TestCase):
    """tests/vectors/mark-act.json: the command block and the title of the edge card behind a person's act, and the answer the press
    must have — the plugin checks the press record against the same forms (authority_test.go)."""

    def test_vectors(self):
        from aipb import plan_runs
        with open(os.path.join(ROOT, "tests", "vectors", "mark-act.json"), encoding="utf-8") as f:
            vectors = json.load(f)
        self.assertGreaterEqual(len(vectors), 6)
        for v in vectors:
            self.assertEqual(plan_runs.mark_line(v["run"], v["step"], v["card_ev"]), v["line"], v["name"])
            self.assertEqual(plan_runs.act_suffix(v["run"], v["step"]), v["suffix"], v["name"])
            self.assertEqual(plan_runs.act_card(v["ev"], v["value"]), (v["card_ev"], v["answer"]), v["name"])


class Assemble(unittest.TestCase):
    """tests/vectors/assemble.json: the plan text the server builds from the stored copies of the concept, the values and the
    includes (design.md, Decision 10) — the Go side runs the same cases (mattermost-plugin/server/assemble_test.go)."""

    def test_vectors(self):
        with open(os.path.join(ROOT, "tests", "vectors", "assemble.json"), encoding="utf-8") as f:
            vectors = json.load(f)
        self.assertGreaterEqual(len(vectors), 12)
        self.assertTrue(any(not v["ok"] for v in vectors) and any(v["ok"] for v in vectors))
        for v in vectors:
            text, problems = plan_source.assemble(v["concept"], v["values"], v["includes"], v["plan"])
            self.assertEqual(text, v["text"], v["name"])
            self.assertEqual(not problems, v["ok"], v["name"])


class PlanParse(unittest.TestCase):
    """tests/vectors/plan-parse.json: the plan the tool reads from a text, and the fingerprint of each step — the plugin's Go
    parser must give the same (mattermost-plugin/server/plan_parse_test.go)."""

    def test_vectors(self):
        from aipb import plan_store
        with open(os.path.join(ROOT, "tests", "vectors", "plan-parse.json"), encoding="utf-8") as f:
            vectors = json.load(f)
        self.assertGreaterEqual(len(vectors), 12)
        self.assertTrue(any(v["plan"] is None for v in vectors) and any(v["plan"] for v in vectors))
        for v in vectors:
            if "duration" in v:  # a duration as `within:` writes it: the Go parser reads the same cases
                self.assertEqual(plan_format.seconds(v["duration"]) or None, v["seconds"], v["name"])
                continue
            plan, errors = plan_format.parse(v["text"])
            self.assertEqual(errors, v["errors"], v["name"])
            if v["plan"] is None:
                self.assertIsNone(plan, v["name"])
                continue
            self.assertEqual(json.loads(json.dumps(plan)), v["plan"], v["name"])
            self.assertEqual({str(s["num"]): plan_store.step_fp(s) for s in plan["steps"]}, v["fingerprints"], v["name"])

    def test_the_say_of_a_step_is_not_in_its_fingerprint(self):
        """A typo fixed in the line for the person must not reset the marks of a step (nor, in the plugin, break a carried step)."""
        from aipb import plan_store
        s = {"num": "0100-x", "who": "a", "say": "one", "do": "d", "kind": "step"}
        self.assertEqual(plan_store.step_fp(s), plan_store.step_fp(dict(s, say="another line")))
        self.assertEqual(plan_store.step_fp(s), plan_store.step_fp({k: v for k, v in s.items() if k != "say"}))
        self.assertNotEqual(plan_store.step_fp(s), plan_store.step_fp(dict(s, do="other")))

    def test_the_vectors_of_say_cover_a_value_a_loop_an_empty_line_and_a_twice(self):
        with open(os.path.join(ROOT, "tests", "vectors", "plan-parse.json"), encoding="utf-8") as f:
            by = {v["name"]: v for v in json.load(f)}
        self.assertEqual([s["say"] for s in by["blocks-say-in-a-loop"]["plan"]["steps"]], ["Reload host-a", "Reload host-b"])
        self.assertNotIn("say", by["blocks-say-empty"]["plan"]["steps"][0])  # an empty line is no line: check says "no say"
        self.assertEqual(by["blocks-say-twice"]["errors"], ["line 16: say given twice"])


class AutorunBounds(unittest.TestCase):
    """tests/vectors/autorun-bounds.json: the `autorun:` block a concept holds and the verdict on a value — the plugin's Go code
    reads the same cases (mattermost-plugin/server/autorun_test.go), so a request is bounded as the local `new --case` is."""

    def test_vectors(self):
        from aipb import plan_autorun
        with open(os.path.join(ROOT, "tests", "vectors", "autorun-bounds.json"), encoding="utf-8") as f:
            v = json.load(f)
        self.assertGreaterEqual(len(v["blocks"]), 15)
        self.assertTrue(any(b["block"] is None and b["errors"] for b in v["blocks"]) and any(b["block"] for b in v["blocks"]))
        for b in v["blocks"]:
            block, errors = plan_autorun.parse_block(b["text"])
            self.assertEqual(errors, b["errors"], b["name"])
            if b["block"] is None:
                self.assertIsNone(block, b["name"])
                continue
            self.assertEqual({"by": block["by"], "values": {k: list(x) for k, x in block["values"].items()},
                              "limit": list(block["limit"]), "go": block["go"], "term": list(block["term"])}, b["block"], b["name"])
        self.assertGreaterEqual(len(v["values"]), 20)
        for x in v["values"]:
            bound = (x["bound"][0], x["bound"][1])
            self.assertEqual(plan_autorun.check_value(x["name"], x["value"], bound), x["reason"], x)
            self.assertEqual(plan_autorun.secret(x["name"]), x["secret"], x)


class StartConditions(unittest.TestCase):
    """tests/vectors/start-conditions.json: the `start:` block a concept holds and the verdict on its lines — the plugin's Go
    code reads the same cases (mattermost-plugin/server/start_test.go)."""

    def test_vectors(self):
        from aipb import plan_start
        with open(os.path.join(ROOT, "tests", "vectors", "start-conditions.json"), encoding="utf-8") as f:
            v = json.load(f)
        self.assertGreaterEqual(len(v["blocks"]), 14)
        self.assertTrue(any(b["block"] is None and b["errors"] for b in v["blocks"]) and any(b["block"] for b in v["blocks"]))
        for b in v["blocks"]:
            block, errors = plan_start.parse_block(b["text"])
            self.assertEqual(errors, b["errors"], b["name"])
            if b["block"] is None:
                self.assertIsNone(block, b["name"])
                continue
            self.assertEqual({"on": block["on"], "for": list(block["for"]), "within": list(block["within"]),
                              "repeat": list(block["repeat"])}, b["block"], b["name"])


class StandingTerms(unittest.TestCase):
    """tests/vectors/standing-terms.json: the term ladder of the standing card — the plugin's Go code gives the same
    (mattermost-plugin/server/autorun_test.go)."""

    def test_vectors(self):
        from aipb import plan_autorun
        with open(os.path.join(ROOT, "tests", "vectors", "standing-terms.json"), encoding="utf-8") as f:
            v = json.load(f)
        self.assertGreaterEqual(len(v), 7)
        for c in v:
            self.assertEqual(plan_autorun.term_options(c["secs"], c["label"]), c["options"], c["name"])


class GrantLines(unittest.TestCase):
    """tests/vectors/grant-lines.json: the one command line of a grant's consent and withdraw cards — the plugin's Go code
    gives the same (mattermost-plugin/server/grants_test.go)."""

    def test_vectors(self):
        from aipb import plan_autorun
        with open(os.path.join(ROOT, "tests", "vectors", "grant-lines.json"), encoding="utf-8") as f:
            v = json.load(f)
        self.assertGreaterEqual(len(v), 4)
        for c in v:
            if c["kind"] == "grant":
                got = plan_autorun.grant_line(c["role"], c["selector"], c["value"], c["term"], c["set_digest"])
            else:
                got = plan_autorun.withdraw_grant_line(c["role"], c["selector"], c["value"], c["grant_id"])
            self.assertEqual(got, c["line"], c["name"])


if __name__ == "__main__":
    unittest.main()
