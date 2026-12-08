# Design: playbook-approvers

## Context

`aimost confirm --to <logins>` takes a comma-separated list, mentions them in a thread, and a login outside the list may be refused.
`aimost confirm --json` says who pressed: `{"id", "answer", "by", "user_id", "record"}` on a yes (exit 0), without `record` on a no (exit 1).
The one adapter that reads it is `bridge.confirm_person` / `bridge.confirm_by`; this change reuses them with a list in `to`.

## Decisions

### The list is a header line
`Approvers: alice, bob` sits beside `Goal:` and `Curator:`, so it is in the text and in the digest; a change withdraws the agreement.
Logins compare without case.
With no line the approvers are `playbook.people`; with neither, any press is accepted as today.

### Who is the terminal
The terminal command carries no login, so the owner is `playbook.owner`, else the one person of `playbook.people`.
With an `Approvers:` line and no way to tell the owner, the terminal agreement is refused with the key to set; without a line it is accepted as before.

### A press by a non-approver
The safest answer is to agree nothing, say so where everyone sees it, and not to ask again by itself: a second card would invite the same press.
The ask ends with a failure naming both logins and a note goes into the thread; the person runs `ask` again.
An ai-most that does not say who pressed is accepted only when the one approver is also the only person of `playbook.people`, as for a person's step.

### Reminders live in the watch pass
A card is recorded in `cards.json` of the playbook when posted: key (`agree` or `step:<n>`), digest, time asked, time of the last reminder, and its end (asked + the card timeout).
`watch` reads it for every playbook, also a not-agreed one, and posts one reminder when the last post of the card (asked or reminded) is older than the interval; the time is recorded only when the post succeeded, so a failure is tried again at the next pass and two passes never post twice.
A card is dropped when it is past its end, when the agreement is current (for `agree`), or when the step is no longer waiting or the digest differs (for a step).
The `ask` process closes its card when it ends, whatever the answer.
The record holds the process id, its start time and its pid namespace; a card of another namespace is not judged by a local pid, only by its end.
No daemon: the timer run is the only clock.
The press window default is long (one day) because with the old hour the card would end exactly when the first reminder is due.

### "Done" and "Cannot"
ai-most has two buttons; the card says that yes is "Done" and no is "Cannot".
A no of the step's person journals `fail` with `via: chat` and the presser, so the fold applies "If not" (fix, stop, rollback, recovery) as for any failed step.
A no of a condition stays an answer of the condition.

### A changed plan
At every agreement the text of the files is kept in `agreed.json` of the playbook (not the files with bytes, such as a script of a case folder: those are only named).
The summary compares it with the text now by lines: added and removed per file.
The lines themselves go into the thread as a post before the card, because ai-most takes no code in a card and refuses text that looks like a command; every card field passes `plan_cards.fit` (one line, ai-most's limits, flags and command marks made plain).
The suite's fake `aimost` applies a copy of ai-most 0.2.1's rules (`tests/ai_most_confirm_rules.py`).
Without the copy (an agreement before this change) only the file names are given.
`watch` posts one "plan changed" note per digest into the thread, and posts none while a card for that digest is open; the card with buttons is posted by `ask`, because the call that posts a card waits for the press and the timer run must not.

## Known limits

The note of `watch` has no buttons; whoever sees it runs `aipb playbook ask <name>`.
A person's step whose "If not" is rollback gets the rollback mark and waits for its actor, as for any step.
