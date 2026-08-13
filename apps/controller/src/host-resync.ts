import {
	BootId,
	ConditionKind,
	HostId,
	IncarnationId,
	NonEmptyString,
	NonNegativeInteger,
	type PlacementAttempt,
	type Sandbox,
	SandboxDesiredState,
	SandboxId,
	Timestamp,
} from "@nartctl/domain";
import {
	HostProcessIdentity,
	HostRestartEvidence,
	ObservedSandboxInventory,
} from "@nartctl/protocol";
import { Context, Effect, Layer, Schema } from "effect";
import * as SqlClient from "effect/unstable/sql/SqlClient";

import {
	planSandboxRecovery,
	SandboxRecoveryDisposition,
	SandboxRecoveryPlan,
	type SandboxRecoveryPlanningError,
} from "./sandbox-recovery.js";

const HostResyncStatus = Schema.Literals(["awaiting-snapshot", "synchronized"]);

export class HostResyncState extends Schema.Class<HostResyncState>("HostResyncState")({
	hostId: HostId,
	currentBootId: BootId,
	previousBootId: Schema.optionalKey(BootId),
	bootChanged: Schema.Boolean,
	controllerIncarnationId: IncarnationId,
	status: HostResyncStatus,
	connectedAt: Timestamp,
	synchronizedAt: Schema.optionalKey(Timestamp),
	restartEvidence: HostRestartEvidence,
	sandboxInventory: Schema.Array(ObservedSandboxInventory),
	recoveryPlans: Schema.Array(SandboxRecoveryPlan),
}) {}

export class HostResyncNotFound extends Schema.TaggedErrorClass<HostResyncNotFound>()(
	"HostResyncNotFound",
	{ hostId: HostId },
) {}

export class HostResyncConflict extends Schema.TaggedErrorClass<HostResyncConflict>()(
	"HostResyncConflict",
	{ detail: Schema.NonEmptyString },
) {}

export class HostResyncStorageError extends Schema.TaggedErrorClass<HostResyncStorageError>()(
	"HostResyncStorageError",
	{ operation: Schema.NonEmptyString, cause: Schema.Defect() },
) {}

const HostResyncRow = Schema.Struct({
	host_id: HostId,
	current_boot_id: BootId,
	previous_boot_id: Schema.NullOr(BootId),
	boot_changed: Schema.Literals([0, 1]),
	controller_incarnation_id: IncarnationId,
	status: HostResyncStatus,
	connected_at: Timestamp,
	synchronized_at: Schema.NullOr(Timestamp),
	host_reported_previous_boot_id: Schema.NullOr(BootId),
	restart_classification: Schema.Literals([
		"unknown",
		"same-host-boot",
		"clean-host-restart",
		"unclean-host-restart",
	]),
});

const HostSandboxInventoryRow = Schema.Struct({
	host_id: HostId,
	sandbox_id: Schema.String,
	disk_state: Schema.Literals(["present", "missing"]),
	disk_size_bytes: Schema.NullOr(Schema.Int),
	recovery_state: Schema.Literals(["ready", "missing", "incompatible"]),
	guest_protocol_version: Schema.NullOr(Schema.Int),
	runtime_state: Schema.Literals(["absent", "running", "stopped"]),
	process_pid: Schema.NullOr(Schema.Int),
	process_start_time_ticks: Schema.NullOr(Schema.Int),
	process_executable_path: Schema.NullOr(Schema.String),
	runtime_reason: Schema.Literals([
		"runtime-state-absent",
		"process-identity-matched",
		"process-absent",
		"process-identity-mismatch",
	]),
	observed_at: Timestamp,
});

const HostSandboxRecoveryPlanRow = Schema.Struct({
	host_id: HostId,
	sandbox_id: SandboxId,
	current_boot_id: BootId,
	controller_incarnation_id: IncarnationId,
	desired_state: Schema.NullOr(SandboxDesiredState),
	desired_revision: Schema.NullOr(NonNegativeInteger),
	observed_present: Schema.Literals([0, 1]),
	disposition: SandboxRecoveryDisposition,
	condition_kind: Schema.NullOr(ConditionKind),
	reason: NonEmptyString,
	planned_at: Timestamp,
});

const decodeRows = Schema.decodeUnknownEffect(Schema.Array(HostResyncRow));
const decodeInventoryRows = Schema.decodeUnknownEffect(Schema.Array(HostSandboxInventoryRow));
const decodeInventory = Schema.decodeUnknownEffect(Schema.Array(ObservedSandboxInventory));
const decodeRecoveryPlanRows = Schema.decodeUnknownEffect(Schema.Array(HostSandboxRecoveryPlanRow));
const storageError = (operation: string) => (cause: unknown) =>
	HostResyncStorageError.make({ operation, cause });

const fromRow = (
	row: typeof HostResyncRow.Type,
	sandboxInventory: ReadonlyArray<ObservedSandboxInventory>,
	recoveryPlans: ReadonlyArray<SandboxRecoveryPlan>,
): HostResyncState =>
	HostResyncState.make({
		hostId: row.host_id,
		currentBootId: row.current_boot_id,
		...(row.previous_boot_id === null ? {} : { previousBootId: row.previous_boot_id }),
		bootChanged: row.boot_changed === 1,
		controllerIncarnationId: row.controller_incarnation_id,
		status: row.status,
		connectedAt: row.connected_at,
		...(row.synchronized_at === null ? {} : { synchronizedAt: row.synchronized_at }),
		restartEvidence: HostRestartEvidence.make({
			classification: row.restart_classification,
			...(row.host_reported_previous_boot_id === null
				? {}
				: { previousBootId: row.host_reported_previous_boot_id }),
		}),
		sandboxInventory,
		recoveryPlans,
	});

const fromInventoryRow = (row: typeof HostSandboxInventoryRow.Type) => ({
	sandboxId: row.sandbox_id,
	diskState: row.disk_state,
	...(row.disk_size_bytes === null ? {} : { diskSizeBytes: row.disk_size_bytes }),
	recoveryState: row.recovery_state,
	...(row.guest_protocol_version === null
		? {}
		: { guestProtocolVersion: row.guest_protocol_version }),
	runtimeState: row.runtime_state,
	...(row.process_pid === null ||
	row.process_start_time_ticks === null ||
	row.process_executable_path === null
		? {}
		: {
				process: HostProcessIdentity.make({
					pid: row.process_pid,
					startTimeTicks: row.process_start_time_ticks,
					executablePath: row.process_executable_path,
				}),
			}),
	runtimeReason: row.runtime_reason,
});

const fromRecoveryPlanRow = (row: typeof HostSandboxRecoveryPlanRow.Type): SandboxRecoveryPlan =>
	SandboxRecoveryPlan.make({
		hostId: row.host_id,
		sandboxId: row.sandbox_id,
		bootId: row.current_boot_id,
		controllerIncarnationId: row.controller_incarnation_id,
		...(row.desired_state === null || row.desired_revision === null
			? {}
			: {
					desiredState: row.desired_state,
					desiredRevision: row.desired_revision,
				}),
		observed: row.observed_present === 1,
		disposition: row.disposition,
		...(row.condition_kind === null ? {} : { condition: row.condition_kind }),
		reason: row.reason,
		plannedAt: row.planned_at,
	});

export class HostResyncStore extends Context.Service<
	HostResyncStore,
	{
		readonly begin: (
			hostId: typeof HostId.Type,
			bootId: typeof BootId.Type,
			controllerIncarnationId: typeof IncarnationId.Type,
			now: typeof Timestamp.Type,
		) => Effect.Effect<HostResyncState, HostResyncStorageError>;
		readonly complete: (
			hostId: typeof HostId.Type,
			bootId: typeof BootId.Type,
			controllerIncarnationId: typeof IncarnationId.Type,
			restartEvidence: typeof HostRestartEvidence.Type,
			desiredSandboxes: ReadonlyArray<Sandbox>,
			placementAttempts: ReadonlyArray<PlacementAttempt>,
			sandboxInventory: ReadonlyArray<ObservedSandboxInventory>,
			now: typeof Timestamp.Type,
		) => Effect.Effect<
			HostResyncState,
			| HostResyncConflict
			| HostResyncNotFound
			| HostResyncStorageError
			| SandboxRecoveryPlanningError
		>;
		readonly get: (
			hostId: typeof HostId.Type,
		) => Effect.Effect<HostResyncState, HostResyncNotFound | HostResyncStorageError>;
	}
>()("@nartctl/controller/HostResyncStore") {}

export const HostResyncStoreLive = Layer.effect(
	HostResyncStore,
	Effect.gen(function* () {
		const sql = yield* SqlClient.SqlClient;

		const find = Effect.fn("HostResyncStore.find")(function* (hostId: typeof HostId.Type) {
			const rows = yield* sql<typeof HostResyncRow.Type>`
				SELECT host_id, current_boot_id, previous_boot_id, boot_changed,
					controller_incarnation_id, status, connected_at, synchronized_at,
					host_reported_previous_boot_id, restart_classification
				FROM host_resync_state
				WHERE host_id = ${hostId}
			`.pipe(Effect.mapError(storageError("find Host resync state")));
			return yield* decodeRows(rows).pipe(
				Effect.mapError(storageError("decode Host resync state")),
			);
		});

		const get = Effect.fn("HostResyncStore.get")(function* (hostId: typeof HostId.Type) {
			const rows = yield* find(hostId);
			const row = rows[0];
			if (row === undefined) return yield* HostResyncNotFound.make({ hostId });
			const rawInventoryRows = yield* sql<typeof HostSandboxInventoryRow.Type>`
				SELECT host_id, sandbox_id, disk_state, disk_size_bytes, recovery_state, runtime_state,
					guest_protocol_version, process_pid, process_start_time_ticks, process_executable_path,
					runtime_reason, observed_at
				FROM host_sandbox_inventory
				WHERE host_id = ${hostId}
				ORDER BY sandbox_id
			`.pipe(Effect.mapError(storageError("find Host Sandbox inventory")));
			const inventoryRows = yield* decodeInventoryRows(rawInventoryRows).pipe(
				Effect.mapError(storageError("decode Host Sandbox inventory rows")),
			);
			const sandboxInventory = yield* decodeInventory(
				inventoryRows.map(fromInventoryRow),
			).pipe(Effect.mapError(storageError("decode Host Sandbox inventory")));
			const rawRecoveryPlanRows = yield* sql<typeof HostSandboxRecoveryPlanRow.Type>`
				SELECT host_id, sandbox_id, current_boot_id, controller_incarnation_id,
					desired_state, desired_revision, observed_present, disposition, condition_kind,
					reason, planned_at
				FROM host_sandbox_recovery_plans
				WHERE host_id = ${hostId}
				ORDER BY sandbox_id
			`.pipe(Effect.mapError(storageError("find Host Sandbox recovery plans")));
			const recoveryPlanRows = yield* decodeRecoveryPlanRows(rawRecoveryPlanRows).pipe(
				Effect.mapError(storageError("decode Host Sandbox recovery plans")),
			);
			return fromRow(row, sandboxInventory, recoveryPlanRows.map(fromRecoveryPlanRow));
		});

		return {
			begin: Effect.fn("HostResyncStore.begin")(
				function* (hostId, bootId, controllerIncarnationId, now) {
					return yield* sql
						.withTransaction(
							Effect.gen(function* () {
								yield* sql`
									INSERT INTO host_resync_state (
										host_id, current_boot_id, previous_boot_id, boot_changed,
										controller_incarnation_id, status, connected_at, synchronized_at
									) VALUES (
										${hostId}, ${bootId}, NULL, 0,
										${controllerIncarnationId}, 'awaiting-snapshot', ${now}, NULL
									)
									ON CONFLICT(host_id) DO UPDATE SET
										previous_boot_id = host_resync_state.current_boot_id,
										boot_changed = CASE
											WHEN host_resync_state.current_boot_id = excluded.current_boot_id THEN 0
											ELSE 1
										END,
										current_boot_id = excluded.current_boot_id,
										controller_incarnation_id = excluded.controller_incarnation_id,
										status = 'awaiting-snapshot',
										connected_at = excluded.connected_at,
										synchronized_at = NULL
								`.pipe(Effect.mapError(storageError("begin Host resync")));
								return yield* get(hostId).pipe(
									Effect.catchTag("HostResyncNotFound", (cause) =>
										Effect.fail(storageError("read begun Host resync")(cause)),
									),
								);
							}),
						)
						.pipe(
							Effect.catchTag("SqlError", (cause) =>
								Effect.fail(storageError("begin Host resync transaction")(cause)),
							),
						);
				},
			),

			complete: Effect.fn("HostResyncStore.complete")(
				function* (
					hostId,
					bootId,
					controllerIncarnationId,
					restartEvidence,
					desiredSandboxes,
					placementAttempts,
					sandboxInventory,
					now,
				) {
					return yield* sql
						.withTransaction(
							Effect.gen(function* () {
								const existing = yield* get(hostId);
								if (
									existing.currentBootId !== bootId ||
									existing.controllerIncarnationId !== controllerIncarnationId
								) {
									return yield* HostResyncConflict.make({
										detail: `Host ${hostId} snapshot does not match its active resync identity`,
									});
								}
								if (existing.status === "synchronized") return existing;
								const recoveryPlans = yield* planSandboxRecovery(
									hostId,
									bootId,
									controllerIncarnationId,
									desiredSandboxes,
									placementAttempts,
									sandboxInventory,
									now,
								);
								yield* sql`
									DELETE FROM host_sandbox_inventory
									WHERE host_id = ${hostId}
								`.pipe(
									Effect.mapError(storageError("replace Host Sandbox inventory")),
								);
								for (const entry of sandboxInventory) {
									yield* sql`
										INSERT INTO host_sandbox_inventory (
											host_id, sandbox_id, disk_state, disk_size_bytes,
											recovery_state, guest_protocol_version, runtime_state,
											process_pid, process_start_time_ticks,
											process_executable_path, runtime_reason, observed_at
										) VALUES (
											${hostId}, ${entry.sandboxId}, ${entry.diskState},
											${entry.diskSizeBytes ?? null}, ${entry.recoveryState},
											${entry.guestProtocolVersion ?? null}, ${entry.runtimeState},
											${entry.process?.pid ?? null}, ${entry.process?.startTimeTicks ?? null},
											${entry.process?.executablePath ?? null}, ${entry.runtimeReason}, ${now}
										)
									`.pipe(
										Effect.mapError(
											storageError("persist Host Sandbox inventory"),
										),
									);
								}
								yield* sql`
									DELETE FROM host_sandbox_recovery_plans
									WHERE host_id = ${hostId}
								`.pipe(
									Effect.mapError(
										storageError("replace Host Sandbox recovery plans"),
									),
								);
								for (const plan of recoveryPlans) {
									yield* sql`
										INSERT INTO host_sandbox_recovery_plans (
											host_id, sandbox_id, current_boot_id,
											controller_incarnation_id, desired_state, desired_revision,
											observed_present, disposition, condition_kind, reason, planned_at
										) VALUES (
											${plan.hostId}, ${plan.sandboxId}, ${plan.bootId},
											${plan.controllerIncarnationId}, ${plan.desiredState ?? null},
											${plan.desiredRevision ?? null}, ${plan.observed ? 1 : 0},
											${plan.disposition}, ${plan.condition ?? null},
											${plan.reason}, ${plan.plannedAt}
										)
									`.pipe(
										Effect.mapError(
											storageError("persist Host Sandbox recovery plan"),
										),
									);
								}
								yield* sql`
									UPDATE host_resync_state
									SET status = 'synchronized', synchronized_at = ${now},
										host_reported_previous_boot_id = ${restartEvidence.previousBootId ?? null},
										restart_classification = ${restartEvidence.classification}
									WHERE host_id = ${hostId}
								`.pipe(Effect.mapError(storageError("complete Host resync")));
								return yield* get(hostId);
							}),
						)
						.pipe(
							Effect.catchTag("SqlError", (cause) =>
								Effect.fail(
									storageError("complete Host resync transaction")(cause),
								),
							),
						);
				},
			),

			get,
		};
	}),
);
