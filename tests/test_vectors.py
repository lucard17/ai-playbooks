"""The vectors of tests/vectors/ are run by Python (here) and by the plugin's Go tests (mattermost-plugin/server): the
expanded text the tool sends is stored byte for byte, and its sha256 is the same in both languages."""
import hashlib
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


class ParseModes(unittest.TestCase):
    """tests/vectors/parse-modes.json: the Mode: line, note and the flexible fingerprints — the Go parser reads the same cases
    (mattermost-plugin/server/plan_parse_test.go)."""

    def test_vectors(self):
        from aipb import plan_store
        with open(os.path.join(ROOT, "tests", "vectors", "parse-modes.json"), encoding="utf-8") as f:
            vectors = json.load(f)
        self.assertGreaterEqual(len(vectors), 4)
        self.assertTrue(any(v["plan"] is None for v in vectors) and any(v["plan"] for v in vectors))
        for v in vectors:
            plan, errors = plan_format.parse(v["text"])
            self.assertEqual(errors, v["errors"], v["name"])
            if v["plan"] is None:
                self.assertIsNone(plan, v["name"])
                continue
            self.assertEqual(json.loads(json.dumps(plan)), v["plan"], v["name"])
            mode = plan.get("mode") or "strict"
            self.assertEqual({str(s["num"]): plan_store.step_fp(s, mode) for s in plan["steps"]}, v["fingerprints"], v["name"])
            order = {str(s["num"]): list(s["variants"]) for s in plan["steps"] if s.get("variants")}
            self.assertEqual(order, v.get("variants_order", {}), v["name"])
        by = {v["name"]: v for v in vectors}
        self.assertNotIn("mode", by["strict-block"]["plan"])
        self.assertEqual(by["flexible-plan"]["plan"].get("mode"), "flexible")
        self.assertEqual(by["flexible-plan"]["plan"]["steps"][0]["note"], "first line of the note\nsecond line with a link https://example.test/run")
        strict_note = by["strict-block"]["text"].replace("  say:     Drain the old host\n",
                                                          "  say:     Drain the old host\n  note    a note in a strict playbook\n")
        p, errors = plan_format.parse(strict_note)
        self.assertEqual(errors, [])
        self.assertTrue(any("note is only for a flexible playbook" in x for x in plan_format.check(p, {"builder"}, set(), ["exits 0"], None)))


class FlexibleContract(unittest.TestCase):
    """tests/vectors/flexible-contract.json: the masked text, the contract sha and digest v2 of a sample entry list — the Go
    digest code reads the same cases (mattermost-plugin/server/digest_test.go)."""

    def test_vectors(self):
        from aipb import plan_source
        with open(os.path.join(ROOT, "tests", "vectors", "flexible-contract.json"), encoding="utf-8") as f:
            vectors = json.load(f)
        self.assertGreaterEqual(len(vectors), 4)
        names = {v["name"] for v in vectors}
        self.assertTrue({"flexible-plan", "flexible-include", "strict-plan", "table-plan"} <= names)
        for v in vectors:
            got = plan_source.contract_shas(v["concept"], v["includes"], plan_key=v["key"])
            self.assertIsNotNone(got, v["name"])
            masked, contract = got
            self.assertEqual(masked, v["masked"], v["name"])
            self.assertEqual(contract, v["contract"], v["name"])
            entries = []
            for e in v["entries"]:
                if "text" in e and e["key"] != "file:scripts/move.sh":
                    self.assertEqual(hashlib.sha256(e["text"].encode("utf-8")).hexdigest(), e["sha256"], v["name"])
                entries.append({"key": e["key"], "path": e["path"], "sha256": e.get("contract_sha256", e["sha256"]), "exec": e["exec"]})
            self.assertEqual(plan_source.digest_of_entries(entries), v["digest"], v["name"])


class ParseDraft(unittest.TestCase):
    """tests/vectors/parse-draft.json: the draft frame headers parsed by both parsers (the Go parser reads the same cases)."""

    def test_vectors(self):
        from aipb import plan_store
        with open(os.path.join(ROOT, "tests", "vectors", "parse-draft.json"), encoding="utf-8") as f:
            vectors = json.load(f)
        self.assertGreaterEqual(len(vectors), 2)
        for v in vectors:
            plan, errors = plan_format.parse(v["text"])
            self.assertEqual(errors, v["errors"], v["name"])
            if v["errors"]:
                self.assertIsNone(plan, v["name"])
                self.assertEqual(v["plan"], None, v["name"])
                self.assertEqual(v["fingerprints"], {}, v["name"])
                continue
            self.assertIsNotNone(plan, v["name"])
            self.assertEqual(json.loads(json.dumps(plan)), v["plan"], v["name"])
            self.assertEqual({str(s["num"]): plan_store.step_fp(s, "draft") for s in plan["steps"]}, v["fingerprints"], v["name"])


class DraftContract(unittest.TestCase):
    """tests/vectors/draft-contract.json: the frame text, its sha, the entry list digest and that a step edit keeps the
    digest while a frame edit changes it — the Go digest code reads the same cases."""

    def test_vectors(self):
        from aipb import plan_source
        with open(os.path.join(ROOT, "tests", "vectors", "draft-contract.json"), encoding="utf-8") as f:
            vectors = json.load(f)
        self.assertGreaterEqual(len(vectors), 4)
        by = {}
        for v in vectors:
            by[v["name"]] = v
            got = plan_source.contract_shas(v["concept"], v["includes"], plan_key=v["key"])
            self.assertIsNotNone(got, v["name"])
            masked, shas = got
            for k, text in v["frames"].items():
                self.assertEqual(masked.get(k), text, (v["name"], k))
            self.assertEqual(shas, v["shas"], v["name"])
            entries = []
            for e in v["files"]:
                # a plan-carrying entry takes its frame sha; any other entry keeps its raw sha
                sha = v["shas"][e["key"]] if e["key"] in v["shas"] else e["sha256"]
                entries.append({"key": e["key"], "path": e["path"], "sha256": sha, "exec": False})
            self.assertEqual(plan_source.digest_of_entries(entries), v["digest"], v["name"])
        self.assertEqual(by["draft-plan"]["digest"], by["draft-plan-step-edit"]["digest"])
        self.assertNotEqual(by["draft-plan"]["digest"], by["draft-plan-frame-edit"]["digest"])
        self.assertNotEqual(by["draft-plan"]["shas"]["plan"], by["draft-plan-frame-edit"]["shas"]["plan"])
        # the frame of an include inside the block only is masked: an edit inside it keeps the digest
        self.assertEqual(by["draft-concept-include"]["digest"], by["draft-include-inside-edit"]["digest"])
        self.assertEqual(by["draft-concept-include"]["shas"]["include:lib/steps.md"],
                         by["draft-include-inside-edit"]["shas"]["include:lib/steps.md"])
        # the same include inside the block and outside it: the outside lines are the frame, so its edit changes the digest
        self.assertNotEqual(by["draft-include-both-edit"]["digest"], by["draft-include-both"]["digest"])
        self.assertNotEqual(by["draft-include-both-edit"]["shas"]["include:lib/steps.md"],
                            by["draft-include-both"]["shas"]["include:lib/steps.md"])


class VariantsRounds(unittest.TestCase):
    """tests/vectors/variants-rounds.json: the round and attempt of a step derived from a run's events — the plugin's Go
    `roundAttemptOf` gives the same (mattermost-plugin/server/modes_test.go)."""

    def test_vectors(self):
        from aipb import plan_store
        with open(os.path.join(ROOT, "tests", "vectors", "variants-rounds.json"), encoding="utf-8") as f:
            vectors = json.load(f)
        self.assertGreaterEqual(len(vectors), 8)
        names = {v["name"] for v in vectors}
        self.assertTrue({"first-start", "fail-fix-new-round", "wait-new-attempt", "loop-pass-while", "recovery",
                         "take-keeps-the-attempt", "reagreement-dropped-old-attempt-not-reused", "reagreement-old-digest-other-fp-dropped",
                         "reagreement-carried-running", "reagreement-carried-wait-new-start",
                         "rollback-failed-attempt", "rollback-closed", "loop-fail-fix-then-pass", "recovery-old-digest-carried-fail-opens-second-round"} <= names, names)
        for v in vectors:
            plan, errors = plan_format.parse(v["text"])
            self.assertEqual(errors, [], v["name"])
            dropped = set(v["dropped"]) if isinstance(v.get("dropped"), list) else None
            got = plan_store.round_attempt(plan, v["events"], v["digest"], v["step"], dropped=dropped)
            self.assertEqual(got, v["state"], v["name"])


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


class AutorunSkeleton(unittest.TestCase):
    """tests/vectors/autorun-skeleton.json: a concept with its placeholders in place, a run text made from it, whether the run
    keeps the concept's structure (`ok`, plan_autorun.skeleton_problems) and whether the two skeletons are equal (`same`) — the
    plugin's Go code gives the same (mattermost-plugin/server/autorun_skeleton_test.go). The file is made by tools/gen-consent-vectors.py."""

    def test_vectors(self):
        from aipb import plan_autorun
        with open(os.path.join(ROOT, "tests", "vectors", "autorun-skeleton.json"), encoding="utf-8") as f:
            vectors = json.load(f)
        self.assertGreaterEqual(len(vectors), 20)
        self.assertTrue(any(v["ok"] for v in vectors) and any(not v["ok"] for v in vectors))
        self.assertEqual(len({v["name"] for v in vectors}), len(vectors))
        for v in vectors:
            base, errors = plan_format.parse(v["concept"])
            self.assertEqual(errors, [], v["name"])
            run, errors = plan_format.parse(v["run"])
            self.assertEqual(errors, [], v["name"])
            self.assertEqual(plan_autorun.skeleton_problems(v["concept"], run) == [], v["ok"], v["name"])
            same = json.dumps(plan_autorun.skeleton(base), sort_keys=True) == json.dumps(plan_autorun.skeleton(run), sort_keys=True)
            self.assertEqual(same, v["same"], v["name"])


class EveryVectorFileIsRunByBothLanguages(unittest.TestCase):
    """A vector file that only one language reads keeps nothing equal: each file of tests/vectors/ is named by a Python test and
    by a Go test."""

    def test_each_file_is_read_by_a_python_and_a_go_test(self):
        def sources(folder, ext, skip=()):
            out = []
            for name in sorted(os.listdir(folder)):
                if name.endswith(ext) and name not in skip:
                    with open(os.path.join(folder, name), encoding="utf-8") as f:
                        out.append(f.read())
            return "\n".join(out)
        py = sources(os.path.join(ROOT, "tests"), ".py")
        go = sources(os.path.join(ROOT, "mattermost-plugin", "server"), "_test.go")
        files = sorted(n for n in os.listdir(os.path.join(ROOT, "tests", "vectors")) if n.endswith(".json"))
        self.assertGreaterEqual(len(files), 18)
        for name in files:
            self.assertIn(name, py, "%s: no Python test reads it" % name)
            self.assertIn(name, go, "%s: no Go test reads it" % name)


class CardText(unittest.TestCase):
    """tests/vectors/card-text.json: confirmation cards drawn and pressed by ai-most's own functions (tools/gen-card-vector.py) — the
    plugin's Go code reads a pressed card against them (mattermost-plugin/server/card_vector_test.go). Here the tool checks its half:
    the title it asks ai-most to draw is the title on the card, and the hash is the one of the text as the presser saw it."""

    def test_vectors(self):
        import hashlib
        from aipb import plan_share
        with open(os.path.join(ROOT, "tests", "vectors", "card-text.json"), encoding="utf-8") as f:
            vectors = json.load(f)
        self.assertGreaterEqual(len(vectors), 8)
        for v in vectors:
            lines = v["block"] if isinstance(v.get("block"), list) else [v["block"]]
            spec, why = plan_share.spec(v["playbook"], {"latest": v["version"], "line": lines[0]}, {"goal": "g"}, "/plug/ai-playbooks/" + v["playbook"])
            self.assertEqual(why, "", v["name"])
            self.assertIn("**Confirm: %s**" % spec["do"], v["message"], v["name"])
            self.assertIn("**Confirm: %s**" % spec["do"], v["pressed"], v["name"])
            seen = v["message"].rstrip()  # the card before the press: no outcome line yet
            rows = seen.rstrip().split("\n")
            if len(rows) > 1 and rows[-1].startswith("_") and rows[-1].endswith("_"):
                seen = "\n".join(rows[:-1])
            self.assertEqual(hashlib.sha256(seen.strip().encode("utf-8")).hexdigest(), v["hash"], v["name"])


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
