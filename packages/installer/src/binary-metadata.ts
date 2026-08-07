import { Effect, FileSystem, Schema, Stream } from "effect";
import { BinaryMetadataError } from "./errors.js";
import { GitCommit, ReleaseTag } from "./github-release.js";

export const binaryMetadataMarker = "NARTCTL_METADATA_V1:";
const maximumMetadataTrailerBytes = 4096;

export const BinaryMetadata = Schema.Struct({
	format: Schema.Literal("nartctl-binary-v2"),
	name: Schema.Literals(["nartctl-host", "nartctl-guest"]),
	version: ReleaseTag,
	commit: GitCommit,
	protocolVersion: Schema.Int.check(Schema.isGreaterThan(0)),
	os: Schema.Literals(["darwin", "linux"]),
	arch: Schema.Literals(["amd64", "arm64"]),
});
export type BinaryMetadata = typeof BinaryMetadata.Type;

export interface ExpectedBinaryMetadata {
	readonly name: BinaryMetadata["name"];
	readonly version: ReleaseTag;
	readonly commit: GitCommit;
	readonly os: BinaryMetadata["os"];
	readonly arch: BinaryMetadata["arch"];
}

const failMetadata = (assetName: string, detail: string): BinaryMetadataError =>
	BinaryMetadataError.make({ assetName, detail });

export const verifyBinaryMetadata = Effect.fn("Installer.verifyBinaryMetadata")(function* (
	path: string,
	assetName: string,
	expected: ExpectedBinaryMetadata,
) {
	const fs = yield* FileSystem.FileSystem;
	const info = yield* fs
		.stat(path)
		.pipe(Effect.mapError((error) => failMetadata(assetName, String(error))));
	const fileSize = Number(info.size);
	const trailerSize = Math.min(fileSize, maximumMetadataTrailerBytes);
	const chunks = yield* fs
		.stream(path, {
			offset: fileSize - trailerSize,
			bytesToRead: trailerSize,
		})
		.pipe(
			Stream.runCollect,
			Effect.mapError((error) => failMetadata(assetName, String(error))),
		);
	const trailer = new Uint8Array(chunks.reduce((total, chunk) => total + chunk.byteLength, 0));
	let offset = 0;
	for (const chunk of chunks) {
		trailer.set(chunk, offset);
		offset += chunk.byteLength;
	}
	const text = yield* Effect.try({
		try: () => new TextDecoder("utf-8", { fatal: true }).decode(trailer),
		catch: (error) => failMetadata(assetName, `Invalid metadata trailer encoding: ${error}`),
	});
	const markerIndex = text.lastIndexOf(binaryMetadataMarker);
	if (markerIndex < 0) {
		return yield* failMetadata(assetName, "Missing binary metadata trailer");
	}
	const payloadStart = markerIndex + binaryMetadataMarker.length;
	const payloadEnd = text.indexOf("\n", payloadStart);
	if (payloadEnd < 0) {
		return yield* failMetadata(assetName, "Unterminated binary metadata trailer");
	}
	const input = yield* Effect.try({
		try: (): unknown => JSON.parse(text.slice(payloadStart, payloadEnd)),
		catch: (error) => failMetadata(assetName, `Invalid binary metadata JSON: ${error}`),
	});
	const metadata = yield* Schema.decodeUnknownEffect(BinaryMetadata)(input, {
		onExcessProperty: "error",
	}).pipe(Effect.mapError((error) => failMetadata(assetName, error.message)));
	const mismatch = (
		[
			["name", metadata.name, expected.name],
			["version", metadata.version, expected.version],
			["commit", metadata.commit, expected.commit],
			["os", metadata.os, expected.os],
			["arch", metadata.arch, expected.arch],
		] satisfies ReadonlyArray<readonly [string, string, string]>
	).find(([, actual, wanted]) => actual !== wanted);
	if (mismatch !== undefined) {
		const [field, actual, wanted] = mismatch;
		return yield* failMetadata(
			assetName,
			`Binary ${field} mismatch: expected ${wanted}, received ${actual}`,
		);
	}
	return metadata;
});
