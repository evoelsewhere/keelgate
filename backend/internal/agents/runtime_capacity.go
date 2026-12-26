package agents

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/dockerruntime"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
)

// What the host can give agents, and what holds it, as one caller may see it.

// capacityAgents is how many agents a capacity report names, those that hold the most first.
const capacityAgents = 10

// CapacityReport is what GET /api/v1/runtime-capacity answers. Its figures are the ones the runtime read last, at most
// once a minute, and the limits of containers, not what they use at the moment.
type CapacityReport struct {
	// Known is false until the engine was read. Every other field is empty then.
	Known  bool       `json:"known"`
	ReadAt *time.Time `json:"read_at,omitempty"`
	// CPUs is how many the host has. The runtime reserves no CPU, so there is no figure of what is free.
	CPUs int `json:"cpus"`
	// BudgetBytes is the memory agents may hold, ReservedBytes what they hold and FreeBytes the rest.
	BudgetBytes   int64 `json:"budget_bytes"`
	ReservedBytes int64 `json:"reserved_bytes"`
	FreeBytes     int64 `json:"free_bytes"`
	// AgentBytes and SandboxBytes are held by agents whose runs the caller may read: by their own containers, and by
	// their sandboxes with the services beside them. OtherBytes is held by any other work on the host.
	AgentBytes   int64 `json:"agent_bytes"`
	SandboxBytes int64 `json:"sandbox_bytes"`
	OtherBytes   int64 `json:"other_bytes"`
	// Agents are those that hold the most, at most capacityAgents of AgentsTotal.
	Agents      []AgentHolding `json:"agents"`
	AgentsTotal int            `json:"agents_total"`
	// Containers counts the containers of those agents, and the tenant's spare ones that no agent has yet.
	Containers ContainerCounts `json:"containers"`
}

// AgentHolding is the memory one agent holds with its containers, sandboxes and services.
type AgentHolding struct {
	Agent RunAgentRef `json:"agent"`
	Bytes int64       `json:"bytes"`
}

// ContainerCounts counts containers by what they do.
type ContainerCounts struct {
	// Working are ready, Starting are coming up and Draining finish their runs before they are removed.
	Working  int `json:"working"`
	Starting int `json:"starting"`
	Draining int `json:"draining"`
	// Spare are ready and hold no agent. Their memory counts as free.
	Spare int `json:"spare"`
}

// count adds a container in state.
func (c *ContainerCounts) count(state dockerruntime.State) {
	switch state {
	case dockerruntime.StateCreating:
		c.Starting++
	case dockerruntime.StateDraining:
		c.Draining++
	case dockerruntime.StateReady, dockerruntime.StateBound:
		c.Working++
	case dockerruntime.StateLost:
	}
}

// capacityReport is the capacity as a caller of tenant sees it who may read the runs of the agents in readable. Work of
// other tenants, and of agents outside readable, is one sum.
func capacityReport(server ServerFigures, tenant string, readable map[string]RunAgentRef) CapacityReport {
	out := CapacityReport{Agents: []AgentHolding{}}
	if !server.Known() || server.ReadAt.IsZero() {
		return out
	}
	out.Known, out.ReadAt, out.CPUs = true, &server.ReadAt, server.CPUs
	out.BudgetBytes, out.ReservedBytes = server.AgentMemory, server.Used
	out.FreeBytes = max(0, server.AgentMemory-server.Used)
	held := map[string]int64{}
	for _, h := range server.Holdings {
		if h.TenantID != tenant {
			continue
		}
		if h.Spare {
			out.Containers.Spare++
			continue
		}
		if _, ok := readable[h.AgentTypeID]; !ok {
			continue
		}
		held[h.AgentTypeID] += h.Bytes
		if h.Kind == dockerruntime.KindAgent {
			out.AgentBytes += h.Bytes
		} else {
			out.SandboxBytes += h.Bytes
		}
		out.Containers.count(h.State)
	}
	out.OtherBytes = max(0, out.ReservedBytes-out.AgentBytes-out.SandboxBytes)
	for id, bytes := range held {
		out.Agents = append(out.Agents, AgentHolding{Agent: readable[id], Bytes: bytes})
	}
	slices.SortFunc(out.Agents, func(a, b AgentHolding) int {
		return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), cmp.Compare(a.Agent.Name, b.Agent.Name), cmp.Compare(a.Agent.ID, b.Agent.ID))
	})
	out.AgentsTotal = len(out.Agents)
	out.Agents = out.Agents[:min(len(out.Agents), capacityAgents)]
	return out
}

// Capacity returns what the host can give agents and what holds it, from the figures the runtime read last.
func (s *RunService) Capacity(ctx context.Context) (CapacityReport, error) {
	tenantID := tenantFromContext(ctx)
	ctx, span := agentsTracer.Start(ctx, "agents.Capacity")
	defer span.End()
	scope, refs, err := s.readableAgents(ctx, tenantID)
	if err != nil {
		observability.RecordFailure(span, err, errSpanRunScope)
		return CapacityReport{}, err
	}
	readable := make(map[string]RunAgentRef, len(scope.AgentTypeIDs))
	for _, id := range scope.AgentTypeIDs {
		readable[id] = refs[id]
	}
	var server ServerFigures
	if s.cfg.Server != nil {
		server = s.cfg.Server()
	}
	return capacityReport(server, tenantID, readable), nil
}

// handleCapacity handles GET /api/v1/runtime-capacity.
func (c *Controller) handleCapacity(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	out, err := c.runs.Capacity(ctx)
	if err != nil {
		api.ErrorResponse(ctx, w, c.logger, api.InternalError(api.ErrCodeInternalError, "failed to read the capacity", nil), err)
		return
	}
	api.JSON(ctx, w, c.logger, http.StatusOK, out)
}
