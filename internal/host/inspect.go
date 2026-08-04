package host

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

const (
	InventorySchemaVersion = 1
	DoctorSchemaVersion    = 1
	maxVersionOutputBytes  = 64 * 1024
	maxPrivateKeyBytes     = 1024 * 1024
	defaultProbeTimeout    = 5 * time.Second
)

type Readiness string

const (
	ReadinessReady            Readiness = "ready"
	ReadinessUnavailable      Readiness = "unavailable"
	ReadinessNeedsOwnerUnlock Readiness = "needs-owner-unlock"
)

type ComponentStatus struct {
	Readiness Readiness `json:"readiness"`
	Version   string    `json:"version,omitempty"`
	Detail    string    `json:"detail"`
}

type GitSSHIdentityStatus struct {
	DisplayName          string    `json:"displayName"`
	PublicKeyFingerprint string    `json:"publicKeyFingerprint"`
	Readiness            Readiness `json:"readiness"`
	Detail               string    `json:"detail"`
}

type CapacityInventory struct {
	Limits               CapacityConfig `json:"limits"`
	LogicalCPUs          uint64         `json:"logicalCpus"`
	TotalMemoryBytes     uint64         `json:"totalMemoryBytes"`
	AvailableMemoryBytes *uint64        `json:"availableMemoryBytes,omitempty"`
	Readiness            Readiness      `json:"readiness"`
	Detail               string         `json:"detail"`
}

type StorageInventory struct {
	TotalBytes        uint64    `json:"totalBytes"`
	FreeBytes         uint64    `json:"freeBytes"`
	LowFreeBytes      uint64    `json:"lowFreeBytes"`
	CriticalFreeBytes uint64    `json:"criticalFreeBytes"`
	Readiness         Readiness `json:"readiness"`
	Pressure          string    `json:"pressure"`
	Detail            string    `json:"detail"`
}

type DependencyInventory struct {
	KVM         ComponentStatus `json:"kvm"`
	Firecracker ComponentStatus `json:"firecracker"`
	Jailer      ComponentStatus `json:"jailer"`
}

type Inventory struct {
	SchemaVersion  int                  `json:"schemaVersion"`
	Name           string               `json:"name"`
	Runner         string               `json:"runner"`
	Platform       string               `json:"platform"`
	OS             string               `json:"os"`
	Arch           string               `json:"arch"`
	Ready          bool                 `json:"ready"`
	Capacity       CapacityInventory    `json:"capacity"`
	Storage        StorageInventory     `json:"storage"`
	Dependencies   DependencyInventory  `json:"dependencies"`
	GitSSHIdentity GitSSHIdentityStatus `json:"gitSshIdentity"`
}

type DoctorCheck struct {
	Name      string    `json:"name"`
	Readiness Readiness `json:"readiness"`
	Required  bool      `json:"required"`
	Detail    string    `json:"detail"`
}

type DoctorReport struct {
	SchemaVersion int           `json:"schemaVersion"`
	Healthy       bool          `json:"healthy"`
	Checks        []DoctorCheck `json:"checks"`
}

type systemMetrics struct {
	logicalCPUs          uint64
	totalMemoryBytes     uint64
	availableMemoryBytes *uint64
	totalDiskBytes       uint64
	freeDiskBytes        uint64
}

type inspectorDependencies struct {
	goos          string
	goarch        string
	probeSystem   func(string) (systemMetrics, error)
	probeDataDir  func(string) error
	probeKVM      func(string) error
	probeVersion  func(context.Context, string) (string, error)
	probeIdentity func(context.Context, GitSSHConfig) (Readiness, string)
}

type Inspector struct {
	dependencies inspectorDependencies
}

func NewInspector() Inspector {
	return Inspector{dependencies: inspectorDependencies{
		goos:          runtime.GOOS,
		goarch:        runtime.GOARCH,
		probeSystem:   probeSystemMetrics,
		probeDataDir:  probeDataDirectoryAccess,
		probeKVM:      probeKVMAccess,
		probeVersion:  probeExecutableVersion,
		probeIdentity: probeGitSSHIdentity,
	}}
}

func (inspector Inspector) Inspect(ctx context.Context, config Config) Inventory {
	dependencies := inspector.resolvedDependencies()
	inventory := Inventory{
		SchemaVersion: InventorySchemaVersion,
		Name:          config.Name,
		Runner:        config.Runner,
		Platform:      config.Platform,
		OS:            dependencies.goos,
		Arch:          dependencies.goarch,
		Capacity: CapacityInventory{
			Limits:    config.Capacity,
			Readiness: ReadinessUnavailable,
			Detail:    "system capacity has not been inspected",
		},
		Storage: StorageInventory{
			LowFreeBytes:      config.Storage.LowFreeBytes,
			CriticalFreeBytes: config.Storage.CriticalFreeBytes,
			Readiness:         ReadinessUnavailable,
			Pressure:          "unknown",
			Detail:            "storage has not been inspected",
		},
		Dependencies: DependencyInventory{
			KVM:         unavailableComponent("KVM has not been inspected"),
			Firecracker: unavailableComponent("Firecracker has not been inspected"),
			Jailer:      unavailableComponent("Jailer has not been inspected"),
		},
		GitSSHIdentity: GitSSHIdentityStatus{
			DisplayName:          config.GitSSH.DisplayName,
			PublicKeyFingerprint: config.GitSSH.PublicKeyFingerprint,
			Readiness:            ReadinessUnavailable,
			Detail:               "Git SSH identity has not been inspected",
		},
	}

	metrics, metricsErr := dependencies.probeSystem(config.Storage.DataDir)
	if metricsErr != nil {
		inventory.Capacity.Detail = "system metrics unavailable: " + metricsErr.Error()
		inventory.Storage.Detail = "storage metrics unavailable: " + metricsErr.Error()
	} else {
		inventory.Capacity.LogicalCPUs = metrics.logicalCPUs
		inventory.Capacity.TotalMemoryBytes = metrics.totalMemoryBytes
		inventory.Capacity.AvailableMemoryBytes = metrics.availableMemoryBytes
		inventory.Capacity.Readiness, inventory.Capacity.Detail = inspectCapacity(config.Capacity, metrics)
		inventory.Storage.TotalBytes = metrics.totalDiskBytes
		inventory.Storage.FreeBytes = metrics.freeDiskBytes
		inventory.Storage.Readiness, inventory.Storage.Pressure, inventory.Storage.Detail = inspectStorage(config.Capacity, config.Storage, metrics)
		if err := dependencies.probeDataDir(config.Storage.DataDir); err != nil {
			inventory.Storage.Readiness = ReadinessUnavailable
			inventory.Storage.Pressure = "inaccessible"
			inventory.Storage.Detail = "data directory read/write/traverse access failed: " + err.Error()
		}
	}

	if config.Runner == "firecracker" {
		if err := dependencies.probeKVM(config.Firecracker.KVMPath); err != nil {
			inventory.Dependencies.KVM = unavailableComponent("read/write KVM access failed: " + err.Error())
		} else {
			inventory.Dependencies.KVM = readyComponent("read/write KVM access verified", "")
		}
		inventory.Dependencies.Firecracker = inspectExecutable(ctx, dependencies.probeVersion, config.Firecracker.BinaryPath, "Firecracker", config.Firecracker.ExpectedVersion)
		inventory.Dependencies.Jailer = inspectExecutable(ctx, dependencies.probeVersion, config.Firecracker.JailerPath, "Jailer", config.Firecracker.ExpectedVersion)
	}

	inventory.GitSSHIdentity.Readiness, inventory.GitSSHIdentity.Detail = dependencies.probeIdentity(ctx, config.GitSSH)
	inventory.Ready = platformMatches(config.Platform, dependencies.goos, dependencies.goarch) &&
		inventory.Capacity.Readiness == ReadinessReady &&
		inventory.Storage.Readiness == ReadinessReady &&
		inventory.Dependencies.KVM.Readiness == ReadinessReady &&
		inventory.Dependencies.Firecracker.Readiness == ReadinessReady &&
		inventory.Dependencies.Jailer.Readiness == ReadinessReady
	return inventory
}

func (inspector Inspector) resolvedDependencies() inspectorDependencies {
	dependencies := inspector.dependencies
	if dependencies.goos == "" {
		dependencies.goos = runtime.GOOS
	}
	if dependencies.goarch == "" {
		dependencies.goarch = runtime.GOARCH
	}
	if dependencies.probeSystem == nil {
		dependencies.probeSystem = probeSystemMetrics
	}
	if dependencies.probeDataDir == nil {
		dependencies.probeDataDir = probeDataDirectoryAccess
	}
	if dependencies.probeKVM == nil {
		dependencies.probeKVM = probeKVMAccess
	}
	if dependencies.probeVersion == nil {
		dependencies.probeVersion = probeExecutableVersion
	}
	if dependencies.probeIdentity == nil {
		dependencies.probeIdentity = probeGitSSHIdentity
	}
	return dependencies
}

func (inventory Inventory) Doctor() DoctorReport {
	checks := []DoctorCheck{
		{Name: "platform", Readiness: readinessForBool(platformMatches(inventory.Platform, inventory.OS, inventory.Arch)), Required: true, Detail: fmt.Sprintf("configured %s; running %s/%s", inventory.Platform, inventory.OS, inventory.Arch)},
		{Name: "capacity", Readiness: inventory.Capacity.Readiness, Required: true, Detail: inventory.Capacity.Detail},
		{Name: "storage", Readiness: inventory.Storage.Readiness, Required: true, Detail: inventory.Storage.Detail},
		{Name: "kvm", Readiness: inventory.Dependencies.KVM.Readiness, Required: true, Detail: inventory.Dependencies.KVM.Detail},
		{Name: "firecracker", Readiness: inventory.Dependencies.Firecracker.Readiness, Required: true, Detail: inventory.Dependencies.Firecracker.Detail},
		{Name: "jailer", Readiness: inventory.Dependencies.Jailer.Readiness, Required: true, Detail: inventory.Dependencies.Jailer.Detail},
		{Name: "git-ssh-identity", Readiness: inventory.GitSSHIdentity.Readiness, Required: false, Detail: inventory.GitSSHIdentity.Detail},
	}
	healthy := true
	for _, check := range checks {
		if check.Readiness != ReadinessReady {
			healthy = false
		}
	}
	return DoctorReport{SchemaVersion: DoctorSchemaVersion, Healthy: healthy, Checks: checks}
}

func inspectCapacity(config CapacityConfig, metrics systemMetrics) (Readiness, string) {
	if metrics.logicalCPUs == 0 || metrics.totalMemoryBytes == 0 {
		return ReadinessUnavailable, "CPU or memory inventory is unavailable"
	}
	if config.MaxAllocatedVCPUs > metrics.logicalCPUs {
		return ReadinessUnavailable, fmt.Sprintf("configured vCPU limit %d exceeds %d logical CPUs", config.MaxAllocatedVCPUs, metrics.logicalCPUs)
	}
	configuredMemoryBytes, overflow := mebibytesToBytes(config.MaxAllocatedMemoryMiB)
	if overflow {
		return ReadinessUnavailable, "configured memory limit overflows bytes"
	}
	if configuredMemoryBytes > metrics.totalMemoryBytes {
		return ReadinessUnavailable, fmt.Sprintf("configured memory limit %d MiB exceeds installed memory", config.MaxAllocatedMemoryMiB)
	}
	return ReadinessReady, fmt.Sprintf("hard limits fit %d logical CPUs and %d bytes of memory", metrics.logicalCPUs, metrics.totalMemoryBytes)
}

func inspectStorage(capacity CapacityConfig, config StorageConfig, metrics systemMetrics) (Readiness, string, string) {
	if metrics.totalDiskBytes == 0 {
		return ReadinessUnavailable, "unknown", "filesystem capacity is unavailable"
	}
	maxAllocatedDiskBytes, overflow := gibibytesToBytes(capacity.MaxAllocatedDiskGiB)
	if overflow || maxAllocatedDiskBytes > metrics.totalDiskBytes || config.LowFreeBytes > metrics.totalDiskBytes-maxAllocatedDiskBytes {
		return ReadinessUnavailable, "misconfigured", "aggregate disk limit plus low watermark exceeds filesystem capacity"
	}
	switch {
	case metrics.freeDiskBytes <= config.CriticalFreeBytes:
		return ReadinessUnavailable, "critical", "free space is at or below the critical watermark"
	case metrics.freeDiskBytes <= config.LowFreeBytes:
		return ReadinessUnavailable, "low", "free space is at or below the low watermark"
	default:
		return ReadinessReady, "normal", "free space is above the low watermark"
	}
}

func inspectExecutable(ctx context.Context, probe func(context.Context, string) (string, error), path, name, expectedVersion string) ComponentStatus {
	version, err := probe(ctx, path)
	if err != nil {
		return unavailableComponent(name + " version probe failed: " + err.Error())
	}
	if version != expectedVersion {
		return ComponentStatus{Readiness: ReadinessUnavailable, Version: version, Detail: fmt.Sprintf("expected %s %s, found %s", name, expectedVersion, version)}
	}
	return readyComponent(name+" version matches the pinned prerequisite", version)
}

func platformMatches(platform, goos, goarch string) bool {
	switch platform {
	case "linux-amd64-firecracker-v1":
		return goos == "linux" && goarch == "amd64"
	case "darwin-arm64-vfkit-v1":
		return goos == "darwin" && goarch == "arm64"
	default:
		return false
	}
}

func probeKVMAccess(path string) error {
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	return file.Close()
}

func probeExecutableVersion(ctx context.Context, path string) (string, error) {
	probeCtx, cancel := context.WithTimeout(ctx, defaultProbeTimeout)
	defer cancel()
	command := exec.CommandContext(probeCtx, path, "--version")
	output := &boundedWriter{maximum: maxVersionOutputBytes}
	command.Stdout = output
	command.Stderr = output
	if err := command.Run(); err != nil {
		return "", fmt.Errorf("execute --version: %w: %s", err, strings.TrimSpace(output.String()))
	}
	if output.exceeded {
		return "", fmt.Errorf("version output exceeds %d bytes", maxVersionOutputBytes)
	}
	fields := strings.Fields(output.String())
	for index, field := range fields {
		if (field == "Firecracker" || field == "Jailer") && index+1 < len(fields) {
			return strings.TrimPrefix(fields[index+1], "v"), nil
		}
	}
	return "", fmt.Errorf("unrecognized version output %q", strings.TrimSpace(output.String()))
}

func probeGitSSHIdentity(ctx context.Context, config GitSSHConfig) (Readiness, string) {
	switch config.Mode {
	case "agent":
		return probeAgentIdentity(ctx, config)
	case "keyFile":
		return probeKeyFileIdentity(config)
	default:
		return ReadinessUnavailable, "unsupported Git SSH identity mode"
	}
}

func probeAgentIdentity(ctx context.Context, config GitSSHConfig) (Readiness, string) {
	dialer := net.Dialer{Timeout: defaultProbeTimeout}
	connection, err := dialer.DialContext(ctx, "unix", config.AgentSocket)
	if err != nil {
		return ReadinessNeedsOwnerUnlock, "configured owner SSH agent is unavailable"
	}
	defer connection.Close()
	_ = connection.SetDeadline(time.Now().Add(defaultProbeTimeout))
	keys, err := agent.NewClient(connection).List()
	if err != nil {
		return ReadinessNeedsOwnerUnlock, "configured owner SSH agent cannot list identities"
	}
	for _, key := range keys {
		publicKey, err := ssh.ParsePublicKey(key.Blob)
		if err != nil {
			continue
		}
		if ssh.FingerprintSHA256(publicKey) == config.PublicKeyFingerprint {
			return ReadinessReady, "pinned public identity is available from the configured agent"
		}
	}
	return ReadinessUnavailable, "configured agent does not expose the pinned public identity"
}

func probeKeyFileIdentity(config GitSSHConfig) (Readiness, string) {
	info, err := os.Lstat(config.KeyPath)
	if err != nil {
		return ReadinessUnavailable, "configured key file is unavailable"
	}
	if !info.Mode().IsRegular() {
		return ReadinessUnavailable, "configured key file is not a regular file"
	}
	if info.Mode().Perm()&0o077 != 0 {
		return ReadinessUnavailable, "configured key file permissions expose private material"
	}
	file, err := os.Open(config.KeyPath)
	if err != nil {
		return ReadinessUnavailable, "configured key file cannot be opened"
	}
	defer file.Close()
	contents, err := io.ReadAll(io.LimitReader(file, maxPrivateKeyBytes+1))
	if err != nil {
		return ReadinessUnavailable, "configured key file cannot be read"
	}
	if len(contents) > maxPrivateKeyBytes {
		return ReadinessUnavailable, "configured key file exceeds the size limit"
	}
	signer, err := ssh.ParsePrivateKey(contents)
	if err != nil {
		var passphraseMissing *ssh.PassphraseMissingError
		if errors.As(err, &passphraseMissing) {
			return ReadinessNeedsOwnerUnlock, "configured key file requires owner unlock"
		}
		return ReadinessUnavailable, "configured key file is not a supported SSH private key"
	}
	if ssh.FingerprintSHA256(signer.PublicKey()) != config.PublicKeyFingerprint {
		return ReadinessUnavailable, "configured key file does not match the pinned public fingerprint"
	}
	return ReadinessReady, "configured key file matches the pinned public identity"
}

func readyComponent(detail, version string) ComponentStatus {
	return ComponentStatus{Readiness: ReadinessReady, Version: version, Detail: detail}
}

func unavailableComponent(detail string) ComponentStatus {
	return ComponentStatus{Readiness: ReadinessUnavailable, Detail: detail}
}

func readinessForBool(value bool) Readiness {
	if value {
		return ReadinessReady
	}
	return ReadinessUnavailable
}

func mebibytesToBytes(value uint64) (uint64, bool) {
	const multiplier = uint64(1024 * 1024)
	if value > ^uint64(0)/multiplier {
		return 0, true
	}
	return value * multiplier, false
}

func gibibytesToBytes(value uint64) (uint64, bool) {
	const multiplier = uint64(1024 * 1024 * 1024)
	if value > ^uint64(0)/multiplier {
		return 0, true
	}
	return value * multiplier, false
}

type boundedWriter struct {
	buffer   bytes.Buffer
	maximum  int
	exceeded bool
}

func (writer *boundedWriter) Write(data []byte) (int, error) {
	originalLength := len(data)
	remaining := writer.maximum - writer.buffer.Len()
	if remaining <= 0 {
		writer.exceeded = true
		return originalLength, nil
	}
	if len(data) > remaining {
		writer.exceeded = true
		data = data[:remaining]
	}
	_, _ = writer.buffer.Write(data)
	return originalLength, nil
}

func (writer *boundedWriter) String() string {
	return writer.buffer.String()
}
