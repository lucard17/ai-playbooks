# Change: a role without a bot reads the runs it is a party to

## Why

A role of ai-most that has no bot of its own on a connection cannot read a plugin's data: `aimost api` calls a route as the role's bot, and the role has none, so `aipb playbook show <run-id>` and the runs list stay closed to it, and its only way to see a case is to ask another role in chat.
Reading is not acting: what a role may read is set by the owner of the install and by the object's own rules, and it needs no bot account of the role's own.

The ai-most side of the same proposal (its change `role-without-bot`) makes `aimost api GET` of a role without a bot go through the connection's gateway bot with a signed role assertion.
This change is the plugin's half of the shared contract: the plugin accepts the assertion on its two read routes of [runs](../../../docs/glossary.md#run), checks that the role is a party to the [run](../../../docs/glossary.md#run), refuses a call it does not accept and keeps secret values hidden.

## What changes

- The plugin accepts the role assertion of the shared contract below on `GET /api/v1/runs` and `GET /api/v1/runs/{run}`: the gateway bot account comes from the new setting `GatewayAccount` (the login of the bot that ai-most's `API_GATEWAY` names), and the installation key comes from the new setting `GatewayKey` (design, D1 and D2).
- An accepted call is answered for the role: the list holds only the runs the role is a party to, with the filters and pages working on that set; a run the role is not a party to answers `404` as if it did not exist; the run detail is the one any viewer reads, secrets masked, with `may_cancel` and `may_ping` false; the list carries `may_cancel` false (design, D3 and D4).
- A call carrying `X-Aimost-Role` that is not accepted on one of the two routes answers `403` (a wrong signature, an unset key or account, another account, a stale time or a replay); a call without the header is an ordinary call of its account as today; any method other than `GET` that carries `X-Aimost-Role` answers `403` before the account check; no write route accepts the assertion (design, D2, D3 and D5).
- On any other route the assertion opens nothing: the route answers as it does to any account, and the owner's read rules in `<config>/api-read` are the gate for which routes a role without a bot may call (design, D3).
- The plugin writes one log line for every call that carried `X-Aimost-Role`: the role claimed, the object (the list or the run id, else the method and the path without its query) and the decision (design, D6).
- The local tool does not change: `aipb playbook show <run-id>` already asks `aimost api GET /plugins/ai-playbooks/api/v1/runs/<id>` and the link lookup asks `GET /api/v1/health`; a role reads the list itself through `aimost api`.

## The role assertion — shared contract

This block is kept word for word in the ai-playbooks change `role-without-bot`.

A gateway call to a plugin carries the connection's gateway *bot* token and three headers:

| Header | Value |
| --- | --- |
| `X-Aimost-Role` | the role the *bridge* verified for the calling session |
| `X-Aimost-Ts` | unix time in seconds |
| `X-Aimost-Sig` | hex HMAC-SHA256 with the installation key over the string below |

The signed string is `METHOD`, `PATH`, `ROLE`, `TS` and the hex SHA-256 of the body joined by a newline: `METHOD + "\n" + PATH + "\n" + ROLE + "\n" + TS + "\n" + sha256hex(body)`.
`PATH` is the request path with its query as sent; `body` is the request body, empty for `GET`.

A plugin accepts the assertion only when all of these hold:
- the request carries the token of the gateway *bot* account named in the plugin's settings, not a role's *bot*;
- the plugin has the installation key set and the signature matches;
- `TS` is within 60 seconds of the plugin's clock, and no earlier call with the same `ROLE`, `TS` and `SIG` was accepted;
- the method is `GET`.

A call with a missing or wrong signature, or from another account, is not a role call: the headers grant nothing.
On a route that accepts the assertion such a call MUST answer 403; on any other route it is an ordinary call of that account.
A plugin MUST answer 403 to any other method that carries `X-Aimost-Role`.
The assertion names the role and nothing else: which objects a route shows to a role is the plugin's own rule, and an object the role is not a party to MUST answer 404, as if it did not exist.
Routes that accept the assertion in ai-playbooks: `GET /api/v1/runs` and `GET /api/v1/runs/{run}` (the role's own runs and a run the role is a party to).

Both sides keep one audit line per asserted call: the *bridge* in its gateway audit log (time, role, session id, connection, method, path, status or refusal), the plugin in its own log (role, object, decision).

## Out of scope

- Writing by a role without a bot: marks, run requests, and the journal fields naming the real actor and the carrier bot are stage 2, in its own change.
- A bot for the role, and the relay and the mediator for asking the owner in chat (`ASK_MIRROR_VIA`, `ASK_RELAY_ROLE_<role>`).
- Rights of the owner or of another role: the gateway bot inherits none of them.
- The bridge side — the gateway bot, the read rules in `<config>/api-read`, the identity check and the audit log — belongs to ai-most's change `role-without-bot`.
- The plugin's notices, cards and their addressees stay as they are; reads other than the two routes (playbooks and versions, `GET /api/v1/playbooks/{name}/runs`, the runs of a grant or a standing agreement, the mandate answer) stay as for any account.

## Impact

- Affected specs: `playbook` — ADDED: the assertion on the two read routes, the party rule, the two settings, the audit line.
- Code: `mattermost-plugin/server/` — new `gateway.go` (the assertion check, the replay window, the party rule); `api.go` and `plugin.go` (the route wiring and the `403` checks); `runs_api.go` (the asserted list and run detail, the masked `require`); `agree.go` (the two settings); `plugin.json` (the settings schema, `GatewayKey` as a secret setting).
- Tests: new `mattermost-plugin/server/gateway_test.go`; `runs_test.go` for the masked detail and the action fields; mutants in `tools/go-mutations-plugin.json`.
  No Python, PostgreSQL or JavaScript change.
- Docs: a decision in `docs/decisions.md` with the code; a line in `docs/guide.md` "Limits of the environment" (a role without a bot reads through the gateway where the owner's read rule allows it); `docs/glossary.md` if a term is added.
- Deployment: the owner sets `GatewayAccount` to the login of the gateway bot (the bot of the role named by ai-most's connection key `API_GATEWAY` — a login like `<prefix>-<role>`, not the role name itself) and `GatewayKey` to the value of `API_GATEWAY_KEY` (a secret setting), keeps `ai-playbooks` in ai-most's `<config>/api-plugins`, and writes the role's read rules in `<config>/api-read`; no migration.
