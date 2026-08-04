import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { describe, expect, it } from "vitest";

import { publishRelease } from "./publish.mjs";

const commit = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";
const tag = "v0.2.0";

const jsonResponse = (body, status = 200) =>
	new Response(JSON.stringify(body), {
		headers: { "Content-Type": "application/json" },
		status,
	});

const withReleaseFiles = async (run) => {
	const root = mkdtempSync(join(tmpdir(), "nartctl-release-publish-"));
	const releaseRoot = join(root, "release");
	const notesPath = join(root, "release-notes.md");
	mkdirSync(releaseRoot);
	for (const asset of [
		`nartctl-controller_${tag}_darwin_arm64.tar.gz`,
		`nartctl-guest_${tag}_linux_amd64`,
		`nartctl-guest_${tag}_linux_arm64`,
		`nartctl-host_${tag}_darwin_arm64`,
		`nartctl-host_${tag}_linux_amd64`,
	]) {
		writeFileSync(join(releaseRoot, asset), `verified-${asset}`);
	}
	writeFileSync(notesPath, "## What's changed\n\n- add readiness\n");
	try {
		await run({ notesPath, releaseRoot });
	} finally {
		rmSync(root, { force: true, recursive: true });
	}
};

describe("release publication", () => {
	it("publishes notes and verified assets only after exact tag resolution", async () => {
		await withReleaseFiles(async ({ notesPath, releaseRoot }) => {
			const calls = [];
			const responses = [
				new Response(null, { status: 404 }),
				new Response(null, { status: 404 }),
				jsonResponse(
					{
						draft: true,
						id: 42,
						tag_name: tag,
						upload_url: "https://uploads.example/releases/42/assets{?name,label}",
					},
					201,
				),
				jsonResponse({}, 201),
				jsonResponse({}, 201),
				jsonResponse({}, 201),
				jsonResponse({}, 201),
				jsonResponse({}, 201),
				jsonResponse({ object: { sha: commit, type: "commit" } }),
				jsonResponse({ draft: false }),
			];
			const request = async (url, init = {}) => {
				calls.push({ init, url });
				const response = responses.shift();
				if (response === undefined) {
					throw new Error("unexpected request");
				}
				return response;
			};

			await publishRelease({
				apiRoot: "https://api.example/repos/nartc/nartctl",
				commit,
				notesPath,
				releaseRoot,
				repository: "nartc/nartctl",
				request,
				tag,
				token: "workflow-token",
			});

			expect(calls).toHaveLength(10);
			const createBody = JSON.parse(calls[2].init.body);
			expect(createBody).toMatchObject({
				body: "## What's changed\n\n- add readiness\n",
				draft: true,
				tag_name: tag,
				target_commitish: commit,
			});
			expect(calls[3].url).toContain(
				`?name=${encodeURIComponent(`nartctl-controller_${tag}_darwin_arm64.tar.gz`)}`,
			);
			expect(calls[9].init).toMatchObject({
				body: JSON.stringify({ draft: false }),
				method: "PATCH",
			});
			expect(calls[0].init.headers.Authorization).toBe("Bearer workflow-token");
		});
	});

	it("refuses to take over an existing version tag", async () => {
		await withReleaseFiles(async ({ notesPath, releaseRoot }) => {
			const responses = [new Response(null, { status: 404 }), jsonResponse({ ref: tag })];
			await expect(
				publishRelease({
					apiRoot: "https://api.example/repos/nartc/nartctl",
					commit,
					notesPath,
					releaseRoot,
					repository: "nartc/nartctl",
					request: async () => responses.shift(),
					tag,
					token: "workflow-token",
				}),
			).rejects.toThrow(`Tag ${tag} already exists`);
		});
	});
});
