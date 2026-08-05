import { Schema } from "effect";

import { NonEmptyString, PositiveInteger } from "./ids.js";

const Port = PositiveInteger.pipe(Schema.check(Schema.isLessThanOrEqualTo(65_535)));

export class ControllerConfig extends Schema.Class<ControllerConfig>("ControllerConfig")({
	schemaVersion: Schema.Literal(1),
	dataDirectory: NonEmptyString,
	controllerNodeId: NonEmptyString,
	agentVersion: NonEmptyString,
	userApi: Schema.Struct({
		bindAddress: Schema.Literal("127.0.0.1"),
		port: Port,
	}),
	hostSession: Schema.Struct({
		bindAddress: NonEmptyString,
		port: Port,
	}),
	tailscaleLocalApi: Schema.Struct({
		sharedDirectory: NonEmptyString,
		capabilityVersion: PositiveInteger,
	}),
}) {}
