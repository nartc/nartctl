import {
	EnrollHostRequest,
	StartBaseImageBuildRequest,
	StartSandboxExerciseRequest,
	UnenrollHostRequest,
} from "@nartctl/controller-client";
import { BaseImageBuildId, NonEmptyString, SandboxId, WorkOrderId } from "@nartctl/domain";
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
	"  nartctl sandbox exercise --base-image-build-id <uuid> [--controller <url>]",
	"  nartctl sandbox get <exercise-id> [--controller <url>]",
	"  nartctl sandbox discard <sandbox-id> [--controller <url>]",
	"  nartctl work submit <file> [--controller <url>]",
	"  nartctl work get <work-order-id> [--controller <url>]",
	"  nartctl recovery get <host> [--controller <url>]",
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
	  }
	| {
			readonly _tag: "StartSandboxExercise";
			readonly controllerUrl: URL;
			readonly input: StartSandboxExerciseRequest;
	  }
	| {
			readonly _tag: "GetSandboxExercise";
			readonly controllerUrl: URL;
			readonly exerciseId: typeof SandboxId.Type;
	  }
	| {
			readonly _tag: "DiscardSandbox";
			readonly controllerUrl: URL;
			readonly sandboxId: typeof SandboxId.Type;
	  }
	| {
			readonly _tag: "StartWorkOrder";
			readonly controllerUrl: URL;
			readonly filePath: string;
	  }
	| {
			readonly _tag: "GetWorkOrder";
			readonly controllerUrl: URL;
			readonly workOrderId: typeof WorkOrderId.Type;
	  }
	| {
			readonly _tag: "GetHostRecovery";
			readonly controllerUrl: URL;
			readonly hostName: typeof NonEmptyString.Type;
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

const parseSandboxExerciseArguments = Effect.fn("Cli.parseSandboxExerciseArguments")(function* (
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
	for (const name of values.keys()) {
		if (name !== "--base-image-build-id" && name !== "--controller") {
			return yield* CliUsageError.make({ detail: `unknown option ${name}` });
		}
	}
	const input = yield* Schema.decodeUnknownEffect(StartSandboxExerciseRequest)(
		{ baseImageBuildId: values.get("--base-image-build-id") },
		{ onExcessProperty: "error" },
	).pipe(Effect.mapError((error) => CliUsageError.make({ detail: error.message })));
	const controllerUrl = yield* parseControllerUrl(
		values.get("--controller"),
		defaultControllerUrl,
	);
	const command: CliCommand = { _tag: "StartSandboxExercise", controllerUrl, input };
	return command;
});

const parseSandboxGetArguments = Effect.fn("Cli.parseSandboxGetArguments")(function* (
	arguments_: ReadonlyArray<string>,
	defaultControllerUrl: URL,
) {
	const rawExerciseId = arguments_[2];
	if (
		rawExerciseId === undefined ||
		rawExerciseId.startsWith("--") ||
		(arguments_.length !== 3 && arguments_.length !== 5) ||
		(arguments_.length === 5 && arguments_[3] !== "--controller")
	) {
		return yield* CliUsageError.make({ detail: usage });
	}
	const exerciseId = yield* Schema.decodeUnknownEffect(SandboxId)(rawExerciseId).pipe(
		Effect.mapError((error) => CliUsageError.make({ detail: error.message })),
	);
	const controllerUrl = yield* parseControllerUrl(arguments_[4], defaultControllerUrl);
	const command: CliCommand = { _tag: "GetSandboxExercise", controllerUrl, exerciseId };
	return command;
});

const parseSandboxDiscardArguments = Effect.fn("Cli.parseSandboxDiscardArguments")(function* (
	arguments_: ReadonlyArray<string>,
	defaultControllerUrl: URL,
) {
	const rawSandboxId = arguments_[2];
	if (
		rawSandboxId === undefined ||
		rawSandboxId.startsWith("--") ||
		(arguments_.length !== 3 && arguments_.length !== 5) ||
		(arguments_.length === 5 && arguments_[3] !== "--controller")
	) {
		return yield* CliUsageError.make({ detail: usage });
	}
	const sandboxId = yield* Schema.decodeUnknownEffect(SandboxId)(rawSandboxId).pipe(
		Effect.mapError((error) => CliUsageError.make({ detail: error.message })),
	);
	const controllerUrl = yield* parseControllerUrl(arguments_[4], defaultControllerUrl);
	const command: CliCommand = { _tag: "DiscardSandbox", controllerUrl, sandboxId };
	return command;
});

const parseRecoveryGetArguments = Effect.fn("Cli.parseRecoveryGetArguments")(function* (
	arguments_: ReadonlyArray<string>,
	defaultControllerUrl: URL,
) {
	const rawHostName = arguments_[2];
	if (
		rawHostName === undefined ||
		rawHostName.startsWith("--") ||
		(arguments_.length !== 3 && arguments_.length !== 5) ||
		(arguments_.length === 5 && arguments_[3] !== "--controller")
	) {
		return yield* CliUsageError.make({ detail: usage });
	}
	const hostName = yield* Schema.decodeUnknownEffect(NonEmptyString)(rawHostName).pipe(
		Effect.mapError((error) => CliUsageError.make({ detail: error.message })),
	);
	const controllerUrl = yield* parseControllerUrl(arguments_[4], defaultControllerUrl);
	const command: CliCommand = { _tag: "GetHostRecovery", controllerUrl, hostName };
	return command;
});

const parseWorkSubmitArguments = Effect.fn("Cli.parseWorkSubmitArguments")(function* (
	arguments_: ReadonlyArray<string>,
	defaultControllerUrl: URL,
) {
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
	const command: CliCommand = { _tag: "StartWorkOrder", controllerUrl, filePath };
	return command;
});

const parseWorkGetArguments = Effect.fn("Cli.parseWorkGetArguments")(function* (
	arguments_: ReadonlyArray<string>,
	defaultControllerUrl: URL,
) {
	const rawWorkOrderId = arguments_[2];
	if (
		rawWorkOrderId === undefined ||
		rawWorkOrderId.startsWith("--") ||
		(arguments_.length !== 3 && arguments_.length !== 5) ||
		(arguments_.length === 5 && arguments_[3] !== "--controller")
	) {
		return yield* CliUsageError.make({ detail: usage });
	}
	const workOrderId = yield* Schema.decodeUnknownEffect(WorkOrderId)(rawWorkOrderId).pipe(
		Effect.mapError((error) => CliUsageError.make({ detail: error.message })),
	);
	const controllerUrl = yield* parseControllerUrl(arguments_[4], defaultControllerUrl);
	const command: CliCommand = { _tag: "GetWorkOrder", controllerUrl, workOrderId };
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
		if (arguments_[0] === "sandbox" && arguments_[1] === "exercise") {
			return yield* parseSandboxExerciseArguments(arguments_, defaultControllerUrl);
		}
		if (arguments_[0] === "sandbox" && arguments_[1] === "get") {
			return yield* parseSandboxGetArguments(arguments_, defaultControllerUrl);
		}
		if (arguments_[0] === "sandbox" && arguments_[1] === "discard") {
			return yield* parseSandboxDiscardArguments(arguments_, defaultControllerUrl);
		}
		if (arguments_[0] === "recovery" && arguments_[1] === "get") {
			return yield* parseRecoveryGetArguments(arguments_, defaultControllerUrl);
		}
		if (arguments_[0] === "work" && arguments_[1] === "submit") {
			return yield* parseWorkSubmitArguments(arguments_, defaultControllerUrl);
		}
		if (arguments_[0] === "work" && arguments_[1] === "get") {
			return yield* parseWorkGetArguments(arguments_, defaultControllerUrl);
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
