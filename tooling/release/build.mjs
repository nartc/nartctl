import { spawnSync } from "node:child_process";
import { cpSync, mkdirSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import { basename, resolve } from "node:path";

const repositoryRoot = resolve(import.meta.dirname, "../..");
const releaseRoot = resolve(repositoryRoot, "dist/release");
const stagingRoot = resolve(repositoryRoot, "dist/release-staging");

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

const capture = (command, args) => {
	const result = spawnSync(command, args, { cwd: repositoryRoot, encoding: "utf8" });
	if (result.status !== 0) {
		process.stderr.write(result.stderr);
		process.exit(result.status ?? 1);
	}
	return result.stdout.trim();
};

const tag =
	process.env.NARTCTL_VERSION ?? capture("git", ["describe", "--tags", "--exact-match", "HEAD"]);
if (!/^v\d+\.\d+\.\d+$/.test(tag)) {
	throw new Error(`Release version must be an exact vX.Y.Z tag, received ${tag}`);
}
if (capture("git", ["status", "--short"]).length > 0) {
	throw new Error("Release builds require a clean working tree");
}

run("pnpm", ["run", "build"], { env: { ...process.env, NARTCTL_VERSION: tag } });
rmSync(releaseRoot, { force: true, recursive: true });
rmSync(stagingRoot, { force: true, recursive: true });
mkdirSync(releaseRoot, { recursive: true });
mkdirSync(stagingRoot, { recursive: true });

run("pnpm", [
	"--filter",
	"@nartctl/controller",
	"deploy",
	"--prod",
	resolve(stagingRoot, "controller"),
]);
run("pnpm", ["--filter", "@nartctl/cli", "deploy", "--prod", resolve(stagingRoot, "cli")]);
cpSync(resolve(repositoryRoot, "dist/dashboard"), resolve(stagingRoot, "dashboard"), {
	recursive: true,
});

const commit = capture("git", ["rev-parse", "HEAD"]);
writeFileSync(
	resolve(stagingRoot, "nartctl-release.json"),
	`${JSON.stringify(
		{
			schemaVersion: 1,
			name: "nartctl-controller",
			version: tag,
			commit,
			os: "darwin",
			arch: "arm64",
		},
		null,
		"\t",
	)}\n`,
	{ mode: 0o600 },
);

const controllerArchive = resolve(releaseRoot, `nartctl-controller_${tag}_darwin_arm64.tar.gz`);
run("tar", [
	"-czf",
	controllerArchive,
	"-C",
	stagingRoot,
	"controller",
	"cli",
	"dashboard",
	"nartctl-release.json",
]);

for (const asset of [
	[`nartctl-host_${tag}_darwin_arm64`, "nartctl-host-darwin-arm64"],
	[`nartctl-host_${tag}_linux_amd64`, "nartctl-host-linux-amd64"],
	[`nartctl-guest_${tag}_linux_arm64`, "nartctl-guest-linux-arm64"],
	[`nartctl-guest_${tag}_linux_amd64`, "nartctl-guest-linux-amd64"],
]) {
	cpSync(resolve(repositoryRoot, "dist/bin", asset[1]), resolve(releaseRoot, asset[0]));
}

cpSync(
	resolve(repositoryRoot, "dist/kernel/nartctl-kernel-linux-amd64"),
	resolve(releaseRoot, `nartctl-kernel_${tag}_linux_amd64`),
);

for (const arch of ["amd64", "arm64"]) {
	cpSync(
		resolve(
			repositoryRoot,
			"dist/image-builder",
			`nartctl-image-builder-linux-${arch}.oci.tar`,
		),
		resolve(releaseRoot, `nartctl-image-builder_${tag}_linux_${arch}.oci.tar`),
	);
}

process.stdout.write(
	`${readdirSync(releaseRoot)
		.map((name) => basename(name))
		.sort()
		.join("\n")}\n`,
);
