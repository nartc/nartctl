import { EnrollHostRequest, UnenrollHostRequest } from "@nartctl/controller-client";
import { Effect, Schema } from "effect";

export class CliUsageError extends Schema.TaggedErrorClass<CliUsageError>()("CliUsageError", {
	detail: Schema.NonEmptyString,
}) {}

export const usage = [
	"usage:",
	"  nartctl host enroll --id <uuid> --name <name> --tailscale-node-id <stable-id> --platform <platform> [--controller <url>]",
	"  nartctl host unenroll <host> [--controller <url>]",
].join("\n");

export type CliCommand =
	| {
			readonly _tag: "EnrollHost";
			readonly controllerUrl: URL;
			readonly input: EnrollHostRequest;
	  }
	| {
			readonly _tag: "UnenrollHost";
			readonly controllerUrl: URL;
			readonly input: UnenrollHostRequest;
	  };

const parseControllerUrl = (value: string | undefined) =>
	Effect.try({
		try: () => new URL(value ?? "http://127.0.0.1:7337/"),
		catch: () => CliUsageError.make({ detail: "Controller URL is invalid" }),
	});

const parseEnrollArguments = Effect.fn("Cli.parseEnrollArguments")(function* (
	arguments_: ReadonlyArray<string>,
) {
	const values = new Map<string, string>();
	for (let index = 2; index < arguments_.length; index += 2) {
		const name = arguments_[index];
		const value = arguments_[index + 1];
		if (name === undefined || value === undefined || !name.startsWith("--")) {
			return yield* CliUsageError.make({ detail: usage });
		}
		if (values.has(name)) {
			return yield* CliUsageError.make({ detail: `duplicate option ${name}` });
		}
		values.set(name, value);
	}
	const allowed = new Set([
		"--id",
		"--name",
		"--tailscale-node-id",
		"--platform",
		"--controller",
	]);
	for (const name of values.keys()) {
		if (!allowed.has(name)) {
			return yield* CliUsageError.make({ detail: `unknown option ${name}` });
		}
	}
	const input = yield* Schema.decodeUnknownEffect(EnrollHostRequest)(
		{
			hostId: values.get("--id"),
			name: values.get("--name"),
			tailscaleNodeId: values.get("--tailscale-node-id"),
			platform: values.get("--platform"),
		},
		{ onExcessProperty: "error" },
	).pipe(Effect.mapError((error) => CliUsageError.make({ detail: error.message })));
	const controllerUrl = yield* parseControllerUrl(values.get("--controller"));
	const command: CliCommand = { _tag: "EnrollHost", controllerUrl, input };
	return command;
});

const parseUnenrollArguments = Effect.fn("Cli.parseUnenrollArguments")(function* (
	arguments_: ReadonlyArray<string>,
) {
	const name = arguments_[2];
	if (
		name === undefined ||
		name.startsWith("--") ||
		(arguments_.length !== 3 && arguments_.length !== 5) ||
		(arguments_.length === 5 && arguments_[3] !== "--controller")
	) {
		return yield* CliUsageError.make({ detail: usage });
	}
	const input = yield* Schema.decodeUnknownEffect(UnenrollHostRequest)(
		{ name },
		{ onExcessProperty: "error" },
	).pipe(Effect.mapError((error) => CliUsageError.make({ detail: error.message })));
	const controllerUrl = yield* parseControllerUrl(arguments_[4]);
	const command: CliCommand = { _tag: "UnenrollHost", controllerUrl, input };
	return command;
});

export const parseCliArguments = Effect.fn("Cli.parseArguments")(function* (
	arguments_: ReadonlyArray<string>,
) {
	if (arguments_[0] !== "host") {
		return yield* CliUsageError.make({ detail: usage });
	}
	if (arguments_[1] === "enroll") {
		return yield* parseEnrollArguments(arguments_);
	}
	if (arguments_[1] === "unenroll") {
		return yield* parseUnenrollArguments(arguments_);
	}
	return yield* CliUsageError.make({ detail: usage });
});
