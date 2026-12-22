package identity

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

func quietLogger() logging.Logger { return logging.NewLoggerWithOutput(io.Discard) }

func credentialFile(t *testing.T, secret string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "credential")
	if err := os.WriteFile(path, []byte(secret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestExchangeComponent_SendsTheCredentialFile(t *testing.T) {
	var gotPath string
	var gotBody componentExchangeRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = w.Write([]byte(`{"access_token":"sys-tok","expires_in":900}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, quietLogger()).WithComponentCredential("keelgate-agents", credentialFile(t, "s3cret"))
	tok, expiry, err := c.ExchangeComponent(context.Background())
	if err != nil {
		t.Fatalf("ExchangeComponent: %v", err)
	}
	if tok != "sys-tok" || time.Until(expiry) < 14*time.Minute {
		t.Errorf("token %q expiry %v", tok, expiry)
	}
	if gotPath != "/api/v1/identity/exchange/component" {
		t.Errorf("path = %q", gotPath)
	}
	if gotBody.Component != "keelgate-agents" || gotBody.Credential != "s3cret" {
		t.Errorf("body = %+v", gotBody)
	}
}

func TestExchangeComponent_NoCredentialConfigured(t *testing.T) {
	t.Setenv(EnvComponentName, "")
	t.Setenv(EnvComponentCredentialFile, "")
	c := NewClient("http://unused", quietLogger())
	if _, _, err := c.ExchangeComponent(context.Background()); !errors.Is(err, ErrNoComponentCredential) {
		t.Fatalf("err = %v, want ErrNoComponentCredential", err)
	}
}

func TestNewClient_ReadsTheComponentFromTheEnvironment(t *testing.T) {
	t.Setenv(EnvComponentName, "tool-gateway")
	t.Setenv(EnvComponentCredentialFile, "/run/secrets/x")
	c := NewClient("http://unused", quietLogger())
	if c.component != "tool-gateway" || c.credentialFile != "/run/secrets/x" {
		t.Errorf("component %q file %q", c.component, c.credentialFile)
	}
}

func TestExchangeInstance_CarriesTheInstanceHeaders(t *testing.T) {
	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		_, _ = w.Write([]byte(`{"access_token":"inst-tok","expires_in":600}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, quietLogger())
	tok, _, err := c.ExchangeInstance(context.Background(), "sys-tok", InstanceRef{ID: "c1", TenantID: "acme", Addr: "10.7.0.4"})
	if err != nil || tok != "inst-tok" {
		t.Fatalf("ExchangeInstance = %q, %v", tok, err)
	}
	if got.Get("Authorization") != "Bearer sys-tok" || got.Get(token.HeaderInstanceID) != "c1" ||
		got.Get(token.HeaderInstanceTenant) != "acme" || got.Get(token.HeaderInstanceAddr) != "10.7.0.4" {
		t.Errorf("headers = %v", got)
	}
}

func TestExchange_RefusalIsDistinguished(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"code":"forbidden","message":"no"}`))
	}))
	defer srv.Close()
	_, _, err := NewClient(srv.URL, quietLogger()).ExchangeInstance(context.Background(), "t", InstanceRef{ID: "c1"})
	if !errors.Is(err, ErrExchangeRefused) {
		t.Fatalf("err = %v, want ErrExchangeRefused", err)
	}
}

func TestSelfTokenSource_CachesUntilExpiry(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(`{"access_token":"sys-tok","expires_in":900}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, quietLogger()).WithComponentCredential("c", credentialFile(t, "x"))
	source := c.SelfTokenSource()
	for range 3 {
		if tok, err := source(context.Background()); err != nil || tok != "sys-tok" {
			t.Fatalf("source = %q, %v", tok, err)
		}
	}
	if calls.Load() != 1 {
		t.Errorf("exchange called %d times, want 1", calls.Load())
	}
}

func TestGetDelegationForRun_SendsTheInstanceAndNotFound(t *testing.T) {
	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"code":"delegation_not_found","message":"none"}`))
	}))
	defer srv.Close()

	_, err := NewClient(srv.URL, quietLogger()).GetDelegationForRun(context.Background(), "sys-tok", InstanceRef{ID: "c1", TenantID: "acme", Addr: "10.7.0.4"}, "run-1")
	if !errors.Is(err, ErrDelegationNotFound) {
		t.Fatalf("err = %v, want ErrDelegationNotFound", err)
	}
	if got.Get(token.HeaderInstanceID) != "c1" || got.Get("Authorization") != "Bearer sys-tok" {
		t.Errorf("headers = %v", got)
	}
}
