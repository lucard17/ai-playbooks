# Tasks — role-without-bot (plugin side)

The ai-most side is its own change `role-without-bot`; the shared contract is copied word for word in the proposal.
No Python, PostgreSQL, JavaScript or migration work: the local tool already asks `GET /api/v1/runs/{run}` through `aimost api`, and the runs list route is for the role's own reads.

## 1. Red tests first
- [ ] 1.1 `mattermost-plugin/server/gateway_test.go`: a signed request builder over the fake server (the string over `METHOD`, the `/plugins/ai-playbooks` path with its raw query, the role, the time and the hex SHA-256 of the body; HMAC with the key), and the asserted read of a run and of the list.
- [ ] 1.2 the party table: `who:`, `Curator:`, the standing agreement's `by:`, the grant's role (a bot login `<prefix>-ops`), the requester, the starter, a role named nowhere, a playbook from git where only the role's own name matches; a re-agreement that drops the role from `who:` (the requester still holds).
- [ ] 1.3 the refusals and the audit: a bad signature, an old time, a bad header, no key, another account, a replay (also with a timestamp ahead of the clock) — each `403` on the two routes with the error `the role assertion was not accepted`; a call without the header is an ordinary read; a non-GET method with the header answers `403` (also with no account); a GET on the two routes without an account answers `403` and elsewhere `401`, both logging `no account`; `waits=me` with the assertion `400`; another route (`health`, `playbooks/{name}/runs`) answers as for any account; one log line per call carrying the header, none holding a query, key, token or signature.
Verify: `mattermost-plugin/build.sh` — the new tests red on today's code.

## 2. Settings and the assertion check
- [ ] 2.1 `plugin.json` and the settings struct: `GatewayAccount` (the login of the gateway bot) and `GatewayKey` (the installation key, `"secret": true`, read in the check only, never printed).
- [ ] 2.2 `gateway.go`: the caller's account against `GatewayAccount`, the signed string with the rebuilt path and query, the HMAC compare in constant time, the 60-second window, the accepted-triple set kept until the timestamp is 60 seconds in the past, the `403` of an unaccepted assertion on the two routes, the log line.
- [ ] 2.3 `plugin.go` (`ServeHTTP`): `403` for any non-GET request carrying `X-Aimost-Role` before the `401` gate and the webhook exception; on the two routes the header-carrying call is checked before the `401` gate too (no account → `403`); the log line for every call carrying the header (the ordered decisions of D6).
Verify: `mattermost-plugin/build.sh` and `docker run --rm -v "$PWD/mattermost-plugin:/src" -w /src/server golang:<pinned> go test -run Gateway ./...`, green after.

## 3. The party rule
- [ ] 3.1 `gateway.go`: the party rule by name — a step's `who:` and `Curator:` of the run's plan (no values), the standing's `by:`, the grant's role, the requester, the starter's login; the match against the role or the role's bot login as the authority resolves the role for the playbook's owner (a git playbook resolves no role to a bot, so only the role's own name matches); a read that fails answers `500`, never a wider view.
- [ ] 3.2 party names trimmed as `performerNames` trims them.
Verify: `mattermost-plugin/build.sh`, green.

## 4. The two routes, the detail and the audit
- [ ] 4.1 `runs_api.go`: `allRuns` and `oneRun` with an asserted role — the list only of party runs with its query parameters over that set, `may_cancel` false; the detail with `may_cancel` and `may_ping` false, secrets masked as before; not a party `404 {"error": "not found"}`; `waits=me` `400`.
- [ ] 4.2 `runs_api.go`: `require` masked by the secret hider like the other step texts (it is passed unmasked today); one log line per call carrying `X-Aimost-Role` (role, object, decision), none holding the key, token, signature, body or query.
Verify: `mattermost-plugin/build.sh`, green.

## 5. Mutants and documents
- [ ] 5.1 `tools/go-mutations-plugin.json`: one mutant per check (the account compare, the unset key, the signature compare, the window, the replay set, the `403` of an unaccepted assertion, the `who:` / `Curator:` / `by:` / grant / requester party branches, the `404` of a non-party, the `403` of a non-GET assertion).
- [ ] 5.2 `docs/decisions.md` (the next decision, written with the code), `docs/guide.md` "Limits of the environment" (a role without a bot reads through the gateway where the owner's read rule allows it), `docs/glossary.md` if a term is added.
Verify: `python3 tools/mutate_go.py tools/go-mutations-plugin.json` over the parts holding the new mutants (under a memory limit) — every new line KILL; `bin/reformat-prose --check docs/guide.md docs/decisions.md`; denylist scan 0.
