import { homedir } from "node:os";
import { join } from "node:path";

import { NartctlCliConfig } from "@nartctl/domain";
import { Effect, FileSystem, Schema } from "effect";

import { CliUsageError } from "./command.js";

const defaultControllerBaseUrl = "http://127.0.0.1:7337/";

const decodeConfig = Schema.decodeUnknownEffect(NartctlCliConfig, {
	onExcessProperty: "error",
});

export const loadCliConfig = Effect.fn("Cli.loadConfig")(function* (
	explicitPath: string | undefined,
) {
	const fileSystem = yield* FileSystem.FileSystem;
	const path = explicitPath ?? join(homedir(), ".config", "nartctl", "config.json");
	const exists = yield* fileSystem.exists(path).pipe(
		Effect.mapError((error) =>
			CliUsageError.make({
				detail: `inspect CLI configuration ${path}: ${error.message}`,
			}),
		),
	);
	if (!exists && explicitPath === undefined) {
		return yield* decodeConfig({
			schemaVersion: 1,
			controllerBaseUrl: defaultControllerBaseUrl,
		}).pipe(Effect.mapError((error) => CliUsageError.make({ detail: error.message })));
	}
	if (!exists) {
		return yield* CliUsageError.make({
			detail: `CLI configuration does not exist: ${path}`,
		});
	}
	const encoded = yield* fileSystem
		.readFileString(path)
		.pipe(
			Effect.mapError((error) =>
				CliUsageError.make({ detail: `read CLI configuration ${path}: ${error.message}` }),
			),
		);
	const input = yield* Effect.try({
		try: (): unknown => JSON.parse(encoded),
		catch: (cause) =>
			CliUsageError.make({ detail: `parse CLI configuration ${path}: ${String(cause)}` }),
	});
	return yield* decodeConfig(input).pipe(
		Effect.mapError((error) =>
			CliUsageError.make({ detail: `decode CLI configuration ${path}: ${error.message}` }),
		),
	);
});
