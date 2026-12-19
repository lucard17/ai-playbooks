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

### run folder
A folder that holds the values of one run of a concept (`values.env`) and its README, before and after the [run](#run) is made; the agreement covers every file in it.
`--run <dir>` names it.
Defined in: [`openspec/specs/playbook/spec.md`](../openspec/specs/playbook/spec.md).

### concept
A reusable [playbook](#playbook) with `${NAME}` placeholders, read in place together with the values of a run; an edit of a concept withdraws the agreement of every run built on it.
Its file is `playbook.md` (`plan.md`, the old name, is still accepted; two playbooks of both names in one folder are refused, and an ordinary document called `playbook.md` is no concept); only a concept with one of these names, in its own folder, owns the files beside it.
A commit that renames the file is a new version: agree again.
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
The person's one agreement to a concept as "may run without me", inside the bounds its `autorun:` block names; a run created by a listed bot within them is agreed by it, and any edit of the concept or of the files beside it withdraws it.
The block may say `go: none` (runs a listed role starts begin at once without a go card; a person's Start still gets one) and `limit: none` (no limit on runs or drafts).
Defined in: [`openspec/specs/playbook/spec.md`](../openspec/specs/playbook/spec.md).
