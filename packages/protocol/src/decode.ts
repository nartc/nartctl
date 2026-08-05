import { Effect, Schema } from "effect";

import { ProtocolMessage } from "./messages.js";

export const MAX_ENCODED_MESSAGE_BYTES = 1024 * 1024;

export class ProtocolDecodeError extends Schema.TaggedErrorClass<ProtocolDecodeError>()(
	"ProtocolDecodeError",
	{
		reason: Schema.Literals(["message-too-large", "invalid-json", "invalid-message"]),
		detail: Schema.String,
	},
) {}

const parseJson = Effect.fn("Protocol.parseJson")(function* (encoded: string) {
	const parsed: unknown = yield* Effect.try({
		try: (): unknown => JSON.parse(encoded),
		catch: (cause) =>
			ProtocolDecodeError.make({
				reason: "invalid-json",
				detail: String(cause),
			}),
	});
	return parsed;
});

const validateMessage = Effect.fn("Protocol.validateMessage")(function* (message: ProtocolMessage) {
	if (
		(message._tag === "HostHello" || message._tag === "ObservedSnapshot") &&
		(message.firstAvailableSequence > message.lastProducedSequence ||
			message.lastAcknowledgedSequence > message.lastProducedSequence)
	) {
		return yield* ProtocolDecodeError.make({
			reason: "invalid-message",
			detail: "Host sequence cursors are inconsistent",
		});
	}
	if (message._tag === "ObservedSnapshot") {
		for (const image of message.baseImages) {
			if (
				(image.status === "succeeded" &&
					(image.baseImageId === undefined || image.diskDigest === undefined)) ||
				(image.status === "failed" &&
					(image.baseImageId !== undefined ||
						image.diskDigest !== undefined ||
						image.cached))
			) {
				return yield* ProtocolDecodeError.make({
					reason: "invalid-message",
					detail: "Observed base-image status does not match its result metadata",
				});
			}
		}
	}
	if (message._tag === "DesiredState") {
		for (const build of message.baseImageBuilds) {
			if (
				(build.platform === "linux-amd64-firecracker-v1" &&
					build.architecture !== "amd64") ||
				(build.platform === "darwin-arm64-vfkit-v1" && build.architecture !== "arm64")
			) {
				return yield* ProtocolDecodeError.make({
					reason: "invalid-message",
					detail: "Base-image platform and architecture do not match",
				});
			}
		}
	}
	return message;
});

export const decodeProtocolMessage = Effect.fn("Protocol.decodeMessage")(function* (
	encoded: string,
) {
	const encodedBytes = new TextEncoder().encode(encoded).byteLength;
	if (encodedBytes > MAX_ENCODED_MESSAGE_BYTES) {
		return yield* ProtocolDecodeError.make({
			reason: "message-too-large",
			detail: `Encoded message is ${encodedBytes} bytes; maximum is ${MAX_ENCODED_MESSAGE_BYTES}`,
		});
	}

	const parsed = yield* parseJson(encoded);
	const message = yield* Schema.decodeUnknownEffect(ProtocolMessage)(parsed, {
		errors: "all",
		onExcessProperty: "error",
	}).pipe(
		Effect.mapError((error) =>
			ProtocolDecodeError.make({ reason: "invalid-message", detail: error.message }),
		),
	);
	return yield* validateMessage(message);
});
