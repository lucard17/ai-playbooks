# Design: playbook-plugin-run

## Context

`playbook-mattermost` stage 3 says the [journal](../../../docs/glossary.md#journal) of a shared playbook lives on the server, and Decisions 13 to 15 say who drives a run: the plugin, not a laptop.
The runs slice already shipped holds an append-only **mirror**: `aipb` writes its local journal first and sends each line to `…/runs/<run>/events`, and the plugin only records, folds and shows (`runs_api.go`, `src/aipb/plan_runs.py`).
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
  requested --> queued: go pressed, a lock is held
  requested --> running: go pressed (or Go none)
  queued --> running: the lock is free
  requested --> lapsed: nobody pressed in time
  requested --> declined: an approver pressed no
  running --> stood: no one can take a ready step
  stood --> running: any mark
  running --> finished: the last step is done
  running --> stopped: a step stopped the run
```

A run row has one state at a time; the page and the list read it, and no state is set by anything but a rule below.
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
    A line is sent at most once as a mark: its key is `(run, step, ev, sid)`, so a resend after a lost answer is a no-op.
    **Adoption.** A `mirror` run is adopted by `aipb playbook adopt <name>` (and by the next write of `aipb` on a shared playbook, which asks the plugin first).
    The plugin folds the lines it holds and `aipb` folds its journal; when the marks per step and the agreement digest are equal the plugin writes an `adopt` event and flips the run to `plugin`.
    A step that is started and not done may be adopted: its holder and its start time carry over, so `within:` keeps counting from the real start.
    When the folds differ, the plugin names the first differing step, the run stays `mirror`, and nothing blocks: the local journal still decides.
    After the flip `aipb` refuses to write marks of that run locally and writes through; the old local lines stay as history.
18. **A run is requested; a go card starts it (decided 12.12).** Anything that wants a run — a button, a role's autorun, later an event — makes a **request**: `POST /api/v1/playbooks/{name}/runs` with the values of the case and a label of the trigger.
    The plugin checks who may ask (Decision 19), the bounds (Decision 20), creates a run in `requested`, pins it to the agreed version now in force and its digest, and orders a **go card** in the run's thread from its own bot (Decision 15).
    The card names the playbook, the version, the digest and the run's values in clear and in its command block (`start run <id> of <name> version <n> digest <sha> values <hash>`), is addressed (`to`) to the `Approvers:` of the playbook, and links to the run's page.
    A press counts under the checks of stage 2: the card is the edge's and unedited, the presser is on `Approvers:` and on `Confirmers`, and is not a bot, the record is new, and the block equals the line the plugin builds from its own row.
    **The first valid `yes` wins**; the owner and the co-owner are equals, so either one starts the run, and a `no` of an approver that came first declines it.
    When a press arrives, the run's version and digest are those pinned at the request: if the agreement changed meanwhile the plugin does not start it, closes the card as stale, and orders a fresh card for the new version, as the retry loop does for a wrong press.
    The card is the event; the page, the button and the route carry no start by themselves when the plan says `Go: approvers`.
    **Event and time requests (slice 7, optional).** A merge webhook of a path or a time of day may make a request in the plugin's own name, only for a concept whose standing agreement lists `event` in `by:` and whose block names the path or the time.
    The values come from the event (the commit's sha) inside the same bounds, and the go card stays as the plan says.
    They are not the pilot's trigger: the pilot is requested by its role or by a button, and started by the press.
19. **Who may request, ping and mark.** The table "Who may do what" below is the rule.
    Every other account is refused with 403 and a message that says why.
    The header `Go:` of the plan (part of the agreed text) is `approvers` (the default) or `none`: a run of a plan with `Go: none` goes from `requested` to `running` at once, so an autorun that must not wait says it in its concept, and the person reads it before she agrees.
20. **Values and bounds.** A request carries the values of its case.
    For a concept with an `autorun:` block they must lie inside the bounds the block names (the same rules as the local `new --case`: a safe alphabet, an allowed set, the `limit:` per period), and the plugin parses the block itself, with the vectors of `playbook-autorun`.
    A plan without the block takes no values from a request: the run is the agreed case as it is, and Start only runs what was agreed.
    Values never come from a page form that is not checked against the same bounds, so Start cannot introduce content nobody agreed.
21. **The queue.** A plan may carry `Lock: <name>` (part of the agreed text): at most one run per lock is `running` or `stood` at a time.
    A press on the go card of a second run does not start it: the run goes to `queued`, in the order of the presses, and starts when the first one is final.
    The page of the list shows the queue as "position 2 of 3 for <lock>".
    A lock is per server and per name; it is not a lease with a timeout, because a rollout that vanishes must be seen by a person, not released by a clock (Decision 25).
22. **The plugin's clocks.** The plugin owns every time rule; `aipb watch` is the fallback of a person without the plugin and does nothing for a `plugin` run.
    The table "Clocks" below lists them, and the data is a table `aipb_clock(id, run, kind, step, performer, due_at, n, fired_at)` read by the rule "due and not fired".
    A tick (`TickSeconds`, default 30) takes due rows with `FOR UPDATE SKIP LOCKED`, writes the event in the same transaction and marks the row fired, then posts; a post that fails is retried at the next tick and never duplicated, because the post is keyed by `(clock id, n)`.
    After downtime the plugin fires each overdue clock once, not once per missed period, so a restart never floods a thread.
    Only the server's time is used.
    A server with several nodes runs the tick on one node at a time through the plugin framework's cluster helper (`cluster.Schedule` of `pluginapi`; not tried here — task 3.1 checks it against the pinned version).
23. **Whom the plugin pings, and how often (the loop limit).** Known (Decision 6, ai-most's answer of 08.12 read from its code): a post of another bot reaches a role only if it mentions that role's bot; and after six posts of agents in a row in a thread with no person, ai-most pauses the thread.
    **The plugin keeps its own budget below that.** It counts the posts at the end of the run's thread since the last post of a person (a Mattermost account that is not a bot), and when four are already there it posts nothing more into the thread.
    What it must say then goes to a person: a direct message to the person who asked for the run, or a card to the approvers.
    A person's reply or press resets the count.
    The edge's cards are posts of a bot account; whether ai-most counts them toward the six is **not known** (not read here), so they are counted as agents' posts until task 3.4 tries it against a live ai-most.
    An agent actor is woken by a mention in the thread (at most the three of `ready-wait`); a person is reminded by direct message or by the card, at most three times with doubling gaps, and by nothing once the run is final.
    **Quiet hours** are settings `QuietFrom`, `QuietTo` and `QuietZone` (default none): reminders **to people** that fall inside are held until the end; waking an agent and a window's start are never held; a notice that the plan stood while a window of the run is open is not held either.
24. **Window, and what is not a window.** A step may carry `not-before: <time or ${VALUE}>` (a local time with its zone, or a value of the case); the step is not ready before it, and `within:` counts from the later of the start and `not-before`.
    A time already passed when the go is pressed makes the step ready at once; there is no `not-after`, because a missed window is the person's call and is told as "the window of step N is open since …".
    A change of the time is a change of the run's values only before the first step starts, and only through a new request, so a window never moves under a running plan.
25. **The plan stood.** A run is `stood` when a ready step has no performer that can take it: the `ready-wait` chain ended and nobody started the step, or the chain of a started step's holder ended after `overdue` (Decision 26 decides what then).
    `stood` is a mark, not an end: the curator is told, then the people who must decide (a card to the approvers, within the budget of Decision 23); any later mark returns the run to `running` and writes the time it stood.
    The list shows `stood` runs first.
26. **OPEN — the executor is gone.** See "Open questions".
27. **Playbooks are read from git (decided 11.12).** The plugin has one **source** in its settings: `SourceKind` (`github` or `gitlab`), `SourceBaseURL`, `SourceRepo`, `SourceRef` (default `main`), `SourceRoot` (a folder, default the root), `SourceToken` (a read token, stored as a secret) and `SourceHookSecret`.
    The code names no platform and keeps the two in separate small files behind one interface (`List(ref)`, `Get(sha, path)`), as the OpenSpec plugin does.
    A merge to the ref reaches `POST /api/v1/hooks/git` (GitHub: the HMAC in `X-Hub-Signature-256`; GitLab: `X-Gitlab-Token`); an unsigned or wrongly signed call is refused with 401 and changes nothing.
    The plugin then fetches the tree at the pushed sha (never the ref, so a second merge cannot change what one import reads) and assembles each playbook the way `aipb playbook share` does (the concept, its includes, its `concept-file:` entries, the case folders).
    The digest v2 already names files by the path from the repository root, so the digest the plugin computes equals the digest the CLI computes from a checkout.
    A playbook's content is addressed by its digest: **a commit that changes none of its files creates no new version** and asks for no new agreement; a changed one creates version n+1 with `source_sha` and `source_path`, shows the diff, ends the agreement of the old version and orders an agreement card for the new one (Decision 15).
    A poll of the ref every 15 minutes, with `ETag` where the platform allows it, covers a lost webhook; the import is all or nothing per commit.
    **The category of a playbook is its folder** under `SourceRoot` (`ops/rollout/…` gives the category `ops/rollout`), computed at import and shown as the groups of the list.
    **A name from git belongs to the source, not to the first publisher:** `share` of such a name is refused with "this playbook comes from git" (Decision 10 stays for names that never came from git), and the plugin never writes to the repository.
    A run reads the files of the version it started on from the plugin's own copies, so nothing in a run depends on the repository being reachable.
    When the repository or the token fails, the import is marked failed with the time and the error on the playbooks page, the stored versions keep being served and run, and the next webhook or poll tries again with backoff; a playbook that disappears from the tree is marked "gone from the repository" and gets no new runs, while its runs continue.
28. **The list, the buttons and the timeline.** The list "waits for you" shows, per run, the step that waits for the viewer, since when, and what is expected (a card to press, a mark to make, a go); the list "all runs" groups by category and shows state, queue position and age.
    The page of a run adds to what exists a **timeline** that merges the marks with the plugin's own events (requested, go ordered, go pressed by whom, window open, reminder sent, pinged by whom, overdue, stood, adopted, late report accepted or refused).
    **Start** and **Ping** are the only new buttons.
    Neither decides: Start posts a request that a rule above may refuse or park behind a go card, and Ping posts one mention in the thread; a press that decides (go, agree, a person's step, decide) stays a card of the edge (Decision 7).
    A ping is limited to one per run, step and account per ten minutes and ten per account per hour, counts against the budget of Decision 23, and is written to the timeline.
29. **Slices.** The order is in `tasks.md`; each slice has its own spec requirements, tests and mutation list and ships alone.
    The pilot consumer, the role that rolls out the back-end, is complete after slice 3: its concept carries `autorun:` with `by:` naming the role, `Go: approvers`, `Lock:` for the queue and `not-before:` for the window.
    The role requests a run for a commit and a tier, the owner or the co-owner presses go, the steps announce, roll out in the window and smoke-check.
    Slices 4 and 5 improve what the pilot sees; git (slice 5) is not required to begin, because `share` still publishes.

### Who may do what

| Act | Who | Why it is allowed |
|---|---|---|
| request (Start button) | an account on the playbook's `Approvers:` that is a person | it only creates `requested`; with `Go: approvers` nothing starts without a press |
| request (autorun) | the bot of a role listed in the concept's `by:` | the standing agreement (`playbook-autorun`); the plugin knows the role from the bot account, a stronger check than the process tree |
| request (event, later) | the plugin itself, for a concept whose `by:` lists `event` | Decision 18, last paragraph |
| go | a person on `Approvers:` and `Confirmers`, by a press on the card | Decision 7 |
| ping | an approver, the account that requested the run, an actor of the run, the curator | it posts a mention; it decides nothing |
| mark | as in stage 3 | unchanged |

### Clocks

| Clock | Starts | Fires when | What happens |
|---|---|---|---|
| `go-remind` | the go card is ordered | `RemindEvery` (default 1 h), doubling, at most 3 | the card's thread gets a reminder to the approvers (Decision 23) |
| `go-lapse` | the go card is ordered | `GoWithin` (default 24 h) | the run is `lapsed`, the requester is told, the card is closed |
| `window` | a step's `not-before:` is set | the time given | the step is ready; the actor is mentioned (Decision 6) |
| `ready-wait` | a step is ready | `ReadyWait` (default 15 min), doubling, at most 3 | the actor is mentioned again; then Decision 25 |
| `within` | a step starts | its `within:` | the curator is told once, the mark `overdue` is written; the step is not stopped |

## Data

New columns and tables (the plugin's migrations, `aipb_` prefix, PostgreSQL only):

| Table | Fields |
|---|---|
| `aipb_run` (add) | `authority`, `state`, `values_json`, `trigger` (`button`, `autorun`, `event`, `adopt`), `requested_by`, `go_card`, `go_by`, `go_at`, `lock`, `queued_at`, `stood_at`, `stood_total` |
| `aipb_run_event` (add) | `origin` (`aipb`, `plugin`), `client_at`, `late` |
| `aipb_clock` | `id`, `run`, `kind`, `step`, `performer`, `due_at`, `n`, `fired_at` |
| `aipb_ping` | `id`, `run`, `step`, `by`, `at`, `post` |
| `aipb_version` (add) | `source_sha`, `source_path` |
| `aipb_playbook` (add) | `category`, `origin` (`share`, `git`), `gone_at` |
| `aipb_import` | `id`, `at`, `sha`, `ok`, `error`, `playbooks_json` |

Routes (all under `/plugins/ai-playbooks/api/v1/`):

| Route | Use |
|---|---|
| `POST playbooks/{name}/runs` | a request |
| `POST runs/{run}/marks` | a mark of a `plugin` run |
| `POST runs/{run}/adopt` | adoption |
| `POST runs/{run}/ping` | a ping |
| `GET runs?waits=me` | the list of what waits for the viewer |
| `GET categories` | the groups of the list |
| `POST hooks/git` | the webhook |
| `POST sources/import` | an administrator's re-import |

Settings added: `RemindEvery`, `GoWithin`, `ReadyWait`, `TickSeconds`, `QuietFrom`, `QuietTo`, `QuietZone`, and the source settings of Decision 27.

## What this contradicts or changes in earlier decisions

- Decision 14 says a run is started by a person on `Approvers:` or by an agreed autorun; now also by an event (slice 7), and the start is always a request followed, by default, by a go card.
- Decision 10 (first publisher owns a name) does not apply to a name from git.
- The runs route's comment "Nothing here decides anything: the mirror only records" holds for `mirror` runs only.
- The stage 3 sentence "the machine that wrote the mark tells that step's actor with `aimost inbox put`" holds for `mirror` runs; for a `plugin` run the plugin's bot mentions the actor (Decision 6).
- `playbook-autorun` exit codes of `new` (0, 3, 1) gain "requested" for a shared playbook: exit 0 with "waiting for go; the first actor is told at go".

## Open questions

These are the maintainer's; the design does not assume an answer.

1. **The executor is gone (blocks slice 6).** The session that holds a step, or the role that should take a ready step, does not answer after the chain of Decision 22 and the run stands.
   Options:
   - **A.
     Stand and tell a person.** The plugin only reports; nothing moves without her.
     Safe, and it needs no new rules; a night rollout waits for a person.
   - **B.
     Another listed performer takes it.** For a step that lists several performers in `Who:`, the plugin mentions the next one after the chain, and that one `take`s it.
     Fits the rule that a participant who drops out never stops a run; unsafe for a step that already started, because half of its effects may exist.
   - **C.
     A person decides by a card.** The plugin orders a card naming the options ("hand to <performer>", "wait", "stop the run"); her press is the decision.
     Uniform with Decision 7; slower than B at night.
     **Recommendation:** B for a step that has not started and lists another performer, C for a step that started (and for a step with no other performer), A as the floor when nobody on the list is a person who can answer; a step may opt out of B with `take: never`.
2. **Where the go card goes at night.** With quiet hours set, a rollout request arriving at night waits for the morning; is a rollout request allowed to wake the approvers (an exception per plan), or does it always wait?
   Recommendation: it waits, and a plan that must not may say so in its concept; blocks only the pilot's night windows.
3. **Cancelling a run.** A person's cancel of a run that is `running` is a person's act, hence a card; the design adds no cancel and leaves a run to finish, stop or stand.
   Recommendation: add it as a card in slice 4 once the pilot has used runs for a week.

## Risks

- The loop budget is a rule of ai-most's that the plugin can only approximate from the thread; a change there changes the number four.
- The clocks make the server the single place that wakes agents: a stuck tick stops every reminder, so the page shows the time of the last tick and the list says "clocks stalled" when it is old.
- Reading git with one token gives the plugin the right to read the whole repository; the token is a read token for that repository only, and the plugin ignores every path outside `SourceRoot`.
