# Change: draft runs — the right card's mode and term, value rules, step approval, stop and resume, page controls

## Why

A draft playbook (`Mode: draft`, D101, D102) agrees a frame once and records its steps as revisions with no card per step.
It is meant to be fast to create and debug on real tasks: one editable deal, steps and values changed during one run, done steps and their proofs kept, without a new deal or repeating done work.
Today the draft leaves four gaps: a changed value is a frame edit (a new agreement, a withdrawn right, a re-agreement card and dropped marks); a person cannot ask to approve each step revision before it starts, nor stop a run and resume it later; a right has a term of at most seven days and its card asks no mode; the playbook's and run's pages have no controls for any of this.

Six decisions were agreed with the maintainer on 2027-01-01 (design, Context and D1–D10):

- the playbook's page only orders cards, and the person's press on the card is the decision (the rule of Decision 7, D46, stays);
- during a run the author changes step revisions and values without a card and without withdrawing the right; an edit of the frame stays a person's card on the same run;
- a value may be tied to a rule agreed in the frame: the executor reads the value from the rule and records the old and the new, and the rule itself is agreed in the frame;
- the right card (a grant or a standing agreement) asks the mode: `step-by-step` (a person approves each step's revision before its start) or `bypass` (within the mandate the author writes and starts revisions without cards, as today);
- the right card also carries the term, including «без срока» (no term — until the person withdraws it) or the term ladder, together with the mode; «без срока» is offered on the card of any right (a standing agreement or a grant, any set — mixed or not); the recommendation «без срока» is for a right that covers a draft playbook, while a right without a draft keeps today's card (recommended: the full term of the ladder) with «без срока» added as an option;
- a run stops on a card and resumes on a card — the same run, with its done steps, proofs and attempts; a cancellation stays a separate card.

## What changes

- The right card of a right that covers a draft asks the mode and the term; the card of any other right asks the term with «без срока» added as a variant.
  A grant or standing agreement that covers a draft carries `mode` (`step-by-step` or `bypass`; an empty mode on a draft right given before this change reads as `bypass`) and a term that may be no term (until withdrawn) for any set.
  The mode is read by the right card, the mandate and the start guard; a run re-binds to the right in force (the re-binding rule of the modes change, its D6) and the mode in force governs; a change of the mode or the term is a new card: ordering it over an active right of the same digest is accepted (no 409, no `ErrStandingGiven` or `ErrGrantGiven`), the press closes the old right as withdrawn (`withdrawn_why: replaced by a new card`), and a declined, lapsed or refused card changes nothing; the withdraw card still ends a right.
  A go-card draft run is `bypass`.
- A draft value may be tied to a rule of the frame and actualized in the run.
  The frame gains `Rule <NAME>: <command>` (one per value): a read command whose first non-empty output line is the value.
  `aipb playbook value <name|run-id> <NAME>` runs the rule's command and records the old, the new, the rule, who, the proof (the value line) and the frame digest, with no card and no frame edit; for a plugin run the CLI takes the rule and the current declared values from the server's agreed frame and journal, and the server checks the value, the actor, the state and the declared rule without re-running the rule.
  The `Allow` `*` match uses the run's current declared values, including the actualized ones; a recorded revision stays as it was proved with its then-value; a rewritten revision re-opens its step and its dependants as before; a changed default value in the concept stays a frame edit (a contract edit with the carry rule of the modes change, D102).
- Step approval in `step-by-step`.
  Recording a revision orders one approval card in the run's thread (step id, revision, the step's rows in words, the frame bounds bearing on it, card-safe).
  The go card's addressees press it; the press records an approval bound to the step, the revision and the frame digest.
  In `step-by-step` a start is refused until the current revision is approved; the author's start with changed text records its revision first and is then refused as unapproved — the one exception to the modes change's rule that a failed changed start leaves no revision; retries of the same revision and a `take` need no new card, a changed revision needs a new card; `bypass` asks nothing; a frame edit ends the approvals of the old digest.
- Stop with resume.
  «Остановить прогон» orders a card; the press puts a draft run in `held` («приостановлен»): the mandate refuses work, steps do not start, reminders, nudges and the watchdog do not fire, and the clocks (`within:`, the mandate cap, the go's fresh window) exclude the held time counted from the journal records.
  The author may still record revisions, an open attempt is settled by `done`, `fail` or `wait`, and a cancellation stays a separate card.
  «Продолжить прогон» orders a resume card; the press resumes the same run with its steps, proofs and `Attempts:` count.
- The page controls of a draft.
  The playbook page of a draft gains "Give the right…" (a person's request to `POST /api/v1/playbooks/{name}/right-request` that orders the right card asking the mode and the term); the run page gains "Stop run" and "Resume run" (requests to `hold-request` and `resume-request` that order their cards); the approval card is ordered by the plugin at the revision and the page shows the wait.
  Every control only orders a card; the press is the act.
  Existing buttons (Start, Request cancel…, Request archive/restore, Request withdraw, the stale batch) stay.

## Out of scope

- A new kind of right (the right stays the GO, the grant or the standing agreement).
- A person's press on a step of a `bypass` run or on a value actualization.
- A draft in the table format.
- An edit of the frame without a card.
- Hold and resume of a local run.
- Rolling back a performed operation.

## Impact

- Specs: `playbook` — MODIFIED: "A draft playbook agrees a frame, and its steps are step revisions"; "The frame bounds are checked on every revision and on the mandate"; "A run's page is a pipeline of jobs with the log of one, and decides nothing"; "What waits for the viewer lists every card addressed to her, and a run is cancelled only by who may order it"; "A page may order the card of a cancel or an archive, and the press is the act"; "A standing agreement has a term, lives on cards in the playbook's thread and has its own page"; "A grant lets a role run a set of playbooks for a term and has its own page".
  ADDED: a draft value tied to a rule of the frame is actualized in the run; the right of a draft carries the approval mode and the term; in `step-by-step` a person approves each step revision before its start; a draft run stops with a card and resumes with a card; a draft's page orders cards and decides nothing.
- Code: Python `src/aipb/plan_draft.py` (the `Rule` grammar and check, the current declared values, the revision bounds), `plan_format.py`/`plan_blocks.py`/`plan_source.py` (the frame header), `plan_store.py` (`actualized` and `approved` records, the current values, the held value), `plan.py`/`plan_run_marks.py` (the `value`, `hold` and `resume` verbs, the hold and resume requests, the local approval card, the local right mode, `show`), `plan_autorun.py`/`hooks.py` (the local standing agreement's mode, the «без срока» option, `/playbook agree <name> <step> rev <n>`), `plan_lifecycle.py`/`plan_cards.py` (the approval and hold/resume card text), `bridge.py` (the new routes); `mattermost-plugin/server/` — `plan_parse.go` (the `Rule` line), `draft.go` (the value route, the bounds with actualized values, the approval start guard and the changed-start exception), `mandate.go` (the rule command, the approval and held refusals, the mode), `standing.go`/`grants.go`/`standingcard.go`/`presscard.go` (the mode and no-term on the right and its card, the «без срока» option, the same-digest replacement, the approval and hold/resume presses), `lifecycle.go`/`runs.go`/`runs_api.go`/`waits.go`/`clockrules.go`/`clocktick.go`/`orders.go` (the `held` state and the held time from the records, the hold and resume cards, the shifted clocks, the new waits, `right_mode`/`right_term`/`held`/`may_hold`/`may_resume`), `api.go` (the new routes, `right-request`), `orders.go` (`OrderHold`, `OrderResume`), `migrations.go`/`sqlstore.go` (migration 21: the new event fields `name`, `old`, `new`, `rule` and the `mode` columns on `aipb_standing` and `aipb_grant`; no stored held total), the pages (`mattermost-plugin/webapp/main.js`), `lang.go` (the state word «приостановлен»), `contrib/aimost/playbooks.py` (the mark verb `value`, version 0.7.0).
- Tests: new `tests/test_plan_draft_run.py`; extended `tests/test_plan_modes.py`, `tests/test_vectors.py` (ParseDraftRules, StandingTerms, GrantLines), `tests/test_plan_run_marks.py`, `tests/test_aimost_plugin_playbooks.py`; shared vectors `tests/vectors/parse-draft-rules.json`, `tests/vectors/standing-terms.json`, `tests/vectors/grant-lines.json`; new `mattermost-plugin/server/draft_run_test.go`, extended `mattermost-plugin/server/pg_test.go`, `mattermost-plugin/server/modes_test.go`; `mattermost-plugin/webapp-test/main.test.js`; mutants in `tools/mutations-playbook-model.json`, `tools/mutations-playbook-cli.json`, `tools/mutations-playbook-run-marks.json`, `tools/mutations-playbook-plugin-run.json`, `tools/mutations-playbook-aimost.json`, `tools/go-mutations-plugin.json`.
- Docs: `docs/decisions.md` D103–D107 (placeholders in this change, written with their code in the same change that lands them); `docs/guide.md` (the right card's mode and no term, value rules, step approval, stop and resume, the page controls); `docs/glossary.md` new terms `frame`, `revision`, `permit`, `value rule`, `step approval`, `held`, and the entries `mode`, `grant`, `standing agreement`, `mandate` updated.
