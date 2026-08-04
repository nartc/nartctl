import { resolve } from "node:path";
import { pathToFileURL } from "node:url";

const apiVersion = "2026-03-10";
const commitPattern = /^[0-9a-f]{40}$/;
const repositoryPattern = /^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/;

export const requireSuccessfulCi = async ({
	apiRoot,
	commit,
	repository,
	request = fetch,
	token,
}) => {
	if (!repositoryPattern.test(repository)) {
		throw new Error(`Refusing to inspect CI for invalid repository ${repository}`);
	}
	if (!commitPattern.test(commit)) {
		throw new Error("CI verification requires a full lowercase Git commit SHA");
	}
	if (typeof token !== "string" || token.length === 0) {
		throw new Error("CI verification requires a GitHub token");
	}

	const query = new URLSearchParams({
		branch: "main",
		event: "push",
		head_sha: commit,
		per_page: "100",
		status: "success",
	});
	const selectedApiRoot = apiRoot ?? `https://api.github.com/repos/${repository}`;
	const response = await request(
		`${selectedApiRoot}/actions/workflows/ci.yml/runs?${query.toString()}`,
		{
			headers: {
				Accept: "application/vnd.github+json",
				Authorization: `Bearer ${token}`,
				"X-GitHub-Api-Version": apiVersion,
			},
		},
	);
	if (!response.ok) {
		throw new Error(`Reading CI workflow runs failed with HTTP ${response.status}`);
	}

	const body = await response.json();
	if (!Array.isArray(body?.workflow_runs)) {
		throw new Error("GitHub returned an invalid CI workflow-runs response");
	}
	const run = body.workflow_runs.find(
		(candidate) =>
			Number.isSafeInteger(candidate?.id) &&
			candidate.head_sha === commit &&
			candidate.head_branch === "main" &&
			candidate.event === "push" &&
			candidate.status === "completed" &&
			candidate.conclusion === "success" &&
			typeof candidate.html_url === "string" &&
			candidate.html_url.length > 0,
	);
	if (run === undefined) {
		throw new Error(`Release source ${commit} has no successful CI push run on main`);
	}

	return { id: run.id, url: run.html_url };
};

const main = async () => {
	const token = process.env.GITHUB_TOKEN;
	const repository = process.env.GITHUB_REPOSITORY;
	const commit = process.env.NARTCTL_COMMIT;
	if (token === undefined || repository === undefined || commit === undefined) {
		throw new Error("GITHUB_TOKEN, GITHUB_REPOSITORY, and NARTCTL_COMMIT are required");
	}
	const run = await requireSuccessfulCi({ commit, repository, token });
	process.stdout.write(`Verified successful CI run ${run.id}: ${run.url}\n`);
};

const invokedPath =
	process.argv[1] === undefined ? undefined : pathToFileURL(resolve(process.argv[1])).href;
if (invokedPath === import.meta.url) {
	await main();
}
