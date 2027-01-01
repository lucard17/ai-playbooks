# Playbook: app install app-a
Goal: the application is installed on vm-a under its contract
Curator: builder
Approvers: alice
Mode: flexible
tags: app-install

autorun:
  by: builder
  values: PROFILE in (base, std); VMID in (137, 138)
  limit: 1 per 1d
  go: none
  term: 1d

## Proposal
**Why.** The application is installed once, on the vm it rests on.
**What changes.** app-a on vm-a.
**What does not change.** Other applications and the vm itself.
**Risks.** A partial install on an existing vm.
**Rollback.** Stop and record the state; remove the application separately.

```playbook
step 0100-app
  who:     builder
  say:     Install the application under the vm contract
  note    the vm contract is 302e8ade156578114fa0d78c99368ea15aeded0a14e661b2f02bfa1e6154f56e
  within:  30m
  do      run scripts/app.sh install ${PROFILE} on vm ${VMID} under contract 302e8ade156578114fa0d78c99368ea15aeded0a14e661b2f02bfa1e6154f56e
  ensure  `appcheck ${VMID}` exits 0
  else    stop

step 0200-health
  who:     builder
  after:   0100-app
  say:     Check that the application answers
  within:  30m
  do      check the ${PROFILE} application on vm ${VMID}
  ensure  `healthcheck ${VMID}` exits 0
  else    stop
```
