# Design — role-without-bot (plugin side)

## Context

`aimost api` calls a plugin route as the bot of the calling role, so a role with no bot of its own is refused before the network.
The ai-most change `role-without-bot` closes that gap for reading: a role without a bot calls `GET` of an allowed plugin through the connection's gateway bot with a signed role assertion (`X-Aimost-Role`, `X-Aimost-Ts`, `X-Aimost-Sig`), the owner's read rules live in `<config>/api-read`, and the bridge audits every gateway call.
The shared contract is copied word for word in the proposal.

Today every read route of the plugin answers any account known to the server, and the pages and the bots' own commands rely on that.
The assertion therefore does not change ordinary reads: it answers for the role on its two routes, and a call that carries the assertion and is not accepted there is refused (D2).

## Decisions

### D1. Two settings name the gateway
`GatewayAccount` holds the login of the gateway bot account on the server (one leading `@` and the spaces around it are trimmed, as for `EdgeAccount`), and `GatewayKey` holds the installation key.
ai-most names the gateway role in its connection key `API_GATEWAY`; the bot account is that role's bot in the connection, and its login on the server is what `GatewayAccount` takes (a login like `<prefix>-<role>`, or the role name when the bot is shared), not the role name itself.
The assertion is accepted only when the caller's account is the account of exactly that login and `GatewayKey` is not empty; the account is resolved to its account id and compared, as `EdgeAccount` is compared.
An empty `GatewayAccount` or `GatewayKey` accepts no assertion: a call that carries `X-Aimost-Role` on one of the two routes then answers `403` (D2), so a half-configured gateway fails closed.
`GatewayKey` is a secret setting (`"secret": true` in the schema): it is read in the assertion check only and appears in no answer, page, error text or log line.

### D2. The check, as the shared contract states it
The request carries one `X-Aimost-Role` (a non-empty role name, no white space), one `X-Aimost-Ts` (unix seconds) and one `X-Aimost-Sig` (lower-case hex).
The plugin builds the signed string `METHOD + "\n" + PATH + "\n" + ROLE + "\n" + TS + "\n" + sha256hex(body)` and compares the HMAC-SHA256 of `GatewayKey` over it with the signature in constant time.
`PATH` is the request path with its query as the bridge sent it: Mattermost forwards a request to the plugin without the `/plugins/ai-playbooks` prefix, so the plugin builds the path back as `/plugins/ai-playbooks` plus the forwarded path, plus the raw query after a question mark when there is one.
The forwarded path and the raw query are taken as received, not re-encoded.
A `GET` request has no body; `sha256hex("")` is taken for it.
`TS` must be within 60 seconds of the plugin's clock, in the past or in the future.
An accepted triple of role, time and signature is remembered until its `TS` is more than 60 seconds behind the clock (entries past that are dropped: the time check refuses them anyway), so a replay is refused for the whole life of the signature, a `TS` taken ahead of the clock included; the set is in memory, per process, and a restart forgets it, which the window bounds.
A call that carries `X-Aimost-Role` with a missing or wrong signature, a missing, repeated or malformed assertion header, another account, an unset key or account, a time outside the window or a replay is not a role call (the contract): on a route that accepts the assertion it answers `403` with `{"error": "the role assertion was not accepted"}`, and the log line (D6) names the decision.
A call without `X-Aimost-Role` is an ordinary call of its account, unchanged.

### D3. Which routes the assertion opens, and the `403`
Only `GET /api/v1/runs` and `GET /api/v1/runs/{run}` accept the assertion (the contract).
On any other route the assertion is not read: the call is an ordinary call of its account (the gateway bot account, when the bridge makes it), and the route answers as it does to any account — `GET /api/v1/health` and also the routes that carry runs (`GET /api/v1/playbooks/{name}/runs`, `GET /api/v1/grants/{id}`, `GET /api/v1/permissions/{id}`, `GET /api/v1/mandate`) are not role-scoped; the owner's rules in `<config>/api-read` decide which of them a role without a bot may call at all, and the owner lists only the routes whose ordinary answer is meant for the role.
Any request with a method other than `GET` that carries `X-Aimost-Role` answers `403`, whatever the account and the signature; the check runs first in `ServeHTTP`, before the `401` gate of a missing account and before the webhook exception (the contract's rule).
On the two routes a header-carrying call is checked before the `401` gate too: without an authenticated account it answers `403` (the account check fails), so a call that carries `X-Aimost-Role` never gets the `401`; a header-carrying call elsewhere is an ordinary call and meets the `401` gate as today.
The `?waits=me` form of the list asks what waits for an account; with an accepted assertion it answers `400` and returns nothing of the gateway bot's waiting.
The list with an asserted role keeps its shape and its query parameters: `playbook`, `status`, `started_by`, `awaited`, `since`, `until`, `sort`, `order`, `counts`, `limit` and `offset` work over the role's runs as they do over all runs.

### D4. A role is a party to a run by the run's agreed text and its origin
The role is a name of the bridge, and a plan names a role by that same name: in a step's `who:`, in `Curator:`, and in an `autorun:` block's `by:`; `who:` and `Curator:` are part of the skeleton, so no value of a run changes them.
A name or login matches the role when, after one leading `@` and the surrounding spaces are trimmed, it is the role, or it is the login of the role's bot as the authority resolves the role for the playbook's owner (the owner's single active bot `<prefix>-<role>`; a playbook from git resolves no role to a bot, so only the role's own name matches there).
On a playbook from git, therefore, a role's bot login (such as the grant's role, `requested_by` or the login of the starter `<prefix>-<role>`) matches nothing: there the role is a party only through its own name in the plan.
A role is a party to a run when the run's plan (the version the run is on now, read as the run detail reads it) names the role in a step's `who:` or in `Curator:`, or the run began under a standing agreement (`standing_id` not 0) and the version's `autorun:` `by:` names the role, or the run began under a grant (`grant_id` not 0) whose role matches, or the run's requester (`requested_by`) matches, or the login of the run's starter account matches.
A re-agreement moves the run to another version: a version that drops the role from `who:`, `Curator:` or the standing's `by:` ends the party those names gave; the grant, the requester and the starter do not change with a version, so what they give still holds.
On `GET /api/v1/runs` the answer holds only the runs the role is a party to, with the other query parameters applying to that set.
On `GET /api/v1/runs/{run}` a run the role is no party to answers `404 {"error": "not found"}`, the same as a run that does not exist.
A read that the party rule needs and that fails answers as the route answers today (`500 storage error`), never a wider view.

### D5. No write by an assertion
The assertion opens no write: the only method accepted is `GET`, and every other method with the header answers `403` (D3).
Marks, run requests and cancels stay with accounts and a person's press; stage 2 — a role as an actor, with the real actor and the carrier bot in the [journal](../../../docs/glossary.md#journal) — is its own change.

### D6. One audit line per asserted call
For every call that carried `X-Aimost-Role`, whatever the answer, the plugin writes one line to its log: `gateway: role <role> <object> <decision>` — the role claimed (the header's value made safe as one token—spaces and non-printable characters percent-escaped and clipped—`-` when empty or repeated), the object (`runs` for the list, `run <id>` for a detail, else the method and the escaped plugin-side path without its query, such as `POST /api/v1/runs/run-…/marks` or `GET /api/v1/health`) and one decision word, the first that applies: `method not get` (a method other than `GET`; `403`); on the two accepting routes — `no account` (no authenticated caller; `403`), `no key` (no `GatewayKey` or `GatewayAccount`; `403`), `another account` (`403`), `bad header` (a missing, repeated or malformed assertion header; `403`), `bad signature` (`403`), `stale time` (`403`), `replay` (`403`), then for an accepted assertion `waits=me` (the refused list form; `400`), `not-a-party` (`404`), `allowed` (`200`), or the outcome of the handler: `bad request` (`400`), `storage error` (`500`), `bad gateway` (`502`), `failed` (any other); on any other route — `no account` (the `401` gate) or `other route` (the ordinary answer; no assertion is read there).
The line holds no query, key, token, signature or body; the bridge keeps its own audit line in `<state>/api-gateway.jsonl`.

### D7. Secrets stay hidden as for every viewer, and a role has no action
The asserted run detail is built by the same path as the page and the ordinary route: declared secret values are `(secret)` in the values, every text of a step (`say`, `do`, `ensure`, `else` and `require`, which today is passed unmasked and is masked as part of this change), the journal events and the timeline, and they do not leak through `current_what` or `current_say`.
The detail for an asserted role carries `may_cancel` and `may_ping` false, and the list carries `may_cancel` false: the role orders and presses nothing (D5).
The assertion adds no view and removes none.

## Alternatives

- New routes under `/api/v1/role/…`: the contract chose the ordinary routes with the assertion headers, so the owner's read rules name the plugin's own paths and the bridge needs no route map of its own.
- A failed assertion left as an ordinary call of the account: the ordinary reads of the plugin are open to any account, so a misconfigured key or account, a replay or a stale clock would turn into a wide read; the shared contract answers `403` on a route that accepts the assertion, and the plugin does so.
- Narrowing the ordinary reads to the runs a party may see: it would break the pages (any person reads every run) and the bots' own commands (`aipb playbook cancel`, `aipb playbook show`); the assertion narrows its own call only.
- Deciding the party by resolving plan names to accounts: a role without a bot resolves to no account at all; the party rule compares the names, and looks up only the role's bot.
- Keeping the accepted triples on disk: a restart inside the 60-second window could replay one signature; the window is small, the audit line records the call, and memory keeps the check simple.

## Risks

- `PATH` reconstruction: a server or proxy that re-encodes the path or the query of a forwarded request would break a valid signature; the tests pin the formula over the fake server, and a live check with the ai-most gateway is needed at rollout.
- `GatewayAccount` set to a role name instead of the bot's login, or a key that differs from ai-most's: the assertion is not accepted and the call answers `403`; the plugin's log line says which check failed.
- The 60-second window assumes that the chat server's clock and the owner's machine stay within it; a larger skew is a time-sync problem, not a reason to widen the window.
- The accepted-triple set is per process: a multi-node plugin keeps one per node (the bridge is one machine, so one node serves its calls).
- Other routes are not role-scoped: a route the owner allows in `api-read` beyond the two runs routes (`permissions/{id}`, `grants/{id}`, `playbooks/{name}/runs`, `mandate`) answers as it does to any account, its whole content included; the owner's read rules are the gate for those routes.
- A name or login in the plan or the run that equals the role, or equals the login of the role's bot, makes the role a party: names are free text (a plan's `who:`), and a person's login equal to a role's name matches that role's clause for the requester and the starter.
- A re-agreement can end a role's party (D4): a new version that renames `who:`, `Curator:` or the standing's `by:` changes who reads the run, along with who acts in it.
