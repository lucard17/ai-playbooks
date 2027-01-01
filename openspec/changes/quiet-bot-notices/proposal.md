# Change: quiet bot notices — the plugin's posts never mention a bot account

## Why

The plugin's bot posts run notices into the run's thread and mentions the actors of the run by `@login`, including bots: the ready notice after every mark, the nudge chain, the go reminder, the watchdog post, the stand and lapse notice, the cancel and withdraw notice, the ping and the request line.
In the working chat an ai-most session of a bot is woken by a mention of its bot, and a mention of a bot by a foreign bot (the plugin's bot) is routed as a peer turn; the harness guard of that session then marks the turn read-only, blocking the very step the notice asks for.
The server-side plugin cannot deliver into a session's inbox (it is a local file on the role's machine), so the fix is that the plugin's notices stop mentioning bot accounts (D103, amending D34 and D41).

## What changes

- No post or card text of the plugin SHALL mention a bot account (`IsBot` or a bot the plugin's bot lookup resolves); a bot actor is named by the plain login of its bot, with no at-sign and no "(no bot)" note, and every name is shown markup-harmless.
- Mentions of people (the owner, the approvers, the people of a step, the person who requested a run, a person who pressed or pinged) stay as they are: the plugin shows a person account as `@login`.
- The rule lives at the central places where a login becomes mention-capable text: resolution of an actor name, resolution of a login or role to a mention, the mention list of a clock decision, and the one orderer that filters a card's mention list; the Python local tool's thread posts never mention bots either.
- OpenSpec delta: MODIFIED requirements of the playbook spec that speak about actor names, mentions, nudges, notices and cards.

## Out of scope

- Delivery of a notice into a session's inbox or a mention allowlist for the playbook bot in the ai-most bridge (a separate change on the maintainer's word; mentions of bots could then come back).

## Impact

- Specs: `playbook` — MODIFIED: "Actors are shown by the chat login of their bot"; "The performer of a name is the account the post shows"; "A step that went stale is asked about at once, and only a person ends the run"; "A standing agreement has a term, lives on cards in the playbook's thread and has its own page"; "An edit that ends a standing agreement asks again at once, with one card per playbook and one reminder"; "A grant lets a role run a set of playbooks for a term and has its own page"; "A run that waits for its go is withdrawn by the bot that asked for it"; "The actor of a step may pause its reminders for a while".
- Code: Go `mattermost-plugin/server/` — `actors.go` (`botShown`, `isBotUser`, `actorBook.resolve`, `actorBook.loginMention`), `notify.go` (`mentionOf`, `roleList`), `clocktick.go` (`p.mention`, `mentionToken`), `clockrules.go` (`clockEnv.approverMentions`), `gocard.go`, `request.go`, `lifecycle.go`, `waits.go`, `standingreask.go`, `watchdog.go`, `lang.go`; Python `src/aipb/plan_cards.py` (`who_shown`, `at_name`, the reminder line).
- Tests: Go `actors_test.go` (new `TestABotIsNamedPlainlyWhereverALoginBecomesText`, `TestARunRequestedByARoleMentionsNoBotInTheRequestPostOrTheGoCard`), updated actor, clock, lifecycle, loop, pause, reask, trigger, waits, watchdog, standing and press-card tests and `testdata/presscard-oracle.json`; shared vectors `tests/vectors/actors.json`; Python `tests/test_plan_actor_names.py` (new `Reminders`), `tests/test_plan_handover.py`.
- Docs: `docs/decisions.md` D103; `docs/guide.md` (actor names in notices).
