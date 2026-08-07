import { spawnSync } from "node:child_process";
import { appendFileSync, cpSync, mkdirSync, readFileSync, rmSync } from "node:fs";
import { resolve } from "node:path";

const repositoryRoot = resolve(import.meta.dirname, "..");
const outputRoot = resolve(repositoryRoot, "dist");
const binaryRoot = resolve(outputRoot, "bin");
const protocolContract = JSON.parse(
	readFileSync(resolve(repositoryRoot, "protocol-fixtures/cases.json"), "utf8"),
);
if (
	!Number.isSafeInteger(protocolContract.protocolVersion) ||
	protocolContract.protocolVersion <= 0
) {
	throw new Error("Protocol fixture version must be a positive safe integer");
}
const protocolVersion = protocolContract.protocolVersion;

const run = (command, args, options = {}) => {
	const result = spawnSync(command, args, {
		cwd: repositoryRoot,
		encoding: "utf8",
		stdio: "inherit",
		...options,
	});
	if (result.status !== 0) {
		process.exit(result.status ?? 1);
	}
};

const capture = (args, fallback) => {
	const result = spawnSync("git", args, { cwd: repositoryRoot, encoding: "utf8" });
	return result.status === 0 ? result.stdout.trim() : fallback;
};

const version = process.env.NARTCTL_VERSION ?? "dev";
const commit = capture(["rev-parse", "HEAD"], "unknown");
const buildTime = capture(["show", "-s", "--format=%cI", "HEAD"], "1970-01-01T00:00:00Z");
const ldflags = `-s -w -X main.version=${version} -X main.commit=${commit} -X main.buildTime=${buildTime}`;

rmSync(binaryRoot, { force: true, recursive: true });
mkdirSync(binaryRoot, { recursive: true });

for (const target of [
	{ command: "nartctl-host", os: "darwin", arch: "arm64" },
	{ command: "nartctl-host", os: "linux", arch: "amd64" },
	{ command: "nartctl-guest", os: "linux", arch: "arm64" },
	{ command: "nartctl-guest", os: "linux", arch: "amd64" },
	{ command: "nartctl-image-builder", os: "linux", arch: "arm64", metadata: false },
	{ command: "nartctl-image-builder", os: "linux", arch: "amd64", metadata: false },
	{ command: "nartctl-install-host", os: "linux", arch: "amd64", metadata: false },
]) {
	const binaryPath = resolve(binaryRoot, `${target.command}-${target.os}-${target.arch}`);
	run(
		"go",
		["build", "-trimpath", "-ldflags", ldflags, "-o", binaryPath, `./cmd/${target.command}`],
		{
			env: { ...process.env, CGO_ENABLED: "0", GOARCH: target.arch, GOOS: target.os },
		},
	);
	if (target.metadata !== false) {
		appendFileSync(
			binaryPath,
			`\nNARTCTL_METADATA_V1:${JSON.stringify({
				format: "nartctl-binary-v2",
				name: target.command,
				version,
				commit,
				protocolVersion,
				os: target.os,
				arch: target.arch,
			})}\n`,
		);
	}
}

for (const application of ["controller", "cli"]) {
	const destination = resolve(outputRoot, application);
	rmSync(destination, { force: true, recursive: true });
	cpSync(resolve(repositoryRoot, "apps", application, "dist"), destination, { recursive: true });
}
