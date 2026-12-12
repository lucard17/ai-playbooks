# Design: playbook-values-agreement

## Context

The approve record keeps `files`, the path and sha256 of every key of the agreement, and the digest of all of them.
A part of the agreement can therefore be computed from any old record, and no recorded digest changes.

## Decisions

### Two parts of one digest
The keys `concept`, `include:*` and `concept-file:*` are the concept part; `values`, `readme` and `file:*` are the values part.
The files of the case folder are in the values part: they are written for the case and are not reviewed with the concept.
The part digest is the digest of the entries of that part, with the same head and order.
The digest of the whole stays what it was, and every journal record is still stamped with it.

### Records
An `approve` record gets two optional fields: `scope` (`concept` or `values`; absent means both) and `approvers` (the `Approvers:` header in force after the record).
A record with a scope still carries the `files` of everything on disk, but only its scope counts.
Every record leaves the plan fully agreed, so a partial scope is written only when the other part is already agreed.
The agreement of a part is held by the last record that covers it, as the last record was before.

### Migration
A record without `scope` counts as both agreements while the digest of its `files` is its own `sha`, so a digest of version 1 is still "agree again".
Its parts are computed from `files`, so after an edit of the values the concept part of an old record still stands.
A journal read by an older aipb sees a record with the whole digest, as before.

### Marks
The fold keeps counting a record under the last agreement by its digest or by the fingerprint of its step.
After an agreement of the values the digest differs, so a step keeps its mark when its text did not change, and a step that uses the changed value starts again.
A step that is started and not done, and whose text the change touches, is refused: stop it first.
`set-value` knows it before it writes; the agreement checks it against the plan rebuilt from the agreed copy.

### Who may agree the values
The concept names the set: `Approvers: ${APPROVER}` and `Bounds: APPROVER in (alice, bob)`, a line of the concept and so of its merge request.
`check` refuses a value outside the set, and an `Approvers:` placeholder the concept does not bound by `in (…)`.
The first approver is whoever creates the case, inside the set.
After that the values are agreed by the approvers recorded in the last agreement, and `set-value` of an approver name is refused to anyone else.
Whoever edits the values can never make themselves the approver outside the set that the reviewed concept allows, and never agrees their own edit.
An old record has no `approvers`; they are read from the agreed copy, else the one known person who agreed it stands alone, else nobody can be told and `check`, `set-value` and the press are refused until the agreed files are restored or the case is started again.
The plan or the values being edited are never read for it.

### Commands
`set-value` is the one new command: it writes `values.env` in place and the agreement is the existing `agree` and `ask`.
It refuses an unknown name (a new value is a change of the concept), a value outside its bound, a value that does not read back as written, a shared playbook and a run created by autorun.
The value of a name that looks like a secret is never printed or written into the journal.

## Known limits

An agreement without an agreed copy cannot tell a running step from a changed one, and does not refuse.
