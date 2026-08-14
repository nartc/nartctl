package networkhelper

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"

	"github.com/nartc/nartctl/internal/networkpolicy"
	"github.com/nartc/nartctl/internal/sandboxnetwork"
)

const maximumNativeCommandOutputBytes = 4 * 1024 * 1024

// NativeCommandRunner is injectable so privileged mutations can be reviewed
// and tested without changing the developer machine's network namespace.
type NativeCommandRunner func(context.Context, string, []string, []byte) ([]byte, error)

// LinuxBackend owns the exact platform-v1 TAP and nftables lifecycle. It is
// intended to run only in the separately sandboxed network-helper service.
type LinuxBackend struct {
	IPPath     string
	NFTPath    string
	SysctlPath string
	OwnerUID   int
	Run        NativeCommandRunner
}

func NewLinuxBackend() *LinuxBackend {
	return &LinuxBackend{OwnerUID: os.Getuid()}
}

// Initialize performs the one Host-wide mutation required before per-Sandbox
// setup. The systemd service owns this setting for as long as it is active.
func (backend *LinuxBackend) Initialize(ctx context.Context) error {
	backend.applyDefaults()
	if _, err := backend.run(ctx, backend.SysctlPath, []string{"-w", "net.ipv4.ip_forward=1"}, nil); err != nil {
		return fmt.Errorf("enable IPv4 forwarding: %w", err)
	}
	return backend.Probe(ctx)
}

func (backend *LinuxBackend) Probe(ctx context.Context) error {
	backend.applyDefaults()
	for _, command := range []struct {
		name string
		args []string
	}{
		{backend.IPPath, []string{"-Version"}},
		{backend.NFTPath, []string{"--version"}},
	} {
		if _, err := backend.run(ctx, command.name, command.args, nil); err != nil {
			return fmt.Errorf("probe native network prerequisite %s: %w", command.name, err)
		}
	}
	forwarding, err := backend.run(ctx, backend.SysctlPath, []string{"-n", "net.ipv4.ip_forward"}, nil)
	if err != nil {
		return fmt.Errorf("inspect IPv4 forwarding: %w", err)
	}
	if strings.TrimSpace(string(forwarding)) != "1" {
		return errors.New("IPv4 forwarding is disabled")
	}
	return nil
}

func (backend *LinuxBackend) Setup(ctx context.Context, sandboxID string, config sandboxnetwork.Config) (resultErr error) {
	backend.applyDefaults()
	if err := validateDerivedConfig(sandboxID, config); err != nil {
		return err
	}
	topology, err := (networkpolicy.LinuxIPTopologyCollector{
		BinaryPath: backend.IPPath,
		Output: func(ctx context.Context, name string, arguments ...string) ([]byte, error) {
			return backend.run(ctx, name, arguments, nil)
		},
	}).Collect(ctx)
	if err != nil {
		return fmt.Errorf("snapshot Host topology before network setup: %w", err)
	}
	links, err := backend.inspectLinks(ctx)
	if err != nil {
		return err
	}
	addresses, err := backend.inspectAddresses(ctx)
	if err != nil {
		return err
	}
	existing, err := validateNoCollision(sandboxID, config, links, addresses)
	if err != nil {
		return err
	}
	created := !existing
	if created {
		if _, err := backend.run(ctx, backend.IPPath, []string{
			"tuntap", "add", "dev", config.TAPName, "mode", "tap", "user", strconv.Itoa(backend.OwnerUID),
		}, nil); err != nil {
			return fmt.Errorf("create Sandbox TAP: %w", err)
		}
		defer func() {
			if resultErr != nil {
				_, _ = backend.run(context.WithoutCancel(ctx), backend.IPPath, []string{"link", "delete", "dev", config.TAPName}, nil)
			}
		}()
		if _, err := backend.run(ctx, backend.IPPath, []string{
			"link", "set", "dev", config.TAPName, "alias", tapAlias(sandboxID),
		}, nil); err != nil {
			return fmt.Errorf("label Sandbox TAP ownership: %w", err)
		}
	}
	hostPrefix := netip.PrefixFrom(config.HostAddress, config.PrefixLength)
	if _, err := backend.run(ctx, backend.IPPath, []string{
		"address", "replace", hostPrefix.String(), "dev", config.TAPName,
	}, nil); err != nil {
		return fmt.Errorf("configure Sandbox TAP address: %w", err)
	}
	if _, err := backend.run(ctx, backend.IPPath, []string{"link", "set", "dev", config.TAPName, "up"}, nil); err != nil {
		return fmt.Errorf("activate Sandbox TAP: %w", err)
	}
	if err := backend.replaceFirewall(ctx, config, topology); err != nil {
		return err
	}
	return nil
}

func (backend *LinuxBackend) Cleanup(ctx context.Context, sandboxID string, config sandboxnetwork.Config) error {
	backend.applyDefaults()
	if err := validateDerivedConfig(sandboxID, config); err != nil {
		return err
	}
	links, err := backend.inspectLinks(ctx)
	if err != nil {
		return err
	}
	link, exists := findLink(links, config.TAPName)
	if exists {
		if err := validateOwnedTAP(link, sandboxID); err != nil {
			return err
		}
	}
	if err := backend.removeFirewall(ctx, config); err != nil {
		return err
	}
	if exists {
		if _, err := backend.run(ctx, backend.IPPath, []string{"link", "delete", "dev", config.TAPName}, nil); err != nil {
			return fmt.Errorf("delete Sandbox TAP: %w", err)
		}
	}
	return nil
}

type linuxLink struct {
	IfName   string `json:"ifname"`
	IfAlias  string `json:"ifalias"`
	LinkInfo struct {
		InfoKind string `json:"info_kind"`
		InfoData struct {
			Type string `json:"type"`
		} `json:"info_data"`
	} `json:"linkinfo"`
}

type linuxAddressLink struct {
	IfName      string `json:"ifname"`
	AddressInfo []struct {
		Family    string `json:"family"`
		Local     string `json:"local"`
		PrefixLen int    `json:"prefixlen"`
	} `json:"addr_info"`
}

func (backend *LinuxBackend) inspectLinks(ctx context.Context) ([]linuxLink, error) {
	contents, err := backend.run(ctx, backend.IPPath, []string{"-details", "-json", "link", "show"}, nil)
	if err != nil {
		return nil, fmt.Errorf("inspect Linux links: %w", err)
	}
	var links []linuxLink
	if err := decodeNativeJSON("Linux link inventory", contents, &links); err != nil {
		return nil, err
	}
	return links, nil
}

func (backend *LinuxBackend) inspectAddresses(ctx context.Context) ([]linuxAddressLink, error) {
	contents, err := backend.run(ctx, backend.IPPath, []string{"-json", "address", "show"}, nil)
	if err != nil {
		return nil, fmt.Errorf("inspect Linux interface addresses: %w", err)
	}
	var links []linuxAddressLink
	if err := decodeNativeJSON("Linux interface address inventory", contents, &links); err != nil {
		return nil, err
	}
	return links, nil
}

func validateNoCollision(sandboxID string, config sandboxnetwork.Config, links []linuxLink, addresses []linuxAddressLink) (bool, error) {
	link, exists := findLink(links, config.TAPName)
	if exists {
		if err := validateOwnedTAP(link, sandboxID); err != nil {
			return false, err
		}
	}
	desiredPrefix := netip.PrefixFrom(config.HostAddress, config.PrefixLength).Masked()
	for _, addressLink := range addresses {
		for _, info := range addressLink.AddressInfo {
			if info.Family != "inet" {
				continue
			}
			address, err := netip.ParseAddr(info.Local)
			if err != nil || !address.Is4() || info.PrefixLen < 0 || info.PrefixLen > 32 {
				return false, fmt.Errorf("Linux interface address %q/%d is invalid", info.Local, info.PrefixLen)
			}
			prefix := netip.PrefixFrom(address, info.PrefixLen).Masked()
			if addressLink.IfName != config.TAPName && (address == config.HostAddress || address == config.GuestAddress || prefix == desiredPrefix) {
				return false, fmt.Errorf("Sandbox network %s collides with interface %s", desiredPrefix, addressLink.IfName)
			}
		}
	}
	return exists, nil
}

func validateOwnedTAP(link linuxLink, sandboxID string) error {
	if link.IfAlias != tapAlias(sandboxID) {
		return fmt.Errorf("refusing to mutate TAP %s with ownership alias %q", link.IfName, link.IfAlias)
	}
	if link.LinkInfo.InfoKind != "tun" || link.LinkInfo.InfoData.Type != "tap" {
		return fmt.Errorf("refusing to mutate non-TAP link %s", link.IfName)
	}
	return nil
}

func findLink(links []linuxLink, name string) (linuxLink, bool) {
	for _, link := range links {
		if link.IfName == name {
			return link, true
		}
	}
	return linuxLink{}, false
}

func tapAlias(sandboxID string) string {
	return "nartctl:" + sandboxID
}

func validateDerivedConfig(sandboxID string, config sandboxnetwork.Config) error {
	if err := sandboxnetwork.Validate(config); err != nil {
		return err
	}
	derived, err := sandboxnetwork.ForSandbox(sandboxID)
	if err != nil {
		return err
	}
	if config != derived {
		return errors.New("network-helper configuration does not match the Sandbox-derived identity")
	}
	return nil
}

func (backend *LinuxBackend) replaceFirewall(ctx context.Context, config sandboxnetwork.Config, topology networkpolicy.Topology) error {
	tables, err := backend.listTables(ctx)
	if err != nil {
		return err
	}
	payload := renderFirewall(config, topology, tables)
	if _, err := backend.run(ctx, backend.NFTPath, []string{"-f", "-"}, []byte(payload)); err != nil {
		return fmt.Errorf("apply Sandbox nftables policy: %w", err)
	}
	return nil
}

func (backend *LinuxBackend) removeFirewall(ctx context.Context, config sandboxnetwork.Config) error {
	tables, err := backend.listTables(ctx)
	if err != nil {
		return err
	}
	filterName, natName := tableNames(config)
	var lines []string
	if tables["inet "+filterName] {
		lines = append(lines, "delete table inet "+filterName)
	}
	if tables["ip "+natName] {
		lines = append(lines, "delete table ip "+natName)
	}
	if len(lines) == 0 {
		return nil
	}
	if _, err := backend.run(ctx, backend.NFTPath, []string{"-f", "-"}, []byte(strings.Join(lines, "\n")+"\n")); err != nil {
		return fmt.Errorf("remove Sandbox nftables policy: %w", err)
	}
	return nil
}

func (backend *LinuxBackend) listTables(ctx context.Context) (map[string]bool, error) {
	contents, err := backend.run(ctx, backend.NFTPath, []string{"list", "tables"}, nil)
	if err != nil {
		return nil, fmt.Errorf("inspect nftables tables: %w", err)
	}
	result := map[string]bool{}
	for _, line := range strings.Split(string(contents), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 3 && fields[0] == "table" {
			result[fields[1]+" "+fields[2]] = true
		}
	}
	return result, nil
}

func tableNames(config sandboxnetwork.Config) (string, string) {
	return config.TAPName + "f", config.TAPName + "n"
}

func renderFirewall(config sandboxnetwork.Config, topology networkpolicy.Topology, tables map[string]bool) string {
	filterName, natName := tableNames(config)
	var result strings.Builder
	if tables["inet "+filterName] {
		fmt.Fprintf(&result, "delete table inet %s\n", filterName)
	}
	if tables["ip "+natName] {
		fmt.Fprintf(&result, "delete table ip %s\n", natName)
	}
	fmt.Fprintf(&result, "table inet %s {\n", filterName)
	fmt.Fprintf(&result, "  chain input { type filter hook input priority -20; policy accept; iifname \"%s\" counter drop; }\n", config.TAPName)
	fmt.Fprintln(&result, "  chain forward { type filter hook forward priority -20; policy accept;")
	fmt.Fprintf(&result, "    iifname \"%s\" meta nfproto ipv6 counter drop\n", config.TAPName)
	fmt.Fprintf(&result, "    iifname \"%s\" ip daddr { %s } counter drop\n", config.TAPName, strings.Join(deniedIPv4Prefixes(topology), ", "))
	fmt.Fprintf(&result, "    iifname \"%s\" counter accept\n", config.TAPName)
	fmt.Fprintf(&result, "    oifname \"%s\" ct state established,related counter accept\n", config.TAPName)
	fmt.Fprintf(&result, "    oifname \"%s\" counter drop\n", config.TAPName)
	fmt.Fprintln(&result, "  }")
	fmt.Fprintln(&result, "}")
	fmt.Fprintf(&result, "table ip %s {\n", natName)
	fmt.Fprintln(&result, "  chain postrouting { type nat hook postrouting priority srcnat; policy accept;")
	fmt.Fprintf(&result, "    ip saddr %s counter masquerade\n", config.GuestAddress)
	fmt.Fprintln(&result, "  }")
	fmt.Fprintln(&result, "}")
	return result.String()
}

func deniedIPv4Prefixes(topology networkpolicy.Topology) []string {
	values := map[netip.Prefix]struct{}{}
	for _, value := range []string{
		"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16",
		"172.16.0.0/12", "192.0.0.0/24", "192.168.0.0/16", "198.18.0.0/15",
		"224.0.0.0/4", "240.0.0.0/4",
	} {
		values[netip.MustParsePrefix(value)] = struct{}{}
	}
	for _, address := range append(topology.HostInterfaceAddresses, topology.Gateways...) {
		address = address.Unmap()
		if address.Is4() {
			values[netip.PrefixFrom(address, 32)] = struct{}{}
		}
	}
	for _, prefix := range topology.OnLinkPrefixes {
		prefix = prefix.Masked()
		if prefix.Addr().Is4() && prefix.Bits() > 0 {
			values[prefix] = struct{}{}
		}
	}
	result := make([]string, 0, len(values))
	for prefix := range values {
		result = append(result, prefix.String())
	}
	sort.Strings(result)
	return result
}

func (backend *LinuxBackend) applyDefaults() {
	if backend.IPPath == "" {
		backend.IPPath = "/usr/sbin/ip"
	}
	if backend.NFTPath == "" {
		backend.NFTPath = "/usr/sbin/nft"
	}
	if backend.SysctlPath == "" {
		backend.SysctlPath = "/usr/sbin/sysctl"
	}
	if backend.Run == nil {
		backend.Run = runNativeCommand
	}
}

func (backend *LinuxBackend) run(ctx context.Context, name string, arguments []string, input []byte) ([]byte, error) {
	return backend.Run(ctx, name, append([]string(nil), arguments...), append([]byte(nil), input...))
}

func runNativeCommand(ctx context.Context, name string, arguments []string, input []byte) ([]byte, error) {
	command := exec.CommandContext(ctx, name, arguments...)
	if input != nil {
		command.Stdin = bytes.NewReader(input)
	}
	output, err := command.CombinedOutput()
	if len(output) > maximumNativeCommandOutputBytes {
		return nil, fmt.Errorf("command output exceeds %d bytes", maximumNativeCommandOutputBytes)
	}
	if err != nil {
		return nil, fmt.Errorf("run %q: %w: %s", name, err, strings.TrimSpace(string(output)))
	}
	return output, nil
}

func decodeNativeJSON(label string, contents []byte, target any) error {
	if len(contents) > maximumNativeCommandOutputBytes {
		return fmt.Errorf("%s exceeds %d bytes", label, maximumNativeCommandOutputBytes)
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
