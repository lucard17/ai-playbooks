# Playbook: roll the back-end release
Goal: the release runs on staging and then on prod inside the window, and the smoke check passes on both
Curator: rollout-curator
Approvers: alice, carol
Go: approvers
Lock: backend-prod

autorun:
  by:     rollout-bot
  values: TAG matches /v[0-9]+[.][0-9]+[.][0-9]+/; DAY matches /20[0-9]{2}-[0-9]{2}-[0-9]{2}/
  limit:  2 per 1d

## Proposal
**Why.** The back-end is released in the window the team agreed, with an owner awake to press the go.
**What changes.** The release of the run happens on staging, then on prod, and each is smoke-checked.
**What does not change.** The data, the configuration and the other services.
**Risks.** A failed smoke check on prod; the plan rolls prod back by itself to the tag it had.
**Rollback.** `0900-rollback` puts prod back on the previous tag and checks it.

```playbook
step 0100-staging
  who:         rollout-bot
  say:         Roll ${TAG} to staging
  not-before:  ${DAY} 10:00 Europe/Moscow
  not-after:   ${DAY} 12:00 Europe/Moscow
  within:      30m
  do           roll ${TAG} to staging
  ensure       `smoke staging` exits 0
  else         stop

step 0200-prod
  who:         rollout-bot
  say:         Roll ${TAG} to prod
  after:       0100-staging
  not-before:  ${DAY} 10:30 Europe/Moscow
  not-after:   ${DAY} 14:00 Europe/Moscow
  within:      1h
  do           roll ${TAG} to prod
  ensure       `smoke prod` exits 0
  else         run 0900-rollback

step 0300-report
  who:         rollout-curator
  say:         Report the result
  after:       0200-prod
  ensure       a link to the post of the result https://chat.example/p/1
  else         fix 1

recovery 0900-rollback
  who:         rollout-bot
  say:         Roll prod back
  do           roll prod back to the previous tag
  ensure       `smoke prod` exits 0
  else         stop
```
