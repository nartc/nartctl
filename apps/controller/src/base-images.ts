import {
	BaseImageBuildId,
	EnvironmentId,
	EnvironmentRevision,
	EnvironmentRevisionId,
	EnvironmentVariant,
	HostId,
	NonEmptyString,
	NonNegativeInteger,
	Platform,
	PositiveInteger,
	Sha256Digest,
	Timestamp,
} from "@nartctl/domain";
import { BaseImageBuildIntent, type ObservedBaseImage } from "@nartctl/protocol";
import { Context, Effect, Layer, Schema } from "effect";
import * as SqlClient from "effect/unstable/sql/SqlClient";

import type { HostEnrollment } from "./enrollment.js";

const BuildStatus = Schema.Literals(["pending", "succeeded", "failed"]);
const Architecture = Schema.Literals(["amd64", "arm64"]);
const MaximumBuildDetail = NonEmptyString.pipe(Schema.check(Schema.isMaxLength(4096)));

export class RegisterEnvironmentRevisionInput extends Schema.Class<RegisterEnvironmentRevisionInput>(
	"RegisterEnvironmentRevisionInput",
)({
	environmentId: EnvironmentId,
	revisionId: EnvironmentRevisionId,
	revision: PositiveInteger,
	name: NonEmptyString,
	variants: Schema.Array(EnvironmentVariant),
}) {}

export class StartBaseImageBuildInput extends Schema.Class<StartBaseImageBuildInput>(
	"StartBaseImageBuildInput",
)({
	environmentRevisionId: EnvironmentRevisionId,
	hostName: NonEmptyString,
	diskGiB: PositiveInteger,
	vcpus: PositiveInteger,
	memoryMiB: PositiveInteger,
}) {}

export class BaseImageBuild extends Schema.Class<BaseImageBuild>("BaseImageBuild")({
	buildId: BaseImageBuildId,
	environmentRevisionId: EnvironmentRevisionId,
	hostId: HostId,
	platform: Platform,
	sourceImage: NonEmptyString,
	architecture: Architecture,
	guestVersion: NonEmptyString,
	diskSizeBytes: PositiveInteger,
	resources: Schema.Struct({
		vcpus: PositiveInteger,
		memoryMiB: PositiveInteger,
		diskGiB: PositiveInteger,
	}),
	status: BuildStatus,
	baseImageId: Schema.optionalKey(NonEmptyString),
	diskDigest: Schema.optionalKey(Sha256Digest),
	cached: Schema.Boolean,
	detail: MaximumBuildDetail,
	createdAt: Timestamp,
	updatedAt: Timestamp,
}) {}

export class EnvironmentRevisionConflict extends Schema.TaggedErrorClass<EnvironmentRevisionConflict>()(
	"EnvironmentRevisionConflict",
	{
		detail: NonEmptyString,
	},
) {}

export class EnvironmentRevisionNotFound extends Schema.TaggedErrorClass<EnvironmentRevisionNotFound>()(
	"EnvironmentRevisionNotFound",
	{
		revisionId: EnvironmentRevisionId,
	},
) {}

export class BaseImageBuildNotFound extends Schema.TaggedErrorClass<BaseImageBuildNotFound>()(
	"BaseImageBuildNotFound",
	{
		buildId: BaseImageBuildId,
	},
) {}

export class BaseImageBuildRejected extends Schema.TaggedErrorClass<BaseImageBuildRejected>()(
	"BaseImageBuildRejected",
	{
		detail: NonEmptyString,
	},
) {}

export class BaseImageStorageError extends Schema.TaggedErrorClass<BaseImageStorageError>()(
	"BaseImageStorageError",
	{
		operation: NonEmptyString,
		cause: Schema.Defect(),
	},
) {}

const EnvironmentRevisionRow = Schema.Struct({
	revision_id: EnvironmentRevisionId,
	environment_id: EnvironmentId,
	revision: PositiveInteger,
	name: NonEmptyString,
	created_at: Timestamp,
	variants_json: NonEmptyString,
});

const BaseImageBuildRow = Schema.Struct({
	sequence: PositiveInteger,
	build_id: BaseImageBuildId,
	environment_revision_id: EnvironmentRevisionId,
	host_id: HostId,
	platform: Platform,
	source_image: NonEmptyString,
	architecture: Architecture,
	guest_version: NonEmptyString,
	disk_size_bytes: PositiveInteger,
	vcpus: PositiveInteger,
	memory_mib: PositiveInteger,
	disk_gib: PositiveInteger,
	status: BuildStatus,
	base_image_id: Schema.NullOr(NonEmptyString),
	disk_digest: Schema.NullOr(Sha256Digest),
	cached: Schema.BooleanFromBit,
	detail: MaximumBuildDetail,
	created_at: Timestamp,
	updated_at: Timestamp,
});

const HostDesiredRevisionRow = Schema.Struct({
	revision: NonNegativeInteger,
});

const decodeEnvironmentRows = Schema.decodeUnknownEffect(Schema.Array(EnvironmentRevisionRow));
const decodeBuildRows = Schema.decodeUnknownEffect(Schema.Array(BaseImageBuildRow));
const decodeDesiredRevisionRows = Schema.decodeUnknownEffect(Schema.Array(HostDesiredRevisionRow));
const decodeVariants = Schema.decodeUnknownEffect(Schema.Array(EnvironmentVariant));
const decodeBuildIntent = Schema.decodeUnknownEffect(BaseImageBuildIntent);

const storageError = (operation: string) => (cause: unknown) =>
	BaseImageStorageError.make({ operation, cause });

const parseVariants = Effect.fn("BaseImageStore.parseVariants")(function* (encoded: string) {
	const parsed: unknown = yield* Effect.try({
		try: (): unknown => JSON.parse(encoded),
		catch: storageError("parse Environment variants"),
	});
	return yield* decodeVariants(parsed).pipe(
		Effect.mapError(storageError("decode Environment variants")),
	);
});

const environmentFromRow = Effect.fn("BaseImageStore.environmentFromRow")(function* (
	row: typeof EnvironmentRevisionRow.Type,
) {
	const variants = yield* parseVariants(row.variants_json);
	return EnvironmentRevision.make({
		environmentId: row.environment_id,
		revisionId: row.revision_id,
		revision: row.revision,
		name: row.name,
		createdAt: row.created_at,
		variants,
	});
});

const buildFromRow = (row: typeof BaseImageBuildRow.Type): BaseImageBuild =>
	BaseImageBuild.make({
		buildId: row.build_id,
		environmentRevisionId: row.environment_revision_id,
		hostId: row.host_id,
		platform: row.platform,
		sourceImage: row.source_image,
		architecture: row.architecture,
		guestVersion: row.guest_version,
		diskSizeBytes: row.disk_size_bytes,
		resources: {
			vcpus: row.vcpus,
			memoryMiB: row.memory_mib,
			diskGiB: row.disk_gib,
		},
		status: row.status,
		...(row.base_image_id === null ? {} : { baseImageId: row.base_image_id }),
		...(row.disk_digest === null ? {} : { diskDigest: row.disk_digest }),
		cached: row.cached,
		detail: row.detail,
		createdAt: row.created_at,
		updatedAt: row.updated_at,
	});

const sameEnvironmentRevision = (
	existing: EnvironmentRevision,
	input: RegisterEnvironmentRevisionInput,
): boolean =>
	existing.environmentId === input.environmentId &&
	existing.revisionId === input.revisionId &&
	existing.revision === input.revision &&
	existing.name === input.name &&
	JSON.stringify(existing.variants) === JSON.stringify(input.variants);

export class BaseImageStore extends Context.Service<
	BaseImageStore,
	{
		readonly registerEnvironment: (
			input: RegisterEnvironmentRevisionInput,
			now: typeof Timestamp.Type,
		) => Effect.Effect<
			EnvironmentRevision,
			EnvironmentRevisionConflict | BaseImageStorageError
		>;
		readonly startBuild: (
			input: StartBaseImageBuildInput,
			host: HostEnrollment,
			buildId: typeof BaseImageBuildId.Type,
			now: typeof Timestamp.Type,
		) => Effect.Effect<
			BaseImageBuild,
			EnvironmentRevisionNotFound | BaseImageBuildRejected | BaseImageStorageError
		>;
		readonly getBuild: (
			buildId: typeof BaseImageBuildId.Type,
		) => Effect.Effect<BaseImageBuild, BaseImageBuildNotFound | BaseImageStorageError>;
		readonly desiredForHost: (
			hostId: typeof HostId.Type,
		) => Effect.Effect<
			{ readonly revision: number; readonly builds: ReadonlyArray<BaseImageBuildIntent> },
			BaseImageStorageError
		>;
		readonly observe: (
			hostId: typeof HostId.Type,
			images: ReadonlyArray<ObservedBaseImage>,
			now: typeof Timestamp.Type,
		) => Effect.Effect<void, BaseImageBuildRejected | BaseImageStorageError>;
	}
>()("@nartctl/controller/BaseImageStore") {}

export const BaseImageStoreLive = Layer.effect(
	BaseImageStore,
	Effect.gen(function* () {
		const sql = yield* SqlClient.SqlClient;
		const bumpDesiredRevision = Effect.fn("BaseImageStore.bumpDesiredRevision")(function* (
			hostId: typeof HostId.Type,
		) {
			yield* sql`
					INSERT INTO host_desired_revisions (host_id, revision)
					VALUES (${hostId}, 1)
					ON CONFLICT(host_id) DO UPDATE SET revision = revision + 1
				`.pipe(Effect.mapError(storageError("advance Host desired-state revision")));
		});

		const getEnvironment = Effect.fn("BaseImageStore.getEnvironment")(function* (
			revisionId: typeof EnvironmentRevisionId.Type,
		) {
			const rows = yield* sql<typeof EnvironmentRevisionRow.Type>`
				SELECT revision_id, environment_id, revision, name, created_at, variants_json
				FROM environment_revisions
				WHERE revision_id = ${revisionId}
			`.pipe(Effect.mapError(storageError("find Environment revision")));
			const decoded = yield* decodeEnvironmentRows(rows).pipe(
				Effect.mapError(storageError("decode Environment revision")),
			);
			const row = decoded[0];
			if (row === undefined) {
				return yield* EnvironmentRevisionNotFound.make({ revisionId });
			}
			return yield* environmentFromRow(row);
		});

		const getBuild = Effect.fn("BaseImageStore.getBuild")(function* (
			buildId: typeof BaseImageBuildId.Type,
		) {
			const rows = yield* sql<typeof BaseImageBuildRow.Type>`
				SELECT sequence, build_id, environment_revision_id, host_id, platform, source_image,
					architecture, guest_version, disk_size_bytes, vcpus, memory_mib, disk_gib,
					status, base_image_id, disk_digest, cached, detail, created_at, updated_at
				FROM base_image_builds
				WHERE build_id = ${buildId}
			`.pipe(Effect.mapError(storageError("find base-image build")));
			const decoded = yield* decodeBuildRows(rows).pipe(
				Effect.mapError(storageError("decode base-image build")),
			);
			const row = decoded[0];
			if (row === undefined) {
				return yield* BaseImageBuildNotFound.make({ buildId });
			}
			return buildFromRow(row);
		});

		return {
			registerEnvironment: Effect.fn("BaseImageStore.registerEnvironment")(
				function* (input, now) {
					const conflicts = yield* sql<typeof EnvironmentRevisionRow.Type>`
					SELECT revision_id, environment_id, revision, name, created_at, variants_json
					FROM environment_revisions
					WHERE revision_id = ${input.revisionId}
						OR (environment_id = ${input.environmentId} AND revision = ${input.revision})
				`.pipe(Effect.mapError(storageError("find Environment revision conflicts")));
					const decoded = yield* decodeEnvironmentRows(conflicts).pipe(
						Effect.mapError(storageError("decode Environment revision conflicts")),
					);
					for (const row of decoded) {
						const existing = yield* environmentFromRow(row);
						if (sameEnvironmentRevision(existing, input)) {
							return existing;
						}
						return yield* EnvironmentRevisionConflict.make({
							detail: "Environment revision identity is already bound to different immutable content",
						});
					}

					const variantsJson = JSON.stringify(input.variants);
					yield* sql`
					INSERT INTO environment_revisions (
						revision_id, environment_id, revision, name, created_at, variants_json
					) VALUES (
						${input.revisionId}, ${input.environmentId}, ${input.revision}, ${input.name},
						${now}, ${variantsJson}
					)
				`.pipe(Effect.mapError(storageError("register Environment revision")));
					return EnvironmentRevision.make({ ...input, createdAt: now });
				},
			),

			startBuild: Effect.fn("BaseImageStore.startBuild")(
				function* (input, host, buildId, now) {
					if (host.enrollmentState !== "enrolled") {
						return yield* BaseImageBuildRejected.make({
							detail: `Host ${host.name} is not enrolled`,
						});
					}
					const environment = yield* getEnvironment(input.environmentRevisionId);
					const variant = environment.variants.find(
						(candidate) => candidate.platform === host.platform,
					);
					if (variant === undefined) {
						return yield* BaseImageBuildRejected.make({
							detail: `Environment revision has no ${host.platform} variant`,
						});
					}
					const architecture =
						host.platform === "linux-amd64-firecracker-v1" ? "amd64" : "arm64";
					const diskSizeBytes = input.diskGiB * 1024 * 1024 * 1024;
					const intent = yield* decodeBuildIntent({
						buildId,
						environmentRevisionId: input.environmentRevisionId,
						sourceImage: `${variant.baseImageSource}@${variant.baseImageDigest}`,
						platform: host.platform,
						architecture,
						guestVersion: variant.guestVersion,
						diskSizeBytes,
						resources: {
							vcpus: input.vcpus,
							memoryMiB: input.memoryMiB,
							diskGiB: input.diskGiB,
						},
					}).pipe(
						Effect.mapError((error) =>
							BaseImageBuildRejected.make({
								detail: `Invalid base-image intent: ${error.message}`,
							}),
						),
					);
					yield* sql
						.withTransaction(
							Effect.gen(function* () {
								yield* sql`
								INSERT INTO base_image_builds (
									build_id, environment_revision_id, host_id, platform, source_image,
									architecture, guest_version, disk_size_bytes, vcpus, memory_mib, disk_gib,
									status, detail, created_at, updated_at
								) VALUES (
									${intent.buildId}, ${intent.environmentRevisionId}, ${host.hostId}, ${intent.platform},
									${intent.sourceImage}, ${intent.architecture}, ${intent.guestVersion},
									${intent.diskSizeBytes}, ${intent.resources.vcpus}, ${intent.resources.memoryMiB},
									${intent.resources.diskGiB}, 'pending', 'base-image build requested', ${now}, ${now}
								)
							`.pipe(Effect.mapError(storageError("create base-image build")));
								yield* bumpDesiredRevision(host.hostId);
							}),
						)
						.pipe(
							Effect.catchTag("SqlError", (cause) =>
								Effect.fail(
									storageError("create base-image build transaction")(cause),
								),
							),
						);
					return yield* getBuild(buildId).pipe(
						Effect.catchTag("BaseImageBuildNotFound", (cause) =>
							Effect.fail(storageError("read newly created base-image build")(cause)),
						),
					);
				},
			),

			getBuild,

			desiredForHost: Effect.fn("BaseImageStore.desiredForHost")(function* (hostId) {
				const revisionRows = yield* sql<typeof HostDesiredRevisionRow.Type>`
					SELECT revision
					FROM host_desired_revisions
					WHERE host_id = ${hostId}
				`.pipe(Effect.mapError(storageError("read Host desired-state revision")));
				const decodedRevisions = yield* decodeDesiredRevisionRows(revisionRows).pipe(
					Effect.mapError(storageError("decode Host desired-state revision")),
				);
				const rows = yield* sql<typeof BaseImageBuildRow.Type>`
					SELECT sequence, build_id, environment_revision_id, host_id, platform, source_image,
						architecture, guest_version, disk_size_bytes, vcpus, memory_mib, disk_gib,
						status, base_image_id, disk_digest, cached, detail, created_at, updated_at
					FROM base_image_builds
					WHERE host_id = ${hostId} AND status = 'pending'
					ORDER BY sequence
				`.pipe(Effect.mapError(storageError("read Host base-image desired state")));
				const decoded = yield* decodeBuildRows(rows).pipe(
					Effect.mapError(storageError("decode Host base-image desired state")),
				);
				return {
					revision: decodedRevisions[0]?.revision ?? 0,
					builds: decoded.map((row) =>
						BaseImageBuildIntent.make({
							buildId: row.build_id,
							environmentRevisionId: row.environment_revision_id,
							sourceImage: row.source_image,
							platform: row.platform,
							architecture: row.architecture,
							guestVersion: row.guest_version,
							diskSizeBytes: row.disk_size_bytes,
							resources: {
								vcpus: row.vcpus,
								memoryMiB: row.memory_mib,
								diskGiB: row.disk_gib,
							},
						}),
					),
				};
			}),

			observe: Effect.fn("BaseImageStore.observe")(function* (hostId, images, now) {
				if (images.length === 0) return;
				return yield* sql
					.withTransaction(
						Effect.gen(function* () {
							let changed = false;
							for (const image of images) {
								const build = yield* getBuild(image.buildId).pipe(
									Effect.catchTag("BaseImageBuildNotFound", () =>
										BaseImageBuildRejected.make({
											detail: `Host observed unknown base-image build ${image.buildId}`,
										}),
									),
								);
								if (
									build.hostId !== hostId ||
									build.environmentRevisionId !== image.environmentRevisionId
								) {
									return yield* BaseImageBuildRejected.make({
										detail: `Host observation does not match base-image build ${image.buildId}`,
									});
								}
								if (build.status !== "pending") {
									const sameResult =
										build.status === image.status &&
										build.baseImageId === image.baseImageId &&
										build.diskDigest === image.diskDigest &&
										build.cached === image.cached &&
										build.detail === image.detail;
									if (!sameResult) {
										return yield* BaseImageBuildRejected.make({
											detail: `Host changed completed base-image build ${image.buildId}`,
										});
									}
									continue;
								}
								yield* sql`
									UPDATE base_image_builds
									SET status = ${image.status},
										base_image_id = ${image.baseImageId ?? null},
										disk_digest = ${image.diskDigest ?? null},
										cached = ${image.cached ? 1 : 0},
										detail = ${image.detail},
										updated_at = ${now}
									WHERE build_id = ${image.buildId}
								`.pipe(
									Effect.mapError(storageError("record base-image observation")),
								);
								changed = true;
							}
							if (changed) {
								yield* bumpDesiredRevision(hostId);
							}
						}),
					)
					.pipe(
						Effect.catchTag("SqlError", (cause) =>
							Effect.fail(
								storageError("record base-image observations transaction")(cause),
							),
						),
					);
			}),
		};
	}),
);
