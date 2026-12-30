# Tasks — playbook-modes (strict and flexible agreement modes)

Design: `design.md`, D1–D8. Strict is untouched: every strict test of today passes with its files unchanged.
Entries of the regression list of the crate are marked in group 6.

## 1. Grammar and check: the line, `note`, `variant`

- [ ] 1.1 `src/aipb/plan_format.py`, `plan_blocks.py`: the header line `Mode: strict | flexible` of a block playbook (absent — strict; any other value, a repeated line, a line in a table plan refused by `check`); the parsed plan carries `mode` only when the line is written.
- [ ] 1.2 `plan_blocks.py`: the section `note` of a step, condition and recovery (first line after the keyword, continuation lines indented deeper), refused in strict by `check`; no rule on its words beyond no invisible or control character, no substitution of values.
- [ ] 1.3 `plan_blocks.py`: the `variant <name>` blocks of a step or a recovery in a flexible playbook — two or more, each with `do` and `ensure`, names `[a-z][a-z0-9_-]*` unique, no step-level `do`/`ensure` with variants, refused in strict and on conditions; parsed into the step's `variants`.
- [ ] 1.4 `check`, `show`, `render`: the line `Mode: flexible — N variants in M steps`; a variant step in the card and the post shows all variants; a variant step reads its ready line naming the variants (`the step has variants: …`).
- [ ] 1.5 Shared vectors: `tests/vectors/parse-modes.json` (parsed steps with `note`, `variants`; Go `plan_parse.go` mirrors and passes them).
Verify: `PYTHONPATH=src python3 -m unittest tests/test_plan_modes.py tests/test_vectors.py` (red before); `mattermost-plugin/build.sh` with the Go parser vectors.

## 2. The contract sha, the digest and the flexible fingerprint

- [ ] 2.1 `plan_source.py`: the masked text of a concept and an include (`say:` cut at the keyword, `note` blocks dropped) and its contract sha `sha256("flexible v1\n" + masked)`; entries of digest v2 take it for `concept`/`plan` and `include:` when the playbook is flexible; strict unchanged.
- [ ] 2.2 `mattermost-plugin/server/digest.go` and the block parser: the same masking and contract sha from the stored concept and include bytes; `VersionDigest` and `DigestOf` (and so `conceptDigest`) use it for a flexible version; shared vectors `tests/vectors/flexible-contract.json` pass in both.
- [ ] 2.3 `plan_store.step_fp` and Go `fingerprint.go`: in a flexible playbook `sfp` leaves out `say`, `note` and `line`; strict unchanged (pinned vectors).
- [ ] 2.4 Local tool: an explanation edit keeps the agreement (`aipb playbook show` says agreed; a contract edit withdraws it, naming the file); a line shift above a step keeps its mark in a flexible playbook and loses it in a strict one; marks carry the flexible `sfp`.
Verify: `PYTHONPATH=src python3 -m unittest tests/test_plan_modes.py tests/test_digest_v2.py tests/test_vectors.py tests/test_plan.py` (red before); `mattermost-plugin/build.sh` and the plugin's Go tests of `digest`/`fingerprint`.

## 3. The plugin: an allowed edit and a contract edit

- [ ] 3.1 `api.go` publish and the git import: accept a flexible version whose digest equals the previous version's (the text differs; the same text is refused as today), keep both versions; order no consent card; a standing agreement and a grant stay (snapshot digest unchanged); publish one line in the playbook's thread that a version of the same contract was published.
- [ ] 3.2 Runs: a run under way stays on its version, gets no re-agreement card, its marks and mandate pass as before; no term (`until`), window, round or go clock is reset; a run started later takes the newest version; a withdraw still works.
- [ ] 3.3 A contract edit is the path of today on a flexible playbook: the old agreement ends, a standing agreement is withdrawn, a grant is withdrawn for the whole set (D77); the re-agreement card moves the run by the same run id, marks of the unchanged steps stay (in flexible mode a line shift does not drop them), a step whose `ensure` changed is proved again, nothing is re-recorded.
- [ ] 3.4 The agreement card of a flexible playbook carries the mode-and-allowance line and the variant names; the strict card is byte for byte as today.
Verify: `mattermost-plugin/build.sh` and `mattermost-plugin/pgtest.sh` — new `modes_test.go`, and `reask_test.go`, `grant_test.go`, `reagre_test.go` extended.

## 4. Variants chosen: CLI, journal, mandate, ai-most

- [ ] 4.1 `src/aipb/plan.py`: `start <name|run-id> <step> --variant <name> --why "<reason>"` and `choose <name|run-id> <step> <name> --why "<reason>"` — the rules of D6 (a performer, the step in hand, the holder while it runs, a declared name, `--why` required, refused after done), the journal record `variant`, the history, `show` printing the declared variants and `chosen:`.
- [ ] 4.2 The plugin's `runMark` (`/api/v1/runs/{run}/marks`) accepts the `variant` event with its rules; the run detail carries the chosen variant of the step in hand; the webapp shows it on the run page (JS test).
- [ ] 4.3 `mandate.go`: the mark verb `choose`; a variant step's work command is compared with the chosen variant's `do` only (no choice — none covered; a `note` or `say:` never covers); the `why` names the variant.
- [ ] 4.4 `contrib/aimost/playbooks.py` 0.5.0: the `run=` mark pattern takes `choose`; tests; the grant with a mark of a run with several running runs still names its run.
Verify: `PYTHONPATH=src python3 -m unittest tests/test_plan_modes.py tests/test_aimost_plugin_playbooks.py`; `mattermost-plugin/build.sh`, `mattermost-plugin/jstest.sh`.

## 5. Documents and mutants

- [ ] 5.1 `docs/decisions.md` (the next decision, written with the code: the mode line, the contract sha, `note`/`variant`, the flexible fingerprint, the allowed edit and what stays, the choice and the mandate); `docs/guide.md` (a flexible playbook: the line, `note`, variants, choosing, what an allowed edit does and does not); `docs/glossary.md` `mode`, `contract`, `variant`; the spec delta merged into `openspec/specs/playbook/spec.md` at close.
- [ ] 5.2 Mutants: the mask (a `say:` line kept whole, a `note` block kept, the head of the contract sha), the flexible `sfp` leaves out `line`/`note`, the allowed-edit branch, the variant choice rules and the chosen-variant `do`, the card line — in `tools/mutations-playbook-model.json`, `tools/mutations-playbook-cli.json`, `tools/mutations-playbook-plugin-run.json`, `tools/mutations-playbook-aimost.json`, `tools/go-mutations-plugin.json`.
Verify: `python3 tools/mutation_select.py --files …` and every named list all KILL; `bin/reformat-prose --check` on the touched docs; denylist 0.

## 6. Regressions of the crate and the end-to-end

- [ ] 6.1 Both modes: strict digest and cards pinned as today; flexible digest invariants (a `say:` edit, a `note` add/edit/remove, a word outside them changed, an include `say`, a value changed, a file changed).
- [ ] 6.2 One case, repeated edits: several allowed edits in a row keep one digests and one agreement; then a contract edit ends it once.
- [ ] 6.3 Line shifts: adding and removing lines above a step keeps the flexible marks (and drops them in strict).
- [ ] 6.4 A command in a `note` (or a `say:`): the mandate does not cover it; it never becomes a step's `do`.
- [ ] 6.5 A changed VMID (a value), a weakened SMART bound (an `ensure`), a skipped check (an `ensure` removed), an edited command: each is a contract edit — agreement ends, re-ask, the step's proof again.
- [ ] 6.6 The rights: a grant of a set (one day) stays through an allowed edit of one playbook and its neighbours are untouched; its term is not extended; a `within` is not reset; a withdrawal and an expiry still work; a contract edit withdraws the grant for the set.
Verify: the tests of `tests/test_plan_modes.py`, `mattermost-plugin/server/modes_test.go`, `mattermost-plugin/server/grant_test.go`.

- [ ] 6.7 End-to-end without any production operation: a decomposed host, VM and application playbook (a synthetic sample under `tests/samples/modes/`, generated with a value VMID and a profile value): a one-day grant on the set, an allowed edit of one playbook, a chosen variant on a step, a contract edit with the re-agreement to the new version (marks kept, a changed `ensure` proved again), and the mandate answered for the chosen variant only.
  The check runs against a local plugin or the Go test store, never a production host.
- [ ] 6.8 The same read-only walk on the intake playbooks generated from the decomposed intake request (checked locally with `aipb playbook check`/`show` in a scratch copy, no publish and no grant).
Verify: `PYTHONPATH=src python3 -m unittest tests/test_plan_modes.py`; `mattermost-plugin/pgtest.sh`.
