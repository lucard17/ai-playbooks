# Design: playbook-mattermost

## Context

Today `aipb playbook` keeps three things locally, under `~/.local/state/ai-playbooks/playbooks/<name>/`: the [agreement](../../../docs/glossary.md#agreement) (the digest of the case folder, who agreed, when, how), the [journal](../../../docs/glossary.md#journal) (`journal.jsonl`: approve, start, done, fail, stop, take, decide and notice records with the actor, a proof, and the digest of the step), and the fold (the marks of the steps now, computed from the journal under the agreed digest).
The content — the concept, the values, the README, the scripts — stays in git.
The only outside tool is the `aimost` CLI of ai-most, called from `src/aipb/bridge.py`; the canon says so ("The tool talks to ai-most and to nothing else").

The maintainer's decisions of 06.12, binding for this change:

- The whole plan is readable in Mattermost, without git or a terminal.
- The server keeps copies of the plan files and the difference between versions.
- The person agrees after reading it in Mattermost.
- The look is the look of ai-plan; the colours follow the Mattermost theme.
- An [actor](../../../docs/glossary.md#actor) is a Mattermost account — a person or one of their bots.
- The first server is the personal Mattermost; the work one comes later.
- Go is built in Docker.
- Delivery of steps stays `aimost inbox put`; an actor ai-most does not know fails `check`.

## Stages

The work is cut so that each stage is useful and testable without the next.

```mermaid
---
title: The three stages of the Mattermost plugin and what each one adds
---
flowchart LR
  A["1. Read<br/>copies, page, diff<br/>local agreement stays the authority"] --> B["2. Agree<br/>the person agrees in Mattermost<br/>to the copies she read"]
  B --> C["3. Marks<br/>the journal lives on the server<br/>accounts mark their own steps"]
```

Stage 1 changes nothing about who decides: the server is a mirror, and a wrong or missing copy cannot start or stop any step.
Stage 2 moves the authority of the agreement of a shared playbook to the server.
Stage 3 moves the journal.

## What the ai-plan plugin tells us

The sibling project ai-plan ships a Mattermost plugin (`mattermost/`: a Go server part of about 900 lines and a plain-JavaScript web part of about 200 lines, no bundler).
It was read for this design; what it is and what it does:

| Aspect | ai-plan plugin |
|---|---|
| Manifest | `plugin.json`: server executables for `linux-amd64` and `linux-arm64`, one web bundle (`webapp/main.js`), `min_server_version` 10.0.0, a settings schema (service URL, a secret key, admins) |
| Server part | a **gateway**: it holds no plan data; every request under its route is proxied to an outside service with a shared key and the acting user's identity |
| Identity | the `Mattermost-User-Id` header that the Mattermost server sets for an authenticated plugin request; for the embedded page a short-lived signed ticket; for its CLI a signed token minted by a slash command (the CLI is outside Mattermost and cannot hold a Mattermost session) |
| Buttons | interactive-message actions pointing at the plugin's own relative URL, so the plugin receives the presser's id; before it writes it checks that the post is a bot's and that the pressed option is one the post really offered |
| Web part | React from `window`, no bundle step; a Playbooks entry in the product menu, a channel header button and a page in the centre or across the whole window; personal settings under "Plugin preferences" (kept by Mattermost as `pp_<plugin id>` preferences) |
| Style | Mattermost's CSS variables (`--center-channel-bg`, `--center-channel-color`, `--button-bg`, `--link-color`, `--away-indicator`) are mixed into the page's own variables (`--bg`, `--panel`, `--line`, `--muted`, `--text`, `--hi`, `--accent`, `--warn`); repainted when the theme changes; a personal switch to its own dark theme |
| Build | `build.sh`: Go tests, then `go build` for two architectures, then a tarball in which every directory has an entry (Mattermost extracts without creating missing directories); **needs Go on the host** |
| Storage | the plugin's key-value store only (secrets, counters) |

### What the playbook plugin reuses, and what is its own

Reused as patterns, rewritten in this repository (no file is copied or imported):

- The layout: `plugin.json`, `server/` in Go, `webapp/main.js` in plain JavaScript on `window.React`, one tarball; the same two architectures and the same `min_server_version`.
- The tarball rule: an entry for every directory.
- The identity rule: the plugin trusts the `Mattermost-User-Id` header and nothing in a request body.
- The button rule: an action URL relative to the plugin, the presser read from the request, and the content of what is pressed read from the plugin's own storage, never from the button.
- The look: the same variable names and the same mix of the Mattermost theme, so a person who opens both plugins sees one family; the entry in the product menu, the channel header button and the page; the personal preference for the plugin's own dark theme.

Its own, because ai-plan does not have them:

- **Data.** ai-plan has none of its own; this plugin stores versions, file copies, agreements and a journal, so it needs real tables (see Storage).
- **Authentication of bots.** An agent session reaches this plugin with the access token of its bot account, which Mattermost itself authenticates and turns into the same header; ai-plan's tickets and CLI tokens exist only because its service is outside Mattermost, and are not needed here.
- **Rules of who may write what.** Only a person in a web or mobile session may agree; no bot and no token may.
- **The parser, the fold and the digest** in Go, checked against the Python implementation by shared vectors.
- **The page.** Written to render itself with React elements instead of hosting an outside page in an iframe, because nothing outside Mattermost serves it.
- **The build.** Go runs in a pinned Docker image; no Go on the host (the maintainer's decision), so ai-plan's `build.sh` cannot be taken as it is.

### Separate plugin or shared

**A separate plugin**, with its own id, manifest, version, tarball and release.
Reasons:

- The lifecycles differ: ai-plan is a gateway whose data lives elsewhere and which changes with its service; this plugin owns its data and changes with the playbook format.
- The trust models differ: ai-plan's actions are answers that any permitted person may give, while here the acts of a person are closed to bots and tokens, and a mistake in one plugin must not loosen the other.
- This repository is public and depends only on ai-most; ai-plan is another project with its own release rhythm, and a dependency between the repositories would turn each release of one into a coordination with the other.
- A shared plugin would force one Go module and one webapp for two unrelated products.

Nothing is shared in code.
What the two plugins may share is what both already use: Mattermost itself (accounts, themes, the product menu), and the ai-most CLI for posts and buttons.
If one day both need the same helper (the theme mixer, the tarball step), it is published as a package or a tool with its own release, and each side depends on that release — not on the other's source.
Until then each plugin carries its own few lines; the cost is small and the drift is visible in review.

## Transport: how the copies and the marks reach the plugin

The requirement is that `aipb` depends only on the `aimost` CLI.
The plugin lives inside Mattermost and answers HTTP under `/plugins/ai-playbooks/api/…`; Mattermost authenticates the caller by the caller's access token and tells the plugin who it is.
The tokens of the bots are held by ai-most (`aimost bot add` writes them into its own configuration); `aipb` must not read ai-most's files.

**Decided 07.12 (Decision 1): one new call in ai-most, `aimost api <METHOD> /plugins/<id>/… [--data -]`** — an authenticated request as the bot of the calling role (the role is found as `aimost post` finds it), the body on standard input, the answer on standard output, the HTTP status as the exit code class.
The call is narrowed to `/plugins/<id>/…` of an allowed plugin id (a setting of ai-most, here `ai-playbooks`); any other path is refused, so the call is not a general Mattermost client for an agent.
The call can only be made as the bot, never as a person, and it carries no way to press a post action (see Stage 2).
In `bridge.py` it is one function — the same way as every other call and as every gap ai-most has not closed yet.
The token never reaches `aipb`, and the canon requirement stays true.
ai-most took it: a short spec first, the owner reads it, then the code (its pull request number is to follow).
Stage 1 publication depends on this call; see the dependency in `tasks.md` 0.1. Without this call (an older ai-most), the shared mode is unavailable, `check` says so in one line, and every local feature works as before.

What is sent:

- `share`: one request with the expanded plan text, the structure, and every agreed file (its key, path, executable bit, sha256 and bytes, base64), at most the existing limits of 200 files and 5 MB per folder.
- Later, stage 3: one small request per mark.

The person reaches the same routes from the web part with her own session; the bot and the person are told apart by the server, not by the route.

**The alternative that needs nothing new in ai-most: a post with an attachment.** `aimost post --file <path> --attach` already puts a file into a post; the plugin reads it in `MessageHasBeenPosted` and answers in the thread (a refusal is a reply that `aimost thread` reads).
It works for `share`, but it is asynchronous (the caller polls the thread for the answer), clumsy for the many small marks of stage 3 (one post and one wait per mark), and a refusal has no exit code.
It stays only as a fallback for an ai-most without the call; stage 3 on it is possible but poor.

## Stage 1 — read the plan in Mattermost

### What is stored and shown

- **The expanded plan text** — the text after `${…}` substitution and loop unrolling, line ends normalised — exactly what the digest covers.
- **A copy of every agreed file**: the concept, the values, the README, each include, each `file:` and `concept-file:` entry (scripts included), the exact bytes the digest is of.
  Copies are stored once per content (by sha256), so a script shared by several cases exists once; a version lists which contents it consists of.
- **Versions.** A `share` of changed content is a new version; the old one stays readable.
- **The difference.** The page shows, for a file that changed between two versions, a line diff; for the agreed version against the current one it shows both and says which differ.

The page shows: the case README first (why, the window, the decisions), then every step with its text, its actor, what it waits for, its proof and its recovery; below, the files, each readable in full; the version list; who shared and when.
A step of a plan shows its mark once marks exist (stage 3); in stages 1 and 2 it shows the shared text only.

### Plan text and structure

Stage 1 shows the expanded text as it is — it is pseudocode meant to be read — with the steps set off by the page.
`aipb` also sends the parsed structure; stage 1 uses it only to lay out the steps, and the page says it is "as published by <account>".
The structure is not trusted for anything that decides: before stage 2 the plugin parses the text itself (a port of `plan_format` and `plan_blocks`) and shows the steps from its own parse, so what the person agrees to is what the server understood.
This is decided here: stage 1 shows the expanded text with the steps set off; the plugin's own parse comes with stage 2.

### Storage

The plugin's key-value store has no queries, and ai-plan uses it only for small values.
The proposal is the plugin's own tables in the server's database through the plugin API's database handle (`Store.GetMasterDB()` of the plugin API client), with the plugin's own migrations: SQL for "what waits for whom" and "the history of one playbook" without another host.
A plugin may use the handle (Decision 9, task 1.1); the storage sits behind an interface so that it can be replaced.
The personal and the work server have separate databases and share nothing.

Tables (sketch):

- `playbook(name, title, repo, case_path, created_at, created_by)`, `version(playbook, n, text, text_sha, shared_by, shared_at)`.
- `blob(sha256, bytes)` — stored once; `version_file(version, key, path, sha256, exec)`.
- Stage 2: `agreement(playbook, version, digest, entries_json, text_sha, agreed_by, agreed_at, via)`; `entries_json` maps each key to the sha256 so a mismatch is named per file.
- Stage 3: `event(id, playbook, step, ev, actor, via, sha, sfp, value, proof, why, ts, at)`, append-only (no update and no delete route; the database grant is not a guarantee, and the design says so).

### The digest on every machine (v2)

Today the digest line of the concept, the values, the README and each include holds the absolute path of the file, so the same files on another machine digest differently.
The shared mode needs a digest that does not depend on the machine: **v2** — the key is the path from the repository root, no absolute path enters the line, and the executable bit and the line ends are read as git reads them.
A file outside any repository is refused for a shared playbook; a local playbook keeps working.
v2 replaces v1 for every playbook (decided 04.12, confirmed 08.12: Decision 5): an agreement of v1 reads as "not agreed", and the person agrees once more, on the first start after the change.
Stage 1 does not need it: it shows copies and agrees nothing.
It needs its own pull request, before stage 2.

## Stage 2 — agree in Mattermost

The person's acts are presses on **cards of ai-most's edge** in the plan's thread (Decision 7, decided 08.12); the plugin shows the plan and checks the proof of each press on the server itself.

- **The card.** `aipb` asks for the agreement with `aimost confirm --spec - --thread <plan thread> --json` (the same call `playbook-person-press` uses for a person's step).
  Since ai-most 0.2.0 the card is a post of the edge account, published at the bot's request, and a press counts only on that card, unedited, on a button the edge signed (ai-most 0.2.1 at 22f1754: `src/aimost/attest.py:22`, `src/aimost/edge.py:337`).
  The card's command block names exactly what is agreed — the playbook, the version and the digest of the stored copies — and carries a link "read the plan" to the plugin's page; the person reads the page, then presses.
  Placeholder: the exact line of the command block (for example `agree playbook <name> version <n> digest <sha>`) is fixed with the code of task 2.2.
- **The record.** A press makes the edge write a *press record*: a post of the edge account in the card's thread whose props `aimost_press` hold the card's id, `kind: confirm`, `answer`, the presser's `user_id` and login, the hash of the card's text and the command block the presser saw, the card's author and the bot that asked (`requester`) — all read by the edge from the server at press time, not from the button (`src/aimost/edge.py:337-369`).
  `aimost confirm --json` prints `{"id", "answer": "yes", "by", "user_id", "record"}` on a yes and `{"id", "answer": "no", "by", "user_id"}` on a no (exit 1) (`src/aimost/confirm.py:582`, `src/aimost/cli_confirm.py:46`).
- **The record in the card.** With `EDGE_PRESS_POSTS=off` (ai-most 0.2.2 and later) the edge writes no record post: the same record is an entry of the card's own props list `aimost_presses`, in the same patch that shows the answer, and its id is `<card post id>:<n>` (n counts from 1 over the raw list) — the layout of `src/aimost/attest.py` `in_card` and `src/aimost/edge.py` `record_press` as they stand in ai-most's `main` after 0.2.3, read from that code and not from a running edge.
  The entry has no server time, so the edge's own `at` stands for it.
  The plugin takes both shapes with the same checks; the presser comes from the entry, the entry must name the card it sits in, `<n>` must be written canonically (`1`, not `01`), and the record id the store keys on is the whole `<card>:<n>`.
  A `no` entry of an approver that came first (an earlier `at`) declines the card, whichever shape it has.
- **The plugin checks the proof itself.** The bot sends the agreement through `aimost api` with only the id of the record; the plugin reads the record post and the card from its own database and accepts the agreement only when all hold:
  - the record and the card are authored by the edge account, recognised by its id (a plugin setting names the edge account; the id is resolved once and compared, never the login), and neither is deleted;
  - the record names the card, `kind` is `confirm`, `answer` is `yes`, and no `no` of the same card by an allowed account came first;
  - the card's text now hashes to the record's `hash` (the card was not edited after the press), and the record's command block is exactly the line the plugin builds from its own database for this playbook, this version and this digest;
  - the card's `requester` is a bot that may publish this playbook (its owner's bots, as for `share`);
  - the presser (`user_id` of the record) is an account that is not a bot, and may agree on this server (Decision 5; Decision 12 for the work server);
  - the record was not used before: one record gives one agreement.
    This mirrors how the bridge checks a confirmation (`src/aimost/confirm.py:237-289`), but the plugin does it on the server, so a bot cannot record an agreement without a press.
- **On a phone** the card is pressed in the Mattermost app like any card; the page is read in the app's browser or not at all, and the card says what is agreed.
- The agreement is of what the server holds: the person agrees to the copies shown, and the digest of those copies is the agreement digest.
  A change after the agreement (another `share`) is a new version; the old agreement stops counting, the page shows the difference to the agreed version, and a card for the new version is asked.
- The page is not trusted for content and has no buttons of its own: the playbook, the version and the digest are read from the database, never from a request body.
- **Precondition: the agreement is only as safe as the isolation of agent sessions (Decision 3, decided 07.12 on ai-most#124).** The edge cannot tell a press made by a hand from one made through `POST /api/v4/posts/{id}/actions/{action}` with the person's token, and the plugin cannot either.
  On a **separate chat server** (like the work one) it holds: agents hold no tokens of people, and the proof of the person's "yes" is a record by the edge account, whose key the session does not hold.
  On the **personal local install** (chat in docker on the same machine, one OS user for the chat and all agent sessions) it does **not** hold against an agent session: any session can read the edge tokens (`docker inspect`) or run `mmctl --local` (full server admin, able to mint a session or token of the person), and all role bots' tokens sit under the same uid.
  The owner's word on such an install: unsafe a priori, an exception, a conscious risk; agents then run in a sandbox or in docker.
  Stage 2 is therefore **accepted there as a conscious risk**, and is real only on a separate chat server or with agents sandboxed (project ai-sandbox).
  The design claims no more: the edge record protects against a bot writing an agreement and against a bot's own post with buttons, not against a press through the API with a person's token, nor a session with server admin, nor bypassing the guard.
- **Who may agree: the playbook's approvers (Decision 8).** The playbook names the people who may agree to it; a press of anyone else, or of a bot, is refused.
  The work server gets the plugin with the explicit list of confirmers of Decision 12.
- **Local check stays.** A step runs on the actor's checkout, so every shared `start` still recomputes the digest from the checkout and refuses, naming the file, when it differs from the server's agreement entries.
  A client that has been modified is outside this guarantee, because the server cannot see what a machine runs; the plugin says so on the page.
- The terminal agreement `/playbook agree` is refused for a shared playbook and points to the card in the plan's thread; `aipb playbook ask` of a shared playbook writes no local agreement and sends the record to the plugin instead.
- **Naming of actors (decided 07.12, Decision 2).** Delivery is `aimost inbox put <actor>` and `inbox known <role>`, which take a name known to ai-most, not a Mattermost login (`src/aipb/bridge.py`).
  The actor of an agent step is its ai-most login, the role name; it is the bot in ai-most, and the plugin maps it to the login of the role's bot and checks the account exists.
  The actor of a person's step is her Mattermost login, checked only in Mattermost and not in ai-most; a person's step is asked by a card in the plan's thread that mentions her, not by `inbox put`.
  The local check skips ai-most for a login that is a person on the server and keeps it for a role name.
  A session that has no name known to ai-most does not take part in plan execution; the existing check failure stays.
- **The standing agreement for autorun (owner said yes, 07.12).** It is its own item of stage 2, next to the run agreement and with the same rules.
  On the plugin page of a concept that has an `autorun:` block (`playbook-autorun`) the page shows: the concept's full expanded text, its includes and the files beside it, the bounds (who may start, `by:`; the allowed `values:` with the bound of each placeholder; `limit:`), the result of `check`, and the standing agreement's status: active, withdrawn by an edit, or none.
  Giving and withdrawing are presses on edge cards in the concept's thread, checked by the plugin as above; the command block names the concept, `on` or `off`, and the digest of the concept, its includes and its files.
  The state is the one the CLI verb `/playbook autorun <concept> [off]` writes: `aipb` stays the source of truth, and the plugin gives and withdraws through `aimost api` and the records, with no second store of its own that could disagree.
  The verb stays refused from agent, background and print sessions (`playbook-autorun`, Decision 5).
  The plan page shows "agreed by autorun" on such runs and the start notices.
  The same precondition holds (Decision 3): on the personal local install stage 2 is a conscious risk, real only on a separate chat server or with sandboxed agents.
- **Order of actors:** `check` runs on the server before the card is asked, with the plugin's list of accounts, in addition to the local check against ai-most for the agents.

## Stage 3 — the marks

- The actor of a step is, as decided in Stage 2 (Decision 2), a role name for an agent and a Mattermost login for a person; the plugin keeps the map from role name to the login of its bot.
  The account that is the step's actor marks it; **a person may also mark the steps of the bots she owns** (a Mattermost bot has an owner); a bot never marks a person's step and never another person's bot's step.
  A step that lists several performers (`playbook-group-actor`) accepts any listed account, the first `start` holds the step, in one database transaction instead of a file lock.
- **A person's acts** — the agreement, a Confirm step's `go`, a person's step `done`, a person's `decide` — are accepted only with an edge record of a press by that person on an edge card that names the act (the same check as the agreement, Decision 7), never from a bot's word, a token alone or a bot's own post button.
  The local form exists already: `playbook-person-press` asks a person's step with `aimost confirm --to <person> --thread <plan thread> --json` and counts it only when the record's presser is the step's person; stage 3 moves that check to the server.
  Otherwise the bot that runs a Confirm step could give itself the go.
- `sha` and `sfp` of an event are computed by the server (the agreement now, the step's own fingerprint from its text); the body of a request never carries them.
  The identity is the account Mattermost authenticated.
- The fold (marks per step) is computed by the plugin from the events and the current agreement under the rules of the local code; a change of a rule is a change of the shared vectors first.
- **Vectors.** The rules live as JSON vectors (`tests/vectors/`), run by the Python tests and by the plugin's Go tests, and cover the fold, the parser, the step fingerprint (Python's `json.dumps(sort_keys=True, ensure_ascii=False)` has other separators and escaping than Go's `encoding/json`, so the exact bytes have their own vectors), the digest and the guards.
- **Delivery stays `aimost inbox put`.** When a mark makes the next step ready, the machine that wrote the mark tells that step's actor with `aimost inbox put`, as today.
  The cross-machine case — the actor's session is on another machine — is Decision 6.
- **Offline.** A step of a shared playbook does not start while the server is unreachable (decided 04.12, confirmed 08.12: Decision 5).
  A step that already started and cannot report sends its `done`, `fail` or `stop` when the server is back; if another performer took the step meanwhile, or the agreement ended, the late mark is refused with the reason and the work is reported to the curator.
  `verify` with the server unreachable exits 1.
- **Watching.** The `within:` watch of a shared playbook is run by the plugin only (Decision 6).

## How people and bots use it

One API, two kinds of client: a person from the web part with her session (reading), a bot from `aipb` through `aimost api` with the bot's token.
The same routes, the same rules; a person's act reaches the plugin only as an edge record, which no bot can write.

The person sees:

- The channel header button opens the list of shared playbooks and who waits for whom in the centre, where the channel's posts are; the thread stays free on the right-hand side for the discussion.
  The Playbooks entry of the product menu opens the same list across the whole window.
  One playbook opens on a page in the centre or across the whole window (the README, the steps, the files, the versions and differences, later the marks and the journal as a timeline).
- The page has no buttons that decide: **Agree**, the person's **ok**, **go** of a Confirm step, **yes / no** of a condition are edge cards in the plan's thread, each with a link to the page; a press writes as the presser, on a phone too.
- A slash command `/playbook` with `list` and `show <name>`; the post it opens links to the page.
- The colours of her Mattermost theme, light or dark, and a personal switch to the plugin's own dark theme.

A bot:

- `aipb playbook share` publishes; later `start`, `done`, `fail`, `stop`, `take`, `decide` write the events of its own steps.
- A bot never presses a person's button and never agrees; when its step needs a person, it asks for an edge card in the plan's thread that mentions the person and links to the page.

## Autonomy

A local playbook never talks to the server and works exactly as today.
A shared playbook is opt-in: `share` marks it as shared in its folder, and only then does anything go to the server.

## Decisions

The owner's answers of 07.12.

**Premise (07.12, the owner's words): the plugin is built on the assumption that Mattermost holds only trusted people, whose accounts the owner created.** It does not defend against a hostile Mattermost account.
What it prevents is accident and collision between trusted people and bots; the rules below say so where it matters.
Like Decision 3, none of them protects against a session that holds Mattermost server admin.

1. **Transport: yes.** ai-most gets a narrow command, `aimost api <METHOD> /plugins/<id>/…`: a call of a plugin route as the calling role's bot, the token never leaving the bridge, `aipb` never seeing it.
   ai-most took it: short spec first, the owner reads it, then the code; the pull request number is to follow.
   Stage 1 publication depends on it (`tasks.md` 0.1).
   **Live (07.12):** `aimost api` shipped in ai-most 0.1.36, and `ai-playbooks` is in the owner's `~/.config/aimost/api-plugins` (07.12).
   Stage 1 has no blocker left except the owner's word to start.
2. **Naming of actors.** An agent actor is its ai-most login, the role name (the bot in ai-most).
   A human actor is a Mattermost login, checked only in Mattermost, not in ai-most.
   A session that has no name known to ai-most does not take part in plan execution, and the existing check failure stays.
   The owner asked to think whether sessions without logins should execute a plan at all; decided: they do not.
3. **The admin token, and what the agreement can promise (decided 07.12 on ai-most#124, owner's decisions relayed by the ai-most session).** The earlier finding, verified 07.12 by reading: on this machine any agent session can obtain server admin (docker group, `mmctl --local`, bot tokens under the same uid), so the plugin cannot tell the person's agreement from an agent's by anything an agent can do through the server.
   The owner's decisions:
   1. The goal of #124 is an install with a **separate chat server**, like the work one.
      There forging the owner's "yes" is closed: the proof is a record by an edge account whose key the session does not hold.
      A chat and agents on one machine under one OS user is, by the owner's word, "unsafe a priori, an exception, a conscious risk; agents then run in a sandbox or in docker".
      ai-most documents it honestly and `setup --check` warns.
   2. #124 does **not** close bypassing the guard (a command outside the patterns, such as curl to the API; editing the owner's own marks and files).
      In the threat model that is not protected while the session and the bridge share one OS user; the sandbox project (ai-sandbox) addresses it.
   3. The edge account is recognised by id (`EDGE_ACCOUNT=<login>` in the connection; setup remembers the id).
      Only it is trusted, bot or human (on the work server the edge is a bot with system_admin).
   4. If the chat server is unavailable at a dangerous command, the command is refused (about 5 seconds, with a hint).
   5. The `done` mark of answers (written by the ai-plan plugin on the work server) stays, but the bridge checks it by asking the plugin on the server (`GET /plugins/<id>/…`), through the same `aimost api` this design asks for; its spec is the ai-most session's next item.
      Consequence, stated plainly: on the personal local install the proof of a person's act (an edge record, Decision 7) does **not** hold against an agent session.
      Stage 2 is accepted there as a conscious risk, and is real only on a separate chat server or with agents sandboxed.
      Since Decision 7 the design says the edge record protects against a bot writing a person's act, not against a press through the API with a person's token, nor a session with server admin.
      Stage 1 (read) and stage 3 (marks) are not blocked by it.
4. **One plugin or two (decided 07.12): a separate plugin** next to ai-plan's, with no shared code (option 1 of the owner's answer).
   The reasons are in "Separate plugin or shared" above.
   The skeleton of stage 1 is no longer blocked by this question.
5. **The decisions of 04.12 stand (confirmed 08.12), with one exception.** Digest v2 for every playbook, with one re-agreement of the playbooks agreed under v1; a shared step does not start while the server is unreachable, and a started one reports when it is back; any account of the personal server may agree — replaced the same day by the approvers of the playbook (Decision 8).
   The exception: a playbook that repeats on events — a concept with an `autorun:` block (`playbook-autorun`) — is agreed once by its standing agreement, and the values of each new case inside the bounds do not ask for a new agreement.
   An edit of the concept, its includes or its files still withdraws the standing agreement; v2 asks for the standing agreement once more, like any v1 agreement.
6. **The chat server wakes an actor on another machine and watches `within:` (decided 08.12).** When a mark makes a step ready, the plugin posts into the plan's thread a mention of the step's actor from its own bot; ai-most on the actor's machine turns the mention into an inbox event and wakes the session.
   The `within:` watch of a shared playbook runs in the plugin: the server is always on, a laptop may sleep.
   ai-most answered 08.12 (read from its code, not tried live): a post of another bot reaches a role only when it mentions the role's bot, and then it is an inbox event with the weight `peer`, and the dispatcher wakes the session like any event.
   What this asks of stage 3:
   - every post of the plugin that should wake an actor mentions the actor's bot, also inside a thread the role follows; posts made by webhook or with a `type` are not delivered;
   - the actor's bot is a member of the plan's channel;
   - "your step N" weighs `peer`: a reason to work, not the owner's word, so a dangerous command in that turn still asks for confirmation;
   - after six posts of agents in a row in a thread with no person, ai-most pauses the thread ("waiting for a person"); the plans' channel goes into ai-most's loop-free channels, or a person's press breaks the chain — to decide with the stage 3 code;
   - a closed session wakes only if its role is in ai-most's wake registry with relaunch on.

7. **A person's acts are presses on edge cards, not buttons of the plugin's page (decided 08.12).** The owner chose "the edge card in the thread" over "the button on the plugin's page" after ai-most 0.2.0 moved cards to the edge.
   The agreement, the standing agreement of autorun, a Confirm step's `go`, a person's `ok` and a person's `decide` are each a card of the edge account in the plan's thread, with a link to the page; the plugin only shows, and accepts an act from a bot only with the id of an edge press record that it checks on the server itself (Stage 2).
   Gone with it: the agreement route of the page, the rule "a browser session with its CSRF header only", the task that checked whether a plugin handler can tell a browser session from a token, and the buttons of the page.
   A person on a phone can now agree: the card is pressed in the app.
   What stays, stated plainly: a press through the API with the person's token is not told from a hand by the edge or by the plugin; that is the conscious risk of Decision 3, real on the personal local install and closed on a separate server, where agents hold no tokens of people.

8. **A playbook names its approvers (decided 08.12, the owner: "the people of the playbook's approvers list, just provide for it").** The playbook carries a list of the people who may agree to it; the list is part of the text, so it is part of what is agreed and of the digest, and a change of it is a new version.
   The plugin accepts an agreement only from a press by an account on that list; a person who has a step of his own answers that step and does not agree to the whole playbook unless he is on the list.
   Example: the retire playbook lists the owner; the devops person's press on the agreement card is refused, his press on his own step's card counts.
   The form of the list in the plan text, and what holds when a playbook has none (proposed: the person the name belongs to), are fixed with the code of stage 2 — a placeholder until then.
   The local path follows the same list: `/playbook agree` from a person who is not on it is refused.
9. **Storage: the server's database through the plugin API, behind an interface (spike 1.1, 07.12).** Checked in the source of `github.com/mattermost/mattermost/server/public` v0.6.1 (module `pluginapi`, file `store.go`) and in the version of the local server, Mattermost 12.1.0 (read from the image tag of the maintainer's container; no command was run inside it).
   - A plugin gets the database handle without any configuration of its own: `pluginapi.Client.Store.GetMasterDB()` returns a `*sql.DB` that goes through the plugin driver, which the server serves over the plugin RPC; `DriverName()` says `postgres` or `mysql`.
     The handle has existed since server 5.16, below the `min_server_version` of 10.0.0 that this plugin shares with ai-plan.
   - Only the replica handle is opened by the plugin itself, from `GetUnsanitizedConfig()` (the replica DSN); the plugin never needs the master DSN or the database password, and must not read them.
   - The handle is the server's own database, not a database of the plugin: the plugin's tables share the schema with the server's.
     So every table of this plugin is named with the prefix `aipb_`, the migrations are the plugin's own (a table `aipb_migration` with the applied versions), and a migration never touches a table without the prefix.
   - The plugin key-value store (`KVSet`, `KVGet`, `KVCompareAndSet`, `KVList`) always works and stays the fallback; it has no queries, so listing versions or finding what changed means reading keys by prefix.
     Decision: the production storage is SQL on `GetMasterDB()` with `aipb_` tables; the key-value store is the second implementation of the same interface, written only if a server refuses the handle.
     Stage 1 ships the interface, an in-memory implementation for the tests and a migrations stub; the SQL implementation comes with the publish route (task 1.4).
     Not verified: the handle against a running 12.1.0 server; task 1.4 runs it first against a local server before relying on it.
     The plugin is PostgreSQL-only (the schema uses `BYTEA`); MySQL is out of scope, and `OnActivate` refuses to start with a clear error when `DriverName()` is not `postgres`.

10. **Who owns a playbook name (decided 07.12).** The first account that publishes a name owns it (table `aipb_playbook`, `created_by`).
    Every account stands for one person: a person for herself, a bot for the person in its `OwnerId` in Mattermost.
    A new version of a name comes from any account that stands for the same person as the account that owns the name: the owner, her bots, and, when a bot owns the name, the person who owns that bot and her other bots (decided 07.12: bots of one person may publish to each other's names).
    Another account, and another person's bot, is refused with 403 and a message that names the reason.
    The claim and the check are one step in the store, so two accounts publishing a new name at the same moment get one owner.
    The rule prevents accidents and name collisions between trusted accounts; it is not protection against an attack (see the premise).
11. **Who may read (decided 07.12).** Any account the server authenticated may read every shared playbook, including the copy of a `values.env`; the plugin adds no check of guests or of deactivated accounts, by the premise.
    A file is served as `application/octet-stream` with `nosniff`, so a shared script is never rendered by the browser.

12. **The work server: an explicit list of confirmers (decided 08.12, the owner: "on the work server the list of those who confirm must be set explicitly: for now the owner, the devops people, maybe some developers; only invited people are on the work server too").** The plugin has a setting `Confirmers` (logins, resolved to account ids): a press agrees only when its presser is on the playbook's `Approvers:` list and on `Confirmers` — a bot that writes `Approvers:` can no longer widen the circle.
    An empty `Confirmers` means no extra limit, as on the personal server.
    The work server's `Confirmers` is set by its administrator before the plugin is enabled there, and is the same set as ai-most's confirmers for the roles (`CONFIRMERS` in the connection), so a person allowed by one side is not refused by the other.
    Only invited people have accounts on the work server, which is why a list, not a role system, is enough.

13. **What the plugin is, and who drives a run (decided 09.12, the owner: "Mattermost and this plugin are the environment that provides and regulates the joint work of agents and people"; "most of the work is led by the Mattermost side"; "we cannot let the execution of a plan depend on somebody's laptop").** The plugin is the environment, not a viewer: it holds the rules (who may do what, in which order, within which time, with which proof), the state and the journal of every run, and the clocks.
    Agents and people take part by doing their own step; a participant that drops out (a closed laptop, a dead session, a person who is away) must never stop a run: the plugin notices it, hands the step to another performer listed in `Who:` or brings it to a person.
    The next stage runs a plan entirely in the plugin, with no question to anyone beyond the agreed plan; every run is recorded and can be opened and read later (who did what, when, with which proof, who pressed).
    The plugin owns the clocks: the reminder of an unanswered card, `within:`, the order of the cards of a person's step, the mark "the plan stands" and the call of the next performer run on the server.
    A timer of `aipb` on somebody's machine stays only as a fallback for a person without the plugin; no plan may need it to finish.
    The presses stay cards of the edge, shown inside the page of the run (decided 09.12): the page carries no button that decides (Decision 7 stands), because a press must not be forgeable with a token.
    To order those cards without a laptop the plugin's own bot must be allowed to ask for them; whether the edge accepts the plugin's bot as the requester, and how that fits Decisions 7 and 12 (the requester today is a bot that may publish the playbook), is the first question of the stage 3 spec.

14. **A run is one execution of an agreed plan; a plan has many runs (decided 09.12, the owner: "one plan, many runs").** The agreed plan is the template (Decisions 7 and 8): the agreement is given once, on a version and its digest, and is not given again for each run.
    A run is started by a person on the plan's `Approvers:` list or by an agreed autorun; it takes the values of its own case (which server, which host) and starts with the agreed version it was started on.
    Each run has its own marks, proofs, clocks and journal, kept in the plugin's database; the page of a plan lists its runs and the page of a run reads who did what, when, with which proof and who pressed.
    A new agreed version does not change a run that is under way: it finishes under the version it started on, and the next run uses the new one.
    A plan that is shared while it is still run locally is not run twice: once a plan is shared, its runs are the plugin's (a local copy of the same name stops being a second source of marks).

15. **The plugin's own bot orders the cards (decided 09.12, answer of ai-most from `edgecards.py`; the owner: no role `ai-playbooks` is created).** The plugin bot posts a card request (a post with the property `aimost_card_request` in its direct message with the edge, then `/agent card <id>` within 60 seconds) and needs no ai-most role and no laptop.
    `requester` in the card and in the press record is the plugin bot's id; the edge limits `close` and `redraw` to that bot and checks nothing else about a requester (no allow-list, no variable).
    The edge writes the buttons itself and a press counts only on an unedited edge post; that is the defence against a forged press, not the split between requester and edge.
    **Every card names its addressees (`to`).** The edge enforces `to`: a press by anyone else is refused and recorded nowhere, so a stranger cannot use up a confirm card before the approver.
    The addressees are the playbook's `Approvers:` for an agreement, the step's person for a step; the plugin still checks `Confirmers` (Decision 12) and `Approvers:` on the user id of the press it reads, because the edge does not know them.
    The permitted requesters of Decisions 7 and 12 now include the plugin bot; the local `aipb` timer posts as a role of ai-most and stays the fallback only.

## Known limits

Stage 3a mirrors the local journal to the plugin; the plugin bounds what it holds (a run holds 5000 events, a playbook 200 runs, a request 2 MiB), and the mirror follows these bounds as they are:

- A journal of more than 5000 lines is split into several runs.
  A run that is full answers with how many events it holds, and the next run begins after them; it counts its places from 0 and is a run of its own, with no link to the one before.
  The page of the second run does not know the steps the first one took, so it shows those steps as not started.
- The version of a run is the one the mirror names when the run begins, and for a run that follows a full one it is the version at the moment of the change, not the version of the first run.
- After 200 runs of a playbook the plugin refuses a new run (429, `too-many-runs`); nothing is deleted to make room, so the playbook stops being mirrored and the mirror says so once on standard error.
  The local journal, the marks and every local command go on as before.
- A request that is too big (the mirror budgets 1 MiB with its envelope, the plugin takes 2 MiB, a proxy in front may take less) is halved until it passes; one line that no limit passes is reported and tried again later, not in a loop.

## Open questions

These are the owner's to decide; the design does not assume an answer.
They are ordered by how much they block; each says which stage waits.

1. **Languages.** ai-plan's panel has English and Russian.
   This repository is English only; is the interface English only too, or does it follow the person's Mattermost language?
   Blocks: nothing before the page is polished (stage 1, late).
2. **Retention.** How long are old versions, file copies and journal entries kept, and who may delete a shared playbook?
   Also here: a blob is stored before its version, so a share that fails in between leaves a copy no version names, and nothing limits how often a trusted account may share; cleaning orphan copies and limiting the rate belong to this question.
   Blocks: nothing before the first long-lived shared playbook.
