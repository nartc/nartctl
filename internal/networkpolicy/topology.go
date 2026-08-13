package networkpolicy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os/exec"
)

const maxIPCommandOutputBytes = 4 * 1024 * 1024

// Topology contains the live Host facts that must never be reachable through
// a Guest egress socket.
type Topology struct {
	HostInterfaceAddresses []netip.Addr
	OnLinkPrefixes         []netip.Prefix
	Gateways               []netip.Addr
}

// CommandOutput is injectable so topology parsing is deterministic in tests.
type CommandOutput func(context.Context, string, ...string) ([]byte, error)

// LinuxIPTopologyCollector reads Linux interface and route state through the
// stable iproute2 JSON surface. Collection is read-only and needs no network
// administration capability.
type LinuxIPTopologyCollector struct {
	BinaryPath string
	Output     CommandOutput
}

// Collect snapshots interface addresses, directly connected/on-link prefixes,
// and explicit gateways from both address families.
func (collector LinuxIPTopologyCollector) Collect(ctx context.Context) (Topology, error) {
	binaryPath := collector.BinaryPath
	if binaryPath == "" {
		binaryPath = "/usr/sbin/ip"
	}
	output := collector.Output
	if output == nil {
		output = runCommandOutput
	}
	addressBytes, err := output(ctx, binaryPath, "-json", "address", "show")
	if err != nil {
		return Topology{}, fmt.Errorf("inspect Linux interface addresses: %w", err)
	}
	addresses, addressPrefixes, err := decodeAddresses(addressBytes)
	if err != nil {
		return Topology{}, err
	}

	topology := Topology{HostInterfaceAddresses: addresses, OnLinkPrefixes: addressPrefixes}
	for _, family := range []string{"-4", "-6"} {
		routeBytes, err := output(ctx, binaryPath, "-json", family, "route", "show", "table", "all")
		if err != nil {
			return Topology{}, fmt.Errorf("inspect Linux %s routes: %w", family, err)
		}
		routePrefixes, gateways, err := decodeRoutes(routeBytes)
		if err != nil {
			return Topology{}, err
		}
		topology.OnLinkPrefixes = append(topology.OnLinkPrefixes, routePrefixes...)
		topology.Gateways = append(topology.Gateways, gateways...)
	}
	topology.HostInterfaceAddresses = uniqueAddresses(topology.HostInterfaceAddresses)
	topology.OnLinkPrefixes = uniquePrefixes(topology.OnLinkPrefixes)
	topology.Gateways = uniqueAddresses(topology.Gateways)
	return topology, nil
}

// ApplyTopology adds a live Host topology snapshot to explicit policy input.
func ApplyTopology(config Config, topology Topology) Config {
	config.HostInterfaceAddresses = appendCopy(config.HostInterfaceAddresses, topology.HostInterfaceAddresses)
	config.OnLinkPrefixes = appendCopy(config.OnLinkPrefixes, topology.OnLinkPrefixes)
	config.Gateways = appendCopy(config.Gateways, topology.Gateways)
	return config
}

type ipAddressLink struct {
	AddressInfo []ipAddressInfo `json:"addr_info"`
}

type ipAddressInfo struct {
	Family    string `json:"family"`
	Local     string `json:"local"`
	PrefixLen int    `json:"prefixlen"`
}

type ipRoute struct {
	Destination string `json:"dst"`
	Gateway     string `json:"gateway"`
}

func decodeAddresses(contents []byte) ([]netip.Addr, []netip.Prefix, error) {
	var links []ipAddressLink
	if err := decodeBoundedJSON("Linux interface address inventory", contents, &links); err != nil {
		return nil, nil, err
	}
	var addresses []netip.Addr
	var prefixes []netip.Prefix
	for _, link := range links {
		for _, info := range link.AddressInfo {
			if info.Family != "inet" && info.Family != "inet6" {
				continue
			}
			address, err := netip.ParseAddr(info.Local)
			if err != nil || address.Zone() != "" || address.Is4In6() || info.PrefixLen < 0 || info.PrefixLen > address.BitLen() {
				return nil, nil, fmt.Errorf("Linux interface address %q/%d is invalid", info.Local, info.PrefixLen)
			}
			address = address.Unmap()
			addresses = append(addresses, address)
			prefixes = append(prefixes, netip.PrefixFrom(address, info.PrefixLen).Masked())
		}
	}
	return addresses, prefixes, nil
}

func decodeRoutes(contents []byte) ([]netip.Prefix, []netip.Addr, error) {
	var routes []ipRoute
	if err := decodeBoundedJSON("Linux route inventory", contents, &routes); err != nil {
		return nil, nil, err
	}
	var prefixes []netip.Prefix
	var gateways []netip.Addr
	for _, route := range routes {
		if route.Gateway != "" {
			gateway, err := netip.ParseAddr(route.Gateway)
			if err != nil || gateway.Zone() != "" {
				return nil, nil, fmt.Errorf("Linux route gateway %q is invalid", route.Gateway)
			}
			gateways = append(gateways, gateway.Unmap())
			continue
		}
		if route.Destination == "" || route.Destination == "default" {
			continue
		}
		prefix, err := parseRoutePrefix(route.Destination)
		if err != nil {
			return nil, nil, err
		}
		prefixes = append(prefixes, prefix)
	}
	return prefixes, gateways, nil
}

func parseRoutePrefix(value string) (netip.Prefix, error) {
	if prefix, err := netip.ParsePrefix(value); err == nil {
		return prefix.Masked(), nil
	}
	address, err := netip.ParseAddr(value)
	if err != nil || address.Zone() != "" {
		return netip.Prefix{}, fmt.Errorf("Linux route destination %q is invalid", value)
	}
	address = address.Unmap()
	return netip.PrefixFrom(address, address.BitLen()), nil
}

func decodeBoundedJSON(label string, contents []byte, target any) error {
	if len(contents) > maxIPCommandOutputBytes {
		return fmt.Errorf("%s exceeds %d bytes", label, maxIPCommandOutputBytes)
	}
	decoder := json.NewDecoder(bytes.NewReader(contents))
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("decode %s: %w", label, err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return fmt.Errorf("decode %s: trailing JSON values", label)
	}
	return nil
}

func runCommandOutput(ctx context.Context, name string, arguments ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, name, arguments...)
	output, err := command.Output()
	if err != nil {
		return nil, err
	}
	if len(output) > maxIPCommandOutputBytes {
		return nil, fmt.Errorf("command output exceeds %d bytes", maxIPCommandOutputBytes)
	}
	return output, nil
}

func uniqueAddresses(values []netip.Addr) []netip.Addr {
	result := make([]netip.Addr, 0, len(values))
	seen := make(map[netip.Addr]struct{}, len(values))
	for _, value := range values {
		value = value.Unmap()
		if _, duplicate := seen[value]; duplicate {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func uniquePrefixes(values []netip.Prefix) []netip.Prefix {
	result := make([]netip.Prefix, 0, len(values))
	seen := make(map[netip.Prefix]struct{}, len(values))
	for _, value := range values {
		value = value.Masked()
		if _, duplicate := seen[value]; duplicate {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func appendCopy[T any](left, right []T) []T {
	result := make([]T, 0, len(left)+len(right))
	result = append(result, left...)
	return append(result, right...)
}
