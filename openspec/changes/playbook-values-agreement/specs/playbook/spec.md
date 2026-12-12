# Playbook — delta for `playbook-values-agreement`

## MODIFIED Requirements

### Requirement: A concept and the values of a case
`aipb playbook new <name> --concept <path> --values <path>` SHALL record the two paths (not copies).
The plan is the concept with `${NAME}` replaced by the values (`NAME=value` lines, `#` comments); `$${…}` is a literal.
`check` SHALL refuse an unexpanded `${…}`, a value the concept does not use, a malformed values line and a missing file.
The agreement SHALL be two: the agreement of the concept (concept, includes, the files beside the concept) and the agreement of the values (`values.env`, the README and the other files of the case folder); a run needs both.
An edit of the values SHALL withdraw only the agreement of the values, and an edit of the concept SHALL withdraw the agreement of the concept of every case built on it.
`/playbook agree` and `aipb playbook ask` SHALL agree whatever is pending, and `show` and the card SHALL name which part is pending.
An agreement recorded before the split SHALL count as both while the digest of its files is its own digest, and no recorded digest SHALL change.
`show` SHALL print the expanded plan — the real names and addresses — while the plan is not agreed (and always with `--full`), then each source path with its sha256; a running plan shows the marks.

#### Scenario: a typo in the values
- **WHEN** the values say `NEW_IPP=203.0.113.5` and the concept uses `${NEW_IP}`
- **THEN** `check` says "unexpanded ${NEW_IP}" and "value NEW_IPP is not used by the concept", code 1
NEW

#### Scenario: only the values change
- **WHEN** a case is agreed, a value is edited, and the approver agrees again
- **THEN** the agreement of the concept is the one of before, the record has `scope` values, and a step whose text does not use the value keeps its mark
Test: `tests/test_plan_values.py` (Split)

#### Scenario: an agreement of before the split
- **WHEN** a case was agreed by a record without `scope` and its values are edited
- **THEN** the agreement of the concept still stands and only the values are pending
Test: `tests/test_plan_values.py` (Migration)

## ADDED Requirements

### Requirement: A value of a case is changed in place and agreed by the approver that stood
`aipb playbook set-value <name> NAME=value` SHALL write `values.env` of the case in place and print, for each value, the old and the new value and the steps whose text differs; the value of a name that looks like a secret SHALL not be printed or journaled.
It SHALL refuse a name the case does not have, a value outside the bound of the concept, a value that does not read back as written, a shared playbook, a run created by autorun, and a step that is started and not done and uses the value (stop it first).
A concept MAY bound a value with a header line `Bounds: NAME in (a, b); NAME matches /re/; NAME any`; `check` SHALL refuse a value outside its bound, and an `Approvers:` placeholder that is not bounded by `in (…)`.
The values SHALL be agreed by the approvers recorded in the last agreement, not by the ones the change names; `set-value` of a placeholder of `Approvers:` SHALL be refused to anyone else.
The first approver SHALL be the one the case is created with, inside the set the concept permits.

#### Scenario: the wrong approver login is fixed
- **WHEN** the concept says `Approvers: ${APPROVER}` and `Bounds: APPROVER in (alice, bob)`, the case is agreed with `APPROVER=alice`, and alice runs `set-value` to bob
- **THEN** the values are pending, no step lost its mark, and only alice may agree the change
Test: `tests/test_plan_values.py` (SetValue)

#### Scenario: a value outside the set
- **WHEN** the value is `carol`
- **THEN** `set-value` refuses and `check` of a hand-edited case reports it
Test: `tests/test_plan_values.py` (Bounds)
