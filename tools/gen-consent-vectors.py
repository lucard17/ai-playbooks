#!/usr/bin/env python3
"""Make the vectors of the consent rules that the CLI (Python) and the plugin (Go) both keep: the autorun skeleton
(tests/vectors/autorun-skeleton.json) and the added cases of plan-parse.json (the `Approvers:` line) and digest-v2.json.
The expected values come from the Python side; the Go tests read the same files. Cases already in plan-parse.json and
digest-v2.json keep their place and are not rewritten. Run from anywhere: `python3 tools/gen-consent-vectors.py`."""
import hashlib
import json
import os
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.realpath(__file__)))
sys.path.insert(0, os.path.join(ROOT, "src"))
from aipb import plan_autorun, plan_format, plan_source, plan_store  # noqa: E402

V = os.path.join(ROOT, "tests", "vectors")
HOST = "$" + "{HOST}"  # the placeholder of a concept, before a request's values are put in

PROPOSAL = "## Proposal\n**Why.** y\n**What changes.** w\n**What does not change.** n\n**Risks.** r\n**Rollback.** b\n"

BASE_STEPS = [
    "step 0100-drain\n  who:     builder\n  say:     drains @H\n  do       on @H: drain\n  ensure   no requests on @H\n  else     stop",
    "step 0200-copy\n  who:     ops\n  after:   0100-drain\n  within:  2h\n  say:     copies the data\n  do       copy to @H\n  ensure   diff is empty\n  else     fix 1: retry",
    "step 0300-switch confirm\n  who:     ops\n  after:   0100-drain, 0200-copy\n  say:     switches\n  do       switch to @H\n  ensure   @H answers\n  else     rollback",
]
BASE_STEPS = [s.replace("@H", HOST) for s in BASE_STEPS]


def concept(head="", steps=None, autorun=True):
    """A concept with its placeholders unexpanded, as the plugin and the tool read it before a request's values are put in."""
    steps = steps or BASE_STEPS
    block = ("autorun:\n  by:     devops\n  values: HOST in (host-a, host-b)\n  limit:  2 per 1d\n  term:   7d\n\n") if autorun else ""
    return ("# Playbook: move\nGoal: the app runs on " + HOST + "\nCurator: ops-curator\nActors: builder=chat, ops=auto\n" + head
            + "\n" + block + PROPOSAL + "\n```playbook\n" + "\n\n".join(steps) + "\n```\n")


def run_of(text, host="host-b"):
    return text.replace(HOST, host)


def dumps(plan):
    return json.dumps(plan_autorun.skeleton(plan), sort_keys=True)


def skeleton_cases():
    base = concept()
    cases = []

    def add(name, run_text, base_text=None):
        base_text = base_text or base
        bp, be = plan_format.parse(base_text)
        assert bp is not None, (name, be)
        rp, re_ = plan_format.parse(run_text)
        assert rp is not None, (name, re_)
        problems = plan_autorun.skeleton_problems(base_text, rp)
        cases.append({"name": name, "concept": base_text, "run": run_text, "ok": not problems, "same": dumps(bp) == dumps(rp)})

    def steps_run(steps, head=""):
        return run_of(concept(head, steps))

    s = list(BASE_STEPS)
    r = run_of(base)
    add("run-is-the-concept-with-values", r)
    add("the-other-allowed-value", run_of(base, "host-a"))
    add("a-value-with-unicode-and-spaces", run_of(base, "хост ä 1"))
    add("no-autorun-block-in-the-run", run_of(concept(autorun=False)))
    add("comments-and-blank-lines-between-steps", r.replace("\n\nstep 0200", "\n\n\n\nstep 0200").replace("Goal:", "<!-- a comment -->\n\nGoal:"))
    add("trailing-spaces-on-lines", r.replace("who:     ops\n", "who:     ops   \n"))
    add("do-line-changed", r.replace("do       switch to host-b", "do       something else entirely"))
    add("say-line-changed", r.replace("say:     switches", "say:     перекидывает"))
    add("ensure-changed", r.replace("ensure   diff is empty", "ensure   diff is not empty"))
    add("step-removed-last", steps_run(s[:2]))
    add("step-removed-first", steps_run(s[1:]))
    add("step-added", steps_run(s + ["step 0400-extra\n  who:     ops\n  say:     extra\n  do       x\n  ensure   x\n  else     stop"]))
    add("steps-reordered", steps_run([s[1], s[0], s[2]]))
    add("step-id-changed", steps_run([s[0].replace("0100-drain", "0150-drain"), s[1], s[2]]))
    add("who-changed", steps_run([s[0], s[1].replace("who:     ops", "who:     builder"), s[2]]))
    add("who-changed-to-unicode", steps_run([s[0], s[1].replace("who:     ops", "who:     оператор"), s[2]]))
    add("after-changed", steps_run([s[0], s[1].replace("after:   0100-drain", "after:   0100-drain, 0300-switch"), s[2]]))
    add("after-dropped", steps_run([s[0], s[1], s[2].replace("after:   0100-drain, 0200-copy", "after:   0200-copy")]))
    add("within-changed", steps_run([s[0], s[1].replace("within:  2h", "within:  3h"), s[2]]))
    add("within-dropped", steps_run([s[0], s[1].replace("  within:  2h\n", "\n"), s[2]]))
    add("confirm-dropped", steps_run([s[0], s[1], s[2].replace("0300-switch confirm", "0300-switch")]))
    add("confirm-added", steps_run([s[0].replace("0100-drain", "0100-drain confirm"), s[1], s[2]]))
    add("else-changed", steps_run([s[0].replace("else     stop", "else     rollback"), s[1], s[2]]))
    add("else-fix-count-changed", steps_run([s[0], s[1].replace("fix 1: retry", "fix 2: retry"), s[2]]))
    add("else-fix-text-changed", steps_run([s[0], s[1].replace("fix 1: retry", "fix 1: try again"), s[2]]))
    add("curator-changed", r.replace("Curator: ops-curator", "Curator: other-curator"))
    add("curator-dropped", r.replace("Curator: ops-curator\n", ""))
    add("actor-mode-changed", r.replace("ops=auto", "ops=chat"))
    add("actor-added", r.replace("ops=auto", "ops=auto, qa=auto"))
    add("goal-changed", r.replace("the app runs on host-b", "something else"))
    add("title-changed", r.replace("# Playbook: move", "# Playbook: another"))
    add("go-header-added", steps_run(s, "Go: none\n"))
    add("go-header-in-both", steps_run(s, "Go: none\n"), concept("Go: none\n"))
    add("lock-header-added", steps_run(s, "Lock: db-move\n"))
    add("night-header-added", steps_run(s, "Night: go\n"))
    add("go-within-added", steps_run(s, "Go within: 2h\n"))
    add("agree-within-added", steps_run(s, "Agree within: 1d\n"))
    add("approvers-added", steps_run(s, "Approvers: alice\n"))
    add("approvers-in-both", steps_run(s, "Approvers: alice, bob\n"), concept("Approvers: alice, bob\n"))
    add("approvers-order-changed", steps_run(s, "Approvers: bob, alice\n"), concept("Approvers: alice, bob\n"))
    add("approvers-duplicates-collapse", steps_run(s, "Approvers: alice, bob, alice\n"), concept("Approvers: alice, bob\n"))
    add("tags-line-added", steps_run(s, "tags: incident, web\n"))
    add("tags-line-changed", steps_run(s, "tags: web\n"), concept("tags: incident, web\n"))
    add("term-line-changed-in-the-block", r.replace("term:   7d", "term:   1d"))
    add("autorun-limit-changed", r.replace("limit:  2 per 1d", "limit:  9 per 1d"))
    add("channel-line-added", steps_run(s, "Channel: ops-room\n"))
    return cases


def when_cases():
    """A step with `when:` may be absent from the run whole; any other absence is out of bounds."""
    w = "step 0100-a\n  who:     builder\n  say:     a\n  when:    GO=yes\n  do       x\n  ensure   x\n  else     stop"
    b = "step 0200-b\n  who:     builder\n  say:     b\n  do       y\n  ensure   y\n  else     stop"
    c = "step 0300-c\n  who:     builder\n  after:   0100-a\n  say:     c\n  do       z\n  ensure   z\n  else     stop"
    base = concept("", [w, b, c], autorun=False)
    bp, _ = plan_format.parse(base)
    out = []

    def add(name, steps):
        text = concept("", steps, autorun=False)
        rp, errs = plan_format.parse(text)
        assert rp is not None, (name, errs)
        problems = plan_autorun.skeleton_problems(base, rp)
        out.append({"name": name, "concept": base, "run": text, "ok": not problems, "same": dumps(bp) == dumps(rp)})

    nc = c.replace("  after:   0100-a\n", "")
    add("when-step-kept-without-its-when-line", [w.replace("  when:    GO=yes\n", ""), b, c])
    add("when-step-gone-whole", [b, nc])
    add("when-step-gone-and-after-still-names-it", [b, c])
    add("when-step-gone-and-another-step-gone-too", [nc])
    add("when-step-gone-and-order-changed", [nc, b])
    return out


def write_skeleton():
    cases = skeleton_cases() + when_cases()
    with open(os.path.join(V, "autorun-skeleton.json"), "w", encoding="utf-8") as f:
        json.dump(cases, f, indent=1, ensure_ascii=False)
        f.write("\n")
    return len(cases)


# the Approvers: line ------------------------------------------------------------------------------------------------------------

TABLE = "\n| # | Step | Who | After | Done when | If not |\n|---|------|-----|-------|-----------|--------|\n| 1 | a | alice | | ok | stop |\n"


def approvers_cases():
    def t(*lines):
        return "# Playbook: t\nGoal: g\n" + "".join(l + "\n" for l in lines) + TABLE
    return [
        ("approvers-one-login", t("Approvers: alice")),
        ("approvers-case-is-kept", t("Approvers: Alice, BOB, alice")),
        ("approvers-at-prefix-is-part-of-the-login", t("Approvers: @alice, bob")),
        ("approvers-commas-without-spaces", t("Approvers: alice,bob,carol")),
        ("approvers-empty-elements", t("Approvers: alice,, ,bob,")),
        ("approvers-duplicates-keep-the-first-place", t("Approvers: bob, alice, bob, carol, alice")),
        ("approvers-empty-line-is-no-line", t("Approvers:")),
        ("approvers-only-spaces-is-no-line", t("Approvers:    ")),
        ("approvers-missing-line", t("Curator: ops-curator")),
        ("approvers-bot-login", t("Approvers: alice, build-bot, ci_bot2")),
        ("approvers-trailing-comment-is-part-of-the-last-login", t("Approvers: alice, bob  # the leads")),
        ("approvers-unicode-logins", t("Approvers: алиса, Борис, 愛")),
        ("approvers-the-first-line-with-names-wins", t("Approvers: alice", "Approvers: bob")),
        ("approvers-tab-and-spaces-around", t("Approvers:\talice ,\tbob\t")),
        ("approvers-lower-case-key-is-no-header", t("approvers: alice")),
        ("approvers-after-the-table-still-counts", "# Playbook: t\nGoal: g\n" + TABLE + "Approvers: alice\n"),
        ("approvers-crlf", "# Playbook: t\r\nGoal: g\r\nApprovers: alice, bob\r\n" + TABLE.replace("\n", "\r\n")),
        ("approvers-with-a-space-inside-a-login", t("Approvers: alice smith, bob")),
    ]


def parse_case(name, text):
    plan, errors = plan_format.parse(text)
    return {"errors": errors, "fingerprints": {str(s["num"]): plan_store.step_fp(s) for s in plan["steps"]} if plan else {},
            "name": name, "plan": json.loads(json.dumps(plan)) if plan else None, "text": text}


def append_cases(path, new, **kw):
    """Add `new` cases at the end of a vector file as text, so the cases already there stay byte for byte as they were."""
    with open(path, encoding="utf-8") as f:
        raw = f.read()
    inner = json.dumps(new, indent=1, **kw)[2:-2]
    with open(path, "w", encoding="utf-8") as f:
        f.write(raw.rstrip()[:-1].rstrip() + ",\n" + inner + "\n]\n")


def write_parse():
    path = os.path.join(V, "plan-parse.json")
    with open(path, encoding="utf-8") as f:
        have = {c["name"] for c in json.load(f)}
    new = [parse_case(n, t) for n, t in approvers_cases() if n not in have]
    if new:
        append_cases(path, new, sort_keys=True)
    return len(new)


# the digest ---------------------------------------------------------------------------------------------------------------------

def text_entry(key, path, text):
    return {"key": key, "path": path, "text": text,
            "sha256": hashlib.sha256(plan_source.git_bytes(text.encode("utf-8"))).hexdigest()}


def file_entry(key, data, exec_=False):
    e = {"key": key, "sha256": hashlib.sha256(plan_source.git_bytes(data)).hexdigest()}
    if exec_:
        e["exec"] = True
    return e


def digest_cases():
    C = "# Playbook: t\n"
    concept_e = text_entry("concept", "work-plans/move/plan.md", C)
    values_e = text_entry("values", "work-plans/move/runs/c1/values.env", "A=1\n")
    pair = [concept_e, values_e]
    out = []

    def add(name, entries):
        out.append({"name": name, "entries": entries})

    inc = text_entry("concept", "work-plans/move/plan.md", C + "# include: shared/a.md\n")
    add("files-next-to-the-concept", pair + [file_entry("concept-file:lib/a.sh", b"echo a\n"), file_entry("concept-file:lib/b.txt", b"b\n")])
    add("one-file-next-to-the-concept", pair + [file_entry("concept-file:lib/a.sh", b"echo a\n")])
    add("an-include", [inc, values_e, text_entry("include:shared/a.md", "shared/a.md", "a\n")])
    add("the-include-changed", [inc, values_e, text_entry("include:shared/a.md", "shared/a.md", "a2\n")])
    add("the-include-moved", [text_entry("concept", "work-plans/move/plan.md", C + "# include: other/a.md\n"), values_e,
                              text_entry("include:other/a.md", "other/a.md", "a\n")])
    add("an-include-that-is-missing", [inc, values_e, {"key": "include:shared/a.md", "path": "shared/a.md", "sha256": ""}])
    add("an-empty-file", pair + [file_entry("file:empty.txt", b"")])
    add("an-empty-text-file", [concept_e, text_entry("values", "work-plans/move/runs/c1/values.env", "")])
    add("a-unicode-file-name", pair + [file_entry("file:данные/日本語.txt", "содержимое\n".encode("utf-8"))])
    add("a-unicode-file-name-other-content", pair + [file_entry("file:данные/日本語.txt", "другое\n".encode("utf-8"))])
    add("a-unicode-concept-text", [text_entry("concept", "work-plans/переезд/plan.md", "# Playbook: переезд ä\nGoal: 愛\n"), values_e])
    add("a-text-with-crlf-reads-as-lf", [text_entry("concept", "work-plans/move/plan.md", "# Playbook: t\r\n"),
                                         text_entry("values", "work-plans/move/runs/c1/values.env", "A=1\r\n")])
    add("a-text-without-a-final-newline", [text_entry("concept", "work-plans/move/plan.md", "# Playbook: t"), values_e])
    add("a-lone-cr-is-kept", [text_entry("concept", "work-plans/move/plan.md", "# Playbook: t\rGoal: g\r"), values_e])
    add("a-moved-concept-path", [text_entry("concept", "work-plans/other/plan.md", C), values_e])
    add("a-moved-values-path", [concept_e, text_entry("values", "work-plans/move/runs/c2/values.env", "A=1\n")])
    add("a-moved-script-is-another-key", pair + [file_entry("file:tools/move.sh", b"echo move\n")])
    add("the-script-before-the-move", pair + [file_entry("file:scripts/move.sh", b"echo move\n")])
    add("a-script-with-the-exec-bit", pair + [file_entry("file:scripts/move.sh", b"echo move\n", True)])
    add("a-script-without-the-exec-bit", pair + [file_entry("file:scripts/move.sh", b"echo move\n", False)])
    add("the-exec-bit-of-a-missing-file-is-nothing", pair + [{"key": "file:gone.sh", "sha256": "", "exec": True}])
    add("a-missing-file-without-the-bit", pair + [{"key": "file:gone.sh", "sha256": ""}])
    add("the-same-text-and-one-more-file", pair + [file_entry("file:x.txt", b"x\n")])
    add("the-same-text-and-the-same-file-under-another-name", pair + [file_entry("file:y.txt", b"x\n")])
    add("two-files-with-the-same-content", pair + [file_entry("file:x.txt", b"x\n"), file_entry("file:y.txt", b"x\n")])
    add("a-file-key-with-a-space", pair + [file_entry("file:my file.txt", b"x\n")])
    add("a-readme-and-no-values", [concept_e, text_entry("readme", "work-plans/move/runs/c1/README.md", "why\n")])
    add("the-uppercase-and-the-lowercase-file", pair + [file_entry("file:A.txt", b"1\n"), file_entry("file:a.txt", b"2\n")])
    add("an-astral-and-a-bmp-file-name-sort-by-bytes", pair + [file_entry("file:\U0001f600.txt", b"1\n"), file_entry("file:\uff5e.txt", b"2\n"), file_entry("file:z.txt", b"3\n")])
    return out


def write_digest():
    path = os.path.join(V, "digest-v2.json")
    with open(path, encoding="utf-8") as f:
        have = {c["name"] for c in json.load(f)}
    new = []
    for c in digest_cases():
        if c["name"] not in have:
            c["digest"] = plan_source.digest_of_entries(c["entries"])
            new.append(c)
    if new:
        append_cases(path, new, ensure_ascii=False)
    return len(new)


if __name__ == "__main__":
    print("skeleton cases:", write_skeleton())
    print("parse cases added:", write_parse())
    print("digest cases added:", write_digest())
