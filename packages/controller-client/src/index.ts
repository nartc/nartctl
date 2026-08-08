import {
	AgentRun,
	BaseImageBuildId,
	BaseImageId,
	BootId,
	ConditionKind,
	EnvironmentId,
	EnvironmentRevision,
	EnvironmentRevisionId,
	EnvironmentVariant,
	ExecutionEpoch,
	GitCommit,
	HostId,
	IncarnationId,
	NonEmptyString,
	NonNegativeInteger,
	PlacementAttempt,
	Platform,
	PositiveInteger,
	Sandbox,
	SandboxDesiredState,
	SandboxId,
	Sha256Digest,
	TemplateRevisionId,
	Timestamp,
	WorkOrder,
	type WorkOrderId,
} from "@nartctl/domain";
import {
	HostRestartEvidence,
	ObservedSandboxInventory,
	ObservedWorkOrderExecution,
	RepositoryMaterializationObservation,
	SandboxCommandObservation,
	WorkOrderCommand,
	WorkOrderLaunchIntent,
} from "@nartctl/protocol";
import { Effect, Schema } from "effect";

export class ControllerClientError extends Schema.TaggedErrorClass<ControllerClientError>()(
	"ControllerClientError",
	{
		operation: Schema.String,
		detail: Schema.String,
	},
) {}

export class ControllerHealth extends Schema.Class<ControllerHealth>("ControllerHealth")({
	status: Schema.Literal("ok"),
	incarnationId: Schema.String,
}) {}

export class EnrollHostRequest extends Schema.Class<EnrollHostRequest>("EnrollHostRequest")({
	hostId: HostId,
	name: NonEmptyString,
	tailscaleNodeId: NonEmptyString,
	platform: Platform,
}) {}

export class UnenrollHostRequest extends Schema.Class<UnenrollHostRequest>("UnenrollHostRequest")({
	name: NonEmptyString,
}) {}

export class RegisterEnvironmentRevisionRequest extends Schema.Class<RegisterEnvironmentRevisionRequest>(
	"RegisterEnvironmentRevisionRequest",
)({
	environmentId: EnvironmentId,
	revisionId: EnvironmentRevisionId,
	revision: PositiveInteger,
	name: NonEmptyString,
	variants: Schema.Array(EnvironmentVariant),
}) {}

export class StartBaseImageBuildRequest extends Schema.Class<StartBaseImageBuildRequest>(
	"StartBaseImageBuildRequest",
)({
	environmentRevisionId: EnvironmentRevisionId,
	hostName: NonEmptyString,
	diskGiB: PositiveInteger,
	vcpus: PositiveInteger,
	memoryMiB: PositiveInteger,
}) {}

export class ControllerBaseImageBuild extends Schema.Class<ControllerBaseImageBuild>(
	"ControllerBaseImageBuild",
)({
	buildId: BaseImageBuildId,
	environmentRevisionId: EnvironmentRevisionId,
	hostId: HostId,
	platform: Platform,
	sourceImage: NonEmptyString,
	architecture: Schema.Literals(["amd64", "arm64"]),
	guestVersion: NonEmptyString,
	diskSizeBytes: PositiveInteger,
	resources: Schema.Struct({
		vcpus: PositiveInteger,
		memoryMiB: PositiveInteger,
		diskGiB: PositiveInteger,
	}),
	status: Schema.Literals(["pending", "succeeded", "failed"]),
	baseImageId: Schema.optionalKey(NonEmptyString),
	diskDigest: Schema.optionalKey(Sha256Digest),
	cached: Schema.Boolean,
	detail: NonEmptyString,
	createdAt: Timestamp,
	updatedAt: Timestamp,
}) {}

export class StartSandboxExerciseRequest extends Schema.Class<StartSandboxExerciseRequest>(
	"StartSandboxExerciseRequest",
)({
	baseImageBuildId: BaseImageBuildId,
}) {}

export class ControllerSandboxExercise extends Schema.Class<ControllerSandboxExercise>(
	"ControllerSandboxExercise",
)({
	exerciseId: SandboxId,
	baseImageBuildId: BaseImageBuildId,
	hostId: HostId,
	baseImageId: BaseImageId,
	diskDigest: Sha256Digest,
	platform: Platform,
	preparedImageRevision: EnvironmentRevisionId,
	configuredTemplateRevisionId: TemplateRevisionId,
	guestVersion: NonEmptyString,
	resources: Schema.Struct({
		vcpus: PositiveInteger,
		memoryMiB: PositiveInteger,
		diskGiB: PositiveInteger,
	}),
	status: Schema.Literals(["pending", "succeeded", "failed"]),
	firstGuestBootId: Schema.optionalKey(BootId),
	coldGuestBootId: Schema.optionalKey(BootId),
	firstCommand: Schema.optionalKey(SandboxCommandObservation),
	coldCommand: Schema.optionalKey(SandboxCommandObservation),
	detail: NonEmptyString,
	createdAt: Timestamp,
	updatedAt: Timestamp,
}) {}

export class StartWorkOrderRequest extends Schema.Class<StartWorkOrderRequest>(
	"StartWorkOrderRequest",
)({
	baseImageBuildId: BaseImageBuildId,
	instruction: NonEmptyString,
	context: Schema.optionalKey(Schema.String),
	repositorySshUrl: NonEmptyString,
	baseCommit: GitCommit,
	repositoryBundle: Schema.Struct({
		digest: Sha256Digest,
		sizeBytes: PositiveInteger.pipe(Schema.check(Schema.isLessThanOrEqualTo(4 * 1024 * 1024))),
		dataBase64: NonEmptyString.pipe(
			Schema.check(Schema.isMaxLength(5_592_408)),
			Schema.check(
				Schema.isPattern(
					/^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)?$/,
					{
						expected: "bounded RFC 4648 base64 Git bundle bytes",
					},
				),
			),
		),
	}),
	command: WorkOrderCommand,
}) {}

export class ControllerInitialPlacement extends Schema.Class<ControllerInitialPlacement>(
	"ControllerInitialPlacement",
)({
	workOrder: WorkOrder,
	agentRun: AgentRun,
	attempt: PlacementAttempt,
	sandbox: Sandbox,
	initialEpoch: ExecutionEpoch,
}) {}

export class ControllerWorkOrderExecution extends Schema.Class<ControllerWorkOrderExecution>(
	"ControllerWorkOrderExecution",
)({
	launch: Schema.Struct({
		...WorkOrderLaunchIntent.fields,
		repository: Schema.optionalKey(RepositoryMaterializationObservation),
	}),
	status: Schema.Literals(["pending", "succeeded", "failed"]),
	observation: Schema.optionalKey(ObservedWorkOrderExecution),
	createdAt: Timestamp,
	updatedAt: Timestamp,
}) {}

export class ControllerPlacedWorkOrder extends Schema.Class<ControllerPlacedWorkOrder>(
	"ControllerPlacedWorkOrder",
)({
	placement: ControllerInitialPlacement,
	execution: ControllerWorkOrderExecution,
}) {}

export class ControllerHostEnrollment extends Schema.Class<ControllerHostEnrollment>(
	"ControllerHostEnrollment",
)({
	hostId: HostId,
	name: NonEmptyString,
	tailscaleNodeId: NonEmptyString,
	platform: Platform,
	enrollmentState: Schema.Literals(["enrolled", "cordoned", "revoked"]),
	createdAt: Timestamp,
	updatedAt: Timestamp,
}) {}

export const ControllerSandboxRecoveryDisposition = Schema.Literals([
	"adopt-running",
	"cold-boot-disk",
	"retain-parked",
	"preserve-unrecognized",
	"blocked",
]);

export class ControllerSandboxRecoveryPlan extends Schema.Class<ControllerSandboxRecoveryPlan>(
	"ControllerSandboxRecoveryPlan",
)({
	hostId: HostId,
	sandboxId: SandboxId,
	bootId: BootId,
	controllerIncarnationId: IncarnationId,
	desiredState: Schema.optionalKey(SandboxDesiredState),
	desiredRevision: Schema.optionalKey(NonNegativeInteger),
	observed: Schema.Boolean,
	disposition: ControllerSandboxRecoveryDisposition,
	condition: Schema.optionalKey(ConditionKind),
	reason: NonEmptyString,
	plannedAt: Timestamp,
}) {}

export class ControllerHostResyncState extends Schema.Class<ControllerHostResyncState>(
	"ControllerHostResyncState",
)({
	hostId: HostId,
	currentBootId: BootId,
	previousBootId: Schema.optionalKey(BootId),
	bootChanged: Schema.Boolean,
	controllerIncarnationId: IncarnationId,
	status: Schema.Literals(["awaiting-snapshot", "synchronized"]),
	connectedAt: Timestamp,
	synchronizedAt: Schema.optionalKey(Timestamp),
	restartEvidence: HostRestartEvidence,
	sandboxInventory: Schema.Array(ObservedSandboxInventory),
	recoveryPlans: Schema.Array(ControllerSandboxRecoveryPlan),
}) {}

export class ControllerHostRecovery extends Schema.Class<ControllerHostRecovery>(
	"ControllerHostRecovery",
)({
	host: ControllerHostEnrollment,
	resync: ControllerHostResyncState,
}) {}

export interface ControllerClient {
	readonly health: Effect.Effect<ControllerHealth, ControllerClientError>;
	readonly enrollHost: (
		input: EnrollHostRequest,
	) => Effect.Effect<ControllerHostEnrollment, ControllerClientError>;
	readonly unenrollHost: (
		input: UnenrollHostRequest,
	) => Effect.Effect<ControllerHostEnrollment, ControllerClientError>;
	readonly registerEnvironmentRevision: (
		input: RegisterEnvironmentRevisionRequest,
	) => Effect.Effect<EnvironmentRevision, ControllerClientError>;
	readonly startBaseImageBuild: (
		input: StartBaseImageBuildRequest,
	) => Effect.Effect<ControllerBaseImageBuild, ControllerClientError>;
	readonly getBaseImageBuild: (
		buildId: typeof BaseImageBuildId.Type,
	) => Effect.Effect<ControllerBaseImageBuild, ControllerClientError>;
	readonly startSandboxExercise: (
		input: StartSandboxExerciseRequest,
	) => Effect.Effect<ControllerSandboxExercise, ControllerClientError>;
	readonly getSandboxExercise: (
		exerciseId: typeof SandboxId.Type,
	) => Effect.Effect<ControllerSandboxExercise, ControllerClientError>;
	readonly startWorkOrder: (
		input: StartWorkOrderRequest,
	) => Effect.Effect<ControllerPlacedWorkOrder, ControllerClientError>;
	readonly getWorkOrder: (
		workOrderId: typeof WorkOrderId.Type,
	) => Effect.Effect<ControllerPlacedWorkOrder, ControllerClientError>;
	readonly discardSandbox: (
		sandboxId: typeof SandboxId.Type,
	) => Effect.Effect<Sandbox, ControllerClientError>;
	readonly getHostRecovery: (
		hostName: typeof NonEmptyString.Type,
	) => Effect.Effect<ControllerHostRecovery, ControllerClientError>;
}

const requestJson = Effect.fn("ControllerClient.requestJson")(function* (
	request: Request,
	operation: string,
) {
	const response = yield* Effect.tryPromise({
		try: () => fetch(request),
		catch: (cause) => ControllerClientError.make({ operation, detail: String(cause) }),
	});
	if (!response.ok) {
		return yield* ControllerClientError.make({
			operation,
			detail: `Controller returned HTTP ${response.status}`,
		});
	}
	return yield* Effect.tryPromise({
		try: (): Promise<unknown> => response.json(),
		catch: (cause) => ControllerClientError.make({ operation, detail: String(cause) }),
	});
});

const decodeHostEnrollment = (operation: string) => (body: unknown) =>
	Schema.decodeUnknownEffect(ControllerHostEnrollment)(body, {
		onExcessProperty: "error",
	}).pipe(
		Effect.mapError((error) =>
			ControllerClientError.make({
				operation,
				detail: error.message,
			}),
		),
	);

const decodeResponse =
	<A, I>(schema: Schema.Codec<A, I>, operation: string) =>
	(body: unknown) =>
		Schema.decodeUnknownEffect(schema)(body, { onExcessProperty: "error" }).pipe(
			Effect.mapError((error) =>
				ControllerClientError.make({
					operation,
					detail: error.message,
				}),
			),
		);

const jsonPost = (url: URL, body: object, operation: string) =>
	requestJson(
		new Request(url, {
			credentials: "omit",
			headers: {
				Accept: "application/json",
				"Content-Type": "application/json",
			},
			method: "POST",
			body: JSON.stringify(body),
		}),
		operation,
	);

export const makeControllerClient = (baseUrl: URL): ControllerClient => ({
	health: requestJson(
		new Request(new URL("health", baseUrl), {
			credentials: "omit",
			headers: { Accept: "application/json" },
			method: "GET",
		}),
		"health",
	).pipe(
		Effect.flatMap((body) =>
			Schema.decodeUnknownEffect(ControllerHealth)(body, { onExcessProperty: "error" }).pipe(
				Effect.mapError((error) =>
					ControllerClientError.make({ operation: "health", detail: error.message }),
				),
			),
		),
	),
	enrollHost: (input) =>
		requestJson(
			new Request(new URL("v1/hosts/enroll", baseUrl), {
				credentials: "omit",
				headers: {
					Accept: "application/json",
					"Content-Type": "application/json",
				},
				method: "POST",
				body: JSON.stringify(input),
			}),
			"enroll-host",
		).pipe(Effect.flatMap(decodeHostEnrollment("enroll-host"))),
	unenrollHost: (input) =>
		requestJson(
			new Request(new URL("v1/hosts/unenroll", baseUrl), {
				credentials: "omit",
				headers: {
					Accept: "application/json",
					"Content-Type": "application/json",
				},
				method: "POST",
				body: JSON.stringify(input),
			}),
			"unenroll-host",
		).pipe(Effect.flatMap(decodeHostEnrollment("unenroll-host"))),
	registerEnvironmentRevision: (input) =>
		jsonPost(
			new URL("v1/environments/revisions", baseUrl),
			input,
			"register-environment-revision",
		).pipe(
			Effect.flatMap(decodeResponse(EnvironmentRevision, "register-environment-revision")),
		),
	startBaseImageBuild: (input) =>
		jsonPost(new URL("v1/base-images/builds", baseUrl), input, "start-base-image-build").pipe(
			Effect.flatMap(decodeResponse(ControllerBaseImageBuild, "start-base-image-build")),
		),
	getBaseImageBuild: (buildId) =>
		requestJson(
			new Request(new URL(`v1/base-images/builds/${buildId}`, baseUrl), {
				credentials: "omit",
				headers: { Accept: "application/json" },
				method: "GET",
			}),
			"get-base-image-build",
		).pipe(Effect.flatMap(decodeResponse(ControllerBaseImageBuild, "get-base-image-build"))),
	startSandboxExercise: (input) =>
		jsonPost(new URL("v1/sandbox-exercises", baseUrl), input, "start-sandbox-exercise").pipe(
			Effect.flatMap(decodeResponse(ControllerSandboxExercise, "start-sandbox-exercise")),
		),
	getSandboxExercise: (exerciseId) =>
		requestJson(
			new Request(new URL(`v1/sandbox-exercises/${exerciseId}`, baseUrl), {
				credentials: "omit",
				headers: { Accept: "application/json" },
				method: "GET",
			}),
			"get-sandbox-exercise",
		).pipe(Effect.flatMap(decodeResponse(ControllerSandboxExercise, "get-sandbox-exercise"))),
	startWorkOrder: (input) =>
		jsonPost(new URL("v1/work-orders", baseUrl), input, "start-work-order").pipe(
			Effect.flatMap(decodeResponse(ControllerPlacedWorkOrder, "start-work-order")),
		),
	getWorkOrder: (workOrderId) =>
		requestJson(
			new Request(new URL(`v1/work-orders/${workOrderId}`, baseUrl), {
				credentials: "omit",
				headers: { Accept: "application/json" },
				method: "GET",
			}),
			"get-work-order",
		).pipe(Effect.flatMap(decodeResponse(ControllerPlacedWorkOrder, "get-work-order"))),
	discardSandbox: (sandboxId) =>
		jsonPost(new URL(`v1/sandboxes/${sandboxId}/discard`, baseUrl), {}, "discard-sandbox").pipe(
			Effect.flatMap(decodeResponse(Sandbox, "discard-sandbox")),
		),
	getHostRecovery: (hostName) =>
		requestJson(
			new Request(new URL(`v1/recovery/hosts/${encodeURIComponent(hostName)}`, baseUrl), {
				credentials: "omit",
				headers: { Accept: "application/json" },
				method: "GET",
			}),
			"get-host-recovery",
		).pipe(Effect.flatMap(decodeResponse(ControllerHostRecovery, "get-host-recovery"))),
});
