---
name: nartctl-host-diagnostics
description: Inspect nartctl Host health, systemd and Controller-session logs, active Firecracker VM console output, SELinux failures, and retained exercise evidence without mutating the Host. Use when asked to check Tower logs, diagnose a Host or exercise, inspect VM output, confirm cleanup, or explain what diagnostics remain after an exercise completes.
---

# Nartctl Host Diagnostics

Diagnose read-only first. Identify the Host, exercise or build ID, approximate
time window, and observed failure before requesting output.

## Preserve the trust boundary

- Let the owner run Host commands in their existing SSH session unless direct
  access was explicitly authorized.
- Use bounded reads by default. Do not restart services, relabel files, alter
  Tailscale policy, change systemd sandboxing, or install packages during a
  diagnostic request.
- Redact tokens, private keys, agent sockets, and environment secrets.
- If diagnosis identifies a fix, explain it and wait for an explicit fix
  request before mutating the system.

## Inspect Host and Controller-session logs

Use a narrow time window and the Host unit:

```sh
sudo journalctl \
  --unit nartctl-host.service \
  --since 'TIME WINDOW' \
  --no-pager \
  --output short-iso
```

Filter for `authenticated Controller session connected` when verifying a new
Controller incarnation. Inspect `systemctl show nartctl-host.service` and the
local Host status as the `nartctl` identity when service state or readiness is
in question.

## Inspect an active VM console

Firecracker stdout, stderr, and the Guest serial console share:

```text
/var/lib/nartctl/runtime/sandboxes/EXERCISE_ID/console.log
```

For an active exercise, take a bounded snapshot:

```sh
sudo tail --lines 200 \
  /var/lib/nartctl/runtime/sandboxes/EXERCISE_ID/console.log
```

Use `tail -F` only when the owner explicitly asks to monitor a running VM, and
state how to stop it. Also inspect the exact Firecracker process with
`pgrep -a -x firecracker` and the runtime directory's owner, mode, and SELinux
label.

## Inspect completed exercise evidence

Read the Controller record from an M5 terminal with `nartctl sandbox get
EXERCISE_ID`. On the Host, inspect:

```text
/var/lib/nartctl/sandbox-exercises/EXERCISE_ID.json
```

Use `sudo jq`, `sha256sum`, and `stat` to capture the terminal observation,
digest, mtime, size, owner, group, mode, and SELinux label. Verify the writable
disk at `/var/lib/nartctl/sandboxes/EXERCISE_ID` and runtime directory at
`/var/lib/nartctl/runtime/sandboxes/EXERCISE_ID` are absent when cleanup should
be complete.

Current terminal cleanup removes the runtime directory and `console.log` for
both successful and failed exercises. Therefore past exercise VM-console output
cannot be recovered from the Host. The durable sources that remain are the Host
journal, Controller exercise record, bounded command observations, and the
owner-only Host result. Say this plainly; do not claim the deleted console can
be reconstructed. Journal availability depends on Tower's configured journald
retention; inspect the requested time window rather than promising a duration.

## Inspect SELinux only when relevant

When output shows permission denial or a context transition failure, inspect
recent AVC records with a bounded `ausearch` query and compare relevant path
labels with `ls -Z` and `matchpathcon`. Do not generate or install an allow
policy during diagnosis.

## Report

Separate observed facts from conclusions. Include exact timestamps, IDs,
versions, incarnation IDs, process state, retained paths, and the smallest log
excerpt that proves the finding. Run any blocker or required live mutation
through the owner instead of proposing an unapproved workaround.
