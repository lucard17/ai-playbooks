# Tasks — playbook-lifecycle

## 1. The plugin
- [x] 1.1 Tests first (`lifecycle_test.go`): the archive and the cancel routes, every refusal of the press check, the final state, the lock, the clocks, the store contract of the flag.
- [x] 1.2 The flag and the record of an act (migrations 11 and 12), the two routes, the list filter, the refusal of a new run, the final state in the fold, the list and the clocks.
Verify: `mattermost-plugin/build.sh` and `mattermost-plugin/pgtest.sh`.

## 2. The tool
- [x] 2.1 Tests first (`tests/test_plan_lifecycle.py`): the two commands with the fake bridge, `ls --all`, `concepts`.
- [x] 2.2 `src/aipb/plan_lifecycle.py`, the dispatch and the usage in `plan.py`, the mark in `plan_autorun.py`.
Verify: `PYTHONPATH=src python3 -m unittest discover -s tests -t tests`.

## 3. The pages
- [x] 3.1 The filter chip and its address, the badges, the archive note with its command, the cancel command on a run's page, no control that decides.
Verify: `mattermost-plugin/jstest.sh`.

## 4. Mutations and docs
- [x] 4.1 Mutants for the guards of the two routes, the tool's commands and the pure helpers of the pages; the nightly workflow runs them.
- [x] 4.2 README, `docs/decisions.md` (D42), the backlog line removed.
Verify: `python3 tools/mutate.py tools/mutations-playbook-lifecycle.json`, `python3 tools/mutate_go.py <subset>` and `python3 tools/mutate_js.py <list>` — every line KILL.
