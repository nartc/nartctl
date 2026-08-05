import { NodeFileSystem } from "@effect/platform-node";
import { assert, it, layer } from "@effect/vitest";
import { Effect, FileSystem } from "effect";

import { TailnetIdentity } from "../src/tailnet-identity.js";

it.effect("queries LocalAPI with its private credential and decodes the stable node ID", () => {
	let authorization = "";
	let capability = "";
	let address = "";
	const layer = TailnetIdentity.layerLocalAPI(
		{
			baseUrl: "http://127.0.0.1:41112",
			token: "private-local-token",
			capabilityVersion: 138,
		},
		async (input, init) => {
			address = input.searchParams.get("addr") ?? "";
			const headers = new Headers(init.headers);
			authorization = headers.get("Authorization") ?? "";
			capability = headers.get("Tailscale-Cap") ?? "";
			return new Response(JSON.stringify({ Node: { StableID: "ntj8rNnjLK11CNTRL" } }), {
				status: 200,
				headers: { "Content-Type": "application/json" },
			});
		},
	);

	return Effect.gen(function* () {
		const identity = yield* TailnetIdentity;
		const peer = yield* identity.whoIs("100.78.55.86:45123");
		assert.strictEqual(peer.stableNodeId, "ntj8rNnjLK11CNTRL");
		assert.strictEqual(peer.address, "100.78.55.86:45123");
		assert.strictEqual(address, "100.78.55.86:45123");
		assert.strictEqual(authorization, "Basic OnByaXZhdGUtbG9jYWwtdG9rZW4=");
		assert.strictEqual(capability, "138");
	}).pipe(Effect.provide(layer));
});

it.effect("rejects a LocalAPI response without a stable node ID", () => {
	const layer = TailnetIdentity.layerLocalAPI(
		{
			baseUrl: "http://127.0.0.1:41112",
			token: "private-local-token",
			capabilityVersion: 138,
		},
		async () => new Response(JSON.stringify({ Node: {} }), { status: 200 }),
	);

	return Effect.gen(function* () {
		const identity = yield* TailnetIdentity;
		const error = yield* identity.whoIs("100.78.55.86").pipe(Effect.flip);
		assert.strictEqual(error._tag, "TailnetIdentityError");
	}).pipe(Effect.provide(layer));
});

layer(NodeFileSystem.layer)("macOS LocalAPI credential discovery", (it) => {
	it.effect("reloads the private port and token for every WhoIs request", () =>
		Effect.gen(function* () {
			const fileSystem = yield* FileSystem.FileSystem;
			const sharedDirectory = yield* fileSystem.makeTempDirectoryScoped();
			yield* fileSystem.symlink("54467", `${sharedDirectory}/ipnport`);
			yield* fileSystem.writeFileString(
				`${sharedDirectory}/sameuserproof-54467`,
				"0123456789abcdefabcd\n",
			);
			let requestedPort = "";
			const identityLayer = TailnetIdentity.layerMacOSLocalAPI(
				{ sharedDirectory, capabilityVersion: 138 },
				async (input) => {
					requestedPort = input.port;
					return new Response(
						JSON.stringify({ Node: { StableID: "ntj8rNnjLK11CNTRL" } }),
						{ status: 200 },
					);
				},
			);
			const peer = yield* Effect.gen(function* () {
				const identity = yield* TailnetIdentity;
				return yield* identity.whoIs("100.78.55.86:49211");
			}).pipe(Effect.provide(identityLayer));
			assert.strictEqual(peer.stableNodeId, "ntj8rNnjLK11CNTRL");
			assert.strictEqual(requestedPort, "54467");
		}),
	);
});
