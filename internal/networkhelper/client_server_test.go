package networkhelper

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nartc/nartctl/internal/sandboxnetwork"
)

const networkTestSandboxID = "33333333-3333-4333-8333-333333333333"

type recordingBackend struct {
	mu       sync.Mutex
	probes   int
	setups   []sandboxnetwork.Config
	cleanups []sandboxnetwork.Config
	err      error
}

func (backend *recordingBackend) Probe(context.Context) error {
	backend.mu.Lock()
	defer backend.mu.Unlock()
	backend.probes++
	return backend.err
}

func (backend *recordingBackend) Setup(_ context.Context, _ string, config sandboxnetwork.Config) error {
	backend.mu.Lock()
	defer backend.mu.Unlock()
	backend.setups = append(backend.setups, config)
	return backend.err
}

func (backend *recordingBackend) Cleanup(_ context.Context, _ string, config sandboxnetwork.Config) error {
	backend.mu.Lock()
	defer backend.mu.Unlock()
	backend.cleanups = append(backend.cleanups, config)
	return backend.err
}

func TestClientAndServerDeriveTheSameSandboxIdentity(t *testing.T) {
	t.Parallel()

	backend := &recordingBackend{}
	client, stop := startTestServer(t, backend)
	defer stop()
	config, err := sandboxnetwork.ForSandbox(networkTestSandboxID)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Probe(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := client.Setup(context.Background(), networkTestSandboxID, config); err != nil {
		t.Fatal(err)
	}
	if err := client.Cleanup(context.Background(), networkTestSandboxID, config); err != nil {
		t.Fatal(err)
	}
	backend.mu.Lock()
	defer backend.mu.Unlock()
	if backend.probes != 1 || len(backend.setups) != 1 || len(backend.cleanups) != 1 || backend.setups[0] != config || backend.cleanups[0] != config {
		t.Fatalf("backend calls: probes=%d setups=%#v cleanups=%#v", backend.probes, backend.setups, backend.cleanups)
	}
}

func TestClientRejectsIdentityDriftBeforeConnecting(t *testing.T) {
	t.Parallel()

	config, err := sandboxnetwork.ForSandbox(networkTestSandboxID)
	if err != nil {
		t.Fatal(err)
	}
	config.TAPName = "nrtwrong"
	err = (Client{SocketPath: filepath.Join(t.TempDir(), "absent.sock")}).Setup(context.Background(), networkTestSandboxID, config)
	if err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("identity drift result = %v", err)
	}
}

func TestServerRejectsUnknownProtocolFields(t *testing.T) {
	t.Parallel()

	client, stop := startTestServer(t, &recordingBackend{})
	defer stop()
	connection, err := net.Dial("unix", client.SocketPath)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	if _, err := connection.Write([]byte(`{"schemaVersion":1,"operation":"probe","unknown":true}`)); err != nil {
		t.Fatal(err)
	}
	if unixConnection, ok := connection.(*net.UnixConn); ok {
		if err := unixConnection.CloseWrite(); err != nil {
			t.Fatal(err)
		}
	}
	var response Response
	if err := decodeStrict(connection, &response); err != nil {
		t.Fatal(err)
	}
	if response.Status != "error" || !strings.Contains(response.Detail, "unknown field") {
		t.Fatalf("strict response = %#v", response)
	}
}

func TestDisabledBackendFailsClosed(t *testing.T) {
	t.Parallel()

	client, stop := startTestServer(t, DisabledBackend{})
	defer stop()
	if err := client.Probe(context.Background()); err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("disabled probe result = %v", err)
	}
}

func TestInspectStatusProjectsProbeReadiness(t *testing.T) {
	t.Parallel()

	client, stop := startTestServer(t, &recordingBackend{})
	defer stop()
	status := InspectStatus(context.Background(), client)
	if status.SchemaVersion != StatusSchemaVersion || status.Readiness != "ready" {
		t.Fatalf("network-helper status = %#v", status)
	}
}

func startTestServer(t *testing.T, backend Backend) (Client, func()) {
	t.Helper()
	directory, err := os.MkdirTemp("/tmp", "nnh-")
	if err != nil {
		t.Fatal(err)
	}
	socketPath := filepath.Join(directory, "helper.sock")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- (Server{SocketPath: socketPath, Backend: backend}).Serve(ctx)
	}()
	deadline := time.Now().Add(2 * time.Second)
	for {
		if info, err := os.Stat(socketPath); err == nil && info.Mode()&os.ModeSocket != 0 {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatal("network-helper socket was not created")
		}
		time.Sleep(time.Millisecond)
	}
	stop := func() {
		cancel()
		select {
		case err := <-done:
			if err != nil && !errors.Is(err, context.Canceled) {
				t.Errorf("network-helper server stopped: %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Error("network-helper server did not stop")
		}
		_ = os.RemoveAll(directory)
	}
	return Client{SocketPath: socketPath}, stop
}
