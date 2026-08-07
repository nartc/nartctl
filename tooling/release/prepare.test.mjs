import { createHash } from "node:crypto";
import { mkdtempSync, readdirSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { describe, expect, it } from "vitest";

import { prepareReleaseSource } from "./prepare.mjs";

const apiRoot = "https://api.example/repos/nartc/nartctl";
const commit = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";
const draftCommit = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb";
const tag = "v0.2.0";
const assetNames = [
	`nartctl-controller_${tag}_darwin_arm64.tar.gz`,
	`nartctl-guest_${tag}_linux_amd64`,
	`nartctl-guest_${tag}_linux_arm64`,
	`nartctl-host_${tag}_darwin_arm64`,
	`nartctl-host_${tag}_linux_amd64`,
	`nartctl-image-builder_${tag}_linux_amd64.oci.tar`,
	`nartctl-image-builder_${tag}_linux_arm64.oci.tar`,
	`nartctl-kernel_${tag}_linux_amd64`,
];

const jsonResponse = (body, status = 200) =>
	new Response(JSON.stringify(body), {
		headers: { "Content-Type": "application/json" },
		status,
	});

const releaseAssets = () =>
	assetNames.map((name, index) => {
		const body = Buffer.from(`released-${name}`);
		const id = index + 1;
		return {
			body,
			metadata: {
				digest: `sha256:${createHash("sha256").update(body).digest("hex")}`,
				id,
				name,
				size: body.byteLength,
				state: "uploaded",
				url: `${apiRoot}/releases/assets/${id}`,
			},
		};
	});

const draftRelease = (assets, overrides = {}) => ({
	assets: assets.map(({ metadata }) => metadata),
	draft: true,
	name: tag,
	tag_name: tag,
	target_commitish: commit,
	...overrides,
});

const withReleaseRoot = async (run) => {
	const releaseRoot = mkdtempSync(join(tmpdir(), "nartctl-release-prepare-"));
	try {
		await run(releaseRoot);
	} finally {
		rmSync(releaseRoot, { force: true, recursive: true });
	}
};

const prepare = ({ releaseRoot, request }) =>
	prepareReleaseSource({
		apiRoot,
		commit,
		releaseRoot,
		repository: "nartc/nartctl",
		request,
		tag,
		token: "workflow-token",
	});

describe("release source preparation", () => {
	it("uses the selected main commit when no draft exists", async () => {
		await withReleaseRoot(async (releaseRoot) => {
			const source = await prepare({
				releaseRoot,
				request: async () => jsonResponse([]),
			});

			expect(source).toEqual({ commit, resuming: false });
			expect(readdirSync(releaseRoot)).toEqual([]);
		});
	});

	it("refuses to recover an already published release", async () => {
		await withReleaseRoot(async (releaseRoot) => {
			await expect(
				prepare({
					releaseRoot,
					request: async () =>
						jsonResponse([{ ...draftRelease(releaseAssets()), draft: false }]),
				}),
			).rejects.toThrow("exact selected main commit");
		});
	});

	it("refuses to recover a complete draft from an older main commit", async () => {
		await withReleaseRoot(async (releaseRoot) => {
			await expect(
				prepare({
					releaseRoot,
					request: async () =>
						jsonResponse([
							draftRelease(releaseAssets(), { target_commitish: draftCommit }),
						]),
				}),
			).rejects.toThrow("exact selected main commit");
			expect(readdirSync(releaseRoot)).toEqual([]);
		});
	});

	it("downloads and verifies the complete draft asset matrix", async () => {
		await withReleaseRoot(async (releaseRoot) => {
			const assets = releaseAssets();
			const calls = [];
			const request = async (url, init = {}) => {
				calls.push({ init, url });
				if (calls.length === 1) {
					return jsonResponse([draftRelease(assets)]);
				}
				const asset = assets.find(({ metadata }) => metadata.url === url);
				if (asset === undefined) {
					throw new Error(`unexpected request to ${url}`);
				}
				return new Response(asset.body);
			};

			const source = await prepare({ releaseRoot, request });

			expect(source).toEqual({ commit, resuming: true });
			expect(readdirSync(releaseRoot).sort()).toEqual([...assetNames].sort());
			for (const asset of assets) {
				expect(readFileSync(join(releaseRoot, asset.metadata.name))).toEqual(asset.body);
			}
			expect(
				calls
					.slice(1)
					.every(({ init }) => init.headers.Accept === "application/octet-stream"),
			).toBe(true);
		});
	});

	it("refuses an incomplete draft without downloading anything", async () => {
		await withReleaseRoot(async (releaseRoot) => {
			const assets = releaseAssets().slice(1);
			await expect(
				prepare({
					releaseRoot,
					request: async () => jsonResponse([draftRelease(assets)]),
				}),
			).rejects.toThrow("exact release asset matrix");
			expect(readdirSync(releaseRoot)).toEqual([]);
		});
	});

	it("refuses downloaded bytes that do not match GitHub's digest", async () => {
		await withReleaseRoot(async (releaseRoot) => {
			const assets = releaseAssets();
			assets[0].metadata.digest = `sha256:${"0".repeat(64)}`;
			let call = 0;
			await expect(
				prepare({
					releaseRoot,
					request: async () => {
						call += 1;
						return call === 1
							? jsonResponse([draftRelease(assets)])
							: new Response(assets[call - 2].body);
					},
				}),
			).rejects.toThrow("failed exact verification");
		});
	});
});
