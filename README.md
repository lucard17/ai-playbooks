# ai-playbooks

Status: 0.1.0 — split out of `ai-most-agents`; published at github.com/lucard17/ai-playbooks.

Agreed [playbooks](docs/glossary.md#playbook) for agent sessions: work whose every step can be checked, which the person [agrees](docs/glossary.md#agreement) once and whose [actors](docs/glossary.md#actor) then carry out without asking.
Each step names who does it, what it waits for, what proves it done and what happens if it fails.
The tool refuses a step that is not in the agreed playbook, belongs to another actor or starts before its predecessors, and marks a step done only with a [proof](docs/glossary.md#proof).
After each mark it [hands the work over](docs/glossary.md#handover) to the next actor itself.

It is a Claude Code plugin with a small CLI, `aipb`.
Python 3.9 or later, standard library only.

The full manual for the author of a template, the curator and the actor is [docs/guide.md](docs/guide.md): how to write, check, agree, do and curate a playbook, with examples and a command reference.

## Where a playbook runs

The direction of the project: Mattermost and the playbook plugin for it are the environment that provides and regulates the joint work of agents and people.
The environment holds the rules (who may do what, in which order, within which time, with which proof), the state and the journal of every run, and the clocks; agents and people take part by doing their own step.
No run may depend on a participant's machine: when an agent, a session or a person drops out, the run goes on — the environment hands the step to another performer or brings it to a person.
Every run is recorded and can be opened later: who did what, when, with which proof, who pressed what.
The presses stay cards of ai-most's edge, shown inside the run's page; the page has no button that decides, because a press must not be forgeable with a token.

So a run lives in the plugin first, like a job of a CI: the [template](docs/glossary.md#template) (a concept with no values) is shared once with `aipb playbook new <name> --concept <file>` and `aipb playbook share <name>`, and each run is asked for with its own values (`aipb playbook run <name> NAME=value … --thread <post>`, or a person's Start on the page); nothing of a run is made through git.
A run folder on a machine (`aipb playbook case`, `new --run`) is the fallback for a playbook never shared or a plugin that cannot be reached; for a shared playbook, or a concept equal to a shared one, it needs `--local "<why>"` (at least 10 characters), and the reason is the first line of the run's journal and is told in the playbook's thread.
`--local` is the person's agreement path even for a concept with an `autorun:` block: no standing agreement is used, and `--on`, `--since` and `--seen` are refused, because the conditions are the plugin's.
A template (a concept with a placeholder and no values) is never run, agreed or handed out by name on a machine: `start`, `done`, `/playbook agree` and the other acts refuse it and point to `aipb playbook run`; `check` lists its placeholders.
The gate asks the plugin by the concept's name and compares the concept: another playbook of that name is not this one.
The reason of `--local` is told in the playbook's thread (one line, at most 300 characters), and the tool says when no thread is known here.

What exists today: the CLI and the timer on a machine carry a playbook out (agreement, hand-over, reminders, a person's card), and the Mattermost plugin shows a shared playbook in full and checks the agreement on the server.
Every run of a shared playbook is also mirrored to the plugin as it goes (the list of runs, and a page of each run with its steps, marks, proofs and timeline); the local journal still decides, and a plugin that cannot be reached costs one line on standard error and nothing else.
In the plugin's web pages the Playbooks tab holds what waits for you and the catalog, the Runs tab is a flat table of runs like GitLab's list of pipelines (status, title, who started it, a strip of the steps, duration and age; two rows above it: tabs with counts, what waits for you first, and one filter bar; the order is a click on a head; `?group=playbook` to group), a playbook's page puts its name, what waits for you, its latest runs and the start first and keeps the text, files and versions in folds (`?open=`), and a run's page is a pipeline of its steps with the log of the chosen one, links its chat thread and cards and refreshes while the run goes on; every choice is in the address, and no page has a button that agrees, goes or stops.
A run that is not over and has had no line for `StaleAfter` (7 days by default) is shown as stale: it has its own tab "Stale" with a badge and is counted in neither Active nor Waiting for anyone, nothing ends it by itself, and on that tab "Request cancel of the shown runs…" orders one card in a thread you name that cancels them when an approver presses it.
The plugin setting `StepStaleAfter` (whole hours or days, 1h to 90d, 24h by default) is how long the step in hand of a running run may have no mark before the watchdog asks about it, when the step has no `within:` of its own (see "The plugin's clocks").
A run the plugin owns decides its marks there instead: `aipb playbook adopt <name>` (and the next write of a shared playbook, quietly) makes the plugin fold the lines it holds and compare them with the local fold; when they agree the run is the plugin's, `aipb` writes its marks through the plugin and the local journal is only a cache, a step does not start while the plugin does not answer, and a `done`, `fail` or `stop` written meanwhile waits in a local outbox and is sent late, once, as the account that wrote it (the timer delivers it too).
The card that asks a person for an act of such a run names the run and the step by its code and its `say:` line (``step `0200-install` — Install the plugin of playbook <name> — run <run>, step <step>``), and the [press record](docs/glossary.md#press-record) travels with the mark.
The [go](docs/glossary.md#go) of a run is a [mandate](docs/glossary.md#mandate) for the commands of its steps: `GET /plugins/ai-playbooks/api/v1/mandate?role=<role>&command=<command>` (route `GET /api/v1/mandate`) answers whether the go of a running run covers a role and a shell command — the [approver](docs/glossary.md#approver)'s press on the go card no more than two hours ago, the step in hand for that role (a recovery step a failure sent a stopped run to included), and a command of that step: a mark of the run for the step (holding no shell controls) or the step's own command as its `do` names it, wrapped commands like `ssh … && ansible-playbook … > log 2>&1` included — and the read changes nothing.
A `go: none` run has no press to age: its mandate covers the step's work commands for the step's own `within` (at most seven days; two hours when it has none) from the moment the step became the current step in its round (not from when it was taken), and no wait, take or second start of its own moves it; the run's own mark commands stay covered.
The ai-most plugin `contrib/aimost/playbooks.py` turns that answer into a grant for ai-most's confirm guard (`KINDS = ("grant",)`): link the file into `~/.config/aimost/plugins/playbooks.py` and list `playbooks` in `PLUGINS` of the role's connection; ai-most's plugin loader must accept the `grant` kind and ask the grants from the guard.
A command that is a mark of a plugin run (`aipb playbook start|done|fail|wait|stop|decide <run-id> …`) names that run in the query (`run=`), so two runs waiting for one role still get the answer of the run the mark names.
A refused command comes back with its reason (a backslash, a backtick, `$(` or a newline with the way out, a host, a file or a value that is not the step's), (`kind` "command") and the plugin hands it to ai-most as `confirm.NoGrant` so the role reads why; a general refusal stays silent; an ai-most without `NoGrant` stays silent as before.
For a run the plugin owns the clocks are the plugin's too ("The plugin's clocks" below) and the timer of `aipb` does nothing for it; for a run that is still the local journal's the timer of `aipb` stays the working path, and the fallback for a person without the plugin (`openspec/changes/playbook-mattermost`, Decision 13).

## Requires ai-most

Delivery to an actor, chat posts and the person's buttons all go through the CLI of [ai-most](https://github.com/lucard17/ai-most), `aimost`.
Nothing else is called: this repository does not import `ai-most-agents` or any other session tooling.

`aimost` is optional at runtime.
Without it a playbook can be drafted, checked, agreed in the terminal and marked by hand; nothing is delivered, and the log (`playbook.log`) says so once per actor.
A step that could not be delivered is not recorded as told, so the next pass of `aipb playbook watch` tries again.

What is asked of ai-most:

| Need | Command |
|---|---|
| tell an actor | `aimost inbox put <actor> <text> --from ai-playbooks --kind message` — ai-most wakes the actor |
| the playbook's thread | `aimost post --new-thread`, `aimost post --thread <id>`, `aimost inbox follow` |
| the person's button | `aimost confirm --spec -` |
| the inbox mode of an actor | `aimost inbox mode <role> <mode>` |
| the caller's name | `aimost inbox name <session id>` |
| does this actor exist, can it be woken when closed | `aimost inbox known <role>… --json` — one array, an object per role in argument order: `role`, `inbox`, `in_registry`, `relaunch`, `adapter`, `has_resume_session`, `wakes_closed` (parsing also accepts an object keyed by role or one object per line) |
| is this login a bot of the chat (to show an actor as `@<login>`) | `aimost who <login>` — asked as the role the tool posts as; only an exact row `@<login> … [bot]` counts, and a chat that did not answer leaves the plain name |
| the plugin's routes (share, runs, marks, mandate, health) | `aimost api <method> /plugins/ai-playbooks/…` |
| a post with no mention of its own | `aimost post --plain` |
| is a session alive (optional, not in ai-most yet) | `aimost inbox alive <name>` — exit 0 alive, 1 not |

An actor ai-most does not know (no inbox, not in its registry), or whose name it refuses as a role name (exit 2, "bad role name"), fails the check, whatever a role file or the configuration says; people (`playbook.people`) are not ai-most sessions and are not asked about.
For a concept's `by:` roles the plugin decides when the playbook goes to it (it is shared, or the ai-most default connection the share would use is set): `GET /api/v1/playbooks/{name}/roles?names=a,b,...`
answers for 1 to 50 names, as the playbook's owner (for a new playbook, the calling bot's owner), whether the authority check accepts each — `known` and a reason (`no such account`, `a person`, `a bot of another owner`) — to a bot that may publish the playbook (403 otherwise); ai-most is not asked.
When the plugin has no such route or does not answer, the local check stays as before and an unknown role is a warning that the plugin could not be asked (printed on check, show, ask/approve, share and the other check callers), because the plugin checks again at the request; with no connection nothing changes, and a person of `playbook.people` in `by:` stays an error.
An actor that exists but would not be woken when closed passes with a warning line per actor, shown to the person before they agree.
If this ai-most has no `inbox known`, or does not answer for a role, one warning line says that it cannot tell whether actors can be woken, and the check never fails on that.
Without `inbox alive` a step that lists several performers goes to the first listed one only (the others can still `take` it), and a stop notice is not sent to a previous holder; the curator is told either way.

The posts of the timer and the prompt hook come from an ai-most role, `ai-playbooks` by default (`playbook.bot`).
That role must exist in ai-most, with a bot of its own — create it with the `ai-most:new-bot` skill (`/ai-most:new-bot ai-playbooks`; the request goes to the admins and the token comes back by itself).
Without it `aimost post` refuses (exit code 3, "no bot") and those posts do not arrive.

## Install

As a Claude Code plugin, from a checkout:

```bash
claude plugin marketplace add /path/to/ai-playbooks
claude plugin install ai-playbooks
```

The plugin brings the `/playbook` skill and the prompt hook that applies the person's `/playbook agree …`.
The CLI runs from the checkout; link it onto the `PATH`:

```bash
ln -s /path/to/ai-playbooks/bin/aipb ~/.local/bin/aipb
```

## Use

```bash
aipb playbook new <name>            # a block template to fill in (or --from <file>, --run <dir>, or --concept <f> --values <f>)
aipb playbook check <name>          # what keeps it from being agreed
aipb playbook show <name>           # the playbook, the marks, the agreement
aipb playbook start <name> <n>      # an actor starts its step — only inside the agreed playbook; <n> is the step's code, e.g. 0200-install — Install the plugin
aipb playbook wait <name> <n> --why "<the condition that does not hold yet>"   # its require is not met yet: the step waits, start again when it holds
aipb playbook skip <name> <n> --why "<why the step is not needed>"   # the step is skipped, the next goes on; its else is not run
aipb playbook done <name> <n> --proof "<link, number, output>"
aipb playbook ask <name>            # ask the person for the agreement with a chat button
aipb playbook set-value <name> NAME=value   # change a value of a run in place; the approver agrees the values
aipb playbook relocate <name> --run <dir>  # the files moved: re-point the registration (--concept <f> --values <f> for a pair)
```

When a person's step becomes ready, `aipb playbook watch` (the timer pass) orders its Done / Cannot card in the playbook's thread itself, once per step and agreed content, through a detached `aipb playbook ask <name> <step>` (for example `0200-install` — Install the plugin); the plain "type /playbook agree" line stays beside it.
A step is named to people by its code and its `say:` line — `0200-install` — Install the plugin — in card titles, notices, posts and messages, never by its bare id; the `say:` line is not part of a step's fingerprint, so fixing it keeps the marks.
The command block of a card of a run the plugin keeps (`mark run <run> step <step> <act>`) stays exact: the plugin reads the press by it.
In a command example the step is explained in words: `aipb playbook start run-0123456789ab 0200-install` starts the step `0200-install` — Install the plugin.
ai-most counts the press of any of its [confirmers](docs/glossary.md#confirmer), so a press by someone other than the step's person marks nothing and a fresh card for the person follows (at most three times).

An actor that does not need its step (the value says yes, the host is already on the pin) skips it with `aipb playbook skip <name|run-id> <n> --why "…"`: the step is skipped, the next ready step goes on and its `else` is not run; a Confirm step is skipped without a go, and a condition, a person's step and a recovery cannot be skipped.
A short ordinary step needs no `start`: `done --proof` or `fail --why` is its first mark from wait, with the checks of a start (its predecessors and its window); a Confirm step and a condition still start with `start`.

A block playbook names its steps `nnnn-name` (four digits, a dash, a lowercase name: `0100-compose`; leave gaps to insert steps).
A block playbook may repeat a body by a condition: `while <id>: <condition>` checks before each pass, `do <id>: <condition>` runs the body once first; both take `who:`, `say:`, optional `after:`/`within:`/`not-before:`/`not-after:`, a required `max: <N>` safety fuse, an optional `else` (`rollback (…)`, `stop` or `run <recovery>`) and a `body` block.
The condition's actor answers `aipb playbook decide <name> <id> yes|no --proof "…"` (yes — another pass, no — leave the loop); after `max:` passes the `else` fires, or with none the run stands in the plugin (✅ more passes, ❌ stop) and stops in the local tool.
Loops do not nest; a loop inside an `if` branch is allowed; `for` is unchanged.
A step id may be nested, `nnnn.nnnn-name` (`0300.0100-compose`).
`aipb playbook check` (and so `ask`, `agree`, a changed playbook) refuses any other id, and a step's name inside a text is written in backticks too — a bare one is refused.
A playbook already agreed or running with plain ids is read as before (`show`, `ls`, `start`, `done`, `fail`, `stop` work); only `check` fails on it, with "rename the steps and agree the playbook again".
A step of a block playbook carries `say:`, one line for the person (at most 100 characters, no command, no step name); a card is the step's name and that line as written, the same bytes for the same playbook, and the whole text of the step goes into the playbook's thread in a code block.
A running playbook without `say:` needs an edit and a new agreement; the marks of its steps stay, because the line is not part of a step's fingerprint.
The Step cell of a table playbook is judged by the same rule as a card's line: a cell that reads as a command, or a line over 200 characters, is refused by `check` and `ask`.
`aipb playbook show <name> --card [<step>]` prints exactly what the local `ask` would send (the posts of the thread, the card and the check of the card; a shared playbook's agreement card is built for the server's page); `ask` refuses a card that breaks a rule and says which step and which rule.

### A step chosen by the values of a run

A `step` or `recovery` block may carry `when: <condition>`: a condition on the values of the run, evaluated when the playbook is expanded from its concept and values — no actor decides it, and it costs no `decide`.
One line: `when: ROLL_MAIN=yes`, `when: TIER in (main, staging)` or terms joined by `and` (`when: ROLL_MAIN=yes and TIER in (main, staging)`; the keyword `and` is lower case).
`NAME` is an upper case value name of the run, written literally; values are not substituted into `when:`, a placeholder `${…}` is refused, and so are `!`, `not` and `or`.
A literal is a word of letters, digits and `._:/@+-` and is compared exactly with the value.
A step whose condition is false is removed whole from the playbook text that is agreed, posted, rendered and executed; a kept step carries no `when:` line.
The skipped step's id stays reserved (steps are not renumbered); an `after:` that names a skipped step is replaced by the skipped step's own `after:` list, transitively (so the order through it holds and `noreturn` still applies), and the skipped step's `not-before:`/`not-after:` window does not apply; a kept step whose `else run` names a skipped recovery is refused, as is a `noreturn` of a skipped step.
`when:` stands only on `step` and `recovery`, never on `if` or `for` (a step inside a `for` body is kept or skipped for every iteration alike; a `for` whose body is all skipped is dropped, and an `if` whose branches are all skipped is dropped with its `after:` passed through the same way).
A run where every step is skipped is refused (`every step is skipped by the values`); a plain `playbook.md` with no values refuses `when:`, and a playbook that still carries `when:` is refused by `share` and by the plugin.
A `when:` naming a value not in `values.env` is an error naming the value and the line; a `when:` field found only after substitution (a placeholder in the step header, or a value in the condition) is refused, never evaluated.
A recovery used by an optional step needs the same `when:` as that step, or `check` refuses it as never run.
In a concept with `autorun:` a `when:` name is bounded by the same `autorun values:` as the value, and under an `autorun values:` (or `Bounds:`) line a literal must lie inside the bound of its name.
The autorun skeleton allows a `when:` step to disappear whole (and an `if` whose branches all disappeared) and refuses any other change of a kept step, expecting the transitive `after:` replacement.
Values in `values.env` may not hold control characters or line separators (`Cc`/`Zl`/`Zp`).

A playbook is written in the table of the template, or as blocks: a [concept](docs/glossary.md#concept) with `${NAME}` placeholders, shared as a [template](docs/glossary.md#template) that every run gives its own values to, or plus the `values.env` of one [run](docs/glossary.md#run), read in place and agreed together.
A template is made with `aipb playbook new <name> --concept <file>` (no values file, or one with no value in it): its text is the concept with the includes spliced in and the placeholders left as written, its agreement is the agreement of that text, and a run of it takes all its values.
`aipb playbook new <name> --from <file>` takes a plain playbook only; a file with `# include:` lines is refused with the way to make a concept.
The agreement of such a playbook is two: the concept (with its includes and the files beside it) and the values of the run (`values.env`, the README and the other files of the run folder); a run needs both, an edit of the values withdraws only the second, and an agreement made before the split counts as both.
`aipb playbook case <dir> --concept <file> [--values-json <file>|-] [NAME=value …]` writes a run folder so nobody writes `values.env` by hand: the values come from a JSON object (a script's output, or `-` for the standard input), the arguments override them, each is quoted so the reader returns the same string, and a value with a line break, a placeholder without a value or a value the concept does not use is refused before anything is written; `--force` replaces an existing `values.env`, an existing README stays.
It writes no state and needs no chat; the next command is `aipb playbook new --run <dir>`.
Example: `aipb playbook case work-plans/move/runs/20261215-1000_move-app --concept work-plans/move/playbook.md --values-json - HOST=host-b < gathered.json`.
`aipb playbook set-value <name> NAME=value` changes a value of a run in place, without a merge request, and prints the old and new value and the steps whose text changes; the steps that do not use it keep their marks.
`playbook.root` (a key under `playbook` of the user's config file only — not of a project file; an absolute path, `~` and `{data}` expand, `{project}` is refused) names the folder of playbooks and runs: a playbook whose files lie under it is registered relative to it and reads them through the setting, so moving the folder is one change of the setting; files outside it stay registered by absolute path, and without the key everything works as before.
`aipb playbook relocate <name> (--run <dir> | --concept <f> --values <f>) [--dry-run]` re-points one registration to files that are what the agreement holds — the same digest, or a digest that differs only by the repository paths of the files (a `git mv` inside the repository) and by the `# concept:` line of `values.env`, every other byte being the agreed one; then a carry-over record in the journal moves the agreement to the new digest and the marks follow (a shared playbook's agreement is the server's: nothing is carried, `share` runs again and a person agrees the new version).
Anything else that differs is refused naming the file, and `--dry-run` shows the verdict.
Renaming the concept file (`plan.md` to `playbook.md`) is such a move: the same bytes under either name in a fresh folder agree to the same text digest, but a commit that renames the file is a new version — agree again, or `relocate` for a local registration.
Nothing else changes: marks, shared flag and the person's agreement stay.
Run again with the files' current path under the root, it converts an absolute registration to the relative form.
The concept may bound a value with a header line `Bounds: NAME in (a, b)`; when `Approvers: ${APPROVER}` names a placeholder, the concept must bound it, so the approver comes from a set the reviewed concept permits.
The changed values are agreed by the approvers that stood before the change, and a step that is started and not done and uses the changed value must be stopped first.
The person agrees on the card that `aipb playbook ask <name>` orders in the run's thread in the chat.
The terminal is the fallback for an emergency, when the chat is unavailable: typing `/playbook agree <name>` after `show <name> --full` (or `/playbook agree <name> digest <12 hex>` of what was read; a playbook not shown is refused) — the plugin's hook applies it from the person's own prompt; no CLI command writes an agreement.
A playbook shared to the Mattermost plugin (`aipb playbook share`) is agreed differently: `aipb playbook ask <name>` orders a card of ai-most's edge in the playbook's thread, the person presses ✅ on it (laptop or phone), and the plugin checks that press on the server; the terminal does not agree a shared playbook.
The server's admin may also set the plugin setting `Confirmers` (logins, comma-separated): then a press agrees only if the person is on that list **and** on the playbook's `Approvers:` line (when the playbook has no `Approvers:` line, the owner of the name), so a bot that writes an `Approvers:` line cannot widen the circle; empty means no limit of the server's own.
A login the server does not know refuses every agreement until it is corrected.
That proof does not hold against a press made through the Mattermost API with a person's token, nor against a session that holds Mattermost server admin; on a personal install where the chat and the agents run under one OS user it is a conscious risk, and it is real on a separate chat server or with sandboxed agents.
The plugin's own chat phrases follow its setting `Lang` (`ru` by default, `en`; an unknown value gives `ru`): the cards it orders, the thread notes, reminders and nudges use it; command lines of cards, identifiers, API errors, pages and the settings screen stay as they are, and a press is accepted on a card drawn in either language.
A repair that should start by itself (an alert, a failed check) needs no button per run: the person gives a [standing agreement](docs/glossary.md#standing-agreement) to the concept once (`/playbook autorun <concept>`, their own prompt), the concept's `autorun:` block bounds who may start a run, which values it may take, how many runs per period and whether a run needs a go card, and a run created by a listed bot inside the bounds is agreed by it.
The block's lines are `by:`, `values:`, `limit:` (required: `N per <m|h|d>` — the limit counts runs that took place (their go given or `go: none`), not requests that never began — or `none` — no limit on runs or drafts, each draft is announced), `go: none` (a run a listed role starts under the standing agreement begins at once without a go card; a person's Start on the same playbook still gets its go card; the header `Go: none` is unchanged) and `term:` (a duration at most `7d`; it is the longest term of the standing agreement, and the card offers the shorter steps of the ladder `30m, 1h, 2h, 4h, 8h, 12h, 1d, 2d, 3d, 7d` with the full term last).
A `tags:` header line of a concept names its tags (lowercase names separated by commas, at most 16) and is part of the concept and its digest.
Anything outside the bounds stays a draft for the person; an edit of the concept or of the files beside it withdraws the agreement; an agreement with a term ends by itself when the term is over (the refusals say it has expired, and a person gives it again).
### The card in chat

`aipb playbook ask <name>` first posts the playbook into the run's thread as markdown, then the short card that asks for the agreement.
The post is the playbook as a person reads it: its title and goal, the values of the run (a value whose name holds `TOKEN`, `KEY`, `SECRET` or `PASS` shows as `(secret)`, wherever it was put into a step), then every step in order with who does it, what it does, "done when" and "if not".
The person agrees to what they read there; nothing else is needed — the Mattermost plugin is not required, and a shared playbook gets the same post before its card.
The card is the question (`agree to playbook <name> @<digest>: <title>`), one line that points at the post, and the link; for a shared playbook its command block, which the press is read from, is unchanged (a local card carries no command block: `aipb` checks the press on this machine).
A long playbook goes in several posts, split at step boundaries (each under about 15000 characters); no step is ever left out.
If a post does not reach the thread, no card is sent and the command fails: a person never agrees to a playbook they were not shown.
The words of the playbook are shown as written: a secret is masked before anything else is done to the text, markdown marks are escaped, `@name` gets a zero-width space so that it notifies nobody, and a field of several lines is a fenced block (or, when it holds a line that starts a fence itself, a quote with every mark escaped).

The last line of the last post and of the card is a link to the concept file (`playbook.md`, or `plan.md` as the old name) at a commit in the web UI of the git host, labelled `<file name> at commit <short sha>:`, when the file lies in a git repository whose `origin` is a GitHub- or GitLab-style remote and the file is committed with no change.
It is built from `git remote get-url origin` (ssh and https forms; credentials and an ssh port never reach the link): `https://<host>/<owner>/<repo>/blob/<sha>/<path>`, or `https://<host>/<group>/<project>/-/blob/<sha>/<path>` for a host with `gitlab` in its name; the key `playbook.web_url_style` (`github` or `gitlab`) overrides the guess.
`<sha>` is the last commit that changed the file.
The tool compares the bytes of the file it read with the blob of that commit (not `git status`, which an `assume-unchanged` flag can fool); any difference, or a values file, README, include or other file of the playbook that is untracked or differs from its commit, gives no link and no error.
Every git call runs with the repository's own program hooks switched off (`core.fsmonitor`, `core.hooksPath`), no `GIT_*` variable from the environment and a timeout.
The link shows that file only: the includes, the values and the files beside it are at that commit what was committed then, which can differ from the agreed ones when they were committed later, and a commit that was never pushed is a 404 for everyone else.

### A run asked for from Mattermost

For a playbook shared to the plugin a run is **asked for**, not made on a laptop: a person on its `Approvers:` line presses Start on its page (the page asks for the values of a concept: a [template](docs/glossary.md#template) needs all of them, and the go card names every one, one quoted value to a line, and what they do — the steps that run, the steps they leave out — before the approver presses it, whatever `Go:` says), or the bot of a role the concept's `autorun:` block lists in `by:` runs `aipb playbook new --run <dir> --thread <id|link>` (it prints "waiting for go" and makes nothing local).
A role with no run folder asks with values on the line: `aipb playbook run <playbook> [NAME=value …] [--values-json <file>|-] --thread <id|link> [--on <n> --since <dur> --seen <dur>] [--json]` — the arguments win over the JSON, a value of a secret name is refused, nothing is written here, and the plugin's refusal is printed as it said it.
`--thread` is required: the id of the post the thread starts at, or the chat's link to that post.
The [run](docs/glossary.md#run) is the plugin's and has no local record: its steps are marked by its id — `aipb playbook start <run-id> <step>`, `done <run-id> <step> --proof …` (also `fail`, `take`, `stop`, `wait`, `skip`, `decide`) — and `aipb playbook show <run-id>` reads it; the plugin judges every mark and its refusal is printed as it said it; `start` by run id of a Confirm step asks the person's go card itself, as one by playbook name does.
The go card names the step by its code and its `say:` line before the act's suffix: ``step `0200-install` — Install the plugin of playbook <name> — run <run>, step <step>``.
The actor is the role it runs under or the login of its bot.
The plugin checks who asks, the bounds of the block, its `limit:` (or `limit: none`) and `go: none`, makes the run, and its own bot orders a card of ai-most's edge in the run's thread, addressed to the approvers who are also on the server's `Confirmers`.
The first ✅ of one of them starts the run and mentions its first actor; a ❌ that came first declines it; a card for a version that is no longer the one in force is closed as stale.
When a newer version of the playbook arrives while a run is under way and the steps done or in hand are the same, the plugin's bot orders a [re-agreement](docs/glossary.md#re-agreement) card in the run's thread: ✅ moves the run to the new version with its marks kept, ❌ or no press leaves it on its version (a Confirm step asks its go again).
A playbook may say `Go: none` (no card) and `Lock: <name>` (one run at a time per lock: the others queue in the order of their presses, `Go: none` too, and start when the lock is free and their agreement is still current).
A concept's `autorun:` block may say `go: none` too: a run a listed role asks under the standing agreement begins without a go card, as `Go: none` (queued behind its lock too, and not held by quiet hours); a person's Start on the same playbook still gets a go card.
A concept may also carry a `start:` block, outside the table and the fence, naming the conditions on which a run starts on its own: one or more `on:` lines (one line of prose each, 1 to 200 characters, a command may stand in backticks), `for:` (how long the condition must hold before a run starts), `within:` (how old an observation of the condition may be) and `repeat:` (how long the playbook starts no run on its own after one, whichever condition is named), each a duration from 1m to 7d.
The block belongs to the concept file itself and needs an `autorun:` block; it is part of the concept and its digest, the standing agreement card names the conditions, and a local `/playbook autorun` refuses such a concept (the plugin checks the conditions under the standing agreement).
A role asks for a run with `--on <n> --since <dur> --seen <dur>` (the number of the condition, how long it has held and how long ago it was seen), on `aipb playbook run` or `aipb playbook new --run`; the plugin refuses a request without them, one that is too young or too stale, and any other start on its own inside `repeat`.
A playbook may also say how long its cards can be pressed: `Go within: <duration>` (the go card of a run), `Agree within: <duration>` (the agreement card of a version), and a step's own `within:` is the life of that step's person card.
A duration is `30m`, `2h` or `1d`, from `1m` to `7d` (the most ai-most gives a card); `check` refuses any other.
The tool and the plugin send the life with the card as its `ttl`, so the card is not closed after ai-most's own 15 minutes, and the wait of the call is never longer than the life.
When the playbook says none: in the tool a go card takes `playbook.ask_timeout` if set (30 minutes if not), its other cards `playbook.card_timeout` (two hours); a setting under a minute or not a number gives that default; in the plugin a go card and a stood run's card take `GoWithin` (30 min) and the agreement card `CardTTLHours` (2).
In both a step's card without a `within:` of its own takes the playbook's `Go within:` first.
A card shorter than twice the reminder interval is reminded at half its life.
A step may say `not-before:` and `not-after:` (a time such as `03:00 UTC`, a date before it for a particular day, a zone after it, or a `${VALUE}` of the run): the step is not ready before the first, and it is not started after the second, by the plugin or by a local `aipb` alike.
A time with no date is on the day of the go, read in its own zone; with no zone it is UTC.
A playbook may say `Night: go`: without it the go card of a request that comes in the plugin's quiet hours waits for their end.

Every run belongs to a thread that its starter names: the starter opens the thread in the chat (for example the window thread of a working channel) and passes the id of its post (or of a reply in it, or a link to the post); the plugin's bot posts the `▶ Run … asked for by …` line, the go card, the reminders, the notices to actors and people, a refusal and a stop into that thread and never opens a thread for a run itself.
Without a thread no run is made; the bot must be a member of the thread's channel.
The plugin setting `RunChannel` is no longer used for new runs: it is still the channel of the plugin's own cards that belong to no run (the agreement card of a version read from git, and the post under which a requested archive or restore card is drawn).
Old runs keep the thread and the channel they have.

A concept with an `autorun:` block needs a **standing agreement kept by the plugin** before a role may ask for a run of it; the plugin never reads one from a person's machine, and does not copy the ones given under the local verb.
The plugin's own bot orders the card (`POST /api/v1/playbooks/{name}/standing/card`, `aipb playbook autorun-ask <name> [off]` asks it in the playbook's thread): an ask card when the block has `term:` (the person picks a shorter step or the full term; fewer than two options means a confirmation card naming the term), else a confirmation card.
When the agreement is given the plugin posts in the thread, mentioning the bots of the roles it is for, what they may do now and how to withdraw it; the [withdraw card](docs/glossary.md#withdraw-card) (an ask card, `keep the agreement` recommended or `withdraw the agreement now`) is ordered only when asked for — by a person with "Request withdraw" on the agreement's page, or by an agent with `aipb playbook autorun-ask <name> off` — and lives what is left of the term, none more than a week.
An agreement with a term shows in the history as `expired` once the term is over.
The agreement has its own page `/plug/ai-playbooks/permission/<id>` (`GET /api/v1/permissions/{id}`): who gave it, its term, until when, its state, and its runs; the run page links the agreement it began under.
A role may also be given a **[grant](docs/glossary.md#grant)** on a set of playbooks for a term: a folder (`--folder playbooks/web-*`), a tag (`--tag <t>`, from the concept's `tags:`) or a list of names (`--name a,b,...`), at most 7 days.
The role's own bot orders the card in a thread (`aipb playbook grant-ask --role <role> --tag <t> --term 12h --thread <post>`; `… --off <id> --thread <post>` orders the withdraw ask card (a give orders none, its post mentions the role's bot, and a Confirmer can ask for the card with "Request withdraw" on the grant's page), which a Confirmer answers with `keep the grant` or `withdraw the grant now`), and the plugin orders it only for the role's bot, to the Confirmers who are approvers of every playbook of the set (none is 409; the withdraw card goes to every Confirmer), with the same term ladder (ask card) or a confirmation card.
The set is a snapshot of the latest digests at the time the card is ordered: an edit of a playbook of the set withdraws the grant for good and a playbook that appears later is not covered; a changed set closes the card ("order the card again").
A run a role asks under a grant carries `grant_id`, its marks pass while the grant is current and fail with 409 `agreement-ended` when it expires or is withdrawn, and a `go: none` run takes its mandate from the grant.
`aipb playbook grants [--role <role>]` lists the grants; a grant has its page `/plug/ai-playbooks/grant/<id>` (`GET /api/v1/grants/{id}`, list `GET /api/v1/grants`), and the run page links it.
Before this version is used, the operator lists the concepts that have a local one (`aipb playbook concepts`), and the person gives each again on its card: `aipb playbook autorun-ask <name>` orders the card in the playbook's thread (`… off` the card that withdraws it), the person presses it, and the plugin writes the row.
Only the card gives it; the old route that took a bot's press record is gone.
Any confirmer withdraws it.
A version that changes the concept, an include or a file withdraws it at once; until it is given again a role's request is refused with 409 naming the card, and an approver's Start waits for it.
When an edit ends an active standing agreement, the plugin orders the new version's consent card at once in the thread where the withdrawal is told and then posts one message there: the withdrawal says the new card is above with its link and the link of the diff from the agreed version to the new one, or says why there is no card (nobody can press it, the block cannot be read, no block any more, or the draw failed) and the command `aipb playbook autorun-ask <name>` to run; a failed draw never fails the publish.
There is one consent card per playbook: a second edit while the card is open closes it and orders the newest version, and `aipb playbook autorun-ask <name>` while an open card of the same digest exists gets that card back (`existing: true`, linked by the tool).
Concurrent publishes and card-open requests are serialized per playbook in the process, an older version's late withdrawal changes nothing, and the store keeps one open card's order per playbook (a drawn card whose order loses is closed).
Two hours after the consent card was ordered (or half its life when that is shorter: one hour for the default two-hour card), once, a post in its thread reminds the approvers it was addressed to and the roles of `by:` with a link to the card, unless the card was pressed, closed or expired or the digest is agreed.

#### Archiving a playbook and cancelling a run

Nothing is deleted from a page, and a page never decides.
Both ends below are a person's press on a [card](docs/glossary.md#cancel-and-archive-cards) of ai-most's edge: the session orders the card and carries the pressed record to the plugin, which checks the press on the server and writes the row.
`aipb playbook archive <name>` orders the card that **archives** a shared playbook (`… off` the card that brings it back).
`aipb playbook archive <name1> <name2> … [off]` does the same for 2 to 30 playbooks on **one card** with a command line per name: one press by a person who may press it for every one of them changes all of them or none (a name already in that state is left out and named).
In a list, the last word of the names, when it is `off` or `on`, is the state: a playbook named like one of them is given first or followed by the state (`archive on old-two`, `archive old-two on on`).
The command says where the card waits, who may press it and how long it lives before it waits; a name with no approver says no approver is set and never names the plugin's bot.
The press is of a person on its `Approvers:` line, or of the person the name belongs to, and of the server's `Confirmers` when they are set; a card made for an older version of the playbook is refused, and a press is valid only for the state the playbook is in now (a card gives one act, and a press made before the last change of the state gives none).
A playbook read from git has the plugin's own bot as owner and no person: its card may be sent by any bot and is pressed by a person on its `Approvers:` line (the playbook must name them).
An archived playbook is hidden from the Playbooks tab (its page and the link of every old run still work; the chip "Archived", `?archived=1`, lists them; `?archived=0` is the default and `?archived=all` lists both), takes no new run from an approver's Start or a role's request (409 naming the command that brings it back), and its standing agreement is paused until it is brought back; a run under way goes on, and its versions, runs and history stay.
A run asked for before the archive that has not begun does not begin either: its go is refused and its card closed, and bringing the playbook back asks for the go again.
A mirror run (one the tool keeps on a machine and the plugin only mirrors) is not blocked by the archive.
`aipb playbook ls` shows no archived playbook unless `--all` (it says how many it left out), and `aipb playbook concepts` marks an archived concept.
`aipb playbook cancel <run-id> --why "<the reason>"` orders the card that **cancels a run as a whole**: a run of the plugin that has not ended, whether it waits for its go, queues for its lock, runs or stands.
The press is of a person on the playbook's `Approvers:` line, the person the name belongs to, or the person who asked for the run (also one who pressed Start, and for a playbook from git), and is checked as above; the card names the run and the reason, so the reason cannot change after the press.
On the press the run is in the final state `cancelled` (shown as finished, with its own badge): its page says who cancelled it and why, no step starts, its lock goes to the run behind it (a handover that fails is logged and tried again on the next tick), its go card and stand card are closed, its reminders stop, and the thread's post mentions the bot of the step in hand.
A run that is over, or a run the tool keeps on a machine (`aipb playbook stop` ends that one), is refused.
A run that waits for its go (`requested`) is withdrawn by the bot that asked for it, with no card of a person: `POST /api/v1/runs/{run}/withdraw` with the reason (`{"why": "…"}`, one line of 1 to 200 characters) closes its go card, puts the run in `cancelled` with who and why and removes its clocks; another bot (of the same owner too) and a person are refused, and a run a person started with Start goes on the person's card.
`aipb playbook cancel` does this for a requested run and falls back to the person's card when the server refuses the withdraw.
From the page, a person on the approvers' list (or the person who asked for the run) may ask for either card without a terminal: the run page and the row of a run that is not finished have "Request cancel…" (with a one-line reason), a playbook's page has "Request archive" or "Request restore".
This only orders the card: the plugin's bot draws it in the run's thread, the page says "a card was sent to the approvers in the thread" with the link and changes nothing, and the act happens on a press, by the path above.
Every page has a "Share" button that copies the address of the page as it is in the bar, with its filters, page and chosen step.
The pages live only at the centre route `/plug/ai-playbooks`, opened by the Playbooks icon in the right-hand rail (the app bar; the channel-header button where a server has no app bar).
An old address under `/aipb` is replaced by the same page under `/plug/ai-playbooks` with its query and hash kept.
The page fills the centre column and shrinks beside an open thread panel; its tables turn into lines when that column is narrow.
A playbook is removed completely only by the operator of the plugin, in its database: ask the operator.

#### The plugin's clocks

The plugin keeps the time of its runs; `aipb playbook watch` does nothing clock-like for a run of the plugin, and a closed laptop stops nothing.
Every `TickSeconds` (30), on one node at a time, it fires what is due, once: the go card is reminded after `RemindEvery` (1 h, doubling, three times; at half of the card's life when that is shorter) and the run lapses after its go card's life (the playbook's `Go within:`, else `GoWithin`, 30 min) if nobody pressed; a step with a window is called at its `not-before:`; a ready step whose actor does not start it is mentioned again after `ReadyWait` (15 min, doubling up to half an hour, six times); a started step past its `within:` is told to the curator and its holder is asked after it; a queued run starts when its lock is free.
The actor of a step may pause its reminders (the nudges of a ready or overdue step and the stand that ends the chain) for 1m to 4h with `aipb playbook pause <run-id> <step> --why "<…>" --for 30m`; a mark of the step lifts the pause.
Every card the plugin orders carries its life as the `ttl` of its spec: a go card its playbook's `Go within:` else `GoWithin`; a stood run's card the step's own `within:` else the go card's life; the agreement card of a version from git its playbook's `Agree within:` else `CardTTLHours` (2; 1 to 168, a week is ai-most's limit; another value gives 2).
After a pause of the plugin each overdue clock fires once, not once per missed period.
The watchdog looks at every run that is running on each tick: when its step in hand, taken or not, has had no mark for its own `within:` (else `StepStaleAfter`, 24 h by default; from the later of the moment the step became current in its round, the go of the run and the opening of the step's window; a pause of the reminders does not silence it), the plugin posts once in the thread, mentioning the starter, the actors and the approvers who confirm, and orders one ask card (the [watchdog card](docs/glossary.md#watchdog-card)) to them: keep waiting, postpone for 1h, 4h, 1d, 3d or 7d, or end the run — only a person presses it.
With no answer the card lives `min(StepStaleAfter, 3d)`, the next ask comes three days after the previous one, and from the third ask the channel `RunChannel` hears it too, and from the sixth ask the gap is a week, so it is once a week until a person presses; when nobody can be asked the channel is told at once; a new step in hand closes the card.
A run only mirrored from a local journal gets no card and is shown as "abandoned" when it is stale.
`aipb playbook check` warns of a step with no `within:`.
When the waiting ends with nobody answering, or a window passes with its step not started, the run **stands**: a mark, not an end.
The curator is told, a card asks the approvers (run the step now, wait once more or stop the run), the run keeps its lock, and any later mark returns it to `running`.
The plugin writes to people in the run's thread, never in a direct message, and holds no notice back by a count of posts: what addresses an actor is a new post with a real mention.
Set `QuietFrom`, `QuietTo` and `QuietZone` so that nobody is woken at night: reminders to people wait for the end of the quiet hours, agents are still called and windows still open.
If the clocks stop ticking the page of the plugin says so.
The example concept of a back-end rollout in a window, with its run, is in `docs/examples/backend-rollout/`.

#### Playbooks from git

The plugin can read its playbooks from one repository of GitHub or GitLab instead of from `aipb playbook share`.
Set `SourceKind`, `SourceRepo`, `SourceToken` (a read token for that one repository), `SourceHookSecret`, and if needed `SourceBaseURL`, `SourceRef` (default `main`) and `SourceRoot` (a folder; the plugin reads nothing outside it).
The repository's webhook (a push event) goes to `<server>/plugins/ai-playbooks/api/v1/hooks/git`, signed with the same secret; a poll every 15 minutes covers a lost webhook.
A folder with a `playbook.md` (or `plan.md`, the old name) that is a playbook — it has a `# Playbook: <title>` line or a `playbook` block — is a playbook (an ordinary document called `playbook.md` is left out; two playbooks of both names in one folder are refused; a commit that renames the file is a new version, so the person agrees again), and so is a run folder (`values.env` with a `# concept: <path>` line) with its concept, includes and files; the folder's name is its name and the folder above it is its category.
A merge that changes a playbook makes its next version, ends the agreement of the old one, and the plugin's own bot orders the agreement card in the channel `RunChannel` names, to the playbook's approvers; a run under way keeps its version, unless its done and in-hand steps stay the same: then a re-agreement card in the run's thread moves it to the new version when pressed ✅ (with `Confirmers` set).
A merge that changes none of its files makes nothing, a commit is imported once, and a ref that went back or was rewritten holds the import ("history rewound") until a system administrator re-imports; no version is ever deleted.
A name from git belongs to the repository: `aipb playbook share` of it is refused.
The playbooks page shows the state of the import, what was not taken and what is gone from the repository; a repository that cannot be reached stops no run, and the poll tries again with a longer wait each time.
The token and the secret are plugin secrets: no page or message shows them.

#### Links

A card, a notice or a message about a shared playbook or its run ends with the link to its page, so that a person reading the chat can open it: `<site>/plug/ai-playbooks/<name>` for a playbook and `<site>/plug/ai-playbooks/run/<id>` for a run (the site is the chat server's site URL setting).
The link is the last line of a post or of a notice to an agent, the last words of a card's text, and a `link:` line in the output of `aipb playbook show` and `start`; it is never inside a card's command block.
It appears in the posts of the plugin's bot (the `▶ Run` line in the thread the starter named, the go card and its reminders, the lapse, a stand and its card, the notices of the clocks, the notices to people) and in what the tool says (the agreement card and the standing-agreement card, the notice to the next actor, the person's step card, the reminders and the overdue notice, the line of a request).
A text about a run links the run; one about a playbook with no run yet links the playbook; a playbook that was never shared has no page and gets no link.
When the server has no site URL set, or one that is not a plain `http` or `https` address (a user name, a space or a mark such as `;` in it) or makes a link over 200 characters, there is no link at all, never a relative one: set `SiteURL` in the server's settings.
A run whose journal the plugin has not taken yet (it was down) is not linked: the text links the playbook.
The tool learns the site from the plugin (its health route), once per run of a command.

`aipb playbook` lists the rest (`fail`, `take`, `stop`, `decide`, `verify`, `render`, `watch`, `thread`, `concepts`, `archive`, `cancel`, `pause`).
Before the agreement the check, `show`, the chat button and the terminal answer each name, per actor, what ai-most says about waking it when it is closed.

The behaviour is specified in `openspec/specs/playbook/spec.md`; the vocabulary in `docs/glossary.md`; the manual is [docs/guide.md](docs/guide.md).

## State and configuration

| What | Where |
|---|---|
| playbooks and their journals | `$XDG_STATE_HOME/ai-playbooks/playbooks/<name>/` (default `~/.local/state/ai-playbooks`) |
| log, undelivered marks | `$XDG_RUNTIME_DIR/ai-playbooks/` |
| user configuration | `$XDG_CONFIG_HOME/ai-playbooks/config.json` (default `~/.config/ai-playbooks`) |
| project configuration | `<project>/.claude/ai-playbooks.json` |

Keys live under `playbook`: `people` (logins of the people who agree), `owner` (the terminal's login for `/playbook agree` and for changing an approver's value; needed only when a playbook names `Approvers:` and `people` does not hold exactly one person — otherwise the terminal agreement is refused, and the refusal names this key and the file; set it in the user or the project file above), `remind_after` (seconds before an unanswered card is reminded in the thread, and between reminders; default 3600; a card with less than twice that to live is reminded at half its life, and never in the last tenth of it), `ask_timeout` (how long a go card can be pressed, seconds, a minute or more; default 1800), `card_timeout` (the life of the agreement card and a person's card, sent to ai-most as the card's `ttl` so the card says its own life and is not closed after ai-most's own 15 minutes; default two hours (a value under a minute gives that default); a playbook's `Agree within:`, `Go within:` or step `within:` wins; ai-most allows a week at most, so a larger value is cut to a week), `step_within` (the default time limit of a step), `channel` (the chat channel where the threads of the playbooks open, e.g. `playbooks`; without it a thread opens where ai-most puts a new thread (the bot's own place, which nobody else can read, and where the plugin's bot is no member), so set it — the tool says so in one line when it opens a thread without it; a playbook may name its own with a `Channel:` header line), `channels` (the allowlist of channel names a playbook's `Channel:` may use; `check` refuses any other; without the list only the form is checked), `bridge` (`false` keeps playbooks off the chat), `concept_dirs` (where `/playbook autorun <name>` looks for concepts, default `work-plans` in the project), `root` (the folder of playbooks and runs, see above), `web_url_style` (`github` or `gitlab`: the form of the link to the playbook file in the chat; without it, by the host's name), `lang` (`en`, the default, or `ru`: the fixed phrases the tool puts into chat for people — card texts, reminders, hand-over notices — in that language; commands, identifiers and the playbook's own words are never translated; an unknown value gives English), `bot` (the ai-most role that posts when no session speaks), `check_words`.

### Coming from ai-most-agents

On the first use, if `~/.local/state/ai-most-agents/playbooks/` exists and the new state has no playbooks, it is copied — never moved or deleted — and a marker is written (`aipb migrate` does it by hand).
The `playbook` section of `~/.config/ai-most-agents/config.json` is read as defaults for keys the new files lack, except `bridge`.

## The watch timer

`contrib/systemd/aipb-playbook-watch.{service,timer}` run `aipb playbook watch` every ten minutes: a step running longer than its limit is told to the [curator](docs/glossary.md#curator) (else the person), and a notice that could not be delivered is tried again.
The timer runs in no session, so its posts come from the ai-most role named by `playbook.bot`.

## Tests

```bash
PYTHONPATH=src python3 -m unittest discover -s tests -t tests
```

See `CONTRIBUTING.md` for the change flow and the mutation lists.

## License

MIT.
