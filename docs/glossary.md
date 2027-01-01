# Glossary — the domain words of this repo

Backticks in this repo mark things that exist in code (commands, CLI names, config keys, fields).
Domain words are plain prose and are defined here once; each entry points to the one canon file that owns its definition.
A document links a term at its first occurrence and uses plain words after that.

### actor
Whoever does a step: a session name, a role, or a person listed in `playbook.people`; a step may list several performers, any of whom may do it.
Defined in: [`openspec/specs/playbook/spec.md`](../openspec/specs/playbook/spec.md).

### agreement
The person's approval of the exact content of a playbook, recorded as the digest of what was read; any edit withdraws it, and only the person can give it — in the terminal by their own prompt, or with a chat button.
For a concept with the values of a run it is two, of the concept and of the values, and an edit withdraws only the part it touches.
Defined in: [`openspec/specs/playbook/spec.md`](../openspec/specs/playbook/spec.md).

### mode
The kind of agreement a block playbook asks: strict, binding its exact bytes; flexible, binding its contract while its explanations (`say:`) and `note` may change without a new agreement; or draft, binding a frame once while its steps are recorded as revisions.
Defined in: [`openspec/specs/playbook/spec.md`](../openspec/specs/playbook/spec.md).

### contract
The executable part of a flexible playbook (and, as a frame, of a draft) that the agreement and every right bind: the steps' object, operations and criteria, their checkable bounds, and for a draft the frame headers; explanations (`say:`) and `note` stay outside it and may change without a new agreement.
Defined in: [`openspec/specs/playbook/spec.md`](../openspec/specs/playbook/spec.md).

### variant
One of two or more named ways a step of a flexible playbook says how to do its work, each with its own `do` and `ensure`; the step's actor chooses one for the attempt.
Defined in: [`openspec/specs/playbook/spec.md`](../openspec/specs/playbook/spec.md).

### run folder
A folder that holds the values of one run of a concept (`values.env`) and its README, before and after the [run](#run) is made; the agreement covers every file in it.
`--run <dir>` names it.
Defined in: [`openspec/specs/playbook/spec.md`](../openspec/specs/playbook/spec.md).

### concept
A reusable [playbook](#playbook) with `${NAME}` placeholders, read in place together with the values of a run; an edit of a concept withdraws the agreement of every run built on it.
Its file is `playbook.md` (`plan.md`, the old name, is still accepted; two playbooks of both names in one folder are refused, and an ordinary document called `playbook.md` is no concept); only a concept with one of these names, in its own folder, owns the files beside it.
A commit that renames the file is a new version: agree again.
Defined in: [`openspec/specs/playbook/spec.md`](../openspec/specs/playbook/spec.md).

### template
A shared [concept](#concept) with no values: a concept with the placeholders left as written, shared once; every run of it brings its own values, and a run asked for without all of them is refused.
The agreement of a template is the agreement of that text.
Defined in: [`openspec/specs/playbook/spec.md`](../openspec/specs/playbook/spec.md).

### curator
The session a playbook names to receive every mark, every stop and every overdue notice, and to bring the person the options when the work stops.
Defined in: [`openspec/specs/playbook/spec.md`](../openspec/specs/playbook/spec.md).

### handover
What the tool does after every mark: it tells each actor whose step may start now, once, and tells the person about their steps, a stop and the end of the playbook.
Defined in: [`openspec/specs/playbook/spec.md`](../openspec/specs/playbook/spec.md).

### journal
The append-only record of a playbook's marks: approvals, starts, proofs, failures, stops and the notices already sent.
Defined in: [`openspec/specs/playbook/spec.md`](../openspec/specs/playbook/spec.md).

### job
One step of a [run](#run) as the plugin's run page draws it: a box with the state word, the step id, its text, who has it and how long it took; the box is a link that puts the step in view, and the log below shows that step.
Defined in: [`openspec/specs/playbook/spec.md`](../openspec/specs/playbook/spec.md).

### pipeline
The steps of a [run](#run) as a left-to-right chain of [jobs](#job) on the run's page, in the playbook's order; no edge is made up, because the playbook gives none.
Defined in: [`openspec/specs/playbook/spec.md`](../openspec/specs/playbook/spec.md).

### playbook
The agreed template of work: steps with their actors, what each waits for, what proves it done and what happens if it fails.
People say only "playbook" for it and [run](#run) for one carrying out of it.
Defined in: [`openspec/specs/playbook/spec.md`](../openspec/specs/playbook/spec.md).

### proof
What an actor gives when it marks a step done: a link, a number, an output; the tool refuses a mark without one.
Defined in: [`openspec/specs/playbook/spec.md`](../openspec/specs/playbook/spec.md).

### run
One carrying out of a [playbook](#playbook), from the person's go to its end; one the plugin made has an id of `run-` and twelve hex digits, no local record, and its steps are marked by that id.
Defined in: [`openspec/specs/playbook/spec.md`](../openspec/specs/playbook/spec.md).

### strip
The row of small segments in the list of runs, one for each step of a [run](#run), shaped and written by the step's state; the server computes it on every answer from the run's events.
Defined in: [`openspec/specs/playbook/spec.md`](../openspec/specs/playbook/spec.md).

### standing agreement
The person's one agreement to a concept as "may run without me", inside the bounds its `autorun:` block names; a run created by a listed bot within them is agreed by it, and any edit of the concept or of the files beside it withdraws it for good; any confirmer may withdraw it.
The block may say `go: none` (runs a listed role starts begin at once without a go card; a person's Start still gets one) and `limit: none` (no limit on runs or drafts).
Defined in: [`openspec/specs/playbook/spec.md`](../openspec/specs/playbook/spec.md).

## Kinds of consent

A person consents in several ways; each is a press on a card, except where the table says nobody presses.
The [agreement](#agreement) and the [standing agreement](#standing-agreement) are defined above; the rest are here, and the table after them puts every kind side by side.

### approver
A person on the playbook's `Approvers:` line, or the person the playbook's name belongs to when it has no such line; only an approver's press agrees, goes, re-agrees or cancels for that playbook.
Decisions: D25, D42.

### confirmer
A person whose login is on the plugin setting `Confirmers`; where the setting is set, a press counts only if the person is also an approver, so a bot that writes an `Approvers:` line cannot widen the circle (the consent card of a grant goes to the confirmers who approve every playbook of its set; its withdraw card goes to every confirmer).
Decisions: D25, D64, D70.

### press record
The record that ai-most's edge keeps of a person's press on a card; the plugin reads it on the server and checks the card, the command line and the person before it stores an act, and one record gives one act.
Decisions: D25.

### go
The approver's press on the go card of a run, which lets the run begin; the card lives for the playbook's `Go within:` (30 minutes by default) and a run nobody pressed for lapses.
The go of a step marked `Confirm: yes` is a second, separate press, asked at that step's start and bound to the run's digest.
Decisions: D50, D56.

### mandate
What a go, a [standing agreement](#standing-agreement) or a [grant](#grant) lends to the commands of a run's steps, so that ai-most's confirm guard does not ask a card of its own for each command; nobody presses for it, the plugin reads it and answers yes or no with the reason, a go lends it for two hours from the press, and a run with `go: none` has it for the step's work commands only while the step's cap lasts — the step's own `within` (at most seven days), else two hours, counted from the moment the step became the current step in its round, which no mark of the step's own moves, and not from when it was taken.
Decisions: D50, D63, D64, D78.

### grant
The right of one role to run a set of playbooks — a folder, a tag or a list of names — for a term of at most seven days, given by one card to the confirmers who approve every playbook of the set; while it is current a run the role asks needs no go card when the concept says `go: none`; an edit of a playbook of its set withdraws it for good, and any confirmer may withdraw it.
Decisions: D64, D70, D77.

### re-agreement
The approver's press on a card in a run's thread that moves a run under way to a newer version of its playbook, when every step the run touched is still there with the same id; the marks of unchanged steps stay and a changed step is done again.
Decisions: D57, D60.

### withdraw card
The card, ordered only when asked for (the "Request withdraw" button of the page, `autorun-ask <name> off`, `grant-ask --off <id>`; not after the give), that takes a standing agreement or a grant back; it is an ask card with two buttons named by their words (`keep …` first, `withdraw … now` second), so a press of ✅ made from habit cannot withdraw by accident; for both it goes to every confirmer and any confirmer may press it.
Decisions: D65, D77, D82.

### cancel and archive cards
Two cards a person presses to end something as a whole: cancelling a run, and archiving or bringing back a playbook; the page may only order them, the press is the act, and a card gives one act for the state it was ordered in.
A run still waiting for its go is withdrawn by the bot that asked for it, with no card.
Decisions: D42, D46, D52.

### watchdog card
The ask card the plugin orders to the approvers who confirm when the step in hand of a running run has had no mark for its own `within:` (else `StepStaleAfter`): keep waiting, postpone for 1h to 7d, or end the run; only a person presses it, with no answer it is asked again three days later and from the third ask the runs channel hears it too, and once a week from the sixth ask, and a new step in hand or a new round closes it.
A run only mirrored from a local journal gets none and is shown as abandoned.
Decisions: D83.

Every kind side by side:

| kind | who presses | what it covers | how long it lives | how it ends | decisions |
| ---- | ---- | ---- | ---- | ---- | ---- |
| agreement | approver and confirmer, on the card in the playbook's thread; for a local playbook, the person's own prompt | the exact content of one version, as its digest | until the content changes; the card can be pressed for `Agree within:` (2 hours by default) | any edit or a new version | D25, D15 |
| go card | approver and confirmer | the start of one run | the card for `Go within:` (30 minutes by default) | the run lapses with no press, or is cancelled | D50 |
| go of a Confirm step | approver and confirmer | one start of that step, under the run's digest | until the step is started again after a take, or the run is moved to another version | a take, or a re-agreement, asks it again | D56, D15 |
| standing agreement | approver and confirmer | runs of one concept that a listed role asks, inside the `autorun:` bounds | its `term:` (at most 7 days; the card offers shorter steps) | the term, the withdraw card, or any edit of the concept or its files | D24, D63, D65 |
| `go: none` | nobody | runs a listed role asks start at once without a go card (a person's Start still gets one) | as long as the standing agreement or grant behind it | the end of that right | D51, D63, D64 |
| grant | approver of every playbook in the set and confirmer | a set of playbooks for one role | its term (at most 7 days) | the term, the withdraw card, or an edit of a playbook of the set | D64, D65, D70, D77 |
| re-agreement | approver and confirmer | one run under way, moved to a newer version | the card, for `Agree within:` (2 hours by default) | the press moves the run; ❌ or no press leaves it on its version | D57, D60 |
| mandate | nobody presses; the plugin reads it | the commands of the steps of one run | two hours from the go; with `go: none`, the step in hand: its own `within` (at most seven days), else two hours, from the moment the step became the current step in its round, and no longer than the standing agreement or grant | it ends with the go's two hours, with the step's time, or with the right behind it | D50, D63, D64, D78 |
| cancel or archive card | approver and confirmer; for a cancel also the person who asked for the run, and for a playbook the person its name belongs to | one act: cancel a run, or archive or restore a playbook | the card, and only while the state it was ordered for stands | the act is done once; a stale card is refused | D42, D46 |
| withdraw card | any confirmer, for a standing agreement as for a grant | taking back that one right | the shorter of its term and a week | `keep` changes nothing, `withdraw now` ends the right | D65, D70, D77 |
| watchdog card | approver and confirmer | one question: keep waiting, postpone, or end a run whose step went stale | the shorter of `StepStaleAfter` and 3 days | an answer holds the question back or ends the run; a new step in hand closes it; with no press it is asked again after 3 days | D83 |
