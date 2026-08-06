import { createHash } from "node:crypto";
import { mkdir, readFile, rename, rm, writeFile } from "node:fs/promises";
import { dirname, resolve } from "node:path";
import { pathToFileURL } from "node:url";

const maximumKernelBytes = 128 * 1024 * 1024;
const repositoryRoot = resolve(import.meta.dirname, "../..");
export const defaultKernelPinPath = resolve(import.meta.dirname, "pins.json");
export const defaultKernelOutputPath = resolve(
	repositoryRoot,
	"dist/kernel/nartctl-kernel-linux-amd64",
);

export const decodeKernelPin = (value) => {
	if (
		value === null ||
		typeof value !== "object" ||
		value.schemaVersion !== 1 ||
		value.firecrackerCompatibility !== "v1.15" ||
		!/^\d+\.\d+\.\d+$/.test(value.kernelVersion) ||
		value.architecture !== "amd64" ||
		typeof value.url !== "string" ||
		value.url !==
			`https://s3.amazonaws.com/spec.ccfc.min/firecracker-ci/v1.15/x86_64/vmlinux-${value.kernelVersion}` ||
		!Number.isSafeInteger(value.sizeBytes) ||
		value.sizeBytes <= 0 ||
		value.sizeBytes > maximumKernelBytes ||
		!/^sha256:[0-9a-f]{64}$/.test(value.sha256)
	) {
		throw new Error("Pinned Firecracker kernel manifest is invalid");
	}
	return Object.freeze({
		schemaVersion: value.schemaVersion,
		firecrackerCompatibility: value.firecrackerCompatibility,
		kernelVersion: value.kernelVersion,
		architecture: value.architecture,
		url: value.url,
		sizeBytes: value.sizeBytes,
		sha256: value.sha256,
	});
};

export const readKernelPin = async (path = defaultKernelPinPath) => {
	const encoded = await readFile(path, "utf8");
	return decodeKernelPin(JSON.parse(encoded));
};

export const verifyKernelBytes = (pin, body) => {
	const digest = `sha256:${createHash("sha256").update(body).digest("hex")}`;
	if (body.byteLength !== pin.sizeBytes || digest !== pin.sha256) {
		throw new Error(
			`Pinned Firecracker kernel failed exact verification: expected ${pin.sizeBytes} bytes and ${pin.sha256}, received ${body.byteLength} bytes and ${digest}`,
		);
	}
};

const readExactResponseBytes = async (response, sizeBytes) => {
	if (response.body === null) {
		throw new Error("Pinned Firecracker kernel response has no body");
	}
	const reader = response.body.getReader();
	const chunks = [];
	let receivedBytes = 0;
	for (;;) {
		const { done, value } = await reader.read();
		if (done) break;
		receivedBytes += value.byteLength;
		if (receivedBytes > sizeBytes) {
			await reader.cancel();
			throw new Error("Pinned Firecracker kernel response exceeds the pinned size");
		}
		chunks.push(Buffer.from(value));
	}
	return Buffer.concat(chunks, receivedBytes);
};

export const fetchPinnedKernel = async ({
	manifestPath = defaultKernelPinPath,
	outputPath = defaultKernelOutputPath,
	request = fetch,
} = {}) => {
	const pin = await readKernelPin(manifestPath);
	const response = await request(pin.url, {
		headers: { Accept: "application/octet-stream" },
		redirect: "error",
	});
	if (!response.ok) {
		throw new Error(
			`Downloading pinned Firecracker kernel failed with HTTP ${response.status}`,
		);
	}
	const contentLength = response.headers.get("content-length");
	if (contentLength !== null && Number(contentLength) !== pin.sizeBytes) {
		throw new Error("Pinned Firecracker kernel response has an unexpected content length");
	}
	const body = await readExactResponseBytes(response, pin.sizeBytes);
	verifyKernelBytes(pin, body);
	await mkdir(dirname(outputPath), { recursive: true });
	const temporaryPath = `${outputPath}.tmp`;
	try {
		await writeFile(temporaryPath, body, { mode: 0o600 });
		await rename(temporaryPath, outputPath);
	} finally {
		await rm(temporaryPath, { force: true });
	}
	return { outputPath, pin };
};

const invokedPath =
	process.argv[1] === undefined ? undefined : pathToFileURL(resolve(process.argv[1])).href;
if (invokedPath === import.meta.url) {
	const result = await fetchPinnedKernel();
	process.stdout.write(`${JSON.stringify(result)}\n`);
}
