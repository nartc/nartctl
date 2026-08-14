package networkhelper

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"time"

	"github.com/nartc/nartctl/internal/sandboxnetwork"
)

const DefaultSocketPath = "/run/nartctl-network/helper.sock"

type Client struct {
	SocketPath string
	Timeout    time.Duration
}

func (client Client) Probe(ctx context.Context) error {
	return client.transact(ctx, Request{SchemaVersion: SchemaVersion, Operation: OperationProbe})
}

func (client Client) Setup(ctx context.Context, sandboxID string, config sandboxnetwork.Config) error {
	if err := validateExpectedIdentity(sandboxID, config); err != nil {
		return err
	}
	return client.transact(ctx, Request{SchemaVersion: SchemaVersion, Operation: OperationSetup, SandboxID: sandboxID})
}

func (client Client) Cleanup(ctx context.Context, sandboxID string, config sandboxnetwork.Config) error {
	if err := validateExpectedIdentity(sandboxID, config); err != nil {
		return err
	}
	return client.transact(ctx, Request{SchemaVersion: SchemaVersion, Operation: OperationCleanup, SandboxID: sandboxID})
}

func (client Client) transact(ctx context.Context, request Request) error {
	if err := request.validate(); err != nil {
		return err
	}
	socketPath := client.SocketPath
	if socketPath == "" {
		socketPath = DefaultSocketPath
	}
	if !filepath.IsAbs(socketPath) || filepath.Clean(socketPath) != socketPath {
		return errors.New("network-helper socket path must be absolute and clean")
	}
	timeout := client.Timeout
	if timeout == 0 {
		timeout = 10 * time.Second
	}
	if timeout <= 0 {
		return errors.New("network-helper client timeout must be positive")
	}
	requestContext, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	connection, err := (&net.Dialer{}).DialContext(requestContext, "unix", socketPath)
	if err != nil {
		return fmt.Errorf("connect network-helper: %w", err)
	}
	defer connection.Close()
	if deadline, ok := requestContext.Deadline(); ok {
		if err := connection.SetDeadline(deadline); err != nil {
			return fmt.Errorf("set network-helper deadline: %w", err)
		}
	}
	if err := json.NewEncoder(connection).Encode(request); err != nil {
		return fmt.Errorf("write network-helper request: %w", err)
	}
	if unixConnection, ok := connection.(*net.UnixConn); ok {
		if err := unixConnection.CloseWrite(); err != nil {
			return fmt.Errorf("finish network-helper request: %w", err)
		}
	}
	var response Response
	if err := decodeStrict(connection, &response); err != nil {
		return fmt.Errorf("decode network-helper response: %w", err)
	}
	if err := response.validate(); err != nil {
		return err
	}
	if response.Status == "error" {
		return errors.New(response.Detail)
	}
	return nil
}

func validateExpectedIdentity(sandboxID string, config sandboxnetwork.Config) error {
	expected, err := sandboxnetwork.ForSandbox(sandboxID)
	if err != nil {
		return err
	}
	if config != expected {
		return errors.New("network-helper request identity does not match the Sandbox UUID")
	}
	return nil
}
