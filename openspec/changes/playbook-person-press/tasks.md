# Tasks — playbook-person-press

## 1. Tests first
- [x] 1.1 Scenarios with a fake ai-most: right presser, wrong presser, owner pressing, unknown presser with one and with two people, refused `--to`, no answer, a press of no, a condition, an old ai-most that refuses `--json`, a malformed answer.
Verify: `PYTHONPATH=src python3 -m unittest discover -s tests -t tests -p test_plan_person_press.py`.

## 2. The adapter and the ask
- [x] 2.1 `bridge.confirm` takes `to` and `as_json`; `confirm_by` and `confirm_person` (retry without `--json`).
- [x] 2.2 `plan.ask_step` addresses the card to `who`, checks the presser, records `by`.
Verify: the tests of 1.1 green; the full suite stays green.

## 3. Mutations
- [x] 3.1 `tools/mutations-playbook-person-press.json`, registered in `tools/mutation-tests.json`.
Verify: `python3 tools/mutate.py tools/mutations-playbook-person-press.json -p test_plan_person_press.py` — every line KILL.
