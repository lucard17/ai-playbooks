# Design: consent-unify

## Context

A [standing agreement](../../../docs/glossary.md#standing-agreement) lives in `aipb_standing` and `aipb_standing_card` (migrations 1, 16), a [grant](../../../docs/glossary.md#grant) in `aipb_grant`, `aipb_grant_item` and `aipb_grant_card` (migration 17); a run keeps `standing_id` or `grant_id`.
`standingCardPress` and `grantCardPress` read a press the same way and differ in a few lines; `runCurrent`, `authorityEnded`, `mandateFor` and `makeRequest` read both lists and prefer the standing agreement.
Every press the plugin reads as an event goes through `cardPress`, which tries seven readers in turn; each repeats the edge checks before its own act, while the routes that take a record from a bot already share `checkEdgeRecord`.

## Decisions

### 1. One permission, two origins, and what stays different

A permission is a row with an origin (`standing` or `grant`), a selector (`kind`, `value`), the items it covers (playbook and digest), who gave it and when, the record and card of the press, a term, a [withdraw card](../../../docs/glossary.md#withdraw-card) and a withdrawal.
A standing agreement is the permission `names:<playbook>` with one item, the concept's digest; a grant is as today.
What differs is one table of origin rules in `permission.go`, read by every caller:

| rule | origin `standing` | origin `grant` | why it stays |
| ---- | ---- | ---- | ---- |
| role | empty: every role the agreed `by:` lists, and a person's Start on the concept | one role, and only its autorun runs | `by:` is inside the digest, so the agreed text already names the roles; a person's Start on a concept with a block waits for it today (`vi.current`) |
| who gives it | an approver of every item and a confirmer | the same (D70) | one function `givers(items)`; for one item it is today's `mayGive` |
| who withdraws it | an approver and a confirmer | any confirmer (D70) | withdrawal of a set is the safe direction; open question 2 |
| term | the `term:` of the text and its ladder; none means until an edit | the order's term, required, at most 7 days | the source differs, the stored seconds are the same |
| an edit of the concept | withdraws the row, so a revert to the old digest does not revive it | the row stays, the item stops matching | a new version withdraws the standing agreement today; open question 1 |
| a run under both | wins: the run keeps `standing_id` | second | D64 |
| ids, texts, lines | "standing agreement #N", `/permission/N`, `standingLine` | "grant #N", `/grant/N`, `grantLine` | a card in flight is checked against its text and line |
| the mandate | the run's `standing_id` is the current one and its giver still an approver | the run's `grant_id`, its role and item | as `mandateFor` has it |
| the old route | `POST /playbooks/{name}/standing` with a record, for a concept without `term:` | none | open question 3 |

What is the same for both and so is no rule: the bounds are the concept's (`by:`, `values:`, `limit:`, `go: none`, `start:`, `tags:`), the term ladder (`standing-terms.json`), the withdraw card's two words (D65), the stranger's answer (D76), expiry read at a mark, and `agreement-ended` on a mark after the end.
The review's form, the role taken from `by:`, would make one row per listed role, one press giving several rights with several withdraw cards, and leave a person's Start uncovered; so the role of a standing permission is empty and means "whoever the agreed `by:` lists".

### 2. The tables

- `aipb_permission`: `id` (primary key), `origin`, `standing_id` (0 for a grant), `role`, `kind`, `value`, `digest` (the concept's digest for a standing permission, empty for a grant), `given_by`, `given_at`, `term_secs`, `record` (unique), `card`, `withdraw_card`, `withdrawn_at`, `withdrawn_why`.
  Indexes: unique `standing_id` where it is above 0; unique `(value, digest)` where `origin = 'standing'` and `withdrawn_at = 0` (today's `aipb_standing_active`).
- `aipb_permission_item (permission_id, playbook, digest, title)`, primary key `(permission_id, playbook)`.
- `aipb_permission_card`: the columns of `aipb_grant_card` plus `origin` and `digest` (the concept's digest a standing card was ordered for).
- Ids: while the old tables live, a grant's id comes from the sequence of `aipb_grant`, a standing permission's `id` from the same sequence (so ids never collide) and its `standing_id` from the sequence of `aipb_standing`.
  So every id a person, a page, a journal line or a run holds keeps its meaning, and no run row is rewritten.
- Go: `Permission` with `Origin` and `StandingID`; `Standing` and `Grant` become views built from it, so the JSON of every route is built by the code that builds it today.
  The store gains `AddPermission`, `Permissions(playbook, role)`, `PermissionByID`, `WithdrawPermission`, `WithdrawPermissions` and the card methods; the old methods stay as wrappers, so the existing test files compile unchanged.
  `TransitCtx` gains `Permissions`; its `Standings` and `Grants` are derived from it.

### 3. Migration 18

One transaction under the advisory lock, as `Migrate` runs every step:
- create the three tables and their indexes;
- copy each grant with its id, `origin = 'grant'`, empty `digest`, its items and its cards;
- copy each standing row: `id` = the next value of the grant sequence, `standing_id` = its id, `origin = 'standing'`, `role` empty, `kind = 'names'`, `value` = playbook, `digest` = digest, one item `(playbook, digest, '')`; `given_by`, `given_at`, `term_secs`, `record`, `card`, `withdraw_card`, `withdrawn_at`, `withdrawn_why` one to one;
- copy each standing card with `origin = 'standing'`, its playbook as `value`, its digest and `permission_id` 0 (an `off` card finds its row by playbook and digest, as today);
- compare the counts of rows, items and cards per origin with the old tables; any difference, or a record found in both old tables, fails the step, and the plugin does not activate and says why.
Nothing else is touched: not `aipb_run`, not the old tables.

**Open cards.** A card's key is its post id, copied as it is; a press on a card ordered before the migration finds its row in the new table and is read by the same rules, because the ladder, the lines and the spec are recomputed from the concept or the row, never from the table's shape.
A press that comes while the plugin restarts is as in any upgrade: its record stays in the card's list and is read at the next press event.

**Running runs.** No run row changes: a run under standing agreement #7 still names #7, its marks are judged by the concept's digest as today, and its mandate compares `standing_id`; a run under grant #3 keeps `grant_id` 3, which is its permission id.

**Mixed versions and going back.** For one release the new code writes both: every give, withdraw card and withdrawal goes to the new table and to the old one in the same transaction, with the same ids, so the previous plugin, on another node of a cluster or after a downgrade, reads complete old tables.
A write made by an old node lands only in the old tables, so every read of permissions in the SQL store first applies a catch-up in its own transaction: it inserts the old rows the new table lacks (by `standing_id` or grant id) and copies a withdrawal or a withdraw card the new row lacks (withdrawn wins); it is the migration's statements, idempotent.
`Migrate` is forward only: going back is installing the previous plugin, which never reads the new tables.
Migration 19, in a later release and on the maintainer's word, drops the double write, the catch-up and the old tables, and gives the new table its own sequences after the highest ids.
`MemoryStore` keeps one list and needs no migration; the contract tests run on both stores.

### 4. One reader of a press

`readPress(kind, card, record)` does what every press event shares, in this order and each check as the readers have it now:
1. the row: the kind's lookup by card id; `cardPress` tries the kinds from one table in today's order (the agreement of a version from git, re-agreement, order, permission, stand, go);
2. the edge account is configured, and `pressRecord` finds a press record of the edge that names this card;
3. the card post is the edge's and not deleted, its meta names a requester, the requester is the plugin's own bot, the press's author is the edge and its requester the card's;
4. the shape: a confirmation (meta and press of kind `confirm`, the press id equal to the meta id, an answer the kind takes, `yes` or `yes`/`no`) checked by `checkEdgeRecord` with the kind's line and title; or an ask (press of kind `answer`, part 1, the meta's question equal to the post's, the kind's spec matcher, the option in 1..N);
5. the presser: the kind's rule gives the login or a refusal, answered the kind's way (a permission: `strangerPressed` once per record; a go: a fresh card; an order: `press.not_taken`; the rest as today);
6. the claim: `pressSaid.claim(record)` before the act and `release` when the act says its write failed; where the claim stands stays per kind, as a field of the kind (orders and the re-agreement claim before reading the world, a permission after the presser).

Per kind: the lookup, the lines and titles, the spec matcher and options, the presser rule, the checks of the world (the concept or the set changed, the run's phase and version) and the act.
The standing and grant readers become one kind, `permission`, whose per-origin parts come from the table of decision 1. A route that takes a record from a bot (the agreement, a step's act, the old standing route, archive, cancel) keeps `checkEdgeRecord` as today; only the event readers move.

### 5. What keeps the behaviour equal

- The existing tests pass with their files unchanged: a slice is accepted only when `git diff --exit-code <base> --` is empty for `standingcard_test.go`, `grants_test.go`, `store_trigger_test.go`, `mandate_test.go`, `trigger_test.go`, `autorun_test.go`, `press_said_test.go`, `lang_test.go`, `waits_cards_test.go`, `runs_speed_test.go`, `pg_test.go`, `webapp-test/main.test.js`, `tests/test_plan_request.py` and `tests/test_vectors.py`; new tests go into new files.
- An oracle: slice 1 generates `server/testdata/authority-oracle.json` from today's code — cases of standings, grants, a run, a digest and a moment, with the answers of `runCurrent`, `authorityEnded` (ok and message), the mandate (`ok`, `why`) and the ids `makeRequest` keeps — and every later slice must give the same answers.
- A press table: `presscard_test.go` sends every card kind the same tampered presses (another post, a deleted card, a foreign requester, a wrong author, an edited question, an option out of range, a stranger, a failed write and a repeat) and expects today's outcome for each.
- The migration: `migration18_test.go` (PostgreSQL) seeds a database at version 17 — active, expired and withdrawn standing agreements, one without a term, grants of each kind, open consent and withdraw cards of both, runs under each — migrates, and compares `GET standing`, `GET permissions/{id}`, `GET grants`, `GET grants/{id}`, `waits=me` and the mandate before and after, byte for byte; then a give and a withdrawal written by the old code after the migration are read by the new one.
- Mutants: one per shared check of the reader, per origin rule, per copied column and per catch-up statement.
- The vectors `standing-terms.json`, `grant-lines.json` and `autorun-bounds.json` do not change.

### 6. Slices

Each is shippable and green on its own; Go checks run in Docker through the scripts of the plugin.
1. **Pin**: the oracle, the press table and the seeding helper of the migration test, tests only, green on today's code.
   Check: `mattermost-plugin/build.sh && mattermost-plugin/pgtest.sh`.
2. **One reader for the two rights**: `presscard.go`; the standing and grant readers on it, one kind `permission` over the two old tables.
   Check: `mattermost-plugin/build.sh` and the empty `git diff` of decision 5.
3. **The other readers** (the agreement of a version from git, re-agreement, orders, go, stand) on `readPress`.
   Check: as slice 2.
4. **One model in memory**: `Permission`, the origin rules, `runCurrent`, `authorityEnded`, the mandate and `makeRequest` on one list built from the two stores by an adapter; no schema change.
   Check: `mattermost-plugin/build.sh` (the oracle) and the empty `git diff`.
5. **Migration 18** and the store on the new tables, the double write and the catch-up; D77, the glossary sentence and the spec delta.
   Check: `mattermost-plugin/pgtest.sh && mattermost-plugin/build.sh && mattermost-plugin/jstest.sh`.
6. **One ordering of cards**: `standing/card` and `grants/card` share the ordering of the consent and withdraw cards; the routes stay.
   Check: as slice 5.
7. **Migration 19**, a later release on the maintainer's word: the old tables go.
   Check: `mattermost-plugin/pgtest.sh`.
Slices 2 and 3 are the press reader, 4 to 6 the model; 3 can follow 4 to 6 if the maintainer defers it.

## Risks

- A check lost when a reader moves: the press table and a mutant per check.
- Ids: standing and grant ids overlap today; keeping `standing_id` and taking the permission id from the grant sequence avoids rewriting runs and links, and a slip shows a run under the wrong right, which the oracle and the page comparison catch.
- A cluster with two versions: a give or a withdrawal on an old node is seen by a new node at its next read (the catch-up, withdrawn wins), so no window opens; a catch-up that fails fails the read, and a run's mark is then refused, the closed direction.
- The catch-up costs a few statements per read on tables of tens of rows, until migration 19.
- A failed migration leaves the plugin inactive and the old tables untouched; the previous plugin still runs on them.
- Texts: per-origin texts stay, because a card in flight is checked against its own; the lang tests hold them.
- The two stores drifting: the contract tests run on both.

## Open Questions

1. On an edit, is a grant withdrawn like a standing agreement (a revert no longer re-covers it), or does today's difference stay?
2. Who withdraws a standing agreement: an approver and a confirmer as today, or any confirmer as for a grant?
3. The old route `POST /playbooks/{name}/standing` with a record: keep it, or retire it in this change?
4. Mixed versions: keep the old tables written for one release (this design), or drop them in migration 18 and support one node and no downgrade?
5. Slice 3, the other five readers: in this change, or a follow-up?
6. The role of a standing permission: empty, meaning every role of the agreed `by:` and a person's Start (this design), or one row per `by:` role as the review proposed?
