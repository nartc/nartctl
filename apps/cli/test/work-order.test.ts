import { createHash } from "node:crypto";
import { join } from "node:path";

import * as NodeFileSystem from "@effect/platform-node/NodeFileSystem";
import { assert, describe, layer } from "@effect/vitest";
import { Effect, FileSystem } from "effect";

import { CliUsageError } from "../src/command.js";
import { loadWorkOrder } from "../src/work-order.js";

describe("CLI WorkOrder input", () => {
	layer(NodeFileSystem.layer)((it) => {
		it.effect("loads a relative repository bundle with exact evidence", () =>
			Effect.gen(function* () {
				const fileSystem = yield* FileSystem.FileSystem;
				const directory = yield* fileSystem.makeTempDirectoryScoped({
					prefix: "nartctl-work-order-",
				});
				const bundlePath = join(directory, "repository.bundle");
				const requestPath = join(directory, "work-order.json");
				const bundle = new TextEncoder().encode("bounded-git-bundle");
				yield* fileSystem.writeFile(bundlePath, bundle);
				yield* fileSystem.writeFileString(
					requestPath,
					JSON.stringify({
						baseImageBuildId: "10101010-1010-4010-8010-101010101010",
						instruction: "materialize the exact repository",
						repositorySshUrl: "git@github.com:nartc/nartctl.git",
						baseCommit: "0123456789abcdef0123456789abcdef01234567",
						repositoryBundlePath: "repository.bundle",
						command: {
							argv: ["git", "status", "--short"],
							workingDirectory: "/workspace",
							environment: {},
							timeoutSeconds: 30,
							maxOutputBytes: 65_536,
						},
					}),
				);

				const request = yield* loadWorkOrder(requestPath);
				assert.strictEqual(request.repositoryBundle.sizeBytes, bundle.length);
				assert.strictEqual(
					request.repositoryBundle.digest,
					`sha256:${createHash("sha256").update(bundle).digest("hex")}`,
				);
				assert.strictEqual(
					request.repositoryBundle.dataBase64,
					Buffer.from(bundle).toString("base64"),
				);
			}),
		);

		it.effect("rejects an empty repository bundle", () =>
			Effect.gen(function* () {
				const fileSystem = yield* FileSystem.FileSystem;
				const directory = yield* fileSystem.makeTempDirectoryScoped({
					prefix: "nartctl-work-order-",
				});
				const bundlePath = join(directory, "repository.bundle");
				const requestPath = join(directory, "work-order.json");
				yield* fileSystem.writeFile(bundlePath, new Uint8Array());
				yield* fileSystem.writeFileString(
					requestPath,
					JSON.stringify({
						baseImageBuildId: "10101010-1010-4010-8010-101010101010",
						instruction: "reject empty input",
						repositorySshUrl: "git@github.com:nartc/nartctl.git",
						baseCommit: "0123456789abcdef0123456789abcdef01234567",
						repositoryBundlePath: "repository.bundle",
						command: {
							argv: ["true"],
							workingDirectory: "/workspace",
							environment: {},
							timeoutSeconds: 30,
							maxOutputBytes: 65_536,
						},
					}),
				);

				const error = yield* Effect.flip(loadWorkOrder(requestPath));
				assert.instanceOf(error, CliUsageError);
				assert.include(error.detail, "between 1 byte and 4 MiB");
			}),
		);
	});
});
