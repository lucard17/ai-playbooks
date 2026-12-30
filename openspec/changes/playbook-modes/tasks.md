# Tasks — playbook-modes (strict and flexible agreement modes)

Design: `design.md`, D1–D11. Strict is untouched: every strict test of today passes with its files unchanged.
Entries of the regression list of the crate are marked in group 7.

## 1. Grammar and check: the line, `note`, `variant`

- [ ] 1.1 `src/aipb/plan_format.py`, `plan_blocks.py`: the header line `Mode: strict | flexible` of a block playbook (absent — strict; any other value, a repeated line, a line in a table plan refused by `check`); the parsed plan carries `mode` only when the line is written.
- [ ] 1.2 `plan_blocks.py`: the section `note` of a step, condition and recovery (first line after the keyword, continuation lines indented deeper), refused in strict by `check`; no rule on its words beyond no invisible or control character, no substitution of values.
- [ ] 1.3 `plan_blocks.py`: the `variant <name>` blocks of a step or a recovery in a flexible playbook — two or more, each with `do` and `ensure`, names `[a-z][a-z0-9_-]*` unique, no step-level `do`/`ensure` with variants, refused in strict and on conditions; parsed into the step's `variants`.
- [ ] 1.4 `check`, `show`, `render`: the line `Mode: flexible — N variants in M steps`; a variant step in the card and the post shows all variants; the ready notice names the variants (`the step has variants: …`).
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
- [ ] 3.2 Runs: a run under way stays on its version, gets no re-agreement card, its marks and mandate pass as before; no term (`until`), window, round or go clock is reset; a run started later takes the newest version; a withdraw still works; `show <run-id>` and the run page give the pointer to the fresh explanations and `--explanations` prints their diff without replacing the run's steps (D5).
- [ ] 3.3 A contract edit is the path of today on a flexible playbook: the old agreement ends, a standing agreement is withdrawn, a grant is withdrawn for the whole set (D77); the re-agreement card moves the run by the same run id; the **dependency carry** of D6 in `reagree.go` and on the tool side: a mark is carried only when the step, its transitive `after` closure, the values it reads and the files it names are unchanged; the drops are transitive; independent marks stay; the journal keeps the old and new records; a step whose `ensure` changed is proved again, nothing is re-recorded.
- [ ] 3.4 The run's right (D6): a re-agreement of a run without a go card is ordered only for a digest its role has a current right for (active standing agreement, else active grant covering the playbook at the new digest), and the `reagreed` record re-binds `standing_id`/`grant_id`; with no right the card is not ordered, the run stands at its next mark, and the refusal names the right to give.
- [ ] 3.5 The strict card is byte for byte as today; the card of a flexible playbook carries the mode-and-allowance line (D9).
Verify: `mattermost-plugin/build.sh` and `mattermost-plugin/pgtest.sh` — new `modes_test.go`, `reask_test.go`, `grant_test.go`, `reagree_test.go` extended.

## 4. Variants chosen: the bound choice, journal, mandate, ai-most

- [ ] 4.1 The round and the attempt of a step derived identically by Python and Go (D7): the same openings as the mandate cap (D78), a counter per step, vectors; a choice counts only in its run, step, digest, round and attempt.
- [ ] 4.2 `src/aipb/plan.py`: `choose <name|run-id> <step> <name> --why "<reason>"` (a preliminary choice) and `start <name|run-id> <step> [--variant <name>] --why "<reason>"` — the rules of D7 (a performer, the step in hand, the holder while it runs, a declared name, `--why` required, `choose` refused on a started step, a start without a variant or a preliminary choice refused, `done`/`fail`/`wait` naming their attempt and its variant and refused for another attempt), the journal record `variant` with `round`, the attempt number printed by `start` and shown by `show`, the history.
- [ ] 4.3 The plugin's `runMark` accepts `variant` and `start` with a variant in one transition; the records are bound to the round, the attempt and the digest; the attempt's variant is its starts; `take` keeps the attempt and its variant and refuses the old holder's later marks; a late `done` of an earlier attempt is refused even when the same actor chose the same variant name again; two concurrent starts/choices admit one; the run detail carries the chosen variant and attempt of the step in hand; the webapp shows it on the run page (JS test).
- [ ] 4.4 `mandate.go`: the mark verb `choose` (a trailing `--attempt N` stays a plain word); a variant step's work command is compared with the `do` of the variant of the step's current attempt only (no attempt open — none covered, a preliminary `choose` notwithstanding; a previous attempt's variant, a `note` or a `say:` never cover); the `why` names the variant.
- [ ] 4.5 `contrib/aimost/playbooks.py` 0.5.0: the `run=` mark pattern takes `choose`; tests; the grant with a mark of a run with several running runs still names its run.
Verify: `PYTHONPATH=src python3 -m unittest tests/test_plan_modes.py tests/test_aimost_plugin_playbooks.py`; `mattermost-plugin/build.sh`, `mattermost-plugin/jstest.sh`.

## 5. The owner's view: the separation, the grant card, the pages

- [ ] 5.1 The plan post into the thread for a flexible playbook shows each step's two parts apart (`Agreed (object, operations, criteria)` and `Explanations (may change without a new agreement)`), labels made by the tool, text inside a `say:`/`note` escaped so it cannot pose as a label; a misleading note (`Agreed: …` with a command) is still shown as an explanation.
- [ ] 5.2 The agreement card of a flexible playbook carries the mode-and-allowance line (D9); the consent card of a grant on a set (a one-day grant included) names each flexible playbook and says that allowed edits do not withdraw the grant while a contract edit does.
- [ ] 5.3 `show`/`render`/the playbook page and the run page show the mode, the variants and the chosen variant of the step in hand.
Verify: `PYTHONPATH=src python3 -m unittest tests/test_plan_modes.py`; `mattermost-plugin/build.sh`, `mattermost-plugin/jstest.sh`.

## 6. The contract identifier for builders and the intake rebuild

- [ ] 6.1 `aipb playbook contract <name|run-id>` and `--concept <file> [--values <file>]` (D10): one line of 64 lower-case hex — the digest the agreement is of; `--json` names the mode and the digest too; local playbooks and a run alike; for a standalone flexible `playbook.md` with no values and no neighbouring files the contract identifier and the digest are one string (test).
- [ ] 6.2 The intake rebuild check (a scratch copy, no publication, no network): with `playbooks/dedic-staged-intake/build.py` of the decomposed intake (its lines that put the parent's text sha256 into the child's `do`) replaced by the parent's contract id, an allowed edit of the parent's `say` leaves every child's `do` and digest unchanged on a full rebuild; an edit of the parent's `do` changes the id and the child's text.
  The parent's check is not weakened; the manifest keeps the full sha256 for audit.
Verify: `PYTHONPATH=src python3 -m unittest tests/test_plan_modes.py tests/test_plan.py`; the rebuild menu `python3 -B playbooks/dedic-staged-intake/build.py …` on a scratch copy (checked by reading its output).

## 7. Documents, mutants and regressions

- [ ] 7.1 `docs/decisions.md` (the next decision, written with the code: D1–D11); `docs/guide.md` (a flexible playbook, choosing a variant, an allowed edit and what it does not do, the two re-agreement notes — once per run; a re-agreement is not a new right; the contract id for builders); `docs/glossary.md` `mode`, `contract`, `variant`; the spec delta merged into `openspec/specs/playbook/spec.md` at close.
- [ ] 7.2 Mutants: the mask (a `say:` line kept whole, a `note` block kept, the head of the contract sha), the flexible `sfp` leaves out `line`/`note`, the allowed-edit branch, the dependency carry, the right re-bind on re-agreement, the choice binding to round/attempt, the variant choice rules and the chosen-variant `do`, the card and separation lines, the contract command — in `tools/mutations-playbook-model.json`, `tools/mutations-playbook-cli.json`, `tools/mutations-playbook-plugin-run.json`, `tools/mutations-playbook-aimost.json`, `tools/go-mutations-plugin.json`.
- [ ] 7.3 Regressions: both modes pinned; a value, a file, a changed VMID or a changed parent `do` is a contract edit; several allowed edits in one case; line shifts keep flexible marks; a command in a `note` is not covered by the mandate; changing the object re-checks the dependent steps and keeps the independent ones; a repeated edit in one case; a choice across rounds, after wait, after take, a late done, two concurrent starts; grant: an allowed edit of one playbook leaves the neighbours and the term, a `within` is not reset, a withdrawal and an expiry still work, a contract edit withdraws the grant for the set; a re-agreement without a right for the new digest is not offered; the second re-agreement is never offered.
Verify: `PYTHONPATH=src python3 -m unittest tests/test_plan_modes.py`; `mattermost-plugin/pgtest.sh`; `python3 tools/mutation_select.py --files …` and every named list all KILL; `bin/reformat-prose --check`; denylist 0.

## 8. End-to-end without any production operation

- [ ] 8.1 A decomposed host, VM and application sample under `tests/samples/modes/` (a generated value VMID and a profile value, a parent whose contract id the child cites): a one-day grant on the set, an allowed edit of one playbook (the neighbours and the term untouched), a chosen variant on a step, a contract edit with the re-agreement (marks carried by the dependency rule, a changed `ensure` proved again, the right re-bound), the mandate answered for the chosen variant only.
- [ ] 8.2 The read-only walk on the intake playbooks generated from the decomposed intake request (a scratch copy, `aipb playbook check`/`show`/`contract`, no publish, no grant).
Verify: `PYTHONPATH=src python3 -m unittest tests/test_plan_modes.py`; `mattermost-plugin/pgtest.sh`.

## 9. Draft: a frame agreed once, steps written as the work goes (D12–D17)

The draft is the next change in this series; nothing of it is in slice 1 (or in the variants slice).

- [ ] 9.1 Grammar and check of the frame: `Mode: draft` (block playbook only), `Author:`, `Performers:`, `Allow <name>: <pattern>`, `Order:`, `Require:`, `Must:`, `Attempts:` — parsed by both sides with shared vectors; `check` rules (names, pattern words and `*` one word, `Must` checkable, `Order` names declared, `Attempts` 1..99, `who:` of a step within `Performers`, a draft has no step in the frame's digest).
- [ ] 9.2 The frame digest `sha256("draft v1\n" + <frame text>)` on the tool and in the plugin (digest.go and the version paths use it for a draft; the agreement, standing, grant and mandate are keyed on it); an allowed step revision and a step edit change no frame digest; any frame edit does.
- [ ] 9.3 Step revisions: `aipb playbook step <run-id> <step>` and the `start` that sends the revision (one transition: check, `revision` record, `start`); the plugin (`runMark`) and the local journal; immutability and history; a changed revision re-opens the step and re-checks its dependents (the D6 rule); a revision refused names the operation or rule.
- [ ] 9.4 The machine bounds on the revision (D14): `who:` within `Performers`; every backticked operation matches an `Allow` pattern (a stray program, an extra option, another parameter or target — refused); the `Order:`; the attempt limit over the whole draft (a new step id does not reset it); only the `Author`'s session sends a revision.
  The same bounds on the mandate: the command must match the current revision's `do` and an `Allow` pattern; the right's currency (grant/standing of the frame digest, or the go) — the GO check.
- [ ] 9.5 The right and its end: the draft card states "draft" and the frame; a grant snapshot item is the frame digest (a step revision does not withdraw it); expiry or withdrawal stops the mandate and the marks, keeps the history and local editing; a renewal (a new standing agreement or grant of the same frame digest) re-binds the same run at its next accepted mark (the D6 re-binding rule); `Attempts` does not reset at renewal.
- [ ] 9.6 `aipb playbook draft export <name|run-id> <dir>` (concept + values for `check`, a separate publication, no rights or marks carried); the draft's `show`/page reads the frame and the current revisions.
- [ ] 9.7 Tests and documents: both sides of every bound, the revision history, the dependent tail, the renewal, the export; a scenario on the D example (SSH check only: `hostname -s` through the fixed profile; install, arbitrary ssh, `qm`, extra options and a target substitution refused); decisions for D12–D17 written with the code; guide section; mutants.
Verify: `PYTHONPATH=src python3 -m unittest tests/test_plan_modes.py tests/test_vectors.py`; `mattermost-plugin/build.sh`, `mattermost-plugin/pgtest.sh`; mutation lists from `mutation_select`; `bin/reformat-prose --check`; denylist 0.
