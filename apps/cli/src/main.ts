#!/usr/bin/env node
import * as NodeRuntime from "@effect/platform-node/NodeRuntime";
import * as NodeServices from "@effect/platform-node/NodeServices";
import {
	makeControllerClient,
	RegisterEnvironmentRevisionRequest,
	StartWorkOrderRequest,
} from "@nartctl/controller-client";
import { Console, Effect, FileSystem, Schema } from "effect";

import { CliUsageError, parseCliArguments } from "./command.js";
import { loadCliConfig } from "./config.js";

const loadEnvironmentRevision = Effect.fn("Cli.loadEnvironmentRevision")(function* (path: string) {
	const fileSystem = yield* FileSystem.FileSystem;
	const encoded = yield* fileSystem.readFileString(path).pipe(
		Effect.mapError((error) =>
			CliUsageError.make({
				detail: `read Environment revision ${path}: ${error.message}`,
			}),
		),
	);
	const parsed: unknown = yield* Effect.try({
		try: (): unknown => JSON.parse(encoded),
		catch: (cause) =>
			CliUsageError.make({ detail: `parse Environment revision ${path}: ${String(cause)}` }),
	});
	return yield* Schema.decodeUnknownEffect(RegisterEnvironmentRevisionRequest)(parsed, {
		onExcessProperty: "error",
	}).pipe(
		Effect.mapError((error) =>
			CliUsageError.make({ detail: `decode Environment revision ${path}: ${error.message}` }),
		),
	);
});

const loadWorkOrder = Effect.fn("Cli.loadWorkOrder")(function* (path: string) {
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
	return yield* Schema.decodeUnknownEffect(StartWorkOrderRequest)(parsed, {
		onExcessProperty: "error",
	}).pipe(
		Effect.mapError((error) =>
			CliUsageError.make({ detail: `decode WorkOrder ${path}: ${error.message}` }),
		),
	);
});

const main = Effect.fn("Cli.main")(function* () {
	const config = yield* loadCliConfig(process.env.NARTCTL_CONFIG);
	const command = yield* parseCliArguments(process.argv.slice(2), config.controllerBaseUrl);
	const client = makeControllerClient(command.controllerUrl);
	if (command._tag === "EnrollHost") {
		return yield* Console.log(JSON.stringify(yield* client.enrollHost(command.input)));
	}
	if (command._tag === "UnenrollHost") {
		return yield* Console.log(JSON.stringify(yield* client.unenrollHost(command.input)));
	}
	if (command._tag === "RegisterEnvironmentRevision") {
		const input = yield* loadEnvironmentRevision(command.filePath);
		return yield* Console.log(JSON.stringify(yield* client.registerEnvironmentRevision(input)));
	}
	if (command._tag === "StartBaseImageBuild") {
		return yield* Console.log(JSON.stringify(yield* client.startBaseImageBuild(command.input)));
	}
	if (command._tag === "GetBaseImageBuild") {
		return yield* Console.log(JSON.stringify(yield* client.getBaseImageBuild(command.buildId)));
	}
	if (command._tag === "StartSandboxExercise") {
		return yield* Console.log(
			JSON.stringify(yield* client.startSandboxExercise(command.input)),
		);
	}
	if (command._tag === "GetHostRecovery") {
		return yield* Console.log(JSON.stringify(yield* client.getHostRecovery(command.hostName)));
	}
	if (command._tag === "StartWorkOrder") {
		const input = yield* loadWorkOrder(command.filePath);
		return yield* Console.log(JSON.stringify(yield* client.startWorkOrder(input)));
	}
	if (command._tag === "GetWorkOrder") {
		return yield* Console.log(JSON.stringify(yield* client.getWorkOrder(command.workOrderId)));
	}
	return yield* Console.log(JSON.stringify(yield* client.getSandboxExercise(command.exerciseId)));
});

main().pipe(Effect.provide(NodeServices.layer), NodeRuntime.runMain);
