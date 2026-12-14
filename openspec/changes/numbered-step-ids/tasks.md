# Tasks — numbered-step-ids

## 1. Tests first
- [x] 1.1 Scenarios: the id pattern, a numbered plan in every position, an old plan read but refused, a bare step name in each text field, a concept with old ids, the Go vector.
Verify: `PYTHONPATH=src python3 -m unittest discover -s tests -t tests -p test_plan_numbered_ids.py` is red before 2.

## 2. The rule
- [x] 2.1 `ID`, `NUMBERED`, `id_problems`, `bare_name_problems`; `check` reports both; the autorun concept check.
Verify: the tests of 1.1 are green; the full suite stays green.

## 3. The Go parser
- [x] 3.1 `blockID` of `plan_parse.go` reads `nnnn-name`; the vector `blocks-numbered-ids`.
Verify: `mattermost-plugin/build.sh` runs the Go tests; the vector test fails on the old pattern.

## 4. Mutations
- [x] 4.1 Mutations of the rule in `tools/mutations-playbook-model.json`.
Verify: `python3 tools/mutate.py tools/mutations-playbook-model.json -p test_plan_numbered_ids.py` — every line KILL.
