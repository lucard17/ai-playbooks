# Playbook: copy the report between hosts
Goal: host-b has the report of host-a and the check command returns 0
Curator: reviewer
Approvers: alice

| # | Step | Who | After | Done when | If not | Within |
|---|------|-----|-------|-----------|--------|--------|
| 1 | Copy the report to host-b | builder | | `ssh host-b test -s /srv/report.csv` returns 0 | fix 2 | 30m |
| 2 | Check the report with Alice | alice | 1 | "ok" from alice | stop | 1d |
