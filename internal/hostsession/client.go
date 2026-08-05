package hostsession

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"

	"github.com/coder/websocket"
	"github.com/nartc/nartctl/internal/protocol"
)

const maxHandshakeBytes = protocol.MaxEncodedMessageBytes

type PeerIdentityResolver interface {
	WhoIs(context.Context, string) (string, error)
}

type Config struct {
	URL                    string
	PinnedControllerNodeID string
}

type Client struct {
	Config       Config
	PeerIdentity PeerIdentityResolver
	DialContext  func(context.Context, string, string) (net.Conn, error)
}

type Session struct {
	connection      *websocket.Conn
	ControllerHello protocol.ControllerHello
}

func (session *Session) ReadDesired(ctx context.Context) (protocol.DesiredState, error) {
	messageType, encoded, err := session.connection.Read(ctx)
	if err != nil {
		return protocol.DesiredState{}, fmt.Errorf("read Controller desired state: %w", err)
	}
	if messageType != websocket.MessageText {
		return protocol.DesiredState{}, errors.New("Controller desired state must use a text WebSocket message")
	}
	message, err := protocol.Decode(encoded)
	if err != nil {
		return protocol.DesiredState{}, fmt.Errorf("decode Controller desired state: %w", err)
	}
	desired, ok := message.(protocol.DesiredState)
	if !ok {
		return protocol.DesiredState{}, fmt.Errorf("expected DesiredState, received %T", message)
	}
	if desired.IncarnationID != session.ControllerHello.IncarnationID {
		return protocol.DesiredState{}, errors.New("DesiredState incarnation does not match ControllerHello")
	}
	return desired, nil
}

func (session *Session) WriteObserved(ctx context.Context, observed protocol.ObservedSnapshot) error {
	encoded, err := json.Marshal(observed)
	if err != nil {
		return fmt.Errorf("encode ObservedSnapshot: %w", err)
	}
	if len(encoded) > protocol.MaxEncodedMessageBytes {
		return fmt.Errorf("ObservedSnapshot exceeds %d bytes", protocol.MaxEncodedMessageBytes)
	}
	if _, err := protocol.Decode(encoded); err != nil {
		return fmt.Errorf("validate ObservedSnapshot: %w", err)
	}
	if err := session.connection.Write(ctx, websocket.MessageText, encoded); err != nil {
		return fmt.Errorf("write ObservedSnapshot: %w", err)
	}
	return nil
}

func (client Client) Connect(ctx context.Context, hello protocol.HostHello) (*Session, error) {
	if err := validateClient(client); err != nil {
		return nil, err
	}
	if err := validateHostHello(hello); err != nil {
		return nil, err
	}

	dialContext := client.DialContext
	if dialContext == nil {
		dialer := &net.Dialer{}
		dialContext = dialer.DialContext
	}
	var remoteAddress struct {
		sync.Mutex
		value string
	}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			connection, err := dialContext(ctx, network, address)
			if err != nil {
				return nil, err
			}
			remoteAddress.Lock()
			remoteAddress.value = connection.RemoteAddr().String()
			remoteAddress.Unlock()
			return connection, nil
		},
	}
	defer transport.CloseIdleConnections()

	connection, response, err := websocket.Dial(ctx, client.Config.URL, &websocket.DialOptions{
		HTTPClient:      &http.Client{Transport: transport},
		CompressionMode: websocket.CompressionDisabled,
	})
	if err != nil {
		if response != nil && response.Body != nil {
			_ = response.Body.Close()
		}
		return nil, fmt.Errorf("connect Controller WebSocket: %w", err)
	}
	closeWithError := func(reason string, cause error) (*Session, error) {
		_ = connection.Close(websocket.StatusPolicyViolation, reason)
		return nil, cause
	}
	connection.SetReadLimit(maxHandshakeBytes)

	remoteAddress.Lock()
	authenticatedAddress := remoteAddress.value
	remoteAddress.Unlock()
	if authenticatedAddress == "" {
		return closeWithError("Controller peer address unavailable", errors.New("Controller peer address is unavailable"))
	}
	controllerNodeID, err := client.PeerIdentity.WhoIs(ctx, authenticatedAddress)
	if err != nil {
		return closeWithError("Controller peer authentication failed", fmt.Errorf("authenticate Controller Tailscale peer: %w", err))
	}
	if controllerNodeID != client.Config.PinnedControllerNodeID {
		return closeWithError(
			"Controller peer identity rejected",
			fmt.Errorf("authenticated Controller node %q does not match pinned node %q", controllerNodeID, client.Config.PinnedControllerNodeID),
		)
	}

	encodedHello, err := json.Marshal(hello)
	if err != nil {
		return closeWithError("HostHello encoding failed", fmt.Errorf("encode HostHello: %w", err))
	}
	if len(encodedHello) > maxHandshakeBytes {
		return closeWithError("HostHello exceeds protocol limit", fmt.Errorf("HostHello exceeds %d bytes", maxHandshakeBytes))
	}
	if err := connection.Write(ctx, websocket.MessageText, encodedHello); err != nil {
		return closeWithError("HostHello write failed", fmt.Errorf("write HostHello: %w", err))
	}

	messageType, encodedControllerHello, err := connection.Read(ctx)
	if err != nil {
		return closeWithError("ControllerHello read failed", fmt.Errorf("read ControllerHello: %w", err))
	}
	if messageType != websocket.MessageText {
		return closeWithError("ControllerHello must be text", errors.New("ControllerHello must use a text WebSocket message"))
	}
	message, err := protocol.Decode(encodedControllerHello)
	if err != nil {
		return closeWithError("ControllerHello decoding failed", fmt.Errorf("decode ControllerHello: %w", err))
	}
	controllerHello, ok := message.(protocol.ControllerHello)
	if !ok {
		return closeWithError("ControllerHello required", fmt.Errorf("first Controller message must be ControllerHello, received %T", message))
	}
	if controllerHello.ControllerNodeID != controllerNodeID {
		return closeWithError(
			"ControllerHello identity rejected",
			fmt.Errorf("ControllerHello node %q does not match authenticated node %q", controllerHello.ControllerNodeID, controllerNodeID),
		)
	}

	return &Session{connection: connection, ControllerHello: controllerHello}, nil
}

func (session *Session) Wait(ctx context.Context) error {
	for {
		messageType, encoded, err := session.connection.Read(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("read Controller session message: %w", err)
		}
		if messageType != websocket.MessageText {
			return errors.New("Controller session messages must use text WebSocket messages")
		}
		if _, err := protocol.Decode(encoded); err != nil {
			return fmt.Errorf("decode Controller session message: %w", err)
		}
	}
}

func (session *Session) Close() error {
	return session.connection.Close(websocket.StatusNormalClosure, "Host session closed")
}

func validateClient(client Client) error {
	if client.Config.URL == "" {
		return errors.New("Controller WebSocket URL is empty")
	}
	if client.Config.PinnedControllerNodeID == "" {
		return errors.New("pinned Controller Tailscale node ID is empty")
	}
	if client.PeerIdentity == nil {
		return errors.New("Tailscale peer identity resolver is missing")
	}
	return nil
}

func validateHostHello(hello protocol.HostHello) error {
	if hello.Tag != "HostHello" {
		return fmt.Errorf("HostHello tag is %q", hello.Tag)
	}
	if hello.ProtocolVersion != protocol.Version {
		return fmt.Errorf("HostHello protocol version is %d", hello.ProtocolVersion)
	}
	if hello.HostID == "" || hello.TailscaleNodeID == "" || hello.BootID == "" {
		return errors.New("HostHello identity is incomplete")
	}
	if hello.AgentVersion == "" || hello.Platform == "" {
		return errors.New("HostHello runtime metadata is incomplete")
	}
	if hello.Capacity.MaxVMs == 0 {
		return errors.New("HostHello maxVms must be positive")
	}
	return nil
}
