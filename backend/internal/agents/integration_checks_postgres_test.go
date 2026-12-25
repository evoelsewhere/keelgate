package agents

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/connections"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
)

// The schedule of the checks on the real table: when each is due, who makes it, and what is written.
func TestPostgres_IntegrationChecks(t *testing.T) {
	store, r, tenant := testConsoleStore(t)
	ctx := context.Background()
	t.Cleanup(func() { _, _ = r.pool.Exec(ctx, `DELETE FROM integration_checks WHERE tenant_id = $1`, tenant) })
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := r.pool.Exec(ctx, sql, append([]any{tenant}, args...)...); err != nil {
			t.Fatal(err)
		}
	}
	var targets []checkTarget
	for range 20 {
		targets = append(targets, checkTarget{TenantID: tenant, UID: uuid.NewString(), Connection: "github"})
	}
	claim := func() *claimedCheck {
		t.Helper()
		c, err := r.claimCheck(ctx, targets, checkInterval)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}

	// New connections are spread over the interval, so a start makes no burst.
	for range 2 {
		if err := r.trackChecks(ctx, targets, checkInterval); err != nil {
			t.Fatal(err)
		}
	}
	var rows, soon, late int
	if err := r.pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE due_at < now() + interval '1 minute'),
		count(*) FILTER (WHERE due_at > now() + interval '5 minutes') FROM integration_checks WHERE tenant_id = $1`, tenant).Scan(&rows, &soon, &late); err != nil {
		t.Fatal(err)
	}
	if rows != 20 || soon > 14 || late != 0 {
		t.Errorf("%d rows, %d due within a minute, %d after the interval", rows, soon, late)
	}
	// Neither does one after a long stop.
	exec(`UPDATE integration_checks SET due_at = now() - interval '3 hours' WHERE tenant_id = $1`)
	if err := r.spreadChecks(ctx, checkInterval); err != nil {
		t.Fatal(err)
	}
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM integration_checks WHERE tenant_id = $1 AND due_at < now()`, tenant).Scan(&soon); err != nil || soon != 0 {
		t.Errorf("%d checks due at once after a stop, %v", soon, err)
	}

	// Many processes at once make each check once.
	exec(`UPDATE integration_checks SET due_at = now() - interval '1 second' WHERE tenant_id = $1`)
	var mu sync.Mutex
	var wg sync.WaitGroup
	made := map[string]int{}
	for range 8 {
		wg.Go(func() {
			for {
				c, err := r.claimCheck(ctx, targets, checkInterval)
				if err != nil {
					t.Error(err)
				}
				if c == nil {
					return
				}
				mu.Lock()
				made[c.UID]++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	for _, target := range targets {
		if made[target.UID] != 1 {
			t.Errorf("a connection was checked %d times", made[target.UID])
		}
	}
	// A process that died in a check leaves it for the next interval.
	if c := claim(); c != nil {
		t.Errorf("claimed again: %+v", c)
	}

	// What a check found is stored and comes back with the next claim.
	targets = targets[:1]
	exec(`UPDATE integration_checks SET due_at = now() WHERE tenant_id = $1 AND uid = $2`, targets[0].UID)
	first := claim()
	ends := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	found := checkFindings{connections.CheckCommentToken: {Failures: 1, Fault: connections.CheckFault{Code: connections.FaultTokenExpiring, ExpiresAt: &ends}}}
	if err := r.recordCheck(ctx, *first, checkOutcome{Answered: true, Findings: found, RateLimits: 2, Wait: 0}); err != nil {
		t.Fatal(err)
	}
	second := claim()
	if got := second.Findings[connections.CheckCommentToken]; got.Failures != 1 || !got.Fault.ExpiresAt.Equal(ends) || second.RateLimits != 2 {
		t.Errorf("claimed %+v", second)
	}
	// The first claim is over: its process wakes up late and writes nothing.
	if err := r.recordCheck(ctx, *first, checkOutcome{Findings: checkFindings{}}); err != nil {
		t.Fatal(err)
	}
	if err := r.recordCheck(ctx, *second, checkOutcome{Answered: false, Findings: second.Findings, Wait: time.Hour}); err != nil {
		t.Fatal(err)
	}
	checks, err := r.ListIntegrationChecks(ctx, tenant)
	if err != nil {
		t.Fatal(err)
	}
	if c := checks[targets[0].UID]; len(c.Findings) != 1 || c.AnsweredAt == nil || *c.Answered {
		t.Errorf("stored %+v, want the finding, the earlier answer and no answer last", c)
	}
	if others, err := r.ListIntegrationChecks(ctx, "other-"+tenant); err != nil || len(others) != 0 {
		t.Errorf("another tenant reads %d checks, %v", len(others), err)
	}

	// A check whose integration is gone is forgotten after a day.
	exec(`UPDATE integration_checks SET due_at = now() - interval '25 hours' WHERE tenant_id = $1 AND uid <> $2`, targets[0].UID)
	if err := r.trackChecks(ctx, targets, checkInterval); err != nil {
		t.Fatal(err)
	}
	if checks, err = r.ListIntegrationChecks(ctx, tenant); err != nil || len(checks) != 1 {
		t.Errorf("%d checks left, %v; want 1", len(checks), err)
	}

	// A replaced credential drops the finding, and the check that was under way writes nothing about the old one.
	made1, err := store.CreateResource(ctx, tenant, v1.KindIntegration, func(context.Context) (consoleResource, error) {
		return consoleResource{ID: uuid.NewString(), TenantID: tenant, Kind: v1.KindIntegration, Name: "github", Spec: json.RawMessage(`{}`), CreatedBy: "bob"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	targets = []checkTarget{{TenantID: tenant, UID: declarative.ConsoleUID(made1.ID), Connection: "github"}}
	if err := r.trackChecks(ctx, targets, 0); err != nil {
		t.Fatal(err)
	}
	old := claim()
	refused := checkFindings{connections.CheckApp: {Failures: 3, Fault: connections.CheckFault{Code: connections.FaultKeyRefused}}}
	if err := r.recordCheck(ctx, *old, checkOutcome{Answered: true, Findings: refused}); err != nil {
		t.Fatal(err)
	}
	old = claim()
	if _, err := store.UpdateResource(ctx, tenant, v1.KindIntegration, "github", 1, func(_ context.Context, before consoleResource) (consoleResource, []string, error) {
		return before, []string{changedCredential}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.recordCheck(ctx, *old, checkOutcome{Answered: true, Findings: refused}); err != nil {
		t.Fatal(err)
	}
	if checks, err = r.ListIntegrationChecks(ctx, tenant); err != nil || len(checks[targets[0].UID].Findings) != 0 {
		t.Errorf("after a new key: %+v, %v", checks[targets[0].UID], err)
	}
	var wait float64
	if err := r.pool.QueryRow(ctx, `SELECT extract(epoch FROM due_at - now()) FROM integration_checks WHERE tenant_id = $1 AND uid = $2`, tenant, targets[0].UID).Scan(&wait); err != nil || wait <= 0 || wait > 60 {
		t.Errorf("the new key is checked in %v seconds, %v", wait, err)
	}
}
