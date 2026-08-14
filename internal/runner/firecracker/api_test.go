package firecracker

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

type recordingTransport struct {
	paths  []string
	bodies map[string]map[string]any
}

func (transport *recordingTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	defer request.Body.Close()
	var body map[string]any
	if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
		return nil, err
	}
	transport.paths = append(transport.paths, request.Method+" "+request.URL.Path)
	if transport.bodies == nil {
		transport.bodies = make(map[string]map[string]any)
	}
	transport.bodies[request.URL.Path] = body
	return &http.Response{
		StatusCode: http.StatusNoContent,
		Status:     "204 No Content",
		Header:     make(http.Header),
		Body:       io.NopCloser(bytes.NewReader(nil)),
		Request:    request,
	}, nil
}

func TestUnixAPIClientConfiguresNetworkBeforeStarting(t *testing.T) {
	t.Parallel()

	network, err := NetworkForSandbox("33333333-3333-4333-8333-333333333333")
	if err != nil {
		t.Fatal(err)
	}
	transport := &recordingTransport{}
	err = (UnixAPIClient{Transport: transport}).ConfigureAndStart(context.Background(), BootConfiguration{
		APISocketPath: "/runtime/fc.sock",
		KernelPath:    "/opt/nartctl/kernel/vmlinux",
		DiskPath:      "/var/lib/nartctl/sandboxes/one/disk.raw",
		VsockPath:     "/var/lib/nartctl/runtime/one/guest.vsock",
		BootArgs:      "init=/sbin/nartctl-guest ip=198.19.216.138::198.19.216.137:255.255.255.252:nartctl:eth0:off",
		VCPUCount:     2,
		MemoryMiB:     512,
		GuestCID:      3,
		Network:       &network,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"PUT /machine-config",
		"PUT /boot-source",
		"PUT /drives/rootfs",
		"PUT /network-interfaces/eth0",
		"PUT /vsock",
		"PUT /actions",
	}
	if !reflect.DeepEqual(transport.paths, want) {
		t.Fatalf("request order = %#v, want %#v", transport.paths, want)
	}
	body := transport.bodies["/network-interfaces/eth0"]
	if body["iface_id"] != "eth0" || body["host_dev_name"] != network.TAPName || body["guest_mac"] != network.GuestMAC {
		t.Fatalf("network request body = %#v", body)
	}
}

func TestUnixAPIClientConfiguresAndStartsInRequiredOrder(t *testing.T) {
	t.Parallel()

	transport := &recordingTransport{}
	err := (UnixAPIClient{Transport: transport}).ConfigureAndStart(context.Background(), BootConfiguration{
		APISocketPath: "/runtime/fc.sock",
		KernelPath:    "/opt/nartctl/kernel/vmlinux",
		DiskPath:      "/var/lib/nartctl/sandboxes/one/disk.raw",
		VsockPath:     "/var/lib/nartctl/runtime/one/guest.vsock",
		BootArgs:      "init=/sbin/nartctl-guest",
		VCPUCount:     2,
		MemoryMiB:     512,
		GuestCID:      3,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"PUT /machine-config",
		"PUT /boot-source",
		"PUT /drives/rootfs",
		"PUT /vsock",
		"PUT /actions",
	}
	if !reflect.DeepEqual(transport.paths, want) {
		t.Fatalf("request order = %#v, want %#v", transport.paths, want)
	}
}

func TestPollSocketWaiterRejectsRegularFiles(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "fc.sock")
	if err := os.WriteFile(path, []byte("not a socket"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := (PollSocketWaiter{}).Wait(context.Background(), path); err == nil {
		t.Fatal("regular API path was accepted")
	}
}
