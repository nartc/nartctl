package networkhelper

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/nartc/nartctl/internal/sandboxnetwork"
)

const linuxBackendSandboxID = "123e4567-e89b-42d3-a456-426614174000"

type recordedNativeCall struct {
	name  string
	args  []string
	input string
}

type fakeNativeRunner struct {
	calls    []recordedNativeCall
	outputs  map[string][]byte
	failures map[string]error
}

func (runner *fakeNativeRunner) run(_ context.Context, name string, arguments []string, input []byte) ([]byte, error) {
	call := recordedNativeCall{name: name, args: append([]string(nil), arguments...), input: string(input)}
	runner.calls = append(runner.calls, call)
	key := commandKey(name, arguments)
	if err := runner.failures[key]; err != nil {
		return nil, err
	}
	if output, ok := runner.outputs[key]; ok {
		return append([]byte(nil), output...), nil
	}
	return nil, nil
}

func TestLinuxBackendInitializeAndProbe(t *testing.T) {
	t.Parallel()

	runner := &fakeNativeRunner{outputs: map[string][]byte{
		"/fixture/sysctl -n net.ipv4.ip_forward": []byte("1\n"),
	}}
	backend := fixtureLinuxBackend(runner)
	if err := backend.Initialize(context.Background()); err != nil {
		t.Fatalf("Initialize() error = %v", err)
	}
	want := []recordedNativeCall{
		{name: "/fixture/sysctl", args: []string{"-w", "net.ipv4.ip_forward=1"}},
		{name: "/fixture/ip", args: []string{"-Version"}},
		{name: "/fixture/nft", args: []string{"--version"}},
		{name: "/fixture/sysctl", args: []string{"-n", "net.ipv4.ip_forward"}},
	}
	if !reflect.DeepEqual(runner.calls, want) {
		t.Fatalf("native calls = %#v, want %#v", runner.calls, want)
	}
}

func TestLinuxBackendSetupCreatesOwnedTAPAndAtomicPolicy(t *testing.T) {
	t.Parallel()

	config := mustNetworkConfig(t)
	runner := setupFixtureRunner(config)
	backend := fixtureLinuxBackend(runner)
	if err := backend.Setup(context.Background(), linuxBackendSandboxID, config); err != nil {
		t.Fatalf("Setup() error = %v", err)
	}

	wantMutationArguments := [][]string{
		{"tuntap", "add", "dev", config.TAPName, "mode", "tap", "user", "967"},
		{"link", "set", "dev", config.TAPName, "alias", "nartctl:" + linuxBackendSandboxID},
		{"address", "replace", config.HostAddress.String() + "/30", "dev", config.TAPName},
		{"link", "set", "dev", config.TAPName, "up"},
	}
	for _, arguments := range wantMutationArguments {
		if !hasCall(runner.calls, "/fixture/ip", arguments) {
			t.Errorf("missing exact ip mutation %q", strings.Join(arguments, " "))
		}
	}
	nftCall := findCall(t, runner.calls, "/fixture/nft", []string{"-f", "-"})
	for _, fragment := range []string{
		"delete table inet " + config.TAPName + "f",
		"delete table ip " + config.TAPName + "n",
		"iifname \"" + config.TAPName + "\" counter drop",
		"meta nfproto ipv6 counter drop",
		"ip daddr { ",
		"100.64.0.0/10",
		"169.254.0.0/16",
		"192.168.68.0/22",
		"192.168.68.1/32",
		"198.18.0.0/15",
		"oifname \"" + config.TAPName + "\" ct state established,related counter accept",
		"ip saddr " + config.GuestAddress.String() + " counter masquerade",
	} {
		if !strings.Contains(nftCall.input, fragment) {
			t.Errorf("nftables batch does not contain %q:\n%s", fragment, nftCall.input)
		}
	}
}

func TestLinuxBackendRejectsUnownedTAPBeforeMutation(t *testing.T) {
	t.Parallel()

	config := mustNetworkConfig(t)
	runner := setupFixtureRunner(config)
	runner.outputs[commandKey("/fixture/ip", []string{"-details", "-json", "link", "show"})] = []byte(fmt.Sprintf(`[
		{"ifname":%q,"ifalias":"somebody-else","linkinfo":{"info_kind":"tun","info_data":{"type":"tap"}}}
	]`, config.TAPName))
	backend := fixtureLinuxBackend(runner)
	err := backend.Setup(context.Background(), linuxBackendSandboxID, config)
	if err == nil || !strings.Contains(err.Error(), "refusing to mutate TAP") {
		t.Fatalf("Setup() error = %v, want ownership rejection", err)
	}
	for _, call := range runner.calls {
		if call.name == "/fixture/nft" && reflect.DeepEqual(call.args, []string{"-f", "-"}) {
			t.Fatalf("Setup() mutated nftables after collision: %#v", call)
		}
		if call.name == "/fixture/ip" && len(call.args) > 0 && (call.args[0] == "tuntap" || call.args[0] == "link" || call.args[0] == "address") {
			t.Fatalf("Setup() mutated a link after collision: %#v", call)
		}
	}
}

func TestLinuxBackendRollsBackNewTAPWhenFirewallFails(t *testing.T) {
	t.Parallel()

	config := mustNetworkConfig(t)
	runner := setupFixtureRunner(config)
	runner.failures[commandKey("/fixture/nft", []string{"-f", "-"})] = errors.New("fixture nft failure")
	backend := fixtureLinuxBackend(runner)
	err := backend.Setup(context.Background(), linuxBackendSandboxID, config)
	if err == nil || !strings.Contains(err.Error(), "apply Sandbox nftables policy") {
		t.Fatalf("Setup() error = %v, want nftables failure", err)
	}
	last := runner.calls[len(runner.calls)-1]
	if last.name != "/fixture/ip" || !reflect.DeepEqual(last.args, []string{"link", "delete", "dev", config.TAPName}) {
		t.Fatalf("last rollback call = %#v", last)
	}
}

func TestLinuxBackendCleanupIsIdempotentAndOwnershipChecked(t *testing.T) {
	t.Parallel()

	config := mustNetworkConfig(t)
	runner := &fakeNativeRunner{outputs: map[string][]byte{
		commandKey("/fixture/ip", []string{"-details", "-json", "link", "show"}): []byte("[]"),
		commandKey("/fixture/nft", []string{"list", "tables"}):                   []byte(""),
	}}
	backend := fixtureLinuxBackend(runner)
	if err := backend.Cleanup(context.Background(), linuxBackendSandboxID, config); err != nil {
		t.Fatalf("Cleanup() error = %v", err)
	}
	if len(runner.calls) != 2 {
		t.Fatalf("Cleanup() calls = %#v, want read-only idempotent inspection", runner.calls)
	}
}

func fixtureLinuxBackend(runner *fakeNativeRunner) *LinuxBackend {
	if runner.outputs == nil {
		runner.outputs = map[string][]byte{}
	}
	if runner.failures == nil {
		runner.failures = map[string]error{}
	}
	return &LinuxBackend{
		IPPath: "/fixture/ip", NFTPath: "/fixture/nft", SysctlPath: "/fixture/sysctl",
		OwnerUID: 967, Run: runner.run,
	}
}

func setupFixtureRunner(config sandboxnetwork.Config) *fakeNativeRunner {
	return &fakeNativeRunner{failures: map[string]error{}, outputs: map[string][]byte{
		commandKey("/fixture/ip", []string{"-json", "address", "show"}): []byte(`[
			{"ifname":"lo","flags":["LOOPBACK"],"addr_info":[{"family":"inet","local":"127.0.0.1","prefixlen":8}]},
			{"ifname":"enp0s31f6","addr_info":[{"family":"inet","local":"192.168.68.66","prefixlen":22}]}
		]`),
		commandKey("/fixture/ip", []string{"-json", "-4", "route", "show", "table", "all"}): []byte(`[
			{"dst":"default","gateway":"192.168.68.1"},
			{"dst":"192.168.68.0/22"}
		]`),
		commandKey("/fixture/ip", []string{"-json", "-6", "route", "show", "table", "all"}): []byte("[]"),
		commandKey("/fixture/ip", []string{"-details", "-json", "link", "show"}):            []byte("[]"),
		commandKey("/fixture/nft", []string{"list", "tables"}): []byte(fmt.Sprintf(
			"table inet %sf\ntable ip %sn\n", config.TAPName, config.TAPName,
		)),
	}}
}

func mustNetworkConfig(t *testing.T) sandboxnetwork.Config {
	t.Helper()
	config, err := sandboxnetwork.ForSandbox(linuxBackendSandboxID)
	if err != nil {
		t.Fatal(err)
	}
	return config
}

func commandKey(name string, arguments []string) string {
	return name + " " + strings.Join(arguments, " ")
}

func hasCall(calls []recordedNativeCall, name string, arguments []string) bool {
	for _, call := range calls {
		if call.name == name && reflect.DeepEqual(call.args, arguments) {
			return true
		}
	}
	return false
}

func findCall(t *testing.T, calls []recordedNativeCall, name string, arguments []string) recordedNativeCall {
	t.Helper()
	for _, call := range calls {
		if call.name == name && reflect.DeepEqual(call.args, arguments) {
			return call
		}
	}
	t.Fatalf("missing call %s %s", name, strings.Join(arguments, " "))
	return recordedNativeCall{}
}
