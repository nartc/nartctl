package hostsession

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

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
