import { spawnSync } from "node:child_process";

const result = spawnSync("goimports", ["-l", "./cmd", "./internal"], {
  encoding: "utf8",
});
if (result.status !== 0) {
  process.stderr.write(result.stderr ?? "goimports failed\n");
  process.exit(1);
}
if ((result.stdout ?? "").trim().length > 0) {
  process.stderr.write("Go files require goimports:\n");
  process.stderr.write(result.stdout);
  process.exit(1);
}
