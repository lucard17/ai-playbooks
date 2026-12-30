# Change: strict and flexible agreement modes for a playbook

## Why

The person agrees to the exact content of a playbook: its digest is what the agreement, the standing agreement, the grant and the marks of a run bind.
Any edit changes the digest and withdraws all of them — a shared playbook orders a new agreement card, a standing agreement has to be given again, a grant ends for its whole set (D77), a run under way stands at its next mark until a re-agreement card is pressed, and a line added above a step moves its fingerprint so the marks of the steps below are lost too.
For a long server intake, decomposed into a host, a VM and an application handoff, the executor has to correct wording, add a link to evidence or choose between ways of doing a step that the person already knows while the work goes on.
Today each of those costs a new version, a new consent and a new grant for the whole set at hand.

A playbook may be agreed in one of two modes.
`strict` is today and stays the default: the agreement binds the exact bytes.
`flexible` is chosen by the person when agreeing: the agreement binds the playbook's contract — the executable part and the checkable bounds, the goal, the environment, the rights, the files and the declared variants — while its explanations and the choice of a declared variant of a step can change without a new click.

## What changes

- A block playbook may carry the header line `Mode: strict | flexible` (default strict; `check` refuses any other value and the line in a table plan).
  The mode is part of the contract: only a new agreement can choose flexible, and the executor cannot switch it.
  Strict keeps every digest and every rule byte for byte as today.
- In a flexible playbook the concept text is masked before hashing: each step's `say:` line is cut to its keyword and a step's new `note` block is dropped; every other byte — the goal and the headers, the proposal's paragraphs, `who:`, `after:`, the windows, `require`, `do`, `ensure`, `else`, conditions, loops, the includes, the values, the README and the other files — stays in the digest.
  An edit inside those flexible spans publishes a new version with the same contract digest: no consent card, no withdrawal of a standing agreement or a grant, no re-agreement card, no reset of a window, no lost mark.
  An edit of anything else changes the digest and needs the person's decision as today; the tool never guesses an equivalence.
- A step of a flexible playbook may declare two or more named `variant`s — pre-agreed ways to do it, each with its `do` and `ensure` — instead of a `do` and an `ensure` of its own.
  The actor chooses one at `start` (`--variant <name> --why "<reason>"`) or changes it while the step runs (`aipb playbook choose <run> <step> <name> --why "<reason>"`); the choice is a journal record (who, when, the variant, the reason) kept in the history, shown by `show`, and the mandate covers the commands of the chosen variant only.
- In a flexible playbook a step's fingerprint leaves out its line number and its `note` beside `say:`: an edit of an explanation above a step keeps the marks of the steps below.
  In strict mode the fingerprint is as today.
- The agreement card of a flexible playbook tells the person the mode and the allowance in one line and names the variants; a strict playbook's card is unchanged.
  `aipb playbook show`/`render` show the mode and the variants, and the run page shows the chosen variant.
- `aipb playbook choose` and `start … --variant` are marks of a run: the mandate route and the ai-most plugin `playbooks.py` accept them; the justification names the chosen variant; no command of a variant that was not chosen, and none written in a `note`, is ever covered.
- An edit of the contract is the ordinary path: the old agreement ends, the re-agreement card moves the running case to the new version by the same run id, the marks of the steps whose content changed are dropped and the rest stay, and a step whose `ensure` changed is proved again — no proof is repeated automatically.

## Out of scope

- A flexible mode for the table format: the line is for a block playbook, where explanations and variants have a place of their own.
- Any auto-equivalence between two texts (a renamed value, a re-worded command): only the declared flexible spans are free, everything else needs the agreement.
- Renewing the go of a running run (its own deferred idea, `docs/backlog.md`).
- Extending a right: a term, a window and a withdrawal stay what they were.
- A migration: nothing in the store changes shape.

## Impact

- Specs: `playbook` — ADDED: the mode line; the contract digest of a flexible playbook; the flexible fingerprint; the variants and their choice; the mandate over the chosen variant; the card and the tool showing the mode and the allowance; the contract edit and the proofs it revisits.
- Code: Python `src/aipb/plan_format.py`, `plan_blocks.py` (the line, `note`, `variant`), `plan_source.py` (the masked concept and include hashes), `plan_store.py` (the flexible fingerprint), `plan.py` (check, show, render, the marks `choose` and `start --variant`, the status of the agreement); `mattermost-plugin/server/` (`plan_parse.go` and the block parser read the same grammar, `digest.go` masks concept and includes of a flexible version, `fingerprint.go` the flexible fingerprint, `reask.go`/`api.go`/`grants.go`/`standing.go`/`reagree.go` treat a version of the same digest as no edit, `authority.go` and `mandate.go` the choice and the chosen variant's text, the mark verb `choose`), the run page (`webapp/`); `contrib/aimost/playbooks.py` (the mark verb `choose`, version bump).
- Tests: `tests/test_plan_modes.py` (new), `tests/test_plan_blocks.py`, `tests/test_digest_v2.py`, `tests/test_vectors.py`, `tests/test_plan.py`, `tests/test_plan_share.py`, `tests/test_aimost_plugin_playbooks.py`; shared vectors `tests/vectors/parse-modes.json`, `tests/vectors/flexible-contract.json`; `mattermost-plugin/server/modes_test.go` (new), `reask_test.go`, `grant_test.go`, `mandate_test.go`, `fingerprint_test.go`; `webapp-test/main.test.js`; mutants in `tools/mutations-playbook-model.json`, `tools/mutations-playbook-cli.json`, `tools/mutations-playbook-plugin-run.json`, `tools/mutations-playbook-aimost.json`, `tools/go-mutations-plugin.json`.
- Docs: a decision in `docs/decisions.md` with the code; `docs/guide.md` (writing a flexible playbook, choosing a variant, what an allowed edit does); `docs/glossary.md` new terms `mode`, `contract`, `variant`; the check on a decomposed host, VM and application playbook of `docs/examples/` as an end-to-end test without a production operation.
