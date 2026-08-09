package sshagentrelay

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/crypto/ssh/agent"
)

func TestClientForwardsOneBoundedAgentPacket(t *testing.T) {
	directory, err := os.MkdirTemp("/tmp", "ar-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(directory)
	socketPath := filepath.Join(directory, "agent.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	keyring := agent.NewKeyring()
	if err := keyring.Add(agent.AddedKey{PrivateKey: private, Comment: "tower-github"}); err != nil {
		t.Fatal(err)
	}
	serveDone := make(chan error, 1)
	go func() {
		connection, err := listener.Accept()
		if err != nil {
			serveDone <- err
			return
		}
		defer connection.Close()
		serveDone <- agent.ServeAgent(keyring, connection)
	}()

	response, err := (Client{SocketPath: socketPath, Timeout: 5 * time.Second}).RoundTrip(context.Background(), []byte{11})
	if err != nil {
		t.Fatal(err)
	}
	if len(response) < 5 || response[0] != 12 {
		t.Fatalf("unexpected SSH-agent identities response: %x", response)
	}
	if err := <-serveDone; err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, net.ErrClosed) {
		t.Fatal(err)
	}
}

func TestDefaultTimeoutAllowsInteractiveApproval(t *testing.T) {
	if defaultTimeout != 2*time.Minute {
		t.Fatalf("default SSH-agent relay timeout = %s, want 2m", defaultTimeout)
	}
}

func TestClientUsesCallerDeadlineWhenTimeoutIsUnset(t *testing.T) {
	directory, err := os.MkdirTemp("/tmp", "ar-deadline-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(directory)
	socketPath := filepath.Join(directory, "agent.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	serveDone := make(chan struct{})
	go func() {
		connection, acceptErr := listener.Accept()
		if acceptErr == nil {
			defer connection.Close()
			_, _ = ReadPacket(connection)
			<-serveDone
		}
	}()
	defer close(serveDone)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err = (Client{SocketPath: socketPath}).RoundTrip(ctx, []byte{11})
	if err == nil {
		t.Fatal("caller deadline did not stop SSH-agent relay")
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("SSH-agent relay ignored caller deadline: elapsed=%s", elapsed)
	}
}

func TestPacketBounds(t *testing.T) {
	if _, err := ReadPacket(&oneByteReader{}); err == nil {
		t.Fatal("truncated SSH-agent header was accepted")
	}
	if err := WritePacket(ioDiscard{}, nil); err == nil {
		t.Fatal("empty SSH-agent packet was accepted")
	}
	if err := WritePacket(ioDiscard{}, make([]byte, MaxPacketBytes+1)); err == nil {
		t.Fatal("oversized SSH-agent packet was accepted")
	}
	if err := WritePacket(&oneByteWriter{}, []byte{11, 12}); err != nil {
		t.Fatalf("bounded packet did not tolerate short writes: %v", err)
	}
}

type oneByteReader struct{ sent bool }

func (reader *oneByteReader) Read(target []byte) (int, error) {
	if reader.sent {
		return 0, os.ErrClosed
	}
	reader.sent = true
	target[0] = 0
	return 1, nil
}

type ioDiscard struct{}

func (ioDiscard) Write(data []byte) (int, error) { return len(data), nil }

type oneByteWriter struct{}

func (*oneByteWriter) Write(data []byte) (int, error) {
	if len(data) == 0 {
		return 0, nil
	}
	return 1, nil
}
