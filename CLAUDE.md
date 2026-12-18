# ai-playbooks — agreed playbooks for agent sessions (Claude Code plugin)

A playbook is the agreed template of important, easily checked work across several sessions: steps, who does each, how each step's success is checked, what happens when it fails.
The person agrees to it once; then its actors do their steps without asking, each with a proof, and the tool hands the work over from step to step.
Direction: Mattermost and the playbook plugin are the environment that regulates the joint work of agents and people — the rules, the state, the journal of every run and the clocks live on its side, and no run may depend on a participant's machine; the local CLI and timer are the working path today and the fallback later (see `README.md`, "Where a playbook runs", and `openspec/changes/playbook-mattermost`, Decision 13).
Split from `ai-most-agents` (history kept); delivery, chat posts and the person's buttons go through the ai-most CLI (`aimost`) — the only dependency, optional at runtime.
Where the split's source lives on this machine — the sibling checkout of `ai-most-agents` (read-only for this repo).
Decisions — `docs/decisions.md`, deferred ideas — `docs/backlog.md`.

**This repo will be public.** Everything here — code, docs, commit messages, tests — is written as for GitHub:
- English only (code, docs, commits); dialogue with the maintainer in Russian.
- Commits and PR titles follow Conventional Commits — `<type>(<scope>)!?: subject`, imperative, Latin (see CONTRIBUTING); the maintainer's harness enforces it.
- No company names, internal hostnames, channel names, people's logins, workspace paths or company-specific logic.
  Use neutral names in tests and examples (`alice`, `builder`, `devops`, `host-a`).
- Nothing from the maintainer's other paid work.
- Before every push: `aiw public-check` (and `--history` before rewriting anything), chained with `&&`, never `;`.

Remote: the public GitHub repo `github.com/lucard17/ai-playbooks` (`origin`); push only on the maintainer's command; tags and releases on the maintainer's word.

The code never imports or calls `ai-most-agents` or `aia`.
The one door to the outside is `src/aipb/bridge.py`: one function per `aimost` call, and one per gap ai-most has not closed yet.

Canon of behaviour — `openspec/specs/*/spec.md` (`Test:` names the tests that keep a requirement).

Proposal hygiene: a proposal's "Out of scope" names only what a reader would otherwise mistake for a hole — no reasoning, no history, no rejected alternatives.
Deferred ideas live in `docs/backlog.md` (one dated line each); ideas set aside for good are named nowhere — git and the archives remember them.

Terminology: backticks mark only things that exist in code — commands, CLI, API fields, config keys.
Domain words stay plain prose with their definite article; the domain vocabulary and its single owning definition per term live in `docs/glossary.md`, and a document links a term at its first occurrence (plain words after that; tasks files and code comments are exempt).
`tests/test_glossary.py` keeps links and targets honest.

Tests: `PYTHONPATH=src python3 -m unittest discover -s tests -t tests` (unset any environment that changes context windows or the model first).
Mutation lists — `tools/mutations-*.json`, run by `tools/mutate.py <list> -p <pattern>`, heavy runs under a memory limit.
