import { Effect, Option } from "effect";
import { HttpRouter, HttpServerRequest, HttpServerResponse } from "effect/unstable/http";

import {
	type ControllerSessionIdentity,
	HostSessionProtocolError,
	serveAuthenticatedHostSession,
} from "./host-session.js";

const remoteAddress = Effect.fn("Controller.hostSessionRemoteAddress")(function* () {
	const request = yield* HttpServerRequest.HttpServerRequest;
	return yield* Option.match(request.remoteAddress, {
		onNone: () =>
			HostSessionProtocolError.make({
				detail: "Host session remote address is unavailable",
			}),
		onSome: Effect.succeed,
	});
});

export const hostSessionRoute = (controller: ControllerSessionIdentity) =>
	HttpRouter.add(
		"GET",
		"/v1/host-session",
		Effect.gen(function* () {
			const request = yield* HttpServerRequest.HttpServerRequest;
			const peerAddress = yield* remoteAddress();
			const socket = yield* request.upgrade;
			yield* serveAuthenticatedHostSession(socket, peerAddress, controller);
			return HttpServerResponse.empty();
		}),
	);
