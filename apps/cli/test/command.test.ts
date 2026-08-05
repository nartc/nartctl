import { assert, it } from "@effect/vitest";
import { Effect } from "effect";

import { parseCliArguments } from "../src/command.js";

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
