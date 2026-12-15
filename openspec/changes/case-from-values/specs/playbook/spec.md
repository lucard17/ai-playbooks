# Playbook — delta for `case-from-values`

## ADDED Requirements

### Requirement: A case folder is written from a concept and values
`aipb playbook case <dir> --concept <file> [--values-json <file>|-] [--force] [NAME=value …]` SHALL write `<dir>/values.env` and, when `<dir>/README.md` does not exist, a short README; an existing README is never changed.
The values are the JSON object (a file, or `-` for the standard input), then the `NAME=value` arguments override it.
`values.env` holds a `# concept: <path>` line that the reader resolves to the concept's file, and every value in double quotes, so that the reader returns exactly the strings given.
The command SHALL refuse, with code 1 and without writing, a value that is not a string, a name that is not `NAME`-shaped or is built in (`PLAN`), a name given twice, a value with a line break, a concept that is missing or whose path has white space, a placeholder of the concept (includes spliced in) without a value, a value the concept does not use or whose bound it breaks, a `<dir>` that is not a folder, and an existing `values.env` unless `--force`; a malformed invocation or unreadable JSON is code 2. It SHALL write no playbook state and need no chat, and it neither agrees nor starts a playbook: it prints the folder and the next command, `aipb playbook new --case <dir>`.

#### Scenario: awkward values read back as given
- **WHEN** a value has spaces at its ends, quotes, `$` or `=`
- **THEN** the reader returns that same string for it, and `render --case <dir>` passes

#### Scenario: a line break is not carried
- **WHEN** a value contains a line break
- **THEN** the command prints the name and says why, exits 1 and writes nothing

#### Scenario: a name nobody uses
- **WHEN** a value is given that the concept does not use
- **THEN** the command prints "value NAME is not used by the concept", exits 1 and writes nothing
Test: `tests/test_plan_case_write.py`
