#!/usr/bin/env node
import * as NodeRuntime from "@effect/platform-node/NodeRuntime";
import * as NodeServices from "@effect/platform-node/NodeServices";
import { makeControllerClient } from "@nartctl/controller-client";
import { Console, Effect } from "effect";

import { parseCliArguments } from "./command.js";

const main = Effect.fn("Cli.main")(function* () {
	const command = yield* parseCliArguments(process.argv.slice(2));
	const client = makeControllerClient(command.controllerUrl);
	const enrollment =
		command._tag === "EnrollHost"
			? yield* client.enrollHost(command.input)
			: yield* client.unenrollHost(command.input);
	yield* Console.log(JSON.stringify(enrollment));
});

main().pipe(Effect.provide(NodeServices.layer), NodeRuntime.runMain);
