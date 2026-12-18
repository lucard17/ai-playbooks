# Playbook: roll ${PLAN} to ${HOST}
Goal: the release ${TAG} runs on ${HOST}
Approvers: alice, carol

# include: ops/shared/guard.md

```playbook
step 0100-roll
  who:     alice-builder
  say:     Roll ${TAG}
  do       ops/backend/lib/helper.sh ${TAG} ${HOST}
  ensure   `check ${HOST}` exits 0
  else     stop
```
