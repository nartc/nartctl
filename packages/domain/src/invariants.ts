import { Effect, Schema } from "effect";

import type {
  AgentRun,
  Condition,
  ExecutionEpoch,
  PlacementAttempt,
  Sandbox,
  WorkOrder,
  WorkOrderPhase,
  WorkOrderStatus,
} from "./models.js";

export class DomainInvariantError extends Schema.TaggedErrorClass<DomainInvariantError>()(
  "DomainInvariantError",
  {
    invariant: Schema.String,
    detail: Schema.String,
  },
) {}

export const deriveWorkOrderStatus = Effect.fn("deriveWorkOrderStatus")(function* (
  phase: WorkOrderPhase,
  relatedConditions: ReadonlyArray<Condition>,
) {
  const blocked = relatedConditions.some(
    (condition) => condition.classification === "blocking" && condition.resolvedAt === undefined,
  );
  const status: WorkOrderStatus = blocked ? "blocked" : phase;
  return status;
});

export const validateAgentRunRelationships = Effect.fn("validateAgentRunRelationships")(function* (
  run: AgentRun,
  workOrder: WorkOrder,
  attempts: ReadonlyArray<PlacementAttempt>,
  epochs: ReadonlyArray<ExecutionEpoch>,
) {
  if (run.workOrderId !== workOrder.id) {
    return yield* DomainInvariantError.make({
      invariant: "one-agent-run-per-work-order",
      detail: "AgentRun and WorkOrder IDs do not match",
    });
  }

  const attemptIds = new Set(run.attemptIds);
  if (attemptIds.size !== run.attemptIds.length || attempts.length !== run.attemptIds.length) {
    return yield* DomainInvariantError.make({
      invariant: "ordered-attempt-ownership",
      detail: "AgentRun attempt IDs must be unique and complete",
    });
  }

  for (const attempt of attempts) {
    if (attempt.agentRunId !== run.id || !attemptIds.has(attempt.id)) {
      return yield* DomainInvariantError.make({
        invariant: "ordered-attempt-ownership",
        detail: `Attempt ${attempt.id} is not owned by AgentRun ${run.id}`,
      });
    }

    const ownedEpochs = epochs.filter((epoch) => epoch.attemptId === attempt.id);
    if (ownedEpochs.length !== attempt.epochIds.length) {
      return yield* DomainInvariantError.make({
        invariant: "epoch-ownership",
        detail: `Attempt ${attempt.id} does not own exactly its declared epochs`,
      });
    }
    for (const epochId of attempt.epochIds) {
      if (!ownedEpochs.some((epoch) => epoch.id === epochId)) {
        return yield* DomainInvariantError.make({
          invariant: "epoch-ownership",
          detail: `Epoch ${epochId} is missing from attempt ${attempt.id}`,
        });
      }
    }
  }
});

export const validateHostRecoveryEpoch = Effect.fn("validateHostRecoveryEpoch")(function* (
  workOrder: WorkOrder,
  sandbox: Sandbox,
  attempt: PlacementAttempt,
  parent: ExecutionEpoch,
  successor: ExecutionEpoch,
) {
  if (workOrder.recoveryPolicy !== "continue-existing") {
    return yield* DomainInvariantError.make({
      invariant: "asymmetric-epoch-minting",
      detail: "Host recovery minting requires continue-existing policy",
    });
  }
  if (
    sandbox.workOrderId !== workOrder.id ||
    sandbox.id !== attempt.sandboxId ||
    sandbox.hostId !== attempt.hostId ||
    parent.attemptId !== attempt.id ||
    successor.attemptId !== attempt.id
  ) {
    return yield* DomainInvariantError.make({
      invariant: "same-attempt-host-sandbox-recovery",
      detail: "A Host recovery epoch cannot change WorkOrder, attempt, Host, or Sandbox",
    });
  }
  if (
    successor.mintedBy !== "host-recovery" ||
    successor.parentEpochId !== parent.id ||
    successor.id === parent.id ||
    successor.fencingToken === parent.fencingToken
  ) {
    return yield* DomainInvariantError.make({
      invariant: "fresh-recovery-fence",
      detail: "A Host successor must name its parent and use fresh random epoch and fencing IDs",
    });
  }
});
