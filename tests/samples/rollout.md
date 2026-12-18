# Playbook: roll a release to the hosts one by one
Goal: every listed host runs the release; nothing else changed.
Curator: builder

## Proposal
**Why.** A release has to reach the hosts in a fixed order.
**What changes.** The release on host-a and host-b.
**What does not change.** Configuration and data.
**Risks.** A host answers slowly for a minute.
**Rollback.** `0400-undo` puts the previous release back.

```playbook
step 0100-preflight
  who:     builder
  say:     Check that the control host is current and both hosts are in the stage
  do       Check that the control host is current and that host-a and host-b are both in the list of the stage before anything is rolled, because a host outside the list would be skipped silently.
           `git fetch` on the control host, then `deploy-map --hosts stage` must print both hosts.
  ensure   `git rev-list --count HEAD..origin/main` prints 0 on the control host
  else     stop

step 0200-roll confirm
  who:     builder
  say:     Roll release 1.2.3 to both hosts of the stage
  after:   0100-preflight
  do       One run of the roll playbook for the stage with the release 1.2.3.
           The command: `-t app -e release=1.2.3 --limit stage`.
  ensure   the run ends with 0 failed hosts and `deploy-map --hosts stage` shows the new release on both hosts
  else     run 0400-undo

step 0300-signoff
  who:     alice
  say:     Look at the dashboard and confirm the error rate did not grow
  after:   0200-roll
  do       Look at the dashboard of the stage and confirm that the error rate did not grow.
  ensure   "ok" from alice that the error rate is flat
  else     run 0400-undo

recovery 0400-undo
  who:     builder
  say:     Put the previous release back on the stage
  do       Put the previous release back with the same playbook.
           The command: `-e release=1.2.2 --limit stage`.
  ensure   `deploy-map --hosts stage` shows release 1.2.2 on both hosts
  else     stop
```
