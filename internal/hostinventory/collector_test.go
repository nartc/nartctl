package hostinventory

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nartc/nartctl/internal/imagebuilder"
	"github.com/nartc/nartctl/internal/protocol"
	"github.com/nartc/nartctl/internal/runner"
	"github.com/nartc/nartctl/internal/runner/firecracker"
	"github.com/nartc/nartctl/internal/sandboxrecovery"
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
		Platform: "linux-amd64-firecracker-v1", ProtocolVersion: protocol.Version,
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
		*inventory[1].DiskSizeBytes != uint64(len("standalone disk")) || inventory[1].RecoveryState != "missing" ||
		inventory[1].RuntimeState != "absent" {
		t.Fatalf("unexpected disk-only inventory: %+v", inventory[1])
	}
}

func TestCollectorReportsOnlyValidatedRecoveryMetadataAsReady(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	dataDirectory := filepath.Join(root, "data")
	runtimeDirectory := filepath.Join(dataDirectory, "runtime")
	sandboxID := protocol.RandomID("33333333-3333-4333-8333-333333333333")
	sandboxDirectory := filepath.Join(dataDirectory, "sandboxes", string(sandboxID))
	if err := os.MkdirAll(sandboxDirectory, 0o700); err != nil {
		t.Fatal(err)
	}
	diskPath := filepath.Join(sandboxDirectory, imagebuilder.DiskFileName)
	disk, err := os.OpenFile(diskPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := disk.Truncate(1024 * 1024 * 1024); err != nil {
		disk.Close()
		t.Fatal(err)
	}
	if err := disk.Close(); err != nil {
		t.Fatal(err)
	}
	kernelPath := filepath.Join(root, "vmlinux")
	if err := os.WriteFile(kernelPath, []byte("kernel"), 0o400); err != nil {
		t.Fatal(err)
	}
	preparedRevision := protocol.RandomID("20202020-2020-4020-8020-202020202020")
	templateRevision := protocol.RandomID("aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa")
	bootArgs, err := firecracker.DefaultBootArgs(firecracker.GuestBootParameters{
		SandboxID: string(sandboxID), PreparedImageRevision: string(preparedRevision),
		ConfiguredTemplateRevisionID: string(templateRevision), GuestPort: 10789,
	})
	if err != nil {
		t.Fatal(err)
	}
	compatibility := sandboxrecovery.Compatibility{
		SandboxID: sandboxID, Platform: "linux-amd64-firecracker-v1",
		ProtocolVersion: protocol.Version, DiskPath: diskPath,
	}
	if err := sandboxrecovery.Write(
		filepath.Join(sandboxDirectory, sandboxrecovery.FileName),
		sandboxrecovery.Envelope{
			SchemaVersion: sandboxrecovery.SchemaVersion, SandboxID: sandboxID,
			Platform: compatibility.Platform, GuestVersion: "v0.8.0",
			GuestCommit: protocol.GitCommit(strings.Repeat("a", 40)), GuestProtocolVersion: protocol.Version,
			PreparedImageRevision: preparedRevision, ConfiguredTemplateRevisionID: templateRevision,
			Resources: protocol.ResourceRequest{VCPUs: 2, MemoryMiB: 2048, DiskGiB: 1},
			Spec: runner.SandboxSpec{
				ID: string(sandboxID), KernelImagePath: kernelPath, DiskPath: diskPath,
				BootArgs: bootArgs, VCPUCount: 2, MemoryMiB: 2048, GuestCID: 5, GuestPort: 10789,
			},
		},
		compatibility,
	); err != nil {
		t.Fatal(err)
	}
	collector := Collector{
		DataDirectory: dataDirectory, RuntimeDirectory: runtimeDirectory,
		Platform: compatibility.Platform, ProtocolVersion: protocol.Version,
		Runtime: fakeRuntime{observations: map[string]runner.Observation{}},
	}
	inventory, err := collector.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(inventory) != 1 || inventory[0].RecoveryState != "ready" {
		t.Fatalf("validated recovery envelope was not reported ready: %+v", inventory)
	}

	candidate := collector
	candidate.ProtocolVersion = protocol.Version + 1
	inventory, err = candidate.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(inventory) != 1 || inventory[0].RecoveryState != "incompatible" ||
		inventory[0].GuestProtocolVersion == nil || *inventory[0].GuestProtocolVersion != protocol.Version {
		t.Fatalf("incompatible recovery envelope was not quarantined: %+v", inventory)
	}

	if err := os.WriteFile(filepath.Join(sandboxDirectory, sandboxrecovery.FileName), []byte("{\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := collector.Collect(context.Background()); err == nil || !strings.Contains(err.Error(), "recovery envelope") {
		t.Fatalf("corrupt recovery envelope did not fail inventory closed: %v", err)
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
		Platform: "linux-amd64-firecracker-v1", ProtocolVersion: protocol.Version,
		Runtime: fakeRuntime{observations: map[string]runner.Observation{}},
	}

	if _, err := collector.Collect(context.Background()); err == nil {
		t.Fatal("unrecognized local state was accepted")
	}
	if _, err := os.Stat(unrecognized); err != nil {
		t.Fatalf("read-only inventory changed unrecognized state: %v", err)
	}
}
