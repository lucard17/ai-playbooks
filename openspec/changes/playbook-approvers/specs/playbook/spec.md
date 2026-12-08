# Playbook — delta for `playbook-approvers`

## ADDED Requirements

### Requirement: Only a named approver agrees, and any one approver's press does
A playbook MAY name its approvers in a header line `Approvers: <login>, <login>`; the line is part of the text, so it is in the digest.
Without the line the approvers SHALL be the persons of `playbook.people`; with neither, today's behaviour holds.
`aipb playbook ask <name>` and the terminal `/playbook agree <name>` SHALL agree only for an approver (logins compare without case); the terminal's login is `playbook.owner`, else the one person of `playbook.people`, and with an `Approvers:` line and no way to tell it the terminal agreement SHALL be refused.
`ask` SHALL post the card into the plan's chat thread with `--to <all approvers>` and `--json`; the press of any one approver agrees.
A press by anyone else SHALL agree nothing, a note naming both logins SHALL go into the thread, and the ask SHALL fail.
An ai-most that does not say who pressed SHALL be accepted only where the one approver is also the only person of `playbook.people`; with an `Approvers:` line and several candidates the ask SHALL fail with "update ai-most".
`check` SHALL report an approver who is not in `playbook.people`.

#### Scenario: the approver presses
- **WHEN** the plan says `Approvers: alice, bob` and `aimost confirm --json` answers `{"by": "bob"}`
- **THEN** the plan is agreed by `bob` via `chat`
Test: `tests/test_plan_approvers.py` (Approvers)

#### Scenario: someone else presses
- **WHEN** the same card is answered by `carol`
- **THEN** nothing is agreed, the failure names `carol` and the approvers, and a note is posted into the thread
Test: `tests/test_plan_approvers.py` (Approvers)

#### Scenario: no line
- **WHEN** the plan has no `Approvers:` line and `people` is `alice`
- **THEN** `alice` agrees, a press by `carol` does not
Test: `tests/test_plan_approvers.py` (Approvers)

#### Scenario: an approver outside the people
- **WHEN** the line names `dave`, who is not in `playbook.people`
- **THEN** `check` says so and returns 1
Test: `tests/test_plan_approvers.py` (Approvers)

### Requirement: An unanswered card is reminded once an hour
A card of the plan's agreement or of a person's step that is unanswered for `playbook.remind_after` seconds (default 3600) SHALL get a reminder post in the plan's thread by `aipb playbook watch`, and then at most one per interval, until it is pressed, expires, or stops being valid.
The card SHALL be recorded in a state file when posted; the time of a reminder SHALL be recorded only when the post succeeded.
The press window of these cards SHALL be `playbook.card_timeout`, else `playbook.ask_timeout` if set, else one day.

#### Scenario: due, not due, once
- **WHEN** a card was posted 30 minutes ago, 61 minutes ago and has just been reminded
- **THEN** `watch` posts nothing, posts one reminder, and posts nothing again
Test: `tests/test_plan_approvers.py` (Reminders)

#### Scenario: answered or changed
- **WHEN** the plan is agreed, or the step is done, or the digest differs
- **THEN** the card is dropped and no reminder is posted
Test: `tests/test_plan_approvers.py` (Reminders)

### Requirement: A changed plan is asked again with what changed
When the files of a plan differ from the agreed ones, `ask` SHALL post the changed lines into the thread before the card (code block, lines cut to 120 characters, at most 20 lines then the count of the rest, relative names only, the value of a variable whose name holds TOKEN, KEY, SECRET or PASS never shown) and the card SHALL begin with one line "plan changed: N files (names), +A -R" (the counts where the agreed text was kept); every field of any card SHALL be in the form ai-most accepts (one line, within its limits, no flag or command in it); and the next `watch` pass SHALL say the same once per digest into the thread, unless a card of that digest is open.
Steps done and untouched SHALL keep their marks.

#### Scenario: one line edited
- **WHEN** an agreed plan has one line of `plan.md` edited
- **THEN** the thread gets the removed and the added line, the card says "plan changed: 1 file (plan.md), +1 -1", and the earlier done step stays done after the new agreement
Test: `tests/test_plan_approvers.py` (ChangedPlan)

#### Scenario: a card ai-most accepts
- **WHEN** a plan has flags, back-ticks, `&&`, more than seven steps or overlong lines in its text
- **THEN** every card of it is cut and cleared so that ai-most does not refuse it, and its rollback line names `aipb playbook stop <name> <step>` without a flag
Test: `tests/test_plan_cards_contract.py` (Rules)

## MODIFIED Requirements

### Requirement: A person's button is addressed to that person and marked only by their press
`aipb playbook ask <name> <n>` for a step or condition whose `who` is a person SHALL call `aimost confirm` with `--to <who>`, `--thread <the plan's chat thread>` and `--json`, so the person is mentioned in the plan's thread; with no thread to be had the ask SHALL fail as "cannot ask: no chat thread for the playbook" and mark nothing.
A known presser SHALL equal the step's `who` (logins compare without case); otherwise nothing is marked and the failure names both.
The journal event SHALL record `by` as the presser's login and `via: chat`.
Where ai-most does not say who pressed, the press SHALL be accepted only when `who` is the only person in `playbook.people`; with two or more persons the ask SHALL fail with "this ai-most does not say who pressed; update ai-most" and nothing is marked.
The card's yes is "Done" and its no is "Cannot": a yes marks the step done with the presser and the time as the proof; a no of the step's person SHALL mark the step failed (`fail`, `via: chat`) so that its "If not" runs; a no of an unknown presser with several persons, or of a known wrong presser, is not counted and marks nothing.
A refused `--to` (exit 2 with a complaint) SHALL fail as "cannot ask: …" and mark nothing; no answer in time marks nothing.
A person's condition SHALL follow the same rules, its no being the answer `no`.
The go of a Confirm step SHALL stay the machine owner's.

#### Scenario: the person cannot
- **WHEN** step 4 is `alice`'s with `If not` stop and `alice` presses no
- **THEN** the journal has `fail` for step 4 with `by: alice`, `via: chat`, and the plan is stopped
Test: `tests/test_plan_approvers.py` (Cannot)

#### Scenario: another person presses no
- **WHEN** `bob` presses no on `alice`'s step
- **THEN** nothing is marked
Test: `tests/test_plan_approvers.py` (Cannot)
