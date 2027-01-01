# Tasks — quiet-bot-notices (the plugin's posts never mention a bot account)

Design: `design.md`, D103 (`docs/decisions.md`).

## 1. The rule in the Go plugin

- [x] 1.1 `actors.go`: `isBotUser` (a bot account or a bot the bot lookup knows), `botShown` (plain harmless login); `actorBook.resolve` shows a bot login and a role's bot plainly with no at-sign and no "(no bot)"; `actorBook.loginMention` turns a login or role into `@login` for a person and the plain login for a bot, a harmless plain name when the lookup does not answer; comment names Decision 103.
- [x] 1.2 `notify.go`: `mentionOf` and `roleList` name a bot by its plain login (never `all`/`channel`/`here`), a person as `@login`.
- [x] 1.3 `clocktick.go`/`clockrules.go`: `p.mention` uses `mentionToken` (plain bot login, `@login` for a person); `clockEnv.approverMentions` precomputes the go reminder's addressees by `loginMention`.
- [x] 1.4 One orderer filters the `Mention` list of every card order (`safeOrderer`/`cardMentions`): bots, broadcast names `all`/`here`/`channel`, missing and deactivated accounts are left out; `To` is untouched; `loginMention` mentions only an active person account and guards broadcast names; `p.mention` dedups by exact token.
- [x] 1.5 The remaining mention sites use the same rule: `gocard.go` (the go card's why and addressees the run waits for), `request.go` (the request line), `lifecycle.go` (the withdraw notice), `waits.go` (the ping), `standingreask.go` (the reask reminder), `watchdog.go` (the ask post), `lang.go` (format strings take the mention already made).
- [x] 1.6 `src/aipb/plan_cards.py`: a bot in `who_shown` is named plainly (no at-sign, no "(no bot)"); a reminder's `to:` name is a known bot plainly or `@name` defused otherwise; `plan_handover.py` posts mention no bot.
Verify: `mattermost-plugin/build.sh`; `cd mattermost-plugin/server && TZ=UTC go test ./...`; `PYTHONPATH=src python3 -m unittest discover -s tests -t tests`.

## 2. Tests

- [x] 2.1 `mattermost-plugin/server/actors_test.go`: bot expectations are the plain login; `TestDisplayAndAuthorityResolveAlike`, `TestTheStillWaitsNoticeNamesTheActorOnce`, `TestAGitPlaybookRoleIsNoBotsNameForAMark` updated; new `TestABotIsNamedPlainlyWhereverALoginBecomesText` and `TestARunRequestedByARoleMentionsNoBotInTheRequestPostOrTheGoCard`.
- [x] 2.2 Go notice and card tests updated to assert no `@` of a bot and still `@` of a person: `actors_owner_test.go`, `clock_example_test.go`, `clock_test.go`, `clock_thread_test.go`, `lifecycle_test.go`, `loop_test.go`, `pause_test.go`, `reask_test.go`, `trigger_test.go`, `waits_test.go` (a bot ping is plain), `watchdog_test.go`, `standing_notify_test.go`; `testdata/presscard-oracle.json` regenerated.
- [x] 2.3 `tests/vectors/actors.json` bot vectors show the plain login; Python `tests/test_plan_actor_names.py` updated with `Reminders`; `tests/test_plan_handover.py` expectations updated.
Verify: `mattermost-plugin/build.sh`; `PYTHONPATH=src python3 -m unittest discover -s tests -t tests`.

## 3. Docs and canon

- [x] 3.1 `docs/decisions.md`: D103 (2027-01-02), amending D34 and D41; `openspec/changes/draft-run/{proposal,tasks}.md` placeholders shifted D104–D108.
- [x] 3.2 `openspec/changes/quiet-bot-notices/`: proposal, design, spec delta (MODIFIED requirements), tasks.
- [x] 3.3 `docs/guide.md`: actor names in notices say the plain login of a bot, never a mention; person mentions stay.
- [x] 3.4 Checks: `bin/reformat-prose --check` on the change and touched docs; denylist grep on the diff; `git status` clean after commit.
Verify: `bin/reformat-prose --check openspec/changes/quiet-bot-notices/ docs/decisions.md docs/guide.md`; `PYTHONPATH=src python3 -m unittest tests.test_glossary tests.test_openspec_shape`.
