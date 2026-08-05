import { SqliteClient } from "@effect/sql-sqlite-node";
import { assert, layer } from "@effect/vitest";
import { Timestamp } from "@nartctl/domain";
import { Effect, Layer, Schema } from "effect";

import {
	AuthenticatedTailnetPeer,
	EnrollHostInput,
	HostEnrollmentStore,
	HostEnrollmentStoreLive,
} from "../src/enrollment.js";
import { runControllerMigrations } from "../src/migrations.js";

const towerId = "11111111-1111-4111-8111-111111111111";
const otherHostId = "22222222-2222-4222-8222-222222222222";
const now = "2026-08-04T21:30:00Z";
const later = "2026-08-04T21:31:00Z";

const decodeEnrollment = Schema.decodeUnknownSync(EnrollHostInput);
const decodePeer = Schema.decodeUnknownSync(AuthenticatedTailnetPeer);
const decodeTimestamp = Schema.decodeUnknownSync(Timestamp);

const tower = decodeEnrollment({
	hostId: towerId,
	name: "tower",
	tailscaleNodeId: "ntj8rNnjLK11CNTRL",
	platform: "linux-amd64-firecracker-v1",
});

const SqlLayer = SqliteClient.layer({ filename: ":memory:" });
const MigratedSqlLayer = Layer.merge(
	SqlLayer,
	Layer.effectDiscard(runControllerMigrations).pipe(Layer.provide(SqlLayer)),
);
const TestLayer = HostEnrollmentStoreLive.pipe(Layer.provideMerge(MigratedSqlLayer));

layer(TestLayer)("Host enrollment", (it) => {
	it.effect("persists an idempotent reviewed binding", () =>
		Effect.gen(function* () {
			const store = yield* HostEnrollmentStore;
			const created = yield* store.enroll(tower, decodeTimestamp(now));
			const repeated = yield* store.enroll(tower, decodeTimestamp(later));
			const loaded = yield* store.get(tower.hostId);

			assert.strictEqual(created.hostId, tower.hostId);
			assert.strictEqual(created.tailscaleNodeId, tower.tailscaleNodeId);
			assert.strictEqual(repeated.createdAt, created.createdAt);
			assert.deepStrictEqual(loaded, repeated);
		}),
	);

	it.effect("accepts an authenticated session from an enrolled or cordoned Host", () =>
		Effect.gen(function* () {
			const store = yield* HostEnrollmentStore;
			yield* store.enroll(tower, decodeTimestamp(now));
			const cordoned = yield* store.cordon(tower.hostId, decodeTimestamp(later));
			const authorized = yield* store.authorizeSession({
				hostId: tower.hostId,
				claimedTailscaleNodeId: tower.tailscaleNodeId,
				platform: tower.platform,
				peer: decodePeer({
					stableNodeId: tower.tailscaleNodeId,
					address: "100.78.55.86:42720",
				}),
			});

			assert.strictEqual(cordoned.enrollmentState, "cordoned");
			assert.strictEqual(authorized.enrollmentState, "cordoned");
		}),
	);

	it.effect("rejects a stolen node even when it claims tower's Host ID", () =>
		Effect.gen(function* () {
			const store = yield* HostEnrollmentStore;
			yield* store.enroll(tower, decodeTimestamp(now));
			const error = yield* store
				.authorizeSession({
					hostId: tower.hostId,
					claimedTailscaleNodeId: tower.tailscaleNodeId,
					platform: tower.platform,
					peer: decodePeer({
						stableNodeId: "stolenNode111CNTRL",
						address: "100.100.100.100:42720",
					}),
				})
				.pipe(Effect.flip);

			assert.strictEqual(error._tag, "HostSessionRejected");
			if (error._tag === "HostSessionRejected") {
				assert.strictEqual(error.reason, "wrong-tailnet-node");
			}
		}),
	);

	it.effect("rejects a HostHello that lies about its authenticated node", () =>
		Effect.gen(function* () {
			const store = yield* HostEnrollmentStore;
			yield* store.enroll(tower, decodeTimestamp(now));
			const error = yield* store
				.authorizeSession({
					hostId: tower.hostId,
					claimedTailscaleNodeId: "anotherClaim111CNTRL",
					platform: tower.platform,
					peer: decodePeer({
						stableNodeId: tower.tailscaleNodeId,
						address: "100.78.55.86:42720",
					}),
				})
				.pipe(Effect.flip);

			assert.strictEqual(error._tag, "HostSessionRejected");
			if (error._tag === "HostSessionRejected") {
				assert.strictEqual(error.reason, "claimed-tailnet-node-mismatch");
			}
		}),
	);

	it.effect("rejects a session immediately after unenrollment", () =>
		Effect.gen(function* () {
			const store = yield* HostEnrollmentStore;
			yield* store.enroll(tower, decodeTimestamp(now));
			const revoked = yield* store.unenroll(tower.hostId, decodeTimestamp(later));
			const error = yield* store
				.authorizeSession({
					hostId: tower.hostId,
					claimedTailscaleNodeId: tower.tailscaleNodeId,
					platform: tower.platform,
					peer: decodePeer({
						stableNodeId: tower.tailscaleNodeId,
						address: "100.78.55.86:42720",
					}),
				})
				.pipe(Effect.flip);

			assert.strictEqual(revoked.enrollmentState, "revoked");
			assert.strictEqual(error._tag, "HostSessionRejected");
			if (error._tag === "HostSessionRejected") {
				assert.strictEqual(error.reason, "revoked");
			}
		}),
	);

	it.effect("refuses to bind one Tailscale node to another Host ID", () =>
		Effect.gen(function* () {
			const store = yield* HostEnrollmentStore;
			yield* store.enroll(tower, decodeTimestamp(now));
			const conflict = yield* store
				.enroll(
					decodeEnrollment({
						hostId: otherHostId,
						name: "tower-copy",
						tailscaleNodeId: tower.tailscaleNodeId,
						platform: tower.platform,
					}),
					decodeTimestamp(later),
				)
				.pipe(Effect.flip);

			assert.strictEqual(conflict._tag, "HostEnrollmentConflict");
			if (conflict._tag === "HostEnrollmentConflict") {
				assert.strictEqual(conflict.field, "tailscale-node-id");
			}
		}),
	);
});
