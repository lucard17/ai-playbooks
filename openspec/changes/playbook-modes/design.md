# Design — playbook-modes (strict and flexible agreement modes)

## Context

What the person agrees to is bound by a digest: the agreement of a shared playbook, the standing agreement of a concept, the snapshot of a grant, the `sha` of every journal mark and the mandate a go lends all name it.
Digest v2 is the sha256 of `digest v2\n` and one line per file: the concept's bytes, the values, the README, the includes in the order of their lines, then the other files of the concept folder; a plain playbook is one `plan` entry.
The plugin computes the same digest from its stored copies (D50, digest.go), and `conceptDigest` — the digest over the concept, its includes and its files — is what a standing agreement, a grant and a run's currency are keyed on.

The block playbook (`plan_blocks.py` on the tool side, `plan_parse.go` on the plugin side) parses a fenced `playbook` block into the step shape the table format shares: `who`, `after`, `within`, `not-before`, `not-after`, `require`, `do`, `ensure`, `else`, `say`, `when`, loops, conditions, recovery steps.
A step's fingerprint `sfp` is the sha256 of `json.dumps(step minus say, sort_keys, ensure_ascii=False)` — it carries a mark across an edit; the parsed step carries its line number, so an edit that adds or drops a line above a step changes the fingerprint of the steps below.

Every edit withdraws: the agreement ends (the digest changed), a standing agreement no longer covers the digest, a grant is withdrawn for its whole set (D77), a running run is offered a re-agreement card that moves it to the new version (same run id, marks kept by `sfp`), and the steps whose fingerprint changed are proved again.

A long intake decomposed into a host, a VM and an application playbook (a generator builds one playbook per object; a one-day grant covers the set; runs start under `autorun go: none`) needs the opposite for small things: fix a word in the explanation, add a link to the evidence, choose one of two ways of doing a step the person already agreed to.
This change adds a mode for that, chosen by the person at agreement; strict stays the default and is today's behaviour unchanged.

## Decisions

### D1. A mode line, block playbooks only

A block playbook may carry the header line `Mode: strict` or `Mode: flexible` with the other header lines (`Title`, `Goal`, `Approvers`, `Curator`, `Channel`, `Actors`, `Go`, `Go within`, `Agree within`, `Lock`, `Night`, `Tags`).
Without the line the mode is `strict`.
`strict` written out is the same as absent.
`check` refuses any other value (one sentence naming the two), a `Mode:` line written twice, and a `Mode:` line in a table plan (`Mode: is for a playbook written as blocks`).
A concept without a `playbook` block that carries `Mode:` is refused the same way.
The mode is part of the contract under both modes: it is never masked (D2), so a change of the line changes the digest and needs an agreement.
An executor cannot switch a playbook to flexible by an edit: the edit would end the agreement it works under.
A strict playbook is byte for byte what today is: the digest formula, the fingerprints, the cards and the checks do not change because the line exists; a plan without `Mode:` has no `mode` key in its parsed form (the parser vectors stay as they are), and an agreed playbook with no mode reads as strict.

### D2. The contract of a flexible playbook: the masked concept

In a flexible playbook the sha256 that the digest takes for the plan's text is not the sha256 of the bytes but the **contract sha**: `sha256("flexible v1\n" + masked(text))`, where `masked(text)` is the concept text with two things changed and every other byte kept:

- each `say:` line (a field of a step, a condition or a recovery) is cut right after the keyword: the indent and `say:` stay, the words after it and any trailing comment are dropped;
- every `note` block (the `note` line of a step, a condition or a recovery, and all continuation lines indented deeper than it) is removed, lines and line breaks together.

`masked` is computed from the parsed block: the parser exposes the line span of every `say:` line and every `note` block (D3); a text that does not parse has no contract sha — the version is refused as a plan that does not parse, as today.
The flexible `note` is free text, any wording and any links, one first line after the keyword and any number of continuation lines indented deeper; `check` places no rule on its words (it is a section like `do`, and may not carry a command into the plan: see D3).
`note` is refused by `check` in a strict playbook and on a table plan.

The digest entries of a flexible playbook are the entries of digest v2 with one substitution: the sha256 of the entry that carries the plan's text — `concept` for a concept, `plan` for a plain block playbook — and of every `include:` entry is the contract sha of that text.
Values, README, the other files of the concept folder (bytes and executable bit) and the order of the entries stay exactly as digest v2 says.
So a flexible digest is an ordinary digest v2 string of different content; `conceptDigest`, `VersionDigest`, the agreements, the standing agreements, the grants, the runs, the marks and the mandate need no new field, table or migration, and two versions of one contract have one digest.
Both implementations produce the same masked text and the same contract sha; shared vectors (`tests/vectors/flexible-contract.json`) hold texts with `say:` on steps, conditions, recovery and loops, multi-line `note` blocks, an include, a table plan, a strict plan, and the expected contract sha of each.

An edit of anything the mask does not cut changes the contract sha: the headers (the goal included), the proposal's paragraphs, `who`, `after`, the windows, `require`, `do`, `ensure`, `else`, `when`, the conditions of loops and ifs, all variants, the values, the README, the files and the includes outside their `say:`/`note` spans.
The tool never judges that two texts mean the same: the equivalence is the declared spans and nothing else.

### D3. Grammar: `note` and `variant`

`note` is a section of a `step`, a `condition` (`if`) or a `recovery`, as `do` is: `note <first line>` and continuation lines indented deeper than the keyword.
It is parsed into the step's `note` (the same shape as `do`); no value of a run is substituted in it and `check` places no rule on its text, save that it holds no invisible or control character (checked as `say` is, one sentence).

A `step` or a `recovery` of a flexible playbook may declare two or more **variants** instead of its own `do` and `ensure`:

```
step 0400-install
  who:     infra-1
  say:     Install the application
  variant fresh
    do      install the application from the agreed package source
    ensure  the service answers 200 on /healthz
  variant repair
    do      find the missing parts and install only those
    ensure  the service answers 200 on /healthz and the version is the agreed one
  else    stop
```

`variant <name>` opens a block of its own inside the step; its fields are indented deeper than the `variant` line and are `do` and `ensure`, both required, each with its own continuation lines as in a step.
A variant name is `[a-z][a-z0-9_-]*`, at most 24 characters, unique in the step.
`check` refuses: one variant only (`a step with variants names two or more`); a variant block without `do` or without `ensure`; a step with variants that also has a `do` or an `ensure` of its own; a variant in a strict playbook or on a table plan; a variant on a condition (`if`); an unknown field inside a variant.
`require`, `else`, `who`, `say`, `after`, the windows and `note` stay fields of the step, common to its variants.
Variants of a loop body are unrolled with the loop as every field is.
In the parsed step the variants are `variants`: an object `{name: {"do": …, "ensure": …}}` in source order of the names; the parsed shape is shared with the plugin by the same parser vectors.

### D4. The flexible fingerprint

In a flexible playbook `sfp` is `sha256` of `pyJSON(step minus say, note, line)` — the parsed step without the two explanatory fields and without its line number.
Every other field (variants included) is in it: an edit of a variant's text, of `do`, `ensure`, `who` or `else` changes the fingerprint of that step; an edit of an explanation above a step, which moves its line number, changes no fingerprint.
In a strict playbook `sfp` is as today (`step minus say` only, the line number included).
The mode decides the formula; a mark's `sfp` and the `sfp` a version computes are compared within one playbook whose mode the contract keeps (a switch of the mode is a new digest, so no mark crosses modes).
Both implementations share the canonical JSON writer and vectors with the expected fingerprints (strict pinned as today; flexible with the line shifted).

### D5. What an allowed edit does, and what it does not

A version of a flexible playbook whose digest equals the digest an agreement is of is **an allowed edit** — the contract is unchanged.
Publish and git import accept it as a new version (the text differs; a version with the same text as the latest is refused as today) and keep both texts in the version history; the newer number carries the newer text and is the version a run started later takes.
For an allowed edit:
- no consent card is ordered (the digest keeps its agreement: the rule "an edit to a digest that has an active agreement orders nothing" already says it);
- a standing agreement and a grant stay active: the snapshot's digest of the playbook is the same, so `set_digest` is the same, the grant is not withdrawn (D77 withdraws a grant when a playbook's digest differs from the snapshot's — here it does not);
- a run under way stays on its version; the agreement of its digest stands, so no re-agreement card is ordered (`offerReagree` answers nothing), its marks pass, its mandate is answered as before;
- no clock moves: a term (`until`) of a standing agreement or a grant, a step's `within` counted from its round, the two hours of a go and a card's life stay what they were; a withdrawal works exactly as before;
- no mark is lost: the digest is unchanged and the flexible fingerprint ignores the moved lines.
A run started later takes the newest version; an allowed edit changes not the digest that rights and marks are bound to.

A **contract edit** — any edit that changes the digest — is the path of today: the agreement of the old digest ends, a standing agreement no longer covers it, a grant is withdrawn for the whole of its set (D77), a running run is offered the re-agreement card that moves it to the new version by the same run id: marks whose `sfp` is unchanged stay, a step whose content changed goes back to waiting and is proved again.
A step whose `ensure` changed has another `sfp`, so its proof does not carry; a step whose `note` or `say:`, or whose line number in a flexible playbook, changed carries its mark.
Nothing is re-recorded automatically and no proof is copied to a new step: the actor marks again after the card's ✅.

### D6. Variants are chosen by the step's actor, once at a time, on the record

A step (a recovery step included) with variants cannot be started without a choice.
Two commands make a choice:
- `aipb playbook start <name|run-id> <step> --variant <name> --why "<reason>"` — chooses and starts in one act;
- `aipb playbook choose <name|run-id> <step> <name> --why "<reason>"` — changes the choice while the step is its step in hand and not done (before its start it names the variant the `start` will then use; while it runs, it changes the way; on a done, stopped or skipped step it is refused).

Rules, the same for a local playbook and a plugin run:
- only a performer of the step (`who`) may choose, and for a step of several performers only its holder while it runs, as marks are;
- the step must be its step in hand (after its `after` are done or skipped, its window open as for `start`; a `choose` before the step is in hand is refused as `start` would be);
- the name must be one the step declares (`the step has no variant <name>: <the declared ones>`); a step without variants refuses `--variant`/`choose` (`the step has no variants`);
- `--why` is required (`missing`), as for `fail` and `stop`; it is recorded.

A choice is a journal record: `{"ev": "variant", "step": <step>, "value": "<name>", "why": "<reason>", "by": <actor>, "sid": …, "sha": <digest of the agreement>, "sfp": <fingerprint of the step>, "t": …, "via": …}` on the tool side, and on the plugin's side the same fields in the run's journal (`run-events` / the derived flow), carrying the real account and the press record where a mark carries it.
Every choice stays in the journal: the history names who chose what, when and why.
The last `variant` record of the step is its current choice; `show <run-id>` and `show <name>` print `chosen: <name>` for a step that has one and the declared variants of a step that has none chosen yet; `show --card` and the post of the step into the thread show all variants as written.
A choice is a mark of the run for the step: the mandate route accepts `aipb playbook choose <run-id> <step> <name> …` as a mark (no shell control), and `start --variant` is the `start` mark it already knows.
Choosing a variant is not a contract edit: the plan text, the digest and the marks already given stay; no card is ordered.

### D7. The mandate covers the chosen variant, and nothing else

For a step with variants, what the mandate compares a work command with is the `do` of the **chosen variant** — the last `variant` record of the step, or the `--variant` of its `start`; with no choice the step has no `do` to compare and no work command is covered (its marks are: the `start --variant` and a `choose` are marks of the step).
The `do` of a variant that was not chosen is never covered, and a `note` is never covered: the text a mandate reads is the chosen variant's `do` and nothing written in a `note` or a `say:`.
The `why` of a covered answer names the variant: `the go of run <id> (step <step>, @<by>) covers the command: step's command (variant <name>)`.
The mark pattern of the route accepts `choose` as a mark verb (`aipb playbook (start|done|fail|wait|stop|decide|choose) <run-id> <step> …`); the ai-most plugin `contrib/aimost/playbooks.py` (version 0.5.0) names `choose` in its mark pattern for the `run=` query the same way it names the other verbs.

### D8. The owner sees the mode and the allowance

The agreement card of a flexible playbook carries one line that names the mode and what it allows: `Mode: flexible — explanations (say, note) and the choice of a step's variant may change without a new agreement; anything else needs one.`
— as a card line within the card's limits, and the variants with their `say:` lines are in the plan text posted in the thread as they are written.
A strict playbook's card is unchanged.
`aipb playbook show` prints `Mode: flexible` (nothing for strict), a step's variants and its chosen variant; `aipb playbook render --format md` prints them too; the playbook's page and a run's page show the mode and the chosen variant of the step in hand (the webapp renders what the plan gives it today; the chosen variant is added to the step's view).
`check` reports a flexible playbook in one line: `Mode: flexible — N variants in M steps`.

## Alternatives

- Digest over the parsed plan instead of the masked text: the prose of the proposal (rollback, risks) and the headers would drop out of the contract or need a second hash; masking only the declared spans keeps every byte not declared an explanation in the agreement.
- A flag outside the plan (`playbook.flexible` in config, a property of the shared record): the mode would not be under the person's agreement and an executor could flip it.
- Equivalence by normalising two texts (whitespace, reordered words, a renamed value): the contract forbids guessing equivalence — a text that is not the masked text is another contract.
- Advancing runs under way to the newest allowed version automatically: the digest is the same and no right changes; a run keeps the version it was started on and shows its text, and a later run takes the new one.
- One new digest head (`flexible v1`) for the whole digest: agreements, rights and runs key on digest v2 strings from both implementations; the masked text inside the existing head keeps them working without a migration.

## Risks

- Two parsers must mask the same spans: a divergence gives different digests in the tool and the plugin and a publish refused as a mismatch.
  The shared vectors of the masked text and the contract sha are the guard; the parser vectors carry `note` and `variants` for both sides.
- An author who puts operative words into a `note` or a `say:`: they are explanations and are free to change, and the mandate never covers them; the guide says what belongs to `do` and `ensure`.
- A variant step without a choice has no covered work command: the actors are told `the step has variants: choose one` when the step becomes ready (the ready notice names the variants).
- Two version numbers share one digest (allowed edits): a place that assumes a digest names one version would be wrong; the tests walk publishing an allowed edit and starting a run on either version.
- A switch from strict to flexible is a new digest: a playbook whose agreement or grant is active is not switched silently; the person agrees the flexible version (and with it the mode) on its card.
- The line number leaves `sfp` only in a flexible playbook: a strict playbook's documented behaviour (a moved line changes the fingerprint) stays and is pinned by the strict vectors.
