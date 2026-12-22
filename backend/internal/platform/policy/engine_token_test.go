package policy

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

func TestEngineBundleDownloadPresentsTheComponentToken(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	e := NewEvaluatorWithToken(srv.URL, time.Minute, func(context.Context) (string, error) { return "sys-token", nil }, logging.NewLoggerWithOutput(io.Discard)).(*engine)
	if _, err := e.loadBundle(context.Background(), "acme"); err != nil {
		t.Fatalf("loadBundle: %v", err)
	}
	if got != "Bearer sys-token" {
		t.Errorf("Authorization = %q, want the component token", got)
	}
}

func TestEngineBundleDownloadWithoutATokenSourceSendsNone(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	e := NewEvaluator(srv.URL, time.Minute, logging.NewLoggerWithOutput(io.Discard)).(*engine)
	if _, err := e.loadBundle(context.Background(), "acme"); err != nil {
		t.Fatalf("loadBundle: %v", err)
	}
	if got != "" {
		t.Errorf("Authorization = %q, want none", got)
	}
}

func TestEngineBundleDownloadFailsWhenTheTokenCannotBeObtained(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("the policy service was called without a token")
	}))
	defer srv.Close()

	e := NewEvaluatorWithToken(srv.URL, time.Minute, func(context.Context) (string, error) { return "", errors.New("identity down") }, logging.NewLoggerWithOutput(io.Discard)).(*engine)
	if _, err := e.loadBundle(context.Background(), "acme"); err == nil {
		t.Fatal("expected an error")
	}
}
