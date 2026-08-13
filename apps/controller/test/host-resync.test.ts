import { SqliteClient } from "@effect/sql-sqlite-node";
import { assert, layer } from "@effect/vitest";
import { BootId, HostId, IncarnationId, Sandbox, Timestamp } from "@nartctl/domain";
import { HostRestartEvidence, ObservedSandboxInventory } from "@nartctl/protocol";
import { Effect, Layer, Schema } from "effect";

import {
	EnrollHostInput,
	HostEnrollmentStore,
	HostEnrollmentStoreLive,
} from "../src/enrollment.js";
import { HostResyncStore, HostResyncStoreLive } from "../src/host-resync.js";
import { runControllerMigrations } from "../src/migrations.js";

const hostId = Schema.decodeUnknownSync(HostId)("11111111-1111-4111-8111-111111111111");
const firstBootId = Schema.decodeUnknownSync(BootId)("88888888-8888-4888-8888-888888888888");
const secondBootId = Schema.decodeUnknownSync(BootId)("77777777-7777-4777-8777-777777777777");
const firstIncarnationId = Schema.decodeUnknownSync(IncarnationId)(
	"99999999-9999-4999-8999-999999999999",
);
const secondIncarnationId = Schema.decodeUnknownSync(IncarnationId)(
	"66666666-6666-4666-8666-666666666666",
);
const at = (value: string) => Schema.decodeUnknownSync(Timestamp)(value);
const unknownRestartEvidence = HostRestartEvidence.make({ classification: "unknown" });
const uncleanRestartEvidence = HostRestartEvidence.make({
	classification: "unclean-host-restart",
	previousBootId: firstBootId,
});
const sandboxInventory = Schema.decodeUnknownSync(Schema.Array(ObservedSandboxInventory))([
	{
		sandboxId: "33333333-3333-4333-8333-333333333333",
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
	},
	{
		sandboxId: "44444444-4444-4444-8444-444444444444",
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
	},
]);
const desiredSandbox = Schema.decodeUnknownSync(Sandbox)({
	id: "33333333-3333-4333-8333-333333333333",
	workOrderId: "44444444-4444-4444-8444-444444444444",
	hostId,
	templateRevisionId: "55555555-5555-4555-8555-555555555555",
	desiredState: "running",
	desiredRevision: 12,
	observedLifecycle: "recovering",
});
const incompatibleSandbox = Schema.decodeUnknownSync(Sandbox)({
	id: "44444444-4444-4444-8444-444444444444",
	workOrderId: "66666666-6666-4666-8666-666666666666",
	hostId,
	templateRevisionId: "77777777-7777-4777-8777-777777777777",
	desiredState: "running",
	desiredRevision: 4,
	observedLifecycle: "ready",
});

const sqlLayer = SqliteClient.layer({ filename: ":memory:" });
const dataLayer = Layer.merge(
	sqlLayer,
	Layer.effectDiscard(runControllerMigrations).pipe(Layer.provide(sqlLayer)),
);
const testLayer = Layer.merge(
	HostEnrollmentStoreLive.pipe(Layer.provide(dataLayer)),
	HostResyncStoreLive.pipe(Layer.provide(dataLayer)),
);

layer(testLayer)("Host resync state", (it) => {
	it.effect("tracks Controller synchronization and detects a changed Host boot", () =>
		Effect.gen(function* () {
			const enrollments = yield* HostEnrollmentStore;
			yield* enrollments.enroll(
				Schema.decodeUnknownSync(EnrollHostInput)({
					hostId,
					name: "tower",
					tailscaleNodeId: "ntj8rNnjLK11CNTRL",
					platform: "linux-amd64-firecracker-v1",
				}),
				at("2026-08-06T10:00:00Z"),
			);
			const resyncs = yield* HostResyncStore;
			const first = yield* resyncs.begin(
				hostId,
				firstBootId,
				firstIncarnationId,
				at("2026-08-06T10:01:00Z"),
			);
			assert.strictEqual(first.status, "awaiting-snapshot");
			assert.isFalse(first.bootChanged);
			assert.isUndefined(first.previousBootId);

			const synchronized = yield* resyncs.complete(
				hostId,
				firstBootId,
				firstIncarnationId,
				unknownRestartEvidence,
				[desiredSandbox, incompatibleSandbox],
				[],
				sandboxInventory,
				at("2026-08-06T10:01:01Z"),
			);
			assert.strictEqual(synchronized.status, "synchronized");
			assert.strictEqual(synchronized.synchronizedAt, "2026-08-06T10:01:01Z");
			assert.deepStrictEqual(synchronized.sandboxInventory, sandboxInventory);
			assert.strictEqual(synchronized.recoveryPlans[0]?.disposition, "cold-boot-disk");
			assert.strictEqual(synchronized.recoveryPlans[0]?.observed, true);
			assert.strictEqual(synchronized.recoveryPlans[0]?.desiredState, "running");
			assert.strictEqual(synchronized.recoveryPlans[0]?.desiredRevision, 12);
			assert.strictEqual(synchronized.recoveryPlans[1]?.condition, "needs-guest-upgrade");
			assert.strictEqual(synchronized.sandboxInventory[1]?.guestProtocolVersion, 8);

			const restartedController = yield* resyncs.begin(
				hostId,
				firstBootId,
				secondIncarnationId,
				at("2026-08-06T10:02:00Z"),
			);
			assert.strictEqual(restartedController.status, "awaiting-snapshot");
			assert.strictEqual(restartedController.previousBootId, firstBootId);
			assert.isFalse(restartedController.bootChanged);
			assert.isUndefined(restartedController.synchronizedAt);
			assert.deepStrictEqual(restartedController.sandboxInventory, sandboxInventory);
			assert.strictEqual(restartedController.recoveryPlans[0]?.disposition, "cold-boot-disk");
			const planningError = yield* resyncs
				.complete(
					hostId,
					firstBootId,
					secondIncarnationId,
					unknownRestartEvidence,
					[desiredSandbox, desiredSandbox],
					[],
					sandboxInventory,
					at("2026-08-06T10:02:01Z"),
				)
				.pipe(Effect.flip);
			assert.strictEqual(planningError._tag, "SandboxRecoveryPlanningError");
			const afterRejectedPlan = yield* resyncs.get(hostId);
			assert.strictEqual(afterRejectedPlan.status, "awaiting-snapshot");
			assert.deepStrictEqual(afterRejectedPlan.sandboxInventory, sandboxInventory);
			assert.strictEqual(afterRejectedPlan.recoveryPlans[0]?.disposition, "cold-boot-disk");

			const restartedHost = yield* resyncs.begin(
				hostId,
				secondBootId,
				secondIncarnationId,
				at("2026-08-06T10:03:00Z"),
			);
			assert.strictEqual(restartedHost.previousBootId, firstBootId);
			assert.strictEqual(restartedHost.currentBootId, secondBootId);
			assert.isTrue(restartedHost.bootChanged);

			const refreshed = yield* resyncs.complete(
				hostId,
				secondBootId,
				secondIncarnationId,
				uncleanRestartEvidence,
				[],
				[],
				[],
				at("2026-08-06T10:03:01Z"),
			);
			assert.strictEqual(refreshed.status, "synchronized");
			assert.deepStrictEqual(refreshed.restartEvidence, uncleanRestartEvidence);
			assert.lengthOf(refreshed.sandboxInventory, 0);
			assert.lengthOf(refreshed.recoveryPlans, 0);
		}),
	);

	it.effect("rejects completion from a different session identity", () =>
		Effect.gen(function* () {
			const enrollments = yield* HostEnrollmentStore;
			yield* enrollments.enroll(
				Schema.decodeUnknownSync(EnrollHostInput)({
					hostId,
					name: "tower",
					tailscaleNodeId: "ntj8rNnjLK11CNTRL",
					platform: "linux-amd64-firecracker-v1",
				}),
				at("2026-08-06T11:00:00Z"),
			);
			const resyncs = yield* HostResyncStore;
			yield* resyncs.begin(
				hostId,
				firstBootId,
				firstIncarnationId,
				at("2026-08-06T11:01:00Z"),
			);
			const error = yield* resyncs
				.complete(
					hostId,
					secondBootId,
					firstIncarnationId,
					unknownRestartEvidence,
					[],
					[],
					[],
					at("2026-08-06T11:01:01Z"),
				)
				.pipe(Effect.flip);
			assert.strictEqual(error._tag, "HostResyncConflict");
		}),
	);
});
