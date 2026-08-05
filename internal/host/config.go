package host

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	ConfigSchemaVersion = 1
	MaxConfigBytes      = 1024 * 1024
)

var (
	hostNamePattern        = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)
	randomUUIDPattern      = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	sshFingerprintPattern  = regexp.MustCompile(`^SHA256:[A-Za-z0-9+/]{43}=$|^SHA256:[A-Za-z0-9+/]{43}$`)
	firecrackerVersionExpr = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
)

type Config struct {
	SchemaVersion int               `json:"schemaVersion" yaml:"schemaVersion"`
	Name          string            `json:"name" yaml:"name"`
	Runner        string            `json:"runner" yaml:"runner"`
	Platform      string            `json:"platform" yaml:"platform"`
	Identity      IdentityConfig    `json:"identity" yaml:"identity"`
	Controller    ControllerConfig  `json:"controller" yaml:"controller"`
	Capacity      CapacityConfig    `json:"capacity" yaml:"capacity"`
	Storage       StorageConfig     `json:"storage" yaml:"storage"`
	Docker        *DockerConfig     `json:"docker,omitempty" yaml:"docker,omitempty"`
	Firecracker   FirecrackerConfig `json:"firecracker" yaml:"firecracker"`
	OnePassword   OnePasswordConfig `json:"onePassword" yaml:"onePassword"`
	GitSSH        GitSSHConfig      `json:"gitSsh" yaml:"gitSsh"`
}

type IdentityConfig struct {
	HostID          string `json:"hostId" yaml:"hostId"`
	TailscaleNodeID string `json:"tailscaleNodeId" yaml:"tailscaleNodeId"`
}

type ControllerConfig struct {
	SessionURL      string `json:"sessionUrl" yaml:"sessionUrl"`
	TailscaleNodeID string `json:"tailscaleNodeId" yaml:"tailscaleNodeId"`
}

type CapacityConfig struct {
	MaxVMs                uint64 `json:"maxVms" yaml:"maxVMs"`
	MaxImageBuilders      uint64 `json:"maxImageBuilders" yaml:"maxImageBuilders"`
	MaxAllocatedVCPUs     uint64 `json:"maxAllocatedVcpus" yaml:"maxAllocatedVCPUs"`
	MaxAllocatedMemoryMiB uint64 `json:"maxAllocatedMemoryMiB" yaml:"maxAllocatedMemoryMiB"`
	MaxAllocatedDiskGiB   uint64 `json:"maxAllocatedDiskGiB" yaml:"maxAllocatedDiskGiB"`
	MaxPerVMVCPUs         uint64 `json:"maxPerVmVcpus" yaml:"maxPerVMVCPUs"`
	MaxPerVMMemoryMiB     uint64 `json:"maxPerVmMemoryMiB" yaml:"maxPerVMMemoryMiB"`
	MaxPerVMDiskGiB       uint64 `json:"maxPerVmDiskGiB" yaml:"maxPerVMDiskGiB"`
	DefaultVCPUs          uint64 `json:"defaultVcpus" yaml:"defaultVCPUs"`
	DefaultMemoryMiB      uint64 `json:"defaultMemoryMiB" yaml:"defaultMemoryMiB"`
	DefaultDiskGiB        uint64 `json:"defaultDiskGiB" yaml:"defaultDiskGiB"`
}

type StorageConfig struct {
	DataDir           string `json:"dataDir" yaml:"dataDir"`
	LowFreeBytes      uint64 `json:"lowFreeBytes" yaml:"lowFreeBytes"`
	CriticalFreeBytes uint64 `json:"criticalFreeBytes" yaml:"criticalFreeBytes"`
}

type DockerConfig struct {
	BinaryPath           string `json:"binaryPath" yaml:"binaryPath"`
	Host                 string `json:"host" yaml:"host"`
	OwnershipMode        string `json:"ownershipMode" yaml:"ownershipMode"`
	ExpectedArchitecture string `json:"expectedArchitecture" yaml:"expectedArchitecture"`
}

type FirecrackerConfig struct {
	BinaryPath      string `json:"binaryPath" yaml:"binaryPath"`
	JailerPath      string `json:"jailerPath" yaml:"jailerPath"`
	KVMPath         string `json:"kvmPath" yaml:"kvmPath"`
	ExpectedVersion string `json:"expectedVersion" yaml:"expectedVersion"`
}

type OnePasswordConfig struct {
	Enabled bool `json:"enabled" yaml:"enabled"`
}

type GitSSHConfig struct {
	Mode                 string `json:"mode" yaml:"mode"`
	AgentSocket          string `json:"-" yaml:"agentSocket"`
	KeyPath              string `json:"-" yaml:"keyPath"`
	PublicKeyFingerprint string `json:"publicKeyFingerprint" yaml:"publicKeyFingerprint"`
	DisplayName          string `json:"displayName" yaml:"displayName"`
}

func LoadConfig(path string) (Config, error) {
	if path == "" {
		return Config{}, errors.New("Host configuration path is empty")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return Config{}, fmt.Errorf("inspect Host configuration %q: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return Config{}, fmt.Errorf("Host configuration %q is not a regular file", path)
	}
	if info.Mode().Perm()&0o022 != 0 {
		return Config{}, fmt.Errorf("Host configuration %q is group- or world-writable", path)
	}
	file, err := os.Open(path)
	if err != nil {
		return Config{}, fmt.Errorf("open Host configuration %q: %w", path, err)
	}
	defer file.Close()
	contents, err := io.ReadAll(io.LimitReader(file, MaxConfigBytes+1))
	if err != nil {
		return Config{}, fmt.Errorf("read Host configuration %q: %w", path, err)
	}
	if len(contents) > MaxConfigBytes {
		return Config{}, fmt.Errorf("Host configuration %q exceeds %d bytes", path, MaxConfigBytes)
	}
	if err := rejectYAMLAliases(contents); err != nil {
		return Config{}, fmt.Errorf("decode Host configuration %q: %w", path, err)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(contents))
	decoder.KnownFields(true)
	var config Config
	if err := decoder.Decode(&config); err != nil {
		return Config{}, fmt.Errorf("decode Host configuration %q: %w", path, err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err != nil {
			return Config{}, fmt.Errorf("decode Host configuration %q: %w", path, err)
		}
		return Config{}, fmt.Errorf("decode Host configuration %q: multiple YAML documents are not allowed", path)
	}
	if err := config.Validate(); err != nil {
		return Config{}, fmt.Errorf("validate Host configuration %q: %w", path, err)
	}
	return config, nil
}

func (config Config) Validate() error {
	if config.SchemaVersion != ConfigSchemaVersion {
		return fmt.Errorf("unsupported schemaVersion %d", config.SchemaVersion)
	}
	if !hostNamePattern.MatchString(config.Name) {
		return fmt.Errorf("name %q must be a lowercase DNS-style label", config.Name)
	}
	switch config.Runner {
	case "firecracker":
		if config.Platform != "linux-amd64-firecracker-v1" {
			return fmt.Errorf("runner firecracker requires platform linux-amd64-firecracker-v1, got %q", config.Platform)
		}
	case "vfkit":
		if config.Platform != "darwin-arm64-vfkit-v1" {
			return fmt.Errorf("runner vfkit requires platform darwin-arm64-vfkit-v1, got %q", config.Platform)
		}
	default:
		return fmt.Errorf("unsupported runner %q", config.Runner)
	}
	if err := config.Identity.validate(); err != nil {
		return fmt.Errorf("identity: %w", err)
	}
	if err := config.Controller.validate(); err != nil {
		return fmt.Errorf("controller: %w", err)
	}
	if err := config.Capacity.validate(); err != nil {
		return fmt.Errorf("capacity: %w", err)
	}
	if err := config.Storage.validate(); err != nil {
		return fmt.Errorf("storage: %w", err)
	}
	if config.Docker != nil {
		if err := config.Docker.validate(config.Runner); err != nil {
			return fmt.Errorf("docker: %w", err)
		}
	}
	if config.Runner == "firecracker" {
		if err := config.Firecracker.validate(); err != nil {
			return fmt.Errorf("firecracker: %w", err)
		}
	}
	if err := config.GitSSH.validate(); err != nil {
		return fmt.Errorf("gitSsh: %w", err)
	}
	return nil
}

func (config IdentityConfig) validate() error {
	if !randomUUIDPattern.MatchString(config.HostID) {
		return fmt.Errorf("hostId %q must be a random UUID v4", config.HostID)
	}
	if strings.TrimSpace(config.TailscaleNodeID) == "" {
		return errors.New("tailscaleNodeId is empty")
	}
	return nil
}

func (config ControllerConfig) validate() error {
	if strings.TrimSpace(config.TailscaleNodeID) == "" {
		return errors.New("tailscaleNodeId is empty")
	}
	parsed, err := url.Parse(config.SessionURL)
	if err != nil {
		return fmt.Errorf("sessionUrl %q is invalid: %w", config.SessionURL, err)
	}
	if parsed.Scheme != "ws" && parsed.Scheme != "wss" {
		return fmt.Errorf("sessionUrl %q must use ws or wss", config.SessionURL)
	}
	if parsed.Host == "" {
		return fmt.Errorf("sessionUrl %q has no host", config.SessionURL)
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("sessionUrl %q cannot contain credentials, query, or fragment", config.SessionURL)
	}
	if parsed.Path != "/v1/host-session" {
		return fmt.Errorf("sessionUrl %q must use /v1/host-session", config.SessionURL)
	}
	return nil
}

func (config CapacityConfig) validate() error {
	values := []struct {
		name  string
		value uint64
	}{
		{"maxVMs", config.MaxVMs},
		{"maxImageBuilders", config.MaxImageBuilders},
		{"maxAllocatedVCPUs", config.MaxAllocatedVCPUs},
		{"maxAllocatedMemoryMiB", config.MaxAllocatedMemoryMiB},
		{"maxAllocatedDiskGiB", config.MaxAllocatedDiskGiB},
		{"maxPerVMVCPUs", config.MaxPerVMVCPUs},
		{"maxPerVMMemoryMiB", config.MaxPerVMMemoryMiB},
		{"maxPerVMDiskGiB", config.MaxPerVMDiskGiB},
		{"defaultVCPUs", config.DefaultVCPUs},
		{"defaultMemoryMiB", config.DefaultMemoryMiB},
		{"defaultDiskGiB", config.DefaultDiskGiB},
	}
	for _, value := range values {
		if value.value == 0 {
			return fmt.Errorf("%s must be positive", value.name)
		}
	}
	if config.MaxImageBuilders > config.MaxVMs {
		return errors.New("maxImageBuilders cannot exceed maxVMs")
	}
	if config.MaxPerVMVCPUs > config.MaxAllocatedVCPUs {
		return errors.New("maxPerVMVCPUs cannot exceed maxAllocatedVCPUs")
	}
	if config.MaxPerVMMemoryMiB > config.MaxAllocatedMemoryMiB {
		return errors.New("maxPerVMMemoryMiB cannot exceed maxAllocatedMemoryMiB")
	}
	if config.MaxPerVMDiskGiB > config.MaxAllocatedDiskGiB {
		return errors.New("maxPerVMDiskGiB cannot exceed maxAllocatedDiskGiB")
	}
	if config.DefaultVCPUs > config.MaxPerVMVCPUs {
		return errors.New("defaultVCPUs cannot exceed maxPerVMVCPUs")
	}
	if config.DefaultMemoryMiB > config.MaxPerVMMemoryMiB {
		return errors.New("defaultMemoryMiB cannot exceed maxPerVMMemoryMiB")
	}
	if config.DefaultDiskGiB > config.MaxPerVMDiskGiB {
		return errors.New("defaultDiskGiB cannot exceed maxPerVMDiskGiB")
	}
	return nil
}

func (config StorageConfig) validate() error {
	if err := validateAbsolutePath("dataDir", config.DataDir); err != nil {
		return err
	}
	if config.DataDir == string(filepath.Separator) {
		return errors.New("dataDir cannot be the filesystem root")
	}
	if config.CriticalFreeBytes == 0 {
		return errors.New("criticalFreeBytes must be positive")
	}
	if config.LowFreeBytes <= config.CriticalFreeBytes {
		return errors.New("lowFreeBytes must be greater than criticalFreeBytes")
	}
	return nil
}

func (config DockerConfig) validate(runner string) error {
	if err := validateAbsolutePath("binaryPath", config.BinaryPath); err != nil {
		return err
	}
	parsed, err := url.Parse(config.Host)
	if err != nil {
		return fmt.Errorf("host %q is invalid: %w", config.Host, err)
	}
	if parsed.Scheme != "unix" || parsed.Host != "" || !filepath.IsAbs(parsed.Path) || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("host %q must be an absolute unix:/// socket URL", config.Host)
	}
	switch config.OwnershipMode {
	case "rootless":
		if runner == "vfkit" {
			return errors.New("vfkit Hosts require Docker Desktop ownership mode")
		}
	case "desktop":
		if runner == "firecracker" {
			return errors.New("firecracker Hosts require rootless Docker ownership mode")
		}
	default:
		return fmt.Errorf("unsupported ownershipMode %q", config.OwnershipMode)
	}
	expectedArchitecture := "arm64"
	if runner == "firecracker" {
		expectedArchitecture = "amd64"
	}
	if config.ExpectedArchitecture != expectedArchitecture {
		return fmt.Errorf("expectedArchitecture %q does not match runner architecture %q", config.ExpectedArchitecture, expectedArchitecture)
	}
	return nil
}

func (config FirecrackerConfig) validate() error {
	for name, path := range map[string]string{
		"binaryPath": config.BinaryPath,
		"jailerPath": config.JailerPath,
		"kvmPath":    config.KVMPath,
	} {
		if err := validateAbsolutePath(name, path); err != nil {
			return err
		}
	}
	if !firecrackerVersionExpr.MatchString(config.ExpectedVersion) {
		return fmt.Errorf("expectedVersion %q must use MAJOR.MINOR.PATCH", config.ExpectedVersion)
	}
	return nil
}

func (config GitSSHConfig) validate() error {
	if strings.TrimSpace(config.DisplayName) == "" {
		return errors.New("displayName is empty")
	}
	if !sshFingerprintPattern.MatchString(config.PublicKeyFingerprint) {
		return fmt.Errorf("publicKeyFingerprint %q is not an SHA-256 SSH fingerprint", config.PublicKeyFingerprint)
	}
	switch config.Mode {
	case "agent":
		if err := validateAbsolutePath("agentSocket", config.AgentSocket); err != nil {
			return err
		}
		if config.KeyPath != "" {
			return errors.New("keyPath must be empty in agent mode")
		}
	case "keyFile":
		if err := validateAbsolutePath("keyPath", config.KeyPath); err != nil {
			return err
		}
		if config.AgentSocket != "" {
			return errors.New("agentSocket must be empty in keyFile mode")
		}
	default:
		return fmt.Errorf("unsupported mode %q", config.Mode)
	}
	return nil
}

func validateAbsolutePath(name, path string) error {
	if path == "" {
		return fmt.Errorf("%s is empty", name)
	}
	if !filepath.IsAbs(path) {
		return fmt.Errorf("%s %q must be absolute", name, path)
	}
	if filepath.Clean(path) != path {
		return fmt.Errorf("%s %q must be clean", name, path)
	}
	return nil
}

func rejectYAMLAliases(contents []byte) error {
	decoder := yaml.NewDecoder(bytes.NewReader(contents))
	for {
		var document yaml.Node
		err := decoder.Decode(&document)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if containsYAMLAlias(&document) {
			return errors.New("YAML aliases are not allowed")
		}
	}
}

func containsYAMLAlias(node *yaml.Node) bool {
	if node.Kind == yaml.AliasNode || node.Anchor != "" {
		return true
	}
	for _, child := range node.Content {
		if containsYAMLAlias(child) {
			return true
		}
	}
	return false
}
