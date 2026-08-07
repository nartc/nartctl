package baseimage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nartc/nartctl/internal/host"
	"github.com/nartc/nartctl/internal/protocol"
	"github.com/nartc/nartctl/internal/release"
)

func TestLoadInstalledReleaseRequiresExactRunningBuildAndSchema(t *testing.T) {
	t.Parallel()

	build := installedBuildFixture()
	path := writeInstalledManifest(t, map[string]any{
		"schemaVersion":   release.InstallManifestSchemaVersion,
		"tag":             build.Version,
		"commit":          build.Commit,
		"protocolVersion": protocol.Version,
		"config":          map[string]any{"name": "host.yaml"},
		"host":            map[string]any{"name": "nartctl-host"},
		"guest":           map[string]any{"name": "nartctl-guest"},
		"builder":         map[string]any{"name": "nartctl-image-builder"},
		"kernel":          map[string]any{"name": "vmlinux"},
		"builderImageId":  "sha256:" + strings.Repeat("a", 64),
	})

	manifest, err := LoadInstalledRelease(path, build)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Tag != build.Version || manifest.Commit != build.Commit || manifest.ProtocolVersion != protocol.Version {
		t.Fatalf("unexpected installed release: %+v", manifest)
	}

	mismatch := build
	mismatch.Commit = strings.Repeat("b", 40)
	if _, err := LoadInstalledRelease(path, mismatch); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("unexpected running-build mismatch result: %v", err)
	}
}

func TestLoadInstalledReleaseRejectsUnknownFields(t *testing.T) {
	t.Parallel()

	build := installedBuildFixture()
	path := writeInstalledManifest(t, map[string]any{
		"schemaVersion":   release.InstallManifestSchemaVersion,
		"tag":             build.Version,
		"commit":          build.Commit,
		"protocolVersion": protocol.Version,
		"config":          map[string]any{},
		"host":            map[string]any{},
		"guest":           map[string]any{},
		"builder":         map[string]any{},
		"kernel":          map[string]any{},
		"builderImageId":  "sha256:" + strings.Repeat("a", 64),
		"unexpected":      true,
	})
	if _, err := LoadInstalledRelease(path, build); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("unexpected unknown-field result: %v", err)
	}
}

func TestLoadInstalledReleaseRejectsPreviousSchema(t *testing.T) {
	t.Parallel()

	build := installedBuildFixture()
	path := writeInstalledManifest(t, map[string]any{
		"schemaVersion":   release.InstallManifestSchemaVersion - 1,
		"tag":             build.Version,
		"commit":          build.Commit,
		"protocolVersion": protocol.Version,
		"config":          map[string]any{},
		"host":            map[string]any{},
		"guest":           map[string]any{},
		"builder":         map[string]any{},
		"kernel":          map[string]any{},
		"builderImageId":  "sha256:" + strings.Repeat("a", 64),
	})
	if _, err := LoadInstalledRelease(path, build); err == nil || !strings.Contains(err.Error(), "expected 5") {
		t.Fatalf("unexpected previous-schema result: %v", err)
	}
}

func installedBuildFixture() host.BuildInfo {
	return host.BuildInfo{
		Name: "nartctl-host", Version: "v0.4.0", Commit: strings.Repeat("c", 40),
		BuildTime: "2026-08-05T15:00:00Z", OS: "linux", Arch: "amd64",
	}
}

func writeInstalledManifest(t *testing.T, manifest map[string]any) string {
	t.Helper()
	body, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "install-manifest.json")
	if err := os.WriteFile(path, body, 0o400); err != nil {
		t.Fatal(err)
	}
	return path
}
