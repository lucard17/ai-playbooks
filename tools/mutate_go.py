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
os.makedirs(os.path.join(cache, "go-build"), exist_ok=True)
os.makedirs(os.path.join(cache, "go-mod"), exist_ok=True)


def go_test() -> bool:
    p = subprocess.run(
        ["docker", "run", "--rm", "--user", "%d:%d" % (os.getuid(), os.getgid()), "-v", root + "/mattermost-plugin:/src",
         "-v", cache + ":/cache", "-w", "/src/server", "-e", "HOME=/tmp", "-e", "GOCACHE=/cache/go-build",
         "-e", "GOMODCACHE=/cache/go-mod", "-e", "CGO_ENABLED=0", image, "go", "test", "-count=1", "./..."],
        capture_output=True, text=True)
    return p.returncode == 0


def main() -> int:
    muts = json.load(open(os.path.join(repo, sys.argv[1]) if not os.path.isabs(sys.argv[1]) else sys.argv[1]))
    try:
        if not go_test():
            print("BAD  the baseline is red")
            return 1
        live = bad = 0
        for m in muts:
            path = os.path.join(root, m["file"].replace("mattermost-plugin/", "mattermost-plugin/", 1))
            src = open(path, encoding="utf-8").read()
            if src.count(m["old"]) != 1:
                print("BAD  %s: pattern found %d times" % (m["why"], src.count(m["old"])))
                bad += 1
                continue
            open(path, "w", encoding="utf-8").write(src.replace(m["old"], m["new"]))
            try:
                killed = not go_test()
            finally:
                open(path, "w", encoding="utf-8").write(src)
            print("%s %s" % ("KILL" if killed else "LIVE", m["why"]), flush=True)
            live += 0 if killed else 1
        return 1 if live or bad else 0
    finally:
        shutil.rmtree(root, ignore_errors=True)


sys.exit(main())
