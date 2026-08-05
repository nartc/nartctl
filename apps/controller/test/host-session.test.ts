import { SqliteClient } from "@effect/sql-sqlite-node";
import { assert, layer } from "@effect/vitest";
import { Timestamp } from "@nartctl/domain";
import { PROTOCOL_VERSION } from "@nartctl/protocol";
import { Effect, Layer, Schema } from "effect";

import {
	AuthenticatedTailnetPeer,
	EnrollHostInput,
	HostEnrollmentStore,
	HostEnrollmentStoreLive,
} from "../src/enrollment.js";
import { authenticateHostHello, ControllerSessionIdentity } from "../src/host-session.js";
import { runControllerMigrations } from "../src/migrations.js";
import { TailnetIdentity, TailnetIdentityError } from "../src/tailnet-identity.js";

const towerId = "33333333-3333-4333-8333-333333333333";
const towerNodeId = "ntj8rNnjLK11CNTRL";
const remoteAddress = "100.78.55.86:42000";

const tower = Schema.decodeUnknownSync(EnrollHostInput)({
	hostId: towerId,
	name: "tower-session",
	tailscaleNodeId: towerNodeId,
	platform: "linux-amd64-firecracker-v1",
});
const controller = Schema.decodeUnknownSync(ControllerSessionIdentity)({
	stableNodeId: "nibEFqbuvF11CNTRL",
	incarnationId: "99999999-9999-4999-8999-999999999999",
	agentVersion: "0.0.0-phase1",
});
const peer = Schema.decodeUnknownSync(AuthenticatedTailnetPeer)({
	stableNodeId: towerNodeId,
	address: remoteAddress,
});
const stolenPeer = Schema.decodeUnknownSync(AuthenticatedTailnetPeer)({
	stableNodeId: "stolenNode111CNTRL",
	address: remoteAddress,
});

const hostHello = JSON.stringify({
	_tag: "HostHello",
	protocolVersion: PROTOCOL_VERSION,
	hostId: towerId,
	tailscaleNodeId: towerNodeId,
	bootId: "88888888-8888-4888-8888-888888888888",
	agentVersion: "0.2.1",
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

const SqlLayer = SqliteClient.layer({ filename: ":memory:" });
const MigratedSqlLayer = Layer.merge(
	SqlLayer,
	Layer.effectDiscard(runControllerMigrations).pipe(Layer.provide(SqlLayer)),
);
const EnrollmentLayer = HostEnrollmentStoreLive.pipe(Layer.provideMerge(MigratedSqlLayer));
const IdentityLayer = TailnetIdentity.fromWhoIs((address) =>
	address === remoteAddress
		? Effect.succeed(peer)
		: Effect.fail(
				TailnetIdentityError.make({
					remoteAddress: address,
					operation: "who-is",
					cause: new Error(`unexpected test address ${address}`),
				}),
			),
);
const TestLayer = Layer.merge(EnrollmentLayer, IdentityLayer);
const StolenIdentityLayer = TailnetIdentity.fromWhoIs((address) =>
	address === remoteAddress
		? Effect.succeed(stolenPeer)
		: Effect.fail(
				TailnetIdentityError.make({
					remoteAddress: address,
					operation: "who-is",
					cause: new Error(`unexpected test address ${address}`),
				}),
			),
);
const StolenTestLayer = Layer.merge(EnrollmentLayer, StolenIdentityLayer);

layer(TestLayer)("Host session authentication", (it) => {
	it.effect("returns ControllerHello only after Tailscale identity authorization", () =>
		Effect.gen(function* () {
			const store = yield* HostEnrollmentStore;
			yield* store.enroll(tower, Schema.decodeUnknownSync(Timestamp)("2026-08-04T21:30:00Z"));
			const session = yield* authenticateHostHello(hostHello, remoteAddress, controller);

			assert.strictEqual(session.hello.hostId, tower.hostId);
			assert.strictEqual(session.response._tag, "ControllerHello");
			assert.strictEqual(session.response.controllerNodeId, controller.stableNodeId);
			assert.strictEqual(session.response.incarnationId, controller.incarnationId);
		}),
	);

	it.effect("rejects a non-HostHello first message before identity lookup", () =>
		Effect.gen(function* () {
			const error = yield* authenticateHostHello(
				JSON.stringify({
					_tag: "ControllerHello",
					protocolVersion: PROTOCOL_VERSION,
					controllerNodeId: controller.stableNodeId,
					incarnationId: controller.incarnationId,
					agentVersion: controller.agentVersion,
				}),
				remoteAddress,
				controller,
			).pipe(Effect.flip);

			assert.strictEqual(error._tag, "HostSessionProtocolError");
		}),
	);

	it.effect("rejects a later session after the Host is unenrolled", () =>
		Effect.gen(function* () {
			const store = yield* HostEnrollmentStore;
			yield* store.enroll(tower, Schema.decodeUnknownSync(Timestamp)("2026-08-04T21:30:00Z"));
			yield* store.unenroll(
				tower.name,
				Schema.decodeUnknownSync(Timestamp)("2026-08-04T21:31:00Z"),
			);
			const error = yield* authenticateHostHello(hostHello, remoteAddress, controller).pipe(
				Effect.flip,
			);

			assert.strictEqual(error._tag, "HostSessionRejected");
			if (error._tag === "HostSessionRejected") {
				assert.strictEqual(error.reason, "revoked");
			}
		}),
	);
});

layer(StolenTestLayer)("Host session stolen-node rejection", (it) => {
	it.effect("rejects Tower claims authenticated as another Tailscale node", () =>
		Effect.gen(function* () {
			const store = yield* HostEnrollmentStore;
			yield* store.enroll(tower, Schema.decodeUnknownSync(Timestamp)("2026-08-04T21:30:00Z"));
			const error = yield* authenticateHostHello(hostHello, remoteAddress, controller).pipe(
				Effect.flip,
			);

			assert.strictEqual(error._tag, "HostSessionRejected");
			if (error._tag === "HostSessionRejected") {
				assert.strictEqual(error.reason, "wrong-tailnet-node");
			}
		}),
	);
});
