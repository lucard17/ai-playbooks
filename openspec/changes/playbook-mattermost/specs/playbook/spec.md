# Playbook — delta for `playbook-mattermost`

## ADDED Requirements

### Requirement: The digest does not depend on the machine
The digest of the agreement SHALL be v2 for every playbook: each key is the path from the repository root, no absolute path enters a digest line, and the content and the executable bit of a file are read as git reads them, not as a checkout setting changes them.
A plan without includes and a case folder without extra files SHALL digest to the re-pinned v2 value.
An agreement made under v1 SHALL read as not agreed.
A file outside any repository SHALL be refused for a shared playbook; a local playbook keeps working.

#### Scenario: the same files in two places
- **WHEN** two checkouts of the same commit under different paths compute the digest of the same case
- **THEN** the two digests are equal
Test: NEW

#### Scenario: an old agreement
- **WHEN** a playbook was agreed under v1 and the tool now computes v2
- **THEN** `show` prints "not agreed" and `start` of any step is refused until the person agrees again
Test: NEW

### Requirement: A playbook may be shared, and a local one needs no server
`aipb playbook share <name>` SHALL publish a playbook to the Mattermost plugin and mark it as shared in its folder.
A playbook that was never shared SHALL never contact the server and SHALL work exactly as before.
While the server is unreachable a step of a shared playbook SHALL NOT start; a step that had already started SHALL send its `done`, `fail` or `stop` when the server is back.
`verify` of a shared playbook with the server unreachable SHALL exit 1.

#### Scenario: the server is down
- **WHEN** the next step of a shared playbook is about to start and the server does not answer
- **THEN** `start` is refused saying the server is unreachable, and a local playbook on the same machine still starts
Test: NEW

### Requirement: A shared start compares the files
Every `start` and `decide` of a shared playbook SHALL recompute the digest from the checkout and SHALL refuse, naming the file, when it differs from the entries of the server's agreement.

#### Scenario: a script edited after the agreement
- **WHEN** `scripts/move.sh` of an agreed shared playbook is edited on the actor's checkout and the actor runs `start`
- **THEN** `start` is refused and the message names `scripts/move.sh`
Test: NEW

### Requirement: The terminal agreement is closed for a shared playbook
`/playbook agree` SHALL refuse a shared playbook and point to the card in the plan's thread and to the page of the plugin.
`aipb playbook ask` of a shared playbook SHALL NOT write a local agreement: it SHALL ask for an edge card in the plan's thread and send the record of the press to the plugin, which decides; a local playbook agrees as before.

#### Scenario: agreeing a shared playbook in the terminal
- **WHEN** `/playbook agree delivery` is run for a shared playbook
- **THEN** it is refused with one line naming the plan's thread and the page, and the playbook stays not agreed
Test: NEW

#### Scenario: asking a shared playbook
- **WHEN** `aipb playbook ask delivery` is run for a shared playbook and the person presses ✅ on the card
- **THEN** no local agreement is written, the record goes to the plugin, and the playbook is agreed only when the plugin accepts it
Test: NEW

### Requirement: `verify` of a shared playbook
`aipb playbook verify <name>` of a shared playbook SHALL compare the local files with the server's agreement entries and name each file that differs; with the server unreachable it SHALL exit 1.

#### Scenario: a file differs from the agreement
- **WHEN** `scripts/move.sh` on the checkout differs from the entry of the server's agreement
- **THEN** `verify` exits 1 and names `scripts/move.sh`
Test: NEW

#### Scenario: verify with the server down
- **WHEN** `verify` is run for a shared playbook and the server does not answer
- **THEN** it exits 1 saying the server is unreachable
Test: NEW

### Requirement: The shared mode reaches the server only through ai-most
Every request of the shared mode to the plugin SHALL be one call of the `aimost` CLI made from `src/aipb/bridge.py`, and that call SHALL reach only the routes of the allowed plugin id; the tool SHALL NOT read ai-most's configuration or tokens and SHALL NOT open a connection to Mattermost itself.
When the installed ai-most lacks the call, `check` SHALL say so in one line, and every local feature SHALL work as before.

#### Scenario: an ai-most without the call
- **WHEN** `aipb playbook share delivery` is run and `aimost` has no such command
- **THEN** it exits non-zero with one line saying the shared mode needs a newer ai-most, and no file of the playbook is changed
Test: NEW
