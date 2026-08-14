package firecracker

import (
	"net/netip"
	"strings"
	"testing"
)

func TestNetworkForSandboxDerivesStablePlatformIdentity(t *testing.T) {
	t.Parallel()

	network, err := NetworkForSandbox("33333333-3333-4333-8333-333333333333")
	if err != nil {
		t.Fatal(err)
	}
	if network.InterfaceID != "eth0" || network.TAPName != "nrtf6222a1106ee" ||
		network.HostAddress != netip.MustParseAddr("198.19.216.137") ||
		network.GuestAddress != netip.MustParseAddr("198.19.216.138") ||
		network.PrefixLength != 30 || network.GuestMAC != "02:fe:4f:6b:25:30" {
		t.Fatalf("derived network identity = %#v", network)
	}
	if err := validateNetworkConfig(network); err != nil {
		t.Fatalf("derived network identity is invalid: %v", err)
	}
}

func TestNetworkForSandboxRejectsInvalidIdentity(t *testing.T) {
	t.Parallel()

	if _, err := NetworkForSandbox("not-a-random-id"); err == nil {
		t.Fatal("invalid Sandbox identity was accepted")
	}
}

func TestNetworkBootArgsConfiguresStaticGuestRoute(t *testing.T) {
	t.Parallel()

	network, err := NetworkForSandbox("33333333-3333-4333-8333-333333333333")
	if err != nil {
		t.Fatal(err)
	}
	arguments, err := networkBootArgs(network)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(arguments, "ip=198.19.216.138::198.19.216.137:255.255.255.252:nartctl:eth0:off") {
		t.Fatalf("network boot arguments = %q", arguments)
	}
	if !strings.Contains(arguments, "nartctl.dns_servers=1.1.1.1,1.0.0.1") || !strings.Contains(arguments, "nartctl.ssh_known_hosts=") {
		t.Fatalf("network boot arguments omit DNS or pinned known_hosts: %q", arguments)
	}
}

func TestValidateNetworkConfigRejectsUnsafeIdentity(t *testing.T) {
	t.Parallel()

	valid, err := NetworkForSandbox("33333333-3333-4333-8333-333333333333")
	if err != nil {
		t.Fatal(err)
	}
	tests := map[string]func(*NetworkConfig){
		"long tap":        func(value *NetworkConfig) { value.TAPName = strings.Repeat("x", 16) },
		"wrong interface": func(value *NetworkConfig) { value.InterfaceID = "ens1" },
		"public multicast mac": func(value *NetworkConfig) {
			value.GuestMAC = "03:00:00:00:00:01"
		},
		"different subnet": func(value *NetworkConfig) {
			value.GuestAddress = netip.MustParseAddr("198.18.0.2")
		},
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			value := valid
			mutate(&value)
			if err := validateNetworkConfig(value); err == nil {
				t.Fatal("unsafe Firecracker network identity was accepted")
			}
		})
	}
}
