# Manual check of the plugin on a Mattermost server

Stage 1 is tested without a server: the Go tests, the PostgreSQL tests, the Node tests and the tarball test.
This list is what only a live server can show.
Do it on a server where agents are not trusted with admin rights, or accept the risk named in `design.md` (Decision 3).

1. Build the plugin: `mattermost-plugin/build.sh` prints the path of `dist/ai-playbooks.tar.gz`.
2. Upload it: System Console, Plugins, Plugin Management, Upload Plugin (uploads must be enabled), then Enable.
   Or `mmctl plugin add dist/ai-playbooks.tar.gz && mmctl plugin enable ai-playbooks`.
   Expect: the plugin is "Running". If the server's database is not PostgreSQL, it refuses to start and the log says so.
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
9. Open the channel header button: the right-hand panel lists the shared playbooks; the link opens the page.
10. Share the same name from another account or another person's bot: expect a refusal that says the name belongs to another account.
11. Open a name that was never shared: expect "No playbook named ... has been shared".
12. Check the browser's network tab: the page calls only `/plugins/ai-playbooks/api/v1/...` and, for a name not yet loaded, `/api/v4/users/<id>`, with the session cookie, and no token appears.
