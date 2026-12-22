package policy

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

func bundleClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return NewClient(srv.URL, func(context.Context) (string, error) { return "sys-token", nil }, logging.NewLoggerWithOutput(io.Discard))
}

func TestFetchTenantBundle(t *testing.T) {
	var seen *http.Request
	c := bundleClient(t, func(w http.ResponseWriter, r *http.Request) {
		seen = r.Clone(context.Background())
		w.Header().Set("ETag", `"rev-1"`)
		_, _ = w.Write([]byte("bundle-bytes"))
	})
	b, err := c.FetchTenantBundle(context.Background(), "acme", `"rev-0"`)
	if err != nil || b == nil || string(b.Data) != "bundle-bytes" || b.ETag != `"rev-1"` {
		t.Fatalf("FetchTenantBundle = %+v, %v", b, err)
	}
	if seen.URL.Path != "/api/v1/policy/bundles/acme" || seen.Header.Get("Authorization") != "Bearer sys-token" || seen.Header.Get("If-None-Match") != `"rev-0"` {
		t.Errorf("request = %s %v", seen.URL.Path, seen.Header)
	}
}

func TestFetchTenantBundle_StatusMapping(t *testing.T) {
	notModified := bundleClient(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNotModified) })
	if b, err := notModified.FetchTenantBundle(context.Background(), "acme", `"rev-1"`); b != nil || err != nil {
		t.Errorf("304: %+v, %v; want nil, nil", b, err)
	}
	notFound := bundleClient(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNotFound) })
	if _, err := notFound.FetchTenantBundle(context.Background(), "acme", ""); !errors.Is(err, ErrBundleNotFound) {
		t.Errorf("404: err = %v, want ErrBundleNotFound", err)
	}
	for _, status := range []int{http.StatusForbidden, http.StatusServiceUnavailable} {
		c := bundleClient(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) })
		if _, err := c.FetchTenantBundle(context.Background(), "acme", ""); !errors.Is(err, ErrBundleUnexpectedStatus) {
			t.Errorf("%d: err = %v, want ErrBundleUnexpectedStatus", status, err)
		}
	}
}

func TestFetchTenantBundle_NoTokenNoCall(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("called without a token") }))
	defer srv.Close()
	c := NewClient(srv.URL, func(context.Context) (string, error) { return "", errors.New("identity down") }, logging.NewLoggerWithOutput(io.Discard))
	if _, err := c.FetchTenantBundle(context.Background(), "acme", ""); err == nil {
		t.Fatal("expected an error")
	}
}
