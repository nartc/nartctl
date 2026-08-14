package host

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nartc/nartctl/internal/release"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

func TestInstalledReleaseManifestSchemaUsesSharedContract(t *testing.T) {
	t.Parallel()

	if err := validateInstalledReleaseManifestSchema(release.InstallManifestSchemaVersion); err != nil {
		t.Fatalf("current installed release manifest schema was rejected: %v", err)
	}
	if err := validateInstalledReleaseManifestSchema(release.InstallManifestSchemaVersion - 1); err == nil || !strings.Contains(err.Error(), "expected 5") {
		t.Fatalf("unexpected previous-schema result: %v", err)
	}
}

func TestInspectorReportsHonestReadyTowerInventory(t *testing.T) {
	t.Parallel()

	availableMemory := uint64(14 * 1024 * 1024 * 1024)
	inspector := Inspector{dependencies: inspectorDependencies{
		goos:   "linux",
		goarch: "amd64",
		probeSystem: func(string) (systemMetrics, error) {
			return systemMetrics{
				logicalCPUs:          6,
				totalMemoryBytes:     15 * 1024 * 1024 * 1024,
				availableMemoryBytes: &availableMemory,
				totalDiskBytes:       221 * 1024 * 1024 * 1024,
				freeDiskBytes:        193 * 1024 * 1024 * 1024,
			}, nil
		},
		probeDataDir: func(string) error { return nil },
		probeKVM:     func(string) error { return nil },
		probeVersion: func(context.Context, string) (string, error) {
			return "1.15.1", nil
		},
		probeNetwork: func(context.Context) error { return nil },
		probeDocker: func(context.Context, DockerConfig) (dockerProbeResult, error) {
			return dockerProbeResult{Version: "29.7.1", Architecture: "amd64", OwnershipMode: "rootless"}, nil
		},
		probeBuilder: func(context.Context, DockerConfig, BuildInfo) (imageBuilderProbeResult, error) {
			return readyImageBuilderProbe(), nil
		},
		probeIdentity: func(context.Context, GitSSHConfig) (Readiness, string) {
			return ReadinessReady, "pinned identity available"
		},
	}}

	inventory := inspector.Inspect(context.Background(), validTestConfig(), readyHostBuild())
	if !inventory.Ready {
		t.Fatalf("expected ready inventory: %+v", inventory)
	}
	if inventory.Capacity.LogicalCPUs != 6 || inventory.Storage.Pressure != "normal" {
		t.Fatalf("unexpected measured inventory: %+v", inventory)
	}
	if report := inventory.Doctor(); !report.Healthy {
		t.Fatalf("expected healthy doctor report: %+v", report)
	}
	encoded, err := json.Marshal(inventory)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), ".1password") || strings.Contains(string(encoded), "/dev/kvm") {
		t.Fatalf("inventory leaked Host-local identity or dependency paths: %s", encoded)
	}

	inspector.dependencies.probeNetwork = func(context.Context) error {
		return errors.New("helper unavailable")
	}
	unavailable := inspector.Inspect(context.Background(), validTestConfig(), readyHostBuild())
	if unavailable.Ready || unavailable.Dependencies.NetworkHelper.Readiness != ReadinessUnavailable || !strings.Contains(unavailable.Dependencies.NetworkHelper.Detail, "helper unavailable") {
		t.Fatalf("network-helper failure did not make Host infrastructure unavailable: %+v", unavailable)
	}
}

func TestInspectorSeparatesCoreReadinessFromOwnerUnlock(t *testing.T) {
	t.Parallel()

	availableMemory := uint64(14 * 1024 * 1024 * 1024)
	inspector := Inspector{dependencies: inspectorDependencies{
		goos:   "linux",
		goarch: "amd64",
		probeSystem: func(string) (systemMetrics, error) {
			return systemMetrics{
				logicalCPUs:          6,
				totalMemoryBytes:     15 * 1024 * 1024 * 1024,
				availableMemoryBytes: &availableMemory,
				totalDiskBytes:       221 * 1024 * 1024 * 1024,
				freeDiskBytes:        193 * 1024 * 1024 * 1024,
			}, nil
		},
		probeDataDir: func(string) error { return nil },
		probeKVM:     func(string) error { return nil },
		probeVersion: func(context.Context, string) (string, error) {
			return "1.15.1", nil
		},
		probeNetwork: func(context.Context) error { return nil },
		probeDocker: func(context.Context, DockerConfig) (dockerProbeResult, error) {
			return dockerProbeResult{Version: "29.7.1", Architecture: "amd64", OwnershipMode: "rootless"}, nil
		},
		probeBuilder: func(context.Context, DockerConfig, BuildInfo) (imageBuilderProbeResult, error) {
			return readyImageBuilderProbe(), nil
		},
		probeIdentity: func(context.Context, GitSSHConfig) (Readiness, string) {
			return ReadinessNeedsOwnerUnlock, "configured owner SSH agent is unavailable"
		},
	}}

	inventory := inspector.Inspect(context.Background(), validTestConfig(), readyHostBuild())
	if !inventory.Ready {
		t.Fatalf("owner unlock must not make credentialless Host infrastructure unready: %+v", inventory)
	}
	if inventory.GitSSHIdentity.Readiness != ReadinessNeedsOwnerUnlock {
		t.Fatalf("unexpected Git readiness: %+v", inventory.GitSSHIdentity)
	}
	if report := inventory.Doctor(); report.Healthy {
		t.Fatalf("doctor must report the configured unavailable identity: %+v", report)
	}
}

func TestInspectorRejectsConfiguredCapacityBeyondHardware(t *testing.T) {
	t.Parallel()

	inspector := Inspector{dependencies: inspectorDependencies{
		goos:   "linux",
		goarch: "amd64",
		probeSystem: func(string) (systemMetrics, error) {
			return systemMetrics{
				logicalCPUs:      4,
				totalMemoryBytes: 8 * 1024 * 1024 * 1024,
				totalDiskBytes:   100 * 1024 * 1024 * 1024,
				freeDiskBytes:    80 * 1024 * 1024 * 1024,
			}, nil
		},
		probeDataDir: func(string) error { return nil },
		probeKVM:     func(string) error { return errors.New("permission denied") },
		probeVersion: func(context.Context, string) (string, error) {
			return "1.14.0", nil
		},
		probeNetwork: func(context.Context) error { return nil },
		probeDocker: func(context.Context, DockerConfig) (dockerProbeResult, error) {
			return dockerProbeResult{Version: "29.7.1", Architecture: "amd64", OwnershipMode: "rootless"}, nil
		},
		probeBuilder: func(context.Context, DockerConfig, BuildInfo) (imageBuilderProbeResult, error) {
			return readyImageBuilderProbe(), nil
		},
		probeIdentity: func(context.Context, GitSSHConfig) (Readiness, string) {
			return ReadinessUnavailable, "fingerprint mismatch"
		},
	}}

	inventory := inspector.Inspect(context.Background(), validTestConfig(), readyHostBuild())
	if inventory.Ready || inventory.Capacity.Readiness != ReadinessUnavailable {
		t.Fatalf("expected unavailable inventory: %+v", inventory)
	}
	if !strings.Contains(inventory.Capacity.Detail, "exceeds 4 logical CPUs") {
		t.Fatalf("unexpected capacity detail: %q", inventory.Capacity.Detail)
	}
	if inventory.Dependencies.KVM.Readiness != ReadinessUnavailable || inventory.Dependencies.Firecracker.Version != "1.14.0" {
		t.Fatalf("unexpected dependency inventory: %+v", inventory.Dependencies)
	}
}

func TestInspectorRejectsMismatchedDockerBoundary(t *testing.T) {
	t.Parallel()

	config := validTestConfig()
	status := inspectDocker(context.Background(), func(context.Context, DockerConfig) (dockerProbeResult, error) {
		return dockerProbeResult{Version: "29.7.1", Architecture: "arm64", OwnershipMode: "desktop"}, nil
	}, *config.Docker)
	if status.Readiness != ReadinessUnavailable || !strings.Contains(status.Detail, "architecture arm64") {
		t.Fatalf("unexpected Docker mismatch: %+v", status)
	}
}

func TestNormalizeDockerArchitecture(t *testing.T) {
	t.Parallel()

	for input, expected := range map[string]string{"x86_64": "amd64", "amd64": "amd64", "aarch64": "arm64", "arm64": "arm64"} {
		if actual := normalizeDockerArchitecture(input); actual != expected {
			t.Fatalf("normalize %q: got %q, expected %q", input, actual, expected)
		}
	}
}

func TestAgentIdentityProbeSelectsExactFingerprint(t *testing.T) {
	t.Parallel()

	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(privateKey)
	if err != nil {
		t.Fatal(err)
	}
	keyring := agent.NewKeyring()
	if err := keyring.Add(agent.AddedKey{PrivateKey: privateKey, Comment: "tower"}); err != nil {
		t.Fatal(err)
	}
	directory := shortTempDir(t)
	socketPath := filepath.Join(directory, "agent.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	serveDone := make(chan error, 1)
	go func() {
		connection, acceptErr := listener.Accept()
		if acceptErr != nil {
			serveDone <- acceptErr
			return
		}
		serveDone <- agent.ServeAgent(keyring, connection)
	}()

	config := GitSSHConfig{
		Mode:                 "agent",
		AgentSocket:          socketPath,
		PublicKeyFingerprint: ssh.FingerprintSHA256(signer.PublicKey()),
		DisplayName:          "tower-github",
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	readiness, detail := probeAgentIdentity(ctx, config)
	if readiness != ReadinessReady {
		t.Fatalf("expected ready identity, got %s: %s", readiness, detail)
	}
	if err := <-serveDone; err != nil && !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
}

func readyHostBuild() BuildInfo {
	return BuildInfo{
		Name:    "nartctl-host",
		Version: "v0.3.0",
		Commit:  strings.Repeat("a", 40),
		OS:      "linux",
		Arch:    "amd64",
	}
}

func readyImageBuilderProbe() imageBuilderProbeResult {
	build := readyHostBuild()
	return imageBuilderProbeResult{
		Name:    "nartctl-image-builder",
		Version: build.Version,
		Commit:  build.Commit,
		OS:      "linux",
		Arch:    "amd64",
		ImageID: "sha256:" + strings.Repeat("b", 64),
	}
}
