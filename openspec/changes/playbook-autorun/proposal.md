# Change: a concept the person agreed to once runs on its own, inside agreed bounds

## Why

A [playbook](../../../docs/glossary.md#playbook) is reusable: one [concept](../../../docs/glossary.md#concept) with its scripts, and many runs, each with its own values.
Today every run needs the person's [agreement](../../../docs/glossary.md#agreement).
That is right for retiring a server, and wrong for a repair that should start by itself when a check fails: the person would be woken at night to press a button for a playbook already read and approved.
Decided with the maintainer on 06.12, four predictions confirmed:

1. The person agrees **once to the concept** (with its scripts) as "may run without me".
   A bot then creates a run from a trigger with its own values and starts it at once, without a button.
   An edit of the concept or of its scripts withdraws that permission until the person agrees again.
2. The permission has **bounds**: which values are allowed, which bot roles may start a run, how many runs per period.
   A run outside the bounds does not start by itself — it waits for the person's agreement like any run.
3. **A person's steps stay a person's**: autonomy removes only the agreement of the run.
   A Confirm step or a person's ok inside an autonomous run still waits for the person.
4. It works locally, with no server; a later chat plugin shows such runs too.

## What changes

- A concept may carry an `autorun:` block (part of the concept's text, so part of what the person reads): who may start (`by:`), the allowed values (`values:`), the limit (`limit:`).
- The person gives the [standing agreement](../../../docs/glossary.md#standing-agreement) with their own verb `/playbook autorun <concept> [off]`, applied by the prompt hook like every agreement; no command writes it.
  Its digest is of the concept, its includes and the files beside it — not of any case.
- A run created by `aipb playbook new --case <dir>` by a named bot session whose role is listed in `by:`, with every value inside the bounds and the limit not reached, is **agreed by the standing agreement**: the journal records an `approve` with `via: autorun`, and the caller starts its steps at once.
- Values only parameterise `do`, `ensure` and `require`, in a safe alphabet, and the run's folder holds only `values.env`; the run's parsed structure must equal the concept's.
- Otherwise the run is a draft with the reason printed; exit codes of `new`: 0 agreed, 3 draft, 1 refused.
- `show`, `ls` and the [handover](../../../docs/glossary.md#handover) say a run was agreed by autorun and by whom; the person is told of every start in one line after the fact.
- `aipb playbook concepts` and `aipb playbook show concept <name>` list the concepts with their standing agreement and print what the person agrees to.

## Out of scope

- What triggers a run (an alert router, a timer, a monitor) — the caller; this change gives it a safe door.
- A chat plugin that stores or shows such runs.
- Enforcement by account: on one machine every session is one OS user, so the protection is procedural (design, decision 11).

## Impact

- Specs: `playbook` (MODIFIED: only the person agrees; ADDED: the `autorun:` block, the standing agreement, a run agreed by it, the notice).
- Code: new `src/aipb/plan_autorun.py`; `plan.py` (the verb in the prompt hook, `new`, `check`, `show`, `ls`, `concepts`), `plan_source.py` (the concept digest, one read of the bytes), `plan_handover.py` (the notices), `procs.py` (the background check), `hooks.py` text, the skill `playbook`.
- Tests: `tests/test_plan_autorun.py`; mutations in `tools/mutations-playbook-autorun.json`.
- Docs: `docs/decisions.md` D24, `docs/backlog.md`, `docs/glossary.md` (standing agreement).
