# Nartctl — personal sandbox-agent orchestrator

- **Status:** canonical architecture and implementation specification
- **Revision:** personal-project adversarial review
- **Date:** 2026-08-04
- **Audience:** Chau, implementation agents, and future Chau
- **Product and CLI name:** `nartctl`

The normative implementation stack, repository layout, and local bootstrap
contract are specified separately in [`NARTCTL_TECH_STACK.md`](./NARTCTL_TECH_STACK.md).

> **Normative scope guardrail — read this before reviewing, planning, or
> implementing nartctl.** Nartctl is Chau's personal, self-hosted tool for his
> own coding workflow. It is not a startup, commercial product, hosted service,
> SaaS, or prospective multi-tenant platform. Chau is not building it to make
> money. Do not introduce architecture for hypothetical customers, tenants,
> enterprise administrators, public users, SLAs, or growth unless Chau explicitly
> changes this scope.

## 0. Personal-project scope and review rules

This section governs every other design choice in this document.

### One owner, one personal installation

The primary installation belongs to one owner operating their own M5 Controller,
physical Hosts, tailnet, domain, credentials, repositories, and VM guests. The
owner may accept manual setup, SSH administration, local files, SQLite, downtime,
and wipe/rebuild recovery when those are the simplest honest choices.

Source sharing does not create a shared service. Anyone else who uses nartctl
runs and administers an independent installation. Public onboarding and a
nartc-hosted control plane are out of scope.

### Future-agent and reviewer instruction

Any agent or human proposing a change must justify it against at least one of:

1. Chau's stated personal workflow;
2. correctness and recovery on his own machines;
3. containment of authorized-but-untrusted autonomous workloads inside VMs;
4. a concrete problem observed during implementation or personal operation.

Do not justify complexity with hypothetical customers, organizational scale,
multi-tenancy, generic enterprise best practices, public abuse, compliance,
billing, fleet administration, or an imagined future SaaS. “Someone might want
this someday” is not sufficient. If the project scope ever changes, record that
as an explicit owner decision and write a separate architecture revision rather
than silently bending this personal design toward a product business.

### Trust boundary, without SaaS drift

Nartctl trusts the owner, M5 Controller machine, deliberately enrolled physical
Hosts, nartctl infrastructure processes, Tailscale, 1Password/age, and other
software the owner intentionally installs into that infrastructure.

Guest workloads are different. Repository code, dependency/install scripts,
harnesses, tools, and autonomous coding agents inside a VM are authorized but
untrusted and may act arbitrarily without repeated approval prompts. Nartctl uses
VM, resource, filesystem, identity, and network boundaries to contain them. This
is protection of one person's trusted machines and home network from disposable
autonomous guests; it is not hostile-customer or tenant isolation.

A compromised trusted Controller or Host is outside the continued-operation
threat model. The personal incident response is to stop work, revoke or rotate
affected credentials where necessary, wipe/rebuild the affected machine, and
re-enroll it. Nartctl is not required to remain trustworthy while malicious
software already controls its trusted infrastructure.

### Complexity filter

Prefer the smallest design that works reliably for this owner:

- manual Host preparation and SSH repair are acceptable;
- m2 and tower are deliberately owner-configured machines, not an automatically
  provisioned fleet: Host-local SSH identities, Tailscale, 1Password access,
  VMM dependencies, networking, storage, and service setup may be installed and
  repaired manually;
- nartctl validates those prerequisites, advertises honest capability/readiness,
  and refuses unsafe work; it does not need to distribute every credential,
  install every dependency, or converge arbitrary machines into one image;
- one Controller and small Host-local databases are acceptable;
- ordinary filesystems are acceptable durable storage;
- temporary unavailability and owner-operated recovery are acceptable;
- setup optimized only for Chau's machines is acceptable;
- additional authentication, cloud services, policy engines, distributed
  systems, or administrative layers require a concrete in-scope need.

## 1. Purpose

Nartctl turns Chau's `m2` and `tower` into execution machines for autonomous
coding work. Chau plans work on an M5 Mac, dispatches WorkOrders to either Host,
and receives tool output, artifacts, logs, terminal access, and private preview
URLs from an isolated Linux VM. Repository review and publication remain the
responsibility of Chau's existing coding tools.

This is a personal tool:

- there is one trusted operator;
- every physical machine is deliberately configured and enrolled by its owner;
- there is no tenant model, public signup, billing, customer RBAC, or hosted
  service obligation;
- temporary unavailability is acceptable; this work does not justify generators,
  high availability, or a distributed control plane.

The desired workflow is:

```text
M5 context, plan, ticket, or quick instruction
    -> WorkOrder
    -> selected Host
    -> Ocean Template and runtime inputs
    -> isolated Linux VM
    -> autonomous agent harness
    -> tool results, artifacts, logs, previews, and terminal
```

The architecture reuses the strongest ideas proven by Altan's reference project:

```text
Controller desired state
    -> outbound Host session
    -> Host-managed VM
    -> Guest agent
    -> project workload and coding harness
```

Altan's source is a research reference, not the new project's source tree. Reuse
code only with permission and a compatible license. Reuse concepts, operational
lessons, and behaviors to test regardless.

## 2. Resolved decisions

These are settled unless implementation evidence forces a change:

1. The M5 Mac is the Controller, CLI, planning machine, preview gateway, and
   terminal gateway. It serves the dashboard by default, but the static
   dashboard may instead be served from a separately configured private origin.
   Chau wants the dashboard build and deployment to remain independently
   movable rather than making the Controller's static mount an architectural
   dependency. M5 is not an initial VM execution Host.
2. The M2 Mac is a real ARM64 execution Host using vfkit and Apple's
   Virtualization.framework. It is not categorically limited to light or
   secretless work.
3. The Fedora machine, `tower`, is a Firecracker/KVM Host and initially runs at
   most two or three active VMs, according to measured capacity.
4. Firecracker is the first proven Linux runner. A fake runner exists only as a
   deterministic test seam; it is not a product milestone or substitute for a
   real VM tracer bullet.
5. vfkit is the macOS runner.
6. Effect TypeScript owns the Controller API, CLI, domain workflows,
   scheduling, streams, and Solid dashboard integration.
7. Go owns the Host agent and Guest agent because those components supervise
   native processes, VMMs, networking, disks, boot identity, and PID 1 behavior
   and benefit from small static binaries. Swift is limited to a narrow VZ bridge
   if vfkit lacks a required lifecycle operation.
8. Environments and Templates are separate immutable revisions. An Environment
   defines a reusable VM base and platform variants; an owner-authored Template
   selects an Environment and adds repository-specific preparation, runtime
   inputs, workload, readiness, previews, harness, and retention. Ocean is the
   first and primary Template, not the only possible one; Chau may add Templates
   for repositories such as `angular-threejs/angular-three` and `nartc/mapper`.
9. The selected Host receives every source declared by the chosen Template,
   resolves `op://` references through the shared Host runtime-input resolver,
   and delivers final literal values/files to the VM. Ocean uses this mechanism
   for committed `env.base` plus the owner's local `env.override`. The VM does
   not install or authenticate 1Password.
10. Raw secret delivery to an authorized-but-untrusted autonomous Guest is an
    explicit personal-system tradeoff. The disposable VM contains local damage,
    but a guest can exfiltrate a delivered secret or use its external capability.
    Redaction is best effort, no non-exfiltration promise is made, and the
    sensitive VM disk is destroyed after its retention period.
11. Secret bindings are mappings, not a per-Template authorization system.
    There is no `allowedTemplates` matrix. Missing Host software or credentials
    surface as operator-actionable readiness errors.
12. The M5 need not be always on. Work accepted by a Host is self-contained and
    continues while the Controller sleeps or restarts. Controller-only queued
    work, dashboard API/data access, previews, terminal relays, and follow-up
    input wait; a separately hosted static dashboard shell may still load.
13. No cloud bridge is required for v1. A cloud queue does not keep powered-off
    Hosts computing and is unnecessary when the owner does not dispatch while
    the M5 is unavailable.
14. Tailscale is the private network for physical machines. Guests do not join
    the tailnet.
15. Preview URLs are private and Controller-mediated. A canonical URL such as
    `https://p4204-<sandbox>.sb.nartc.me` maps to that VM's
    `127.0.0.1:4204`, allowing many VMs to use the same guest port.
16. VM disks, logs, and artifacts are ordinary Host filesystem data. Metadata
    uses small local databases. Retention is TTL-based and manually pruneable;
    no object-storage platform is required.
17. Unexpected power loss recovers through durable state, Host boot IDs, disk
    cold boot, readiness checks, and harness-session recovery. Memory snapshots
    are an optimization for deliberate park, not the recovery baseline.
18. Host sessions use the identity already supplied by Tailscale. Enrollment
    binds an immutable nartctl Host ID to the connecting Tailscale stable
    node/device ID; every reconnect verifies that binding. The Host connects only
    to the pinned M5 Controller stable node/device ID. Nartctl does not add a
    fleet PKI for two personal Hosts.
19. Every Controller process has a fresh boot/incarnation ID. Desired-state
    revisions are scoped to that ID, and a changed incarnation forces a complete
    Host inventory exchange before destructive reconciliation. This makes normal
    restart and restore-from-backup use the same safe path.
20. Prepared images are private Host artifacts which may contain private source
    and caches. Prepare credentials use Host-mediated injection—SSH-agent relay
    for Git and proxy headers for applicable HTTPS registries—wherever possible,
    and an image is published only after explicit hygiene and compatibility
    checks.
21. V1 uses each machine's existing system Tailscale identity plus LocalAPI
    `WhoIs`; it does not create additional embedded `tsnet` nodes. Exactly one
    Controller may own a Controller data directory at a time, enforced by an
    OS-held process-lifetime lock.
22. Tailscale authenticates dashboard and CLI requests to the Controller. The
    application has no login, general API bearer token, session cookie, or CSRF
    token. The default Controller API listens on loopback behind Tailscale Serve,
    verifies Serve's owner identity, and relies on Tailscale grants to limit
    reachability. Exact browser origins and JSON-only mutations remain required
    browser defenses, not a second authentication system.
23. Sandbox readiness is Host-local and works while M5 sleeps. Real browser
    preview verification through M5 is a separate Template qualification or
    on-demand check and does not own the Sandbox lifecycle.
24. Every writable Sandbox disk is a standalone full copy or independent
    filesystem reflink. V1 does not use backing-image chains, so pruning a
    prepared image cannot invalidate a retained Sandbox.
25. V1 creates exactly one AgentRun per WorkOrder. The AgentRun owns ordered
    placement attempts, and each attempt owns one or more execution epochs. The
    Controller mints the initial epoch for a new attempt; a Host that already
    accepted it may mint only a successor recovery epoch for that same attempt
    and Sandbox while the Controller is unavailable.
26. Guest-produced artifacts, logs, transcripts, previews, and terminal bytes are
    untrusted output. They never execute on any trusted dashboard origin: active
    artifacts are download-first or sandboxed on an isolated origin, ordinary
    logs render as escaped text/safe ANSI, and the browser terminal runs on its
    own capability-authenticated origin with unsafe browser-affecting terminal
    controls disabled.
27. Immutable GitHub Releases distribute nartctl-owned Controller, CLI, Host,
    Guest, and platform-specific image-builder outputs. An owner-run M5
    installer selects an exact tag and platform asset through GitHub's REST API,
    requires immutable release metadata, verifies the API-published SHA-256
    asset digest, then installs locally or stages Host/Guest binaries and the
    matching OCI image-builder archive over the existing SSH administration
    path with atomic replacement and rollback. No machine installs GitHub CLI,
    and Hosts never self-install a mutable `latest` asset. The image-builder is
    trusted nartctl tooling; bootable base images, prepared images, and writable
    Sandbox disks remain Host-local and are never uploaded as nartctl releases.
28. M5 installs one versioned `nartctl` CLI entrypoint in the owner's normal
    executable path. Local agents such as Pi invoke that command from an Ocean
    checkout and communicate with the loopback Controller without importing the
    nartctl repository, inheriting Ocean's Node version, or receiving an API
    token. Agent-safe JSON/stdin contracts are the integration boundary.
29. Execution Hosts do not install the general `nartctl` Controller CLI or a
    Node runtime for it. The released Go `nartctl-host` binary exposes a small
    read-only local diagnostic surface—version, status, doctor, and inventory—
    which remains useful while M5 is unavailable and cannot submit work or
    mutate Controller desired state.
30. LLM-assisted placement is an owner convenience, not an authority boundary.
    The Controller first computes the deterministic eligible Host/Template set;
    the configured LLM receives the instruction plus sanitized capability
    metadata and may rank or explain only that set. It receives no secret values,
    cannot resolve inputs or contact Hosts, and cannot submit without the owner's
    review and confirmation.
31. The Controller may export redacted logs, spans, and metrics through OTLP when
    configured. Chau explicitly wants this optional path for personal debugging
    and observability experimentation across Controller/Host workflows. Export
    is best-effort and never participates in scheduling, lifecycle, recovery, or
    correctness; Controller/Host state and retained local logs remain
    authoritative when the collector is absent or unavailable.
32. Repository Git transport remains SSH. Nartctl preserves SSH remote URLs and
    never rewrites them to token-bearing HTTPS. A Template declares approved Git
    hosts, pinned `known_hosts` data, and the phases that require Git. Each
    physical Host supplies its own deliberately configured GitHub SSH identity:
    m2 uses m2's key and tower uses tower's key. The identity is a Host
    capability, not a Template secret binding or WorkOrder input. Placement and
    launch require that identity to be usable, and the Host exposes only that
    identity through a relay bound to the current Sandbox/epoch or Prepare
    attempt. The private key never enters Controller data, an age-wrapped
    envelope, a prepared image, or a Guest. The Guest can nevertheless exercise
    all repository authority granted to the Host key while its relay exists.
    Disposable Prepare builders use an ephemeral relay backed by the same
    selected Host identity and never publish the key or socket into the image.
33. Docker is the shared, architecture-native base-disk construction boundary,
    not the VM runner or workload boundary. Tower uses a rootless Docker engine
    and m2 uses Docker Desktop. A Host loads the exact nartctl image-builder OCI
    asset from the installed release, materializes the Environment's exact
    platform OCI digest, and runs the builder without networking to inject the
    matching Guest and create, check, and manifest an ext4 disk. Tower builds
    AMD64/Firecracker inputs and m2 builds ARM64/vfkit inputs; neither Host
    performs cross-architecture conversion. Template Prepare and all project
    scripts still execute inside disposable VMs rather than Docker or the
    physical Host.
34. V1 repository, toolchain, workload, and coding-harness processes run as root
    inside their disposable Linux Guest. `/workspace` and the Sandbox disk are
    fully writable, package installation and ordinary development tools require
    no guest sudo ceremony, and damage remains bounded by the VM, resource,
    network, credential, and retention contracts. Guest root conveys no
    physical-Host privilege and receives no Docker Host socket.
35. Nartctl is execution infrastructure, not a GitOps or GitHub-collaboration
    client. It may materialize the exact submitted repository state as an
    isolated Sandbox checkout, but it does not manage Chau's local worktrees,
    commits, branches, pushes, pull requests, or reviews; define repository
    publication policies; or hold a GitHub collaboration credential. Pi,
    Plannotator, Polygraph, Git, GitHub's UI, and other owner-selected tools keep
    those responsibilities. Nartctl gives those tools a writable disposable VM,
    terminal/command transport, bounded Host SSH-agent relay, artifacts,
    lifecycle, and private Controller Preview URL without interpreting or
    taking ownership of their Git workflow.

## 3. Goals and non-goals

### Goals

- Submit contextual work from Pi or another harness on M5.
- Submit quick work from the dashboard without a context-gathering session.
- Let an LLM turn a quick instruction into explained Host/Template suggestions
  without giving it secrets or final placement authority.
- Select m2 or tower explicitly, or use deterministic placement from measured
  compatibility, readiness, and capacity.
- Run permissive/autonomous Pi, Claude Code, Codex, or future harnesses inside a
  disposable VM.
- Reuse immutable Environment revisions and owner-authored Template revisions
  across Chau's repositories without building a public plugin ecosystem.
- Create Template revisions and duplicate Templates from the dashboard while
  preserving the exact revision used by historical work.
- Transfer a clean commit, local patch, git bundle, selected files, and explicit
  private inputs from M5.
- Preserve SSH Git remotes and support clone/fetch/push from Guests without
  copying private-key bytes into them.
- Stream structured progress and terminal output.
- Attach with normal SSH, `nartctl`, Herdr, or a browser terminal.
- Open private previews from M5 or iPhone over Tailscale.
- Continue already accepted work while M5 is offline.
- Recover queued and active work after service restart, host reboot, or power
  loss.
- Keep operational cost near zero; a domain, Cloudflare DNS, or a small optional
  service may fit a USD 10–20 monthly ceiling, but none is required for v1.

### Non-goals

- A commercial product, SaaS, multi-tenancy, hostile-customer isolation, public
  administration, billing, organization RBAC, or self-service Host enrollment.
- A shared nartc-operated Controller for anyone else.
- Frictionless installation, generic remote machine provisioning, or support for
  arbitrary strangers' infrastructure.
- Zero-trust security between the owner's trusted Controller and physical Hosts,
  or continued safe operation after those trusted machines are compromised.
- An always-on cloud Controller, active-active Controller, distributed consensus,
  or live migration.
- Guaranteed uninterrupted execution during a power outage.
- Cross-architecture emulation as ordinary scheduling.
- Portable writable VM disks or memory snapshots between runner profiles.
- Direct guest access to the LAN or tailnet.
- A general arbitrary-command API for physical Hosts.
- Autonomous LLM dispatch without deterministic eligibility filtering and owner
  confirmation, or a public/community Template marketplace.
- A second owner-facing direct-tailnet API listener beside the Serve/loopback
  paths.
- Reimplementing a repository's dotenv, Compose, Nx, Gradle, or application
  configuration semantics in nartctl core.
- Guaranteeing that a secret-bearing autonomous agent cannot leak its secret.

## 4. Terminology and domain model

### Controller

The Effect TypeScript service on M5. It is the durable source of desired state
and the only API used by the dashboard and `nartctl`.

### Host

A deliberately enrolled physical machine running the Go Host agent. Initial
Hosts are `m2` and `tower`.

### Guest

An isolated Linux VM managed by a Host. The Go Guest agent runs as PID 1 or the
first supervised service and launches repository and harness processes.

### Environment

An immutable reusable VM-base revision: pinned base-image sources and digests,
platform/architecture variants, operating-system packages, shared toolchains,
Guest/platform revision, and base preparation. This is not a dotenv file or a
bag of runtime environment variables.

Runtime input resolution is a separate generic Host capability shared by every
Template. It snapshots declared protected local inputs, resolves declared
`op://` references before Host acceptance, and supplies literal destinations to
the Guest. An Environment may provide common tools needed by that process, but
does not own a repository's variable names or dotenv semantics.

### Template

An immutable owner-authored repository/workload revision that selects an
Environment revision and adds repository preparation, runtime-input declarations
and materialization, readiness, workload, ports, harness, and retention defaults.
Ocean is the initial primary Template; other personal repository Templates use
the same model without joining a marketplace or public catalog.

The Template describes requirements. It does not silently install missing
physical Host dependencies. If a Host lacks KVM, vfkit, a required helper, 1Password
access, disk space, or another declared capability, it reports a clear error for
the owner to fix locally or over SSH.

Qualification results are mutable Controller records keyed by immutable
Template revision and platform variant. Host-local readiness qualification and
browser-preview qualification are reported separately; changing a result does
not mutate the Template revision.

### WorkOrder

The durable user request. It includes:

- immutable WorkOrder ID and creation time;
- instruction and optional ticket/plan context;
- repository SSH URL and immutable base commit;
- optional patch, git bundle, and explicitly selected files;
- Template revision and platform constraints;
- Host preference or automatic placement request;
- non-secret runtime overrides;
- secret/input bindings or explicitly supplied protected input files;
- harness and autonomy profile;
- requested preview ports;
- result, retention, and recovery policies.

A YAML file is only one serialization of a WorkOrder request. It is not required
to be static and is not the system's configuration source of truth:

```sh
nartctl work submit work.yaml
nartctl work submit --from-stdin
nartctl work submit --template ocean --host tower --instruction '...'
```

Pi and other harnesses call the same CLI or API and can construct a WorkOrder
dynamically from gathered context.

The default recovery policy is `continue-existing`: after a confirmed Host
reboot, recover the existing disk and ask the harness to reconcile before it
continues. A Template or WorkOrder that intentionally performs unusually risky
external side effects may select `pause-for-review` instead.

### Sandbox

The durable VM workspace created from one prepared Template image. Its writable
disk is Host-local and may outlive an individual AgentRun until retained work is
pruned or destroyed.

### AgentRun, attempt, and execution epoch

An AgentRun is the singleton logical execution container for one WorkOrder. V1
creates exactly one AgentRun per WorkOrder; it aggregates the outcome and owns
the ordered history of placement attempts. Infrastructure recovery adds an epoch
to the current attempt; a fresh retry adds another attempt to that AgentRun. An
intentional rerun after the WorkOrder is terminal creates a new WorkOrder rather
than a second AgentRun.

Each placement attempt has:

- an immutable attempt ID;
- one selected Host and Sandbox;
- start/end times and outcome;
- one or more execution epochs.

An execution epoch is one continuous interval in which one automated harness is
allowed to own the Sandbox. Each epoch has an immutable random epoch ID, its own
fresh fencing token, active harness session reference, start/end times, and
outcome. A confirmed Host reboot or process recovery closes the previous epoch
as `interrupted` and creates a new epoch and token on the same attempt. A fresh
retry on another Sandbox creates a new attempt with its own initial epoch and
token.

The Controller mints and persists the initial epoch/token for every new attempt,
including a fresh or abandon-retry placement. A Host has one narrow delegated
authority: after it has durably accepted an attempt with
`continue-existing` recovery, it may mint a random successor epoch/token for the
same attempt, Host, Sandbox, and disk after a confirmed local boot/process loss,
even while M5 is unavailable. The Host persists the new epoch, parent epoch,
Host boot ID, and token before launching the harness; it never creates a new
placement attempt offline. At resync the Controller adopts that recovery epoch
if the attempt is still current, or directs the Host to fence it if the attempt
was superseded.

Only one automated execution epoch may write a Sandbox at a time. This rule
prevents Controller retries or recovery from creating two automated writers; it
does not ban the trusted owner from SSHing into their own workspace.

WorkOrder, Sandbox, AgentRun, attempt, execution-epoch, event, idempotency, and
fencing IDs are random collision-resistant identifiers, not counters whose
values can be reused after a Controller database restore.

### State ownership

The entities have separate, non-overlapping state responsibilities:

- **WorkOrder phase:** `queued | accepted | active | succeeded | failed |
  canceled`;
- **WorkOrder status projection:** the phase above plus `blocked` while an
  unresolved blocking condition on the WorkOrder or its required
  Host/Sandbox/attempt/epoch relationship prevents progress;
- **AgentRun outcome projection:** aggregate pending/running/terminal outcome
  derived from its ordered attempts and epochs, not a competing mutable
  lifecycle;
- **Sandbox desired state:** `running | parked | destroyed`;
- **Sandbox observed lifecycle:** infrastructure progress from queued through
  ready, recovery, park, failure, or destruction;
- **attempt state:** `pending | running | succeeded | failed | fenced`;
- **execution-epoch state:** `pending | running | succeeded | failed |
  interrupted | fenced`;
- **condition:** an operator-actionable fact such as `waiting-for-host`,
  `needs-secret-unlock`, `needs-ssh-unlock`, `needs-owner-approval`,
  `needs-guest-upgrade`, `needs-agent-resume`, `needs-attention`,
  `preview-verification-failed`, `host-disk-critical`, `recovery-failed`,
  `lost`, or `unrecognized-after-controller-restore`,
  attached to the exact Host, WorkOrder, Sandbox, attempt, or execution epoch
  that owns the problem.

Recovery is a projection of these records, not another competing state machine.
Conditions carry reason, evidence, blocking/attention classification, first/last
observation time, and resolution; they do not silently overwrite an entity's
lifecycle. `WorkOrder.blocked` is a derived projection: it is present exactly
while one of those related required conditions is unresolved. It is not
independently mutated beside those conditions.

### Artifact

A normal file or directory produced by work: patch, logs, screenshot, video,
test report, coverage, build output, or diagnostic bundle. Artifact metadata is
indexed; bytes remain on the Host filesystem until fetched, expired, or pruned.

## 5. Topology

```text
iPhone
   |
   | Tailscale: dashboard, previews, browser terminal
   v
M5 Mac
   - Pi and planning context
   - nartctl CLI
   - Effect Controller and SQLite
   - Solid dashboard (default hosting; may be a separate private origin)
   - Host-session broker
   - preview/SSH/terminal gateway
   - optional LLM placement advisor
   |
   | authenticated outbound Host sessions over the tailnet
   |
   +-------------------------------+
   |                               |
   v                               v
m2 Mac                           tower Fedora/Linux
   - Go Host agent                 - Go Host agent
   - vfkit / VZ                    - Firecracker / KVM
   - ARM64 Linux VMs               - native Linux VMs
   - Host 1Password setup          - Host 1Password setup
   - Host artifact storage         - Host artifact storage
   |                               |
   v                               v
Guest agent -> workload -> autonomous harness
```

Only M5, m2, tower, and the owner's other physical devices join Tailscale.
Guests receive private Host-only networking and cannot accept connections from
the LAN or tailnet. Hosts initiate Controller connections so neither Host needs
an inbound public port.

MagicDNS and ordinary SSH configuration should make these names work:

```sh
ssh m5
ssh m2
ssh tower
```

From iPhone, the owner may use the dashboard directly or use any tailnet-capable
SSH client to connect to `m5` and operate Pi or `nartctl` there.

## 6. Component responsibilities

### Effect Controller on M5

The Controller owns:

- Host enrollment, identity, heartbeats, boot IDs, availability, and capacity;
- Environment and immutable Template revisions plus their platform variants;
- WorkOrders, Sandboxes, AgentRuns, attempts, execution epochs, fencing tokens,
  and desired state;
- placement and admission;
- Host event cursors and replay;
- protected input metadata and delivery decisions;
- dashboard and CLI APIs;
- preview, terminal, and SSH dial-back brokering;
- result ingestion and recovery classification;
- LLM-assisted Host/Template suggestions over the deterministic eligible set.

“Owns execution epochs” means the Controller is their global source of desired
state and mints epochs for new attempts. It also adopts or fences the narrowly
authorized Host-minted recovery epochs defined in Section 4; this is not general
Host authority to create WorkOrders, attempts, or placement decisions.

Durable records are committed before commands are sent. Repeated commands carry
the same idempotency key, Controller incarnation ID, and desired-state revision.
Effect fibers, streams, queues, schedules, retries, and Scopes implement the
runtime; SQLite remains the durable boundary.

Before opening SQLite or serving APIs, the Controller acquires an OS-held
exclusive lock in its data directory and keeps it for the process lifetime. A
second Controller pointed at the same data directory exits with a clear owner
PID/start-time diagnostic. launchd is the normal process supervisor, but this
lock is the correctness boundary for accidental debug or duplicate processes;
SQLite transaction serialization is not a singleton mechanism. A deliberately
separate development Controller must use a different data directory and ports.

The Controller should hold a macOS sleep-prevention assertion while it has local
preparation, an acceptance/dispatch exchange currently in flight or actionable
against a connected Host, running interactive relays, or other work that actually
requires M5. Work merely waiting for an offline Host or for operator input does
not keep M5 awake forever. This is convenience, not high availability. The owner
may still sleep or power off M5 deliberately.

### Go Host agent

Each Host agent:

- starts automatically with launchd or systemd;
- reports stable Host identity, boot ID, runner profile, architecture, CPU,
  memory, disk, configured concurrency, and dependency readiness;
- maintains an authenticated outbound Controller session;
- durably accepts complete WorkOrder execution envelopes;
- reconciles desired and observed state idempotently;
- owns VMM processes, PID identity, disks, images, snapshots, TAP/network
  helpers, and local artifacts;
- resolves or verifies the availability of declared 1Password references and
  protected environment input before acknowledging WorkOrder acceptance;
- bridges typed Guest commands and bounded data streams;
- journals events while the Controller is unavailable and replays them from the
  last acknowledged sequence;
- persists and mints only authorized successor recovery epochs for its already
  accepted attempts while the Controller is unavailable;
- enforces hard local capacity even if Controller information is stale;
- exposes read-only local `version`, `status`, `doctor`, and `inventory`
  commands from the same Go binary for SSH diagnostics without M5.
- verifies the configured Host-local Git SSH identity and exposes only that
  identity through bounded agent-protocol relays scoped to an authorized
  Sandbox/epoch or Prepare attempt;

The Host is trusted infrastructure, but not a remote project shell. It may run
reviewed nartctl infrastructure helpers. Repository-provided Prepare, setup,
workload, test, and harness scripts execute inside VMs.

### Host enrollment, authentication, and revocation

V1 uses each physical machine's existing system Tailscale node, not an embedded
`tsnet` node. The Controller Host-session endpoint binds directly to M5's
tailnet address, and both peers query their local Tailscale LocalAPI `WhoIs` for
the remote address. This preserves the already configured `m5`, `m2`, and
`tower` device identities without creating a second in-process tailnet identity
or state directory. Enrollment is an owner-run setup action: the owner records
the Host's exact stable node/device ID on M5 and records M5's exact stable
node/device ID in that Host's local configuration:

```text
immutable nartctl Host ID -> Tailscale stable node/device ID
Host configuration -> pinned M5 Controller Tailscale stable node/device ID
```

The friendly names `m2` and `tower` are mutable display and SSH names, not
credentials. Every outbound session is accepted only when Tailscale LocalAPI
identity matches the enrolled binding. The Controller also restricts the Host
port to the owner's Host tag/grant, and the Host refuses a Controller endpoint
whose Tailscale identity does not match the enrollment record. Application-level
mTLS is not part of the personal-system baseline.

There is no enrollment-token service or self-service join flow. `nartctl host
enroll` writes the reviewed binding; ordinary SSH/local setup writes the Host
configuration. This is sufficient for two machines the owner already controls.

System-node `WhoIs` intentionally authenticates the trusted physical M5 node,
not an individual Controller process. The data-directory lock prevents accidental
duplicate owners of one data directory. Process-level defense against malicious
software already running on M5 is outside this personal trust model; suspected M5
compromise triggers stop/revoke/wipe/rebuild rather than continued operation.
A pinned application key, persistent enrollment credential, or mTLS is considered
only if the owner explicitly changes that trust boundary.

`nartctl host unenroll <host>` immediately removes the Controller binding and
rejects later sessions. If a physical Host is lost or stolen, the operator also
removes the Tailscale device and revokes any Host-local 1Password service token.
Cordon only affects scheduling; it is not identity revocation. Retained disks and
previously delivered secrets on a stolen Host are considered exposed. Normal
FileVault/LUKS full-disk encryption is the powered-off theft control.

### Dashboard and CLI request authentication

The dashboard and CLI use a deliberately sessionless personal-control-plane
model. Tailscale authenticates the network requester; nartctl does not layer a
login screen, session store, cookie, CSRF token, or general API key on top.

The default user-facing HTTP path is:

```text
dashboard or nartctl CLI
    -> private Controller Tailscale Serve HTTPS URL
    -> Tailscale grant
    -> verified Tailscale-User-Login header
    -> Controller on loopback
```

Tailscale Serve strips incoming copies of its identity headers before adding
verified values. The Controller trusts those headers only on the dedicated
loopback listener reached through Serve and requires an exact configured owner
login; mere membership in or sharing into the tailnet is insufficient. Tailscale
grants restrict the Controller service to the owner's permitted users/devices and
port. The Controller rejects a missing or different verified login.

The direct Host-session listener is separate and continues to authenticate
enrolled stable node/device IDs as described above. It is not a user API. A
local CLI uses the Controller's loopback socket; a CLI on another owner device
uses the Serve URL. Trusted local M5 processes are already inside this
architecture's trust boundary.

There is intentionally no encrypted “public frontend token.” Anything shipped
to a static frontend is copyable and therefore acts only as a bearer secret;
encrypting it does not prove which user or device sent it. Non-tailnet automation
clients are out of scope; no credential belongs in the dashboard build or
runtime configuration.

### Go Guest agent

The Guest agent:

- authenticates to the Host through a backend-neutral transport;
- reports Guest protocol version, agent version, boot ID, prepared-image
  revision, and configured revision before accepting lifecycle commands;
- establishes hostname, networking, time, mounts, and minimum boot state;
- receives typed configuration and lifecycle commands;
- writes protected input files at declared guest paths;
- runs Init once for a matching Template revision and records an Init marker;
- starts Workload on every cold boot or resume;
- starts, observes, interrupts, resumes, and stops harness sessions;
- emits structured progress and bounded log streams;
- syncs filesystems before deliberate park or shutdown;
- exposes approved guest TCP streams to the Host.
- exposes `/run/nartctl/ssh-agent.sock` to repository/harness processes and
  relays its bounded agent-protocol stream to the Host without writing the
  private key into the Guest.

Guest commands cannot select arbitrary Host paths, another Sandbox, or a
tailnet destination.

The Host declares a supported Guest protocol window. An incompatible retained
disk enters `needs-guest-upgrade` before project or harness scripts run. V1 may
offer fresh retry or an explicit maintenance migration; it does not require
injecting a new Guest binary at every boot. Fresh prepared images include the
current Guest binary in their platform compatibility revision.

### Solid dashboard

The dashboard calls Controller APIs only. It is responsive for M5 and iPhone and
optimizes for one operator rather than generic administration. Implement it as a
static Solid application on an explicitly trusted private HTTPS origin, with
accessible responsive primitives, CSS variables, and a modern compact visual
system. The exact styling library is an implementation choice, not an
architectural dependency.

The dashboard is also the owner-facing web console for normal post-install
operations. It must expose the same Controller-owned workflows proven first
through `nartctl`: create or import immutable Environment revisions, request
base-image builds with reviewed resource limits, submit WorkOrders, inspect
Hosts and retained Sandboxes, and invoke the same constrained recovery actions.
It does not shell out to the CLI, Docker, SSH, systemd, or release installers;
machine bootstrap and immutable release installation remain explicit operator
terminal workflows.

Every long-running web action returns a durable Controller identity immediately
and links to one progress view. Image builds, WorkOrders, placement attempts,
Sandbox lifecycle, and recovery show queued, active, blocked, terminal, and
retry states with timestamps, Host, requested/admitted resources, immutable
input identity, current detail, and bounded logs or findings when available.
Progress comes from persisted Controller observations and sequenced events, not
browser-local timers or invented percentages. Refresh, reconnect, Controller
restart, and switching between M5 and iPhone resume from the durable snapshot;
event gaps trigger a fresh snapshot before more live updates are applied.

Controller and dashboard deployment are separable:

Chau wants the option to move or serve the static dashboard independently of
the Controller release while keeping the simplest same-origin installation as
the default. This is a personal deployment preference, not a public hosting or
multi-tenant requirement.

- the zero-configuration default serves the built dashboard from the Controller
  through the Controller's private Tailscale Serve HTTPS origin;
- a separate static server may serve the same dashboard build from an exact
  configured private HTTPS origin and call the Controller's Tailscale Serve URL;
- runtime dashboard configuration supplies the Controller base URL and contains
  no credential or secret;
- Tailscale authenticates the requesting user or device; the Controller admits
  only the configured owner identity and authorizes browser transport only from
  exact configured dashboard origins;
- the application has no login flow, session cookie, dashboard API token, or
  general-purpose bearer token; CORS is browser transport policy, not
  authorization;
- a public static host is not the baseline. Adding one to the origin allowlist
  delegates dashboard authority to code delivered by that host and therefore
  requires an explicit trust review, even though no cookie redesign is needed.

Same-origin hosting is therefore a deployment convenience, not an architecture
boundary. Preview, artifact, and browser-terminal content remains isolated from
every trusted dashboard origin in either mode.

### nartctl CLI

The Effect TypeScript CLI shares Effect Schemas and API clients with the
Controller. It is both human-friendly and agent-invokable. JSON output and
stable exit codes are required for Pi and other harnesses.

### Release artifact distribution

GitHub Releases is the distribution origin for versioned nartctl build outputs.
The release attached to tag `vX.Y.Z` contains at least:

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

The Controller archive contains its Node production payload, migrations, CLI,
dashboard assets, and a closed embedded identity with its exact tag, commit,
OS, and architecture; it deliberately relies on the pinned mise-managed Node
runtime installed on M5 rather than bundling a second Node distribution. Each
physical execution Host installs the Host binary for its own OS/architecture,
the Linux Guest binary matching its VMs, and the native Linux image-builder
archive matching Docker's engine architecture. Tower also installs the exact
repository-pinned AMD64 boot kernel from the same immutable transaction. Release
archives may add service-file templates and installation metadata, but they do
not bundle Docker, Tailscale, 1Password, the Firecracker VMM/Jailer, vfkit, or
other machine prerequisites.

Host and Guest release binaries embed a closed identity containing their exact
tag, commit, OS, architecture, and protocol version. The M5 installer derives
the remote installation manifest's protocol from those digest-verified
identities and requires the Host and Guest values to match. Protocol identity is
therefore part of the immutable release contract rather than a manual installer
setting.

The fixed privileged Host helper owns a second, explicit compatibility
boundary. Every closed structure it decodes is part of that boundary, including
the install manifest, embedded Host/Guest metadata, and builder identity. A
release that adds a required field or advances any of those formats must also
advance the install-manifest schema. An older helper rejects the new top-level
schema before interpreting staged assets; the operator upgrades the helper from
the exact immutable release commit and only then retries the application
transaction. The privileged publisher and every Go reader of the installed
manifest use one shared schema constant so activation cannot publish a manifest
that the same Host release rejects during readiness.

Repository release immutability is enabled. The release workflow publishes the
complete asset matrix once from an exact tag by calling GitHub's REST API. It
uses the workflow's ephemeral `GITHUB_TOKEN` for repository and Actions reads,
and exposes a repository-scoped release credential only to the final publishing
boundary; publishing does not require GitHub CLI locally or on a runner. The
workflow accepts a release source only when that exact `main` commit has a
successful CI push run. The owner-run M5 installer queries the exact release by
tag, requires `immutable: true`, selects an exact asset name, requires its
`sha256:` digest and expected size, downloads it over HTTPS, and verifies both
before staging. It then installs M5 assets locally or copies the exact Host,
Guest, and matching image-builder assets plus the reviewed repository Host
configuration to m2/tower over SSH. Remote installation verifies and fsyncs the
candidate release and configuration, loads and verifies the trusted builder in
the already configured Docker engine, activates them as one bounded
transaction, restarts the service, waits for a compatible handshake, and
retains the previous binary, configuration, and builder identity for rollback.
Download, verification, copy, builder load, configuration validation, restart,
or handshake failure restores the prior running installation, configuration,
and builder identity. There is no unattended “upgrade to latest” path in v1. A
separate checksum manifest or custom provenance system is omitted; this
personal installation trusts GitHub's HTTPS API, immutable-release flag, and
asset digest.

Public repository assets require no credential. If the repository is private,
only the M5 installer receives a fine-grained GitHub credential with read-only
Contents access through M5's protected local configuration. m2 and tower receive
the already verified bytes over SSH and do not receive a release-read token. The
fine-grained PAT selects only the `nartc/nartctl` repository, grants Repository
permissions → Contents: read-only (with GitHub's implicit metadata read), and
grants no write, Actions, administration, organization, or account permissions.
It is not used for SSH Git, release publishing, LLM calls, or access to other
repositories. If nartctl is public, do not create this PAT at all.

GitHub Releases carry only nartctl-owned application binaries, the M5
application archive, and the trusted image-builder OCI archives. Platform base
images come from the upstream sources pinned by Environment revisions; bootable
base disks, prepared images, writable Sandbox disks, logs, and artifacts can
contain private source or secrets and remain Host-local.

### M5 CLI installation and local-agent use

The verified M5 release installer creates a versioned user-local installation:

```text
~/.local/share/nartctl/releases/vX.Y.Z/
    controller/
    cli/
    dashboard/
    nartctl-release.json
    install-manifest.json
~/.local/share/nartctl/current -> releases/vX.Y.Z
~/.local/bin/nartctl
~/.local/bin/nartctl-controller
~/.config/nartctl/config.json
~/.config/nartctl/controller.json
```

`~/.local/bin/nartctl` and `~/.local/bin/nartctl-controller` are generated
launchers for the CLI and Controller in `current`. They use the exact
mise-managed Node 24 executable recorded during installation, so their behavior
does not depend on the caller's working directory, an activated nartctl shell,
or the Node/pnpm versions selected by Ocean. The Controller launcher selects the
installed reviewed Controller configuration and reports the exact active release
tag to Host sessions. Updating `current` is atomic; an invocation already in
progress continues using the release it started with.

This is an intentional dependency on M5's manually maintained nartctl toolchain.
Deleting only the source checkout does not remove an already installed mise
runtime, but pruning or deleting that exact Node installation breaks the
Controller and CLI launchers. They must fail with the recorded missing-runtime
path and the repair instruction: restore the nartctl checkout if necessary, run
`mise install`, then rerun `mise run install:m5 -- <installed-tag>` to validate
the runtime and rewrite the launchers. The install manifest records the tag and
Node path needed by that diagnostic. Nartctl does not silently select a different
ambient Node version.

The non-secret user configuration selects the local loopback Controller URL and
may name a default Template and Host. The launcher adds no cookie, API key, or
Authorization header. A Pi process running as the owner on M5 is a trusted local
CLI client under Section 23 and calls the same typed Controller API as a human
invocation.

The installer validates the reviewed repository Controller configuration before
copying it to `~/.config/nartctl/controller.json` with owner-only permissions.
Neither installed launcher reads files from the nartctl source checkout. Starting,
stopping, or registering the Controller as a login service remains an explicit
operator action and is not performed by installation.

From any Ocean checkout or worktree, Pi and other shell-capable agents use the
normal command on `PATH`; they do not add nartctl to Ocean's package manifest or
import code from the nartctl checkout. The primary contextual submission is:

```sh
nartctl work submit --repo . --template ocean --instruction-file - --json
```

`--repo .` resolves and records the checkout root, remote, HEAD/base commit, and
tracked patch. It never automatically includes ignored or untracked files. The
caller must use explicit selected-file flags for additional non-secret files;
the Ocean Template separately snapshots its declared private `env.override`.
For richer agent-generated context, `--from-stdin` accepts the versioned
WorkOrder request schema.

With `--json`, stdout contains only the schema-versioned result document,
diagnostics go to stderr, and the process uses stable documented exit codes. The
returned WorkOrder ID can be passed to `work show`, `work wait`, `work logs`, or
`work follow-up`. No Pi-specific plugin is required; a small Pi skill or Ocean
agent instruction may teach when and how to call this executable without
changing the protocol boundary.

## 7. Configuration ownership

Configuration is split by lifetime instead of placed in one giant YAML file.

### Controller configuration

Static, machine-specific settings on M5:

- database and data directories;
- loopback API bind address, canonical Tailscale Serve Controller origin, and
  configured owner Tailscale login;
- direct-tailnet Host-session bind address and Host grants;
- exact allowed dashboard origins and optional same-origin static-dashboard
  directory;
- preview base domain and TLS paths;
- age identities for protected local material;
- optional LLM provider/model and Controller-only 1Password credential reference;
- optional M5-only `op://` reference to the fine-grained `nartc/nartctl`
  Contents-read release PAT when the implementation repository is private;
- optional OTLP endpoint, transport, headers reference, and service attributes;
- enrolled Host identities;
- named local input sources such as the owner's Ocean `env.override` path.

### Host configuration

Static settings installed deliberately on each Host:

```yaml
name: tower
runner: firecracker
platform: linux-amd64-firecracker-v1
capacity:
  maxVMs: 3
  maxImageBuilders: 1
  maxAllocatedVCPUs: 6
  maxAllocatedMemoryMiB: 10240
  maxAllocatedDiskGiB: 128
  maxPerVMVCPUs: 4
  maxPerVMMemoryMiB: 8192
  maxPerVMDiskGiB: 64
  defaultVCPUs: 2
  defaultMemoryMiB: 3072
  defaultDiskGiB: 32
storage:
  dataDir: /var/lib/nartctl
  lowFreeBytes: 42949672960
  criticalFreeBytes: 21474836480
docker:
  binaryPath: /usr/bin/docker
  host: unix:///run/user/967/docker.sock
  ownershipMode: rootless
  expectedArchitecture: amd64
firecracker:
  binaryPath: /usr/local/bin/firecracker
  jailerPath: /usr/local/bin/jailer
  kvmPath: /dev/kvm
  expectedVersion: 1.15.1
onePassword:
  enabled: true
gitSsh:
  mode: agent
  agentSocket: /run/nartctl-owner-agent/tower-github.sock
  publicKeyFingerprint: SHA256:ObbPAfnyeZVtpl5yRXp/5gZ5x1Q6EksAvlU5zxQyVo0
  displayName: tower-github
```

An M2 configuration selects `darwin-arm64-vfkit-v1` and macOS-appropriate data
paths. Its `gitSsh` block names m2's separate GitHub key. `keyFile` mode reads a
dedicated, permission-restricted key from the physical Host; `agent` mode may
instead select exactly one identity from a Host-local agent by public-key
fingerprint. Agent mode must never forward every identity in that agent. Key
paths and agent sockets remain local configuration and are not sent through the
Controller API. Host readiness reports the display name, public fingerprint,
availability, and whether an owner unlock is currently required—never private
key bytes. Host labels are descriptive scheduling hints, not secret
authorization.

Tower's Phase 1 selection is the `agent` configuration shown above. A small
owner-session bridge mode of the exact installed `nartctl-host` binary runs as
`nartctower`, connects to the unchanged owner-only 1Password socket at
`/home/nartctower/.1password/agent.sock`, selects only the configured public-key
fingerprint, and exposes only that signer on the group-restricted stable socket
configured for `nartctl-host`. The bridge contains no private-key bytes and does
not proxy any other identity. This avoids giving the service account access to
the owner's desktop session or weakening the 1Password socket permissions while
allowing one owner authorization to serve sequential Sandboxes until 1Password
locks or the bridge stops.

The bridge remains an owner-present capability: after a reboot or 1Password
lock, Git-dependent work reports `needs-ssh-unlock` until the owner logs into
Tower, unlocks 1Password, and authorizes the bridge. Existing credentialless
work may continue, and the condition never causes an HTTPS-token fallback. If
this touch point later proves too inconvenient, the same Host identity boundary
already supports an explicitly provisioned, service-readable dedicated
`keyFile` on the encrypted Host; that is an owner setup choice rather than a
different WorkOrder or Template model.

An owner-present signer must not require the operator to watch the physical Host
as the normal product workflow. When an otherwise available identity is waiting
for interactive authorization, the Controller projects
`needs-owner-approval` on the exact WorkOrder attempt or epoch, and the dashboard
shows the Host, selected public identity, bounded deadline, and whether the
request can resume. Notification and approval UX may direct the owner to the
secret manager's trusted surface; nartctl never fabricates approval or captures
the private key. If the configured agent cannot expose an actionable pending
state, nartctl may conservatively derive the condition from a bounded in-flight
signing request and its final refusal. Fully unattended operation requires the
explicit encrypted-Host `keyFile` mode rather than silently weakening this
owner-present policy.

### Environment and Template configuration

Versioned Controller objects authored by Chau through the dashboard or CLI.
Every change creates a new immutable revision, and duplicating a Template creates
a separately named definition with its own revision history. Environments own
reusable base-image/platform inputs; Templates select an Environment and own
repository/runtime behavior. A Host receives the complete exact revisions in
its accepted execution envelope.

Template Git configuration preserves the repository's SSH remote and declares
the allowed Git hosts, pinned host keys, and whether SSH Git is needed during
Prepare, runtime, or both. It does not select or reference a private key. The
eligible Host must advertise a usable configured Git SSH identity; the Host
binds that identity to an ephemeral Prepare relay or the current Sandbox epoch.

### WorkOrder configuration

Dynamic per-work input supplied by dashboard, CLI, or another harness. A
`work.yaml` file may be generated, edited, piped, or omitted entirely.

### CLI configuration on M5

User-local, non-secret settings contain the Controller base URL, output defaults,
and optional default Template/Host preferences. They never contain authentication
material. Repository-specific submission context comes from explicit CLI flags
and the selected WorkOrder, not a mutable nartctl config file committed into
Ocean.

### Secrets

Bindings contain an explicit destination and an explicit 1Password reference or
protected literal. Strings such as `github` or `npm` have no magic meaning. For
example, a Template may declare an ordinary service token:

```yaml
secretBindings:
  - destination:
      kind: env
      name: EXAMPLE_API_TOKEN
    source:
      kind: onePassword
      ref: op://<vault>/<service-item>/<token-field>
```

The example is a shape, not a real credential. Repository SSH is deliberately
absent from `secretBindings`; it uses the selected Host's `gitSsh` capability.

## 8. Environments, Templates, and image preparation

The portable pipeline is:

```text
Environment revision and platform variant
    -> pinned platform base image
    -> disposable builder VM runs Template Prepare
    -> platform-specific prepared Template image
    -> Host-local writable Sandbox clone
    -> runtime input materialization
    -> Workload and AgentRun
```

“Build on the Host” means the Host orchestrates trusted infrastructure actions:
download a base image, verify the digest pinned by the Environment revision,
allocate/copy/resize a disk, launch a builder VM, and capture its output. It does
not mean executing project scripts on the physical Host. The Environment variant
records the base-image source, digest, architecture, shared tools, and platform
revision; “verify” never means trusting whatever bytes a mutable URL returns
today.

Prepared artifacts use deliberately strict compatibility keys:

```text
Environment revision
+ Template revision
+ guest architecture
+ runner platform profile
+ pinned base-image digest
+ Guest/platform revision
```

If a matching prepared image does not exist, prepare it. Do not attempt clever
cross-architecture conversion. Writable disks and snapshots remain on their
origin Host. Memory snapshots additionally require the same compatible kernel,
runner, machine configuration, and backend metadata; incompatibility simply
falls back to a cold boot of the disk.

The exact Guest/platform revision deliberately forces a new prepared-image build
when the Guest agent or hashed platform payload changes. This matches Altan's
proven platform-revision behavior and is the simple v1 correctness choice even
when Prepare is expensive. Retained writable disks instead use the declared
Guest protocol compatibility window for recovery. Broader prepared-image reuse
is an optimization only after measurements justify a safe agent-update design.

Phase 1 pulls forward only the minimum Controller-owned Environment path needed
to prove base-disk construction on Tower. The Controller stores immutable
Environment revisions and base-image build records in SQLite, advances a
per-Host desired-state revision in the same transaction as each state change,
and sends exact-digest build intents over the already authenticated Host
session. The Host reports a terminal observation and the Controller removes the
intent by advancing desired state again. Repeated identical observations are
idempotent. This slice does not execute Environment preparation commands, create
Template revisions, or introduce another Host mutation channel; disposable-VM
Prepare remains Phase 3.

Phase 1 also owns one deliberately closed Sandbox exercise rather than exposing
a generic Host lifecycle or command endpoint. The Controller refers to a
successful base-image build, supplies generated Sandbox and Template-revision
IDs, and persists the terminal result. Tower revalidates and clones that exact
base disk, boots the release-pinned kernel, authenticates the Guest, executes one
fixed marker-write command, explicitly flushes the marker's backing filesystem,
stops, cold boots the same disk, authenticates a different Guest boot ID,
executes the fixed marker-read command, and destroys the private runtime and
disk. The Host must not treat a successful write response as permission to stop
the VM until that durability barrier succeeds. Host and Controller both reject
changed terminal replay. This proves the real lifecycle seam while keeping
physical-Host process execution unavailable to the owner API.

`ImageDiskBackend.clone` must produce a standalone writable Sandbox disk. It may
use a full copy or a filesystem reflink/clone whose lifetime is independent of
the prepared-image pathname, but removing the prepared image must never make an
existing Sandbox unbootable. V1 therefore forbids qcow2 backing-file chains,
dm-thin dependencies, or other prepared-image/Sandbox lifetime coupling. This
keeps prepared-image pruning safe without a storage dependency graph and matches
Altan's `cp --reflink=auto` copy behavior.

Init and Workload are distinct:

- **Prepare** produces a reusable image in a disposable builder VM.
- **Init** performs Sandbox-specific one-time setup and records a marker tied to
  Template revision and script digest.
- **Workload** starts repeatable services on every fresh boot, cold boot, or
  snapshot resume.
- **Readiness** proves the Guest agent, Init marker, workload, declared services,
  and SSH are usable before the Sandbox is reported ready.

This separation lets a recovered repository VM keep its checkout and installed
dependencies while restarting services and development processes safely.

### Prepared-image publication boundary

Prepare runs repository code in a disposable builder VM. Private Git uses the
same Host SSH-agent relay as a Sandbox; npm, package registries, and similar
HTTPS downloads use Host proxy/header injection where applicable. Credentials
are not Template build arguments, embedded remote URLs, command-line literals,
or files intended for publication. A Template that truly requires literal
Prepare input must declare it explicitly and provide a Template-specific scrub
check.

Before the Host atomically publishes a prepared image it:

1. stops Prepare processes and mutable services;
2. removes machine identity such as SSH Host keys and runtime auth/session state;
3. rejects live containers, mutable volumes, and other Sandbox-shaped state;
4. scans known authentication locations and redacted canary values for accidental
   credential residue;
5. verifies the repository checkout and any Template-specific hygiene rules;
6. records base-image digest, Template/Prepare digest, source commit, Guest agent
   version, runner platform revision, size, and creation time in the image
   manifest;
7. publishes by rename only after every check passes.

Prepared images are Host-private artifacts. They can contain private source and
dependency caches and therefore use restrictive filesystem permissions and the
Host's normal full-disk encryption. They are not automatically assumed to
contain live credentials, and they do not require object storage or a separate
artifact service.

### Ocean prepared-image cache semantics

An Ocean prepared image is a private, rebuildable acceleration cache rather than
the exact source state of a WorkOrder. Tower builds an AMD64/Firecracker variant;
m2 builds a separate ARM64/vfkit variant. The Controller may request both ahead
of time with `nartctl template prepare ocean --host <host>`, and each Host reports
`missing`, `building`, `ready`, `stale`, or `failed` with the manifest evidence.

The compatibility key above determines whether an image may seed a Sandbox. The
immutable image manifest additionally records:

- prepared-image ID and full disk digest;
- warm Ocean source commit and Prepare-input digest;
- Template and Prepare-script revisions;
- base-image, Guest binary, and platform revisions;
- creation/qualification time and hygiene result.

The warm source commit is a performance hint, not the WorkOrder's source of
truth. After making a standalone Sandbox clone, the Guest materializer resets
the checkout to the WorkOrder's exact base commit, imports its git bundle when
the object is not already cached, applies the recorded patch and selected files,
and then runs Init. Init reconciles dependencies when relevant lockfiles differ
from the warm image. Ignored and untracked files are never inferred; declared
private inputs such as `env.override` arrive through the protected runtime-input
path described below.

This avoids rebuilding a multi-gigabyte Ocean image for every commit while
preserving exact WorkOrder source. An explicit
`nartctl template prepare ocean --host <host> --refresh` creates a new immutable
candidate at a newer warm commit, atomically makes it preferred after hygiene and
qualification succeed, and leaves existing Sandboxes untouched. Old unpinned
prepared candidates remain ordinary pruneable Host caches.

Prepare-time Git access uses an ephemeral relay backed by the Host's configured
Git SSH identity; registry access may use the Host HTTPS proxy. The published
prepared image contains no `env.override`, resolved WorkOrder secret, SSH
private key, live agent socket, Host Git identity material, package-manager
credential, or agent session. If any scrub or canary check fails, the candidate
is destroyed rather than published.

## 9. The Ocean Template

Ocean-specific behavior lives in its Template materializer, not a special
Controller fork. Other personal repository Templates may provide their own
materializers through the same typed interface. A dashboard-authored Template
selects reviewed built-in materializer kinds and supplies typed configuration;
adding executable materializer code remains a normal nartctl code change, not a
dynamic plugin upload.

The Template records:

- repository location and base-commit rules;
- declared platform variants plus their separate qualification results;
- Prepare and Init behavior inspired by Altan's working setup;
- a declared source for the owner's ignored `env.override`;
- committed `env.base` from the selected checkout;
- an Ocean-specific environment materializer;
- Altan-derived local private-enterprise setup overlays that remain useful;
- workload and readiness commands;
- expected preview ports such as 4202, 4203, and 4204, while allowing additional
  declared ports;
- default harness and resource sizing.

There is no split between a generic shared Ocean Template and an operator-local
one. The same Template combines the repository state with the current owner's
declared private inputs at WorkOrder launch.

### Generic runtime-input resolution and Ocean materialization

Every Template declares sources, protected status, resolution timing, and Guest
destinations. The shared runtime-input pipeline snapshots explicitly selected
M5-local inputs before dispatch; the selected Host then resolves `op://` values
before acceptance, seals the accepted literal inputs with age, and delivers only
the declared destinations. Neither half needs Ocean-specific variable names.

Nartctl core does not reproduce Ocean's env loading semantics. After the generic
resolver has produced the accepted inputs, the Ocean materializer performs this
contract:

1. The Controller packages the exact committed `env.base` reference and the
   explicitly configured private `env.override` input with the WorkOrder. It
   always snapshots the selected private bytes into an age-protected input
   envelope before submission can reach Host acceptance; ordinary WorkOrder
   records retain only envelope metadata. Generic context packaging never
   discovers the ignored file accidentally. Later edits to the M5 source file do
   not mutate an already submitted WorkOrder.
2. Before acknowledging the WorkOrder as accepted, the selected Host
   resolves all launch-required `op://` references and seals the resolved input in
   a Host-local, age-protected accepted-run envelope. Interactive, desktop, and
   service-account modes differ only in how the Host authenticates to 1Password;
   acceptance still produces the same self-contained envelope.
3. Resolution preserves every variable name and does not maintain a hard-coded
   whitelist, because the owner's override contains more use cases than Altan's.
4. At Sandbox materialization, the Host sends resolved material to the Guest
   agent over the authenticated Guest channel.
5. The Ocean adapter uses repository-owned setup behavior to produce the final
   literal `/workspace/env.override`, plus the useful local overlay from Altan's
   setup.
6. Ocean is launched with the flags needed to avoid trying to use 1Password in
   the VM, including the equivalent of Altan's `OCEAN_SKIP_OP=true` and
   `OP_SECRETS_LOAD_ENV_FILES_WITHOUT_OP=true` behavior.
7. The final file remains on the retained Sandbox disk so cold-boot recovery does
   not require M5 or 1Password. Recreating the disk requires re-resolution.

Altan's working Firecracker image does not install 1Password. His authored
`tools/scripts/setup-fresh-instance.sh` creates the local private-enterprise
environment and deliberately skips in-guest `op`. That is the behavior to
preserve, while accepting that this owner's `env.override` contains a broader set
of variables.

### Ocean public preview origins

Ocean already distinguishes browser-visible public origins from internal
service-to-service addresses. The Ocean Template binds generated preview origins
to the repository's expected variable names before Workload starts:

```yaml
previewOrigins:
  4202:
    env: [NX_CLOUD_APP_URL]
  4203:
    env: [POLYGRAPH_API_URL]
  4204:
    env: [POLYGRAPH_APP_URL]
```

The exact list is versioned with the Template and may grow as Ocean changes.
Internal variables such as `NX_API_INTERNAL_BASE_URL` and
`NX_API_INTERNAL_PORT` remain Host-local/Guest-local addresses such as
`http://localhost:4203`; they are not replaced with public preview origins.
These generated, non-secret Sandbox values are applied by the Ocean materializer
after the owner's source file so stale localhost or hosted defaults cannot win by
accident. The dashboard shows the computed values. Disabling a declared public
origin binding is an explicit advanced per-WorkOrder choice because it can break
browser behavior.

For Sandbox `sbabc123`, the example materialization is:

```text
NX_CLOUD_APP_URL=https://p4202-sbabc123.sb.nartc.me
POLYGRAPH_API_URL=https://p4203-sbabc123.sb.nartc.me
POLYGRAPH_APP_URL=https://p4204-sbabc123.sb.nartc.me
```

Per-Sandbox readiness is Host-local and does not depend on M5, public DNS, TLS,
the Controller preview gateway, or a browser session. For Ocean it proves the
Guest and Workload are healthy, the declared services answer through the Host's
approved dial-back path, and the generated public-origin values are present in
the materialized configuration. A successful TCP dial to three ports alone is
not sufficient, but M5 sleeping must not leave a healthy Sandbox stuck in
`recovering`.

Browser-facing verification is a separate preview check. Before an Ocean
Template/platform revision is marked preview-qualified, an online M5 runs an
end-to-end browser flow through the real private origins and verifies the
cooperating applications, redirects, callback/metadata URLs, CORS, and cookie
behavior. The owner may also run the same check on demand for a specific
Sandbox after code changes. A failed on-demand preview check records the visible,
Sandbox-owned, nonblocking `preview-verification-failed` condition; it does not
erase Host-local Sandbox readiness or stop an autonomous agent that does not need
the preview gateway.

### Local context and ignored files

Normal context transport preserves the repository's SSH origin and includes
only:

- repository SSH URL and immutable base commit;
- an explicit git diff or bundle;
- explicitly selected files or generated context artifacts.

The CLI accepts `ssh://...` and scp-like `user@host:path` Git remotes. An HTTPS
origin fails submission with an actionable instruction to change the checkout's
remote; nartctl does not silently translate it or invent an SSH host/key binding.

It does not recursively archive the M5 checkout or automatically include ignored
files. A Template may explicitly declare a private local input such as Ocean's
`env.override`. This is intentional and comparable to the owner's current manual
practice of copying that file into a worktree, except the transport is recorded,
bounded, and delivered to an isolated VM.

### Coding tools and Controller preview

The Sandbox is the coding machine. Its agent may edit the complete writable
checkout, install project dependencies, create local commits, run tests, start
declared services, and use the Host-scoped Git SSH relay for clone, fetch, and
any push explicitly performed by the owner's chosen tool. An Environment or
Template may include Pi, Plannotator, Polygraph, GitHub CLI, or other development
tools; nartctl neither wraps nor replaces their workflows.

The Controller remains the owner-facing infrastructure surface. Its WorkOrder
detail presents lifecycle, terminal access, escaped logs, declared test results
and artifacts, and live private preview links. It does not offer commit, branch,
push, pull-request, or review actions, maintain Git publication state, invent a
branch convention, or store a GitHub collaboration token. Git and GitHub
outcomes may appear in tool output or explicitly returned artifacts, but they
are not Controller-owned state transitions.

The Controller Preview URL always targets the retained Sandbox through its Host
session. It is independent of whether an external tool later commits, pushes,
opens a pull request, or submits a review. If M5 sleeps, accepted Host work may
continue, while the Controller-served preview and dashboard return when M5 does.

This keeps the one-owner workflow close to Chau's existing M5 practice: work in
a dedicated checkout, use Pi, iterate through Plannotator review, commit when
happy, then let Polygraph publish when a Polygraph session exists or use normal
Git plus GitHub's UI otherwise. When these tools run in a Sandbox, they can use
the selected Host's SSH identity while its relay is live. That identity conveys
its full configured repository authority; nartctl isolates and scopes the relay
but does not add a second publication approval layer on top of the tool.

## 10. Secret and credential model

### Trust decision

A Sandbox is an authorized but untrusted workload inside an isolated disposable
VM. Its repository code, dependency scripts, tools, harness, and autonomous agent
may act arbitrarily without repeated approval prompts. Raw secret delivery is
allowed because it is the practical tradeoff for this personal workflow, not
because the Guest is trusted to behave.

The disposable boundary contains guest-local filesystem/process damage and,
subject to the verified NetworkBackend, access to the Host, LAN, tailnet, and
peer guests. It does not contain consequences performed through deliberately
delivered secrets, allowed Internet access, or external APIs. Returned patches,
executables, artifacts, and preview content remain untrusted until the owner
reviews or chooses to use them.

Consequences:

- best-effort log and UI redaction remains valuable;
- secret values never appear in ordinary Template YAML, WorkOrder display,
  Controller events, or dashboard responses;
- resolved secret files may appear on the Sandbox disk and in its memory;
- snapshots and retained disks containing secrets are sensitive;
- a malicious or compromised agent with network access can exfiltrate values;
- an agent can exercise the full external capability of credentials deliberately
  delivered to it, subject to the credential's own scope;
- destroy and prune are the actual end-of-life controls;
- there is no claim that egress controls make raw secrets non-extractable.

If a Guest behaves suspiciously, destroy the Sandbox and rotate credentials it
received as appropriate. Wiping a physical Host is necessary only when there is
evidence or reasonable suspicion that the Guest escaped its VM or compromised
trusted Host infrastructure.

### Sources

1Password remains the normal source of truth. The operator may also supply a
one-off protected literal. Age is used for small at-rest bootstrap or per-run
envelopes, not as a second user-facing secret manager.

Hosts are configured before being considered ready. A Host may use:

- the owner's interactive 1Password session;
- 1Password desktop integration where appropriate;
- a service account token scoped to the minimum non-built-in vaults needed by
  that Host and stored age-encrypted on it;
- an age-wrapped accepted-run envelope retained only for that WorkOrder.

1Password service accounts are unattended but are scoped at the vault level and
cannot access built-in Personal, Private, Employee, or default Shared vaults. A
reference in one of those vaults requires an interactive resolution before Host
acceptance or relocation to a deliberately created vault. Nartctl reports this as
readiness, not as a Template authorization-policy problem.

There are two supported acceptance modes:

- **interactive acceptance:** the normal personal workflow on an accepting Host
  that has an unlockable user/desktop 1Password session. While the owner is awake
  and that Host's session is unlocked, it resolves every reference and seals the
  accepted-run envelope before acknowledging acceptance. Unlocking 1Password on
  M5 does not implicitly unlock `m2` or `tower`. After the acceptance boundary,
  queued and active work continues without M5 or 1Password. An
  `op://Personal/...` reference does not need to be relocated for this mode;
- **unattended acceptance:** optional. If a Host must accept newly dispatched
  work without an interactive unlock, every required reference must be in a
  deliberately created vault available to that Host's service account. Host
  readiness reports the exact references that require relocation.

A headless or normally unattended Host will generally use unattended acceptance;
a Fedora Host with a usable unlocked desktop session may use interactive
acceptance. Nartctl does not hard-code `tower` or any operating system to either
mode—Host readiness reports what that particular installation can do.

Unattended acceptance is not a prerequisite for the three-ticket offline
execution story: M5 dispatches and the Hosts accept those tickets while the
owner's interactive session is available, then the sealed envelopes outlive the
session.

### Delivery modes

- **env:** process environment variable;
- **file:** literal guest file such as Ocean's `env.override`;
- **proxy-header:** Host HTTPS proxy injects a credential while the guest sees
  only proxy configuration and CA material;
- **ssh-agent:** Host exposes its configured Host-local Git identity only through
  a Sandbox/epoch- or Prepare-attempt-scoped agent-protocol relay. Unlike the
  other modes, this is a Host capability rather than a resolved secret binding.

Git clone/fetch/push uses the Template's SSH remote, pinned `known_hosts`, and
`SSH_AUTH_SOCK=/run/nartctl/ssh-agent.sock`; nartctl does not rewrite Git to
HTTPS or deliver `GITHUB_TOKEN` for repository transport. Each subject-scoped
relay exposes only the selected Host identity, is bound to the current Sandbox
and execution epoch or Prepare attempt, terminates when its subject ends, and is
recreated from Host-local configuration on a valid recovery boot. Nartctl does
not copy the key into a WorkOrder or forward the owner's live M5 agent.
An agent request inherits the bounded subject command deadline; callers without
a deadline receive a two-minute transport fallback so an interactive approval
cannot hold the Host indefinitely.

The agent protocol prevents the Guest from reading private-key bytes, but it
does not make the key safe from misuse: the Guest can request signatures and
authenticate anywhere that accepts that key while the relay and network path
exist. The separate m2 and tower keys registered in Chau's GitHub settings are
the v1 baseline: they avoid sharing one private key across machines and can be
revoked independently, but each key may still have the account's broad
repository authority, subject to GitHub and organization policy. The dashboard
shows the selected Host identity's display name and fingerprint and calls out
that Host-wide capability. A repository-
scoped deploy key remains an optional tighter future Host configuration, not a
Template-owned credential system.

For npm, Claude, Codex, and other HTTPS traffic, reuse Altan's Host proxy shape
where it is useful. The Guest receives proxy variables and trusted CA while the
Host injects the external credential. For repository configuration that must be
available literally, deliver the final file.

### No secret grants matrix

A Template declares required input destinations and a WorkOrder supplies their
sources. That is validation, not authorization. The Controller does not maintain
`allowedTemplates`, vault-policy graphs, or SaaS-style grants. An unknown or
unavailable source fails with a clear field-level error.

### Recovery behavior

An existing Ocean disk already contains its resolved file. Host-proxy
credentials are recovered from the age-wrapped run envelope or re-resolved.
Independently, the Host recreates a fresh Git SSH relay from its local `gitSsh`
configuration for the new execution epoch; it never reuses the old socket. A
service-readable key file supports unattended recovery. An encrypted key or
Host-local agent that is unavailable after reboot makes the Host or run
`needs-ssh-unlock` until the owner restores that identity. If a required Host
1Password session is locked, the run becomes `needs-secret-unlock`; neither
condition destroys the run or silently launches without its capability.

The same condition applies to first acceptance or launch, not only recovery. A
WorkOrder is not Host-accepted until all launch-required inputs are present in
its accepted envelope.

Resolved envelopes are intentionally pinned input. Secret rotation does not
silently mutate a queued or recovered attempt. The owner may run
`nartctl work re-resolve-secrets <id>` before launch or recovery; this creates a
new envelope revision, records only non-secret metadata, and invalidates the
previous pending launch intent. Running attempts continue with the values they
already received. Re-resolving WorkOrder secrets does not change the Host's Git
SSH identity.

## 11. Platform runners and minimal abstraction

Only native differences are abstracted:

```text
PlatformRuntime
    create, observe, coldBoot, park, resume, destroy

GuestTransport
    request, event, byte stream, port dial

ImageDiskBackend
    build, validate, clone, resize, snapshot paths

NetworkBackend
    guest network, isolation, egress, port dial-back
```

WorkOrders, Controller reconciliation, previews, scheduling, event journals,
dashboard APIs, and HarnessSession remain common.

### Network isolation contract

Every runner backend applies the same destination policy before creating a Host
socket, for literal addresses and for every DNS result at connection time. The
backend rejects:

- the Host and VM gateway/control addresses;
- IPv4/IPv6 loopback, link-local, multicast, and metadata destinations;
- RFC 1918 IPv4 private ranges and RFC 4193 IPv6 Unique Local Addresses
  (`fc00::/7`), including off-link local-site prefixes;
- every address assigned to a Host interface and every directly connected or
  on-link IPv4/IPv6 prefix learned from interface state, the routing table, or
  router advertisements, including globally scoped IPv6 LAN prefixes;
- default gateways and explicitly configured local router addresses;
- Tailscale CGNAT and tailnet IPv6 ranges;
- peer-guest networks;
- configured local public aliases, such as the home's WAN address, when a router
  port-forward/NAT-hairpin path can translate that public destination back onto
  the LAN;
- any destination prohibited by the selected Template profile.

DNS policy is applied to the address actually used for each connection so a
hostname cannot bypass the check by resolving to a denied address. Host setup
records local public aliases when such hairpin mappings exist; nartctl does not
pretend every router exposes a discoverable mapping.

Live tests attempt connections to the Host, router, LAN, tailnet, and a peer
guest while still proving permitted Internet and declared Host-proxy access. If
the LAN advertises a global-unicast IPv6 prefix, the negative fixture includes a
real address from that prefix. A WAN-hairpin negative test is required only when
the owner configures a controlled port mapping that makes the path testable.
Until a platform's applicable tests pass, it reports
`privateNetworkIsolation: unproven`.

### Firecracker on tower

- KVM and Firecracker;
- TAP and nftables/firewalld integration;
- cgroups and optional jailer integration;
- SELinux-aware installation on Fedora;
- full snapshot support for deliberate park when compatible;
- cold boot from the existing writable disk after an unexpected reboot.

Altan's implementation and tests prove the key Firecracker lifecycle and should
be used as the behavioral reference instead of first pretending the runner is an
unknown research problem.

### vfkit/VZ on m2

- native ARM64 Linux guests;
- vfkit as the narrow process interface over Virtualization.framework;
- Host-owned disk, process, networking, and Guest transport state;
- `virtio-net` attached through `unixSocketPath`/file-handle networking rather
  than vfkit's default Host NAT;
- a nartctl-owned userspace network boundary which applies destination policy
  before creating Host sockets;
- cold-boot recovery as the minimum portable guarantee;
- memory save/restore only if the actual VZ/vfkit version proves a safe usable
  operation.

The initial userspace implementation may reuse the gVisor network stack or
gvproxy integration, but stock gvproxy is not by itself evidence that the
shared isolation contract above is enforced.

The M2 may run any ARM-compatible work for which its Template and dependencies
are ready. “Light work” is a placement suggestion based on measured resources,
not a security class. Secret-bearing work is allowed after the ordinary Host
setup and isolation checks pass. Before they pass, m2 reports
`privateNetworkIsolation: unproven`; deterministic placement excludes it for
Templates requiring that containment. Because this is a personal system, the
owner may explicitly override the gate for a workload they trust. “Secretless”
is not treated as a cure for unproven network containment.

## 12. Scheduling and capacity

Host configuration uses understandable limits:

```yaml
tower:
  platform: linux-amd64-firecracker-v1
  capacity:
    maxVMs: 3
    maxImageBuilders: 1
    maxAllocatedVCPUs: 6
    maxAllocatedMemoryMiB: 10240
    maxAllocatedDiskGiB: 128
    maxPerVMVCPUs: 4
    maxPerVMMemoryMiB: 8192
    maxPerVMDiskGiB: 64
    defaultVCPUs: 2
    defaultMemoryMiB: 3072
    defaultDiskGiB: 32

m2:
  platform: darwin-arm64-vfkit-v1
  capacity:
    maxVMs: 1
    maxImageBuilders: 1
    # CPU, memory, and disk values are set after M2 inventory.
```

Definitions:

- **VM slot:** the existing Host-ledger active-compute slot consumed by a Docker
  base-disk build or by any live disposable Template-Prepare/Sandbox VM that is
  booting, resuming, running, or parking; Docker consumes this conservative
  capacity slot even though it does not launch a VMM;
- **image-builder slot:** any active Docker base-disk construction or disposable
  Template-Prepare VM;
- **parked Sandbox:** consumes disk but no active CPU/RAM slot;
- **Controller queued WorkOrder:** consumes no Host slot;
- **Host-accepted queued WorkOrder:** consumes durable queue space but receives
  a VM slot only when starting;
- **reservation:** the resources attached to an admitted active transition, not
  a permanent allocation for every queued item.
- **run resource request:** the requested positive vCPU, memory MiB, and disk GiB
  for one builder or Sandbox VM. Omitted values use the Host defaults before
  placement; an explicit value never bypasses a Host ceiling.

`maxVMs` is the deliberately conservative hard total across active Docker base
builds, Template-Prepare VMs, and Sandbox VMs despite its VM-oriented name.
`maxImageBuilders` is a subset limit, not an extra allowance: `tower` may run
three Sandboxes or two Sandboxes plus one builder, never four simultaneous
active compute slots. Host-side disk cloning or validation which launches no
Docker builder or VM consumes no VM slot.

The aggregate vCPU, memory, and disk limits are independent hard ceilings across
all active reservations. Per-VM limits reject an oversized request even when the
Host is otherwise idle. Admission reserves the VM slot, optional builder subset
slot, vCPUs, memory, and disk atomically before starting an active transition;
failure reserves nothing. Resource release is idempotent. A request that fits
the per-VM ceiling but not currently available aggregate capacity remains queued
rather than being partially admitted or oversubscribed.

Tower is dedicated to nartctl. Its initial measured configuration permits three
ordinary 2-vCPU, 3-GiB, 32-GiB VMs concurrently. Linux schedules the six guest
vCPUs alongside the small Host control-plane workload; the 10-GiB guest-memory
ceiling leaves roughly 5 GiB of installed memory for Fedora, Firecracker
overhead, and filesystem cache. A larger run may use up to 4 vCPUs, 8 GiB of
memory, and 64 GiB of disk, but the aggregate ceilings automatically reduce the
number of other runs that can start beside it. The 128-GiB aggregate disk
ceiling, 40-GiB low-free watermark, and 20-GiB critical-free watermark fit the
observed 221-GiB filesystem while leaving Host-operating headroom. Swap is not
allocatable memory.

The Host is the final enforcer. A Controller race cannot exceed a VM, builder,
vCPU, memory, or disk limit; the Host leaves excess accepted work queued.

Placement filters:

1. enrolled, connected, uncordoned Host;
2. compatible platform and prepared Template variant;
3. required Host dependencies and 1Password/input readiness;
4. when the Template needs Git, a configured Host SSH identity with the expected
   public fingerprint and usable signer;
5. enough configured disk and an available or queueable slot.

Ranking:

1. explicit operator choice;
2. matching prepared image already present;
3. sufficient measured free resources;
4. lower active load;
5. stable Host name as deterministic tie-breaker.

Manual placement uses the ranking above. In Assisted mode, the Controller sends
only the already eligible candidates, instruction text, and sanitized capability
metadata to the configured LLM. The LLM may reorder and explain those candidates
but cannot reintroduce a filtered Host/Template pair. An invalid or unavailable
LLM response falls back to the deterministic ranking.

A future adaptive-placement revision may learn from nartctl's own run history.
The Controller retains a versioned placement observation for each WorkOrder:
the eligible candidates, chosen Host and selection mode, requested and admitted
resources, repository/Environment/Template revision identifiers, queue and
phase durations, measured peak CPU/memory/disk use, completion classification,
and infrastructure outcomes such as OOM, timeout, retry, or Host loss. Observed
measurements remain distinct from requested values and model predictions.

The adaptive advisor may use bounded, sanitized summaries of comparable prior
runs to estimate fit and rank already eligible Hosts. It may improve those
summaries as more runs complete, but it is advisory rather than a self-modifying
scheduler: versioned code owns feature extraction and evaluation, the ordinary
eligibility and Host capacity gates remain final, and Manual mode remains
available. Raw source, secrets, protected inputs, terminal content, and artifact
contents are not placement features or model inputs. This history is a future
direction, not a Phase 1 activation dependency.

The dashboard normally disables a Host whose active limit is reached and
explains why. An explicit “queue on this Host” action may accept work for later.
After restart, capacity is recalculated from adopted processes and disks before
new work starts; stale Controller reservations are not trusted blindly.

## 13. Work submission and context transport

### Manual dashboard workflow

```text
Start work
    -> choose eligible Host or explicit Host queue
    -> choose a compatible Template and platform variant
    -> enter instruction
    -> review Template runtime and secret inputs
    -> add per-work overrides
    -> choose preview ports and harness/autonomy
    -> review immutable summary
    -> send
```

When Template-controlled values change, the dashboard asks:

1. **Use only for this WorkOrder** — the default per-work overlay.
2. **Save as a new Template revision** — preserves the Template identity and
   makes an immutable revision available to future work.
3. **Duplicate as another Template** — creates a separately named personal
   Template, initially based on the reviewed values.

Past revisions remain immutable. Dashboard authoring writes versioned Controller
objects; it never mutates the exact Environment/Template revisions recorded by
accepted work.

### Assisted dashboard workflow

```text
Start work
    -> enter an instruction
    -> Controller computes eligible Host/Template candidates
    -> configured LLM ranks and explains the sanitized candidates
    -> owner selects or edits the proposed Host and Template
    -> continue through runtime-input review and immutable Send confirmation
```

The LLM receives no secret values, resolved input, protected local-file content,
raw Host configuration, or authority to dispatch. Effect Schema validates its
structured response, and the Controller checks every returned candidate against
the deterministic eligible set again before showing it.

### Contextual CLI/harness workflow

Pi or another M5 harness may gather a ticket, plan, selected files, and current
git state, then call `nartctl` with a generated request. The Controller records
the exact base commit and content digests of context artifacts so the result is
explainable.

The default transport is commit plus patch/bundle, not a tarball of the entire
checkout. Explicit Template private inputs are transported separately so ignored
secret files are not accidentally included as ordinary context or logs.

### Dispatch durability

The Controller commits the WorkOrder and attempt before sending it. The Host
writes the accepted execution envelope before acknowledging it. Therefore:

- commit succeeded, send failed: Controller resends the same idempotent attempt;
- Host accepted, acknowledgement failed: Host re-adopts the same attempt and
  current execution epoch/fencing token;
- neither side invents a second writer merely because a response was lost.

## 14. Sandbox lifecycle and readiness

Desired Sandbox state is deliberately small:

```text
running | parked | destroyed
```

Observed lifecycle includes actionable progress:

```text
queued
preparing-disk
booting-vm
waiting-for-guest-agent
configuring-guest
materializing-inputs
running-init
starting-workload
running-readiness
ready
parking | parked
resuming
recovering
destroying | destroyed
failed
```

Every accepted transition has a timestamp, desired revision, attempt/epoch, and
reason. Older progress is ignored but retained as a diagnostic event.

Before reporting Ready, the Host verifies:

- expected VMM process identity;
- Guest agent handshake and boot ID;
- matching Init marker;
- protected inputs materialized;
- Workload still running;
- optional Template readiness commands;
- declared ports and SSH readiness.

These checks are Host-local and must complete while the Controller and M5
preview gateway are unavailable. Controller-dependent browser preview
verification is reported separately and never owns the Sandbox lifecycle.

### Deliberate park

1. Guest flushes its filesystem.
2. Host pauses the VM.
3. Backend creates a compatible memory/device snapshot when supported.
4. VMM process stops and network resources are released.
5. Snapshot metadata and disk remain on that Host.

Resume uses the snapshot when compatible; otherwise it cold-boots the same disk.
Readiness always runs again. A parked Sandbox does not consume an active VM slot.

### Destroy

Destroy terminates the VMM, removes networking, deletes or schedules deletion of
the sensitive writable disk and secret envelope, and applies artifact retention
policy. Material deletion is reported to the owner.

## 15. Harnesses, Herdr, SSH, and the writer rule

Harness binaries and their dependencies live in the prepared guest image. Each
Template selects an autonomy profile, normally the harness's loosest supported
permission mode because the VM is the containment boundary.

The common HarnessSession interface is:

```text
start
resume
inspect
attach
input
resize
interrupt
stop
```

Adapters persist the harness kind/version, native session reference, transcript
cursor, current attempt/epoch, and recovery metadata on the Sandbox disk.

Herdr is an optional implementation of attachment and named session management.
It is a natural integration because the owner uses it daily, but it is not the
distributed control plane and its terminal process alone is not durable recovery
state.

The ordinary daily workflow may be an M5 Herdr workspace whose panes invoke
`nartctl work attach` for remote Guest sessions. Herdr stays an M5-side user
tool; installing it on execution Hosts adds no capability needed by the
Controller/Host protocol.

### Terminal behavior

- The agent-owned PTY has one input writer at a time.
- Additional dashboard/CLI attachments default to read-only observation.
- “Take control” pauses or interrupts agent input before granting the human PTY
  writer role.
- `nartctl work follow-up` sends an explicit message through the harness adapter
  instead of interleaving arbitrary keystrokes.
- Normal SSH into the guest is allowed for the trusted owner. The UI warns that
  editing files concurrently may confuse the agent, but does not pretend to
  prohibit the owner from operating their own VM.
- The fencing rule prevents two automated execution epochs, not human access.

Follow-up/input is a durable protocol intent rather than an ephemeral WebSocket
write. Each input has a random input ID, target WorkOrder, exact attempt,
execution epoch and fencing token, per-epoch sequence, payload digest, creation
time, and delivery status. The Controller commits it before sending; the Host
commits it before acknowledging; the harness adapter reports application or
rejection. Reconnect within the same epoch resends the same input ID. Recovery
closes the old epoch: any input not durably applied by that epoch becomes
`stale-after-recovery` and is never silently delivered to the new harness. The
owner or Controller must create an explicit new-epoch input when replay is
desired. A fenced or terminal epoch rejects late input explicitly.

Browser terminal flow:

```text
browser opens terminal.sb.nartc.me with no general Controller credential
    -> short-lived Controller attachment capability
    -> current authenticated Host session
    -> approved Guest PTY or SSH stream
```

The terminal application is isolated from every dashboard and Controller origin
because PTY bytes are Guest-controlled parser input. It receives only a
short-lived capability scoped to one attachment and never receives a general
Controller credential. The terminal gateway never exposes a physical Host shell.

## 16. Private previews

Ocean services may independently listen on the same ports in many VMs:

- Polygraph Remix on guest `127.0.0.1:4204`;
- Nx API/Kotlin on guest `127.0.0.1:4203`;
- Nx Cloud Remix on guest `127.0.0.1:4202`;
- additional watchers and services on declared ports.

The canonical URL encodes the guest port into the hostname:

```text
https://p4204-sbabc123.sb.nartc.me
https://p4203-sbabc123.sb.nartc.me
https://p4204-sbdef456.sb.nartc.me
```

All three arrive on HTTPS port 443 at M5. The gateway extracts the immutable
Sandbox ID and approved guest port, then asks the selected Host over its existing
outbound session to connect to that Sandbox's `127.0.0.1:<port>`. This provides
the desired `<preview tied to this VM>:4204` behavior without exposing guest
port 4204 directly to the tailnet or creating collisions.

Hostname-encoded HTTPS is the only v1 preview URL form.

### Access and DNS

- `sb.nartc.me` is reachable only on the owner's tailnet.
- Cloudflare free DNS can hold wildcard DNS records and DNS-01 validation.
- A public wildcard that returns M5's Tailscale address is acceptable when the
  owner's resolvers allow it. If a router/ISP resolver blocks CGNAT/private
  answers as DNS rebinding protection, configure Tailscale restricted/split DNS
  for `sb.nartc.me` to a tiny authoritative resolver on M5. Cloudflare DNS-01 may
  still provide certificates without making preview traffic public.
- Tailscale Serve terminates HTTPS for the default Controller/dashboard origin
  and proxies to the Controller's loopback listener. TLS for preview, artifact,
  terminal, or separately hosted dashboard origins terminates on their private
  serving machine; in the default deployment that is also M5.
- No VPS or Cloudflare public tunnel is required.
- Guests and Hosts need no inbound public route.
- The Controller accepts Serve identity headers only on its dedicated loopback
  listener, requires the exact configured owner `Tailscale-User-Login`, and is
  protected by a deny-by-default Tailscale grant for the service port. The
  direct-tailnet listener is reserved for authenticated Host sessions and never
  exposes the owner-facing API.
- The Controller has an exact `allowedDashboardOrigins` set of scheme, host, and
  port values. It does not use wildcard origins, suffix matching, or reflected
  arbitrary origins. Local Vite development is an explicit entry, not a bypass.
- For an allowed cross-origin dashboard request, the Controller emits the exact
  matching `Access-Control-Allow-Origin` and `Vary: Origin`, with narrow methods
  and headers and explicit preflight handling. It never emits
  `Access-Control-Allow-Credentials`; unknown origins receive no Controller CORS
  response.
- Dashboard requests carry no application cookie, `Authorization` header, API
  token, or session identifier. Cross-origin fetch explicitly omits credentials,
  and EventSource retains its default non-credentialed mode. Tailscale identity
  is established below HTTP at the private network/Serve boundary.
- Any browser WebSocket endpoint on the Controller API validates the request
  `Origin` against the exact dashboard allowlist; WebSocket security does not
  rely on CORS. The isolated terminal gateway separately requires its terminal
  origin and attachment capability, while Host sessions use their Tailscale
  identity rather than browser-origin policy.
- Preview, artifact, and browser-terminal origins are separate from every
  dashboard and Controller origin and never receive a general Controller
  credential.
- Preview authorization uses the owner's verified tailnet identity or a scoped
  short-lived capability, not anonymous Internet access.
- Artifact and browser-terminal access uses short-lived, resource-scoped
  capabilities rather than general Controller authorization.
- Every browser mutation uses a non-safe HTTP method with
  `Content-Type: application/json` and requires an exact allowed, non-null
  `Origin`. A request with browser fetch-metadata headers but no `Origin` is
  rejected. A non-browser CLI request may omit `Origin` only after its Tailscale
  or trusted-loopback identity has been admitted. Safe `GET`/`HEAD` endpoints
  never mutate state. These rules prevent form-based cross-site mutation without
  inventing a CSRF token, and preview, artifact, or terminal origins never
  receive Controller CORS access.

The preview label format is `p<port>-<compact-sandbox-id>`. It avoids the IDNA
reserved double-hyphen positions produced by forms such as `80--sandbox`, stays
within the 63-byte DNS label limit, and unambiguously uses the immutable Sandbox
ID rather than the WorkOrder ID.

When M5 sleeps, preview URLs are temporarily unavailable even if the VM keeps
running. The same URL works again after the Controller and Host session return.

## 17. Controller disconnect and offline behavior

The acceptance boundary determines what continues:

### Controller-only queued work

The WorkOrder is safe in M5 SQLite but has not been accepted by a Host. It waits
until Controller and Host connectivity return.

### Host-accepted queued or active work

The Host has the complete execution envelope and continues without M5. That
envelope already contains every launch-required resolved input sealed for that
Host:

- start already accepted queued work when a slot opens;
- run the VM, workload, harness, and Host-side credential proxy;
- write logs and artifacts locally;
- append structured events to a bounded durable journal;
- after a confirmed local reboot/process loss, mint and persist a successor
  recovery epoch for the same accepted `continue-existing` attempt before
  restarting its harness;
- apply cancellation or follow-up only after receiving new Controller intent.

While M5 is offline:

- the dashboard, Controller API, preview gateway, and terminal gateway are down;
- new dispatch and follow-up instructions are unavailable;
- live status is not visible from the Controller;
- the Host must not treat missing Controller heartbeats as cancellation;
- Host events replay in sequence after reconnect.

A locked interactive 1Password session during acceptance or a later required
resolution produces the same `needs-secret-unlock` condition used by recovery.
The Host does not acknowledge such work as accepted and then hope an interactive
unlock exists when a VM slot opens.

No Cloudflare Worker or middleman is needed. Such a bridge would add another
credentialed control surface and still could not execute work while every home
machine is powered off. It can be revisited only if dispatching while M5 is
offline becomes a real workflow.

### Three-ticket example

Suppose M5 creates three WorkOrders before it sleeps:

1. A WorkOrder committed only to Controller SQLite remains queued and dispatches
   when M5 wakes.
2. A WorkOrder accepted into m2's durable queue may start when m2 has a slot,
   even while M5 is asleep.
3. A WorkOrder already running on tower keeps computing, writing logs, and
   producing artifacts; its status is replayed when M5 returns.

If only M5 sleeps, Host compute does not stop. If the whole house loses power,
the second item remains queued on disk and the third follows the cold-boot and
harness-recovery flow below.

## 18. Power loss and recovery

Recovery is local, durable, and explicit. It has three layers:

| Layer | Durable state | Recovery |
| --- | --- | --- |
| Control plane | Controller SQLite plus Host event journal | restart and reconcile desired/observed state |
| VM/workspace | Host-local writable disk and runner metadata | adopt or cold-boot disk, then rerun readiness |
| Agent task | harness session files, transcript, WorkOrder, git workspace | native resume or new recovery agent |

### What does not survive

Unexpected power loss kills VM RAM, VMM processes, Docker processes, tests, dev
servers, PTYs, network connections, and unsaved in-memory data. Firecracker
cannot create a snapshot after power is already gone. Only a snapshot produced
by deliberate park can restore process memory.

Filesystem data that was durably written normally survives. Journaled guest and
Host filesystems reduce corruption but cannot promise the last unflushed write.

### Startup reconciliation

The following is a combined logical reconciliation flow, not a requirement that
M5 start first. A Host may perform its local boot-loss proof, disk recovery,
readiness, and authorized successor-epoch launch while the Controller remains
offline. It journals that state for later adoption or fencing. Controller-issued
destroy, fresh retry, superseding launch, and new placement still wait for the
full resync boundary.

1. M5 starts Controller through launchd, acquires the exclusive Controller data
   directory lock, opens SQLite, and creates a fresh random Controller
   incarnation/boot ID. Desired revisions are interpreted only within that
   incarnation. A duplicate process exits before touching control state.
2. Each powered-on Host starts Tailscale and the Host agent through launchd or
   systemd.
3. Host authenticates by its enrolled Tailscale stable node/device ID and sends its Host
   boot ID, first available/last produced/last acknowledged event sequences,
   complete local Sandbox/run/accepted-work inventory, and dependency readiness.
   The current Phase 1 inventory increment scans the union of Host-local Sandbox
   disk and Firecracker runtime directories. For every recognized Sandbox ID it
   reports standalone-disk presence and size, `ready | missing` durable recovery
   metadata, plus `absent | running | stopped` runtime state, persisted
   PID/start-time/executable identity, and whether that identity still matches.
   `ready` means the owner-only `runner.json` beside `disk.raw` strictly decoded
   and matched the Sandbox directory, Host platform and protocol, disk path and
   exact size, immutable Guest and Template revisions, resource contract,
   canonical boot arguments, Guest socket identity, and an available kernel.
   Missing metadata remains honest non-recoverable evidence; malformed,
   incompatible, irregular, or contradictory metadata blocks synchronization.
   The Host runtime also stores the creating kernel boot
   ID and uses it to derive that observation: a record from another Host boot is
   stopped evidence and its stale PID is never inspected or signalled. Invalid
   directory names, irregular disks, corrupt
   runtime metadata, and duplicate IDs block synchronization rather than being
   ignored. Collection is read-only: it does not adopt, boot, stop, or delete a
   VM or disk.
4. On a new Controller incarnation, Controller and Host complete this full
   desired/observed exchange before any destroy, retry, or superseding launch.
   Controller state is never assumed newer merely because it came from SQLite.
   After accepting the matching snapshot, Controller deterministically compares
   its durable, monotonic desired Sandboxes with the Host-local inventory. The
   same desired collection is sent in the following `reconcile` message; Host
   observations never silently become Controller desire. It records one
   `adopt-running`, `cold-boot-disk`, `retain-parked`,
   `preserve-unrecognized`, or `blocked` plan and an explanation per unioned
   Sandbox ID in the same transaction as the inventory and synchronized
   marker. Host-only state is preserved for owner review, contradictions block,
   and this planning step performs no VM or disk mutation. A retained disk is
   necessary but not sufficient for `cold-boot-disk`: that disposition is
   emitted only when the Host also reports validated `runner.json` recovery
   metadata. Missing metadata produces `blocked` rather than a guessed boot.
   The comparison also includes the current placement attempt. A stopped
   Sandbox whose attempt is already `succeeded`, `failed`, or `fenced` is
   reported `blocked` with terminal-attempt evidence rather than advertised as
   `cold-boot-disk`; only nonterminal ownership is eligible for automatic
   recovery.
   A Host-minted recovery epoch is adopted when its accepted attempt remains
   current; if Controller state proves the attempt was explicitly superseded,
   the Host fences that epoch and preserves its disk for inspection.
5. A changed Host boot ID proves old VM processes are gone. The Host also keeps
   a schema-versioned lifecycle marker at `<dataDir>/host-lifecycle.json`. At
   service start it strictly reads the prior boot ID, random service-session ID,
   and `running | clean` phase, then atomically publishes a new `running`
   session. A graceful shutdown may publish `clean` only while its random
   session ID still owns the marker. Corrupt or incompatible markers block Host
   startup rather than being replaced. The initial observation is `unknown`; a
   service restart during the same kernel boot is `same-host-boot`; a changed
   boot after `clean` is `clean-host-restart`; and a changed boot after
   `running` is `unclean-host-restart`—power loss or crash suspected, not
   falsely known. The kernel boot ID remains the proof that old VM processes
   died; the lifecycle marker only classifies how the previous Host session
   ended.
6. Parked Sandboxes remain parked and keep compatible snapshots.
7. Desired-running Sandboxes with existing disks enter `recovering` and cold
   boot.
8. Host verifies filesystem, Guest agent, Init marker, protected inputs,
   Workload, declared services, Host-local dial-back, and SSH. This does not wait
   for M5 preview TLS or a browser flow.
9. The Host closes the previous execution epoch as `interrupted`, then mints and
   durably records a random successor epoch and fresh fencing token for the same
   attempt and workspace. It may do this without M5 only under the accepted
   `continue-existing` policy. Undelivered old-epoch input is marked
   `stale-after-recovery`.
10. Harness adapter resumes its native session or creates a recovery session.
11. Host replays available locally journaled events; Controller deduplicates by
    Host ID, Host boot ID, and sequence. If acknowledged history predates the
    first available sequence, the full snapshot is authoritative for current
    state and the timeline records an explicit history gap.

### Controller restore and incarnation fencing

A Time Machine or explicit nartctl restore may roll SQLite back behind durable
Host state. The restore itself is allowed, but the restored database is not
trusted to issue destructive reconciliation until every connected Host has
completed the new-incarnation inventory handshake.

Host-accepted WorkOrders, Sandboxes, or attempts absent from restored Controller
state are imported into the Recovery inbox as
`unrecognized-after-controller-restore`. They remain stopped or continue under
their already accepted envelope according to their existing local state; the
Controller does not silently destroy them or reuse their IDs. The owner may
adopt, retain, fetch results from, or discard them explicitly.

Because attempt and idempotency identifiers are random and every command carries
the Controller incarnation ID, a restored Controller cannot collide with a newer
payload merely by reusing a database counter. A normal restart intentionally uses
the same full-resync path, keeping restore behavior testable without a special
distributed protocol.

### Harness recovery instruction

If native resume is unavailable, the new agent receives the original WorkOrder
plus a generated instruction equivalent to:

> This workspace was interrupted by a host power loss or crash. Inspect the
> original WorkOrder, git status and diff, local commits, previous transcript,
> logs, artifacts, service state, and test output. Do not assume a command
> completed. Verify remote state before repeating pushes, PR creation,
> deployments, migrations, payments, or other external side effects. Continue
> from the durable workspace and report anything ambiguous.

### Recovery projection

The Recovery inbox reads the owning records rather than maintaining its own
enum. It presents:

- WorkOrder/Sandbox condition `waiting-for-host` when the physical Host has not
  returned;
- execution-epoch state `interrupted` when the old process is confirmed gone;
- Sandbox observed lifecycle `recovering` during disk cold boot/readiness;
- condition `needs-secret-unlock` when a required credential is unavailable;
- condition `needs-ssh-unlock` when the selected Host's configured Git identity
  is unavailable after reboot;
- condition `needs-guest-upgrade` when a retained Guest protocol is incompatible;
- condition `needs-agent-resume` when infrastructure is ready but harness
  recovery needs input;
- condition `needs-attention` when an external side effect is ambiguous;
- condition `recovery-failed` when disk, guest, workload, or session recovery
  fails;
- execution-epoch state `running` when recovered execution is active;
- condition `lost` when the required Host disk is unavailable;
- condition `unrecognized-after-controller-restore` when a Host owns durable work
  absent from the restored Controller database.

There is one mutable source for each fact. The Recovery inbox label is only a
projection with links to its WorkOrder, Sandbox, attempt, and condition evidence.

### Dashboard Recovery inbox

For every unfinished WorkOrder, show:

- last Controller and Host states;
- last durable event and heartbeat;
- disconnect interval and previous/new boot IDs;
- clean versus unclean restart evidence;
- disk, workspace, session, log, and artifact presence;
- filesystem/readiness result;
- last harness action and transcript tail;
- credential readiness without displaying values;
- current automatic action and recommended operator action.

Actions:

- **Continue existing workspace:** cold boot and create a new execution epoch
  and fencing token using the same attempt and disk.
- **Retry fresh:** retain the old disk for inspection and create a new Sandbox
  and attempt from the immutable WorkOrder.
- **Inspect:** mount/boot without starting the harness.
- **Retain:** hold data beyond normal TTL.
- **Discard:** destroy the sensitive disk and apply artifact policy.

CLI equivalents:

The current recovery increment exposes the accepted evidence and deterministic
plan without acting on it:

```sh
nartctl recovery get <host>
```

It returns the Host enrollment together with its current resync state. While a
replacement snapshot is pending, the state says `awaiting-snapshot` and retains
the last accepted restart evidence, observed Sandbox inventory, and explained
per-Sandbox plan. It is read-only and returns not found until that Host has
begun resync. The broader owner actions below remain the intended interface as
their corresponding lifecycle authority is implemented:

```sh
nartctl recovery
nartctl work inspect <id>
nartctl work continue <id>
nartctl work retry <id> --fresh
nartctl work logs <id>
nartctl work discard <id>
```

### Ambiguous Host loss

A Host that is merely unreachable may still be running. Do not automatically
start the same attempt elsewhere. A changed Host boot ID proves its previous
processes died. If the owner explicitly abandons an unreachable attempt and
retries elsewhere, create a new attempt and initial epoch/fencing token. Until
the old Host reconnects, both attempts may execute and may duplicate external
side effects; the dashboard makes the owner acknowledge that risk. On reconnect,
the old Host compares its local epoch/token with current desired state, stops the
superseded autonomous harness, rejects further input, preserves its disk for
inspection, and reports the old epoch and attempt as `fenced` before accepting
more automated work. Fencing stops future local automation after reconciliation;
it cannot undo pushes, deployments, payments, or other side effects already
performed.

### Power restoration

Where supported, configure physical machines to restart after AC power returns
and configure Tailscale, Controller, and Host agents to start automatically. No
generator or UPS is assumed. If a machine does not power itself on, its work
remains `waiting-for-host` until the owner turns it on.

## 19. Durable storage and artifacts

### M5 Controller

Use one SQLite database in the Controller data directory for Hosts,
Environments, Templates, WorkOrders, Sandboxes, AgentRuns, attempts, desired and
observed summaries, idempotency keys, event cursors, and artifact metadata.

Use WAL mode and transactions. Large context blobs and artifacts are files, not
SQLite rows. A normal filesystem/Time Machine backup of the Controller data
directory is sufficient; no replicated database is required. Restoring those
bytes always starts a new Controller incarnation and requires the full Host
inventory handshake described in Section 18 before destructive reconciliation.

### Host

Each Host has one data root, for example:

```text
<data-root>/
  state.sqlite
  images/<compatibility-key>/<prepared-image-id>/
    disk.raw
    manifest.json
  sandboxes/
    <sandbox-id>/
      runner.json
      accepted-work.json
      disk.raw
      snapshots/
      console.log
  runs/
    <attempt-id>/
      events/
      logs/
      artifacts/
      protected.age
```

Use a Host-local SQLite database through a suitable Go driver for accepted work,
observed state, fencing data, capacity, and the event journal. Metadata changes
are transactional; standalone manifests use temporary-file-plus-rename. VM
disks, logs, screenshots, videos, and reports remain ordinary files.

`runner.json` is a bounded, schema-versioned, `0600` recovery envelope published
atomically before the first VM boot. It stores no credential material or
Controller authorization. It records the immutable Sandbox/platform/Guest and
revision identity, requested resources, and exact native runner specification
needed to cold boot the retained writable disk. Host inventory validates the
envelope read-only and fails closed on corruption or incompatibility; actual
adoption and cold-boot execution remain separately authorized reconciliation
steps.

`accepted-work.json` is a separate bounded, schema-versioned, `0600` authority
record published atomically only after the Host accepts that exact WorkOrder,
AgentRun, attempt, Sandbox, and initial execution epoch. Recovery requires both
files: `runner.json` says how the disk can boot, while `accepted-work.json` says
which already accepted execution graph the Host may continue. Neither file may
substitute for the other.

Prepared-image manifests record the pinned base-image digest and the compatibility
and hygiene metadata from Section 8. Prepared images, writable disks, snapshots,
accepted envelopes, and logs/artifacts which may reveal private source or values
are Host-private files. This is ordinary local-machine sensitivity, not a new
remote storage service.

### Artifact presentation boundary

Artifact metadata is safe Controller data; artifact bytes are untrusted Guest
output. The dashboard API returns metadata, names, sizes, declared/detected media
types, digests, and short-lived view/download capabilities. It never serves
arbitrary artifact bytes as executable dashboard-origin content.

M5 exposes artifact bytes through a dedicated origin such as
`https://artifacts.sb.nartc.me`, with no general Controller credential or
Controller CORS access, and a capability scoped to one artifact or explicitly
selected bundle. Artifact responses use
`Referrer-Policy: no-referrer` so the capability is not forwarded while opening
other resources.

V1 presentation is deliberately small:

- `Content-Disposition: attachment` is the default;
- the gateway supplies an allowlisted `Content-Type` from verified/sniffed bytes,
  never trusts only a guest-provided extension, and sends
  `X-Content-Type-Options: nosniff`;
- the dashboard may embed only an explicit inert-media allowlist such as PNG,
  JPEG, WebP, MP4, and WebM, always by URL from the artifact origin;
- HTML, SVG, JavaScript, XML, PDF, and other active or complex document formats
  are download-only in v1 and never render inline on a trusted dashboard origin;
- text artifacts render only through the escaped-text/log path below or download;
  their bytes are never assigned to `innerHTML`.

There is no v1 interactive HTML-report viewer; active reports remain downloads.

### Retention

- automatic pruning never removes a nonterminal WorkOrder, a pinned WorkOrder or
  artifact, or work with any unresolved blocking/attention condition;
- completed/failed work receives a Template or WorkOrder TTL;
- the owner may pin any WorkOrder or artifact;
- destruction removes the sensitive VM disk after confirmation/policy;
- artifacts may outlive the VM disk;
- prepared images are rebuildable Host caches; old unpinned Template/platform
  revisions may be pruned when no live transition needs them, because every
  published Sandbox disk is required to be a standalone copy/reflink rather than
  a backing-file dependent child;
- long power outages receive a recovery grace period so wall-clock TTL does not
  delete evidence immediately at startup.

Commands:

```sh
nartctl artifact list --host tower
nartctl artifact fetch <work-id> <artifact>
nartctl artifact prune --host tower
nartctl artifact prune --all --older-than 14d
nartctl work pin <id>
```

There is no need for S3, content-addressed global storage, or per-work-artifact
checksums in v1. File existence, size, timestamps, and normal disk/error checks
are enough for personal runtime artifacts. GitHub Release downloads and external
base images still require their explicitly pinned integrity checks, and
prepared-image revision metadata prevents booting an obviously incompatible
artifact.

### Disk exhaustion behavior

Admission is not the only disk check. Each Host configures low and critical
free-space watermarks and enforces fixed maximum sizes for guest disks, rotating
logs, journals, and bounded temporary streams.

- below the low watermark, stop accepting/starting new work and run ordinary TTL
  pruning for unpinned terminal work;
- below the critical watermark, stop the Sandbox or builder currently consuming
  unbounded Host-side output, preserve already written files where possible, and
  raise the Host-owned `host-disk-critical` condition rather than letting the
  physical Host fail silently;
- obey the general automatic-pruning protections above even during critical
  pressure;
- report the largest Sandboxes, images, logs, and artifact directories so the
  owner can use the existing prune commands deliberately.

Power loss is recoverable when disks survive. Physical disk failure is different:
only results already copied to M5, pushed to a branch, or backed up elsewhere can
be recovered. Meaningful completed results should therefore be synced back to
M5 promptly.

## 20. Events and logs

Every Host event has:

- Host ID and boot ID;
- monotonically increasing local sequence;
- WorkOrder, Sandbox, AgentRun, attempt, and execution-epoch IDs when applicable;
- event type, timestamp, lifecycle stage, and redacted reason;
- desired-state revision and fencing token metadata where applicable.

The Controller acknowledges the highest contiguous sequence. The Host retains a
bounded journal beyond the acknowledged cursor and reports
`firstAvailableSequence`, `lastProducedSequence`, and
`lastAcknowledgedSequence` on reconnect. It replays the available suffix;
duplicate events are harmless.

If the Controller's cursor is older than `firstAvailableSequence`, the Host does
not imply that replay is complete. It reports `event-history-gap`, sends a full
ObservedSnapshot, and resumes sequencing from the retained boundary. The
Controller records a visible timeline discontinuity while using the snapshot for
current truth. A long M5 outage may therefore lose fine-grained history without
losing the Host's current work or pretending the missing history never existed.

Logs have two forms:

- bounded live chunks for streams and dashboard display;
- complete rotating files on the Host for retained inspection.

Guest output uses two rendering policies:

- **structured logs, transcript tails, and timeline text:** render through text
  nodes/escaped text. An optional ANSI renderer may allow only bounded printable
  text, newlines/tabs, and reviewed SGR color/style sequences. It strips or
  visibly escapes other control bytes and CSI/OSC/DCS/APC/PM/SOS sequences;
- **interactive PTY:** render only in the separate browser-terminal origin using
  the reviewed terminal emulator. Necessary terminal movement/style sequences
  remain available for TUIs, but browser-affecting features are disabled:
  clipboard reads/writes such as OSC 52, title/notification side effects,
  automatic navigation, and unreviewed custom parser hooks. OSC 8 hyperlinks are
  inert until an explicit owner click through a handler which exposes and
  validates the target. String/control payloads, scrollback, and parser input are
  bounded.

The raw retained log remains downloadable for diagnosis; sanitizing its display
does not rewrite the evidence stored on the Host.

Redaction uses exact known values and common encoding variants where practical,
but remains best effort. The dashboard never offers a raw secret display.

The WorkOrder timeline should make infrastructure stages, harness actions,
preview publication, artifact creation, cancellation, disconnection, reboot,
and recovery visible without requiring SSH.

When configured, the Controller may export its redacted structured logs, spans,
and metrics through OTLP. Export uses bounded buffering and failure/backoff
behavior that cannot block Controller workflows or grow local state without
limit. Resolved secret values, protected input bytes, Guest environment files,
and raw artifact contents are never telemetry attributes. With OTLP disabled or
the collector offline, the only loss is external visibility; local operation and
the retained evidence above continue unchanged.

## 21. Dashboard information architecture

### Home

- active and queued work;
- Host availability and active-slot usage;
- work needing attention or recovery;
- quick Start work button.

### Start work

- Manual and Assisted tabs;
- instruction textarea;
- Host cards with compatibility, capacity, prepared-image, and missing-dependency
  explanations;
- Template picker plus compatible Environment/platform information;
- parsed environment variable names and masked secret/reference status;
- preserved SSH remote, pinned-host-key status, selected SSH identity name/scope,
  and a warning when the Host identity is broader than the repository;
- per-work overrides and the revision/duplicate choices above;
- harness/autonomy and preview ports;
- immutable review before Send.

### Work detail

- current state and progress stage;
- instruction/context summary;
- exact Host, Environment revision, Template revision, Sandbox, attempt, and
  execution epoch;
- structured timeline and live logs;
- terminal/Herdr/SSH attachment;
- preview links;
- on-demand **Verify previews** action and its latest result;
- explicitly returned tool results and reports;
- screenshots and videos embedded only from the isolated artifact origin, plus
  download links for reports and other artifacts;
- follow-up, interrupt, cancel, park, continue, retry, retain, and destroy.

### Hosts

- m2/tower status, boot ID, last seen, runner, resources, active limits, queue,
  disks, prepared images, dependencies, and cordon toggle;
- configured Git SSH identity display name, public fingerprint, availability,
  and `needs-ssh-unlock` state without exposing its path or private material;
- enrolled Tailscale stable node/device ID plus distinct cordon, uncordon, and revoke/
  un-enroll actions;
- actionable errors that tell the owner what to install or unlock.

### Environments

- immutable reusable base revisions and platform variants;
- pinned base-image source/digest and shared toolchain inputs;
- Host preparation/cache status and compatibility evidence.

### Templates

- owner-authored Templates and immutable revision histories;
- selected Environment revision and repository identity;
- SSH remote, allowed Git hosts, pinned `known_hosts`, and Prepare/runtime Git
  requirements;
- Prepare and Host-local/preview qualification status;
- runtime/environment inputs;
- workload/readiness and preview defaults;
- create-revision and duplicate flows.

### Recovery

The Recovery inbox described above. It is first-class, not buried in generic
failure logs.

The iPhone layout must support quick submission, status, logs, previews,
cancellation, follow-up, and recovery choices. Full terminal ergonomics may
remain better on M5.

## 22. CLI surface

A coherent initial CLI:

```text
nartctl host list|show|enroll|unenroll|cordon|uncordon|reconcile
nartctl environment list|show|create-revision|prepare|prune
nartctl template list|show|create-revision|duplicate|prepare|qualify-preview
nartctl work submit|list|show|wait|follow-up|cancel|park|continue|retry|discard|pin|re-resolve-secrets|verify-previews
nartctl work attach|ssh|logs|previews|artifacts
nartctl recovery
nartctl artifact list|fetch|prune
```

Requirements:

- human output by default and stable `--json` output;
- JSON mode reserves stdout for one schema-versioned result stream/document and
  sends diagnostics and progress to stderr;
- immutable IDs accepted everywhere, names resolved once;
- waits use monotonic local deadlines and never mutate work merely because the
  CLI timed out;
- `submit` accepts file, stdin, flags, and generated requests; `--repo <path>`
  packages the exact tracked git state while ignored/untracked files require
  explicit selection;
- commands are safe for Pi and other harnesses to invoke;
- destructive actions identify exact targets and report whether retained data
  can be recovered.

### Host-local diagnostic surface

Execution Hosts install only their released `nartctl-host` Go binary, not the
Effect/Node `nartctl` CLI. The same binary supports:

```text
nartctl-host version
nartctl-host status [--json]
nartctl-host doctor [--json]
nartctl-host inventory [--json]
```

These commands inspect installed version/build metadata, service/session state,
Host configuration and prerequisites, capacity/watermarks, local SQLite state,
accepted work, processes, disks, prepared images, Sandboxes, and retained
artifacts. They operate directly on Host-local state, honor normal OS file
permissions, redact protected values and artifact contents, and remain available
when the Controller is asleep or unreachable.

They are intentionally read-only. They cannot submit or cancel WorkOrders,
change placement, cordon/unenroll a Host, prune or destroy data, mint arbitrary
epochs, alter Controller desired state, or execute a Host shell. Global/operator
actions remain `nartctl` commands on M5 or dashboard actions. An owner already
SSHed into a Host may SSH to M5 for those commands; granting the Host device
access to the owner-facing Controller API is not part of this convenience.

## 23. Security posture

This security posture implements the personal-project trust boundary in Section
0. It is not a SaaS, tenant, customer, or public-abuse security model. Trusted
infrastructure is authenticated and recoverable; authorized-but-untrusted Guest
workloads are contained so they can run autonomously without repeated approval.

Personal does not mean unauthenticated. Minimum controls:

1. Controller and every configured dashboard origin are reachable only through
   the owner's private/tailnet path. Tailscale authenticates each Controller API
   connection, and the Controller admits only the configured owner identity; no
   application login or session is created.
2. Hosts enroll deliberately; every outbound session is authenticated against
   the enrolled Tailscale stable node/device ID, and un-enrollment is distinct from
   scheduling cordon.
3. Protocol frames have size, timeout, concurrency, and backpressure bounds.
4. Guest identity and stream routing are tied to immutable Sandbox IDs; guests
   cannot choose Host filesystem paths or another guest's stream.
5. Guests cannot reach the Host, LAN, tailnet, metadata ranges, or peer guests
   except through declared Host services. Each platform reports whether this
   isolation has passed live negative tests; a friendly runner name is not proof.
6. Project scripts run only in VMs. The Host runs reviewed infrastructure code.
7. Dashboard, Controller, preview, artifact, and browser-terminal origins remain
   isolated. The dashboard sends no general API credential. Non-credentialed
   CORS and dashboard-facing WebSocket upgrades accept only exact allowed
   dashboard origins; browser mutations additionally require JSON, an unsafe
   HTTP method, and an exact non-null Origin. Safe reads never mutate state.
8. VMM process adoption verifies more than a PID to avoid PID-reuse mistakes.
9. Automated execution epochs use fresh fencing tokens.
10. Raw secret delivery to an authorized-but-untrusted Guest is an explicit
    capability grant, and sensitive disks are retained only as long as useful.
11. Egress restriction is a per-Template/operator capability, not a fake promise
    that makes a secret safe from its own workload.
12. Logs and UI apply best-effort redaction and never intentionally serialize
    resolved values into Controller records.
13. Serve identity headers authenticate remote dashboard/CLI API requests;
    loopback admission covers the local M5 CLI; Host-session `WhoIs`
    authenticates enrolled physical nodes. Malicious software already
    controlling M5 or another device deliberately permitted by the Controller
    grant is out of scope; suspected compromise triggers
    stop/revoke/wipe/rebuild. Application keys or mTLS are added only if the
    owner later changes this trust model.
14. Guest-produced artifacts, logs, transcripts, preview responses, and PTY
    bytes remain untrusted at presentation time. Active artifacts never execute
    on any trusted dashboard origin, ordinary text is escaped, and terminal
    controls are limited at the isolated browser-terminal boundary.
15. Host-local `nartctl-host` diagnostics are read-only views over trusted local
    state. They do not reuse the owner-facing Controller CLI, grant a Host user
    API authority, or become an arbitrary Host command surface.
16. SSH Git uses the selected physical Host's configured identity through a
    per-subject, per-epoch relay plus pinned Template `known_hosts`, never a
    copied Guest private key or forwarding of M5's live agent. This prevents key
    extraction but not authorized signing misuse by the Guest; separate m2 and
    tower keys, relay lifetime, and network policy contain the capability without
    pretending an account-level GitHub key is repository-scoped.

Normal SSH is for Guest access and physical Host administration by the owner.
The nartctl API does not become an arbitrary Host command executor.

This deliberately treats any trusted local process on M5, and any non-browser
client on a Tailscale device explicitly permitted by the Controller grant, as
able to operate nartctl. A random website loaded in the owner's browser is not
trusted: exact CORS, Origin/fetch-metadata checks, JSON-only mutations, and safe
GET semantics contain that browser threat. Every permitted owner device has the
same operator authority; read-only roles are out of scope.

## 24. Protocol shape

The v1 wire encoding is versioned JSON validated by Effect Schema and strict Go
decoders. Its semantics are fixed:

```text
ControllerHello
    authenticated Controller Tailscale stable node/device ID, incarnationId,
    protocolVersion, agentVersion

HostHello
    Host ID, authenticated Tailscale stable node/device ID, bootId, protocolVersion,
    agentVersion, platform, capacity, dependencies, Git SSH identity public
    fingerprint/readiness, firstAvailableSequence, lastProducedSequence,
    lastAcknowledgedSequence

DesiredState
    Controller incarnation ID, mode (`inventory` or `reconcile`), revision,
    accepted WorkOrders, Sandbox desired states, AgentRun intents, current
    execution epochs/fencing tokens, cancellations, input-envelope references

ObservedSnapshot
    complete accepted-work/local inventory, structured Host-local Sandbox disk
    and PID-reuse-safe process evidence, Host restart classification and prior
    boot ID when known, lifecycle/readiness,
    attempts/execution epochs/fencing tokens, capacity

GuestHello
    Sandbox ID, Guest boot ID, protocolVersion, agentVersion,
    prepared-image revision, configured revision

GuestCommandRequest
    random request ID, Sandbox ID, nonempty argv, optional absolute working
    directory, explicit environment overlay, timeout, output-byte bound

GuestCommandOutput
    request/Sandbox IDs, one-based sequence shared across stdout and stderr,
    stream name, nonempty base64 bytes

GuestCommandResult
    request/Sandbox IDs, exit code, optional signal, timeout and truncation
    outcomes

HostEvent
    local sequence, Host boot ID, Controller incarnation ID, subject IDs, type,
    timestamp, reason, redacted data

InputIntent
    random input ID, WorkOrder ID, target attempt ID, execution epoch ID,
    fencing token, per-epoch sequence, payload digest and body

DialRequest
    immutable Sandbox ID, approved service/port, scoped stream ID

SshAgentOpen
    subject kind/ID (Sandbox attempt or Prepare attempt), optional execution
    epoch ID/fencing token, Host Git identity fingerprint/config revision,
    bounded agent-protocol stream ID
```

Controller desired state is revisioned within a process incarnation. An
`inventory` message has revision zero and no actionable intents; it requests a
complete observed snapshot without authorizing mutation. A `reconcile` message
may carry actionable desired state only after the Controller has accepted the
matching Host/boot snapshot. A changed incarnation requires this full resync
before destructive reconciliation. The Controller transactionally replaces its
last accepted Host-local Sandbox inventory only when the snapshot boot and
incarnation match the active session. From that accepted evidence it also
transactionally records read-only, explained Sandbox recovery dispositions tied
to the same boot and incarnation. Protocol version 6 carries the complete
WorkOrder, AgentRun, placement-attempt, Sandbox, and ordered execution-epoch
ownership graph in both directions. Controller creates an initial graph in one
SQLite transaction. A Host may report or recover only a graph it previously
accepted into the owner-only `accepted-work.json` beside that Sandbox disk;
`runner.json`, Controller desire, or an unknown Host-local disk cannot fabricate
acceptance. For an accepted `continue-existing` graph, the Host persists an
interrupted parent plus one random successor epoch and fresh fencing token for
the current Host boot before cold-booting the exact retained runner envelope.
Controller adopts that one successor transactionally when all immutable
identities and state transitions agree, makes replay idempotent, and preserves
unknown Host-local accepted work without silently importing it.

Protocol version 7 adds the first production launch/result path for that graph.
The loopback owner API and `nartctl work submit <file>` create the WorkOrder,
singleton AgentRun, initial attempt, Sandbox, Controller-minted epoch, and
immutable launch intent in one SQLite transaction. After synchronization, the
Controller sends the launch only to the Host that owns the selected successful
base-image build. The Host clones the standalone disk and writes `runner.json`
and the complete owner-only `accepted-work.json` before starting Firecracker.
It then validates Guest identity, executes the bounded reviewed command,
persists terminal command evidence beside the Sandbox, and reports that result
through desired-state reconciliation. `nartctl work get <id>` reads the same
Controller projection. Repeated desired state or Controller reads replay the
immutable result without launching a second VM or command.

Protocol version 8 adds the first exact repository-context step without
claiming that private Git networking or the coding harness is complete. A
WorkOrder submission names a reviewed local Git bundle, and the CLI reads that
file relative to the request, bounds it to 4 MiB, and sends its exact size,
SHA-256 digest, and base64 bytes to the loopback Controller. The Controller
validates the SSH origin, exact base commit, bytes, size, and digest before
atomically storing them in the immutable launch. Owner-facing submit/get
responses intentionally omit the bundle bytes and return only repository,
commit, digest, size, and workspace evidence.

Before the reviewed workload runs, the Host asks the Guest to verify the bundle
inside a private bare repository, clone it into `/workspace`, check out the
exact base commit, and restore the submitted SSH origin. The Guest durably
records `.nartctl/repository.json`; the Host records the matching
materialization evidence in `accepted-work.json` before advancing to the
workload. Exact replay verifies the marker, commit object, and origin but does
not reset later writable checkout changes. The Guest removes its transient
bundle after publication. This slice is deliberately networkless: the selected
base image must already contain Git. Protocol version 10 then adds bounded Host
SSH-agent protocol access to the production WorkOrder command path without
mounting either the raw owner socket or the filtered Host socket into the VM.
For the current running attempt and execution epoch, the Guest creates
`/run/nartctl/ssh-agent.sock`, correlates each nonempty packet (at most 256 KiB)
over the authenticated Guest channel, and removes the socket when the command
ends. The Host forwards only to its configured filtered identity. This proves
subject-scoped signer transport; GitHub fetch/push still requires the separately
qualified Guest network policy and pinned `known_hosts`. Template
Init/readiness, protected inputs, and Pi remain later capabilities.

The first shared network-policy substrate now exists without claiming that a
Guest network is qualified. It snapshots Linux interface addresses, directly
connected and router-advertised prefixes, and gateways through bounded
iproute2 JSON; combines those facts with Host control addresses, peer-Guest
prefixes, configured public hairpin aliases, and Template-denied prefixes; and
rejects the complete destination set in the NetworkBackend contract. Its TCP
dial boundary resolves each hostname at connection time, authorizes every DNS
answer before opening a socket, and passes only an exact numeric endpoint to
the underlying dialer. This closes the policy and DNS-rebinding seam in normal
tests. The native implementation described below now realizes the TAP and
packet boundary, but `privateNetworkIsolation` remains `unproven` until
production wiring and the live negative/positive matrix pass.

The Firecracker runtime now also has the compatibility-safe activation seam
for that future native backend. For a Sandbox UUID it deterministically derives
one platform-v1 TAP name, locally administered Guest MAC, and Host/Guest `/30`
inside `198.18.0.0/15`. When an injected network manager is present, the runtime
sets up that identity before starting the VMM, passes the TAP and MAC to the
Firecracker API before `InstanceStart`, and appends the matching static Guest
IPv4 kernel configuration. Failed launches clean up partially established Host
state; cold boot reapplies the same identity idempotently; destroy removes it.
Protocol version 11 injects the unprivileged helper client into the production
Host, so normal WorkOrders set up the TAP and nftables boundary before starting
Firecracker. `privateNetworkIsolation` remains `unproven` until the live
qualification matrix succeeds.
The narrow privilege boundary exists as a separate `nartctl-host
network-helper` service mode. Its mode-0600
Unix socket accepts only a closed, bounded `probe`, `setup`, or `cleanup`
request naming a random Sandbox UUID; both sides independently derive the
platform network identity. The supervised helper process alone receives
`CAP_NET_ADMIN` and `/dev/net/tun`, while the main Host remains unprivileged.
Its Linux backend enables forwarding at helper startup, validates all live link
and address facts before mutation, and accepts an existing TAP only when its
type and `nartctl:<Sandbox UUID>` ownership alias match. Setup creates the TAP,
assigns the deterministic Host `/30`, and atomically replaces per-Sandbox
nftables filter and NAT tables. The rules drop Guest access to the physical
Host, all IPv6, special-use/metadata/private/Tailscale/peer ranges, and the live
Host's addresses, on-link prefixes, and gateways before accepting and
masquerading remaining IPv4 egress. Failure rolls back a newly created TAP;
cleanup is idempotent and refuses to mutate a link it cannot prove it owns.

The matching Guest boot contract atomically publishes public resolvers and the
GitHub-published Ed25519 host key. A relay-enabled command force-selects batch
OpenSSH, strict host-key checking, that pinned file, and no ambient fallback.
This is a deliberately narrow GitHub platform-v1 bootstrap, not the final
Template-provided allowed-host/`known_hosts` model. The production Host now
requires the helper's closed probe for readiness, advertises that dependency in
`HostHello`, injects the client into Firecracker, and exposes
`nartctl-host network-status --json`. The helper service alone retains
`CAP_NET_ADMIN` and `/dev/net/tun`; the main Host unit has neither. The
documented live isolation matrix remains mandatory before any
`privateNetworkIsolation: ready` claim.

The current native recovery action opens the identity-bound Firecracker vsock
listener before cold boot, durably records `waiting-for-guest-agent`, and then
accepts only a `GuestHello` whose Sandbox, Guest release, prepared-image
revision, and configured-Template revision agree with the retained recovery
envelope. The first validated Guest boot ID is captured as observation. A
validated connection is retained by the running Host process and the Sandbox
advances to `configuring-guest`; an identity mismatch or handshake deadline
fails the recovery and stops the VM. This proves durable fencing, Firecracker
cold boot, and Guest reconnect. At the protocol-version-7 boundary, the Host
writes the initial acceptance and runs one credentialless infrastructure
workload; protocol version 8 then adds the bounded repository materialization
described above. Template Init/readiness, protected inputs, HarnessSession
execution/resume, superseded-harness termination, VMM adoption, and destructive
recovery actions remain later increments. Host operations and input intents are
idempotent. Host events are sequenced,
acknowledged, and honest about retained-history gaps. Execution epochs are
fenced, and a superseded local harness is terminated on reconnect. Guest protocol
compatibility is checked before project execution. These small rules handle
Controller restart or restore, lost acknowledgements, reconnect, and power
failure without introducing a distributed database.

Guest command requests are Guest-scoped lifecycle messages, not an arbitrary
physical-Host command API. A request permits at most 3,600 seconds and 16 MiB of
combined stdout/stderr; each ordered output frame carries at most 64 KiB before
base64 encoding. Missing fields, unknown fields, subject mismatches, sequence
gaps, invalid environment entries, oversized frames, and noncanonical stream
names fail closed.

An SSH-agent stream is accepted only for the current Sandbox attempt/epoch or
active Prepare attempt and the selected Host's configured identity. Recovery closes the old
stream before exposing a new socket. Agent frames use the same size, concurrency,
timeout, and backpressure bounds as other Guest-controlled streams.

Epoch minting is asymmetric: Controller creates the initial epoch for every new
attempt; a Host may create only a persisted successor recovery epoch for its own
already accepted `continue-existing` attempt. The Host reports the parent epoch
and Host boot ID in its snapshot/event stream. Controller adopts the successor
when that attempt remains current and otherwise fences it.

## 25. Implementation sequence

Each phase ends with a real operator path and a recovery test.

### Phase 0 — clean repository and contracts

- Create a new nartctl repository outside the abandoned `sandbox/` tree.
- Establish Effect TypeScript, Go, Solid, formatting, tests, and protocol fixture
  layout.
- Pin the Effect source checkout as a Git submodule and establish the immutable
  exact-tag GitHub Release pipeline for every supported binary target.
- Define Effect Schemas/domain contracts for Host, Environment, Template,
  WorkOrder, Sandbox, AgentRun, attempt, execution epoch, condition, event,
  artifact, and recovery.
- Define the exact one-to-one WorkOrder/AgentRun and one-to-many
  AgentRun/attempt/epoch relationships, random IDs, state ownership and derived
  blocking, Controller singleton lock/incarnation/full-resync,
  system-Tailscale Host identity, event-gap, Guest compatibility, asymmetric
  epoch minting/fencing, and durable input contracts before runner-specific work
  depends on them.
- Implement a fake runner only inside deterministic tests.

### Phase 1 — real Firecracker vertical slice on tower

- Use Altan's proven behavior as the reference.
- From M5, install the exact Linux AMD64 Host, Guest, image-builder, and pinned
  Firecracker-kernel assets
  from an immutable GitHub Release through
  `mise run install:host -- tower <tag>`; prove corrupt, mismatched, and
  mutable/latest inputs are rejected and the previous Host binary, configuration,
  and loaded builder identity remain rollback-capable.
- Enroll tower and maintain an authenticated outbound session.
- Bind enrollment to tower's Tailscale stable node/device ID and prove un-enrollment and
  stolen-node rejection.
- Register the reviewed immutable AMD64 Environment revision on the Controller,
  request its base image through the loopback owner API, and reconcile that
  request over Tower's authenticated desired/observed Host session.
- Through Tower's qualified rootless Docker engine, materialize the pinned AMD64
  OCI base with the installed networkless builder, prepare/clone the resulting
  simple image, boot Firecracker with the installed pinned kernel, handshake with
  Guest agent, run the fixed persistence command, stream its bounded output,
  cold boot the same disk with a different Guest boot ID, read the retained
  marker, and destroy it.
- Delete the prepared source after cloning and prove the retained standalone
  Sandbox still boots before implementing prepared-image pruning.
- **First-WorkOrder gate:** before adding any further recovery behavior, submit
  one credentialless WorkOrder through `nartctl`, atomically record and place its
  ownership graph on Tower, durably write the complete Host acceptance before
  acknowledging it, clone and boot its Sandbox, execute one bounded reviewed
  workload through the Guest protocol, persist the terminal evidence, and read
  the same result back through the Controller API and CLI. This is the first
  production writer for `accepted-work.json`; it must not be implemented as a
  `SandboxExercise` alias.
- After that gate works, prove Host reboot detection, Controller restart/restore
  full resync, process adoption, disk retention, Guest compatibility, and
  readiness against the real accepted WorkOrder path. Recovery prototypes may
  establish contracts before this point, but they do not advance beyond what
  the launch path can produce and exercise.
- After the real WorkOrder and recovery boundaries are proven, add one bounded
  exact-repository materialization step: Controller-validated Git bundle input,
  Guest verification and exact checkout under `/workspace`, durable Host
  evidence, and idempotent replay that preserves subsequent writable changes.
  This is the bridge into Environment/Template and coding-harness work; it does
  not substitute for the Host SSH relay or claim arbitrary network clone.
- Add a least-privilege Firecracker network boundary: an unprivileged Host
  client, a separately supervised `CAP_NET_ADMIN` helper, deterministic TAP
  identity, and per-Sandbox nftables forwarding/NAT policy. Require the helper
  for Host readiness, publish a stable operator status, and qualify the exact
  production path with positive DNS/GitHub SSH plus controlled negative Host,
  router, LAN, tailnet, and peer-Guest canaries before reporting private network
  isolation as ready.

### Phase 2 — real vfkit vertical slice on m2

- Implement the same PlatformRuntime and GuestTransport contracts with vfkit/VZ.
- From M5, install the exact Darwin ARM64 Host, Linux ARM64 Guest, and Linux
  ARM64 image-builder assets through `mise run install:host -- m2 <tag>`, using
  the same verified GitHub Release and SSH-staging path as tower.
- Through m2's qualified Docker Desktop engine, build the pinned native ARM64
  base disk, boot ARM64 Linux, run the same Guest agent fixture, stream logs,
  cold boot the disk, and destroy it.
- Use vfkit file-handle/Unix-socket networking plus the userspace policy boundary;
  prove allowed Internet/proxy traffic and denied Host/LAN/tailnet/peer traffic.
- Measure resources and decide initial `maxVMs` from evidence.

### Phase 3 — Environment and Template preparation

- Build prepared images through disposable builder VMs.
- Add immutable platform variants and strict compatibility keys; prove a changed
  Guest/platform revision deliberately creates a new prepared image.
- Extend the protocol-10 command-scoped Host SSH-agent relay through Prepare and
  the qualified Guest network path for private Git fetch/push. Add proxy-header
  registry credentials, pinned base-image/`known_hosts` verification, Host
  identity readiness, scrub/canary checks, and atomic image manifest
  publication.
- Implement Init marker, Workload, readiness, and Host filesystem layout.
- Consume the already-proven bounded WorkOrder repository materialization
  contract rather than redefining source transport during Prepare.

### Phase 4 — Pi-compatible autonomous coding work

- Extend the Phase 1 WorkOrder path with repository context transport from M5,
  Template-controlled Init/Workload commands, and the real coding harness.
- Launch Pi or the selected first harness inside the VM in its autonomous mode.
- Return logs, artifacts, terminal access, and previews while Pi, Plannotator,
  Polygraph, Git, or another owner-selected tool owns any commit, push,
  pull-request, or review operation through the preserved SSH remote.
- Implement HarnessSession persistence, durable/idempotent follow-up, attach,
  per-epoch fencing termination, stale-after-recovery input handling, and
  recovery.

### Phase 5 — Ocean Template and trusted secret delivery

- Implement the Ocean Template on the generic Environment and runtime-input
  contracts.
- Resolve declared sources on the Host and produce final guest `env.override`.
- Validate the selected Host's configured Git SSH identity before launch and
  expose the subject-scoped Guest agent socket without copying the key into the
  WorkOrder or VM.
- Reuse Altan's useful setup/proxy behaviors without installing `op` in the VM.
- Inject Ocean's public preview-origin variables while preserving internal
  localhost service addresses.
- Prove Host-local Ocean readiness with M5 unavailable. Separately qualify each
  compatible Template/platform revision by exercising the actual cooperating
  applications, callbacks/metadata, and browser behavior through private preview
  URLs while M5 is online.
- Test best-effort redaction, sensitive retention, and secret recovery.

### Phase 6 — Solid dashboard and private access

- Implement an owner Operations flow over the existing Controller APIs:
  Environment revision creation/import, exact base-image build requests,
  WorkOrder submission, Host/Sandbox inspection, and constrained recovery
  actions. Preserve every CLI safety boundary and immutable identity.
- Add durable progress and history views for image builds, WorkOrders,
  placement attempts, Sandbox lifecycle, and recovery. Combine decoded
  snapshots with sequenced live events; survive refresh/reconnect/Controller
  restart, represent blocked and failed states honestly, and never fabricate a
  percentage when the backend reports only stages.
- Implement Manual and Assisted Start work with deterministic eligibility,
  schema-validated recommendations, and owner confirmation.
- Add Environment, Template, Host, Work detail, and Recovery views, including
  Template revision and duplication flows.
- Add private preview gateway and normal SSH/nartctl attachment.
- Add the isolated artifact gateway with download-first handling and explicitly
  allowlisted inert inline media.
- Add escaped structured-output rendering and the browser terminal on its own
  scoped-capability origin after SSH is reliable.
- Verify iPhone layouts over Tailscale.

### Phase 7 — hardening and quality of life

- Capacity races, journal-overflow snapshots/gap markers, disk watermarks,
  artifact pruning, automatic startup, and repeated backup/restore exercises.
- Herdr adapter and additional harnesses.
- Optional stricter egress profiles where they provide real value.

## 26. Verification gates

### Domain and protocol

- Effect service tests with fake clock, storage, Host sessions, and test runner;
- TypeScript/Go conformance fixtures;
- immutable Environment/Template revision tests prove edits create new revisions,
  duplication creates a new Template identity, and accepted WorkOrders retain
  their original revisions;
- exclusive Controller lock tests proving a second process cannot open the same
  control data directory;
- idempotent dispatch and lost-acknowledgement tests;
- Controller incarnation change and restore-from-older-backup full-resync tests;
- random-ID collision/non-reuse fixtures;
- Tailscale stable node/device ID binding, wrong-node rejection, un-enrollment, and cordon
  versus revocation tests;
- per-epoch fencing/token rotation, superseded-local-harness termination, and
  stale desired-state/event tests;
- one AgentRun per WorkOrder, ordered attempt ownership, and intentional rerun as
  a new WorkOrder;
- Host mints and persists a successor recovery epoch while Controller is offline;
  Controller later adopts it when current or fences it when superseded;
- old-epoch undelivered input becomes `stale-after-recovery` and is not applied
  to the new harness;
- WorkOrder `blocked` derives from unresolved blocking conditions, and
  `host-disk-critical` is owned by the affected Host;
- Guest protocol compatibility and incompatible retained-disk tests;
- durable follow-up duplicate, reconnect, late, fenced, and terminal tests;
- bounded-journal overflow, snapshot resync, and visible history-gap tests;
- bounded frames, logs, streams, and backpressure tests.
- OTLP-disabled and collector-unavailable tests prove export cannot block or fail
  work, while a loopback collector fixture verifies redaction, bounded buffering,
  and stable service/WorkOrder/Host correlation attributes.

### Release distribution

- publishing is an explicit owner action on the current exact `main` commit;
  the owner selects a patch, minor, or major increment and automation creates
  the version tag only after source and assets pass verification;
- every supported OS/architecture asset is produced from the same tagged commit;
- deterministic release notes group every commit since the prior version and
  link the full comparison, including direct-to-`main` work without a pull
  request;
- the M5 installer rejects a release unless the REST response has the exact tag,
  `immutable: true`, exact asset name, expected size, and a `sha256:` digest that
  matches the downloaded exact-tag asset;
- a missing, corrupt, wrong-platform, wrong-tag, or mutable/latest asset is
  rejected before installation;
- the Host-install path proves M5 stages the verified Host, Guest, and matching
  image-builder bytes over SSH without installing GitHub CLI or a GitHub release
  credential on either Host;
- failed service restart or protocol handshake restores the previous Host binary
  and reports the attempted version.

### Live platform

- tower-labelled Firecracker/KVM tests on Linux hardware;
- m2-labelled vfkit/VZ tests on Apple Silicon;
- fresh boot, cold boot, deliberate park where supported, incompatible snapshot
  fallback, destroy, and disk cleanup;
- standalone copy/reflink clone survival after its prepared source is deleted;
- actual physical Host reboot and unclean shutdown recovery exercises;
- Host process identity/PID-reuse tests;
- Linux and macOS guest isolation from Host/LAN/tailnet/peer guests, including
  DNS names which resolve to denied addresses and globally scoped IPv6 addresses
  from directly connected LAN prefixes;
- off-link RFC 4193 ULA (`fc00::/7`) denial even when the prefix is absent from
  the Host's directly connected routes;
- controlled home-WAN NAT-hairpin denial when that router path is configured;
- allowed Internet and declared Host-proxy traffic on both runners;
- Host disk low/critical watermark behavior.
- `nartctl-host version|status|doctor|inventory` returns stable human/JSON output
  on Linux and macOS with M5 unavailable; before/after state digests prove every
  diagnostic command is read-only and OS permission failures are explicit.

### Work and recovery

- Ocean prepared-image tests build separate AMD64/Firecracker and ARM64/vfkit
  candidates, record their warm commits/digests, clone standalone Sandbox disks,
  and prove exact WorkOrder commits/bundles/patches replace the warm source;
- an Ocean lockfile change reconciles dependencies in Sandbox Init without
  forcing a prepared-image rebuild, while a Template/base/Guest/platform change
  invalidates compatibility and requires Prepare;
- prepared-image refresh, failed hygiene, preference switching, pruning, and
  continued operation of existing standalone Sandbox clones are exercised;
- Controller restart while Host continues work;
- Host disconnect with offline event replay;
- Controller-only queued versus Host-accepted queued behavior;
- interactive-secret WorkOrder acceptance before M5 sleeps, plus locked-session
  `needs-secret-unlock` before first launch;
- whole-house-style restart with scheduled, queued, and active WorkOrders;
- recovered attempts rotate execution epoch/token without replaying stale input;
- native harness resume and recovery-agent fallback;
- ambiguous remote side-effect prompts;
- lost Host disk and fresh retry;
- prune grace period after a long outage;
- automatic prune refuses nonterminal, pinned, and open blocking/attention work.

### Ocean and secrets

- use redacted canary values, never production secret output;
- all declared env variable names survive materialization;
- the VM has no 1Password dependency;
- built-in-vault interactive behavior and eligible service-account vault behavior;
- interactive acceptance followed by locked 1Password/M5 sleep continues from
  the sealed envelope, while unattended acceptance reports references that need
  an eligible service-account vault;
- an explicitly selected ignored local input is always snapshotted, and later
  edits to its source path do not mutate accepted work;
- final literal environment file supports cold-boot recovery;
- Host-proxy credentials recover or enter `needs-secret-unlock`;
- generated test keys and a loopback SSH Git server prove clone/fetch/push use
  the preserved SSH remote, enforce pinned host keys, and never write private-key
  bytes into the Guest or prepared image;
- Host-identity relay tests expose only the configured identity, reject the wrong
  Sandbox/epoch, terminate the old relay on recovery, recreate it from the
  Host-local key file or selected local-agent identity, report
  `needs-ssh-unlock` when that identity is unavailable, and make Host-wide key
  capability warnings visible;
- resolved-envelope pinning and explicit secret re-resolution;
- values are absent from Controller events, normal logs, and dashboard payloads;
- Prepare proxy use, credential-canary rejection, hygiene checks, and private-image
  metadata;
- sensitive disk destruction and retention behavior is verified;
- Ocean's 4202/4203/4204 public origins are injected while internal localhost
  addresses remain local;
- Host-local Ocean readiness succeeds while M5 is unavailable;
- Template/platform preview qualification and on-demand Sandbox verification run
  the end-to-end Ocean browser flow, redirects, callback/metadata URLs, and
  CORS/cookie behavior through the three private origins without controlling
  Sandbox readiness.

### User surfaces

- manual and LLM-assisted dashboard submission, with fallback to deterministic
  placement when the advisor is unavailable or invalid;
- assisted-placement fixtures prove that secrets/protected inputs are absent,
  ineligible candidates cannot be restored by the LLM, and submission still
  requires owner confirmation;
- per-work Template overlays, saved immutable revisions, and duplicated Template
  definitions preserve the expected ownership and revision history;
- Ocean plus one minimal non-Ocean repository-shaped fixture demonstrate that
  Template selection and generic Host `op://` resolution do not hard-code Ocean
  variable names or repository behavior;
- dashboard/CLI fixtures preserve `git@...` origins, never request a repository
  `GITHUB_TOKEN`, show m2/tower Host identity fingerprints and unlock readiness,
  and visibly warn about Host-wide GitHub authority;
- same guest port exposed from multiple VMs with unique private URLs;
- the shared dashboard authorization/origin suite covers Controller reads,
  mutations, and SSE once, with deployment fixtures for Controller-served mode
  plus a focused separately hosted smoke path; neither uses an application
  cookie or Authorization header;
- dashboard/Controller/preview/artifact/browser-terminal origin isolation,
  exact-allowlist non-credentialed CORS and dashboard-facing WebSocket checks,
  JSON-only exact-Origin mutation checks, rejection of null/missing/unknown
  browser origins, acceptance of a no-Origin CLI mutation only after trusted
  Tailscale/loopback admission, and absence of Controller CORS from the three
  untrusted-output origins;
- preview labels use compact immutable Sandbox IDs, work for two-digit and
  four-digit ports, and stay valid DNS labels;
- public wildcard DNS behavior and the Tailscale split-DNS fallback are exercised
  from M5 and iPhone;
- HTML, SVG, JavaScript, XML, and PDF artifact fixtures are download-only;
  MIME-confused responses cannot bypass the allowlist or `nosniff`, while
  allowlisted screenshots/video load only from the artifact origin without
  a general Controller credential;
- malicious artifact links and capabilities cannot read Controller state,
  mutate work, or fetch a different artifact;
- structured-log fixtures escape HTML and disallowed terminal controls; browser
  terminal fixtures disable OSC 52, require an explicit validated click for OSC
  8 links, reject unreviewed parser hooks, and bound large control payloads;
- SSH, CLI attach, follow-up, takeover, and a browser terminal using a short-lived
  capability scoped to one attachment;
- stable CLI JSON and exit behavior;
- SSH diagnostics on m2 and tower use the installed `nartctl-host` binary and
  remain read-only and useful while M5 is unavailable;
- an M5 Pi process launched from the Ocean root and from a secondary worktree
  resolves the same installed `nartctl` executable, submits exact tracked state
  through `--repo .`, excludes ignored/untracked files by default, and parses
  stdout without diagnostics contaminating the JSON result;
- exact-version Host/Guest/image-builder/kernel installation and upgrade from immutable
  GitHub Releases, including failed-verification no-op behavior and explicit
  rollback;
- usable iPhone recovery and quick-work flows.

## 27. Operations

### Initial machine setup

The owner deliberately prepares each Host:

- the existing system Tailscale node and SSH naming; nartctl does not enroll an
  additional embedded `tsnet` node;
- Tailscale Serve plus a deny-by-default Controller user/device/port grant on
  M5, and the exact configured owner login;
- Tailscale Host tag/grant and enrolled stable node/device-ID binding;
- existing SSH administration from M5, used by the owner-run exact-tag installer
  to stage verified Host/Guest/image-builder/kernel release assets; Hosts need no
  GitHub CLI or GitHub release credential;
- an initial `mise run install:host -- <m2|tower> <tag>` from the nartctl checkout
  on M5, followed by the ordinary launchd/systemd service setup;
- for a private nartctl repository only, an M5-local fine-grained contents-read
  credential available to the installer through protected local configuration;
- the released `nartctl-host` binary as both service and local diagnostic tool;
  no general `nartctl` CLI, Node, or pnpm installation is required on an
  execution Host;
- that machine's existing, separate GitHub SSH key as its `gitSsh` identity,
  with its public fingerprint pinned in Host configuration and permissions or
  local-agent selection verified; setup explicitly chooses whether the identity
  is service-readable after reboot or may enter `needs-ssh-unlock`;
- when Tower uses its owner-present 1Password identity, the companion
  `nartctl-host` owner-agent-bridge systemd unit runs as `nartctower:nartctl`,
  leaves the raw desktop socket owner-only, and exposes only the pinned signer
  on the Host service's group-restricted stable socket;
- launchd/systemd service;
- rootless Docker on tower and Docker Desktop on m2, with the matching immutable
  nartctl builder asset loaded and qualified for native base-disk construction;
- Firecracker/KVM or vfkit/VZ dependencies;
- networking helpers and permissions;
- directly connected IPv4/IPv6 route discovery plus any local public/WAN aliases
  that can hairpin through configured router port forwards;
- data directory, full-disk encryption, disk budget, and low/critical watermarks;
- an explicit 1Password acceptance mode: validate interactive resolution for the
  normal workflow only when that Host has an unlockable user/desktop session;
  for a headless or normally unattended Host, relocate required references into
  an eligible custom vault and validate the scoped service account; configure
  age protection in either mode;
- automatic restart after power restoration where supported;
- measured `maxVMs` and image-builder subset limit.

Nartctl reports missing prerequisites. It does not need a generic remote package
installer. The owner may log in locally or `ssh m2`/`ssh tower` to fix a Host.
The narrow verified installer for nartctl's own release binaries does not expand
into installing or upgrading arbitrary Host software.
Project Go, Rust, .NET, Node, Java, and similar SDK versions normally belong in
an Environment/Template image rather than on the physical Host. Installing them
on a Host is harmless, but nartctl should not accidentally depend on that
machine-local installation for guest work.

### Routine use

- M5 may stay awake while interactive work is active.
- Hosts may be turned off when unused.
- Completed artifacts are fetched to M5; repository changes are committed,
  pushed, and reviewed through the owner's selected coding tools.
- Sensitive Sandboxes are destroyed after review.
- `nartctl artifact prune` and retention policies control ordinary disk growth.
- Controller data participates in the owner's normal Mac backup practice.
- Restoring Controller data always triggers the new-incarnation full Host
  inventory handshake; a copied SQLite file is not assumed to be newest.

### Expected outage behavior

Temporary outage is normal, not an emergency. No pages, pager rotation, HA
database, or cloud failover is required. On return, Recovery shows what was last
known, what survived, what automatically continued, and what needs a decision.

## 28. Definition of a successful first usable version

The first usable version allows the owner to:

1. Open the private Solid dashboard on M5 or iPhone.
2. See m2 and tower with honest capacity and readiness.
3. Install the platform-correct Host, Guest, and image-builder assets on m2 and
   tower from an exact immutable GitHub Release and reject an invalid asset
   without replacing the working installation.
4. Authenticate the Host sessions by their enrolled Tailscale identities and
   revoke one without confusing revocation with cordon.
5. Submit a credentialless WorkOrder through `nartctl` or the dashboard.
6. Select a real Firecracker or vfkit Host and compatible Template manually or
   from an explained LLM suggestion.
7. Watch a VM boot and a Pi-compatible autonomous harness work.
8. Attach to its terminal and send a durable follow-up.
9. Open two unique private preview URLs that target the same guest port in
   different VMs.
10. Inspect the retained workspace and filesystem artifacts, then use the
    owner's normal Pi, Plannotator, Polygraph, Git, or GitHub workflow without a
    parallel nartctl publication path.
11. Restart or restore Controller, resynchronize complete Host inventory without
    stopping accepted Host work, and expose any restored-state mismatch safely.
12. Reboot a Host, cold-boot its existing Sandbox disk, and continue the harness
    from durable state.
13. Inspect, retry, retain, or discard interrupted work from Recovery.

Ocean secret materialization, richer Herdr integration, and additional harnesses
build on the same contracts rather than changing the topology.

## 29. Remaining implementation choices

These details require prototypes or owner preference; they are not architectural
ambiguities:

- exact userspace network-stack implementation behind the fixed vfkit
  Unix-socket policy boundary, plus Guest transport wiring;
- exact initial CPU/RAM/disk values and active VM limits;
- first Pi HarnessSession resume mechanism and location of its native session
  files;
- exact private preview DNS/TLS automation;
- exact age/1Password bootstrap method on each Host;
- retention durations for Sandboxes and artifact classes;
- which Templates, if any, should override automatic recovery with
  `pause-for-review` because of their external side effects.

## 30. Provenance and evidence

### Altan reference

`../StalkAltan/sandbox` was inspected as source, tests, scripts, and docs. Useful
proven behavior includes:

- Controller/Host/Guest desired-state reconciliation;
- outbound Host WebSocket and guest TCP dial-back;
- Firecracker disk lifecycle, full park snapshot, cold-boot fallback, and
  host-boot-ID reconciliation;
- Init markers, Workload restart, and readiness stages;
- prepared images, proxy-delivered Prepare credentials, and Ocean
  prepared-image hygiene checks;
- Host/Guest protocol and agent-version reporting plus platform revision hashing;
- private preview routing and SSH wake/dial-back;
- Controller SQLite WAL and backup shape;
- Ocean checkout preparation and the no-1Password-in-guest setup.

Not copied blindly:

- unauthenticated or insufficiently authenticated raw Host channels;
- restore behavior without a Controller incarnation/full-resync boundary;
- accepting a claimed Host ID as session authentication;
- plaintext credential persistence;
- egress behavior that can be bypassed while described as enforced;
- missing WorkOrder/AgentRun domain;
- Firecracker-only assumptions;
- dashboard framework and API shapes that do not serve this personal workflow.

Particularly relevant reference locations:

- `../StalkAltan/sandbox/docs/application-capabilities.md`
- `../StalkAltan/sandbox/docs/reference/provisioning-and-readiness.md`
- `../StalkAltan/sandbox/docs/operations/live-reboot-snapshot.md`
- `../StalkAltan/sandbox/apps/controller/test/tracer-bullet.test.ts`
- `../StalkAltan/sandbox/packages/vm-runner/test/firecracker.test.ts`
- `../StalkAltan/sandbox/packages/disk-lifecycle/src/index.ts`
- `../StalkAltan/sandbox/apps/host-agent/src/main.ts`
- `../StalkAltan/sandbox/packages/storage/src/index.ts`

### Ocean reference

`../nrwl/ocean` was inspected only to understand configuration names and the
working local setup shape. Ocean owns its own env-file behavior. Nartctl's generic
core must not encode its application semantics or include its secret values in
documentation.

Relevant locations:

- `../nrwl/ocean/env.base`
- the owner's ignored `../nrwl/ocean/env.override`
- `../nrwl/ocean/tools/scripts/setup-fresh-instance.sh`
- `../nrwl/ocean/apps/nx-api/src/main/kotlin/Main.kt`
- `../nrwl/ocean/libs/nx-cloud/util-environment/src/lib/environment.server.ts`
- `../nrwl/ocean/libs/polygraph/util-environment/src/lib/environment.server.ts`

### External platform references

Primary documentation constraining the design:

- [vfkit networking](https://github.com/crc-org/vfkit/blob/main/doc/usage.md#networking):
  default NAT plus file-descriptor/Unix-socket network attachments;
- [gvisor-tap-vsock/gvproxy](https://github.com/containers/gvisor-tap-vsock/blob/main/README.md#run-with-vfkit):
  vfkit Unix-socket integration and Host-syscall network behavior;
- [Tailscale identity](https://tailscale.com/docs/concepts/tailscale-identity)
  and [LocalAPI `WhoIs`](https://pkg.go.dev/tailscale.com/client/local#Client.WhoIs):
  application-visible authenticated peer identity;
- [Tailscale Serve](https://tailscale.com/docs/features/tailscale-serve): private
  HTTPS proxying, verified user identity headers, spoofed-header removal, and
  the loopback-backend trust pattern;
- [Tailscale grants](https://tailscale.com/docs/features/access-control/grants):
  deny-by-default user/device/service reachability for the Controller and Host
  endpoints;
- [GitHub immutable releases](https://docs.github.com/en/code-security/concepts/supply-chain-security/immutable-releases)
  documents immutable tags/assets and the generated release metadata;
- [GitHub release asset API](https://docs.github.com/en/rest/releases/assets):
  supplies exact asset names, sizes, `sha256:` digests, download endpoints, and
  optional private-repository Contents-read authentication used by the M5
  installer;
- [OpenTelemetry Protocol](https://opentelemetry.io/docs/specs/otlp/):
  vendor-neutral transport for the Controller's optional external telemetry;
- [OpenSSH agent protocol](https://github.com/openssh/openssh-portable/blob/master/PROTOCOL.agent):
  the signing-capability relay exposed to Guests without copying private-key
  bytes into them;
- [`tsnet` package documentation](https://pkg.go.dev/tailscale.com/tsnet):
  an embedded process-owned Tailscale node with its own state, deliberately not
  selected for v1;
- [Tailscale node keys](https://tailscale.com/docs/concepts/node-keys): device
  removal and node-key revocation behavior;
- [Tailscale DNS rebinding guidance](https://tailscale.com/docs/reference/faq/dns-rebinding):
  CGNAT/private answers and restricted/split-DNS fallback;
- [1Password service accounts](https://www.1password.dev/service-accounts/get-started):
  unattended vault-level permissions and built-in-vault limitations;
- [1Password for Linux](https://support.1password.com/install-linux/): an
  interactive Linux desktop session is supported when a Host is operated that
  way; headless operation is a Host configuration choice, not an OS rule;
- [RFC 4193](https://www.rfc-editor.org/rfc/rfc4193.html): IPv6 Unique Local
  Addresses use `fc00::/7` and may be routed within a site, including across
  links not directly attached to the Host;
- [RFC 6204](https://www.rfc-editor.org/rfc/rfc6204.html),
  [RFC 4291 section 2.5.4](https://www.rfc-editor.org/rfc/rfc4291.html#section-2.5.4),
  and [RFC 9898](https://www.rfc-editor.org/rfc/rfc9898.html): IPv6 router
  advertisements can make globally scoped prefixes directly reachable on a home
  LAN, so static ULA/link-local denial is insufficient;
- [RFC 5382 section 7.2](https://www.rfc-editor.org/rfc/rfc5382.html#section-7.2):
  a NAT hairpin can translate a local connection to a public mapping back to an
  internal destination;
- [RFC 5891 section 4.2.3.1](https://www.rfc-editor.org/rfc/rfc5891.html#section-4.2.3.1):
  IDNA double-hyphen restrictions;
- [W3C Content Security Policy `sandbox`](https://www.w3.org/TR/CSP/#directive-sandbox):
  restrictions available when an untrusted document must be rendered rather
  than downloaded;
- [xterm.js supported terminal sequences](https://xtermjs.org/docs/api/vtfeatures/)
  and [parser hooks](https://xtermjs.org/docs/guides/hooks/): terminal output is
  an active control stream, so accepted sequences and extensions need an
  explicit browser-terminal policy.

### Abandoned project

The `sandbox/` directory beneath this nartctl planning directory is abandoned.
It is not an implementation baseline, dependency, or destination for new work.
The new project starts in a fresh repository.

---

This document is the canonical architecture. When prototypes force a change,
update the relevant decision and its consequences here rather than creating a
parallel architecture that silently disagrees. Section 0 is a normative scope
constraint: future agents and reviewers must not reinterpret this personal,
self-hosted workflow as a SaaS or commercial-product roadmap without an explicit
scope change from Chau.
