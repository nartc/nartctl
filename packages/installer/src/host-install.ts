import { createHash } from "node:crypto";

import { Effect, FileSystem, Schema } from "effect";
import { verifyBinaryMetadata } from "./binary-metadata.js";
import { HostInstallError } from "./errors.js";
import { downloadVerifiedReleaseAsset, type GitHubReleaseSource } from "./github-release.js";
import { executeProcess, type ProcessExecutor } from "./process.js";

const remoteStagingPath = "/var/tmp/nartctl-installer/incoming";
const remoteHelperPath = "/usr/local/libexec/nartctl-install-host";
const hostConfigFileName = "host.yaml";
const installManifestSchemaVersion = 5;
const maximumHostConfigBytes = 1024 * 1024;
const hostNamePattern = /^[a-zA-Z0-9._-]+$/;

const HostStatus = Schema.Struct({
	schemaVersion: Schema.Literal(1),
	build: Schema.Struct({
		name: Schema.Literal("nartctl-host"),
		version: Schema.String,
		commit: Schema.String,
		buildTime: Schema.String,
		os: Schema.Literal("linux"),
		arch: Schema.Literal("amd64"),
	}),
	protocolVersion: Schema.Number,
	pid: Schema.Number,
	ready: Schema.Literal(true),
});

const RemoteInstallResponse = Schema.Struct({
	schemaVersion: Schema.Literal(1),
	result: Schema.Struct({
		builderImageId: Schema.String.check(Schema.isPattern(/^sha256:[0-9a-f]{64}$/)),
		configDigest: Schema.String.check(Schema.isPattern(/^sha256:[0-9a-f]{64}$/)),
		tag: Schema.String,
		previousTag: Schema.String,
		status: HostStatus,
		warnings: Schema.Array(Schema.String),
	}),
});

export interface LinuxHostInstallRequest {
	readonly host: string;
	readonly hostConfigPath: string;
	readonly source: GitHubReleaseSource;
	readonly tag: string;
}

const prepareHostConfig = Effect.fn("Installer.prepareHostConfig")(function* (path: string) {
	const fs = yield* FileSystem.FileSystem;
	const info = yield* fs
		.stat(path)
		.pipe(
			Effect.mapError((error) =>
				HostInstallError.make({ detail: `Inspect Host configuration: ${String(error)}` }),
			),
		);
	const size = Number(info.size);
	if (info.type !== "File") {
		return yield* HostInstallError.make({
			detail: "Host configuration source is not a regular file",
		});
	}
	if (!Number.isSafeInteger(size) || size <= 0 || size > maximumHostConfigBytes) {
		return yield* HostInstallError.make({
			detail: `Host configuration size ${size} is outside the allowed bound`,
		});
	}
	if ((info.mode & 0o022) !== 0) {
		return yield* HostInstallError.make({
			detail: "Host configuration source is group- or world-writable",
		});
	}
	const contents = yield* fs
		.readFile(path)
		.pipe(
			Effect.mapError((error) =>
				HostInstallError.make({ detail: `Read Host configuration: ${String(error)}` }),
			),
		);
	if (contents.byteLength !== size) {
		return yield* HostInstallError.make({
			detail: "Host configuration changed while it was being staged",
		});
	}
	const stagedPath = yield* fs.makeTempFileScoped({ prefix: "nartctl-host-config-" });
	yield* fs.writeFile(stagedPath, contents);
	return {
		digest: `sha256:${createHash("sha256").update(contents).digest("hex")}`,
		fileName: hostConfigFileName,
		path: stagedPath,
		size,
	};
});

const sshOptions = [
	"-o",
	"BatchMode=yes",
	"-o",
	"ClearAllForwardings=yes",
	"-o",
	"ForwardAgent=no",
	"-o",
	"PermitLocalCommand=no",
] as const;

const ssh = (executor: ProcessExecutor, host: string, operation: string, remoteCommand: string) =>
	executor({
		arguments: [...sshOptions, "--", host, remoteCommand],
		command: "ssh",
		operation,
	});

const scp = (
	executor: ProcessExecutor,
	host: string,
	operation: string,
	localPath: string,
	remoteName: string,
) =>
	executor({
		arguments: [...sshOptions, "--", localPath, `${host}:${remoteStagingPath}/${remoteName}`],
		command: "scp",
		operation,
	});

export const installLinuxHostRelease = Effect.fn("Installer.installLinuxHostRelease")(function* (
	request: LinuxHostInstallRequest,
	executor: ProcessExecutor = executeProcess,
) {
	if (!hostNamePattern.test(request.host)) {
		return yield* HostInstallError.make({ detail: `Invalid SSH Host ${request.host}` });
	}
	return yield* Effect.scoped(
		Effect.gen(function* () {
			const hostConfig = yield* prepareHostConfig(request.hostConfigPath);
			const hostAssetName = `nartctl-host_${request.tag}_linux_amd64`;
			const guestAssetName = `nartctl-guest_${request.tag}_linux_amd64`;
			const builderAssetName = `nartctl-image-builder_${request.tag}_linux_amd64.oci.tar`;
			const kernelAssetName = `nartctl-kernel_${request.tag}_linux_amd64`;
			const [hostAsset, guestAsset, builderAsset, kernelAsset] = yield* Effect.all(
				[
					downloadVerifiedReleaseAsset(request.source, request.tag, hostAssetName),
					downloadVerifiedReleaseAsset(request.source, request.tag, guestAssetName),
					downloadVerifiedReleaseAsset(request.source, request.tag, builderAssetName),
					downloadVerifiedReleaseAsset(request.source, request.tag, kernelAssetName),
				],
				{ concurrency: 4 },
			);
			if (
				hostAsset.commit !== guestAsset.commit ||
				hostAsset.commit !== builderAsset.commit ||
				hostAsset.commit !== kernelAsset.commit ||
				hostAsset.tag !== guestAsset.tag ||
				hostAsset.tag !== builderAsset.tag ||
				hostAsset.tag !== kernelAsset.tag
			) {
				return yield* HostInstallError.make({
					detail: "Host, Guest, image-builder, and kernel assets did not resolve to the same tag commit",
				});
			}
			const [hostMetadata, guestMetadata] = yield* Effect.all(
				[
					verifyBinaryMetadata(hostAsset.path, hostAsset.assetName, {
						name: "nartctl-host",
						version: hostAsset.tag,
						commit: hostAsset.commit,
						os: "linux",
						arch: "amd64",
					}),
					verifyBinaryMetadata(guestAsset.path, guestAsset.assetName, {
						name: "nartctl-guest",
						version: guestAsset.tag,
						commit: guestAsset.commit,
						os: "linux",
						arch: "amd64",
					}),
				],
				{ concurrency: 2 },
			);
			if (hostMetadata.protocolVersion !== guestMetadata.protocolVersion) {
				return yield* HostInstallError.make({
					detail: "Host and Guest binary protocol versions do not match",
				});
			}
			const protocolVersion = hostMetadata.protocolVersion;
			const fs = yield* FileSystem.FileSystem;
			const manifestPath = yield* fs.makeTempFileScoped({ prefix: "nartctl-install-" });
			const manifest = {
				schemaVersion: installManifestSchemaVersion,
				tag: hostAsset.tag,
				commit: hostAsset.commit,
				protocolVersion,
				config: {
					fileName: hostConfig.fileName,
					size: hostConfig.size,
					digest: hostConfig.digest,
				},
				host: {
					fileName: hostAsset.assetName,
					size: hostAsset.size,
					digest: hostAsset.digest,
				},
				guest: {
					fileName: guestAsset.assetName,
					size: guestAsset.size,
					digest: guestAsset.digest,
				},
				builder: {
					fileName: builderAsset.assetName,
					size: builderAsset.size,
					digest: builderAsset.digest,
				},
				kernel: {
					fileName: kernelAsset.assetName,
					size: kernelAsset.size,
					digest: kernelAsset.digest,
				},
			};
			yield* fs.writeFileString(manifestPath, `${JSON.stringify(manifest)}\n`);
			const knownRemoteNames = [
				hostAsset.assetName,
				guestAsset.assetName,
				builderAsset.assetName,
				kernelAsset.assetName,
				hostConfig.fileName,
				"install-manifest.json",
			];
			const cleanup = ssh(
				executor,
				request.host,
				"clean-installer-staging",
				`rm -f -- ${knownRemoteNames.map((name) => `${remoteStagingPath}/${name}`).join(" ")}`,
			).pipe(Effect.ignore);
			let stagingStarted = false;
			return yield* Effect.gen(function* () {
				yield* ssh(
					executor,
					request.host,
					"check-installer-staging",
					`test -d ${remoteStagingPath} && test -z "$(find ${remoteStagingPath} -mindepth 1 -maxdepth 1 -print -quit)"`,
				);
				stagingStarted = true;
				yield* scp(
					executor,
					request.host,
					"stage-host-asset",
					hostAsset.path,
					hostAsset.assetName,
				);
				yield* scp(
					executor,
					request.host,
					"stage-guest-asset",
					guestAsset.path,
					guestAsset.assetName,
				);
				yield* scp(
					executor,
					request.host,
					"stage-image-builder-asset",
					builderAsset.path,
					builderAsset.assetName,
				);
				yield* scp(
					executor,
					request.host,
					"stage-kernel-asset",
					kernelAsset.path,
					kernelAsset.assetName,
				);
				yield* scp(
					executor,
					request.host,
					"stage-host-config",
					hostConfig.path,
					hostConfig.fileName,
				);
				yield* scp(
					executor,
					request.host,
					"stage-install-manifest",
					manifestPath,
					"install-manifest.json",
				);
				const output = yield* ssh(
					executor,
					request.host,
					"activate-host-release",
					`sudo -n ${remoteHelperPath}`,
				);
				const response = yield* Effect.try({
					try: () => JSON.parse(output.stdout) as unknown,
					catch: (error) =>
						HostInstallError.make({ detail: `Invalid helper JSON: ${error}` }),
				}).pipe(
					Effect.flatMap((value) =>
						Schema.decodeUnknownEffect(RemoteInstallResponse)(value, {
							onExcessProperty: "error",
						}).pipe(
							Effect.mapError((error) =>
								HostInstallError.make({ detail: error.message }),
							),
						),
					),
				);
				if (
					response.result.tag !== request.tag ||
					response.result.configDigest !== hostConfig.digest ||
					response.result.status.build.version !== request.tag ||
					response.result.status.build.commit !== hostAsset.commit ||
					response.result.status.protocolVersion !== protocolVersion
				) {
					return yield* HostInstallError.make({
						detail: "Remote helper returned an incompatible activation result",
					});
				}
				return response.result;
			}).pipe(
				Effect.ensuring(Effect.suspend(() => (stagingStarted ? cleanup : Effect.void))),
			);
		}),
	);
});
