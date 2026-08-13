package networkpolicy

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"reflect"
	"strings"
	"testing"
)

func TestPolicyRejectsUnconditionalSpecialPurposeDestinations(t *testing.T) {
	t.Parallel()

	policy, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		address string
		reason  DenyReason
	}{
		{"0.0.0.0", DenyInvalidDestination},
		{"::", DenyInvalidDestination},
		{"127.0.0.1", DenyLoopback},
		{"::1", DenyLoopback},
		{"169.254.169.254", DenyMetadata},
		{"fd00:ec2::254", DenyMetadata},
		{"169.254.10.20", DenyLinkLocal},
		{"fe80::1", DenyLinkLocal},
		{"239.1.1.1", DenyMulticast},
		{"ff02::1", DenyLinkLocal},
		{"10.20.30.40", DenyPrivate},
		{"172.20.30.40", DenyPrivate},
		{"192.168.1.1", DenyPrivate},
		{"fc12::1", DenyPrivate},
		{"100.74.237.107", DenyTailscale},
		{"fd7a:115c:a1e0::1", DenyTailscale},
		{"::ffff:127.0.0.1", DenyLoopback},
	}
	for _, test := range tests {
		t.Run(test.address, func(t *testing.T) {
			err := policy.Authorize(netip.MustParseAddr(test.address))
			var denied *DeniedError
			if !errors.As(err, &denied) || denied.Reason != test.reason {
				t.Fatalf("Authorize(%s) error = %v, want reason %s", test.address, err, test.reason)
			}
		})
	}
	if err := policy.Authorize(netip.MustParseAddr("8.8.8.8")); err != nil {
		t.Fatalf("public Internet address was denied: %v", err)
	}
	if err := policy.Authorize(netip.MustParseAddr("2606:4700:4700::1111")); err != nil {
		t.Fatalf("public IPv6 Internet address was denied: %v", err)
	}
}

func TestPolicyRejectsHostTemplateAndPeerFacts(t *testing.T) {
	t.Parallel()

	policy, err := New(Config{
		ControlAddresses:       []netip.Addr{netip.MustParseAddr("198.51.100.1")},
		HostInterfaceAddresses: []netip.Addr{netip.MustParseAddr("198.51.100.2")},
		OnLinkPrefixes:         []netip.Prefix{netip.MustParsePrefix("2001:db8:abcd::/48")},
		Gateways:               []netip.Addr{netip.MustParseAddr("198.51.100.3")},
		PeerGuestPrefixes:      []netip.Prefix{netip.MustParsePrefix("198.18.0.0/24")},
		LocalPublicAliases:     []netip.Addr{netip.MustParseAddr("198.51.100.4")},
		TemplateDeniedPrefixes: []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24")},
	})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		address string
		reason  DenyReason
	}{
		{"198.51.100.1", DenyControlAddress},
		{"198.51.100.2", DenyHostInterface},
		{"2001:db8:abcd::55", DenyOnLink},
		{"198.51.100.3", DenyGateway},
		{"198.18.0.42", DenyPeerGuest},
		{"198.51.100.4", DenyLocalPublicAlias},
		{"203.0.113.9", DenyTemplate},
	}
	for _, test := range tests {
		err := policy.Authorize(netip.MustParseAddr(test.address))
		var denied *DeniedError
		if !errors.As(err, &denied) || denied.Reason != test.reason {
			t.Fatalf("Authorize(%s) error = %v, want reason %s", test.address, err, test.reason)
		}
	}
}

func TestPolicyRejectsNoncanonicalConfiguration(t *testing.T) {
	t.Parallel()

	if _, err := New(Config{ControlAddresses: []netip.Addr{{}}}); err == nil {
		t.Fatal("invalid control address was accepted")
	}
	if _, err := New(Config{OnLinkPrefixes: []netip.Prefix{netip.MustParsePrefix("192.0.2.17/24")}}); err == nil {
		t.Fatal("noncanonical on-link prefix was accepted")
	}
	if _, err := New(Config{PeerGuestPrefixes: []netip.Prefix{netip.MustParsePrefix("::ffff:192.0.2.0/120")}}); err == nil {
		t.Fatal("IPv4-mapped peer prefix was accepted")
	}
}

type fakeResolver struct {
	addresses []netip.Addr
	hosts     []string
}

func (resolver *fakeResolver) LookupNetIP(_ context.Context, network, host string) ([]netip.Addr, error) {
	if network != "ip" {
		return nil, errors.New("unexpected lookup network")
	}
	resolver.hosts = append(resolver.hosts, host)
	return resolver.addresses, nil
}

type fakeExactDialer struct {
	endpoints []string
	failures  int
}

func (dialer *fakeExactDialer) DialContext(_ context.Context, network, endpoint string) (net.Conn, error) {
	if !strings.HasPrefix(network, "tcp") {
		return nil, errors.New("unexpected dial network")
	}
	dialer.endpoints = append(dialer.endpoints, endpoint)
	if len(dialer.endpoints) <= dialer.failures {
		return nil, errors.New("fixture connection failure")
	}
	left, right := net.Pipe()
	_ = right.Close()
	return left, nil
}

func TestTCPDialerChecksEveryDNSResultBeforeDialing(t *testing.T) {
	t.Parallel()

	policy, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	resolver := &fakeResolver{addresses: []netip.Addr{
		netip.MustParseAddr("203.0.113.10"),
		netip.MustParseAddr("192.168.1.20"),
	}}
	exact := &fakeExactDialer{}
	_, err = (TCPDialer{Policy: policy, Resolver: resolver, Dialer: exact}).DialContext(
		context.Background(), "tcp", "git.example:22",
	)
	var denied *DeniedError
	if !errors.As(err, &denied) || denied.Reason != DenyPrivate {
		t.Fatalf("mixed DNS answer error = %v, want private-address denial", err)
	}
	if len(exact.endpoints) != 0 {
		t.Fatalf("dialer created a socket before authorizing every answer: %#v", exact.endpoints)
	}
}

func TestTCPDialerDialsOnlyAuthorizedNumericEndpoints(t *testing.T) {
	t.Parallel()

	policy, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	resolver := &fakeResolver{addresses: []netip.Addr{
		netip.MustParseAddr("203.0.113.10"),
		netip.MustParseAddr("203.0.113.11"),
		netip.MustParseAddr("203.0.113.10"),
	}}
	exact := &fakeExactDialer{failures: 1}
	connection, err := (TCPDialer{Policy: policy, Resolver: resolver, Dialer: exact}).DialContext(
		context.Background(), "tcp", "git.example:22",
	)
	if err != nil {
		t.Fatal(err)
	}
	_ = connection.Close()
	if !reflect.DeepEqual(resolver.hosts, []string{"git.example"}) {
		t.Fatalf("resolver hosts = %#v", resolver.hosts)
	}
	if !reflect.DeepEqual(exact.endpoints, []string{"203.0.113.10:22", "203.0.113.11:22"}) {
		t.Fatalf("exact endpoints = %#v", exact.endpoints)
	}
}

func TestTCPDialerAuthorizesLiteralsWithoutDNS(t *testing.T) {
	t.Parallel()

	policy, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	resolver := &fakeResolver{addresses: []netip.Addr{netip.MustParseAddr("192.168.1.1")}}
	exact := &fakeExactDialer{}
	connection, err := (TCPDialer{Policy: policy, Resolver: resolver, Dialer: exact}).DialContext(
		context.Background(), "tcp6", "[2606:4700:4700::1111]:443",
	)
	if err != nil {
		t.Fatal(err)
	}
	_ = connection.Close()
	if len(resolver.hosts) != 0 {
		t.Fatalf("literal destination unexpectedly used DNS: %#v", resolver.hosts)
	}
	if !reflect.DeepEqual(exact.endpoints, []string{"[2606:4700:4700::1111]:443"}) {
		t.Fatalf("exact endpoints = %#v", exact.endpoints)
	}
}
