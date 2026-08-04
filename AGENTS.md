# Nartctl repository guidance

`docs/NARTCTL_ARCHITECTURE.md` is authoritative for product behavior, trust
boundaries, lifecycle, and recovery. `docs/NARTCTL_TECH_STACK.md` is authoritative
for the implementation stack, repository layout, tooling, and bootstrap.

This is a personal, single-owner system. Do not introduce multi-tenant, SaaS,
enterprise, public-user, or fleet-platform architecture without an explicit
owner decision.

For TypeScript and Effect work, follow `.agents/skills/effect-ts/SKILL.md` and
its relevant references. `.repos/effect` is research material; runtime imports
always come from the pnpm lockfile.

Use `mise run check` as the local quality gate. Keep TypeScript ESM-only, keep
Go in the single root module, decode external data at boundaries, and update
both TypeScript and Go protocol fixtures in the same change.
