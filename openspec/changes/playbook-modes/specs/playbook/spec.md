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
An edit of anything else SHALL change the digest and take the path of today: the agreement of the old digest ends, a standing agreement is no longer current, a grant is withdrawn for its whole set (D77), and a running run is offered the re-agreement card, which moves it by the same run id — what is carried and what is proved again is decided by the requirement below.
The tool SHALL NOT treat two different texts as equivalent: only the spans named here are free.

#### Scenario: an explanation is edited, the agreement stands
- **WHEN** a flexible playbook is agreed, then its `say:` lines and its `note` blocks are edited and the new version is published
- **THEN** the version's digest equals the agreed digest, no consent card is ordered, the agreement, the standing agreement and a grant stay, a running run keeps its version, marks, mandate and clocks, and a new run takes the new text
Test: NEW `tests/test_plan_modes.py` (Contract.test_an_explanation_edit_keeps_the_digest_and_the_agreement, Contract.test_an_include_say_and_note_are_free), `mattermost-plugin/server/modes_test.go` (TestModAllowedEditOrdersNoCardAndKeepsRights, TestModAllowedEditLeavesARunningRunOnItsVersionAndItsClocks)

#### Scenario: any other edit changes the contract
- **WHEN** in a flexible playbook the goal, a `do`, an `ensure`, a value, the README, a file or a variant text is edited
- **THEN** the digest changes, the agreement ends and the grant is withdrawn for its set, a running run is offered the re-agreement card, and the carry and the re-check follow the requirement below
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

### Requirement: A variant is chosen on the record, bound to the attempt of a round
A step (a recovery step included) with variants SHALL be unchosen in every new attempt.
An attempt is the working pass of the step inside its round — the round opening where the mandate cap counts its start (D78); a new round, a new attempt (after `wait`), a takeover (`take`), a re-agreement and a choice made again SHALL leave the previous choice without effect while every old record stays in the journal.
A choice SHALL be a journal record carrying the step, the chosen variant, who chose, when, the reason, the run's contract digest, the step's fingerprint, the round and the attempt; a `start` of a variant step SHALL carry its choice in the `start` record and be written in one transition with it (atomic), and a variant step's `start` without a choice of the current attempt SHALL be refused.
`aipb playbook choose <name|run-id> <step> <variant> --why "<reason>"` SHALL be accepted only in the current attempt of the step while it is in hand and not started in it (a started step refuses: its attempt is closed on the record first — `fail` or `wait` — and the next attempt names a variant again); only a performer of the step may choose, a step of several performers only by its holder while it runs; the name SHALL be one the step declares; `--why` is required.
Two concurrent choices or starts SHALL resolve to one admitted transition, the other refused naming the state.
A takeover keeps the attempt's choice and the old holder's later marks are refused.
A `done` SHALL name the variant it proves and SHALL be accepted only for the current attempt's choice — a late `done` of the previous variant is refused, and a change of variant never validates or re-records anything done under another variant.

#### Scenario: a variant chosen at start
- **WHEN** the actor starts a variant step with `--variant repair --why "the previous partial install"` in a plugin run and in a local playbook
- **THEN** the `start` record carries the choice with the round and the digest, the digest is unchanged, `show` prints `chosen: repair`, and the step runs as started
Test: NEW `tests/test_plan_modes.py` (Variants.test_start_with_a_variant_records_the_choice), `mattermost-plugin/server/modes_test.go` (TestModVariantChooseIsRecordedAndChangesNothingElse)

#### Scenario: a choice refused
- **WHEN** a session that is not the step's actor chooses, a variant name the step does not declare is given, no `--why` is given, a choice is made on a step already started in its attempt, and a `start` of a variant step is given with no choice
- **THEN** each is refused, naming the rule, and nothing is written
Test: NEW `tests/test_plan_modes.py` (Variants.test_a_bad_choice_is_refused), `mattermost-plugin/server/modes_test.go` (TestModChoiceOnAStartedStepIsRefused)

#### Scenario: a new round needs a new choice
- **WHEN** a variant step fails with `fix 1` left (a new round), or is marked `wait` and started again (a new attempt), or is taken over by another performer
- **THEN** the previous choice no longer applies: the next `start` without a choice is refused, and with a choice it is recorded anew; the takeover keeps the attempt's choice and refuses the old holder's late `done`
Test: NEW `tests/test_plan_modes.py` (Variants.test_a_new_round_or_attempt_needs_a_new_choice, Variants.test_a_take_keeps_the_choice_and_refuses_the_old_holder), `mattermost-plugin/server/modes_test.go` (TestModLateDoneOfThePreviousVariantIsRefused, TestModTwoConcurrentStartsAdmitOne)

### Requirement: The mandate covers the chosen variant's text only
For a step with variants the command a work command is compared with SHALL be the `do` of the current attempt's chosen variant only; with no choice in the current attempt (a previous attempt's, a previous round's or another variant's choice included) no work command of the step is covered.
A `note` or a `say:` SHALL never be a text the mandate compares a command with: a command written there is not covered.
The mark pattern of the mandate route SHALL take `choose` as a mark verb, and the ai-most plugin `contrib/aimost/playbooks.py` SHALL name it in its mark pattern for the `run=` query; the `why` of a covered answer SHALL name the chosen variant.

#### Scenario: only the chosen variant's command is covered
- **WHEN** a variant step is started with `fresh` and the role asks the mandate for a command of `fresh`, then for a command of `repair`, then for a command written in a `note`, then for a command of the previous attempt after a `wait` and a new start with `repair`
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

### Requirement: A contract edit re-checks what depends on the change and re-binds the run's right
On a re-agreement of a flexible playbook a mark SHALL be carried to the new version only when its step's fingerprint is unchanged, every step in the transitive `after` closure of the step has an unchanged fingerprint, the values the step reads and the files its text names are unchanged between the two versions; otherwise the mark is dropped, the step and everything depending on it are proved again, the independent marks stay and the journal keeps the old and the new records.
A step whose `ensure` changed is proved again; nothing is re-recorded automatically.
A run that began without a go card SHALL be moved by a re-agreement only to a digest for which its role has a current right at the press: the active standing agreement of the playbook at the new digest, else the active grant of the run's role covering the playbook at the new digest; the `reagreed` record then re-binds the run's `standing_id`/`grant_id` to that right.
With no such right the re-agreement card SHALL NOT be ordered, the run stands on its version with `agreement-ended` naming the right to give, and the way forward is a new right and then a re-agreement or a new run.

#### Scenario: a changed object re-checks the dependent steps
- **WHEN** the VMID of a decomposed intake changes — in a value, in a file, or in the text of the step that hands the object over — and the run is re-agreed to the new version
- **THEN** the steps that read it or follow the changed step lose their marks and are proved again, the independent steps keep their marks, and the history holds both versions and everyone's records
Test: NEW `tests/test_plan_modes.py` (Contract.test_a_changed_value_file_or_parent_rechecks_the_dependents), `mattermost-plugin/server/modes_test.go` (TestModDependencyCarryRechecksTheDependents)

#### Scenario: a grant run needs the right of the new digest
- **WHEN** a one-day grant was withdrawn by a contract edit and a run that began under it is looked at with no new grant, then with a new grant of the new digest
- **THEN** with no right no re-agreement card is ordered and the run names the right to give; with the new grant the re-agreement is ordered and re-binds the run's `grant_id` to the new grant
Test: NEW `mattermost-plugin/server/modes_test.go` (TestModReagreeOfAGrantRunNeedsTheNewGrant)

### Requirement: The owner sees the mode, the allowance, and what is agreed
The agreement card of a flexible playbook SHALL carry one line naming the mode and the allowance — that explanations (`say`, `note`) and the choice of a step's variant may change without a new agreement and that the object, the operations and the criteria are agreed as written; a strict playbook's card SHALL be unchanged.
The plan posted into the thread for a flexible playbook SHALL show each step's agreed part (`who`, `after`, the windows, `require`, `do`, `ensure`, `else`, the variants) apart from its explanations (`say`, `note`), with labels made by the tool: a line inside a `say:` or a `note` is rendered as text of that block, so a misleading note cannot pose as the agreed part or as a label.
The consent card of a grant on a set (a one-day grant included) SHALL name each flexible playbook of the snapshot and say that an allowed edit does not withdraw the grant while a contract edit withdraws it for the whole set.
`aipb playbook show`/`render` SHALL print the mode, the variants and the chosen variant; the playbook's page and a run's page SHALL show the mode and the chosen variant of the step in hand.

#### Scenario: a flexible card and a strict card
- **WHEN** a flexible and a strict playbook are asked for agreement
- **THEN** the flexible card carries the mode-and-allowance line and the strict card is byte for byte the card of today
Test: NEW `tests/test_plan_modes.py` (Card.test_a_flexible_card_states_the_allowance_and_a_strict_card_is_unchanged), `mattermost-plugin/server/modes_test.go` (TestModTheAgreementCardOfAFlexiblePlaybookStatesTheAllowance)

#### Scenario: a misleading note stays an explanation
- **WHEN** a step's `note` opens with `Agreed: …` and carries a command
- **THEN** the plan post shows it under the explanations label, the agreed part is unchanged, and the mandate covers nothing from it
Test: NEW `tests/test_plan_modes.py` (Card.test_a_misleading_note_is_shown_as_an_explanation), `mattermost-plugin/server/modes_test.go` (TestModThePlanPostSeparatesAgreedAndExplanations)

#### Scenario: the grant card names flexible playbooks
- **WHEN** a grant is asked for a set of a flexible and a strict playbook for one day
- **THEN** the card names the flexible playbook and says that allowed edits do not withdraw the grant while a contract edit withdraws it for the set
Test: NEW `mattermost-plugin/server/modes_test.go` (TestModTheGrantCardNamesFlexiblePlaybooksAndTheAllowance)

#### Scenario: the tool and the run page show the choice
- **WHEN** `aipb playbook show` and `render --format md` print a flexible playbook, and the run page shows a run of a variant step with a choice
- **THEN** both name the mode, the variants, and the chosen variant of the step in hand
Test: NEW `tests/test_plan_modes.py` (Card.test_show_and_render_name_the_mode_and_the_variants), `mattermost-plugin/server/modes_test.go` (TestModRunDetailNamesTheChosenVariant), `mattermost-plugin/webapp-test/main.test.js` (a run page shows the chosen variant)

### Requirement: A run under way points to the fresher explanations of the same contract
When the latest version of a flexible playbook has the same contract digest and another text than the version a run is on, `aipb playbook show <run-id>` SHALL print one line naming that version and offering `--explanations`, which SHALL print the diff of the explanatory fields between the two versions and say that the object, the operations and the criteria are unchanged; the run's steps, commands and proofs SHALL stay those of its version, and the run page SHALL show the same pointer.

#### Scenario: a run points at fresh explanations without changing
- **WHEN** an allowed edit is published while a run is on the earlier version and `aipb playbook show <run-id>` and `--explanations` are run
- **THEN** the pointer line names the newer version, the diff holds only `say`/`note` changes, and the run keeps the earlier version's steps and commands
Test: NEW `tests/test_plan_modes.py` (Contract.test_a_run_points_to_the_fresh_explanations), `mattermost-plugin/server/modes_test.go` (TestModRunDetailPointsToFreshExplanations)

### Requirement: The tool prints a stable contract identifier for builders
`aipb playbook contract <name|run-id>` and `aipb playbook contract --concept <file> [--values <file>]` SHALL print on standard output the contract identifier — the digest the agreement of that playbook is of, 64 lower-case hex — and exit 0; `--json` SHALL print the contract, its mode and the digest.
The identifier of a flexible playbook is unchanged by an allowed edit and changes when the contract changes.

#### Scenario: a rebuild after an allowed edit leaves the child intact
- **WHEN** a builder writes a parent's contract identifier into a child's `do`, an allowed edit of the parent's `say:` is published, and the child is rebuilt
- **THEN** the parent's contract identifier is unchanged, the child's text and digest are unchanged; an edit of the parent's `do` changes the identifier and the child's text
Test: NEW `tests/test_plan_modes.py` (Contract.test_contract_identifier_is_stable_under_an_allowed_edit_and_changes_with_the_do), `mattermost-plugin/server/modes_test.go` (TestModContractIdentifierOfAVersion)
