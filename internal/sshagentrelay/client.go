// Package sshagentrelay forwards bounded SSH-agent protocol packets without
// exposing a Unix socket or private-key bytes across the boundary.
package sshagentrelay

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"time"
)

const (
	MaxPacketBytes = 256 * 1024
	defaultTimeout = 15 * time.Second
)

type Client struct {
	SocketPath string
	Timeout    time.Duration
}

func (client Client) RoundTrip(ctx context.Context, request []byte) ([]byte, error) {
	if client.SocketPath == "" || !filepath.IsAbs(client.SocketPath) || filepath.Clean(client.SocketPath) != client.SocketPath {
		return nil, errors.New("SSH-agent relay socket path must be absolute and clean")
	}
	if len(request) == 0 || len(request) > MaxPacketBytes {
		return nil, fmt.Errorf("SSH-agent request must contain between 1 and %d bytes", MaxPacketBytes)
	}
	timeout := client.Timeout
	if timeout == 0 {
		timeout = defaultTimeout
	}
	if timeout <= 0 {
		return nil, errors.New("SSH-agent relay timeout must be positive")
	}
	dialContext, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	connection, err := (&net.Dialer{}).DialContext(dialContext, "unix", client.SocketPath)
	if err != nil {
		return nil, fmt.Errorf("connect filtered Host SSH agent: %w", err)
	}
	defer connection.Close()
	deadline := time.Now().Add(timeout)
	if contextDeadline, ok := ctx.Deadline(); ok && contextDeadline.Before(deadline) {
		deadline = contextDeadline
	}
	if err := connection.SetDeadline(deadline); err != nil {
		return nil, fmt.Errorf("set filtered Host SSH-agent deadline: %w", err)
	}
	stopCancellation := context.AfterFunc(ctx, func() { _ = connection.Close() })
	defer stopCancellation()
	if err := WritePacket(connection, request); err != nil {
		return nil, fmt.Errorf("write filtered Host SSH-agent request: %w", err)
	}
	response, err := ReadPacket(connection)
	if err != nil {
		return nil, fmt.Errorf("read filtered Host SSH-agent response: %w", err)
	}
	return response, nil
}

func ReadPacket(reader io.Reader) ([]byte, error) {
	var header [4]byte
	if _, err := io.ReadFull(reader, header[:]); err != nil {
		return nil, err
	}
	size := binary.BigEndian.Uint32(header[:])
	if size == 0 || size > MaxPacketBytes {
		return nil, fmt.Errorf("SSH-agent packet size %d is outside the supported range", size)
	}
	packet := make([]byte, size)
	if _, err := io.ReadFull(reader, packet); err != nil {
		return nil, err
	}
	return packet, nil
}

func WritePacket(writer io.Writer, packet []byte) error {
	if len(packet) == 0 || len(packet) > MaxPacketBytes {
		return fmt.Errorf("SSH-agent packet must contain between 1 and %d bytes", MaxPacketBytes)
	}
	var header [4]byte
	binary.BigEndian.PutUint32(header[:], uint32(len(packet)))
	if err := writeAll(writer, header[:]); err != nil {
		return err
	}
	return writeAll(writer, packet)
}

func writeAll(writer io.Writer, data []byte) error {
	for len(data) > 0 {
		written, err := writer.Write(data)
		if err != nil {
			return err
		}
		if written <= 0 || written > len(data) {
			return io.ErrShortWrite
		}
		data = data[written:]
	}
	return nil
}
