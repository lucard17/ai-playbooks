# Contributing

Thank you for helping.
The maintainer reviews every change personally; a behavior change goes through the OpenSpec change flow first, so expectations are written down before code.

## Small fixes

A fix that does not change specified behavior (a crash, a wrong error message, a missing test) needs only the fix and a test that would have caught it.
Commit subjects follow Conventional Commits — `<type>(<scope>): <imperative English subject>`, types `feat|fix|docs|style|refactor|perf|test|build|ci|chore|revert`; a breaking change marks its type (`feat!:`) or carries a `BREAKING CHANGE:` footer.

## Behavior changes: propose first

A change to behavior is a folder under `openspec/changes/<name>/`, opened as a PR before the implementation:

- `proposal.md` — a title, then `## Why`, `## What changes`, `## Impact` (affected specs, code, tests).
  An "Out of scope" section is optional and names only what a reader would otherwise mistake for a hole.
- `specs/<area>/spec.md` — the delta: `## ADDED`/`## MODIFIED`/`## REMOVED Requirements`, each `### Requirement:` in SHALL language with `#### Scenario:` blocks (WHEN/THEN), and every requirement carries a `Test:` line naming the tests that keep it (`NEW` if the test must still be written).
- `tasks.md` — `# Tasks — <name>`, one `## N.` group per unit of work; every group names a `Verify:` command that fails while the group is unfinished.

`tests/test_openspec_shape.py` checks this shape; `docs/glossary.md` owns the terminology (backticks are for things that exist in code).
The maintainer merges specs and code with separate decisions; do not expect a proposal PR to be merged with code in it.

`docs/` and `openspec/` prose is one sentence per line — a line that breaks mid-clause is a stale wrap, a reader's formatting stored as the author's data; `bin/reformat-prose <file>` re-reflows, `tests/test_prose_lines.py` keeps the whole tree honest.

Every Mermaid diagram carries a title in its front matter (`---`, `title: <what it shows>`, `---` at the top of the block), so a reader who lands on the picture first knows what it is; `tests/test_diagrams.py` checks it, archived changes aside.
Before a diagram goes into a pull request, render it (`npx -y @mermaid-js/mermaid-cli@11 -i x.mmd -o x.png`) and look at the picture: a diagram that parses can still show the wrong story.

## Running the tests

```bash
PYTHONPATH=src python3 -m unittest discover -s tests -t tests
```

Unit tests need nothing but Python, version 3.9 or later; the ai-most CLI is replaced by a fake in the tests.
Run the commands from the repository root, on an up-to-date `main` (a stale checkout finds no new tests).
`python3 -m unittest` starts Python's built-in test runner; `discover -s tests -t tests` says that the tests live in `tests/` and that `tests/` is also the root for imports, which the tests rely on.
To run one test, add `-k <part of its name>` and `-v`:

```bash
PYTHONPATH=src python3 -m unittest discover -s tests -t tests -k test_exit_1 -v
```

The plugin has its own tests, none of which needs Go on the host (each script runs Go in a pinned Docker image):

```bash
mattermost-plugin/build.sh      # gofmt, the Go tests, the linux builds and the tarball
mattermost-plugin/pgtest.sh     # the store contracts against a real PostgreSQL
mattermost-plugin/jstest.sh     # the tests of the pages (JavaScript)
```

A change to the server or the pages runs the scripts that touch it; heavy runs go one at a time.

A change to a guard also runs its mutation list: `python3 tools/mutate.py tools/mutations-<name>.json -p "<pattern>"` (the pattern is the list's entry in `tools/mutation-tests.json`); every mutation must be killed.
`tools/mutation_select.py --files <changed files>` names the lists a diff touches; a pull request runs those, the nightly run covers all.

## Releasing

A release is a pull request titled `chore(release): X.Y.Z` that bumps the version in four places: `.claude-plugin/plugin.json`, the Status line of `README.md`, `pyproject.toml` and `src/aipb/__init__.py` (`tests/test_version.py` keeps them equal).
After it merges, the maintainer publishes a GitHub release `vX.Y.Z` on the merge commit, with a one-paragraph note that names the pull requests it carries.
Then each installation updates its plugin.
