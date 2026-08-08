import { Buffer } from "node:buffer";
import { createHash } from "node:crypto";
import { isDeepStrictEqual } from "node:util";

import {
	AgentRun,
	BaseImageBuildId,
	type BootId,
	type DomainInvariantError,
	ExecutionEpoch,
	GitCommit,
	type HostId,
	NonEmptyString,
	NonNegativeInteger,
	PlacementAttempt,
	PositiveInteger,
	Sandbox,
	Sha256Digest,
	Timestamp,
	validateAgentRunRelationships,
	validateHostRecoveryEpoch,
	WorkOrder,
	WorkOrderId,
} from "@nartctl/domain";
import {
	ObservedWorkOrderExecution,
	WorkOrderCommand,
	WorkOrderLaunchIntent,
} from "@nartctl/protocol";
import { Context, Effect, Layer, Schema } from "effect";
import * as SqlClient from "effect/unstable/sql/SqlClient";

import { SandboxRow, sandboxFromRow } from "./sandboxes.js";

export class InitialPlacement extends Schema.Class<InitialPlacement>("InitialPlacement")({
	workOrder: WorkOrder,
	agentRun: AgentRun,
	attempt: PlacementAttempt,
	sandbox: Sandbox,
	initialEpoch: ExecutionEpoch,
}) {}

const GitSshRemote = NonEmptyString.pipe(
	Schema.check(
		Schema.isPattern(/^(?:ssh:\/\/[^\s\0]+|[^@\s/:]+@[^\s/:]+:[^\s\0]+)$/, {
			expected: "an ssh:// or scp-like SSH Git remote",
		}),
	),
);

const RepositoryBundleInput = Schema.Struct({
	digest: Sha256Digest,
	sizeBytes: PositiveInteger.pipe(Schema.check(Schema.isLessThanOrEqualTo(4 * 1024 * 1024))),
	dataBase64: NonEmptyString.pipe(
		Schema.check(Schema.isMaxLength(5_592_408)),
		Schema.check(
			Schema.isPattern(/^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)?$/, {
				expected: "bounded RFC 4648 base64 Git bundle bytes",
			}),
		),
	),
}).check(
	Schema.makeFilter(
		(bundle) => {
			const decoded = Buffer.from(bundle.dataBase64, "base64");
			return (
				decoded.length === bundle.sizeBytes &&
				`sha256:${createHash("sha256").update(decoded).digest("hex")}` === bundle.digest
			);
		},
		{ expected: "repository bundle bytes matching their declared size and SHA-256 digest" },
	),
);

export class StartWorkOrderInput extends Schema.Class<StartWorkOrderInput>("StartWorkOrderInput")({
	baseImageBuildId: BaseImageBuildId,
	instruction: NonEmptyString,
	context: Schema.optionalKey(Schema.String),
	repositorySshUrl: GitSshRemote,
	baseCommit: GitCommit,
	repositoryBundle: RepositoryBundleInput,
	command: WorkOrderCommand,
}) {}

export class WorkOrderExecution extends Schema.Class<WorkOrderExecution>("WorkOrderExecution")({
	launch: WorkOrderLaunchIntent,
	status: Schema.Literals(["pending", "succeeded", "failed"]),
	observation: Schema.optionalKey(ObservedWorkOrderExecution),
	createdAt: Timestamp,
	updatedAt: Timestamp,
}) {}

export class PlacedWorkOrder extends Schema.Class<PlacedWorkOrder>("PlacedWorkOrder")({
	placement: InitialPlacement,
	execution: WorkOrderExecution,
}) {}

export class WorkOrderOwnershipNotFound extends Schema.TaggedErrorClass<WorkOrderOwnershipNotFound>()(
	"WorkOrderOwnershipNotFound",
	{ workOrderId: WorkOrderId },
) {}

export class WorkOrderOwnershipConflict extends Schema.TaggedErrorClass<WorkOrderOwnershipConflict>()(
	"WorkOrderOwnershipConflict",
	{ detail: NonEmptyString },
) {}

export class WorkOrderOwnershipStorageError extends Schema.TaggedErrorClass<WorkOrderOwnershipStorageError>()(
	"WorkOrderOwnershipStorageError",
	{ operation: NonEmptyString, cause: Schema.Defect() },
) {}

const BodyRow = Schema.Struct({ body_json: Schema.String });
const HostDesiredRevisionRow = Schema.Struct({ revision: NonNegativeInteger });
const WorkOrderLaunchRow = Schema.Struct({
	launch_json: NonEmptyString,
	status: Schema.Literals(["pending", "succeeded", "failed"]),
	observation_json: Schema.NullOr(NonEmptyString),
	created_at: Timestamp,
	updated_at: Timestamp,
});
const decodeBodyRows = Schema.decodeUnknownEffect(Schema.Array(BodyRow));
const decodeSandboxRows = Schema.decodeUnknownEffect(Schema.Array(SandboxRow));
const decodeRevisionRows = Schema.decodeUnknownEffect(Schema.Array(HostDesiredRevisionRow));
const decodeLaunchRows = Schema.decodeUnknownEffect(Schema.Array(WorkOrderLaunchRow));
const storageError = (operation: string) => (cause: unknown) =>
	WorkOrderOwnershipStorageError.make({ operation, cause });

const parseJson = Effect.fn("WorkOrderStore.parseJson")(function* (
	encoded: string,
	operation: string,
) {
	return yield* Effect.try({
		try: (): unknown => JSON.parse(encoded),
		catch: storageError(operation),
	});
});

const decodeWorkOrder = Effect.fn("WorkOrderStore.decodeWorkOrder")(function* (encoded: string) {
	const value = yield* parseJson(encoded, "parse WorkOrder body");
	return yield* Schema.decodeUnknownEffect(WorkOrder)(value).pipe(
		Effect.mapError(storageError("decode WorkOrder body")),
	);
});

const decodeAgentRun = Effect.fn("WorkOrderStore.decodeAgentRun")(function* (encoded: string) {
	const value = yield* parseJson(encoded, "parse AgentRun body");
	return yield* Schema.decodeUnknownEffect(AgentRun)(value).pipe(
		Effect.mapError(storageError("decode AgentRun body")),
	);
});

const decodeAttempt = Effect.fn("WorkOrderStore.decodeAttempt")(function* (encoded: string) {
	const value = yield* parseJson(encoded, "parse PlacementAttempt body");
	return yield* Schema.decodeUnknownEffect(PlacementAttempt)(value).pipe(
		Effect.mapError(storageError("decode PlacementAttempt body")),
	);
});

const decodeEpoch = Effect.fn("WorkOrderStore.decodeEpoch")(function* (encoded: string) {
	const value = yield* parseJson(encoded, "parse ExecutionEpoch body");
	return yield* Schema.decodeUnknownEffect(ExecutionEpoch)(value).pipe(
		Effect.mapError(storageError("decode ExecutionEpoch body")),
	);
});

const decodeLaunch = Effect.fn("WorkOrderStore.decodeLaunch")(function* (encoded: string) {
	const value = yield* parseJson(encoded, "parse WorkOrder launch");
	return yield* Schema.decodeUnknownEffect(WorkOrderLaunchIntent)(value).pipe(
		Effect.mapError(storageError("decode WorkOrder launch")),
	);
});

const decodeExecutionObservation = Effect.fn("WorkOrderStore.decodeExecutionObservation")(
	function* (encoded: string) {
		const value = yield* parseJson(encoded, "parse WorkOrder execution observation");
		return yield* Schema.decodeUnknownEffect(ObservedWorkOrderExecution)(value).pipe(
			Effect.mapError(storageError("decode WorkOrder execution observation")),
		);
	},
);

const decodeBodies = <A, E, R>(
	rows: ReadonlyArray<typeof BodyRow.Type>,
	decode: (encoded: string) => Effect.Effect<A, E, R>,
): Effect.Effect<ReadonlyArray<A>, E, R> => Effect.forEach(rows, (row) => decode(row.body_json));

const validateInitialPlacement = Effect.fn("WorkOrderStore.validateInitialPlacement")(function* (
	placement: InitialPlacement,
) {
	yield* validateAgentRunRelationships(
		placement.agentRun,
		placement.workOrder,
		[placement.attempt],
		[placement.initialEpoch],
	).pipe(
		Effect.mapError((error: DomainInvariantError) =>
			WorkOrderOwnershipConflict.make({ detail: error.detail }),
		),
	);
	if (
		placement.agentRun.attemptIds.length !== 1 ||
		placement.agentRun.attemptIds[0] !== placement.attempt.id ||
		placement.attempt.epochIds.length !== 1 ||
		placement.attempt.epochIds[0] !== placement.initialEpoch.id
	) {
		return yield* WorkOrderOwnershipConflict.make({
			detail: "An initial placement must contain exactly one attempt and one execution epoch",
		});
	}
	if (
		placement.sandbox.workOrderId !== placement.workOrder.id ||
		placement.sandbox.id !== placement.attempt.sandboxId ||
		placement.sandbox.hostId !== placement.attempt.hostId ||
		placement.sandbox.templateRevisionId !== placement.workOrder.templateRevisionId ||
		placement.sandbox.currentAttemptId !== placement.attempt.id ||
		placement.sandbox.currentEpochId !== placement.initialEpoch.id
	) {
		return yield* WorkOrderOwnershipConflict.make({
			detail: "Initial placement WorkOrder, Host, Sandbox, attempt, epoch, and template identities must agree",
		});
	}
	if (
		placement.initialEpoch.attemptId !== placement.attempt.id ||
		placement.initialEpoch.mintedBy !== "controller" ||
		placement.initialEpoch.parentEpochId !== undefined ||
		placement.initialEpoch.state !== "pending" ||
		placement.attempt.state !== "pending"
	) {
		return yield* WorkOrderOwnershipConflict.make({
			detail: "An initial placement must use pending Controller-minted attempt and epoch state without a parent epoch",
		});
	}
	if (placement.workOrder.phase !== "accepted") {
		return yield* WorkOrderOwnershipConflict.make({
			detail: "An initial placement requires an accepted WorkOrder",
		});
	}
});

const validateLaunch = Effect.fn("WorkOrderStore.validateLaunch")(function* (
	placement: InitialPlacement,
	launch: WorkOrderLaunchIntent,
) {
	if (
		launch.workOrderId !== placement.workOrder.id ||
		launch.sandboxId !== placement.sandbox.id ||
		launch.configuredTemplateRevisionId !== placement.workOrder.templateRevisionId ||
		!placement.workOrder.platformConstraints.includes(launch.platform)
	) {
		return yield* WorkOrderOwnershipConflict.make({
			detail: "WorkOrder launch identity does not match its initial placement",
		});
	}
	if (
		launch.repository !== undefined &&
		(launch.repository.repositorySshUrl !== placement.workOrder.repositorySshUrl ||
			launch.repository.baseCommit !== placement.workOrder.baseCommit)
	) {
		return yield* WorkOrderOwnershipConflict.make({
			detail: "WorkOrder launch repository identity does not match its initial placement",
		});
	}
});

const repositoryObservationMatchesLaunch = (
	launch: WorkOrderLaunchIntent,
	observation: ObservedWorkOrderExecution,
) => {
	const expected = launch.repository;
	const actual = observation.repository;
	if (actual === undefined) {
		return observation.status === "failed" || expected === undefined;
	}
	return (
		expected !== undefined &&
		expected.repositorySshUrl === actual.repositorySshUrl &&
		expected.baseCommit === actual.baseCommit &&
		expected.bundleDigest === actual.bundleDigest &&
		expected.bundleSizeBytes === actual.bundleSizeBytes &&
		expected.workspacePath === actual.workspacePath
	);
};

export interface HostWorkOrderDesiredState {
	readonly revision: number;
	readonly workOrders: ReadonlyArray<WorkOrder>;
	readonly agentRuns: ReadonlyArray<AgentRun>;
	readonly placementAttempts: ReadonlyArray<PlacementAttempt>;
	readonly executionEpochs: ReadonlyArray<ExecutionEpoch>;
	readonly launches: ReadonlyArray<WorkOrderLaunchIntent>;
}

export interface HostWorkOrderObservation {
	readonly acceptedWorkOrderIds: ReadonlyArray<typeof WorkOrderId.Type>;
	readonly sandboxes: ReadonlyArray<Sandbox>;
	readonly agentRuns: ReadonlyArray<AgentRun>;
	readonly placementAttempts: ReadonlyArray<PlacementAttempt>;
	readonly executionEpochs: ReadonlyArray<ExecutionEpoch>;
	readonly executions: ReadonlyArray<ObservedWorkOrderExecution>;
}

export class WorkOrderStore extends Context.Service<
	WorkOrderStore,
	{
		readonly commitInitialPlacement: (
			placement: InitialPlacement,
			launch?: WorkOrderLaunchIntent,
			now?: typeof Timestamp.Type,
		) => Effect.Effect<
			InitialPlacement,
			WorkOrderOwnershipConflict | WorkOrderOwnershipStorageError
		>;
		readonly getInitialPlacement: (
			workOrderId: typeof WorkOrderId.Type,
		) => Effect.Effect<
			InitialPlacement,
			WorkOrderOwnershipNotFound | WorkOrderOwnershipStorageError
		>;
		readonly getPlacedWorkOrder: (
			workOrderId: typeof WorkOrderId.Type,
		) => Effect.Effect<
			PlacedWorkOrder,
			WorkOrderOwnershipNotFound | WorkOrderOwnershipStorageError
		>;
		readonly desiredForHost: (
			hostId: typeof HostId.Type,
		) => Effect.Effect<HostWorkOrderDesiredState, WorkOrderOwnershipStorageError>;
		readonly observeHostOwnership: (
			hostId: typeof HostId.Type,
			bootId: typeof BootId.Type,
			observation: HostWorkOrderObservation,
			now?: typeof Timestamp.Type,
		) => Effect.Effect<void, WorkOrderOwnershipConflict | WorkOrderOwnershipStorageError>;
	}
>()("@nartctl/controller/WorkOrderStore") {}

export const WorkOrderStoreLive = Layer.effect(
	WorkOrderStore,
	Effect.gen(function* () {
		const sql = yield* SqlClient.SqlClient;

		const getInitialPlacement = Effect.fn("WorkOrderStore.getInitialPlacement")(function* (
			workOrderId: typeof WorkOrderId.Type,
		) {
			const workOrderRows = yield* sql<typeof BodyRow.Type>`
				SELECT body_json FROM work_orders WHERE work_order_id = ${workOrderId}
			`.pipe(Effect.mapError(storageError("find WorkOrder")));
			const decodedWorkOrderRows = yield* decodeBodyRows(workOrderRows).pipe(
				Effect.mapError(storageError("decode WorkOrder row")),
			);
			const workOrderRow = decodedWorkOrderRows[0];
			if (workOrderRow === undefined) {
				return yield* WorkOrderOwnershipNotFound.make({ workOrderId });
			}
			const workOrder = yield* decodeWorkOrder(workOrderRow.body_json);

			const agentRows = yield* sql<typeof BodyRow.Type>`
				SELECT body_json FROM agent_runs WHERE work_order_id = ${workOrderId}
			`.pipe(Effect.mapError(storageError("find AgentRun")));
			const attemptRows = yield* sql<typeof BodyRow.Type>`
				SELECT placement_attempts.body_json
				FROM placement_attempts
				JOIN agent_runs USING (agent_run_id)
				WHERE agent_runs.work_order_id = ${workOrderId}
				ORDER BY placement_attempts.attempt_ordinal
			`.pipe(Effect.mapError(storageError("find PlacementAttempt")));
			const epochRows = yield* sql<typeof BodyRow.Type>`
				SELECT execution_epochs.body_json
				FROM execution_epochs
				JOIN placement_attempts USING (attempt_id)
				JOIN agent_runs USING (agent_run_id)
				WHERE agent_runs.work_order_id = ${workOrderId}
				ORDER BY placement_attempts.attempt_ordinal, execution_epochs.epoch_ordinal
			`.pipe(Effect.mapError(storageError("find ExecutionEpoch")));
			const sandboxRows = yield* sql<typeof SandboxRow.Type>`
				SELECT sandbox_id, work_order_id, host_id, template_revision_id,
					desired_state, desired_revision, observed_lifecycle,
					current_attempt_id, current_epoch_id, guest_boot_id
				FROM sandboxes
				WHERE work_order_id = ${workOrderId}
			`.pipe(Effect.mapError(storageError("find Sandbox")));

			const decodedAgentRows = yield* decodeBodyRows(agentRows).pipe(
				Effect.mapError(storageError("decode AgentRun row")),
			);
			const decodedAttemptRows = yield* decodeBodyRows(attemptRows).pipe(
				Effect.mapError(storageError("decode PlacementAttempt row")),
			);
			const decodedEpochRows = yield* decodeBodyRows(epochRows).pipe(
				Effect.mapError(storageError("decode ExecutionEpoch row")),
			);
			const decodedSandboxRows = yield* decodeSandboxRows(sandboxRows).pipe(
				Effect.mapError(storageError("decode Sandbox row")),
			);
			const agentRunRow = decodedAgentRows[0];
			const attemptRow = decodedAttemptRows[0];
			const epochRow = decodedEpochRows[0];
			const sandboxRow = decodedSandboxRows[0];
			if (
				agentRunRow === undefined ||
				attemptRow === undefined ||
				epochRow === undefined ||
				sandboxRow === undefined
			) {
				return yield* WorkOrderOwnershipStorageError.make({
					operation: "read complete initial placement",
					cause: new Error(`WorkOrder ${workOrderId} has incomplete ownership state`),
				});
			}
			return InitialPlacement.make({
				workOrder,
				agentRun: yield* decodeAgentRun(agentRunRow.body_json),
				attempt: yield* decodeAttempt(attemptRow.body_json),
				sandbox: sandboxFromRow(sandboxRow),
				initialEpoch: yield* decodeEpoch(epochRow.body_json),
			});
		});

		const getExecution = Effect.fn("WorkOrderStore.getExecution")(function* (
			workOrderId: typeof WorkOrderId.Type,
		) {
			const rows = yield* sql<typeof WorkOrderLaunchRow.Type>`
				SELECT launch_json, status, observation_json, created_at, updated_at
				FROM work_order_launches
				WHERE work_order_id = ${workOrderId}
			`.pipe(Effect.mapError(storageError("find WorkOrder launch")));
			const decoded = yield* decodeLaunchRows(rows).pipe(
				Effect.mapError(storageError("decode WorkOrder launch row")),
			);
			const row = decoded[0];
			if (row === undefined) {
				return yield* WorkOrderOwnershipNotFound.make({ workOrderId });
			}
			return WorkOrderExecution.make({
				launch: yield* decodeLaunch(row.launch_json),
				status: row.status,
				...(row.observation_json === null
					? {}
					: { observation: yield* decodeExecutionObservation(row.observation_json) }),
				createdAt: row.created_at,
				updatedAt: row.updated_at,
			});
		});

		const getPlacedWorkOrder = Effect.fn("WorkOrderStore.getPlacedWorkOrder")(function* (
			workOrderId: typeof WorkOrderId.Type,
		) {
			return PlacedWorkOrder.make({
				placement: yield* getInitialPlacement(workOrderId),
				execution: yield* getExecution(workOrderId),
			});
		});

		const epochsForWorkOrder = Effect.fn("WorkOrderStore.epochsForWorkOrder")(function* (
			workOrderId: typeof WorkOrderId.Type,
		) {
			const rows = yield* sql<typeof BodyRow.Type>`
				SELECT execution_epochs.body_json
				FROM execution_epochs
				JOIN placement_attempts USING (attempt_id)
				JOIN agent_runs USING (agent_run_id)
				WHERE agent_runs.work_order_id = ${workOrderId}
				ORDER BY placement_attempts.attempt_ordinal, execution_epochs.epoch_ordinal
			`.pipe(Effect.mapError(storageError("read WorkOrder execution epochs")));
			const decoded = yield* decodeBodyRows(rows).pipe(
				Effect.mapError(storageError("decode WorkOrder execution epoch rows")),
			);
			return yield* decodeBodies(decoded, decodeEpoch);
		});

		return {
			commitInitialPlacement: Effect.fn("WorkOrderStore.commitInitialPlacement")(
				function* (placement, launch, now) {
					yield* validateInitialPlacement(placement);
					if ((launch === undefined) !== (now === undefined)) {
						return yield* WorkOrderOwnershipConflict.make({
							detail: "Initial placement launch and timestamp must be supplied together",
						});
					}
					if (launch !== undefined) yield* validateLaunch(placement, launch);
					return yield* sql
						.withTransaction(
							Effect.gen(function* () {
								const existing = yield* getInitialPlacement(
									placement.workOrder.id,
								).pipe(
									Effect.catchTag("WorkOrderOwnershipNotFound", () =>
										Effect.succeed(undefined),
									),
								);
								if (existing !== undefined) {
									if (isDeepStrictEqual(existing, placement)) {
										if (launch === undefined) return existing;
										const execution = yield* getExecution(
											placement.workOrder.id,
										).pipe(
											Effect.catchTag("WorkOrderOwnershipNotFound", () =>
												WorkOrderOwnershipConflict.make({
													detail: `WorkOrder ${placement.workOrder.id} has no immutable launch`,
												}),
											),
										);
										if (isDeepStrictEqual(execution.launch, launch))
											return existing;
									}
									return yield* WorkOrderOwnershipConflict.make({
										detail: `WorkOrder ${placement.workOrder.id} ownership cannot change during initial placement`,
									});
								}
								yield* sql`
								INSERT INTO work_orders (work_order_id, body_json)
								VALUES (${placement.workOrder.id}, ${JSON.stringify(placement.workOrder)})
							`.pipe(Effect.mapError(storageError("create WorkOrder")));
								yield* sql`
								INSERT INTO agent_runs (agent_run_id, work_order_id, body_json)
								VALUES (${placement.agentRun.id}, ${placement.workOrder.id}, ${JSON.stringify(placement.agentRun)})
							`.pipe(Effect.mapError(storageError("create AgentRun")));
								yield* sql`
								INSERT INTO placement_attempts (
									attempt_id, agent_run_id, host_id, sandbox_id, attempt_ordinal, body_json
								) VALUES (
									${placement.attempt.id}, ${placement.agentRun.id}, ${placement.attempt.hostId},
									${placement.sandbox.id}, 0, ${JSON.stringify(placement.attempt)}
								)
							`.pipe(Effect.mapError(storageError("create PlacementAttempt")));
								yield* sql`
								INSERT INTO execution_epochs (
									execution_epoch_id, attempt_id, epoch_ordinal, fencing_token, body_json
								) VALUES (
									${placement.initialEpoch.id}, ${placement.attempt.id}, 0,
									${placement.initialEpoch.fencingToken}, ${JSON.stringify(placement.initialEpoch)}
								)
							`.pipe(Effect.mapError(storageError("create ExecutionEpoch")));
								yield* sql`
								INSERT INTO sandboxes (
									sandbox_id, work_order_id, host_id, template_revision_id,
									desired_state, desired_revision, observed_lifecycle,
									current_attempt_id, current_epoch_id, guest_boot_id
								) VALUES (
									${placement.sandbox.id}, ${placement.workOrder.id}, ${placement.attempt.hostId},
									${placement.sandbox.templateRevisionId}, ${placement.sandbox.desiredState},
									${placement.sandbox.desiredRevision}, ${placement.sandbox.observedLifecycle},
									${placement.attempt.id}, ${placement.initialEpoch.id},
									${placement.sandbox.guestBootId ?? null}
								)
							`.pipe(Effect.mapError(storageError("create Sandbox")));
								if (launch !== undefined && now !== undefined) {
									yield* sql`
										INSERT INTO work_order_launches (
											work_order_id, host_id, sandbox_id, launch_json, status,
											created_at, updated_at
										) VALUES (
											${placement.workOrder.id}, ${placement.attempt.hostId}, ${placement.sandbox.id},
											${JSON.stringify(launch)}, 'pending', ${now}, ${now}
										)
									`.pipe(
										Effect.mapError(storageError("create WorkOrder launch")),
									);
								}
								yield* sql`
								INSERT INTO host_desired_revisions (host_id, revision)
								VALUES (${placement.attempt.hostId}, 1)
								ON CONFLICT(host_id) DO UPDATE SET revision = revision + 1
							`.pipe(
									Effect.mapError(
										storageError("advance Host desired-state revision"),
									),
								);
								return placement;
							}),
						)
						.pipe(
							Effect.catchTag("SqlError", (cause) =>
								Effect.fail(
									storageError("commit initial placement transaction")(cause),
								),
							),
						);
				},
			),

			getInitialPlacement,
			getPlacedWorkOrder,

			observeHostOwnership: Effect.fn("WorkOrderStore.observeHostOwnership")(
				function* (hostId, bootId, observation, now) {
					if (observation.acceptedWorkOrderIds.length === 0) return;
					yield* sql
						.withTransaction(
							Effect.gen(function* () {
								for (const workOrderId of observation.acceptedWorkOrderIds) {
									const stored = yield* getInitialPlacement(workOrderId).pipe(
										Effect.catchTag("WorkOrderOwnershipNotFound", () =>
											Effect.succeed(undefined),
										),
									);
									if (stored === undefined) continue;
									if (stored.sandbox.hostId !== hostId) {
										return yield* WorkOrderOwnershipConflict.make({
											detail: `Host ${hostId} reported WorkOrder ${workOrderId} owned by ${stored.sandbox.hostId}`,
										});
									}
									const agentRun = observation.agentRuns.find(
										(run) => run.workOrderId === workOrderId,
									);
									const sandbox = observation.sandboxes.find(
										(candidate) => candidate.workOrderId === workOrderId,
									);
									const attempt = observation.placementAttempts.find(
										(candidate) => candidate.agentRunId === agentRun?.id,
									);
									const epochs = observation.executionEpochs.filter(
										(epoch) => epoch.attemptId === attempt?.id,
									);
									if (
										agentRun === undefined ||
										sandbox === undefined ||
										attempt === undefined
									) {
										return yield* WorkOrderOwnershipConflict.make({
											detail: `Host ${hostId} reported incomplete ownership for WorkOrder ${workOrderId}`,
										});
									}
									const hostDesiredStateIsStale =
										sandbox.desiredRevision < stored.sandbox.desiredRevision;
									yield* validateAgentRunRelationships(
										agentRun,
										stored.workOrder,
										[attempt],
										epochs,
									).pipe(
										Effect.mapError((error: DomainInvariantError) =>
											WorkOrderOwnershipConflict.make({
												detail: error.detail,
											}),
										),
									);
									if (
										!isDeepStrictEqual(agentRun, stored.agentRun) ||
										attempt.id !== stored.attempt.id ||
										attempt.agentRunId !== stored.attempt.agentRunId ||
										attempt.hostId !== stored.attempt.hostId ||
										attempt.sandboxId !== stored.attempt.sandboxId ||
										attempt.startedAt !== stored.attempt.startedAt ||
										sandbox.id !== stored.sandbox.id ||
										sandbox.hostId !== stored.sandbox.hostId ||
										sandbox.templateRevisionId !==
											stored.sandbox.templateRevisionId ||
										sandbox.desiredRevision > stored.sandbox.desiredRevision ||
										(sandbox.desiredRevision ===
											stored.sandbox.desiredRevision &&
											sandbox.desiredState !== stored.sandbox.desiredState) ||
										sandbox.currentAttemptId !== stored.sandbox.currentAttemptId
									) {
										return yield* WorkOrderOwnershipConflict.make({
											detail: `Host ${hostId} changed immutable ownership for WorkOrder ${workOrderId}`,
										});
									}
									const storedEpochs = yield* epochsForWorkOrder(workOrderId);
									if (
										epochs.length < storedEpochs.length ||
										epochs.length > storedEpochs.length + 1
									) {
										return yield* WorkOrderOwnershipConflict.make({
											detail: `Host ${hostId} reported an invalid execution-epoch history length for WorkOrder ${workOrderId}`,
										});
									}
									for (const [index, storedEpoch] of storedEpochs.entries()) {
										const observedEpoch = epochs[index];
										if (
											observedEpoch === undefined ||
											observedEpoch.id !== storedEpoch.id ||
											observedEpoch.attemptId !== storedEpoch.attemptId ||
											observedEpoch.parentEpochId !==
												storedEpoch.parentEpochId ||
											observedEpoch.mintedBy !== storedEpoch.mintedBy ||
											observedEpoch.fencingToken !==
												storedEpoch.fencingToken ||
											observedEpoch.hostBootId !== storedEpoch.hostBootId ||
											observedEpoch.startedAt !== storedEpoch.startedAt
										) {
											return yield* WorkOrderOwnershipConflict.make({
												detail: `Host ${hostId} changed immutable execution-epoch identity for WorkOrder ${workOrderId}`,
											});
										}
										yield* sql`
										UPDATE execution_epochs
										SET body_json = ${JSON.stringify(observedEpoch)}
										WHERE execution_epoch_id = ${observedEpoch.id}
									`.pipe(
											Effect.mapError(
												storageError("update observed ExecutionEpoch"),
											),
										);
									}
									const successor = epochs[storedEpochs.length];
									if (successor !== undefined) {
										const parent = storedEpochs[storedEpochs.length - 1];
										if (parent === undefined) {
											return yield* WorkOrderOwnershipConflict.make({
												detail: `WorkOrder ${workOrderId} has no parent execution epoch`,
											});
										}
										yield* validateHostRecoveryEpoch(
											stored.workOrder,
											stored.sandbox,
											stored.attempt,
											parent,
											successor,
										).pipe(
											Effect.mapError((error: DomainInvariantError) =>
												WorkOrderOwnershipConflict.make({
													detail: error.detail,
												}),
											),
										);
										const observedParent = epochs[storedEpochs.length - 1];
										if (
											observedParent === undefined ||
											observedParent.state !== "interrupted" ||
											observedParent.endedAt === undefined ||
											successor.hostBootId !== bootId ||
											sandbox.currentEpochId !== successor.id ||
											(successor.state === "failed"
												? attempt.state !== "failed" ||
													sandbox.observedLifecycle !== "failed" ||
													successor.endedAt === undefined
												: attempt.state !== "running" ||
													(successor.state !== "pending" &&
														successor.state !== "running") ||
													(sandbox.observedLifecycle !== "recovering" &&
														sandbox.observedLifecycle !==
															"waiting-for-guest-agent"))
										) {
											return yield* WorkOrderOwnershipConflict.make({
												detail: `Host ${hostId} reported an invalid recovery transition for WorkOrder ${workOrderId}`,
											});
										}
										yield* sql`
										INSERT INTO execution_epochs (
											execution_epoch_id, attempt_id, epoch_ordinal, fencing_token, body_json
										) VALUES (
											${successor.id}, ${attempt.id}, ${storedEpochs.length},
											${successor.fencingToken}, ${JSON.stringify(successor)}
										)
									`.pipe(
											Effect.mapError(
												storageError("adopt Host recovery ExecutionEpoch"),
											),
										);
									}
									yield* sql`
									UPDATE placement_attempts SET body_json = ${JSON.stringify(attempt)}
									WHERE attempt_id = ${attempt.id}
								`.pipe(
										Effect.mapError(
											storageError("update observed PlacementAttempt"),
										),
									);
									if (!hostDesiredStateIsStale) {
										yield* sql`
										UPDATE sandboxes
										SET observed_lifecycle = ${sandbox.observedLifecycle},
											current_attempt_id = ${sandbox.currentAttemptId ?? null},
											current_epoch_id = ${sandbox.currentEpochId ?? null},
											guest_boot_id = ${sandbox.guestBootId ?? null}
										WHERE sandbox_id = ${sandbox.id}
									`.pipe(
											Effect.mapError(
												storageError("update observed Sandbox ownership"),
											),
										);
									}
									if (successor !== undefined) {
										yield* sql`
										INSERT INTO host_desired_revisions (host_id, revision)
										VALUES (${hostId}, 1)
										ON CONFLICT(host_id) DO UPDATE SET revision = revision + 1
									`.pipe(
											Effect.mapError(
												storageError("advance adopted recovery revision"),
											),
										);
									}
								}
								for (const execution of observation.executions) {
									if (now === undefined) {
										return yield* WorkOrderOwnershipConflict.make({
											detail: "WorkOrder execution observation requires a Controller timestamp",
										});
									}
									const placed = yield* getPlacedWorkOrder(
										execution.workOrderId,
									).pipe(
										Effect.catchTag("WorkOrderOwnershipNotFound", () =>
											WorkOrderOwnershipConflict.make({
												detail: `Host ${hostId} reported unknown WorkOrder execution ${execution.workOrderId}`,
											}),
										),
									);
									if (
										placed.placement.attempt.hostId !== hostId ||
										placed.placement.sandbox.id !== execution.sandboxId
									) {
										return yield* WorkOrderOwnershipConflict.make({
											detail: `Host ${hostId} reported WorkOrder execution with mismatched ownership`,
										});
									}
									if (
										!repositoryObservationMatchesLaunch(
											placed.execution.launch,
											execution,
										)
									) {
										return yield* WorkOrderOwnershipConflict.make({
											detail: `Host ${hostId} reported WorkOrder repository evidence that differs from its immutable launch`,
										});
									}
									if (placed.execution.status !== "pending") {
										if (
											!isDeepStrictEqual(
												placed.execution.observation,
												execution,
											)
										) {
											return yield* WorkOrderOwnershipConflict.make({
												detail: `Host ${hostId} changed completed WorkOrder execution ${execution.workOrderId}`,
											});
										}
										continue;
									}
									yield* sql`
										UPDATE work_order_launches
										SET status = ${execution.status}, observation_json = ${JSON.stringify(execution)},
											updated_at = ${now}
										WHERE work_order_id = ${execution.workOrderId}
									`.pipe(
										Effect.mapError(storageError("record WorkOrder execution")),
									);
									yield* sql`
										INSERT INTO host_desired_revisions (host_id, revision)
										VALUES (${hostId}, 1)
										ON CONFLICT(host_id) DO UPDATE SET revision = revision + 1
									`.pipe(
										Effect.mapError(
											storageError("advance completed WorkOrder revision"),
										),
									);
								}
							}),
						)
						.pipe(
							Effect.catchTag("SqlError", (cause) =>
								Effect.fail(
									storageError("observe Host WorkOrder ownership transaction")(
										cause,
									),
								),
							),
						);
				},
			),

			desiredForHost: Effect.fn("WorkOrderStore.desiredForHost")(function* (hostId) {
				const revisionRows = yield* sql<typeof HostDesiredRevisionRow.Type>`
					SELECT revision FROM host_desired_revisions WHERE host_id = ${hostId}
				`.pipe(Effect.mapError(storageError("read Host desired-state revision")));
				const workOrderRows = yield* sql<typeof BodyRow.Type>`
					SELECT work_orders.body_json
					FROM work_orders
					JOIN agent_runs USING (work_order_id)
					JOIN placement_attempts USING (agent_run_id)
					WHERE placement_attempts.host_id = ${hostId}
					ORDER BY work_orders.work_order_id
				`.pipe(Effect.mapError(storageError("read Host WorkOrders")));
				const agentRows = yield* sql<typeof BodyRow.Type>`
					SELECT agent_runs.body_json
					FROM agent_runs
					JOIN placement_attempts USING (agent_run_id)
					WHERE placement_attempts.host_id = ${hostId}
					ORDER BY agent_runs.agent_run_id
				`.pipe(Effect.mapError(storageError("read Host AgentRuns")));
				const attemptRows = yield* sql<typeof BodyRow.Type>`
					SELECT body_json FROM placement_attempts
					WHERE host_id = ${hostId}
					ORDER BY attempt_id
				`.pipe(Effect.mapError(storageError("read Host PlacementAttempts")));
				const epochRows = yield* sql<typeof BodyRow.Type>`
					SELECT execution_epochs.body_json
					FROM execution_epochs
					JOIN placement_attempts USING (attempt_id)
					WHERE placement_attempts.host_id = ${hostId}
					ORDER BY placement_attempts.attempt_ordinal, execution_epochs.epoch_ordinal
				`.pipe(Effect.mapError(storageError("read Host ExecutionEpochs")));
				const launchRows = yield* sql<typeof WorkOrderLaunchRow.Type>`
					SELECT launch_json, status, observation_json, created_at, updated_at
					FROM work_order_launches
					WHERE host_id = ${hostId} AND status = 'pending'
					ORDER BY work_order_id
				`.pipe(Effect.mapError(storageError("read Host WorkOrder launches")));
				const revisions = yield* decodeRevisionRows(revisionRows).pipe(
					Effect.mapError(storageError("decode Host desired-state revision")),
				);
				const decodedWorkOrderRows = yield* decodeBodyRows(workOrderRows).pipe(
					Effect.mapError(storageError("decode Host WorkOrder rows")),
				);
				const decodedAgentRows = yield* decodeBodyRows(agentRows).pipe(
					Effect.mapError(storageError("decode Host AgentRun rows")),
				);
				const decodedAttemptRows = yield* decodeBodyRows(attemptRows).pipe(
					Effect.mapError(storageError("decode Host PlacementAttempt rows")),
				);
				const decodedEpochRows = yield* decodeBodyRows(epochRows).pipe(
					Effect.mapError(storageError("decode Host ExecutionEpoch rows")),
				);
				const decodedLaunchRows = yield* decodeLaunchRows(launchRows).pipe(
					Effect.mapError(storageError("decode Host WorkOrder launch rows")),
				);
				return {
					revision: revisions[0]?.revision ?? 0,
					workOrders: yield* decodeBodies(decodedWorkOrderRows, decodeWorkOrder),
					agentRuns: yield* decodeBodies(decodedAgentRows, decodeAgentRun),
					placementAttempts: yield* decodeBodies(decodedAttemptRows, decodeAttempt),
					executionEpochs: yield* decodeBodies(decodedEpochRows, decodeEpoch),
					launches: yield* Effect.forEach(decodedLaunchRows, (row) =>
						decodeLaunch(row.launch_json),
					),
				};
			}),
		};
	}),
);
