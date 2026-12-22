package agents

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/dockerruntime"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

type fakeInstanceLookup struct {
	recs map[string]dockerruntime.Record // by tenant + "|" + addr
	err  error
}

func (f fakeInstanceLookup) LookupInstance(_ context.Context, tenantID string, addr netip.Addr) (dockerruntime.Record, error) {
	if f.err != nil {
		return dockerruntime.Record{}, f.err
	}
	rec, ok := f.recs[tenantID+"|"+addr.String()]
	if !ok {
		return dockerruntime.Record{}, dockerruntime.ErrNoRecord
	}
	return rec, nil
}

func lookupRequest(t *testing.T, c *RuntimeInstancesController, query string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/internal/runtime/instances?"+query, nil)
	w := httptest.NewRecorder()
	c.handleLookup(w, req)
	return w
}

func TestRuntimeInstancesEndpointShape(t *testing.T) {
	rec := dockerruntime.Record{ID: "c1", TenantID: "acme", Kind: dockerruntime.KindSandbox, AgentTypeID: "at-1", RunID: "run-1",
		Addr: netip.MustParseAddr("172.30.0.12"), State: dockerruntime.StateReady, Generation: 3}
	c := NewRuntimeInstancesController(fakeInstanceLookup{recs: map[string]dockerruntime.Record{"acme|172.30.0.12": rec}}, nil, logging.NewLoggerWithOutput(io.Discard))

	w := lookupRequest(t, c, "tenant=acme&addr=172.30.0.12")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body)
	}
	var got map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"id": "c1", "tenant_id": "acme", "kind": "sandbox", "agent_type_id": "at-1", "run_id": "run-1",
		"addr": "172.30.0.12", "state": "ready", "generation": float64(3)}
	if len(got) != len(want) {
		t.Errorf("body has %d fields, want exactly %d: %v", len(got), len(want), got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
}

func TestRuntimeInstancesEndpointRefusals(t *testing.T) {
	c := NewRuntimeInstancesController(fakeInstanceLookup{}, nil, logging.NewLoggerWithOutput(io.Discard))
	for query, want := range map[string]int{
		"":                            http.StatusBadRequest,
		"tenant=acme":                 http.StatusBadRequest,
		"addr=172.30.0.12":            http.StatusBadRequest,
		"tenant=acme&addr=not-an-ip":  http.StatusBadRequest,
		"tenant=acme&addr=172.30.0.9": http.StatusNotFound,
	} {
		if w := lookupRequest(t, c, query); w.Code != want {
			t.Errorf("query %q: status = %d, want %d", query, w.Code, want)
		}
	}
	// An IPv4-mapped IPv6 source address names the same instance.
	rec := dockerruntime.Record{ID: "c1", TenantID: "acme", Addr: netip.MustParseAddr("172.30.0.12"), Kind: dockerruntime.KindPool, State: dockerruntime.StateReady}
	c = NewRuntimeInstancesController(fakeInstanceLookup{recs: map[string]dockerruntime.Record{"acme|172.30.0.12": rec}}, nil, logging.NewLoggerWithOutput(io.Discard))
	if w := lookupRequest(t, c, "tenant=acme&addr=::ffff:172.30.0.12"); w.Code != http.StatusOK {
		t.Errorf("mapped address: status = %d, want 200", w.Code)
	}
}
