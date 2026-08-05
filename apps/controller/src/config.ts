import { isAbsolute } from "node:path";

import { ControllerConfig, NonEmptyString } from "@nartctl/domain";
import { Effect, FileSystem, Schema } from "effect";

export { ControllerConfig } from "@nartctl/domain";

export class ControllerConfigError extends Schema.TaggedErrorClass<ControllerConfigError>()(
	"ControllerConfigError",
	{
		path: NonEmptyString,
		cause: Schema.Defect(),
	},
) {}

export const loadControllerConfig = Effect.fn("Controller.loadConfig")(function* (path: string) {
	return yield* Effect.gen(function* () {
		const fileSystem = yield* FileSystem.FileSystem;
		const contents = yield* fileSystem.readFileString(path);
		const input = yield* Effect.try({
			try: (): unknown => JSON.parse(contents),
			catch: (cause) => cause,
		});
		const config = yield* Schema.decodeUnknownEffect(ControllerConfig)(input, {
			onExcessProperty: "error",
		});
		if (!isAbsolute(config.dataDirectory)) {
			return yield* Effect.fail(new Error("Controller dataDirectory must be absolute"));
		}
		if (!isAbsolute(config.tailscaleLocalApi.sharedDirectory)) {
			return yield* Effect.fail(
				new Error("Tailscale LocalAPI sharedDirectory must be absolute"),
			);
		}
		return config;
	}).pipe(
		Effect.mapError((cause) =>
			ControllerConfigError.make({
				path,
				cause,
			}),
		),
	);
});
