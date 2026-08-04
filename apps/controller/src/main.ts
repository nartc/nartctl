#!/usr/bin/env node
import * as NodeRuntime from "@effect/platform-node/NodeRuntime";
import * as NodeServices from "@effect/platform-node/NodeServices";
import { Effect } from "effect";

const main = Effect.fn("Controller.main")(function* () {
  yield* Effect.logInfo("nartctl Controller Phase 0 scaffold is running");
  return yield* Effect.never;
});

main().pipe(Effect.provide(NodeServices.layer), NodeRuntime.runMain);
