import { SqliteClient } from "@effect/sql-sqlite-node";
import { assert, layer } from "@effect/vitest";
import {
	AgentRun,
	BaseImageBuildId,
	ExecutionEpoch,
	PlacementAttempt,
	Sandbox,
	Timestamp,
	WorkOrder,
} from "@nartctl/domain";
import { decodeProtocolMessage, PROTOCOL_VERSION } from "@nartctl/protocol";
import { Effect, Layer, Schema } from "effect";
import * as Socket from "effect/unstable/socket/Socket";

import {
	BaseImageStore,
	BaseImageStoreLive,
	RegisterEnvironmentRevisionInput,
	StartBaseImageBuildInput,
} from "../src/base-images.js";
import {
	AuthenticatedTailnetPeer,
	EnrollHostInput,
	HostEnrollmentStore,
	HostEnrollmentStoreLive,
} from "../src/enrollment.js";
import { HostResyncStore, HostResyncStoreLive } from "../src/host-resync.js";
import { ControllerSessionIdentity, serveAuthenticatedHostSession } from "../src/host-session.js";
import { runControllerMigrations } from "../src/migrations.js";
import { SandboxExerciseStoreLive } from "../src/sandbox-exercises.js";
import { SandboxStoreLive } from "../src/sandboxes.js";
import { TailnetIdentity } from "../src/tailnet-identity.js";
import { InitialPlacement, WorkOrderStore, WorkOrderStoreLive } from "../src/work-orders.js";

const hostId = "11111111-1111-4111-8111-111111111111";
const hostBootId = "88888888-8888-4888-8888-888888888888";
const hostNodeId = "ntj8rNnjLK11CNTRL";
const remoteAddress = "100.78.55.86:42000";
const controller = Schema.decodeUnknownSync(ControllerSessionIdentity)({
	stableNodeId: "nibEFqbuvF11CNTRL",
	incarnationId: "99999999-9999-4999-8999-999999999999",
	agentVersion: "v0.6.0",
});
const at = (value: string) => Schema.decodeUnknownSync(Timestamp)(value);

const sqlLayer = SqliteClient.layer({ filename: ":memory:" });
const dataLayer = Layer.merge(
	sqlLayer,
	Layer.effectDiscard(runControllerMigrations).pipe(Layer.provide(sqlLayer)),
);
const enrollmentLayer = HostEnrollmentStoreLive.pipe(Layer.provide(dataLayer));
const peer = Schema.decodeUnknownSync(AuthenticatedTailnetPeer)({
	stableNodeId: hostNodeId,
	address: remoteAddress,
});
const identityLayer = TailnetIdentity.fromWhoIs(() => Effect.succeed(peer));
const testLayer = Layer.mergeAll(
	enrollmentLayer,
	BaseImageStoreLive.pipe(Layer.provide(dataLayer)),
	SandboxExerciseStoreLive.pipe(Layer.provide(dataLayer)),
	SandboxStoreLive.pipe(Layer.provide(dataLayer)),
	WorkOrderStoreLive.pipe(Layer.provide(dataLayer)),
	HostResyncStoreLive.pipe(Layer.provide(dataLayer)),
	identityLayer,
);

const makeSocket = (incoming: ReadonlyArray<string>, outgoing: Array<string>): Socket.Socket =>
	Socket.make({
		runRaw: (handler) =>
			Effect.forEach(
				incoming,
				(encoded) => {
					const handled = handler(encoded);
					return handled === undefined ? Effect.void : handled;
				},
				{ discard: true },
			),
		writer: Effect.succeed((chunk) =>
			Effect.sync(() => {
				assert.strictEqual(typeof chunk, "string");
				if (typeof chunk === "string") outgoing.push(chunk);
			}),
		),
	});

layer(testLayer)("Host session resync gate", (it) => {
	it.effect("requires an inventory snapshot before sending actionable desired state", () =>
		Effect.gen(function* () {
			const enrollments = yield* HostEnrollmentStore;
			const host = yield* enrollments.enroll(
				Schema.decodeUnknownSync(EnrollHostInput)({
					hostId,
					name: "tower",
					tailscaleNodeId: hostNodeId,
					platform: "linux-amd64-firecracker-v1",
				}),
				at("2026-08-06T12:00:00Z"),
			);
			const images = yield* BaseImageStore;
			const workOrders = yield* WorkOrderStore;
			const environment = yield* images.registerEnvironment(
				Schema.decodeUnknownSync(RegisterEnvironmentRevisionInput)({
					environmentId: "30303030-3030-4030-8030-303030303030",
					revisionId: "20202020-2020-4020-8020-202020202020",
					revision: 1,
					name: "debian-13-slim",
					variants: [
						{
							platform: "linux-amd64-firecracker-v1",
							baseImageSource: "docker.io/library/debian",
							baseImageDigest:
								"sha256:32ccbb2ff8fdcb839bbe9c03c33e4e962b51fe8859249f821638d674b0b88d66",
							guestVersion: "v0.6.0",
							preparation: [],
						},
					],
				}),
				at("2026-08-06T12:00:00Z"),
			);
			yield* images.startBuild(
				Schema.decodeUnknownSync(StartBaseImageBuildInput)({
					environmentRevisionId: environment.revisionId,
					hostName: host.name,
					diskGiB: 4,
					vcpus: 2,
					memoryMiB: 2048,
				}),
				host,
				Schema.decodeUnknownSync(BaseImageBuildId)("10101010-1010-4010-8010-101010101010"),
				at("2026-08-06T12:01:00Z"),
			);
			yield* workOrders.commitInitialPlacement(
				InitialPlacement.make({
					workOrder: Schema.decodeUnknownSync(WorkOrder)({
						id: "44444444-4444-4444-8444-444444444444",
						createdAt: at("2026-08-06T12:01:00Z"),
						instruction: "Recover the accepted coding task",
						repositorySshUrl: "git@github.com:nartc/nartctl.git",
						baseCommit: "0123456789abcdef0123456789abcdef01234567",
						templateRevisionId: "55555555-5555-4555-8555-555555555555",
						platformConstraints: ["linux-amd64-firecracker-v1"],
						runtimeOverrides: {},
						recoveryPolicy: "continue-existing",
						requestedPreviewPorts: [],
						retentionHours: 24,
						phase: "accepted",
						pinned: false,
					}),
					agentRun: Schema.decodeUnknownSync(AgentRun)({
						id: "66666666-6666-4666-8666-666666666666",
						workOrderId: "44444444-4444-4444-8444-444444444444",
						attemptIds: ["77777777-7777-4777-8777-777777777777"],
					}),
					attempt: Schema.decodeUnknownSync(PlacementAttempt)({
						id: "77777777-7777-4777-8777-777777777777",
						agentRunId: "66666666-6666-4666-8666-666666666666",
						hostId: host.hostId,
						sandboxId: "33333333-3333-4333-8333-333333333333",
						startedAt: at("2026-08-06T12:01:00Z"),
						state: "pending",
						epochIds: ["aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"],
					}),
					sandbox: Schema.decodeUnknownSync(Sandbox)({
						id: "33333333-3333-4333-8333-333333333333",
						workOrderId: "44444444-4444-4444-8444-444444444444",
						hostId: host.hostId,
						templateRevisionId: "55555555-5555-4555-8555-555555555555",
						desiredState: "running",
						desiredRevision: 1,
						observedLifecycle: "recovering",
						currentAttemptId: "77777777-7777-4777-8777-777777777777",
						currentEpochId: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
					}),
					initialEpoch: Schema.decodeUnknownSync(ExecutionEpoch)({
						id: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
						attemptId: "77777777-7777-4777-8777-777777777777",
						mintedBy: "controller",
						fencingToken: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
						hostBootId,
						startedAt: at("2026-08-06T12:01:00Z"),
						state: "pending",
					}),
				}),
			);

			const hello = JSON.stringify({
				_tag: "HostHello",
				protocolVersion: PROTOCOL_VERSION,
				hostId,
				tailscaleNodeId: hostNodeId,
				bootId: hostBootId,
				agentVersion: "v0.6.0",
				platform: "linux-amd64-firecracker-v1",
				capacity: { maxVms: 3, activeVms: 0 },
				dependencies: { firecracker: true, kvm: true },
				gitSshIdentity: {
					displayName: "tower-github",
					publicKeyFingerprint: "SHA256:tower",
					readiness: "needs-owner-unlock",
				},
				firstAvailableSequence: 0,
				lastProducedSequence: 0,
				lastAcknowledgedSequence: 0,
			});
			const snapshot = JSON.stringify({
				_tag: "ObservedSnapshot",
				protocolVersion: PROTOCOL_VERSION,
				hostId,
				bootId: hostBootId,
				restartEvidence: { classification: "unknown" },
				acceptedWorkOrderIds: [],
				sandboxes: [],
				agentRuns: [],
				placementAttempts: [],
				executionEpochs: [],
				sandboxInventory: [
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
				],
				freeDiskBytes: 1024,
				firstAvailableSequence: 0,
				lastProducedSequence: 0,
				lastAcknowledgedSequence: 0,
				baseImages: [],
				sandboxExercises: [],
				workOrderExecutions: [],
			});
			const outgoing: Array<string> = [];
			yield* Effect.scoped(
				serveAuthenticatedHostSession(
					makeSocket([hello, snapshot], outgoing),
					remoteAddress,
					controller,
				),
			);

			const messages = yield* Effect.forEach(outgoing, decodeProtocolMessage);
			assert.lengthOf(messages, 3);
			assert.strictEqual(messages[0]?._tag, "ControllerHello");
			const inventory = messages[1];
			assert.strictEqual(inventory?._tag, "DesiredState");
			if (inventory?._tag === "DesiredState") {
				assert.strictEqual(inventory.mode, "inventory");
				assert.strictEqual(inventory.revision, 0);
				assert.lengthOf(inventory.baseImageBuilds, 0);
			}
			const reconcile = messages[2];
			assert.strictEqual(reconcile?._tag, "DesiredState");
			if (reconcile?._tag === "DesiredState") {
				assert.strictEqual(reconcile.mode, "reconcile");
				assert.strictEqual(reconcile.revision, 2);
				assert.lengthOf(reconcile.baseImageBuilds, 1);
				assert.lengthOf(reconcile.sandboxes, 1);
				assert.lengthOf(reconcile.acceptedWorkOrders, 1);
				assert.lengthOf(reconcile.agentRuns, 1);
				assert.lengthOf(reconcile.placementAttempts, 1);
				assert.lengthOf(reconcile.executionEpochs, 1);
				assert.strictEqual(
					reconcile.sandboxes[0]?.id,
					"33333333-3333-4333-8333-333333333333",
				);
			}
			const resyncs = yield* HostResyncStore;
			const state = yield* resyncs.get(host.hostId);
			assert.strictEqual(state.status, "synchronized");
			assert.strictEqual(state.restartEvidence.classification, "unknown");
			assert.lengthOf(state.sandboxInventory, 1);
			assert.strictEqual(
				state.sandboxInventory[0]?.sandboxId,
				"33333333-3333-4333-8333-333333333333",
			);
			assert.strictEqual(
				state.recoveryPlans[0]?.sandboxId,
				state.sandboxInventory[0]?.sandboxId,
			);
			assert.strictEqual(state.recoveryPlans[0]?.disposition, "cold-boot-disk");
		}),
	);
});
