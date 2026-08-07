import { SqliteClient } from "@effect/sql-sqlite-node";
import { assert, layer } from "@effect/vitest";
import {
	AgentRun,
	ExecutionEpoch,
	PlacementAttempt,
	Sandbox,
	Timestamp,
	WorkOrder,
} from "@nartctl/domain";
import { Effect, Layer, Schema } from "effect";

import {
	EnrollHostInput,
	HostEnrollmentStore,
	HostEnrollmentStoreLive,
} from "../src/enrollment.js";
import { runControllerMigrations } from "../src/migrations.js";
import { InitialPlacement, WorkOrderStore, WorkOrderStoreLive } from "../src/work-orders.js";

const sqlLayer = SqliteClient.layer({ filename: ":memory:" });
const dataLayer = Layer.merge(
	sqlLayer,
	Layer.effectDiscard(runControllerMigrations).pipe(Layer.provide(sqlLayer)),
);
const testLayer = Layer.merge(
	HostEnrollmentStoreLive.pipe(Layer.provide(dataLayer)),
	WorkOrderStoreLive.pipe(Layer.provide(dataLayer)),
);
const at = Schema.decodeUnknownSync(Timestamp)("2026-08-07T16:00:00Z");
const recoveredAt = Schema.decodeUnknownSync(Timestamp)("2026-08-07T16:05:00Z");
const hostId = "11111111-1111-4111-8111-111111111111";
const hostBootId = "88888888-8888-4888-8888-888888888888";

const makePlacement = (overrides?: {
	readonly workOrderId?: string;
	readonly agentRunId?: string;
	readonly attemptId?: string;
	readonly sandboxId?: string;
	readonly epochId?: string;
	readonly fencingToken?: string;
	readonly hostId?: string;
}) => {
	const workOrderId = overrides?.workOrderId ?? "44444444-4444-4444-8444-444444444444";
	const agentRunId = overrides?.agentRunId ?? "66666666-6666-4666-8666-666666666666";
	const attemptId = overrides?.attemptId ?? "77777777-7777-4777-8777-777777777777";
	const sandboxId = overrides?.sandboxId ?? "33333333-3333-4333-8333-333333333333";
	const epochId = overrides?.epochId ?? "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
	const fencingToken = overrides?.fencingToken ?? "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb";
	const placementHostId = overrides?.hostId ?? hostId;
	const templateRevisionId = "55555555-5555-4555-8555-555555555555";
	return InitialPlacement.make({
		workOrder: Schema.decodeUnknownSync(WorkOrder)({
			id: workOrderId,
			createdAt: at,
			instruction: "Run the accepted coding task",
			repositorySshUrl: "git@github.com:nartc/nartctl.git",
			baseCommit: "0123456789abcdef0123456789abcdef01234567",
			templateRevisionId,
			platformConstraints: ["linux-amd64-firecracker-v1"],
			runtimeOverrides: {},
			recoveryPolicy: "continue-existing",
			requestedPreviewPorts: [],
			retentionHours: 24,
			phase: "accepted",
			pinned: false,
		}),
		agentRun: Schema.decodeUnknownSync(AgentRun)({
			id: agentRunId,
			workOrderId,
			attemptIds: [attemptId],
		}),
		attempt: Schema.decodeUnknownSync(PlacementAttempt)({
			id: attemptId,
			agentRunId,
			hostId: placementHostId,
			sandboxId,
			startedAt: at,
			state: "pending",
			epochIds: [epochId],
		}),
		sandbox: Schema.decodeUnknownSync(Sandbox)({
			id: sandboxId,
			workOrderId,
			hostId: placementHostId,
			templateRevisionId,
			desiredState: "running",
			desiredRevision: 1,
			observedLifecycle: "queued",
			currentAttemptId: attemptId,
			currentEpochId: epochId,
		}),
		initialEpoch: Schema.decodeUnknownSync(ExecutionEpoch)({
			id: epochId,
			attemptId,
			mintedBy: "controller",
			fencingToken,
			hostBootId,
			startedAt: at,
			state: "pending",
		}),
	});
};

layer(testLayer)("Controller WorkOrder ownership", (it) => {
	it.effect("atomically commits and replays a complete initial placement", () =>
		Effect.gen(function* () {
			const enrollments = yield* HostEnrollmentStore;
			yield* enrollments.enroll(
				Schema.decodeUnknownSync(EnrollHostInput)({
					hostId,
					name: "tower",
					tailscaleNodeId: "ntj8rNnjLK11CNTRL",
					platform: "linux-amd64-firecracker-v1",
				}),
				at,
			);
			const store = yield* WorkOrderStore;
			const placement = makePlacement();
			assert.deepStrictEqual(yield* store.commitInitialPlacement(placement), placement);
			assert.deepStrictEqual(
				yield* store.getInitialPlacement(placement.workOrder.id),
				placement,
			);

			let desired = yield* store.desiredForHost(placement.attempt.hostId);
			assert.strictEqual(desired.revision, 1);
			assert.deepStrictEqual(desired.workOrders, [placement.workOrder]);
			assert.deepStrictEqual(desired.agentRuns, [placement.agentRun]);
			assert.deepStrictEqual(desired.placementAttempts, [placement.attempt]);
			assert.deepStrictEqual(desired.executionEpochs, [placement.initialEpoch]);

			assert.deepStrictEqual(yield* store.commitInitialPlacement(placement), placement);
			desired = yield* store.desiredForHost(placement.attempt.hostId);
			assert.strictEqual(desired.revision, 1);

			const changed = InitialPlacement.make({
				...placement,
				workOrder: WorkOrder.make({
					...placement.workOrder,
					instruction: "A changed replay must be rejected",
				}),
			});
			const conflict = yield* store.commitInitialPlacement(changed).pipe(Effect.flip);
			assert.strictEqual(conflict._tag, "WorkOrderOwnershipConflict");
		}),
	);

	it.effect("rolls back the complete graph when any identity conflicts", () =>
		Effect.gen(function* () {
			const enrollments = yield* HostEnrollmentStore;
			yield* enrollments.enroll(
				Schema.decodeUnknownSync(EnrollHostInput)({
					hostId,
					name: "tower",
					tailscaleNodeId: "ntj8rNnjLK11CNTRL",
					platform: "linux-amd64-firecracker-v1",
				}),
				at,
			);
			const store = yield* WorkOrderStore;
			const original = makePlacement();
			yield* store.commitInitialPlacement(original);
			const conflicting = makePlacement({
				workOrderId: "12121212-1212-4212-8212-121212121212",
				agentRunId: "13131313-1313-4313-8313-131313131313",
				attemptId: "14141414-1414-4414-8414-141414141414",
				sandboxId: original.sandbox.id,
				epochId: "15151515-1515-4515-8515-151515151515",
				fencingToken: "16161616-1616-4616-8616-161616161616",
			});
			const failure = yield* store.commitInitialPlacement(conflicting).pipe(Effect.flip);
			assert.strictEqual(failure._tag, "WorkOrderOwnershipStorageError");
			const missing = yield* store
				.getInitialPlacement(conflicting.workOrder.id)
				.pipe(Effect.flip);
			assert.strictEqual(missing._tag, "WorkOrderOwnershipNotFound");
		}),
	);

	it.effect("adopts one fenced Host recovery epoch exactly once", () =>
		Effect.gen(function* () {
			const recoveryHostId = "21212121-2121-4121-8121-212121212121";
			const enrollments = yield* HostEnrollmentStore;
			yield* enrollments.enroll(
				Schema.decodeUnknownSync(EnrollHostInput)({
					hostId: recoveryHostId,
					name: "recovery-tower",
					tailscaleNodeId: "recoveryTowerNode",
					platform: "linux-amd64-firecracker-v1",
				}),
				at,
			);
			const store = yield* WorkOrderStore;
			const placement = makePlacement({
				workOrderId: "22222222-2222-4222-8222-222222222222",
				agentRunId: "23232323-2323-4232-8232-232323232323",
				attemptId: "24242424-2424-4242-8242-242424242424",
				sandboxId: "25252525-2525-4252-8252-252525252525",
				epochId: "26262626-2626-4262-8262-262626262626",
				fencingToken: "27272727-2727-4272-8272-272727272727",
				hostId: recoveryHostId,
			});
			yield* store.commitInitialPlacement(placement);

			const successor = Schema.decodeUnknownSync(ExecutionEpoch)({
				id: "28282828-2828-4282-8282-282828282828",
				attemptId: placement.attempt.id,
				parentEpochId: placement.initialEpoch.id,
				mintedBy: "host-recovery",
				fencingToken: "29292929-2929-4292-8292-292929292929",
				hostBootId,
				startedAt: recoveredAt,
				state: "running",
			});
			const interruptedParent = ExecutionEpoch.make({
				...placement.initialEpoch,
				endedAt: recoveredAt,
				state: "interrupted",
			});
			const attempt = PlacementAttempt.make({
				...placement.attempt,
				state: "running",
				epochIds: [placement.initialEpoch.id, successor.id],
			});
			const sandbox = Sandbox.make({
				...placement.sandbox,
				observedLifecycle: "waiting-for-guest-agent",
				currentEpochId: successor.id,
			});
			const observation = {
				acceptedWorkOrderIds: [placement.workOrder.id],
				sandboxes: [sandbox],
				agentRuns: [placement.agentRun],
				placementAttempts: [attempt],
				executionEpochs: [interruptedParent, successor],
			};

			yield* store.observeHostOwnership(
				placement.attempt.hostId,
				placement.initialEpoch.hostBootId,
				observation,
			);
			let desired = yield* store.desiredForHost(placement.attempt.hostId);
			assert.strictEqual(desired.revision, 2);
			assert.deepStrictEqual(desired.placementAttempts, [attempt]);
			assert.deepStrictEqual(desired.executionEpochs, [interruptedParent, successor]);
			const adopted = yield* store.getInitialPlacement(placement.workOrder.id);
			assert.deepStrictEqual(adopted.attempt, attempt);
			assert.deepStrictEqual(adopted.sandbox, sandbox);

			yield* store.observeHostOwnership(
				placement.attempt.hostId,
				placement.initialEpoch.hostBootId,
				observation,
			);
			desired = yield* store.desiredForHost(placement.attempt.hostId);
			assert.strictEqual(desired.revision, 2);
			assert.deepStrictEqual(desired.executionEpochs, [interruptedParent, successor]);
		}),
	);

	it.effect("rejects a recovery epoch minted for a different Host boot", () =>
		Effect.gen(function* () {
			const recoveryHostId = "31313131-3131-4313-8313-313131313131";
			const enrollments = yield* HostEnrollmentStore;
			yield* enrollments.enroll(
				Schema.decodeUnknownSync(EnrollHostInput)({
					hostId: recoveryHostId,
					name: "rejection-tower",
					tailscaleNodeId: "rejectionTowerNode",
					platform: "linux-amd64-firecracker-v1",
				}),
				at,
			);
			const store = yield* WorkOrderStore;
			const placement = makePlacement({
				workOrderId: "32323232-3232-4323-8323-323232323232",
				agentRunId: "33333333-3333-4333-8333-333333333333",
				attemptId: "34343434-3434-4343-8343-343434343434",
				sandboxId: "35353535-3535-4353-8353-353535353535",
				epochId: "36363636-3636-4363-8363-363636363636",
				fencingToken: "37373737-3737-4373-8373-373737373737",
				hostId: recoveryHostId,
			});
			yield* store.commitInitialPlacement(placement);
			const successor = Schema.decodeUnknownSync(ExecutionEpoch)({
				id: "38383838-3838-4383-8383-383838383838",
				attemptId: placement.attempt.id,
				parentEpochId: placement.initialEpoch.id,
				mintedBy: "host-recovery",
				fencingToken: "39393939-3939-4393-8393-393939393939",
				hostBootId: "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee",
				startedAt: recoveredAt,
				state: "running",
			});
			const conflict = yield* store
				.observeHostOwnership(placement.attempt.hostId, placement.initialEpoch.hostBootId, {
					acceptedWorkOrderIds: [placement.workOrder.id],
					sandboxes: [
						Sandbox.make({
							...placement.sandbox,
							observedLifecycle: "waiting-for-guest-agent",
							currentEpochId: successor.id,
						}),
					],
					agentRuns: [placement.agentRun],
					placementAttempts: [
						PlacementAttempt.make({
							...placement.attempt,
							state: "running",
							epochIds: [placement.initialEpoch.id, successor.id],
						}),
					],
					executionEpochs: [
						ExecutionEpoch.make({
							...placement.initialEpoch,
							endedAt: recoveredAt,
							state: "interrupted",
						}),
						successor,
					],
				})
				.pipe(Effect.flip);
			assert.strictEqual(conflict._tag, "WorkOrderOwnershipConflict");
			const desired = yield* store.desiredForHost(placement.attempt.hostId);
			assert.strictEqual(desired.revision, 1);
			assert.deepStrictEqual(desired.executionEpochs, [placement.initialEpoch]);
		}),
	);

	it.effect("preserves unknown Host-local accepted work without adopting it", () =>
		Effect.gen(function* () {
			const unknownHostId = "41414141-4141-4414-8414-414141414141";
			const enrollments = yield* HostEnrollmentStore;
			yield* enrollments.enroll(
				Schema.decodeUnknownSync(EnrollHostInput)({
					hostId: unknownHostId,
					name: "unknown-tower",
					tailscaleNodeId: "unknownTowerNode",
					platform: "linux-amd64-firecracker-v1",
				}),
				at,
			);
			const store = yield* WorkOrderStore;
			const unknown = makePlacement({
				workOrderId: "12121212-1212-4212-8212-121212121212",
				agentRunId: "13131313-1313-4313-8313-131313131313",
				attemptId: "14141414-1414-4414-8414-141414141414",
				sandboxId: "15151515-1515-4515-8515-151515151515",
				epochId: "16161616-1616-4616-8616-161616161616",
				fencingToken: "17171717-1717-4717-8717-171717171717",
				hostId: unknownHostId,
			});
			yield* store.observeHostOwnership(
				unknown.attempt.hostId,
				unknown.initialEpoch.hostBootId,
				{
					acceptedWorkOrderIds: [unknown.workOrder.id],
					sandboxes: [unknown.sandbox],
					agentRuns: [unknown.agentRun],
					placementAttempts: [unknown.attempt],
					executionEpochs: [unknown.initialEpoch],
				},
			);
			assert.deepStrictEqual(yield* store.desiredForHost(unknown.attempt.hostId), {
				revision: 0,
				workOrders: [],
				agentRuns: [],
				placementAttempts: [],
				executionEpochs: [],
			});
			const missing = yield* store
				.getInitialPlacement(unknown.workOrder.id)
				.pipe(Effect.flip);
			assert.strictEqual(missing._tag, "WorkOrderOwnershipNotFound");
		}),
	);
});
