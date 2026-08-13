import { createServer } from "node:http";

import { NodeHttpServer } from "@effect/platform-node";
import { SqliteClient } from "@effect/sql-sqlite-node";
import { assert, layer } from "@effect/vitest";
import { ControllerPlacedWorkOrder } from "@nartctl/controller-client";
import {
	BaseImageBuildId,
	BootId,
	ExecutionEpoch,
	IncarnationId,
	PlacementAttempt,
	Sandbox,
	Timestamp,
} from "@nartctl/domain";
import {
	HostRestartEvidence,
	ObservedBaseImage,
	ObservedSandboxInventory,
	ObservedWorkOrderExecution,
} from "@nartctl/protocol";
import { Effect, Layer, Schema } from "effect";
import { HttpRouter, HttpServer } from "effect/unstable/http";
import {
	BaseImageBuild,
	BaseImageStore,
	BaseImageStoreLive,
	RegisterEnvironmentRevisionInput,
	StartBaseImageBuildInput,
} from "../src/base-images.js";
import {
	EnrollHostInput,
	HostEnrollmentStore,
	HostEnrollmentStoreLive,
} from "../src/enrollment.js";
import { HostResyncStore, HostResyncStoreLive } from "../src/host-resync.js";
import { runControllerMigrations } from "../src/migrations.js";
import { SandboxExerciseStoreLive } from "../src/sandbox-exercises.js";
import { SandboxStoreLive } from "../src/sandboxes.js";
import { HostRecoveryResponse, userApiRoutes } from "../src/user-api.js";
import { WorkOrderStore, WorkOrderStoreLive } from "../src/work-orders.js";

const incarnationId = Schema.decodeUnknownSync(IncarnationId)(
	"99999999-9999-4999-8999-999999999999",
);
const sqlLayer = SqliteClient.layer({ filename: ":memory:" });
const dataLayer = Layer.merge(
	sqlLayer,
	Layer.effectDiscard(runControllerMigrations).pipe(Layer.provide(sqlLayer)),
);
const enrollmentLayer = HostEnrollmentStoreLive.pipe(Layer.provide(dataLayer));
const baseImageLayer = BaseImageStoreLive.pipe(Layer.provide(dataLayer));
const sandboxExerciseLayer = SandboxExerciseStoreLive.pipe(Layer.provide(dataLayer));
const sandboxLayer = SandboxStoreLive.pipe(Layer.provide(dataLayer));
const hostResyncLayer = HostResyncStoreLive.pipe(Layer.provide(dataLayer));
const workOrderLayer = WorkOrderStoreLive.pipe(Layer.provide(dataLayer));
const serverLayer = NodeHttpServer.layer(createServer, {
	host: "127.0.0.1",
	port: 0,
});
const dependencies = Layer.mergeAll(
	serverLayer,
	enrollmentLayer,
	baseImageLayer,
	sandboxExerciseLayer,
	sandboxLayer,
	hostResyncLayer,
	workOrderLayer,
);
const testLayer = HttpRouter.serve(userApiRoutes(incarnationId), {
	disableLogger: true,
}).pipe(Layer.provideMerge(dependencies));

layer(testLayer)("Controller user API", (it) => {
	it.effect("enrolls, revokes, and restores a reviewed Host binding", () =>
		Effect.gen(function* () {
			const server = yield* HttpServer.HttpServer;
			if (server.address._tag !== "TcpAddress") {
				return assert.fail("expected TCP test server");
			}
			const port = server.address.port;
			const enrollment = {
				hostId: "bcb79378-96ae-4ad0-a7b7-2801e234b6c4",
				name: "tower",
				tailscaleNodeId: "ntj8rNnjLK11CNTRL",
				platform: "linux-amd64-firecracker-v1",
			};
			const response = yield* Effect.tryPromise(() =>
				fetch(`http://127.0.0.1:${port}/v1/hosts/enroll`, {
					method: "POST",
					headers: { "Content-Type": "application/json" },
					body: JSON.stringify(enrollment),
				}),
			);
			assert.strictEqual(response.status, 200);
			const body = yield* Effect.tryPromise(() => response.json());
			assert.deepInclude(body, {
				hostId: "bcb79378-96ae-4ad0-a7b7-2801e234b6c4",
				tailscaleNodeId: "ntj8rNnjLK11CNTRL",
				enrollmentState: "enrolled",
			});

			const revokedResponse = yield* Effect.tryPromise(() =>
				fetch(`http://127.0.0.1:${port}/v1/hosts/unenroll`, {
					method: "POST",
					headers: { "Content-Type": "application/json" },
					body: JSON.stringify({ name: "tower" }),
				}),
			);
			assert.strictEqual(revokedResponse.status, 200);
			const revoked = yield* Effect.tryPromise(() => revokedResponse.json());
			assert.deepInclude(revoked, {
				hostId: enrollment.hostId,
				name: enrollment.name,
				enrollmentState: "revoked",
			});

			const restoredResponse = yield* Effect.tryPromise(() =>
				fetch(`http://127.0.0.1:${port}/v1/hosts/enroll`, {
					method: "POST",
					headers: { "Content-Type": "application/json" },
					body: JSON.stringify(enrollment),
				}),
			);
			assert.strictEqual(restoredResponse.status, 200);
			const restored = yield* Effect.tryPromise(() => restoredResponse.json());
			assert.deepInclude(restored, {
				hostId: enrollment.hostId,
				name: enrollment.name,
				enrollmentState: "enrolled",
			});

			const missingResponse = yield* Effect.tryPromise(() =>
				fetch(`http://127.0.0.1:${port}/v1/hosts/unenroll`, {
					method: "POST",
					headers: { "Content-Type": "application/json" },
					body: JSON.stringify({ name: "missing-host" }),
				}),
			);
			assert.strictEqual(missingResponse.status, 404);
		}),
	);

	it.effect("registers an Environment and starts an observable base-image build", () =>
		Effect.gen(function* () {
			const server = yield* HttpServer.HttpServer;
			if (server.address._tag !== "TcpAddress") {
				return assert.fail("expected TCP test server");
			}
			const baseUrl = `http://127.0.0.1:${server.address.port}`;
			const host = {
				hostId: "41414141-4141-4141-8141-414141414141",
				name: "image-host",
				tailscaleNodeId: "imageHost111CNTRL",
				platform: "linux-amd64-firecracker-v1",
			};
			const enrollmentResponse = yield* Effect.tryPromise(() =>
				fetch(`${baseUrl}/v1/hosts/enroll`, {
					method: "POST",
					headers: { "Content-Type": "application/json" },
					body: JSON.stringify(host),
				}),
			);
			assert.strictEqual(enrollmentResponse.status, 200);

			const environment = {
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
						guestVersion: "v0.3.1",
						preparation: [],
					},
				],
			};
			const environmentResponse = yield* Effect.tryPromise(() =>
				fetch(`${baseUrl}/v1/environments/revisions`, {
					method: "POST",
					headers: { "Content-Type": "application/json" },
					body: JSON.stringify(environment),
				}),
			);
			assert.strictEqual(environmentResponse.status, 200);

			const buildResponse = yield* Effect.tryPromise(() =>
				fetch(`${baseUrl}/v1/base-images/builds`, {
					method: "POST",
					headers: { "Content-Type": "application/json" },
					body: JSON.stringify({
						environmentRevisionId: environment.revisionId,
						hostName: host.name,
						diskGiB: 4,
						vcpus: 2,
						memoryMiB: 2048,
					}),
				}),
			);
			assert.strictEqual(buildResponse.status, 202);
			const buildBody = yield* Effect.tryPromise(
				(): Promise<unknown> => buildResponse.json(),
			);
			const build = yield* Schema.decodeUnknownEffect(BaseImageBuild)(buildBody, {
				onExcessProperty: "error",
			});
			assert.strictEqual(build.environmentRevisionId, environment.revisionId);
			assert.strictEqual(build.hostId, host.hostId);
			assert.strictEqual(build.status, "pending");
			assert.strictEqual(build.architecture, "amd64");
			const variant = environment.variants[0];
			if (variant === undefined) return assert.fail("expected Environment variant");
			assert.strictEqual(
				build.sourceImage,
				`${variant.baseImageSource}@${variant.baseImageDigest}`,
			);

			const getResponse = yield* Effect.tryPromise(() =>
				fetch(`${baseUrl}/v1/base-images/builds/${build.buildId}`),
			);
			assert.strictEqual(getResponse.status, 200);
			const persistedBody = yield* Effect.tryPromise(
				(): Promise<unknown> => getResponse.json(),
			);
			const persisted = yield* Schema.decodeUnknownEffect(BaseImageBuild)(persistedBody, {
				onExcessProperty: "error",
			});
			assert.strictEqual(persisted.buildId, build.buildId);
			assert.strictEqual(persisted.status, "pending");
		}),
	);

	it.effect("returns the last accepted read-only Host recovery state", () =>
		Effect.gen(function* () {
			const server = yield* HttpServer.HttpServer;
			if (server.address._tag !== "TcpAddress") {
				return assert.fail("expected TCP test server");
			}
			const port = server.address.port;
			const enrollments = yield* HostEnrollmentStore;
			const host = yield* enrollments.enroll(
				Schema.decodeUnknownSync(EnrollHostInput)({
					hostId: "71717171-7171-4171-8171-717171717171",
					name: "recovery-host",
					tailscaleNodeId: "recoveryHost111CNTRL",
					platform: "linux-amd64-firecracker-v1",
				}),
				Schema.decodeUnknownSync(Timestamp)("2026-08-07T16:00:00Z"),
			);
			const bootId = Schema.decodeUnknownSync(BootId)("72727272-7272-4272-8272-727272727272");
			const resyncs = yield* HostResyncStore;
			yield* resyncs.begin(
				host.hostId,
				bootId,
				incarnationId,
				Schema.decodeUnknownSync(Timestamp)("2026-08-07T16:01:00Z"),
			);
			yield* resyncs.complete(
				host.hostId,
				bootId,
				incarnationId,
				HostRestartEvidence.make({ classification: "unknown" }),
				[],
				[],
				[
					Schema.decodeUnknownSync(ObservedSandboxInventory)({
						sandboxId: "73737373-7373-4373-8373-737373737373",
						diskState: "present",
						diskSizeBytes: 4294967296,
						recoveryState: "ready",
						runtimeState: "absent",
						runtimeReason: "runtime-state-absent",
					}),
				],
				Schema.decodeUnknownSync(Timestamp)("2026-08-07T16:01:01Z"),
			);

			const response = yield* Effect.tryPromise(() =>
				fetch(`http://127.0.0.1:${port}/v1/recovery/hosts/recovery-host`),
			);
			assert.strictEqual(response.status, 200);
			const body = yield* Effect.tryPromise((): Promise<unknown> => response.json());
			const decoded = yield* Schema.decodeUnknownEffect(HostRecoveryResponse)(body, {
				onExcessProperty: "error",
			});
			assert.strictEqual(decoded.host.hostId, host.hostId);
			assert.strictEqual(decoded.host.name, host.name);
			assert.strictEqual(decoded.resync.currentBootId, bootId);
			assert.strictEqual(decoded.resync.status, "synchronized");
			assert.strictEqual(
				decoded.resync.recoveryPlans[0]?.disposition,
				"preserve-unrecognized",
			);
		}),
	);

	it.effect("places an immutable WorkOrder on the synchronized base-image Host", () =>
		Effect.gen(function* () {
			const server = yield* HttpServer.HttpServer;
			if (server.address._tag !== "TcpAddress") {
				return assert.fail("expected TCP test server");
			}
			const port = server.address.port;
			const now = Schema.decodeUnknownSync(Timestamp)("2026-08-07T22:00:00Z");
			const hostBootId = Schema.decodeUnknownSync(BootId)(
				"88888888-8888-4888-8888-888888888888",
			);
			const enrollments = yield* HostEnrollmentStore;
			const host = yield* enrollments.enroll(
				Schema.decodeUnknownSync(EnrollHostInput)({
					hostId: "81818181-8181-4181-8181-818181818181",
					name: "work-host",
					tailscaleNodeId: "workHost111CNTRL",
					platform: "linux-amd64-firecracker-v1",
				}),
				now,
			);
			const images = yield* BaseImageStore;
			const environment = yield* images.registerEnvironment(
				Schema.decodeUnknownSync(RegisterEnvironmentRevisionInput)({
					environmentId: "82828282-8282-4282-8282-828282828282",
					revisionId: "83838383-8383-4383-8383-838383838383",
					revision: 1,
					name: "work-debian",
					variants: [
						{
							platform: "linux-amd64-firecracker-v1",
							baseImageSource: "docker.io/library/debian",
							baseImageDigest: `sha256:${"a".repeat(64)}`,
							guestVersion: "v0.9.0",
							preparation: [],
						},
					],
				}),
				now,
			);
			const build = yield* images.startBuild(
				Schema.decodeUnknownSync(StartBaseImageBuildInput)({
					environmentRevisionId: environment.revisionId,
					hostName: host.name,
					diskGiB: 4,
					vcpus: 2,
					memoryMiB: 2048,
				}),
				host,
				Schema.decodeUnknownSync(BaseImageBuildId)("84848484-8484-4484-8484-848484848484"),
				now,
			);
			yield* images.observe(
				host.hostId,
				[
					Schema.decodeUnknownSync(ObservedBaseImage)({
						buildId: build.buildId,
						environmentRevisionId: environment.revisionId,
						status: "succeeded",
						baseImageId: "c".repeat(64),
						diskDigest: `sha256:${"d".repeat(64)}`,
						cached: false,
						detail: "base image published",
					}),
				],
				now,
			);
			const resyncs = yield* HostResyncStore;
			yield* resyncs.begin(host.hostId, hostBootId, incarnationId, now);
			yield* resyncs.complete(
				host.hostId,
				hostBootId,
				incarnationId,
				HostRestartEvidence.make({ classification: "unknown" }),
				[],
				[],
				[],
				now,
			);

			const response = yield* Effect.tryPromise(() =>
				fetch(`http://127.0.0.1:${port}/v1/work-orders`, {
					method: "POST",
					headers: { "Content-Type": "application/json" },
					body: JSON.stringify({
						baseImageBuildId: build.buildId,
						instruction: "Prove the first WorkOrder path",
						repositorySshUrl: "git@github.com:nartc/nartctl.git",
						baseCommit: "0123456789abcdef0123456789abcdef01234567",
						repositoryBundle: {
							digest: "sha256:1e6ed65d77d6364eeaed5a745ba5c4985ae2b700dd85d7cf7f027bdf294a33fc",
							sizeBytes: 6,
							dataBase64: "YnVuZGxl",
						},
						command: {
							argv: ["/bin/sh", "-c", "printf nartctl-work-order"],
							workingDirectory: "/workspace",
							environment: {},
							timeoutSeconds: 30,
							maxOutputBytes: 65536,
						},
					}),
				}),
			);
			assert.strictEqual(response.status, 202);
			const placed = yield* Schema.decodeUnknownEffect(ControllerPlacedWorkOrder)(
				yield* Effect.tryPromise((): Promise<unknown> => response.json()),
				{ onExcessProperty: "error" },
			);
			assert.strictEqual(placed.placement.attempt.hostId, host.hostId);
			assert.strictEqual(placed.placement.initialEpoch.hostBootId, hostBootId);
			assert.strictEqual(placed.execution.status, "pending");
			assert.strictEqual(placed.execution.launch.baseImageId, "c".repeat(64));
			assert.deepStrictEqual(
				{ ...placed.execution.launch.repository },
				{
					repositorySshUrl: "git@github.com:nartc/nartctl.git",
					baseCommit: "0123456789abcdef0123456789abcdef01234567",
					bundleDigest:
						"sha256:1e6ed65d77d6364eeaed5a745ba5c4985ae2b700dd85d7cf7f027bdf294a33fc",
					bundleSizeBytes: 6,
					workspacePath: "/workspace",
				},
			);

			const getResponse = yield* Effect.tryPromise(() =>
				fetch(`http://127.0.0.1:${port}/v1/work-orders/${placed.placement.workOrder.id}`),
			);
			assert.strictEqual(getResponse.status, 200);
			const persisted = yield* Schema.decodeUnknownEffect(ControllerPlacedWorkOrder)(
				yield* Effect.tryPromise((): Promise<unknown> => getResponse.json()),
				{ onExcessProperty: "error" },
			);
			assert.deepStrictEqual(persisted, placed);

			const discardResponse = yield* Effect.tryPromise(() =>
				fetch(
					`http://127.0.0.1:${port}/v1/sandboxes/${placed.placement.sandbox.id}/discard`,
					{ method: "POST" },
				),
			);
			assert.strictEqual(discardResponse.status, 409);

			const completedAt = Schema.decodeUnknownSync(Timestamp)("2026-08-07T22:01:00Z");
			const guestBootId = Schema.decodeUnknownSync(BootId)(
				"89898989-8989-4989-8989-898989898989",
			);
			const completedAttempt = PlacementAttempt.make({
				...placed.placement.attempt,
				endedAt: completedAt,
				state: "succeeded",
			});
			const completedEpoch = ExecutionEpoch.make({
				...placed.placement.initialEpoch,
				endedAt: completedAt,
				state: "succeeded",
			});
			const readySandbox = Sandbox.make({
				...placed.placement.sandbox,
				observedLifecycle: "ready",
				guestBootId,
			});
			const repository = placed.execution.launch.repository;
			if (repository === undefined) return assert.fail("expected repository evidence");
			const execution = ObservedWorkOrderExecution.make({
				workOrderId: placed.placement.workOrder.id,
				sandboxId: placed.placement.sandbox.id,
				status: "succeeded",
				guestBootId,
				repository: {
					repositorySshUrl: repository.repositorySshUrl,
					baseCommit: repository.baseCommit,
					bundleDigest: repository.bundleDigest,
					bundleSizeBytes: repository.bundleSizeBytes,
					workspacePath: repository.workspacePath,
				},
				detail: "WorkOrder completed",
			});
			const workOrders = yield* WorkOrderStore;
			yield* workOrders.observeHostOwnership(
				host.hostId,
				hostBootId,
				{
					acceptedWorkOrderIds: [placed.placement.workOrder.id],
					sandboxes: [readySandbox],
					agentRuns: [placed.placement.agentRun],
					placementAttempts: [completedAttempt],
					executionEpochs: [completedEpoch],
					executions: [execution],
				},
				completedAt,
			);

			const completedDiscardResponse = yield* Effect.tryPromise(() =>
				fetch(
					`http://127.0.0.1:${port}/v1/sandboxes/${placed.placement.sandbox.id}/discard`,
					{ method: "POST" },
				),
			);
			assert.strictEqual(completedDiscardResponse.status, 202);
			const discarded = yield* Schema.decodeUnknownEffect(Sandbox)(
				yield* Effect.tryPromise((): Promise<unknown> => completedDiscardResponse.json()),
				{ onExcessProperty: "error" },
			);
			assert.strictEqual(discarded.desiredState, "destroyed");
			assert.strictEqual(discarded.desiredRevision, 2);
			assert.strictEqual(discarded.observedLifecycle, "destroying");
		}),
	);
});
