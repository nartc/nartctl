import { Schema } from "effect";

export class ReleaseHttpError extends Schema.TaggedErrorClass<ReleaseHttpError>()(
	"ReleaseHttpError",
	{
		operation: Schema.String,
		detail: Schema.String,
	},
) {}

export class ReleaseMetadataError extends Schema.TaggedErrorClass<ReleaseMetadataError>()(
	"ReleaseMetadataError",
	{
		detail: Schema.String,
	},
) {}

export class ReleaseContractError extends Schema.TaggedErrorClass<ReleaseContractError>()(
	"ReleaseContractError",
	{
		contract: Schema.String,
		detail: Schema.String,
	},
) {}

export class AssetDownloadError extends Schema.TaggedErrorClass<AssetDownloadError>()(
	"AssetDownloadError",
	{
		assetName: Schema.String,
		detail: Schema.String,
	},
) {}

export class AssetVerificationError extends Schema.TaggedErrorClass<AssetVerificationError>()(
	"AssetVerificationError",
	{
		assetName: Schema.String,
		kind: Schema.Literals(["size", "digest"]),
		expected: Schema.String,
		actual: Schema.String,
	},
) {}

export class BinaryMetadataError extends Schema.TaggedErrorClass<BinaryMetadataError>()(
	"BinaryMetadataError",
	{
		assetName: Schema.String,
		detail: Schema.String,
	},
) {}

export class RemoteCommandError extends Schema.TaggedErrorClass<RemoteCommandError>()(
	"RemoteCommandError",
	{
		operation: Schema.String,
		detail: Schema.String,
	},
) {}

export class HostInstallError extends Schema.TaggedErrorClass<HostInstallError>()(
	"HostInstallError",
	{
		detail: Schema.String,
	},
) {}

export class M5InstallError extends Schema.TaggedErrorClass<M5InstallError>()("M5InstallError", {
	detail: Schema.String,
}) {}

export type ReleaseInstallerError =
	| ReleaseHttpError
	| ReleaseMetadataError
	| ReleaseContractError
	| AssetDownloadError
	| AssetVerificationError
	| BinaryMetadataError
	| RemoteCommandError
	| HostInstallError
	| M5InstallError;
