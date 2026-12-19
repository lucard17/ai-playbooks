# Playbook — delta for `playbook-autorun`

## MODIFIED Requirements

### Requirement: Only the person agrees, to exact content
A plan SHALL become agreed only by the person: in the terminal by typing `/playbook agree <name>` applied by the `UserPromptSubmit` hook from the person's own prompt — a prompt that starts with the command; a message of another session is never a command; or in the chat by the bridge's owner confirmation (`aipb playbook ask <name>` → `aimost confirm`, when the bridge is installed).
`/plan` is Claude Code's own command, which is why the person's command is a subcommand of `/playbook`.
The agreement records the **digest of the content**, who, how (`terminal` | `chat`) and when, into the journal.
The digest is the sha256 of `plan.md`; for a concept + values pair it is the sha256 of `concept\t<path>\t<sha256>\nvalues\t<path>\t<sha256>\n` (fixed order, with the paths), plus one `include\t<path>\t<sha256>\n` entry for each file the concept includes, after those, in the order the directives appear — a concept without includes digests exactly as it did before includes existed.
The record keeps the digest of every one of those files.
A plan whose current digest differs from the agreed one is **not agreed** — any edit of any of those files withdraws the agreement until the person agrees again; `aipb playbook show` says so and names the file that changed (one concept edited withdraws the agreement of every case built on it, and so does one edited fragment).
A session SHALL NOT write an agreement itself, with one exception: `aipb playbook new --case` writes the `approve` of a run that is inside a current [standing agreement](../../../../../docs/glossary.md#standing-agreement) of its concept (`via: autorun`, `by: <the bot>`, `standing_by: <the person>`); nothing else writes an agreement, and an edited plan never counts as agreed.
The standing agreement itself SHALL be given only by the person.

#### Scenario: an edit after the agreement
- **WHEN** a plan is agreed, and then a step is added to `plan.md`
- **THEN** `show` prints "not agreed: changed after the agreement of <time>", and `start` of any step is refused
Test: `tests/test_plan.py`, `tests/test_plan_autorun.py`

## ADDED Requirements

### Requirement: A concept may carry bounds for running on its own
A concept MAY carry an `autorun:` block of four lines: `by:` (the bot roles that may start a run), `values:` (a bound for every value the concept uses: `NAME in (a, b)`, `NAME matches /regex/` with a full match, or `NAME any`), `limit:` (required: `N per <m|h|d>`, or `none` for no limit) and `go:` (`none` only: a run a listed role starts under the standing agreement begins without a go card; any other value is refused with "autorun go: must be none — leave the line out for the go card").
`check` SHALL refuse the block when a value the concept uses is not bounded, when `by:` names a person or an actor ai-most does not know, when `limit:` is missing or malformed (neither `N per <m|h|d>` nor `none`, nor a duplicate), when `go:` holds anything but `none` (or is given twice), when a line of the block is not `by:`, `values:`, `limit:` or `go:`, when the block comes from an include, and when the concept is not `<dir>/plan.md` in its own folder (the files beside any other concept are not part of its digest).
In a concept with the block a placeholder SHALL stand only in `do`, `ensure` and `require` (in a table, only in the Done-when cell); one in `who`, `after`, `within`, `for`, `if`, `else`, `confirm`, the title or the block makes `check` refuse.
A bounded value SHALL be of the alphabet `[A-Za-z0-9._:/@,=+-]`; a space is allowed only in a value bounded by an explicit `in (…)` list.
`check` SHALL warn when such a concept has a step that stops for a person.

#### Scenario: an unbounded value
- **WHEN** a concept with `autorun:` uses `${REASON}` and its `values:` line does not name `REASON`
- **THEN** `check` refuses it: "value ${REASON} is not bounded"
Test: `tests/test_plan_autorun.py`

#### Scenario: go: none and limit: none
- **WHEN** a concept's `autorun:` block says `go: none` and `limit: none` beside `by:` and `values:`
- **THEN** the tool and the plugin read a block with `go` `none` and the limit `none`, and a block with `limit: none` alone or `go: none` with `N per` is read too
Test: `tests/test_plan_autorun.py` (`test_go_none_and_limit_none_parse`, `test_go_none_and_limit_none_pass_check`); `tests/test_vectors.py` (`AutorunBounds`); `mattermost-plugin/server/autorun_test.go` (`TestAutorunBlockVectors`)

#### Scenario: a bad go or a bad none limit
- **WHEN** the block says `go: approvers`, `go:` with no value, `limit: none per 1d`, or gives `go:` or `limit:` twice
- **THEN** the tool and the plugin refuse the block with the reason, and it is not read
Test: `tests/test_plan_autorun.py` (`test_a_bad_go_or_none_limit_is_refused`, `test_a_bad_go_is_refused_by_check`); `tests/test_vectors.py` (`AutorunBounds`); `mattermost-plugin/server/autorun_test.go` (`TestAutorunBlockVectors`)

### Requirement: Only the person gives the standing agreement
The person SHALL give the standing agreement of a concept with their own prompt `/playbook autorun <concept> [off]` (or `/ai-playbooks:playbook autorun …`), applied by the prompt hook; no command and no message of a session writes it.
`<concept>` is the folder name of `<dir>/plan.md` found in `playbook.concept_dirs` or among the person's own records — never among the concepts of existing runs — or a path; two concepts of one name and a concept reached through a symlink are refused, and the answer names the real path and the first eight characters of the digest.
The digest SHALL be of the concept, its includes and the files beside it, not of any case.
It SHALL be valid only for the digest of the latest agreed version (agree v1, agree v2, revert to v1 is not valid), and an edit of the concept, an include or a file beside it SHALL withdraw it.
`off` SHALL be sticky for that digest, SHALL withdraw every active record of that name, and SHALL stop no run already started.
The verb SHALL be refused when any claude process above the caller runs with `--agent`, `--bg`, `--bg-spare`, `-p` or `--print` (read in both forms, `--flag=value` and `--flag value`, and inside combined short flags such as `-cp`), or the session runs in the background; a relative path is resolved against the session's directory.
The verb SHALL also be refused when a claude process above the caller was resumed (`--resume`, `-r`, `--continue`, `-c`) and a name the session goes by (the name resumed, `-n`, its title) is a role ai-most knows, or ai-most is installed but cannot say for any one of the names, or it is not the nearest claude and goes by no name at all.
A name SHALL never credit a role: the role for `by:` and `new --case` is the `--agent` of the claude process alone.

#### Scenario: a bot tries to agree
- **WHEN** a session started with `claude --agent devops` sends `/playbook autorun restart-service`
- **THEN** the hook refuses, naming the process flag, and no record is written
Test: `tests/test_plan_autorun.py`

#### Scenario: a bot spells the flag another way
- **WHEN** a claude process above the caller runs with `--agent=devops`, `--print=text`, `--bg=1` or `-cp`
- **THEN** the hook refuses and no record is written
Test: `tests/test_plan_autorun.py`

#### Scenario: a role session restarted with `--resume`
- **WHEN** a session of the role `devops` restarted as `claude --resume devops` (no `--agent`) sends the verb
- **THEN** the hook refuses, naming the role, and the session's role for `new --case` is empty (a draft)
Test: `tests/test_plan_autorun.py` (`test_a_role_session_resumed_without_agent_is_refused`)

#### Scenario: a name or title is not a role
- **WHEN** a session is titled or resumed as `devops` (`-n devops -c`, `--resume devops`), or a bot spawns `claude -p -n devops --resume devops "aipb playbook new --case …"`
- **THEN** its role for `by:` is empty and `new --case` leaves a draft; only `--agent devops` credits the role
Test: `tests/test_plan_autorun.py` (`test_a_name_or_title_of_a_role_never_credits_the_role`)

#### Scenario: a person's resumed session with an ordinary name
- **WHEN** a session started as `claude -n my-work --resume my-work`, a name that is not a role of ai-most, sends the verb
- **THEN** the verb is accepted
Test: `tests/test_plan_autorun.py`

#### Scenario: ai-most cannot say
- **WHEN** a resumed session sends the verb and `aimost inbox known` gives no usable answer
- **THEN** the hook refuses, saying ai-most could not tell
Test: `tests/test_plan_autorun.py`

#### Scenario: one of the names is missing from the answer
- **WHEN** a resumed session goes by two names and the answer of `aimost inbox known` leaves one out
- **THEN** the hook refuses, saying ai-most could not tell
Test: `tests/test_plan_autorun.py` (`test_a_resumed_session_is_refused_when_one_of_its_names_is_missing_from_the_answer`)

#### Scenario: a nested claude resumed with no name
- **WHEN** a claude above the caller's nearest claude was started as `--continue`, `-c` or a bare `--resume`
- **THEN** the hook refuses; the nearest claude resumed with no name stays accepted (residual gap)
Test: `tests/test_plan_autorun.py` (`test_a_claude_nested_in_a_resumed_claude_with_no_name_is_refused`)

### Requirement: A run within the bounds is agreed by the standing agreement
A run created by `aipb playbook new --case <dir>` SHALL be agreed with `via: autorun` and SHALL start without the person when all of these hold: the caller is a named session whose role (the `--agent` of its claude process, never a title) is in `by:`; the standing agreement is current for the concept, its includes and its `concept-file:` hashes; the run's folder holds only `values.env`, read once, without control characters or line separators, duplicates or parse errors; every value is inside its bound; the parsed run has the same skeleton (step ids, kinds, who, after, within, confirm, else, number of steps, curator) as the concept parsed with its placeholders in place; the limit window of the concept is not full (with `limit: none` it never is full).
Otherwise the run SHALL stay a draft with the reason printed; exit codes of `new`: 0 agreed, 3 draft, 1 refused; `--json` prints the outcome.
A caller whose role is not in `by:` SHALL get the ordinary `new --case` and never count toward the draft limit.
The count, the decision, the run's `approve` and the append to the concept's journal SHALL be one step under a per-concept lock, so two triggers cannot both pass a limit of one, and deleting a run folder SHALL reset nothing.
Drafts made by autorun are limited by the same number and announced once per period; with `limit: none` drafts SHALL NOT be limited and every draft SHALL be announced.
The checked bytes and the recorded bytes SHALL be the same read.
A person's step or a Confirm go inside such a run SHALL still wait for the person.

#### Scenario: a repair starts on its own
- **WHEN** the concept `restart-service` is agreed to run on its own with `SERVICE in (api, worker)`, `by: devops`, `limit: 3 per 1d`, and a session of the role `devops` creates a run with `SERVICE=api`
- **THEN** the run is agreed by autorun, `approve` names that session in `by` and the person in `standing_by`, the first step is announced to its actor, and the person gets one line

#### Scenario: outside the bounds
- **WHEN** the same session creates a run with `SERVICE=db`
- **THEN** the run is a draft, `new` exits 3 with "out of bounds: SERVICE=db is not in (api, worker)"
Test: `tests/test_plan_autorun.py`

#### Scenario: no limit lets every run and draft through
- **WHEN** a concept agreed with `limit: none` has five runs and four drafts created by a listed role
- **THEN** every run is agreed by autorun, every draft stays a draft, and each draft is announced
Test: `tests/test_plan_autorun.py` (`test_no_limit_lets_every_run_and_draft_through`), `tests/test_plan_request.py` (`AskStanding`)

### Requirement: The person is told which runs started on their own
`show` and `ls` SHALL mark a run agreed by autorun and name the bot and the person of the standing agreement; the [handover](../../../../../docs/glossary.md#handover) SHALL tell the person of every start in one line after the fact.
`aipb playbook concepts` SHALL list the concepts that carry the block with their standing agreement (none, agreed, withdrawn, off), and `aipb playbook show concept <name>` SHALL print what the person agrees to: the concept expanded with its includes, the bound of each placeholder, the files beside it and the digest.
The card of the standing agreement of a shared concept (`aipb playbook autorun-ask`) SHALL name the limit and, when the block says `go: none`, SHALL say that the runs the standing agreement allows start on their own without a go card, and that a person's step still waits for the person.

#### Scenario: show of an autorun run
- **WHEN** a run was agreed by autorun
- **THEN** `show` prints "agreed by autorun (standing agreement of <person> @<digest8>), started by <bot>"
Test: `tests/test_plan_autorun.py`

#### Scenario: the card names the limit and go: none
- **WHEN** `aipb playbook autorun-ask <name>` builds the card of a concept whose block says `go: none` and `limit: none`
- **THEN** its description names the limit and says no go card is asked for the runs the standing agreement allows, and its "keeps" says a run of an autorun role starts without a go card
Test: `tests/test_plan_request.py` (`AskStanding.test_the_card_names_no_go_card_and_no_limit`, `AskStanding.test_the_card_names_the_limit_and_the_go_of_an_approver`)
