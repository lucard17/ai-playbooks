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
An active agreement record SHALL cover every version of the playbook whose digest equals the agreed digest while the record is active, and a version of a flexible playbook whose digest equals the digest an agreement is of SHALL be an allowed edit: its publish orders no consent card, it leaves a standing agreement and a grant active, a run under way stays on its version with its marks and its mandate as they were, and no term, window, round or card life is reset; a run started later takes the newest version.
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
`check` SHALL refuse one variant only, a variant without `do` or `ensure`, a step with variants that has a `do` or an `ensure` of its own, a variant in a strict playbook, on a table plan or on an `if`, and a variant step whose `who:` names a person or holds a value (a variant step is done by a role or a bot, not by a person or a value).
The parsed step SHALL carry `variants` as `{name: {"do": …, "ensure": …}}` in the name order of its source; the shared parser vectors SHALL keep the tool and the plugin equal.

#### Scenario: a step with variants passes the check
- **WHEN** a flexible playbook has a step with two variants, each with a `do` and an `ensure`, a common `who:`, `say:` and `else`
- **THEN** `check` passes, `show` and `render` list the variants, and the post of the step into the thread holds them as written
Test: NEW `tests/test_plan_modes.py` (Variants.test_variants_parse_check_and_show), `tests/test_vectors.py` (ParseModes)

#### Scenario: a variant the check refuses
- **WHEN** a flexible step has one variant only, a variant without `ensure`, a step-level `do` beside variants, or the same name twice; and a strict step carries a variant
- **THEN** `check` fails on each, naming the variant and the rule
Test: NEW `tests/test_plan_modes.py` (Variants.test_a_bad_variant_is_refused)

### Requirement: A variant choice belongs to an attempt of a round
A step (a recovery step included) with variants has a preliminary choice and an attempt's variant.
A `choose` is a preliminary choice: a journal record naming the step, the variant, who chose, when, the reason, the run's contract digest, the step's fingerprint and the round; it applies only to that step's next `start` in the same round and is dropped by another `choose`, a `take`, a `wait`, a new round or the `start` that uses it.
An attempt is one `start` of the step; its number is the ordinal of that start among the starts of that step in the run and is never reused; the `start` record carries the attempt's variant (from `--variant`, or the preliminary choice when `--variant` is not given), its round, its attempt number and the reason, written in one transition with the start (atomic).
A `start` of a variant step with neither a `--variant` nor a preliminary choice SHALL be refused.
The attempt's variant stays for the whole attempt: a `take` keeps the attempt and its variant and refuses the old holder's later marks; only a new `start` opens a new attempt, and every start — after a `fail` with `fix` remaining (a new round), a loop pass, a recovery, a `wait` — needs its own variant.
A started step SHALL refuse `choose`: the attempt is closed on the record first (`fail` or `wait`) and the next attempt names its variant again.
Only a performer of the step may choose or start, a step of several performers only its holder while it runs; the name SHALL be one the step declares; `--why` is required.
`done`, `fail` and `wait` of a variant step SHALL name the attempt they close and its variant and SHALL be accepted only when both are the step's current open attempt and that attempt's variant (`the step is in attempt N: a mark of attempt M is refused`); a late `done` of an earlier attempt is refused even when the same actor chose the same variant name again in the next attempt, and a change of variant never re-records or validates anything done under another variant.
A second `choose` in the same round SHALL replace the earlier preliminary choice (the later record is the choice of the round); two concurrent `start` SHALL admit one, the other refused naming the state, and a `choose` racing a `start` or a `take` SHALL be refused by the state.

#### Scenario: a variant chosen at start
- **WHEN** the actor starts a variant step with `--variant repair --why "the previous partial install"` in a plugin run and in a local playbook
- **THEN** the `start` record carries the variant, the round, the attempt number and the reason, the digest is unchanged, `show` prints `chosen: repair` and `attempt 1`, and the step runs as started
Test: NEW `tests/test_plan_modes.py` (Variants.test_start_with_a_variant_records_the_choice), `mattermost-plugin/server/modes_test.go` (TestModVariantChooseIsRecordedAndChangesNothingElse)

#### Scenario: a choice refused
- **WHEN** a session that is not the step's actor chooses, a variant name the step does not declare is given, no `--why` is given, a choice is made on a step already started in its attempt, and a `start` of a variant step is given with no choice
- **THEN** each is refused, naming the rule, and nothing is written
Test: NEW `tests/test_plan_modes.py` (Variants.test_a_bad_choice_is_refused), `mattermost-plugin/server/modes_test.go` (TestModChoiceOnAStartedStepIsRefused)

#### Scenario: a new attempt needs its own variant, and a late done is refused even for the same name
- **WHEN** a variant step fails with `fix 1` left (a new round), or is marked `wait` and started again, or is taken over by another performer; and a `done` of attempt 1 is sent after attempt 2 started with the same variant by the same actor
- **THEN** the next `start` without a choice is refused; the take keeps the attempt and its variant and refuses the old holder's late `done`; the late `done` of attempt 1 is refused and written nowhere even though attempt 2 chose the same variant
Test: NEW `tests/test_plan_modes.py` (Variants.test_a_new_round_or_attempt_needs_a_new_choice, Variants.test_a_late_done_of_the_same_variant_name_is_refused, Variants.test_a_take_keeps_the_attempt_and_refuses_the_old_holder), `mattermost-plugin/server/modes_test.go` (TestModLateDoneOfThePreviousAttemptIsRefused, TestModTwoConcurrentStartsAdmitOne)

### Requirement: The mandate covers the attempt's variant text only
For a step with variants the command a work command is compared with SHALL be the `do` of the variant of the step's current attempt only — the variant its `start` named; with no attempt open (the step is not started) no work command of the step is covered, a preliminary `choose` notwithstanding.
A previous attempt's or another variant's text is never covered, and a `note` or a `say:` SHALL never be a text the mandate compares a command with: a command written there is not covered.
The mark pattern of the mandate route SHALL take `choose` as a mark verb, and the ai-most plugin `contrib/aimost/playbooks.py` SHALL name it in its mark pattern for the `run=` query; the `why` of a covered answer SHALL name the variant.

#### Scenario: only the attempt's variant command is covered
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

#### Scenario: the contract identifier of a standalone flexible playbook equals its digest
- **WHEN** `aipb playbook contract` is asked of a standalone flexible `playbook.md` with no values and no neighbouring files, printed and with `--json`
- **THEN** the printed contract identifier equals the digest of that playbook, and both `contract` and `digest` in `--json` are that string
Test: NEW `tests/test_plan_modes.py` (Contract.test_contract_and_digest_are_equal_for_a_standalone_flexible_playbook)

#### Scenario: a rebuild after an allowed edit leaves the child intact
- **WHEN** a builder writes a parent's contract identifier into a child's `do`, an allowed edit of the parent's `say:` is published, and the child is rebuilt
- **THEN** the parent's contract identifier is unchanged, the child's text and digest are unchanged; an edit of the parent's `do` changes the identifier and the child's text
Test: NEW `tests/test_plan_modes.py` (Contract.test_contract_identifier_is_stable_under_an_allowed_edit_and_changes_with_the_do), `mattermost-plugin/server/modes_test.go` (TestModContractIdentifierOfAVersion)

### Requirement: A draft playbook agrees a frame, and its steps are step revisions
A block playbook MAY carry `Mode: draft`.
A draft's agreement SHALL bind its frame and not its steps: the ordinary headers (`Title`, `Goal`, `Approvers`, `Curator`, `Channel`, `Actors`, `Go`, `Go within`, `Agree within`, `Lock`, `Night`, `Tags`), the concept's values, README, files and includes, and the frame headers `Author: <actor>`, `Performers: <actor>, …`, `Allow <name>: <words>` (one or more; `*` stands for exactly one word; the name is `[a-z][a-z0-9-]*`, unique; the program, its subcommand, the target and the profile are literal words and never `*`; a word that fills a `*` SHALL be one of the frame's declared values — the concept's `values` and the pattern's literals; a command matching two different `Allow` names is ambiguous and refused), `Order: <name>, …` (optional; the order of the allowed operations; an earlier operation is proved done only by the `done` marks of completed steps' current revisions, their `do` commands that match it — a command named in `else`, `require` or `ensure` is a check, not a proof), `Once: <name>, …` (optional; the `Allow` names that are one-time in the whole draft run; a name not listed stays repeatable), `Require: <condition>` (optional, repeatable), `Must: <criterion>` (one or more, each checkable as a step's `ensure`), `Attempts: <N>` (1 to 99; every `start` is one attempt; repeated commands inside one attempt are not new attempts).
The frame digest SHALL be `sha256("draft v1\n" + <the concept text with every statement of the playbook block dropped>)`; a step revision and a step edit change no frame digest, and any edit of the frame changes it and takes the path of a contract edit.
A draft's steps SHALL exist as immutable journal records — revisions (`ev: revision`, the step id, the revision number, the step's text, its fingerprint, who recorded it, the time) — recorded before the step is started, in the same transition as the author's start; no publication is made per step.
A performer starts a recorded revision naming it (`--rev`), with no text; text sent with that start is refused.
A revision cannot be recorded while the step has an open attempt (a start not yet closed by `done`, `fail` or `wait`).
A changed step is a new revision; the old records stay; a changed revision re-opens the step and re-checks the steps that depend on it (the transitive `after` closure and the values and files they rest on — the D6 rule), independent marks stay.
Only a session of the frame's `Author:` may record a revision.
The draft SHALL use the existing GO and grant as its right; the card of a draft SHALL state that it is a draft and show the frame.
An expired or withdrawn right SHALL stop execution (the mandate refuses, the marks name the right), keep the history and local editing; a new standing agreement or grant of the same frame digest SHALL re-bind the same run at its next accepted mark and continue it — the `Attempts` count does not reset.
`aipb playbook draft finish <run-id>` SHALL record the draft's completion with one evidence per `Must:` criterion and no press of the person; it SHALL be refused naming the criterion that lacks evidence, or while a step is in an open attempt.
`aipb playbook draft export <name|run-id> <dir>` SHALL write the draft as a concept and values for `check` and a separate publication, carrying every `Must:` criterion as a checkable `ensure` and no right and no mark to the new playbook; the export changes no record and SHALL work with open steps (it does not close the run).

#### Scenario: a step revision inside the frame needs no press
- **WHEN** a draft is agreed with `Author:`, `Performers:`, `Allow probe: bin/dedic-ssh 19511041 hostname -s`, `Must:` and `Attempts: 2`, and the author writes the step and starts it
- **THEN** the revision is recorded with the start, no card is ordered, the frame digest is unchanged, and a second step added later is recorded the same way
Test: NEW `tests/test_plan_modes.py` (Draft.test_a_revision_inside_the_frame_is_recorded_with_the_start), `mattermost-plugin/server/modes_test.go` (TestDraftARevisionInsideTheFrameNeedsNoPress)

#### Scenario: an operation outside the allowance
- **WHEN** a revision of that draft names `bin/dedic-bootstrap`, a bare `ssh` or `qm`, an extra option, another service or host, a `*` word outside the frame's values, a pattern that puts `*` in the program, the subcommand, the target or the profile, or a command matching two different `Allow` names, and when the author edits the frame's `Allow`, `Must` or `Order`
- **THEN** the revision is refused naming the operation or rule and no frame digest change happens for it; a frame edit changes the digest and orders the person's consent with the diff
Test: NEW `tests/test_plan_modes.py` (Draft.test_an_operation_outside_the_allowance_is_refused, Draft.test_a_pattern_keeps_the_program_target_and_profile_literal, Draft.test_an_ambiguous_allow_match_is_refused, Draft.test_a_frame_edit_changes_the_digest), `mattermost-plugin/server/modes_test.go` (TestDraftAnOutOfFrameOperationIsRefused, TestDraftAPatternKeepsTheProgramLiteral, TestDraftAmbiguousAllowIsRefused, TestDraftAFrameEditOrdersTheCard)

#### Scenario: the attempt limit is the object's
- **WHEN** the draft's `Attempts: 2` is spent by two starts, then a new step id is written and started, and then the right is renewed and the step is started again
- **THEN** the start of the new step and the start after the renewal are refused at the limit; a command run again inside one open attempt adds no attempt
Test: NEW `tests/test_plan_modes.py` (Draft.test_a_new_step_id_does_not_reset_the_attempt_limit, Draft.test_only_starts_count_attempts), `mattermost-plugin/server/modes_test.go` (TestDraftAttemptsLimitIsForTheWholeDraft, TestDraftOnlyStartsCountAttempts)

#### Scenario: two starts and the stale revision
- **WHEN** the author starts the step with its text, then a performer starts the same step naming the revision, then a performer sends a start with other text or an old `rev`, and when the author tries to record a new revision while an attempt is open
- **THEN** the performer's start of the fixed revision runs the recorded text with no text accepted from the performer; the other text and the old `rev` are refused naming the current revision; the new revision is refused until the attempt is closed
Test: NEW `tests/test_plan_modes.py` (Draft.test_a_performer_starts_the_fixed_revision_with_no_text, Draft.test_a_stale_revision_or_text_is_refused), `mattermost-plugin/server/modes_test.go` (TestDraftPerformerStartsTheFixedRevision, TestDraftStaleRevisionIsRefused, TestDraftNoNewRevisionWhileAnAttemptIsOpen)

#### Scenario: the right ends and is renewed
- **WHEN** the draft's grant expires or is withdrawn, then a new grant of the same frame digest is given
- **THEN** the mandate refuses and the marks name the right; the history stays; the same run re-binds to the new grant at its next accepted mark and continues with its done steps
Test: NEW `tests/test_plan_modes.py` (Draft.test_right_end_and_renewal_rebind_the_same_run), `mattermost-plugin/server/modes_test.go` (TestDraftRightEndsAndRenewsTheSameRun)

#### Scenario: completion with an evidence per criterion
- **WHEN** `aipb playbook draft finish` is sent with an evidence for every `Must:` criterion but one, and then with all of them
- **THEN** the first is refused naming the missing criterion and records nothing; the second is recorded with no card for the person
Test: NEW `tests/test_plan_modes.py` (Draft.test_finish_needs_an_evidence_per_criterion), `mattermost-plugin/server/modes_test.go` (TestDraftFinishNeedsEveryEvidence)

#### Scenario: export to a template
- **WHEN** `aipb playbook draft export` writes the draft after two revisions, and again while a step is open
- **THEN** the folder holds a concept and values that pass `check`, the draft frame headers are left out, every `Must:` criterion is a checkable `ensure`, and nothing of the draft's agreement, grant or marks is carried to the new playbook; the export changes no record and leaves the open step open
Test: NEW `tests/test_plan_modes.py` (Draft.test_export_writes_a_checked_concept_and_carries_no_marks, Draft.test_export_keeps_the_criteria_as_ensure_and_closes_nothing)

### Requirement: The frame bounds are checked on every revision and on the mandate
On recording a revision the plugin SHALL check: the step's `who:` is one of the frame's `Performers:`; every operation of the revision — each backticked command of `do`, `require`, `ensure` and `else` — matches exactly one `Allow` pattern of the frame (the same words, `*` one word; the program, subcommand, target and profile literal; a `*` word from the frame's values; a command matching two `Allow` names ambiguous and refused); the operations used respect the frame's `Order:` against the live evidence of the `done` marks of completed steps' current revisions (a command named in `else`, `require` or `ensure` does not count as a completed operation); the run's attempts are below `Attempts:` (for the whole draft, a new step id not resetting it; only `start` records count, repeated commands inside one attempt are not new attempts); the session is the frame's `Author:`; the step has no open attempt.
On the mandate a work command of a draft step SHALL be covered only when the role's step in hand is that step, the right is current, the command matches the current revision's `do` as a flexible step does, matches one `Allow` pattern of the frame, and the frame's `Order:` still holds for that operation against the live evidence (a step re-opened by a new revision drops its proof); a `note` or a `say:` never covers a command, and a command of the revision's `do` outside `Allow` is refused naming the bound.
For an operation listed in `Once:` the mandate route SHALL have two separate actions: the check (no reserve) validates the bounds and answers covered or the reason, recording nothing; the reserve (`reserve` set, called immediately before the run) re-validates and in one transaction records the permit (`permit`: the operation, step, revision, role and time), covered only when no permit for that operation exists in the run.
Two concurrent reserves SHALL yield one permit, the other refused naming the holder; a reserve whose reply is lost leaves the permit recorded and blocks the next reserve the same way; a refused request or a repeatable operation records no permit.
A revision SHALL use at most one one-time operation (a distinct `Once` name); a revision naming two is refused by the check and the reserve.
The permit is settled by the step's outcome: `done` closes it for good; `fail` or `wait` allows a new reserve only when the evidence shows the operation did not take place and within `Attempts:`; while the outcome is unknown the actor SHALL reconcile and record it before another reserve.
The draft's card SHALL state the one-time operations and, in short, that the check spends no permit, the reserve is taken on launch, and an unknown result blocks a repeat until it is reconciled (the command runs outside the plugin, behind the ai-most hook, which uses a granted reserve as its single authorization and does not retry on its own).

#### Scenario: the order of dependent operations
- **WHEN** the frame says `Order: scan, probe` and a revision uses `probe` before any completed step used `scan`, and when a revision mentions `scan` in `else` or `require` and a step with it in `do` is done, and when that done step is re-opened by a new revision
- **THEN** the revision is refused naming the order; once a step with `scan` in `do` is done, the `probe` step may be recorded and started; mentioning `scan` in `else`/`require`/`ensure` does not open the order; after the step is re-opened, the mandate refuses `probe` again until `scan` is done again
Test: NEW `tests/test_plan_modes.py` (Draft.test_order_holds_operations_back, Draft.test_order_counts_only_completed_do_operations), `mattermost-plugin/server/modes_test.go` (TestDraftOrderHoldsTheSecondOperation, TestDraftOrderUsesLiveEvidenceAtTheMandate)

#### Scenario: the mandate reads the revision and the frame
- **WHEN** the role asks the mandate for a command of the current revision's `do` that matches an `Allow` pattern, then for a command of that `do` outside `Allow`, then for a command written only in a `note`
- **THEN** the first is covered (the reason names the revision's step), the other two are refused with the reason of the bound
Test: NEW `mattermost-plugin/server/modes_test.go` (TestDraftMandateChecksRevisionAndFrame, TestDraftMandateNeverCoversANote)

#### Scenario: a one-time operation is reserved once
- **WHEN** the frame lists an `Allow` name in `Once:`, first the role checks the command, then two concurrent reserves ask for it, then the outcome of a lost reply on the reserve is retried, then the outcome is recorded `done` and the reserve is asked again, then a revision names two `Once` operations, and when a request was refused for a stale step or asks a repeatable operation
- **THEN** the successful check records no permit; of the two concurrent reserves one is covered and the other refused naming the holder; the retry after the lost reply is refused the same way until the actor reconciles and records the outcome; the reserve after `done` is refused; a revision naming two one-time operations is refused; a request refused for another reason leaves no permit and a repeatable operation is never limited; a `fail` that proves the operation did not happen allows a new reserve only within `Attempts:`; the draft's card names the one-time operations and states the rule in short
Test: NEW `tests/test_plan_modes.py` (Draft.test_a_one_time_operation_is_reserved_once), `mattermost-plugin/server/modes_test.go` (TestDraftOnceCheckSpendsNothing, TestDraftOnceOnePermit, TestDraftOnceLostReplyBlocksTheRetry)

#### Scenario: the reviewer needs no press per step
- **WHEN** the draft runs through three revisions by the author-role and a performer
- **THEN** no approval, curator or agreement card is ordered for any revision; the person's single press was the frame
Test: NEW `tests/test_plan_modes.py` (Draft.test_no_press_per_step), `mattermost-plugin/server/modes_test.go` (TestDraftNoCardPerRevision)
