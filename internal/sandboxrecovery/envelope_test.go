package sandboxrecovery

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/nartc/nartctl/internal/protocol"
	"github.com/nartc/nartctl/internal/runner"
	"github.com/nartc/nartctl/internal/runner/firecracker"
)

func TestEnvelopeRoundTripsAnExactColdBootContract(t *testing.T) {
	t.Parallel()

	envelopePath, envelope, compatibility := makeEnvelopeFixture(t)
	if err := Write(envelopePath, envelope, compatibility); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(envelopePath, compatibility)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(loaded, envelope) {
		t.Fatalf("recovery envelope changed during round trip: %+v", loaded)
	}
	info, err := os.Lstat(envelopePath)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		t.Fatalf("unexpected recovery envelope mode: %s", info.Mode())
	}
}

func TestEnvelopeFailsClosedOnCorruptionAndIncompatibility(t *testing.T) {
	t.Parallel()

	envelopePath, envelope, compatibility := makeEnvelopeFixture(t)
	if err := Write(envelopePath, envelope, compatibility); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(envelopePath, []byte("{\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(envelopePath, compatibility); err == nil || !strings.Contains(err.Error(), "decode") {
		t.Fatalf("corrupt recovery envelope was not rejected: %v", err)
	}

	if err := Write(envelopePath, envelope, compatibility); err != nil {
		t.Fatal(err)
	}
	incompatible := compatibility
	incompatible.ProtocolVersion++
	if _, err := Load(envelopePath, incompatible); err == nil || !strings.Contains(err.Error(), "Host requires") {
		t.Fatalf("incompatible recovery envelope was not rejected: %v", err)
	}
}

func makeEnvelopeFixture(t *testing.T) (string, Envelope, Compatibility) {
	t.Helper()
	directory := filepath.Join(t.TempDir(), "sandboxes", "33333333-3333-4333-8333-333333333333")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	diskPath := filepath.Join(directory, "disk.raw")
	disk, err := os.OpenFile(diskPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := disk.Truncate(int64(bytesPerGiB)); err != nil {
		disk.Close()
		t.Fatal(err)
	}
	if err := disk.Close(); err != nil {
		t.Fatal(err)
	}
	kernelPath := filepath.Join(t.TempDir(), "vmlinux")
	if err := os.WriteFile(kernelPath, []byte("kernel"), 0o400); err != nil {
		t.Fatal(err)
	}
	sandboxID := protocol.RandomID("33333333-3333-4333-8333-333333333333")
	preparedRevision := protocol.RandomID("20202020-2020-4020-8020-202020202020")
	templateRevision := protocol.RandomID("aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa")
	bootArgs, err := firecracker.DefaultBootArgs(firecracker.GuestBootParameters{
		SandboxID: string(sandboxID), PreparedImageRevision: string(preparedRevision),
		ConfiguredTemplateRevisionID: string(templateRevision), GuestPort: 10789,
	})
	if err != nil {
		t.Fatal(err)
	}
	envelope := Envelope{
		SchemaVersion: SchemaVersion, SandboxID: sandboxID,
		Platform: "linux-amd64-firecracker-v1", GuestVersion: "v0.8.0",
		GuestCommit: protocol.GitCommit(strings.Repeat("a", 40)), GuestProtocolVersion: protocol.Version,
		PreparedImageRevision: preparedRevision, ConfiguredTemplateRevisionID: templateRevision,
		Resources: protocol.ResourceRequest{VCPUs: 2, MemoryMiB: 2048, DiskGiB: 1},
		Spec: runner.SandboxSpec{
			ID: string(sandboxID), KernelImagePath: kernelPath, DiskPath: diskPath,
			BootArgs: bootArgs, VCPUCount: 2, MemoryMiB: 2048, GuestCID: 5, GuestPort: 10789,
		},
	}
	compatibility := Compatibility{
		SandboxID: sandboxID, Platform: envelope.Platform,
		ProtocolVersion: protocol.Version, DiskPath: diskPath,
	}
	return filepath.Join(directory, FileName), envelope, compatibility
}
