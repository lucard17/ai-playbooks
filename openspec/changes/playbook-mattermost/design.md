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

**Proposal: one new call in ai-most, `aimost api <METHOD> <path> [--data -]`** — an authenticated request to `/plugins/<id>/api/<path>` as the bot of the calling role (the role is found as `aimost post` finds it), the body on standard input, the answer on standard output, the HTTP status as the exit code class.
In `bridge.py` it is one function — the same way as every other call and as every gap ai-most has not closed yet.
The token never reaches `aipb`, and the canon requirement stays true.
Without this call (an older ai-most), the shared mode is unavailable, `check` says so in one line, and every local feature works as before.

What is sent:

- `share`: one request with the expanded plan text, the structure, and every agreed file (its key, path, executable bit, sha256 and bytes, base64), at most the existing limits of 200 files and 5 MB per folder.
- Later, stage 3: one small request per mark.

The person reaches the same routes from the web part with her own session; the bot and the person are told apart by the server, not by the route.

This needs a change in the ai-most repository (a small command and its spec).
It is the owner's decision whether ai-most may grow it (open question 1); the design does not assume the answer.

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
Whether the verbatim text is enough for stage 1 is open question 2.

### Storage

The plugin's key-value store has no queries, and ai-plan uses it only for small values.
The proposal is the plugin's own tables in the server's database through the plugin API's database handle (`Store.GetMasterDB()` of the plugin API client), with the plugin's own migrations: SQL for "what waits for whom" and "the history of one playbook" without another host.
Whether a plugin may use the handle on the maintainer's server is the first thing task 1.1 verifies; the storage sits behind an interface so that it can be replaced.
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
v2 replaces v1 for every playbook (decided 04.12 for the earlier design, carried here; open question 8): an agreement of v1 reads as "not agreed", and the person agrees again.
It needs its own pull request, before stage 1.

## Stage 2 — agree in Mattermost

- The **Agree** button is on the page and on a post the plugin makes (a phone does not run plugin web code, so the post carries the same button).
  It shows the expanded plan and the README first.
- The agreement is of what the server holds: the person agrees to the copies shown, and the digest of those copies is the agreement digest.
  A change after the agreement (another `share`) is a new version; the old agreement stops counting and the page shows the difference to the agreed version.
- **Who may agree:** only a **person** — an account that is not a bot — in a web or mobile session.
  A personal access token, a bot token and any agent's credential are refused: the plugin looks at the session of the request (the plugin context carries the session id; whether it distinguishes a token session from a browser session is verified in task 2.1).
- The button is not trusted: the post must be the plugin's own, and the playbook, version and digest are read from the database by the post's id, never from the button's context; otherwise a bot could post its own button with a forged context and a person would press it.
- **Who may agree on which server:** any account of the personal server (decided 04.12 for the earlier design, carried; open question 8).
  The work server does not get the plugin before a rule that limits the agreeing accounts (open question 7).
- **Local check stays.** A step runs on the actor's checkout, so every shared `start` still recomputes the digest from the checkout and refuses, naming the file, when it differs from the server's agreement entries.
  A client that has been modified is outside this guarantee, because the server cannot see what a machine runs; the plugin says so on the page.
- The terminal paths of agreement (`/playbook agree`, `aipb playbook ask` through the bridge's button) are refused for a shared playbook and point to the page.
- **Order of actors:** `check` runs on the server before the Agree button is offered, with the plugin's list of accounts, in addition to the local check against ai-most.
  An actor that ai-most does not know fails the local `check` as today; an actor that is not a Mattermost account fails the server check.

## Stage 3 — the marks

- The actor of a step is a Mattermost **username** (`alice`, `alice-builder`); there is no mapping table.
  The account that is the step's actor marks it; **a person may also mark the steps of the bots she owns** (a Mattermost bot has an owner); a bot never marks a person's step and never another person's bot's step.
  A step that lists several performers (`playbook-group-actor`) accepts any listed account, the first `start` holds the step, in one database transaction instead of a file lock.
- **A person's acts** — the agreement, a Confirm step's `go`, a person's step `done`, a person's `decide` — are accepted only from a non-bot account in a web or mobile session or from the plugin's own button, never from a bot or a token.
  Otherwise the bot that runs a Confirm step could give itself the go.
- `sha` and `sfp` of an event are computed by the server (the agreement now, the step's own fingerprint from its text); the body of a request never carries them.
  The identity is the account Mattermost authenticated.
- The fold (marks per step) is computed by the plugin from the events and the current agreement under the rules of the local code; a change of a rule is a change of the shared vectors first.
- **Vectors.** The rules live as JSON vectors (`tests/vectors/`), run by the Python tests and by the plugin's Go tests, and cover the fold, the parser, the step fingerprint (Python's `json.dumps(sort_keys=True, ensure_ascii=False)` has other separators and escaping than Go's `encoding/json`, so the exact bytes have their own vectors), the digest and the guards.
- **Delivery stays `aimost inbox put`.** When a mark makes the next step ready, the machine that wrote the mark tells that step's actor with `aimost inbox put`, as today.
  The cross-machine case — the actor's session is on another machine — is open question 4.
- **Offline.** A step of a shared playbook does not start while the server is unreachable (decided 04.12, carried; open question 8).
  A step that already started and cannot report sends its `done`, `fail` or `stop` when the server is back; if another performer took the step meanwhile, the late mark is refused and the work is reported to the curator.
  `verify` with the server unreachable exits 1.
- **Watching.** The `within:` watch of a shared playbook is run by one side only; which one is open question 4.

## How people and bots use it

One API, two kinds of client: a person from the web part with her session, a bot from `aipb` through `aimost api` with the bot's token.
The same routes, the same rules; only the person's acts are closed to bots.

The person sees:

- An App Bar icon opens the right-hand panel (the list of shared playbooks and who waits for whom) and a full page (one playbook: the README, the steps, the files, the versions and differences, later the marks and the journal as a timeline).
- Buttons on the page and on the post the plugin makes: **Agree**, the person's **ok**, **go** of a Confirm step, **yes / no** of a condition, **stop**; a press writes as the presser.
- A slash command `/playbook` with `list` and `show <name>`; the buttons are on the post it opens.
- The colours of her Mattermost theme, light or dark, and a personal switch to the plugin's own dark theme.

A bot:

- `aipb playbook share` publishes; later `start`, `done`, `fail`, `stop`, `take`, `decide` write the events of its own steps.
- A bot never presses a person's button and never agrees; when its step needs a person, the plugin asks the person.

## Autonomy

A local playbook never talks to the server and works exactly as today.
A shared playbook is opt-in: `share` marks it as shared in its folder, and only then does anything go to the server.

## Open questions

These are the owner's to decide; the design does not assume an answer.

1. **Transport.** May ai-most get one new command, `aimost api <METHOD> <path>` (an authenticated call to a plugin route as the calling role's bot, the token staying in ai-most)?
   It is the only way found that keeps `aipb` dependent on `aimost` alone and keeps the canon requirement; without it the copies could only travel as attachments of a post (which cannot give an answer back to a mark that is refused).
2. **Stage 1 display.** Is the expanded plan text shown as it is, with the steps set off, enough for "the whole plan is readable" in stage 1, or must the steps already come from the server's own parse (a port of the parser) in stage 1?
3. **One plugin or two.** The design proposes a separate plugin next to ai-plan, sharing no code; confirm, or say what should be shared and how.
4. **Who tells another machine, and who watches.** Delivery stays `aimost inbox put`, which reaches the sessions of one machine; when a mark made on machine A makes ready a step whose actor lives on machine B, who tells the actor — a post from the plugin's side that ai-most on B turns into an inbox event, or something else?
   And who runs the `within:` watch of a shared playbook?
5. **The plugin's own bot.** Do the notices and the buttons on posts come from a bot account of the plugin, or from the `ai-playbooks` role of ai-most?
6. **Languages.** ai-plan's panel has English and Russian.
   This repository is English only; is the interface English only too, or does it follow the person's Mattermost language?
7. **The work server.** Which accounts may agree there (the playbook names them, the plugin settings name them, or the Mattermost team)?
   Phase "work server" does not start before this is answered.
8. **Carried decisions of 04.12 (earlier design).** Do they stand for this design: digest v2 for every playbook with nothing to re-agree; a shared step does not start while the server is unreachable; any account of the personal server may agree?
9. **Retention.** How long are old versions, file copies and journal entries kept, and who may delete a shared playbook?
