#!/usr/bin/env python3
"""Mutation check for the web part of the plugin, the way tools/mutate_go.py does it for Go: each mutation breaks one guard
or helper of mattermost-plugin/webapp/main.js and the Node tests MUST fail with it.

  tools/mutate_js.py tools/js-mutations-plugin.json

Same JSON as mutate.py ({"file": "mattermost-plugin/webapp/main.js", "old", "new", "why"}, `old` found exactly once). Node runs
in the pinned Docker image of mattermost-plugin/jstest.sh (no Node on the host) on a COPY of the plugin folder. A mutant that
does not parse is BAD, not a kill. Exit 1 if the baseline is red, a pattern is not unique, or a mutation lives."""
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile

repo = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
image = re.search(r"^IMAGE=(\S+)", open(os.path.join(repo, "mattermost-plugin", "jstest.sh"), encoding="utf-8").read(), re.M).group(1)
root = tempfile.mkdtemp(prefix="aipb-mutate-js-")
shutil.copytree(os.path.join(repo, "mattermost-plugin"), os.path.join(root, "mattermost-plugin"),
                ignore=shutil.ignore_patterns("dist", ".bundle", "server"))
NO_PARSE = 77
TIMEOUT = 300


def node_test() -> str:
    script = "node --check webapp/main.js || exit %d; node --test 'webapp-test/*.test.js' >/dev/null 2>&1" % NO_PARSE
    try:
        p = subprocess.run(["docker", "run", "--rm", "--user", "%d:%d" % (os.getuid(), os.getgid()), "-v", root + "/mattermost-plugin:/plugin:ro",
                            "-w", "/plugin", "--network", "none", image, "sh", "-c", script], capture_output=True, text=True, timeout=TIMEOUT)
    except subprocess.TimeoutExpired:
        return "timeout"
    return "green" if p.returncode == 0 else "noparse" if p.returncode == NO_PARSE else "red"


def main() -> int:
    muts = json.load(open(os.path.join(repo, sys.argv[1]) if not os.path.isabs(sys.argv[1]) else sys.argv[1]))
    try:
        base = node_test()
        if base != "green":
            print("BAD  the baseline is %s" % base)
            return 1
        bad = live = 0
        for m in muts:
            rel = os.path.normpath(m["file"])
            if os.path.isabs(rel) or rel.startswith("..") or not rel.startswith("mattermost-plugin" + os.sep):
                print("BAD  %s: the file must be a relative path inside mattermost-plugin/" % m["file"])
                bad += 1
                continue
            path = os.path.join(root, rel)
            src = open(path, encoding="utf-8").read()
            if src.count(m["old"]) != 1:
                print("BAD  %s: pattern found %d times" % (m["why"], src.count(m["old"])))
                bad += 1
                continue
            open(path, "w", encoding="utf-8").write(src.replace(m["old"], m["new"], 1))
            try:
                result = node_test()
            finally:
                open(path, "w", encoding="utf-8").write(src)
            if result in ("noparse", "timeout"):
                print("BAD  %s: the mutant %s, so no test killed it" % (m["why"], "does not parse" if result == "noparse" else "timed out"))
                bad += 1
            else:
                print("%s %s" % ("KILL" if result == "red" else "LIVE", m["why"]), flush=True)
                live += 0 if result == "red" else 1
        return 1 if live or bad else 0
    finally:
        shutil.rmtree(root, ignore_errors=True)


sys.exit(main())
