#!/usr/bin/env node
import { homedir } from "node:os";
import { fileURLToPath } from "node:url";

import * as NodeFileSystem from "@effect/platform-node/NodeFileSystem";
import * as NodeHttpClient from "@effect/platform-node/NodeHttpClient";
import * as NodeRuntime from "@effect/platform-node/NodeRuntime";
import { installM5Release, M5InstallError } from "@nartctl/installer";
import { Effect, Layer } from "effect";

const main = Effect.fn("Installer.main")(function* () {
	const [tag, ...extra] = process.argv.slice(2);
	if (tag === undefined || extra.length > 0) {
		return yield* M5InstallError.make({
			detail: "usage: mise run install:m5 -- vX.Y.Z",
		});
	}
	const token = process.env.NARTCTL_GITHUB_TOKEN;
	const result = yield* installM5Release({
		controllerConfigPath: fileURLToPath(
			new URL("../deploy/controller/m5/controller.json", import.meta.url),
		),
		homeDirectory: homedir(),
		nodeExecutablePath: process.execPath,
		nodeVersion: process.version,
		runtimeArch: process.arch,
		runtimePlatform: process.platform,
		searchPath: process.env.PATH ?? "",
		source: {
			apiBaseUrl: new URL("https://api.github.com/"),
			owner: "nartc",
			repository: "nartctl",
			...(token === undefined ? {} : { token }),
		},
		tag,
	});
	process.stdout.write(`${JSON.stringify(result)}\n`);
});

const installerLayer = Layer.merge(NodeFileSystem.layer, NodeHttpClient.layerUndici);

const reportInstallerError = <E>(error: E) =>
	Effect.sync(() => {
		process.stderr.write(`${JSON.stringify(error)}\n`);
	});

main().pipe(
	Effect.provide(installerLayer),
	Effect.tapError(reportInstallerError),
	NodeRuntime.runMain,
);
