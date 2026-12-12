# Playbook — delta for `playbook-plugin-run`

## ADDED Requirements

### Requirement: A plan may ask for a go, a lock and a start time
A plan SHALL accept a header `Go:` with the value `approvers` (the default) or `none`, a header `Lock: <name>`, a header `Night: go`, a step key `take: never`, and on a step keys `not-before:` and `not-after:` with a time and its zone or a `${VALUE}` of the case.
These lines are part of the plan text, so they are part of what is agreed and of the digest.
`check` SHALL refuse an unknown value of `Go:`, a lock name outside a safe alphabet, any other value of `Night:` or `take:`, a `not-before:` or `not-after:` that does not read as a time, and a `not-after:` earlier than the `not-before:` of the same step when both are literal times.
When either is a `${VALUE}` the order is checked when a run is requested.
A local run SHALL ignore `Go:`, `Lock:`, `Night:` and `take:`, which need the plugin; `not-before:` SHALL keep a local step from being ready before its time, and `not-after:` SHALL make a local `start` refuse the step after that time.

#### Scenario: the headers are agreed text
- **WHEN** `Go: none` is edited out of an agreed concept
- **THEN** the digest changes and the agreement is withdrawn
Test: NEW

#### Scenario: a bad value
- **WHEN** a plan says `Go: sometimes` or `not-before: tomorrow-ish`
- **THEN** `check` refuses it and names the line
Test: NEW

#### Scenario: a typo in take
- **WHEN** a step says `take: nver`
- **THEN** `check` refuses it and names the line
Test: NEW

#### Scenario: the night header is agreed text
- **WHEN** `Night: go` is added to an agreed concept
- **THEN** the digest changes and the agreement is withdrawn
Test: NEW

#### Scenario: a local step after its window
- **WHEN** a local step has `not-after:` in the past
- **THEN** `start` is refused saying the window passed
Test: NEW

#### Scenario: a local step before its time
- **WHEN** a local step has `not-before:` in the future
- **THEN** `start` is refused saying when it becomes ready
Test: NEW
