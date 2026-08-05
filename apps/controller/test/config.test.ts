import { NodeFileSystem } from "@effect/platform-node";
import { assert, layer } from "@effect/vitest";
import { Effect } from "effect";

import { loadControllerConfig } from "../src/config.js";

layer(NodeFileSystem.layer)("Controller config", (it) => {
	it.effect("strictly decodes the reviewed M5 deployment config", () =>
		Effect.gen(function* () {
			const config = yield* loadControllerConfig(
				new URL("../../../deploy/controller/m5/controller.json", import.meta.url).pathname,
			);
			assert.strictEqual(config.controllerNodeId, "nibEFqbuvF11CNTRL");
			assert.strictEqual(config.hostSession.bindAddress, "100.74.237.107");
			assert.strictEqual(config.hostSession.port, 7443);
			assert.strictEqual(config.tailscaleLocalApi.capabilityVersion, 138);
		}),
	);
});
