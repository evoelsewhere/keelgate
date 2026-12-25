package ticketlimit

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

func TestSpinePayloads_MatchSchema(t *testing.T) {
	if err := events.ValidatePayload(events.TicketLimitUpdated, entity(&Limit{LimitUSD: 5, Source: "api"})); err != nil {
		t.Error(err)
	}
}

// errDiscard rolls back a test transaction so no row reaches a running relay.
var errDiscard = errors.New("discard test rows")

// A limit through its life: set, changed, taken over by a file and removed, with one event for each change.
func TestPostgres_TicketLimits(t *testing.T) {
	dsn := os.Getenv("KEELGATE_TEST_DB_URL")
	if dsn == "" {
		t.Skip("set KEELGATE_TEST_DB_URL to run ticket limit Postgres integration tests")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	repo, tenant := NewRepository(storage.NewPool(pool)), "test-"+uuid.NewString()
	err = storage.WithTransaction(context.Background(), repo.pool, func(ctx context.Context, _ pgx.Tx) error {
		set := func(usd float64, source string) error {
			got, err := repo.Set(ctx, tenant, usd, source)
			if err == nil && (got.LimitUSD != usd || got.Source != source) {
				t.Errorf("Set(%v, %s) = %+v", usd, source, got)
			}
			return err
		}
		if _, err := repo.Get(ctx, tenant); !errors.Is(err, ErrNotFound) {
			t.Errorf("Get before: %v", err)
		}
		// The third one changes nothing and records nothing.
		for _, usd := range []float64{10, 12.5, 12.5} {
			if err := set(usd, declarative.SourceAPI); err != nil {
				t.Fatal(err)
			}
		}
		if err := set(20, declarative.SourceDeclared); err != nil {
			t.Fatal(err)
		}
		if err := set(30, declarative.SourceAPI); !errors.Is(err, declarative.ErrManagedByResource) {
			t.Errorf("an API write over a declared limit: %v", err)
		}
		if err := repo.Delete(ctx, tenant, declarative.SourceAPI); !errors.Is(err, ErrNotFound) {
			t.Errorf("an API delete of a declared limit: %v", err)
		}
		all, err := repo.ListDeclared(ctx)
		if err != nil || !slices.ContainsFunc(all, func(l *Limit) bool { return l.TenantID == tenant && l.LimitUSD == 20 }) {
			t.Errorf("ListDeclared = %d rows, %v", len(all), err)
		}
		if err := repo.Delete(ctx, tenant, declarative.SourceDeclared); err != nil {
			t.Fatal(err)
		}
		rows, err := repo.pool.Query(ctx, `SELECT type FROM event_outbox WHERE tenant_id = $1 ORDER BY position`, tenant)
		if err != nil {
			t.Fatal(err)
		}
		got, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		want := []string{string(events.TicketLimitCreated), string(events.TicketLimitUpdated), string(events.TicketLimitUpdated), string(events.TicketLimitDeleted)}
		if !slices.Equal(got, want) {
			t.Errorf("events = %v, want %v", got, want)
		}
		return errDiscard
	})
	if !errors.Is(err, errDiscard) {
		t.Fatal(err)
	}
}
