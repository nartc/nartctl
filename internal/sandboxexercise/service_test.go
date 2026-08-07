package sandboxexercise

import (
	"context"
	"encoding/base64"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/nartc/nartctl/internal/guest"
	"github.com/nartc/nartctl/internal/host"
	"github.com/nartc/nartctl/internal/protocol"
	"github.com/nartc/nartctl/internal/runner"
	"github.com/nartc/nartctl/internal/sandboxrecovery"
)

type fakeImageResolver struct {
	path  string
	calls int
}

func (resolver *fakeImageResolver) Resolve(context.Context, protocol.SandboxExerciseIntent, InstalledIdentity) (string, error) {
	resolver.calls++
	return resolver.path, nil
}

type fakeMachine struct {
	boots                   []bool
	commands                []guest.Command
	destroys                int
	diskContents            []byte
	recoveryEnvelopePresent bool
}

func (machine *fakeMachine) BootAndRun(
	_ context.Context,
	spec runner.SandboxSpec,
	cold bool,
	_ BootExpectation,
	command guest.Command,
) (BootEvidence, error) {
	machine.boots = append(machine.boots, cold)
	machine.commands = append(machine.commands, command)
	if !cold {
		info, err := os.Stat(filepath.Join(filepath.Dir(spec.DiskPath), sandboxrecovery.FileName))
		if err != nil {
			return BootEvidence{}, err
		}
		machine.recoveryEnvelopePresent = info.Mode().IsRegular() && info.Mode().Perm() == 0o600
	}
	if cold {
		contents, err := os.ReadFile(spec.DiskPath)
		if err != nil {
			return BootEvidence{}, err
		}
		if !reflect.DeepEqual(contents, machine.diskContents) {
			return BootEvidence{}, os.ErrInvalid
		}
	} else {
		machine.diskContents = []byte("standalone disk changed by first boot")
		if len(command.Argv) == 3 && strings.Contains(command.Argv[2], "/usr/bin/sync -f "+proofPath) {
			if err := os.WriteFile(spec.DiskPath, machine.diskContents, 0o600); err != nil {
				return BootEvidence{}, err
			}
		}
	}
	bootID := protocol.RandomID("88888888-8888-4888-8888-888888888888")
	if cold {
		bootID = "77777777-7777-4777-8777-777777777777"
	}
	return BootEvidence{
		GuestBootID: bootID,
		Command: protocol.SandboxCommandObservation{
			Output: []protocol.SandboxCommandOutput{{
				Sequence: 1, Stream: "stdout",
				DataBase64: base64.StdEncoding.EncodeToString([]byte(proofContents)),
			}},
			ExitCode: 0,
		},
	}, nil
}

type sparseDiskBackend struct{}

func (sparseDiskBackend) Clone(_ context.Context, sourcePath, destinationPath string) error {
	contents, err := os.ReadFile(sourcePath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(destinationPath), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(destinationPath, contents, 0o600); err != nil {
		return err
	}
	return os.Truncate(destinationPath, 1024*1024*1024)
}

func (machine *fakeMachine) Destroy(context.Context, string) error {
	machine.destroys++
	return nil
}

func TestServiceRunsAndPersistsStandaloneColdBootProof(t *testing.T) {
	t.Parallel()

	service, images, machine, ledger, intent := makeServiceFixture(t)
	result, err := service.Exercise(context.Background(), intent)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "succeeded" || result.FirstGuestBootID == nil || result.ColdGuestBootID == nil {
		t.Fatalf("unexpected exercise result: %+v", result)
	}
	if !reflect.DeepEqual(machine.boots, []bool{false, true}) {
		t.Fatalf("unexpected boot sequence: %+v", machine.boots)
	}
	if !machine.recoveryEnvelopePresent {
		t.Fatal("durable recovery envelope was not published before first boot")
	}
	if len(machine.commands) != 2 || len(machine.commands[0].Argv) != 3 ||
		!strings.Contains(machine.commands[0].Argv[2], "/usr/bin/sync -f "+proofPath) {
		t.Fatalf("first-boot proof does not include its durability barrier: %+v", machine.commands)
	}
	if machine.destroys != 4 {
		t.Fatalf("unexpected destroy count %d", machine.destroys)
	}
	if usage := ledger.Snapshot(); usage != (host.CapacityUsage{}) {
		t.Fatalf("capacity was not released: %+v", usage)
	}
	if _, err := os.Stat(filepath.Join(service.DataDirectory, "sandboxes", string(intent.ExerciseID))); !os.IsNotExist(err) {
		t.Fatalf("Sandbox disk was not destroyed: %v", err)
	}

	replayed, err := service.Exercise(context.Background(), intent)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(replayed, result) || images.calls != 1 || len(machine.boots) != 2 {
		t.Fatalf("persisted result was not replayed exactly: %+v", replayed)
	}

	changed := intent
	changed.Resources.MemoryMiB++
	if _, err := service.Exercise(context.Background(), changed); err == nil || !strings.Contains(err.Error(), "different immutable content") {
		t.Fatalf("unexpected changed replay result: %v", err)
	}
}

func TestInstalledBaseImageResolverRejectsDiskSizeOverflow(t *testing.T) {
	t.Parallel()

	resolver := InstalledBaseImageResolver{DataDirectory: t.TempDir()}
	intent := protocol.SandboxExerciseIntent{
		BaseImageID: strings.Repeat("c", 64),
		Resources: protocol.ResourceRequest{
			DiskGiB: uint64(math.MaxInt64)/(1024*1024*1024) + 1,
		},
	}
	_, err := resolver.Resolve(context.Background(), intent, InstalledIdentity{})
	if err == nil || !strings.Contains(err.Error(), "exceeds the supported range") {
		t.Fatalf("unexpected resolver result: %v", err)
	}
}

func makeServiceFixture(t *testing.T) (Service, *fakeImageResolver, *fakeMachine, *host.CapacityLedger, protocol.SandboxExerciseIntent) {
	t.Helper()
	root := t.TempDir()
	sourcePath := filepath.Join(root, "base.raw")
	if err := os.WriteFile(sourcePath, []byte("standalone source disk"), 0o600); err != nil {
		t.Fatal(err)
	}
	kernelPath := filepath.Join(root, "vmlinux")
	if err := os.WriteFile(kernelPath, []byte("kernel"), 0o400); err != nil {
		t.Fatal(err)
	}
	ledger, err := host.NewCapacityLedger(host.CapacityConfig{
		MaxVMs: 3, MaxImageBuilders: 1, MaxAllocatedVCPUs: 6, MaxAllocatedMemoryMiB: 10240,
		MaxAllocatedDiskGiB: 128, MaxPerVMVCPUs: 4, MaxPerVMMemoryMiB: 8192,
		MaxPerVMDiskGiB: 64, DefaultVCPUs: 2, DefaultMemoryMiB: 3072, DefaultDiskGiB: 32,
	})
	if err != nil {
		t.Fatal(err)
	}
	images := &fakeImageResolver{path: sourcePath}
	machine := &fakeMachine{}
	service := Service{
		DataDirectory: root, KernelImagePath: kernelPath,
		Installed: InstalledIdentity{Version: "v0.5.1", Commit: strings.Repeat("a", 40), ProtocolVersion: protocol.Version},
		Capacity:  ledger, Images: images, Disks: sparseDiskBackend{}, Machine: machine,
	}
	digest := protocol.Sha256Digest("sha256:" + strings.Repeat("b", 64))
	intent := protocol.SandboxExerciseIntent{
		ExerciseID:  "33333333-3333-4333-8333-333333333333",
		BaseImageID: strings.Repeat("c", 64), DiskDigest: digest,
		Platform:                     "linux-amd64-firecracker-v1",
		PreparedImageRevision:        "20202020-2020-4020-8020-202020202020",
		ConfiguredTemplateRevisionID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
		GuestVersion:                 "v0.5.1",
		Resources:                    protocol.ResourceRequest{VCPUs: 2, MemoryMiB: 2048, DiskGiB: 1},
	}
	return service, images, machine, ledger, intent
}
