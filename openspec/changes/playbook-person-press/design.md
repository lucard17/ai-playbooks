# Design: playbook-person-press

## Context

`aimost confirm` returns exit 0, 1 or 2 and, from ai-most 0.2.1 with `--json`, prints `{"id", "by", "user_id", "record"}`; without the flag it prints one line with the id.
`--to <login>` mentions the person on the card; it does not narrow who may press, so the owner's press also returns 0.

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

### The author of an ok
The journal records the presser's login (`by`), or, for an unknown presser of a one-person install, the step's `who`.
The name the config gives "the person" is no longer used as the author of an ok.
