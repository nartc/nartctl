import { describe, expect, it } from "vitest";

import { requireSuccessfulCi } from "./require-ci.mjs";

const apiRoot = "https://api.example/repos/nartc/nartctl";
const commit = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";

const jsonResponse = (body, status = 200) =>
	new Response(JSON.stringify(body), {
		headers: { "Content-Type": "application/json" },
		status,
	});

const successfulRun = (overrides = {}) => ({
	conclusion: "success",
	event: "push",
	head_branch: "main",
	head_sha: commit,
	html_url: "https://github.com/nartc/nartctl/actions/runs/42",
	id: 42,
	status: "completed",
	...overrides,
});

const requireCi = (request) =>
	requireSuccessfulCi({
		apiRoot,
		commit,
		repository: "nartc/nartctl",
		request,
		token: "workflow-token",
	});

describe("release CI verification", () => {
	it("accepts a successful main push run for the exact release commit", async () => {
		const calls = [];
		const run = await requireCi(async (url, init) => {
			calls.push({ init, url });
			return jsonResponse({ total_count: 1, workflow_runs: [successfulRun()] });
		});

		expect(run).toEqual({
			id: 42,
			url: "https://github.com/nartc/nartctl/actions/runs/42",
		});
		expect(calls).toHaveLength(1);
		const requestUrl = new URL(calls[0].url);
		expect(requestUrl.pathname).toBe("/repos/nartc/nartctl/actions/workflows/ci.yml/runs");
		expect(Object.fromEntries(requestUrl.searchParams)).toEqual({
			branch: "main",
			event: "push",
			head_sha: commit,
			per_page: "100",
			status: "success",
		});
		expect(calls[0].init.headers.Authorization).toBe("Bearer workflow-token");
	});

	it.each([
		["failed", { conclusion: "failure" }],
		["wrong commit", { head_sha: "b".repeat(40) }],
		["pull request", { event: "pull_request" }],
		["other branch", { head_branch: "feature" }],
	])("refuses a %s run", async (_description, overrides) => {
		await expect(
			requireCi(async () =>
				jsonResponse({ total_count: 1, workflow_runs: [successfulRun(overrides)] }),
			),
		).rejects.toThrow("has no successful CI push run on main");
	});

	it("refuses malformed and unsuccessful API responses", async () => {
		await expect(requireCi(async () => jsonResponse({}, 200))).rejects.toThrow(
			"invalid CI workflow-runs response",
		);
		await expect(requireCi(async () => jsonResponse({}, 403))).rejects.toThrow(
			"failed with HTTP 403",
		);
	});
});
