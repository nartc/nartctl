package hostsession

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/nartc/nartctl/internal/protocol"
)

type reconcileFunc func(context.Context, protocol.DesiredState) (protocol.ObservedSnapshot, error)

func (reconcile reconcileFunc) Reconcile(ctx context.Context, desired protocol.DesiredState) (protocol.ObservedSnapshot, error) {
	return reconcile(ctx, desired)
}

func TestRunnerReconnectsAfterAuthenticatedSessionCloses(t *testing.T) {
	t.Parallel()

	var connections atomic.Int64
	secondConnection := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		connection, err := websocket.Accept(writer, request, nil)
		if err != nil {
			t.Errorf("accept WebSocket: %v", err)
			return
		}
		defer connection.CloseNow()
		if _, _, err := connection.Read(request.Context()); err != nil {
			t.Errorf("read HostHello: %v", err)
			return
		}
		writeControllerHello(t, request.Context(), connection, controllerNodeID)
		if connections.Add(1) == 2 {
			close(secondConnection)
			<-request.Context().Done()
			return
		}
		_ = connection.Close(websocket.StatusServiceRestart, "reconnect test")
	}))
	defer server.Close()

	runner := Runner{
		Client: Client{
			Config: Config{URL: websocketURL(server.URL), PinnedControllerNodeID: controllerNodeID},
			PeerIdentity: peerIdentityFunc(func(context.Context, string) (string, error) {
				return controllerNodeID, nil
			}),
		},
		Hello:                 validHostHello(),
		Logger:                slog.New(slog.NewTextHandler(io.Discard, nil)),
		InitialReconnectDelay: time.Millisecond,
		MaximumReconnectDelay: time.Millisecond,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	done := make(chan error, 1)
	go func() {
		done <- runner.Run(ctx)
	}()
	select {
	case <-secondConnection:
		cancel()
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestRunnerRejectsInvalidReconnectPolicy(t *testing.T) {
	t.Parallel()

	runner := Runner{
		Client: Client{
			Config: Config{URL: "ws://127.0.0.1/v1/host-session", PinnedControllerNodeID: controllerNodeID},
			PeerIdentity: peerIdentityFunc(func(context.Context, string) (string, error) {
				return "", errors.New("unused")
			}),
		},
		Hello:                 validHostHello(),
		InitialReconnectDelay: 2 * time.Second,
		MaximumReconnectDelay: time.Second,
	}
	if err := runner.Run(context.Background()); err == nil {
		t.Fatal("expected invalid reconnect policy to fail")
	}
}

func TestRunnerSynchronizesDesiredAndObservedState(t *testing.T) {
	t.Parallel()

	observedMessages := make(chan protocol.ObservedSnapshot, 1)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		connection, err := websocket.Accept(writer, request, nil)
		if err != nil {
			t.Errorf("accept WebSocket: %v", err)
			return
		}
		defer connection.CloseNow()
		if _, _, err := connection.Read(request.Context()); err != nil {
			t.Errorf("read HostHello: %v", err)
			return
		}
		writeControllerHello(t, request.Context(), connection, controllerNodeID)
		desired := protocol.DesiredState{
			Tag: "DesiredState", ProtocolVersion: protocol.Version,
			IncarnationID: "99999999-9999-4999-8999-999999999999", Revision: 7,
			Mode:               "reconcile",
			AcceptedWorkOrders: []protocol.WorkOrder{}, Sandboxes: []protocol.Sandbox{},
			AgentRuns: []protocol.AgentRun{}, PlacementAttempts: []protocol.PlacementAttempt{}, ExecutionEpochs: []protocol.ExecutionEpoch{},
			Cancellations: []protocol.RandomID{}, InputEnvelopeRefs: []string{},
			SandboxExercises:  []protocol.SandboxExerciseIntent{},
			WorkOrderLaunches: []protocol.WorkOrderLaunchIntent{},
			BaseImageBuilds: []protocol.BaseImageBuildIntent{{
				BuildID:               "10101010-1010-4010-8010-101010101010",
				EnvironmentRevisionID: "20202020-2020-4020-8020-202020202020",
				SourceImage:           "docker.io/library/debian@sha256:" + strings.Repeat("d", 64),
				Platform:              "linux-amd64-firecracker-v1", Architecture: "amd64", GuestVersion: "v0.3.1",
				DiskSizeBytes: 4 * 1024 * 1024 * 1024,
				Resources:     protocol.ResourceRequest{VCPUs: 2, MemoryMiB: 2048, DiskGiB: 4},
			}},
		}
		encoded, err := json.Marshal(desired)
		if err != nil {
			t.Errorf("encode DesiredState: %v", err)
			return
		}
		if err := connection.Write(request.Context(), websocket.MessageText, encoded); err != nil {
			t.Errorf("write DesiredState: %v", err)
			return
		}
		_, encoded, err = connection.Read(request.Context())
		if err != nil {
			t.Errorf("read ObservedSnapshot: %v", err)
			return
		}
		message, err := protocol.Decode(encoded)
		if err != nil {
			t.Errorf("decode ObservedSnapshot: %v", err)
			return
		}
		observed, ok := message.(protocol.ObservedSnapshot)
		if !ok {
			t.Errorf("Host response = %T", message)
			return
		}
		observedMessages <- observed
		<-request.Context().Done()
	}))
	defer server.Close()

	hello := validHostHello()
	runner := Runner{
		Client: Client{
			Config: Config{URL: websocketURL(server.URL), PinnedControllerNodeID: controllerNodeID},
			PeerIdentity: peerIdentityFunc(func(context.Context, string) (string, error) {
				return controllerNodeID, nil
			}),
		},
		Hello:                 hello,
		Logger:                slog.New(slog.NewTextHandler(io.Discard, nil)),
		InitialReconnectDelay: time.Millisecond,
		MaximumReconnectDelay: time.Millisecond,
		PollInterval:          time.Millisecond,
		Reconciler: reconcileFunc(func(_ context.Context, desired protocol.DesiredState) (protocol.ObservedSnapshot, error) {
			if desired.Revision != 7 || len(desired.BaseImageBuilds) != 1 {
				return protocol.ObservedSnapshot{}, errors.New("unexpected desired state")
			}
			return protocol.ObservedSnapshot{
				Tag: "ObservedSnapshot", ProtocolVersion: protocol.Version,
				HostID: hello.HostID, BootID: hello.BootID,
				RestartEvidence:      protocol.HostRestartEvidence{Classification: "unknown"},
				AcceptedWorkOrderIDs: []protocol.RandomID{}, Sandboxes: []protocol.Sandbox{},
				AgentRuns: []protocol.AgentRun{}, PlacementAttempts: []protocol.PlacementAttempt{},
				ExecutionEpochs: []protocol.ExecutionEpoch{}, SandboxInventory: []protocol.ObservedSandboxInventory{},
				FreeDiskBytes: 1024, BaseImages: []protocol.ObservedBaseImage{{
					BuildID:               desired.BaseImageBuilds[0].BuildID,
					EnvironmentRevisionID: desired.BaseImageBuilds[0].EnvironmentRevisionID,
					Status:                "failed", Cached: false, Detail: "test failure",
				}}, SandboxExercises: []protocol.ObservedSandboxExercise{},
				WorkOrderExecutions: []protocol.ObservedWorkOrderExecution{},
			}, nil
		}),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	done := make(chan error, 1)
	go func() { done <- runner.Run(ctx) }()
	select {
	case observed := <-observedMessages:
		if len(observed.BaseImages) != 1 || observed.BaseImages[0].Detail != "test failure" {
			t.Fatalf("unexpected observed state: %+v", observed)
		}
		cancel()
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
