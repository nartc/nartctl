// Package owneragent exposes one pinned SSH signer from an owner-session agent
// through a stable Host-local socket. It never forwards key-management
// operations or unrelated identities.
package owneragent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

const (
	defaultDialTimeout           = 5 * time.Second
	defaultConnectionTimeout     = 30 * time.Minute
	defaultMaximumConnections    = 4
	maximumAgentSignPayloadBytes = 256 * 1024
)

var sshFingerprintPattern = regexp.MustCompile(`^SHA256:[A-Za-z0-9+/]{43}=$|^SHA256:[A-Za-z0-9+/]{43}$`)

type Server struct {
	UpstreamSocket       string
	SocketPath           string
	PublicKeyFingerprint string
	DialTimeout          time.Duration
	ConnectionTimeout    time.Duration
	MaximumConnections   int
	Logger               *slog.Logger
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
		return fmt.Errorf("listen on filtered owner-agent socket: %w", err)
	}
	defer func() {
		_ = listener.Close()
		_ = os.Remove(server.SocketPath)
	}()
	if err := os.Chmod(server.SocketPath, 0o660); err != nil {
		return fmt.Errorf("protect filtered owner-agent socket: %w", err)
	}

	semaphore := make(chan struct{}, server.MaximumConnections)
	var connections sync.WaitGroup
	for {
		if unixListener, ok := listener.(*net.UnixListener); ok {
			if err := unixListener.SetDeadline(time.Now().Add(100 * time.Millisecond)); err != nil {
				return fmt.Errorf("set filtered owner-agent accept deadline: %w", err)
			}
		}
		downstream, err := listener.Accept()
		if err != nil {
			var networkError net.Error
			if errors.As(err, &networkError) && networkError.Timeout() {
				if ctx.Err() != nil {
					break
				}
				continue
			}
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				break
			}
			return fmt.Errorf("accept filtered owner-agent connection: %w", err)
		}
		select {
		case semaphore <- struct{}{}:
			connections.Add(1)
			go func() {
				defer connections.Done()
				defer func() { <-semaphore }()
				if err := server.serveConnection(ctx, downstream); err != nil && ctx.Err() == nil {
					server.Logger.Warn("filtered owner-agent connection closed", "error", err)
				}
			}()
		default:
			_ = downstream.Close()
			server.Logger.Warn("filtered owner-agent connection rejected", "reason", "connection limit reached")
		}
	}
	_ = listener.Close()
	connections.Wait()
	return nil
}

func (server Server) serveConnection(ctx context.Context, downstream net.Conn) error {
	defer downstream.Close()
	deadline := time.Now().Add(server.ConnectionTimeout)
	if err := downstream.SetDeadline(deadline); err != nil {
		return fmt.Errorf("set filtered owner-agent connection deadline: %w", err)
	}
	dialContext, cancel := context.WithTimeout(ctx, server.DialTimeout)
	defer cancel()
	upstream, err := (&net.Dialer{}).DialContext(dialContext, "unix", server.UpstreamSocket)
	if err != nil {
		return fmt.Errorf("connect owner-session SSH agent: %w", err)
	}
	defer upstream.Close()
	stopCancellation := context.AfterFunc(ctx, func() {
		_ = downstream.Close()
		_ = upstream.Close()
	})
	defer stopCancellation()
	if err := upstream.SetDeadline(deadline); err != nil {
		return fmt.Errorf("set owner-session SSH agent deadline: %w", err)
	}

	filtered, err := newFilteredAgent(agent.NewClient(upstream), server.PublicKeyFingerprint)
	if err != nil {
		return err
	}
	if err := agent.ServeAgent(filtered, downstream); err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, net.ErrClosed) {
		return fmt.Errorf("serve filtered owner-agent protocol: %w", err)
	}
	return nil
}

func (server Server) withDefaults() Server {
	if server.DialTimeout == 0 {
		server.DialTimeout = defaultDialTimeout
	}
	if server.ConnectionTimeout == 0 {
		server.ConnectionTimeout = defaultConnectionTimeout
	}
	if server.MaximumConnections == 0 {
		server.MaximumConnections = defaultMaximumConnections
	}
	if server.Logger == nil {
		server.Logger = slog.Default()
	}
	return server
}

func (server Server) validate() error {
	for name, path := range map[string]string{
		"upstream owner-agent socket": server.UpstreamSocket,
		"filtered owner-agent socket": server.SocketPath,
	} {
		if path == "" || !filepath.IsAbs(path) || filepath.Clean(path) != path {
			return fmt.Errorf("%s path must be absolute and clean", name)
		}
	}
	if server.UpstreamSocket == server.SocketPath {
		return errors.New("upstream and filtered owner-agent sockets must differ")
	}
	if !sshFingerprintPattern.MatchString(server.PublicKeyFingerprint) {
		return errors.New("owner-agent public-key fingerprint must be an SSH SHA-256 fingerprint")
	}
	if server.DialTimeout <= 0 || server.ConnectionTimeout <= 0 || server.MaximumConnections <= 0 {
		return errors.New("owner-agent bridge bounds must be positive")
	}
	return nil
}

func removeStaleSocket(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect filtered owner-agent socket: %w", err)
	}
	if info.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("refusing to replace non-socket filtered owner-agent path %q", path)
	}
	connection, dialErr := net.DialTimeout("unix", path, 250*time.Millisecond)
	if dialErr == nil {
		_ = connection.Close()
		return fmt.Errorf("filtered owner-agent socket %q is already active", path)
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("remove stale filtered owner-agent socket: %w", err)
	}
	return nil
}

type filteredAgent struct {
	upstream agent.ExtendedAgent
	key      *agent.Key
	public   ssh.PublicKey
}

func newFilteredAgent(upstream agent.ExtendedAgent, fingerprint string) (*filteredAgent, error) {
	keys, err := upstream.List()
	if err != nil {
		return nil, fmt.Errorf("list owner-session SSH identities: %w", err)
	}
	var selected *agent.Key
	var public ssh.PublicKey
	for _, key := range keys {
		candidate, err := ssh.ParsePublicKey(key.Blob)
		if err != nil || ssh.FingerprintSHA256(candidate) != fingerprint {
			continue
		}
		if selected != nil {
			return nil, errors.New("owner-session SSH agent exposes the pinned identity more than once")
		}
		selected = &agent.Key{Format: key.Format, Blob: append([]byte(nil), key.Blob...), Comment: key.Comment}
		public = candidate
	}
	if selected == nil {
		return nil, errors.New("owner-session SSH agent does not expose the pinned identity")
	}
	return &filteredAgent{upstream: upstream, key: selected, public: public}, nil
}

func (filtered *filteredAgent) List() ([]*agent.Key, error) {
	return []*agent.Key{{
		Format:  filtered.key.Format,
		Blob:    append([]byte(nil), filtered.key.Blob...),
		Comment: filtered.key.Comment,
	}}, nil
}

func (filtered *filteredAgent) Sign(key ssh.PublicKey, data []byte) (*ssh.Signature, error) {
	if err := filtered.authorizeSign(key, data); err != nil {
		return nil, err
	}
	return filtered.upstream.Sign(filtered.public, data)
}

func (filtered *filteredAgent) SignWithFlags(key ssh.PublicKey, data []byte, flags agent.SignatureFlags) (*ssh.Signature, error) {
	if err := filtered.authorizeSign(key, data); err != nil {
		return nil, err
	}
	return filtered.upstream.SignWithFlags(filtered.public, data, flags)
}

func (filtered *filteredAgent) authorizeSign(key ssh.PublicKey, data []byte) error {
	if key == nil || !bytes.Equal(key.Marshal(), filtered.public.Marshal()) || ssh.FingerprintSHA256(key) != ssh.FingerprintSHA256(filtered.public) {
		return errors.New("SSH signature requested for an identity outside the filtered owner-agent")
	}
	if len(data) > maximumAgentSignPayloadBytes {
		return fmt.Errorf("SSH signature payload exceeds %d bytes", maximumAgentSignPayloadBytes)
	}
	return nil
}

func (*filteredAgent) Add(agent.AddedKey) error {
	return errors.New("SSH identity mutation is disabled")
}
func (*filteredAgent) Remove(ssh.PublicKey) error {
	return errors.New("SSH identity mutation is disabled")
}
func (*filteredAgent) RemoveAll() error    { return errors.New("SSH identity mutation is disabled") }
func (*filteredAgent) Lock([]byte) error   { return errors.New("SSH agent locking is disabled") }
func (*filteredAgent) Unlock([]byte) error { return errors.New("SSH agent unlocking is disabled") }
func (*filteredAgent) Extension(string, []byte) ([]byte, error) {
	return nil, agent.ErrExtensionUnsupported
}

func (filtered *filteredAgent) Signers() ([]ssh.Signer, error) {
	return []ssh.Signer{filteredSigner{agent: filtered}}, nil
}

type filteredSigner struct{ agent *filteredAgent }

func (signer filteredSigner) PublicKey() ssh.PublicKey { return signer.agent.public }

func (signer filteredSigner) Sign(_ io.Reader, data []byte) (*ssh.Signature, error) {
	return signer.agent.Sign(signer.agent.public, data)
}
