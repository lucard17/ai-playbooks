# Manual check of the plugin on a Mattermost server

Stage 1 is tested without a server: the Go tests, the PostgreSQL tests, the Node tests and the tarball test.
This list is what only a live server can show.
Do it on a server where agents are not trusted with admin rights, or accept the risk named in `design.md` (Decision 3).

1. Build the plugin: `mattermost-plugin/build.sh` prints the path of `dist/ai-playbooks.tar.gz`.
2. Upload it: System Console, Plugins, Plugin Management, Upload Plugin (uploads must be enabled), then Enable.
   Or `mmctl plugin add dist/ai-playbooks.tar.gz && mmctl plugin enable ai-playbooks`.
   Expect: the plugin is "Running".
   If the server's database is not PostgreSQL, it refuses to start and the log says so.
3. Check that `ai-playbooks` is a line of the `api-plugins` file in ai-most's configuration folder.
4. In a repository, with a playbook made by `aipb playbook new <name> --case <dir>` (or a plain one), run `aipb playbook share <name>` as a session whose ai-most role has a bot.
   Expect: "shared as version 1 (new)" and the page address `/plug/ai-playbooks/<name>`.
5. Open `<server>/plug/ai-playbooks/<name>` while logged in.
   Expect: the name, then the README already open and shown once, the steps, the plan text, the other files (open each one), the version list.
   Then open another playbook that has one version after looking at a later version of the first: it shows its own version, not "not found".
6. Share again with no change: expect "no change since the last share" and still one version.
   Edit a script and share again: expect version 2, and under Changes the line difference of that script.
7. Put `<script>alert(1)</script>` and `<img src=x onerror=alert(2)>` into a script and the README and share again.
   Expect: the text shows as text, no alert, and the page stays usable.
8. Switch the Mattermost theme light to dark with the page open: the page repaints without a reload.
   Settings, Plugin preferences, ai-playbooks, "the plugin's own dark theme": the page uses it.
9. Open the channel header button: the page of the plugin opens in the centre (the channel list stays, the right-hand side stays free for a thread) and lists the shared playbooks; a link opens one.
   The Playbooks line of the product menu opens the same page full width.
   There is no side panel.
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
   Expect: a card of the edge in the plan's thread, its command block is one line, `agree playbook <name> version <n> digest <sha256>`, and the page's Agreement section shows the same line.
3. Press ✅ on the card as a person on the playbook's `Approvers:` line, once on a laptop and once in the phone app (two playbooks).
   Expect: "agreed by <login> … on the server" from `ask`, and the page says "Agreed to version <n> by <login>"; the page has no button that decides.
4. Press ✅ as a person who is not on the list: expect "is not among the approvers" and the page still says "Not agreed".
5. Edit a script, `share` again: expect a new version, the old agreement ended with the reason, the steps carried named, `aipb playbook start` refused until a new card is pressed.
6. In the terminal type `/playbook agree <name>`: expect a refusal that points to `aipb playbook ask`.
7. Send the same record id again through `aimost api POST …/versions/<n>/agreement`: expect a refusal "gave an agreement already".
8. Write down what you saw that differs from the layout of the records in `server/agree.go` (the layout was read from ai-most's code, not from a running edge).
9. Set the plugin setting "People whose press may agree" (`Confirmers`) to the logins of the people who may agree on this server, and share a playbook whose `Approvers:` line names one more person.
   Expect: a press by the person who is only on the plan's line is refused with "is not among the confirmers"; a press by a person on both lists agrees.
   Put a login that does not exist into the setting: expect every agreement refused with that login named, until it is corrected.
   Clear the setting: expect the `Approvers:` line alone to decide again.
10. The page and `GET .../agreement` name the confirmers when the setting is set.
11. The edge posts the card as two lines: first `[@person ]🗂 for @<the bot that asked>` (the people it tells, then the bot), then `🛡 **Confirm: agree to playbook <name>, version <n>**` (ai-most's template).
    Look at a real card: both lines must read so.
    A card whose second line names another playbook or version, or whose first line names another bot than the one that asked for it, is refused with "title".

## Stage 3a — runs visible (only a live server shows these)

1. Share a playbook (`aipb playbook share <name>`) and mark a step (`aipb playbook start <name> <step>`, then `done`) as a session that may do it.
   Expect: on the list page (header button, or the Playbooks line of the product menu) a "Runs" section with a row for the run: the playbook, its version, the state, the step in hand and who has it, "waiting since" or "running since".
2. Open the run (its link): `/plug/ai-playbooks/run/<id>` (the same under `/aipb/run/<id>`).
   Expect: every step with its mark, who marked it, when, and the proof; the timeline newest first; a link back to the playbook; no button that changes anything.
3. Open the playbook's page: its runs are listed under "Runs".
4. Stop the plugin (disable it), mark a step, enable it again, run `aipb playbook watch`.
   Expect: one line on standard error at the mark, the mark itself done as always, and after the watch the run page holds the missing lines in order.
5. Put `<script>alert(1)</script>` into a proof (`done ...
   --proof`): the run page shows it as text.
6. Share a playbook that already has journal lines: expect "N journal line(s) ...
   sent to the plugin" and the run on the list.
7. Send a run's events through `aimost api POST` as a person's bot of another account: expect 403; a batch with a gap: 409 `gap` with `next`; the same seq with other content: 409 `conflict`.
