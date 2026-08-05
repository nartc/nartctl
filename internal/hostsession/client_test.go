package hostsession

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/nartc/nartctl/internal/protocol"
)

const (
	towerNodeID      = "ntj8rNnjLK11CNTRL"
	controllerNodeID = "nibEFqbuvF11CNTRL"
)

type peerIdentityFunc func(context.Context, string) (string, error)

func (resolve peerIdentityFunc) WhoIs(ctx context.Context, remoteAddress string) (string, error) {
	return resolve(ctx, remoteAddress)
}

func TestConnectAuthenticatesControllerBeforeHostHello(t *testing.T) {
	t.Parallel()

	receivedHello := make(chan protocol.HostHello, 1)
	server := newControllerServer(t, func(ctx context.Context, connection *websocket.Conn) {
		messageType, encoded, err := connection.Read(ctx)
		if err != nil {
			t.Errorf("read HostHello: %v", err)
			return
		}
		if messageType != websocket.MessageText {
			t.Errorf("HostHello message type = %v", messageType)
			return
		}
		message, err := protocol.Decode(encoded)
		if err != nil {
			t.Errorf("decode HostHello: %v", err)
			return
		}
		hello, ok := message.(protocol.HostHello)
		if !ok {
			t.Errorf("first Host message = %T", message)
			return
		}
		receivedHello <- hello
		writeControllerHello(t, ctx, connection, controllerNodeID)
	})
	defer server.Close()

	client := Client{
		Config: Config{URL: websocketURL(server.URL), PinnedControllerNodeID: controllerNodeID},
		PeerIdentity: peerIdentityFunc(func(_ context.Context, remoteAddress string) (string, error) {
			if remoteAddress == "" {
				return "", errors.New("remote address is empty")
			}
			return controllerNodeID, nil
		}),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	session, err := client.Connect(ctx, validHostHello())
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if session.ControllerHello.ControllerNodeID != controllerNodeID {
		t.Fatalf("Controller node = %q", session.ControllerHello.ControllerNodeID)
	}
	select {
	case hello := <-receivedHello:
		if hello.TailscaleNodeID != towerNodeID {
			t.Fatalf("Host node = %q", hello.TailscaleNodeID)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func TestConnectRejectsWrongAuthenticatedControllerBeforeHostHello(t *testing.T) {
	t.Parallel()

	receivedHostData := make(chan bool, 1)
	server := newControllerServer(t, func(ctx context.Context, connection *websocket.Conn) {
		_, _, err := connection.Read(ctx)
		receivedHostData <- err == nil
	})
	defer server.Close()

	client := Client{
		Config: Config{URL: websocketURL(server.URL), PinnedControllerNodeID: controllerNodeID},
		PeerIdentity: peerIdentityFunc(func(context.Context, string) (string, error) {
			return "stolenNode111CNTRL", nil
		}),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := client.Connect(ctx, validHostHello())
	if err == nil || !strings.Contains(err.Error(), "does not match pinned node") {
		t.Fatalf("Connect error = %v", err)
	}
	select {
	case received := <-receivedHostData:
		if received {
			t.Fatal("HostHello was sent to an unauthenticated Controller")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func TestConnectRejectsControllerHelloIdentityClaim(t *testing.T) {
	t.Parallel()

	server := newControllerServer(t, func(ctx context.Context, connection *websocket.Conn) {
		if _, _, err := connection.Read(ctx); err != nil {
			t.Errorf("read HostHello: %v", err)
			return
		}
		writeControllerHello(t, ctx, connection, "differentClaim111CNTRL")
	})
	defer server.Close()

	client := Client{
		Config: Config{URL: websocketURL(server.URL), PinnedControllerNodeID: controllerNodeID},
		PeerIdentity: peerIdentityFunc(func(context.Context, string) (string, error) {
			return controllerNodeID, nil
		}),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := client.Connect(ctx, validHostHello())
	if err == nil || !strings.Contains(err.Error(), "does not match authenticated node") {
		t.Fatalf("Connect error = %v", err)
	}
}

func newControllerServer(t *testing.T, handle func(context.Context, *websocket.Conn)) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		connection, err := websocket.Accept(writer, request, nil)
		if err != nil {
			t.Errorf("accept WebSocket: %v", err)
			return
		}
		defer connection.CloseNow()
		handle(request.Context(), connection)
	}))
}

func writeControllerHello(t *testing.T, ctx context.Context, connection *websocket.Conn, nodeID string) {
	t.Helper()
	hello := protocol.ControllerHello{
		Tag:              "ControllerHello",
		ProtocolVersion:  protocol.Version,
		ControllerNodeID: nodeID,
		IncarnationID:    protocol.RandomID("99999999-9999-4999-8999-999999999999"),
		AgentVersion:     "0.0.0-phase1",
	}
	encoded, err := jsonMarshal(hello)
	if err != nil {
		t.Errorf("encode ControllerHello: %v", err)
		return
	}
	if err := connection.Write(ctx, websocket.MessageText, encoded); err != nil {
		t.Errorf("write ControllerHello: %v", err)
	}
}

func jsonMarshal(value any) ([]byte, error) {
	return json.Marshal(value)
}

func websocketURL(httpURL string) string {
	return "ws" + strings.TrimPrefix(httpURL, "http")
}

func validHostHello() protocol.HostHello {
	return protocol.HostHello{
		Tag:             "HostHello",
		ProtocolVersion: protocol.Version,
		HostID:          protocol.RandomID("11111111-1111-4111-8111-111111111111"),
		TailscaleNodeID: towerNodeID,
		BootID:          protocol.RandomID("88888888-8888-4888-8888-888888888888"),
		AgentVersion:    "0.2.1",
		Platform:        "linux-amd64-firecracker-v1",
		Capacity:        protocol.Capacity{MaxVMs: 3, ActiveVMs: 0},
		Dependencies:    map[string]bool{"firecracker": true, "kvm": true},
		GitSSHIdentity: protocol.GitSSHIdentity{
			DisplayName:          "tower-github",
			PublicKeyFingerprint: "SHA256:tower",
			Readiness:            "needs-owner-unlock",
		},
		FirstAvailableSequence:   0,
		LastProducedSequence:     0,
		LastAcknowledgedSequence: 0,
	}
}
