import { Schema } from "effect";

import {
  AgentRunId,
  ArtifactId,
  AttemptId,
  BootId,
  ConditionId,
  EnvironmentId,
  EnvironmentRevisionId,
  ExecutionEpochId,
  FencingToken,
  GitCommit,
  HostId,
  IncarnationId,
  NonEmptyString,
  NonNegativeInteger,
  PositiveInteger,
  SandboxId,
  Sha256Digest,
  TemplateId,
  TemplateRevisionId,
  Timestamp,
  WorkOrderId,
} from "./ids.js";

export const Platform = Schema.Literals(["linux-amd64-firecracker-v1", "darwin-arm64-vfkit-v1"]);
export type Platform = typeof Platform.Type;

export const HostEnrollmentState = Schema.Literals(["enrolled", "cordoned", "revoked"]);
export const ReadinessState = Schema.Literals(["ready", "unavailable", "needs-owner-unlock"]);

export class Host extends Schema.Class<Host>("Host")({
  id: HostId,
  name: NonEmptyString,
  tailscaleNodeId: NonEmptyString,
  platform: Platform,
  enrollmentState: HostEnrollmentState,
  bootId: BootId,
  capacity: Schema.Struct({
    maxVms: PositiveInteger,
    maxImageBuilders: PositiveInteger,
  }),
  gitSsh: Schema.Struct({
    displayName: NonEmptyString,
    publicKeyFingerprint: NonEmptyString,
    readiness: ReadinessState,
  }),
}) {}

export class EnvironmentVariant extends Schema.Class<EnvironmentVariant>("EnvironmentVariant")({
  platform: Platform,
  baseImageSource: NonEmptyString,
  baseImageDigest: Sha256Digest,
  guestVersion: NonEmptyString,
  preparation: Schema.Array(NonEmptyString),
}) {}

export class EnvironmentRevision extends Schema.Class<EnvironmentRevision>("EnvironmentRevision")({
  environmentId: EnvironmentId,
  revisionId: EnvironmentRevisionId,
  revision: PositiveInteger,
  name: NonEmptyString,
  createdAt: Timestamp,
  variants: Schema.Array(EnvironmentVariant),
}) {}

export const RuntimeInputDestination = Schema.Union([
  Schema.TaggedStruct("EnvironmentVariable", { name: NonEmptyString }),
  Schema.TaggedStruct("File", { path: NonEmptyString, mode: PositiveInteger }),
]);

export class RuntimeInputDeclaration extends Schema.Class<RuntimeInputDeclaration>(
  "RuntimeInputDeclaration",
)({
  name: NonEmptyString,
  protected: Schema.Boolean,
  destination: RuntimeInputDestination,
}) {}

export class TemplateRevision extends Schema.Class<TemplateRevision>("TemplateRevision")({
  templateId: TemplateId,
  revisionId: TemplateRevisionId,
  revision: PositiveInteger,
  name: NonEmptyString,
  createdAt: Timestamp,
  environmentRevisionId: EnvironmentRevisionId,
  repositorySshUrl: NonEmptyString,
  allowedGitHosts: Schema.Array(NonEmptyString),
  pinnedHostKeys: Schema.Array(NonEmptyString),
  gitRequiredDuring: Schema.Array(Schema.Literals(["prepare", "runtime"])),
  prepareCommands: Schema.Array(NonEmptyString),
  runtimeInputs: Schema.Array(RuntimeInputDeclaration),
  initCommands: Schema.Array(NonEmptyString),
  workloadCommands: Schema.Array(NonEmptyString),
  readinessCommands: Schema.Array(NonEmptyString),
  previewPorts: Schema.Array(PositiveInteger),
  retentionHours: PositiveInteger,
}) {}

export const WorkOrderPhase = Schema.Literals([
  "queued",
  "accepted",
  "active",
  "succeeded",
  "failed",
  "canceled",
]);
export type WorkOrderPhase = typeof WorkOrderPhase.Type;

export const WorkOrderStatus = Schema.Union([WorkOrderPhase, Schema.Literal("blocked")]);
export type WorkOrderStatus = typeof WorkOrderStatus.Type;

export const RecoveryPolicy = Schema.Literals(["continue-existing", "pause-for-review"]);
export type RecoveryPolicy = typeof RecoveryPolicy.Type;

export class WorkOrder extends Schema.Class<WorkOrder>("WorkOrder")({
  id: WorkOrderId,
  createdAt: Timestamp,
  instruction: NonEmptyString,
  context: Schema.optionalKey(Schema.String),
  repositorySshUrl: NonEmptyString,
  baseCommit: GitCommit,
  patchDigest: Schema.optionalKey(Sha256Digest),
  templateRevisionId: TemplateRevisionId,
  platformConstraints: Schema.Array(Platform),
  preferredHostId: Schema.optionalKey(HostId),
  runtimeOverrides: Schema.Record(Schema.String, Schema.String),
  recoveryPolicy: RecoveryPolicy,
  requestedPreviewPorts: Schema.Array(PositiveInteger),
  retentionHours: PositiveInteger,
  phase: WorkOrderPhase,
  pinned: Schema.Boolean,
}) {}

export const SandboxDesiredState = Schema.Literals(["running", "parked", "destroyed"]);
export const SandboxObservedLifecycle = Schema.Literals([
  "queued",
  "preparing-disk",
  "booting-vm",
  "waiting-for-guest-agent",
  "configuring-guest",
  "materializing-inputs",
  "running-init",
  "starting-workload",
  "running-readiness",
  "ready",
  "parking",
  "parked",
  "resuming",
  "recovering",
  "destroying",
  "destroyed",
  "failed",
]);

export class Sandbox extends Schema.Class<Sandbox>("Sandbox")({
  id: SandboxId,
  workOrderId: WorkOrderId,
  hostId: HostId,
  templateRevisionId: TemplateRevisionId,
  desiredState: SandboxDesiredState,
  desiredRevision: NonNegativeInteger,
  observedLifecycle: SandboxObservedLifecycle,
  currentAttemptId: Schema.optionalKey(AttemptId),
  currentEpochId: Schema.optionalKey(ExecutionEpochId),
  guestBootId: Schema.optionalKey(BootId),
}) {}

export const AttemptState = Schema.Literals([
  "pending",
  "running",
  "succeeded",
  "failed",
  "fenced",
]);
export const EpochState = Schema.Literals([
  "pending",
  "running",
  "succeeded",
  "failed",
  "interrupted",
  "fenced",
]);
export const EpochMinter = Schema.Literals(["controller", "host-recovery"]);

export class ExecutionEpoch extends Schema.Class<ExecutionEpoch>("ExecutionEpoch")({
  id: ExecutionEpochId,
  attemptId: AttemptId,
  parentEpochId: Schema.optionalKey(ExecutionEpochId),
  mintedBy: EpochMinter,
  fencingToken: FencingToken,
  hostBootId: BootId,
  harnessSessionId: Schema.optionalKey(NonEmptyString),
  startedAt: Timestamp,
  endedAt: Schema.optionalKey(Timestamp),
  state: EpochState,
}) {}

export class PlacementAttempt extends Schema.Class<PlacementAttempt>("PlacementAttempt")({
  id: AttemptId,
  agentRunId: AgentRunId,
  hostId: HostId,
  sandboxId: SandboxId,
  startedAt: Timestamp,
  endedAt: Schema.optionalKey(Timestamp),
  state: AttemptState,
  epochIds: Schema.Array(ExecutionEpochId),
}) {}

export class AgentRun extends Schema.Class<AgentRun>("AgentRun")({
  id: AgentRunId,
  workOrderId: WorkOrderId,
  attemptIds: Schema.Array(AttemptId),
}) {}

export const ConditionKind = Schema.Literals([
  "waiting-for-host",
  "needs-secret-unlock",
  "needs-ssh-unlock",
  "needs-guest-upgrade",
  "needs-agent-resume",
  "needs-attention",
  "preview-verification-failed",
  "host-disk-critical",
  "recovery-failed",
  "lost",
  "unrecognized-after-controller-restore",
]);

export const ConditionSubjectKind = Schema.Literals([
  "host",
  "work-order",
  "sandbox",
  "attempt",
  "execution-epoch",
]);

export class Condition extends Schema.Class<Condition>("Condition")({
  id: ConditionId,
  kind: ConditionKind,
  subjectKind: ConditionSubjectKind,
  subjectId: NonEmptyString,
  classification: Schema.Literals(["blocking", "attention"]),
  reason: NonEmptyString,
  evidence: Schema.Record(Schema.String, Schema.String),
  firstObservedAt: Timestamp,
  lastObservedAt: Timestamp,
  resolvedAt: Schema.optionalKey(Timestamp),
}) {}

export const ArtifactKind = Schema.Literals([
  "patch",
  "log",
  "screenshot",
  "video",
  "test-report",
  "coverage",
  "build-output",
  "diagnostic-bundle",
]);

export class Artifact extends Schema.Class<Artifact>("Artifact")({
  id: ArtifactId,
  workOrderId: WorkOrderId,
  hostId: HostId,
  kind: ArtifactKind,
  name: NonEmptyString,
  relativePath: NonEmptyString,
  sizeBytes: NonNegativeInteger,
  mediaType: Schema.optionalKey(NonEmptyString),
  createdAt: Timestamp,
  pinned: Schema.Boolean,
}) {}

export class ControllerIncarnation extends Schema.Class<ControllerIncarnation>(
  "ControllerIncarnation",
)({
  id: IncarnationId,
  startedAt: Timestamp,
  desiredRevision: NonNegativeInteger,
  inventoryState: Schema.Literals(["full-resync-required", "ready"]),
}) {}

export class ControllerDirectoryLock extends Schema.Class<ControllerDirectoryLock>(
  "ControllerDirectoryLock",
)({
  dataDirectory: NonEmptyString,
  incarnationId: IncarnationId,
  processId: PositiveInteger,
}) {}

export class RecoveryProjection extends Schema.Class<RecoveryProjection>("RecoveryProjection")({
  workOrderId: WorkOrderId,
  conditionIds: Schema.Array(ConditionId),
  attentionRequired: Schema.Boolean,
  blocking: Schema.Boolean,
}) {}
