import { createHash } from "node:crypto";
import { appendFileSync, mkdirSync, rmSync, writeFileSync } from "node:fs";
import { resolve } from "node:path";
import { pathToFileURL } from "node:url";

const apiVersion = "2026-03-10";
const maximumAssetBytes = 512 * 1024 * 1024;
const commitPattern = /^[0-9a-f]{40}$/;

const expectedReleaseAssets = (tag) =>
	[
		`nartctl-controller_${tag}_darwin_arm64.tar.gz`,
		`nartctl-guest_${tag}_linux_amd64`,
		`nartctl-guest_${tag}_linux_arm64`,
		`nartctl-host_${tag}_darwin_arm64`,
		`nartctl-host_${tag}_linux_amd64`,
		`nartctl-image-builder_${tag}_linux_amd64.oci.tar`,
		`nartctl-image-builder_${tag}_linux_arm64.oci.tar`,
		`nartctl-kernel_${tag}_linux_amd64`,
	].sort();

export const prepareReleaseSource = async ({
	apiRoot,
	commit,
	releaseRoot,
	repository,
	request = fetch,
	tag,
	token,
}) => {
	if (!/^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/.test(repository)) {
		throw new Error(`Refusing to prepare invalid repository ${repository}`);
	}
	if (!/^v(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$/.test(tag)) {
		throw new Error(`Refusing to prepare non-version tag ${tag}`);
	}
	if (!commitPattern.test(commit)) {
		throw new Error("Release preparation requires a full lowercase Git commit SHA");
	}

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
	if (matchingReleases.length === 0) {
		return { commit, resuming: false };
	}
	if (matchingReleases.length > 1) {
		throw new Error(`Refusing ambiguous release state for ${tag}`);
	}

	const draft = matchingReleases[0];
	if (
		draft?.draft !== true ||
		draft.name !== tag ||
		!Array.isArray(draft.assets) ||
		!commitPattern.test(draft.target_commitish) ||
		draft.target_commitish !== commit
	) {
		throw new Error(
			`Refusing to resume release ${tag} unless its source is the exact selected main commit`,
		);
	}

	const expectedNames = expectedReleaseAssets(tag);
	const actualNames = draft.assets.map((asset) => asset?.name).sort();
	if (JSON.stringify(actualNames) !== JSON.stringify(expectedNames)) {
		throw new Error(`Refusing to resume ${tag} without its exact release asset matrix`);
	}

	for (const asset of draft.assets) {
		if (
			typeof asset.id !== "number" ||
			asset.state !== "uploaded" ||
			!Number.isSafeInteger(asset.size) ||
			asset.size <= 0 ||
			asset.size > maximumAssetBytes ||
			!/^sha256:[0-9a-f]{64}$/.test(asset.digest) ||
			asset.url !== `${selectedApiRoot}/releases/assets/${asset.id}`
		) {
			throw new Error(`Refusing invalid release asset metadata for ${asset.name}`);
		}
	}

	rmSync(releaseRoot, { force: true, recursive: true });
	mkdirSync(releaseRoot, { recursive: true });
	for (const asset of draft.assets) {
		const downloaded = await request(asset.url, {
			headers: { ...headers, Accept: "application/octet-stream" },
		});
		if (!downloaded.ok) {
			throw new Error(`Downloading ${asset.name} failed with HTTP ${downloaded.status}`);
		}
		const body = Buffer.from(await downloaded.arrayBuffer());
		const digest = `sha256:${createHash("sha256").update(body).digest("hex")}`;
		if (body.byteLength !== asset.size || digest !== asset.digest) {
			throw new Error(`Downloaded release asset ${asset.name} failed exact verification`);
		}
		writeFileSync(resolve(releaseRoot, asset.name), body, { mode: 0o600 });
	}

	return { commit: draft.target_commitish, resuming: true };
};

const main = async () => {
	const token = process.env.GITHUB_TOKEN;
	const repository = process.env.GITHUB_REPOSITORY;
	const tag = process.env.NARTCTL_VERSION;
	const commit = process.env.NARTCTL_COMMIT;
	if (
		token === undefined ||
		repository === undefined ||
		tag === undefined ||
		commit === undefined
	) {
		throw new Error(
			"GITHUB_TOKEN, GITHUB_REPOSITORY, NARTCTL_VERSION, and NARTCTL_COMMIT are required",
		);
	}
	const source = await prepareReleaseSource({
		commit,
		releaseRoot: resolve(import.meta.dirname, "../../dist/release"),
		repository,
		tag,
		token,
	});
	if (process.env.GITHUB_OUTPUT !== undefined) {
		appendFileSync(
			process.env.GITHUB_OUTPUT,
			`commit=${source.commit}\nresuming=${source.resuming}\n`,
		);
	}
	process.stdout.write(`${JSON.stringify(source)}\n`);
};

const invokedPath =
	process.argv[1] === undefined ? undefined : pathToFileURL(resolve(process.argv[1])).href;
if (invokedPath === import.meta.url) {
	await main();
}
