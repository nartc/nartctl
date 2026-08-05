import { IncarnationId, NonEmptyString } from "@nartctl/domain";
import {
	ControllerHello,
	decodeProtocolMessage,
	type HostHello,
	PROTOCOL_VERSION,
} from "@nartctl/protocol";
import { Effect, Ref, Schema } from "effect";
import type * as Socket from "effect/unstable/socket/Socket";

import { HostEnrollmentStore } from "./enrollment.js";
import { TailnetIdentity } from "./tailnet-identity.js";

export class ControllerSessionIdentity extends Schema.Class<ControllerSessionIdentity>(
	"ControllerSessionIdentity",
)({
	stableNodeId: NonEmptyString,
	incarnationId: IncarnationId,
	agentVersion: NonEmptyString,
}) {}

export class HostSessionProtocolError extends Schema.TaggedErrorClass<HostSessionProtocolError>()(
	"HostSessionProtocolError",
	{
		detail: NonEmptyString,
	},
) {}

export interface AuthenticatedHostSession {
	readonly hello: HostHello;
	readonly response: ControllerHello;
}

export const authenticateHostHello = Effect.fn("Controller.authenticateHostHello")(function* (
	encoded: string,
	remoteAddress: string,
	controller: ControllerSessionIdentity,
) {
	const message = yield* decodeProtocolMessage(encoded).pipe(
		Effect.mapError((error) =>
			HostSessionProtocolError.make({
				detail: `decode HostHello: ${error.message}`,
			}),
		),
	);
	if (message._tag !== "HostHello") {
		return yield* HostSessionProtocolError.make({
			detail: `first Host session message must be HostHello, received ${message._tag}`,
		});
	}

	const identity = yield* TailnetIdentity;
	const peer = yield* identity.whoIs(remoteAddress);
	const enrollments = yield* HostEnrollmentStore;
	yield* enrollments.authorizeSession({
		hostId: message.hostId,
		claimedTailscaleNodeId: message.tailscaleNodeId,
		platform: message.platform,
		peer,
	});

	return {
		hello: message,
		response: ControllerHello.make({
			protocolVersion: PROTOCOL_VERSION,
			controllerNodeId: controller.stableNodeId,
			incarnationId: controller.incarnationId,
			agentVersion: controller.agentVersion,
		}),
	};
});

export const serveAuthenticatedHostSession = Effect.fn("Controller.serveAuthenticatedHostSession")(
	function* (
		socket: Socket.Socket,
		remoteAddress: string,
		controller: ControllerSessionIdentity,
	) {
		const authenticated = yield* Ref.make(false);
		const write = yield* socket.writer;
		yield* socket.runString((encoded) =>
			Effect.gen(function* () {
				if (yield* Ref.get(authenticated)) {
					return yield* HostSessionProtocolError.make({
						detail: "Host session message handling is unavailable before full resync",
					});
				}
				const session = yield* authenticateHostHello(encoded, remoteAddress, controller);
				yield* write(JSON.stringify(session.response));
				yield* Ref.set(authenticated, true);
			}),
		);
	},
);
