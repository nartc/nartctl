import { join } from "node:path";

import { SqliteClient } from "@effect/sql-sqlite-node";
import { Layer } from "effect";
import { BaseImageStoreLive } from "./base-images.js";
import type { ControllerConfig } from "./config.js";
import { HostEnrollmentStoreLive } from "./enrollment.js";
import type { ControllerSessionIdentity } from "./host-session.js";
import { hostSessionServerLayer } from "./host-session-server.js";
import { runControllerMigrations } from "./migrations.js";
import { TailnetIdentity } from "./tailnet-identity.js";
import { userApiServerLayer } from "./user-api.js";

export const controllerAppLayer = (
	config: ControllerConfig,
	controller: ControllerSessionIdentity,
) => {
	const sqlLayer = SqliteClient.layer({
		filename: join(config.dataDirectory, "controller.sqlite"),
	});
	const migrationLayer = Layer.effectDiscard(runControllerMigrations).pipe(
		Layer.provide(sqlLayer),
	);
	const dataLayer = Layer.merge(sqlLayer, migrationLayer);
	const enrollmentLayer = HostEnrollmentStoreLive.pipe(Layer.provide(dataLayer));
	const baseImageLayer = BaseImageStoreLive.pipe(Layer.provide(dataLayer));
	const tailnetIdentityLayer = TailnetIdentity.layerMacOSLocalAPI({
		sharedDirectory: config.tailscaleLocalApi.sharedDirectory,
		capabilityVersion: config.tailscaleLocalApi.capabilityVersion,
	});
	const hostSessionDependencies = Layer.mergeAll(
		enrollmentLayer,
		baseImageLayer,
		tailnetIdentityLayer,
	);
	const hostSessionServer = hostSessionServerLayer(config.hostSession, controller).pipe(
		Layer.provide(hostSessionDependencies),
	);
	const userApiServer = userApiServerLayer(config.userApi, controller.incarnationId).pipe(
		Layer.provide(Layer.merge(enrollmentLayer, baseImageLayer)),
	);
	return Layer.merge(hostSessionServer, userApiServer);
};
