# Tasks — playbook-values-agreement

## 1. Tests first
- [x] 1.1 Scenarios through the CLI: the split, the migration of an old record, marks, bounds and approvers, `set-value`, a started step, the card text.
Verify: `PYTHONPATH=src python3 -m unittest discover -s tests -t tests -p test_plan_values.py` is red before 2.

## 2. The parts and the fold
- [x] 2.1 `plan_source` part digests, `plan_store.fold` with parts, `plan.load`, `approve`, `ask`.
Verify: the tests of 1.1 about the split are green; the full suite stays green.

## 3. Bounds, approvers and `set-value`
- [x] 3.1 `plan_values`: `Bounds:`, the check, the diff, `set-value`.
Verify: all tests of 1.1 green.

## 4. Mutations and docs
- [x] 4.1 `tools/mutations-playbook-values.json`, registered in `tools/mutation-tests.json`; README, skill, decision D29.
Verify: `python3 tools/mutate.py tools/mutations-playbook-values.json -p test_plan_values.py` — every line KILL.
