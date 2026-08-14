package guest

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"

	"github.com/nartc/nartctl/internal/protocol"
	"github.com/nartc/nartctl/internal/sandboxnetwork"
	"golang.org/x/crypto/ssh"
)

const maximumKnownHostsBytes = 8 * 1024

type BootParameters struct {
	SandboxID                    protocol.RandomID
	PreparedImageRevision        string
	ConfiguredTemplateRevisionID protocol.RandomID
	DialTarget                   string
	DNSServers                   []netip.Addr
	SSHKnownHosts                []byte
}

func ParseBootParameters(commandLine string) (BootParameters, error) {
	values := make(map[string]string)
	for _, field := range strings.Fields(commandLine) {
		name, value, found := strings.Cut(field, "=")
		if found {
			values[name] = value
		}
	}
	required := []string{
		"nartctl.sandbox_id",
		"nartctl.prepared_image_revision",
		"nartctl.configured_template_revision_id",
		"nartctl.guest_dial",
	}
	for _, name := range required {
		if values[name] == "" {
			return BootParameters{}, fmt.Errorf("Guest kernel command line is missing %s", name)
		}
	}
	sandboxID, err := parseRandomID(values["nartctl.sandbox_id"])
	if err != nil {
		return BootParameters{}, fmt.Errorf("parse Guest Sandbox ID: %w", err)
	}
	templateRevisionID, err := parseRandomID(values["nartctl.configured_template_revision_id"])
	if err != nil {
		return BootParameters{}, fmt.Errorf("parse configured Template revision ID: %w", err)
	}
	if strings.ContainsAny(values["nartctl.prepared_image_revision"], "\x00\r\n") {
		return BootParameters{}, errors.New("prepared image revision contains control bytes")
	}
	dnsServers, knownHosts, err := parseNetworkBootstrap(values)
	if err != nil {
		return BootParameters{}, err
	}
	return BootParameters{
		SandboxID:                    sandboxID,
		PreparedImageRevision:        values["nartctl.prepared_image_revision"],
		ConfiguredTemplateRevisionID: templateRevisionID,
		DialTarget:                   values["nartctl.guest_dial"],
		DNSServers:                   dnsServers,
		SSHKnownHosts:                knownHosts,
	}, nil
}

func parseNetworkBootstrap(values map[string]string) ([]netip.Addr, []byte, error) {
	dnsValue := values["nartctl.dns_servers"]
	knownHostsValue := values["nartctl.ssh_known_hosts"]
	if dnsValue == "" && knownHostsValue == "" {
		return nil, nil, nil
	}
	if dnsValue == "" || knownHostsValue == "" {
		return nil, nil, errors.New("Guest network bootstrap requires both DNS servers and pinned SSH known_hosts")
	}
	parts := strings.Split(dnsValue, ",")
	if len(parts) == 0 || len(parts) > 4 {
		return nil, nil, errors.New("Guest network bootstrap has an invalid DNS server count")
	}
	dnsServers := make([]netip.Addr, 0, len(parts))
	for _, value := range parts {
		address, err := netip.ParseAddr(value)
		if err != nil || !address.Is4() || !address.IsGlobalUnicast() {
			return nil, nil, fmt.Errorf("Guest DNS server %q is not a canonical public IPv4 address", value)
		}
		dnsServers = append(dnsServers, address)
	}
	knownHosts, err := base64.RawURLEncoding.DecodeString(knownHostsValue)
	if err != nil {
		return nil, nil, fmt.Errorf("decode Guest SSH known_hosts: %w", err)
	}
	if len(knownHosts) == 0 || len(knownHosts) > maximumKnownHostsBytes {
		return nil, nil, errors.New("Guest SSH known_hosts is empty or oversized")
	}
	if err := validateGitHubKnownHosts(knownHosts); err != nil {
		return nil, nil, err
	}
	return dnsServers, knownHosts, nil
}

func validateGitHubKnownHosts(contents []byte) error {
	if string(contents) != sandboxnetwork.GitHubSSHKnownHost+"\n" {
		return errors.New("Guest SSH known_hosts does not match the platform-v1 GitHub pin")
	}
	fields := strings.Fields(string(contents))
	if len(fields) != 3 || fields[0] != "github.com" || fields[1] != ssh.KeyAlgoED25519 {
		return errors.New("Guest SSH known_hosts has an invalid platform-v1 entry")
	}
	publicKey, _, _, _, err := ssh.ParseAuthorizedKey([]byte(fields[1] + " " + fields[2] + "\n"))
	if err != nil {
		return fmt.Errorf("parse Guest SSH known_hosts key: %w", err)
	}
	if ssh.FingerprintSHA256(publicKey) != "SHA256:+DiY3wvvV6TuJJhbpZisF/zLDA0zPMSvHdkr4UvCOqU" {
		return errors.New("Guest SSH known_hosts fingerprint does not match GitHub")
	}
	return nil
}

// ConfigureNetworkBootstrap publishes the exact resolver and SSH host-key
// inputs before the Guest begins accepting commands.
func ConfigureNetworkBootstrap(rootDirectory string, parameters BootParameters) error {
	if len(parameters.DNSServers) == 0 && len(parameters.SSHKnownHosts) == 0 {
		return nil
	}
	if len(parameters.DNSServers) == 0 || len(parameters.SSHKnownHosts) == 0 {
		return errors.New("Guest network bootstrap is incomplete")
	}
	if err := validateGitHubKnownHosts(parameters.SSHKnownHosts); err != nil {
		return err
	}
	if rootDirectory == "" {
		rootDirectory = "/"
	}
	if !filepath.IsAbs(rootDirectory) || filepath.Clean(rootDirectory) != rootDirectory {
		return errors.New("Guest root directory must be absolute and clean")
	}
	var resolver strings.Builder
	for _, address := range parameters.DNSServers {
		if !address.Is4() || !address.IsGlobalUnicast() {
			return fmt.Errorf("Guest DNS server %q is invalid", address)
		}
		fmt.Fprintf(&resolver, "nameserver %s\n", address)
	}
	if err := writeBootFile(filepath.Join(rootDirectory, "etc", "resolv.conf"), []byte(resolver.String()), 0o644); err != nil {
		return fmt.Errorf("publish Guest resolver configuration: %w", err)
	}
	if err := writeBootFile(filepath.Join(rootDirectory, "etc", "ssh", "ssh_known_hosts"), parameters.SSHKnownHosts, 0o644); err != nil {
		return fmt.Errorf("publish Guest SSH known_hosts: %w", err)
	}
	return nil
}

func writeBootFile(path string, contents []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), ".nartctl-network-*")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if err := temporary.Chmod(mode); err != nil {
		_ = temporary.Close()
		return err
	}
	if _, err := temporary.Write(contents); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	if err := os.Rename(temporaryPath, path); err != nil {
		return err
	}
	return syncDirectory(filepath.Dir(path))
}
