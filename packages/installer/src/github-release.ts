import { createHash } from "node:crypto";
import { join } from "node:path";

import { Effect, FileSystem, Schema, Stream } from "effect";
import { HttpClient, HttpClientRequest, HttpClientResponse } from "effect/unstable/http";

import {
	AssetDownloadError,
	AssetVerificationError,
	ReleaseContractError,
	ReleaseHttpError,
	ReleaseMetadataError,
} from "./errors.js";

export const maximumReleaseAssetBytes = 512 * 1024 * 1024;

export const ReleaseTag = Schema.String.check(Schema.isPattern(/^v\d+\.\d+\.\d+$/));
export type ReleaseTag = typeof ReleaseTag.Type;

export const Sha256Digest = Schema.String.check(Schema.isPattern(/^sha256:[0-9a-f]{64}$/));
export type Sha256Digest = typeof Sha256Digest.Type;

export const GitCommit = Schema.String.check(Schema.isPattern(/^[0-9a-f]{40}$/));
export type GitCommit = typeof GitCommit.Type;

const GitHubActor = Schema.Struct({
	login: Schema.String,
	id: Schema.Number,
	node_id: Schema.String,
	avatar_url: Schema.String,
	gravatar_id: Schema.NullOr(Schema.String),
	url: Schema.String,
	html_url: Schema.String,
	followers_url: Schema.String,
	following_url: Schema.String,
	gists_url: Schema.String,
	starred_url: Schema.String,
	subscriptions_url: Schema.String,
	organizations_url: Schema.String,
	repos_url: Schema.String,
	events_url: Schema.String,
	received_events_url: Schema.String,
	type: Schema.String,
	user_view_type: Schema.optional(Schema.String),
	site_admin: Schema.Boolean,
});

const GitHubReleaseAsset = Schema.Struct({
	url: Schema.String,
	id: Schema.Number,
	node_id: Schema.String,
	name: Schema.String,
	label: Schema.NullOr(Schema.String),
	uploader: GitHubActor,
	content_type: Schema.String,
	state: Schema.String,
	size: Schema.Number,
	digest: Schema.NullOr(Schema.String),
	download_count: Schema.Number,
	created_at: Schema.String,
	updated_at: Schema.String,
	browser_download_url: Schema.String,
});

const GitHubRelease = Schema.Struct({
	url: Schema.String,
	assets_url: Schema.String,
	upload_url: Schema.String,
	html_url: Schema.String,
	discussion_url: Schema.optional(Schema.String),
	id: Schema.Number,
	author: GitHubActor,
	node_id: Schema.String,
	tag_name: Schema.String,
	target_commitish: Schema.String,
	name: Schema.NullOr(Schema.String),
	draft: Schema.Boolean,
	immutable: Schema.Boolean,
	prerelease: Schema.Boolean,
	created_at: Schema.String,
	updated_at: Schema.String,
	published_at: Schema.NullOr(Schema.String),
	assets: Schema.Array(GitHubReleaseAsset),
	tarball_url: Schema.NullOr(Schema.String),
	zipball_url: Schema.NullOr(Schema.String),
	body: Schema.NullOr(Schema.String),
});

const GitHubGitObject = Schema.Struct({
	type: Schema.Literals(["commit", "tag"]),
	sha: GitCommit,
	url: Schema.String,
});

const GitHubGitReference = Schema.Struct({
	ref: Schema.String,
	node_id: Schema.String,
	url: Schema.String,
	object: GitHubGitObject,
});

const GitHubAnnotatedTag = Schema.Struct({
	node_id: Schema.String,
	tag: Schema.String,
	sha: GitCommit,
	url: Schema.String,
	message: Schema.String,
	tagger: Schema.Struct({
		name: Schema.String,
		email: Schema.String,
		date: Schema.String,
	}),
	object: GitHubGitObject,
	verification: Schema.Struct({
		verified: Schema.Boolean,
		reason: Schema.String,
		signature: Schema.NullOr(Schema.String),
		payload: Schema.NullOr(Schema.String),
		verified_at: Schema.optional(Schema.NullOr(Schema.String)),
	}),
});

export interface GitHubReleaseSource {
	readonly apiBaseUrl: URL;
	readonly owner: string;
	readonly repository: string;
	readonly token?: string;
}

export interface VerifiedReleaseAsset {
	readonly assetName: string;
	readonly commit: GitCommit;
	readonly digest: Sha256Digest;
	readonly path: string;
	readonly size: number;
	readonly tag: ReleaseTag;
}

const releaseHeaders = (token: string | undefined): Readonly<Record<string, string>> => {
	const common = {
		Accept: "application/vnd.github+json",
		"User-Agent": "nartctl-installer",
		"X-GitHub-Api-Version": "2026-03-10",
	};
	return token === undefined ? common : { ...common, Authorization: `Bearer ${token}` };
};

const assetHeaders = (token: string | undefined): Readonly<Record<string, string>> => {
	const common = {
		Accept: "application/octet-stream",
		"User-Agent": "nartctl-installer",
		"X-GitHub-Api-Version": "2026-03-10",
	};
	return token === undefined ? common : { ...common, Authorization: `Bearer ${token}` };
};

const ensureDownloadUrl = Effect.fn("Installer.ensureDownloadUrl")(function* (value: string) {
	const url = yield* Schema.decodeUnknownEffect(Schema.URLFromString)(value).pipe(
		Effect.mapError((error) =>
			ReleaseContractError.make({
				contract: "asset-url",
				detail: error.message,
			}),
		),
	);
	const loopbackHttp =
		url.protocol === "http:" &&
		(url.hostname === "127.0.0.1" || url.hostname === "[::1]" || url.hostname === "localhost");
	if (url.protocol !== "https:" && !loopbackHttp) {
		return yield* ReleaseContractError.make({
			contract: "asset-url",
			detail: "Release asset downloads must use HTTPS",
		});
	}
	return url;
});

const fetchTagCommit = Effect.fn("Installer.fetchTagCommit")(function* (
	source: GitHubReleaseSource,
	tag: ReleaseTag,
) {
	const client = (yield* HttpClient.HttpClient).pipe(HttpClient.followRedirects(5));
	const referenceUrl = new URL(
		`repos/${encodeURIComponent(source.owner)}/${encodeURIComponent(source.repository)}/git/ref/tags/${encodeURIComponent(tag)}`,
		source.apiBaseUrl,
	);
	const response = yield* client
		.execute(
			HttpClientRequest.get(referenceUrl).pipe(
				HttpClientRequest.setHeaders(releaseHeaders(source.token)),
			),
		)
		.pipe(
			Effect.flatMap(HttpClientResponse.filterStatusOk),
			Effect.mapError((error) =>
				ReleaseHttpError.make({ operation: "tag-reference", detail: String(error) }),
			),
		);
	const reference = yield* HttpClientResponse.schemaBodyJson(GitHubGitReference, {
		onExcessProperty: "error",
	})(response).pipe(
		Effect.mapError((error) => ReleaseMetadataError.make({ detail: String(error) })),
	);
	if (reference.ref !== `refs/tags/${tag}`) {
		return yield* ReleaseContractError.make({
			contract: "exact-tag-reference",
			detail: `Requested refs/tags/${tag}, received ${reference.ref}`,
		});
	}
	if (reference.object.type === "commit") {
		return reference.object.sha;
	}
	const tagUrl = yield* ensureDownloadUrl(reference.object.url);
	const tagResponse = yield* client
		.execute(
			HttpClientRequest.get(tagUrl).pipe(
				HttpClientRequest.setHeaders(releaseHeaders(source.token)),
			),
		)
		.pipe(
			Effect.flatMap(HttpClientResponse.filterStatusOk),
			Effect.mapError((error) =>
				ReleaseHttpError.make({ operation: "annotated-tag", detail: String(error) }),
			),
		);
	const annotatedTag = yield* HttpClientResponse.schemaBodyJson(GitHubAnnotatedTag, {
		onExcessProperty: "error",
	})(tagResponse).pipe(
		Effect.mapError((error) => ReleaseMetadataError.make({ detail: String(error) })),
	);
	if (annotatedTag.tag !== tag || annotatedTag.object.type !== "commit") {
		return yield* ReleaseContractError.make({
			contract: "exact-tag-reference",
			detail: `Annotated tag ${tag} did not resolve directly to a commit`,
		});
	}
	return annotatedTag.object.sha;
});

const fetchExactAsset = Effect.fn("Installer.fetchExactAsset")(function* (
	source: GitHubReleaseSource,
	tag: ReleaseTag,
	assetName: string,
) {
	const client = (yield* HttpClient.HttpClient).pipe(HttpClient.followRedirects(5));
	const releaseUrl = new URL(
		`repos/${encodeURIComponent(source.owner)}/${encodeURIComponent(source.repository)}/releases/tags/${encodeURIComponent(tag)}`,
		source.apiBaseUrl,
	);
	const request = HttpClientRequest.get(releaseUrl).pipe(
		HttpClientRequest.setHeaders(releaseHeaders(source.token)),
	);
	const response = yield* client.execute(request).pipe(
		Effect.flatMap(HttpClientResponse.filterStatusOk),
		Effect.mapError((error) =>
			ReleaseHttpError.make({ operation: "release-metadata", detail: String(error) }),
		),
	);
	const release = yield* HttpClientResponse.schemaBodyJson(GitHubRelease, {
		onExcessProperty: "error",
	})(response).pipe(
		Effect.mapError((error) => ReleaseMetadataError.make({ detail: String(error) })),
	);
	if (release.tag_name !== tag) {
		return yield* ReleaseContractError.make({
			contract: "exact-tag",
			detail: `Requested ${tag}, received ${release.tag_name}`,
		});
	}
	if (!release.immutable) {
		return yield* ReleaseContractError.make({
			contract: "immutable-release",
			detail: `Release ${tag} is mutable`,
		});
	}
	const matchingAssets = release.assets.filter((asset) => asset.name === assetName);
	if (matchingAssets.length !== 1) {
		return yield* ReleaseContractError.make({
			contract: "exact-asset-name",
			detail: `Expected exactly one ${assetName} asset, received ${matchingAssets.length}`,
		});
	}
	const asset = matchingAssets[0];
	if (asset === undefined) {
		return yield* ReleaseContractError.make({
			contract: "exact-asset-name",
			detail: `Missing ${assetName}`,
		});
	}
	if (
		!Number.isSafeInteger(asset.size) ||
		asset.size <= 0 ||
		asset.size > maximumReleaseAssetBytes
	) {
		return yield* ReleaseContractError.make({
			contract: "bounded-asset-size",
			detail: `${assetName} declares invalid size ${asset.size}`,
		});
	}
	const digest = yield* Schema.decodeUnknownEffect(Sha256Digest)(asset.digest).pipe(
		Effect.mapError((error) =>
			ReleaseContractError.make({ contract: "sha256-digest", detail: error.message }),
		),
	);
	const downloadUrl = yield* ensureDownloadUrl(asset.url);
	return { digest, downloadUrl, size: asset.size };
});

export const downloadVerifiedReleaseAsset = Effect.fn("Installer.downloadVerifiedReleaseAsset")(
	function* (source: GitHubReleaseSource, tagInput: string, assetName: string) {
		const tag = yield* Schema.decodeUnknownEffect(ReleaseTag)(tagInput).pipe(
			Effect.mapError((error) =>
				ReleaseContractError.make({ contract: "exact-tag", detail: error.message }),
			),
		);
		const asset = yield* fetchExactAsset(source, tag, assetName);
		const commit = yield* fetchTagCommit(source, tag);
		const client = (yield* HttpClient.HttpClient).pipe(HttpClient.followRedirects(5));
		const fs = yield* FileSystem.FileSystem;
		const directory = yield* fs
			.makeTempDirectoryScoped({ prefix: "nartctl-release-" })
			.pipe(
				Effect.mapError((error) =>
					AssetDownloadError.make({ assetName, detail: String(error) }),
				),
			);
		const path = join(directory, assetName);
		const request = HttpClientRequest.get(asset.downloadUrl).pipe(
			HttpClientRequest.setHeaders(assetHeaders(source.token)),
		);
		const response = yield* client.execute(request).pipe(
			Effect.flatMap(HttpClientResponse.filterStatusOk),
			Effect.mapError((error) =>
				AssetDownloadError.make({ assetName, detail: String(error) }),
			),
		);
		const hash = createHash("sha256");
		let receivedBytes = 0;
		const verifiedStream = response.stream.pipe(
			Stream.mapEffect((chunk) => {
				receivedBytes += chunk.byteLength;
				if (receivedBytes > asset.size) {
					return Effect.fail(
						AssetVerificationError.make({
							assetName,
							kind: "size",
							expected: String(asset.size),
							actual: String(receivedBytes),
						}),
					);
				}
				hash.update(chunk);
				return Effect.succeed(chunk);
			}),
		);
		yield* Stream.run(verifiedStream, fs.sink(path, { mode: 0o700 })).pipe(
			Effect.mapError((error) =>
				error instanceof AssetVerificationError
					? error
					: AssetDownloadError.make({ assetName, detail: String(error) }),
			),
		);
		if (receivedBytes !== asset.size) {
			return yield* AssetVerificationError.make({
				assetName,
				kind: "size",
				expected: String(asset.size),
				actual: String(receivedBytes),
			});
		}
		const actualDigest = `sha256:${hash.digest("hex")}`;
		if (actualDigest !== asset.digest) {
			return yield* AssetVerificationError.make({
				assetName,
				kind: "digest",
				expected: asset.digest,
				actual: actualDigest,
			});
		}
		return { assetName, commit, digest: asset.digest, path, size: asset.size, tag };
	},
);
