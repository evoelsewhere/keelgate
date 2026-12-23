package egressgw

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/credentials"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
)

// A connection made in the console needs the operator's setting for a private
// address. Loopback and link-local are refused with it too.
func TestConsoleTarget(t *testing.T) {
	cases := map[string]struct{ strict, allowed bool }{
		"93.184.216.34:443":  {true, true},
		"10.1.2.3:443":       {false, true},
		"192.168.1.10:443":   {false, true},
		"100.64.0.1:443":     {false, true},
		"127.0.0.1:443":      {false, false},
		"169.254.169.254:80": {false, false},
		"[::1]:443":          {false, false},
		"[fd00:ec2::254]:80": {false, false},
	}
	for address, want := range cases {
		for allow, pass := range map[bool]bool{false: want.strict, true: want.allowed} {
			err := consoleTarget(allow)("tcp", address, nil)
			if (err == nil) != pass || err != nil && !errors.Is(err, ErrLocalTarget) {
				t.Errorf("%s with allow %v: %v", address, allow, err)
			}
		}
	}
}

// A console connection shares no transport, and so no pooled connection, with
// the others.
func TestTransportCache_ConsoleConnectionsAreApart(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(server.Close)
	cache := NewTransportCache(&http.Transport{})
	ca := testCACertPEM(t)

	get := func(conn *credentials.Connection) error {
		rt, err := cache.For(conn)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := rt.RoundTrip(req)
		if err == nil {
			_ = resp.Body.Close()
		}
		return err
	}
	for _, caCert := range []string{"", ca} {
		declared := &credentials.Connection{ID: "acme|a", CACert: caCert}
		console := &credentials.Connection{ID: "acme|a", CACert: caCert, Origin: declarative.OriginConsole}
		if err := get(declared); err != nil {
			t.Fatalf("a declared connection: %v", err)
		}
		if err := get(console); !errors.Is(err, ErrLocalTarget) {
			t.Errorf("a console connection to loopback after a declared one: %v", err)
		}
	}
}
