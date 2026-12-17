# Change: a playbook is archived and a run is cancelled on a person's card

## Why

The tool could make playbooks and runs, and nothing could hide, remove or stop them.
The catalog filled with test playbooks, a run could not be ended as a whole, and finished work was never put away.
Both acts are decisions, so they stay under the rule that a page never decides: the act is a person's press on a card of the edge, checked by the plugin on the server.

## What changes

- `aipb playbook archive <name> [off]` orders a card; the person's press archives the playbook (or brings it back).
  An archived playbook is hidden from the Playbooks tab (the chip "Archived", `?archived=1`, shows them), takes no new run, and its standing agreement is paused; its versions, runs and pages stay.
- `aipb playbook cancel <run-id> --why "<…>"` orders a card; the person's press puts a run of the plugin that has not ended in the final state `cancelled`: its lock is freed, its cards closed and its reminders stop; its page says who cancelled it and why.
- `aipb playbook ls` of shared playbooks shows the archived ones only with `--all`; `concepts` marks an archived one.
- The pages show the state and the exact command that orders each card; they have no button that decides.

## Out of scope

- Removing a playbook completely: the operator of the plugin does it in the database.
- Cancelling a run the tool keeps on a machine.

## Impact

- Specs: `playbook-plugin` (ADDED: a playbook is archived on a card, an archived playbook takes no new run, a run is cancelled on a card, a cancelled run is final).
- Code: `mattermost-plugin/server/lifecycle.go` (the two routes), `store.go`, `gitstore.go`, `migrations.go` (the flag and the record of an act), `runs.go`, `clockrules.go`, `request.go`; `src/aipb/plan_lifecycle.py`; `mattermost-plugin/webapp/main.js`.
- Tests: `mattermost-plugin/server/lifecycle_test.go`, `tests/test_plan_lifecycle.py`, `mattermost-plugin/webapp-test/main.test.js`; mutations in `tools/mutations-playbook-lifecycle.json`, `tools/go-mutations-plugin.json`, `tools/js-mutations-plugin.json`.
