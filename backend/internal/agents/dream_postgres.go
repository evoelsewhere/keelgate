package agents

import (
	"context"
	"errors"
	"fmt"
	"slices"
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
		SELECT s.tenant_id, s.model, s.hour, s.limit_usd::float8, ARRAY(SELECT d.night::text FROM memory_dreams d WHERE d.tenant_id = s.tenant_id AND d.night > $1::date - 3)
		FROM   memory_dream_settings s WHERE s.enabled`, now.UTC().Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("query dreams that are due: %w", err)
	}
	defer rows.Close()
	out := map[string]DreamSettings{}
	for rows.Next() {
		s := DreamSettings{Enabled: true}
		var tenantID string
		var had []string
		if err = rows.Scan(&tenantID, &s.Model, &s.Hour, &s.LimitUSD, &had); err != nil {
			return nil, fmt.Errorf("read a dream that is due: %w", err)
		}
		if night, due := s.nightAt(now); due && !slices.Contains(had, night) {
			out[tenantID] = s
		}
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

// FailCutDreams ends the nights that began before before and whose process is gone.
func (r *PostgresRepository) FailCutDreams(ctx context.Context, before time.Time) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE memory_dreams SET state = 'failed', message = 'The platform stopped while it ran.', ended_at = now() WHERE state = 'running' AND started_at < $1`, before)
	if err != nil {
		return fmt.Errorf("end dreams that were cut short: %w", err)
	}
	return nil
}

// LookedAt notes that the tidying looked at an owner, at the time it began to.
func (r *PostgresRepository) LookedAt(ctx context.Context, tenantID string, o MemoryOwner, at time.Time) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO memory_dream_owners (tenant_id, agent_type_id, repository, looked_at) VALUES ($1, $2, $3, $4)
		ON CONFLICT (tenant_id, agent_type_id, repository) DO UPDATE SET looked_at = EXCLUDED.looked_at, tried_at = NULL, tries = 0`, tenantID, o.AgentTypeID, o.Repository, at)
	if err != nil {
		return fmt.Errorf("note what a dream looked at: %w", err)
	}
	return nil
}

// TriedOwner notes that a night asked about an owner and did not get through its notes. looked_at stays, so what is new since
// stays new. paid is false for a request that failed, which the next nights may try without end.
func (r *PostgresRepository) TriedOwner(ctx context.Context, tenantID string, o MemoryOwner, at time.Time, paid bool) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO memory_dream_owners AS o (tenant_id, agent_type_id, repository, looked_at, tried_at, tries) VALUES ($1, $2, $3, '-infinity', $4, $5::boolean::int)
		ON CONFLICT (tenant_id, agent_type_id, repository) DO UPDATE SET tried_at = EXCLUDED.tried_at, tries = o.tries + EXCLUDED.tries`,
		tenantID, o.AgentTypeID, o.Repository, at, paid)
	if err != nil {
		return fmt.Errorf("note what a dream tried: %w", err)
	}
	return nil
}

func (r *PostgresRepository) DreamOwners(ctx context.Context, tenantID string, limit int) ([]MemoryOwner, error) {
	rows, err := r.pool.Query(ctx, `
		WITH kept AS (
		    SELECT m.* FROM memories m WHERE m.tenant_id = $1 AND m.state = 'active' AND m.expires_at > now()
		    AND    (m.agent_type_id IS NULL OR EXISTS (SELECT 1 FROM agent_types a WHERE a.id = m.agent_type_id AND a.deleted_at IS NULL))),
		news AS (
		    SELECT m.agent_type_id, m.repository, m.updated_at AS at FROM kept m
		    UNION ALL
		    SELECT m.agent_type_id, m.repository, rm.feedback_at FROM run_memories rm JOIN kept m ON m.id = rm.memory_id
		    WHERE  rm.feedback = 'wrong'
		    UNION ALL
		    SELECT r.agent_type_id, NULL, MAX(e.created_at) FROM run_events e JOIN runs r ON r.id = e.run_id JOIN agent_types a ON a.id = r.agent_type_id
		    WHERE  r.tenant_id = $1 AND e.event_type = 'run_error' AND r.created_at > $4
		    AND    a.trial_of IS NULL AND a.deleted_at IS NULL
		    GROUP  BY r.agent_type_id HAVING COUNT(DISTINCT r.id) >= $3),
		latest AS (SELECT COALESCE(agent_type_id, '') AS agent, COALESCE(repository, '') AS repo, MAX(at) AS at FROM news GROUP BY 1, 2)
		SELECT l.agent, l.repo FROM latest l LEFT JOIN memory_dream_owners o ON o.tenant_id = $1 AND o.agent_type_id = l.agent AND o.repository = l.repo
		WHERE  o.looked_at IS NULL OR l.at > o.looked_at AND (o.tries < $5 OR l.at > o.tried_at)
		ORDER  BY GREATEST(o.looked_at, o.tried_at) NULLS FIRST, l.at DESC LIMIT $2`, tenantID, limit, minDreamErrors, time.Now().Add(-dreamErrorsSince), maxDreamTries)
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

// AdviseMemory leaves an advice on a note in use, and reports false when it is no longer in the version that the advice is about.
func (r *PostgresRepository) AdviseMemory(ctx context.Context, tenantID, id string, version int, advice string) (bool, error) {
	tag, err := r.pool.Exec(ctx, `UPDATE memories SET advice = $4 WHERE tenant_id = $1 AND id = $2 AND version = $3 AND state = 'active'`, tenantID, id, version, advice)
	if err != nil {
		return false, fmt.Errorf("advise on a memory: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}
