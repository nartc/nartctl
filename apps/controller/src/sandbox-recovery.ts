import {
	BootId,
	ConditionKind,
	HostId,
	IncarnationId,
	NonEmptyString,
	NonNegativeInteger,
	type PlacementAttempt,
	type Sandbox,
	SandboxDesiredState,
	SandboxId,
	Timestamp,
} from "@nartctl/domain";
import type { ObservedSandboxInventory } from "@nartctl/protocol";
import { Effect, Schema } from "effect";

export const SandboxRecoveryDisposition = Schema.Literals([
	"adopt-running",
	"cold-boot-disk",
	"retain-parked",
	"preserve-unrecognized",
	"blocked",
]);

export class SandboxRecoveryPlan extends Schema.Class<SandboxRecoveryPlan>("SandboxRecoveryPlan")({
	hostId: HostId,
	sandboxId: SandboxId,
	bootId: BootId,
	controllerIncarnationId: IncarnationId,
	desiredState: Schema.optionalKey(SandboxDesiredState),
	desiredRevision: Schema.optionalKey(NonNegativeInteger),
	observed: Schema.Boolean,
	disposition: SandboxRecoveryDisposition,
	condition: Schema.optionalKey(ConditionKind),
	reason: NonEmptyString,
	plannedAt: Timestamp,
}) {}

export class SandboxRecoveryPlanningError extends Schema.TaggedErrorClass<SandboxRecoveryPlanningError>()(
	"SandboxRecoveryPlanningError",
	{ detail: NonEmptyString },
) {}

const duplicateError = (
	source: "desired state" | "Host inventory",
	sandboxId: typeof SandboxId.Type,
) =>
	SandboxRecoveryPlanningError.make({
		detail: `${source} repeats Sandbox ${sandboxId}`,
	});

export const planSandboxRecovery = Effect.fn("Controller.planSandboxRecovery")(function* (
	hostId: typeof HostId.Type,
	bootId: typeof BootId.Type,
	controllerIncarnationId: typeof IncarnationId.Type,
	desiredSandboxes: ReadonlyArray<Sandbox>,
	placementAttempts: ReadonlyArray<PlacementAttempt>,
	sandboxInventory: ReadonlyArray<ObservedSandboxInventory>,
	plannedAt: typeof Timestamp.Type,
) {
	const desiredById = new Map<typeof SandboxId.Type, Sandbox>();
	for (const sandbox of desiredSandboxes) {
		if (sandbox.hostId !== hostId) {
			return yield* SandboxRecoveryPlanningError.make({
				detail: `desired Sandbox ${sandbox.id} belongs to Host ${sandbox.hostId}, not ${hostId}`,
			});
		}
		if (desiredById.has(sandbox.id)) {
			return yield* duplicateError("desired state", sandbox.id);
		}
		desiredById.set(sandbox.id, sandbox);
	}
	const attemptsById = new Map<PlacementAttempt["id"], PlacementAttempt>();
	for (const attempt of placementAttempts) {
		if (attempt.hostId !== hostId) {
			return yield* SandboxRecoveryPlanningError.make({
				detail: `placement attempt ${attempt.id} belongs to Host ${attempt.hostId}, not ${hostId}`,
			});
		}
		if (attemptsById.has(attempt.id)) {
			return yield* SandboxRecoveryPlanningError.make({
				detail: `placement attempts repeat PlacementAttempt ${attempt.id}`,
			});
		}
		attemptsById.set(attempt.id, attempt);
	}

	const observedById = new Map<typeof SandboxId.Type, ObservedSandboxInventory>();
	for (const observed of sandboxInventory) {
		if (observedById.has(observed.sandboxId)) {
			return yield* duplicateError("Host inventory", observed.sandboxId);
		}
		observedById.set(observed.sandboxId, observed);
	}

	const sandboxIds = Array.from(new Set([...desiredById.keys(), ...observedById.keys()])).sort();
	const plans: Array<SandboxRecoveryPlan> = [];
	for (const sandboxId of sandboxIds) {
		const desired = desiredById.get(sandboxId);
		const observed = observedById.get(sandboxId);
		const attempt =
			desired?.currentAttemptId === undefined
				? undefined
				: attemptsById.get(desired.currentAttemptId);
		if (desired?.currentAttemptId !== undefined && attempt === undefined) {
			return yield* SandboxRecoveryPlanningError.make({
				detail: `desired Sandbox ${sandboxId} references missing placement attempt ${desired.currentAttemptId}`,
			});
		}
		if (attempt !== undefined && attempt.sandboxId !== sandboxId) {
			return yield* SandboxRecoveryPlanningError.make({
				detail: `desired Sandbox ${sandboxId} current placement attempt ${attempt.id} belongs to Sandbox ${attempt.sandboxId}`,
			});
		}
		const makePlan = (
			disposition: typeof SandboxRecoveryDisposition.Type,
			reason: string,
			condition?: typeof ConditionKind.Type,
		) =>
			SandboxRecoveryPlan.make({
				hostId,
				sandboxId,
				bootId,
				controllerIncarnationId,
				...(desired === undefined
					? {}
					: {
							desiredState: desired.desiredState,
							desiredRevision: desired.desiredRevision,
						}),
				observed: observed !== undefined,
				disposition,
				...(condition === undefined ? {} : { condition }),
				reason,
				plannedAt,
			});

		if (observed?.recoveryState === "incompatible") {
			plans.push(
				makePlan(
					"blocked",
					`Retained Sandbox Guest protocol ${observed.guestProtocolVersion} is incompatible with the active Host protocol; choose Retry fresh, Retain, or Discard`,
					"needs-guest-upgrade",
				),
			);
			continue;
		}
		if (desired === undefined) {
			plans.push(
				makePlan(
					"preserve-unrecognized",
					"Host reported local Sandbox state absent from Controller desired state; preserve it for owner review",
				),
			);
			continue;
		}
		if (observed === undefined) {
			if (desired.desiredState === "destroyed") continue;
			plans.push(
				makePlan(
					"blocked",
					"Controller desires the Sandbox but the synchronized Host inventory contains no local evidence",
				),
			);
			continue;
		}
		if (desired.desiredState === "destroyed") {
			plans.push(
				makePlan(
					"blocked",
					"Destroy requires a later explicitly authorized reconciliation step; this recovery planner is read-only",
				),
			);
			continue;
		}
		if (
			desired.desiredState === "running" &&
			observed.runtimeState !== "running" &&
			attempt !== undefined &&
			(attempt.state === "succeeded" ||
				attempt.state === "failed" ||
				attempt.state === "fenced")
		) {
			plans.push(
				makePlan(
					"blocked",
					`Desired-running Sandbox has terminal placement attempt ${attempt.id} (${attempt.state}); retain it without automatic recovery until explicit retry or discard`,
				),
			);
			continue;
		}
		if (observed.diskState === "missing") {
			plans.push(
				makePlan(
					"blocked",
					"Desired Sandbox has no retained writable disk on the synchronized Host",
				),
			);
			continue;
		}
		if (desired.desiredState === "running") {
			if (observed.runtimeState === "running") {
				plans.push(
					makePlan(
						"adopt-running",
						"Desired-running Sandbox has a retained disk and a matching live Firecracker process identity",
					),
				);
				continue;
			}
			if (observed.recoveryState !== "ready") {
				plans.push(
					makePlan(
						"blocked",
						"Desired-running Sandbox cannot cold boot because its durable runner metadata is missing",
					),
				);
				continue;
			}
			plans.push(
				makePlan(
					"cold-boot-disk",
					"Desired-running Sandbox has a retained disk and validated durable runner metadata but no matching live Firecracker process",
				),
			);
			continue;
		}
		plans.push(
			observed.runtimeState === "running"
				? makePlan(
						"blocked",
						"Desired-parked Sandbox still has a matching live Firecracker process; stopping it is outside this read-only planner",
					)
				: makePlan(
						"retain-parked",
						"Desired-parked Sandbox has a retained disk and no matching live Firecracker process",
					),
		);
	}

	return plans;
});
