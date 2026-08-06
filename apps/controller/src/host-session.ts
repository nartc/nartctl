import { IncarnationId, NonEmptyString, Timestamp } from "@nartctl/domain";
import {
	ControllerHello,
	DesiredState,
	decodeProtocolMessage,
	type HostHello,
	type ObservedSnapshot,
	PROTOCOL_VERSION,
} from "@nartctl/protocol";
import { Clock, Effect, Option, Ref, Schema } from "effect";
import type * as Socket from "effect/unstable/socket/Socket";

import { BaseImageStore } from "./base-images.js";
import { HostEnrollmentStore } from "./enrollment.js";
import { SandboxExerciseStore } from "./sandbox-exercises.js";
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
		const authenticated = yield* Ref.make(Option.none<HostHello>());
		const write = yield* socket.writer;
		const images = yield* BaseImageStore;
		const sandboxExercises = yield* SandboxExerciseStore;
		const writeDesiredState = Effect.fn("Controller.writeDesiredState")(function* (
			host: HostHello,
		) {
			const desired = yield* images.desiredForHost(host.hostId);
			const exercises = yield* sandboxExercises.desiredForHost(host.hostId);
			const message = DesiredState.make({
				protocolVersion: PROTOCOL_VERSION,
				incarnationId: controller.incarnationId,
				revision: Math.max(desired.revision, exercises.revision),
				acceptedWorkOrders: [],
				sandboxes: [],
				agentRunIds: [],
				executionEpochs: [],
				cancellations: [],
				inputEnvelopeRefs: [],
				baseImageBuilds: desired.builds,
				sandboxExercises: exercises.exercises,
			});
			yield* write(JSON.stringify(message));
		});
		yield* socket.runString((encoded) =>
			Effect.gen(function* () {
				const current = yield* Ref.get(authenticated);
				if (Option.isNone(current)) {
					const session = yield* authenticateHostHello(
						encoded,
						remoteAddress,
						controller,
					);
					yield* write(JSON.stringify(session.response));
					yield* Ref.set(authenticated, Option.some(session.hello));
					return yield* writeDesiredState(session.hello);
				}
				const message = yield* decodeProtocolMessage(encoded).pipe(
					Effect.mapError((error) =>
						HostSessionProtocolError.make({
							detail: `decode Host session message: ${error.message}`,
						}),
					),
				);
				if (message._tag !== "ObservedSnapshot") {
					return yield* HostSessionProtocolError.make({
						detail: `expected ObservedSnapshot, received ${message._tag}`,
					});
				}
				const snapshot: ObservedSnapshot = message;
				if (
					snapshot.hostId !== current.value.hostId ||
					snapshot.bootId !== current.value.bootId
				) {
					return yield* HostSessionProtocolError.make({
						detail: "ObservedSnapshot identity does not match authenticated HostHello",
					});
				}
				const now = yield* Clock.currentTimeMillis;
				const timestamp = yield* Schema.decodeUnknownEffect(Timestamp)(
					new Date(now).toISOString(),
				);
				yield* images.observe(snapshot.hostId, snapshot.baseImages, timestamp);
				yield* sandboxExercises.observe(
					snapshot.hostId,
					snapshot.sandboxExercises,
					timestamp,
				);
				yield* writeDesiredState(current.value);
			}),
		);
	},
);
