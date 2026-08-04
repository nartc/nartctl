import { execFileSync } from "node:child_process";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { describe, expect, it } from "vitest";

import { bumpReleaseTag, classifyCommit, createReleasePlan, renderReleaseNotes } from "./plan.mjs";

const firstCommit = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";
const secondCommit = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb";

describe("release planning", () => {
	it.each([
		["patch", "v0.1.1"],
		["minor", "v0.2.0"],
		["major", "v1.0.0"],
	])("calculates a %s release", (bump, expected) => {
		expect(bumpReleaseTag("v0.1.0", bump)).toBe(expected);
	});

	it("rejects malformed tags and bump choices", () => {
		expect(() => bumpReleaseTag("0.1.0", "patch")).toThrow("exact vX.Y.Z");
		expect(() => bumpReleaseTag("v0.1.0", "latest")).toThrow("patch, minor, or major");
	});

	it("classifies conventional and fallback commit subjects", () => {
		expect(classifyCommit("feat(host): add readiness")).toEqual({
			category: "Features",
			description: "add readiness",
			prefix: "**host:** ",
		});
		expect(classifyCommit("fix!: reject mutable input").category).toBe("Breaking changes");
		expect(classifyCommit("prepare release metadata").category).toBe("Maintenance");
	});

	it("renders grouped notes for direct main commits", () => {
		const notes = renderReleaseNotes({
			commit: secondCommit,
			commits: [
				{ sha: firstCommit, subject: "feat(host): add readiness" },
				{ sha: secondCommit, subject: "fix(release): preserve exact assets" },
			],
			previousTag: "v0.1.0",
			repository: "nartc/nartctl",
			version: "v0.2.0",
		});
		expect(notes).toContain("### Features\n\n- **host:** add readiness");
		expect(notes).toContain("### Fixes\n\n- **release:** preserve exact assets");
		expect(notes).toContain(`/compare/v0.1.0...v0.2.0`);
		expect(notes).toContain(
			`[\`bbbbbbb\`](https://github.com/nartc/nartctl/commit/${secondCommit})`,
		);
	});

	it("rejects empty release history", () => {
		expect(() =>
			renderReleaseNotes({
				commit: firstCommit,
				commits: [],
				previousTag: "v0.1.0",
				repository: "nartc/nartctl",
				version: "v0.1.1",
			}),
		).toThrow("No commits exist");
	});

	it("plans from the latest reachable release tag and exact Git history", () => {
		const repositoryRoot = mkdtempSync(join(tmpdir(), "nartctl-release-plan-"));
		const git = (...arguments_) =>
			execFileSync("git", arguments_, { cwd: repositoryRoot, encoding: "utf8" });
		try {
			git("init", "--quiet");
			git("config", "user.name", "nartctl test");
			git("config", "user.email", "nartctl@example.invalid");
			writeFileSync(join(repositoryRoot, "fixture.txt"), "first\n");
			git("add", "fixture.txt");
			git("commit", "--quiet", "-m", "feat(scaffold): create fixture");
			git("tag", "v0.1.0");
			writeFileSync(join(repositoryRoot, "fixture.txt"), "second\n");
			git("add", "fixture.txt");
			git("commit", "--quiet", "-m", "feat(host): add readiness");

			const plan = createReleasePlan({
				bump: "minor",
				repository: "nartc/nartctl",
				repositoryRoot,
			});
			expect(plan.previousTag).toBe("v0.1.0");
			expect(plan.version).toBe("v0.2.0");
			expect(plan.commits).toEqual([
				{ sha: git("rev-parse", "HEAD").trim(), subject: "feat(host): add readiness" },
			]);
			expect(plan.notes).toContain("### Features");
		} finally {
			rmSync(repositoryRoot, { force: true, recursive: true });
		}
	});
});
