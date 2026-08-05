import { SqliteClient } from "@effect/sql-sqlite-node";
import { assert, layer } from "@effect/vitest";
import { BaseImageBuildId, Sha256Digest, Timestamp } from "@nartctl/domain";
import { ObservedBaseImage } from "@nartctl/protocol";
import { Effect, Layer, Schema } from "effect";

import {
	BaseImageStore,
	BaseImageStoreLive,
	RegisterEnvironmentRevisionInput,
	StartBaseImageBuildInput,
} from "../src/base-images.js";
import {
	EnrollHostInput,
	HostEnrollmentStore,
	HostEnrollmentStoreLive,
} from "../src/enrollment.js";
import { runControllerMigrations } from "../src/migrations.js";

const sqlLayer = SqliteClient.layer({ filename: ":memory:" });
const dataLayer = Layer.merge(
	sqlLayer,
	Layer.effectDiscard(runControllerMigrations).pipe(Layer.provide(sqlLayer)),
);
const testLayer = Layer.merge(
	HostEnrollmentStoreLive.pipe(Layer.provide(dataLayer)),
	BaseImageStoreLive.pipe(Layer.provide(dataLayer)),
);

const at = (value: string) => Schema.decodeUnknownSync(Timestamp)(value);

layer(testLayer)("base-image desired state", (it) => {
	it.effect("persists an immutable Environment and completes a replay-safe build", () =>
		Effect.gen(function* () {
			const enrollments = yield* HostEnrollmentStore;
			const host = yield* enrollments.enroll(
				Schema.decodeUnknownSync(EnrollHostInput)({
					hostId: "bcb79378-96ae-4ad0-a7b7-2801e234b6c4",
					name: "tower",
					tailscaleNodeId: "ntj8rNnjLK11CNTRL",
					platform: "linux-amd64-firecracker-v1",
				}),
				at("2026-08-05T16:00:00Z"),
			);
			const images = yield* BaseImageStore;
			const environmentInput = Schema.decodeUnknownSync(RegisterEnvironmentRevisionInput)({
				environmentId: "30303030-3030-4030-8030-303030303030",
				revisionId: "20202020-2020-4020-8020-202020202020",
				revision: 1,
				name: "debian-13-slim",
				variants: [
					{
						platform: "linux-amd64-firecracker-v1",
						baseImageSource: "docker.io/library/debian",
						baseImageDigest:
							"sha256:32ccbb2ff8fdcb839bbe9c03c33e4e962b51fe8859249f821638d674b0b88d66",
						guestVersion: "v0.3.1",
						preparation: [],
					},
				],
			});
			const environment = yield* images.registerEnvironment(
				environmentInput,
				at("2026-08-05T16:01:00Z"),
			);
			const replayed = yield* images.registerEnvironment(
				environmentInput,
				at("2026-08-05T16:02:00Z"),
			);
			assert.strictEqual(replayed.createdAt, environment.createdAt);
			const conflict = yield* images
				.registerEnvironment(
					RegisterEnvironmentRevisionInput.make({
						...environmentInput,
						name: "changed-name",
					}),
					at("2026-08-05T16:02:30Z"),
				)
				.pipe(Effect.flip);
			assert.strictEqual(conflict._tag, "EnvironmentRevisionConflict");

			const buildId = Schema.decodeUnknownSync(BaseImageBuildId)(
				"10101010-1010-4010-8010-101010101010",
			);
			const build = yield* images.startBuild(
				Schema.decodeUnknownSync(StartBaseImageBuildInput)({
					environmentRevisionId: environment.revisionId,
					hostName: host.name,
					diskGiB: 4,
					vcpus: 2,
					memoryMiB: 2048,
				}),
				host,
				buildId,
				at("2026-08-05T16:03:00Z"),
			);
			assert.strictEqual(build.status, "pending");

			const desired = yield* images.desiredForHost(host.hostId);
			assert.strictEqual(desired.revision, 1);
			assert.lengthOf(desired.builds, 1);
			assert.strictEqual(
				desired.builds[0]?.sourceImage,
				environmentInput.variants[0]?.baseImageSource +
					"@" +
					environmentInput.variants[0]?.baseImageDigest,
			);

			const observation = ObservedBaseImage.make({
				buildId,
				environmentRevisionId: environment.revisionId,
				status: "succeeded",
				baseImageId: "a".repeat(64),
				diskDigest: Schema.decodeUnknownSync(Sha256Digest)(`sha256:${"b".repeat(64)}`),
				cached: false,
				detail: "base image published",
			});
			yield* images.observe(host.hostId, [observation], at("2026-08-05T16:04:00Z"));
			const completedDesired = yield* images.desiredForHost(host.hostId);
			assert.strictEqual(completedDesired.revision, 2);
			assert.lengthOf(completedDesired.builds, 0);
			yield* images.observe(host.hostId, [observation], at("2026-08-05T16:05:00Z"));

			const completed = yield* images.getBuild(buildId);
			assert.strictEqual(completed.status, "succeeded");
			assert.strictEqual(completed.baseImageId, "a".repeat(64));
			const replayedDesired = yield* images.desiredForHost(host.hostId);
			assert.strictEqual(replayedDesired.revision, 2);
			assert.lengthOf(replayedDesired.builds, 0);
			const changedObservation = ObservedBaseImage.make({
				...observation,
				detail: "changed terminal observation",
			});
			const changedResult = yield* images
				.observe(host.hostId, [changedObservation], at("2026-08-05T16:06:00Z"))
				.pipe(Effect.flip);
			assert.strictEqual(changedResult._tag, "BaseImageBuildRejected");
		}),
	);
});
