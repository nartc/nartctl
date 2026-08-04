import {
  AgentRunId,
  AttemptId,
  BootId,
  ExecutionEpoch,
  ExecutionEpochId,
  FencingToken,
  HostId,
  IncarnationId,
  InputId,
  NonEmptyString,
  NonNegativeInteger,
  Platform,
  PositiveInteger,
  Sandbox,
  SandboxId,
  Sha256Digest,
  StreamId,
  TemplateRevisionId,
  Timestamp,
  WorkOrder,
  WorkOrderId,
} from "@nartctl/domain";
import { Schema } from "effect";

export const PROTOCOL_VERSION = 1;
export const ProtocolVersion = Schema.Literal(PROTOCOL_VERSION);

export class ControllerHello extends Schema.TaggedClass<ControllerHello>()("ControllerHello", {
  protocolVersion: ProtocolVersion,
  controllerNodeId: NonEmptyString,
  incarnationId: IncarnationId,
  agentVersion: NonEmptyString,
}) {}

export class HostHello extends Schema.TaggedClass<HostHello>()("HostHello", {
  protocolVersion: ProtocolVersion,
  hostId: HostId,
  tailscaleNodeId: NonEmptyString,
  bootId: BootId,
  agentVersion: NonEmptyString,
  platform: Platform,
  capacity: Schema.Struct({
    maxVms: PositiveInteger,
    activeVms: NonNegativeInteger,
  }),
  dependencies: Schema.Record(Schema.String, Schema.Boolean),
  gitSshIdentity: Schema.Struct({
    displayName: NonEmptyString,
    publicKeyFingerprint: NonEmptyString,
    readiness: Schema.Literals(["ready", "unavailable", "needs-owner-unlock"]),
  }),
  firstAvailableSequence: NonNegativeInteger,
  lastProducedSequence: NonNegativeInteger,
  lastAcknowledgedSequence: NonNegativeInteger,
}) {}

export class DesiredState extends Schema.TaggedClass<DesiredState>()("DesiredState", {
  protocolVersion: ProtocolVersion,
  incarnationId: IncarnationId,
  revision: NonNegativeInteger,
  acceptedWorkOrders: Schema.Array(WorkOrder),
  sandboxes: Schema.Array(Sandbox),
  agentRunIds: Schema.Array(AgentRunId),
  executionEpochs: Schema.Array(ExecutionEpoch),
  cancellations: Schema.Array(WorkOrderId),
  inputEnvelopeRefs: Schema.Array(NonEmptyString),
}) {}

export class ObservedSnapshot extends Schema.TaggedClass<ObservedSnapshot>()("ObservedSnapshot", {
  protocolVersion: ProtocolVersion,
  hostId: HostId,
  bootId: BootId,
  acceptedWorkOrderIds: Schema.Array(WorkOrderId),
  sandboxes: Schema.Array(Sandbox),
  executionEpochs: Schema.Array(ExecutionEpoch),
  activeProcessIds: Schema.Array(PositiveInteger),
  freeDiskBytes: NonNegativeInteger,
  firstAvailableSequence: NonNegativeInteger,
  lastProducedSequence: NonNegativeInteger,
  lastAcknowledgedSequence: NonNegativeInteger,
}) {}

export class GuestHello extends Schema.TaggedClass<GuestHello>()("GuestHello", {
  protocolVersion: ProtocolVersion,
  sandboxId: SandboxId,
  guestBootId: BootId,
  agentVersion: NonEmptyString,
  preparedImageRevision: NonEmptyString,
  configuredTemplateRevisionId: TemplateRevisionId,
}) {}

export class HostEvent extends Schema.TaggedClass<HostEvent>()("HostEvent", {
  protocolVersion: ProtocolVersion,
  hostId: HostId,
  hostBootId: BootId,
  incarnationId: IncarnationId,
  sequence: NonNegativeInteger,
  workOrderId: Schema.optionalKey(WorkOrderId),
  sandboxId: Schema.optionalKey(SandboxId),
  agentRunId: Schema.optionalKey(AgentRunId),
  attemptId: Schema.optionalKey(AttemptId),
  executionEpochId: Schema.optionalKey(ExecutionEpochId),
  eventType: NonEmptyString,
  timestamp: Timestamp,
  reason: NonEmptyString,
  desiredRevision: Schema.optionalKey(NonNegativeInteger),
  fencingToken: Schema.optionalKey(FencingToken),
  data: Schema.Record(Schema.String, Schema.String),
}) {}

export class InputIntent extends Schema.TaggedClass<InputIntent>()("InputIntent", {
  protocolVersion: ProtocolVersion,
  inputId: InputId,
  workOrderId: WorkOrderId,
  attemptId: AttemptId,
  executionEpochId: ExecutionEpochId,
  fencingToken: FencingToken,
  sequence: NonNegativeInteger,
  payloadDigest: Sha256Digest,
  body: Schema.String,
}) {}

export class DialRequest extends Schema.TaggedClass<DialRequest>()("DialRequest", {
  protocolVersion: ProtocolVersion,
  sandboxId: SandboxId,
  approvedService: NonEmptyString,
  port: PositiveInteger,
  streamId: StreamId,
}) {}

export const SshAgentSubject = Schema.Union([
  Schema.TaggedStruct("SandboxAttempt", {
    sandboxId: SandboxId,
    attemptId: AttemptId,
    executionEpochId: ExecutionEpochId,
    fencingToken: FencingToken,
  }),
  Schema.TaggedStruct("PrepareAttempt", {
    templateRevisionId: TemplateRevisionId,
    attemptId: AttemptId,
  }),
]);

export class SshAgentOpen extends Schema.TaggedClass<SshAgentOpen>()("SshAgentOpen", {
  protocolVersion: ProtocolVersion,
  subject: SshAgentSubject,
  gitIdentityFingerprint: NonEmptyString,
  gitIdentityConfigRevision: NonNegativeInteger,
  streamId: StreamId,
}) {}

export const ProtocolMessage = Schema.Union([
  ControllerHello,
  HostHello,
  DesiredState,
  ObservedSnapshot,
  GuestHello,
  HostEvent,
  InputIntent,
  DialRequest,
  SshAgentOpen,
]);
export type ProtocolMessage = typeof ProtocolMessage.Type;
