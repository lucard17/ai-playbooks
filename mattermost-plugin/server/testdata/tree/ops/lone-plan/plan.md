# Playbook: roll a release
Goal: the release runs on the host
Approvers: alice, carol

## Proposal
**Why.** w
**What changes.** c
**What does not change.** n
**Risks.** r
**Rollback.** b

```playbook
step 0100-roll
  who:     alice-builder
  say:     Roll the release
  do       roll the release
  ensure   `check` exits 0
  else     stop
```
