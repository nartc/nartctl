package hostsession

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLocalAPIResolverReturnsStableNodeID(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/localapi/v0/whois" || request.URL.Query().Get("addr") != "100.74.237.107:7443" {
			t.Errorf("unexpected WhoIs request URL: %s", request.URL.String())
		}
		if request.Header.Get("Tailscale-Cap") != TailscaleCapabilityVersion {
			t.Errorf("unexpected Tailscale-Cap header: %q", request.Header.Get("Tailscale-Cap"))
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"Node":{"StableID":"nibEFqbuvF11CNTRL"}}`))
	}))
	defer server.Close()

	resolver := LocalAPIResolver{Client: server.Client(), BaseURL: server.URL}
	nodeID, err := resolver.WhoIs(context.Background(), "100.74.237.107:7443")
	if err != nil {
		t.Fatal(err)
	}
	if nodeID != controllerNodeID {
		t.Fatalf("stable node ID = %q", nodeID)
	}
}

func TestLocalAPIResolverRejectsMissingIdentity(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"Node":{}}`))
	}))
	defer server.Close()

	resolver := LocalAPIResolver{Client: server.Client(), BaseURL: server.URL}
	if _, err := resolver.WhoIs(context.Background(), "100.74.237.107"); err == nil {
		t.Fatal("expected missing stable node ID to fail")
	}
}
