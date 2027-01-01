# Playbook: host intake host-a
Goal: host-a is checked and prepared for the vms it will hold
Curator: builder
Approvers: alice
Mode: flexible
tags: host-intake

autorun:
  by: builder
  values: PROFILE in (base, std)
  limit: 1 per 1d
  go: none
  term: 1d

## Proposal
**Why.** The host is prepared once, before any vm is created on it.
**What changes.** host-a and its package profile.
**What does not change.** Other hosts and their vms.
**Risks.** A profile change on a host that already runs vms.
**Rollback.** Restore the previous profile and stop.

```playbook
step 0100-check
  who:     builder
  say:     Check the host before anything changes
  note    the host is host-a; the runbook is docs/host-intake.md
  within:  30m
  do      check host-a and its disks
  ensure  `hostcheck` exits 0
  else    stop

step 0200-prepare
  who:     builder
  after:   0100-check
  say:     Prepare the host for the profile
  within:  30m
  do      prepare host-a for the profile ${PROFILE}
  ensure  `hostcheck` exits 0
  else    stop

step 0300-accept
  who:     builder
  after:   0200-prepare
  say:     Accept the host and write its record
  within:  30m
  do      write the host record for the profile ${PROFILE}
  ensure  `hostcheck` exits 0
  else    stop
```
