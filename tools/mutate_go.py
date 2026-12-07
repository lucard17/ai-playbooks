#!/usr/bin/env python3
"""Mutation check for the Go plugin, the way tools/mutate.py does it for Python: each mutation breaks one guard and the
Go tests MUST fail with it.

  tools/mutate_go.py tools/go-mutations-plugin.json

Same JSON as mutate.py ([{"file": "mattermost-plugin/server/api.go", "old", "new", "why"}], `old` found exactly once).
Go runs in the pinned Docker image of mattermost-plugin/build.sh (no Go on the host), on a COPY of the plugin folder in a
temp dir. The baseline must be green. Only `go test ./...` runs: the tests that need PostgreSQL skip without
AIPB_TEST_PG, so the SQL store is not covered here (mattermost-plugin/pgtest.sh runs it). Exit 1 if the baseline is red,
a pattern is not unique, or a mutation lives."""
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile

repo = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
build = open(os.path.join(repo, "mattermost-plugin", "build.sh"), encoding="utf-8").read()
image = re.search(r"^IMAGE=(\S+)", build, re.M).group(1)
cache = os.path.join(os.environ.get("XDG_CACHE_HOME") or os.path.expanduser("~/.cache"), "ai-playbooks-plugin")
root = tempfile.mkdtemp(prefix="aipb-mutate-go-")
shutil.copytree(os.path.join(repo, "mattermost-plugin"), os.path.join(root, "mattermost-plugin"),
                ignore=shutil.ignore_patterns("dist", ".bundle"))
shutil.copytree(os.path.join(repo, "tests", "vectors"), os.path.join(root, "tests", "vectors"))  # the shared vectors
os.makedirs(os.path.join(cache, "go-build"), exist_ok=True)
os.makedirs(os.path.join(cache, "go-mod"), exist_ok=True)


NO_COMPILE = 77
TIMEOUT = 900  # seconds for one run of the tests


def go_test() -> str:
    """"green" · "red" (a test failed) · "nocompile" (the code or its tests do not build: a mutation that breaks the build proves
    nothing about a guard) · "timeout"."""
    script = "go test -count=1 -run '^$' ./... >/dev/null 2>&1 || exit %d; go test -count=1 ./..." % NO_COMPILE
    try:
        p = subprocess.run(
            ["docker", "run", "--rm", "--user", "%d:%d" % (os.getuid(), os.getgid()), "-v", root + "/mattermost-plugin:/repo/mattermost-plugin", "-v", root + "/tests/vectors:/repo/tests/vectors:ro",
             "-v", cache + ":/cache", "-w", "/repo/mattermost-plugin/server", "-e", "HOME=/tmp", "-e", "GOCACHE=/cache/go-build",
             "-e", "GOMODCACHE=/cache/go-mod", "-e", "CGO_ENABLED=0", image, "sh", "-c", script],
            capture_output=True, text=True, timeout=TIMEOUT)
    except subprocess.TimeoutExpired:
        return "timeout"
    return "green" if p.returncode == 0 else "nocompile" if p.returncode == NO_COMPILE else "red"


def main() -> int:
    muts = json.load(open(os.path.join(repo, sys.argv[1]) if not os.path.isabs(sys.argv[1]) else sys.argv[1]))
    try:
        base = go_test()
        if base != "green":
            print("BAD  the baseline is %s" % base)
            return 1
        live = bad = 0
        for m in muts:
            rel = os.path.normpath(m["file"])
            if os.path.isabs(rel) or rel.startswith("..") or not rel.startswith("mattermost-plugin" + os.sep):
                print("BAD  %s: the file must be a relative path inside mattermost-plugin/ (the real tree is never touched)" % m["file"])
                bad += 1
                continue
            path = os.path.join(root, rel)  # a path in the COPY
            src = open(path, encoding="utf-8").read()
            if src.count(m["old"]) != 1:
                print("BAD  %s: pattern found %d times" % (m["why"], src.count(m["old"])))
                bad += 1
                continue
            mutated = src.replace(m["old"], m["new"], 1)
            if mutated == src:
                print("BAD  %s: the mutation changes nothing" % m["why"])
                bad += 1
                continue
            open(path, "w", encoding="utf-8").write(mutated)
            try:
                result = go_test()
            finally:
                open(path, "w", encoding="utf-8").write(src)
            if result == "nocompile":
                print("BAD  %s: the mutant does not compile, so no test killed it" % m["why"], flush=True)
                bad += 1
            elif result == "timeout":
                print("BAD  %s: the tests timed out" % m["why"], flush=True)
                bad += 1
            else:
                print("%s %s" % ("KILL" if result == "red" else "LIVE", m["why"]), flush=True)
                live += 0 if result == "red" else 1
        return 1 if live or bad else 0
    finally:
        shutil.rmtree(root, ignore_errors=True)


sys.exit(main())
