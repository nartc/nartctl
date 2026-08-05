import { createHash, randomUUID } from "node:crypto";
import { lstat, readdir, realpath } from "node:fs/promises";
import { delimiter, dirname, isAbsolute, join, relative, sep } from "node:path";

import { ControllerConfig, NartctlCliConfig } from "@nartctl/domain";
import { Effect, FileSystem, Schema } from "effect";

import { M5InstallError } from "./errors.js";
import {
	downloadVerifiedReleaseAsset,
	GitCommit,
	type GitHubReleaseSource,
	ReleaseTag,
	Sha256Digest,
} from "./github-release.js";
import { executeProcess, type ProcessExecutor } from "./process.js";

const controllerAssetPlatform = "darwin_arm64";
const maximumExtractedEntries = 100_000;
const controllerEntry = "controller/dist/main.js";
const cliEntry = "cli/dist/main.js";
const dashboardEntry = "dashboard/index.html";
const releaseMetadataEntry = "nartctl-release.json";
const maximumControllerConfigBytes = 1024 * 1024;

export class ControllerReleaseMetadata extends Schema.Class<ControllerReleaseMetadata>(
	"ControllerReleaseMetadata",
)({
	schemaVersion: Schema.Literal(1),
	name: Schema.Literal("nartctl-controller"),
	version: ReleaseTag,
	commit: GitCommit,
	os: Schema.Literal("darwin"),
	arch: Schema.Literal("arm64"),
}) {}

export class M5InstallManifest extends Schema.Class<M5InstallManifest>("M5InstallManifest")({
	schemaVersion: Schema.Literal(1),
	tag: ReleaseTag,
	commit: GitCommit,
	asset: Schema.Struct({
		name: Schema.NonEmptyString,
		size: Schema.Number.check(Schema.isInt(), Schema.isGreaterThan(0)),
		digest: Sha256Digest,
	}),
	node: Schema.Struct({
		path: Schema.NonEmptyString,
		version: Schema.String.check(Schema.isPattern(/^v24\.\d+\.\d+$/)),
	}),
	controllerConfig: Schema.Struct({
		size: Schema.Number.check(Schema.isInt(), Schema.isGreaterThan(0)),
		digest: Sha256Digest,
	}),
}) {}

export interface M5InstallRequest {
	readonly controllerConfigPath: string;
	readonly homeDirectory: string;
	readonly nodeExecutablePath: string;
	readonly nodeVersion: string;
	readonly runtimeArch: string;
	readonly runtimePlatform: string;
	readonly searchPath: string;
	readonly source: GitHubReleaseSource;
	readonly tag: string;
}

interface M5InstallPaths {
	readonly config: string;
	readonly configDirectory: string;
	readonly controllerConfig: string;
	readonly controllerLauncher: string;
	readonly current: string;
	readonly installRoot: string;
	readonly launcher: string;
	readonly localBin: string;
	readonly release: string;
	readonly releases: string;
}

interface PathInspection {
	readonly mode: number;
	readonly type: "directory" | "file" | "other" | "symlink";
}

const fail = (detail: string): M5InstallError => M5InstallError.make({ detail });

const mapFileSystemError = (operation: string) =>
	Effect.mapError((error) => fail(`${operation}: ${String(error)}`));

const inspectPath = Effect.fn("Installer.inspectM5Path")(function* (path: string) {
	return yield* Effect.tryPromise({
		try: () => lstat(path),
		catch: (cause) => fail(`Inspect ${path}: ${String(cause)}`),
	}).pipe(
		Effect.map(
			(info): PathInspection => ({
				mode: info.mode,
				type: info.isDirectory()
					? "directory"
					: info.isFile()
						? "file"
						: info.isSymbolicLink()
							? "symlink"
							: "other",
			}),
		),
	);
});

const pathExists = Effect.fn("Installer.m5PathExists")(function* (path: string) {
	const fs = yield* FileSystem.FileSystem;
	return yield* fs.exists(path).pipe(mapFileSystemError(`Check ${path}`));
});

const ensureRegularFile = Effect.fn("Installer.ensureM5RegularFile")(function* (path: string) {
	const inspection = yield* inspectPath(path);
	if (inspection.type !== "file") {
		return yield* fail(`${path} is not a regular file`);
	}
	return inspection;
});

const parseJson = Effect.fn("Installer.parseM5Json")(function* (label: string, input: string) {
	return yield* Effect.try({
		try: (): unknown => JSON.parse(input),
		catch: (cause) => fail(`Parse ${label}: ${String(cause)}`),
	});
});

const readDecodedJson = Effect.fn("Installer.readM5DecodedJson")(function* <
	S extends Schema.Constraint,
>(path: string, schema: S) {
	const fs = yield* FileSystem.FileSystem;
	yield* ensureRegularFile(path);
	const encoded = yield* fs.readFileString(path).pipe(mapFileSystemError(`Read ${path}`));
	const input = yield* parseJson(path, encoded);
	return yield* Schema.decodeUnknownEffect(schema)(input, { onExcessProperty: "error" }).pipe(
		Effect.mapError((error) => fail(`Decode ${path}: ${error.message}`)),
	);
});

const isWithin = (root: string, path: string): boolean => {
	const fromRoot = relative(root, path);
	return (
		fromRoot === "" ||
		(!fromRoot.startsWith(`..${sep}`) && fromRoot !== ".." && !isAbsolute(fromRoot))
	);
};

const inspectExtractedTree = Effect.fn("Installer.inspectM5ExtractedTree")(function* (
	root: string,
) {
	return yield* Effect.tryPromise({
		try: async () => {
			let count = 0;
			const visit = async (directory: string): Promise<void> => {
				const entries = await readdir(directory, { withFileTypes: true });
				for (const entry of entries) {
					count += 1;
					if (count > maximumExtractedEntries) {
						throw new Error(
							`archive contains more than ${maximumExtractedEntries} entries`,
						);
					}
					const path = join(directory, entry.name);
					if (!isWithin(root, path)) {
						throw new Error(`archive entry escaped extraction root: ${path}`);
					}
					if (entry.isDirectory()) {
						await visit(path);
						continue;
					}
					if (entry.isFile()) continue;
					if (entry.isSymbolicLink()) {
						const resolved = await realpath(path);
						if (!isWithin(root, resolved)) {
							throw new Error(`archive symlink escaped extraction root: ${path}`);
						}
						continue;
					}
					throw new Error(`archive contains unsupported entry type: ${path}`);
				}
			};
			await visit(root);
			return count;
		},
		catch: (cause) => fail(`Inspect Controller archive: ${String(cause)}`),
	});
});

const validateArchivePayload = Effect.fn("Installer.validateM5ArchivePayload")(function* (
	root: string,
	tag: typeof ReleaseTag.Type,
	commit: typeof GitCommit.Type,
) {
	const topLevel = yield* Effect.tryPromise({
		try: () => readdir(root),
		catch: (cause) => fail(`List Controller archive: ${String(cause)}`),
	});
	const expected = ["cli", "controller", "dashboard", releaseMetadataEntry];
	if (JSON.stringify(topLevel.sort()) !== JSON.stringify(expected)) {
		return yield* fail(`Controller archive root must contain exactly ${expected.join(", ")}`);
	}
	yield* inspectExtractedTree(root);
	for (const entry of [controllerEntry, cliEntry, dashboardEntry, releaseMetadataEntry]) {
		yield* ensureRegularFile(join(root, entry));
	}
	const metadata = yield* readDecodedJson(
		join(root, releaseMetadataEntry),
		ControllerReleaseMetadata,
	);
	if (metadata.version !== tag || metadata.commit !== commit) {
		return yield* fail(
			`Controller archive identity mismatch: expected ${tag}@${commit}, received ${metadata.version}@${metadata.commit}`,
		);
	}
});

const validateRuntime = Effect.fn("Installer.validateM5Runtime")(function* (
	request: M5InstallRequest,
	paths: M5InstallPaths,
) {
	if (request.runtimePlatform !== "darwin" || request.runtimeArch !== "arm64") {
		return yield* fail(
			`install:m5 requires darwin/arm64, received ${request.runtimePlatform}/${request.runtimeArch}`,
		);
	}
	if (
		!isAbsolute(request.controllerConfigPath) ||
		!isAbsolute(request.homeDirectory) ||
		!isAbsolute(request.nodeExecutablePath)
	) {
		return yield* fail(
			"M5 Controller config, home directory, and Node executable paths must be absolute",
		);
	}
	if (!/^v24\.\d+\.\d+$/.test(request.nodeVersion)) {
		return yield* fail(
			`install:m5 requires the pinned Node 24 runtime, received ${request.nodeVersion}`,
		);
	}
	const node = yield* ensureRegularFile(request.nodeExecutablePath);
	if ((node.mode & 0o111) === 0) {
		return yield* fail(`Pinned Node runtime is not executable: ${request.nodeExecutablePath}`);
	}
	const pathEntries = request.searchPath.split(delimiter).filter((entry) => entry.length > 0);
	if (!pathEntries.includes(paths.localBin)) {
		return yield* fail(
			`${paths.localBin} is not on PATH; add it to the shell environment used by Pi before installing`,
		);
	}
});

const makePaths = (homeDirectory: string, tag: typeof ReleaseTag.Type): M5InstallPaths => {
	const installRoot = join(homeDirectory, ".local", "share", "nartctl");
	const releases = join(installRoot, "releases");
	const localBin = join(homeDirectory, ".local", "bin");
	const configDirectory = join(homeDirectory, ".config", "nartctl");
	return {
		config: join(configDirectory, "config.json"),
		configDirectory,
		controllerConfig: join(configDirectory, "controller.json"),
		controllerLauncher: join(localBin, "nartctl-controller"),
		current: join(installRoot, "current"),
		installRoot,
		launcher: join(localBin, "nartctl"),
		localBin,
		release: join(releases, tag),
		releases,
	};
};

const prepareControllerConfig = Effect.fn("Installer.prepareM5ControllerConfig")(function* (
	path: string,
) {
	const fs = yield* FileSystem.FileSystem;
	const info = yield* ensureRegularFile(path);
	const size = Number((yield* fs.stat(path).pipe(mapFileSystemError(`Inspect ${path}`))).size);
	if ((info.mode & 0o022) !== 0) {
		return yield* fail("Controller configuration source is group- or world-writable");
	}
	if (!Number.isSafeInteger(size) || size <= 0 || size > maximumControllerConfigBytes) {
		return yield* fail(`Controller configuration size ${size} is outside the allowed bound`);
	}
	const contents = yield* fs.readFile(path).pipe(mapFileSystemError(`Read ${path}`));
	if (contents.byteLength !== size) {
		return yield* fail("Controller configuration changed while it was being staged");
	}
	const encoded = yield* Effect.try({
		try: () => new TextDecoder("utf-8", { fatal: true }).decode(contents),
		catch: (cause) => fail(`Decode Controller configuration text: ${String(cause)}`),
	});
	const input = yield* parseJson(path, encoded);
	const config = yield* Schema.decodeUnknownEffect(ControllerConfig)(input, {
		onExcessProperty: "error",
	}).pipe(
		Effect.mapError((error) =>
			fail(`Decode Controller configuration ${path}: ${error.message}`),
		),
	);
	if (!isAbsolute(config.dataDirectory)) {
		return yield* fail("Controller dataDirectory must be absolute");
	}
	if (!isAbsolute(config.tailscaleLocalApi.sharedDirectory)) {
		return yield* fail("Tailscale LocalAPI sharedDirectory must be absolute");
	}
	return {
		contents: encoded,
		digest: `sha256:${createHash("sha256").update(contents).digest("hex")}`,
		size,
	};
});

const shellQuote = (value: string): string => `'${value.replaceAll("'", `'"'"'`)}'`;

const currentReleaseSelection = (paths: M5InstallPaths): ReadonlyArray<string> => [
	`target=$(/usr/bin/readlink ${shellQuote(paths.current)}) || {`,
	`\tprintf '%s\\n' 'nartctl is not installed: missing current release' >&2`,
	"\texit 1",
	"}",
	`if ! "$node" -e 'process.exit(new RegExp("^releases/v(0|[1-9][0-9]*)[.](0|[1-9][0-9]*)[.](0|[1-9][0-9]*)$").test(process.argv[1]) ? 0 : 1)' "$target"; then`,
	`\tprintf '%s\\n' 'nartctl current release target is invalid' >&2`,
	"\texit 1",
	"fi",
	`release=${shellQuote(paths.installRoot)}/"$target"`,
];

const launcherContents = (
	paths: M5InstallPaths,
	nodeExecutablePath: string,
	fixedRelease?: string,
): string => {
	const releaseSelection =
		fixedRelease === undefined
			? currentReleaseSelection(paths)
			: [`release=${shellQuote(fixedRelease)}`];
	return [
		"#!/bin/sh",
		"set -eu",
		`node=${shellQuote(nodeExecutablePath)}`,
		'if [ ! -x "$node" ]; then',
		`\tprintf '%s\\n' 'nartctl pinned Node runtime is missing; restore the nartctl checkout, run mise install, then rerun mise run install:m5 -- <installed-tag>' >&2`,
		"\texit 1",
		"fi",
		...releaseSelection,
		'tag=$(/usr/bin/basename "$release")',
		'if [ "$#" -eq 1 ] && [ "$1" = "--version" ]; then',
		`\texec "$node" -e 'process.stdout.write(process.argv[1] + "\\n")' "$tag"`,
		"fi",
		`exec "$node" "$release/${cliEntry}" "$@"`,
		"",
	].join("\n");
};

const controllerLauncherContents = (paths: M5InstallPaths, nodeExecutablePath: string): string =>
	[
		"#!/bin/sh",
		"set -eu",
		`node=${shellQuote(nodeExecutablePath)}`,
		'if [ ! -x "$node" ]; then',
		`\tprintf '%s\\n' 'nartctl pinned Node runtime is missing; restore the nartctl checkout, run mise install, then rerun mise run install:m5 -- <installed-tag>' >&2`,
		"\texit 1",
		"fi",
		...currentReleaseSelection(paths),
		'tag=$(/usr/bin/basename "$release")',
		`NARTCTL_CONTROLLER_CONFIG=${shellQuote(paths.controllerConfig)}`,
		"export NARTCTL_CONTROLLER_CONFIG",
		'NARTCTL_AGENT_VERSION="$tag"',
		"export NARTCTL_AGENT_VERSION",
		`exec "$node" "$release/${controllerEntry}" "$@"`,
		"",
	].join("\n");

const writeAtomicFile = Effect.fn("Installer.writeM5AtomicFile")(function* (
	path: string,
	contents: string,
	mode: number,
) {
	const fs = yield* FileSystem.FileSystem;
	const temporary = join(dirname(path), `.${randomUUID()}.tmp`);
	return yield* Effect.gen(function* () {
		yield* fs
			.writeFileString(temporary, contents, { flag: "wx", mode })
			.pipe(mapFileSystemError(`Write ${temporary}`));
		yield* fs.chmod(temporary, mode).pipe(mapFileSystemError(`Set mode on ${temporary}`));
		yield* fs.rename(temporary, path).pipe(mapFileSystemError(`Activate ${path}`));
	}).pipe(Effect.ensuring(fs.remove(temporary, { force: true }).pipe(Effect.ignore)));
});

const ensureCliConfig = Effect.fn("Installer.ensureM5CliConfig")(function* (path: string) {
	if (yield* pathExists(path)) {
		const info = yield* ensureRegularFile(path);
		if ((info.mode & 0o077) !== 0) {
			return yield* fail(`${path} must not be accessible by group or other users`);
		}
		yield* readDecodedJson(path, NartctlCliConfig);
		return;
	}
	yield* writeAtomicFile(
		path,
		`${JSON.stringify({ schemaVersion: 1, controllerBaseUrl: "http://127.0.0.1:7337/" }, null, "\t")}\n`,
		0o600,
	);
});

const readCurrentTarget = Effect.fn("Installer.readM5CurrentTarget")(function* (
	paths: M5InstallPaths,
) {
	if (!(yield* pathExists(paths.current))) return undefined;
	const inspection = yield* inspectPath(paths.current);
	if (inspection.type !== "symlink") {
		return yield* fail(`${paths.current} exists but is not a symbolic link`);
	}
	const fs = yield* FileSystem.FileSystem;
	const target = yield* fs
		.readLink(paths.current)
		.pipe(mapFileSystemError(`Read ${paths.current}`));
	if (!/^releases\/v\d+\.\d+\.\d+$/.test(target)) {
		return yield* fail(`${paths.current} has invalid target ${target}`);
	}
	return target;
});

const activateCurrent = Effect.fn("Installer.activateM5Current")(function* (
	paths: M5InstallPaths,
	tag: typeof ReleaseTag.Type,
) {
	const fs = yield* FileSystem.FileSystem;
	const temporary = join(paths.installRoot, `.current-${randomUUID()}`);
	return yield* Effect.gen(function* () {
		yield* fs
			.symlink(`releases/${tag}`, temporary)
			.pipe(mapFileSystemError(`Create candidate current link for ${tag}`));
		yield* fs
			.rename(temporary, paths.current)
			.pipe(mapFileSystemError(`Activate M5 release ${tag}`));
	}).pipe(Effect.ensuring(fs.remove(temporary, { force: true }).pipe(Effect.ignore)));
});

const validateExistingRelease = Effect.fn("Installer.validateExistingM5Release")(function* (
	paths: M5InstallPaths,
	manifest: M5InstallManifest,
) {
	const inspection = yield* inspectPath(paths.release);
	if (inspection.type !== "directory") {
		return yield* fail(`${paths.release} exists but is not a directory`);
	}
	const existing = yield* readDecodedJson(
		join(paths.release, "install-manifest.json"),
		M5InstallManifest,
	);
	if (JSON.stringify(existing) !== JSON.stringify(manifest)) {
		return yield* fail(`${paths.release} already exists with a different install manifest`);
	}
	for (const entry of [controllerEntry, cliEntry, dashboardEntry, releaseMetadataEntry]) {
		yield* ensureRegularFile(join(paths.release, entry));
	}
});

const installReleaseDirectory = Effect.fn("Installer.installM5ReleaseDirectory")(function* (
	paths: M5InstallPaths,
	assetPath: string,
	manifest: M5InstallManifest,
	executor: ProcessExecutor,
) {
	const fs = yield* FileSystem.FileSystem;
	if (yield* pathExists(paths.release)) {
		return yield* validateExistingRelease(paths, manifest);
	}
	const incoming = yield* fs
		.makeTempDirectory({ directory: paths.releases, prefix: ".incoming-" })
		.pipe(mapFileSystemError("Create M5 release staging directory"));
	return yield* Effect.gen(function* () {
		yield* executor({
			arguments: ["-xzf", assetPath, "-C", incoming],
			command: "/usr/bin/tar",
			operation: "extract-m5-release",
		});
		yield* validateArchivePayload(incoming, manifest.tag, manifest.commit);
		yield* fs
			.writeFileString(
				join(incoming, "install-manifest.json"),
				`${JSON.stringify(manifest, null, "\t")}\n`,
				{ flag: "wx", mode: 0o600 },
			)
			.pipe(mapFileSystemError("Write M5 install manifest"));
		yield* fs
			.rename(incoming, paths.release)
			.pipe(mapFileSystemError(`Publish M5 release ${manifest.tag}`));
	}).pipe(
		Effect.ensuring(fs.remove(incoming, { force: true, recursive: true }).pipe(Effect.ignore)),
	);
});

export const installM5Release = Effect.fn("Installer.installM5Release")(function* (
	request: M5InstallRequest,
	executor: ProcessExecutor = executeProcess,
) {
	return yield* Effect.scoped(
		Effect.gen(function* () {
			const tag = yield* Schema.decodeUnknownEffect(ReleaseTag)(request.tag).pipe(
				Effect.mapError((error) => fail(`Invalid M5 release tag: ${error.message}`)),
			);
			const paths = makePaths(request.homeDirectory, tag);
			yield* validateRuntime(request, paths);
			const controllerConfig = yield* prepareControllerConfig(request.controllerConfigPath);
			const assetName = `nartctl-controller_${tag}_${controllerAssetPlatform}.tar.gz`;
			const asset = yield* downloadVerifiedReleaseAsset(request.source, tag, assetName);
			const manifest = M5InstallManifest.make({
				schemaVersion: 1,
				tag: asset.tag,
				commit: asset.commit,
				asset: {
					name: asset.assetName,
					size: asset.size,
					digest: asset.digest,
				},
				node: {
					path: request.nodeExecutablePath,
					version: request.nodeVersion,
				},
				controllerConfig: {
					size: controllerConfig.size,
					digest: controllerConfig.digest,
				},
			});
			const fs = yield* FileSystem.FileSystem;
			for (const path of [
				dirname(paths.installRoot),
				paths.installRoot,
				paths.releases,
				paths.localBin,
				paths.configDirectory,
			]) {
				yield* fs
					.makeDirectory(path, { recursive: true, mode: 0o700 })
					.pipe(mapFileSystemError(`Create ${path}`));
			}
			const previousTarget = yield* readCurrentTarget(paths);
			yield* installReleaseDirectory(paths, asset.path, manifest, executor);
			yield* ensureCliConfig(paths.config);
			yield* writeAtomicFile(paths.controllerConfig, controllerConfig.contents, 0o600);

			const candidateLauncher = join(paths.localBin, `.nartctl-${randomUUID()}`);
			return yield* Effect.gen(function* () {
				yield* fs
					.writeFileString(
						candidateLauncher,
						launcherContents(paths, request.nodeExecutablePath, paths.release),
						{ flag: "wx", mode: 0o700 },
					)
					.pipe(mapFileSystemError("Write candidate nartctl launcher"));
				yield* fs
					.chmod(candidateLauncher, 0o700)
					.pipe(mapFileSystemError("Set candidate nartctl launcher mode"));
				const smoke = yield* executor({
					arguments: ["--version"],
					command: candidateLauncher,
					operation: "smoke-m5-cli",
				});
				if (smoke.stdout.trim() !== tag) {
					return yield* fail(
						`M5 CLI smoke test returned ${JSON.stringify(smoke.stdout.trim())}, expected ${tag}`,
					);
				}
				yield* writeAtomicFile(
					paths.launcher,
					launcherContents(paths, request.nodeExecutablePath),
					0o700,
				);
				yield* writeAtomicFile(
					paths.controllerLauncher,
					controllerLauncherContents(paths, request.nodeExecutablePath),
					0o700,
				);
				yield* activateCurrent(paths, tag);
				return {
					tag,
					commit: asset.commit,
					previousTag:
						previousTarget === undefined
							? ""
							: previousTarget.slice("releases/".length),
					releasePath: paths.release,
					controllerEntryPath: join(paths.release, controllerEntry),
					controllerLauncherPath: paths.controllerLauncher,
					controllerConfigPath: paths.controllerConfig,
					cliLauncherPath: paths.launcher,
					dashboardPath: join(paths.release, "dashboard"),
					configPath: paths.config,
					nodeExecutablePath: request.nodeExecutablePath,
				};
			}).pipe(
				Effect.ensuring(fs.remove(candidateLauncher, { force: true }).pipe(Effect.ignore)),
			);
		}),
	);
});
