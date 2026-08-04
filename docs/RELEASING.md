# Releasing nartctl

Nartctl uses an explicit GitHub Actions release button. Ordinary development
commits and pushes to `main` run CI but do not publish. A release is a separate,
deliberate action which turns one verified `main` commit into an immutable Git
tag and GitHub Release.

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
3. rejects an empty release, malformed history, dirty checkout, or version which
   already has a local tag;
4. generates bounded Markdown release notes from every commit since the prior
   release;
5. reruns `mise run check` and `mise run test:e2e`;
6. builds and verifies the complete release asset matrix with the calculated
   version and selected commit embedded in binary metadata;
7. confirms that the selected commit is still the tip of remote `main`;
8. rejects an existing remote tag or release with the calculated version;
9. creates a draft release targeting the exact commit, uploads every verified
   asset, confirms the new tag resolves directly to that commit, and only then
   publishes the release.

Repository release immutability must remain enabled. Published releases and
their tags are never edited or replaced.

If `main` advances while a release is building, the workflow stops before
publication. Dispatch it again so the human selection, notes, assets, and tag
all describe the current exact commit. If publication fails after GitHub has
created a draft release, inspect that draft and tag before retrying; do not
delete or replace release state blindly.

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
