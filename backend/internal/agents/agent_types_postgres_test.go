package agents

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
)

// TestPostgres_AgentTypeRoundTrip creates, reads and updates an agent type against
// the migrated schema, where tool_scopes no longer exists. The column lists are
// positional, so one that still names the dropped column fails here.
func TestPostgres_AgentTypeRoundTrip(t *testing.T) {
	r, tenant := testEnvironmentRepo(t)
	ctx := context.Background()

	var exists bool
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name='agent_types' AND column_name='tool_scopes')`).Scan(&exists); err != nil {
		t.Fatalf("inspect schema: %v", err)
	}
	if exists {
		t.Fatal("agent_types.tool_scopes still exists; apply the keelgate-agents migrations")
	}

	at := AgentType{
		ID:                uuid.NewString(),
		TenantID:          tenant,
		Name:              "Round Trip",
		Slug:              "round-trip-" + uuid.NewString()[:8],
		SystemPrompt:      "be brief",
		Framework:         AgentFrameworkClaudeCode,
		GrantScopes:       []string{"inference:invoke"},
		Connectors:        []Connector{},
		MCPTools:          []string{"mcp:keelgate:agents.list:use"},
		MaxConcurrentRuns: 2,
		State:             AgentTypeStateActive,
		ModelID:           new("bedrock/claude-sonnet-4-5"),
		CreatedBy:         "alice",
	}
	if err := r.CreateAgentType(ctx, at); err != nil {
		t.Fatalf("CreateAgentType: %v", err)
	}

	got, err := r.GetAgentType(ctx, at.ID)
	if err != nil {
		t.Fatalf("GetAgentType: %v", err)
	}
	if got.Slug != at.Slug || got.CreatedBy != "alice" || got.SystemPrompt != at.SystemPrompt || !slices.Equal(got.GrantScopes, at.GrantScopes) || !slices.Equal(got.MCPTools, at.MCPTools) {
		t.Errorf("read back %+v, want the created fields of %+v", got, at)
	}

	got.SystemPrompt = "be thorough"
	got.MaxConcurrentRuns = 3
	if err := r.UpdateAgentType(ctx, *got); err != nil {
		t.Fatalf("UpdateAgentType: %v", err)
	}
	updated, err := r.GetAgentTypeBySlug(ctx, tenant, at.Slug)
	if err != nil {
		t.Fatalf("GetAgentTypeBySlug: %v", err)
	}
	if updated.SystemPrompt != "be thorough" || updated.MaxConcurrentRuns != 3 || updated.CreatedBy != "alice" {
		t.Errorf("after update got prompt %q, max runs %d and creator %q, want %q, 3 and alice", updated.SystemPrompt, updated.MaxConcurrentRuns, updated.CreatedBy, "be thorough")
	}

	// An unset repository_content takes the tenant's default, which is on without a row.
	effective := func(want bool) {
		t.Helper()
		read, err := r.GetAgentType(ctx, at.ID)
		if err != nil || read.RepositoryContentEffective == nil || *read.RepositoryContentEffective != want {
			t.Errorf("effective = %v, %v, want %t", read, err, want)
		}
	}
	effective(true)
	if _, err := r.PutAgentDefaults(ctx, tenant, AgentDefaultsChange{RepositoryContent: new(false), UpdatedBy: "alice", UpdatedAt: updated.UpdatedAt}); err != nil {
		t.Fatalf("PutAgentDefaults: %v", err)
	}
	if d, err := r.GetAgentDefaults(ctx, tenant); err != nil || d.RepositoryContent || d.StageLabelPrefix != "" || d.UpdatedBy != "alice" {
		t.Errorf("defaults = %+v, %v", d, err)
	}
	effective(false)
	var recorded int
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM event_outbox WHERE tenant_id = $1 AND type = $2`, tenant, events.AgentDefaultsUpdated).
		Scan(&recorded); err != nil || recorded != 1 {
		t.Errorf("default events = %d, %v", recorded, err)
	}
	updated.RepositoryContent = new(true)
	if err := r.UpdateAgentType(ctx, *updated); err != nil {
		t.Fatalf("UpdateAgentType: %v", err)
	}
	effective(true)
}

func TestPostgres_ListActiveAgentTypes(t *testing.T) {
	r, tenant := testRunRepo(t)
	active := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	pending := seedRunAgentType(t, r, tenant, IdentityModeAutonomous)
	if err := r.SetAgentTypeState(context.Background(), pending.ID, AgentTypeStateActive, AgentTypeStateProvisioning); err != nil {
		t.Fatal(err)
	}
	got, err := r.ListActiveAgentTypes(context.Background())
	if err != nil {
		t.Fatalf("ListActiveAgentTypes: %v", err)
	}
	var ids []string
	for _, at := range got {
		if at.TenantID == tenant {
			ids = append(ids, at.ID)
		}
	}
	if len(ids) != 1 || ids[0] != active.ID {
		t.Errorf("active agent types = %v, want only %s", ids, active.ID)
	}
}

// The run cap defaults to 20 in the schema, and creates and updates write it.
func TestPostgres_MaxConcurrentRuns(t *testing.T) {
	r, tenant := testEnvironmentRepo(t)
	ctx := context.Background()
	stored := func(id string) int {
		t.Helper()
		at, err := r.GetAgentType(ctx, id)
		if err != nil {
			t.Fatalf("GetAgentType: %v", err)
		}
		return at.MaxConcurrentRuns
	}
	bare := uuid.NewString()
	if _, err := r.pool.Exec(ctx, `INSERT INTO agent_types (id, tenant_id, name, slug) VALUES ($1, $2, 'Bare', $3)`,
		bare, tenant, "bare-"+bare[:8]); err != nil {
		t.Fatalf("insert row: %v", err)
	}
	if got := stored(bare); got != 20 {
		t.Errorf("default max_concurrent_runs = %d, want 20", got)
	}
	at := AgentType{ID: uuid.NewString(), TenantID: tenant, Name: "Cap", Slug: "cap-" + uuid.NewString()[:8],
		Framework: AgentFrameworkClaudeCode, GrantScopes: []string{}, Connectors: []Connector{}, MCPTools: []string{},
		MaxConcurrentRuns: 4, State: AgentTypeStateActive}
	if err := r.CreateAgentType(ctx, at); err != nil {
		t.Fatalf("CreateAgentType: %v", err)
	}
	if got := stored(at.ID); got != 4 {
		t.Errorf("after create max_concurrent_runs = %d, want 4", got)
	}
	at.MaxConcurrentRuns = 6
	if err := r.UpdateAgentType(ctx, at); err != nil {
		t.Fatalf("UpdateAgentType: %v", err)
	}
	if got := stored(at.ID); got != 6 {
		t.Errorf("after update max_concurrent_runs = %d, want 6", got)
	}
}

// The budget of a creation is read back until the agent is active, whose budget is its grant's.
func TestPostgres_CreationBudget(t *testing.T) {
	r, tenant := testEnvironmentRepo(t)
	ctx := context.Background()
	for name, budget := range map[string]*AgentBudget{"with": {LimitUSD: 5, ResetCadence: "weekly", PerRunLimitUSD: 1.5}, "without": nil} {
		t.Run(name, func(t *testing.T) {
			at := AgentType{
				ID: uuid.NewString(), TenantID: tenant, Name: "Budgeted", Slug: "budgeted-" + uuid.NewString()[:8], Framework: AgentFrameworkClaudeCode,
				GrantScopes: []string{}, MCPTools: []string{}, State: AgentTypeStateProvisioning, Budget: budget,
			}
			if err := r.CreateAgentType(ctx, at); err != nil {
				t.Fatal(err)
			}
			got, err := r.GetAgentType(ctx, at.ID)
			if err != nil {
				t.Fatal(err)
			}
			if (got.CreationBudget == nil) != (budget == nil) || budget != nil && *got.CreationBudget != *budget {
				t.Errorf("creation budget = %+v, want %+v", got.CreationBudget, budget)
			}
			if err = r.SetAgentTypeState(ctx, at.ID, AgentTypeStateProvisioning, AgentTypeStateActive); err != nil {
				t.Fatal(err)
			}
			if got, err = r.GetAgentType(ctx, at.ID); err != nil || got.CreationBudget != nil {
				t.Errorf("active agent: creation budget = %+v (%v), want none", got.CreationBudget, err)
			}
		})
	}
}
