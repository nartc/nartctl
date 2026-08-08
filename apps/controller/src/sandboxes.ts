import {
	AttemptId,
	BootId,
	ExecutionEpochId,
	HostId,
	NonEmptyString,
	NonNegativeInteger,
	Sandbox,
	SandboxDesiredState,
	SandboxId,
	SandboxObservedLifecycle,
	TemplateRevisionId,
	WorkOrderId,
} from "@nartctl/domain";
import { Context, Effect, Layer, Schema } from "effect";
import * as SqlClient from "effect/unstable/sql/SqlClient";

export class SandboxNotFound extends Schema.TaggedErrorClass<SandboxNotFound>()("SandboxNotFound", {
	sandboxId: SandboxId,
}) {}

export class SandboxConflict extends Schema.TaggedErrorClass<SandboxConflict>()("SandboxConflict", {
	detail: NonEmptyString,
}) {}

export class SandboxStorageError extends Schema.TaggedErrorClass<SandboxStorageError>()(
	"SandboxStorageError",
	{ operation: NonEmptyString, cause: Schema.Defect() },
) {}

export const SandboxRow = Schema.Struct({
	sandbox_id: SandboxId,
	work_order_id: WorkOrderId,
	host_id: HostId,
	template_revision_id: TemplateRevisionId,
	desired_state: SandboxDesiredState,
	desired_revision: NonNegativeInteger,
	observed_lifecycle: SandboxObservedLifecycle,
	current_attempt_id: Schema.NullOr(AttemptId),
	current_epoch_id: Schema.NullOr(ExecutionEpochId),
	guest_boot_id: Schema.NullOr(BootId),
});

const HostDesiredRevisionRow = Schema.Struct({ revision: NonNegativeInteger });
const decodeRows = Schema.decodeUnknownEffect(Schema.Array(SandboxRow));
const decodeRevisionRows = Schema.decodeUnknownEffect(Schema.Array(HostDesiredRevisionRow));
const storageError = (operation: string) => (cause: unknown) =>
	SandboxStorageError.make({ operation, cause });

export const sandboxFromRow = (row: typeof SandboxRow.Type): Sandbox =>
	Sandbox.make({
		id: row.sandbox_id,
		workOrderId: row.work_order_id,
		hostId: row.host_id,
		templateRevisionId: row.template_revision_id,
		desiredState: row.desired_state,
		desiredRevision: row.desired_revision,
		observedLifecycle: row.observed_lifecycle,
		...(row.current_attempt_id === null ? {} : { currentAttemptId: row.current_attempt_id }),
		...(row.current_epoch_id === null ? {} : { currentEpochId: row.current_epoch_id }),
		...(row.guest_boot_id === null ? {} : { guestBootId: row.guest_boot_id }),
	});

const sameSandbox = (left: Sandbox, right: Sandbox): boolean =>
	left.id === right.id &&
	left.workOrderId === right.workOrderId &&
	left.hostId === right.hostId &&
	left.templateRevisionId === right.templateRevisionId &&
	left.desiredState === right.desiredState &&
	left.desiredRevision === right.desiredRevision &&
	left.observedLifecycle === right.observedLifecycle &&
	left.currentAttemptId === right.currentAttemptId &&
	left.currentEpochId === right.currentEpochId &&
	left.guestBootId === right.guestBootId;

const sameImmutableIdentity = (left: Sandbox, right: Sandbox): boolean =>
	left.id === right.id &&
	left.workOrderId === right.workOrderId &&
	left.hostId === right.hostId &&
	left.templateRevisionId === right.templateRevisionId;

export class SandboxStore extends Context.Service<
	SandboxStore,
	{
		readonly put: (
			sandbox: Sandbox,
		) => Effect.Effect<Sandbox, SandboxConflict | SandboxStorageError>;
		readonly get: (
			sandboxId: typeof SandboxId.Type,
		) => Effect.Effect<Sandbox, SandboxNotFound | SandboxStorageError>;
		readonly discard: (
			sandboxId: typeof SandboxId.Type,
		) => Effect.Effect<Sandbox, SandboxNotFound | SandboxStorageError>;
		readonly desiredForHost: (
			hostId: typeof HostId.Type,
		) => Effect.Effect<
			{ readonly revision: number; readonly sandboxes: ReadonlyArray<Sandbox> },
			SandboxStorageError
		>;
	}
>()("@nartctl/controller/SandboxStore") {}

export const SandboxStoreLive = Layer.effect(
	SandboxStore,
	Effect.gen(function* () {
		const sql = yield* SqlClient.SqlClient;
		const bumpDesiredRevision = Effect.fn("SandboxStore.bumpDesiredRevision")(function* (
			hostId: typeof HostId.Type,
		) {
			yield* sql`
				INSERT INTO host_desired_revisions (host_id, revision)
				VALUES (${hostId}, 1)
				ON CONFLICT(host_id) DO UPDATE SET revision = revision + 1
			`.pipe(Effect.mapError(storageError("advance Host desired-state revision")));
		});

		const get = Effect.fn("SandboxStore.get")(function* (sandboxId: typeof SandboxId.Type) {
			const rows = yield* sql<typeof SandboxRow.Type>`
				SELECT sandbox_id, work_order_id, host_id, template_revision_id,
					desired_state, desired_revision, observed_lifecycle,
					current_attempt_id, current_epoch_id, guest_boot_id
				FROM sandboxes
				WHERE sandbox_id = ${sandboxId}
			`.pipe(Effect.mapError(storageError("find Sandbox")));
			const decoded = yield* decodeRows(rows).pipe(
				Effect.mapError(storageError("decode Sandbox")),
			);
			const row = decoded[0];
			if (row === undefined) return yield* SandboxNotFound.make({ sandboxId });
			return sandboxFromRow(row);
		});

		return {
			put: Effect.fn("SandboxStore.put")(function* (sandbox) {
				return yield* sql
					.withTransaction(
						Effect.gen(function* () {
							const existing = yield* get(sandbox.id).pipe(
								Effect.catchTag("SandboxNotFound", () => Effect.succeed(undefined)),
							);
							if (existing !== undefined) {
								if (sameSandbox(existing, sandbox)) return existing;
								if (!sameImmutableIdentity(existing, sandbox)) {
									return yield* SandboxConflict.make({
										detail: `Sandbox ${sandbox.id} immutable identity cannot change`,
									});
								}
								if (sandbox.desiredRevision <= existing.desiredRevision) {
									return yield* SandboxConflict.make({
										detail: `Sandbox ${sandbox.id} desired revision must advance beyond ${existing.desiredRevision}`,
									});
								}
							}
							if (existing === undefined) {
								yield* sql`
									INSERT INTO sandboxes (
										sandbox_id, work_order_id, host_id, template_revision_id,
										desired_state, desired_revision, observed_lifecycle,
										current_attempt_id, current_epoch_id, guest_boot_id
									) VALUES (
										${sandbox.id}, ${sandbox.workOrderId}, ${sandbox.hostId},
										${sandbox.templateRevisionId}, ${sandbox.desiredState},
										${sandbox.desiredRevision}, ${sandbox.observedLifecycle},
										${sandbox.currentAttemptId ?? null}, ${sandbox.currentEpochId ?? null},
										${sandbox.guestBootId ?? null}
									)
								`.pipe(Effect.mapError(storageError("create Sandbox")));
							} else {
								yield* sql`
									UPDATE sandboxes
									SET desired_state = ${sandbox.desiredState},
										desired_revision = ${sandbox.desiredRevision},
										observed_lifecycle = ${sandbox.observedLifecycle},
										current_attempt_id = ${sandbox.currentAttemptId ?? null},
										current_epoch_id = ${sandbox.currentEpochId ?? null},
										guest_boot_id = ${sandbox.guestBootId ?? null}
									WHERE sandbox_id = ${sandbox.id}
								`.pipe(Effect.mapError(storageError("update Sandbox")));
							}
							yield* bumpDesiredRevision(sandbox.hostId);
							return yield* get(sandbox.id).pipe(
								Effect.catchTag("SandboxNotFound", (cause) =>
									Effect.fail(storageError("read saved Sandbox")(cause)),
								),
							);
						}),
					)
					.pipe(
						Effect.catchTag("SqlError", (cause) =>
							Effect.fail(storageError("save Sandbox transaction")(cause)),
						),
					);
			}),

			get,

			discard: Effect.fn("SandboxStore.discard")(function* (sandboxId) {
				return yield* sql
					.withTransaction(
						Effect.gen(function* () {
							const existing = yield* get(sandboxId);
							if (existing.desiredState === "destroyed") return existing;
							yield* sql`
								UPDATE sandboxes
								SET desired_state = 'destroyed',
									desired_revision = ${existing.desiredRevision + 1},
									observed_lifecycle = 'destroying'
								WHERE sandbox_id = ${sandboxId}
							`.pipe(Effect.mapError(storageError("discard Sandbox")));
							yield* bumpDesiredRevision(existing.hostId);
							return yield* get(sandboxId).pipe(
								Effect.catchTag("SandboxNotFound", (cause) =>
									Effect.fail(storageError("read discarded Sandbox")(cause)),
								),
							);
						}),
					)
					.pipe(
						Effect.catchTag("SqlError", (cause) =>
							Effect.fail(storageError("discard Sandbox transaction")(cause)),
						),
					);
			}),

			desiredForHost: Effect.fn("SandboxStore.desiredForHost")(function* (hostId) {
				const revisionRows = yield* sql<typeof HostDesiredRevisionRow.Type>`
					SELECT revision FROM host_desired_revisions WHERE host_id = ${hostId}
				`.pipe(Effect.mapError(storageError("read Host desired-state revision")));
				const revisions = yield* decodeRevisionRows(revisionRows).pipe(
					Effect.mapError(storageError("decode Host desired-state revision")),
				);
				const rows = yield* sql<typeof SandboxRow.Type>`
					SELECT sandbox_id, work_order_id, host_id, template_revision_id,
						desired_state, desired_revision, observed_lifecycle,
						current_attempt_id, current_epoch_id, guest_boot_id
					FROM sandboxes
					WHERE host_id = ${hostId}
					ORDER BY sandbox_id
				`.pipe(Effect.mapError(storageError("read Host Sandbox desired state")));
				const decoded = yield* decodeRows(rows).pipe(
					Effect.mapError(storageError("decode Host Sandbox desired state")),
				);
				return {
					revision: revisions[0]?.revision ?? 0,
					sandboxes: decoded.map(sandboxFromRow),
				};
			}),
		};
	}),
);
