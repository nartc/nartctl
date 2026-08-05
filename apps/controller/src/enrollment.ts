import { HostId, NonEmptyString, Platform, Timestamp } from "@nartctl/domain";
import { Context, Effect, Layer, Schema } from "effect";
import * as SqlClient from "effect/unstable/sql/SqlClient";

export const EnrollmentState = Schema.Literals(["enrolled", "cordoned", "revoked"]);
export type EnrollmentState = typeof EnrollmentState.Type;

export class HostEnrollment extends Schema.Class<HostEnrollment>("HostEnrollment")({
	hostId: HostId,
	name: NonEmptyString,
	tailscaleNodeId: NonEmptyString,
	platform: Platform,
	enrollmentState: EnrollmentState,
	createdAt: Timestamp,
	updatedAt: Timestamp,
}) {}

export class EnrollHostInput extends Schema.Class<EnrollHostInput>("EnrollHostInput")({
	hostId: HostId,
	name: NonEmptyString,
	tailscaleNodeId: NonEmptyString,
	platform: Platform,
}) {}

export class UnenrollHostInput extends Schema.Class<UnenrollHostInput>("UnenrollHostInput")({
	name: NonEmptyString,
}) {}

export class AuthenticatedTailnetPeer extends Schema.Class<AuthenticatedTailnetPeer>(
	"AuthenticatedTailnetPeer",
)({
	stableNodeId: NonEmptyString,
	address: NonEmptyString,
}) {}

export class HostEnrollmentNotFound extends Schema.TaggedErrorClass<HostEnrollmentNotFound>()(
	"HostEnrollmentNotFound",
	{ hostId: HostId },
) {}

export class HostEnrollmentNameNotFound extends Schema.TaggedErrorClass<HostEnrollmentNameNotFound>()(
	"HostEnrollmentNameNotFound",
	{ name: NonEmptyString },
) {}

export class HostEnrollmentConflict extends Schema.TaggedErrorClass<HostEnrollmentConflict>()(
	"HostEnrollmentConflict",
	{
		field: Schema.Literals(["host-id", "name", "tailscale-node-id"]),
		detail: NonEmptyString,
	},
) {}

export class HostEnrollmentStorageError extends Schema.TaggedErrorClass<HostEnrollmentStorageError>()(
	"HostEnrollmentStorageError",
	{
		operation: NonEmptyString,
		cause: Schema.Defect(),
	},
) {}

export class HostSessionRejected extends Schema.TaggedErrorClass<HostSessionRejected>()(
	"HostSessionRejected",
	{
		hostId: HostId,
		reason: Schema.Literals([
			"revoked",
			"wrong-tailnet-node",
			"claimed-tailnet-node-mismatch",
			"platform-mismatch",
		]),
		detail: NonEmptyString,
	},
) {}

const HostEnrollmentRow = Schema.Struct({
	host_id: HostId,
	name: NonEmptyString,
	tailscale_node_id: NonEmptyString,
	platform: Platform,
	enrollment_state: EnrollmentState,
	created_at: Timestamp,
	updated_at: Timestamp,
});

const decodeRows = Schema.decodeUnknownEffect(Schema.Array(HostEnrollmentRow));

const storageError = (operation: string) => (cause: unknown) =>
	HostEnrollmentStorageError.make({ operation, cause });

const fromRow = (row: typeof HostEnrollmentRow.Type): HostEnrollment =>
	HostEnrollment.make({
		hostId: row.host_id,
		name: row.name,
		tailscaleNodeId: row.tailscale_node_id,
		platform: row.platform,
		enrollmentState: row.enrollment_state,
		createdAt: row.created_at,
		updatedAt: row.updated_at,
	});

const sameBinding = (existing: HostEnrollment, input: EnrollHostInput): boolean =>
	existing.hostId === input.hostId &&
	existing.name === input.name &&
	existing.tailscaleNodeId === input.tailscaleNodeId &&
	existing.platform === input.platform;

export class HostEnrollmentStore extends Context.Service<
	HostEnrollmentStore,
	{
		readonly enroll: (
			input: EnrollHostInput,
			now: typeof Timestamp.Type,
		) => Effect.Effect<
			HostEnrollment,
			HostEnrollmentConflict | HostEnrollmentNotFound | HostEnrollmentStorageError
		>;
		readonly get: (
			hostId: typeof HostId.Type,
		) => Effect.Effect<HostEnrollment, HostEnrollmentNotFound | HostEnrollmentStorageError>;
		readonly getByName: (
			name: typeof NonEmptyString.Type,
		) => Effect.Effect<HostEnrollment, HostEnrollmentNameNotFound | HostEnrollmentStorageError>;
		readonly cordon: (
			hostId: typeof HostId.Type,
			now: typeof Timestamp.Type,
		) => Effect.Effect<HostEnrollment, HostEnrollmentNotFound | HostEnrollmentStorageError>;
		readonly unenroll: (
			name: typeof NonEmptyString.Type,
			now: typeof Timestamp.Type,
		) => Effect.Effect<HostEnrollment, HostEnrollmentNameNotFound | HostEnrollmentStorageError>;
		readonly authorizeSession: (input: {
			readonly hostId: typeof HostId.Type;
			readonly claimedTailscaleNodeId: string;
			readonly platform: typeof Platform.Type;
			readonly peer: AuthenticatedTailnetPeer;
		}) => Effect.Effect<
			HostEnrollment,
			HostEnrollmentNotFound | HostEnrollmentStorageError | HostSessionRejected
		>;
	}
>()("@nartctl/controller/HostEnrollmentStore") {}

export const HostEnrollmentStoreLive = Layer.effect(
	HostEnrollmentStore,
	Effect.gen(function* () {
		const sql = yield* SqlClient.SqlClient;

		const findByHostId = Effect.fn("HostEnrollmentStore.findByHostId")(function* (
			hostId: typeof HostId.Type,
		) {
			const rows = yield* sql<typeof HostEnrollmentRow.Type>`
				SELECT host_id, name, tailscale_node_id, platform, enrollment_state, created_at, updated_at
				FROM host_enrollments
				WHERE host_id = ${hostId}
			`.pipe(Effect.mapError(storageError("find Host enrollment")));
			const decoded = yield* decodeRows(rows).pipe(
				Effect.mapError(storageError("decode Host enrollment")),
			);
			const row = decoded[0];
			if (row === undefined) {
				return yield* HostEnrollmentNotFound.make({ hostId });
			}
			return fromRow(row);
		});

		const findConflict = Effect.fn("HostEnrollmentStore.findConflict")(function* (
			input: EnrollHostInput,
		) {
			const rows = yield* sql<typeof HostEnrollmentRow.Type>`
				SELECT host_id, name, tailscale_node_id, platform, enrollment_state, created_at, updated_at
				FROM host_enrollments
				WHERE host_id = ${input.hostId}
					OR name = ${input.name}
					OR tailscale_node_id = ${input.tailscaleNodeId}
			`.pipe(Effect.mapError(storageError("find Host enrollment conflicts")));
			return yield* decodeRows(rows).pipe(
				Effect.mapError(storageError("decode Host enrollment conflicts")),
			);
		});

		const findByName = Effect.fn("HostEnrollmentStore.findByName")(function* (
			name: typeof NonEmptyString.Type,
		) {
			const rows = yield* sql<typeof HostEnrollmentRow.Type>`
				SELECT host_id, name, tailscale_node_id, platform, enrollment_state, created_at, updated_at
				FROM host_enrollments
				WHERE name = ${name}
			`.pipe(Effect.mapError(storageError("find Host enrollment by name")));
			const decoded = yield* decodeRows(rows).pipe(
				Effect.mapError(storageError("decode Host enrollment by name")),
			);
			const row = decoded[0];
			if (row === undefined) {
				return yield* HostEnrollmentNameNotFound.make({ name });
			}
			return fromRow(row);
		});

		const updateState = Effect.fn("HostEnrollmentStore.updateState")(function* (
			hostId: typeof HostId.Type,
			enrollmentState: EnrollmentState,
			now: typeof Timestamp.Type,
		) {
			yield* findByHostId(hostId);
			yield* sql`
				UPDATE host_enrollments
				SET enrollment_state = ${enrollmentState}, updated_at = ${now}
				WHERE host_id = ${hostId}
			`.pipe(Effect.mapError(storageError("update Host enrollment state")));
			return yield* findByHostId(hostId);
		});

		return {
			enroll: Effect.fn("HostEnrollmentStore.enroll")(function* (
				input: EnrollHostInput,
				now: typeof Timestamp.Type,
			) {
				const conflicts = yield* findConflict(input);
				for (const row of conflicts) {
					const existing = fromRow(row);
					if (sameBinding(existing, input)) {
						if (existing.enrollmentState === "revoked") {
							yield* sql`
								UPDATE host_enrollments
								SET enrollment_state = 'enrolled', updated_at = ${now}
								WHERE host_id = ${input.hostId}
							`.pipe(Effect.mapError(storageError("restore Host enrollment")));
							return yield* findByHostId(input.hostId);
						}
						return existing;
					}
					if (existing.hostId === input.hostId) {
						return yield* HostEnrollmentConflict.make({
							field: "host-id",
							detail: `Host ID ${input.hostId} is already bound to another identity`,
						});
					}
					if (existing.name === input.name) {
						return yield* HostEnrollmentConflict.make({
							field: "name",
							detail: `Host name ${input.name} is already enrolled`,
						});
					}
					return yield* HostEnrollmentConflict.make({
						field: "tailscale-node-id",
						detail: `Tailscale node ${input.tailscaleNodeId} is already enrolled`,
					});
				}

				yield* sql`
					INSERT INTO host_enrollments (
						host_id, name, tailscale_node_id, platform, enrollment_state, created_at, updated_at
					) VALUES (
						${input.hostId}, ${input.name}, ${input.tailscaleNodeId}, ${input.platform},
						'enrolled', ${now}, ${now}
					)
				`.pipe(Effect.mapError(storageError("create Host enrollment")));
				return yield* findByHostId(input.hostId);
			}),
			get: findByHostId,
			getByName: findByName,
			cordon: (hostId, now) => updateState(hostId, "cordoned", now),
			unenroll: Effect.fn("HostEnrollmentStore.unenroll")(function* (name, now) {
				return yield* sql
					.withTransaction(
						Effect.gen(function* () {
							const enrollment = yield* findByName(name);
							yield* sql`
								UPDATE host_enrollments
								SET enrollment_state = 'revoked', updated_at = ${now}
								WHERE host_id = ${enrollment.hostId}
							`.pipe(Effect.mapError(storageError("revoke Host enrollment")));
							return yield* findByName(name);
						}),
					)
					.pipe(
						Effect.catchTag("SqlError", (cause) =>
							Effect.fail(storageError("revoke Host enrollment transaction")(cause)),
						),
					);
			}),
			authorizeSession: Effect.fn("HostEnrollmentStore.authorizeSession")(function* (input) {
				const enrollment = yield* findByHostId(input.hostId);
				if (enrollment.enrollmentState === "revoked") {
					return yield* HostSessionRejected.make({
						hostId: input.hostId,
						reason: "revoked",
						detail: `Host ${enrollment.name} is not enrolled`,
					});
				}
				if (input.peer.stableNodeId !== enrollment.tailscaleNodeId) {
					return yield* HostSessionRejected.make({
						hostId: input.hostId,
						reason: "wrong-tailnet-node",
						detail: `Authenticated Tailscale node ${input.peer.stableNodeId} does not match enrollment`,
					});
				}
				if (input.claimedTailscaleNodeId !== input.peer.stableNodeId) {
					return yield* HostSessionRejected.make({
						hostId: input.hostId,
						reason: "claimed-tailnet-node-mismatch",
						detail: "HostHello Tailscale node does not match the authenticated peer",
					});
				}
				if (input.platform !== enrollment.platform) {
					return yield* HostSessionRejected.make({
						hostId: input.hostId,
						reason: "platform-mismatch",
						detail: `Host platform ${input.platform} does not match enrollment ${enrollment.platform}`,
					});
				}
				return enrollment;
			}),
		};
	}),
);
