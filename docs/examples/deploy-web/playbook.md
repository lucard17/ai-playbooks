# Playbook: deploy the web app
Goal: host-a runs release ${TAG} and its health endpoint returns 200
Approvers: alice

## Proposal
**Why.** The team agrees a release deploy once and it runs without questions.
**What changes.** The web app on `${HOST}` runs `${TAG}`.
**What does not change.** The database and the other services.
**Risks.** The service may fail to start; the step is stopped and a person is asked.
**Rollback.** A failed check stops the playbook and a person decides the way back.

```playbook
step 0100-deploy
  who:         builder
  say:         Deploy the release to the host
  within:      30m
  require      the host is reachable
  do           install ${TAG} on ${HOST}
  ensure       `curl -s http://${HOST}/healthz` returns 200
  else         fix 1

step 0200-check
  who:         alice
  say:         Look at the deployed page
  after:       0100-deploy
  within:      1h
  ensure       "ok" from alice
  else         stop
```
