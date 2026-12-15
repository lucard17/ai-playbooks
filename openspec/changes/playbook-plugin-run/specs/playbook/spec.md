# Playbook — delta for `playbook-plugin-run`

## ADDED Requirements

### Requirement: A plan may ask for a go, a lock and a start time
A plan SHALL accept a header `Go:` with the value `approvers` (the default) or `none`, a header `Lock: <name>`, a header `Night: go`, a step key `take: never`, and on a step keys `not-before:` and `not-after:` with a time and its zone or a `${VALUE}` of the case.
These lines are part of the plan text, so they are part of what is agreed and of the digest.
`check` SHALL refuse an unknown value of `Go:`, a lock name outside a safe alphabet, any other value of `Night:` or `take:`, a `not-before:` or `not-after:` that does not read as a time, and a `not-after:` earlier than the `not-before:` of the same step when both are literal times.
When either is a `${VALUE}` the order is checked when a run is requested, and a request whose window is empty (the end not later than the start) is refused.
A time is `HH:MM`, with a date `YYYY-MM-DD` before it and a zone after it when the plan says so (`UTC`, `Z`, `+HH:MM`, `-HH:MM` or a name such as `Europe/Moscow`); two times written in different zones, or one with a date and one without, are not put side by side by `check`.
The headers `Go:` and `Lock:` and the two window keys are read from slice 2 on, `Night:` from slice 3 and `take:` from slice 6.
A local run SHALL ignore `Go:`, `Lock:`, `Night:` and `take:`, which need the plugin; `not-before:` SHALL keep a local step from being ready before its time, and `not-after:` SHALL make a local `start` refuse the step after that time.

#### Scenario: the headers are agreed text
- **WHEN** `Go: none` is edited out of an agreed concept
- **THEN** the digest changes and the agreement is withdrawn
Test: tests/test_plan_trigger_format.py Headers.test_the_headers_are_agreed_text; tests/vectors/plan-parse.json blocks-go-lock-headers (both parsers read the headers; the digest covers the files, so a changed line is a changed digest)

#### Scenario: a bad value
- **WHEN** a plan says `Go: sometimes` or `not-before: tomorrow-ish`
- **THEN** `check` refuses it and names the line
Test: tests/test_plan_trigger_format.py Headers.test_an_unknown_go_is_refused_and_named, Headers.test_a_lock_name_outside_the_safe_alphabet_is_refused, Windows.test_a_time_that_does_not_read_as_a_time_is_refused_and_the_line_named, Windows.test_a_window_that_ends_before_it_starts_is_refused_when_both_are_literal

#### Scenario: a typo in take
- **WHEN** a step says `take: nver`
- **THEN** `check` refuses it and names the line
Test: slice 6, tasks.md 6.1 (`take:` is read with the take-over)

#### Scenario: the night header is agreed text
- **WHEN** `Night: go` is added to an agreed concept
- **THEN** the digest changes and the agreement is withdrawn
Test: slice 3, tasks.md 3.3 (`Night:` is read with the quiet hours)

#### Scenario: a local step after its window
- **WHEN** a local step has `not-after:` in the past
- **THEN** `start` is refused saying the window passed
Test: slice 3, tasks.md 3.2 (the windows are enforced where the clocks are; this slice reads, checks and carries them)

#### Scenario: a local step before its time
- **WHEN** a local step has `not-before:` in the future
- **THEN** `start` is refused saying when it becomes ready
Test: slice 3, tasks.md 3.2
