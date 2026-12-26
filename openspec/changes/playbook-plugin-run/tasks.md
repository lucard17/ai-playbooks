# Tasks — playbook-plugin-run

The maintainer approved the proposal and the design on 15.12.2026; code proceeds slice by slice.
Slices ship in this order, each alone; slice 6 builds the take-over, the edge card and the floor of Decision 26 (decided 12.12).

## 0. Preconditions
- [x] 0.1 `playbook-mattermost` stage 2 is merged (the agreement and the edge-record check), digest v2 is on main, and the runs slice (`feat/plugin-runs`) is merged.
- [x] 0.2 `playbook-values-agreement` is merged or its relation is fixed: the values of a request are bounded by autorun, not by the values agreement, and `set-value` stays refused for a shared playbook.
- [x] 0.3 `playbook-group-actor` is merged (a step with several performers).
Verify: `PYTHONPATH=src python3 -m unittest discover -s tests -t tests` ends with OK on the base of the slice.

## 1. Slice 1 — authority (Decisions 16 and 17)
- [x] 1.1 Migration: `authority`, `state`, `origin`, `client_at`, `late`; every existing run reads `mirror`.
- [x] 1.2 The marks route for a `plugin` run with the stage 3 write rules and the fold in Go under the shared vectors; the mirror route refuses a `plugin` run with 409.
- [x] 1.3 `aipb` write-through for a `plugin` run, the outbox, the late report and its refusals; the key `(run, step, ev, sid)`.
- [x] 1.4 Adoption: the comparison of the two folds, the `adopt` event, a started step carried over, a mismatch naming the step.
  The held-lock part of adoption was left to slice 2 because the parser knew no `Lock:` yet; slice 2 built it (2.4: adoption goes through the lock and is refused into a held one), and the route that makes a `plugin` run is its request (2.2; `CreateRequest` of the store).
- [x] 1.5 Mutation list `tools/mutations-playbook-plugin-run.json` for the guards of this slice.
Verify: `PYTHONPATH=src python3 -m unittest discover -s tests -t tests -k plan_runs` and `docker run --rm -v "$PWD/mattermost-plugin:/src" -w /src/server golang:<pinned> go test ./...
-run 'Authority|Late|Adopt'` — red before the slice, green after.

## 2. Slice 2 — the trigger (Decisions 18 to 21)
- [x] 2.1 `Go:` and `Lock:` headers and the `not-before:` and `not-after:` keys in the parser of both sides, with vectors.
- [x] 2.1a The standing agreement row `aipb_standing`, written on the press of its card and withdrawn by an import; the request needs a current agreement of the version in force (Decision 30), else the run is created and waits with the post to the approvers; the queue re-checks the agreement at the start.
- [x] 2.1b No automatic backfill of standing agreements given under stage 2 (a local record the plugin cannot verify): before slice 2 ships, list the concepts that have one (`aipb playbook concepts`), and the person gives each again on its card (`aipb playbook autorun-ask <name>` orders the card, the person presses it); a role's request without it is refused with 409 naming the card.
  The operator step is in the README, "A run asked for from Mattermost".
- [x] 2.2 The request route, the permission table of Decision 19, the bounds of Decision 20 with the vectors of `playbook-autorun`.
- [x] 2.3 The go card ordered by the plugin's bot, the press read from the card, the first valid `yes`, a `no`, a stale version, a wrong presser.
- [x] 2.4 The queue: `queued`, the order of presses or requests, honoured for `Go: none` too, the start when the lock frees; adoption refused into a held lock.
- [x] 2.5 `aipb playbook new --case` of a shared autorun concept makes a request (exit 0 and the "waiting for go" line); the Start button on the page.
- [ ] 2.6 Tests against a live local Mattermost (not run: this repository has no server harness; the cases are written into `mattermost-plugin/manual-check.md`, "Slice 2 — the trigger"; the plugin's side of each is covered by the Go tests against a fake server, and the press layout is the one the agreement already reads): a bot's press, a press of a non-approver, an edited card, two approvers pressing at once (one run), a request outside the bounds.
Verify: `docker run --rm -v "$PWD/mattermost-plugin:/src" -w /src/server golang:<pinned> go test ./...
-run 'Request|Go|Lock|Standing|Autorun'` and `PYTHONPATH=src python3 -m unittest discover -s tests -t tests -k request` — red before, green after.
Moved to slice 3 (done there): the clocks `go-remind` and `go-lapse` (the scenarios "a pressed go cancels the clocks" and "nobody presses"), `Night:`, and the refusal of a local `start` before `not-before:` or after `not-after:` (a window is read, checked and carried here); a queue that nothing advances while no request, press or mark comes is advanced by the tick there.

## 3. Slice 3 — the clocks (Decisions 22 to 25) — the pilot is complete here
- [x] 3.1 The `aipb_clock` table, the tick with `FOR UPDATE SKIP LOCKED`, one node at a time (check the cluster helper against the pinned `pluginapi`), the catch-up rule after downtime, "clocks stalled" on the page.
- [x] 3.2 `go-remind`, `go-lapse` (cancelled by the press, a decline and a lapse), `window` and `window-close` with `not-after:`, `ready-wait`, `within`, `holder-wait`, and the mark `stood`.
- [x] 3.3 The post budget of Decision 23 and the fall-back to a direct message or a card; quiet hours, with the go card of a night request held until the morning unless the concept allows a night go.
- [ ] 3.4 Try against a live ai-most: whether an edge card counts toward the six posts; record the answer in `design.md` Decision 23. Not done: it needs a live ai-most, which this repository has no script for.
  The question and how to try it are in `mattermost-plugin/manual-check.md`, "Slice 3 — the clocks"; until it is answered the plugin counts the edge's cards as posts of agents (Decision 23).
- [x] 3.5 The pilot's concept as an example under `docs/examples/` with neutral names, and a run of it end to end on a local server.
  The repository has no local Mattermost, so the end-to-end run is a Go test through the plugin's own routes, store and tick on a fake chat server and a fake edge (`clock_example_test.go`); the same files are checked by the tool in `tests/test_examples.py`.
  The live run is in `manual-check.md`.
Verify: `docker run --rm -v "$PWD/mattermost-plugin:/src" -w /src/server golang:<pinned> go test ./...
-run 'Clock|Budget|Quiet|Stood|Window'` and `python3 tools/mutate.py tools/mutations-playbook-plugin-run.json -p "Clock"` — every line KILL.

## 4. Slice 4 — what waits for whom (Decision 28)
- [x] 4.1 `GET runs?waits=me` and the list "waits for you" with the time since; the list of all runs.
- [x] 4.2 The ping route, its permissions and limits, the Ping button.
- [x] 4.3 The timeline of a run with the plugin's own events.
Verify: `node --test mattermost-plugin/webapp-test` and the Go tests `-run 'Waits|Ping|Timeline'` — red before, green after.

## 5. Slice 5 — playbooks from git (Decision 27)
- [x] 5.1 The source interface (`List`, `Get`, `Compare`, and `Head` for the poll) with a GitHub and a GitLab implementation, each tested against recorded answers of the platform (`testdata/github`, `testdata/gitlab`, whole HTTP answers played back by `source_test.go`).
- [x] 5.2 The webhook (signature checks), the poll, the import by commit, the assembly shared with `share`, the version by digest, the categories.
- [x] 5.3 Commits imported once, a held import on a rewound ref, no version deleted by a history change; the import status on the page, backoff, "gone from the repository", `share` refused for a git name.
- [x] 5.4 The new version's agreement card ordered by the plugin's bot; the runs under way keep their version.
Verify: `docker run --rm -v "$PWD/mattermost-plugin:/src" -w /src/server golang:<pinned> go test ./...
-run 'Source|Hook|Import|Category'` — red before, green after.

## 6. Slice 6 — the executor is gone (Decision 26)
- [ ] 6.1 The take-over of a step not yet started that lists another performer (the plugin's bot mentions that performer, who `take`s it), the `take: never` line, the edge card for a started step or one with no other performer, and the floor (stand and tell a person), as a requirement with its card and its tests.
Verify: the tests named by the new requirement are red before the slice and green after.

## 7. Slice 7 — event and time requests (optional)
- [ ] 7.1 A request by a merge webhook of a path and by a time of day, for a concept that lists `event` in `by:`.
Verify: `docker run --rm -v "$PWD/mattermost-plugin:/src" -w /src/server golang:<pinned> go test ./...
-run 'EventRequest'` — red before, green after.

## 8. Slice 8 — links in every text (Decision 31)
- [x] 8.1 The two builders (`links.go`, `plan_links.py`) and `tests/vectors/links.json`; the plugin reads the site URL setting, the tool asks the plugin on its health route (`bridge.site_url`, the one gap of ai-most this slice adds).
- [x] 8.2 The plugin's posts, cards and notices end with the run's link (the waiting-for-agreement post also links the playbook); no site, no link; the command block of a card is untouched.
- [x] 8.3 The tool's agreement card, notices, reminders, overdue notice, step card, `show`, `start` and the line of a request carry the link; a link that stands alone on the last line of a post stays on a line of its own when the post is reflowed.
- [x] 8.4 The pages open from a pasted link (`webapp-test`), the README says where a link appears, and `tools/mutations-playbook-links.json` and the new Go mutants guard the no-site, escaping and command-block rules.
Verify: `docker run --rm -v "$PWD/mattermost-plugin:/src" -w /src/server golang:<pinned> go test ./...
-run 'Link'`, `PYTHONPATH=src python3 -m unittest discover -s tests -t tests -k links` and `node --test mattermost-plugin/webapp-test` — red before, green after.

## 9. The runs look like GitLab's pipelines (Decision 44)
- [x] 9.1 The list answer carries a `strip` for each run (`runs.go`, `runs_strip_test.go`).
- [x] 9.2 The Runs tab is a flat table with the strip, tabs with counts and one filter bar; grouping only for `?group=playbook`.
- [x] 9.3 A run's page is a pipeline of jobs with the log of the step in view and the events folded; one bar of tabs on every page.
Verify: `mattermost-plugin/jstest.sh` and `mattermost-plugin/build.sh` — red before, green after.


## 10. The page orders a card; a Share button (Decision 46)
- [x] 10.1 The routes `cancel-request` and `archive-request`, the order store (`aipb_order`, `orders.go`), the card drawn by the plugin's own bot and the press read by `orderPress` into the existing routes; `cancel_card` and `ask_card` in the answers.
- [x] 10.2 "Request cancel…" on the run page and in the actions cell of a row, "Request archive" / "Request restore" on a playbook's page; a "Share" button on every page.
- [x] 10.3 (D47) The product page is gone; `/plug/ai-playbooks` in the centre is the only door (app-bar icon and channel-header button), old `/aipb` addresses redirect there, the page sizes itself to the centre column beside an open thread panel and its table turns into lines by a container query.
  On Mattermost 12.1 a plugin route has no channel list beside it.
Verify: `mattermost-plugin/jstest.sh` and `mattermost-plugin/build.sh` — red before, green after.

## 11. Mandate covers only the step's command (Decision 69)
- [x] 11.1 `mandateDoCovers` reads an ansible command as a shell structure (`mandate_shell.go`): the ssh wrapper, segments on `&&` and `;`, one ansible segment, only `cd`, `echo rc=$?`, `grep` and `tail` of its own log besides, the log redirect in one form.
- [x] 11.2 The ansible flags are a closed set: narrowing flags are free, `-i`, `-l`/`--limit` and `-e` must stand in `do` as flag and value, a `do` limit needs the same limit in the command.
- [x] 11.3 Tests first (red on the old code): `TestMandateRefusesWhatRidesAlongTheStepsCommand`; the "compound command" case is now refused; the new mutants on `mandate_shell.go` in `tools/go-mutations-plugin.json`.
- [x] 11.4 Blind-review fixes: no brace, glob or `$` in a word; plain tags and never `never`; the `cd` path, ssh host, program path and log directory must be named by the step's `do`; ASCII space and tab only; `--diff`, `-D` and `-vvv` only when `do` holds them; read-only list flags are free.
- [x] 11.5 A `grep` after the playbook may take a single-quoted pattern of plain characters and the segment's own log as its file (`grep -A12 'PLAY RECAP' <log>`, Decision 73); tests first (red on the old code) and three new mutants on `mandate_shell.go`.
Verify: `docker run --rm -v "$PWD/mattermost-plugin:/src" -w /src/server golang:<pinned> go test ./...
-run 'Mandate'` and `mattermost-plugin/build.sh` — red before, green after.
## 12. A right on a set is given only by an approver of every playbook in it (Decision 70)
- [x] 12.1 The press of a grant's consent card counts only from a Confirmer on the `Approvers:` line of every playbook in the snapshot; the refusal names the first missing playbook (`grants.go` `grantGiver`).
- [x] 12.2 The consent card goes to the confirmers who approve the whole set, none is 409; the withdraw card stays open to every Confirmer.
- [x] 12.3 Spec, glossary (kinds of consent), README and skill say who presses; the grant mutants guard the check.
Verify: `mattermost-plugin/build.sh` and `go test -run Grant ./...`
— red before, green after.
## 13. The runs list and the pages do not read the same version twice (Decision 72)
- [x] 13.1 What a request reads of a version (steps, digest, standing digest) is kept in the process by the content of the version (`plancache.go`); the plan and the digest are read once together; consent and time are never kept.
- [x] 13.2 The front page makes one `counts=1` request for its counters.
- [x] 13.3 `waits=me` reads the events only of the runs whose kept fold may wait for the viewer or is not fresh; the run page asks it again only when the run has moved.
- [x] 13.4 `runs_speed_test.go` counts the reads of a list page, the counters and the waits, and holds them; new Go and JS mutants guard the key of the cache, the bypass and the candidates of the waits.
Verify: `mattermost-plugin/build.sh`, `mattermost-plugin/pgtest.sh` and `mattermost-plugin/jstest.sh` — red before (the counting test), green after.
## 14. What matters is on top (Decision 74)
- [x] 14.1 The top of the Runs tab is two rows (the tabs with "Waiting for me" first and marked, the filter with the group button); the order is a click on a head of the table, in the address.
- [x] 14.2 A playbook's page: title with badges, what waits for you here, five latest runs and the way to all, the start, the steps, the README, then folds kept in `?open=`.
- [x] 14.3 `waits=me` lists the cards of a re-agreement, an order, a standing agreement, a grant and a version from git where the viewer is an addressee; the run page links the re-agreement card.
- [x] 14.4 `may_cancel` in every run; the button "Request cancel…" only where it is true.
- [x] 14.5 Go and JS tests for each kind and for `may_cancel`; new mutants next to the related ones; the mutants the moved code broke are re-pointed.
Verify: `mattermost-plugin/build.sh`, `mattermost-plugin/pgtest.sh` and `mattermost-plugin/jstest.sh` — red before, green after.
## 15. Stale runs and the batch card (Decision 75)
- [x] 15.1 A run that is not over and has had no line for `StaleAfter` (the plugin setting, 7d by default) is stale: `stale: true`, `status=stale`, a count, the tab "Stale" after Finished and a badge; a stale run is in neither Active nor Waiting for anyone.
  Nothing ends a run.
- [x] 15.2 `POST /api/v1/runs/cancel-batch/card` orders one card for 1 to 50 runs in a thread given; the press cancels each run that is not over, skips one that ended and sums up in one post (`cancelbatch.go`, `orderPress`).
- [x] 15.3 The Stale tab offers "Request cancel of the shown runs…" only when the viewer may cancel each shown plugin run; mirror runs are listed and said to be left out.
- [x] 15.4 Go tests (the view, the counts, the order rules, the press, both stores) and JS tests; new mutants next to the related ones.
- [x] 15.5 After the blind review: the addressees are the single card's per run, then intersected; the asker is in the thread's channel; a run with no thread is refused; a run that lives again is skipped at the press; each cancelled run's own thread is told.
Verify: `mattermost-plugin/build.sh`, `mattermost-plugin/pgtest.sh` and `mattermost-plugin/jstest.sh` — red before, green after.

## 16. Small defects of the core (Decision 76)
- [x] 16.1 `show` prints the digest and `/playbook agree <name> [<digest>]` records only the text that was read.
- [x] 16.2 The plugin reads the time from `p.now()`; a guard test lists the files that may read the wall.
- [x] 16.3 A press by a person who may not give a standing or a grant card is answered once and the card stays open.
- [x] 16.4 A press is handled only after its write; the record of handled presses is bounded.
- [x] 16.5 The comments on `after:`, the verbs of `cli.py`, the names of the example and `CONTRIBUTING.md` match the code.
- [x] 16.6 New mutants next to the related ones.
Verify: `mattermost-plugin/build.sh`, `mattermost-plugin/pgtest.sh` and `mattermost-plugin/jstest.sh` — red before, green after.
