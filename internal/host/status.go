package host

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"
)

const (
	DefaultSocketPath      = "/run/nartctl/host.sock"
	StatusSchemaVersion    = 1
	MaxEncodedStatusBytes  = 64 * 1024
	defaultShutdownTimeout = 5 * time.Second
)

type BuildInfo struct {
	Name      string `json:"name"`
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuildTime string `json:"buildTime"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
}

type Status struct {
	SchemaVersion   int       `json:"schemaVersion"`
	Build           BuildInfo `json:"build"`
	ProtocolVersion int       `json:"protocolVersion"`
	PID             int       `json:"pid"`
	Ready           bool      `json:"ready"`
}

type Service struct {
	Build           BuildInfo
	ProtocolVersion int
	SocketPath      string
	Ready           func() bool
}

func (service Service) status() Status {
	ready := true
	if service.Ready != nil {
		ready = service.Ready()
	}
	return Status{
		SchemaVersion:   StatusSchemaVersion,
		Build:           service.Build,
		ProtocolVersion: service.ProtocolVersion,
		PID:             os.Getpid(),
		Ready:           ready,
	}
}

func (service Service) Serve(ctx context.Context) error {
	if err := validateService(service); err != nil {
		return err
	}
	if err := removeStaleSocket(service.SocketPath); err != nil {
		return err
	}

	listener, err := net.Listen("unix", service.SocketPath)
	if err != nil {
		return fmt.Errorf("listen on Host status socket: %w", err)
	}
	defer func() {
		_ = listener.Close()
		_ = os.Remove(service.SocketPath)
	}()
	if err := os.Chmod(service.SocketPath, 0o660); err != nil {
		return fmt.Errorf("set Host status socket permissions: %w", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(writer).Encode(service.status()); err != nil {
			return
		}
	})
	server := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	serveResult := make(chan error, 1)
	go func() {
		serveResult <- server.Serve(listener)
	}()

	select {
	case err := <-serveResult:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("serve Host status socket: %w", err)
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), defaultShutdownTimeout)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shut down Host status socket: %w", err)
		}
		err := <-serveResult
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve Host status socket: %w", err)
		}
		return nil
	}
}

func QueryStatus(ctx context.Context, socketPath string) (Status, error) {
	if socketPath == "" {
		return Status{}, errors.New("Host status socket path is empty")
	}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, "unix", socketPath)
		},
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://nartctl/status", nil)
	if err != nil {
		return Status{}, fmt.Errorf("create Host status request: %w", err)
	}
	response, err := client.Do(request)
	if err != nil {
		return Status{}, fmt.Errorf("query Host status: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return Status{}, fmt.Errorf("query Host status: HTTP %s", response.Status)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, MaxEncodedStatusBytes+1))
	if err != nil {
		return Status{}, fmt.Errorf("read Host status: %w", err)
	}
	if len(body) > MaxEncodedStatusBytes {
		return Status{}, fmt.Errorf("read Host status: response exceeds %d bytes", MaxEncodedStatusBytes)
	}
	var status Status
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&status); err != nil {
		return Status{}, fmt.Errorf("decode Host status: %w", err)
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return Status{}, fmt.Errorf("decode Host status: %w", err)
	}
	if err := validateStatus(status); err != nil {
		return Status{}, err
	}
	return status, nil
}

func validateService(service Service) error {
	if service.SocketPath == "" {
		return errors.New("Host status socket path is empty")
	}
	if service.ProtocolVersion <= 0 {
		return errors.New("Host protocol version must be positive")
	}
	if service.Build.Name != "nartctl-host" {
		return fmt.Errorf("unexpected Host build name %q", service.Build.Name)
	}
	return nil
}

func validateStatus(status Status) error {
	if status.SchemaVersion != StatusSchemaVersion {
		return fmt.Errorf("unsupported Host status schema version %d", status.SchemaVersion)
	}
	if status.Build.Name != "nartctl-host" {
		return fmt.Errorf("unexpected Host status build name %q", status.Build.Name)
	}
	if status.Build.Version == "" || status.Build.Commit == "" || status.Build.OS == "" || status.Build.Arch == "" {
		return errors.New("Host status contains incomplete build metadata")
	}
	if status.ProtocolVersion <= 0 {
		return errors.New("Host status contains an invalid protocol version")
	}
	if status.PID <= 0 {
		return errors.New("Host status contains an invalid process ID")
	}
	if !status.Ready {
		return errors.New("Host service is not ready")
	}
	return nil
}

func ensureJSONEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); errors.Is(err, io.EOF) {
		return nil
	} else if err != nil {
		return err
	}
	return errors.New("multiple JSON values are not allowed")
}

func removeStaleSocket(socketPath string) error {
	info, err := os.Lstat(socketPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect Host status socket: %w", err)
	}
	if info.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("refusing to replace non-socket Host status path %q", socketPath)
	}
	connection, dialErr := net.DialTimeout("unix", socketPath, 250*time.Millisecond)
	if dialErr == nil {
		_ = connection.Close()
		return fmt.Errorf("Host status socket %q is already active", socketPath)
	}
	if err := os.Remove(socketPath); err != nil {
		return fmt.Errorf("remove stale Host status socket: %w", err)
	}
	return nil
}
