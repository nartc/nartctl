import {
	BaseImageBuildId,
	BaseImageId,
	BootId,
	EnvironmentRevisionId,
	HostId,
	NonEmptyString,
	NonNegativeInteger,
	Platform,
	PositiveInteger,
	SandboxId,
	Sha256Digest,
	TemplateRevisionId,
	Timestamp,
} from "@nartctl/domain";
import {
	type ObservedSandboxExercise,
	SandboxCommandObservation,
	SandboxExerciseIntent,
} from "@nartctl/protocol";
import { Context, Effect, Layer, Schema } from "effect";
import * as SqlClient from "effect/unstable/sql/SqlClient";

import type { BaseImageBuild } from "./base-images.js";
import type { HostEnrollment } from "./enrollment.js";

const ExerciseStatus = Schema.Literals(["pending", "succeeded", "failed"]);
const MaximumExerciseDetail = NonEmptyString.pipe(Schema.check(Schema.isMaxLength(4096)));

export class StartSandboxExerciseInput extends Schema.Class<StartSandboxExerciseInput>(
	"StartSandboxExerciseInput",
)({
	baseImageBuildId: BaseImageBuildId,
}) {}

export class SandboxExercise extends Schema.Class<SandboxExercise>("SandboxExercise")({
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
	status: ExerciseStatus,
	firstGuestBootId: Schema.optionalKey(BootId),
	coldGuestBootId: Schema.optionalKey(BootId),
	firstCommand: Schema.optionalKey(SandboxCommandObservation),
	coldCommand: Schema.optionalKey(SandboxCommandObservation),
	detail: MaximumExerciseDetail,
	createdAt: Timestamp,
	updatedAt: Timestamp,
}) {}

export class SandboxExerciseNotFound extends Schema.TaggedErrorClass<SandboxExerciseNotFound>()(
	"SandboxExerciseNotFound",
	{ exerciseId: SandboxId },
) {}

export class SandboxExerciseRejected extends Schema.TaggedErrorClass<SandboxExerciseRejected>()(
	"SandboxExerciseRejected",
	{ detail: NonEmptyString },
) {}

export class SandboxExerciseStorageError extends Schema.TaggedErrorClass<SandboxExerciseStorageError>()(
	"SandboxExerciseStorageError",
	{ operation: NonEmptyString, cause: Schema.Defect() },
) {}

const SandboxExerciseRow = Schema.Struct({
	sequence: PositiveInteger,
	exercise_id: SandboxId,
	base_image_build_id: BaseImageBuildId,
	host_id: HostId,
	base_image_id: BaseImageId,
	disk_digest: Sha256Digest,
	platform: Platform,
	prepared_image_revision: EnvironmentRevisionId,
	configured_template_revision_id: TemplateRevisionId,
	guest_version: NonEmptyString,
	vcpus: PositiveInteger,
	memory_mib: PositiveInteger,
	disk_gib: PositiveInteger,
	status: ExerciseStatus,
	first_guest_boot_id: Schema.NullOr(BootId),
	cold_guest_boot_id: Schema.NullOr(BootId),
	first_command_json: Schema.NullOr(NonEmptyString),
	cold_command_json: Schema.NullOr(NonEmptyString),
	detail: MaximumExerciseDetail,
	created_at: Timestamp,
	updated_at: Timestamp,
});

const HostDesiredRevisionRow = Schema.Struct({ revision: NonNegativeInteger });
const decodeRows = Schema.decodeUnknownEffect(Schema.Array(SandboxExerciseRow));
const decodeRevisionRows = Schema.decodeUnknownEffect(Schema.Array(HostDesiredRevisionRow));

const storageError = (operation: string) => (cause: unknown) =>
	SandboxExerciseStorageError.make({ operation, cause });

const parseCommand = Effect.fn("SandboxExerciseStore.parseCommand")(function* (
	encoded: string | null,
) {
	if (encoded === null) return undefined;
	const parsed: unknown = yield* Effect.try({
		try: (): unknown => JSON.parse(encoded),
		catch: storageError("parse Sandbox command observation"),
	});
	return yield* Schema.decodeUnknownEffect(SandboxCommandObservation)(parsed, {
		onExcessProperty: "error",
	}).pipe(Effect.mapError(storageError("decode Sandbox command observation")));
});

const exerciseFromRow = Effect.fn("SandboxExerciseStore.exerciseFromRow")(function* (
	row: typeof SandboxExerciseRow.Type,
) {
	const firstCommand = yield* parseCommand(row.first_command_json);
	const coldCommand = yield* parseCommand(row.cold_command_json);
	return SandboxExercise.make({
		exerciseId: row.exercise_id,
		baseImageBuildId: row.base_image_build_id,
		hostId: row.host_id,
		baseImageId: row.base_image_id,
		diskDigest: row.disk_digest,
		platform: row.platform,
		preparedImageRevision: row.prepared_image_revision,
		configuredTemplateRevisionId: row.configured_template_revision_id,
		guestVersion: row.guest_version,
		resources: { vcpus: row.vcpus, memoryMiB: row.memory_mib, diskGiB: row.disk_gib },
		status: row.status,
		...(row.first_guest_boot_id === null ? {} : { firstGuestBootId: row.first_guest_boot_id }),
		...(row.cold_guest_boot_id === null ? {} : { coldGuestBootId: row.cold_guest_boot_id }),
		...(firstCommand === undefined ? {} : { firstCommand }),
		...(coldCommand === undefined ? {} : { coldCommand }),
		detail: row.detail,
		createdAt: row.created_at,
		updatedAt: row.updated_at,
	});
});

const selectColumns = `
	sequence, exercise_id, base_image_build_id, host_id, base_image_id, disk_digest,
	platform, prepared_image_revision, configured_template_revision_id, guest_version,
	vcpus, memory_mib, disk_gib, status, first_guest_boot_id, cold_guest_boot_id,
	first_command_json, cold_command_json, detail, created_at, updated_at
`;

export class SandboxExerciseStore extends Context.Service<
	SandboxExerciseStore,
	{
		readonly start: (
			build: BaseImageBuild,
			host: HostEnrollment,
			exerciseId: typeof SandboxId.Type,
			templateRevisionId: typeof TemplateRevisionId.Type,
			now: typeof Timestamp.Type,
		) => Effect.Effect<SandboxExercise, SandboxExerciseRejected | SandboxExerciseStorageError>;
		readonly get: (
			exerciseId: typeof SandboxId.Type,
		) => Effect.Effect<SandboxExercise, SandboxExerciseNotFound | SandboxExerciseStorageError>;
		readonly desiredForHost: (
			hostId: typeof HostId.Type,
		) => Effect.Effect<
			{ readonly revision: number; readonly exercises: ReadonlyArray<SandboxExerciseIntent> },
			SandboxExerciseStorageError
		>;
		readonly observe: (
			hostId: typeof HostId.Type,
			exercises: ReadonlyArray<ObservedSandboxExercise>,
			now: typeof Timestamp.Type,
		) => Effect.Effect<void, SandboxExerciseRejected | SandboxExerciseStorageError>;
	}
>()("@nartctl/controller/SandboxExerciseStore") {}

export const SandboxExerciseStoreLive = Layer.effect(
	SandboxExerciseStore,
	Effect.gen(function* () {
		const sql = yield* SqlClient.SqlClient;
		const bumpDesiredRevision = Effect.fn("SandboxExerciseStore.bumpDesiredRevision")(
			function* (hostId: typeof HostId.Type) {
				yield* sql`
					INSERT INTO host_desired_revisions (host_id, revision)
					VALUES (${hostId}, 1)
					ON CONFLICT(host_id) DO UPDATE SET revision = revision + 1
				`.pipe(Effect.mapError(storageError("advance Host desired-state revision")));
			},
		);

		const get = Effect.fn("SandboxExerciseStore.get")(function* (
			exerciseId: typeof SandboxId.Type,
		) {
			const rows = yield* sql
				.unsafe<typeof SandboxExerciseRow.Type>(
					`SELECT ${selectColumns} FROM sandbox_exercises WHERE exercise_id = ?`,
					[exerciseId],
				)
				.pipe(Effect.mapError(storageError("find Sandbox exercise")));
			const decoded = yield* decodeRows(rows).pipe(
				Effect.mapError(storageError("decode Sandbox exercise")),
			);
			const row = decoded[0];
			if (row === undefined) return yield* SandboxExerciseNotFound.make({ exerciseId });
			return yield* exerciseFromRow(row);
		});

		return {
			start: Effect.fn("SandboxExerciseStore.start")(
				function* (build, host, exerciseId, templateRevisionId, now) {
					if (host.enrollmentState !== "enrolled" || host.hostId !== build.hostId) {
						return yield* SandboxExerciseRejected.make({
							detail: "Base image Host is not currently enrolled",
						});
					}
					if (
						build.status !== "succeeded" ||
						build.baseImageId === undefined ||
						build.diskDigest === undefined
					) {
						return yield* SandboxExerciseRejected.make({
							detail: "Sandbox exercise requires a successful base-image build",
						});
					}
					if (build.platform !== "linux-amd64-firecracker-v1") {
						return yield* SandboxExerciseRejected.make({
							detail: "Phase 1 Sandbox exercise requires the Firecracker platform",
						});
					}
					const baseImageId = yield* Schema.decodeUnknownEffect(BaseImageId)(
						build.baseImageId,
					).pipe(
						Effect.mapError(() =>
							SandboxExerciseRejected.make({ detail: "Base-image ID is invalid" }),
						),
					);
					yield* sql
						.withTransaction(
							Effect.gen(function* () {
								yield* sql`
								INSERT INTO sandbox_exercises (
									exercise_id, base_image_build_id, host_id, base_image_id, disk_digest,
									platform, prepared_image_revision, configured_template_revision_id,
									guest_version, vcpus, memory_mib, disk_gib, status, detail, created_at,
									updated_at
								) VALUES (
									${exerciseId}, ${build.buildId}, ${build.hostId}, ${baseImageId},
									${build.diskDigest}, ${build.platform}, ${build.environmentRevisionId},
									${templateRevisionId}, ${build.guestVersion}, ${build.resources.vcpus},
									${build.resources.memoryMiB}, ${build.resources.diskGiB}, 'pending',
									'Sandbox exercise requested', ${now}, ${now}
								)
							`.pipe(Effect.mapError(storageError("create Sandbox exercise")));
								yield* bumpDesiredRevision(build.hostId);
							}),
						)
						.pipe(
							Effect.catchTag("SqlError", (cause) =>
								Effect.fail(
									storageError("create Sandbox exercise transaction")(cause),
								),
							),
						);
					return yield* get(exerciseId).pipe(
						Effect.catchTag("SandboxExerciseNotFound", (cause) =>
							Effect.fail(storageError("read newly created Sandbox exercise")(cause)),
						),
					);
				},
			),

			get,

			desiredForHost: Effect.fn("SandboxExerciseStore.desiredForHost")(function* (hostId) {
				const revisionRows = yield* sql<typeof HostDesiredRevisionRow.Type>`
					SELECT revision FROM host_desired_revisions WHERE host_id = ${hostId}
				`.pipe(Effect.mapError(storageError("read Host desired-state revision")));
				const revisions = yield* decodeRevisionRows(revisionRows).pipe(
					Effect.mapError(storageError("decode Host desired-state revision")),
				);
				const rows = yield* sql
					.unsafe<typeof SandboxExerciseRow.Type>(
						`SELECT ${selectColumns} FROM sandbox_exercises WHERE host_id = ? AND status = 'pending' ORDER BY sequence`,
						[hostId],
					)
					.pipe(
						Effect.mapError(storageError("read Host Sandbox exercise desired state")),
					);
				const decoded = yield* decodeRows(rows).pipe(
					Effect.mapError(storageError("decode Host Sandbox exercise desired state")),
				);
				return {
					revision: revisions[0]?.revision ?? 0,
					exercises: decoded.map((row) =>
						SandboxExerciseIntent.make({
							exerciseId: row.exercise_id,
							baseImageId: row.base_image_id,
							diskDigest: row.disk_digest,
							platform: row.platform,
							preparedImageRevision: row.prepared_image_revision,
							configuredTemplateRevisionId: row.configured_template_revision_id,
							guestVersion: row.guest_version,
							resources: {
								vcpus: row.vcpus,
								memoryMiB: row.memory_mib,
								diskGiB: row.disk_gib,
							},
						}),
					),
				};
			}),

			observe: Effect.fn("SandboxExerciseStore.observe")(function* (hostId, exercises, now) {
				if (exercises.length === 0) return;
				return yield* sql
					.withTransaction(
						Effect.gen(function* () {
							let changed = false;
							for (const observation of exercises) {
								const exercise = yield* get(observation.exerciseId).pipe(
									Effect.catchTag("SandboxExerciseNotFound", () =>
										SandboxExerciseRejected.make({
											detail: `Host observed unknown Sandbox exercise ${observation.exerciseId}`,
										}),
									),
								);
								if (exercise.hostId !== hostId) {
									return yield* SandboxExerciseRejected.make({
										detail: `Host observation does not match Sandbox exercise ${observation.exerciseId}`,
									});
								}
								if (exercise.status !== "pending") {
									const sameResult =
										exercise.status === observation.status &&
										exercise.firstGuestBootId ===
											observation.firstGuestBootId &&
										exercise.coldGuestBootId === observation.coldGuestBootId &&
										JSON.stringify(exercise.firstCommand) ===
											JSON.stringify(observation.firstCommand) &&
										JSON.stringify(exercise.coldCommand) ===
											JSON.stringify(observation.coldCommand) &&
										exercise.detail === observation.detail;
									if (!sameResult) {
										return yield* SandboxExerciseRejected.make({
											detail: `Host changed completed Sandbox exercise ${observation.exerciseId}`,
										});
									}
									continue;
								}
								yield* sql`
									UPDATE sandbox_exercises
									SET status = ${observation.status},
										first_guest_boot_id = ${observation.firstGuestBootId ?? null},
										cold_guest_boot_id = ${observation.coldGuestBootId ?? null},
										first_command_json = ${observation.firstCommand === undefined ? null : JSON.stringify(observation.firstCommand)},
										cold_command_json = ${observation.coldCommand === undefined ? null : JSON.stringify(observation.coldCommand)},
										detail = ${observation.detail}, updated_at = ${now}
									WHERE exercise_id = ${observation.exerciseId}
								`.pipe(
									Effect.mapError(
										storageError("record Sandbox exercise observation"),
									),
								);
								changed = true;
							}
							if (changed) yield* bumpDesiredRevision(hostId);
						}),
					)
					.pipe(
						Effect.catchTag("SqlError", (cause) =>
							Effect.fail(
								storageError("record Sandbox exercise observations transaction")(
									cause,
								),
							),
						),
					);
			}),
		};
	}),
);
