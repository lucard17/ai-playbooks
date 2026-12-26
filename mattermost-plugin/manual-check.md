# Manual check of the plugin on a Mattermost server

Stage 1 is tested without a server: the Go tests, the PostgreSQL tests, the Node tests and the tarball test.
This list is what only a live server can show.
Do it on a server where agents are not trusted with admin rights, or accept the risk named in `design.md` (Decision 3).

1. Build the plugin: `mattermost-plugin/build.sh` prints the path of `dist/ai-playbooks.tar.gz`.
2. Upload it: System Console, Plugins, Plugin Management, Upload Plugin (uploads must be enabled), then Enable.
   Or `mmctl plugin add dist/ai-playbooks.tar.gz && mmctl plugin enable ai-playbooks`.
   Expect: the plugin is "Running", and its own bot `ai-playbooks` exists (`mmctl bot list`) at once: the bot is made at activation, and the server log has the line "the plugin's bot is ready" (or "the plugin's bot could not be made" with the cause).
   `GET /plugins/ai-playbooks/api/v1/health` says `"bot":"ok"`, or `"bot":"missing"` with `bot_error`.
   If the server's database is not PostgreSQL, it refuses to start and the log says so.
3. Check that `ai-playbooks` is a line of the `api-plugins` file in ai-most's configuration folder.
4. In a repository, with a playbook made by `aipb playbook new <name> --run <dir>` (or a plain one), run `aipb playbook share <name>` as a session whose ai-most role has a bot.
   Expect: "shared as version 1 (new)" and the page address `/plug/ai-playbooks/<name>`.
5. Open `<server>/plug/ai-playbooks/<name>` while logged in.
   Expect: the name, then the README already open and shown once, the steps, the playbook text, the other files (open each one), the version list.
   Then open another playbook that has one version after looking at a later version of the first: it shows its own version, not "not found".
6. Share again with no change: expect "no change since the last share" and still one version.
   Edit a script and share again: expect version 2, and under Changes the line difference of that script.
7. Put `<script>alert(1)</script>` and `<img src=x onerror=alert(2)>` into a script and the README and share again.
   Expect: the text shows as text, no alert, and the page stays usable.
8. Switch the Mattermost theme light to dark with the page open: the page repaints without a reload.
   Settings, Plugin preferences, ai-playbooks, "the plugin's own dark theme": the page uses it.
9. Open the plugin's page from the Playbooks icon in the right-hand rail (the app bar; on a server without the app bar, the channel-header button): the page opens at `/plug/ai-playbooks/` in the centre column under the global header and lists the shared playbooks; a link opens one.
   Open a thread first so the right-hand panel is open: it stays open, the page shrinks to the centre column beside it, its header starts at the same height as the panel's and no empty band is left; when that column is narrow the runs table turns into lines.
   There is no product page and no Playbooks line in the product switcher, and no side panel.
   Open an old `/aipb/<name>` or `/aipb/run/<id>?step=2` address: it is replaced by `/plug/ai-playbooks/<name>` or `/plug/ai-playbooks/run/<id>?step=2`.
   On Mattermost 12.1 a plugin route is drawn across the main grid itself: the thread panel stays but the channel list is not shown beside it.
10. Share the same name from another account or another person's bot: expect a refusal that says the name belongs to another account.
11. Open a name that was never shared: expect "No playbook named ...
    has been shared".
12. Check the browser's network tab: the page calls only `/plugins/ai-playbooks/api/v1/...`
    and, for a name not yet loaded, `/api/v4/users/<id>`, with the session cookie, and no token appears.

## Stage 2 — the agreement (only a live server shows these)

Needs ai-most with an edge account (`confirm --json` gives the id of the press record).
1. Set the plugin setting "ai-most edge account" to the edge's login.
   Expect: with it empty, every agreement is refused with "does not know ai-most's edge account".
2. `aipb playbook share <name>`, then `aipb playbook ask <name>` as the role that shared it.
   Expect: a card of the edge in the playbook's thread, its command block is one line, `agree playbook <name> version <n> digest <sha256>`, and the page's Agreement section shows the same line.
3. Press ✅ on the card as a person on the playbook's `Approvers:` line, once on a laptop and once in the phone app (two playbooks).
   Expect: "agreed by <login> … on the server" from `ask`, and the page says "Agreed to version <n> by <login>"; the page has no button that decides.
4. Press ✅ as a person who is not on the list: expect "is not among the approvers" and the page still says "Not agreed".
5. Edit a script, `share` again: expect a new version, the old agreement ended with the reason, the steps carried named, `aipb playbook start` refused until a new card is pressed.
6. In the terminal type `/playbook agree <name>`: expect a refusal that points to `aipb playbook ask`.
7. Send the same record id again through `aimost api POST …/versions/<n>/agreement`: expect a refusal "gave an agreement already".
8. Write down what you saw that differs from the layout of the records in `server/agree.go` (the layout was read from ai-most's code, not from a running edge).
9. Set the plugin setting "People whose press may agree" (`Confirmers`) to the logins of the people who may agree on this server, and share a playbook whose `Approvers:` line names one more person.
   Expect: a press by the person who is only on the playbook's line is refused with "is not among the confirmers"; a press by a person on both lists agrees.
   Put a login that does not exist into the setting: expect every agreement refused with that login named, until it is corrected.
   Clear the setting: expect the `Approvers:` line alone to decide again.
10. The page and `GET .../agreement` name the confirmers when the setting is set.
11. The edge posts the card as two lines: first `[@person ]🗂 for @<the bot that asked>` (the people it tells, then the bot), then `🛡 **Confirm: agree to playbook <name>, version <n>**` (ai-most's template).
    Look at a real card: both lines must read so.
    A card whose second line names another playbook or version, or whose first line names another bot than the one that asked for it, is refused with "title".

## Stage 3a — runs visible (only a live server shows these)

1. Share a playbook (`aipb playbook share <name>`) and mark a step (`aipb playbook start <name> <step>`, then `done` — the step's code with its `say:` line, e.g. `0200-install` — Install the plugin) as a session that may do it.
   Expect: on the list page (the app-bar icon, or the channel-header button) a "Runs" section with a row for the run: the playbook, its version, the state, the step in hand and who has it, "waiting since" or "running since".
2. Open the run (its link): `/plug/ai-playbooks/run/<id>` (an old `/aipb/run/<id>` link redirects there).
   Expect: every step with its mark, who marked it, when, and the proof; the timeline newest first; a link back to the playbook; no button that changes anything.
3. Open the playbook's page: its runs are listed under "Runs".
4. Stop the plugin (disable it), mark a step, enable it again, run `aipb playbook watch`.
   Expect: one line on standard error at the mark, the mark itself done as always, and after the watch the run page holds the missing lines in order.
5. Put `<script>alert(1)</script>` into a proof (`done ...
   --proof`): the run page shows it as text.
6. Share a playbook that already has journal lines: expect "N journal line(s) ...
   sent to the plugin" and the run on the list.
7. Send a run's events through `aimost api POST` as a person's bot of another account: expect 403; a batch with a gap: 409 `gap` with `next`; the same seq with other content: 409 `conflict`.

## Slice 2 — the trigger (only a live server shows these)

The Go tests run these rules against a fake chat server and a fake edge.
What follows needs a real server, a real ai-most edge and a plugin bot that the edge may take a card request from.
The layout of the card request (a post with `<prefix>_card_request` in the bot's direct message with the edge account, then `/agent card <id>`, and the answer `card <post id>`) and of a press record was read from ai-most's code (`src/aimost/cardreq.py`, `edgecards.py`), not from a running edge: write down what differs.
1. Set the plugin settings `EdgeAccount`, `Confirmers`, and `RunChannel` (`<team>/<channel>`; the plugin's bot `ai-playbooks` is made at activation and must be a member of that channel). `RunChannel` is no longer needed for a new run: it stays the channel of the plugin's cards that belong to no run (a version's agreement card from git, and the post under which an archive or restore card is drawn).
   Also `PropsPrefix`: it must equal the server's `AIMOST_PROPS_PREFIX` (default `aimost`); with another prefix on the edge (e.g. `chat`) the plugin reads "carries no press record" from every press.
   Share a concept with an `autorun:` block (`by:` one role, a `values:` bound, `limit:`) and a playbook that says `Lock: prod`.
2. `aipb playbook autorun-ask <name>` as the role that shared it: expect the plugin's bot to order a card in the playbook's thread (an ask card when the concept has `term:`, otherwise the confirmation card whose command block is `standing playbook <name> on digest <sha>`), press ✅ (an option on the ask card) as an approver.
2a. As a role's bot, `aipb playbook grant-ask --role <role> --tag <t> --term 12h --thread <post>` (or `--folder`, `--name`): expect a card of the right to run the matching playbooks in the thread (ask with the term ladder when the term has shorter steps, else a confirmation card listing the set with digests), press ✅ as a Confirmer; then `aipb playbook grants --role <role>` and `/plug/ai-playbooks/grant/<id>` show it and its runs, a run of a playbook of the set carries the grant, and `aipb playbook grant-ask --off <id> --thread <post>` + the `withdraw the grant now` option on the withdraw ask card (or `keep the grant`, which changes nothing) ends or keeps it; an edit of a playbook before the press closes the card ("order the card again").
   Expect: "given by <login> — on the server", a withdraw ask card in the same thread, and `GET …/playbooks/<name>/standing` says `active` with the term and until; answering `keep the agreement` changes nothing and answering `withdraw the agreement now` withdraws the agreement and closes the cards.
3. As the role (bot) listed in `by:`: open a thread in the chat where the plugin's bot is a member (for example the window thread in the deploy channel) and pass its root post id (or a link to the post) with `aipb playbook new --run <dir> --thread <id|link>` with values inside the bounds.
   Expect: exit 0 and "waiting for go; the first actor is told at go"; the `▶ Run … asked for by …` line and a card of the edge drawn for the plugin's bot (its first line `… 🗂 for @ai-playbooks`, then `🛡 **Confirm: start run <id> of <name>, version <n>**`) are replies in that thread, addressed to the approvers; the plugin opens no thread of its own. Do the same with `aipb playbook run <name> NAME=value … --thread <id|link>` and with a link to the post: expect the thread id taken from the link.
   No `--thread`, an unknown post, a post in a channel where the bot is not a member, a value outside the bounds, a bot of another role, and a person who is not an approver: each refused with its reason, no run, no card, no post.
   Old runs keep the thread and the channel they already have; with `RunChannel` unset a new run with a valid thread still succeeds.
4. A bot's press (a second account that is a bot, through the API), a press of a person who is not an approver, and a press of an approver who is not on `Confirmers`: expect the run still `requested`, "That press was not taken: …" under the card, and a fresh card.
   After the third fresh card: a post in the thread that mentions the requester instead of a fourth card.
5. Edit the card's post as an admin (or any account) and press: expect the press refused (the edge refuses an edited card; the plugin refuses a record whose hash is not the text it was pressed on).
6. Two approvers press ✅ within a second: expect one run started (the first press is the go; the second a no-op), one "started on the go of @…" post that mentions the first actor, and the page of the run reading `running`.
7. Press ❌ first: expect `declined`, one post in the thread that says who declined and mentions the requester; a ✅ after it starts nothing.
8. Ask for a second run of a playbook with `Lock: prod` while the first runs: expect `queued` (the page says "position 1 of 1 for prod") whether its playbook says `Go: none` or its card was pressed; finish the first run (every step done): expect the second to start by itself and mention its first actor.
9. Share a new version of the concept (any edit) while a run waits for its go and press ✅ on the old card: expect "is stale", the old card closed, no run started; a fresh card only after the standing agreement is given again.
10. Open the page of a playbook: expect one new button, Start, a required Thread field (the id of the post the thread starts at, or the link to it) and a values box when the concept has an `autorun:` block; press Start with the Thread field empty: expect nothing sent and the reason shown; paste a post id or a link to the post and press it as an approver: expect "waiting for go", a link to the run, and the go card in the thread named by that post; as a person who is not an approver: the plugin's refusal shown.
    The page has no button that decides.
11. The plugin keeps no count of its own posts: nothing it says is held back (D41 of `docs/decisions.md`).
    Whether the pause of ai-most (six posts of agents in a row) is ever reached by it is checked in Slice 3, item 8.

## Slice 3 — the clocks (only a live server shows these)

The Go tests move a clock of their own and tick by hand against a fake chat server; the example concept is run end to end the same way (`clock_example_test.go`).
What follows needs a real server, a real ai-most and a real timer.
Set the settings `RemindEvery` to `2m`, `GoWithin` to `20m`, `ReadyWait` to `1m` and `TickSeconds` to `10` for the check, and put the plugin's settings back after it.

The cards' life: set `GoWithin` to `10m`, ask for a run and expect the go card to say it ends in about ten minutes and the run to lapse then; add `Go within: 1h` to the playbook and expect an hour; set `CardTTLHours` to `1`, merge a change to a playbook in git and expect its agreement card to end in an hour, `169` or `0` two hours; put the settings back.
1. Ask for a run of a playbook with `Go: approvers` and press nothing.
   Expect: a reminder to the approvers in the thread after two minutes, another after four more, a third after eight more (at 2, 6 and 14 minutes), no fourth; after twenty minutes the run is `lapsed`, the card is closed and a post in the thread mentions the requester.
   Press ✅ on a second run's card after one reminder: expect no further reminder and no lapse.
2. Disable the plugin for five minutes while a go card waits, enable it: expect one reminder in the first ticks, not one for each missed period.
3. Open the plugin's page at the front: expect no banner.
   Stop the tick (set `TickSeconds` to a day and restart the plugin, or disable it for four minutes with the page open on another account) and reload: expect "The plugin's clocks stalled" above the runs.
4. A playbook whose step says `not-before:` a few minutes ahead (a dated time, `2026-…`): press the go; expect the step's actor mentioned once at that time and not before, and `aipb playbook start` of the same step by a local session refused before it.
   Then a playbook whose `not-after:` has passed when its go is pressed: expect the run `stood` ("the window of step `<step>` — <its say line> passed"), a card of the edge with the question whose title names the step the same way, and ✅ run now: the actor is mentioned and the step starts.
5. Let a ready step wait: expect the actor mentioned again after a minute, two minutes, four, and after eight more the run `stood` with a card; any `start` by the actor returns it to `running` and the card is closed.
   Give a started step `within:  1m` and let it run on: expect the curator told once, the holder mentioned three times, then `stood`.
6. Set `QuietFrom`, `QuietTo` and `QuietZone` around the present time: a reminder to the approvers falls inside the quiet hours and waits for their end, the actor of a ready step is still mentioned, and a request that comes inside them has its go card ordered at their end (`Night: go` in the playbook: at once).
7. Let many posts of agents end a run's thread (a few reminders and mentions with no reply of a person) and wait for the next one: expect it as a new post in the thread that mentions the actor (or, for a person, her account), and no direct message to anyone.
8. **Does ai-most pause a thread of reminders?** Read from its code, not tried: its count of "six posts of agents in a row" is of the owner's own role bots, so the plugin's bot should not extend it, and the edge's loop arbiter needs bot-to-bot addressing that a reminder to a silent actor does not make.
   Try it: set `ReadyWait` to `1m`, ask for a run whose first actor never answers, and let it run until the run stands (seven mentions, about an hour) with no person posting; expect every reminder to be posted and the thread not paused.
   Write what you see into D41 of `docs/decisions.md`.
9. Run the example `docs/examples/backend-rollout` with the roles it names (`rollout-bot`, `rollout-curator`) and the approvers of your server on a day at a time a few minutes ahead; write down what differs from `clock_example_test.go`.

## Slice 5 — playbooks from git (only a live server and a live repository show these)

The Go tests read two fake platforms and the recorded answers of the real ones (`testdata/github`, `testdata/gitlab`); what follows needs a real repository, its webhook and a real ai-most.
Make a repository with `ops/rollout/backend/playbook.md` (a playbook with `Approvers:` naming you), set `SourceKind`, `SourceRepo`, `SourceToken` (a read token of that repository only), `SourceHookSecret`, `SourceRoot` to `ops`, and `RunChannel` (for a version's agreement card, which belongs to no run); add the webhook (a push event, content type JSON, the same secret) for `<server>/plugins/ai-playbooks/api/v1/hooks/git`.
1. Press "Redeliver" of the webhook's ping or first push in the platform: expect `ping` answered 200, and the first push 202 and, within seconds, the playbook `backend` at version 1 on the page, in the group `rollout`, and the plugin's bot's card for version 1 in the channel of the runs, addressed to you.
   Press ✅: the page says agreed.
   Redeliver the same push: expect no new version and no new card.
2. Merge a change to `playbook.md`: version 2, the agreement of version 1 ended, a new card, the old card closed.
   A run that was under way stays on version 1. Rename the file to `plan.md` (the old name) and push: expect the same playbook, no new agreement of its own (the bytes are the same).
   Add `plan.md` next to `playbook.md` in that folder and push: expect the page's source section to say "holds both playbook.md and plan.md — keep one", once, and no new version; remove the extra file.
3. Put a wrong secret into the platform's webhook settings and push: expect the platform to show 401 for the delivery and nothing on the page.
   Put it back.
4. Force-push the branch back one commit: expect the page to say "history rewound" and no version to change; as a system administrator call `POST /plugins/ai-playbooks/api/v1/sources/import` (with your session) and expect the status to return to ok.
5. Revoke the token and wait for the poll (15 minutes): expect the page to show the import failed with the time and the platform's 401 and no token anywhere, the stored playbooks still readable, and a longer wait before each next look; put a good token back and expect the next look to recover.
6. Delete the playbook's folder in a merge: expect "gone from the repository" on the page and in the list, a refused Start, and a run under way still marked.
7. `aipb playbook share backend` on a machine: expect it to be refused with "this playbook comes from git".
8. Ask the platform for the webhook's recent deliveries and check that no delivery body or header the plugin answered carries the token or the secret.

## Slice 6 — what the hardening changed (only a live server and a live ai-most show these)

1. (D33) Share a concept with `when:` lines and ask for two runs with different values: expect each run to show only the steps whose condition held and a skipped step gone whole; share a playbook text that still carries a `when:` line (not expanded from a concept and values): expect the plugin to refuse it.
2. (D34, D39) Make a bot of a role and a person with the same name as another role's step: in the ready post, the ping and a clock post expect the actor as `@<bot login>`, a name that is neither as plain text with "(no bot)", and no stray mention.
   With both `<owner>-deployer` and `deployer` bots, expect `@deployer` here and in `aipb playbook show`.
3. (D36, D39) The rehearsal of the incident: a role asks for a run (`aipb playbook run <playbook>` or `new --run`), a person presses go; the actor of step 2, another session, reads the "ready now" post, which names the step by its code and its `say:` line and carries `aipb playbook start <run-id> <step>` (e.g. `aipb playbook start run-0123456789ab 0200-install` — the step `0200-install` — Install the plugin), and runs exactly that: expect the mark taken, no "not agreed".
   Then run `done <run-id> <step> --proof …` as the role whose bot is `<owner>-<role>` while the step names the role: expect it taken; as another role: expect "belongs to X; you are R (bot L): not the actor".
4. (D36) Let the run stand (a window passed) and mark a step by the id: expect the run back to running.

## The runs as GitLab's pipelines (D44)

1. Open `/plug/ai-playbooks/runs`: expect a flat table, newest first, with Status, Run, Started by, Steps columns, two rows above it (the tabs, "Waiting for me" first and marked when something waits, "Waiting for anyone" among them; then one filter bar with "Group by playbook") and no heading; finished runs quieter but present.
   Click the head "Status": expect `?rsort=status` and an arrow; click it again: `&order=desc`.
2. Type `by=alice` in the bar and press Enter: expect a token "started by = alice" with a ✕, the address `?by=alice`; remove it with the ✕.
3. Press "Group by playbook": expect the address `?group=playbook` and a heading for each playbook; press it again to go back.
4. Open a run: expect the tabs once (no second Playbooks/Runs line), a chain of boxes, the log of the step in hand below, "All events" folded; press a box and expect `?step=<id>` and its log; no button that agrees, starts, stops or cancels.
5. Look at both in the light and the dark theme and at a narrow window (about 480 px): the table turns into lines and the boxes wrap.


## Asking for a card from the page, and Share (D46)

1. Open a run of the plugin that has not ended: expect "Request cancel…" under the refresh line. Press it, type a reason, press "Send the request": expect "A card was sent to the approvers in the thread: open the card", the run still where it was, and a card of the edge in the run's thread naming `cancel run <id>`.
2. Reload the page: expect the same line (the card is read from the server), no button.
3. Ask again from the Runs tab row of the same run: expect a refusal that says a card was asked for already.
4. Press ❌ as an approver: expect the card says "Declined: nothing was changed", and a new request is possible. Ask again, press ✅ as a person who is not an approver: expect "That press was not taken" on the card and the run unchanged. Press ✅ as an approver: expect the run cancelled with that person and reason on its page.
5. On a playbook's page press "Request archive" (hover: the title says it hides the playbook and keeps its history): expect a card under a new post in the run channel; press ✅: the playbook leaves the list (the chip "Archived" lists it); press "Request restore" and ✅ on that card: it returns.
6. As a person who is not an approver, press "Request cancel…": expect the refusal's reason on the page and no card.
7. Press "Share" on the Runs tab with a filter and a page, on a playbook's page and on a run's page with `?step=`: expect "Copied" for two seconds and, pasted into a new tab, the same page. In a browser that refuses the clipboard: expect a field with the address, selected.

## A require that does not hold yet (D49)

1. Share a playbook with a block step that has `require`; on its page start a run and press the go.
   As the step's actor run `aipb playbook start <run-id> <step>`: expect the "first check (require)" line with `aipb playbook wait … --why "require: …"`, not `stop`.
2. Run `aipb playbook wait <run-id> <step> --why "require: not yet"`: expect the step in the run page and in `aipb playbook show <run-id>` in mark wait with that reason, the timeline line "waiting for its condition", the run still running, and no new go card.
   Start it again with `aipb playbook start <run-id> <step>`: expect the step running and the old reason gone.
3. Take a started step back to wait while its window is open, then let the window close: expect the within clock gone and the run stood on the card when the window closes; while the run waits, another run on the same lock stays queued until it ends.

## A run's go is a mandate for its steps (D50)

1. With a plugin run of a playbook whose `Approvers:` names you, press the go card, then call `GET /plugins/ai-playbooks/api/v1/mandate?role=<the step's actor>&command=<the step's command>`: expect 200 with `ok` true, the run and the step in hand, and a one-line `why` naming the run, the step (its code and its `say:` line) and the approver.
   Call it again with a command outside the step's `do`, or after two hours, and the answer is `ok` false with the reason; the run's page and timeline do not change.
2. With ai-most's `grant` kind in place and `playbooks` enabled on the connection, run a command of the current step as the role's session: expect ai-most's confirm guard to take the mandate instead of asking for a second card, and expect a command of a step of another role to ask for a card as before.


## A loop by a condition (D62)

1. Share a playbook with `while 0100-more: `jobs` exits 0` (`who:` your role, `say:`, `max: 2`, `body` with a step 0200-move, then a step 0300-done with `after: 0100-more`), ask for a run and press go.
   Expect: the actor of 0100-more is called ready now; `decide` while the body runs is refused ("body of the loop goes first"); `start` of 0200-move at the check is refused ("waits for the loop 0100-more").
2. As the condition's actor run `aipb playbook decide <run-id> 0100-more yes --proof "jobs=3"`: expect a ready-now post for 0200-move and a fresh ready notice; after 0200-move is done, the condition is called afresh; the second pass's ready post says "step 0200-move (iteration 2) — …"; the run page shows iteration 2 on the step box, in its log and on the timeline lines.
3. Finish the second pass (max 2): expect the run to be `stood`, a card in its thread whose title is `give loop 0100-more — … of run <run> more passes`, the reason "the loop of step 0100-more — … reached max: 2 passes and waits for a person", and the stand line in the timeline.
4. Press ✅ on the card: expect the run back to `running`, the condition called ready now again, and two more passes possible; reach the max again and press ❌: expect the run `stopped`.
5. Let the loop end by `decide … 0100-more no --proof "jobs=0"` instead: expect the body's waiting steps skipped ("the loop ended"), the step after the loop ready, and the run done when it is done.

## The plugin's chat phrases in Russian (D66, D67)

1. Leave the plugin setting `Lang` empty (or set it to an unknown value, e.g. `de`) and share a concept with an `autorun:` block; order and press its standing agreement card, a grant card, a go card and a cancel or archive card from the page.
   Expect: the card titles, questions, steps, keeps, rollback, options and explanations, the thread notes and the go/ready reminders are in Russian (playbook, run, ids, logins and commands stay as written).
2. Look at a card's command block (and at the logs of the press): expect the command line to stay English (`standing playbook …`, `grant playbooks …`, `start run …`, `cancel run …`, `archive playbook …`).
3. Set `Lang` to `en`: order the same cards again; expect English cards and notes.
4. Order a card while `Lang` is `ru`, then set `Lang` to `en` and press it (and the reverse: order in `en`, switch to `ru`, press).
   Expect: both presses are taken; a card drawn in the other language is not refused.
5. With `Lang` = `ru`, put a long playbook name into a standing or grant card: expect a refusal that the card does not fit ai-most's limits (not an over-long card), as with English.

## What matters is on top (D74)

1. Open a playbook's page: expect its name with badges (agreed vN, archived, standing agreement until …), then "Waiting for you on this playbook" when a card waits for you, "Runs" with at most five runs and "all runs of this playbook", "Start", "Steps", the README, and shut folds.
   Open "Playbook text": expect `?open=text` in the address; reload: it is still open.
2. Ask for the cancel of a run and, before it is pressed, open the Playbooks tab as an approver: expect the card in "Waits for you" with its link to the chat; as a stranger: not there.
3. Change a playbook under a run that is going on so that a re-agreement card is drawn: expect on the run page "Open the re-agreement card" and, for an approver, the same card in "Waits for you".
4. As a person who is not an approver and did not ask for a run, open its page and the Runs tab: expect no "Request cancel…".

## Stale runs and the batch card (D75)

1. Leave a run that goes on with no line for longer than `StaleAfter` (set it to `1h` to try): expect it in the tab "Stale" with its count and a badge "stale", not counted in Active or Waiting for anyone, still in All; the address of the tab is `?status=stale`.
   Set `StaleAfter` to `soon`: expect `7d` and one line in the log.
2. On the Stale tab, as an approver, press "Request cancel of the shown runs…", write a reason and the link of a thread, and send: expect one card in that thread that names the runs and has the line `cancel runs … batch …`, addressed to the approvers, and the runs unchanged.
   With a mirror run among the shown ones: expect the button and, under it, a line that the tool keeps it, and the card does not name it.
   As a stranger, or as a person who may cancel only some of the shown runs: expect no button.
3. Press ✅ as an approver: expect every run cancelled with your name and the reason, one post in the thread that names them, the card closed.
   Cancel one run another way before pressing: expect it skipped and named in the post.
4. Press ✅ as a person who may not cancel every run, and ❌ as an approver: expect nothing cancelled (the first leaves the card open, the second ends it).

## The run watchdog (D83)

1. Start a run of a playbook whose first step has `within: 1h`, take the step and leave it: at the hour expect, on the next tick, one post in the thread that mentions you, the step's actor and the approvers, and one card to the approvers with seven buttons (keep waiting, five postpones, end the run); the card is in "Waiting for me" as the watchdog's. More ticks add nothing.
   Set `StepStaleAfter` to `soon`: expect 24h and one line in the log.
2. Press "keep waiting": expect the card closed and the question again after another hour. Press "postpone for 1h" instead: the same after an hour.
3. Press "end the run" as a person who is not in `Confirmers`, or a confirmer who is not an approver: expect nothing to change; as an approver who confirms: the run is cancelled with "ended by @… on the watchdog card".
4. Mark the step done and start the next while the card is open: expect the card closed and one line in the thread that the run moved on.
5. Leave a mirror run with no line for `StaleAfter`: expect the badge "abandoned" and no card.
