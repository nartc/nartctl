import { spawnSync } from "node:child_process";
import { readdirSync, readFileSync, statSync } from "node:fs";
import { resolve } from "node:path";

const repositoryRoot = resolve(import.meta.dirname, "../..");
const releaseRoot = resolve(repositoryRoot, "dist/release");

const capture = (args) => {
	const result = spawnSync("git", args, { cwd: repositoryRoot, encoding: "utf8" });
	if (result.status !== 0) {
		process.stderr.write(result.stderr);
		process.exit(result.status ?? 1);
	}
	return result.stdout.trim();
};

const tag = process.env.NARTCTL_VERSION ?? capture(["describe", "--tags", "--exact-match", "HEAD"]);
if (!/^v\d+\.\d+\.\d+$/.test(tag) || capture(["status", "--short"]).length > 0) {
	throw new Error("Release verification requires an exact vX.Y.Z tag and clean working tree");
}

const binaryAssets = [
	{ name: "nartctl-guest", os: "linux", arch: "amd64" },
	{ name: "nartctl-guest", os: "linux", arch: "arm64" },
	{ name: "nartctl-host", os: "darwin", arch: "arm64" },
	{ name: "nartctl-host", os: "linux", arch: "amd64" },
];
const expected = [
	`nartctl-controller_${tag}_darwin_arm64.tar.gz`,
	...binaryAssets.map((asset) => `${asset.name}_${tag}_${asset.os}_${asset.arch}`),
].sort();
const actual = readdirSync(releaseRoot).sort();
if (JSON.stringify(actual) !== JSON.stringify(expected)) {
	throw new Error(
		`Release asset matrix mismatch:\nexpected ${expected.join("\n")}\nactual ${actual.join("\n")}`,
	);
}
for (const name of actual) {
	if (statSync(resolve(releaseRoot, name)).size === 0) {
		throw new Error(`Release asset is empty: ${name}`);
	}
}

const commit = capture(["rev-parse", "HEAD"]);
const marker = "NARTCTL_METADATA_V1:";
for (const asset of binaryAssets) {
	const name = `${asset.name}_${tag}_${asset.os}_${asset.arch}`;
	const bytes = readFileSync(resolve(releaseRoot, name));
	const trailer = bytes.subarray(Math.max(0, bytes.length - 4096)).toString("utf8");
	const markerIndex = trailer.lastIndexOf(marker);
	const payloadStart = markerIndex + marker.length;
	const payloadEnd = trailer.indexOf("\n", payloadStart);
	if (markerIndex < 0 || payloadEnd < 0) {
		throw new Error(`Release binary metadata is missing: ${name}`);
	}
	const metadata = JSON.parse(trailer.slice(payloadStart, payloadEnd));
	const expectedMetadata = {
		format: "nartctl-binary-v1",
		name: asset.name,
		version: tag,
		commit,
		os: asset.os,
		arch: asset.arch,
	};
	if (JSON.stringify(metadata) !== JSON.stringify(expectedMetadata)) {
		throw new Error(`Release binary metadata mismatch: ${name}`);
	}
}
