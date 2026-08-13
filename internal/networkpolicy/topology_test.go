package networkpolicy

import (
	"context"
	"fmt"
	"net/netip"
	"reflect"
	"testing"
)

func TestLinuxIPTopologyCollectorCapturesAddressesPrefixesAndGateways(t *testing.T) {
	t.Parallel()

	outputs := map[string]string{
		"-json address show": `[
			{"ifname":"lo","addr_info":[
				{"family":"inet","local":"127.0.0.1","prefixlen":8,"scope":"host"},
				{"family":"inet6","local":"::1","prefixlen":128,"scope":"host"}
			]},
			{"ifname":"enp1s0","addr_info":[
				{"family":"inet","local":"192.168.68.66","prefixlen":22,"scope":"global"},
				{"family":"inet6","local":"2001:db8:abcd::66","prefixlen":64,"scope":"global"}
			]}
		]`,
		"-json -4 route show table all": `[
			{"dst":"default","gateway":"192.168.68.1","dev":"enp1s0"},
			{"dst":"192.168.68.0/22","dev":"enp1s0","scope":"link"},
			{"dst":"192.168.68.66","dev":"enp1s0","scope":"host"}
		]`,
		"-json -6 route show table all": `[
			{"dst":"default","gateway":"fe80::1","dev":"enp1s0"},
			{"dst":"2001:db8:abcd::/64","dev":"enp1s0","protocol":"ra"}
		]`,
	}
	collector := LinuxIPTopologyCollector{
		BinaryPath: "/fixture/ip",
		Output: func(_ context.Context, name string, arguments ...string) ([]byte, error) {
			if name != "/fixture/ip" {
				return nil, fmt.Errorf("unexpected binary %s", name)
			}
			value, ok := outputs[joinArguments(arguments)]
			if !ok {
				return nil, fmt.Errorf("unexpected arguments %v", arguments)
			}
			return []byte(value), nil
		},
	}
	topology, err := collector.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(topology.HostInterfaceAddresses, []netip.Addr{
		netip.MustParseAddr("127.0.0.1"),
		netip.MustParseAddr("::1"),
		netip.MustParseAddr("192.168.68.66"),
		netip.MustParseAddr("2001:db8:abcd::66"),
	}) {
		t.Fatalf("Host interface addresses = %#v", topology.HostInterfaceAddresses)
	}
	if !reflect.DeepEqual(topology.OnLinkPrefixes, []netip.Prefix{
		netip.MustParsePrefix("127.0.0.0/8"),
		netip.MustParsePrefix("::1/128"),
		netip.MustParsePrefix("192.168.68.0/22"),
		netip.MustParsePrefix("2001:db8:abcd::/64"),
		netip.MustParsePrefix("192.168.68.66/32"),
	}) {
		t.Fatalf("on-link prefixes = %#v", topology.OnLinkPrefixes)
	}
	if !reflect.DeepEqual(topology.Gateways, []netip.Addr{
		netip.MustParseAddr("192.168.68.1"),
		netip.MustParseAddr("fe80::1"),
	}) {
		t.Fatalf("gateways = %#v", topology.Gateways)
	}

	policy, err := New(ApplyTopology(Config{}, topology))
	if err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{"192.168.68.66", "2001:db8:abcd::99", "192.168.68.1"} {
		if err := policy.Authorize(netip.MustParseAddr(address)); err == nil {
			t.Fatalf("topology destination %s was authorized", address)
		}
	}
}

func TestLinuxIPTopologyCollectorRejectsMalformedOrTrailingJSON(t *testing.T) {
	t.Parallel()

	for name, addressOutput := range map[string]string{
		"invalid address": `[{"addr_info":[{"family":"inet","local":"not-an-ip","prefixlen":24}]}]`,
		"trailing JSON":   `[] []`,
	} {
		t.Run(name, func(t *testing.T) {
			collector := LinuxIPTopologyCollector{Output: func(_ context.Context, _ string, arguments ...string) ([]byte, error) {
				if joinArguments(arguments) == "-json address show" {
					return []byte(addressOutput), nil
				}
				return []byte("[]"), nil
			}}
			if _, err := collector.Collect(context.Background()); err == nil {
				t.Fatal("malformed topology output was accepted")
			}
		})
	}
}

func TestApplyTopologyDoesNotAliasCallerSlices(t *testing.T) {
	t.Parallel()

	config := Config{Gateways: []netip.Addr{netip.MustParseAddr("192.0.2.1")}}
	topology := Topology{Gateways: []netip.Addr{netip.MustParseAddr("192.0.2.2")}}
	combined := ApplyTopology(config, topology)
	config.Gateways[0] = netip.MustParseAddr("192.0.2.3")
	topology.Gateways[0] = netip.MustParseAddr("192.0.2.4")
	if !reflect.DeepEqual(combined.Gateways, []netip.Addr{
		netip.MustParseAddr("192.0.2.1"),
		netip.MustParseAddr("192.0.2.2"),
	}) {
		t.Fatalf("combined topology aliased input: %#v", combined.Gateways)
	}
}

func joinArguments(arguments []string) string {
	var result string
	for index, argument := range arguments {
		if index > 0 {
			result += " "
		}
		result += argument
	}
	return result
}
