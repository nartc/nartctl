import { spawnSync } from "node:child_process";
import { cpSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

const fixtureDirectory = mkdtempSync(join(tmpdir(), "nartctl-biome-policy-"));
let result;
try {
  cpSync("tooling/biome/no-module-mocking.grit", join(fixtureDirectory, "policy.grit"));
  cpSync("tooling/biome/fixture/module-mocking.ts", join(fixtureDirectory, "module-mocking.ts"));
  writeFileSync(
    join(fixtureDirectory, "biome.json"),
    JSON.stringify({
      linter: { enabled: true, rules: { preset: "none" } },
      plugins: ["./policy.grit"],
    }),
  );
  result = spawnSync(
    "pnpm",
    [
      "exec",
      "biome",
      "lint",
      `--config-path=${join(fixtureDirectory, "biome.json")}`,
      join(fixtureDirectory, "module-mocking.ts"),
    ],
    { encoding: "utf8" },
  );
} finally {
  rmSync(fixtureDirectory, { force: true, recursive: true });
}

const output = `${result.stdout ?? ""}${result.stderr ?? ""}`;
if (result.status === 0 || !output.includes("Module mocking is forbidden")) {
  process.stderr.write(output);
  process.stderr.write("The Biome module-mocking policy fixture did not fail as required.\n");
  process.exit(1);
}
