# Design — quiet bot notices

## Context

A plugin post names an actor by resolving a plan's `who` (a login or a role) to a chat account: a bot account gives `@<login>`, a person account gives `@<login>`, an unknown name gives the plain name with "(no bot)".
The same resolution feeds the nudge, the ping, the go card, the request line, the watchdog and reask addressees, the standing and grant notices, the withdraw and cancel notices, and `p.mention` for clock decisions.
In the working chat a mention of a bot wakes its session; when the mention comes from a foreign bot (the plugin's bot), ai-most routes the turn as a peer and the session's harness guard makes the turn read-only — so a notice meant to make a step start blocks that step.

## Decision

1. No post or card text of the plugin SHALL mention a bot account (D103).
   A bot actor — a name that is an active bot account's login or the role of a bot, or a login resolved to a bot account — is shown by the plain login of its bot: no at-sign, markup harmless, no "(no bot)" note (the bot is known).
   A person account is shown as `@<login>`, exactly as before.
   An unknown name is shown as its plain harmless name followed by "(no bot)", as before.
2. The rule lives where a mention is made, not at each post:
   - `actorBook.resolve` (Go) and `who_shown` (Python, `plan_cards.py`): an actor name that resolves to a bot shows the plain bot login, as `botShown`/`dull` defuses it; a person on the plugin shows `@login`, in `aipb` the name as written.
   - `actorBook.loginMention` (a login or role made into mention text: approvers, requester, starter, withdrawer, watchdog and reask addressees, standing and grant roles): a bot login or role resolves to the plain bot login, a person to `@login`, an unknown or unanswered lookup to the plain harmless name.
   - `mentionOf` and `roleList` (notices and digests): a bot account or role is the plain login; never `@all`, `@channel` or `@here`.
   - `p.mention` (clock decisions): the mention token of an account is `@login` for a person and the plain bot login for a bot; the reader of a step stays the person owner of the bot.
   - `clockEnv.approverMentions` precomputes the go reminder's addressees under the run lock with the same `loginMention`, so a decision makes no chat lookup it did not make before.
   - `safeOrderer`/`cardMentions` filters the `Mention` list of every card order (the edge draws `@` for each name it is given): bots, broadcast names `all`/`here`/`channel`, and missing or deactivated accounts are left out; `To` is untouched.
   - Python `at_name` makes a `to:` name in a reminder line: a known bot plainly, a name the chat did not answer or the tool cannot prove is no bot as a defused plain name, and only a name the chat answered is no bot as `@name` (one leading at-sign alive, inner at-signs defused); local actor notices go to the session inbox through `aimost inbox put` and mention nobody.
3. Consequences:
   - A bot actor's session is no longer woken by the plugin's thread posts (the bridge routes only mentions); the actor starts when woken by the owner's or lead's inbox, or on its own turn.
   - The ready notice, the nudges, the ping and the other notices still post as status text with plain actor names, so people see the run in the thread and on the page; human reminders and mentions are unchanged.
   - When the ai-most bridge gains an allowlist for the playbook bot in its peer guard, bot mentions may be brought back by a separate change on the maintainer's word (Out of scope).
