// Package sandboxnetwork defines the deterministic platform-v1 Host and Guest
// network identity for one Sandbox.
package sandboxnetwork

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"strings"
)

const (
	PrefixLength = 30
	slotCount    = 1 << 15
	InterfaceID  = "eth0"

	// GitHubSSHKnownHost is the GitHub-published Ed25519 host key used by the
	// first platform-v1 Git transport qualification. General Template-owned
	// known_hosts data remains a later control-plane capability.
	GitHubSSHKnownHost = "github.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"
)

var defaultDNSServers = []string{"1.1.1.1", "1.0.0.1"}

var (
	networkBase      = netip.MustParseAddr("198.18.0.0")
	sandboxIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
)

// Config is the exact Host/Guest identity for one Firecracker TAP. The address
// pool is IANA's benchmarking range and is partitioned into one /30 per
// Sandbox.
type Config struct {
	InterfaceID  string     `json:"interfaceId"`
	TAPName      string     `json:"tapName"`
	HostAddress  netip.Addr `json:"hostAddress"`
	GuestAddress netip.Addr `json:"guestAddress"`
	PrefixLength int        `json:"prefixLength"`
	GuestMAC     string     `json:"guestMac"`
}

// ForSandbox derives a stable platform-v1 network identity. The native manager
// must still reject a live address or interface collision before mutation.
func ForSandbox(sandboxID string) (Config, error) {
	if !sandboxIDPattern.MatchString(sandboxID) {
		return Config{}, fmt.Errorf("Sandbox ID %q must be a random UUID v4", sandboxID)
	}
	digest := sha256.Sum256([]byte(sandboxID))
	slot := uint32(binary.BigEndian.Uint16(digest[:2])) % slotCount
	base := networkBase.As4()
	baseValue := binary.BigEndian.Uint32(base[:]) + slot*4
	hostBytes := [4]byte{}
	guestBytes := [4]byte{}
	binary.BigEndian.PutUint32(hostBytes[:], baseValue+1)
	binary.BigEndian.PutUint32(guestBytes[:], baseValue+2)
	return Config{
		InterfaceID:  InterfaceID,
		TAPName:      fmt.Sprintf("nrt%x", digest[:6]),
		HostAddress:  netip.AddrFrom4(hostBytes),
		GuestAddress: netip.AddrFrom4(guestBytes),
		PrefixLength: PrefixLength,
		GuestMAC: fmt.Sprintf(
			"02:%02x:%02x:%02x:%02x:%02x",
			digest[6], digest[7], digest[8], digest[9], digest[10],
		),
	}, nil
}

// KernelBootArgs returns the Linux static IPv4 configuration for the Guest.
func KernelBootArgs(config Config) (string, error) {
	if err := Validate(config); err != nil {
		return "", err
	}
	return fmt.Sprintf(
		"ip=%s::%s:255.255.255.252:nartctl:%s:off nartctl.dns_servers=%s nartctl.ssh_known_hosts=%s",
		config.GuestAddress,
		config.HostAddress,
		config.InterfaceID,
		strings.Join(defaultDNSServers, ","),
		base64.RawURLEncoding.EncodeToString([]byte(GitHubSSHKnownHost+"\n")),
	), nil
}

// DefaultDNSServers returns a copy of the platform-v1 public resolver set.
func DefaultDNSServers() []string {
	return append([]string(nil), defaultDNSServers...)
}

// Validate rejects identities outside the exact platform-v1 shape.
func Validate(config Config) error {
	if config.InterfaceID != InterfaceID {
		return fmt.Errorf("Firecracker Guest interface ID must be %s", InterfaceID)
	}
	if len(config.TAPName) == 0 || len(config.TAPName) > 15 || strings.ContainsAny(config.TAPName, "\x00/ \t\r\n") {
		return fmt.Errorf("Firecracker TAP name %q is invalid", config.TAPName)
	}
	if !config.HostAddress.Is4() || !config.GuestAddress.Is4() || config.PrefixLength != PrefixLength {
		return fmt.Errorf("Firecracker network must contain canonical IPv4 /%d addresses", PrefixLength)
	}
	hostPrefix := netip.PrefixFrom(config.HostAddress, config.PrefixLength).Masked()
	if !hostPrefix.Contains(config.GuestAddress) || config.HostAddress == config.GuestAddress {
		return fmt.Errorf("Firecracker Host and Guest addresses are not distinct members of one /%d", config.PrefixLength)
	}
	hardwareAddress, err := net.ParseMAC(config.GuestMAC)
	if err != nil || len(hardwareAddress) != 6 || hardwareAddress[0]&0x01 != 0 || hardwareAddress[0]&0x02 == 0 {
		return fmt.Errorf("Firecracker Guest MAC %q is invalid", config.GuestMAC)
	}
	return nil
}
