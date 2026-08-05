#!/usr/bin/env node
import { spawn } from "node:child_process";
import { randomUUID } from "node:crypto";
import { join } from "node:path";

import * as NodeRuntime from "@effect/platform-node/NodeRuntime";
import * as NodeServices from "@effect/platform-node/NodeServices";
import { IncarnationId, NonEmptyString } from "@nartctl/domain";
import { Effect, FileSystem, Layer, Schema } from "effect";

import { controllerAppLayer } from "./app.js";
import { loadControllerConfig } from "./config.js";
import { ControllerSessionIdentity } from "./host-session.js";

const lockHeldEnvironment = "NARTCTL_CONTROLLER_LOCK_HELD";

class ControllerStartupError extends Schema.TaggedErrorClass<ControllerStartupError>()(
	"ControllerStartupError",
	{
		operation: NonEmptyString,
		detail: NonEmptyString,
	},
) {}

const runLockedChild = Effect.fn("Controller.runLockedChild")(function* (
	configPath: string,
	dataDirectory: string,
) {
	return yield* Effect.callback<void, ControllerStartupError>((resume) => {
		const child = spawn(
			"/usr/bin/lockf",
			[
				"-k",
				"-t",
				"0",
				join(dataDirectory, "controller.lock"),
				process.execPath,
				...process.execArgv,
				...process.argv.slice(1),
			],
			{
				env: {
					...process.env,
					[lockHeldEnvironment]: "1",
					NARTCTL_CONTROLLER_CONFIG: configPath,
				},
				stdio: "inherit",
			},
		);
		let settled = false;
		const finish = (effect: Effect.Effect<void, ControllerStartupError>) => {
			if (settled) return;
			settled = true;
			resume(effect);
		};
		child.once("error", (cause) => {
			finish(
				Effect.fail(
					ControllerStartupError.make({
						operation: "acquire Controller data-directory lock",
						detail: String(cause),
					}),
				),
			);
		});
		child.once("close", (code, signal) => {
			if (code === 0) {
				finish(Effect.void);
				return;
			}
			finish(
				Effect.fail(
					ControllerStartupError.make({
						operation: "run locked Controller",
						detail: `lock owner exited with code ${String(code)} and signal ${String(signal)}`,
					}),
				),
			);
		});
		return Effect.sync(() => {
			if (!settled) child.kill("SIGTERM");
		});
	});
});

const decodeIncarnationId = Schema.decodeUnknownEffect(IncarnationId);
const decodeAgentVersion = Schema.decodeUnknownEffect(NonEmptyString);

const main = Effect.fn("Controller.main")(function* () {
	const configPath =
		process.env.NARTCTL_CONTROLLER_CONFIG ??
		new URL("../../../deploy/controller/m5/controller.json", import.meta.url).pathname;
	const config = yield* loadControllerConfig(configPath);
	const fileSystem = yield* FileSystem.FileSystem;
	yield* fileSystem.makeDirectory(config.dataDirectory, {
		recursive: true,
		mode: 0o700,
	});

	if (process.env[lockHeldEnvironment] !== "1") {
		return yield* runLockedChild(configPath, config.dataDirectory);
	}

	const incarnationId = yield* decodeIncarnationId(randomUUID());
	const agentVersion = yield* decodeAgentVersion(
		process.env.NARTCTL_AGENT_VERSION ?? config.agentVersion,
	);
	const controller = ControllerSessionIdentity.make({
		stableNodeId: config.controllerNodeId,
		incarnationId,
		agentVersion,
	});
	yield* Effect.logInfo("starting nartctl Controller", {
		incarnationId,
		userApi: `${config.userApi.bindAddress}:${config.userApi.port}`,
		hostSession: `${config.hostSession.bindAddress}:${config.hostSession.port}`,
	});
	return yield* Layer.launch(controllerAppLayer(config, controller));
});

main().pipe(Effect.provide(NodeServices.layer), NodeRuntime.runMain);
