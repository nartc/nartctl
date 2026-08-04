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
	"testing"

	"github.com/nartc/nartctl/internal/host"
	"github.com/nartc/nartctl/internal/release"
)

const (
	testTag     = "v1.2.3"
	testCommit  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	previousTag = "v1.2.2"
)

type fakeController struct {
	restarts int
	stops    int
	statuses []fakeStatus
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
	result, err := (Installer{Paths: fixture.paths, Controller: controller}).Install(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.Tag != testTag || result.PreviousTag != "" || result.Status.Build.Version != testTag {
		t.Fatalf("unexpected install result: %+v", result)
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
	target, err := os.Readlink(fixture.paths.Current)
	if err != nil {
		t.Fatal(err)
	}
	if target != filepath.Join("releases", testTag) {
		t.Fatalf("unexpected current target %q", target)
	}
	for _, name := range []string{"nartctl-host", "nartctl-guest", ManifestFileName} {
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
	controller := &fakeController{statuses: []fakeStatus{
		{status: expectedStatus("v9.9.9", testCommit)},
		{status: expectedStatus(previousTag, "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")},
	}}
	if _, err := (Installer{Paths: fixture.paths, Controller: controller}).Install(context.Background()); err == nil {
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
}

func TestInstallerRejectsExtraStagingEntryBeforePublishing(t *testing.T) {
	t.Parallel()

	fixture := makeInstallFixture(t)
	if err := os.WriteFile(filepath.Join(fixture.paths.Staging, "extra"), []byte("no"), 0o600); err != nil {
		t.Fatal(err)
	}
	controller := &fakeController{}
	if _, err := (Installer{Paths: fixture.paths, Controller: controller}).Install(context.Background()); err == nil {
		t.Fatal("extra staging entry was accepted")
	}
	if controller.restarts != 0 || controller.stops != 0 {
		t.Fatal("service changed after staging rejection")
	}
	if _, err := os.Stat(fixture.paths.Releases); !os.IsNotExist(err) {
		t.Fatalf("release directory was created after staging rejection: %v", err)
	}
}

type installFixture struct {
	paths Paths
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
	manifest := Manifest{
		SchemaVersion:   ManifestSchemaVersion,
		Tag:             testTag,
		Commit:          testCommit,
		ProtocolVersion: 1,
		Host:            hostAsset,
		Guest:           guestAsset,
	}
	body, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staging, ManifestFileName), body, 0o600); err != nil {
		t.Fatal(err)
	}
	applicationRoot := filepath.Join(root, "opt", "nartctl")
	return installFixture{paths: Paths{
		Staging:  staging,
		Releases: filepath.Join(applicationRoot, "releases"),
		Current:  filepath.Join(applicationRoot, "current"),
	}}
}

func writeBinary(t *testing.T, directory, fileName, name string) StagedAsset {
	t.Helper()
	metadata := release.BinaryMetadata{
		Format:  "nartctl-binary-v1",
		Name:    name,
		Version: testTag,
		Commit:  testCommit,
		OS:      "linux",
		Arch:    "amd64",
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
	hash := sha256.Sum256(contents)
	return StagedAsset{
		FileName: fileName,
		Size:     int64(len(contents)),
		Digest:   "sha256:" + hex.EncodeToString(hash[:]),
	}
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
