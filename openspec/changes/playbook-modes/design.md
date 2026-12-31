# Design — playbook-modes (strict and flexible agreement modes)

## Context

What the person agrees to is bound by a digest: the agreement of a shared playbook, the standing agreement of a concept, the snapshot of a grant, the `sha` of every journal mark and the mandate a go lends all name it.
Digest v2 is the sha256 of `digest v2\n` and one line per file: the concept's bytes, the values, the README, the includes in the order of their lines, then the other files of the concept folder; a plain playbook is one `plan` entry.
The plugin computes the same digest from its stored copies (D50, `digest.go`), and `conceptDigest` — the digest over the concept, its includes and its files — is what a standing agreement, a grant and a run's currency are keyed on.

The block playbook (`plan_blocks.py` on the tool side, `plan_parse.go` on the plugin side) parses a fenced `playbook` block into the step shape the table format shares: `who`, `after`, `within`, `not-before`, `not-after`, `require`, `do`, `ensure`, `else`, `say`, `when`, loops, conditions, recovery steps.
A step's fingerprint `sfp` is the sha256 of the step's canonical JSON without `say` — it carries a mark across an edit; the parsed step carries its line number, so an edit that adds or drops a line above a step changes the fingerprint of the steps below.

Every edit withdraws: the agreement ends (the digest changed), a standing agreement no longer covers the digest, a grant is withdrawn for its whole set (D77), a running run is offered a re-agreement card that moves it to the new version (same run id, marks kept by `sfp`), and the steps whose fingerprint changed are proved again.
A run is re-agreed at most once: after it moved to a version, no further re-agreement is offered to it.

A long intake decomposed into a host, a VM and an application playbook (a generator builds one playbook per object, no variables; a one-day grant covers the set; runs start under `autorun go: none`) needs the opposite for small things: fix a word in the explanation, add a link to the evidence, choose one of two ways of doing a step the person already agreed to.
This change adds a mode for that, chosen by the person at agreement; strict stays the default and is today's behaviour unchanged.

## Decisions

### D1. A mode line, block playbooks only

A block playbook may carry the header line `Mode: strict` or `Mode: flexible` with the other header lines (`Title`, `Goal`, `Approvers`, `Curator`, `Channel`, `Actors`, `Go`, `Go within`, `Agree within`, `Lock`, `Night`, `Tags`).
Without the line the mode is `strict`; `strict` written out is the same as absent.
`check` refuses any other value (one sentence naming the two), a `Mode:` line written twice, and a `Mode:` line in a table plan or a concept without a `playbook` block (`Mode: is for a playbook written as blocks`).
The mode is part of the contract under both modes: it is never masked (D2), so a change of the line changes the digest and needs an agreement.
An executor cannot switch a playbook to flexible by an edit: the edit would end the agreement it works under.
A strict playbook is byte for byte what today is: the digest formula, the fingerprints, the cards and the checks do not change because the line exists; a plan without `Mode:` has no `mode` key in its parsed form (the parser vectors stay as they are), and an agreed playbook with no mode reads as strict.

### D2. The contract of a flexible playbook: the masked concept

In a flexible playbook the sha256 that the digest takes for the plan's text is not the sha256 of the bytes but the **contract sha**: `sha256("flexible v1\n" + masked(text))`, where `masked(text)` is the concept text with two things changed and every other byte kept:

- each `say:` line (a field of a step, a condition or a recovery) is cut right after the keyword: the indent and `say:` stay, the words after it and any trailing comment are dropped;
- every `note` block (the `note` line of a step, a condition or a recovery, and all continuation lines indented deeper than it) is removed, lines and line breaks together.

`masked` is computed from the parsed block: the parser exposes the line span of every `say:` line and every `note` block (D3); a text that does not parse has no contract sha — the version is refused as a plan that does not parse, as today.
`note` is free text, any wording and any links: one first line after the keyword and any number of continuation lines indented deeper.
`check` places no rule on its words (a section like `do`), and refuses `note` in a strict playbook and on a table plan.

The digest entries of a flexible playbook are the entries of digest v2 with one substitution: the sha256 of the entry that carries the plan's text — `concept` for a concept, `plan` for a plain block playbook — and of every `include:` entry is the contract sha of that text.
Values, README, the other files of the concept folder (bytes and executable bit) and the order of the entries stay exactly as digest v2 says.
So a flexible digest is an ordinary digest v2 string of other content; `conceptDigest`, `VersionDigest`, the agreements, the standing agreements, the grants, the runs, the marks and the mandate need no new field, table or migration, and two versions of one contract have one digest.
Both implementations produce the same masked text and the same contract sha; shared vectors (`tests/vectors/flexible-contract.json`) hold texts with `say:` on steps, conditions, recovery and loops, multi-line `note` blocks, an include, a table plan, a strict plan, and the expected contract sha of each.

An edit of anything the mask does not cut changes the contract sha: the headers (the goal included), the proposal's paragraphs, `who`, `after`, the windows, `require`, `do`, `ensure`, `else`, `when`, the conditions of loops and ifs, all variants, the values, the README, the files and the includes outside their `say:`/`note` spans.
The tool never judges that two texts mean the same: the equivalence is the declared spans and nothing else.

### D3. Grammar: `note` and `variant`

`note` is a section of a `step`, a condition (`if`) or a `recovery`, as `do` is: `note <first line>` and continuation lines indented deeper than the keyword.
It is parsed into the step's `note` (the same shape as `do`); no value of a run is substituted in it and `check` places no rule on its text, save that it holds no invisible or control character (checked as `say` is).

A `step` or a `recovery` of a flexible playbook may declare two or more **variants** instead of its own `do` and `ensure`:

```
step 0400-install
  who:     infra-1
  say:     Install the application
  variant fresh
    do      install the application from the agreed package source
    ensure  the service answers 200 on /healthz
  variant repair
    do      find the missing parts and install only those
    ensure  the service answers 200 on /healthz and the version is the agreed one
  else    stop
```

`variant <name>` opens a block inside the step; its fields, indented deeper than the `variant` line, are `do` and `ensure`, both required, each with its own continuation lines as in a step.
A name matches `[a-z][a-z0-9_-]*`, at most 24 characters, unique in the step.
`check` refuses: one variant only (`a step with variants names two or more`); a variant without `do` or without `ensure`; a step with variants that also has a `do` or an `ensure` of its own; a variant in a strict playbook or on a table plan; a variant on a condition (`if`).
`require`, `else`, `who`, `say`, `after`, the windows and `note` stay fields of the step, common to its variants.
Variants of a loop body are unrolled with the loop.
In the parsed step the variants are `variants`: an object `{name: {"do": …, "ensure": …}}` in source order of the names; the parsed shape is shared with the plugin by the parser vectors.

### D4. The flexible fingerprint

In a flexible playbook `sfp` is `sha256` of `pyJSON(step minus say, note, line)` — the parsed step without the two explanatory fields and without its line number.
Every other field (variants included) is in it: an edit of a variant's text, of `do`, `ensure`, `who` or `else` changes the fingerprint of that step; an edit of an explanation above a step, which moves its line number, changes no fingerprint.
In a strict playbook `sfp` is as today (`step minus say` only, the line number included).
The mode decides the formula; a switch of the mode is another digest, so no mark crosses modes.

### D5. An allowed edit: what it does, and the pointer to fresh explanations

A version of a flexible playbook whose digest equals the digest an agreement is of is **an allowed edit** — the contract is unchanged; an active agreement record stands by digest and covers every version whose digest equals the agreed digest, with no new record written.
Publish and git import accept it as a new version (the text differs; the same text as the latest is refused as today) and keep both texts in the version history; the newer number carries the newer text and is the version a run started later takes.
For an allowed edit:
- no consent card is ordered (the digest keeps its agreement: the rule "an edit to a digest that has an active agreement orders nothing" already says it);
- a standing agreement and a grant stay active: the snapshot's digest of the playbook is the same, so `set_digest` is the same, the grant is not withdrawn (D77 withdraws a grant when a playbook's digest differs from the snapshot's — here it does not);
- a run under way stays on its version; the agreement of its digest stands, so no re-agreement card is ordered (`offerReagree` answers nothing), its marks pass, its mandate is answered as before; the steps it shows are the steps of its version;
- no clock moves: a term (`until`) of a standing agreement or a grant, a step's `within` counted from its round, the two hours of a go and a card's life stay what they were; a withdrawal works exactly as before;
- no mark is lost: the digest is unchanged and the flexible fingerprint ignores a moved line.

**The pointer to fresh explanations.** A run stays on its version, but a reader must find the newer explanations of the same contract without the run's executable text being replaced.
`aipb playbook show <run-id>` SHALL print one line when the playbook's latest version has the same contract digest and another text: `explanations: version <N> has the same contract; say and note differ — aipb playbook show <run-id> --explanations` (with the link of the playbook page when the server gives a link), and `--explanations` prints the diff of the explanatory fields between the run's version and that version, saying that the object, operations and criteria are unchanged.
The run's steps, commands and proofs are the version's own; the link and the diff do not replace them.
The run page shows the same pointer line and link.

### D6. A contract edit: what is carried, what is proved again, and the run's right

A **contract edit** is any edit that changes the digest; it is the path of today: the agreement of the old digest ends, a standing agreement no longer covers it, a grant is withdrawn for the whole of its set (D77), and a running run is offered the re-agreement card that moves it to the new version under the same run id.

**What a re-agreement carries.** In a flexible playbook a mark SHALL be carried to the new version only when all of these hold:
- its step's `sfp` is unchanged;
- every step in the transitive `after` closure of the step has an unchanged `sfp` — nothing the step rests on changed;
- the values the step reads (the `${NAME}` its fields use) and the files of the playbook its text names (a file entry's path or base name as a whole token in its `do`, `ensure`, `require` or `else`) are unchanged between the two versions.
Otherwise the mark is dropped and the step returns to waiting: its proof is checked again.
The drops are transitive — a step depending on a dropped step is dropped too.
Steps neither changed nor downstream of a change, that read no changed value and name no changed file, keep their marks ("independent marks").
The journal stays append-only: the old records under the old digest and the new records under the new one are both in the run's history.
So changing the object of a step — a VMID in a value, in a file, or in the text of a step that hands the object over — never lets the same text of a dependent step confirm the new object: the object's carrier changed its fingerprint (or its value/file is named by the dependent step), and everything after it is proved again.
In a strict playbook the carry stays by `sfp` as today (a documented limit: the depender with unchanged text keeps its mark).

**The run's right.** A run that began without a go card stands on a right of its digest: a standing agreement of the playbook or a grant of its role covering the playbook (D63, D64).
A contract edit ends that right (the standing agreement is withdrawn; the grant is withdrawn for its set).
Such a run SHALL be moved by a re-agreement only to a digest for which its role has a current right at the moment of the press: the active standing agreement of the playbook at the new digest, else the active grant of the run's role covering the playbook at the new digest (standing first, as the request takes them).
The re-agreement then also re-binds the run: its `standing_id` or `grant_id` becomes the id of that right, and the `reagreed` record names the version and the right.
Without a current right of the new digest the re-agreement card SHALL NOT be ordered: the run stays on its version and stands at its next mark with `agreement-ended`, and the way forward is a new right (a new standing agreement or a new grant card of the new digest) and then a re-agreement or a new run.
A run with a go card needs no right: its re-agreement moves it as today with its go and its lock kept.

### D7. A variant choice belongs to an attempt of a round

A step (a recovery step included) with variants has two kinds of choice:

- a **preliminary choice** — a `choose` record made before the step is started, which applies only to that step's next `start` in the same round: another `choose` replaces it, and a `take`, a `wait`, a new round or the `start` that uses it drops it;
- the **attempt's variant** — the variant a `start` names (`--variant`, or the preliminary choice of that round when `--variant` is not given), kept in the `start` record of the numbered **attempt**.

An **attempt** is one `start` of the step: its number is the ordinal of that start among the starts of that step in the run, never reused (1, 2, 3, …).
The attempt's variant stays for the whole attempt: a `take` keeps it (the new holder continues the same attempt, the old holder's later marks are refused), and only a new start opens a new attempt (a new number).
A **round** opens where the mandate cap counts its start (D78: the step becomes the current step of its pass — its predecessors done or skipped, a loop pass after a yes, a recovery step turned on, a failure of the step's own `else fix` or `else rollback` when the step was held; the run's start for a step without predecessors).
Every start — after a `fail` with `fix` remaining (a new round), a loop pass, a recovery, a `wait` — opens a new attempt with a number of its own and needs its own variant: no choice crosses a round or an attempt.
The old records stay in the journal.

**Records.** A preliminary choice is a record of the run's journal: `{"ev": "variant", "step": <step>, "value": "<name>", "why": "<reason>", "by": <actor>, "sid": …, "sha": <digest of the run's version>, "sfp": <fingerprint of the step>, "round": <the round number>, "t": …, "via": …}`; a `start` of a variant step carries the attempt's variant in its own record (`value`, `round`, `attempt`, `why`), written in one transition with the start (atomic): neither the variant without the start nor the start without a variant is written.
The plugin returns the attempt number with the answer of a mark (the CLI prints `attempt N`), and `show` prints it for the step in hand.

**Commands and rules.**
- `aipb playbook choose <name|run-id> <step> <variant> --why "<reason>"` — a preliminary choice: only while the step is in hand and not started in its current attempt (an unstarted step, or one just marked `wait`); a started step refuses (`the step is started: close it first — fail or wait — then choose in the next attempt`); the choice replaces an earlier preliminary choice of the same round;
- `aipb playbook start <name|run-id> <step> [--variant <name>] --why "<reason>"` — opens an attempt: with `--variant` the variant is chosen and started in one record; without it the preliminary choice of the round is used; with neither the start is refused (`the step has variants: name one — variant a, b`);
- a name SHALL be one the step declares; `--why` is required (`missing`); only a performer of the step may choose or start; on a running step of several performers only its holder.
- `take`: a takeover of a started step keeps the attempt and its variant (the way was chosen for the attempt, not for the person); the old holder's marks after the take are refused (`held by <who>`); the new holder works under the same variant and closes the attempt as any holder.
  A preliminary choice never outlives a take.
- `done`, `fail` and `wait` of a variant step SHALL name the attempt they close (`attempt`) and the variant of that attempt; a mark is accepted only when its attempt is the step's current open attempt and its variant is that attempt's: `the step is in attempt N: a mark of attempt M is refused`; `the step's variant is <name>: a done of <old> is refused`.
  So a late `done` of an earlier attempt is refused even when the same actor chose the same variant name again in the next attempt, and whatever moved the step on (another attempt, a round, a holder, a re-agreement) does not validate it.
  A mark is written nowhere when refused.
- **Roles only.** A variant step SHALL name a role or a bot in `who:`, not a person and not a value: `check` refuses a variant step whose `who:` names a person or holds a `${NAME}` (a person's step is her card and cannot choose a variant), and the server applies the person rule to the resolved plan with values at publish, git import, agreement, the run request and re-agreement.
- **Closing the attempt before changing the way.** A started step cannot change its variant by a `choose`: the actor closes the attempt on the record first — `fail --why "…"` (its outcome and the reasons are in the journal) or `wait --why "…"` when its `require` does not hold — and the next attempt names its variant again.
  A change of variant never re-records, re-posts or validates anything done under another variant: the previous records stay as they were, and the new attempt is proved anew against its own `ensure`.
  The guide says to check the live state before the next attempt (a step that may have run something is verified, not repeated blindly).
- **Races.** The plugin's transitions are atomic per run (`transit`): two performers who `start` at once — the first admitted wins (its record stands), the second is refused naming the state (`started by <who>`, `the step is in attempt N`).
  A `choose` arriving after a `choose` in the same round replaces it (the later record is the choice of the round; one preliminary choice per round), so two concurrent `choose` both being admitted leave the later as the choice; a `choose` racing a `start` or a `take` is refused by the state (`the step is started: close it first — fail or wait — then choose in the next attempt`), and a `done` racing a new attempt's `start` is refused by the attempt (`the step is in attempt N: a mark of attempt M is refused`).
  The store admits each transition against the run as it was at that moment; the other sees the state changed and is refused.
  The local journal appends under its file lock with the same check of the state read under the lock.

### D8. The mandate covers the chosen variant, and nothing else

For a step with variants, what the mandate compares a work command with is the `do` of the variant of the step's current attempt (D7) — the variant its `start` named; with no attempt open (the step is not started) no work command is covered, though a preliminary `choose` may exist (its marks are: the `start`, a `choose`, a `fail` and a `wait` are marks of the step).
The `do` of a variant that was not chosen is never covered, nor is a previous attempt's choice, and a `note` is never covered: the text a mandate reads is the current attempt's chosen variant's `do` and nothing written in a `note` or a `say:`.
The `why` of a covered answer names the variant: `the go of run <id> (step <step>, @<by>) covers the command: step's command (variant <name>)`.
The mark pattern of the route accepts `choose` as a mark verb (`aipb playbook (start|done|fail|wait|stop|decide|choose) <run-id> <step> …`); the ai-most plugin `contrib/aimost/playbooks.py` (version 0.5.0) names `choose` in its mark pattern for the `run=` query the same way it names the other verbs.
A mark of a variant step may carry `--attempt <n>`; the mark pattern keeps it as a plain trailing word.

### D9. The owner sees the mode, the allowance, and what is agreed

**The agreement card.** The card of a flexible playbook's agreement carries one line naming the mode and the allowance: `Mode: flexible — explanations (say, note) and the choice of a step's variant may change without a new agreement; the object, the operations and the criteria are agreed as written.`
A strict playbook's card is unchanged.
**The separation in the text the person reads.** The plan posted into the playbook's thread for a flexible playbook SHALL show the two parts of every step apart: under `Agreed (object, operations, criteria)` — `who`, `after`, the windows, `require`, `do`, `ensure`, `else`, the variants — and under `Explanations (may change without a new agreement)` — `say` and `note`.
The labels are made by the tool: a line inside a `say:` or a `note` is rendered as text of that block (indented and escaped), so a note cannot pose as the agreed part of a step nor as a label, and the allowance line sits in the card where no playbook text goes.
A test pins a misleading text (a `note` opening with `Agreed: …` and a command) and shows the reader sees it as an explanation and the mandate covers nothing from it.
**The grant card.** The consent card of a grant on a set (any term; a one-day grant included) SHALL name, for every playbook of the snapshot, whether it is flexible and what may change without a new grant: a flexible playbook may take an allowed edit (explanations, a variant choice) and the grant stays; an edit of its contract withdraws the grant for the whole set as today; a strict playbook withdraws it at any edit.
The card says so in words a person reads, a flexible playbook marked so, and the plan post of each playbook in the thread keeps the separation above.
**The tool and the pages.** `aipb playbook show` prints `Mode: flexible` (nothing for strict), each step's variants and, for a run, the chosen variant of the step in hand; `render --format md` prints them; `check` reports `Mode: flexible — N variants in M steps`.
The playbook's page and a run's page show the mode and the chosen variant of the step in hand.

### D10. A stable contract identifier for builders

A generator that records into a child playbook which parent contract its work rests on cannot hash the parent's full text: an allowed edit of the parent's `say:`/`note` would change that hash and the child's `do`, and a rebuild would change the child's contract.
The tool SHALL give the contract identifier: `aipb playbook contract <name|run-id>` and `aipb playbook contract --concept <file> [--values <file>]` print on standard output one line with the contract digest (64 lower-case hex) — the digest the agreement of that playbook is of — and exit 0; `--json` prints `{"contract": "<64 hex>", "mode": "strict|flexible", "digest": "<64 hex>"}`.
In a flexible playbook the identifier equals the digest of its contract and is unchanged by allowed edits; in a strict playbook it is the digest of the bytes.
For a standalone flexible `playbook.md` (no values, no neighbouring files) the contract identifier and the digest of that playbook are one string, and a test pins that equality (both the printed line and the `--json` fields).
A builder writes the parent's contract id into the child's `do` and keeps the parent's full text sha256 in its manifest for audit.
So a rebuild of the child after an allowed edit of the parent leaves the child's text, digest and grant untouched, while a change of the parent's `do` (or any contract part) changes the identifier, the child's `do` and its contract — the child's check of the parent is not weakened: it names the same contract the parent's agreement binds.

### D11. Two notes for the guide

`docs/guide.md` states two limits beside the re-agreement rules: a run is re-agreed at most once (after it moved to a version, a further version is not offered to it — a further contract edit means a new run); and a re-agreement is not a restoration of a withdrawn right: a standing agreement or a grant ended by an edit is given again only by a new consent card (a new id, a new term), and a run without a go card needs a right of the new digest before a re-agreement can move it (D6).

### D12. `Mode: draft`: one agreement for a frame, the steps written as the work goes

A block playbook may take the third mode `Mode: draft` (beside strict and flexible; a table plan and a `Mode: draft` with no block are refused by `check`).
The draft's agreement binds its **frame** and not its steps:

- the ordinary headers — `Title`, `Goal`, `Approvers`, `Curator`, `Channel`, `Actors`, `Go`, `Go within`, `Agree within`, `Lock`, `Night`, `Tags` — the concept's `values`, README, files and includes;
- the frame headers of this decision:
  - `Author: <actor>` — the role or person who writes and changes the step revisions; one name;
  - `Performers: <actor>, <actor>, …` — who may execute the steps; every step's `who:` SHALL be one of these names;
  - `Allow <name>: <operation words>` — one or more named operations with **exact words and restricted arguments**: the words of the command, with `*` standing for exactly one word (a pattern of the same word count as the command; the name is `[a-z][a-z0-9-]*`, unique).
    What says what and where is literal and never `*`: the program (the first word), its subcommand, the target and the profile; `*` stands only for a variable word, and a word that fills it SHALL be one of the frame's declared values (the concept's `values` and the literals of the pattern) — a free string, another target or another flag is refused.
    A command that matches two different `Allow` names is ambiguous and refused;
  - `Order: <name>, <name>, …` — optional, the order of the allowed operations: an operation at a position MAY be used by a step only when the operations before it were proved done by completed steps of the run — the live evidence is the `done` marks of the completed steps' current revisions (their `do` commands that match the earlier `Allow`); a command named in `else`, `require` or `ensure` is a check, not a proof of work, and does not satisfy the order;
  - `Once: <name>, <name>, …` — optional: the allowed operations that are one-time in the whole draft run (a change that must not be applied twice); each name is an `Allow` name, unique, and an operation not listed stays repeatable (a read check does not need the limit);
  - `Require: <condition>` — optional, repeatable: mandatory conditions printed at every start, checked by the actor (as a step's `require` is);
  - `Must: <criterion>` — one or more acceptance criteria of the whole draft, each checkable as a step's `ensure` is (a number, a link, an inline command or a state word);
  - `Attempts: <N>` — a whole number 1 to 99: the limit of attempts for the whole draft — every `start` of any step of the run is one attempt, a new step id does not reset the limit, an attempt past the limit is refused until the person agrees a new frame; the limit counts `start` records only and a command executed again inside the same attempt (any number of commands) is not a new attempt.
- the frame's word is the term of the right that agrees it: a grant's or a standing agreement's term (D15); on the go-card path the go's own life.

The steps of a draft are **not** in the contract: they live as step revisions in the journal (D13).
So the digest a draft agreement, a standing agreement, a grant, a mark and a mandate are keyed on is the **frame digest** — digest v2 with the frame text hashed as `sha256("draft v1\n" + <the concept text with every statement of the playbook block dropped — steps, conditions, loops, recoveries, noreturn — and every step section kept out of it>)`: the frame headers, the prose and the files are in; any step the author writes or edits is not.
The frame text is masked from the parse of the spliced plan (the same way D2 masks a flexible concept), so the two implementations agree.
An edit of the frame — the goal, a value, a file, an `Allow`, `Once`, `Order`, `Require`, `Must`, `Attempts`, `Author`, `Performers`, `Mode` — changes the frame digest and needs the person's decision as any contract edit does (D6: the re-agreement keeps the run and valid marks, the rights D6 rule holds).
Weakening a criterion is a frame edit: `Must` cannot be edited or removed inside a step or by the author alone.
A switch of a strict or flexible playbook to `Mode: draft` is a new digest (and another mode): a consent given for a fixed scenario SHALL NOT become a draft consent by itself.

### D13. Step revisions: recorded automatically before a start, immutable, in the journal

A draft's step exists, for the run, as **revisions**: an append-only journal record of the plugin (the local tool keeps the same shape in its journal for a local run) `{"ev": "revision", "step": "<id>", "rev": <n>, "text": {who, say, after, within, require, do, ensure, else, …}, "fp": <the step's fingerprint>, "by": <who registered>, "t": …}`.
A revision is written before the step may be started, and two starts are distinct:
- **the author's start with the text:** a session of `Author:` runs `aipb playbook start <run-id> <step>`; the CLI reads the step from the author's local draft file and sends its text with the start; the plugin (one transition) checks the text against the frame bounds (D14), records the revision when the step has none or the text differs from the current revision, and starts **that** revision;
- **a performer's start of the fixed revision:** a session of a `Performers:` name starts the revision already recorded in the journal, naming it (`aipb playbook start <run-id> <step> --rev <n>` or the current revision when the revision is unique); this start carries no step text — the plugin takes the step from the recorded revision and refuses any text sent with it, so the performed text cannot be substituted.
  A start naming a revision that is not the current one is refused as stale (`the step is at revision <n>; rev <m> is not current`); the author registers the new revision first.

`aipb playbook step <run-id> <step>` registers or changes a revision without starting (from the same author file).
A revision cannot be recorded while the step has an open attempt (a `start` not yet closed by `done`, `fail` or `wait`): the change is refused until the attempt is closed (`the step is in its attempt <n>; close it with fail or wait`).
No publication is made per step: no `share`, no agreement card, no consent — the author edits the file and the revision is recorded by the ordinary mark path.
Revisions are immutable and the records append-only: a later edit of a step is a new revision (`rev`+1) of the same step; the old revision and every record made under it stay in the journal.
A mark carries the revision it was made under (`rev` and `fp`).
A changed revision is a change of the step: the marks of that step belong to the old revision and no longer count for the new one, and the steps that depend on it (the transitive `after` closure and the values/files they rest on — the D6 rule) are re-checked (their marks are dropped and they are proved again); independent marks stay.
The step's first revision is a first proof: no mark exists before it.
A step whose mark is done (its proof given) is immutable in the sense that its record never changes: editing the step is a new revision, which re-opens the step and re-checks the dependents by the rule above; the history keeps both.
The step's operations are its **commands written in backticks** in `do`, `require`, `ensure` and `else`: each backticked span that begins with a word that is a program (a path or a name without a space before its argument) is an operation of the revision; prose outside backticks is an instruction to the actor.

### D14. The frame bounds are checked mechanically twice: on the revision and on the mandate

**On the revision (when it is recorded, before any start):**
- `who:` SHALL be one of the frame's `Performers:`;
- every operation of the revision (the backticked commands of `do`, `require`, `ensure`, `else`) SHALL match exactly one `Allow <name>` pattern of the frame (same words, `*` one word each; no other program, no extra option, no other parameter, no substitution of the target, the profile or the subcommand; a `*` word outside the frame's declared values is refused): a revision naming a command that matches no `Allow` — `bin/dedic-bootstrap`, `ssh`, `qm`, an extra flag, another target — is refused with the operation named (`the operation «ssh …» is not an allowed operation of the frame`), and a command matching two different `Allow` names is refused as ambiguous;
- the `Allow` names used by the revision SHALL respect the frame's `Order:`: an operation later in the order is refused until the operations before it were proved done by completed steps of the run — the evidence is the `done` marks of the completed steps' current revisions, a command named in `else`, `require` or `ensure` does not count;
- the number of attempts already made in the run SHALL be below `Attempts:` (a new step id does not reset it; only `start` records count, repeated commands inside one attempt are not new attempts);
- only a session of the frame's `Author:` may send a revision (`the author of the draft is <name>`); a step whose attempt is open takes no new revision (D13);
- the revision's `ensure` SHALL be checkable (as any step's `ensure`) and the mandatory `Require:` conditions stay printed at every start (the actor checks them; a condition not met is a `wait` as for a step).
A revision that passes all of these is recorded with no press of the person.
The author's own start (with the text) is the only start that may record a revision; a performer's start names the fixed revision and takes no text (D13).

**On the mandate (before the actual command runs):** a work command of a draft step is covered only when all hold: the role's step in hand is this step; the right is current (the grant/standing of the frame digest, or the go — "the GO check" of the mandate route, with the grant's cap as D78); the command matches the **current revision's `do`** as a flexible step does; the command matches one `Allow` pattern of the frame (the same word-by-word rule); and the frame's `Order:` still holds for that operation against the live evidence of the `done` marks now (a step re-opened by a new revision drops its proof, and a later operation is refused again until the earlier one is proved done again).
A command that is in the revision's `do` but not in `Allow` is refused with the reason (`the operation is not in the frame`).

**One-time operations (`Once:`):** for an operation listed in `Once:` the mandate route has two separate actions — the **check** reads only, and the **reserve** takes the one permit.
- **The check** (the ordinary mandate request, without reserve) validates the step, the right, the revision's `do`, the `Allow` pattern, the `Order:` and the permit state, and answers covered or the reason of the bound; it records nothing — a successful check spends no permit, a refused check changes nothing, and checking a repeatable operation never touches the permits.
- **The reserve** (`reserve` set, called by the executor immediately before it runs the command) re-validates the same bounds and, in one transaction, records the permit `{"ev": "permit", "op": <name>, "step": <step>, "rev": <n>, "by": <role>, "t": …}`; it is covered only when no permit for that operation exists in the run.
  Two concurrent reserves yield one permit; every other reserve for the same operation is refused naming the holder (`the operation «<name>» is one-time: its permit was given to <role> at <t>`).
  A reserve whose reply is lost leaves the permit recorded: the next reserve is refused the same way, the actor treats the operation as launched, and settles the outcome before anything else.
  The actor runs the command only after a granted reserve, never after a check alone.
- **One one-time operation per step:** a revision SHALL use at most one one-time operation (the distinct `Once` names its operations match number one); a step needing two is written as two steps, so a partial failure cannot leave one write performed and its permit unsettled inside one step.
  The check and the reserve both refuse a revision that names two.
- **Settle:** the step's outcome record settles the permit — `done` proves the operation happened and closes it for good (no further reserve in the run; `done` again after a re-opened revision is refused for that operation); `fail` or `wait` records that it did not happen or its outcome is unknown, and a new reserve is given only after a settled outcome whose evidence shows the operation did not take place and within `Attempts:`.
  While the outcome is unknown (the command may have run but nothing is recorded) the actor SHALL first reconcile — check the object's state with a `Require:` condition or a read-only step — and record `done` or `fail`/`wait`; it may not reserve again before that.
- **Outside the plugin:** the plugin sees only checks, reserves and marks, not the command itself: the command runs in the actor's session behind ai-most's hook; the hook calls the reserve immediately before a command that matches a `Once` name (the ordinary check for every other command), uses a granted reserve as the single authorization to run that command, does not retry it on its own, and on a refused reserve asks the actor to settle the open permit.
- **The card** states which operations are one-time and, in short: the check spends no permit, the reserve is taken on launch, and an unknown result blocks a repeat until it is reconciled.
A `note` or a `say:` never covers a command (D8's rule).

### D15. The right for a draft: the existing GO and grant, agreed as a draft

The consensus surface is the existing one: a person's go card of a run or a grant/standing agreement (`go: none`), and the card of a draft says in words that it is a **draft**: the frame (goal, object and environment, author and performers, allowed operations with their parameters, the one-time operations and their limit, mandatory conditions, acceptance criteria, order, attempts, term) is shown; the digest it asks for is the frame digest.
A standing agreement or grant of a draft is given like any other (its term is chosen on its card); a grant's snapshot item is the frame digest, so a draft's allowed edit (a new step revision) does not withdraw it.
When the right ends — its term passes or it is withdrawn — execution stops: the mandate refuses work commands (as `agreement-ended` / expired), marks are refused and name the right to renew; the history stays and the author keeps editing the local file (revisions are local work and cannot be sent while the right is ended; a revision sent after the renewal is recorded then).
Renewal: a new standing agreement or grant of the same frame digest is given by the person; the draft run re-binds to the new right of the same digest at its next accepted mark (the same rule as D6's re-binding; the run's `standing_id`/`grant_id` becomes the new right's id) — the same run, the same steps and marks; after the renewal the actor checks the live state before continuing (the guide) and no completed step is repeated by the tool; the `Attempts` count continues over the renewal (the limit is for the object, not per right).

### D16. The end of a draft: explicit completion with evidence, export to a template, check, separate publication

The end of a draft is an **explicit completion record with evidence for each `Must:` criterion**: `aipb playbook draft finish <run-id>` names, for every `Must:` of the frame, its evidence (the same kind a step's `ensure` takes); the plugin (one transition) records it in the journal when every `Must:` has its evidence and no step is in an open attempt, and refuses it naming the criterion that lacks evidence.
No press of the person is needed for the completion (the frame was the agreement); it is a mark of the run, like `done` of a step, and the run is then finished.

`aipb playbook draft export <name|run-id> <dir>` writes the draft as an ordinary concept folder: `<dir>/playbook.md` (the frame's headers a playbook keeps — `Title`, `Goal`, `Approvers`, `Curator`, `Channel`, `Actors`, `Go`, `Lock`, `Night`, `Tags`, — a `Mode:` chosen by the author at export, strict or flexible, and the steps as the run's current revisions hold them, the draft frame headers `Author/Performers/Allow/Order/Require/Must/Attempts` left out; every `Must:` criterion is carried into the exported plan as a **checkable `ensure`** — the last step's `ensure` collects them — and is never left in prose only) and `<dir>/values.env` (or a single `playbook.md` with the values written in, as `--values` asks).
The export is a file operation only: it does not close the run and changes no record of it (a run with open steps stays open; the export writes the revisions as they are now); `aipb playbook check` runs on the folder, and it is made a playbook and shared separately (`new`, `share` — a new name, its own agreement).
Nothing of the draft's rights or marks moves to the exported playbook: the agreement, the standing agreement, the grant and every proof stay with the draft run; the new playbook's runs start with nothing proved.

### D17. Author, performers, and no press per step

The frame names the `Author:` (a role or a person — in the D example the role that writes and executes is the author, the lead reviews the result, the person agrees the frame) and `Performers:`.
Only a session of the author's name registers or changes a revision; a revision whose `who:` names a performer outside the frame is refused.
A performer starts the fixed revision already recorded (no text), the author may start with the text (D13); an author's text is checked on the server against the frame bounds as the revision (D14).
There is no approval or curator click after a step: a revision that passes D14 is recorded and started by the ordinary mark path; the person's press was the frame, and the completion record with its evidence per `Must:` needs no further press either (D16).
The review of the result (the lead's) is the roles' work — the guide says it, the tool gates nothing there; the end of the draft is the completion record and the export (D16) with its own agreement.

## Alternatives

- A draft whose steps stay in the contract (an agreement per step): the point of a draft is that steps are written as the work goes; a frame agreed once with machine-checked bounds (D14) is the only way one press covers the whole draft without widening the right.
- A vocabulary of program names as the bounds: a name allows any arguments and any option; the frame names exact operations with restricted arguments (D14).
- Digest over the parsed plan instead of the masked text: the prose of the proposal (rollback, risks) and the headers would drop out of the contract or need a second hash; masking only the declared spans keeps every byte not declared an explanation in the agreement.
- A flag outside the plan (`playbook.flexible` in config, a property of the shared record): the mode would not be under the person's agreement and an executor could flip it.
- Equivalence by normalising two texts (whitespace, reordered words, a renamed value): the contract forbids guessing equivalence — a text that is not the masked text is another contract.
- Advancing runs under way to the newest allowed version automatically: the digest is the same and no right changes; a run keeps the version it was started on, shows its own text and points to the newer explanations (D5).
- A choice that lives "for the step" until changed: it would leak across rounds, holdovers and attempts; a preliminary choice dies with its round and a start, and the attempt's variant belongs to its numbered attempt (D7).
- Allowing the variant to change while the step runs: the work of the old variant may be in flight and its outcome unknown; closing the attempt on the record before choosing another way keeps the history honest (D7).
- One new digest head for the whole digest: agreements, rights and runs key on digest v2 strings from both implementations; the masked text inside the existing head keeps them working without a migration.

## Risks

- A draft's bounds depend on the author writing its commands in backticks and the tool reading them as operations: a command written in prose is not an operation and is not covered by the mandate; the guide says so.
- A draft can spend its `Attempts` across new step ids; the counter is per run and survives a renewal, so the limit is the object's, not one step's.
- Two parsers must mask the same spans: a divergence gives different digests in the tool and the plugin and a publish refused as a mismatch.
  The shared vectors of the masked text and the contract sha are the guard; the parser vectors carry `note` and `variants` for both sides.
- An author who puts operative words into a `note` or a `say:`: they are explanations and are free to change, and the mandate never covers them; the guide says what belongs to `do` and `ensure`, and the plan post labels the parts apart (D9).
- A variant step that is not started has no covered work command: the ready notice and the refusal name the variants; a preliminary `choose` names the variant the next attempt will use.
- The dependency-aware carry is conservative: a step naming a changed file or reading a changed value is proved again even if the change would not touch its result; that is the intended price of not guessing.
- Re-agreement of a run without a go card needs the right of the new digest to exist first (D6): a person gives the new standing agreement or grant, then the re-agreement can be ordered; without it the run stands, it is not silently carried.
- Two version numbers share one digest (allowed edits): a place that assumes a digest names one version would be wrong; the tests walk publishing an allowed edit and starting a run on either version.
- A switch from strict to flexible is a new digest: a playbook whose agreement or grant is active is not switched silently; the person agrees the flexible version (and with it the mode) on its card.
- The line number leaves `sfp` only in a flexible playbook: a strict playbook's documented behaviour (a moved line changes the fingerprint) stays and is pinned by the strict vectors.
