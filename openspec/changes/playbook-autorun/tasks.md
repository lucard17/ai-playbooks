# Tasks — playbook-autorun

Code starts only after the maintainer's approval on this proposal and design.

## 1. A red run first
- [x] 1.1 Tests that fail on the current code: the `autorun:` block parses; `check` refuses an unbounded value, a bad limit, an unknown or a person's `by:`; `/playbook autorun <name>` writes the standing agreement and no command does; an edit of the concept, an include or a script beside it withdraws it; a run by a listed bot within bounds is agreed with `via: autorun` and starts; a value out of bounds, a non-listed caller, the limit reached or no standing agreement leaves a draft with the reason; two runs at once cannot both pass a limit of one; a person's step inside an autorun run still waits; the notice; the `show` and `ls` wording.
- [x] 1.2 Tests for the review's attacks: a value in who, for, else, after or a table cell; shell metacharacters and line separators in a value; a README or a `file:` entry in the run folder; two runs with different names at a limit of one; a deleted run folder; `values.env` swapped between the check and the record; `off`; two concepts of one name; a concept through a symlink; an ABA revert; `approve.by` is the bot; exit codes 0, 3 and 1; the verb refused from any claude process up the chain with `--agent`, `--bg` or `-p`, in every spelling (`--agent=X`, `--print=X`, `-cp`), and from a role session restarted with `--resume`/`-c` (and when ai-most cannot say), not from a person's resumed session with an ordinary name; a decoy concept of an existing run; a relative path of the verb; `off` after a move.
Verify: `PYTHONPATH=src python3 -m unittest discover -s tests -t tests -p test_plan_autorun.py`.

## 2. The block, the digest, the agreement, the door
- [x] 2.1 `plan_autorun`: parse and check the `autorun:` block, the placement of placeholders, the safe alphabet, the skeleton.
- [x] 2.2 `plan_source`: the concept digest (concept, includes, `concept-file:` entries) and one read of the bytes that are checked and recorded.
- [x] 2.3 `plan.py` and `plan_autorun`: the verb in the prompt hook, `concepts`, `show concept`, `new --case` under the concept's lock, the limit window, the journals, `show`, `ls` and the agreement line; `procs`: the background check.
- [x] 2.4 `plan_handover`: the notice of a start and the once-per-period notice of drafts.
Verify: the tests of 1.1 and 1.2 green; the existing playbook tests stay green.

- [x] 2.9 Resumed sessions: a name or title never credits a role (`--agent` alone does); any name ai-most cannot tell refuses the verb; a nested claude resumed with no name refuses it. Test: `tests/test_plan_autorun.py` (`test_a_name_or_title_of_a_role_never_credits_the_role`, `test_a_resumed_session_is_refused_when_one_of_its_names_is_missing_from_the_answer`, `test_a_claude_nested_in_a_resumed_claude_with_no_name_is_refused`).

## 3. Mutations, skill, docs
- [x] 3.1 Mutations (`tools/mutations-playbook-autorun.json`), registered in `tools/mutation-tests.json` and in the nightly matrix.
- [x] 3.2 Skill `playbook`, `docs/decisions.md` D24.
Verify: `python3 tools/mutate.py tools/mutations-playbook-autorun.json -p test_plan_autorun.py` — every line KILL.
