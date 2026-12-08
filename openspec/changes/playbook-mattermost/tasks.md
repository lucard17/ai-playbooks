# Tasks — playbook-mattermost

Code starts only after the maintainer's «yes» on this proposal and design and the answers to the open questions in `design.md`.
Stage 2 carries the decision of the ai-most issue #124 taken 07.12 (see Decision 3) and gives the person's acts on edge cards (Decision 7): real on a separate chat server or with sandboxed agents, a conscious risk on the personal local install.
Each stage is its own pull request series and is usable without the next.

## 0. Prerequisites
- [ ] 0.1 Dependency of stage 1 publication: the one new call in ai-most (`aimost api`, Decision 1; ai-most took it, spec first, the owner reads it, then code; pull request number to follow) exists and is released (live 07.12: ai-most 0.1.36, `ai-playbooks` in the owner's `api-plugins`); `bridge.py` gets its one function and the "no such call" refusal.
Verify: `PYTHONPATH=src python3 -m unittest discover -s tests -t tests -k bridge`, red before 0.1 and green after it.

## 1. Stage 1 — read the plan in Mattermost
- [ ] 1.1 Spike: the plugin may use the server's database handle on the maintainer's Mattermost; record the answer in `design.md`.
- [ ] 1.2 `mattermost-plugin/` skeleton: `plugin.json`, the Go server module, `webapp/main.js` in plain JavaScript, the tables and migrations, the storage interface.
- [ ] 1.3 The Docker build: a pinned Go image runs the tests and builds `linux-amd64` and `linux-arm64`, then the tarball with an entry for every directory; no Go on the host.
- [ ] 1.4 The publish route and `aipb playbook share`: expanded text, structure, files by content; versions; the shared marker in the playbook folder.
- [ ] 1.5 The page and the right-hand panel: README, steps, files in full, versions, the line diff; the Mattermost theme with the variable names of ai-plan; the personal dark-theme preference.
- [ ] 1.6 Tests: the vectors for the expanded text (the digest vectors come with stage 2) (`tests/vectors/`, run by Python and Go), the storage of copies once per content, the page against a local Mattermost.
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

## 4. The work Mattermost
- [ ] 4.1 After the answer to open question 1 and by the maintainer's word only: the plugin on the work server.
Verify: the rule that limits the agreeing accounts has its own test, red before it exists.
