package firecracker

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"net"
	"net/netip"
	"strings"
)

const (
	guestNetworkPrefixLength = 30
	guestNetworkSlotCount    = 1 << 15
	guestInterfaceID         = "eth0"
)

var guestNetworkBase = netip.MustParseAddr("198.18.0.0")

// NetworkConfig is the exact Host/Guest identity for one Firecracker TAP.
// The address pool is IANA's benchmarking range, which is intentionally not a
// public Internet destination and is partitioned into one /30 per Sandbox.
type NetworkConfig struct {
	InterfaceID  string
	TAPName      string
	HostAddress  netip.Addr
	GuestAddress netip.Addr
	PrefixLength int
	GuestMAC     string
}

// NetworkManager owns Host TAP and firewall lifecycle. Implementations must be
// idempotent because a cold boot can reuse retained Host network state.
type NetworkManager interface {
	Setup(context.Context, NetworkConfig) error
	Cleanup(context.Context, NetworkConfig) error
}

// NetworkForSandbox derives a stable platform-v1 network identity. Collisions
// are still rejected by the native manager before it changes Host state.
func NetworkForSandbox(sandboxID string) (NetworkConfig, error) {
	if err := validateSandboxID(sandboxID); err != nil {
		return NetworkConfig{}, err
	}
	digest := sha256.Sum256([]byte(sandboxID))
	slot := uint32(binary.BigEndian.Uint16(digest[:2])) % guestNetworkSlotCount
	base := guestNetworkBase.As4()
	baseValue := binary.BigEndian.Uint32(base[:]) + slot*4
	hostBytes := [4]byte{}
	guestBytes := [4]byte{}
	binary.BigEndian.PutUint32(hostBytes[:], baseValue+1)
	binary.BigEndian.PutUint32(guestBytes[:], baseValue+2)
	return NetworkConfig{
		InterfaceID:  guestInterfaceID,
		TAPName:      fmt.Sprintf("nrt%x", digest[:6]),
		HostAddress:  netip.AddrFrom4(hostBytes),
		GuestAddress: netip.AddrFrom4(guestBytes),
		PrefixLength: guestNetworkPrefixLength,
		GuestMAC: fmt.Sprintf(
			"02:%02x:%02x:%02x:%02x:%02x",
			digest[6], digest[7], digest[8], digest[9], digest[10],
		),
	}, nil
}

func networkBootArgs(config NetworkConfig) (string, error) {
	if err := validateNetworkConfig(config); err != nil {
		return "", err
	}
	return fmt.Sprintf(
		"ip=%s::%s:255.255.255.252:nartctl:%s:off",
		config.GuestAddress,
		config.HostAddress,
		config.InterfaceID,
	), nil
}

func validateNetworkConfig(config NetworkConfig) error {
	if config.InterfaceID != guestInterfaceID {
		return fmt.Errorf("Firecracker Guest interface ID must be %s", guestInterfaceID)
	}
	if len(config.TAPName) == 0 || len(config.TAPName) > 15 || strings.ContainsAny(config.TAPName, "\x00/ \t\r\n") {
		return fmt.Errorf("Firecracker TAP name %q is invalid", config.TAPName)
	}
	if !config.HostAddress.Is4() || !config.GuestAddress.Is4() || config.PrefixLength != guestNetworkPrefixLength {
		return fmt.Errorf("Firecracker network must contain canonical IPv4 /%d addresses", guestNetworkPrefixLength)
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
