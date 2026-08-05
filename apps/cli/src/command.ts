import {
	EnrollHostRequest,
	StartBaseImageBuildRequest,
	UnenrollHostRequest,
} from "@nartctl/controller-client";
import { BaseImageBuildId } from "@nartctl/domain";
import { Effect, Schema } from "effect";

export class CliUsageError extends Schema.TaggedErrorClass<CliUsageError>()("CliUsageError", {
	detail: Schema.NonEmptyString,
}) {}

export const usage = [
	"usage:",
	"  nartctl host enroll --id <uuid> --name <name> --tailscale-node-id <stable-id> --platform <platform> [--controller <url>]",
	"  nartctl host unenroll <host> [--controller <url>]",
	"  nartctl environment register <file> [--controller <url>]",
	"  nartctl image build --environment-revision-id <uuid> --host <name> --disk-gib <n> --vcpus <n> --memory-mib <n> [--controller <url>]",
	"  nartctl image get <build-id> [--controller <url>]",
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
	  }
	| {
			readonly _tag: "RegisterEnvironmentRevision";
			readonly controllerUrl: URL;
			readonly filePath: string;
	  }
	| {
			readonly _tag: "StartBaseImageBuild";
			readonly controllerUrl: URL;
			readonly input: StartBaseImageBuildRequest;
	  }
	| {
			readonly _tag: "GetBaseImageBuild";
			readonly controllerUrl: URL;
			readonly buildId: typeof BaseImageBuildId.Type;
	  };

const parseControllerUrl = (value: string | undefined, defaultControllerUrl: URL) =>
	Effect.try({
		try: () => (value === undefined ? defaultControllerUrl : new URL(value)),
		catch: () => CliUsageError.make({ detail: "Controller URL is invalid" }),
	});

const parseEnrollArguments = Effect.fn("Cli.parseEnrollArguments")(function* (
	arguments_: ReadonlyArray<string>,
	defaultControllerUrl: URL,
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
	const controllerUrl = yield* parseControllerUrl(
		values.get("--controller"),
		defaultControllerUrl,
	);
	const command: CliCommand = { _tag: "EnrollHost", controllerUrl, input };
	return command;
});

const parseUnenrollArguments = Effect.fn("Cli.parseUnenrollArguments")(function* (
	arguments_: ReadonlyArray<string>,
	defaultControllerUrl: URL,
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
	const controllerUrl = yield* parseControllerUrl(arguments_[4], defaultControllerUrl);
	const command: CliCommand = { _tag: "UnenrollHost", controllerUrl, input };
	return command;
});

const parseEnvironmentRegisterArguments = Effect.fn("Cli.parseEnvironmentRegisterArguments")(
	function* (arguments_: ReadonlyArray<string>, defaultControllerUrl: URL) {
		const filePath = arguments_[2];
		if (
			filePath === undefined ||
			filePath.startsWith("--") ||
			(arguments_.length !== 3 && arguments_.length !== 5) ||
			(arguments_.length === 5 && arguments_[3] !== "--controller")
		) {
			return yield* CliUsageError.make({ detail: usage });
		}
		const controllerUrl = yield* parseControllerUrl(arguments_[4], defaultControllerUrl);
		const command: CliCommand = {
			_tag: "RegisterEnvironmentRevision",
			controllerUrl,
			filePath,
		};
		return command;
	},
);

const parseBaseImageBuildArguments = Effect.fn("Cli.parseBaseImageBuildArguments")(function* (
	arguments_: ReadonlyArray<string>,
	defaultControllerUrl: URL,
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
		"--environment-revision-id",
		"--host",
		"--disk-gib",
		"--vcpus",
		"--memory-mib",
		"--controller",
	]);
	for (const name of values.keys()) {
		if (!allowed.has(name)) {
			return yield* CliUsageError.make({ detail: `unknown option ${name}` });
		}
	}
	const input = yield* Schema.decodeUnknownEffect(StartBaseImageBuildRequest)(
		{
			environmentRevisionId: values.get("--environment-revision-id"),
			hostName: values.get("--host"),
			diskGiB: Number(values.get("--disk-gib")),
			vcpus: Number(values.get("--vcpus")),
			memoryMiB: Number(values.get("--memory-mib")),
		},
		{ onExcessProperty: "error" },
	).pipe(Effect.mapError((error) => CliUsageError.make({ detail: error.message })));
	const controllerUrl = yield* parseControllerUrl(
		values.get("--controller"),
		defaultControllerUrl,
	);
	const command: CliCommand = { _tag: "StartBaseImageBuild", controllerUrl, input };
	return command;
});

const parseBaseImageGetArguments = Effect.fn("Cli.parseBaseImageGetArguments")(function* (
	arguments_: ReadonlyArray<string>,
	defaultControllerUrl: URL,
) {
	const rawBuildId = arguments_[2];
	if (
		rawBuildId === undefined ||
		rawBuildId.startsWith("--") ||
		(arguments_.length !== 3 && arguments_.length !== 5) ||
		(arguments_.length === 5 && arguments_[3] !== "--controller")
	) {
		return yield* CliUsageError.make({ detail: usage });
	}
	const buildId = yield* Schema.decodeUnknownEffect(BaseImageBuildId)(rawBuildId).pipe(
		Effect.mapError((error) => CliUsageError.make({ detail: error.message })),
	);
	const controllerUrl = yield* parseControllerUrl(arguments_[4], defaultControllerUrl);
	const command: CliCommand = { _tag: "GetBaseImageBuild", controllerUrl, buildId };
	return command;
});

export const parseCliArguments = Effect.fn("Cli.parseArguments")(function* (
	arguments_: ReadonlyArray<string>,
	defaultControllerUrl: URL = new URL("http://127.0.0.1:7337/"),
) {
	if (arguments_[0] !== "host") {
		if (arguments_[0] === "environment" && arguments_[1] === "register") {
			return yield* parseEnvironmentRegisterArguments(arguments_, defaultControllerUrl);
		}
		if (arguments_[0] === "image" && arguments_[1] === "build") {
			return yield* parseBaseImageBuildArguments(arguments_, defaultControllerUrl);
		}
		if (arguments_[0] === "image" && arguments_[1] === "get") {
			return yield* parseBaseImageGetArguments(arguments_, defaultControllerUrl);
		}
		return yield* CliUsageError.make({ detail: usage });
	}
	if (arguments_[1] === "enroll") {
		return yield* parseEnrollArguments(arguments_, defaultControllerUrl);
	}
	if (arguments_[1] === "unenroll") {
		return yield* parseUnenrollArguments(arguments_, defaultControllerUrl);
	}
	return yield* CliUsageError.make({ detail: usage });
});
