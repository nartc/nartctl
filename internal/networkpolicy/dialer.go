package networkpolicy

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
)

// Resolver is the narrow DNS seam used to re-evaluate every answer at
// connection time.
type Resolver interface {
	LookupNetIP(context.Context, string, string) ([]netip.Addr, error)
}

// ExactDialer dials an already resolved numeric endpoint.
type ExactDialer interface {
	DialContext(context.Context, string, string) (net.Conn, error)
}

// TCPDialer resolves, authorizes, and then dials only numeric IP endpoints.
// It never gives an unchecked hostname back to the underlying dialer.
type TCPDialer struct {
	Policy   Policy
	Resolver Resolver
	Dialer   ExactDialer
}

// DialContext supports TCP destinations and applies the policy to every DNS
// answer before the first Host socket is created.
func (dialer TCPDialer) DialContext(ctx context.Context, network, endpoint string) (net.Conn, error) {
	if network != "tcp" && network != "tcp4" && network != "tcp6" {
		return nil, fmt.Errorf("network policy dialer does not support %q", network)
	}
	host, port, err := net.SplitHostPort(endpoint)
	if err != nil || host == "" || port == "" {
		return nil, fmt.Errorf("split destination endpoint %q: %w", endpoint, err)
	}
	addresses, err := dialer.resolve(ctx, host)
	if err != nil {
		return nil, err
	}
	for _, address := range addresses {
		if err := dialer.Policy.Authorize(address); err != nil {
			return nil, fmt.Errorf("authorize %q DNS result: %w", host, err)
		}
	}
	underlying := dialer.Dialer
	if underlying == nil {
		underlying = &net.Dialer{}
	}
	var failures []error
	for _, address := range addresses {
		if network == "tcp4" && !address.Is4() || network == "tcp6" && !address.Is6() {
			continue
		}
		numericEndpoint := net.JoinHostPort(address.String(), port)
		connection, err := underlying.DialContext(ctx, network, numericEndpoint)
		if err == nil {
			return connection, nil
		}
		failures = append(failures, fmt.Errorf("dial %s: %w", numericEndpoint, err))
	}
	if len(failures) == 0 {
		return nil, fmt.Errorf("destination %q has no addresses for network %s", host, network)
	}
	return nil, fmt.Errorf("dial authorized destination %q: %w", host, errors.Join(failures...))
}

func (dialer TCPDialer) resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	if literal, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{literal.Unmap()}, nil
	}
	resolver := dialer.Resolver
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	addresses, err := resolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, fmt.Errorf("resolve destination %q: %w", host, err)
	}
	unique := make([]netip.Addr, 0, len(addresses))
	seen := make(map[netip.Addr]struct{}, len(addresses))
	for _, address := range addresses {
		address = address.Unmap()
		if _, duplicate := seen[address]; duplicate {
			continue
		}
		seen[address] = struct{}{}
		unique = append(unique, address)
	}
	if len(unique) == 0 {
		return nil, fmt.Errorf("destination %q resolved to no addresses", host)
	}
	return unique, nil
}
