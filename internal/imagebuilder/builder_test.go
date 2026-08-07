package imagebuilder

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nartc/nartctl/internal/release"
)

const (
	testVersion = "v1.2.3"
	testCommit  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

type fakeTools struct {
	t            *testing.T
	makeCalls    int
	checkCalls   int
	makeError    error
	checkError   error
	guestPayload []byte
}

func (tools *fakeTools) MakeExt4(_ context.Context, sourceDirectory, diskPath string) error {
	tools.t.Helper()
	tools.makeCalls++
	if tools.makeError != nil {
		return tools.makeError
	}
	if body, err := os.ReadFile(filepath.Join(sourceDirectory, "etc", "issue")); err != nil {
		tools.t.Fatal(err)
	} else if string(body) != "fixture\n" {
		tools.t.Fatalf("unexpected rootfs fixture %q", body)
	}
	if body, err := os.ReadFile(filepath.Join(sourceDirectory, "usr", "sbin", "nartctl-guest")); err != nil {
		tools.t.Fatal(err)
	} else if !bytes.Equal(body, tools.guestPayload) {
		tools.t.Fatal("injected Guest bytes differ from the verified input")
	}
	if info, err := os.Stat(filepath.Join(sourceDirectory, "tmp")); err != nil {
		tools.t.Fatal(err)
	} else if info.Mode()&os.ModeSticky == 0 || info.Mode().Perm() != 0o777 {
		tools.t.Fatalf("unexpected /tmp mode %v", info.Mode())
	}
	disk, err := os.OpenFile(diskPath, os.O_WRONLY, 0)
	if err != nil {
		tools.t.Fatal(err)
	}
	if _, err := disk.WriteAt([]byte("fake-ext4"), 0); err != nil {
		disk.Close()
		tools.t.Fatal(err)
	}
	if err := disk.Close(); err != nil {
		tools.t.Fatal(err)
	}
	return nil
}

func (tools *fakeTools) CheckExt4(_ context.Context, diskPath string) error {
	tools.t.Helper()
	tools.checkCalls++
	if tools.checkError != nil {
		return tools.checkError
	}
	file, err := os.Open(diskPath)
	if err != nil {
		tools.t.Fatal(err)
	}
	defer file.Close()
	prefix := make([]byte, len("fake-ext4"))
	if _, err := io.ReadFull(file, prefix); err != nil {
		tools.t.Fatal(err)
	}
	if string(prefix) != "fake-ext4" {
		tools.t.Fatalf("unexpected fake disk prefix %q", prefix)
	}
	return nil
}

func TestBuilderPublishesCheckedDiskAndClosedManifest(t *testing.T) {
	t.Parallel()

	fixture := makeBuilderFixture(t, validRootFSEntries(t))
	manifest, err := fixture.builder.Build(context.Background(), fixture.input)
	if err != nil {
		t.Fatal(err)
	}
	if fixture.tools.makeCalls != 1 || fixture.tools.checkCalls != 1 {
		t.Fatalf("unexpected tool calls: make=%d check=%d", fixture.tools.makeCalls, fixture.tools.checkCalls)
	}
	if manifest.SchemaVersion != ManifestSchemaVersion || manifest.Format != ImageFormat {
		t.Fatalf("unexpected manifest identity: %+v", manifest)
	}
	if manifest.RootFS.Entries != 5 || manifest.RootFS.UnpackedBytes != int64(len("fixture\n")) {
		t.Fatalf("unexpected rootfs evidence: %+v", manifest.RootFS)
	}
	if manifest.Disk.FileName != DiskFileName || manifest.Disk.Size != MinimumDiskSizeBytes {
		t.Fatalf("unexpected disk identity: %+v", manifest.Disk)
	}
	diskBody, err := os.ReadFile(filepath.Join(fixture.input.OutputDirectory, DiskFileName))
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(diskBody)
	if manifest.Disk.Digest != "sha256:"+hex.EncodeToString(digest[:]) {
		t.Fatalf("unexpected disk digest %q", manifest.Disk.Digest)
	}
	manifestBody, err := os.ReadFile(filepath.Join(fixture.input.OutputDirectory, ManifestFileName))
	if err != nil {
		t.Fatal(err)
	}
	var installed Manifest
	decoder := json.NewDecoder(bytes.NewReader(manifestBody))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&installed); err != nil {
		t.Fatal(err)
	}
	if installed != manifest {
		t.Fatalf("published manifest mismatch: expected %+v, received %+v", manifest, installed)
	}
	entries, err := os.ReadDir(fixture.input.OutputDirectory)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("unexpected output entries: %+v", entries)
	}
}

func TestBuilderRejectsRootFSEscapeBeforeRunningTools(t *testing.T) {
	t.Parallel()

	fixture := makeBuilderFixture(t, []tarFixtureEntry{{
		header: tar.Header{Name: "../escape", Typeflag: tar.TypeReg, Mode: 0o644, Size: 2},
		body:   []byte("no"),
	}})
	if _, err := fixture.builder.Build(context.Background(), fixture.input); err == nil || !strings.Contains(err.Error(), "escapes the rootfs") {
		t.Fatalf("unexpected traversal result: %v", err)
	}
	if fixture.tools.makeCalls != 0 || fixture.tools.checkCalls != 0 {
		t.Fatal("filesystem tools ran after rejecting rootfs traversal")
	}
	assertEmptyDirectory(t, fixture.input.OutputDirectory)
}

func TestBuilderRejectsSpecialRootFSEntry(t *testing.T) {
	t.Parallel()

	fixture := makeBuilderFixture(t, []tarFixtureEntry{{
		header: tar.Header{Name: "dev/console", Typeflag: tar.TypeChar, Mode: 0o600},
	}})
	if _, err := fixture.builder.Build(context.Background(), fixture.input); err == nil || !strings.Contains(err.Error(), "unsupported tar type") {
		t.Fatalf("unexpected special-entry result: %v", err)
	}
	if fixture.tools.makeCalls != 0 || fixture.tools.checkCalls != 0 {
		t.Fatal("filesystem tools ran after rejecting a special rootfs entry")
	}
}

func TestBuilderRejectsMismatchedGuestBeforeExtractingRootFS(t *testing.T) {
	t.Parallel()

	fixture := makeBuilderFixture(t, validRootFSEntries(t))
	fixture.input.Request.GuestCommit = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if _, err := fixture.builder.Build(context.Background(), fixture.input); err == nil || !strings.Contains(err.Error(), "Guest metadata mismatch") {
		t.Fatalf("unexpected Guest mismatch result: %v", err)
	}
	if fixture.tools.makeCalls != 0 || fixture.tools.checkCalls != 0 {
		t.Fatal("filesystem tools ran after rejecting Guest metadata")
	}
}

func TestBuilderRemovesPartialOutputAfterFilesystemCheckFailure(t *testing.T) {
	t.Parallel()

	fixture := makeBuilderFixture(t, validRootFSEntries(t))
	fixture.tools.checkError = errors.New("fixture check failure")
	if _, err := fixture.builder.Build(context.Background(), fixture.input); err == nil || !strings.Contains(err.Error(), "fixture check failure") {
		t.Fatalf("unexpected filesystem-check result: %v", err)
	}
	if fixture.tools.makeCalls != 1 || fixture.tools.checkCalls != 1 {
		t.Fatalf("unexpected tool calls: make=%d check=%d", fixture.tools.makeCalls, fixture.tools.checkCalls)
	}
	assertEmptyDirectory(t, fixture.input.OutputDirectory)
}

func TestReadRequestRejectsUnknownField(t *testing.T) {
	t.Parallel()

	requestPath := filepath.Join(t.TempDir(), "request.json")
	if err := os.WriteFile(requestPath, []byte(`{"schemaVersion":1,"unknown":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadRequest(requestPath); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("unexpected request decode result: %v", err)
	}
}

type builderFixture struct {
	input   Input
	builder Builder
	tools   *fakeTools
}

type tarFixtureEntry struct {
	header tar.Header
	body   []byte
}

func makeBuilderFixture(t *testing.T, entries []tarFixtureEntry) builderFixture {
	t.Helper()
	root := t.TempDir()
	archivePath := filepath.Join(root, "rootfs.tar")
	writeTarFixture(t, archivePath, entries)
	guestPath := filepath.Join(root, "nartctl-guest")
	guestPayload := append([]byte("fixture-guest"), metadataTrailer(t, release.BinaryMetadata{
		Format: release.BinaryMetadataFormat, Name: "nartctl-guest", Version: testVersion,
		Commit: testCommit, ProtocolVersion: 1, OS: "linux", Arch: "amd64",
	})...)
	if err := os.WriteFile(guestPath, guestPayload, 0o555); err != nil {
		t.Fatal(err)
	}
	outputDirectory := filepath.Join(root, "output")
	if err := os.Mkdir(outputDirectory, 0o700); err != nil {
		t.Fatal(err)
	}
	tools := &fakeTools{t: t, guestPayload: guestPayload}
	input := Input{
		Request: Request{
			SchemaVersion: RequestSchemaVersion, BaseImageDigest: "sha256:" + strings.Repeat("1", 64),
			Platform: "linux-amd64-firecracker-v1", Architecture: "amd64",
			GuestVersion: testVersion, GuestCommit: testCommit, GuestProtocolVersion: 1,
			DiskSizeBytes: MinimumDiskSizeBytes,
		},
		Builder: BuilderIdentity{
			Name: "nartctl-image-builder", Version: testVersion, Commit: testCommit, OS: "linux", Arch: "amd64",
		},
		RootFSTarPath: archivePath, GuestBinaryPath: guestPath, OutputDirectory: outputDirectory,
	}
	return builderFixture{input: input, builder: Builder{Tools: tools}, tools: tools}
}

func validRootFSEntries(t *testing.T) []tarFixtureEntry {
	t.Helper()
	uid, gid := os.Getuid(), os.Getgid()
	now := time.Unix(1_700_000_000, 0)
	return []tarFixtureEntry{
		{header: tar.Header{Name: "etc", Typeflag: tar.TypeDir, Mode: 0o755, Uid: uid, Gid: gid, ModTime: now}},
		{header: tar.Header{Name: "etc/issue", Typeflag: tar.TypeReg, Mode: 0o644, Uid: uid, Gid: gid, Size: int64(len("fixture\n")), ModTime: now}, body: []byte("fixture\n")},
		{header: tar.Header{Name: "usr/sbin", Typeflag: tar.TypeDir, Mode: 0o755, Uid: uid, Gid: gid, ModTime: now}},
		{header: tar.Header{Name: "sbin", Typeflag: tar.TypeSymlink, Linkname: "usr/sbin", Mode: 0o777, Uid: uid, Gid: gid, ModTime: now}},
		{header: tar.Header{Name: "etc/issue-hardlink", Typeflag: tar.TypeLink, Linkname: "etc/issue", Mode: 0o644, Uid: uid, Gid: gid, ModTime: now}},
	}
}

func writeTarFixture(t *testing.T, path string, entries []tarFixtureEntry) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	writer := tar.NewWriter(file)
	for _, entry := range entries {
		if err := writer.WriteHeader(&entry.header); err != nil {
			writer.Close()
			file.Close()
			t.Fatal(err)
		}
		if len(entry.body) > 0 {
			if _, err := writer.Write(entry.body); err != nil {
				writer.Close()
				file.Close()
				t.Fatal(err)
			}
		}
	}
	if err := writer.Close(); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func metadataTrailer(t *testing.T, metadata release.BinaryMetadata) []byte {
	t.Helper()
	body, err := json.Marshal(metadata)
	if err != nil {
		t.Fatal(err)
	}
	return append(append([]byte("\n"+release.BinaryMetadataMarker), body...), '\n')
}

func assertEmptyDirectory(t *testing.T, directory string) {
	t.Helper()
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("directory is not empty: %+v", entries)
	}
}
