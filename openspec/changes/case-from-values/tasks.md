# Tasks — case-from-values

## 1. A red run first
- [x] 1.1 `tests/test_plan_case_write.py`: the values from args, a JSON file and stdin; the round trip of awkward values through the real reader; the refusals; the concept line; the README and `--force`.
Verify: `PYTHONPATH=src python3 -m unittest discover -s tests -t tests -p test_plan_case_write.py` — red before 2.

## 2. The command
- [x] 2.1 `plan_case.main` and the `case` command in `plan.py`; the usage text.
Verify: the tests of 1.1 green; the whole suite stays green.

## 3. Mutations and docs
- [x] 3.1 `tools/mutations-playbook-case-write.json`, registered in `tools/mutation-tests.json` and the nightly workflow.
- [x] 3.2 `README.md`.
Verify: `python3 tools/mutate.py tools/mutations-playbook-case-write.json -p test_plan_case_write.py` — every line KILL.
