# Playbook plugin — delta for `playbook-plugin-run`

## ADDED Requirements

### Requirement: A run created by the plugin is the plugin's
A run SHALL have an authority, `plugin` or `mirror`; a run created by the plugin is `plugin` from its first line, and for it the plugin's journal SHALL be the only source of the marks.
The plugin SHALL refuse the mirror route for a `plugin` run with 409 and the reason, and SHALL accept a mark only under the write rules of stage 3, computing the digests itself.
For a `mirror` run nothing SHALL change: the local journal decides and the plugin records it.

#### Scenario: two sources
- **WHEN** an older client sends a mirror line for a `plugin` run
- **THEN** the plugin answers 409 "this run is the plugin's" and stores nothing
Test: NEW

#### Scenario: a mark of a plugin run
- **WHEN** the account that is the step's actor sends `done` with a proof
- **THEN** the plugin writes it, folds, and answers with the fold; another account is refused
Test: NEW

### Requirement: A started step reports late, once
A step that started and could not report SHALL put its mark into a local outbox and send it when the plugin is back.
The plugin SHALL accept it when the account still holds the step in the same run and agreement, record it with the local time and `late`, and refuse it with 409 and the reason when another performer took the step, the run is final or the agreement ended.
A mark SHALL be keyed by `(run, step, ev, sid)`, so a resend is a no-op.
A step of a `plugin` run SHALL NOT start while the plugin is unreachable.

#### Scenario: done after an outage
- **WHEN** `done` was written offline and the plugin answers again
- **THEN** the mark is accepted with both times, once, even when sent twice
Test: NEW

#### Scenario: taken meanwhile
- **WHEN** another performer took the step while the first was offline and the first now sends `done`
- **THEN** the plugin refuses it with the reason, the curator is told, and the timeline shows the refusal
Test: NEW

### Requirement: A local run is adopted only when the folds agree
`aipb playbook adopt` SHALL make the plugin fold the lines it holds and compare the marks per step and the agreement digest with the local fold.
When equal the plugin SHALL write an `adopt` event and flip the run to `plugin`, carrying over a started step with its holder and start time.
When they differ it SHALL name the first differing step and leave the run `mirror`.
After the flip `aipb` SHALL refuse to write that run's marks locally.

#### Scenario: equal folds, a step started
- **WHEN** a mirrored run has one step started and not done and the folds are equal
- **THEN** the run flips, `within:` counts from the real start, and the holder's `done` is accepted
Test: NEW

#### Scenario: different folds
- **WHEN** the local journal has a mark the plugin does not hold
- **THEN** adoption is refused naming the step, and the local journal still decides
Test: NEW

### Requirement: A run is requested, never started by a page
A request SHALL create a run in `requested`, pinned to the agreed version and digest in force, with the values of its case; only an approver who is a person, the bot of a role listed in the concept's `by:`, or (slice 7) the plugin for an event may request, and every other account SHALL be refused with 403 and a reason.
For a concept with an `autorun:` block the values SHALL lie inside its bounds; a plan without the block SHALL take no values from a request.
The Start button SHALL only make a request.

#### Scenario: a role requests a rollout
- **WHEN** the bot of a listed role requests a run with values inside the bounds
- **THEN** the run is `requested`, the go card is ordered and the answer says the first actor is told at go
Test: NEW

#### Scenario: outside the bounds or not listed
- **WHEN** a value is outside the bounds, or the requester is a bot of a role that is not listed
- **THEN** the plugin refuses it and creates nothing
Test: NEW

#### Scenario: Start for a plan with no autorun block
- **WHEN** an approver presses Start on a plan that has no `autorun:` block and sends values
- **THEN** the values are refused and the run, if any, is the agreed case as it is
Test: NEW

### Requirement: The press of an approver on the go card starts the run
For a plan with `Go: approvers` the plugin's bot SHALL order a go card in the run's thread, addressed to the playbook's approvers, whose text and command block name the playbook, the version, the digest and the values.
The first valid `yes` of an account on `Approvers:` and on `Confirmers`, under the checks of the agreement, SHALL start the run, and a valid `no` that came first SHALL decline it.
The owner and the co-owner SHALL be equals.
When the agreed version changed before the press the plugin SHALL NOT start the run, SHALL close the card as stale and order a fresh one.
A plan with `Go: none` SHALL go from `requested` to `running` at once.
A request with no press within `GoWithin` SHALL become `lapsed`.

#### Scenario: either approver
- **WHEN** the co-owner presses ✅ and the owner presses ✅ a second later
- **THEN** one run starts, the first press is recorded as the go, and the second is a no-op
Test: NEW

#### Scenario: a press by a bot or a stranger
- **WHEN** a bot, or a person not on `Approvers:`, presses or sends a record
- **THEN** the run stays `requested`
Test: NEW

#### Scenario: the agreement moved
- **WHEN** a new version is agreed between the request and the press
- **THEN** the old card is closed as stale, a fresh card names the new version, and nothing started
Test: NEW

#### Scenario: nobody presses
- **WHEN** `GoWithin` passes
- **THEN** the run is `lapsed`, the requester is told and the card is closed
Test: NEW

### Requirement: A lock allows one run at a time
For a plan with `Lock: <name>` at most one run per lock SHALL be `running` or `stood`; a press on the go card of another run SHALL put it in `queued`, in the order of the presses, and it SHALL start when the holder is final.
A lock SHALL NOT expire by time.

#### Scenario: a second rollout
- **WHEN** a run is running and another run's go card is pressed
- **THEN** the second is queued at position 1, and starts when the first finishes
Test: NEW

### Requirement: The plugin owns the clocks
For a `plugin` run the reminders of the go card, `GoWithin`, the start of a window, the waiting of a ready step, `within:` and the mark "the plan stood" SHALL be run by the plugin on the server's time, from a table of due clocks.
Each clock SHALL fire at most once per `(clock, n)`, a failed post SHALL be retried and not duplicated, and after downtime each overdue clock SHALL fire once and not once per missed period.
On a server with several nodes the tick SHALL run on one node at a time.
`aipb playbook watch` SHALL do nothing for a `plugin` run.

#### Scenario: the plugin restarts
- **WHEN** the plugin is down across two reminder periods and starts again
- **THEN** one reminder is posted, not two
Test: NEW

#### Scenario: a post fails
- **WHEN** the post of a due reminder fails and the next tick succeeds
- **THEN** exactly one post exists
Test: NEW

#### Scenario: a laptop is closed
- **WHEN** the machine of the step's actor is off and the step is overdue
- **THEN** the curator is told by the plugin, with no local timer involved
Test: NEW

### Requirement: A window delays the step, not the run
A step with `not-before:` SHALL be ready only from that time on the server's clock, and when ready the plugin SHALL mention its actor; `within:` SHALL count from the later of the start and `not-before:`.
A time that has already passed when the go is pressed SHALL make the step ready at once.

#### Scenario: go before the window
- **WHEN** the go is pressed at 14:00 and the step says `not-before: 22:00`
- **THEN** the step is not ready until 22:00, then its actor is mentioned once
Test: NEW

### Requirement: The plugin's posts stay below the loop limit
The plugin SHALL count the posts at the end of a run's thread since the last post of a person, and SHALL post nothing more into the thread when four are already there; what it must say then SHALL go to a person by direct message or by a card.
A reminder to a person SHALL be sent at most three times with doubling gaps and never for a final run; quiet hours SHALL hold reminders to people, and SHALL NOT hold the waking of an agent or the start of a window.

#### Scenario: four posts in a row
- **WHEN** four posts of agents end the thread and a fifth reminder is due
- **THEN** it goes to the requester by direct message, and the thread gets nothing
Test: NEW

#### Scenario: night
- **WHEN** a reminder to a person falls inside the quiet hours
- **THEN** it is sent at their end, and an agent's wake-up in the same period is not held
Test: NEW

### Requirement: The plan stood is a mark, not an end
A run SHALL be `stood` when a ready step has no performer that can take it after the waiting chain, and the curator and then the people who must decide SHALL be told within the budget above; any later mark SHALL return it to `running`, recording how long it stood.
The list SHALL show `stood` runs first.
What the plugin does for an executor that is gone is Decision 26 of the design: a step not yet started with another listed performer is taken over by that performer, any other case goes to a person by an edge card, and a step may opt out with `take: never`.

#### Scenario: nobody takes a ready step
- **WHEN** the waiting chain of a ready step ends with no start
- **THEN** the run is `stood`, the curator is told, and a later `start` returns it to `running`
Test: NEW

### Requirement: What waits for whom is a list
The plugin SHALL list the runs that wait for the viewer, with the step, what is expected (a card to press, a mark, a go) and since when, and SHALL list all runs grouped by category with state, queue position and age.
The page of a run SHALL show a timeline of the marks and of the plugin's own events (requested, go ordered and pressed, window open, reminders, pings, overdue, stood, adopted, late report).
The page SHALL carry no button that decides.

#### Scenario: the owner's list
- **WHEN** a go card waits for the owner
- **THEN** the run is on her list with the time since the card, and the page has no go button
Test: NEW

### Requirement: Ping asks, it does not decide
A Ping SHALL post one mention of the step's actor in the run's thread and record it in the timeline; it SHALL be allowed to an approver, the account that requested the run, an actor of the run and the curator, limited to one per run, step and account per ten minutes and ten per account per hour, and counted against the budget above.
Every other account SHALL be refused with 403.

#### Scenario: pings in a row
- **WHEN** the same account pings the same step twice in a minute
- **THEN** the second is refused with the time left
Test: NEW

### Requirement: Playbooks are read from git by commit
The plugin SHALL read playbooks from one configured repository of GitHub or GitLab with a read token from its settings, never write to it, and never read outside the configured root.
A webhook with a wrong signature SHALL be refused with 401 and change nothing.
A valid one SHALL make the plugin fetch the tree at the pushed commit and assemble each playbook as `share` does, with the digest v2. A commit that changes none of a playbook's files SHALL create no version and ask for no agreement.
A changed one SHALL create the next version with its commit, end the agreement of the old version, show the difference and order an agreement card for the new one.
Runs under way SHALL keep their version.
A poll SHALL cover a lost webhook, and an import SHALL be all or nothing per commit.

#### Scenario: an unrelated merge
- **WHEN** a merge touches other folders only
- **THEN** no version is created and no card is ordered
Test: NEW

#### Scenario: a changed script
- **WHEN** a merge changes a script of an agreed playbook
- **THEN** version n+1 exists with its commit, the old agreement ends, and a card is ordered; a run under way finishes on version n
Test: NEW

#### Scenario: a forged webhook
- **WHEN** a call with a wrong signature arrives
- **THEN** the answer is 401 and nothing is fetched
Test: NEW

### Requirement: The repository being unreachable stops nothing
When the repository or the token fails, the plugin SHALL mark the import failed with the time and the error on the playbooks page, SHALL keep serving and running the stored versions, and SHALL retry with backoff; a playbook that left the tree SHALL be marked gone from the repository and get no new runs while its runs continue.
A name that came from git SHALL belong to the source, and `share` of it SHALL be refused.

#### Scenario: the token expired
- **WHEN** the platform answers 401 to the plugin
- **THEN** a run under way is unaffected, the page shows the failed import, and the next poll retries
Test: NEW

### Requirement: The category of a playbook is its folder
The plugin SHALL give each playbook from git the category of its folder under the configured root, and SHALL group the list by it.

#### Scenario: nested folders
- **WHEN** a playbook lives in `ops/rollout/`
- **THEN** its category is `ops/rollout` and the list shows it in that group
Test: NEW
