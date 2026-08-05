import { randomUUID } from "node:crypto";
import { createServer } from "node:http";

import { NodeHttpServer } from "@effect/platform-node";
import {
	BaseImageBuildId,
	EnvironmentRevision,
	type IncarnationId,
	Timestamp,
} from "@nartctl/domain";
import { Clock, Effect, Layer, Schema } from "effect";
import { HttpRouter, HttpServerRequest, HttpServerResponse } from "effect/unstable/http";
import {
	BaseImageBuild,
	BaseImageStore,
	RegisterEnvironmentRevisionInput,
	StartBaseImageBuildInput,
} from "./base-images.js";
import {
	EnrollHostInput,
	HostEnrollment,
	HostEnrollmentStore,
	UnenrollHostInput,
} from "./enrollment.js";

export interface UserApiServerConfig {
	readonly bindAddress: "127.0.0.1";
	readonly port: number;
}

export class UserApiErrorResponse extends Schema.Class<UserApiErrorResponse>(
	"UserApiErrorResponse",
)({
	error: Schema.NonEmptyString,
}) {}

const encodeEnrollment = HttpServerResponse.schemaJson(HostEnrollment);
const encodeEnvironment = HttpServerResponse.schemaJson(EnvironmentRevision);
const encodeBaseImageBuild = HttpServerResponse.schemaJson(BaseImageBuild);
const encodeError = HttpServerResponse.schemaJson(UserApiErrorResponse);
const decodeTimestamp = Schema.decodeUnknownEffect(Timestamp);
const decodeBaseImageBuildId = Schema.decodeUnknownEffect(BaseImageBuildId);

const errorResponse = (status: number, error: string) =>
	encodeError(UserApiErrorResponse.make({ error }), { status });

const enrollHost = Effect.gen(function* () {
	const input = yield* HttpServerRequest.schemaBodyJson(EnrollHostInput, {
		onExcessProperty: "error",
	});
	const now = yield* Clock.currentTimeMillis;
	const timestamp = yield* decodeTimestamp(new Date(now).toISOString());
	const enrollments = yield* HostEnrollmentStore;
	const enrollment = yield* enrollments.enroll(input, timestamp);
	return yield* encodeEnrollment(enrollment, { status: 200 });
}).pipe(
	Effect.catchTag("SchemaError", () => errorResponse(400, "request body is invalid")),
	Effect.catchTag("HttpServerError", () => errorResponse(400, "request body is invalid")),
	Effect.catchTag("HostEnrollmentConflict", (error) => errorResponse(409, error.detail)),
	Effect.catchTag("HostEnrollmentNotFound", () => errorResponse(404, "Host was not found")),
	Effect.catchTag("HostEnrollmentStorageError", () =>
		errorResponse(500, "Host enrollment storage failed"),
	),
);

const unenrollHost = Effect.gen(function* () {
	const input = yield* HttpServerRequest.schemaBodyJson(UnenrollHostInput, {
		onExcessProperty: "error",
	});
	const now = yield* Clock.currentTimeMillis;
	const timestamp = yield* decodeTimestamp(new Date(now).toISOString());
	const enrollments = yield* HostEnrollmentStore;
	const enrollment = yield* enrollments.unenroll(input.name, timestamp);
	return yield* encodeEnrollment(enrollment, { status: 200 });
}).pipe(
	Effect.catchTag("SchemaError", () => errorResponse(400, "request body is invalid")),
	Effect.catchTag("HttpServerError", () => errorResponse(400, "request body is invalid")),
	Effect.catchTag("HostEnrollmentNameNotFound", () => errorResponse(404, "Host was not found")),
	Effect.catchTag("HostEnrollmentStorageError", () =>
		errorResponse(500, "Host enrollment storage failed"),
	),
);

const registerEnvironment = Effect.gen(function* () {
	const input = yield* HttpServerRequest.schemaBodyJson(RegisterEnvironmentRevisionInput, {
		onExcessProperty: "error",
	});
	const now = yield* Clock.currentTimeMillis;
	const timestamp = yield* decodeTimestamp(new Date(now).toISOString());
	const images = yield* BaseImageStore;
	const environment = yield* images.registerEnvironment(input, timestamp);
	return yield* encodeEnvironment(environment, { status: 200 });
}).pipe(
	Effect.catchTag("SchemaError", () => errorResponse(400, "request body is invalid")),
	Effect.catchTag("HttpServerError", () => errorResponse(400, "request body is invalid")),
	Effect.catchTag("EnvironmentRevisionConflict", (error) => errorResponse(409, error.detail)),
	Effect.catchTag("BaseImageStorageError", () =>
		errorResponse(500, "Environment revision storage failed"),
	),
);

const startBaseImageBuild = Effect.gen(function* () {
	const input = yield* HttpServerRequest.schemaBodyJson(StartBaseImageBuildInput, {
		onExcessProperty: "error",
	});
	const enrollments = yield* HostEnrollmentStore;
	const host = yield* enrollments.getByName(input.hostName);
	const buildId = yield* decodeBaseImageBuildId(randomUUID());
	const now = yield* Clock.currentTimeMillis;
	const timestamp = yield* decodeTimestamp(new Date(now).toISOString());
	const images = yield* BaseImageStore;
	const build = yield* images.startBuild(input, host, buildId, timestamp);
	return yield* encodeBaseImageBuild(build, { status: 202 });
}).pipe(
	Effect.catchTag("SchemaError", () => errorResponse(400, "request body is invalid")),
	Effect.catchTag("HttpServerError", () => errorResponse(400, "request body is invalid")),
	Effect.catchTag("HostEnrollmentNameNotFound", () => errorResponse(404, "Host was not found")),
	Effect.catchTag("EnvironmentRevisionNotFound", () =>
		errorResponse(404, "Environment revision was not found"),
	),
	Effect.catchTag("BaseImageBuildRejected", (error) => errorResponse(409, error.detail)),
	Effect.catchTag("HostEnrollmentStorageError", () =>
		errorResponse(500, "Host enrollment storage failed"),
	),
	Effect.catchTag("BaseImageStorageError", () =>
		errorResponse(500, "Base-image build storage failed"),
	),
);

const getBaseImageBuild = Effect.gen(function* () {
	const parameters = yield* HttpRouter.schemaPathParams(
		Schema.Struct({ buildId: BaseImageBuildId }),
		{ onExcessProperty: "error" },
	);
	const images = yield* BaseImageStore;
	const build = yield* images.getBuild(parameters.buildId);
	return yield* encodeBaseImageBuild(build, { status: 200 });
}).pipe(
	Effect.catchTag("SchemaError", () => errorResponse(400, "base-image build ID is invalid")),
	Effect.catchTag("BaseImageBuildNotFound", () =>
		errorResponse(404, "Base-image build was not found"),
	),
	Effect.catchTag("BaseImageStorageError", () =>
		errorResponse(500, "Base-image build storage failed"),
	),
);

export const userApiRoutes = (incarnationId: typeof IncarnationId.Type) =>
	Layer.mergeAll(
		HttpRouter.add(
			"GET",
			"/health",
			HttpServerResponse.jsonUnsafe({ status: "ok", incarnationId }),
		),
		HttpRouter.add("POST", "/v1/hosts/enroll", enrollHost),
		HttpRouter.add("POST", "/v1/hosts/unenroll", unenrollHost),
		HttpRouter.add("POST", "/v1/environments/revisions", registerEnvironment),
		HttpRouter.add("POST", "/v1/base-images/builds", startBaseImageBuild),
		HttpRouter.add("GET", "/v1/base-images/builds/:buildId", getBaseImageBuild),
	);

export const userApiServerLayer = (
	config: UserApiServerConfig,
	incarnationId: typeof IncarnationId.Type,
) => {
	const serverLayer = NodeHttpServer.layer(createServer, {
		host: config.bindAddress,
		port: config.port,
	});
	return HttpRouter.serve(userApiRoutes(incarnationId), {
		disableLogger: true,
	}).pipe(Layer.provide(serverLayer));
};
