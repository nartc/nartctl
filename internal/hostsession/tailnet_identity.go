package hostsession

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
)

const (
	DefaultTailscaleSocketPath = "/var/run/tailscale/tailscaled.sock"
	TailscaleCapabilityVersion = "142"
	maxWhoIsResponseBytes      = 1024 * 1024
)

type LocalAPIResolver struct {
	Client  *http.Client
	BaseURL string
}

func NewLocalAPIResolver(socketPath string) LocalAPIResolver {
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socketPath)
		},
	}
	return LocalAPIResolver{
		Client:  &http.Client{Transport: transport},
		BaseURL: "http://local-tailscaled.sock",
	}
}

func (resolver LocalAPIResolver) WhoIs(ctx context.Context, remoteAddress string) (string, error) {
	if remoteAddress == "" {
		return "", errors.New("Tailscale WhoIs remote address is empty")
	}
	if resolver.Client == nil {
		return "", errors.New("Tailscale LocalAPI HTTP client is missing")
	}
	if resolver.BaseURL == "" {
		return "", errors.New("Tailscale LocalAPI base URL is empty")
	}
	endpoint, err := url.Parse(resolver.BaseURL + "/localapi/v0/whois")
	if err != nil {
		return "", fmt.Errorf("build Tailscale WhoIs URL: %w", err)
	}
	query := endpoint.Query()
	query.Set("addr", remoteAddress)
	endpoint.RawQuery = query.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return "", fmt.Errorf("build Tailscale WhoIs request: %w", err)
	}
	request.Header.Set("Tailscale-Cap", TailscaleCapabilityVersion)
	response, err := resolver.Client.Do(request)
	if err != nil {
		return "", fmt.Errorf("query Tailscale WhoIs for %q: %w", remoteAddress, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, maxWhoIsResponseBytes))
		return "", fmt.Errorf("query Tailscale WhoIs for %q: unexpected HTTP status %s", remoteAddress, response.Status)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxWhoIsResponseBytes+1))
	if err != nil {
		return "", fmt.Errorf("read Tailscale WhoIs response for %q: %w", remoteAddress, err)
	}
	if len(body) > maxWhoIsResponseBytes {
		return "", fmt.Errorf("Tailscale WhoIs response for %q exceeds %d bytes", remoteAddress, maxWhoIsResponseBytes)
	}
	var result struct {
		Node struct {
			StableID string `json:"StableID"`
		} `json:"Node"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", fmt.Errorf("decode Tailscale WhoIs response for %q: %w", remoteAddress, err)
	}
	if result.Node.StableID == "" {
		return "", fmt.Errorf("Tailscale WhoIs response for %q has no stable node ID", remoteAddress)
	}
	return result.Node.StableID, nil
}
