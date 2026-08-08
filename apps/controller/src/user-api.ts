import { randomUUID } from "node:crypto";
import { createServer } from "node:http";

import { NodeHttpServer } from "@effect/platform-node";
import {
	AgentRun,
	AgentRunId,
	AttemptId,
	BaseImageBuildId,
	BaseImageId,
	EnvironmentRevision,
	ExecutionEpoch,
	ExecutionEpochId,
	FencingToken,
	type IncarnationId,
	NonEmptyString,
	PlacementAttempt,
	Sandbox,
	SandboxId,
	TemplateRevisionId,
	Timestamp,
	WorkOrder,
	WorkOrderId,
} from "@nartctl/domain";
import {
	ObservedWorkOrderExecution,
	RepositoryMaterializationObservation,
	WorkOrderLaunchIntent,
} from "@nartctl/protocol";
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
import { HostResyncState, HostResyncStore } from "./host-resync.js";
import {
	SandboxExercise,
	SandboxExerciseStore,
	StartSandboxExerciseInput,
} from "./sandbox-exercises.js";
import { SandboxStore } from "./sandboxes.js";
import {
	InitialPlacement,
	type PlacedWorkOrder,
	StartWorkOrderInput,
	WorkOrderStore,
} from "./work-orders.js";

export interface UserApiServerConfig {
	readonly bindAddress: "127.0.0.1";
	readonly port: number;
}

export class UserApiErrorResponse extends Schema.Class<UserApiErrorResponse>(
	"UserApiErrorResponse",
)({
	error: Schema.NonEmptyString,
}) {}

export class HostRecoveryResponse extends Schema.Class<HostRecoveryResponse>(
	"HostRecoveryResponse",
)({
	host: HostEnrollment,
	resync: HostResyncState,
}) {}

const encodeEnrollment = HttpServerResponse.schemaJson(HostEnrollment);
const encodeEnvironment = HttpServerResponse.schemaJson(EnvironmentRevision);
const encodeBaseImageBuild = HttpServerResponse.schemaJson(BaseImageBuild);
const encodeSandboxExercise = HttpServerResponse.schemaJson(SandboxExercise);
const encodeSandbox = HttpServerResponse.schemaJson(Sandbox);
const encodeHostRecovery = HttpServerResponse.schemaJson(HostRecoveryResponse);
const UserApiWorkOrderExecution = Schema.Struct({
	launch: Schema.Struct({
		...WorkOrderLaunchIntent.fields,
		repository: Schema.optionalKey(RepositoryMaterializationObservation),
	}),
	status: Schema.Literals(["pending", "succeeded", "failed"]),
	observation: Schema.optionalKey(ObservedWorkOrderExecution),
	createdAt: Timestamp,
	updatedAt: Timestamp,
});
const UserApiPlacedWorkOrder = Schema.Struct({
	placement: InitialPlacement,
	execution: UserApiWorkOrderExecution,
});
const encodePlacedWorkOrder = HttpServerResponse.schemaJson(UserApiPlacedWorkOrder);
const redactRepositoryBundle = (placed: PlacedWorkOrder) => ({
	placement: placed.placement,
	execution: {
		...placed.execution,
		launch: {
			...placed.execution.launch,
			...(placed.execution.launch.repository === undefined
				? {}
				: {
						repository: RepositoryMaterializationObservation.make({
							repositorySshUrl: placed.execution.launch.repository.repositorySshUrl,
							baseCommit: placed.execution.launch.repository.baseCommit,
							bundleDigest: placed.execution.launch.repository.bundleDigest,
							bundleSizeBytes: placed.execution.launch.repository.bundleSizeBytes,
							workspacePath: placed.execution.launch.repository.workspacePath,
						}),
					}),
		},
	},
});
const encodeError = HttpServerResponse.schemaJson(UserApiErrorResponse);
const decodeTimestamp = Schema.decodeUnknownEffect(Timestamp);
const decodeBaseImageBuildId = Schema.decodeUnknownEffect(BaseImageBuildId);
const decodeSandboxId = Schema.decodeUnknownEffect(SandboxId);
const decodeTemplateRevisionId = Schema.decodeUnknownEffect(TemplateRevisionId);
const decodeBaseImageId = Schema.decodeUnknownEffect(BaseImageId);
const decodeWorkOrderId = Schema.decodeUnknownEffect(WorkOrderId);
const decodeAgentRunId = Schema.decodeUnknownEffect(AgentRunId);
const decodeAttemptId = Schema.decodeUnknownEffect(AttemptId);
const decodeExecutionEpochId = Schema.decodeUnknownEffect(ExecutionEpochId);
const decodeFencingToken = Schema.decodeUnknownEffect(FencingToken);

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

const startSandboxExercise = Effect.gen(function* () {
	const input = yield* HttpServerRequest.schemaBodyJson(StartSandboxExerciseInput, {
		onExcessProperty: "error",
	});
	const images = yield* BaseImageStore;
	const build = yield* images.getBuild(input.baseImageBuildId);
	const enrollments = yield* HostEnrollmentStore;
	const host = yield* enrollments.get(build.hostId);
	const exerciseId = yield* decodeSandboxId(randomUUID());
	const templateRevisionId = yield* decodeTemplateRevisionId(randomUUID());
	const now = yield* Clock.currentTimeMillis;
	const timestamp = yield* decodeTimestamp(new Date(now).toISOString());
	const exercises = yield* SandboxExerciseStore;
	const exercise = yield* exercises.start(build, host, exerciseId, templateRevisionId, timestamp);
	return yield* encodeSandboxExercise(exercise, { status: 202 });
}).pipe(
	Effect.catchTag("SchemaError", () => errorResponse(400, "request body is invalid")),
	Effect.catchTag("HttpServerError", () => errorResponse(400, "request body is invalid")),
	Effect.catchTag("BaseImageBuildNotFound", () =>
		errorResponse(404, "Base-image build was not found"),
	),
	Effect.catchTag("HostEnrollmentNotFound", () => errorResponse(404, "Host was not found")),
	Effect.catchTag("SandboxExerciseRejected", (error) => errorResponse(409, error.detail)),
	Effect.catchTag("BaseImageStorageError", () =>
		errorResponse(500, "Base-image build storage failed"),
	),
	Effect.catchTag("HostEnrollmentStorageError", () =>
		errorResponse(500, "Host enrollment storage failed"),
	),
	Effect.catchTag("SandboxExerciseStorageError", () =>
		errorResponse(500, "Sandbox exercise storage failed"),
	),
);

const getSandboxExercise = Effect.gen(function* () {
	const parameters = yield* HttpRouter.schemaPathParams(
		Schema.Struct({ exerciseId: SandboxId }),
		{ onExcessProperty: "error" },
	);
	const exercises = yield* SandboxExerciseStore;
	const exercise = yield* exercises.get(parameters.exerciseId);
	return yield* encodeSandboxExercise(exercise, { status: 200 });
}).pipe(
	Effect.catchTag("SchemaError", () => errorResponse(400, "Sandbox exercise ID is invalid")),
	Effect.catchTag("SandboxExerciseNotFound", () =>
		errorResponse(404, "Sandbox exercise was not found"),
	),
	Effect.catchTag("SandboxExerciseStorageError", () =>
		errorResponse(500, "Sandbox exercise storage failed"),
	),
);

const startWorkOrder = Effect.gen(function* () {
	const input = yield* HttpServerRequest.schemaBodyJson(StartWorkOrderInput, {
		onExcessProperty: "error",
	});
	const images = yield* BaseImageStore;
	const build = yield* images.getBuild(input.baseImageBuildId);
	if (
		build.status !== "succeeded" ||
		build.baseImageId === undefined ||
		build.diskDigest === undefined
	) {
		return yield* errorResponse(409, "Base-image build is not ready");
	}
	const enrollments = yield* HostEnrollmentStore;
	const host = yield* enrollments.get(build.hostId);
	if (host.enrollmentState !== "enrolled") {
		return yield* errorResponse(409, "Selected Host is not enrolled");
	}
	const resyncs = yield* HostResyncStore;
	const resync = yield* resyncs.get(host.hostId);
	if (resync.status !== "synchronized") {
		return yield* errorResponse(409, "Selected Host has not completed synchronization");
	}
	const workOrderId = yield* decodeWorkOrderId(randomUUID());
	const agentRunId = yield* decodeAgentRunId(randomUUID());
	const attemptId = yield* decodeAttemptId(randomUUID());
	const sandboxId = yield* decodeSandboxId(randomUUID());
	const epochId = yield* decodeExecutionEpochId(randomUUID());
	const fencingToken = yield* decodeFencingToken(randomUUID());
	const templateRevisionId = yield* decodeTemplateRevisionId(randomUUID());
	const baseImageId = yield* decodeBaseImageId(build.baseImageId);
	const now = yield* Clock.currentTimeMillis;
	const timestamp = yield* decodeTimestamp(new Date(now).toISOString());
	const workOrder = WorkOrder.make({
		id: workOrderId,
		createdAt: timestamp,
		instruction: input.instruction,
		...(input.context === undefined ? {} : { context: input.context }),
		repositorySshUrl: input.repositorySshUrl,
		baseCommit: input.baseCommit,
		templateRevisionId,
		platformConstraints: [host.platform],
		preferredHostId: host.hostId,
		runtimeOverrides: {},
		recoveryPolicy: "continue-existing",
		requestedPreviewPorts: [],
		retentionHours: 24,
		phase: "accepted",
		pinned: false,
	});
	const placement = InitialPlacement.make({
		workOrder,
		agentRun: AgentRun.make({ id: agentRunId, workOrderId, attemptIds: [attemptId] }),
		attempt: PlacementAttempt.make({
			id: attemptId,
			agentRunId,
			hostId: host.hostId,
			sandboxId,
			startedAt: timestamp,
			state: "pending",
			epochIds: [epochId],
		}),
		sandbox: Sandbox.make({
			id: sandboxId,
			workOrderId,
			hostId: host.hostId,
			templateRevisionId,
			desiredState: "running",
			desiredRevision: 1,
			observedLifecycle: "queued",
			currentAttemptId: attemptId,
			currentEpochId: epochId,
		}),
		initialEpoch: ExecutionEpoch.make({
			id: epochId,
			attemptId,
			mintedBy: "controller",
			fencingToken,
			hostBootId: resync.currentBootId,
			startedAt: timestamp,
			state: "pending",
		}),
	});
	const launch = WorkOrderLaunchIntent.make({
		workOrderId,
		sandboxId,
		baseImageId,
		diskDigest: build.diskDigest,
		platform: build.platform,
		preparedImageRevision: build.environmentRevisionId,
		configuredTemplateRevisionId: templateRevisionId,
		guestVersion: build.guestVersion,
		resources: build.resources,
		repository: {
			repositorySshUrl: input.repositorySshUrl,
			baseCommit: input.baseCommit,
			bundleDigest: input.repositoryBundle.digest,
			bundleSizeBytes: input.repositoryBundle.sizeBytes,
			bundleBase64: input.repositoryBundle.dataBase64,
			workspacePath: "/workspace",
		},
		command: input.command,
	});
	const workOrders = yield* WorkOrderStore;
	yield* workOrders.commitInitialPlacement(placement, launch, timestamp);
	return yield* encodePlacedWorkOrder(
		redactRepositoryBundle(yield* workOrders.getPlacedWorkOrder(workOrderId)),
		{ status: 202 },
	);
}).pipe(
	Effect.catchTag("SchemaError", () => errorResponse(400, "request body is invalid")),
	Effect.catchTag("HttpServerError", () => errorResponse(400, "request body is invalid")),
	Effect.catchTag("BaseImageBuildNotFound", () =>
		errorResponse(404, "Base-image build was not found"),
	),
	Effect.catchTag("HostEnrollmentNotFound", () => errorResponse(404, "Host was not found")),
	Effect.catchTag("HostResyncNotFound", () =>
		errorResponse(409, "Host has no synchronized state"),
	),
	Effect.catchTag("WorkOrderOwnershipConflict", (error) => errorResponse(409, error.detail)),
	Effect.catchTag("BaseImageStorageError", () => errorResponse(500, "Base-image storage failed")),
	Effect.catchTag("HostEnrollmentStorageError", () => errorResponse(500, "Host storage failed")),
	Effect.catchTag("HostResyncStorageError", () =>
		errorResponse(500, "Host synchronization storage failed"),
	),
	Effect.catchTag("WorkOrderOwnershipStorageError", () =>
		errorResponse(500, "WorkOrder storage failed"),
	),
	Effect.catchTag("WorkOrderOwnershipNotFound", () =>
		errorResponse(500, "Placed WorkOrder was not found"),
	),
);

const getWorkOrder = Effect.gen(function* () {
	const parameters = yield* HttpRouter.schemaPathParams(
		Schema.Struct({ workOrderId: WorkOrderId }),
		{
			onExcessProperty: "error",
		},
	);
	const workOrders = yield* WorkOrderStore;
	return yield* encodePlacedWorkOrder(
		redactRepositoryBundle(yield* workOrders.getPlacedWorkOrder(parameters.workOrderId)),
		{ status: 200 },
	);
}).pipe(
	Effect.catchTag("SchemaError", () => errorResponse(400, "WorkOrder ID is invalid")),
	Effect.catchTag("WorkOrderOwnershipNotFound", () =>
		errorResponse(404, "WorkOrder was not found"),
	),
	Effect.catchTag("WorkOrderOwnershipStorageError", () =>
		errorResponse(500, "WorkOrder storage failed"),
	),
);

const discardSandbox = Effect.gen(function* () {
	const parameters = yield* HttpRouter.schemaPathParams(Schema.Struct({ sandboxId: SandboxId }), {
		onExcessProperty: "error",
	});
	const sandboxes = yield* SandboxStore;
	const sandbox = yield* sandboxes.get(parameters.sandboxId);
	const workOrders = yield* WorkOrderStore;
	const placed = yield* workOrders.getPlacedWorkOrder(sandbox.workOrderId);
	if (
		placed.placement.attempt.state === "pending" ||
		placed.placement.attempt.state === "running"
	) {
		return yield* errorResponse(409, "Active WorkOrder Sandboxes cannot be discarded");
	}
	return yield* encodeSandbox(yield* sandboxes.discard(parameters.sandboxId), { status: 202 });
}).pipe(
	Effect.catchTag("SchemaError", () => errorResponse(400, "Sandbox ID is invalid")),
	Effect.catchTag("SandboxNotFound", () => errorResponse(404, "Sandbox was not found")),
	Effect.catchTag("WorkOrderOwnershipNotFound", () =>
		errorResponse(409, "Sandbox WorkOrder ownership was not found"),
	),
	Effect.catchTag("SandboxStorageError", () => errorResponse(500, "Sandbox storage failed")),
	Effect.catchTag("WorkOrderOwnershipStorageError", () =>
		errorResponse(500, "WorkOrder storage failed"),
	),
);

const getHostRecovery = Effect.gen(function* () {
	const parameters = yield* HttpRouter.schemaPathParams(
		Schema.Struct({ hostName: NonEmptyString }),
		{ onExcessProperty: "error" },
	);
	const enrollments = yield* HostEnrollmentStore;
	const host = yield* enrollments.getByName(parameters.hostName);
	const resyncs = yield* HostResyncStore;
	const resync = yield* resyncs.get(host.hostId);
	return yield* encodeHostRecovery(HostRecoveryResponse.make({ host, resync }), {
		status: 200,
	});
}).pipe(
	Effect.catchTag("SchemaError", () => errorResponse(400, "Host name is invalid")),
	Effect.catchTag("HostEnrollmentNameNotFound", () => errorResponse(404, "Host was not found")),
	Effect.catchTag("HostResyncNotFound", () => errorResponse(404, "Host has no recovery state")),
	Effect.catchTag("HostEnrollmentStorageError", () =>
		errorResponse(500, "Host enrollment storage failed"),
	),
	Effect.catchTag("HostResyncStorageError", () =>
		errorResponse(500, "Host recovery storage failed"),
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
		HttpRouter.add("POST", "/v1/sandbox-exercises", startSandboxExercise),
		HttpRouter.add("GET", "/v1/sandbox-exercises/:exerciseId", getSandboxExercise),
		HttpRouter.add("POST", "/v1/work-orders", startWorkOrder),
		HttpRouter.add("GET", "/v1/work-orders/:workOrderId", getWorkOrder),
		HttpRouter.add("POST", "/v1/sandboxes/:sandboxId/discard", discardSandbox),
		HttpRouter.add("GET", "/v1/recovery/hosts/:hostName", getHostRecovery),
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
