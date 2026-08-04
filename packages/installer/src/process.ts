import { spawn } from "node:child_process";

import { Effect } from "effect";

import { RemoteCommandError } from "./errors.js";

const maximumCommandOutputBytes = 1024 * 1024;
const defaultCommandTimeoutMs = 5 * 60 * 1000;

export interface ProcessRequest {
	readonly arguments: ReadonlyArray<string>;
	readonly command: string;
	readonly environment?: NodeJS.ProcessEnv;
	readonly operation: string;
	readonly timeoutMs?: number;
}

export interface ProcessOutput {
	readonly stderr: string;
	readonly stdout: string;
}

export type ProcessExecutor = (
	request: ProcessRequest,
) => Effect.Effect<ProcessOutput, RemoteCommandError>;

const sanitizedEnvironment = (additional: NodeJS.ProcessEnv = {}): NodeJS.ProcessEnv => {
	const environment = { ...process.env, ...additional };
	for (const name of ["GH_TOKEN", "GITHUB_TOKEN", "NARTCTL_GITHUB_TOKEN"]) {
		delete environment[name];
	}
	return environment;
};

export const executeProcess: ProcessExecutor = (request) =>
	Effect.callback<ProcessOutput, RemoteCommandError>((resume) => {
		const child = spawn(request.command, request.arguments, {
			env: sanitizedEnvironment(request.environment),
			stdio: ["ignore", "pipe", "pipe"],
		});
		let stdout: Buffer<ArrayBufferLike> = Buffer.alloc(0);
		let stderr: Buffer<ArrayBufferLike> = Buffer.alloc(0);
		let settled = false;
		const finish = (effect: Effect.Effect<ProcessOutput, RemoteCommandError>) => {
			if (settled) return;
			settled = true;
			clearTimeout(timeout);
			resume(effect);
		};
		const append = (
			current: Buffer<ArrayBufferLike>,
			chunk: Buffer<ArrayBufferLike>,
		): Buffer<ArrayBufferLike> | undefined => {
			if (current.byteLength + chunk.byteLength > maximumCommandOutputBytes) {
				return undefined;
			}
			return Buffer.concat([current, chunk]);
		};
		child.stdout.on("data", (chunk: Buffer<ArrayBufferLike>) => {
			const next = append(stdout, chunk);
			if (next === undefined) {
				child.kill("SIGTERM");
				finish(
					Effect.fail(
						RemoteCommandError.make({
							operation: request.operation,
							detail: `stdout exceeded ${maximumCommandOutputBytes} bytes`,
						}),
					),
				);
				return;
			}
			stdout = next;
		});
		child.stderr.on("data", (chunk: Buffer<ArrayBufferLike>) => {
			const next = append(stderr, chunk);
			if (next === undefined) {
				child.kill("SIGTERM");
				finish(
					Effect.fail(
						RemoteCommandError.make({
							operation: request.operation,
							detail: `stderr exceeded ${maximumCommandOutputBytes} bytes`,
						}),
					),
				);
				return;
			}
			stderr = next;
		});
		child.once("error", (error) => {
			finish(
				Effect.fail(
					RemoteCommandError.make({
						operation: request.operation,
						detail: String(error),
					}),
				),
			);
		});
		child.once("close", (code, signal) => {
			if (code === 0) {
				finish(
					Effect.succeed({
						stderr: stderr.toString("utf8"),
						stdout: stdout.toString("utf8"),
					}),
				);
				return;
			}
			finish(
				Effect.fail(
					RemoteCommandError.make({
						operation: request.operation,
						detail: `exit=${String(code)} signal=${String(signal)} stderr=${stderr.toString("utf8")}`,
					}),
				),
			);
		});
		const timeout = setTimeout(() => {
			child.kill("SIGTERM");
			finish(
				Effect.fail(
					RemoteCommandError.make({
						operation: request.operation,
						detail: `command exceeded ${request.timeoutMs ?? defaultCommandTimeoutMs}ms`,
					}),
				),
			);
		}, request.timeoutMs ?? defaultCommandTimeoutMs);

		return Effect.sync(() => {
			clearTimeout(timeout);
			if (!settled) child.kill("SIGTERM");
		});
	});
