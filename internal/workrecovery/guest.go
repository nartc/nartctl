package workrecovery

import (
	"context"
	"errors"
	"path/filepath"
	"sync"

	"github.com/nartc/nartctl/internal/guest"
	"github.com/nartc/nartctl/internal/protocol"
	"github.com/nartc/nartctl/internal/runner"
)

type GuestListener interface {
	Accept(context.Context) (*guest.Client, error)
	Close() error
}

type GuestListenerFactory interface {
	Listen(runner.SandboxSpec) (GuestListener, error)
}

type FirecrackerGuestListenerFactory struct {
	StateDirectory string
}

func (factory FirecrackerGuestListenerFactory) Listen(spec runner.SandboxSpec) (GuestListener, error) {
	if !filepath.IsAbs(factory.StateDirectory) || filepath.Clean(factory.StateDirectory) == string(filepath.Separator) ||
		spec.ID == "" || spec.GuestPort == 0 {
		return nil, errors.New("Firecracker Guest listener configuration is incomplete")
	}
	basePath := filepath.Join(factory.StateDirectory, "sandboxes", spec.ID, "guest.vsock")
	return guest.ListenFirecrackerVsock(basePath, spec.GuestPort)
}

type GuestSessionRegistry struct {
	mutex   sync.Mutex
	clients map[protocol.RandomID]*guest.Client
}

func NewGuestSessionRegistry() *GuestSessionRegistry {
	return &GuestSessionRegistry{clients: make(map[protocol.RandomID]*guest.Client)}
}

func (registry *GuestSessionRegistry) Has(sandboxID protocol.RandomID) bool {
	registry.mutex.Lock()
	defer registry.mutex.Unlock()
	return registry.clients[sandboxID] != nil
}

func (registry *GuestSessionRegistry) Client(sandboxID protocol.RandomID) (*guest.Client, bool) {
	registry.mutex.Lock()
	defer registry.mutex.Unlock()
	client := registry.clients[sandboxID]
	return client, client != nil
}

func (registry *GuestSessionRegistry) Replace(sandboxID protocol.RandomID, client *guest.Client) {
	registry.mutex.Lock()
	previous := registry.clients[sandboxID]
	if client == nil {
		delete(registry.clients, sandboxID)
	} else {
		registry.clients[sandboxID] = client
	}
	registry.mutex.Unlock()
	if previous != nil && previous != client {
		_ = previous.Close()
	}
}
