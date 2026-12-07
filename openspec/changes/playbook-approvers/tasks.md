# Tasks — playbook-approvers

## 1. Tests first
- [ ] 1.1 Scenarios with the fake ai-most: the approvers line and its default, a non-approver press, any one approver, the terminal owner, `check`, the reminder (due, not yet due, once per interval, retried after a failed post, dropped when answered), "Cannot", the changed-plan card.
Verify: `PYTHONPATH=src python3 -m unittest discover -s tests -t tests -p test_plan_approvers.py` is red before 2 and 3.

## 2. Approvers and the agreement card
- [ ] 2.1 `Approvers:` parsed and checked; `plan.approvers`, `plan.agreer`; `approve` and `ask` use them; the card goes to the thread with `--to`.
Verify: the tests of 1.1 about approvers are green; the full suite stays green.

## 3. Reminders, "Cannot", the changed plan
- [ ] 3.1 `plan_cards` (card state, reminders, summary), `watch` calls it, `ask_step` closes and opens cards and fails a step on "Cannot".
Verify: all tests of 1.1 green; the full suite stays green.

## 4. Mutations
- [ ] 4.1 `tools/mutations-playbook-approvers.json`, registered in `tools/mutation-tests.json`.
Verify: `python3 tools/mutate.py tools/mutations-playbook-approvers.json -p test_plan_approvers.py` — every line KILL.
