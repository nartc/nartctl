import { createHash } from "node:crypto";
import type { Server } from "node:http";
import { createServer } from "node:http";
import { delimiter, join } from "node:path";

import * as NodeFileSystem from "@effect/platform-node/NodeFileSystem";
import * as NodeHttpClient from "@effect/platform-node/NodeHttpClient";
import { assert, describe, layer } from "@effect/vitest";
import { ControllerConfig, NartctlCliConfig } from "@nartctl/domain";
import { Effect, FileSystem, Layer, Schema } from "effect";

import {
	executeProcess,
	installM5Release,
	M5InstallError,
	M5InstallManifest,
	type ProcessExecutor,
	RemoteCommandError,
} from "../src/index.js";

const tag = "v1.2.3";
const commit = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";
const assetName = `nartctl-controller_${tag}_darwin_arm64.tar.gz`;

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

interface ReleaseFixture {
	readonly baseUrl: URL;
	readonly requests: Array<{
		readonly authorization: string | undefined;
		readonly path: string;
	}>;
	readonly server: Server;
}

const makeReleaseFixture = (assetBytes: Uint8Array) =>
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
					const uploader = actor(baseUrl);
					response.writeHead(200, { "Content-Type": "application/json" }).end(
						JSON.stringify({
							url: new URL("repos/nartc/nartctl/releases/1", baseUrl).href,
							assets_url: new URL("repos/nartc/nartctl/releases/1/assets", baseUrl)
								.href,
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
							created_at: "2026-08-05T12:00:00Z",
							updated_at: "2026-08-05T12:00:00Z",
							published_at: "2026-08-05T12:00:00Z",
							assets: [
								{
									url: new URL("assets/1", baseUrl).href,
									id: 1,
									node_id: "RA_kwDONARTCTL",
									name: assetName,
									label: null,
									uploader,
									content_type: "application/gzip",
									state: "uploaded",
									size: assetBytes.byteLength,
									digest: digest(assetBytes),
									download_count: 0,
									created_at: "2026-08-05T12:00:00Z",
									updated_at: "2026-08-05T12:00:00Z",
									browser_download_url: new URL(`download/${assetName}`, baseUrl)
										.href,
								},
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
						.end(assetBytes);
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
				resume(Effect.succeed({ baseUrl, requests, server }));
			});
		}),
		(fixture) =>
			Effect.callback<void>((resume) => {
				fixture.server.close(() => resume(Effect.void));
			}),
	);

interface ArchiveOptions {
	readonly outsideSymlink?: boolean;
	readonly metadataCommit?: string;
}

const makeControllerArchive = Effect.fn("Test.makeControllerArchive")(function* (
	options: ArchiveOptions = {},
) {
	const fs = yield* FileSystem.FileSystem;
	const directory = yield* fs.makeTempDirectoryScoped({ prefix: "nartctl-m5-archive-" });
	const payload = join(directory, "payload");
	for (const path of [
		join(payload, "controller", "dist"),
		join(payload, "cli", "dist"),
		join(payload, "dashboard"),
	]) {
		yield* fs.makeDirectory(path, { recursive: true });
	}
	yield* fs.writeFileString(join(payload, "controller", "dist", "main.js"), "export {};\n");
	yield* fs.writeFileString(join(payload, "cli", "dist", "main.js"), "export {};\n");
	yield* fs.writeFileString(join(payload, "dashboard", "index.html"), "<!doctype html>\n");
	yield* fs.writeFileString(
		join(payload, "nartctl-release.json"),
		`${JSON.stringify({
			schemaVersion: 1,
			name: "nartctl-controller",
			version: tag,
			commit: options.metadataCommit ?? commit,
			os: "darwin",
			arch: "arm64",
		})}\n`,
	);
	if (options.outsideSymlink === true) {
		yield* fs.symlink("/etc/passwd", join(payload, "dashboard", "outside"));
	}
	const archive = join(directory, assetName);
	yield* executeProcess({
		arguments: [
			"-czf",
			archive,
			"-C",
			payload,
			"controller",
			"cli",
			"dashboard",
			"nartctl-release.json",
		],
		command: "/usr/bin/tar",
		operation: "create-test-controller-archive",
	});
	return yield* fs.readFile(archive);
});

const installerLayer = Layer.merge(NodeFileSystem.layer, NodeHttpClient.layerUndici);

const installRequest = (homeDirectory: string, fixture: ReleaseFixture) => ({
	controllerConfigPath: join(homeDirectory, "reviewed-controller.json"),
	homeDirectory,
	nodeExecutablePath: process.execPath,
	nodeVersion: "v24.18.0",
	runtimeArch: "arm64",
	runtimePlatform: "darwin",
	searchPath: `${join(homeDirectory, ".local", "bin")}${delimiter}${process.env.PATH ?? ""}`,
	source: {
		apiBaseUrl: fixture.baseUrl,
		owner: "nartc",
		repository: "nartctl",
		token: "m5-only-token",
	},
	tag,
});

const writeControllerConfig = Effect.fn("Test.writeM5ControllerConfig")(function* (
	homeDirectory: string,
) {
	const fs = yield* FileSystem.FileSystem;
	const path = join(homeDirectory, "reviewed-controller.json");
	const contents = `${JSON.stringify(
		{
			schemaVersion: 1,
			dataDirectory: join(homeDirectory, "controller-data"),
			controllerNodeId: "m5-node-id",
			agentVersion: "development",
			userApi: {
				bindAddress: "127.0.0.1",
				port: 7337,
			},
			hostSession: {
				bindAddress: "100.74.237.107",
				port: 7443,
			},
			tailscaleLocalApi: {
				sharedDirectory: join(homeDirectory, "tailscale"),
				capabilityVersion: 138,
			},
		},
		null,
		"\t",
	)}\n`;
	yield* fs.writeFileString(path, contents, { mode: 0o600 });
	yield* fs.chmod(path, 0o600);
	return { contents, path };
});

describe("M5 immutable release installation", () => {
	layer(installerLayer)((it) => {
		it.effect("installs, smoke-tests, switches, and idempotently reuses one release", () =>
			Effect.gen(function* () {
				const fs = yield* FileSystem.FileSystem;
				const archive = yield* makeControllerArchive();
				const fixture = yield* makeReleaseFixture(archive);
				const home = yield* fs.makeTempDirectoryScoped({ prefix: "nartctl-m5-home-" });
				const reviewedControllerConfig = yield* writeControllerConfig(home);
				const first = yield* installM5Release(installRequest(home, fixture));
				assert.strictEqual(first.tag, tag);
				assert.strictEqual(first.commit, commit);
				assert.strictEqual(first.previousTag, "");
				assert.strictEqual(
					yield* fs.readLink(join(home, ".local", "share", "nartctl", "current")),
					`releases/${tag}`,
				);
				const version = yield* executeProcess({
					arguments: ["--version"],
					command: first.cliLauncherPath,
					operation: "test-installed-m5-cli",
				});
				assert.strictEqual(version.stdout.trim(), tag);
				const manifestInput = yield* fs
					.readFileString(join(first.releasePath, "install-manifest.json"))
					.pipe(
						Effect.flatMap((input) =>
							Effect.try({
								try: (): unknown => JSON.parse(input),
								catch: (cause) => new Error(String(cause)),
							}),
						),
					);
				const manifest =
					yield* Schema.decodeUnknownEffect(M5InstallManifest)(manifestInput);
				assert.strictEqual(manifest.asset.digest, digest(archive));
				assert.strictEqual(manifest.node.path, process.execPath);

				const configInput = yield* fs.readFileString(first.configPath).pipe(
					Effect.flatMap((input) =>
						Effect.try({
							try: (): unknown => JSON.parse(input),
							catch: (cause) => new Error(String(cause)),
						}),
					),
				);
				const config = yield* Schema.decodeUnknownEffect(NartctlCliConfig)(configInput);
				assert.strictEqual(config.controllerBaseUrl.href, "http://127.0.0.1:7337/");
				const controllerConfigInput = yield* fs
					.readFileString(first.controllerConfigPath)
					.pipe(
						Effect.flatMap((input) =>
							Effect.try({
								try: (): unknown => JSON.parse(input),
								catch: (cause) => new Error(String(cause)),
							}),
						),
					);
				const controllerConfig =
					yield* Schema.decodeUnknownEffect(ControllerConfig)(controllerConfigInput);
				assert.strictEqual(controllerConfig.controllerNodeId, "m5-node-id");
				assert.strictEqual(
					manifest.controllerConfig.digest,
					digest(new TextEncoder().encode(reviewedControllerConfig.contents)),
				);
				const controllerLauncher = yield* fs.readFileString(first.controllerLauncherPath);
				assert.include(controllerLauncher, "NARTCTL_CONTROLLER_CONFIG=");
				assert.include(controllerLauncher, "NARTCTL_AGENT_VERSION");
				assert.include(controllerLauncher, "controller/dist/main.js");
				const second = yield* installM5Release(installRequest(home, fixture));
				assert.strictEqual(second.previousTag, tag);
				assert.isTrue(
					fixture.requests.every(
						(request) => request.authorization === "Bearer m5-only-token",
					),
				);
				const current = join(home, ".local", "share", "nartctl", "current");
				yield* fs.remove(current);
				yield* fs.symlink("releases/v1.2.3/../../escape", current);
				const invalidTarget = yield* Effect.flip(
					executeProcess({
						arguments: ["--version"],
						command: first.cliLauncherPath,
						operation: "test-invalid-m5-current-target",
					}),
				);
				assert.instanceOf(invalidTarget, RemoteCommandError);
				assert.include(invalidTarget.detail, "current release target is invalid");
			}),
		);

		it.effect("rejects an archive whose embedded identity differs from its tag", () =>
			Effect.gen(function* () {
				const fs = yield* FileSystem.FileSystem;
				const archive = yield* makeControllerArchive({ metadataCommit: "b".repeat(40) });
				const fixture = yield* makeReleaseFixture(archive);
				const home = yield* fs.makeTempDirectoryScoped({ prefix: "nartctl-m5-home-" });
				yield* writeControllerConfig(home);
				const error = yield* Effect.flip(installM5Release(installRequest(home, fixture)));
				assert.instanceOf(error, M5InstallError);
				assert.include(error.detail, "Controller archive identity mismatch");
				assert.isFalse(
					yield* fs.exists(join(home, ".local", "share", "nartctl", "current")),
				);
			}),
		);

		it.effect("rejects an archive symlink that escapes the release root", () =>
			Effect.gen(function* () {
				const fs = yield* FileSystem.FileSystem;
				const archive = yield* makeControllerArchive({ outsideSymlink: true });
				const fixture = yield* makeReleaseFixture(archive);
				const home = yield* fs.makeTempDirectoryScoped({ prefix: "nartctl-m5-home-" });
				yield* writeControllerConfig(home);
				const error = yield* Effect.flip(installM5Release(installRequest(home, fixture)));
				assert.instanceOf(error, M5InstallError);
				assert.include(error.detail, "archive symlink escaped extraction root");
			}),
		);

		it.effect("does not switch current when the candidate CLI smoke test fails", () =>
			Effect.gen(function* () {
				const fs = yield* FileSystem.FileSystem;
				const archive = yield* makeControllerArchive();
				const fixture = yield* makeReleaseFixture(archive);
				const home = yield* fs.makeTempDirectoryScoped({ prefix: "nartctl-m5-home-" });
				yield* writeControllerConfig(home);
				const installRoot = join(home, ".local", "share", "nartctl");
				yield* fs.makeDirectory(join(installRoot, "releases", "v1.2.2"), {
					recursive: true,
				});
				yield* fs.symlink("releases/v1.2.2", join(installRoot, "current"));
				const executor: ProcessExecutor = (request) =>
					request.operation === "smoke-m5-cli"
						? Effect.fail(
								RemoteCommandError.make({
									operation: request.operation,
									detail: "injected smoke failure",
								}),
							)
						: executeProcess(request);
				yield* Effect.flip(installM5Release(installRequest(home, fixture), executor));
				assert.strictEqual(
					yield* fs.readLink(join(installRoot, "current")),
					"releases/v1.2.2",
				);
			}),
		);
	});
});
