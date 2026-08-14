# Nartctl technology stack and repository contract

- **Status:** canonical companion to `NARTCTL_ARCHITECTURE.md`
- **Date:** 2026-08-04
- **Scope:** implementation stack, repository layout, developer tooling, and
  local bootstrap
- **Product and CLI name:** `nartctl`

This document turns the component boundaries in `NARTCTL_ARCHITECTURE.md` into
an implementation stack. The architecture document remains authoritative for
product behavior, trust boundaries, lifecycle, and recovery semantics. This
document is authoritative for how the repository is built and worked on.

The planning documents are versioned with the implementation repository under
`docs/`. Chau's local layout is:

```text
/Users/nartc/code/github/nartc/
  nartctl/                     # implementation repository
    docs/
      NARTCTL_ARCHITECTURE.md  # architecture planning document
      NARTCTL_TECH_STACK.md    # this repository contract
  sandbox/                     # abandoned repository; research reference only
```

`nartctl/` starts as a new Git repository. It is not created inside, copied
from, or layered onto the abandoned `sandbox/` repository. Both planning
documents live in `nartctl/docs/` so architecture and implementation changes
can be reviewed together.

The implementation repository, its documented clone command, and Git
submodules use SSH remotes. `mise install` installs tools and initializes the
submodule, but it does not create or export Chau's SSH identity. Release
publishing and exact-tag downloads use GitHub's HTTPS REST API through
repository-owned code; GitHub CLI is not installed on any machine. This API
transport is separate from repository Git transport.

The same personal-project scope guardrail applies here: choose the smallest
stack that reliably supports Chau's Controller, two physical Hosts, disposable
Guests, CLI, and private dashboard. Do not add platform engineering for an
imagined public product. m2 and tower are manually prepared, known machines;
their local SSH keys, Tailscale identity, VMM/networking dependencies, storage,
and service configuration are prerequisites that nartctl checks rather than a
fleet-provisioning problem the application must solve.

## 1. Settled stack

| Area | Decision |
| --- | --- |
| JavaScript runtime | Node.js 24 LTS, ESM only |
| TypeScript | TypeScript 7, strict mode, using its native `tsc` and LSP |
| Package manager | pnpm 11 with a committed lockfile |
| JS workspace | `pnpm-workspace.yaml`; no Nx, Turborepo, or other monorepo orchestrator |
| Controller and CLI | Effect v4 beta, following the locally committed Effect skills |
| Dashboard | Independently deployable Solid/Vite static app with TanStack's Solid adapters, Kobalte, CSS Modules and CSS variables |
| Host and Guest agents | Go 1.26, one Go module, standard library first |
| Controller database | SQLite through Effect SQL's Node SQLite integration |
| Host database | SQLite through `modernc.org/sqlite`, with no CGO dependency |
| Wire format | Versioned JSON validated by Effect Schema and Go decoders, with shared conformance fixtures |
| Optional telemetry | Effect OpenTelemetry integration exporting redacted logs, spans, and metrics through OTLP |
| JS/TS source quality | Biome 2 for formatting, import organization, and its built-in recommended lint rules; no Prettier or ESLint |
| Tests | TypeScript typechecking, Vitest, `@effect/vitest`, Solid Testing Library, MSW, Playwright, and Go's standard test tooling; no module mocking |
| Tool manager and task entrypoint | `mise` with committed `mise.toml` and `mise.lock` |
| CI | The same `mise install` and `mise run check` path used locally |
| Release distribution | Immutable GitHub Releases with platform-specific assets; repository-owned Node code verifies exact REST metadata and SHA-256 digests, then installs locally or over SSH |

Version entries in manifests use the selected release line. Exact resolved
versions and integrity data belong in `mise.lock`, `pnpm-lock.yaml`, and
`go.sum`. Node 24 is deliberately retained even while a newer Current release
exists because 24 is an LTS line. Go 1.26 is the current stable Go line as of
this decision.

## 2. TypeScript and Effect

### Effect version

Nartctl starts directly on **Effect v4 beta**. It does not start on Effect v3
and schedule an immediate migration. The upstream `effect-ts` skill currently
requires `effect@beta`; it also requires every `@effect/*` package to be kept on
aligned versions. pnpm catalogs enforce that rule in one place, and the pnpm
lockfile pins the exact prerelease resolved by the repository.

The initial direct Effect package set should be no larger than:

- `effect@beta`;
- `@effect/platform-node@beta`;
- `@effect/sql-sqlite-node@beta`;
- `@effect/vitest@beta`;
- `@effect/platform-browser@beta` only where the dashboard client needs it;
- `@effect/opentelemetry@beta` when OTLP export is configured or tested.

Do not add parallel libraries for concerns Effect already owns. In particular,
do not add Zod, tRPC, a second dependency-injection container, RxJS, a retry
library, a promise queue, or a second structured logger.

Because v4 is a beta dependency, an Effect upgrade is an intentional change:

1. update the aligned pnpm catalog entries together;
2. refresh the local Effect skills in a separate, reviewable diff if needed;
3. run all TypeScript tests and TypeScript/Go protocol fixtures;
4. commit the resulting lockfile changes;
5. record a short migration note when an API-level change is required.

When Effect v4 becomes stable, switch the catalog from `beta` to the stable v4
range in one repository-wide change. No source compatibility with v3 is a goal.

### TypeScript version

Use the stable **TypeScript 7** release line from the standard `typescript`
package. Its native `tsc` is the only TypeScript compiler used by local
development, CI, and production builds. Do not install
`@typescript/typescript6`, an npm alias to TypeScript 6, or the obsolete
`@typescript/native-preview` package beside it.

TypeScript 7.0 intentionally has no programmatic compiler API. Nartctl therefore
does not adopt tooling that requires the old JavaScript compiler API:

- no typescript-eslint;
- no `prettier-plugin-organize-imports`;
- no source-policy test built on the TypeScript compiler API;
- no Effect or editor language-service plugin that requires the TypeScript 6
  API.

Biome parses, formats, organizes imports, and analyzes source independently of
the TypeScript compiler API. The Effect skills remain normative repository
guidance even when an optional Effect editor plugin cannot run on TypeScript 7.
The TypeScript 7 LSP owns editor type diagnostics; Biome's LSP owns formatting
and Biome diagnostics.

All TypeScript configs extend one root `tsconfig.base.json` with at least:

- `strict: true`;
- `noUncheckedIndexedAccess: true`;
- `exactOptionalPropertyTypes: true`;
- `verbatimModuleSyntax: true`;
- `noUncheckedSideEffectImports: true`;
- explicit `rootDir` and `types` values in each leaf config;
- `nodenext` module resolution for Node applications and `bundler` module
  resolution for the Solid/Vite application;
- no JavaScript output during ordinary typechecking.

Production Node output is ESM. Do not introduce CommonJS packages inside the
workspace.

### Effect architecture rules

The Effect skills are normative coding guidance for all Controller, shared
domain, API-client, and CLI code. The important repository-level consequences
are:

- external values are decoded through Effect Schema at the boundary;
- domain IDs and durable records use named schemas and branded types;
- expected failures are typed errors, not thrown strings;
- services are expressed with Context and composed once with Layers at process
  boundaries;
- business workflows use `Effect.fn`;
- fibers, Streams, Queues, Schedules, retries, and Scopes remain visible in the
  domain code rather than being hidden behind home-grown promise helpers;
- Effect SQL owns Controller persistence and migrations; do not place Drizzle,
  Prisma, or Kysely beside it;
- tests use `@effect/vitest`, fake clocks, and test Layers rather than sleeps or
  global mocks;
- `any`, unsafe casts, namespaces, and undecoded external data are not accepted
  escape hatches.

The outermost `main` file for each Node process constructs the complete Layer,
runs the Effect runtime, maps typed failures to stable exit behavior, and owns
shutdown. Calls to `Effect.runPromise` or equivalent runtime entrypoints do not
appear throughout application code.

## 3. Component choices

### Controller

The Controller is a Node 24 Effect application. It uses:

- Effect's Node platform for filesystem, process, networking, HTTP, and signal
  integration;
- Effect Schema for configuration, API payloads, durable record boundaries,
  and versioned wire messages;
- Effect SQL with the Node SQLite implementation for the Controller database;
- SQLite migrations checked into the Controller package as ordered SQL files;
- Effect structured logs, spans, and metrics, with optional OTLP export through
  `@effect/opentelemetry`;
- Effect HTTP primitives for the dashboard/CLI API and an optional static
  dashboard mount;
- server-sent events for ordinary one-way status/event streams;
- WebSockets only for bidirectional Host sessions and interactive terminal
  streams.

Environment and Template revisions are ordinary Effect Schema domain records
stored through the Controller's Effect SQL layer. Templates are owner-authored
data with typed materializer/configuration references, not dynamically loaded
third-party code. Dashboard and CLI create immutable revisions and duplicate
Templates through the same typed Controller API.

Model LLM placement behind an Effect `PlacementAdvisor` service. Its input is a
schema-decoded instruction plus sanitized candidates produced by the ordinary
eligibility service; its output is a schema-decoded ranking/explanation that is
checked against those candidate IDs again. The production Layer uses Effect's
HTTP client and a Controller-only 1Password credential reference. Do not add a
provider SDK until a required API cannot be expressed cleanly through that
boundary. A disabled/unavailable Layer returns deterministic placement rather
than blocking manual work.

For a future adaptive-placement revision, persist versioned
`PlacementObservation` records in Controller SQLite through the same Effect SQL
boundary. Record requested and admitted resources, candidate and selection
metadata, phase timings, measured peak resource use, and typed completion or
infrastructure outcomes. Build comparable-run summaries with explicit,
versioned feature extraction; pass only bounded sanitized summaries to the
`PlacementAdvisor`. Do not make an external vector database, training pipeline,
or provider-managed memory part of the runtime contract. Eligibility, capacity,
and admission remain deterministic enforcement even when historical evidence
influences ranking.

Compose optional telemetry once at the Controller process boundary. The OTLP
Layer receives decoded endpoint, transport, service attributes, and any header
reference resolved only on M5. It exports redacted structured signals with
bounded queues and non-blocking failure behavior. Local logs and durable state
remain authoritative; nartctl does not require or install a collector through
`mise install`. This optional integration is retained because Chau wants it for
personal debugging and observability experimentation across Controller/Host
workflows, not because runtime correctness depends on external telemetry.

Use SQLite directly through Effect SQL resolvers and explicit queries. Nartctl's
state machine and fencing rules are important enough to keep the transaction
boundaries visible. An ORM would add another model without removing that work.

The Controller is an API application and has no source dependency on the
dashboard application. For the default deployment, a small outer-layer adapter
serves the configured built Solid directory (`dist/dashboard` in the release
layout) through the Controller's Tailscale Serve origin. The Node HTTP listener
binds to loopback; Tailscale Serve owns private HTTPS and verified user identity.
If no static directory is configured, the Controller runs API-only and the same
dashboard build may be served by a separate static server. Chau explicitly
wants that independent deployment option; same-origin remains the ordinary
installation and no public dashboard-hosting system is implied.

Model request admission as a small Effect `RequestIdentity` service with explicit
Layers:

- the production Serve Layer accepts `Tailscale-User-Login` only when the HTTP
  peer is loopback, compares it with the configured owner login, and rejects
  missing or different identities;
- the local-development Layer accepts only loopback; the closed production
  configuration schema has no development-admission variant, so decoding a
  production config cannot select it;
- tests provide typed Layers rather than replacing HTTP or identity modules.

The direct-tailnet Host-session listener is separate from the loopback user API
listener and continues to verify enrolled stable node/device IDs. Do not install
an OAuth/OIDC framework, session store, cookie middleware, CSRF-token package,
or dashboard API-key package. The CLI and dashboard send no `Authorization`
header or application credential. Tailscale grants are deployment configuration,
while `RequestIdentity` is the application's defense against a misrouted or
wrong-owner request.

The Controller configuration contains an exact `allowedDashboardOrigins` list.
Its HTTP middleware implements narrow non-credentialed CORS only for those
origins and never emits `Access-Control-Allow-Credentials`. Browser mutation
handlers require a non-safe method, `Content-Type: application/json`, and an
exact non-null Origin; browser fetch-metadata without Origin is rejected. A CLI
request may omit Origin only after trusted Tailscale or loopback admission, and
safe reads never mutate. Any dashboard-origin WebSocket endpoint checks the same
allowlist. The isolated terminal gateway retains its separate origin/capability
policy. The list includes the Controller origin for Controller-served hosting
and may include another explicitly trusted private dashboard origin; it never
includes preview, artifact, or terminal origins.
Preview, artifact, and browser-terminal bytes never pass through Solid rendering
as trusted content.

### CLI

`nartctl` is a Node 24 Effect application sharing domain schemas and a typed
Controller client with the dashboard. Use Effect's CLI facilities while they
fit the v4 package surface; keep the command model behind a small local adapter
because the v4 CLI surface is currently marked unstable.

The CLI has no direct database access and does not import Controller service
implementations. It calls the Controller API, prints human output by default,
and has schema-stable JSON output plus documented exit codes for agents.
Production calls use the private Tailscale Serve URL; a CLI on M5 may instead use
the trusted loopback endpoint. Neither mode needs a token, cookie, login, or
`Authorization` header.

Host trust changes use the same typed Controller client. `nartctl host enroll`
creates or restores one reviewed Host-ID/name/Tailscale-node/platform binding;
`nartctl host unenroll <host>` resolves the exact Host name and transactionally
marks that retained binding `revoked`. A revoked row remains available for
audit and exact re-enrollment, but it no longer authorizes later Host sessions.
Unenrollment is not cordon and does not mutate the physical Host or its
Tailscale account.

The installed M5 CLI is a release entrypoint, not a pnpm global link to the
development checkout. `--repo <path>` uses real Git commands to resolve the
repository root, SSH origin, HEAD/base commit, tracked diff, and explicit
selected files. It schema-validates `ssh://...` and scp-like `user@host:path`
forms, preserves the URL, never rewrites it to HTTPS, and reports an actionable
error for an HTTPS origin. Ignored and untracked files are excluded unless
individually selected;
Template-declared private inputs remain a separate protected path. The CLI can
also decode a complete WorkOrder request from stdin through Effect Schema.

In `--json` mode, stdout is machine-only schema-versioned output, stderr owns
diagnostics/progress, and every failure category maps to a stable exit code. This
is the Pi/agent contract; Ocean does not install an `@nartctl/*` dependency or
load nartctl through its own Node/pnpm environment.

### Dashboard

Use a client-rendered **Solid + Vite** application, not SolidStart. The private
dashboard does not need SSR, server functions, an additional Nitro server, or a
second backend runtime: Tailscale and the Controller already own request
admission, routing to untrusted-output origins, persistence, and APIs.

Dashboard choices:

- `solid-js` for UI and local reactivity;
- `vite` plus `vite-plugin-solid` for development and production assets;
- `@tanstack/solid-router` plus `@tanstack/router-plugin` for generated,
  file-based, type-safe routes and search params;
- `@tanstack/solid-query` for all Controller-backed server state and mutations;
- `@tanstack/solid-form` for forms and field state;
- `@tanstack/solid-table` for Hosts, WorkOrders, artifacts, and recovery data
  grids;
- `@tanstack/solid-virtual` for long event, log, artifact, and history lists;
- `@tanstack/solid-store` for client state shared across feature or route
  boundaries;
- `@tanstack/solid-pacer` for UI debouncing and throttling;
- `@kobalte/core` for accessible unstyled primitives such as dialogs, menus,
  tabs, tooltips, and comboboxes;
- CSS Modules plus a small global token file of CSS custom properties;
- `lucide-solid` for icons;
- the shared Controller client and schemas for remote data, with
  non-credentialed requests to the runtime-configured Controller base URL;
- native EventSource behavior behind a small typed client service.

The static build loads `/nartctl-config.json` from its own origin before
rendering. An Effect Schema accepts a relative or absolute `controllerBaseUrl`,
resolves it against the dashboard URL, and rejects invalid or non-HTTPS remote
origins outside local development. The file contains no token, session, secret,
or environment value. A relative URL selects same-origin mode; an absolute URL
selects a separately hosted Controller. The static server's CSP permits
`connect-src` only to the resolved Controller origin; separately reviewed
`img-src`/`media-src`/`frame-src` directives cover the narrow isolated-origin
content allowed by the architecture.

The dashboard client always uses its configured base URL rather than assuming
`location.origin`. Cross-origin fetches use `credentials: "omit"`; EventSource
keeps `withCredentials` false; neither transport adds an `Authorization` header
or API token. Any future dashboard-origin WebSocket uses the same configured
Controller origin and exact Origin validation; the browser terminal remains a
separate application and security boundary. A public static host is outside the
baseline because adding it to the allowlist delegates dashboard authority to the
code it serves, not because the Controller depends on same-site cookies.

Owner operations use the shared Controller client for Environment revisions,
image builds, WorkOrders, Hosts, Sandboxes, and recovery; dashboard code never
spawns the CLI or receives Docker, SSH, systemd, or installer access. A mutation
stores and returns its durable Controller object before the UI navigates to that
object's detail route. TanStack Query loads the authoritative snapshot, while
the typed EventSource service applies sequenced progress updates or targeted
invalidations. Reconnect or an event gap refetches the snapshot. Progress UI
renders backend stages, timestamps, detail, and bounded output and does not
derive fictitious percentages from elapsed time.

TanStack is the default for a dashboard concern when TanStack provides a
maintained first-party Solid adapter. This is a preference for the TanStack
implementation of a concern nartctl actually has, not permission to install
unused TanStack packages.

| Dashboard concern | Owner and boundary |
| --- | --- |
| Navigation and URL state | TanStack Router owns routes, loaders, validated search params, preloading, and route-level error/pending boundaries. Use its Vite plugin to generate `routeTree.gen.ts`; never hand-edit that generated file. |
| Controller reads and writes | TanStack Query owns fetch lifecycles, caching, invalidation, retries, mutation state, and optimistic updates. Query functions call the real shared Controller client and decode responses through the shared schemas. |
| Live Controller events | The typed EventSource service feeds TanStack Query with targeted cache updates or invalidations. Do not create a second live-data store that mirrors the query cache. |
| Forms | TanStack Form owns field state, validation timing, submission state, and accessible error association. The submitted value still crosses a shared Effect Schema boundary before becoming a Controller request. |
| Data grids | TanStack Table owns sorting, filtering, selection, pagination, and column state. It remains headless; semantic HTML and Kobalte own rendering and interaction primitives. |
| Long lists | TanStack Virtual owns windowing for event history, logs, and large lists. It does not wrap the browser terminal; the terminal implementation owns its own viewport. |
| Cross-feature client state | TanStack Store owns durable-in-session UI preferences or selections shared across routes. It never duplicates Controller data held by TanStack Query. |
| Component-local state | Solid signals and memos remain appropriate for state whose lifetime and audience are one component subtree. Do not promote a disclosure toggle or DOM measurement into a global store. |
| Pacing | TanStack Pacer owns debounced filters/search and throttled rendering of bursty UI updates. Controller retries, queues, and concurrency remain Effect responsibilities. |
| Accessible widgets | Kobalte owns unstyled widget behavior; TanStack's headless data/state libraries do not replace it. |

TanStack Router is used as a client-side SPA router; TanStack Start is not used.
The private dashboard does not benefit from adding SSR, server functions, or a
second full-stack runtime beside the Controller. TanStack Router and Query
devtools may be included through their Solid packages, but only in development
builds.

Environment and Template management are normal dashboard features, not a second
admin application. TanStack Router owns their routes, Query owns revision lists
and create/duplicate mutations, Form owns the editors, and Table owns revision
history where a table is useful. The shared Effect Schemas validate the final
request before the Controller creates an immutable revision. Template forms keep
the SSH remote, allowed Git hosts, pinned host keys, and Prepare/runtime Git
requirements explicit. They do not accept a key source. Placement shows the
selected Host's Git identity display name, public fingerprint, and unlock
readiness without displaying Host-local paths or private-key bytes.

The Start work route exposes Manual and Assisted modes. Assisted mode calls the
real Controller placement endpoint through TanStack Query, renders explanations
without treating them as authority, and feeds the selected proposal into the
same TanStack Form review/submission path as Manual mode.

The WorkOrder detail route is the infrastructure detail surface. It places the
Sandbox's private preview links, lifecycle, terminal, escaped logs, declared
tests, and artifacts together and retains the Sandbox until the owner discards
it or changes retention. It has no commit, branch, push, pull-request, or review
mutations. Pi, Plannotator, Polygraph, Git, GitHub CLI, and GitHub's UI remain
external owner-selected collaboration tools; their actions never replace the
live Controller preview with a deployment URL.

Do not add Tailwind or a themed component suite. Accessibility and usable
iPhone layouts are testable requirements, not a reason to import a large design
system.

### Host and Guest agents

Use one Go 1.26 module for both binaries:

- `cmd/nartctl-host` builds the physical Host agent and its local diagnostic
  subcommands;
- `cmd/nartctl-guest` builds the Guest PID 1/supervisor;
- `internal/host` and `internal/guest` contain component-specific code;
- `internal/protocol` contains Go representations of versioned wire contracts;
- `internal/runner/firecracker` and `internal/runner/vfkit` contain runner
  implementations behind the narrow interface defined by the architecture.

Prefer the Go standard library. The approved baseline additions are:

- `modernc.org/sqlite` for Host-local state so release binaries do not gain a
  CGO toolchain dependency;
- `github.com/coder/websocket` for standards-compliant Host WebSocket sessions;
- `golang.org/x/crypto/ssh` and `golang.org/x/crypto/ssh/agent` for the
  Host-local identity loader, subject-scoped agent-protocol relay, and loopback
  SSH fixtures;
- `golang.org/x/sys` where OS process, lock, or networking operations require it;
- `gopkg.in/yaml.v3` for deliberately installed Host configuration;
- `github.com/google/go-cmp` in tests when structural comparisons improve
  failures.

Use `log/slog`, `context`, `os/exec`, `net`, `net/http`, and `encoding/json`
before adding wrappers. VMMs and networking helpers remain supervised native
processes; do not embed Docker, Kubernetes, gRPC, or a Go web framework.

Each Host configures its own Git SSH identity independently: m2 selects m2's
GitHub key and tower selects tower's. `keyFile` mode loads a dedicated local key
and verifies its configured public fingerprint; `agent` mode connects to a
Host-local agent and filters it to exactly the configured fingerprint rather
than forwarding all of its identities. This configuration and key material do
not enter the Controller database, Template, WorkOrder envelope, or 1Password
input pipeline. A missing, locked, or mismatched identity is Host readiness
`needs-ssh-unlock`, not a reason to fall back to HTTPS.

Tower's Phase 1 Host configuration uses `agent` mode, the group-restricted
filtered socket at `/run/nartctl-owner-agent/tower-github.sock`, and the pinned
public fingerprint
`SHA256:ObbPAfnyeZVtpl5yRXp/5gZ5x1Q6EksAvlU5zxQyVo0`. A reviewed static Go
owner-agent-bridge mode of the exact installed `nartctl-host` binary runs as
`nartctower:nartctl`, connects to the unchanged owner-only 1Password socket at
`/home/nartctower/.1password/agent.sock`, exposes only the selected signer, and
serves no key-management or arbitrary-socket function. The stable output
directory is created with `nartctl` group access; neither the raw 1Password
socket nor unrelated identities become service-readable.

Its availability policy is owner-present: Git-dependent work may enter
`needs-ssh-unlock` after reboot or 1Password lock until Chau unlocks the desktop
session and authorizes the bridge. A long-lived authorized bridge supports
sequential Sandbox operations without a new nartctl ceremony per VM; 1Password
still owns approval caching and lock behavior. An explicitly provisioned
dedicated `keyFile` on the encrypted Host is the supported unattended personal
alternative. Do not make the raw socket group-readable, add the service account
to the owner's session, or expose unselected agent identities.

The final Controller and dashboard experience must distinguish an unavailable
identity from an available signer waiting for owner authorization. The latter
is projected as `needs-owner-approval`, identifies the Host and pinned public
identity, preserves the bounded request deadline, and resumes the same attempt
when authorization succeeds. It may notify or deep-link to 1Password's trusted
approval surface, but it does not proxy approval or key material through the
Controller. A local-only approval surface is acceptable during development;
production workloads that cannot depend on owner presence select the dedicated
encrypted-Host `keyFile` mode.

For each Sandbox epoch or Prepare attempt, the Host creates a bounded relay
backed by that configured identity and serves agent-protocol messages only for
the current subject/epoch.
The Guest agent exposes `/run/nartctl/ssh-agent.sock`, relays bytes over the
authenticated Host channel, and sets `SSH_AUTH_SOCK` for repository and harness
processes. Neither binary writes the private key into the Guest or prepared
image. Template-provided pinned `known_hosts` data configures OpenSSH inside the
Guest; Git and the OpenSSH client are Environment image prerequisites, not tools
installed on the physical Host by nartctl.

`nartctl-host` uses the standard library's subcommand/flag handling for this
small local surface:

```text
nartctl-host version
nartctl-host status [--json]
nartctl-host doctor [--json]
nartctl-host inventory [--json]
nartctl-host owner-agent-bridge --config <path> --upstream-socket <path>
```

The bridge reads its stable output socket and pinned fingerprint from the same
strict Host configuration as the service, so the systemd unit cannot silently
drift to another identity. It is a supervised infrastructure mode, not a
diagnostic or arbitrary socket proxy. It opens at most four concurrent
downstream connections, gives
each connection a 30-minute absolute deadline, limits individual signing
payloads to 256 KiB, lists only the pinned identity, and rejects add, remove,
lock, unlock, and extension requests. It may create its stable output socket
before the owner-session agent is available; individual connections then fail
closed until the owner unlocks 1Password. The service mode and diagnostic
commands share typed read-only inspection code.
Host configuration is a single versioned YAML document decoded with
`yaml.Decoder.KnownFields(true)`, a 1 MiB bound, no aliases, no unknown fields,
and no group/world-writable file. It defines positive per-run defaults,
per-VM ceilings, aggregate vCPU/memory/disk ceilings, VM and image-builder slot
limits, storage watermarks, exact runner dependency paths/versions, and one
pinned Git SSH identity. Invalid configuration prevents service startup; a
dependency or owner-unlock condition is reported without mutating Host state.
At service startup the Host writes one bounded structured log record for every
readiness check. Required unavailable checks use warning severity; optional
owner-unlock state remains informational. This preserves the exact failed check
in the system journal even when a transactional upgrade removes its candidate
release and restores the prior Host.

Required services managed outside the Host process may become ready slightly
after `nartctl-host` starts. In particular, Tower's lingering rootless Docker
user service and the system Host service start independently after boot. Before
freezing the inventory used by local status and `HostHello`, the Host repeats
its same strict, read-only inspection for a bounded 30-second stabilization
window. A dependency must actually pass its normal version, ownership,
architecture, and identity checks; elapsed time never converts an unavailable
check into ready. If the window expires, the final unavailable inventory is
reported honestly.

The Host capacity ledger owns atomic reservations for VM slots, the image-builder
subset, vCPUs, memory MiB, and disk GiB. Every requested dimension must be
positive and within its per-VM ceiling. A failed aggregate reservation changes
nothing, and releasing a successful reservation is idempotent. Controller
placement estimates never override this local ledger.

Diagnostics open Host configuration, SQLite, filesystem, and process state
without taking lifecycle ownership or writing reconciliation records. Human
output is the default; `--json` has a versioned schema, stdout-only data,
stderr-only diagnostics, and stable exit codes. Permission-denied or locked
database state is reported honestly rather than bypassed; resolved secrets,
protected input bytes, logs, and artifact contents are never serialized by these
inventory commands.

Do not install the Node `nartctl` Controller CLI on m2 or tower. Host diagnostics
do not call the Controller API, submit/cancel work, change cordon/enrollment,
prune/destroy data, or expose arbitrary process execution. Any future mutating
local recovery command requires its own architecture decision and explicit
failure/rollback contract.

### Docker base-disk construction

Docker is an explicit Host prerequisite only for compiling an Environment's
pinned platform OCI filesystem into a bootable base disk. It is not the
Controller, Host-agent, Guest-agent, VM runner, Template Prepare executor, or
project workload runtime. Tower uses a rootless engine owned by the `nartctl`
service identity; m2 uses Docker Desktop's Linux engine. Host readiness records
the engine version, architecture, daemon ownership mode, and loaded builder
identity and refuses image construction when they do not match the selected
platform variant.

The immutable nartctl release includes separate Linux AMD64 and ARM64 OCI
archives for `nartctl-image-builder`. The installer verifies the GitHub Release
asset digest before staging the archive, loads it into Docker, verifies the
resulting image identity, and records that identity in the installed release
manifest and inventory. The reviewed Host configuration records only the Docker
binary, Unix-socket endpoint, ownership mode, and expected engine architecture;
it does not acquire a release-specific mutable field. No container registry,
floating image tag, or Host-side build of the trusted builder is part of
production installation.

For one build, the Host reserves the configured image-builder slot, pulls the
Environment's exact platform OCI digest, verifies Docker selected the declared
OS/architecture/digest, creates but does not start the source container, and
exports its flattened filesystem. The exact installed Guest binary and bounded
metadata accompany that stream into the pinned builder. The builder runs with
no network, read-only inputs, no Docker socket, bounded resources and duration,
and one private output location. Inside its Linux boundary it validates the tar,
injects `/sbin/nartctl-guest` and minimum boot files, creates ext4 without a loop
mount, runs `e2fsck`, and emits the partial disk plus a closed manifest containing
the base digest, builder identity, Guest/platform revision, architecture, size,
and disk digest.

The Host independently validates the manifest and output bounds, fsyncs the
disk and directory, and atomically publishes the base image. A failed or
cancelled build removes only its private partial output. Tower produces only
AMD64/Firecracker inputs and m2 only ARM64/vfkit inputs. Dockerfile or project
commands are not required for this base-materialization step; later Template
Prepare runs repository code inside a disposable VM under the ordinary Guest,
network, secret, and hygiene contracts.

The Phase 1 invocation path remains Controller-owned. SQLite stores immutable
`environment_revisions`, append-only `base_image_builds`, and a monotonic
`host_desired_revisions` value. The M5-only CLI registers a reviewed Environment
JSON file and creates or reads a build through the loopback user API. The
Controller turns each pending record into a `BaseImageBuildIntent` on the
existing authenticated Host WebSocket; the Host returns an
`ObservedBaseImage` in its snapshot. Inserting a request and advancing desired
state are one transaction, as are recording the first terminal observation and
advancing desired state. A repeated identical terminal observation succeeds
without another revision, while a changed terminal result fails closed.

The intent carries a repository plus exact OCI digest, platform/architecture,
resource request, disk size, immutable Environment revision ID, and exact Guest
release. The Host requires that Guest release to match the trusted Guest and
builder installed beside the running Host before contacting Docker. Phase 1
does not interpret the Environment's future preparation list and exposes no
local mutating Host command; Template Prepare remains the disposable-VM path in
Phase 3.

The following Phase 1 lifecycle proof is also Controller-owned. The M5-only CLI
starts a durable `sandbox_exercises` record by referring to one successful base
image build; it does not accept a Host path, executable, shell fragment, or
arbitrary command. Desired state carries the content-addressed base-image ID,
disk digest, exact Environment/Guest identity, an ephemeral Template-revision
identity, and the already-admitted resource request. Tower independently
revalidates the retained manifest and full disk digest, reserves capacity, and
clones a standalone writable disk before starting Firecracker.

The Host then runs one fixed repository-owned proof: boot, authenticate the
Guest handshake, write a marker under `/workspace`, explicitly flush the
marker's backing filesystem, stop Firecracker, cold boot the same writable disk,
authenticate a different Guest boot ID, read the marker, and destroy the VM and
disk. A successful write response without that durability barrier is not enough
to stop the first VM. Only bounded terminal evidence is returned. The
Host persists the exact terminal observation before reporting it, and the
Controller records it transactionally; identical replay is idempotent while a
changed result fails closed. This slice deliberately adds no general physical
Host command API and no Git or pull-request operations.

### Prepared-image storage

Prepared Template images are implemented by the Go Host agent as immutable
private cache entries, not GitHub Release assets. Ocean is the first demanding
consumer, not a special storage type. A representative Host layout is:

```text
<dataDir>/
  images/<compatibility-key>/<prepared-image-id>/
    disk.raw
    manifest.json
  sandboxes/<sandbox-id>/
    disk.raw
```

`<compatibility-key>` is the exact tuple specified by the architecture's image
preparation section, including the Environment revision. This document does not
define a shorter competing key.

Host SQLite indexes candidates, qualification, preference, pinning, and pruning;
the manifest and disk remain ordinary files. `manifest.json` is strictly decoded
and records the compatibility inputs, warm repository commit, Prepare-input
digest, full disk digest, hygiene evidence, and build metadata. Publishing uses
temporary-file-plus-fsync-plus-rename, and a preferred candidate changes only
after the complete manifest and disk are durable.

`ImageDiskBackend.clone` produces a standalone full copy or filesystem clone for
each Sandbox. The Guest source materializer then imports the WorkOrder's commit
or git bundle, applies its tracked patch/selected files, and runs Init dependency
reconciliation. Refreshing the warm image is therefore a cache optimization;
changing Environment, Template, base-image, Guest, architecture, or platform
compatibility still forces a new Prepare build.

Prepared-image manifests record only the Template Git transport and pinned
host-key configuration digests needed for compatibility and hygiene. The Host
identity fingerprint may appear in build audit metadata, but it is not an image
compatibility input because no identity material is published. The private key,
live agent socket, and signer state are forbidden prepared-image contents.

### Firecracker runtime substrate

Tower's boot kernel is a release asset, not an ambient Host file or mutable
download. The repository pins Firecracker compatibility `v1.15`, Linux kernel
`6.1.155`, AMD64, source URL, exact size `44279576`, and SHA-256
`e20e46d0c36c55c0d1014eb20576171b3f3d922260d9f792017aeff53af3d4f2` in
`tooling/kernel/pins.json`. The release workflow downloads those bytes directly,
verifies them before staging, publishes
`nartctl-kernel_vX.Y.Z_linux_amd64`, and re-verifies the published matrix against
the independent repository pin. The M5 installer verifies the immutable GitHub
asset digest and stages the kernel in the same rollback-capable Host transaction
as the Host, Guest, builder, and configuration. The active release exposes it as
`/opt/nartctl/current/vmlinux`; it is read-only data, not executable code on the
physical Host.

The first tower runtime implementation uses Firecracker's Unix HTTP API in
direct mode behind `PlatformRuntime`; optional jailer integration remains a
later hardening step behind the same interface. VM creation sends the complete
boot source, writable root drive, vsock device, machine configuration, and
`InstanceStart` action before reporting `running`. Host runtime state lives
under `<dataDir>/runtime/sandboxes/<sandbox-id>/` and includes the exact boot
spec, the creating Host kernel boot ID, plus PID, Linux process start-time
ticks, and resolved executable path. Runtime-state schema version 2 requires
that boot fence and a completed `running` phase; older, partial, corrupt, or
incompatible state fails closed without mutation. Within the same Host boot,
observation and termination require all three process-identity values to match,
so PID reuse cannot cause adoption or signalling of an unrelated process. A
different Host boot proves the recorded VMM died: observation reports the
runtime stopped without inspecting the stale PID, cold boot may replace only
the runtime-owned control files while retaining the writable disk, and destroy
removes those control files without signalling the recorded process identity.

The runtime owns its API socket, Firecracker-vsock base path, console log, and
process-state record. `destroy` removes those runtime files but deliberately
does not remove the writable Sandbox disk; the higher lifecycle layer applies
disk and protected-input retention together. `coldBoot` accepts only an absent
or identity-verified stopped VMM and starts from the same retained disk.

The initial `FileImageDiskBackend` makes a private full copy through a
destination-directory temporary file, fsyncs the bytes, publishes without
replacing an existing destination, and fsyncs the directory. Because no backing
path is retained, deleting the prepared source cannot invalidate the Sandbox.
Reflink optimization may replace the byte-copy operation only after proving the
same standalone lifetime contract.

### Protocol

Start with explicit, bounded, versioned JSON envelopes. This keeps the Effect
Controller and Go agents interoperable while the protocol is still changing.
Every message has a maximum encoded size, a protocol version, and closed
decoding for security- or lifecycle-critical tagged unions.

The source of truth is not generated TypeScript or generated Go. It is:

1. the semantic protocol documented in
   [`NARTCTL_ARCHITECTURE.md`](./NARTCTL_ARCHITECTURE.md);
2. Effect Schemas in `packages/protocol`;
3. corresponding Go types and strict decoders in `internal/protocol`;
4. committed valid and invalid JSON fixtures exercised by both test suites.

Do not add protobuf until profiling or protocol-evolution evidence shows that
JSON plus fixtures is inadequate. Dashboard-only APIs may use Effect-native
typed clients, but Host/Guest protocols cannot depend on TypeScript-only runtime
metadata.

Protocol version 4 makes the Controller restart boundary explicit. Every
authenticated Host session begins with an `inventory` DesiredState using
revision zero and no actionable intents. The Controller records the current and
previous Host boot IDs, whether the boot changed, and an `awaiting-snapshot`
state in SQLite. Only after it validates and stores the matching
ObservedSnapshot does it mark that session `synchronized` and emit a
`reconcile` DesiredState containing pending work. This initial snapshot barrier
is the first recovery increment.

The next increment adds a read-only Host-local Sandbox inventory to that
snapshot. The Host deterministically scans the union of
`<dataDir>/sandboxes/<sandboxId>` and
`<dataDir>/runtime/sandboxes/<sandboxId>`, reports standalone `disk.raw`
presence/size, and asks the Firecracker runtime to verify its persisted
PID/start-time/executable identity. The Controller replaces the accepted rows
in SQLite in the same transaction that marks the session synchronized. A new
connection keeps the last accepted inventory visible while its replacement is
awaiting validation. Unknown local names, non-regular disks, corrupt runtime
state, inconsistent process evidence, and duplicate IDs fail closed. This
increment does not adopt, boot, stop, or delete local state.

The Controller now derives an explainable Sandbox recovery plan from its own
desired Sandbox collection and the accepted Host inventory. Each unioned
Sandbox ID receives exactly one disposition: `adopt-running`,
`cold-boot-disk`, `retain-parked`, `preserve-unrecognized`, or `blocked`, plus a
human-readable reason. Duplicate IDs and cross-Host desired records fail the
resync closed. Plans carry the matching Host boot ID and Controller incarnation
ID and replace their prior rows in the same SQLite transaction as inventory and
the `synchronized` marker. A new connection therefore keeps the last accepted
plan visible until its replacement snapshot validates. Planning also joins the
Sandbox's current placement attempt. If a retained Sandbox is stopped after
that attempt reached `succeeded`, `failed`, or `fenced`, the plan is `blocked`
with terminal-attempt evidence instead of the ineligible `cold-boot-disk`.

Protocol version 5 adds bounded recovery-readiness evidence to each Host-local
Sandbox inventory row. Before the first Firecracker boot, Host atomically
publishes `<dataDir>/sandboxes/<sandboxId>/runner.json` as a schema-versioned
`0600` file beside the standalone `disk.raw`. The envelope contains the
immutable Sandbox/platform/Guest and revision identity, requested resources,
and exact native boot specification; it contains no secret, credential, or
Controller authorization. Host accepts it only when strict JSON decoding,
directory identity, current platform and Guest protocol, disk path and exact
size, canonical boot arguments, Guest socket identity, and kernel availability
all agree. A missing envelope is reported as `recoveryState: "missing"`; a
valid envelope is `ready`; a structurally valid older Guest protocol is
`incompatible`; corruption, irregular file type, identity mismatch, or
contradiction still fails the snapshot closed. The Controller persists this
evidence and emits `cold-boot-disk` only for a retained disk whose recovery
state is `ready`. This increment still performs no adoption, boot, stop, or
deletion.

Protocol version 6 adds the durable WorkOrder execution-ownership graph to the
authenticated Host session. Controller stores the WorkOrder, singleton
AgentRun, initial placement attempt, Sandbox, and Controller-minted initial
execution epoch in one SQLite transaction. Exact initial-placement replay is
idempotent; conflicting identity rolls the whole transaction back. Desired and
observed protocol messages are rejected unless every accepted WorkOrder has one
complete, internally consistent graph.

The Host's independent acceptance authority is the strict owner-only
`<dataDir>/sandboxes/<sandboxId>/accepted-work.json`, not `runner.json` and not
the latest Controller message. The file contains the exact accepted ownership
graph and ordered epoch history. For an already accepted
`continue-existing` attempt whose runtime disappeared, Host atomically records
the old epoch as interrupted and a random Host-minted successor/fencing token
for its current kernel boot before asking the native runtime to cold boot the
validated runner envelope. Reconnect replay does not mint another successor.
Controller accepts at most that single successor, validates its boot and state
transition, and adopts it atomically. Unknown Host-local accepted work is
reported and preserved but is not promoted into Controller desire.

This increment intentionally exposes no WorkOrder submission endpoint and has
no production writer for the first `accepted-work.json`; those arrive with the
real WorkOrder launch path. Native recovery creates the Firecracker vsock
listener before cold boot, persists `waiting-for-guest-agent` after the VMM is
running, and advances to `configuring-guest` only after the Guest reconnects
with the exact retained Sandbox, release, prepared-image, and Template-revision
identity, then captures its Guest boot ID. The Host retains that Guest client
for the following configuration slice. A mismatched identity or handshake
deadline fails the recovery and
stops the newly recovered VM. This is still not Sandbox readiness: Guest Init,
protected inputs, workload and harness recovery, superseded-writer fencing, VMM
adoption, and destructive recovery actions remain subsequent slices.

The implementation order is now an explicit correctness gate: no further
recovery slice lands until the system has one production WorkOrder path that
submits through the loopback owner API/CLI, atomically places the ownership
graph, sends an immutable launch intent with the qualified base-image identity,
durably writes `accepted-work.json` before Host acknowledgement, boots and
handshakes the Guest, executes a bounded reviewed workload, persists its result,
and returns that result through the Controller. The initial workload is a
credentialless infrastructure proof; repository checkout, protected inputs,
Pi/HarnessSession, previews, follow-ups, and Git-facing owner tooling remain the
next product slices. This gate is deliberately separate from
`SandboxExercise`: the WorkOrder ID, attempt, epoch, fencing token, retained
Sandbox disk, and terminal evidence all use the production ownership path.

Protocol version 7 implements that gate. `POST /v1/work-orders` and
`nartctl work submit <file>` accept a strict request containing a succeeded
base-image build ID, repository identity, instruction/context, exact base
commit, and one bounded reviewed Guest command. The Controller selects the
enrolled and synchronized Host that owns the base image, then commits the
WorkOrder, AgentRun, placement attempt, Sandbox, initial execution epoch, and
immutable launch row atomically. Pending launch rows enter desired state;
terminal Host evidence removes the launch from desire and remains readable via
`GET /v1/work-orders/:id` and `nartctl work get <id>`.

On the Host, the production WorkOrder execution service verifies the installed
base image against the active release, reserves hard capacity, clones a
standalone disk, writes the recovery runner envelope, and atomically publishes
`accepted-work.json` before native VM creation. It validates the exact Guest
identity, runs the bounded argv command, persists attempt/epoch/Sandbox terminal
state plus `work-order-result.json`, and retains a successful Sandbox for the
next slice. Result replay does not resolve the image, clone a disk, start a VM,
or execute the command again. Command output is capped at 512 KiB.

Protocol version 8 adds bounded exact repository materialization to that same
production path. The reviewed CLI WorkOrder file contains a
`repositoryBundlePath` resolved relative to the JSON file. The CLI reads 1 byte
through 4 MiB, computes SHA-256, and submits the bytes once. Controller validates
the SSH remote, base commit, RFC 4648 base64, decoded size, and digest before
committing the launch. The raw bundle remains internal launch data; loopback API
and CLI responses project only its digest, size, exact commit, remote, and
`/workspace` destination. Protocol envelopes are bounded at 8 MiB, while
workload output remains capped at 512 KiB.

The Guest uses installed Git at the image-contract path `/usr/bin/git`, with
system and global configuration disabled and terminal prompting off. The
explicit path is required because the kernel launches `nartctl-guest` directly
as PID 1 without an inherited shell `PATH`. It writes the bundle only under its
private runtime directory, initializes a private bare verifier, runs
`git bundle verify`, clones without checkout into a private sibling, verifies
the exact commit object, force-checks out that commit, restores the SSH origin,
atomically publishes the workspace, and removes transient bundle/verifier
files. Its durable
`.nartctl/repository.json` contains no bundle bytes. On replay, the marker,
commit object, and origin must still agree, but modified files and newer local
commits are preserved. Host persists the same evidence in `accepted-work.json`
before executing the workload. The initial contract is intentionally
networkless and requires a Git-capable base image.

Protocol version 10 added the first subject-scoped Host SSH-agent relay to the
production WorkOrder command path. When the selected Host uses `gitSsh.mode:
agent`, the Host binds a relay implementation to the accepted Sandbox's current
attempt, execution epoch, and fencing token. The Guest creates
`/run/nartctl/ssh-agent.sock` only for that command, force-sets
`SSH_AUTH_SOCK`, and removes the socket when the command or transport ends.
Agent request and response packets travel as correlated, strict Guest protocol
messages over the existing authenticated vsock session; each decoded packet is
nonempty and capped at 256 KiB. The Host forwards the packet to its already
filtered stable agent socket. The raw owner socket, the filtered Host socket,
and private-key bytes never enter the VM. This step proves bounded signer
access; GitHub fetch/push still depends on the separately qualified Guest
network path and pinned `known_hosts` data. Relay requests respect the bounded
WorkOrder command context instead of imposing a shorter transport deadline. A
two-minute fallback applies only to callers that provide no deadline, allowing
time for interactive 1Password approval without creating an unbounded signer
request.

The shared Go network-policy package is the first implementation of the
NetworkBackend destination gate. It uses `net/netip`, a bounded read-only
iproute2 JSON topology snapshot on Linux, and injected resolver/exact-dialer
seams. Literal addresses and every address returned by DNS are checked before
the dialer receives only a numeric endpoint. Unit tests cover Host/control,
metadata, loopback, link-local, multicast, RFC 1918, ULA, Tailscale, live
Host/on-link/gateway, peer-Guest, public-hairpin alias, and Template-denied
destinations, including IPv4-mapped IPv6 and mixed safe/unsafe DNS answers.
This package is complemented by the native Linux backend below, but neither
unit-tested layer is by itself a qualified Guest network. Protocol version 11
wires both layers into production. The live positive and negative isolation
matrix remains required before the platform qualification reports
`privateNetworkIsolation: ready`.

The Firecracker package now defines an optional injected `NetworkManager` and a
deterministic platform-v1 identity derived from the Sandbox UUID. Its Host and
Guest addresses occupy a `/30` in the IANA benchmarking range
`198.18.0.0/15`; its TAP name fits Linux's 15-byte interface-name limit; and its
Guest MAC is locally administered and unicast. With a manager injected, setup
precedes the VMM, the Firecracker Unix API receives the NIC before
`InstanceStart`, static IPv4 configuration is appended to the kernel command
line, failure unwinds network state, cold boot reapplies it, and destroy cleans
it. `cmd/nartctl-host` injects the unprivileged client in production, so every
Firecracker launch must complete helper setup before the VMM starts.
The least-privilege execution boundary is a second mode of the exact installed
Go binary, supervised as `nartctl-network-helper.service`. Only this process
receives `CAP_NET_ADMIN` and `/dev/net/tun`; the main Host talks to its mode-0600
Unix socket as the same `nartctl` account. The closed 8 KiB JSON protocol names
only a random Sandbox UUID and one of `probe`, `setup`, or `cleanup`; the helper
derives the TAP/IP/MAC identity itself and has no arbitrary command or address
surface. The Linux backend rejects any preexisting TAP whose type or ownership
alias is wrong and any Host address collision before mutation. It owns one TAP,
one atomic per-Sandbox nftables filter table, and one NAT table. Guest input to
the physical Host is dropped; IPv6 and special-use, metadata, RFC 1918,
Tailscale, peer-Guest, live Host-interface, on-link, and gateway IPv4
destinations are dropped; only remaining IPv4 forwarding is masqueraded.
Partial setup rolls back and cleanup refuses to touch an unowned link.

Static Guest boot arguments install public DNS resolvers and GitHub's published
Ed25519 host key before command service begins. Commands that request the
subject-scoped SSH-agent relay receive a forced OpenSSH command with batch mode,
strict host-key checking, the pinned system file, and no user/global fallback.
This GitHub-specific platform-v1 pin enables the first end-to-end Git proof; it
does not replace the architecture's general Template-owned `known_hosts`
contract. The main Host service wants and starts after the helper, no longer has
`/dev/net/tun`, and refuses startup readiness when the closed helper probe
fails. `nartctl-host network-status --json` exposes the same stable operator
check. The checked-in qualification generator creates a bounded WorkOrder that
must prove public DNS and pinned GitHub SSH while controlled Host, router, LAN,
tailnet, and peer-Guest canaries remain unreachable. Those live results, not
unit tests or service readiness alone, are the evidence for a later
`privateNetworkIsolation: ready` qualification.

The Controller persists its general-purpose Sandbox desired state separately
from Host observations. Sandbox ID, WorkOrder, Host, and Template identity are
immutable; exact writes are idempotent; changed content must advance the
per-Sandbox desired revision; and each accepted change advances the shared
per-Host desired-state revision. The Host session reads that collection once
after accepting observations, uses the same values for recovery planning, and
sends them in the following `reconcile` message. Protocol version 7's narrow
WorkOrder submission endpoint is now the first production writer for these
placement and Sandbox records; there is still no independent arbitrary Sandbox
creation endpoint. Empty desired state still causes Host-only state to be planned as
`preserve-unrecognized`; Host-reported state is never promoted into Controller
desire. Planning remains read-only except for the narrow, validated protocol-v6
adoption of a known current attempt's one Host recovery successor.

The current owner inspection surface is `nartctl recovery get <host>`. It reads
the enrolled Host and its current resync state from the Controller's loopback
API. During a replacement resync it honestly reports `awaiting-snapshot` while
retaining the last accepted restart evidence, observed Sandbox inventory, and
explained recovery plan. A Host that has never begun resync returns not found
rather than synthesizing an empty result. This command is read-only: it does not
adopt, boot, stop, discard, or otherwise change a Sandbox.

Protocol version 9 closes the retained-Guest upgrade failure mode. A candidate
Host no longer aborts its authenticated session merely because one otherwise
valid retained Sandbox was written by an older Guest protocol. The inventory
row carries that exact Guest protocol, and the Controller persists a blocked
`needs-guest-upgrade` recovery plan while keeping the Host synchronized. The
owner may retain the Sandbox or run `nartctl sandbox discard <sandbox-id>`.
Discard is intentionally narrower than cancellation: the Controller accepts it
only for a terminal placement attempt, advances the Sandbox to a new
`destroyed` desired revision, and the Host stops the exact Firecracker runtime,
removes only that Sandbox's retained state, releases its capacity reservation,
and reports one final `destroyed` observation. Replay is idempotent, and the
remaining immutable launch row cannot recreate a destroyed Sandbox.

The root-owned Host installer runs the candidate protocol's read-only Sandbox
inventory before loading the candidate builder, publishing a release, switching
`current`, or restarting systemd. Valid older Guest metadata produces an
explicit owner-recovery warning and does not block the upgrade; corrupt or
contradictory retained metadata blocks before activation. This candidate
preflight and the runtime quarantine use the same collector, preventing a
release from passing installation and then entering a reconnect loop on the
same retained state.

The Host also maintains `<dataDir>/host-lifecycle.json` as a strict, bounded,
owner-only, atomically replaced lifecycle marker. It contains schema version 1,
the kernel boot ID, a random service-session ID, and a `running | clean` phase.
Only the session that still owns both IDs may mark itself clean after an orderly
service exit; internal failures and abrupt termination leave the marker
running. The next Host session reports `unknown`, `same-host-boot`,
`clean-host-restart`, or `unclean-host-restart` plus the prior boot ID when
known. TypeScript and Go decoders reject classifications inconsistent with the
current snapshot boot ID. The Controller stores the accepted restart evidence
in the same resync transaction as the Sandbox inventory. This classifies the
recovery boundary only; it does not authorize adoption, boot, stop, or delete.

The Firecracker Guest initiates a vsock connection to Host CID 2. Firecracker
maps that connection to `<uds_path>_<port>`, where the Host listener already
exists with owner-only permissions before VM start. The Guest sends
`GuestHello` first. Host commands then use `GuestCommandRequest`, ordered
`GuestCommandOutput`, and terminal `GuestCommandResult` envelopes. Requests are
limited to 3,600 seconds and 16 MiB of combined output; individual decoded
output chunks are limited to 64 KiB. The Guest executes argv directly without
a shell unless the typed argv explicitly selects one, merges only the provided
environment overlay, bounds output before encoding, and kills the command
process group on timeout or transport cancellation.

V1 starts Guest-managed repository, toolchain, workload, and harness commands as
root inside the Linux VM and uses `/workspace` as the writable project root.
This intentionally avoids guest sudo/user-namespace setup for the personal
coding workflow. No physical-Host path, Docker engine socket, Tailscale socket,
1Password socket, or unrestricted Host command channel is mounted into the
Guest. Host interactions remain the typed Guest protocol, declared preview
streams, protected-input delivery, and the subject-scoped SSH-agent relay.

## 4. Filesystem and repository layout

The new implementation repository at
`/Users/nartc/code/github/nartc/nartctl` should start with this shape:

```text
nartctl/
  .github/
    workflows/
      ci.yml
      release.yml
  .agents/
    skills/
      effect-ts/
      effect-v3-to-v4/
  .repos/
    effect/                    # pinned Effect Git submodule
  apps/
    cli/
    controller/
    dashboard/
      test/
        msw/                    # dashboard request handlers and server
  packages/
    controller-client/
    domain/
    protocol/
  cmd/
    nartctl-guest/
    nartctl-host/
  internal/
    guest/
    host/
    protocol/
    runner/
      firecracker/
      vfkit/
  protocol-fixtures/
  tooling/
    biome/
      no-module-mocking.grit
  docs/
    NARTCTL_ARCHITECTURE.md
    NARTCTL_TECH_STACK.md
  .gitignore
  .gitmodules
  AGENTS.md
  README.md
  biome.json
  go.mod
  go.sum
  mise.lock
  mise.toml
  package.json
  pnpm-lock.yaml
  pnpm-workspace.yaml
  tsconfig.base.json
```

The two nartctl planning documents are authoritative files under `docs/`.
`README.md` contains the concise clone, `mise install`, development, check, and
build instructions needed by the implementation repository; it links to rather
than duplicates the architecture specifications.

Workspace package names use the private `@nartctl/*` scope. All workspace
packages have `"private": true`; nartctl is not being structured for npm
publication. Use pnpm's `workspace:*` protocol for all internal dependencies.

Dependency direction is one-way:

```text
apps/controller -> packages/domain + packages/protocol
apps/cli        -> packages/domain + packages/controller-client
apps/dashboard  -> packages/domain + packages/controller-client
controller-client -> packages/domain + packages/protocol
protocol          -> packages/domain
domain            -> Effect core only
```

`packages/domain` is pure and cannot import Node, browser, SQLite, HTTP, or an
application package. Application packages are never imported by another
application. Dashboard-only test utilities stay with the dashboard instead of
creating a shared testing package before a second consumer exists.

The Go module is intentionally at the repository root. There is one `go.mod`
and no `go.work` until a second independently versioned Go module actually
exists.

## 5. pnpm workspace and dependency policy

`pnpm-workspace.yaml` is both the package map and the central version catalog:

```yaml
packages:
  - apps/*
  - packages/*

minimumReleaseAge: 1440
minimumReleaseAgeStrict: true
strictDepBuilds: true
allowBuilds:
  better-sqlite3: true
  esbuild: true

catalog:
  effect: beta
  # Matching @effect/* beta entries are declared together here.
```

The scaffold must replace the comment with the exact package names actually
used; unused Effect packages are not preinstalled. The initial build-script
allowlist covers the Node SQLite binding and Vite's build helper; remove an
entry if the resolved graph does not contain it, and review any new entry before
allowing it. The root package owns shared development dependencies such as
TypeScript 7, `@biomejs/biome`, Vitest, MSW, and Playwright. The dashboard owns
its Solid, TanStack, and Kobalte runtime dependencies. Shared runtime libraries
use the catalog so their versions cannot drift between packages.

Every TanStack adapter actually used by the dashboard has an explicit catalog
entry. Packages on different TanStack release lines are not forced to share a
version number. Any pre-1.0 or prerelease adapter is pinned to an exact catalog
version and upgraded in a focused change with typecheck, Vitest, and Playwright
verification; the lockfile remains the exact installation record. Do not add a
TanStack package merely to make the catalog look complete.

Repository policy:

- commit `pnpm-lock.yaml`;
- install with `pnpm install --frozen-lockfile` outside intentional dependency
  updates;
- use pnpm's build-script allowlist for native packages such as the selected
  SQLite binding and for required build tools; never enable all dependency
  scripts globally;
- require packages to be at least one day old for new resolutions, with a
  version-specific exception only when Chau intentionally needs a fresh release;
- keep registry credentials URL-scoped and out of the repository;
- do not use npm or Yarn to mutate package manifests or the lockfile. The
  upstream-documented `npx skills` maintenance command is the narrow exception;
  it updates committed skill files, not the dependency graph.

pnpm is a repository tool installed by mise, not Corepack. `packageManager` in
the root manifest records the expected pnpm release, while `mise.lock` supplies
the exact executable used by local development and CI.

## 6. Agent skills and local Effect source

Install the complete [Effect-TS/skills](https://github.com/Effect-TS/skills)
collection into the repository with its documented command:

```sh
npx skills add Effect-TS/skills
```

Commit the generated project-local skills under `.agents/skills`. The
`effect-ts` skill is active guidance for this greenfield repository. The
`effect-v3-to-v4` skill remains committed for provenance and future imported
code, but it is not part of the greenfield implementation path. Skills are
reviewed source files, not an install-time download, so two clones at the same
nartctl commit give agents the same instructions.

Skill updates are explicit maintenance changes: run the upstream installer,
inspect the full skill diff, record the upstream commit in the update commit
message, and merge it separately from behavioral application changes. Never
silently refresh skills during `mise install`.

The `effect-ts` skill also requires Effect source at `.repos/effect`. Track that
path as a real Git submodule rather than an ignored clone or package lifecycle
side effect:

```ini
[submodule ".repos/effect"]
  path = .repos/effect
  url = git@github.com:Effect-TS/effect.git
  shallow = true
```

The root repository records a reviewed Effect commit as its gitlink. Do not set
a moving submodule branch and do not ignore `.repos/effect`; `.gitignore` may
ignore other ad hoc `.repos/*` research checkouts while explicitly retaining the
Effect submodule. `mise install` runs `git submodule sync` followed by
`git submodule update --init --recursive --depth 1` for this exact path, so a
normal clone needs no separate `--recurse-submodules` instruction. Cloning with
that flag remains harmless and makes bootstrap faster.

Effect source updates are intentional standalone changes: update the submodule
to a reviewed upstream commit, run the complete TypeScript gates, inspect the
Effect gitlink diff, and commit that pointer. Bootstrap never runs `--remote`,
checks out a branch, or advances an initialized submodule beyond the commit
recorded by the parent repository.

The checkout is research material for agents, not a build dependency. Runtime
code imports only packages resolved through pnpm. The pnpm lockfile, not the
submodule contents, determines application behavior.

## 7. Biome and generated files

Use one root `biome.json` and one lockfile-pinned `@biomejs/biome` 2.x
development dependency. Biome owns formatting, import organization through its
`organizeImports` assist action, and its built-in recommended lint rules for
JavaScript, TypeScript, TSX, JSON/JSONC, and CSS.

There is no Prettier, `prettier-plugin-organize-imports`, ESLint,
typescript-eslint, Solid lint plugin, Effect lint plugin, or standalone
JavaScript lint task. Biome's linter runs because it is already part of
`biome check`/`biome ci`; keep it to the recommended rules plus the explicit
no-module-mocking policy. Do not grow a hand-curated style-rule bureaucracy.

The repository uses these two Biome modes:

- `pnpm exec biome check --write .` applies formatting, safe fixes, and import
  organization during development;
- `pnpm exec biome ci .` performs the same formatter, linter, and assist checks
  without writes in `mise run check` and CI.

The checked-in GritQL plugin at
`tooling/biome/no-module-mocking.grit` structurally rejects the forbidden
Vitest/Jest module-replacement calls. Biome's `noRestrictedImports` rule rejects
module-loader/proxy mocking packages. This is the only custom lint policy in the
initial repository.

Biome is not the typechecker and does not depend on TypeScript 7's compiler API.
`tsc` remains authoritative for types. If the repository wants to use new
TypeScript syntax that the pinned Biome parser does not yet understand, update
Biome first or defer that syntax; do not restore Prettier, ESLint, or a
TypeScript 6 sidecar.

Biome does not currently format Markdown, YAML, or TOML. Keep those files
human-readable and validate them with their owning tools; do not add a second
general-purpose formatter just for them. Go source uses `goimports`, which
includes `gofmt` behavior and maintains imports. Shell scripts stay small,
portable, and behavior-tested without a separate shell linter.

Generated files must live in an obviously named generated directory or contain
a generated-file header. Biome and `goimports` either reproduce them
deterministically or ignore them explicitly. Generated protocol artifacts never
replace the cross-language fixtures as the compatibility gate.

## 8. Testing stack

### Required TypeScript verification

Every TypeScript change has two independent required gates:

1. `mise run typecheck` runs `tsc --noEmit` for every TypeScript workspace,
   including test code. Vite and Vitest transpilation do not count as
   typechecking.
2. `mise run test:ts` runs the Vitest workspace once in deterministic CI mode.

Both gates run in `mise run check`. A passing Vitest suite cannot compensate
for a type error, and a passing typecheck cannot compensate for missing runtime
behavior.

### No module mocking

Module mocking is prohibited across all TypeScript tests. In particular:

- do not use `vi.mock`, `vi.doMock`, `vi.unmock`, `vi.resetModules`, Jest
  equivalents, module-loader/proxy mocking packages, or import-cache tricks;
- do not mutate or spy on exports of an imported module;
- do not replace or spy on global `fetch` to test request behavior;
- do not hide a module mock inside a shared test helper.

Test through explicit application boundaries instead. Effect dependencies are
provided as typed test Layers. Solid components are rendered with real Router,
QueryClient, Form, Store, and Controller-client modules. Dashboard HTTP
behavior is supplied at the network boundary by MSW.

This rule is machine-enforced by Biome over all repository-owned JavaScript,
TypeScript, and TSX files, excluding only generated and vendored files. The
checked-in structural GritQL rule rejects forbidden module-mocking calls, and
`noRestrictedImports` rejects module-loader/proxy packages. Vitest then exercises
the real modules and explicit dependencies; no TypeScript 6 compiler API is
installed merely to inspect test source.

### TypeScript and Effect

- Vitest is the only JavaScript/TypeScript unit-test runner.
- Effect tests use `@effect/vitest`, TestClock, test Layers, and scoped resource
  assertions.
- Test services are real, typed implementations constructed with `Layer.succeed`
  or `Layer.effect`; their use is dependency injection, not module replacement.
- Placement tests provide typed `PlacementAdvisor` Layers for valid, malformed,
  unavailable, and adversarial recommendations. They prove the service never
  receives secret/protected-input values and the Controller rejects candidate
  IDs outside its deterministic eligible set.
- Telemetry tests run the real Effect OpenTelemetry integration against a local
  loopback OTLP fixture, plus a typed unavailable-exporter Layer for failure
  behavior. They verify redaction and bounded/non-blocking export without module
  replacement or a globally installed collector.
- Filesystem and SQLite integration tests use a fresh temporary data directory
  and real SQLite unless the test is specifically about a domain service seam.
- Controller tests bind to loopback on ephemeral ports.
- Request-admission integration tests exercise the real HTTP middleware: a
  trusted loopback Serve peer with the configured login succeeds; missing and
  wrong logins fail; and a non-loopback peer cannot authenticate by spoofing a
  Serve header.
- Mutation tests reject null, missing, and unknown browser Origins, simple form
  content types, and unsafe requests from output origins. They accept JSON from
  an allowed browser Origin and accept a no-Origin CLI request only after trusted
  Tailscale/loopback admission. GET and HEAD behavior is verified to be
  side-effect free.
- CLI integration tests spawn the real built executable in temporary Git
  repositories. Fixtures cover root and worktree discovery, exact base commit,
  tracked patches, explicit selected files, default ignored/untracked exclusion,
  stdin schema decoding, JSON-only stdout, diagnostic-only stderr, and stable
  exit codes.
- Release-installer tests run the real Effect HTTP client and Node SHA-256 code
  against a loopback GitHub-release API/asset fixture. They reject a wrong tag,
  `immutable: false`, missing or malformed digest, wrong asset name/size,
  truncated bytes, and digest mismatch before any install action. The Host path
  uses a loopback SSH process fixture and temporary remote root to prove bounded
  staging, atomic replacement, handshake failure rollback, and that no GitHub
  token is passed to the remote side; it does not replace installer or SSH
  modules. The same fixture covers the architecture-correct OCI builder asset,
  Docker load/identity verification, mismatch rejection, and rollback to the
  previously configured builder identity.
- No test relies on wall-clock sleeps for scheduling or retry behavior.

### Solid

- Use Vitest's `jsdom` environment and `@solidjs/testing-library` for focused
  component and feature behavior.
- Render the real application providers through one test render helper. Each
  test receives a fresh TanStack QueryClient and Router history; Query retries
  are disabled in tests and no cache instance leaks between tests.
- Use `msw/node` in Vitest for every simulated dashboard HTTP request. Keep
  reusable handlers in `apps/dashboard/test/msw`, start the server once, reset
  per-test overrides after each test, and close it after the suite.
- Configure MSW with `onUnhandledRequest: "error"`. An unexpected request is a
  failed test, not an accidental trip to a real Controller.
- MSW handlers model status codes, headers, delays, malformed payloads, network
  failures, and success responses. They do not bypass the shared Controller
  client, TanStack Query, or schema decoding.
- Template authoring tests use the real Solid forms, TanStack Query mutations,
  shared Controller client, and Effect Schemas against MSW handlers for create-
  revision and duplicate endpoints. They assert immutable IDs/history rather
  than replacing Template modules.
- Template Git form tests use MSW to verify SSH origins, pinned host keys,
  Prepare/runtime requirements, selected-Host identity readiness and scope
  warnings, and the absence of key-source fields or private key material from
  every dashboard request/response.
- Assisted-placement component tests use the real Solid/TanStack path and MSW at
  the Controller HTTP boundary. They cover explanations, manual edits, fallback,
  and required confirmation; they do not mock the placement module.
- WorkOrder detail tests render the real route and exercise retained preview,
  lifecycle, terminal, checks, and artifacts. MSW verifies those infrastructure
  controls never expose a Host credential and that no Git push, pull-request,
  review, or GitHub-token API is present.
- Component tests run the shared client with both relative same-origin and
  absolute cross-origin Controller base URLs. MSW assertions prove that cookies,
  credentials, `Authorization`, and API-token headers are absent while exact
  methods/URLs and runtime configuration decoding remain correct.
- Use per-test MSW handler overrides for exceptional scenarios. Avoid catch-all
  handlers that can make a wrong endpoint or method pass.
- Streaming transport tests use an explicit injected transport service or a
  real loopback server when transport semantics are under test; they never
  replace an imported EventSource/WebSocket module.
- Use Playwright with Chromium for dashboard routes, responsive layouts, origin
  boundaries, streaming updates, and terminal safety fixtures. Run the complete
  behavior suite against one real test Controller, then add focused deployment
  fixtures proving Controller-served same-origin assets and a Vite/static server
  on a separately allowed private origin both perform an admitted read,
  mutation, and SSE connection without an application credential. Do not
  duplicate the full UI suite merely to change the asset origin. Null/unknown
  dashboard origins and every untrusted-output origin are rejected.
  Browser-terminal WebSockets retain their separate capability/origin fixtures.
  End-to-end tests use an explicit test `RequestIdentity` Layer and a fake runner
  rather than MSW or module mocks.
- A labelled M5 deployment smoke test calls the real Tailscale Serve URL and
  proves Serve supplies the configured owner identity and the grant rejects a
  non-permitted device. Generic CI does not pretend to test live tailnet policy.
- Add WebKit only when the iPhone/Safari path exposes a concrete compatibility
  issue; do not triple the browser matrix by default.

### Go

- Use the standard `testing` package, table tests, fuzz tests for decoders and
  framing, and `go test -race` on supported development/CI targets.
- Process-supervision tests use real child processes with deadlines and exact
  cleanup assertions.
- Runner unit tests use the fake seam; live Firecracker and vfkit tests retain
  their explicit hardware labels and never masquerade as generic CI tests.
- Prepared-image tests exercise durable publication, full-disk digest/manifest
  mismatch, hygiene failure, preferred-candidate refresh, pruning, and survival
  of standalone Sandbox clones after their prepared source is deleted. Live
  platform tests prove exact WorkOrder source replaces the warm Ocean checkout
  on both architectures.
- Base-disk builder tests use a fake command boundary for failure matrices and a
  real Docker-labelled smoke gate for the complete source-container export,
  networkless builder, Guest injection, ext4, `e2fsck`, manifest, digest, and
  atomic publication path. The live Tower and m2 gates build only their native
  architecture and boot the resulting disk through Firecracker and vfkit
  respectively.
- SSH Git tests use generated keys and a real loopback SSH server. They prove
  pinned-host-key enforcement, clone/fetch/push through the real Git/OpenSSH
  client, one selected agent identity, no Guest/prepared-image key bytes, relay
  teardown on fencing, recovery from Host-local key-file and filtered-agent
  modes, fingerprint mismatch rejection, and `needs-ssh-unlock` when the selected
  identity is unavailable after restart. Linux integration additionally proves
  the owner-agent bridge exposes only the pinned signer through its stable
  group socket while the raw owner-session socket and unrelated signers remain
  inaccessible to the Host service identity.
- Host diagnostic tests run `version`, `status`, `doctor`, and `inventory`
  against real temporary Host files/SQLite and supervised process fixtures with
  no Controller. They verify stable JSON/stdout/stderr/exit behavior, permission
  errors, and identical before/after state digests so a supposedly read-only
  command cannot silently reconcile or repair.

### Cross-language

Both TypeScript and Go must accept every valid fixture and reject every invalid
fixture in `protocol-fixtures`. Fixtures cover protocol versions, unknown tags,
size bounds, IDs, fencing tokens, event gaps, execution epochs, SSH-agent stream
binding, and forward/backward compatibility. A wire-contract change is
incomplete until both suites pass in the same commit.

## 9. The mise bootstrap contract

The only prerequisites before cloning are:

1. Git, which is necessarily already available to clone the repository;
2. `mise` 2026.7.13 or newer;
3. Chau's working SSH Git identity/agent for the implementation repository and
   its SSH submodule;
4. OS facilities that a user-level tool manager cannot create, such as macOS
   Xcode Command Line Tools or Linux build essentials when a dependency truly
   compiles locally.

After cloning, this is the complete ordinary developer bootstrap:

```sh
mise install
```

On the first run, mise may ask the user to trust the repository's `mise.toml`
before executing its hook. Accepting that repository-scoped trust prompt is part
of the command, not a separate setup workflow.

`mise install` must leave the checkout with:

- Node 24;
- pnpm 11;
- Go 1.26;
- `goimports`, `govulncheck`, and the SQLite CLI;
- the TypeScript 7 compiler/LSP package and Biome 2 binary from the frozen pnpm
  lockfile;
- all pnpm dependencies from the frozen lockfile;
- explicitly allowlisted native package builds completed;
- the Playwright Chromium binary;
- `.repos/effect` initialized at the exact gitlink commit recorded by the parent
  repository;
- every `mise run` task ready without global npm or Go package installs.

The intended `mise.toml` shape is:

```toml
min_version = "2026.7.13"

[settings]
lockfile = true

[tools]
node = "24"
pnpm = { version = "11", depends = ["node"] }
go = "1.26"
sqlite = "3"
"go:golang.org/x/tools/cmd/goimports" = { version = "latest", depends = ["go"] }
"go:golang.org/x/vuln/cmd/govulncheck" = { version = "latest", depends = ["go"] }

[hooks]
postinstall = { task = "bootstrap" }

[tasks.bootstrap]
description = "Install locked project dependencies and local research inputs"
run = [
  "git submodule sync -- .repos/effect",
  "git submodule update --init --recursive --depth 1 -- .repos/effect",
  "pnpm install --frozen-lockfile",
  "pnpm exec playwright install chromium",
]
```

Commit `mise.lock` so every loose release line above resolves to reviewed exact
versions and download checksums. `latest` is acceptable only because the mise
lockfile pins the two Go tools. Dependency-update work refreshes that lock
deliberately.

The postinstall hook runs even when all mise tools are already installed. Every
bootstrap operation must therefore be idempotent. pnpm uses its lockfile and
content-addressed store, Playwright skips an installed matching browser, and the
Git submodule command leaves an already-correct Effect checkout at the parent
repository's recorded commit.

Real Host execution has additional machine-level prerequisites—Tailscale,
1Password/age, KVM/Firecracker on tower, and vfkit/VZ networking on m2. Those
belong to Host readiness and the architecture's deliberate machine setup. They
are not hidden inside a developer bootstrap or installed onto arbitrary
machines by `mise install`.

The trusted image-builder uses separate, architecture-native Debian 13.2 slim
base manifests rather than a floating multi-platform tag:

```text
linux/amd64 sha256:32ccbb2ff8fdcb839bbe9c03c33e4e962b51fe8859249f821638d674b0b88d66
linux/arm64 sha256:fbecdc3332360d5b232e8bac4fbf2f1ec51f5e5298993e2287ed9482501486b0
e2fsprogs 1.47.2-3+b11
```

The release workflow builds each archive on a native Linux runner. The reviewed
Dockerfile installs only the pinned filesystem tool package and the matching
static `nartctl-image-builder`, and labels the image with its closed format,
version, commit, OS, and architecture identity. Changing any base digest or
package version is a deliberate repository-contract change.

Tower pins Firecracker `v1.15.1` for the Phase 1 vertical slice. Install the
official `firecracker-v1.15.1-x86_64.tgz` release asset only after its exact size
of `7622285` bytes and SHA-256 digest
`d4a32ab2322d887ca1bc4a4e7afa9cc35393e6362dfc2b3becb389d362e4275a` are
verified. Both `firecracker` and `jailer` must come from that verified archive.
Changing the version, asset, size, or digest is a deliberate repository-contract
change rather than an automatic latest-version upgrade.

Install the verified Firecracker release on tower under the following
root-owned, versioned prerequisite layout:

```text
/opt/nartctl/prerequisites/firecracker/
  releases/v1.15.1/
  current -> releases/v1.15.1
/usr/local/bin/firecracker -> /opt/nartctl/prerequisites/firecracker/current/firecracker
/usr/local/bin/jailer -> /opt/nartctl/prerequisites/firecracker/current/jailer
```

The version directory contains the complete verified upstream release tree plus
relative `firecracker` and `jailer` links to the versioned binaries. Publish a
new version directory before atomically replacing `current`; never edit an
already published version directory in place. The stable `/usr/local/bin` links
are created during deliberate machine setup and do not change during a version
switch.

Tower runs `nartctl-host.service` as the dedicated `nartctl` system user and
primary group. The account has `/var/lib/nartctl` as its home and mutable state
directory, `/usr/sbin/nologin` as its shell, and `kvm` as a supplementary group.
Root owns `/etc/nartctl` and grants the `nartctl` group read/traverse access;
`nartctl` owns `/var/lib/nartctl`. The systemd unit creates `/run/nartctl` through
`RuntimeDirectory=nartctl`; setup does not maintain that volatile directory by
hand. It exposes `/run/user` read-only so the service can connect to its rootless
Docker socket while keeping `/home` and `/root` inaccessible. Root continues to
own all installed executables and version-switch links.

Tower also runs `nartctl-owner-agent-bridge.service` as
`nartctower:nartctl`. Systemd creates `/run/nartctl-owner-agent` with mode
`0750`; the bridge publishes `tower-github.sock` with mode `0660`. The main Host
unit wants and starts after the bridge, but the identity remains optional so a
locked or absent owner agent cannot stop credentialless reconciliation. The
bridge is `PartOf=nartctl-host.service`, so an installer-driven Host restart
also reloads the bridge from the newly selected `/opt/nartctl/current` release.
The bridge unit exposes only `AF_UNIX`, keeps the home filesystem read-only, and
has no device access. The main Host unit continues to make `/home` inaccessible
and can reach only the filtered runtime socket.

Host, Guest, image-builder, pinned boot kernel where applicable, and the reviewed Host configuration are activated
as one bounded installation transaction:

```text
/opt/nartctl/
  releases/vX.Y.Z/
    nartctl-host
    nartctl-guest
    nartctl-image-builder.oci.tar
    vmlinux
    install-manifest.json
  current -> releases/vX.Y.Z
  prerequisites/firecracker/...
/usr/local/bin/nartctl-host -> /opt/nartctl/current/nartctl-host
/etc/nartctl/host.yaml
```

The stable diagnostic link is a one-time deliberate machine-setup path. Create
it as a root-owned absolute symlink and normalize its SELinux label with
`restorecon`; subsequent installs switch only `/opt/nartctl/current`, so the
stable link does not change and the bounded installer helper does not need
permission to rewrite `/usr/local/bin`.

`nartctl-host.service` executes `/opt/nartctl/current/nartctl-host serve
--config /etc/nartctl/host.yaml` as the `nartctl` account. The unit creates
`/run/nartctl`, and the service listens on `/run/nartctl/host.sock`. After an
atomic `current` switch and restart, the installer invokes `nartctl-host status
--json`; the local socket must report the requested release and a compatible
protocol before the install succeeds. The helper validates the staged
configuration with the Host's strict schema, installs it as
`root:nartctl`/`0640`, and preserves the prior file until the handshake succeeds.
A builder-load, release-switch, restart, or handshake failure restores
`current`, the prior configuration, and the prior loaded builder identity before
restarting the prior service and reporting the attempted version. Retain the
active release and the immediately preceding successful release; prune older
application releases only after a successful handshake.

Before any release mutation, the helper also inspects every retained Sandbox
with the staged release's protocol. This preflight occurs before builder load or
release publication. An older but valid Guest is returned as a bounded warning
for Controller-owned recovery; malformed identity or recovery metadata aborts
the install without switching the active release.

Tower's owner-run installer stages one attempt at
`/var/tmp/nartctl-installer/incoming`, owned by `nartctower:nartctower` with mode
`0700`. The fixed root-owned helper `/usr/local/libexec/nartctl-install-host`
accepts no command-line arguments and reads only that staging directory. The
only passwordless sudo rule is the literal command:

```text
nartctower ALL=(root) NOPASSWD: /usr/local/libexec/nartctl-install-host
```

Manifest schema v3 contains exactly five staged regular files: Host, Guest,
`nartctl-image-builder.oci.tar`, `host.yaml`, and `install-manifest.json`. The
helper rejects symlinks, extra entries, malformed manifests, wrong fixed
names/platform metadata, size or digest mismatches, invalid Host configuration,
and files above their bounds. It serializes through a fixed root-owned lock,
writes only the approved `/opt/nartctl` release paths and
`/etc/nartctl/host.yaml`, performs only the fixed builder load and identity
verification against the configured Docker engine, controls only
`nartctl-host.service`, and performs the compatible local status handshake. It
accepts no caller-selected path, image name, command, service name, or
environment-based destination override.

## 10. Standard tasks

Developers and CI call repository behavior through mise so shell activation is
optional:

| Task | Contract |
| --- | --- |
| `mise run dev` | Run Controller and Vite on separate loopback origins with the loopback-only development identity Layer and an explicit dev origin allowlist |
| `mise run dev:controller` | Run only the Effect Controller watcher |
| `mise run dev:dashboard` | Run only Vite using `nartctl-config.json` to address the dev Controller directly |
| `mise run fix` | Apply Biome formatting, safe fixes, and import organization, then run goimports |
| `mise run typecheck` | Typecheck every pnpm workspace package with TypeScript 7 |
| `mise run test:ts` | Run the Vitest workspace, including Effect and Solid/MSW tests |
| `mise run test` | Run deterministic Vitest, Go, and cross-language protocol tests |
| `mise run test:e2e` | Run Playwright Chromium tests |
| `mise run test:race` | Run the supported Go race suite |
| `mise run check` | Run Biome CI, goimports verification, `go vet`, TypeScript 7 typecheck, tests, and protocol fixtures |
| `mise run build` | Build Controller, CLI, dashboard assets, Host, Guest, and the native image-builder archive |
| `mise run release:build` | Build the complete tagged platform-asset matrix into `dist/release` without publishing |
| `mise run release:verify` | Verify platform names, archive contents, embedded metadata, and clean-tree/tag consistency without publishing |
| `mise run install:m5 -- vX.Y.Z` | Download, verify, and atomically install one exact Controller/CLI/dashboard release for M5 without activating services |
| `mise run install:host -- <m2\|tower> vX.Y.Z` | On M5, download and verify exact Host/Guest/image-builder/kernel assets, stage them over SSH, atomically install and load them, restart, handshake, and retain rollback |
| `mise run audit` | Run the selected JS dependency audit path and `govulncheck ./...` |

Root pnpm scripts may provide the JavaScript portions behind these tasks, but
the documented human/CI entrypoints are the mise tasks. There is no additional
task runner.

`mise run check` intentionally excludes Playwright and live hardware tests so
the tight loop stays useful. CI adds `mise run test:e2e`; labelled physical
machines run the Firecracker/vfkit gates from the architecture document.

## 11. Build, releases, and local installation

Use Vite only for the dashboard. Controller, CLI, and shared TypeScript packages
compile with TypeScript to Node-compatible ESM; do not introduce a server
bundler until deployment evidence requires one. Development uses `tsx watch`
for the Node applications.

`mise run build` produces:

```text
dist/
  controller/                 # Node ESM and migrations
  dashboard/                  # static Vite assets and runtime-config example
  cli/                        # Node ESM CLI
  bin/
    nartctl-host-<os>-<arch>
    nartctl-guest-linux-<arch>
  image-builder/
    nartctl-image-builder-linux-<arch>.oci.tar
```

Go builds use reproducible flags and inject only the nartctl version, Git commit,
and build time required for diagnostics. Host and Guest binaries remain normal
static Go executables. Do not package them through npm.

### GitHub Release contract

GitHub Actions publishes through an explicit `workflow_dispatch` release action,
not from an owner-pushed tag. The owner selects `patch`, `minor`, or `major` for
the exact current `main` commit. Repository-owned Node code finds the highest
reachable stable tag, calculates the next version, and generates bounded
Markdown notes from the conventional commit subjects since that tag. Direct
commits are therefore represented without requiring a pull request or a
workflow-authored changelog commit.

The release workflow requires a successful `CI` push run on `main` for the exact
selected source commit instead of rerunning `mise run check`, Playwright, and
the ordinary build. It still runs the supported release build matrix because CI
uses `dev` metadata while the semantic version selected at dispatch must be
embedded in every published binary. The release-only verifier checks asset
names, archive contents, version, commit, and protocol version. Immediately
before publication the workflow confirms that the selected commit is still
remote `main`. The REST publisher rejects an existing version tag or release,
creates a draft release
whose new tag targets the exact verified commit, uploads the complete matrix,
verifies that tag resolution, and then publishes. Enable GitHub release
immutability for the repository. The workflow never edits an already published
release. An interrupted draft is recoverable only when its target commit equals
the exact `main` commit selected by the new dispatch; an older ancestor is not a
valid recovery source. `docs/RELEASING.md` is the operator runbook.

The initial asset matrix is:

```text
nartctl-controller_vX.Y.Z_darwin_arm64.tar.gz
nartctl-host_vX.Y.Z_darwin_arm64
nartctl-host_vX.Y.Z_linux_amd64
nartctl-guest_vX.Y.Z_linux_arm64
nartctl-guest_vX.Y.Z_linux_amd64
nartctl-image-builder_vX.Y.Z_linux_arm64.oci.tar
nartctl-image-builder_vX.Y.Z_linux_amd64.oci.tar
nartctl-kernel_vX.Y.Z_linux_amd64
```

The Controller archive contains the Node production deployment, migrations,
CLI, dashboard, runtime-config example, and a closed `nartctl-release.json`
identity containing the exact tag, commit, OS, and architecture. The M5
installer downloads the native Host binary, the Linux Guest binary matching
each selected Host, the native Linux image-builder archive matching that Host's
Docker engine, and Tower's pinned Firecracker kernel, then stages them over SSH.
Asset names and embedded OS/architecture/version/commit/protocol metadata must
agree. The Host installer derives the staged installation protocol from the
verified Host and Guest binary metadata and requires both binaries to match; it
never supplies that value from a separately maintained installer constant. The
kernel separately matches the repository's exact size and digest pin.

The privileged Host helper treats every closed structure it decodes as part of
its own compatibility boundary. Adding a required field or advancing the
format of the install manifest, embedded Host/Guest metadata, builder identity,
or another helper-verified object requires advancing the install-manifest
schema in the same release. The old helper must reject that new schema before
it interprets staged assets; the operator then upgrades the fixed helper from
the exact immutable release commit before retrying the application install. The
Go helper and all Host-side installed-manifest readers consume one shared schema
constant.

There is no separate Darwin/Linux `nartctl` Controller-CLI asset for execution
Hosts. M5 receives the Effect CLI inside its Controller archive; m2 and tower
receive `nartctl-host`, whose diagnostic subcommands require no Node runtime.

Publishing is owned by the repository workflow. Its ephemeral `GITHUB_TOKEN`
has Actions read access for the exact-commit CI gate and handles non-publishing
repository reads. Only the final publisher receives `NARTCTL_RELEASE_TOKEN`, a
fine-grained credential limited to this repository with Contents and Workflows
read/write access. No `gh` executable is used locally, on the physical machines,
or by the release script. Actions are pinned to reviewed commit SHAs.
`mise run release:build` and `mise run release:verify` are non-publishing local
gates; the explicit `workflow_dispatch` action is the only release trigger.

Repository-owned Node code shared by `install:m5` and `install:host` calls the
GitHub REST endpoint for the exact release tag. Closed Effect Schemas require the
requested `tag_name`, `immutable: true`, an exact asset name, expected size, and
a nonempty `digest` in `sha256:<hex>` form. The installer downloads that asset
over HTTPS, hashes the received bytes with Node's standard `crypto` module, and
rejects any mismatch before unpacking or copying. It then validates embedded
OS/architecture/version/commit/protocol metadata. There is no `latest` URL,
floating release channel, startup self-update, unverified `curl | sh`, parallel
checksum manifest, or separate provenance-verification system.

`install:host` runs only on M5. After verification it copies the exact Host,
Guest, and matching image-builder assets plus the named Host's reviewed
repository `host.yaml` to a bounded staging path on the manually configured
Host through `scp`, then invokes the narrow remote installation step through
`ssh`. The remote step verifies and fsyncs the files, loads and verifies the OCI
builder through the already configured Docker engine, validates the
configuration, activates the candidate release and configuration, restarts the
service, waits for a compatible handshake, and retains the prior release,
configuration, and builder identity for rollback. The M5 side verifies the
helper-reported configuration digest before reporting success. Neither Host
needs Node, GitHub CLI, a downloader, or a GitHub release token.

Public release downloads require no credential. If the repository is private,
only the M5 installer receives a fine-grained token with read-only Contents
access through M5's protected local configuration. It never receives a
release-write credential, and no GitHub token is copied to m2 or tower. Configure
the PAT for the `nartc` resource owner, select only the `nartctl` repository, set
Repository permissions → Contents to read-only, and leave every other optional
repository, organization, and account permission unset. GitHub's required
metadata read is implicit. Store only its `op://` reference in M5 configuration;
the installer resolves it at execution time and does not persist the literal in
its install manifest or logs. If the repository is public, configure no PAT.

GitHub Releases distribute nartctl-owned application and trusted image-builder
output, not bootable VM images or private runtime data. Environment platform
variants pin their upstream base-image sources and digests. Base disks, prepared
images, writable Sandbox disks, logs, and work artifacts remain Host-local;
Docker, Firecracker, vfkit, Tailscale, and 1Password remain explicit machine
prerequisites rather than repackaged services.

### M5 installed layout and agent entrypoint

`mise run install:m5 -- vX.Y.Z` requires an explicit immutable tag, verifies the
Controller archive like every other release asset, and installs it under:

```text
~/.local/share/nartctl/
  releases/vX.Y.Z/
    controller/
    cli/
    dashboard/
    nartctl-release.json
    install-manifest.json
  current -> releases/vX.Y.Z
~/.local/bin/nartctl
~/.local/bin/nartctl-controller
~/.config/nartctl/config.json
~/.config/nartctl/controller.json
```

The installer resolves the repository's exact mise-managed Node 24 executable
and writes its absolute path plus the versioned CLI and Controller entry files
into stable launchers. The launchers do not use `/usr/bin/env node`, pnpm global
linking, the nartctl source checkout, or the caller's active mise configuration.
The Controller launcher selects the installed reviewed Controller configuration
and exports the active release tag as its session version. This makes `nartctl`
behave identically from the nartctl repository, the Ocean root, and any Ocean
worktree. The installer checks that `~/.local/bin` is visible to the shell
environment which launches Pi and reports an actionable setup error if it is not.

This deliberately couples the installed Controller and CLI to that exact
mise-managed Node executable on Chau's M5. The install manifest records its path
and release tag. If `mise prune`, manual deletion, or toolchain cleanup removes
it, the generated launcher exits with the missing path and instructs the owner
to restore the nartctl checkout if needed, run `mise install`, and rerun
`mise run install:m5 -- <installed-tag>`. The launcher never falls back to an
ambient Node, and the release does not copy a second Node runtime into each
versioned directory.

Both config files are non-secret and Effect-Schema decoded. The CLI config's
baseline fields are the loopback Controller base URL plus optional default
Template and Host preferences; `NARTCTL_CONFIG` may select an alternate CLI
config for an isolated test or development Controller. The installer separately
validates the reviewed repository M5 Controller config, requires a regular source
file that is not group- or world-writable, and atomically copies it to the
owner-only installed path. Individual authentication values are not
configuration fields.

Installation writes a new release directory, smoke-tests `nartctl --version`,
writes both stable launchers and the reviewed Controller config, and atomically
switches `current`. Service installation/activation remains a separate explicit
operator step. Rollback switches `current` to the retained previous release and
restarts the Controller; Pi needs no reconfiguration.

The installer rejects archives without the exact embedded identity, unexpected
top-level entries, special filesystem nodes, links that resolve outside the
candidate release, a mismatched existing release directory, a non-Node-24
runtime, or a missing `~/.local/bin` PATH entry. It preserves a valid existing
non-secret CLI configuration, writes new files through same-directory atomic
renames, and never activates the Controller process itself.

The default Controller static mount serves a generated `nartctl-config.json`
whose Controller URL is relative. A separate static deployment copies only
`dist/dashboard`, supplies its own non-secret `nartctl-config.json`, and sets the
matching CSP; it does not require rebuilding the dashboard or copying Controller
code. The Controller remains behind its Tailscale Serve URL and must already
contain that exact dashboard origin in its allowlist before the split deployment
is usable.

The M5 Controller and CLI may use the Node runtime installed by mise. launchd
configuration must call the absolute generated `~/.local/bin/nartctl-controller`
launcher; it must not depend on an interactive shell's PATH or the source
checkout. Production installation and service activation are explicit operator
tasks and are not side effects of `mise install`.

## 12. Explicit non-choices

The baseline does not include:

- SolidStart, React, Next.js, or another frontend framework;
- Tailwind or a themed component suite;
- `@solidjs/router`, Redux, Zustand, or RxJS beside the selected TanStack/Solid
  state stack;
- Express, Fastify, Nest, tRPC, GraphQL, or a second Node server stack;
- OAuth/OIDC, a login/session framework, Controller cookies, a CSRF-token
  package, or a general frontend/CLI bearer token on top of Tailscale identity;
- an alternate direct-tailnet owner API, per-device application credentials, or
  read-only/RBAC roles beside the Serve/loopback admission model;
- autonomous LLM dispatch, LLM access to secret/protected inputs, a public
  Template marketplace/registry, or a dynamically loaded third-party Template
  plugin system;
- Prisma, Drizzle, Kysely, or a remote database;
- protobuf/gRPC before JSON proves inadequate;
- Nx, Turborepo, Bazel, Make, Just, Nix, asdf, or a devcontainer;
- Docker as the Controller, Host-agent, Guest-agent, Template Prepare executor,
  project workload runtime, or VM-runner substrate; Docker is a deliberate Host
  prerequisite only for the bounded, pinned base-disk construction boundary,
  and repository workloads may separately use containers inside a Guest;
- a package registry, container registry, S3 bucket, custom update server, or
  mutable `latest` download for nartctl Host/Guest/image-builder distribution
  beside immutable GitHub Releases;
- GitHub CLI as a required nartctl infrastructure dependency on M5, m2, or
  tower; nartctl release publication and verified installation use the REST API
  through repository-owned code, while owner-selected tools inside a Guest may
  include GitHub CLI or any other collaboration client they need;
- a parallel checksum manifest, custom build-provenance verifier, or VM-image
  publishing workflow beside GitHub's immutable-release metadata and asset
  digests;
- the general Effect/Node `nartctl` Controller CLI, Node, or pnpm on execution
  Hosts merely for diagnostics; those concerns belong to the released static Go
  `nartctl-host` binary;
- TypeScript 6 compatibility packages, Prettier,
  `prettier-plugin-organize-imports`, ESLint, typescript-eslint, or a standalone
  JavaScript lint stack beside Biome;
- Jest, Mocha, or Cypress beside the selected test stack;
- a package-versioning or npm-publication system for private workspace packages.

This is not a ban on evidence-driven change. Adding one of these later requires
a short decision note naming the concrete problem, the measured or observed
benefit, and what existing part of the stack it replaces.

## 13. Technology scaffold acceptance gate

This gate proves the repository contract, not finished nartctl behavior. The
architecture phases own release installation, Host diagnostics, Tailscale/CORS,
Template behavior, recovery, and M5-agent integration tests when those features
exist.

A fresh clone on M5 must demonstrate:

1. `mise install` completes from the repository root and a second run is a safe
   no-op.
2. `mise ls --current` reports the locked Node, pnpm, Go, and external tools;
   `pnpm exec tsc --version` reports TypeScript 7; and `pnpm exec biome --version`
   reports the lockfile-pinned Biome 2 release.
3. `pnpm install --frozen-lockfile` is clean after bootstrap and the dependency
   graph contains no TypeScript 6 compatibility package.
4. `.agents/skills/effect-ts/SKILL.md` exists, `.gitmodules` maps
   `.repos/effect` to `Effect-TS/effect`, and `git submodule status` reports the
   exact initialized gitlink commit without a modified/uninitialized prefix.
5. `mise run check` executes Biome, TypeScript typechecking, Vitest, Go checks,
   and the shared protocol fixtures without globally installed npm or Go tools.
6. Biome's GritQL policy fixture rejects module mocking, and an unhandled Solid
   request fails through MSW.
7. A minimal `mise run test:e2e` smoke test opens the dashboard in the
   mise-installed Chromium. Full origin and authorization behavior remains the
   architecture's Phase 6 gate.
8. `mise run build` produces Controller, CLI, dashboard, Host, and Guest outputs,
   and one TypeScript test plus one Go test consume the same protocol fixture.
9. Removing `node_modules`, the `.repos/effect` working tree, and the Playwright
   browser cache, then rerunning `mise install`, restores the working state
   without undocumented commands.

## 14. Decision sources

- [Effect skills](https://github.com/Effect-TS/skills) documents the project
  skill installer, Effect v4 beta package rule, aligned `@effect/*` versions,
  `@effect/vitest`, and the required `.repos/effect` checkout.
- [Effect OpenTelemetry package](https://github.com/Effect-TS/effect/tree/main/packages/opentelemetry)
  supplies the optional Controller integration, while the
  [OpenTelemetry Protocol](https://opentelemetry.io/docs/specs/otlp/) defines its
  vendor-neutral export boundary.
- [Git submodules](https://git-scm.com/docs/git-submodule) documents the parent
  repository gitlink and explicit init/update lifecycle used for the pinned
  Effect source checkout.
- [Node releases](https://nodejs.org/en/about/previous-releases) identifies Node
  24 (`Krypton`) as an LTS release line.
- [TypeScript 7 announcement](https://devblogs.microsoft.com/typescript/announcing-typescript-7-0/)
  documents the stable native compiler and LSP, the missing 7.0 programmatic
  API, the standard `typescript` package, and TypeScript 7's configuration
  changes.
- [Biome](https://github.com/biomejs/biome) documents its formatter and linter
  for JavaScript, TypeScript, TSX, JSON, and CSS without a TypeScript compiler
  API dependency.
- [Biome `organizeImports`](https://biomejs.dev/assist/actions/organize-imports/)
  documents its import assist, and [Biome linter plugins](https://biomejs.dev/linter/plugins/)
  documents checked-in structural GritQL policies.
- [Biome language support](https://biomejs.dev/internals/language-support/)
  documents the supported source formats and the current lack of Markdown,
  YAML, and TOML formatting.
- [pnpm workspace settings](https://pnpm.io/settings) documents catalogs and
  the repository-owned settings in `pnpm-workspace.yaml`; its dependency
  resolution settings define the one-day release-age value in minutes.
- [TanStack Router for Solid](https://tanstack.com/router/latest/docs/framework/solid/guide/creating-a-router)
  documents the type-safe Solid router used by the dashboard.
- [TanStack Query for Solid](https://tanstack.com/query/latest/docs/framework/solid/overview)
  documents the server-state and mutation layer.
- [TanStack Form for Solid](https://tanstack.com/form/latest/docs/framework/solid/quick-start),
  [TanStack Table for Solid](https://tanstack.com/table/latest/docs/framework/solid/solid-table),
  [TanStack Virtual for Solid](https://tanstack.com/virtual/v3/docs/framework/solid/solid-virtual),
  [TanStack Store for Solid](https://tanstack.com/store/v0/docs/installation),
  and [TanStack Pacer for Solid](https://tanstack.com/pacer/latest/docs/framework/solid/adapter)
  document the first-party Solid adapters selected for the dashboard.
- [Kobalte](https://kobalte.dev/docs/core/overview/introduction/) documents its
  accessible, composable, unstyled Solid primitives.
- [Mock Service Worker](https://mswjs.io/) documents network-level request
  interception reusable with Vitest without replacing the application request
  client.
- [Tailscale Serve](https://tailscale.com/docs/features/tailscale-serve)
  documents verified identity headers, spoofed-header removal, private HTTPS,
  and the localhost-backend recommendation; [Tailscale identity](https://tailscale.com/docs/concepts/tailscale-identity),
  [LocalAPI `WhoIs`](https://pkg.go.dev/tailscale.com/client/local#Client.WhoIs),
  and [Tailscale grants](https://tailscale.com/docs/features/access-control/grants)
  define the Host-session identity and network policy boundaries.
- [GitHub immutable releases](https://docs.github.com/en/code-security/concepts/supply-chain-security/immutable-releases)
  defines the immutable tag/asset requirement used by installs.
- [GitHub release asset API](https://docs.github.com/en/rest/releases/assets)
  defines asset names, sizes, `sha256:` digests, public download behavior, and
  private-repository Contents-read permission.
- [Go release history](https://go.dev/doc/devel/release) identifies Go 1.26 as
  the current stable line at this decision date.
- [`modernc.org/sqlite`](https://pkg.go.dev/modernc.org/sqlite) documents its
  `database/sql` driver as a CGO-free port of SQLite.
- [`golang.org/x/crypto/ssh/agent`](https://pkg.go.dev/golang.org/x/crypto/ssh/agent)
  supplies the Host-side SSH-agent protocol and signer implementation used by
  the bounded Guest relay.
- [mise hooks](https://mise.jdx.dev/hooks.html) documents the `postinstall` hook,
  its availability without shell activation, and its execution on no-op
  installs.
- [mise configuration](https://mise.jdx.dev/configuration.html) documents the
  hard `min_version` guard used by the repository.
- [mise lockfile setting](https://mise.jdx.dev/configuration/settings.html)
  documents committing exact resolutions for loose tool version lines.
