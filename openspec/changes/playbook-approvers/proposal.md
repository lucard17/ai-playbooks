# Change: named approvers, one press agrees, reminders, "Cannot" for a person's step, a card for a changed plan

## Why

Today any press of the plan's agreement button, or the terminal command of the machine owner, agrees to the whole playbook, and a person's step has only "done".
Nobody is named as the one who may agree, an unanswered card waits silently, a person who cannot do their step has no way to say so, and a plan edited after the agreement is asked again without saying what changed.

## What changes

- A plan names its approvers in a header line `Approvers: <login>, <login>`; the line is part of the text, so it is in the digest and a change of it is a new version.
  `aipb playbook ask <name>` and the terminal `/playbook agree <name>` agree only for an approver.
  Without the line the approvers are the persons of `playbook.people` (a placeholder default: today's behaviour, limited to that list).
  `check` reports an approver who is not in `playbook.people`.
- The agreement card goes into the plan's chat thread, addressed to all approvers: `aimost confirm --to <approvers> --thread <thread> --json`; the press of any one approver agrees.
  A press by anyone else agrees nothing, a note naming both goes into the thread, and the ask ends with a failure (the card is not re-posted by itself).
  Where the plan has no chat thread the card goes to the owner's direct messages as before, and who pressed is still checked when ai-most says it.
- An unanswered agreement card or person's card gets a reminder in the plan's thread after one hour, and then once per hour at most, until it is pressed, expires, or stops being valid.
  The reminder is made by the existing `aipb playbook watch` pass; the card is recorded in a small state file when it is posted.
  The interval is `playbook.remind_after` seconds (default 3600).
  The press window of these cards is `playbook.card_timeout` (default: `playbook.ask_timeout` if set, else one day), so that a reminder can come before the card expires.
- A person's step is answered by the card's two buttons: yes means "Done" and marks the step done with the presser and the time as the proof; no means "Cannot" and marks the step failed, and the step's "If not" runs as for any failed step.
  A "Cannot" counts only from the step's person; from an unknown presser with several persons listed it is only declined.
- When the plan was changed after the agreement, the next `ask` posts the changed lines into the thread as a post of its own before the card (at most 20 lines of 120 characters, then only the count of the rest; the value of a variable named like a token, key, secret or password is never shown), the card begins with one line "plan changed: N files (names), +A -R" (names only when the agreed text was not kept), and the next `watch` pass says the same once into the thread.
  Steps done and untouched keep their marks, as before.
- The terminal owner is `playbook.owner` when set, else the one person of `playbook.people`; with an `Approvers:` line and an owner that cannot be told, the terminal agreement is refused.

## Impact

- Spec: `playbook` — requirements added, one modified (a person's press of no).
- Code: `src/aipb/plan_format.py` (the header line, the check), `src/aipb/plan.py` (`approvers`, `agreer`, `ask`, `ask_step`, `approve`), `src/aipb/plan_cards.py` (new: the card state, reminders, the change summary), `src/aipb/plan_handover.py` (`watch`), `src/aipb/plan_store.py` and `src/aipb/plan_source.py` (the agreed copy), `src/aipb/config.py`.
- Tests: `tests/test_plan_approvers.py`; mutations `tools/mutations-playbook-approvers.json`.

## Out of scope

Agreement that needs several approvers at once, a per-step approver, and a card with a button for the agreement posted by `watch` itself (the card with buttons is posted by `ask`, which waits for the press).
