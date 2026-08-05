import { Schema } from "effect";

export class NartctlCliConfig extends Schema.Class<NartctlCliConfig>("NartctlCliConfig")({
	schemaVersion: Schema.Literal(1),
	controllerBaseUrl: Schema.URLFromString,
	defaultHost: Schema.optionalKey(Schema.NonEmptyString),
	defaultTemplate: Schema.optionalKey(Schema.NonEmptyString),
}) {}
