package baseimage

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/nartc/nartctl/internal/host"
	"github.com/nartc/nartctl/internal/imagebuilder"
	"github.com/nartc/nartctl/internal/release"
)

const (
	MaximumInstalledManifestBytes = 64 * 1024
	InstalledGuestFileName        = "nartctl-guest"
	InstalledKernelFileName       = "vmlinux"
)

type InstalledRelease struct {
	SchemaVersion   int             `json:"schemaVersion"`
	Tag             string          `json:"tag"`
	Commit          string          `json:"commit"`
	ProtocolVersion int             `json:"protocolVersion"`
	Config          json.RawMessage `json:"config"`
	Host            json.RawMessage `json:"host"`
	Guest           json.RawMessage `json:"guest"`
	Builder         json.RawMessage `json:"builder"`
	Kernel          json.RawMessage `json:"kernel"`
	BuilderImageID  string          `json:"builderImageId"`
}

func LoadInstalledRelease(path string, build host.BuildInfo) (InstalledRelease, error) {
	if !filepath.IsAbs(path) {
		return InstalledRelease{}, errors.New("installed release manifest path must be absolute")
	}
	file, err := os.Open(path)
	if err != nil {
		return InstalledRelease{}, fmt.Errorf("open installed release manifest: %w", err)
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, MaximumInstalledManifestBytes+1))
	if err != nil {
		return InstalledRelease{}, fmt.Errorf("read installed release manifest: %w", err)
	}
	if len(body) > MaximumInstalledManifestBytes {
		return InstalledRelease{}, fmt.Errorf("installed release manifest exceeds %d bytes", MaximumInstalledManifestBytes)
	}
	var manifest InstalledRelease
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return InstalledRelease{}, fmt.Errorf("decode installed release manifest: %w", err)
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return InstalledRelease{}, fmt.Errorf("decode installed release manifest: %w", err)
	}
	if manifest.SchemaVersion != release.InstallManifestSchemaVersion {
		return InstalledRelease{}, fmt.Errorf(
			"installed release manifest schema is %d, expected %d",
			manifest.SchemaVersion,
			release.InstallManifestSchemaVersion,
		)
	}
	if manifest.Tag != build.Version || manifest.Commit != build.Commit {
		return InstalledRelease{}, errors.New("installed release manifest does not match the running Host build")
	}
	if manifest.ProtocolVersion <= 0 {
		return InstalledRelease{}, errors.New("installed release manifest protocol version must be positive")
	}
	if !imageIDPattern.MatchString(manifest.BuilderImageID) {
		return InstalledRelease{}, errors.New("installed release manifest has an invalid image-builder ID")
	}
	return manifest, nil
}

func NewInstalledService(
	config host.Config,
	build host.BuildInfo,
	manifest InstalledRelease,
	ledger *host.CapacityLedger,
) (Service, error) {
	if config.Docker == nil {
		return Service{}, errors.New("Host Docker configuration is required for base-image construction")
	}
	architecture := "amd64"
	if config.Platform == "darwin-arm64-vfkit-v1" {
		architecture = "arm64"
	}
	return Service{
		DataDirectory:   config.Storage.DataDir,
		GuestBinaryPath: filepath.Join(filepath.Dir(host.InstalledManifestPath), InstalledGuestFileName),
		Engine: DockerEngine{
			BinaryPath: config.Docker.BinaryPath,
			Host:       config.Docker.Host,
			Runner:     SystemProcessRunner{},
		},
		Capacity: ledger,
		Builder: BuilderInstallation{
			ImageID: manifest.BuilderImageID,
			Identity: imagebuilder.BuilderIdentity{
				Name: "nartctl-image-builder", Version: build.Version, Commit: build.Commit,
				OS: "linux", Arch: architecture,
			},
		},
	}, nil
}
