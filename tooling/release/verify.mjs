import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { readdirSync, readFileSync, statSync } from "node:fs";
import { resolve } from "node:path";

import { decodeKernelPin, verifyKernelBytes } from "../kernel/fetch.mjs";

const repositoryRoot = resolve(import.meta.dirname, "../..");
const releaseRoot = resolve(repositoryRoot, "dist/release");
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
const imageBuilderAssets = ["amd64", "arm64"].map((arch) => ({
	arch,
	name: `nartctl-image-builder_${tag}_linux_${arch}.oci.tar`,
}));
const expected = [
	`nartctl-controller_${tag}_darwin_arm64.tar.gz`,
	`nartctl-kernel_${tag}_linux_amd64`,
	...binaryAssets.map((asset) => `${asset.name}_${tag}_${asset.os}_${asset.arch}`),
	...imageBuilderAssets.map((asset) => asset.name),
].sort();
const actual = readdirSync(releaseRoot).sort();
if (JSON.stringify(actual) !== JSON.stringify(expected)) {
	throw new Error(
		`Release asset matrix mismatch:\nexpected ${expected.join("\n")}\nactual ${actual.join("\n")}`,
	);
}

const kernelPin = decodeKernelPin(
	JSON.parse(readFileSync(resolve(repositoryRoot, "tooling/kernel/pins.json"), "utf8")),
);
const kernelBytes = readFileSync(resolve(releaseRoot, `nartctl-kernel_${tag}_linux_amd64`));
verifyKernelBytes(kernelPin, kernelBytes);
const kernelDigest = `sha256:${createHash("sha256").update(kernelBytes).digest("hex")}`;
if (kernelDigest !== kernelPin.sha256) {
	throw new Error("Release kernel digest does not match the repository pin");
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
		format: "nartctl-binary-v2",
		name: asset.name,
		version: tag,
		commit,
		protocolVersion,
		os: asset.os,
		arch: asset.arch,
	};
	if (JSON.stringify(metadata) !== JSON.stringify(expectedMetadata)) {
		throw new Error(`Release binary metadata mismatch: ${name}`);
	}
}

const readArchiveEntry = (archivePath, entry) => {
	if (
		!/^[A-Za-z0-9][A-Za-z0-9_./-]*$/.test(entry) ||
		entry.startsWith("/") ||
		entry.includes("..")
	) {
		throw new Error(`Refusing invalid image archive entry ${entry}`);
	}
	const result = spawnSync("tar", ["-xOf", archivePath, entry], {
		cwd: repositoryRoot,
		encoding: "utf8",
		maxBuffer: 1024 * 1024,
	});
	if (result.status !== 0) {
		throw new Error(`Reading ${entry} from ${archivePath} failed: ${result.stderr}`);
	}
	return result.stdout;
};

const controllerArchive = resolve(releaseRoot, `nartctl-controller_${tag}_darwin_arm64.tar.gz`);
const controllerMetadata = JSON.parse(readArchiveEntry(controllerArchive, "nartctl-release.json"));
const expectedControllerMetadata = {
	schemaVersion: 1,
	name: "nartctl-controller",
	version: tag,
	commit,
	os: "darwin",
	arch: "arm64",
};
if (JSON.stringify(controllerMetadata) !== JSON.stringify(expectedControllerMetadata)) {
	throw new Error("Controller release metadata mismatch");
}

for (const asset of imageBuilderAssets) {
	const archivePath = resolve(releaseRoot, asset.name);
	const archiveManifest = JSON.parse(readArchiveEntry(archivePath, "manifest.json"));
	const reference = `nartctl-image-builder:${tag}-${asset.arch}`;
	if (
		!Array.isArray(archiveManifest) ||
		archiveManifest.length !== 1 ||
		!Array.isArray(archiveManifest[0]?.RepoTags) ||
		archiveManifest[0].RepoTags.length !== 1 ||
		archiveManifest[0].RepoTags[0] !== reference ||
		typeof archiveManifest[0].Config !== "string"
	) {
		throw new Error(`Image-builder archive manifest mismatch: ${asset.name}`);
	}
	const imageConfig = JSON.parse(readArchiveEntry(archivePath, archiveManifest[0].Config));
	const labels = imageConfig?.config?.Labels;
	const expectedLabels = {
		"org.nartctl.format": "nartctl-image-builder-v1",
		"org.nartctl.name": "nartctl-image-builder",
		"org.nartctl.version": tag,
		"org.nartctl.commit": commit,
		"org.nartctl.os": "linux",
		"org.nartctl.arch": asset.arch,
	};
	const orderedLabels = (value) =>
		value !== null && typeof value === "object"
			? Object.fromEntries(
					Object.entries(value).sort(([left], [right]) => left.localeCompare(right)),
				)
			: value;
	if (
		imageConfig?.os !== "linux" ||
		imageConfig.architecture !== asset.arch ||
		JSON.stringify(orderedLabels(labels)) !== JSON.stringify(orderedLabels(expectedLabels))
	) {
		throw new Error(`Image-builder archive identity mismatch: ${asset.name}`);
	}
}
