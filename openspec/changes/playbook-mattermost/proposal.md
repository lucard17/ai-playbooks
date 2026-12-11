# Change (Draft): show playbooks in Mattermost — read the plan there, agree there, mark the steps there

Status: **design only** — no code ships with this change until the maintainer's «yes» on this proposal and design and the answers to the open questions in `design.md`.

## Why

A [playbook](../../../docs/glossary.md#playbook) lives where its journal lives: one machine.
The person cannot read it without a terminal, cannot [agree](../../../docs/glossary.md#agreement) from another computer or a phone, and work that moves between sessions on different machines has no common place to be seen.
The maintainer decided (06.12) that the common place is Mattermost itself: a server plugin in this repository that keeps copies of the plan and its files, shows them, takes the person's agreement after the person has read them there, and later takes the marks of the steps.
Mattermost's own Playbooks product is a checklist for people to tick: it has no agreement of exact content, no agent actors, no proofs and no recovery, so it is not a substitute.

The playbook stays autonomous: a playbook on one machine keeps working exactly as today, with no server.
The shared mode is opt-in per playbook.

## What changes

Three stages, each usable on its own.

1. **Read.** `aipb playbook share <name>` publishes a copy of the expanded plan and of every agreed file to a Mattermost plugin.
   The plugin keeps the copies per version and shows the whole playbook — the case README, every step, every file in full, and a line diff when a file changed between versions — on a page in the centre of Mattermost or across the whole window, painted in the visual style of ai-plan and in the person's Mattermost theme.
   Nothing is decided in Mattermost yet; the local agreement stays the authority.
2. **Agree.** The person reads the copies in Mattermost and agrees there by pressing a card of ai-most's edge in the plan's thread, to exactly what the server holds; the digest of those copies is the agreement.
   The plugin accepts the agreement only with the edge's record of a person's press, which it checks on the server; no bot can write one.
   `aipb playbook verify` compares the local files with the server's agreement and names the file that differs.
3. **Marks.** The [journal](../../../docs/glossary.md#journal) of a shared playbook lives on the server.
   A step is marked by its [actor](../../../docs/glossary.md#actor) — a Mattermost account, a person or one of their bots — and a person may also mark the steps of the bots she owns.
   The server computes the digests and checks every transition; delivery of a ready step to its actor stays `aimost inbox put`.

Actors are Mattermost accounts: an agent is its ai-most login (role name), a person is her Mattermost login; a name that ai-most does not know still fails `check`, and such a session does not take part in plan execution.
The transport is the narrow `aimost api` call that ai-most took (stage 1 depends on it).
Stage 2 depends on where agents run (ai-most issue #124, decided 07.12): on a separate chat server, where agents hold no tokens of people, the edge record holds; on the personal local install, where an agent can get server admin or a person's token, it protects against a bot writing a person's act, not against that session, and stage 2 is accepted there as a conscious risk.
The plugin is a separate plugin of its own (`mattermost-plugin/`, Go server part, plain-JS web part, built in Docker); it shares no code with the ai-plan plugin.
The first target is the maintainer's personal Mattermost; the work Mattermost comes later, by a separate decision.

## Impact

- Specs: `playbook` (ADDED: a machine-independent digest, the publishing command, the offline rule); new area `playbook-plugin` (ADDED: the copies and the page, the agreement, the marks, the write rules).
- Code (later, after approval): `mattermost-plugin/` (new), `src/aipb/bridge.py` (one function per new `aimost` call), `src/aipb/plan_source.py` (digest v2), `src/aipb/plan.py` (`share`, `verify`, shared `start`).
- Tests: `tests/test_plan_shared.py`, `tests/vectors/` run by Python and by the plugin's Go tests, plugin tests against a local Mattermost.
- The one door stays `aimost`: the requirement "The tool talks to ai-most and to nothing else" is kept (see `design.md`, Transport).

## Out of scope

- Mattermost's Playbooks plugin.
- A plan server of its own.
- Changing how a local, unshared playbook works.
- The chat features of the ai-most bridge; the plugin uses Mattermost's interactive messages itself.
- A step done by one of several performers: that is `playbook-group-actor`, which the marks stage builds on.
