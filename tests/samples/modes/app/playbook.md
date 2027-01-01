# Playbook: app install app-a
Goal: the application is installed on vm-a under its contract
Curator: builder
Approvers: alice
Mode: flexible
tags: app-install

autorun:
  by: builder
  values: PROFILE in (base, sl); VMID in (137, 138)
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
  note    the vm contract is f778f43cab8e4ae4b2413af5293d9933918235cf2b6fd2d004b9a0590de607f9
  within:  30m
  do      run scripts/app.sh install ${PROFILE} on vm ${VMID} under contract f778f43cab8e4ae4b2413af5293d9933918235cf2b6fd2d004b9a0590de607f9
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
