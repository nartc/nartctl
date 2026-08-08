import { assert, it } from "@effect/vitest";
import { Effect } from "effect";

import { parseCliArguments } from "../src/command.js";

it.effect("uses the configured Controller URL when no override is present", () =>
	Effect.gen(function* () {
		const command = yield* parseCliArguments(
			["host", "unenroll", "tower"],
			new URL("http://127.0.0.1:7444/"),
		);
		assert.strictEqual(command.controllerUrl.href, "http://127.0.0.1:7444/");
	}),
);

it.effect("parses the reviewed Host enrollment command", () =>
	Effect.gen(function* () {
		const command = yield* parseCliArguments([
			"host",
			"enroll",
			"--id",
			"bcb79378-96ae-4ad0-a7b7-2801e234b6c4",
			"--name",
			"tower",
			"--tailscale-node-id",
			"ntj8rNnjLK11CNTRL",
			"--platform",
			"linux-amd64-firecracker-v1",
		]);

		assert.strictEqual(command._tag, "EnrollHost");
		if (command._tag !== "EnrollHost") return assert.fail("expected EnrollHost");
		assert.strictEqual(command.controllerUrl.href, "http://127.0.0.1:7337/");
		assert.strictEqual(command.input.name, "tower");
	}),
);

it.effect("parses name-based Host unenrollment with an explicit Controller", () =>
	Effect.gen(function* () {
		const command = yield* parseCliArguments([
			"host",
			"unenroll",
			"tower",
			"--controller",
			"http://127.0.0.1:7440/",
		]);

		assert.strictEqual(command._tag, "UnenrollHost");
		if (command._tag !== "UnenrollHost") return assert.fail("expected UnenrollHost");
		assert.strictEqual(command.controllerUrl.href, "http://127.0.0.1:7440/");
		assert.strictEqual(command.input.name, "tower");
	}),
);

it.effect("rejects malformed Host unenrollment arguments", () =>
	Effect.gen(function* () {
		const error = yield* parseCliArguments([
			"host",
			"unenroll",
			"tower",
			"--unexpected",
			"value",
		]).pipe(Effect.flip);

		assert.strictEqual(error._tag, "CliUsageError");
		assert.include(error.detail, "nartctl host unenroll <host>");
	}),
);

it.effect("parses Environment registration from a reviewed file", () =>
	Effect.gen(function* () {
		const command = yield* parseCliArguments([
			"environment",
			"register",
			"deploy/environments/debian-13-slim.json",
			"--controller",
			"http://127.0.0.1:7440/",
		]);

		assert.strictEqual(command._tag, "RegisterEnvironmentRevision");
		if (command._tag !== "RegisterEnvironmentRevision") {
			return assert.fail("expected RegisterEnvironmentRevision");
		}
		assert.strictEqual(command.filePath, "deploy/environments/debian-13-slim.json");
		assert.strictEqual(command.controllerUrl.href, "http://127.0.0.1:7440/");
	}),
);

it.effect("parses a resource-bounded base-image build", () =>
	Effect.gen(function* () {
		const command = yield* parseCliArguments([
			"image",
			"build",
			"--environment-revision-id",
			"20202020-2020-4020-8020-202020202020",
			"--host",
			"tower",
			"--disk-gib",
			"4",
			"--vcpus",
			"2",
			"--memory-mib",
			"2048",
		]);

		assert.strictEqual(command._tag, "StartBaseImageBuild");
		if (command._tag !== "StartBaseImageBuild") {
			return assert.fail("expected StartBaseImageBuild");
		}
		assert.strictEqual(
			command.input.environmentRevisionId,
			"20202020-2020-4020-8020-202020202020",
		);
		assert.strictEqual(command.input.hostName, "tower");
		assert.strictEqual(command.input.diskGiB, 4);
		assert.strictEqual(command.input.vcpus, 2);
		assert.strictEqual(command.input.memoryMiB, 2048);
	}),
);

it.effect("parses exact base-image build lookup", () =>
	Effect.gen(function* () {
		const command = yield* parseCliArguments([
			"image",
			"get",
			"10101010-1010-4010-8010-101010101010",
		]);

		assert.strictEqual(command._tag, "GetBaseImageBuild");
		if (command._tag !== "GetBaseImageBuild") {
			return assert.fail("expected GetBaseImageBuild");
		}
		assert.strictEqual(command.buildId, "10101010-1010-4010-8010-101010101010");
	}),
);

it.effect("parses a Controller-owned Sandbox exercise", () =>
	Effect.gen(function* () {
		const command = yield* parseCliArguments([
			"sandbox",
			"exercise",
			"--base-image-build-id",
			"10101010-1010-4010-8010-101010101010",
		]);

		assert.strictEqual(command._tag, "StartSandboxExercise");
		if (command._tag !== "StartSandboxExercise") {
			return assert.fail("expected StartSandboxExercise");
		}
		assert.strictEqual(command.input.baseImageBuildId, "10101010-1010-4010-8010-101010101010");
	}),
);

it.effect("parses exact Sandbox exercise lookup", () =>
	Effect.gen(function* () {
		const command = yield* parseCliArguments([
			"sandbox",
			"get",
			"33333333-3333-4333-8333-333333333333",
		]);

		assert.strictEqual(command._tag, "GetSandboxExercise");
		if (command._tag !== "GetSandboxExercise") {
			return assert.fail("expected GetSandboxExercise");
		}
		assert.strictEqual(command.exerciseId, "33333333-3333-4333-8333-333333333333");
	}),
);

it.effect("parses an explicit Sandbox discard", () =>
	Effect.gen(function* () {
		const command = yield* parseCliArguments([
			"sandbox",
			"discard",
			"33333333-3333-4333-8333-333333333333",
		]);

		assert.strictEqual(command._tag, "DiscardSandbox");
		if (command._tag !== "DiscardSandbox") {
			return assert.fail("expected DiscardSandbox");
		}
		assert.strictEqual(command.sandboxId, "33333333-3333-4333-8333-333333333333");
	}),
);

it.effect("parses WorkOrder submission from a reviewed file", () =>
	Effect.gen(function* () {
		const command = yield* parseCliArguments([
			"work",
			"submit",
			"deploy/work-orders/first.json",
			"--controller",
			"http://127.0.0.1:7440/",
		]);

		assert.strictEqual(command._tag, "StartWorkOrder");
		if (command._tag !== "StartWorkOrder") {
			return assert.fail("expected StartWorkOrder");
		}
		assert.strictEqual(command.filePath, "deploy/work-orders/first.json");
		assert.strictEqual(command.controllerUrl.href, "http://127.0.0.1:7440/");
	}),
);

it.effect("parses exact WorkOrder lookup", () =>
	Effect.gen(function* () {
		const command = yield* parseCliArguments([
			"work",
			"get",
			"44444444-4444-4444-8444-444444444444",
		]);

		assert.strictEqual(command._tag, "GetWorkOrder");
		if (command._tag !== "GetWorkOrder") {
			return assert.fail("expected GetWorkOrder");
		}
		assert.strictEqual(command.workOrderId, "44444444-4444-4444-8444-444444444444");
	}),
);

it.effect("parses read-only Host recovery inspection", () =>
	Effect.gen(function* () {
		const command = yield* parseCliArguments([
			"recovery",
			"get",
			"tower",
			"--controller",
			"http://127.0.0.1:7440/",
		]);

		assert.strictEqual(command._tag, "GetHostRecovery");
		if (command._tag !== "GetHostRecovery") {
			return assert.fail("expected GetHostRecovery");
		}
		assert.strictEqual(command.hostName, "tower");
		assert.strictEqual(command.controllerUrl.href, "http://127.0.0.1:7440/");
	}),
);
