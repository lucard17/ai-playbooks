#!/usr/bin/env python3
"""Mutation check for the Go plugin, the way tools/mutate.py does it for Python: each mutation breaks one guard and the
Go tests MUST fail with it.

  tools/mutate_go.py tools/go-mutations-plugin.json [--part i/n]

--part i/n runs the i-th of n parts of the list (every n-th mutation from the i-th): the nightly splits the list over jobs, each part
with its own baseline.

Same JSON as mutate.py ([{"file": "mattermost-plugin/server/api.go", "old", "new", "why"}], `old` found exactly once).
Go runs in the pinned Docker image of mattermost-plugin/build.sh (no Go on the host), on a COPY of the plugin folder in a
temp dir. The baseline must be green. Only `go test ./...` runs: the tests that need PostgreSQL skip without
AIPB_TEST_PG, so the SQL store is not covered by those; a mutation with `"pg": true` runs the SQL-store tests against a
throw-away PostgreSQL in Docker instead (the way mattermost-plugin/pgtest.sh does), and its baseline must be green too. Exit 1 if the baseline is red,
a pattern is not unique, or a mutation lives."""
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from mutation_select import take_part

repo = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
build = open(os.path.join(repo, "mattermost-plugin", "build.sh"), encoding="utf-8").read()
image = re.search(r"^IMAGE=(\S+)", build, re.M).group(1)
pg_image = os.environ.get("PG_IMAGE", "postgres:17-alpine")
cache = os.path.join(os.environ.get("XDG_CACHE_HOME") or os.path.expanduser("~/.cache"), "ai-playbooks-plugin")
root = tempfile.mkdtemp(prefix="aipb-mutate-go-")
shutil.copytree(os.path.join(repo, "mattermost-plugin"), os.path.join(root, "mattermost-plugin"),
                ignore=shutil.ignore_patterns("dist", ".bundle"))
shutil.copytree(os.path.join(repo, "tests", "vectors"), os.path.join(root, "tests", "vectors"))  # the shared vectors
shutil.copytree(os.path.join(repo, "tests", "samples"), os.path.join(root, "tests", "samples"))  # the end-to-end sample
shutil.copytree(os.path.join(repo, "docs", "examples"), os.path.join(root, "docs", "examples"))  # the example the end-to-end test runs
os.makedirs(os.path.join(cache, "go-build"), exist_ok=True)
os.makedirs(os.path.join(cache, "go-mod"), exist_ok=True)


NO_COMPILE = 77
TIMEOUT = 900  # seconds for one run of the tests


PG = {}  # the throw-away PostgreSQL: {"name": container, "dsn": connection string}


def start_pg() -> None:
    name = "aipb-mutate-pg-%d" % os.getpid()
    subprocess.run(["docker", "run", "-d", "--name", name, "-e", "POSTGRES_PASSWORD=test", "-e", "POSTGRES_DB=aipb", pg_image],
                   check=True, capture_output=True)
    PG["name"] = name
    for _ in range(60):
        if subprocess.run(["docker", "exec", name, "pg_isready", "-U", "postgres", "-d", "aipb"], capture_output=True).returncode == 0:
            break
        time.sleep(1)
    ip = subprocess.run(["docker", "inspect", "-f", "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}", name],
                        check=True, capture_output=True, text=True).stdout.strip()
    PG["dsn"] = "postgres://postgres:test@%s:5432/aipb?sslmode=disable" % ip


def stop_pg() -> None:
    if PG.get("name"):
        subprocess.run(["docker", "rm", "-f", PG["name"]], capture_output=True)


def go_test(pg: bool = False) -> str:
    """"green" · "red" (a test failed) · "nocompile" (the code or its tests do not build: a mutation that breaks the build proves
    nothing about a guard) · "timeout". `pg`: the tests of the SQL store, against the PostgreSQL."""
    run = "-run SQLStore " if pg else ""
    script = "go test -count=1 -run '^$' ./... >/dev/null 2>&1 || exit %d; go test -count=1 %s./..." % (NO_COMPILE, run)
    env = ["-e", "AIPB_TEST_PG=" + PG["dsn"]] if pg else []
    try:
        p = subprocess.run(
            ["docker", "run", "--rm", "--user", "%d:%d" % (os.getuid(), os.getgid()), "-v", root + "/mattermost-plugin:/repo/mattermost-plugin", "-v", root + "/tests/vectors:/repo/tests/vectors:ro", "-v", root + "/tests/samples:/repo/tests/samples:ro", "-v", root + "/docs/examples:/repo/docs/examples:ro",
             "-v", cache + ":/cache", "-w", "/repo/mattermost-plugin/server", "-e", "HOME=/tmp", "-e", "GOCACHE=/cache/go-build",
             "-e", "GOMODCACHE=/cache/go-mod", "-e", "CGO_ENABLED=0"] + env + [image, "sh", "-c", script],
            capture_output=True, text=True, timeout=TIMEOUT)
    except subprocess.TimeoutExpired:
        return "timeout"
    return "green" if p.returncode == 0 else "nocompile" if p.returncode == NO_COMPILE else "red"


def main() -> int:
    args = sys.argv[1:]
    part = ""
    if "--part" in args:
        k = args.index("--part")
        part = args[k + 1] if k + 1 < len(args) else ""
        del args[k:k + 2]
    muts = json.load(open(os.path.join(repo, args[0]) if not os.path.isabs(args[0]) else args[0]))
    muts = take_part(muts, part)
    try:
        base = go_test()
        if base != "green":
            print("BAD  the baseline is %s" % base)
            return 1
        if any(m.get("pg") for m in muts):
            start_pg()
            base = go_test(pg=True)
            if base != "green":
                print("BAD  the baseline against PostgreSQL is %s" % base)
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
                result = go_test(pg=bool(m.get("pg")))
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
        stop_pg()
        shutil.rmtree(root, ignore_errors=True)


sys.exit(main())
