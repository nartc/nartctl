import { SqliteClient } from "@effect/sql-sqlite-node";
import { assert, layer } from "@effect/vitest";
import {
	BaseImageBuildId,
	BaseImageId,
	BootId,
	EnvironmentId,
	EnvironmentRevisionId,
	HostId,
	SandboxId,
	Sha256Digest,
	TemplateRevisionId,
	Timestamp,
} from "@nartctl/domain";
import {
	ObservedBaseImage,
	ObservedSandboxExercise,
	SandboxCommandObservation,
} from "@nartctl/protocol";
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
import { SandboxExerciseStore, SandboxExerciseStoreLive } from "../src/sandbox-exercises.js";

const sqlLayer = SqliteClient.layer({ filename: ":memory:" });
const dataLayer = Layer.merge(
	sqlLayer,
	Layer.effectDiscard(runControllerMigrations).pipe(Layer.provide(sqlLayer)),
);
const enrollmentLayer = HostEnrollmentStoreLive.pipe(Layer.provide(dataLayer));
const baseImageLayer = BaseImageStoreLive.pipe(Layer.provide(dataLayer));
const exerciseLayer = SandboxExerciseStoreLive.pipe(Layer.provide(dataLayer));
const testLayer = Layer.mergeAll(enrollmentLayer, baseImageLayer, exerciseLayer);

const decode = <A, I>(schema: Schema.Codec<A, I>, value: I): A =>
	Schema.decodeUnknownSync(schema)(value);

layer(testLayer)("Sandbox exercise storage", (it) => {
	it.effect("persists one immutable desired/observed Firecracker exercise", () =>
		Effect.gen(function* () {
			const enrollments = yield* HostEnrollmentStore;
			const images = yield* BaseImageStore;
			const exercises = yield* SandboxExerciseStore;
			const requestedAt = decode(Timestamp, "2026-08-06T01:00:00Z");
			const observedAt = decode(Timestamp, "2026-08-06T01:01:00Z");
			const host = yield* enrollments.enroll(
				decode(EnrollHostInput, {
					hostId: "11111111-1111-4111-8111-111111111111",
					name: "tower",
					tailscaleNodeId: "ntj8rNnjLK11CNTRL",
					platform: "linux-amd64-firecracker-v1",
				}),
				requestedAt,
			);
			const environmentRevisionId = decode(
				EnvironmentRevisionId,
				"20202020-2020-4020-8020-202020202020",
			);
			const sourceDigest = decode(Sha256Digest, `sha256:${"a".repeat(64)}`);
			const baseImageId = decode(BaseImageId, "b".repeat(64));
			const diskDigest = decode(Sha256Digest, `sha256:${"c".repeat(64)}`);
			yield* images.registerEnvironment(
				RegisterEnvironmentRevisionInput.make({
					environmentId: decode(EnvironmentId, "30303030-3030-4030-8030-303030303030"),
					revisionId: environmentRevisionId,
					revision: 1,
					name: "debian-13-slim",
					variants: [
						{
							platform: "linux-amd64-firecracker-v1",
							baseImageSource: "docker.io/library/debian",
							baseImageDigest: sourceDigest,
							guestVersion: "v0.5.0",
							preparation: [],
						},
					],
				}),
				requestedAt,
			);
			const buildId = decode(BaseImageBuildId, "10101010-1010-4010-8010-101010101010");
			yield* images.startBuild(
				StartBaseImageBuildInput.make({
					environmentRevisionId,
					hostName: host.name,
					diskGiB: 4,
					vcpus: 2,
					memoryMiB: 2048,
				}),
				host,
				buildId,
				requestedAt,
			);
			yield* images.observe(
				host.hostId,
				[
					ObservedBaseImage.make({
						buildId,
						environmentRevisionId,
						status: "succeeded",
						baseImageId,
						diskDigest,
						cached: false,
						detail: "base image published",
					}),
				],
				observedAt,
			);
			const build = yield* images.getBuild(buildId);
			const exerciseId = decode(SandboxId, "33333333-3333-4333-8333-333333333333");
			const templateRevisionId = decode(
				TemplateRevisionId,
				"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
			);
			const pending = yield* exercises.start(
				build,
				host,
				exerciseId,
				templateRevisionId,
				observedAt,
			);
			assert.strictEqual(pending.status, "pending");
			const desired = yield* exercises.desiredForHost(host.hostId);
			assert.lengthOf(desired.exercises, 1);
			assert.deepInclude(desired.exercises[0], {
				exerciseId,
				baseImageId,
				preparedImageRevision: environmentRevisionId,
			});

			const command = SandboxCommandObservation.make({
				output: [
					{
						sequence: 1,
						stream: "stdout",
						dataBase64: "bmFydGN0bC1jb2xkLWJvb3QtcHJvb2YK",
					},
				],
				exitCode: 0,
				timedOut: false,
				outputTruncated: false,
			});
			const observation = ObservedSandboxExercise.make({
				exerciseId,
				status: "succeeded",
				firstGuestBootId: decode(BootId, "88888888-8888-4888-8888-888888888888"),
				coldGuestBootId: decode(BootId, "77777777-7777-4777-8777-777777777777"),
				firstCommand: command,
				coldCommand: command,
				detail: "Firecracker create, Guest command, cold boot, and destroy succeeded",
			});
			yield* exercises.observe(host.hostId, [observation], observedAt);
			const terminal = yield* exercises.get(exerciseId);
			assert.strictEqual(terminal.status, "succeeded");
			assert.deepEqual(terminal.firstCommand, command);
			const afterTerminal = yield* exercises.desiredForHost(host.hostId);
			assert.lengthOf(afterTerminal.exercises, 0);
			const terminalRevision = afterTerminal.revision;
			yield* exercises.observe(host.hostId, [observation], observedAt);
			assert.strictEqual(
				(yield* exercises.desiredForHost(host.hostId)).revision,
				terminalRevision,
			);

			const wrongHostId = decode(HostId, "41414141-4141-4141-8141-414141414141");
			const rejection = yield* exercises
				.observe(wrongHostId, [observation], observedAt)
				.pipe(Effect.flip);
			assert.strictEqual(rejection._tag, "SandboxExerciseRejected");
		}),
	);
});
