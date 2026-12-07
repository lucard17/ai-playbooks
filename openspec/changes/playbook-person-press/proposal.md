# Change: a person's step is asked of that person and marked only by their own press

## Why

A step of a playbook may belong to a person other than the one who owns the machine (`playbook.people` lists the persons, `who:` of a step names one).
Today `aipb playbook ask <name> <n>` sends the button to the machine owner and records the press as `ok from <the name in the config>`, whoever pressed it.
The owner's press would forge another person's ok.

## What changes

- The button of a person's step or condition is posted into the plan's chat thread (`--thread`) and addressed to that person: `aimost confirm --to <who>` (the chat login equals the name in `who:`); a refusal of `--to`, or no thread to post into, is a clear failure, nothing is marked.
- The press is attributed to whoever pressed: `aimost confirm --json` says it (`by`); the journal records `by=<presser>` and `via: chat`.
- A known presser must be the step's `who` (logins compare without case); any other press marks nothing, and the failure names both.
- An ai-most that does not say who pressed (before 0.2.0) is accepted only when the step's person is the only one in `playbook.people`; with two or more, the ask is refused with "update ai-most".
- A person's condition follows the same rules as a step.
- The plan's own agreement and the go of a Confirm step stay the machine owner's.

## Impact

- Spec: `playbook` — one requirement added.
- Code: `src/aipb/bridge.py` (the one adapter that reads who pressed), `src/aipb/plan.py` (`ask_step`).
- Tests: `tests/test_plan_person_press.py`; mutations `tools/mutations-playbook-person-press.json`.

## Out of scope

The agreement of a plan by several persons, and a step that lists several persons as `who`.
The owner's terminal command `/playbook agree <plan> <n>` can still mark a person's step, as before.
