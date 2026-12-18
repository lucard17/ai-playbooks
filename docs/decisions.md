# Decisions

Each entry: what, why, what it rules out.
Entries marked D carry the decisions of the playbook feature from `ai-most-agents`, where it began, under their original numbers; there the CLI was `aia`, here it is `aipb`.
Entries marked S are the decisions of the split.

## S1. A separate repository, MIT, local first — 2026-12-06

The playbook was a tenth of a session-layer plugin and shared nothing with it but a few helpers.
It now lives apart, with its history (the commits that touched its files, authorship kept), its own releases and its own state.
License MIT, like ai-most and ai-most-agents.
No remote until the maintainer says so.

## S2. ai-most is the only door — 2026-12-06

The playbook calls one external program, the CLI of ai-most (`aimost`), and nothing of the session layer: no import, no `aia`.
Every call is one function of `src/aipb/bridge.py`.
`aimost` is optional at runtime: absent, a step is not delivered, the log says so once, the step waits, and the next pass of the watch timer tries again.

## S3. Delivery is the inbox; waking is ai-most's — 2026-12-06

A step is handed over with `aimost inbox put <actor> <text> --from ai-playbooks --kind message`, without `--via`.
What happens next is ai-most's dispatch: a live idle session is nudged, a closed one is resumed if its registry entry says so, otherwise the owner is told that nobody can be woken.
The playbook no longer types into panes, resumes background sessions or starts roles itself.
It rules out starting a session that has never run: ai-most does not start one from nothing either.

## S4. Actors are checked against ai-most, and what it cannot tell is a warning — 2026-12-06

The check asks `aimost inbox known <role>… --json`: an actor with no inbox and no registry entry — or a name ai-most refuses as a role name — does not exist and the check fails, even if a role file or the configuration names it (the maintainer's rule: ai-most is the only authority on who exists; people are not sessions and are not asked about); one that exists but would not be woken when closed passes with a warning line naming ai-most's own text, shown to the person before they agree (the check, `show`, the chat button, the terminal answer).
Where ai-most has no such subcommand, answers with an error, or leaves a role out of its answer, one line says it cannot tell and the check never fails on that.
The playbook asks ai-most for facts and starts nothing temporary: no wake is added from here.
A step with several performers goes to the live ones; liveness is a second assumed command (`aimost inbox alive`), and without it the first listed performer is told.

## S5. State and configuration under the tool's own names; the old store is copied once — 2026-12-06

`~/.local/state/ai-playbooks`, `~/.config/ai-playbooks`, `$XDG_RUNTIME_DIR/ai-playbooks`.
On the first use the playbooks of `ai-most-agents` are copied (never moved, never deleted) when the new store has none, and a marker is written; the `playbook` section of the old configuration file is read as defaults, without `bridge`, whose old meaning (use panes instead of the chat) does not exist here.
The agreement digests do not depend on where the store is, so agreements survive the copy.

## S6. A post needs an identity — 2026-12-06

`aimost post` speaks as the bot of a role.
A session posts as itself; the timer and the prompt hook run in no session and post as the role named by `playbook.bot` (default `ai-playbooks`), unless `AIMOST_ROLE` is set.

## S7. What did not move — 2026-12-06

The one-release aliases (`/agree`, `aia plan`, the `plan.*` keys, the `plans/` directory rename) were deprecated in `ai-most-agents` and are not carried.
The role of a copy of a session (a session named `worker-7` started as `claude --agent devops`) is read from the `--agent` of the claude process above the caller; the return recipes of the session layer are not read.

## D13. Agreed plans: one agreement, no questions between steps — 2026-11-28

The maintainer's idea: for important, easily checked work across several sessions (a delivery of one project into another, infrastructure work) the person agrees to the plan once — steps, who does each, how each step's success is checked, what happens when it fails — and agents then do every step written in it without asking, a merge, a rollout or a production write included when the step names it; anything not in the plan stops and asks.
Decided with the maintainer: the plan is a Markdown file with a strict table (what is read is what is agreed — the agreement is the sha256 of the file, any edit withdraws it); the person agrees with the bridge's owner button (since 15.12.2026 the ordinary path) or, as a fallback when the chat is unavailable, in the terminal (a command applied by the prompt hook); the tool refuses a step outside the agreed plan, of another actor, before its predecessors, or without a checkable "done when", and marks done only with a proof; the tool wakes the next actor itself.
Not in v1: conditions on metrics, integration with a planning tool, several machines.
Spec: `openspec/specs/playbook` (the surface was renamed to `/playbook` — D19).

## D14. Plan blocks: an agreed plan as pseudocode, a concept plus the values of a case — 2026-11-30

The first customer of agreed plans (host work: an application and a database moved between hosts) could not fit a step into a table row — preconditions, actions on several hosts, the result and the way back ran together — and plans are now reviewed in a merge request before the agreement.
Decided with the maintainer (30.11) and reviewed by that customer: a plan may be a fenced ```plan block of step blocks (who, after, within, confirm, require, do, ensure, else) with `if` (a checkable condition answered once by its actor with a proof, or by the person), `for` (unrolled before the agreement, one step per item), `recovery` steps reached by `else run` and a `noreturn` marker, under a required proposal header.
A reusable concept with `${NAME}` plus the values of one case are read in place, not copied: the agreement is the digest of both files with their paths, so what the merge request reviewed is literally what is agreed, and an edit of a concept withdraws every case built on it; `check` refuses an unexpanded placeholder and an unused value; `show` prints the expanded plan the person agrees to.
`fix <N>` keeps its D13 meaning (rounds of the same step), a failed `require` stops the step.
Table plans are unchanged.
Change: `openspec/changes/archive/2026-11-30-plan-blocks`.

## D15. Re-agreeing an edited plan keeps the marks of the steps the edit did not touch — 2026-12-01

An edit of an agreed plan always asks a new `/agree` (D13 stands); what the new agreement forgot until now was every mark, even on steps the edit never touched — a reworded late step reset a running plan to paper-zero, and in a live plan people worked around it by re-approving with the same proof, duplicating journal entries.
Decided with the maintainer (01.12): every mark record carries the sha256 of its step's parsed content (`sfp`); after the fresh agreement `fold` counts a record under the agreement's sha or by that fingerprint, so an unchanged step keeps ✅ with its proof and only the edited, added or renumbered steps fall back to ⏳.
A go for a Confirm step stays bound to the exact digest — after a re-agreement the person gives it again.
Change: `openspec/changes/plan-carry-marks`.

## D16. A concept may include shared fragments, and they are agreed with the case — 2026-12-01

Two host-move cases repeated the same access-and-rights check, and D14 left no place for shared text: a concept is one file, and copying a fragment between concepts means an edit fixes one plan and silently leaves the others.
Decided with the maintainer (01.12) for the first customer of plan blocks: a concept may carry `# include: <path>` directives; the file's text is spliced in at the directive before the values are substituted, so a fragment is parameterized by the case and is part of what the person agrees to — its sha256 joins the digest entry after concept, values and README, in the order the directives appear.
An edit of a fragment therefore withdraws the agreement of every case built on it, the same way an edit of the concept does (D13, D14).
Depth is 1 (a fragment may not include), a missing fragment makes `check` refuse, and because the directive starts with `#`, a plugin version without includes ignores it as a comment — an agreed plan stays valid, only without the fragment.
A concept without directives digests byte for byte as before, so no open plan had to be re-agreed.
Change: `openspec/changes/plan-includes`.

## D19. The surface is `/playbook`: the agreed plan is a playbook, one command for the person — 2026-12-02

"Goal" is already a term of the maintainer's planning tool; the agreed plan is, in plain words, a playbook for an llm — a worked procedure an actor follows without re-asking.
The maintainer ruled (02.12): rename the whole surface to **playbook** — the person's `/playbook agree …` (a subcommand because `/plan` is Claude Code's own), the CLI `aipb playbook …`, one skill `playbook` carrying the working mode (no step-boundary asks inside an agreed playbook; off-plan — stop and ask; `/playbook free` ends the mode for the conversation; no mode state is stored), the store `{data}/playbooks/`, config `playbook.*`.
In ai-most-agents the old spellings worked for one release (`/agree`, `aia plan`, the `plan.*` keys); they are not carried into this repository (S7).
What does NOT change: inside a case the file names and grammar (`plan.md`, the
```plan fence, `values.env`, `journal.jsonl`) — old agreements stay digest-valid; the store root was renamed once, on
first touch, in ai-most-agents, journals untouched (here: S5); the capability `openspec/specs/plan/` is renamed to `specs/playbook/` at archive
time. The noun "plan" survives in prose for the content itself (a playbook holds steps of a plan of work).

## D20. The agreement covers every file of the case folder — 2026-12-04

A case folder could hold scripts that a step runs, yet only `values.env` and `README.md` were agreed: a script next to the
README changed or appeared without withdrawing anything, and one case worked around the gap by pinning each script's
sha256 in its README and checking it by hand. Decided with the maintainer (01.12, go to code 04.12): every regular file
under the folder joins the digest as a `file:<path>` entry (POSIX path relative to the folder, sorted bytewise, raw bytes
hashed, the executable bit as a `\tx` suffix), except a fixed ignore list (`result.md`, `__pycache__/`, `.git/`,
`*.pyc`, `*.pyo`, `*.log`, `*.swp`, `*~`, `.DS_Store`) — a run's own output must not withdraw its agreement. The folder's
own absolute path stays out of the entries, so a checkout elsewhere digests the same. `check` refuses a symlink, an
unreadable file, more than 200 files or 5 MB. A folder without extra files digests byte for byte as before; a folder
with scripts is "not agreed" until re-agreed (no grandfathering — it would stay unchecked exactly where the gap is).
`aipb playbook verify <name>` is the read-only re-check a step that runs a script calls first: `start` checks the digest
when a step begins, `verify` at the moment the script runs. Change: `openspec/changes/agree-case-folder`.

## D22. A step may name several performers, and a started step can be taken over — 2026-12-04

A playbook runs on its own after the person's one agreement, but a step had one named actor: when that session died or hung,
the only way on was an edit of the playbook, which withdraws the agreement. Decided with the maintainer (04.12): `who: a, b`
lets any listed performer do the step; the journal append and its check became one locked step (`flock`), the first `start`
holds the step, and the fold ignores the marks of a non-holder and takes the first decision of a condition. `aipb playbook take
<name> <n> --why "…"` hands a started or rolling-back step to another listed performer (journal: from → to, with the step's
`sha` / `sfp`, so it survives a re-agreement); a Confirm step needs the person's go again. A ready step is announced to the
live performers only — a dead session is never started for a notice. `who` stays the text as written and the list is read from
it (`plan_format.performers`), so a step with one name has the same fingerprint and behaves exactly as before. Where marks are
kept for several machines is a separate question (`playbook-mattermost`). Change: `openspec/changes/playbook-group-actor`.

## D23. The agreement covers the files beside the concept — 2026-12-05

D20 agreed the case folder, but shared scripts live once beside the concept (`work-plans/<plan>/scripts/`) and the cases
(`runs/<case>/`) hold only values and a README: such a script could be edited after `/playbook agree` and the run went by
code nobody agreed to. Decided with the maintainer (04.12): for a concept named `plan.md` in its own folder, every regular
file of that folder joins the digest of each of its cases as `concept-file:<path from the folder>` (after the `file:`
entries, same hashing, executable bit and refusals as D20; the same 200 files / 5 MB limit), except `plan.md`, the D20
ignore list, the `runs/` directory, at the top level `.work/`, `.hg/` and a file `.git` (a `.git` directory at any depth),
non-regular files (FIFO, socket, device) and any path already in the agreement (values, readme, include, `file:`; compared by
real path — listed once). `check` also refuses an unreadable directory; the walk stops after 201 entries and files are hashed
in chunks (same digest). An edit, an addition or a removal withdraws the agreement of every case of that concept. A concept
that is not `plan.md` in its own folder gets nothing from its neighbours, and `check` warns (exit 0, a refusal would break
every existing case): the layout "scripts beside it" must not be had unnoticed without the protection. No extra files: the
digest is as before. Change: `openspec/changes/agree-concept-folder`.

## D24. A concept the person agreed to once runs on its own, inside bounds — 2026-12-06

Every run of a playbook needed the person's agreement, which is right for retiring a server and wrong for a repair that should start when a check fails: the person would be woken at night to press a button for a playbook already read.
Decided with the maintainer (06.12, four predictions confirmed, then a design review that found ways for a bot to leave the bounds): the person agrees **once to the concept** (with its includes and the files beside it, D23) as "may run without me" — `/playbook autorun <concept> [off]`, their own prompt through the hook, never a command.
The concept carries an `autorun:` block (`by:` bot roles, `values:` a bound for every value it uses, `limit: N per <m|h|d>`), part of the text the person agrees to.
The record is one per concept, the latest agreed digest only (agree v1, v2, revert to v1 is not valid); `off` is sticky for that digest and stops no run already started (each is stopped as any run).
A run created by a named bot session whose **role** (the `--agent` of its process, never a title) is in `by:` is agreed by `aipb playbook new --case <dir>` — the only `approve` a session may write, with `by` the bot, `via: autorun`, `standing_by` the person, `standing` the digest — when:
the run's folder holds only `values.env`; every value is of the safe alphabet `[A-Za-z0-9._:/@,=+-]` (and spaces in an explicit `in (…)` list) and inside its bound (`in`, full-match `matches`, `any`); a value stands only in `do` / `ensure` / `require` (a table: the Done-when cell); the parsed run has the same skeleton (ids, kinds, who, after, within, confirm, else, curator) as the concept parsed with its placeholders in place; the concept, includes and `concept-file:` hashes equal the record's; and the limit window is not full.
Otherwise the run is a draft with the reason (exit 3; 0 agreed, 1 refused; `--json`).
The bounds are checked on one read of the bytes whose hash goes into the record, and the count, the decision, the record and the concept's append-only journal are one step under a per-concept lock, so two triggers cannot both pass a limit of one and deleting a run folder resets nothing.
Drafts made by autorun are limited by the same number and announced once per period, not one by one; the person is told of every started run in one line after the fact.
A person's step or a Confirm go inside such a run still waits.
The review of 06.12 added: the name is looked up only in `concept_dirs` and the person's records (never in the concepts of runs), `off` by name withdraws every record of that name, and the verb takes a path; only `<dir>/plan.md` may carry the block; only a caller whose role is in `by:` takes the autorun path, anyone else gets the ordinary `new --case`; a space is allowed only in a value of an explicit `in (…)` list.
The verb is refused when any claude process above the hook has `--agent`, `--bg` or `-p`/`--print`, or the session runs in the background; the maintainer's own sessions started with `--agent` are refused too (the alternative is in `docs/backlog.md`).
Honest limit: on one machine all sessions are one OS user, so "only the bot's role" is procedural protection (a bot that forges the session id or the process's command line, escapes the claude chain with `setsid` or calls the hook handler directly gets past it); a chat plugin with accounts will enforce it.
A pair form (`--concept … --values …`) is not a door: it has no folder to hold to `values.env`.
Change: `openspec/changes/playbook-autorun`.

## D25. A shared playbook is agreed on the server, by a person's press, on a digest that does not depend on the machine — 2026-12-08

The agreement digest named every file by its absolute path, so the same files on another machine digested differently, and a server could not compute what a person agreed to.
Decided with the maintainer (04.12, confirmed 08.12): **digest v2** starts with the head `digest v2`, names a file by its path from the root of its git repository, reads line ends as git reads them (CRLF is LF; a file with a NUL byte is left as it is) and the executable bit from the file's own mode.
A file outside any repository keeps its own path for a local playbook and is refused for a shared one; every agreement of v1 reads as not agreed, once.
The Python tool and the Mattermost plugin compute it from the same vectors (`tests/vectors/digest-v2.json`), and parse the plan text from the same ones (`tests/vectors/plan-parse.json`, with the fingerprint of every step).
The agreement of a shared playbook is a person's press on a card of ai-most's edge in the plan's thread (`aipb playbook ask`); the tool hands the id of the edge's press record to the plugin through `aimost api`, and the plugin checks the record, the card, the person (on the playbook's `Approvers:` line, else the owner) and the digest on the server before it stores anything; one record gives one agreement.
Every command that reads a shared playbook reads its agreement from the server; a start checks the checkout against the server's entries and names the file that differs, and a server that cannot be asked agrees nothing.
The terminal path (`/playbook agree`) is refused for a shared playbook.
Honest limit: the plugin cannot tell a press through the API with a person's token, nor a session with server admin, from a hand; on a personal install with chat and agents under one OS user that is a conscious risk (stage 2 is real on a separate chat server or with sandboxed agents).
Change: `openspec/changes/playbook-mattermost`.

## D26. The server builds the plan text from the files it holds, and the text is inside the digest — 2026-12-08

The review of the share found that the digest covered the files while the page showed the text a bot sent: a person could agree to harmless steps while the files held others.
Decided: the plugin builds the expanded text itself from its stored copies of the concept, the values and the includes (the file names `${PLAN}` by the playbook's name) and takes a share only if the text sent is that text; it also refuses a plan it cannot parse.
The alternative — the local `start` and `verify` comparing a hash of the text — leaves the page open to a text the files do not make, so it was not taken.
The Python tool builds the text from the same bytes it sends (git's line ends) and refuses a share whose text the server would build differently; the two builders keep equal on `tests/vectors/assemble.json`.
A playbook that is only a `plan.md` sends it as the file `plan`; the digest line of that key is `plan<TAB>sha256` and it comes first, so the digest of such a playbook is no longer the digest of an empty list.
White space in the values and in the include lines is ASCII only, in both languages.
The card must carry the title ai-most's template draws for the action (`Confirm: agree to playbook <name>, version <n>`) as well as the command line; the hash of a pressed card is tested against cards drawn by ai-most's own functions (`tests/vectors/card-text.json`, made once by `tools/gen-card-vector.py`).
The card is asked for with `--to` naming the playbook's approvers (the owner's login when the server names none); the plugin names them in the agreement answer.
The plugin setting `Confirmers` is the server's own list of people whose press may agree: a press counts only when the person is on it and on the playbook's `Approvers:` line, compared by account id; an unknown login refuses every agreement, and an empty setting sets no limit.
Both lists must hold, so a bot that writes `Approvers:` into a plan cannot widen the circle the server's admin drew.
Not done: the plugin does not check that the card stands in the plan's thread, because the plugin does not know that thread (it is the tool's local record); an agreement still needs the edge's record of a press on a card of a bot that may publish the name.
The plan text and the files are parsed and read as ASCII in both languages (`src/aipb/ascii_re.py`), and an agreement to a plan the server cannot parse is refused.

## D27. The fixed phrases of chat can be Russian: `playbook.lang` — 2026-12-09

People who read the cards and notices are not always readers of English.
Decided: one table of phrases (`src/aipb/lang.py`, message id -> `en` / `ru`) and one function `say(cfg, id, *args)`; `playbook.lang` picks the language (`en` by default); an unknown language or a missing translation gives English, never an error.
It covers what a person reads in chat: the agreement card, the person's step card, the go card, the changed-plan summary and diff lead-ins, reminders, the thread's first post and the hand-over notices.
Not translated: commands, identifiers, paths, logins, the words of a plan's author, log lines, errors printed for the CLI user, and what ai-most itself says (the heads-up lines).
The agreement card of a shared playbook stays English whatever the setting: the plugin on the server reads its title and checks the card's text against the one ai-most draws, so a translation there could make a valid press unrecognised.
Russian card fields follow the same ai-most rules as English ones (`plan_cards.fit`); `tests/test_lang.py` runs them on Russian cards with long titles and goals.

## D28. The timer pass orders a person's step card itself, and a wrong press does not burn it — 2026-12-09

A live run with two people showed two defects.
When the step before a person's step was done, only a plain line "type /playbook agree" reached the thread; the card with Done / Cannot existed only if some session ran `aipb playbook ask <plan> <step>` (which blocks until the press), so a plan could stall for good.
And the owner pressed the card of the other person: nothing was marked (right), but ai-most had counted the press and closed the card.

Decided, card: `aipb playbook watch` orders the card once per plan, step and agreed content (a `notified` journal record, `what: card`) when a person's step is ready and no open card of it exists.
The pass must not block, so it starts `aipb playbook ask <plan> <step>` as a detached child (own session, output to `playbook-ask.log`) and writes the card record in `cards.json` itself with the child's pid, start time and pid namespace; it hands the key to the child in `AIPB_CARD`, so the child opens no second record and closes that one when it ends.
The child is started as a transient systemd service (`systemd-run --user --collect --no-block`, the environment it needs passed with `-E`) where `systemd-run` exists and a user manager is reachable, else as a plain detached process: the timer's oneshot service has the default `KillMode=control-group`, and a detached session does not leave its cgroup, so a plain child would die with the pass.
A service, not a scope, because `systemd-run --scope` execs into the command: its exit code is then the ask's own, and an ask that fails early (no thread, plan not agreed) cannot be told from a `systemd-run` failure, nor can a `systemd-run` that hangs on the bus.
Now `systemd-run`'s code is its own (the job is queued or not); a non-zero code or no answer in ten seconds (the job is stopped, in case it was queued late) means the plain process; zero means the main pid is read from `systemctl --user show -p MainPID` for up to three seconds, and a service that shows none is stopped and replaced by the plain process, so exactly one ask runs.
The card is reserved in `cards.json` (with the timer process's pid) before the child is started and the pid filled in after, so the lock is not held while the user manager answers, and the record names the unit (its name is known in advance) so that a pass killed after `systemd-run` queued the service leaves a record that finds it: the next pass asks the user manager for that exact unit and adopts its main process, or stops it when it has none, and the old-content kill stops the unit by the same name (never by a pattern); the order is counted only when a child started.
Chosen over the two other ways because it needs no new machinery: `ask` already waits, writes the mark into the journal that is its own, and its record is already told live from dead by pid + start time (`_asking`); the record exists before the child is up, so two passes cannot both order a card; the existing reminder pass reminds and drops it like any card.
Rejected: a short ai-most card timeout plus a later pass reading the edge's record — ai-most keeps no record the tool can read back without the waiting call, and a card that expires cannot be pressed.
The plain notice stays beside the card (it is the way when no child can be started or ai-most is down); a child that cannot be started is logged once and tried again by the next pass.
A card of earlier content is dropped by the reminder pass, which also ends the recorded process group (pid and start time still match, this pid namespace, never by name), so the `aimost confirm` it waits on goes too; and a press that still arrives after the plan was agreed again on other content marks nothing.
A card is ordered again when its process is gone or it ended unpressed while the step still waits, at most three times per plan, step and agreed content (the `card` records of the journal count them); after that only the plain notice is left, logged once, and the person types `/playbook agree <plan> <step>` or someone runs `aipb playbook ask`.

Decided, wrong press: read in ai-most 0.2.6 (`confirm.request`) — `--to` only mentions the people on the card (and must be one of the connection's confirmers); the press that ends the wait is any confirmer's (`allowed` is all of them), and the card is closed on it.
So `--to` cannot limit the press, and the tool orders a fresh card for the person after a press by someone else (a named presser who is not the step's person), tells the thread what happened, and does this at most three times in the one window of the card; then the step is left to `/playbook agree` and the call fails as before.
A press that names nobody is not reordered (no one can tell it was wrong).
Checked: the card specs of every reordered card pass `tests/ai_most_confirm_rules.py` (`test_every_card_is_one_ai_most_accepts`).
Tests: `tests/test_plan_step_card.py`.

Addendum 2026-12-09: the card is ordered at the mark that makes the step ready (`plan._after_mark`), not only at the timer pass, so a person waits seconds, not up to ten minutes; the timer stays as the retry.

## D29. The values of a case are agreed and changed apart from the concept — 2026-12-11

One agreement covered the concept, its includes, the files beside it, the values, the README and the files of the case folder, so one wrong login in `values.env` cost a merge request, CI and a new agreement of the whole plan.
Decided, the agreement is two: the concept part (concept, includes, `concept-file:`), which a merge request reviews, and the values part (`values.env`, README, the files of the case folder), which is written for the case.
An approve record gets two optional fields: `scope` (`concept` or `values`; absent means both) and `approvers` (the `Approvers:` header in force after the record); every record still carries the digest of the whole and the files of everything on disk.
A part's digest is computed from a record's `files`, with the same head and order as the whole, so no recorded digest changed: an old record counts as both agreements while the digest of its files is its own digest, which keeps a digest of version 1 at "agree again".
A partial scope is written only when the other part is already agreed, so every record leaves the plan fully agreed and its `files` are what was agreed.
Marks follow the existing fold rule (the record's digest, else the step's fingerprint): after a values agreement a step whose text did not change keeps its mark, a step that uses the changed value starts again.

Decided, who agrees: the approver is chosen from a set the concept permits.
The concept says `Approvers: ${APPROVER}` and `Bounds: APPROVER in (alice, bob)`; the bound syntax is that of the `values:` of `autorun:`, and a placeholder of `Approvers:` that is not bounded by `in (…)` is a `check` problem.
The first approver is whoever creates the case, inside the set; afterwards the values are agreed by the approvers of the last agreement, never by the ones the change names, and `set-value` of an approver is refused to anyone else.
So a person who edits the values can never make themselves approver outside the set that the reviewed concept allows, and cannot agree their own edit.
The standing approvers only narrow: after any agreement the approvers are the plan's own line filtered by the standing set plus the names an approver placeholder of the agreed concept resolves to, so a concept edit, alone or with other edits, never adds a name.
A name comes in only by `set-value` of the approver value by a standing approver, inside the bound of the agreed concept: while the concept part is pending, `check` and `set-value` judge an approver value by the agreed concept's bound, so widening a bound and using it are two separate acts.
A record of before the split has no `approvers`: they are read from the agreed copy, else the one known person who agreed it stands alone, else nobody can be told and the press, `check` and `set-value` are refused; the plan or values being edited are never read for it.

Decided, the command: `aipb playbook set-value <name> NAME=value …`, all or nothing, writes `values.env` in place (comments and order stay), prints old and new and the steps whose text changes, and journals `set-value` (a name that looks like a secret is not shown or journaled).
The agreement is the existing `/playbook agree` and `aipb playbook ask`, which agree whatever is pending, and the card says "values changed: NAME old→new".
A step started and not done whose text the change reaches blocks it (`set-value`, the agreement and the card): stop it first.
Not done: a shared playbook (its agreement is one record of the server), the plugin, and a way to add a value without a merge request.

## D30. A plan chooses the channel of its thread — 2026-12-15

A header line `Channel: <channel>` names the channel where the thread of the plan opens, in both formats, read like `Curator:` (the first line wins); the form is that of `playbook.channel`, normalised by one function (`bridge.channel_name`).
Without the line `playbook.channel` stays the default, and the refusal of a channel falls back to the direct message as before.
`playbook.channels` is an allowlist for `check`; ai-most cannot list channels, so the tool does not ask it, and with no list only the form is checked.
The line is part of the plan text and so of the agreement; the parsers keep the key `channel` out of the plan when it is absent, so the vectors of the plans without it did not change, and the Go parser reads the same line.
In a concept without an `autorun:` block `Channel: ${NAME}` takes its value like any placeholder, and the allowlist is the bound; in a concept with the block a placeholder may stand only in `do`, `ensure` and `require`, so `position_problems` refuses `${NAME}` in the header and the channel there is written out.
Changing `Channel:` after the thread was opened does not move the thread (a thread is created once); a channel outside `playbook.channels` is replaced by `playbook.channel` when the thread opens, with one line on stderr, and a `playbook.channels` that is no list of channel names is a `check` error.
Tests: `tests/test_plan_channel.py`, the vectors `table-channel`, `blocks-channel`, `table-channel-first-wins`.

## D31. The chat card is the way to agree, the terminal a fallback — 2026-12-15
The maintainer ruled: the main and ordinary path of a person's agreement (to a playbook, to a step, to a condition, to a Confirm go) is the card in the case's thread in the chat (`aipb playbook ask <name>`).
`/playbook agree …` typed in the terminal stays, for an emergency and only when the chat is unavailable; its behaviour and what it accepts do not change.
The skill, the tool's hints and notices, the README and the spec name the card first and the terminal last.

## D32. The playbook is a markdown post before the card, with a link to the commit — 2026-12-16
The agreement card showed one line per step and, for the text itself, code-block posts of the steps; the card that the person presses has no room for the plan, and the plugin's page, which showed it, is not installed everywhere.
Decided, `ask` posts the playbook as markdown into the thread before the card (`plan_md.text`): title, goal, the values of the case, then each step with who, what it says and does, "done when" and "if not"; the card shrinks to the question, one line that points at the post, and the link.
The person agrees to what they read, in the chat, with no plugin; the card's command block and the press mapping are untouched.
A long plan is several posts split at step boundaries, never a cut one: a person must see every step they agree to.
If a post does not reach the thread the card is not sent, in the local and in the shared flow.
A value the tool treats as secret by its name (`plan_autorun.secret`) is replaced by `(secret)` in the raw text of the plan before it is escaped, fenced or cut, because an escaped value no longer matches.
A text that markdown would change is escaped, `@` gets a zero-width space, a field of several lines goes in a fenced block as written, and one that holds a fence line goes as a quote with every mark escaped (ai-most and the chat both end a block at such a line).
The words of the plan reach the chat only this way.

Decided, the link names a commit, not a branch: `https://<host>/<owner>/<repo>/blob/<sha>/<path>` (GitLab: `/-/blob/`), the sha being the last commit that changed the file, labelled `plan.md at commit <sha>:`.
It exists only when the bytes of the file just read are the blob of that commit (a hash comparison, which `assume-unchanged` and a race with an edit cannot fool) and the files beside the plan are tracked and unchanged: the text agreed to must be what the link shows, so a changed file has no link rather than a link to something else.
The link shows `plan.md` only; includes, values and files beside it are as committed then, and an unpushed commit is a 404 — the label promises no more than the commit.
The host and path come from `origin` (ssh, scp-like and https forms; credentials and the ssh port dropped), the form from the host name (`gitlab` in it) unless `playbook.web_url_style` says.
Git runs read-only with a timeout, without the repository's own programs (`core.fsmonitor`, hooks, content filters), without `GIT_*` variables and system config; any failure is "no link".
`plan_md.link_lines` is the one place that lists the lines under a post and a card, so the plugin's page link can stand beside the file link.
Tests: `tests/test_plan_md.py`; the mutation list `tools/mutations-playbook-mdcard.json`.

## D33. A step is chosen by the values of a case — 2026-12-17
The rollout playbook has optional tiers chosen per run; an `if`-gate costs an actor decision and still leaves every optional tier in the agreed case.
Decided, a `step` or `recovery` block may carry `when: <condition>`: one line of terms `NAME=value` or `NAME in (a, b, c)` joined by lower-case `and`, naming an upper-case value name of the case literally; no placeholder `${…}` (values are not substituted into `when:`), no `!`, `not` or `or`, and a literal is a word of letters, digits and `._:/@+-` compared exactly.
`when:` stands only on a step or recovery, once, never on `if` or `for` (a step inside a `for` body is kept or skipped alike for every iteration; a `for` whose body is all skipped is dropped); an `if` stays the fact check decided by its actor.
The condition is evaluated from the values when the case is expanded (`plan_source.expand`), so the agreed, posted, rendered and executed text holds only the kept steps; a kept step carries no `when:` line (nothing extra is shown, the step is just there), and a skipped step is gone whole.
The skipped step's id stays reserved (no renumbering); an `after:` reference to a skipped step is replaced by the skipped step's own `after:` list, transitively (deduplicated; the line goes when nothing is left), so the order through the skipped step holds and a `noreturn` guard still applies; a skipped step's window does not apply; a kept step whose `else run` names a skipped recovery, and a `noreturn` of a skipped step, are refused rather than silently weakened; an `if` whose branches are all skipped is dropped whole with its `after:` passed through like a skipped step; a case where every step is skipped is refused ("every step is skipped by the values") and its filtered text is returned; a plain plan with no values refuses `when:`, as do `share` and the plugin for any plan that still carries a `when:` field.
A `when:` field found only after the values were substituted (a placeholder in the step header, or a value in the condition) is refused rather than evaluated; values in `values.env` may not hold control characters or line separators (`Cc`/`Zl`/`Zp`), for every case; a recovery used by an optional step needs the same `when:` as that step or `check` refuses it as never run (the message names `when:`).
`set-value` refuses only on an expansion problem that names `when:` (or every step skipped); other expansion problems it tolerated before stay tolerated.
A `when:` name counts as a used value of the concept; a name missing from `values.env` is an error naming the value and the line; in an autorun concept (or under `Bounds:`) a `when:` term is bounded by the same `autorun values:`/`Bounds:` of that name, and a literal outside the bound is refused, so a value cannot turn a step on outside what the concept allowed.
The autorun skeleton allows a concept step that carries `when:` to be absent whole (and an `if` whose branches are all gone), expects an `after:` reference to an absent step to equal that step's own `after:` list transitively, and compares every kept step with its skeleton; any other missing or changed step is refused.
The plugin's Go parser reads `when:` on a step and recovery (refusing it on `if`/`for` and twice), its `Assemble` filters and skips alike for the shared vectors (and refuses a `when:` field that appeared or changed after substitution), its skeleton check compares as the tool does, and shares, git imports, agreements and runs refuse a plan whose parsed step still carries `when:`.
Tests: `tests/test_plan_when.py`, `tests/test_vectors.py`; `mattermost-plugin/server/plan_when_test.go`; the mutation list `tools/mutations-playbook-when.json`.

## D34. A person sees an actor by the chat login of its bot — 2026-12-17
The posts of a plan named actors by the names of their sessions (`devops-worker`, `devops-2`), not by the logins of their bots (`<prefix>-devops-worker`): a person could not see who executes a step nor mention them.
Decided, every post a person reads shows an actor as `@<login>` of its bot, and one that is neither a bot nor a person as the name and "(no bot)" (`plan_cards.who_shown`; `actorBook` of the plugin). The plan, its digest, the agreed text, the card and the journal keep the names as written, and a plan keeps working for a machine where the registry cannot be read. The authority of a mark was first left out of this (the shown login was display only); Decision 39 brings it in: the shown login is the account that may mark.
One order on both sides: exactly a bot's login, else the role of a bot, else a person (as written, no mention, no note), else "(no bot)"; case-sensitive; names stripped of ASCII white space once. The plugin resolves a role as the single active bot whose login is `<prefix>-<name>` with no `-` in the prefix (the bot of the role `alice-builder` is never the bot of `builder`), none when several fit, and an account must be active. What still differs: `aipb` cannot know the person accounts of the server; and it takes only the prefix of the `OWNER` of this machine's connection, so a plan that names another owner's bot of the same role shows this owner's login — nothing is guessed beyond it.
The `aipb` side reads names only (`bridge.bot_logins`): the files of `<config>/bots/<default connection>/` are the roles with a bot, the connection's `OWNER` is the prefix; no other key of the connection file is used (the other lines are skipped, not kept) and no token file is opened; read once per process. Each candidate login is then asked of the chat (`bridge.login_exists`, `aimost who <login>` as the role the tool posts as, so the timer pass asks as well): the exact name of the role first, as the plugin does (a bot made `--shared` has no prefix and is found so; with both `alice-deployer` and `deployer` in the chat both sides show `@deployer`), the owner's `<owner>-<role>` second. Only the exact row shape of a bot counts (a person whose nickname holds `[bot]` does not), a candidate the chat does not know is not mentioned and shows as "(no bot)", and a chat that did not answer (`aimost who` still exits 0) or an `aimost` that cannot be asked leaves the plain name with no note. Where nothing can be read the name is shown as written with no note.
Mention policy: an actor's login is the one place a real mention is wanted (it wakes the agent and lets a person reach it). It is made only from what the registry or the server returned, never from the plan's text: every other name is defused by the function that shows it (a zero-width space after each at-sign — in every caller, not only the markdown post, which escapes markdown on top; the plugin escapes markdown in a no-bot name too), so a hostile name (`x @mallory`) mentions no one. The curator's line resolves only roles and logins: a person or an empty name stays as written, with no note.
The hash `h` of the posted plan (`plan_share`) is taken over the posts with the names as written (`plan_cards.plain_actors`), so a bot that appears does not make a repeated ask post the plan again.
Not rewritten: the values of a case (`EXEC_HOST`-like data are not known to be actors), the plugin's page timeline (an account's name already), and the agreement card's step lines (the card's text is fixed by the digest of the agreed content).
Tests: `tests/test_plan_actor_names.py`, `tests/test_plan_md.py`, `mattermost-plugin/server/actors_test.go`; the mutation lists `tools/mutations-playbook-actor-names.json`, `tools/go-mutations-plugin.json`.

## D35. A moved plan is found by one setting or by `relocate` — 2026-12-17
Plans and cases move (`git mv`, a new checkout); a registration kept their absolute paths, so every playbook broke and the only repair was to edit `source.json` by hand.
Decided, the setting `playbook.root` names the folder of plans and cases. A path under it is stored relative to it and resolved through the setting at every read, so moving the folder is one change of the setting; a path outside it stays absolute, and an old absolute registration keeps working. A relative path with no root set is refused with a message naming the setting (not "no playbook").
`aipb playbook relocate <name> (--case <dir> | --concept <f> --values <f>) [--dry-run]` re-points one registration (for files outside the root, or to convert an absolute registration to the relative form) and writes nothing else: no mark, no agreement, no shared flag, and no journal line unless the digest has to change (then only the carry-over record below); the write is atomic. It is allowed only when what the person agreed is unchanged: the files give the agreed digest (then only `source.json` changes), or — a move inside one repository, which changes the repository-relative path labels the digest holds (`git mv`) — the digest differs only by those labels and by the `# concept:` line of `values.env` that names the concept's place, every other byte (the expanded plan text with it) being the agreed one; the kept copy of the agreed `values.env` shows that, so without it the move is refused. The agreement is then carried: for the last approve record of each part a copy at the new digest is appended (same person, way, approvers; `carried` holds the old and new digest, the moved paths, whether the concept line changed, and who carried it), the marks follow because the plan text is the same, and the carry is only for a local agreement: a shared playbook's agreement is the server's (the local record would never be read), so nothing is appended for it and the output says that nothing was carried, that the server still holds the old version, and that `share` and a person's press are needed again. Not weakened: a step, a value, a byte of a file (a blank line after the concept line too), a file added or gone is a refusal naming it, and a draft whose old files can be read needs the same expanded text; a draft whose old files are gone has no text to compare, so it is re-pointed with a line saying so (it agrees nothing: the person reads and agrees the text at the new place).
`playbook.root` is read from the USER's config file only (`<config home>/config.json`, with the old file of ai-most-agents as default), never from a project file, because registrations are per user and the timer pass has no project: `~` and `{data}` expand, a `{project}` or a relative value is not a root (the refusal says so and names the file); the code is `plan_source.root_setting`, the command `src/aipb/plan_relocate.py`.
Tests: `tests/test_plan_relocate.py`; the mutation list `tools/mutations-playbook-relocate.json`.

## D36. A run the plugin made is marked by its id, with no local playbook — 2026-12-17
A role asks the plugin for a run (`new --case` of a shared concept) and a person presses go; the run then has no local record, so `start <name> <step>` found only the draft of the concept and said "not agreed". A real rollout stopped there.
Decided, `aipb playbook start|done|fail|take|stop|decide <run-id> <step>` takes a plugin run id (exactly `run-` and twelve hex digits, the plugin's `newRunID`; `plan_run_marks`): it reads the run from `GET /api/v1/runs/<id>`, checks what a local command checks (running or stood — the plugin takes any mark on a stood run and returns it to its state, D25 —, the caller is the step's performer, the step's mark takes the act by `plan_guard.state_refusal`, the proof or reason is given, a `decide` takes a waiting step), sends the mark to the marks route as a mirrored run's mark goes, and prints the fold's next step. `show <run-id>` reads only. The plugin stays the only authority: it judges the mark again, and its refusal is printed as it said it. Nothing is written locally, and a local name behaves as before: only the exact shape of an id is the plugin's, `new` refuses a local name of that shape, and `run-2026`, `run-cafe` are local playbooks.
Tests: `tests/test_plan_run_marks.py`; the mutation list `tools/mutations-playbook-run-marks.json`.

## D37. A run is asked for with values on the line, no case folder — 2026-12-17
A role could ask the plugin for a run only through `new --case <dir>`, which needs `values.env` committed in a repository: a run with a value of the moment (a host, a reason) had to write a file first.
Decided, `aipb playbook run <playbook> [NAME=value …] [--values-json <file>|-] [--json]` asks the plugin for a run of a shared playbook (the route `new --case` already uses). The values are the JSON object and the arguments, an argument wins; they are checked as `case` checks them (name alphabet, no line breaks or control characters, built-in names), and a value of a secret name is refused here so that it does not reach the plugin's journal. Nothing is written locally and no state kept; a playbook not shared from here is refused. The plugin stays the only authority (who may ask, bounds, limit, agreement) and its refusal is printed verbatim. The output is that of `new --case`, ending with how to mark the run by its id. `new --case` stays.
Tests: `tests/test_plan_run_request.py`; the mutation list `tools/mutations-playbook-run-request.json`.

## D38. The pages have two tabs, every state is in the address, and the runs list keeps the fold of each run — 2026-12-17
The front page held the runs and the catalog together and a run's page had no way out. Decided, the Playbooks tab (`/`) holds what waits for the viewer, the source and the catalog; the Runs tab (`/runs`) holds every run with its filters (state, playbook, who started, who is awaited, period) and its sort (start, last activity, status, duration, playbook); the same bar of tabs is on every view, and tabs, playbooks, runs and steps are real links. The tab, the filters, the sort, the page, the step in view (`?step=`) and the timeline filter (`?tl=`) are in the address; a value the page does not know reads as the default. A run's page links the run's thread and its go or stand card (a card is a chat post, so `/_redirect/pl/<id>` reaches it), shows its values (a secret never), who asked and who pressed the go, why it ended, what is asked of the viewer, and refreshes every 20 s while it goes on in a tab that is shown. No view has a button that agrees, goes or stops (Decision 7). A playbook named `runs` is shadowed by the Runs tab address.
On the server the list does not read the events of every run for a state filter: the fold of a run (state, whether it waits, who) is kept in `aipb_run_fold`, keyed by the run's line count, phase, last line and the agreement it is read against (the digest the server agreed, or for a run asked for under a standing agreement whether that stands). A run whose key moved is folded again at the next list, so an agreement that comes after the marks, or a withdrawn standing agreement, heals a finished run at once. A list made while a plan, an agreement or a standing could not be read keeps nothing, and a failed write of the folds is logged and does not fail the list. `awaited` is only said of a run that waits and matches any one performer of its step. A run's older and newer neighbour are two small queries, not a read of the playbook's runs.
The old link `?status=waiting` (it meant what waits for the viewer) reads as `?status=mine`; "every run that waits" is `?status=waits`.
Tests: `mattermost-plugin/server/runs_test.go` and `mattermost-plugin/webapp-test/main.test.js`; the mutation lists `tools/go-mutations-plugin.json` and `tools/js-mutations-plugin.json`.


## D39. One resolution of an actor's name, and a bot is the caller — 2026-12-17
The display (D34), the authority of a mark (`performersOf`) and the `by:` of an autorun each looked a name up in their own way, so a step could show one account, let another mark it and be started by a third; and a step naming the role was refused to the role's own bot, whose login is `<prefix>-<role>`.
Decided, the plugin resolves a name once (`actorBook.accounts`): the exact login of an active account, else the role of a bot (the single active `<prefix>-<name>`), else a person; one `@` in front is the login's own (`@@x` is not); the display, `performersOf` and the autorun `by:` all use it, and a notice names an actor once. The names are resolved before the run's lock is taken, not inside it. The shared cases of both sides are `tests/vectors/actors.json` (read by `tests/test_plan_actor_names.py` and `actors_test.go`).
`aipb playbook <act> <run-id> <step>` counts as the caller every name it goes by (the role it runs under, its session name and role) and the login of its bot (`<owner>-<role>`, unless the chat says it is no bot); a step naming the role or that login is the caller's, a step naming another role's bot is not. The refusal says what was compared: "step N belongs to X; you are R (bot L): not the actor". The plugin still judges the mark again.
A role is the bot of the OWNER of the playbook: among the bots `<prefix>-<name>` only those whose owner stands for the same person as the owner of the playbook's name count (the rule of `mayPublish`: the owner, her bots), for the performer of a step (the owner of the version is the one who shared it) and for the `by:` of an autorun alike. A bot of the same role that another owner holds neither takes the step nor blocks it (two bots of the SAME owner still fit nobody, and a refusal says the bot is not the owner's). An account of exactly the name stays the performer only as the owner's bot or the owner herself; a bot of another owner named like the role is no performer, and a person who is not the owner, named like a role of which the owner has a bot, does not take its step. A person with that name when the owner has no bot of the role stays a person's step, as before (a plan names people by their login). For a display with no owner (a post that knows no playbook) every bot counts, as before. A playbook read from git is owned by the plugin's own bot, which has no person: for an AUTHORITY check (a mark, the `by:` of an autorun) a role is resolved to no bot at all, only the account of exactly that name counts, as before; the display still shows the bot of the role (an open end: pin the accounts at the agreement, so a git playbook can name role bots). A failed lookup of a name's account matches no role (it is logged), and `performersOf` refuses with 503.
Case: the match is byte-exact on both sides (logins on the server are lowercase). A plan agreed before D39 with `Devops` was marked by `devops` (a case-blind match); it now has no performer, and the posts show it as "(no bot)": the plan is to be written in lowercase again (a new version and agreement).
One book (the bot list and the account lookups) serves a mark, a tick or a post, so the bots are listed once per call. A plan with a block less indented than the first (`blocks-less-indented-than-the-first`) is refused by both parsers now, where lines were dropped before: an agreed plan of that shape fails for its runs under way and must be written again.
The command that starts a ready step is given by the run's id for a run the plugin made, and by the name of the playbook for one the tool began and the plugin adopted (its local id is no run the tool sends to the plugin).
Tests: `tests/test_plan_run_marks.py`, `tests/test_plan_actor_names.py`, `mattermost-plugin/server/actors_test.go`, `actors_owner_test.go`, `trigger_role_test.go`; the mutation lists `tools/mutations-playbook-actor-names.json`, `tools/go-mutations-plugin.json`.

## D40. The oldest supported Python is 3.9 — 2026-12-17
The time window of a step reads a zone by name (`plan_format`, `zoneinfo`, Python 3.9+) since the Night header, while `pyproject.toml` still said 3.8: on 3.8 every playbook command failed on import, and nothing ran 3.8 (the `test` workflow was off).
Decided, the floor is raised to 3.9 rather than the import guarded: 3.8 is past its end of life, the guard would leave a path no test or job runs, and a zone name would still be refused there. Stated in `pyproject.toml`, `README.md`, `CONTRIBUTING.md` and the oldest entry of the `test` workflow matrix.
Tests: `tests/test_python_floor.py` (no import younger than the declared minimum, every statement of it equal).

## D41. A person is written to in the thread of the run, never in a direct message; no count of posts holds a notice back — 2026-12-17
Read from a real run: the plugin counted its own posts and the edge's cards as "posts of agents", and once four ended a run's thread it sent every notice (the actor's "ready now", the reminders, the stand) to the person who asked for the run in a direct message, every few minutes, each with the whole step text. The actor was never mentioned where it reads, and the person got the noise.
Decided, the plugin's bot never opens a direct channel with a person (the one with ai-most's edge account, which orders a card, is not a person). A question, a reminder, a lapse, a stand nobody can press, a refused press and a declined run are new posts in the run's thread that mention the person by her resolved account name; a name the server does not resolve is left out of the mention and the post is made all the same. The quiet hours still hold back a person's reminders.
What addresses an actor (the "ready now" of a step, the reminders, the notice of a holder or of the curator, the stand, a ping) is a new post with a real mention and is never held back by a count of the thread: an edit reaches nobody, and the budget of Decision 23 (four posts of agents) is dropped. An actor is mentioned by the login of its bot (Decision 34), the holder and the curator too.
A reminder to an actor or to a holder is one line that names the step by its id and does not repeat the step's text; every gap, the first too, doubles from `ReadyWait` and stops at half an hour (2m, 4m, 8m, 16m, 30m, 30m for two minutes; a `ReadyWait` of two hours still gives half an hour), and the chain says the ready-now post and at most six reminders (seven mentions of the actor in all), then the run stands. The go card's reminders keep their three. The English note about the limit is gone.
A reminder to the people of a step is one post that mentions all of them (not one post each), made once: the post carries its row's id and its recipients, so a retry after a lost answer finds it. A person who is the actor of a step is mentioned by her resolved account (an active account of exactly that name, never a guess), and the ready-now post does it too; a name that is no account stays plain text with its markup made harmless, so `Curator: all` or `here` never becomes a channel mention. The curator of a stand is mentioned like the one of an overdue notice, by the login of her bot.
The names are looked up when a notice is delivered, never inside the decision of a clock (it holds the run's lock and a database row): the decision writes marks, `deliver` turns them into logins. When the list of bots is not there a row's notice is not said, and the next tick tries again (up to a day), so a reminder with no mention is neither stored nor posted and no slot of the six is used by it.
Quiet hours are unchanged: they hold the reminders of a chain to people, the go card of a request and a stand that a clock brings about (unless a window of the run is open); the waking of an agent, the lapse, a refusal, a decline and the overdue notice to the requester are mentions in the thread at any hour. A decline is one post (it names who declined and mentions who asked).
The `aipb` side: `bridge.post` sends only into a thread or as a new thread (there is no `--channel dm`); `to_person` writes into the plan's thread, else the inbox of the session where the plan was agreed, else nowhere (the next pass tries again); the notice of an autorun draft goes into the draft's thread, and a draft that has none opens one (as the notice of a started run does) with a line that holds no value (a draft's values may be out of bounds), and the period's `draft-notice` is recorded only when something was sent; a line for a person that has nowhere to go is logged once per notice, without its text; the unreachable go card without a thread in `ask_go` is gone. The reminders and the notices of the tool are sent once and are short; they were not changed. Not in the tool's reach: a new thread with no channel set opens where ai-most puts it, and a channel that refuses falls back to that place (ai-most's own behaviour for a new thread; set `playbook.channel`).
Rows of the clocks kept the notice way `dm`: it is read as `tell`.
Tests: `mattermost-plugin/server/clock_test.go` and `clock_thread_test.go` (the fake API fails every test built on the agreement environment, which is every test of the clocks, that opens a direct channel to a person), `actors_test.go`, `waits_test.go`, `trigger_test.go`, `links_test.go`; `tests/test_bridge.py`, `tests/test_plan_clocks.py`, `tests/test_plan_autorun.py`; the mutation list `tools/go-mutations-plugin.json`.

## D42. A playbook is archived and a run is cancelled on a person's card — 2026-12-18
The tool could make playbooks and runs and nothing could hide, remove or stop them: the catalog filled with test playbooks, a run could not be ended as a whole, and finished work was never put away.
Decided, both are decisions, so both stay under Decision 7: a page never decides, and the act is a press on an edge card by a person, ordered by a session and checked by the plugin as the standing agreement is (Decision 30).
`aipb playbook archive <name> [off]` orders the card whose command line is `archive playbook <name> on|off digest <digest of the latest version>` (title `archive playbook <name>`, or `bring playbook <name> back from the archive`); `POST /api/v1/playbooks/{name}/archive` takes the record from a bot of the name's owner and checks it as every act is checked (the edge's record, the line, the title, a bot that asked, a person who pressed, no earlier press the other way) and that the presser is on the `Approvers:` line or is the person the name belongs to, and on the server's `Confirmers` when set.
A stale digest is refused, and a press is valid only for the CURRENT state of the playbook: the record and the card it was pressed on are kept (`aipb_act`), so a second press of the same card is a 409, and the time of every change of the state (a return too, `archive_changed_at`, in milliseconds) is kept, so a press made before it is refused. alice archives, carol brings it back, and bob's old ✅ on the same card, or on an older card, archives nothing. The check and the write are one conditional update in one transaction: two presses at once give one change, and the other is told the playbook is archived already. Bringing it back clears `archived_by`; the act's own row keeps who and when.
A playbook read from git has the plugin's own bot as its owner and no person owner: the check of the owner's bot cannot tell one bot from another there, so it refuses nothing for such a name. Any bot may send the record, the card's requester may be any bot, and the press of a person on the plugin-read `Approvers:` line is the proof (a git playbook with no `Approvers:` line has nobody to press). The same holds for a cancel of its runs, including a run a person started with the Start button: the approver or the requester presses.
The flag (`archived_at`, `archived_by` of `aipb_playbook`) hides the playbook from `GET /api/v1/playbooks` unless `?archived=1` (the archived ones) or `?archived=all`, refuses a new run of it with 409 (which pauses its standing agreement without touching the row), and changes nothing else: versions, runs and pages stay, a git import never rewrites it.
`aipb playbook cancel <run-id> --why "<…>"` orders the card whose line is `cancel run <id> why <first 16 hex of the sha256 of the reason>` (title `cancel run <id>`), so that the reason shown is the reason kept; `POST /api/v1/runs/{run}/cancel` takes it from a bot of the playbook's owner or of the role that asked for the run.
The presser is on the playbook's `Approvers:` line, or is the person the name belongs to (the owner may cancel as she may archive, also when the line names others), or is the person who asked for the run (a person's Start), and on `Confirmers` when set.
Only a run of the plugin that has not ended can be cancelled; a mirror run is stopped on its machine.
On the press one step puts the run in the phase `cancelled` (final: the list counts it as finished, its page says who and why), writes the line `cancelled`, ends every clock row, closes the go card and the stand card, posts in the thread (mentioning the actor of the step in hand by the login of its bot, as the display resolves it, D39) and tells the person who started it, and gives the lock to the run behind it (a handover that fails is logged and tried again by the next tick); a notice that was fired before and not yet said is not said.
A run asked for before the archive and not yet begun does not begin on an archived playbook: the go press is refused with the reason (`go-refused`) and its card closed, a queued run goes back to waiting when its lock is freed, and the return asks for the go again. A mirror run of an archived playbook is not blocked (the plugin only mirrors it).
`aipb playbook ls` of shared playbooks hides the archived ones unless `--all` and says how many; `concepts` marks an archived concept.
Not decided here: purging a playbook (the operator does it in the database; the README says "ask the operator"), a button on a page, a cancel of a mirror run.
Tests: `mattermost-plugin/server/lifecycle_test.go`, `tests/test_plan_lifecycle.py`, `mattermost-plugin/webapp-test/main.test.js`; the mutation lists `tools/mutations-playbook-lifecycle.json`, `tools/go-mutations-plugin.json`, `tools/js-mutations-plugin.json`.

## D43. A person reads only "playbook" and "run"; the concept file is `playbook.md` — 2026-12-18
Three words named the same thing in the texts people read: plan, playbook and case (and Russian «плейбук», «план», «случай», «дело»), and the CLI taught `--case` for a folder that holds the values of a run.
Decided, by the maintainer (17.12): everything a person reads says "playbook" for the agreed template and "run" for its execution, in English and, with the Latin word, in Russian; the guard is a test (`tests/test_terms.py`, `tools/terms_guard.py`) that scans the visible strings and names file and line, with one allow-list for what is the format itself.
The format is not renamed (title form amended by D45): the `# Plan:` heading, the ```` ```plan ```` fence, the block keywords, the store file `plan.md` and every key of the digest stay, because an agreement is a digest of bytes and a rename of any of them would withdraw every agreement.
`--run <dir>` is the spelling that the help and the messages use; `--case` is kept undocumented and works everywhere it did, and the `case` subcommand keeps its name (its help says "run folder").
The concept file is `playbook.md`; `plan.md` stays accepted with the same rules, in the tool and in the plugin's import, and a folder with both playbooks is refused (a person would not know which one the agreement is of). Only a file that is a playbook counts (a `# Plan: <title>` line or a `plan` block): an ordinary document called `playbook.md` is silently left out of the import and of `concepts` and `check`, is never a clash, and beside a concept it is agreed as any other file; the tool and the plugin decide this alike (`tests/vectors/concept-names.json`), names compared exactly as written, even on a case-insensitive file system.
What is promised about the name, and no more: the same bytes under either name in a fresh folder agree to the same text digest. A commit that renames the concept file is a new version (the files of a version carry their paths, and in the digest of a concept and its values the path of each file is a label): agree again, or, for a local registration, `relocate`. The code does not try to carry an agreement over a rename.
A registered playbook keeps the name it was registered with (`source.json`, the record of a standing agreement): the name is never derived again from the path of a registration that exists, so a concept `x/playbook.md` registered before this decision keeps the name it had. Its folder, though, is now the concept's own, so its digest gains the files beside it: before upgrading, look for `playbook.md` files in the concept folders and under the import root, and expect to agree such a concept again.
The `autorun-ask` hint for a concept the server cannot read an autorun block of says how to publish it (`new <name> --concept <playbook.md> --values <values.env>`, then `share`).
The card vector `tests/vectors/card-text.json` was made again by `tools/gen-card-vector.py` against ai-most v0.2.19 (commit 7f47bcb9a36d2ecdd28f5f397711a921326cd21d, the edge the server runs). Beside the words of this decision, that render differs from the earlier vector in two places only: `, press ❌` is now `; press ❌`, and `‐-dry-run` is now `‐‐dry-run`. Every hash changed, as the text did; the plugin's reading of a pressed card did not.
Not decided here: the `work-plans` default of `playbook.concept_dirs` (a config value), the key `plan` of a shared file and the JSON field `plan` of the plugin's API (data, read by the page).
Tests: `tests/test_terms.py`, `tests/test_plan_concept_names.py`, `mattermost-plugin/server/gitimport_test.go`; the mutation lists `tools/mutations-playbook-terms.json`, `tools/go-mutations-plugin.json`.

## D44. The Runs list is flat and looks like GitLab's pipelines; a run's page is a pipeline with a job log — 2026-12-18
The list had grouped runs by playbook and folded the finished ones away; the maintainer had not asked for that. Decided (18.12): the list is one flat table, newest first, one row for each run (status with duration and age, title with chips, who started it, a [strip](../docs/glossary.md#strip) of the steps, a cell kept for actions); grouping exists only for `?group=playbook`.
A run's page follows GitLab's pipeline page: the steps as a [pipeline](../docs/glossary.md#pipeline) of [jobs](../docs/glossary.md#job) (no edge is made up; the playbook gives none), the chosen step as a job log, all events folded.
Order: the page asks for a pure order of time (`sort=start&order=desc`) unless a sort is chosen, so "newest first" is true; the server's own default for a caller that sends no sort still floats the runs that stand.
Counts: the answer of the list carries `X-Run-Counts` (all, active, waiting, finished) under the same filters as the table, from the same pass of the kept folds, so a tab's number and the table never disagree; what waits for the viewer is its own short list, asked once.
The step in view: the one in the address, else the step in hand, else the first that failed, else the last; a run that has not begun shows its first.
The server gives each run row a `strip` of ids and states, computed from the events on each answer, not read from the kept fold; a cancelled run shows nothing running and has no step in hand.
Decision 7 stands: no button agrees, starts, stops, cancels or confirms; the cell kept for actions is empty, and a later slice may put a request to cancel there.
Tests: `mattermost-plugin/webapp-test/main.test.js`, `mattermost-plugin/server/runs_strip_test.go`.

## D45. A playbook starts with `# Playbook:` and holds its steps in a `playbook` block; the old forms are a silent transition — 2026-12-18

D43 left the `# Plan:` heading and the `plan` fence as the format; a person who opens a file still met the old word. The form is now `# Playbook: <title>` and a ```` ```playbook ```` block, and only that form is written anywhere: the template, the examples, the README, the skill, the spec, every message and refusal text and the test fixtures. The old `# Plan:` title line and the `plan` fence are no longer documented. They are still read, in the tool and in the plugin, with the same result, because a stored version or an existing file that uses them must keep parsing or every agreed playbook would break. `aipb playbook check` and `share` print a warning (not an error) for a file whose title line is the old one: rename it to `# Playbook:`, a new version, since the title text is part of the agreed content and the person agrees again.
The old form is read until no stored version uses it; that is the one condition to drop it. The terms guard lets `# Plan:` and the `plan` fence stand only after the word "old" (the compatibility code's own texts); the rest is in test fixtures of the compatibility itself.
A text that holds both title lines (`# Playbook:` and the old `# Plan:`, in either order) or both block names is refused, in the tool and in the plugin: an old text has one of each, and a `playbook` line that was a plain code block before must not change what a stored version runs, so such a stored version fails closed and cannot run. A table playbook that carries a `playbook` code block is read as a block playbook now; this is the one reading that changes, and it is loud when the block does not parse.
A title line alone makes a file a playbook, so a folder with `plan.md` and a `playbook.md` that starts with `# Playbook:` is a conflict, as it is for two playbooks (loud, never silent); a human runbook in a concept folder must not start with that heading.
The git import has no list of notes that does not refuse (its problem lines mean "not taken"), so the plugin does not warn about the old title line; only `check` and `share` do.
Tests: `tests/test_plan_title.py`, `tests/test_plan_share.py`, `tests/vectors/plan-parse.json`, `tests/vectors/concept-names.json`, `mattermost-plugin/server/plan_parse_test.go`.

## D46. The page orders a card for a cancel or an archive; the press is the act — 2026-12-18
Decision 7 and Decision 42 stand: no button of a page cancels, archives, agrees or stops. What a person lacked was a way to ask for the card without a terminal.
Decided (18.12, from the maintainer looking at the pages): a person on a page may ask the plugin to ORDER the card, and nothing else. The run page and the actions cell of a row of a run that is not finished carry "Request cancel…" (a one-line reason, at most 200 characters, in a small inline form); a playbook's page carries "Request archive" or "Request restore". The page says what it is: "a card was sent to the approvers in the thread: <link>; nothing changes until one of them presses it". There is no deletion; the title of the archive button says that archiving hides the playbook and keeps its history.
`POST /api/v1/runs/{run}/cancel-request` (body: `why`) and `POST /api/v1/playbooks/{name}/archive-request` (body: `state`, `on` or `off`) take the call of a person's session. They read one JSON object with no unknown field, and answer 202 with the card and its link. The asker must be a person (not a bot) who could press the card herself: on the `Approvers:` line, the person the name belongs to, for a run also the person who asked for it with Start, and on `Confirmers` when set; the same rule as the existing routes, checked again when the card is pressed. A run that is over, a run the tool keeps, a playbook already in the state asked for, and a second request while a card is open are refused with the reason (one open card for each run and kind; a card lapses with its time, `CardTTLHours`, or when it is pressed or declined); an edge that does not answer is a 502 and leaves nothing behind.
The plugin's own bot draws the card of the edge (the same way as the go card): in the run's thread for a cancel, under a new post of the run channel for an archive, addressed to the approvers the Confirmers allow and to the asker. Its command line is the one the terminal's card has (`cancel run <id> why <hash of the reason>`, `archive playbook <name> on|off digest <digest>`), so a card made from the page and one made by `aipb` are the same card.
The row of the order (`aipb_order`: card, kind, target, reason, asker, time, expiry, end) says which card is for what. The press is read from the edge's record as the go card's press is (`orderPress`): a ✅ takes the existing path of the act, the route `cancel` or `archive` called inside the plugin by its own bot (the same checks of the record, the line, the title, the presser, the state; the plugin's own bot counts as the account that carries it, because the plugin has checked who asked); a refused press is answered on the card and the card stays open for a valid one; a ❌ ends the order (the edge takes no ✅ from a card after a valid ❌) so that a new card may be asked for, and changes nothing else. A card gives one act.
The run's and the playbook's answers say the open card (`cancel_card`, `ask_card`), so a reload shows where it is.
Not decided here: a button for a decision other than these two. The product page and the centre route are settled in D47.
Tests: `mattermost-plugin/server/orders_test.go`, `mattermost-plugin/webapp-test/main.test.js`; the mutation lists `tools/go-mutations-plugin.json`, `tools/js-mutations-plugin.json`.


## D47. The plugin page lives only in the centre of the channel area — 2026-12-18
Decided (18.12, from the maintainer looking at the pages): the plugin has no product page and no line of the product switcher. Its only door is the plugin route `/plug/ai-playbooks/...` in the centre column of Mattermost's main area; the app-bar icon (the right-hand rail, `registerAppBarComponent` on Mattermost 12.1) and the channel-header button both open `/plug/ai-playbooks/`. Every link and move the pages make is built on that base (`centreHref`), and an old `/aipb` address is replaced by the same page under `/plug/ai-playbooks/` with its query and hash kept, so old links stay working.
The page fills the centre column with no fixed width (`grid-area: center`, `min-width: 0`), so an open thread panel on the right narrows it instead of covering it; the runs table turns into lines by a CSS container query on the page's own width, not only on the window width. A plugin route on Mattermost 12.1 is drawn in the main grid itself: it keeps the thread panel, but the channel list belongs to the channel view and is not drawn beside a plugin route, so the page has no channel list on the left in that server version.
Tests: `mattermost-plugin/webapp-test/main.test.js` (the centre base, the old-address redirect, the doors, the centre width and the container query); `tools/js-mutations-plugin.json`.
