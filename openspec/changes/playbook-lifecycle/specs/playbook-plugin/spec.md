# Playbook plugin — delta for `playbook-lifecycle`

## ADDED Requirements

### Requirement: A playbook is archived on a person's card
The plugin SHALL archive a playbook, or bring it back, only on the proof of a press record of ai-most's edge: a bot of the name's owner sends the record, and the plugin checks on the server that the record is a ✅ on an unedited card of the edge whose title is `archive playbook <name>` (`bring playbook <name> back from the archive`) and whose one command line names the playbook, the state and the digest of its latest version, asked for by a bot that may publish the name, pressed by a person on the playbook's `Approvers:` line or the person the name belongs to, and on the server's `Confirmers` when they are set.
A press SHALL be valid only for the state of the playbook it was made in: a press record gives one act, so does its card (another press of the same card is refused), and a press made before the last change of the archive state, either way, is refused; the time of every change, a return too, is kept, and the change is one atomic step, so two presses at once give one change and the other is told the state is as it asks already.
A playbook read from git has the plugin's own bot as its owner and no person: for it any bot may send the record, the check of the owner's bot refuses nothing, and the press of a person on its `Approvers:` line is the proof.
Archiving SHALL change nothing but the flag: the versions, the runs and their pages stay, and an import from git never rewrites it; bringing the playbook back clears who archived it.

#### Scenario: an approver's press archives the playbook
- **WHEN** an approver presses the card that names the digest of the latest version and a bot of the owner sends the record
- **THEN** the playbook is archived, and the list answers without it unless `?archived=1` or `?archived=all` is asked

#### Scenario: a press that does not count
- **WHEN** the presser is outside the approvers or the confirmers, the card names an older digest, says `off` for `on`, is titled for another playbook, or the record is carried by a person or by a bot of another person
- **THEN** nothing is archived and the refusal says why

#### Scenario: an old press is no second act
- **WHEN** a playbook was archived on a card that two approvers pressed, brought back by a third press, and the other approver's record of the first card (or of an older card) is sent
- **THEN** it is refused, and the playbook stays in the list

#### Scenario: a playbook from git
- **WHEN** an approver presses the archive card of a playbook that git made, and any bot sends the record
- **THEN** the playbook is archived; a person outside the `Approvers:` line, or a person carrying the record, is refused
Test: `mattermost-plugin/server/lifecycle_test.go` (TestArchive*, TestMemoryStoreArchive), `mattermost-plugin/server/pg_test.go` (TestSQLStoreArchive)

### Requirement: An archived playbook takes no new run
The plugin SHALL refuse a request for a run of an archived playbook, from a person's Start and from a role's autorun alike, with a message that names the command that brings it back; its standing agreement SHALL be paused (not withdrawn) while it is archived; a run under way SHALL go on.
A run asked for before the archive that has not begun (it waits for its go or for its lock) SHALL not begin while the playbook is archived: a go press is refused with the reason and its card is closed, a run that waits for a lock goes back to waiting, and bringing the playbook back asks for the go again.
A run of a mirror (kept by the tool on a machine) is not blocked: the plugin only mirrors it.

#### Scenario: a request after the archive
- **WHEN** a playbook is archived and an approver or a listed role asks for a run
- **THEN** the answer is 409 naming `aipb playbook archive <name> off`, and no run is made; after it is brought back the role's request is taken again under the same standing agreement

#### Scenario: a run asked for before the archive
- **WHEN** a run waits for its go (or is queued for a lock) and the playbook is archived, and then the go is pressed (or the lock is freed)
- **THEN** the run does not begin, the card is closed, and the thread says why
Test: `mattermost-plugin/server/lifecycle_test.go` (TestArchiveAnArchivedPlaybookTakesNoNewRun…)

### Requirement: A run is cancelled on a person's card
The plugin SHALL put a run of the plugin that has not ended in the final state `cancelled` only on the proof of a press record of the edge, sent by a bot of the playbook's owner or of the role that asked for the run (for a playbook from git any bot), on an unedited card titled `cancel run <id>` whose one command line names the run and the reason (as 16 hex digits of its hash), pressed by a person on the playbook's `Approvers:` line, the person the name belongs to, or the person who asked for the run (a person's Start), and on the server's `Confirmers` when they are set.
A run that is over, a run the tool keeps on a machine, a reason that is not one line of 1 to 200 characters, and a record that was used are refused.

Second path (Decision 52): a run of the plugin that waits for its go (`requested`) SHALL be withdrawn by the bot that asked for it, with no card of a person, through `POST /api/v1/runs/{run}/withdraw` with the body `{"why": "…"}` (that field only, nothing after the object; one line of 1 to 200 characters, as for a cancel).
The account SHALL be a bot and its login SHALL equal `requested_by` of the run, case ignored; another bot (of the same owner too) and a person are refused with 403, and a run a person started with Start (its `requested_by` is the person's login) goes only on the person's card.
The withdraw SHALL refuse a mirror run, a run that is over, a run whose phase is not `requested` (queued, running, stood) with 409, and a bad reason or body with 400. On the withdraw the run SHALL be in the final state `cancelled`, its journal SHALL have a `cancelled` line carrying the bot's login as `by` and the reason as `why` and no press record (an empty `record`, `via` "plugin"), its go card (and stand card, if any) SHALL be closed, all its clocks SHALL be removed (a go card held for the quiet hours is never ordered later and no reminder follows), the thread SHALL say "Run <id> was cancelled by @<bot> before its go: <why>", and its lock SHALL not be touched.

#### Scenario: an approver cancels a run that waits for its go
- **WHEN** an approver's press names the run and the reason sent with it
- **THEN** the run is `cancelled`, its journal says who and why, its go card is closed, its clocks are gone, and the thread says so

#### Scenario: a press that does not count
- **WHEN** the presser is outside the approvers and is not the one who asked, the card names another reason or another run, the card is titled for another run, or the run is over
- **THEN** the run is unchanged and the refusal says why

#### Scenario: the bot that asked withdraws a requested run
- **WHEN** the bot whose login is `requested_by` of a run in `requested` posts its reason to `POST /api/v1/runs/{run}/withdraw`
- **THEN** the run is `cancelled`, the `cancelled` line names the bot and the reason with no press record, its go card is closed, its clocks are gone, the thread says so, and a late press of the old go card starts nothing and a mark is refused

#### Scenario: who may withdraw
- **WHEN** another bot (of the same owner too), a person, or the owner's bot on a run a person started with Start tries to withdraw a run that waits for its go
- **THEN** the answer is 403 and the run stays `requested`

#### Scenario: a run that has begun
- **WHEN** the withdraw names a queued, running or stood run, a run that is over, or a mirror run, or the reason or body is bad
- **THEN** the answer is 409 (or 400 for the reason or body) and the run is unchanged
Test: `mattermost-plugin/server/lifecycle_test.go` (TestCancel*, TestWithdraw*)

### Requirement: A cancelled run is final
A cancelled run SHALL take no mark and no go, SHALL count as finished in the list and the filters, SHALL free the lock it held or waited for so that the run behind it starts (a handover that fails is logged and tried again on the next tick), and SHALL cause no reminder after the press; its page SHALL say who cancelled it and why, and the post in its thread SHALL mention the actor of the step in hand by the login of the actor's bot.

#### Scenario: the lock goes on
- **WHEN** a run that holds a lock is cancelled while another waits for it
- **THEN** the other starts

#### Scenario: the actor learns at once
- **WHEN** a run with a step in hand is cancelled
- **THEN** the thread's post says who cancelled it and why and mentions the bot of that step's actor

#### Scenario: nothing follows a cancel
- **WHEN** a reminder fired before the cancel and was not yet said
- **THEN** it is not said, and a later tick posts nothing for the run
Test: `mattermost-plugin/server/lifecycle_test.go` (TestCancelARunThatHoldsALock…, TestCancelNoReminderFollowsACancelledRun, TestCancelAFailedHandoverOfTheLock…, TestCancelTheThreadMentionsTheActor…), `mattermost-plugin/webapp-test/main.test.js` (a cancelled run)

### Requirement: The pages show the end and the command, and decide nothing
The page of a playbook SHALL say whether it is archived and the exact command that orders the card that changes it (the archive state route carries no list of approvers); the Playbooks tab SHALL hide the archived playbooks and show them under the filter `?archived=1` (`?archived=0` is the default, `all` both); the page of a run that has not ended SHALL show the command that cancels it.
No page SHALL have a control that archives or cancels.

#### Scenario: the address is the state
- **WHEN** the person opens `/aipb?archived=1`
- **THEN** the archived playbooks are listed, the chip is marked, and the same address reopens the same list
Test: `mattermost-plugin/webapp-test/main.test.js` (the archived filter, the archive note, the cancel command)

### Requirement: The tool orders the cards and never decides
`aipb playbook archive <name> [off]` and `aipb playbook cancel <run-id> --why "<…>"` SHALL order the card in the playbook's thread (the run's thread for a cancel), addressed to the approvers (and the owner, or the person who asked), and hand the pressed record to the plugin; they SHALL write nothing locally, ask no card when the state is the one asked for or the run is over, and print the plugin's refusal as it said it.
`aipb playbook cancel <run-id> --why "<…>"` on a run that waits for its go SHALL first ask `POST /api/v1/runs/{run}/withdraw` with the reason; on 200 it SHALL print that the run is cancelled on the server and order no card, and on a refusal it SHALL order the person's card as before.
`aipb playbook ls` SHALL leave out an archived shared playbook unless `--all` and say how many it left out; `aipb playbook concepts` SHALL mark an archived concept.

#### Scenario: the card names the act
- **WHEN** a session archives a shared playbook
- **THEN** the card's command is `archive playbook <name> on digest <digest>` and the record goes to the plugin
Test: `tests/test_plan_lifecycle.py`, `tests/test_plan_request.py` (concepts)
