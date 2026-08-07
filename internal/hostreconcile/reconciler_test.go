package hostreconcile

import (
	"context"
	"testing"

	"github.com/nartc/nartctl/internal/protocol"
)

type fakeBaseImages struct{}

func (fakeBaseImages) Reconcile(_ context.Context, desired protocol.DesiredState) (protocol.ObservedSnapshot, error) {
	if len(desired.SandboxExercises) != 0 {
		panic("Sandbox exercises reached the base-image reconciler")
	}
	return protocol.ObservedSnapshot{
		Tag: "ObservedSnapshot", ProtocolVersion: protocol.Version,
		HostID: "11111111-1111-4111-8111-111111111111", BootID: "88888888-8888-4888-8888-888888888888",
		RestartEvidence:      protocol.HostRestartEvidence{Classification: "unknown"},
		AcceptedWorkOrderIDs: []protocol.RandomID{}, Sandboxes: []protocol.Sandbox{},
		ExecutionEpochs: []protocol.ExecutionEpoch{}, SandboxInventory: []protocol.ObservedSandboxInventory{},
		BaseImages: []protocol.ObservedBaseImage{}, SandboxExercises: []protocol.ObservedSandboxExercise{},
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

func TestReconcilerComposesSandboxExercisesIntoOneSnapshot(t *testing.T) {
	t.Parallel()

	exercises := &fakeExercises{}
	inventory := &fakeInventory{}
	desired := protocol.DesiredState{
		Mode:             "reconcile",
		SandboxExercises: []protocol.SandboxExerciseIntent{{ExerciseID: "33333333-3333-4333-8333-333333333333"}},
	}
	snapshot, err := (Reconciler{
		BaseImages: fakeBaseImages{}, SandboxExercises: exercises, SandboxInventory: inventory,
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
}

func TestReconcilerInventoryModeCollectsEvidenceWithoutStartingAnExercise(t *testing.T) {
	t.Parallel()

	exercises := &fakeExercises{}
	inventory := &fakeInventory{}
	desired := protocol.DesiredState{
		Mode:             "inventory",
		SandboxExercises: []protocol.SandboxExerciseIntent{},
	}
	snapshot, err := (Reconciler{
		BaseImages: fakeBaseImages{}, SandboxExercises: exercises, SandboxInventory: inventory,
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
}
