# Change: write a case folder from a concept and values

## Why

A [run folder](../../../docs/glossary.md#run-folder) is rolled out again and again from one [concept](../../../docs/glossary.md#concept), and the values of each come from the world: a script gathers them and prints JSON.
Today someone writes `values.env` by hand — the `# concept:` line, the quoting, the README — and a slip (a value with spaces, a wrong concept path, a name nobody uses) is found only by `check`, after the folder exists.

## What changes

- `aipb playbook case <dir> --concept <file> [--values-json <file>|-] [--force] [NAME=value …]` writes the case folder: `values.env` and, when there is none, a short `README.md`.
- The values are a JSON object of strings, then the `NAME=value` arguments override.
  Each value is written in double quotes; the reader returns the same string.
  A value the format cannot carry (a line break) is refused, never changed.
- The `# concept:` line names the concept the way the reader resolves it back to the same file.
- Every placeholder of the concept, includes spliced in, needs a value, and every value must be used and inside the concept's bounds — the refusals `check` would make, made before anything is written.
- It writes no playbook state, needs no chat, and neither agrees nor starts anything; its last line names the next command, `aipb playbook new --case <dir>`.

## Out of scope

- A concept chosen by name: the registry holds only concepts with an `autorun:` block, so `--concept` takes a path.
- Changing the values of a case that exists: `set-value`.

## Impact

- Affected: `src/aipb/plan_case.py` (new), `src/aipb/plan.py` (the command, the usage text), the `playbook` spec, `README.md`, `tools/mutations-playbook-case-write.json`.
- No digest or record changes: the folder written is read like a hand-written one.
