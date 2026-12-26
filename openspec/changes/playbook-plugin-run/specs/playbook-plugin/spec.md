# Playbook plugin — delta for `playbook-plugin-run`

## ADDED Requirements

### Requirement: A run created by the plugin is the plugin's
A run SHALL have an authority, `plugin` or `mirror`; a run created by the plugin is `plugin` from its first line, and for it the plugin's journal SHALL be the only source of the marks.
The plugin SHALL refuse the mirror route for a `plugin` run with 409 and the reason, and SHALL accept a mark only under the write rules of stage 3, computing the digests itself.
For a `mirror` run nothing SHALL change: the local journal decides and the plugin records it.

#### Scenario: two sources
- **WHEN** an older client sends a mirror line for a `plugin` run
- **THEN** the plugin answers 409 "this run is the plugin's" and stores nothing
Test: mattermost-plugin/server/authority_test.go TestAuthorityTwoSourcesNeverExist

#### Scenario: the transition table is the tool's
- **WHEN** a mark is asked for in any state of a run
- **THEN** the plugin gives the same word (`state`, `waits`, `taken`, `go`, `missing` or none) as the tool's own table
Test: mattermost-plugin/server/authority_test.go TestMarkGuardVectors; tests/test_vectors.py MarkGuard; tests/test_plan_guard_cli.py (the tool's own commands give the same word)

#### Scenario: a mark of a plugin run
- **WHEN** the account that is the step's actor sends `done` with a proof
- **THEN** the plugin writes it, folds, and answers with the fold; another account is refused
Test: mattermost-plugin/server/authority_test.go TestAuthorityTheActorsAccountWritesTheMarkAndTheServerComputesTheDigests, TestAuthorityWhoMayWriteAMark

### Requirement: A started step reports late, once
A step that started and could not report SHALL put its mark into a local outbox and send it when the plugin is back.
The plugin SHALL accept it when the account still holds the step in the same run and agreement, record it with the local time and `late`, and refuse it with 409 and the reason when another performer took the step, the run is final or the agreement ended.
A mark SHALL be keyed by `(run, step, ev, sid)` among the latest mark of its step: a resend of that mark is a no-op, and a step that starts again after a failed fix round, in the same session, is a new mark.
Only a `done`, `fail`, `stop` or `rolled-back` SHALL be reported late; any other mark with `late` SHALL be refused with 400, and a step of a `plugin` run SHALL NOT start while the plugin is unreachable.
A line of the outbox SHALL be sent as the account that wrote it (any pass, the timer's too, sends it under that account), because the plugin judges a mark by its sender; a line whose sender has no identity on the machine SHALL stay, be said once, and hold back no other line; the plugin SHALL say in the body of a refusal of a late mark that it wrote the refusal into the run's timeline (`recorded`), and a client SHALL drop a line if and only if the refusal says so, whatever its reason; any other refusal, a sender with no identity or none recorded, and no answer SHALL keep the line and hold back the later lines of the same run and step.
A report that waits in the outbox, and one the plugin refused, SHALL NOT count in the tool's own reading of the run.

#### Scenario: the plugin is down at a start
- **WHEN** a step of a `plugin` run is about to start and the plugin does not answer
- **THEN** `start` is refused saying so, nothing is written locally as a start, and no step runs without a journal
Test: tests/test_plan_runs_authority.py Offline.test_a_step_of_a_plugin_run_does_not_start_while_the_plugin_is_unreachable

#### Scenario: done after an outage
- **WHEN** `done` was written offline and the plugin answers again
- **THEN** the mark is accepted with both times, once, even when sent twice
Test: mattermost-plugin/server/authority_test.go TestLateADoneAfterAnOutageIsAcceptedOnceWithBothTimes; tests/test_plan_runs_authority.py Offline.test_the_outbox_is_sent_when_the_plugin_is_back_once_even_when_the_answer_is_lost

#### Scenario: a store that fails
- **WHEN** the store fails while the plugin judges a report
- **THEN** the answer is a server error and the client keeps its report in the outbox; only a plan that cannot be read is a conflict
Test: mattermost-plugin/server/authority_test.go TestAStoreErrorIsNotAConflict, TestAnUnreadablePlanIsAConflict

#### Scenario: a session that is gone
- **WHEN** a session wrote a `done` offline and never wrote again, and the plugin is back
- **THEN** the timer's pass delivers it as that session's account and the line goes; a line whose sender has no identity here stays, said once
Test: tests/test_plan_runs_authority.py Offline.test_a_session_that_wrote_a_done_and_never_wrote_again_has_it_delivered_by_the_timer_as_that_session, Offline.test_a_line_whose_sender_has_no_identity_here_stays_and_is_said_once, Offline.test_a_refusal_that_is_not_about_the_step_keeps_the_line

#### Scenario: a report in the outbox is not a mark here
- **WHEN** a `done` waits in the outbox, or the plugin refused it
- **THEN** the local reading of the run does not follow it
Test: tests/test_plan_runs_authority.py Cache.test_a_report_in_the_outbox_is_not_followed_locally_until_the_plugin_has_it, Cache.test_a_late_report_the_plugin_refused_never_becomes_a_done_here

#### Scenario: only a report is late
- **WHEN** a `start`, `take`, `go` or `decide` is sent with `late`
- **THEN** it is refused with 400
Test: mattermost-plugin/server/authority_test.go TestLateOnlyAReportCanBeLate

#### Scenario: taken meanwhile
- **WHEN** another performer took the step while the first was offline and the first now sends `done`
- **THEN** the plugin refuses it with the reason, the curator is told, and the timeline shows the refusal
Test: mattermost-plugin/server/authority_test.go TestLateARefusalSaysWhyIsRecordedOnceAndKeepsTheJournal; tests/test_plan_runs_authority.py Offline.test_a_late_mark_the_plugin_refuses_is_dropped_said_and_told_to_the_curator

### Requirement: A person's act on a plugin run rests on the edge's press record of that act
For a `plugin` run the card that asks a person for an act (the ok of her step, her answer to a condition, the go of a Confirm step) SHALL carry as its one command block `mark run <run> step <step> <act>` and end its title with ` — run <run>, step <step>`; its title SHALL name the step by its code and its `say:` line (``step `0200-install` — Install the plugin``) and stay within 160 characters, keeping the code and the start of the `say:` line; the press record that ai-most hands back SHALL travel with the mark, and the plugin SHALL take the act only when the record is the edge's, of an unedited card of that title and block, asked for by a bot that may publish the playbook, pressed by a person who may give the act, and no one who may give it pressed the other way first.
A step's Cannot SHALL be the answer no to the card that asks for its `done`; a condition's answer SHALL be the press itself, and the `value` of a mark SHALL equal it.
One record SHALL give one act; a person's step SHALL take no mark but her ok, her Cannot and her answer.
A person's act has no session of hers, so the tool SHALL give it one of its own, the press (`edge:<record>`), and the plugin SHALL refuse a mark with no session with 400 before it reads the record.

#### Scenario: the ok of a person's step
- **WHEN** the person presses yes on the card of her step in a `plugin` run
- **THEN** the card named the act and the run, and the mark went to the plugin with the record
Test: tests/test_plan_runs_authority.py PersonActs.test_the_ok_of_a_person_step_names_the_act_and_its_record_goes_with_the_mark, ConditionAnswer.test_a_persons_answer_to_a_condition_is_a_mark_with_the_record_and_a_sid_of_its_own, StubIsAsStrictAsTheRoute (the bodies of tests/vectors/mark-body.json), PersonActs.test_the_cannot_of_a_person_step_is_her_no_to_the_card_that_asks_for_the_done; mattermost-plugin/server/authority_test.go TestMarkActVectors, TestAuthorityABotNeverMarksAPersonsStepAndAPersonsActNeedsAnEdgeRecord

#### Scenario: the go of a Confirm step
- **WHEN** an approver presses yes on the go card of a `plugin` run, or `aipb playbook start <run-id> <step>` starts a Confirm step by run id
- **THEN** the go carries the record and the step may start; by run id, the run detail of the Confirm step carries `confirm`, `group`, `say`, `do`, `ensure` and `else` (with no secret in them), and `start` orders the card itself, then sends the `go` mark with the record and the session `edge:<record>` before `start`
Test: tests/test_plan_runs_authority.py ConfirmGo.test_the_go_card_of_a_confirm_step_names_the_go_and_its_record_goes_with_the_mark; tests/test_plan_run_marks.py ConfirmGo.test_start_asks_the_go_card_posts_the_step_and_marks_go_then_start, ConfirmGo.test_the_go_card_title_names_the_step_by_its_code_and_its_say, ConfirmGo.test_a_press_with_no_record_marks_nothing, ConfirmGo.test_the_plugins_refusal_of_the_go_mark_stops_before_the_start; mattermost-plugin/server/authority_test.go TestAuthorityTheGoOfAConfirmStepIsAPersonsActOfAnApprover; mattermost-plugin/server/runs_test.go TestRunDetailOfAConfirmStepCarriesItsFields

#### Scenario: a card that does not name the act
- **WHEN** the title of the card does not name the run and the step, or a person who may give the act pressed the other way first
- **THEN** the plugin refuses the act
Test: mattermost-plugin/server/authority_test.go TestAuthorityTheTitleOfAnActCardNamesTheRunAndTheStep, TestAuthorityTheFirstPressOfAnEligiblePersonDecidesTheCard, TestAuthorityAPersonsAnswerToAConditionIsThePressItself

### Requirement: A local run is adopted only when the folds agree
`aipb playbook adopt` SHALL make the plugin fold the lines it holds and compare the marks per step and the agreement digest with the local fold.
When equal the plugin SHALL write an `adopt` event and flip the run to `plugin`, carrying over a started step with its holder and start time.
When they differ it SHALL name the first differing step and leave the run `mirror`.
A run whose plan has a `Lock:` SHALL be adopted only when no other run holds that lock; otherwise adoption SHALL be refused naming the holder.
After the flip `aipb` SHALL refuse to write that run's marks locally.

#### Scenario: equal folds, a step started
- **WHEN** a mirrored run has one step started and not done and the folds are equal
- **THEN** the run flips, `within:` counts from the real start, and the holder's `done` is accepted
Test: mattermost-plugin/server/authority_test.go TestAdoptEqualFoldsFlipTheRunAndCarryAStartedStep; tests/test_plan_runs_authority.py Adoption.test_equal_folds_flip_the_run_and_the_next_mark_goes_through_the_plugin

#### Scenario: adoption into a held lock
- **WHEN** a local run of a plan with `Lock: prod` is adopted while another run holds `prod`
- **THEN** adoption is refused naming the holder and the local journal still decides
Test: mattermost-plugin/server/trigger_test.go TestLockAdoptionIsRefusedIntoAHeldLock

#### Scenario: different folds
- **WHEN** the local journal has a mark the plugin does not hold
- **THEN** adoption is refused naming the step, and the local journal still decides
Test: mattermost-plugin/server/authority_test.go TestAdoptDifferentFoldsNameTheFirstDifferingStepAndChangeNothing; tests/test_plan_runs_authority.py Adoption.test_different_folds_name_the_step_and_the_run_stays_the_local_journals

### Requirement: A run is requested, never started by a page
A valid request SHALL create a run in `requested`, pinned to the agreed version and digest in force, with the values of its case.
A request that is itself invalid (values outside the bounds, a window that is empty once the values are put in, an unknown plan, a role without a current standing agreement) SHALL be refused with 409 and a reason and SHALL create nothing.
A valid request for a version that has no current agreement SHALL create the run, order no go card, and tell the approvers and the requester which part to agree; such a run SHALL NOT lapse while it waits.
Only an approver who is a person, the bot of a role listed in the concept's `by:` (the bot's login is the role name and the bot belongs to the person who owns the playbook), or (slice 7) the plugin for an event may request, and every other account SHALL be refused with 403 and a reason.
For a concept with an `autorun:` block the values SHALL lie inside its bounds; a plan without the block SHALL take no values from a request.
For a concept whose `autorun:` block says `limit: none` the plugin SHALL count no request limit: every request by a listed role SHALL be created.
For a block with `N per <m|h|d>` the plugin SHALL count the runs of trigger `autorun` of the playbook that took place in the window: a run took place when its go was given or its `go: none` began it (its `go_at` is after the window's start), including a run put in the queue, and its phase is not `declined`.
A run still `requested`, a declined run, a run whose go card lapsed and a run withdrawn or cancelled before its go SHALL NOT count.
The window SHALL be counted by the moment the run took place (`go_at`), not by the moment it was asked for.
When the runs that took place in the window are already `N`, a new request by a listed role SHALL be refused with 409 `limit <N> per <period> reached (<took> took place in the window)`.
The Start button SHALL only make a request.
For a concept with an `autorun:` block a request by a role SHALL need a current standing agreement: a row kept by the plugin whose digest equals that of the concept, its includes and its files in the version in force and which is active (not withdrawn and, when it has a term, whose term is not over); an import that changes any of them SHALL withdraw it at once.
The plugin SHALL read no agreement from any person's machine.
For a concept with a `start:` block a role's request SHALL name its condition: `on` the number of the `on:` line (1..N), `since` how long the condition has held and `seen` how long ago it was seen, in seconds; a person's Start SHALL name no condition (400), a request for a concept without the block SHALL name no condition (400), and a concept with a `start:` block but no `autorun:` block (or an unreadable `start:` block) SHALL be refused with 409. A request missing `on`, `since` or `seen`, naming an `on` outside the conditions, or with a negative time SHALL be refused with 400; a `since` shorter than `for` or a `seen` longer than `within` SHALL be refused with 409. After a run the playbook started on its own, another start on its own inside `repeat` SHALL be refused with 409 naming the run that started, whichever condition is named, and no run SHALL be created; the repeat SHALL be counted in the same step as the insert under the playbook's lock.
The run SHALL keep its condition (`on`), and its `run-requested` line SHALL carry the condition and both times; the standing agreement view SHALL carry `on`, `for`, `within` and `repeat`.

#### Scenario: a role requests a rollout
- **WHEN** the bot of a listed role requests a run with values inside the bounds
- **THEN** the run is `requested`, the go card is ordered and the answer says the first actor is told at go
Test: mattermost-plugin/server/trigger_test.go TestRequestARoleRequestsARollout; tests/test_plan_request.py Request.test_a_role_asks_for_a_run_of_a_shared_concept_and_the_plugin_waits_for_the_go

#### Scenario: the standing agreement is withdrawn
- **WHEN** a merge edits the concept and the listed role then requests a run before the person gives the standing agreement again
- **THEN** the plugin refuses it with 409 "no current standing agreement" and creates nothing
Test: mattermost-plugin/server/trigger_test.go TestStandingIsWithdrawnByAMergeThatEditsTheConcept, TestStandingTheAgreementIsTheCardsPressAndNoRoleRequestsWithoutIt, TestStandingNeedsAPersonsPressOfAnApproverOnACardThatNamesTheDigest; tests/test_plan_request.py AskStanding

#### Scenario: no agreement for the new version
- **WHEN** a plan without an autorun block has a new version whose agreement card is not pressed and an approver presses Start
- **THEN** no go card is ordered, the run stays `requested`, and the approvers are told which part to agree first
Test: mattermost-plugin/server/trigger_test.go TestRequestNoAgreementForTheNewVersionTheRunWaitsAndNoCardIsOrdered

#### Scenario: outside the bounds or not listed
- **WHEN** a value is outside the bounds, or the requester is a bot of a role that is not listed
- **THEN** the plugin refuses it and creates nothing
Test: mattermost-plugin/server/trigger_test.go TestRequestOutsideTheBoundsOrNotListed, TestRequestAPersonStartsOnlyAsAnApprover, TestRequestTheLimitOfAutorunHolds, TestRequestAnEmptyWindowIsRefusedOnceTheValuesAreIn; mattermost-plugin/server/autorun_test.go TestAutorunBlockVectors, TestAutorunValueVectors; tests/test_vectors.py AutorunBounds; mattermost-plugin/server/start_test.go TestStartBlockVectors, TestStartNeedsAnAutorunBlock, TestStartTheConceptStartBlockUnreadableIsRefused409; tests/test_vectors.py StartConditions

#### Scenario: a start condition is named
- **WHEN** a listed role requests a run of a concept with a `start:` block and names condition 1, how long it has held and how long ago it was seen
- **THEN** the run is `requested`, its condition is kept, its request line names the condition and both times, and the standing view names the conditions and durations
Test: mattermost-plugin/server/start_test.go TestStartAValidRequestNamesTheConditionAndIsRecorded, TestStandingViewNamesTheStartConditions

#### Scenario: a condition too young or too stale
- **WHEN** the condition has held shorter than `for`, or was seen longer ago than `within`, or the request names no condition or an `on` outside the conditions
- **THEN** the plugin refuses it with 409 or 400 naming the reason and creates nothing
Test: mattermost-plugin/server/start_test.go TestStartTooYoungOrTooStaleIsRefused409, TestStartAMissingConditionIsRefused400

#### Scenario: repeat holds another start on its own
- **WHEN** the playbook already started a run on its own and a listed role requests another inside `repeat`, whichever condition it names, and then requests after the window
- **THEN** the request inside the window is refused with 409 and no run is created, and after the window the run is created
Test: mattermost-plugin/server/start_test.go TestStartRepeatHoldsEveryOtherStartOnItsOwn

#### Scenario: a person's Start names no condition
- **WHEN** a person's Start names a start condition, or a request names one for a concept without a `start:` block
- **THEN** the plugin refuses it with 400 and creates nothing
Test: mattermost-plugin/server/start_test.go TestStartAPersonsStartNamesNoCondition, TestStartAConceptWithNoStartBlockTakesNoCondition

#### Scenario: Start for a plan with no autorun block
- **WHEN** an approver presses Start on a plan that has no `autorun:` block and sends values
- **THEN** the values are refused and the run, if any, is the agreed case as it is
Test: mattermost-plugin/server/trigger_test.go TestRequestStartForAPlanWithNoAutorunBlockTakesNoValues; mattermost-plugin/webapp-test/main.test.js the Start box asks and decides nothing

#### Scenario: no limit of requests
- **WHEN** the concept says `limit: none` and a listed role requests seven runs
- **THEN** all seven are created
Test: mattermost-plugin/server/trigger_test.go TestRequestNoLimitLetsEveryAutorunRunThrough

#### Scenario: the limit counts the runs that took place
- **WHEN** a listed role requests a run of a concept with `limit: 1 per 1d` whose go card is not pressed, or whose run is declined, lapses or is withdrawn before its go, and then requests again; and again after a run's go is pressed or `go: none` begins it
- **THEN** every request while no run took place is created, and the request after a run took place is refused with 409 `limit 1 per 1d reached (1 took place in the window)`
Test: mattermost-plugin/server/trigger_test.go TestRequestLimitDoesNotCountARequestWaitingForGo, TestRequestLimitCountsARunOnceItsGoIsPressed, TestRequestLimitDoesNotCountDeclinedLapsedWithdrawn, TestRequestLimitCountsARunStartedByGoNone, TestRequestALimitOfOneStillRefusesTheSecond, TestRequestTheLimitOfAutorunHolds; mattermost-plugin/server/store_trigger_test.go TestMemoryStoreTheRequestsAndTheStanding, TestSQLStoreTheRequestsAndTheStanding

### Requirement: The press of an approver on the go card starts the run
For a plan with `Go: approvers` the plugin's bot SHALL order a go card in the run's thread, addressed to the accounts on both `Approvers:` and `Confirmers`, whose text and command block name the playbook, the version, the digest and the values.
The first valid `yes` of an account on `Approvers:` and on `Confirmers`, under the checks of the agreement, SHALL start the run, and a valid `no` that came first SHALL decline it.
The owner and the co-owner SHALL be equals.
When the agreed version changed before the press the plugin SHALL NOT start the run and SHALL close the card as stale; it SHALL order a fresh card only for a version that has a current agreement, and otherwise the run SHALL stay `requested`.
A press the plugin refuses SHALL be answered on the card and a fresh card ordered, at most three times per run.
A pressed go, a decline and a lapse SHALL cancel the reminder and lapse clocks of the run.
A plan with `Go: none` SHALL go from `requested` to `running` at once.
A run a listed role requests under a current standing agreement for a concept whose `autorun:` block says `go: none` SHALL go from `requested` to `running` at once, or to `queued` while its lock is held, as a plan with `Go: none`: no go card is ordered, the quiet hours do not hold it, and the answer names `autorun go: none`; the line SHALL NOT change a person's Start on the same playbook, which still orders the go card of the header, and without a current standing agreement the role's request is still refused with 409. A request still `requested` after `GoWithin` SHALL become `lapsed`; a `queued` run SHALL NOT lapse.

#### Scenario: the autorun block says go: none
- **WHEN** a listed role requests a run of a concept whose `autorun:` block says `go: none` and the standing agreement is current, or a person presses Start on the same playbook
- **THEN** the role's run is running at once (or queued behind its lock), no go card is ordered and no confirmer is needed; the person's Start still orders a go card; without the standing agreement the role's request is 409
Test: mattermost-plugin/server/trigger_test.go TestAutorunGoNoneStartsAtOnceAndAsksNoOne, TestAutorunGoNoneWithALockQueuesTheSecond, TestAutorunGoNoneAsksNobodySoNoConfirmerIsNeeded, TestAutorunGoNoneDoesNotCoverAPersonsStart, TestAutorunGoNoneStillNeedsAStandingAgreement, TestStandingViewNamesGoNoneAndTheLimit

### Requirement: The standing agreement card is ordered in the playbook's thread, has a term and a page of its own
`POST /api/v1/playbooks/{name}/standing/card` with `{"state": "on"|"off", "thread": "<post id>"}` SHALL order the standing agreement card by the plugin's bot in the playbook's thread, checking the bot, the publisher, the latest version and its block; `POST /api/v1/playbooks/{name}/standing` SHALL stay for concepts without `term:` and refuse a concept with `term:` with 409. The consent card SHALL be a confirmation card (no `term:`) or an ask card whose options are the term ladder of `term:` (`tests/vectors/standing-terms.json`: the shorter steps and the full term last as `rec`); the withdraw card SHALL be an ask card with two options named by their words — `keep the agreement` first and recommended (`rec` 1) and `withdraw the agreement now` second — its context `standingLine(name, "off", digest)` and a question line, its one part naming who gave the agreement now, term and until and what each answer does; its press SHALL be accepted only from a person who is an approver and confirmer of the version, on the card ordered for the current digest, for an option the concept gives now, and otherwise the card is closed and the thread says the concept changed.
On `on` the plugin SHALL keep the agreement with its chosen `term_secs` (0 without `term:`), close the other consent cards, order a withdraw ask card in the same thread (`TTL` `min(term, cardTTL)`), keep its id in `withdraw_card` in `aipb_standing_card` and on the agreement, post who gave it, term, until and the permission page link, and resume waiting runs; an answer of `keep the agreement` SHALL change nothing, forget the card row and say in the thread who kept it, an answer of `withdraw the agreement now` SHALL withdraw the agreement with `withdrawn_why` naming the presser, close the cards and say so, and an old confirmation withdraw card SHALL still be accepted on its confirmation record.
Migration 16 SHALL add `aipb_standing.id`, `term_secs`, `withdraw_card`, `aipb_standing_card` and `aipb_run.standing_id`; the standing view SHALL carry `status` `active | expired | withdrawn | none`, `term_secs`, `term`, `until` and each row's `id` and state; an agreement SHALL expire by itself at `given_at + term_secs`, read `expired`, and close when the digest is given again; a mark refused because its agreement expired SHALL be 409 `agreement-ended`, and a re-given agreement SHALL let later marks pass.
`GET /api/v1/permissions/{id}` SHALL return the agreement and its runs, the page `/plug/ai-playbooks/permission/<id>` SHALL show them, the run page SHALL link the agreement of its `standing_id`, and the `go-pressed` line of a run without a go card SHALL carry `why` naming the agreement, its giver, term and until (or `Go: none`); the mandate of a `go: none` run SHALL come from the current agreement of its version's digest whose `id` is `standing_id`.

#### Scenario: the card is ordered, the term chosen and the withdraw card works
- **WHEN** a person orders `on` for a concept with `term: 12h`, chooses `2h`, and later answers `keep the agreement` or `withdraw the agreement now` on the withdraw ask card
- **THEN** the ask card offers the ladder with `12h` as `rec`, the agreement is kept with `term_secs` 7200, the withdraw card lives 2h and asks with the two words, keeping changes nothing, withdrawing withdraws the agreement and closes the cards, and a changed withdraw spec or an old confirmation card is refused or taken on its record
Test: mattermost-plugin/server/standingcard_test.go TestStandingCardConfirmGivesTheAgreementOrdersTheWithdrawCardAndItWithdraws, TestStandingCardAskChoosesTheTermFromTheLadderAndTheWithdrawCardLivesThatLong, TestStandingCardAskRefusesATermThatTheCardChanged, TestStandingWithdrawAskCardKeepsTheAgreementOnOptionOne, TestStandingOldConfirmWithdrawCardStillWithdraws, TestStandingWithdrawAskCardRefusesATamperedSpec, TestStandingTheOldRouteRefusesAConceptWithATerm, TestStandingCardRouteNeedsABotThatMayPublishAndAThread; mattermost-plugin/server/autorun_test.go TestStandingTermOptionsVectors

#### Scenario: a term ends in the middle of a run
- **WHEN** the term of the agreement of a running concept run is over and its actor marks a step, then the same digest is given again
- **THEN** the mark is refused with 409 `agreement-ended` naming the term, the status reads `expired`, and a re-given agreement on a new card lets the mark pass
Test: mattermost-plugin/server/standingcard_test.go TestStandingATermEndsByItselfAndTheAgreementIsGivenAgainOnANewCard, TestStandingExpiredMidRunStandsAndAnewStandingLetsItGo

#### Scenario: the mandate, the journal and the permission page
- **WHEN** a listed role requests a run of a concept with `go: none` under the agreement, it runs and its actor asks the mandate
- **THEN** the mandate covers the step's command naming the agreement and its giver, the run keeps `standing_id` and its `go-pressed` line names the agreement, and the permission page and `GET /api/v1/permissions/{id}` show it and its runs
Test: mattermost-plugin/server/mandate_test.go TestMandateFromTheStandingAgreementOfAGoNoneRun; mattermost-plugin/server/standingcard_test.go TestStandingRunRemembersTheStandingAgreementAndThePermissionPageShowsItsRuns; mattermost-plugin/webapp-test/main.test.js; tests/test_plan_request.py AskStanding; tests/test_plan_links.py Standing

#### Scenario: either approver
- **WHEN** the co-owner presses ✅ and the owner presses ✅ a second later
- **THEN** one run starts, the first press is recorded as the go, and the second is a no-op
Test: mattermost-plugin/server/trigger_test.go TestGoEitherApproverStartsTheRunOnceAndTheSecondPressIsANoOp

#### Scenario: a press by a bot or a stranger
- **WHEN** a bot, or a person not on `Approvers:`, presses or sends a record
- **THEN** the run stays `requested`
Test: mattermost-plugin/server/trigger_test.go TestGoABotOrAStrangerStartsNothingAndTheRefusalBringsAFreshCard, TestGoAtMostThreeFreshCardsThenTheRequesterIsToldByDirectMessage, TestGoTheCardMustBeTheOneTheRunOrdered

#### Scenario: the agreement moved
- **WHEN** a new version is agreed between the request and the press
- **THEN** the old card is closed as stale, a fresh card names the new version, and nothing started
Test: mattermost-plugin/server/trigger_test.go TestGoTheAgreementMovedTheCardIsStaleAndNothingStarted, TestGoTheValuesThatLeftTheBoundsOfANewVersionDeclineTheRun

#### Scenario: the agreement moved and the new version is not agreed
- **WHEN** a merge makes version n+1 between the request and the press and nobody has agreed it
- **THEN** the old card is closed as stale, no fresh go card is ordered, and the run stays `requested` until the agreement is current
Test: mattermost-plugin/server/trigger_test.go TestGoTheAgreementMovedAndTheNewVersionIsNotAgreedNoFreshCardIsOrdered

#### Scenario: an approver outside the confirmers
- **WHEN** an approver who is not on `Confirmers` is not addressed by the card
- **THEN** the edge takes no press from him, and a refused press of any other kind brings a fresh card
Test: mattermost-plugin/server/trigger_test.go TestGoAnApproverOutsideTheConfirmersIsNotAddressed

#### Scenario: a pressed go cancels the clocks
- **WHEN** the go is pressed and the run is queued behind a lock for longer than `GoWithin`
- **THEN** the run is not lapsed and no reminder is posted
Test: mattermost-plugin/server/clock_test.go TestClockAPressedGoCancelsTheClocks, TestClockADeclineCancelsTheClocks

#### Scenario: nobody presses
- **WHEN** `GoWithin` passes
- **THEN** the run is `lapsed`, the requester is told and the card is closed
Test: mattermost-plugin/server/clock_test.go TestClockNobodyPressesTheRunLapses, TestClockAGoCardWithNoAgreementDoesNotLapse

#### Scenario: the go card is reminded
- **WHEN** a go card waits for a press
- **THEN** the approvers are reminded in the thread after `RemindEvery`, then after twice that, then after four times that, and never again
Test: mattermost-plugin/server/clock_test.go TestClockTheGoCardIsRemindedThreeTimesWithDoublingGaps

### Requirement: A grant lets a role run a set of playbooks for a term and has its own page

A grant SHALL give a role (the username of the role's bot) the right to start autorun runs of a set of playbooks for a term, above the standing agreement of one playbook: a set is a folder (`folder`: `path.Match(value, SourcePath)` of the latest version; a non-git playbook never matches), a tag (`tag`: exact match in the `tags:` of the latest version's concept) or a list of names (`names`: at most 32, trimmed, sorted), and only unarchived playbooks with a latest version and a readable `autorun:` block are in it.
At the time the card is ordered the server SHALL snapshot the set — each playbook's name, latest concept digest and title — and keep the snapshot's digest (`set_digest`, sha256 of the sorted `name:digest` lines) on the card and in its spec; a grant SHALL cover a playbook only while the latest digest equals the snapshot item, so an edit takes the playbook out of the set and a playbook that appears later is not covered.
`POST /api/v1/grants/card` with `{"state": "on"|"off", "role", "kind", "value", "term", "thread", "grant"}` SHALL be accepted only from a bot, and for `on` only from the role's own bot (`u.Username == role`); `term` SHALL be a duration `^[0-9]+[mhd]$` from 1 second to 7 days; an empty set SHALL be 409, a duplicate active grant of the same selector SHALL be 409, and the consent card SHALL go to the Confirmers who are on the `Approvers:` line of every playbook of the set (sorted; none is 409 "nobody may give this right: no confirmer approves every playbook of <kind>:<value>"), the withdraw card to every Confirmer.
The consent card SHALL be a confirmation card or an ask card whose options are the term ladder of the term (`tests/vectors/standing-terms.json`), its command line SHALL be `grant playbooks to <role> <kind>:<value> term <label> set <set_digest[:12]>` (withdrawal: `withdraw the grant of playbooks to <role> <kind>:<value> grant #<id>`, `tests/vectors/grant-lines.json`), and its `TTL` SHALL be `cardTTL()` with `Agreement: true`.
A press of the consent card SHALL count only from a Confirmer who is on the `Approvers:` line of every playbook version in the snapshot (logins compared in lower case; a version with no such line falls back to its owner, as for the standing agreement), and its refusal SHALL say "<login> is not among the approvers of playbook <name>" for the first playbook by name that lacks the person; the press of the withdraw card SHALL count from any Confirmer.
A press SHALL be accepted only from a person who is a Confirmer, on the card the plugin ordered with the unchanged ask fields or confirmation record; before giving, the server SHALL recompute the snapshot and compare it with the card's `set_digest` — a changed set closes the card, says in the thread that the set changed and gives nothing.
On `on` the plugin SHALL keep the grant with its snapshot items, close the selector's other cards, order in the same thread the withdraw ask card (`TTL` `min(term, one week)`) whose context is `withdrawGrantLine(role, kind, value, id)` and a question, whose one part names the right, its giver, term, until and set, and whose two options are `keep the grant` first and recommended (`rec` 1) and `withdraw the grant now` second; an answer of `keep the grant` SHALL change nothing, forget the card row and say in the thread who kept it, an answer of `withdraw the grant now` SHALL withdraw the grant (`withdrawn_why` names the presser), close the cards and say so in the thread, a changed withdraw spec SHALL give nothing, and an old confirmation withdraw card SHALL still be accepted on its confirmation record; `on` also posts the right, its giver, term, until and the grant page link.
A request by a listed role SHALL be accepted when a current standing agreement of the digest is held or a current grant of the role covers `(playbook, digest)` (the standing agreement first: `standing_id`, else `grant_id`); the refusal SHALL name `aipb playbook grant-ask`.
The marks of a run SHALL pass while a current standing agreement of its digest or a current grant of its role covering the digest exists; an expired or withdrawn grant SHALL refuse with 409 `agreement-ended` ("the grant #%d for role %s has expired (term %s): a person gives it again" / "was withdrawn").
The mandate of a `go: none` run with `grant_id` SHALL come from that grant and name it, its giver, term and until in `why`; an expired or withdrawn grant SHALL refuse it.
The `go-pressed` line of a `go: none` run under a grant SHALL name the grant, its giver, term and until.
Migration 17 SHALL add `aipb_grant`, `aipb_grant_item`, `aipb_grant_card` and `aipb_run.grant_id`.
`GET /api/v1/grants[?role=<role>]` SHALL list grants newest first with their items, and `GET /api/v1/grants/{id}` SHALL add the items' playbook links and the runs of the grant; the page `/plug/ai-playbooks/grant/<id>` SHALL show the grant, its set and its runs, and the run page SHALL link "under the grant #N" when `grant_id` is set.
`aipb playbook grant-ask --role <role> (--tag <t> | --folder <glob> | --name a,b,...)
--term <dur> --thread <post>` SHALL order the consent card and print the ladder, the set and the link; `aipb playbook grant-ask --off <id> --thread <post>` SHALL order the withdraw card; `aipb playbook grants [--role <role>]` SHALL list the grants.

#### Scenario: a tag grant gives the right, a run starts under it and the withdraw card ends it
- **WHEN** a role's own bot orders an `on` card for a tag with a 12h term, a Confirmer presses ✅, the role requests an autorun run of a playbook in the set, then answers `keep the grant` or `withdraw the grant now` on the withdraw ask card
- **THEN** the grant keeps the snapshot of the set, the run carries `grant_id` and starts under the grant, the thread names the right and links `/grant/<id>`, keeping changes nothing, withdrawing withdraws the grant and closes the cards, and a changed withdraw spec or an old confirmation card is refused or taken on its record
Test: mattermost-plugin/server/grants_test.go TestGrantCardByTagGivesTheRightOrdersWithdrawAndARunStartsUnderIt, TestGrantWithdrawAskCardKeepsTheGrantOnOptionOne, TestGrantOldConfirmWithdrawCardStillWithdraws, TestGrantWithdrawAskCardRefusesATamperedSpec, TestGrantSelectorsFolderTagAndNamesAndTheSnapshotFollowsAnEdit; mattermost-plugin/webapp-test/main.test.js

#### Scenario: only the role's bot asks and only a Confirmer presses
- **WHEN** another bot orders the card, a stranger or a bot presses it, or the ask card's options or question differ from the ladder of the term
- **THEN** the request is refused with 403 or a 400/409, a refused press changes nothing, and a short term under 30m is asked on a confirmation card
Test: mattermost-plugin/server/grants_test.go TestGrantConfirmCardForAShortTermAndOnlyARoleBotAsksAndOnlyAConfirmerPresses, TestGrantCardPressNeedsAnUnchangedAskCardAndTheRightConfirmer, TestGrantPressCountsOnlyFromAnApproverOfEveryPlaybookOfTheSet, TestGrantConfirmCardPressNeedsAnApproverOfEveryPlaybookToo, TestGrantCardAddressesAreTheConfirmersApprovingEverythingAndNobodyIs409, TestGrantWithdrawStaysOpenToAnyConfirmer, TestGrantWithoutApproversTheOwnersPersonIsTheApprover, TestGrantOfAGitPlaybookWithoutApproversHasNoGiverAndIs409, TestGrantApproversAreComparedInLowerCase

#### Scenario: an edit takes a playbook out of the set and a changed set closes the card
- **WHEN** a playbook of the set is edited after the card was ordered and a person presses the card
- **THEN** the recomputed snapshot differs from `set_digest`, the card is closed, the thread says the set changed, and no grant is kept
Test: mattermost-plugin/server/grants_test.go TestGrantCardWithAChangedSetIsClosedAndGivesNothing, TestGrantSelectorsFolderTagAndNamesAndTheSnapshotFollowsAnEdit

#### Scenario: the grant expires in the middle of a run and the mandate names it
- **WHEN** a `go: none` run under a grant has its grant expire, its actor marks a step, and its actor asks the mandate before and after
- **THEN** the mark is refused with 409 `agreement-ended` naming the grant and its term, the mandate is `ok: false`, the `go-pressed` line and the mandate name the grant, its giver, term and until, and after a new grant covers the digest the mark passes
Test: mattermost-plugin/server/grants_test.go TestGrantExpiresMidRunStandsAndTheMandateAndGoPressedNameTheGrant; mattermost-plugin/server/store_trigger_test.go; mattermost-plugin/server/pg_test.go

#### Scenario: the CLI orders the cards and lists grants
- **WHEN** a role's bot runs `aipb playbook grant-ask` for a tag, a folder or names, for `--off <id>`, or `aipb playbook grants`
- **THEN** the card route is called with the selector, term and thread (or the grant id), the ladder, the set and the link are printed, the list filters by `--role`, and usage errors exit 2 without a call
Test: tests/test_plan_request.py GrantAsk; tests/test_vectors.py GrantLines

### Requirement: A lock allows one run at a time
For a plan with `Lock: <name>` at most one run per lock SHALL be `running` or `stood`; a second run SHALL NOT start while the lock is held, whatever its `Go:` says: after its go press or, for `Go: none`, at once, it SHALL be `queued` in the order of the presses or requests and SHALL start when the holder is final.
A lock SHALL NOT expire by time.

#### Scenario: a second rollout with no go
- **WHEN** a run of a plan with `Lock: prod` and `Go: none` is running and the role requests another
- **THEN** the second is `queued` and no step of it starts
Test: mattermost-plugin/server/trigger_test.go TestLockASecondRolloutWithNoGoWaitsInTheQueueAndStartsWhenTheFirstIsFinal, TestGoNoneStartsAtOnceAndAsksNoOne

#### Scenario: a second rollout
- **WHEN** a run is running and another run's go card is pressed
- **THEN** the second is queued at position 1, and starts when the first finishes
Test: mattermost-plugin/server/trigger_test.go TestLockASecondRolloutBehindItsGoStartsInTheOrderOfThePresses, TestLockTheQueueRechecksTheAgreementAtTheStart; mattermost-plugin/server/store_trigger_test.go lockRaceContract (memory and PostgreSQL)

#### Scenario: nothing else advances the queue
- **WHEN** the run that held a lock ends with no request, press or mark that the queue could hear
- **THEN** the next tick starts the run that waits first
Test: mattermost-plugin/server/clock_test.go TestClockTheTickAdvancesAQueuedRunWhenItsLockIsFreeWithNoOtherEvent

#### Scenario: a run that stands keeps the lock
- **WHEN** a run stands and another waits for its lock
- **THEN** the other stays queued until the first is final
Test: mattermost-plugin/server/clock_test.go TestStoodARunThatStandsKeepsItsLockAndShowsFirst

### Requirement: The plugin owns the clocks
For a `plugin` run the reminders of the go card, `GoWithin`, the start of a window, the waiting of a ready step, `within:` and the mark "the plan stood" SHALL be run by the plugin on the server's time, from a table of due clocks.
Each clock SHALL fire at most once per `(clock, n)`, a failed post SHALL be retried and not duplicated, and after downtime each overdue clock SHALL fire once and not once per missed period.
On a server with several nodes the tick SHALL run on one node at a time.
`aipb playbook watch` SHALL do nothing for a `plugin` run.
Every notice and card the plugin posts about a step (a ready step, a reminder, an overdue step, a stand and its card) SHALL name the step by its code and its `say:` line when the plan gives one (``step 0100-roll — Roll the release``), not by the bare id; the command block of a stand card (`continue run <run> step <step> stood <cause>`) SHALL stay exact.

#### Scenario: the plugin restarts
- **WHEN** the plugin is down across two reminder periods and starts again
- **THEN** one reminder is posted, not two
Test: mattermost-plugin/server/clock_test.go TestClockAfterDowntimeAnOverdueClockFiresOnceNotOncePerPeriod, TestClockTheLapseAndAReminderBothDueAfterDowntimeSayOnlyTheLapse

#### Scenario: a post fails
- **WHEN** the post of a due reminder fails and the next tick succeeds
- **THEN** exactly one post exists
Test: mattermost-plugin/server/clock_test.go TestClockAFailedPostIsRetriedAndNeverDuplicated, TestClockANoticeThatCannotBeDeliveredForADayIsGivenUp

#### Scenario: a laptop is closed
- **WHEN** the machine of the step's actor is off and the step is overdue
- **THEN** the curator is told by the plugin, with no local timer involved
Test: mattermost-plugin/server/clock_test.go TestClockALaptopIsClosedTheCuratorIsToldByThePluginWithNoLocalTimerInvolved, TestClockWithinTheCuratorIsToldOnceAndTheHolderIsWaitedForThenTheRunStands, TestClockAReminderNamesTheStepByItsIdAndSayAndNeverRepeatsItsWhat, TestStoodNobodyTakesAReadyStepAfterTheWaitingChain, TestWindowGoAfterTheWindowTheRunStandsAndAskedForTheCard; tests/test_plan_clocks.py WatchStepsAside

#### Scenario: a row fires once on one node
- **WHEN** several nodes tick and a row is due
- **THEN** exactly one fires it, and the page says when the tick last ran
Test: mattermost-plugin/server/store_clock_test.go TestStoreTheClocks, TestSQLStoreTheClocks; mattermost-plugin/server/clock_test.go TestClockATickIsOneRunOfTheClocksAtATimeAndSaysWhenItRan

#### Scenario: the clocks stalled
- **WHEN** the last tick is older than three ticks, or there was none
- **THEN** the page says the clocks stalled
Test: mattermost-plugin/server/clock_test.go TestClockTheClocksStalledAreSeenOnThePage; mattermost-plugin/webapp-test/main.test.js the clocks that stalled are said on the page

### Requirement: A run that has no clock gets its clocks
The plugin SHALL look, at its activation and then every five minutes, for a run that waits for its go on a card, runs or stands and has no row that has not fired, and SHALL make the rows its state needs.
What the plugin says to the account that asked for a run SHALL go to the person who owns it when that account is a bot, and a go card that could not be ordered for a day SHALL lapse its run.

#### Scenario: a run older than the clocks
- **WHEN** a run that waits for its go, or runs, has none of its rows
- **THEN** the next sweep makes them, and the lapse and the reminders work
Test: mattermost-plugin/server/clock_test.go TestClockARunOlderThanTheClocksOrWithoutItsRowsGetsThemAtTheNextSweep

#### Scenario: a run asked for by a role's bot
- **WHEN** the reminder or the lapse of such a run names its requester
- **THEN** the post in the run's thread mentions the person who owns the bot
Test: mattermost-plugin/server/clock_test.go TestClockWhatIsSaidToARoleBotIsReadByTheOwnerOfTheBot, mattermost-plugin/server/clock_example_test.go TestClockTheExampleRolloutRunsInItsWindowEndToEnd

#### Scenario: the edge is down at the end of the quiet hours
- **WHEN** the go card of a held request cannot be ordered
- **THEN** the tick tries again, and after a day the run lapses
Test: mattermost-plugin/server/clock_test.go TestClockAGoCardThatCouldNotBeOrderedIsTriedAgainAndAfterADayTheRunLapses

#### Scenario: a post that only looks like the plugin's or a person's
- **WHEN** a post of another account carries the props of a press or of a clock row
- **THEN** it does not stand for the plugin's post
Test: mattermost-plugin/server/clock_test.go TestClockAPostOfAnotherAccountWithTheRowsPropIsNotThePostOfTheRow

### Requirement: A window delays the step, not the run
A step with `not-before:` SHALL be ready only from that time on the server's clock, and when ready the plugin SHALL mention its actor; `within:` SHALL count from the later of the start and `not-before:`.
A time that has already passed when the go is pressed SHALL make the step ready at once, unless the step has a `not-after:` that has passed too; then the step SHALL NOT be ready, the run SHALL be `stood` with the reason "the window passed", and a card SHALL ask a person to run now, set a new window or stop the run.

#### Scenario: go after the window
- **WHEN** the go is pressed at 08:10 for a step with `not-before: 03:00` and `not-after: 05:00`
- **THEN** the step is not ready, the run is `stood` "the window passed", and a card offers run now, new window or stop
Test: mattermost-plugin/server/clock_test.go TestWindowGoAfterTheWindowTheRunStandsAndAskedForTheCard, TestWindowRunNowFromTheCardLetsTheStepStartAndMentionsItsActor, TestWindowStopFromTheCardStopsTheRun, TestWindowAPressOfAStrangerOnTheStandCardChangesNothing, TestWindowRunNowCallsTheActorAtOnceEvenWhenItWasCalledBefore; tests/vectors/window.json states (mattermost-plugin/server/plan_window_test.go TestWindowStateVectors)

#### Scenario: go before the window
- **WHEN** the go is pressed at 14:00 and the step says `not-before: 22:00`
- **THEN** the step is not ready until 22:00, then its actor is mentioned once
Test: mattermost-plugin/server/clock_test.go TestWindowGoBeforeTheWindowTheStepIsReadyAtItsTimeAndItsActorIsMentionedOnce, TestQuietHoursStartOfAWindowIsNotHeld

#### Scenario: go inside the window
- **WHEN** the go is pressed at 04:00 for a step with `not-before: 03:00` and `not-after: 05:00`
- **THEN** the step is ready at once and its actor is mentioned
Test: mattermost-plugin/server/clock_test.go TestWindowATimeThatPassedMakesTheStepReadyAtOnce

#### Scenario: the window closes
- **WHEN** the `not-after:` of a step passes with the step not started
- **THEN** the run stands with the card of the window; a step that started in its window is not stood
Test: mattermost-plugin/server/clock_test.go TestWindowTheCloseOfTheWindowStandsTheRunWhenTheStepWasNotStarted, TestWindowAStartedStepIsNotStoodByTheCloseOfItsWindow

#### Scenario: a start outside the window
- **WHEN** the plugin gets a `start` before the `not-before:` or after the `not-after:` of its step
- **THEN** it is refused with the window named, and a local `aipb playbook start` is refused the same
Test: mattermost-plugin/server/clock_test.go TestWindowGoBeforeTheWindowTheStepIsReadyAtItsTimeAndItsActorIsMentionedOnce, TestWindowGoAfterTheWindowTheRunStandsAndAskedForTheCard; tests/test_plan_clocks.py LocalStart

#### Scenario: within counts from the later of the start and the not-before
- **WHEN** a step started before its window opened is carried over
- **THEN** its `within:` counts from the not-before
Test: mattermost-plugin/server/clock_test.go TestClockWithinCountsFromTheLaterOfTheStartAndTheNotBefore

### Requirement: The plugin writes to people in the thread and holds nothing back by a count
The plugin SHALL NOT write a direct message to a person: a question, a notice, a reminder, a lapse or a refusal for a person SHALL be a new post in the run's thread that mentions her by her resolved account name (a name that does not resolve is left out of the mention and the post is still made).
What addresses an actor of a step (the announcement of a ready step, a reminder, the notice of a holder or of the curator, a stand, a ping) SHALL be a new post with a real mention of the bot's login, however many posts of agents the thread holds, because an edit reaches nobody.
A reminder to an actor or a holder SHALL name the step by its id and never repeat its text, SHALL double every gap, the first too, from `ReadyWait` up to half an hour (2m, 4m, 8m, 16m, 30m, 30m for two minutes) and SHALL be said at most six times after the ready-now post (seven mentions of the actor in all) before the run stands.
A reminder to the people of a step SHALL be one post that mentions all of them, and a person who is the actor SHALL be mentioned by her resolved account, in the ready-now post too; a name that is no account SHALL never become a mention (`all`, `here` and `channel` least of all) and its markup SHALL be made harmless.
The names SHALL be looked up when a notice is delivered, never inside the decision of a clock; a lookup that fails SHALL leave the notice unsaid until the next tick, never said without its mention.
A reminder to a person SHALL never be sent for a final run; quiet hours SHALL hold the reminders of a chain to people, a stand that a clock brings about (unless a window of the run is open) and the go card of a request that arrives inside them, unless the plan allows a night go, and SHALL NOT hold the waking of an agent, the start of a window, a lapse, a refusal or a decline.
The actor of a step SHALL be able to pause the reminders of that step for a while through `POST /api/v1/runs/{run}/pause` with the body `{"step": "…", "why": "…", "for": "30m"}` (those fields only, nothing after the object; `why` one line of 1 to 200 characters; `for` a number and `m` or `h`, from 1m to 4h).
Only the bot that is the actor of the step SHALL pause it (`actorOf`, as for a mark): a person, another bot and a step of a person SHALL be refused with 403, a mirror run and a run whose phase is not `running` with 409, an unknown step with 404, and a bad step, reason, duration or body with 400. On the pause the plugin SHALL write a `nudges-paused` line with `by` the actor, the step, the reason and `value` the time until which the reminders are paused, leaving the run's state, its clocks and its lock untouched; the timeline SHALL show it as "reminders paused" with who and why.
In the chain of a ready step and of an overdue holder a pause SHALL hold the row until that time — neither a nudge nor the stand — without resetting the count of nudges, and after it the chain SHALL go on from the same row; a pause SHALL hold the stand at the end of the chain too; a mark of the step newer than the pause SHALL supersede it, and a later pause SHALL replace an earlier one.
`aipb playbook pause <run-id> <step> --why "<…>" --for <30m|1h>` SHALL check the run id, step, reason and duration before any HTTP call, send the route, print that the reminders of the step are paused on the server on 200 and print the refusal on any other answer; a local playbook SHALL be refused with no reminders to pause.

#### Scenario: a thread full of posts of agents
- **WHEN** many posts of agents end the thread and a reminder is due
- **THEN** it is a new post that mentions the approvers, and no direct channel is opened to anyone
Test: mattermost-plugin/server/clock_test.go TestNoticeThreadFullOfAgentPostsStillGetsTheActorsMentionAsANewPost, TestClockAPersonIsToldInTheThreadByMentionWhateverTheThreadHolds

#### Scenario: a reminder
- **WHEN** an actor does not start a ready step
- **THEN** each reminder names the step by its id with no text of it, the gaps double and stop at half an hour from the first on, and the run stands after the sixth
Test: mattermost-plugin/server/clock_test.go TestNudgeGapDoublesFromReadyWaitAndStopsAtHalfAnHour, TestClockAReminderNamesTheStepByItsIdAndNeverRepeatsItsText, mattermost-plugin/server/clock_thread_test.go TestClockTheFirstGapOfAChainIsCappedToo, TestClockTheFirstGapOfAHolderChainIsCappedToo

#### Scenario: a step of several people
- **WHEN** a step of two people waits and a reminder is due
- **THEN** it is one post that mentions both, and a retry after a lost answer does not post it again; a person who is the actor is mentioned in the ready-now post
Test: mattermost-plugin/server/clock_thread_test.go TestClockAStepOfSeveralPeopleIsOnePostPerReminderMentioningThemAll, TestClockAReminderThatWasMadeButNotConfirmedIsNotPostedAgain, TestClockAPersonWhoIsTheActorIsMentionedByHerAccountInTheReadyPost; mattermost-plugin/server/clock_test.go TestClockANoticeIsNotSentTwiceToTheRecipientsOnARetry

#### Scenario: the names of the actors
- **WHEN** the curator is named `ops` and the bot is `zed-ops`, or the curator is named `all`, or the list of bots is not there when a reminder is due
- **THEN** the stand mentions `@zed-ops`, `all` is never a mention, and the reminder waits for the next tick instead of being said without a mention
Test: mattermost-plugin/server/clock_thread_test.go TestStandTheCuratorIsMentionedByTheLoginOfItsBot, TestStandTheCuratorNamedAllOrHereIsNeverAChannelMention, TestClockAFailedLookupOfBotsIsNotBakedIntoAReminder, TestClockTheDecisionAsksTheServerNothing

#### Scenario: a decline
- **WHEN** an approver declines a run
- **THEN** one post says it, names who declined and mentions who asked
Test: mattermost-plugin/server/clock_thread_test.go TestClockADeclineIsOnePostAndItMentionsThePersonWhoAsked

#### Scenario: the decision card in a full thread
- **WHEN** many agent posts end the thread and the run stands
- **THEN** the decision card is ordered for the approvers and the stand is said in the thread
Test: mattermost-plugin/server/clock_test.go TestStoodTheDecisionCardIsOrderedAndTheStandIsSaidWhateverTheThreadHolds

#### Scenario: a night request
- **WHEN** a role requests a run at night and the plan does not allow a night go
- **THEN** the go card is ordered at the end of the quiet hours and nobody is woken
Test: mattermost-plugin/server/clock_test.go TestQuietANightRequestGoCardWaitsForTheMorning

#### Scenario: a plan that allows a night go
- **WHEN** a role requests a run at night and the plan says `Night: go`
- **THEN** the go card is ordered at once
Test: mattermost-plugin/server/clock_test.go TestQuietANightGoIsAllowedByThePlanThatSaysSo, TestWindowAValueMayNotStandInTheNightHeader

#### Scenario: night
- **WHEN** a reminder to a person falls inside the quiet hours
- **THEN** it is sent at their end, and an agent's wake-up in the same period is not held; a stand that a clock brings about is held too unless a window of the run is open
Test: mattermost-plugin/server/clock_test.go TestQuietHoursHoldAReminderToPeopleUntilTheirEnd, TestQuietHoursDoNotHoldTheWakingOfAnAgent, TestQuietAPersonsReminderOfAReadyStepIsHeldAndTheAgentsIsNot; mattermost-plugin/server/plan_window_test.go TestQuietHours; mattermost-plugin/server/clock_test.go TestQuietAStandBroughtByAClockIsHeldForTheMorningUnlessAWindowIsOpen, TestQuietAPersonWhoHoldsAnOverdueStepIsToldInTheThreadAndNotAtNight

#### Scenario: a pause holds the reminders
- **WHEN** the actor's bot pauses step 0100-pre of a running run for 30m and ticks come before the end of the pause
- **THEN** no nudge and no stand is posted or written; the `nudges-paused` line carries the step, the actor, the reason and the end of the pause, the timeline says "reminders paused", and the run keeps its state, clocks and lock
Test: mattermost-plugin/server/pause_test.go TestPauseTheActorHoldsTheNudgesAndTheStandForAWhile, TestPauseTheHolderChainAndTheStampOfTheStep

#### Scenario: after the pause the chain goes on
- **WHEN** the pause ends with no mark of the step
- **THEN** the chain of a ready step or of an overdue holder goes on from the same count of nudges and reaches its stand
Test: mattermost-plugin/server/pause_test.go TestPauseTheActorHoldsTheNudgesAndTheStandForAWhile, TestPauseTheHolderChainAndTheStampOfTheStep

#### Scenario: who may pause
- **WHEN** a person, another bot, a bot naming a step of a person or of another actor, a mirror run, a run that is not running, an unknown step or a bad reason, duration or body asks for a pause
- **THEN** the answer is 403, 409, 404 or 400 with the reason named and no line is written
Test: mattermost-plugin/server/pause_test.go TestPauseWhoMayAndWhatIsRefused; tests/test_plan_run_marks.py Pause

#### Scenario: a mark supersedes a pause
- **WHEN** a mark of the step is newer than the pause, or one pause follows another
- **THEN** the old pause no longer holds the chain and the later pause is the one that counts
Test: mattermost-plugin/server/pause_test.go TestPauseAMarkOfTheStepSupersedesIt, TestPausedUntilReadsTheLatestPauseAfterTheLastMark; tests/test_plan_run_marks.py Pause

### Requirement: The plan stood is a mark, not an end
A run SHALL be `stood` when a ready step has no performer that can take it after the waiting chain, or a started step has passed `within:` and its holder's waiting chain has ended without a mark, or the window of a step has passed (`not-after:`), and the curator and then the people who must decide SHALL be told in new posts and a card, whatever the thread holds.
Any later mark SHALL return it to `running`, recording how long it stood.
The list SHALL show `stood` runs first.
For a passed window the card SHALL offer to run now, set a new window or stop the run.
For the other causes what the plugin does for an executor that is gone is Decision 26 of the design: a step not yet started with another listed performer is taken over by that performer, any other case goes to a person by an edge card, and a step may opt out with `take: never`.

#### Scenario: the holder of a started step is gone
- **WHEN** a step started, `within:` passed and the holder's waiting chain ended with no mark
- **THEN** the run is `stood` and shows at the top of the list with a card for the approvers
Test: mattermost-plugin/server/clock_test.go TestClockWithinTheCuratorIsToldOnceAndTheHolderIsWaitedForThenTheRunStands, TestStoodARunThatStandsKeepsItsLockAndShowsFirst; mattermost-plugin/webapp-test/main.test.js a run that stands is drawn in the warning colour

#### Scenario: a passed window gets the window card
- **WHEN** a run stands because a window passed
- **THEN** the card offers run now, new window or stop the run, and no executor-gone card is ordered
Test: mattermost-plugin/server/clock_test.go TestWindowGoAfterTheWindowTheRunStandsAndAskedForTheCard, TestWindowTheCloseOfTheWindowStandsTheRunWhenTheStepWasNotStarted

#### Scenario: nobody takes a ready step
- **WHEN** the waiting chain of a ready step ends with no start
- **THEN** the run is `stood`, the curator is told, and a later `start` returns it to `running`
Test: mattermost-plugin/server/clock_test.go TestStoodNobodyTakesAReadyStepAfterTheWaitingChain

#### Scenario: the pilot's rollout from its example
- **WHEN** the example concept of `docs/examples/backend-rollout` is requested by its role, pressed by an approver and run in its window
- **THEN** each step is called at its window, the run ends, and the run that waited behind its lock starts
Test: mattermost-plugin/server/clock_example_test.go TestClockTheExampleRolloutRunsInItsWindowEndToEnd; tests/test_examples.py BackendRollout

### Requirement: What waits for whom is a list
The plugin SHALL list the runs that wait for the viewer on `GET runs?waits=me`, the longest wait first, each with what is expected (a go card to press, the card of a run that stands, a step to take) and since when, and SHALL list all runs grouped by category with state, queue position and age.
A run SHALL wait for an account when its go card is addressed to her, when it stands and the card that asks what to do is addressed to her, or when the step in hand is one she is named for; a run of the mirror, a run that has not begun or a run that ended SHALL wait for no one.
The page of a run SHALL show a timeline of the marks and of the plugin's own events (requested, go ordered and pressed, window open, reminders, pings, overdue, stood, adopted, late report accepted or refused), oldest first as the server gives it, newest first as the page draws it.
The page SHALL carry no button that decides.

#### Scenario: the owner's list
- **WHEN** a go card waits for the owner
- **THEN** the run is on her list with the time since the card, and the page has no go button
Test: mattermost-plugin/server/waits_test.go TestWaitsMeTheGoCardWaitsForTheApproversAndForNoOneElse; mattermost-plugin/webapp-test/main.test.js the list that waits for you says what is expected and for how long, and has no button that decides

#### Scenario: a step waits for its actor
- **WHEN** a run is running and its step in hand names an account
- **THEN** the run is on her list, not on the list of the person who owns her bot, since the start of the wait; a run that stands is on the lists of the approvers the card is addressed to
Test: mattermost-plugin/server/waits_test.go TestWaitsMeAStepWaitsForItsActorAndNotForTheOwnerOfTheBot, TestWaitsMeARunThatStandsWaitsForTheApproversCard

#### Scenario: what does not wait
- **WHEN** a run is declined, stopped or the mirror of a local journal
- **THEN** it is on no list; the oldest wait of those that remain is first
Test: mattermost-plugin/server/waits_test.go TestWaitsMeTheOldestWaitIsFirstAndAnEndedRunIsNotListed, TestWaitsMeAMirrorRunIsNotTheirs, TestWaitsMeTheOnlyAnswerOfTheQueryIsMe

#### Scenario: all runs, grouped
- **WHEN** the front page lists all runs
- **THEN** each group has its heading and each run its state, its place in the queue for its lock and its age
Test: mattermost-plugin/webapp-test/main.test.js the list of all runs is grouped, each row with its state, its place in the queue and its age, a playbook named like a property of an object is a group of its own

#### Scenario: the timeline
- **WHEN** a run was requested, went, was marked and pinged
- **THEN** its page shows each line in the order of the journal with its words, the plugin's own told from the marks, and a value of a secret is not shown, in the timeline or in the raw events of the same answer
Test: mattermost-plugin/server/waits_test.go TestTimelineMergesTheMarksWithThePluginsOwnEventsInTheOrderOfTheJournal, TestTimelineLeavesOutTheToolsOwnBookkeepingAndNamesEveryOwnEvent, TestTimelineTheValueOfASecretIsNotShown, TestTimelineTheRawEventsOfTheRunPageHideTheValueOfASecret, TestTimelineEveryTextFieldOfALineHidesASecret; mattermost-plugin/webapp-test/main.test.js the timeline is the server's, newest first, with the words, the proof and who sent it, an event of the plugin's own is told from a mark on the page of a run

### Requirement: Ping asks, it does not decide
A Ping (`POST runs/{run}/ping`) SHALL post one mention of the actor of the step the run waits for in the run's thread and record it in the timeline; it SHALL be allowed to an approver, the account that requested the run, an actor of the run's plan and the curator, limited to one per run, step and account per ten minutes and ten per account per hour; it is a new post whatever the thread holds.
Every other account SHALL be refused with 403, a run that is not on or a step the run does not wait for with 409, and a ping the limits refuse with 429 and the time left.
The page SHALL draw the Ping button only for an account that may press it.

#### Scenario: who may ping
- **WHEN** an approver, an actor, the curator or the requester pings the step in hand, and a stranger does
- **THEN** the first four are answered and the thread gets one mention each, the stranger is refused with 403 and nothing is written
Test: mattermost-plugin/server/waits_test.go TestPingWhoMay, TestPingTheAccountThatRequestedTheRunMay, TestPingMentionsTheActorInTheThreadWritesTheTimelineAndDecidesNothing; mattermost-plugin/webapp-test/main.test.js the page of a run draws the one new button, Ping, only for who may press it, and it asks and decides nothing

#### Scenario: pings in a row
- **WHEN** the same account pings the same step twice in a minute
- **THEN** the second is refused with the time left, and an eleventh ping of one account within an hour is refused whatever the run
Test: mattermost-plugin/server/waits_test.go TestPingOnePerRunStepAndAccountPerTenMinutes, TestPingTenPerAccountPerHourWhateverTheRun

#### Scenario: nothing to ping
- **WHEN** a run waits for its go, has ended, is a mirror, or the step named is not the one in hand
- **THEN** the ping is refused with 409
Test: mattermost-plugin/server/waits_test.go TestPingOnlyTheStepTheRunWaitsForOfARunThatIsOn

#### Scenario: the chat server refuses the message
- **WHEN** the message of a ping is not taken by the chat server
- **THEN** the answer is 502, nothing is written to the timeline and a failed send does not use up the limit, so a retry at once is taken
Test: mattermost-plugin/server/waits_test.go TestPingAFailedSendDoesNotUseUpTheLimit, TestPingTwoAtTheSameMomentTheSecondIsToldAndTheLineIsWrittenOnce, TestPingTheTextOfAStepWithNoActorDoesNotStartWithADash

#### Scenario: the thread is at its limit
- **WHEN** the thread already ends in many posts of agents
- **THEN** the ping is one new post that mentions the actor and the timeline has it
Test: mattermost-plugin/server/waits_test.go TestPingIsAThreadPostWhateverTheThreadHolds

### Requirement: Playbooks are read from git by commit
The plugin SHALL read playbooks from one configured repository of GitHub or GitLab with a read token from its settings, never write to it, and never read outside the configured root; the token and the webhook secret SHALL be plugin settings kept as secrets and SHALL appear in no route, page, log line or error text.
A webhook with a wrong signature SHALL be refused with 401 and change nothing: the signature (GitHub's HMAC-SHA256 of the body, GitLab's secret token, both compared in constant time) SHALL be checked before the body is read as anything but bytes, a body over a size limit SHALL be refused unread, and a webhook with no secret set SHALL be refused.
A valid one SHALL make the plugin fetch the tree at the pushed commit and assemble each playbook as `share` does (the same checks, the same assembly), with the digest v2 the tool computes from a checkout of that commit.
A commit that changes none of a playbook's files SHALL create no version and ask for no agreement.
A changed one SHALL create the next version with its commit, end the agreement of the old version, show the difference and order an agreement card for the new one from the plugin's own bot; the press of an approver on it SHALL agree the version as a press on a card of a person's bot does.
Runs under way SHALL stay on their version: the import never moves a run, and its marks are refused (the agreement of its version ended) until the owner decides.
The plugin SHALL order the agreement card of a version only while the setting `Confirmers` names who may agree, and no press SHALL agree a version from git while it is empty (the approvers come from the repository, so the server bounds them); a version without a card, for that reason or another, SHALL get it at the next look at the same commit, a failure that is not a setting tried a few times and then said on the page.
A re-import by an administrator, or a ref that came back to a commit imported before, SHALL make that commit's content the current version as a new version (none deleted) that asks for its agreement; the write SHALL be refused when the baseline it was decided on moved meanwhile (another node), and decided again.
A playbook whose folder is in the tree but cannot be read SHALL keep its versions, say why on the page and SHALL not be marked gone.
A poll SHALL cover a lost webhook, and an import SHALL be all or nothing per commit.
A commit SHALL be imported once: a redelivered webhook, a poll that meets a commit already imported, or two imports of one commit at the same moment SHALL write one import and the rest no-ops.
A commit that is not `ahead` of the last imported one by the platform's compare (a rewound or force-pushed ref) SHALL be held with the status "history rewound" and create nothing until an administrator re-imports, and no version SHALL ever be deleted by a history change.
A path that the platform names SHALL be used only if it is a clean path inside the configured root, and SHALL never build a path on the plugin's host or a statement of the database.

#### Scenario: an unrelated merge
- **WHEN** a merge touches other folders only
- **THEN** no version is created and no card is ordered
Test: mattermost-plugin/server/gitimport_test.go TestImportAnUnrelatedMergeMakesNoVersionAndNoCard

#### Scenario: a changed script
- **WHEN** a merge changes a script of an agreed playbook
- **THEN** version n+1 exists with its commit, the old agreement ends, and a card is ordered; a run under way stays on version n and its marks are refused until the owner decides
Test: mattermost-plugin/server/gitimport_test.go TestImportAChangedScriptMakesTheNextVersionAndARunUnderWayKeepsItsOwn, TestImportARevertCommitIsOrdinaryVersionThreeAndNeedsItsOwnAgreement

#### Scenario: a redelivered or rewound push
- **WHEN** the platform redelivers yesterday's push, or the ref is force-pushed back one commit
- **THEN** no version is created, the live agreement stays, and the status says "history rewound" for the second case
Test: mattermost-plugin/server/gitimport_test.go TestImportARedeliveredPushAndAPollOfTheSameCommitAreNoOps, TestImportARewoundRefIsHeldAndNoVersionEndsOrGoes, TestImportADivergedRefIsHeldToo, TestImportAnAdministratorsReimportDecidesAHeldImport, TestImportABaselineThatMovedUnderTheDecisionIsDecidedAgain, TestImportTheStoreWritesNothingWhenTheBaselineIsNotTheOneDecidedOn; mattermost-plugin/server/pg_test.go TestSQLStoreImportWritesNothingWhenTheBaselineIsNotTheOneDecidedOn

#### Scenario: one commit, one import
- **WHEN** the same commit reaches the store from two places at the same moment
- **THEN** one import is written and the other is told it is a duplicate
Test: mattermost-plugin/server/gitimport_test.go TestImportTheSameCommitRaisedAtTheSameMomentIsImportedOnce, TestImportTheStoreKeepsTheContractOnBothStores; mattermost-plugin/server/pg_test.go TestSQLStoreImportOfOneCommitAtTheSameMomentWritesOnce, TestSQLStoreImportIsAllOrNothing

#### Scenario: a forged webhook
- **WHEN** a call with a wrong signature arrives
- **THEN** the answer is 401 and nothing is fetched
Test: mattermost-plugin/server/gitimport_test.go TestHookAForgedCallIsRefusedBeforeAnythingIsReadOrFetched, TestHookGitLabsTokenIsComparedAndItsPushEventIsRead, TestHookOnlyTheWebhookIsOpenToACallWithoutAnAccount

#### Scenario: a big or odd body
- **WHEN** a signed call has a body over the limit, or is not a push to the configured branch with a commit id
- **THEN** the first is refused unread with 413, and the others are answered without an import or a read of the repository
Test: mattermost-plugin/server/gitimport_test.go TestHookABodyOverTheLimitIsRefusedUnread, TestHookOnlyAPushToTheConfiguredRefWithACommitIsTaken, TestHookTheCallsGoThroughTheGoroutineThePluginGivesAndNeverBlockTheAnswer, TestHookPushesQueueAsOneImportAfterTheOneInHand, TestHookAPanicInTheImportIsALogLineAndTheQueueGoesOn

#### Scenario: the agreement card of a version from git
- **WHEN** an import makes version n of a playbook
- **THEN** the plugin's bot orders a card in the channel of the runs' threads to the approvers who may press it, a press of an approver agrees the version, and no other press does
Test: mattermost-plugin/server/gitimport_test.go TestImportWithoutConfirmersNoCardIsOrderedAndNoPressAgreesAndTheCardComesWhenTheyAreSet, TestImportAVersionWithoutACardGetsItWithTheNextLookAtTheSameCommit, TestImportACardTheEdgeRefusesIsTriedAFewTimesThenGivenUpAndAReimportTriesAgain, TestImportTheCardSaysWhatHappensToARunUnderWay, TestImportAPushMakesVersionOneWithItsCommitAndOrdersACardForIt, TestImportAPressOnTheAgreementCardAgreesAndNoOtherPressDoes, TestImportANoOnTheAgreementCardDeclinesItAndALaterYesDoesNotUndoIt, TestImportACardAskedForByAnotherBotAgreesNothing, TestImportNoAgreementCardWithoutApproversButTheVersionIsImported, TestImportNoCardWithoutAChannelButTheVersionIsImported

#### Scenario: what is read from the tree
- **WHEN** a tree holds plans, cases with their concept, includes and files, folders outside the root and paths that are not clean
- **THEN** each playbook gets the text and the digest the tool makes from a checkout, and nothing outside the root or unclean is read or used
Test: mattermost-plugin/server/gitimport_test.go TestImportACaseFolderMakesTheTextAndTheDigestTheToolMakesFromACheckout, TestImportCRLFIsReadAsGitReadsIt, TestImportNothingOutsideTheRootIsReadAndNoUnsafePathIsUsed, TestImportAnIncludeOutsideTheRootIsRefusedWithItsPlaybook, TestImportLimitsAreTheSharesAndALargeOrSymlinkedPlaybookIsLeftOut, TestImportTwoFoldersOfTheSameNameAreNeitherTaken

#### Scenario: the two platforms
- **WHEN** the plugin reads the answers a platform's API gives, recorded as they are documented
- **THEN** GitHub and GitLab give the same head, tree, file and comparison through one interface, the token goes in a header and a redirect is not followed
Test: mattermost-plugin/server/source_test.go TestSourceGitHubReadsRecordedAnswers, TestSourceGitHubAnswersThatAreNotThePlatformsHappyPath, TestSourceGitLabReadsRecordedAnswers, TestSourceGitLabBehindAndUnknownCommit, TestSourceARedirectIsNotFollowedAndTheTokenStaysHome, TestSourceAFileBiggerThanAShareIsNotRead, TestSourceAPathOfThePlatformIsEscapedInTheAddress, TestSourceSettingsAreChecked

#### Scenario: the token and the secret
- **WHEN** the platform's answer repeats the token, or a state holds a secret
- **THEN** no error text, status page, route or log line shows the token or the webhook secret
Test: mattermost-plugin/server/source_test.go TestSourceTheTokenIsNotInAnyErrorText; mattermost-plugin/server/gitimport_test.go TestSourceStatusShowsTheStateAndNeverASecret, TestImportALogLineOfTheSourceIsCleanOfSecrets, TestImportScrubTakesSecretsOutOfAnyText

### Requirement: The repository being unreachable stops nothing
When the repository or the token fails, the plugin SHALL mark the import failed with the time and the error on the playbooks page, SHALL keep serving and running the stored versions, and SHALL retry with backoff (the poll's own gap, doubled at each failure in a row to a limit; a webhook is never held back by it); a playbook that left the tree SHALL be marked gone from the repository and get no new runs while its runs continue, and a playbook that is in the tree but could not be taken SHALL not be marked gone.
A name that came from git SHALL belong to the source, and `share` of it SHALL be refused.

#### Scenario: the token expired
- **WHEN** the platform answers 401 to the plugin
- **THEN** a run under way is unaffected, the page shows the failed import, and the next poll retries
Test: mattermost-plugin/server/gitimport_test.go TestImportAFailedRepositoryStopsNothingAndIsTriedAgainWithBackoff, TestImportAFailureInTheMiddleOfACommitTakesNothingOfIt, TestImportThePollKeepsTheETagOnlyOnceWhatItStandsForWasTaken, TestImportThePollLooksOnlyWhenItsTimeComesAndNeedsASource, TestImportBackoffDoublesToItsLimit, TestImportABadSettingImportsNothingAndSaysWhy

#### Scenario: a playbook leaves the tree
- **WHEN** a commit no longer holds a playbook's folder
- **THEN** it is marked gone from the repository on the page and in the list, takes no new run, keeps its versions and its runs, and is no longer gone when it returns
Test: mattermost-plugin/server/gitimport_test.go TestImportAPlaybookThatLeavesTheTreeIsGoneAndTakesNoNewRuns, TestImportAPlaybookThatCannotBeTakenIsNotGoneAndDoesNotStopTheOthers, TestImportAFolderThatCannotBeReadIsNotGoneAndKeepsItsVersions, TestImportTheBudgetOfACommitLeavesTheRestOfItsFoldersPresentAndTakesWhatFits, TestImportOneImportHasADeadline

#### Scenario: share of a name from git
- **WHEN** an account shares a name that the repository holds
- **THEN** the answer is 409 "this playbook comes from git", nothing is stored, and a name that never came from git is still the first publisher's
Test: mattermost-plugin/server/gitimport_test.go TestImportShareOfANameFromGitIsRefusedAndStoresNothing, TestImportAShareredNameIsNotTakenByGit

### Requirement: The category of a playbook is its folder
The plugin SHALL give each playbook from git the category of the folder that holds its own folder, below the configured root, and SHALL group the list by it.

#### Scenario: nested folders
- **WHEN** a playbook lives in `ops/rollout/`
- **THEN** its category is `ops/rollout` and the list shows it in that group
Test: mattermost-plugin/server/gitimport_test.go TestImportTheCategoryOfAPlaybookIsItsFolder, TestImportCategoryRelativeToTheRoot; mattermost-plugin/webapp-test/main.test.js categoryGroups puts each playbook in the group of its folder and the shared ones in the group with no name, first, SourceView tells the state of the import

### Requirement: A text about a playbook or a run links its page
Every card, notice and message that names a playbook or a run SHALL carry the link to its page — `<site>/plug/ai-playbooks/<name>` or `<site>/plug/ai-playbooks/run/<id>`, the site being the chat server's site URL — as the last line of the text or the last words of a card's description, and never inside a card's command block.
When the site URL is not known the text SHALL carry no link at all.
This holds for the plugin's own posts and cards (the request thread, the go card, the reminders, the lapse, the stand and its card, the notices of the clocks, the notices to people) and for the tool's (the agreement card, the notice to the next actor, the person's step card, the reminders and the overdue notice, `show`, `start` and the line of a request).

#### Scenario: a post of the bot
- **WHEN** the plugin's bot says anything about a run
- **THEN** the last line of the post is the link of that run, and a notice to a person ends the same way
Test: mattermost-plugin/server/links_test.go TestLinksEveryPostOfTheBotEndsWithTheLinkOfItsRun, TestLinksTheRequestThreadStartsWithTheLinkAndTheWaitingPostLinksThePlaybookToo

#### Scenario: a card
- **WHEN** a card is drawn with a link
- **THEN** the link ends its `why` within the card's limit and the command block is byte-identical to the one drawn without it
Test: mattermost-plugin/server/links_test.go TestLinksTheGoCardCarriesTheLinkOutsideItsCommandBlock, TestLinksALongGoalIsCutBeforeTheLinkNeverTheLink, TestLinksTheStandCardAndItsNoticeCarryTheLink; tests/test_plan_links.py Person.test_the_command_block_of_an_edge_card_is_the_same_with_and_without_the_link, Person.test_a_long_why_is_cut_before_the_link_never_the_link

#### Scenario: the site is not known
- **WHEN** the server has no site URL, or the answer is not an `http` or `https` address
- **THEN** no text, card or output carries a link, a relative one included, and no text ends with what a link would have left
Test: mattermost-plugin/server/links_test.go TestLinksNoSiteNoLinkAtAll, TestLinksTheSiteIsReadFromTheServersSetting; tests/test_plan_links.py Bridge.test_no_answer_no_aimost_no_bridge_an_old_aimost_and_a_bad_answer_are_no_site, Handover.test_without_a_site_the_notice_is_what_it_was, Requested.test_without_a_site_the_line_has_no_page_at_all, AgreementCard.test_without_a_site_the_card_names_no_page_address

#### Scenario: two builders, one address
- **WHEN** a name or an id has a space, a slash, a dot-dot or a non-ASCII letter, or the base has a trailing slash or a path
- **THEN** both builders give the same link, escaped byte by byte, or none
Test: mattermost-plugin/server/links_test.go TestLinkVectors; tests/test_plan_links.py Builders.test_the_vectors_both_sides_run

#### Scenario: the tool names the page
- **WHEN** the tool tells a person about a shared playbook that has a run, or one that has none, or one that was never shared
- **THEN** the notice, the card, the reminder and the output end with the run's link, the playbook's link, or none
Test: tests/test_plan_links.py Handover.test_the_notice_to_the_next_actor_ends_with_the_link, Handover.test_the_run_is_what_the_notice_links_once_it_has_one, Handover.test_a_playbook_that_was_never_shared_has_no_link_in_its_notices, Person.test_a_reminder_ends_with_the_link, Overdue.test_an_overdue_step_is_told_with_the_link, Curated.test_the_curators_line_of_a_mark_ends_with_the_link, Curated.test_a_take_over_is_told_to_the_curator_with_the_link_last, Person.test_show_has_one_link_line, Start.test_start_prints_the_link_as_its_last_line, Requested.test_the_line_ends_with_the_link_of_the_run, AgreementCard.test_the_card_ends_its_page_with_the_link_and_the_command_block_is_the_same, Standing.test_the_card_links_the_concept_by_the_site_the_plugin_tells

#### Scenario: a pasted link opens the page
- **WHEN** a person pastes a link of either page, on a site with or without a path of its own
- **THEN** the page opens from the address at once, with no navigation inside the app before it
Test: mattermost-plugin/webapp-test/main.test.js "a pasted link opens the page at once"

#### Scenario: a site that would spoil a card
- **WHEN** the site URL has a user name, a `;`, a `|`, a back-tick, a space, or makes a link over 200 characters
- **THEN** there is no link, and no card is refused or fails for it
Test: mattermost-plugin/server/links_test.go TestLinkVectors, TestLinksACardNeverFailsForTheLengthOfTheSite, TestLinksAServerWithAVeryLongSiteStillOrdersEveryCard; tests/test_plan_links.py Builders.test_the_vectors_both_sides_run, Builders.test_a_card_never_fails_for_the_length_of_the_site, AgreementCard.test_a_site_so_long_that_the_link_cannot_fit_gives_a_card_without_the_link, Standing.test_a_site_so_long_that_the_link_cannot_fit_gives_a_card_without_the_link

#### Scenario: a run the plugin does not have
- **WHEN** the plugin was down and has taken no line of the run's journal
- **THEN** the text links the playbook, not the run
Test: tests/test_plan_links.py Bridge.test_a_run_the_plugin_does_not_know_yet_is_not_linked, Bridge.test_known_to_the_plugin_means_adopted_or_a_line_taken

#### Scenario: the notes of a press that was not the right one
- **WHEN** the tool tells a thread that a card was pressed by someone who may not, or that a late report was refused
- **THEN** the note ends with the link
Test: tests/test_plan_links.py AgreementCard.test_a_press_of_someone_who_is_not_an_approver_is_told_to_the_thread_with_the_link, WrongPressTexts.test_the_no_of_someone_who_may_not_agree_is_told_with_the_link, WrongPressTexts.test_the_yes_of_someone_who_may_not_agree_is_told_with_the_link, WrongPressOnAGoCard.test_a_wrong_press_on_a_go_card_is_told_with_the_link, WrongPressOnAStepCard.test_a_wrong_press_on_a_step_card_is_told_with_the_link, LateRefusal.test_the_curator_is_told_of_a_late_refusal_with_the_link

### Requirement: The pages of the plugin have two tabs and every state is in the address
The pages of the plugin SHALL carry the same bar of two tabs on every view: Playbooks (the front page, `/`, with what waits for the viewer at the top and the catalog with its search, category and sort) and Runs (`/runs`, every run with its filters and its sort); a playbook's page lists the runs of that playbook with the same filters.
A tab, a playbook, a run and a step SHALL be real links, so that a middle click opens them in a new tab.
The tab, the filter, the sort, the page, the step in view and the timeline filter SHALL be in the path or the query, so that a link, a reload and Back keep the place; a value the page does not know SHALL read as the default.
No view SHALL have a button that agrees, goes or stops.

#### Scenario: a view is told by its address
- **WHEN** the address is the front, `/runs`, `/run/<id>` or `/<name>`
- **THEN** the page is the Playbooks tab, the Runs tab, that run or that playbook, and the chosen tab is marked by `aria-current`, bold type and a line, not by colour alone
Test: mattermost-plugin/webapp-test/main.test.js the address names its view: the front page, the Runs tab, one run or one playbook; the tab bar is on every page, marks the chosen tab by more than colour, and its tabs are links

#### Scenario: a filter is in the address
- **WHEN** the Runs tab is filtered by state, playbook, who started, who is awaited or a period, and sorted by start, last activity, status, duration or playbook
- **THEN** the query holds each choice, a value the server would refuse reads as no filter, and a change of a filter goes back to the first page
Test: mattermost-plugin/webapp-test/main.test.js an old link with status=waiting still shows what waits for the viewer; a period that ends before it begins is not asked, and the filters stay on screen with the words; a playbook's own page is not filtered by its own name; a date keeps what is typed and is applied when it is a whole real day, one entry the first time and in place after; the runs list filters and sorts through the address and sends only what the server checks; the runs panel offers the filters and the sort, commits a typed one on leave or Enter, and shows a chosen order flat

### Requirement: The page of a run is a place to read a run from
The page of one run SHALL show a breadcrumb of links (Playbooks, Runs, the playbook), links to the run's thread and to its go card or stand card in the chat (a card is a chat post), the values the run was asked with as a table (the value of a secret is never shown), who asked, how and who pressed the go and when, the version and a shortened digest with a copy button, the step list with a mark in a glyph and a word, who, when and each step's proof or reason, the last deciding line of the timeline when the run has ended, lapsed or stands, what is asked of the viewer when the viewer's waits name this run, and the links to the run before and after it in its playbook.
It SHALL refresh on a button and by itself every 20 seconds only while the run is not finished and the tab is shown, keeping the place on the page, and say when it last did.
The step in view and the timeline filter SHALL be in the query and the step SHALL be one of the run's own.
A run with a stopped step SHALL be read as `stopped` (state and status), not `changed` or `running`, even when its playbook has changed since its agreement or its standing agreement was withdrawn: a stop outranks the change.

#### Scenario: a stopped run whose playbook changed
- **WHEN** a step of a run is stopped and then its playbook changes after the agreement, or its standing agreement is withdrawn
- **THEN** the page and the API read the run as `stopped` (state and status), not `changed` or `running`, and the list with `status=finished` includes it while `status=active` does not
Test: mattermost-plugin/server/runs_test.go TestFoldRunStoppedBeforeChanged, TestRunFoldVectors; mattermost-plugin/server/trigger_test.go TestStandingARunStoppedBeforeItsAgreementIsWithdrawnStaysStopped; tests/test_vectors.py RunFold; tests/test_plan.py Store.test_stopped_before_changed, Cli.test_stop_before_edit_stays_stopped

#### Scenario: the run's own cards
- **WHEN** a run waits for its go, stands, or has a thread
- **THEN** the page links the go card, the stand card and the thread by their post ids, and a value that is not a post id gives no link
Test: mattermost-plugin/webapp-test/main.test.js permalink names a post of the chat by its id only, under the site's own prefix; cardLink goes to the card that waits for a person, else to the thread, and only by a post id; a run's page has a way around made of links, the links of its chat cards, its values, digest and neighbours, and no deciding button

#### Scenario: why a run ended and what is asked of the viewer
- **WHEN** a run has failed, been stopped, lapsed, been declined or stands
- **THEN** the page says why from the last deciding line of the timeline, and a viewer who is asked sees what and the way to the card, with the words that the press is on the card
Test: mattermost-plugin/webapp-test/main.test.js endingOf reads the last deciding line of a run that ended, and nothing for a run that goes on; askedOf finds the viewer's row of this run and the box says what is asked and that the press is on the card

#### Scenario: the refresh keeps the place and stops when it should
- **WHEN** the page refreshes, the run is finished, or the tab is hidden
- **THEN** the page keeps the last answer until the new one comes, and the page asks again only for a run that goes on in a tab that is shown
Test: mattermost-plugin/webapp-test/main.test.js a failed refresh is told next to the time of the last one; keepData holds the last answer while the page reloads and when a reload fails, and nothing before the first answer; the page refreshes by itself only while the run goes on and the tab is shown

#### Scenario: the neighbours of a run
- **WHEN** a run is read
- **THEN** the answer names the runs of its playbook that began just before and just after it
Test: mattermost-plugin/server/runs_test.go TestARunNamesTheOlderAndTheNewerRunOfItsPlaybook, TestARunNamesItsNeighboursWithoutReadingTheOthers

#### Scenario: the step and the timeline in the address
- **WHEN** the address names a step or a timeline filter
- **THEN** only a step of the run and a known filter count, the step is drawn on, and each step is a link that keeps the other keys
Test: mattermost-plugin/webapp-test/main.test.js the page keeps the step and the timeline filter in the address, and only a step of the run counts

### Requirement: The list of runs is filtered and sorted on the server
`GET /api/v1/runs` and a playbook's runs SHALL take `status` (`all`, `active`, `waiting`, `finished`), `started_by` (a login or an account id), `awaited` (any one of the performers a waiting run's step names, or `approver`), `since` and `until` (the time a run began, in seconds), `sort` (`start`, `activity`, `status`, `duration`, `playbook`) and `order` (`asc`, `desc`), with the paging it has.
A value that is not one of the allowed, a time that is not a number of seconds or an `until` before the `since` SHALL be answered with 400, and no value SHALL be put into a query as text.
The fold of each run SHALL be kept beside its row and be used while the run's line count, phase, last line and the agreement it is read against are as they were, and none SHALL be kept from a read that failed, so that a filter or a sort by state reads the events only of runs that changed since the list last looked.

#### Scenario: filters and sorts
- **WHEN** the list is asked for each filter and each sort
- **THEN** it answers the runs that pass, in the order asked, with the count in `X-Total-Count`, and a run that stands comes first only when no sort is asked
Test: mattermost-plugin/server/runs_test.go TestRunListFiltersAndSorts

#### Scenario: a value the server refuses
- **WHEN** a sort, an order, a status, a period or a person is not one of the allowed
- **THEN** the answer is 400
Test: mattermost-plugin/server/runs_test.go TestRunListFiltersAndSorts

#### Scenario: the kept fold
- **WHEN** a list by state is asked twice and no run changed
- **THEN** the second reads the events only of the runs it shows, and a run that got a line is folded again
Test: mattermost-plugin/server/runs_test.go TestRunListAwaitedAndTheKeptFold, TestMemoryStoreRuns, TestTheKeptFoldNeverKeepsAWrongState, TestAwaitedMatchesOneOfSeveralPerformersOnlyWhileTheRunWaits, TestStartedByIsAskedByLoginAndAnApiErrorIsNotAnEmptyList, TestTheDefaultOrderFloatsARunByItsFoldedStateNotItsPhase


### Requirement: A run under way is re-agreed to a newer version when its steps stay
A `plugin` run in the phase `running` or `stood` whose agreement no longer stands (the agreement of its version ended or the standing agreement of its concept was withdrawn) SHALL be offered a re-agreement card in its thread by the plugin's own bot when every step touched by the run — each step with a mark line in its journal and the step in hand of its version's plan — has a step with the same id in the plan the latest version makes with the run's trigger and values; a touched step with the same fingerprint keeps its mark, while a touched step whose fingerprint changed (the same id with another fingerprint) SHALL return to wait and be done again under the newer version.
Before the card is ordered, the plugin's bot SHALL post into the run's thread what changed in the touched steps: the step's id and its say (the newer plan's, else the older's) and, for each changed field, the old and new lines (a line difference for multi-line text, the whole value for a single-line field), naming a change of the step's kind on a line of its own; the post SHALL be bounded (about 6000 characters), and when cut its tail SHALL point to the page of the version.
Untouched steps (pending steps, including those after the step in hand) SHALL be free to change, come or go; a touched step whose id is gone from the newer version, an unreadable plan and a plan with problems SHALL refuse the card; a run that finished, stopped, lapsed, declined or was cancelled, a mirror run, a run whose agreement still stands and a run already re-agreed to its version's digest SHALL get no card.
The card SHALL be an edge confirmation ordered in the run's thread to the approvers of the latest version narrowed by `Confirmers` (none for a git playbook while `Confirmers` is empty), with the life of `Agree within:` else `CardTTLHours`, the title `Confirm: agree to run <id> of <name>, version <n>` and the one command `reagree run <id> of <name> version <n> digest <digest>`; its text SHALL name the steps that are the same and keep their marks and the changed steps that are done again; one card SHALL be open per run, a card of an older version SHALL be closed and finished when a newer version arrives, and a lapsed card SHALL be ordered again on a later attempt.
A valid ✅ press of an account on the approvers of the new version and allowed by `Confirmers` SHALL move the run to the new version in one step under its lock: the run's version, digest and `reagreed` become those of the new version, the journal gets a `reagreed` line naming the kept and the changed steps, the clocks are reconciled for the new version, the marks of the steps with the same fingerprint stay, a changed step returns to wait and is done again (its mark is dropped), and a go of a Confirm step is asked again at its start; the post after the move SHALL say that the changed steps are done again.
A press of anyone else SHALL be answered on the card and leave it open; a ❌ SHALL finish the card and leave the run on its version; a new press on a finished card, a card whose version is no longer the latest or a run already moved SHALL change nothing.
A re-agreed run SHALL be read against the digest of its version while `reagreed` equals it, so a later version does not make it read as changed; the run detail SHALL show the open card as `reagree_card`, and a mark refused because the agreement ended or the standing agreement was withdrawn SHALL name the open card and the version to agree.

#### Scenario: the done and in-hand steps stay and a pending step changes
- **WHEN** a running run's version is followed by a version whose plan has the same done step and step in hand with the same fingerprints, and other pending steps
- **THEN** the plugin's bot orders a re-agreement card in the run's thread to the approvers of the new version, a mark before the press is refused with `agreement-ended` and names the card, a ✅ moves the run to the new version with the done mark kept, and the timeline reads `run re-agreed to version <n>`
Test: mattermost-plugin/server/reagree_test.go TestReagreeAVersionChangeAfterDoneStepsOrdersTheCardInTheRunThread, TestReagreeAllowsChangedPendingSteps

#### Scenario: a done step changed — the card is offered and the step is done again
- **WHEN** a newer version changes the `do` of a done step, and may change the step in hand too
- **THEN** the plugin's bot posts the changed step into the run's thread with its old and new lines, orders a re-agreement card naming the changed step, and a ✅ moves the run to the new version with the changed step back in `wait` and done again, while the marks of unchanged steps stay
Test: mattermost-plugin/server/reagree_test.go TestReagreeADoneStepChangedOffersTheCardAndTheStepIsDoneAgain, TestReagreeKeepsAnUnchangedDoneStepWhenAnotherDoneStepChanged, TestReagreeTheStepInHandChangedOffersTheCard, TestReagreeThreadPostShowsWhatChanged, TestReagreeAStepThatChangedKindIsChanged, TestReagreeThreadDiffPostIsBounded

#### Scenario: a touched step is gone
- **WHEN** the newer version has no step with the id of a step done or in hand
- **THEN** no re-agreement card is ordered and a mark is refused as before, without the card hint
Test: mattermost-plugin/server/reagree_test.go TestReagreeRefusesWhenATouchedStepIsGone

#### Scenario: a press of someone who may not give it
- **WHEN** someone who is not an approver of the new version presses ✅
- **THEN** the card answers "That press was not taken", stays open and the run stays on its version; an approver's ✅ moves it
Test: mattermost-plugin/server/reagree_test.go TestReagreeAPressOfSomeoneWhoMayNotIsNotTaken

#### Scenario: a decline
- **WHEN** an approver presses ❌
- **THEN** the card is finished, the run stays on its version and a new run is needed for the new version
Test: mattermost-plugin/server/reagree_test.go TestReagreeDeclineLeavesTheRunOnItsVersion

#### Scenario: a lapsed card and a newer version
- **WHEN** the open card lapsed and a mark is attempted, or a newer version arrives before the press
- **THEN** the old card is finished (and closed when a newer version arrives), a fresh card is ordered for the latest version, and a press on the finished card changes nothing
Test: mattermost-plugin/server/reagree_test.go TestReagreeCardIsOrderedAgainWhenTheLastOneLapsed, TestReagreeStaleCardIsClosedWhenANewerVersionArrives

#### Scenario: a re-agreed run and a later version
- **WHEN** a later version arrives after a run was re-agreed to its version
- **THEN** the run stays on its agreed version, reads as running, its marks pass and no new card is ordered
Test: mattermost-plugin/server/reagree_test.go TestReagreeRunStaysOnItsAgreedVersionAfterALaterVersion

#### Scenario: the standing agreement of a concept is withdrawn
- **WHEN** a concept run's standing agreement is withdrawn by a new version whose done and in-hand steps stay
- **THEN** a card is ordered, a mark before the press names the withdrawn standing agreement and the card, and after ✅ the run moves, its marks stay and later marks pass
Test: mattermost-plugin/server/reagree_test.go TestReagreeOfAConceptRunWhoseStandingAgreementWasWithdrawn

#### Scenario: a Confirm step after the move
- **WHEN** a re-agreed run starts a Confirm step whose go was given under the old version
- **THEN** the start is refused with reason `go`: the step asks its go again
Test: mattermost-plugin/server/reagree_test.go TestReagreeAConfirmStepAsksItsGoAgainAfterTheMove

#### Scenario: a run that is over and a git playbook without confirmers
- **WHEN** a finished or stopped run meets a newer version, or a playbook from git has no `Confirmers`
- **THEN** no re-agreement card is ordered; with `Confirmers` set a pending change orders one
Test: mattermost-plugin/server/reagree_test.go TestReagreeNotOfferedForAFinishedOrStoppedRun, TestReagreeNeedsConfirmersForAGitPlaybook

#### Scenario: the store of the re-agreement cards
- **WHEN** a card is added, read, lapsed or finished in the memory or the SQL store
- **THEN** one run has one open card, an expired or finished card is not open, and the run keeps the digest it was re-agreed to
Test: mattermost-plugin/server/reagree_test.go TestReagreeStoreContract, TestSQLStoreReagree

### Requirement: A step its actor does not need is skipped and a short step needs no start
The marks route SHALL accept `skip` with a reason from the actor of an ordinary step that is waiting, running or rolling back, not from a person's step (`403`, `not-actor`), not for a condition, a recovery or a step that is done, stopped or skipped (`409`, `state`), only after the steps it waits for are done or skipped (`409`, `waits`), and for a step with several performers only by its holder (`409`, `taken`); a skip with no `why` SHALL be refused `400` with `missing`, and a skip with `late` `400` as only a report may be late.
The window of the step and the go of a Confirm step SHALL NOT apply to a skip: a Confirm step is skipped without a go.
The skip line SHALL carry `why`, `by` and `at`; the fold SHALL set the skip mark and its reason with `Marked` and clear the holder (`FoldRun`), the step SHALL show them, the strip SHALL say `skipped`, and the timeline SHALL read `step <n> skipped by <login>` with the reason as its text; the skipped step counts as done for `after` and the end of the run, its `else` and its recovery stay untouched, its clocks are dropped, and the next ready step becomes the step in hand.
`done` and `fail` SHALL be accepted as the first mark of an ordinary step from `wait` (not a condition, not a Confirm step) with the checks of a start — the actor, `waits` and the window (`window` when the first mark is outside `not-before`/`not-after`, with the text naming the window) — and no go; a Confirm step SHALL refuse it (`409`, `state`, naming the Confirm step and its go at its start) and a condition SHALL refuse it (`409`, `state`, naming the condition); a step that already runs SHALL be done or failed with no window check.
The refusal words SHALL stay `state`, `waits`, `taken`, `go`, `missing`; the local tool's table and the plugin's SHALL give the same word for `tests/vectors/mark-guard.json`.

#### Scenario: a step its actor does not need
- **WHEN** the actor of a waiting, running or rolling-back step of a plugin run sends `skip` with a reason
- **THEN** the step is skipped with its reason, `by` and `at`, the strip says `skipped`, the timeline reads `step <n> skipped by <login>` with the reason, the next ready step is current and the run is done when every step is done, skipped or off
Test: mattermost-plugin/server/skip_test.go TestSkipAMarkSkipsTheStepAndTheNextGoesOn, TestSkipDoesNotTriggerTheElseRecovery, TestSkipFoldSetsTheMarkAndItsReason; tests/test_plan_run_marks.py Skip.test_skip_sends_the_mark_and_prints_the_next_step

#### Scenario: what skip refuses
- **WHEN** a skip has no reason, names a condition, a recovery, a done step or a person's step, or another performer of a listed step sends it
- **THEN** it is refused with `400`/`409` and the reason words `missing`, `state`, `waits`, `taken`, or `403` `not-actor` for a person's step, and nothing is marked
Test: mattermost-plugin/server/skip_test.go TestSkipRefusals; tests/test_vectors.py MarkGuard; tests/test_plan_guard_cli.py; tests/test_plan_skip.py Skip.test_skip_refusals

#### Scenario: a Confirm step is skipped without a go
- **WHEN** a Confirm step of a plugin run is skipped from wait, or done or failed as its first mark
- **THEN** the skip is taken with no go, and the first-mark done or fail is refused `409` `state` naming the Confirm step
Test: mattermost-plugin/server/skip_test.go TestSkipAConfirmStepNeedsNoGo; tests/test_plan_skip.py Skip.test_first_mark_of_a_confirm_step_is_refused_and_skip_needs_no_go

#### Scenario: a short step is done or failed without a start
- **WHEN** an ordinary step of a plugin run is done with a proof or failed with a reason as its first mark from wait
- **THEN** the mark is written with no start line, the next step is ready (a fix round goes back to wait and an `else` path is followed), before its predecessors it is refused `waits`, and outside its window `window`
Test: mattermost-plugin/server/firstmark_test.go TestDoneAsTheFirstMarkOfAShortStep, TestFailAsTheFirstMarkOfAShortStep, TestFirstMarkRespectsWaitsAndWindow, TestFirstMarkOfAConfirmStepIsRefused, TestFirstMarkOfAConditionIsRefused; tests/test_plan_skip.py Skip.test_done_and_fail_as_the_first_mark_of_a_short_step, Skip.test_fail_as_the_first_mark_follows_the_else_run, Skip.test_first_mark_respects_waits_and_window, Skip.test_first_mark_of_a_condition_is_refused; tests/test_plan_run_marks.py Skip.test_done_as_the_first_mark_of_a_short_step_is_sent, Skip.test_fail_as_the_first_mark_is_sent, Skip.test_first_mark_of_a_confirm_step_is_refused_locally


### Requirement: A loop of a plan folds passes and stands at its max
The plugin's fold (`FoldRun`) SHALL hold the loop state (`loops`: condition -> `iter`, `phase` in `check` | `body` | `ended` | `fused`) for plans with loops only, exactly as the tool's `plan_store.fold`: `while` starts at `iter=0, phase=check`; `do` at `iter=1, phase=body`; `decide yes` moves to `phase=body` with `iter+1`, `decide no` ends the loop (`phase=ended`, the body's waiting steps skipped with "the loop ended"); after the last step of the body is done or skipped the fold resets the body's marks, rounds, holders and decisions and returns to `check` while `iter < max`, or fuses at the max.
The fuse without `else` marks the condition `stop` with "max N passes reached: a person decides" and keeps the phase `fused`; with `else rollback`, `else stop` or `else run <recovery>` it fires as the tool's fold does.
Readiness (`stepReady`, `loopWaitText`, `derive`, the clocks, the notices) SHALL follow the phase: the condition is ready only at `check` with its `after` done, a body step only in `body` (for `do` also after the condition's `after`), a step after the loop only when the condition is done (the loop ended) or skipped; a body or condition mark outside its phase is refused like the tool's guard (`waits` / `state`), and the fold and guard stay equal by `tests/vectors/run-fold.json` and `tests/vectors/mark-guard.json`.
A fused loop without `else` in a running `plugin` run SHALL put the run to stand (`PhaseStood`) with `CauseLoop`: the stand line and card name the loop's step by its code and say line ("the loop of step <c> reached max: N passes and waits for a person"), the card's title is `give loop <c> of run <run> more passes`, its text offers ✅ to give it more passes and ❌ to stop the run, and its life is the step's `within`, else `GoWithin`.
✅ writes `stand-wait` on the condition (with the digest and fingerprint of its step), resets the loop to `iter=0, phase=check`, returns the run to `PhaseRunning` and cancels the fired ready/holder rows so the condition's actor is called afresh; ❌ writes `stop` on the condition and stops the run.
A run that stands keeps its lock as for any stand.
Each pass SHALL start the clocks and notices of its steps afresh: a ready step of a loop body and the condition at its check are called again, `within` and the waiting chain begin anew, and the ready-now, nudge, overdue, stand and timeline messages name the pass of a body step ("(iteration N)") when it is above the first; the run detail (`StepState.iter`) and the timeline (`TimelineEntry.iter`, computed from the plan and the journal, never stored in a new column) carry the pass, and the run page shows it on the step box, in its log and on its timeline lines.
A mark of a loop step carries the pass its iteration says.

Test: `tests/vectors/run-fold.json`, `tests/vectors/mark-guard.json`, `tests/test_vectors.py` (RunFold, MarkGuard); `tests/test_plan_blocks_run.py` LoopRun; `tests/test_plan_handover.py` LoopHandover; `mattermost-plugin/server/loop_test.go` TestLoopPassesRestartTheActorNoticesAndMaxStandsForAPerson, TestLoopTimelineMarksThePass; `mattermost-plugin/webapp-test/main.test.js`

### Requirement: The phrases the plugin puts into chat follow the Lang setting
The plugin SHALL have a setting `Lang` (`ru` by default, `en`; an unknown value gives `ru`): the phrases its own bot puts into chat for people — the human fields of the cards it orders (a confirmation card's `do`, `why`, `steps`, `keeps`, `rollback`; an ask card's `title`, `text`, `options`, `explain` and the human line of `context`), the notes it posts in the thread, and the reminders, nudges, stand and lapse notices of its clocks — SHALL be in that language from one table of phrases (`mattermost-plugin/server/lang.go`: id -> `en` / `ru`, as `src/aipb/lang.py` after D27).
An unknown language SHALL give `ru`; a missing Russian translation SHALL give English, never an error; `Lang` SHALL be trimmed and compared without case.
What SHALL stay as it is in every language: the command lines of cards (`commands`, which the press is checked against), identifiers (run ids, playbook names, digests, logins, paths, links), the words a playbook's author wrote, log lines, API errors and refusals, web pages, the settings schema and what ai-most itself draws.
Russian card fields SHALL follow the same ai-most limits as English ones: a confirmation card `do` at most 160 characters and `why`, `keeps`, `rollback` at most 300; an ask card title at most 300 characters in one line, at least two options of at most 40 characters, one explanation line per option and `rec` in range; a card that does not fit is refused as before.
A press SHALL be accepted on a card drawn in either language, whatever `Lang` says when it is pressed: the recomputed confirmation titles and the recomputed ask-card options, explanations and recommendation match the English or the Russian form, while the command lines stay English.
A thread note or a reminder SHALL be in the language `Lang` has when it is posted; the journal's reasons stay English.

#### Scenario: Russian cards, notes and reminders
- **WHEN** `Lang` is `ru` and the plugin orders a go, agreement, re-agreement, stand, cancel, archive, standing agreement or grant card, or posts a thread note, a ready notice, a reminder or a nudge
- **THEN** the card's human fields, the thread note and the notice are Russian, while the card's command line, ids, logins and links stay as written

#### Scenario: Russian by default and for an unknown language
- **WHEN** `Lang` is empty, `ru` or any other value than `en`
- **THEN** every phrase is the Russian one, while a missing Russian translation or an unknown phrase gives English or the id itself, never an error

#### Scenario: English when Lang is en
- **WHEN** `Lang` is `en` (any case, spaces around)
- **THEN** every phrase is the English one

#### Scenario: a press is taken in either language
- **WHEN** a card was ordered while `Lang` was `ru` and is pressed after `Lang` became `en`, or the reverse, for a confirmation card, a standing or grant term ladder card, or a withdraw ask card
- **THEN** the press is accepted and the act is carried out, and command lines remain English in both languages

#### Scenario: Russian card limits
- **WHEN** a Russian card is built, including with a long playbook name or a long goal
- **THEN** its fields obey ai-most's limits as the English card does, and a card whose Russian `do` does not fit is refused
Test: `mattermost-plugin/server/lang_test.go` (TestChatTextTableHasBothLanguagesWithTheSamePlaceholders, TestTrInFallsBackToEnglishAndNeverFails, TestSettingsNormalizeLang, TestRussianCardsPassAiMostLimits, TestStandingAndGrantAskCardsMatchBothLanguages, TestCardTitlesAreAcceptedInBothLanguages, TestRussianStandingCardsThreadNotesAndPressAcrossLanguages, TestRussianTermAskCardIsAcceptedAfterTheLanguageChanges, TestRussianGrantCardsThreadNotesAndPressAcrossLanguages, TestRussianGoCardReminderAndAnnounce, TestRussianAnnounceAndReadyNotice, TestUnknownLangIsRussianCard, TestEnglishLangSettingGivesEnglishCard, TestPluginWithoutLangSettingSpeaksRussian, TestRussianCommandStringsStayEnglish); `tools/go-mutations-plugin.json`

### Requirement: The mandate covers only the step's own command
A command that holds `ansible-playbook` SHALL be covered by the mandate of a run only when the whole line is the step's own command: an optional `ssh <host> '<inner>'` wrapper, segments split on `&&` and `;`, exactly one ansible segment whose program is the bare word or a path of `do`, whose file words and binding flags (`-i`, `-l`/`--limit`, `-e`/`--extra-vars`, with their values) stand in the step's `do` and whose other flags are only `-t/--tags`, `--skip-tags` (plain tags, never `never`), `--check`, `-C`, `-v`, `-vv` and the read-only list and syntax-check flags (`--diff`, `-D`, `-vvv` only when `do` holds them), and besides it only a leading `cd <path>` of `do` and an ssh host of `do`, `echo rc=$?`, `grep` with context options and a pattern (one plain word or a single-quoted plain pattern, Decision 73) and optionally the playbook's own log as its file, or `tail` of the playbook's own log; the segment may end with `> <path>.log 2>&1` in `/tmp` or a directory of `do`; an unquoted `{ } * ?
[ ] ~`, a `$`, a control or a non-ASCII space, a pipe, a lone `&`, `<`, a backtick, `$(`, a backslash, a newline or any other flag, word or segment refuses it.
Any other command SHALL be a whole-token span of the step's `do`.

#### Scenario: nothing rides along the step's command
- **WHEN** the command is the step's ansible command with `echo hi;` or `rm -rf / &&` before it, `-l all`, `--limit=all`, another `-i` or `-e`, `-u root`, a `| sh` segment or a redirect to a file that is no `.log`
- **THEN** the mandate answers `ok: false` with "the command is not of step <id> of run <run-id>", and the ssh-wrapped command with a `.log` redirect, `echo rc=$?`
  and a `grep` is covered
Test: mattermost-plugin/server/mandate_test.go TestMandateRefusesWhatRidesAlongTheStepsCommand, TestMandateCoversTheStepsCommandAndMark

### Requirement: A press by someone who may not give a standing or a grant card is answered
When a person who may not give a standing agreement or a grant presses its card, the plugin SHALL post one short reply in the card's thread, "<login> may not confirm this card: <why>" in the language of the setting, once for each press record, and SHALL leave the card open.
A press by a bot SHALL NOT be answered, and neither SHALL a press refused for a configuration or a transient error; the reply SHALL NOT quote a plugin setting.
The plugin SHALL mark a press as handled only after its action was done; a press whose store write failed SHALL be read again with the next press event.
The record of handled presses SHALL be bounded: records older than a card lives go first, then the oldest, at 4096. Every time the plugin writes (a standing agreement, an agreement, a withdrawal, a run event) SHALL be read from the plugin's clock, `p.now()`.

#### Scenario: a stranger presses a card
- **WHEN** a person who is not an approver presses a standing or grant card, and presses it again
- **THEN** the thread has one reply naming her and the reason, the card is still open, and an approver's press on it gives the agreement

#### Scenario: the store was down at the press
- **WHEN** the store fails the write of a press that was valid and later works, and the same press is read again
- **THEN** the agreement or grant is given by that press
Test: mattermost-plugin/server/press_said_test.go (TestStrangerPressOnAStandingCardIsAnsweredOnceAndTheCardStaysOpen, TestStrangerPressOnAGrantCardIsAnsweredOnceAndTheCardStaysOpen, TestAFailedWriteLeavesTheStandingPressReadableAgain, TestAFailedWriteLeavesTheGrantPressReadableAgain, TestAFailedFinishOfAnOrderLeavesItsPressReadableAgain, TestPressLogIsBounded, TestPressLogDropsWhatIsOlderThanACardLives); mattermost-plugin/server/one_clock_test.go
