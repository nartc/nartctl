package hostinventory

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/nartc/nartctl/internal/imagebuilder"
	"github.com/nartc/nartctl/internal/runner"
)

type fakeRuntime struct {
	observations map[string]runner.Observation
}

func (runtime fakeRuntime) Observe(_ context.Context, sandboxID string) (runner.Observation, error) {
	if observation, present := runtime.observations[sandboxID]; present {
		return observation, nil
	}
	return runner.Observation{
		SandboxID: sandboxID,
		State:     runner.RuntimeAbsent,
		Reason:    "runtime-state-absent",
	}, nil
}

func TestCollectorReportsTheSortedUnionOfDisksAndPIDSafeRuntimeState(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	dataDirectory := filepath.Join(root, "data")
	runtimeDirectory := filepath.Join(dataDirectory, "runtime")
	diskOnlyID := "33333333-3333-4333-8333-333333333333"
	runtimeOnlyID := "22222222-2222-4222-8222-222222222222"
	diskPath := filepath.Join(dataDirectory, "sandboxes", diskOnlyID, imagebuilder.DiskFileName)
	if err := os.MkdirAll(filepath.Dir(diskPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(diskPath, []byte("standalone disk"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(runtimeDirectory, "sandboxes", runtimeOnlyID), 0o700); err != nil {
		t.Fatal(err)
	}
	process := runner.ProcessIdentity{
		PID: 101, StartTimeTicks: 202, ExecutablePath: "/usr/local/bin/firecracker",
	}
	collector := Collector{
		DataDirectory: dataDirectory, RuntimeDirectory: runtimeDirectory,
		Runtime: fakeRuntime{observations: map[string]runner.Observation{
			runtimeOnlyID: {
				SandboxID: runtimeOnlyID, State: runner.RuntimeStopped,
				Process: &process, Reason: "process-identity-mismatch",
			},
		}},
	}

	inventory, err := collector.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(inventory) != 2 || string(inventory[0].SandboxID) != runtimeOnlyID || string(inventory[1].SandboxID) != diskOnlyID {
		t.Fatalf("unexpected ordered inventory: %+v", inventory)
	}
	if inventory[0].DiskState != "missing" || inventory[0].RuntimeState != "stopped" ||
		inventory[0].Process == nil || inventory[0].Process.PID != 101 {
		t.Fatalf("unexpected runtime-only inventory: %+v", inventory[0])
	}
	if inventory[1].DiskState != "present" || inventory[1].DiskSizeBytes == nil ||
		*inventory[1].DiskSizeBytes != uint64(len("standalone disk")) || inventory[1].RuntimeState != "absent" {
		t.Fatalf("unexpected disk-only inventory: %+v", inventory[1])
	}
}

func TestCollectorRejectsUnrecognizedLocalEntriesWithoutDeletingThem(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	dataDirectory := filepath.Join(root, "data")
	runtimeDirectory := filepath.Join(dataDirectory, "runtime")
	unrecognized := filepath.Join(dataDirectory, "sandboxes", "not-a-sandbox")
	if err := os.MkdirAll(unrecognized, 0o700); err != nil {
		t.Fatal(err)
	}
	collector := Collector{
		DataDirectory: dataDirectory, RuntimeDirectory: runtimeDirectory,
		Runtime: fakeRuntime{observations: map[string]runner.Observation{}},
	}

	if _, err := collector.Collect(context.Background()); err == nil {
		t.Fatal("unrecognized local state was accepted")
	}
	if _, err := os.Stat(unrecognized); err != nil {
		t.Fatalf("read-only inventory changed unrecognized state: %v", err)
	}
}
