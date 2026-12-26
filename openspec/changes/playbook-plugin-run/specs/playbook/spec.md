# Playbook — delta for `playbook-plugin-run`

## ADDED Requirements

### Requirement: A plan may ask for a go, a lock and a start time
A plan SHALL accept a header `Go:` with the value `approvers` (the default) or `none`, a header `Lock: <name>`, a header `Night: go`, a step key `take: never`, and on a step keys `not-before:` and `not-after:` with a time and its zone or a `${VALUE}` of the case.
These lines are part of the plan text, so they are part of what is agreed and of the digest.
`check` SHALL refuse an unknown value of `Go:`, a lock name outside a safe alphabet, any other value of `Night:` or `take:`, a `not-before:` or `not-after:` that does not read as a time, and a `not-after:` earlier than the `not-before:` of the same step when both are literal times.
When either is a `${VALUE}` the order is checked when a run is requested, and a request whose window is empty (the end not later than the start) is refused.
A time is `HH:MM`, with a date `YYYY-MM-DD` before it and a zone after it when the plan says so (`UTC`, `Z`, `+HH:MM`, `-HH:MM` or a name such as `Europe/Moscow`); two times written in different zones, or one with a date and one without, are not put side by side by `check`.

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
Test: tests/test_plan_clocks.py NightHeader; tests/vectors/plan-parse.json blocks-night-header, blocks-night-first-line-stands, table-night-header (both parsers)

#### Scenario: a local step after its window
- **WHEN** a local step has `not-after:` in the past
- **THEN** `start` is refused saying the window passed
Test: tests/test_plan_clocks.py LocalStart.test_after_the_window_the_step_is_not_started_and_says_so; tests/vectors/window.json states (tests/test_plan_clocks.py WindowStates)

#### Scenario: a local step before its time
- **WHEN** a local step has `not-before:` in the future
- **THEN** `start` is refused saying when it becomes ready
Test: tests/test_plan_clocks.py LocalStart.test_before_the_window_the_step_is_not_started_and_says_when

#### Scenario: a time with no date
- **WHEN** a step says `not-before: 03:00 UTC` and its run was begun on the 20th
- **THEN** the time is 03:00 UTC of the 20th (the day of the go, in the time's own zone; a time with no zone is UTC), and a time with a date is that moment
Test: tests/vectors/window.json states (tests/test_plan_clocks.py WindowStates; mattermost-plugin/server/plan_window_test.go TestWindowStateVectors)

#### Scenario: a local time that is ambiguous or skipped
- **WHEN** a time falls in the hour the clocks go back or the hour they skip (`2026-10-25 02:30 Europe/Berlin`, `2026-03-29 02:30 Europe/Berlin`)
- **THEN** a time that happens twice is its earlier moment and a skipped time is read at the offset in force before the change, on both sides
Test: tests/vectors/window.json states (tests/test_plan_clocks.py WindowStates; mattermost-plugin/server/plan_window_test.go TestWindowStateVectors)

#### Scenario: a local run that began on another day
- **WHEN** a run was begun on the 20th and its step says `not-before: 03:00 UTC` and `not-after: 05:00 UTC`
- **THEN** a local `start` at 04:00 on the 21st is refused, as the plugin refuses it, because the time is on the day the run began
Test: tests/test_plan_clocks.py LocalStart.test_a_time_with_no_date_is_on_the_day_the_run_began

#### Scenario: the watch of a run of the plugin
- **WHEN** `aipb playbook watch` runs and a run is the plugin's
- **THEN** it reminds nobody, hands nothing over and tells nobody that a step is overdue; a run of the mirror is told as before
Test: tests/test_plan_clocks.py WatchStepsAside

### Requirement: The terminal agreement is of the text the person read
`show` SHALL print the digest of the playbook, its first 12 hex digits, on a line `digest <12 hex>`, and keep it as the digest last shown for that playbook.
`/playbook agree <name>` SHALL record the agreement only when the digest of the playbook now equals the digest last shown for it; `/playbook agree <name> digest <12 hex>` SHALL do it only when the digest given equals the digest now.
Otherwise nothing is agreed and the answer is "playbook <name> changed since you read it (shown <d1>, now <d2>): read it again".
A playbook never shown has no digest to hold it to.

#### Scenario: the playbook changed between reading and agreeing
- **WHEN** the person reads a playbook with `show`, an edit changes it, and the person types `/playbook agree <name>`
- **THEN** nothing is agreed and the answer names both digests; after `show` again the same command agrees
Test: tests/test_plan_hook.py AgreeBindsWhatWasRead
