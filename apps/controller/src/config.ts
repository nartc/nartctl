import { isAbsolute } from "node:path";

import { NonEmptyString, PositiveInteger } from "@nartctl/domain";
import { Effect, FileSystem, Schema } from "effect";

const Port = PositiveInteger.pipe(Schema.check(Schema.isLessThanOrEqualTo(65_535)));

export class ControllerConfig extends Schema.Class<ControllerConfig>("ControllerConfig")({
	schemaVersion: Schema.Literal(1),
	dataDirectory: NonEmptyString,
	controllerNodeId: NonEmptyString,
	agentVersion: NonEmptyString,
	userApi: Schema.Struct({
		bindAddress: Schema.Literal("127.0.0.1"),
		port: Port,
	}),
	hostSession: Schema.Struct({
		bindAddress: NonEmptyString,
		port: Port,
	}),
	tailscaleLocalApi: Schema.Struct({
		sharedDirectory: NonEmptyString,
		capabilityVersion: PositiveInteger,
	}),
}) {}

export class ControllerConfigError extends Schema.TaggedErrorClass<ControllerConfigError>()(
	"ControllerConfigError",
	{
		path: NonEmptyString,
		cause: Schema.Defect(),
	},
) {}

const decodeControllerConfig = Schema.decodeUnknownEffect(ControllerConfig, {
	onExcessProperty: "error",
});

export const loadControllerConfig = Effect.fn("Controller.loadConfig")(function* (path: string) {
	return yield* Effect.gen(function* () {
		const fileSystem = yield* FileSystem.FileSystem;
		const contents = yield* fileSystem.readFileString(path);
		const input = yield* Effect.try({
			try: (): unknown => JSON.parse(contents),
			catch: (cause) => cause,
		});
		const config = yield* decodeControllerConfig(input);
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
