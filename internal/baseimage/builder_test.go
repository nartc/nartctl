package baseimage

import (
	"archive/tar"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nartc/nartctl/internal/host"
	"github.com/nartc/nartctl/internal/imagebuilder"
	"github.com/nartc/nartctl/internal/release"
)

const (
	baseTestVersion = "v1.2.3"
	baseTestCommit  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

type fakeEngine struct {
	t             *testing.T
	events        []string
	identity      ImageIdentity
	builder       imagebuilder.BuilderIdentity
	runError      error
	containerName string
}

func (engine *fakeEngine) PullExact(_ context.Context, image, architecture string) (ImageIdentity, error) {
	engine.events = append(engine.events, "pull:"+image+":"+architecture)
	return engine.identity, nil
}

func (engine *fakeEngine) CreateSource(_ context.Context, image, architecture, name string) error {
	engine.events = append(engine.events, "create:"+image+":"+architecture)
	engine.containerName = name
	return nil
}

func (engine *fakeEngine) ExportSource(_ context.Context, name, outputPath string) error {
	engine.t.Helper()
	engine.events = append(engine.events, "export")
	if name != engine.containerName {
		engine.t.Fatalf("unexpected source container %q", name)
	}
	writeRootFSTar(engine.t, outputPath)
	return nil
}

func (engine *fakeEngine) RemoveSource(_ context.Context, name string) error {
	engine.events = append(engine.events, "remove")
	if name != engine.containerName {
		engine.t.Fatalf("unexpected removed container %q", name)
	}
	return nil
}

func (engine *fakeEngine) RunBuilder(_ context.Context, run BuilderRun) error {
	engine.t.Helper()
	engine.events = append(engine.events, "run")
	if engine.runError != nil {
		return engine.runError
	}
	request, err := imagebuilder.ReadRequest(filepath.Join(run.InputDirectory, "request.json"))
	if err != nil {
		engine.t.Fatal(err)
	}
	_, err = (imagebuilder.Builder{Tools: fakeImageTools{t: engine.t}}).Build(context.Background(), imagebuilder.Input{
		Request: request, Builder: engine.builder,
		RootFSTarPath:   filepath.Join(run.InputDirectory, "rootfs.tar"),
		GuestBinaryPath: filepath.Join(run.InputDirectory, "nartctl-guest"),
		OutputDirectory: run.OutputDirectory,
	})
	return err
}

type fakeImageTools struct {
	t *testing.T
}

func (tools fakeImageTools) MakeExt4(_ context.Context, rootfsDirectory, diskPath string) error {
	tools.t.Helper()
	if body, err := os.ReadFile(filepath.Join(rootfsDirectory, "etc", "issue")); err != nil {
		tools.t.Fatal(err)
	} else if string(body) != "base fixture\n" {
		tools.t.Fatalf("unexpected exported rootfs %q", body)
	}
	disk, err := os.OpenFile(diskPath, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	if _, err := disk.WriteAt([]byte("checked-ext4"), 0); err != nil {
		disk.Close()
		return err
	}
	return disk.Close()
}

func (tools fakeImageTools) CheckExt4(_ context.Context, diskPath string) error {
	tools.t.Helper()
	file, err := os.Open(diskPath)
	if err != nil {
		return err
	}
	defer file.Close()
	prefix := make([]byte, len("checked-ext4"))
	if _, err := io.ReadFull(file, prefix); err != nil {
		return err
	}
	if string(prefix) != "checked-ext4" {
		return errors.New("fake ext4 check failed")
	}
	return nil
}

func TestServiceBuildsAndReusesValidatedBaseImage(t *testing.T) {
	t.Parallel()

	service, engine, ledger, request := makeServiceFixture(t)
	result, err := service.Build(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if result.Cached || len(result.ID) != 64 || filepath.Base(result.Path) != result.ID {
		t.Fatalf("unexpected first build result: %+v", result)
	}
	if result.Manifest.BaseImageDigest != strings.Split(request.SourceImage, "@")[1] {
		t.Fatalf("unexpected base-image digest %q", result.Manifest.BaseImageDigest)
	}
	if got := strings.Join(engine.events, "\n"); got != strings.Join([]string{
		"pull:" + request.SourceImage + ":amd64",
		"create:" + request.SourceImage + ":amd64",
		"export",
		"remove",
		"run",
	}, "\n") {
		t.Fatalf("unexpected engine sequence:\n%s", got)
	}
	if usage := ledger.Snapshot(); usage != (host.CapacityUsage{}) {
		t.Fatalf("capacity was not released: %+v", usage)
	}

	cached, err := service.Build(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if !cached.Cached || cached.ID != result.ID || cached.Manifest != result.Manifest {
		t.Fatalf("unexpected cached result: %+v", cached)
	}
	if len(engine.events) != 5 {
		t.Fatal("cached build contacted Docker")
	}
}

func TestServiceRejectsDigestMismatchBeforeCreatingContainer(t *testing.T) {
	t.Parallel()

	service, engine, ledger, request := makeServiceFixture(t)
	engine.identity.RepoDigests = []string{"registry.example/nartc/base@sha256:" + strings.Repeat("9", 64)}
	if _, err := service.Build(context.Background(), request); err == nil || !strings.Contains(err.Error(), "does not report requested digest") {
		t.Fatalf("unexpected source identity result: %v", err)
	}
	if len(engine.events) != 1 || !strings.HasPrefix(engine.events[0], "pull:") {
		t.Fatalf("container work began after digest mismatch: %+v", engine.events)
	}
	if usage := ledger.Snapshot(); usage != (host.CapacityUsage{}) {
		t.Fatalf("capacity was not released: %+v", usage)
	}
}

func TestServiceRejectsGuestVersionDifferentFromInstalledRelease(t *testing.T) {
	t.Parallel()

	service, engine, _, request := makeServiceFixture(t)
	request.GuestVersion = "v9.9.9"
	if _, err := service.Build(context.Background(), request); err == nil || !strings.Contains(err.Error(), "does not match installed release") {
		t.Fatalf("unexpected Guest version result: %v", err)
	}
	if len(engine.events) != 0 {
		t.Fatal("Guest version mismatch contacted Docker")
	}
}

func TestServiceCleansPrivateBuildAfterBuilderFailure(t *testing.T) {
	t.Parallel()

	service, engine, ledger, request := makeServiceFixture(t)
	engine.runError = errors.New("fixture builder failure")
	if _, err := service.Build(context.Background(), request); err == nil || !strings.Contains(err.Error(), "fixture builder failure") {
		t.Fatalf("unexpected builder failure: %v", err)
	}
	if usage := ledger.Snapshot(); usage != (host.CapacityUsage{}) {
		t.Fatalf("capacity was not released: %+v", usage)
	}
	baseRoot := filepath.Join(service.DataDirectory, "images", "base")
	entries, err := os.ReadDir(baseRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("partial base image remains: %+v", entries)
	}
}

func TestServiceRejectsTamperedCachedDiskWithoutDocker(t *testing.T) {
	t.Parallel()

	service, engine, _, request := makeServiceFixture(t)
	result, err := service.Build(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	disk, err := os.OpenFile(filepath.Join(result.Path, imagebuilder.DiskFileName), os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := disk.WriteAt([]byte("tampered"), 0); err != nil {
		disk.Close()
		t.Fatal(err)
	}
	if err := disk.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Build(context.Background(), request); err == nil || !strings.Contains(err.Error(), "identity mismatch") {
		t.Fatalf("unexpected cached tamper result: %v", err)
	}
	if len(engine.events) != 5 {
		t.Fatal("tampered cache contacted Docker instead of failing closed")
	}
}

func makeServiceFixture(t *testing.T) (Service, *fakeEngine, *host.CapacityLedger, BuildRequest) {
	t.Helper()
	root := t.TempDir()
	guestPath := filepath.Join(root, "nartctl-guest")
	metadata := release.BinaryMetadata{
		Format: release.BinaryMetadataFormat, Name: "nartctl-guest", Version: baseTestVersion,
		Commit: baseTestCommit, ProtocolVersion: 1, OS: "linux", Arch: "amd64",
	}
	metadataBody, err := json.Marshal(metadata)
	if err != nil {
		t.Fatal(err)
	}
	guestBody := append(append([]byte("fixture-guest\n"+release.BinaryMetadataMarker), metadataBody...), '\n')
	if err := os.WriteFile(guestPath, guestBody, 0o555); err != nil {
		t.Fatal(err)
	}
	capacity := host.CapacityConfig{
		MaxVMs: 3, MaxImageBuilders: 1, MaxAllocatedVCPUs: 6, MaxAllocatedMemoryMiB: 10240,
		MaxAllocatedDiskGiB: 128, MaxPerVMVCPUs: 4, MaxPerVMMemoryMiB: 8192, MaxPerVMDiskGiB: 64,
		DefaultVCPUs: 2, DefaultMemoryMiB: 3072, DefaultDiskGiB: 32,
	}
	ledger, err := host.NewCapacityLedger(capacity)
	if err != nil {
		t.Fatal(err)
	}
	digest := "sha256:" + strings.Repeat("1", 64)
	builderIdentity := imagebuilder.BuilderIdentity{
		Name: "nartctl-image-builder", Version: baseTestVersion, Commit: baseTestCommit, OS: "linux", Arch: "amd64",
	}
	engine := &fakeEngine{
		t: t,
		identity: ImageIdentity{
			ID:          "sha256:" + strings.Repeat("2", 64),
			RepoDigests: []string{"registry.example/nartc/base@" + digest},
			OS:          "linux", Architecture: "amd64", Labels: map[string]string{},
		},
		builder: builderIdentity,
	}
	service := Service{
		DataDirectory: filepath.Join(root, "data"), GuestBinaryPath: guestPath, Engine: engine, Capacity: ledger,
		Builder: BuilderInstallation{ImageID: "sha256:" + strings.Repeat("3", 64), Identity: builderIdentity},
	}
	request := BuildRequest{
		SourceImage: "registry.example/nartc/base@" + digest,
		Platform:    "linux-amd64-firecracker-v1", Architecture: "amd64",
		GuestVersion: baseTestVersion, GuestCommit: baseTestCommit, GuestProtocolVersion: 1,
		DiskSizeBytes: imagebuilder.MinimumDiskSizeBytes,
		Resources:     host.ResourceRequest{VCPUs: 2, MemoryMiB: 2048, DiskGiB: 1},
	}
	return service, engine, ledger, request
}

func writeRootFSTar(t *testing.T, path string) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	writer := tar.NewWriter(file)
	uid, gid := os.Getuid(), os.Getgid()
	for _, entry := range []struct {
		header tar.Header
		body   []byte
	}{
		{header: tar.Header{Name: "etc", Typeflag: tar.TypeDir, Mode: 0o755, Uid: uid, Gid: gid}},
		{header: tar.Header{Name: "etc/issue", Typeflag: tar.TypeReg, Mode: 0o644, Uid: uid, Gid: gid, Size: int64(len("base fixture\n"))}, body: []byte("base fixture\n")},
		{header: tar.Header{Name: "usr/sbin", Typeflag: tar.TypeDir, Mode: 0o755, Uid: uid, Gid: gid}},
		{header: tar.Header{Name: "sbin", Typeflag: tar.TypeSymlink, Linkname: "usr/sbin", Mode: 0o777, Uid: uid, Gid: gid}},
	} {
		if err := writer.WriteHeader(&entry.header); err != nil {
			t.Fatal(err)
		}
		if len(entry.body) > 0 {
			if _, err := writer.Write(entry.body); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}
