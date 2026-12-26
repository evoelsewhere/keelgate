package identity

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

func TestPostgres_EventRelayHealth(t *testing.T) {
	pool, _, _, _ := testSwitchRepos(t)
	ctx := context.Background()
	store := NewPostgresHealthStore(storage.NewPool(pool))
	if err := store.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	before, err := store.EventRelay(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tenant := "test-" + uuid.NewString()
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM event_outbox WHERE tenant_id=$1`, tenant)
		_, _ = pool.Exec(ctx, `DELETE FROM event_outbox_dead WHERE tenant_id=$1`, tenant)
	})
	for _, insert := range []string{
		`INSERT INTO event_outbox (id, tenant_id, type, envelope, created_at) VALUES ($1, $2, 'x', '{}', now() - interval '90 seconds')`,
		`INSERT INTO event_outbox_dead (id, position, tenant_id, type, envelope, created_at, reason) VALUES ($1, 1, $2, 'x', '{}', now(), 'malformed')`,
	} {
		if _, err := pool.Exec(ctx, insert, uuid.NewString(), tenant); err != nil {
			t.Fatal(err)
		}
	}
	got, err := store.EventRelay(ctx)
	if err != nil || got.Waiting != before.Waiting+1 || got.Dead != before.Dead+1 {
		t.Errorf("relay = %+v, %v; want one more of each than %+v", got, err, before)
	}
	if before.Waiting == 0 && got.OldestWaitingSeconds < 89 {
		t.Errorf("the oldest event waits for %d s, want about 90", got.OldestWaitingSeconds)
	}
}
