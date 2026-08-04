import { readdir, readFile } from "node:fs/promises";
import { resolve } from "node:path";
import { pathToFileURL } from "node:url";

const apiVersion = "2026-03-10";
const maximumReleaseNotesBytes = 1024 * 1024;

const expectedReleaseAssets = (tag) =>
	[
		`nartctl-controller_${tag}_darwin_arm64.tar.gz`,
		`nartctl-guest_${tag}_linux_amd64`,
		`nartctl-guest_${tag}_linux_arm64`,
		`nartctl-host_${tag}_darwin_arm64`,
		`nartctl-host_${tag}_linux_amd64`,
	].sort();

export const publishRelease = async ({
	apiRoot,
	commit,
	notesPath,
	releaseRoot,
	repository,
	request = fetch,
	tag,
	token,
}) => {
	if (!/^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/.test(repository)) {
		throw new Error(`Refusing to publish invalid repository ${repository}`);
	}
	if (!/^v(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$/.test(tag)) {
		throw new Error(`Refusing to publish non-version tag ${tag}`);
	}
	if (!/^[0-9a-f]{40}$/.test(commit)) {
		throw new Error("Refusing to publish without a full lowercase Git commit SHA");
	}

	const releaseNotes = await readFile(notesPath, "utf8");
	if (releaseNotes.length === 0 || Buffer.byteLength(releaseNotes) > maximumReleaseNotesBytes) {
		throw new Error("Release notes must contain between 1 byte and 1 MiB");
	}
	const releaseAssets = (await readdir(releaseRoot)).sort();
	const expectedAssets = expectedReleaseAssets(tag);
	if (JSON.stringify(releaseAssets) !== JSON.stringify(expectedAssets)) {
		throw new Error("Refusing to publish an incomplete or unexpected release asset matrix");
	}
	const assetBodies = new Map(
		await Promise.all(
			releaseAssets.map(async (name) => {
				const body = await readFile(resolve(releaseRoot, name));
				if (body.byteLength === 0) {
					throw new Error(`Refusing to publish empty release asset ${name}`);
				}
				return [name, body];
			}),
		),
	);

	const headers = {
		Accept: "application/vnd.github+json",
		Authorization: `Bearer ${token}`,
		"X-GitHub-Api-Version": apiVersion,
	};
	const selectedApiRoot = apiRoot ?? `https://api.github.com/repos/${repository}`;
	const existing = await request(`${selectedApiRoot}/releases/tags/${encodeURIComponent(tag)}`, {
		headers,
	});
	if (existing.status !== 404) {
		throw new Error(
			`Release ${tag} already exists or cannot be checked (HTTP ${existing.status})`,
		);
	}
	const existingTag = await request(
		`${selectedApiRoot}/git/ref/tags/${encodeURIComponent(tag)}`,
		{ headers },
	);
	if (existingTag.status !== 404) {
		throw new Error(
			`Tag ${tag} already exists or cannot be checked (HTTP ${existingTag.status})`,
		);
	}

	const created = await request(`${selectedApiRoot}/releases`, {
		body: JSON.stringify({
			body: releaseNotes,
			draft: true,
			name: tag,
			tag_name: tag,
			target_commitish: commit,
		}),
		headers: { ...headers, "Content-Type": "application/json" },
		method: "POST",
	});
	if (!created.ok) {
		throw new Error(
			`Creating release failed with HTTP ${created.status}: ${await created.text()}`,
		);
	}
	const releaseData = await created.json();
	if (typeof releaseData.id !== "number" || typeof releaseData.upload_url !== "string") {
		throw new Error("GitHub returned an invalid release response");
	}
	if (releaseData.tag_name !== tag || releaseData.draft !== true) {
		throw new Error("GitHub created a release with unexpected identity or state");
	}
	const uploadRoot = releaseData.upload_url.replace("{?name,label}", "");
	for (const name of releaseAssets) {
		const body = assetBodies.get(name);
		if (body === undefined) {
			throw new Error(`Release asset ${name} was not prepared for upload`);
		}
		const uploaded = await request(`${uploadRoot}?name=${encodeURIComponent(name)}`, {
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
	const publishedTag = await request(
		`${selectedApiRoot}/git/ref/tags/${encodeURIComponent(tag)}`,
		{ headers },
	);
	if (!publishedTag.ok) {
		throw new Error(`Reading created tag failed with HTTP ${publishedTag.status}`);
	}
	const tagData = await publishedTag.json();
	if (tagData?.object?.type !== "commit" || tagData.object.sha !== commit) {
		throw new Error(`Created tag ${tag} does not resolve directly to ${commit}`);
	}
	const published = await request(`${selectedApiRoot}/releases/${releaseData.id}`, {
		body: JSON.stringify({ draft: false }),
		headers: { ...headers, "Content-Type": "application/json" },
		method: "PATCH",
	});
	if (!published.ok) {
		throw new Error(
			`Publishing release failed with HTTP ${published.status}: ${await published.text()}`,
		);
	}
};

const main = async () => {
	const token = process.env.GITHUB_TOKEN;
	const repository = process.env.GITHUB_REPOSITORY;
	const tag = process.env.NARTCTL_VERSION;
	const commit = process.env.NARTCTL_COMMIT;
	const notesPath = process.env.NARTCTL_RELEASE_NOTES;
	if (
		token === undefined ||
		repository === undefined ||
		tag === undefined ||
		commit === undefined ||
		notesPath === undefined
	) {
		throw new Error(
			"GITHUB_TOKEN, GITHUB_REPOSITORY, NARTCTL_VERSION, NARTCTL_COMMIT, and NARTCTL_RELEASE_NOTES are required",
		);
	}
	await publishRelease({
		commit,
		notesPath,
		releaseRoot: resolve(import.meta.dirname, "../../dist/release"),
		repository,
		tag,
		token,
	});
};

const invokedPath =
	process.argv[1] === undefined ? undefined : pathToFileURL(resolve(process.argv[1])).href;
if (invokedPath === import.meta.url) {
	await main();
}
