package hostinstall

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nartc/nartctl/internal/baseimage"
	"github.com/nartc/nartctl/internal/host"
	"github.com/nartc/nartctl/internal/imagebuilder"
	"github.com/nartc/nartctl/internal/protocol"
	"github.com/nartc/nartctl/internal/release"
)

const (
	testTag     = "v1.2.3"
	testCommit  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	previousTag = "v1.2.2"
	testConfig  = `schemaVersion: 1
name: tower
runner: firecracker
platform: linux-amd64-firecracker-v1
identity:
  hostId: bcb79378-96ae-4ad0-a7b7-2801e234b6c4
  tailscaleNodeId: ntj8rNnjLK11CNTRL
controller:
  sessionUrl: ws://m5.tail51915a.ts.net:7443/v1/host-session
  tailscaleNodeId: nibEFqbuvF11CNTRL
capacity:
  maxVMs: 3
  maxImageBuilders: 1
  maxAllocatedVCPUs: 6
  maxAllocatedMemoryMiB: 10240
  maxAllocatedDiskGiB: 128
  maxPerVMVCPUs: 4
  maxPerVMMemoryMiB: 8192
  maxPerVMDiskGiB: 64
  defaultVCPUs: 2
  defaultMemoryMiB: 3072
  defaultDiskGiB: 32
storage:
  dataDir: /var/lib/nartctl
  lowFreeBytes: 42949672960
  criticalFreeBytes: 21474836480
firecracker:
  binaryPath: /usr/local/bin/firecracker
  jailerPath: /usr/local/bin/jailer
  kvmPath: /dev/kvm
  expectedVersion: 1.15.1
onePassword:
  enabled: true
gitSsh:
  mode: agent
  agentSocket: /home/nartctower/.1password/agent.sock
  publicKeyFingerprint: SHA256:ObbPAfnyeZVtpl5yRXp/5gZ5x1Q6EksAvlU5zxQyVo0
  displayName: tower-github
`
)

type fakeController struct {
	restarts int
	stops    int
	statuses []fakeStatus
}

type fakeBuilderFactory struct {
	manager *fakeBuilderManager
}

type fakeSandboxPreflight struct {
	inventory []protocol.ObservedSandboxInventory
	err       error
}

func (preflight fakeSandboxPreflight) Inspect(
	context.Context,
	host.Config,
	int,
) ([]protocol.ObservedSandboxInventory, error) {
	return preflight.inventory, preflight.err
}

func (factory fakeBuilderFactory) ForConfig(host.Config) (BuilderManager, error) {
	return factory.manager, nil
}

type fakeBuilderManager struct {
	loads     int
	removes   int
	loadError error
}

func (manager *fakeBuilderManager) LoadBuilder(_ context.Context, path string, identity imagebuilder.BuilderIdentity) (baseimage.BuilderInstallation, error) {
	manager.loads++
	if manager.loadError != nil {
		return baseimage.BuilderInstallation{}, manager.loadError
	}
	if filepath.Base(path) != "nartctl-image-builder.oci.tar" {
		return baseimage.BuilderInstallation{}, errors.New("unexpected image-builder archive path")
	}
	if identity.Name != "nartctl-image-builder" || identity.Version != testTag || identity.Commit != testCommit || identity.Arch != "amd64" {
		return baseimage.BuilderInstallation{}, errors.New("unexpected image-builder identity")
	}
	return baseimage.BuilderInstallation{ImageID: "sha256:" + strings.Repeat("3", 64), Identity: identity}, nil
}

func (manager *fakeBuilderManager) RemoveBuilder(context.Context, baseimage.BuilderInstallation) error {
	manager.removes++
	return nil
}

type fakeStatus struct {
	status host.Status
	err    error
}

func (controller *fakeController) Restart(context.Context) error {
	controller.restarts++
	return nil
}

func (controller *fakeController) Stop(context.Context) error {
	controller.stops++
	return nil
}

func (controller *fakeController) Status(context.Context) (host.Status, error) {
	if len(controller.statuses) == 0 {
		return host.Status{}, errors.New("no fake Host status remains")
	}
	result := controller.statuses[0]
	controller.statuses = controller.statuses[1:]
	return result.status, result.err
}

func TestInstallerPublishesMatchedReleaseAndClearsStaging(t *testing.T) {
	t.Parallel()

	fixture := makeInstallFixture(t)
	controller := &fakeController{statuses: []fakeStatus{{status: expectedStatus(testTag, testCommit)}}}
	result, err := fixture.installer(controller).Install(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.Tag != testTag || result.PreviousTag != "" || result.Status.Build.Version != testTag {
		t.Fatalf("unexpected install result: %+v", result)
	}
	if result.ConfigDigest != fixture.manifest.Config.Digest {
		t.Fatalf("unexpected installed configuration digest %q", result.ConfigDigest)
	}
	if result.BuilderImageID != "sha256:"+strings.Repeat("3", 64) {
		t.Fatalf("unexpected installed image-builder ID %q", result.BuilderImageID)
	}
	encodedResult, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(encodedResult, []byte(`"warnings":[]`)) {
		t.Fatalf("successful result must encode empty warnings as an array: %s", encodedResult)
	}
	if controller.restarts != 1 || controller.stops != 0 {
		t.Fatalf("unexpected service operations: restarts=%d stops=%d", controller.restarts, controller.stops)
	}
	if fixture.builders.loads != 1 || fixture.builders.removes != 0 {
		t.Fatalf("unexpected image-builder operations: loads=%d removes=%d", fixture.builders.loads, fixture.builders.removes)
	}
	target, err := os.Readlink(fixture.paths.Current)
	if err != nil {
		t.Fatal(err)
	}
	if target != filepath.Join("releases", testTag) {
		t.Fatalf("unexpected current target %q", target)
	}
	for _, name := range []string{"nartctl-host", "nartctl-guest", "nartctl-image-builder.oci.tar", "vmlinux", ManifestFileName} {
		info, err := os.Stat(filepath.Join(fixture.paths.Releases, testTag, name))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o022 != 0 {
			t.Fatalf("installed file %s is group/world writable: %04o", name, info.Mode().Perm())
		}
	}
	entries, err := os.ReadDir(fixture.paths.Staging)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("staging was not cleared: %+v", entries)
	}
	assertConfigurationContents(t, fixture.config.Path, testConfig)
	if _, err := os.Lstat(fixture.config.Path + ".nartctl-rollback"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("configuration rollback file remains: %v", err)
	}
}

func TestInstallerRestoresPreviousReleaseAfterHandshakeFailure(t *testing.T) {
	t.Parallel()

	fixture := makeInstallFixture(t)
	previousDirectory := filepath.Join(fixture.paths.Releases, previousTag)
	if err := os.MkdirAll(previousDirectory, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("releases", previousTag), fixture.paths.Current); err != nil {
		t.Fatal(err)
	}
	const previousConfig = "schemaVersion: 1\nname: previous-release\n"
	if err := os.WriteFile(fixture.config.Path, []byte(previousConfig), 0o640); err != nil {
		t.Fatal(err)
	}
	controller := &fakeController{statuses: []fakeStatus{
		{status: expectedStatus("v9.9.9", testCommit)},
		{status: expectedStatus(previousTag, "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")},
	}}
	if _, err := fixture.installer(controller).Install(context.Background()); err == nil {
		t.Fatal("incompatible handshake was accepted")
	}
	if controller.restarts != 2 || controller.stops != 0 {
		t.Fatalf("unexpected rollback service operations: restarts=%d stops=%d", controller.restarts, controller.stops)
	}
	target, err := os.Readlink(fixture.paths.Current)
	if err != nil {
		t.Fatal(err)
	}
	if target != filepath.Join("releases", previousTag) {
		t.Fatalf("previous release was not restored: %q", target)
	}
	if _, err := os.Stat(filepath.Join(fixture.paths.Releases, testTag)); !os.IsNotExist(err) {
		t.Fatalf("failed release remains after rollback: %v", err)
	}
	assertConfigurationContents(t, fixture.config.Path, previousConfig)
	if _, err := os.Lstat(fixture.config.Path + ".nartctl-rollback"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("configuration rollback file remains: %v", err)
	}
}

func TestInstallerPublishesWithOwnerRecoveryWarningForOlderGuest(t *testing.T) {
	t.Parallel()

	fixture := makeInstallFixture(t)
	controller := &fakeController{statuses: []fakeStatus{{status: expectedStatus(testTag, testCommit)}}}
	guestProtocol := ManifestSchemaVersion
	installer := fixture.installer(controller)
	installer.Preflight = fakeSandboxPreflight{inventory: []protocol.ObservedSandboxInventory{{
		SandboxID: "33333333-3333-4333-8333-333333333333", DiskState: "present",
		RecoveryState: "incompatible", GuestProtocolVersion: &guestProtocol,
		RuntimeState: "running", RuntimeReason: "process-identity-matched",
	}}}
	result, err := installer.Install(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Warnings) != 1 || !strings.Contains(result.Warnings[0], "requires owner recovery") {
		t.Fatalf("incompatible retained Guest warning is missing: %+v", result.Warnings)
	}
	if fixture.builders.loads != 1 || controller.restarts != 1 {
		t.Fatalf("recoverable Guest mismatch blocked candidate activation: builders=%d restarts=%d", fixture.builders.loads, controller.restarts)
	}
}

func TestInstallerRemovesFirstConfigurationAfterHandshakeFailure(t *testing.T) {
	t.Parallel()

	fixture := makeInstallFixture(t)
	controller := &fakeController{statuses: []fakeStatus{{status: expectedStatus("v9.9.9", testCommit)}}}
	if _, err := fixture.installer(controller).Install(context.Background()); err == nil {
		t.Fatal("incompatible handshake was accepted")
	}
	if controller.restarts != 1 || controller.stops != 1 {
		t.Fatalf("unexpected rollback service operations: restarts=%d stops=%d", controller.restarts, controller.stops)
	}
	if _, err := os.Lstat(fixture.config.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed first configuration remains: %v", err)
	}
}

func TestInstallerRejectsExtraStagingEntryBeforePublishing(t *testing.T) {
	t.Parallel()

	fixture := makeInstallFixture(t)
	if err := os.WriteFile(filepath.Join(fixture.paths.Staging, "extra"), []byte("no"), 0o600); err != nil {
		t.Fatal(err)
	}
	controller := &fakeController{}
	if _, err := fixture.installer(controller).Install(context.Background()); err == nil {
		t.Fatal("extra staging entry was accepted")
	}
	if controller.restarts != 0 || controller.stops != 0 {
		t.Fatal("service changed after staging rejection")
	}
	if _, err := os.Stat(fixture.paths.Releases); !os.IsNotExist(err) {
		t.Fatalf("release directory was created after staging rejection: %v", err)
	}
}

func TestInstallerRejectsPreviousManifestSchemaBeforePublishing(t *testing.T) {
	t.Parallel()

	fixture := makeInstallFixture(t)
	fixture.manifest.SchemaVersion = ManifestSchemaVersion - 1
	writeManifest(t, fixture.paths.Staging, fixture.manifest)
	controller := &fakeController{}
	if _, err := fixture.installer(controller).Install(context.Background()); err == nil {
		t.Fatal("previous install manifest schema was accepted")
	}
	if controller.restarts != 0 || controller.stops != 0 {
		t.Fatal("service changed after previous manifest schema rejection")
	}
	if _, err := os.Lstat(fixture.config.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("configuration was installed from a previous manifest schema: %v", err)
	}
	if _, err := os.Stat(filepath.Join(fixture.paths.Releases, testTag)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("release was published from a previous manifest schema: %v", err)
	}
}

func TestInstallerRejectsInvalidConfigurationBeforeSwitchingRelease(t *testing.T) {
	t.Parallel()

	fixture := makeInstallFixture(t)
	invalid := []byte("schemaVersion: 1\nunknown: true\n")
	if err := os.WriteFile(filepath.Join(fixture.paths.Staging, HostConfigFileName), invalid, 0o600); err != nil {
		t.Fatal(err)
	}
	fixture.manifest.Config = stagedAsset(HostConfigFileName, invalid)
	writeManifest(t, fixture.paths.Staging, fixture.manifest)
	controller := &fakeController{}
	if _, err := fixture.installer(controller).Install(context.Background()); err == nil {
		t.Fatal("invalid Host configuration was accepted")
	}
	if controller.restarts != 0 || controller.stops != 0 {
		t.Fatal("service changed after configuration rejection")
	}
	if _, err := os.Lstat(fixture.config.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid configuration was installed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(fixture.paths.Releases, testTag)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("release remains after configuration rejection: %v", err)
	}
}

func TestInstallerRunsCandidateSandboxPreflightBeforeLoadingOrPublishing(t *testing.T) {
	t.Parallel()

	fixture := makeInstallFixture(t)
	controller := &fakeController{}
	installer := fixture.installer(controller)
	installer.Preflight = fakeSandboxPreflight{err: errors.New("corrupt retained Sandbox metadata")}
	if _, err := installer.Install(context.Background()); err == nil || !strings.Contains(err.Error(), "candidate Host protocol") {
		t.Fatalf("candidate Sandbox preflight failure was accepted: %v", err)
	}
	if fixture.builders.loads != 0 || controller.restarts != 0 || controller.stops != 0 {
		t.Fatalf("preflight failure crossed activation boundary: builders=%d restarts=%d stops=%d", fixture.builders.loads, controller.restarts, controller.stops)
	}
	if _, err := os.Stat(filepath.Join(fixture.paths.Releases, testTag)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("preflight failure published candidate release: %v", err)
	}
}

func TestInstallerRejectsConfigurationDigestMismatchWithoutLeavingTemporaryFile(t *testing.T) {
	t.Parallel()

	fixture := makeInstallFixture(t)
	fixture.manifest.Config.Digest = "sha256:" + strings.Repeat("0", 64)
	writeManifest(t, fixture.paths.Staging, fixture.manifest)
	controller := &fakeController{}
	if _, err := fixture.installer(controller).Install(context.Background()); err == nil {
		t.Fatal("Host configuration digest mismatch was accepted")
	}
	if controller.restarts != 0 || controller.stops != 0 {
		t.Fatal("service changed after configuration digest rejection")
	}
	matches, err := filepath.Glob(fixture.config.Path + ".installing-*")
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 0 {
		t.Fatalf("temporary Host configuration remains: %v", matches)
	}
}

func TestInstallerRejectsInsecureExistingConfigurationBeforeActivation(t *testing.T) {
	t.Parallel()

	fixture := makeInstallFixture(t)
	if err := os.WriteFile(fixture.config.Path, []byte("previous"), 0o644); err != nil {
		t.Fatal(err)
	}
	controller := &fakeController{}
	if _, err := fixture.installer(controller).Install(context.Background()); err == nil {
		t.Fatal("insecure existing Host configuration was accepted")
	}
	if controller.restarts != 0 || controller.stops != 0 {
		t.Fatal("service changed after existing configuration rejection")
	}
	assertConfigurationContentsWithMode(t, fixture.config.Path, "previous", 0o644)
}

type installFixture struct {
	paths    Paths
	config   ConfigTarget
	manifest Manifest
	builders *fakeBuilderManager
}

func makeInstallFixture(t *testing.T) installFixture {
	t.Helper()
	root := t.TempDir()
	staging := filepath.Join(root, "staging")
	if err := os.Mkdir(staging, 0o700); err != nil {
		t.Fatal(err)
	}
	hostName := "nartctl-host_" + testTag + "_linux_amd64"
	guestName := "nartctl-guest_" + testTag + "_linux_amd64"
	hostAsset := writeBinary(t, staging, hostName, "nartctl-host")
	guestAsset := writeBinary(t, staging, guestName, "nartctl-guest")
	builderName := "nartctl-image-builder_" + testTag + "_linux_amd64.oci.tar"
	builderContents := []byte("fixture image-builder archive")
	if err := os.WriteFile(filepath.Join(staging, builderName), builderContents, 0o600); err != nil {
		t.Fatal(err)
	}
	kernelName := "nartctl-kernel_" + testTag + "_linux_amd64"
	kernelContents := []byte("fixture Firecracker kernel")
	if err := os.WriteFile(filepath.Join(staging, kernelName), kernelContents, 0o600); err != nil {
		t.Fatal(err)
	}
	configContents := []byte(testConfig)
	if err := os.WriteFile(filepath.Join(staging, HostConfigFileName), configContents, 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := Manifest{
		SchemaVersion:   ManifestSchemaVersion,
		Tag:             testTag,
		Commit:          testCommit,
		ProtocolVersion: 1,
		Config:          stagedAsset(HostConfigFileName, configContents),
		Host:            hostAsset,
		Guest:           guestAsset,
		Builder:         stagedAsset(builderName, builderContents),
		Kernel:          stagedAsset(kernelName, kernelContents),
	}
	writeManifest(t, staging, manifest)
	applicationRoot := filepath.Join(root, "opt", "nartctl")
	configDirectory := filepath.Join(root, "etc", "nartctl")
	if err := os.MkdirAll(configDirectory, 0o750); err != nil {
		t.Fatal(err)
	}
	return installFixture{
		paths: Paths{
			Staging:  staging,
			Releases: filepath.Join(applicationRoot, "releases"),
			Current:  filepath.Join(applicationRoot, "current"),
		},
		config: ConfigTarget{
			Path:     filepath.Join(configDirectory, HostConfigFileName),
			OwnerUID: os.Getuid(),
			OwnerGID: os.Getgid(),
		},
		manifest: manifest,
		builders: &fakeBuilderManager{},
	}
}

func (fixture installFixture) installer(controller ServiceController) Installer {
	return Installer{
		Paths: fixture.paths, Config: fixture.config, Controller: controller,
		Builders:  fakeBuilderFactory{manager: fixture.builders},
		Preflight: fakeSandboxPreflight{},
	}
}

func writeManifest(t *testing.T, staging string, manifest Manifest) {
	t.Helper()
	body, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staging, ManifestFileName), body, 0o600); err != nil {
		t.Fatal(err)
	}
}

func stagedAsset(fileName string, contents []byte) StagedAsset {
	hash := sha256.Sum256(contents)
	return StagedAsset{
		FileName: fileName,
		Size:     int64(len(contents)),
		Digest:   "sha256:" + hex.EncodeToString(hash[:]),
	}
}

func assertConfigurationContents(t *testing.T, path, expected string) {
	t.Helper()
	assertConfigurationContentsWithMode(t, path, expected, 0o640)
}

func assertConfigurationContentsWithMode(t *testing.T, path, expected string, expectedMode os.FileMode) {
	t.Helper()
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(contents) != expected {
		t.Fatalf("unexpected Host configuration:\n%s", contents)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != expectedMode {
		t.Fatalf("unexpected Host configuration mode %04o", info.Mode().Perm())
	}
}

func writeBinary(t *testing.T, directory, fileName, name string) StagedAsset {
	t.Helper()
	metadata := release.BinaryMetadata{
		Format:          release.BinaryMetadataFormat,
		Name:            name,
		Version:         testTag,
		Commit:          testCommit,
		ProtocolVersion: 1,
		OS:              "linux",
		Arch:            "amd64",
	}
	encoded, err := json.Marshal(metadata)
	if err != nil {
		t.Fatal(err)
	}
	contents := append([]byte("ELF bytes\n"+release.BinaryMetadataMarker), encoded...)
	contents = append(contents, '\n')
	if err := os.WriteFile(filepath.Join(directory, fileName), contents, 0o700); err != nil {
		t.Fatal(err)
	}
	return stagedAsset(fileName, contents)
}

func expectedStatus(tag, commit string) host.Status {
	return host.Status{
		SchemaVersion: host.StatusSchemaVersion,
		Build: host.BuildInfo{
			Name:    "nartctl-host",
			Version: tag,
			Commit:  commit,
			OS:      "linux",
			Arch:    "amd64",
		},
		ProtocolVersion: 1,
		PID:             123,
		Ready:           true,
	}
}
