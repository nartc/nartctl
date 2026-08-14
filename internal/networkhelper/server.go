package networkhelper

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/nartc/nartctl/internal/sandboxnetwork"
)

type Backend interface {
	Probe(context.Context) error
	Setup(context.Context, string, sandboxnetwork.Config) error
	Cleanup(context.Context, string, sandboxnetwork.Config) error
}

type DisabledBackend struct{}

func (DisabledBackend) Probe(context.Context) error {
	return errors.New("native network backend is not configured")
}

func (DisabledBackend) Setup(context.Context, string, sandboxnetwork.Config) error {
	return errors.New("native network backend is not configured")
}

func (DisabledBackend) Cleanup(context.Context, string, sandboxnetwork.Config) error {
	return errors.New("native network backend is not configured")
}

type Server struct {
	SocketPath     string
	Backend        Backend
	RequestTimeout time.Duration
	Logger         *slog.Logger
}

func (server Server) Serve(ctx context.Context) error {
	server = server.withDefaults()
	if err := server.validate(); err != nil {
		return err
	}
	if err := removeStaleSocket(server.SocketPath); err != nil {
		return err
	}
	listener, err := net.Listen("unix", server.SocketPath)
	if err != nil {
		return fmt.Errorf("listen on network-helper socket: %w", err)
	}
	defer func() {
		_ = listener.Close()
		_ = os.Remove(server.SocketPath)
	}()
	if err := os.Chmod(server.SocketPath, 0o600); err != nil {
		return fmt.Errorf("protect network-helper socket: %w", err)
	}
	for {
		if unixListener, ok := listener.(*net.UnixListener); ok {
			if err := unixListener.SetDeadline(time.Now().Add(100 * time.Millisecond)); err != nil {
				return fmt.Errorf("set network-helper accept deadline: %w", err)
			}
		}
		connection, err := listener.Accept()
		if err != nil {
			var networkError net.Error
			if errors.As(err, &networkError) && networkError.Timeout() {
				if ctx.Err() != nil {
					return nil
				}
				continue
			}
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil
			}
			return fmt.Errorf("accept network-helper connection: %w", err)
		}
		if err := server.serveConnection(ctx, connection); err != nil && ctx.Err() == nil {
			server.Logger.Warn("network-helper request failed", "error", err)
		}
	}
}

func (server Server) serveConnection(parent context.Context, connection net.Conn) error {
	defer connection.Close()
	ctx, cancel := context.WithTimeout(parent, server.RequestTimeout)
	defer cancel()
	if deadline, ok := ctx.Deadline(); ok {
		if err := connection.SetDeadline(deadline); err != nil {
			return err
		}
	}
	var request Request
	if err := decodeStrict(connection, &request); err != nil {
		return server.writeResponse(connection, err)
	}
	if err := request.validate(); err != nil {
		return server.writeResponse(connection, err)
	}
	var operationErr error
	switch request.Operation {
	case OperationProbe:
		operationErr = server.Backend.Probe(ctx)
	case OperationSetup, OperationCleanup:
		config, err := sandboxnetwork.ForSandbox(request.SandboxID)
		if err != nil {
			operationErr = err
		} else if request.Operation == OperationSetup {
			operationErr = server.Backend.Setup(ctx, request.SandboxID, config)
		} else {
			operationErr = server.Backend.Cleanup(ctx, request.SandboxID, config)
		}
	}
	return server.writeResponse(connection, operationErr)
}

func (server Server) writeResponse(connection net.Conn, operationErr error) error {
	response := Response{SchemaVersion: SchemaVersion, Status: "ok", Detail: "network-helper operation completed"}
	if operationErr != nil {
		response.Status = "error"
		response.Detail = boundedDetail(operationErr.Error())
	}
	if err := json.NewEncoder(connection).Encode(response); err != nil {
		return fmt.Errorf("write network-helper response: %w", err)
	}
	return operationErr
}

func (server Server) withDefaults() Server {
	if server.SocketPath == "" {
		server.SocketPath = DefaultSocketPath
	}
	if server.Backend == nil {
		server.Backend = DisabledBackend{}
	}
	if server.RequestTimeout == 0 {
		server.RequestTimeout = 30 * time.Second
	}
	if server.Logger == nil {
		server.Logger = slog.Default()
	}
	return server
}

func (server Server) validate() error {
	if !filepath.IsAbs(server.SocketPath) || filepath.Clean(server.SocketPath) != server.SocketPath {
		return errors.New("network-helper socket path must be absolute and clean")
	}
	if server.RequestTimeout <= 0 {
		return errors.New("network-helper request timeout must be positive")
	}
	return nil
}

func removeStaleSocket(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect network-helper socket: %w", err)
	}
	if info.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("refusing to replace non-socket network-helper path %q", path)
	}
	connection, dialErr := net.DialTimeout("unix", path, 250*time.Millisecond)
	if dialErr == nil {
		_ = connection.Close()
		return fmt.Errorf("network-helper socket %q is already active", path)
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("remove stale network-helper socket: %w", err)
	}
	return nil
}
