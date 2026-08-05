import { createServer } from "node:http";

import { NodeHttpServer } from "@effect/platform-node";
import { SqliteClient } from "@effect/sql-sqlite-node";
import { assert, layer } from "@effect/vitest";
import { IncarnationId } from "@nartctl/domain";
import { Effect, Layer, Schema } from "effect";
import { HttpRouter, HttpServer } from "effect/unstable/http";

import { HostEnrollmentStoreLive } from "../src/enrollment.js";
import { runControllerMigrations } from "../src/migrations.js";
import { userApiRoutes } from "../src/user-api.js";

const incarnationId = Schema.decodeUnknownSync(IncarnationId)(
	"99999999-9999-4999-8999-999999999999",
);
const sqlLayer = SqliteClient.layer({ filename: ":memory:" });
const dataLayer = Layer.merge(
	sqlLayer,
	Layer.effectDiscard(runControllerMigrations).pipe(Layer.provide(sqlLayer)),
);
const enrollmentLayer = HostEnrollmentStoreLive.pipe(Layer.provide(dataLayer));
const serverLayer = NodeHttpServer.layer(createServer, {
	host: "127.0.0.1",
	port: 0,
});
const dependencies = Layer.merge(serverLayer, enrollmentLayer);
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
});
