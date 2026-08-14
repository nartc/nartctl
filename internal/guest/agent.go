// Package guest implements the Linux Guest agent and the Host-side transport
// used to control it.
package guest

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/nartc/nartctl/internal/protocol"
)

const commandOutputChunkBytes = 64 * 1024

type Agent struct {
	Hello             protocol.GuestHello
	RootDirectory     string
	SSHKnownHostsPath string
}

func (agent Agent) Serve(ctx context.Context, connection io.ReadWriteCloser) error {
	connectionContext, cancel := context.WithCancel(ctx)
	router := newAgentResponseRouter()
	var operations sync.WaitGroup
	defer func() {
		cancel()
		router.close(errors.New("Guest transport closed"))
		_ = connection.Close()
		operations.Wait()
	}()
	stopCancellation := context.AfterFunc(connectionContext, func() { _ = connection.Close() })
	defer stopCancellation()
	encodedHello, err := jsonForValidation(agent.Hello)
	if err != nil {
		return fmt.Errorf("encode GuestHello: %w", err)
	}
	message, err := protocol.Decode(encodedHello)
	if err != nil {
		return fmt.Errorf("validate GuestHello: %w", err)
	}
	if _, ok := message.(protocol.GuestHello); !ok {
		return errors.New("GuestHello validation returned an unexpected message")
	}
	writer := &frameWriter{writer: connection}
	if err := writer.write(agent.Hello); err != nil {
		return fmt.Errorf("write GuestHello: %w", err)
	}
	reader := bufio.NewReaderSize(connection, 64*1024)
	active := make(chan struct{}, 1)
	for {
		encoded, err := readFrame(reader)
		if err != nil {
			return err
		}
		message, err := protocol.Decode(encoded)
		if err != nil {
			return fmt.Errorf("decode Guest request: %w", err)
		}
		switch request := message.(type) {
		case protocol.GuestCommandRequest:
			if request.SandboxID != agent.Hello.SandboxID {
				return errors.New("Guest request Sandbox ID does not match this Guest")
			}
			select {
			case active <- struct{}{}:
			default:
				return errors.New("Guest received a command while another operation is active")
			}
			operations.Add(1)
			go func() {
				defer operations.Done()
				result, err := agent.runCommand(connectionContext, writer, router, request)
				<-active
				if err == nil {
					err = writer.write(result)
				}
				if err != nil {
					_ = connection.Close()
				}
			}()
		case protocol.GuestRepositoryMaterializeRequest:
			if request.SandboxID != agent.Hello.SandboxID {
				return errors.New("Guest request Sandbox ID does not match this Guest")
			}
			select {
			case active <- struct{}{}:
			default:
				return errors.New("Guest received repository materialization while another operation is active")
			}
			if err := agent.materializeRepository(connectionContext, writer, request); err != nil {
				<-active
				return err
			}
			<-active
		case protocol.GuestSSHAgentResponse:
			if err := router.deliver(request); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unsupported Guest request %T", message)
		}
	}
}

func (agent Agent) materializeRepository(parent context.Context, writer *frameWriter, request protocol.GuestRepositoryMaterializeRequest) error {
	ctx, cancel := context.WithTimeout(parent, time.Duration(request.TimeoutSeconds)*time.Second)
	defer cancel()
	rootDirectory := agent.RootDirectory
	if rootDirectory == "" {
		rootDirectory = "/"
	}
	repository, err := materializeRepository(ctx, rootDirectory, request.RequestID, request.Repository)
	if err != nil {
		return writer.write(protocol.GuestRepositoryMaterializeResult{
			Tag: "GuestRepositoryMaterializeResult", ProtocolVersion: protocol.Version,
			RequestID: request.RequestID, SandboxID: request.SandboxID, Status: "failed",
			Detail: boundedRepositoryDetail(err.Error()),
		})
	}
	return writer.write(protocol.GuestRepositoryMaterializeResult{
		Tag: "GuestRepositoryMaterializeResult", ProtocolVersion: protocol.Version,
		RequestID: request.RequestID, SandboxID: request.SandboxID, Status: "succeeded",
		Repository: &repository, Detail: "repository bundle materialized at the exact base commit",
	})
}

func boundedRepositoryDetail(detail string) string {
	if len(detail) <= 4096 {
		return detail
	}
	end := 4096
	for end > 0 && !utf8.ValidString(detail[:end]) {
		end--
	}
	return detail[:end]
}

func (agent Agent) runCommand(
	parent context.Context,
	writer *frameWriter,
	router *agentResponseRouter,
	request protocol.GuestCommandRequest,
) (protocol.GuestCommandResult, error) {
	ctx, cancel := context.WithTimeout(parent, time.Duration(request.TimeoutSeconds)*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, request.Argv[0], request.Argv[1:]...)
	command.Dir = request.WorkingDirectory
	if agent.RootDirectory != "" && agent.RootDirectory != "/" && request.WorkingDirectory != "" {
		command.Dir = filepath.Join(agent.RootDirectory, strings.TrimPrefix(request.WorkingDirectory, "/"))
	}
	environment := make(map[string]string, len(request.Environment)+1)
	for name, value := range request.Environment {
		environment[name] = value
	}
	if request.SSHAgentEnabled {
		agentServer, agentSocketPath, err := startCommandAgent(ctx, agent.RootDirectory, writer, router, request)
		if err != nil {
			return protocol.GuestCommandResult{}, err
		}
		defer agentServer.Close()
		environment["SSH_AUTH_SOCK"] = agentSocketPath
		knownHostsPath := agent.SSHKnownHostsPath
		if knownHostsPath == "" {
			knownHostsPath = "/etc/ssh/ssh_known_hosts"
		}
		if !filepath.IsAbs(knownHostsPath) || filepath.Clean(knownHostsPath) != knownHostsPath || strings.ContainsAny(knownHostsPath, " \t\r\n") {
			return protocol.GuestCommandResult{}, errors.New("Guest SSH known_hosts path must be absolute, clean, and contain no whitespace")
		}
		environment["GIT_SSH_COMMAND"] = "/usr/bin/ssh -4 -o BatchMode=yes -o StrictHostKeyChecking=yes -o UserKnownHostsFile=" + knownHostsPath + " -o GlobalKnownHostsFile=/dev/null"
	}
	command.Env = mergedEnvironment(environment)
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.WaitDelay = 5 * time.Second
	command.Cancel = func() error {
		if command.Process == nil {
			return nil
		}
		err := syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		return err
	}

	output := &commandOutputWriter{
		writer:    writer,
		requestID: request.RequestID,
		sandboxID: request.SandboxID,
		remaining: request.MaxOutputBytes,
	}
	command.Stdout = output.stream("stdout")
	command.Stderr = output.stream("stderr")

	startErr := command.Start()
	if startErr != nil {
		return protocol.GuestCommandResult{
			Tag:             "GuestCommandResult",
			ProtocolVersion: protocol.Version,
			RequestID:       request.RequestID,
			SandboxID:       request.SandboxID,
			ExitCode:        -1,
			Signal:          "start-failed",
			TimedOut:        false,
			OutputTruncated: output.truncated,
		}, nil
	}
	waitErr := command.Wait()
	if output.err != nil {
		return protocol.GuestCommandResult{}, fmt.Errorf("stream Guest command output: %w", output.err)
	}

	exitCode := 0
	signal := ""
	if waitErr != nil {
		exitCode = command.ProcessState.ExitCode()
		var exitError *exec.ExitError
		if errors.As(waitErr, &exitError) {
			if status, ok := exitError.Sys().(syscall.WaitStatus); ok && status.Signaled() {
				signal = status.Signal().String()
			}
		} else if !errors.Is(waitErr, context.DeadlineExceeded) && !errors.Is(waitErr, context.Canceled) {
			return protocol.GuestCommandResult{}, fmt.Errorf("wait for Guest command: %w", waitErr)
		}
	}
	return protocol.GuestCommandResult{
		Tag:             "GuestCommandResult",
		ProtocolVersion: protocol.Version,
		RequestID:       request.RequestID,
		SandboxID:       request.SandboxID,
		ExitCode:        exitCode,
		Signal:          signal,
		TimedOut:        errors.Is(ctx.Err(), context.DeadlineExceeded),
		OutputTruncated: output.truncated,
	}, nil
}

type frameWriter struct {
	mutex  sync.Mutex
	writer io.Writer
}

func (writer *frameWriter) write(message any) error {
	encoded, err := json.Marshal(message)
	if err != nil {
		return err
	}
	if len(encoded) > protocol.MaxEncodedMessageBytes {
		return fmt.Errorf("encoded Guest message exceeds %d bytes", protocol.MaxEncodedMessageBytes)
	}
	encoded = append(encoded, '\n')
	writer.mutex.Lock()
	defer writer.mutex.Unlock()
	for len(encoded) > 0 {
		written, writeErr := writer.writer.Write(encoded)
		if writeErr != nil {
			return writeErr
		}
		if written <= 0 || written > len(encoded) {
			return io.ErrShortWrite
		}
		encoded = encoded[written:]
	}
	return nil
}

type commandOutputWriter struct {
	mutex     sync.Mutex
	writer    *frameWriter
	requestID protocol.RandomID
	sandboxID protocol.RandomID
	sequence  uint64
	remaining uint64
	truncated bool
	err       error
}

type commandStreamWriter struct {
	output *commandOutputWriter
	stream string
}

func (writer *commandOutputWriter) stream(stream string) io.Writer {
	return &commandStreamWriter{output: writer, stream: stream}
}

func (stream *commandStreamWriter) Write(data []byte) (int, error) {
	stream.output.mutex.Lock()
	defer stream.output.mutex.Unlock()
	originalLength := len(data)
	for len(data) > 0 && stream.output.remaining > 0 {
		chunkLength := len(data)
		if chunkLength > commandOutputChunkBytes {
			chunkLength = commandOutputChunkBytes
		}
		if uint64(chunkLength) > stream.output.remaining {
			chunkLength = int(stream.output.remaining)
		}
		chunk := data[:chunkLength]
		stream.output.sequence++
		err := stream.output.writer.write(protocol.GuestCommandOutput{
			Tag:             "GuestCommandOutput",
			ProtocolVersion: protocol.Version,
			RequestID:       stream.output.requestID,
			SandboxID:       stream.output.sandboxID,
			Sequence:        stream.output.sequence,
			Stream:          stream.stream,
			DataBase64:      base64.StdEncoding.EncodeToString(chunk),
		})
		if err != nil {
			stream.output.err = err
			return 0, err
		}
		stream.output.remaining -= uint64(chunkLength)
		data = data[chunkLength:]
	}
	if len(data) > 0 {
		stream.output.truncated = true
	}
	return originalLength, nil
}

func mergedEnvironment(overrides map[string]string) []string {
	values := make(map[string]string)
	for _, entry := range os.Environ() {
		name, value, found := strings.Cut(entry, "=")
		if found {
			values[name] = value
		}
	}
	for name, value := range overrides {
		values[name] = value
	}
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	environment := make([]string, 0, len(names))
	for _, name := range names {
		environment = append(environment, name+"="+values[name])
	}
	return environment
}

func readFrame(reader *bufio.Reader) ([]byte, error) {
	var encoded []byte
	for {
		fragment, err := reader.ReadSlice('\n')
		if len(encoded)+len(fragment) > protocol.MaxEncodedMessageBytes+1 {
			return nil, fmt.Errorf("encoded Guest frame exceeds %d bytes", protocol.MaxEncodedMessageBytes)
		}
		encoded = append(encoded, fragment...)
		if err == nil {
			return encoded[:len(encoded)-1], nil
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return nil, err
		}
	}
}
