package guest

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"
)

const maxUnixSocketPathBytes = 107

type FirecrackerListener struct {
	listener *net.UnixListener
	path     string
}

func ListenFirecrackerVsock(basePath string, port uint32) (*FirecrackerListener, error) {
	path := FirecrackerVsockSocketPath(basePath, port)
	if len([]byte(path)) > maxUnixSocketPathBytes {
		return nil, fmt.Errorf("Firecracker Guest socket path is %d bytes; maximum is %d", len([]byte(path)), maxUnixSocketPathBytes)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create Firecracker Guest socket directory: %w", err)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("remove stale Firecracker Guest socket: %w", err)
	}
	address := &net.UnixAddr{Name: path, Net: "unix"}
	listener, err := net.ListenUnix("unix", address)
	if err != nil {
		return nil, fmt.Errorf("listen for Firecracker Guest: %w", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		listener.Close()
		os.Remove(path)
		return nil, fmt.Errorf("protect Firecracker Guest socket: %w", err)
	}
	return &FirecrackerListener{listener: listener, path: path}, nil
}

func (listener *FirecrackerListener) Accept(ctx context.Context) (*Client, error) {
	for {
		deadline := time.Now().Add(100 * time.Millisecond)
		if contextDeadline, ok := ctx.Deadline(); ok && contextDeadline.Before(deadline) {
			deadline = contextDeadline
		}
		if err := listener.listener.SetDeadline(deadline); err != nil {
			return nil, err
		}
		connection, err := listener.listener.AcceptUnix()
		if err == nil {
			return NewClient(connection), nil
		}
		var networkError net.Error
		if errors.As(err, &networkError) && networkError.Timeout() {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue
		}
		return nil, err
	}
}

func (listener *FirecrackerListener) Close() error {
	closeErr := listener.listener.Close()
	removeErr := os.Remove(listener.path)
	if errors.Is(removeErr, os.ErrNotExist) {
		removeErr = nil
	}
	return errors.Join(closeErr, removeErr)
}
