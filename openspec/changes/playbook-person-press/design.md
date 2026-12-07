# Design: playbook-person-press

## Context

`aimost confirm` returns exit 0, 1 or 2. From ai-most 0.2.1 with `--json` it prints one object for both outcomes: `{"id", "by", "user_id", "record", "answer": "yes"}` on exit 0 and `{"id", "by", "user_id", "answer": "no"}` on exit 1; without the flag it prints one line with the id.
By default ai-most posts the card into the machine owner's direct messages; `--to <login>` mentions the person only in a channel or thread, and it does not narrow who may press, so the owner's press also returns 0.

### The card goes into the plan's thread
The card is posted with `--thread <root>` of the plan's chat thread, so the person sees it and is mentioned there.
The thread is the one the playbook already has, or one created on the spot; if none can be had (no bridge, the post failed), the ask fails with "cannot ask: no chat thread for the playbook" and nothing is asked or marked.

## Decisions

### The check is on `by`, not on `--to`
`--to` is only an address.
What makes the ok honest is the comparison of the presser with the step's `who` after the press.
A press by anyone else marks nothing and is reported with both names.

### One adapter for the contract
`bridge.confirm_by` reads who pressed from the stdout of `confirm --json`; `bridge.confirm_person` makes the call.
If the contract changes, only these two functions change.
Anything that is not a JSON object with a non-empty string `by` means "unknown".

### Old ai-most
An ai-most before 0.2.1 refuses `--json` (exit 2, "unrecognized arguments") before it posts anything, so the call is repeated once without the flag and `by` is unknown.
An unknown presser is accepted only when `who` is the only person in `playbook.people`, which is today's behaviour of a one-person install; with two or more persons it is refused.

### A press of no
The presser is read on exit 1 as well.
A no from the right person declines a step or decides a condition as no; a no from a known wrong presser is not counted and the failure names both.
A no of a step from an unknown presser is just declined (it marks nothing anyway); a no of a condition from an unknown presser with two or more persons decides nothing.

### Known limits
On an install with a single person an unknown presser is accepted, so the owner's press can then mark that person's step; the check closes only with an ai-most that says who pressed.
The owner's terminal command `/playbook agree <plan> <n>` can still mark a person's step; that is as before.

### The author of an ok
The journal records the presser's login (`by`), or, for an unknown presser of a one-person install, the step's `who`.
The name the config gives "the person" is no longer used as the author of an ok.
