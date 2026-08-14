package guest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nartc/nartctl/internal/sandboxnetwork"
)

func TestParseBootParametersReadsPinnedGuestIdentity(t *testing.T) {
	t.Parallel()

	parameters, err := ParseBootParameters(
		"console=ttyS0 " +
			"nartctl.sandbox_id=33333333-3333-4333-8333-333333333333 " +
			"nartctl.prepared_image_revision=simple-linux-amd64-v1 " +
			"nartctl.configured_template_revision_id=aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa " +
			"nartctl.guest_dial=vsock:2:1024",
	)
	if err != nil {
		t.Fatal(err)
	}
	if parameters.SandboxID != "33333333-3333-4333-8333-333333333333" || parameters.DialTarget != "vsock:2:1024" {
		t.Fatalf("parameters = %#v", parameters)
	}
}

func TestParseBootParametersRejectsMissingIdentity(t *testing.T) {
	t.Parallel()

	if _, err := ParseBootParameters("nartctl.guest_dial=vsock:2:1024"); err == nil {
		t.Fatal("incomplete Guest boot identity was accepted")
	}
}

func TestParseAndConfigureNetworkBootstrap(t *testing.T) {
	t.Parallel()

	network, err := sandboxnetwork.ForSandbox("33333333-3333-4333-8333-333333333333")
	if err != nil {
		t.Fatal(err)
	}
	networkArguments, err := sandboxnetwork.KernelBootArgs(network)
	if err != nil {
		t.Fatal(err)
	}
	parameters, err := ParseBootParameters(
		"nartctl.sandbox_id=33333333-3333-4333-8333-333333333333 " +
			"nartctl.prepared_image_revision=simple-linux-amd64-v1 " +
			"nartctl.configured_template_revision_id=aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa " +
			"nartctl.guest_dial=vsock:2:1024 " + networkArguments,
	)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := ConfigureNetworkBootstrap(root, parameters); err != nil {
		t.Fatal(err)
	}
	resolver, err := os.ReadFile(filepath.Join(root, "etc", "resolv.conf"))
	if err != nil {
		t.Fatal(err)
	}
	if string(resolver) != "nameserver 1.1.1.1\nnameserver 1.0.0.1\n" {
		t.Fatalf("resolv.conf = %q", resolver)
	}
	knownHostsPath := filepath.Join(root, "etc", "ssh", "ssh_known_hosts")
	knownHosts, err := os.ReadFile(knownHostsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(knownHosts) != sandboxnetwork.GitHubSSHKnownHost+"\n" {
		t.Fatalf("ssh_known_hosts = %q", knownHosts)
	}
	info, err := os.Stat(knownHostsPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("ssh_known_hosts mode = %o", info.Mode().Perm())
	}
}

func TestParseBootParametersRejectsUnpinnedKnownHosts(t *testing.T) {
	t.Parallel()

	commandLine := strings.Join([]string{
		"nartctl.sandbox_id=33333333-3333-4333-8333-333333333333",
		"nartctl.prepared_image_revision=simple-linux-amd64-v1",
		"nartctl.configured_template_revision_id=aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
		"nartctl.guest_dial=vsock:2:1024",
		"nartctl.dns_servers=1.1.1.1",
		"nartctl.ssh_known_hosts=Z2l0aHViLmNvbSBzc2gtZWQyNTUxOSBiYWQ",
	}, " ")
	if _, err := ParseBootParameters(commandLine); err == nil {
		t.Fatal("unpinned Guest known_hosts was accepted")
	}
}
