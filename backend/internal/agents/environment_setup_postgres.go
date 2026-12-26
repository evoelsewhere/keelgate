package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

const scriptColumns = `tenant_id, key, environment_id, agent_type_id, run_id, delegated, status, exit_code, output, duration_ms, size_bytes, ran_at, used_at`

func scanScript(s scanner) (SetupResult, error) {
	var r SetupResult
	var ms int64
	err := s.Scan(&r.TenantID, &r.Key, &r.EnvironmentID, &r.AgentTypeID, &r.RunID, &r.Delegated, &r.Status, &r.ExitCode,
		&r.Output, &ms, &r.Size, &r.RanAt, &r.UsedAt)
	r.Duration = time.Duration(ms) * time.Millisecond
	return r, err
}

func (r *PostgresRepository) querySetups(ctx context.Context, query string, args ...any) ([]SetupResult, error) {
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query setups: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (SetupResult, error) { return scanScript(row) })
}

// SetupResult returns the last outcome of a key.
func (r *PostgresRepository) SetupResult(ctx context.Context, tenantID, key string) (SetupResult, bool, error) {
	out, err := scanScript(r.pool.QueryRow(ctx, `SELECT `+scriptColumns+` FROM environment_setups WHERE tenant_id = $1 AND key = $2`, tenantID, key))
	if errors.Is(err, pgx.ErrNoRows) {
		return SetupResult{}, false, nil
	}
	if err != nil {
		return SetupResult{}, false, fmt.Errorf("read setup: %w", err)
	}
	return out, true, nil
}

// StartSetup records a script that runs, over an older outcome of the key.
func (r *PostgresRepository) StartSetup(ctx context.Context, s SetupResult) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO environment_setups (tenant_id, key, environment_id, agent_type_id, run_id, delegated, status, ran_at, used_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (tenant_id, key) DO UPDATE SET run_id = EXCLUDED.run_id, delegated = EXCLUDED.delegated,
			status = EXCLUDED.status, exit_code = 0, output = '', duration_ms = 0, size_bytes = 0,
			ran_at = EXCLUDED.ran_at, used_at = EXCLUDED.used_at`,
		s.TenantID, s.Key, s.EnvironmentID, s.AgentTypeID, s.RunID, s.Delegated, s.Status, s.RanAt, s.UsedAt)
	if err != nil {
		return fmt.Errorf("start setup: %w", err)
	}
	return nil
}

// FinishSetup writes the outcome of the script the run started.
func (r *PostgresRepository) FinishSetup(ctx context.Context, s SetupResult) (bool, error) {
	tag, err := r.pool.Exec(ctx, `
		UPDATE environment_setups SET status = $4, exit_code = $5, output = $6, duration_ms = $7, size_bytes = $8
		WHERE tenant_id = $1 AND key = $2 AND run_id = $3 AND status = 'running'`,
		s.TenantID, s.Key, s.RunID, s.Status, s.ExitCode, s.Output, s.Duration.Milliseconds(), s.Size)
	if err != nil {
		return false, fmt.Errorf("finish setup: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// TouchSetup records a use of a result.
func (r *PostgresRepository) TouchSetup(ctx context.Context, tenantID, key string, at time.Time) error {
	if _, err := r.pool.Exec(ctx, `UPDATE environment_setups SET used_at = $3 WHERE tenant_id = $1 AND key = $2`, tenantID, key, at); err != nil {
		return fmt.Errorf("touch setup: %w", err)
	}
	return nil
}

// DeleteSetup forgets the outcome of a key.
func (r *PostgresRepository) DeleteSetup(ctx context.Context, tenantID, key string) error {
	if _, err := r.pool.Exec(ctx, `DELETE FROM environment_setups WHERE tenant_id = $1 AND key = $2`, tenantID, key); err != nil {
		return fmt.Errorf("delete setup: %w", err)
	}
	return nil
}

// DeleteAgentSetups forgets every outcome of an agent and returns their keys.
func (r *PostgresRepository) DeleteAgentSetups(ctx context.Context, tenantID, agentTypeID string) ([]string, error) {
	rows, err := r.pool.Query(ctx, `DELETE FROM environment_setups WHERE tenant_id = $1 AND agent_type_id = $2 RETURNING key`, tenantID, agentTypeID)
	if err != nil {
		return nil, fmt.Errorf("delete the setups of an agent: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// UnusedSetups are the outcomes of every tenant not used since before, and those whose agent or environment is gone.
func (r *PostgresRepository) UnusedSetups(ctx context.Context, before time.Time) ([]SetupResult, error) {
	return r.querySetups(ctx, `SELECT `+scriptColumns+` FROM environment_setups s
		WHERE used_at < $1
		   OR NOT EXISTS (SELECT 1 FROM agent_types a WHERE a.id::text = s.agent_type_id AND a.deleted_at IS NULL)
		   OR NOT EXISTS (SELECT 1 FROM environments e WHERE e.id::text = s.environment_id AND e.tenant_id = s.tenant_id)`, before)
}

// AllSetupKeys are the keys of every tenant whose home folder is kept: those of setup scripts and those of cases.
func (r *PostgresRepository) AllSetupKeys(ctx context.Context) ([]string, error) {
	rows, err := r.pool.Query(ctx, `SELECT key FROM environment_setups UNION SELECT seal_key FROM eval_cases WHERE seal_key IS NOT NULL AND archived_at IS NULL`)
	if err != nil {
		return nil, fmt.Errorf("query setup keys: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// EnvironmentSetups are the outcomes of an environment, newest first.
func (r *PostgresRepository) EnvironmentSetups(ctx context.Context, tenantID, environmentID string) ([]SetupResult, error) {
	return r.querySetups(ctx, `SELECT `+scriptColumns+` FROM environment_setups WHERE tenant_id = $1 AND environment_id = $2 ORDER BY ran_at DESC`, tenantID, environmentID)
}

// FailedSetups counts the failed results of each environment that has some, by its id.
func (r *PostgresRepository) FailedSetups(ctx context.Context, tenantID string, environmentIDs []string) (map[string]int, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT environment_id, COUNT(*) FROM environment_setups
		WHERE  tenant_id = $1 AND environment_id = ANY($2) AND status = $3
		GROUP  BY environment_id`, tenantID, environmentIDs, string(SetupFailed))
	if err != nil {
		return nil, fmt.Errorf("count failed setups: %w", err)
	}
	out := map[string]int{}
	var id string
	var n int
	if _, err = pgx.ForEachRow(rows, []any{&id, &n}, func() error { out[id] = n; return nil }); err != nil {
		return nil, fmt.Errorf("count failed setups: %w", err)
	}
	return out, nil
}

// ClearEnvironmentSetups forgets every outcome of env and returns their keys. It records the event when there were any.
func (r *PostgresRepository) ClearEnvironmentSetups(ctx context.Context, env Environment) ([]string, error) {
	var keys []string
	err := storage.WithTransaction(ctx, r.pool, func(ctx context.Context, _ pgx.Tx) error {
		rows, err := r.pool.Query(ctx, `DELETE FROM environment_setups WHERE tenant_id = $1 AND environment_id = $2 RETURNING key`, env.TenantID, env.ID)
		if err != nil {
			return fmt.Errorf("clear setups: %w", err)
		}
		if keys, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return fmt.Errorf("clear setups: %w", err)
		}
		if len(keys) == 0 {
			return nil
		}
		return events.Publish(ctx, r.pool, environmentEvent(events.EnvironmentSetupCleared, env, nil))
	})
	return keys, err
}

// RunSetup is what the run's sandbox got, the zero value without any.
func (r *PostgresRepository) RunSetup(ctx context.Context, runID string) (runSetup, error) {
	s := runSetup{RunID: runID}
	err := r.pool.QueryRow(ctx, `SELECT tenant_id, container_id, running, note FROM run_setups WHERE run_id = $1`, runID).
		Scan(&s.TenantID, &s.ContainerID, &s.Running, &s.Note)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return runSetup{}, fmt.Errorf("read the run's setup: %w", err)
	}
	return s, nil
}

// PutRunSetup records what the run's sandbox got.
func (r *PostgresRepository) PutRunSetup(ctx context.Context, s runSetup) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO run_setups (run_id, tenant_id, container_id, running, note) VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (run_id) DO UPDATE SET container_id = EXCLUDED.container_id, running = EXCLUDED.running,
			note = EXCLUDED.note, updated_at = now()`,
		s.RunID, s.TenantID, s.ContainerID, s.Running, s.Note)
	if err != nil {
		return fmt.Errorf("record the run's setup: %w", err)
	}
	return nil
}

// PruneSetupRecords removes what runs' sandboxes got and used before the time.
func (r *PostgresRepository) PruneSetupRecords(ctx context.Context, before time.Time) error {
	if _, err := r.pool.Exec(ctx, `DELETE FROM run_setups WHERE updated_at < $1`, before); err != nil {
		return fmt.Errorf("prune run setups: %w", err)
	}
	if _, err := r.pool.Exec(ctx, `DELETE FROM sandbox_usage WHERE recorded_at < $1`, before); err != nil {
		return fmt.Errorf("prune sandbox usage: %w", err)
	}
	return nil
}

// RecordSandboxUsage keeps what a removed sandbox used. A sandbox recorded before is left as it is.
func (r *PostgresRepository) RecordSandboxUsage(ctx context.Context, u UsageRecord) error {
	services, err := json.Marshal(append([]ServiceUsage{}, u.Services...))
	if err != nil {
		return fmt.Errorf("marshal service usage: %w", err)
	}
	_, err = r.pool.Exec(ctx, `
		INSERT INTO sandbox_usage (container_id, tenant_id, environment_id, run_id, peak_bytes, limit_bytes, cpu_ms, oom, ran_seconds, services)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb) ON CONFLICT (container_id) DO NOTHING`,
		u.ContainerID, u.TenantID, u.EnvironmentID, u.RunID, u.PeakBytes, u.LimitBytes, u.CPU.Milliseconds(), u.OOM,
		int64(u.Ran.Seconds()), string(services))
	if err != nil {
		return fmt.Errorf("record sandbox usage: %w", err)
	}
	return nil
}

// SandboxUsages are the records of the environments since the time.
func (r *PostgresRepository) SandboxUsages(ctx context.Context, tenantID string, environmentIDs []string, since time.Time) ([]UsageRecord, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT container_id, environment_id, run_id, peak_bytes, limit_bytes, cpu_ms, oom, ran_seconds, services
		FROM sandbox_usage WHERE tenant_id = $1 AND environment_id = ANY($2) AND recorded_at >= $3`,
		tenantID, environmentIDs, since)
	if err != nil {
		return nil, fmt.Errorf("query sandbox usage: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (UsageRecord, error) {
		u := UsageRecord{TenantID: tenantID}
		var cpu, ran int64
		var services []byte
		if err := row.Scan(&u.ContainerID, &u.EnvironmentID, &u.RunID, &u.PeakBytes, &u.LimitBytes, &cpu, &u.OOM, &ran, &services); err != nil {
			return u, err
		}
		u.CPU, u.Ran = time.Duration(cpu)*time.Millisecond, time.Duration(ran)*time.Second
		return u, json.Unmarshal(services, &u.Services)
	})
}

var _ setupStore = (*PostgresRepository)(nil)
