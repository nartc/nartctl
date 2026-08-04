import { assert, describe, it } from "@effect/vitest";
import { Effect, Schema } from "effect";

import { Condition, deriveWorkOrderStatus, WorkOrder } from "../src/index.js";

const workOrderInput = {
  id: "22222222-2222-4222-8222-222222222222",
  createdAt: "2026-08-04T12:00:00Z",
  instruction: "Establish the Phase 0 contracts",
  repositorySshUrl: "git@github.com:nartc/nartctl.git",
  baseCommit: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
  templateRevisionId: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
  platformConstraints: ["linux-amd64-firecracker-v1"],
  runtimeOverrides: {},
  recoveryPolicy: "continue-existing",
  requestedPreviewPorts: [4204],
  retentionHours: 168,
  phase: "accepted",
  pinned: false,
};

const blockingConditionInput = {
  id: "dddddddd-dddd-4ddd-8ddd-dddddddddddd",
  kind: "waiting-for-host",
  subjectKind: "work-order",
  subjectId: "22222222-2222-4222-8222-222222222222",
  classification: "blocking",
  reason: "tower is offline",
  evidence: {},
  firstObservedAt: "2026-08-04T12:00:01Z",
  lastObservedAt: "2026-08-04T12:00:01Z",
};

describe("domain ownership", () => {
  it.effect("derives blocked status from unresolved related conditions", () =>
    Effect.gen(function* () {
      const workOrder = yield* Schema.decodeUnknownEffect(WorkOrder)(workOrderInput);
      const condition = yield* Schema.decodeUnknownEffect(Condition)(blockingConditionInput);
      const status = yield* deriveWorkOrderStatus(workOrder.phase, [condition]);
      assert.strictEqual(status, "blocked");
    }),
  );
});
