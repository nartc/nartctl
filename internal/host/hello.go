package host

import (
	"fmt"
	"os"
	"strings"

	"github.com/nartc/nartctl/internal/protocol"
)

const DefaultBootIDPath = "/proc/sys/kernel/random/boot_id"

func LoadBootID(path string) (protocol.RandomID, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read Host boot ID %q: %w", path, err)
	}
	value := strings.TrimSpace(string(contents))
	if !randomUUIDPattern.MatchString(value) {
		return "", fmt.Errorf("Host boot ID %q is not a random UUID v4", value)
	}
	return protocol.RandomID(value), nil
}

func NewHello(config Config, inventory Inventory, build BuildInfo, bootID protocol.RandomID) protocol.HostHello {
	return protocol.HostHello{
		Tag:             "HostHello",
		ProtocolVersion: protocol.Version,
		HostID:          protocol.RandomID(config.Identity.HostID),
		TailscaleNodeID: config.Identity.TailscaleNodeID,
		BootID:          bootID,
		AgentVersion:    build.Version,
		Platform:        config.Platform,
		Capacity: protocol.Capacity{
			MaxVMs:    config.Capacity.MaxVMs,
			ActiveVMs: 0,
		},
		Dependencies: map[string]bool{
			"docker":         inventory.Dependencies.Docker.Readiness == ReadinessReady,
			"firecracker":    inventory.Dependencies.Firecracker.Readiness == ReadinessReady,
			"image-builder":  inventory.Dependencies.ImageBuilder.Readiness == ReadinessReady,
			"jailer":         inventory.Dependencies.Jailer.Readiness == ReadinessReady,
			"kvm":            inventory.Dependencies.KVM.Readiness == ReadinessReady,
			"network-helper": inventory.Dependencies.NetworkHelper.Readiness == ReadinessReady,
		},
		GitSSHIdentity: protocol.GitSSHIdentity{
			DisplayName:          inventory.GitSSHIdentity.DisplayName,
			PublicKeyFingerprint: inventory.GitSSHIdentity.PublicKeyFingerprint,
			Readiness:            string(inventory.GitSSHIdentity.Readiness),
		},
		FirstAvailableSequence:   0,
		LastProducedSequence:     0,
		LastAcknowledgedSequence: 0,
	}
}
