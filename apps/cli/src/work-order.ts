import { createHash } from "node:crypto";
import { dirname, resolve } from "node:path";

import { StartWorkOrderRequest } from "@nartctl/controller-client";
import { BaseImageBuildId, GitCommit, NonEmptyString, Sha256Digest } from "@nartctl/domain";
import { Effect, FileSystem, Schema } from "effect";

import { CliUsageError } from "./command.js";

const WorkOrderFileRequest = Schema.Struct({
	baseImageBuildId: BaseImageBuildId,
	instruction: NonEmptyString,
	context: Schema.optionalKey(Schema.String),
	repositorySshUrl: NonEmptyString,
	baseCommit: GitCommit,
	repositoryBundlePath: NonEmptyString,
	command: StartWorkOrderRequest.fields.command,
});

export const loadWorkOrder = Effect.fn("Cli.loadWorkOrder")(function* (path: string) {
	const fileSystem = yield* FileSystem.FileSystem;
	const encoded = yield* fileSystem
		.readFileString(path)
		.pipe(
			Effect.mapError((error) =>
				CliUsageError.make({ detail: `read WorkOrder ${path}: ${error.message}` }),
			),
		);
	const parsed: unknown = yield* Effect.try({
		try: (): unknown => JSON.parse(encoded),
		catch: (cause) =>
			CliUsageError.make({ detail: `parse WorkOrder ${path}: ${String(cause)}` }),
	});
	const input = yield* Schema.decodeUnknownEffect(WorkOrderFileRequest)(parsed, {
		onExcessProperty: "error",
	}).pipe(
		Effect.mapError((error) =>
			CliUsageError.make({ detail: `decode WorkOrder ${path}: ${error.message}` }),
		),
	);
	const bundlePath = resolve(dirname(path), input.repositoryBundlePath);
	const bundle = yield* fileSystem.readFile(bundlePath).pipe(
		Effect.mapError((error) =>
			CliUsageError.make({
				detail: `read repository bundle ${bundlePath}: ${error.message}`,
			}),
		),
	);
	if (bundle.length === 0 || bundle.length > 4 * 1024 * 1024) {
		return yield* CliUsageError.make({
			detail: "repository bundle must contain between 1 byte and 4 MiB",
		});
	}
	const digest = yield* Schema.decodeUnknownEffect(Sha256Digest)(
		`sha256:${createHash("sha256").update(bundle).digest("hex")}`,
	);
	return StartWorkOrderRequest.make({
		baseImageBuildId: input.baseImageBuildId,
		instruction: input.instruction,
		...(input.context === undefined ? {} : { context: input.context }),
		repositorySshUrl: input.repositorySshUrl,
		baseCommit: input.baseCommit,
		repositoryBundle: {
			digest,
			sizeBytes: bundle.length,
			dataBase64: Buffer.from(bundle).toString("base64"),
		},
		command: input.command,
	});
});
