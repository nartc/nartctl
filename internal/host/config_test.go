package host

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const validConfigYAML = `schemaVersion: 1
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
docker:
  binaryPath: /usr/bin/docker
  host: unix:///run/user/967/docker.sock
  ownershipMode: rootless
  expectedArchitecture: amd64
firecracker:
  binaryPath: /usr/local/bin/firecracker
  jailerPath: /usr/local/bin/jailer
  kvmPath: /dev/kvm
  expectedVersion: 1.15.1
onePassword:
  enabled: true
gitSsh:
  mode: agent
  agentSocket: /run/nartctl-owner-agent/tower-github.sock
  publicKeyFingerprint: SHA256:ObbPAfnyeZVtpl5yRXp/5gZ5x1Q6EksAvlU5zxQyVo0
  displayName: tower-github
`

func TestLoadConfigStrictlyDecodesProductionShape(t *testing.T) {
	t.Parallel()

	path := writeConfigFixture(t, validConfigYAML, 0o640)
	config, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if config.Name != "tower" || config.Runner != "firecracker" || config.Capacity.MaxAllocatedVCPUs != 6 {
		t.Fatalf("unexpected config: %+v", config)
	}
	if config.Identity.HostID != "bcb79378-96ae-4ad0-a7b7-2801e234b6c4" || config.Controller.TailscaleNodeID != "nibEFqbuvF11CNTRL" {
		t.Fatalf("unexpected session identity config: %+v", config)
	}
	if config.GitSSH.AgentSocket != "/run/nartctl-owner-agent/tower-github.sock" {
		t.Fatalf("unexpected agent socket: %q", config.GitSSH.AgentSocket)
	}
}

func TestTowerDeploymentConfigMatchesStrictSchema(t *testing.T) {
	t.Parallel()

	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test source path")
	}
	path := filepath.Join(filepath.Dir(currentFile), "..", "..", "deploy", "hosts", "tower", "host.yaml")
	config, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if config.Name != "tower" || config.GitSSH.PublicKeyFingerprint != "SHA256:ObbPAfnyeZVtpl5yRXp/5gZ5x1Q6EksAvlU5zxQyVo0" {
		t.Fatalf("unexpected Tower deployment config: %+v", config)
	}
	if config.Capacity.MaxVMs != 3 ||
		config.Capacity.DefaultVCPUs*config.Capacity.MaxVMs > config.Capacity.MaxAllocatedVCPUs ||
		config.Capacity.DefaultMemoryMiB*config.Capacity.MaxVMs > config.Capacity.MaxAllocatedMemoryMiB ||
		config.Capacity.DefaultDiskGiB*config.Capacity.MaxVMs > config.Capacity.MaxAllocatedDiskGiB {
		t.Fatalf("Tower must admit three default-size VMs: %+v", config.Capacity)
	}
	if config.Docker == nil ||
		config.Docker.BinaryPath != "/usr/bin/docker" ||
		config.Docker.Host != "unix:///run/user/967/docker.sock" ||
		config.Docker.OwnershipMode != "rootless" ||
		config.Docker.ExpectedArchitecture != "amd64" {
		t.Fatalf("unexpected Tower Docker configuration: %+v", config.Docker)
	}
	if config.GitSSH.AgentSocket != "/run/nartctl-owner-agent/tower-github.sock" {
		t.Fatalf("Tower must use the filtered owner-agent bridge: %+v", config.GitSSH)
	}
}

func TestLoadConfigRejectsUnknownFields(t *testing.T) {
	t.Parallel()

	path := writeConfigFixture(t, validConfigYAML+"unknown: true\n", 0o640)
	_, err := LoadConfig(path)
	if err == nil || !strings.Contains(err.Error(), "field unknown not found") {
		t.Fatalf("expected unknown-field rejection, got %v", err)
	}
}

func TestLoadConfigAcceptsRootlessDockerForFirecracker(t *testing.T) {
	t.Parallel()

	path := writeConfigFixture(t, validConfigYAML, 0o600)
	config, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if config.Docker == nil || config.Docker.OwnershipMode != "rootless" || config.Docker.ExpectedArchitecture != "amd64" {
		t.Fatalf("unexpected Docker configuration: %+v", config.Docker)
	}
}

func TestLoadConfigRejectsDesktopDockerForFirecracker(t *testing.T) {
	t.Parallel()

	path := writeConfigFixture(t, strings.Replace(validConfigYAML, "ownershipMode: rootless", "ownershipMode: desktop", 1), 0o600)
	if _, err := LoadConfig(path); err == nil || !strings.Contains(err.Error(), "rootless Docker") {
		t.Fatalf("unexpected Docker ownership result: %v", err)
	}
}

func TestLoadConfigRejectsMultipleDocuments(t *testing.T) {
	t.Parallel()

	path := writeConfigFixture(t, validConfigYAML+"---\nname: second\n", 0o640)
	_, err := LoadConfig(path)
	if err == nil || !strings.Contains(err.Error(), "multiple YAML documents") {
		t.Fatalf("expected multiple-document rejection, got %v", err)
	}
}

func TestLoadConfigRejectsAliases(t *testing.T) {
	t.Parallel()

	contents := strings.Replace(validConfigYAML, "name: tower", "name: &host tower", 1)
	contents = strings.Replace(contents, "displayName: tower-github", "displayName: *host", 1)
	path := writeConfigFixture(t, contents, 0o640)
	_, err := LoadConfig(path)
	if err == nil || !strings.Contains(err.Error(), "YAML aliases are not allowed") {
		t.Fatalf("expected YAML-alias rejection, got %v", err)
	}
}

func TestLoadConfigRejectsWritableConfig(t *testing.T) {
	t.Parallel()

	path := writeConfigFixture(t, validConfigYAML, 0o660)
	_, err := LoadConfig(path)
	if err == nil || !strings.Contains(err.Error(), "group- or world-writable") {
		t.Fatalf("expected writable-config rejection, got %v", err)
	}
}

func TestConfigRejectsResourceLimitsThatExceedTheirParentLimit(t *testing.T) {
	t.Parallel()

	config := validTestConfig()
	config.Capacity.MaxPerVMVCPUs = config.Capacity.MaxAllocatedVCPUs + 1
	if err := config.Validate(); err == nil || !strings.Contains(err.Error(), "maxPerVMVCPUs") {
		t.Fatalf("expected per-VM vCPU rejection, got %v", err)
	}

	config = validTestConfig()
	config.Storage.LowFreeBytes = config.Storage.CriticalFreeBytes
	if err := config.Validate(); err == nil || !strings.Contains(err.Error(), "lowFreeBytes") {
		t.Fatalf("expected watermark rejection, got %v", err)
	}
}

func writeConfigFixture(t *testing.T, contents string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "host.yaml")
	if err := os.WriteFile(path, []byte(contents), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func shortTempDir(t *testing.T) string {
	t.Helper()
	directory, err := os.MkdirTemp("/tmp", "nh-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(directory); err != nil {
			t.Errorf("remove temporary directory: %v", err)
		}
	})
	return directory
}

func validTestConfig() Config {
	return Config{
		SchemaVersion: ConfigSchemaVersion,
		Name:          "tower",
		Runner:        "firecracker",
		Platform:      "linux-amd64-firecracker-v1",
		Identity: IdentityConfig{
			HostID:          "bcb79378-96ae-4ad0-a7b7-2801e234b6c4",
			TailscaleNodeID: "ntj8rNnjLK11CNTRL",
		},
		Controller: ControllerConfig{
			SessionURL:      "ws://m5.tail51915a.ts.net:7443/v1/host-session",
			TailscaleNodeID: "nibEFqbuvF11CNTRL",
		},
		Capacity: CapacityConfig{
			MaxVMs:                3,
			MaxImageBuilders:      1,
			MaxAllocatedVCPUs:     6,
			MaxAllocatedMemoryMiB: 10240,
			MaxAllocatedDiskGiB:   128,
			MaxPerVMVCPUs:         4,
			MaxPerVMMemoryMiB:     8192,
			MaxPerVMDiskGiB:       64,
			DefaultVCPUs:          2,
			DefaultMemoryMiB:      3072,
			DefaultDiskGiB:        32,
		},
		Storage: StorageConfig{
			DataDir:           "/var/lib/nartctl",
			LowFreeBytes:      40 * 1024 * 1024 * 1024,
			CriticalFreeBytes: 20 * 1024 * 1024 * 1024,
		},
		Docker: &DockerConfig{
			BinaryPath:           "/usr/bin/docker",
			Host:                 "unix:///run/user/967/docker.sock",
			OwnershipMode:        "rootless",
			ExpectedArchitecture: "amd64",
		},
		Firecracker: FirecrackerConfig{
			BinaryPath:      "/usr/local/bin/firecracker",
			JailerPath:      "/usr/local/bin/jailer",
			KVMPath:         "/dev/kvm",
			ExpectedVersion: "1.15.1",
		},
		OnePassword: OnePasswordConfig{Enabled: true},
		GitSSH: GitSSHConfig{
			Mode:                 "agent",
			AgentSocket:          "/run/nartctl-owner-agent/tower-github.sock",
			PublicKeyFingerprint: "SHA256:ObbPAfnyeZVtpl5yRXp/5gZ5x1Q6EksAvlU5zxQyVo0",
			DisplayName:          "tower-github",
		},
	}
}
