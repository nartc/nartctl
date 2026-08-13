// Package networkpolicy enforces the shared Guest egress destination boundary
// before a Host socket is created.
package networkpolicy

import (
	"errors"
	"fmt"
	"net/netip"
)

// DenyReason is stable diagnostic evidence for why a destination was rejected.
type DenyReason string

const (
	DenyInvalidDestination DenyReason = "invalid-destination"
	DenyControlAddress     DenyReason = "host-or-control-address"
	DenyMetadata           DenyReason = "metadata-address"
	DenyLoopback           DenyReason = "loopback-address"
	DenyLinkLocal          DenyReason = "link-local-address"
	DenyMulticast          DenyReason = "multicast-address"
	DenyPrivate            DenyReason = "private-address"
	DenyTailscale          DenyReason = "tailscale-address"
	DenyHostInterface      DenyReason = "host-interface-address"
	DenyOnLink             DenyReason = "host-on-link-prefix"
	DenyGateway            DenyReason = "gateway-address"
	DenyPeerGuest          DenyReason = "peer-guest-prefix"
	DenyLocalPublicAlias   DenyReason = "local-public-alias"
	DenyTemplate           DenyReason = "template-denied-prefix"
)

var (
	metadataPrefixes  = mustPrefixes("169.254.169.254/32", "fd00:ec2::254/128")
	tailscalePrefixes = mustPrefixes("100.64.0.0/10", "fd7a:115c:a1e0::/48")
)

// Config contains the Host- and Template-specific facts that complement the
// policy's unconditional special-purpose address denials.
type Config struct {
	ControlAddresses       []netip.Addr
	HostInterfaceAddresses []netip.Addr
	OnLinkPrefixes         []netip.Prefix
	Gateways               []netip.Addr
	PeerGuestPrefixes      []netip.Prefix
	LocalPublicAliases     []netip.Addr
	TemplateDeniedPrefixes []netip.Prefix
}

// Policy is an immutable, validated destination policy.
type Policy struct {
	controlAddresses       map[netip.Addr]struct{}
	hostInterfaceAddresses map[netip.Addr]struct{}
	onLinkPrefixes         []netip.Prefix
	gateways               map[netip.Addr]struct{}
	peerGuestPrefixes      []netip.Prefix
	localPublicAliases     map[netip.Addr]struct{}
	templateDeniedPrefixes []netip.Prefix
}

// DeniedError reports a rejected exact destination without hiding which rule
// enforced the boundary.
type DeniedError struct {
	Address netip.Addr
	Reason  DenyReason
}

func (err *DeniedError) Error() string {
	return fmt.Sprintf("destination %s is denied by %s", err.Address, err.Reason)
}

// New validates and freezes a destination policy.
func New(config Config) (Policy, error) {
	control, err := addressSet("control address", config.ControlAddresses)
	if err != nil {
		return Policy{}, err
	}
	hostInterfaces, err := addressSet("Host interface address", config.HostInterfaceAddresses)
	if err != nil {
		return Policy{}, err
	}
	gateways, err := addressSet("gateway address", config.Gateways)
	if err != nil {
		return Policy{}, err
	}
	aliases, err := addressSet("local public alias", config.LocalPublicAliases)
	if err != nil {
		return Policy{}, err
	}
	onLink, err := prefixes("Host on-link prefix", config.OnLinkPrefixes)
	if err != nil {
		return Policy{}, err
	}
	peerGuests, err := prefixes("peer Guest prefix", config.PeerGuestPrefixes)
	if err != nil {
		return Policy{}, err
	}
	templateDenied, err := prefixes("Template-denied prefix", config.TemplateDeniedPrefixes)
	if err != nil {
		return Policy{}, err
	}
	return Policy{
		controlAddresses:       control,
		hostInterfaceAddresses: hostInterfaces,
		onLinkPrefixes:         onLink,
		gateways:               gateways,
		peerGuestPrefixes:      peerGuests,
		localPublicAliases:     aliases,
		templateDeniedPrefixes: templateDenied,
	}, nil
}

// Authorize applies the policy to the exact address that would be dialed.
func (policy Policy) Authorize(address netip.Addr) error {
	address = address.Unmap()
	if !address.IsValid() || address.Zone() != "" || address.IsUnspecified() {
		return denied(address, DenyInvalidDestination)
	}
	if containsAddress(policy.controlAddresses, address) {
		return denied(address, DenyControlAddress)
	}
	if containsPrefix(metadataPrefixes, address) {
		return denied(address, DenyMetadata)
	}
	if address.IsLoopback() {
		return denied(address, DenyLoopback)
	}
	if address.IsLinkLocalUnicast() || address.IsLinkLocalMulticast() {
		return denied(address, DenyLinkLocal)
	}
	if address.IsMulticast() {
		return denied(address, DenyMulticast)
	}
	if containsPrefix(tailscalePrefixes, address) {
		return denied(address, DenyTailscale)
	}
	if address.IsPrivate() {
		return denied(address, DenyPrivate)
	}
	if containsAddress(policy.hostInterfaceAddresses, address) {
		return denied(address, DenyHostInterface)
	}
	if containsPrefix(policy.onLinkPrefixes, address) {
		return denied(address, DenyOnLink)
	}
	if containsAddress(policy.gateways, address) {
		return denied(address, DenyGateway)
	}
	if containsPrefix(policy.peerGuestPrefixes, address) {
		return denied(address, DenyPeerGuest)
	}
	if containsAddress(policy.localPublicAliases, address) {
		return denied(address, DenyLocalPublicAlias)
	}
	if containsPrefix(policy.templateDeniedPrefixes, address) {
		return denied(address, DenyTemplate)
	}
	if !address.IsGlobalUnicast() {
		return denied(address, DenyInvalidDestination)
	}
	return nil
}

func denied(address netip.Addr, reason DenyReason) error {
	return &DeniedError{Address: address, Reason: reason}
}

func addressSet(label string, addresses []netip.Addr) (map[netip.Addr]struct{}, error) {
	set := make(map[netip.Addr]struct{}, len(addresses))
	for _, address := range addresses {
		address = address.Unmap()
		if !address.IsValid() || address.Zone() != "" {
			return nil, fmt.Errorf("%s %q is invalid", label, address)
		}
		set[address] = struct{}{}
	}
	return set, nil
}

func prefixes(label string, values []netip.Prefix) ([]netip.Prefix, error) {
	result := make([]netip.Prefix, 0, len(values))
	for _, prefix := range values {
		if !prefix.IsValid() || prefix.Addr().Zone() != "" || prefix != prefix.Masked() {
			return nil, fmt.Errorf("%s %q is invalid or noncanonical", label, prefix)
		}
		if prefix.Addr().Is4In6() {
			return nil, fmt.Errorf("%s %q must use canonical IPv4 notation", label, prefix)
		}
		result = append(result, prefix)
	}
	return result, nil
}

func containsAddress(addresses map[netip.Addr]struct{}, address netip.Addr) bool {
	_, ok := addresses[address]
	return ok
}

func containsPrefix(prefixes []netip.Prefix, address netip.Addr) bool {
	for _, prefix := range prefixes {
		if prefix.Contains(address) {
			return true
		}
	}
	return false
}

func mustPrefixes(values ...string) []netip.Prefix {
	prefixes := make([]netip.Prefix, 0, len(values))
	for _, value := range values {
		prefix, err := netip.ParsePrefix(value)
		if err != nil {
			panic(errors.New("invalid built-in network policy prefix: " + value))
		}
		prefixes = append(prefixes, prefix)
	}
	return prefixes
}
