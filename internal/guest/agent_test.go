package guest

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/nartc/nartctl/internal/protocol"
)

func testGuestHello() protocol.GuestHello {
	return protocol.GuestHello{
		Tag:                          "GuestHello",
		ProtocolVersion:              protocol.Version,
		SandboxID:                    "33333333-3333-4333-8333-333333333333",
		GuestBootID:                  "88888888-8888-4888-8888-888888888888",
		AgentVersion:                 "test",
		PreparedImageRevision:        "simple-linux-amd64-v1",
		ConfiguredTemplateRevisionID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
	}
}

func connectedAgent(t *testing.T) (*Client, func()) {
	t.Helper()
	agentConnection, hostConnection := net.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- (Agent{Hello: testGuestHello()}).Serve(ctx, agentConnection)
	}()
	client := NewClient(hostConnection)
	cleanup := func() {
		_ = client.Close()
		cancel()
		err := <-done
		if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrClosedPipe) && !errors.Is(err, net.ErrClosed) {
			t.Errorf("Guest agent stopped: %v", err)
		}
	}
	return client, cleanup
}

func TestGuestHandshakeRunsCommandAndStreamsOrderedOutput(t *testing.T) {
	t.Parallel()

	client, cleanup := connectedAgent(t)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	hello, err := client.Handshake(ctx, testGuestHello().SandboxID)
	if err != nil {
		t.Fatal(err)
	}
	if hello.GuestBootID != testGuestHello().GuestBootID {
		t.Fatalf("Guest boot ID = %s", hello.GuestBootID)
	}

	var chunks []OutputChunk
	result, err := client.RunCommand(ctx, Command{
		Argv:           []string{"/bin/sh", "-c", "printf stdout-value; printf stderr-value >&2"},
		Environment:    map[string]string{},
		Timeout:        2 * time.Second,
		MaxOutputBytes: 1024,
	}, func(chunk OutputChunk) error {
		chunks = append(chunks, chunk)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.ExitCode != 0 || result.TimedOut || result.OutputTruncated {
		t.Fatalf("command result = %#v", result)
	}
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	for index, chunk := range chunks {
		if chunk.Sequence != uint64(index+1) {
			t.Fatalf("chunk sequence = %d at index %d", chunk.Sequence, index)
		}
		switch chunk.Stream {
		case "stdout":
			stdout.Write(chunk.Data)
		case "stderr":
			stderr.Write(chunk.Data)
		default:
			t.Fatalf("unexpected stream %q", chunk.Stream)
		}
	}
	if stdout.String() != "stdout-value" || stderr.String() != "stderr-value" {
		t.Fatalf("stdout = %q, stderr = %q", stdout.String(), stderr.String())
	}
}

func TestGuestCommandOutputIsBoundedAndReportsTruncation(t *testing.T) {
	t.Parallel()

	client, cleanup := connectedAgent(t)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := client.Handshake(ctx, testGuestHello().SandboxID); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	result, err := client.RunCommand(ctx, Command{
		Argv:           []string{"/bin/sh", "-c", "printf 1234567890"},
		Environment:    map[string]string{},
		Timeout:        2 * time.Second,
		MaxOutputBytes: 5,
	}, func(chunk OutputChunk) error {
		output.Write(chunk.Data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if output.String() != "12345" || !result.OutputTruncated {
		t.Fatalf("output = %q, result = %#v", output.String(), result)
	}
}

func TestGuestCommandTimeoutKillsTheProcessGroup(t *testing.T) {
	t.Parallel()

	client, cleanup := connectedAgent(t)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := client.Handshake(ctx, testGuestHello().SandboxID); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	result, err := client.RunCommand(ctx, Command{
		Argv:           []string{"/bin/sh", "-c", "sleep 5"},
		Environment:    map[string]string{},
		Timeout:        time.Second,
		MaxOutputBytes: 1024,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !result.TimedOut || result.ExitCode == 0 {
		t.Fatalf("timeout result = %#v", result)
	}
	if elapsed := time.Since(started); elapsed > 3*time.Second {
		t.Fatalf("timed-out process group took %s to stop", elapsed)
	}
}

func TestGuestClientRejectsOutputSequenceGap(t *testing.T) {
	t.Parallel()

	serverConnection, clientConnection := net.Pipe()
	done := make(chan error, 1)
	go func() {
		defer serverConnection.Close()
		writer := &frameWriter{writer: serverConnection}
		if err := writer.write(testGuestHello()); err != nil {
			done <- err
			return
		}
		requestBytes, err := readFrame(bufio.NewReaderSize(serverConnection, 64*1024))
		if err != nil {
			done <- err
			return
		}
		message, err := protocol.Decode(requestBytes)
		if err != nil {
			done <- err
			return
		}
		request := message.(protocol.GuestCommandRequest)
		done <- writer.write(protocol.GuestCommandOutput{
			Tag:             "GuestCommandOutput",
			ProtocolVersion: protocol.Version,
			RequestID:       request.RequestID,
			SandboxID:       request.SandboxID,
			Sequence:        2,
			Stream:          "stdout",
			DataBase64:      "eA==",
		})
	}()
	client := NewClient(clientConnection)
	defer client.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := client.Handshake(ctx, testGuestHello().SandboxID); err != nil {
		t.Fatal(err)
	}
	_, err := client.RunCommand(ctx, Command{
		Argv:           []string{"/bin/true"},
		Environment:    map[string]string{},
		Timeout:        time.Second,
		MaxOutputBytes: 1024,
	}, nil)
	if err == nil {
		t.Fatal("Guest output sequence gap was accepted")
	}
	if serverErr := <-done; serverErr != nil {
		t.Fatal(serverErr)
	}
}
