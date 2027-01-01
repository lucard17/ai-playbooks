# Playbook: vm intake vm-a
Goal: vm-a is installed on host-a under its contract
Curator: builder
Approvers: alice
Mode: flexible
tags: vm-intake

autorun:
  by: builder
  values: PROFILE in (base, std); VMID in (137, 138)
  limit: 1 per 1d
  go: none
  term: 1d

## Proposal
**Why.** The vm is built once, on the host it rests on.
**What changes.** vm-a on host-a and its application.
**What does not change.** Other vms and the host itself.
**Risks.** A partial install on an existing vm.
**Rollback.** Stop and record the state; restore the vm separately.

```playbook
step 0050-check
  who:     builder
  say:     Check the host contract the vm rests on
  note    the host contract is 37dd320d42402e105dcb24fb583d60b484449300bbab6fde5fd939319639a927
  within:  30m
  do      check the host contract 37dd320d42402e105dcb24fb583d60b484449300bbab6fde5fd939319639a927 before the vm is touched
  ensure  `hostcheck` exits 0
  else    stop

step 0100-install
  who:     builder
  after:   0050-check
  say:     Install the application on the vm
  note    the vm id is generated for this vm; never run hidden-tool on vm 137 from a note
  within:  30m
  variant fresh
    do      run scripts/vm.sh install ${PROFILE} on vm ${VMID}
    ensure  `appcheck ${VMID}` exits 0
  variant repair
    do      run scripts/vm.sh repair ${PROFILE} on vm ${VMID}
    ensure  `appcheck ${VMID}` exits 0 and `versioncheck ${VMID}` exits 0
  else    fix 2

step 0200-report
  who:     builder
  after:   0100-install
  say:     Write the vm report
  within:  30m
  do      run scripts/report.sh for vm ${VMID}
  ensure  `reportcheck ${VMID}` exits 0
  else    stop

step 0300-handover
  who:     builder
  after:   0200-report
  say:     Hand the vm intake over
  within:  30m
  do      hand the vm intake over with its record
  ensure  `handovercheck` exits 0
  else    stop

step 0400-audit
  who:     builder
  say:     Audit the intake record
  within:  30m
  do      audit the intake record of host-a
  ensure  `auditcheck` exits 0
  else    stop

step 0500-proof
  who:     builder
  say:     Prove the vm intake evidence
  within:  30m
  do      prove the vm intake evidence
  ensure  `proofcheck` exits 0
  else    stop

step 0600-finish
  who:     builder
  after:   0300-handover
  say:     Close the vm intake
  within:  30m
  do      close the vm intake and record the result
  ensure  `finishcheck` exits 0
  else    stop
```
