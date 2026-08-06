---
name: nartctl-firecracker-exercise
description: Run and validate nartctl's closed Firecracker lifecycle exercise from Environment registration through base-image construction, first boot, durable marker write, cold boot, cleanup, and Controller replay. Use when asked to exercise a release on Tower or another Firecracker Host, prove disk durability, validate a lifecycle fix, or capture the live Phase 1 acceptance evidence.
---

# Nartctl Firecracker Exercise

Prove the real Controller-to-Host-to-Guest lifecycle without introducing an
arbitrary Host or Guest command channel.

## Preconditions

1. Read `AGENTS.md`, the lifecycle contract in
   `docs/NARTCTL_ARCHITECTURE.md`, and the current live checkpoint in
   `docs/HOST_SSH_BOOTSTRAP.md`.
2. Require matched Controller, Host, Guest, image-builder, kernel, and protocol
   identities for the release under test.
3. Require a healthy Controller and an authenticated selected Host.
4. Use a reviewed Environment revision whose `guestVersion` equals the active
   release. Never rewrite an existing revision.
5. Inspect `proofWriteCommand` in the exact release source and require
   `/usr/bin/sync -f /workspace/.nartctl-cold-boot-proof` between the fixed
   marker write and readback. The API observation does not include command
   argv, so establish this part from release identity and source, not inference.

## Build the base image

1. Register the reviewed Environment JSON with `nartctl environment register`.
2. Capture the immutable Environment revision ID returned by the Controller.
3. Start `nartctl image build` for the selected Host with explicit disk, vCPU,
   and memory values admitted by that Host.
4. Poll only the returned build ID with `nartctl image get` about every 20-30
   seconds until terminal, keeping the owner updated at least once per minute.
5. Require `succeeded`; capture whether it was cached, the base-image ID, and
   full disk digest. Stop and preserve the exact failure if it did not succeed.

## Run the closed exercise

1. Start `nartctl sandbox exercise` using only the successful base-image build
   ID.
2. Poll only the returned exercise ID with `nartctl sandbox get` about every
   20-30 seconds until terminal.
3. Require terminal `succeeded`, two distinct Guest boot IDs, exit code zero for
   both fixed commands, no signal, timeout, or truncation, and decoded stdout
   exactly `nartctl-cold-boot-proof\n` on both boots. Successful execution of
   the release-verified fixed command proves the durability barrier returned
   successfully before the Host stopped boot one.
4. Treat a failed exercise as immutable evidence. Decode bounded output, record
   the detail, and do not retry the same exercise ID. Fixes require a new
   release, matching Environment/base image, and new exercise.

## Verify cleanup and Host persistence

On the Host, require:

- no Firecracker process remains;
- `/var/lib/nartctl/sandboxes/EXERCISE_ID` is absent;
- `/var/lib/nartctl/runtime/sandboxes/EXERCISE_ID` is absent;
- `/var/lib/nartctl/sandbox-exercises/EXERCISE_ID.json` exists as owner-only
  `nartctl:nartctl` state.

Use exact process matching with `pgrep -a -x firecracker`; do not match an
arbitrary command line. Inspect each explicit path with `sudo test`, `stat`,
`ls -Z`, `sha256sum`, and `jq` rather than a broad recursive search.

Capture the retained result's SHA-256, mtime, and size. Restart the installed
Controller, require the Host to authenticate to the new incarnation, and read
the exercise again. Require the same terminal record and unchanged Host digest,
mtime, and size without a new Firecracker process.

For a foreground installed Controller, stop it with `Ctrl-C`, confirm the
installed `nartctl --version`, start `nartctl-controller`, and leave it running.
Verify `/health` from a second M5 terminal. Compare the pre- and post-restart
exercise payloads structurally; shell whitespace is not part of the record.

## Inspect logs

Use `$nartctl-host-diagnostics` while an exercise is active or when an exercise
fails. The current runtime console exists only while the exercise runtime is
present; terminal cleanup removes it. Never delay or disable cleanup merely to
retain logs without an explicit product change.

## Record the checkpoint

Add exact release, Environment, build, disk, exercise, boot, cleanup, replay,
and retained-result identities to `docs/HOST_SSH_BOOTSTRAP.md`. Do not record
tokens, private keys, agent sockets, or unrelated machine data.

## Blockers

Run any live-system failure through the owner with the exact command output and
IDs. Do not brainstorm a bypass or change the closed exercise contract to make
the proof pass.
