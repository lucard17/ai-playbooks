# Glossary — the domain words of this repo

Backticks in this repo mark things that exist in code (commands, CLI names, config keys, fields).
Domain words are plain prose and are defined here once; each entry points to the one canon file that owns its definition.
A document links a term at its first occurrence and uses plain words after that.

### actor
Whoever does a step: a session name, a role, or a person listed in `playbook.people`; a step may list several performers, any of whom may do it.
Defined in: [`openspec/specs/playbook/spec.md`](../openspec/specs/playbook/spec.md).

### agreement
The person's approval of the exact content of a playbook, recorded as the digest of what was read; any edit withdraws it, and only the person can give it — in the terminal by their own prompt, or with a chat button.
For a concept with the values of a case it is two, of the concept and of the values, and an edit withdraws only the part it touches.
Defined in: [`openspec/specs/playbook/spec.md`](../openspec/specs/playbook/spec.md).

### case
A folder that holds the values of one run of a concept (`values.env`) and its README; the agreement covers every file in it.
Defined in: [`openspec/specs/playbook/spec.md`](../openspec/specs/playbook/spec.md).

### concept
A reusable plan with `${NAME}` placeholders, read in place together with the values of a case; an edit of a concept withdraws the agreement of every case built on it.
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

### playbook
An agreed plan: steps with their actors, what each waits for, what proves it done and what happens if it fails, kept on disk with its journal.
Defined in: [`openspec/specs/playbook/spec.md`](../openspec/specs/playbook/spec.md).

### proof
What an actor gives when it marks a step done: a link, a number, an output; the tool refuses a mark without one.
Defined in: [`openspec/specs/playbook/spec.md`](../openspec/specs/playbook/spec.md).

### run
One carrying out of a playbook, from the person's go to its end; one the plugin made has an id of `run-` and twelve hex digits, no local record, and its steps are marked by that id.
Defined in: [`openspec/specs/playbook/spec.md`](../openspec/specs/playbook/spec.md).

### standing agreement
The person's one agreement to a concept as "may run without me", inside the bounds its `autorun:` block names; a run created by a listed bot within them is agreed by it, and any edit of the concept or of the files beside it withdraws it.
Defined in: [`openspec/specs/playbook/spec.md`](../openspec/specs/playbook/spec.md).
