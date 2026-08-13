import { assert, describe, it } from "@effect/vitest";
import {
	BootId,
	HostId,
	IncarnationId,
	PlacementAttempt,
	Sandbox,
	SandboxId,
	Timestamp,
} from "@nartctl/domain";
import { ObservedSandboxInventory } from "@nartctl/protocol";
import { Effect, Schema } from "effect";

import { planSandboxRecovery } from "../src/sandbox-recovery.js";

const hostId = Schema.decodeUnknownSync(HostId)("11111111-1111-4111-8111-111111111111");
const otherHostId = Schema.decodeUnknownSync(HostId)("22222222-2222-4222-8222-222222222222");
const bootId = Schema.decodeUnknownSync(BootId)("88888888-8888-4888-8888-888888888888");
const incarnationId = Schema.decodeUnknownSync(IncarnationId)(
	"99999999-9999-4999-8999-999999999999",
);
const plannedAt = Schema.decodeUnknownSync(Timestamp)("2026-08-07T14:00:00Z");
const decodeSandbox = Schema.decodeUnknownSync(Sandbox);
const decodeInventory = Schema.decodeUnknownSync(ObservedSandboxInventory);
const sandboxId = (value: string) => Schema.decodeUnknownSync(SandboxId)(value);
const desired = (
	id: typeof SandboxId.Type,
	desiredState: "running" | "parked" | "destroyed",
	desiredHostId: typeof HostId.Type = hostId,
) =>
	decodeSandbox({
		id,
		workOrderId: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
		hostId: desiredHostId,
		templateRevisionId: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
		desiredState,
		desiredRevision: 7,
		observedLifecycle: "recovering",
	});
const runningInventory = (sandboxId: typeof SandboxId.Type) =>
	decodeInventory({
		sandboxId,
		diskState: "present",
		diskSizeBytes: 4294967296,
		recoveryState: "ready",
		runtimeState: "running",
		process: {
			pid: 108780,
			startTimeTicks: 987654,
			executablePath: "/usr/local/bin/firecracker",
		},
		runtimeReason: "process-identity-matched",
	});
const stoppedInventory = (sandboxId: typeof SandboxId.Type) =>
	decodeInventory({
		sandboxId,
		diskState: "present",
		diskSizeBytes: 4294967296,
		recoveryState: "ready",
		runtimeState: "stopped",
		process: {
			pid: 108780,
			startTimeTicks: 987654,
			executablePath: "/usr/local/bin/firecracker",
		},
		runtimeReason: "process-absent",
	});
const absentInventory = (sandboxId: typeof SandboxId.Type) =>
	decodeInventory({
		sandboxId,
		diskState: "present",
		diskSizeBytes: 4294967296,
		recoveryState: "ready",
		runtimeState: "absent",
		runtimeReason: "runtime-state-absent",
	});

describe("Sandbox recovery planning", () => {
	it.effect("classifies synchronized desired and observed state without mutation", () =>
		Effect.gen(function* () {
			const sandboxIds = {
				adopt: sandboxId("10000000-0000-4000-8000-000000000001"),
				coldBoot: sandboxId("10000000-0000-4000-8000-000000000002"),
				parked: sandboxId("10000000-0000-4000-8000-000000000003"),
				missingDisk: sandboxId("10000000-0000-4000-8000-000000000004"),
				parkedRunning: sandboxId("10000000-0000-4000-8000-000000000005"),
				destroyed: sandboxId("10000000-0000-4000-8000-000000000006"),
				missingObservation: sandboxId("10000000-0000-4000-8000-000000000007"),
				unrecognized: sandboxId("10000000-0000-4000-8000-000000000008"),
				missingRecovery: sandboxId("10000000-0000-4000-8000-000000000009"),
			};
			const plans = yield* planSandboxRecovery(
				hostId,
				bootId,
				incarnationId,
				[
					desired(sandboxIds.adopt, "running"),
					desired(sandboxIds.coldBoot, "running"),
					desired(sandboxIds.parked, "parked"),
					desired(sandboxIds.missingDisk, "running"),
					desired(sandboxIds.parkedRunning, "parked"),
					desired(sandboxIds.destroyed, "destroyed"),
					desired(sandboxIds.missingObservation, "running"),
					desired(sandboxIds.missingRecovery, "running"),
				],
				[],
				[
					runningInventory(sandboxIds.adopt),
					stoppedInventory(sandboxIds.coldBoot),
					absentInventory(sandboxIds.parked),
					decodeInventory({
						sandboxId: sandboxIds.missingDisk,
						diskState: "missing",
						recoveryState: "missing",
						runtimeState: "absent",
						runtimeReason: "runtime-state-absent",
					}),
					runningInventory(sandboxIds.parkedRunning),
					absentInventory(sandboxIds.destroyed),
					stoppedInventory(sandboxIds.unrecognized),
					decodeInventory({
						sandboxId: sandboxIds.missingRecovery,
						diskState: "present",
						diskSizeBytes: 4294967296,
						recoveryState: "missing",
						runtimeState: "stopped",
						process: {
							pid: 108780,
							startTimeTicks: 987654,
							executablePath: "/usr/local/bin/firecracker",
						},
						runtimeReason: "process-absent",
					}),
				],
				plannedAt,
			);
			const dispositions = new Map(plans.map((plan) => [plan.sandboxId, plan.disposition]));
			assert.strictEqual(dispositions.get(sandboxIds.adopt), "adopt-running");
			assert.strictEqual(dispositions.get(sandboxIds.coldBoot), "cold-boot-disk");
			assert.strictEqual(dispositions.get(sandboxIds.parked), "retain-parked");
			assert.strictEqual(dispositions.get(sandboxIds.missingDisk), "blocked");
			assert.strictEqual(dispositions.get(sandboxIds.parkedRunning), "blocked");
			assert.strictEqual(dispositions.get(sandboxIds.destroyed), "blocked");
			assert.strictEqual(dispositions.get(sandboxIds.missingObservation), "blocked");
			assert.strictEqual(dispositions.get(sandboxIds.unrecognized), "preserve-unrecognized");
			assert.strictEqual(dispositions.get(sandboxIds.missingRecovery), "blocked");
			assert.strictEqual(plans[0]?.bootId, bootId);
			assert.strictEqual(plans[0]?.controllerIncarnationId, incarnationId);
			assert.strictEqual(plans[0]?.plannedAt, plannedAt);
		}),
	);

	it.effect("fails closed on duplicate or cross-Host desired state", () =>
		Effect.gen(function* () {
			const sandbox = desired(sandboxId("20000000-0000-4000-8000-000000000001"), "running");
			const duplicate = yield* planSandboxRecovery(
				hostId,
				bootId,
				incarnationId,
				[sandbox, sandbox],
				[],
				[],
				plannedAt,
			).pipe(Effect.flip);
			assert.strictEqual(duplicate._tag, "SandboxRecoveryPlanningError");
			assert.match(duplicate.detail, /repeats Sandbox/);

			const wrongHost = yield* planSandboxRecovery(
				hostId,
				bootId,
				incarnationId,
				[
					desired(
						sandboxId("20000000-0000-4000-8000-000000000002"),
						"running",
						otherHostId,
					),
				],
				[],
				[],
				plannedAt,
			).pipe(Effect.flip);
			assert.strictEqual(wrongHost._tag, "SandboxRecoveryPlanningError");
			assert.match(wrongHost.detail, /belongs to Host/);
		}),
	);

	it.effect("turns an older retained Guest into owner-visible recovery evidence", () =>
		Effect.gen(function* () {
			const id = sandboxId("30000000-0000-4000-8000-000000000001");
			const plans = yield* planSandboxRecovery(
				hostId,
				bootId,
				incarnationId,
				[desired(id, "running")],
				[],
				[
					decodeInventory({
						sandboxId: id,
						diskState: "present",
						diskSizeBytes: 4294967296,
						recoveryState: "incompatible",
						guestProtocolVersion: 8,
						runtimeState: "running",
						process: {
							pid: 233893,
							startTimeTicks: 123456,
							executablePath: "/usr/local/bin/firecracker",
						},
						runtimeReason: "process-identity-matched",
					}),
				],
				plannedAt,
			);
			assert.strictEqual(plans.length, 1);
			assert.strictEqual(plans[0]?.disposition, "blocked");
			assert.strictEqual(plans[0]?.condition, "needs-guest-upgrade");
			assert.match(plans[0]?.reason ?? "", /Retry fresh, Retain, or Discard/);
		}),
	);

	it.effect("does not cold boot a retained Sandbox whose placement attempt is terminal", () =>
		Effect.gen(function* () {
			const id = sandboxId("40000000-0000-4000-8000-000000000001");
			const currentAttemptId = "40000000-0000-4000-8000-000000000002";
			const sandbox = decodeSandbox({
				...desired(id, "running"),
				currentAttemptId,
			});
			const attempt = Schema.decodeUnknownSync(PlacementAttempt)({
				id: currentAttemptId,
				agentRunId: "40000000-0000-4000-8000-000000000003",
				hostId,
				sandboxId: id,
				startedAt: "2026-08-07T13:00:00Z",
				endedAt: "2026-08-07T13:01:00Z",
				state: "succeeded",
				epochIds: [],
			});
			const plans = yield* planSandboxRecovery(
				hostId,
				bootId,
				incarnationId,
				[sandbox],
				[attempt],
				[stoppedInventory(id)],
				plannedAt,
			);
			assert.strictEqual(plans.length, 1);
			assert.strictEqual(plans[0]?.disposition, "blocked");
			assert.match(plans[0]?.reason ?? "", /terminal placement attempt/);
			assert.notStrictEqual(plans[0]?.disposition, "cold-boot-disk");
		}),
	);
});
