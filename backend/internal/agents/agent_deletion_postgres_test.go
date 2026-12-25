package agents

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// agentsProcess is a service with its own connections to the test database, as each keelgate-agents has. kill ends
// the connections, as the end of the process does.
func agentsProcess(t *testing.T, rt provisioner) (svc *AgentTypeService, repo *PostgresRepository, kill func()) {
	t.Helper()
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(os.Getenv("KEELGATE_TEST_DB_URL"))
	if err != nil {
		t.Fatal(err)
	}
	name := "test-" + uuid.NewString()
	cfg.ConnConfig.RuntimeParams["application_name"] = name
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	repo = NewPostgresRepository(storage.NewPool(pool))
	svc = newGrantService(newMockRepository(), rt)
	svc.repo, svc.runRepo = repo, repo
	svc.SetDeletionLocker(storage.NewSessionLocker(pool))
	return svc, repo, func() {
		// Transactions roll back and locks are gone once the server has ended the connections.
		if _, err := pool.Exec(ctx, `SELECT pg_terminate_backend(pid, 5000) FROM pg_stat_activity WHERE application_name = $1 AND pid <> pg_backend_pid()`, name); err != nil {
			t.Fatal(err)
		}
	}
}

// A keelgate-agents that ends in the middle of a deletion leaves it to the next one, which frees the slug.
func TestPostgres_InterruptedDeletionIsFinished(t *testing.T) {
	r, tenant := testEnvironmentRepo(t)
	ctx := context.Background()
	at := testAgentType(tenant)
	if err := r.CreateAgentType(ctx, at); err != nil {
		t.Fatal(err)
	}
	run := seedRunAt(t, r, tenant, at.ID, "alice", RunStateActive, time.Now().UTC(), nil)
	stopping, release := make(chan struct{}), make(chan struct{})
	end := sync.OnceFunc(func() { close(release) })
	defer end()
	first, _, kill := agentsProcess(t, &mockRuntime{onDeprovision: func() { close(stopping); <-release }})
	deleted := make(chan error, 1)
	go func() { deleted <- first.DeleteAgentType(withTenantCtx(ctx, tenant), at.ID) }()
	<-stopping

	// The first process still works on it: the pass of the second one leaves it.
	rt := &mockRuntime{}
	second, repo, _ := agentsProcess(t, rt)
	second.finishDeletion(ctx, at)
	if got, err := r.GetAgentType(ctx, at.ID); err != nil || got.State != AgentTypeStateDeleting || len(rt.deprovisionedAgentTypes) != 0 {
		t.Fatalf("agent = %+v, %v; want the running deletion left alone", got, err)
	}

	kill()
	listed, err := repo.ListDeletingAgentTypes(ctx)
	if err != nil || len(listed) == 0 {
		t.Fatalf("ListDeletingAgentTypes = %v, %v; want the agent", listed, err)
	}
	second.finishDeletion(ctx, at)
	if !isGone(r, at.ID)() {
		t.Fatal("the agent is still there")
	}
	end()
	if err := <-deleted; err == nil {
		t.Error("the deletion of the process that ended reports success")
	}
	if got, err := r.GetRun(ctx, run); err != nil || got.State != RunStateFailed {
		t.Errorf("run = %+v, %v; want it ended", got, err)
	}
	var code string
	if err := r.pool.QueryRow(ctx, `SELECT payload->>'code' FROM run_events WHERE run_id = $1 AND event_type = 'run_error'`, run).Scan(&code); err != nil || code != events.RunErrorAgentDeleted {
		t.Errorf("the run's error = %q, %v; want agent_deleted", code, err)
	}
	again := testAgentType(tenant)
	again.Slug = at.Slug
	if err := r.CreateAgentType(ctx, again); err != nil {
		t.Errorf("an agent with the slug: %v, want the slug free", err)
	}
}
