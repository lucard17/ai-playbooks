# Tasks — playbook-mattermost

Code starts only after the maintainer's «yes» on this proposal and design and the answers to the open questions in `design.md`.
Stage 2 carries the decision of the ai-most issue #124 taken 07.12 (see Decision 3) and gives the person's acts on edge cards (Decision 7): real on a separate chat server or with sandboxed agents, a conscious risk on the personal local install.
Each stage is its own pull request series and is usable without the next.

## 0. Prerequisites
- [x] 0.1 Dependency of stage 1 publication: the one new call in ai-most (`aimost api`, Decision 1; ai-most took it, spec first, the owner reads it, then code; pull request number to follow) exists and is released (live 07.12: ai-most 0.1.36, `ai-playbooks` in the owner's `api-plugins`); `bridge.py` gets its one function and the "no such call" refusal.
Verify: `PYTHONPATH=src python3 -m unittest discover -s tests -t tests -k bridge`, red before 0.1 and green after it.
Done 07.12: `bridge.api` (kinds ok, client, server, refused, usage, old, none) with 10 tests in `tests/test_bridge.py` (`-k Api`) on an extended fake, and 10 mutations in `tools/mutations-playbook-bridge.json`, all killed.

## 1. Stage 1 — read the plan in Mattermost
- [x] 1.1 Spike: the plugin may use the server's database handle on the maintainer's Mattermost; record the answer in `design.md` (Decision 9: yes, `Store.GetMasterDB()`, tables prefixed `aipb_`; read from the plugin API source of v0.6.1, not run against a live 12.1.0 server).
- [x] 1.2 `mattermost-plugin/` skeleton: `plugin.json`, the Go server module, `webapp/main.js` in plain JavaScript, the tables and migrations, the storage interface.
  The tables are a migrations stub; the SQL store comes with 1.4. Health route and storage tests: `go test ./...`
  in Docker, green.
- [x] 1.3 The Docker build: a pinned Go image runs the tests and builds `linux-amd64` and `linux-arm64`, then the tarball with an entry for every directory; no Go on the host.
  `mattermost-plugin/build.sh` (image `golang:1.26.10-bookworm` by digest) and `pack.sh`; `tests/test_plugin_pack.py` checks the directory entries.
  Built and listed 07.12: four directory entries, two binaries, the manifest and `webapp/main.js`.
- [x] 1.4 The publish route and `aipb playbook share`: expanded text, structure, files by content; versions; the shared marker in the playbook folder.
  Done 07.12: the routes `POST /api/v1/playbooks/<name>/versions` (publish; an account the server knows, identity from `Mattermost-User-Id` only) and the reads (list, versions, one version, a file in full, a diff), the PostgreSQL store with migrations behind the storage interface (`mattermost-plugin/pgtest.sh` runs it against a throw-away PostgreSQL in Docker), `aipb playbook share` (`src/aipb/plan_share.py`, marker `shared.json`), 18 tests in `tests/test_plan_share.py`, 14 mutations in `tools/mutations-playbook-shared.json`, all killed.
  The owner of a name and the read rule (Decisions 6 and 7) are in the same routes (`TestPublishNameOwnership`, `TestPublishPersonForTheirOwnBotName`), and the guards of the Go side are checked by `tools/mutate_go.py tools/go-mutations-plugin.json`, all killed.
  Not yet run against a live Mattermost: the plugin is not installed on the maintainer's server.
- [x] 1.5 The page: README, steps, files in full, versions, the line diff; the Mattermost theme with the variable names of ai-plan; the personal dark-theme preference.
  Done 07.12: `mattermost-plugin/webapp/main.js` registers the page at `/plug/ai-playbooks/<name>` (the address the share link returns), the channel header button and the personal theme preference; it reads only the plugin's read routes with the session and puts every server text in as a React child, never as markup; no Agree and no marks.
  The line difference is the server's (`GET .../diff`).
  Changed 09.12: the right-hand panel is gone (it took the place of the thread); the channel header button opens the page in the centre (`/plug/ai-playbooks/`), the product menu entry across the whole window (`/aipb`).
  As of 07.12: 12 Node tests (`mattermost-plugin/jstest.sh`, Node in a pinned Docker image) and 16 mutations (`tools/mutate_js.py tools/js-mutations-plugin.json`), all killed.
- [ ] 1.6 Tests: the vectors for the expanded text (the digest vectors come with stage 2) (`tests/vectors/`, run by Python and Go), the storage of copies once per content, the page against a local Mattermost.
  Done so far: the vectors of the expanded text (`tests/vectors/expanded-text.json`, run by `tests/test_vectors.py` and by `TestExpandedTextVectors` in Go), the copy stored once per content (`TestPublishStoresVersionsAndFilesOnce`).
  Open: the page against a local Mattermost, by the owner, with `mattermost-plugin/manual-check.md`.
Verify: `docker run --rm -v "$PWD/mattermost-plugin:/src" -w /src/server golang:<pinned> go test ./...`
and `PYTHONPATH=src python3 -m unittest discover -s tests -t tests -k shared` — red before the group, green after.

## 2. Stage 2 — agree in Mattermost
- [ ] 2.0 Digest v2 in `plan_source` (paths from the repository root; the executable bit and line ends as git reads them), as its own pull request; a test that the same files under two paths digest the same; re-pin the reference digests (Decision 5).
- [ ] 2.0a The plugin setting that names ai-most's edge account, resolved once to an id and compared by id; the plugin refuses to take any person's act while it is unset; the page and the README state that an edge record does not protect against a press through the API with a person's token nor a session with server admin, and that on a personal install with chat and agents under one OS user stage 2 is a conscious risk (Decision 3, Decision 7).
- [ ] 2.1 The server's own parse of the plan text (a port of `plan_format` and `plan_blocks`) with vectors for the parser and the step fingerprint; the page shows the steps from it.
- [ ] 2.2 The agreement route for bots: `aipb` asks for an edge card in the plan's thread (`aimost confirm --thread <plan thread> --json`, the command block naming the playbook, the version and the digest) and sends the record id through `aimost api`; the plugin checks the record and the card on the server (edge author by id, not deleted, `kind: confirm`, `yes`, no earlier `no`, the card's text hash, the command block built from its own database, the requester a bot that may publish the playbook, the presser not a bot and allowed on this server, the record not used before) and reads the content from its database; the `check` against the plugin's accounts before the card is asked.
- [ ] 2.3 A changed `share` of an agreed playbook: a new version, the old agreement ended, marks carried by the server-computed fingerprint.
- [ ] 2.4 `aipb playbook verify` and the local digest check of every shared `start` against the server's agreement entries; the terminal paths of agreement refused for a shared playbook.
- [ ] 2.5 Tests against a live local Mattermost: a bot sends an agreement with no record, with a record of another playbook or digest, with a record on an edited card, with a record of a press by a bot, with a record on a card a bot drew itself — each refused; the same record sent twice — the second refused; a person's press on a phone — accepted; a changed file after the agreement.
- [ ] 2.6 The standing agreement of autorun on the concept's page (after `playbook-autorun`): the expanded text, includes and files, the bounds, the `check` result and the status; giving and withdrawing are edge cards in the concept's thread checked as in 2.2 (the command block names the concept, `on` or `off`, and the digest); the state written as the CLI verb writes it, through `aimost api` and the records; the verb stays refused from agent, background and print sessions; "agreed by autorun" on runs and start notices in the plan page.
Verify: `PYTHONPATH=src python3 -m unittest discover -s tests -t tests -k shared` and the plugin tests listed in 1.6 — red before the group, green after.

## 3. Stage 3 — the marks
- [ ] 3.0 `playbook-group-actor` is merged (the marks stage builds on it).
- [ ] 3.1 The journal route and the fold in Go under the shared vectors for the fold and the guards; append-only; one transaction for the first `start` of a step with several performers.
- [ ] 3.2 The write rules: the account that is the actor, a person for her own bots, never the reverse; a person's act (`go`, `ok`, `decide`) only with an edge record of her press on a card naming the act, checked as in 2.2 (the local form is `playbook-person-press`); digests computed by the server.
- [ ] 3.3 `aipb` side: shared `start`, `done`, `fail`, `stop`, `take`, `decide` through the server; the offline rule and the late report of a started step; delivery to the next actor stays `aimost inbox put` (the cross-machine wake is Decision 6: a mention by the plugin's bot).
- [ ] 3.4 Mutation lists for the plugin guards and the shared client; a D-entry in `docs/decisions.md`; the README and the skill.
Verify: `python3 tools/mutate.py tools/mutations-playbook-shared.json -p "test_plan_shared.py"` — every line KILL.

## 3a. Stage 3a — runs visible
- [x] 3a.1 The plugin keeps a mirror of each run of a shared playbook: a run (id, playbook, version, started by and when, last event) and its events keyed (run, seq), append-only in both stores; a re-sent event is a no-op, other content under a taken seq is refused (409), a gap is answered with the next seq expected.
  The local journal stays the authority.
- [x] 3a.2 Routes: `POST /playbooks/{name}/runs/{run}/events` (who may publish the name; run id, seq, fields, lengths, ev values and the version checked), `GET /runs`, `GET /playbooks/{name}/runs`, `GET /runs/{run}` (any logged-in account) with the derived state (running, done, stopped, failed), the step in hand, who has it and since when.
- [x] 3a.3 The fold of the steps in Go (`FoldRun`), equal to `plan_store.fold` under the shared vectors `tests/vectors/run-fold.json` (made by `tools/gen-run-fold-vector.py`); the agreement a run is read against is the server's, as in `overlay`.
- [x] 3a.4 `aipb` side (`plan_runs`): every journal line of a shared playbook goes through `bridge.api` with its seq; one run id per journal kept in `run.json`; a failure is one stderr line and never changes a code; the rest is sent on the next append (after a short back-off), on `watch` and on `share`.
- [x] 3a.5 The web part: the runs on the list page and on a playbook's page, the run page at `/plug/ai-playbooks/run/<id>` and `/aipb/run/<id>` (steps with mark, who, when, proof; timeline newest first); no button that decides.
- [x] 3a.6 Mutation lists: `tools/go-mutations-plugin.json`, `tools/js-mutations-plugin.json`, `tools/mutations-playbook-runs.json`; the checks of a live server in `mattermost-plugin/manual-check.md`.
Verify: `python3 tools/mutate.py tools/mutations-playbook-runs.json -p "test_plan_runs.py,test_vectors.py"`, `python3 tools/mutate_go.py tools/go-mutations-plugin.json`, `python3 tools/mutate_js.py tools/js-mutations-plugin.json` — every line KILL.

## 4. The work Mattermost
- [ ] 4.1 The setting `Confirmers` (Decision 12) is implemented and tested; then, by the maintainer's word only, the plugin on the work server with its list set.
Verify: the rule that limits the agreeing accounts has its own test, red before it exists.
