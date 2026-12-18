# Design: playbook-autorun

## Context

The [agreement](../../../docs/glossary.md#agreement) today is per run: a [run folder](../../../docs/glossary.md#run-folder) is a concept, values, a README and files, the `approve` record holds the digest, and the fold counts marks only under the current agreement.
A [concept](../../../docs/glossary.md#concept) has no agreement of its own.
Persons are `playbook.people`; actors are sessions and roles; who made a mark is `by`.
A session's name is its ai-most role (`aimost inbox name`), else the title of its transcript; its role is the `--agent` of the claude process above it — a title is never a role.

## Decisions

### 1. The `autorun:` block lives in the concept
```
autorun:
  by:     devops, builder
  values: HOST in (host-a, host-b); SERVICE in (api, worker); REASON any
  limit:  3 per 1d
```
- `by:` lists the bot roles that may create a run that starts by itself; a person in `by:` makes `check` refuse.
- `values:` bounds every value the concept uses: `NAME in (a, b, …)`, `NAME matches /regex/` (a full match, at most 200 characters), or `NAME any`, written out.
  A value the block does not name makes the block invalid, because an unbounded value is the hole.
- `limit:` is required: at most N runs started by autorun per period (`m`, `h`, `d`), counted over a sliding window from the concept's own journal.
- The block is part of the text the person reads and agrees to, so editing it withdraws the [standing agreement](../../../docs/glossary.md#standing-agreement).
  An include that carries the block is refused: it belongs in the concept file itself.

### 2. Values change parameters, never the structure
- In a concept with the block a placeholder may stand only in `do`, `ensure` and `require` (in a table, only in the Done-when cell).
  One in `who`, `after`, `within`, `for`, `if`, `else`, `confirm`, another table cell, the title or the block makes `check` refuse.
- A bounded value must be of the alphabet `[A-Za-z0-9._:/@,=+-]` — no `` ` ``, `$`, `|`, `;`, `#`, quotes, newlines or other line separators; anything else is out of bounds.
- A space is allowed only in a value bounded by an explicit `in (…)` list; for `any` and `matches` the alphabet excludes it, because `x --force -H root@evil` is argument injection.
- The parsed run must have the same skeleton as the concept parsed with its placeholders unexpanded: step ids, kinds, who, after, within, confirm, else, branches, groups, the number of steps, the curator and the modes.
  A mismatch is out of bounds.

### 3. The run's folder holds only `values.env`
A run started by autorun has no README and no files of its own: they would be written by the bot and never seen by the person.
A README or any other entry makes the run a draft.
The reason of the run is given as a value, bounded like any, and journaled.
`values.env` is read once, strictly: a control character or a line separator other than `\n`, a duplicate name or a parse error makes the run a draft, and the bound check uses the same parse result that is substituted.

### 4. The standing agreement
- The person types `/playbook autorun <concept> [off]` (or `/ai-playbooks:playbook autorun …`); the prompt hook applies it, as it applies every agreement.
  It is its own verb: `/playbook agree <concept>` is a step's ok in the grammar of the hook and never gives it.
- `<concept>` is the folder name of `<dir>/plan.md`, else the file name without `.md`, or a path.
  The name is looked up only in `playbook.concept_dirs` (default `work-plans`, relative to the repository of the session) and in the person's own records — never in the concepts of existing runs, because a bot writes those and a decoy copy could make the name ambiguous and keep a permission alive.
  `off` by name withdraws every active record of that name; a relative path is resolved in the session's directory; `off` of a name nobody agreed also lists the active records whose concept file moved.
- Two concepts of one name, and a concept reached through a symlink, are refused, naming the paths.
- Only `<dir>/plan.md` may carry the block: a flat concept has no files beside it in its digest, so a bot could edit its script unseen.
- Before agreeing, `aipb playbook show concept <name>` prints the concept expanded, the bound of each placeholder, the includes and the files beside it, and runs `check`; `aipb playbook concepts` lists the known ones with their status.
- The digest is of the concept, its includes and its `concept-file:` entries — the same keys and rules as a run's, minus values, README and case files — computed on its own, not derived from a run.
- Stored per concept in the data dir: `concepts/<sha of the real path>.json` holds the latest record (path, digest, who, when, the hashes of the files, active), `.lock` the per-concept lock, `.autoruns.jsonl` the append-only journal of starts, drafts and draft notices, `.history.jsonl` every give and off.
- Only the latest agreed digest counts: agree v1, agree v2, revert to v1 is not valid (ABA).
  `off` is sticky for that digest and stops no run already started — each is stopped as any run, `aipb playbook stop`.
- The verb's answer prints the concept's real path and the first eight characters of the digest, and the bounds the person has just allowed.
- Several persons: any person of `playbook.people` may give or withdraw it, and the record names who.
  A draft is not re-evaluated when the bounds are widened later.

### 5. Who may give it: not a bot
The verb is refused with the reason when the session is a role or a background one: any claude process above the hook with `--agent`, `--bg`, `--bg-spare`, `-p` or `--print`, read as `--flag=value` and `--flag value` and inside combined short flags like `-cp` (a bot in `claude --agent devops` can run `claude -p "/playbook autorun X"`, whose nearest claude is plain), or a session the helper `procs.in_background` finds in the background.
A relative path of the verb is resolved against the session's directory, not the hook process's.

#### The maintainer's own sessions started with `--agent`
This refuses the maintainer too, when the maintainer's session was started with `--agent`: a process cannot tell the maintainer from a bot of the same role.
The alternative — refuse only a background session and `-p` — would let such a session give the verb, and a bot that is interactive could then too.
Chosen: refuse every `--agent` session; the other is a dated line in `docs/backlog.md`.

### 6. A run started by autorun
`aipb playbook new [<name>] --case <dir>` takes the autorun path only for a caller whose **role** is in `by:` of the concept; anyone else — a person, a session without a role, a session whose title equals a role — gets the ordinary `new --case` (exit 0, a README required, a draft as always) and never counts toward the draft limit.
A bare script has no identity and cannot start an autorun: a trigger wakes the bot's session through its inbox, and the bot creates the run.
On the autorun path, all of these must hold:
1. the concept has a standing agreement, active and of the latest digest, and the hashes of the concept, its includes and its `concept-file:` entries equal those of the record;
2. the concept passes its own check and the run's folder holds only `values.env` (decision 3);
3. every value is inside its bound and of the safe alphabet (decision 2), and the skeleton is equal;
4. `check` of the run passes;
5. the limit window of the concept is not full.

Then `new` writes the run's `approve`: `by` the bot, `via: autorun`, `standing_by` the person, `standing` the digest, the recorded hashes of the files and the values.
The fold counts it as an agreement; the caller starts its steps at once.
Any failed condition makes the run a draft, with the reason on stderr and in the journal.
`new` exits 0 when agreed, 3 when created as a draft, 1 when refused (the name exists, no concept, too many drafts); `--json` prints the outcome.
A pair form (`--concept … --values …`) is not a door: it has no folder to hold to `values.env`.

### 7. One read, one lock
- The bounds are checked on the bytes whose hash goes into the run's `approve`: the bytes of every file of the agreement are read once, and the checked text, the spliced includes and the recorded digest all come from that read.
  A file swapped between the check and the record is then simply not agreed.
- Count, check, the `approve` and the append to the concept's journal are one step under the concept's lock (`flock`), taken before the playbook's own lock, so two simultaneous triggers cannot both pass a limit of one.
- The limit counts runs started by autorun per concept, from the concept's journal; deleting a run folder resets nothing.
- Drafts made by autorun are limited by the same number per window; beyond it `new` is refused (exit 1) until the person has looked at them.
  The person gets one summary line per period for them, not one per draft.

### 8. Persons inside
A person's step, a Confirm step's go and a person's condition are unchanged: they wait for the person.
`check` warns when a concept with the block has such a step: "this playbook stops for a person at step N".

### 9. What the person sees
- `show` and `ls` mark the run: "agreed by autorun (standing agreement of <person> @<digest8>), started by <bot>"; a draft made by autorun says by whom and why.
- After a start the person gets one line: the playbook's thread when there is one, else the inbox of the session where the standing agreement was given (never a direct message).
  It names the caller, the values, the standing agreement and the command that stops the run.
- Every notice about such a run carries "(agreed by autorun: …)".

### 10. The invariant is modified, not bypassed
The spec delta modifies "Only the person agrees": the one exception is a run inside a current standing agreement, written only by `new`.
The skill's "there is no such command" is updated accordingly.

### 11. Honest limit: the protection is procedural on one OS user
Setting `CLAUDE_CODE_SESSION_ID`, writing a role into the process's command line, running outside the claude chain (`setsid`, `systemd-run`) or calling the hook handler directly bypasses the role and verb checks; they keep an honest or confused bot inside the bounds, nothing more.
A chat plugin with accounts is where this is enforced.
Within the checks, the role is read from the `--agent` of the caller's own claude process — never from a title, a free-text name or a file a bot could write.

A role session restarted as `claude --resume <sid or name>` (`-r`, `--continue`, `-c`) has no `--agent`.
ai-most cannot say which role owns a session id: `aimost inbox name <sid>` answers with the session's title, and `inbox known` says only whether a role of that name exists.
So a process that was resumed is judged by the names it goes by (the name resumed, `-n`, its title), and only to REFUSE the verb: one that `inbox known` says is a role refuses it; when ai-most is installed but gives no answer for any one of the names (no answer at all, or a name missing from it), the verb is refused too (fail closed); a resumed session whose names are all ordinary is a person's.
A name never credits a role: the role for `by:` and `new --case` is the `--agent` of the claude process, so a session merely named or titled like a role, or a bot that spawns `claude -p -n devops --resume devops "aipb playbook new --case …"`, gets a draft, not the autorun path.
A claude that is not the nearest one up the chain, was resumed (`--continue`, bare `--resume`) and goes by no name at all is refused too: a claude nested in another claude is never a person typing.
Residual gap: the nearest claude of a session resumed by a **session id** or `--continue` that goes by no name known to ai-most and has no title (no `-n`, no title in the transcript), or whose title is not the role name, is taken as a person's.
The source version closed this with a restart recipe keyed by session id, which this tool does not have; ai-most would have to answer "which role owns this session id".

## Differences from the version in ai-most-agents

The first version of this change (a closed pull request of ai-most-agents) was written against the session layer of that tool: return recipes (the role of a session read from a file, verified against the session id), panes, a tab opener.
Here none of it exists: the role is the `--agent` of the process, delivery is `aimost` only, state lives under `ai-playbooks`, and a name the person gives is a role ai-most knows.
Every guard of that version is kept; the role-from-recipe and recipe-with-agent checks collapse into the process check.
That check is not the stricter of the two: the recipe knew a role session restarted with `--resume`, the process check does not see `--agent` there and relies on the name through ai-most (decision 11, residual gap).

## Resolved (the maintainer, 06.12)

1. A value the concept uses but the block does not name makes the block invalid — `check` refuses.
2. The person is told of every autorun start, one line.
3. A run outside the bounds or over the limit is created as a draft and waits for the person, with the reason.

## Open Questions

None.
