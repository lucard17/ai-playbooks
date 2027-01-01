# Playbook — delta for `quiet-bot-notices`

## MODIFIED Requirements

### Requirement: Actors are shown by the chat login of their bot
A post of the playbook that a person reads in the chat and names an actor — the markdown post of the plan (who of each step), the head of the plan's thread, a stop or overdue notice, a reminder, the curator's lines "step … done by …", and the plugin's own posts ("ready now", "still waits for", a ping, the announcement of a started run, a cancel, a withdraw, a stand, a watchdog ask, a go reminder, a request line and a standing agreement or grant notice) — and a card text of the plugin SHALL NEVER mention a bot account: a bot actor (a name that is a bot's login or the role of a bot) SHALL show as the plain login of its bot, with no at-sign and no "(no bot)" note (Decision 103: a mention of a bot by the plugin's bot makes ai-most's bridge route the turn as a peer and the harness guard of the session mark that turn read-only, blocking the very step); a person account on the plugin side SHALL show as `@<login>` (a mention); an actor that is neither a bot nor a person SHALL show as its name followed by "(no bot)" (the curator's line leaves such a name as written, with no note).
Where `aipb` cannot read the registry it SHALL show the names as written, with no note.
The order SHALL be the same on both sides: a name that is exactly an active bot's login (`aipb`: a login of the registry; the plugin: an active bot account), else the role of a bot (`aipb`: a file of the registry; the plugin: the single active bot whose login is `<prefix>-<name>` with no `-` in the prefix) — both SHALL show the plain login of the bot, never a mention — else a person (`aipb`: a name of `playbook.people` as written, with no mention and no note; the plugin: an active person account as `@<login>`), else "(no bot)".
When a role has two bots in the chat (`alice-deployer` and `deployer`) both sides SHALL show the bare role's bot, `deployer` (plain, no at-sign): `aipb` asks the chat for the exact name first and the owner's `<owner>-<role>` second.
`aipb` SHALL ask the chat whether a candidate login is a bot (`aimost who <login>`, as the role the tool posts as, so the timer pass asks too): a row counts only in the shape of a bot's row, so a person whose name or nickname says `[bot]` is not one; a candidate the chat does not know SHALL NOT be shown as a bot, and a chat that did not answer SHALL leave the plain name, with no "(no bot)".
The match SHALL be case-sensitive and the names stripped of ASCII white space once.
What stays different: `aipb` cannot know the person accounts of the server, and it uses only the prefix of this machine's own connection (a bot of another owner is not guessed).
The shown form SHALL be for display only: the plan, its digest, the agreed text, the agreement card, the journal, and the hash of the posted plan (a repeated ask does not post again because a bot appeared) keep the names as written; the shown login is the account that may mark the step (the next requirement).
`aipb` SHALL take the logins from the names of the files of the default connection's `bots/` directory of ai-most and the connection's `OWNER` (login `<owner>-<role>`, a role already starting with `<owner>-` not prefixed twice); no other key of the connection is used and no token file is opened.
A real mention SHALL come only from a person's account on the plugin side (the approvers, the owner, the people of a step, a person who asked for a run, a person who pressed or pinged); no bot account SHALL ever be mentioned (Decision 103), and `aipb`, which cannot know person accounts, mentions nobody.
Every mention list a card order carries to the edge SHALL be filtered at the one orderer (bots, broadcast names `all`, `here` and `channel`, missing and deactivated accounts are left out; `To`, who may press, is not touched).
Every other name SHALL be shown with its at-signs defused by the function that shows it (the markdown post also escapes markdown, and the plugin does so for a name with no bot), so a plan's name can mention no one else, and a name that fits two bots SHALL mention neither and show "(no bot)".

#### Scenario: a role is its bot
- **WHEN** a step's who is `devops-2` and the owner of the connection is `alice` with a bot of that role
- **THEN** the markdown post shows `alice-devops-2` (plain, no at-sign) after the step name

#### Scenario: no bot
- **WHEN** a step's who is `tool-x`, which has no bot
- **THEN** the post shows `tool-x (no bot)`

#### Scenario: a hostile name
- **WHEN** a step's who is `devops @mallory`
- **THEN** no post (markdown post, thread head, stop, overdue, reminder) mentions `@mallory`: the at-sign has its zero-width space and the name carries "(no bot)"

#### Scenario: the plugin finds the bot of a role, and only of that role
- **WHEN** a step's who is `builder`, no account has that name, and exactly one bot is called `zed-builder`
- **THEN** the "ready now" post names `zed-builder` plainly (no at-sign); with two such bots it shows `builder (no bot)`, and the bot `zed-alice-builder` is never the bot of `builder`

#### Scenario: a person
- **WHEN** a step's who is a person's account on the plugin, or a name of `playbook.people` in `aipb`
- **THEN** the plugin shows the person as `@<login>` (a mention), and `aipb` shows the name as written with no mention

#### Scenario: no bot is ever mentioned
- **WHEN** a plugin run names a bot actor or a role that has a bot in a ready notice, a nudge, a ping, a cancel, a stand, a watchdog post, a go card or a request line, and a person as an approver
- **THEN** every post and card text names the bot by its plain login with no at-sign, and only the person is mentioned as `@<login>`

#### Scenario: the digest is unchanged
- **WHEN** the plan is posted with the bots shown
- **THEN** the plan's steps hold the names as written, the digest is the same, and the hash that decides whether the posts are sent again is the same with or without bots
Test: `tests/test_plan_actor_names.py` (Registry, Shown, Reminders, InThePost, TheChatKnowsTheBot, SharedVectors), `tests/test_plan_handover.py`, `tests/test_plan_md.py` (the repeated ask); `mattermost-plugin/server/actors_test.go` (TestActorsAreShownByTheLoginOfTheirBot, TestABotIsNamedPlainlyWhereverALoginBecomesText, TestARunRequestedByARoleMentionsNoBotInTheRequestPostOrTheGoCard, TestTheActorVectors), `actors_owner_test.go`, `clock_test.go`, `clock_thread_test.go`, `waits_test.go`, `watchdog_test.go`, `lifecycle_test.go`, `trigger_test.go`, `standing_notify_test.go`, `reask_test.go`, `presscard_test.go`

### Requirement: The performer of a name is the account the post shows
The plugin SHALL resolve a name of a step's `who:` or an autorun's `by:` once and in the order of the display (one `@` in front is the login's own; the match is byte-exact): the active account of exactly that name, else the single active bot whose login is `<prefix>-<name>` with no `-` in the prefix; with several such bots, none.
That account SHALL be the performer of the step and the bot that may ask for the run, and the login the posts show SHALL be that account.
Where the playbook has an owner, only the bots of the owner (the account that owns the name of the playbook, and the bots she owns: the rule of `mayPublish`) SHALL count as the bot of a role: a bot of the same role that another owner holds SHALL neither take the step nor block it, an exact account that is a bot of another owner SHALL not be a performer, and a person who is not the owner SHALL not take the step of a role of which the owner has a bot.
A lookup that failed SHALL leave the name unresolved (the mark is refused as busy, the autorun does not match).
The match SHALL be case-sensitive, so a name written in capitals matches no account.
A playbook read from git has no owner who is a person, and its names count all bots.
The command a post gives to start a step SHALL be `aipb playbook start <run-id> <step>` for a run the plugin made and `aipb playbook start <playbook> <step>` for a run the tool began and the plugin adopted.

#### Scenario: the owner's bot of a role marks
- **WHEN** a playbook of alice names `devops` and alice owns the bot `alice-devops`
- **THEN** that bot may start, finish, fail, take and stop the step, and so may alice as its owner

#### Scenario: a bot of another owner is no performer
- **WHEN** the same playbook is read and sam owns the bot `sam-devops`
- **THEN** that bot and sam are refused the step; and when `alice-devops` exists too it still marks (it is not blocked), and a bot made after the agreement takes nothing

#### Scenario: two bots of the owner's role fit nobody
- **WHEN** alice owns `alice-devops` and `ci-devops`
- **THEN** neither marks the step of `devops`; a deactivated bot does not count and does not block

#### Scenario: a name taken by another account
- **WHEN** a bot of sam, or a person who is not the owner, is named exactly `devops` and alice owns `alice-devops`
- **THEN** that account does not take the step of the role, and the post shows `alice-devops` (the plain login of the bot, no at-sign)

#### Scenario: an autorun by role
- **WHEN** an autorun block lists `builder` and sam's `sam-builder` asks for a run of alice's playbook
- **THEN** it is refused, and alice's `alice-builder` is not blocked by it

#### Scenario: an adopted run's hint
- **WHEN** the plugin posts what is ready for a run the tool began locally (an id of sixteen hex digits)
- **THEN** the command given names the playbook, not the local id
Test: `mattermost-plugin/server/actors_owner_test.go`, `actors_test.go`, `trigger_role_test.go`

### Requirement: A step that went stale is asked about at once, and only a person ends the run
A plugin run that is running and not stood SHALL be asked about when its step in hand, taken or not, has had no mark for the step's own `within:`, else for the plugin setting `StepStaleAfter` (a whole number of hours or days from 1h to 90d, 24h by default; any other value SHALL give 24h and a line in the log); the count SHALL begin at the latest of the moment the step became current in its round, the go of the run (and its leaving the queue) and the opening of the step's not-before window, which the role's own marks of the step, the marks of other steps, a retry of the step after its own failure and a pause of its reminders SHALL NOT move.
On the tick that sees it the plugin SHALL post once in the run's thread, mentioning the starter and the approvers who are confirmers and naming the actors of the step plainly (a bot is never mentioned, Decision 103), and SHALL order one ask card to those approvers with the options keep waiting, postpone for 1h, 4h, 1d, 3d or 7d, and end the run; no page SHALL have a button that decides.
Keeping waiting SHALL give a new deadline of the same span from the press, a postpone SHALL bring the question back after its term, and ending the run SHALL cancel it as a person's cancel does, with the reason "ended by @<login> on the watchdog card"; a press by a person who is not both an approver of the playbook and a confirmer SHALL change nothing, and a press on the card of a step that moved on SHALL close the card and change nothing.
The card SHALL live `min(StepStaleAfter, 3d)`; with no answer the next ask SHALL come three days after the previous one, at most one card SHALL be open for a run, from the third ask the post SHALL also go into the channel of the setting `RunChannel` with a link to the thread, and from the sixth ask the gap SHALL be a week, so that the runs channel hears it once a week until a person presses; when nobody can be asked the runs channel SHALL be told at once, naming why, and the try SHALL count as an ask that lapsed.
Another step in hand or a new round SHALL close the open card, and an answer SHALL begin the count again; a hold on one step SHALL NOT silence another.
The card SHALL be in the waits list as `expects: watchdog`.
A stale run that the plugin only mirrors SHALL get no card, and SHALL be shown as abandoned (`abandoned: true`, the badge "abandoned"); nothing SHALL be written to it.
`aipb playbook check` SHALL warn, and not refuse, for a step with no `within:`.

#### Scenario: a step past its within
- **WHEN** a started step with `within: 2h` has had no mark for two hours
- **THEN** the thread has one post that mentions the starter and the approvers and names the actor plainly (no bot is mentioned), and the approvers have one ask card; more ticks add neither

#### Scenario: keep waiting
- **WHEN** a confirmer presses "keep waiting"
- **THEN** the card is closed, nothing is asked until the same span has passed again, and the count begins again

#### Scenario: nobody answers
- **WHEN** two cards lapse with no press
- **THEN** the third ask comes three days after the second and its post is also in the runs channel

Test: `mattermost-plugin/server/watchdog_test.go` (TestWatchdogAsksAtOnceWhenTheStepIsPastItsWithin, TestWatchdogAStepWithNoWithinIsStaleAfterStepStaleAfterTwentyFourHoursByDefault, TestWatchdogStepStaleAfterIsReadAsStaleAfterIsAndABadValueGivesADay, TestWatchdogAReadyStepNobodyTookIsStaleToo, TestWatchdogAsksOnceNotOnEveryTick, TestWatchdogKeepWaitingGivesANewDeadlineOfTheSameSpanAndTheCountBeginsAgain, TestWatchdogPostponeBringsTheQuestionBackAfterTheLadderTerm, TestWatchdogEndTheRunCancelsItWithTheReason, TestWatchdogAMarkClosesTheCardAndTheCountBeginsAgain, TestWatchdogNoAnswerAsksAgainAfterThreeDaysAndTheSecondLapseIsLouder, TestWatchdogOnlyOneCardIsOpenForARun, TestWatchdogARunThatStandsIsNotItsConcern, TestWatchdogAPressByAnApproverWhoIsNotAConfirmerIsRefused, TestWatchdogAMirrorRunIsAbandonedInTheViewAndGetsNoCard), `mattermost-plugin/webapp-test/main.test.js` (a stale run the plugin only mirrors is shown as abandoned, the waits list names the watchdog card), `tests/test_plan.py` (WithinWarning)

### Requirement: A standing agreement has a term, lives on cards in the playbook's thread and has its own page
A concept's `tags:` header line SHALL name its tags: comma-separated names (`^[a-z0-9][a-z0-9_-]*$`, at most 16) on the first lowercase header line, empty when there is none; the names are part of the concept's text and its digest, a bad name, a repeat and more than 16 are refused by `check`.
The `term:` of the `autorun:` block SHALL be the longest term of the standing agreement; the ladder of shorter options is the same in the tool and the plugin (`tests/vectors/standing-terms.json`): each step strictly shorter than `term:` and the full `term:` as the last option (`rec`), each short option ending by itself and the full one being the whole term of the playbook's text; with fewer than two options the agreement is asked on a confirmation card that names the term.
The consent card (`on`) and the withdraw card (`off`) of a standing agreement SHALL be ordered by the plugin's bot in the playbook's thread through `POST /api/v1/playbooks/{name}/standing/card` with `{"state": "on"|"off", "thread": "<post id>"}`; the route SHALL check the bot, the publisher, the latest version and its block, and keep the card row (`card, playbook, digest, state, thread, channel, at`).
The consent ask card SHALL carry the ladder as its options and its answer record; a confirmation consent card SHALL name the term when there is one; the withdraw card SHALL be an ask card (not a confirmation card) with two options named by their words — `keep the agreement` first and recommended (`rec` 1) and `withdraw the agreement now` second — its context the withdraw line `standingLine(name, "off", digest)` and a question line, its one part naming who gave the agreement now, the term and until and what each answer does, and its `explain` the meaning of each answer; the press of the consent card SHALL be accepted only from a person who is an approver and confirmer of the version, the press of the withdraw card from any Confirmer (while the setting Confirmers is empty, from an approver, as for the go card), only on the card the plugin ordered for the current digest, and only for an option the concept gives now — otherwise the card is closed and the thread says the concept changed.
On `on` the plugin SHALL keep the agreement with the chosen term (`term_secs`) and close the other consent cards; it SHALL order no withdraw card (D82), and SHALL post in the thread, as its first line, the roles of the block's `by:` by the plain login of their bots (each once, never a mention; a role with no bot the server knows in plain words with no at-sign; never `@all`, `@channel` or `@here`) saying what they may do now, then who gave it, the term, until when, how to withdraw it (`aipb playbook autorun-ask <name> off`) and the link of the permission page, and resume waiting runs.
The withdraw ask card SHALL be ordered only through the card route with `off` or through `POST /api/v1/permissions/{id}/withdraw-request`, which a person who may press it asks from the permission page ("Request withdraw"; the page decides nothing): in the agreement's own thread (its consent or withdraw card's, else any other card's), addressed as the card route addresses it, with `TTL` `min(until - now, one week)` (one week without a term), one open withdraw card at a time by this route (a second request is 409 naming the open one; the agent's card route does not check it), refused with 403 before the id is looked at for a stranger or a bot, a 400 for a body that is not `{}`, and refused for an agreement that is not active or one with no known thread (409); its id SHALL be kept in the agreement (`withdraw_card`), and the page view SHALL carry `may_withdraw` and `withdraw_open_card`.
The consent card of a standing agreement SHALL say in plain words what it gives: the roles, the limit as a sentence ("up to 4 runs in 7 days", "no limit"), and in "Stays the same" and in its step whether a go card is kept, by the go the request path gives the runs (the block's `go: none`, else the `Go:` header of the concept the run is assembled from, not of the uploaded text): with none "a run of <roles> begins by itself, without a go card", otherwise "every run still waits for the go of an approver"; the digest SHALL be only in the command block, which stays `standing playbook <name> on digest <digest>`; the card of a grant SHALL name the playbooks of the set that begin without a go card (D84; Test: mattermost-plugin/server/standing_cardtext_test.go TestTheCardReadsTheGoFromTheConceptTheRunIsAssembledFrom, TestAGrantItemIsReadFromTheVersionItNamesAndAnItemThatCannotBeReadRefusesTheCard, TestTheGrantKeepsNeverDropsNamesSilently, TestTheGrantSaysTheFullListInWhyWhenItFitsAndDoesNotCallTheOthersWaitingWhenThereAreNone, TestTheWordsOfTheCardArePlain, TestTheStayThePartFollowsTheGoTheRunsReallyGet, TestTheStandingCardSaysTheLimitInWordsAndKeepsTheDigestInTheCommandOnly, TestTheStandingAskCardTextFollowsTheEffectiveGoToo, TestTheGrantCardNamesThePlaybooksOfTheSetThatBeginByThemselves, TestTheGrantConfirmCardSaysWhichRunsBeginByThemselves).
The roles named in a post SHALL be resolved as the authority check of a request resolves them (only a bot that check accepts is named by its bot's plain login, never a mention; any other name in plain words; Decision 103).
A withdrawal of the agreement, by the withdraw card or by an edit of the concept, an include or a file, SHALL be told in the agreement's thread with the same first line saying that the roles may no longer ask for runs (D82).
An answer of `keep the agreement` on the withdraw ask card SHALL change nothing, forget the card row and say in the thread who kept it; an answer of `withdraw the agreement now` SHALL withdraw the agreement (`withdrawn_why` names the card's presser), close the playbook's cards and say so in the thread, and with no active agreement it changes nothing; a withdraw ask card whose question, context, options, explanations or recommendation does not match the recomputed spec SHALL give nothing, and an old confirmation withdraw card SHALL still be accepted on its confirmation record.
The route `POST /api/v1/playbooks/{name}/standing` (a bot's press record without a plugin card) SHALL NOT exist and SHALL answer as any unknown route; `aipb playbook autorun-ask <name> [off]` SHALL post only to the card route and tell what the card does.

Test: mattermost-plugin/server/consent_answers_test.go TestTheOldStandingRouteIsGone, TestStandingIsWithdrawnByAnyConfirmerNotOnlyAnApprover, TestStandingGivingCardIsPressedByAnApproverWhoConfirmsNotByAnyConfirmer

Migration 16 SHALL add `aipb_standing.id`, `term_secs`, `withdraw_card`, the table `aipb_standing_card` and `aipb_run.standing_id`; `GET /api/v1/playbooks/{name}/standing` SHALL carry `status` `active | expired | withdrawn | none`, `term_secs`, `term`, `until` and every row's `id` and state in `history`; an expired row SHALL be closed when the same digest is given again, and `ErrStandingGiven` SHALL hold only for an active agreement.
An agreement SHALL end by itself when its term is over and SHALL read as `expired`; a mark of a run begun under it SHALL then be refused with 409 `agreement-ended` ("…has expired (term %s): a person gives it again"), and a new agreement of the same digest SHALL let later marks pass; withdrawal keeps the same refusal with "…was withdrawn".
A run of a concept whose block says `go: none` and that began without a go card SHALL take its mandate from the current agreement of its version's digest whose `id` is the run's `standing_id`, naming it in `why`; an expired or withdrawn agreement SHALL refuse the mandate.
The plugin SHALL keep `standing_id` of a run begun under an agreement, the `go-pressed` line of a run without a go card SHALL carry `why` naming the agreement, by, term and until (or `Go: none`), and `GET /api/v1/permissions/{id}` SHALL return the agreement and its runs; the page `/plug/ai-playbooks/permission/<id>` SHALL show them, the run page SHALL link the agreement of its run and the playbook page's agreement section SHALL link every standing agreement of its history.

#### Scenario: the term is read and the card offers shorter terms
- **WHEN** a concept has `term: 12h` and a person orders the agreement card, chooses an option or presses the withdraw card, and the option or the text does not match the ladder of the concept now
- **THEN** the ask card offers `30m, 1h, 2h, 4h, 8h, 12h` with the last as `rec`, the chosen term is kept and the withdraw card lives `min(until - now, one week)` when it is ordered on request; a changed option or a changed digest is refused and the thread says the concept changed
Test: `mattermost-plugin/server/standingcard_test.go` TestStandingCardConfirmGivesTheAgreementTheWithdrawCardIsOrderedOnRequestAndItWithdraws, TestStandingCardAskChoosesTheTermFromTheLadderAndTheWithdrawCardLivesThatLong, TestStandingCardAskRefusesATermThatTheCardChanged, TestStandingWithdrawAskCardKeepsTheAgreementOnOptionOne, TestStandingOldConfirmWithdrawCardStillWithdraws, TestStandingWithdrawAskCardRefusesATamperedSpec, TestStandingCardRouteNeedsABotThatMayPublishAndAThread; `tests/test_vectors.py` StandingTerms; `mattermost-plugin/server/autorun_test.go` TestStandingTermOptionsVectors

#### Scenario: a term ends and the agreement is given again
- **WHEN** the term of an agreement is over, a run begun under it marks a step, and a person gives the same digest again
- **THEN** the status is `expired`, the mark is refused with 409 `agreement-ended` naming the term, and after a new agreement on a new card the mark passes
Test: `mattermost-plugin/server/standingcard_test.go` TestStandingATermEndsByItselfAndTheAgreementIsGivenAgainOnANewCard, TestStandingExpiredMidRunStandsAndAnewStandingLetsItGo

#### Scenario: the old route is gone
- **WHEN** a caller posts to `/api/v1/playbooks/{name}/standing`
- **THEN** it answers as any unknown route and nothing is given; only the card gives the agreement
Test: `mattermost-plugin/server/standing_notify_test.go` TestAConfirmerRequestsTheWithdrawCardOfAStandingAgreementFromItsPage, TestTheWithdrawCardAskedForLivesTheRestOfTheTermOrAWeek, TestAPersonOrABotOfAnotherOwnerNamedInByIsNamedPlainly, TestSeveralRolesAreJoinedByCommasAndTheTextIsPlural, TestGiveStandingPostPointsToTheRequestButtonAndTheCommand, TestAnEditWithdrawalIsToldInTheAgreementsOwnThreadBeforeAnyOtherCardsThread, TestAnEditWithdrawalFindsTheThreadOfTheWithdrawCardWhenTheConsentCardIsGone, TestAnEditWithdrawalNamesTheRolesOfTheVersionOfTheAgreementsDigest, TestStandingGivePostMentionsEveryRoleOfByOnceAndSaysWhatTheyMayDo, TestStandingGivePostNamesARoleWithNoBotPlainly, TestStandingGivePostSaysHowToWithdrawAndOrdersNoWithdrawCard, TestStandingWithdrawnByAnEditMentionsTheRolesInTheThreadOfTheCard, TestStandingNotesSpeakRussianToo, TestARoleNamedLikeEveryoneIsNeverMentionedAsEveryone; `mattermost-plugin/server/consent_answers_test.go` TestTheOldStandingRouteIsGone; `tests/test_plan_request.py` AskStanding

#### Scenario: the mandate, the journal and the permission page
- **WHEN** a listed role's run of a concept with `go: none` and a standing agreement is running and a person opens its permission page and its run page
- **THEN** the mandate covers the step's command naming the agreement, the run keeps `standing_id`, its `go-pressed` line names the agreement, the page `/permission/<id>` and `GET /api/v1/permissions/{id}` show it and its runs, and a bad or unknown id is 400 or 404
Test: `mattermost-plugin/server/mandate_test.go` TestMandateFromTheStandingAgreementOfAGoNoneRun; `mattermost-plugin/server/standingcard_test.go` TestStandingRunRemembersTheStandingAgreementAndThePermissionPageShowsItsRuns; `mattermost-plugin/webapp-test/main.test.js`; `tests/test_plan_links.py` Standing, `tests/test_plan_autorun.py` Standing, `tests/test_plan_trigger_format.py` Tags

### Requirement: An edit that ends a standing agreement asks again at once, with one card per playbook and one reminder

A new version through the publish route or the git import (every caller of `withdrawStanding`) that ends an ACTIVE standing agreement SHALL order the consent card (`on`) of the new version at once, in the thread where the withdrawal is told; an expired or by-hand withdrawn agreement SHALL order nothing.
One post, not two: the consent card SHALL be drawn first and then one message SHALL be posted in that thread: it SHALL say that the new card is above with its link (`permalink`) and the link of the diff between the agreed version and the new one (`?v=<new>&from=<agreed>&open=changes` of the playbook page when the site is known), or, when no card was ordered, say in words why (nobody can press it, the block cannot be read, no block any more, or the draw failed) and what to run (`aipb playbook autorun-ask <name>`); when the re-ask order insert loses to another call, the post SHALL instead say in one sentence that a card for the playbook was just ordered by another call and that the open card is the one `aipb playbook autorun-ask <name>` gives back (not that no card was ordered).
A failed draw SHALL never fail the publish and SHALL not promise a card.
One card per playbook: a second edit while an open consent card exists SHALL close it (and finish its order) and order the card of the newest version — the trigger is an active agreement ended OR an open consent card closed (there is no active agreement then); an edit to a digest that has an active agreement SHALL order nothing.
The read-decide-write of the publish/edit, its re-ask and the card route SHALL be serialized per playbook (a lock in the process); a late withdrawal of an older version SHALL do nothing when a newer version exists; the order row of the card SHALL be inserted before the card row, and a drawn card whose order insert loses SHALL be closed, with nothing kept (`409`, or the open card with `200 existing: true` when it can be read).
`POST /api/v1/playbooks/{name}/standing/card` with `state: on` while an open consent card of the same digest exists SHALL answer `200` with that card and the same fields (`playbook, state, card, link, digest, term_secs, term`) and `existing: true`, ordering no second card; a new card answers `existing: false`.
`aipb playbook autorun-ask <name>` SHALL say that a card of the same digest is open already and link it.
The card SHALL be ordered after the version is stored, with no network call under a store lock.
`min(2 h, half the card's life)` after a consent card was ordered (one hour for the default two-hour card, two hours for a card of four hours or more), if it is still open and its digest is not agreed, the plugin SHALL post once in the same thread a reminder mentioning the approvers the card was addressed to and naming the roles of `by:` (as `roleList` resolves them: the plain login of each bot, never a mention; Decision 103), with a link to the card; never a second reminder for the same card.
The state SHALL be kept in the ordered cards (`standing-ask`, `standing-remind`) without a migration, so it survives a restart, and the reminder SHALL be claimed in the store so that two nodes do not post twice.
An order of kind `standing-ask` whose card row is not inserted yet SHALL be skipped for a short grace (5 minutes) and finished only when older, so a tick between the two writes does not kill the reminder of a live card.
A pressed, closed or expired card, or an agreed digest, SHALL get no reminder.
Nothing is agreed without the press (Decision 7).
The plugin's phrases SHALL be in both languages (`Lang`).

#### Scenario: an edit ends the agreement and asks again at once
- **WHEN** the standing agreement of a concept is active and a new version changes the concept, an include or a file (published or imported from git)
- **THEN** the old agreement is withdrawn, the consent card of the new version is ordered in that thread, one post tells the roles, says the new card is above with its link and the diff link (or why there is none and what to run), and no run passes until a person presses it; the git import does the same, a late older withdrawal and concurrent publishes leave the newest card and its post
Test: `mattermost-plugin/server/reask_test.go` (TestAnEditThatEndsAnActiveStandingOrdersTheNewCardAtOnceInOnePostWithTheDiffLink, TestAnEditOrdersNothingWhenTheAgreementIsExpiredOrWithdrawnByHand, TestASecondEditWhileTheReaskCardIsOpenClosesItAndOrdersTheNewestVersion, TestAutorunAskOnGetsTheOpenCardBackAndTheCliLinksIt, TestAnEditThatCannotOrderTheCardSaysWhyAndWhatToRunAndStillPublishes, TestTheReAskNotesSpeakRussianToo, TestTwoConcurrentPublishesLeaveTheNewestVersionWithItsCardAndItsPost, TestTwoConcurrentStandingCardOpenRequestsOrderOneCard, TestACardWhoseOrderInsertLosesIsClosed, TestAReaskWhoseOrderInsertLosesSaysACardWasJustOrdered, TestAnOlderVersionWithdrawDoesNotDisturbTheNewestCard, TestTheGitImportOrdersTheReAskCardAndPostsOneMessage); `tests/test_plan_request.py` (AskStanding.test_an_open_card_of_the_same_digest_is_got_back_and_the_cli_links_it); `tools/go-mutations-plugin.json`, `tools/mutations-playbook-plugin-run.json`

#### Scenario: one reminder before the card ends
- **WHEN** a consent card stays open `min(2 h, half its life)` after it was ordered (one hour for the default two-hour card, two hours for a card of four hours or more), across a restart or seen by two nodes
- **THEN** one post in its thread mentions the approvers it was addressed to and names the roles of `by:` plainly (no bot is mentioned) and links the card, never a second; a pressed, closed or expired card or an agreed digest gets none
Test: `mattermost-plugin/server/reask_test.go` (TestTheReAskCardIsRemindedOnceAfterTwoHoursToApproversRolesAndTheCard, TestTheReAskCardWithTheDefaultLifeIsRemindedAfterHalfItsLife, TestTheReminderWaitsForACardRowInsertedAfterItsOrder, TestAnOldOrderWhoseCardRowNeverAppearsIsFinished, TestTheReAskReminderIsNotSentForAPressedClosedOrExpiredCard, TestTheReAskReminderSurvivesARestartAndTwoNodesPostOnce); `tools/go-mutations-plugin.json`

### Requirement: A grant lets a role run a set of playbooks for a term and has its own page

A grant SHALL give a role (the username of the role's bot) the right to start autorun runs of a set of playbooks for a term, above the standing agreement of one playbook: a set is a folder (`folder`: `path.Match(value, SourcePath)` of the latest version; a non-git playbook never matches), a tag (`tag`: exact match in the `tags:` of the latest version's concept) or a list of names (`names`: at most 32, trimmed, sorted), and only unarchived playbooks with a latest version and a readable `autorun:` block are in it.
At the time the card is ordered the server SHALL snapshot the set — each playbook's name, latest concept digest and title — and keep the snapshot's digest (`set_digest`, sha256 of the sorted `name:digest` lines) on the card and in its spec; a grant SHALL cover a playbook only while the latest digest equals the snapshot item, so an edit withdraws the grant (D77) and a playbook that appears later is not covered.
`POST /api/v1/grants/card` with `{"state": "on"|"off", "role", "kind", "value", "term", "thread", "grant"}` SHALL be accepted only from a bot, and for `on` only from the role's own bot (`u.Username == role`); `term` SHALL be a duration `^[0-9]+[mhd]$` from 1 second to 7 days; an empty set SHALL be 409, a duplicate active grant of the same selector SHALL be 409, and the consent card SHALL go to the Confirmers who are on the `Approvers:` line of every playbook of the set (sorted; none is 409 "nobody may give this right: no confirmer approves every playbook of <kind>:<value>"), the withdraw card to every Confirmer.
The consent card SHALL be a confirmation card or an ask card whose options are the term ladder of the term (`tests/vectors/standing-terms.json`), its command line SHALL be `grant playbooks to <role> <kind>:<value> term <label> set <set_digest[:12]>` (withdrawal: `withdraw the grant of playbooks to <role> <kind>:<value> grant #<id>`, `tests/vectors/grant-lines.json`), and its `TTL` SHALL be `cardTTL()` with `Agreement: true`.
A press of the consent card SHALL count only from a Confirmer who is on the `Approvers:` line of every playbook version in the snapshot (logins compared in lower case; a version with no such line falls back to its owner, as for the standing agreement), and its refusal SHALL say "<login> is not among the approvers of playbook <name>" for the first playbook by name that lacks the person; the press of the withdraw card SHALL count from any Confirmer.
A press SHALL be accepted only from a person who is a Confirmer, on the card the plugin ordered with the unchanged ask fields or confirmation record; before giving, the server SHALL recompute the snapshot and compare it with the card's `set_digest` — a changed set closes the card, says in the thread that the set changed and gives nothing.
On `on` the plugin SHALL keep the grant with its snapshot items, close the selector's other cards, order no withdraw card (D82) and post in the thread, as its first line, the role by the plain login of its bot (once, never a mention) saying what it may do now, then the right, its giver, term, until, how to withdraw it (`aipb playbook grant-ask --off <id> --thread <the grant's thread>`, with the real thread) and the grant page link; the withdraw ask card (`TTL` `min(term, one week)`) whose context is `withdrawGrantLine(role, kind, value, id)` and a question, whose one part names the right, its giver, term, until and set, and whose two options are `keep the grant` first and recommended (`rec` 1) and `withdraw the grant now` second with the pair of explanations, SHALL be ordered only by `grant-ask --off` (the give post names it with the real thread) or by `POST /api/v1/grants/{id}/withdraw-request`, which a Confirmer asks from the grant page ("Request withdraw"), with the same rules as for a standing agreement, and the page view offers it (`may_withdraw`) only while `Confirmers` names someone (own thread, one open card, `TTL` `min(until - now, one week)`, `may_withdraw` and `withdraw_open_card` in the page view); a withdrawal of the grant (the card, or an edit of a playbook of its set) SHALL be told in its thread with the same first line saying that the role may no longer ask for runs; an answer of `keep the grant` SHALL change nothing, forget the card row and say in the thread who kept it, an answer of `withdraw the grant now` SHALL withdraw the grant (`withdrawn_why` names the presser), close the cards and say so in the thread; a withdraw ask card whose question, context, options, explanations or recommendation does not match the recomputed spec SHALL give nothing, and an old confirmation withdraw card SHALL still be accepted on its confirmation record.
A request by a listed role SHALL be accepted when a current standing agreement of the digest is held or a current grant of the role covers `(playbook, digest)` (the standing agreement first: `standing_id`, else `grant_id`); the refusal SHALL name `aipb playbook grant-ask`.
The marks of a run SHALL pass while a current standing agreement of its digest or a current grant of its role covering the digest exists; an expired or withdrawn grant SHALL refuse with 409 `agreement-ended` ("the grant #%d for role %s has expired (term %s): a person gives it again" / "was withdrawn").
The mandate of a `go: none` run with `grant_id` SHALL come from that grant and name it, its giver, term and until in `why`; an expired or withdrawn grant SHALL refuse it.
The `go-pressed` line of a `go: none` run under a grant SHALL name the grant, its giver, term and until.
A grant SHALL end for good when a playbook of its snapshot is edited (D77): a new version whose concept digest differs from the snapshot's withdraws it at once; a version counts as an edit when its number is above the snapshot's, and a grant without the snapshot's number is judged by its latest version and the versions shared after it was given (`withdrawn_why` "withdrawn by an edit of <name>"), closes its cards and says so in its thread, and wherever a grant is read a grant whose snapshot holds a playbook that has a later version, shared after the grant was given, with another concept digest, or whose latest version has another digest, SHALL read as withdrawn by that edit and the withdrawal SHALL be kept at the first read, so a revert to the old text, a lost eager step or a grant given on a stale snapshot does not leave the right standing; a grant that cannot be checked against edits SHALL authorize nothing and read as withdrawn with "cannot be checked against edits", without being written; the clock's own path does not judge grants; a run under it stands at its next mark; a version that keeps the concept digest (a change of the default values) SHALL keep the grant.

Test: mattermost-plugin/server/consent_answers_test.go TestGrantIsWithdrawnForGoodByAnEditOfAPlaybookOfItsSet, TestGrantGivenOnAStaleSnapshotIsWithdrawnAtOnce, TestGrantThatAnEagerWithdrawMissedIsWithdrawnAtTheFirstReadAndARevertDoesNotReviveIt, TestOneEditWithdrawsTheGrantsOfSeveralRoles, TestGrantGivenWithEditAndRevertInTheSameSecondStaysWithdrawn, TestAGrantThatCannotBeCheckedAgainstEditsAuthorizesNothingAndIsNotWithdrawn, TestTheMandateUnderAGrantThatAnEditAndARevertEndedIsRefused, TestTheRunsListReadsARunUnderAGrantThatAnEditEndedAsWithdrawn, TestTheGrantListAndTheCardOrderReadAGrantThatAnEditEndedAsWithdrawn, TestAGoPressDoesNotBeginARunUnderAGrantThatAnEditEnded, TestTheRunsListReadsTheGrantsInFewQueries, TestAGrantWhoseVersionsCannotBeReadAuthorizesNothingAndItsPageSaysWithdrawn, TestAGoPressDoesNotBeginARunWhoseGrantCannotBeCheckedAgainstEdits, TestGrantWithdrawnByAnEditTellsItsThreadEvenWithoutCardRows, TestAGitVersionThatEditsAConceptWithdrawsTheGrantOfItsSet

Migration 17 SHALL add `aipb_grant`, `aipb_grant_item`, `aipb_grant_card` and `aipb_run.grant_id`.
`GET /api/v1/grants[?role=<role>]` SHALL list grants newest first with their items, and `GET /api/v1/grants/{id}` SHALL add the items' playbook links and the runs of the grant; the page `/plug/ai-playbooks/grant/<id>` SHALL show the grant, its set and its runs, and the run page SHALL link "under the grant #N" when `grant_id` is set.
`aipb playbook grant-ask --role <role> (--tag <t> | --folder <glob> | --name a,b,...)
--term <dur> --thread <post>` SHALL order the consent card and print the ladder, the set and the link; `aipb playbook grant-ask --off <id> --thread <post>` SHALL order the withdraw card; `aipb playbook grants [--role <role>]` SHALL list the grants.

#### Scenario: a tag grant gives the right, a run starts under it and the withdraw card ends it
- **WHEN** a role's own bot orders an `on` card for a tag with a 12h term, a Confirmer presses ✅, the role requests an autorun run of a playbook in the set, then presses ✅ on the withdraw card
- **THEN** the grant keeps the snapshot of the set, the run carries `grant_id` and starts under the grant, the thread names the right and links `/grant/<id>`, and the withdraw card's press withdraws the grant and closes the cards
Test: mattermost-plugin/server/standing_notify_test.go TestAConfirmerRequestsTheWithdrawCardOfAGrantAndItLivesTheRestOfTheTerm, TestGiveGrantPostNamesTheRealThreadInTheCommand, TestGrantGivePostMentionsTheRoleSaysHowToWithdrawAndOrdersNoWithdrawCard, TestGrantWithdrawnByAnEditMentionsTheRole, TestGrantNotesSpeakRussianToo; mattermost-plugin/server/grants_test.go TestGrantCardByTagGivesTheRightOrdersWithdrawAndARunStartsUnderIt, TestGrantWithdrawAskCardKeepsTheGrantOnOptionOne, TestGrantOldConfirmWithdrawCardStillWithdraws, TestGrantWithdrawAskCardRefusesATamperedSpec, TestGrantSelectorsFolderTagAndNamesAndTheSnapshotFollowsAnEdit; mattermost-plugin/webapp-test/main.test.js

#### Scenario: only the role's bot asks and only a Confirmer presses
- **WHEN** another bot orders the card, a stranger or a bot presses it, or the ask card's options or question differ from the ladder of the term
- **THEN** the request is refused with 403 or a 400/409, a refused press changes nothing, and a short term under 30m is asked on a confirmation card
Test: mattermost-plugin/server/grants_test.go TestGrantConfirmCardForAShortTermAndOnlyARoleBotAsksAndOnlyAConfirmerPresses, TestGrantCardPressNeedsAnUnchangedAskCardAndTheRightConfirmer, TestGrantPressCountsOnlyFromAnApproverOfEveryPlaybookOfTheSet, TestGrantConfirmCardPressNeedsAnApproverOfEveryPlaybookToo, TestGrantCardAddressesAreTheConfirmersApprovingEverythingAndNobodyIs409, TestGrantWithdrawStaysOpenToAnyConfirmer, TestGrantWithoutApproversTheOwnersPersonIsTheApprover, TestGrantOfAGitPlaybookWithoutApproversHasNoGiverAndIs409, TestGrantApproversAreComparedInLowerCase

#### Scenario: an edit withdraws the grant and a changed set closes the card
- **WHEN** a playbook of the set is edited after the card was ordered and a person presses the card
- **THEN** the recomputed snapshot differs from `set_digest`, the card is closed, the thread says the set changed, and no grant is kept
Test: mattermost-plugin/server/grants_test.go TestGrantCardWithAChangedSetIsClosedAndGivesNothing, TestGrantSelectorsFolderTagAndNamesAndTheSnapshotFollowsAnEdit

#### Scenario: the grant expires in the middle of a run and the mandate names it
- **WHEN** a `go: none` run under a grant has its grant expire, its actor marks a step, and its actor asks the mandate before and after
- **THEN** the mark is refused with 409 `agreement-ended` naming the grant and its term, the mandate is `ok: false`, the `go-pressed` line and the mandate name the grant, its giver, term and until, and after a new grant covers the digest the mark passes
Test: mattermost-plugin/server/grants_test.go TestGrantExpiresMidRunStandsAndTheMandateAndGoPressedNameTheGrant; mattermost-plugin/server/store_trigger_test.go; mattermost-plugin/server/pg_test.go

#### Scenario: the CLI orders the cards and lists grants
- **WHEN** a role's bot runs `aipb playbook grant-ask` for a tag, a folder or names, for `--off <id>`, or `aipb playbook grants`
- **THEN** the card route is called with the selector, term and thread (or the grant id), the ladder, the set and the link are printed, the list filters by `--role`, and usage errors exit 2 without a call
Test: tests/test_plan_request.py GrantAsk; tests/test_vectors.py GrantLines

### Requirement: A run that waits for its go is withdrawn by the bot that asked for it
A run of the plugin that waits for its go (`requested`) SHALL be withdrawn by the bot that asked for it, with no card of a person, through `POST /api/v1/runs/{run}/withdraw` with the body `{"why": "…"}` (that field only, nothing after the object; one line of 1 to 200 characters).
The account SHALL be a bot whose login equals `requested_by` of the run, case ignored; another bot (of the same owner too) and a person SHALL be refused with 403, and a run a person started with Start (its `requested_by` is the person's login) goes only on the person's card.
The withdraw SHALL refuse a mirror run, a run that is over, a run whose phase is not `requested` (queued, running, stood) and a bad reason or body.
On the withdraw the run SHALL be in the final state `cancelled`, with a `cancelled` journal line naming the bot's login and the reason and no press record, its go card (and stand card, if any) closed, all its clocks removed (a go card held for the quiet hours is not ordered later), the thread saying "Run <id> was cancelled by <bot> before its go: <why>" (the bot's plain login, never a mention), and its lock untouched; a late go press starts nothing and a mark is refused.
`aipb playbook cancel <run-id> --why "<…>"` on a run in `requested` SHALL first ask the withdraw route, print that the run is cancelled on the server and order no card on 200, and order the person's card as before on a refusal.

#### Scenario: the bot that asked withdraws a requested run
- **WHEN** the bot that asked for a run in `requested` (an autorun request) posts its reason to `POST /api/v1/runs/{run}/withdraw`
- **THEN** the answer is 200 with `state` `cancelled`, `by` the bot's login and the reason; the run is `cancelled`, its go card is closed, its clocks are gone, the thread says so, and a late go press or a mark changes nothing

#### Scenario: who may withdraw
- **WHEN** another bot (of the same owner too), a person, or the owner's bot on a run a person started with Start tries to withdraw a run that waits for its go
- **THEN** the answer is 403 and the run stays `requested`

#### Scenario: a run that has begun or is over
- **WHEN** the withdraw names a queued, running or stood run, a run that is over, or a mirror run, or the reason or body is bad
- **THEN** the answer is 409 or 400 and the run is unchanged
Test: `mattermost-plugin/server/lifecycle_test.go` (TestWithdraw*), `tests/test_plan_lifecycle.py` (Cancel); `tools/go-mutations-plugin.json`, `tools/mutations-playbook-lifecycle.json`

### Requirement: The actor of a step may pause its reminders for a while
The actor of a step SHALL be able to pause the reminders of that step (the nudges of a ready step or of an overdue holder and the stand that ends the chain) for a while, so that a clean turn of its session is not taken over by a turn the plugin's reminders start (a reminder names the actor's bot plainly and never mentions it, Decision 103), through `POST /api/v1/runs/{run}/pause` with the body `{"step": "…", "why": "…", "for": "30m"}` (those fields only, nothing after the object; `why` one line of 1 to 200 characters; `for` a number and `m` or `h`, from 1m to 4h).
Only the bot that is the actor of the step SHALL pause it (`actorOf`, as for a mark): a person, another bot and a step of a person SHALL be refused with 403, a mirror run and a run whose phase is not `running` with 409, an unknown step with 404, and a bad step, reason, duration or body with 400; no line SHALL be written on a refusal.
On the pause the plugin SHALL write a `nudges-paused` line with `by` the actor, the step, `why` the reason and `value` the time until which the reminders are paused (the SHA of the run), leaving the run's state, its clocks and its lock untouched; the timeline SHALL show it as "reminders paused" with who and why.
In the chain of a ready step and of an overdue holder a pause SHALL hold the row until that time — neither a nudge nor the stand — without resetting the count of nudges, and after it the chain SHALL go on from the same row; a pause SHALL hold the stand at the end of the chain too; a mark of the step newer than the pause SHALL supersede it, and a later pause SHALL replace an earlier one.
`aipb playbook pause <run-id> <step> --why "<…>" --for <30m|1h>` SHALL check the run id, step, reason and duration before any HTTP call, send the route, print that the reminders of the step are paused on the server on 200 and print the refusal on any other answer; a local playbook SHALL be refused with no reminders to pause.

#### Scenario: the actor holds the nudges and the stand
- **WHEN** the actor's bot pauses step 0100-pre of a running run for 30m and clock ticks come before the end of the pause
- **THEN** the answer is 200 with the run, step, `paused_until`, `for`, `by` and `why`; no nudge and no stand is posted or written while the pause lasts; the `nudges-paused` line carries the step, the actor, the reason and the end of the pause; the timeline says "reminders paused"
Test: `mattermost-plugin/server/pause_test.go` (TestPauseTheActorHoldsTheNudgesAndTheStandForAWhile, TestPauseTheHolderChainAndTheStampOfTheStep)

#### Scenario: after the pause the chain goes on
- **WHEN** the pause ends with no mark of the step
- **THEN** the chain of a ready step or of an overdue holder goes on from the same count of nudges and reaches its stand
Test: `mattermost-plugin/server/pause_test.go` (TestPauseTheActorHoldsTheNudgesAndTheStandForAWhile, TestPauseTheHolderChainAndTheStampOfTheStep)

#### Scenario: who may pause and what is refused
- **WHEN** a person, another bot, a bot naming a step of a person or of another actor, a mirror run, a run that is not running, an unknown step or a bad step, reason, duration or body asks for a pause
- **THEN** the answer is 403, 409, 404 or 400 with the reason named, and no line is written
Test: `mattermost-plugin/server/pause_test.go` (TestPauseWhoMayAndWhatIsRefused); `tests/test_plan_run_marks.py` (Pause)

#### Scenario: a mark supersedes a pause
- **WHEN** a mark of the step is newer than the pause, or one pause follows another
- **THEN** the old pause no longer holds the chain and the later pause is the one that counts
Test: `mattermost-plugin/server/pause_test.go` (TestPauseAMarkOfTheStepSupersedesIt, TestPausedUntilReadsTheLatestPauseAfterTheLastMark); `tests/test_plan_run_marks.py` (Pause); `tools/go-mutations-plugin.json`, `tools/mutations-playbook-run-marks.json`
