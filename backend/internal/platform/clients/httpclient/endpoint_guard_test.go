package httpclient

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

func get(t *testing.T, g *EndpointGuard, url string) (int, error) {
	t.Helper()
	client := NewStreamingHTTPClient(g.Transport())
	client.CheckRedirect = g.CheckRedirect
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	_ = resp.Body.Close()
	return resp.StatusCode, nil
}

func TestEndpointGuardChecksTheSocket(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { calls++ }))
	defer server.Close()
	byName := strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	for name, g := range map[string]*EndpointGuard{
		"public only":   {},
		"private too":   {AllowPrivate: true},
		"no interfaces": {AllowPrivate: true, Subnets: func() ([]netip.Prefix, error) { return nil, errors.New("no list") }},
	} {
		for _, url := range []string{server.URL, byName} {
			if _, err := get(t, g, url); !errors.Is(err, integrations.ErrAddressRefused) {
				t.Errorf("%s: %s = %v, want refused", name, url, err)
			}
		}
	}
	if calls != 0 {
		t.Errorf("the server got %d refused calls", calls)
	}
}

func TestEndpointGuardRefusesItsOwnSubnet(t *testing.T) {
	g := &EndpointGuard{AllowPrivate: true, Subnets: func() ([]netip.Prefix, error) {
		return []netip.Prefix{netip.MustParsePrefix("10.200.0.0/16")}, nil
	}}
	if _, err := get(t, g, "http://10.200.3.4:9"); !errors.Is(err, integrations.ErrAddressRefused) {
		t.Errorf("an address of the own subnet = %v, want refused", err)
	}
	own, err := interfaceSubnets()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range own {
		if err := integrations.CheckEndpointAddress(p.Addr(), true, own); err == nil {
			t.Errorf("the interface subnet %s passes", p)
		}
	}
	if len(own) == 0 {
		t.Error("no interface subnet listed")
	}
}

func TestEndpointGuardRedirects(t *testing.T) {
	var reached bool
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer target.Close()
	var location string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/done" {
			return
		}
		http.Redirect(w, r, location, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	// The check lets the test reach loopback, so only the redirect rule refuses.
	g := &EndpointGuard{Check: func(netip.Addr) error { return nil }}
	for _, to := range []string{target.URL, "http://169.254.169.254/latest", strings.Replace(server.URL, "http://", "https://", 1)} {
		location = to
		if _, err := get(t, g, server.URL); !errors.Is(err, ErrRedirectRefused) {
			t.Errorf("redirect to %s = %v, want refused", to, err)
		}
	}
	if reached {
		t.Error("the redirect target was called")
	}
	location = "/done"
	if status, err := get(t, g, server.URL); err != nil || status != http.StatusOK {
		t.Errorf("a redirect on the same host = %d, %v", status, err)
	}
}
