import {
	type AgentRun,
	type ExecutionEpoch,
	IncarnationId,
	NonEmptyString,
	type PlacementAttempt,
	type Sandbox,
	Timestamp,
	type WorkOrder,
} from "@nartctl/domain";
import {
	ControllerHello,
	DesiredState,
	decodeProtocolMessage,
	type HostHello,
	type ObservedSnapshot,
	PROTOCOL_VERSION,
	type WorkOrderLaunchIntent,
} from "@nartctl/protocol";
import { Clock, Effect, Option, Ref, Schema } from "effect";
import type * as Socket from "effect/unstable/socket/Socket";

import { BaseImageStore } from "./base-images.js";
import { HostEnrollmentStore } from "./enrollment.js";
import { HostResyncStore } from "./host-resync.js";
import { SandboxExerciseStore } from "./sandbox-exercises.js";
import { SandboxStore } from "./sandboxes.js";
import { TailnetIdentity } from "./tailnet-identity.js";
import { WorkOrderStore } from "./work-orders.js";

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
		const resyncs = yield* HostResyncStore;
		const sandboxExercises = yield* SandboxExerciseStore;
		const sandboxStore = yield* SandboxStore;
		const workOrders = yield* WorkOrderStore;
		const synchronized = yield* Ref.make(false);
		const currentTimestamp = Effect.fn("Controller.currentTimestamp")(function* () {
			const now = yield* Clock.currentTimeMillis;
			return yield* Schema.decodeUnknownEffect(Timestamp)(new Date(now).toISOString());
		});
		const writeInventoryRequest = Effect.fn("Controller.writeInventoryRequest")(function* () {
			yield* write(
				JSON.stringify(
					DesiredState.make({
						protocolVersion: PROTOCOL_VERSION,
						incarnationId: controller.incarnationId,
						mode: "inventory",
						revision: 0,
						acceptedWorkOrders: [],
						sandboxes: [],
						agentRuns: [],
						placementAttempts: [],
						executionEpochs: [],
						cancellations: [],
						inputEnvelopeRefs: [],
						baseImageBuilds: [],
						sandboxExercises: [],
						workOrderLaunches: [],
					}),
				),
			);
		});
		const writeReconcileState = Effect.fn("Controller.writeReconcileState")(function* (
			host: HostHello,
			sandboxDesired: {
				readonly revision: number;
				readonly sandboxes: ReadonlyArray<Sandbox>;
			},
			workOrderDesired: {
				readonly revision: number;
				readonly workOrders: ReadonlyArray<WorkOrder>;
				readonly agentRuns: ReadonlyArray<AgentRun>;
				readonly placementAttempts: ReadonlyArray<PlacementAttempt>;
				readonly executionEpochs: ReadonlyArray<ExecutionEpoch>;
				readonly launches: ReadonlyArray<WorkOrderLaunchIntent>;
			},
		) {
			const desired = yield* images.desiredForHost(host.hostId);
			const exercises = yield* sandboxExercises.desiredForHost(host.hostId);
			const message = DesiredState.make({
				protocolVersion: PROTOCOL_VERSION,
				incarnationId: controller.incarnationId,
				mode: "reconcile",
				revision: Math.max(
					desired.revision,
					exercises.revision,
					sandboxDesired.revision,
					workOrderDesired.revision,
				),
				acceptedWorkOrders: workOrderDesired.workOrders,
				sandboxes: sandboxDesired.sandboxes,
				agentRuns: workOrderDesired.agentRuns,
				placementAttempts: workOrderDesired.placementAttempts,
				executionEpochs: workOrderDesired.executionEpochs,
				cancellations: [],
				inputEnvelopeRefs: [],
				baseImageBuilds: desired.builds,
				sandboxExercises: exercises.exercises,
				workOrderLaunches: workOrderDesired.launches,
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
					const now = yield* currentTimestamp();
					yield* resyncs.begin(
						session.hello.hostId,
						session.hello.bootId,
						controller.incarnationId,
						now,
					);
					yield* write(JSON.stringify(session.response));
					yield* Ref.set(authenticated, Option.some(session.hello));
					return yield* writeInventoryRequest();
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
				const timestamp = yield* currentTimestamp();
				yield* workOrders.observeHostOwnership(
					snapshot.hostId,
					snapshot.bootId,
					{
						acceptedWorkOrderIds: snapshot.acceptedWorkOrderIds,
						sandboxes: snapshot.sandboxes,
						agentRuns: snapshot.agentRuns,
						placementAttempts: snapshot.placementAttempts,
						executionEpochs: snapshot.executionEpochs,
						executions: snapshot.workOrderExecutions,
					},
					timestamp,
				);
				yield* images.observe(snapshot.hostId, snapshot.baseImages, timestamp);
				yield* sandboxExercises.observe(
					snapshot.hostId,
					snapshot.sandboxExercises,
					timestamp,
				);
				const sandboxDesired = yield* sandboxStore.desiredForHost(snapshot.hostId);
				const workOrderDesired = yield* workOrders.desiredForHost(snapshot.hostId);
				if (!(yield* Ref.get(synchronized))) {
					yield* resyncs.complete(
						snapshot.hostId,
						snapshot.bootId,
						controller.incarnationId,
						snapshot.restartEvidence,
						sandboxDesired.sandboxes,
						workOrderDesired.placementAttempts,
						snapshot.sandboxInventory,
						timestamp,
					);
					yield* Ref.set(synchronized, true);
				}
				yield* writeReconcileState(current.value, sandboxDesired, workOrderDesired);
			}),
		);
	},
);
