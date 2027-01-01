# Guide — writing, running and curating a playbook

This is the one manual for a person or an agent who writes a [playbook](glossary.md#playbook), gets it [agreed](glossary.md#agreement), does its steps as an [actor](glossary.md#actor) or curates it as the [curator](glossary.md#curator).
The canon of behaviour is [`openspec/specs/playbook/spec.md`](../openspec/specs/playbook/spec.md); this guide says what to do in plain words, with examples, and links to the exact rule where one matters.
The words of the domain are defined in [`docs/glossary.md`](glossary.md); the reasons behind a rule are in [`docs/decisions.md`](decisions.md); a worked example is [`docs/examples/backend-rollout/`](examples/backend-rollout/playbook.md).

## The cast and the words

The word playbook is the agreed template; one carrying out of it is a [run](glossary.md#run).
A run the Mattermost plugin made has an id of `run-` and twelve hex digits, no local record, and its steps are marked by that id.
The CLI is `aipb`; the Mattermost plugin's id is `ai-playbooks`; the timer and the prompt hook post to the chat as the ai-most role `playbook.bot` (`ai-playbooks` by default), and in Mattermost the plugin has its own bot account that draws the cards and posts the notices.

- An actor does a step: a session name, a role (with its bot), or a person listed in `playbook.people`.
- The agreement is the person's approval of the exact content, recorded as the digest of what was read.
- The [journal](glossary.md#journal) is the append-only record of marks (in the plugin a run has its own events instead).
- The [proof](glossary.md#proof) is what an actor gives when marking a step done: a link, a number, an output; `done` is refused without one.
- The [handover](glossary.md#handover) is what the tool does after every mark: it tells the next actor itself.
- A [concept](glossary.md#concept) is a reusable playbook with `${NAME}` placeholders, read in place; its file is `playbook.md` (the old name `plan.md` is still accepted).
- A [template](glossary.md#template) is a shared concept with no values: every run of it brings its own values.
- A [run folder](glossary.md#run-folder) holds the values of one run of a concept (`values.env`) and its `README.md`, and is agreed together with the concept.
- An [approver](glossary.md#approver) is a person on the playbook's `Approvers:` line — locally the default is `playbook.people`, in the plugin the default is the person the playbook's name belongs to (a playbook from git has no such person, so it must name its approvers); only an approver's press agrees, goes or re-agrees, while a cancel or archive card is also pressed by the person the playbook's name belongs to.
- A [confirmer](glossary.md#confirmer) is a person whose login is on the plugin setting `Confirmers`; when that setting is set, a press counts only for a person on both lists, except a withdraw card: a standing agreement's withdraw card is pressed by any confirmer when `Confirmers` is set and by an approver when it is empty, and a grant exists only while `Confirmers` names confirmers, its withdraw card pressed by any confirmer.
- The [go](glossary.md#go) is the approver's press on the go card of a run; a step marked `Confirm` has its own second go at its start.
- The [mandate](glossary.md#mandate) is what a go, a standing agreement or a grant lends to the commands of a run's steps, so that ai-most's confirm guard does not ask a card for every command.
- A [standing agreement](glossary.md#standing-agreement) lets the bots of listed roles start runs of one concept inside its `autorun:` bounds for a term.
- A [grant](glossary.md#grant) is the right of one role to run a set of playbooks (a folder, a tag or a list of names) for a term.
- The [re-agreement](glossary.md#re-agreement) is the approver's press on a card in a run's thread that moves a run under way to a newer version.
- A [press record](glossary.md#press-record) is what ai-most's edge keeps of a person's press; the plugin checks it on the server and one record gives one act.
- The [withdraw card](glossary.md#withdraw-card), the [watchdog card](glossary.md#watchdog-card), the [cancel and archive cards](glossary.md#cancel-and-archive-cards) are cards a person presses; the page may only order them.
- On the plugin's pages a [job](glossary.md#job) is one step as a box in a [pipeline](glossary.md#pipeline) of steps, and the [strip](glossary.md#strip) is the row of small segments in the runs list.

Kinds of cards the person sees, and who presses each: the agreement card (approver, and a confirmer when `Confirmers` is set), the go card of a run (approver and confirmer), the go of a `Confirm` step (approver and confirmer), the person's step Done/Cannot card and the condition card (that person), the re-agreement card (approver and confirmer), the consent card of a standing agreement (approver and confirmer) and of a grant (confirmer who approves every playbook of the set), the withdraw card (a standing agreement: any confirmer when `Confirmers` is set, else any approver; a grant: any confirmer), the cancel card (approver, the person the playbook's name belongs to, or for a run a person started the person who asked for it; and a confirmer when set), the archive/restore card (approver, the person the playbook's name belongs to; and a confirmer when set), the watchdog card (approver and confirmer), and the stand card (approver and confirmer).

A step is named to people by its code and its `say:` line — `` `0200-install` — Install the plugin`` — never by its bare id.
In a command example the step is explained in words: `aipb playbook start run-0123456789ab 0200-install` starts the step `` `0200-install` — Install the plugin``.
The command block of a card of a run the plugin keeps (`mark run <run-id> step <step> <act>`) stays exact: the plugin reads the press by it, and a person presses the card, never types that line.
A local playbook's card (the agreement, a person's step, a `Confirm` step's go) carries no command block: `aipb` checks the press on this machine from the login ai-most reports (`aimost confirm --json`).

## Who this guide is for

Four kinds of reader share a playbook:

- **The author of a template** drafts the playbook — a concept with `${NAME}` placeholders, or a run folder — chooses who does each step, what proves it done, what happens when it fails, and brings it through `check` before anyone is asked to agree.
- **The person** (for example `alice`) agrees to the exact text on a card, presses the go of a run, presses a stand card, a watchdog card, a re-agreement card, a cancel or archive card, and presses the Done or Cannot button of a step that is theirs.
- **The actor** is a session name, a role with a bot, or a person named in `who:` of a step; it does the step when the tool or the plugin says the step is theirs, and marks it with a proof.
- **The curator** is the session named in `Curator:`; it does no steps, finds the cause and brings the person the options; in a local playbook it receives every mark, every stop and every overdue notice, and in a run the plugin keeps it is named in the overdue notice, the stand post and the watchdog post.

A playbook is for work whose every step has a success that can be checked — a green CI, a merged merge request, a status code, a number, a link, a `command` that exits 0, a state word such as `green`, `merged`, `deployed`, `enabled`, `passes`, `returns`, `exists` or `"ok" from <name>`.
Work whose steps cannot be checked that way is not put into a playbook: `aipb playbook check` refuses a step whose result cannot be checked.
The agreement is given once; from then on every step written in the playbook is done without a question, including a merge, a rollout or a production write when the step names it.
Anything the playbook does not say stops the work: the actor marks `stop` and asks the person.

## The author: writing a playbook

A playbook file starts with `# Playbook: <title>` and a `Goal:` line.
The text before the steps (the title, the goal, the notes, the header lines) and the steps are the agreed content: any edit withdraws the agreement.
The keys (`Goal:`, the column names, `fix`/`rollback`/`stop`) are fixed and English; the words of the steps are in any language.
Write a `|` inside a table cell as `\|`.

### Header lines

Optional header lines, each on a line of its own, are part of the agreed content:

- `Curator: <session>` — the session that does no steps and cannot agree, start or mark, finds the cause and brings the person the options.
  In a local playbook it receives every mark, every stop and every overdue notice; in a run the plugin keeps it is named in the overdue notice, the stand post and the watchdog post, and the run is read from its page, `aipb playbook show <run-id>` and the thread.
- `Approvers: <login>, <login>` — who may press a card of this playbook (default: `playbook.people`); a name listed here must be in `playbook.people` locally.
- `Channel: <channel>` — the chat channel where the playbook's thread opens (letters, digits, `-` and `_`, optionally after `~`); without it `playbook.channel` is used, then ai-most's place for the bot's new thread; with `playbook.channels` configured only a listed channel is accepted.
  A thread bound with `aipb playbook thread <name> <root>` wins over any channel, and `aipb playbook thread <name> <root> --move` moves a bound thread to another root (its earlier cards and notices stay in the old one).
  A channel that refuses the thread (or where the bot is not a member) leaves the playbook with no chat thread: nothing is bound, and the tool says so, naming the channel, the refusal and the setting to change.
- `Mode: strict | flexible` — the agreement [mode](glossary.md#mode) of a block playbook (a table playbook has no mode; default `strict`, which is the same as the line absent).
  `strict` binds the exact bytes as before; `flexible` binds the playbook's [contract](glossary.md#contract): its executable part and checkable bounds stay agreed as written, while its explanations (`say:`, `note`) may change without a new agreement.
  The line is part of the contract and is never masked: changing it changes the digest and needs the person's agreement; `check` refuses any other value, a repeated line and the line in a table playbook (`Mode: is for a playbook written as blocks`).
- `Go: approvers | none` — `none` starts a run without a go card (the plugin only; a local run ignores `Go:`); a person's Start with values always gets a go card.
- `Lock: <name>` — one run at a time per lock: the others queue in the order of their presses and start when the lock is free and their agreement is still current.
- `Night: go` — the go card of a request that comes in the plugin's quiet hours is asked at once instead of waiting for the morning.
- `Go within: <duration>` and `Agree within: <duration>` — how long the go card of a run and the agreement card of a version can be pressed (a `Confirm` step's go card is described under "Clocks, failures and recovery"); a duration is `30m`, `2h`, `1d`, from `1m` to `7d`; a step's own `within:` is the life of that step's person card.
- `Actors: <name>=cli|chat|auto, …` — the inbox mode of an actor while its step runs (ai-most's bridge).
- `tags: <tag>, <tag>` — lowercase names (letters, digits, `_`, `-`; at most 16), part of the concept and its digest; a grant can select a tag.
- `Bounds: NAME in (a, b)` — the values a run folder may take (see "A template and its values").

### Who does a step: names and bots

A step's `who:` names its performer or several performers (`who: a, b`; any of them may do it): a session name, a role, or a person listed in `playbook.people`.
A person is not an ai-most session: `check` does not ask about them, and only the person answers their step (`aipb playbook ask <name> <step>` or `/playbook agree <name> <step>`); a person cannot be one of several performers.

In the plugin a name is resolved once, byte-exact and letter for letter (one leading `@` belongs to the login as written): the active account of exactly that login, else the single active bot whose login is `<prefix>-<name>` with no `-` in the prefix (several such bots match nobody; a deactivated bot does not count and does not block).
A playbook shared by a person counts only the bots of that owner (the account the playbook's name belongs to).
A playbook read from git has no owner person: for an authority check (a mark, the `by:` of an autorun) no role is resolved to a bot at all — only an account whose login is exactly that name (a leading `@` stripped) can take the step or ask for the run, so a bot `<owner>-builder` cannot mark a step of a git playbook whose `who:` is `builder`; the display in chat may still show `<owner>-builder` for that role.
An account that is not that performer (another owner's bot, a stranger) is refused with `403` `not-actor`, and a failed lookup leaves the name unresolved (the mark is refused as `busy`, the autorun does not match).
A role that has no bot in the chat cannot be an actor of a plugin run nor ask for a run: ask for the bot of the role, or name in `who:` a role that has one.
The `who:` written in the playbook, the digest, the journal and a plugin card's command block keep the name as written; only the display in chat names the actor: the plain login of a bot, never as a mention (Decision 103: a mention of a bot by the plugin's bot starts a peer turn that the session's guard marks read-only, blocking the very step), `@<login>` for a person account, or `<name> (no bot)`.

Locally a step's actor is matched against the calling session's name and its role (the `--agent` of the process above it).
`aipb playbook check` asks ai-most once (`aimost inbox known <role>… --json`) for every session actor and the curator: an actor with no inbox and no registry entry, or a name ai-most refuses as a role name, fails `check`; an actor that exists but is not woken when closed passes with one warning per actor (`aimost wake add <role> --relaunch on` when ai-most says so).
The `by:` of an `autorun:` block names the bot roles (not sessions) that may ask for a run; a role's bot is `<prefix>-<role>` of the playbook's owner; the plugin's own bot must be a member of the thread's channel of a run.

### The table format (a plain sequence)

For a plain sequence of steps, write a Markdown table yourself; the same file is [`docs/examples/copy-report/playbook.md`](examples/copy-report/playbook.md).
`aipb playbook new <name>` without `--from` writes a block template (`## Proposal` and a `playbook` block) to fill in; `--from <file>` copies a plain file's content.

```markdown
# Playbook: copy the report between hosts
Goal: host-b has the report of host-a and the check command returns 0
Curator: reviewer
Approvers: alice

| # | Step | Who | After | Done when | If not | Within |
|---|------|-----|-------|-----------|--------|--------|
| 1 | Copy the report to host-b | builder | | `ssh host-b test -s /srv/report.csv` returns 0 | fix 2 | 30m |
| 2 | Check the report with Alice | alice | 1 | "ok" from alice | stop | 1d |
```

`#` is a step number, unique; `After` names the steps that must be done first (empty — none), and steps with no path between them may run in parallel.
Optional columns after the six, in any order: `Within` (a duration) and `Confirm` (`yes` — the step needs the person's go at its start).
`If not` is `fix <N>` (the actor fixes and checks again, at most N rounds, then stop), `rollback` (the actor undoes this step, then stops), `stop`; optional text may follow after `:`.
The Step cell is the line the person reads on a card: it is judged by the card's rule (no command, at most 200 characters).

### The block format

For a playbook with conditions, loops and recovery steps write a `## Proposal` with five labelled paragraphs and a fenced `playbook` block.
The complete example file is [`docs/examples/deploy-web/playbook.md`](examples/deploy-web/playbook.md): its header is `# Playbook: deploy the web app`, `Goal: host-a runs release ${TAG} and its health endpoint returns 200`, `Approvers: alice`, then the `## Proposal` paragraphs, then the block below.

```playbook
step 0100-deploy
  who:         builder
  say:         Deploy the release to the host
  within:      30m
  require      the host is reachable
  do           install ${TAG} on ${HOST}
  ensure       `curl -s http://${HOST}/healthz` returns 200
  else         fix 1

step 0200-check
  who:         alice
  say:         Look at the deployed page
  after:       0100-deploy
  within:      1h
  ensure       "ok" from alice
  else         stop
```

A block playbook needs all five proposal labels (`Why`, `What changes`, `What does not change`, `Risks`, `Rollback`), each followed by text (for example, `**Why.** The team agrees a release deploy once and it runs without questions.`).
The statements of the `playbook` block, two spaces per level:

- `step <id> [confirm]`, `recovery <id>` — `confirm` (or the table column `Confirm: yes`) makes the step need the person's go at its start; a recovery step runs only from an `else run <recovery id>` of a failed step, and the playbook stops after it.
- `if <id>: <checkable condition>` with `who:` (and optional `say:`, `after:`) and the bodies `then` and an optional `otherwise`; the branch not taken is skipped; decided once by its actor with `decide` or by the person.
- `for <var> in <items> [confirm]:` with a `body` block — unrolled before the agreement: one step `<id>[<item>]` per item, `${<var>}` replaced; `after: <id>` of a loop step means all its iterations; an empty list is a `check` error.
- `while <id>: <condition>` and `do <id>: <condition>` with `who:`, `say:`, optional `after:`, `within:`, `not-before:`, `not-after:`, a required `max: <N>` (a safety fuse, a whole number 1 or more), an optional `else` (`rollback (…)`, `stop` or `run <recovery>`; `fix N` is refused) and a required `body` block; `while` checks before each pass, `do` runs the body once before its first check.
- `noreturn <step id>` — past that step no `else rollback`: the way back is a recovery.

A step's fields, each on its own line; a section's continuation lines are indented deeper than the keyword:

- `who: <actor>` — one name or several (`who: a, b`); a person cannot be one of several performers.
- `say: <one line for the person>` — required for every step, condition and recovery (see the rules below).
- `note <free text>` — a section of a `step`, condition (`if`) or `recovery`, parsed like `do` (the first line after the keyword, continuation lines indented deeper into the same `note`): explanation for the reader, any wording and links; no value of a run is substituted in it and `check` places no rule on its words beyond no invisible or control character.
  A `note` is only in a flexible playbook (`Mode: flexible`) and not on a table playbook; a second `note` on the same step is refused as a second `say:` is.
- `after: <ids>` — the step ids that must be done first; a loop step's `after: <id>` waits for all iterations; a step outside a loop waits for the loop's condition, not a body step.
- `within: <duration>` — how long the step may run (its clock and the life of its person card); `not-before:` and `not-after:` — a time such as `03:00 UTC`, a date before it (`2026-12-21 10:00 Europe/Moscow`), a zone after it, or a `${VALUE}` — the step is not started before the first and not after the second.
- `require <what must hold before>` — a precondition the actor checks; the tool does not judge it.
- `do <what the actor does>` — the whole text for the actor: hosts, files, commands, as many lines as it needs.
- `ensure <checkable result>` — `check` refuses it unless it has a number, a link, an inline `command` or a state word.
- `else fix <N> | rollback (<how>) | stop | run <recovery id>` — required on a `step`: what happens when `ensure` is not met.
- `variant <name>` — in a flexible playbook a `step` or `recovery` may declare two or more [variants](glossary.md#variant) instead of its own `do` and `ensure`: each `variant` line opens a block whose fields `do` and `ensure` are indented deeper than the `variant` line (each with its continuation lines as in a step).
  A name is `[a-z][a-z0-9_-]*`, at most 24 characters, unique in the step; `require`, `else`, `who`, `say`, `after`, the windows and `note` stay fields of the step, common to its variants; a loop body's variants unroll with the loop.
  `check` refuses one variant only (`a step with variants names two or more`), a variant without `do` or without `ensure`, a step with variants that also has a `do` or `ensure` of its own, a variant in a strict playbook, on a table plan or on an `if`, a bad or duplicate name, a value in a variant step's `who:`, and a variant step whose `who:` names a person (`a variant step is done by a role or bot, not by a person (…)` — a person's step is her card and cannot choose).
  A variant text is part of the contract and of the step's fingerprint: editing it is a contract edit (the digest changes) and changes the step's `sfp`; the D6 carry reads the values and files named by any variant's `do`/`ensure`.
  `check`, `show` and `render` print `Mode: flexible — N variants in M steps` (N variant blocks, M steps with variants); the plan post and the card show all variants under the agreed part, and the ready notice names them (`the step has variants: …`) and hints `--variant <name> --why "<…>"` (a strict playbook keeps today's notice and hint).
- `when: <condition>` — choose a `step` or `recovery` by the values of a run (`when: ROLL_MAIN=yes`, `when: TIER in (main, staging)`, terms joined by `and` written in lower case; a name is literal, no `${…}`, no `!`, `not` or `or`); never on an `if` or a `for`.
  A step whose condition is false is removed whole from the agreed, posted and executed text; its id stays reserved and an `after:` naming it is replaced by its own `after:` transitively.
  A `when:` in a plain playbook with no values is refused by `check`; a run where every step is skipped is refused.

Every step id is `nnnn-name`: four digits, a dash, a lowercase name (`0100-compose`; leave gaps to insert steps).
A nested id `nnnn.nnnn-name` (`0300.0100-compose`) is read too.
Every place that names a step takes the same form (`after:`, `else run`, `if`, `noreturn`, a loop step `0500-gateway[gw-1]`).
A step's name in a text (the Proposal, `require`, `do`, `ensure`, a rollback text, an `if` condition) is written in backticks: a bare name such as `0100-preflight` in `after 0100-preflight rsync` is refused by `check`.
A playbook already agreed with the old plain ids is still read and run by `show`, `ls`, `start`, `done`, `fail` and `stop`; only `check` fails on it — rename the steps and agree the playbook again.

### `say:` and the fingerprint

Every `step`, condition and `recovery` carries `say:`: one line for the person, what the step does, at most 100 characters, with a letter or digit in it.
A `say:` holds no command (an executable followed by an argument anywhere in it, a flag, `--`), no step name, no invisible or control character, and none of the marks a card, a shell or the chat reads: a back-tick, a quote, `;`, `|`, `$`, `&`, `<`, `>`, a backslash, `@`, `[`, `]`, `*`, `~`, `#`, `…`, or a dash of the hyphen or minus kind; it is judged as NFKC reads it.
`check` refuses a step without a `say:` (and shows a sample line), with more than one `say:`, or with a bad one — every iteration of a loop after its variables are put in.
`say:` is **not** part of a step's fingerprint (`sfp`, the sha256 of the step's parsed content as canonical JSON): fixing a `say:` keeps the marks of the step; every other field is part of it — in a strict block playbook the parsed step carries its line number, so a line added or removed above a step shifts that number and changes the fingerprint of the steps below it too.
In a flexible playbook (`Mode: flexible`) the fingerprint also leaves out the step's `note` and its line number: an explanation edit above a step keeps its mark, while every other field (its variants included) stays in it.
The whole text of the step (`require`, `do`, `ensure`, `else`) goes into the playbook's thread as it is, in a plain post in a code block.
A card is a function of the step's name and its `say:` line as written: the same playbook gives the same card byte for byte, never cut or rewritten; for a local playbook, `aipb playbook show <name> --card [<step>]` prints exactly what `ask` would send (a shared playbook's agreement card is built for the server's page) and checks the card's rules before anything is posted.
An agreed playbook with steps lacking `say:` needs an edit and a new agreement; its marks stay only for steps whose line number did not move (adding a line shifts the steps below it).

### A template and its values

A reusable playbook is a **concept** with `${NAME}` placeholders: `${TAG}`, `${HOST}`, and the built-in `${PLAN}` (the name of the run); `$${…}` is a literal `${…}`.
The concept's file is `playbook.md` (the old name `plan.md` is accepted); a folder holding both playbook files is refused, and an ordinary document called `playbook.md` is no concept.
Only a concept named `playbook.md` (or `plan.md`) in its own folder owns the files beside it: they join the agreement, so an edit, an added or a removed script withdraws the agreement.
Shared text lives in a file pulled in by a `# include: <path>` line of the concept: the file's text is spliced in at its `# include:` line before the values of the run are substituted and before `check`, so the fragment is parameterized by the run's values and its steps keep their `who:`/`after:`/`else:` as written; the fragment's sha256 joins the agreement; depth is 1 (a `# include:` inside an include is a `check` problem); an edit of the fragment withdraws the agreement of every run whose concept includes it; include is for a concept only.

Two ways a concept is made:

```bash
# A template: a concept with no values, shared once; every run brings its own values
aipb playbook new <name> --concept <file>
aipb playbook check <name>
aipb playbook share <name>
# each run brings its values: a person's Start on the playbook's page, or (for a role the concept's autorun: block lists) aipb playbook run <name> NAME=value … --thread <post>

# A run folder: a concept with the values of one run, read in place
aipb playbook case <dir> --concept <file> [--values-json <file>|-] [--force] [NAME=value …]
aipb playbook new [<name>] --run <dir> [--local "<why>"]
aipb playbook render --run <dir>          # what expands, without writing state
```

A run folder is `<dir>/values.env` (a `# concept: <path>` line and `NAME=value` lines, `#` comments) and `<dir>/README.md` (why, the person's decisions, the window, links); every other regular file of the folder (a `scripts/` directory) is agreed too (as `file:<path>`), so an edit, an added or a removed script withdraws the agreement, while `result.md`, logs, caches and bytecode are not part of it and a symlink is refused.
`aipb playbook case` writes `values.env` (each value quoted so the reader returns the same string) and a short `README.md` when none exists; it writes no state and needs no chat; the next command is `aipb playbook new --run <dir>`.
In a concept with `autorun:` a `${NAME}` may stand in `do`, `ensure`, `require`, and in a block also in `say:`, `not-before:` and `not-after:` (in a table, only the Done-when cell); it is refused in `who`, `after`, `within`, `else`, `when`, an `if`/`while` condition, the other table cells, the title and outside the table or block.
Substitution happens before the `say:` rule is checked, so a value of the run in `say:` passes `check`; a template (no values) with `${…}` in `say:` fails `check` on the `$` of the placeholder.
A value outside its bound, an unexpanded `${…}` or an unused value is refused by `check`.
`aipb playbook show <name>` prints the expanded playbook before the agreement; `show --full` always prints the whole expanded text and records that the person read it.
`aipb playbook render --run <dir>` (or `--concept <file> --values <file>`) prints the expanded playbook, the files with their sha256 and the digest, with no local state (for CI).

A concept may bound its values with a header line `Bounds: NAME in (a, b)` (also `matches /regex/` or `any`).
An `Approvers: ${APPROVER}` line must be bounded by `in (…)` so the approver comes from a set the reviewed concept permits; the values are agreed by the approvers that stood before the change, not by the names the change adds.
To change a value of a run without a merge request: `aipb playbook set-value <name> NAME=value …` — it prints the old and new value and the steps whose text changes, the agreement of the concept stands, the approver that stood agrees the values, and a step that is started and not done and whose mark the change would drop (its text, a `when:` value, a named file or a step it rests on changed) must be stopped first (`aipb playbook stop`); a changed dependent of a running step does not block the change.
A shared playbook's values are the server's: change them by sharing a new version; a run of a concept created by autorun cannot be changed with `set-value`.

### A concept the person agreed to once: `autorun:` and a grant

A concept named `playbook.md` in its own folder may carry an `autorun:` block in its own text, outside the table and the fence:

```
autorun:
  by:     rollout-bot, builder
  values: HOST in (host-a, host-b); TAG matches /v[0-9]+[.][0-9]+[.][0-9]+/; REASON any
  limit:  3 per 1d
  go:     none
  term:   12h
```

- `by:` (required) — the bot roles that may ask for a run; a role is the bot `<prefix>-<role>` of the playbook's owner in the chat; a role with no bot cannot be an actor or ask for a run.
- `values:` — every value the concept uses, each bounded by `NAME in (a, b)`, `NAME matches /regex/` or `NAME any`; the alphabet is `[A-Za-z0-9._:/@,=+-]` (a space only in an explicit `in` list), a bounded literal in `when:` must lie inside the bound.
- `limit:` (required) — `<N> per <m|h|d>` or `none`; the plugin counts runs that took place (go given or `go: none`), the local tool counts runs journaled as started; `limit: none` lets every run and draft through.
- `go: none` — a run a listed role asks under the standing agreement begins at once without a go card (a person's Start still gets its go card); any other value is refused (`autorun go: must be none — leave the line out for the go card`).
- `term: <duration>` — the longest term of the standing agreement, at most `7d`; when the ladder has at least two options the card asks with the shorter steps (`30m, 1h, 2h, 4h, 8h, 12h, 1d, 2d, 3d, 7d`) and the full term last, else (for example `term: 20m`) it is a confirmation card naming the term.

A concept may also carry a `start:` block naming the conditions on which a run starts on its own: one or more `on:` lines (one line of prose each, 1 to 200 characters), `for:` (how long the condition must hold before a run starts), `within:` (how old an observation may be) and `repeat:` (how long no other run starts on its own after one), each a duration from `1m` to `7d`.
A `start:` block needs an `autorun:` block, belongs in the concept file itself (not in an include) and is read and checked by `aipb playbook check` too (lines `on:`, `for:`, `within:`, `repeat:`); the start condition itself is checked only by the plugin when a role asks for a run (`--on <n> --since <dur> --seen <dur>`), and the local `/playbook autorun` refuses such a concept.
A concept may carry `tags:` (above); a grant selects a set of playbooks by folder, tag or names.

The local verb `/playbook autorun <concept> [off]` is the person's agreement to run a concept on its own, from their own prompt; only an interactive session without a role may type it (refused from `--agent`, `--bg`, `-p` or a background session).
A concept shared to the plugin needs a standing agreement kept by the plugin: `aipb playbook autorun-ask <name>` orders the card in the playbook's thread (the plugin's bot orders and checks it; `… off` orders the withdraw card), see "The person's agreement".
A grant covers many playbooks: a role's own bot runs `aipb playbook grant-ask --role <role> (--tag <t> | --folder <glob> | --name a,b,c) --term <dur> --thread <post>` (or `--off <id> --thread <post>` for the withdraw card); `aipb playbook grants [--role <role>]` lists the grants.
The set is a snapshot of the latest digests at the time the card is ordered: an edit of a playbook of the set withdraws the grant for good, and a playbook that appears later is not covered.

### Before publishing: the author's checks

Run `aipb playbook check <name>` until it is clean (exit 0).
`check` refuses, listing every problem:

- no title (`no title: the first heading must be '# Playbook: <title>'`), no `Goal:`, no step table or `playbook` block, a mixed text with both old and new title lines or fences;
- a repeated step number or id, an id not `nnnn-name`, a bare step name in a text, an `after:` naming no step or making a cycle;
- a step with no actor, an unknown actor (not a session or role ai-most knows and not a person of `playbook.people`), an unknown curator, a person among several performers, or an empty element in a list of performers;
- an `If not` / `else` not of the allowed forms, an `else run` to a step that is not a recovery, a recovery never run, `else rollback` after a `noreturn`;
- an `ensure` / `Done when` that cannot be checked;
- a missing or bad `say:` (a command, a step name, a mark, too long), a table Step cell that reads as a command or is over 200 characters;
- a bad header (`Go:`, `Night:`, `Go within:`, `Agree within:`, `Lock:`, `tags:`, `Channel:` outside `playbook.channels`), a bad `Actors:` mode, an `Approvers:` name not in `playbook.people` (for a playbook that is not shared);
- `Bounds:` errors, an unbounded `Approvers: ${…}`, an unexpanded placeholder, a value the concept does not use, a value outside its bound, a bad `when:`, a missing or included include, a `# include:` inside an include;
- for a concept with `autorun:` (or `start:`): block errors, a value not bounded by `values:`, a value outside it, a value in a place where it may not stand (`who`, `after`, `within`, `else`, `when`, an `if`/`while` condition, other table cells, the title, outside the table or block), the concept not named `playbook.md` in its own folder.

`check` warns, without refusing: a step with no `within:` (the plugin's watchdog asks about it after `StepStaleAfter`, 24 h by default), a pre-D45 `# Plan:` title line (a new version, rename it), an old-style concept name that owns no folder, and actors that ai-most cannot wake when closed (shown before the agreement).
`aipb playbook check` asks ai-most (`aimost inbox known <role>… --json`) once for all the actors and the curator: an actor with no inbox and no registry entry fails as an unknown actor; a name ai-most refuses as a role name fails too; a person of `playbook.people` is not asked about; an actor that exists but is not woken when closed passes with one warning per actor, carrying ai-most's own text; where ai-most cannot tell (no such subcommand or an error), one warning line says so and the check does not fail.
A template skips the unexpanded-placeholder errors and prints its placeholders (`template: every run brings values for …`) so a run knows what to give.
`aipb playbook show <name> --full` prints the whole expanded playbook with the README above it and the files with their sha256 below; `aipb playbook show <name> --card [<step>]` prints the posts of the thread, the card (JSON) and the card's check, exactly what the local `ask` would send, and exits 1 when the check fails.
Before a step that runs a script, the actor runs `aipb playbook verify <name>` — read-only, one line per file, exit 0 only while the files on disk match the agreement.

### Where a run goes, and `--local`

Runs live in the plugin by default: the template is shared once (`aipb playbook new <name> --concept <file>`, then `aipb playbook share <name>`) and every run brings its own values (`aipb playbook run <name> NAME=value … --thread <post>`, or a person's Start on its page).
A run folder on a machine (`aipb playbook case`, `new --run`) is the fallback for a playbook never shared or a plugin that cannot be reached.
For a shared playbook — or a concept equal to a shared one — a local run needs `--local "<why>"` of at least 10 characters; the reason is the first line of the run's journal and is told in the playbook's thread; without `--local` the tool refuses and points to `aipb playbook run` or the page.
With an `autorun:` concept `--local` is the person's agreement path: no standing agreement is used, no `--on`/`--since`/`--seen` is accepted.
A template (a concept with a placeholder and no values) is never run, agreed or handed out by name on a machine: `start`, `done`, `fail`, `decide`, `take`, `stop`, `wait`, `skip`, `pause`, `ask <name> <step>` and `/playbook agree` refuse it and point to `aipb playbook run`; `check` lists its placeholders.
A name of the shape `run-` and twelve hex digits cannot be made as a local playbook (`new` refuses it with exit 2): that shape is a plugin run id.

### A new version, and the fate of marks

In a **flexible** playbook (`Mode: flexible`) the digest binds the contract: the `concept` or `plan` text and every `include:` take the **contract sha** `sha256("flexible v1\n" + masked(text))` instead of the sha256 of the bytes, where `masked(text)` cuts each `say:` line right after the keyword (indent and `say:` kept) and removes each `note` block with its line breaks, leaving every other byte as written; values, README and the other files keep the same hashing and order as digest v2. An edit of a `say:` or a `note` in the concept or an include therefore publishes a new version with the **same digest** — an allowed edit: no consent card is ordered, a standing agreement and a grant stay, a run under way stays on its version with its marks and mandate as they were, and no term, window, round or go clock is reset; a run started later takes the newest version.
The agreement record stands by digest and covers every version of the playbook with that digest; the plugin says one line in the playbook's thread that version N was published with the same contract.
Every other edit — the goal, `who:`, `after:`, the windows, `require`, `do`, `ensure`, `else`, `if`/loop conditions, a value, the README, a file, an include outside its `say:`/`note` — changes the digest and takes the path below; the tool never guesses two texts equivalent.
A run under way whose playbook has a newer version with the same contract points to its fresh explanations: `aipb playbook show <run-id>` prints `explanations: version <N> has the same contract; say and note differ — aipb playbook show <run-id> --explanations`; `--explanations` prints the diff of the `say` and `note` fields and says the object, operations and criteria are unchanged, while the run's steps, commands and proofs stay those of its version.
A generator that builds a child playbook from a parent writes the parent's contract identifier into the child's `do`: `aipb playbook contract --concept <file> [--values <file>]` prints it (the digest the agreement of the parent is of; `--json` gives `contract`, `mode` and `digest`), and the manifest keeps the parent's full text sha256 for audit.
An allowed edit of the parent's `say:` or `note` leaves the identifier unchanged, so a rebuild writes the child's text and digest the same; an edit of the parent's `do` (any contract part) changes the identifier, the child's `do` and its contract.
Digest v2 names the concept and the values by their path from the repository root, so compute the identifier at the path the playbook will have: the same text in a fresh temporary directory gets another identifier.

Any edit of the agreed content withdraws the agreement: `show` prints `not agreed: … changed after the agreement of <time>` (for a concept plus values it names the file that changed: the concept, an include, the values or the README), every `start` is refused, and the person agrees again (`aipb playbook ask <name>`, or the terminal fallback after `show --full`).
For a local concept with values, an edit of the concept withdraws the agreement of every run built on it; an edit of the values withdraws only the values part and the concept part stands.
When a playbook is agreed again, a mark stays only on a step whose fingerprint `sfp` is the same (the parsed step without `say:`, line number included; in a flexible playbook without `say:`, `note` and its line number); an edited step falls back to waiting and its mark is dropped; a step whose `say:` changed keeps its mark, and so does an untouched step, unless an edit above it moved its line number in a strict playbook.
In a flexible playbook a mark is carried only when its step's `sfp`, every step in its transitive `after` closure, the values it reads (`who`, `after`, `within`, `not-before`, `not-after`, `require`, `do`, `ensure`, `else`: each `${NAME}` they use, and the value names a `when:` condition reads, resolve to the same string under the old and the new values) and the files its resolved text — `do`, `ensure`, `require` or `else` after the values are put in, so a file name may arrive through a value — names by path or base name (same bytes and executable bit; whole token, a trailing dot or dash being punctuation) are unchanged between the two versions; a changed value, file or ancestor step drops that step and everything that follows it by `after` (the drops are transitive), the independent marks stay, and nothing is re-recorded — a step returns to waiting and its proof is checked again.
No mark crosses a `strict`↔`flexible` switch.
When a flexible playbook's plan is posted to the thread, every step is shown in two parts with labels the tool makes: `Agreed (object, operations, criteria)` (`who`, `after`, the windows, `require`, `do`, `ensure`, `else`, the variants, the condition and loop of an `if`/`while`) and `Explanations (may change without a new agreement)` (`say` and `note`); a line of a `say:` or a `note` is indented and escaped under its label, so it cannot pose as the agreed part, and the agreement card carries the mode-and-allowance line.
A strict playbook's post is unchanged byte for byte.
A flexible playbook's allowed edit is not a re-agreement: the agreement stands, no card is asked and the marks stay; an edit of its contract is the ordinary path — the old agreement ends, a standing agreement and a grant are withdrawn, and a running run gets the re-agreement card.
`aipb playbook relocate <name> (--run <dir> | --concept <f> --values <f>) [--dry-run]` re-points a local registration when the files moved: only to files that are what the agreement holds — with the same digest only the registration changes and the journal is untouched; when the digest differs only by the repository-relative paths of the files and by the `# concept:` line of `values.env`, a carry-over record in the journal moves the agreement and the marks stay; anything else is refused naming the file; a shared playbook is the server's agreement and needs `share` again and a fresh agreement.
`aipb playbook set-value` changes values in place: the approver that stood agrees the new values; a started step using a changed value must be stopped first.

For a shared playbook a new version comes from a new share (`aipb playbook share <name>` after editing the concept and its files) or from a merge in the git source (a merge that changes none of a playbook's files makes nothing; a commit that renames `plan.md` to `playbook.md` is a new version).
A new version of another digest ends the agreement of the old one.
A run already under way keeps its version unless the steps it touched can move: when every step the run touched — each step with a mark line in its journal and the step in hand — has a step with the same id in the latest version (changed text is allowed; the plugin's bot posts what changed in them into the run's thread), the plugin orders a **re-agreement card** in the run's thread:
- ✅ moves the run to the new version in one step: marks of steps with the same fingerprint stay, a changed touched step returns to waiting and is done again, a touched step whose line number moved by an edit above it has a new fingerprint and loses its mark too, the go of a `Confirm` step is not carried and it asks its go again, the run's go and its `Lock` stay;
- ❌ or a lapsed card leaves the run on its version; its marks are refused with `agreement-ended`, and while the newer version stays latest the next mark orders a fresh card again; if the person keeps declining, the run stays on its version and the way forward is a new run or a new version;
- a touched step whose id is gone from the newer version, or a playbook that cannot be read, gives no card — the run stays on its version; the way out is a new run or a new version.
A run that began without a go card (a `go: none` run of a role under a standing agreement or a grant) can be moved to the new version only when it has a current right of the new digest: the active standing agreement of the playbook at the new digest, else an active grant of the run's role covering the playbook at the new digest.
Without such a right no re-agreement card is ordered, the run stays on its version and its next mark stands with `409 agreement-ended` naming the right to give (a new standing agreement or a new grant of the new digest); the press then re-binds the run's `standing_id` or `grant_id` to that right and the `reagreed` record names the version and the right.
A run with a go card needs no right: its re-agreement moves it with its go and its `Lock` kept.
When a mark is refused because the agreement ended and a card is open, the refusal names it: `the agreement of version N ended … a card to agree version N+1 for this run is in its thread — press it, then repeat the mark`; wait for the person's press, then repeat the same command.
An expiry or withdrawal of the run's own digest keeps the ordinary `agreement-ended` refusal; a run without a go card whose playbook has a newer version and no current right of that digest gets no card and its refusal ends by naming the right to give (a new standing agreement or a new grant of the new digest).

**After one re-agreement the run stays on the version it moved to**: a later version is not offered to that run again (`offerReagree` returns no card when the run was already re-agreed to its current version's digest, and its marks pass under that digest), so a run that was re-agreed once does not follow further versions — the new version applies to new runs; end the run and start a new one, or go on under the version the run has.
A run with `go: none` under a standing agreement (or a grant) follows the same rule, with one difference to know: its [mandate](glossary.md#mandate) comes from the current standing agreement (or grant) of its version's digest **whose id is the run's `standing_id` (or `grant_id`)**; with no current agreement in force the answer is `ok: false` with its reason (`the run has no current standing agreement of <name>`, `… has expired (term …)` or `… was withdrawn`), and with another agreement in force it says `the run was begun under standing agreement #N; the standing agreement in force is #M`; its marks pass again as soon as a current standing agreement of the same digest stands.
An edit of a concept, an include or a file withdraws a standing agreement (and a grant) at once; a run under it keeps standing at its next mark with `409 agreement-ended` until the right is given again, and a new standing agreement does not change a run's `standing_id`.

### A draft: the frame is agreed once, the steps are revisions

A block playbook may carry `Mode: draft`.
The person agrees not a fixed list of steps but a **frame**; the author then writes and edits the steps inside it, and each step is recorded as a **revision** in the run with no card or press of its own.

```
# Playbook: check the host
Goal: the host answers its name
Mode: draft
Author: builder
Performers: builder, devops
Allow probe: bin/dedic-ssh 19511041 hostname -s
Order: probe
Require: the host is reachable
Must: the output names host-a 200
Attempts: 3
```

- `Author:` — the one role or person who writes the step revisions (`aipb playbook step` and `aipb playbook start` with the step text).
- `Performers:` — who may run the steps; every step's `who:` is one of these.
- `Allow <name>: <words>` — one or more named operations, one per line.
  A pattern is exact words with single spaces; `*` stands for exactly one whole word and only at word 4 or later, never part of a word, the program, the target, the subcommand or the value of an option (`-s`, `-p` and the like stay literal).
  A `*` word may only be a concrete value of the concept's values file or a literal word of the same pattern; a subcommand, target or profile written as a literal is therefore never replaced by another, and an extra option or a stray program (`ssh`, `qm`, `bin/dedic-bootstrap`) matches no pattern and is refused.
  A command matching two `Allow` names is ambiguous and refused.
- `Order:` (optional) — an `Allow` later in the order may be used only after the operations before it were proved done: the `done` marks of completed steps' current revisions, by the `do` command of their step; a command in `require`, `ensure` or `else` is a check and does not count.
- `Once:` — the `Allow` names that are one-time in the whole draft run; a name not listed stays repeatable.
  Before running a one-time command the actor asks the mandate for its plain check (the check reads the bounds and spends no permit) and, right before the command, asks again with `reserve=1`: a granted reserve is the one authorization to run that command and is never retried.
  An `ok` reserve always means a permit was recorded and names the one-time operation; a reserve of a repeatable operation (also when a racing revision made it repeatable) is refused and records nothing.
  The run's journal gets a `permit` record (the operation, step, revision, role and time).
  The step's latest outcome settles the permit: any `done` closes the operation for good; a latest `fail` or `wait` whose reason or proof says the bounded phrase `not run` (the command did not take place; `not running` and `not runnable` do not count) frees it for a new reserve within `Attempts:`, and a later such fail or wait settles what an earlier unknown wait left open; any other latest outcome leaves the result unknown, so the actor reconciles first (checks the object's state with a `Require:` condition or a read-only step) and records `done`, `fail` or `wait` before another reserve — a retry after a lost reply is refused naming the holder; with no outcome yet the permit blocks.
  The ai-most hook treats a non-string `once` in a covered answer as malformed and abstains; a granted reserve must name the same one-time operation as the check, else the hook abstains.
  An older plugin never writes `once` (version skew): its covered answer is taken as a plain command and no reserve is asked.
  A step's revision uses at most one one-time operation (two distinct `Once` names in one revision are refused); two commands of the same `Once` name count as one.
  The plugin enforces this on `GET /api/v1/mandate`; the local tool has no mandate route and keeps no permits.
- `Require:` and `Attempts:` — mandatory conditions printed at every start, and the limit of attempts for the whole draft: each `start` of any step is one attempt, a new step id does not reset it, repeated commands inside one attempt are not new attempts, and a renewal of the right does not reset it either.
  `Require:` is optional and may repeat: every line is printed at each start, and a step with no own `require` may wait when the frame has one.
- `Must:` (one or more lines) — the acceptance criteria of the draft, each checkable as a step's `ensure`; a frame edit adding, removing or weakening one needs the person's decision again.
- `variant` is not used in a draft; write one step per way.

A step's **operations** are every backticked span in `do`, `require`, `ensure`, `else` and the text fields of `if_not` (`text`, `do`, `require`, `ensure`) except a lone URL or a lone integer: prose outside backticks is an instruction to the actor and matches no `Allow` pattern.
The check fails closed: a shell assignment, a quoted command or a substitution in backticks is an operation and matches no pattern unless allowed word for word; write such examples in prose outside backticks.

The frame digest is `sha256("draft v1\n" + the concept text with every line inside the ```playbook block dropped)`; an `include:` entry is hashed the same way (its text with its block lines dropped), and the concept's values, README and files are digested as usual.
A **step edit** changes no frame digest — the author's file may be edited and published as an allowed edit (a git agreement press accepts an earlier version of the same frame, and the thread note says only step revisions changed); a **frame edit** (anything outside the block: a header, the goal, prose, a value, a file, `Allow`, `Order`, `Require`, `Must`, `Attempts`) is a contract edit: the agreement ends, a standing agreement and a grant are withdrawn, and a running run is offered the re-agreement card.
A mark of an older frame is carried only when the values its template reads (the revision text is already expanded; the template is the spliced concept before expansion) and the files its text names are unchanged between the old and the new frame; a changed value or file drops that step and its transitive `after` dependents, every earlier digest is compared with its own old version, and a missing old copy or old version drops every mark of that digest.
A relative include of the old concept (such as `../shared/steps.md`) is resolved by the paths the old agreement recorded, as the normal build resolves it, not by its spelling alone, so its steps stay in the old template and their marks survive an unrelated frame edit.
Switching a playbook between strict, flexible and draft is also a new digest.

The two starts:
- the **author's start with the text**: a session of `Author:` runs `aipb playbook start <name|run-id> <step>`; the CLI reads the step from the author's local draft file and sends its text with the start; the plugin checks the text against the frame (bounds below), records it as revision `rev` (1, then +1 for each changed text) when the step has no revision or its text changed, and starts that revision in one transition; a repeat of the same text records nothing.
  `aipb playbook step <name|run-id> <step>` records or changes a revision without starting;
- a **performer's start of the fixed revision**: a session of a `Performers:` name runs `aipb playbook start <name|run-id> <step> --rev <n>`; it sends no text, and any text sent with `--rev` is refused.
  Without `--rev` the latest revision of the step is taken (there must be one; the rule is the same for a performer and for an author who wants a fixed start).
  `--rev` naming an older revision is refused `the step is at revision <N>; rev <M> is not current`; the author records the new revision first.
  Only the author records a revision or starts with text (`the author of the draft is <name>`).
  For a Confirm step the author's CLI records the candidate revision first (through the `step` route), so the go card binds that revision: a fresh press starts the changed revision, while a go of an earlier revision is not used and the CLI asks for a new card; the candidate revision stays recorded if the go is declined (no go and no start), whereas the local path leaves no new revision when the person declines.
  If the go is accepted and the start is then refused by a guard (for example a `not_before` window), the go stays bound to the unchanged revision and a later start may use it without a new card — intended, because the person gave the go for that exact revision of that frame and every guard is checked again at the later start; a changed revision or frame makes the go inapplicable.

A revision is refused while the step has an open attempt (`the step is in its attempt <N>; close it with fail or wait`), and so is the author's start with changed text at that time.
Every revision is checked against the frame: `who:` within `Performers`; it is a step (not `if`/`while`) with no `variants`; every operation matches one `Allow`; `Order:` holds; the attempt limit is not spent; `ensure` is checkable.
A revision text from a client has the parsed step shape: `after` a list of strings; `who`, `do`, `ensure`, `done`, `require`, `num`, `group`, `not_before`, `not_after`, `within`, `say`, `note` strings; `confirm` yes or no or empty; `kind` step; `if_not` an object with `kind`, `text`, `run`, `do`, `require`, `ensure` strings and `n` a whole number; a malformed field is refused, never dropped silently.
The same checks run for every start — the author's with changed or unchanged text, `aipb playbook step`, and a fixed revision — with the person's go checked for the candidate revision and the full start guard checked before the start is written: a start refused by a check writes no start and consumes no go, and a same-text start is refused when `Order:` no longer holds or the attempts are spent.
A Confirm step's CLI records the candidate revision before asking the go, so a declined go leaves that revision recorded without a go or a start; the local path stays stricter and leaves no new revision when the person declines.
A refusal names the operation or the rule (`the operation «ssh …» is not an allowed operation of the frame`).
There is no publication per step: an edit of the file and its start record the revision by the ordinary mark path — no agreement card, no share.

The **mandate** for a draft work command (what ai-most's confirm guard reads before it demands a card) covers the command only when the role's step in hand is that step, the right is current, the command is of the current revision's `do` and matches exactly one `Allow` pattern, and the frame's `Order:` holds for that matched name against the live evidence: an earlier name is proved only by the `done` marks of completed steps' current revisions whose `do` operation matches it; a step re-opened by a new revision drops its proof, and a later operation is refused again until the earlier one is done again.
A command written only in a `note` or a `say:` is never covered, and a command of the `do` outside `Allow` is refused naming the bound.
A refusal says why, naming the step and the rule (`the command is not of step <step> of run <run>: …`; the order refusal names the order and the earlier `Allow` name: `the operation «…» comes after Allow <name> in the frame's Order: … — no completed step has proved … done`); the covered `why` names the revision's step (`step's command`).

The **completion record** is explicit and needs evidence for every `Must:` line: `aipb playbook draft finish <name|run-id> --must <n>=<evidence> …`, numbered from 1 over the frame's `Must:` lines (the same kinds a step's `ensure` takes).
One transition records the evidence, the actor and the time, with no card and no press of the person; it is refused naming the criterion that lacks evidence and records nothing, and refused while any step is in an open attempt (`start` not yet closed by `done`, `fail` or `wait`).
A criterion is not held to the 200-character short-field bound (frame `Must:` lines have no such limit): each criterion may be up to 3997 characters (`maxRunLong - 3`: the proof adds `": "` and at least one character of evidence) and each evidence up to 4000, and the joined proof (`criterion: evidence` parts joined by `; `) must fit 4000 characters, the proof bound of every run event; a proof over it is refused `the finish proof is too long: the «criterion: evidence» parts joined by «; » must fit 4000 characters`.
An empty criterion, a control character or a criterion/evidence over its own bound names its rule in the refusal.
A cancelled run, a run before its go (`requested`, `queued`, `lapsed`, `declined`) and a stopped run are refused (`the run was cancelled: it takes no more marks`, `the run has not started (it is <phase>): no step is marked before its go`, `the run is final (stopped): it takes no more marks`), in the plugin and, for stopped, in the local tool; the fold status `done` from every step done still takes the completion record.
The run is then finished: its page and `show` read the completion record and its history stays.
The plugin route is `POST /api/v1/runs/{run}/finish`; a local draft keeps the `finish` record in its journal.

The **export** writes the draft as an ordinary concept folder to be checked and published separately: `aipb playbook draft export <name|run-id> <dir> [--mode strict|flexible] [--inline-values]` writes `<dir>/playbook.md` with the ordinary headers (title, goal, approvers, curator, channel, actors, go, windows, lock, night, tags), a `Mode:` chosen at export (default `strict`, or `flexible` when any step has a `note`; `--mode strict` with a `note` is refused), and the run's current revisions as the steps in id order, with the draft frame headers (`Author`, `Performers`, `Allow`, `Order`, `Once`, `Require`, `Must`, `Attempts`) left out; every `Must:` criterion is carried into the last step's `ensure`, after its own with `; `, so it is checked rather than prose.
It writes `<dir>/values.env` unless `--inline-values` expands the values into `playbook.md` alone; the folder passes `aipb playbook check`.
A plugin run reads the version's raw concept, its values defaults and includes, and overlays the run's values: the raw concept keeps its placeholders and `values.env` gets the combined needed values (a run override wins), or `--inline-values` expands them with `${PLAN}` as the playbook's name; an include or a built answer has no placeholders left.
An include branch fetches and splices the includes first and refuses a placeholder with no value (`the export does not pass check: unexpanded ${<NAME>} — no such value`).
An export never writes a secret value, plugin and local alike: a needed value whose name matches the secret-name rule with a non-empty, non-placeholder value is refused naming the key (`the value of secret <NAME> is not exported: a draft export cannot write a secret value — keep the placeholder ${<NAME>} and fill the secret after export`; when the server masks the run's value: `the value of secret <NAME> is masked by the server: a draft export cannot write it — keep the placeholder ${<NAME>} and fill the secret after export`) and nothing is written; an empty or placeholder secret value is allowed.
The export is a file operation only: it closes nothing, changes no record of the draft run, works with open steps, and carries no agreement, grant or mark to the new playbook — publishing it is a separate `new` and `share` with its own agreement.
A run id reads its version text and revision events read-only through the plugin API; a draft with no revisions is refused.

A revision is immutable; a later edit is a new revision of the same step and a changed revision re-opens the step and the steps that depend on it (its transitive `after` closure — their marks are dropped and proved again; independent marks stay).
Every mark carries the revision it was made under (`rev` and `fp`); old revisions and their marks stay in the journal.

The right is the ordinary one — a go card, a standing agreement or a grant — keyed on the frame digest (for a concept with values that includes the values, README and files).
A standing agreement or grant of a draft lists its frame digest, so a step revision keeps it; a frame edit withdraws it as a contract edit does.
When the right ends by its term or withdrawal, marks are refused naming the right to renew and the history stays; the author may keep editing the local file, and a revision sent before the renewal is refused.
A new standing agreement or grant of the same frame digest re-binds the same run at its next accepted mark (the run's `standing_id` or `grant_id` becomes the new right's id), with the same steps, marks and the same attempt count.
The card of a draft says in words that it is a draft and shows the frame (author, performers, allowed operations with their parameters, `Once`, `Require`, `Must`, `Order`, `Attempts`); when the frame has `Once:`, the card also states the one-time operations and the rule in short (the check spends no permit, the reserve is taken on launch, and an unknown result blocks a repeat until it is reconciled), packed into at most four lines of at most 200 characters per frame; the whole card stays within ai-most's seven steps including the flexible lines, and the playbook's name before a frame's first line counts in the 200 characters.
When several frames share the budget the longest are cut first, each frame keeps at least one line and the rest end with an ellipsis; the ask card keeps the same four-line frame budget and the full frame is on the playbook's and the run's page.
Card-command characters are cleared on both sides alike (`&&` becomes `and then`, `$(` becomes `$ (`, a backtick around a step's code name such as `0100-check` is kept and any other backtick becomes the apostrophe, `;` a comma, `|` a slash), a value starting like a command is prefixed `Task: `, and option-looking words appear with a non-breaking hyphen so they do not read as commands; a cut ends at a word and never inside a link or a code span.

## The person's agreement

The person agrees to the exact content, recorded as its digest: the tool's digest over the agreed parts (a plain playbook is one `plan.md` entry; a concept with values covers the concept, its includes, the values, the README and the other agreed files with their repository-relative paths, script bytes and executable bit); `aipb playbook show` and `render` print it (the first 12 hex digits are what `/playbook agree … digest <12 hex>` names), and for a shared playbook the server's digest of the version is used.
A session can neither write an agreement for the person nor make an edited playbook count as agreed.

### The plugin path (the ordinary way)

1. The author shares the playbook: `aipb playbook share <name>` sends the expanded text, its parsed structure and every agreed file to the plugin and prints the playbook's page `…/plug/ai-playbooks/<name>`.
   A playbook read from git (the plugin setting `SourceKind`/`SourceRepo`/`SourceToken`) gets its versions from merges; `share` of a git playbook is refused, and a name from git belongs to the repository.
2. The person agrees on a card in the playbook's thread: `aipb playbook ask <name>` posts the playbook as markdown, then the short agreement card addressed to the approvers.
   The press is checked on the server (by the press record) and recorded; the card lives `Agree within:` (else `CardTTLHours`, 2 hours); a ❌ declines.
3. A run is asked for:
   - by a person's **Start** on the playbook's page, with values for a template or a concept with placeholders (the page asks for the places that hold placeholders); a person's Start with values always gets a go card, whatever `Go:` says; a run of a template needs all its values;
   - by a role's bot (a concept with an `autorun:` block that lists the role): `aipb playbook run <name> [NAME=value …] [--values-json <file>|-] --thread <id|link>` (arguments win over the JSON; a value of a secret name is refused; nothing is written on the machine), or `aipb playbook new --run <dir> --thread <id|link>` for a run folder of a shared concept (the folder holds only `values.env` for an autorun run).
     A bot asks only through an `autorun:` block; a template without one takes its values from a person's Start on the page.
     The starter names the thread (`--thread` is the id of a post the thread starts at, or the chat's link to it; a reply post names its root); the plugin's bot must be a member of that thread's channel; without a thread no run is made, and the plugin never opens a thread by itself.
     The bot posts `▶ Run … asked for by …` into that thread.
4. The plugin checks who asks (an approver for Start; a bot of a role listed in `by:` for autorun, inside the bounds, the limit and the start conditions), makes the run in `requested`, and opens the **go card** in the run's thread (unless `Go: none` or `autorun go: none` for a role's request).
5. An approver (and, when the server setting `Confirmers` names people, a person on that list too — the press counts only for a login on both lists) presses ✅ on the go card: the first ✅ starts the run and names its first actor (a bot plainly, a person as a mention); a ❌ that came first declines it; a card of a version no longer in force is closed as stale.
   The go card lives `Go within:` (else the plugin setting `GoWithin`, 30 minutes); an unpressed card lapses the run.
   By default a request that comes in the plugin's quiet hours (`QuietFrom`, `QuietTo`, `QuietZone`) waits with its go card until the morning; `Night: go` lets it be asked at night.
   A `Lock:` queues the run behind another run with the same lock, in the order of the presses (a `Go: none` run too), until the lock is free and its agreement is still current.
   The go card names every value of the request (secrets as `(secret)`) and what the values do (steps that run, steps left out).
6. A **standing agreement** of a shared concept is given on a card in the playbook's thread: `aipb playbook autorun-ask <name>` orders it through the plugin's bot (`… off` orders the withdraw card).
   The card is a confirmation card, or — when the `autorun:` block has `term:` and the ladder gives at least two options — an ask card offering the shorter steps of the term ladder and the full term last (recommended); with a single option (for example `term: 20m`) it is a confirmation card naming the term.
   It is pressed by an approver of the version who is also a confirmer (while `Confirmers` is empty, by an approver).
   Giving it orders no withdraw card; the plugin posts in the thread the roles of `by:` by the plain login of their bots (no mention) and what they may do now.
   A withdraw card is ordered only on request: `aipb playbook autorun-ask <name> off` or "Request withdraw" on the agreement's page `/plug/ai-playbooks/permission/<id>`; it is an ask card with `keep the agreement` first and recommended and `withdraw the agreement now` second, pressed by any confirmer when `Confirmers` is set and by an approver when it is empty, and lives what is left of the term or a week.
   The agreement's term ends by itself (`expired`); a withdrawal or expiry refuses the run's marks with `409 agreement-ended` naming the reason; a person gives the same digest again on a new card.
7. A **grant** is given on a card ordered by the role's own bot in a thread: `aipb playbook grant-ask --role <role> (--tag <t> | --folder <glob> | --name a,b,c) --term <dur> --thread <post>` (or `--off <id> --thread <post>` for the withdraw card); the card goes to the Confirmers who are approvers of every playbook in the snapshot (nobody is 409, and with `Confirmers` empty there is no confirmer and no grant card at all), a withdraw card to every Confirmer (pressed by any confirmer); the set is the snapshot of the latest digests; an edit of a playbook of the set withdraws the grant for good; the consent card (ask or confirmation, any term) marks each flexible playbook of the set — flexible and says that an allowed edit (explanations, and a variant choice when variants exist) keeps the grant, that an edit of a flexible playbook's contract withdraws the grant for the whole set, and that a strict playbook withdraws it at any edit (the withdraw card marks a flexible playbook the same on both stores); a strict-only grant card is as before; the grant has its page `/plug/ai-playbooks/grant/<id>`; `aipb playbook grants [--role <role>]` lists them; a run under a grant carries `grant_id` and takes its `go: none` mandate from the grant.
8. On the playbook's page and the run's page a person who may order a card finds "Request cancel…" (on a run) and "Request archive" / "Request restore" (on a playbook): the page only orders the card, the plugin's bot draws it, and the press is the act.
   `aipb playbook cancel <run-id> --why "<…>"` and `aipb playbook archive <name> [off]` do the same from the command line: they order the card in the run's thread or the playbook's thread and wait for the person's press; nothing changes until the press.
   Before it waits, the command prints where the card is (the link of the thread, or the thread's id when the chat tells no site), the candidate pressers it knows — the approvers from the agreement and the person a name belongs to (or, for a cancel, the person who asked for the run) — as `@alice or @carol may press it`, and how long it lives (`2h` by default — the agreement card's life).
   These are candidates: when the server setting `Confirmers` names people, the plugin accepts only a presser on that list too, so the final word on who may press is the plugin's.
   When ai-most refuses a card's addressees because some of them may not press it here, the tool asks once more with only those who may press it and names the dropped addressees on stderr; when none or all of the asked may press, the refusal stands.
   When no approver is set (for example a playbook from git with no `Approvers:` line, with no person the name belongs to), it prints `no approver is set: the card cannot be pressed until one is` and never names the plugin's bot; the card is still ordered with no addressees.
   `aipb playbook archive <name1> <name2> … [off]` archives (or brings back) 2 to 30 playbooks on **one card** with one command line per name: one press by a person who may press it for every one of them changes all of them or none in one store step, and a name already in that state is skipped and named (if every name is skipped, no card is ordered).
   The card goes to the candidates who may press it for every name (the approvers and the person a name belongs to, for each name); when every name has a candidate but no one is a candidate for all of them, the command refuses naming the first name that fails and orders no card; a name with no approver at all leaves the card ordered with no addressees and the `no approver is set` line above.
   A press made before the last change of the archive state of any name that would change changes nothing (the card is of a state that is gone).
   In a list the last word, when it is `on` or `off`, is the state: `archive old-two on off` brings back a playbook named `on` and `old-two`, `archive on old-two` archives a playbook named `on` and `old-two`; `archive old-two on on` archives `old-two` and a playbook named `on`.
   For one name only `archive <name> [off]` is accepted (`archive <name> on` is a usage error).
   A run still `requested` (waiting for its go) is withdrawn on `aipb playbook cancel` by the bot that asked for it, with no person's card, if the server takes the withdraw (`POST /api/v1/runs/{run}/withdraw`); otherwise the person's card is ordered.
9. A local card ends with the link to the concept file at the last commit that changed it (when the file is committed with no change); a plugin card carries the link to the playbook's page or the run's page.

### The machine path (a run folder, or the terminal fallback)

1. The author writes a run folder (`aipb playbook case <dir> --concept <file> …`, then `aipb playbook new --run <dir>`) or a plain playbook (`aipb playbook new <name>` / `--from <file>`).
2. `aipb playbook ask <name>` posts the playbook into the playbook's thread as markdown (title, goal, values of the run, then every step with who does it, what it does, "done when" and "if not"), then the short agreement card, and waits for the press; the press of an approver agrees, anyone else's agrees nothing.
   A local card carries no command block: `aipb` checks the press on this machine from the login ai-most reports (`--json`); with ai-most unable to say who pressed and the playbook naming more than one approver, or other people besides the one approver in `playbook.people`, the agreement is refused (with one approver and no other people in `playbook.people` besides that approver, an unknown presser is accepted as that approver).
   If a post does not reach the thread, no card is sent.
   The post is the playbook as a person reads it: a value whose name holds `TOKEN`, `KEY`, `SECRET` or `PASS` shows as `(secret)` wherever it was put into a step; markdown marks are escaped; an `@` gets a zero-width space so nobody is mentioned; a field of several lines is a fenced block; a long playbook goes in several posts split at step boundaries and is never cut.
   The last line of the last post and of the card is the link to the concept file at a commit in the git host's web UI, when the file is committed with no change and the other files are tracked and unchanged (otherwise no link).
3. The terminal fallback, for an emergency when the chat is unavailable: the person types `/playbook agree <name>` (or `/ai-playbooks:playbook agree <name>`) in their own prompt **after** `aipb playbook show <name> --full` was shown (or with `digest <12 hex>` of what `show` printed); the plugin's hook (`aipb hook prompt`) applies it from the person's own prompt, and the skill relays the line (`⚙️ /playbook agree: …`) and does nothing else.
   A playbook never shown in full and given no digest is refused; a wrong digest or a changed text is refused as changed since read; a message of another session is never a command.
   The hook records who, how (`terminal`), when and the digest in the journal; the terminal's login is `playbook.owner` (or the one person of `playbook.people`); when a playbook names approvers and the login is not known, the refusal names `playbook.owner` and the file to set it in.
4. A Confirm step's go at its start (the step still waiting): the person types `/playbook agree <name> <step>`; a `take` of a running `Confirm` step asks a new go card in chat and has no terminal fallback; a person's step: `/playbook agree <name> <step>` gives the ok (or the person presses the chat card `aipb playbook ask <name> <step>`); a person's condition: `/playbook agree <name> <if> yes|no`; `/playbook agree <name> <step> yes|no` answers a condition in the terminal.
5. A local standing agreement is the person's verb `/playbook autorun <concept> [off]` typed in their own prompt (not for a shared concept or a concept with `start:`, and not from a session started with `--agent`, `--bg`, `-p` or a background session); a bot writing a run folder (`new --run`) inside the bounds of a concept with a local standing agreement gets it agreed by that agreement: exit 0 agreed, exit 3 a draft (the reason is printed), exit 1 refused.
6. A run folder of a shared playbook is refused without `--local "<why>"` (at least 10 characters), and the reason is told in the playbook's thread; a template is never run or agreed by name on a machine.

## The actor: doing a step

When a step becomes ready the tool tells the next actor itself: `playbook <name>, step <step> «<say>» is yours — aipb playbook start <name> <step>` into the actor's ai-most inbox (into the thread/inbox of the person for a person's step and every stop), or, for a run the plugin made, `Run <run-id> … ready now` and the command is `aipb playbook start <run-id> <step>`.
Inside the step do exactly what it says, without asking the person between steps (the agreement was the confirmation); anything the step does not say is not done: mark `stop` and ask the person.
The actor compares the playbook's `require` with the world: `start` prints the `require` as its first check and the tool does not judge it.

The commands of a step of a local playbook take `<name>`; the commands of a run the plugin made take `<run-id>` (`run-` and twelve hex digits) and need no local playbook: the plugin is the authority and its refusal is printed as it said it, and nothing is written on the machine.
`aipb playbook show <run-id>` reads a plugin run (steps, marks, who, phase, link) without writing; `aipb playbook show <name>` prints the local playbook with marks, agreement state and the digest.

The marks of a step:

- `start` — take the step.
  Refused unless the playbook is agreed and unchanged, every step in `after` is done or skipped, the step is waiting (a `fail` with a `fix N` round left returns it to waiting; a stopped step is never started), the step's `not-before:`/`not-after:` window is open, and the caller is its actor: locally the calling session's name or its role; in a plugin run the account of the step's actor (its bot) or, for a bot of that actor, the person who owns it.
  A person's own step is never started: the person answers it with her Done/Cannot card (`aipb playbook ask <name> <step>` or `/playbook agree <name> <step>`).
  A `Confirm` step asks the person's go at its start: `start` posts the whole text of the step into the thread and orders a go card to the approvers (`mark run <run> <step> go` on a card of a run the plugin keeps; a local playbook's card carries no command block); the step starts only when an approver presses ✅ (a press of anyone else marks nothing and a fresh card is ordered, up to three times); one go is one start (after a `fail` round, or locally after a `take`, the go is asked again), and a go is bound to the digest it was given for.
- `done --proof "<link, number, output>"` — the proof is required.
  A short ordinary step may be marked done (or `fail`) as its first mark from waiting, without a `start`, provided its predecessors are done or skipped and its window is open; a `Confirm` step and a condition cannot (`state`), a person's step is the person's.
  A step that has `within:` should be started with `start` so its clock runs.
  `done` wakes the next actor itself; the CLI prints the next step or who holds it for a run the plugin keeps, and prints only `step … done` for a local playbook.
- `wait --why "<the condition that does not hold yet>"` — when `require` does not hold yet: do not stop the step.
  The step goes back to waiting with the reason (refused: no `--why`, a step with no `require`, a condition, before its predecessors are done, a recovery or skipped step, or a listed step held by another performer); the run and its agreement stay; repeat `start` when the condition holds.
  A `Confirm` step whose start was taken back to wait asks the go again.
- `skip --why "<why the step is not needed>"` — the step is not needed (the value says yes, the host is already on the pin): skipped, counted as done for `after` and the end of the run, its `else` is not run, the next ready step goes on.
  Refused for a condition, a person's step, a recovery, an already done/stopped/skipped step, before its predecessors, or (a listed step running) by a non-holder.
  A `Confirm` step is skipped without a go, and neither its window nor a go applies to a skip.
- `fail --why "<…>" [--rolled-back]` — the step failed: it follows the step's `If not` (`else`):
  - `fix N` — back to waiting while rounds are left (the actor fixes and starts again), then stopped with `N rounds, limit N: <why>` and the person is asked;
  - `rollback (<how>)` — the step is waiting for rollback; the actor undoes it, confirms the rollback is done with `fail <name|run> <step> [--attempt <n> --variant <name>] --why "…" --rolled-back`, and the step is stopped as rolled back (this second mark needs its own `--why`);
  - `stop` — stopped at once;
  - `run <recovery>` — the recovery step becomes ready for its actor and the playbook stops after it; when the recovery step is done the playbook is stopped (rolled back) and, in a local playbook, the curator (else the person) is told.
    A `⛔` (stop, rolled back, failed past its fix rounds) stops the playbook: no step after it starts.
    In a local playbook the curator (else the person) is told; a run the plugin keeps sends no separate stop notice — its stopped state is read from its page, `aipb playbook show <run-id>` and the thread.
- `stop --why "<…>"` — stop the playbook at this step at once and ask the person (anything not in the playbook).
- `take <name|run-id> <step> --why "<…>"` — for a step with several performers (`who: a, b`): the first `start` holds the step and only its holder marks it; a second performer's `start` is refused (`step N is started by <holder>`).
  Another listed performer takes a started (or rolling-back) step with `take`; check what was already done before repeating anything, and the previous holder stops being able to mark it.
  Locally `take` records from → to, tells the previous holder (if alive) and the curator; on a running `Confirm` step it asks the person's go again itself, with its own go card (the same as `start`), so the chat bridge is needed and without it the take is refused.
  In a run the plugin keeps `take` is only a mark: no notice goes to the old holder or the curator, and on a running `Confirm` step the plugin refuses it with `the person's go is needed again for the new holder` — the old holder goes on, or start a new version or a new run (the CLI orders no new go card for a take).
  `take` only moves a step that already started to a listed performer; changing the list is an edit — a new version.
- `pause <run-id> <step> --why "<…>" --for <30m|1h>` — the actor (through its bot) holds the reminders of a step of a running plugin run for 1m to 4h (nudges and the stand); a mark of the step lifts the pause; a local playbook is refused (no reminders to pause).
- `decide <name|run-id> <if|while> yes|no --proof "<…>"` — a condition (`if`) or a loop condition (`while`/`do`) is decided once by its actor, with a proof, never started or taken (`start`/`take` refuse it).
  The branch not taken is skipped and counts as done; a second answer is refused (`<id> was decided …`); a loop condition answers each pass (`yes` starts another pass, `no` ends the loop, the steps of the loop body that are still waiting are skipped with "the loop ended", and a step after the loop becomes ready).
  A loop is decided only at its check (`while` after its `after` are done; `do` after its body has run once); a step of the loop body waits between passes (`waits`); `max:` is a fuse: after N passes without `no`, the loop's `else` fires (`rollback` — the condition is marked rollback; `stop` — stopped; `run <recovery>` — stopped and the recovery becomes ready), or with no `else` the condition is stopped with `max N passes reached: a person decides`; in the plugin that last one puts the run to stand with cause `loop` (✅ gives N more passes, ❌ stops the run), in the local tool the stop mark stays for a person to resolve by hand or a new run.
  A loop inside a loop is refused; a loop inside an `if` branch is allowed.
- `choose <name|run-id> <step> <variant> --why "<reason>"` — a preliminary variant choice of a step with variants: allowed only while the step is in hand and not started in its current attempt (waiting, or just marked `wait`); a started step refuses (`the step is started: close it first — fail or wait — then choose in the next attempt`).
  A second `choose` in the same round replaces the earlier preliminary choice; a `take`, a `wait`, a new round or the `start` that uses it drops it, and a preliminary choice never outlives a take.
  The name must be one the step declares (`the step has no variant … — its variants: …`); `--why` is required; only a performer may choose.
  A `start` with `--variant <name>` chooses and starts in one record; without it the preliminary choice of the round is used; with neither the start refuses (`the step has variants: name one — variant fresh, repair`).
  The `start` record carries the variant, the round, the attempt number and the reason, and the new attempt is never reused (1, 2, 3, …): a new start after a `fail` with `fix` (a new round), a loop pass, a recovery or a `wait` opens a new attempt and needs its own variant (`start` prints `attempt N`; `show` prints `chosen: <name> · attempt N` for an open attempt; when no attempt is open a preliminary choice is shown as `choice: <name> (not started)`, and a closed attempt is not shown).
  The attempt number counts every `start` record of the step in the run: a step carried through a re-agreement keeps its attempt and its variant, and after a contract edit that dropped its text the next start is the next number (2, 3, …), so a late `done` of the old attempt cannot close the new one; after a `wait` a new start is attempt 2 and a `done` naming attempt 1 is refused.
  Two concurrent `start` admit one (the other is refused naming the state); a second `choose` in the same round replaces the earlier choice (one choice per round); a `choose` racing a `start` or a `take` is refused by the state.
  A started step cannot change its variant by `choose`: close the attempt on the record first with `fail --why "…"` or `wait --why "…"`, and name the variant again in the next attempt; on a step that is rolling back the `choose` is refused until the rollback is closed with `fail --rolled-back`; a change of variant never re-records or validates anything done under another variant, so before the next attempt check the live state (a step that may have run something is verified, not repeated blindly).
  `take` on a variant step keeps the attempt and its variant (the way was chosen for the attempt, not for the person); the new holder closes it as any holder, and the old holder's later marks are refused.
- `done`, `fail` and `wait` of a step with variants name the attempt they close and its variant: `--attempt <n> --variant <name>` (and `fail --rolled-back`, which closes the attempt that failed into rollback with the same flags); a mark is accepted only for the step's current open attempt and its variant (or, for `--rolled-back`, the failed rollback attempt) — `the step is in attempt N: a mark of attempt M is refused`, `the step's variant is <name>: a done of <old> is refused` — and a refused mark is written nowhere; a late `done` of attempt 1 is refused even when the same actor chose the same variant name again in attempt 2. A plain step (no variants) refuses `--attempt` and `--variant`; a variant step's `fail` prints the `--rolled-back` command with its `--attempt`/`--variant` flags.
- A **person's step** is the person's to mark: when it is ready the tool (at the mark that makes it ready, and at each timer pass `aipb playbook watch`) orders its Done/Cannot card in the thread once per step and agreed content (at most three times if its process is gone or it ended unpressed) through a detached `aipb playbook ask <name> <step>`; a press answers it.
  The waiting session runs `aipb playbook ask <name> <step>` (or the card is ordered by the timer); the answer is written into the playbook's journal by the machine its journal lives on.
  The card's yes is "Done" (proof `chat: ok from <person>`), its no is "Cannot" (the step fails and its `If not` runs); a press for another person marks nothing and a fresh card is ordered (up to three times); an expired ask marks nothing; only when the chat is unavailable the person types `/playbook agree <name> <step>`.
  A person's `if` is answered with ❌ = no (no press in time decides nothing).
  A session cannot mark a person's step on its own.

The handover, a ready step nobody starts, and the stand (plugin): When a step becomes done, the tool wakes every actor whose step now has all its `after` done, once; a step of several performers goes to the live ones (where ai-most can say who is alive), else the first listed one.
A ready step nobody starts is named again by the plugin's clock after `ReadyWait` (15 minutes), with doubling gaps up to half an hour, six times (the bot's plain login; people keep their mentions); when that chain ends with no mark the run **stands** (`stood`, a mark, not an end): the curator is told, a confirmation card in the run's thread asks the approvers (✅ lets the run go on — for a ready step, wait for the step once more; for a `not-after:` window that passed, run the step now outside its window; ❌ stops the run), the run keeps its lock, and any later mark returns it to `running`.
The local tool has no stand: `aipb playbook watch` reminds and tells the curator about an overdue step, and a stop stays.

## The curator

The curator is the session named in `Curator:`; it does no steps.
What it gets in a **local** playbook: every mark of the agreed content (`start`, `done`, `fail`, `rolled-back`, `go`, `decide`) with the actor's proof or reason; every stop (`⛔`), with a pointer to the journal to find the cause; a recovered playbook (a done recovery step) and a failed step that went to a recovery; the notice of a take by another performer; and an overdue notice from `aipb playbook watch` for a step past its `within:` (once per run of a step).
A handover that could not be delivered is only a line in `playbook.log`, not a message to the curator.
What it gets in a **run the plugin keeps**: the overdue notice (a post addressed to the curator for a step past its `within:`), the stand post of a run that stands, and the watchdog post (the curator is named in it).
There are no per-mark notices to the curator (`start`, `done`, `fail`, `rolled-back`, `go`, `decide`) and no stop notice in a plugin run; the curator reads the run from its page, the thread and `aipb playbook show <run-id>`.
What it does: on an overdue step, ask its actor what is going on (`aimost inbox put <actor> "<text>" --from <you> --kind message`); no answer by the next notice — bring it to the person.
On a stop: find the cause (`aipb playbook show <name>` or `show <run-id>`, the proofs, the actor's output) and bring the person the options with a question or a card — "edit it and agree again" (draft the edit yourself) or "leave it stopped".
Keep one status post in the thread, edited in place.
What it cannot do: agree, start or mark steps — the tool refuses (`step N is <who>'s`; a curator is not the actor of any step, and an agreement needs an approver's press).

## Clocks, failures and recovery

The local tool runs no clock except its timer: `aipb playbook watch` (every ten minutes with the shipped systemd units) retries undelivered handovers and messages, reminds an unanswered card (`playbook.remind_after`, 3600 s; at half a card's life when that is shorter), orders a person's ready step card, tells the curator (else the person) once about every step running longer than its `within:` (else `playbook.step_within`, 4 h), and reminds the person about a changed playbook; it mirrors a shared playbook's journal to the plugin and flushes a plugin-owned run's late marks.
A local run never stands and never lapses by a clock; its stop marks stay for a person.

The plugin keeps the time of its runs; `aipb playbook watch` does nothing clock-like for a plugin run, and a closed laptop stops nothing.
Every `TickSeconds` (30), one node at a time, the plugin fires what is due:

- **A step past its deadline**: a plugin run in `running` whose step in hand (taken or not) has had no mark for the step's own `within:`, else the setting `StepStaleAfter` (whole hours or days `^[0-9]+[hd]$` from 1h to 90d; 24 h by default; a bad value gives 24 h and one log line), is stale for the watchdog.
  The count starts at the latest of the moment the step became the current step in its round, the go of the run and its leaving the queue, and the opening of the step's `not-before:` window; the role's own `wait`/`take`/second `start`, the marks of other steps, a retry of the step after its own failure and a pause of reminders do not move it; a loop pass (bounded by `max`) does.
  On the tick that sees it the plugin posts once in the run's thread, mentioning the starter and the approvers who confirm and naming the actors of the step plainly (no bot is mentioned), and orders one **watchdog card** (ask card, in the waits list as `expects: watchdog`) to those approvers: `keep waiting`, `postpone` for 1h, 4h, 1d, 3d or 7d, or `end the run`.
  Only an approver of the playbook who is also a confirmer presses it (an approver alone while `Confirmers` is empty); no page has a button that decides.
  Keeping waiting gives a new deadline of the same span from the press; a postpone brings the question back after its term; ending cancels the run as a person's cancel does with the reason `ended by @<login> on the watchdog card`.
  The card lives `min(StepStaleAfter, 3d)`; with no answer the next ask comes three days after the previous one, from the third ask the runs channel (`RunChannel`) hears it too with a link to the thread, and from the sixth ask the gap is a week; at most one card is open for a run; a new step in hand or a new round closes the card; a press of someone who is not an approver-and-confirmer, or on the card of a step that moved on, changes nothing.
  When nobody can be asked the runs channel is told at once.
  A pause of reminders does not silence the watchdog.
- **Reminders and lapses**: the go card is reminded after `RemindEvery` (1 h, doubling, three times; at half of the card's life when that is shorter) and the run lapses after the go card's life (`Go within:`, else `GoWithin` 30 min); a ready step nobody starts is named again as above (`ReadyWait` 15 min, doubling, six times, then the run stands; a bot plainly, a person as a mention); an overdue started step is told to the curator (else the starter) and its holder is nudged the same way before the run stands; the wait of a person's card follows `within:` and is not placed in quiet hours; marks after a pause of the plugin fire each overdue clock once; the quiet hours (`QuietFrom`, `QuietTo`, `QuietZone`) hold people, not agents and not windows.
- **A stale run**: a run that is not over and has had no line for `StaleAfter` (whole hours or days 1h to 90d, 7 d by default, a bad value gives 7 d and a log line) is shown as stale in its own tab "Stale", with a badge, counted in neither Active nor Waiting for anyone; nothing ends it by itself.
  A stale run the plugin only mirrors (a local run) is shown as "abandoned" and gets no card.
  The Stale tab has "Request cancel of the shown runs…" (only when the viewer may cancel every shown plugin run): it orders one card naming the runs and a one-line reason (1 to 200 characters) in a thread you name; the press by a person who may cancel every run cancels the runs that are still stale and not over, skips and names those that ended or moved since, and sums up in the card's thread.
- **Standing agreements and grants** end by their term (`expired`); a withdraw card, an edit of the concept/include/file (standing agreement) or of a playbook of the set (grant) withdraws the right for good.
  A mark of a run begun under a right that ended is refused with `409 agreement-ended` naming why (expired, withdrawn) and the right to give (a new standing agreement or a new grant of the new digest); a person gives the same digest again on a new card and later marks pass; a new version with a re-agreement card can move a run under way only once its role has a right of the new digest, and its mandate is then judged as above.
- **A Confirm step's go** is asked at its start, and one go is one start.
  For a local playbook its card lives `Go within:` else `playbook.ask_timeout` (30 min).
  For a run the plugin keeps, `aipb playbook start <run-id>` orders the go card with the local `playbook.ask_timeout` (30 min) as its `ttl` (sent to the edge as `life_s`): the playbook's `Go within:` and the plugin's `GoWithin` are not consulted on that path.
- **Card lives**: a playbook's `Go within:` (the run's go card, and the fallback of a step card), `Agree within:` and a step's `within:` (its person card) come first; settings next: the tool's `playbook.ask_timeout` (30 min) for a local `Confirm` go card and `playbook.card_timeout` (else `ask_timeout`, else 2 h) for its other cards; in the plugin `GoWithin` (30 min) for the run's go card, `CardTTLHours` (2) for an agreement card, and a stood run's card takes the step's own `within:`, else the playbook's `Go within:`, else `GoWithin`; every confirmation card's life is sent to the edge as `life_s` in the card request — the same number as the description's `ttl`, from 1 second to a week — and that is the number the card shows and the life after which a press is refused; a request without `life_s` gets ai-most's 15 minutes; a question card carries no life (a question without one never expires); a card shorter than twice the reminder interval is reminded at half its life.
- An unanswered agreement card is reminded in the thread by `aipb playbook watch`; a card past its life is closed.

Failures: `fail --why` follows the step's `If not` / `else` as described under the actor: `fix N` rounds, `rollback` (the rollback is confirmed with `aipb playbook fail <name|run-id> <step> [--attempt <n> --variant <name>] --why "…" --rolled-back`; the mark written is `rolled-back`, and `done` takes no `--rolled-back`), `stop`, or `run <recovery>` (a recovery step runs only from an `else run`; it cannot be skipped; the playbook stops after it).
A recovery step that fails follows its own `else` (`fix N`, `rollback`, `stop`, or `run <recovery id>` naming another recovery; `check` refuses `run` to an id that is not a recovery).
`noreturn <step id>` forbids `else rollback` on the steps after it: past that point the way back is a recovery.

What **stand**, **cancel** and **archive** are and are not:
- A **stand** (`stood`) is a mark of a run, not an end: the run keeps its lock and place; a confirmation card in the run's thread asks the approvers: ✅ lets the run go on (for a ready step — wait for the step once more; for a passed window — run the step now, outside its window; for a loop fuse — give it more passes), ❌ stops the run; any later mark returns the run to `running`; only a person ends it by cancelling.
  The causes are a ready step nobody took (its waiting chain ended), the holder of an overdue step that did not answer, a `not-after:` window that passed with the step not started, and a loop `max:` fuse without `else`.
- A **cancel** puts a run of the plugin that has not ended in the final state `cancelled` — an end, not a delete: the run and its history stay on its page; no step starts, its lock goes to the run behind it, go and stand cards are closed, reminders stop, the thread's post names the bot of the step in hand plainly (never as a mention); a run that is over (`done`, `stopped`, `failed`, `declined`, `lapsed`, `cancelled`) or a mirror run is refused (`aipb playbook stop` ends a local run).
  The press is a person's who may press the playbook's cards: an approver of the playbook, the person its name belongs to, for a run a person started also the person who asked for it, and a Confirmer when the server names any.
- An **archive** hides a shared playbook from the Playbooks tab, refuses new runs (409 naming the command that brings it back: `aipb playbook archive <name> off`), pauses its standing agreement, lets a run under way go on, and keeps versions, runs and history (it deletes nothing: only the plugin's operator can remove a playbook, in its database); a card made for an older version is refused, and a press is valid only for the state the playbook is in now.
  Two to 30 playbooks are archived (or brought back) on one card: one press changes all of them or none in one store step; a name already in the state asked is skipped and named, and a press made before the last state change of any name that would change changes nothing.
  Bring it back with `aipb playbook archive <name> off`.
  `archive` and `cancel` print, before they wait, where the card is (thread link or its id), the candidate pressers (approvers and the person the name belongs to; with `Confirmers` set the plugin accepts only a confirmer of them) and how long it lives; a name with no approver says no approver is set, never names the plugin's bot, and the card is still ordered without addressees.
  A playbook is removed completely only by the operator of the plugin, in its database: ask the operator.

## Authority, proof, and the boundary between a record and an operation

The agreement covers exactly the text whose digest was agreed; any edit withdraws it.
The go of a run of the plugin is the **mandate** for the commands of its steps: `GET /plugins/ai-playbooks/api/v1/mandate?role=<role>&command=<command>[&run=<run-id>]` (route `GET /api/v1/mandate`) answers `ok`, `why`, `run`, `step` (and `kind` `"command"` when the role's step in hand was found and the command did not match it); the read writes no event and changes no state.
The ai-most plugin `contrib/aimost/playbooks.py` registers a confirm-guard grant of kind `grant` that asks this route as the role's own bot and turns a refused command into `confirm.NoGrant(<why>)`; a general refusal stays silent; fail closed (abstain on any error).

What the mandate covers:
- the approver's press on the go card no older than two hours (`GoBy` must be on the `Approvers:` line of the run's version), or
- for a run that began without a go card (`go: none`, under a standing agreement or a grant): the current standing agreement of its version's digest whose id is the run's `standing_id`, or the current grant of the run's role whose id is the run's `grant_id` and which covers the digest, with no two-hour freshness; its work commands are covered only while the step in hand's cap lasts — the step's own `within` (at most 7 days; 2 h when it has none), counted from the moment the step became the current step in its round (not from when it was taken; a `wait`, `take` or second `start` does not move it; a new round does: a predecessor done, a loop pass up to `max`, a recovery after a failure or a loop fuse, a `fix`/`rollback` failure of a taken step), naming the end in `why`; the run's own mark commands (`aipb playbook start|done|fail|wait|stop|decide <run-id> <step>` with no shell control) stay covered after the cap;
- the step in hand for that role (a recovery step of a failed run included; a run that is not the plugin's, not running, has no go, or whose step in hand is another role's is refused with its reason);
- a command of that step: a mark of the run for the step (`start|done|fail|wait|stop|decide|choose <run-id> <step> …`, a trailing `--attempt <n>` being plain words), or the step's own command as its rendered `do` names it.
  For a step with variants the command is compared only with the `do` of the variant of the step's current open attempt: with no attempt open no work command of the step is covered (a preliminary `choose` notwithstanding), another variant's or a previous attempt's text is never covered, and a command written in a `note` or a `say:` is never covered; the covered `why` names the variant (`the go of run <id> (step <step>, @<by>) covers the command: step's command (variant <name>)`), and a refusal names the variant state.
  A non-ansible command must stand whole inside the rendered `do` as a whole-token span (whole words before and after, the match is exact; D69).
  A command holding `ansible-playbook` is read as a shell structure: an optional `ssh <host> '<inner>'` wrapper (host named in `do`, no ssh options), segments split on `&&`/`;` outside quotes, only a leading `cd <path>` (named in `do`), then `echo rc=$?`, `grep` with `-A/-B/-C N` and one plain word or one single-quoted pattern `[A-Za-z0-9 _.:=-]` reading the playbook's own log, and `tail [-n N] <the log>`, and one ansible segment whose words are a closed set: file words (`.yml`/`.yaml`/`.sh`/`.py`) that must stand in `do` as words when `do` itself names such a file (and there must be one then; with no such file in `do`, the bare word `ansible-playbook` must stand in `do` and any file word of that shape passes), narrowing flags (`-t/--tags`, `--skip-tags` never the tag `never`, `--check`, `-C`, `-v`, `-vv`, `--syntax-check`, `--list-hosts`, `--list-tasks`, `--list-tags`, `--diff`/`-D`/`-vvv` only when `do` holds them), binding flags `-i/--inventory`, `-l/--limit`, `-e/--extra-vars` whose flag and value both stand in `do` as a pair, and a trailing `> <path>.log 2>&1` in `/tmp` or a directory `do` names.
  Anything else — another file, limit, pin or program, a tag `never`, a glob or brace, a non-ASCII space, a redirect to a non-`.log` file, `rm` or curl before or after the playbook — is refused with `the command is not of step <id> of run <run-id>` and, when the cause is known, `: <reason>` (the role's own word, cut; never a value of the run).
  A mark itself holds no shell control (`;`, `|`, `&`, a back-tick, `>`, `<`, `$(`, a newline).
  The refusal `why` is one line of at most 300 characters.

**A journal mark is not a mandate**: only a run the plugin owns has a mandate; a local run's mark in `journal.jsonl` is a record.
What may run a command on a machine for a local run is decided by that session's own harness (its confirm guard, if any), not by `aipb`; the tool checks the mark rules, the actor and the step's window, and leaves the execution of a command to the session's harness policy.

Proof and checks:
- A `proof` is a link, a number, an output, a `command`; `done --proof` is refused without one (exit 2) and the plugin asks one for `done` and `decide` marks.
- `ensure` (the Done-when cell) is the checkable result `check` refuses when it has no number, link, inline `command` or state word.
- `require` is a precondition for starting, judged by the actor, printed at every `start`; if it does not hold, `wait --why`.
- A `Confirm` step asks the person's go at its start (`go` mark before `start`, with the press record for a run the plugin keeps); one go is one start, bound to the digest; a go for a group (`for … confirm:`) covers its iterations in this run.
- In a run the plugin keeps, a person's act rests on the edge's press record (`mark run <run-id> step <step> <act>`), checked on the server: the card must be the edge's, its text unchanged, its title naming the run and step, the presser a person this act allows, and one record gives one act (`this press record gave an act already; one press is one act`).
- Locally there is no press record: `aipb` checks the press on this machine from the login ai-most reports (`--json`): the step's person presses the person's card (`aimost confirm`), and an agreement or a go needs an approver's login.

## Recovering after losing context

After a compaction, a restart or a hand-over to another session, do not rely on memory — read the world:

1. Know where you are: `aipb playbook show <name>` for a local playbook, `aipb playbook show <run-id>` for a run the plugin made (the steps with their marks, who has each, the phase and the link), and `aipb playbook ls` for the local playbooks.
   A run's page (`/plug/ai-playbooks/run/<id>`) shows the step in hand, who is waited for, the pipeline of steps and the log of the chosen step; the run's thread in the chat has the posts and cards (`reagree_card` on the run page links an open re-agreement card).
2. Find your step and whether it is yours: the `who:` of a step is your session name, your role or your person; the `by:` / holder of a step with several performers is the holder (`show` prints `held by <name>` for a step with several performers that is running).
   Whether you hold it: you marked `start` last and no `take` happened; another listed performer can `take` only a started step.
3. What you already did: the journal (`{data}/playbooks/<name>/journal.jsonl`) or the run's timeline on its page; `show` prints the last mark per step and the proof/reason.
   A ready step with no mark is unstarted; a step marked `wait` waits for its `require`; a step `⛔` stops the playbook.
4. The one-line state a curator writes into the thread (edited in place): `playbook <name>: step <step> — <mark>; next <step> for <actor>; waiting for <what>` (or the run id for a plugin run), with the cause and the person's options when the run stopped.

## Cheat sheet after a compaction

Paste this into your own context when you come back to a playbook:

```
I am working a playbook (the agreed text). Rules:
- Inside a step do only what the step says, no questions between steps; anything not in it: `stop` and ask.
- Name a step to a person as `0200-install` — <its say: line>; a card of a plugin run carries a command block `mark run ...` that is pressed, never typed (a local card has none).
- Local playbook: aipb playbook show <name> | aipb playbook start <name> <step> | done <name> <step> --proof "…"
  | fail <name> <step> --why "…" [--rolled-back] | wait <name> <step> --why "require: …" | skip <name> <step> --why "…"
  | stop <name> <step> --why "…" | decide <name> <if> yes|no --proof "…" | take <name> <step> --why "…"
- Plugin run (id run- + 12 hex digits): same commands with <run-id> and no local playbook:
  aipb playbook show <run-id>; start|done|fail|wait|skip|stop|take|decide|choose <run-id> <step> …
  pause <run-id> <step> --why "…" --for 30m
- Variant step: `start <name|run-id> <step> --variant <v> --why "…"` or `choose <name|run-id> <step> <v> --why "…"` then `start … --why "…"`; `done|fail|wait|fail --rolled-back … <step> --attempt <n> --variant <v> …`; a started step takes no `choose` — close the attempt with fail or wait (or the rollback with `fail --rolled-back`), verify the live state, then choose in the next attempt; take keeps the attempt and its variant; the mandate covers only the chosen variant's `do` and no work command before the attempt is open; `show` prints `chosen: <v> · attempt N` for an open attempt and `choice: <v> (not started)` for a pending choice.
- start is refused unless agreed+unchanged, predecessors done/skipped, window open, you are the actor (a person's own step is never started); Confirm step asks the person's go at start.
- require does not hold yet → wait --why, then start again when it holds. Not needed → skip --why. Not in the playbook → stop --why.
- Several performers: first start holds; only the holder marks; another listed performer takes with take --why after checking what was done. Locally take tells the old holder and the curator and re-asks the go on a running Confirm step; in a plugin run take sends no notice and is refused on a running Confirm step (the old holder goes on, or a new run).
- Conditions/loops: only decide yes|no --proof (never start/take); person's condition: aipb playbook ask <name> <if>.
- Person's step: aipb playbook ask <name> <step> (person presses Done/Cannot); a session cannot mark it.
- done needs --proof. Fail follows Else: fix N | rollback (then --rolled-back) | stop | run <recovery>.
- Refused "the agreement of version N ended … card to agree version N+1 is in its thread": wait for the person's press, repeat the command.
- After one re-agreement the run stays on the version it moved to; a later version is not offered to it again.
- A re-agreement keeps the marks of steps whose fingerprint (the parsed step without say:, line number included) is unchanged; a line added or removed above shifts later line numbers and drops their marks. In a flexible playbook a changed value the step reads, a changed file its text names or a changed step it rests on (`after`) drops the step and its dependents too; a run that began without a go card needs a current standing agreement or a grant of the new digest before a re-agreement card is ordered, and its refusal names the right to give.
- Ruined context: aipb playbook show <name|run-id>, read the thread/journal, find whether you are the holder, repeat the command.
- The full manual: docs/guide.md. Canon: openspec/specs/playbook/spec.md.
```

## Limits of the environment

Some limits come from the harness and ai-most, not from the playbook tool; know them before relying on a step:

- A session's turn that was started by another session's message or by a post may be read-only for writing in some harnesses: do the step in the turn its notice woke the session in, or let the person's confirm card carry the write where the harness asks for it.
  The playbook's own agreement keeps the question away, but the session's sandbox and permission layer still applies.
- A role without a bot in the chat cannot be an actor of a plugin playbook (the plugin resolves a name to an account: the exact account login, else the only active bot `<prefix>-<name>` of the playbook's owner; for a playbook read from git no role resolves to a bot at all, only an exact account login; not found is refused as `not-actor`) and cannot ask for a run; the way out is a bot for that role or a `who:` that names a role which has one.
  It can read the runs it is a party to through the gateway where the owner's read rule allows it (`<config>/api-read` in ai-most): `GET /api/v1/runs` and `GET /api/v1/runs/{run}` answer for the role with a signed role assertion from ai-most's gateway bot (`GatewayAccount` and the secret `GatewayKey` in the plugin settings) — the list holds only its runs, a run it is no party to is `404`, `may_cancel` and `may_ping` are false, and the plugin writes one audit line per asserted call.
- A session that exists but is not woken when closed passes `check` with a warning (the line carries ai-most's own text); a step handed to such a session may wait until someone wakes it.
  `aimost wake add <role> --relaunch on` is the fix when ai-most says so.
- `aimost post --ask` (a question raised by a session in a turn not started by the person) can be refused by ai-most's guard: the question then goes as a card of the edge (a confirm card) instead of a free-form ask; a step that says "ask the person" means a card the person presses.
- A background or `--agent` session cannot give or withdraw a standing agreement (`/playbook autorun`): only a person's own interactive session (no `--agent`, no `--bg`, no `-p`, not resumed as a role, not a background session) may type it.
- A playbook's actors must be known to ai-most (`inbox known`): an unknown actor fails `check` (exit 1), an actor ai-most cannot tell about is a warning only.
  A person of `playbook.people` is not an ai-most session and is not asked about.
- A plugin playbook's cards need the plugin's bot to be a member of the thread's channel, and a run's starter must name a thread: without a thread no run is made.
- For a shared playbook the plugin must be reachable (`aimost api`): a plugin that cannot be asked costs one line and a local-run refusal or a note; `--local "<why>"` is the deliberate way to run locally.
- A local playbook lives in the store of one machine: its journal, agreement and marks are there, and its actor sessions are sessions of that same machine — a person's step is answered from the chat; a step handed to a session of another machine is not done in the local run.
  To change who does a step, edit `who:` and agree the playbook again (an edit withdraws the agreement, and a step whose text changed loses its marks), or run the playbook through the plugin: its state is on the server, the plugin takes each `who:` name for the bot of that name in the chat (`<prefix>-<name>`), and that session may be on any machine (a role without a bot in the chat is still not an actor).

## Command reference

`aipb playbook` lists the subcommands.
Exit codes: 0 done; 1 refused (the reason); 2 usage; 3 (`new --run` of an autorun concept) created as a draft.
The usual syntax is `--flag value`; `--flag=value` is accepted too and is the way to pass a value starting with `--` (a separate word that is a known flag is a missing value, exit 2).
Local forms take `<name>`; a run the plugin made takes `<run-id>` (`run-` and twelve hex digits) and only the verbs marked below accept it.

| Command | Preconditions → result | A typical refusal and what to do |
| --- | --- | --- |
| `aipb playbook new <name> [--from <file>]` | Writes a playbook `<name>` into the store: the built-in block template (`## Proposal` and a `playbook` block), or with `--from` the content of a plain file. → A draft playbook to edit. | `playbook '<name>' exists` — choose another name; `has # include: lines` — make it a concept with `--concept`. |
| `aipb playbook new <name> --concept <file> [--values <file>]` | Records the concept (and optionally the values of a run) read in place, not copied; with no values: a template. → A registration to check and share. | Missing file or a clash of both `playbook.md` and `plan.md` in the folder — fix the folder; a values file with no values for a concept with placeholders becomes a template. |
| `aipb playbook new [<name>] --run <dir> [--local "<why>"] [--thread <id\|link>] [--on <n> --since <dur> --seen <dur>] [--json]` | Reads a run folder (`values.env`, `README.md`, concept line). For a concept the plugin holds: asks the plugin for a run (needs `--thread`); for an autorun concept inside the standing agreement: exit 0 agreed, 3 draft. Locally: makes a local playbook (a shared playbook needs `--local`). | `--local needs a reason of at least 10 characters`; `a run needs a thread`; `playbook exists`; `every step is skipped by the values`; `--on/--since/--seen are for a run the plugin starts on its own`. |
| `aipb playbook case <dir> --concept <file> [--values-json <file>\|-] [--force] [--local "<why>"] [NAME=value …]` | Writes `values.env` (quoted values + `# concept:` line) and a short `README.md` when none exists; no state, no chat. | `values.env already exists — --force replaces it`; a value with a line break or a bad name; a missing placeholder value or an unused value — fix the values. |
| `aipb playbook run <playbook> [NAME=value …] [--values-json <file>\|-] --thread <id\|link> [--on <n> --since <dur> --seen <dur>] [--json]` | As a role whose bot the concept's `autorun:` block lists (`by:`): asks the plugin for a run of a shared playbook with values on the line (no run folder); arguments win over the JSON; nothing written here. Prints the run id, link and the mark command. A person's Start on the page is the path for a template without an `autorun:` block. | `a run needs a thread` (exit 2); `was never shared from here`; a secret-named value; the plugin's refusal printed as it said it (out of bounds, limit, no standing agreement, not listed in `by:`, conditions). |
| `aipb playbook check <name>` | Checks parse, fields, actors (one `inbox known` call), bounds, includes, autorun/start blocks, card-line rules, mode, `note` and `variant` rules, warnings (`within:`, wakeability); prints `Mode: flexible — N variants in M steps` for a flexible playbook. Exit 0 clean. | Lists every problem with exit 1 and the reason — fix each and run again; warnings do not block. |
| `aipb playbook show <name> [--full]` | Prints the playbook with marks, agreement state, `Mode: flexible — N variants in M steps` when flexible, the step's variants and its chosen variant and attempt in hand, digest, values changed, source files with sha256, link and summary; `--full` prints the README and expanded playbook and records the read (needed for terminal `/playbook agree`). | `no playbook` / parse error; `not agreed: changed after…` — agree again (or `ask`). |
| `aipb playbook show <run-id>` | Reads a plugin run: steps with marks and holders and reasons, the steps' variants, the chosen variant and attempt of the step in hand, phase, link; when the latest version of the playbook has the same contract digest and another text, prints one line naming that version and offering `--explanations`, which prints the diff of `say` and `note` and says the object, operations and criteria are unchanged (the run keeps its version's steps, commands and proofs). Writes nothing. | `run …: the server is unreachable…`; unknown run — check the id. |
| `aipb playbook show <name> --card [<step>]` | Prints the posts of the thread, the card JSON and the card check that the local `ask` would send (agreement card; with a step: the person's step/condition card or the Confirm go card). For a shared playbook `ask <name>` sends an agreement card built from the server's answer instead, not this one. Exits 1 when the check fails. | `no thread: ask would send nothing` (needs the bridge or a bound thread); a card lint problem names the rule; `step N is …'s and needs no go` — no card for that step. |
| `aipb playbook verify <name>` | Read-only: files on disk against the agreement, one line per file; exit 0 only while they match. | `not agreed`; `DIFFERS` lines name the file — agree the playbook again or `relocate` after a move. |
| `aipb playbook contract <name\|run-id> [--json]` / `aipb playbook contract --concept <file> [--values <file>] [--json]` | Prints the contract identifier on stdout — 64 lower-case hex, the digest the agreement of that playbook is of: for a flexible playbook the contract digest (unchanged by an allowed edit), for a strict playbook the digest of its bytes; `--json` prints `{"contract", "mode", "digest"}`, and for a standalone flexible `playbook.md` the contract and the digest are one string. | Usage errors (no such playbook or file, both a name and `--concept`) exit 2 with a clear line; a playbook that does not parse is refused. |
| `aipb playbook ls [--all]` | Lists local playbooks with state and title; `--all` includes archived ones (and says how many it left out). | A broken playbook is listed as `broken` with the error. |
| `aipb playbook step <name\|run-id> <step>` (also plugin) | A draft playbook: the author records or changes the step revision from the local file (for a plugin run, sent as the step's text) without starting it; a repeat of the same text records nothing. | The author of the draft is `<name>`; the step is in its attempt `<N>`; the operation or rule the frame refuses. |
| `aipb playbook draft finish <name\|run-id> --must <n>=<evidence> …` (also plugin) | A draft playbook: records the completion record with one evidence per `Must:` line (1-based over them; a link, a number, a command or a state word); no card and no press; the run is finished and `show` reads the record. | `aipb playbook draft finish` needs `--must <n>=<evidence>` (exit 2); `the criterion «…» has no evidence`; `step <step> is in its attempt <N>; close it with fail or wait before finishing the draft`; `only a session of the author or a performer may finish the draft`; `the draft run is already finished`; `the run was cancelled: it takes no more marks`; `the run has not started (it is <phase>): no step is marked before its go`; `the run is final (stopped): it takes no more marks`; `the Must: criterion of an evidence has a control character` / `is too long`; `the finish proof is too long: the «criterion: evidence» parts joined by «; » must fit 4000 characters`. |
| `aipb playbook draft export <name\|run-id> <dir> [--mode strict\|flexible] [--inline-values]` | A draft playbook: writes the run's current revisions as an ordinary concept folder (`playbook.md` and `values.env`, or `playbook.md` alone with `--inline-values`) that passes `check`; the frame headers are left out and every `Must:` criterion is carried into the last step's `ensure`. A plugin run exports the version's raw concept and combined defaults with the run's values (or the assembled text for includes), not the built version text. A file operation only: changes no record, closes nothing and carries no right or mark. | `the draft run has no step revisions to export`; `step <step> has note: a strict playbook refuses a note — export with --mode flexible`; `the export does not pass check: …`; `the value of secret <NAME> is not exported: a draft export cannot write a secret value — keep the placeholder ${<NAME>} and fill the secret after export`; `the value of secret <NAME> is masked by the server: a draft export cannot write it — keep the placeholder ${<NAME>} and fill the secret after export`; `the export does not pass check: unexpanded ${<NAME>} — no such value`; `--mode is strict or flexible` (exit 2). |
| `aipb playbook start <name\|run-id> <step> [--variant <name> --why "<…>"]` (also plugin) | Starts the step: agreed/current, predecessors done/skipped, waiting (a `fix N` failure returns it to waiting; a stopped step cannot start), window open, caller is actor (a person's own step is never started — she answers its card); a `Confirm` step asks the go first; prints `require` and `do`, the variant and `attempt N`, and the done-when. A step with variants needs `--variant <name>` or a preliminary `choose` and `--why`; prints `attempt N`. | `step N is <who>'s` — not your step; `waits for step …` — not your turn yet; `not started before/after its window`; `needs the person's go` — ask the person; `started by <holder>` — another performer holds it, `take` it or wait; `is a template` — use `aipb playbook run`. |
| `aipb playbook done <name\|run-id> <step> [--attempt <n> --variant <name>] --proof "<…>"` (also plugin) | Marks the step done with a proof (from running it, or as the first mark of a short ordinary step from waiting with the start checks). Wakes the next actor; for a plugin run the CLI also prints the next step or who holds it (the local CLI prints only `step … done`). | `a proof is required` (exit 2); `step N is <state>`; for a first mark: `waits for step …`, `cannot be marked … its window`, `is a Confirm step: it starts first`. |
| `aipb playbook fail <name\|run-id> <step> [--attempt <n> --variant <name>] --why "<…>" [--rolled-back]` (also plugin) | Marks failure and follows `If not`: `fix N` back to waiting/stopped after N rounds, `rollback` wait then `--rolled-back`, `stop`, `run <recovery>`. `--rolled-back` confirms the rollback is done. | `say why: --why "…"` (exit 2); `step N is <state>`; `is a recovery — it runs only when a step fails into it`. |
| `aipb playbook take <name\|run-id> <step> --why "<…>"` (also plugin) | Another listed performer takes a started (or rolling-back) step from its holder. Locally: records from → to, tells the old holder (if alive) and the curator, and on a running `Confirm` step asks the go again itself with its own go card (the same as `start`; the chat bridge is needed, without it the take is refused). In a plugin run it is only the mark: no notice to the old holder or curator, and a running `Confirm` step is refused. | `step N has one performer — take is for a step with several`; `step N is now <who>'s` / `is started by <who>`; `step N is already yours`; `step N is <state>`; in a plugin run on a running `Confirm` step: `the person's go is needed again for the new holder` — the old holder goes on, or start a new version or run. |
| `aipb playbook stop <name\|run-id> <step> --why "<…>"` (also plugin) | Marks the step stopped at once and stops the playbook; a local playbook tells its curator (else the person), a plugin run sends no separate stop notice (the stopped state is read from its page, `show <run-id>` and the thread). | `say why: --why "…"` (exit 2); `step N is <who>'s`; `step N is <state>` (done/skipped). |
| `aipb playbook wait <name\|run-id> <step> [--attempt <n> --variant <name>] --why "<…>"` (also plugin) | The step's `require` does not hold: sets the step back to waiting with the reason; repeat `start` when it holds. | no `--why` (exit 2); `has nothing to wait for: it has no require`; `is a condition…`; `waits for step …`; `is held by <holder>`. |
| `aipb playbook skip <name\|run-id> <step> --why "<…>"` (also plugin) | The step is not needed: skipped, the next ready step goes on, its `else` is not run; a Confirm step needs no go. | no `--why`; `is a condition`; `is a recovery`; `is <state>`; `waits for step …`; `is held by <holder>` (non-holder). |
| `aipb playbook choose <name\|run-id> <step> <variant> --why "<…>"` (also plugin) | A preliminary choice of a variant step while it is in hand and not started in its current attempt; a second choice in the same round replaces the earlier one (one choice per round); dropped by a `take`, a `wait`, a new round or the `start` that uses it; the `start` uses it when `--variant` is not given; no `--attempt`/`--variant` flags. | `the step is started: close it first — fail or wait — then choose in the next attempt`; `the step is rolling back: close the rollback with fail --rolled-back, then choose in the next attempt`; `the step has no variant … — its variants: …`; `why is required for choose`; `step … has no variants`; not the actor. |
| `aipb playbook decide <name\|run-id> <if\|while> yes\|no --proof "<…>"` (also plugin) | The condition's actor answers once with a proof: `if` chooses the branch (the other is skipped), `while` starts another pass or ends the loop (waiting body steps skipped). | `no condition <id>`; `was decided …`; `is decided by <actor>, not by the person` (for a person's condition use `ask <name> <if>` or `/playbook agree <name> <if> yes\|no`); `decided between passes` / `body of the loop goes first`; `waits for step …`; need `--proof`. |
| `aipb playbook ask <name> [<step>]` | Asks the person in the chat: the agreement card (or, with a step: the ok of a person's step / the yes-no of a person's condition), waits for the press and records it in the playbook's journal; a shared playbook's agreement card is checked on the server, a local card is checked on this machine (the login ai-most reports) and carries no command block. | `no bridge` — the terminal fallback `/playbook agree <name>` after `show --full`; `cannot be agreed yet:` the `check` problems; `no chat thread` / `no thread`; `the playbook did not reach the thread` — retry; `not agreed (declined)` or a press by someone who may not give it. |
| `aipb playbook autorun-ask <name> [off]` | A shared concept: orders the standing-agreement consent card (or `off`: the withdraw card) in the playbook's thread through the plugin; prints term/ladder and the page. | `was never shared`; `has no readable autorun block on the server` — share the concept; `no thread for the card`; the server's refusal printed. |
| `aipb playbook grant-ask --role <role> (--tag <t> \| --folder <glob> \| --name a,b,c) --term <dur> --thread <post>` or `aipb playbook grant-ask --off <id> --thread <post>` | Orders a grant consent card (or its withdraw card) in the named thread; the role's own bot asks; prints the ladder, the snapshot set and the link. | `grant-ask needs one selector`; `--thread is not the id of a post…`; `term: a duration like 12h, 2d (m, h, d); at most 7d`; `--off takes only --off <id> and --thread <post>`; the plugin's 403/409 (not the role's bot, empty set, duplicate selector). |
| `aipb playbook grants [--role <role>]` | Lists the grants of playbooks held on the server, newest first, with state, giver, term, until. | `grants takes --role <role>, or nothing` (exit 2); server unreachable. |
| `aipb playbook watch` | One timer pass: retries undelivered handover/messages, reminds open cards, posts a note about a changed playbook, orders ready person's cards, tells the curator (else the person) once about a step past its `within:`, mirrors a shared journal, flushes a plugin-owned run's late marks. Prints what it did. | Nothing to fix; a failure is logged in `playbook.log`. The shipped systemd timer runs it every ten minutes. |
| `aipb playbook thread <name> [<root>] [--move]` | Creates the playbook's chat thread (if none; prints `thread <root>`) or binds an existing thread id (26-character root post; prints `<name> now uses the thread <root>`), or with `--move` moves a bound thread to another root (a new `thread` record; its earlier cards and notices stay in the old one; prints `<name> now uses the thread <root> (moved from <old>; its earlier cards and notices stay there)`); the curator and the actors follow it; a named channel that refuses the thread leaves the playbook with no chat thread, says so, and exits non-zero. | `no thread: the ai-most bridge did not answer, or the channel refused the thread — see the line above`; `not a thread id (the 26-character id of the root post)`; `already has the thread <root>` — nothing changed (without `--move`); unknown flag or `--move` without a root — usage error (exit 2). |
| `aipb playbook render (--run <dir> \| [--concept <file>] --values <file>) [--name <run>] [--format md]` | Prints the expanded playbook (README first), files with sha256, the digest and the summary, no state written; `--format md` gives a Markdown report with the check result. | Check problems printed to stderr (exit 1); missing `--run` or concept/values (exit 2). |
| `aipb playbook concepts` | Lists the concepts with an `autorun:` block (in `playbook.concept_dirs`, default `work-plans`), their standing agreement, and marks archived ones; `aipb playbook show concept <name>` prints what the person agrees to when allowing the concept to run on its own. | None; an empty list means none found. |
| `aipb playbook set-value <name> NAME=value …` | Changes a value of a local run folder in place; prints old → new and the steps whose text changes; the approver that stood agrees the values (`ask` or `/playbook agree`); steps not using it keep marks. | `is shared: the values of a version are the server's`; `was created by autorun`; `has no values`; `the run has no such value`; `step N is started and not done, and <name> would drop its mark — stop it first`; `not set — out of bounds…`. |
| `aipb playbook relocate <name> (--run <dir> \| --concept <file> --values <file>) [--dry-run]` | Re-points a local registration to moved files whose text is still what the agreement holds: with the same digest only the registration changes and the journal is untouched; when the digest differs only by repo-relative paths and the `# concept:` line, appends a carry-over record and the marks stay; `--dry-run` shows the verdict and writes nothing. | `nothing changed` / the file that differs — restore the agreed bytes; shared playbook: nothing carried, `share` again and agree; `not file-sourced` for a plain `plan.md`. |
| `aipb playbook share <name>` | Uploads the expanded text, structure and every agreed file to the plugin; marks the playbook shared and prints its page; mirrors the local journal. Needs a newer ai-most with `aimost api`. | `does not parse` / `check would refuse it`; a symlink, an ignored or out-of-repo file, too many files or bytes; a required `when:` left in a non-template text; `the server's answer is not understood`; the plugin's refusal printed. |
| `aipb playbook adopt <name>` | Makes a shared playbook's local run the plugin's when the plugin's fold of its lines equals the local one; its marks then go through the plugin; else it prints the first step that differs. | `is not shared`: only a shared playbook has a plugin to adopt its run; `has no run to adopt: nothing was mirrored yet`; `has not taken all of the journal …: try again`; `is not agreed at its current content`; the plugin's refusal naming the first step that differs. |
| `aipb playbook pause <run-id> <step> --why "<…>" --for <30m\|1h>` | The actor (through its bot) holds reminders (nudges and stand) of one step of a running plugin run for 1m to 4h; a mark of the step lifts the pause. | `pause is for a run the plugin keeps: a local playbook has no reminders` (exit 2); `--why is one line of 1 to 200 characters`; `--for` outside 1m–4h (exit 2); 403/409/404 from the plugin (not the actor, run not running, unknown step). |
| `aipb playbook archive <name> [off]` or `aipb playbook archive <name1> <name2> … [off]` | Orders the archive (or restore) card in the playbook's thread and waits for the person's press; a list of 2 to 30 names is one card with a command line per name (one press changes all or none in one store step; a name already in that state is skipped and named; a trailing `on`/`off` in a list is the state; `archive <name> on` is a usage error). Before waiting it prints where the card is (thread link or id), the candidate pressers (approvers and the person the name belongs to; with `Confirmers` set the plugin accepts only a confirmer of them) and how long it lives; a name with no approver prints `no approver is set: the card cannot be pressed until one is` and the card is ordered without addressees; on the press the plugin hides/restores. | `was never shared`; `is archived already`; `a list is 2 to 30 playbooks`; `is named twice`; `no one may press a card for every name up to <name>: archive it on a card of its own`; the card's refusal (the presser is neither an approver nor the person the name belongs to, of every name of a list, or not a confirmer when `Confirmers` is set); the card not pressed in time. |
| `aipb playbook cancel <run-id> --why "<…>"` | Cancels a plugin run: a run still `requested` is withdrawn by the bot that asked (no card) when the server takes it; any other run is cancelled on a person's card in the run's thread, the command prints where the card is (thread link or id), the candidate pressers (approvers, the person the name belongs to, the person who asked; with `Confirmers` set the plugin accepts only a confirmer of them) and how long it lives — `no approver is set: the card cannot be pressed until one is` when there is no candidate (the card is still ordered without addressees) — then waits for the press. | `run … is kept by the tool on the machine that made it: stop it there (aipb playbook stop …)`; `run … is over already`; `--why is one line of 1 to 200 characters`; the card's refusal or a press that lapsed. |
| `aipb playbook` | Prints the subcommand help (exit 2). | — |

The person's commands (typed in their own prompt; applied by the plugin's hook, then relayed by the session) and the cards:

- `/playbook agree <name>` — agree after the playbook was shown in full (`aipb playbook show <name> --full`); the terminal fallback when the chat is unavailable.
- `/playbook agree <name> digest <12 hex>` — agree to what was read, naming the digest `show` printed when a full show is not held.
- `/playbook agree <name> <step>` — the ok of a person's step, or the go of a `Confirm` step at its start (`/playbook agree <name> <if> yes|no` answers a person's condition).
- `/playbook autorun <concept> [off]` — the local standing agreement of a concept, or its withdrawal (not for a shared concept, not for a concept with `start:`, only from the person's own interactive session).
- `/playbook free` — the conversation leaves the skill's working mode (ordinary confirmations again); the hook leaves it to the skill, the tool stores no mode.
- The cards are pressed, never typed: the agreement, go, Confirm-go, re-agreement, standing/grant consent and withdraw, cancel/archive, watchdog, stand, and the person's step Done/Cannot and condition cards.

## Worked examples

The full worked example with a concept, a run folder and a rollout is [`docs/examples/backend-rollout/`](examples/backend-rollout/playbook.md); its `playbook.md` is a concept with `autorun:`, a lock and a recovery step, and `run-2026-12-21/` is its run folder.

A small local table playbook is [`docs/examples/copy-report/playbook.md`](examples/copy-report/playbook.md) (valid against `check` when `alice` is in `playbook.people` and `builder` and `reviewer` are known roles):

```markdown
# Playbook: copy the report between hosts
Goal: host-b has the report of host-a and the check command returns 0
Curator: reviewer
Approvers: alice

| # | Step | Who | After | Done when | If not | Within |
|---|------|-----|-------|-----------|--------|--------|
| 1 | Copy the report to host-b | builder | | `ssh host-b test -s /srv/report.csv` returns 0 | fix 2 | 30m |
| 2 | Check the report with Alice | alice | 1 | "ok" from alice | stop | 1d |
```

Made and run locally:

```bash
aipb playbook new copy-report --concept docs/examples/copy-report/playbook.md
aipb playbook check copy-report
aipb playbook show copy-report --full        # the person reads it in full
aipb playbook ask copy-report                # the agreement card in the thread
# the actor of step 1: aipb playbook start copy-report 1
#                     aipb playbook done copy-report 1 --proof "ssh host-b test -s /srv/report.csv exited 0"
# the person answers step 2 via aipb playbook ask copy-report 2 (a card) or /playbook agree copy-report 2
```

A plugin template with values is [`docs/examples/deploy-web/playbook.md`](examples/deploy-web/playbook.md) (valid against `check`; the template's check lists `HOST, TAG`):

```markdown
# Playbook: deploy the web app
Goal: host-a runs release ${TAG} and its health endpoint returns 200
Approvers: alice

## Proposal
**Why.** The team agrees a release deploy once and it runs without questions.
**What changes.** The web app on `${HOST}` runs `${TAG}`.
**What does not change.** The database and the other services.
**Risks.** The service may fail to start; the step is stopped and a person is asked.
**Rollback.** A failed check stops the playbook and a person decides the way back.
```

then its `playbook` block (the full file has the fence around the steps):

```playbook
step 0100-deploy
  who:         builder
  say:         Deploy the release to the host
  within:      30m
  require      the host is reachable
  do           install ${TAG} on ${HOST}
  ensure       `curl -s http://${HOST}/healthz` returns 200
  else         fix 1

step 0200-check
  who:         alice
  say:         Look at the deployed page
  after:       0100-deploy
  within:      1h
  ensure       "ok" from alice
  else         stop
```

Shared once and run with values:

```bash
aipb playbook new deploy-web --concept docs/examples/deploy-web/playbook.md
aipb playbook check deploy-web
aipb playbook share deploy-web
aipb playbook ask deploy-web                    # the person agrees the template on a card in its thread
# a person presses Start on the playbook's page with HOST and TAG;
# (a role's bot asks with `aipb playbook run deploy-web HOST=host-a TAG=v1.2.3 --thread <post-id>`
#  only when the concept has an autorun: block listing the role, as in docs/examples/backend-rollout/)
# the go card names the values; an approver presses ✅;
# then the actor marks the plugin run by its id:
# aipb playbook start run-0123456789ab 0100-deploy
# aipb playbook done  run-0123456789ab 0100-deploy --proof "curl -s http://host-a/healthz returned 200"
```

The same concept used as a run folder instead (`aipb playbook case runs/demo --concept docs/examples/deploy-web/playbook.md HOST=host-a TAG=v1.2.3`, then `aipb playbook new --run runs/demo --local "example on this machine"`, then `aipb playbook check demo` and `aipb playbook ask demo`) requires `--local` only if the concept is shared from this machine.

## Where the canon lives

- `openspec/specs/playbook/spec.md` — the canon of behaviour: every requirement and its scenario, and the tests that keep it.
- `docs/decisions.md` — the decisions and why each was taken (D13 onward; the header says what each entry holds).
- `docs/glossary.md` — the domain words, each with its one owning definition and the table of kinds of consent.
- `docs/examples/backend-rollout/` — the worked example (a concept, its run folder, the rollout with its window and recovery).
- `README.md` — the reference of everything the tool and the plugin do; `skills/playbook/SKILL.md` — the skill and its working mode; `CONTRIBUTING.md` — the change flow and the mutation lists.
