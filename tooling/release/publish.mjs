import { createHash } from "node:crypto";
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

const assertDraftRelease = ({ commit, releaseData, releaseNotes, tag }) => {
	if (
		typeof releaseData?.id !== "number" ||
		typeof releaseData.upload_url !== "string" ||
		!Array.isArray(releaseData.assets)
	) {
		throw new Error("GitHub returned an invalid draft release response");
	}
	if (
		releaseData.tag_name !== tag ||
		releaseData.name !== tag ||
		releaseData.draft !== true ||
		releaseData.target_commitish !== commit ||
		releaseData.body !== releaseNotes
	) {
		throw new Error(`Refusing to use draft release ${tag} with unexpected content or state`);
	}
};

const assertReleaseAsset = ({ asset, expected, tag }) => {
	if (
		asset?.name !== expected.name ||
		asset.state !== "uploaded" ||
		asset.size !== expected.body.byteLength ||
		asset.digest !== expected.digest
	) {
		throw new Error(`Refusing to use unverified release asset ${expected.name} for ${tag}`);
	}
};

const assertTag = ({ commit, tag, tagData }) => {
	if (
		tagData?.ref !== `refs/tags/${tag}` ||
		tagData?.object?.type !== "commit" ||
		tagData.object.sha !== commit
	) {
		throw new Error(`Tag ${tag} does not resolve directly to ${commit}`);
	}
};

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
	const assetMetadata = new Map(
		await Promise.all(
			releaseAssets.map(async (name) => {
				const body = await readFile(resolve(releaseRoot, name));
				if (body.byteLength === 0) {
					throw new Error(`Refusing to publish empty release asset ${name}`);
				}
				return [
					name,
					{
						body,
						digest: `sha256:${createHash("sha256").update(body).digest("hex")}`,
						name,
					},
				];
			}),
		),
	);

	const headers = {
		Accept: "application/vnd.github+json",
		Authorization: `Bearer ${token}`,
		"X-GitHub-Api-Version": apiVersion,
	};
	const selectedApiRoot = apiRoot ?? `https://api.github.com/repos/${repository}`;
	const releasesResponse = await request(`${selectedApiRoot}/releases?per_page=100`, { headers });
	if (!releasesResponse.ok) {
		throw new Error(`Reading releases failed with HTTP ${releasesResponse.status}`);
	}
	const releases = await releasesResponse.json();
	if (!Array.isArray(releases)) {
		throw new Error("GitHub returned an invalid releases response");
	}
	const matchingReleases = releases.filter((release) => release?.tag_name === tag);
	if (matchingReleases.length > 1) {
		throw new Error(`Refusing ambiguous release state for ${tag}`);
	}

	let releaseData = matchingReleases[0];
	if (releaseData !== undefined) {
		if (releaseData.draft !== true) {
			throw new Error(`Release ${tag} already exists`);
		}
		assertDraftRelease({ commit, releaseData, releaseNotes, tag });
	}

	const existingTagResponse = await request(
		`${selectedApiRoot}/git/ref/tags/${encodeURIComponent(tag)}`,
		{ headers },
	);
	let tagExists = false;
	if (existingTagResponse.ok) {
		if (releaseData === undefined) {
			throw new Error(`Refusing existing tag ${tag} without a matching draft release`);
		}
		assertTag({ commit, tag, tagData: await existingTagResponse.json() });
		tagExists = true;
	} else if (existingTagResponse.status !== 404) {
		throw new Error(`Reading tag ${tag} failed with HTTP ${existingTagResponse.status}`);
	}

	if (releaseData === undefined) {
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
		releaseData = await created.json();
		assertDraftRelease({ commit, releaseData, releaseNotes, tag });
	}

	const existingAssetNames = new Set();
	for (const asset of releaseData.assets) {
		if (typeof asset?.name !== "string" || existingAssetNames.has(asset.name)) {
			throw new Error(`Refusing ambiguous release asset state for ${tag}`);
		}
		existingAssetNames.add(asset.name);
		const expected = assetMetadata.get(asset.name);
		if (expected === undefined) {
			throw new Error(`Refusing unexpected release asset ${asset.name} for ${tag}`);
		}
		assertReleaseAsset({ asset, expected, tag });
	}

	const uploadRoot = releaseData.upload_url.replace("{?name,label}", "");
	for (const name of releaseAssets) {
		if (existingAssetNames.has(name)) {
			continue;
		}
		const expected = assetMetadata.get(name);
		if (expected === undefined) {
			throw new Error(`Release asset ${name} was not prepared for upload`);
		}
		const uploaded = await request(`${uploadRoot}?name=${encodeURIComponent(name)}`, {
			body: expected.body,
			headers: { ...headers, "Content-Type": "application/octet-stream" },
			method: "POST",
		});
		if (!uploaded.ok) {
			throw new Error(
				`Uploading ${name} failed with HTTP ${uploaded.status}: ${await uploaded.text()}`,
			);
		}
		assertReleaseAsset({ asset: await uploaded.json(), expected, tag });
	}

	if (!tagExists) {
		const createdTag = await request(`${selectedApiRoot}/git/refs`, {
			body: JSON.stringify({ ref: `refs/tags/${tag}`, sha: commit }),
			headers: { ...headers, "Content-Type": "application/json" },
			method: "POST",
		});
		if (!createdTag.ok) {
			throw new Error(
				`Creating tag ${tag} failed with HTTP ${createdTag.status}: ${await createdTag.text()}`,
			);
		}
		assertTag({ commit, tag, tagData: await createdTag.json() });
	}
	const verifiedTag = await request(
		`${selectedApiRoot}/git/ref/tags/${encodeURIComponent(tag)}`,
		{ headers },
	);
	if (!verifiedTag.ok) {
		throw new Error(`Reading created tag failed with HTTP ${verifiedTag.status}`);
	}
	assertTag({ commit, tag, tagData: await verifiedTag.json() });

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
	const publishedData = await published.json();
	if (publishedData?.tag_name !== tag || publishedData.draft !== false) {
		throw new Error("GitHub published a release with unexpected identity or state");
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
		releaseRoot:
			process.env.NARTCTL_RELEASE_ROOT ?? resolve(import.meta.dirname, "../../dist/release"),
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
