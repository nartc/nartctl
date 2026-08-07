package imagebuilder

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/nartc/nartctl/internal/release"
)

const (
	RequestSchemaVersion  = 1
	ManifestSchemaVersion = 1
	ImageFormat           = "nartctl-base-image-v1"
	DiskFileName          = "disk.raw"
	ManifestFileName      = "manifest.json"
	MinimumDiskSizeBytes  = 64 * 1024 * 1024
	MaximumDiskSizeBytes  = 256 * 1024 * 1024 * 1024
)

var platformPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)

type BuilderIdentity struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Commit  string `json:"commit"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
}

type Request struct {
	SchemaVersion        int    `json:"schemaVersion"`
	BaseImageDigest      string `json:"baseImageDigest"`
	Platform             string `json:"platform"`
	Architecture         string `json:"architecture"`
	GuestVersion         string `json:"guestVersion"`
	GuestCommit          string `json:"guestCommit"`
	GuestProtocolVersion int    `json:"guestProtocolVersion"`
	DiskSizeBytes        int64  `json:"diskSizeBytes"`
}

type GuestIdentity struct {
	Version         string `json:"version"`
	Commit          string `json:"commit"`
	ProtocolVersion int    `json:"protocolVersion"`
}

type DiskIdentity struct {
	FileName   string `json:"fileName"`
	FileSystem string `json:"fileSystem"`
	Size       int64  `json:"size"`
	Digest     string `json:"digest"`
}

type RootFSIdentity struct {
	Entries       uint64 `json:"entries"`
	UnpackedBytes int64  `json:"unpackedBytes"`
}

type Manifest struct {
	SchemaVersion   int             `json:"schemaVersion"`
	Format          string          `json:"format"`
	BaseImageDigest string          `json:"baseImageDigest"`
	Platform        string          `json:"platform"`
	Architecture    string          `json:"architecture"`
	Builder         BuilderIdentity `json:"builder"`
	Guest           GuestIdentity   `json:"guest"`
	RootFS          RootFSIdentity  `json:"rootfs"`
	Disk            DiskIdentity    `json:"disk"`
}

func ValidateRequest(request Request) error {
	if request.SchemaVersion != RequestSchemaVersion {
		return fmt.Errorf("unsupported image-build request schema version %d", request.SchemaVersion)
	}
	if err := validateDigest(request.BaseImageDigest); err != nil {
		return fmt.Errorf("invalid base-image digest: %w", err)
	}
	if !platformPattern.MatchString(request.Platform) {
		return fmt.Errorf("invalid platform %q", request.Platform)
	}
	if request.Architecture != "amd64" && request.Architecture != "arm64" {
		return fmt.Errorf("unsupported architecture %q", request.Architecture)
	}
	if !release.ValidReleaseTag(request.GuestVersion) {
		return fmt.Errorf("invalid Guest release version %q", request.GuestVersion)
	}
	if !release.ValidGitCommit(request.GuestCommit) {
		return fmt.Errorf("invalid Guest Git commit %q", request.GuestCommit)
	}
	if request.GuestProtocolVersion <= 0 {
		return errors.New("Guest protocol version must be positive")
	}
	if request.DiskSizeBytes < MinimumDiskSizeBytes || request.DiskSizeBytes > MaximumDiskSizeBytes {
		return fmt.Errorf(
			"disk size %d is outside the supported range %d..%d",
			request.DiskSizeBytes,
			MinimumDiskSizeBytes,
			MaximumDiskSizeBytes,
		)
	}
	return nil
}

func ValidateBuilderIdentity(identity BuilderIdentity) error {
	if identity.Name != "nartctl-image-builder" {
		return fmt.Errorf("unsupported builder name %q", identity.Name)
	}
	if !release.ValidReleaseTag(identity.Version) {
		return fmt.Errorf("invalid builder release version %q", identity.Version)
	}
	if !release.ValidGitCommit(identity.Commit) {
		return fmt.Errorf("invalid builder Git commit %q", identity.Commit)
	}
	if identity.OS != "linux" {
		return fmt.Errorf("unsupported builder operating system %q", identity.OS)
	}
	if identity.Arch != "amd64" && identity.Arch != "arm64" {
		return fmt.Errorf("unsupported builder architecture %q", identity.Arch)
	}
	return nil
}

func ExpectedGuestMetadata(request Request) release.BinaryMetadata {
	return release.BinaryMetadata{
		Format:          release.BinaryMetadataFormat,
		Name:            "nartctl-guest",
		Version:         request.GuestVersion,
		Commit:          request.GuestCommit,
		ProtocolVersion: request.GuestProtocolVersion,
		OS:              "linux",
		Arch:            request.Architecture,
	}
}

func ValidateManifest(manifest Manifest, request Request, builder BuilderIdentity) error {
	if err := ValidateRequest(request); err != nil {
		return err
	}
	if err := ValidateBuilderIdentity(builder); err != nil {
		return err
	}
	if manifest.SchemaVersion != ManifestSchemaVersion {
		return fmt.Errorf("unsupported base-image manifest schema version %d", manifest.SchemaVersion)
	}
	if manifest.Format != ImageFormat {
		return fmt.Errorf("unsupported base-image format %q", manifest.Format)
	}
	if manifest.BaseImageDigest != request.BaseImageDigest || manifest.Platform != request.Platform || manifest.Architecture != request.Architecture {
		return errors.New("base-image manifest source identity does not match the request")
	}
	if manifest.Builder != builder {
		return errors.New("base-image manifest builder identity does not match the installed builder")
	}
	expectedGuest := GuestIdentity{
		Version: request.GuestVersion, Commit: request.GuestCommit, ProtocolVersion: request.GuestProtocolVersion,
	}
	if manifest.Guest != expectedGuest {
		return errors.New("base-image manifest Guest identity does not match the request")
	}
	if manifest.RootFS.Entries == 0 || manifest.RootFS.Entries > MaximumRootFSEntries {
		return fmt.Errorf("base-image manifest rootfs entry count %d is outside the supported bound", manifest.RootFS.Entries)
	}
	if manifest.RootFS.UnpackedBytes < 0 || manifest.RootFS.UnpackedBytes > MaximumRootFSBytes {
		return fmt.Errorf("base-image manifest rootfs size %d is outside the supported bound", manifest.RootFS.UnpackedBytes)
	}
	if manifest.Disk.FileName != DiskFileName || manifest.Disk.FileSystem != "ext4" || manifest.Disk.Size != request.DiskSizeBytes {
		return errors.New("base-image manifest disk identity does not match the request")
	}
	if err := validateDigest(manifest.Disk.Digest); err != nil {
		return fmt.Errorf("invalid base-disk digest: %w", err)
	}
	return nil
}

func validateDigest(value string) error {
	if len(value) != len("sha256:")+sha256.Size*2 || !strings.HasPrefix(value, "sha256:") {
		return fmt.Errorf("expected sha256:<64 lowercase hexadecimal characters>, received %q", value)
	}
	payload := strings.TrimPrefix(value, "sha256:")
	if payload != strings.ToLower(payload) {
		return fmt.Errorf("digest must use lowercase hexadecimal characters")
	}
	if _, err := hex.DecodeString(payload); err != nil {
		return fmt.Errorf("decode SHA-256 digest: %w", err)
	}
	return nil
}
