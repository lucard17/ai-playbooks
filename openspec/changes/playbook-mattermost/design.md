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
| Web part | React from `window`, no bundle step; an App Bar icon, a right-hand panel and a full page; personal settings under "Plugin preferences" (kept by Mattermost as `pp_<plugin id>` preferences) |
| Style | Mattermost's CSS variables (`--center-channel-bg`, `--center-channel-color`, `--button-bg`, `--link-color`, `--away-indicator`) are mixed into the page's own variables (`--bg`, `--panel`, `--line`, `--muted`, `--text`, `--hi`, `--accent`, `--warn`); repainted when the theme changes; a personal switch to its own dark theme |
| Build | `build.sh`: Go tests, then `go build` for two architectures, then a tarball in which every directory has an entry (Mattermost extracts without creating missing directories); **needs Go on the host** |
| Storage | the plugin's key-value store only (secrets, counters) |

### What the playbook plugin reuses, and what is its own

Reused as patterns, rewritten in this repository (no file is copied or imported):

- The layout: `plugin.json`, `server/` in Go, `webapp/main.js` in plain JavaScript on `window.React`, one tarball; the same two architectures and the same `min_server_version`.
- The tarball rule: an entry for every directory.
- The identity rule: the plugin trusts the `Mattermost-User-Id` header and nothing in a request body.
- The button rule: an action URL relative to the plugin, the presser read from the request, and the content of what is pressed read from the plugin's own storage, never from the button.
- The look: the same variable names and the same mix of the Mattermost theme, so a person who opens both plugins sees one family; the App Bar icon, the right-hand panel and the full page; the personal preference for the plugin's own dark theme.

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
What the two plugins may share is what both already use: Mattermost itself (accounts, themes, the App Bar), and the ai-most CLI for posts and buttons.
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
A plugin may use the handle (Decision 5, task 1.1); the storage sits behind an interface so that it can be replaced.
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
v2 replaces v1 for every playbook (decided 04.12 for the earlier design, carried here; open question 2): an agreement of v1 reads as "not agreed", and the person agrees once more, on the first start after the change.
Stage 1 does not need it: it shows copies and agrees nothing.
It needs its own pull request, before stage 2.

## Stage 2 — agree in Mattermost

- The **Agree** button is on the plugin's page only, and the agreement route accepts a request only from the page: a browser session (the session cookie) with the CSRF header of that session.
  A post the plugin makes carries a **link** to the page, not an Agree button.
  Why: a post action can be fired through `POST /api/v4/posts/{id}/actions/{action}` with any token of the person, and the plugin receives only `Mattermost-User-Id`, so it cannot tell a press made through the API from one made by a hand; a button of the plugin's own post would let an agent that holds a person's token forge the agreement.
  The page shows the expanded plan and the README first.
- **On a phone** the plugin web code does not run, so the person opens the page in a mobile browser, where her session and the CSRF header exist; if she cannot, she cannot agree there, and the post says so.
  The agreement is never given from a post button, so a phone does not weaken the rule.
- The agreement is of what the server holds: the person agrees to the copies shown, and the digest of those copies is the agreement digest.
  A change after the agreement (another `share`) is a new version; the old agreement stops counting and the page shows the difference to the agreed version.
- **Who may agree:** only a **person** — an account that is not a bot — in a web or mobile session.
  A personal access token, a bot token and any agent's credential are refused: the plugin looks at the session of the request (the plugin context carries the session id; whether it distinguishes a token session from a browser session is verified in task 2.0a, and stage 2 does not start before the answer is yes).
- The page is not trusted for content: the playbook, the version and the digest are read from the database, never from the request body.
- **Precondition: the agreement is only as safe as the isolation of agent sessions (Decision 3, decided 07.12 on ai-most#124).** The rule "the person's acts only from a browser session" holds only where an agent session cannot get server admin.
  On a **separate chat server** (like the work one) it holds: ai-most trusts only an edge account recognised by id, and the proof of the owner's "yes" is a record by that account, whose key the session does not hold.
  On the **personal local install** (chat in docker on the same machine, one OS user for the chat and all agent sessions) it does **not** hold against an agent session: any session can read the edge tokens (`docker inspect`) or run `mmctl --local` (full server admin, able to mint a session or token of the person), and all role bots' tokens sit under the same uid.
  The owner's word on such an install: unsafe a priori, an exception, a conscious risk; agents then run in a sandbox or in docker.
  Stage 2 is therefore **accepted there as a conscious risk**, and is real only on a separate chat server or with agents sandboxed (project ai-sandbox).
  The design claims no more: the page-route rule protects against bot tokens, personal tokens and API presses by ordinary tokens, not against a session with server admin, and not against bypassing the guard.
  Gate: decided 07.12, no longer pending; the first task of stage 2 still checks the cookie-and-CSRF question (task 2.0a).
- **Who may agree on which server:** any account of the personal server (decided 04.12 for the earlier design, carried; open question 2).
  The work server does not get the plugin before a rule that limits the agreeing accounts (open question 3).
- **Local check stays.** A step runs on the actor's checkout, so every shared `start` still recomputes the digest from the checkout and refuses, naming the file, when it differs from the server's agreement entries.
  A client that has been modified is outside this guarantee, because the server cannot see what a machine runs; the plugin says so on the page.
- The terminal paths of agreement (`/playbook agree`, `aipb playbook ask` through the bridge's button) are refused for a shared playbook and point to the page.
- **Naming of actors (decided 07.12, Decision 2).** Delivery is `aimost inbox put <actor>` and `inbox known <role>`, which take a name known to ai-most, not a Mattermost login (`src/aipb/bridge.py`).
  The actor of an agent step is its ai-most login, the role name; it is the bot in ai-most, and the plugin maps it to the login of the role's bot and checks the account exists.
  The actor of a person's step is her Mattermost login, checked only in Mattermost and not in ai-most; a person's step is delivered by a post from the plugin to her, not by `inbox put`.
  The local check skips ai-most for a login that is a person on the server and keeps it for a role name.
  A session that has no name known to ai-most does not take part in plan execution; the existing check failure stays.
- **The standing agreement for autorun (owner said yes, 07.12).** It is its own item of stage 2, next to the run agreement and with the same rules.
  On the plugin page of a concept that has an `autorun:` block (`playbook-autorun`) the page shows: the concept's full expanded text, its includes and the files beside it, the bounds (who may start, `by:`; the allowed `values:` with the bound of each placeholder; `limit:`), the result of `check`, and the standing agreement's status: active, withdrawn by an edit, or none.
  Two buttons: **Agree** and **Withdraw**.
  They are accepted only on the page route (browser session and its CSRF header), never from a token, a bot or a post button; a post only links to the page.
  The state is the one the CLI verb `/playbook autorun <concept> [off]` writes: `aipb` stays the source of truth, and the plugin gives and withdraws through `aimost api` and the records, with no second store of its own that could disagree.
  The verb stays refused from agent, background and print sessions (`playbook-autorun`, Decision 5); the page does not open another way for them.
  The plan page shows "agreed by autorun" on such runs and the start notices.
  The same precondition holds (Decision 3): on the personal local install stage 2 is a conscious risk, real only on a separate chat server or with sandboxed agents.
- **Order of actors:** `check` runs on the server before the Agree link is offered, with the plugin's list of accounts, in addition to the local check against ai-most for the agents.

## Stage 3 — the marks

- The actor of a step is, as decided in Stage 2 (Decision 2), a role name for an agent and a Mattermost login for a person; the plugin keeps the map from role name to the login of its bot.
  The account that is the step's actor marks it; **a person may also mark the steps of the bots she owns** (a Mattermost bot has an owner); a bot never marks a person's step and never another person's bot's step.
  A step that lists several performers (`playbook-group-actor`) accepts any listed account, the first `start` holds the step, in one database transaction instead of a file lock.
- **A person's acts** — the agreement, a Confirm step's `go`, a person's step `done`, a person's `decide` — are accepted only from a non-bot account in a browser session on the page (the same rule as the agreement), never from a bot, a token or a post button.
  Otherwise the bot that runs a Confirm step could give itself the go.
- `sha` and `sfp` of an event are computed by the server (the agreement now, the step's own fingerprint from its text); the body of a request never carries them.
  The identity is the account Mattermost authenticated.
- The fold (marks per step) is computed by the plugin from the events and the current agreement under the rules of the local code; a change of a rule is a change of the shared vectors first.
- **Vectors.** The rules live as JSON vectors (`tests/vectors/`), run by the Python tests and by the plugin's Go tests, and cover the fold, the parser, the step fingerprint (Python's `json.dumps(sort_keys=True, ensure_ascii=False)` has other separators and escaping than Go's `encoding/json`, so the exact bytes have their own vectors), the digest and the guards.
- **Delivery stays `aimost inbox put`.** When a mark makes the next step ready, the machine that wrote the mark tells that step's actor with `aimost inbox put`, as today.
  The cross-machine case — the actor's session is on another machine — is open question 1.
- **Offline.** A step of a shared playbook does not start while the server is unreachable (decided 04.12, carried; open question 2).
  A step that already started and cannot report sends its `done`, `fail` or `stop` when the server is back; if another performer took the step meanwhile, or the agreement ended, the late mark is refused with the reason and the work is reported to the curator.
  `verify` with the server unreachable exits 1.
- **Watching.** The `within:` watch of a shared playbook is run by one side only; which one is open question 1.

## How people and bots use it

One API, two kinds of client: a person from the web part with her session, a bot from `aipb` through `aimost api` with the bot's token.
The same routes, the same rules; only the person's acts are closed to bots.

The person sees:

- An App Bar icon opens the right-hand panel (the list of shared playbooks and who waits for whom) and a full page (one playbook: the README, the steps, the files, the versions and differences, later the marks and the journal as a timeline).
- Buttons on the page: **Agree**, the person's **ok**, **go** of a Confirm step, **yes / no** of a condition, **stop**; a press writes as the presser.
  A post the plugin makes carries a link to the page; on a phone the person opens the page in a browser.
- A slash command `/playbook` with `list` and `show <name>`; the post it opens links to the page.
- The colours of her Mattermost theme, light or dark, and a personal switch to the plugin's own dark theme.

A bot:

- `aipb playbook share` publishes; later `start`, `done`, `fail`, `stop`, `take`, `decide` write the events of its own steps.
- A bot never presses a person's button and never agrees; when its step needs a person, the plugin asks the person with a post that links to the page.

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
      Consequence, stated plainly: on the personal local install the rule "the person's acts only from a browser session" does **not** hold against an agent session.
      Stage 2 is accepted there as a conscious risk, and is real only on a separate chat server or with agents sandboxed.
      The agreement-on-page rule stays; the design says it protects against tokens and API presses, not against a session with server admin.
      Stage 1 (read) and stage 3 (marks) are not blocked by it.
4. **One plugin or two (decided 07.12): a separate plugin** next to ai-plan's, with no shared code (option 1 of the owner's answer).
   The reasons are in "Separate plugin or shared" above.
   The skeleton of stage 1 is no longer blocked by this question.
5. **Storage: the server's database through the plugin API, behind an interface (spike 1.1, 07.12).** Checked in the source of `github.com/mattermost/mattermost/server/public` v0.6.1 (module `pluginapi`, file `store.go`) and in the version of the local server, Mattermost 12.1.0 (read from the image tag of the maintainer's container; no command was run inside it).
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

6. **Who owns a playbook name (decided 07.12).** The first account that publishes a name owns it (table `aipb_playbook`, `created_by`).
   Every account stands for one person: a person for herself, a bot for the person in its `OwnerId` in Mattermost.
   A new version of a name comes from any account that stands for the same person as the account that owns the name: the owner, her bots, and, when a bot owns the name, the person who owns that bot and her other bots (decided 07.12: bots of one person may publish to each other's names).
   Another account, and another person's bot, is refused with 403 and a message that names the reason.
   The claim and the check are one step in the store, so two accounts publishing a new name at the same moment get one owner.
   The rule prevents accidents and name collisions between trusted accounts; it is not protection against an attack (see the premise).
7. **Who may read (decided 07.12).** Any account the server authenticated may read every shared playbook, including the copy of a `values.env`; the plugin adds no check of guests or of deactivated accounts, by the premise.
   A file is served as `application/octet-stream` with `nosniff`, so a shared script is never rendered by the browser.

## Open questions

These are the owner's to decide; the design does not assume an answer.
They are ordered by how much they block; each says which stage waits.

1. **Who wakes an actor on another machine, and from whose bot.** Delivery stays `aimost inbox put`, which reaches the sessions of one machine; when a mark made on machine A makes ready a step whose actor lives on machine B, who tells the actor — a post of the plugin's own bot, or of the `ai-playbooks` role of ai-most, that ai-most on B turns into an inbox event — and from which bot do the buttons and notices come?
   And who runs the `within:` watch of a shared playbook?
   Blocks: stage 3.
2. **Carried decisions of 04.12 (earlier design).** Do they stand for this design: digest v2 for every playbook, with one re-agreement of the playbooks agreed under v1; a shared step does not start while the server is unreachable; any account of the personal server may agree?
   Blocks: stage 2 (digest v2, who agrees); stage 3 (offline).
3. **The work server.** Which accounts may agree there (the playbook names them, the plugin settings name them, or the Mattermost team)?
   Blocks: phase "work server" only.
4. **Languages.** ai-plan's panel has English and Russian.
   This repository is English only; is the interface English only too, or does it follow the person's Mattermost language?
   Blocks: nothing before the page is polished (stage 1, late).
5. **Retention.** How long are old versions, file copies and journal entries kept, and who may delete a shared playbook?
   Also here: a blob is stored before its version, so a share that fails in between leaves a copy no version names, and nothing limits how often a trusted account may share; cleaning orphan copies and limiting the rate belong to this question.
   Blocks: nothing before the first long-lived shared playbook.
