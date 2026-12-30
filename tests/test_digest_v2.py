"""Digest v2 (playbook-mattermost, task 2.0): the agreement digest does not depend on the machine — the key's path is
from the repository root, the line ends and the executable bit are read as git reads them, and a file outside any
repository cannot be shared. The same vectors are run by the plugin's Go tests (tests/vectors/digest-v2.json)."""

import hashlib
import json
import os
import subprocess

from aipb import plan_format, plan_source
from aipb import plan_store as ps
from test_plan import PlanWorld, pb
from test_plan_blocks_run import CONCEPT, README, VALUES

ROOT = os.path.dirname(os.path.dirname(os.path.realpath(__file__)))
SCRIPT = "#!/bin/sh\necho move\n"


class Machine(PlanWorld):
    """Two clones of one repository at different paths."""

    def clone(self, name, crlf=False, mode=0o755):
        repo = os.path.join(self.tmp, name)
        subprocess.run(["git", "init", "-q", repo], check=True)
        d = os.path.join(repo, "work-plans", "move")
        nl = (lambda s: s.replace("\n", "\r\n")) if crlf else (lambda s: s)
        self.write(os.path.join(d, "plan.md"), nl(CONCEPT))
        script = os.path.join(d, "scripts", "move.sh")
        self.write(script, nl(SCRIPT))
        os.chmod(script, mode)
        case = os.path.join(d, "runs", "20261130-1900_app-to-b")
        self.write(os.path.join(case, "values.env"), nl("# concept: work-plans/move/plan.md\n" + VALUES))
        self.write(os.path.join(case, "README.md"), nl(README))
        return case

    def digest_of(self, case):
        src = plan_source.case_source(case)[0]
        return plan_source.digest(src, plan_source.files(src)), src

    def test_the_same_files_under_two_paths_digest_the_same(self):
        a, _ = self.digest_of(self.clone("host-a-checkout"))
        b, src = self.digest_of(self.clone("elsewhere/host-b-checkout"))
        self.assertEqual(a, b)
        self.assertNotIn(self.tmp, "".join("%s\t%s" % (k, plan_source.entry_path(src, k)) for k in plan_source.keys(src)))

    def test_line_ends_are_read_as_git_reads_them(self):
        a, _ = self.digest_of(self.clone("lf"))
        b, _ = self.digest_of(self.clone("crlf", crlf=True))
        self.assertEqual(a, b)

    def test_the_executable_bit_is_part_of_the_digest(self):
        a, _ = self.digest_of(self.clone("exec"))
        b, _ = self.digest_of(self.clone("plain", mode=0o644))
        self.assertNotEqual(a, b)

    def test_a_binary_file_keeps_its_bytes(self):
        case = self.clone("bin")
        p = os.path.join(os.path.dirname(os.path.dirname(case)), "scripts", "blob.bin")
        data = b"\x00a\r\nb\r\n"
        with open(p, "wb") as f:
            f.write(data)
        src = plan_source.case_source(case)[0]
        self.assertEqual(plan_source.files(src)["concept-file:scripts/blob.bin"].split("\t")[0], hashlib.sha256(data).hexdigest())

    def test_a_snapshot_hashes_what_the_streamed_hash_does(self):
        case = self.clone("snap")
        bin_path = os.path.join(os.path.dirname(os.path.dirname(case)), "scripts", "blob.bin")
        with open(bin_path, "wb") as f:
            f.write(b"\x00a\r\nb\r\n")
        src = plan_source.case_source(case)[0]
        blobs, xbits = plan_source.snapshot(src)
        self.assertEqual(plan_source.files_of(src, blobs, xbits), plan_source.files(src))
        self.assertTrue(xbits["concept-file:scripts/move.sh"])
        self.assertTrue(plan_source.files(src)["concept-file:scripts/move.sh"].endswith("\tx"))
        self.assertEqual(blobs["concept-file:scripts/blob.bin"], b"\x00a\r\nb\r\n")  # a binary file keeps its bytes
        self.assertEqual(plan_source.git_bytes(b"a\r\nb\r\n"), b"a\nb\n")
        self.assertEqual(plan_source.git_bytes(b"\x00a\r\n"), b"\x00a\r\n")

    def test_a_crlf_cut_by_a_chunk_edge_is_read_whole(self):
        data = b"a" * (plan_source.CHUNK - 1) + b"\r\nb\r\n" + b"c" * 10
        p = os.path.join(self.tmp, "big.txt")
        with open(p, "wb") as f:
            f.write(data)
        want = hashlib.sha256(plan_source.git_bytes(data)).hexdigest()
        self.assertEqual(plan_source.files({"file:big": p})["file:big"].split("\t")[0], want)

    def test_a_v1_agreement_reads_as_not_agreed(self):
        case = self.clone("old")
        self.assertEqual(pb("new", "--case", case)[0], 0)
        src = plan_source.case_source(case)[0]
        shas = plan_source.files(src)
        v1 = plan_format.sha("".join(
            ("%s\t%s\n" % (k, shas[k])) if k.startswith(plan_source.BYTE_KEYS) else "%s\t%s\t%s\n" % (k, src[k], shas[k])
            for k in plan_source.keys(src)))
        self.assertEqual(plan_source.v1_digest(src, shas), v1)  # the formula of the version that agreed it
        ps.append("app-to-b", {"ev": "approve", "by": "alice", "via": "terminal", "sha": v1})
        self.assertFalse(ps.fold(ps.read("app-to-b")[1], ps.journal("app-to-b"), ps.digest("app-to-b", ""))["current"])

    def test_a_v1_agreement_is_called_by_its_name_not_a_change(self):
        from aipb import plan
        case = self.clone("old")
        self.assertEqual(pb("new", "--case", case)[0], 0)
        src = plan_source.case_source(case)[0]
        shas = plan_source.files(src)
        v1 = plan_source.v1_digest(src, shas)
        ps.append("app-to-b", {"ev": "approve", "by": "alice", "via": "terminal", "sha": v1})
        st = plan.load("app-to-b")[3]
        self.assertIn("agreed under digest v1: agree again", plan._agreement_line(st))
        self.assertNotIn("changed after the agreement", plan._agreement_line(st))
        # a file edited since is a change, as ever
        with open(src["values"], "a") as f:
            f.write("# edited\n")
        line = plan._agreement_line(plan.load("app-to-b")[3])
        self.assertIn("after the agreement of", line)
        self.assertNotIn("digest v1", line)
        # a plain playbook: the v1 digest was the hash of the text
        ps.append("delivery", {"ev": "approve", "by": "alice", "via": "terminal", "sha": plan_format.sha(ps.read("delivery")[0])})
        self.assertIn("agreed under digest v1: agree again", plan._agreement_line(plan.load("delivery")[3]))
        ps.write("delivery", ps.read("delivery")[0] + "\nmore\n")
        self.assertIn("changed after the agreement", plan._agreement_line(plan.load("delivery")[3]))

    def test_a_file_outside_a_repository_is_named_for_a_shared_playbook(self):
        src = {"concept": "/nowhere/c.md", "values": os.path.join(self.tmp, "no-repo", "v.env")}
        self.assertEqual(plan_source.outside_repo(src), ["concept", "values"])
        case = self.clone("inside")
        self.assertEqual(plan_source.outside_repo(plan_source.case_source(case)[0]), [])

    def test_a_playbook_of_only_plan_md_digests_its_text(self):
        text = ps.read("delivery")[0]
        want = plan_source.digest_of_entries([{"key": "plan", "path": "plan.md", "sha256": hashlib.sha256(text.encode()).hexdigest()}])
        self.assertEqual(ps.digest("delivery", text), want)
        self.assertNotEqual(want, plan_format.sha("digest v2\n"))  # an empty file list is not what such a playbook is
        ps.write("delivery", text.replace("CI green", "CI red", 1))
        self.assertNotEqual(ps.digest("delivery", ps.read("delivery")[0]), want)

    def test_a_crlf_plan_md_digests_as_git_reads_it(self):
        ps.write("crlf", "# Playbook: t\r\nGoal: g\r\n")
        self.assertEqual(ps.digest("crlf", ps.read("crlf")[0]), plan_source.digest_of_entries(
            [{"key": "plan", "path": "plan.md", "sha256": hashlib.sha256(b"# Playbook: t\nGoal: g\n").hexdigest()}]))

    def test_a_local_playbook_outside_a_repository_still_works(self):
        c, v = os.path.join(self.tmp, "p", "c.md"), os.path.join(self.tmp, "p", "v.env")
        self.write(c, CONCEPT)
        self.write(v, VALUES)
        self.assertEqual(pb("new", "loose", "--concept", c, "--values", v)[0], 0)
        self.assertEqual(len(ps.digest("loose", "")), 64)


class Vectors(PlanWorld):
    def test_a_flexible_playbook_digests_the_contract_not_the_bytes(self):
        import os
        concept = """# Playbook: flex move
Goal: the app moves
Mode: flexible

## Proposal
**Why.** a
**What changes.** b
**What does not change.** c
**Risks.** d
**Rollback.** e

```playbook
step 0100-a
  who:     builder
  say:     Does the work
  note    a note
    with a second line
  do      work
  ensure  `x` exits 0
  else    stop
```
"""
        path = os.path.join(self.tmp, "concept.md")
        self.write(path, concept)
        src = {"concept": path}
        def dig():
            return plan_source.digest(src, plan_source.files(src))
        d0 = dig()
        self.write(path, concept.replace("Does the work", "Does another work").replace("a note", "another note"))
        self.assertEqual(dig(), d0)
        self.write(path, concept.replace("do      work", "do      other work"))
        self.assertNotEqual(dig(), d0)

    def test_the_digest_vectors(self):
        with open(os.path.join(ROOT, "tests", "vectors", "digest-v2.json"), encoding="utf-8") as f:
            vectors = json.load(f)
        self.assertGreaterEqual(len(vectors), 4)
        for v in vectors:
            self.assertEqual(plan_source.digest_of_entries(v["entries"]), v["digest"], v["name"])
            concept = next((e for e in v["entries"] if e["key"] == "concept"), {})
            listed = [plan_source.INCLUDE + os.path.normpath(r) for r in plan_source.INCLUDE_LINE.findall(concept.get("text", ""))]
            given = [e["key"] for e in v["entries"] if e["key"].startswith(plan_source.INCLUDE)]
            self.assertEqual(listed, given, v["name"] + ": the includes go in the order of the concept's directives")
            for e in v["entries"]:  # the stored sha is of the bytes the tool sends
                if "text" in e:
                    self.assertEqual(hashlib.sha256(plan_source.git_bytes(e["text"].encode("utf-8"))).hexdigest(),
                                     e["sha256"], v["name"])


if __name__ == "__main__":
    import unittest
    unittest.main()
