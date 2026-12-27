package agents

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/repoimport"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
)

// The rules that live in SQL: which factory a row names, what a disconnect keeps, and what a delete lets go.
func TestPostgres_Factories(t *testing.T) {
	r, tenant := testRunRepo(t)
	ctx := context.Background()
	store := NewRepositoryImportStore(r.pool)
	t.Cleanup(func() {
		for _, table := range []string{"triggers", "factories", "repository_imports"} {
			_, _ = r.pool.Exec(ctx, `DELETE FROM `+table+` WHERE tenant_id = $1`, tenant)
		}
	})
	service := NewFactoryService(store, NewAuthz(allowAllEvaluator{}), lockedTenants{}, func() {})
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := r.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	imp := RepositoryImport{ID: uuid.NewString(), TenantID: tenant, Name: "Issue desk", Connection: "github", Repository: "acme/desk", ceiling: []string{}, ApprovedBy: ImportApprover{ID: "u"}, ApprovedAt: time.Now()}
	if err := store.InsertRepositoryImport(ctx, imp, time.Minute); err != nil {
		t.Fatal(err)
	}
	support, err := service.Create(ctx, tenant, "u", FactoryWrite{Name: "Support"})
	if err != nil {
		t.Fatal(err)
	}
	agent := func(slug, factory, uid, trialOf string) string {
		t.Helper()
		at := AgentType{ID: uuid.NewString(), TenantID: tenant, Name: slug, Slug: slug, State: AgentTypeStateActive, MaxConcurrentRuns: 1, GrantScopes: []string{}, Connectors: []Connector{}, MCPTools: []string{}, FactoryID: factory, TrialOf: trialOf}
		if uid != "" {
			at.Source, at.ResourceUID = declarative.SourceDeclared, uid
		}
		if err := r.CreateAgentType(ctx, at); err != nil {
			t.Fatal(err)
		}
		return at.ID
	}
	uid := func(kind, name string) string { return declarative.RepositoryUID(imp.ID, kind, name) }
	// An agent of an import belongs to it also when its row names another factory from before it was taken over.
	builder := agent("builder", support.ID, uid(declarative.KindAgents, "builder"), "")
	helper := agent("helper", support.ID, "", "")
	agent("free", "", "", "")
	agent("a-trial", "", "", helper)
	trigger := func(name, agentID, uid, factory string) string {
		t.Helper()
		id := uuid.NewString()
		target := "agent"
		if agentID == "" {
			target = "routed"
		}
		source := declarative.SourceAPI
		if uid != "" {
			source = declarative.SourceDeclared
		}
		exec(`INSERT INTO triggers (id, tenant_id, name, target_kind, agent_type_id, agent_slug, event_type, prompt_template, source, resource_uid, factory_id)
			VALUES ($1, $2, $3, $4, NULLIF($5, ''), NULLIF($5, ''), 'x', 'p', $6, NULLIF($7, ''), NULLIF($8, ''))`, id, tenant, name, target, agentID, source, uid, factory)
		return id
	}
	trigger("build", builder, uid(declarative.KindTriggers, "build"), "")
	both := trigger("both", "", "", "")
	for _, id := range []string{builder, helper} {
		exec(`INSERT INTO trigger_route_candidates (trigger_id, agent_type_id, agent_slug) VALUES ($1, $2, $2)`, both, id)
	}
	trigger("lone", "", "", support.ID)

	check := func(when string, want ...string) {
		t.Helper()
		list, err := service.List(ctx, tenant)
		if err != nil {
			t.Fatal(err)
		}
		if got := members(list); !slices.Equal(got, want) {
			t.Errorf("%s:\n got %q\nwant %q", when, got, want)
		}
	}
	check("before", "Issue desk: builder / both* build", "Support: helper / both* lone", "General: free / ")
	if at, err := r.GetAgentType(ctx, builder); err != nil || at.FactoryID != imp.ID {
		t.Errorf("the agent of an import names factory %q, %v", at.FactoryID, err)
	}

	// Disconnect, as the service does it: the factory stays, with its flow and its members.
	imp.Flow = &repoimport.Flow{Steps: []repoimport.FlowStep{{ID: "build", Title: "Build", Kind: repoimport.StepWork, Agents: []string{"builder"}}}}
	for range 2 {
		if err := errors.Join(store.KeepFactory(ctx, &imp), r.ReleaseRows(ctx, declarative.KindAgents, tenant, declarative.RepositoryUIDs(imp.ID))); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE triggers SET source = 'api', resource_uid = NULL WHERE tenant_id = $1`, tenant)
	check("while the import is still there", "Issue desk: builder / both* build", "Support: helper / both* lone", "General: free / ")
	if err := store.DeleteRepositoryImport(ctx, tenant, imp.ID); err != nil {
		t.Fatal(err)
	}
	check("disconnected", "Issue desk: builder / both* build", "Support: helper / both* lone", "General: free / ")
	kept, err := service.Get(ctx, tenant, imp.ID)
	if err != nil || kept.Import != nil || kept.Flow == nil || len(kept.Flow.Steps) != 1 {
		t.Errorf("the kept factory = %+v, %v", kept, err)
	}

	// A take-over that is given back leaves the agent where it was.
	row, err := r.GetAgentTypeBySlug(ctx, tenant, "helper")
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(r.TakeOverRow(ctx, declarative.KindAgents, tenant, heldAgent(*row), "repository:other:agents/helper"),
		r.ReleaseRows(ctx, declarative.KindAgents, tenant, "repository:other:agents/helper")); err != nil {
		t.Fatal(err)
	}
	check("given back", "Issue desk: builder / both* build", "Support: helper / both* lone", "General: free / ")

	if err := service.Delete(ctx, tenant, support.ID, false); !errors.Is(err, errFactoryHoldsAgents) {
		t.Errorf("delete of a factory with an agent = %v", err)
	}
	if err := service.Delete(ctx, "another-tenant", support.ID, true); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete by another tenant = %v", err)
	}
	for _, name := range []string{"Help desk", "Help desk"} {
		if _, err := service.Update(ctx, tenant, support.ID, FactoryChange{Name: &name}); err != nil {
			t.Fatal(err)
		}
	}
	if err := service.Delete(ctx, tenant, support.ID, true); err != nil {
		t.Fatal(err)
	}
	var said []string
	if err := r.pool.QueryRow(ctx, `SELECT ARRAY(SELECT split_part(type, '.', 3) || ' ' || (envelope->'data'->'entity'->>'name') FROM event_outbox
		WHERE tenant_id = $1 AND type LIKE 'agents.factory.%' AND envelope->>'subject' = $2 ORDER BY id)`, tenant, "factories/"+support.ID).Scan(&said); err != nil {
		t.Fatal(err)
	}
	// The second rename changed nothing.
	if want := []string{"created Support", "updated Help desk", "deleted Help desk"}; !slices.Equal(said, want) {
		t.Errorf("events = %q, want %q", said, want)
	}
	check("deleted", "Issue desk: builder / both* build", "General: free helper / both* lone")
	if err := store.DeleteFactory(ctx, tenant, support.ID, true); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete of a factory that is gone = %v", err)
	}
	// An older keelgate that runs again writes neither column.
	exec(`UPDATE agent_types SET factory_id = NULL WHERE tenant_id = $1`, tenant)
	check("without the column", "Issue desk:  / ", "General: builder free helper / both build lone")
}
