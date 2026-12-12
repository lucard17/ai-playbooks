# Change: the values of a case are agreed and changed apart from the concept

## Why

Today one agreement covers the concept, its includes, the files beside it, the values and the case README together.
A case whose values named a wrong approver login needed a merge request, CI and a new agreement of the whole plan, although no step and no text had changed.
The fix of one value should not wait for the review of a concept that nobody touched, and it must not let whoever edits the values choose who agrees them.

## What changes

- The agreement splits in two.
  The agreement of the concept covers the concept, its includes and the files beside it, which is what a merge request reviews.
  The agreement of the values covers `values.env`, the case README and the other files of the case folder.
  A run needs both.
- An edit of the values withdraws only the agreement of the values; an edit of the concept withdraws the agreement of the concept of every case built on it.
  `/playbook agree <name>` and `aipb playbook ask <name>` agree whatever is pending, and the card names it: "values changed: NAME old→new".
- `aipb playbook set-value <name> NAME=value` changes one value of a case in place, without a merge request, and prints the old and new value and the steps whose text uses it.
  The marks of a step that does not use the value stay.
- A concept may bound its values with a header line `Bounds: NAME in (a, b)`, the syntax of the bounds of `autorun:`.
  When `Approvers:` names a placeholder, the concept must bound it with `in (…)`, so the approver is chosen from a set that the reviewed concept permits.
- The values are agreed by the approver that stood before the change, not by the one the change names.
- An agreement made before this change counts as both agreements while its digest matches.

## Impact

- Spec: `playbook` — one requirement added, one modified ("A concept and the values of a case").
- Code: `src/aipb/plan_source.py` (the parts of the digest), `src/aipb/plan_store.py` (`fold`), `src/aipb/plan.py` (`load`, `approve`, `ask`, `main`), `src/aipb/plan_values.py` (new), `src/aipb/plan_cards.py`, `src/aipb/lang.py`.
- Tests: `tests/test_plan_values.py`; mutations `tools/mutations-playbook-values.json`.
- Docs: `README.md`, `skills/playbook/SKILL.md`, `docs/decisions.md` (D29).

## Out of scope

The playbook plugin on the server, and a shared playbook: its agreement stays one record of the whole version.
