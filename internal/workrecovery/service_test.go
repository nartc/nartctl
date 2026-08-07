package workrecovery

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/nartc/nartctl/internal/protocol"
	"github.com/nartc/nartctl/internal/runner"
	"github.com/nartc/nartctl/internal/sandboxrecovery"
)

const (
	testHostID    = protocol.RandomID("11111111-1111-4111-8111-111111111111")
	testSandboxID = protocol.RandomID("33333333-3333-4333-8333-333333333333")
	testBootID    = protocol.RandomID("88888888-8888-4888-8888-888888888888")
)

type memoryAcceptanceStore struct {
	states []AcceptedState
	saves  int
}

func (store *memoryAcceptanceStore) List() ([]AcceptedState, error) {
	return append([]AcceptedState(nil), store.states...), nil
}

func (store *memoryAcceptanceStore) Save(state AcceptedState) error {
	store.saves++
	for index := range store.states {
		if store.states[index].Sandbox.ID == state.Sandbox.ID {
			store.states[index] = state
			return nil
		}
	}
	store.states = append(store.states, state)
	return nil
}

type fixedEnvelopeResolver struct{ envelope sandboxrecovery.Envelope }

func (resolver fixedEnvelopeResolver) Resolve(protocol.RandomID) (sandboxrecovery.Envelope, error) {
	return resolver.envelope, nil
}

type fakeRuntime struct {
	state     runner.RuntimeState
	coldBoots int
}

func (*fakeRuntime) Create(context.Context, runner.SandboxSpec) (runner.Observation, error) {
	return runner.Observation{}, errors.New("unexpected create")
}

func (runtime *fakeRuntime) Observe(_ context.Context, sandboxID string) (runner.Observation, error) {
	return runner.Observation{SandboxID: sandboxID, State: runtime.state, Reason: "fixture"}, nil
}

func (runtime *fakeRuntime) ColdBoot(_ context.Context, spec runner.SandboxSpec) (runner.Observation, error) {
	runtime.coldBoots++
	runtime.state = runner.RuntimeRunning
	return runner.Observation{SandboxID: spec.ID, State: runner.RuntimeRunning, Reason: "cold-booted"}, nil
}

func (*fakeRuntime) Destroy(context.Context, string) error { return errors.New("unexpected destroy") }

func TestServiceMintsFenceBeforeColdBootAndReplaysTheSuccessor(t *testing.T) {
	t.Parallel()

	initial := acceptedFixture()
	store := &memoryAcceptanceStore{states: []AcceptedState{initial}}
	runtime := &fakeRuntime{state: runner.RuntimeStopped}
	ids := []protocol.RandomID{
		"aaaaaaaa-1111-4111-8111-111111111111",
		"bbbbbbbb-2222-4222-8222-222222222222",
	}
	service := Service{
		HostID: testHostID, BootID: testBootID, Store: store,
		Envelopes: fixedEnvelopeResolver{envelope: sandboxrecovery.Envelope{
			ConfiguredTemplateRevisionID: initial.Sandbox.TemplateRevisionID,
			Spec:                         runner.SandboxSpec{ID: string(testSandboxID)},
		}},
		Runtime: runtime,
		NewRandomID: func() (protocol.RandomID, error) {
			id := ids[0]
			ids = ids[1:]
			return id, nil
		},
		Now: func() time.Time { return time.Date(2026, 8, 7, 17, 0, 0, 0, time.UTC) },
	}

	inventory, err := service.Reconcile(context.Background(), protocol.DesiredState{Mode: "inventory"})
	if err != nil {
		t.Fatal(err)
	}
	if runtime.coldBoots != 0 || len(inventory.AcceptedWorkOrderIDs) != 1 {
		t.Fatalf("inventory mutated accepted work: %+v", inventory)
	}

	desired := desiredFixture(initial)
	observed, err := service.Reconcile(context.Background(), desired)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.coldBoots != 1 || store.saves != 2 {
		t.Fatalf("cold boot = %d, durable saves = %d", runtime.coldBoots, store.saves)
	}
	if len(observed.ExecutionEpochs) != 2 || len(observed.PlacementAttempts) != 1 || len(observed.Sandboxes) != 1 {
		t.Fatalf("unexpected recovery observation: %+v", observed)
	}
	parent := observed.ExecutionEpochs[0]
	successor := observed.ExecutionEpochs[1]
	if parent.State != "interrupted" || parent.EndedAt == nil || successor.MintedBy != "host-recovery" ||
		successor.ParentEpochID == nil || *successor.ParentEpochID != parent.ID || successor.State != "running" ||
		successor.FencingToken == parent.FencingToken || successor.HostBootID != testBootID {
		t.Fatalf("invalid fenced successor: parent=%+v successor=%+v", parent, successor)
	}
	if observed.Sandboxes[0].CurrentEpochID == nil || *observed.Sandboxes[0].CurrentEpochID != successor.ID ||
		observed.Sandboxes[0].ObservedLifecycle != "waiting-for-guest-agent" {
		t.Fatalf("unexpected recovered Sandbox: %+v", observed.Sandboxes[0])
	}
	if err := protocol.ValidateExecutionOwnership(
		observed.AcceptedWorkOrderIDs,
		observed.Sandboxes,
		observed.AgentRuns,
		observed.PlacementAttempts,
		observed.ExecutionEpochs,
	); err != nil {
		t.Fatalf("recovery observation ownership is invalid: %v", err)
	}

	replayed, err := service.Reconcile(context.Background(), desired)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.coldBoots != 1 || !reflect.DeepEqual(replayed, observed) {
		t.Fatalf("successor replay changed state: %+v", replayed)
	}
}

func TestServiceDoesNotTreatControllerDesireAsHostAcceptance(t *testing.T) {
	t.Parallel()

	initial := acceptedFixture()
	runtime := &fakeRuntime{state: runner.RuntimeStopped}
	service := Service{
		HostID: testHostID, BootID: testBootID, Store: &memoryAcceptanceStore{},
		Envelopes: fixedEnvelopeResolver{}, Runtime: runtime,
	}
	observed, err := service.Reconcile(context.Background(), desiredFixture(initial))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.coldBoots != 0 || len(observed.AcceptedWorkOrderIDs) != 0 {
		t.Fatalf("unaccepted Controller desire authorized Host mutation: %+v", observed)
	}
}

func TestServiceDoesNotRecoverATerminalExecutionEpoch(t *testing.T) {
	t.Parallel()

	terminal := acceptedFixture()
	endedAt := protocol.Timestamp("2026-08-07T16:10:00Z")
	terminal.Attempt.State = "failed"
	terminal.Attempt.EndedAt = &endedAt
	terminal.Sandbox.ObservedLifecycle = "failed"
	terminal.Epochs[0].State = "failed"
	terminal.Epochs[0].EndedAt = &endedAt
	store := &memoryAcceptanceStore{states: []AcceptedState{terminal}}
	runtime := &fakeRuntime{state: runner.RuntimeStopped}
	service := Service{
		HostID: testHostID, BootID: testBootID, Store: store,
		Envelopes: fixedEnvelopeResolver{}, Runtime: runtime,
	}

	observed, err := service.Reconcile(context.Background(), desiredFixture(terminal))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.coldBoots != 0 || store.saves != 0 || !reflect.DeepEqual(observed.ExecutionEpochs, terminal.Epochs) {
		t.Fatalf("terminal ownership was mutated: %+v", observed)
	}
}

func acceptedFixture() AcceptedState {
	workOrderID := protocol.RandomID("44444444-4444-4444-8444-444444444444")
	runID := protocol.RandomID("66666666-6666-4666-8666-666666666666")
	attemptID := protocol.RandomID("77777777-7777-4777-8777-777777777777")
	epochID := protocol.RandomID("99999999-9999-4999-8999-999999999999")
	templateID := protocol.RandomID("55555555-5555-4555-8555-555555555555")
	createdAt := protocol.Timestamp("2026-08-07T16:00:00Z")
	return AcceptedState{
		SchemaVersion: AcceptanceSchemaVersion,
		WorkOrder: protocol.WorkOrder{
			ID: workOrderID, CreatedAt: createdAt, Instruction: "fixture",
			RepositorySSHURL:    "git@github.com:nartc/nartctl.git",
			BaseCommit:          "0123456789abcdef0123456789abcdef01234567",
			TemplateRevisionID:  templateID,
			PlatformConstraints: []string{"linux-amd64-firecracker-v1"},
			RuntimeOverrides:    map[string]string{}, RecoveryPolicy: "continue-existing",
			RequestedPreviewPorts: []uint64{}, RetentionHours: 24, Phase: "accepted",
		},
		AgentRun: protocol.AgentRun{ID: runID, WorkOrderID: workOrderID, AttemptIDs: []protocol.RandomID{attemptID}},
		Attempt: protocol.PlacementAttempt{
			ID: attemptID, AgentRunID: runID, HostID: testHostID, SandboxID: testSandboxID,
			StartedAt: createdAt, State: "running", EpochIDs: []protocol.RandomID{epochID},
		},
		Sandbox: protocol.Sandbox{
			ID: testSandboxID, WorkOrderID: workOrderID, HostID: testHostID,
			TemplateRevisionID: templateID, DesiredState: "running", DesiredRevision: 1,
			ObservedLifecycle: "ready", CurrentAttemptID: &attemptID, CurrentEpochID: &epochID,
		},
		Epochs: []protocol.ExecutionEpoch{{
			ID: epochID, AttemptID: attemptID, MintedBy: "controller",
			FencingToken: "12121212-1212-4212-8212-121212121212", HostBootID: "13131313-1313-4313-8313-131313131313",
			StartedAt: createdAt, State: "running",
		}},
	}
}

func desiredFixture(state AcceptedState) protocol.DesiredState {
	return protocol.DesiredState{
		Mode: "reconcile", AcceptedWorkOrders: []protocol.WorkOrder{state.WorkOrder},
		Sandboxes: []protocol.Sandbox{state.Sandbox}, AgentRuns: []protocol.AgentRun{state.AgentRun},
		PlacementAttempts: []protocol.PlacementAttempt{state.Attempt}, ExecutionEpochs: append([]protocol.ExecutionEpoch(nil), state.Epochs...),
	}
}

func TestFileAcceptanceStoreRoundTripsPrivateValidatedState(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "sandboxes", string(testSandboxID)), 0o700); err != nil {
		t.Fatal(err)
	}
	store := FileAcceptanceStore{DataDirectory: root, HostID: testHostID}
	want := acceptedFixture()
	if err := store.Save(want); err != nil {
		t.Fatal(err)
	}
	got, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !reflect.DeepEqual(got[0], want) {
		t.Fatalf("accepted state round trip = %+v", got)
	}
	info, err := os.Lstat(filepath.Join(root, "sandboxes", string(testSandboxID), AcceptanceFileName))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 || !info.Mode().IsRegular() {
		t.Fatalf("accepted state mode = %v", info.Mode())
	}
}
