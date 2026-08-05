import { createServer } from "node:http";

import { NodeHttpServer } from "@effect/platform-node";
import { type IncarnationId, Timestamp } from "@nartctl/domain";
import { Clock, Effect, Layer, Schema } from "effect";
import { HttpRouter, HttpServerRequest, HttpServerResponse } from "effect/unstable/http";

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
const encodeError = HttpServerResponse.schemaJson(UserApiErrorResponse);
const decodeTimestamp = Schema.decodeUnknownEffect(Timestamp);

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

export const userApiRoutes = (incarnationId: typeof IncarnationId.Type) =>
	Layer.mergeAll(
		HttpRouter.add(
			"GET",
			"/health",
			HttpServerResponse.jsonUnsafe({ status: "ok", incarnationId }),
		),
		HttpRouter.add("POST", "/v1/hosts/enroll", enrollHost),
		HttpRouter.add("POST", "/v1/hosts/unenroll", unenrollHost),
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
