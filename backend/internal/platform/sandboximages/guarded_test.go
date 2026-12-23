package sandboximages

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The transport given to the reader carries the request to the token server a registry names too, so the guard of the
// console judges both, and its refusal is told apart from an outage.
func TestRemoteRegistry_GuardsTheRegistryAndItsTokenServer(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="`+server.URL+`/token",service="r"`)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}))
	defer server.Close()
	host := strings.TrimPrefix(server.URL, "http://")
	auth, err := PullAuth(host, "bot", "password")
	if err != nil {
		t.Fatal(err)
	}

	var paths []string
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		paths = append(paths, r.URL.Path)
		if r.URL.Path == "/token" {
			return nil, integrations.ErrAddressRefused
		}
		return http.DefaultTransport.RoundTrip(r)
	})
	_, err = RemoteRegistry{Transport: rt}.Read(t.Context(), host+"/acme/go:1", auth)
	if !errors.Is(err, integrations.ErrAddressRefused) || !slices.Contains(paths, "/token") {
		t.Errorf("token server: err = %v after %v, want the address refused", err, paths)
	}

	// The console's own rule refuses loopback, and https only refuses a registry without it.
	for name, transport := range map[string]http.RoundTripper{
		"loopback": (&httpclient.EndpointGuard{AllowPrivate: true}).Transport(),
		"http":     httpclient.HTTPSOnly(http.DefaultTransport),
	} {
		_, err = RemoteRegistry{Transport: transport}.Read(t.Context(), host+"/acme/go:1", nil)
		if !errors.Is(err, integrations.ErrAddressRefused) {
			t.Errorf("%s: err = %v, want the address refused", name, err)
		}
	}
}
