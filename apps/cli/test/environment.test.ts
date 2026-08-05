import { readFile } from "node:fs/promises";

import { assert, it } from "@effect/vitest";
import { RegisterEnvironmentRevisionRequest } from "@nartctl/controller-client";
import { Effect, Schema } from "effect";

it.effect("decodes the reviewed Tower Environment revision", () =>
	Effect.gen(function* () {
		const encoded = yield* Effect.promise(() =>
			readFile(
				new URL("../../../deploy/environments/debian-13-slim-v0.4.0.json", import.meta.url),
				"utf8",
			),
		);
		const parsed: unknown = JSON.parse(encoded);
		const environment = yield* Schema.decodeUnknownEffect(RegisterEnvironmentRevisionRequest)(
			parsed,
			{ onExcessProperty: "error" },
		);

		assert.strictEqual(environment.revision, 1);
		assert.lengthOf(environment.variants, 1);
		assert.strictEqual(environment.variants[0]?.guestVersion, "v0.4.0");
	}),
);
