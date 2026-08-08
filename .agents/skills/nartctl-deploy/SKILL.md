---
name: nartctl-deploy
description: Install and verify one immutable nartctl release across the M5 Controller and a selected Host. Use when asked to upgrade, deploy, reinstall, or validate matched Controller and Host versions, including helper-schema checks, Controller restart, health verification, and authenticated Host reconnection.
---

# Nartctl Deploy

Install the same immutable release on M5 and the selected Host while preserving
the previous successful release for rollback.

## Prepare

1. Work from the nartctl repository root and read `AGENTS.md` plus the current
   deployment checkpoint in `docs/HOST_SSH_BOOTSTRAP.md`.
2. Require an explicit release tag and selected Host.
3. Use `$nartctl-release` in verification-only mode to require an immutable,
   non-draft, non-prerelease GitHub release whose tag directly targets the
   expected commit. Do not dispatch anything during deployment.
4. Resolve the private-repository Contents token only into each installer
   process. Never print or persist it.
5. Give live-machine commands one bounded step at a time. Let the owner run
   commands in their existing Host SSH terminal unless direct access was
   explicitly authorized.
6. Before mutation, capture `nartctl recovery get HOST`. If retained Sandboxes
   exist, record their IDs, recovery states, Guest protocols, and dispositions.

## Check the privileged-helper boundary

Inspect the new release's install-manifest schema and the helper currently
installed on the Host before application installation.

Fetch the exact tag, then inspect both schema declarations from that tag rather
than from a possibly newer worktree:

```sh
git show VERSION:packages/installer/src/host-install.ts
git show VERSION:internal/hostinstall/installer.go
```

Require the staged manifest's `schemaVersion` to equal
`ManifestSchemaVersion`. On the Host, capture the installed helper's SHA-256,
file type, owner, mode, and SELinux label. Match that digest to the helper build
and schema recorded in `docs/HOST_SSH_BOOTSTRAP.md`. If the mapping is missing,
stop and ask the owner; do not infer compatibility from application version.

Treat changes to any strict helper-decoded structure as a helper-contract
change, even when the top-level manifest fields appear unchanged. This includes
embedded Host/Guest binary metadata and builder identity. Such a release must
advance the install-manifest schema and must not be staged through the older
helper.

Use bounded read-only Host commands such as:

```sh
sha256sum /usr/local/libexec/nartctl-install-host
file /usr/local/libexec/nartctl-install-host
sudo stat --format='type=%F mode=%a owner=%U group=%G size=%s' \
  /usr/local/libexec/nartctl-install-host
sudo ls -lZ /usr/local/libexec/nartctl-install-host
```

- If the schema is unchanged and the helper supports it, do not replace the
  helper.
- If the schema advanced, stop normal installation. Follow the exact atomic,
  digest-verified, root-owned helper-upgrade procedure documented for that
  schema. Preserve the prior helper under a digest-named backup and repeat the
  narrow-sudo proof.
- Never stage a newer-schema transaction through an older helper and never
  broaden sudo access.

## Install M5

Run the repository installer with the explicit tag:

```sh
NARTCTL_GITHUB_TOKEN="$(op read 'op://Chau Personal/nartc GitHub PAT/api_pat')" \
  mise run install:m5 -- VERSION
```

Require the returned tag and commit to match the release. Record the previous
tag, release path, launchers, config paths, and pinned Node executable.

## Install the Host

Run the matched Host installer from M5:

```sh
NARTCTL_GITHUB_TOKEN="$(op read 'op://Chau Personal/nartc GitHub PAT/api_pat')" \
  mise run install:host -- HOST VERSION
```

Require the Host status to report the same version and commit, the expected
protocol, `ready: true`, and no unexplained warning. A candidate-preflight
warning for an exact Sandbox with an older Guest protocol is expected only when
the post-install recovery plan reports that same Sandbox as
`needs-guest-upgrade`; all other warnings are blockers. Record the builder-image
ID, config digest, PID, and previous tag.

## Restart and verify the Controller

1. Stop the old foreground `nartctl-controller` cleanly.
2. Confirm `nartctl --version`, then start `nartctl-controller` and leave it
   running.
3. Record the new Controller incarnation and verify
   `http://127.0.0.1:7337/health` from a second M5 terminal.
4. On the Host, read the service journal and require an authenticated session
   connected to that exact incarnation.
5. Keep the previous M5 and Host releases intact until the new release passes
   its live acceptance.
6. Re-run `nartctl recovery get HOST`. Resolve a terminal incompatible Sandbox
   only through `nartctl sandbox discard SANDBOX_ID`; never manually remove Host
   state. Active attempts require a separate owner decision and are blockers.

## Blockers

Stop on installer, helper, sudo, SELinux, systemd, release-identity, health, or
Host-session failure. Return the exact output to the owner; do not devise a
workaround or silently weaken a boundary.
