import { spawnSync } from "node:child_process";
import { resolve } from "node:path";

import { describe, expect, it } from "vitest";

const repositoryRoot = resolve(import.meta.dirname, "..");

describe("Host installer entrypoint", () => {
	it("loads its runtime dependencies before validating arguments", () => {
		const result = spawnSync("pnpm", ["run", "install:host"], {
			cwd: repositoryRoot,
			encoding: "utf8",
		});
		const output = `${result.stdout}${result.stderr}`;

		expect(result.status).toBe(1);
		expect(output).toContain("HostInstallError");
		expect(output).toContain(
			'{"_tag":"HostInstallError","detail":"usage: mise run install:host -- tower vX.Y.Z"}',
		);
		expect(output).not.toContain("ERR_MODULE_NOT_FOUND");
	});
});
