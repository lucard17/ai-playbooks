# Scenarios: how people and agents use the playbook plugin

Draft of 08.12, for the owner to check before the rules of stage 2 and 3 are fixed.
Each scenario says who does what, what each one sees in Mattermost, and which rule of the design it rests on.
Names are roles, not accounts: **the owner** (the person who agrees), **the devops person** (a person with steps of his own), **the lead agent** (writes the playbook and runs the steps of its role), **the worker agent** (runs the steps given to it), **a colleague** (reads only).

## 1. Retire a server — the main case

1. The lead agent writes the playbook (a case folder: values, README, scripts) and runs `aipb playbook share retire-<server>`.
   The plugin keeps version 1; the name now belongs to the owner, whose bot shared it first.
2. The lead agent asks for the agreement: an edge card appears in the plan's thread in the plans channel — "Agree to retire-<server>, version 1", a link "read the plan", ✅ and ❌.
3. The owner opens the link, on a laptop or a phone: the README first, then the steps with who does each, then every script in full.
4. The owner presses ✅ on the card.
   The lead agent gets the press (who pressed, from the edge record) and hands the record to the plugin; the plugin checks it and shows "agreed by the owner, version 1".
5. Step 1 is the worker agent's (drain the server).
   The plugin posts in the thread a mention of the worker's bot, "your step 1"; ai-most wakes the worker; it runs the step and marks it done with a proof (a command's output, a link).
   The page shows step 1 done, with the proof and the time.
6. Step 2 is the devops person's (switch the server off in the hoster's panel).
   An edge card in the thread mentions him: "step 2: switch off <server> — ✅ done / ❌ cannot".
   He does it and presses ✅; the mark counts only because he pressed it, not another account.
7. Step 3 is the lead agent's (remove the server from the inventory, open the merge request); then the playbook is finished, and the thread ends with a summary post: every step, who did it, the proofs.

What each one never does: the agents never press a card; the devops person does not agree to the whole playbook, only answers his step; the owner does not mark steps.

## 2. A script turns out wrong after the agreement

1. The worker agent finds during step 1 that the drain script misses a service; it stops the step (`fail`, the reason) and fixes the script.
2. The lead agent shares again: version 2. The agreement of version 1 stops counting; steps not touched by the change keep their marks.
3. A new card asks the owner to agree to version 2; the page shows the difference: one script, the changed lines.
4. The owner reads only the difference and presses ✅; the work goes on from step 1.

## 3. A step fails and the plan says what then

1. Step 3 fails (the merge request pipeline is red).
2. The step's "If not" says: roll back the inventory change and ask the owner.
   The lead agent does what the plan says, marks the step failed with the reason, and the plugin posts in the thread: "step 3 failed: <reason>; rolled back; waiting for the owner".
3. The owner decides in the thread (a question card): retry, or stop the playbook.

## 4. A person refuses

1. A Confirm step ("delete the server's backups") shows its card to the owner.
2. The owner presses ❌; the playbook stops at that step, the journal says who refused and when, the next steps are not offered.

## 5. A step is late

1. Step 2 has `within: 2h`; the devops person has not pressed in two hours.
2. The plugin (it is always on, a laptop may sleep) posts in the thread: "step 2 is late: waiting for the devops person since <time>", mentioning the lead agent and the owner.

## 6. A repair that starts by itself (autorun)

1. Once, the owner agreed to the concept "restart a stuck loader" as "may run without me", inside bounds: which hosts, which bot may start it, how many runs a day.
2. At night a check fails on host 5; the monitoring bot creates a run with `host=5` and starts it — no card, no waiting.
3. The thread gets one line: "started by autorun: restart the loader on host 5"; the steps and proofs are on the page as usual.
4. If somebody edits the concept's script, the standing agreement is withdrawn; the next failure waits for the owner's card.
   A retire or any other one-off work never runs by autorun.

## 7. A colleague wants to know where things stand

1. The colleague opens the plugin's list (the Playbooks entry of the product menu or the channel header button): the shared playbooks, each with its state — "waiting for the owner's agreement", "step 2, the devops person", "done".
2. One click opens the page: the steps, the marks, the proofs, the versions.
   Reading needs no rights beyond an account on the server; pressing is possible only on cards meant for you.

## 8. An actor on another machine (later)

1. The worker agent runs on a colleague's machine; the step before it was marked on the owner's machine.
2. The plugin's mention in the thread reaches the worker through ai-most on its machine, as in scenario 1 step 5; nothing else changes for the people.

## What the scenarios ask of the rules

- **Who may agree to a playbook:** the people on the playbook's approvers list (Decision 8); in scenario 1 the list holds the owner, so the devops person answers only his own step.
- **Who may post the agreement card:** the bots of the person the name belongs to (scenario 1, step 1–2).
- **One press, one agreement:** the record of scenario 1 step 4 cannot be used again for version 2 (scenario 2).
- **Six agent posts in a row pause a thread** (ai-most's loop limit): scenario 1 has a person's press in the middle; a long plan of agents only would stop — the plans channel goes to ai-most's loop-free channels, or the plan has a person's step.
