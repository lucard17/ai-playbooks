#!/usr/bin/env python3
"""Mutation check: each mutation breaks one guard; the tests MUST fail with it.

  tools/mutate.py <mutations.json> [-p <test file pattern>] [--jobs N]

JSON: [{"file": "src/...", "old": "...", "new": "...", "why": "..."}]. The suite is first run unmutated and must be green —
otherwise every mutation would look killed. Exit 1 if the baseline is red, a pattern is not unique, a mutant does not compile (.py) or equals the original, or a mutation lives.

Mutations are applied to a COPY of src/, tests/, tools/ and the version files in a temp dir, never to the checkout: live sessions may run `bin/aipb`
from this checkout (2026-11-28: a restart ran on a mutated restart.py while this tool was running in place).

--jobs N (or AIPB_MUTATE_JOBS; the flag wins; default 1 = one mutation after another): N workers, each with ITS OWN copy of the tree
(a mutation edits a file in place), at most N unittest processes at a time. The KILL/LIVE/BAD lines come out in the order of the list
whatever finishes first, and the exit code is the same as with one job. The copies are removed after every worker is done and its
unittest process is gone (also on Ctrl-C) — never from under a live process. Memory is the caller's to cap (systemd-run)."""
import argparse, json, os, shutil, signal, subprocess, sys, tempfile, threading

COPY_DIRS = ("src", "tests", "tools", ".claude-plugin", "bin", "hooks", "skills", "contrib")   # test_version reads the release files from the repo root — the copy must carry them
# The texts `tests/test_terms.py` reads in the real repository (tools/terms_guard.py): the copy carries them, so the real scan runs in a mutation run too.
COPY_FILES = ("README.md", "CLAUDE.md", "docs/glossary.md", "mattermost-plugin/plugin.json", "mattermost-plugin/manual-check.md",
              "mattermost-plugin/webapp/main.js")
COPY_GLOBS = (("mattermost-plugin/server", ".go"),)   # the Go sources, no build output, no node modules


def make_copy(repo):
    root = tempfile.mkdtemp(prefix="aipb-mutate-")
    for d in COPY_DIRS:
        if os.path.isdir(os.path.join(repo, d)) or d in ("src", "tests", "tools", ".claude-plugin"):  # the extra directories only where the repository has them
            shutil.copytree(os.path.join(repo, d), os.path.join(root, d), ignore=shutil.ignore_patterns("__pycache__"))
    shutil.copy2(os.path.join(repo, "pyproject.toml"), os.path.join(root, "pyproject.toml"))
    for rel in COPY_FILES:
        if not os.path.isfile(os.path.join(repo, rel)):
            continue
        os.makedirs(os.path.dirname(os.path.join(root, rel)), exist_ok=True)
        shutil.copy2(os.path.join(repo, rel), os.path.join(root, rel))
    for d, suffix in COPY_GLOBS:
        if not os.path.isdir(os.path.join(repo, d)):
            continue
        os.makedirs(os.path.join(root, d), exist_ok=True)
        for n in os.listdir(os.path.join(repo, d)):
            if n.endswith(suffix) and os.path.isfile(os.path.join(repo, d, n)):
                shutil.copy2(os.path.join(repo, d, n), os.path.join(root, d, n))
    return root


def kill_group(p):
    """Kill the unittest process and everything it started (its own session), if it still runs."""
    try:
        os.killpg(p.pid, signal.SIGKILL)
    except (ProcessLookupError, PermissionError):
        pass


class Runner:
    """Runs the unittest suite in a tree; remembers live children so an interrupt can stop them before the tree goes."""

    def __init__(self, patterns):
        self.patterns = patterns
        self.live = set()
        self.lock = threading.Lock()
        self.stopping = False

    def run(self, root):
        env = dict(os.environ, PYTHONPATH=os.path.join(root, "src"), PYTHONDONTWRITEBYTECODE="1")
        r = None
        for pat in self.patterns:   # the first pattern that is red answers; the rest would only add the same verdict
            p = subprocess.Popen([sys.executable, "-m", "unittest", "discover", "-s", "tests", "-t", "tests", "-p", pat],
                                 cwd=root, env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True,
                                 start_new_session=True)   # own process group: what the tests spawn dies with them
            with self.lock:
                if self.stopping:
                    kill_group(p)
                self.live.add(p)
            try:
                out, err = p.communicate(timeout=900)
            except subprocess.TimeoutExpired:
                kill_group(p)
                out, err = p.communicate()
                return subprocess.CompletedProcess(p.args, 1, out, err + "\ntimeout")
            finally:
                kill_group(p)   # an interrupt while waiting leaves it running — never remove a tree from under it
                with self.lock:
                    self.live.discard(p)
            r = subprocess.CompletedProcess(p.args, p.returncode, out, err)
            if r.returncode != 0:
                return r
        return r

    def stop(self):
        with self.lock:
            self.stopping = True
            live = list(self.live)
        for p in live:
            kill_group(p)


def read(path):
    with open(path) as f:
        return f.read()


def write(path, text):
    with open(path, "w") as f:
        f.write(text)


def describe(m, i):
    return (m.get("why") or m.get("file") or "mutation %d" % i) if isinstance(m, dict) else "mutation %d" % i


def check_one(runner, root, m):
    """(line, bad) for one mutation in the tree `root`."""
    path = os.path.join(root, m["file"])
    src = read(path)
    if src.count(m["old"]) != 1:
        return "BAD  %s: pattern found %d times" % (m["why"], src.count(m["old"])), 1
    mutated = src.replace(m["old"], m["new"])
    if mutated == src:
        return "BAD  %s: the mutant is the original text" % m["why"], 1
    if path.endswith(".py"):
        try:
            compile(mutated, path, "exec")
        except SyntaxError:   # every test would be red on import: the "kill" proves nothing
            return "BAD  %s: the mutant does not compile, so no test killed it" % m["why"], 1
    write(path, mutated)
    try:
        r = runner.run(root)
    finally:
        write(path, src)
    killed = r.returncode != 0
    return "%s %s" % ("KILL" if killed else "LIVE", m["why"]), int(not killed)


def run_all(runner, roots, muts, out):
    """Spread muts over the trees (one worker per tree); print lines in list order; return the count of bad ones."""
    results, state = {}, {"next": 0, "taken": 0, "bad": 0}
    lock = threading.Lock()

    def flush():   # caller holds the lock
        while state["next"] in results:
            line, bad = results.pop(state["next"])
            out.write(line + "\n")
            out.flush()
            state["bad"] += bad
            state["next"] += 1

    def worker(root):
        while not runner.stopping:
            with lock:
                i = state["taken"]
                if i >= len(muts):
                    return
                state["taken"] += 1
            try:
                res = check_one(runner, root, muts[i])
            except Exception as e:   # a thread that dies silently would leave flush() waiting for its line for ever
                res = ("BAD  %s: %s: %s" % (describe(muts[i], i), type(e).__name__, e), 1)
            if runner.stopping:
                return   # stopped by Ctrl-C: the verdict of a killed run is no verdict
            with lock:
                results[i] = res
                flush()

    threads = [threading.Thread(target=worker, args=(r,)) for r in roots]
    try:
        for t in threads:
            t.start()
        for t in threads:
            while t.is_alive():
                t.join(0.2)   # a timed join keeps Ctrl-C deliverable
    except BaseException:
        runner.stop()
        raise
    finally:
        for t in threads:
            t.join()   # no tree goes before its worker, and no worker is left with a live unittest
    return state["bad"]


def main(argv=None, repo=None, out=None):
    repo = repo or os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
    out = out or sys.stdout
    ap = argparse.ArgumentParser(prog="mutate.py", description=__doc__.splitlines()[0])
    ap.add_argument("mutations")
    ap.add_argument("-p", dest="pattern", default="test*.py")
    env_jobs = os.environ.get("AIPB_MUTATE_JOBS") or "1"
    if not env_jobs.isdigit():
        ap.error("AIPB_MUTATE_JOBS must be a whole number, got %r" % env_jobs)
    ap.add_argument("--jobs", type=int, default=int(env_jobs))
    a = ap.parse_args(argv)
    if a.jobs < 1:
        ap.error("--jobs must be at least 1")
    # a comma separates several discover patterns: the guards of one list may live in several feature's test files
    runner = Runner(a.pattern.split(","))
    muts = json.loads(read(os.path.join(repo, a.mutations) if not os.path.isabs(a.mutations) and not os.path.exists(a.mutations)
                           else a.mutations))
    roots = []
    try:
        for _ in range(max(1, min(a.jobs, len(muts)))):
            roots.append(make_copy(repo))
        base = runner.run(roots[0])
        if base.returncode != 0:
            out.write("baseline is red (%s) — fix the tests first:\n%s\n" % (a.pattern, base.stderr[-2000:]))
            return 1
        bad = run_all(runner, roots, muts, out)
    finally:
        runner.stop()   # nothing may run in a tree about to go
        for r in roots:
            shutil.rmtree(r, True)
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main())
