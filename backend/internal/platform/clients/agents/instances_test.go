package agents

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

func instanceClient(t *testing.T, status int, body string, seen *http.Request) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if seen != nil {
			*seen = *r.Clone(context.Background())
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return NewClient(srv.URL, logging.NewLoggerWithOutput(io.Discard)).
		WithTokenSource(func(context.Context) (string, error) { return "sys-token", nil })
}

func TestLookupInstance_Found(t *testing.T) {
	var seen http.Request
	c := instanceClient(t, http.StatusOK,
		`{"id":"c1","tenant_id":"acme","kind":"agent","agent_type_id":"at-1","run_id":"","addr":"10.7.0.4","state":"bound","generation":3}`, &seen)

	got, err := c.LookupInstance(context.Background(), "acme", netip.MustParseAddr("10.7.0.4"))
	if err != nil {
		t.Fatalf("LookupInstance: %v", err)
	}
	if got.ID != "c1" || got.Kind != InstanceKindAgent || got.AgentTypeID != "at-1" || got.Generation != 3 || got.State != InstanceStateBound {
		t.Errorf("instance = %+v", got)
	}
	if seen.URL.Path != "/internal/runtime/instances" || seen.URL.Query().Get("tenant") != "acme" || seen.URL.Query().Get("addr") != "10.7.0.4" {
		t.Errorf("request = %s", seen.URL.String())
	}
	if seen.Header.Get("Authorization") != "Bearer sys-token" {
		t.Errorf("authorization = %q", seen.Header.Get("Authorization"))
	}
}

func TestLookupInstance_NotFound(t *testing.T) {
	c := instanceClient(t, http.StatusNotFound, `{"code":"resource_not_found","message":"no instance"}`, nil)
	_, err := c.LookupInstance(context.Background(), "acme", netip.MustParseAddr("10.7.0.9"))
	if !errors.Is(err, ErrInstanceNotFound) {
		t.Fatalf("err = %v, want ErrInstanceNotFound", err)
	}
}

func TestLookupInstance_ServerErrorIsNotNotFound(t *testing.T) {
	c := instanceClient(t, http.StatusInternalServerError, `{"code":"internal_error","message":"boom"}`, nil)
	_, err := c.LookupInstance(context.Background(), "acme", netip.MustParseAddr("10.7.0.9"))
	if err == nil || errors.Is(err, ErrInstanceNotFound) {
		t.Fatalf("err = %v, want a failure that is not ErrInstanceNotFound", err)
	}
}

func TestLookupInstance_NoTokenSource(t *testing.T) {
	c := NewClient("http://unused", logging.NewLoggerWithOutput(io.Discard))
	_, err := c.LookupInstance(context.Background(), "acme", netip.MustParseAddr("10.7.0.9"))
	if !errors.Is(err, ErrNoTokenSource) {
		t.Fatalf("err = %v, want ErrNoTokenSource", err)
	}
}

func TestInstanceUsable(t *testing.T) {
	cases := []struct {
		kind, state string
		want        bool
	}{
		{InstanceKindAgent, InstanceStateBound, true},
		{InstanceKindSandbox, InstanceStateReady, true},
		{InstanceKindAgent, InstanceStateDraining, true},
		{InstanceKindPool, InstanceStateReady, false},
		{InstanceKindAgent, InstanceStateLost, false},
		{InstanceKindAgent, InstanceStateCreating, false},
		{"", InstanceStateBound, false},
	}
	for _, tc := range cases {
		if got := (Instance{Kind: tc.kind, State: tc.state}).Usable(); got != tc.want {
			t.Errorf("Usable(%s,%s) = %v, want %v", tc.kind, tc.state, got, tc.want)
		}
	}
}
