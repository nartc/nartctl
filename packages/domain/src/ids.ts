import { Schema } from "effect";

const randomId = (brand: string) =>
	Schema.String.pipe(Schema.check(Schema.isUUID(4)), Schema.brand(brand));

export const HostId = randomId("HostId");
export type HostId = typeof HostId.Type;

export const EnvironmentId = randomId("EnvironmentId");
export type EnvironmentId = typeof EnvironmentId.Type;

export const EnvironmentRevisionId = randomId("EnvironmentRevisionId");
export type EnvironmentRevisionId = typeof EnvironmentRevisionId.Type;

export const BaseImageBuildId = randomId("BaseImageBuildId");
export type BaseImageBuildId = typeof BaseImageBuildId.Type;

export const BaseImageId = Schema.String.pipe(
	Schema.check(Schema.isPattern(/^[0-9a-f]{64}$/, { expected: "a base-image compatibility ID" })),
	Schema.brand("BaseImageId"),
);
export type BaseImageId = typeof BaseImageId.Type;

export const TemplateId = randomId("TemplateId");
export type TemplateId = typeof TemplateId.Type;

export const TemplateRevisionId = randomId("TemplateRevisionId");
export type TemplateRevisionId = typeof TemplateRevisionId.Type;

export const WorkOrderId = randomId("WorkOrderId");
export type WorkOrderId = typeof WorkOrderId.Type;

export const SandboxId = randomId("SandboxId");
export type SandboxId = typeof SandboxId.Type;

export const AgentRunId = randomId("AgentRunId");
export type AgentRunId = typeof AgentRunId.Type;

export const AttemptId = randomId("AttemptId");
export type AttemptId = typeof AttemptId.Type;

export const ExecutionEpochId = randomId("ExecutionEpochId");
export type ExecutionEpochId = typeof ExecutionEpochId.Type;

export const ConditionId = randomId("ConditionId");
export type ConditionId = typeof ConditionId.Type;

export const EventId = randomId("EventId");
export type EventId = typeof EventId.Type;

export const ArtifactId = randomId("ArtifactId");
export type ArtifactId = typeof ArtifactId.Type;

export const InputId = randomId("InputId");
export type InputId = typeof InputId.Type;

export const GuestRequestId = randomId("GuestRequestId");
export type GuestRequestId = typeof GuestRequestId.Type;

export const StreamId = randomId("StreamId");
export type StreamId = typeof StreamId.Type;

export const IncarnationId = randomId("IncarnationId");
export type IncarnationId = typeof IncarnationId.Type;

export const BootId = randomId("BootId");
export type BootId = typeof BootId.Type;

export const FencingToken = randomId("FencingToken");
export type FencingToken = typeof FencingToken.Type;

export const Timestamp = Schema.String.pipe(
	Schema.check(
		Schema.isPattern(/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?Z$/, {
			expected: "an RFC 3339 UTC timestamp",
		}),
	),
	Schema.brand("Timestamp"),
);
export type Timestamp = typeof Timestamp.Type;

export const GitCommit = Schema.String.pipe(
	Schema.check(Schema.isPattern(/^[0-9a-f]{40}$/, { expected: "a full lowercase Git commit" })),
	Schema.brand("GitCommit"),
);
export type GitCommit = typeof GitCommit.Type;

export const Sha256Digest = Schema.String.pipe(
	Schema.check(Schema.isPattern(/^sha256:[0-9a-f]{64}$/, { expected: "a sha256:<hex> digest" })),
	Schema.brand("Sha256Digest"),
);
export type Sha256Digest = typeof Sha256Digest.Type;

export const NonEmptyString = Schema.String.pipe(Schema.check(Schema.isNonEmpty()));
export const NonNegativeInteger = Schema.Int.pipe(Schema.check(Schema.isGreaterThanOrEqualTo(0)));
export const PositiveInteger = Schema.Int.pipe(Schema.check(Schema.isGreaterThan(0)));
