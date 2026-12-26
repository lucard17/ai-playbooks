# Change: one model for standing agreements and grants, and one reader of a press

## Why

The plugin keeps two rights that let a role's runs start without a person: the [standing agreement](../../../docs/glossary.md#standing-agreement) of one [playbook](../../../docs/glossary.md#playbook) (D63) and the [grant](../../../docs/glossary.md#grant) of a set (D64).
They are one idea stored twice: two tables, two card tables, two press handlers of about 150 lines each that differ in a few lines, and an authority check (`authorityEnded`, `runCurrent`, the mandate) that reads both and picks one.
D70 made their consent rule the same: the presser is a [confirmer](../../../docs/glossary.md#confirmer) and an [approver](../../../docs/glossary.md#approver) of every playbook covered, so for a set of one they no longer differ in who presses.
Every new rule (D65 withdraw cards, D66 languages, D74 waits, D76 stranger presses) has been written twice, and a rule that lands in one copy only is the defect the core review (25.12) warns of.
The same review counts about ten places that read a press record, each repeating the same edge checks before its own act; a check missing from one of them is a hole nobody sees.

## What changes

- One stored model, a permission: a standing agreement becomes a permission whose selector is `names:<playbook>` with the concept's digest, and a grant stays a permission of one role and a set.
  What stays different between them is named in one table of origin rules, not in two code paths (design, decision 1).
- Migration 18 copies every standing agreement, every grant and their open cards into the new tables, keeping every id a person or a run already holds; the old tables stay written for one release, so the previous plugin still runs on the same database (design, decisions 2 and 3).
- One authority function decides whether a run may go on, and one function gives the mandate of a `go: none` run, both over the list of permissions.
- One reader of a [press record](../../../docs/glossary.md#press-record) checks what every card shares — the edge, the record, the card's requester, the shape of a confirmation or an ask, the line, the presser and the claim in the press log — and a card kind adds only its row, its lines, its presser rule and its act (design, decision 4).
- Behaviour does not change: every route, JSON field, chat phrase, card text, id, refusal and journal line stays as it is, and the existing tests pass with their files unchanged.

## Out of scope

- A grant to a role other than the asking bot, a grant without a term, and a local (no plugin) right to a set.
- The Python tool's local standing agreement (`plan_autorun.py`), which has no server and no grants.

## Impact

- Specs: `playbook` — ADDED: migration 18 and the release that keeps the old tables written; no requirement of behaviour is modified.
- Code: `mattermost-plugin/server/` — new `permission.go` (the model, the origin rules, the authority) and `presscard.go` (the reader); `store.go`, `sqlstore.go`, `migrations.go`; `standingcard.go`, `grants.go`, `standing.go`, `authority.go`, `trigger.go`, `mandate.go`, `request.go`, `permissions.go`, `waits.go` and the other press handlers (`agree.go`, `reagree.go`, `orders.go`, `gitagree.go`, `gocard.go`, `clocktick.go`) move onto the shared parts.
  Python: none (`plan_request.py` and `plan_autorun.py` talk to routes that do not change).
- Tests: new `permission_test.go`, `presscard_test.go`, `migration18_test.go` and an authority oracle in `server/testdata/`; mutants in `tools/go-mutations-plugin.json`.
- Docs: `docs/decisions.md` D77; `docs/glossary.md` "Kinds of consent" gains one sentence that both rights are kept as one permission.
