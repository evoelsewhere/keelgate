package agents

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
)

// Making an agent in a factory and moving it, with the refusals that only the database can give in time.
func TestPostgres_AgentInAFactory(t *testing.T) {
	r, tenant := testRunRepo(t)
	ctx := context.Background()
	store := NewRepositoryImportStore(r.pool)
	t.Cleanup(func() {
		for _, table := range []string{"factories", "repository_imports"} {
			_, _ = r.pool.Exec(ctx, `DELETE FROM `+table+` WHERE tenant_id = $1`, tenant)
		}
	})
	factory := func(of string) string {
		t.Helper()
		f := Factory{ID: uuid.NewString(), TenantID: of, Name: "F", CreatedAt: time.Now()}
		if err := store.InsertFactory(ctx, f, "u"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = r.pool.Exec(ctx, `DELETE FROM factories WHERE id = $1`, f.ID) })
		return f.ID
	}
	support, desk, theirs := factory(tenant), factory(tenant), factory("other-"+tenant)
	imp := RepositoryImport{ID: uuid.NewString(), TenantID: tenant, Name: "Desk", Connection: "github", Repository: "acme/desk", ceiling: []string{}, ApprovedAt: time.Now()}
	if err := store.InsertRepositoryImport(ctx, imp, time.Minute); err != nil {
		t.Fatal(err)
	}
	agent := func(slug, factoryID, uid string) (AgentType, error) {
		at := AgentType{ID: uuid.NewString(), TenantID: tenant, Name: slug, Slug: slug, State: AgentTypeStateActive, MaxConcurrentRuns: 1, GrantScopes: []string{}, Connectors: []Connector{}, MCPTools: []string{}, FactoryID: factoryID, ResourceUID: uid}
		if uid != "" {
			at.Source = declarative.SourceDeclared
		}
		return at, r.CreateAgentType(ctx, at)
	}
	helper, err := agent("helper", support, "")
	if err != nil {
		t.Fatal(err)
	}
	for what, id := range map[string]string{"none": uuid.NewString(), "another tenant's": theirs, "a repository's": imp.ID, "no id at all": "x"} {
		if _, err := agent("a-"+uuid.NewString()[:6], id, ""); !errors.Is(err, ErrUnknownFactory) {
			t.Errorf("an agent made in %s factory = %v", what, err)
		}
		moved := helper
		moved.FactoryID = id
		if err := r.UpdateAgentType(ctx, moved); !errors.Is(err, ErrUnknownFactory) {
			t.Errorf("an agent moved to %s factory = %v", what, err)
		}
	}
	in := func(id string) string {
		t.Helper()
		at, err := r.GetAgentType(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return at.FactoryID
	}
	if in(helper.ID) != support {
		t.Error("a refused move changed the factory")
	}
	for _, to := range []string{desk, "", support} {
		helper.FactoryID = to
		if err := r.UpdateAgentType(ctx, helper); err != nil || in(helper.ID) != to {
			t.Errorf("moved to %q = %q, %v", to, in(helper.ID), err)
		}
	}
	// The scopes of a factory carry its live agents, and nobody else's.
	scopes, err := store.FactoryScopes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	held := map[string][]string{}
	for _, f := range scopes {
		held[f.ID] = f.Slugs
	}
	if !slices.Equal(held[support], []string{"helper"}) || len(held[desk]) != 0 || len(held[theirs]) != 0 || held[imp.ID] == nil {
		t.Errorf("support %q, desk %q, theirs %q, import %v", held[support], held[desk], held[theirs], held[imp.ID])
	}
	var changed []string
	if err := r.pool.QueryRow(ctx, `SELECT ARRAY(SELECT jsonb_array_elements_text(envelope->'data'->'changed')) FROM event_outbox
		WHERE tenant_id = $1 AND type = 'agents.agent.updated.v1' LIMIT 1`, tenant).Scan(&changed); err != nil || !slices.Equal(changed, []string{"factory_id"}) {
		t.Errorf("the event of a move says %q changed, %v", changed, err)
	}
	// The factory of an edit that changes something else may be gone by now. The edit is not refused for it.
	if _, err := r.pool.Exec(ctx, `DELETE FROM factories WHERE id = $1`, support); err != nil {
		t.Fatal(err)
	}
	helper.Description = "Answers questions."
	if err := r.UpdateAgentType(ctx, helper); err != nil {
		t.Errorf("an edit of an agent whose factory is gone = %v", err)
	}
	// An imported agent stays in its import, and what its row says for later is left alone.
	builder, err := agent("builder", "", declarative.RepositoryUID(imp.ID, declarative.KindAgents, "builder"))
	if err != nil {
		t.Fatal(err)
	}
	builder.FactoryID, builder.Description = desk, "Builds."
	if err := r.UpdateAgentType(ctx, builder); err != nil || in(builder.ID) != imp.ID {
		t.Errorf("an imported agent went to %q, %v", in(builder.ID), err)
	}
	var stored *string
	if err := r.pool.QueryRow(ctx, `SELECT factory_id FROM agent_types WHERE id = $1`, builder.ID).Scan(&stored); err != nil || stored != nil {
		t.Errorf("the row of an imported agent names %v, %v", stored, err)
	}
}
