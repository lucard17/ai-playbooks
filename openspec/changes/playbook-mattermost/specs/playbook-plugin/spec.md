# Playbook plugin — delta for `playbook-mattermost`

## ADDED Requirements

### Requirement: The whole playbook is readable in Mattermost
The plugin SHALL keep, for each version of a shared playbook, the expanded plan text and a copy of every agreed file (the concept, the values, the README, each include, each `file:` and `concept-file:` entry), the exact bytes the digest is of, and SHALL show the README, every step and each file in full to any account that may see the playbook.
A copy SHALL be stored once per content, however many versions and cases use it.

#### Scenario: a person reads a script
- **WHEN** a person opens a shared playbook whose step runs `scripts/move.sh`
- **THEN** the page shows the step, and `scripts/move.sh` in full, without git or a terminal
Test: NEW

### Requirement: A playbook name has an owner
The first account that publishes a playbook name SHALL own it; the plugin SHALL accept a new version of that name only from an account that stands for the same person as the owner (a person stands for herself, a bot for the person who owns it), and SHALL refuse every other account with a message that says why.
The plugin SHALL take the account only from the header that Mattermost sets, and SHALL NOT claim protection against a hostile account or against a session that holds server admin.

#### Scenario: a second account publishes to an owned name
- **WHEN** `alice` has published `delivery` and `bob` publishes a new version of `delivery`
- **THEN** the plugin answers 403 and stores nothing
Test: mattermost-plugin/server/api_test.go TestPublishNameOwnership

#### Scenario: the owner's bot publishes
- **WHEN** `bot-alice`, a bot owned by `alice`, publishes a new version of `delivery`
- **THEN** the plugin stores it as the next version
Test: mattermost-plugin/server/api_test.go TestPublishNameOwnership

#### Scenario: another person's bot publishes
- **WHEN** `bot-bob`, a bot owned by `bob`, publishes to `delivery`
- **THEN** the plugin answers 403
Test: mattermost-plugin/server/api_test.go TestPublishNameOwnership

#### Scenario: a person publishes to the name of her bot
- **WHEN** a bot has published `botplan` and the person who owns the bot publishes a new version
- **THEN** the plugin stores it, and a person who does not own the bot is refused
Test: mattermost-plugin/server/api_test.go TestPublishPersonForTheirOwnBotName

#### Scenario: another bot of the same person publishes
- **WHEN** `bot-alice` has claimed `delivery` and `bot-alice2`, another bot owned by `alice`, publishes a new version
- **THEN** the plugin stores it as the next version, and a bot of another person is refused
Test: mattermost-plugin/server/api_test.go TestPublishBotsOfOnePersonShareNames

### Requirement: Any account the server knows may read
The plugin SHALL serve the shared playbooks, their files and their differences to any account that Mattermost authenticated, and SHALL serve a file as bytes that the browser does not render.

#### Scenario: no account
- **WHEN** a read arrives without the header that Mattermost sets
- **THEN** the plugin answers 401
Test: mattermost-plugin/server/api_test.go TestReadsNeedAnAccountAndFindThings

### Requirement: A changed file is shown with the difference
When a later `share` carries different content, the plugin SHALL keep it as a new version, SHALL keep the earlier versions readable, and SHALL show for each changed file the earlier and the new content with the line difference between them.

#### Scenario: a script changed between two versions
- **WHEN** `scripts/move.sh` is edited and shared again
- **THEN** the page shows the earlier `move.sh`, marks the new one as different with the line diff, and the earlier version stays readable
Test: NEW

#### Scenario: a script changed after the agreement
- **WHEN** `scripts/move.sh` of an agreed shared playbook is edited and shared again
- **THEN** the old agreement stops counting and the playbook is not agreed until the person agrees again on the page
Test: NEW

### Requirement: The page follows the person's Mattermost theme
The plugin SHALL paint its pages with the colours of the person's Mattermost theme, light or dark, and repaint them when the theme changes; a personal preference MAY switch to the plugin's own dark theme.
The variable names and the mix of colours SHALL be those of the visual style of ai-plan.

#### Scenario: the theme changes
- **WHEN** the person switches her Mattermost theme from light to dark with the page open
- **THEN** the page is repainted in the dark colours without a reload
Test: NEW

### Requirement: The agreement is the person's, to what she read in Mattermost
The plugin SHALL accept an agreement only on its page route, from an account that is not a bot, in a browser session with that session's CSRF header; it SHALL NOT accept it from an access token of any account, nor from a press of a post action.
A post the plugin makes SHALL link to the page and SHALL NOT carry an Agree button.
The digest of the agreement SHALL be the digest of the stored copies, read from the database and not from the request.
The plugin SHALL NOT claim protection against a session that holds Mattermost server admin; the rule is protection against tokens and API presses, and its documentation SHALL say so.
A `share` of changed content for an agreed playbook SHALL end the agreement of the earlier version and carry the marks of the steps it did not touch, as the local carry-over does.

#### Scenario: a bot agrees
- **WHEN** a bot account sends an agreement for a playbook
- **THEN** the plugin refuses it and the playbook stays not agreed
Test: NEW

#### Scenario: a person's token
- **WHEN** a request to the agreement route carries a personal access token of a person
- **THEN** the plugin refuses it and the playbook stays not agreed
Test: NEW

#### Scenario: a press through the API
- **WHEN** a person's token fires a post action of a post the plugin made, through `POST /api/v4/posts/{id}/actions/{action}`
- **THEN** no agreement is recorded, because the post has no Agree action and the route accepts only the page
Test: NEW

#### Scenario: a forged button
- **WHEN** a bot posts a message with a button whose context names an unagreed playbook and a person presses it
- **THEN** the plugin records nothing, because its agreement route does not accept a post action
Test: NEW

#### Scenario: a phone
- **WHEN** a person on a phone opens the post of a playbook
- **THEN** the post links to the page and has no Agree button, and the agreement is given only after she opens the page in a browser
Test: NEW

### Requirement: The standing agreement for autorun is given on the concept's page
For a concept with an `autorun:` block the plugin SHALL show on its page the full expanded text, the includes and the files beside it, the bounds (`by:`, the allowed `values:` with the bound of each placeholder, `limit:`), the result of `check` and the status of the standing agreement (active, withdrawn by an edit, none), with the buttons Agree and Withdraw.
The plugin SHALL accept Agree and Withdraw only on the page route, from an account that is not a bot, in a browser session with that session's CSRF header, and SHALL NOT accept them from an access token or a post action; a post SHALL only link to the page.
The state SHALL be the one the CLI verb writes, through `aimost api` and the records, and the verb SHALL stay refused from agent, background and print sessions.
The plan page SHALL show "agreed by autorun" on a run started by it and on its start notices.
The same precondition as for the run agreement holds (ai-most#124, decided 07.12): the rule is real on a separate chat server or with sandboxed agents, and a conscious risk on a personal install with chat and agents under one OS user.The same precondition as for the run agreement holds (ai-most#124).

#### Scenario: the page of a concept
- **WHEN** a person opens the page of a concept whose `autorun:` block is agreed
- **THEN** it shows the expanded text, includes, files, bounds, the check result and the status "active", with Agree and Withdraw
Test: NEW

#### Scenario: an edit withdraws it
- **WHEN** a file of the concept changes after the standing agreement
- **THEN** the page shows "withdrawn by an edit" and the new text, and Agree is offered again
Test: NEW

#### Scenario: a bot or a token agrees for autorun
- **WHEN** a bot account, or a request with an access token of a person, calls Agree or Withdraw of the standing agreement
- **THEN** the plugin refuses it and the status is unchanged
Test: NEW

#### Scenario: a post button
- **WHEN** a post action of a post the plugin made, fired through `POST /api/v4/posts/{id}/actions/{action}`, names a concept
- **THEN** nothing is given or withdrawn, because the route accepts only the page
Test: NEW

#### Scenario: the same state as the verb
- **WHEN** the person agrees on the page
- **THEN** `aipb playbook concepts` lists the concept as active with the same digest as the CLI verb would record, and `/playbook autorun <concept> off` withdraws what the page gave
Test: NEW

#### Scenario: the verb from an agent session
- **WHEN** an agent, background or print session sends the autorun verb while the page exists
- **THEN** it is refused as before, and the page offers it no way around
Test: NEW

#### Scenario: a run shows its origin
- **WHEN** a run was started by autorun
- **THEN** its page and its start notice say "agreed by autorun" with the person and the digest
Test: NEW

### Requirement: Actors are Mattermost accounts
The actor of an agent's step SHALL be its role name, which the plugin maps to the login of the role's bot, and the actor of a person's step SHALL be her Mattermost login; a step that lists several performers SHALL accept any listed account.
A person MAY mark the steps of the bots she owns; a bot SHALL NOT mark a person's step nor the step of another person's bot.
Before the agreement is offered the plugin SHALL refuse a plan that names an actor that is not an account, and SHALL check a person against Mattermost only.
A session that has no name known to ai-most SHALL NOT take part in plan execution, and the check SHALL keep failing for it.

#### Scenario: a person marks her bot's step
- **WHEN** step 2 names `alice-builder`, a bot owned by `alice`, and `alice` marks it done with a proof
- **THEN** the plugin accepts the mark and records `alice` as the one who marked
Test: NEW

#### Scenario: a late mark is refused
- **WHEN** a started step is reported `done` after another performer took it or after the agreement ended
- **THEN** the plugin refuses the mark with the reason, and the journal is unchanged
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
