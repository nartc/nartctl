import { readdir, readFile } from "node:fs/promises";
import { resolve } from "node:path";

const token = process.env.GITHUB_TOKEN;
const repository = process.env.GITHUB_REPOSITORY;
const tag = process.env.GITHUB_REF_NAME;
if (token === undefined || repository === undefined || tag === undefined) {
  throw new Error("GITHUB_TOKEN, GITHUB_REPOSITORY, and GITHUB_REF_NAME are required");
}
if (!/^v\d+\.\d+\.\d+$/.test(tag)) {
  throw new Error(`Refusing to publish non-version tag ${tag}`);
}

const headers = {
  Accept: "application/vnd.github+json",
  Authorization: `Bearer ${token}`,
  "X-GitHub-Api-Version": "2022-11-28",
};
const apiRoot = `https://api.github.com/repos/${repository}`;
const existing = await fetch(`${apiRoot}/releases/tags/${encodeURIComponent(tag)}`, { headers });
if (existing.status !== 404) {
  throw new Error(`Release ${tag} already exists or cannot be checked (HTTP ${existing.status})`);
}

const created = await fetch(`${apiRoot}/releases`, {
  body: JSON.stringify({ draft: true, name: tag, tag_name: tag }),
  headers: { ...headers, "Content-Type": "application/json" },
  method: "POST",
});
if (!created.ok) {
  throw new Error(`Creating release failed with HTTP ${created.status}: ${await created.text()}`);
}
const releaseData = await created.json();
if (typeof releaseData.id !== "number" || typeof releaseData.upload_url !== "string") {
  throw new Error("GitHub returned an invalid release response");
}
const uploadRoot = releaseData.upload_url.replace("{?name,label}", "");
const releaseRoot = resolve(import.meta.dirname, "../../dist/release");
for (const name of (await readdir(releaseRoot)).sort()) {
  const body = await readFile(resolve(releaseRoot, name));
  const uploaded = await fetch(`${uploadRoot}?name=${encodeURIComponent(name)}`, {
    body,
    headers: { ...headers, "Content-Type": "application/octet-stream" },
    method: "POST",
  });
  if (!uploaded.ok) {
    throw new Error(
      `Uploading ${name} failed with HTTP ${uploaded.status}: ${await uploaded.text()}`,
    );
  }
}
const published = await fetch(`${apiRoot}/releases/${releaseData.id}`, {
  body: JSON.stringify({ draft: false }),
  headers: { ...headers, "Content-Type": "application/json" },
  method: "PATCH",
});
if (!published.ok) {
  throw new Error(
    `Publishing release failed with HTTP ${published.status}: ${await published.text()}`,
  );
}
