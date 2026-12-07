# Playbook — delta for `playbook-person-press`

## ADDED Requirements

### Requirement: A person's button is addressed to that person and marked only by their press
`aipb playbook ask <name> <n>` for a step or condition whose `who` is a person SHALL call `aimost confirm` with `--to <who>`, `--thread <the plan's chat thread>` and `--json`, so the person is mentioned in the plan's thread; with no thread to be had the ask SHALL fail as "cannot ask: no chat thread for the playbook" and mark nothing.
A known presser SHALL equal the step's `who` (logins compare without case); otherwise nothing is marked and the failure names both.
The journal event SHALL record `by` as the presser's login and `via: chat`.
Where ai-most does not say who pressed (it refuses `--json` and the call is repeated without it, or its answer has no `by`), the press SHALL be accepted only when `who` is the only person in `playbook.people`; with two or more persons the ask SHALL fail with "this ai-most does not say who pressed; update ai-most" and nothing is marked.
A refused `--to` (exit 2 with a complaint) SHALL fail as "cannot ask: …" and mark nothing; no answer in time and a press of no mark nothing for a step; a no of an unknown presser is just declined, and a no of a known wrong presser is not counted.
A person's condition SHALL follow the same rules.
The agreement of the plan and the go of a Confirm step SHALL stay the machine owner's.

#### Scenario: the right person presses
- **WHEN** `people` is `alice, bob`, step 4 is `alice`'s, and `aimost confirm --json` answers `{"id": "c1", "by": "alice"}`
- **THEN** step 4 is journaled `done` with `by: alice`, `via: chat`, and the proof `chat: ok from alice`
Test: `tests/test_plan_person_press.py` (PersonPress)

#### Scenario: the plan has no thread
- **WHEN** the plan has no chat thread and one cannot be created
- **THEN** the ask fails with "cannot ask: no chat thread for the playbook", no card is posted and nothing is marked
Test: `tests/test_plan_person_press.py` (PersonPress)

#### Scenario: another person or the owner presses
- **WHEN** the same ask is answered with `by: bob`
- **THEN** nothing is marked, step 4 stays waiting, and the failure names `alice` and `bob`
Test: `tests/test_plan_person_press.py` (PersonPress)

#### Scenario: an ai-most that does not say who pressed
- **WHEN** ai-most refuses `--json`, the call is repeated without it and the answer is only an id
- **THEN** with `people` = `alice` the press is accepted as `alice`'s, and with `people` = `alice, bob` the ask fails with "update ai-most" and nothing is marked
Test: `tests/test_plan_person_press.py` (PersonPress)

#### Scenario: a person's condition
- **WHEN** condition `carried` is `alice`'s and `bob` presses its button
- **THEN** nothing is decided; when `alice` presses ❌ it is decided `no` with `by: alice`
Test: `tests/test_plan_person_press.py` (PersonPressCondition)
