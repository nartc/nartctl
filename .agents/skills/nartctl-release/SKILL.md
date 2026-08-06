---
name: nartctl-release
description: Publish and verify nartctl releases through the guarded GitHub Actions workflow. Use when asked to monitor main-branch CI, dispatch a patch, minor, or major release, follow release progress, recover a failed publication, or verify that a release is immutable and targets the exact intended commit.
---

# Nartctl Release

Publish only an explicitly authorized release from an exact, CI-verified `main`
commit. Never replace this workflow with a manual tag or local asset upload.

## Establish the source

1. Work from the nartctl repository root and read `AGENTS.md`.
2. Inspect `.github/workflows/ci.yml`, `.github/workflows/release.yml`, and the
   relevant release tooling before changing the workflow.
3. Resolve any abbreviated source with `git rev-parse --verify
   'SOURCE^{commit}'`, then use full SHAs for `HEAD`, `origin/main`, and
   GitHub's current `main`.
4. Require a clean worktree and identical local, remote-tracking, and GitHub
   `main` SHAs. Stop if any source differs.
5. Use the bump requested by the owner. Ask before choosing a bump if none was
   supplied.

## Authenticate safely

- Prefer an already supplied `NARTCTL_GITHUB_TOKEN`.
- For this owner's setup, resolve the token only into the process that needs it
  with `op read 'op://Chau Personal/nartc GitHub PAT/api_pat'`.
- Never print, persist, interpolate into output, or commit the token.
- If 1Password needs approval, ask the owner to approve it. Do not seek another
  credential path.

## Require exact-commit CI

1. Query GitHub's workflow-runs API for `ci.yml`, `branch=main`, and
   `event=push`.
2. Select the run whose `head_sha` exactly equals the intended source. Do not
   trust the newest run merely because it is newest.
3. Monitor that run at roughly 20-30 second intervals and provide its URL. Use
   job/step results for concise progress updates and do not leave the owner
   without an update for more than 60 seconds.
4. Require terminal `success`. On failure, report the failed step and stop; do
   not dispatch a release.

## Dispatch and monitor

1. Re-read GitHub `main` immediately before dispatch and require the same SHA.
   Record the existing release-run IDs before sending the request.
2. POST one `workflow_dispatch` request to `release.yml` with `ref: main` and
   the authorized `bump` input. Require HTTP 204.
3. Find the new workflow-dispatch run by exact `head_sha`, dispatch time, and a
   run ID absent from the pre-dispatch set. If correlation is still ambiguous,
   stop and ask the owner instead of dispatching again.
4. Monitor source selection, both native image-builder jobs, and final
   publication to terminal success. Do not dispatch a duplicate while a run is
   active.
5. If publication fails, preserve the run URL and exact error. Use the
   repository's recoverable-release behavior only after inspecting the failure
   and receiving authorization to retry.

## Verify publication

Require all of the following before reporting success:

- the release is neither draft nor prerelease;
- GitHub reports it immutable;
- the tag resolves directly to the intended commit;
- the semantic version matches the selected bump;
- the published asset set matches the release workflow's current asset matrix;
- local `main` remains clean and matches refreshed `origin/main`.

If `main` advances only after immutable publication, report the release as
valid for its exact tag commit and report the newer `main` separately. Do not
misrepresent the tag or declare an already immutable release invalid.

Return the commit, CI URL, release-run URL, release URL, version, immutable
state, and asset count. Do not install the release unless separately asked.

## Blockers

Run credential, permission, CI, GitHub, or source-identity blockers through the
owner with the exact evidence. Do not invent a bypass or alternate publication
path.
