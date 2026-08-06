import { createHash } from "node:crypto";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { describe, expect, it } from "vitest";

import { decodeKernelPin, fetchPinnedKernel, verifyKernelBytes } from "./fetch.mjs";

const makePin = (body) => ({
	schemaVersion: 1,
	firecrackerCompatibility: "v1.15",
	kernelVersion: "6.1.155",
	architecture: "amd64",
	url: "https://s3.amazonaws.com/spec.ccfc.min/firecracker-ci/v1.15/x86_64/vmlinux-6.1.155",
	sizeBytes: body.byteLength,
	sha256: `sha256:${createHash("sha256").update(body).digest("hex")}`,
});

describe("pinned Firecracker kernel", () => {
	it("downloads, verifies, and publishes only the exact pinned bytes", async () => {
		const directory = await mkdtemp(join(tmpdir(), "nartctl-kernel-"));
		try {
			const body = Buffer.from("verified kernel fixture");
			const manifestPath = join(directory, "pins.json");
			const outputPath = join(directory, "dist", "vmlinux");
			await writeFile(manifestPath, JSON.stringify(makePin(body)));
			const requested = [];
			await fetchPinnedKernel({
				manifestPath,
				outputPath,
				request: async (url, options) => {
					requested.push({ url, options });
					return new Response(body, {
						headers: { "Content-Length": String(body.byteLength) },
					});
				},
			});
			expect(requested).toEqual([
				{
					url: makePin(body).url,
					options: {
						headers: { Accept: "application/octet-stream" },
						redirect: "error",
					},
				},
			]);
			expect(await readFile(outputPath)).toEqual(body);
		} finally {
			await rm(directory, { force: true, recursive: true });
		}
	});

	it("rejects unexpected source locations and bytes", () => {
		const body = Buffer.from("kernel");
		expect(() =>
			decodeKernelPin({ ...makePin(body), url: "https://example.com/vmlinux" }),
		).toThrow("manifest is invalid");
		expect(() => verifyKernelBytes(makePin(body), Buffer.from("tampered"))).toThrow(
			"failed exact verification",
		);
	});

	it("stops an unbounded response after the pinned size", async () => {
		const directory = await mkdtemp(join(tmpdir(), "nartctl-kernel-"));
		try {
			const body = Buffer.from("kernel");
			const manifestPath = join(directory, "pins.json");
			await writeFile(manifestPath, JSON.stringify(makePin(body)));
			await expect(
				fetchPinnedKernel({
					manifestPath,
					outputPath: join(directory, "vmlinux"),
					request: async () => new Response(Buffer.from("kernel-plus-unpinned-bytes")),
				}),
			).rejects.toThrow("exceeds the pinned size");
		} finally {
			await rm(directory, { force: true, recursive: true });
		}
	});
});
