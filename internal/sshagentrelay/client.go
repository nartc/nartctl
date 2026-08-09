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
	defaultTimeout = 2 * time.Minute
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
	if client.Timeout < 0 {
		return nil, errors.New("SSH-agent relay timeout must not be negative")
	}
	requestContext := ctx
	cancel := func() {}
	if client.Timeout > 0 {
		requestContext, cancel = context.WithTimeout(ctx, client.Timeout)
	} else if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		requestContext, cancel = context.WithTimeout(ctx, defaultTimeout)
	}
	defer cancel()
	connection, err := (&net.Dialer{}).DialContext(requestContext, "unix", client.SocketPath)
	if err != nil {
		return nil, fmt.Errorf("connect filtered Host SSH agent: %w", err)
	}
	defer connection.Close()
	deadline, hasDeadline := requestContext.Deadline()
	if !hasDeadline {
		return nil, errors.New("SSH-agent relay request has no deadline")
	}
	if err := connection.SetDeadline(deadline); err != nil {
		return nil, fmt.Errorf("set filtered Host SSH-agent deadline: %w", err)
	}
	stopCancellation := context.AfterFunc(requestContext, func() { _ = connection.Close() })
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
