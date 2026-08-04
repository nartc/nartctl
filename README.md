# nartctl

Personal sandbox-agent orchestration for the M5 Controller, the `m2` macOS
Host, and the `tower` Linux Host.

## Bootstrap

Prerequisites are Git, mise 2026.7.13 or newer, and an SSH identity that can
read the repository and its Effect submodule.

```sh
git clone git@github.com:nartc/nartctl.git
cd nartctl
mise install
```

The bootstrap is idempotent and installs the locked Node, pnpm, Go, SQLite,
Go tools, workspace dependencies, Chromium, and pinned Effect source checkout.

## Development

```sh
mise run dev
mise run check
mise run test:e2e
mise run build
```

The architecture and technology specifications are maintained in
[`docs/`](./docs/) as the authoritative planning documents for this repository.

## Releases

Normal pushes run CI without publishing. Use the explicit GitHub Actions release
workflow to choose a patch, minor, or major increment after `main` is ready. The
workflow requires successful CI for the exact source commit, generates
commit-based release notes, builds and verifies the versioned asset matrix, then
creates the version tag and immutable GitHub Release. See
[`docs/RELEASING.md`](./docs/RELEASING.md) for the operator procedure and
failure contract.
