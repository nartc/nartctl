import { spawnSync } from "node:child_process";
import { appendFileSync, mkdirSync, writeFileSync } from "node:fs";
import { resolve } from "node:path";
import { pathToFileURL } from "node:url";

const releaseTagPattern = /^v(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$/;
const repositoryPattern = /^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/;
const maximumReleaseCommits = 500;
const maximumReleaseNotesBytes = 1024 * 1024;

const categoryOrder = [
	"Breaking changes",
	"Features",
	"Fixes",
	"Performance",
	"Documentation",
	"Maintenance",
];

const categoryFor = (type, breaking) => {
	if (breaking) {
		return "Breaking changes";
	}
	switch (type) {
		case "feat":
			return "Features";
		case "fix":
			return "Fixes";
		case "perf":
			return "Performance";
		case "docs":
			return "Documentation";
		default:
			return "Maintenance";
	}
};

const escapeMarkdown = (value) =>
	value.replaceAll("\\", "\\\\").replaceAll("[", "\\[").replaceAll("]", "\\]");

export const bumpReleaseTag = (previousTag, bump) => {
	const match = releaseTagPattern.exec(previousTag);
	if (match === null) {
		throw new Error(`Previous release must be an exact vX.Y.Z tag, received ${previousTag}`);
	}
	const major = Number.parseInt(match[1], 10);
	const minor = Number.parseInt(match[2], 10);
	const patch = Number.parseInt(match[3], 10);
	if (![major, minor, patch].every(Number.isSafeInteger)) {
		throw new Error(`Previous release exceeds JavaScript's safe integer range: ${previousTag}`);
	}
	switch (bump) {
		case "patch":
			return `v${major}.${minor}.${patch + 1}`;
		case "minor":
			return `v${major}.${minor + 1}.0`;
		case "major":
			return `v${major + 1}.0.0`;
		default:
			throw new Error(`Release bump must be patch, minor, or major, received ${bump}`);
	}
};

export const classifyCommit = (subject) => {
	const match = /^([a-z][a-z0-9-]*)(?:\(([^()\r\n]+)\))?(!)?: (.+)$/.exec(subject);
	if (match === null) {
		return { category: "Maintenance", description: subject, prefix: "" };
	}
	const type = match[1];
	const scope = match[2];
	const breaking = match[3] === "!";
	const description = match[4];
	const label = scope ?? (categoryFor(type, breaking) === "Maintenance" ? type : undefined);
	return {
		category: categoryFor(type, breaking),
		description,
		prefix: label === undefined ? "" : `**${escapeMarkdown(label)}:** `,
	};
};

export const renderReleaseNotes = ({ commit, commits, previousTag, repository, version }) => {
	if (!releaseTagPattern.test(previousTag) || !releaseTagPattern.test(version)) {
		throw new Error("Release notes require exact vX.Y.Z tags");
	}
	if (!/^[0-9a-f]{40}$/.test(commit)) {
		throw new Error("Release notes require a full lowercase Git commit SHA");
	}
	if (!repositoryPattern.test(repository)) {
		throw new Error(`Invalid GitHub repository ${repository}`);
	}
	if (commits.length === 0) {
		throw new Error(`No commits exist between ${previousTag} and ${version}`);
	}
	if (commits.length > maximumReleaseCommits) {
		throw new Error(`Release contains more than ${maximumReleaseCommits} commits`);
	}

	const groups = new Map(categoryOrder.map((category) => [category, []]));
	for (const entry of commits) {
		if (!/^[0-9a-f]{40}$/.test(entry.sha) || entry.subject.trim().length === 0) {
			throw new Error("Release history contains an invalid commit");
		}
		const classified = classifyCommit(entry.subject.trim());
		const shortCommit = entry.sha.slice(0, 7);
		groups
			.get(classified.category)
			?.push(
				`- ${classified.prefix}${escapeMarkdown(classified.description)} ([${shortCommit}](https://github.com/${repository}/commit/${entry.sha}))`,
			);
	}

	const sections = [];
	for (const category of categoryOrder) {
		const entries = groups.get(category) ?? [];
		if (entries.length > 0) {
			sections.push(`### ${category}\n\n${entries.join("\n")}`);
		}
	}
	const shortCommit = commit.slice(0, 7);
	const notes = [
		"## What's changed",
		"",
		sections.join("\n\n"),
		"",
		`Released from [\`${shortCommit}\`](https://github.com/${repository}/commit/${commit}).`,
		"",
		`**Full changelog:** [\`${previousTag}...${version}\`](https://github.com/${repository}/compare/${previousTag}...${version})`,
		"",
	].join("\n");
	if (Buffer.byteLength(notes) > maximumReleaseNotesBytes) {
		throw new Error("Release notes exceed the 1 MiB publication bound");
	}
	return notes;
};

const runGit = (repositoryRoot, arguments_) => {
	const result = spawnSync("git", arguments_, {
		cwd: repositoryRoot,
		encoding: "utf8",
		maxBuffer: maximumReleaseNotesBytes,
	});
	if (result.status !== 0) {
		throw new Error(result.stderr.trim() || `git ${arguments_.join(" ")} failed`);
	}
	return result.stdout.trim();
};

const readReleaseCommits = (repositoryRoot, previousTag) =>
	runGit(repositoryRoot, ["log", "--reverse", "--format=%H%x09%s", `${previousTag}..HEAD`])
		.split("\n")
		.filter((line) => line.length > 0)
		.map((line) => {
			const separator = line.indexOf("\t");
			if (separator < 0) {
				throw new Error("Git returned an invalid release-history record");
			}
			return { sha: line.slice(0, separator), subject: line.slice(separator + 1) };
		});

export const createReleasePlan = ({ bump, repository, repositoryRoot }) => {
	if (runGit(repositoryRoot, ["status", "--short"]).length > 0) {
		throw new Error("Release planning requires a clean working tree");
	}
	const previousTag = runGit(repositoryRoot, [
		"tag",
		"--merged",
		"HEAD",
		"--list",
		"v*",
		"--sort=-v:refname",
	])
		.split("\n")
		.find((tag) => releaseTagPattern.test(tag));
	if (previousTag === undefined) {
		throw new Error("Release planning requires a reachable vX.Y.Z release tag");
	}
	const version = bumpReleaseTag(previousTag, bump);
	if (runGit(repositoryRoot, ["tag", "--list", version]).length > 0) {
		throw new Error(`Release tag ${version} already exists`);
	}
	const commit = runGit(repositoryRoot, ["rev-parse", "HEAD"]);
	const commits = readReleaseCommits(repositoryRoot, previousTag);
	return {
		commit,
		commits,
		notes: renderReleaseNotes({ commit, commits, previousTag, repository, version }),
		previousTag,
		version,
	};
};

const main = () => {
	const repositoryRoot = resolve(import.meta.dirname, "../..");
	const bump = process.env.RELEASE_BUMP ?? process.argv[2];
	const repository = process.env.GITHUB_REPOSITORY ?? "nartc/nartctl";
	if (bump === undefined || process.argv.length > 3) {
		throw new Error("usage: RELEASE_BUMP=<patch|minor|major> node tooling/release/plan.mjs");
	}
	const plan = createReleasePlan({ bump, repository, repositoryRoot });
	const notesPath = resolve(repositoryRoot, "dist/release-notes.md");
	mkdirSync(resolve(repositoryRoot, "dist"), { recursive: true });
	writeFileSync(notesPath, plan.notes, { encoding: "utf8", mode: 0o600 });
	if (process.env.GITHUB_OUTPUT !== undefined) {
		appendFileSync(
			process.env.GITHUB_OUTPUT,
			`version=${plan.version}\nprevious_tag=${plan.previousTag}\ncommit=${plan.commit}\nnotes_path=${notesPath}\n`,
		);
	}
	process.stdout.write(
		`${JSON.stringify({ commit: plan.commit, previousTag: plan.previousTag, version: plan.version })}\n`,
	);
};

const invokedPath =
	process.argv[1] === undefined ? undefined : pathToFileURL(resolve(process.argv[1])).href;
if (invokedPath === import.meta.url) {
	main();
}
