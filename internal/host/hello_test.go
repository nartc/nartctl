package host

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadBootIDAndBuildHostHello(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "boot_id")
	if err := os.WriteFile(path, []byte("88888888-8888-4888-8888-888888888888\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	bootID, err := LoadBootID(path)
	if err != nil {
		t.Fatal(err)
	}
	config := validTestConfig()
	inventory := Inventory{
		Dependencies: DependencyInventory{
			KVM:           ComponentStatus{Readiness: ReadinessReady},
			Firecracker:   ComponentStatus{Readiness: ReadinessReady},
			Jailer:        ComponentStatus{Readiness: ReadinessReady},
			NetworkHelper: ComponentStatus{Readiness: ReadinessReady},
			Docker:        DockerStatus{Readiness: ReadinessReady},
			ImageBuilder:  ImageBuilderStatus{Readiness: ReadinessReady},
		},
		GitSSHIdentity: GitSSHIdentityStatus{
			DisplayName:          config.GitSSH.DisplayName,
			PublicKeyFingerprint: config.GitSSH.PublicKeyFingerprint,
			Readiness:            ReadinessNeedsOwnerUnlock,
		},
	}
	hello := NewHello(config, inventory, BuildInfo{Version: "v0.3.0"}, bootID)
	if string(hello.HostID) != config.Identity.HostID || hello.TailscaleNodeID != config.Identity.TailscaleNodeID {
		t.Fatalf("unexpected HostHello identity: %+v", hello)
	}
	if hello.BootID != bootID || hello.AgentVersion != "v0.3.0" || hello.Capacity.MaxVMs != 3 {
		t.Fatalf("unexpected HostHello runtime metadata: %+v", hello)
	}
	if !hello.Dependencies["kvm"] || !hello.Dependencies["firecracker"] || !hello.Dependencies["jailer"] || !hello.Dependencies["docker"] || !hello.Dependencies["image-builder"] || !hello.Dependencies["network-helper"] {
		t.Fatalf("unexpected HostHello dependencies: %+v", hello.Dependencies)
	}
}

func TestLoadBootIDRejectsNonV4UUID(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "boot_id")
	if err := os.WriteFile(path, []byte("not-a-boot-id\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadBootID(path); err == nil {
		t.Fatal("expected invalid Host boot ID to fail")
	}
}
