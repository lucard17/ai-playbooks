# Playbook plugin — delta for `playbook-mattermost`

## ADDED Requirements

### Requirement: The whole playbook is readable in Mattermost
The plugin SHALL keep, for each version of a shared playbook, the expanded plan text and a copy of every agreed file (the concept, the values, the README, each include, each `file:` and `concept-file:` entry), the exact bytes the digest is of, and SHALL show the README, every step and each file in full to any account that may see the playbook.
A copy SHALL be stored once per content, however many versions and cases use it.

#### Scenario: a person reads a script
- **WHEN** a person opens a shared playbook whose step runs `scripts/move.sh`
- **THEN** the page shows the step, and `scripts/move.sh` in full, without git or a terminal
Test: NEW

### Requirement: A changed file is shown with the difference
When a later `share` carries different content, the plugin SHALL keep it as a new version, SHALL keep the earlier versions readable, and SHALL show for each changed file the earlier and the new content with the line difference between them.

#### Scenario: a script changed after the agreement
- **WHEN** `scripts/move.sh` of an agreed shared playbook is edited and shared again
- **THEN** the page shows the agreed `move.sh`, marks the new one as different with the line diff, and the playbook is not agreed until the person agrees again
Test: NEW

### Requirement: The page follows the person's Mattermost theme
The plugin SHALL paint its pages with the colours of the person's Mattermost theme, light or dark, and repaint them when the theme changes; a personal preference MAY switch to the plugin's own dark theme.
The variable names and the mix of colours SHALL be those of the visual style of ai-plan.

#### Scenario: the theme changes
- **WHEN** the person switches her Mattermost theme from light to dark with the page open
- **THEN** the page is repainted in the dark colours without a reload
Test: NEW

### Requirement: The agreement is the person's, to what she read in Mattermost
The plugin SHALL accept an agreement only from an account that is not a bot, in a web or mobile session and not through an access token, or from the button of its own post whose playbook, version and digest it reads from its database.
The digest of the agreement SHALL be the digest of the stored copies.
A `share` of changed content for an agreed playbook SHALL end the agreement of the earlier version and carry the marks of the steps it did not touch, as the local carry-over does.

#### Scenario: a bot agrees
- **WHEN** a bot account sends an agreement for a playbook
- **THEN** the plugin refuses it and the playbook stays not agreed
Test: NEW

#### Scenario: a forged button
- **WHEN** a bot posts a message with a button whose context names an unagreed playbook and a person presses it
- **THEN** the plugin refuses, because the post is not its own
Test: NEW

### Requirement: Actors are Mattermost accounts
The actor of a step SHALL be the username of a Mattermost account, a person or a bot; a step that lists several performers SHALL accept any listed account.
A person MAY mark the steps of the bots she owns; a bot SHALL NOT mark a person's step nor the step of another person's bot.
Before the Agree button is offered the plugin SHALL refuse a plan that names an actor that is not an account.

#### Scenario: a person marks her bot's step
- **WHEN** step 2 names `alice-builder`, a bot owned by `alice`, and `alice` marks it done with a proof
- **THEN** the plugin accepts the mark and records `alice` as the one who marked
Test: NEW

#### Scenario: a bot marks another's step
- **WHEN** the bot `bob-builder` marks a step whose actor is `alice-builder`
- **THEN** the plugin refuses the mark
Test: NEW

### Requirement: A mark is checked and its digests are the server's
The plugin SHALL accept a mark only after it checked the transition itself, and SHALL compute the agreement digest and the step fingerprint of each mark; a request SHALL NOT carry them.
A person's acts — the agreement, the `go` of a Confirm step, a person's step and a person's decision — SHALL be refused from a bot and from an access token.
The journal SHALL have no route that updates or deletes a mark.

#### Scenario: a bot gives its own go
- **WHEN** the bot that runs a Confirm step sends the `go` of that step
- **THEN** the plugin refuses it and the step keeps waiting for the person
Test: NEW

#### Scenario: an edit of the journal
- **WHEN** any account sends an update or a delete for a mark of the journal
- **THEN** the plugin has no such route and the mark is unchanged
Test: NEW
