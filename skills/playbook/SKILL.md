---
name: playbook
description: Work by an agreed playbook — draft a playbook of an important, easily checked piece of work across sessions (steps, who, done when, if not), get the person's one agreement, then do your steps without asking, with a proof for each, and the tool hands the work over. Use on "playbook", "agreed playbook", "/playbook", when the tool tells you "playbook X, step N is yours", or before multi-session work where every step's success can be checked. Also the person's terminal fallback `/playbook agree …` and `/playbook autorun …`: the hook has already applied it — relay its line.
argument-hint: "[agree <playbook> [<step>|<if> yes|no] | autorun <concept> [off] | free]"
---

# Playbook — one agreement, then no questions between steps

The full manual: [docs/guide.md](../../docs/guide.md).

`aipb` is this plugin's CLI. A playbook is `{data}/playbooks/<name>/plan.md` (`aipb playbook show <name>` prints it with
the marks; the file inside keeps its old name, `plan.md`). The working mode below is in force for the conversation this skill was
invoked into; `/playbook free` (the person types it) ends the mode there — from then on ask as you usually do. Nothing
about the mode is stored: it lives in this conversation only.

## The working mode
- While a playbook is agreed and you are working it: run its steps **without asking the person between steps** — the
  agreement was the confirmation. A merge, a rollout or a production write included when a step names it.
- Anything the playbook does not say (another merge request, another host, an extra change): **do not do it** —
  `aipb playbook stop <name> <N> --why "…"` and ask the person with a button (AskUserQuestion, or the bridge).
- Done with the playbook, or `/playbook free`: back to ordinary confirmations for everything.

## Where a run lives
A run lives in the plugin, like a job of a CI: the template is shared once, every run brings its own values. Do not make a run through git.
1. Share the template once: `aipb playbook new <name> --concept <file>` (a concept with `${NAME}` placeholders and no values), `aipb playbook share <name>`; the person agrees the text on a card in the thread (`aipb playbook ask <name>`).
2. Ask for each run with its values: `aipb playbook run <name> NAME=value … --thread <post>` (a bot role that the concept's `autorun:` block lists in `by:`), or a person presses Start on the playbook's page and writes the values there; the go card names every value.
3. The run folder (`case`, `new --run`) and the terminal `/playbook agree` are the fallback, for a playbook never shared or a plugin that cannot be reached; for a shared playbook (or a concept equal to one) they need `--local "<why>"` of at least 10 characters, the tool prints that the plugin path is the default, and with an autorun concept `--local` is the person's agreement path (no `--on`, `--since`, `--seen`). A template (a concept with a placeholder and no values) is never run, agreed or handed out by name here: ask the plugin. The reason of `--local` is told in the playbook's thread.

## The person's command (relay, do nothing else)
The ordinary way a person agrees is the card in the chat (`aipb playbook ask <playbook>`, below). The terminal is the
fallback for an emergency, only when the chat is unavailable: `/playbook agree <playbook>` (refused unless the playbook was shown in full — `aipb playbook show <playbook> --full` — or the person gives `digest <12 hex>` of what they read) is applied by the plugin's
`UserPromptSubmit` hook, from the person's own prompt: its result is in this turn's context as a line starting with
`⚙️ /playbook agree:`. **Relay that line in one or two lines and do nothing else** —
do not call tools, do not start steps yourself: the tool tells the next actor (you too, if the step is yours). No such
line in the context — the hook did not run (the plugin is not enabled here, or the text did not come from the person's
prompt). Say so and do nothing: an agreement only counts when the person types it.

`/playbook autorun <concept> [off]` is the same kind of command (its line starts with `⚙️ /playbook autorun:`): the person
agrees once that a concept — with its scripts — may start runs without them, or withdraws it. Relay it and do nothing else.

## Drafting (any session)
1. `aipb playbook new <name>`, then fill the playbook in — the template it writes is a `playbook` block (a plain table is written by hand; both forms parse and check): every step has an actor (a session name, a role, or a person),
   `after` (what it waits for), **a checkable result** (`ensure`: a number, a link, a `command`, CI green, merged, returns
   200) and `else` (`fix <N>`, `rollback`, `stop`). Work whose steps cannot be checked is not for a playbook.
2. `aipb playbook check <name>` until it is clean.
3. Ask the person to agree: show it in full (`aipb playbook show <name> --full`) and run
   `aipb playbook ask <name>` — the card in the run's thread in the chat (with ai-most installed) is the way. Only when the chat is
   unavailable, tell the person to type `/playbook agree <name>` in the terminal. Do not agree for the person — there is no such command (the one exception is a run inside a standing agreement, below).
4. A person's step is the person's to mark: the waiting session runs `aipb playbook ask <name> <step>` (the step's code with its `say:` line told beside it, e.g. `0200-install` — Install the plugin) — the person answers with a chat button and the
   answer is written into the playbook's own journal (this is how a playbook running on another machine gets its
   person's marks); only when the chat is unavailable, they type `/playbook agree <name> <step>` where the playbook's journal lives. The card's yes is "Done", its no is "Cannot": a "Cannot" of the step's person fails the step and its `If not` runs; an expired ask marks nothing.
   Who may agree to the playbook: its `Approvers: <login>, <login>` header line (default: `playbook.people`); the press of any one of them agrees, anyone else's agrees nothing. An unanswered card is reminded in the playbook's thread once an hour by `aipb playbook watch`.
   Where the playbook's thread opens: its `Channel: <channel>` header line (letters, digits, `-`, `_`, optional `~`; with `playbook.channels` set, only a listed one), else `playbook.channel`, else the bot's direct message. The line is part of the agreed text; `Channel: ${CHANNEL}` works in a concept without an `autorun:` block; with the block write the channel out (a value may stand only in `do`, `ensure`, `require`, and in a block also in `say:`, `not-before:`, `not-after:`).
   The plugin's own chat phrases (cards it orders, thread notes, reminders and nudges) follow its setting `Lang` (`ru` default, `en`); command lines, ids, logins and API errors stay English, and a press is accepted on a card drawn in either language.

## Blocks, conditions, loops, recovery (the second format)
For work that does not fit a table row write the playbook as blocks: a `## Proposal` (**Why.** **What changes.** **What
does not change.** **Risks.** **Rollback.**) and a fenced ```` ```playbook ```` block:
```
step <id> [confirm]
  who:     <actor>
  say:     <one line for the person: what the step does>
  after:   <ids>
  within:  30m
  require  <check before acting — if not met yet: aipb playbook wait <playbook> <id> --why "require: …", then start again when it holds>
  do       <hosts, files, commands>
  ensure   <checkable result: a number, a `command`, a link, a state>
  else     fix <N> (rounds of fixing THIS step) | rollback (<how>) | stop | run <recovery id>
if <id>: <checkable condition>   (who/after; then <body>; otherwise <body>)
for <var> in <items> [confirm]:  <body>   → steps <id>[<item>]; after: <id> waits for every iteration
while <id>: <checkable condition>   (who/say/after/within; max: <N>; else rollback|stop|run; body: <body>)
do <id>: <checkable condition>      (same fields; the body runs once before the first check)
recovery <id>                     runs only from `else run <id>`; the playbook stops after it
noreturn <step id>                past it no `else rollback` — the way back is a recovery
```
Name every step `nnnn-name` (four digits, a dash, a lowercase name: `0100-compose`, `0200-switch`; leave gaps to insert steps): `check` refuses any other id. A nested id `nnnn.nnnn-name` (`0300.0100-compose`) is read too.
A step's name in a text (Proposal, `require`, `do`, `ensure`, the text of a rollback) is written in backticks, as `0100-compose`; `check` refuses a bare one.
A playbook already agreed with plain ids is still read and run; only `check` (so `ask` and a new agreement) fails on it — rename its steps and agree it again.
**How to write a step.** `say:` is the one line the person reads on a card: what the step does, in plain words, at most 100 characters, no command (an executable followed by an argument anywhere in it, a flag, `--`), no step name, no back-tick, quote, `;`, `|`, `$`, `&`, `<`, `>`, `@`, `[`, `]`, `*`, `~`, `#`, `…`, no dash of the `—` kind, an invisible character or a line without a letter or digit; checked as NFKC reads it (`check` refuses a step without one, or two, naming the sign). Every field goes on its own line. `require` is what must hold before; `do` is the whole text for the actor — hosts, files, commands, as long as it needs; `ensure` is the checkable result; `else` is what happens when it is not so. A sample:
```
step 0200-roll confirm
  who:     builder
  say:     Roll release 1.2.3 to both hosts of the stage
  after:   0100-preflight
  require  both hosts are in the list of the stage
  do       One run of the roll playbook for the stage with the release 1.2.3.
           The command: `-t app -e release=1.2.3 --limit stage`.
  ensure   the run ends with 0 failed hosts and `deploy-map --hosts stage` shows the new release on both hosts
  else     run 0400-undo
```
A running or agreed playbook whose steps have no `say:` needs an edit and a new agreement; its marks stay with the steps, because `say` is not part of a step's fingerprint. A card is a function of the step's name and its `say:` alone: it says them as written, never cuts or rewrites them, and gives the same bytes for the same playbook. The whole text of the step (`require`, `do`, `ensure`, `else`) goes into the playbook's thread as written, in a code block, before the card.
`aipb playbook show <name> --card [<step>]` prints exactly what `ask` would send; `ask` does not send a card that breaks a rule (a bare or repeated step name, a cut command, a typographic hyphen, a long line, the raw `do`) and names the step and the rule.
A reusable playbook: a **concept** with `${NAME}` — shared as a **template** (`aipb playbook new <name> --concept <file>`: every run brings its values, see "Where a run lives"), or with the **values** of one run (`NAME=value`, `#` comments) —
`aipb playbook new <name> --concept <file> --values <file>` (read in place: the agreement is of the two files; an edit
of the concept withdraws every run built on it). Hosts and addresses go into the values, never into the concept. A file with `# include:` lines is a concept, not a `--from` plain playbook.
`${PLAN}` is built in: the name of the run.
Shared text (an access check every host move needs) lives in one file, pulled in by a `# include: <path>` line of the
concept: the text is spliced in at that line before the values are substituted, and its sha256 joins the agreement — an
edit of the fragment withdraws the agreement of every run that includes it. Depth 1: a fragment may not include. A
run folder (`values.env` + `README.md`, agreed together): `aipb playbook new --run <dir>`, `aipb playbook render
--run <dir>`. Every other file of the folder (a `scripts/` directory) is agreed too, as `file:<path>`: an edit, an added
or a removed script withdraws the agreement; `result.md`, logs and bytecode are not part of it, symlinks are refused.
A concept named `playbook.md` in its own folder agrees the files beside it too (`work-plans/<plan>/scripts/`, as
`concept-file:<path>`, `runs/` excluded): an edit, an added or a removed file withdraws the agreement of every run of it.
A concept with another name owns no folder — `check` warns, and the neighbours are not agreed.
The agreement is two: the concept (with its includes and the files beside it) and the values (`values.env`, README, the files of the run folder); an edit of the values withdraws only the second.
To change a value of a run without a merge request: `aipb playbook set-value <name> NAME=value` — it prints the old and new value and the steps that change, the marks of the other steps stay, and the person (the approver that stood) agrees the values: `/playbook agree <name>` or `aipb playbook ask <name>`.
A step that is started and not done and uses the value is refused — `aipb playbook stop` it first.
A concept may bound values with a line `Bounds: NAME in (a, b)` (an `Approvers: ${APPROVER}` placeholder must be bounded by `in (…)`): a value outside the set is refused by `check` and `set-value`.
A step that runs a script starts with `aipb playbook verify <name>` (read-only, exit 0 only while the files match).
`aipb playbook show <name> --full` prints the expanded playbook before the agreement — show it to the person in full; when the person asks to see a playbook, run the `--full` form (only it counts as read for the terminal `/playbook agree`).

A step may name several performers (`Who: a, b` — any of them may do it): the first to `start` holds it, only the holder
marks it; if the holder is gone another listed performer runs `aipb playbook take <playbook> <n> --why "<…>"` (check what
was already done before repeating anything). Locally a running Confirm step asks the person's go again; in a run the plugin keeps, take on a running Confirm step is refused (`the person's go is needed again for the new holder`) — the old holder goes on, or start a new version or run.

A loop condition (`while` / `do`, max N): each pass its actor checks it and answers `aipb playbook decide <playbook> <loop-id> yes|no --proof "<…>"` — `yes` starts another pass, `no` ends the loop and the steps after it go on; `max:` is only a fuse: when it is reached without `no` the loop's `else` fires, or with no `else` the run stands and a person presses ✅ to give it N more passes or ❌ to stop it (the local `aipb` stops at the condition for a person). Do not use a loop for a static list — `for` stays that. Nesting loops is refused; a loop inside an `if` branch is fine.
A condition: its actor checks it and answers once — `aipb playbook decide <playbook> <if> yes|no --proof "<…>"`; a
person's condition — the waiting session runs
`aipb playbook ask <playbook> <if>` and the person presses ✅/❌ (no press decides `no`; no answer marks nothing); with the chat unavailable the person types `/playbook agree <playbook> <if> yes|no`. The
branch not taken is skipped.

## A concept the person agreed to once (autorun)
A concept may carry an `autorun:` block in its own text, outside the table and the fence:
```
autorun:
  by:     <bot role>, <bot role>
  values: HOST in (host-a, host-b); SERVICE matches /[a-z-]+/; REASON any
  limit:  3 per 1d
```
The block is allowed only in a concept named `playbook.md` in its own folder.
Every value the concept uses must be named in `values:`; a value stands only in `do`, `ensure` and `require`, and in a block also
in `say:`, `not-before:` and `not-after:` (never in who, after, within, for, if, else, confirm, when, a table cell other than Done-when, the title), and its characters are
`[A-Za-z0-9._:/@,=+-]` (a space only in a value of an explicit `in (…)` list).
`aipb playbook concepts` lists the concepts, `aipb playbook show concept <name>` prints what the person agrees to.
The person gives the standing agreement once — `/playbook autorun <name>` (and `off` to withdraw it); a concept shared to the plugin has the card ordered by the plugin's bot in the playbook's thread (`aipb playbook autorun-ask <name>` asks for it; `… off` orders the withdraw ask card, answered `keep the agreement` or `withdraw the agreement now`; the block's `term:` is the longest term and the card offers shorter ones (with fewer than two options it is a confirmation card naming the term); giving it orders no withdraw card); an edit of the concept, an include or a file beside it withdraws it, and an agreement with a term ends by itself when the term is over (a refusal says it has expired — the person gives it again).
A role that needs many playbooks rather than one may be given a grant on a set for a term (at most 7d): a role's own bot orders the card in a thread — `aipb playbook grant-ask --role <role> --tag <t> | --folder <glob> | --name a,b,... --term 12h --thread <post>`, and `aipb playbook grant-ask --off <id> --thread <post>` for the withdraw ask card, which any Confirmer answers `keep the grant` or `withdraw the grant now`; the consent card is pressed only by a Confirmer who approves every playbook of the set. The set is a snapshot of digests: an edit takes a playbook out of it; `aipb playbook grants [--role <role>]` lists them and `/plug/ai-playbooks/grant/<id>` shows one with its runs.
You cannot give it: the person's verb is refused from a session started with `--agent`, `--bg` or `-p`, and from a background session.

If you are a named bot session whose **role** (its `--agent`) is in `by:` (any other session — or a person — uses the ordinary `new --run`) and a trigger woke you:
write the run folder with **only** `values.env` (a `# concept: <path>` line and the values; the reason of the run is a value too — no README, no other file),
then `aipb playbook new --run <dir> --thread <id|link> [--json]`: for a concept shared to the plugin, name the thread your starter opened (the id of the post the thread starts at, or a link to it); the plugin never opens a run's thread itself, and without one no run is made.
A concept with a `start:` block (a duty playbook) starts on its own only when you name its condition: `aipb playbook run <playbook> … --thread <id> --on <n> --since <how long the condition has held> --seen <how long ago you saw it>` (or `--on/--since/--seen` with `new --run <dir>`); without them, or before the condition has held long enough or after the observation is too old, the plugin refuses it.
Exit 0 — the run is agreed by the standing agreement (the person is told in one line) and you start its steps at once, as in "Doing a step".
Exit 3 — a draft: the reason is printed (out of bounds, limit reached, not listed, no standing agreement); the person agrees it as any run, and you do not start it.
Exit 1 — refused.
A person's step or a Confirm go inside such a run still waits for the person.

## Doing a step (the actor)
- Name a step to a person by its code and its `say:` line, never by the bare id: `0200-install` — Install the plugin. When you show a command, tell which step it is for: `aipb playbook start <run-id> 0200-install` starts the step `0200-install` — Install the plugin. A card's command block (`mark run <run-id> step <step> <act>`) stays exact — the plugin reads the press by it, a person does not.
- When the tool says "playbook <name>, step N is yours": `aipb playbook start <name> <N>` — `N` is the step's id (for example `0200-install` — Install the plugin). A run the plugin made has no name here: its post says "Run <run-id> … ready now", and every mark takes that id — `aipb playbook start <run-id> <N>`, `done <run-id> <N> --proof …`, `fail <run-id> <N> --why …`, `wait <run-id> <N> --why "require: …"` (the run id is `run-` and twelve hex digits; e.g. `aipb playbook done run-0123456789ab 0200-install --proof "ci/7"` finishes `0200-install` — Install the plugin). A mark refused with `the agreement of version N ended … a card to agree version N+1 for this run is in its thread` means the playbook changed while the run is under way: wait for a person to press that card in the run's thread, then repeat the same command (✅ moves the run to the new version and keeps its marks; a Confirm step asks its go again).
- If the reminders of a step get in the way of a clean turn: `aipb playbook pause <run-id> <N> --why "<…>" --for 30m` silences the nudges and the stand of that step for a while (1m to 4h; a mark of the step lifts the pause).
- A step whose `require` does not hold yet: do not stop it — `aipb playbook wait <name> <N> --why "require: …"` (or `<run-id>`); the step waits, the run stays alive, and you repeat `start` when the condition holds. It refuses outside the
  agreed playbook, before the steps it waits for, outside the step's window (`not-before:` and `not-after:`) or if the step is not
  yours — then do nothing and say so. A run the plugin owns mentions you when the step is ready, again if you do not start it, and
  the playbook stands (a person decides on a card) when nobody does.
- Inside the step do exactly what it says **without asking the person**. Do not ask "shall I go on?" between steps.
- Anything the step does not say: **do not do it** — `aipb playbook stop <name> <N> --why "…"` and ask the person with
  AskUserQuestion.
- Done: `aipb playbook done <name> <N> --proof "<link, number, output>"` — the tool tells the next actor itself. A short ordinary step needs no `start`: `done --proof` (or `fail --why`) may be its first mark from `wait`, with the checks of a start; a Confirm step and a step with `within:` start with `start`.
- If the work is not needed (the value says yes, but the host is already on the pin): `aipb playbook skip <name|run-id> <N> --why "…"` — the step is skipped, the next goes on and its `else` is not run. A condition, a person's step and a recovery cannot be skipped; a Confirm step is skipped without a go.
- Failed: `aipb playbook fail <name> <N> --why "…"` — it follows the step's `If not` (fix and start again, roll back
  and then `--rolled-back`, or stop).

## Curating a playbook (the session named in `Curator:`)
You do no steps. In a local playbook you get every mark and every stop, and `aipb playbook watch` tells you about steps
running longer than their `Within`; in a run the plugin keeps you are named in the overdue notice, the stand post and the
watchdog post — read the run from its page, the thread and `aipb playbook show <run-id>`. A step overdue: ask its actor what is going on (`aimost inbox put <actor> "<text>" --from <you> --kind message`); no answer by the next
notice — bring it to the person. A stop: find the cause (`aipb playbook show`, the proofs, the actor's output) and bring
the person the options with AskUserQuestion — "edit it and agree again" (draft the edit yourself) or "leave it stopped".
Keep one status post in its thread, edited in place. You cannot agree, start or mark steps — the tool refuses.

A step marked `Confirm`: `aipb playbook start` — by playbook name or by `<run-id>` — asks the person for the go first as a card in the playbook's (or run's) thread; the person answers its chat button; without the bridge (chat unavailable), for a local playbook the person types `/playbook agree <playbook> <n>`.

An edit of the playbook file after the agreement withdraws it: every start is refused until the person agrees again.
