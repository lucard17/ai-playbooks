# Design — draft-run (the right card's mode and term, value rules, step approval, stop and resume, page controls)

## Context

A draft playbook (`Mode: draft`, design D12–D17 of the modes change, D101 and D102) agrees a frame once and records its steps as revisions with no press per step.
The frame is the ordinary headers, the values, README, files and includes, and the frame headers `Author:`, `Performers:`, `Allow <name>: <words>`, `Order:`, `Once:`, `Require:`, `Must:`, `Attempts:`.
Its digest is `sha256("draft v1\n" + <the concept text with every line between the ```playbook fences dropped>)`, and every agreement, standing agreement, grant, mark and mandate of a draft is keyed on it.
A step exists as an append-only journal record, a revision (`ev: revision`, the step, the revision number, the text already expanded with the values, its fingerprint, who recorded it, the digest, the time); the author starts with the text (recording a revision in the same transition), a performer starts the recorded revision with `--rev` and no text; a changed revision re-opens its step and its `after` dependants; the frame bounds are checked on the revision and on the mandate; a `Once:` operation has a check, a reserve and a `permit` record; `aipb playbook draft finish` records completion with evidence per `Must:` criterion; `aipb playbook draft export` writes a concept folder.
The right is today's GO card, standing agreement or grant, keyed on the frame digest.
A card of a run or of a playbook is ordered by the plugin's own bot in the thread; the person's press is read from the edge's press record and checked on the server; the page only orders cards (Decision 7, D46).
In this file, D1–D10 are this change's own decisions; a decision of the modes change is named with it ("the modes change, its D6", "the modes change, its D13"); other D-numbers above 100, and D25, D42, D46, D50, D53, D65, D77, D78, D94, are decisions of `docs/decisions.md`.

**Agreed with the maintainer, 2027-01-01** (the six decisions this change settles):

1. The page orders, the card decides: controls on the playbook's page only order the card of the edge into the playbook's thread; the person's press on the card is the decision.
   No button on the plugin page changes state by itself.
2. Steps and values change without a card; the frame stays: during a run the author changes step revisions and values without a card and without withdrawing the right; changing the frame (`Allow`, `Order`, `Once`, `Require`, `Must`, `Attempts`, `Author`, `Performers`) stays a person's card on the same run (the contract-edit path of the modes change, D101/D102).
   The mode decides the approval of steps (4).
3. Version actualization by a rule agreed in advance: a value may be tied to a rule agreed in the frame (the current prod version of an application before its individual rollout — SHA).
   The executor reads the value from the rule and records it (the old and the new), he does not choose the number.
   Consent to the old value does not carry to a new one by itself: the rule itself is agreed in the frame.
4. Two modes, chosen on the right card (a grant or a standing agreement): `step-by-step` — the person approves each step's revision before its start (a card with the step's text and the frame bounds; the start is allowed only for an approved revision; retries within `Attempts:` need no new card; a changed revision needs a new card) — or `bypass` — within the mandate the author writes and starts revisions without cards (today's D101/D102 behaviour).
5. The right card also carries the term, including without a term: a grant or standing agreement of a draft offers «без срока» (no term — until the person withdraws it) or the term ladder, together with the mode; the right governs all runs under it; a change of the mode or the term is a new card, and the withdraw path still ends the right.
   Agreed later the same day: «без срока» is offered on the card of any right (a standing agreement or a grant, any set — mixed or not); the recommendation «без срока» is only for a right that covers a draft playbook, while a right without a draft keeps today's card (recommended: the full term of the ladder) with «без срока» added as an option.
6. Stop with resume: «Остановить прогон» orders a card; after the press the run stops (steps do not start, reminders do not fire), the author can still edit steps, and a new press resumes the same run with its done steps, proofs and `Attempts:` count; a cancellation (closing the run for good) stays a separate card.

## Decisions

### D1. The page orders, the card decides

Agreed with the maintainer, 2027-01-01 (decision 1).
Every new control on a page of a plugin run — "Give the right…" on the playbook's page, "Stop run" and "Resume run" on the run's page — only asks the plugin's bot to draw a card of the edge in the playbook's or the run's thread; nothing changes until a person presses the card, and the press is read from the edge's press record and checked on the server, as a cancel or an archive card is (D46, D25, D94).
No page button calls a route that changes a run or a right by itself, and the page says so beside the control.
One open order of a kind per target (a run, a playbook), as orders are kept today.
The step approval is not a page button at all: the plugin orders its card when the author records a revision (D5), and the page only shows that the run waits for it.
Who may order: a person, through a request route of the page (as "Request cancel…" and "Request archive" are asked today), who may press the card: for the stop and resume cards a person who may order a cancel of the run (`mayOrderCancel`: an approver of the playbook, the person the playbook's name belongs to, or the person who asked for the run, and a Confirmer when the server names any); the request routes are person-only and refuse a bot (403).
From the command line `aipb playbook hold <run-id> --why "…"` and `aipb playbook resume <run-id> --why "…"` do not post to the request route: as `aipb playbook cancel` does, the CLI draws the card in the run's thread through the bridge (the line `hold run <run-id> why <whyHash>` or `resume run <run-id> why <whyHash>`, the same addressees as the cancel card) and sends the edge press record to `POST /api/v1/runs/{run}/hold` (or `/resume`), whose caller check is the one of `/cancel` (`lifecycle.go`): the plugin's own bot or a bot of a person who may order the cancel card (`mayOrderCancel`).
For the right card the person-route `POST /api/v1/playbooks/{name}/right-request` (D7, D8) is asked by an approver of the playbook (and a Confirmer when the setting names any); the standing card route `POST /api/v1/playbooks/{name}/standing/card` and the grant card route `POST /api/v1/grants/card` stay bot-only as they are.

### D2. The right card of a draft asks the mode and the term, including no term

Agreed with the maintainer, 2027-01-01 (decisions 4 and 5).

**Modes.** The two modes are `step-by-step` and `bypass`.
They live on the right record: `Standing.Mode` and `Grant.Mode` (`json:"mode,omitempty"`), one of `step-by-step`, `bypass`; empty on a right that covers no draft playbook (a strict or flexible playbook's mode is its own `Mode:` line, unchanged).
A draft right whose mode is empty — a right given before this change, when the field did not exist — SHALL read as `bypass` (compatibility with today's D101/D102 behaviour).
A right that covers a draft — a standing agreement of a draft playbook, a grant whose snapshot holds a draft — SHALL be given with a mode, chosen on its card.
A go card is not a right card: a draft run started by a person's Start or a bot's request with a go card carries no mode on a right and is `bypass` (the modes change, D101/D102, D17: a revision that passes the frame is recorded and started with no card).

**Term.** Any right — a standing agreement or a grant, of any set, a mixed one included — MAY be given with no term: `term none` — `TermSecs 0`, `Until 0`, it never expires and ends only by the withdraw card, by being replaced by a new right of the same digest (below), or by a frame edit (a contract edit withdraws it as today).
`aipb playbook grant-ask … --term none` SHALL be accepted for any set; with no term asked the card offers «без срока» and the standard ladder up to `7d`.
The standing card offers «без срока» and, when the block names a `term:`, the ladder of that term (a block without `term:` offers «без срока» alone); the grant card offers «без срока» and the ladder of the asked term (the `7d` ladder for `--term none`, the `1s`–`7d` range still accepted).
Because «без срока» is always an option beside a term, a ladder that has one option today (a single-term block such as `term: 30m`, a grant term of 30m or less) is asked on an ask card with two options — «без срока» and that term (no longer a confirmation card); a right without a draft and a block without `term:` keeps today's confirmation card (the no-term agreement), and for a draft card the term part has «без срока» alone.

**The card.** A right card of a draft is one ask card with two parts (a card of the edge carries several parts); a card of a right that covers no draft playbook keeps today's single part for the term.
- the mode: the options `step-by-step` and `bypass`, each with a one-line meaning (`a person approves each step's revision before its start`; `the author writes and starts revisions within the frame, with no card per step`), the recommended option `step-by-step`;
- the term: the options «без срока» (`no term` in English) first and then the term ladder (`30m, 1h, 2h, 4h, 8h, 12h, 1d, 2d, 3d, 7d`, the full term last, or the single term of the block); the recommended option SHALL be «без срока» on a right that covers a draft playbook, and, on a right that covers no draft playbook, the full term of the ladder as today («без срока» stays offered as a variant).
The edge line of the card binds the choices: `standing playbook <name> on digest <digest> mode <mode> term <term|none>` for a draft playbook and `standing playbook <name> on digest <digest> term <term|none>` otherwise; `grant playbooks to <role> <kind>:<value> term <term|none> mode <mode> set <digest12>` for a set holding a draft playbook and `grant playbooks to <role> <kind>:<value> term <term|none> set <digest12>` otherwise; the press reader recomputes the parts from the line (as it recomputes the ladder today), so a press cannot swap a mode or a term for another; a press carrying a mode or a term the card did not offer marks nothing.
The draft card keeps its frame lines (the modes change, D101: at most four lines of at most 200 characters, the longest cut first, an ellipsis for what does not fit) and shows the `Rule` lines too (D4), plus one line naming what each mode gives in short (the card is drawn before a press, so neither mode is chosen yet).
The withdraw card and the withdraw path stay as today (D65, D77): any confirmer may withdraw a grant, and a standing agreement as today.

**What reads the mode.**
- The right card asks it and states its meaning.
- The mandate: in `step-by-step` a work command of a draft step is covered only when, beside every other bound, the step's current revision carries an approval under the run's current frame digest (D5); in `bypass` the mandate is as today.
- The start guard: in `step-by-step` a start of a draft step is refused until the step's current revision is approved under the run's current frame digest; in `bypass` no approval is read (D5).
The mode of a run is the mode of the right it is bound to: the grant or standing agreement its `grant_id` / `standing_id` names, or the right in force once it re-binds.

**A new right of the same digest.** Ordering a card of a right over an active right of the same digest SHALL be accepted (no 409, no `ErrStandingGiven` or `ErrGrantGiven` for this case): the press closes the old right as withdrawn (`withdrawn_why: replaced by a new card`) and keeps the new right with its own id, its `mode` and its `term`; a card that is declined, lapsed or refused SHALL change nothing (the old right stays active).
Every run of the old right of that digest re-binds to the new right at its next accepted mark — the re-binding rule of the modes change (its D6): `standing_id` (or `grant_id`) becomes the new right's id, the mark names the right — and the mode in force (the new right's) governs from that mark: a run moving from `bypass` to `step-by-step` refuses the start of an unapproved current revision and orders its approval card once; a run moving from `step-by-step` to `bypass` starts revisions recorded after with no card, and an approval made before the re-bind has no effect in `bypass`.
A grant keeps today's 409 for an active grant of the same selector and another set digest.
A run whose right simply ended (expired or withdrawn, no new right) stays refused with `agreement-ended` until a new right of the same digest is given, which re-binds it the same way.

### D3. Steps change without a card; the frame stays

Agreed with the maintainer, 2027-01-01 (decision 2).
During a run the author records and changes step revisions (`aipb playbook step`, the author's start with the text) without a card and without withdrawing the right — as today (the modes change, its D13: no publication per step); the mode decides the approval of a start (D5).
Changing the frame — any of `Allow`, `Order`, `Once`, `Require`, `Must`, `Attempts`, `Author`, `Performers`, `Rule`, `Mode`, or any other byte outside the playbook block (headers, goal, prose, values, README, files, includes) — is a frame edit: the frame digest changes, the agreement ends, a standing agreement and a grant are withdrawn, and the running draft is offered the re-agreement card that moves it under the same run id; its revisions stay (journal), and its marks are carried by the rule of the modes change (D101/D102: a changed value in the template, a named file or an `after` ancestor drops the step and its transitive dependants; independent marks stay; every earlier digest is compared with its own old version; a missing old copy drops the marks of that digest).
Nothing of this changes from the modes change (D101/D102); it is stated here so that D4's in-run actualization is not taken for it.

### D4. A value tied to a rule agreed in the frame, actualized in the run

Agreed with the maintainer, 2027-01-01 (decision 3).

**The frame line.** A draft frame may carry `Rule <NAME>: <command>`, repeatable, one per value, a frame header outside the `playbook` block beside `Allow`, `Order`, `Once`, `Require`, `Must`, `Attempts`.
- `<NAME>` is a value name (`[A-Z][A-Z0-9_]*`) that the concept declares or uses (a value of its values file or `Bounds:`, or a `${NAME}` in its text).
- `<command>` is one line of one or more words separated by single spaces after collapsing, with no control character, no `*` and no `${…}` placeholder (a rule is fixed text, compared as written); the first word (the program) is literal.
- `check` refuses: a `Rule` line in a strict or flexible playbook or on a table plan (`Rule: is a frame header of a draft playbook — add Mode: draft`); a bad value name; a name the concept does not declare or use (`Rule <NAME>: is for a value the concept does not use`); a second rule for the same name (`Rule <NAME>: is written twice`); an empty command, a control character, a `*` or a `${` in the command.
- The parsed concept carries `frame.rules` = `{NAME: [words]}` (source order); the shared vectors `tests/vectors/parse-draft-rules.json` pin the shape and the refusals on both sides.
- The `Rule` line lies outside the block and is part of the frame text: an edit of a rule is a frame edit (D3).
  The draft card shows the `Rule` lines among the frame's lines (D2).

**The value.** A rule is a read command that prints the current value of `<NAME>`: its first non-empty line of standard output, trimmed.
The person agreed the rule, not a number: consent to the old value does not carry to a new one by itself — the rule itself is agreed in the frame.

**The act.** `aipb playbook value <name|run-id> <NAME>` (a plugin run: the route `POST /api/v1/runs/{run}/value`, body `{"name", "new", "proof", "sid"}`; a local run: the local journal): for a plugin run the CLI takes the `Rule <NAME>` command and the run's current declared values from the server's agreed frame and journal (`GET /api/v1/runs/{run}`: the frame and the events), not from a local copy of the concept file; for a local run it takes them from the local frame and journal.
It runs the rule with no shell (the exact words as argv, with a timeout), takes the first non-empty trimmed line of its standard output as `new`, and sends that value line as `proof` (at most 200 characters — the proof is the value line, never the raw output of the rule).
- The server does not re-run the rule (it runs no command for a client): it checks that `new` is a valid value of `<NAME>` (the alphabet and the length below), the actor, that the run is `running` and that the agreed frame declares `Rule <NAME>`.
  `old` it takes from the run's journal; `new` is the client's claim of what the rule printed, and the trust boundary is named in Risks: a session of the author or a performer can record any value that passes the alphabet, as it can already write any revision text; the person agreed the rule, not a check by the server.
- `old` is computed by the store from the journal, never from the client: the run's current declared value of `<NAME>` before this record (the latest `actualized` value of `<NAME>` under the run's current frame digest, else the run's own value, else the concept's default; the empty string when the concept declares no value for `<NAME>` and none was actualized).
- A `new` equal to `old` answers `unchanged` and writes no record (like a repeated revision text).
- `new` SHALL be a single line of the value alphabet `[A-Za-z0-9._:/@,=+-]`, 1 to 200 characters, with no control character; a bad `new` is refused with the rule (`the value of <NAME> is not a value: one line of 1 to 200 characters of the value alphabet`).
- Who: a session of the frame's `Author:` or of a `Performers:` name (the same actor resolution as the draft's marks); another session is refused (`only the author or a performer of the draft records a value`).
  When: the run is running (`requested`/`queued`/`lapsed`/`declined` refuse as marks do; `cancelled`, `stopped` and `finished` refuse; `held` refuses, D6), the right is current, and the frame declares `Rule <NAME>` (`the frame has no rule for value <NAME>`).
  No card in either mode: the rule is the agreed source and the record is evidence, not a choice.
- The record: `{"ev": "actualized", "name": "<NAME>", "old": "<old>", "new": "<new>", "rule": "<command words>", "by": "<actor>", "proof": "<the value line>", "sha": "<frame digest>", "via": "api"|"cli", "origin": "plugin"|"aipb", "ts", "t"}` (with `sid` as marks carry it).
- Two concurrent actualizations serialise under the run's lock (`transit`, or the local journal's file lock): each records the `old` it saw, and the later record is the current value.
- An `actualized` record counts for the frame digest it names: after a frame edit and re-agreement the value falls back to the new frame's values until the rule is read again under the new digest; an old-digest record is history only.

**The current declared values.** The run's current declared values are the concept's values (the defaults), overridden by the run's own values, overridden per name by the latest `actualized` record of that name under the run's current frame digest.
They are used by:
- the `Allow` `*` match on a revision record and on the mandate: a `*` word SHALL be a concrete value of the concept's values, the run's values or an actualized value (the modes change, its D101 rule, widened);
- the CLI when it expands the step text sent with a start or with `aipb playbook step`; for a plugin run the CLI takes the current declared values from the server's frame and events (`GET /api/v1/runs/{run}`), not from a local copy of the concept file, and the plugin checks the bounds against its own current values;
- `show` (`<NAME>: <new> (actualized from <old> by <who> at <t>)`) and the run page.

**Marks and revisions.** A recorded revision's text is immutable and already expanded: an actualization does not change any recorded revision, does not drop or re-open any mark, and does not reset `Attempts:`.
A done step keeps its proof as it was proved with its then-value.
Only a rewritten revision re-opens its step and its dependants by the rule of the modes change (its D13, its `after` closure); the values and files a step reads are compared for the carry rule of the modes change (D102) on a frame edit only, not by an actualization.

**The distinction from a frame edit.** A changed default value in the concept's values file (or in a run folder's `values.env`) is a frame edit (D3): the digest changes, the right is withdrawn, the re-agreement card is ordered, and the carry rule of the modes change (D102) drops the steps whose template reads that value and their transitive `after` dependants.
The in-run actualization is a separate, new path: no digest change, no card, no withdrawal, no mark drop by itself; what re-opens a step is its own rewritten revision, if any.
The guide states the two side by side.

**Worked example (the release example).**
```
# Playbook: release the application on host-a
Goal: the application runs the current prod version (1.4.2 today) and the act names it
Mode: draft
Author: builder
Performers: builder, devops
Allow launch: bin/app-deploy release host-a *
Allow act: bin/app-act release host-a *
Allow read: bin/app-deploy host-a --version
Rule VERSION: bin/prod-version
Order: launch, act
Once: launch
Require: the prod build of the version is green
Must: `bin/app-deploy host-a --version` names the launched version
Attempts: 8
```
The values file holds `VERSION=1.4.2` (the old version agreed with the frame).
The example parses and passes `check` with its two steps `0700-launch` (`do`: `` `bin/app-deploy release host-a 1.4.9` ``, `ensure`: `` `bin/app-deploy host-a --version` returns 1.4.9 ``) and `0800-act` (`after: 0700-launch`, `do`: `` `bin/app-act release host-a 1.4.9` ``, `ensure`: `` `bin/app-deploy host-a --version` returns 1.4.9 ``): each `Allow` pattern has its `*` at the fourth word, and the `Must:` line carries a backticked command, as the frame check requires.
- Steps `0050-preflight` … `0600-config` were done under `VERSION=1.4.2`: each has its revision and its `done` proof, and its marks stand.
- Before the launch the author (or a performer) runs `aipb playbook value run-… VERSION`: the CLI runs `bin/prod-version`, the rule prints `1.4.9`, and one `actualized` record holds old `1.4.2`, new `1.4.9`, the rule `bin/prod-version`, the value line as proof, who, and the frame digest.
  No card, no frame edit; the agreement and the right stand.
- The author rewrites `0700-launch` (its `do` names `1.4.9`) and `0800-act` (its `ensure` verifies the version actually launched with `bin/app-deploy host-a --version`).
  The `Allow` `*` word takes `1.4.9` because it is now a current declared value; both are new revisions (`rev`+1), each re-opens its step and its dependant (`0800-act` follows `0700-launch`); steps `0050–0600` keep their revisions and proofs; `Attempts:` is not reset and the new starts count.
- If `0700-launch` was already started under its old revision and its command may have run: the step has an open attempt, so a new revision is refused until the attempt is closed on the record (`fail` or `wait`, or `done` if it finished).
  The actor reconciles the effect first — reads the live version with a read-only step or a `Require:` condition — and records the outcome.
  The `Once: launch` permit settles it: a `done` closes the launch for good, so a repeat launch at the new version is refused; a `fail`/`wait` frees it only when its reason or proof says `not run` (the command did not take place) and within `Attempts:`.
  If the old launch stands, `0800-act` is rewritten to verify the version actually running; the new launch is not repeated.

**The mandate.** The mandate covers the frame's rule command (run by a session of `Author:` or of a `Performers:` name while the run is running and the right is current) so the confirm guard asks no card for the read; the covered `why` names the value rule (`the rule of value <NAME> in the frame`).
The mark `aipb playbook value run-<id> <NAME>` is a covered mark of the run (the mandate's mark pattern and `contrib/aimost/playbooks.py` name `value`, version 0.7.0).

### D5. Step approval in `step-by-step`

Agreed with the maintainer, 2027-01-01 (decision 4, second half).

**Bypass** is today's behaviour (the modes change, its D101/D102 and D17): no card per revision; the revision is recorded and started by the ordinary mark path; the person's press was the frame or the go card.

**Step-by-step** — the person approves each step's revision before its start:
- **Who presses**: the same addressees as the go card — an approver of the playbook, and a confirmer when `Confirmers` is set (`goAddressees`, D25, D94) — checked from the edge press record.
- **How the card is ordered**: the revision record orders it — in the same transition (`transit`) that writes a `revision` record in a run whose governing mode is `step-by-step`, the plugin orders one approval card in the run's thread.
  One card per (step, revision, frame digest): a revision that already has an `approved` record or an open approval order under the same frame digest orders nothing; a new revision (`rev`+1) orders its own card and closes the open approval card of the step as stale; an unchanged text records no revision and orders nothing.
  No other event orders this card.
- **The card**: a confirmation card to the go card's addressees; line `approve run <run-id> step <step> rev <n> fp <fp12> digest <digest12>` (the fingerprint and the frame digest at their 12 hex digits, as the other lines do); title `Approve step <step> rev <n> of run <run-id>?`; the text shows the step's rows in words — `say`, `who`, `after`, the windows, `require`, `do`, `ensure`, `else`, `within` — and the frame bounds that bear on it: the `Allow` names its operations match, its place in `Order:`, the remaining `Attempts:` — under the card rules (a line of at most 200 characters, at most seven steps of a confirmation card, command characters cleared and escaped as the plan post does, an ellipsis at a word for what does not fit; the full revision is on the run's page); the card carries no command block.
- **The press**: checked from the edge press record (record, line, addressees, answer yes); a press for another revision or another frame digest marks nothing (`this card approves step <step> rev <n>, not rev <m>`); a repeated press of the same record answers the same record (`dup`).
  It appends `approved`: `{"ev": "approved", "step": "<step>", "rev": <n>, "fp": "<fp>", "by": "<login>", "record": "<press record>", "sha": "<frame digest>", "via": "api", "origin": "plugin", "ts", "t"}`, and closes the open approval order.
  The approval is bound to the step, the revision number and fingerprint, and the frame digest.
- **The start guard**: in `step-by-step` every start of a draft step — the author's start with changed text (the revision is recorded first, then the start check refuses and orders its approval card), a start of the current revision (`--rev` or the latest, by the author or a performer), a same-text start — is refused unless the step's current revision (`rev`, `fp`) carries an `approved` record under the run's current frame digest: `the step <step> rev <n> is not approved: in step-by-step mode a person approves the revision before its start`.
  A refused start records no start and consumes no go and no attempt; the approval card is ordered once for that revision if none is open.
- **An intentional exception to the modes change's D101 rule.** By the modes change (its D101), a changed start that fails its guard (window, `Order:`, `Attempts:`, `Confirm` go, and the like) records no revision: a failed changed start leaves no revision (`tests/test_plan_modes.py`, `Draft.test_a_failed_changed_start_leaves_no_revision`; `mattermost-plugin/server/modes_test.go`, `TestDraftAFailedChangedStartLeavesNoRevision`).
  In `step-by-step` the author's start with changed text records its revision first, and then the approval guard refuses the start — the revision stays (it is the thing the person is asked to approve), and its approval card is ordered.
  That is the one case where a changed start that starts nothing leaves a revision; every other refusal keeps the modes change's rule, and in `bypass` a failed changed start leaves no revision as before.
  The existing tests stay for the other guards and for `bypass`; a new test pins the step-by-step exception.
- **Retries**: the approval is of the revision, not of an attempt: a new attempt of the same revision (after `fail` with `fix` remaining, `wait`, a `take`, a recovery or loop pass) needs no new card; `Attempts:` still counts every start.
- **A changed revision** (`rev`+1, or a frame edit's new digest) has no approval under the current digest: a new card is needed.
  After a frame edit re-agrees the run to a new digest, the approvals of the old digest do not carry; the re-agreement orders one approval card for the current revision of the step in hand (when a revision exists), and any other step's refused start orders its own card.
- **The mandate** in `step-by-step` covers a draft work command only when, beside every other bound, the step's current revision carries an approval under the run's current frame digest (`the step <step> rev <n> is not approved: in step-by-step mode a person approves the revision before its start`), so a frame edit that ended the approval refuses work until the new card is pressed.
- In `bypass` no approval card is ordered and no approval record is read (an approval made under an earlier step-by-step right has no effect after a re-bind to `bypass`); a go-card draft run is `bypass`.
- **Local tool**: see D9.

### D6. Stop with resume

Agreed with the maintainer, 2027-01-01 (decision 6).

**The state.** A plugin draft run that has begun and is `running` may be stopped with a card and resumed with a card.
The state is `held` (phase `PhaseHeld = "held"`): resumable, not final, and not colliding with the per-step reminder pause (`pause` / `nudges-paused`, D53) or the final fold states `stopped` and `cancelled`; `runOver` is false for it; the page shows `held` («приостановлен», distinct from `stopped` «остановлен», `lang.go`).
Only a draft plugin run: a non-draft plugin run refuses (`hold and resume are for a draft run`), a mirror run refuses as a cancel does.

**The hold card.** The run page's "Stop run" button («Остановить прогон») posts `POST /api/v1/runs/{run}/hold-request` (body `{"why"}`, a line of 1 to 200 characters like a cancel reason) — a person's route like `cancel-request`, a bot is refused 403; the plugin's own bot draws the card in the run's thread.
`aipb playbook hold <run-id> --why "…"` draws the same card through the bridge, as `aipb playbook cancel` draws the cancel card, and sends the edge press record to `POST /api/v1/runs/{run}/hold` (below); it does not post to the request route.
The card goes to the cancel card's addressees (an approver of the playbook, and a confirmer when `Confirmers` is set; the person the playbook's name belongs to; and, for a run a person started, the person who asked for it — D42, D94).
One open order of its kind per run (`OrderHold`); the card lives `CardTTLHours` (2 h) as a cancel card; its line is `hold run <run-id> why <whyHash>`.
A refused, declined or lapsed press changes nothing.

**The press** (`POST /api/v1/runs/{run}/hold`, body `{"record", "why"}`, on the edge press record): the caller is checked as `/cancel` checks it — the plugin's own bot or a bot of a person who may order the cancel card (`mayOrderCancel`); the record is checked (record, line, addressees, a confirmer when set); refused when the run is over (`the run is over already`), already held (`the run is held already`), stands (`the run stands: answer its card first`), or has not begun (`the run has not started`).
In one `transit` it appends `run-held` (`{"ev": "run-held", "by": "<login>", "why": "<why>", "record": "<press record>", "sha": "<frame digest>", "via": "api", "origin": "plugin", "ts", "t"}`), sets the phase `held`, closes the open hold order and posts one line in the thread (who stopped the run, why, how to resume it).
The run keeps its lock and its place.

**While held:**
- the mandate refuses every work command and rule command of the run (`ok: false`, `the run is held: resume it before work`);
- marks are refused (`the run is held: resume it before starting a step`), **except the marks that settle an open attempt**: `done`, `fail` (and `fail --rolled-back` when the step is rolling back) and `wait` of the step whose attempt is open (or rolling back) are accepted and settle its permit as usual; `start`, `take`, `choose`, `skip`, `decide`, `stop` and any mark of another step are refused; `draft finish` is refused (`the run is held: resume it before finishing`);
- the author may still record revisions (`aipb playbook step`, the revision route): the open-attempt rule still applies (a step with an open attempt takes no new revision until the attempt is settled as above); in `step-by-step` a revision recorded while held orders its approval card as usual (so a revision can be approved before the resume);
- a value actualization is refused (`the run is held: resume it before recording a value`);
- the export works as always (a file operation, no record changes);
- a cancel stays a separate card as today and works on a held run (`cancelled`, final);
- **clocks**: while held no reminder, nudge, watchdog ask or stand fires (the tick skips a held run).
  The time spent held is excluded from every clock of the run: the step's `within:` watchdog deadline, the mandate cap of D78 (counted from the moment the step became the current step in its round) and the go's fresh window (two hours from the press, D50).
  The plugin counts the time the run has spent held from its `run-held` and `run-resumed` records (a held interval runs from `run-held` to `run-resumed`, or to the current time while held; no stored column — as D10 says) and shifts the base of those deadlines forward by it: on resume a step whose `within:` had a remainder is stale only after the same remainder passes again, and the go's two hours and the mandate cap go on where they stopped.
  `Attempts:` and the open attempt are not changed by a hold or a resume.

**The resume card.** The run page's "Resume run" button («Продолжить прогон») posts `POST /api/v1/runs/{run}/resume-request` (body `{"why"}`, a line of 1 to 200 characters) — a person's route like `hold-request`; `aipb playbook resume <run-id> --why "…"` draws the card through the bridge, as the hold card; only while the run is held (`the run is not held`); the same addressees, thread and life (`CardTTLHours`), one open order (`OrderResume`), line `resume run <run-id> why <whyHash>`.
The press (`POST /api/v1/runs/{run}/resume`, body `{"record", "why"}`, caller checked as `/hold` and `/cancel`: the plugin's own bot or a bot of a person who may order the cancel card) is checked the same way; a run cancelled meanwhile refuses (`the run is over already`); it appends `run-resumed` (`{"ev": "run-resumed", "by", "why", "record", "sha", "via", "origin", "ts", "t"}`), sets the phase back to `running`, closes the open resume order and posts one line in the thread.
The same run continues: its id, steps, revisions, marks and proofs, its open attempt, its `Attempts:` count and its right (`standing_id` / `grant_id`); if the right ended while the run was held, the mandate and the marks refuse with `agreement-ended` until a new right of the same digest is given and re-binds the run at its next accepted mark (the re-binding rule of the modes change, its D6; its D101/D102).

**Races** serialise under `transit`: a hold racing a cancel leaves one outcome (the second sees the state and refuses); two hold presses admit one; a hold racing a mark either lets the mark first and then holds, or refuses the mark as held.
A local run has no hold/resume (no edge card; D10).

### D7. The page controls of a draft

Agreed with the maintainer, 2027-01-01 (decision 1, the exact list).
Every control orders a card; the press is the act (D1).

| control | page | what it does | conditions |
| ---- | ---- | ---- | ---- |
| "Give the right…" | playbook page of a draft with an `autorun:` block | posts `POST /api/v1/playbooks/{name}/right-request`, which orders the right card (the standing agreement) in the playbook's thread; the card asks the mode and the term (no term or the ladder) | a person: an approver of the playbook, and a confirmer when `Confirmers` is set; a stranger or a bot is refused (403); nothing is given until a press |
| "Start a run" | playbook page (the existing Start box) | asks for a run with values and a thread; the plugin makes the run and orders its go card, or no go card under a `go: none` right | unchanged |
| "Stop run" («Остановить прогон») | run page actions of a draft run in `running` (`may_hold`) | orders the hold card in the run's thread | the run is a draft plugin run in `running` and the person may order a cancel of it (`may_hold`) |
| "Resume run" («Продолжить прогон») | run page of a held draft run (`may_resume`) | orders the resume card in the run's thread | the run is held (`may_resume`) |
| approval of a step revision | no button: the page shows the wait (`waits for approval of step <step> rev <n>`) | the plugin orders the approval card in the run's thread when the revision is recorded (D5) | `step-by-step` only; nothing on the page changes state |
| "Request cancel…" | run page and runs list actions (existing) | unchanged | unchanged |
| "Request archive" / "Request restore" | playbook page (existing) | unchanged | unchanged |
| "Request withdraw" | grant / standing agreement page (existing) | unchanged | unchanged |
| "Request cancel of the shown runs…" | Stale tab (existing) | unchanged | unchanged |

The page shows the open card a run waits for (hold, resume, approval) in the waits list and on the run page, as it shows a cancel card today (`expects` and the open card); the run page shows the mode of the right in force and the `held` state; the playbook page of a draft shows its rights with their modes and terms.
Each button posts a request route that only orders a card and returns where the card waits; `POST /api/v1/playbooks/{name}/right-request` is the person-route for the right card (D1, D8), modelled on `cancel-request`: body `{}`, a person's session only (the server resolves the person from her session, not from the body), refused for a non-draft playbook, a playbook without an `autorun:` block or a thread, a stranger and a bot (403), and `409` while an open order of the same kind is waiting (naming the open card, as `cancel-request` does); `202` when it drew the card.
The bot route `standing/card` keeps its own answer for an open card.
The grant path stays the role's bot: `aipb playbook grant-ask --role <role> (…) --term <dur>|none` orders the grant card from the thread the bot names; when the set holds draft playbooks the card asks the mode and the term, otherwise the term only, with «без срока» offered on every set (D2); the page's "Give the right…" is the standing agreement of the playbook.

### D8. Records, states, card lines, routes and commands (shapes)

- **Frame header**: `Rule <NAME>: <command words>`; parsed `frame.rules: {NAME: [words]}`.
- **Modes**: `step-by-step` | `bypass`; the right fields `Standing.Mode`, `Grant.Mode` (`json:"mode,omitempty"`); `term none` = `TermSecs 0`, `Term ""`, `Until 0` (no expiry).
- **Records (`ev`)**:
  - `actualized` — `name`, `old`, `new`, `rule`, `by`, `proof`, `sha`, with `t`/`ts`, `sid`, `via`, `origin`;
  - `approved` — `step`, `rev`, `fp`, `by`, `record`, `sha` (frame digest), with `t`/`ts`, `via`, `origin`;
  - `run-held` — `by`, `why`, `record`, `sha`, with `t`/`ts`, `via`, `origin`;
  - `run-resumed` — `by`, `why`, `record`, `sha`, with `t`/`ts`, `via`, `origin`.
    Migration 21 adds the event columns `name`, `old`, `new`, `rule` (as migration 20 added `op`) and the `mode` column on `aipb_standing` and on `aipb_grant` (`text not null default ''`); both stores carry them in their column lists (`sqlstore` included) and a pgtest pins their round-trip.
    There is no `held_total` column: the held time is counted from the `run-held` and `run-resumed` records, as D6 and D10 say.
    New timeline labels: value actualized, step approved, run held, run resumed.
- **State**: phase `held` (`PhaseHeld`), not in `runOver`; the fold state word `held` («приостановлен»).
- **Run detail**: `RunDetail.Mode` is already the playbook's own mode (`draft`/`flexible`/`strict`), so the new fields are named apart: `right_mode` (`step-by-step`|`bypass`|empty), `right_term` (`none` or the term), `held` (bool), `may_hold`, `may_resume`, and the approval wait among the waits (`expects: approve`, `expects_what`: step, rev, fp).
- **Card lines**:
  - standing card: `standing playbook <name> on digest <digest> mode <mode> term <term|none>` for a draft playbook, `standing playbook <name> on digest <digest> term <term|none>` otherwise;
  - grant card: `grant playbooks to <role> <kind>:<value> term <term|none> mode <mode> set <digest12>` for a set holding a draft playbook, `grant playbooks to <role> <kind>:<value> term <term|none> set <digest12>` otherwise;
  - approval card: `approve run <run-id> step <step> rev <n> fp <fp12> digest <digest12>`;
  - hold card: `hold run <run-id> why <whyHash>`; resume card: `resume run <run-id> why <whyHash>`.
- **Routes**:
  - `POST /api/v1/runs/{run}/value` — record a value actualization (`{"name", "new", "proof", "sid"}`);
  - `POST /api/v1/runs/{run}/approve` — take an approval press (`{"record"}`);
  - `POST /api/v1/runs/{run}/hold-request` and `POST /api/v1/runs/{run}/resume-request` (`{"why"}`) — order the hold / resume card (a person's request route, like `cancel-request`: a person's session only, a bot is refused 403, an open card of the kind is 409 naming it);
  - `POST /api/v1/runs/{run}/hold` and `POST /api/v1/runs/{run}/resume` (`{"record", "why"}`) — the presses; the caller check is the one of `/cancel` (`lifecycle.go`): the plugin's own bot or a bot of a person who may order the cancel card; the card is drawn by the plugin's own bot for the page's request or by the bridge for the CLI's `aipb playbook hold` / `resume`, as for `cancel`;
  - `POST /api/v1/playbooks/{name}/right-request` (`{}`) — a person asks for the right card of a draft playbook; `POST /api/v1/playbooks/{name}/standing/card` and `POST /api/v1/grants/card` stay bot-only — the cards ask the mode and the term for a set holding a draft playbook and the term (with «без срока») otherwise;
  - `GET /api/v1/playbooks/{name}/standing` (with `may_ask_right` for the page: a person who may order the right card, the playbook a draft with an `autorun:` block and a thread), `GET /api/v1/grants/{id}` and `GET /api/v1/runs/{run}` carry the mode, the term (none) and the `held` state; the run detail names the approval wait and the right's mode (`right_mode`, `right_term`, `held`, `may_hold`, `may_resume`).
- **Commands**:
  - `aipb playbook value <name|run-id> <NAME>`;
  - `aipb playbook hold <run-id> --why "<…>"` and `aipb playbook resume <run-id> --why "<…>"`;
  - `aipb playbook grant-ask … --term <dur>|none` (`none` for any set); `aipb playbook autorun-ask <name>` (the draft card asks the mode and the term);
  - local: `/playbook autorun <concept> [off] [mode step-by-step|bypass]`, `aipb playbook ask <name> <step> --rev <n>`, `/playbook agree <name> <step> rev <n>`;
  - `aipb playbook show <name|run-id>`, `render` and the pages name the mode, the right's term, the current declared values (actualized ones marked), the approvals and `held`;
  - the mandate's mark pattern takes `value` and covers the frame's rule command; `contrib/aimost/playbooks.py` 0.7.0 names `value` in its mark pattern.

### D9. The local tool

The local tool has no edge press: its person's paths are the terminal verbs of the prompt hook (`/playbook agree`, `/playbook autorun`) and the chat card ordered through `aipb playbook ask`.
- **Mode**: the local standing agreement verb takes the mode: `/playbook autorun <concept> [off] [mode step-by-step|bypass]` (no mode: `bypass`; the person's own prompt, refused from `--agent`, `--bg`, `-p` or a background session as today).
  A local run agreed by the person's own agreement prompt (no local standing agreement) is `bypass`.
  A change of the mode is a new verb; the runs of the same digest re-bind to it as on the plugin (D2).
- **Step approval** (a local run under a local standing agreement with `mode step-by-step`): the revision record (or the local start with changed text) orders the approval card through the local person-card path — `aipb playbook ask <name> <step> --rev <n>`, the chat card of the bridge, once per (step, rev, digest); without a chat the person types `/playbook agree <name> <step> rev <n>` in her own prompt; the press appends `approved` to the local journal (same fields, the local frame digest); the start guard refuses an unapproved revision with the same wording as the plugin.
  A local start with changed text records its revision first and is then refused by the approval guard — the same exception to the modes change's D101 rule as the plugin's (D5); every other refusal keeps that rule.
  A session cannot type the person's verb (as today).
- **Value actualization**: `aipb playbook value <name> <NAME>` runs the rule command (no shell, a timeout) and appends `actualized` to the local journal under the playbook lock, `by` the calling session and `sha` the local frame digest; the local run's current declared values are its values overridden by its `actualized` records under its digest; the local `check`, `step` and `start` expand with them, and the local `Allow` `*` match uses them; a changed value in the concept file stays a contract edit with the local agreement rule and the carry rule of the modes change (D102).
- **Hold**: none — a local run has no card to press; its `stop` mark is final as today (D10).
- Local `show` prints the current declared values with their actualizations and any approvals; the local card text of a draft carries the `Rule` lines.

### D10. Limits and what is not carried

- Hold and resume is a plugin-run feature: a local run's stop stays final (there is no edge card on the machine).
  The held time is counted from the `run-held`/`run-resumed` records, never from a stored total.
- The mode and the term come from the right card; a go-card run is `bypass` and the go has no mode.
- A `Rule` command is agreed verbatim and is read-only by intent: the tool cannot stop a rule command that writes (the person agreed its words); the guide says to put only a read there.
  The check refuses `${`, `*` and control characters in a rule, so a rule has no parameters beyond its words.
- An actualization is a mark of the run: it needs the right current, a session of the author or a performer, and a running (not held) run; it is not a person's card (the rule was agreed).
- An approval is of a revision under a frame digest: after a frame edit or a re-agreement the approval is asked again; a run re-bound to a `bypass` right needs no approval.
- A value actualization does not carry across a frame edit (its record names its digest); the run falls back to the values of the new frame until the rule is read again.
- The clock shift uses the held times the journal records: a run held while the server is down shifts by the recorded times, not by tick times.
- A no-term right never expires; it ends only by the withdraw card, by being replaced by a new right of the same digest with another mode or term, or by a frame edit (a contract edit withdraws it).
- `held` is not a stand: a stood run waits for a person's answer to its card and cannot be held (`the run stands: answer its card first`).
- Export carries none of the mode, the approvals, the actualized values or the held state (they stay with the draft run, D102).
- The live end-to-end on a scratch stand with a real bridge and server remains a debt as before (D102 limits).

## Alternatives

- A person's card for every value change: the rule agreed in the frame is the consent; a card per value would defeat "fast on real tasks".
- A rule as a fixed named source (a tag or a branch head) instead of a command: a command is the one shape both parsers can check literally and it covers a tag, a branch, a file or a registry alike.
- The mode as a header of the plan or a setting of the run: it would be outside the right card and could not differ per right or change without a new agreement; decision 4 puts it on the right card.
- `step-by-step` as the only draft mode: a long real task would cost a card per step; `bypass` stays for a frame the person trusts.
- A separate `stop` state: `stop` is already the step mark that ends the playbook and the fold status `stopped`; `held` names the stopped-but-resumable run without a collision.
- A deadline rewritten at the hold moment: shifting the base by the held time reads the journal and survives a restart; a stored deadline would need a rewrite on every hold and resume.
- Allowing every mark while held: a step could start or be skipped on a stopped run; only the settling marks of an open attempt stay, so an attempt cannot be left open for good.
- Page buttons that act: the rule of Decision 7 stays — the page orders, the press decides.

## Risks

- Two parsers must read the `Rule` line alike: shared vectors `tests/vectors/parse-draft-rules.json` guard it; a divergence would be a check on one side only.
- A rule command is written by the frame's author: the person agrees the exact words on the draft card (the draft card shows the `Rule` lines inside its frame budget).
- The approval card must say enough of the step to be judged within the card limits: the cut is the card-safe packing of the plan post, the full revision is on the run's page; the person may read it there before pressing.
- An actualized value is the calling session's claim: the server does not re-run the rule (it runs no command for a client), so a session of the author or a performer can record any value of the value alphabet, as it can write any revision text; the guard is the agreement on the rule and the record itself (who, when, old from the journal, new, rule), which the page and `show` display.
  Putting only a read command in a rule stays the person's choice on the draft card and the guide.
- An actualized value widens what `Allow` `*` accepts (the current declared values): a person who wants a fixed value writes the literal word in the `Allow` pattern and keeps the frame edit as the only way to change it.
- A hold with an open attempt leaves the settling marks open on purpose: the actor settles or the attempt stays open; the stop does not lose the attempt.
- A deadline shifted by the held time gives the remaining `within:`, not a fresh one: tests pin the deadline after one hold and after two.
- Re-binding a run between modes changes what the next press does: the run page shows the mode in force, and the start guard and the mandate read it at each request.
- The new record families need migration 21 columns (`name`, `old`, `new`, `rule` on the event table; `mode` on `aipb_standing` and `aipb_grant`, as `op` needed migration 20) carried by both stores; a pgtest pins their round-trip.
