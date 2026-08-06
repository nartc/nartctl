import { createHash } from "node:crypto";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { describe, expect, it } from "vitest";

import { publishRelease } from "./publish.mjs";

const commit = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";
const otherCommit = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb";
const tag = "v0.2.0";
const notes = "## What's changed\n\n- add readiness\n";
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

const tagResponse = (sha = commit) => ({
	object: { sha, type: "commit" },
	ref: `refs/tags/${tag}`,
});

const draftRelease = (assets, overrides = {}) => ({
	assets,
	body: notes,
	draft: true,
	id: 42,
	name: tag,
	tag_name: tag,
	target_commitish: commit,
	upload_url: "https://uploads.example/releases/42/assets{?name,label}",
	...overrides,
});

const publishedRelease = (overrides = {}) => ({
	draft: false,
	immutable: true,
	tag_name: tag,
	target_commitish: commit,
	...overrides,
});

const withReleaseFiles = async (run) => {
	const root = mkdtempSync(join(tmpdir(), "nartctl-release-publish-"));
	const releaseRoot = join(root, "release");
	const notesPath = join(root, "release-notes.md");
	mkdirSync(releaseRoot);
	const assets = new Map();
	for (const [index, name] of assetNames.entries()) {
		const body = Buffer.from(`verified-${name}`);
		writeFileSync(join(releaseRoot, name), body);
		assets.set(name, {
			digest: `sha256:${createHash("sha256").update(body).digest("hex")}`,
			id: index + 1,
			name,
			size: body.byteLength,
			state: "uploaded",
		});
	}
	writeFileSync(notesPath, notes);
	try {
		await run({ assets, notesPath, releaseRoot });
	} finally {
		rmSync(root, { force: true, recursive: true });
	}
};

const queuedRequest =
	(responses, calls) =>
	async (url, init = {}) => {
		calls.push({ init, url });
		const response = responses.shift();
		if (response === undefined) {
			throw new Error(`unexpected request to ${url}`);
		}
		return response;
	};

const publish = ({ notesPath, releaseRoot, request }) =>
	publishRelease({
		apiRoot: "https://api.example/repos/nartc/nartctl",
		commit,
		notesPath,
		releaseRoot,
		repository: "nartc/nartctl",
		request,
		tag,
		token: "workflow-token",
	});

describe("release publication", () => {
	it("publishes a verified draft and then verifies GitHub's exact tag", async () => {
		await withReleaseFiles(async ({ assets, notesPath, releaseRoot }) => {
			const calls = [];
			const responses = [
				jsonResponse([]),
				new Response(null, { status: 404 }),
				jsonResponse(draftRelease([]), 201),
				...assetNames.map((name) => jsonResponse(assets.get(name), 201)),
				jsonResponse(publishedRelease()),
				jsonResponse(tagResponse()),
			];

			await publish({
				notesPath,
				releaseRoot,
				request: queuedRequest(responses, calls),
			});

			expect(calls).toHaveLength(5 + assetNames.length);
			expect(JSON.parse(calls[2].init.body)).toMatchObject({
				body: notes,
				draft: true,
				tag_name: tag,
				target_commitish: commit,
			});
			expect(calls[3 + assetNames.length]).toMatchObject({
				init: {
					body: JSON.stringify({ draft: false, tag_name: tag, target_commitish: commit }),
					method: "PATCH",
				},
				url: "https://api.example/repos/nartc/nartctl/releases/42",
			});
			expect(calls[4 + assetNames.length].url).toContain(`/git/ref/tags/${tag}`);
			expect(calls[0].init.headers.Authorization).toBe("Bearer workflow-token");
		});
	});

	it("resumes an exact draft without uploading its verified assets again", async () => {
		await withReleaseFiles(async ({ assets, notesPath, releaseRoot }) => {
			const calls = [];
			const responses = [
				jsonResponse([draftRelease([...assets.values()])]),
				new Response(null, { status: 404 }),
				jsonResponse(publishedRelease()),
				jsonResponse(tagResponse()),
			];

			await publish({
				notesPath,
				releaseRoot,
				request: queuedRequest(responses, calls),
			});

			expect(calls).toHaveLength(4);
			expect(calls.every(({ url }) => !url.startsWith("https://uploads.example"))).toBe(true);
			expect(calls[2]).toMatchObject({
				init: { method: "PATCH" },
				url: "https://api.example/repos/nartc/nartctl/releases/42",
			});
		});
	});

	it("publishes an exact draft whose tag was already created by an interrupted attempt", async () => {
		await withReleaseFiles(async ({ assets, notesPath, releaseRoot }) => {
			const calls = [];
			const responses = [
				jsonResponse([draftRelease([...assets.values()])]),
				jsonResponse(tagResponse()),
				jsonResponse(publishedRelease()),
				jsonResponse(tagResponse()),
			];

			await publish({
				notesPath,
				releaseRoot,
				request: queuedRequest(responses, calls),
			});

			expect(calls).toHaveLength(4);
			expect(calls.every(({ init }) => init.method !== "POST")).toBe(true);
		});
	});

	it("refuses a published response which is not immutable", async () => {
		await withReleaseFiles(async ({ assets, notesPath, releaseRoot }) => {
			const responses = [
				jsonResponse([draftRelease([...assets.values()])]),
				new Response(null, { status: 404 }),
				jsonResponse(publishedRelease({ immutable: false })),
			];
			await expect(
				publish({
					notesPath,
					releaseRoot,
					request: async () => responses.shift(),
				}),
			).rejects.toThrow("unexpected identity or state");
		});
	});

	it("detects a GitHub-created tag which points to the wrong commit", async () => {
		await withReleaseFiles(async ({ assets, notesPath, releaseRoot }) => {
			const responses = [
				jsonResponse([draftRelease([...assets.values()])]),
				new Response(null, { status: 404 }),
				jsonResponse(publishedRelease()),
				jsonResponse(tagResponse(otherCommit)),
			];
			await expect(
				publish({
					notesPath,
					releaseRoot,
					request: async () => responses.shift(),
				}),
			).rejects.toThrow(`Tag ${tag} does not resolve directly to ${commit}`);
		});
	});

	it.each([
		["commit", { target_commitish: otherCommit }],
		["notes", { body: "different notes" }],
	])("refuses a draft with mismatched %s", async (_label, overrides) => {
		await withReleaseFiles(async ({ assets, notesPath, releaseRoot }) => {
			await expect(
				publish({
					notesPath,
					releaseRoot,
					request: async () =>
						jsonResponse([draftRelease([...assets.values()], overrides)]),
				}),
			).rejects.toThrow(`Refusing to use draft release ${tag}`);
		});
	});

	it("refuses an unexpected draft asset", async () => {
		await withReleaseFiles(async ({ assets, notesPath, releaseRoot }) => {
			const responses = [
				jsonResponse([
					draftRelease([...assets.values(), { name: "unexpected", state: "uploaded" }]),
				]),
				new Response(null, { status: 404 }),
			];
			await expect(
				publish({
					notesPath,
					releaseRoot,
					request: async () => responses.shift(),
				}),
			).rejects.toThrow(`Refusing unexpected release asset unexpected for ${tag}`);
		});
	});

	it("refuses a draft asset whose digest does not match the local build", async () => {
		await withReleaseFiles(async ({ assets, notesPath, releaseRoot }) => {
			const mismatchedAssets = [...assets.values()];
			mismatchedAssets[0] = { ...mismatchedAssets[0], digest: `sha256:${"0".repeat(64)}` };
			const responses = [
				jsonResponse([draftRelease(mismatchedAssets)]),
				new Response(null, { status: 404 }),
			];
			await expect(
				publish({
					notesPath,
					releaseRoot,
					request: async () => responses.shift(),
				}),
			).rejects.toThrow("Refusing to use unverified release asset");
		});
	});

	it("refuses an existing tag without a matching draft", async () => {
		await withReleaseFiles(async ({ notesPath, releaseRoot }) => {
			const responses = [jsonResponse([]), jsonResponse(tagResponse())];
			await expect(
				publish({
					notesPath,
					releaseRoot,
					request: async () => responses.shift(),
				}),
			).rejects.toThrow(`Refusing existing tag ${tag} without a matching draft release`);
		});
	});

	it("refuses a matching draft whose existing tag points elsewhere", async () => {
		await withReleaseFiles(async ({ assets, notesPath, releaseRoot }) => {
			const responses = [
				jsonResponse([draftRelease([...assets.values()])]),
				jsonResponse(tagResponse(otherCommit)),
			];
			await expect(
				publish({
					notesPath,
					releaseRoot,
					request: async () => responses.shift(),
				}),
			).rejects.toThrow(`Tag ${tag} does not resolve directly to ${commit}`);
		});
	});
});
