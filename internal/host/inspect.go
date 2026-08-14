package host

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/nartc/nartctl/internal/networkhelper"
	"github.com/nartc/nartctl/internal/release"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

const (
	InventorySchemaVersion = 1
	DoctorSchemaVersion    = 1
	InstalledManifestPath  = "/opt/nartctl/current/install-manifest.json"
	maxVersionOutputBytes  = 64 * 1024
	maxPrivateKeyBytes     = 1024 * 1024
	defaultProbeTimeout    = 5 * time.Second
)

var dockerImageIDPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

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

type DockerStatus struct {
	Readiness     Readiness `json:"readiness"`
	Version       string    `json:"version,omitempty"`
	Architecture  string    `json:"architecture,omitempty"`
	OwnershipMode string    `json:"ownershipMode,omitempty"`
	Detail        string    `json:"detail"`
}

type ImageBuilderStatus struct {
	Readiness Readiness `json:"readiness"`
	Name      string    `json:"name,omitempty"`
	Version   string    `json:"version,omitempty"`
	Commit    string    `json:"commit,omitempty"`
	OS        string    `json:"os,omitempty"`
	Arch      string    `json:"arch,omitempty"`
	ImageID   string    `json:"imageId,omitempty"`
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
	KVM           ComponentStatus    `json:"kvm"`
	Firecracker   ComponentStatus    `json:"firecracker"`
	Jailer        ComponentStatus    `json:"jailer"`
	NetworkHelper ComponentStatus    `json:"networkHelper"`
	Docker        DockerStatus       `json:"docker"`
	ImageBuilder  ImageBuilderStatus `json:"imageBuilder"`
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
	probeNetwork  func(context.Context) error
	probeDocker   func(context.Context, DockerConfig) (dockerProbeResult, error)
	probeBuilder  func(context.Context, DockerConfig, BuildInfo) (imageBuilderProbeResult, error)
	probeIdentity func(context.Context, GitSSHConfig) (Readiness, string)
}

type dockerProbeResult struct {
	Version       string
	Architecture  string
	OwnershipMode string
}

type imageBuilderProbeResult struct {
	Name    string
	Version string
	Commit  string
	OS      string
	Arch    string
	ImageID string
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
		probeNetwork:  (networkhelper.Client{}).Probe,
		probeDocker:   probeDockerEngine,
		probeBuilder:  probeInstalledImageBuilder,
		probeIdentity: probeGitSSHIdentity,
	}}
}

func (inspector Inspector) Inspect(ctx context.Context, config Config, build BuildInfo) Inventory {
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
			KVM:           unavailableComponent("KVM has not been inspected"),
			Firecracker:   unavailableComponent("Firecracker has not been inspected"),
			Jailer:        unavailableComponent("Jailer has not been inspected"),
			NetworkHelper: unavailableComponent("network-helper has not been inspected"),
			Docker:        unavailableDocker("Docker has not been inspected"),
			ImageBuilder:  unavailableImageBuilder("image-builder has not been inspected"),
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
		if err := dependencies.probeNetwork(ctx); err != nil {
			inventory.Dependencies.NetworkHelper = unavailableComponent("privileged network-helper probe failed: " + err.Error())
		} else {
			inventory.Dependencies.NetworkHelper = readyComponent("privileged network-helper accepted the closed probe", "schema-v1")
		}
	}
	if config.Docker == nil {
		inventory.Dependencies.Docker = unavailableDocker("Docker is not configured")
	} else {
		inventory.Dependencies.Docker = inspectDocker(ctx, dependencies.probeDocker, *config.Docker)
		if inventory.Dependencies.Docker.Readiness == ReadinessReady {
			inventory.Dependencies.ImageBuilder = inspectImageBuilder(ctx, dependencies.probeBuilder, *config.Docker, build)
		} else {
			inventory.Dependencies.ImageBuilder = unavailableImageBuilder("image-builder inspection requires the configured Docker engine")
		}
	}

	inventory.GitSSHIdentity.Readiness, inventory.GitSSHIdentity.Detail = dependencies.probeIdentity(ctx, config.GitSSH)
	inventory.Ready = platformMatches(config.Platform, dependencies.goos, dependencies.goarch) &&
		inventory.Capacity.Readiness == ReadinessReady &&
		inventory.Storage.Readiness == ReadinessReady &&
		inventory.Dependencies.KVM.Readiness == ReadinessReady &&
		inventory.Dependencies.Firecracker.Readiness == ReadinessReady &&
		inventory.Dependencies.Jailer.Readiness == ReadinessReady &&
		inventory.Dependencies.NetworkHelper.Readiness == ReadinessReady &&
		inventory.Dependencies.Docker.Readiness == ReadinessReady &&
		inventory.Dependencies.ImageBuilder.Readiness == ReadinessReady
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
	if dependencies.probeNetwork == nil {
		dependencies.probeNetwork = (networkhelper.Client{}).Probe
	}
	if dependencies.probeDocker == nil {
		dependencies.probeDocker = probeDockerEngine
	}
	if dependencies.probeBuilder == nil {
		dependencies.probeBuilder = probeInstalledImageBuilder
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
		{Name: "network-helper", Readiness: inventory.Dependencies.NetworkHelper.Readiness, Required: true, Detail: inventory.Dependencies.NetworkHelper.Detail},
		{Name: "docker", Readiness: inventory.Dependencies.Docker.Readiness, Required: true, Detail: inventory.Dependencies.Docker.Detail},
		{Name: "image-builder", Readiness: inventory.Dependencies.ImageBuilder.Readiness, Required: true, Detail: inventory.Dependencies.ImageBuilder.Detail},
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

func inspectDocker(ctx context.Context, probe func(context.Context, DockerConfig) (dockerProbeResult, error), config DockerConfig) DockerStatus {
	result, err := probe(ctx, config)
	if err != nil {
		return unavailableDocker("Docker engine probe failed: " + err.Error())
	}
	status := DockerStatus{
		Version:       result.Version,
		Architecture:  result.Architecture,
		OwnershipMode: result.OwnershipMode,
	}
	if result.Architecture != config.ExpectedArchitecture {
		status.Readiness = ReadinessUnavailable
		status.Detail = fmt.Sprintf("Docker engine architecture %s does not match expected %s", result.Architecture, config.ExpectedArchitecture)
		return status
	}
	if result.OwnershipMode != config.OwnershipMode {
		status.Readiness = ReadinessUnavailable
		status.Detail = fmt.Sprintf("Docker engine ownership mode %s does not match expected %s", result.OwnershipMode, config.OwnershipMode)
		return status
	}
	status.Readiness = ReadinessReady
	status.Detail = fmt.Sprintf("Docker %s is available as %s on %s", result.Version, result.OwnershipMode, result.Architecture)
	return status
}

func inspectImageBuilder(
	ctx context.Context,
	probe func(context.Context, DockerConfig, BuildInfo) (imageBuilderProbeResult, error),
	config DockerConfig,
	build BuildInfo,
) ImageBuilderStatus {
	result, err := probe(ctx, config, build)
	if err != nil {
		return unavailableImageBuilder("installed image-builder probe failed: " + err.Error())
	}
	return ImageBuilderStatus{
		Readiness: ReadinessReady,
		Name:      result.Name,
		Version:   result.Version,
		Commit:    result.Commit,
		OS:        result.OS,
		Arch:      result.Arch,
		ImageID:   result.ImageID,
		Detail:    "installed image-builder identity matches the active Host release",
	}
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

func probeDockerEngine(ctx context.Context, config DockerConfig) (dockerProbeResult, error) {
	probeCtx, cancel := context.WithTimeout(ctx, defaultProbeTimeout)
	defer cancel()
	format := `{"version":{{json .ServerVersion}},"operatingSystem":{{json .OperatingSystem}},"architecture":{{json .Architecture}},"securityOptions":{{json .SecurityOptions}}}`
	command := exec.CommandContext(probeCtx, config.BinaryPath, "--host", config.Host, "info", "--format", format)
	output := &boundedWriter{maximum: maxVersionOutputBytes}
	command.Stdout = output
	command.Stderr = output
	if err := command.Run(); err != nil {
		return dockerProbeResult{}, fmt.Errorf("execute Docker info: %w: %s", err, strings.TrimSpace(output.String()))
	}
	if output.exceeded {
		return dockerProbeResult{}, fmt.Errorf("Docker info output exceeds %d bytes", maxVersionOutputBytes)
	}
	var info struct {
		Version         string   `json:"version"`
		OperatingSystem string   `json:"operatingSystem"`
		Architecture    string   `json:"architecture"`
		SecurityOptions []string `json:"securityOptions"`
	}
	decoder := json.NewDecoder(strings.NewReader(output.String()))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&info); err != nil {
		return dockerProbeResult{}, fmt.Errorf("decode Docker info: %w", err)
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return dockerProbeResult{}, fmt.Errorf("decode Docker info: %w", err)
	}
	architecture := normalizeDockerArchitecture(info.Architecture)
	if info.Version == "" || architecture == "" {
		return dockerProbeResult{}, errors.New("Docker info omitted its version or architecture")
	}
	ownershipMode := "rootful"
	for _, option := range info.SecurityOptions {
		if option == "name=rootless" || option == "rootless" {
			ownershipMode = "rootless"
			break
		}
	}
	if ownershipMode == "rootful" && strings.Contains(strings.ToLower(info.OperatingSystem), "docker desktop") {
		ownershipMode = "desktop"
	}
	return dockerProbeResult{Version: info.Version, Architecture: architecture, OwnershipMode: ownershipMode}, nil
}

func probeInstalledImageBuilder(ctx context.Context, config DockerConfig, build BuildInfo) (imageBuilderProbeResult, error) {
	file, err := os.Open(InstalledManifestPath)
	if err != nil {
		return imageBuilderProbeResult{}, fmt.Errorf("open installed release manifest: %w", err)
	}
	defer file.Close()
	contents, err := io.ReadAll(io.LimitReader(file, maxVersionOutputBytes+1))
	if err != nil {
		return imageBuilderProbeResult{}, fmt.Errorf("read installed release manifest: %w", err)
	}
	if len(contents) > maxVersionOutputBytes {
		return imageBuilderProbeResult{}, fmt.Errorf("installed release manifest exceeds %d bytes", maxVersionOutputBytes)
	}
	var manifest struct {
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
	decoder := json.NewDecoder(bytes.NewReader(contents))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return imageBuilderProbeResult{}, fmt.Errorf("decode installed release manifest: %w", err)
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return imageBuilderProbeResult{}, fmt.Errorf("decode installed release manifest: %w", err)
	}
	if err := validateInstalledReleaseManifestSchema(manifest.SchemaVersion); err != nil {
		return imageBuilderProbeResult{}, err
	}
	if manifest.Tag != build.Version || manifest.Commit != build.Commit {
		return imageBuilderProbeResult{}, errors.New("installed release manifest does not match the running Host build")
	}
	if !dockerImageIDPattern.MatchString(manifest.BuilderImageID) {
		return imageBuilderProbeResult{}, errors.New("installed release manifest has an invalid image-builder ID")
	}

	probeCtx, cancel := context.WithTimeout(ctx, defaultProbeTimeout)
	defer cancel()
	format := `{"id":{{json .Id}},"labels":{{json (index .Config "Labels")}}}`
	command := exec.CommandContext(
		probeCtx,
		config.BinaryPath,
		"--host",
		config.Host,
		"image",
		"inspect",
		"--format",
		format,
		manifest.BuilderImageID,
	)
	output := &boundedWriter{maximum: maxVersionOutputBytes}
	command.Stdout = output
	command.Stderr = output
	if err := command.Run(); err != nil {
		return imageBuilderProbeResult{}, fmt.Errorf("inspect installed image-builder: %w: %s", err, strings.TrimSpace(output.String()))
	}
	if output.exceeded {
		return imageBuilderProbeResult{}, fmt.Errorf("image-builder inspection exceeds %d bytes", maxVersionOutputBytes)
	}
	var image struct {
		ID     string            `json:"id"`
		Labels map[string]string `json:"labels"`
	}
	decoder = json.NewDecoder(strings.NewReader(output.String()))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&image); err != nil {
		return imageBuilderProbeResult{}, fmt.Errorf("decode image-builder inspection: %w", err)
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return imageBuilderProbeResult{}, fmt.Errorf("decode image-builder inspection: %w", err)
	}
	expected := imageBuilderProbeResult{
		Name:    "nartctl-image-builder",
		Version: build.Version,
		Commit:  build.Commit,
		OS:      "linux",
		Arch:    config.ExpectedArchitecture,
		ImageID: manifest.BuilderImageID,
	}
	if image.ID != expected.ImageID {
		return imageBuilderProbeResult{}, errors.New("Docker returned a different installed image-builder ID")
	}
	expectedLabels := map[string]string{
		"org.nartctl.format":  "nartctl-image-builder-v1",
		"org.nartctl.name":    expected.Name,
		"org.nartctl.version": expected.Version,
		"org.nartctl.commit":  expected.Commit,
		"org.nartctl.os":      expected.OS,
		"org.nartctl.arch":    expected.Arch,
	}
	if len(image.Labels) != len(expectedLabels) {
		return imageBuilderProbeResult{}, errors.New("installed image-builder has an unexpected label set")
	}
	for name, value := range expectedLabels {
		if image.Labels[name] != value {
			return imageBuilderProbeResult{}, fmt.Errorf("installed image-builder label %q does not match the active Host release", name)
		}
	}
	return expected, nil
}

func validateInstalledReleaseManifestSchema(schemaVersion int) error {
	if schemaVersion != release.InstallManifestSchemaVersion {
		return fmt.Errorf(
			"installed release manifest schema is %d, expected %d",
			schemaVersion,
			release.InstallManifestSchemaVersion,
		)
	}
	return nil
}

func normalizeDockerArchitecture(architecture string) string {
	switch strings.ToLower(strings.TrimSpace(architecture)) {
	case "amd64", "x86_64":
		return "amd64"
	case "arm64", "aarch64":
		return "arm64"
	default:
		return strings.ToLower(strings.TrimSpace(architecture))
	}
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

func unavailableDocker(detail string) DockerStatus {
	return DockerStatus{Readiness: ReadinessUnavailable, Detail: detail}
}

func unavailableImageBuilder(detail string) ImageBuilderStatus {
	return ImageBuilderStatus{Readiness: ReadinessUnavailable, Detail: detail}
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
