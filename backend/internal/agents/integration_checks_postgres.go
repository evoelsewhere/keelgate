package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// integration_checks holds one row for each GitHub integration that is checked.

func (r *PostgresRepository) spreadChecks(ctx context.Context, interval time.Duration) error {
	if _, err := r.pool.Exec(ctx, `
		UPDATE integration_checks SET due_at = now() + random() * $1::interval WHERE due_at < now() - $1::interval`, interval); err != nil {
		return fmt.Errorf("spread integration checks: %w", err)
	}
	return nil
}

// trackChecks also forgets a check that nobody claimed for a day: its integration is gone.
func (r *PostgresRepository) trackChecks(ctx context.Context, targets []checkTarget, interval time.Duration) error {
	tenants, uids := targetColumns(targets)
	if _, err := r.pool.Exec(ctx, `
		INSERT INTO integration_checks (tenant_id, uid, due_at)
		SELECT t, u, now() + random() * $3::interval FROM unnest($1::text[], $2::text[]) AS n(t, u)
		ON CONFLICT DO NOTHING`, tenants, uids, interval); err != nil {
		return fmt.Errorf("track integration checks: %w", err)
	}
	if _, err := r.pool.Exec(ctx, `DELETE FROM integration_checks WHERE due_at < now() - interval '1 day'`); err != nil {
		return fmt.Errorf("forget integration checks: %w", err)
	}
	return nil
}

func targetColumns(targets []checkTarget) (tenants, uids []string) {
	for _, t := range targets {
		tenants, uids = append(tenants, t.TenantID), append(uids, t.UID)
	}
	return tenants, uids
}

// claimCheck moves the check to the next interval before it is made. So no other process makes it meanwhile, and one
// that a stop cut short is made then.
func (r *PostgresRepository) claimCheck(ctx context.Context, targets []checkTarget, interval time.Duration) (*claimedCheck, error) {
	tenants, uids := targetColumns(targets)
	var c claimedCheck
	var findings []byte
	err := r.pool.QueryRow(ctx, `
		UPDATE integration_checks c SET due_at = now() + $3::interval
		FROM (SELECT tenant_id, uid FROM integration_checks
		      WHERE due_at <= now() AND (tenant_id, uid) IN (SELECT t, u FROM unnest($1::text[], $2::text[]) AS n(t, u))
		      ORDER BY due_at LIMIT 1 FOR UPDATE SKIP LOCKED) due
		WHERE c.tenant_id = due.tenant_id AND c.uid = due.uid
		RETURNING c.tenant_id, c.uid, c.due_at, c.rate_limits, c.findings`, tenants, uids, interval).
		Scan(&c.TenantID, &c.UID, &c.DueAt, &c.RateLimits, &findings)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("claim an integration check: %w", err)
	}
	if err := json.Unmarshal(findings, &c.Findings); err != nil {
		return nil, fmt.Errorf("decode the findings of an integration check: %w", err)
	}
	return &c, nil
}

func (r *PostgresRepository) recordCheck(ctx context.Context, c claimedCheck, o checkOutcome) error {
	findings, err := json.Marshal(o.Findings)
	if err != nil {
		return fmt.Errorf("encode the findings of an integration check: %w", err)
	}
	if _, err := r.pool.Exec(ctx, `
		UPDATE integration_checks SET answered = $4, answered_at = CASE WHEN $4 THEN now() ELSE answered_at END,
			rate_limits = $5, findings = $6, due_at = now() + $7::interval
		WHERE tenant_id = $1 AND uid = $2 AND due_at = $3`,
		c.TenantID, c.UID, c.DueAt, o.Answered, o.RateLimits, findings, o.Wait); err != nil {
		return fmt.Errorf("record an integration check: %w", err)
	}
	return nil
}

// ListIntegrationChecks returns the tenant's checks by the UID of their integration.
func (r *PostgresRepository) ListIntegrationChecks(ctx context.Context, tenantID string) (map[string]*integrationCheck, error) {
	rows, err := r.pool.Query(ctx, `SELECT uid, answered_at, answered, findings FROM integration_checks WHERE tenant_id = $1`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("list integration checks: %w", err)
	}
	defer rows.Close()
	out := map[string]*integrationCheck{}
	for rows.Next() {
		var uid string
		var c integrationCheck
		var findings []byte
		if err := rows.Scan(&uid, &c.AnsweredAt, &c.Answered, &findings); err != nil {
			return nil, fmt.Errorf("scan integration check: %w", err)
		}
		if err := json.Unmarshal(findings, &c.Findings); err != nil {
			return nil, fmt.Errorf("decode the findings of an integration check: %w", err)
		}
		out[uid] = &c
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list integration checks: %w", err)
	}
	return out, nil
}

// checkAgainSoon drops what was found about a credential that was just replaced, and has the new one checked once the
// egress gateway has it. A check that is under way does not write its finding any more.
func checkAgainSoon(ctx context.Context, pool *storage.Pool, r consoleResource) error {
	if _, err := pool.Exec(ctx, `
		UPDATE integration_checks SET findings = '{}', rate_limits = 0, due_at = now() + interval '45 seconds'
		WHERE tenant_id = $1 AND uid = $2`, r.TenantID, declarative.ConsoleUID(r.ID)); err != nil {
		return fmt.Errorf("check the integration again: %w", err)
	}
	return nil
}
