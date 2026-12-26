# Tasks — consent-unify

The maintainer answered the open questions on 2026-12-26 (design, Answers).
In every group the existing test files stay unchanged (design, decision 5): `git diff --exit-code <base> -- <the list>` is empty.

## 1. Pin today's behaviour (tests only)
- [x] 1.1 `server/testdata/authority-oracle.json` and the Go test that writes it from today's `runCurrent`, `authorityEnded`, the mandate and `makeRequest`, and reads it back.
- [x] 1.2 `presscard_test.go`: every card kind against the same tampered presses, with today's outcome.
- [x] 1.3 The seeding helper of a version-17 database for `migration18_test.go`, and the API answers it pins (`GET standing`, `GET permissions/{id}`, `GET grants`, `GET grants/{id}`, `waits=me`, the mandate).
Verify: `mattermost-plugin/build.sh && mattermost-plugin/pgtest.sh` — green on today's code.

## 2. One reader for the two rights
- [x] 2.1 `presscard.go`: `readPress` with the six shared steps (design, decision 4).
- [x] 2.2 The kind `permission` replaces `standingCardPress` and `grantCardPress` over the old tables; its per-origin parts come from the table of decision 1.
- [x] 2.3 Mutants: one per shared check and per claim/release.
Verify: `mattermost-plugin/build.sh`, the empty `git diff` and `python3 tools/mutate_go.py tools/go-mutations-plugin.json` (under a memory limit) — every new mutant killed.

## 3. The other readers
- [x] 3.1 The agreement of a version from git, re-agreement, orders, go and stand on `readPress`, each with its claim point and its answer to a refused press.
- [x] 3.2 Mutants for the moved checks.
Verify: as group 2.

## 3b. The maintainer's answers 1 to 3, as behaviour (D77)
- [x] 3b.1 An edit of a playbook in a grant's set withdraws the grant for good; its cards close and its thread says why.
- [x] 3b.2 The withdraw card of a standing agreement goes to every confirmer and any confirmer presses it.
- [x] 3b.3 The route `POST /playbooks/{name}/standing` and its tests are gone.
- [x] 3b.4 Pins regenerated only where these change behaviour (three situations of the authority oracle, the stranger's answer on the standing withdraw cards); mutants.
- [x] 3b.5 A grant that an edit ended reads as withdrawn wherever it is judged (sweep before reads and transits), a grant given on a stale snapshot is withdrawn after the write, the thread is kept from the grant's own cards.
Verify: `mattermost-plugin/build.sh`, `pgtest.sh`, `jstest.sh`.

## 4. One model in memory
- [ ] 4.1 `permission.go`: `Permission`, the origin rules, `givers(items)`, one authority function and one mandate source over a list built from the two stores by an adapter.
- [ ] 4.2 `runCurrent`, `authorityEnded`, `mandateFor`, `makeRequest`, `agreedFor`, the waits and the pages read it; `Standing` and `Grant` are views of it.
- [ ] 4.3 Mutants: one per origin rule.
Verify: `mattermost-plugin/build.sh` (the oracle of 1.1 equal) and the empty `git diff`.

## 5. Migration 18 and the store
- [ ] 5.1 Migration 18 (design, decision 3), its count check and its failure on a record found twice; the snapshot item keeps its version number (`n`, today `GrantItem.N` in memory only, D77), so the SQL store judges an edit by number too.
- [ ] 5.2 Both stores on the new tables; the old store methods as wrappers; `TransitCtx.Permissions`.
- [ ] 5.3 The double write to the old tables and the catch-up at every read (withdrawn wins).
- [ ] 5.4 `migration18_test.go`: the answers of 1.3 equal before and after; an old-code give and withdrawal read by the new code; a migration that fails leaves the old tables untouched.
- [ ] 5.5 Mutants: one per copied column and per catch-up statement (`"pg": true`).
- [ ] 5.6 `docs/decisions.md` (the next decision), the glossary sentence, the spec delta (migration 18 and the transition release).
Verify: `mattermost-plugin/pgtest.sh && mattermost-plugin/build.sh && mattermost-plugin/jstest.sh` and `PYTHONPATH=src python3 -m unittest discover -s tests -t tests`.

## 6. One ordering of cards
- [ ] 6.1 `standing/card` and `grants/card` share the ordering of the consent and withdraw cards and the thread notes; routes, texts and lines stay.
Verify: as group 5.

## 7. Migration 19 (a later release, on the maintainer's word)
- [ ] 7.1 Drop the double write, the catch-up, `aipb_standing`, `aipb_standing_card`, `aipb_grant`, `aipb_grant_item`, `aipb_grant_card`; own sequences for the new table after the highest ids.
Verify: `mattermost-plugin/pgtest.sh`.
