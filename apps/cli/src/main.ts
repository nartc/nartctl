#!/usr/bin/env node
import * as NodeRuntime from "@effect/platform-node/NodeRuntime";
import * as NodeServices from "@effect/platform-node/NodeServices";
import { EnrollHostRequest, makeControllerClient } from "@nartctl/controller-client";
import { Console, Effect, Schema } from "effect";

class CliUsageError extends Schema.TaggedErrorClass<CliUsageError>()("CliUsageError", {
	detail: Schema.NonEmptyString,
}) {}

const usage =
	"usage: nartctl host enroll --id <uuid> --name <name> --tailscale-node-id <stable-id> --platform <platform> [--controller <url>]";

const parseEnrollArguments = Effect.fn("Cli.parseEnrollArguments")(function* (
	arguments_: ReadonlyArray<string>,
) {
	if (arguments_[0] !== "host" || arguments_[1] !== "enroll") {
		return yield* CliUsageError.make({ detail: usage });
	}
	const values = new Map<string, string>();
	for (let index = 2; index < arguments_.length; index += 2) {
		const name = arguments_[index];
		const value = arguments_[index + 1];
		if (name === undefined || value === undefined || !name.startsWith("--")) {
			return yield* CliUsageError.make({ detail: usage });
		}
		if (values.has(name)) {
			return yield* CliUsageError.make({ detail: `duplicate option ${name}` });
		}
		values.set(name, value);
	}
	const allowed = new Set([
		"--id",
		"--name",
		"--tailscale-node-id",
		"--platform",
		"--controller",
	]);
	for (const name of values.keys()) {
		if (!allowed.has(name)) {
			return yield* CliUsageError.make({ detail: `unknown option ${name}` });
		}
	}
	const input = yield* Schema.decodeUnknownEffect(EnrollHostRequest)(
		{
			hostId: values.get("--id"),
			name: values.get("--name"),
			tailscaleNodeId: values.get("--tailscale-node-id"),
			platform: values.get("--platform"),
		},
		{ onExcessProperty: "error" },
	).pipe(Effect.mapError((error) => CliUsageError.make({ detail: error.message })));
	const controllerUrl = yield* Effect.try({
		try: () => new URL(values.get("--controller") ?? "http://127.0.0.1:7337/"),
		catch: () => CliUsageError.make({ detail: "Controller URL is invalid" }),
	});
	return { controllerUrl, input };
});

const main = Effect.fn("Cli.main")(function* () {
	const command = yield* parseEnrollArguments(process.argv.slice(2));
	const enrollment = yield* makeControllerClient(command.controllerUrl).enrollHost(command.input);
	yield* Console.log(JSON.stringify(enrollment));
});

main().pipe(Effect.provide(NodeServices.layer), NodeRuntime.runMain);
