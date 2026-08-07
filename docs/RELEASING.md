# Releasing nartctl

Nartctl uses an explicit GitHub Actions release button. Ordinary development
commits and pushes to `main` run CI but do not publish. A release is a separate,
deliberate action which turns one verified `main` commit into an immutable Git
tag and GitHub Release.

## Release credential

The repository must define the Actions secret `NARTCTL_RELEASE_TOKEN`. Its value
is a fine-grained personal access token with:

- access limited to the `nartc/nartctl` repository;
- **Contents: Read and write**;
- **Workflows: Read and write**.

The workflow uses GitHub's built-in token for draft discovery and asset
recovery and to read the CI result for the exact release commit. It exposes
`NARTCTL_RELEASE_TOKEN` only to an initial presence check and the final
publisher. The Workflows permission is required when recovering a draft whose
source predates the current release workflow, because publishing that draft
creates its immutable tag at the earlier commit.

## Start a release

1. Push the intended changes to `main` and let normal CI pass.
2. Open **Actions → Release → Run workflow** in GitHub.
3. Select the `main` branch.
4. Choose the semantic-version increment:
   - `patch`: compatible correction, such as `v0.2.0` → `v0.2.1`;
   - `minor`: compatible feature, such as `v0.1.0` → `v0.2.0`;
   - `major`: incompatible contract change, such as `v0.2.0` → `v1.0.0`.
5. Run the workflow and wait for the immutable release to appear.

Do not create or push the version tag manually during the normal release path.
The release workflow calculates and owns that tag.

## What the workflow guarantees

The workflow:

1. captures the exact `main` commit selected by the dispatch;
2. finds the highest reachable stable `vX.Y.Z` tag and calculates the requested
   next version;
3. detects a complete draft for that version and resumes it only when its source
   is the exact `main` commit selected by this dispatch, then downloads its
   assets with authenticated size and SHA-256 verification;
4. requires a successful `CI` push run on `main` for the exact selected source
   commit;
5. rejects an empty release, malformed history, dirty checkout, or version which
   already has a local tag;
6. generates bounded Markdown release notes from every commit since the prior
   release;
7. builds the AMD64 and ARM64 trusted image-builders on native Linux runners,
   joins them with the macOS-built application assets, or verifies the recovered
   matrix, including the calculated version and selected commit embedded in
   binary and closed container-label metadata;
8. confirms that the workflow commit and any recovered source are still the
   exact tip of remote `main`;
9. rejects an existing published release or an unrelated tag with the calculated
   version;
10. creates a draft release targeting the exact commit and uploads every verified
    asset;
11. publishes the draft with that exact target commit so GitHub creates and
    locks the tag, then reads the tag back to verify its commit.

The release job does not rerun the formatting, policy, typecheck, unit, browser,
or ordinary build checks owned by CI. It verifies the exact successful CI run
through GitHub's Actions API instead. It still performs `release:build` because
ordinary CI builds use `dev` metadata while the semantic version is selected
only when the release is dispatched. That selected version and source commit
must be embedded in the published binaries and image-builders. `release:verify`
then validates the seven release-only asset names, controller archive, binary
trailers, Docker archive identity, and closed builder labels.

Each native Linux job creates a named, isolated `docker-container` Buildx
builder, and the build script verifies the driver from Buildx's ordinary
inspection output before requesting its Docker-format tarball. The default
`docker` driver is rejected because it does not support the tarball output
consumed by the verified Host installer. The jobs install only the pinned Go
toolchain with mise hooks disabled. This intentionally avoids the workstation
bootstrap, whose Effect source checkout uses the owner's SSH identity and whose
pnpm and Playwright dependencies are not needed to compile a trusted builder.

Repository release immutability must remain enabled. Published releases and
their tags are never edited or replaced.

If `main` advances while a release is building, the workflow stops before
publication. Dispatch it again so the human selection, notes, assets, and tag
all describe the current exact commit.

If publication fails after GitHub has created a draft release, rerun the same
release increment from `main`. The workflow recognizes only a complete draft
with the calculated version whose target commit is identical to the current
dispatch's selected `main` commit. It downloads every asset and verifies the
remote size and SHA-256 digest before checking out that exact source. It then
regenerates the release notes and verifies the downloaded binaries against that
source. The publisher resumes only when the draft's version, target commit,
release notes, asset names, byte sizes, and SHA-256 digests all match. It accepts
an existing tag only when that tag points directly to the same commit. A draft
from an older `main` commit is never promoted by a later dispatch. Any mismatch
stops the release without deleting, replacing, or retagging GitHub state.

## Release notes

Release notes are generated from commit subjects so direct commits to `main`
remain visible even when no pull request exists. Conventional commit prefixes
produce these sections:

| Commit prefix | Release-note section |
| --- | --- |
| `feat` | Features |
| `fix` | Fixes |
| `perf` | Performance |
| `docs` | Documentation |
| a `!` breaking marker | Breaking changes |
| any other or nonconventional subject | Maintenance |

Each entry links to its exact commit. The notes also link the full comparison
from the previous tag to the new tag. GitHub Releases therefore serves as the
project's chronological changelog without a workflow-generated commit back to
`main`.
