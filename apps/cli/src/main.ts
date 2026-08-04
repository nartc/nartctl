#!/usr/bin/env node
import * as NodeRuntime from "@effect/platform-node/NodeRuntime";
import * as NodeServices from "@effect/platform-node/NodeServices";
import { Console, Effect } from "effect";

const main = Effect.fn("Cli.main")(function* () {
  yield* Console.log("nartctl Phase 0 scaffold");
});

main().pipe(Effect.provide(NodeServices.layer), NodeRuntime.runMain);
