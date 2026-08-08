import { SqliteClient } from "@effect/sql-sqlite-node";
import { assert, layer } from "@effect/vitest";
import { Sandbox, Timestamp } from "@nartctl/domain";
import { Effect, Layer, Schema } from "effect";

import {
	EnrollHostInput,
	HostEnrollmentStore,
	HostEnrollmentStoreLive,
} from "../src/enrollment.js";
import { runControllerMigrations } from "../src/migrations.js";
import { SandboxStore, SandboxStoreLive } from "../src/sandboxes.js";

const sqlLayer = SqliteClient.layer({ filename: ":memory:" });
const dataLayer = Layer.merge(
	sqlLayer,
	Layer.effectDiscard(runControllerMigrations).pipe(Layer.provide(sqlLayer)),
);
const testLayer = Layer.merge(
	HostEnrollmentStoreLive.pipe(Layer.provide(dataLayer)),
	SandboxStoreLive.pipe(Layer.provide(dataLayer)),
);
const at = Schema.decodeUnknownSync(Timestamp)("2026-08-07T15:00:00Z");
const decodeSandbox = Schema.decodeUnknownSync(Sandbox);

layer(testLayer)("Controller Sandbox storage", (it) => {
	it.effect("owns monotonic desired Sandbox state and advances the Host revision", () =>
		Effect.gen(function* () {
			const enrollments = yield* HostEnrollmentStore;
			const host = yield* enrollments.enroll(
				Schema.decodeUnknownSync(EnrollHostInput)({
					hostId: "11111111-1111-4111-8111-111111111111",
					name: "tower",
					tailscaleNodeId: "ntj8rNnjLK11CNTRL",
					platform: "linux-amd64-firecracker-v1",
				}),
				at,
			);
			const sandboxes = yield* SandboxStore;
			const initial = decodeSandbox({
				id: "33333333-3333-4333-8333-333333333333",
				workOrderId: "44444444-4444-4444-8444-444444444444",
				hostId: host.hostId,
				templateRevisionId: "55555555-5555-4555-8555-555555555555",
				desiredState: "running",
				desiredRevision: 1,
				observedLifecycle: "queued",
			});
			assert.deepStrictEqual(yield* sandboxes.put(initial), initial);
			let desired = yield* sandboxes.desiredForHost(host.hostId);
			assert.strictEqual(desired.revision, 1);
			assert.deepStrictEqual(desired.sandboxes, [initial]);

			assert.deepStrictEqual(yield* sandboxes.put(initial), initial);
			desired = yield* sandboxes.desiredForHost(host.hostId);
			assert.strictEqual(desired.revision, 1);

			const parked = decodeSandbox({
				...initial,
				desiredState: "parked",
				desiredRevision: 2,
				observedLifecycle: "parking",
			});
			assert.deepStrictEqual(yield* sandboxes.put(parked), parked);
			desired = yield* sandboxes.desiredForHost(host.hostId);
			assert.strictEqual(desired.revision, 2);
			assert.deepStrictEqual(desired.sandboxes, [parked]);

			const stale = yield* sandboxes
				.put(
					decodeSandbox({
						...parked,
						desiredState: "running",
						desiredRevision: 1,
					}),
				)
				.pipe(Effect.flip);
			assert.strictEqual(stale._tag, "SandboxConflict");
			if (stale._tag !== "SandboxConflict") return assert.fail("expected SandboxConflict");
			assert.match(stale.detail, /must advance/);

			const rebound = yield* sandboxes
				.put(
					decodeSandbox({
						...parked,
						workOrderId: "66666666-6666-4666-8666-666666666666",
						desiredRevision: 3,
					}),
				)
				.pipe(Effect.flip);
			assert.strictEqual(rebound._tag, "SandboxConflict");
			if (rebound._tag !== "SandboxConflict") return assert.fail("expected SandboxConflict");
			assert.match(rebound.detail, /immutable identity/);
			assert.deepStrictEqual(yield* sandboxes.get(initial.id), parked);

			const discarded = yield* sandboxes.discard(initial.id);
			assert.strictEqual(discarded.desiredState, "destroyed");
			assert.strictEqual(discarded.desiredRevision, 3);
			assert.strictEqual(discarded.observedLifecycle, "destroying");
			assert.deepStrictEqual(yield* sandboxes.discard(initial.id), discarded);
			desired = yield* sandboxes.desiredForHost(host.hostId);
			assert.strictEqual(desired.revision, 3);
		}),
	);
});
