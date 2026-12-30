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
  An edit of anything else changes the digest and needs the person's decision; the tool never guesses an equivalence.
- A step of a flexible playbook may declare two or more named `variant`s — pre-agreed ways to do it, each with its `do` and `ensure` — instead of a `do` and an `ensure` of its own.
  A variant step is unchosen until the actor chooses: `aipb playbook choose <run> <step> <name> --why "<reason>"` in the current attempt, or `start … --variant <name> --why "<reason>"` atomically with the start.
  The choice is a journal record bound to the run, the step, the contract digest, the round and the attempt; a new round or attempt, a takeover or another choice leaves the previous one without effect, an attempt in work is closed on the record (`fail` or `wait`) before another way is chosen, and a late `done` of the previous variant is refused.
  The mandate covers the commands of the current attempt's chosen variant only.
- In a flexible playbook a step's fingerprint leaves out its line number and its `note` beside `say:`: an edit of an explanation above a step keeps the marks of the steps below (in strict mode the fingerprint is as today).
- A contract edit of a flexible playbook re-checks what depends on the change: a re-agreement carries a mark only when the step, every step it transitively follows, the values it reads and the files it names are unchanged; otherwise the step and everything after it are proved again, while independent marks and the whole history stay.
  A run without a go card is moved by a re-agreement only to a digest its role has a current right for (a standing agreement or a grant), and the re-agreement re-binds the run to that right.
- The agreement card of a flexible playbook tells the person the mode and the allowance, and the plan text in the thread shows apart `Agreed (object, operations, criteria)` from `Explanations (may change without a new agreement)`, labels made by the tool so a note cannot pose as the agreed part.
  The consent card of a grant on a set names the flexible playbooks and what their allowed edit does not withdraw.
  `aipb playbook show` prints the mode, the variants and the chosen variant; a run under way points to the fresher explanations of the same contract without replacing its own version, and the run page shows the mode and the chosen variant.
- `aipb playbook contract <name|run-id>` and `aipb playbook contract --concept <file> [--values <file>]` print the stable contract identifier (the contract digest) for builders: a child playbook can cite its parent's contract id instead of the parent's full-text hash, so a rebuild after an allowed edit of the parent changes nothing in the child, while a change of the parent's `do` changes the id and the child's text.
- A block playbook may take the third mode `Mode: draft`: the person agrees once a **frame** — the goal, the object and environment, the author and the performers, exact allowed operations with restricted arguments, mandatory conditions, acceptance criteria, the order of dependent operations, the attempt limit for the whole draft and the term of the right — and writes no steps ahead.
  The author writes the next step as the work goes: a step is recorded as an immutable **revision** in the journal before it is started (no publication per step), checked against the frame (a performer of the frame, allowed operations only, the declared order, the attempt limit) and started by the ordinary mark; the mandate covers only a command of the current revision's `do` that also matches the frame's `Allow`.
  A new step id does not reset the attempt limit; an edit of the frame, a weaker criterion or an operation outside the allowance needs the person's new consent.
  The draft uses the existing GO and grant as its right: its end stops execution and keeps the history and local editing; after a renewal the same run continues, re-bound to the new right.
  `aipb playbook draft export` writes the draft as a concept and values for `check` and a separate publication, carrying no rights or marks to the new run.
- An edit of the contract is the ordinary path: the old agreement ends, the re-agreement card moves the running case by the same run id, and a step whose `ensure` changed is proved again — no proof is repeated automatically.

## Out of scope

- A draft in the table format or a right of its own: the frame is the headers of a block playbook, and the right is today's GO or grant.
- A flexible mode for the table format: the line is for a block playbook, where explanations and variants have a place of their own.
- Any auto-equivalence between two texts (a renamed value, a re-worded command): only the declared flexible spans are free, everything else needs the agreement.
- Renewing the go of a running run (its own deferred idea, `docs/backlog.md`).
- Extending a right: a term, a window and a withdrawal stay what they were.
- A migration: nothing in the store changes shape.

## Impact

- Specs: `playbook` — ADDED: the mode line; the contract digest of a flexible playbook; the flexible fingerprint; the variants and their bound choice; the mandate over the chosen variant; the carried marks and the run's right on a re-agreement; the card, the separation, the grant card, the pointer to fresh explanations and the tool showing the mode and the allowance; the contract identifier.
- Code: Python `src/aipb/plan_format.py`, `plan_blocks.py` (the line, `note`, `variant`), `plan_source.py` (the masked concept and include hashes), `plan_store.py` (the flexible fingerprint, the round of a step, the choice and the carry rules), `plan.py` (check, show, render, `contract`, the marks `choose` and `start --variant`, the status of the agreement); `mattermost-plugin/server/` (`plan_parse.go` and the block parser read the same grammar, `digest.go` masks concept and includes of a flexible version, `fingerprint.go` the flexible fingerprint, `reask.go`/`api.go`/`grants.go`/`standing.go` treat a version of the same digest as no edit, `reagree.go` the dependency carry and the run's right, `authority.go`/`mandate.go` the round-bound choice and the chosen variant's text, the mark verb `choose`, the grant card text, the run detail's pointer), the run page (`webapp/`); `contrib/aimost/playbooks.py` (the mark verb `choose`, version bump).
- Tests: `tests/test_plan_modes.py` (new), `tests/test_plan_blocks.py`, `tests/test_digest_v2.py`, `tests/test_vectors.py`, `tests/test_plan.py`, `tests/test_plan_share.py`, `tests/test_aimost_plugin_playbooks.py`; shared vectors `tests/vectors/parse-modes.json`, `tests/vectors/flexible-contract.json`; `mattermost-plugin/server/modes_test.go` (new), `reask_test.go`, `grant_test.go`, `mandate_test.go`, `fingerprint_test.go`, `reagree_test.go`; `webapp-test/main.test.js`; mutants in `tools/mutations-playbook-model.json`, `tools/mutations-playbook-cli.json`, `tools/mutations-playbook-plugin-run.json`, `tools/mutations-playbook-aimost.json`, `tools/go-mutations-plugin.json`.
- Code (draft, later slice): the frame headers and their checks in Python and Go, step revisions and their checks (`revision` records, the draft run's marks), the frame digest (masked as D2), the mandate over the revision's `do` and `Allow`, the draft's right and its renewal, `aipb playbook step` and `draft export`, the draft card text; tests for the bounds (an out-of-frame operation, a new step id at the attempt limit, an edit of `Must`, the order, the renewal) and the export.
- Docs: a decision in `docs/decisions.md` with the code; `docs/guide.md` (writing a flexible playbook, choosing a variant, what an allowed edit does and does not, the two re-agreement notes, the contract id for builders); `docs/glossary.md` new terms `mode`, `contract`, `variant`; the check on a decomposed host, VM and application playbook as an end-to-end test without a production operation.
