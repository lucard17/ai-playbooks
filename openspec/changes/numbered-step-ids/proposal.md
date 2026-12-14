# Change: numbered step ids `nnnn-name` for block playbooks

## Why

A step of a block playbook is named by a bare word (`switch`, `gateway`), and the same word stands in sentences of the Proposal, `do` and `ensure`.
Nothing tells a step name from a plain word, ids do not sort by their order, and a step cannot be inserted between two others without renaming.

## What changes

- A step id is `nnnn-name`: four digits, a dash, a lowercase name (`0100-compose`).
  The number sorts the steps and leaves gaps to insert into; every place that names a step takes the same form: `after:`, `else run`, `if`, `noreturn`, a loop step `0500-gateway[gw-1]`, `/playbook agree <name> <step>`.
- A step name written in the text — Proposal, `require`, `do`, `ensure`, a rollback text, an `if` condition — stands in backticks; a bare one is a problem.
  A path or a URL that contains the name is not a bare name.
- `check` refuses a plan whose ids are not `nnnn-name`, with one message per id (a loop is one id); the same holds for `new` and `agree`.
- A concept whose text breaks the rule is not accepted for autorun, because every run of it would be refused.
- The old ids are still read everywhere (`show`, `ls`, `start`, `done`, `fail`, `stop`), and the Go parser of the plugin reads both forms.
- `aipb playbook new` writes a template with numbered ids.

## Impact

- Spec: `playbook` — requirement "A plan may be written as blocks" names the id form; a requirement added for the rule.
- Code: `src/aipb/plan_blocks.py` (`ID`, `NUMBERED`, `id_problems`, `bare_name_problems`), `src/aipb/plan_format.py` (`check`), `src/aipb/plan.py` (the template), `src/aipb/plan_autorun.py`, `mattermost-plugin/server/plan_parse.go` (`blockID`).
- Tests: `tests/test_plan_numbered_ids.py`, the vector `blocks-numbered-ids` of `tests/vectors/plan-parse.json`; mutations in `tools/mutations-playbook-model.json`.

## Out of scope

A tool that renumbers a plan.
