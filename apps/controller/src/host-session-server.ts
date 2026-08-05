import { createServer } from "node:http";

import { NodeHttpServer } from "@effect/platform-node";
import { Layer } from "effect";
import { HttpRouter } from "effect/unstable/http";
import type { ControllerSessionIdentity } from "./host-session.js";
import { hostSessionRoute } from "./host-session-listener.js";

export interface HostSessionServerConfig {
	readonly bindAddress: string;
	readonly port: number;
}

export const hostSessionServerLayer = (
	config: HostSessionServerConfig,
	controller: ControllerSessionIdentity,
) => {
	const serverLayer = NodeHttpServer.layer(createServer, {
		host: config.bindAddress,
		port: config.port,
		websocket: { perMessageDeflate: false },
	});
	return HttpRouter.serve(hostSessionRoute(controller), {
		disableLogger: true,
	}).pipe(Layer.provide(serverLayer));
};
