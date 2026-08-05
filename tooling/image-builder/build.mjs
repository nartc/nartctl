import { spawnSync } from "node:child_process";
import { cpSync, mkdirSync, rmSync, statSync } from "node:fs";
import { resolve } from "node:path";

import { parseBuildxDriver } from "./driver.mjs";

const repositoryRoot = resolve(import.meta.dirname, "../..");
const outputRoot = resolve(repositoryRoot, "dist/image-builder");
const stagingRoot = resolve(repositoryRoot, "dist/image-builder-staging");

const platforms = {
	amd64: {
		baseImage:
			"docker.io/library/debian@sha256:32ccbb2ff8fdcb839bbe9c03c33e4e962b51fe8859249f821638d674b0b88d66",
	},
	arm64: {
		baseImage:
			"docker.io/library/debian@sha256:fbecdc3332360d5b232e8bac4fbf2f1ec51f5e5298993e2287ed9482501486b0",
	},
};
const e2fsprogsVersion = "1.47.2-3+b11";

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

const capture = (command, args, fallback) => {
	const result = spawnSync(command, args, { cwd: repositoryRoot, encoding: "utf8" });
	return result.status === 0 ? result.stdout.trim() : fallback;
};

const arch = process.argv[2];
if (arch !== "amd64" && arch !== "arm64") {
	throw new Error("Image-builder architecture must be exactly amd64 or arm64");
}
const buildxBuilder = process.env.NARTCTL_BUILDX_BUILDER;
if (buildxBuilder !== undefined && !/^[a-z0-9][a-z0-9._-]{0,63}$/.test(buildxBuilder)) {
	throw new Error("NARTCTL_BUILDX_BUILDER must be a bounded Docker builder name");
}
const builderDriverResult = spawnSync(
	"docker",
	["buildx", "inspect", ...(buildxBuilder === undefined ? [] : [buildxBuilder])],
	{ cwd: repositoryRoot, encoding: "utf8" },
);
if (builderDriverResult.status !== 0) {
	throw new Error(
		`Inspecting Docker Buildx builder failed: ${builderDriverResult.stderr.trim()}`,
	);
}
const builderDriver = parseBuildxDriver(builderDriverResult.stdout);
if (builderDriver !== "docker-container") {
	throw new Error(
		`Image-builder archives require the docker-container Buildx driver, received ${builderDriver || "unknown"}`,
	);
}
const platform = platforms[arch];
const version = process.env.NARTCTL_VERSION ?? "dev";
const commit = process.env.NARTCTL_COMMIT ?? capture("git", ["rev-parse", "HEAD"], "unknown");
const buildTime = capture("git", ["show", "-s", "--format=%cI", commit], "1970-01-01T00:00:00Z");
if (!/^v\d+\.\d+\.\d+$/.test(version)) {
	throw new Error(`Image-builder version must be an exact vX.Y.Z tag, received ${version}`);
}
if (!/^[0-9a-f]{40}$/.test(commit)) {
	throw new Error("Image-builder commit must be a full lowercase Git commit SHA");
}

const contextRoot = resolve(stagingRoot, arch);
const binaryPath = resolve(contextRoot, "nartctl-image-builder");
const archivePath = resolve(outputRoot, `nartctl-image-builder-linux-${arch}.oci.tar`);
rmSync(contextRoot, { force: true, recursive: true });
mkdirSync(contextRoot, { recursive: true });
mkdirSync(outputRoot, { recursive: true });

const ldflags = `-s -w -X main.version=${version} -X main.commit=${commit} -X main.buildTime=${buildTime}`;
run(
	"go",
	["build", "-trimpath", "-ldflags", ldflags, "-o", binaryPath, "./cmd/nartctl-image-builder"],
	{ env: { ...process.env, CGO_ENABLED: "0", GOARCH: arch, GOOS: "linux" } },
);
cpSync(
	resolve(repositoryRoot, "deploy/image-builder/Dockerfile"),
	resolve(contextRoot, "Dockerfile"),
);
rmSync(archivePath, { force: true });
run("docker", [
	"buildx",
	"build",
	...(buildxBuilder === undefined ? [] : ["--builder", buildxBuilder]),
	"--platform",
	`linux/${arch}`,
	"--build-arg",
	`BASE_IMAGE=${platform.baseImage}`,
	"--build-arg",
	`E2FSPROGS_VERSION=${e2fsprogsVersion}`,
	"--build-arg",
	`NARTCTL_ARCH=${arch}`,
	"--build-arg",
	`NARTCTL_COMMIT=${commit}`,
	"--build-arg",
	`NARTCTL_VERSION=${version}`,
	"--tag",
	`nartctl-image-builder:${version}-${arch}`,
	"--output",
	`type=docker,dest=${archivePath}`,
	contextRoot,
]);
if (statSync(archivePath).size <= 0) {
	throw new Error(`Image-builder archive is empty: ${archivePath}`);
}
process.stdout.write(`${archivePath}\n`);
