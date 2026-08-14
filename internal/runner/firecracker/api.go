package firecracker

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

const maxAPIResponseBytes = 64 * 1024

type UnixAPIClient struct {
	// Transport is injectable only for deterministic API contract tests. The
	// production zero value always dials APISocketPath over Unix HTTP.
	Transport http.RoundTripper
}

type apiRequest struct {
	method string
	path   string
	body   any
}

func (api UnixAPIClient) ConfigureAndStart(ctx context.Context, config BootConfiguration) error {
	requests := []apiRequest{
		{
			method: http.MethodPut,
			path:   "/machine-config",
			body: map[string]any{
				"vcpu_count":        config.VCPUCount,
				"mem_size_mib":      config.MemoryMiB,
				"track_dirty_pages": false,
			},
		},
		{
			method: http.MethodPut,
			path:   "/boot-source",
			body: map[string]any{
				"kernel_image_path": config.KernelPath,
				"boot_args":         config.BootArgs,
			},
		},
		{
			method: http.MethodPut,
			path:   "/drives/rootfs",
			body: map[string]any{
				"drive_id":       "rootfs",
				"path_on_host":   config.DiskPath,
				"is_root_device": true,
				"is_read_only":   false,
			},
		},
	}
	if config.Network != nil {
		if err := validateNetworkConfig(*config.Network); err != nil {
			return err
		}
		requests = append(requests, apiRequest{
			method: http.MethodPut,
			path:   "/network-interfaces/" + config.Network.InterfaceID,
			body: map[string]any{
				"iface_id":      config.Network.InterfaceID,
				"guest_mac":     config.Network.GuestMAC,
				"host_dev_name": config.Network.TAPName,
			},
		})
	}
	requests = append(requests,
		apiRequest{
			method: http.MethodPut,
			path:   "/vsock",
			body: map[string]any{
				"guest_cid": config.GuestCID,
				"uds_path":  config.VsockPath,
				"vsock_id":  "guest-agent",
			},
		},
		apiRequest{
			method: http.MethodPut,
			path:   "/actions",
			body: map[string]any{
				"action_type": "InstanceStart",
			},
		},
	)

	transport := clientTransport(config.APISocketPath)
	if api.Transport != nil {
		transport = api.Transport
	}
	if closable, ok := transport.(*http.Transport); ok {
		defer closable.CloseIdleConnections()
	}
	httpClient := &http.Client{Transport: transport}
	for _, request := range requests {
		encoded, err := json.Marshal(request.body)
		if err != nil {
			return fmt.Errorf("encode Firecracker API request %s: %w", request.path, err)
		}
		httpRequest, err := http.NewRequestWithContext(ctx, request.method, "http://firecracker"+request.path, bytes.NewReader(encoded))
		if err != nil {
			return fmt.Errorf("create Firecracker API request %s: %w", request.path, err)
		}
		httpRequest.Header.Set("Content-Type", "application/json")
		response, err := httpClient.Do(httpRequest)
		if err != nil {
			return fmt.Errorf("send Firecracker API request %s: %w", request.path, err)
		}
		body, readErr := io.ReadAll(io.LimitReader(response.Body, maxAPIResponseBytes+1))
		closeErr := response.Body.Close()
		if readErr != nil {
			return fmt.Errorf("read Firecracker API response %s: %w", request.path, readErr)
		}
		if closeErr != nil {
			return fmt.Errorf("close Firecracker API response %s: %w", request.path, closeErr)
		}
		if len(body) > maxAPIResponseBytes {
			return fmt.Errorf("Firecracker API response %s exceeds %d bytes", request.path, maxAPIResponseBytes)
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			return fmt.Errorf("Firecracker API request %s failed with %s: %s", request.path, response.Status, bytes.TrimSpace(body))
		}
	}
	return nil
}

func clientTransport(socketPath string) http.RoundTripper {
	return &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socketPath)
		},
	}
}

type PollSocketWaiter struct{}

func (PollSocketWaiter) Wait(ctx context.Context, path string) error {
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		info, err := os.Stat(path)
		if err == nil {
			if info.Mode()&os.ModeSocket == 0 {
				return fmt.Errorf("Firecracker API path is not a socket: %s", path)
			}
			return nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
