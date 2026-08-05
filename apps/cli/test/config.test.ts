import { join } from "node:path";

import * as NodeFileSystem from "@effect/platform-node/NodeFileSystem";
import { assert, describe, layer } from "@effect/vitest";
import { Effect, FileSystem } from "effect";

import { CliUsageError } from "../src/command.js";
import { loadCliConfig } from "../src/config.js";

describe("CLI configuration", () => {
	layer(NodeFileSystem.layer)((it) => {
		it.effect("decodes an exact non-secret configuration", () =>
			Effect.gen(function* () {
				const fileSystem = yield* FileSystem.FileSystem;
				const directory = yield* fileSystem.makeTempDirectoryScoped({
					prefix: "nartctl-cli-config-",
				});
				const path = join(directory, "config.json");
				yield* fileSystem.writeFileString(
					path,
					JSON.stringify({
						schemaVersion: 1,
						controllerBaseUrl: "http://127.0.0.1:7444/",
						defaultHost: "tower",
					}),
				);
				const config = yield* loadCliConfig(path);
				assert.strictEqual(config.controllerBaseUrl.href, "http://127.0.0.1:7444/");
				assert.strictEqual(config.defaultHost, "tower");
			}),
		);

		it.effect("rejects a missing explicitly selected configuration", () =>
			Effect.gen(function* () {
				const fileSystem = yield* FileSystem.FileSystem;
				const directory = yield* fileSystem.makeTempDirectoryScoped({
					prefix: "nartctl-cli-config-",
				});
				const path = join(directory, "missing.json");
				const error = yield* Effect.flip(loadCliConfig(path));
				assert.instanceOf(error, CliUsageError);
				assert.include(error.detail, "CLI configuration does not exist");
			}),
		);

		it.effect("rejects unrecognized configuration fields", () =>
			Effect.gen(function* () {
				const fileSystem = yield* FileSystem.FileSystem;
				const directory = yield* fileSystem.makeTempDirectoryScoped({
					prefix: "nartctl-cli-config-",
				});
				const path = join(directory, "config.json");
				yield* fileSystem.writeFileString(
					path,
					JSON.stringify({
						schemaVersion: 1,
						controllerBaseUrl: "http://127.0.0.1:7337/",
						token: "forbidden",
					}),
				);
				const error = yield* Effect.flip(loadCliConfig(path));
				assert.instanceOf(error, CliUsageError);
				assert.include(error.detail, "decode CLI configuration");
			}),
		);
	});
});
