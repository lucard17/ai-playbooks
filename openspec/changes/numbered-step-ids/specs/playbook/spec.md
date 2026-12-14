# Playbook — delta for `numbered-step-ids`

## ADDED Requirements

### Requirement: A step id is nnnn-name and a step name in text is in backticks
Every step id of a block plan SHALL be `nnnn-name`: four digits, a dash, a lowercase name (`0100-compose`), and every place that names a step SHALL take the same form (`after:`, `else run`, `if`, `noreturn`, a loop step `0500-gateway[gw-1]`, `/playbook agree <name> <step>`).
A step name written in the text of the Proposal, `require`, `do`, `ensure`, a rollback text or an `if` condition SHALL stand in backticks; a bare one is a problem, a path or a URL that contains the name is not.
`check` SHALL report each id that is not `nnnn-name` once (a loop is one id) and each bare name, for every block plan: a plan with old ids is not agreed.
A concept that breaks the rule SHALL NOT be accepted for autorun.
Old ids SHALL still be read by `show`, `ls`, `start`, `done`, `fail` and `stop`.

#### Scenario: a numbered plan
- **WHEN** a block plan uses `0100-preflight` … `0500-gateway[gw-1]` in every position
- **THEN** it parses and `check` accepts it
Test: `tests/test_plan_numbered_ids.py` (Ids)

#### Scenario: a plan with old ids
- **WHEN** a block plan has the id `preflight`
- **THEN** it is read (`show`, `ls`), and `check` says "the id must be nnnn-name" once for each id, code 1
Test: `tests/test_plan_numbered_ids.py` (Ids)

#### Scenario: a bare step name
- **WHEN** a `do` says `after 0100-preflight rsync …` without backticks
- **THEN** `check` says "a bare step name 0100-preflight in the text — write `0100-preflight`"
Test: `tests/test_plan_numbered_ids.py` (BareNames)

#### Scenario: a concept with old ids
- **WHEN** a concept with the `autorun:` block has the id `restart`
- **THEN** `concept_check` refuses it
Test: `tests/test_plan_autorun.py` (Check)
