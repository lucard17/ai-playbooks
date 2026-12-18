# Playbook: probe a command line tool on one host
Goal: the tool answers on host-a with the expected version; nothing is left behind.
Curator: builder

## Proposal
**Why.** The tool must be proven on one host before it goes wider.
**What changes.** A copy of the tool on host-a.
**What does not change.** The other hosts.
**Risks.** None beyond the one host.
**Rollback.** `0300-remove` deletes the copy.

```playbook
step 0100-install
  who:     builder
  say:     Put the tool on host-a and set its executable bit
  do       Copy the tool to host-a: `scp tool-1.4.0 host-a:/opt/tool/` and make it executable.
  ensure   `ssh host-a /opt/tool/tool-1.4.0 --version` prints 1.4.0
  else     run 0300-remove

step 0200-probe
  who:     builder
  say:     Run the tool on the test input and compare the output
  after:   0100-install
  do       Run the tool against the test input on host-a and compare the output with the saved one.
  ensure   `ssh host-a '/opt/tool/tool-1.4.0 --check input.txt'` exits 0
  else     run 0300-remove

recovery 0300-remove
  who:     builder
  say:     Delete the copy of the tool on host-a
  do       Delete the copy on host-a.
  ensure   `ssh host-a test ! -e /opt/tool/tool-1.4.0` exits 0
  else     stop
```
