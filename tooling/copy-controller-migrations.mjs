import { cpSync, rmSync } from "node:fs";
import { resolve } from "node:path";

const repositoryRoot = resolve(import.meta.dirname, "..");
const source = resolve(repositoryRoot, "apps/controller/src/migrations");
const destination = resolve(repositoryRoot, "apps/controller/dist/migrations");

rmSync(destination, { force: true, recursive: true });
cpSync(source, destination, { recursive: true });
