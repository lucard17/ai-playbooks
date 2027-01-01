# Backlog — deferred ideas

One dated line per idea.
An idea becomes a change only through its own proposal; rejected ideas are not kept here (git and the openspec archives remember them).

- 2026-12-06 — `aimost inbox alive <name>` in ai-most (assumed by the bridge today): without it a step of several performers goes to the first listed one only.
- 2026-12-06 — a machine-readable id from `aimost post --new-thread`: the thread's root is read from the output with a pattern.
- 2026-12-06 — the copy of a role (`worker-7` for `devops`) has no counterpart in ai-most: a step names inbox names only, and the role is read from the process of the caller.
- 2026-12-06 — the verb `/playbook autorun` refused only from background and `-p` sessions, so the maintainer's own interactive session started with `--agent` could give it; today every session with `--agent` above it is refused, because a process cannot tell the maintainer from a bot of the same role.
- 2026-12-09 — ai-most could limit the press of a card to its `--to` people, which would make the fresh card after a wrong press unnecessary.
- 2026-12-12 — more than one repository as the source of playbooks for the plugin (one source in its settings today).
- 2026-12-16 — an import reads every file of every playbook again at each commit that is ahead; a cache by the platform's own blob id (kept with each version's files) would read only what changed.
- 2026-12-16 — a card for a version that an approver declined has no way to be asked again without a new commit.
- 2026-12-16 — a role's autorun and the standing agreement for a concept that comes from git: both ask for a bot that may publish the name, which a name from git has none of.
- 2026-12-16 — the compare of GitLab is asked twice and each answer carries the diffs (the API has no switch to leave them out); a lighter way to tell ahead from behind would save the transfer.
- 2026-12-16 — the count of a runs list and its page are two reads, so a run made between them can make the total one off for a moment; a single query with a window count would close it.
- 2026-12-16 — the playbook list on the start page has no pages of its own (it shows eight rows, then all); a page parameter would be needed only for a list far longer than a team keeps.
- 2026-12-16 — a time that is too large for a date shows a dash on the page; the plugin does not refuse such a time when a mirrored journal sends it.
- 2026-12-17 — the runs list is filtered and sorted in memory over the run rows; a very long history would need the folds in the query.
- 2026-12-16 — run triggers (schedule/event): a run cannot yet be started by a schedule; the period is kept outside (a role's own timer).
- 2026-12-16 — secrets in a case: a value must be only a reference `ref:`, a live value refused (maintainer, 2026-12-16).
- 2026-12-17: a secret pasted into a step proof or a reason that is not a declared value is shown to every account on the run page and in the journal; run proofs and reasons through a token-shape scrubber (long hex/base64, Bearer, glpat-, ghp_) besides the declared-value mask (found by the blind design review of the run page).
- 2026-12-18 — the standing agreement has the shape the archive press had before D42: a press is one act per record, not per card or per state, so an old yes of a second approver can give it again after a withdraw; the same card-and-time rule would close it (found by the blind review of the lifecycle slice).
- 2026-12-30 — a run waiting for its go cannot have that wait extended by a decision: a go card's life is fixed when it is ordered and the run lapses at its end (a refused press orders a fresh card, at most three times); to wait longer, a bot's request is withdrawn and asked again, a person's Start is cancelled on a card and started again; extend the wait without losing the run by an explicit decision of a person (a new term on the same request, keeping the run's id and history and closing the old card against reuse).
- 2026-12-30 — when a chat post fails, the caller reads only the tool's own line: `the step did not reach the thread: no card is sent` hid ai-most's reason (the bot is not a member of the channel); show the post's reason (the first line of ai-most's answer) in the refused command.
- 2026-12-30 — a step of several performers mentions every actor of its `who` in the ready notice and in each nudge; mention the holder after a `start`, and a free step's primary performer when the plan names one (asked by a role's lead, 2026-12-30).
- 2026-12-30 — the go of a running run cannot be renewed: the mandate it lends ends two hours after the press, and a run under way has no way to get a new go; let the owner renew the go of a run in phase running on the same digest, keeping the run id, the current step, the actor and the history and repeating no operation (a change of the content — another digest — excludes such a renewal).
  Case 2027-01-01: a run worked by one role through a nine-step setup playbook whose `within`s add up to about seven hours lost its mandate two hours after the press while a step was in progress, and needed the owner again (see the entry of 2027-01-01).
- 2027-01-01 — the go of a run lasts as long as its agreed steps: the press's two hours (D50) mixed the freshness of the start with the term of the agreed work, and D78 already caps a go:none run's mandate by its current step's `within` (at most seven days, else two hours) from the moment the step became current.
  Give the go-card branch the same cap: the press stays fresh only while the run has made no mark (nothing started); after that the step's agreed cap bounds the work commands; past it the watchdog's own ask (D83: keep waiting, postpone N, end the run) is the new decision and its press extends the mandate by the same N; mark commands stay covered past the cap; stop or cancel, withdrawal or expiry of the agreement, the role, the run's version and the command match are unchanged, and a Confirm step still asks its own go.
