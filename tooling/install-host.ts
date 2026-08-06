#!/usr/bin/env node
import { fileURLToPath } from "node:url";

import * as NodeFileSystem from "@effect/platform-node/NodeFileSystem";
import * as NodeHttpClient from "@effect/platform-node/NodeHttpClient";
import * as NodeRuntime from "@effect/platform-node/NodeRuntime";
import { HostInstallError, installLinuxHostRelease } from "@nartctl/installer";
import { Effect, Layer } from "effect";

const main = Effect.fn("Installer.main")(function* () {
	const [host, tag, ...extra] = process.argv.slice(2);
	if (host === undefined || tag === undefined || extra.length > 0) {
		return yield* HostInstallError.make({
			detail: "usage: mise run install:host -- tower vX.Y.Z",
		});
	}
	if (host !== "tower") {
		return yield* HostInstallError.make({
			detail: "Phase 1 install:host supports only the configured tower Linux Host",
		});
	}
	const token = process.env.NARTCTL_GITHUB_TOKEN;
	const result = yield* installLinuxHostRelease({
		host,
		hostConfigPath: fileURLToPath(new URL("../deploy/hosts/tower/host.yaml", import.meta.url)),
		protocolVersion: 3,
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
