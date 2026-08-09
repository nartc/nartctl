package guest

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/nartc/nartctl/internal/protocol"
	"github.com/nartc/nartctl/internal/sshagentrelay"
)

const (
	guestSSHAgentSocketPath = "/run/nartctl/ssh-agent.sock"
	guestSSHAgentFailure    = byte(5)
	guestAgentConnections   = 4
)

type agentRoundTripResult struct {
	response []byte
	err      error
}

type agentPendingRequest struct {
	commandRequestID protocol.RandomID
	sandboxID        protocol.RandomID
	result           chan agentRoundTripResult
}

type agentResponseRouter struct {
	mutex   sync.Mutex
	pending map[protocol.RandomID]agentPendingRequest
	closed  error
}

func newAgentResponseRouter() *agentResponseRouter {
	return &agentResponseRouter{pending: make(map[protocol.RandomID]agentPendingRequest)}
}

func (router *agentResponseRouter) roundTrip(
	ctx context.Context,
	writer *frameWriter,
	commandRequestID protocol.RandomID,
	sandboxID protocol.RandomID,
	request []byte,
) ([]byte, error) {
	agentRequestID, err := newRandomID()
	if err != nil {
		return nil, err
	}
	result := make(chan agentRoundTripResult, 1)
	router.mutex.Lock()
	if router.closed != nil {
		err := router.closed
		router.mutex.Unlock()
		return nil, err
	}
	router.pending[agentRequestID] = agentPendingRequest{
		commandRequestID: commandRequestID,
		sandboxID:        sandboxID,
		result:           result,
	}
	router.mutex.Unlock()
	defer func() {
		router.mutex.Lock()
		delete(router.pending, agentRequestID)
		router.mutex.Unlock()
	}()
	message := protocol.GuestSSHAgentRequest{
		Tag: "GuestSshAgentRequest", ProtocolVersion: protocol.Version,
		CommandRequestID: commandRequestID, AgentRequestID: agentRequestID, SandboxID: sandboxID,
		DataBase64: base64.StdEncoding.EncodeToString(request),
	}
	if encoded, encodeErr := jsonForValidation(message); encodeErr != nil {
		return nil, encodeErr
	} else if _, decodeErr := protocol.Decode(encoded); decodeErr != nil {
		return nil, fmt.Errorf("validate Guest SSH-agent request: %w", decodeErr)
	}
	if err := writer.write(message); err != nil {
		return nil, fmt.Errorf("write Guest SSH-agent request: %w", err)
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case received := <-result:
		return received.response, received.err
	}
}

func (router *agentResponseRouter) deliver(response protocol.GuestSSHAgentResponse) error {
	router.mutex.Lock()
	pending, found := router.pending[response.AgentRequestID]
	if found {
		delete(router.pending, response.AgentRequestID)
	}
	router.mutex.Unlock()
	if !found {
		return errors.New("Guest SSH-agent response has no pending request")
	}
	if response.CommandRequestID != pending.commandRequestID || response.SandboxID != pending.sandboxID {
		return errors.New("Guest SSH-agent response subject does not match its pending request")
	}
	result := agentRoundTripResult{}
	if response.Status == "failed" {
		result.err = errors.New(response.Detail)
	} else {
		decoded, err := base64.StdEncoding.DecodeString(response.DataBase64)
		if err != nil {
			result.err = fmt.Errorf("decode Guest SSH-agent response: %w", err)
		} else {
			result.response = decoded
		}
	}
	pending.result <- result
	return nil
}

func (router *agentResponseRouter) close(cause error) {
	if cause == nil {
		cause = errors.New("Guest transport closed")
	}
	router.mutex.Lock()
	if router.closed != nil {
		router.mutex.Unlock()
		return
	}
	router.closed = cause
	pending := router.pending
	router.pending = make(map[protocol.RandomID]agentPendingRequest)
	router.mutex.Unlock()
	for _, request := range pending {
		request.result <- agentRoundTripResult{err: cause}
	}
}

type commandAgentServer struct {
	cancel   context.CancelFunc
	listener *net.UnixListener
	path     string
	done     chan struct{}
	wait     sync.WaitGroup
}

func startCommandAgent(
	parent context.Context,
	rootDirectory string,
	writer *frameWriter,
	router *agentResponseRouter,
	request protocol.GuestCommandRequest,
) (*commandAgentServer, string, error) {
	path := guestSSHAgentSocketPath
	if rootDirectory != "" && rootDirectory != "/" {
		path = filepath.Join(rootDirectory, filepath.FromSlash(guestSSHAgentSocketPath[1:]))
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, "", fmt.Errorf("create Guest SSH-agent runtime directory: %w", err)
	}
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return nil, "", fmt.Errorf("refusing to replace non-socket Guest SSH-agent path %q", path)
		}
		if err := os.Remove(path); err != nil {
			return nil, "", fmt.Errorf("remove stale Guest SSH-agent socket: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, "", fmt.Errorf("inspect Guest SSH-agent socket: %w", err)
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, "", fmt.Errorf("listen on Guest SSH-agent socket: %w", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = listener.Close()
		_ = os.Remove(path)
		return nil, "", fmt.Errorf("protect Guest SSH-agent socket: %w", err)
	}
	ctx, cancel := context.WithCancel(parent)
	server := &commandAgentServer{cancel: cancel, listener: listener, path: path, done: make(chan struct{})}
	go server.serve(ctx, writer, router, request)
	return server, path, nil
}

func (server *commandAgentServer) serve(
	ctx context.Context,
	writer *frameWriter,
	router *agentResponseRouter,
	request protocol.GuestCommandRequest,
) {
	defer close(server.done)
	semaphore := make(chan struct{}, guestAgentConnections)
	for {
		if err := server.listener.SetDeadline(time.Now().Add(100 * time.Millisecond)); err != nil {
			return
		}
		connection, err := server.listener.AcceptUnix()
		if err != nil {
			var networkError net.Error
			if errors.As(err, &networkError) && networkError.Timeout() {
				if ctx.Err() != nil {
					return
				}
				continue
			}
			return
		}
		select {
		case semaphore <- struct{}{}:
			server.wait.Add(1)
			go func() {
				defer server.wait.Done()
				defer func() { <-semaphore }()
				server.serveConnection(ctx, connection, writer, router, request)
			}()
		default:
			_ = connection.Close()
		}
	}
}

func (server *commandAgentServer) serveConnection(
	ctx context.Context,
	connection *net.UnixConn,
	writer *frameWriter,
	router *agentResponseRouter,
	request protocol.GuestCommandRequest,
) {
	defer connection.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = connection.SetDeadline(deadline)
	}
	stopCancellation := context.AfterFunc(ctx, func() { _ = connection.Close() })
	defer stopCancellation()
	for {
		packet, err := sshagentrelay.ReadPacket(connection)
		if err != nil {
			return
		}
		response, err := router.roundTrip(ctx, writer, request.RequestID, request.SandboxID, packet)
		if err != nil {
			_ = sshagentrelay.WritePacket(connection, []byte{guestSSHAgentFailure})
			continue
		}
		if err := sshagentrelay.WritePacket(connection, response); err != nil {
			return
		}
	}
}

func (server *commandAgentServer) Close() {
	server.cancel()
	_ = server.listener.Close()
	<-server.done
	server.wait.Wait()
	_ = os.Remove(server.path)
}
