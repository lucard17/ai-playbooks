# Change (Draft): the plugin runs the plan — runs begin there, the marks and the clocks live there

Status: **approved by the maintainer on 15.12.2026** (design and all slices); the code proceeds slice by slice, each slice shipping alone, in the order below.

## Why

The maintainer decided on 09.12 that Mattermost and the plugin are the environment that regulates the joint work of agents and people, and that no run may depend on a participant's laptop (`playbook-mattermost`, Decisions 13 to 15).
Today the plugin only holds a mirror of a local [journal](../../../docs/glossary.md#journal): the marks are decided on one machine, and the reminders, the `within:` watch and the order of cards run from that machine's timer.
A closed laptop therefore still stops a plan, and a run cannot be started, pinged or read from Mattermost alone.
The first consumer is the role that rolls out a production back-end: it works in windows at fixed times, keeps a queue and a journal, announces, and checks the result afterwards.
Decided on 12.12: a rollout starts when the owner or the co-owner presses the go card in the run's thread.

## What changes

Eight slices, each shippable alone and in this order; the third one is enough for the pilot (slice 8, links in every text, came last: Decision 31).

1. **Authority.** The plugin's journal becomes the source of the marks of a run created by the plugin; `aipb` writes through it, and a run that began locally is adopted once the two folds agree.
2. **The trigger.** A run is requested by a person's button, by an agreed autorun of a role or (later) by an event; when the plan says `Go: approvers`, the press of an approver on the go card in the run's thread starts it, and the plugin's bot then mentions the first actor.
3. **The clocks.** Wake-ups, reminders, `within:`, windows (`not-before:`), the queue (`Lock:`) and the mark "the plan stood" are run by the plugin, which writes to people in the run's thread and holds nothing back by a count of posts (D41 of `docs/decisions.md`), with quiet hours.
4. **What waits for whom.** A list of runs by who must act now and since when, a Ping button, and the timeline of a run.
5. **Playbooks from git.** A merge to the main branch of the owner's repository reaches the plugin by a webhook; the plugin fetches the files by commit and keeps them as versions; the category of a playbook is its folder.
6. **The executor is gone.** A step not yet started with another listed performer is taken over by that performer; anything else goes to a person's edge card, and the floor is to stand and tell a person (`design.md`, Decision 26, decided 12.12).
7. **Triggers by event or time** (optional): a merge or a clock asks for a run.
8. **Links.** Every card, notice and message about a playbook or a run carries the link to its page, built from the chat's site URL; with no site URL it carries none.

Nothing here adds a button that decides: Start and Ping only ask, and every act of a person stays a press on an edge card.

## Impact

- Specs: `playbook-plugin` (ADDED: plugin-origin runs and the marks route, the late report, adoption, run requests and the go card, the queue, the clocks, writing to people in the thread, the list of waiting, Ping, reading from git, categories); `playbook` (ADDED: the `Go:` and `Lock:` headers and the `not-before:` key of a step).
- Code (later, after approval): `mattermost-plugin/server/` (runs, requests, clocks, source import), `mattermost-plugin/webapp/main.js` (the list, the page, two buttons), `src/aipb/plan_runs.py` and `plan.py` (write-through, outbox, adopt), `src/aipb/bridge.py` (one function per new call), `src/aipb/plan_blocks.py` (the new keys).
- Tests: `tests/test_plan_runs.py`, `tests/vectors/` (the fold, the clock rules), the plugin's Go tests, a live local Mattermost for the cards and the pause of a thread.
- The one door stays `aimost`; the plugin reads git by its own HTTP calls to the repository's platform, with a token in its settings.

## Out of scope

- Editing a playbook in Mattermost.
- Mattermost's Playbooks product.
- More than one repository as the source.
- Changing how a local, unshared playbook works.
