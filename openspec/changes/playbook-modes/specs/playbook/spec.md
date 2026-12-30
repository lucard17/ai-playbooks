# Playbook — delta for `playbook-modes`

## ADDED Requirements

### Requirement: A block playbook has an agreement mode
A block playbook MAY carry the header line `Mode: strict` or `Mode: flexible`; without the line, and with `strict`, the playbook is strict.
`check` SHALL refuse any other value, a repeated line and a `Mode:` line in a table plan or a concept without a `playbook` block.
The mode is part of the agreed content: `aipb playbook show` SHALL print `Mode: flexible` for a flexible playbook and nothing for a strict one, and an edit of the line SHALL change the digest as any other edit of the contract does; no session can switch the mode without the person's agreement.
A strict playbook SHALL keep the digest, the fingerprint, the cards, the checks and the grammar of today byte for byte; the line adds no key to the parsed form of a plan that does not carry it.

#### Scenario: a mode the check refuses
- **WHEN** a table plan carries `Mode: flexible`, a block playbook carries `Mode: fast`, and another carries the line twice
- **THEN** `check` fails on each, naming the line; a block playbook without the line passes as strict
Test: NEW `tests/test_plan_modes.py` (Mode.test_mode_is_refused_on_a_table_plan_and_on_a_bad_value), `tests/test_vectors.py` (ParseModes)

#### Scenario: strict stays as today
- **WHEN** a block playbook with no `Mode:` line is parsed, digested, fingerprinted and shown
- **THEN** its digest, its step fingerprints and its parsed form are the ones of the reference vectors of today
Test: NEW `tests/test_plan_modes.py` (Mode.test_strict_form_digest_and_fingerprint_are_unchanged)

### Requirement: A flexible playbook binds its contract, and its explanations are free
For a flexible playbook the sha256 that the digest takes for the plan's text and for every `include:` entry SHALL be the contract sha `sha256("flexible v1\n" + <the text with each say: line cut right after the keyword and each note block dropped>)`; every other entry of digest v2 (the values, the README, the other files of the concept folder, their bytes and executable bit, the order and the paths) stays as it is.
A table plan and a strict playbook take the sha256 of the bytes as today.
A `note` block (the `note` line of a step, a condition or a recovery and every continuation line indented deeper than it) is free text; `check` SHALL refuse it in a strict playbook and on a table plan, and SHALL place no rule on its words beyond no invisible or control character.
A version of a flexible playbook whose digest equals the digest an agreement is of SHALL be an allowed edit: its publish orders no consent card, it leaves a standing agreement and a grant active, a run under way stays on its version with its marks and its mandate as they were, and no term, window, round or card life is reset; a run started later takes the newest version.
An edit of anything else SHALL change the digest and take the path of today: the agreement of the old digest ends, a standing agreement is no longer current, a grant is withdrawn for its whole set (D77), and a running run is offered the re-agreement card, which moves it by the same run id — the marks whose fingerprint is unchanged stay and the rest are proved again, nothing is re-recorded automatically.
The tool SHALL NOT treat two different texts as equivalent: only the spans named here are free.

#### Scenario: an explanation is edited, the agreement stands
- **WHEN** a flexible playbook is agreed, then its `say:` lines and its `note` blocks are edited and the new version is published
- **THEN** the version's digest equals the agreed digest, no consent card is ordered, the agreement, the standing agreement and a grant stay, a running run keeps its version, marks, mandate and clocks, and a new run takes the new text
Test: NEW `tests/test_plan_modes.py` (Contract.test_an_explanation_edit_keeps_the_digest_and_the_agreement, Contract.test_an_include_say_and_note_are_free), `mattermost-plugin/server/modes_test.go` (TestModAllowedEditOrdersNoCardAndKeepsRights, TestModAllowedEditLeavesARunningRunOnItsVersionAndItsClocks)

#### Scenario: any other edit changes the contract
- **WHEN** in a flexible playbook the goal, a `do`, an `ensure`, a value, the README, a file or a variant text is edited
- **THEN** the digest changes, the agreement ends and the grant is withdrawn for its set, a running run is offered the re-agreement card, its marks whose fingerprint is unchanged stay and a step whose `ensure` changed goes back to waiting
Test: NEW `tests/test_plan_modes.py` (Contract.test_a_contract_edit_changes_the_digest), `mattermost-plugin/server/modes_test.go` (TestModAContractEditReasksAndWithdrawsTheGrant, TestModAContractEditKeepsTheRunAndItsValidMarks)

#### Scenario: a repeated allowed edit in one case
- **WHEN** a flexible playbook gets three allowed edits in a row and then one contract edit
- **THEN** the digest is the same through the three, the agreement stands, and the contract edit ends it once
Test: NEW `tests/test_plan_modes.py` (Contract.test_repeated_allowed_edits_then_one_contract_edit)

### Requirement: A step of a flexible playbook may declare variants
A `step` or a `recovery` of a flexible playbook MAY declare two or more `variant <name>` blocks instead of its own `do` and `ensure`; each variant carries both `do` and `ensure`, indented deeper than its `variant` line; a name SHALL match `[a-z][a-z0-9_-]*`, at most 24 characters, and be unique in the step.
`check` SHALL refuse one variant only, a variant without `do` or `ensure`, a step with variants that has a `do` or an `ensure` of its own, a variant in a strict playbook, on a table plan or on an `if`.
The parsed step SHALL carry `variants` as `{name: {"do": …, "ensure": …}}` in the name order of its source; the shared parser vectors SHALL keep the tool and the plugin equal.

#### Scenario: a step with variants passes the check
- **WHEN** a flexible playbook has a step with two variants, each with a `do` and an `ensure`, a common `who:`, `say:` and `else`
- **THEN** `check` passes, `show` and `render` list the variants, and the post of the step into the thread holds them as written
Test: NEW `tests/test_plan_modes.py` (Variants.test_variants_parse_check_and_show), `tests/test_vectors.py` (ParseModes)

#### Scenario: a variant the check refuses
- **WHEN** a flexible step has one variant only, a variant without `ensure`, a step-level `do` beside variants, or the same name twice; and a strict step carries a variant
- **THEN** `check` fails on each, naming the variant and the rule
Test: NEW `tests/test_plan_modes.py` (Variants.test_a_bad_variant_is_refused)

### Requirement: A variant is chosen on the record by the step's actor
A step with variants SHALL NOT be started without a choice: `aipb playbook start <name|run-id> <step> --variant <name> --why "<reason>"` chooses and starts, and `aipb playbook choose <name|run-id> <step> <name> --why "<reason>"` chooses while the step is its step in hand and is not done.
Only a performer of the step may choose, a step of several performers only by its holder while it runs; the name SHALL be one the step declares; `--why` is required.
A choice SHALL be a journal record carrying the step, the chosen variant, who chose, when, the reason, the agreement's digest and the step's fingerprint; every choice stays in the history and the last one is the step's current choice.
`show` SHALL print the declared variants and the current choice.
Choosing is no contract edit: the digest, the marks already given and every card stay.
A step with variants SHALL be proved against the chosen variant's `ensure`; its `done` is refused with no choice.

#### Scenario: a variant chosen at start
- **WHEN** the actor starts a variant step with `--variant repair --why "the previous partial install"` in a plugin run and in a local playbook
- **THEN** the journal holds the `variant` record and the `start`, the digest is unchanged, `show` prints `chosen: repair`, and the step runs as started
Test: NEW `tests/test_plan_modes.py` (Variants.test_start_with_a_variant_records_the_choice), `mattermost-plugin/server/modes_test.go` (TestModVariantChooseIsRecordedAndChangesNothingElse)

#### Scenario: a choice refused
- **WHEN** a session that is not the step's actor chooses, and a variant name the step does not declare is given, and a choice is made after the step is done, and no `--why` is given
- **THEN** each is refused, naming the rule and nothing is written
Test: NEW `tests/test_plan_modes.py` (Variants.test_a_bad_choice_is_refused)

#### Scenario: the choice changes while the step runs
- **WHEN** the holder of a running variant step calls `choose … fresh --why "…"`
- **THEN** a second `variant` record is appended with its author and reason, `show` prints the new choice, and the step's mark still stands
Test: NEW `tests/test_plan_modes.py` (Variants.test_a_choice_changed_while_the_step_runs)

### Requirement: The mandate covers the chosen variant's text only
For a step with variants the command a work command is compared with SHALL be the `do` of the chosen variant only; with no choice no work command of the step is covered.
A `note` or a `say:` SHALL never be a text the mandate compares a command with: a command written there is not covered.
The mark pattern of the mandate route SHALL take `choose` as a mark verb, and the ai-most plugin `contrib/aimost/playbooks.py` SHALL name it in its mark pattern for the `run=` query; the `why` of a covered answer SHALL name the chosen variant.

#### Scenario: only the chosen variant's command is covered
- **WHEN** a variant step is chosen `fresh` and the role asks the mandate for a command of `fresh`, then for a command of `repair`, then for a command written in a `note`, then before any choice
- **THEN** the first is covered and its `why` names `variant fresh`; the other three are refused with the reason of the refusal
Test: NEW `mattermost-plugin/server/modes_test.go` (TestModMandateCoversTheChosenVariantOnly, TestModMandateCoversNothingBeforeAChoice, TestModMandateNeverCoversANote), `tests/test_aimost_plugin_playbooks.py` (PlaybooksPlugin.test_a_choose_mark_names_its_run)

#### Scenario: a mark of a choice passes the mandate
- **WHEN** the role's bot sends `aipb playbook choose run-… 0400-install fresh --why "…"` and asks the mandate for it
- **THEN** the command is a mark of the run for the step and is covered as marks are
Test: NEW `mattermost-plugin/server/modes_test.go` (TestModMandateCoversTheChooseMark)

### Requirement: In a flexible playbook a step's fingerprint leaves out its line
In a flexible playbook a step's fingerprint `sfp` SHALL be the sha256 of the step's canonical JSON without `say`, `note` and its line number; every other field, its variants included, stays in it.
In a strict playbook the fingerprint stays as today (without `say`, the line number included).

#### Scenario: an edit above a step keeps its mark
- **WHEN** a flexible playbook has a step marked done, then lines are added above it by an explanation edit and the version is published
- **THEN** the step's fingerprint is unchanged, its mark stays and the run does not stand; the same edit in a strict playbook changes the fingerprint below and drops that mark
Test: NEW `tests/test_plan_modes.py` (Fingerprint.test_a_line_shift_keeps_a_mark_in_flexible_and_not_in_strict), `mattermost-plugin/server/modes_test.go` (TestModFingerprintIgnoresTheLineInFlexible)

### Requirement: The owner sees the mode and the allowance
The agreement card of a flexible playbook SHALL carry one line naming the mode and the allowance — that explanations (`say`, `note`) and the choice of a step's variant may change without a new agreement and that anything else needs one — and the plan text posted in the thread holds the variants with their `say:` lines as written; a strict playbook's card SHALL be unchanged.
The playbook's page and a run's page SHALL show the mode and the chosen variant of the step in hand.

#### Scenario: a flexible card and a strict card
- **WHEN** a flexible and a strict playbook are asked for agreement
- **THEN** the flexible card carries the mode-and-allowance line and the strict card is byte for byte the card of today
Test: NEW `tests/test_plan_modes.py` (Card.test_a_flexible_card_states_the_allowance_and_a_strict_card_is_unchanged), `mattermost-plugin/server/modes_test.go` (TestModTheAgreementCardOfAFlexiblePlaybookStatesTheAllowance), `mattermost-plugin/webapp-test/main.test.js` (a run page shows the chosen variant)

#### Scenario: the tool and the run page show the choice
- **WHEN** `aipb playbook show` and `render --format md` print a flexible playbook, and the run page shows a run of a variant step with a choice
- **THEN** both name the mode, the variants, and the chosen variant of the step in hand
Test: NEW `tests/test_plan_modes.py` (Card.test_show_and_render_name_the_mode_and_the_variants), `mattermost-plugin/server/modes_test.go` (TestModRunDetailNamesTheChosenVariant)
