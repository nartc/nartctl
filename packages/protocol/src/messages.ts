import {
	AgentRun,
	AgentRunId,
	AttemptId,
	BaseImageBuildId,
	BaseImageId,
	BootId,
	EnvironmentRevisionId,
	ExecutionEpoch,
	ExecutionEpochId,
	FencingToken,
	GitCommit,
	GuestRequestId,
	HostId,
	IncarnationId,
	InputId,
	NonEmptyString,
	NonNegativeInteger,
	PlacementAttempt,
	Platform,
	PositiveInteger,
	Sandbox,
	SandboxId,
	Sha256Digest,
	StreamId,
	TemplateRevisionId,
	Timestamp,
	WorkOrder,
	WorkOrderId,
} from "@nartctl/domain";
import { Schema } from "effect";

export const PROTOCOL_VERSION = 11;
export const ProtocolVersion = Schema.Literal(PROTOCOL_VERSION);

export class ControllerHello extends Schema.TaggedClass<ControllerHello>()("ControllerHello", {
	protocolVersion: ProtocolVersion,
	controllerNodeId: NonEmptyString,
	incarnationId: IncarnationId,
	agentVersion: NonEmptyString,
}) {}

export class HostHello extends Schema.TaggedClass<HostHello>()("HostHello", {
	protocolVersion: ProtocolVersion,
	hostId: HostId,
	tailscaleNodeId: NonEmptyString,
	bootId: BootId,
	agentVersion: NonEmptyString,
	platform: Platform,
	capacity: Schema.Struct({
		maxVms: PositiveInteger,
		activeVms: NonNegativeInteger,
	}),
	dependencies: Schema.Record(Schema.String, Schema.Boolean),
	gitSshIdentity: Schema.Struct({
		displayName: NonEmptyString,
		publicKeyFingerprint: NonEmptyString,
		readiness: Schema.Literals(["ready", "unavailable", "needs-owner-unlock"]),
	}),
	firstAvailableSequence: NonNegativeInteger,
	lastProducedSequence: NonNegativeInteger,
	lastAcknowledgedSequence: NonNegativeInteger,
}) {}

const ExactBaseImageSource = NonEmptyString.pipe(
	Schema.check(
		Schema.isPattern(/^[a-z0-9][a-z0-9./:_-]*@sha256:[0-9a-f]{64}$/, {
			expected: "a lowercase repository@sha256 digest reference",
		}),
	),
);
const GuestReleaseVersion = NonEmptyString.pipe(
	Schema.check(
		Schema.isPattern(/^v[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?$/, {
			expected: "a semantic release tag",
		}),
	),
);
const BaseImageDiskSizeBytes = PositiveInteger.pipe(
	Schema.check(Schema.isGreaterThanOrEqualTo(64 * 1024 * 1024)),
	Schema.check(Schema.isLessThanOrEqualTo(256 * 1024 * 1024 * 1024)),
);

export class BaseImageBuildIntent extends Schema.Class<BaseImageBuildIntent>(
	"BaseImageBuildIntent",
)({
	buildId: BaseImageBuildId,
	environmentRevisionId: EnvironmentRevisionId,
	sourceImage: ExactBaseImageSource,
	platform: Platform,
	architecture: Schema.Literals(["amd64", "arm64"]),
	guestVersion: GuestReleaseVersion,
	diskSizeBytes: BaseImageDiskSizeBytes,
	resources: Schema.Struct({
		vcpus: PositiveInteger,
		memoryMiB: PositiveInteger,
		diskGiB: PositiveInteger,
	}),
}) {}

export class ObservedBaseImage extends Schema.Class<ObservedBaseImage>("ObservedBaseImage")({
	buildId: BaseImageBuildId,
	environmentRevisionId: EnvironmentRevisionId,
	status: Schema.Literals(["succeeded", "failed"]),
	baseImageId: Schema.optionalKey(
		NonEmptyString.pipe(
			Schema.check(
				Schema.isPattern(/^[0-9a-f]{64}$/, { expected: "a base-image compatibility ID" }),
			),
		),
	),
	diskDigest: Schema.optionalKey(Sha256Digest),
	cached: Schema.Boolean,
	detail: NonEmptyString.pipe(Schema.check(Schema.isMaxLength(4096))),
}) {}

const Base64Bytes = NonEmptyString.pipe(
	Schema.check(Schema.isMaxLength(87_384)),
	Schema.check(
		Schema.isPattern(/^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)?$/, {
			expected: "nonempty RFC 4648 base64 bytes",
		}),
	),
);

export class SandboxExerciseIntent extends Schema.Class<SandboxExerciseIntent>(
	"SandboxExerciseIntent",
)({
	exerciseId: SandboxId,
	baseImageId: BaseImageId,
	diskDigest: Sha256Digest,
	platform: Platform,
	preparedImageRevision: EnvironmentRevisionId,
	configuredTemplateRevisionId: TemplateRevisionId,
	guestVersion: GuestReleaseVersion,
	resources: Schema.Struct({
		vcpus: PositiveInteger,
		memoryMiB: PositiveInteger,
		diskGiB: PositiveInteger,
	}),
}) {}

export class SandboxCommandOutput extends Schema.Class<SandboxCommandOutput>(
	"SandboxCommandOutput",
)({
	sequence: PositiveInteger,
	stream: Schema.Literals(["stdout", "stderr"]),
	dataBase64: Base64Bytes,
}) {}

export class SandboxCommandObservation extends Schema.Class<SandboxCommandObservation>(
	"SandboxCommandObservation",
)({
	output: Schema.Array(SandboxCommandOutput),
	exitCode: Schema.Int,
	signal: Schema.optionalKey(NonEmptyString),
	timedOut: Schema.Boolean,
	outputTruncated: Schema.Boolean,
}) {}

const WorkOrderCommandArgument = NonEmptyString.pipe(
	Schema.check(Schema.isMaxLength(16_384)),
	Schema.check(Schema.isPattern(/^[^\0]+$/, { expected: "a nonempty NUL-free argument" })),
);

export class WorkOrderCommand extends Schema.Class<WorkOrderCommand>("WorkOrderCommand")({
	argv: Schema.Array(WorkOrderCommandArgument).pipe(
		Schema.check(Schema.isMinLength(1)),
		Schema.check(Schema.isMaxLength(256)),
	),
	workingDirectory: NonEmptyString.pipe(
		Schema.check(
			Schema.isPattern(/^\/[^\0]*$/, { expected: "an absolute NUL-free Guest path" }),
		),
	),
	environment: Schema.Record(
		NonEmptyString.pipe(
			Schema.check(Schema.isPattern(/^[^=\0]+$/, { expected: "a valid environment name" })),
		),
		Schema.String.pipe(
			Schema.check(
				Schema.isPattern(/^[^\0]*$/, { expected: "a NUL-free environment value" }),
			),
		),
	),
	timeoutSeconds: PositiveInteger.pipe(Schema.check(Schema.isLessThanOrEqualTo(3600))),
	maxOutputBytes: PositiveInteger.pipe(Schema.check(Schema.isLessThanOrEqualTo(512 * 1024))),
}) {}

const GitSshRemote = NonEmptyString.pipe(
	Schema.check(
		Schema.isPattern(/^(?:ssh:\/\/[^\s\0]+|[^@\s/:]+@[^\s/:]+:[^\s\0]+)$/, {
			expected: "an ssh:// or scp-like SSH Git remote",
		}),
	),
);
const RepositoryBundleBytes = PositiveInteger.pipe(
	Schema.check(Schema.isLessThanOrEqualTo(4 * 1024 * 1024)),
);
const RepositoryBundleBase64 = NonEmptyString.pipe(
	Schema.check(Schema.isMaxLength(5_592_408)),
	Schema.check(
		Schema.isPattern(/^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)?$/, {
			expected: "bounded RFC 4648 base64 Git bundle bytes",
		}),
	),
);

export class RepositoryMaterializationIntent extends Schema.Class<RepositoryMaterializationIntent>(
	"RepositoryMaterializationIntent",
)({
	repositorySshUrl: GitSshRemote,
	baseCommit: GitCommit,
	bundleDigest: Sha256Digest,
	bundleSizeBytes: RepositoryBundleBytes,
	bundleBase64: RepositoryBundleBase64,
	workspacePath: Schema.Literal("/workspace"),
}) {}

const RepositoryMaterializationIntentEvidence = RepositoryMaterializationIntent.check(
	Schema.makeFilter(
		(repository) => {
			const padding = repository.bundleBase64.endsWith("==")
				? 2
				: repository.bundleBase64.endsWith("=")
					? 1
					: 0;
			return (
				(repository.bundleBase64.length / 4) * 3 - padding === repository.bundleSizeBytes
			);
		},
		{ expected: "repository bundle bytes matching their declared size" },
	),
);

export class RepositoryMaterializationObservation extends Schema.Class<RepositoryMaterializationObservation>(
	"RepositoryMaterializationObservation",
)({
	repositorySshUrl: GitSshRemote,
	baseCommit: GitCommit,
	bundleDigest: Sha256Digest,
	bundleSizeBytes: RepositoryBundleBytes,
	workspacePath: Schema.Literal("/workspace"),
}) {}

export class WorkOrderLaunchIntent extends Schema.Class<WorkOrderLaunchIntent>(
	"WorkOrderLaunchIntent",
)({
	workOrderId: WorkOrderId,
	sandboxId: SandboxId,
	baseImageId: BaseImageId,
	diskDigest: Sha256Digest,
	platform: Platform,
	preparedImageRevision: EnvironmentRevisionId,
	configuredTemplateRevisionId: TemplateRevisionId,
	guestVersion: GuestReleaseVersion,
	resources: Schema.Struct({
		vcpus: PositiveInteger,
		memoryMiB: PositiveInteger,
		diskGiB: PositiveInteger,
	}),
	repository: Schema.optionalKey(RepositoryMaterializationIntentEvidence),
	command: WorkOrderCommand,
}) {}

export class ObservedWorkOrderExecution extends Schema.Class<ObservedWorkOrderExecution>(
	"ObservedWorkOrderExecution",
)({
	workOrderId: WorkOrderId,
	sandboxId: SandboxId,
	status: Schema.Literals(["succeeded", "failed"]),
	guestBootId: Schema.optionalKey(BootId),
	repository: Schema.optionalKey(RepositoryMaterializationObservation),
	command: Schema.optionalKey(SandboxCommandObservation),
	detail: NonEmptyString.pipe(Schema.check(Schema.isMaxLength(4096))),
}) {}

export class ObservedSandboxExercise extends Schema.Class<ObservedSandboxExercise>(
	"ObservedSandboxExercise",
)({
	exerciseId: SandboxId,
	status: Schema.Literals(["succeeded", "failed"]),
	firstGuestBootId: Schema.optionalKey(BootId),
	coldGuestBootId: Schema.optionalKey(BootId),
	firstCommand: Schema.optionalKey(SandboxCommandObservation),
	coldCommand: Schema.optionalKey(SandboxCommandObservation),
	detail: NonEmptyString.pipe(Schema.check(Schema.isMaxLength(4096))),
}) {}

const HostExecutablePath = NonEmptyString.pipe(
	Schema.check(Schema.isMaxLength(4096)),
	Schema.check(
		Schema.isPattern(/^\/[^\0]*$/, { expected: "an absolute NUL-free executable path" }),
	),
);

export class HostProcessIdentity extends Schema.Class<HostProcessIdentity>("HostProcessIdentity")({
	pid: PositiveInteger,
	startTimeTicks: PositiveInteger,
	executablePath: HostExecutablePath,
}) {}

export class ObservedSandboxInventory extends Schema.Class<ObservedSandboxInventory>(
	"ObservedSandboxInventory",
)({
	sandboxId: SandboxId,
	diskState: Schema.Literals(["present", "missing"]),
	diskSizeBytes: Schema.optionalKey(PositiveInteger),
	recoveryState: Schema.Literals(["ready", "missing", "incompatible"]),
	guestProtocolVersion: Schema.optionalKey(PositiveInteger),
	runtimeState: Schema.Literals(["absent", "running", "stopped"]),
	process: Schema.optionalKey(HostProcessIdentity),
	runtimeReason: Schema.Literals([
		"runtime-state-absent",
		"process-identity-matched",
		"process-absent",
		"process-identity-mismatch",
	]),
}) {}

const ObservedSandboxInventoryEvidence = ObservedSandboxInventory.check(
	Schema.makeFilter(
		(entry) => {
			const diskIsConsistent =
				(entry.diskState === "present" && entry.diskSizeBytes !== undefined) ||
				(entry.diskState === "missing" && entry.diskSizeBytes === undefined);
			const recoveryIsConsistent =
				((entry.recoveryState === "missing" || entry.recoveryState === "ready") &&
					entry.guestProtocolVersion === undefined &&
					(entry.recoveryState === "missing" || entry.diskState === "present")) ||
				(entry.recoveryState === "incompatible" &&
					entry.diskState === "present" &&
					entry.guestProtocolVersion !== undefined &&
					entry.guestProtocolVersion !== PROTOCOL_VERSION);
			const runtimeIsConsistent =
				(entry.runtimeState === "absent" &&
					entry.process === undefined &&
					entry.runtimeReason === "runtime-state-absent") ||
				(entry.runtimeState === "running" &&
					entry.process !== undefined &&
					entry.runtimeReason === "process-identity-matched") ||
				(entry.runtimeState === "stopped" &&
					entry.process !== undefined &&
					(entry.runtimeReason === "process-absent" ||
						entry.runtimeReason === "process-identity-mismatch"));
			return diskIsConsistent && recoveryIsConsistent && runtimeIsConsistent;
		},
		{ expected: "consistent Host-local Sandbox disk, recovery, and runtime evidence" },
	),
);

export class HostRestartEvidence extends Schema.Class<HostRestartEvidence>("HostRestartEvidence")({
	classification: Schema.Literals([
		"unknown",
		"same-host-boot",
		"clean-host-restart",
		"unclean-host-restart",
	]),
	previousBootId: Schema.optionalKey(BootId),
}) {}

const isSuccessfulSandboxCommand = (command: SandboxCommandObservation): boolean =>
	command.exitCode === 0 &&
	command.signal === undefined &&
	!command.timedOut &&
	!command.outputTruncated &&
	command.output.every((output, index) => output.sequence === index + 1);

const ObservedSandboxExerciseEvidence = ObservedSandboxExercise.check(
	Schema.makeFilter(
		(exercise) => {
			if (exercise.status === "failed") {
				return (
					exercise.firstGuestBootId === undefined &&
					exercise.coldGuestBootId === undefined &&
					exercise.firstCommand === undefined &&
					exercise.coldCommand === undefined
				);
			}

			return (
				exercise.firstGuestBootId !== undefined &&
				exercise.coldGuestBootId !== undefined &&
				exercise.firstGuestBootId !== exercise.coldGuestBootId &&
				exercise.firstCommand !== undefined &&
				exercise.coldCommand !== undefined &&
				isSuccessfulSandboxCommand(exercise.firstCommand) &&
				isSuccessfulSandboxCommand(exercise.coldCommand)
			);
		},
		{ expected: "consistent Sandbox exercise terminal evidence" },
	),
);

const ObservedWorkOrderExecutionEvidence = ObservedWorkOrderExecution.check(
	Schema.makeFilter(
		(execution) => {
			if (execution.status === "succeeded") {
				return (
					execution.guestBootId !== undefined &&
					execution.command !== undefined &&
					isSuccessfulSandboxCommand(execution.command)
				);
			}
			return execution.command === undefined || execution.guestBootId !== undefined;
		},
		{ expected: "consistent WorkOrder execution terminal evidence" },
	),
);

export class DesiredState extends Schema.TaggedClass<DesiredState>()("DesiredState", {
	protocolVersion: ProtocolVersion,
	incarnationId: IncarnationId,
	mode: Schema.Literals(["inventory", "reconcile"]),
	revision: NonNegativeInteger,
	acceptedWorkOrders: Schema.Array(WorkOrder),
	sandboxes: Schema.Array(Sandbox),
	agentRuns: Schema.Array(AgentRun),
	placementAttempts: Schema.Array(PlacementAttempt),
	executionEpochs: Schema.Array(ExecutionEpoch),
	cancellations: Schema.Array(WorkOrderId),
	inputEnvelopeRefs: Schema.Array(NonEmptyString),
	baseImageBuilds: Schema.Array(BaseImageBuildIntent),
	sandboxExercises: Schema.Array(SandboxExerciseIntent),
	workOrderLaunches: Schema.Array(WorkOrderLaunchIntent),
}) {}

const hasUniqueIds = <T extends { readonly id: string }>(values: ReadonlyArray<T>): boolean =>
	new Set(values.map((value) => value.id)).size === values.length;

const hasCompleteExecutionOwnership = (ownership: {
	readonly workOrderIds: ReadonlyArray<string>;
	readonly sandboxes: ReadonlyArray<Sandbox>;
	readonly agentRuns: ReadonlyArray<AgentRun>;
	readonly placementAttempts: ReadonlyArray<PlacementAttempt>;
	readonly executionEpochs: ReadonlyArray<ExecutionEpoch>;
}): boolean => {
	const { workOrderIds, sandboxes, agentRuns, placementAttempts, executionEpochs } = ownership;
	if (
		new Set(workOrderIds).size !== workOrderIds.length ||
		!hasUniqueIds(sandboxes) ||
		!hasUniqueIds(agentRuns) ||
		!hasUniqueIds(placementAttempts) ||
		!hasUniqueIds(executionEpochs) ||
		workOrderIds.length !== agentRuns.length ||
		sandboxes.length !== placementAttempts.length
	) {
		return false;
	}
	const workOrderIdSet = new Set(workOrderIds);
	const runsById = new Map(agentRuns.map((run) => [run.id, run]));
	const attemptsById = new Map(placementAttempts.map((attempt) => [attempt.id, attempt]));
	const sandboxesById = new Map(sandboxes.map((sandbox) => [sandbox.id, sandbox]));
	const epochsById = new Map(executionEpochs.map((epoch) => [epoch.id, epoch]));
	if (
		agentRuns.some(
			(run) =>
				!workOrderIdSet.has(run.workOrderId) ||
				run.attemptIds.length === 0 ||
				new Set(run.attemptIds).size !== run.attemptIds.length,
		) ||
		workOrderIds.some(
			(workOrderId) =>
				agentRuns.filter((run) => run.workOrderId === workOrderId).length !== 1,
		)
	) {
		return false;
	}
	for (const attempt of placementAttempts) {
		const run = runsById.get(attempt.agentRunId);
		const sandbox = sandboxesById.get(attempt.sandboxId);
		if (
			run === undefined ||
			sandbox === undefined ||
			!run.attemptIds.includes(attempt.id) ||
			sandbox.workOrderId !== run.workOrderId ||
			sandbox.hostId !== attempt.hostId ||
			sandbox.currentAttemptId !== attempt.id ||
			sandbox.currentEpochId === undefined ||
			attempt.epochIds.length === 0 ||
			new Set(attempt.epochIds).size !== attempt.epochIds.length
		) {
			return false;
		}
		const currentEpoch = epochsById.get(sandbox.currentEpochId);
		if (currentEpoch === undefined || currentEpoch.attemptId !== attempt.id) return false;
	}
	if (
		agentRuns.some((run) =>
			run.attemptIds.some((attemptId) => attemptsById.get(attemptId)?.agentRunId !== run.id),
		) ||
		placementAttempts.some((attempt) =>
			attempt.epochIds.some((epochId) => epochsById.get(epochId)?.attemptId !== attempt.id),
		) ||
		executionEpochs.some(
			(epoch) => attemptsById.get(epoch.attemptId)?.epochIds.includes(epoch.id) !== true,
		)
	) {
		return false;
	}
	return true;
};

const DesiredStateEnvelope = DesiredState.check(
	Schema.makeFilter(
		(desired) => {
			if (desired.mode === "inventory") {
				return (
					desired.revision === 0 &&
					desired.acceptedWorkOrders.length === 0 &&
					desired.sandboxes.length === 0 &&
					desired.agentRuns.length === 0 &&
					desired.placementAttempts.length === 0 &&
					desired.executionEpochs.length === 0 &&
					desired.cancellations.length === 0 &&
					desired.inputEnvelopeRefs.length === 0 &&
					desired.baseImageBuilds.length === 0 &&
					desired.sandboxExercises.length === 0 &&
					desired.workOrderLaunches.length === 0
				);
			}
			const workOrderIds = new Set(
				desired.acceptedWorkOrders.map((workOrder) => workOrder.id),
			);
			const workOrders = new Map(
				desired.acceptedWorkOrders.map((workOrder) => [workOrder.id, workOrder]),
			);
			const sandboxes = new Map(desired.sandboxes.map((sandbox) => [sandbox.id, sandbox]));
			return (
				desired.acceptedWorkOrders.every((workOrder) => workOrder.phase === "accepted") &&
				hasCompleteExecutionOwnership({
					workOrderIds: [...workOrderIds],
					sandboxes: desired.sandboxes,
					agentRuns: desired.agentRuns,
					placementAttempts: desired.placementAttempts,
					executionEpochs: desired.executionEpochs,
				}) &&
				new Set(desired.workOrderLaunches.map((launch) => launch.workOrderId)).size ===
					desired.workOrderLaunches.length &&
				desired.workOrderLaunches.every((launch) => {
					const sandbox = sandboxes.get(launch.sandboxId);
					const workOrder = workOrders.get(launch.workOrderId);
					return (
						workOrderIds.has(launch.workOrderId) &&
						sandbox?.workOrderId === launch.workOrderId &&
						sandbox.templateRevisionId === launch.configuredTemplateRevisionId &&
						(launch.repository === undefined ||
							(launch.repository.repositorySshUrl === workOrder?.repositorySshUrl &&
								launch.repository.baseCommit === workOrder?.baseCommit))
					);
				})
			);
		},
		{
			expected:
				"inventory state without actions or reconcile state with a complete execution-ownership graph",
		},
	),
);

export class ObservedSnapshot extends Schema.TaggedClass<ObservedSnapshot>()("ObservedSnapshot", {
	protocolVersion: ProtocolVersion,
	hostId: HostId,
	bootId: BootId,
	restartEvidence: HostRestartEvidence,
	acceptedWorkOrderIds: Schema.Array(WorkOrderId),
	sandboxes: Schema.Array(Sandbox),
	agentRuns: Schema.Array(AgentRun),
	placementAttempts: Schema.Array(PlacementAttempt),
	executionEpochs: Schema.Array(ExecutionEpoch),
	sandboxInventory: Schema.Array(ObservedSandboxInventoryEvidence),
	freeDiskBytes: NonNegativeInteger,
	firstAvailableSequence: NonNegativeInteger,
	lastProducedSequence: NonNegativeInteger,
	lastAcknowledgedSequence: NonNegativeInteger,
	baseImages: Schema.Array(ObservedBaseImage),
	sandboxExercises: Schema.Array(ObservedSandboxExerciseEvidence),
	workOrderExecutions: Schema.Array(ObservedWorkOrderExecutionEvidence),
}) {}

const ObservedSnapshotEnvelope = ObservedSnapshot.check(
	Schema.makeFilter(
		(observed) => {
			const workOrderIds = new Set(observed.acceptedWorkOrderIds);
			const sandboxes = new Map(observed.sandboxes.map((sandbox) => [sandbox.id, sandbox]));
			return (
				hasCompleteExecutionOwnership({
					workOrderIds: observed.acceptedWorkOrderIds,
					sandboxes: observed.sandboxes,
					agentRuns: observed.agentRuns,
					placementAttempts: observed.placementAttempts,
					executionEpochs: observed.executionEpochs,
				}) &&
				new Set(observed.workOrderExecutions.map((execution) => execution.workOrderId))
					.size === observed.workOrderExecutions.length &&
				observed.workOrderExecutions.every((execution) => {
					const sandbox = sandboxes.get(execution.sandboxId);
					return (
						workOrderIds.has(execution.workOrderId) &&
						sandbox?.workOrderId === execution.workOrderId
					);
				})
			);
		},
		{ expected: "an ObservedSnapshot with a complete accepted execution-ownership graph" },
	),
);

export class GuestHello extends Schema.TaggedClass<GuestHello>()("GuestHello", {
	protocolVersion: ProtocolVersion,
	sandboxId: SandboxId,
	guestBootId: BootId,
	agentVersion: NonEmptyString,
	preparedImageRevision: NonEmptyString,
	configuredTemplateRevisionId: TemplateRevisionId,
}) {}

const GuestCommandArgument = NonEmptyString.pipe(
	Schema.check(Schema.isPattern(/^[^\0]+$/, { expected: "a nonempty NUL-free argument" })),
);
const GuestCommandArgv = Schema.Array(GuestCommandArgument).pipe(
	Schema.check(Schema.isMinLength(1)),
);
const GuestWorkingDirectory = NonEmptyString.pipe(
	Schema.check(Schema.isPattern(/^\/[^\0]*$/, { expected: "an absolute NUL-free Guest path" })),
);
const GuestEnvironmentName = NonEmptyString.pipe(
	Schema.check(Schema.isPattern(/^[^=\0]+$/, { expected: "a valid environment name" })),
);
const GuestEnvironmentValue = Schema.String.pipe(
	Schema.check(Schema.isPattern(/^[^\0]*$/, { expected: "a NUL-free environment value" })),
);
const GuestCommandTimeoutSeconds = PositiveInteger.pipe(
	Schema.check(Schema.isLessThanOrEqualTo(3600)),
);
const GuestCommandMaxOutputBytes = PositiveInteger.pipe(
	Schema.check(Schema.isLessThanOrEqualTo(16 * 1024 * 1024)),
);
export class GuestCommandRequest extends Schema.TaggedClass<GuestCommandRequest>()(
	"GuestCommandRequest",
	{
		protocolVersion: ProtocolVersion,
		requestId: GuestRequestId,
		sandboxId: SandboxId,
		argv: GuestCommandArgv,
		workingDirectory: Schema.optionalKey(GuestWorkingDirectory),
		environment: Schema.Record(GuestEnvironmentName, GuestEnvironmentValue),
		timeoutSeconds: GuestCommandTimeoutSeconds,
		maxOutputBytes: GuestCommandMaxOutputBytes,
		sshAgentEnabled: Schema.Boolean,
	},
) {}

export class GuestCommandOutput extends Schema.TaggedClass<GuestCommandOutput>()(
	"GuestCommandOutput",
	{
		protocolVersion: ProtocolVersion,
		requestId: GuestRequestId,
		sandboxId: SandboxId,
		sequence: PositiveInteger,
		stream: Schema.Literals(["stdout", "stderr"]),
		dataBase64: Base64Bytes,
	},
) {}

export class GuestCommandResult extends Schema.TaggedClass<GuestCommandResult>()(
	"GuestCommandResult",
	{
		protocolVersion: ProtocolVersion,
		requestId: GuestRequestId,
		sandboxId: SandboxId,
		exitCode: Schema.Int,
		signal: Schema.optionalKey(NonEmptyString),
		timedOut: Schema.Boolean,
		outputTruncated: Schema.Boolean,
	},
) {}

export class GuestRepositoryMaterializeRequest extends Schema.TaggedClass<GuestRepositoryMaterializeRequest>()(
	"GuestRepositoryMaterializeRequest",
	{
		protocolVersion: ProtocolVersion,
		requestId: GuestRequestId,
		sandboxId: SandboxId,
		repository: RepositoryMaterializationIntentEvidence,
		timeoutSeconds: PositiveInteger.pipe(Schema.check(Schema.isLessThanOrEqualTo(600))),
	},
) {}

export class GuestRepositoryMaterializeResult extends Schema.TaggedClass<GuestRepositoryMaterializeResult>()(
	"GuestRepositoryMaterializeResult",
	{
		protocolVersion: ProtocolVersion,
		requestId: GuestRequestId,
		sandboxId: SandboxId,
		status: Schema.Literals(["succeeded", "failed"]),
		repository: Schema.optionalKey(RepositoryMaterializationObservation),
		detail: NonEmptyString.pipe(Schema.check(Schema.isMaxLength(4096))),
	},
) {}

const GuestRepositoryMaterializeResultEvidence = GuestRepositoryMaterializeResult.check(
	Schema.makeFilter(
		(result) =>
			(result.status === "succeeded" && result.repository !== undefined) ||
			(result.status === "failed" && result.repository === undefined),
		{ expected: "consistent Guest repository materialization evidence" },
	),
);

const SSHAgentBase64Bytes = NonEmptyString.pipe(
	Schema.check(Schema.isMaxLength(349_528)),
	Schema.check(
		Schema.isPattern(/^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)?$/, {
			expected: "bounded nonempty RFC 4648 base64 SSH-agent bytes",
		}),
	),
	Schema.check(
		Schema.makeFilter(
			(value) => {
				const padding = value.endsWith("==") ? 2 : value.endsWith("=") ? 1 : 0;
				return (value.length / 4) * 3 - padding <= 256 * 1024;
			},
			{ expected: "at most 256 KiB of decoded SSH-agent bytes" },
		),
	),
);

export class GuestSshAgentRequest extends Schema.TaggedClass<GuestSshAgentRequest>()(
	"GuestSshAgentRequest",
	{
		protocolVersion: ProtocolVersion,
		commandRequestId: GuestRequestId,
		agentRequestId: GuestRequestId,
		sandboxId: SandboxId,
		dataBase64: SSHAgentBase64Bytes,
	},
) {}

export class GuestSshAgentResponse extends Schema.TaggedClass<GuestSshAgentResponse>()(
	"GuestSshAgentResponse",
	{
		protocolVersion: ProtocolVersion,
		commandRequestId: GuestRequestId,
		agentRequestId: GuestRequestId,
		sandboxId: SandboxId,
		status: Schema.Literals(["succeeded", "failed"]),
		dataBase64: Schema.optionalKey(SSHAgentBase64Bytes),
		detail: Schema.optionalKey(NonEmptyString.pipe(Schema.check(Schema.isMaxLength(1024)))),
	},
) {}

const GuestSshAgentResponseEvidence = GuestSshAgentResponse.check(
	Schema.makeFilter(
		(response) =>
			(response.status === "succeeded" &&
				response.dataBase64 !== undefined &&
				response.detail === undefined) ||
			(response.status === "failed" &&
				response.dataBase64 === undefined &&
				response.detail !== undefined),
		{ expected: "consistent Guest SSH-agent response evidence" },
	),
);

export class HostEvent extends Schema.TaggedClass<HostEvent>()("HostEvent", {
	protocolVersion: ProtocolVersion,
	hostId: HostId,
	hostBootId: BootId,
	incarnationId: IncarnationId,
	sequence: NonNegativeInteger,
	workOrderId: Schema.optionalKey(WorkOrderId),
	sandboxId: Schema.optionalKey(SandboxId),
	agentRunId: Schema.optionalKey(AgentRunId),
	attemptId: Schema.optionalKey(AttemptId),
	executionEpochId: Schema.optionalKey(ExecutionEpochId),
	eventType: NonEmptyString,
	timestamp: Timestamp,
	reason: NonEmptyString,
	desiredRevision: Schema.optionalKey(NonNegativeInteger),
	fencingToken: Schema.optionalKey(FencingToken),
	data: Schema.Record(Schema.String, Schema.String),
}) {}

export class InputIntent extends Schema.TaggedClass<InputIntent>()("InputIntent", {
	protocolVersion: ProtocolVersion,
	inputId: InputId,
	workOrderId: WorkOrderId,
	attemptId: AttemptId,
	executionEpochId: ExecutionEpochId,
	fencingToken: FencingToken,
	sequence: NonNegativeInteger,
	payloadDigest: Sha256Digest,
	body: Schema.String,
}) {}

export class DialRequest extends Schema.TaggedClass<DialRequest>()("DialRequest", {
	protocolVersion: ProtocolVersion,
	sandboxId: SandboxId,
	approvedService: NonEmptyString,
	port: PositiveInteger,
	streamId: StreamId,
}) {}

export const SshAgentSubject = Schema.Union([
	Schema.TaggedStruct("SandboxAttempt", {
		sandboxId: SandboxId,
		attemptId: AttemptId,
		executionEpochId: ExecutionEpochId,
		fencingToken: FencingToken,
	}),
	Schema.TaggedStruct("PrepareAttempt", {
		templateRevisionId: TemplateRevisionId,
		attemptId: AttemptId,
	}),
]);

export class SshAgentOpen extends Schema.TaggedClass<SshAgentOpen>()("SshAgentOpen", {
	protocolVersion: ProtocolVersion,
	subject: SshAgentSubject,
	gitIdentityFingerprint: NonEmptyString,
	gitIdentityConfigRevision: NonNegativeInteger,
	streamId: StreamId,
}) {}

export const ProtocolMessage = Schema.Union([
	ControllerHello,
	HostHello,
	DesiredStateEnvelope,
	ObservedSnapshotEnvelope,
	GuestHello,
	GuestCommandRequest,
	GuestCommandOutput,
	GuestCommandResult,
	GuestRepositoryMaterializeRequest,
	GuestRepositoryMaterializeResultEvidence,
	GuestSshAgentRequest,
	GuestSshAgentResponseEvidence,
	HostEvent,
	InputIntent,
	DialRequest,
	SshAgentOpen,
]);
export type ProtocolMessage = typeof ProtocolMessage.Type;
