# Playbook — delta for `draft-run`

## MODIFIED Requirements

### Requirement: A draft playbook agrees a frame, and its steps are step revisions
A block playbook MAY carry `Mode: draft`.
A draft's agreement SHALL bind its frame and not its steps: the ordinary headers (`Title`, `Goal`, `Approvers`, `Curator`, `Channel`, `Actors`, `Go`, `Go within`, `Agree within`, `Lock`, `Night`, `Tags`), the concept's values, README, files and includes, and the frame headers `Author: <actor>`, `Performers: <actor>, …`, `Allow <name>: <words>` (one or more; `*` stands for exactly one word; the name is `[a-z][a-z0-9-]*`, unique; the program, its subcommand, the target and the profile are literal words and never `*`; a word that fills a `*` SHALL be one of the frame's declared values — the concept's `values` and the pattern's literals, widened by the run's current declared values including the actualized ones under the requirement on value rules; a command matching two different `Allow` names is ambiguous and refused), `Rule <NAME>: <command>` (repeatable, one per value: the name `[A-Z][A-Z0-9_]*` the concept declares or uses; the command one line of one or more words, no control character, no `*`, no `${…}`, the first word literal; refused in a strict or flexible playbook and on a table plan), `Order: <name>, …` (optional; the order of the allowed operations; an earlier operation is proved done only by the `done` marks of completed steps' current revisions, their `do` commands that match it — a command named in `else`, `require` or `ensure` is a check, not a proof), `Once: <name>, …` (optional; the `Allow` names that are one-time in the whole draft run; a name not listed stays repeatable), `Require: <condition>` (optional, repeatable), `Must: <criterion>` (one or more, each checkable as a step's `ensure`), `Attempts: <N>` (1 to 99; every `start` is one attempt; repeated commands inside one attempt are not new attempts).
The frame digest SHALL be `sha256("draft v1\n" + <the concept text with every statement of the playbook block dropped>)`; a step revision and a step edit change no frame digest, and any edit of the frame changes it and takes the path of a contract edit.
A draft's steps SHALL exist as immutable journal records — revisions (`ev: revision`, the step id, the revision number, the step's text, its fingerprint, who recorded it, the time) — recorded before the step is started, in the same transition as the author's start; no publication is made per step.
A performer starts a recorded revision naming it (`--rev`), with no text; text sent with that start is refused.
A revision cannot be recorded while the step has an open attempt (a start not yet closed by `done`, `fail` or `wait`); while the run is held only the marks that settle an open attempt are accepted (see the requirement on hold and resume).
A changed step is a new revision; the old records stay; a changed revision re-opens the step and re-checks the steps that depend on it (the transitive `after` closure and the values and files they rest on — the D6 rule), independent marks stay.
Only a session of the frame's `Author:` may record a revision.
The draft SHALL use the existing GO, grant or standing agreement as its right; the card of a draft SHALL state that it is a draft and show the frame, the `Rule` lines included.
A grant or a standing agreement of a draft SHALL carry a mode, `step-by-step` or `bypass`, chosen on the right card together with the term; `no term` (until the person withdraws it) SHALL be allowed only for a right that covers only draft playbooks; a go-card draft run SHALL be `bypass`.
The mode SHALL be read by the right card, the mandate and the start guard; a run SHALL re-bind to the right in force of its digest at its next accepted mark, and the mode in force SHALL govern from that mark; a change of the mode or the term SHALL be a new card whose right replaces the old right of the same digest, and the withdraw path SHALL still end a right.
In `step-by-step` a start of a draft step SHALL be refused until the step's current revision is approved under the run's current frame digest; in `bypass` no approval is asked (the requirement on step approval).
An expired or withdrawn right SHALL stop execution (the mandate refuses, the marks name the right), keep the history and local editing; a new standing agreement or grant of the same frame digest SHALL re-bind the same run at its next accepted mark and continue it — the `Attempts` count does not reset.
A draft run that has begun SHALL stop with a card and resume with a card: «Остановить прогон» orders a card whose press puts the run in `held` (the mandate refuses work, steps do not start, reminders do not fire, the clocks exclude the held time, the author may still record revisions, an open attempt is settled by `done`, `fail` or `wait`), and «Продолжить прогон» orders a card whose press resumes the same run with its steps, proofs and `Attempts:` count; a cancellation stays a separate card (the requirement on hold and resume).
`aipb playbook draft finish <run-id>` SHALL record the draft's completion with one evidence per `Must:` criterion and no press of the person; it SHALL be refused naming the criterion that lacks evidence, while a step is in an open attempt, on a cancelled run (`the run was cancelled: it takes no more marks`), on a run before its go (`the run has not started (it is <phase>): no step is marked before its go`), on a stopped run (`the run is final (stopped): it takes no more marks`) and on a held run (`the run is held: resume it before finishing`); a criterion SHALL NOT be held to a 200-rune short-field bound: each criterion SHALL be accepted up to `maxRunLong - 3` (3997 runes) and each evidence up to `maxRunLong` (4000 runes), and the joined proof (`<criterion>: <evidence>` parts joined by `"; "`) SHALL fit `maxRunLong` (4000 runes), else the finish SHALL be refused naming the proof limit (`the finish proof is too long: the «criterion: evidence» parts joined by «; » must fit 4000 characters`); malformed criterion or evidence SHALL name its own rule.
`aipb playbook draft export <name|run-id> <dir>` SHALL write the draft as a concept and values for `check` and a separate publication, carrying every `Must:` criterion as a checkable `ensure` and no right and no mark to the new playbook; a plugin run SHALL read the version's raw concept, values defaults and includes and overlay the run's values (a run override wins), writing `values.env` or expanding with `--inline-values`, and an include branch SHALL splice the includes first, use the values needed by the spliced text and refuse a placeholder with no value (`the export does not pass check: unexpanded ${<NAME>} — no such value`); an export (plugin and local) SHALL refuse a needed secret-named value with a non-empty, non-placeholder value — the server-masked value naming it as masked, any other as not exported, both suggesting the placeholder — and SHALL allow an empty or placeholder secret value; the export changes no record and SHALL work with open steps (it does not close the run) and with a held run.
A draft value tied to a frame's `Rule` SHALL be actualized in the run by `aipb playbook value <name|run-id> <NAME>` (the requirement on value rules).

#### Scenario: a step revision inside the frame needs no press
- **WHEN** a draft is agreed with `Author:`, `Performers:`, `Allow probe: bin/dedic-ssh 19511041 hostname -s`, `Must:` and `Attempts: 2`, and the author writes the step and starts it
- **THEN** the revision is recorded with the start, no card is ordered (a run with no grant or standing agreement is `bypass`), the frame digest is unchanged, and a second step added later is recorded the same way
Test: `tests/test_plan_modes.py` (Draft.test_a_revision_inside_the_frame_is_recorded_with_the_start), `mattermost-plugin/server/modes_test.go` (TestDraftARevisionInsideTheFrameNeedsNoPress)

#### Scenario: an operation outside the allowance
- **WHEN** a revision of that draft names `bin/dedic-bootstrap`, a bare `ssh` or `qm`, an extra option, another service or host, a `*` word outside the frame's values, a pattern that puts `*` in the program, the subcommand, the target or the profile, or a command matching two different `Allow` names, and when the author edits the frame's `Allow`, `Must` or `Order`
- **THEN** the revision is refused naming the operation or rule and no frame digest change happens for it; a frame edit changes the digest and orders the person's consent with the diff
Test: `tests/test_plan_modes.py` (Draft.test_an_operation_outside_the_allowance_is_refused, Draft.test_a_pattern_keeps_the_program_target_and_profile_literal, Draft.test_an_ambiguous_allow_match_is_refused, Draft.test_a_frame_edit_changes_the_digest), `mattermost-plugin/server/modes_test.go` (TestDraftAnOutOfFrameOperationIsRefused, TestDraftAPatternKeepsTheProgramLiteral, TestDraftAmbiguousAllowIsRefused, TestDraftAFrameEditOrdersTheCard)

#### Scenario: the attempt limit is the object's
- **WHEN** the draft's `Attempts: 2` is spent by two starts, then a new step id is written and started, and then the right is renewed and the step is started again
- **THEN** the start of the new step and the start after the renewal are refused at the limit; a command run again inside one open attempt adds no attempt
Test: `tests/test_plan_modes.py` (Draft.test_a_new_step_id_does_not_reset_the_attempt_limit, Draft.test_only_starts_count_attempts), `mattermost-plugin/server/modes_test.go` (TestDraftAttemptsLimitIsForTheWholeDraft, TestDraftOnlyStartsCountAttempts)

#### Scenario: two starts and the stale revision
- **WHEN** the author starts the step with its text, then a performer starts the same step naming the revision, then a performer sends a start with other text or an old `rev`, and when the author tries to record a new revision while an attempt is open
- **THEN** the performer's start of the fixed revision runs the recorded text with no text accepted from the performer; the other text and the old `rev` are refused naming the current revision; the new revision is refused until the attempt is closed
Test: `tests/test_plan_modes.py` (Draft.test_a_performer_starts_the_fixed_revision_with_no_text, Draft.test_a_stale_revision_or_text_is_refused), `mattermost-plugin/server/modes_test.go` (TestDraftPerformerStartsTheFixedRevision, TestDraftStaleRevisionIsRefused, TestDraftNoNewRevisionWhileAnAttemptIsOpen)

#### Scenario: the right ends and is renewed
- **WHEN** the draft's grant expires or is withdrawn, then a new grant of the same frame digest is given
- **THEN** the mandate refuses and the marks name the right; the history stays; the same run re-binds to the new grant at its next accepted mark and continues with its done steps
Test: `tests/test_plan_modes.py` (Draft.test_right_end_and_renewal_rebind_the_same_run), `mattermost-plugin/server/modes_test.go` (TestDraftRightEndsAndRenewsTheSameRun)

#### Scenario: completion with an evidence per criterion
- **WHEN** `aipb playbook draft finish` is sent with an evidence for every `Must:` criterion but one, and then with all of them
- **THEN** the first is refused naming the missing criterion and records nothing; the second is recorded with no card for the person
Test: `tests/test_plan_modes.py` (Draft.test_finish_needs_an_evidence_per_criterion, Draft.test_finish_refuses_a_stopped_draft, Draft.test_fold_ignores_a_finish_without_an_approve), `mattermost-plugin/server/modes_test.go` (TestDraftFinishNeedsEveryEvidence, TestDraftFinishRefusesFinalAndUnstartedRuns, TestDraftFinishAcceptsALongCriterion, TestDraftFinishProofBoundary)

#### Scenario: export to a template
- **WHEN** `aipb playbook draft export` writes the draft after two revisions, and again while a step is open
- **THEN** the folder holds a concept and values that pass `check`, the draft frame headers are left out, every `Must:` criterion is a checkable `ensure`, and nothing of the draft's agreement, grant or marks is carried to the new playbook; the export changes no record and leaves the open step open
Test: `tests/test_plan_modes.py` (Draft.test_export_writes_a_checked_concept_and_carries_no_marks, Draft.test_export_keeps_the_criteria_as_ensure_and_closes_nothing, Draft.test_export_of_a_concept_keeps_its_values_or_inlines_them, Draft.test_export_refuses_a_secret_value_but_allows_an_empty_one), `tests/test_plan_run_marks.py` (RunMarks.test_draft_export_uses_the_raw_concept_and_the_run_overrides, RunMarks.test_draft_export_with_includes_uses_defaults_and_refuses_missing_or_secret)

#### Scenario: the right of a draft carries a mode and a term, including no term
- **WHEN** a person gives a right over a draft playbook with `step-by-step` and `no term`, then with `bypass` and the term ladder
- **THEN** the right records the mode and the term (`no term`: no expiry), the card states the meaning of the mode, and the withdraw card still ends the right
Test: NEW `tests/test_plan_draft_run.py` (Right.test_right_card_asks_mode_and_term_and_no_term_only_for_drafts), `mattermost-plugin/server/draft_run_test.go` (TestDraftRunRightCardAsksModeAndTerm, TestDraftRunRightCardNoTermOnlyForDrafts, TestDraftRunNoTermGrantStandsUntilWithdrawn)

#### Scenario: a held run resumes as the same run
- **WHEN** a running draft run is stopped with the hold card, the author records a revision while held, and the resume card is pressed
- **THEN** the run is `held` and the mandate refuses while held; after the resume the same run id, steps, marks, proofs and `Attempts:` count continue
Test: NEW `mattermost-plugin/server/draft_run_test.go` (TestDraftRunHoldCardStopsRunOnPress, TestDraftRunResumeSameRunKeepsProofsAndAttempts)

### Requirement: The frame bounds are checked on every revision and on the mandate
On recording a revision the plugin SHALL check: the step's `who:` is one of the frame's `Performers:`; every operation of the revision — each backticked command of `do`, `require`, `ensure` and `else` — matches exactly one `Allow` pattern of the frame (the same words, `*` one word; the program, subcommand, target and profile literal; a `*` word from the frame's current declared values — the concept's values, the run's values and the actualized ones — or a literal of the pattern; a command matching two `Allow` names ambiguous and refused); the operations used respect the frame's `Order:` against the live evidence of the `done` marks of completed steps' current revisions (a command named in `else`, `require` or `ensure` does not count as a completed operation); the run's attempts are below `Attempts:` (for the whole draft, a new step id not resetting it; only `start` records count, repeated commands inside one attempt are not new attempts); the session is the frame's `Author:`; the step has no open attempt.
On the mandate a work command of a draft step SHALL be covered only when the role's step in hand is that step, the right is current, the command matches the current revision's `do` as a flexible step does, matches one `Allow` pattern of the frame against the run's current declared values, and the frame's `Order:` still holds for that operation against the live evidence (a step re-opened by a new revision drops its proof); in `step-by-step` the step's current revision SHALL also carry an approval under the run's current frame digest (`the step <step> rev <n> is not approved: in step-by-step mode a person approves the revision before its start`); while the run is held the mandate SHALL refuse every work command and rule command (`the run is held: resume it before work`); a `note` or a `say:` never covers a command, and a command of the revision's `do` outside `Allow` is refused naming the bound.
The mandate SHALL cover the frame's `Rule <NAME>` command run by a session of the frame's `Author:` or a `Performers:` name while the run is running and the right is current (the `why` names the value rule), and the mark `aipb playbook value run-<id> <NAME>` as a mark of the run; the mandate's mark pattern and the bridge plugin `contrib/aimost/playbooks.py` SHALL name `value` as a mark verb.
For an operation listed in `Once:` the mandate route SHALL have two separate actions: the check (no reserve) validates the bounds and answers covered or the reason, recording nothing; the reserve (`reserve` set, called immediately before the run) re-validates and in one transaction records the permit (`permit`: the operation, step, revision, role and time), covered only when no permit for that operation exists in the run and it is still one-time in the fresh revision; a reserve of a repeatable operation (including a racing revision that made it repeatable) SHALL be refused and record nothing; an `ok` reserve answer SHALL mean a permit was recorded and name the operation in `once`.
Two concurrent reserves SHALL yield one permit, the other refused naming the holder; a reserve whose reply is lost leaves the permit recorded and blocks the next reserve the same way; a refused request or a repeatable operation records no permit.
A revision SHALL use at most one one-time operation (a distinct `Once` name); a revision naming two is refused by the check and the reserve, after its per-operation `Allow` and `Order` problems.
The permit is settled by the step's latest outcome record: any `done` closes it for good; a latest `fail` or `wait` allows a new reserve only when its reason or proof says the bounded phrase `not run` (the operation did not take place; `not running` and `not runnable` do not count) and within `Attempts:`, and a later such fail or wait settles what an earlier unknown wait left open; while the latest outcome is unknown the actor SHALL reconcile and record it before another reserve; with no outcome yet the permit blocks.
The draft's card SHALL state the one-time operations and, in short, that the check spends no permit, the reserve is taken on launch, and an unknown result blocks a repeat until it is reconciled (the command runs outside the plugin, behind the hook, which uses a granted reserve as its single authorization, does not retry on its own, abstains on a malformed non-string `once` or a granted reserve whose `once` is missing or not the same one-time operation as the check, and, with an older plugin that never writes `once`, takes the covered answer as a plain command).

#### Scenario: the order of dependent operations
- **WHEN** the frame says `Order: scan, probe` and a revision uses `probe` before any completed step used `scan`, and when a revision mentions `scan` in `else` or `require` and a step with it in `do` is done, and when that done step is re-opened by a new revision
- **THEN** the revision is refused naming the order; once a step with `scan` in `do` is done, the `probe` step may be recorded and started; mentioning `scan` in `else`/`require`/`ensure` does not open the order; after the step is re-opened, the mandate refuses `probe` again until `scan` is done again
Test: `tests/test_plan_modes.py` (Draft.test_order_holds_operations_back, Draft.test_order_counts_only_completed_do_operations), `mattermost-plugin/server/modes_test.go` (TestDraftOrderHoldsTheSecondOperation, TestDraftOrderUsesLiveEvidenceAtTheMandate)

#### Scenario: the mandate reads the revision and the frame
- **WHEN** the role asks the mandate for a command of the current revision's `do` that matches an `Allow` pattern, then for a command of that `do` outside `Allow`, then for a command written only in a `note`
- **THEN** the first is covered (the reason names the revision's step), the other two are refused with the reason of the bound
Test: `mattermost-plugin/server/modes_test.go` (TestDraftMandateChecksRevisionAndFrame, TestDraftMandateNeverCoversANote)

#### Scenario: a one-time operation is reserved once
- **WHEN** the frame lists an `Allow` name in `Once:`, first the role checks the command, then two concurrent reserves ask for it, then the outcome of a lost reply on the reserve is retried, then a wait leaves the outcome unknown and a later `fail` says `not run`, then the outcome is recorded `done` and the reserve is asked again, then a revision names two `Once` operations, and when a request was refused for a stale step or asks a repeatable operation (reserve included), and when a wait says `not running`
- **THEN** the successful check records no permit; of the two concurrent reserves one is covered and the other refused naming the holder; the retry after the lost reply is refused the same way until the actor reconciles and records the outcome; the latest not-run outcome allows a new reserve within `Attempts:` while `not running` leaves it unknown; the reserve after `done` is refused; a revision naming two one-time operations is refused; a request refused for another reason leaves no permit, a repeatable operation is never limited and its reserve is refused rather than answered covered; a `fail` that proves the operation did not happen allows a new reserve only within `Attempts:`; the draft's card names the one-time operations and states the rule in short
Test: `tests/test_plan_modes.py` (Draft.test_a_one_time_operation_is_reserved_once), `mattermost-plugin/server/modes_test.go` (TestDraftOnceCheckSpendsNothing, TestDraftOnceOnePermit, TestDraftOnceLostReplyBlocksTheRetry)

#### Scenario: the reviewer needs no press per step
- **WHEN** the draft runs through three revisions by the author-role and a performer under `bypass` (a go card or a `bypass` right)
- **THEN** no approval, curator or agreement card is ordered for any revision; the person's single press was the frame (or the go card); under a `step-by-step` right a card per revision is ordered instead
Test: `tests/test_plan_modes.py` (Draft.test_no_press_per_step), `mattermost-plugin/server/modes_test.go` (TestDraftNoCardPerRevision)

#### Scenario: the Allow star takes an actualized value
- **WHEN** a frame's `Allow` pattern has a `*` word and a rule actualizes the value to a new version, then a revision names that version in the `*` position and the role asks the mandate for it
- **THEN** the revision and the mandate take the actualized value as a current declared value; a value outside them is still refused
Test: NEW `tests/test_plan_draft_run.py` (ValueRule.test_actualization_keeps_done_marks_and_attempts_and_allow_star_takes_the_value), `mattermost-plugin/server/draft_run_test.go` (TestDraftRunAllowStarTakesActualizedValue)

#### Scenario: the mandate reads the mode and the approval
- **WHEN** a draft run is under a `step-by-step` right, the step's current revision is not approved and the role asks the mandate for its `do` command, then a person approves the revision and the role asks again; and when a run is under `bypass`
- **THEN** in `step-by-step` the command is refused naming the approval until the press, then covered; in `bypass` it is covered with no approval
Test: NEW `mattermost-plugin/server/draft_run_test.go` (TestDraftRunStepApprovalMandateRefusesUnapproved, TestDraftRunStepApprovalBypassNeedsNoCard)

#### Scenario: a rule command and the value mark are covered
- **WHEN** a session of the frame's `Author:` or of a `Performers:` name asks the mandate for the frame's `Rule <NAME>` command and for `aipb playbook value run-… <NAME>`
- **THEN** both are covered (the `why` names the value rule), and while the run is held both are refused
Test: NEW `mattermost-plugin/server/draft_run_test.go` (TestDraftRunMandateCoversRuleCommandAndValueMark), `tests/test_aimost_plugin_playbooks.py` (PlaybooksPlugin.test_a_value_mark_names_its_run)

#### Scenario: a held run's mandate refuses work
- **WHEN** a draft run is held and a role asks the mandate for a command of the step in hand
- **THEN** the mandate refuses with `the run is held: resume it before work`, and after the resume covers as before
Test: NEW `mattermost-plugin/server/draft_run_test.go` (TestDraftRunHoldMandateRefusesWork)

## ADDED Requirements

### Requirement: A draft value tied to a rule of the frame is actualized in the run
A draft frame MAY carry `Rule <NAME>: <command>`, repeatable, one per value: `<NAME>` is a value name `[A-Z][A-Z0-9_]*` the concept declares or uses, and `<command>` is one line of one or more words (no control character, no `*`, no `${…}`; the first word literal).
`check` SHALL refuse a `Rule` line in a strict or flexible playbook or on a table plan, a bad name, a name the concept does not declare or use, a second rule for the same name, an empty command, a control character, a `*` or a `${`; the parsed concept SHALL carry `frame.rules` as `{NAME: [words]}` and the shared vectors `tests/vectors/parse-draft-rules.json` SHALL keep both parsers equal.
The rule is a read command whose first non-empty standard-output line, trimmed, is the value: the person agreed the rule, not a number, and consent to the old value does not carry to a new one by itself.
`aipb playbook value <name|run-id> <NAME>` SHALL read the frame's `Rule <NAME>`, run it with no shell and a timeout, and record one journal record `actualized` with `name`, `old`, `new`, `rule`, `by`, `proof` (the raw output), `sha` (the frame digest), the time and the session; a plugin run uses `POST /api/v1/runs/{run}/value` (`{"name", "new", "proof", "sid"}`) and a local run its journal.
`old` SHALL be computed by the store from the journal — the run's current declared value before the record — never taken from the client; a `new` equal to `old` SHALL answer `unchanged` and write no record; a `new` SHALL be one line of the value alphabet `[A-Za-z0-9._:/@,=+-]`, at most 200 characters and no control character.
Only a session of the frame's `Author:` or of a `Performers:` name SHALL record a value, while the run is running (not cancelled, stopped, finished or held), the right is current, and the frame declares the rule; no card is ordered in either mode.
The run's current declared values SHALL be the concept's values, overridden by the run's values, overridden per name by the latest `actualized` record of that name under the run's current frame digest; they SHALL be used by the `Allow` `*` match on a revision and on the mandate, by the CLI's expansion of the author's step text, by `show` and by the run page.
An `actualized` record SHALL count only for the frame digest it names: after a frame edit and re-agreement the value falls back to the new frame's values until the rule is read again.
An actualization SHALL NOT change a recorded revision, drop or re-open a mark, or reset `Attempts:`; a rewritten revision re-opens its step and its `after` dependants as a changed revision does.
A changed default value in the concept's values file (or a run folder's `values.env`) SHALL stay a frame edit — a contract edit whose carry drops the steps whose template reads it and their transitive `after` dependants — and not be taken for an actualization.

#### Scenario: a rule line passes the check and a bad one is refused
- **WHEN** a draft frame carries `Rule VERSION: bin/prod-version`, then a rule on a strict playbook, a rule with a bad name, a rule for a value the concept does not use, a second rule for the same name, an empty command, a command with a `*` or a `${…}`
- **THEN** the first parses into `frame.rules` and passes `check`; each other is refused naming the rule; the frame digest includes the rule line
Test: NEW `tests/test_plan_draft_run.py` (ValueRule.test_a_rule_line_parses_and_bad_rules_are_refused), `tests/test_vectors.py` (ParseDraftRules), `mattermost-plugin/server/draft_run_test.go` (TestDraftRunRuleVectors)

#### Scenario: a value actualized from its rule records the old, the new, the rule, who, the proof and the digest
- **WHEN** the author runs `aipb playbook value run-… VERSION` on a running draft whose rule prints `1.4.9` while the run's `VERSION` is `1.4.2`
- **THEN** one `actualized` record holds old `1.4.2`, new `1.4.9`, the rule command, the actor, the raw output, the frame digest and the time; no card is ordered; the frame digest is unchanged
Test: NEW `tests/test_plan_draft_run.py` (ValueRule.test_a_value_actualization_records_old_new_rule_proof_and_digest), `mattermost-plugin/server/draft_run_test.go` (TestDraftRunValueActualizedRecordFields)

#### Scenario: a same value writes nothing and a bad value is refused
- **WHEN** the rule prints the value the run already has, and then a value with a space, a control character or over 200 characters
- **THEN** the first answers `unchanged` and writes no record; the second is refused naming the value rule and writes nothing
Test: NEW `tests/test_plan_draft_run.py` (ValueRule.test_a_same_value_writes_nothing_and_a_bad_value_is_refused), `mattermost-plugin/server/draft_run_test.go` (TestDraftRunValueSameWritesNothing)

#### Scenario: who may actualize, and a held run refuses it
- **WHEN** a session that is not the author or a performer runs the value command, and when the run is ended or held
- **THEN** each is refused naming the rule, and nothing is written
Test: NEW `tests/test_plan_draft_run.py` (ValueRule.test_who_may_actualize), `mattermost-plugin/server/draft_run_test.go` (TestDraftRunValueRefusedOnActorStateAndDigest, TestDraftRunHoldRevisionsAllowedAndValueRefused)

#### Scenario: the sl-config example: done steps keep their revisions and proofs
- **WHEN** steps 0050–0600 are done under the old version, the rule records the new prod version once, 0700-launch and 0800-act are rewritten and started, and when 0700-launch was already started before the actualization
- **THEN** steps 0050–0600 keep their revisions and proofs and their marks; the `Allow` `*` word takes the new version; 0700-launch and 0800-act are new revisions re-opened and checked again, `Attempts:` is not reset; a started 0700-launch is reconciled and its attempt settled before the change, and the `Once: launch` permit refuses a repeat launch at the changed version
Test: NEW `tests/test_plan_draft_run.py` (ValueRule.test_sl_config_example_done_steps_keep_revisions_and_proofs), `mattermost-plugin/server/draft_run_test.go` (TestDraftRunEndToEndSlConfigExample)

#### Scenario: a frame edit of a value is a contract edit, not an actualization
- **WHEN** the default value of `VERSION` in the concept's values file is changed, and when instead the value is actualized in the run at the same value
- **THEN** the file edit changes the frame digest, withdraws the right, orders the re-agreement card and drops the steps that read the value and their `after` dependants by the D102 carry; the in-run actualization changes no digest, orders no card, withdraws nothing and drops no mark by itself
Test: NEW `tests/test_plan_draft_run.py` (ValueRule.test_a_frame_value_edit_is_a_contract_edit_and_an_old_digest_actualization_does_not_carry), `mattermost-plugin/server/draft_run_test.go` (TestDraftRunFrameValueEditIsContractEdit)

#### Scenario: an actualization under an old digest does not carry across a frame edit
- **WHEN** a value is actualized, then the frame is edited and re-agreed to a new digest
- **THEN** the old-digest `actualized` record stays in the history but the run's current declared value is the new frame's value until the rule is read again under the new digest
Test: NEW `mattermost-plugin/server/draft_run_test.go` (TestDraftRunOldDigestActualizationDoesNotCarry)

### Requirement: The right of a draft carries the approval mode and the term
A grant or a standing agreement that covers a draft playbook SHALL carry `mode`, one of `step-by-step`, `bypass`, and may carry no term (`term none`: it never expires; allowed only when the right covers only draft playbooks); a right that covers a non-draft playbook keeps the term of today.
A go-card draft run SHALL have no mode on a right and be `bypass`.
The right card of a draft SHALL be an ask card with two parts — the mode (`step-by-step`, `bypass`, each with a one-line meaning; `step-by-step` recommended) and the term («без срока» / `no term` recommended for a draft right and the term ladder) — whose edge line binds the mode and the term (`standing playbook <name> on digest <digest> mode <mode> term <term|none>`; `grant playbooks to <role> <kind>:<value> term <term|none> mode <mode> set <digest12>`); a press carrying a mode or a term the card did not offer SHALL mark nothing.
The mode SHALL be read by the right card, the mandate and the start guard; a run SHALL read the mode of the right it is bound to.
A new right of the same digest with another mode or term SHALL replace the old right (closed as withdrawn), and every run of the old right SHALL re-bind to the new right at its next accepted mark (the D6 re-binding rule) — the mode in force SHALL govern from that mark: moving from `bypass` to `step-by-step`, the start of an unapproved current revision is refused and its approval card ordered once; moving to `bypass`, later revisions start with no card.
A change of the mode or the term SHALL be a new card; the withdraw card and the withdraw path SHALL still end a right; a no-term right SHALL end only by the withdraw card, by being replaced, or by a frame edit.
`aipb playbook grant-ask … --term none` SHALL be accepted only for an all-draft set; `aipb playbook autorun-ask <name>` SHALL order the draft right card asking the mode and the term; `show`, the run detail and the pages SHALL name the mode and the term of the right in force.

#### Scenario: a right card asks the mode and the term
- **WHEN** a standing agreement of a draft playbook and a grant over an all-draft set are asked for
- **THEN** each card asks the mode and the term (no term and the ladder), the press records the chosen mode and term on the right, the card states the mode's meaning in short, and a press naming a mode or a term the card did not offer marks nothing
Test: NEW `tests/test_plan_draft_run.py` (Right.test_right_card_asks_mode_and_term_and_no_term_only_for_drafts), `mattermost-plugin/server/draft_run_test.go` (TestDraftRunRightCardAsksModeAndTerm)

#### Scenario: no term is refused for a right that covers a non-draft playbook
- **WHEN** `grant-ask --term none` is asked for a set that holds a strict or flexible playbook, and a standing agreement of a draft is given without a term
- **THEN** the mixed set's `none` is refused and keeps the term rule of today; the draft standing agreement with no term is accepted and never expires; the withdraw card ends it
Test: NEW `mattermost-plugin/server/draft_run_test.go` (TestDraftRunRightCardNoTermOnlyForDrafts, TestDraftRunNoTermGrantStandsUntilWithdrawn), `tests/test_plan_draft_run.py` (Right.test_withdraw_still_ends_a_draft_right)

#### Scenario: a new right of another mode re-binds the run and the mode in force governs
- **WHEN** a run under a `bypass` right gets a new right of the same digest with `step-by-step` (and the reverse)
- **THEN** the old right is replaced, the run re-binds at its next accepted mark, and from that mark the new mode governs the start guard and the mandate: unapproved starts are refused with an approval card, or starts need no card
Test: NEW `tests/test_plan_draft_run.py` (Right.test_a_new_right_of_another_mode_rebinds_and_the_mode_in_force_governs), `mattermost-plugin/server/draft_run_test.go` (TestDraftRunNewRightOfAnotherModeRebindsTheRun)

#### Scenario: a go-card run is bypass
- **WHEN** a draft run is started by a person's Start or a bot's request with a go card
- **THEN** no mode is on a right, no approval card is ordered and starts need no approval; the go card was the person's press
Test: NEW `tests/test_plan_draft_run.py` (Right.test_a_local_prompt_agreed_run_is_bypass), `mattermost-plugin/server/draft_run_test.go` (TestDraftRunGoCardIsBypass)

#### Scenario: the withdraw card still ends a right
- **WHEN** the withdraw card of a draft's standing agreement or grant is pressed
- **THEN** the right is withdrawn as today whoever the mode or term, and the runs name the right to renew
Test: NEW `mattermost-plugin/server/draft_run_test.go` (TestDraftRunWithdrawCardStillEndsTheRight)

### Requirement: In step-by-step mode a person approves each step revision before its start
In `step-by-step` recording a revision SHALL order one approval card in the run's thread in the same transition: a confirmation card to the go card's addressees (an approver of the playbook, and a confirmer when `Confirmers` is set), line `approve run <run-id> step <step> rev <n> fp <fp12> digest <digest12>`, showing the step's rows in words (`say`, `who`, `after`, the windows, `require`, `do`, `ensure`, `else`, `within`) and the frame bounds bearing on it (the `Allow` names its operations match, its place in `Order:`, the remaining `Attempts:`), under the card line rules (card-safe, at most 200 characters a line, at most seven steps, an ellipsis for what does not fit, the full revision on the run's page, no command block).
One card SHALL be ordered per (step, revision, frame digest): a revision with an `approved` record or an open approval order under the same digest orders nothing; a new revision (`rev`+1) orders its own card and closes the step's open approval card as stale; an unchanged text records no revision and orders nothing.
The press SHALL be checked from the edge press record and SHALL append `approved` (step, revision, fingerprint, who, the press record, the frame digest, the time); a press for another revision or another frame digest SHALL mark nothing (`this card approves step <step> rev <n>, not rev <m>`); a repeat of the same record SHALL answer the same record.
In `step-by-step` every start of a draft step SHALL be refused unless the step's current revision carries an `approved` record under the run's current frame digest: `the step <step> rev <n> is not approved: in step-by-step mode a person approves the revision before its start`; a refused start SHALL record no start and consume no go and no attempt, and SHALL order the approval card once if none is open; the mandate SHALL refuse work commands of an unapproved revision with the same reason.
Retries of the same revision (a new attempt after `fail` with `fix` remaining, `wait`, a `take`, a recovery or loop pass) SHALL need no new card; `Attempts:` still counts every start; a changed revision or a frame edit's new digest SHALL need a new approval, and a re-agreement SHALL order the approval card once for the current revision of the step in hand.
In `bypass` no approval card SHALL be ordered and no approval record read; a go-card run is `bypass`.
In the local tool the approval SHALL be asked the local way: the revision orders the card through `aipb playbook ask <name> <step> --rev <n>` (the chat card of the bridge, once per step, revision and digest), the terminal fallback is `/playbook agree <name> <step> rev <n>` in the person's own prompt, the approval is recorded in the local journal, and the local start guard refuses an unapproved revision with the same wording; a local run agreed by the person's own agreement prompt is `bypass`.

#### Scenario: a recorded revision orders one approval card with the step's rows and the frame bounds
- **WHEN** a revision is recorded in a `step-by-step` run twice for the same text and then with a changed text
- **THEN** the first text orders one card naming the step, the revision, the step's rows and the frame bounds within the card limits; the repeated same text orders nothing; the changed text orders its own card and closes the earlier one as stale
Test: NEW `mattermost-plugin/server/draft_run_test.go` (TestDraftRunStepApprovalCardOncePerRevision)

#### Scenario: a start of an unapproved revision is refused; after the press it starts
- **WHEN** the author records a revision in `step-by-step` (with a changed text or a fixed start) and the revision has no approval, then a person on the go card's addressees presses the approval card and the start is repeated
- **THEN** the start is refused naming the revision and the approval card is ordered once; after the press the same revision starts, and the approval record names the step, the revision, the fingerprint and the frame digest
Test: NEW `mattermost-plugin/server/draft_run_test.go` (TestDraftRunStepApprovalRefusesStart)

#### Scenario: retries of the same revision need no new card; a changed revision needs a new one
- **WHEN** an approved revision fails with `fix` remaining or is marked `wait` and started again, or is taken over, and when it is changed to a new revision
- **THEN** the new attempt of the same revision and the `take` need no new card; the changed revision has no approval and needs a new card
Test: NEW `tests/test_plan_draft_run.py` (Approval.test_step_by_step_approval_refuses_unapproved_start_and_retry_needs_no_card), `mattermost-plugin/server/draft_run_test.go` (TestDraftRunStepApprovalRetryNeedsNoCard, TestDraftRunStepApprovalChangedRevisionAndFrameEdit)

#### Scenario: bypass asks nothing and a go-card run is bypass
- **WHEN** a run is under a `bypass` right or under a go card
- **THEN** no approval card is ordered and a start needs no approval
Test: NEW `mattermost-plugin/server/draft_run_test.go` (TestDraftRunStepApprovalBypassNeedsNoCard)

#### Scenario: a frame edit ends the approvals of the old digest
- **WHEN** a revision is approved, then the frame is edited and the run is re-agreed to the new digest
- **THEN** the approval of the old digest does not carry; the re-agreement orders an approval card for the current revision of the step in hand; the mandate and the start guard refuse until the new card is pressed
Test: NEW `mattermost-plugin/server/draft_run_test.go` (TestDraftRunStepApprovalChangedRevisionAndFrameEdit, TestDraftRunStepApprovalMandateRefusesUnapproved)

#### Scenario: a press for another revision or digest marks nothing
- **WHEN** a press record of the card of revision 1 is used after revision 2 exists, and a press of another digest is used
- **THEN** nothing is recorded and the answer names the revision the card approves
Test: NEW `mattermost-plugin/server/draft_run_test.go` (TestDraftRunApprovalPressWrongRevisionMarksNothing)

#### Scenario: the local tool asks the approval the local way and refuses the unapproved start
- **WHEN** a local run is under a local standing agreement with `mode step-by-step`, its revision is recorded, then the person answers `/playbook agree <name> <step> rev <n>` (or the chat card is pressed)
- **THEN** the revision orders the local approval card once; the start is refused until the press, then starts; `bypass` (or a prompt-agreed local run) asks nothing
Test: NEW `tests/test_plan_draft_run.py` (Approval.test_local_approval_asks_the_person_the_local_way, Approval.test_a_changed_revision_needs_a_new_approval_and_a_frame_edit_ends_approvals)

### Requirement: A draft run stops with a card and resumes with a card
A plugin draft run that is `running` SHALL stop on a card: `POST /api/v1/runs/{run}/hold-request` (`{"why"}`, a line of 1 to 200 characters) or `aipb playbook hold <run-id> --why "…"` orders the hold card (`hold run <run-id> why <whyHash>`) in the run's thread, to the cancel card's addressees (an approver of the playbook, and a confirmer when `Confirmers` is set; the person the playbook's name belongs to; and for a run a person started, the person who asked for it), living `CardTTLHours` (2 h), one open order of the kind per run; a press is checked from the edge press record and appends `run-held` (who, why, the press record, the frame digest, the time), sets the phase `held` and posts one line in the thread.
`held` SHALL be a resumable state, not a final one: not `runOver`, distinct from the per-step reminder pause (`pause`, `nudges-paused`), from the fold states `stopped` and `cancelled` and from `stood`; only a draft plugin run (a non-draft run refuses `hold and resume are for a draft run`; a mirror run refuses; a run already held refuses `the run is held already`; a stood or unstarted run refuses).
While the run is held: the mandate SHALL refuse every work command and rule command (`the run is held: resume it before work`); marks SHALL be refused (`the run is held: resume it before starting a step`) except the marks that settle an open attempt — `done`, `fail` (and `fail --rolled-back` when the step is rolling back) and `wait` of the step whose attempt is open (or rolling back) — which are accepted and settle the permit as usual; `start`, `take`, `choose`, `skip`, `decide` and marks of other steps SHALL be refused; `draft finish` SHALL be refused (`the run is held: resume it before finishing`); `value` SHALL be refused (`the run is held: resume it before recording a value`); the author MAY record revisions (the open-attempt rule still applying, and `step-by-step` ordering its approval card as usual); export SHALL work unchanged; a cancel SHALL stay a separate card and SHALL cancel a held run for good.
No reminder, nudge, watchdog ask or stand SHALL fire while the run is held; the time spent held SHALL be excluded from every clock of the run — the step's `within:` watchdog deadline, the D78 mandate cap and the go's fresh window (two hours from the press) — by shifting their base forward by the held time the journal records; `Attempts:` and the open attempt SHALL NOT change with a hold or a resume.
`POST /api/v1/runs/{run}/resume-request` (`{"why"}`, a line of 1 to 200 characters) or `aipb playbook resume <run-id> --why "…"` SHALL order the resume card (`resume run <run-id> why <whyHash>`) only while the run is held (`the run is not held`), to the same addressees with the same life and one open order; the press (`POST /api/v1/runs/{run}/resume`, `{"record", "why"}`, checked from the edge press record) SHALL append `run-resumed` and set the phase back to `running`: the same run id, steps, revisions, marks, proofs, open attempt, `Attempts:` count and right continue; a right that ended while held re-binds under the D6 rule; a run cancelled meanwhile refuses the resume (`the run is over already`).
Hold, resume, cancel and marks SHALL serialise per run, so one outcome stands of two concurrent requests.

#### Scenario: the hold card stops the run after the press
- **WHEN** "Stop run" (or `aipb playbook hold`) is asked for a running draft run, then a person presses the hold card
- **THEN** the request only orders the card and nothing changes before the press; the press appends `run-held`, sets the phase `held` and posts one line in the thread; a second hold, a non-draft run and a mirror run are refused
Test: NEW `mattermost-plugin/server/draft_run_test.go` (TestDraftRunHoldCardStopsRunOnPress, TestDraftRunHoldRefusals)

#### Scenario: while held the mandate refuses work and only the settling marks pass
- **WHEN** a run with an open attempt is held and the actor sends `done`, `fail` or `wait`, another step sends `start` or `skip`, and a role asks the mandate for a work command
- **THEN** the settling marks of the open attempt are accepted and settle the permit; other marks and starts are refused naming the held state; the mandate refuses
Test: NEW `mattermost-plugin/server/draft_run_test.go` (TestDraftRunHoldMarksOnlySettlingPass, TestDraftRunHoldMandateRefusesWork)

#### Scenario: the author records revisions while held
- **WHEN** the author records a new revision of a step with no open attempt while the run is held, and records a value actualization or a `draft finish`
- **THEN** the revision is recorded (and in `step-by-step` orders its approval card); the value actualization and the finish are refused; a revision of a step with an open attempt is refused until the attempt is settled
Test: NEW `mattermost-plugin/server/draft_run_test.go` (TestDraftRunHoldRevisionsAllowedAndValueRefused)

#### Scenario: the clocks exclude the held time and no reminder fires
- **WHEN** a running draft run is held for a time and resumed, with a step whose `within:` deadline and a go's fresh window or mandate cap running
- **THEN** no reminder, nudge, watchdog ask or stand fires while held; after the resume the deadline and the cap continue from where they stopped, shifted by the held time; a step whose `within:` had a remainder is stale only after the same remainder
Test: NEW `mattermost-plugin/server/draft_run_test.go` (TestDraftRunHoldClocksExcluded)

#### Scenario: the resume card resumes the same run with its proofs and attempts
- **WHEN** the resume card is pressed on a held run, after a revision was recorded and an attempt settled while held
- **THEN** the phase is `running` again, the same run id keeps its steps, revisions, marks, proofs, open attempt and `Attempts:` count, and a right that ended while held re-binds under the D6 rule
Test: NEW `mattermost-plugin/server/draft_run_test.go` (TestDraftRunResumeSameRunKeepsProofsAndAttempts)

#### Scenario: a cancel of a held run still cancels it for good
- **WHEN** the cancel card of a held run is pressed, and a resume card is pressed after
- **THEN** the run is `cancelled` (final) and the resume is refused as over
Test: NEW `mattermost-plugin/server/draft_run_test.go` (TestDraftRunHoldCancelStillWorks)

#### Scenario: who may press and order, and what is refused
- **WHEN** a person who may not press the cancel card presses the hold or resume card, and when the hold or resume card is asked for a run that is not held, over, stood or unstarted
- **THEN** the press marks nothing and releases no state; each request is refused naming the state
Test: NEW `mattermost-plugin/server/draft_run_test.go` (TestDraftRunHoldRefusals, TestDraftRunHoldResumeRaces)

#### Scenario: a stop while an attempt is open keeps the attempt
- **WHEN** a running draft run with an open attempt is held, and the attempt is settled while held, then the run is resumed and started again
- **THEN** the attempt stays open through the hold, is settled by its `done`, `fail` or `wait`, and the next start after the resume opens the next attempt with `Attempts:` counting every start
Test: NEW `mattermost-plugin/server/draft_run_test.go` (TestDraftRunHoldMarksOnlySettlingPass, TestDraftRunResumeSameRunKeepsProofsAndAttempts)

### Requirement: A draft's page orders cards and decides nothing
The playbook's page of a draft playbook SHALL offer "Give the right…", which orders the draft right card (the standing agreement, asking the mode and the term) in the playbook's thread; the run's page of a draft run in `running` SHALL offer "Stop run" («Остановить прогон»), which orders the hold card; the run's page of a held draft run SHALL offer "Resume run" («Продолжить прогон»), which orders the resume card; each button SHALL only post a request route that orders a card and SHALL change no state by itself, and the press on the card SHALL be the act.
The approval of a step revision SHALL NOT be a page button: the plugin orders the approval card when a revision is recorded (the requirement on step approval), and the page SHALL show that the run waits for it (`waits for approval of step <step> rev <n>`).
The page SHALL show the open card a run waits for (hold, resume, approval) in the waits list and on the run page as it shows a cancel card today, the mode and term of the right in force, and the `held` state; the playbook's page of a draft SHALL show its rights with their modes and terms.
The existing controls SHALL stay as they are: "Start a run" (the Start box), "Request cancel…" on a run, "Request archive" / "Request restore" on a playbook, "Request withdraw" on a grant or a standing agreement, and "Request cancel of the shown runs…" on the Stale tab.

#### Scenario: the playbook page of a draft orders the right card, not the right
- **WHEN** the "Give the right…" button of a draft playbook's page is pressed
- **THEN** the request orders the right card in the playbook's thread and changes no right until a person presses the card; the page says the button only orders the card
Test: NEW `mattermost-plugin/webapp-test/main.test.js` (a draft playbook page orders the right card and decides nothing), `mattermost-plugin/server/draft_run_test.go` (TestDraftRunPageOrdersRightHoldResumeCards)

#### Scenario: the run page orders the stop and resume cards, not the state
- **WHEN** "Stop run" on a running draft run's page and "Resume run" on a held draft run's page are pressed
- **THEN** each orders its card in the run's thread and the run's state does not change until a person presses the card; the buttons are offered only when the viewer may order them (`may_hold`, `may_resume`)
Test: NEW `mattermost-plugin/webapp-test/main.test.js` (a draft run page orders the stop and resume cards and shows the held state), `mattermost-plugin/server/draft_run_test.go` (TestDraftRunPageOrdersRightHoldResumeCards)

#### Scenario: the page shows the approval wait and offers no button for it
- **WHEN** a revision is recorded in a `step-by-step` run and the run's page is read
- **THEN** the page shows the run waits for the approval of the step's revision, lists the approval card in the waits list, and has no button that approves it
Test: NEW `mattermost-plugin/webapp-test/main.test.js` (a step approval wait has no page button), `mattermost-plugin/server/draft_run_test.go` (TestDraftRunRunDetailNamesModeHeldAndApprovalWait)

#### Scenario: existing controls stay
- **WHEN** the pages of a draft playbook and its runs are read
- **THEN** the Start box, "Request cancel…", "Request archive" / "Request restore", "Request withdraw" and the stale batch are offered as before, each ordering a card
Test: NEW `mattermost-plugin/webapp-test/main.test.js` (existing page controls stay)
