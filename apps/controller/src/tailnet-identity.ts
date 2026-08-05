import { Buffer } from "node:buffer";

import { Context, Effect, FileSystem, Layer, Schema } from "effect";

import { AuthenticatedTailnetPeer } from "./enrollment.js";

const WhoIsResponse = Schema.Struct({
	Node: Schema.Struct({
		StableID: Schema.NonEmptyString,
	}),
});

const decodeWhoIsResponse = Schema.decodeUnknownEffect(WhoIsResponse);

export interface LocalAPIConfig {
	readonly baseUrl: string;
	readonly token: string;
	readonly capabilityVersion: number;
}

export interface MacOSLocalAPIOptions {
	readonly sharedDirectory: string;
	readonly capabilityVersion: number;
}

export type LocalAPIFetch = (input: URL, init: RequestInit) => Promise<Response>;

export class TailnetIdentityError extends Schema.TaggedErrorClass<TailnetIdentityError>()(
	"TailnetIdentityError",
	{
		remoteAddress: Schema.String,
		operation: Schema.Literals(["who-is"]),
		cause: Schema.Defect(),
	},
) {}

const queryWhoIs = Effect.fn("TailnetIdentity.queryWhoIs")(function* (
	config: LocalAPIConfig,
	remoteAddress: string,
	request: LocalAPIFetch,
) {
	const endpoint = new URL("/localapi/v0/whois", config.baseUrl);
	endpoint.searchParams.set("addr", remoteAddress);
	const response = yield* Effect.tryPromise(() =>
		request(endpoint, {
			method: "GET",
			headers: {
				Authorization: `Basic ${Buffer.from(`:${config.token}`).toString("base64")}`,
				"Tailscale-Cap": String(config.capabilityVersion),
			},
		}),
	);
	if (!response.ok) {
		return yield* Effect.fail(new Error(`Tailscale WhoIs returned HTTP ${response.status}`));
	}
	const body = yield* Effect.tryPromise(() => response.json());
	const decoded = yield* decodeWhoIsResponse(body);
	return AuthenticatedTailnetPeer.make({
		stableNodeId: decoded.Node.StableID,
		address: remoteAddress,
	});
});

const wrapIdentityError = (remoteAddress: string) => (cause: unknown) =>
	TailnetIdentityError.make({
		remoteAddress,
		operation: "who-is",
		cause,
	});

export class TailnetIdentity extends Context.Service<
	TailnetIdentity,
	{
		readonly whoIs: (
			remoteAddress: string,
		) => Effect.Effect<AuthenticatedTailnetPeer, TailnetIdentityError>;
	}
>()("@nartctl/controller/TailnetIdentity") {
	static readonly fromWhoIs = (
		whoIs: (
			remoteAddress: string,
		) => Effect.Effect<AuthenticatedTailnetPeer, TailnetIdentityError>,
	) => Layer.succeed(TailnetIdentity, { whoIs });

	static readonly layerLocalAPI = (config: LocalAPIConfig, request: LocalAPIFetch = fetch) =>
		TailnetIdentity.fromWhoIs(
			Effect.fn("TailnetIdentity.whoIs")(function* (remoteAddress: string) {
				return yield* queryWhoIs(config, remoteAddress, request).pipe(
					Effect.mapError(wrapIdentityError(remoteAddress)),
				);
			}),
		);

	static readonly layerMacOSLocalAPI = (
		options: MacOSLocalAPIOptions,
		request: LocalAPIFetch = fetch,
	) =>
		Layer.effect(
			TailnetIdentity,
			Effect.gen(function* () {
				const fileSystem = yield* FileSystem.FileSystem;
				return {
					whoIs: Effect.fn("TailnetIdentity.whoIs")(function* (remoteAddress: string) {
						return yield* Effect.gen(function* () {
							const portText = yield* fileSystem.readLink(
								`${options.sharedDirectory}/ipnport`,
							);
							if (!/^[0-9]{1,5}$/.test(portText)) {
								return yield* Effect.fail(
									new Error("Tailscale LocalAPI port is invalid"),
								);
							}
							const port = Number(portText);
							if (port < 1 || port > 65_535) {
								return yield* Effect.fail(
									new Error("Tailscale LocalAPI port is out of range"),
								);
							}
							const token = (yield* fileSystem.readFileString(
								`${options.sharedDirectory}/sameuserproof-${portText}`,
							)).trim();
							if (!/^[0-9a-f]{20}$/.test(token)) {
								return yield* Effect.fail(
									new Error("Tailscale LocalAPI credential is invalid"),
								);
							}
							return yield* queryWhoIs(
								{
									baseUrl: `http://127.0.0.1:${port}`,
									token,
									capabilityVersion: options.capabilityVersion,
								},
								remoteAddress,
								request,
							);
						}).pipe(Effect.mapError(wrapIdentityError(remoteAddress)));
					}),
				};
			}),
		);
}
