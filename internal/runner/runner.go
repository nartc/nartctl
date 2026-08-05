// Package runner defines the platform-neutral VM and image-disk seams owned by
// the Host agent.
package runner

import "context"

// SandboxSpec contains only the native inputs required to boot one VM. Higher
// level WorkOrder and Template policy remains outside runner implementations.
type SandboxSpec struct {
	ID              string `json:"id"`
	KernelImagePath string `json:"kernelImagePath"`
	DiskPath        string `json:"diskPath"`
	BootArgs        string `json:"bootArgs"`
	VCPUCount       int    `json:"vcpuCount"`
	MemoryMiB       int    `json:"memoryMiB"`
	GuestCID        uint32 `json:"guestCid"`
	GuestPort       uint32 `json:"guestPort"`
}

type RuntimeState string

const (
	RuntimeAbsent  RuntimeState = "absent"
	RuntimeRunning RuntimeState = "running"
	RuntimeStopped RuntimeState = "stopped"
)

// ProcessIdentity prevents a recycled PID from being mistaken for the VMM that
// nartctl originally launched.
type ProcessIdentity struct {
	PID            int    `json:"pid"`
	StartTimeTicks uint64 `json:"startTimeTicks"`
	ExecutablePath string `json:"executablePath"`
}

type Observation struct {
	SandboxID string           `json:"sandboxId"`
	State     RuntimeState     `json:"state"`
	Process   *ProcessIdentity `json:"process,omitempty"`
	Reason    string           `json:"reason"`
}

// PlatformRuntime is the deliberately narrow native VM lifecycle contract.
// Snapshot-backed park/resume will extend this seam after cold boot is proven.
type PlatformRuntime interface {
	Create(context.Context, SandboxSpec) (Observation, error)
	Observe(context.Context, string) (Observation, error)
	ColdBoot(context.Context, SandboxSpec) (Observation, error)
	Destroy(context.Context, string) error
}

// ImageDiskBackend creates a writable Sandbox disk whose lifetime is
// independent from its prepared image source.
type ImageDiskBackend interface {
	Clone(context.Context, string, string) error
}
