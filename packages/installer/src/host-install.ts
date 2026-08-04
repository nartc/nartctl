import { Effect, FileSystem, Schema } from "effect";
import { verifyBinaryMetadata } from "./binary-metadata.js";
import { HostInstallError } from "./errors.js";
import { downloadVerifiedReleaseAsset, type GitHubReleaseSource } from "./github-release.js";
import { executeProcess, type ProcessExecutor } from "./process.js";

const remoteStagingPath = "/var/tmp/nartctl-installer/incoming";
const remoteHelperPath = "/usr/local/libexec/nartctl-install-host";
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
		tag: Schema.String,
		previousTag: Schema.String,
		status: HostStatus,
		warnings: Schema.Array(Schema.String),
	}),
});

export interface LinuxHostInstallRequest {
	readonly host: string;
	readonly protocolVersion: number;
	readonly source: GitHubReleaseSource;
	readonly tag: string;
}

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
	if (!Number.isSafeInteger(request.protocolVersion) || request.protocolVersion <= 0) {
		return yield* HostInstallError.make({ detail: "Protocol version must be positive" });
	}
	return yield* Effect.scoped(
		Effect.gen(function* () {
			const hostAssetName = `nartctl-host_${request.tag}_linux_amd64`;
			const guestAssetName = `nartctl-guest_${request.tag}_linux_amd64`;
			const [hostAsset, guestAsset] = yield* Effect.all(
				[
					downloadVerifiedReleaseAsset(request.source, request.tag, hostAssetName),
					downloadVerifiedReleaseAsset(request.source, request.tag, guestAssetName),
				],
				{ concurrency: 2 },
			);
			if (hostAsset.commit !== guestAsset.commit || hostAsset.tag !== guestAsset.tag) {
				return yield* HostInstallError.make({
					detail: "Host and Guest assets did not resolve to the same tag commit",
				});
			}
			yield* Effect.all(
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
			const fs = yield* FileSystem.FileSystem;
			const manifestPath = yield* fs.makeTempFileScoped({ prefix: "nartctl-install-" });
			const manifest = {
				schemaVersion: 1,
				tag: hostAsset.tag,
				commit: hostAsset.commit,
				protocolVersion: request.protocolVersion,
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
			};
			yield* fs.writeFileString(manifestPath, `${JSON.stringify(manifest)}\n`);
			const knownRemoteNames = [
				hostAsset.assetName,
				guestAsset.assetName,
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
					response.result.status.build.version !== request.tag ||
					response.result.status.build.commit !== hostAsset.commit ||
					response.result.status.protocolVersion !== request.protocolVersion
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
