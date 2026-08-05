import { spawnSync } from "node:child_process";
import { resolve } from "node:path";

import { describe, expect, it } from "vitest";

const repositoryRoot = resolve(import.meta.dirname, "..");

describe("M5 installer entrypoint", () => {
	it("loads its runtime dependencies before validating arguments", () => {
		const result = spawnSync("pnpm", ["run", "install:m5"], {
			cwd: repositoryRoot,
			encoding: "utf8",
		});
		const output = `${result.stdout}${result.stderr}`;

		expect(result.status).toBe(1);
		expect(output).toContain("M5InstallError");
		expect(output).toContain(
			'{"_tag":"M5InstallError","detail":"usage: mise run install:m5 -- vX.Y.Z"}',
		);
		expect(output).not.toContain("ERR_MODULE_NOT_FOUND");
	});
});
