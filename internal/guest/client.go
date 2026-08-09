package guest

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/nartc/nartctl/internal/protocol"
)

type OutputChunk struct {
	Sequence uint64
	Stream   string
	Data     []byte
}

type Command struct {
	Argv             []string
	WorkingDirectory string
	Environment      map[string]string
	Timeout          time.Duration
	MaxOutputBytes   uint64
	SSHAgent         SSHAgentRoundTripper
}

type SSHAgentRoundTripper interface {
	RoundTrip(context.Context, []byte) ([]byte, error)
}

type CommandResult struct {
	ExitCode        int
	Signal          string
	TimedOut        bool
	OutputTruncated bool
}

type RepositoryMaterialization struct {
	Intent  protocol.RepositoryMaterializationIntent
	Timeout time.Duration
}

type Client struct {
	connection net.Conn
	reader     *bufio.Reader
	writer     *frameWriter
	operations sync.Mutex
	hello      *protocol.GuestHello
}

func NewClient(connection net.Conn) *Client {
	return &Client{
		connection: connection,
		reader:     bufio.NewReaderSize(connection, 64*1024),
		writer:     &frameWriter{writer: connection},
	}
}

func (client *Client) Handshake(ctx context.Context, expectedSandboxID protocol.RandomID) (protocol.GuestHello, error) {
	client.operations.Lock()
	defer client.operations.Unlock()
	if client.hello != nil {
		return *client.hello, nil
	}
	clearDeadline, err := applyDeadline(ctx, client.connection)
	if err != nil {
		return protocol.GuestHello{}, err
	}
	defer clearDeadline()
	encoded, err := readFrame(client.reader)
	if err != nil {
		return protocol.GuestHello{}, fmt.Errorf("read GuestHello: %w", err)
	}
	message, err := protocol.Decode(encoded)
	if err != nil {
		return protocol.GuestHello{}, fmt.Errorf("decode GuestHello: %w", err)
	}
	hello, ok := message.(protocol.GuestHello)
	if !ok {
		return protocol.GuestHello{}, fmt.Errorf("first Guest message is %T, want GuestHello", message)
	}
	if hello.SandboxID != expectedSandboxID {
		return protocol.GuestHello{}, errors.New("GuestHello Sandbox ID does not match expected Sandbox")
	}
	client.hello = &hello
	return hello, nil
}

func (client *Client) RunCommand(ctx context.Context, command Command, onOutput func(OutputChunk) error) (CommandResult, error) {
	client.operations.Lock()
	defer client.operations.Unlock()
	if client.hello == nil {
		return CommandResult{}, errors.New("Guest handshake must complete before running a command")
	}
	if command.Timeout <= 0 || command.Timeout%time.Second != 0 {
		return CommandResult{}, errors.New("Guest command timeout must be a positive whole number of seconds")
	}
	requestID, err := newRandomID()
	if err != nil {
		return CommandResult{}, err
	}
	request := protocol.GuestCommandRequest{
		Tag:              "GuestCommandRequest",
		ProtocolVersion:  protocol.Version,
		RequestID:        requestID,
		SandboxID:        client.hello.SandboxID,
		Argv:             command.Argv,
		WorkingDirectory: command.WorkingDirectory,
		Environment:      command.Environment,
		TimeoutSeconds:   uint64(command.Timeout / time.Second),
		MaxOutputBytes:   command.MaxOutputBytes,
		SSHAgentEnabled:  command.SSHAgent != nil,
	}
	encoded, err := jsonForValidation(request)
	if err != nil {
		return CommandResult{}, err
	}
	if _, err := protocol.Decode(encoded); err != nil {
		return CommandResult{}, fmt.Errorf("validate Guest command request: %w", err)
	}
	clearDeadline, err := applyDeadline(ctx, client.connection)
	if err != nil {
		return CommandResult{}, err
	}
	defer clearDeadline()
	if err := client.writer.write(request); err != nil {
		return CommandResult{}, fmt.Errorf("write Guest command request: %w", err)
	}

	wantSequence := uint64(1)
	for {
		encoded, err := readFrame(client.reader)
		if err != nil {
			return CommandResult{}, fmt.Errorf("read Guest command frame: %w", err)
		}
		message, err := protocol.Decode(encoded)
		if err != nil {
			return CommandResult{}, fmt.Errorf("decode Guest command frame: %w", err)
		}
		switch frame := message.(type) {
		case protocol.GuestCommandOutput:
			if frame.RequestID != requestID || frame.SandboxID != client.hello.SandboxID {
				return CommandResult{}, errors.New("Guest command output subject does not match request")
			}
			if frame.Sequence != wantSequence {
				return CommandResult{}, fmt.Errorf("Guest command output sequence = %d, want %d", frame.Sequence, wantSequence)
			}
			wantSequence++
			decoded, err := base64.StdEncoding.DecodeString(frame.DataBase64)
			if err != nil {
				return CommandResult{}, fmt.Errorf("decode Guest command output: %w", err)
			}
			if onOutput != nil {
				if err := onOutput(OutputChunk{Sequence: frame.Sequence, Stream: frame.Stream, Data: decoded}); err != nil {
					_ = client.connection.Close()
					return CommandResult{}, err
				}
			}
		case protocol.GuestCommandResult:
			if frame.RequestID != requestID || frame.SandboxID != client.hello.SandboxID {
				return CommandResult{}, errors.New("Guest command result subject does not match request")
			}
			return CommandResult{
				ExitCode:        frame.ExitCode,
				Signal:          frame.Signal,
				TimedOut:        frame.TimedOut,
				OutputTruncated: frame.OutputTruncated,
			}, nil
		case protocol.GuestSSHAgentRequest:
			if frame.CommandRequestID != requestID || frame.SandboxID != client.hello.SandboxID {
				return CommandResult{}, errors.New("Guest SSH-agent request subject does not match command")
			}
			response := protocol.GuestSSHAgentResponse{
				Tag: "GuestSshAgentResponse", ProtocolVersion: protocol.Version,
				CommandRequestID: requestID, AgentRequestID: frame.AgentRequestID, SandboxID: client.hello.SandboxID,
			}
			decoded, decodeErr := base64.StdEncoding.DecodeString(frame.DataBase64)
			if decodeErr != nil {
				return CommandResult{}, fmt.Errorf("decode Guest SSH-agent request: %w", decodeErr)
			}
			if command.SSHAgent == nil {
				response.Status = "failed"
				response.Detail = "Host SSH identity is unavailable for this command"
			} else if forwarded, forwardErr := command.SSHAgent.RoundTrip(ctx, decoded); forwardErr != nil {
				response.Status = "failed"
				response.Detail = "Host SSH identity is unavailable for this command"
			} else {
				response.Status = "succeeded"
				response.DataBase64 = base64.StdEncoding.EncodeToString(forwarded)
			}
			encodedResponse, encodeErr := jsonForValidation(response)
			if encodeErr != nil {
				return CommandResult{}, encodeErr
			}
			if _, decodeErr := protocol.Decode(encodedResponse); decodeErr != nil {
				return CommandResult{}, fmt.Errorf("validate Guest SSH-agent response: %w", decodeErr)
			}
			if err := client.writer.write(response); err != nil {
				return CommandResult{}, fmt.Errorf("write Guest SSH-agent response: %w", err)
			}
		default:
			return CommandResult{}, fmt.Errorf("unexpected Guest command frame %T", message)
		}
	}
}

func (client *Client) MaterializeRepository(ctx context.Context, materialization RepositoryMaterialization) (protocol.RepositoryMaterializationObservation, error) {
	client.operations.Lock()
	defer client.operations.Unlock()
	if client.hello == nil {
		return protocol.RepositoryMaterializationObservation{}, errors.New("Guest handshake must complete before materializing a repository")
	}
	if materialization.Timeout <= 0 || materialization.Timeout%time.Second != 0 || materialization.Timeout > 10*time.Minute {
		return protocol.RepositoryMaterializationObservation{}, errors.New("Guest repository timeout must be between one second and ten minutes")
	}
	requestID, err := newRandomID()
	if err != nil {
		return protocol.RepositoryMaterializationObservation{}, err
	}
	request := protocol.GuestRepositoryMaterializeRequest{
		Tag: "GuestRepositoryMaterializeRequest", ProtocolVersion: protocol.Version,
		RequestID: requestID, SandboxID: client.hello.SandboxID,
		Repository: materialization.Intent, TimeoutSeconds: uint64(materialization.Timeout / time.Second),
	}
	encoded, err := jsonForValidation(request)
	if err != nil {
		return protocol.RepositoryMaterializationObservation{}, err
	}
	if _, err := protocol.Decode(encoded); err != nil {
		return protocol.RepositoryMaterializationObservation{}, fmt.Errorf("validate Guest repository request: %w", err)
	}
	clearDeadline, err := applyDeadline(ctx, client.connection)
	if err != nil {
		return protocol.RepositoryMaterializationObservation{}, err
	}
	defer clearDeadline()
	if err := client.writer.write(request); err != nil {
		return protocol.RepositoryMaterializationObservation{}, fmt.Errorf("write Guest repository request: %w", err)
	}
	encoded, err = readFrame(client.reader)
	if err != nil {
		return protocol.RepositoryMaterializationObservation{}, fmt.Errorf("read Guest repository result: %w", err)
	}
	message, err := protocol.Decode(encoded)
	if err != nil {
		return protocol.RepositoryMaterializationObservation{}, fmt.Errorf("decode Guest repository result: %w", err)
	}
	result, ok := message.(protocol.GuestRepositoryMaterializeResult)
	if !ok {
		return protocol.RepositoryMaterializationObservation{}, fmt.Errorf("unexpected Guest repository frame %T", message)
	}
	if result.RequestID != requestID || result.SandboxID != client.hello.SandboxID {
		return protocol.RepositoryMaterializationObservation{}, errors.New("Guest repository result subject does not match request")
	}
	if result.Status != "succeeded" || result.Repository == nil {
		return protocol.RepositoryMaterializationObservation{}, errors.New(result.Detail)
	}
	return *result.Repository, nil
}

func (client *Client) Close() error { return client.connection.Close() }

func applyDeadline(ctx context.Context, connection net.Conn) (func(), error) {
	deadline, ok := ctx.Deadline()
	if ok {
		if err := connection.SetDeadline(deadline); err != nil {
			return nil, err
		}
	}
	stopCancellation := context.AfterFunc(ctx, func() { _ = connection.SetDeadline(time.Now()) })
	return func() {
		stopCancellation()
		_ = connection.SetDeadline(time.Time{})
	}, nil
}

func newRandomID() (protocol.RandomID, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", fmt.Errorf("generate Guest request ID: %w", err)
	}
	value[6] = (value[6] & 0x0f) | 0x40
	value[8] = (value[8] & 0x3f) | 0x80
	return protocol.RandomID(fmt.Sprintf(
		"%x-%x-%x-%x-%x",
		value[0:4],
		value[4:6],
		value[6:8],
		value[8:10],
		value[10:16],
	)), nil
}
