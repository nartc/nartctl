package firecracker

import (
	"context"

	"github.com/nartc/nartctl/internal/sandboxnetwork"
)

type NetworkConfig = sandboxnetwork.Config

// NetworkManager owns Host TAP and firewall lifecycle. Implementations must be
// idempotent because a cold boot can reuse retained Host network state.
type NetworkManager interface {
	Setup(context.Context, string, NetworkConfig) error
	Cleanup(context.Context, string, NetworkConfig) error
}

// NetworkForSandbox derives a stable platform-v1 network identity. Collisions
// are still rejected by the native manager before it changes Host state.
func NetworkForSandbox(sandboxID string) (NetworkConfig, error) {
	return sandboxnetwork.ForSandbox(sandboxID)
}

func networkBootArgs(config NetworkConfig) (string, error) {
	return sandboxnetwork.KernelBootArgs(config)
}

func validateNetworkConfig(config NetworkConfig) error {
	return sandboxnetwork.Validate(config)
}
