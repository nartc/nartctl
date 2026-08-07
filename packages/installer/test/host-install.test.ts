import { createHash } from "node:crypto";
import { chmod, readFile, writeFile } from "node:fs/promises";
import type { Server } from "node:http";
import { createServer } from "node:http";
import { join } from "node:path";

import * as NodeFileSystem from "@effect/platform-node/NodeFileSystem";
import * as NodeHttpClient from "@effect/platform-node/NodeHttpClient";
import { assert, describe, it } from "@effect/vitest";
import { Effect, FileSystem, Layer } from "effect";

import {
	binaryMetadataMarker,
	executeProcess,
	installLinuxHostRelease,
	type ProcessExecutor,
} from "../src/index.js";

const tag = "v1.2.3";
const commit = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";
const hostAssetName = `nartctl-host_${tag}_linux_amd64`;
const guestAssetName = `nartctl-guest_${tag}_linux_amd64`;
const builderAssetName = `nartctl-image-builder_${tag}_linux_amd64.oci.tar`;
const kernelAssetName = `nartctl-kernel_${tag}_linux_amd64`;
const hostConfigBytes = new TextEncoder().encode("schemaVersion: 1\nname: tower\n");

const binary = (name: "nartctl-host" | "nartctl-guest") =>
	new TextEncoder().encode(
		`ELF bytes\n${binaryMetadataMarker}${JSON.stringify({
			format: "nartctl-binary-v2",
			name,
			version: tag,
			commit,
			protocolVersion: 1,
			os: "linux",
			arch: "amd64",
		})}\n`,
	);

const hostBytes = binary("nartctl-host");
const guestBytes = binary("nartctl-guest");
const builderBytes = new TextEncoder().encode("fixture image-builder archive");
const kernelBytes = new TextEncoder().encode("fixture Firecracker kernel");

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

const releaseAsset = (baseUrl: URL, id: number, name: string, bytes: Uint8Array) => ({
	url: new URL(`assets/${id}`, baseUrl).href,
	id,
	node_id: `RA_kwDONARTCTL${id}`,
	name,
	label: null,
	uploader: actor(baseUrl),
	content_type: "application/octet-stream",
	state: "uploaded",
	size: bytes.byteLength,
	digest: digest(bytes),
	download_count: 0,
	created_at: "2026-08-04T12:00:00Z",
	updated_at: "2026-08-04T12:00:00Z",
	browser_download_url: new URL(`download/${name}`, baseUrl).href,
});

interface ReleaseFixture {
	readonly baseUrl: URL;
	readonly server: Server;
}

const makeReleaseFixture = Effect.acquireRelease(
	Effect.callback<ReleaseFixture, Error>((resume) => {
		let baseUrl: URL | undefined;
		const server = createServer((request, response) => {
			if (baseUrl === undefined) {
				response.writeHead(503).end();
				return;
			}
			if (request.url === `/repos/nartc/nartctl/releases/tags/${tag}`) {
				const uploader = actor(baseUrl);
				response.writeHead(200, { "Content-Type": "application/json" }).end(
					JSON.stringify({
						url: new URL("repos/nartc/nartctl/releases/1", baseUrl).href,
						assets_url: new URL("repos/nartc/nartctl/releases/1/assets", baseUrl).href,
						upload_url: `${new URL("repos/nartc/nartctl/releases/1/assets", baseUrl).href}{?name,label}`,
						html_url: new URL(`nartc/nartctl/releases/tag/${tag}`, baseUrl).href,
						id: 1,
						author: uploader,
						node_id: "RE_kwDONARTCTL",
						tag_name: tag,
						target_commitish: "main",
						name: tag,
						draft: false,
						immutable: true,
						prerelease: false,
						created_at: "2026-08-04T12:00:00Z",
						updated_at: "2026-08-04T12:00:00Z",
						published_at: "2026-08-04T12:00:00Z",
						assets: [
							releaseAsset(baseUrl, 1, hostAssetName, hostBytes),
							releaseAsset(baseUrl, 2, guestAssetName, guestBytes),
							releaseAsset(baseUrl, 3, builderAssetName, builderBytes),
							releaseAsset(baseUrl, 4, kernelAssetName, kernelBytes),
						],
						tarball_url: null,
						zipball_url: null,
						body: null,
					}),
				);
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
							url: new URL(`repos/nartc/nartctl/git/commits/${commit}`, baseUrl).href,
						},
					}),
				);
				return;
			}
			if (
				request.url === "/assets/1" ||
				request.url === "/assets/2" ||
				request.url === "/assets/3" ||
				request.url === "/assets/4"
			) {
				response
					.writeHead(200, { "Content-Type": "application/octet-stream" })
					.end(
						request.url === "/assets/1"
							? hostBytes
							: request.url === "/assets/2"
								? guestBytes
								: request.url === "/assets/3"
									? builderBytes
									: kernelBytes,
					);
				return;
			}
			response.writeHead(404).end();
		});
		server.once("error", (error) => resume(Effect.fail(error)));
		server.listen(0, "127.0.0.1", () => {
			const address = server.address();
			if (address === null || typeof address === "string") {
				resume(Effect.fail(new Error("release fixture did not bind")));
				return;
			}
			baseUrl = new URL(`http://127.0.0.1:${address.port}/`);
			resume(Effect.succeed({ baseUrl, server }));
		});
	}),
	(fixture) =>
		Effect.callback<void>((resume) => {
			fixture.server.close(() => resume(Effect.void));
		}),
);

const sshScript = `#!/usr/bin/env node
const fs = require("node:fs");
const path = require("node:path");
const args = process.argv.slice(2);
const command = args.at(-1);
fs.appendFileSync(process.env.NARTCTL_FIXTURE_LOG, JSON.stringify({kind:"ssh", args, githubToken:process.env.GITHUB_TOKEN}) + "\\n");
const root = process.env.NARTCTL_FIXTURE_REMOTE;
if (command.startsWith("test -d ")) {
  if (fs.readdirSync(root).length !== 0) process.exit(1);
} else if (command.startsWith("sudo -n ")) {
  const names = fs.readdirSync(root).sort();
  if (JSON.stringify(names) !== JSON.stringify(["host.yaml", "install-manifest.json", "${builderAssetName}", "${guestAssetName}", "${hostAssetName}", "${kernelAssetName}"].sort())) process.exit(2);
  const config = fs.readFileSync(path.join(root, "host.yaml"));
  const manifest = JSON.parse(fs.readFileSync(path.join(root, "install-manifest.json"), "utf8"));
  const configDigest = "sha256:" + require("node:crypto").createHash("sha256").update(config).digest("hex");
  if (manifest.schemaVersion !== 4 || manifest.protocolVersion !== 1 || manifest.builder.fileName !== "${builderAssetName}" || manifest.kernel.fileName !== "${kernelAssetName}" || manifest.config.fileName !== "host.yaml" || manifest.config.size !== config.length || manifest.config.digest !== configDigest) process.exit(4);
  process.stdout.write(process.env.NARTCTL_FIXTURE_RESPONSE);
} else if (command.startsWith("rm -f -- ")) {
  for (const name of fs.readdirSync(root)) fs.rmSync(path.join(root, name));
} else {
  process.exit(3);
}
`;

const scpScript = `#!/usr/bin/env node
const fs = require("node:fs");
const path = require("node:path");
const args = process.argv.slice(2);
fs.appendFileSync(process.env.NARTCTL_FIXTURE_LOG, JSON.stringify({kind:"scp", args, githubToken:process.env.GITHUB_TOKEN}) + "\\n");
const local = args.at(-2);
const destination = args.at(-1);
fs.copyFileSync(local, path.join(process.env.NARTCTL_FIXTURE_REMOTE, path.basename(destination)));
`;

const installerLayer = Layer.merge(NodeFileSystem.layer, NodeHttpClient.layerUndici);

describe("Host release installation over SSH", () => {
	it.effect(
		"stages verified assets through real bounded child processes without forwarding tokens",
		() =>
			Effect.gen(function* () {
				const fs = yield* FileSystem.FileSystem;
				const fixture = yield* makeReleaseFixture;
				const directory = yield* fs.makeTempDirectoryScoped({
					prefix: "nartctl-ssh-fixture-",
				});
				const remote = join(directory, "remote");
				const hostConfigPath = join(directory, "host.yaml");
				const log = join(directory, "commands.jsonl");
				const sshPath = join(directory, "ssh");
				const scpPath = join(directory, "scp");
				yield* fs.makeDirectory(remote);
				yield* fs.writeFile(hostConfigPath, hostConfigBytes);
				yield* Effect.promise(() => writeFile(sshPath, sshScript));
				yield* Effect.promise(() => writeFile(scpPath, scpScript));
				yield* Effect.promise(() => chmod(sshPath, 0o700));
				yield* Effect.promise(() => chmod(scpPath, 0o700));
				const helperResponse = JSON.stringify({
					schemaVersion: 1,
					result: {
						builderImageId: `sha256:${"3".repeat(64)}`,
						configDigest: digest(hostConfigBytes),
						tag,
						previousTag: "",
						status: {
							schemaVersion: 1,
							build: {
								name: "nartctl-host",
								version: tag,
								commit,
								buildTime: "2026-08-04T12:00:00Z",
								os: "linux",
								arch: "amd64",
							},
							protocolVersion: 1,
							pid: 123,
							ready: true,
						},
						warnings: [],
					},
				});
				const executor: ProcessExecutor = (request) =>
					executeProcess({
						...request,
						command: request.command === "ssh" ? sshPath : scpPath,
						environment: {
							...request.environment,
							GITHUB_TOKEN: "must-not-reach-child",
							NARTCTL_FIXTURE_LOG: log,
							NARTCTL_FIXTURE_REMOTE: remote,
							NARTCTL_FIXTURE_RESPONSE: helperResponse,
						},
					});
				const result = yield* installLinuxHostRelease(
					{
						host: "tower",
						hostConfigPath,
						source: {
							apiBaseUrl: fixture.baseUrl,
							owner: "nartc",
							repository: "nartctl",
							token: "m5-only-token",
						},
						tag,
					},
					executor,
				);
				assert.strictEqual(result.tag, tag);
				assert.strictEqual(result.status.build.commit, commit);
				const records = (yield* Effect.promise(() => readFile(log, "utf8")))
					.trim()
					.split("\n")
					.map((line) => JSON.parse(line) as { kind: string; githubToken?: string });
				assert.deepEqual(
					records.map((record) => record.kind),
					["ssh", "scp", "scp", "scp", "scp", "scp", "scp", "ssh", "ssh"],
				);
				assert.isTrue(records.every((record) => record.githubToken === undefined));
				assert.deepEqual(yield* fs.readDirectory(remote), []);
			}).pipe(Effect.provide(installerLayer)),
	);
});
