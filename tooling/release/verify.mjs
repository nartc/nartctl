import { spawnSync } from "node:child_process";
import { readdirSync, statSync } from "node:fs";
import { resolve } from "node:path";

const repositoryRoot = resolve(import.meta.dirname, "../..");
const releaseRoot = resolve(repositoryRoot, "dist/release");

const capture = (args) => {
  const result = spawnSync("git", args, { cwd: repositoryRoot, encoding: "utf8" });
  if (result.status !== 0) {
    process.stderr.write(result.stderr);
    process.exit(result.status ?? 1);
  }
  return result.stdout.trim();
};

const tag = process.env.NARTCTL_VERSION ?? capture(["describe", "--tags", "--exact-match", "HEAD"]);
if (!/^v\d+\.\d+\.\d+$/.test(tag) || capture(["status", "--short"]).length > 0) {
  throw new Error("Release verification requires an exact vX.Y.Z tag and clean working tree");
}

const expected = [
  `nartctl-controller_${tag}_darwin_arm64.tar.gz`,
  `nartctl-guest_${tag}_linux_amd64`,
  `nartctl-guest_${tag}_linux_arm64`,
  `nartctl-host_${tag}_darwin_arm64`,
  `nartctl-host_${tag}_linux_amd64`,
].sort();
const actual = readdirSync(releaseRoot).sort();
if (JSON.stringify(actual) !== JSON.stringify(expected)) {
  throw new Error(
    `Release asset matrix mismatch:\nexpected ${expected.join("\n")}\nactual ${actual.join("\n")}`,
  );
}
for (const name of actual) {
  if (statSync(resolve(releaseRoot, name)).size === 0) {
    throw new Error(`Release asset is empty: ${name}`);
  }
}
