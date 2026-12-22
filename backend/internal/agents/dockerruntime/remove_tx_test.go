package dockerruntime

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// openTx is a transaction that only opens and closes.
type openTx struct{ pgx.Tx }

func (openTx) Commit(context.Context) error          { return nil }
func (openTx) Rollback(context.Context) error        { return nil }
func (openTx) Begin(context.Context) (pgx.Tx, error) { return openTx{}, nil }

// The scaler removes an instance while its transaction holds the agent's lock. The removal ends after that
// transaction, so its writes must not join it.
func TestRemoveOutlivesTheTransactionOfItsCaller(t *testing.T) {
	d, _, reg := newTestDriver(t, nil)
	host := boundHost(t, d)
	err := storage.WithTransaction(t.Context(), openTx{}, func(ctx context.Context, _ pgx.Tx) error {
		return d.Remove(ctx, host.ID, 0)
	})
	if err != nil {
		t.Fatal(err)
	}
	d.Wait()
	reg.mu.Lock()
	defer reg.mu.Unlock()
	if _, ok := reg.rows[host.ID]; ok || reg.deletedInTx {
		t.Errorf("row left %v, deleted in the closed transaction %v", ok, reg.deletedInTx)
	}
}
