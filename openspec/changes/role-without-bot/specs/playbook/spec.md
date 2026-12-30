# Playbook — delta for `role-without-bot`

## ADDED Requirements

### Requirement: A role without a bot reads its runs through the gateway assertion
The plugin SHALL accept the role assertion of the shared contract on `GET /api/v1/runs` and `GET /api/v1/runs/{run}` only: when the caller's account is the account of the login in the setting `GatewayAccount`, the setting `GatewayKey` is not empty, the request carries one `X-Aimost-Role` (a role name that is not empty and holds no white space), one `X-Aimost-Ts` (unix seconds) and one `X-Aimost-Sig`, the signature is the lower-case hex HMAC-SHA256 with `GatewayKey` over `METHOD + "\n" + PATH + "\n" + ROLE + "\n" + TS + "\n" + sha256hex(body)` where `PATH` is the path the bridge sent with its query (`/plugins/ai-playbooks` plus the forwarded path, plus the raw query after a question mark when there is one) and a `GET` request has an empty body, `TS` is within 60 seconds of the plugin's clock (earlier or later), and no earlier accepted call held the same `ROLE`, `TS` and `SIG` while that timestamp was still within the window.
A call that carries `X-Aimost-Role` with a missing or wrong signature, a missing, repeated or malformed assertion header, another account, an unset key or account, a time outside the window, or a replay SHALL be no role call: on `GET /api/v1/runs` and `GET /api/v1/runs/{run}` it SHALL answer `403` with the error `the role assertion was not accepted` (a caller without an authenticated account included); on any other route the headers grant nothing and the call is an ordinary call of its account.
A call without `X-Aimost-Role` is an ordinary call of its account, unchanged; any request with a method other than `GET` that carries `X-Aimost-Role` SHALL answer `403` before the account check and before the route runs, whatever the account and the signature.
A valid assertion on any route other than the two named SHALL open nothing beyond the route's ordinary answer: the route is not role-scoped, and the owner's read rules decide which routes a role without a bot may call.
With an asserted role the `?waits=me` form of the list SHALL answer `400` and return nothing of the gateway bot's waiting.
The plugin SHALL write one log line for every call that carried `X-Aimost-Role`, naming the role claimed (made safe as one token: spaces and non-printable characters percent-escaped and clipped), the object (the list `runs`, the run id, or else the method and the escaped plugin path without its query; made safe as tokens) and the decision — the first that applies: `method not get`; on the two routes `no account`, `no key`, `another account`, `bad header`, `bad signature`, `stale time`, `replay`, `waits=me`, `not-a-party`, `allowed` (`200`), `bad request` (`400`), `storage error` (`500`), `bad gateway` (`502`), `failed` (any other outcome); elsewhere `no account` or `other route` — and holding no query, key, token, signature or body.

#### Scenario: an allowed read
- **WHEN** the gateway bot sends `GET /plugins/ai-playbooks/api/v1/runs/run-1a2b3c4d5e6f` with the three headers signed with `GatewayKey` for the role `ops`, and `ops` is a party to that run
- **THEN** the answer is the run's detail, built as for any viewer
Test: NEW `mattermost-plugin/server/gateway_test.go` (TestGatewayAnAllowedReadIsAnsweredForTheRole, TestGatewayTheSignedPathKeepsThePluginPrefixAndQuery)

#### Scenario: a bad assertion on the two routes
- **WHEN** the gateway bot sends `GET /plugins/ai-playbooks/api/v1/runs` with a signature over another path, then with a timestamp 61 seconds old, then with a header missing or repeated, then with the plugin's `GatewayKey` unset, then from another account
- **THEN** each answers `403` with the error `the role assertion was not accepted`, no run is listed, and the log lines say `bad signature`, `stale time`, `bad header`, `no key` and `another account`
Test: NEW `mattermost-plugin/server/gateway_test.go` (TestGatewayABadSignatureIsRefusedWith403, TestGatewayAnOldTimeIsRefusedWith403, TestGatewayABadHeaderIsRefusedWith403, TestGatewayNoKeyAcceptsNoAssertion, TestGatewayAnotherAccountGrantsNothing)

#### Scenario: a call without the header still reads
- **WHEN** the gateway bot account calls `GET /plugins/ai-playbooks/api/v1/runs` with no `X-Aimost-Role`
- **THEN** the answer is the ordinary list as for any account, unchanged
Test: NEW `mattermost-plugin/server/gateway_test.go` (TestGatewayNoHeaderIsAnOrdinaryCall)

#### Scenario: a replay
- **WHEN** the same signed request is sent twice in a row, and then again with a timestamp taken ahead of the clock and replayed while it is still within the window
- **THEN** the first is answered for the role and the repeats answer `403`, the log line saying `replay`
Test: NEW `mattermost-plugin/server/gateway_test.go` (TestGatewayAReplayIsRefusedWith403, TestGatewayAReplayWithATimestampAheadOfTheClockIsRefused)

#### Scenario: a write with the header
- **WHEN** a `POST` to a marks route carries `X-Aimost-Role`, signed or not, with or without an account
- **THEN** it answers `403`, the route does not run, and the mark is not written
Test: NEW `mattermost-plugin/server/gateway_test.go` (TestGatewayAnyMethodButGetAnswers403)

#### Scenario: another route
- **WHEN** a valid assertion of a role is sent to `GET /plugins/ai-playbooks/api/v1/health`, and then to `GET /plugins/ai-playbooks/api/v1/playbooks/<name>/runs`
- **THEN** each route answers as it does for any account — the assertion does not narrow it and is not read there
Test: NEW `mattermost-plugin/server/gateway_test.go` (TestGatewayAnAssertionOnAnotherRouteOpensNothing)

#### Scenario: a GET without an account
- **WHEN** `GET /plugins/ai-playbooks/api/v1/runs` carries `X-Aimost-Role` and no authenticated account, and then `GET /plugins/ai-playbooks/api/v1/health` does
- **THEN** the first answers `403` and the second `401`, and both log lines say `no account`
Test: NEW `mattermost-plugin/server/gateway_test.go` (TestGatewayAGetWithoutAccountLogsNoAccount)

#### Scenario: waits=me
- **WHEN** the role calls `GET /plugins/ai-playbooks/api/v1/runs?waits=me` with a valid assertion
- **THEN** the answer is `400` and no waiting of the gateway bot is returned
Test: NEW `mattermost-plugin/server/gateway_test.go` (TestGatewayWaitsMeIsRefusedForARole)

#### Scenario: the audit line
- **WHEN** an asserted call is allowed, then one is refused as not a party, then one as a bad signature, then a `POST` carries the header
- **THEN** the log holds one line per call with the role claimed, the object and the decision, and no query, key, token, signature or body
Test: NEW `mattermost-plugin/server/gateway_test.go` (TestGatewayOneLogLinePerAssertedCall, TestGatewayTheLogLineHoldsNoKeyOrSignature, TestGatewayLogLineIsSafeAgainstInjection, TestGatewayTheAuditDecisionFollowsTheOutcome)

### Requirement: A role is a party to a run by the run's agreed text and its origin
A role SHALL be a party to a run when the run's plan (the version the run is on now; `who:` and `Curator:` are the skeleton, no value changes them) names the role in a step's `who:` or in `Curator:`, or the run began under a standing agreement (`standing_id` not 0) and the version's `autorun:` `by:` names the role, or the run began under a grant (`grant_id` not 0) whose role matches the role, or the run's requester (`requested_by`) matches the role, or the login of the run's starter account matches the role.
A name or login matches the role when, after one leading `@` and the surrounding spaces are trimmed, it is the role or the login of the role's bot as the plugin resolves the role for the playbook's owner (the owner's single active bot `<prefix>-<role>`; a playbook from git resolves no role to a bot).
On a playbook from git no role resolves to a bot: there a role's bot login (such as the grant's role, `requested_by` or the login of the starter `<prefix>-<role>`) matches nothing, and the role is a party only through its own name in the plan.
A re-agreement moves the run to another version: a version that drops the role from `who:`, `Curator:` or the standing's `by:` ends the party those names gave; the grant, the requester and the starter stay.
`GET /api/v1/runs` for an asserted role SHALL list only the runs the role is a party to, with its query parameters (`playbook`, `status`, `started_by`, `awaited`, `since`, `until`, `sort`, `order`, `counts`, `limit`, `offset`) working over that set and the list's shape unchanged; `GET /api/v1/runs/{run}` SHALL answer a run the role is no party to with `404`, the same as a run that does not exist; a read the party rule needs that fails SHALL answer `500`, never a wider view.

#### Scenario: a step's who and the curator
- **WHEN** a step says `who: ops` and another run's plan says `Curator: ops`, and the role `ops` reads each run
- **THEN** `ops` is a party and reads each run
Test: NEW `mattermost-plugin/server/gateway_test.go` (TestGatewayPartyByWho, TestGatewayPartyByCurator)

#### Scenario: the standing agreement's by and the grant's role
- **WHEN** a run began under a standing agreement whose concept's `autorun:` block says `by: ops`, and another began under a grant of the role `ops` whose bot login is `<prefix>-ops`
- **THEN** `ops` is a party to each run and reads it
Test: NEW `mattermost-plugin/server/gateway_test.go` (TestGatewayPartyByStandingBy, TestGatewayPartyByGrantRole)

#### Scenario: the requester and the starter
- **WHEN** the run was asked for by the bot of the role `ops` (`requested_by` is its login), and another run was started by that bot
- **THEN** `ops` is a party to each run
Test: NEW `mattermost-plugin/server/gateway_test.go` (TestGatewayPartyByRequester, TestGatewayPartyByStarter)

#### Scenario: a playbook from git resolves no role to a bot
- **WHEN** a playbook read from git has one run whose plan says `who: alice-ops` and another whose plan says `who: ops`, and the role `ops` reads both
- **THEN** `ops` is no party to the first and is a party to the second
Test: NEW `mattermost-plugin/server/gateway_test.go` (TestGatewayPartyOnAGitPlaybookIsByNameOnly)

#### Scenario: a role named nowhere
- **WHEN** the role `ops` reads a run whose plan names only `alice` and `builder`, under no standing agreement or grant of `ops` and not requested or started by it
- **THEN** the answer is `404` `{"error": "not found"}`, the same as an unknown id, and the log line says `not-a-party`
Test: NEW `mattermost-plugin/server/gateway_test.go` (TestGatewayAStrangerRoleSeesNoRun, TestGatewayAnUnknownRunIsTheSameNotFound)

#### Scenario: the list is the role's runs, filtered and paged
- **WHEN** the role is a party to two of five runs and sends `GET /api/v1/runs`, then `GET /api/v1/runs?status=waiting&limit=1`
- **THEN** the first answer holds only the two views and the second holds one of them, with the counts and the total over the two only
Test: NEW `mattermost-plugin/server/gateway_test.go` (TestGatewayListHoldsOnlyThePartyRuns, TestGatewayListFiltersAndCountsOverTheRolesRuns, TestGatewayListPagesAndFiltersOverThePartyRuns, TestGatewayPartyReadFailureIs500)

### Requirement: The run detail for a role hides secrets and offers no action
The run detail answered to an asserted role SHALL carry a declared secret value as `(secret)` in the values, in every text of a step (`say`, `do`, `ensure`, `else`, `require`), in the journal events and in the timeline, as the detail does for every viewer, and SHALL carry `may_cancel` and `may_ping` false; the list for an asserted role SHALL carry `may_cancel` false.

#### Scenario: a secret in the run
- **WHEN** the run's values include a secret-named value used in a step's texts, `require` included, and the role reads the run and the list
- **THEN** the value is `(secret)` in the values, the step texts and the timeline, and `may_cancel` and `may_ping` are false
Test: NEW `mattermost-plugin/server/gateway_test.go` (TestGatewayDetailHidesSecretsForARole, TestGatewayDetailAndListOfferNoActionToARole)
