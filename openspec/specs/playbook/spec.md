# playbook Specification

## Purpose
An **agreed plan** lets agents carry out an important, easily checked piece of work across several sessions without asking the person between steps.
The person agrees to a plan once — its steps, who does each, how each step's success is checked and what happens when it fails — and from then on every step written in it is done without a question, including a merge, a rollout or a write to production when the step names it.
Anything not in the plan stops the work and asks.
The plan is for work where the success of every step can be checked (a green CI, a merged merge request, a `200`, a number); work whose steps cannot be checked this way is not put into an agreed plan.

Terms: [playbook](../../../docs/glossary.md#playbook) — `{data}/playbooks/<name>/plan.md` (`{data}` — the tool's durable per-user dir, `~/.local/state/ai-playbooks`), one per piece of work, seen by every session of the machine; [actor](../../../docs/glossary.md#actor) — who does a step: a session name, a role, or a person listed in `playbook.people`; [agreement](../../../docs/glossary.md#agreement) — the person's approval of the exact content of `plan.md` (its sha256); [journal](../../../docs/glossary.md#journal) — `{data}/playbooks/<name>/journal.jsonl`, append-only marks of the steps.
A playbook's [mode](../../../docs/glossary.md#mode) is strict, flexible or draft; a flexible playbook's [contract](../../../docs/glossary.md#contract) is its executable part, while a [variant](../../../docs/glossary.md#variant) is one of the named ways a step of it may be done.

Delivery to an actor, chat posts and the person's buttons go through the CLI of ai-most (`aimost`) and through nothing else; `aimost` is optional at runtime (see "The tool talks to ai-most and to nothing else").

## Format

```markdown
# Playbook: <title>
Goal: <one sentence: what is true when the plan is done>

| # | Step | Who | After | Done when | If not |
|---|------|-----|-------|-----------|--------|
| 1 | Mattermost plugin for builder: code and regression | builder | | CI green on the PR, PR merged | fix 2 |
| 2 | /plan command in the bridge | ai-most | | CI green on the PR, PR merged | fix 2 |
| 3 | roll the service and the plugin out to the personal server | devops | 1, 2 | `curl -s .../healthz` returns 200, plugin enabled | rollback |
| 4 | look at the page | alice | 3 | "ok" from alice | stop |
```

- `#` — a step number, unique; `After` — numbers of steps that must be done first (empty — none); the order is the graph of `After`, steps without a path between them may run in parallel.
- Optional header lines (part of the agreed content): `Curator: <session>` — the plan's curator; `Channel: <channel>` — the chat channel where the plan's thread opens; `Actors: <name>=cli|chat|auto, …` — the inbox mode of an actor while its step runs (the ai-most bridge).
- Optional columns after the six, in any order: `Within` (`30m`, `2h`, `1d` — how long the step may run; default `playbook.step_within`, 4h) and `Confirm` (`yes` — the step needs the person's go at its start).
- `If not` — `fix <N>` (the actor fixes and checks again, at most N rounds, then stop), `rollback` (the actor undoes this step, then stop), `stop`; optional text after `:`.
- Text before the table other than the title and `Goal:` is free (notes); it is part of the agreed content.
- The keys (`Goal:`, the column names, `fix`/`rollback`/`stop`) are fixed and English; the text of the steps is in any language.
  A `|` inside a cell is written `\|`.
  Markdown, so that what the person reads before agreeing is exactly the content whose sha256 is agreed.

A plan may also be written as **blocks** (pseudocode with conditions, loops and recovery steps), and built from a concept plus the values of one case — see "A plan may be written as blocks" below and `openspec/changes/archive/2026-11-30-plan-blocks/design.md` for the grammar.

## Requirements

### Requirement: The surface is the playbook command
The feature SHALL be named **playbook** end to end: the person's command is `/playbook agree …` (applied by the `UserPromptSubmit` hook from the person's own prompt, also as `/ai-playbooks:playbook agree …`), the agent CLI is `aipb playbook <sub>` with subcommands `new | case | run | render | check | show | verify | ls | start | done | fail | take | stop | wait | skip | decide | ask | autorun-ask | watch | thread | concepts | set-value | relocate | share | adopt`, the skill is `playbook`, the store root is `{data}/playbooks/<name>/`, the config keys are `playbook.*`.
The file names are the format's own: the concept `playbook.md` (or `plan.md`), `values.env` and `README.md` of a run folder, the store's `journal.jsonl`, the ```` ```playbook ```` fence and its grammar tokens.
The skill also carries the working mode: while it is in force an agent runs its playbook steps without asking for confirmations between steps, and stops and asks (a button through the bridge, else its person's session) at anything the playbook does not say; `/playbook free` ends the mode for this conversation, returning to ordinary confirmations.
The mode is a property of the conversation the skill was invoked into — the tool stores no mode state.

#### Scenario: the person's agreement
- **WHEN** the person types `/playbook agree delivery` after the playbook was shown in full (or with `digest <12 hex>` of its text), and the plan passes the checks
- **THEN** the agreement is journaled and the relay line names the command as `/playbook agree`

Test: `tests/test_plan_hook.py`

#### Scenario: a playbook never shown is not agreed in the terminal
- **WHEN** the person types `/playbook agree delivery` and no digest of a full show is held for the user (never shown in full, only the plain table shown, or the shown digest is lost) and no `digest <12 hex>` is given
- **THEN** the agreement is refused with a line saying to show it first or to agree with `digest <12 hex>`, and nothing is journaled; with the right `digest`, or after `show` with the text unchanged, it is agreed; a wrong digest or a changed text is refused as changed since read

Test: `tests/test_plan_hook.py` (AgreeBindsWhatWasRead)

#### Scenario: a project's own bare command wins
- **WHEN** the project has its own `playbook` command or skill and the person types `/playbook agree delivery`
- **THEN** the hook does not apply it; the prefixed `/ai-playbooks:playbook agree delivery` is still the plugin's

Test: `tests/test_plan_hook.py`

#### Scenario: the mode is the skill's, free ends it
- **WHEN** an agent invoked `/playbook` and later `/playbook free`
- **THEN** between the two it ran its steps without step-boundary questions and stopped at an off-plan change; after `/playbook free` it asks as before, and nothing on disk changed

NEW

### Requirement: The tool talks to ai-most and to nothing else
Every delivery, post, button and name lookup SHALL be one call of the `aimost` CLI, made from one module (`src/aipb/bridge.py`); the tool SHALL NOT import or call any session tooling.
A step is handed over with `aimost inbox put <actor> <text> --from ai-playbooks --kind message` and no `--via`; waking the actor is ai-most's dispatch.
Every chat post into a thread or as a new thread SHALL carry `--why "<reason>"`: the caller's own reason from its context (the run, the playbook, the step), one line of at most 300 characters, never a constant, also on the re-post after a channel that did not take the thread.
The tool SHALL pass `--why` only when `aimost post --help` names it (read once per process; a help that cannot be read counts as naming it), and SHALL never retry a post on a failure.
A playbook's thread opened with neither `Channel:` nor `playbook.channel` SHALL still open, and one line on stderr SHALL name `playbook.channel` and the configuration file to set it in; a named channel that refuses the thread SHALL bind no thread, and one line on stderr SHALL say the playbook has no chat thread, naming the channel, the refusal, any failed retry without a channel, and `Channel:` / `playbook.channel` with the configuration file.
Without `aimost` (not installed, or `playbook.bridge: false`) nothing is delivered, one line in the log says so for each actor, the step is not recorded as told, and the next pass of `watch` tries again.

#### Scenario: no aimost
- **WHEN** a playbook is agreed and `aimost` is not installed
- **THEN** no notice is recorded, the log names the actor and says nothing was delivered, and the plan is otherwise usable

Test: `tests/test_plan_handover.py` (test_no_aimost_the_step_waits_and_the_log_says_why)

#### Scenario: a post names why
- **WHEN** the tool opens a playbook's thread, or posts into a thread, and ai-most refuses a thread post without a reason
- **THEN** the post carries `--why` with the caller's reason ("playbook <name>: its work thread"), and is not lost; an ai-most whose help does not name the flag gets the post without it, once

Test: `tests/test_post_why.py`

#### Scenario: delivery
- **WHEN** step 1 may start and its actor is `builder`
- **THEN** `aimost inbox put builder <text> --from ai-playbooks --kind message` is called once, without `--via`

Test: `tests/test_plan_handover.py` (test_the_put_has_no_via_and_names_the_tool_as_the_sender)

### Requirement: The old store and configuration are carried over once
On the first touch of the store, if `~/.local/state/ai-most-agents/playbooks/` exists and the store has no playbooks, the tool SHALL copy it (journals, source files and locks byte for byte), never move or delete the original, and write a marker so the copy happens once.
The `playbook` section of `~/.config/ai-most-agents/config.json` SHALL be read as defaults for keys the tool's own files lack, without its `bridge` key, and never written.

#### Scenario: first use after the split
- **WHEN** the old directory holds a playbook with a journal and the new store is empty
- **THEN** the playbook is there with the same journal, the old directory is untouched, and a second use copies nothing

Test: `tests/test_plan_store.py` (Migration)

#### Scenario: the old configuration as defaults
- **WHEN** only the old file names `playbook.people`
- **THEN** those people are used; a key in the new file wins

Test: `tests/test_plan_store.py` (LegacyConfig)

### Requirement: Actors are checked against ai-most
The check SHALL ask `aimost inbox known <role>… --json` once for all the actors of a playbook and its curator.
An actor with no inbox and no registry entry SHALL fail the check as an unknown actor, as SHALL a name ai-most refuses as a role name, whatever a role file or the configuration says; a person of `playbook.people` is not an ai-most session and is not asked about.
An actor that exists but is not woken when closed SHALL pass with one warning line per actor, carrying ai-most's own text (else `<role> will not be woken when closed: relaunch=<x> — aimost wake add <role> --relaunch on`), shown to the person before the agreement by `check`, `show`, the chat button and the terminal answer.
Where ai-most has no such subcommand, answers with an error, or leaves a role out of its answer, one warning line SHALL say that ai-most cannot tell whether actors can be woken, and the check SHALL NOT fail on that.

#### Scenario: a role never started
- **WHEN** an actor has no inbox and is not in the registry
- **THEN** `check` fails with "unknown actor"

Test: `tests/test_bridge.py` (test_an_actor_with_no_inbox_and_not_in_the_registry_fails_the_check)

#### Scenario: a configured or role-file actor ai-most does not know
- **WHEN** an actor has a role file and no inbox and no registry entry
- **THEN** `check` fails with "unknown actor"

Test: `tests/test_bridge.py` (test_an_actor_ai_most_does_not_know_fails_even_when_configured_or_a_role_file)

#### Scenario: a role that is not woken when closed
- **WHEN** ai-most says one actor does not wake closed
- **THEN** `check` passes and prints one warning for that actor

Test: `tests/test_bridge.py` (test_exit_1_one_actor_does_not_wake_closed_passes_with_a_warning_for_it)

#### Scenario: ai-most cannot tell
- **WHEN** `inbox known` is missing or ends with an error
- **THEN** `check` passes with the single line "ai-most cannot tell whether actors can be woken"

Test: `tests/test_bridge.py` (test_a_missing_subcommand_is_one_warning_never_a_failure)

### Requirement: A post has an identity
A chat post SHALL be made by the session that calls (left to ai-most to name), by the role in `AIMOST_ROLE` when set, and otherwise — the timer and the prompt hook run in no session — by the role named by `playbook.bot` (default `ai-playbooks`).

#### Scenario: the timer posts
- **WHEN** `watch` posts to the person with no session and no `AIMOST_ROLE`
- **THEN** the post is made as `playbook.bot`

Test: `tests/test_bridge.py` (Identity)

### Requirement: A plan is checked before it can be agreed
`aipb playbook check <name>` SHALL refuse (code 1, every problem listed) a plan where: the title, the goal or the table is missing; a step number repeats; a step has no actor, or the actor is neither a known session/role name (a role or inbox ai-most knows) nor a person in `playbook.people`; `After` names a step that does not exist or makes a cycle; `If not` is not one of the three forms; **"Done when" cannot be checked** — it has none of: a number, a link, an inline `command`, or a state word from `playbook.check_words` (default: green, merged, deployed, enabled, passes, returns, exists, "ok" from).
Agreement is possible only for a plan that passes `check`.

#### Scenario: a vague step
- **WHEN** a step's "Done when" is "works well"
- **THEN** `check` says "step 3: 'Done when' cannot be checked — give a number, a link, a command or a state", code 1
NEW

### Requirement: Only the person agrees, to exact content
A plan SHALL become agreed only by the person: ordinarily in the chat by the bridge's owner confirmation (`aipb playbook ask <name>` → `aimost confirm`, the card in the case's thread, when the bridge is installed); as the fallback for an emergency, when the chat is unavailable, in the terminal by typing `/playbook agree <name>` applied by the `UserPromptSubmit` hook from the person's own prompt — a prompt that starts with the command; a message of another session is never a command.
`/plan` is Claude Code's own command, which is why the person's command is a subcommand of `/playbook`.
The agreement records the **digest of the content**, who, how (`terminal` | `chat`) and when, into the journal.
The digest is the sha256 of `plan.md`; for a concept + values pair it is the sha256 of `concept\t<path>\t<sha256>\nvalues\t<path>\t<sha256>\n` (fixed order, with the paths), plus one `include\t<path>\t<sha256>\n` entry for each file the concept includes, after those, in the order the directives appear — a concept without includes digests exactly as it did before includes existed.
The record keeps the digest of every one of those files.
A plan whose current digest differs from the agreed one is **not agreed** — any edit of any of those files withdraws the agreement until the person agrees again; `aipb playbook show` says so and names the file that changed (one concept edited withdraws the agreement of every case built on it, and so does one edited fragment).
A session can neither write an agreement itself (`aipb playbook` has no such command) nor make an edited plan count as agreed.

#### Scenario: an edit after the agreement
- **WHEN** a plan is agreed, and then a step is added to `plan.md`
- **THEN** `show` prints "not agreed: changed after the agreement of <time>", and `start` of any step is refused
NEW

#### Scenario: the concept is edited
- **WHEN** two cases `app-to-b` and `app-back` use the concept `app-move.md`, both agreed, and the concept is edited
- **THEN** `show` of each prints "not agreed: concept …/app-move.md changed after the agreement of <time>"; `start` is refused in both
NEW

#### Scenario: an included fragment is edited
- **WHEN** a case whose concept includes `preflight-access.md` is agreed, and then the fragment is edited
- **THEN** `show` prints "not agreed: include:work-plans/preflight-access.md … changed after the agreement of <time>"; `start` is refused
NEW

#### Scenario: the person agrees through the new command
- **WHEN** the person types `/playbook agree delivery` in their own session, after the playbook was shown in full (or with `digest <12 hex>` of its text)
- **THEN** the hook journals the agreement (same digest rules; a playbook not shown in full and given no digest is refused, nothing journaled), answers with the state line, and no model turn is needed to apply it
NEW. Test: `tests/test_plan_hook.py`

### Requirement: A step runs only inside the agreed plan
`aipb playbook start <name> <step>` SHALL be refused (code 1, the reason) unless: the plan is agreed and unchanged; every step in `After` is ✅; the step is ⏳ (or ⛔ after a `fix` round left); the caller is the step's actor (its session name, or a session of its role).
Started, the step is ▶ in the journal with the plan's sha256. Inside a started step the actor does what the step says without asking the person — including a merge, a rollout or a production write the step names — and anything the plan does not say is not done: the actor stops (`aipb playbook stop`) and asks.

#### Scenario: someone else's step
- **WHEN** session `ai-most` runs `aipb playbook start delivery 3` (actor `devops`)
- **THEN** code 1, "step 3 is devops's"
NEW

### Requirement: Done needs a proof, failure follows the plan
`aipb playbook done <name> <step> --proof "<link, number, output>"` SHALL mark ✅ only with a non-empty proof, only for a ▶ step of the caller, or as the first mark of an ordinary step that is ⏳ (`wait`) — not a condition and not a Confirm step — with the checks of a start (its `after` predecessors done or skipped, its `not-before`/`not-after` window) and without writing a `start` line.
`aipb playbook fail <name> <step> --why "…"` may likewise be the first mark of an ordinary step from ⏳ (the same checks) and from a ▶ step, and follows the step's `If not`: `fix N` — back to ⏳ while rounds are left, then ⛔; `rollback` — ⛔ with "rolled back: <why>" once the actor confirms the rollback is done (`--rolled-back`); `stop` — ⛔.
A Confirm step and a condition SHALL take no `done` or `fail` as their first mark: a Confirm step starts first (its go is asked at its start), a condition is decided (`decide`); a person's step and a step that already runs are as before (the window is not checked for a step that runs).
`aipb playbook stop <name> <step> --why` marks ⛔ at once.
A ⛔ step stops the plan: no step after it starts, and the person is told (see handover).

#### Scenario: a short step is done without a start
- **WHEN** an ordinary step waits, its predecessors are done or skipped and its window is open, and its actor runs `aipb playbook done <name> <step> --proof "…"` (or `fail --why "…"`)
- **THEN** the mark is written with no `start` line and the next step is ready; before its predecessors it is refused `waits`, outside its window `window`, and a Confirm step or a condition is refused `state`
Test: `tests/test_plan_skip.py` (Skip.test_done_and_fail_as_the_first_mark_of_a_short_step, Skip.test_fail_as_the_first_mark_follows_the_else_run, Skip.test_first_mark_respects_waits_and_window, Skip.test_first_mark_of_a_confirm_step_is_refused_and_skip_needs_no_go, Skip.test_first_mark_of_a_condition_is_refused), `tests/test_plan.py` (Cli.test_done_needs_proof_and_a_running_step), `tests/test_plan_guard_cli.py`, `tests/test_vectors.py` (MarkGuard); `mattermost-plugin/server/firstmark_test.go` (TestDoneAsTheFirstMarkOfAShortStep, TestFailAsTheFirstMarkOfAShortStep, TestFirstMarkRespectsWaitsAndWindow, TestFirstMarkOfAConfirmStepIsRefused, TestFirstMarkOfAConditionIsRefused)

#### Scenario: fix rounds run out
- **WHEN** a `fix 2` step fails a third time
- **THEN** it is ⛔ "3 rounds, limit 2: <why>" and the person is asked what next
NEW

### Requirement: A require that does not hold yet leaves the step waiting
A step whose `require` does not hold yet SHALL NOT be stopped: its actor marks `wait` — `aipb playbook wait <name> <n> --why "<the condition that does not hold yet>"` for a local playbook, `aipb playbook wait <run-id> <n> --why "…"` for a run the plugin made — and the step stands in its unstarted mark wait with that reason; the run, its agreement and its Confirm go stay, and no new card is ordered.
The mark SHALL be allowed from the step's mark wait (an actor may note the wait before any start) and from run (the start is taken back), only with a non-empty `--why` (refused `missing`, as for `stop` and `fail`), only for a step that has `require` text, not for a condition, not before its `after` predecessors are done (`waits`), not for a recovery or skipped step, and for a step with several performers only by its holder while it runs (`taken`); a person never marks wait.
A `start` after `wait` SHALL start the step as usual and clear the wait reason; a Confirm step whose start was taken back to wait asks the person's go again at the next start (one go, one start).
The wait ends by an explicit `stop` of the actor, by `fail` after a start, or by the run's own clocks: the close of the step's window stands the run for a person's decision, as today, while a run that waits keeps its lock and its place in the queue.
The tool SHALL print the step's `require` as its first check at every `start`, for a local playbook and for a run the plugin made, with the conditional wait instruction («the tool does not check it; if it does not hold: aipb playbook wait … --why "require: …" (the step stays waiting; repeat aipb playbook start … when the condition holds)») instead of the stop instruction — the tool does not judge the condition, the actor checks it; `wait` prints what the step waits for and that start is repeated when it holds; `show` prints the reason.
In the plugin the marks route SHALL apply the same transition table (the same reason words `state`, `waits`, `missing`, `taken`), the fold SHALL set the wait mark with its reason and clear the holder and the start time, the step SHALL carry `require`, the `by`/`at` of its wait and its `waiting_since`, the strip SHALL stay waiting, and the timeline SHALL read "waiting for its condition" with the reason as its text.

Test: `tests/test_plan.py`, `tests/test_plan_run_marks.py`, `tests/test_plan_runs.py`, `tests/test_plan_guard_cli.py`, `tests/test_vectors.py`; `mattermost-plugin/server/wait_test.go`, `authority_test.go`, `runs_test.go`; `tools/mutations-playbook-plugin-run.json`, `tools/mutations-playbook-run-marks.json`, `tools/mutations-playbook-cli.json`, `tools/mutations-playbook-model.json`, `tools/go-mutations-plugin.json`

#### Scenario: a step whose require does not hold yet
- **WHEN** an actor starts a step that has `require`, finds it not met, marks `wait` with the condition, and later starts it again when the condition holds
- **THEN** the first start prints "first check (require): … — the tool does not check it; if it does not hold: aipb playbook wait …" (local and plugin run), the step is wait with that reason in the journal and in `show`, no new agreement is needed, the second start runs the step with the old reason cleared, and `done` finishes it
Test: `tests/test_plan.py` (Wait), `tests/test_plan_run_marks.py` (RunMarks.test_start_prints_the_first_check_of_a_step_that_has_a_require, test_wait_sends_the_mark_and_prints_the_condition), `mattermost-plugin/server/wait_test.go` (TestWaitAMarkLeavesTheStepWaitingAndStartResumes)

#### Scenario: what wait refuses
- **WHEN** `wait` has no `--why`, or the step has no `require`, is a condition, waits for an undone predecessor, is done already, or (a listed step that runs) is marked by another performer
- **THEN** the command and the plugin refuse with the reason words `missing`, `state`, `waits` and `taken` as the transition table gives them, and nothing is marked
Test: `tests/test_vectors.py` (MarkGuard), `tests/test_plan_guard_cli.py`, `tests/test_plan.py` (Wait.test_wait_refusals, Wait.test_wait_of_a_started_listed_step_is_only_its_holders), `mattermost-plugin/server/wait_test.go` (TestWaitRefusalsAndTheListedHolder, TestMarkGuardVectors)

#### Scenario: a person never marks wait
- **WHEN** a person, or a bot on behalf of a person's step, sends `wait`
- **THEN** the plugin refuses it as not a person's act and the person's step is marked only by her ok or Cannot
Test: `mattermost-plugin/server/wait_test.go` (TestWaitRefusalsAndTheListedHolder), `tests/test_plan.py` (Wait.test_wait_refusals)

#### Scenario: a Confirm step taken back to wait asks the go again
- **WHEN** the person gave the go, the actor started a Confirm step, marked it `wait`, and later starts it again
- **THEN** the next start needs a new go of the person
Test: `tests/test_plan.py` (Wait.test_a_wait_of_a_confirm_step_asks_the_go_again)

#### Scenario: the plugin page shows the wait and its reason
- **WHEN** a run the plugin made has a step marked `wait` with a reason
- **THEN** the step carries its `require`, the `by`/`at` of the wait, its `waiting_since`, the strip stays waiting, and the timeline reads "waiting for its condition" with the reason as its text
Test: `mattermost-plugin/server/wait_test.go` (TestWaitAMarkLeavesTheStepWaitingAndStartResumes, TestTimelineNamesTheWait), `tests/test_plan_run_marks.py` (test_show_prints_the_wait_reason)

#### Scenario: clocks and the lock while a step waits
- **WHEN** a started step is taken back to `wait` and the step's window closes, or another run waits for the run's lock
- **THEN** the `within` and holder-wait clocks drop, the ready-wait and window-close clocks stay, the close of the window stands the run, and the waiting run keeps its lock while the queued run stays queued until it ends
Test: `mattermost-plugin/server/wait_test.go` (TestWaitAfterStartDropsItsClocksAndWindowEndStandsTheRun, TestWaitKeepsTheRunsLockAndTheQueue)

#### Scenario: the fold of wait
- **WHEN** the events of a step are start, wait with a reason, start again, done (and a listed step's wait by another performer)
- **THEN** the wait sets the mark and its reason and clears the holder and the start time, the next start clears the reason, and a non-holder's wait of a running listed step is passed by
Test: `tests/test_vectors.py` (RunFold), `tests/test_plan.py` (Store.test_wait_sets_its_mark_reason_and_clears_the_start), `mattermost-plugin/server/wait_test.go` (TestWaitFoldClearsTheHolderAndTheReason, TestRunFoldVectors)

### Requirement: A step its actor does not need is skipped
An actor whose step is not needed SHALL be able to skip it with a reason: `aipb playbook skip <name> <n> --why "<…>"` for a local playbook, `aipb playbook skip <run-id> <step> --why "<…>"` for a run the plugin made.
The reason is required (`missing`); only the step's actor may skip it, from `wait`, `run` or `rollback`, never a condition, a person's step, a recovery, or a step that is done, stopped or already skipped (`state`); only after the steps it waits for are done or skipped (`waits`), and for a step with several performers only its holder while it runs (`taken`).
Neither the step's `not-before`/`not-after` window nor the person's go of a Confirm step applies to a skip: a Confirm step is skipped without a go.
The skip SHALL write the journal line `skip` with the reason in `why`; the step counts as done for `after` and for the end of the run (the run is done when every step is done, skipped or off), its `else` and any recovery it names are not touched, its clocks are dropped, the next ready step becomes the step in hand, `show` prints the reason and the run detail and timeline read "step <n> skipped by <login>" with the reason.
The local tool and the plugin's marks route SHALL apply the same transition table (the same words `state`, `waits`, `taken`, `missing`), keep `skip` in the fold (mark and reason set, holder cleared), and the run detail's strip reads `skipped`.

#### Scenario: a step the actor does not need
- **WHEN** an actor skips a waiting or running step with `--why` (or its bot sends `skip` to a plugin run)
- **THEN** the step is skipped with its reason, the next ready step is current, and the run's `else` is not run
Test: `tests/test_plan_skip.py` (Skip.test_skip_a_waiting_step_and_the_next_goes_on, Skip.test_skip_from_run_takes_it_back, Skip.test_skip_does_not_trigger_the_recovery_and_finishes_the_run), `tests/test_plan.py` (Store.test_skip_sets_its_mark_reason_and_clears_the_holder), `tests/test_plan_run_marks.py` (Skip.test_skip_sends_the_mark_and_prints_the_next_step), `mattermost-plugin/server/skip_test.go` (TestSkipAMarkSkipsTheStepAndTheNextGoesOn, TestSkipDoesNotTriggerTheElseRecovery, TestSkipFoldSetsTheMarkAndItsReason)

#### Scenario: a step that waits for its predecessors
- **WHEN** a step is skipped before a step of its `after` is done or skipped
- **THEN** it is refused with the reason word `waits` and nothing is marked
Test: `tests/test_vectors.py` (MarkGuard), `tests/test_plan_guard_cli.py`, `tests/test_plan_skip.py` (Skip.test_skip_refusals), `mattermost-plugin/server/skip_test.go` (TestSkipRefusals)

#### Scenario: a Confirm step is skipped without a go
- **WHEN** a Confirm step is skipped from wait
- **THEN** it is skipped with no go asked or marked, while `done` or `fail` as its first mark is refused with the reason word `state` naming the Confirm step
Test: `tests/test_vectors.py` (MarkGuard), `tests/test_plan_skip.py` (Skip.test_first_mark_of_a_confirm_step_is_refused_and_skip_needs_no_go), `mattermost-plugin/server/skip_test.go` (TestSkipAConfirmStepNeedsNoGo)

#### Scenario: what skip refuses
- **WHEN** `skip` has no `--why`, or names a condition, a recovery, a done step, a person's step, or another performer's listed step
- **THEN** it is refused with the reason words `missing`, `state` or `taken` as the transition table gives them, and nothing is marked
Test: `tests/test_vectors.py` (MarkGuard), `tests/test_plan_guard_cli.py`, `tests/test_plan_skip.py` (Skip.test_skip_refusals), `mattermost-plugin/server/skip_test.go` (TestSkipRefusals)

### Requirement: The tool hands the work over
When a step becomes ✅, the tool SHALL wake every actor whose step now has all its `After` done, with "playbook <name>, step <n> «<step>» is yours — `aipb playbook start <name> <n>`": into the actor's ai-most inbox, which wakes it (a step of several performers goes to the live ones, else the first listed).
A person's step and every ⛔ go to the person: the playbook's thread, else the inbox of the session where the plan was agreed.
A person's step is marked by the person, the same way as an agreement — ordinarily in the chat (`aipb playbook ask <name> <step>` raised by the waiting session → `aimost confirm`; the proof is `chat: ok from <person>`), as the fallback when the chat is unavailable in the terminal (`/playbook agree <name> <step>` typed there, with the person's words as the proof).
The waiting call writes the mark into the journal the plan has, so a plan running on a machine where the person has no session is marked on the machine its journal lives on; the bridge itself writes into no plan store.
A press of no marks nothing (the step stays ⏳ until the person is ready), and so does an answer that did not come before the timeout; if the plan was edited while the person was asked, nothing is written.
A session cannot mark a person's step on its own.
When a person's step becomes ready — at the mark that makes it ready, and again at each timer pass (`aipb playbook watch`) — the tool SHALL order its card per plan, step and agreed content (again when its process is gone, at most three times) — a detached `aipb playbook ask <name> <step>` that posts the card, waits for the press and records it — and SHALL NOT wait for the press itself (`Test: tests/test_plan_step_card.py` `AtHandover`); an open card of the step blocks a second one, a card of earlier content is closed, and the plain notice stays when the card cannot be ordered.
The card is addressed to the step's person; the press of another person (ai-most counts any of its confirmers) marks nothing and a fresh card for the person is ordered, at most three times.
When the last step is ✅ the plan is done and the person is told once.

#### Scenario: parallel steps meet
- **WHEN** steps 1 and 2 are ✅ and step 3 (`devops`, after 1, 2) is ⏳
- **THEN** `devops` gets "playbook delivery, step 3 … is yours" once, at the moment the second of them is done
MODIFIED

#### Scenario: the person's ok reaches a plan running on another machine
- **WHEN** a plan's journal lives on the executor's machine, the person has no session there, and the waiting session runs `aipb playbook ask app-back 6`; the person presses ✅ in the chat
- **THEN** `journal.jsonl` on the executor's machine gains `done` with the person as author and `via: "chat"`, and `show` there prints step 6 ✅
NEW

#### Scenario: the timer pass orders a person's card once
- **WHEN** a person's step becomes ready and `aipb playbook watch` runs twice
- **THEN** one detached `ask` is started with a card record of its own, and the second pass starts none
Test: `tests/test_plan_step_card.py` (test_a_second_pass_orders_nothing)

#### Scenario: another person pressed the card
- **WHEN** the owner presses the card of a step that is alice's, and then alice presses the fresh card
- **THEN** the first press marks nothing, a new card for alice follows in the thread, and the second press marks the step
Test: `tests/test_plan_step_card.py` (test_another_persons_press_orders_a_fresh_card_and_the_right_press_marks)

#### Scenario: declined or expired
- **WHEN** on an open `aipb playbook ask app-back 6` the person presses ❌, or the timeout passes
- **THEN** nothing is marked, step 6 stays ⏳, and the waiting `ask` exits 1
NEW

### Requirement: The journal is the record
Every mark SHALL be appended to `journal.jsonl` (never rewritten) with time, step, mark, actor session and its id, plan sha256, a **fingerprint of the step's content** (`sfp` — the sha256 of the step's parsed content as canonical JSON), proof or reason.
A mark counts under the agreement whose sha it carries; after the plan is edited and the person agrees again, a mark of a step whose content the edit did not change counts under the new agreement too — by its fingerprint — while a mark of a step whose text was edited (or of a step that no longer exists under the same content) does not.
`aipb playbook show <name>` prints the table with the current mark of each step, the agreement state, and what waits for whom; `aipb playbook ls` lists plans with their state (draft, agreed, running, stopped, done).

#### Scenario: show
- **WHEN** steps 1, 2 are ✅, 3 is ▶
- **THEN** `show` prints the table with ✅ ✅ ▶ ⏳, "agreed by alice · terminal · <time>", "running: step 3 (devops)"
NEW

#### Scenario: an edit re-agreed keeps the marks it did not touch
- **WHEN** steps of a running plan are ✅ and ⏭, a later step's text is edited, and the person `/playbook agree`s the new content
- **THEN** the untouched steps stay ✅/⏭ with their proofs (their `sfp` matches), the plan is running again from where it stopped, and its next ⏳ step starts without redoing anything
NEW. Test: `tests/test_plan_blocks_run.py` (Run.test_an_edit_reagreed_resumes_where_it_stopped)

#### Scenario: an edited step loses its mark
- **WHEN** a ✅ step's own text is edited and the person `/playbook agree`s again
- **THEN** that step is ⏳ with an empty proof again; the other steps are untouched
NEW. Test: `tests/test_plan_blocks_run.py` (Run.test_an_edit_reagreed_resets_the_edited_step)

### Requirement: A Confirm step asks for the go at its start
A step with `Confirm` = `yes` SHALL start only after the person's go for this run: asked by `start` itself as a card in the plan's chat thread, addressed to the plan's approvers and counted only when one of them presses it (a press of anyone else is not the go and a fresh card goes up), or, as the fallback when the chat is unavailable, given in the terminal (`/playbook agree <name> <n>` on a session's step); without it `start` is refused with how to give it.
One go — one run: after a `fail` round the next start needs a new go.
A go belongs to the exact digest it was given for: after an edit and a fresh agreement a Confirm step needs a new go, even when its own text did not change.
For a run the plugin keeps, whose local playbook does not exist, `aipb playbook start <run-id> <step>` of a Confirm step SHALL ask the go the same way: when no go of the step (or of its `for … confirm:` group) stands under the run's digest after its last start or take, `start` SHALL read the approvers of the version (else of the playbook's agreement), post the whole text of the step into the run's thread, order an edge card addressed to the approvers (its title names the step by its code and its `say:` line — `` `0200-install` — Install the plugin`` — and ends ` — run <run>, step <step>`, its command is `mark run <run> <step> go`, its life set as `ttl`), wait for the press, and send the `go` mark with the press record and the session `edge:<record>` before the `start` mark; when the go is already given it SHALL send only `start`.
A press of someone who is not an approver SHALL NOT be the go: the thread is told and a fresh card is ordered (up to three times), and nothing is marked until an approver presses.
A timeout, a no, a missing thread, no bridge, no approvers or a press with no record SHALL be refused with exit 1 and nothing marked.
The run detail (`GET /api/v1/runs/<id>`) SHALL carry of a Confirm step `confirm`, `group`, `do`, `ensure` and `else` (`kind`, `n`, `text`, `run`), the value of a secret covered by `(secret)`, and none of those fields on an ordinary step; `say` SHALL be carried for every step that has one.

#### Scenario: a rollout step
- **WHEN** devops runs `aipb playbook start delivery 3` (Confirm yes) and the person has not given the go
- **THEN** code 1 "step 3 needs the person's go at its start — the person: the chat button (aipb playbook ask delivery 3), or /playbook agree delivery 3 if the chat is unavailable", or with the bridge the button is posted and the step starts on ✅
NEW

#### Scenario: the go of a Confirm step by run id
- **WHEN** `aipb playbook start <run-id> <step>` starts a Confirm step of a run the plugin keeps and its go is not given
- **THEN** the whole text of the step goes into the run's thread, the go card goes to the approvers with the command `mark run <run-id> <step> go`, and on an approver's press the `go` mark with the record and the `edge:<record>` session is sent before `start`
Test: tests/test_plan_run_marks.py ConfirmGo.test_start_asks_the_go_card_posts_the_step_and_marks_go_then_start, ConfirmGo.test_the_go_card_title_names_the_step_by_its_code_and_its_say, ConfirmGo.test_approvers_fall_back_to_the_agreement; mattermost-plugin/server/runs_test.go TestRunDetailOfAConfirmStepCarriesItsFields, TestRunDetailCarriesTheSayOfTheStepInHand

#### Scenario: the go of a Confirm step is already given
- **WHEN** the go of the step, or of another step of its `for … confirm:` group, stands under the run's digest after the last start or take
- **THEN** no card is asked and only `start` is sent
Test: tests/test_plan_run_marks.py ConfirmGo.test_a_go_already_given_asks_no_card, ConfirmGo.test_a_go_given_to_another_step_of_the_group_asks_no_card, ConfirmGo.test_go_given_mirrors_the_plugins_rule

#### Scenario: a wrong press on the go card by run id
- **WHEN** someone who is not one of the approvers presses the go card
- **THEN** the thread is told, a fresh card is ordered (up to three), nothing is marked until an approver presses, and when the presses run out the start exits 1
Test: tests/test_plan_run_marks.py ConfirmGo.test_a_wrong_press_puts_a_new_card_and_marks_nothing_until_the_approver_presses, ConfirmGo.test_wrong_presses_run_out_and_mark_nothing

#### Scenario: no go is taken by run id
- **WHEN** the go card is not pressed in time, answered no, the run has no thread, there is no bridge, no approver is named or the press has no record
- **THEN** `start` exits 1 with the reason and no mark is sent
Test: tests/test_plan_run_marks.py ConfirmGo.test_no_press_in_time_marks_nothing, ConfirmGo.test_a_no_marks_nothing, ConfirmGo.test_a_run_with_no_thread_asks_no_card_and_marks_nothing, ConfirmGo.test_no_bridge_refuses_before_any_card, ConfirmGo.test_no_approvers_refuses_before_any_card, ConfirmGo.test_a_press_with_no_record_marks_nothing, ConfirmGo.test_the_plugins_refusal_of_the_go_mark_stops_before_the_start

### Requirement: The plan has a thread, a curator and the actors' modes
With the bridge, the agreement SHALL create the plan's chat thread once (its root is recorded in the journal) and make the curator and every session actor follow it; the person's notices go to that thread.
When a step starts, the actor's inbox mode is set from `Actors:`.
With a curator, every mark of the agreed content and every ⛔ go to the curator (who finds the cause and brings the person the options), not straight to the person; without one — to the person.
The curator neither agrees, nor starts or marks steps.

#### Scenario: the curator is told
- **WHEN** a curated plan's step 1 is done with proof `ci/7`
- **THEN** the curator gets "plan delivery: step 1 done by builder: ci/7"
NEW

### Requirement: A plan chooses the channel of its thread
A plan MAY carry a header line `Channel: <channel>` (a channel name, letters, digits, `-` and `_`, optionally after `~`, in any case); the line is part of the agreed content, so a change of it withdraws the agreement.
A new thread of the plan SHALL open in that channel; without the line it opens in `playbook.channel`, and with neither in the place ai-most gives a new thread of the bot.
A named channel that refuses the thread, or where the bot is not a member, SHALL NOT bind a thread: no `thread` record is written, no actor follows it, and the tool SHALL say in one line on stderr that the playbook has no chat thread, naming the channel, the refusal (also when the retry without a channel gets no answer or fails) and `Channel:` / `playbook.channel` in the configuration file, and SHALL log it as `not bound`.
With no channel named at all (`Channel:` and `playbook.channel` both unset) the thread SHALL still open in the place ai-most gives a new thread of the bot, with the line naming `playbook.channel`.
A thread bound with `aipb playbook thread` SHALL win over any channel (no thread is created).
`check` SHALL refuse a value that is not a channel name and, when the configuration lists `playbook.channels`, a channel outside the list (naming the allowed ones); with no list only the form is checked.
`Channel: ${NAME}` in a concept without an `autorun:` block takes its value like any placeholder; in a concept with the block it is refused (a value may stand only in `do`, `ensure` and `require`).
`show` prints the channel, normalised.
Changing `Channel:` after the thread was opened SHALL not move the thread.
A plan's bound thread SHALL be movable to another root with `aipb playbook thread <name> <root> --move`: a new `thread` record is appended to the journal, cards and notices from then on go to the new thread, the earlier cards and notices stay in the old thread, and with the bridge the actors and the curator follow the new thread.
With no thread bound, `--move` SHALL bind `<root>` as `aipb playbook thread <name> <root>` does.
Without `--move` a different root SHALL be refused, naming the bound one; `--move` with the same root SHALL change nothing; a malformed id SHALL be refused and nothing written.
When a thread is opened with a channel outside `playbook.channels`, the default channel SHALL be used instead, with one line on stderr.
A `playbook.channels` that is not a list of channel names SHALL be a `check` error.

#### Scenario: the plan names a channel
- **WHEN** a plan with `Channel: ~Deploy` is agreed and `playbook.channel` is `playbooks`
- **THEN** its thread opens in `deploy`, and a plan without the line opens in `playbooks`

#### Scenario: a channel outside the list
- **WHEN** `playbook.channels` is `["ops", "deploy"]` and the plan says `Channel: other`
- **THEN** `check` fails with "Channel: other is not in playbook.channels — the allowed ones: deploy, ops"

#### Scenario: a refused channel binds no thread
- **WHEN** the plan's channel, or `playbook.channel`, is a channel where the bot is not a member and ai-most refuses the new thread
- **THEN** no `thread` record is written, no actor follows it, and one line on stderr says the playbook has no chat thread, naming the channel, the refusal, any failed retry without a channel, and the setting to change

Test: `tests/test_plan_channel.py` Thread.test_a_refused_channel_leaves_the_plan_without_a_thread, `tests/test_post_why.py` Thread.test_a_channel_that_refused_the_thread_says_the_fix_too, Thread.test_a_refused_channel_and_a_retry_with_no_answer_leave_no_thread_and_say_so, Thread.test_the_thread_command_prints_the_refusal_and_exits_non_zero, Thread.test_no_channel_says_the_fix_and_the_thread_still_opens, `tests/test_vectors.py` (PlanParse), `tests/test_plan_step_card.py` BindThread.test_move_moves_the_plan_to_a_new_thread_and_names_both_roots, BindThread.test_after_a_move_the_new_thread_is_used_and_nothing_is_posted, BindThread.test_move_to_the_same_root_appends_nothing, BindThread.test_move_with_no_bound_thread_binds_once, BindThread.test_move_with_a_bad_id_is_refused_and_nothing_is_written, BindThread.test_move_with_a_bad_id_on_an_unbound_playbook_writes_nothing, BindThread.test_move_may_stand_before_between_or_after_the_two_positionals, BindThread.test_an_unknown_flag_is_a_usage_error, BindThread.test_move_without_a_root_is_a_usage_error, BindThread.test_the_actors_follow_the_new_root_after_a_move, BindThread.test_another_thread_is_refused_when_one_is_bound_and_the_same_one_is_fine

### Requirement: A plan names the life of its cards
A plan MAY carry header lines `Go within: <duration>` (how long the go card of a run can be pressed) and `Agree within: <duration>` (how long the agreement card of a version can be pressed), and a step's own `within:` SHALL be the life of that step's person card.
A duration is written as `within:` is (`30m`, `2h`, `1d`) and lies from `1m` to `7d`; `check` SHALL refuse any other, naming the line.
The lines are part of the agreed content, so a change of them withdraws the agreement, and a value of a concept SHALL NOT change them.
Every confirmation card the tool or the plugin orders SHALL carry its life, in whole seconds from 1 to a week, as the `ttl` of its description, so that ai-most does not close it after its own 15 minutes; the wait of the call SHALL NOT outlive that life.
The life is taken from the plan first: a go card from `Go within:`, an agreement card from `Agree within:`, a step's card from its `within:` and else from `Go within:`.
When the plan says none, the settings say: in the tool `playbook.ask_timeout` for a go card and `playbook.card_timeout` (two hours) for the others; in the plugin `GoWithin` (30 minutes) for a go card and for the card of a stood run, `CardTTLHours` (2) for an agreement card; an out-of-range plugin setting gives its default and a larger life is cut to a week.
A card whose life is shorter than twice the reminder interval SHALL be reminded at half its life, and the run of the plugin lapses when its go card's life is over.
The plugin and the tool SHALL read the headers alike (the shared parse vectors).

#### Scenario: the plan says how long
- **WHEN** a plan says `Go within: 20m` and a run of it is asked for
- **THEN** its go card is ordered with `ttl` 1200, a reminder comes at ten minutes and the run lapses at twenty

#### Scenario: the plan says nothing
- **WHEN** a plan carries none of the lines and the settings are as shipped
- **THEN** the plugin's go card carries `ttl` 1800 and the agreement card from git 7200

#### Scenario: a life out of bounds
- **WHEN** a plan says `Go within: 9d` or `Agree within: soon`
- **THEN** `check` refuses it with the line, and the plugin refuses a request for a run of it

Test: `tests/test_card_life.py`; `tests/vectors/plan-parse.json` (`*-card-life-*`, `go-within-is-not-the-go-header`; both parsers); `mattermost-plugin/server/cardttl_test.go`; `mattermost-plugin/server/plan_parse_test.go` (TestCardLifeHeadersAreReadAndCheckedAsThePythonToolDoes); `tests/test_plan_approvers.py` (CardLife)

### Requirement: A step that runs too long is noticed
`aipb playbook watch` (one pass, for a timer) SHALL tell, once per run of a step, the curator — else the person — about every ▶ step running longer than its `Within` (else `playbook.step_within`).

#### Scenario: overdue
- **WHEN** step 1 (`Within` 1h) was started 61 minutes ago
- **THEN** one pass tells the curator once; the next pass says nothing new
NEW

### Requirement: A plan may be written as blocks
A plan file with a fenced ```` ```playbook ```` block SHALL be read as a **block plan** (design: "Grammar"); a step id is `nnnn-name` or nested `nnnn.nnnn-name` (`0100-compose`, `0300.0100-compose`, see "A step id is nnnn-name…") and the old bare ids are still read: `step <id> [confirm]` blocks with `who:`, `after:`, `within:` and the sections `require`, `do`, `ensure` (required), `else` (required: `fix <N>` — at most N rounds of fixing this same step | `rollback (<how>)` | `stop` | `run <recovery id>`), applied when `ensure` is not met; a `require` that does not hold yet leaves the step waiting (`wait`), not stopped — nothing was done, the run stays alive and its actor repeats `start` when the condition holds; `if <id>: <condition>` with `then` and an optional `otherwise` body; `for <var> in <list>:`; `while <id>: <condition>` and `do <id>: <condition>` with `who:`, `say:`, optional `after:`, `within:`/`not-before:`/`not-after:`, a required `max: <N>` (whole number, 1 or more), an optional `else` (`rollback (…)`, `stop` or `run <recovery>`; `fix N` is refused), and a required non-empty `body` block; a loop inside a loop is a grammar error; a `while` inside a branch of an `if` is allowed; `recovery <id>`; `noreturn <step id>`.
A file without such a block is a table plan, read exactly as before.
A block plan SHALL have a `## Proposal` with Why, What changes, What does not change, Risks and Rollback, each with text; it is part of the agreed content.

#### Scenario: a step block is parsed
- **WHEN** a block plan has `step 0400-switch confirm` with `who: ops`, `after: 0100-preflight`, an `ensure` and `else run 0800-switch-back`
- **THEN** `check` accepts it; `show` lists `0400-switch` (ops, after 0100-preflight, Confirm, else → 0800-switch-back)
Test: `tests/test_plan_numbered_ids.py` (Ids)

#### Scenario: a step without a result
- **WHEN** a step has no `ensure`, or its `ensure` has no number, link, `command` or state word
- **THEN** `check` says "step switch: 'ensure' cannot be checked — …", code 1
NEW

#### Scenario: a block plan without a proposal
- **WHEN** the `## Proposal` section lacks "Risks"
- **THEN** `check` says "proposal: no Risks", code 1
NEW

### Requirement: A step id is nnnn-name and a step name in text is in backticks
Every step id of a block plan SHALL be `nnnn-name`: four digits, a dash, a lowercase name (`0100-compose`), and every place that names a step SHALL take the same form (`after:`, `else run`, `if`, `noreturn`, a loop step `0500-gateway[gw-1]`, `/playbook agree <name> <step>`).
A step name written in the text of the Proposal, `require`, `do`, `ensure`, a rollback text or an `if` condition SHALL stand in backticks; a bare one is a problem, a path or a URL that contains the name is not.
`check` SHALL report each id that is not `nnnn-name` once (a loop is one id) and each bare name, for every block plan: a plan with old ids is not agreed.
A concept that breaks the rule SHALL NOT be accepted for autorun.
Old ids SHALL still be read by `show`, `ls`, `start`, `done`, `fail` and `stop`.
A step id MAY be nested: `nnnn.nnnn-name`, with any number of four-digit parts before the dash (`0300.0100-compose`); every place that takes `nnnn-name` SHALL take it, in the tool and in the plugin's parser alike.
A part that is not four digits (`0300.01-x`, `0300.-x`) SHALL be refused by `check`; the full id is the identity, so `0300-roll` and `0300.0100-roll` are two steps and a repeated full id is a duplicate; the tail of a nested id in a text is not a bare step name.
What a nested id means (another playbook as a step) is not decided here.

#### Scenario: a numbered plan
- **WHEN** a block plan uses `0100-preflight` … `0500-gateway[gw-1]` in every position
- **THEN** it parses and `check` accepts it
Test: `tests/test_plan_numbered_ids.py` (Ids)

#### Scenario: a nested id
- **WHEN** a block plan has the steps `0300-roll` and `0300.0100-roll`, and `0300.01-roll` or `0300.-roll` in another plan
- **THEN** the first two parse, `check` accepts them and takes them for two steps; the malformed ones are not read as a step
Test: `tests/test_plan_numbered_ids.py` (Ids, BareNames), `tests/test_vectors.py` (PlanParse, the vectors `blocks-compound-*`), `mattermost-plugin/server/plan_parse_test.go`

#### Scenario: a plan with old ids
- **WHEN** a block plan has the id `preflight`
- **THEN** it is read (`show`, `ls`), and `check` says "the id must be nnnn-name" once for each id, code 1
Test: `tests/test_plan_numbered_ids.py` (Ids)

#### Scenario: a bare step name
- **WHEN** a `do` says `after 0100-preflight rsync …` without backticks
- **THEN** `check` says "a bare step name 0100-preflight in the text — write `0100-preflight`"
Test: `tests/test_plan_numbered_ids.py` (BareNames)

#### Scenario: a concept with old ids
- **WHEN** a concept with the `autorun:` block has the id `restart`
- **THEN** `concept_check` refuses it
Test: `tests/test_plan_autorun.py` (Check)

### Requirement: A step says in one line what it does
Every step, condition and recovery of a block plan SHALL carry `say:`, one line for the person: what the step does, at most 100 characters.
A `say:` SHALL hold no command (an executable followed by an argument anywhere in it, a flag, `--`), no step name, no invisible or control character, and none of the marks a card, a shell or the chat reads (back-tick, quote, `;`, `|`, `$`, `&`, `<`, `>`, a backslash, `@`, `[`, `]`, `*`, `~`, `#`, `…`, a dash of the hyphen or minus kind); it SHALL have a letter or a digit, and SHALL be judged as NFKC reads it.
`check` SHALL refuse a step without one, with two, or with a bad one — every iteration of a loop after its variables are put in — naming the line, the step and the sign, and for a step without one showing a sample line.
A `say:` SHALL not be part of the step's fingerprint: fixing it does not reset the marks of a step.
A running plan without `say:` needs an edit and a new agreement.
A card (the agreement, a person's step, the go of a Confirm step) SHALL be a function of the step's name and its `say:` line alone: it SHALL say them as written, never cut, never cleared, and the same plan SHALL give the same card byte for byte whatever the order of keys, the locale or the time.
The whole text of the step (`require`, `do`, `ensure`, `else`) SHALL go into the plan's thread as it is.
A table plan has no `say:`: its Step cell is the line, and `check` and `ask` SHALL judge it by the rule a card's line is judged by: a cell that reads as a command or makes a line longer than 200 characters is refused.
#### Scenario: a step without say
- **WHEN** a block plan has a step without `say:`
- **THEN** `check` says "line 13: step 0100-preflight: no say …" and the plan cannot be agreed
Test: `tests/test_plan_blocks.py` (Say)

#### Scenario: a say that is a command
- **WHEN** a `say:` reads "make the disk bigger" or holds a back-tick
- **THEN** `check` refuses it and says why
Test: `tests/test_plan_blocks.py` (Say)

#### Scenario: the card is the name and the say
- **WHEN** the agreement card of the reference plan is built twice, with the keys of the plan in the other order
- **THEN** the two cards are the same bytes, and each step line is its name, its `say:` and its actor
Test: `tests/test_plan_card_names.py` (Cards)

### Requirement: A card names a step once and carries its words as written
A card of the person (the agreement, a person's step, the go of a Confirm step) SHALL name a step once, in backticks, and say it in one line: the step's `say:` as written.
The title of a person's step card and of the go card of a Confirm step SHALL name the step by its code and its `say:` line, e.g. `` `0200-install` — Install the plugin``, in at most 160 characters (the code and the start of the `say:` line kept); the card's command block (`mark run <run> step <step> <act>`) SHALL stay exact.
The whole text of the steps and every command SHALL go into the plan's thread as plain posts in code blocks whose fence is longer than any run of back-ticks in the text; a sentence that holds a command SHALL be shown on the card as a pointer to that post.
The card's own `commands` field SHALL never be filled by the tool: it is what the person's "yes" lets run.
Without a thread no card SHALL be built or asked, and the error says why; a step with nothing to say SHALL have no pointer, and a reminder or a notice about a step SHALL name it once, in backticks, and its `say:` line beside it.
#### Scenario: a step on the agreement card
- **WHEN** a step has a long `do` with a command
- **THEN** the card says the step's name in backticks and its `say:` line, and the thread has the step in full before the card
Test: `tests/test_plan_card_names.py` (Cards)

#### Scenario: the title of an act card names the step
- **WHEN** the card of a person's step or the go card of a Confirm step is built
- **THEN** its title names the step by its code and its `say:` line, e.g. `` `0200-install` — Install the plugin``, and the act's command block is unchanged
Test: `tests/test_plan_card_names.py` Cards.test_the_title_of_an_act_card_fits_with_its_suffix_and_keeps_the_code_and_the_start_of_the_say, Cards.test_the_go_card_says_the_name_once_in_backticks, Cards.test_the_step_card_says_the_name_once_in_backticks; `tests/test_plan_run_marks.py` ConfirmGo.test_the_go_card_title_names_the_step_by_its_code_and_its_say

#### Scenario: a step with fences in its text
- **WHEN** a `do` holds a fenced block and a long command line
- **THEN** the post carries them byte for byte in a longer fence, as a plain post
Test: `tests/test_plan_card_names.py` (Cards)

#### Scenario: a repeated ask
- **WHEN** a card is asked again and the posts of the steps have the same text as the last ones sent into the thread (their hash is in the journal)
- **THEN** the posts are not sent again, the card is; a changed text, or a post the bridge refused, is sent
Test: `tests/test_plan_card_names.py` (Cards)

#### Scenario: a say or a field cut
- **WHEN** a field is cut at the limit inside a pair of back-ticks
- **THEN** it is cut before the opening back-tick, so no back-tick is left unpaired
Test: `tests/test_plan_card_names.py` (Cards)

#### Scenario: no thread
- **WHEN** a card is asked and the plan's thread cannot be made
- **THEN** `ask` says "no chat thread" and sends nothing, and no card has a `commands` field
Test: `tests/test_plan_card_names.py` (Cards)

### Requirement: The playbook is a markdown post before the agreement card, with a link to the commit
Before a card is asked, `aipb playbook ask` SHALL post the playbook into the plan's thread as markdown: the title, the goal, the values of the case, then every step in order with who does it, what it says and does, "done when" and "if not".
The agreement card SHALL shrink to the question, one line that points at the post, and the link; its command block and the press mapping SHALL stay as they were.
A post that does not reach the thread SHALL stop the card from being sent, both in the local and in the shared flow.
A plan too long for one post SHALL go in several posts split at step boundaries and SHALL NEVER be cut: no word of the plan may be left out.
A value the tool treats as a secret by its name SHALL be replaced by `(secret)` in the raw text of the plan before it is escaped, fenced or cut.
A text that markdown would read as formatting SHALL be escaped; an `@` SHALL get a zero-width space; a field of several lines SHALL go in a fenced block as written; one that holds a fence line SHALL go as a quote with every mark escaped.
The post and the card SHALL end with a link to the concept file (`playbook.md`, or `plan.md`) at the last commit that changed it — `https://<host>/<owner>/<repo>/blob/<sha>/<path>` (GitLab: `/-/blob/`), labelled `<file name> at commit <sha>:` — only when the bytes of the file just read are the blob of that commit and every file beside the plan is tracked and unchanged in this repository; otherwise there is no link.
The form of the link SHALL come from the host name (`gitlab` in it) unless `playbook.web_url_style` says; credentials, query, fragment and ssh port SHALL never reach it.
Git SHALL run read-only with a timeout, without the repository's own programs, without `GIT_*` variables and system config; any failure is "no link".
`plan_md.link_lines` SHALL be the one place that lists the lines under a post and a card.

#### Scenario: the playbook post before the card
- **WHEN** `ask` asks for the agreement of a playbook
- **THEN** the markdown post comes before the card, and the card is short and says where the steps are
Test: `tests/test_plan_md.py` (Post, SharedCard)

#### Scenario: a post that does not reach the thread
- **WHEN** the bridge refuses the post, in the local or in the shared flow
- **THEN** no card is sent and nothing is agreed
Test: `tests/test_plan_md.py` (Hostile, SharedCard, Refused)

#### Scenario: a long plan
- **WHEN** a plan does not fit one post
- **THEN** it goes in several posts split at step boundaries, every step is there, and a post that would lose words is refused
Test: `tests/test_plan_md.py` (Post, Whole, Refused)

#### Scenario: a secret and markdown marks
- **WHEN** the plan holds a secret value, an `@`, a fence line or several lines in a field
- **THEN** the secret is `(secret)` before any escape, fence or cut; `@` gets a zero-width space; the fence line goes as a quote and several lines in a fenced block as written
Test: `tests/test_plan_md.py` (Hostile, Mentions, Escape)

#### Scenario: the link at a commit
- **WHEN** `plan.md` is committed with no change and the files beside it are tracked and unchanged
- **THEN** the post and the card end with `<file name> at commit <sha>: https://<host>/<owner>/<repo>/blob/<sha>/<path>`
Test: `tests/test_plan_md.py` (Link, Post, SharedCard)

#### Scenario: no link
- **WHEN** the file differs from its commit, is untracked, has no web remote, or a file beside it is untracked, changed or outside this repository
- **THEN** there is no link, and no secret or password part of the remote reaches the link
Test: `tests/test_plan_md.py` (Link, GitSafety, Hostile)

#### Scenario: the link style
- **WHEN** the host name holds `gitlab`, or `playbook.web_url_style` is set
- **THEN** the link uses `/-/blob/` or `/blob/` as the setting says
Test: `tests/test_plan_md.py` (Link)

#### Scenario: read-only git
- **WHEN** the repository config names a program or a replace ref, or `GIT_*` variables are set
- **THEN** git runs with a timeout, with no replace ref, no program of the repository, and no `GIT_*` variable; any failure gives no link
Test: `tests/test_plan_md.py` (GitSafety)

#### Scenario: one place for the link lines
- **WHEN** the lines under a post or a card are listed
- **THEN** `plan_md.link_lines` is the one place they come from
Test: `tests/test_plan_md.py` (Link); `tools/mutations-playbook-mdcard.json`, `tools/mutations-playbook-links.json`

### Requirement: A card is checked before it is sent and can be shown
`aipb playbook ask` SHALL build the card with the same functions as `aipb playbook show <name> --card [<step>]` and SHALL refuse a card that breaks a rule, naming the step or the field and the rule, before anything is posted.
The rules: a step's name stands once in a field and in backticks; no `…` stands inside a line (only at its end, or at the end of the meaning before ` — who`); no typographic hyphen stands where `--` was; a line of a step is at most 190 characters; the raw first line of a long `do` is not on the card.
`show --card` SHALL print the posts of the thread, the card and the result of the check, exactly what `ask` sends, and exit 1 when the check fails.
The reference plans in `tests/samples/` SHALL have reference cards compared byte for byte.
When ai-most refuses a card before posting because some of its addressees may not press it here, the tool SHALL retry once with only the addressees who may press it (the same card, thread, timeout and wait), naming the dropped addressees on stderr; when none of the asked may press, all may, or the refusal is another, the refusal SHALL stand.
Only addressees are dropped, never added.
#### Scenario: a card that breaks a rule
- **WHEN** a card line carries the raw words of a step
- **THEN** `ask` says "the card is not in form, nothing is sent" with the rule and sends nothing
Test: `tests/test_plan_card_names.py` (Lint)

#### Scenario: show is what is sent
- **WHEN** `show rollout --card` prints a card
- **THEN** `ask rollout` sends the same card
Test: `tests/test_plan_card_names.py` (ShowIsWhatIsSent)

#### Scenario: the reference cards
- **WHEN** the reference plans `rollout` and `cli-probe` are shown with `--card`
- **THEN** the output equals `tests/samples/<name>.card.txt` byte for byte
Test: `tests/test_plan_card_names.py` (ReferenceCards)

#### Scenario: a card's addressees are narrowed to those who may press it
- **WHEN** a card is ordered for two addressees and ai-most refuses it because one of them may not press it here
- **THEN** the card is asked once more with only the one who may press it, the caller gets the answer, and stderr names the dropped addressee
Test: `tests/test_bridge.py` (CardToThoseWhoCanPress.test_a_card_order_is_retried_with_only_those_who_may_press, CardToThoseWhoCanPress.test_a_card_order_with_nobody_or_everyone_allowed_is_not_retried, CardToThoseWhoCanPress.test_another_refusal_of_a_card_order_is_not_retried)

### Requirement: Loops are unrolled before the agreement
A `for <var> in <list>:` body SHALL be copied once per item before `check`, with `${<var>}` replaced; a step `<id>` in it becomes `<id>[<item>]`, each with its own marks and handover.
`after: <id>` of a loop step means all its iterations.
An empty list is a `check` error.

#### Scenario: confirm in a loop
- **WHEN** `step gateway confirm` is inside `for gw in gw-1 gw-2:`
- **THEN** each of `gateway[gw-1]`, `gateway[gw-2]` needs its own go; with `for gw in gw-1 gw-2 confirm:` one go at the first iteration covers both in this run
NEW

#### Scenario: one step per gateway
- **WHEN** `for gw in ${GATEWAYS}:` with `GATEWAYS=gw-1 gw-2` holds `step gateway`
- **THEN** the plan has `gateway[gw-1]` and `gateway[gw-2]`; `accept` (after `gateway`) is ready only when both are ✅
NEW

### Requirement: A condition is decided once by its actor, with a proof
`aipb playbook decide <plan> <if id> yes|no --proof "<…>"` (or, when the `if`'s actor is a person, `/playbook agree <plan> <if id> yes|no` from their own prompt, or in the chat — the waiting session raises `aipb playbook ask <plan> <if id>` and the two buttons of the confirmation are the answer: a pressed ❌ decides `no`, no answer before the timeout decides nothing) SHALL be accepted only from the `if`'s actor, only when its `after` are done, once per agreement; the decision is journaled.
The steps of the branch not taken are marked skipped and count as done for `after` and for the end of the plan; the steps of the branch taken become ready as usual.
An `if` whose condition is not checkable is a `check` error.

#### Scenario: nothing to carry over
- **WHEN** `if carried` (actor ops) is decided `no --proof "test -f … exits 1"`
- **THEN** `carry-opt` is skipped, `switch` (after preflight, carry-opt) becomes ready and ops is told once
NEW

#### Scenario: a second answer
- **WHEN** `decide … carried yes` after it was decided `no`
- **THEN** code 1, "carried was decided no at <time>"
NEW

#### Scenario: a person's condition answered in the chat
- **WHEN** the waiting session raises `aipb playbook ask ship-now carried` and the person presses ❌
- **THEN** `carried` is journaled `decide` `no` with `via: "chat"`, the then-branch is skipped, the otherwise-branch becomes ready, and the ask exits 0 (a press of no is an answer)
NEW

#### Scenario: a person's condition unanswered
- **WHEN** the timeout of that ask passes with no press
- **THEN** nothing is journaled, `carried` stays ⏳, and the ask exits 1
NEW
### Requirement: A loop by a condition runs passes until its answer is no
`while <id>: <condition>` and `do <id>: <condition>` SHALL be a condition step of kind `while` (with `loop`: mode, max and the body steps; the body steps, including ifs and their branches, carry `loop: <condition id>`): its actor answers `decide <id> yes|no --proof "<…>"` (a person's loop condition is answered as an `if` condition is).
`while` waits at its check before each pass; `do` runs its body once first (after the condition's own `after`).
`yes` starts another pass, `no` ends the loop: the steps of the body still waiting are skipped with "the loop ended", and a step outside the loop with `after: <id>` becomes ready.
The steps of the body are the same ids each pass: after the last one is done or skipped the tool returns to the condition with the body marks, fix rounds, holders and decisions cleared; `within` and reminders work per pass.
`max: <N>` is required and is a safety fuse, not an exit: after N passes without `no`, the optional `else` fires (`rollback (…)` — the condition is marked rollback; `stop` — stopped; `run <recovery>` — stopped and the recovery becomes ready, as for a failed step), else the condition is marked `stop` with "max N passes reached: a person decides".
In the plugin a fused loop without `else` puts the run to stand with cause `loop`; ✅ gives N more passes (the condition returns to wait at its check) and ❌ stops the run; in the local `aipb` there is no stand and the stop mark stays for a person to resolve by hand or a new run.
`decide` is accepted only at the check phase of `while` (with its `after` done and its mark wait); a step of the body waits between passes (`waits`), the condition refuses marks other than `decide` (`state`), and a loop inside a loop is refused ("a loop inside a loop is not allowed").
`when:` on the loop header is refused; when inside the body filters its steps and an empty body removes the loop as a whole.
`for` is unchanged.

#### Scenario: a while loop runs two passes and ends by no
- **WHEN** `while 0100-more: `jobs` exits 0` (max 3) is decided yes, its body step 0200-move is done twice, then 0100-more is decided no
- **THEN** the condition has iteration 2, the body step is skipped with "the loop ended", and the step after the loop becomes ready
Test: `tests/test_plan_blocks_run.py` LoopRun.test_while_two_passes_then_no_ends_the_run, LoopRun.test_no_on_the_first_check_skips_the_body_and_finishes; `mattermost-plugin/server/loop_test.go` TestLoopPassesRestartTheActorNoticesAndMaxStandsForAPerson

#### Scenario: do ... while runs its body before the first check
- **WHEN** a `do 0100-more` loop has a step before it named by `after:` and its body step is done without any yes
- **THEN** the body waits for the condition's `after`, runs once, and the condition is checked after the first pass
Test: `tests/test_plan_blocks_run.py` LoopRun.test_do_runs_the_body_once_before_yes_and_after_waits_for_the_condition, LoopRun.test_do_max_one_fuses_after_the_first_pass

#### Scenario: the fuse by max
- **WHEN** a loop reaches `max:` passes without no, with `else rollback`, `else stop`, `else run <recovery>` or with no `else`
- **THEN** the condition takes the else mark (rollback, stop, or stop with the recovery ready) or `stop` with "max N passes reached: a person decides"; in the plugin this last one stands the run with cause `loop`
Test: `tests/test_plan_blocks_run.py` LoopRun.test_max_without_else_stops_and_waits_for_a_person, LoopRun.test_max_with_else_forms; `tests/test_vectors.py` RunFold; `mattermost-plugin/server/loop_test.go` TestLoopPassesRestartTheActorNoticesAndMaxStandsForAPerson

#### Scenario: a step of the body waits outside its pass
- **WHEN** a mark of a body step is asked at the check or after the loop ended, or `decide` is asked during the body
- **THEN** the step is refused with `waits` and the condition with `state`, naming the loop phase
Test: `tests/test_vectors.py` MarkGuard; `tests/test_plan_blocks_run.py` LoopRun.test_decide_outside_the_check_is_refused; `tests/test_plan_guard_cli.py` GuardThroughTheCli

#### Scenario: nesting and header fields are refused
- **WHEN** a loop is written inside another loop, a loop header carries `when:`, `confirm`, `do`, `require` or `ensure`, or its `max:` is missing or not a positive number
- **THEN** parsing refuses it with the grammar error; `else fix N` is refused too
Test: `tests/test_plan_blocks.py` WhileLoops; `tests/test_vectors.py` PlanParse (`blocks-while-*`); `mattermost-plugin/server/plan_parse_test.go`

### Requirement: A failure may run a recovery step
`else run <recovery id>` SHALL, when its step fails, make that recovery step ready and hand it to its actor; a recovery step is never ready otherwise and is not needed for the end of the plan.
When a recovery step is done the plan is stopped (rolled back) and the curator, else the person, is told.
`check` refuses `run` to an id that is not a recovery, and after a `noreturn <step>` marker refuses `else rollback` on the steps that follow it.

#### Scenario: switch fails
- **WHEN** `switch` (else run switch-back) is failed with `--why "check red"`
- **THEN** `switch-back` is ready for its actor; when it is ✅ the plan is ⛔ "rolled back by switch-back: check red"
NEW

### Requirement: A concept and the values of a case
`aipb playbook new <name> --concept <path> --values <path>` SHALL record the two paths (not copies).
The plan is the concept with `${NAME}` replaced by the values (`NAME=value` lines, `#` comments); `$${…}` is a literal.
`check` SHALL refuse an unexpanded `${…}`, a value the concept does not use, a malformed values line and a missing file.
`show` SHALL print the expanded plan — the real names and addresses — while the plan is not agreed (and always with `--full`), then each source path with its sha256; a running plan shows the marks.

#### Scenario: a typo in the values
- **WHEN** the values say `NEW_IPP=203.0.113.5` and the concept uses `${NEW_IP}`
- **THEN** `check` says "unexpanded ${NEW_IP}" and "value NEW_IPP is not used by the concept", code 1
NEW

### Requirement: A moved plan is found again
A registration (`source.json`) SHALL store a path that lies under the setting `playbook.root` relative to it and any other path absolute, and SHALL resolve a relative path through the setting at every read; one change of the setting then moves every playbook whose files are under it, and a registration with absolute paths SHALL keep working unchanged.
The setting SHALL be read from the user's config file only, as an absolute path (`~` and `{data}` expand; `{project}`, a relative value and a value of a project file are not a root), so that every session and the timer pass resolve a registration alike.
A relative path with no usable root SHALL be refused with a message naming `playbook.root`, never read as "no playbook".
`aipb playbook relocate <name> (--run <dir> | --concept <file> --values <file>) [--dry-run]` SHALL re-point the registration of a playbook that is read from files, and change nothing else but a carry-over record in the journal (none when the digest is the agreed one): the marks, the agreement's person and way, and the shared flag stay, and `source.json` is written atomically.
It SHALL accept the new files only when what the person agreed is unchanged: the files give the agreed digest (only `source.json` changes, the journal is untouched), or the digest differs ONLY by the repository-relative path labels of the files in it and by the `# concept:` line of `values.env` — every other byte of every agreed file, the expanded plan text included, being the agreed one.
In that second case it SHALL append, for the last record of each agreed part, a copy of that approve record at the new digest (same person, way and approvers) carrying `carried` — the old digest, the new digest, the old and new path of each moved file, whether the concept line changed, and who carried it — so the agreement stands on the new digest and the marks follow; and for a shared playbook, whose agreement is the server's, it SHALL append no such record and SHALL say that nothing was carried, that the server still holds the old version, and that `share` must run again and a person must agree the new version.
A playbook with no agreement yet needs the same expanded plan text when its old files can still be read; when they are gone the new files are taken, with a plain line saying the text could not be compared and nothing is agreed.
Only the `# concept:` line itself SHALL be left out of the comparison: a blank line after it is a changed byte.
Anything else that differs SHALL be refused naming the file, with nothing changed.
A playbook that is only a `plan.md` SHALL be refused as not file-sourced; `--dry-run` SHALL print the verdict and the change and write nothing.
A path given again under the root converts an absolute registration to the relative form by the same rules.

#### Scenario: the folder moves with the same files
- **WHEN** the files of agreed playbook `move-a` stand at another place with the same bytes and `relocate move-a --run <new dir>` is run
- **THEN** `show move-a` reads them there, the agreement stands, and the journal is byte for byte as it was

#### Scenario: the plans moved inside one repository
- **WHEN** an agreed, started playbook's concept and case moved to another folder of the same repository and the `# concept:` line of `values.env` names the new place
- **THEN** `relocate` re-points it, appends an approve record with `carried` (old digest, new digest, old and new paths, who), the agreement is current, and the started step is still started

#### Scenario: a moved file is also edited
- **WHEN** after such a move one value byte of `values.env`, or a byte of the concept, differs from what was agreed
- **THEN** `relocate` refuses naming `values` (or `concept`) and the journal and `source.json` are as they were; with `--dry-run` nothing is written either way

#### Scenario: a file at the new place is not the agreed one
- **WHEN** `values.env` at the new place differs from the agreed bytes
- **THEN** `relocate` refuses with "nothing changed" and names `values`, and `source.json` is as it was

#### Scenario: one setting moves the folder
- **WHEN** `playbook.root` is the folder that holds a case, `new --run` stores the case relative, the folder is moved, and the setting is changed to the new place
- **THEN** the playbook reads the case at the new place with no change to its registration; with the setting empty `check` says `playbook.root` is not set
Test: `tests/test_plan_relocate.py`

### Requirement: A step may be chosen by the values of a case
A `step` or `recovery` block MAY carry `when: <condition>` with terms `NAME=value` or `NAME in (a, b, c)` joined by `and` (the keyword lower case), naming a value of the case literally — no placeholder `${…}`, no `!`, `not` or `or`; an `if` and a `for` SHALL NOT carry `when:`.
The condition SHALL be evaluated from the values when the case is expanded: a step whose condition is false is removed whole from the plan text that is agreed, posted, rendered and executed, and a kept step SHALL carry no `when:` line.
A skipped step's id SHALL stay reserved (no renumbering), an `after:` reference to a skipped step SHALL be replaced by that step's own `after:` list transitively (so the order through it holds), and a skipped step's `not-before:`/`not-after:` window SHALL NOT apply; a `for` whose body is all skipped SHALL be dropped, and an `if` whose branches are all skipped SHALL be dropped whole with its `after:` passed through the same way.
A kept step whose `else run` names a skipped recovery, and a `noreturn` of a skipped step, SHALL be refused; a case where every step is skipped SHALL be refused with "every step is skipped by the values" and the filtered text returned; a recovery used by an optional step needs the same `when:` as that step or `check` refuses it as never run.
A `when:` naming a value not in `values.env` SHALL be a `check` error naming the value and the line, a malformed condition SHALL be refused with its line, and a `when:` in a plain plan with no values SHALL be refused by `check`, by `share` and by the plugin (any plan whose parsed step still carries `when:`).
A `when:` field found only after the values were substituted (a placeholder in the step header, or a value in the condition) SHALL be refused, never evaluated; a value in `values.env` holding a control character or line separator (`Cc`/`Zl`/`Zp`) SHALL be refused for every case.
In a concept with `autorun:` a `when:` name SHALL be bounded by the same `autorun values:` as the value, and under an `autorun values:` (or `Bounds:`) line a literal SHALL lie inside the bound of its name — a literal outside the bound SHALL be a `check` error.
The autorun skeleton comparison SHALL allow a `when:` step to disappear whole (and an `if` whose branches are all such steps), SHALL expect the transitive `after:` replacement for an absent step, SHALL refuse any other missing or changed step, and SHALL refuse a value changing who, num, kind, after, within, confirm or else of a kept step.
The tool and the plugin SHALL read and evaluate `when:` alike (shared vectors and the mutation list `tools/mutations-playbook-when.json`). Test: `tests/test_plan_when.py`, `tests/test_vectors.py` (Assemble, ExpandedText, PlanParse), `mattermost-plugin/server/plan_when_test.go`

#### Scenario: a step is kept and its branch is not
- **WHEN** a step carries `when: ROLL_MAIN=yes` and `when: TIER in (main, staging)` and a case has `ROLL_MAIN=no`, `TIER=main`
- **THEN** the first step is gone from the agreed, posted and rendered text, the second is there without its `when:` line, and its `after:` no longer names the skipped step
Test: `tests/test_plan_when.py` (FilteredText, CaseFlow)

#### Scenario: a bad condition is refused with the line
- **WHEN** a `when:` names a value missing from `values.env`, holds `${…}`, or is malformed
- **THEN** `check` and `render` name the value and the line, code 1
Test: `tests/test_plan_when.py` (Condition, CaseFlow)

#### Scenario: every step skipped
- **WHEN** the values make every step's condition false
- **THEN** `new --run`, `check` and `render` refuse with "every step is skipped by the values"
Test: `tests/test_plan_when.py` (FilteredText, CaseFlow)

#### Scenario: autorun bounds and the skeleton
- **WHEN** a value lies outside its `autorun values:` bound, or would change the structure of a kept step of an autorun concept
- **THEN** the run is refused; a `when:` step may disappear whole and the skeleton allows it
Test: `tests/test_plan_when.py` (AutorunWhen), `tests/test_vectors.py` (Assemble, PlanParse)

### Requirement: A run folder is agreed with its README
`aipb playbook new [<name>] --run <dir>` and `aipb playbook render --run <dir>` SHALL read a run folder: `<dir>/values.env` (with the `# concept: <path>` line naming its concept) and `<dir>/README.md` (why, the person's decisions, the window, links).
The plan's name defaults to the folder's name without a `YYYYMMDD-HHMM_` prefix.
The agreement is the digest of the three files in the order concept, values, readme, with their paths, plus the include entries after them (a pair without a README and without includes digests as before); an edit of the README withdraws the agreement and `show` names it; `result.md`, written after the work, is not part of it.
`show` and `render` print the README above the expanded plan and the paths of all agreed files with their sha256 below.
`check` refuses a case without `values.env`, without the concept line, or without `README.md`.

#### Scenario: the window moves in the README
- **WHEN** case `runs/20261130-1900_app-to-b` is agreed and its README's window is edited
- **THEN** `show app-to-b` prints "not agreed: readme …/README.md changed after the agreement of <time>"
Test: `tests/test_plan_blocks_run.py` (Case)

### Requirement: A concept may include shared fragments
A concept SHALL be allowed directive lines `# include: <path>`: the text of that file is spliced in at the place of the directive, before the values of the case are substituted, so a fragment is parameterized by `${NAME}` of the case and names used only by fragments do not count as unused values.
Path resolution SHALL be the one of `# concept:` — relative to the root of the git repository of the file that carries the directive, else to its directory, and without git to the working directory.
An `# include:` inside an included file SHALL be a `check` problem (depth is 1, so cycles are impossible by construction).
A missing included file SHALL make `check` refuse the plan and `show` print it as MISSING.
The included files SHALL join the agreement as `include` entries after concept, values and README, in the order the directives appear, and an edit of a fragment SHALL withdraw the agreement of every case whose concept includes it.
Because the directive line starts with `#`, a plugin version without includes (and a plan read as plain text) ignores it as a comment — the agreed text stays valid, only without the fragment.

#### Scenario: a fragment of shared access checks
- **WHEN** concept `app-move.md` has `# include: work-plans/preflight-access.md` inside its ```playbook fence
- **THEN** `show app-to-b` prints the fragment's steps in place, its `${OLD}`/`${NEW}` of the case, and the file table lists `include|work-plans/preflight-access.md` with its sha256
NEW

#### Scenario: a fragment includes another
- **WHEN** `preflight-access.md` itself has an `# include:` line
- **THEN** `check` refuses: "include … itself includes … — depth is 1"
NEW

#### Scenario: a plan without includes digests as before
- **WHEN** a concept without any `# include:` line is expanded for a case
- **THEN** its digest is the same string as before includes existed (a pinned reference)
Test: `tests/test_plan_blocks_run.py` (Include)

### Requirement: Actors are shown by the chat login of their bot
A post of the playbook that a person reads in the chat and names an actor — the markdown post of the plan (who of each step), the head of the plan's thread, a stop or overdue notice, a reminder, the curator's lines "step … done by …", and the plugin's own posts ("ready now", "still waits for", a ping, the announcement of a started run) — SHALL show each actor as `@<login>` of its bot; an actor that is neither a bot nor a person SHALL show as its name followed by "(no bot)" (the curator's line leaves such a name as written, with no note).
Where `aipb` cannot read the registry it SHALL show the names as written, with no note.
The order SHALL be the same on both sides: a name that is exactly an active bot's login (`aipb`: a login of the registry; the plugin: an active bot account), else the role of a bot (`aipb`: a file of the registry; the plugin: the single active bot whose login is `<prefix>-<name>` with no `-` in the prefix), else a person (`aipb`: a name of `playbook.people`; the plugin: an active person account) as written, with no mention and no note, else "(no bot)".
When a role has two bots in the chat (`alice-deployer` and `deployer`) both sides SHALL show the bare role's bot, `@deployer`: `aipb` asks the chat for the exact name first and the owner's `<owner>-<role>` second.
`aipb` SHALL ask the chat whether a candidate login is a bot (`aimost who <login>`, as the role the tool posts as, so the timer pass asks too): a row counts only in the shape of a bot's row, so a person whose name or nickname says `[bot]` is not one; a candidate the chat does not know SHALL NOT be mentioned, and a chat that did not answer SHALL leave the plain name, with no "(no bot)".
The match SHALL be case-sensitive and the names stripped of ASCII white space once.
What stays different: `aipb` cannot know the person accounts of the server, and it uses only the prefix of this machine's own connection (a bot of another owner is not guessed).
The shown form SHALL be for display only: the plan, its digest, the agreed text, the agreement card, the journal, and the hash of the posted plan (a repeated ask does not post again because a bot appeared) keep the names as written; the shown login is the account that may mark the step (the next requirement).
`aipb` SHALL take the logins from the names of the files of the default connection's `bots/` directory of ai-most and the connection's `OWNER` (login `<owner>-<role>`, a role already starting with `<owner>-` not prefixed twice); no other key of the connection is used and no token file is opened.
A real mention SHALL come only from a name that matches a bot as above; every other name SHALL be shown with its at-signs defused by the function that shows it (the markdown post also escapes markdown, and the plugin does so for a name with no bot), so a plan's name can mention no one else, and a name that fits two bots SHALL mention neither.

#### Scenario: a role is its bot
- **WHEN** a step's who is `devops-2` and the owner of the connection is `alice` with a bot of that role
- **THEN** the markdown post shows `@alice-devops-2` after the step name

#### Scenario: no bot
- **WHEN** a step's who is `tool-x`, which has no bot
- **THEN** the post shows `tool-x (no bot)`

#### Scenario: a hostile name
- **WHEN** a step's who is `devops @mallory`
- **THEN** no post (markdown post, thread head, stop, overdue, reminder) mentions `@mallory`: the at-sign has its zero-width space and the name carries "(no bot)"

#### Scenario: the plugin finds the bot of a role, and only of that role
- **WHEN** a step's who is `builder`, no account has that name, and exactly one bot is called `zed-builder`
- **THEN** the "ready now" post names `@zed-builder`; with two such bots it names neither, and the bot `zed-alice-builder` is never the bot of `builder`

#### Scenario: a person
- **WHEN** a step's who is a person's account
- **THEN** the plugin shows it as written, and so does `aipb` for a name of `playbook.people`

#### Scenario: the digest is unchanged
- **WHEN** the plan is posted with the bots shown
- **THEN** the plan's steps hold the names as written, the digest is the same, and the hash that decides whether the posts are sent again is the same with or without bots
Test: `tests/test_plan_actor_names.py`, `tests/test_plan_handover.py`, `tests/test_plan_md.py` (the repeated ask); `mattermost-plugin/server/actors_test.go`

### Requirement: The performer of a name is the account the post shows
The plugin SHALL resolve a name of a step's `who:` or an autorun's `by:` once and in the order of the display (one `@` in front is the login's own; the match is byte-exact): the active account of exactly that name, else the single active bot whose login is `<prefix>-<name>` with no `-` in the prefix; with several such bots, none.
That account SHALL be the performer of the step and the bot that may ask for the run, and the login the posts show SHALL be that account.
Where the playbook has an owner, only the bots of the owner (the account that owns the name of the playbook, and the bots she owns: the rule of `mayPublish`) SHALL count as the bot of a role: a bot of the same role that another owner holds SHALL neither take the step nor block it, an exact account that is a bot of another owner SHALL not be a performer, and a person who is not the owner SHALL not take the step of a role of which the owner has a bot.
A lookup that failed SHALL leave the name unresolved (the mark is refused as busy, the autorun does not match).
The match SHALL be case-sensitive, so a name written in capitals matches no account.
A playbook read from git has no owner who is a person, and its names count all bots.
The command a post gives to start a step SHALL be `aipb playbook start <run-id> <step>` for a run the plugin made and `aipb playbook start <playbook> <step>` for a run the tool began and the plugin adopted.

#### Scenario: the owner's bot of a role marks
- **WHEN** a playbook of alice names `devops` and alice owns the bot `alice-devops`
- **THEN** that bot may start, finish, fail, take and stop the step, and so may alice as its owner

#### Scenario: a bot of another owner is no performer
- **WHEN** the same playbook is read and sam owns the bot `sam-devops`
- **THEN** that bot and sam are refused the step; and when `alice-devops` exists too it still marks (it is not blocked), and a bot made after the agreement takes nothing

#### Scenario: two bots of the owner's role fit nobody
- **WHEN** alice owns `alice-devops` and `ci-devops`
- **THEN** neither marks the step of `devops`; a deactivated bot does not count and does not block

#### Scenario: a name taken by another account
- **WHEN** a bot of sam, or a person who is not the owner, is named exactly `devops` and alice owns `alice-devops`
- **THEN** that account does not take the step of the role, and the post shows `@alice-devops`

#### Scenario: an autorun by role
- **WHEN** an autorun block lists `builder` and sam's `sam-builder` asks for a run of alice's playbook
- **THEN** it is refused, and alice's `alice-builder` is not blocked by it

#### Scenario: an adopted run's hint
- **WHEN** the plugin posts what is ready for a run the tool began locally (an id of sixteen hex digits)
- **THEN** the command given names the playbook, not the local id
Test: `mattermost-plugin/server/actors_owner_test.go`, `actors_test.go`, `trigger_role_test.go`

### Requirement: A run the plugin made is marked by its id
An actor SHALL mark the steps of a run the plugin made (a request of `aipb playbook new --run`) with `aipb playbook start|done|fail|take|stop|decide <run-id> <step>`, where the run id is exactly `run-` and twelve hex digits (the plugin's own ids; a local playbook of that exact shape cannot be made, and a name such as `run-2026` or `run-cafe` is a local playbook), without any local playbook; `aipb playbook show <run-id>` SHALL read the run (steps, marks, who, phase, link) and write nothing.
The client SHALL read the run from the plugin, refuse locally a run that is neither running nor stood (a run that stood takes any mark and goes back to its state, as on the plugin), a step that is not the caller's (the caller is the role it runs under, its session name and the login of its bot, `<owner>-<role>`; the refusal names the step's actor, the caller and its bot) and a mark the step's state does not take, ask for a proof (`done`, `decide`), a reason (`fail`, `take`, `stop`) or the answer (`decide`), send the mark to the plugin's marks route, and print the plugin's refusal verbatim or the next step and who holds it.
Nothing local SHALL decide agreement for such a run and nothing SHALL be written to this machine.
A local playbook's commands are unchanged, and `new --run` of a requested run SHALL print the command to mark with.

#### Scenario: an actor starts the current step of a requested run
- **WHEN** the run is running and the caller is the `who` of step 1, which waits
- **THEN** one mark `start` goes to the plugin, no local state is made, and the answer names the next step

#### Scenario: the caller is not the step's actor
- **WHEN** the step's `who` is another role
- **THEN** the command refuses with exit 1 and the plugin is not asked to mark

#### Scenario: the run is not running
- **WHEN** the run is `requested`, `done`, `stopped` or `failed` (a state the plugin reports)
- **THEN** the command refuses and names the state

#### Scenario: a run that stood is marked
- **WHEN** the run is `stood` and the caller is the actor of the step
- **THEN** the mark goes to the plugin, which returns the run to its state

#### Scenario: a name shaped like a run id
- **WHEN** `new` is given a name that is `run-` and exactly twelve hex digits
- **THEN** it refuses with exit 2 and says why; `run-2026` and `run-cafe` are made and behave as any local playbook

#### Scenario: no proof
- **WHEN** `done` has no `--proof`
- **THEN** exit 2 and nothing is sent

#### Scenario: the plugin refuses
- **WHEN** the plugin answers a mark with an error
- **THEN** the command prints its words and exits 1
Test: `tests/test_plan_run_marks.py`

### Requirement: A run of a shared playbook is asked for with values given on the line
`aipb playbook run <playbook> [NAME=value …] [--values-json <file>|-] --thread <id|link> [--json]` asks the plugin for a run of a shared playbook with no run folder in a repository.
`--thread` is required: the id of the post the thread starts at, or the chat's link to that post (its id is taken from the link); without it the command is a usage error before any request.
`aipb playbook new --run <dir>` of a shared concept takes the same `--thread` and requires it; a run of a playbook that was not shared is local and needs no thread.
The values come from the JSON object and the arguments, an argument wins; they are checked here as `case` checks them, and a value of a secret name is refused.
The plugin decides who may ask, the bounds and the limit; its refusal is printed as it said it.
Nothing is written here.

#### Scenario: values from arguments and JSON
- **WHEN** a value is given both in the JSON and as an argument
- **THEN** the plugin is asked with the argument's value and the thread, and the run, its link and "mark with: aipb playbook start <run-id> <step>" are printed

#### Scenario: a link to the post
- **WHEN** `--thread` is a link to the post in the chat, such as `<site>/<team>/pl/<post-id>`
- **THEN** the plugin is asked with `<post-id>` as the thread

#### Scenario: no thread
- **WHEN** a shared playbook's run is asked for without `--thread`, or with text that is neither a post id nor a link to a post
- **THEN** the command refuses with exit 2 and the plugin is not asked

#### Scenario: a playbook that was not shared
- **WHEN** the playbook was never shared from here
- **THEN** the command refuses with exit 1 and the plugin is not asked

#### Scenario: a secret or a bad value
- **WHEN** a value has a secret name, a line break or a name outside the alphabet
- **THEN** the command refuses with exit 1 and the plugin is not asked

#### Scenario: the plugin refuses
- **WHEN** the plugin answers with an error
- **THEN** the command prints its words and exits 1
Test: `tests/test_plan_run_request.py`, `tests/test_plan_request.py`; `tools/mutations-playbook-run-request.json`, `tools/mutations-playbook-plugin-run.json`

### Requirement: A run belongs to the thread its starter names
Every new run SHALL belong to a thread the run's starter names: the starter opens the thread and passes the id of its post (or a reply in it); the plugin and the bot SHALL never open a thread for a run by themselves, and without a thread no run is made.
`POST /api/v1/playbooks/{name}/runs` SHALL take `thread` as a required field for every trigger (`button` and `autorun`), and refuse a missing, empty or malformed thread with 400, a post that is not in the chat with 404, and a reply post whose root is missing or in another channel with 409; a reply post names its root, which is stored as the run's thread.
The plugin SHALL check that its own bot may post in the thread's channel (the bot is a member) and refuse otherwise with 409 and the reason; the run's channel SHALL be the channel of the post the starter named.
The `▶ Run … asked for by …` line, the go card, the reminders, the notices to the next actor, a refusal and a stop SHALL be posted into that thread as replies (with the starter's thread as their root); no new root post SHALL be made.
The plugin setting `RunChannel` SHALL NOT be needed for a new run; old runs SHALL keep the thread and the channel they have (no migration, no backfill, no reposting).
On a playbook's page, the Start form SHALL have a required Thread field (a post id or the link to it); an empty or invalid field SHALL send nothing and say why.

#### Scenario: no thread, an unknown post, a bad id
- **WHEN** a request has no thread, a thread of control characters or other non-id text, or a post that is not in the chat
- **THEN** it is refused (400, 400, 404) with the reason, and no run, card or post is made

#### Scenario: a reply post names its root
- **WHEN** the starter names a reply post in a thread
- **THEN** the run stores the root post as its thread and the post's channel as its channel, and the `▶ Run` line and go card are replies in that root's thread

#### Scenario: the channel comes from the post
- **WHEN** a thread post is in a channel other than the old `RunChannel`, the bot is a member there, and `RunChannel` is not set
- **THEN** the run is made, its channel is that channel, and its posts go there

#### Scenario: the bot is not a member, or the root is in another channel
- **WHEN** the bot is not a member of the thread's channel, the root of a reply post is in another channel, or the channel is not found
- **THEN** the request is refused with 409 and the reason, and no run, card or post is made

#### Scenario: the plugin opens no thread
- **WHEN** a run is requested with a valid thread
- **THEN** the only new post is the `▶ Run` line as a reply in that thread, and no root post is made by the plugin

#### Scenario: the Start form needs a thread
- **WHEN** a person presses Start with an empty or invalid Thread field
- **THEN** nothing is sent and the page shows why; a post id or a link to the post sends that id as `thread`, and the server's refusal is shown
Test: `mattermost-plugin/server/trigger_test.go` (TestRequestNeedsAThread, TestRequestTheThreadIsAPostOfTheChatWithNoBadCharacters, TestRequestAReplyPostNamesItsThreadRootAndTheRunLineIsAReplyThere, TestRequestTheThreadsChannelComesFromThePostNotRunChannel, TestRequestTheBotMustBeAMemberOfTheThreadsChannelAndTheRootInIt, TestRequestThePluginNeverOpensAThreadItself); `mattermost-plugin/webapp-test/main.test.js` (threadIdOf; the run form sends the values and the thread); `tests/test_plan_run_request.py`, `tests/test_plan_request.py`; `tools/go-mutations-plugin.json`, `tools/js-mutations-plugin.json`, `tools/mutations-playbook-run-request.json`, `tools/mutations-playbook-plugin-run.json`

### Requirement: A playbook starts with `# Playbook:` and holds its steps in a `playbook` block
A playbook file SHALL start with `# Playbook: <title>` and hold its steps in a fenced ```` ```playbook ```` block; the template of `new`, the examples and every message and refusal text use only that form ("no title: the first heading must be '# Playbook: <title>'").
The pre-D45 title line and fence SHALL still be read, in `aipb` and in the plugin, everywhere the new ones are and with the same result (parse, the concept test, an `autorun:` block outside the fence, a value in the title, the assembly), so that a stored version keeps parsing; they are not documented.
A file with two title lines of one form takes the first; with both forms it is refused.
`check` and `share` SHALL print a warning, not an error, for a file whose title line is the pre-D45 one: rename it, a new version (the title text is part of the agreed content).

#### Scenario: either form
- **WHEN** the same playbook is written with the two title lines and with the two block names
- **THEN** all four read to the same playbook, and the tool and the plugin agree (`tests/vectors/plan-parse.json`, `tests/vectors/concept-names.json`)

#### Scenario: a mixed text
- **WHEN** a text holds both title lines, or both a `playbook` and a `plan` block
- **THEN** it is refused in the tool and in the plugin (a stored text of that shape cannot run); a human `playbook.md` that starts with `# Playbook:` beside a `plan.md` is a conflict

#### Scenario: no title
- **WHEN** a file has no title line of either form
- **THEN** `check` says "no title: the first heading must be '# Playbook: <title>'"

#### Scenario: the old title line
- **WHEN** `check` or `share` meets a concept whose first title line is the pre-D45 one
- **THEN** it prints a warning that names `# Playbook:` and goes on
Test: `tests/test_plan_title.py`; `tests/test_plan_share.py`; `mattermost-plugin/server/plan_parse_test.go` (TestPlaybookTitleAndBlockFormsAreAllRead)

### Requirement: A person reads only "playbook" and "run"
Every text a person reads — a card, a chat post, a message and the help of the CLI, the pages and the settings of the plugin, the README — SHALL name the agreed template "playbook" and one execution of it "run", and no other word: not "plan", not "case", not the Russian «плейбук», «план», «случай», «дело».
In a Russian sentence the word stays the Latin "playbook".
What stays is the file format and the spellings kept for old callers: the file names `playbook.md` and `plan.md`, the `case` subcommand, `--case`, and the `work-plans` folder.
The pre-D45 `# Plan:` title line and `plan` fence stand in a scanned text only after the word "old".
The guard is `tools/terms_guard.py`, run by `tests/test_terms.py`: it scans the phrases of `lang.py`, the strings of the CLI and its help, the strings of the plugin's Go and page code, `plugin.json` files, the README, the skill and the glossary, and fails with file and line.

#### Scenario: a visible string says plan
- **WHEN** a string of the scanned sources says "plan", "case" or one of the Russian words
- **THEN** `tests/test_terms.py` fails with the file, the line and the word

#### Scenario: the format and the old spelling
- **WHEN** a string names `plan.md`, `--case` or the `case` subcommand
- **THEN** the guard lets it stand
Test: `tests/test_terms.py`; `tools/mutations-playbook-terms.json`

### Requirement: A run folder is named with `--run`, and `--case` still works
Every place that takes a run folder (`new`, `render`, `relocate`) SHALL accept `--run <dir>`, and `--case <dir>` as its old spelling; the help and the messages say `--run`, and the `case` subcommand's help says "run folder".
The JSON the tool prints does not change.

#### Scenario: either flag
- **WHEN** `new --run <dir>` and `new --case <dir>` are run on the same folder
- **THEN** both make the same playbook, and no message names `--case`
Test: `tests/test_plan_concept_names.py` (RunFlag)

### Requirement: The concept file is playbook.md, and plan.md is still accepted
A concept in its own folder SHALL be named `playbook.md` or, as the old name, `plan.md`; both own their folder the same way (the files beside it are agreed, `runs/` and `result.md` are not), in `aipb` and in the plugin's import from git.
Only a file that is a playbook counts as a concept: it has a `# Playbook: <title>` line or a `playbook` block (the pre-D45 forms count too; a symlink or a file that cannot be read counts too).
A `playbook.md` that is none is an ordinary document: the import, `concepts` and `check` leave it out without a word, it is no clash, and beside a concept it is agreed as any other file of the folder.
A folder in which both `playbook.md` and `plan.md` are playbooks SHALL be refused with "holds both playbook.md and plan.md — keep one": by `check`, `new` and `share` of the tool, by `concepts` (which lists the folder with that line instead of leaving it out) and by the import of the plugin; neither file is taken.
Names SHALL be compared exactly as written, so a file system that ignores case makes no clash of `Playbook.md`; the tool and the plugin SHALL decide alike (`tests/vectors/concept-names.json`).
A registered playbook SHALL keep the name it was registered with (`source.json`, or the record of its standing agreement); the name of a concept SHALL NOT be derived again from its path while a registration of that concept exists.
The same bytes under either name in a fresh folder SHALL agree to the same text digest.
A commit that renames the file is a new version, as for any file: the person agrees again, or `relocate` carries a local registration.
The link under a post and a card is labelled with the real file name.

#### Scenario: either name
- **WHEN** a folder holds a concept named `playbook.md`, or one named `plan.md`, with a script beside it
- **THEN** the script is agreed as `concept-file:<path>` under either name, and the concept is found by `concepts`

#### Scenario: both names
- **WHEN** a folder holds two playbooks, `playbook.md` and `plan.md`
- **THEN** it is refused with the message, once, and nothing of it is taken

#### Scenario: an ordinary document
- **WHEN** a folder with a concept `plan.md` holds a `playbook.md` that has no playbook title and no plan block
- **THEN** there is no clash and no message, `plan.md` is the concept, and `playbook.md` is a file beside it

#### Scenario: a rename
- **WHEN** a commit only renames `plan.md` to `playbook.md`
- **THEN** it is version 2, the agreement of version 1 stays the record of version 1, and the person agrees again

#### Scenario: a registration made before
- **WHEN** a playbook was registered with the concept `x/playbook.md` under another name and shared
- **THEN** that name is still the playbook's name
Test: `tests/test_plan_concept_names.py` (ConceptNames, Vectors, OrdinaryPlaybookMd, RegisteredNames, TheClashMessage); `mattermost-plugin/server/gitimport_test.go`; `tools/mutations-playbook-terms.json`, `tools/go-mutations-plugin.json`

### Requirement: The Runs list is flat, like GitLab's list of pipelines, and groups by playbook only on request
The plugin's Runs tab SHALL list the runs as a table, one row for each run, newest first by default (the page asks for a pure order of time unless a sort is chosen): the status (a glyph and a word) with the duration and how long ago the run last moved; the run's title with chips (the step in hand, the version, who has it); who started it; a strip with one segment for each step, shaped and written by its state; and a cell kept for a person's actions, empty for now.
A run that is over SHALL be drawn quieter, not folded away.
Grouping by playbook SHALL exist only for `?group=playbook` and never on a playbook's own page.
The top of the tab SHALL be two rows: the tabs (waiting for me first, and marked when something waits and it is not the open tab; all, active, waiting for anyone, finished), which carry their counts that come with the list in one answer under the same filters as the table, and the one bar of the filters as tokens with the button "Group by playbook"; there is no heading over the table.
The order is a click on a head of the table (the status with the marks of duration and last activity, the playbook, the start; a second click turns it round); every choice stays in the address (`rsort`, `order`).
The list answer of a run SHALL carry its strip as ids and states only, and the strip SHALL be computed from the run's events on each answer, so a kept fold never gives a stale one.

#### Scenario: a plain address
- **WHEN** the Runs tab is opened with no query
- **THEN** the runs are one table in the order the server sent them, with no heading for a playbook and no fold

#### Scenario: the group switch
- **WHEN** the address has `group=playbook`
- **THEN** the same rows are under one heading for each playbook, and a playbook's own page ignores it

#### Scenario: the counts
- **WHEN** the address filters by playbook or by who started
- **THEN** every tab's number is the number of runs that tab would list under those filters

#### Scenario: the strip
- **WHEN** a run has a step done, a step in hand and a step that comes later
- **THEN** its row has three segments whose labels say "step <id>: done", "running" or "waiting", and "pending"

#### Scenario: the order is a click
- **WHEN** the head of the Status column is clicked, and again
- **THEN** the address carries `rsort=status`, then `rsort=status&order=desc`, and the head says which way it is sorted
Test: `mattermost-plugin/webapp-test/main.test.js` (the top of the runs is two rows with no heading; a click on a head of the table sorts by it; the tab of what waits for the viewer is first; the runs panel has the tabs with their counts); `mattermost-plugin/server/runs_strip_test.go` (the strip, a cancelled run, the counts); `tools/js-mutations-plugin.json`, `tools/go-mutations-plugin.json`

### Requirement: A run's page is a pipeline of jobs with the log of one, and decides nothing
On top of the chain, a run that is not finished SHALL show two labelled blocks, each only when it has content: "Step in hand" with the step's id and its short line — its `say` when the plan gives one, else the first line of its `do` — and "Waiting for" with who is needed now and for how long: a role as `<name> (role)` waiting, a person's own step as `<name> (person)` waiting, or an approver with what is asked of them (the words of the card); a step held by a session SHALL show the block titled "Working" with `session <name>` working.
A finished run SHALL show neither block, and a run with no step in hand SHALL show no "Step in hand"; a `queued` run has no step in hand and no actor, so it SHALL show neither block (its place in the queue is the queue line).
The run detail (`GET /api/v1/runs/<id>`) SHALL carry the step in hand's `say` as `current_say` (absent when the step has none), and `current_who_kind` = `person` when the step in hand's `who` resolves to a person account by the mark check's lookup (a non-bot account; absent for a role, an unknown actor or a failed lookup); the step state SHALL carry `say` for every step that has one.
A run's page SHALL show its steps as a left-to-right chain of boxes (the state word, the step id, its text, who and how long), each box a link that puts `?step=<id>` in the address and the chosen one marked by `aria-current`; no edge is made up.
Below it the page SHALL show the step in view as a log: who, by whom and when, the proof or reason in monospace with its lines kept and a copy, and the journal lines of that step, the newest last.
With no step in the address the step in view is the step in hand, else the first that failed, else the last (the first, for a run that has not begun).
All events SHALL be folded below.
There SHALL be one bar of tabs on every page, and no button that agrees, starts, stops, cancels or confirms.

#### Scenario: the step in view
- **WHEN** a run has no `step` in its address and a failed step
- **THEN** the log is of the first failed step

#### Scenario: the blocks on top
- **WHEN** a run that is not finished waits for a role on the step in hand, or a session holds it, or an approver is expected, or the step is a person's own, or the run is queued
- **THEN** the page shows "Step in hand" with its say (else the first line of its do), and "Waiting for" or "Working" with who is needed and for how long — `<name> (person)` for a person's own step, `<name> (role)` for a role; a queued or finished run shows neither

#### Scenario: no second bar
- **WHEN** any page of the plugin is drawn
- **THEN** its Playbooks and Runs tabs appear once
Test: `mattermost-plugin/webapp-test/main.test.js` (a job of the pipeline; the step in view; the log of a step; every page has the tabs once; the run page has the pipeline before the log; a run that is not finished shows two labelled blocks: the step in hand and who is waited for or working; a held step says since when it runs); `mattermost-plugin/server/runs_test.go` (TestRunDetailOfAConfirmStepCarriesItsFields, TestRunDetailCarriesTheSayOfTheStepInHand, TestRunDetailCarriesWhoKindOfTheStepInHand, TestRunDetailHidesASecretInTheSayOfTheStepInHand); `tools/js-mutations-plugin.json`, `tools/go-mutations-plugin.json`

### Requirement: A playbook's page puts what matters first, and the folds are in the address
A playbook's page SHALL show, from the top: its name with badges (agreed to a version or not agreed, archived, a standing agreement and its end); what waits for the viewer on this playbook, when anything does; its five latest runs with a link to all of them (the Runs tab filtered by the playbook); the start; the steps; the README; then the folds of the playbook text, the files, the changes, the versions, the agreement, the standing agreement and the archive, and what the agreement does not protect against.
A fold SHALL be shut unless the address names it in `?open=` (a comma list of `text`, `files`, `changes`, `versions`, `agreement`, `threats`; another name is ignored), and the press on its summary SHALL change the address.
The diff with the version before SHALL be read only when the fold of the changes is open or `?from=` names a version.

#### Scenario: the order of a page
- **WHEN** a playbook's page is drawn with no `?open=`
- **THEN** its runs and its start come before its steps, and the text, the files and the threats paragraph are not shown

#### Scenario: an open fold
- **WHEN** the address says `?open=text,threats`
- **THEN** the playbook text and the threats paragraph are shown, the other folds are shut
Test: `mattermost-plugin/webapp-test/main.test.js` (the page of a playbook goes from the top; the folds that are open are in the address; what a playbook is, at its top)

### Requirement: What waits for the viewer lists every card addressed to her, and a run is cancelled only by who may order it
`GET /api/v1/runs?waits=me` SHALL list, besides a go card, a stand card and a step, the cards of the stored rows whose addressees include the viewer, each as a wait whose `expects` is its kind and whose `card` is its post: `reagree` (the open re-agreement card of a run), `order` (the open card of a cancel, an archive or a restore, `expects_what` saying which), `standing` (the card of a standing agreement), `grant` (the card of a grant, for the Confirmers of the server) and `agree` (the agreement card of the latest version from git that nobody has agreed).
A card SHALL be listed for no account that is not among the addressees it was drawn for (the consent card of a grant only for the confirmers who approve every playbook of its set), for no card that lapsed, and for no standing or agreement card of an archived playbook; a wait that is of no run SHALL have an empty `id`; `playbook=<name>` SHALL keep the waits of that playbook only.
The run page SHALL link the open re-agreement card (`reagree_card`).
Every run of a list and of a run's page SHALL carry `may_cancel`, true only for a person who may order the card of its cancel (an approver of the playbook, the person it belongs to or, for a button, the person who asked for the run; a Confirmer when the server names any) on a run of the plugin that is not over and has a thread; the page SHALL show "Request cancel…" only then, or when a card is open already, and the server SHALL refuse a request it should not take as before.

#### Scenario: a card for its addressees
- **WHEN** a re-agreement card is open for a run, and an approver of the playbook and a stranger read their waits
- **THEN** the approver's list has a wait `reagree` with that card, and the stranger's has none

#### Scenario: who may cancel
- **WHEN** an approver, a stranger and a bot read a run that goes on
- **THEN** `may_cancel` is true for the approver and false for the others, and false for anyone once the run is over
Test: `mattermost-plugin/server/waits_cards_test.go` (TestWaitsMeAReagreementCardWaitsForTheAddresseesOfItsVersionOnly, TestWaitsMeACancelOrderWaitsForTheApproversAndTheAskerAndAnArchiveOrderForTheApprovers, TestWaitsMeAStandingCardWaitsForTheApproversOfThePlaybook, TestWaitsMeACardThatLapsedWaitsForNoOne, TestWaitsMeAConsentCardOfAGrantIsOnlyForWhoMayGiveItAndTheWithdrawCardForEveryConfirmer, TestWaitsMeTheCardsOfAnArchivedPlaybookAreNotWaitedFor, TestWaitsMeOnlyOfThePlaybookAskedFor, TestWaitsMeAGrantCardWaitsForTheConfirmersOfTheServer, TestWaitsMeTheAgreementOfAVersionFromGitWaitsForItsApprovers, TestMayCancelIsTrueOnlyForWhoMayOrderTheCard); `mattermost-plugin/webapp-test/main.test.js` (what waits for the viewer lists the cards that are of no run; the run page links the re-agreement card; the request to cancel is drawn only for a viewer who may); `tools/js-mutations-plugin.json`, `tools/go-mutations-plugin.json`

### Requirement: A run that has been silent for long is stale, and stale is only a view
A run that is not over and has had no line for the plugin setting `StaleAfter` SHALL be stale; the setting is a whole number of hours or days (`^[0-9]+[hd]$`) from 1h to 90d, 7d by default, and any other value SHALL give 7d and a line in the log.
The age SHALL count from the run's last line, or from its start when it has none; a run that is over SHALL never be stale, and a line that arrives SHALL end it.
The run's JSON SHALL carry `stale: true`; the list SHALL take `status=stale`, and its counts SHALL carry `stale`; a stale run SHALL be counted in neither the active nor the waiting runs, and SHALL stay in all of them.
The Runs tab SHALL have a tab "Stale" after Finished, with its count and its place in the address, and a row of a stale run SHALL carry a badge "stale".
Nothing SHALL end a run because it is stale.

#### Scenario: the age
- **WHEN** a run that goes on has had no line for the setting's age, and another has had a line a day ago
- **THEN** the first is in the Stale tab with `stale: true`, the second is in Active, and both are in All

#### Scenario: a run that is over
- **WHEN** a run that is finished or cancelled is as old as the setting says
- **THEN** it is not stale

Test: `mattermost-plugin/server/stale_test.go` (TestParseStaleAfterTakesWholeHoursOrDaysFromOneHourToNinetyDays, TestStaleAfterSettingDefaultsToSevenDaysAndNamesABadValueOnceInTheLog, TestStaleIsAnAgeWithNoLineAndNeverOfARunThatIsOver, TestStaleRunsAreInTheirOwnTabAndInNeitherActiveNorWaiting, TestStaleOverTheApiMarksTheRunCountsItAndKeepsItOutOfActive, the store contract); `mattermost-plugin/webapp-test/main.test.js` (the Stale tab is in the address; a stale run carries a badge); `tools/go-mutations-plugin.json`, `tools/js-mutations-plugin.json`

### Requirement: A step that went stale is asked about at once, and only a person ends the run
A plugin run that is running and not stood SHALL be asked about when its step in hand, taken or not, has had no mark for the step's own `within:`, else for the plugin setting `StepStaleAfter` (a whole number of hours or days from 1h to 90d, 24h by default; any other value SHALL give 24h and a line in the log); the count SHALL begin at the latest of the moment the step became current in its round, the go of the run (and its leaving the queue) and the opening of the step's not-before window, which the role's own marks of the step, the marks of other steps, a retry of the step after its own failure and a pause of its reminders SHALL NOT move.
On the tick that sees it the plugin SHALL post once in the run's thread, mentioning the starter, the actors of the step and the approvers who are confirmers, and SHALL order one ask card to those approvers with the options keep waiting, postpone for 1h, 4h, 1d, 3d or 7d, and end the run; no page SHALL have a button that decides.
Keeping waiting SHALL give a new deadline of the same span from the press, a postpone SHALL bring the question back after its term, and ending the run SHALL cancel it as a person's cancel does, with the reason "ended by @<login> on the watchdog card"; a press by a person who is not both an approver of the playbook and a confirmer SHALL change nothing, and a press on the card of a step that moved on SHALL close the card and change nothing.
The card SHALL live `min(StepStaleAfter, 3d)`; with no answer the next ask SHALL come three days after the previous one, at most one card SHALL be open for a run, from the third ask the post SHALL also go into the channel of the setting `RunChannel` with a link to the thread, and from the sixth ask the gap SHALL be a week, so that the runs channel hears it once a week until a person presses; when nobody can be asked the runs channel SHALL be told at once, naming why, and the try SHALL count as an ask that lapsed.
Another step in hand or a new round SHALL close the open card, and an answer SHALL begin the count again; a hold on one step SHALL NOT silence another.
The card SHALL be in the waits list as `expects: watchdog`.
A stale run that the plugin only mirrors SHALL get no card, and SHALL be shown as abandoned (`abandoned: true`, the badge "abandoned"); nothing SHALL be written to it.
`aipb playbook check` SHALL warn, and not refuse, for a step with no `within:`.

#### Scenario: a step past its within
- **WHEN** a started step with `within: 2h` has had no mark for two hours
- **THEN** the thread has one post that mentions the starter, the actor and the approvers, and the approvers have one ask card; more ticks add neither

#### Scenario: keep waiting
- **WHEN** a confirmer presses "keep waiting"
- **THEN** the card is closed, nothing is asked until the same span has passed again, and the count begins again

#### Scenario: nobody answers
- **WHEN** two cards lapse with no press
- **THEN** the third ask comes three days after the second and its post is also in the runs channel

Test: `mattermost-plugin/server/watchdog_test.go` (TestWatchdogAsksAtOnceWhenTheStepIsPastItsWithin, TestWatchdogAStepWithNoWithinIsStaleAfterStepStaleAfterTwentyFourHoursByDefault, TestWatchdogStepStaleAfterIsReadAsStaleAfterIsAndABadValueGivesADay, TestWatchdogAReadyStepNobodyTookIsStaleToo, TestWatchdogAsksOnceNotOnEveryTick, TestWatchdogKeepWaitingGivesANewDeadlineOfTheSameSpanAndTheCountBeginsAgain, TestWatchdogPostponeBringsTheQuestionBackAfterTheLadderTerm, TestWatchdogEndTheRunCancelsItWithTheReason, TestWatchdogAMarkClosesTheCardAndTheCountBeginsAgain, TestWatchdogNoAnswerAsksAgainAfterThreeDaysAndTheSecondLapseIsLouder, TestWatchdogOnlyOneCardIsOpenForARun, TestWatchdogARunThatStandsOrIsPausedIsNotItsConcern, TestWatchdogAPressByAnApproverWhoIsNotAConfirmerIsRefused, TestWatchdogAMirrorRunIsAbandonedInTheViewAndGetsNoCard), `mattermost-plugin/webapp-test/main.test.js` (a stale run the plugin only mirrors is shown as abandoned, the waits list names the watchdog card), `tests/test_plan.py` (WithinWarning)

### Requirement: The Stale tab may order one card that cancels the shown runs, and the press is the act
The Stale tab SHALL carry "Request cancel of the shown runs…" only when the viewer may order the card of the cancel of each shown plugin run; the mirror runs shown SHALL be left out of the batch and the page SHALL say so, and the button SHALL only ask the plugin to order one card and SHALL change no state.
The plugin SHALL accept `POST /api/v1/runs/cancel-batch/card` with 1 to 50 distinct run ids, a reason of one line of 1 to 200 characters and the post of a thread, from a person who may order the card of the cancel of every run (as for one run), refuse a run that is over or that the tool keeps, and refuse a second request while a card for the same runs is open.
It SHALL draw one card by its own bot in the thread named, addressed to the people who may confirm a cancel of every run of the batch, taken per run as the single cancel card takes them and then intersected (409 when there is none), from an asker who is a member of the channel of the thread (403 otherwise), and refuse a run that has no thread, with the command line `cancel runs <ids> batch <digest>` over the sorted ids and the reason.
A press SHALL be read like the press of a single cancel: the edge's record of the plugin's own bot's card, for exactly these runs and this reason, by a person who may cancel each run; it SHALL cancel each run that is not over and is still stale, tell each run's own thread as a single cancel does, skip a run that ended since or has had a line since the card was ordered and name it, finish the card and sum up in one post of the card's thread.
A press that is refused SHALL change nothing and leave the card open; no page SHALL be able to post to the route that carries out the cancel.

#### Scenario: a request changes nothing
- **WHEN** an approver asks for the card of three stale runs
- **THEN** the answer is 202 with the card, the card is in the thread given and names the runs, and the runs are as they were

#### Scenario: the press is the act
- **WHEN** an approver presses ✅ on that card, and one run had ended meanwhile
- **THEN** the other runs are cancelled with that person and reason on their lines, the one that ended is untouched, and one post names who cancelled which and which were skipped

#### Scenario: a press that is not valid
- **WHEN** a person who may not cancel every run presses ✅, or a record made for other runs or another reason is sent
- **THEN** nothing is cancelled

Test: `mattermost-plugin/server/cancelbatch_test.go` (the order, its refusals, the addressees, one open card, the press, the wrong presser, the record of another card, a run that ended meanwhile); `mattermost-plugin/webapp-test/main.test.js` (the Stale tab offers the button only when the viewer may cancel each; what the button posts); `tools/go-mutations-plugin.json`, `tools/js-mutations-plugin.json`

### Requirement: A page may order the card of a cancel or an archive, and the press is the act
The page SHALL carry, for a run of the plugin that is not finished, "Request cancel…" (on the run page and in the actions cell of the row) and, on a playbook's page, "Request archive" or "Request restore"; the button SHALL only ask the plugin to order the card, and SHALL change no state.
The plugin SHALL accept the request only from a person who may press the card (an approver of the playbook, the person it belongs to, for a run also the person who asked for it, and a Confirmer when the server names any), refuse a run that is over, a run the tool keeps, a playbook already in the state asked for and a second request while a card for the same run and kind is open, read one JSON object with no unknown field, and take a reason of one line of 1 to 200 characters.
It SHALL draw the card by its own bot, in the run's thread (a cancel) or under a new post of the run channel (an archive), with the command line the terminal's card has; the press SHALL take the existing route of the act, and a press that is refused SHALL be answered on the card and leave it open.
The page SHALL say where the card is and that nothing changes until a press, also after a reload.
No page SHALL be able to post to a route that carries out the act itself.

#### Scenario: a request changes nothing
- **WHEN** an approver asks for the cancel card of a run that waits for its go
- **THEN** the answer is 202 with the card, the card is in the run's thread with the cancel line of that run and reason, and the run is still waiting for its go

#### Scenario: the press is the act
- **WHEN** an approver presses ✅ on that card
- **THEN** the run is cancelled with that person and that reason on its line, by the same path as a cancel ordered from a terminal

#### Scenario: who may ask
- **WHEN** a person outside the approvers, a bot or a caller with no account asks
- **THEN** the request is refused (403, 403, 401) and no card is drawn

#### Scenario: one open card
- **WHEN** a card for the run is open and another request comes
- **THEN** it is refused with 409 naming the open card, and no second card is drawn; after the card lapses a new one may be asked for

#### Scenario: a bad reason
- **WHEN** the reason is empty, longer than 200 characters, has a control character or a line break, or the body has a field the route does not know
- **THEN** it is refused with 400 and no card is drawn

#### Scenario: a refused or declined press
- **WHEN** a person who may not decide presses ✅, or an approver presses ❌
- **THEN** nothing is changed; the first is answered on the card and the card stays open, the second ends the order so that a new card may be asked for

#### Scenario: archive and restore
- **WHEN** an approver asks to archive a playbook and presses the card, then asks to bring it back and presses that card
- **THEN** the playbook leaves the list and then returns to it, and its versions and runs are there all the time

#### Scenario: the page orders and does not decide
- **WHEN** the page's script is read
- **THEN** the only routes it posts to are the start, the ping, the re-import and the two requests
Test: `mattermost-plugin/server/orders_test.go` (OrderCancel…, OrderArchive…, OrderStore…); `mattermost-plugin/webapp-test/main.test.js` (a cancel request is a button that opens a one-line form; once a card is ordered; an archive request; the run page and the row carry the request; the runs panel hands the request to the rows; the only routes the page posts to); `tools/go-mutations-plugin.json`, `tools/js-mutations-plugin.json`

### Requirement: The plugin page is the centre route only, and old addresses still open it
The plugin SHALL NOT register a product page or a line of the product switcher.
Its only door SHALL be the plugin route `/plug/ai-playbooks/...`, opened by the app-bar (right-hand rail) icon and by the channel-header button, and every link and move the pages build SHALL stay on that base (`centreHref`).
The page SHALL fill the centre column of Mattermost's main area with no fixed width, beside an open thread panel too, and SHALL turn its runs table into lines when that column itself is narrow (a container query on the page's width, not only the window width).
An old `/aipb` address SHALL be replaced by the same page under `/plug/ai-playbooks/`, its query and hash kept.

#### Scenario: the doors and the base
- **WHEN** the plugin is initialized in Mattermost
- **THEN** no product is registered, the app-bar icon and the channel-header button both open `/plug/ai-playbooks/`, and every page link is built on `/plug/ai-playbooks/`

#### Scenario: an old link
- **WHEN** a person opens `/aipb/run/<id>?step=2#log`
- **THEN** the address becomes `/plug/ai-playbooks/run/<id>?step=2#log` and the run page opens there

#### Scenario: a narrow centre
- **WHEN** the thread panel is open and the centre column is narrower than 760 px
- **THEN** the runs table shows lines instead of columns, and the page itself has no fixed width or sideways overflow

Test: `mattermost-plugin/webapp-test/main.test.js` (inside Mattermost the plugin registers the centre routes…; every link is built on the centre base…; opening an old /aipb address…; the page sizes itself to the centre…); `tools/js-mutations-plugin.json`

### Requirement: Every page has a Share button that copies its address
Every page of the plugin (the front page, the Runs tab with its filters, a playbook's page, a run's page with its chosen step) SHALL have a "Share" button that copies the exact address in the bar, with its query, to the clipboard, says "Copied" in a polite live region for two seconds, and, when the clipboard is refused, shows the address in a field to select.

#### Scenario: copied
- **WHEN** the button is pressed on a page whose address has `?status=active&page=2`
- **THEN** the clipboard holds that address with its query and the page says "Copied"

#### Scenario: refused
- **WHEN** the browser refuses the clipboard
- **THEN** a read-only field with the address is shown, selected when focused
Test: `mattermost-plugin/webapp-test/main.test.js` (copyAddress; the Share button says Copied in a live region; the frame puts the Share button once next to the tabs); `tools/js-mutations-plugin.json`

### Requirement: The go of a run is a mandate for the commands of its steps
The go of a running run of the plugin SHALL be a mandate for the commands of the run's steps: `GET /plugins/ai-playbooks/api/v1/mandate` (route `GET /api/v1/mandate`) answers whether the go of a run covers a role and a shell command, and the read SHALL write no event and change no store state.
The query takes `role` (required, the role name the grant runs under), `command` (required, the shell command text) and `run` (optional, a run id); a missing `role` or `command` or a bad `run` id is refused with 400, and every other answer is 200 with `ok`, `why`, `run` and `step` (the run and the step in hand when one was found, else empty).
With `run` the route judges that run; without it the route judges the single running run of the plugin whose step in hand lists `role` — none answers "no running run waits for role <role>", several answer "several running runs wait for <role>: <ids>" (sorted, at most five named).
A run that is not the plugin's (a mirror) SHALL be refused with "the run is not the plugin's", and a run whose phase is not running or whose derived state is not running (requested, queued, lapsed, stood, cancelled, finished, stopped, failed, done) SHALL be refused with "the run is not running: <phase or state>", except a run whose step in hand is a recovery step (`kind == "recovery"`) and whose phase is stopped or running (state stopped, failed or running): that run SHALL be judged by the other checks too, and a stopped run without a recovery step in hand stays refused.
The go SHALL be the server's record of an approver's press (`GoBy` and `GoAt` are set only by the go card press after the edge's attestation, never from the request): a run without them is refused with "the run has no go", a `GoBy` not on the `Approvers:` line of the run's version (compared lowercased) with "the go was given by @<go_by>, not an approver of the playbook", and a go older than two hours with "the go of the run is older than 2 hours".
The step in hand SHALL be derived from the run's rendered plan (its values substituted): a recovery step that a failure sent the run to is in hand though the failed step stopped the run; with no step in hand the answer is "the run has no step in hand", and a step that does not list `role` is refused with "step <id> is <who>'s, not <role>'s".
A mark of the plugin run SHALL be refused when its raw command holds a shell control before any whitespace is collapsed: `;`, `|`, `&`, a backtick, `>`, `<`, `$(`, a newline or a carriage return; a command of the step's `do` is judged by the structure rule below, which allows only the `ssh` wrapper, `cd`, the log redirect, `echo rc=$?`, `grep` and `tail` around the playbook.
The command (whitespace runs collapsed to one space, trimmed, case kept) SHALL be of that step when it is a mark of the plugin run — `aipb playbook start|done|fail|wait|stop|decide <run-id> <step>` for this run and the current step — or when the step's rendered `do` names it (Decision 69).
If any word of the raw command has the path base `ansible-playbook`, the command SHALL be read as a shell structure: an optional wrapper `ssh <host> '<inner>'` (or `"<inner>"`; one host word that `do` names as a word, no ssh option), else the whole command is the inner; the inner is split on `&&` and `;` outside quotes, and a pipe, a lone `&`, `<`, a backtick, `$(`, a backslash or a newline refuses it; exactly one segment is the ansible segment, and the others are only a leading `cd <path>` (a word of `do`) and, after it, `echo rc=$?`, `grep` with `-A/-B/-C N` and a pattern (one plain word or a single-quoted plain pattern, Decision 73) and optionally the playbook's own log as its file, or `tail [-n N] <the log of the playbook>`; the ansible segment may end with `> <path>.log 2>&1` and nothing else, in `/tmp` or a directory `do` names; its program stands first and is the bare word `ansible-playbook` or a path `do` names, its words split on ASCII space and tab only (a control or a non-ASCII space, an unquoted `{ } * ?
[ ] ~` or a `$` refuses the line) and are a closed set — file words that must match `do` as a word (the byte before and after is not `[A-Za-z0-9._/-]`; there must be one when `do` names a file, else `do` needs the word `ansible-playbook`), the narrowing flags `-t/--tags`, `--skip-tags` (plain comma-separated tags, never the tag `never`), `--check`, `-C`, `-v`, `-vv`, `--syntax-check`, `--list-hosts`, `--list-tasks`, `--list-tags` (`--diff`, `-D` and `-vvv`… only when `do` holds the word), and the binding flags `-i/--inventory`, `-l/--limit`, `-e/--extra-vars` (also `--flag=value`) whose flag and value must both stand in `do` as a pair, with a limit in the command when `do` holds one; any other flag, word or segment refuses.
Any other command SHALL be a whole-token span of the normalized `do` (word boundaries before and after, case-sensitive).
Anything else is refused with "the command is not of step <id> of run <run-id>", followed when the cause is known by ": <reason>" (D85): that the command holds a backslash, a newline, a backtick or `$(` with the way out (the remote part in single quotes without escaping), that the ssh host, the playbook file, a limit or inventory value, a flag or a word is not the step's (naming the role's own word, cut; for `-e` only the flag) — never a value of the run; the whole `why` is one line of at most 300 characters without control or format characters, the answer carries `kind` "command" only for a command that did not match the role's step in hand (no `kind` for "no running run waits for role X", "the run has no go", "several running runs wait…"), and a refused command stays refused.
An `ok` answer's `why` SHALL be one line saying what matched: "the go of run <id> (step <step>, @<go_by>) covers the command: step's mark" or "… step's command".
The ai-most plugin `contrib/aimost/playbooks.py` SHALL register a grant for the kind `grant` (`NAME`, `VERSION`, `KINDS`) that calls the route as the role's own bot with percent-encoded query values — `role`, `command`, and `run` (the run id that a mark of a plugin run in the command names: `aipb playbook start|done|fail|wait|stop|decide run-<12 hex>`) when the command holds such a mark — and returns `ai-playbooks: <why>` when `ok` is true, and SHALL abstain (None) on any exception, a non-2xx answer, an unreadable body or an empty `why`; when `ok` is not true, `kind` is "command" and `why` is not empty it SHALL return ai-most's `confirm.NoGrant("<why>")` with the `why` on one line (control and format characters out) cut to 300 characters, and abstain when `kind` is absent or that ai-most has no `NoGrant`.

#### Scenario: the go covers a step's command and its mark
- **WHEN** a running run of the plugin was given a fresh go by an approver of its version and the query names the current step's role and that step's command (or a mark of the run for that step)
- **THEN** the answer is 200 with `ok` true, one line naming the run, the step and the approver, and the run and the step in hand

#### Scenario: a wrapped step command is covered, and nothing rides along it
- **WHEN** the command is an ssh-wrapped (or bare) `cd … && ansible-playbook <file> <flags> > <path>.log 2>&1; echo rc=$?; grep -A6 <word>` (or a `tail` of that log) whose file, binding flags (`-i`, `-l`/`--limit`, `-e`) and pin the step's `do` names
- **THEN** the answer is `ok` true with "step's command"; another ansible file, another `--limit`, `-i`, `-e` or pin, `-l all`, `--limit=all`, `--extra-vars=@x.yml`, `-u root`, `--become-user root`, a command before or after the playbook (`echo hi; …`, `rm -rf / && …`, `ssh prod 'rm -rf /data; ansible-playbook …'`, `cd /x && curl …`), a pipe to a shell, a brace or glob that expands to flags, the tag `never`, a `cd`, host or log directory the step does not name, a program path that is not the bare word or in `do`, a non-ASCII space, or a redirect to a file that is no `.log` is refused with "the command is not of step <id> of run <run-id>"
Test: `mattermost-plugin/server/mandate_test.go` TestMandateCoversTheStepsCommandAndMark, TestMandateRefusesWhatRidesAlongTheStepsCommand, TestMandateRefusalSaysWhy, TestMandateRefusalKeepsTheRunsValuesOut, TestMandateKindMarksOnlyACommandMismatch, TestMandateTheHintSurvivesTheCut, TestMandateRefusalNeverEchoesTheStepsOwnValues; `tests/test_aimost_plugin_playbooks.py` (PlaybooksPlugin.test_a_step_mark_asks_the_mandate_for_its_run, PlaybooksPlugin.test_every_mark_verb_names_its_run, PlaybooksPlugin.test_a_command_that_is_no_mark_names_no_run, PlaybooksPlugin.test_a_command_with_a_mark_in_the_middle_names_the_run, PlaybooksPlugin.test_two_runs_waiting_abstain_without_the_run_and_grant_with_it)

#### Scenario: a grep of the playbook's own log with a quoted pattern
- **WHEN** after the ansible segment the command greps with `-A N`, `-B N` or `-C N` for one plain word or one single-quoted string of `[A-Za-z0-9 _.:=-]` (`grep -A12 'PLAY RECAP' <log>`), the file being, when given, exactly the log of the segment's own `> <path>.log` redirect
- **THEN** the answer is `ok` true; a grep of another file or of the own log and one more, any other grep flag (`-r`, `-f`), a pattern with `$`, a star, a brace, a semicolon, a nested quote or a leading `-`, and an empty pattern are refused
Test: `mattermost-plugin/server/mandate_test.go` TestMandateCoversTheStepsCommandAndMark, TestMandateRefusesWhatRidesAlongTheStepsCommand

#### Scenario: no go, a non-approver's go and a stale go are refused
- **WHEN** the run has no go record, the go was given by someone not on the version's `Approvers:` line, or the go is older than two hours
- **THEN** `ok` is false with the reason named, and the Python plugin abstains

#### Scenario: a run that is not running, another role's step, a command outside the step's `do`
- **WHEN** the run is stood or finished, the step in hand belongs to another role, or the command is not the step's mark or in its `do` (another file, another pin or `--limit`, another program)
- **THEN** `ok` is false and `why` names the failed check

#### Scenario: a recovery step of a failed run
- **WHEN** a step failed into a recovery step (`else run <recovery id>`), the run's phase is stopped (its state failed or stopped) and the query names the recovery step's role and a command its `do` names, or the run is stopped without a recovery step in hand
- **THEN** the recovery step is in hand and covered (`ok` true, the step in the answer), and the stopped run without a recovery step in hand is refused with "the run is not running: stopped"

#### Scenario: a non-ansible command must be the step's whole command, and a mark holds no shell control
- **WHEN** the step's `do` names `ssh host-a docker restart web` and the command is `ssh host-a docker restart other`, or a mark carries a shell control (`& echo pwned`, a newline, `> /tmp/x`)
- **THEN** `ok` is false and `why` is "the command is not of step <id> of run <run-id>"

#### Scenario: the run is found without its id, or is ambiguous
- **WHEN** the query has no `run` and exactly one running run has a step in hand for the role, or none, or several
- **THEN** the single run is judged, or `ok` is false with "no running run waits for role <role>" or "several running runs wait for <role>: <ids>"

#### Scenario: fail closed
- **WHEN** the mandate route answers an error status, an unreadable body or `ok` false, or the call raises
- **THEN** the ai-most plugin abstains and raises nothing
Test: `mattermost-plugin/server/mandate_test.go` (TestMandateCoversTheStepsCommandAndMark, TestMandateRefusals, TestMandateRefusesCommandsOutsideTheStepsDo, TestMandateRefusesWhatRidesAlongTheStepsCommand, TestMandateCoversARecoveryStepOfAFailedRun, TestMandateNonAnsibleNeedsTheWholeCommand, TestMandateFindsTheSingleRunningRunOfTheRole, TestMandateNeedsRoleCommandAndARunID, TestMandateRefusesAMirrorRun); `tests/test_aimost_plugin_playbooks.py`; `tools/go-mutations-plugin.json`, `tools/mutations-playbook-aimost.json`

### Requirement: The mandate of a go-none run lasts as long as its step in hand
The mandate (`GET /api/v1/mandate`) of a run that began without a go card (`go: none`, under a standing agreement or a grant) SHALL cover a work command of the step in hand only while the time since the step became the current step in its round is less than the step's own `within` (at most seven days, named "7d (at most)"), or two hours when the step has none (D78); at the moment `ready + cap` it has ended.
The count SHALL NOT start at the moment the step was taken, and no mark of the step's own (`wait`, `take`, a second `start`) SHALL move it.
A round SHALL open when the step became the current step: its predecessors done, decided or skipped (the run's start without any), a pass of its loop, the moment a failure or the end of its loop sent the run to a recovery step, or the failure of its own `else fix` or `else rollback` when the step was taken (a fail of a step not taken renews nothing); a loop whose condition the same role decides may renew the count at most `max` passes, the playbook's own bound.
Past it the answer SHALL be `ok: false` with `why` "the mandate of step <step> ended at <UTC time> (within <within> from the moment it was ready at <UTC time>)" ("from the rollback mark at …" after a rollback); inside it the `why` of an `ok` answer SHALL end with "; the step's mandate ends at <UTC time> (within <within>)", or "(the end of the term)" when the grant or the standing agreement ends first.
When the start is unknown the answer SHALL be `ok: false` ("the start of step <step> is unknown: no mandate").
The run's own mark commands (`start`, `done`, `fail`, `wait`, `stop`, `decide`) SHALL stay covered after the cap.
The mandate of a run with a go card SHALL stay two hours from the go.

#### Scenario: a step taken 31 minutes ago under a 30m within
- **WHEN** a standing run or a grant run has its step with `within: 30m` taken 31 minutes ago and the mandate is asked for the step's command
- **THEN** the answer is `ok: false` naming the end; at 29 minutes it is `ok: true`, a step without `within` is covered at 1h59 and refused at 2h01, and the step's mark command is covered at any time

#### Scenario: the role waits and starts the step again, or starts it late
- **WHEN** the step became the current step three hours ago, was waited and started again ten minutes ago; or became the current step 1h59 ago and is started now
- **THEN** the cap is counted from the moment the step became the current step, and the mandate is refused (at once, or one second after 2h)

Test: `mattermost-plugin/server/mandate_cap_test.go` TestMandateOfAGoNoneRunLivesAsLongAsTheStep, TestMandateCoveredTextNamesTheEndOfTheCap, TestMandateCoveredTextNamesTheTermWhenItEndsFirst, TestMandateCapOfARecoveryStep, TestMandateCapOfARecoveryStepNotTakenIsCountedFromTheFailure, TestMandateCapIsNotRestartedByTheStepsOwnMarks, TestMandateCapIsNotDoubledByADelayedStart, TestMandateCapOfANewRoundAfterAFailureIsFresh, TestMandateCapIsNotRenewedByAFailOfAStepNotTaken, TestMandateCapCountsASkippedPredecessorAsReady, TestMandateCapOfARecoveryAfterALoopFuseIsCountedFromTheFuse, TestMandateCapOfARollbackStartsAtTheRollbackMark, TestMandateCapRefusesWhenTheStartIsUnknown, TestMandateCapEndsAtTheExactMoment, TestMandateCapDoesNotRefuseTheRunsOwnMarks, TestMandateCapIsAtMostSevenDays, TestMandateCapOfALoopBodyIsCountedFromTheLatestPass, TestMandateOfAStepNotYetTakenIsCountedFromWhenItWasReady, TestMandateGoCardRunIsNotCapped

### Requirement: A standing agreement may start runs without a go card and without a limit
A concept's `autorun:` block MAY add `go: none`, `limit: none` and `term:` beside `by:`, `values:` and `limit:`.
The block is part of the concept and its digest, so all its lines are part of what the person agrees in the [standing agreement](../../../docs/glossary.md#standing-agreement); the tool and the plugin read the same five line kinds (`by:`, `values:`, `limit:`, `go:`, `term:`) into the same block.
`go:` SHALL accept only `none` ("autorun go: must be none — leave the line out for the go card"), `limit:` SHALL be required as either `N per <m|h|d>` or `none` (no limit), and `term:` SHALL be a duration `<N><m|h|d>` at most `7d` ("autorun term: at most 7d — a card lives a week at most"); a line that is not one of the five, a duplicate of any line, and any other value are refused by `check` and by the plugin.
The header `Go: none` of a playbook SHALL stay unchanged.
For a run a listed role requests under a current standing agreement, a `go: none` line of the block SHALL start the run at once from `requested` to `running`, or to `queued` while its lock is held, as a plan with `Go: none`: no go card is ordered, no confirmer is needed, quiet hours do not hold it, and the answer names `autorun go: none`.
The line SHALL concern only runs a role asks: a person's Start on the same playbook still orders the go card of the header.
Without a current standing agreement a role's request SHALL still be refused with 409. A `limit: none` SHALL remove the limit of runs started by autorun: every request of a listed role is created and the local tool agrees every run; drafts SHALL NOT be limited either, and every draft SHALL be announced.
With `N per <m|h|d>` the plugin SHALL count the runs that took place in the window (their go given or `go: none`, including a queued run), not requests that never began; the local tool already counts the runs journaled as started.
The card of the standing agreement of a shared concept and the answer of `/playbook autorun` SHALL name the limit and, with `go: none`, that runs start without a go card; the view of the standing agreement SHALL carry `go` and `limit`.
A run without a go card whose concept says `go: none` SHALL get its mandate (`GET /api/v1/mandate`) from the current standing agreement of its version's digest whose id is the run's `standing_id`; the `why` names the agreement and no two-hour freshness holds.
`Confirm: yes` and an `else` attempt limit stay as they are.
Locally a run asks no go card already: `go: none` changes the plugin's run and the texts of the tool, not a local run.

#### Scenario: a role starts a run without a go card
- **WHEN** a concept whose `autorun:` block says `go: none` has a current standing agreement and a listed role requests a run, then a person presses Start on the same playbook
- **THEN** the role's run is running at once (or queued behind its lock) with no go card ordered and no confirmer needed, and the person's run waits for its go card; without the standing agreement the role's request is refused with 409
Test: `mattermost-plugin/server/trigger_test.go` (TestAutorunGoNoneStartsAtOnceAndAsksNoOne, TestAutorunGoNoneWithALockQueuesTheSecond, TestAutorunGoNoneAsksNobodySoNoConfirmerIsNeeded, TestAutorunGoNoneDoesNotCoverAPersonsStart, TestAutorunGoNoneStillNeedsAStandingAgreement)

#### Scenario: no limit of runs or drafts
- **WHEN** a concept with `limit: none` has many runs requested by a listed role and many drafts, locally and on the plugin
- **THEN** every run is created or agreed and every draft stays a draft and is announced; a limit of `1 per 1d` still refuses the second run
Test: `tests/test_plan_autorun.py` (Runs.test_no_limit_lets_every_run_and_draft_through); `mattermost-plugin/server/trigger_test.go` (TestRequestNoLimitLetsEveryAutorunRunThrough, TestRequestALimitOfOneStillRefusesTheSecond)

#### Scenario: the block and the card name the bounds
- **WHEN** the `autorun:` block says `go: none` and `limit: none` (or a bad `go:`), and the person is shown its standing agreement card or `/playbook autorun` answer
- **THEN** the block parses alike in the tool and the plugin (or is refused), the card names the limit and says that runs start without a go card, and the answer says "no limit" and "runs start without a go card"
Test: `tests/test_vectors.py` (AutorunBounds, StandingTerms), `tests/test_plan_autorun.py` (Block, Standing), `tests/test_plan_request.py` (AskStanding), `tests/test_plan_links.py` (Standing), `mattermost-plugin/server/autorun_test.go` (TestAutorunBlockVectors, TestAutorunValueVectors, TestStandingTermOptionsVectors), `mattermost-plugin/server/trigger_test.go` (TestStandingViewNamesGoNoneAndTheLimit), `mattermost-plugin/server/standingcard_test.go` (TestStandingCardConfirmGivesTheAgreementTheWithdrawCardIsOrderedOnRequestAndItWithdraws, TestStandingCardAskChoosesTheTermFromTheLadderAndTheWithdrawCardLivesThatLong, TestStandingCardAskRefusesATermThatTheCardChanged, TestStandingATermEndsByItselfAndTheAgreementIsGivenAgainOnANewCard, TestStandingCardRouteNeedsABotThatMayPublishAndAThread, TestStandingExpiredMidRunStandsAndAnewStandingLetsItGo, TestStandingRunRemembersTheStandingAgreementAndThePermissionPageShowsItsRuns), `mattermost-plugin/server/mandate_test.go` (TestMandateFromTheStandingAgreementOfAGoNoneRun); `tools/mutations-playbook-autorun.json`, `tools/go-mutations-plugin.json`

### Requirement: A standing agreement has a term, lives on cards in the playbook's thread and has its own page
A concept's `tags:` header line SHALL name its tags: comma-separated names (`^[a-z0-9][a-z0-9_-]*$`, at most 16) on the first lowercase header line, empty when there is none; the names are part of the concept's text and its digest, a bad name, a repeat and more than 16 are refused by `check`.
The `term:` of the `autorun:` block SHALL be the longest term of the standing agreement; the ladder of shorter options is the same in the tool and the plugin (`tests/vectors/standing-terms.json`): each step strictly shorter than `term:` and the full `term:` as the last option (`rec`), each short option ending by itself and the full one being the whole term of the playbook's text; with fewer than two options the agreement is asked on a confirmation card that names the term.
The consent card (`on`) and the withdraw card (`off`) of a standing agreement SHALL be ordered by the plugin's bot in the playbook's thread through `POST /api/v1/playbooks/{name}/standing/card` with `{"state": "on"|"off", "thread": "<post id>"}`; the route SHALL check the bot, the publisher, the latest version and its block, and keep the card row (`card, playbook, digest, state, thread, channel, at`).
The consent ask card SHALL carry the ladder as its options and its answer record; a confirmation consent card SHALL name the term when there is one; the withdraw card SHALL be an ask card (not a confirmation card) with two options named by their words — `keep the agreement` first and recommended (`rec` 1) and `withdraw the agreement now` second — its context the withdraw line `standingLine(name, "off", digest)` and a question line, its one part naming who gave the agreement now, the term and until and what each answer does, and its `explain` the meaning of each answer; the press of the consent card SHALL be accepted only from a person who is an approver and confirmer of the version, the press of the withdraw card from any Confirmer (while the setting Confirmers is empty, from an approver, as for the go card), only on the card the plugin ordered for the current digest, and only for an option the concept gives now — otherwise the card is closed and the thread says the concept changed.
On `on` the plugin SHALL keep the agreement with the chosen term (`term_secs`) and close the other consent cards; it SHALL order no withdraw card (D82), and SHALL post in the thread, as its first line, the roles of the block's `by:` by their bots' `@login` (each once; a role with no bot the server knows in plain words with no at-sign; never `@all`, `@channel` or `@here`) saying what they may do now, then who gave it, the term, until when, how to withdraw it (`aipb playbook autorun-ask <name> off`) and the link of the permission page, and resume waiting runs.
The withdraw ask card SHALL be ordered only through the card route with `off` or through `POST /api/v1/permissions/{id}/withdraw-request`, which a person who may press it asks from the permission page ("Request withdraw"; the page decides nothing): in the agreement's own thread (its consent or withdraw card's, else any other card's), addressed as the card route addresses it, with `TTL` `min(until - now, one week)` (one week without a term), one open withdraw card at a time by this route (a second request is 409 naming the open one; the agent's card route does not check it), refused with 403 before the id is looked at for a stranger or a bot, a 400 for a body that is not `{}`, and refused for an agreement that is not active or one with no known thread (409); its id SHALL be kept in the agreement (`withdraw_card`), and the page view SHALL carry `may_withdraw` and `withdraw_open_card`.
The consent card of a standing agreement SHALL say in plain words what it gives: the roles, the limit as a sentence ("up to 4 runs in 7 days", "no limit"), and in "Stays the same" and in its step whether a go card is kept, by the go the request path gives the runs (the block's `go: none`, else the `Go:` header of the concept the run is assembled from, not of the uploaded text): with none "a run of <roles> begins by itself, without a go card", otherwise "every run still waits for the go of an approver"; the digest SHALL be only in the command block, which stays `standing playbook <name> on digest <digest>`; the card of a grant SHALL name the playbooks of the set that begin without a go card (D84; Test: mattermost-plugin/server/standing_cardtext_test.go TestTheCardReadsTheGoFromTheConceptTheRunIsAssembledFrom, TestAGrantItemIsReadFromTheVersionItNamesAndAnItemThatCannotBeReadRefusesTheCard, TestTheGrantKeepsNeverDropsNamesSilently, TestTheGrantSaysTheFullListInWhyWhenItFitsAndDoesNotCallTheOthersWaitingWhenThereAreNone, TestTheWordsOfTheCardArePlain, TestTheStayThePartFollowsTheGoTheRunsReallyGet, TestTheStandingCardSaysTheLimitInWordsAndKeepsTheDigestInTheCommandOnly, TestTheStandingAskCardTextFollowsTheEffectiveGoToo, TestTheGrantCardNamesThePlaybooksOfTheSetThatBeginByThemselves, TestTheGrantConfirmCardSaysWhichRunsBeginByThemselves).
The roles named in a post SHALL be resolved as the authority check of a request resolves them (only a bot that check accepts is mentioned; any other name in plain words).
A withdrawal of the agreement, by the withdraw card or by an edit of the concept, an include or a file, SHALL be told in the agreement's thread with the same first line saying that the roles may no longer ask for runs (D82).
An answer of `keep the agreement` on the withdraw ask card SHALL change nothing, forget the card row and say in the thread who kept it; an answer of `withdraw the agreement now` SHALL withdraw the agreement (`withdrawn_why` names the card's presser), close the playbook's cards and say so in the thread, and with no active agreement it changes nothing; a withdraw ask card whose question, context, options, explanations or recommendation does not match the recomputed spec SHALL give nothing, and an old confirmation withdraw card SHALL still be accepted on its confirmation record.
The route `POST /api/v1/playbooks/{name}/standing` (a bot's press record without a plugin card) SHALL NOT exist and SHALL answer as any unknown route; `aipb playbook autorun-ask <name> [off]` SHALL post only to the card route and tell what the card does.

Test: mattermost-plugin/server/consent_answers_test.go TestTheOldStandingRouteIsGone, TestStandingIsWithdrawnByAnyConfirmerNotOnlyAnApprover, TestStandingGivingCardIsPressedByAnApproverWhoConfirmsNotByAnyConfirmer

Migration 16 SHALL add `aipb_standing.id`, `term_secs`, `withdraw_card`, the table `aipb_standing_card` and `aipb_run.standing_id`; `GET /api/v1/playbooks/{name}/standing` SHALL carry `status` `active | expired | withdrawn | none`, `term_secs`, `term`, `until` and every row's `id` and state in `history`; an expired row SHALL be closed when the same digest is given again, and `ErrStandingGiven` SHALL hold only for an active agreement.
An agreement SHALL end by itself when its term is over and SHALL read as `expired`; a mark of a run begun under it SHALL then be refused with 409 `agreement-ended` ("…has expired (term %s): a person gives it again"), and a new agreement of the same digest SHALL let later marks pass; withdrawal keeps the same refusal with "…was withdrawn".
A run of a concept whose block says `go: none` and that began without a go card SHALL take its mandate from the current agreement of its version's digest whose `id` is the run's `standing_id`, naming it in `why`; an expired or withdrawn agreement SHALL refuse the mandate.
The plugin SHALL keep `standing_id` of a run begun under an agreement, the `go-pressed` line of a run without a go card SHALL carry `why` naming the agreement, by, term and until (or `Go: none`), and `GET /api/v1/permissions/{id}` SHALL return the agreement and its runs; the page `/plug/ai-playbooks/permission/<id>` SHALL show them, the run page SHALL link the agreement of its run and the playbook page's agreement section SHALL link every standing agreement of its history.

#### Scenario: the term is read and the card offers shorter terms
- **WHEN** a concept has `term: 12h` and a person orders the agreement card, chooses an option or presses the withdraw card, and the option or the text does not match the ladder of the concept now
- **THEN** the ask card offers `30m, 1h, 2h, 4h, 8h, 12h` with the last as `rec`, the chosen term is kept and the withdraw card lives `min(until - now, one week)` when it is ordered on request; a changed option or a changed digest is refused and the thread says the concept changed
Test: `mattermost-plugin/server/standingcard_test.go` TestStandingCardConfirmGivesTheAgreementTheWithdrawCardIsOrderedOnRequestAndItWithdraws, TestStandingCardAskChoosesTheTermFromTheLadderAndTheWithdrawCardLivesThatLong, TestStandingCardAskRefusesATermThatTheCardChanged, TestStandingWithdrawAskCardKeepsTheAgreementOnOptionOne, TestStandingOldConfirmWithdrawCardStillWithdraws, TestStandingWithdrawAskCardRefusesATamperedSpec, TestStandingCardRouteNeedsABotThatMayPublishAndAThread; `tests/test_vectors.py` StandingTerms; `mattermost-plugin/server/autorun_test.go` TestStandingTermOptionsVectors

#### Scenario: a term ends and the agreement is given again
- **WHEN** the term of an agreement is over, a run begun under it marks a step, and a person gives the same digest again
- **THEN** the status is `expired`, the mark is refused with 409 `agreement-ended` naming the term, and after a new agreement on a new card the mark passes
Test: `mattermost-plugin/server/standingcard_test.go` TestStandingATermEndsByItselfAndTheAgreementIsGivenAgainOnANewCard, TestStandingExpiredMidRunStandsAndAnewStandingLetsItGo

#### Scenario: the old route is gone
- **WHEN** a caller posts to `/api/v1/playbooks/{name}/standing`
- **THEN** it answers as any unknown route and nothing is given; only the card gives the agreement
Test: `mattermost-plugin/server/standing_notify_test.go` TestAConfirmerRequestsTheWithdrawCardOfAStandingAgreementFromItsPage, TestTheWithdrawCardAskedForLivesTheRestOfTheTermOrAWeek, TestAPersonOrABotOfAnotherOwnerNamedInByIsNamedPlainly, TestSeveralRolesAreJoinedByCommasAndTheTextIsPlural, TestGiveStandingPostPointsToTheRequestButtonAndTheCommand, TestAnEditWithdrawalIsToldInTheAgreementsOwnThreadBeforeAnyOtherCardsThread, TestAnEditWithdrawalFindsTheThreadOfTheWithdrawCardWhenTheConsentCardIsGone, TestAnEditWithdrawalNamesTheRolesOfTheVersionOfTheAgreementsDigest, TestStandingGivePostMentionsEveryRoleOfByOnceAndSaysWhatTheyMayDo, TestStandingGivePostNamesARoleWithNoBotPlainly, TestStandingGivePostSaysHowToWithdrawAndOrdersNoWithdrawCard, TestStandingWithdrawnByAnEditMentionsTheRolesInTheThreadOfTheCard, TestStandingNotesSpeakRussianToo, TestARoleNamedLikeEveryoneIsNeverMentionedAsEveryone; `mattermost-plugin/server/consent_answers_test.go` TestTheOldStandingRouteIsGone; `tests/test_plan_request.py` AskStanding

#### Scenario: the mandate, the journal and the permission page
- **WHEN** a listed role's run of a concept with `go: none` and a standing agreement is running and a person opens its permission page and its run page
- **THEN** the mandate covers the step's command naming the agreement, the run keeps `standing_id`, its `go-pressed` line names the agreement, the page `/permission/<id>` and `GET /api/v1/permissions/{id}` show it and its runs, and a bad or unknown id is 400 or 404
Test: `mattermost-plugin/server/mandate_test.go` TestMandateFromTheStandingAgreementOfAGoNoneRun; `mattermost-plugin/server/standingcard_test.go` TestStandingRunRemembersTheStandingAgreementAndThePermissionPageShowsItsRuns; `mattermost-plugin/webapp-test/main.test.js`; `tests/test_plan_links.py` Standing, `tests/test_plan_autorun.py` Standing, `tests/test_plan_trigger_format.py` Tags

### Requirement: An edit that ends a standing agreement asks again at once, with one card per playbook and one reminder

A new version through the publish route or the git import (every caller of `withdrawStanding`) that ends an ACTIVE standing agreement SHALL order the consent card (`on`) of the new version at once, in the thread where the withdrawal is told; an expired or by-hand withdrawn agreement SHALL order nothing.
One post, not two: the consent card SHALL be drawn first and then one message SHALL be posted in that thread: it SHALL say that the new card is above with its link (`permalink`) and the link of the diff between the agreed version and the new one (`?v=<new>&from=<agreed>&open=changes` of the playbook page when the site is known), or, when no card was ordered, say in words why (nobody can press it, the block cannot be read, no block any more, or the draw failed) and what to run (`aipb playbook autorun-ask <name>`); when the re-ask order insert loses to another call, the post SHALL instead say in one sentence that a card for the playbook was just ordered by another call and that the open card is the one `aipb playbook autorun-ask <name>` gives back (not that no card was ordered).
A failed draw SHALL never fail the publish and SHALL not promise a card.
One card per playbook: a second edit while an open consent card exists SHALL close it (and finish its order) and order the card of the newest version — the trigger is an active agreement ended OR an open consent card closed (there is no active agreement then); an edit to a digest that has an active agreement SHALL order nothing.
The read-decide-write of the publish/edit, its re-ask and the card route SHALL be serialized per playbook (a lock in the process); a late withdrawal of an older version SHALL do nothing when a newer version exists; the order row of the card SHALL be inserted before the card row, and a drawn card whose order insert loses SHALL be closed, with nothing kept (`409`, or the open card with `200 existing: true` when it can be read).
`POST /api/v1/playbooks/{name}/standing/card` with `state: on` while an open consent card of the same digest exists SHALL answer `200` with that card and the same fields (`playbook, state, card, link, digest, term_secs, term`) and `existing: true`, ordering no second card; a new card answers `existing: false`.
`aipb playbook autorun-ask <name>` SHALL say that a card of the same digest is open already and link it.
The card SHALL be ordered after the version is stored, with no network call under a store lock.
`min(2 h, half the card's life)` after a consent card was ordered (one hour for the default two-hour card, two hours for a card of four hours or more), if it is still open and its digest is not agreed, the plugin SHALL post once in the same thread a reminder mentioning the approvers the card was addressed to and the roles of `by:` (as `roleList` resolves them), with a link to the card; never a second reminder for the same card.
The state SHALL be kept in the ordered cards (`standing-ask`, `standing-remind`) without a migration, so it survives a restart, and the reminder SHALL be claimed in the store so that two nodes do not post twice.
An order of kind `standing-ask` whose card row is not inserted yet SHALL be skipped for a short grace (5 minutes) and finished only when older, so a tick between the two writes does not kill the reminder of a live card.
A pressed, closed or expired card, or an agreed digest, SHALL get no reminder.
Nothing is agreed without the press (Decision 7).
The plugin's phrases SHALL be in both languages (`Lang`).

#### Scenario: an edit ends the agreement and asks again at once
- **WHEN** the standing agreement of a concept is active and a new version changes the concept, an include or a file (published or imported from git)
- **THEN** the old agreement is withdrawn, the consent card of the new version is ordered in that thread, one post tells the roles, says the new card is above with its link and the diff link (or why there is none and what to run), and no run passes until a person presses it; the git import does the same, a late older withdrawal and concurrent publishes leave the newest card and its post
Test: `mattermost-plugin/server/reask_test.go` (TestAnEditThatEndsAnActiveStandingOrdersTheNewCardAtOnceInOnePostWithTheDiffLink, TestAnEditOrdersNothingWhenTheAgreementIsExpiredOrWithdrawnByHand, TestASecondEditWhileTheReaskCardIsOpenClosesItAndOrdersTheNewestVersion, TestAutorunAskOnGetsTheOpenCardBackAndTheCliLinksIt, TestAnEditThatCannotOrderTheCardSaysWhyAndWhatToRunAndStillPublishes, TestTheReAskNotesSpeakRussianToo, TestTwoConcurrentPublishesLeaveTheNewestVersionWithItsCardAndItsPost, TestTwoConcurrentStandingCardOpenRequestsOrderOneCard, TestACardWhoseOrderInsertLosesIsClosed, TestAReaskWhoseOrderInsertLosesSaysACardWasJustOrdered, TestAnOlderVersionWithdrawDoesNotDisturbTheNewestCard, TestTheGitImportOrdersTheReAskCardAndPostsOneMessage); `tests/test_plan_request.py` (AskStanding.test_an_open_card_of_the_same_digest_is_got_back_and_the_cli_links_it); `tools/go-mutations-plugin.json`, `tools/mutations-playbook-plugin-run.json`

#### Scenario: one reminder before the card ends
- **WHEN** a consent card stays open `min(2 h, half its life)` after it was ordered (one hour for the default two-hour card, two hours for a card of four hours or more), across a restart or seen by two nodes
- **THEN** one post in its thread mentions the approvers it was addressed to and the roles of `by:` and links the card, never a second; a pressed, closed or expired card or an agreed digest gets none
Test: `mattermost-plugin/server/reask_test.go` (TestTheReAskCardIsRemindedOnceAfterTwoHoursToApproversRolesAndTheCard, TestTheReAskCardWithTheDefaultLifeIsRemindedAfterHalfItsLife, TestTheReminderWaitsForACardRowInsertedAfterItsOrder, TestAnOldOrderWhoseCardRowNeverAppearsIsFinished, TestTheReAskReminderIsNotSentForAPressedClosedOrExpiredCard, TestTheReAskReminderSurvivesARestartAndTwoNodesPostOnce); `tools/go-mutations-plugin.json`

### Requirement: The plugin checks the roles of by: when the playbook goes to it

`GET /api/v1/playbooks/{name}/roles?names=<a,b,...>` SHALL answer, for a bot caller, 1 to 50 names and a playbook name, whether the authority check of the playbook's owner (`authorityBookOf`) accepts each: per name `known` and, when not known, a short reason (`no such account`, `a person`, `a bot of another owner`).
It SHALL be a bot-only read route: a person or an account that is not a bot answers 403; an existing playbook follows the same access rule as the other bot reads (a caller who may not publish it learns nothing, 403); for a new playbook the owner is the calling bot's owner; an empty list, more than 50 names, an empty name or a name over 64 characters or outside the role-name characters answers 400; a failed lookup — the account, the bot list or any `GetBot` lookup of the caller's, the owner's or the named account's bot — answers 503, never a reason, on strict lookups, and the next call after the server recovers answers normally.
`aipb playbook check`/`show`/`concept_problems` SHALL let the plugin's answer decide for the `by:` roles when the playbook goes to a plugin (it is shared, or the ai-most default connection the share would use is set), and SHALL NOT ask ai-most for them; when the plugin has no such route (404 of an older plugin) or does not answer, the local check stays as today but an unknown role SHALL be a WARNING naming that the plugin could not be asked, because the plugin checks again at the request, printed to stderr in the existing warning style (`aipb playbook: WARNING: …`) wherever the check runs — `concept_problems` and its callers, `plan.problems` (check, ask/approve), `run_problems`, `evaluate`, `aipb playbook check` and `show` (once) and `share` before sending; with no connection it stays exactly as today.
The call SHALL go through `src/aipb/bridge.py` only.
A person of `playbook.people` in `by:` SHALL stay an error.
The check of step actors is not changed by this requirement.

#### Scenario: a role known to the plugin and not to this machine
- **WHEN** the playbook goes to the plugin and a name of `by:` is a bot on the chat server that this machine's ai-most does not know (or the plugin refuses one this machine knows)
- **THEN** the plugin's answer decides, ai-most is not asked for `by:`, and a person of `playbook.people` stays an error
Test: `tests/test_plan_autorun.py` (RolesOfByFromPlugin), `tests/test_bridge.py` (RoleCheck); `mattermost-plugin/server/roles_check_test.go` (TestTheRoleCheckRouteSaysWhetherTheAuthorityCheckAcceptsEachName, TestTheRoleCheckRouteAnswers503WhenALookupFails, TestTheRoleCheckRouteAnswers503OnATransientGetBotFailureAndThenRecovers, TestTheRoleCheckRouteRefusesABadListAndABadName); `tools/mutations-playbook-autorun.json`, `tools/mutations-playbook-bridge.json`, `tools/go-mutations-plugin.json`

#### Scenario: the plugin cannot be asked
- **WHEN** the playbook goes to the plugin but the plugin has no roles route or does not answer, and `by:` names a role this machine's ai-most does not know
- **THEN** the local check refuses other problems as before and the unknown role is a warning that the plugin could not be asked and checks again at the request
Test: `tests/test_plan_autorun.py` (RolesOfByFromPlugin.test_no_route_or_no_answer_falls_back_to_the_local_check_with_a_warning, RolesOfByFromPlugin.test_check_and_show_print_the_plugin_warning_once, RolesOfByFromPlugin.test_plan_problems_and_concept_problems_print_the_warning_to_stderr, RolesOfByFromPlugin.test_share_prints_the_plugin_warning)

### Requirement: A grant lets a role run a set of playbooks for a term and has its own page

A grant SHALL give a role (the username of the role's bot) the right to start autorun runs of a set of playbooks for a term, above the standing agreement of one playbook: a set is a folder (`folder`: `path.Match(value, SourcePath)` of the latest version; a non-git playbook never matches), a tag (`tag`: exact match in the `tags:` of the latest version's concept) or a list of names (`names`: at most 32, trimmed, sorted), and only unarchived playbooks with a latest version and a readable `autorun:` block are in it.
At the time the card is ordered the server SHALL snapshot the set — each playbook's name, latest concept digest and title — and keep the snapshot's digest (`set_digest`, sha256 of the sorted `name:digest` lines) on the card and in its spec; a grant SHALL cover a playbook only while the latest digest equals the snapshot item, so an edit withdraws the grant (D77) and a playbook that appears later is not covered.
`POST /api/v1/grants/card` with `{"state": "on"|"off", "role", "kind", "value", "term", "thread", "grant"}` SHALL be accepted only from a bot, and for `on` only from the role's own bot (`u.Username == role`); `term` SHALL be a duration `^[0-9]+[mhd]$` from 1 second to 7 days; an empty set SHALL be 409, a duplicate active grant of the same selector SHALL be 409, and the consent card SHALL go to the Confirmers who are on the `Approvers:` line of every playbook of the set (sorted; none is 409 "nobody may give this right: no confirmer approves every playbook of <kind>:<value>"), the withdraw card to every Confirmer.
The consent card SHALL be a confirmation card or an ask card whose options are the term ladder of the term (`tests/vectors/standing-terms.json`), its command line SHALL be `grant playbooks to <role> <kind>:<value> term <label> set <set_digest[:12]>` (withdrawal: `withdraw the grant of playbooks to <role> <kind>:<value> grant #<id>`, `tests/vectors/grant-lines.json`), and its `TTL` SHALL be `cardTTL()` with `Agreement: true`.
A press of the consent card SHALL count only from a Confirmer who is on the `Approvers:` line of every playbook version in the snapshot (logins compared in lower case; a version with no such line falls back to its owner, as for the standing agreement), and its refusal SHALL say "<login> is not among the approvers of playbook <name>" for the first playbook by name that lacks the person; the press of the withdraw card SHALL count from any Confirmer.
A press SHALL be accepted only from a person who is a Confirmer, on the card the plugin ordered with the unchanged ask fields or confirmation record; before giving, the server SHALL recompute the snapshot and compare it with the card's `set_digest` — a changed set closes the card, says in the thread that the set changed and gives nothing.
On `on` the plugin SHALL keep the grant with its snapshot items, close the selector's other cards, order no withdraw card (D82) and post in the thread, as its first line, the role by its bot's `@login` (once) saying what it may do now, then the right, its giver, term, until, how to withdraw it (`aipb playbook grant-ask --off <id> --thread <the grant's thread>`, with the real thread) and the grant page link; the withdraw ask card (`TTL` `min(term, one week)`) whose context is `withdrawGrantLine(role, kind, value, id)` and a question, whose one part names the right, its giver, term, until and set, and whose two options are `keep the grant` first and recommended (`rec` 1) and `withdraw the grant now` second with the pair of explanations, SHALL be ordered only by `grant-ask --off` (the give post names it with the real thread) or by `POST /api/v1/grants/{id}/withdraw-request`, which a Confirmer asks from the grant page ("Request withdraw"), with the same rules as for a standing agreement, and the page view offers it (`may_withdraw`) only while `Confirmers` names someone (own thread, one open card, `TTL` `min(until - now, one week)`, `may_withdraw` and `withdraw_open_card` in the page view); a withdrawal of the grant (the card, or an edit of a playbook of its set) SHALL be told in its thread with the same first line saying that the role may no longer ask for runs; an answer of `keep the grant` SHALL change nothing, forget the card row and say in the thread who kept it, an answer of `withdraw the grant now` SHALL withdraw the grant (`withdrawn_why` names the presser), close the cards and say so in the thread; a withdraw ask card whose question, context, options, explanations or recommendation does not match the recomputed spec SHALL give nothing, and an old confirmation withdraw card SHALL still be accepted on its confirmation record.
A request by a listed role SHALL be accepted when a current standing agreement of the digest is held or a current grant of the role covers `(playbook, digest)` (the standing agreement first: `standing_id`, else `grant_id`); the refusal SHALL name `aipb playbook grant-ask`.
The marks of a run SHALL pass while a current standing agreement of its digest or a current grant of its role covering the digest exists; an expired or withdrawn grant SHALL refuse with 409 `agreement-ended` ("the grant #%d for role %s has expired (term %s): a person gives it again" / "was withdrawn").
The mandate of a `go: none` run with `grant_id` SHALL come from that grant and name it, its giver, term and until in `why`; an expired or withdrawn grant SHALL refuse it.
The `go-pressed` line of a `go: none` run under a grant SHALL name the grant, its giver, term and until.
A grant SHALL end for good when a playbook of its snapshot is edited (D77): a new version whose concept digest differs from the snapshot's withdraws it at once; a version counts as an edit when its number is above the snapshot's, and a grant without the snapshot's number is judged by its latest version and the versions shared after it was given (`withdrawn_why` "withdrawn by an edit of <name>"), closes its cards and says so in its thread, and wherever a grant is read a grant whose snapshot holds a playbook that has a later version, shared after the grant was given, with another concept digest, or whose latest version has another digest, SHALL read as withdrawn by that edit and the withdrawal SHALL be kept at the first read, so a revert to the old text, a lost eager step or a grant given on a stale snapshot does not leave the right standing; a grant that cannot be checked against edits SHALL authorize nothing and read as withdrawn with "cannot be checked against edits", without being written; the clock's own path does not judge grants; a run under it stands at its next mark; a version that keeps the concept digest (a change of the default values) SHALL keep the grant.

Test: mattermost-plugin/server/consent_answers_test.go TestGrantIsWithdrawnForGoodByAnEditOfAPlaybookOfItsSet, TestGrantGivenOnAStaleSnapshotIsWithdrawnAtOnce, TestGrantThatAnEagerWithdrawMissedIsWithdrawnAtTheFirstReadAndARevertDoesNotReviveIt, TestOneEditWithdrawsTheGrantsOfSeveralRoles, TestGrantGivenWithEditAndRevertInTheSameSecondStaysWithdrawn, TestAGrantThatCannotBeCheckedAgainstEditsAuthorizesNothingAndIsNotWithdrawn, TestTheMandateUnderAGrantThatAnEditAndARevertEndedIsRefused, TestTheRunsListReadsARunUnderAGrantThatAnEditEndedAsWithdrawn, TestTheGrantListAndTheCardOrderReadAGrantThatAnEditEndedAsWithdrawn, TestAGoPressDoesNotBeginARunUnderAGrantThatAnEditEnded, TestTheRunsListReadsTheGrantsInFewQueries, TestAGrantWhoseVersionsCannotBeReadAuthorizesNothingAndItsPageSaysWithdrawn, TestAGoPressDoesNotBeginARunWhoseGrantCannotBeCheckedAgainstEdits, TestGrantWithdrawnByAnEditTellsItsThreadEvenWithoutCardRows, TestAGitVersionThatEditsAConceptWithdrawsTheGrantOfItsSet

Migration 17 SHALL add `aipb_grant`, `aipb_grant_item`, `aipb_grant_card` and `aipb_run.grant_id`.
`GET /api/v1/grants[?role=<role>]` SHALL list grants newest first with their items, and `GET /api/v1/grants/{id}` SHALL add the items' playbook links and the runs of the grant; the page `/plug/ai-playbooks/grant/<id>` SHALL show the grant, its set and its runs, and the run page SHALL link "under the grant #N" when `grant_id` is set.
`aipb playbook grant-ask --role <role> (--tag <t> | --folder <glob> | --name a,b,...)
--term <dur> --thread <post>` SHALL order the consent card and print the ladder, the set and the link; `aipb playbook grant-ask --off <id> --thread <post>` SHALL order the withdraw card; `aipb playbook grants [--role <role>]` SHALL list the grants.

#### Scenario: a tag grant gives the right, a run starts under it and the withdraw card ends it
- **WHEN** a role's own bot orders an `on` card for a tag with a 12h term, a Confirmer presses ✅, the role requests an autorun run of a playbook in the set, then presses ✅ on the withdraw card
- **THEN** the grant keeps the snapshot of the set, the run carries `grant_id` and starts under the grant, the thread names the right and links `/grant/<id>`, and the withdraw card's press withdraws the grant and closes the cards
Test: mattermost-plugin/server/standing_notify_test.go TestAConfirmerRequestsTheWithdrawCardOfAGrantAndItLivesTheRestOfTheTerm, TestGiveGrantPostNamesTheRealThreadInTheCommand, TestGrantGivePostMentionsTheRoleSaysHowToWithdrawAndOrdersNoWithdrawCard, TestGrantWithdrawnByAnEditMentionsTheRole, TestGrantNotesSpeakRussianToo; mattermost-plugin/server/grants_test.go TestGrantCardByTagGivesTheRightOrdersWithdrawAndARunStartsUnderIt, TestGrantWithdrawAskCardKeepsTheGrantOnOptionOne, TestGrantOldConfirmWithdrawCardStillWithdraws, TestGrantWithdrawAskCardRefusesATamperedSpec, TestGrantSelectorsFolderTagAndNamesAndTheSnapshotFollowsAnEdit; mattermost-plugin/webapp-test/main.test.js

#### Scenario: only the role's bot asks and only a Confirmer presses
- **WHEN** another bot orders the card, a stranger or a bot presses it, or the ask card's options or question differ from the ladder of the term
- **THEN** the request is refused with 403 or a 400/409, a refused press changes nothing, and a short term under 30m is asked on a confirmation card
Test: mattermost-plugin/server/grants_test.go TestGrantConfirmCardForAShortTermAndOnlyARoleBotAsksAndOnlyAConfirmerPresses, TestGrantCardPressNeedsAnUnchangedAskCardAndTheRightConfirmer, TestGrantPressCountsOnlyFromAnApproverOfEveryPlaybookOfTheSet, TestGrantConfirmCardPressNeedsAnApproverOfEveryPlaybookToo, TestGrantCardAddressesAreTheConfirmersApprovingEverythingAndNobodyIs409, TestGrantWithdrawStaysOpenToAnyConfirmer, TestGrantWithoutApproversTheOwnersPersonIsTheApprover, TestGrantOfAGitPlaybookWithoutApproversHasNoGiverAndIs409, TestGrantApproversAreComparedInLowerCase

#### Scenario: an edit withdraws the grant and a changed set closes the card
- **WHEN** a playbook of the set is edited after the card was ordered and a person presses the card
- **THEN** the recomputed snapshot differs from `set_digest`, the card is closed, the thread says the set changed, and no grant is kept
Test: mattermost-plugin/server/grants_test.go TestGrantCardWithAChangedSetIsClosedAndGivesNothing, TestGrantSelectorsFolderTagAndNamesAndTheSnapshotFollowsAnEdit

#### Scenario: the grant expires in the middle of a run and the mandate names it
- **WHEN** a `go: none` run under a grant has its grant expire, its actor marks a step, and its actor asks the mandate before and after
- **THEN** the mark is refused with 409 `agreement-ended` naming the grant and its term, the mandate is `ok: false`, the `go-pressed` line and the mandate name the grant, its giver, term and until, and after a new grant covers the digest the mark passes
Test: mattermost-plugin/server/grants_test.go TestGrantExpiresMidRunStandsAndTheMandateAndGoPressedNameTheGrant; mattermost-plugin/server/store_trigger_test.go; mattermost-plugin/server/pg_test.go

#### Scenario: the CLI orders the cards and lists grants
- **WHEN** a role's bot runs `aipb playbook grant-ask` for a tag, a folder or names, for `--off <id>`, or `aipb playbook grants`
- **THEN** the card route is called with the selector, term and thread (or the grant id), the ladder, the set and the link are printed, the list filters by `--role`, and usage errors exit 2 without a call
Test: tests/test_plan_request.py GrantAsk; tests/test_vectors.py GrantLines

### Requirement: A run that waits for its go is withdrawn by the bot that asked for it
A run of the plugin that waits for its go (`requested`) SHALL be withdrawn by the bot that asked for it, with no card of a person, through `POST /api/v1/runs/{run}/withdraw` with the body `{"why": "…"}` (that field only, nothing after the object; one line of 1 to 200 characters).
The account SHALL be a bot whose login equals `requested_by` of the run, case ignored; another bot (of the same owner too) and a person SHALL be refused with 403, and a run a person started with Start (its `requested_by` is the person's login) goes only on the person's card.
The withdraw SHALL refuse a mirror run, a run that is over, a run whose phase is not `requested` (queued, running, stood) and a bad reason or body.
On the withdraw the run SHALL be in the final state `cancelled`, with a `cancelled` journal line naming the bot's login and the reason and no press record, its go card (and stand card, if any) closed, all its clocks removed (a go card held for the quiet hours is not ordered later), the thread saying "Run <id> was cancelled by @<bot> before its go: <why>", and its lock untouched; a late go press starts nothing and a mark is refused.
`aipb playbook cancel <run-id> --why "<…>"` on a run in `requested` SHALL first ask the withdraw route, print that the run is cancelled on the server and order no card on 200, and order the person's card as before on a refusal.

#### Scenario: the bot that asked withdraws a requested run
- **WHEN** the bot that asked for a run in `requested` (an autorun request) posts its reason to `POST /api/v1/runs/{run}/withdraw`
- **THEN** the answer is 200 with `state` `cancelled`, `by` the bot's login and the reason; the run is `cancelled`, its go card is closed, its clocks are gone, the thread says so, and a late go press or a mark changes nothing

#### Scenario: who may withdraw
- **WHEN** another bot (of the same owner too), a person, or the owner's bot on a run a person started with Start tries to withdraw a run that waits for its go
- **THEN** the answer is 403 and the run stays `requested`

#### Scenario: a run that has begun or is over
- **WHEN** the withdraw names a queued, running or stood run, a run that is over, or a mirror run, or the reason or body is bad
- **THEN** the answer is 409 or 400 and the run is unchanged
Test: `mattermost-plugin/server/lifecycle_test.go` (TestWithdraw*), `tests/test_plan_lifecycle.py` (Cancel); `tools/go-mutations-plugin.json`, `tools/mutations-playbook-lifecycle.json`

### Requirement: The actor of a step may pause its reminders for a while
The actor of a step SHALL be able to pause the reminders of that step (the nudges of a ready step or of an overdue holder and the stand that ends the chain) for a while, so that a clean turn of its session is not taken over by a turn a reminder's mention starts, through `POST /api/v1/runs/{run}/pause` with the body `{"step": "…", "why": "…", "for": "30m"}` (those fields only, nothing after the object; `why` one line of 1 to 200 characters; `for` a number and `m` or `h`, from 1m to 4h).
Only the bot that is the actor of the step SHALL pause it (`actorOf`, as for a mark): a person, another bot and a step of a person SHALL be refused with 403, a mirror run and a run whose phase is not `running` with 409, an unknown step with 404, and a bad step, reason, duration or body with 400; no line SHALL be written on a refusal.
On the pause the plugin SHALL write a `nudges-paused` line with `by` the actor, the step, `why` the reason and `value` the time until which the reminders are paused (the SHA of the run), leaving the run's state, its clocks and its lock untouched; the timeline SHALL show it as "reminders paused" with who and why.
In the chain of a ready step and of an overdue holder a pause SHALL hold the row until that time — neither a nudge nor the stand — without resetting the count of nudges, and after it the chain SHALL go on from the same row; a pause SHALL hold the stand at the end of the chain too; a mark of the step newer than the pause SHALL supersede it, and a later pause SHALL replace an earlier one.
`aipb playbook pause <run-id> <step> --why "<…>" --for <30m|1h>` SHALL check the run id, step, reason and duration before any HTTP call, send the route, print that the reminders of the step are paused on the server on 200 and print the refusal on any other answer; a local playbook SHALL be refused with no reminders to pause.

#### Scenario: the actor holds the nudges and the stand
- **WHEN** the actor's bot pauses step 0100-pre of a running run for 30m and clock ticks come before the end of the pause
- **THEN** the answer is 200 with the run, step, `paused_until`, `for`, `by` and `why`; no nudge and no stand is posted or written while the pause lasts; the `nudges-paused` line carries the step, the actor, the reason and the end of the pause; the timeline says "reminders paused"
Test: `mattermost-plugin/server/pause_test.go` (TestPauseTheActorHoldsTheNudgesAndTheStandForAWhile, TestPauseTheHolderChainAndTheStampOfTheStep)

#### Scenario: after the pause the chain goes on
- **WHEN** the pause ends with no mark of the step
- **THEN** the chain of a ready step or of an overdue holder goes on from the same count of nudges and reaches its stand
Test: `mattermost-plugin/server/pause_test.go` (TestPauseTheActorHoldsTheNudgesAndTheStandForAWhile, TestPauseTheHolderChainAndTheStampOfTheStep)

#### Scenario: who may pause and what is refused
- **WHEN** a person, another bot, a bot naming a step of a person or of another actor, a mirror run, a run that is not running, an unknown step or a bad step, reason, duration or body asks for a pause
- **THEN** the answer is 403, 409, 404 or 400 with the reason named, and no line is written
Test: `mattermost-plugin/server/pause_test.go` (TestPauseWhoMayAndWhatIsRefused); `tests/test_plan_run_marks.py` (Pause)

#### Scenario: a mark supersedes a pause
- **WHEN** a mark of the step is newer than the pause, or one pause follows another
- **THEN** the old pause no longer holds the chain and the later pause is the one that counts
Test: `mattermost-plugin/server/pause_test.go` (TestPauseAMarkOfTheStepSupersedesIt, TestPausedUntilReadsTheLatestPauseAfterTheLastMark); `tests/test_plan_run_marks.py` (Pause); `tools/go-mutations-plugin.json`, `tools/mutations-playbook-run-marks.json`

### Requirement: A playbook that starts itself names the conditions of its start
A concept SHALL carry the conditions of a start that happens on its own in a `start:` block of its own text, outside the table and the `playbook` fence, in the concept file itself (not in an include); the block SHALL be part of the concept and its digest.
The block SHALL have one or more `on:` lines — each one line of prose of 1 to 200 characters with no control character — and exactly one each of `for:` (how long the condition must hold before a run starts), `within:` (how old an observation of the condition may be) and `repeat:` (how long the playbook starts no run on its own after one); each duration SHALL be `N<m|h|d>` from 1m to 7d.
The tool and the plugin SHALL read the block into the same result or the same errors (`start: more than one start: block`, an unknown line, a line given twice, an empty or too long or control-character `on:`, a missing line, a bad duration), and SHALL refuse a `start:` block without an `autorun:` block in the same concept and a `start:` block in an include; a `${…}` in the block SHALL stay refused by the position rule.
A concept with a `start:` block SHALL NOT be agreed by the local verb `/playbook autorun` (it points to sharing and the standing agreement card), and a local autorun SHALL refuse it (only the plugin checks the conditions under a standing agreement).
A role's request for a run of a concept with a `start:` block SHALL name its condition: `on` (1..the number of conditions), `since` in seconds how long the condition has held and `seen` in seconds how long ago it was seen.
The plugin SHALL refuse a request by a person's Start that names a condition, a condition named for a concept without the block, a missing or out-of-range `on`, a missing `since` or `seen` or a negative time (400), and a `since` shorter than `for` or a `seen` longer than `within` (409).
After one run the playbook started on its own, the plugin SHALL refuse another start on its own inside `repeat` with 409, whichever condition is named, and create no run; the repeat SHALL be judged in the same step as the insert under the playbook's lock.
The run SHALL keep its condition (`on`), its `run-requested` line SHALL carry `start condition <n>: <the on: line> (held <since>, seen <seen> ago)` as the timeline's text, and the standing agreement view and card SHALL name the conditions and durations (`on`, `for`, `within`, `repeat`).
`aipb playbook run` and `aipb playbook new --run` SHALL take `--on <n> --since <dur> --seen <dur>`, check them before any HTTP call, refuse them on a local run, and print the plugin's refusal as it said it.

#### Scenario: a start condition is named
- **WHEN** a listed role asks for a run of a concept with a `start:` block, naming condition 1 with `--since` at least `for` and `--seen` at most `within`
- **THEN** the run is created with its condition kept, its request line names the condition and the two times, and the standing agreement view names the conditions and durations
Test: `mattermost-plugin/server/start_test.go` (TestStartAValidRequestNamesTheConditionAndIsRecorded, TestStandingViewNamesTheStartConditions); `tests/test_vectors.py` (StartConditions); `tests/test_plan_run_request.py` (test_the_start_condition_flags_travel_in_the_body)

#### Scenario: a condition too young or too stale, or a bad request
- **WHEN** a role's request names no condition, an `on` outside the range, a missing or negative `since` or `seen`; or the condition has held shorter than `for` or was seen longer ago than `within`
- **THEN** the plugin refuses it with 400 or 409 naming the reason and creates no run
Test: `mattermost-plugin/server/start_test.go` (TestStartAMissingConditionIsRefused400, TestStartTooYoungOrTooStaleIsRefused409); `tests/test_plan_run_request.py` (test_bad_start_flags_are_usage_errors_before_any_call); `tests/test_plan_request.py` (test_bad_start_flags_are_usage_errors_before_any_call)

#### Scenario: repeat holds every other start on its own
- **WHEN** a run of the playbook started on its own and a listed role asks for another on any condition inside `repeat`, and then asks after the window
- **THEN** the request inside the window is refused with 409 naming the run and the repeat, no run is created, a person's Start still passes, and after the window the request is created
Test: `mattermost-plugin/server/start_test.go` (TestStartRepeatHoldsEveryOtherStartOnItsOwn)

#### Scenario: a person's Start names no condition, and a concept without autorun
- **WHEN** a person's Start names a start condition, a role names one for a concept without a `start:` block, or a concept has a `start:` block but no `autorun:` block (or an unreadable one)
- **THEN** the request is refused (400 or 409) with the reason named, and no run is created; the standing agreement of the last is refused too
Test: `mattermost-plugin/server/start_test.go` (TestStartAPersonsStartNamesNoCondition, TestStartAConceptWithNoStartBlockTakesNoCondition, TestStartNeedsAnAutorunBlock, TestStartTheConceptStartBlockUnreadableIsRefused409)

#### Scenario: the tool refuses a local start and a start block in a bad place
- **WHEN** a concept has a `start:` block without an `autorun:` block, has one in an include, or a value in the block; or a local autorun or the person's verb is asked for a concept with a `start:` block, or a local run is given the start flags
- **THEN** check, the local autorun, the person's verb and the CLI refuse with the reasons named and create nothing
Test: `tests/test_plan_autorun.py` (StartConditions); `tests/test_plan_request.py` (test_start_flags_on_a_local_run_are_refused); `tools/mutations-playbook-autorun.json`, `tools/mutations-playbook-run-request.json`, `tools/go-mutations-plugin.json`

### Requirement: The phrases the plugin puts into chat follow the Lang setting
The plugin SHALL have a setting `Lang` (`ru` by default, `en`; an unknown value gives `ru`): the phrases its own bot puts into chat for people — the human fields of the cards it orders (a confirmation card's `do`, `why`, `steps`, `keeps`, `rollback`; an ask card's `title`, `text`, `options`, `explain` and the human line of `context`), the notes it posts in the thread, and the reminders, nudges, stand and lapse notices of its clocks — SHALL be in that language from one table of phrases (`mattermost-plugin/server/lang.go`: id -> `en` / `ru`, as `src/aipb/lang.py` after D27).
An unknown language SHALL give `ru`; a missing Russian translation SHALL give English, never an error; `Lang` SHALL be trimmed and compared without case.
What SHALL stay as it is in every language: the command lines of cards (`commands`, which the press is checked against), identifiers (run ids, playbook names, digests, logins, paths, links), the words a playbook's author wrote, log lines, API errors and refusals, web pages, the settings schema and what ai-most itself draws.
Russian card fields SHALL follow the same ai-most limits as English ones: a confirmation card `do` at most 160 characters and `why`, `keeps`, `rollback` at most 300; an ask card title at most 300 characters in one line, at least two options of at most 40 characters, one explanation line per option and `rec` in range; a card that does not fit is refused as before.
A press SHALL be accepted on a card drawn in either language, whatever `Lang` says when it is pressed: the recomputed confirmation titles and the recomputed ask-card options, explanations and recommendation match the English or the Russian form, while the command lines stay English.
A thread note or a reminder SHALL be in the language `Lang` has when it is posted; the journal's reasons stay English.

#### Scenario: Russian cards, notes and reminders
- **WHEN** `Lang` is `ru` and the plugin orders a go, agreement, re-agreement, stand, cancel, archive, standing agreement or grant card, or posts a thread note, a ready notice, a reminder or a nudge
- **THEN** the card's human fields, the thread note and the notice are Russian, while the card's command line, ids, logins and links stay as written

#### Scenario: Russian by default and for an unknown language
- **WHEN** `Lang` is empty, `ru` or any other value than `en`
- **THEN** every phrase is the Russian one, while a missing Russian translation or an unknown phrase gives English or the id itself, never an error

#### Scenario: English when Lang is en
- **WHEN** `Lang` is `en` (any case, spaces around)
- **THEN** every phrase is the English one

#### Scenario: a press is taken in either language
- **WHEN** a card was ordered while `Lang` was `ru` and is pressed after `Lang` became `en`, or the reverse, for a confirmation card, a standing or grant term ladder card, or a withdraw ask card
- **THEN** the press is accepted and the act is carried out, and command lines remain English in both languages

#### Scenario: Russian card limits
- **WHEN** a Russian card is built, including with a long playbook name or a long goal
- **THEN** its fields obey ai-most's limits as the English card does, and a card whose Russian `do` does not fit is refused
Test: `mattermost-plugin/server/lang_test.go` (TestChatTextTableHasBothLanguagesWithTheSamePlaceholders, TestTrInFallsBackToEnglishAndNeverFails, TestSettingsNormalizeLang, TestRussianCardsPassAiMostLimits, TestStandingAndGrantAskCardsMatchBothLanguages, TestCardTitlesAreAcceptedInBothLanguages, TestRussianStandingCardsThreadNotesAndPressAcrossLanguages, TestRussianTermAskCardIsAcceptedAfterTheLanguageChanges, TestRussianGrantCardsThreadNotesAndPressAcrossLanguages, TestRussianGoCardReminderAndAnnounce, TestRussianAnnounceAndReadyNotice, TestUnknownLangIsRussianCard, TestEnglishLangSettingGivesEnglishCard, TestPluginWithoutLangSettingSpeaksRussian, TestRussianCommandStringsStayEnglish); `tools/go-mutations-plugin.json`

### Requirement: A run lives in the plugin: a template is shared once and every run brings its own values
A concept shared with no values file is a template: its text is the concept with the includes spliced in and the placeholders left as written, the plugin builds the same text from the stored files, and its agreement is the agreement of that text; the page labels it a template and the Start form names its placeholders.
A run of a template needs all its values, and a person's Start may carry values for any version that has a concept, with no `autorun:` block: they may not change the concept's headers, step ids, who or after, each is one plain line (no secret name, no empty value), and the go card names every value.
A bot still asks only through an `autorun:` block, and a version with no concept takes no values.
`new --from` refuses a file with `# include:` lines and names the concept way; `new --run` and `case` of a shared playbook are refused without `--local "<why>"`, and a playbook never shared or a plugin that cannot be asked goes on locally with one line that says the plugin is the default.

#### Scenario: a template is shared and a Start brings values
- **WHEN** a concept with `${HOST}` and `${TAG}` is shared with no values, a person agrees it, and an approver presses Start with HOST and TAG
- **THEN** the run is made from the concept with those values and its go card names `HOST=… TAG=…`; a Start with TAG missing is refused with `the template <name> needs values: TAG`

A run whose values came from a person's Start always gets a go card on the edge, whatever `Go:` says.
The values may not hold Unicode format characters and are at most 4000 characters together; the command block of the go card holds the line with the hash, one quoted value to a line, and what the values do (the steps that run with their rendered `do`, the steps left out, the values that differ from the agreed ones), folded to a link when it is long.
A concept with values takes the whole set or none; a template (a concept with a placeholder and no values) is never run, agreed or handed out locally, and `check` lists its placeholders; a concept with no placeholder is an ordinary playbook.
The card hides the secret values before any text is cut, puts the steps left out first and folds the steps that run last, and keeps the link to the full text outside the code block; values hold no invisible or combining character.
The reason of `--local` has at least 10 characters and is told in the playbook's thread; the plugin is asked by the concept's name, and a concept equal to a shared one counts as that one.

#### Scenario: a local run of a shared playbook says why
- **WHEN** `aipb playbook new --run <dir>` names a concept whose playbook is shared and the plugin answers
- **THEN** it is refused unless `--local "<why>"` is given, and the reason is the first line of the run's journal

Test: `mattermost-plugin/server/template_test.go` (TestTemplateShareKeepsThePlaceholdersAndHoldsNoValues, TestTemplateShareRefusesTheTextOfOtherFiles, TestTemplateRunNeedsAllItsValues, TestStartWithValuesMakesTheRunOfTheTemplateAndTheGoCardNamesEveryValue, TestStartValuesMayNotChangeTheSkeleton, TestStartValuesAreOneSafeLineEach, TestStartOfAConceptWithValuesTakesValuesOrNone, TestStartOfAPlainPlanStillTakesNoValuesAndABotNeedsTheBlock, TestStandingViewTellsTheStartFormWhatToAsk); `mattermost-plugin/webapp-test/main.test.js` (a concept takes values on a person's Start, the page of a template says so); `tests/test_plan_plugin_default.py`; `tools/go-mutations-plugin.json`, `tools/js-mutations-plugin.json`, `tools/mutations-playbook-plugin-default.json`

### Requirement: A refused call of the plugin says the server's reason
When a call of the plugin is not successful and its body is JSON with a non-empty string `error`, the tool SHALL name that text in its line, with the HTTP status when `aimost api` gave one, as one line of at most 300 characters without control characters; without it the line SHALL read as before.

#### Scenario: the card could not be drawn
- **WHEN** the plugin answers 502 with `{"error": "the card could not be drawn: …"}`
- **THEN** the tool prints "the server refused (HTTP 502): the card could not be drawn: …"

Test: `tests/test_bridge.py`

### Requirement: A card's description never carries a command
Every field of a card's description that says something in words SHALL carry nothing ai-most's edge reads as a command, whatever a playbook's author or a person wrote there: the plugin SHALL clear `do`, `why`, `keeps`, `rollback` and `steps` of every confirmation it orders (dropping back-ticks too), the back-ticks of the context, titles and texts of an ask card, and SHALL read a title back at a press by the same rule and the command line of an ask card's context with or without back-ticks; the command block SHALL not be touched.
The tool's own cards SHALL carry no back-tick the edge would refuse: it clears the words of a card to what the edge accepts and drops back-ticks around commands, and keeps back-ticks only around step codes (such as `0200-install`), which the edge accepts.

#### Scenario: a start condition with a command
- **WHEN** a concept's `start:` condition holds a command in back-ticks and the card of its standing agreement is ordered
- **THEN** the card is drawn and its `why` says the condition without back-ticks

Test: `mattermost-plugin/server/cardwords_test.go`, `tests/test_plan_run_marks.py`

### Requirement: A list of playbooks is archived on one card
`aipb playbook archive <n1> <n2> … [off]` (2 to 30 names) SHALL order one card with one command line per name, each the line of a single archive, addressed to the people who may press it for every name, leaving out and reporting a name already in the state asked.
The plugin SHALL take the press only from a bot that may send every name, of a person who is an approver (or the name's person) of every name and is among the `Confirmers` when they are set, when the record's command block is exactly the lines of the names at their latest versions; otherwise the whole list SHALL be refused naming the first name that fails.
Every name SHALL change in one atomic step or none, one press and one card SHALL give one act, and a press made before the last change of the archive state of any name that would change SHALL change nothing.
No page SHALL have a control that decides it.

#### Scenario: one press for a list
- **WHEN** an approver of three playbooks presses the card that lists them
- **THEN** all three are archived

#### Scenario: an approver of some names only
- **WHEN** the presser is not an approver of one name of the list
- **THEN** nothing is changed and the refusal names it

Test: `mattermost-plugin/server/archivebatch_test.go`, `tests/test_plan_lifecycle.py`

### Requirement: The tool says where a card waits
Before `aipb playbook archive` or `aipb playbook cancel` waits for a press it SHALL print the link of the thread (the thread's id when the chat tells no site), who may press the card and how long it lives.

#### Scenario: the wait is announced
- **WHEN** a session orders the card of an archive
- **THEN** the line is printed before the tool begins to wait

Test: `tests/test_plan_lifecycle.py`

### Requirement: A cancelled request never kills the plugin
A response header SHALL be written only when the response writer has a header: the Mattermost plugin HTTP bridge returns a nil header when its header RPC call fails, as it does when the client's request was cancelled, and a nil header means the response stream is gone.
The plugin's JSON answers and its file download SHALL write neither a status nor a body when the header is nil, and every header write of the plugin SHALL go through that guard.
A panic in a handler SHALL be recovered in the guarded dispatch used by `ServeHTTP` and by the internal card-press dispatch: one line of the plugin's log SHALL name the panic value and the request path only (no query, no headers, no body), with control characters in the value replaced by spaces and a value whose formatting panics named by a fixed text; the answer SHALL be 500 by the guarded JSON answer while the stream is there and nothing when the header is nil, and the next request SHALL be served; an order press whose dispatched route panics SHALL read the 500 as the reason and read the press again without acting; the 401 answer and the signed webhook exception SHALL stay as they are.

#### Scenario: a cancelled request
- **WHEN** a route that answers JSON or the file download runs with a response writer whose `Header()` is nil
- **THEN** it does not panic and writes neither a status nor a body

#### Scenario: a handler panics
- **WHEN** a handler panics during a request of an authenticated user, or the internal route dispatched by an order press panics
- **THEN** the plugin answers 500, or writes nothing when the writer's header is nil, logs the path and the sanitized panic value without the query, serves the next request, and an order press reads the press again
Test: `mattermost-plugin/server/panic_fix_test.go` (TestNilHeaderWriteJSONWritesNothingAndDoesNotPanic, TestNilHeaderRouteAnswersNothingAndDoesNotPanic, TestAPanickingHandlerAnswers500LogsAndTheNextRequestIsServed, TestNilHeaderFileDownloadWritesNothingAndDoesNotPanic, TestNormalWriterKeepsItsHeaders, TestPanicLogStaysOnOneLineAndAHostileValueDoesNotEscape, TestAHandlerPanicDuringAnOrderPressIsRecoveredAndThePressIsReadAgain); `tools/go-mutations-plugin.json`

### Requirement: A block playbook has an agreement mode
A block playbook MAY carry the header line `Mode: strict` or `Mode: flexible`; without the line, and with `strict`, the playbook is strict.
`check` SHALL refuse any other value, a repeated line and a `Mode:` line in a table plan or a concept without a `playbook` block.
The mode is part of the agreed content: `aipb playbook show` SHALL print `Mode: flexible` for a flexible playbook and nothing for a strict one, and an edit of the line SHALL change the digest as any other edit of the contract does; no session can switch the mode without the person's agreement.
A strict playbook SHALL keep the digest, the fingerprint, the cards, the checks and the grammar of today byte for byte; the line adds no key to the parsed form of a plan that does not carry it.

#### Scenario: a mode the check refuses
- **WHEN** a table plan carries `Mode: flexible`, a block playbook carries `Mode: fast`, and another carries the line twice
- **THEN** `check` fails on each, naming the line; a block playbook without the line passes as strict
Test: `tests/test_plan_modes.py` (Mode.test_mode_is_refused_on_a_table_plan_and_on_a_bad_value), `tests/test_vectors.py` (ParseModes)

#### Scenario: strict stays as today
- **WHEN** a block playbook with no `Mode:` line is parsed, digested, fingerprinted and shown
- **THEN** its digest, its step fingerprints and its parsed form are the ones of the reference vectors of today
Test: `tests/test_plan_modes.py` (Mode.test_strict_form_digest_and_fingerprint_are_unchanged)

### Requirement: A flexible playbook binds its contract, and its explanations are free
For a flexible playbook the sha256 that the digest takes for the plan's text and for every `include:` entry SHALL be the contract sha `sha256("flexible v1\n" + <the text with each say: line cut right after the keyword and each note block dropped>)`; every other entry of digest v2 (the values, the README, the other files of the concept folder, their bytes and executable bit, the order and the paths) stays as it is.
A table plan and a strict playbook take the sha256 of the bytes as today.
A `note` block (the `note` line of a step, a condition or a recovery and every continuation line indented deeper than it) is free text; `check` SHALL refuse it in a strict playbook and on a table plan, and SHALL place no rule on its words beyond no invisible or control character.
An active agreement record SHALL cover every version of the playbook whose digest equals the agreed digest while the record is active, and a version of a flexible playbook whose digest equals the digest an agreement is of SHALL be an allowed edit: its publish orders no consent card, it leaves a standing agreement and a grant active, a run under way stays on its version with its marks and its mandate as they were, and no term, window, round or card life is reset; a run started later takes the newest version.
An edit of anything else SHALL change the digest and take the path of today: the agreement of the old digest ends, a standing agreement is no longer current, a grant is withdrawn for its whole set (D77), and a running run is offered the re-agreement card, which moves it by the same run id — what is carried and what is proved again is decided by the requirement below.
The tool SHALL NOT treat two different texts as equivalent: only the spans named here are free.

#### Scenario: an explanation is edited, the agreement stands
- **WHEN** a flexible playbook is agreed, then its `say:` lines and its `note` blocks are edited and the new version is published
- **THEN** the version's digest equals the agreed digest, no consent card is ordered, the agreement, the standing agreement and a grant stay, a running run keeps its version, marks, mandate and clocks, and a new run takes the new text
Test: `tests/test_plan_modes.py` (Contract.test_an_explanation_edit_keeps_the_digest_and_the_agreement, Contract.test_an_include_say_and_note_are_free), `mattermost-plugin/server/modes_test.go` (TestModAllowedEditOrdersNoCardAndKeepsRights, TestModAllowedEditLeavesARunningRunOnItsVersionAndItsClocks)

#### Scenario: any other edit changes the contract
- **WHEN** in a flexible playbook the goal, a `do`, an `ensure`, a value, the README, a file or a variant text is edited
- **THEN** the digest changes, the agreement ends and the grant is withdrawn for its set, a running run is offered the re-agreement card, and the carry and the re-check follow the requirement below
Test: `tests/test_plan_modes.py` (Contract.test_a_contract_edit_changes_the_digest), `mattermost-plugin/server/modes_test.go` (TestModAContractEditReasksAndWithdrawsTheGrant, TestModAContractEditKeepsTheRunAndItsValidMarks)

#### Scenario: a repeated allowed edit in one case
- **WHEN** a flexible playbook gets three allowed edits in a row and then one contract edit
- **THEN** the digest is the same through the three, the agreement stands, and the contract edit ends it once
Test: `tests/test_plan_modes.py` (Contract.test_repeated_allowed_edits_then_one_contract_edit)

### Requirement: A step of a flexible playbook may declare variants
A `step` or a `recovery` of a flexible playbook MAY declare two or more `variant <name>` blocks instead of its own `do` and `ensure`; each variant carries both `do` and `ensure`, indented deeper than its `variant` line; a name SHALL match `[a-z][a-z0-9_-]*`, at most 24 characters, and be unique in the step.
`check` SHALL refuse one variant only, a variant without `do` or `ensure`, a step with variants that has a `do` or an `ensure` of its own, a variant in a strict playbook, on a table plan or on an `if`, and a variant step whose `who:` names a person or holds a value (a variant step is done by a role or a bot, not by a person or a value).
The parsed step SHALL carry `variants` as `{name: {"do": …, "ensure": …}}` in the name order of its source; the shared parser vectors SHALL keep the tool and the plugin equal.

#### Scenario: a step with variants passes the check
- **WHEN** a flexible playbook has a step with two variants, each with a `do` and an `ensure`, a common `who:`, `say:` and `else`
- **THEN** `check` passes, `show` and `render` list the variants, and the post of the step into the thread holds them as written
Test: `tests/test_plan_modes.py` (Variants.test_variants_parse_check_and_show), `tests/test_vectors.py` (ParseModes)

#### Scenario: a variant the check refuses
- **WHEN** a flexible step has one variant only, a variant without `ensure`, a step-level `do` beside variants, or the same name twice; and a strict step carries a variant
- **THEN** `check` fails on each, naming the variant and the rule
Test: `tests/test_plan_modes.py` (Variants.test_a_bad_variant_is_refused)

### Requirement: A variant choice belongs to an attempt of a round
A step (a recovery step included) with variants has a preliminary choice and an attempt's variant.
A `choose` is a preliminary choice: a journal record naming the step, the variant, who chose, when, the reason, the run's contract digest, the step's fingerprint and the round; it applies only to that step's next `start` in the same round and is dropped by another `choose`, a `take`, a `wait`, a new round or the `start` that uses it.
An attempt is one `start` of the step; its number is the ordinal of that start among the starts of that step in the run and is never reused; the `start` record carries the attempt's variant (from `--variant`, or the preliminary choice when `--variant` is not given), its round, its attempt number and the reason, written in one transition with the start (atomic).
A `start` of a variant step with neither a `--variant` nor a preliminary choice SHALL be refused.
The attempt's variant stays for the whole attempt: a `take` keeps the attempt and its variant and refuses the old holder's later marks; only a new `start` opens a new attempt, and every start — after a `fail` with `fix` remaining (a new round), a loop pass, a recovery, a `wait` — needs its own variant.
A started step SHALL refuse `choose`: the attempt is closed on the record first (`fail` or `wait`) and the next attempt names its variant again.
Only a performer of the step may choose or start, a step of several performers only its holder while it runs; the name SHALL be one the step declares; `--why` is required.
`done`, `fail` and `wait` of a variant step SHALL name the attempt they close and its variant and SHALL be accepted only when both are the step's current open attempt and that attempt's variant (`the step is in attempt N: a mark of attempt M is refused`); a late `done` of an earlier attempt is refused even when the same actor chose the same variant name again in the next attempt, and a change of variant never re-records or validates anything done under another variant.
A second `choose` in the same round SHALL replace the earlier preliminary choice (the later record is the choice of the round); two concurrent `start` SHALL admit one, the other refused naming the state, and a `choose` racing a `start` or a `take` SHALL be refused by the state.

#### Scenario: a variant chosen at start
- **WHEN** the actor starts a variant step with `--variant repair --why "the previous partial install"` in a plugin run and in a local playbook
- **THEN** the `start` record carries the variant, the round, the attempt number and the reason, the digest is unchanged, `show` prints `chosen: repair` and `attempt 1`, and the step runs as started
Test: `tests/test_plan_modes.py` (Variants.test_start_with_a_variant_records_the_choice), `mattermost-plugin/server/modes_test.go` (TestModVariantChooseIsRecordedAndChangesNothingElse)

#### Scenario: a choice refused
- **WHEN** a session that is not the step's actor chooses, a variant name the step does not declare is given, no `--why` is given, a choice is made on a step already started in its attempt, and a `start` of a variant step is given with no choice
- **THEN** each is refused, naming the rule, and nothing is written
Test: `tests/test_plan_modes.py` (Variants.test_a_bad_choice_is_refused), `mattermost-plugin/server/modes_test.go` (TestModChoiceOnAStartedStepIsRefused)

#### Scenario: a new attempt needs its own variant, and a late done is refused even for the same name
- **WHEN** a variant step fails with `fix 1` left (a new round), or is marked `wait` and started again, or is taken over by another performer; and a `done` of attempt 1 is sent after attempt 2 started with the same variant by the same actor
- **THEN** the next `start` without a choice is refused; the take keeps the attempt and its variant and refuses the old holder's late `done`; the late `done` of attempt 1 is refused and written nowhere even though attempt 2 chose the same variant
Test: `tests/test_plan_modes.py` (Variants.test_a_new_round_or_attempt_needs_a_new_choice, Variants.test_a_late_done_of_the_same_variant_name_is_refused, Variants.test_a_take_keeps_the_attempt_and_refuses_the_old_holder), `mattermost-plugin/server/modes_test.go` (TestModLateDoneOfThePreviousAttemptIsRefused, TestModTwoConcurrentStartsAdmitOne)

### Requirement: The mandate covers the attempt's variant text only
For a step with variants the command a work command is compared with SHALL be the `do` of the variant of the step's current attempt only — the variant its `start` named; with no attempt open (the step is not started) no work command of the step is covered, a preliminary `choose` notwithstanding.
A previous attempt's or another variant's text is never covered, and a `note` or a `say:` SHALL never be a text the mandate compares a command with: a command written there is not covered.
The mark pattern of the mandate route SHALL take `choose` as a mark verb, and the ai-most plugin `contrib/aimost/playbooks.py` SHALL name it in its mark pattern for the `run=` query; the `why` of a covered answer SHALL name the variant.

#### Scenario: only the attempt's variant command is covered
- **WHEN** a variant step is started with `fresh` and the role asks the mandate for a command of `fresh`, then for a command of `repair`, then for a command written in a `note`, then for a command of the previous attempt after a `wait` and a new start with `repair`
- **THEN** the first is covered and its `why` names `variant fresh`; the other three are refused with the reason of the refusal
Test: `mattermost-plugin/server/modes_test.go` (TestModMandateCoversTheChosenVariantOnly, TestModMandateCoversNothingBeforeAChoice, TestModMandateNeverCoversANote), `tests/test_aimost_plugin_playbooks.py` (PlaybooksPlugin.test_a_choose_mark_names_its_run)

#### Scenario: a mark of a choice passes the mandate
- **WHEN** the role's bot sends `aipb playbook choose run-… 0400-install fresh --why "…"` and asks the mandate for it
- **THEN** the command is a mark of the run for the step and is covered as marks are
Test: `mattermost-plugin/server/modes_test.go` (TestModMandateCoversTheChooseMark)

### Requirement: In a flexible playbook a step's fingerprint leaves out its line
In a flexible playbook a step's fingerprint `sfp` SHALL be the sha256 of the step's canonical JSON without `say`, `note` and its line number; every other field, its variants included, stays in it.
In a strict playbook the fingerprint stays as today (without `say`, the line number included).

#### Scenario: an edit above a step keeps its mark
- **WHEN** a flexible playbook has a step marked done, then lines are added above it by an explanation edit and the version is published
- **THEN** the step's fingerprint is unchanged, its mark stays and the run does not stand; the same edit in a strict playbook changes the fingerprint below and drops that mark
Test: `tests/test_plan_modes.py` (Fingerprint.test_a_line_shift_keeps_a_mark_in_flexible_and_not_in_strict), `mattermost-plugin/server/modes_test.go` (TestModFingerprintIgnoresTheLineInFlexible)

### Requirement: A contract edit re-checks what depends on the change and re-binds the run's right
On a re-agreement of a flexible playbook a mark SHALL be carried to the new version only when its step's fingerprint is unchanged, every step in the transitive `after` closure of the step has an unchanged fingerprint, the values the step reads and the files its text names are unchanged between the two versions; otherwise the mark is dropped, the step and everything depending on it are proved again, the independent marks stay and the journal keeps the old and the new records.
A step whose `ensure` changed is proved again; nothing is re-recorded automatically.
A run that began without a go card SHALL be moved by a re-agreement only to a digest for which its role has a current right at the press: the active standing agreement of the playbook at the new digest, else the active grant of the run's role covering the playbook at the new digest; the `reagreed` record then re-binds the run's `standing_id`/`grant_id` to that right.
With no such right the re-agreement card SHALL NOT be ordered, the run stands on its version with `agreement-ended` naming the right to give, and the way forward is a new right and then a re-agreement or a new run.

#### Scenario: a changed object re-checks the dependent steps
- **WHEN** the VMID of a decomposed intake changes — in a value, in a file, or in the text of the step that hands the object over — and the run is re-agreed to the new version
- **THEN** the steps that read it or follow the changed step lose their marks and are proved again, the independent steps keep their marks, and the history holds both versions and everyone's records
Test: `tests/test_plan_modes.py` (Contract.test_a_changed_value_file_or_parent_rechecks_the_dependents), `mattermost-plugin/server/modes_test.go` (TestModDependencyCarryRechecksTheDependents)

#### Scenario: a grant run needs the right of the new digest
- **WHEN** a one-day grant was withdrawn by a contract edit and a run that began under it is looked at with no new grant, then with a new grant of the new digest
- **THEN** with no right no re-agreement card is ordered and the run names the right to give; with the new grant the re-agreement is ordered and re-binds the run's `grant_id` to the new grant
Test: `mattermost-plugin/server/modes_test.go` (TestModReagreeOfAGrantRunNeedsTheNewGrant)

### Requirement: The owner sees the mode, the allowance, and what is agreed
The agreement card of a flexible playbook SHALL carry one line naming the mode and the allowance — that explanations (`say`, `note`) and the choice of a step's variant may change without a new agreement and that the object, the operations and the criteria are agreed as written; a strict playbook's card SHALL be unchanged.
The plan posted into the thread for a flexible playbook SHALL show each step's agreed part (`who`, `after`, the windows, `require`, `do`, `ensure`, `else`, the variants) apart from its explanations (`say`, `note`), with labels made by the tool: a line inside a `say:` or a `note` is rendered as text of that block, so a misleading note cannot pose as the agreed part or as a label.
The consent card of a grant on a set (a one-day grant included) SHALL name each flexible playbook of the snapshot and say that an allowed edit does not withdraw the grant while a contract edit withdraws it for the whole set.
`aipb playbook show`/`render` SHALL print the mode, the variants and the chosen variant; the playbook's page and a run's page SHALL show the mode and the chosen variant of the step in hand.

#### Scenario: a flexible card and a strict card
- **WHEN** a flexible and a strict playbook are asked for agreement
- **THEN** the flexible card carries the mode-and-allowance line and the strict card is byte for byte the card of today
Test: `tests/test_plan_modes.py` (Card.test_a_flexible_card_states_the_allowance_and_a_strict_card_is_unchanged), `mattermost-plugin/server/modes_test.go` (TestModTheAgreementCardOfAFlexiblePlaybookStatesTheAllowance)

#### Scenario: a misleading note stays an explanation
- **WHEN** a step's `note` opens with `Agreed: …` and carries a command
- **THEN** the plan post shows it under the explanations label, the agreed part is unchanged, and the mandate covers nothing from it
Test: `tests/test_plan_modes.py` (Card.test_a_misleading_note_is_shown_as_an_explanation)

#### Scenario: the grant card names flexible playbooks
- **WHEN** a grant is asked for a set of a flexible and a strict playbook for one day
- **THEN** the card names the flexible playbook and says that allowed edits do not withdraw the grant while a contract edit withdraws it for the set
Test: `mattermost-plugin/server/modes_test.go` (TestModTheGrantCardNamesFlexiblePlaybooksAndTheAllowance)

#### Scenario: the tool and the run page show the choice
- **WHEN** `aipb playbook show` and `render --format md` print a flexible playbook, and the run page shows a run of a variant step with a choice
- **THEN** both name the mode, the variants, and the chosen variant of the step in hand
Test: `tests/test_plan_modes.py` (Card.test_show_and_render_name_the_mode_and_the_variants), `mattermost-plugin/server/modes_test.go` (TestModRunDetailNamesTheChosenVariant), `mattermost-plugin/webapp-test/main.test.js` (a run page shows the chosen variant)

### Requirement: A run under way points to the fresher explanations of the same contract
When the latest version of a flexible playbook has the same contract digest and another text than the version a run is on, `aipb playbook show <run-id>` SHALL print one line naming that version and offering `--explanations`, which SHALL print the diff of the explanatory fields between the two versions and say that the object, the operations and the criteria are unchanged; the run's steps, commands and proofs SHALL stay those of its version, and the run page SHALL show the same pointer.

#### Scenario: a run points at fresh explanations without changing
- **WHEN** an allowed edit is published while a run is on the earlier version and `aipb playbook show <run-id>` and `--explanations` are run
- **THEN** the pointer line names the newer version, the diff holds only `say`/`note` changes, and the run keeps the earlier version's steps and commands
Test: `tests/test_plan_modes.py` (Contract.test_a_run_points_to_the_fresh_explanations), `mattermost-plugin/server/modes_test.go` (TestModRunDetailPointsToFreshExplanations)

### Requirement: The tool prints a stable contract identifier for builders
`aipb playbook contract <name|run-id>` and `aipb playbook contract --concept <file> [--values <file>]` SHALL print on standard output the contract identifier — the digest the agreement of that playbook is of, 64 lower-case hex — and exit 0; `--json` SHALL print the contract, its mode and the digest.
The identifier of a flexible playbook is unchanged by an allowed edit and changes when the contract changes.

#### Scenario: the contract identifier of a standalone flexible playbook equals its digest
- **WHEN** `aipb playbook contract` is asked of a standalone flexible `playbook.md` with no values and no neighbouring files, printed and with `--json`
- **THEN** the printed contract identifier equals the digest of that playbook, and both `contract` and `digest` in `--json` are that string
Test: `tests/test_plan_modes.py` (Contract.test_contract_and_digest_are_equal_for_a_standalone_flexible_playbook)

#### Scenario: a rebuild after an allowed edit leaves the child intact
- **WHEN** a builder writes a parent's contract identifier into a child's `do`, an allowed edit of the parent's `say:` is published, and the child is rebuilt
- **THEN** the parent's contract identifier is unchanged, the child's text and digest are unchanged; an edit of the parent's `do` changes the identifier and the child's text
Test: `tests/test_plan_modes.py` (Contract.test_contract_identifier_is_stable_under_an_allowed_edit_and_changes_with_the_do), `mattermost-plugin/server/modes_test.go` (TestModContractIdentifierOfAVersion)

### Requirement: A draft playbook agrees a frame, and its steps are step revisions
A block playbook MAY carry `Mode: draft`.
A draft's agreement SHALL bind its frame and not its steps: the ordinary headers (`Title`, `Goal`, `Approvers`, `Curator`, `Channel`, `Actors`, `Go`, `Go within`, `Agree within`, `Lock`, `Night`, `Tags`), the concept's values, README, files and includes, and the frame headers `Author: <actor>`, `Performers: <actor>, …`, `Allow <name>: <words>` (one or more; `*` stands for exactly one word; the name is `[a-z][a-z0-9-]*`, unique; the program, its subcommand, the target and the profile are literal words and never `*`; a word that fills a `*` SHALL be one of the frame's declared values — the concept's `values` and the pattern's literals; a command matching two different `Allow` names is ambiguous and refused), `Order: <name>, …` (optional; the order of the allowed operations; an earlier operation is proved done only by the `done` marks of completed steps' current revisions, their `do` commands that match it — a command named in `else`, `require` or `ensure` is a check, not a proof), `Once: <name>, …` (optional; the `Allow` names that are one-time in the whole draft run; a name not listed stays repeatable), `Require: <condition>` (optional, repeatable), `Must: <criterion>` (one or more, each checkable as a step's `ensure`), `Attempts: <N>` (1 to 99; every `start` is one attempt; repeated commands inside one attempt are not new attempts).
The frame digest SHALL be `sha256("draft v1\n" + <the concept text with every statement of the playbook block dropped>)`; a step revision and a step edit change no frame digest, and any edit of the frame changes it and takes the path of a contract edit.
A draft's steps SHALL exist as immutable journal records — revisions (`ev: revision`, the step id, the revision number, the step's text, its fingerprint, who recorded it, the time) — recorded before the step is started, in the same transition as the author's start; no publication is made per step.
A performer starts a recorded revision naming it (`--rev`), with no text; text sent with that start is refused.
A revision cannot be recorded while the step has an open attempt (a start not yet closed by `done`, `fail` or `wait`).
A changed step is a new revision; the old records stay; a changed revision re-opens the step and re-checks the steps that depend on it (the transitive `after` closure and the values and files they rest on — the D6 rule), independent marks stay.
Only a session of the frame's `Author:` may record a revision.
The draft SHALL use the existing GO and grant as its right; the card of a draft SHALL state that it is a draft and show the frame.
An expired or withdrawn right SHALL stop execution (the mandate refuses, the marks name the right), keep the history and local editing; a new standing agreement or grant of the same frame digest SHALL re-bind the same run at its next accepted mark and continue it — the `Attempts` count does not reset.
`aipb playbook draft finish <run-id>` SHALL record the draft's completion with one evidence per `Must:` criterion and no press of the person; it SHALL be refused naming the criterion that lacks evidence, while a step is in an open attempt, on a cancelled run (`the run was cancelled: it takes no more marks`), on a run before its go (`the run has not started (it is <phase>): no step is marked before its go`) and on a stopped run (`the run is final (stopped): it takes no more marks`); a criterion SHALL NOT be held to a 200-rune short-field bound: each criterion SHALL be accepted up to `maxRunLong - 3` (3997 runes) and each evidence up to `maxRunLong` (4000 runes), and the joined proof (`<criterion>: <evidence>` parts joined by `"; "`) SHALL fit `maxRunLong` (4000 runes), else the finish SHALL be refused naming the proof limit (`the finish proof is too long: the «criterion: evidence» parts joined by «; » must fit 4000 characters`); malformed criterion or evidence SHALL name its own rule.
`aipb playbook draft export <name|run-id> <dir>` SHALL write the draft as a concept and values for `check` and a separate publication, carrying every `Must:` criterion as a checkable `ensure` and no right and no mark to the new playbook; a plugin run SHALL read the version's raw concept, values defaults and includes and overlay the run's values (a run override wins), writing `values.env` or expanding with `--inline-values`, and an include branch SHALL splice the includes first, use the values needed by the spliced text and refuse a placeholder with no value (`the export does not pass check: unexpanded ${<NAME>} — no such value`); an export (plugin and local) SHALL refuse a needed secret-named value with a non-empty, non-placeholder value — the server-masked value naming it as masked, any other as not exported, both suggesting the placeholder — and SHALL allow an empty or placeholder secret value; the export changes no record and SHALL work with open steps (it does not close the run).

#### Scenario: a step revision inside the frame needs no press
- **WHEN** a draft is agreed with `Author:`, `Performers:`, `Allow probe: bin/dedic-ssh 19511041 hostname -s`, `Must:` and `Attempts: 2`, and the author writes the step and starts it
- **THEN** the revision is recorded with the start, no card is ordered, the frame digest is unchanged, and a second step added later is recorded the same way
Test: `tests/test_plan_modes.py` (Draft.test_a_revision_inside_the_frame_is_recorded_with_the_start), `mattermost-plugin/server/modes_test.go` (TestDraftARevisionInsideTheFrameNeedsNoPress)

#### Scenario: an operation outside the allowance
- **WHEN** a revision of that draft names `bin/dedic-bootstrap`, a bare `ssh` or `qm`, an extra option, another service or host, a `*` word outside the frame's values, a pattern that puts `*` in the program, the subcommand, the target or the profile, or a command matching two different `Allow` names, and when the author edits the frame's `Allow`, `Must` or `Order`
- **THEN** the revision is refused naming the operation or rule and no frame digest change happens for it; a frame edit changes the digest and orders the person's consent with the diff
Test: `tests/test_plan_modes.py` (Draft.test_an_operation_outside_the_allowance_is_refused, Draft.test_a_pattern_keeps_the_program_target_and_profile_literal, Draft.test_an_ambiguous_allow_match_is_refused, Draft.test_a_frame_edit_changes_the_digest), `mattermost-plugin/server/modes_test.go` (TestDraftAnOutOfFrameOperationIsRefused, TestDraftAPatternKeepsTheProgramLiteral, TestDraftAmbiguousAllowIsRefused, TestDraftAFrameEditOrdersTheCard)

#### Scenario: the attempt limit is the object's
- **WHEN** the draft's `Attempts: 2` is spent by two starts, then a new step id is written and started, and then the right is renewed and the step is started again
- **THEN** the start of the new step and the start after the renewal are refused at the limit; a command run again inside one open attempt adds no attempt
Test: `tests/test_plan_modes.py` (Draft.test_a_new_step_id_does_not_reset_the_attempt_limit, Draft.test_only_starts_count_attempts), `mattermost-plugin/server/modes_test.go` (TestDraftAttemptsLimitIsForTheWholeDraft, TestDraftOnlyStartsCountAttempts)

#### Scenario: two starts and the stale revision
- **WHEN** the author starts the step with its text, then a performer starts the same step naming the revision, then a performer sends a start with other text or an old `rev`, and when the author tries to record a new revision while an attempt is open
- **THEN** the performer's start of the fixed revision runs the recorded text with no text accepted from the performer; the other text and the old `rev` are refused naming the current revision; the new revision is refused until the attempt is closed
Test: `tests/test_plan_modes.py` (Draft.test_a_performer_starts_the_fixed_revision_with_no_text, Draft.test_a_stale_revision_or_text_is_refused), `mattermost-plugin/server/modes_test.go` (TestDraftPerformerStartsTheFixedRevision, TestDraftStaleRevisionIsRefused, TestDraftNoNewRevisionWhileAnAttemptIsOpen)

#### Scenario: the right ends and is renewed
- **WHEN** the draft's grant expires or is withdrawn, then a new grant of the same frame digest is given
- **THEN** the mandate refuses and the marks name the right; the history stays; the same run re-binds to the new grant at its next accepted mark and continues with its done steps
Test: `tests/test_plan_modes.py` (Draft.test_right_end_and_renewal_rebind_the_same_run), `mattermost-plugin/server/modes_test.go` (TestDraftRightEndsAndRenewsTheSameRun)

#### Scenario: completion with an evidence per criterion
- **WHEN** `aipb playbook draft finish` is sent with an evidence for every `Must:` criterion but one, and then with all of them
- **THEN** the first is refused naming the missing criterion and records nothing; the second is recorded with no card for the person
Test: `tests/test_plan_modes.py` (Draft.test_finish_needs_an_evidence_per_criterion, Draft.test_finish_refuses_a_stopped_draft, Draft.test_fold_ignores_a_finish_without_an_approve), `mattermost-plugin/server/modes_test.go` (TestDraftFinishNeedsEveryEvidence, TestDraftFinishRefusesFinalAndUnstartedRuns, TestDraftFinishAcceptsALongCriterion, TestDraftFinishProofBoundary)

#### Scenario: export to a template
- **WHEN** `aipb playbook draft export` writes the draft after two revisions, and again while a step is open
- **THEN** the folder holds a concept and values that pass `check`, the draft frame headers are left out, every `Must:` criterion is a checkable `ensure`, and nothing of the draft's agreement, grant or marks is carried to the new playbook; the export changes no record and leaves the open step open
Test: `tests/test_plan_modes.py` (Draft.test_export_writes_a_checked_concept_and_carries_no_marks, Draft.test_export_keeps_the_criteria_as_ensure_and_closes_nothing, Draft.test_export_of_a_concept_keeps_its_values_or_inlines_them, Draft.test_export_refuses_a_secret_value_but_allows_an_empty_one), `tests/test_plan_run_marks.py` (RunMarks.test_draft_export_uses_the_raw_concept_and_the_run_overrides, RunMarks.test_draft_export_with_includes_uses_defaults_and_refuses_missing_or_secret)

### Requirement: The frame bounds are checked on every revision and on the mandate
On recording a revision the plugin SHALL check: the step's `who:` is one of the frame's `Performers:`; every operation of the revision — each backticked command of `do`, `require`, `ensure` and `else` — matches exactly one `Allow` pattern of the frame (the same words, `*` one word; the program, subcommand, target and profile literal; a `*` word from the frame's values; a command matching two `Allow` names ambiguous and refused); the operations used respect the frame's `Order:` against the live evidence of the `done` marks of completed steps' current revisions (a command named in `else`, `require` or `ensure` does not count as a completed operation); the run's attempts are below `Attempts:` (for the whole draft, a new step id not resetting it; only `start` records count, repeated commands inside one attempt are not new attempts); the session is the frame's `Author:`; the step has no open attempt.
On the mandate a work command of a draft step SHALL be covered only when the role's step in hand is that step, the right is current, the command matches the current revision's `do` as a flexible step does, matches one `Allow` pattern of the frame, and the frame's `Order:` still holds for that operation against the live evidence (a step re-opened by a new revision drops its proof); a `note` or a `say:` never covers a command, and a command of the revision's `do` outside `Allow` is refused naming the bound.
For an operation listed in `Once:` the mandate route SHALL have two separate actions: the check (no reserve) validates the bounds and answers covered or the reason, recording nothing; the reserve (`reserve` set, called immediately before the run) re-validates and in one transaction records the permit (`permit`: the operation, step, revision, role and time), covered only when no permit for that operation exists in the run and it is still one-time in the fresh revision; a reserve of a repeatable operation (including a racing revision that made it repeatable) SHALL be refused and record nothing; an `ok` reserve answer SHALL mean a permit was recorded and name the operation in `once`.
Two concurrent reserves SHALL yield one permit, the other refused naming the holder; a reserve whose reply is lost leaves the permit recorded and blocks the next reserve the same way; a refused request or a repeatable operation records no permit.
A revision SHALL use at most one one-time operation (a distinct `Once` name); a revision naming two is refused by the check and the reserve, after its per-operation `Allow` and `Order` problems.
The permit is settled by the step's latest outcome record: any `done` closes it for good; a latest `fail` or `wait` allows a new reserve only when its reason or proof says the bounded phrase `not run` (the operation did not take place; `not running` and `not runnable` do not count) and within `Attempts:`, and a later such fail or wait settles what an earlier unknown wait left open; while the latest outcome is unknown the actor SHALL reconcile and record it before another reserve; with no outcome yet the permit blocks.
The draft's card SHALL state the one-time operations and, in short, that the check spends no permit, the reserve is taken on launch, and an unknown result blocks a repeat until it is reconciled (the command runs outside the plugin, behind the ai-most hook, which uses a granted reserve as its single authorization, does not retry on its own, abstains on a malformed non-string `once` or a granted reserve whose `once` is missing or not the same one-time operation as the check, and, with an older plugin that never writes `once`, takes the covered answer as a plain command).

#### Scenario: the order of dependent operations
- **WHEN** the frame says `Order: scan, probe` and a revision uses `probe` before any completed step used `scan`, and when a revision mentions `scan` in `else` or `require` and a step with it in `do` is done, and when that done step is re-opened by a new revision
- **THEN** the revision is refused naming the order; once a step with `scan` in `do` is done, the `probe` step may be recorded and started; mentioning `scan` in `else`/`require`/`ensure` does not open the order; after the step is re-opened, the mandate refuses `probe` again until `scan` is done again
Test: `tests/test_plan_modes.py` (Draft.test_order_holds_operations_back, Draft.test_order_counts_only_completed_do_operations), `mattermost-plugin/server/modes_test.go` (TestDraftOrderHoldsTheSecondOperation, TestDraftOrderUsesLiveEvidenceAtTheMandate)

#### Scenario: the mandate reads the revision and the frame
- **WHEN** the role asks the mandate for a command of the current revision's `do` that matches an `Allow` pattern, then for a command of that `do` outside `Allow`, then for a command written only in a `note`
- **THEN** the first is covered (the reason names the revision's step), the other two are refused with the reason of the bound
Test: `mattermost-plugin/server/modes_test.go` (TestDraftMandateChecksRevisionAndFrame, TestDraftMandateNeverCoversANote)

#### Scenario: a one-time operation is reserved once
- **WHEN** the frame lists an `Allow` name in `Once:`, first the role checks the command, then two concurrent reserves ask for it, then the outcome of a lost reply on the reserve is retried, then a wait leaves the outcome unknown and a later `fail` says `not run`, then the outcome is recorded `done` and the reserve is asked again, then a revision names two `Once` operations, and when a request was refused for a stale step or asks a repeatable operation (reserve included), and when a wait says `not running`
- **THEN** the successful check records no permit; of the two concurrent reserves one is covered and the other refused naming the holder; the retry after the lost reply is refused the same way until the actor reconciles and records the outcome; the latest not-run outcome allows a new reserve within `Attempts:` while `not running` leaves it unknown; the reserve after `done` is refused; a revision naming two one-time operations is refused; a request refused for another reason leaves no permit, a repeatable operation is never limited and its reserve is refused rather than answered covered; a `fail` that proves the operation did not happen allows a new reserve only within `Attempts:`; the draft's card names the one-time operations and states the rule in short
Test: `tests/test_plan_modes.py` (Draft.test_a_one_time_operation_is_reserved_once), `mattermost-plugin/server/modes_test.go` (TestDraftOnceCheckSpendsNothing, TestDraftOnceOnePermit, TestDraftOnceLostReplyBlocksTheRetry)

#### Scenario: the reviewer needs no press per step
- **WHEN** the draft runs through three revisions by the author-role and a performer
- **THEN** no approval, curator or agreement card is ordered for any revision; the person's single press was the frame
Test: `tests/test_plan_modes.py` (Draft.test_no_press_per_step), `mattermost-plugin/server/modes_test.go` (TestDraftNoCardPerRevision)
