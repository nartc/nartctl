import { createHash } from "node:crypto";
import type { Server } from "node:http";
import { createServer } from "node:http";

import * as NodeFileSystem from "@effect/platform-node/NodeFileSystem";
import * as NodeHttpClient from "@effect/platform-node/NodeHttpClient";
import { assert, describe, it } from "@effect/vitest";
import { Effect, FileSystem, Layer } from "effect";

import {
	AssetVerificationError,
	BinaryMetadataError,
	binaryMetadataMarker,
	downloadVerifiedReleaseAsset,
	ReleaseContractError,
	verifyBinaryMetadata,
} from "../src/index.js";

const tag = "v1.2.3";
const commit = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";
const assetName = `nartctl-host_${tag}_linux_amd64`;
const defaultBytes = new TextEncoder().encode("verified nartctl host binary");

interface FixtureOptions {
	readonly assetBytes?: Uint8Array;
	readonly assetName?: string;
	readonly declaredDigest?: string | null;
	readonly declaredSize?: number;
	readonly immutable?: boolean;
	readonly tagName?: string;
}

interface ReleaseFixture {
	readonly baseUrl: URL;
	readonly requests: Array<{
		readonly authorization: string | undefined;
		readonly path: string;
	}>;
	readonly server: Server;
}

const digest = (bytes: Uint8Array): string =>
	`sha256:${createHash("sha256").update(bytes).digest("hex")}`;

const actor = (baseUrl: URL) => ({
	login: "nartc",
	id: 1,
	node_id: "MDQ6VXNlcjE=",
	avatar_url: new URL("avatar", baseUrl).href,
	gravatar_id: null,
	url: new URL("users/nartc", baseUrl).href,
	html_url: new URL("nartc", baseUrl).href,
	followers_url: new URL("users/nartc/followers", baseUrl).href,
	following_url: new URL("users/nartc/following{/other_user}", baseUrl).href,
	gists_url: new URL("users/nartc/gists{/gist_id}", baseUrl).href,
	starred_url: new URL("users/nartc/starred{/owner}{/repo}", baseUrl).href,
	subscriptions_url: new URL("users/nartc/subscriptions", baseUrl).href,
	organizations_url: new URL("users/nartc/orgs", baseUrl).href,
	repos_url: new URL("users/nartc/repos", baseUrl).href,
	events_url: new URL("users/nartc/events{/privacy}", baseUrl).href,
	received_events_url: new URL("users/nartc/received_events", baseUrl).href,
	type: "User",
	user_view_type: "public",
	site_admin: false,
});

const releaseBody = (baseUrl: URL, options: FixtureOptions) => {
	const bytes = options.assetBytes ?? defaultBytes;
	const selectedAssetName = options.assetName ?? assetName;
	const uploader = actor(baseUrl);
	return {
		url: new URL(`repos/nartc/nartctl/releases/1`, baseUrl).href,
		assets_url: new URL(`repos/nartc/nartctl/releases/1/assets`, baseUrl).href,
		upload_url: `${new URL(`repos/nartc/nartctl/releases/1/assets`, baseUrl).href}{?name,label}`,
		html_url: new URL(`nartc/nartctl/releases/tag/${tag}`, baseUrl).href,
		id: 1,
		author: uploader,
		node_id: "RE_kwDONARTCTL",
		tag_name: options.tagName ?? tag,
		target_commitish: "main",
		name: tag,
		draft: false,
		immutable: options.immutable ?? true,
		prerelease: false,
		created_at: "2026-08-04T12:00:00Z",
		updated_at: "2026-08-04T12:00:00Z",
		published_at: "2026-08-04T12:00:00Z",
		assets: [
			{
				url: new URL("assets/1", baseUrl).href,
				id: 1,
				node_id: "RA_kwDONARTCTL",
				name: selectedAssetName,
				label: null,
				uploader,
				content_type: "application/octet-stream",
				state: "uploaded",
				size: options.declaredSize ?? bytes.byteLength,
				digest:
					options.declaredDigest === undefined ? digest(bytes) : options.declaredDigest,
				download_count: 0,
				created_at: "2026-08-04T12:00:00Z",
				updated_at: "2026-08-04T12:00:00Z",
				browser_download_url: new URL(`download/${selectedAssetName}`, baseUrl).href,
			},
		],
		tarball_url: null,
		zipball_url: null,
		body: null,
	};
};

const makeFixture = (options: FixtureOptions = {}) =>
	Effect.acquireRelease(
		Effect.callback<ReleaseFixture, Error>((resume) => {
			const requests: ReleaseFixture["requests"] = [];
			let baseUrl: URL | undefined;
			const server = createServer((request, response) => {
				requests.push({
					authorization: request.headers.authorization,
					path: request.url ?? "",
				});
				if (baseUrl === undefined) {
					response.writeHead(503).end();
					return;
				}
				if (request.url === `/repos/nartc/nartctl/releases/tags/${tag}`) {
					response
						.writeHead(200, { "Content-Type": "application/json" })
						.end(JSON.stringify(releaseBody(baseUrl, options)));
					return;
				}
				if (request.url === `/repos/nartc/nartctl/git/ref/tags/${tag}`) {
					response.writeHead(200, { "Content-Type": "application/json" }).end(
						JSON.stringify({
							ref: `refs/tags/${tag}`,
							node_id: "REF_kwDONARTCTL",
							url: new URL(`repos/nartc/nartctl/git/refs/tags/${tag}`, baseUrl).href,
							object: {
								type: "commit",
								sha: commit,
								url: new URL(`repos/nartc/nartctl/git/commits/${commit}`, baseUrl)
									.href,
							},
						}),
					);
					return;
				}
				if (request.url === "/assets/1") {
					response
						.writeHead(200, { "Content-Type": "application/octet-stream" })
						.end(options.assetBytes ?? defaultBytes);
					return;
				}
				response.writeHead(404).end();
			});
			server.once("error", (error) => resume(Effect.fail(error)));
			server.listen(0, "127.0.0.1", () => {
				const address = server.address();
				if (address === null || typeof address === "string") {
					resume(Effect.fail(new Error("Loopback fixture did not bind a TCP port")));
					return;
				}
				baseUrl = new URL(`http://127.0.0.1:${address.port}/`);
				resume(Effect.succeed({ baseUrl, requests, server }));
			});
		}),
		(fixture) =>
			Effect.callback<void>((resume) => {
				fixture.server.close(() => resume(Effect.void));
			}),
	);

const installerLayer = Layer.merge(NodeFileSystem.layer, NodeHttpClient.layerUndici);

const download = (fixture: ReleaseFixture, requestedAssetName = assetName) =>
	downloadVerifiedReleaseAsset(
		{
			apiBaseUrl: fixture.baseUrl,
			owner: "nartc",
			repository: "nartctl",
			token: "m5-only-token",
		},
		tag,
		requestedAssetName,
	);

describe("immutable GitHub release downloads", () => {
	it.effect("downloads exact bytes after size and SHA-256 verification", () =>
		Effect.gen(function* () {
			const fixture = yield* makeFixture();
			const verified = yield* download(fixture);
			const fs = yield* FileSystem.FileSystem;
			const received = yield* fs.readFile(verified.path);
			assert.deepEqual(received, defaultBytes);
			assert.strictEqual(verified.digest, digest(defaultBytes));
			assert.strictEqual(verified.commit, commit);
			assert.strictEqual(verified.size, defaultBytes.byteLength);
			assert.deepEqual(
				fixture.requests.map((request) => request.authorization),
				["Bearer m5-only-token", "Bearer m5-only-token", "Bearer m5-only-token"],
			);
		}).pipe(Effect.provide(installerLayer)),
	);

	it.effect("rejects a release returned for the wrong tag", () =>
		Effect.gen(function* () {
			const fixture = yield* makeFixture({ tagName: "v1.2.4" });
			const error = yield* Effect.flip(download(fixture));
			assert.instanceOf(error, ReleaseContractError);
			assert.strictEqual(error.contract, "exact-tag");
		}).pipe(Effect.provide(installerLayer)),
	);

	it.effect("rejects a mutable release", () =>
		Effect.gen(function* () {
			const fixture = yield* makeFixture({ immutable: false });
			const error = yield* Effect.flip(download(fixture));
			assert.instanceOf(error, ReleaseContractError);
			assert.strictEqual(error.contract, "immutable-release");
		}).pipe(Effect.provide(installerLayer)),
	);

	it.effect.each([null, "md5:001122"])("rejects missing or malformed digest %s", (value) =>
		Effect.gen(function* () {
			const fixture = yield* makeFixture({ declaredDigest: value });
			const error = yield* Effect.flip(download(fixture));
			assert.instanceOf(error, ReleaseContractError);
			assert.strictEqual(error.contract, "sha256-digest");
		}).pipe(Effect.provide(installerLayer)),
	);

	it.effect("rejects a release without the exact asset name", () =>
		Effect.gen(function* () {
			const fixture = yield* makeFixture({ assetName: `${assetName}.wrong` });
			const error = yield* Effect.flip(download(fixture));
			assert.instanceOf(error, ReleaseContractError);
			assert.strictEqual(error.contract, "exact-asset-name");
		}).pipe(Effect.provide(installerLayer)),
	);

	it.effect("rejects bytes longer than the declared asset size", () =>
		Effect.gen(function* () {
			const fixture = yield* makeFixture({ declaredSize: defaultBytes.byteLength - 1 });
			const error = yield* Effect.flip(download(fixture));
			assert.instanceOf(error, AssetVerificationError);
			assert.strictEqual(error.kind, "size");
		}).pipe(Effect.provide(installerLayer)),
	);

	it.effect("rejects a truncated asset", () =>
		Effect.gen(function* () {
			const fixture = yield* makeFixture({ declaredSize: defaultBytes.byteLength + 1 });
			const error = yield* Effect.flip(download(fixture));
			assert.instanceOf(error, AssetVerificationError);
			assert.strictEqual(error.kind, "size");
		}).pipe(Effect.provide(installerLayer)),
	);

	it.effect("rejects a digest mismatch", () =>
		Effect.gen(function* () {
			const fixture = yield* makeFixture({
				declaredDigest: `sha256:${"0".repeat(64)}`,
			});
			const error = yield* Effect.flip(download(fixture));
			assert.instanceOf(error, AssetVerificationError);
			assert.strictEqual(error.kind, "digest");
		}).pipe(Effect.provide(installerLayer)),
	);
});

describe("embedded binary metadata", () => {
	it.effect("accepts exact release, protocol, OS, and architecture identity", () =>
		Effect.gen(function* () {
			const fs = yield* FileSystem.FileSystem;
			const path = yield* fs.makeTempFileScoped({ prefix: "nartctl-binary-" });
			const metadata = {
				format: "nartctl-binary-v2",
				name: "nartctl-host",
				version: tag,
				commit,
				protocolVersion: 5,
				os: "linux",
				arch: "amd64",
			};
			yield* fs.writeFile(
				path,
				new TextEncoder().encode(
					`ELF bytes\n${binaryMetadataMarker}${JSON.stringify(metadata)}\n`,
				),
			);
			const result = yield* verifyBinaryMetadata(path, assetName, {
				name: "nartctl-host",
				version: tag,
				commit,
				os: "linux",
				arch: "amd64",
			});
			assert.deepEqual(result, metadata);
		}).pipe(Effect.provide(installerLayer)),
	);

	it.effect("rejects mismatched platform metadata", () =>
		Effect.gen(function* () {
			const fs = yield* FileSystem.FileSystem;
			const path = yield* fs.makeTempFileScoped({ prefix: "nartctl-binary-" });
			yield* fs.writeFile(
				path,
				new TextEncoder().encode(
					`${binaryMetadataMarker}${JSON.stringify({
						format: "nartctl-binary-v2",
						name: "nartctl-host",
						version: tag,
						commit,
						protocolVersion: 5,
						os: "darwin",
						arch: "arm64",
					})}\n`,
				),
			);
			const error = yield* Effect.flip(
				verifyBinaryMetadata(path, assetName, {
					name: "nartctl-host",
					version: tag,
					commit,
					os: "linux",
					arch: "amd64",
				}),
			);
			assert.instanceOf(error, BinaryMetadataError);
			assert.include(error.detail, "os mismatch");
		}).pipe(Effect.provide(installerLayer)),
	);

	it.effect("rejects a binary without the metadata trailer", () =>
		Effect.gen(function* () {
			const fs = yield* FileSystem.FileSystem;
			const path = yield* fs.makeTempFileScoped({ prefix: "nartctl-binary-" });
			yield* fs.writeFile(path, new TextEncoder().encode("unmarked binary"));
			const error = yield* Effect.flip(
				verifyBinaryMetadata(path, assetName, {
					name: "nartctl-host",
					version: tag,
					commit,
					os: "linux",
					arch: "amd64",
				}),
			);
			assert.instanceOf(error, BinaryMetadataError);
			assert.strictEqual(error.detail, "Missing binary metadata trailer");
		}).pipe(Effect.provide(installerLayer)),
	);
});
