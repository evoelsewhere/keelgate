package agents

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/dockerruntime"
)

// hostWith is a host of 12 GiB with a budget of 10 GiB, of which held is taken.
func hostWith(at time.Time, held ...dockerruntime.Holding) ServerFigures {
	f := ServerFigures{CPUs: 8, Memory: 12 << 30, AgentMemory: 10 << 30, Holdings: held, ReadAt: at}
	for _, h := range held {
		if !h.Spare {
			f.Used += h.Bytes
		}
	}
	return f
}

func TestCapacityReport_NamesOnlyWhatTheCallerMayRead(t *testing.T) {
	at := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	const gib = int64(1) << 30
	bound, ready := dockerruntime.StateBound, dockerruntime.StateReady
	server := hostWith(at,
		dockerruntime.Holding{TenantID: "t1", AgentTypeID: "a", Kind: dockerruntime.KindAgent, State: bound, Bytes: gib},
		dockerruntime.Holding{TenantID: "t1", AgentTypeID: "a", Kind: dockerruntime.KindSandbox, State: ready, Bytes: 2 * gib},
		dockerruntime.Holding{TenantID: "t1", AgentTypeID: "a", Kind: dockerruntime.KindService, State: ready, Bytes: gib},
		dockerruntime.Holding{TenantID: "t1", AgentTypeID: "b", Kind: dockerruntime.KindAgent, State: dockerruntime.StateDraining, Bytes: gib},
		dockerruntime.Holding{TenantID: "t1", AgentTypeID: "secret", Kind: dockerruntime.KindAgent, State: bound, Bytes: gib},
		dockerruntime.Holding{TenantID: "t1", Kind: dockerruntime.KindPool, State: ready, Bytes: gib, Spare: true},
		dockerruntime.Holding{TenantID: "t2", AgentTypeID: "x", Kind: dockerruntime.KindSandbox, State: ready, Bytes: 3 * gib},
		dockerruntime.Holding{TenantID: "t2", Kind: dockerruntime.KindPool, State: ready, Bytes: gib, Spare: true},
	)
	a, b := RunAgentRef{ID: "a", Slug: "builder", Name: "Builder"}, RunAgentRef{ID: "b", Slug: "reviewer", Name: "Reviewer"}
	got := capacityReport(server, "t1", map[string]RunAgentRef{"a": a, "b": b, "idle": {ID: "idle"}})
	want := CapacityReport{
		Known: true, ReadAt: &at, CPUs: 8, BudgetBytes: 10 * gib, ReservedBytes: 9 * gib, FreeBytes: gib,
		AgentBytes: 2 * gib, SandboxBytes: 3 * gib, OtherBytes: 4 * gib,
		Agents: []AgentHolding{{a, 4 * gib}, {b, gib}}, AgentsTotal: 2,
		Containers: ContainerCounts{Working: 3, Draining: 1, Spare: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("report = %+v\nwant     %+v", got, want)
	}
	body, err := json.Marshal(got)
	if err != nil || strings.Contains(string(body), "secret") || strings.Contains(string(body), "t2") {
		t.Errorf("the report names work the caller may not read: %s, %v", body, err)
	}
}

// Before the engine was read there are no figures, and a zero would say that the host is full or empty.
func TestCapacityReport_SaysWhenNothingWasRead(t *testing.T) {
	for name, server := range map[string]ServerFigures{
		"no engine figures":   {AgentMemory: 1, ReadAt: time.Now()},
		"no containers read":  {CPUs: 8, Memory: 1, AgentMemory: 1},
		"nothing read at all": {},
	} {
		if got := capacityReport(server, "t1", nil); got.Known || got.ReadAt != nil || got.Agents == nil {
			t.Errorf("%s: %+v, want an unknown capacity", name, got)
		}
	}
}

func TestHandleCapacity_ScopesToTheTenantAndTheReadableAgents(t *testing.T) {
	c, repo, _, _ := newTestControllerWithEval(t, pathAllowEvaluator{})
	seedAgentType(t, repo, AgentType{ID: "at-auto", TenantID: "t1", Slug: "helper", Name: "Helper"})
	c.runs.cfg.Server = func() ServerFigures {
		return hostWith(time.Now(), dockerruntime.Holding{TenantID: "t1", AgentTypeID: "at-auto", Kind: dockerruntime.KindAgent, State: dockerruntime.StateBound, Bytes: 7})
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/runtime-capacity", nil)
	req = req.WithContext(withRunCallerCtx(context.Background(), "t1", "alice"))
	w := httptest.NewRecorder()
	c.handleCapacity(w, req)
	var got CapacityReport
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
		t.Fatalf("%d %s, %v", w.Code, w.Body.String(), err)
	}
	if got.OtherBytes != 7 || got.AgentBytes != 0 || len(got.Agents) != 0 {
		t.Errorf("a caller who may read no agent got %+v, want its memory as other work", got)
	}
}
