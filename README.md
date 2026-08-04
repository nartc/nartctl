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
