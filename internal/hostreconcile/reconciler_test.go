package hostreconcile

import (
	"context"
	"testing"

	"github.com/nartc/nartctl/internal/protocol"
	"github.com/nartc/nartctl/internal/workrecovery"
)

type fakeBaseImages struct{}

func (fakeBaseImages) Reconcile(_ context.Context, desired protocol.DesiredState) (protocol.ObservedSnapshot, error) {
	if len(desired.SandboxExercises) != 0 || len(desired.AcceptedWorkOrders) != 0 ||
		len(desired.Sandboxes) != 0 || len(desired.AgentRuns) != 0 ||
		len(desired.PlacementAttempts) != 0 || len(desired.ExecutionEpochs) != 0 || len(desired.WorkOrderLaunches) != 0 {
		panic("non-base-image desired state reached the base-image reconciler")
	}
	return protocol.ObservedSnapshot{
		Tag: "ObservedSnapshot", ProtocolVersion: protocol.Version,
		HostID: "11111111-1111-4111-8111-111111111111", BootID: "88888888-8888-4888-8888-888888888888",
		RestartEvidence:      protocol.HostRestartEvidence{Classification: "unknown"},
		AcceptedWorkOrderIDs: []protocol.RandomID{}, Sandboxes: []protocol.Sandbox{},
		AgentRuns: []protocol.AgentRun{}, PlacementAttempts: []protocol.PlacementAttempt{},
		ExecutionEpochs: []protocol.ExecutionEpoch{}, SandboxInventory: []protocol.ObservedSandboxInventory{},
		BaseImages: []protocol.ObservedBaseImage{}, SandboxExercises: []protocol.ObservedSandboxExercise{},
		WorkOrderExecutions: []protocol.ObservedWorkOrderExecution{},
	}, nil
}

type fakeExercises struct{ calls int }

func (exercises *fakeExercises) Exercise(_ context.Context, intent protocol.SandboxExerciseIntent) (protocol.ObservedSandboxExercise, error) {
	exercises.calls++
	return protocol.ObservedSandboxExercise{ExerciseID: intent.ExerciseID, Status: "failed", Detail: "fixture terminal failure"}, nil
}

type fakeInventory struct{ calls int }

func (inventory *fakeInventory) Collect(context.Context) ([]protocol.ObservedSandboxInventory, error) {
	inventory.calls++
	return []protocol.ObservedSandboxInventory{{
		SandboxID: "33333333-3333-4333-8333-333333333333", DiskState: "missing",
		RecoveryState: "missing", RuntimeState: "absent", RuntimeReason: "runtime-state-absent",
	}}, nil
}

type fakeWorkRecovery struct{ calls int }

type fakeWorkExecutions struct{ calls int }

func (executions *fakeWorkExecutions) Reconcile(_ context.Context, _ protocol.DesiredState) ([]protocol.ObservedWorkOrderExecution, error) {
	executions.calls++
	return []protocol.ObservedWorkOrderExecution{}, nil
}

func (recovery *fakeWorkRecovery) Reconcile(_ context.Context, desired protocol.DesiredState) (workrecovery.Observation, error) {
	recovery.calls++
	if desired.Mode == "inventory" {
		return workrecovery.Observation{
			AcceptedWorkOrderIDs: []protocol.RandomID{}, Sandboxes: []protocol.Sandbox{},
			AgentRuns: []protocol.AgentRun{}, PlacementAttempts: []protocol.PlacementAttempt{},
			ExecutionEpochs: []protocol.ExecutionEpoch{},
		}, nil
	}
	return workrecovery.Observation{
		AcceptedWorkOrderIDs: []protocol.RandomID{desired.AcceptedWorkOrders[0].ID},
		Sandboxes:            desired.Sandboxes, AgentRuns: desired.AgentRuns,
		PlacementAttempts: desired.PlacementAttempts, ExecutionEpochs: desired.ExecutionEpochs,
	}, nil
}

func TestReconcilerComposesSandboxExercisesIntoOneSnapshot(t *testing.T) {
	t.Parallel()

	exercises := &fakeExercises{}
	inventory := &fakeInventory{}
	recovery := &fakeWorkRecovery{}
	executions := &fakeWorkExecutions{}
	desired := protocol.DesiredState{
		Mode: "reconcile",
		AcceptedWorkOrders: []protocol.WorkOrder{{
			ID: "44444444-4444-4444-8444-444444444444",
		}},
		Sandboxes:         []protocol.Sandbox{{ID: "33333333-3333-4333-8333-333333333333"}},
		AgentRuns:         []protocol.AgentRun{{ID: "66666666-6666-4666-8666-666666666666"}},
		PlacementAttempts: []protocol.PlacementAttempt{{ID: "77777777-7777-4777-8777-777777777777"}},
		ExecutionEpochs:   []protocol.ExecutionEpoch{{ID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"}},
		SandboxExercises:  []protocol.SandboxExerciseIntent{{ExerciseID: "33333333-3333-4333-8333-333333333333"}},
	}
	snapshot, err := (Reconciler{
		BaseImages: fakeBaseImages{}, SandboxExercises: exercises, SandboxInventory: inventory,
		WorkRecovery: recovery, WorkExecutions: executions,
	}).Reconcile(context.Background(), desired)
	if err != nil {
		t.Fatal(err)
	}
	if exercises.calls != 1 || len(snapshot.SandboxExercises) != 1 || snapshot.SandboxExercises[0].ExerciseID != desired.SandboxExercises[0].ExerciseID {
		t.Fatalf("unexpected composed snapshot: %+v", snapshot)
	}
	if inventory.calls != 1 || len(snapshot.SandboxInventory) != 1 {
		t.Fatalf("unexpected Sandbox inventory: %+v", snapshot.SandboxInventory)
	}
	if recovery.calls != 1 || len(snapshot.AcceptedWorkOrderIDs) != 1 {
		t.Fatalf("unexpected WorkOrder recovery composition: %+v", snapshot)
	}
}

func TestReconcilerInventoryModeCollectsEvidenceWithoutStartingAnExercise(t *testing.T) {
	t.Parallel()

	exercises := &fakeExercises{}
	inventory := &fakeInventory{}
	recovery := &fakeWorkRecovery{}
	executions := &fakeWorkExecutions{}
	desired := protocol.DesiredState{
		Mode:             "inventory",
		SandboxExercises: []protocol.SandboxExerciseIntent{},
	}
	snapshot, err := (Reconciler{
		BaseImages: fakeBaseImages{}, SandboxExercises: exercises, SandboxInventory: inventory,
		WorkRecovery: recovery, WorkExecutions: executions,
	}).Reconcile(context.Background(), desired)
	if err != nil {
		t.Fatal(err)
	}
	if exercises.calls != 0 {
		t.Fatalf("inventory mode started %d Sandbox exercises", exercises.calls)
	}
	if inventory.calls != 1 || len(snapshot.SandboxInventory) != 1 {
		t.Fatalf("inventory mode did not return Host evidence: %+v", snapshot)
	}
	if recovery.calls != 1 {
		t.Fatalf("inventory mode did not inspect accepted WorkOrders")
	}
}
