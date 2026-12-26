package agents

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

func (r *PostgresRepository) DreamSettings(ctx context.Context, tenantID string) (DreamSettings, error) {
	s := DreamSettings{LimitUSD: defaultDreamUSD, Hour: 18}
	err := r.pool.QueryRow(ctx, `SELECT enabled, model, hour, limit_usd::float8 FROM memory_dream_settings WHERE tenant_id = $1`, tenantID).
		Scan(&s.Enabled, &s.Model, &s.Hour, &s.LimitUSD)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return s, fmt.Errorf("read dream settings: %w", err)
	}
	return s, nil
}

func (r *PostgresRepository) SetDreamSettings(ctx context.Context, tenantID string, d DreamSettings, by string) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO memory_dream_settings (tenant_id, enabled, model, hour, limit_usd, updated_by) VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (tenant_id) DO UPDATE SET enabled = EXCLUDED.enabled, model = EXCLUDED.model, hour = EXCLUDED.hour,
		       limit_usd = EXCLUDED.limit_usd, updated_by = EXCLUDED.updated_by, updated_at = now()`, tenantID, d.Enabled, d.Model, d.Hour, d.LimitUSD, by)
	if err != nil {
		return fmt.Errorf("write dream settings: %w", err)
	}
	return nil
}

func (r *PostgresRepository) Dreams(ctx context.Context, tenantID string, limit int) ([]Dream, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, tenant_id, night::text, state, model, owners, proposals, dropped, cost_usd::float8, message, started_at, ended_at
		FROM   memory_dreams WHERE tenant_id = $1 ORDER BY night DESC LIMIT $2`, tenantID, limit)
	if err != nil {
		return nil, fmt.Errorf("query dreams: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Dream, error) {
		var d Dream
		err := row.Scan(&d.ID, &d.TenantID, &d.Night, &d.State, &d.Model, &d.Owners, &d.Proposals, &d.Dropped, &d.CostUSD, &d.Message, &d.StartedAt, &d.EndedAt)
		return d, err
	})
}

func (r *PostgresRepository) DueDreams(ctx context.Context, now time.Time) (map[string]DreamSettings, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT s.tenant_id, s.model, s.hour, s.limit_usd::float8 FROM memory_dream_settings s
		WHERE  s.enabled AND s.hour <= $1 AND s.hour > $1 - $2::int
		AND    NOT EXISTS (SELECT 1 FROM memory_dreams d WHERE d.tenant_id = s.tenant_id AND d.night = $3::date)`,
		now.Hour(), int(dreamWaits.Hours()), now.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("query dreams that are due: %w", err)
	}
	defer rows.Close()
	out := map[string]DreamSettings{}
	for rows.Next() {
		s := DreamSettings{Enabled: true}
		var tenantID string
		if err = rows.Scan(&tenantID, &s.Model, &s.Hour, &s.LimitUSD); err != nil {
			return nil, fmt.Errorf("read a dream that is due: %w", err)
		}
		out[tenantID] = s
	}
	return out, rows.Err()
}

func (r *PostgresRepository) BeginDream(ctx context.Context, d Dream) (bool, error) {
	tag, err := r.pool.Exec(ctx, `
		INSERT INTO memory_dreams (id, tenant_id, night, model) VALUES ($1, $2, $3::date, $4) ON CONFLICT (tenant_id, night) DO NOTHING`, d.ID, d.TenantID, d.Night, d.Model)
	if err != nil {
		return false, fmt.Errorf("begin a dream: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

func (r *PostgresRepository) EndDream(ctx context.Context, d Dream) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE memory_dreams SET state = $2, owners = $3, proposals = $4, dropped = $5, cost_usd = $6, message = $7, ended_at = now() WHERE id = $1`,
		d.ID, d.State, d.Owners, d.Proposals, d.Dropped, d.CostUSD, d.Message)
	if err != nil {
		return fmt.Errorf("end a dream: %w", err)
	}
	return nil
}

func (r *PostgresRepository) DreamOwners(ctx context.Context, tenantID, dreamID string, limit int) ([]MemoryOwner, error) {
	rows, err := r.pool.Query(ctx, `
		WITH last AS (SELECT COALESCE(MAX(started_at), '-infinity') AS at FROM memory_dreams WHERE tenant_id = $1 AND id <> $2 AND state = 'done'),
		news AS (
		    SELECT m.agent_type_id, m.repository, m.updated_at AS at FROM memories m, last
		    WHERE  m.tenant_id = $1 AND m.state = 'active' AND m.expires_at > now() AND m.updated_at > last.at
		    UNION ALL
		    SELECT m.agent_type_id, m.repository, rm.given_at FROM run_memories rm JOIN memories m ON m.id = rm.memory_id, last
		    WHERE  m.tenant_id = $1 AND m.state = 'active' AND m.expires_at > now() AND rm.feedback = 'wrong' AND rm.given_at > last.at
		    UNION ALL
		    SELECT r.agent_type_id, NULL, MAX(e.created_at) FROM run_events e JOIN runs r ON r.id = e.run_id JOIN agent_types a ON a.id = r.agent_type_id, last
		    WHERE  r.tenant_id = $1 AND e.event_type = 'run_error' AND e.created_at > GREATEST(last.at, now() - interval '7 days')
		    AND    a.trial_of IS NULL AND a.deleted_at IS NULL AND r.created_at > now() - interval '8 days'
		    GROUP  BY r.agent_type_id HAVING COUNT(DISTINCT r.id) >= $4)
		SELECT COALESCE(agent_type_id, ''), COALESCE(repository, '') FROM news GROUP BY 1, 2 ORDER BY MAX(at) DESC LIMIT $3`, tenantID, dreamID, limit, minDreamErrors)
	if err != nil {
		return nil, fmt.Errorf("query what a dream looks at: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (MemoryOwner, error) {
		var o MemoryOwner
		err := row.Scan(&o.AgentTypeID, &o.Repository)
		return o, err
	})
}

func (r *PostgresRepository) RepeatedErrors(ctx context.Context, tenantID, agentTypeID string, since time.Time, least int) ([]dreamError, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT left(COALESCE(e.payload->>'message', e.payload->>'code', ''), 300) AS message, COUNT(DISTINCT r.id), (array_agg(DISTINCT r.id))[1:5]
		FROM   run_events e JOIN runs r ON r.id = e.run_id
		WHERE  r.tenant_id = $1 AND r.agent_type_id = $2 AND r.created_at > $3 AND e.event_type = 'run_error'
		GROUP  BY 1 HAVING COUNT(DISTINCT r.id) >= $4 ORDER BY 2 DESC LIMIT 5`, tenantID, agentTypeID, since, least)
	if err != nil {
		return nil, fmt.Errorf("query repeated errors: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (dreamError, error) {
		var e dreamError
		err := row.Scan(&e.Message, &e.Runs, &e.RunIDs)
		return e, err
	})
}

func (r *PostgresRepository) AdviseMemory(ctx context.Context, tenantID, id, advice string) error {
	if _, err := r.pool.Exec(ctx, `UPDATE memories SET advice = $3 WHERE tenant_id = $1 AND id = $2 AND state = 'active'`, tenantID, id, advice); err != nil {
		return fmt.Errorf("advise on a memory: %w", err)
	}
	return nil
}
