package host

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestServiceStatusHandshake(t *testing.T) {
	t.Parallel()

	directory := shortTempDir(t)
	socketPath := filepath.Join(directory, "host.sock")
	service := Service{
		Build: BuildInfo{
			Name:      "nartctl-host",
			Version:   "v1.2.3",
			Commit:    "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			BuildTime: "2026-08-04T12:00:00Z",
			OS:        "linux",
			Arch:      "amd64",
		},
		ProtocolVersion: 1,
		SocketPath:      socketPath,
	}
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		result <- service.Serve(ctx)
	}()

	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(socketPath); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Host service did not publish its status socket")
		}
		time.Sleep(10 * time.Millisecond)
	}

	queryCtx, queryCancel := context.WithTimeout(context.Background(), time.Second)
	status, err := QueryStatus(queryCtx, socketPath)
	queryCancel()
	if err != nil {
		t.Fatal(err)
	}
	if status.Build != service.Build {
		t.Fatalf("unexpected build metadata: %+v", status.Build)
	}
	if status.ProtocolVersion != service.ProtocolVersion || !status.Ready {
		t.Fatalf("unexpected service status: %+v", status)
	}

	cancel()
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(socketPath); !os.IsNotExist(err) {
		t.Fatalf("Host socket was not removed after shutdown: %v", err)
	}
}

func TestServiceRefusesToReplaceRegularFile(t *testing.T) {
	t.Parallel()

	socketPath := filepath.Join(shortTempDir(t), "host.sock")
	if err := os.WriteFile(socketPath, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	service := Service{
		Build:           BuildInfo{Name: "nartctl-host"},
		ProtocolVersion: 1,
		SocketPath:      socketPath,
	}
	if err := service.Serve(context.Background()); err == nil {
		t.Fatal("service replaced a non-socket path")
	}
	data, err := os.ReadFile(socketPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "keep" {
		t.Fatalf("regular file changed: %q", data)
	}
}

func TestServiceStatusUsesReadinessProbe(t *testing.T) {
	t.Parallel()

	service := Service{
		Build:           BuildInfo{Name: "nartctl-host"},
		ProtocolVersion: 1,
		SocketPath:      "/unused",
		Ready:           func() bool { return false },
	}
	if status := service.status(); status.Ready {
		t.Fatalf("expected the service readiness probe to be reflected: %+v", status)
	}
}
