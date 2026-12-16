# Design: playbook-plugin-run

## Context

`playbook-mattermost` stage 3 says the [journal](../../../docs/glossary.md#journal) of a shared playbook lives on the server, and Decisions 13 to 15 say who drives a run: the plugin, not a laptop.
The runs slice is **not on main yet**: it lives on the branch `feat/plugin-runs`, in review, and `tasks.md` 0.1 makes its merge a precondition.
It holds an append-only **mirror**: `aipb` writes its local journal first and sends each line to `…/runs/<run>/events`, and the plugin only records, folds and shows (`runs_api.go` and `src/aipb/plan_runs.py` of that branch).
Everything below that says "the mirror", `aipb_run` or `aipb_run_event` speaks of that branch's code, and the migrations of this change are written on top of it.
This change turns the mirror into the source, adds what only a server can do (start, clocks, reading git), and cuts the work into slices.

The maintainer's words and decisions this design builds on (09 to 12.12):

- Mattermost and the plugin are the environment that provides and regulates the joint work of agents and people; the execution of a plan must not depend on a participant's laptop; each run is recorded and can be viewed; everything goes through the plugin's UI.
- One plan, many runs (Decision 14); the plugin's bot orders the edge cards (Decision 15); presses stay edge cards and the page has no deciding button (Decision 7).
- Playbooks live in git, the plugin does not edit them: a merge to main sends a webhook, the plugin fetches the files by commit through the platform's API, the version is the commit, a read token sits in the plugin's settings, GitLab and GitHub are both supported (decided 11.12).
- The category of a playbook is its folder in the repository.
- Wanted: the list of runs «who must act now / waiting since», the page of a run with a timeline, categories, approve, a button that starts a run, a button that pings an executor, and clocks (reminders, `within:`, «the plan stood») on the plugin's side.
- The trigger of a rollout run is the approval of the owner or the co-owner in the thread (12.12: the event is the consent of either of them in the thread).

## The runs of a plan

```mermaid
---
title: The states of a run in the plugin
---
stateDiagram-v2
  [*] --> requested: a request (button, autorun, event)
  requested --> queued: a lock is held (after the go, or at once for Go none)
  requested --> running: go pressed (or Go none), the lock is free
  requested --> requested: no current agreement, or a refused press: wait, or a fresh card
  queued --> running: the lock is free and the agreement is still current
  queued --> requested: the lock is free but the agreement is no longer current
  requested --> lapsed: nobody pressed in time (never from queued)
  requested --> declined: an approver pressed no, or a new version leaves the run's values outside its bounds
  running --> stood: no one can take a ready step, the holder is gone, or a window passed
  stood --> stopped: a person presses stop on the card (or a mark stops it)
  stood --> running: any mark, or a person's run-now / wait on the card
  running --> finished: the last step is done
  running --> stopped: a step stopped the run
```

A run row has one state at a time; the page and the list read it, and no state is set by anything but a rule below.
There is no edge from `queued` to `lapsed`: once the go is pressed the approver's part is done, and a queued run waits for the lock; a holder that vanished is made visible by `stood` (Decision 25), not by lapsing the run behind it.
`finished`, `stopped`, `lapsed` and `declined` are final.

## Decisions

Numbers continue those of `playbook-mattermost`.

16. **Authority is per run, and a plugin run is the plugin's from its first line.** A run has an `authority`: `plugin` or `mirror`.
    A run created by the plugin (a request, Decision 18) is `plugin`; a run that `aipb` began locally and mirrored is `mirror` until it is adopted (Decision 17).
    For a `plugin` run the plugin's journal is the only source of the marks: `aipb` sends each mark to the marks route, the plugin checks it under the rules of stage 3 (the actor, the digests it computes itself, a person's act only with an edge record), writes it, folds, and answers with the fold.
    The local files of that run are a cache that no command reads as authority.
    For a `mirror` run nothing changes: the local journal decides and the plugin records it.
    This is the first move of Decision 13 that the mirror could not make; it fits Decision 7 (the page still has no deciding button), Decision 12 (the `Confirmers` check is on the press) and Decision 14 (a run keeps the version it started on).
    An older `aipb` that has no write-through keeps writing the mirror route; the plugin refuses it for a `plugin` run with 409 and the words "this run is the plugin's", so two sources never exist.
17. **Offline, the late report, adoption.** A step of a `plugin` run does not start while the plugin is unreachable (Decision 5 stands, nothing local is a fallback for a plugin run).
    A step that already started and cannot report puts its `done`, `fail` or `stop` into a local outbox (`outbox.jsonl` beside the run's state, one line each, with the run, the step, the sid and the local time) and sends it when the plugin is back.
    The plugin accepts a late mark when the account still holds that step in the same run and agreement; it records it with the local time and `late: true`, and the page shows both times.
    It refuses it with 409 and the reason when another performer took the step, the run is final, or the agreement ended; `aipb` prints the reason and tells the curator, and the plugin records the refusal in the run's timeline.
    A line is sent at most once as a mark: its key is `(run, step, ev, sid)` among the latest mark of its step, so a resend after a lost answer is a no-op while a step that starts again in a fix round is a new mark; only a `done`, `fail`, `stop` or `rolled-back` waits in the outbox, a line is sent as the account that wrote it, by whichever pass runs (the plugin judges a mark by its sender), and a report that waits or was refused is not a mark in the tool's own reading.
    **Adoption.** A `mirror` run is adopted by `aipb playbook adopt <name>` (and by the next write of `aipb` on a shared playbook, which asks the plugin first).
    The plugin folds the lines it holds and `aipb` folds its journal; when the marks per step and the agreement digest are equal the plugin writes an `adopt` event and flips the run to `plugin`.
    A run whose plan has a `Lock:` is adopted only when no other run holds that lock; otherwise adoption is refused naming the holder, the run stays `mirror`, and a local run ignores `Lock:` as before.
    A step that is started and not done may be adopted: its holder and its start time carry over, so `within:` keeps counting from the real start.
    When the folds differ, the plugin names the first differing step, the run stays `mirror`, and nothing blocks: the local journal still decides.
    After the flip `aipb` refuses to write marks of that run locally and writes through; the old local lines stay as history.
18. **A run is requested; a go card starts it (decided 12.12).** Anything that wants a run — a button, a role's autorun, later an event — makes a **request**: `POST /api/v1/playbooks/{name}/runs` with the values of the case and a label of the trigger.
    A request that is itself invalid is refused with 409 and creates nothing.
    The plugin checks who may ask (Decision 19), the bounds (Decision 20) and, for a role's autorun, a **current standing agreement** (Decision 30), creates a run in `requested`, pins it to the agreed version now in force and its digest, and orders a **go card** in the run's thread from its own bot (Decision 15).
    **A go card is only ever ordered for a version that has a current agreement.** A valid request for a version that has none is **created** as `requested`.
    There is none when a commit just made version n+1 and its agreement card is not pressed, or the values part is not agreed under `playbook-values-agreement`.
    The run stays `requested` and no go card exists; it does not lapse while it waits (the page and the list show "waits for agreement since …"), and `go-lapse` starts only when a go card is ordered.
    The plugin tells the approvers and the requester in one post which part to agree first.
    The go card is ordered as soon as the agreement is current again, for the version then in force.
    The card names the playbook, the version, the digest and the run's values in clear and in its command block (`start run <id> of <name> version <n> digest <sha> values <hash>`), is addressed (`to`) to the accounts that are on `Approvers:` **and** on `Confirmers` (so the edge never takes a press the plugin must refuse).
    It links to the run's page.
    A press counts under the checks of stage 2: the card is the edge's and unedited, the presser is on `Approvers:` and on `Confirmers`, and is not a bot, the record is new, and the block equals the line the plugin builds from its own row.
    **The first valid `yes` wins**; the owner and the co-owner are equals, so either one starts the run, and a `no` of an approver that came first declines it.
    When a press arrives, the run's version and digest are those pinned at the request: if the agreement changed meanwhile the plugin does not start it and closes the card as stale; it re-pins the run and orders a fresh card for the new version only if that version has a current agreement, else the run waits as above.
    A press the plugin refuses for any other reason (an account the edge let through that is no longer valid, a record it cannot verify) is answered on the card, and the plugin orders a fresh card, at most **three** times per run (the budget of Decision 23 counts them).
    A further refusal is told to the requester by direct message, so that cards cannot take the thread to ai-most's limit (task 3.4 decides whether the thread budget must also count cards).
    **The transition `queued` to `running` re-checks the agreement:** when the version the run was pinned to has no current agreement, the run goes back to `requested`, the lock passes to the next queued run, and the approvers are told.
    A press given on a version that no longer stands is not carried over, and a fresh card is ordered when the agreement is current again.
    **A pressed go and a decline cancel the clocks `go-remind` and `go-lapse` of the run.** The card is the event; the page, the button and the route carry no start by themselves when the plan says `Go: approvers`.
    **Event and time requests (slice 7, optional).** A merge webhook of a path or a time of day may make a request in the plugin's own name, only for a concept whose standing agreement lists `event` in `by:` and whose block names the path or the time.
    The values come from the event (the commit's sha) inside the same bounds, and the go card stays as the plan says.
    They are not the pilot's trigger: the pilot is requested by its role or by a button, and started by the press.
19. **Who may request, ping and mark.** The table "Who may do what" below is the rule.
    Every other account is refused with 403 and a message that says why.
    The header `Go:` of the plan (part of the agreed text) is `approvers` (the default) or `none`: a run of a plan with `Go: none` goes from `requested` to `running` at once, so an autorun that must not wait says it in its concept, and the person reads it before she agrees.
20. **Values and bounds.** A request carries the values of its case.
    For a concept with an `autorun:` block they must lie inside the bounds the block names (the same rules as the local `new --case`: a safe alphabet, an allowed set, the `limit:` per period), and the plugin parses the block itself, with the vectors of `playbook-autorun`.
    A plan without the block takes no values from a request: the run is the agreed case as it is, and Start only runs what was agreed.
    The plugin also refuses (409, "empty window") a request whose values make a step's `not-after:` not later than its `not-before:`, because `check` cannot compare two `${VALUE}` bounds before a case exists.
    Values never come from a page form that is not checked against the same bounds, so Start cannot introduce content nobody agreed.
21. **The queue.** A plan may carry `Lock: <name>` (part of the agreed text): at most one run per lock is `running` or `stood` at a time.
    **A lock is honoured whatever `Go:` says.** A second run does not start while the lock is held: after its go press (`Go: approvers`) or at once (`Go: none`) it goes to `queued`, in the order of the presses or of the requests, and starts when the first one is final.
    The page of the list shows the queue as "position 2 of 3 for <lock>".
    A lock is per server and per name; it is not a lease with a timeout, because a rollout that vanishes must be seen by a person, not released by a clock (Decision 25).
22. **The plugin's clocks.** The plugin owns every time rule; `aipb watch` is the fallback of a person without the plugin and does nothing for a `plugin` run.
    The table "Clocks" below lists them, and the data is a table `aipb_clock(id, run, kind, step, performer, due_at, n, fired_at)` read by the rule "due and not fired".
    A tick (`TickSeconds`, default 30) takes due rows with `FOR UPDATE SKIP LOCKED`, writes the event in the same transaction and marks the row fired, then posts; a post that fails is retried at the next tick and never duplicated, because the post is keyed by `(clock id, n)`.
    What a firing has to say is kept on its row (`notice`, `posted_at`) until it is delivered; a retry looks for the post of that row in the thread before it posts, and a notice that could not be delivered for a day is given up with a log line.
    The row n+1 of a chain is due a gap after the moment row n fired, not after the moment it was due, which is what makes the catch-up rule hold.
    A run that is final has no clock left that has not fired, and a go card's lapse and reminders end with its press, decline or lapse.
    The tick also looks, every five minutes, for runs that wait on a card, run or stand with no row that has not fired (runs older than the clocks, or whose rows could not be made) and makes their rows.
    A message to the account that asked for a run goes to the owner of that account when it is a bot (the role of an autorun), so that a person reads it; a go card that could not be ordered for a day lapses its run.
    The same tick starts a queued run whose lock is free (nothing else advances a queue that no request, press or mark touches).
    After downtime the plugin fires each overdue clock once, not once per missed period, so a restart never floods a thread.
    Only the server's time is used.
    A server with several nodes runs the tick on one node at a time through the plugin framework's cluster helper (`cluster.Schedule` of `pluginapi`: checked in slice 3 against the pinned `server/public` v0.6.1 — it exists, takes the plugin API, runs the callback on one node per interval and keeps its time in the plugin's key-value store; the row is also taken with `FOR UPDATE SKIP LOCKED`, so a second node that ticks anyway fires nothing twice).
23. **Whom the plugin pings, and how often (the loop limit).** Known (Decision 6, ai-most's answer of 08.12 read from its code): a post of another bot reaches a role only if it mentions that role's bot; and after six posts of agents in a row in a thread with no person, ai-most pauses the thread.
    **The plugin keeps its own budget below that.** It counts the posts at the end of the run's thread since the last post of a person (a Mattermost account that is not a bot), and when four are already there it posts nothing more into the thread.
    What it must say then goes to a person: a direct message to the person who asked for the run, or a card to the approvers.
    **The budget limits the plugin's mentions and reminders in the thread; a card ordered for a person and a direct message are outside it**, because each asks a person, whose reply or press resets the count, and without this carve-out the decision card of Decisions 25 and 26 could never be ordered.
    The edge's cards are posts of a bot account.
    Whether ai-most counts them toward the six is **not known** (not read here), so they are counted as agents' posts when the plugin counts the end of the thread, and task 3.4 tries it against a live ai-most.
    Slice 3 counts as the plugin's `agentTail`: the posts of the thread from its end back to the first post of a person, where a person is an account that is not a bot (not the plugin's own bot, not the edge account, not a role's bot) and the record of a press (a post of the edge with the press props) counts as the person's own act, because it resets ai-most's count in the same way as her reply would — that last point is a reading, not a fact, and 3.4 is where it is checked.
    What the thread may not take goes to the person who asked for the run by direct message, whatever the notice (a reminder, the stand of the run, a nudge); the card of a decision is ordered all the same.
    If ai-most does count a card, the card of a decision is sent with its link in a direct message as well.
    An agent actor is woken by a mention in the thread (at most the three of `ready-wait`); a person is reminded by direct message or by the card, at most three times with doubling gaps, and by nothing once the run is final.
    **Quiet hours** are settings `QuietFrom`, `QuietTo` and `QuietZone` (default none): reminders **to people** that fall inside are held until the end; waking an agent and a window's start are never held; a notice that the plan stood while a window of the run is open is not held either.
    The go card of a request that arrives inside quiet hours is ordered at their end (the reminders and the card are held together), so a night request waits for the morning (decided 12.12, the owner: nobody is woken at night by default).
    A plan may allow a night go with the header `Night: go`: it is a line of the plan text, so part of the agreed text and of the digest, `check` accepts only that value, and a request inside quiet hours then has its go card ordered at once.
24. **Window, and what is not a window.** A step may carry `not-before: <time or ${VALUE}>` (a local time with its zone, or a value of the case); the step is not ready before it, and `within:` counts from the later of the start and `not-before`.
    A time with no date is that clock time on the day of the go (the day the run began, for a run that was never pressed), read in the time's own zone; a time with no zone is UTC; a time with a date is that moment; a local time that happens twice (the clocks go back) is its earlier moment and one that is skipped (they go forward) is read at the offset in force before the change, as Python's `fold=0` reads it (`WindowState`, run by both sides under `tests/vectors/window.json`).
    A time already passed when the go is pressed makes the step ready at once, unless the step carries `not-after:` (a time, or a `${VALUE}`) and that time has passed too.
    Then the step is not ready, the run is `stood` with the reason "the window of step N passed", and a card asks a person to choose "run now", "new window" or "stop the run" (the edge's card has two answers: ✅ is run now, ❌ stops the run, and the card says that a new window is a new request, since a window never moves under a running plan), so a go given in the morning cannot run a night window in daytime load by itself; a step with no `not-after:` runs at once, as the plan author chose.
    The same rule holds later: the server refuses the `start` of a step after its `not-after:`, and the clock `window-close` stands the run when that time passes with the step not started; a local `aipb` refuses it too, the one rule for both sides, and the server refuses a `start` before the `not-before:` as well; a person's "run now" is a line `window-override` of the step, after which the step may start.
    A local run ignores `Go:`, `Lock:`, `Night:` and `take:`, because they need the plugin.
    A change of the time is a change of the run's values only before the first step starts, and only through a new request, so a window never moves under a running plan.
25. **The plan stood.** A run is `stood` when a ready step has no performer that can take it: the `ready-wait` chain ended and nobody started the step, or the `holder-wait` chain of a started step ended after `overdue` (Decision 26 decides what then), or the window of a step passed (Decision 24, which has its own card).
    `stood` is a mark, not an end: the curator is told, then the people who must decide (a card to the approvers, outside the budget of Decision 23); any later mark returns the run to `running` and writes the time it stood.
    A run that stands keeps its lock, and the clocks that nag (the waiting of a ready step, of a holder) wait until it runs again.
    Until Decision 26 is built (slice 6) the card of a run that stands for a step nobody takes has the two answers ✅ "wait once more" (the chain begins again) and ❌ "stop the run"; "hand to <performer>" comes with the take-over.
    The list shows `stood` runs first.
26. **The executor is gone (decided 12.12, the owner: by the situation).** A run that stands for the first two causes of Decision 25, and not for a passed window, is decided by the state of its step, not by one rule for all steps.
    A step not yet started that lists another performer in `Who:` is taken over: the plugin's bot mentions that performer, and that one `take`s the step.
    A step already started, or one with no other listed performer, goes to a person: the plugin orders an edge card (Decision 7) naming the options "hand to <performer>", "wait" and "stop the run", and a person's press decides.
    The floor, in every case, is to stand and tell a person; nothing moves without one.
    A step may opt out of the take-over with the step key `take: never` (part of the plan text; `check` refuses any other value), and then it goes to a person as a step with no other performer does.
27. **Playbooks are read from git (decided 11.12).** The plugin has one **source** in its settings: `SourceKind` (`github` or `gitlab`), `SourceBaseURL`, `SourceRepo`, `SourceRef` (default `main`), `SourceRoot` (a folder, default the root), `SourceToken` (a read token, stored as a secret) and `SourceHookSecret`.
    The code names no platform and keeps the two in separate small files behind one interface (`List(ref)`, `Get(sha, path)`, `Compare(base, head)` that answers `ahead`, `identical`, `behind` or `diverged`, which both platforms give), as the OpenSpec plugin does.
    A merge to the ref reaches `POST /api/v1/hooks/git` (GitHub: the HMAC in `X-Hub-Signature-256`; GitLab: `X-Gitlab-Token`); an unsigned or wrongly signed call is refused with 401 and changes nothing.
    The plugin then fetches the tree at the pushed sha (never the ref, so a second merge cannot change what one import reads) and assembles each playbook the way `aipb playbook share` does (the concept, its includes, its `concept-file:` entries, the case folders).
    The digest v2 already names files by the path from the repository root, so the digest the plugin computes equals the digest the CLI computes from a checkout.
    A playbook's content is addressed by its digest: **a commit that changes none of its files creates no new version** and asks for no new agreement; a changed one creates version n+1 with `source_sha` and `source_path`, shows the diff, ends the agreement of the old version and orders an agreement card for the new one (Decision 15).
    **Versions go forward by commit.** The pair (playbook, commit sha) is imported once: a redelivered webhook, or a poll that meets a commit already imported, is a no-op.
    The plugin imports a pushed commit only when `Compare(last imported, pushed)` says `ahead`, and the first import, with no last one, is the baseline.
    When the ref was rewound or force-pushed to a commit that is not, the import is held with the status "history rewound", no version is created, no agreement ends, and an administrator's re-import decides.
    A force-push that drops commits never deletes a version: versions are the plugin's copies, and a revert commit whose content equals an earlier version's is an ordinary new version n+1 that needs its own agreement.
    A poll of the ref every 15 minutes, with `ETag` where the platform allows it, covers a lost webhook; the import is all or nothing per commit.
    **The category of a playbook is its folder** under `SourceRoot` (`ops/rollout/…` gives the category `ops/rollout`), computed at import and shown as the groups of the list.
    **A name from git belongs to the source, not to the first publisher:** `share` of such a name is refused with "this playbook comes from git" (Decision 10 stays for names that never came from git), and the plugin never writes to the repository.
    A run reads the files of the version it started on from the plugin's own copies, so nothing in a run depends on the repository being reachable.
    When the repository or the token fails, the import is marked failed with the time and the error on the playbooks page, the stored versions keep being served and run, and the next webhook or poll tries again with backoff; a playbook that disappears from the tree is marked "gone from the repository" and gets no new runs, while its runs continue.
    Built in slice 5, with these readings:
    - **What a playbook is in a tree.** Two shapes, read the way `share` reads a checkout.
      A **plan** is a folder that holds `plan.md` with no `${NAME}` in it; its one file is `plan`, as for a playbook that is only a `plan.md`.
      A **case** is a folder that holds `values.env` with a `# concept: <path from the repository root>` line; it makes the keys `concept`, `values`, `readme` (when the folder has a `README.md`), `include:` (each `# include:` line of the concept), `file:` (the other files of the case folder) and, when the concept is called `plan.md`, `concept-file:` (the files of its folder but `runs/`, `result.md` and the fixed ignore list).
      A `plan.md` with a placeholder is a concept and is no playbook itself; its cases are.
      The name is the folder's name, a case's without its `YYYYMMDD-HHMM_` prefix, and must be a playbook name; two folders that make one name make none, and so does a name that a shared playbook holds already (the page lists each as "not taken").
      The category is the folder that holds that folder, below `SourceRoot` (`ops/rollout/backend` with the root `ops` is in `rollout`; with no root it is in `ops/rollout`; a playbook at the top of the root has no category).
      A symlink, a file over the share's size, more than 200 files and an include or a concept outside the root refuse that playbook only; a commit brings in at most 64 MB.
      The files go through the same `buildFiles` and `textOfVersion` as a share, so the limits, the text and the digest are one code; the digest equals the tool's on a checkout (`caseDigestOfTheTool` in the tests is the tool's own answer for the case folder of `testdata/tree`).
    - **The source interface.** `Head(ref, etag)` is added to `List`, `Get` and `Compare`, because the poll must resolve the ref and the ETag is of that answer; `List` and `Get` take a commit id (the ref is resolved once, so nothing an import reads can move).
      GitLab gives the commits of one side and not a status, so its `Compare` is two comparisons; a commit the platform no longer knows (404) is `diverged`.
      A tree the platform reports as cut short (GitHub's `truncated`) fails the import: a part of a tree is not taken for the tree.
    - **The webhook.** It is the one route open to a caller with no account, only for `POST`, and the answer to a bad signature is the same 401 whatever else is wrong (no source set, no secret set).
      The body is read up to 1 MiB (413 over it) as bytes; the signature is checked over those bytes; only then is it parsed.
      It takes a push to `refs/heads/<SourceRef>` and answers 202 at once, the import runs after the answer; other events and refs are answered 200 and ignored; a commit id must be 40 or 64 hex characters before it goes to the platform's address.
      A push delivered late (the commit is not ahead of the last imported) is held only while the ref still is at that commit; if the ref has moved on, it is ignored, so a redelivery of yesterday's push is no "history rewound".
      The backoff holds the poll back and not a webhook.
    - **The poll and the state.** The tick starts the poll when `next_at` has come (every 15 minutes; after a failure the gap doubles at each failure in a row, to 6 hours).
      The ETag of the ref is kept only once what it stood for was taken, so a failed import is looked at again.
      The state of the source is one row (last commit, status `ok`, `failed` or `held`, error, times, failures, the problems of the last commit); a commit's row and the state are written in the step that writes its versions.
    - **Once.** The key is the commit's sha (`aipb_import`), taken inside the step that writes the versions, under a lock that serialises imports across nodes; the plugin's own lock keeps a node from reading a tree twice.
      A commit that is imported already and is meant again (a ref that came back to it, an administrator's re-import) writes nothing and only moves the baseline; to take the content of an older commit as a new version, make a revert commit.
      An administrator's re-import (`POST sources/import`, optionally with a commit id) skips the `ahead` check and nothing else.
    - **Who owns a name from git.** The plugin's own bot, which is only the account the versions are shared by: `share` of the name is refused (409) and the person fallback of `Approvers:` does not apply, so a git playbook must name its approvers; without them its version is imported and no card is ordered (the page says so).
      A role's autorun and the standing agreement of a git concept ask for a bot that may publish the name, which none does; they are left for a later slice.
    - **Who may agree.** The approvers come from the repository's content, so whoever may merge chooses them: a version from git is agreed only while the plugin setting `Confirmers` is not empty (without it the version is imported, no card is ordered, and the page says "set Confirmers to let this source's versions be agreed"; a press is refused too).
    - **A missing card, a baseline that moved, taking a commit again.** A version that has no card (no channel, no Confirmers, a refusal of the edge) gets it at the next look at the same commit; a failure that is not the settings' is tried three times and then said on the page, and an administrator's re-import tries again.
      The store writes a commit only if the baseline the decision was made against is still the baseline (checked under the import lock), else the decision is made again (up to three times), so two nodes cannot leave older content as the latest version.
      A commit imported before and taken again (an administrator's re-import, or a ref that came back to it) makes its content the current version as a new version if the latest differs, and asks for its agreement; nothing is deleted.
      A folder in the tree whose first file cannot be read (too big, over the budget) is present: it keeps its versions and the page says why; a file that does not fit the 64 MB is not counted, so smaller ones after it are read.
      One import runs at a time per node and a newer push replaces one that waits; a panic is a log line; one import may take ten minutes.
    - **The agreement card.** The plugin's bot posts a line in `RunChannel` (naming the commit and the page) and orders the card in that thread, to the approvers the server's confirmers allow; the card of the version before is closed.
      A press is read as a press on a go card is: the same check of the edge's record, the card asked for by the plugin's own bot, the first valid press decides; a ❌ is answered on the card and a later commit asks again (there is no way to ask again for the same version).
      No channel, no approver, or a refusal of the edge leaves the version imported and says why on the page.
    - **Runs under way.** A run is pinned to its version and the import never moves it.
      The rule of the agreement that ended is the rule of a share (`agreementOf`): after a new version ends the agreement of version n, the marks of a run on version n are refused with the reason until the owner decides (decided by the coordinator: fail-safe, as it is); the card says so.
      A better rule is the maintainer's (see Open questions).
    - **Secrets.** `SourceToken` and `SourceHookSecret` are secret plugin settings, read in one place; the token goes in a header, no redirect is followed (a header of GitLab's kind is not stripped by the client when a redirect leaves for another host), an error text or a log line is cleaned of both before it is stored or written, and the page says only whether they are set.
28. **The list, the buttons and the timeline.** The list "waits for you" shows, per run, the step that waits for the viewer, since when, and what is expected (a card to press, a mark to make, a go); the list "all runs" groups by category and shows state, queue position and age.
    The page of a run adds to what exists a **timeline** that merges the marks with the plugin's own events (requested, go ordered, go pressed by whom, window open, reminder sent, pinged by whom, overdue, stood, adopted, late report accepted or refused).
    **Start** and **Ping** are the only new buttons.
    Neither decides: Start posts a request that a rule above may refuse or park behind a go card, and Ping posts one mention in the thread; a press that decides (go, agree, a person's step, decide) stays a card of the edge (Decision 7).
    A ping is limited to one per run, step and account per ten minutes and ten per account per hour, counts against the budget of Decision 23, and is written to the timeline.
    Built in slice 4, with these readings:
    - **What waits for whom.** `GET runs?waits=me` takes no other value of `waits`; it lists the runs of the plugin that are `requested` (the go card is addressed to the viewer: the approvers the server's confirmers allow), `stood` (the stand card is addressed to the viewer) or running with a step in hand that names the viewer's own account, the longest wait first.
      Her own account only: the owner of a bot is not listed for the bot's step (she may mark it, but the agent does the work).
      A run the plugin has not begun, has ended, or mirrors is on no list.
      The time of a go is that of the line `go-ordered` of the run's card; of a step, since its predecessors were done or the run began, or its start when started.
    - **Categories.** The category of a playbook is its folder in git (slice 5), so until then the groups of "all runs" are the playbooks; a run that carries a `category` is grouped by it.
      The age is computed by the page.
    - **Ping.** A ping is for the step in hand of a run that is `running` or `stood`; a step that does not wait yet is refused with 409 naming the step that does, and so is a run that waits for its go.
      "An actor of the run" is an account named by any step of its plan (the account itself, not the owner of a bot); "the curator" is the account the `Curator:` header names.
      The limit of ten minutes is checked on the run's own journal under its lock, the limit of an hour on the lines `pinged` of all runs the account sent in the hour (a soft limit: two pings at the very same moment may pass the eleventh).
      A ping the limits refuse writes nothing; one the budget sends to the requester by direct message is still written.
      A ping is written to the timeline after its message is sent: a send that failed is answered 502, writes nothing and uses up no limit, so the retry is taken at once.
      The hourly limit is counted outside the run's transaction, so N parallel pings by one account to N different runs can pass it; the ten-minute limit is checked again inside the transaction, so two pings of one step at the same moment write one line and the second is told 429 though its message went.
      A step with no actor is pinged without a mention: the text starts with the account that asks.
      The quiet hours do not hold a ping: a person asked for it.
    - **Timeline.** The server makes it (`timeline` of `GET runs/{run}`, with `may_ping` for the viewer): every line of the journal in its order but the tool's bookkeeping (`notified`, `thread`), each with a label in words, whether the plugin wrote it, the proof or the reason; a value of a secret is covered.
      The raw `events` of the same answer have the value of a secret covered in every text field.
      The page draws it newest first.
29. **Slices.** The order is in `tasks.md`; each slice has its own spec requirements, tests and mutation list and ships alone.
    The pilot consumer, the role that rolls out the back-end, is complete after slice 3: its concept carries `autorun:` with `by:` naming the role, `Go: approvers`, `Lock:` for the queue and `not-before:` for the window.
    The role requests a run for a commit and a tier, the owner or the co-owner presses go, the steps announce, roll out in the window and smoke-check.
    Slices 4 and 5 improve what the pilot sees; git (slice 5) is not required to begin, because `share` still publishes.

### Who may do what

| Act | Who | Why it is allowed |
|---|---|---|
| request (Start button) | an account on the playbook's `Approvers:` that is a person | it only creates `requested`; with `Go: approvers` nothing starts without a press |
| request (autorun) | the bot of a role listed in the concept's `by:` | the standing agreement (`playbook-autorun`); the plugin knows the role from the bot account (its login is the role name, and the bot must belong to the person who owns the playbook), a stronger check than the process tree |
| request (event, later) | the plugin itself, for a concept whose `by:` lists `event` | Decision 18, last paragraph |
| go | a person on `Approvers:` and `Confirmers`, by a press on the card | Decision 7 |
| ping | an approver, the account that requested the run, an actor of the run, the curator | it posts a mention; it decides nothing |
| mark | as in stage 3 | unchanged |

### Clocks

| Clock | Starts | Fires when | What happens |
|---|---|---|---|
| `go-remind` | the go card is ordered; cancelled by the press or a decline | `RemindEvery` (default 1 h), doubling, at most 3 | the card's thread gets a reminder to the approvers (Decision 23) |
| `go-card` | a request arrives in the quiet hours and its plan has no `Night: go` | the end of the quiet hours | the go card is ordered (its `go-remind` and `go-lapse` start then) |
| `go-lapse` | the go card is ordered (so quiet hours do not eat it); cancelled by the press or a decline | `GoWithin` (default 24 h) | the run, still `requested`, is `lapsed`, the requester is told, the card is closed |
| `window` | a step's `not-before:` is set | the time given | the step is ready; the actor is mentioned (Decision 6) |
| `window-close` | a step with `not-after:` is not started | the `not-after:` time | the run is `stood` "the window of step N passed" and a card asks a person (Decision 24) |
| `ready-wait` | a step is ready | `ReadyWait` (default 15 min), doubling, at most 3 | the actor is mentioned again; then Decision 25 |
| `within` | a step starts | its `within:` | the curator is told once, the mark `overdue` is written; the step is not stopped |
| `holder-wait` | `overdue` of a started step | `ReadyWait`, doubling, at most 3 | the holder is mentioned again; when the chain ends without a mark the run is `stood` (Decision 25) |

### Decision 30 — what a request rests on

30. **A request needs a current agreement, and the plugin holds the standing agreement (decided here, 12.12 review).** For a concept with an `autorun:` block the request needs a **current standing agreement**: a row in `aipb_standing` whose digest equals the digest of the concept, its includes and its files in the version in force.
    It is not withdrawn.
    The row is written by the plugin when the edge card of the standing agreement is pressed under the checks of stage 2 (task 2.6 of `playbook-mattermost`).
    For a shared concept the person's prompt verb `/playbook autorun <concept> [off]` cannot wait for a press, so it refuses and points to `aipb playbook autorun-ask <name> [off]` (a verb added by slice 2): a session orders the card, the person presses it, and the verb sends the pressed record to the plugin, which writes or withdraws the row.
    The plugin's row is the only state; a local record of a shared concept is never read by it.
    An import of a new version that changes the concept, an include or a file withdraws the row at once (Decision 27), and a role's request is then refused with 409 "no current standing agreement"; the plugin never reads any state from a person's machine.
    For a plan with no `autorun:` block the agreement of the version in force is current when every part is agreed (the concept part and the values part of `playbook-values-agreement`).

### Decision 31 — a link in every text about a playbook or a run

31. **Every card, notice and message that names a playbook or a run carries a link to its page, built from the chat's site URL; with no site URL it carries none (decided 16.12).** The page of a playbook is `<site>/plug/ai-playbooks/<name>` and the page of a run `<site>/plug/ai-playbooks/run/<id>` (the pages of `playbook-mattermost`, 1.5 and 3a.5); the site is the server's `SiteURL` setting.
    The plugin reads the setting itself; the tool asks the plugin once per process on its health route (`site_url`), because ai-most has no call that names its server's public address — the question is one function of `bridge.py` and goes to ai-most the day it has a call of its own.
    The two builders (the plugin's in `links.go`, the tool's in `plan_links.py`) trim the base's trailing slash, escape a name or an id byte by byte and refuse `.`
    and `..`; `tests/vectors/links.json` holds both to the same answers.
    **No site, no link.** A link that is relative, or built on a guessed host, opens nowhere or on the wrong site, and the person who clicks it learns nothing; a text with no link is the text the person had before.
    A base that is not an `http` or `https` address with a host, or that holds a query or a fragment, is no site.
    **Where the link goes.** It is the last line of a notice or a post, the last words of a card's `why` (the text before it is cut to leave room: the link is never cut) and a `link:` line of `aipb playbook show` and `start`.
    It is never in the command block of an edge card: the plugin reads a press against that block, so the block is byte-identical with and without the link.
    A text about a run links the run; a text about a playbook that has no run yet links the playbook; a playbook that was never shared has no page and gets none.
    The post of a run's waiting for agreement links both, the playbook to agree to and the run, on one last line.
    **What a base may be.** Letters, digits and `-._~:/%` after `http://` or `https://`: no `@` (so no user name), `;`, `|`, back-tick, space or other mark, because a card clears such characters out of its text and the link in it would no longer be the one built.
    A link longer than 200 characters is no link, so that a card's text always has room for its words; a card is never refused, and never fails, for the length or the look of the site.
    **A run is linked only when the plugin has it.** The tool links a run once the run is the plugin's or the plugin has taken a line of its journal; before that (the plugin was down) the page does not exist, so the text links the playbook, or nothing for a playbook that was never shared.
    **Known effect.** `form.conform` keeps a line that holds only a link on a line of its own, so any post the tool reflows keeps such a line apart from the paragraph before it, whatever the link is.

## Data

New columns and tables (the plugin's migrations, `aipb_` prefix, PostgreSQL only):

| Table | Fields |
|---|---|
| `aipb_run` (add) | `authority`, `state`, `values_json`, `trigger` (`button`, `autorun`, `event`, `adopt`), `requested_by`, `go_card`, `go_by`, `go_at`, `lock`, `queued_at`, `stood_at`, `stood_total` |
| `aipb_run_event` (add) | `origin` (`aipb`, `plugin`), `client_at`, `late`, `record` (the edge press record a person's act rests on; one record, one act) |
| `aipb_clock` | `id`, `run`, `kind`, `step`, `performer`, `due_at`, `n`, `fired_at` |
| `aipb_standing` | `concept`, `digest`, `given_by`, `given_at`, `record`, `withdrawn_at`, `withdrawn_why` |
| `aipb_ping` | `id`, `run`, `step`, `by`, `at`, `post` |
| `aipb_version` (add) | `source_sha`, `source_path` |
| `aipb_playbook` (add) | `category`, `origin` (`share`, `git`), `gone_at` |
| `aipb_import` | `id`, `at`, `sha`, `ok`, `error`, `playbooks_json` |

Routes (all under `/plugins/ai-playbooks/api/v1/`):

| Route | Use |
|---|---|
| `POST playbooks/{name}/runs` | a request |
| `POST playbooks/{name}/standing`, `GET playbooks/{name}/standing` | the standing agreement of a concept: its card's record (`on` or `off`), and its status |
| `POST runs/{run}/marks` | a mark of a `plugin` run |
| `POST runs/{run}/adopt` | adoption |
| `POST runs/{run}/ping` | a ping |
| `GET runs?waits=me` | the list of what waits for the viewer |
| `GET categories` | the groups of the list |
| `POST hooks/git` | the webhook |
| `POST sources/import` | an administrator's re-import |

Settings added: `RunChannel` (`<team>/<channel>`, where the threads of runs open; slice 2), `RemindEvery`, `GoWithin`, `ReadyWait`, `TickSeconds`, `QuietFrom`, `QuietTo`, `QuietZone`, and the source settings of Decision 27.

## What this contradicts or changes in earlier decisions

- Decision 14 says a run is started by a person on `Approvers:` or by an agreed autorun; now also by an event (slice 7), and the start is always a request followed, by default, by a go card.
- Decision 10 (first publisher owns a name) does not apply to a name from git.
- The runs route's comment "Nothing here decides anything: the mirror only records" holds for `mirror` runs only.
- The stage 3 sentence "the machine that wrote the mark tells that step's actor with `aimost inbox put`" holds for `mirror` runs; for a `plugin` run the plugin's bot mentions the actor (Decision 6).
- `playbook-autorun` exit codes of `new` (0, 3, 1) gain "requested" for a shared playbook: exit 0 with "waiting for go; the first actor is told at go".
- `playbook-mattermost` task 2.6 says the CLI "stays the source of truth" for the standing agreement; for a shared concept Decision 30 moves that state to the plugin.
- Decision 15's `to` of the agreement card is `Approvers:`; the go card narrows it to `Approvers:` and `Confirmers` (Decision 18).

## Open questions

This is the maintainer's; the design does not assume an answer.

1. **Cancelling a run.** A person's cancel of a run that is `running` is a person's act, hence a card; the design adds no cancel and leaves a run to finish, stop or stand.
   Recommendation: add it as a card in slice 4 once the pilot has used runs for a week.
2. **A run under way when its version's agreement ends.** `Runs under way SHALL keep their version` and "a run under way finishes on version n" (Decision 27's scenario) cannot both hold with the rule of slice 1: a new version (from `share` or from git) ends the agreement of version n, and every mark of a run on version n is then refused with "the agreement of version n ended".
   The slice keeps the run on its version and leaves the rule; the choice is whether a run that began on version n may finish on it after n+1 is imported, and then which agreement it rests on.
   Recommendation: a run keeps resting on the agreement of the version it began on, which stays valid for it (ended for new runs only), and the person who wants it stopped uses the cancel of the question above.

## Risks

- The loop budget is a rule of ai-most's that the plugin can only approximate from the thread; a change there changes the number four.
- The clocks make the server the single place that wakes agents: a stuck tick stops every reminder, so the page shows the time of the last tick and the list says "clocks stalled" when it is old.
- Reading git with one token gives the plugin the right to read the whole repository; the token is a read token for that repository only, and the plugin ignores every path outside `SourceRoot`.
